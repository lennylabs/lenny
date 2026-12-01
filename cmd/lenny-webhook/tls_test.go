// SPDX-License-Identifier: MIT

package main

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"math/big"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// writeServingKeypair writes a self-signed leaf with the given serial number
// to certPath and keyPath, and sets both files' modification time to mod so
// that a rewrite is seen as newer even on a filesystem with coarse
// timestamps.
func writeServingKeypair(t *testing.T, certPath, keyPath string, serial int64, mod time.Time) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(serial),
		Subject:      pkix.Name{CommonName: "lenny-webhook.lenny-system.svc"},
		DNSNames:     []string{"lenny-webhook.lenny-system.svc"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatalf("create cert: %v", err)
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatalf("marshal key: %v", err)
	}
	if err := os.WriteFile(certPath, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o600); err != nil {
		t.Fatalf("write cert: %v", err)
	}
	if err := os.WriteFile(keyPath, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER}), 0o600); err != nil {
		t.Fatalf("write key: %v", err)
	}
	for _, p := range []string{certPath, keyPath} {
		if err := os.Chtimes(p, mod, mod); err != nil {
			t.Fatalf("set modification time of %s: %v", p, err)
		}
	}
}

// servedSerial opens a new TLS connection to addr and returns the serial
// number of the leaf certificate the server presents.
func servedSerial(t *testing.T, addr string) int64 {
	t.Helper()
	dialer := &net.Dialer{Timeout: 5 * time.Second}
	// The test reads the presented leaf and does not authenticate the
	// self-signed peer, so verification is off.
	conn, err := tls.DialWithDialer(dialer, "tcp", addr, &tls.Config{
		InsecureSkipVerify: true,
		MinVersion:         tls.VersionTLS12,
	})
	if err != nil {
		t.Fatalf("dial %s: %v", addr, err)
	}
	defer func() { _ = conn.Close() }()
	certs := conn.ConnectionState().PeerCertificates
	if len(certs) == 0 {
		t.Fatal("server presented no certificate")
	}
	return certs[0].SerialNumber.Int64()
}

// TestWebhookListenerServesRenewedCertificateWithoutRestart starts the
// webhook's TLS listener over a mounted keypair, replaces the keypair on disk
// as a cert-manager renewal does, and checks that the next handshake presents
// the renewed certificate from the same running server.
//
// spec: §10.3 (mTLS PKI)
func TestWebhookListenerServesRenewedCertificateWithoutRestart(t *testing.T) {
	dir := t.TempDir()
	certPath := filepath.Join(dir, "tls.crt")
	keyPath := filepath.Join(dir, "tls.key")
	start := time.Now().Add(-time.Minute)
	writeServingKeypair(t, certPath, keyPath, 1, start)

	addr := freeLoopbackAddr(t)
	srv := &http.Server{
		Addr:              addr,
		Handler:           http.NewServeMux(),
		ReadHeaderTimeout: 5 * time.Second,
	}
	served := make(chan error, 1)
	go func() { served <- serveTLS(srv, certPath, keyPath) }()
	t.Cleanup(func() {
		_ = srv.Close()
		// waitForListener drains served when the server returns early, so
		// the wait is bounded.
		select {
		case <-served:
		case <-time.After(5 * time.Second):
		}
	})
	waitForListener(t, addr, served)

	if got := servedSerial(t, addr); got != 1 {
		t.Fatalf("before renewal the listener served serial %d, want 1", got)
	}

	writeServingKeypair(t, certPath, keyPath, 2, start.Add(30*time.Second))
	if got := servedSerial(t, addr); got != 2 {
		t.Fatalf("after renewal the listener served serial %d, want the renewed serial 2", got)
	}
}

// TestWebhookListenerKeepsLastCertificateWhileRenewalIsHalfWritten replaces
// only the certificate file, leaving a key that does not match it, as a
// non-atomic write of the mounted secret can for a moment, and checks that
// the listener keeps serving the previous keypair rather than failing the
// handshake.
//
// spec: §10.3 (mTLS PKI)
func TestWebhookListenerKeepsLastCertificateWhileRenewalIsHalfWritten(t *testing.T) {
	dir := t.TempDir()
	certPath := filepath.Join(dir, "tls.crt")
	keyPath := filepath.Join(dir, "tls.key")
	start := time.Now().Add(-time.Minute)
	writeServingKeypair(t, certPath, keyPath, 1, start)

	cfg, err := serverTLSConfig(certPath, keyPath)
	if err != nil {
		t.Fatalf("serverTLSConfig: %v", err)
	}
	// Write a second keypair elsewhere and copy only its certificate over
	// the mounted one, so the mounted pair no longer matches.
	other := t.TempDir()
	writeServingKeypair(t, filepath.Join(other, "tls.crt"), filepath.Join(other, "tls.key"), 2, start)
	newCert, err := os.ReadFile(filepath.Join(other, "tls.crt"))
	if err != nil {
		t.Fatalf("read second certificate: %v", err)
	}
	if err := os.WriteFile(certPath, newCert, 0o600); err != nil {
		t.Fatalf("overwrite certificate: %v", err)
	}
	later := start.Add(30 * time.Second)
	if err := os.Chtimes(certPath, later, later); err != nil {
		t.Fatalf("set modification time: %v", err)
	}

	got, err := cfg.GetCertificate(&tls.ClientHelloInfo{})
	if err != nil {
		t.Fatalf("GetCertificate: %v", err)
	}
	leaf, err := x509.ParseCertificate(got.Certificate[0])
	if err != nil {
		t.Fatalf("parse served leaf: %v", err)
	}
	if leaf.SerialNumber.Int64() != 1 {
		t.Fatalf("with a mismatched pair on disk the listener served serial %d, want the previous serial 1", leaf.SerialNumber.Int64())
	}
}

// TestWebhookListenerRefusesMissingKeypairBeforeBinding checks that a
// serving keypair that cannot be read at startup is an error returned before
// the listener binds, so the process exits instead of failing every
// handshake.
//
// spec: §10.3 (mTLS PKI)
func TestWebhookListenerRefusesMissingKeypairBeforeBinding(t *testing.T) {
	dir := t.TempDir()
	addr := freeLoopbackAddr(t)
	srv := &http.Server{Addr: addr, Handler: http.NewServeMux(), ReadHeaderTimeout: 5 * time.Second}
	err := serveTLS(srv, filepath.Join(dir, "tls.crt"), filepath.Join(dir, "tls.key"))
	if err == nil || errors.Is(err, http.ErrServerClosed) {
		t.Fatalf("serveTLS with a missing keypair returned %v, want a load error", err)
	}
	if conn, derr := net.DialTimeout("tcp", addr, time.Second); derr == nil {
		_ = conn.Close()
		t.Fatalf("serveTLS bound %s although the keypair could not be read", addr)
	}
}

// freeLoopbackAddr returns a loopback address whose port was free when the
// function returned.
func freeLoopbackAddr(t *testing.T) string {
	t.Helper()
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	addr := lis.Addr().String()
	if err := lis.Close(); err != nil {
		t.Fatalf("close probe listener: %v", err)
	}
	return addr
}

// waitForListener waits until addr accepts a TCP connection, and fails the
// test when the server goroutine returns first or the wait exceeds ten
// seconds.
func waitForListener(t *testing.T, addr string, served <-chan error) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		select {
		case err := <-served:
			t.Fatalf("server returned before accepting connections: %v", err)
		default:
		}
		if conn, err := net.DialTimeout("tcp", addr, 200*time.Millisecond); err == nil {
			_ = conn.Close()
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("server did not accept connections on %s within ten seconds", addr)
}
