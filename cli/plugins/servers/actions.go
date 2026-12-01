package servers

import (
	"context"
	"crypto/subtle"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	pb "github.com/codyconfer/starlog/cli/internal/replicationpb"
	"github.com/codyconfer/starlog/cli/internal/timeline"
	"google.golang.org/protobuf/proto"
)

const (
	listActionsPath   = "/v1/actions/list"
	invokeActionPath  = "/v1/actions/invoke"
	maxActionRequest  = 4096
	maxActionResponse = 1 << 16
)

func (s ReplicationHTTP) registerActionRoutes(mux *http.ServeMux) {
	if s.ActionToken == "" || s.ActionToken == s.Token || s.Registry == nil || s.Store == nil {
		return
	}
	// Limit concurrent provider calls, without queueing requests indefinitely.
	slots := make(chan struct{}, 4)
	mux.HandleFunc("POST "+listActionsPath, func(w http.ResponseWriter, r *http.Request) {
		if !readActionRequest(w, r, s.ActionToken, &pb.ListActionsRequest{}) {
			return
		}
		resp := &pb.ListActionsResponse{}
		for _, a := range s.Registry.Actions() {
			resp.Actions = append(resp.Actions, &pb.ConnectorAction{ConnectorId: a.ConnectorID, ActionId: a.ID, Label: a.Label, Kind: a.Kind})
		}
		writeActionResponse(w, resp)
	})
	mux.HandleFunc("POST "+invokeActionPath, func(w http.ResponseWriter, r *http.Request) {
		request := &pb.InvokeActionRequest{}
		if !readActionRequest(w, r, s.ActionToken, request) {
			return
		}
		if request.ConnectorId == "" || len(request.ConnectorId) > 64 || request.ActionId == "" || len(request.ActionId) > 64 || strings.TrimSpace(request.ItemId) == "" || len(request.ItemId) > 2048 {
			http.Error(w, "invalid action target", http.StatusBadRequest)
			return
		}
		select {
		case slots <- struct{}{}:
			defer func() { <-slots }()
		default:
			http.Error(w, "action capacity reached", http.StatusServiceUnavailable)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
		defer cancel()
		item, err := s.Store.ActionTarget(ctx, request.ItemId)
		if errors.Is(err, timeline.ErrItemNotFound) || (err == nil && item.Source != request.ConnectorId) {
			http.Error(w, "action target not found", http.StatusNotFound)
			return
		}
		if err != nil {
			http.Error(w, "could not load action target", http.StatusInternalServerError)
			return
		}
		err = s.Registry.InvokeAction(ctx, request.ActionId, item)
		switch {
		case err == nil:
			writeActionResponse(w, &pb.InvokeActionResponse{})
		case errors.Is(err, timeline.ErrActionNotFound):
			http.Error(w, "action not found for target", http.StatusNotFound)
		case errors.Is(err, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded):
			http.Error(w, "action timed out; outcome unknown", http.StatusGatewayTimeout)
		default:
			http.Error(w, "connector action failed; outcome may be unknown", http.StatusBadGateway)
		}
	})
}

func readActionRequest(w http.ResponseWriter, r *http.Request, token string, msg proto.Message) bool {
	w.Header().Set("Cache-Control", "no-store")
	if r.ProtoMajor != 3 || r.TLS == nil {
		http.Error(w, "actions require HTTP/3", http.StatusHTTPVersionNotSupported)
		return false
	}
	if subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+token)) != 1 {
		w.Header().Set("WWW-Authenticate", "Bearer")
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return false
	}
	if !isProtobuf(r.Header.Get("Content-Type")) {
		http.Error(w, "expected application/protobuf", http.StatusUnsupportedMediaType)
		return false
	}
	_ = http.NewResponseController(w).SetReadDeadline(time.Now().Add(5 * time.Second))
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxActionRequest))
	if err != nil || proto.Unmarshal(body, msg) != nil {
		http.Error(w, "invalid action request", http.StatusBadRequest)
		return false
	}
	return true
}

func writeActionResponse(w http.ResponseWriter, msg proto.Message) {
	if proto.Size(msg) > maxActionResponse {
		http.Error(w, "action response too large", http.StatusInternalServerError)
		return
	}
	body, err := proto.Marshal(msg)
	if err != nil {
		http.Error(w, "action response encoding failed", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", protobufType)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write(body)
}
