package timeline

import (
	"context"
	"errors"
	"testing"
)

func TestCommentsAreEditableDeletableAndReplicated(t *testing.T) {
	ctx := context.Background()
	origin, replica := openTestStore(t), openTestStore(t)
	comment, err := origin.AddComment(ctx, "item", "first note")
	if err != nil {
		t.Fatal(err)
	}
	if err := origin.EditComment(ctx, "item", comment.ID, "edited note"); err != nil {
		t.Fatal(err)
	}
	originID, err := origin.DeviceID(ctx)
	if err != nil {
		t.Fatal(err)
	}
	changes, err := origin.Changes(ctx, originID, 0, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(changes) != 2 || changes[0].TargetType != "comment" || changes[0].Operation != "ADD" || changes[1].Operation != "EDIT" {
		t.Fatalf("unexpected comment operations: %#v", changes)
	}
	if err := replica.ApplyRemoteChanges(ctx, changes); err != nil {
		t.Fatal(err)
	}
	comments, err := replica.Comments(ctx, "item")
	if err != nil {
		t.Fatal(err)
	}
	if len(comments) != 1 || comments[0].ID != comment.ID || comments[0].Text != "edited note" {
		t.Fatalf("unexpected replicated comments: %#v", comments)
	}
	if err := replica.DeleteComment(ctx, "item", comment.ID); err != nil {
		t.Fatal(err)
	}
	if err := origin.ApplyRemoteChanges(ctx, func() []TagChange {
		id, _ := replica.DeviceID(ctx)
		all, _ := replica.Changes(ctx, id, 0, 10)
		return all
	}()); err != nil {
		t.Fatal(err)
	}
	comments, err = origin.Comments(ctx, "item")
	if err != nil {
		t.Fatal(err)
	}
	if len(comments) != 0 {
		t.Fatalf("deleted comment still visible: %#v", comments)
	}
	if err := origin.EditComment(ctx, "item", comment.ID, "should fail"); !errors.Is(err, ErrCommentNotFound) {
		t.Fatalf("editing missing comment error = %v", err)
	}
}

func TestConcurrentCommentEditsConverge(t *testing.T) {
	ctx := context.Background()
	a, b := openTestStore(t), openTestStore(t)
	comment, err := a.AddComment(ctx, "item", "initial")
	if err != nil {
		t.Fatal(err)
	}
	aID, _ := a.DeviceID(ctx)
	initial, _ := a.Changes(ctx, aID, 0, 10)
	if err := b.ApplyRemoteChanges(ctx, initial); err != nil {
		t.Fatal(err)
	}
	if err := a.EditComment(ctx, "item", comment.ID, "from a"); err != nil {
		t.Fatal(err)
	}
	if err := b.EditComment(ctx, "item", comment.ID, "from b"); err != nil {
		t.Fatal(err)
	}
	aID, _ = a.DeviceID(ctx)
	bID, _ := b.DeviceID(ctx)
	aChanges, _ := a.Changes(ctx, aID, 1, 10)
	bChanges, _ := b.Changes(ctx, bID, 0, 10)
	if err := a.ApplyRemoteChanges(ctx, bChanges); err != nil {
		t.Fatal(err)
	}
	if err := b.ApplyRemoteChanges(ctx, aChanges); err != nil {
		t.Fatal(err)
	}
	aComments, _ := a.Comments(ctx, "item")
	bComments, _ := b.Comments(ctx, "item")
	if len(aComments) != 1 || len(bComments) != 1 || aComments[0].Text != bComments[0].Text {
		t.Fatalf("concurrent edits did not converge: A=%#v B=%#v", aComments, bComments)
	}
}
