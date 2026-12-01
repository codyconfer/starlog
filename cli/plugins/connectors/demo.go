package connectors

import (
	"context"
	"time"

	"github.com/codyconfer/starlog/cli/internal/timeline"
)

type demo struct {
	id    string
	items []timeline.Item
}

func (c demo) ID() string { return c.id }
func (c demo) Fetch(_ context.Context, from, to time.Time) ([]timeline.Item, error) {
	var out []timeline.Item
	for _, it := range c.items {
		if !it.StartAt.Before(from) && it.StartAt.Before(to) {
			out = append(out, it)
		}
	}
	return out, nil
}
func DemoRegistry(now time.Time) *timeline.Registry {
	r := &timeline.Registry{}
	entries := []struct {
		src, kind, keyword, id, title, detail string
		at                                    time.Time
	}{
		{"calendar", "EVENT", "event", "product-sync", "Product sync", "Discuss this week's priorities", now},
		{"github", "PULL REQUEST", "pr", "pr-18", "Add timeline item schema", "codyconfer/starlog #18 · review requested", now.Add(-2 * time.Hour)},
		{"tasks", "TASK", "task", "task-1", "Write connector notes", "Map provider records to the shared model", now.Add(-5 * time.Hour)},
		{"notes", "NOTE", "note", "note-1", "Ideas for Starlog", "A unified stream for the things I work on.", now.Add(-24 * time.Hour)},
	}
	for _, e := range entries {
		_ = r.Register(demo{id: e.src, items: []timeline.Item{{ID: e.src + ":" + e.id, Source: e.src, Kind: e.kind, SearchKeyword: e.keyword, Title: e.title, StartAt: e.at, Detail: e.detail}}})
	}
	return r
}
