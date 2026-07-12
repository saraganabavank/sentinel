package apiserver

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"go.uber.org/zap"

	"github.com/saraganabavank/sentinel/internal/auth"
	"github.com/saraganabavank/sentinel/internal/pki"
	"github.com/saraganabavank/sentinel/internal/storage"
)

// startMTLSServer builds a real HTTPServer with a mandatory-client-cert TLS
// listener (mirroring internal/runtime's Build when cfg.TLS.Enabled) and
// starts it via httptest, reusing HTTPServer.Handler() so the exact same
// mux/CORS wrapping Run() would serve is under test, not a reimplementation.
func startMTLSServer(t *testing.T) (ts *httptest.Server, caPool *x509.CertPool, caCertPEM, caKeyPEM []byte) {
	t.Helper()
	caCertPEM, caKeyPEM, err := pki.GenerateCA()
	if err != nil {
		t.Fatalf("GenerateCA: %v", err)
	}
	serverCertPEM, serverKeyPEM, err := pki.SignCert(caCertPEM, caKeyPEM, "test-server", time.Hour, x509.ExtKeyUsageServerAuth, "127.0.0.1")
	if err != nil {
		t.Fatalf("SignCert server: %v", err)
	}
	serverCert, err := tls.X509KeyPair(serverCertPEM, serverKeyPEM)
	if err != nil {
		t.Fatalf("X509KeyPair server: %v", err)
	}
	caPool = x509.NewCertPool()
	if !caPool.AppendCertsFromPEM(caCertPEM) {
		t.Fatal("failed to parse CA cert into pool")
	}

	store := storage.NewTypedStore(storage.NewMemoryClient())
	validator := auth.NewManager("unused-in-mtls-mode", "sentinel", "sentinelctl", time.Hour)
	s := NewHTTPServer(Config{TLS: &tls.Config{
		Certificates: []tls.Certificate{serverCert},
		ClientAuth:   tls.RequireAndVerifyClientCert,
		ClientCAs:    caPool,
	}}, nil, nil, nil, store, validator, nil, zap.NewNop())

	ts = httptest.NewUnstartedServer(s.Handler())
	ts.TLS = s.server.TLSConfig
	ts.StartTLS()
	t.Cleanup(ts.Close)
	return ts, caPool, caCertPEM, caKeyPEM
}

func httpClientWithCert(t *testing.T, caPool *x509.CertPool, certPEM, keyPEM []byte) *http.Client {
	t.Helper()
	tlsConfig := &tls.Config{RootCAs: caPool}
	if certPEM != nil {
		cert, err := tls.X509KeyPair(certPEM, keyPEM)
		if err != nil {
			t.Fatalf("X509KeyPair client: %v", err)
		}
		tlsConfig.Certificates = []tls.Certificate{cert}
	}
	return &http.Client{
		Transport: &http.Transport{TLSClientConfig: tlsConfig},
		Timeout:   5 * time.Second,
	}
}

func TestMTLSRejectsConnectionsWithNoClientCertificate(t *testing.T) {
	ts, caPool, _, _ := startMTLSServer(t)
	client := httpClientWithCert(t, caPool, nil, nil)

	_, err := client.Get(ts.URL + "/v1/whoami")
	if err == nil {
		t.Fatal("expected the TLS handshake itself to fail with no client certificate presented")
	}
}

func TestMTLSAuthenticatesFromClientCertificateCommonName(t *testing.T) {
	ts, caPool, caCertPEM, caKeyPEM := startMTLSServer(t)
	clientCertPEM, clientKeyPEM, err := pki.SignCert(caCertPEM, caKeyPEM, "bot", time.Hour, x509.ExtKeyUsageClientAuth)
	if err != nil {
		t.Fatalf("SignCert client: %v", err)
	}
	client := httpClientWithCert(t, caPool, clientCertPEM, clientKeyPEM)

	resp, err := client.Get(ts.URL + "/v1/whoami")
	if err != nil {
		t.Fatalf("expected the request to succeed with a CA-signed client cert, got: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("expected 200, got %d: %s", resp.StatusCode, body)
	}
	var identity auth.Identity
	if err := json.NewDecoder(resp.Body).Decode(&identity); err != nil {
		t.Fatalf("decode whoami response: %v", err)
	}
	if identity.Subject != "bot" {
		t.Fatalf("expected Subject %q (the cert's CommonName), got %q", "bot", identity.Subject)
	}
	if identity.Tenant != "default" {
		t.Fatalf("expected Tenant %q, got %q", "default", identity.Tenant)
	}
}

func TestMTLSRejectsClientCertificateFromADifferentCA(t *testing.T) {
	ts, caPool, _, _ := startMTLSServer(t)
	otherCACertPEM, otherCAKeyPEM, err := pki.GenerateCA()
	if err != nil {
		t.Fatalf("GenerateCA (other): %v", err)
	}
	clientCertPEM, clientKeyPEM, err := pki.SignCert(otherCACertPEM, otherCAKeyPEM, "bot", time.Hour, x509.ExtKeyUsageClientAuth)
	if err != nil {
		t.Fatalf("SignCert client: %v", err)
	}
	client := httpClientWithCert(t, caPool, clientCertPEM, clientKeyPEM)

	_, err = client.Get(ts.URL + "/v1/whoami")
	if err == nil {
		t.Fatal("expected the TLS handshake to fail: client cert is signed by a CA the server doesn't trust")
	}
}
