package main

import (
	"context"
	"flag"
	"os"

	"github.com/codyconfer/starlog.cli/internal/starlogcli"
)

func main() {
	days := flag.Int("days", 3, "show timeline entries from the last N days")
	flag.Parse()
	os.Exit(starlogcli.RunWithIO(context.Background(), os.Stdout, os.Stderr, *days, flag.Args()))
}
