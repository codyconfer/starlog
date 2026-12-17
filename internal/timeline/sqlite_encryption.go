package timeline

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/go-keyring/keyring"
)

const keyringService = "Starlog Timeline"

// DatabaseKeyProvider stores the random key used to encrypt one database.
type DatabaseKeyProvider interface {
	GetKey(databasePath string) ([]byte, error)
	SetKey(databasePath string, key []byte) error
}

type osKeyProvider struct{}

func (osKeyProvider) GetKey(path string) ([]byte, error) {
	return keyring.Get(keyringService, path)
}

func (osKeyProvider) SetKey(path string, key []byte) error {
	return keyring.Set(keyringService, path, key)
}

// OpenSQLiteWithKeyProvider opens an encrypted timeline database using the
// provided key store. It is exported to allow deterministic tests and custom
// credential vault integrations; normal applications should use OpenSQLite.
func OpenSQLiteWithKeyProvider(path string, keys DatabaseKeyProvider) (*SQLiteStore, error) {
	if keys == nil {
		return nil, fmt.Errorf("database key provider is required")
	}
	if path == ":memory:" {
		var key [32]byte
		if _, err := rand.Read(key[:]); err != nil {
			return nil, fmt.Errorf("generate in-memory database key: %w", err)
		}
		name, err := randomID()
		if err != nil {
			return nil, err
		}
		return openSQLiteDB(encryptedDSN("file:starlog-"+name+"?mode=memory&cache=shared", key[:]))
	}

	path, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("resolve database path: %w", err)
	}
	backupPath := path + ".plaintext.bak"
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		if _, backupErr := os.Stat(backupPath); backupErr == nil {
			// Recover an interrupted cutover before retrying the migration.
			if err := os.Rename(backupPath, path); err != nil {
				return nil, fmt.Errorf("recover plaintext database backup: %w", err)
			}
		}
	}

	key, err := keys.GetKey(path)
	if err != nil && !errors.Is(err, keyring.ErrNotFound) {
		return nil, fmt.Errorf("read database key from OS keychain: %w", err)
	}
	if errors.Is(err, keyring.ErrNotFound) {
		plain, plainErr := isPlainSQLite(path)
		if plainErr != nil && !errors.Is(plainErr, os.ErrNotExist) {
			return nil, fmt.Errorf("inspect database before key creation: %w", plainErr)
		}
		if plainErr == nil && !plain {
			return nil, fmt.Errorf("database %q is not plaintext SQLite and has no keychain key; refusing to create a replacement key", path)
		}
		key = make([]byte, 32)
		if _, err := rand.Read(key); err != nil {
			return nil, fmt.Errorf("generate database key: %w", err)
		}
		if err := keys.SetKey(path, key); err != nil {
			return nil, fmt.Errorf("store database key in OS keychain: %w", err)
		}
	}
	if len(key) != 32 {
		return nil, fmt.Errorf("database key in OS keychain has invalid length %d", len(key))
	}

	plain, err := isPlainSQLite(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("inspect timeline database: %w", err)
	}
	if plain {
		if err := migratePlainSQLite(path, key); err != nil {
			return nil, fmt.Errorf("encrypt existing timeline database: %w", err)
		}
	}

	store, err := openSQLiteDB(encryptedDSN(path, key))
	if err != nil {
		return nil, err
	}
	if err := os.Chmod(path, 0600); err != nil {
		store.Close()
		return nil, fmt.Errorf("restrict database file permissions: %w", err)
	}
	// A backup can remain only if the process stopped after the encrypted file
	// was installed. Remove it only after successfully opening the encrypted DB.
	if err := os.Remove(backupPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		store.Close()
		return nil, fmt.Errorf("remove plaintext database backup %q: %w", backupPath, err)
	}
	return store, nil
}

func sqliteURI(path string) string {
	if strings.HasPrefix(path, "file:") {
		return path
	}
	return (&url.URL{Scheme: "file", Path: filepath.ToSlash(path)}).String()
}

