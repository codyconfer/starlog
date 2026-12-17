package starlogcli

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/codyconfer/starlog.cli/internal/config"
	"github.com/codyconfer/starlog.cli/plugins/servers"
)

func replicateCommand(args []string) error {
	flags := flag.NewFlagSet("replicate", flag.ContinueOnError)
	days := flags.Int("days", 3, "pull the last N days (1–366)")
	ca := flags.String("ca", "", "additional trusted CA certificate (PEM)")
	changes := flags.Bool("changes", false, "exchange bidirectional tag changes instead of pulling a snapshot")
	if err := flags.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return nil
		}
		return err
	}
	if flags.NArg() != 1 || (!*changes && (*days < 1 || *days > 366)) {
		return fmt.Errorf("usage: starlog replicate [-days 1..366] [-ca root.pem] [-changes] https://host:port")
	}
	cfg, err := config.Load("")
	if err != nil {
		return err
	}
	if cfg.Token == "" {
		return fmt.Errorf("set token in the Starlog config before replicating")
	}
	tlsConfig, err := quicClientTLS(*ca)
	if err != nil {
		return err
	}
	store, err := openStore(cfg.DatabasePath)
	if err != nil {
		return err
	}
	defer func() { _ = store.Close() }()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if *changes {
		return servers.SyncChanges(ctx, flags.Arg(0), cfg.Token, store, tlsConfig)
	}
	now := time.Now()
	return servers.Replicate(ctx, flags.Arg(0), cfg.Token, now.Add(-time.Duration(*days)*24*time.Hour), now, store, tlsConfig)
}

func quicClientTLS(ca string) (*tls.Config, error) {
	if ca == "" {
		return nil, nil
	}
	pem, err := os.ReadFile(ca)
	if err != nil {
		return nil, err
	}
	roots, err := x509.SystemCertPool()
	if err != nil {
		return nil, err
	}
	if !roots.AppendCertsFromPEM(pem) {
		return nil, fmt.Errorf("no certificate found in %s", ca)
	}
	return &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS13}, nil
}
