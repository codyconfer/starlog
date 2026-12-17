package timeline

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/go-keyring/keyring"
)

type testKeyProvider struct{ keys map[string][]byte }

func (p *testKeyProvider) GetKey(path string) ([]byte, error) {
	key, ok := p.keys[path]
	if !ok {
		return nil, keyring.ErrNotFound
	}
	return append([]byte(nil), key...), nil
}

func (p *testKeyProvider) SetKey(path string, key []byte) error {
	p.keys[path] = append([]byte(nil), key...)
	return nil
}

func openTestStore(t *testing.T) *SQLiteStore {
	t.Helper()
	path := filepath.Join(t.TempDir(), "timeline.db")
	s, err := OpenSQLiteWithKeyProvider(path, &testKeyProvider{keys: map[string][]byte{}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func TestSetTagsLogsAtomicChangesAndRemoteApplyDoesNotEcho(t *testing.T) {
	ctx := context.Background()
	local := openTestStore(t)
	if err := local.SetTags(ctx, "item", []string{"alpha", " beta ", "beta"}); err != nil {
		t.Fatal(err)
	}
	device, err := local.DeviceID(ctx)
	if err != nil {
		t.Fatal(err)
	}
	changes, err := local.Changes(ctx, device, 0, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(changes) != 2 || changes[0].Operation != "ADD" || changes[1].Operation != "ADD" {
		t.Fatalf("unexpected local changes: %#v", changes)
	}

	remote := openTestStore(t)
	if err := remote.ApplyRemoteChanges(ctx, changes); err != nil {
		t.Fatal(err)
	}
	if err := remote.ApplyRemoteChanges(ctx, changes); err != nil {
		t.Fatal(err)
	}
	tags, err := remote.Tags(ctx, "item")
	if err != nil {
		t.Fatal(err)
	}
	if len(tags) != 2 || tags[0] != "alpha" || tags[1] != "beta" {
		t.Fatalf("unexpected remote tags: %#v", tags)
	}
	remoteID, err := remote.DeviceID(ctx)
	if err != nil {
		t.Fatal(err)
	}
	own, err := remote.Changes(ctx, remoteID, 0, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(own) != 0 {
		t.Fatalf("remote application echoed changes: %#v", own)
	}
}

func TestObservedRemovePreservesConcurrentAdd(t *testing.T) {
	ctx := context.Background()
	s := openTestStore(t)
	add1 := TagChange{MutationID: "add-1", OriginID: "peer-a", Sequence: 1, ItemID: "item", Tag: "same", Operation: "ADD", CreatedAt: time.Now()}
	if err := s.ApplyRemoteChanges(ctx, []TagChange{add1}); err != nil {
		t.Fatal(err)
	}
	remove := TagChange{MutationID: "remove-1", OriginID: "peer-a", Sequence: 2, ItemID: "item", Tag: "same", Operation: "REMOVE", ObservedAddIDs: []string{"add-1"}, CreatedAt: time.Now()}
	add2 := TagChange{MutationID: "add-2", OriginID: "peer-b", Sequence: 1, ItemID: "item", Tag: "same", Operation: "ADD", CreatedAt: time.Now()}
	if err := s.ApplyRemoteChanges(ctx, []TagChange{remove, add2}); err != nil {
		t.Fatal(err)
	}
	tags, err := s.Tags(ctx, "item")
	if err != nil {
		t.Fatal(err)
	}
	if len(tags) != 1 || tags[0] != "same" {
		t.Fatalf("concurrent add was lost: %#v", tags)
	}
}

func TestSetTagsRemovalIsReplicated(t *testing.T) {
	ctx := context.Background()
	s := openTestStore(t)
	if err := s.SetTags(ctx, "item", []string{"legacy"}); err != nil {
		t.Fatal(err)
	}
	if err := s.SetTags(ctx, "item", nil); err != nil {
		t.Fatal(err)
	}
	id, err := s.DeviceID(ctx)
	if err != nil {
		t.Fatal(err)
	}
	changes, err := s.Changes(ctx, id, 0, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(changes) != 2 || changes[0].Operation != "ADD" || changes[1].Operation != "REMOVE" || len(changes[1].ObservedAddIDs) != 1 || changes[1].ObservedAddIDs[0] != changes[0].MutationID {
		t.Fatalf("unexpected add/remove history: %#v", changes)
	}
}

func TestRejectedChangeBatchRollsBackAtomically(t *testing.T) {
	ctx := context.Background()
	s := openTestStore(t)
	batch := []TagChange{
		{MutationID: "valid-add", OriginID: "peer", Sequence: 1, ItemID: "old-item", Tag: "first", Operation: "ADD"},
		{MutationID: "invalid-op", OriginID: "peer", Sequence: 2, ItemID: "old-item", Tag: "second", Operation: "INVALID"},
	}
	if err := s.ApplyRemoteChanges(ctx, batch); err == nil {
		t.Fatal("accepted invalid batch")
	}
	tags, err := s.Tags(ctx, "old-item")
	if err != nil {
		t.Fatal(err)
	}
	if len(tags) != 0 {
		t.Fatalf("partial batch was applied: %#v", tags)
	}
	changes, err := s.Changes(ctx, "peer", 0, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(changes) != 0 {
		t.Fatalf("partial change log was committed: %#v", changes)
	}
}

type refreshConnector struct{ item Item }

func (c refreshConnector) ID() string { return "refresh" }
func (c refreshConnector) Fetch(context.Context, time.Time, time.Time) ([]Item, error) {
	return []Item{c.item}, nil
}

func TestConnectorRefreshPreservesLocalTags(t *testing.T) {
	ctx := context.Background()
	s := openTestStore(t)
	start := time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)
	item := Item{ID: "old-item", Source: "refresh", Title: "new connector data", StartAt: start}
	if err := s.Upsert(ctx, []Item{{ID: item.ID, Source: item.Source, StartAt: start, Tags: []string{"personal"}}}); err != nil {
		t.Fatal(err)
	}
	registry := &Registry{}
	if err := registry.Register(refreshConnector{item: item}); err != nil {
		t.Fatal(err)
	}
	if err := s.Sync(ctx, registry, start.Add(-time.Hour), start.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	tags, err := s.Tags(ctx, item.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(tags) != 1 || tags[0] != "personal" {
		t.Fatalf("connector refresh replaced user tags: %#v", tags)
	}
}
