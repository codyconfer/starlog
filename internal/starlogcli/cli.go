package starlogcli

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/codyconfer/starlog.cli/internal/config"
)

func Run(days int, args []string) int {
	return run(context.Background(), io.Discard, io.Discard, days, args)
}

func RunWithIO(ctx context.Context, stdout, stderr io.Writer, days int, args []string) int {
	return run(ctx, stdout, stderr, days, args)
}

func run(ctx context.Context, stdout, stderr io.Writer, days int, args []string) int {
	report := func(code int, err error) int {
		if err == nil {
			return 0
		}
		_, _ = fmt.Fprintln(stderr, err)
		return code
	}

	refresh := false
	if len(args) > 0 {
		switch args[0] {
		case "replicate":
			return report(1, replicateCommand(args[1:]))
		case "actions":
			return report(1, actionsCommand(args[1:]))
		case "connect":
			return report(1, connectCommand(args[1:]))
		case "register":
			return report(1, registerCommand(args[1:]))
		}
		if strings.EqualFold(args[0], "tag") {
			if len(args) < 2 {
				_, _ = fmt.Fprintln(stderr, "usage: starlog tag <item-id> [tag ...]")
				return 2
			}
			return report(1, tagCommand(ctx, stdout, args[1:]))
		}
		refresh = strings.EqualFold(args[0], "refresh")
	}
	if days < 1 {
		_, _ = fmt.Fprintln(stderr, "days must be at least 1")
		return 2
	}
	cfg, err := config.Load("")
	if err != nil {
		return report(2, err)
	}
	return report(1, runTimeline(ctx, stdout, stderr, cfg, days, refresh))
}
