package servers

import (
	"bytes"
	"context"
	"crypto/tls"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"time"

	pb "github.com/codyconfer/starlog/cli/internal/replicationpb"
	"github.com/codyconfer/starlog/cli/internal/timeline"
	"github.com/quic-go/quic-go/http3"
	"google.golang.org/protobuf/proto"
)

// SyncChanges exchanges bounded tag-operation batches with an HTTP/3 peer.
// Peer cursors are durable in the local store, making retries idempotent.
func SyncChanges(ctx context.Context, endpoint, token string, store *timeline.SQLiteStore, tlsConfig *tls.Config) error {
	u, err := url.Parse(endpoint)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || (u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.Fragment != "" {
		return fmt.Errorf("replication endpoint must be an HTTPS origin")
	}
	if token == "" || store == nil {
		return fmt.Errorf("change sync requires a token and local store")
	}
	localID, err := store.DeviceID(ctx)
	if err != nil {
		return err
	}
	peerKey := u.String()
	transport := &http3.Transport{TLSClientConfig: tlsConfig}
	defer transport.Close()
	client := &http.Client{Transport: transport, Timeout: 30 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	u.Path = changesReplicationPath
	for round := 0; round < 1000; round++ {
		sent, err := store.PeerCursors(ctx, peerKey, "sent")
		if err != nil {
			return err
		}
		received, err := store.PeerCursors(ctx, peerKey, "received")
		if err != nil {
			return err
		}
		outgoing, err := store.ChangesAfter(ctx, sent, maxChangeBatch)
		if err != nil {
			return err
		}
		request := &pb.SyncChangesRequest{PeerId: localID}
		for _, change := range outgoing {
			request.Changes = append(request.Changes, encodeTagChange(change))
		}
		for origin, sequence := range received {
			request.ReceivedCursors = append(request.ReceivedCursors, &pb.ChangeCursor{OriginId: origin, Sequence: sequence})
		}
		sort.Slice(request.ReceivedCursors, func(i, j int) bool { return request.ReceivedCursors[i].OriginId < request.ReceivedCursors[j].OriginId })
		payload, err := proto.Marshal(request)
		if err != nil {
			return err
		}
		if len(payload) > maxChangePayload {
			return fmt.Errorf("change request exceeds size limit")
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, u.String(), bytes.NewReader(payload))
		if err != nil {
			return err
		}
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", protobufType)
		resp, err := doWithRetry(ctx, client, req)
		if err != nil {
			return err
		}
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, maxChangePayload+1))
		closeErr := resp.Body.Close()
		if readErr != nil {
			return readErr
		}
		if closeErr != nil {
			return closeErr
		}
		if resp.StatusCode != http.StatusOK {
			return fmt.Errorf("change sync server returned %s", resp.Status)
		}
		if !isProtobuf(resp.Header.Get("Content-Type")) {
			return fmt.Errorf("expected protobuf change response")
		}
		if len(body) > maxChangePayload {
			return fmt.Errorf("change response exceeds size limit")
		}
		var result pb.SyncChangesResponse
		if err := proto.Unmarshal(body, &result); err != nil {
			return fmt.Errorf("invalid change response: %w", err)
		}
		accepted := make(map[string]uint64, len(result.AcceptedCursors))
		maxSent := make(map[string]uint64)
		for _, change := range outgoing {
			if change.Sequence > maxSent[change.OriginID] {
				maxSent[change.OriginID] = change.Sequence
			}
		}
		for _, cursor := range result.AcceptedCursors {
			if cursor == nil || cursor.OriginId == "" || cursor.Sequence < sent[cursor.OriginId] || cursor.Sequence > maxSent[cursor.OriginId] {
				return fmt.Errorf("invalid accepted change cursor")
			}
			if _, duplicate := accepted[cursor.OriginId]; duplicate {
				return fmt.Errorf("duplicate accepted change cursor")
			}
			accepted[cursor.OriginId] = cursor.Sequence
		}
		for origin, sequence := range maxSent {
			if accepted[origin] != sequence {
				return fmt.Errorf("server did not acknowledge submitted changes for origin %q", origin)
			}
		}
		incoming := make([]timeline.TagChange, 0, len(result.Changes))
		advanced := make(map[string]uint64)
		for _, change := range result.Changes {
			item, err := decodeTagChange(change)
			if err != nil {
				return err
			}
			if item.Sequence != received[item.OriginID]+advanced[item.OriginID]+1 {
				return fmt.Errorf("non-contiguous changes from origin %q", item.OriginID)
			}
			advanced[item.OriginID]++
			incoming = append(incoming, item)
		}
		for origin, count := range advanced {
			advanced[origin] = received[origin] + count
		}
		if err := store.ApplyRemoteChangesAndCursors(ctx, peerKey, incoming, advanced); err != nil {
			return err
		}
		if err := store.AdvancePeerCursors(ctx, peerKey, "sent", accepted); err != nil {
			return err
		}
		if len(outgoing) == 0 && len(incoming) < maxChangeBatch {
			return nil
		}
	}
	return fmt.Errorf("change sync exceeded maximum batch rounds")
}

func doWithRetry(ctx context.Context, client *http.Client, request *http.Request) (*http.Response, error) {
	var lastErr error
	for attempt := 0; attempt < 3; attempt++ {
		if attempt > 0 {
			delay := time.Duration(1<<uint(attempt-1)) * 250 * time.Millisecond
			timer := time.NewTimer(delay)
			select {
			case <-ctx.Done():
				timer.Stop()
				return nil, ctx.Err()
			case <-timer.C:
			}
		}
		retry := request.Clone(ctx)
		body, err := request.GetBody()
		if err != nil {
			return nil, err
		}
		retry.Body = body
		response, err := client.Do(retry)
		if err == nil {
			return response, nil
		}
		lastErr = err
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
	}
	return nil, lastErr
}

func decodeTagChange(change *pb.TagChange) (timeline.TagChange, error) {
	if change == nil {
		return timeline.TagChange{}, fmt.Errorf("change response contains nil operation")
	}
	operation := ""
	switch change.Operation {
	case pb.TagChange_ADD:
		operation = "ADD"
	case pb.TagChange_REMOVE:
		operation = "REMOVE"
	case pb.TagChange_EDIT:
		operation = "EDIT"
	default:
		return timeline.TagChange{}, fmt.Errorf("change response contains invalid operation")
	}
	targetType := change.TargetType
	if targetType == "" {
		targetType = "tag"
	}
	if targetType != "tag" && targetType != "comment" || targetType == "tag" && operation == "EDIT" {
		return timeline.TagChange{}, fmt.Errorf("change response contains invalid annotation type")
	}
	if change.CreatedAt != nil && change.CreatedAt.CheckValid() != nil {
		return timeline.TagChange{}, fmt.Errorf("change response contains invalid timestamp")
	}
	result := timeline.TagChange{TargetType: targetType, MutationID: change.MutationId, OriginID: change.OriginId, Sequence: change.Sequence, ItemID: change.ItemId, Tag: change.Tag, Operation: operation, ObservedAddIDs: change.ObservedAddIds}
	if change.CreatedAt != nil {
		result.CreatedAt = change.CreatedAt.AsTime()
	}
	return result, nil
}
