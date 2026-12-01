package timeline

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
)

var ErrCommentNotFound = errors.New("comment not found")

const maxCommentLength = 4000

type Comment struct {
	ID        string
	Text      string
	CreatedAt time.Time
	EditedAt  time.Time
}

func (s *SQLiteStore) Comments(ctx context.Context, itemID string) ([]Comment, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT comment_id,text,created_at,edited_at FROM timeline_comments WHERE item_id=? AND deleted=0 ORDER BY created_at,comment_id`, itemID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var comments []Comment
	for rows.Next() {
		var comment Comment
		var created, edited string
		if err := rows.Scan(&comment.ID, &comment.Text, &created, &edited); err != nil {
			return nil, err
		}
		if comment.CreatedAt, err = time.Parse(time.RFC3339Nano, created); err != nil {
			return nil, err
		}
		if comment.EditedAt, err = time.Parse(time.RFC3339Nano, edited); err != nil {
			return nil, err
		}
		comments = append(comments, comment)
	}
	return comments, rows.Err()
}

func (s *SQLiteStore) AddComment(ctx context.Context, itemID, text string) (Comment, error) {
	text = strings.TrimSpace(text)
	if itemID == "" || !validCommentText(text) {
		return Comment{}, fmt.Errorf("comment must contain 1-%d characters", maxCommentLength)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Comment{}, err
	}
	defer tx.Rollback()
	change, err := insertLocalTypedChange(ctx, tx, "comment", itemID, text, "ADD", nil)
	if err != nil {
		return Comment{}, err
	}
	if err := applyCommentChangeTx(ctx, tx, change, change.CreatedAt); err != nil {
		return Comment{}, err
	}
	if err := tx.Commit(); err != nil {
		return Comment{}, err
	}
	return Comment{ID: change.MutationID, Text: text, CreatedAt: change.CreatedAt, EditedAt: change.CreatedAt}, nil
}

func (s *SQLiteStore) EditComment(ctx context.Context, itemID, commentID, text string) error {
	text = strings.TrimSpace(text)
	if !validCommentText(text) {
		return fmt.Errorf("comment must contain 1-%d characters", maxCommentLength)
	}
	return s.changeComment(ctx, itemID, commentID, text, "EDIT")
}

func (s *SQLiteStore) DeleteComment(ctx context.Context, itemID, commentID string) error {
	return s.changeComment(ctx, itemID, commentID, "", "REMOVE")
}

func (s *SQLiteStore) changeComment(ctx context.Context, itemID, commentID, text, operation string) error {
	if itemID == "" || commentID == "" {
		return ErrCommentNotFound
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var exists int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM timeline_comments WHERE item_id=? AND comment_id=? AND deleted=0`, itemID, commentID).Scan(&exists); err != nil {
		return err
	}
	if exists == 0 {
		return ErrCommentNotFound
	}
	change, err := insertLocalTypedChange(ctx, tx, "comment", itemID, text, operation, []string{commentID})
	if err != nil {
		return err
	}
	if err := applyCommentChangeTx(ctx, tx, change, change.CreatedAt); err != nil {
		return err
	}
	return tx.Commit()
}

func validCommentText(text string) bool {
	return text != "" && utf8.ValidString(text) && utf8.RuneCountInString(text) <= maxCommentLength
}

func applyCommentChangeTx(ctx context.Context, tx *sql.Tx, change TagChange, at time.Time) error {
	atText := at.UTC().Format(time.RFC3339Nano)
	switch change.Operation {
	case "ADD":
		if !validCommentText(strings.TrimSpace(change.Tag)) {
			return fmt.Errorf("invalid comment text")
		}
		_, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO timeline_comments(comment_id,item_id,text,created_at,edited_at,edited_origin,edited_sequence,deleted) VALUES(?,?,?,?,?,?,?,0)`, change.MutationID, change.ItemID, strings.TrimSpace(change.Tag), atText, atText, change.OriginID, change.Sequence)
		return err
	case "EDIT", "REMOVE":
		if len(change.ObservedAddIDs) != 1 || change.ObservedAddIDs[0] == "" {
			return fmt.Errorf("invalid comment target")
		}
		commentID := change.ObservedAddIDs[0]
		var owner string
		err := tx.QueryRowContext(ctx, `SELECT item_id FROM timeline_comments WHERE comment_id=?`, commentID).Scan(&owner)
		if err == nil && owner != change.ItemID {
			return fmt.Errorf("comment item mismatch")
		}
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if change.Operation == "REMOVE" {
			_, err = tx.ExecContext(ctx, `INSERT INTO timeline_comments(comment_id,item_id,text,created_at,edited_at,edited_origin,edited_sequence,deleted) VALUES(?,?, '',?,?,?, ?,1) ON CONFLICT(comment_id) DO UPDATE SET deleted=1`, commentID, change.ItemID, atText, atText, change.OriginID, change.Sequence)
			return err
		}
		if !validCommentText(strings.TrimSpace(change.Tag)) {
			return fmt.Errorf("invalid comment text")
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO timeline_comments(comment_id,item_id,text,created_at,edited_at,edited_origin,edited_sequence,deleted) VALUES(?,?,?,?,?,?,?,0) ON CONFLICT(comment_id) DO UPDATE SET text=excluded.text,edited_at=excluded.edited_at,edited_origin=excluded.edited_origin,edited_sequence=excluded.edited_sequence WHERE timeline_comments.deleted=0 AND (excluded.edited_at>timeline_comments.edited_at OR (excluded.edited_at=timeline_comments.edited_at AND (excluded.edited_origin>timeline_comments.edited_origin OR (excluded.edited_origin=timeline_comments.edited_origin AND excluded.edited_sequence>timeline_comments.edited_sequence))))`, commentID, change.ItemID, strings.TrimSpace(change.Tag), atText, atText, change.OriginID, change.Sequence)
		return err
	default:
		return fmt.Errorf("invalid comment operation")
	}
}
