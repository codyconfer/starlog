package timeline

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// TagChange is a durable, immutable tag operation exchanged between replicas.
type TagChange struct {
	TargetType     string
	MutationID     string
	OriginID       string
	Sequence       uint64
	ItemID         string
	Tag            string
	Operation      string
	ObservedAddIDs []string
	CreatedAt      time.Time
}

func initializeChangeTracking(db *sql.DB) error {
	stmts := []string{
		`CREATE TABLE IF NOT EXISTS replication_meta (key TEXT PRIMARY KEY, value TEXT NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS replication_changes (mutation_id TEXT PRIMARY KEY, origin_id TEXT NOT NULL, sequence INTEGER NOT NULL, item_id TEXT NOT NULL, tag TEXT NOT NULL, operation TEXT NOT NULL, observed_add_ids TEXT NOT NULL, created_at TEXT NOT NULL, target_type TEXT NOT NULL DEFAULT 'tag', UNIQUE(origin_id, sequence))`,
		`CREATE INDEX IF NOT EXISTS replication_changes_origin_sequence ON replication_changes(origin_id, sequence)`,
		`CREATE TABLE IF NOT EXISTS tag_adds (add_id TEXT PRIMARY KEY, item_id TEXT NOT NULL, tag TEXT NOT NULL)`,
		`CREATE INDEX IF NOT EXISTS tag_adds_item_tag ON tag_adds(item_id, tag)`,
		`CREATE TABLE IF NOT EXISTS tag_removals (remove_id TEXT NOT NULL, add_id TEXT NOT NULL, PRIMARY KEY(remove_id, add_id))`,
		`CREATE TABLE IF NOT EXISTS timeline_comments (comment_id TEXT PRIMARY KEY, item_id TEXT NOT NULL, text TEXT NOT NULL, created_at TEXT NOT NULL, edited_at TEXT NOT NULL, edited_origin TEXT NOT NULL, edited_sequence INTEGER NOT NULL, deleted INTEGER NOT NULL DEFAULT 0)`,
		`CREATE TABLE IF NOT EXISTS replication_peer_cursors (peer_id TEXT NOT NULL, direction TEXT NOT NULL, origin_id TEXT NOT NULL, sequence INTEGER NOT NULL, PRIMARY KEY(peer_id, direction, origin_id))`,
	}
	for _, stmt := range stmts {
		if _, err := db.Exec(stmt); err != nil {
			return err
		}
	}
	columns, err := db.Query(`PRAGMA table_info(replication_changes)`)
	if err != nil {
		return err
	}
	hasTargetType := false
	for columns.Next() {
		var cid, notNull, primaryKey int
		var name, columnType string
		var defaultValue any
		if err := columns.Scan(&cid, &name, &columnType, &notNull, &defaultValue, &primaryKey); err != nil {
			columns.Close()
			return err
		}
		if name == "target_type" {
			hasTargetType = true
		}
	}
	if err := columns.Close(); err != nil {
		return err
	}
	if !hasTargetType {
		if _, err := db.Exec(`ALTER TABLE replication_changes ADD COLUMN target_type TEXT NOT NULL DEFAULT 'tag'`); err != nil {
			return err
		}
	}
	var exists int
	if err := db.QueryRow(`SELECT count(*) FROM replication_meta WHERE key = 'device_id'`).Scan(&exists); err != nil {
		return err
	}
	if exists == 0 {
		id, err := randomID()
		if err != nil {
			return err
		}
		if _, err := db.Exec(`INSERT OR IGNORE INTO replication_meta(key, value) VALUES('device_id', ?)`, id); err != nil {
			return err
		}
	}
	return nil
}

func randomID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}

// DeviceID returns the stable origin ID assigned to this database.
func (s *SQLiteStore) DeviceID(ctx context.Context) (string, error) {
	var id string
	err := s.db.QueryRowContext(ctx, `SELECT value FROM replication_meta WHERE key='device_id'`).Scan(&id)
	return id, err
}