func encryptedDSN(path string, key []byte) string {
	path = sqliteURI(path)
	q := url.Values{}
	q.Set("_pragma_key", hex.EncodeToString(key))
	separator := "?"
	if strings.Contains(path, "?") {
		separator = "&"
	}
	return path + separator + q.Encode()
}

func isPlainSQLite(path string) (bool, error) {
	f, err := os.Open(path)
	if err != nil {
		return false, err
	}
	defer f.Close()
	var header [16]byte
	n, err := f.Read(header[:])
	if errors.Is(err, io.EOF) && n == 0 {
		return true, nil
	}
	if err != nil && n == 0 {
		return false, err
	}
	if n == 0 {
		return true, nil // Empty files are valid legacy SQLite databases.
	}
	return n == len(header) && string(header[:]) == "SQLite format 3\x00", nil
}

func migratePlainSQLite(path string, key []byte) error {
	tempPath := path + ".sqlcipher-migrating"
	if err := os.Remove(tempPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("remove stale migration file: %w", err)
	}
	defer os.Remove(tempPath)

	source, err := sql.Open("sqlite3", sqliteURI(path)) // No key: source is legacy plaintext.
	if err != nil {
		return err
	}
	source.SetMaxOpenConns(1)
	defer source.Close()
	if err := source.Ping(); err != nil {
		return fmt.Errorf("open legacy database: %w", err)
	}
	if _, err := source.Exec(`PRAGMA wal_checkpoint(TRUNCATE)`); err != nil {
		return fmt.Errorf("checkpoint legacy database: %w", err)
	}
	attachStmt, err := source.Prepare(`ATTACH DATABASE ? AS encrypted KEY ?`)
	if err != nil {
		return fmt.Errorf("prepare encrypted migration target: %w", err)
	}
	_, attachErr := attachStmt.Exec(tempPath, hex.EncodeToString(key))
	closeAttachErr := attachStmt.Close()
	if attachErr != nil {
		return fmt.Errorf("attach encrypted migration target: %w", attachErr)
	}
	if closeAttachErr != nil {
		return fmt.Errorf("close encrypted migration statement: %w", closeAttachErr)
	}
	if _, err := source.Exec(`SELECT sqlcipher_export('encrypted')`); err != nil {
		return fmt.Errorf("export legacy database: %w", err)
	}
	if _, err := source.Exec(`DETACH DATABASE encrypted`); err != nil {
		return fmt.Errorf("detach encrypted migration target: %w", err)
	}
	if err := source.Close(); err != nil {
		return fmt.Errorf("close legacy database: %w", err)
	}
	if err := os.Chmod(tempPath, 0600); err != nil {
		return fmt.Errorf("restrict encrypted migration file permissions: %w", err)
	}

	check, err := sql.Open("sqlite3", encryptedDSN(tempPath, key))
	if err != nil {
		return err
	}
	check.SetMaxOpenConns(1)
	var objects int
	checkErr := check.QueryRow(`SELECT count(*) FROM sqlite_master`).Scan(&objects)
	if checkErr == nil && objects == 0 {
		checkErr = fmt.Errorf("exported database has no schema objects")
	}
	if checkErr == nil {
		var integrity string
		checkErr = check.QueryRow(`PRAGMA integrity_check`).Scan(&integrity)
		if checkErr == nil && integrity != "ok" {
			checkErr = fmt.Errorf("integrity check failed: %s", integrity)
		}
	}
	closeErr := check.Close()
	if checkErr != nil {
		return fmt.Errorf("verify encrypted migration: %w", checkErr)
	}
	if closeErr != nil {
		return fmt.Errorf("close verified migration: %w", closeErr)
	}

	backupPath := path + ".plaintext.bak"
	if _, err := os.Stat(backupPath); err == nil {
		return fmt.Errorf("plaintext backup already exists at %q; refusing to overwrite", backupPath)
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := os.Rename(path, backupPath); err != nil {
		return fmt.Errorf("preserve legacy database: %w", err)
	}
	if err := os.Rename(tempPath, path); err != nil {
		_ = os.Rename(backupPath, path)
		return fmt.Errorf("install encrypted database: %w", err)
	}
	return nil
}
