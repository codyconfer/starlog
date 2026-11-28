package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/codyconfer/starlog/cli/internal/config"
	"github.com/codyconfer/starlog/cli/internal/timeline"
	"github.com/codyconfer/starlog/cli/plugins/connectors"
	"github.com/codyconfer/starlog/cli/plugins/servers"
)

func main() {
	httpEnabled := flag.Bool("http", false, "start the HTTP timeline server")
	flag.Parse()
	if !*httpEnabled {
		fmt.Fprintln(os.Stderr, "select the server with -http")
		os.Exit(2)
	}
	cfg, err := config.Load("")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	registry := connectors.DemoRegistry(time.Now())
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
					syncCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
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
	if *httpEnabled {
		addr := cfg.Address
		if addr == "" {
			addr = os.Getenv("STARLOG_ADDR")
		}
		if addr == "" {
			addr = "127.0.0.1:8765"
		}
		srv := &http.Server{Addr: addr, Handler: servers.TimelineHTTP{Registry: registry, Store: store, Token: cfg.Token}.Handler(), ReadHeaderTimeout: 5 * time.Second}
		wg.Add(1)
		go func() {
			defer wg.Done()
			fmt.Fprintln(os.Stderr, "HTTP server listening on", addr)
			err := srv.ListenAndServe()
			if err != nil && !errors.Is(err, http.ErrServerClosed) {
				errs <- err
			}
			<-ctx.Done()
			shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_ = srv.Shutdown(shutdown)
		}()
	}
	select {
	case err := <-errs:
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			stop()
		}
	case <-ctx.Done():
	}
	stop()
	wg.Wait()
}
