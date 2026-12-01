package servers

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/quic-go/quic-go/http3"
)

func TestRegisterDeviceOverHTTP3(t *testing.T) {
	manager, err := NewDeviceAuth(filepath.Join(t.TempDir(), "devices.json"))
	if err != nil {
		t.Fatal(err)
	}
	certificateServer := httptest.NewTLSServer(http.NotFoundHandler())
	certificate := certificateServer.TLS.Certificates[0]
	roots := x509.NewCertPool()
	roots.AddCert(certificateServer.Certificate())
	certificateServer.Close()

	packet, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	server := &http3.Server{TLSConfig: &tls.Config{Certificates: []tls.Certificate{certificate}}, Handler: managerHandler(manager)}
	serveDone := make(chan struct{})
	go func() {
		defer close(serveDone)
		_ = server.Serve(packet)
	}()
	t.Cleanup(func() {
		_ = server.Close()
		_ = packet.Close()
		<-serveDone
	})

	_, port, err := net.SplitHostPort(packet.LocalAddr().String())
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	var displayedCode string
	token, err := RegisterDevice(ctx, "https://localhost:"+port, "test client", &tls.Config{RootCAs: roots, ServerName: "example.com"}, func(code string) {
		displayedCode = code
		if _, _, approveErr := manager.Approve(code); approveErr != nil {
			t.Errorf("approve displayed code: %v", approveErr)
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	if displayedCode == "" || !manager.Authenticate(token) {
		t.Fatal("registration did not return a valid approved credential")
	}
}

func managerHandler(manager *DeviceAuth) http.Handler {
	mux := http.NewServeMux()
	manager.registerRoutes(mux)
	return mux
}
