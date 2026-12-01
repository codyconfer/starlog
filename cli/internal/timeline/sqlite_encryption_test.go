package timeline

import (
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/go-keyring/keyring"
	_ "github.com/mutecomm/go-sqlcipher/v4"
)

type failingKeyProvider struct{ err error }

func (p failingKeyProvider) GetKey(string) ([]byte, error) { return nil, p.err }
func (p failingKeyProvider) SetKey(string, []byte) error   { return p.err }

func TestOpenSQLiteEncryptsAndReopensExistingPlaintextDatabase(t *testing.T) {
	path := filepath.Join(t.TempDir(), "timeline.db")
	legacy, err := sql.Open("sqlite3", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := legacy.Exec(`CREATE TABLE saved_views (name TEXT PRIMARY KEY, query TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	if _, err := legacy.Exec(`INSERT INTO saved_views(name, query) VALUES('legacy', 'tag:old')`); err != nil {
		t.Fatal(err)
	}
	if err := legacy.Close(); err != nil {
		t.Fatal(err)
	}

	keys := &testKeyProvider{keys: map[string][]byte{}}
	store, err := OpenSQLiteWithKeyProvider(path, keys)
	if err != nil {
		t.Fatal(err)
	}
	views, err := store.Views(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(views) != 1 || views[0].Name != "legacy" || views[0].Query != "tag:old" {
		t.Fatalf("legacy data was not preserved: %#v", views)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}

	plain, err := isPlainSQLite(path)
	if err != nil || plain {
		t.Fatalf("expected encrypted database, plaintext=%v err=%v", plain, err)
	}
	if _, err := os.Stat(path + ".plaintext.bak"); !os.IsNotExist(err) {
		t.Fatalf("plaintext migration backup still exists or could not be inspected: %v", err)
	}

	reopened, err := OpenSQLiteWithKeyProvider(path, keys)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	views, err = reopened.Views(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(views) != 1 || views[0].Name != "legacy" {
		t.Fatalf("encrypted data was not preserved after reopen: %#v", views)
	}
}

func TestOpenSQLiteRejectsWrongKeyWithoutReplacingDatabase(t *testing.T) {
	path := filepath.Join(t.TempDir(), "timeline.db")
	keys := &testKeyProvider{keys: map[string][]byte{}}
	store, err := OpenSQLiteWithKeyProvider(path, keys)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	wrong := &testKeyProvider{keys: map[string][]byte{}}
	if err := wrong.SetKey(path, make([]byte, 32)); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenSQLiteWithKeyProvider(path, wrong); err == nil {
		t.Fatal("expected incorrect key to fail")
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != string(before) {
		t.Fatal("opening with an incorrect key modified the database")
	}
}

func TestOpenSQLiteFailsClosedWhenKeyStoreUnavailable(t *testing.T) {
	path := filepath.Join(t.TempDir(), "timeline.db")
	if _, err := OpenSQLiteWithKeyProvider(path, failingKeyProvider{err: keyring.ErrUnavailable}); !errors.Is(err, keyring.ErrUnavailable) {
		t.Fatalf("expected keyring unavailable error, got %v", err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("database was created without an OS keychain key: %v", err)
	}
}

func TestOpenSQLiteRefusesUnknownDatabaseWithoutKey(t *testing.T) {
	path := filepath.Join(t.TempDir(), "unknown.db")
	if err := os.WriteFile(path, []byte("not a sqlite database"), 0600); err != nil {
		t.Fatal(err)
	}
	_, err := OpenSQLiteWithKeyProvider(path, &testKeyProvider{keys: map[string][]byte{}})
	if err == nil {
		t.Fatal("expected missing key or invalid database error")
	}
}
