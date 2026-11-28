package main

import (
	"context"
	"crypto/tls"
	"errors"
	"flag"
	"fmt"
	"net"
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
	"github.com/quic-go/quic-go/http3"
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
	var cert tls.Certificate
	if *quicAddr != "" {
		if cfg.Token == "" || *certFile == "" || *keyFile == "" {
			fmt.Fprintln(os.Stderr, "QUIC requires a configured token, -tls-cert, and -tls-key")
			os.Exit(2)
		}
		cert, err = tls.LoadX509KeyPair(*certFile, *keyFile)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(2)
		}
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
	var udp net.PacketConn
	if *quicAddr != "" {
		udp, err = net.ListenPacket("udp", *quicAddr)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		defer udp.Close()
	}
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
		}()
		wg.Go(func() { shutdownOnCancel(ctx, srv.Shutdown, srv.Close) })
	}
	if udp != nil {
		srv := &http3.Server{
			TLSConfig:   &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS13},
			Handler:     servers.ReplicationHTTP{Store: store, Token: cfg.Token}.Handler(),
			IdleTimeout: 30 * time.Second,
		}
		wg.Go(func() {
			fmt.Fprintln(os.Stderr, "HTTP/3 replication listening on", udp.LocalAddr())
			if err := srv.Serve(udp); err != nil && !errors.Is(err, http.ErrServerClosed) {
				errs <- err
			}
		})
		wg.Go(func() { shutdownOnCancel(ctx, srv.Shutdown, srv.Close) })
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
