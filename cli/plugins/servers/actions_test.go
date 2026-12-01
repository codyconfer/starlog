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
	"sync/atomic"
	"testing"
	"time"

	"github.com/codyconfer/starlog/cli/internal/timeline"
	"github.com/quic-go/quic-go"
	"github.com/quic-go/quic-go/http3"
)

type actionTestConnector struct {
	run func(context.Context, timeline.Item) error
}

func (actionTestConnector) ID() string { return "tasks" }
func (actionTestConnector) Fetch(context.Context, time.Time, time.Time) ([]timeline.Item, error) {
	return nil, nil
}
func (c actionTestConnector) Actions() []timeline.Action {
	return []timeline.Action{{ID: "complete", Label: "Complete task", Kind: "TASK", Run: c.run}}
}

func TestConnectorActionsHTTP3(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	store, err := timeline.OpenSQLite(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	target := timeline.Item{ID: "tasks:one", Source: "tasks", Kind: "TASK", Title: "server-owned"}
	if err := store.Upsert(ctx, []timeline.Item{target, {ID: "tasks:note", Source: "tasks", Kind: "NOTE"}, {ID: "other:one", Source: "other", Kind: "TASK"}}); err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	registry := &timeline.Registry{}
	if err := registry.Register(actionTestConnector{run: func(_ context.Context, got timeline.Item) error {
		calls.Add(1)
		if !reflect.DeepEqual(got, target) {
			t.Errorf("handler target = %+v, want %+v", got, target)
		}
		return nil
	}}); err != nil {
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
	s := ReplicationHTTP{Store: store, Registry: registry, Token: "read-token", ActionToken: "write-token"}
	plain := httptest.NewRecorder()
	s.Handler().ServeHTTP(plain, httptest.NewRequest(http.MethodPost, listActionsPath, nil))
	if plain.Code != http.StatusHTTPVersionNotSupported {
		t.Fatalf("HTTP/1 action status = %d", plain.Code)
	}
	server := &http3.Server{TLSConfig: &tls.Config{Certificates: []tls.Certificate{cert}}, QUICConfig: &quic.Config{Allow0RTT: false}, Handler: s.Handler()}
	done := make(chan struct{})
	go func() { defer close(done); _ = server.Serve(udp) }()
	t.Cleanup(func() { _ = server.Close(); _ = udp.Close(); <-done })
	endpoint := "https://" + udp.LocalAddr().String()
	tlsConfig := &tls.Config{RootCAs: roots}
	if _, err := ListActions(ctx, endpoint, "read-token", tlsConfig); err == nil || !strings.Contains(err.Error(), "HTTP 401") {
		t.Fatalf("replication token could discover actions: %v", err)
	}
	want := []timeline.ActionDescriptor{{ConnectorID: "tasks", ID: "complete", Label: "Complete task", Kind: "TASK"}}
	if got, err := ListActions(ctx, endpoint, "write-token", tlsConfig); err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("list = %+v, %v; want %+v", got, err, want)
	}
	for _, tc := range []struct{ token, connector, action, item, status string }{
		{"read-token", "tasks", "complete", target.ID, "401"},
		{"write-token", "tasks", "complete", "missing", "404"},
		{"write-token", "tasks", "complete", "other:one", "404"},
		{"write-token", "tasks", "complete", "tasks:note", "404"},
		{"write-token", "tasks", "missing", target.ID, "404"},
		{"write-token", "tasks", "complete", "", "400"},
	} {
		if err := InvokeAction(ctx, endpoint, tc.token, tc.connector, tc.action, tc.item, tlsConfig); err == nil || !strings.Contains(err.Error(), "HTTP "+tc.status) {
			t.Errorf("invoke %+v: got %v, want HTTP %s", tc, err, tc.status)
		}
	}
	if calls.Load() != 0 {
		t.Fatal("rejected requests reached the connector")
	}
	if err := InvokeAction(ctx, endpoint, "write-token", "tasks", "complete", target.ID, tlsConfig); err != nil {
		t.Fatal(err)
	}
	if got := calls.Load(); got != 1 {
		t.Fatalf("connector called %d times, want once", got)
	}
}
