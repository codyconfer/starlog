package timeline

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

type SQLiteStore struct{ db *sql.DB }

func OpenSQLite(path string) (*SQLiteStore, error) {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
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
	if _, err = tx.ExecContext(ctx, `DELETE FROM timeline_tags WHERE item_id = ?`, itemID); err != nil {
		return err
	}
	for _, tag := range tags {
		tag = strings.TrimSpace(tag)
		if tag == "" {
			continue
		}
		if _, err = tx.ExecContext(ctx, `INSERT OR IGNORE INTO timeline_tags(item_id, tag) VALUES(?, ?)`, itemID, tag); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *SQLiteStore) Sync(ctx context.Context, registry *Registry, from, to time.Time) error {
	items, errs := registry.FetchAll(ctx, from, to)
	if len(errs) > 0 {
		return fmt.Errorf("fetch connectors: %v", errs[0])
	}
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
		data, err := json.Marshal(item)
		if err != nil {
			return err
		}
		if _, err := stmt.ExecContext(ctx, item.ID, item.Source, item.StartAt.UTC().Format(time.RFC3339Nano), string(data)); err != nil {
			return err
		}
	}
	return tx.Commit()
}
func (s *SQLiteStore) Read(ctx context.Context, from, to time.Time) ([]Item, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT payload FROM timeline_items WHERE start_at >= ? AND start_at < ? ORDER BY start_at DESC`, from.UTC().Format(time.RFC3339Nano), to.UTC().Format(time.RFC3339Nano))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var items []Item
	for rows.Next() {
		var payload string
		if err := rows.Scan(&payload); err != nil {
			return nil, err
		}
		var item Item
		if err := json.Unmarshal([]byte(payload), &item); err != nil {
			return nil, err
		}
		item.Tags, err = s.Tags(ctx, item.ID)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}
