package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"
)

type TimelineServer struct {
	Registry *Registry
	Token    string
}
type timelineResponse struct {
	SchemaVersion int            `json:"schema_version"`
	Items         []TimelineItem `json:"items"`
}

func (s TimelineServer) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
	mux.HandleFunc("GET /v1/timeline", func(w http.ResponseWriter, r *http.Request) {
		if s.Token != "" && r.Header.Get("Authorization") != "Bearer "+s.Token {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		from, err := time.Parse(time.RFC3339Nano, r.URL.Query().Get("from"))
		if err != nil {
			http.Error(w, "from must be RFC3339", http.StatusBadRequest)
			return
		}
		to, err := time.Parse(time.RFC3339Nano, r.URL.Query().Get("to"))
		if err != nil {
			http.Error(w, "to must be RFC3339", http.StatusBadRequest)
			return
		}
		if !to.After(from) || to.Sub(from) > 366*24*time.Hour {
			http.Error(w, "invalid time range", http.StatusBadRequest)
			return
		}
		if s.Registry == nil {
			http.Error(w, "service unavailable", http.StatusServiceUnavailable)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
		defer cancel()
		items, errs := s.Registry.FetchAll(ctx, from, to)
		if len(errs) > 0 && len(items) == 0 {
			http.Error(w, "connectors unavailable", http.StatusBadGateway)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Starlog-Partial", fmt.Sprint(len(errs) > 0))
		_ = json.NewEncoder(w).Encode(timelineResponse{SchemaVersion: 1, Items: items})
	})
	return mux
}
