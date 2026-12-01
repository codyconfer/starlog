package config

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func setUserConfigDir(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	switch runtime.GOOS {
	case "windows":
		t.Setenv("AppData", root)
	case "darwin", "ios":
		t.Setenv("HOME", root)
		root = filepath.Join(root, "Library", "Application Support")
	case "plan9":
		t.Setenv("home", root)
		root = filepath.Join(root, "lib")
	default:
		t.Setenv("XDG_CONFIG_HOME", root)
	}
	return filepath.Join(root, "starlog")
}

func TestConfigPathPrecedence(t *testing.T) {
	defaultDir := setUserConfigDir(t)
	t.Setenv("STARLOG_CONFIG", "")
	if cfg, err := Load(""); err != nil || cfg != (Config{}) {
		t.Fatalf("Load of missing config = %+v, %v; want zero values", cfg, err)
	}
	defaultCfg := Config{Address: "default"}
	if err := Save("", defaultCfg); err != nil {
		t.Fatal(err)
	}
	defaultPath := filepath.Join(defaultDir, "config.json")
	assertConfig(t, defaultPath, defaultCfg)

	envPath := filepath.Join(t.TempDir(), "env", "config.json")
	t.Setenv("STARLOG_CONFIG", envPath)
	envCfg := Config{Address: "environment"}
	if err := Save("", envCfg); err != nil {
		t.Fatal(err)
	}
	assertConfig(t, envPath, envCfg)
	assertConfig(t, "", envCfg)

	explicitPath := filepath.Join(t.TempDir(), "explicit.json")
	explicitCfg := Config{Address: "explicit"}
	if err := Save(explicitPath, explicitCfg); err != nil {
		t.Fatal(err)
	}
	assertConfig(t, explicitPath, explicitCfg)
	assertConfig(t, "", envCfg)
	assertConfig(t, defaultPath, defaultCfg)
}

func TestResolveDatabasePath(t *testing.T) {
	defaultDir := setUserConfigDir(t)
	explicit := filepath.Join(t.TempDir(), "missing", "custom.db")
	if got, err := ResolveDatabasePath(explicit); err != nil || got != explicit {
		t.Fatalf("ResolveDatabasePath(%q) = %q, %v; want unchanged path", explicit, got, err)
	}
	for _, dir := range []string{defaultDir, filepath.Dir(explicit)} {
		if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("stat %q: got %v; want directory to remain absent", dir, err)
		}
	}
	want := filepath.Join(defaultDir, "timeline.db")
	if got, err := ResolveDatabasePath(""); err != nil || got != want {
		t.Fatalf("ResolveDatabasePath(empty) = %q, %v; want %q", got, err, want)
	}
	if info, err := os.Stat(defaultDir); err != nil || !info.IsDir() {
		t.Fatalf("default directory %q was not created: %v", defaultDir, err)
	}
}

func assertConfig(t *testing.T, path string, want Config) {
	t.Helper()
	if got, err := Load(path); err != nil || got != want {
		t.Fatalf("Load(%q) = %+v, %v; want %+v", path, got, err, want)
	}
}