// Changes returns durable operations for one origin after the given sequence.
func (s *SQLiteStore) Changes(ctx context.Context, originID string, after uint64, limit int) ([]TagChange, error) {
	if limit <= 0 {
		return nil, fmt.Errorf("change limit must be positive")
	}
	rows, err := s.db.QueryContext(ctx, `SELECT mutation_id, origin_id, sequence, item_id, tag, operation, observed_add_ids, created_at, target_type FROM replication_changes WHERE origin_id=? AND sequence>? ORDER BY sequence LIMIT ?`, originID, after, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var changes []TagChange
	for rows.Next() {
		var c TagChange
		var seq int64
		var observed, created string
		if err := rows.Scan(&c.MutationID, &c.OriginID, &seq, &c.ItemID, &c.Tag, &c.Operation, &observed, &created, &c.TargetType); err != nil {
			return nil, err
		}
		c.Sequence = uint64(seq)
		if err := json.Unmarshal([]byte(observed), &c.ObservedAddIDs); err != nil {
			return nil, err
		}
		c.CreatedAt, err = time.Parse(time.RFC3339Nano, created)
		if err != nil {
			return nil, err
		}
		changes = append(changes, c)
	}
	return changes, rows.Err()
}

func recordTagSet(ctx context.Context, tx *sql.Tx, itemID string, desired []string) error {
	want := make(map[string]bool)
	for _, tag := range desired {
		if tag = strings.TrimSpace(tag); tag != "" {
			want[tag] = true
		}
	}
	rows, err := tx.QueryContext(ctx, `SELECT tag FROM timeline_tags WHERE item_id=?`, itemID)
	if err != nil {
		return err
	}
	var current []string
	for rows.Next() {
		var tag string
		if err := rows.Scan(&tag); err != nil {
			rows.Close()
			return err
		}
		current = append(current, tag)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	if err := rows.Close(); err != nil {
		return err
	}
	for _, tag := range current {
		if want[tag] {
			continue
		}
		ids, err := liveAddIDs(ctx, tx, itemID, tag)
		if err != nil {
			return err
		}
		// Backfill pre-change-log tags as an add before recording their removal.
		if len(ids) == 0 {
			add, err := insertLocalChange(ctx, tx, itemID, tag, "ADD", nil)
			if err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO tag_adds(add_id,item_id,tag) VALUES(?,?,?)`, add.MutationID, itemID, tag); err != nil {
				return err
			}
			ids = []string{add.MutationID}
		}
		change, err := insertLocalChange(ctx, tx, itemID, tag, "REMOVE", ids)
		if err != nil {
			return err
		}
		for _, id := range ids {
			if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO tag_removals(remove_id,add_id) VALUES(?,?)`, change.MutationID, id); err != nil {
				return err
			}
		}
		if err := refreshVisibleTag(ctx, tx, itemID, tag); err != nil {
			return err
		}
	}
	for tag := range want {
		found := false
		for _, old := range current {
			if old == tag {
				found = true
				break
			}
		}
		if found {
			continue
		}
		change, err := insertLocalChange(ctx, tx, itemID, tag, "ADD", nil)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO tag_adds(add_id,item_id,tag) VALUES(?,?,?)`, change.MutationID, itemID, tag); err != nil {
			return err
		}
		if err := refreshVisibleTag(ctx, tx, itemID, tag); err != nil {
			return err
		}
	}
	return nil
}

func insertLocalChange(ctx context.Context, tx *sql.Tx, itemID, tag, operation string, observed []string) (TagChange, error) {
	return insertLocalTypedChange(ctx, tx, "tag", itemID, tag, operation, observed)
}

func insertLocalTypedChange(ctx context.Context, tx *sql.Tx, targetType, itemID, value, operation string, observed []string) (TagChange, error) {
	var c TagChange
	var err error
	if err = tx.QueryRowContext(ctx, `SELECT value FROM replication_meta WHERE key='device_id'`).Scan(&c.OriginID); err != nil {
		return c, err
	}
	if err = tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(sequence),0)+1 FROM replication_changes WHERE origin_id=?`, c.OriginID).Scan(&c.Sequence); err != nil {
		return c, err
	}
	if c.MutationID, err = randomID(); err != nil {
		return c, err
	}
	c.TargetType, c.ItemID, c.Tag, c.Operation, c.ObservedAddIDs, c.CreatedAt = targetType, itemID, value, operation, observed, time.Now().UTC()
	encoded, err := json.Marshal(observed)
	if err != nil {
		return c, err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO replication_changes(mutation_id,origin_id,sequence,item_id,tag,operation,observed_add_ids,created_at,target_type) VALUES(?,?,?,?,?,?,?,?,?)`, c.MutationID, c.OriginID, c.Sequence, itemID, value, operation, string(encoded), c.CreatedAt.Format(time.RFC3339Nano), targetType)
	return c, err
}

func liveAddIDs(ctx context.Context, tx *sql.Tx, itemID, tag string) ([]string, error) {
	rows, err := tx.QueryContext(ctx, `SELECT a.add_id FROM tag_adds a LEFT JOIN tag_removals r ON r.add_id=a.add_id WHERE a.item_id=? AND a.tag=? AND r.add_id IS NULL ORDER BY a.add_id`, itemID, tag)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func refreshVisibleTag(ctx context.Context, tx *sql.Tx, itemID, tag string) error {
	var count int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM tag_adds a LEFT JOIN tag_removals r ON r.add_id=a.add_id WHERE a.item_id=? AND a.tag=? AND r.add_id IS NULL`, itemID, tag).Scan(&count); err != nil {
		return err
	}
	if count > 0 {
		_, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO timeline_tags(item_id,tag) VALUES(?,?)`, itemID, tag)
		return err
	}
	_, err := tx.ExecContext(ctx, `DELETE FROM timeline_tags WHERE item_id=? AND tag=?`, itemID, tag)
	return err
}

// ChangesAfter returns changes after per-origin cursors, up to limit total.
func (s *SQLiteStore) ChangesAfter(ctx context.Context, cursors map[string]uint64, limit int) ([]TagChange, error) {
	if limit <= 0 {
		return nil, fmt.Errorf("change limit must be positive")
	}
	rows, err := s.db.QueryContext(ctx, `SELECT DISTINCT origin_id FROM replication_changes ORDER BY origin_id`)
	if err != nil {
		return nil, err
	}
	var origins []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		origins = append(origins, id)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	var result []TagChange
	for _, origin := range origins {
		remaining := limit - len(result)
		if remaining <= 0 {
			break
		}
		batch, err := s.Changes(ctx, origin, cursors[origin], remaining)
		if err != nil {
			return nil, err
		}
		result = append(result, batch...)
	}
	return result, nil
}

// PeerCursors loads the durable per-peer synchronization cursors for a direction.
func (s *SQLiteStore) PeerCursors(ctx context.Context, peerID, direction string) (map[string]uint64, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT origin_id,sequence FROM replication_peer_cursors WHERE peer_id=? AND direction=?`, peerID, direction)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := map[string]uint64{}
	for rows.Next() {
		var origin string
		var seq uint64
		if err := rows.Scan(&origin, &seq); err != nil {
			return nil, err
		}
		result[origin] = seq
	}
	return result, rows.Err()
}

func (s *SQLiteStore) AdvancePeerCursors(ctx context.Context, peerID, direction string, cursors map[string]uint64) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := savePeerCursors(ctx, tx, peerID, direction, cursors); err != nil {
		return err
	}
	return tx.Commit()
}

