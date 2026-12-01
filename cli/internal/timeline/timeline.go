package timeline

import (
	"context"
	"fmt"
	"sort"
	"time"
)

type Item struct {
	ID, Source, Kind, Title string
	StartAt                 time.Time
	EndAt, UpdatedAt        *time.Time
	URL, Status             string
	People                  []string
	Tags                    []string
	Detail                  string
	// SearchKeyword is the optional connector-defined type prefix, e.g. "pr".
	SearchKeyword string `json:"search_keyword,omitempty"`
}
type Connector interface {
	ID() string
	Fetch(context.Context, time.Time, time.Time) ([]Item, error)
}
type Registry struct {
	connectors []Connector
	actions    []registeredAction
}

func (r *Registry) Register(c Connector) error {
	if c == nil || c.ID() == "" {
		return fmt.Errorf("connector must have a non-empty ID")
	}
	for _, e := range r.connectors {
		if e.ID() == c.ID() {
			return fmt.Errorf("connector %q already registered", c.ID())
		}
	}
	if err := r.registerActions(c); err != nil {
		return err
	}
	r.connectors = append(r.connectors, c)
	return nil
}
func (r *Registry) FetchAll(ctx context.Context, from, to time.Time) ([]Item, []error) {
	var items []Item
	var errs []error
	for _, c := range r.connectors {
		got, err := c.Fetch(ctx, from, to)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", c.ID(), err))
			continue
		}
		for i := range got {
			if got[i].Source == "" {
				got[i].Source = c.ID()
			}
			if got[i].ID == "" {
				errs = append(errs, fmt.Errorf("%s: item has empty ID", c.ID()))
				continue
			}
			items = append(items, got[i])
		}
	}
	sort.SliceStable(items, func(i, j int) bool { return items[i].StartAt.After(items[j].StartAt) })
	return items, errs
}
