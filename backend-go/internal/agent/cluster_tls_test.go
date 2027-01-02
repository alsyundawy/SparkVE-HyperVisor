package agent

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type agentTestPKI struct {
	caPath     string
	serverCert string
	serverKey  string
	clientCert string
	clientKey  string
	crlEmpty   string
	crlRevSrv  string
	crlExpired string
}

func makeAgentTestPKI(t *testing.T) agentTestPKI {
	t.Helper()
	dir := t.TempDir()
	now := time.Now().UTC()

	caKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	caTmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "SparkVE Agent Test CA"},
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
		if err := os.WriteFile(p, pem.EncodeToMemory(&pem.Block{Type: typ, Bytes: der}), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	issue := func(serial int64, cn string, ext []x509.ExtKeyUsage, ips []net.IP) (string, string) {
		k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		der, err := x509.CreateCertificate(rand.Reader, &x509.Certificate{
			SerialNumber: big.NewInt(serial),
			Subject:      pkix.Name{CommonName: cn},
			NotBefore:    now.Add(-1 * time.Hour),
			NotAfter:     now.Add(24 * time.Hour),
			KeyUsage:     x509.KeyUsageDigitalSignature,
			ExtKeyUsage:  ext,
			IPAddresses:  ips,
		}, caCert, &k.PublicKey, caKey)
		if err != nil {
			t.Fatal(err)
		}
		kDER, err := x509.MarshalPKCS8PrivateKey(k)
		if err != nil {
			t.Fatal(err)
		}
		return writePEM(cn+".crt", "CERTIFICATE", der), writePEM(cn+".key", "PRIVATE KEY", kDER)
	}
	writeCRL := func(name string, num int64, nextUpdate time.Time, revoked []int64) string {
		entries := make([]x509.RevocationListEntry, 0, len(revoked))
		for _, s := range revoked {
			entries = append(entries, x509.RevocationListEntry{SerialNumber: big.NewInt(s), RevocationTime: now.Add(-1 * time.Minute)})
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

	sCert, sKey := issue(100, "etcd-server", []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}, []net.IP{net.ParseIP("127.0.0.1")})
	cCert, cKey := issue(200, "etcd-client", []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}, nil)
	return agentTestPKI{
		caPath:     writePEM("ca.pem", "CERTIFICATE", caDER),
		serverCert: sCert,
		serverKey:  sKey,
		clientCert: cCert,
		clientKey:  cKey,
		crlEmpty:   writeCRL("empty.crl", 1, now.Add(time.Hour), nil),
		crlRevSrv:  writeCRL("rev-srv.crl", 2, now.Add(time.Hour), []int64{100}),
		crlExpired: writeCRL("expired.crl", 3, now.Add(-1*time.Minute), nil),
	}
}

func startMTLSServer(t *testing.T, pki agentTestPKI, handler http.Handler) *httptest.Server {
	t.Helper()
	caPEM, err := os.ReadFile(pki.caPath)
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(caPEM) {
		t.Fatal("append CA failed")
	}
	pair, err := tls.LoadX509KeyPair(pki.serverCert, pki.serverKey)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewUnstartedServer(handler)
	srv.TLS = &tls.Config{
		MinVersion:   tls.VersionTLS13,
		ClientCAs:    pool,
		ClientAuth:   tls.RequireAndVerifyClientCert,
		Certificates: []tls.Certificate{pair},
	}
	srv.StartTLS()
	t.Cleanup(srv.Close)
	return srv
}

func clearTLSEnv(t *testing.T) {
	t.Helper()
	for _, k := range []string{
		"SPARKVE_ETCD_CA_FILE",
		"SPARKVE_ETCD_CERT_FILE",
		"SPARKVE_ETCD_KEY_FILE",
		"SPARKVE_ETCD_CRL_FILE",
		"SPARKVE_PEER_CRL_FILE",
		"SPARKVE_ETCD_ALLOWED_HOSTS",
		"SPARKVE_CLUSTER_ALLOWED_HOSTS",
		"SPARKVE_ETCD_ENDPOINTS",
		"SPARKVE_CLUSTER_PEERS",
		"SPARKVE_CLUSTER_TOKEN",
	} {
		t.Setenv(k, "")
	}
}

