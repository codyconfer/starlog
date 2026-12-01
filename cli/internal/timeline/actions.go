package timeline

import (
	"context"
	"errors"
	"fmt"
	"regexp"
)

var ErrActionNotFound = errors.New("action not found for item")
var ErrItemNotFound = errors.New("timeline item not found")

var actionIDPattern = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,63}$`)

// Action describes an item-scoped operation. Run may be called concurrently
// with Fetch and receives a server-stored item, not a client-supplied payload.
// Prefer idempotent operations: a lost response does not imply failure.
type Action struct {
	ID, Label, Kind string
	Run             func(context.Context, Item) error
}

// ActionConnector optionally declares actions when registered at startup.
// Action targets must have the connector's ID as their Source.
type ActionConnector interface {
	Connector
	Actions() []Action
}

type ActionDescriptor struct {
	ConnectorID, ID, Label, Kind string
}

type registeredAction struct {
	ActionDescriptor
	run func(context.Context, Item) error
}

func (r *Registry) registerActions(c Connector) error {
	provider, ok := c.(ActionConnector)
	if !ok {
		return nil
	}
	if !actionIDPattern.MatchString(c.ID()) {
		return fmt.Errorf("invalid action connector ID %q", c.ID())
	}
	seen := make(map[string]bool)
	var entries []registeredAction
	for _, a := range provider.Actions() {
		if !actionIDPattern.MatchString(a.ID) || len(a.Label) == 0 || len(a.Label) > 128 || len(a.Kind) == 0 || len(a.Kind) > 64 || a.Run == nil || seen[a.ID] {
			return fmt.Errorf("invalid or duplicate action %q on connector %q", a.ID, c.ID())
		}
		seen[a.ID] = true
		entries = append(entries, registeredAction{ActionDescriptor: ActionDescriptor{ConnectorID: c.ID(), ID: a.ID, Label: a.Label, Kind: a.Kind}, run: a.Run})
	}
	r.actions = append(r.actions, entries...)
	return nil
}

func (r *Registry) Actions() []ActionDescriptor {
	out := make([]ActionDescriptor, 0, len(r.actions))
	for _, a := range r.actions {
		out = append(out, a.ActionDescriptor)
	}
	return out
}

func (r *Registry) InvokeAction(ctx context.Context, id string, item Item) error {
	for _, a := range r.actions {
		if a.ConnectorID == item.Source && a.ID == id && a.Kind == item.Kind {
			return a.run(ctx, item)
		}
	}
	return ErrActionNotFound
}
