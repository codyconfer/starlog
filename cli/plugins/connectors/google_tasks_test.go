package connectors

import (
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/codyconfer/starlog/cli/internal/timeline"
)

type taskTransport func(*http.Request) (*http.Response, error)

func (f taskTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestGoogleTasksFetchAndComplete(t *testing.T) {
	g, err := NewGoogleTasks("list-123", "google-token")
	if err != nil {
		t.Fatal(err)
	}
	var calls []string
	g.client.Transport = taskTransport(func(r *http.Request) (*http.Response, error) {
		calls = append(calls, r.Method)
		if r.URL.Host != "tasks.googleapis.com" || r.Header.Get("Authorization") != "Bearer google-token" {
			t.Fatalf("unexpected provider request: %v", r.URL)
		}
		var body string
		switch r.Method {
		case http.MethodGet:
			if r.URL.Path != "/tasks/v1/lists/list-123/tasks" || r.URL.Query().Get("updatedMin") != "2026-11-30T00:00:00Z" || r.URL.Query().Get("showHidden") != "true" {
				t.Fatalf("unexpected fetch URL: %v", r.URL)
			}
			switch r.URL.Query().Get("pageToken") {
			case "":
				body = `{"items":[{"id":"task-7","title":"Ship","status":"needsAction","updated":"2026-11-30T10:00:00Z"}],"nextPageToken":"second"}`
			case "second":
				body = `{"items":[{"id":"future","title":"Skip","updated":"2026-12-02T10:00:00Z"}]}`
			default:
				t.Fatalf("unexpected page token: %v", r.URL)
			}
		case http.MethodPatch:
			data, err := io.ReadAll(r.Body)
			if r.URL.Path != "/tasks/v1/lists/list-123/tasks/task-7" || err != nil || string(data) != `{"status":"completed"}` || r.Header.Get("Content-Type") != "application/json" {
				t.Fatalf("unexpected complete request: %s %q %v", r.URL.Path, data, err)
			}
			body = `{"id":"task-7","status":"completed"}`
		default:
			return nil, fmt.Errorf("unexpected method %s", r.Method)
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	registry := &timeline.Registry{}
	if err := registry.Register(g); err != nil {
		t.Fatal(err)
	}
	from := time.Date(2026, time.November, 30, 0, 0, 0, 0, time.UTC)
	items, errs := registry.FetchAll(t.Context(), from, from.Add(24*time.Hour))
	if len(errs) != 0 || len(items) != 1 || items[0].Source != "google-tasks" || items[0].Kind != "TASK" || items[0].Title != "Ship" || items[0].Status != "needsAction" {
		t.Fatalf("fetch results: %+v, errors: %v", items, errs)
	}
	if err := registry.InvokeAction(t.Context(), "complete", items[0]); err != nil {
		t.Fatal(err)
	}
	other, err := NewGoogleTasks("other-list", "google-token")
	if err != nil {
		t.Fatal(err)
	}
	other.client = g.client
	if err := other.complete(t.Context(), items[0]); err != timeline.ErrActionNotFound {
		t.Fatalf("accepted target from a different configured list: %v", err)
	}
	if got := strings.Join(calls, ","); got != "GET,GET,PATCH" {
		t.Fatalf("methods = %s, want GET,GET,PATCH", got)
	}
}