func TestEtcdAndPeerMTLSAndRevocation(t *testing.T) {
	pki := makeAgentTestPKI(t)
	srv := startMTLSServer(t, pki, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/health":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"health":"true"}`))
		case "/api/telemetry":
			if r.URL.Query().Get("local") != "1" {
				http.Error(w, "missing local=1", http.StatusBadRequest)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"nodes":[{"id":"node2","hostname":"node2","memoryTotalGb":64,"memoryUsedGb":16}]}`))
		default:
			http.NotFound(w, r)
		}
	}))

	// 1. Valid TLS 1.3 mTLS with clean CRL succeeds for etcd and peers.
	clearTLSEnv(t)
	t.Setenv("SPARKVE_ETCD_CA_FILE", pki.caPath)
	t.Setenv("SPARKVE_ETCD_CERT_FILE", pki.clientCert)
	t.Setenv("SPARKVE_ETCD_KEY_FILE", pki.clientKey)
	t.Setenv("SPARKVE_ETCD_CRL_FILE", pki.crlEmpty)
	t.Setenv("SPARKVE_ETCD_ENDPOINTS", srv.URL)
	t.Setenv("SPARKVE_CLUSTER_PEERS", srv.URL)
	t.Setenv("SPARKVE_CLUSTER_TOKEN", "tok-test-123")
	t.Setenv("SPARKVE_CLUSTER_ALLOWED_HOSTS", "127.0.0.1")

	h := ProbeEtcdHealth()
	if !h.Configured || h.Total != 1 || h.Healthy != 1 || h.TLSMode != "mtls-tls1.3" {
		t.Fatalf("expected healthy mTLS etcd, got %+v", h)
	}
	nodes := ProbePeerNodes()
	if len(nodes) != 1 || nodes[0].Hostname != "node2" {
		t.Fatalf("expected 1 mTLS peer node, got %+v", nodes)
	}
	stats := SnapshotPeerProbeStats()
	if len(stats) != 1 || !stats[0].Reachable || stats[0].TLSMode != "mtls-tls1.3" {
		t.Fatalf("expected reachable peer probe stat, got %+v", stats)
	}

	// 2. Revoked server cert is rejected via SPARKVE_ETCD_CRL_FILE and SPARKVE_PEER_CRL_FILE.
	t.Setenv("SPARKVE_ETCD_CRL_FILE", pki.crlRevSrv)
	t.Setenv("SPARKVE_PEER_CRL_FILE", pki.crlRevSrv)
	hRev := ProbeEtcdHealth()
	if hRev.Healthy != 0 || len(hRev.Unhealthy) != 1 {
		t.Fatalf("expected revoked etcd rejection, got %+v", hRev)
	}
	if got := ProbePeerNodes(); len(got) != 0 {
		t.Fatalf("expected revoked peer rejection, got %+v", got)
	}
	stats = SnapshotPeerProbeStats()
	if len(stats) != 1 || stats[0].Reachable || stats[0].Transitions < 1 {
		t.Fatalf("expected transition recorded after revoke, got %+v", stats)
	}

	// 3. Expired CRL fails closed.
	t.Setenv("SPARKVE_ETCD_CRL_FILE", pki.crlExpired)
	hExp := ProbeEtcdHealth()
	if hExp.Healthy != 0 || !strings.Contains(strings.ToLower(hExp.Reason), "crl") {
		t.Fatalf("expected expired CRL rejection, got %+v", hExp)
	}

	// 4. Plaintext http:// is rejected when TLS env is configured.
	plainSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"health":"true"}`))
	}))
	defer plainSrv.Close()
	t.Setenv("SPARKVE_ETCD_CRL_FILE", pki.crlEmpty)
	t.Setenv("SPARKVE_ETCD_ENDPOINTS", plainSrv.URL)
	hDown := ProbeEtcdHealth()
	if hDown.Healthy != 0 || len(hDown.Unhealthy) != 1 {
		t.Fatalf("expected plaintext downgrade rejection when TLS env is set, got %+v", hDown)
	}

	// 5. https:// without TLS env fails closed.
	clearTLSEnv(t)
	t.Setenv("SPARKVE_ETCD_ENDPOINTS", srv.URL)
	hNoTLS := ProbeEtcdHealth()
	if hNoTLS.Healthy != 0 || len(hNoTLS.Unhealthy) != 1 {
		t.Fatalf("expected https without TLS env rejection, got %+v", hNoTLS)
	}

	// 6. Explicit http:// fallback works only when NO TLS env is set.
	clearTLSEnv(t)
	t.Setenv("SPARKVE_ETCD_ENDPOINTS", plainSrv.URL)
	hPlain := ProbeEtcdHealth()
	if hPlain.Healthy != 1 || hPlain.TLSMode != "plaintext-fallback" {
		t.Fatalf("expected explicit http fallback, got %+v", hPlain)
	}
}

func TestAllowlistAndHostPinning(t *testing.T) {
	allow, err := parseClusterAllowlist("10.200.0.96/28,127.0.0.1:2379")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := parseClusterTarget("http://10.200.0.101:2379", allow, false); err != nil {
		t.Fatalf("expected pinned private subnet target allowed, got %v", err)
	}
	if _, err := parseClusterTarget("http://10.200.0.200:2379", allow, false); err == nil {
		t.Fatal("expected out-of-subnet target rejected")
	}
	if _, err := parseClusterTarget("http://127.0.0.1:2380", allow, false); err == nil {
		t.Fatal("expected mismatched pinned port rejected")
	}
	if _, err := parseClusterTarget("http://8.8.8.8:2379", nil, false); err == nil {
		t.Fatal("expected public IP rejected")
	}
	if _, err := parseClusterTarget("http://localhost:2379", nil, false); err == nil {
		t.Fatal("expected DNS hostname rejected")
	}
	if _, err := parseClusterAllowlist("0.0.0.0/0"); err == nil {
		t.Fatal("expected wildcard allowlist rejected")
	}
}
