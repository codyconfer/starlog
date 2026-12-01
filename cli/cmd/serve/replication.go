package main

import (
	"crypto/tls"
	"fmt"
	"net"
	"os"
	"time"

	"github.com/quic-go/quic-go"
	"github.com/quic-go/quic-go/http3"
)

type replicationServer struct {
	*http3.Server
}

// An empty address leaves replication disabled.
func newReplicationServer(addr, certFile, keyFile, token string) (*replicationServer, error) {
	if addr == "" {
		return nil, nil
	}
	if token == "" || certFile == "" || keyFile == "" {
		return nil, fmt.Errorf("QUIC requires a configured token, -tls-cert, and -tls-key")
	}
	cert, err := tls.LoadX509KeyPair(certFile, keyFile)
	if err != nil {
		return nil, err
	}
	return &replicationServer{&http3.Server{
		Addr:        addr,
		TLSConfig:   &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS13},
		IdleTimeout: 30 * time.Second,
		// HTTP/3 defaults to allowing replayable early data when QUICConfig is nil.
		QUICConfig: &quic.Config{Allow0RTT: false},
	}}, nil
}

func (s *replicationServer) serve() error {
	udp, err := net.ListenPacket("udp", s.Addr)
	if err != nil {
		return err
	}
	defer udp.Close()
	fmt.Fprintln(os.Stderr, "HTTP/3 replication listening on", udp.LocalAddr())
	return s.Serve(udp)
}
