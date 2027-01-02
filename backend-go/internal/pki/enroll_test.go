package pki

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func makeCSR(t *testing.T, cn string, dns []string, ips []net.IP) []byte {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.CertificateRequest{
		Subject:     pkix.Name{CommonName: cn},
		DNSNames:    dns,
		IPAddresses: ips,
	}
	der, err := x509.CreateCertificateRequest(rand.Reader, tmpl, key)
	if err != nil {
		t.Fatal(err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE REQUEST", Bytes: der})
}

func TestLoadRootCAAndSignCSR(t *testing.T) {
	ca, err := NewRootCA("SparkVE-Test-CA", 24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	certPath := filepath.Join(dir, "ca.crt")
	keyPath := filepath.Join(dir, "ca.key")
	keyDER, err := x509.MarshalECPrivateKey(ca.Key)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(certPath, ca.CertPEM, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(keyPath, pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER}), 0o600); err != nil {
		t.Fatal(err)
	}

	loaded, err := LoadRootCA(certPath, keyPath)
	if err != nil {
		t.Fatalf("LoadRootCA failed: %v", err)
	}

	csr := makeCSR(t, "node2.example.com", []string{"node2.example.com"}, []net.IP{net.ParseIP("192.0.2.2")})
	if _, err := loaded.SignNodeCSR(csr, 7*24*time.Hour); err == nil {
		t.Fatal("expected SignNodeCSR without IP allowlist to reject IP SAN")
	}
	if _, err := loaded.SignNodeCSRWithOptions(csr, 7*24*time.Hour, SignOptions{AllowedIPs: []net.IP{net.ParseIP("192.0.2.99")}}); err == nil {
		t.Fatal("expected SignNodeCSRWithOptions to reject unallowed IP SAN")
	}
	signed, err := loaded.SignNodeCSRWithOptions(csr, 7*24*time.Hour, SignOptions{AllowedIPs: []net.IP{net.ParseIP("192.0.2.2")}})
	if err != nil {
		t.Fatalf("SignNodeCSRWithOptions failed: %v", err)
	}
	if signed.Serial == "" || signed.SubjectCN != "node2.example.com" {
		t.Fatalf("unexpected signed cert: %+v", signed)
	}

	// Disallowed special-use IPs must be rejected even if mistakenly listed in AllowedIPs.
	for _, bad := range []string{"127.0.0.1", "169.254.169.254", "::1", "::ffff:127.0.0.1", "0.0.0.0"} {
		badIP := net.ParseIP(bad)
		badCSR := makeCSR(t, "node2.example.com", []string{"node2.example.com"}, []net.IP{badIP})
		if _, err := loaded.SignNodeCSRWithOptions(badCSR, 24*time.Hour, SignOptions{AllowedIPs: []net.IP{badIP}}); err == nil {
			t.Fatalf("expected disallowed IP SAN %s to be rejected", bad)
		}
	}

	dnsOnlyCSR := makeCSR(t, "node3.example.com", []string{"node3.example.com"}, nil)
	if _, err := loaded.SignNodeCSR(dnsOnlyCSR, 24*time.Hour); err != nil {
		t.Fatalf("expected DNS-only CSR to succeed via SignNodeCSR, got %v", err)
	}

	wildCSR := makeCSR(t, "*.example.com", []string{"*.example.com"}, nil)
	if _, err := loaded.SignNodeCSR(wildCSR, 24*time.Hour); err == nil {
		t.Fatal("expected wildcard CSR rejection")
	}

	serialInt, serialHex, err := NormalizeSerial("0x" + signed.Serial)
	if err != nil || serialInt.Sign() <= 0 || serialHex != signed.Serial {
		t.Fatalf("NormalizeSerial failed: %v %s", err, serialHex)
	}
	loaded.Revoke(serialInt)
	blk, _ := pem.Decode([]byte(signed.CertPEM))
	leaf, err := x509.ParseCertificate(blk.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	if len(leaf.IPAddresses) != 1 || !leaf.IPAddresses[0].Equal(net.ParseIP("192.0.2.2")) {
		t.Fatalf("expected allowlisted IP SAN preserved, got %+v", leaf.IPAddresses)
	}
	if !loaded.IsRevoked(leaf) {
		t.Fatal("expected leaf cert to be marked revoked")
	}
}
