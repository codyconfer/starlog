package servers

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"net"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/codyconfer/starlog/cli/internal/timeline"
	"github.com/quic-go/quic-go/http3"
)

func TestReplicationHTTP3(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	open := func() *timeline.SQLiteStore {
		t.Helper()
		s, err := timeline.OpenSQLite(":memory:")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = s.Close() })
		return s
	}
	src, dst := open(), open()
	from := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	to := from.Add(time.Second)
	end := from.Add(time.Minute)
	item := timeline.Item{ID: "test:1", Source: "test", SearchKeyword: "pr", Title: "example", StartAt: from.Add(time.Nanosecond), EndAt: &end, UpdatedAt: &end, People: []string{"person"}, Tags: []string{"tag"}, Detail: "details"}
	seed := []timeline.Item{item, {ID: "excluded", StartAt: to}, {ID: "before", StartAt: from.Add(-time.Nanosecond)}}
	if err := src.Upsert(ctx, seed); err != nil {
		t.Fatal(err)
	}
	certServer := httptest.NewTLSServer(http.NotFoundHandler())
	cert := certServer.TLS.Certificates[0]
	roots := x509.NewCertPool()
	roots.AddCert(certServer.Certificate())
	certServer.Close()
	udp, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	handler := ReplicationHTTP{Store: src, Token: "secret"}.Handler()
	srv := &http3.Server{TLSConfig: &tls.Config{Certificates: []tls.Certificate{cert}}, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.ProtoMajor != 3 || r.TLS == nil {
			t.Error("request did not arrive over TLS HTTP/3")
		}
		handler.ServeHTTP(w, r)
	})}
	done := make(chan struct{})
	go func() { defer close(done); _ = srv.Serve(udp) }()
	t.Cleanup(func() { _ = srv.Close(); _ = udp.Close(); <-done })
	endpoint := "https://" + udp.LocalAddr().String()
	tlsConfig := &tls.Config{RootCAs: roots}
	if err := Replicate(ctx, endpoint, "wrong", from, to, dst, tlsConfig); err == nil || !strings.Contains(err.Error(), "401") {
		t.Fatalf("expected unauthorized, got %v", err)
	}
	if err := Replicate(ctx, endpoint, "secret", from, to, dst, &tls.Config{RootCAs: x509.NewCertPool()}); err == nil {
		t.Fatal("accepted an untrusted certificate")
	}
	pull := func() {
		t.Helper()
		if err := Replicate(ctx, endpoint, "secret", from, to, dst, tlsConfig); err != nil {
			t.Fatal(err)
		}
		got, err := dst.Read(ctx, from.Add(-time.Second), to.Add(time.Second))
		if err != nil || !reflect.DeepEqual(got, []timeline.Item{item}) {
			t.Fatalf("got %+v, %v; want %+v", got, err, item)
		}
	}
	pull()
	item.Tags = nil
	item.Title = "updated"
	if err := src.Upsert(ctx, []timeline.Item{item}); err != nil {
		t.Fatal(err)
	}
	pull()
	if err := src.SetTags(ctx, item.ID, []string{"server-tag"}); err != nil {
		t.Fatal(err)
	}
	if err := dst.SetTags(ctx, item.ID, []string{"client-tag"}); err != nil {
		t.Fatal(err)
	}
	if err := SyncChanges(ctx, endpoint, "secret", dst, tlsConfig); err != nil {
		t.Fatal(err)
	}
	// Re-running sync should use durable cursors and leave the merged state unchanged.
	if err := SyncChanges(ctx, endpoint, "secret", dst, tlsConfig); err != nil {
		t.Fatal(err)
	}
	for _, store := range []*timeline.SQLiteStore{src, dst} {
		tags, err := store.Tags(ctx, item.ID)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(tags, []string{"client-tag", "server-tag"}) {
			t.Fatalf("bidirectional tags: %#v", tags)
		}
	}
}
