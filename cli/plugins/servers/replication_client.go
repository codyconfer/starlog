package servers

import (
	"bytes"
	"context"
	"crypto/tls"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"

	pb "github.com/codyconfer/starlog/cli/internal/replicationpb"
	"github.com/codyconfer/starlog/cli/internal/timeline"
	"github.com/quic-go/quic-go/http3"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// Replicate pulls a snapshot over HTTP/3 and applies it atomically to store.
// A nil TLS config uses the system trust store.
func Replicate(ctx context.Context, endpoint, token string, from, to time.Time, store *timeline.SQLiteStore, tlsConfig *tls.Config) error {
	u, err := url.Parse(endpoint)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || (u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.Fragment != "" {
		return fmt.Errorf("replication endpoint must be an HTTPS origin")
	}
	if token == "" || store == nil || !validRange(from, to) {
		return fmt.Errorf("replication requires a token, local store, and valid range")
	}
	u.Path = replicationPath
	payload, err := proto.Marshal(&pb.GetTimelineRequest{From: timestamppb.New(from), To: timestamppb.New(to)})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u.String(), bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", protobufType)
	transport := &http3.Transport{TLSClientConfig: tlsConfig}
	defer transport.Close()
	client := &http.Client{Transport: transport, Timeout: 30 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("replication server returned %s", resp.Status)
	}
	if !isProtobuf(resp.Header.Get("Content-Type")) {
		return fmt.Errorf("expected protobuf snapshot")
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxSnapshot+1))
	if err != nil {
		return err
	}
	if len(body) > maxSnapshot {
		return fmt.Errorf("replication snapshot exceeds size limit")
	}
	var result pb.GetTimelineResponse
	if err := proto.Unmarshal(body, &result); err != nil {
		return fmt.Errorf("invalid snapshot: %w", err)
	}
	items := make([]timeline.Item, 0, len(result.Items))
	for _, v := range result.Items {
		item, err := decodeItem(v, from, to)
		if err != nil {
			return err
		}
		items = append(items, item)
	}
	return store.Upsert(ctx, items)
}

func decodeItem(v *pb.TimelineItem, from, to time.Time) (timeline.Item, error) {
	if v == nil || v.Id == "" || v.StartAt.CheckValid() != nil {
		return timeline.Item{}, fmt.Errorf("snapshot contains invalid item")
	}
	start := v.StartAt.AsTime()
	if start.Before(from) || !start.Before(to) {
		return timeline.Item{}, fmt.Errorf("snapshot item is outside requested range")
	}
	item := timeline.Item{ID: v.Id, Source: v.Source, Kind: v.Kind, Title: v.Title, StartAt: start, URL: v.Url, Status: v.Status, People: v.People, Detail: v.Detail, Tags: v.Tags, SearchKeyword: v.SearchKeyword}
	for _, field := range []struct {
		ts     *timestamppb.Timestamp
		target **time.Time
	}{{v.EndAt, &item.EndAt}, {v.UpdatedAt, &item.UpdatedAt}} {
		if field.ts != nil {
			if err := field.ts.CheckValid(); err != nil {
				return timeline.Item{}, err
			}
			value := field.ts.AsTime()
			*field.target = &value
		}
	}
	return item, nil
}
