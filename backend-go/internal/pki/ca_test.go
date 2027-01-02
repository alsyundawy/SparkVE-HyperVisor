package pki

import (
	"crypto/tls"
	"math/big"
	"net"
	"sync"
	"testing"
	"time"
)

func TestRootCAIssueVerifyAndRevoke(t *testing.T) {
	ca, err := NewRootCA("SparkVE-Test-CA", 24*time.Hour)
	if err != nil {
		t.Fatalf("NewRootCA failed: %v", err)
	}
	srvPair, _, err := ca.IssueNodeCert("node1.internal", []string{"node1.internal"}, []net.IP{net.ParseIP("192.0.2.1")}, time.Hour)
	if err != nil {
		t.Fatalf("IssueNodeCert server failed: %v", err)
	}
	_, cliCert, err := ca.IssueNodeCert("node2.internal", []string{"node2.internal"}, []net.IP{net.ParseIP("192.0.2.2")}, time.Hour)
	if err != nil {
		t.Fatalf("IssueNodeCert client failed: %v", err)
	}

	tlsCfg, err := ca.ServerMTLSConfig(srvPair)
	if err != nil {
		t.Fatalf("ServerMTLSConfig failed: %v", err)
	}
	if tlsCfg.MinVersion != tls.VersionTLS13 || tlsCfg.ClientAuth != tls.RequireAndVerifyClientCert {
		t.Fatalf("expected TLS 1.3 RequireAndVerifyClientCert, got %+v", tlsCfg)
	}
	if ca.IsRevoked(cliCert) {
		t.Fatal("fresh cert should not be revoked")
	}
	ca.Revoke(cliCert.SerialNumber)
	if !ca.IsRevoked(cliCert) {
		t.Fatal("revoked cert must report IsRevoked=true")
	}
}

func TestRootCARevocationConcurrent(t *testing.T) {
	ca, err := NewRootCA("SparkVE-Concurrent-CA", 24*time.Hour)
	if err != nil {
		t.Fatalf("NewRootCA failed: %v", err)
	}
	_, cliCert, err := ca.IssueNodeCert("node3.internal", []string{"node3.internal"}, []net.IP{net.ParseIP("192.0.2.3")}, time.Hour)
	if err != nil {
		t.Fatalf("IssueNodeCert failed: %v", err)
	}

	var wg sync.WaitGroup
	for i := range 8 {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			for j := range 50 {
				serial := big.NewInt(int64(idx*100 + j + 1))
				ca.Revoke(serial)
				_ = ca.IsRevoked(cliCert)
				ca.SetRevokedSerials(map[string]bool{serial.Text(16): true})
			}
		}(i)
	}
	wg.Wait()
	ca.Revoke(cliCert.SerialNumber)
	if !ca.IsRevoked(cliCert) {
		t.Fatal("expected certificate to be revoked after concurrent updates")
	}
	if _, err := ca.ExportX509CRL("", nil, time.Hour); err != nil {
		t.Fatalf("ExportX509CRL failed: %v", err)
	}
}
