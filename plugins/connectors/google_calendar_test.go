package connectors

import (
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

type calendarTransport func(*http.Request) (*http.Response, error)

func (f calendarTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestGoogleCalendarFetch(t *testing.T) {
	g, err := NewGoogleCalendar("primary", "calendar-token")
	if err != nil {
		t.Fatal(err)
	}
	var calls int
	g.client.Transport = calendarTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.Method != http.MethodGet || r.URL.Host != "www.googleapis.com" || r.URL.Path != "/calendar/v3/calendars/primary/events" || r.Header.Get("Authorization") != "Bearer calendar-token" {
			return nil, fmt.Errorf("unexpected request: %s %s", r.Method, r.URL)
		}
		if r.URL.Query().Get("singleEvents") != "true" || r.URL.Query().Get("orderBy") != "startTime" || r.URL.Query().Get("timeMin") != "2026-12-01T00:00:00Z" || r.URL.Query().Get("timeMax") != "2026-12-03T00:00:00Z" {
			return nil, fmt.Errorf("unexpected query: %v", r.URL.Query())
		}
		body := `{"items":[{"id":"event-1","summary":"Planning","description":"Quarterly review","status":"confirmed","htmlLink":"https://calendar.google.com/event","updated":"2026-11-30T12:00:00Z","start":{"dateTime":"2026-12-01T09:00:00-05:00"},"end":{"dateTime":"2026-12-01T10:00:00-05:00"}},{"id":"all-day","summary":"Holiday","start":{"date":"2026-12-02"},"end":{"date":"2026-12-03"}},{"id":"cancelled","summary":"Removed","status":"cancelled","start":{"dateTime":"2026-12-01T11:00:00Z"},"end":{"dateTime":"2026-12-01T12:00:00Z"}}]}`
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	from := time.Date(2026, time.December, 1, 0, 0, 0, 0, time.UTC)
	items, err := g.Fetch(t.Context(), from, from.Add(48*time.Hour))
	if err != nil || len(items) != 2 {
		t.Fatalf("items=%+v err=%v", items, err)
	}
	if items[0].Title != "Planning" || items[0].Kind != "EVENT" || items[0].SearchKeyword != "event" || items[0].Detail != "Quarterly review" || items[0].URL != "https://calendar.google.com/event" || items[0].StartAt.Hour() != 9 || items[0].EndAt == nil || items[0].EndAt.Hour() != 10 {
		t.Fatalf("timed event mapping = %+v", items[0])
	}
	if items[1].Title != "Holiday" || items[1].StartAt != time.Date(2026, time.December, 2, 0, 0, 0, 0, time.UTC) || calls != 1 {
		t.Fatalf("all-day mapping = %+v, calls=%d", items[1], calls)
	}
}
