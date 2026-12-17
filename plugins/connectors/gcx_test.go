package connectors

import (
	"testing"
	"time"
)

func TestParseGCXItems(t *testing.T) {
	from := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	to := from.Add(24 * time.Hour)
	got, err := parseGCXItems([]byte(`{"items":[{"id":"a1","name":"Disk full","state":"firing","startsAt":"2025-01-01T12:00:00Z"},{"id":"old","startsAt":"2024-12-31T12:00:00Z"}]}`), "alert", from, to)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("got %d items, want 1", len(got))
	}
	if got[0].ID != "grafana:alert:a1" || got[0].Title != "Disk full" || got[0].Status != "firing" || got[0].Kind != "ALERT" {
		t.Fatalf("unexpected item: %+v", got[0])
	}
}

func TestGCXIncidentCommand(t *testing.T) {
	from := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	got := (GCX{}).incidentCommand(from, from.Add(time.Hour))
	want := []string{"irm", "incidents", "list", "--from", "2025-01-01T00:00:00Z", "--to", "2025-01-01T01:00:00Z"}
	if len(got) != len(want) {
		t.Fatalf("args = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("args = %v, want %v", got, want)
		}
	}
}
