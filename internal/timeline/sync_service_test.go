package timeline

import (
	"context"
	"errors"
	"reflect"
	"testing"
)

type fakeChangeSyncStore struct {
	applied  []TagChange
	cursors  map[string]uint64
	outgoing []TagChange
	err      error
}

func (s *fakeChangeSyncStore) ApplyRemoteChanges(_ context.Context, changes []TagChange) error {
	s.applied = changes
	return s.err
}

func (s *fakeChangeSyncStore) ChangesAfter(_ context.Context, cursors map[string]uint64, _ int) ([]TagChange, error) {
	s.cursors = cursors
	return s.outgoing, s.err
}

func TestChangeSyncServiceExchange(t *testing.T) {
	store := &fakeChangeSyncStore{outgoing: []TagChange{{OriginID: "local", Sequence: 3}}}
	batch := ChangeBatch{
		PeerID: "peer",
		Changes: []TagChange{
			{OriginID: "remote", Sequence: 2},
			{OriginID: "remote", Sequence: 4},
		},
		ReceivedCursors: map[string]uint64{"local": 1, "remote": 1},
	}
	result, err := (ChangeSyncService{Store: store, Limit: 10}).Exchange(context.Background(), batch)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(store.applied, batch.Changes) {
		t.Fatalf("applied changes = %#v", store.applied)
	}
	if store.cursors["remote"] != 4 || store.cursors["local"] != 1 {
		t.Fatalf("query cursors = %#v", store.cursors)
	}
	if result.AcceptedCursors["remote"] != 4 || !reflect.DeepEqual(result.Changes, store.outgoing) {
		t.Fatalf("result = %#v", result)
	}
}

func TestChangeSyncServiceRejectsInvalidBatch(t *testing.T) {
	for _, batch := range []ChangeBatch{
		{Changes: []TagChange{{OriginID: "remote", Sequence: 1}}},
		{PeerID: "peer", Changes: []TagChange{{Sequence: 1}}},
	} {
		if _, err := (ChangeSyncService{Store: &fakeChangeSyncStore{}}).Exchange(context.Background(), batch); err == nil {
			t.Fatalf("expected invalid batch error for %#v", batch)
		}
	}
}

func TestChangeSyncServicePropagatesStoreError(t *testing.T) {
	want := errors.New("store error")
	store := &fakeChangeSyncStore{err: want}
	_, err := (ChangeSyncService{Store: store}).Exchange(context.Background(), ChangeBatch{PeerID: "peer"})
	if !errors.Is(err, want) {
		t.Fatalf("error = %v, want %v", err, want)
	}
}
