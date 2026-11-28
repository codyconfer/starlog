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
	replicationPath = "/v1/replication"
	protobufType    = "application/protobuf"
	maxSnapshot     = 32 << 20
)

func validRange(from, to time.Time) bool {
	return to.After(from) && to.Sub(from) <= 366*24*time.Hour
}

func isProtobuf(value string) bool {
	media, _, err := mime.ParseMediaType(value)
	return err == nil && media == protobufType
}

// ReplicationHTTP serves a bounded snapshot of the locally stored timeline.
type ReplicationHTTP struct {
	Store *timeline.SQLiteStore
	Token string
}

func (s ReplicationHTTP) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST "+replicationPath, s.getTimeline)
	return mux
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
		v := &pb.TimelineItem{Id: item.ID, Source: item.Source, Kind: item.Kind, Title: item.Title, StartAt: timestamppb.New(item.StartAt), Url: item.URL, Status: item.Status, People: item.People, Detail: item.Detail, Tags: item.Tags}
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
