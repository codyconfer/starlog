package servers

import (
	"context"
	"crypto/subtle"
	"io"
	"mime"
	"net/http"
	"time"

	pb "github.com/codyconfer/starlog/cli/internal/replicationpb"
	"github.com/codyconfer/starlog/cli/internal/timeline"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

const (
	replicationPath        = "/v1/replication"
	changesReplicationPath = "/v1/replication/changes"
	protobufType           = "application/protobuf"
	maxSnapshot            = 32 << 20
	maxChangeBatch         = 1024
	maxChangePayload       = 1 << 20
)

func validRange(from, to time.Time) bool {
	return to.After(from) && to.Sub(from) <= 366*24*time.Hour
}

func isProtobuf(value string) bool {
	media, _, err := mime.ParseMediaType(value)
	return err == nil && media == protobufType
}

// ReplicationHTTP serves timeline replication and optional connector actions.
// Serve action routes only on an HTTP/3 listener with QUIC 0-RTT disabled.
type ReplicationHTTP struct {
	Store       *timeline.SQLiteStore
	Registry    *timeline.Registry
	Token       string
	ActionToken string
}

func (s ReplicationHTTP) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST "+replicationPath, s.getTimeline)
	mux.HandleFunc("POST "+changesReplicationPath, s.syncChanges)
	s.registerActionRoutes(mux)
	return mux
}

