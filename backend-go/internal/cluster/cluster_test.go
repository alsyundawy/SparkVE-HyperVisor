package cluster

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
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestValidateClusterJoinVersion(t *testing.T) {
	t.Parallel()
	valid := [][2]string{
		{"0.14.0", "0.14.0"},
		{"v0.14.0", "0.14.0"},
		{"0.14.0", "0.14.3"},
		{"0.14.0", "0.13.3"},
		{"0.13.3", "0.14.0"},
		{"0.14.0-rc.1", "0.14.0"},
		{"0.14.0+build.1", "0.14.0"},
	}
	for _, tc := range valid {
		if err := ValidateClusterJoinVersion(tc[0], tc[1]); err != nil {
			t.Fatalf("expected compatible %q vs %q, got %v", tc[0], tc[1], err)
		}
	}

	res, err := CheckVersionSkew("0.14.0", "0.13.3")
	if err != nil || !res.Compatible || res.Highest != "0.14.0" || res.SkewWarning == "" {
		t.Fatalf("expected skew warning for 0.14.0 vs 0.13.3, got %+v err=%v", res, err)
	}

	highest, err := HighestClusterVersion([]string{"0.13.3", "0.14.1", "0.14.0"})
	if err != nil || highest != "0.14.1" {
		t.Fatalf("expected highest 0.14.1, got %q err=%v", highest, err)
	}

	invalid := []struct {
		a, b string
		want error
	}{
		{"", "0.14.0", ErrInvalidClusterVersion},
		{"0.14", "0.14.0", ErrInvalidClusterVersion},
		{"01.14.0", "0.14.0", ErrInvalidClusterVersion},
		{"0.14.0", "1.0.0", ErrIncompatibleMajorVersion},
		{"0.14.0", "0.12.0", ErrVersionSkewExceeded},
	}
	for _, tc := range invalid {
		err := ValidateClusterJoinVersion(tc.a, tc.b)
		if !errors.Is(err, tc.want) {
			t.Fatalf("ValidateClusterJoinVersion(%q, %q) = %v, want %v", tc.a, tc.b, err, tc.want)
		}
	}
}

func TestDefaultClusterPortRulesAndSubnetGuards(t *testing.T) {
	t.Parallel()
	rules, err := DefaultClusterPortRules(DefaultPrivateSubnet)
	if err != nil {
		t.Fatalf("DefaultClusterPortRules failed: %v", err)
	}
	if len(rules) != 9 {
		t.Fatalf("expected 9 cluster UFW rules, got %d", len(rules))
	}
	if _, err := DefaultClusterPortRules("0.0.0.0/0"); err == nil {
		t.Fatal("expected wildcard CIDR rejection")
	}
	if _, err := DefaultClusterPortRules("8.8.8.0/24"); err == nil {
		t.Fatal("expected public CIDR rejection")
	}

	spec := TLSConfigSpec{
		PrivateSubnet: DefaultPrivateSubnet,
		AllowedPorts:  rules,
	}
	allowed := []struct {
		ip    string
		proto string
		port  int
	}{
		{"10.200.0.101", "tcp", 2379},
		{"10.200.0.102", "tcp", 2380},
		{"10.200.0.103", "tcp", 5403},
		{"10.200.0.101", "udp", 5404},
		{"10.200.0.101", "udp", 5405},
		{"10.200.0.101", "tcp", 5432},
		{"10.200.0.101", "tcp", 8008},
		{"10.200.0.101", "tcp", 16514},
		{"10.200.0.101", "tcp", 49152},
		{"10.200.0.101", "tcp", 49215},
		{"10.200.0.101", "tcp", 8080},
		{"10.200.0.101", "vrrp", 112},
		{"127.0.0.1", "tcp", 2379},
	}
	for _, tc := range allowed {
		if !spec.AllowsTarget(net.ParseIP(tc.ip), tc.proto, tc.port) {
			t.Fatalf("expected target allowed: %+v", tc)
		}
	}
	denied := []struct {
		ip    string
		proto string
		port  int
	}{
		{"10.200.0.200", "tcp", 2379},
		{"8.8.8.8", "tcp", 8080},
		{"10.200.0.101", "tcp", 5404},
		{"10.200.0.101", "tcp", 49216},
		{"10.200.0.101", "tcp", 22},
	}
	for _, tc := range denied {
		if spec.AllowsTarget(net.ParseIP(tc.ip), tc.proto, tc.port) {
			t.Fatalf("expected target denied: %+v", tc)
		}
	}
}

type testPKI struct {
	dir        string
	caPath     string
	serverCert string
	serverKey  string
	clientCert string
	clientKey  string
	crlEmpty   string
	crlRevoked string
	crlExpired string
}

