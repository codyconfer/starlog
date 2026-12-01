package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/codyconfer/starlog/cli/internal/config"
	"github.com/codyconfer/starlog/cli/internal/timeline"
	"github.com/codyconfer/starlog/cli/plugins/connectors"
	"github.com/codyconfer/starlog/cli/plugins/servers"
	"github.com/go-keyring/keyring"
)

func main() {
	httpEnabled := flag.Bool("http", false, "start the HTTP timeline server")
	quicAddr := flag.String("quic", "", "enable HTTP/3 replication on this UDP host:port")
	certFile := flag.String("tls-cert", "", "HTTP/3 TLS certificate PEM")
	keyFile := flag.String("tls-key", "", "HTTP/3 TLS private key PEM")
	flag.Parse()
	if !*httpEnabled && *quicAddr == "" {
		fmt.Fprintln(os.Stderr, "select a server with -http or -quic host:port")
		os.Exit(2)
	}
	cfg, err := config.Load("")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	quic, err := newReplicationServer(*quicAddr, *certFile, *keyFile)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	if cfg.ActionToken != "" && cfg.ActionToken == cfg.Token {
		fmt.Fprintln(os.Stderr, "action_token must differ from the replication token")
		os.Exit(2)
	}
	configDir, err := os.UserConfigDir()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	deviceAuth, err := servers.NewDeviceAuth(configDir + string(os.PathSeparator) + "starlog" + string(os.PathSeparator) + "device_tokens.json")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	startDeviceApprovalConsole(deviceAuth)
	registry := connectors.DemoRegistry(time.Now())
	if cfg.GitHubUser != "" {
		if token, err := exec.Command("gh", "auth", "token").Output(); err == nil && len(token) > 0 {
			if err := registry.Register(connectors.NewGitHub(strings.TrimSpace(string(token)), cfg.GitHubUser)); err != nil {
				fmt.Fprintln(os.Stderr, err)
				os.Exit(2)
			}
		}
	}
	if cfg.GoogleTasksListID != "" {
		token := os.Getenv("STARLOG_GOOGLE_TASKS_ACCESS_TOKEN")
		if token == "" {
			if stored, err := keyring.Get("Starlog Connectors", "google-tasks-access-token"); err == nil {
				token = string(stored)
			}
		}
		google, err := connectors.NewGoogleTasks(cfg.GoogleTasksListID, token)
		if err == nil {
			err = registry.Register(google)
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(2)
		}
	}
	storePath := cfg.DatabasePath
	if storePath == "" {
		dir, err := os.UserConfigDir()
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(2)
		}
		storePath = dir + string(os.PathSeparator) + "starlog" + string(os.PathSeparator) + "timeline.db"
		if err := os.MkdirAll(dir+string(os.PathSeparator)+"starlog", 0700); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(2)
		}
	}
	store, err := timeline.OpenSQLite(storePath)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	defer store.Close()
	syncCtx, syncCancel := context.WithTimeout(context.Background(), 20*time.Second)
	if err := store.Sync(syncCtx, registry, time.Now().Add(-48*time.Hour), time.Now().Add(48*time.Hour)); err != nil {
		fmt.Fprintln(os.Stderr, "sync warning:", err)
	}
	syncCancel()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	interval := time.Duration(cfg.SyncIntervalSeconds) * time.Second
	if interval > 0 {
		wgSync := make(chan struct{})
		go func() {
			defer close(wgSync)
			ticker := time.NewTicker(interval)
			defer ticker.Stop()
			for {
				select {
				case <-ticker.C:
					syncCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
					if err := store.Sync(syncCtx, registry, time.Now().Add(-48*time.Hour), time.Now().Add(48*time.Hour)); err != nil {
						fmt.Fprintln(os.Stderr, "sync warning:", err)
					}
					cancel()
				case <-ctx.Done():
					return
				}
			}
		}()
		defer func() { <-wgSync }()
	}
	errs := make(chan error, 2)
	var wg sync.WaitGroup
	start := func(serve func() error, shutdown func(context.Context) error, closeServer func() error) {
		wg.Go(func() {
			if err := serve(); err != nil && !errors.Is(err, http.ErrServerClosed) {
				errs <- err
			}
		})
		wg.Go(func() { shutdownOnCancel(ctx, shutdown, closeServer) })
	}
	if *httpEnabled {
		addr := cfg.Address
		if addr == "" {
			addr = os.Getenv("STARLOG_ADDR")
		}
		if addr == "" {
			addr = "127.0.0.1:8765"
		}
		srv := &http.Server{Addr: addr, Handler: servers.TimelineHTTP{Registry: registry, Store: store, Token: cfg.Token, DeviceAuth: deviceAuth}.Handler(), ReadHeaderTimeout: 5 * time.Second}
		fmt.Fprintln(os.Stderr, "HTTP server listening on", addr)
		start(srv.ListenAndServe, srv.Shutdown, srv.Close)
	}
	if quic != nil {
		quic.Handler = servers.ReplicationHTTP{Store: store, Registry: registry, Token: cfg.Token, ActionToken: cfg.ActionToken, DeviceAuth: deviceAuth}.Handler()
		start(quic.serve, quic.Shutdown, quic.Close)
	}
	var serveErr error
	select {
	case serveErr = <-errs:
	case <-ctx.Done():
	}
	stop()
	wg.Wait()
	if serveErr != nil {
		fmt.Fprintln(os.Stderr, serveErr)
		os.Exit(1)
	}
}

func shutdownOnCancel(ctx context.Context, shutdown func(context.Context) error, closeServer func() error) {
	<-ctx.Done()
	deadline, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if shutdown(deadline) != nil {
		_ = closeServer()
	}
}
