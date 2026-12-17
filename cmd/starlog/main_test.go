package main

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"

	"github.com/codyconfer/starlog/internal/config"
)

func TestRunUsageErrors(t *testing.T) {
	for _, tc := range []struct {
		name string
		days int
		args []string
		want string
	}{
		{name: "invalid days", days: 0, want: "days must be at least 1\n"},
		{name: "missing tag ID", days: 0, args: []string{"TAG"}, want: "usage: starlog tag <item-id> [tag ...]\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			if code := run(t.Context(), &stdout, &stderr, tc.days, tc.args); code != 2 || stderr.String() != tc.want || stdout.Len() != 0 {
				t.Fatalf("run = %d, stdout %q, stderr %q; want usage error %q", code, &stdout, &stderr, tc.want)
			}
		})
	}
}

func TestRunRefresh(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	t.Setenv("STARLOG_CONFIG", path)
	if err := config.Save(path, config.Config{DatabasePath: ":memory:"}); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	if code := run(t.Context(), &stdout, &stderr, 3, []string{"REFRESH"}); code != 0 || stdout.String() != "Timeline refreshed\n" || stderr.Len() != 0 {
		t.Fatalf("run = %d, stdout %q, stderr %q; want successful refresh", code, &stdout, &stderr)
	}
}

func TestConfigClearRestoresDefaultConfig(t *testing.T) {
	path := filepath.Join(t.TempDir(), "custom-config.json")
	t.Setenv("STARLOG_CONFIG", path)
	if err := config.Save(path, config.Config{Address: "127.0.0.1:1234", GoogleTasksListID: "list"}); err != nil {
		t.Fatal(err)
	}
	if err := configCommand([]string{"--clear"}); err != nil {
		t.Fatal(err)
	}
	got, err := config.Load(path)
	if err != nil || got != (config.Config{}) {
		t.Fatalf("config after --clear = %+v, %v; want defaults", got, err)
	}
}

func TestConfigClearRejectsUnknownOptions(t *testing.T) {
	if err := configCommand([]string{"--unknown"}); err == nil || err.Error() != "usage: starlog config [--clear]" {
		t.Fatalf("configCommand error = %v", err)
	}
}

func TestRunConfigRequiresEditor(t *testing.T) {
	t.Setenv("EDITOR", "")
	var stdout, stderr bytes.Buffer
	if code := run(t.Context(), &stdout, &stderr, 3, []string{"config"}); code != 1 || stderr.String() != "EDITOR is not set; set it to your preferred text editor\n" || stdout.Len() != 0 {
		t.Fatalf("run = %d, stdout %q, stderr %q; want missing-editor error", code, &stdout, &stderr)
	}
}

func TestRunSubcommandFailure(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := run(t.Context(), &stdout, &stderr, 0, []string{"replicate"}); code != 1 || !strings.HasPrefix(stderr.String(), "usage: starlog replicate ") || stdout.Len() != 0 {
		t.Fatalf("run = %d, stdout %q, stderr %q; want replication usage error", code, &stdout, &stderr)
	}
}
