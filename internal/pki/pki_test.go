package pki

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"testing"
	"time"
)

func TestGenerateCAProducesASelfSignedTrustRoot(t *testing.T) {
	certPEM, keyPEM, err := GenerateCA()
	if err != nil {
		t.Fatalf("GenerateCA: %v", err)
	}
	cert, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		t.Fatalf("cert/key don't form a valid pair: %v", err)
	}
	parsed, err := x509.ParseCertificate(cert.Certificate[0])
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if !parsed.IsCA {
		t.Fatal("expected IsCA=true")
	}
	pool := x509.NewCertPool()
	pool.AddCert(parsed)
	if _, err := parsed.Verify(x509.VerifyOptions{Roots: pool, KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageAny}}); err != nil {
		t.Fatalf("CA cert should verify against its own pool: %v", err)
	}
}

func TestSignCertIssuesALeafThatValidatesAgainstTheCA(t *testing.T) {
	caCertPEM, caKeyPEM, err := GenerateCA()
	if err != nil {
		t.Fatalf("GenerateCA: %v", err)
	}

	leafCertPEM, leafKeyPEM, err := SignCert(caCertPEM, caKeyPEM, "bot", time.Hour, x509.ExtKeyUsageClientAuth)
	if err != nil {
		t.Fatalf("SignCert: %v", err)
	}
	if _, err := tls.X509KeyPair(leafCertPEM, leafKeyPEM); err != nil {
		t.Fatalf("leaf cert/key don't form a valid pair: %v", err)
	}

	caCert, err := x509.ParseCertificate(mustDecode(t, caCertPEM))
	if err != nil {
		t.Fatalf("parse CA: %v", err)
	}
	leafCert, err := x509.ParseCertificate(mustDecode(t, leafCertPEM))
	if err != nil {
		t.Fatalf("parse leaf: %v", err)
	}
	if leafCert.Subject.CommonName != "bot" {
		t.Fatalf("expected CommonName %q, got %q", "bot", leafCert.Subject.CommonName)
	}

	pool := x509.NewCertPool()
	pool.AddCert(caCert)
	if _, err := leafCert.Verify(x509.VerifyOptions{Roots: pool, KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}}); err != nil {
		t.Fatalf("leaf should verify against the issuing CA's pool: %v", err)
	}
}

func TestSignCertRejectsALeafFromADifferentCA(t *testing.T) {
	caCertPEM, caKeyPEM, err := GenerateCA()
	if err != nil {
		t.Fatalf("GenerateCA: %v", err)
	}
	otherCACertPEM, _, err := GenerateCA()
	if err != nil {
		t.Fatalf("GenerateCA (other): %v", err)
	}

	leafCertPEM, _, err := SignCert(caCertPEM, caKeyPEM, "bot", time.Hour, x509.ExtKeyUsageClientAuth)
	if err != nil {
		t.Fatalf("SignCert: %v", err)
	}
	leafCert, err := x509.ParseCertificate(mustDecode(t, leafCertPEM))
	if err != nil {
		t.Fatalf("parse leaf: %v", err)
	}
	otherCACert, err := x509.ParseCertificate(mustDecode(t, otherCACertPEM))
	if err != nil {
		t.Fatalf("parse other CA: %v", err)
	}

	pool := x509.NewCertPool()
	pool.AddCert(otherCACert)
	if _, err := leafCert.Verify(x509.VerifyOptions{Roots: pool, KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}}); err == nil {
		t.Fatal("expected verification to fail against an unrelated CA's pool")
	}
}

func mustDecode(t *testing.T, certPEM []byte) []byte {
	t.Helper()
	block, _ := pem.Decode(certPEM)
	if block == nil {
		t.Fatal("expected a PEM block")
	}
	return block.Bytes
}