func makeTestPKI(t *testing.T) testPKI {
	t.Helper()
	dir := t.TempDir()
	now := time.Now().UTC()

	caKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	caTmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "SparkVE Test CA"},
		NotBefore:             now.Add(-1 * time.Hour),
		NotAfter:              now.Add(24 * time.Hour),
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
		BasicConstraintsValid: true,
		IsCA:                  true,
	}
	caDER, err := x509.CreateCertificate(rand.Reader, caTmpl, caTmpl, &caKey.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	caCert, err := x509.ParseCertificate(caDER)
	if err != nil {
		t.Fatal(err)
	}

	writePEM := func(name, typ string, der []byte) string {
		p := filepath.Join(dir, name)
		data := pem.EncodeToMemory(&pem.Block{Type: typ, Bytes: der})
		if err := os.WriteFile(p, data, 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	issueLeaf := func(serial int64, cn string, ext []x509.ExtKeyUsage, ips []net.IP) (string, string) {
		k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		tmpl := &x509.Certificate{
			SerialNumber: big.NewInt(serial),
			Subject:      pkix.Name{CommonName: cn},
			NotBefore:    now.Add(-1 * time.Hour),
			NotAfter:     now.Add(24 * time.Hour),
			KeyUsage:     x509.KeyUsageDigitalSignature,
			ExtKeyUsage:  ext,
			IPAddresses:  ips,
		}
		der, err := x509.CreateCertificate(rand.Reader, tmpl, caCert, &k.PublicKey, caKey)
		if err != nil {
			t.Fatal(err)
		}
		keyDER, err := x509.MarshalPKCS8PrivateKey(k)
		if err != nil {
			t.Fatal(err)
		}
		return writePEM(cn+".crt", "CERTIFICATE", der), writePEM(cn+".key", "PRIVATE KEY", keyDER)
	}
	writeCRL := func(name string, num int64, nextUpdate time.Time, revoked []int64) string {
		entries := make([]x509.RevocationListEntry, 0, len(revoked))
		for _, s := range revoked {
			entries = append(entries, x509.RevocationListEntry{SerialNumber: big.NewInt(s), RevocationTime: now.Add(-5 * time.Minute)})
		}
		der, err := x509.CreateRevocationList(rand.Reader, &x509.RevocationList{
			Number:                    big.NewInt(num),
			ThisUpdate:                now.Add(-1 * time.Minute),
			NextUpdate:                nextUpdate,
			RevokedCertificateEntries: entries,
		}, caCert, caKey)
		if err != nil {
			t.Fatal(err)
		}
		return writePEM(name, "X509 CRL", der)
	}

	sCert, sKey := issueLeaf(10, "server", []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}, []net.IP{net.ParseIP("127.0.0.1")})
	cCert, cKey := issueLeaf(20, "client", []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}, nil)
	return testPKI{
		dir:        dir,
		caPath:     writePEM("ca.pem", "CERTIFICATE", caDER),
		serverCert: sCert,
		serverKey:  sKey,
		clientCert: cCert,
		clientKey:  cKey,
		crlEmpty:   writeCRL("empty.crl", 1, now.Add(time.Hour), nil),
		crlRevoked: writeCRL("revoked.crl", 2, now.Add(time.Hour), []int64{20}),
		crlExpired: writeCRL("expired.crl", 3, now.Add(-1*time.Minute), nil),
	}
}

func TestBuildTLSConfigMTLSAndCRL(t *testing.T) {
	t.Parallel()
	pki := makeTestPKI(t)

	srvSpec, err := DefaultTLSConfigSpec(pki.caPath, pki.serverCert, pki.serverKey, pki.crlEmpty, "")
	if err != nil {
		t.Fatal(err)
	}
	srvCfg, err := srvSpec.BuildTLSConfig()
	if err != nil {
		t.Fatalf("build server TLS config: %v", err)
	}
	ln, err := tls.Listen("tcp", "127.0.0.1:0", srvCfg)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	go func() {
		for {
			c, acceptErr := ln.Accept()
			if acceptErr != nil {
				return
			}
			_ = c.(*tls.Conn).Handshake()
			_ = c.Close()
		}
	}()

	// Valid TLS 1.3 mTLS handshake succeeds.
	cliSpec, _ := DefaultTLSConfigSpec(pki.caPath, pki.clientCert, pki.clientKey, pki.crlEmpty, "127.0.0.1")
	cliCfg, err := cliSpec.BuildTLSConfig()
	if err != nil {
		t.Fatalf("build client TLS config: %v", err)
	}
	conn, err := tls.Dial("tcp", ln.Addr().String(), cliCfg)
	if err != nil {
		t.Fatalf("expected valid mTLS handshake, got %v", err)
	}
	if conn.ConnectionState().Version != tls.VersionTLS13 {
		t.Fatalf("expected TLS 1.3, got 0x%x", conn.ConnectionState().Version)
	}
	_ = conn.Close()

	// Revoked client certificate is rejected by server CRL verifier.
	revSpec, _ := DefaultTLSConfigSpec(pki.caPath, pki.serverCert, pki.serverKey, pki.crlRevoked, "")
	revCfg, err := revSpec.BuildTLSConfig()
	if err != nil {
		t.Fatalf("build revoked server TLS config: %v", err)
	}
	revLn, err := tls.Listen("tcp", "127.0.0.1:0", revCfg)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = revLn.Close() }()
	revErrCh := make(chan error, 1)
	go func() {
		c, acceptErr := revLn.Accept()
		if acceptErr != nil {
			revErrCh <- acceptErr
			return
		}
		defer func() { _ = c.Close() }()
		revErrCh <- c.(*tls.Conn).Handshake()
	}()
	c2, dialErr := tls.Dial("tcp", revLn.Addr().String(), cliCfg)
	if dialErr == nil {
		_ = c2.Close()
	}
	if srvErr := <-revErrCh; srvErr == nil {
		t.Fatal("expected server to reject revoked client certificate")
	}

	// Expired CRL fails closed.
	expSpec, _ := DefaultTLSConfigSpec(pki.caPath, pki.serverCert, pki.serverKey, pki.crlExpired, "")
	if _, err := expSpec.BuildTLSConfig(); err == nil {
		t.Fatal("expected expired CRL rejection")
	}

	// Lower MinVersion rejected.
	lowSpec := srvSpec
	lowSpec.MinVersion = tls.VersionTLS12
	if _, err := lowSpec.BuildTLSConfig(); err == nil {
		t.Fatal("expected TLS 1.2 MinVersion rejection")
	}

	// Traversal path rejected.
	travSpec := srvSpec
	travSpec.CRLFile = filepath.Join(pki.dir, "..", "bad.crl")
	if _, err := travSpec.BuildTLSConfig(); err == nil {
		t.Fatal("expected path traversal rejection")
	}
}