func savePeerCursors(ctx context.Context, tx *sql.Tx, peerID, direction string, cursors map[string]uint64) error {
	for origin, seq := range cursors {
		if origin == "" {
			return fmt.Errorf("cursor origin must not be empty")
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO replication_peer_cursors(peer_id,direction,origin_id,sequence) VALUES(?,?,?,?) ON CONFLICT(peer_id,direction,origin_id) DO UPDATE SET sequence=MAX(sequence,excluded.sequence)`, peerID, direction, origin, seq); err != nil {
			return err
		}
	}
	return nil
}

// ApplyRemoteChanges atomically deduplicates and applies remote operations. It
// does not create new local-origin operations, preventing replication echoes.
func (s *SQLiteStore) ApplyRemoteChanges(ctx context.Context, changes []TagChange) error {
	return s.ApplyRemoteChangesAndCursors(ctx, "", changes, nil)
}

// ApplyRemoteChangesAndCursors commits received changes and their peer cursors together.
func (s *SQLiteStore) ApplyRemoteChangesAndCursors(ctx context.Context, peerID string, changes []TagChange, cursors map[string]uint64) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := applyRemoteChangesTx(ctx, tx, changes); err != nil {
		return err
	}
	if peerID != "" {
		if err := savePeerCursors(ctx, tx, peerID, "received", cursors); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func applyRemoteChangesTx(ctx context.Context, tx *sql.Tx, changes []TagChange) error {
	for _, c := range changes {
		if c.TargetType == "" {
			c.TargetType = "tag"
		}
		validOperation := c.Operation == "ADD" || c.Operation == "REMOVE"
		if c.TargetType == "comment" {
			validOperation = validOperation || c.Operation == "EDIT"
		}
		if c.MutationID == "" || c.OriginID == "" || c.Sequence == 0 || c.ItemID == "" || (c.TargetType == "tag" && strings.TrimSpace(c.Tag) == "") || (c.TargetType != "tag" && c.TargetType != "comment") || !validOperation {
			return fmt.Errorf("invalid annotation change")
		}
		var duplicate int
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM replication_changes WHERE mutation_id=?`, c.MutationID).Scan(&duplicate); err != nil {
			return err
		}
		if duplicate != 0 {
			continue
		}
		var lastSequence uint64
		if err := tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(sequence),0) FROM replication_changes WHERE origin_id=?`, c.OriginID).Scan(&lastSequence); err != nil {
			return err
		}
		if c.Sequence != lastSequence+1 {
			return fmt.Errorf("non-contiguous sequence for origin %q: got %d after %d", c.OriginID, c.Sequence, lastSequence)
		}
		observed, err := json.Marshal(c.ObservedAddIDs)
		if err != nil {
			return err
		}
		created := c.CreatedAt
		if created.IsZero() {
			created = time.Now().UTC()
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO replication_changes(mutation_id,origin_id,sequence,item_id,tag,operation,observed_add_ids,created_at,target_type) VALUES(?,?,?,?,?,?,?,?,?)`, c.MutationID, c.OriginID, c.Sequence, c.ItemID, c.Tag, c.Operation, string(observed), created.UTC().Format(time.RFC3339Nano), c.TargetType); err != nil {
			return err
		}
		if c.TargetType == "comment" {
			if err := applyCommentChangeTx(ctx, tx, c, created.UTC()); err != nil {
				return err
			}
			continue
		}
		if c.Operation == "ADD" {
			if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO tag_adds(add_id,item_id,tag) VALUES(?,?,?)`, c.MutationID, c.ItemID, c.Tag); err != nil {
				return err
			}
		} else {
			for _, id := range c.ObservedAddIDs {
				if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO tag_removals(remove_id,add_id) VALUES(?,?)`, c.MutationID, id); err != nil {
					return err
				}
			}
		}
		if err := refreshVisibleTag(ctx, tx, c.ItemID, c.Tag); err != nil {
			return err
		}
	}
	return nil
}