func (s ReplicationHTTP) syncChanges(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if s.Token == "" || subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+s.Token)) != 1 {
		w.Header().Set("WWW-Authenticate", "Bearer")
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	if !isProtobuf(r.Header.Get("Content-Type")) {
		http.Error(w, "expected application/protobuf", http.StatusUnsupportedMediaType)
		return
	}
	_ = http.NewResponseController(w).SetReadDeadline(time.Now().Add(5 * time.Second))
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxChangePayload))
	var request pb.SyncChangesRequest
	if err != nil || proto.Unmarshal(body, &request) != nil || request.PeerId == "" || len(request.Changes) > maxChangeBatch || len(request.ReceivedCursors) > maxChangeBatch {
		http.Error(w, "invalid change batch", http.StatusBadRequest)
		return
	}
	if s.Store == nil {
		http.Error(w, "store unavailable", http.StatusServiceUnavailable)
		return
	}
	cursors := make(map[string]uint64, len(request.ReceivedCursors))
	for _, cursor := range request.ReceivedCursors {
		if cursor == nil || cursor.OriginId == "" {
			http.Error(w, "invalid change cursor", http.StatusBadRequest)
			return
		}
		if _, exists := cursors[cursor.OriginId]; exists {
			http.Error(w, "duplicate change cursor", http.StatusBadRequest)
			return
		}
		cursors[cursor.OriginId] = cursor.Sequence
	}
	changes := make([]timeline.TagChange, 0, len(request.Changes))
	accepted := make(map[string]uint64)
	for _, change := range request.Changes {
		if change == nil || change.CreatedAt != nil && change.CreatedAt.CheckValid() != nil {
			http.Error(w, "invalid tag change", http.StatusBadRequest)
			return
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
			http.Error(w, "invalid annotation change operation", http.StatusBadRequest)
			return
		}
		targetType := change.TargetType
		if targetType == "" {
			targetType = "tag"
		}
		if targetType != "tag" && targetType != "comment" || targetType == "tag" && operation == "EDIT" {
			http.Error(w, "invalid annotation change type", http.StatusBadRequest)
			return
		}
		item := timeline.TagChange{TargetType: targetType, MutationID: change.MutationId, OriginID: change.OriginId, Sequence: change.Sequence, ItemID: change.ItemId, Tag: change.Tag, Operation: operation, ObservedAddIDs: change.ObservedAddIds}
		if change.CreatedAt != nil {
			item.CreatedAt = change.CreatedAt.AsTime()
		}
		changes = append(changes, item)
		if item.Sequence > accepted[item.OriginID] {
			accepted[item.OriginID] = item.Sequence
		}
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	if err := s.Store.ApplyRemoteChanges(ctx, changes); err != nil {
		http.Error(w, "change batch rejected", http.StatusConflict)
		return
	}
	// The sender already has every operation it submitted, so don't echo those
	// same origin sequences back in the response.
	for origin, sequence := range accepted {
		if sequence > cursors[origin] {
			cursors[origin] = sequence
		}
	}
	outgoing, err := s.Store.ChangesAfter(ctx, cursors, maxChangeBatch)
	if err != nil {
		http.Error(w, "storage error", http.StatusInternalServerError)
		return
	}
	response := &pb.SyncChangesResponse{}
	for origin, sequence := range accepted {
		response.AcceptedCursors = append(response.AcceptedCursors, &pb.ChangeCursor{OriginId: origin, Sequence: sequence})
	}
	for _, change := range outgoing {
		response.Changes = append(response.Changes, encodeTagChange(change))
	}
	if proto.Size(response) > maxChangePayload {
		http.Error(w, "change batch too large", http.StatusUnprocessableEntity)
		return
	}
	encoded, err := proto.Marshal(response)
	if err != nil {
		http.Error(w, "change batch encoding failed", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", protobufType)
	_, _ = w.Write(encoded)
}

func encodeTagChange(change timeline.TagChange) *pb.TagChange {
	operation := pb.TagChange_OPERATION_UNSPECIFIED
	if change.Operation == "ADD" {
		operation = pb.TagChange_ADD
	} else if change.Operation == "REMOVE" {
		operation = pb.TagChange_REMOVE
	} else if change.Operation == "EDIT" {
		operation = pb.TagChange_EDIT
	}
	return &pb.TagChange{MutationId: change.MutationID, OriginId: change.OriginID, Sequence: change.Sequence, ItemId: change.ItemID, Tag: change.Tag, Operation: operation, ObservedAddIds: change.ObservedAddIDs, CreatedAt: timestamppb.New(change.CreatedAt), TargetType: change.TargetType}
}

func (s ReplicationHTTP) getTimeline(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if s.Token == "" || subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+s.Token)) != 1 {
		w.Header().Set("WWW-Authenticate", "Bearer")
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	if !isProtobuf(r.Header.Get("Content-Type")) {
		http.Error(w, "expected application/protobuf", http.StatusUnsupportedMediaType)
		return
	}
	_ = http.NewResponseController(w).SetReadDeadline(time.Now().Add(5 * time.Second))
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 4096))
	var query pb.GetTimelineRequest
	if err != nil || proto.Unmarshal(body, &query) != nil || query.From.CheckValid() != nil || query.To.CheckValid() != nil || !validRange(query.From.AsTime(), query.To.AsTime()) {
		http.Error(w, "invalid timeline query", http.StatusBadRequest)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	if s.Store == nil {
		http.Error(w, "store unavailable", http.StatusServiceUnavailable)
		return
	}
	items, err := s.Store.Read(ctx, query.From.AsTime(), query.To.AsTime())
	if err != nil {
		http.Error(w, "storage error", http.StatusInternalServerError)
		return
	}
	response := &pb.GetTimelineResponse{Items: make([]*pb.TimelineItem, 0, len(items))}
	for _, item := range items {
		v := &pb.TimelineItem{Id: item.ID, Source: item.Source, Kind: item.Kind, Title: item.Title, StartAt: timestamppb.New(item.StartAt), Url: item.URL, Status: item.Status, People: item.People, Detail: item.Detail, Tags: item.Tags, SearchKeyword: item.SearchKeyword}
		if item.EndAt != nil {
			v.EndAt = timestamppb.New(*item.EndAt)
		}
		if item.UpdatedAt != nil {
			v.UpdatedAt = timestamppb.New(*item.UpdatedAt)
		}
		response.Items = append(response.Items, v)
	}
	if proto.Size(response) > maxSnapshot {
		http.Error(w, "snapshot too large; request a smaller range", http.StatusUnprocessableEntity)
		return
	}
	encoded, err := proto.Marshal(response)
	if err != nil {
		http.Error(w, "snapshot encoding failed", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", protobufType)
	_, _ = w.Write(encoded)
}
