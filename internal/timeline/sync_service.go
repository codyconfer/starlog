package timeline

import (
	"context"
	"fmt"
)

// ChangeSyncStore is the persistence surface required by the transport-neutral
// change synchronization service.
type ChangeSyncStore interface {
	ApplyRemoteChanges(context.Context, []TagChange) error
	ChangesAfter(context.Context, map[string]uint64, int) ([]TagChange, error)
}

// ChangeBatch is one peer's domain-level change exchange, independent of wire format.
type ChangeBatch struct {
	PeerID          string
	Changes         []TagChange
	ReceivedCursors map[string]uint64
}

// ChangeBatchResult contains acknowledgements and changes the peer has not seen.
type ChangeBatchResult struct {
	AcceptedCursors map[string]uint64
	Changes         []TagChange
}

// ChangeSyncService coordinates applying remote changes and selecting local changes.
type ChangeSyncService struct {
	Store ChangeSyncStore
	Limit int
}

// Exchange applies the submitted operations and returns unseen operations. Submitted
// operations are excluded from the response to avoid echoing them to their sender.
func (s ChangeSyncService) Exchange(ctx context.Context, batch ChangeBatch) (ChangeBatchResult, error) {
	if s.Store == nil {
		return ChangeBatchResult{}, fmt.Errorf("change sync store unavailable")
	}
	if batch.PeerID == "" {
		return ChangeBatchResult{}, fmt.Errorf("peer ID must not be empty")
	}
	limit := s.Limit
	if limit <= 0 {
		limit = 1024
	}
	accepted := make(map[string]uint64)
	for _, change := range batch.Changes {
		if change.OriginID == "" || change.Sequence == 0 {
			return ChangeBatchResult{}, fmt.Errorf("invalid change origin or sequence")
		}
		if change.Sequence > accepted[change.OriginID] {
			accepted[change.OriginID] = change.Sequence
		}
	}
	if err := s.Store.ApplyRemoteChanges(ctx, batch.Changes); err != nil {
		return ChangeBatchResult{}, err
	}
	cursors := make(map[string]uint64, len(batch.ReceivedCursors)+len(accepted))
	for origin, sequence := range batch.ReceivedCursors {
		if origin == "" {
			return ChangeBatchResult{}, fmt.Errorf("cursor origin must not be empty")
		}
		cursors[origin] = sequence
	}
	for origin, sequence := range accepted {
		if sequence > cursors[origin] {
			cursors[origin] = sequence
		}
	}
	changes, err := s.Store.ChangesAfter(ctx, cursors, limit)
	if err != nil {
		return ChangeBatchResult{}, err
	}
	return ChangeBatchResult{AcceptedCursors: accepted, Changes: changes}, nil
}
