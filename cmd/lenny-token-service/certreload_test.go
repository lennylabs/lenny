// SPDX-License-Identifier: MIT

package main

import (
	"bytes"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"google.golang.org/grpc"

	tokensv1 "github.com/lennylabs/lenny/pkg/proto/tokenservice/v1"
)

// servedLeaf completes a TLS handshake with the Token Service listener at
// addr, presenting clientPair, and returns the DER bytes of the leaf
// certificate the server presents. The gRPC server negotiates h2 through
// ALPN, so the client offers it.
func servedLeaf(t *testing.T, addr string, roots *x509.CertPool, clientPair tls.Certificate) []byte {
	t.Helper()
	dialer := &net.Dialer{Timeout: 5 * time.Second}
	conn, err := tls.DialWithDialer(dialer, "tcp", addr, &tls.Config{
		ServerName:   "lenny-token-service.lenny-system.svc",
		RootCAs:      roots,
		Certificates: []tls.Certificate{clientPair},
		NextProtos:   []string{"h2"},
		MinVersion:   tls.VersionTLS13,
	})
	if err != nil {
		t.Fatalf("handshake with %s: %v", addr, err)
	}
	defer func() { _ = conn.Close() }()
	certs := conn.ConnectionState().PeerCertificates
	if len(certs) == 0 {
		t.Fatal("server presented no certificate")
	}
	return certs[0].Raw
}

// pemDER returns the DER bytes of the first PEM block of b.
func pemDER(t *testing.T, b []byte) []byte {
	t.Helper()
	block, _ := pem.Decode(b)
	if block == nil {
		t.Fatal("no PEM block")
	}
	return block.Bytes
}

// TestTokenServiceServesRenewedCertificateWithoutRestart starts the Token
// Service gRPC listener with the production tokenServiceCreds, replaces the
// mounted serving keypair as a cert-manager renewal of the 24-hour leaf
// does, and checks that the next handshake presents the renewed
// certificate from the same running server.
//
// spec: §10.3 (mTLS PKI)
func TestTokenServiceServesRenewedCertificateWithoutRestart(t *testing.T) {
	dir := t.TempDir()
	ca, caKey := generateTestCA(t)
	leaf1, key1 := generateTestLeafCert(t, ca, caKey, "lenny-token-service.lenny-system.svc")
	caPath := filepath.Join(dir, "ca.crt")
	certPath := filepath.Join(dir, "tls.crt")
	keyPath := filepath.Join(dir, "tls.key")
	writeTestFile(t, caPath, ca)
	writeTestFile(t, certPath, leaf1)
	writeTestFile(t, keyPath, key1)
	start := time.Now().Add(-time.Minute)
	for _, p := range []string{certPath, keyPath} {
		if err := os.Chtimes(p, start, start); err != nil {
			t.Fatalf("set modification time: %v", err)
		}
	}

	creds, err := tokenServiceCreds(certPath, keyPath, caPath)
	if err != nil {
		t.Fatalf("tokenServiceCreds: %v", err)
	}
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	srv := grpc.NewServer(grpc.Creds(creds))
	tokensv1.RegisterTokenServiceServer(srv, stubTokenServer{})
	go func() { _ = srv.Serve(lis) }()
	t.Cleanup(srv.Stop)
	addr := lis.Addr().String()

	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(ca) {
		t.Fatal("append CA to client roots")
	}
	clientLeaf, clientKey := generateTestLeafCert(t, ca, caKey, "lenny-gateway.lenny-system.svc")
	clientPair, err := tls.X509KeyPair(clientLeaf, clientKey)
	if err != nil {
		t.Fatalf("client keypair: %v", err)
	}

	if got := servedLeaf(t, addr, roots, clientPair); !bytes.Equal(got, pemDER(t, leaf1)) {
		t.Fatal("before renewal the listener did not serve the mounted certificate")
	}

	leaf2, key2 := generateTestLeafCert(t, ca, caKey, "lenny-token-service.lenny-system.svc")
	writeTestFile(t, certPath, leaf2)
	writeTestFile(t, keyPath, key2)
	later := start.Add(30 * time.Second)
	for _, p := range []string{certPath, keyPath} {
		if err := os.Chtimes(p, later, later); err != nil {
			t.Fatalf("set modification time: %v", err)
		}
	}
	if got := servedLeaf(t, addr, roots, clientPair); !bytes.Equal(got, pemDER(t, leaf2)) {
		t.Fatal("after renewal the listener did not serve the renewed certificate")
	}
}

// TestTokenServiceCredsRefuseUnreadableKeypair checks that a serving
// keypair that cannot be read at startup is an error, so the process exits
// before it serves.
//
// spec: §10.3 (mTLS PKI)
func TestTokenServiceCredsRefuseUnreadableKeypair(t *testing.T) {
	dir := t.TempDir()
	ca, _ := generateTestCA(t)
	caPath := filepath.Join(dir, "ca.crt")
	writeTestFile(t, caPath, ca)
	if _, err := tokenServiceCreds(filepath.Join(dir, "tls.crt"), filepath.Join(dir, "tls.key"), caPath); err == nil {
		t.Fatal("tokenServiceCreds accepted a keypair that does not exist")
	}
}
