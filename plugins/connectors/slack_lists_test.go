package connectors

import (
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/codyconfer/starlog.cli/internal/timeline"
)

func TestSlackListsFetchAndComplete(t *testing.T) {
	s, err := NewSlackLists("F-list", "xoxb-token")
	if err != nil {
		t.Fatal(err)
	}
	var calls []string
	s.client.Transport = taskTransport(func(r *http.Request) (*http.Response, error) {
		calls = append(calls, r.URL.Path)
		if r.Header.Get("Authorization") != "Bearer xoxb-token" {
			t.Fatalf("authorization = %q", r.Header.Get("Authorization"))
		}
		var body string
		switch r.URL.Path {
		case "/api/slackLists.items.list":
			body = `{"ok":true,"list_metadata":{"schema":[{"id":"Col-title","type":"text","is_primary_column":true},{"id":"Col-done","type":"todo_completed"}]},"items":[{"id":"Rec-one","updated_timestamp":"1795991400","fields":[{"column_id":"Col-title","text":"Ship release"},{"column_id":"Col-done","checkbox":false}]}],"response_metadata":{"next_cursor":""}}`
		case "/api/slackLists.items.update":
			data, readErr := io.ReadAll(r.Body)
			if readErr != nil || !strings.Contains(string(data), `"row_id":"Rec-one"`) || !strings.Contains(string(data), `"checkbox":true`) || !strings.Contains(string(data), `"column_id":"Col-done"`) {
				t.Fatalf("update body=%s err=%v", data, readErr)
			}
			body = `{"ok":true}`
		default:
			return nil, fmt.Errorf("unexpected URL %s", r.URL)
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	from := time.Unix(1795990000, 0).UTC()
	items, err := s.Fetch(t.Context(), from, from.Add(time.Hour))
	if err != nil || len(items) != 1 || items[0].Title != "Ship release" || items[0].Kind != "TASK" || items[0].Status != "" {
		t.Fatalf("items=%+v err=%v", items, err)
	}
	if err := s.complete(t.Context(), items[0]); err != nil {
		t.Fatal(err)
	}
	other, _ := NewSlackLists("other", "xoxb-token")
	if err := other.complete(t.Context(), items[0]); err != timeline.ErrActionNotFound {
		t.Fatalf("cross-list action error=%v", err)
	}
	if got := strings.Join(calls, ","); got != "/api/slackLists.items.list,/api/slackLists.items.list,/api/slackLists.items.update" {
		t.Fatalf("calls=%s", got)
	}
}

type slackErrorTransport struct{}

func (slackErrorTransport) RoundTrip(*http.Request) (*http.Response, error) {
	return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{"ok":false,"error":"missing_scope"}`))}, nil
}

func TestSlackListsPropagatesSlackAPIError(t *testing.T) {
	s, _ := NewSlackLists("F-list", "xoxb-token")
	s.client.Transport = slackErrorTransport{}
	if _, err := s.Fetch(t.Context(), time.Now().Add(-time.Hour), time.Now()); err == nil || !strings.Contains(err.Error(), "missing_scope") {
		t.Fatalf("error=%v", err)
	}
}
