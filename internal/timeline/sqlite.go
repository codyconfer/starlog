package timeline

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	_ "github.com/mutecomm/go-sqlcipher/v4"
)

type SQLiteStore struct{ db *sql.DB }

func OpenSQLite(path string) (*SQLiteStore, error) {
	return OpenSQLiteWithKeyProvider(path, osKeyProvider{})
}

func openSQLiteDB(path string) (*SQLiteStore, error) {
	db, err := sql.Open("sqlite3", path)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if err := db.Ping(); err != nil {
		db.Close()
		return nil, fmt.Errorf("open timeline database: %w", err)
	}
	if _, err := db.Exec(`CREATE TABLE IF NOT EXISTS timeline_items (id TEXT PRIMARY KEY, source TEXT NOT NULL, start_at TEXT NOT NULL, payload TEXT NOT NULL)`); err != nil {
		db.Close()
		return nil, fmt.Errorf("initialize timeline database: %w", err)
	}
	if _, err := db.Exec(`CREATE TABLE IF NOT EXISTS timeline_tags (item_id TEXT NOT NULL, tag TEXT NOT NULL, PRIMARY KEY(item_id, tag))`); err != nil {
		db.Close()
		return nil, fmt.Errorf("initialize timeline tags: %w", err)
	}
	if _, err := db.Exec(`CREATE TABLE IF NOT EXISTS saved_views (name TEXT PRIMARY KEY, query TEXT NOT NULL)`); err != nil {
		db.Close()
		return nil, fmt.Errorf("initialize saved views: %w", err)
	}
	if err := initializeChangeTracking(db); err != nil {
		db.Close()
		return nil, fmt.Errorf("initialize tag change tracking: %w", err)
	}
	return &SQLiteStore{db: db}, nil
}
func (s *SQLiteStore) Close() error { return s.db.Close() }

type View struct{ Name, Query string }

func (s *SQLiteStore) Views(ctx context.Context) ([]View, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT name, query FROM saved_views ORDER BY name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var views []View
	for rows.Next() {
		var v View
		if err := rows.Scan(&v.Name, &v.Query); err != nil {
			return nil, err
		}
		views = append(views, v)
	}
	return views, rows.Err()
}

func (s *SQLiteStore) SaveView(ctx context.Context, v View) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO saved_views(name, query) VALUES(?, ?) ON CONFLICT(name) DO UPDATE SET query=excluded.query`, v.Name, v.Query)
	return err
}
func (s *SQLiteStore) Tags(ctx context.Context, itemID string) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT tag FROM timeline_tags WHERE item_id = ? ORDER BY tag`, itemID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var tags []string
	for rows.Next() {
		var tag string
		if err := rows.Scan(&tag); err != nil {
			return nil, err
		}
		tags = append(tags, tag)
	}
	return tags, rows.Err()
}

func (s *SQLiteStore) SetTags(ctx context.Context, itemID string, tags []string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := recordTagSet(ctx, tx, itemID, tags); err != nil {
		return err
	}
	return tx.Commit()
}

func replaceItemTags(ctx context.Context, tx *sql.Tx, itemID string, tags []string) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM timeline_tags WHERE item_id = ?`, itemID); err != nil {
		return err
	}
	for _, tag := range tags {
		tag = strings.TrimSpace(tag)
		if tag == "" {
			continue
		}
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO timeline_tags(item_id, tag) VALUES(?, ?)`, itemID, tag); err != nil {
			return err
		}
	}
	return nil
}

func (s *SQLiteStore) Sync(ctx context.Context, registry *Registry, from, to time.Time) error {
	items, errs := registry.FetchAll(ctx, from, to)
	if len(errs) > 0 {
		return fmt.Errorf("fetch connectors: %w", errs[0])
	}
	return s.writeItems(ctx, items, false)
}

// Upsert applies a replica snapshot, replacing the tags for included items.
func (s *SQLiteStore) Upsert(ctx context.Context, items []Item) error {
	return s.writeItems(ctx, items, true)
}

func (s *SQLiteStore) writeItems(ctx context.Context, items []Item, replaceTags bool) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	stmt, err := tx.PrepareContext(ctx, `INSERT INTO timeline_items(id,source,start_at,payload) VALUES(?,?,?,?) ON CONFLICT(id) DO UPDATE SET source=excluded.source,start_at=excluded.start_at,payload=excluded.payload`)
	if err != nil {
		return err
	}
	defer stmt.Close()
	for _, item := range items {
		if item.ID == "" {
			return fmt.Errorf("timeline item has empty ID")
		}
		data, err := json.Marshal(item)
		if err != nil {
			return err
		}
		if _, err := stmt.ExecContext(ctx, item.ID, item.Source, item.StartAt.UTC().Format(time.RFC3339Nano), string(data)); err != nil {
			return err
		}
		if replaceTags {
			if err := replaceItemTags(ctx, tx, item.ID, item.Tags); err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}

// ActionTarget looks up the server's own copy of the target without local tags.
func (s *SQLiteStore) ActionTarget(ctx context.Context, id string) (Item, error) {
	var payload []byte
	if err := s.db.QueryRowContext(ctx, `SELECT payload FROM timeline_items WHERE id = ?`, id).Scan(&payload); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Item{}, ErrItemNotFound
		}
		return Item{}, err
	}
	var item Item
	if err := json.Unmarshal(payload, &item); err != nil {
		return Item{}, err
	}
	item.Tags = nil
	return item, nil
}

func (s *SQLiteStore) Read(ctx context.Context, from, to time.Time) ([]Item, error) {
	// RFC3339Nano drops trailing zeroes. Sort the UTC suffix before digits
	// so exact seconds and shortened fractions sort in chronological order.
	rows, err := s.db.QueryContext(ctx, `SELECT i.id, i.payload, t.tag
		FROM timeline_items i LEFT JOIN timeline_tags t ON t.item_id = i.id
		WHERE replace(i.start_at, 'Z', '!') >= replace(?, 'Z', '!')
		  AND replace(i.start_at, 'Z', '!') < replace(?, 'Z', '!')
		ORDER BY replace(i.start_at, 'Z', '!') DESC, i.id, t.tag`, from.UTC().Format(time.RFC3339Nano), to.UTC().Format(time.RFC3339Nano))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var items []Item
	for rows.Next() {
		var id, payload string
		var tag sql.NullString
		if err := rows.Scan(&id, &payload, &tag); err != nil {
			return nil, err
		}
		if len(items) == 0 || items[len(items)-1].ID != id {
			var item Item
			if err := json.Unmarshal([]byte(payload), &item); err != nil {
				return nil, err
			}
			item.Tags = nil
			items = append(items, item)
		}
		if tag.Valid {
			item := &items[len(items)-1]
			item.Tags = append(item.Tags, tag.String)
		}
	}
	return items, rows.Err()
}
