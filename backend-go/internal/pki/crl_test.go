package pki

import (
	"bytes"
	"crypto/x509"
	"encoding/pem"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSaveAndLoadRevokedSerials(t *testing.T) {
	dir := t.TempDir()
	src := map[string]bool{"1a2b": true, "deadbeef": true}
	if err := SaveRevokedSerials(dir, src); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(filepath.Join(dir, crlFileName))
	if err != nil {
		t.Fatal(err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("expected CRL mode 0600, got %o", perm)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.HasSuffix(entry.Name(), ".tmp") {
			t.Fatalf("unexpected leftover temp file: %s", entry.Name())
		}
	}
	got, err := LoadRevokedSerials(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !got["1a2b"] || !got["deadbeef"] || len(got) != 2 {
		t.Fatalf("unexpected loaded CRL: %+v", got)
	}

	updated := map[string]bool{"cafebabe": true}
	if err := SaveRevokedSerials(dir, updated); err != nil {
		t.Fatal(err)
	}
	gotUpdated, err := LoadRevokedSerials(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !gotUpdated["cafebabe"] || len(gotUpdated) != 1 {
		t.Fatalf("unexpected updated CRL: %+v", gotUpdated)
	}
	if err := SaveRevokedSerials("relative/dir", updated); err == nil {
		t.Fatal("expected relative stateDir rejection")
	}
	if err := SaveRevokedSerials("", updated); err == nil {
		t.Fatal("expected empty stateDir rejection")
	}
}

func TestExportX509CRL(t *testing.T) {
	ca, err := NewRootCA("SparkVE-Test-CA", 24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	_, cert1, err := ca.IssueNodeCert("node1.internal", []string{"node1.internal"}, nil, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	_, cert2, err := ca.IssueNodeCert("node2.internal", []string{"node2.internal"}, nil, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	ca.Revoke(cert1.SerialNumber)
	ca.Revoke(cert2.SerialNumber)

	dir := t.TempDir()
	crlPEM, err := ca.ExportX509CRL(dir, big.NewInt(42), 48*time.Hour)
	if err != nil {
		t.Fatalf("ExportX509CRL failed: %v", err)
	}
	block, _ := pem.Decode(crlPEM)
	if block == nil || block.Type != "X509 CRL" {
		t.Fatalf("expected X509 CRL PEM block, got %+v", block)
	}
	crl, err := x509.ParseRevocationList(block.Bytes)
	if err != nil {
		t.Fatalf("ParseRevocationList failed: %v", err)
	}
	if err := crl.CheckSignatureFrom(ca.Cert); err != nil {
		t.Fatalf("CRL signature check failed: %v", err)
	}
	if crl.Number.Cmp(big.NewInt(42)) != 0 {
		t.Fatalf("expected CRL number 42, got %s", crl.Number.String())
	}
	seen := make(map[string]bool, len(crl.RevokedCertificateEntries))
	for _, entry := range crl.RevokedCertificateEntries {
		seen[entry.SerialNumber.Text(16)] = true
	}
	if len(seen) != 2 || !seen[cert1.SerialNumber.Text(16)] || !seen[cert2.SerialNumber.Text(16)] {
		t.Fatalf("unexpected revoked entries in CRL: %+v", seen)
	}

	crlPath := filepath.Join(dir, x509CRLFileName)
	diskPEM, err := os.ReadFile(crlPath)
	if err != nil || !bytes.Equal(diskPEM, crlPEM) {
		t.Fatalf("persisted CRL mismatch: err=%v", err)
	}
	info, err := os.Stat(crlPath)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o644 {
		t.Fatalf("expected CRL file mode 0644, got %v", info.Mode().Perm())
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".tmp") {
			t.Fatalf("unexpected leftover temp file: %s", e.Name())
		}
	}

	if _, err := ca.ExportX509CRL("", nil, 0); err != nil {
		t.Fatalf("in-memory ExportX509CRL failed: %v", err)
	}
	if _, err := ca.ExportX509CRL(dir, big.NewInt(0), time.Hour); err == nil {
		t.Fatal("expected non-positive CRL number rejection")
	}
	if _, err := ca.ExportX509CRL("relative/dir", big.NewInt(1), time.Hour); err == nil {
		t.Fatal("expected relative stateDir rejection")
	}
}
