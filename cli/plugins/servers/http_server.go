package servers

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/codyconfer/starlog/cli/internal/timeline"
	"net/http"
	"time"
)

type TimelineHTTP struct {
	Registry   *timeline.Registry
	Store      *timeline.SQLiteStore
	Token      string
	DeviceAuth *DeviceAuth
}

func (s TimelineHTTP) Handler() http.Handler {
	mux := http.NewServeMux()
	if s.DeviceAuth != nil {
		s.DeviceAuth.registerRoutes(mux)
	}
	muxtags := func(w http.ResponseWriter, r *http.Request) bool {
		if (s.Token != "" || s.DeviceAuth != nil) && !authorized(r.Header.Get("Authorization"), s.Token, s.DeviceAuth) {
			http.Error(w, "unauthorized", 401)
			return false
		}
		return true
	}
	mux.HandleFunc("GET /v1/timeline/{id}/tags", func(w http.ResponseWriter, r *http.Request) {
		if !muxtags(w, r) {
			return
		}
		if s.Store == nil {
			http.Error(w, "unavailable", 503)
			return
		}
		tags, err := s.Store.Tags(r.Context(), r.PathValue("id"))
		if err != nil {
			http.Error(w, "storage error", 500)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(struct {
			Tags []string `json:"tags"`
		}{tags})
	})
	mux.HandleFunc("PUT /v1/timeline/{id}/tags", func(w http.ResponseWriter, r *http.Request) {
		if !muxtags(w, r) {
			return
		}
		if s.Store == nil {
			http.Error(w, "unavailable", 503)
			return
		}
		var body struct {
			Tags []string `json:"tags"`
		}
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&body) != nil || body.Tags == nil {
			http.Error(w, "invalid tags body", 400)
			return
		}
		if err := s.Store.SetTags(r.Context(), r.PathValue("id"), body.Tags); err != nil {
			http.Error(w, "storage error", 500)
			return
		}
		w.WriteHeader(204)
	})
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(204) })
	mux.HandleFunc("GET /v1/timeline", func(w http.ResponseWriter, r *http.Request) {
		if (s.Token != "" || s.DeviceAuth != nil) && !authorized(r.Header.Get("Authorization"), s.Token, s.DeviceAuth) {
			http.Error(w, "unauthorized", 401)
			return
		}
		from, e := time.Parse(time.RFC3339Nano, r.URL.Query().Get("from"))
		if e != nil {
			http.Error(w, "from must be RFC3339", 400)
			return
		}
		to, e := time.Parse(time.RFC3339Nano, r.URL.Query().Get("to"))
		if e != nil || !to.After(from) || to.Sub(from) > 366*24*time.Hour {
			http.Error(w, "invalid time range", 400)
			return
		}
		if s.Registry == nil {
			http.Error(w, "unavailable", 503)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
		defer cancel()
		items, errs := s.Registry.FetchAll(ctx, from, to)
		if len(errs) > 0 && len(items) == 0 {
			http.Error(w, "connectors unavailable", 502)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("X-Starlog-Partial", fmt.Sprint(len(errs) > 0))
		_ = json.NewEncoder(w).Encode(struct {
			SchemaVersion int             `json:"schema_version"`
			Items         []timeline.Item `json:"items"`
		}{1, items})
	})
	return mux
}
