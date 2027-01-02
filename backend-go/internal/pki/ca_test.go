package pki

import (
	"crypto/tls"
	"net"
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
