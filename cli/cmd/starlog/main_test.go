package main

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"

	"github.com/codyconfer/starlog/cli/internal/config"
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

func TestRunSubcommandFailure(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := run(t.Context(), &stdout, &stderr, 0, []string{"replicate"}); code != 1 || !strings.HasPrefix(stderr.String(), "usage: starlog replicate ") || stdout.Len() != 0 {
		t.Fatalf("run = %d, stdout %q, stderr %q; want replication usage error", code, &stdout, &stderr)
	}
}
