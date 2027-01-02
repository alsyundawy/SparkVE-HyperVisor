package api

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/sparkve/sparkved/internal/console"
	"github.com/sparkve/sparkved/internal/hypervisor"
	"github.com/sparkve/sparkved/internal/models"
	"github.com/sparkve/sparkved/internal/observability"
	"github.com/sparkve/sparkved/internal/secrets"
)

const (
	adminToken   = "test-admin-token-0123456789abcdef"
	auditorToken = "test-auditor-token-0123456789abcd"
)

func TestHealthAndStrictBearerAuth(t *testing.T) {
	store := NewStore(&hypervisor.UnavailableDriver{Reason: "test unavailable"})
	store.RegisterToken(adminToken, "admin@test.local", models.RoleSuperAdmin)
	store.RegisterToken(auditorToken, "audit@test.local", models.RoleAuditor)
	router := NewRouter(store)

	req := httptest.NewRequest(http.MethodGet, "/api/health", nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for health, got %d", rec.Code)
	}
	if !bytes.Contains(rec.Body.Bytes(), []byte(`"version":"0.15.0"`)) {
		t.Fatalf("expected health version 0.15.0, got %s", rec.Body.String())
	}
	if bytes.Contains(rec.Body.Bytes(), []byte(`"endpoints"`)) || bytes.Contains(rec.Body.Bytes(), []byte(`"unhealthy"`)) {
		t.Fatalf("public /api/health must not expose internal etcd endpoints: %s", rec.Body.String())
	}

	// Spoofed X-SparkVE-Role without Bearer token MUST be rejected with 401
	req = httptest.NewRequest(http.MethodPost, "/api/instances", bytes.NewBufferString(`{"name":"web-01"}`))
	req.Header.Set("X-SparkVE-Role", "SuperAdmin")
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 when Bearer token missing (even with spoofed header), got %d", rec.Code)
	}

	// Auditor token calling privileged route MUST return 403
	req = httptest.NewRequest(http.MethodPost, "/api/instances", bytes.NewBufferString(`{"name":"web-01"}`))
	req.Header.Set("Authorization", "Bearer "+auditorToken)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for Auditor vm:create, got %d", rec.Code)
	}

	// SuperAdmin token calling unavailable hypervisor routes MUST return 503
	for _, tc := range []struct{ method, path string }{
		{http.MethodGet, "/api/instances/vm-1"},
		{http.MethodPost, "/api/instances"},
		{http.MethodPost, "/api/instances/cloudinit"},
		{http.MethodPut, "/api/instances/vm-1"},
		{http.MethodPost, "/api/snapshots/run"},
		{http.MethodPost, "/api/backups/bkp-1/run"},
		{http.MethodGet, "/api/storages/str-1/rbd-images"},
	} {
		req = httptest.NewRequest(tc.method, tc.path, bytes.NewBufferString(`{}`))
		req.Header.Set("Authorization", "Bearer "+adminToken)
		rec = httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusServiceUnavailable {
			t.Fatalf("expected 503 for %s %s, got %d", tc.method, tc.path, rec.Code)
		}
	}
}

func TestStorageNetworkIPAMAndAuditChain(t *testing.T) {
	store := NewStore(&hypervisor.UnavailableDriver{})
	store.RegisterToken(adminToken, "admin@test.local", models.RoleSuperAdmin)
	router := NewRouter(store)

	// Path traversal rejected
	bad := bytes.NewBufferString(`{"name":"badpool","type":"Local","content":"ISOs","path":"/tmp/../etc","shared":false,"totalGb":500}`)
	req := httptest.NewRequest(http.MethodPost, "/api/storages", bad)
	req.Header.Set("Authorization", "Bearer "+adminToken)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for traversal path, got %d", rec.Code)
	}

	// Invalid CIDR rejected
	badNet := bytes.NewBufferString(`{"name":"vmbr9","type":"bridge","nodeId":"local","slaves":["eth0"],"cidr":"999.999.1.0/24","gateway":"10.0.0.1","mtu":1500}`)
	req = httptest.NewRequest(http.MethodPost, "/api/networks", badNet)
	req.Header.Set("Authorization", "Bearer "+adminToken)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid CIDR, got %d", rec.Code)
	}

	// Valid bridge definition persisted with metadataOnly flag
	netBody := bytes.NewBufferString(`{"name":"vmbr0","type":"bridge","nodeId":"local","slaves":["eth0"],"cidr":"10.20.20.0/24","gateway":"10.20.20.1","mtu":1500}`)
	req = httptest.NewRequest(http.MethodPost, "/api/networks", netBody)
	req.Header.Set("Authorization", "Bearer "+adminToken)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated || !bytes.Contains(rec.Body.Bytes(), []byte(`"metadataOnly":true`)) {
		t.Fatalf("expected 201 metadataOnly network, got %d: %s", rec.Code, rec.Body.String())
	}

	// interfaces-config emits bridge-ports stanza
	req = httptest.NewRequest(http.MethodGet, "/api/networks/interfaces-config", nil)
	req.Header.Set("Authorization", "Bearer "+adminToken)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if !bytes.Contains(rec.Body.Bytes(), []byte(`bridge-ports eth0`)) {
		t.Fatalf("expected bridge-ports stanza, got %s", rec.Body.String())
	}

	// IPAM pool capacity enforcement
	poolBody := bytes.NewBufferString(`{"name":"tiny-pool","interfaceName":"vmbr0","network":"10.20.20.0/24","gateway":"10.20.20.1","dns1":"1.1.1.1","dns2":"9.9.9.9","startIp":"10.20.20.10","endIp":"10.20.20.10","totalIps":1,"enabled":true}`)
	req = httptest.NewRequest(http.MethodPost, "/api/ip-pools", poolBody)
	req.Header.Set("Authorization", "Bearer "+adminToken)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201 for pool creation, got %d: %s", rec.Code, rec.Body.String())
	}
	var created struct {
		Pool models.IPPool `json:"pool"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatalf("failed to decode created pool: %v", err)
	}

	req = httptest.NewRequest(http.MethodPost, "/api/ip-pools/"+created.Pool.ID+"/assign", bytes.NewBufferString(`{"ip":"10.20.20.10","vmName":"app-01"}`))
	req.Header.Set("Authorization", "Bearer "+adminToken)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 assigning first IP, got %d", rec.Code)
	}

	req = httptest.NewRequest(http.MethodPost, "/api/ip-pools/"+created.Pool.ID+"/assign", bytes.NewBufferString(`{"ip":"10.20.20.11","vmName":"app-02"}`))
	req.Header.Set("Authorization", "Bearer "+adminToken)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusConflict {
		t.Fatalf("expected 409 when IP pool at capacity, got %d", rec.Code)
	}

	// Verify audit SHA-256 chain integrity
	req = httptest.NewRequest(http.MethodGet, "/api/audit/verify", nil)
	req.Header.Set("Authorization", "Bearer "+adminToken)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte(`"valid":true`)) {
		t.Fatalf("expected valid audit chain, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestEnterpriseParityRoutes(t *testing.T) {
	store := NewStore(&hypervisor.UnavailableDriver{Reason: "test unavailable"})
	store.RegisterToken(adminToken, "admin@test.local", models.RoleSuperAdmin)
	router := NewRouter(store)

	// Orchestrator plan create + unavailable action returns 503
	req := httptest.NewRequest(http.MethodPost, "/api/orchestrators/docker", bytes.NewBufferString(`{"name":"docker-lab","mode":"cluster","primaryCount":1,"workerCount":2,"primaryVcpus":4,"primaryMemoryGb":8,"primaryDiskGb":64,"workerVcpus":4,"workerMemoryGb":8,"workerDiskGb":64,"baseImage":"debian-13","storagePool":"local","networkBridge":"vmbr0"}`))
	req.Header.Set("Authorization", "Bearer "+adminToken)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201 for orchestrator plan, got %d: %s", rec.Code, rec.Body.String())
	}

	// Firewall rule + nftables preview
	req = httptest.NewRequest(http.MethodPost, "/api/firewall/rules", bytes.NewBufferString(`{"name":"allow-ssh","direction":"in","protocol":"tcp","port":"22","sourceCidr":"10.0.0.0/8","destCidr":"any","action":"accept","enabled":true,"comment":"mgmt"}`))
	req.Header.Set("Authorization", "Bearer "+adminToken)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201 for firewall rule, got %d: %s", rec.Code, rec.Body.String())
	}
	req = httptest.NewRequest(http.MethodGet, "/api/firewall/nftables-config", nil)
	req.Header.Set("Authorization", "Bearer "+adminToken)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte(`tcp dport 22`)) {
		t.Fatalf("expected nftables tcp rule, got %d: %s", rec.Code, rec.Body.String())
	}

	// Integrations POST, PUT & SSRF-guarded test
	req = httptest.NewRequest(http.MethodPost, "/api/integrations/vmware", bytes.NewBufferString(`{"name":"vc-lab","endpointUrl":"https://127.0.0.1/sdk","username":"readonly","datacenter":"dc1","secretRef":"env:VC_PASS","verifyTls":true}`))
	req.Header.Set("Authorization", "Bearer "+adminToken)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201 for integration create, got %d: %s", rec.Code, rec.Body.String())
	}
	var created struct {
		Connection models.IntegrationConnection `json:"connection"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode integration: %v", err)
	}
	req = httptest.NewRequest(http.MethodPut, "/api/integrations/vmware/"+created.Connection.ID, bytes.NewBufferString(`{"name":"vc-lab-2","endpointUrl":"https://127.0.0.1/sdk","username":"readonly","datacenter":"dc2","secretRef":"env:VC_PASS","verifyTls":true}`))
	req.Header.Set("Authorization", "Bearer "+adminToken)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for integration update, got %d: %s", rec.Code, rec.Body.String())
	}
	req = httptest.NewRequest(http.MethodPost, "/api/integrations/vmware/"+created.Connection.ID+"/test", nil)
	req.Header.Set("Authorization", "Bearer "+adminToken)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusServiceUnavailable || !bytes.Contains(rec.Body.Bytes(), []byte(`INTEGRATION_PROBE_BLOCKED`)) {
		t.Fatalf("expected 503 SSRF block, got %d: %s", rec.Code, rec.Body.String())
	}

	// VMA traversal blocked & terminal allowlist enforced
	req = httptest.NewRequest(http.MethodPost, "/api/integrations/proxmox/vma/import", bytes.NewBufferString(`{"vmaPath":"/etc/passwd.vma"}`))
	req.Header.Set("Authorization", "Bearer "+adminToken)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for leading-slash VMA path, got %d", rec.Code)
	}

	req = httptest.NewRequest(http.MethodPost, "/api/terminal/run-diagnostic", bytes.NewBufferString(`{"commandId":"rm -rf /"}`))
	req.Header.Set("Authorization", "Bearer "+adminToken)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for non-allowlisted terminal command, got %d", rec.Code)
	}
}

func TestSecurityHardeningAndNegativeEdgeCases(t *testing.T) {
	store := NewStore(&hypervisor.UnavailableDriver{Reason: "test unavailable"})
	store.RegisterToken(adminToken, "admin@test.local", models.RoleSuperAdmin)
	router := NewRouter(store)

	// SEC-FIX-02: CRLF/directive injection rejected in gateway & slaves
	for _, payload := range []string{
		`{"name":"vmbr1","type":"bridge","nodeId":"local","slaves":["eth0"],"cidr":"10.1.0.0/24","gateway":"10.1.0.1\n\tpost-up id","mtu":1500}`,
		`{"name":"vmbr2","type":"bridge","nodeId":"local","slaves":["eth0\n\tpost-up id"],"cidr":"10.2.0.0/24","gateway":"10.2.0.1","mtu":1500}`,
	} {
		req := httptest.NewRequest(http.MethodPost, "/api/networks", bytes.NewBufferString(payload))
		req.Header.Set("Authorization", "Bearer "+adminToken)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 for interfaces injection payload, got %d: %s", rec.Code, rec.Body.String())
		}
	}

	// IPv6 CIDR emits inet6 static
	req := httptest.NewRequest(http.MethodPost, "/api/networks", bytes.NewBufferString(`{"name":"vmbr6","type":"bridge","nodeId":"local","slaves":["eth0"],"cidr":"2001:db8::/64","gateway":"2001:db8::1","mtu":1500}`))
	req.Header.Set("Authorization", "Bearer "+adminToken)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201 for IPv6 bridge, got %d: %s", rec.Code, rec.Body.String())
	}
	req = httptest.NewRequest(http.MethodGet, "/api/networks/interfaces-config", nil)
	req.Header.Set("Authorization", "Bearer "+adminToken)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if !bytes.Contains(rec.Body.Bytes(), []byte("iface vmbr6 inet6 static")) {
		t.Fatalf("expected inet6 static stanza, got %s", rec.Body.String())
	}

	// SEC-FIX-04: Scoped nftables flush & strict port bounds
	req = httptest.NewRequest(http.MethodGet, "/api/firewall/nftables-config", nil)
	req.Header.Set("Authorization", "Bearer "+adminToken)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if bytes.Contains(rec.Body.Bytes(), []byte("flush ruleset")) || !bytes.Contains(rec.Body.Bytes(), []byte("flush table inet sparkve_firewall")) {
		t.Fatalf("expected scoped table flush without global flush ruleset, got %s", rec.Body.String())
	}
	for _, badPort := range []string{"99999", "9000-80", "0"} {
		body := `{"name":"bad-port","direction":"in","protocol":"tcp","port":"` + badPort + `","sourceCidr":"any","destCidr":"any","action":"drop","enabled":true}`
		req = httptest.NewRequest(http.MethodPost, "/api/firewall/rules", bytes.NewBufferString(body))
		req.Header.Set("Authorization", "Bearer "+adminToken)
		rec = httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 for invalid port %s, got %d", badPort, rec.Code)
		}
	}

	// SEC-FIX-03: Reject plaintext secretRef & IPv4-mapped IPv6 SSRF
	req = httptest.NewRequest(http.MethodPost, "/api/integrations/vmware", bytes.NewBufferString(`{"name":"vc-bad","endpointUrl":"https://[::ffff:127.0.0.1]/sdk","username":"ro","datacenter":"dc1","secretRef":"plaintext-pw","verifyTls":true}`))
	req.Header.Set("Authorization", "Bearer "+adminToken)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for non-env/vault secretRef, got %d", rec.Code)
	}
	if !isDisallowedProbeHostGo("::ffff:127.0.0.1") || !isDisallowedProbeHostGo("host.internal") || !isDisallowedProbeHostGo("svc.local") {
		t.Fatalf("expected IPv4-mapped loopback and .internal/.local hosts to be blocked")
	}

	// SEC-FIX-07: Reject trailing JSON tokens & backslash in VMA scan
	req = httptest.NewRequest(http.MethodPost, "/api/integrations/proxmox/vma/scan", bytes.NewBufferString(`{"subDir":"a\\..\\b"}`))
	req.Header.Set("Authorization", "Bearer "+adminToken)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for backslash VMA subDir, got %d", rec.Code)
	}
	req = httptest.NewRequest(http.MethodPost, "/api/storages", bytes.NewBufferString(`{"name":"okpool","type":"Local","content":"ISOs","path":"/var/lib/vz","shared":false,"totalGb":500}{"extra":true}`))
	req.Header.Set("Authorization", "Bearer "+adminToken)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for trailing JSON payload, got %d", rec.Code)
	}

	// HYG-02: Snapshot policy PUT + double-dot orchestrator rejection + duplicate 409
	req = httptest.NewRequest(http.MethodPost, "/api/orchestrators/docker", bytes.NewBufferString(`{"name":"bad..name","mode":"cluster","primaryCount":1,"workerCount":0,"primaryVcpus":2,"primaryMemoryGb":4,"primaryDiskGb":20,"baseImage":"debian-13","storagePool":"local","networkBridge":"vmbr0"}`))
	req.Header.Set("Authorization", "Bearer "+adminToken)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for double-dot orchestrator name, got %d", rec.Code)
	}
	req = httptest.NewRequest(http.MethodPost, "/api/snapshots/policies", bytes.NewBufferString(`{"name":"hourly-db","targetScope":"vm:db","schedule":"0 * * * *","retentionCount":24,"includeRam":false,"enabled":true}`))
	req.Header.Set("Authorization", "Bearer "+adminToken)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201 for snapshot policy, got %d: %s", rec.Code, rec.Body.String())
	}
	var snapCreated struct {
		Policy models.SnapshotPolicy `json:"policy"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &snapCreated); err != nil {
		t.Fatalf("decode snapshot policy: %v", err)
	}
	req = httptest.NewRequest(http.MethodPut, "/api/snapshots/policies/"+snapCreated.Policy.ID, bytes.NewBufferString(`{"name":"hourly-db","targetScope":"vm:db","schedule":"*/30 * * * *","retentionCount":48,"includeRam":false,"enabled":true}`))
	req.Header.Set("Authorization", "Bearer "+adminToken)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for snapshot policy PUT, got %d: %s", rec.Code, rec.Body.String())
	}

	// SEC-FIX-06: Deleting leading audit entry MUST invalidate chain verification
	store.mu.Lock()
	store.recordAuditLocked("admin", models.RoleSuperAdmin, "test:1", "r1", "local", "success", "d1")
	store.recordAuditLocked("admin", models.RoleSuperAdmin, "test:2", "r2", "local", "success", "d2")
	store.auditLog = store.auditLog[:len(store.auditLog)-1]
	verifyRes := VerifyAuditChainAnchored(store.auditLog, store.auditAnchorHash, store.auditTruncatedCount)
	store.mu.Unlock()
	if verifyRes.Valid {
		t.Fatalf("expected invalid audit chain after deleting leading entry")
	}

	// Audit truncation anchor stays valid across >500 events
	tStore := NewStore(&hypervisor.UnavailableDriver{})
	tStore.mu.Lock()
	for i := 0; i < 505; i++ {
		tStore.recordAuditLocked("admin", models.RoleSuperAdmin, "bulk", "r", "local", "success", "d")
	}
	truncRes := VerifyAuditChainAnchored(tStore.auditLog, tStore.auditAnchorHash, tStore.auditTruncatedCount)
	tStore.mu.Unlock()
	if !truncRes.Valid || !truncRes.Truncated || truncRes.TruncatedCount != 5 {
		t.Fatalf("expected valid truncated audit chain (count=5), got %+v", truncRes)
	}
}

func TestGoAuthPersistenceWindowsAndDiscovery(t *testing.T) {
	t.Setenv("SPARKVE_CAPTCHA_REQUIRED", "0")
	dir := t.TempDir()
	store := NewStore(&hypervisor.UnavailableDriver{})
	if err := store.EnablePersistence(dir, "test-hmac-key-2027"); err != nil {
		t.Fatalf("enable persistence: %v", err)
	}
	router := NewRouter(store)

	// Auth status starts with needsSetup=true
	req := httptest.NewRequest(http.MethodGet, "/api/auth/status", nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte(`"needsSetup":true`)) {
		t.Fatalf("expected needsSetup=true, got %d: %s", rec.Code, rec.Body.String())
	}

	// Claim initial SuperAdmin with PBKDF2-SHA256
	req = httptest.NewRequest(http.MethodPost, "/api/auth/setup", bytes.NewBufferString(`{"name":"Go Admin","email":"goadmin@sparkve.test","password":"StrongGoPassword2027!"}`))
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201 setup, got %d: %s", rec.Code, rec.Body.String())
	}
	var setupResp struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &setupResp); err != nil || setupResp.Token == "" {
		t.Fatalf("invalid setup token response: %v", err)
	}

	// Second setup locked with 409
	req = httptest.NewRequest(http.MethodPost, "/api/auth/setup", bytes.NewBufferString(`{"name":"Evil","email":"evil@sparkve.test","password":"StrongGoPassword2027!"}`))
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusConflict {
		t.Fatalf("expected 409 relocked setup, got %d", rec.Code)
	}

	// Login works with PBKDF2 password
	req = httptest.NewRequest(http.MethodPost, "/api/auth/login", bytes.NewBufferString(`{"email":"goadmin@sparkve.test","password":"StrongGoPassword2027!"}`))
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 login, got %d: %s", rec.Code, rec.Body.String())
	}

	// Windows profiles & 5/5 diagnostic probes & overview shape
	wantClusterName, _ := os.Hostname()
	if strings.TrimSpace(wantClusterName) == "" {
		wantClusterName = "standalone-local"
	}
	for _, tc := range []struct{ method, path, body, want string }{
		{http.MethodGet, "/api/windows/profiles", "", `"benchmarksVerified":false`},
		{http.MethodGet, "/api/cluster/overview", "", `"clusterName":"` + wantClusterName + `"`},
		{http.MethodGet, "/api/telemetry", "", `"telemetry"`},
		{http.MethodGet, "/api/host/discovery", "", `"hostPools"`},
		{http.MethodGet, "/api/storages", "", `"hostPools"`},
		{http.MethodPost, "/api/terminal/run-diagnostic", `{"commandId":"memory"}`, `"readOnly":true`},
	} {
		req = httptest.NewRequest(tc.method, tc.path, bytes.NewBufferString(tc.body))
		req.Header.Set("Authorization", "Bearer "+setupResp.Token)
		rec = httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte(tc.want)) {
			t.Fatalf("expected 200 with %s for %s %s, got %d: %s", tc.want, tc.method, tc.path, rec.Code, rec.Body.String())
		}
	}

	// Verify /api/events requires auth and serves SSE with replay
	reqUnauth := httptest.NewRequest(http.MethodGet, "/api/events", nil)
	recUnauth := httptest.NewRecorder()
	router.ServeHTTP(recUnauth, reqUnauth)
	if recUnauth.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 on unauthenticated /api/events, got %d", recUnauth.Code)
	}
	seq, _, _ := store.events.Stats()
	if seq < 1 {
		t.Fatalf("expected real audit events published to SSE hub, got seq=%d", seq)
	}

	// Reload persisted store from disk with same HMAC key
	reloaded := NewStore(&hypervisor.UnavailableDriver{})
	if err := reloaded.EnablePersistence(dir, "test-hmac-key-2027"); err != nil {
		t.Fatalf("reload persistence: %v", err)
	}
	if reloaded.integrityError != "" || len(reloaded.users) != 1 {
		t.Fatalf("expected 1 persisted user with clean integrity, got err=%q users=%d", reloaded.integrityError, len(reloaded.users))
	}

	// Reload with WRONG HMAC key fails closed & locks /api/auth/setup with 503
	badReload := NewStore(&hypervisor.UnavailableDriver{})
	_ = badReload.EnablePersistence(dir, "wrong-hmac-key")
	badRouter := NewRouter(badReload)
	req = httptest.NewRequest(http.MethodPost, "/api/auth/setup", bytes.NewBufferString(`{"name":"Attacker","email":"a@b.test","password":"StrongGoPassword2027!"}`))
	rec = httptest.NewRecorder()
	badRouter.ServeHTTP(rec, req)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 STATE_STORE_LOCKED on HMAC mismatch, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestV016StorageSecretRefImageUploadMaintenanceAndCeph(t *testing.T) {
	isoDir := t.TempDir()
	t.Setenv("SPARKVE_ISO_DIR", isoDir)

	store := NewStore(&hypervisor.UnavailableDriver{Reason: "test unavailable"})
	store.RegisterToken(adminToken, "admin@test.local", models.RoleSuperAdmin)
	router := NewRouter(store)

	// Storage secretRef validation parity (reject plaintext, accept env:/vault:)
	req := httptest.NewRequest(http.MethodPost, "/api/storages", bytes.NewBufferString(`{"name":"badsec","type":"Ceph-RBD","content":"Disks","path":"/rbd","shared":true,"totalGb":500,"secretRef":"plaintext-key"}`))
	req.Header.Set("Authorization", "Bearer "+adminToken)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for plaintext storage secretRef, got %d: %s", rec.Code, rec.Body.String())
	}
	req = httptest.NewRequest(http.MethodPost, "/api/storages", bytes.NewBufferString(`{"name":"oksec","type":"Ceph-RBD","content":"Disks","path":"/rbd","poolName":"sparkve-rbd","shared":true,"totalGb":500,"secretRef":"env:CEPH_KEY"}`))
	req.Header.Set("Authorization", "Bearer "+adminToken)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201 for valid env: secretRef storage, got %d: %s", rec.Code, rec.Body.String())
	}

	// Streaming image upload: reject traversal and disallowed extension
	makeMultipart := func(filename string, content []byte) (*bytes.Buffer, string) {
		var buf bytes.Buffer
		mw := multipart.NewWriter(&buf)
		_ = mw.WriteField("osFamily", "Debian")
		fw, err := mw.CreateFormFile("file", filename)
		if err != nil {
			t.Fatalf("CreateFormFile: %v", err)
		}
		_, _ = fw.Write(content)
		_ = mw.Close()
		return &buf, mw.FormDataContentType()
	}

	for _, badName := range []string{"../evil.iso", "payload.exe", "nested/disk.qcow2"} {
		badBuf, badCT := makeMultipart(badName, []byte("bad"))
		req = httptest.NewRequest(http.MethodPost, "/api/images/upload", badBuf)
		req.Header.Set("Authorization", "Bearer "+adminToken)
		req.Header.Set("Content-Type", badCT)
		rec = httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 for invalid image filename %q, got %d: %s", badName, rec.Code, rec.Body.String())
		}
	}

	payload := []byte("sparkve-test-iso-bytes-v016")
	sum := sha256.Sum256(payload)
	wantSHA := hex.EncodeToString(sum[:])

	okBuf, okCT := makeMultipart("debian-test-13.iso", payload)
	req = httptest.NewRequest(http.MethodPost, "/api/images/upload", okBuf)
	req.Header.Set("Authorization", "Bearer "+adminToken)
	req.Header.Set("Content-Type", okCT)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated || !bytes.Contains(rec.Body.Bytes(), []byte(wantSHA)) {
		t.Fatalf("expected 201 with sha256=%s, got %d: %s", wantSHA, rec.Code, rec.Body.String())
	}

	// Duplicate upload rejected with 409
	dupBuf, dupCT := makeMultipart("debian-test-13.iso", payload)
	req = httptest.NewRequest(http.MethodPost, "/api/images/upload", dupBuf)
	req.Header.Set("Authorization", "Bearer "+adminToken)
	req.Header.Set("Content-Type", dupCT)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusConflict {
		t.Fatalf("expected 409 for duplicate image upload, got %d: %s", rec.Code, rec.Body.String())
	}

	// GET /api/images reflects live isoDir
	req = httptest.NewRequest(http.MethodGet, "/api/images", nil)
	req.Header.Set("Authorization", "Bearer "+adminToken)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte(`"isoDirAvailable":true`)) || !bytes.Contains(rec.Body.Bytes(), []byte(`debian-test-13.iso`)) {
		t.Fatalf("expected live ISO list, got %d: %s", rec.Code, rec.Body.String())
	}

	// Node maintenance GET + bad ID rejection + Corosync fail-closed 503 when unavailable
	req = httptest.NewRequest(http.MethodGet, "/api/nodes/node2/maintenance", nil)
	req.Header.Set("Authorization", "Bearer "+adminToken)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 GET node maintenance, got %d: %s", rec.Code, rec.Body.String())
	}
	req = httptest.NewRequest(http.MethodPost, "/api/nodes/bad..node/maintenance", nil)
	req.Header.Set("Authorization", "Bearer "+adminToken)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid node ID, got %d", rec.Code)
	}

	// Ceph destructive action refused with 400; scrub without pool refused with 400; RBD POST validates/fails closed
	for _, body := range []string{`{"action":"export-keyring"}`, `{"action":"scrub-pool"}`} {
		req = httptest.NewRequest(http.MethodPost, "/api/ceph/actions", bytes.NewBufferString(body))
		req.Header.Set("Authorization", "Bearer "+adminToken)
		rec = httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 for ceph action %s, got %d: %s", body, rec.Code, rec.Body.String())
		}
	}
	req = httptest.NewRequest(http.MethodPost, "/api/storages/sparkve-rbd/rbd-images", bytes.NewBufferString(`{"name":"vol-test","sizeGb":1}`))
	req.Header.Set("Authorization", "Bearer "+adminToken)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 CEPH_UNAVAILABLE for RBD create without ceph, got %d: %s", rec.Code, rec.Body.String())
	}

	// Short hostname and FQDN match consistently for maintenance state
	maintMap := map[string]bool{"node2": true}
	if !isNodeInMaintenance(maintMap, "node2.example.com", "node2.example.com") {
		t.Fatal("expected short hostname 'node2' to match FQDN 'node2.example.com'")
	}
	if isNodeInMaintenance(maintMap, "node3.example.com", "node3.example.com") {
		t.Fatal("did not expect 'node2' to match 'node3.example.com'")
	}
}

type fakeLiveDriver struct {
	hypervisor.UnavailableDriver
	vms []models.VMInstance
}

func (f *fakeLiveDriver) Capabilities(_ context.Context) (hypervisor.Capabilities, error) {
	return hypervisor.Capabilities{KVMAvailable: true, LibvirtConnected: true}, nil
}

func (f *fakeLiveDriver) ListDomains(_ context.Context) ([]models.VMInstance, error) {
	return f.vms, nil
}

func TestMutationsPreserveLiveInstancesAnd503Migrate(t *testing.T) {
	drv := &fakeLiveDriver{
		vms: []models.VMInstance{
			{ID: "vm-live-01", VMID: 1, Name: "vm-live-01", Status: models.VMRunning, VCPUs: 2, MemoryGB: 4},
		},
	}
	store := NewStore(drv)
	store.RegisterToken(adminToken, "admin@test.local", models.RoleSuperAdmin)
	router := NewRouter(store)

	// Creating a firewall rule must return live overview.instances instead of []
	req := httptest.NewRequest(http.MethodPost, "/api/firewall/rules", bytes.NewBufferString(`{"name":"allow-ssh","direction":"in","protocol":"tcp","port":"22","sourceCidr":"any","destCidr":"any","action":"accept","enabled":true,"comment":"ssh"}`))
	req.Header.Set("Authorization", "Bearer "+adminToken)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201 for firewall rule, got %d: %s", rec.Code, rec.Body.String())
	}
	if !bytes.Contains(rec.Body.Bytes(), []byte(`"vm-live-01"`)) {
		t.Fatalf("expected mutation overview to preserve live VM vm-live-01, got %s", rec.Body.String())
	}

	// Unwired migrate-rbd must return 503 (never 501)
	req = httptest.NewRequest(http.MethodPost, "/api/instances/vm-live-01/migrate-rbd", bytes.NewBufferString(`{"storagePool":"sparkve-rbd"}`))
	req.Header.Set("Authorization", "Bearer "+adminToken)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 for unwired migrate-rbd, got %d: %s", rec.Code, rec.Body.String())
	}

	// Backup run & restore must also return 503 (never 501) even with live libvirt driver
	for _, path := range []string{"/api/backups/bkp-1/run", "/api/backups/archives/arc-1/restore"} {
		req = httptest.NewRequest(http.MethodPost, path, bytes.NewBufferString(`{}`))
		req.Header.Set("Authorization", "Bearer "+adminToken)
		rec = httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusServiceUnavailable {
			t.Fatalf("expected 503 for %s, got %d: %s", path, rec.Code, rec.Body.String())
		}
	}
}

func TestFullPutEditContractsFirewallIPPoolAndSnapshots(t *testing.T) {
	store := NewStore(&hypervisor.UnavailableDriver{Reason: "no kvm"})
	store.RegisterToken(adminToken, "admin@test.local", models.RoleSuperAdmin)
	router := NewRouter(store)

	// 1. Create + full PUT toggle firewall rule
	req := httptest.NewRequest(http.MethodPost, "/api/firewall/rules", bytes.NewBufferString(`{"name":"allow-https","direction":"in","protocol":"tcp","port":"443","sourceCidr":"any","destCidr":"any","action":"accept","enabled":true,"comment":"web"}`))
	req.Header.Set("Authorization", "Bearer "+adminToken)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("firewall create failed: %d %s", rec.Code, rec.Body.String())
	}
	var fwResp struct {
		Rule models.FirewallRule `json:"rule"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &fwResp); err != nil {
		t.Fatalf("decode firewall response: %v", err)
	}
	req = httptest.NewRequest(http.MethodPut, "/api/firewall/rules/"+fwResp.Rule.ID, bytes.NewBufferString(`{"name":"allow-https","direction":"in","protocol":"tcp","port":"443,8443","sourceCidr":"any","destCidr":"any","action":"accept","enabled":false,"comment":"updated"}`))
	req.Header.Set("Authorization", "Bearer "+adminToken)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte(`"enabled":false`)) || !bytes.Contains(rec.Body.Bytes(), []byte(`"443,8443"`)) {
		t.Fatalf("firewall PUT edit failed: %d %s", rec.Code, rec.Body.String())
	}

	// 2. Create + PUT edit IP pool
	req = httptest.NewRequest(http.MethodPost, "/api/ip-pools", bytes.NewBufferString(`{"name":"pool-edit-test","interfaceName":"vmbr0","network":"10.90.0.0/24","gateway":"10.90.0.1","dns1":"1.1.1.1","dns2":"9.9.9.9","startIp":"10.90.0.10","endIp":"10.90.0.50","totalIps":41,"enabled":true}`))
	req.Header.Set("Authorization", "Bearer "+adminToken)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("ip pool create failed: %d %s", rec.Code, rec.Body.String())
	}
	var poolResp struct {
		Pool models.IPPool `json:"pool"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &poolResp); err != nil {
		t.Fatalf("decode pool response: %v", err)
	}
	req = httptest.NewRequest(http.MethodPut, "/api/ip-pools/"+poolResp.Pool.ID, bytes.NewBufferString(`{"name":"pool-edit-test","interfaceName":"vmbr0","network":"10.90.0.0/24","gateway":"10.90.0.1","dns1":"1.1.1.1","dns2":"9.9.9.9","startIp":"10.90.0.10","endIp":"10.90.0.60","totalIps":51,"enabled":true}`))
	req.Header.Set("Authorization", "Bearer "+adminToken)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte(`"totalIps":51`)) {
		t.Fatalf("ip pool PUT edit failed: %d %s", rec.Code, rec.Body.String())
	}

	// 3. Create + PUT toggle snapshot policy
	req = httptest.NewRequest(http.MethodPost, "/api/snapshots/policies", bytes.NewBufferString(`{"name":"snap-toggle","targetScope":"all-running-vms","schedule":"0 */6 * * *","retentionCount":7,"includeRam":false,"enabled":true}`))
	req.Header.Set("Authorization", "Bearer "+adminToken)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("snapshot create failed: %d %s", rec.Code, rec.Body.String())
	}
	var snapResp struct {
		Policy models.SnapshotPolicy `json:"policy"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &snapResp); err != nil {
		t.Fatalf("decode snapshot response: %v", err)
	}
	req = httptest.NewRequest(http.MethodPut, "/api/snapshots/policies/"+snapResp.Policy.ID, bytes.NewBufferString(`{"name":"snap-toggle","targetScope":"all-running-vms","schedule":"0 */4 * * *","retentionCount":14,"includeRam":true,"enabled":false}`))
	req.Header.Set("Authorization", "Bearer "+adminToken)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte(`"enabled":false`)) || !bytes.Contains(rec.Body.Bytes(), []byte(`"retentionCount":14`)) {
		t.Fatalf("snapshot PUT edit failed: %d %s", rec.Code, rec.Body.String())
	}
}

func TestObservabilityDRSAndHAAdmissionRoutes(t *testing.T) {
	store := NewStore(&hypervisor.UnavailableDriver{Reason: "no kvm"})
	store.RegisterToken(adminToken, "admin@test.local", models.RoleSuperAdmin)
	router := NewRouter(store)

	// /api/metrics requires Bearer token (prevents CWE-200 unauthenticated leak)
	req := httptest.NewRequest(http.MethodGet, "/api/metrics", nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 on unauth /api/metrics, got %d", rec.Code)
	}

	for _, path := range []string{"/api/metrics", "/api/host/hardware", "/api/cluster/drs/recommendations", "/api/cluster/ha/admission"} {
		req = httptest.NewRequest(http.MethodGet, path, nil)
		req.Header.Set("Authorization", "Bearer "+adminToken)
		rec = httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200 for %s, got %d: %s", path, rec.Code, rec.Body.String())
		}
		if path == "/api/metrics" && !bytes.Contains(rec.Body.Bytes(), []byte("sparkve_build_info{version=\"0.15.0\"")) {
			t.Fatalf("expected Prometheus build info metric, got %s", rec.Body.String())
		}
		if path == "/api/cluster/drs/recommendations" && !bytes.Contains(rec.Body.Bytes(), []byte(`"mode":"advisory"`)) {
			t.Fatalf("expected advisory DRS mode, got %s", rec.Body.String())
		}
	}

	// TSDB history window & invalid window rejection + VirtIO-Win 9-family catalog
	req = httptest.NewRequest(http.MethodGet, "/api/telemetry/history?window=24h", nil)
	req.Header.Set("Authorization", "Bearer "+adminToken)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte(`"window":"24h"`)) {
		t.Fatalf("expected 200 for telemetry history 24h, got %d: %s", rec.Code, rec.Body.String())
	}

	req = httptest.NewRequest(http.MethodGet, "/api/telemetry/history?window=99y", nil)
	req.Header.Set("Authorization", "Bearer "+adminToken)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid telemetry window, got %d", rec.Code)
	}

	req = httptest.NewRequest(http.MethodGet, "/api/catalog/virtio-win", nil)
	req.Header.Set("Authorization", "Bearer "+adminToken)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte(`"qxldod"`)) {
		t.Fatalf("expected 200 VirtIO-Win catalog with qxldod, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestV040EnterpriseEndpoints(t *testing.T) {
	store := NewStore(&hypervisor.UnavailableDriver{Reason: "no kvm"})
	store.RegisterToken(adminToken, "admin@test.local", models.RoleSuperAdmin)
	router := NewRouter(store)

	post := func(path string, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, path, bytes.NewBufferString(body))
		req.Header.Set("Authorization", "Bearer "+adminToken)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		return rec
	}

	if rec := post("/api/instances/vm-1/console-ticket", `{"kind":"vnc"}`); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 console ticket without kvm, got %d", rec.Code)
	}
	if rec := post("/api/instances/vm-1/qga", `{"operation":"guest-exec"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 forbidden guest-exec, got %d", rec.Code)
	}
	if rec := post("/api/instances/vm-1/qga", `{"operation":"guest-ping"}`); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 qga unavailable, got %d", rec.Code)
	}
	if rec := post("/api/cluster/migrate/preflight", `{"sourceNode":"node1","destNode":"node2","vcpus":2,"memoryGb":4,"destFreeMemoryGb":16,"destCpuCores":8,"sharedStorage":false}`); rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte("qemu+tls://node2:16514/system")) {
		t.Fatalf("unexpected migrate preflight: %d %s", rec.Code, rec.Body.String())
	}
	if rec := post("/api/cluster/upgrade/plan", `{"nodes":[{"id":"node1","isLeader":true,"quorate":true},{"id":"node2","quorate":true},{"id":"node3","quorate":true}]}`); rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte(`"allowed":true`)) {
		t.Fatalf("unexpected upgrade plan: %d %s", rec.Code, rec.Body.String())
	}
	if rec := post("/api/cloudinit/preview", `{"instanceId":"vm-1","hostname":"app-01","username":"debian","installQga":true}`); rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte("qemu-guest-agent")) {
		t.Fatalf("unexpected cloudinit preview: %d %s", rec.Code, rec.Body.String())
	}
	if rec := post("/api/network/sdn/preview", `{"kind":"vxlan","vxlan":{"bridgeName":"br0","vxlanDev":"vx100","vni":100,"localIp":"192.0.2.1","remoteIp":"192.0.2.2"}}`); rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte("ovs-vsctl")) {
		t.Fatalf("unexpected sdn preview: %d %s", rec.Code, rec.Body.String())
	}
	if rec := post("/api/storage/san/validate", `{"protocol":"nfs","endpoint":"192.0.2.5:/exports/vms"}`); rec.Code != http.StatusOK {
		t.Fatalf("unexpected san validate: %d %s", rec.Code, rec.Body.String())
	}
	if rec := post("/api/auth/oidc/pkce", `{"issuerUrl":"https://idp.example.com/realm"}`); rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte(`"method":"S256"`)) {
		t.Fatalf("unexpected oidc pkce: %d %s", rec.Code, rec.Body.String())
	}
	if rec := post("/api/auth/mfa/totp/setup", `{}`); rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte("otpauth://totp/")) {
		t.Fatalf("unexpected totp setup: %d %s", rec.Code, rec.Body.String())
	}
	if rec := post("/api/orchestrators/docker/inspect-command", `{"name":"portainer-1"}`); rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte(`"binary":"docker"`)) {
		t.Fatalf("unexpected orch inspect: %d %s", rec.Code, rec.Body.String())
	}
	req := httptest.NewRequest(http.MethodGet, "/api/host/iommu-check?bdf=bad", nil)
	req.Header.Set("Authorization", "Bearer "+adminToken)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 invalid bdf, got %d", rec.Code)
	}
}

func TestSeedDevDefaultAdminGuards(t *testing.T) {
	t.Setenv("SPARKVE_ADMIN_PASSWORD", "")
	t.Setenv("SPARKVE_ENV", "production")

	t.Setenv("SPARKVE_DEV_DEFAULT_LOGIN", "0")
	disabledStore := NewStore(&hypervisor.UnavailableDriver{Reason: "no kvm"})
	if disabledStore.SeedDevDefaultAdmin() {
		t.Fatal("default admin must not seed when SPARKVE_DEV_DEFAULT_LOGIN=0")
	}

	t.Setenv("SPARKVE_DEV_DEFAULT_LOGIN", "")
	t.Setenv("SPARKVE_ADMIN_PASSWORD", "custom-override-pw-123")
	envStore := NewStore(&hypervisor.UnavailableDriver{Reason: "no kvm"})
	if envStore.SeedDevDefaultAdmin() {
		t.Fatal("default admin must not seed when SPARKVE_ADMIN_PASSWORD is set")
	}

	t.Setenv("SPARKVE_ADMIN_PASSWORD", "")
	freshStore := NewStore(&hypervisor.UnavailableDriver{Reason: "no kvm"})
	if !freshStore.SeedDevDefaultAdmin() {
		t.Fatal("expected default admin seed on fresh install (including production/ISO)")
	}
	if freshStore.SeedDevDefaultAdmin() {
		t.Fatal("expected second seed call to be a no-op when users exist")
	}
	if !VerifyPasswordPBKDF2("sparkve-admin", freshStore.users[0].PasswordSaltHex, freshStore.users[0].PasswordHashHex, freshStore.users[0].PasswordIter) {
		t.Fatal("seeded default admin password did not verify")
	}
}

func TestV060EnterpriseEndpoints(t *testing.T) {
	store := NewStore(&hypervisor.UnavailableDriver{Reason: "no kvm"})
	store.RegisterToken(adminToken, "admin@test.local", models.RoleSuperAdmin)
	router := NewRouter(store)

	post := func(path string, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, path, bytes.NewBufferString(body))
		req.Header.Set("Authorization", "Bearer "+adminToken)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		return rec
	}

	if rec := post("/api/windows/profiles/validate", `{"osId":"win11-26h2","uefi":true,"secureBoot":false,"vtpm2":false}`); rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte(`"allowed":false`)) {
		t.Fatalf("expected windows downgrade blocked: %d %s", rec.Code, rec.Body.String())
	}
	if rec := post("/api/instances/hotplug/validate", `{"currentVcpus":4,"maxVcpus":8,"targetVcpus":2,"currentMemGb":8,"maxMemGb":16,"targetMemGb":8}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("expected hotplug shrink 400, got %d", rec.Code)
	}
	if rec := post("/api/instances/snapshots/validate-chain", `{"nodes":[{"id":"s1"},{"id":"s2","parentId":"s1"}],"deleteTarget":"s1","mergeChildren":false}`); rec.Code != http.StatusConflict {
		t.Fatalf("expected snapshot delete conflict 409, got %d", rec.Code)
	}
	if rec := post("/api/lxc/command-preview", `{"op":"clone","name":"base-01","destName":"app-01","linked":true}`); rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte("lxc-copy")) {
		t.Fatalf("unexpected lxc preview: %d %s", rec.Code, rec.Body.String())
	}
	if rec := post("/api/cluster/enroll", `{}`); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected enroll fail-closed 503, got %d", rec.Code)
	}
	req := httptest.NewRequest(http.MethodGet, "/api/audit/siem-export", nil)
	req.Header.Set("Authorization", "Bearer "+adminToken)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected siem export 200, got %d", rec.Code)
	}
}

func TestV070RuntimeEndpoints(t *testing.T) {
	store := NewStore(&hypervisor.UnavailableDriver{Reason: "no kvm"})
	store.RegisterToken(adminToken, "admin@test.local", models.RoleSuperAdmin)
	router := NewRouter(store)

	doReq := func(method, path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, bytes.NewBufferString(body))
		req.Header.Set("Authorization", "Bearer "+adminToken)
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		return rec
	}

	if rec := doReq(http.MethodGet, "/api/cluster/reconcile", ""); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected reconcile 503 without driver, got %d", rec.Code)
	}
	if rec := doReq(http.MethodGet, "/api/system/outbox", ""); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected outbox 503 without pg, got %d", rec.Code)
	}
	if rec := doReq(http.MethodPost, "/api/system/outbox/dispatch", ""); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected outbox dispatch 503 without pg, got %d", rec.Code)
	}
	if rec := doReq(http.MethodPost, "/api/cluster/ca/revoke", `{"serial":"0x1a2b","reason":"decommissioned"}`); rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte(`"revoked":true`)) {
		t.Fatalf("unexpected revoke response: %d %s", rec.Code, rec.Body.String())
	}
	if rec := doReq(http.MethodPost, "/api/cluster/ca/revoke", `{"serial":"not-hex"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 invalid serial, got %d", rec.Code)
	}
	if rec := doReq(http.MethodGet, "/api/audit?limit=1", ""); rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte(`"total":`)) {
		t.Fatalf("expected paginated audit response, got %d %s", rec.Code, rec.Body.String())
	}
	if rec := doReq(http.MethodGet, "/api/host/smart", ""); rec.Code != http.StatusOK && rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("unexpected smart status: %d", rec.Code)
	}
}

func TestV080RuntimeEndpoints(t *testing.T) {
	store := NewStore(&hypervisor.UnavailableDriver{Reason: "no kvm"})
	store.RegisterToken(adminToken, "admin@test.local", models.RoleSuperAdmin)
	router := NewRouter(store)

	doReq := func(method, path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, bytes.NewBufferString(body))
		req.Header.Set("Authorization", "Bearer "+adminToken)
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		return rec
	}

	if rec := doReq(http.MethodGet, "/api/system/db-entities", ""); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected db-entities 503 without pg, got %d", rec.Code)
	}
	if rec := doReq(http.MethodPost, "/api/auth/mfa/totp/enroll", ""); rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte("otpauth://totp/")) {
		t.Fatalf("unexpected mfa enroll: %d %s", rec.Code, rec.Body.String())
	}
	if rec := doReq(http.MethodGet, "/api/auth/mfa/status", ""); rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte(`"pending":true`)) {
		t.Fatalf("unexpected mfa status: %d %s", rec.Code, rec.Body.String())
	}
	if rec := doReq(http.MethodPost, "/api/cluster/migrate/command-preview", `{"kind":"rbd-move","srcPool":"p1","srcImage":"vm1","dstPool":"p2","dstImage":"vm1c"}`); rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte(`"binary":"rbd"`)) {
		t.Fatalf("unexpected migrate preview: %d %s", rec.Code, rec.Body.String())
	}
	if rec := doReq(http.MethodPost, "/api/cluster/migrate/command-preview", `{"kind":"virt-v2v","sourceUri":"qemu+tcp://evil/system","vmName":"vm1","outStorage":"zfs"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 plaintext tcp rejection, got %d", rec.Code)
	}
	if rec := doReq(http.MethodGet, "/api/system/updates/pending", ""); rec.Code != http.StatusOK && rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("unexpected pending updates status: %d", rec.Code)
	}
}

func TestV090RuntimeEndpoints(t *testing.T) {
	store := NewStore(&hypervisor.UnavailableDriver{Reason: "no kvm"})
	store.RegisterToken(adminToken, "admin@test.local", models.RoleSuperAdmin)
	router := NewRouter(store)

	doReq := func(method, path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, bytes.NewBufferString(body))
		if path != "/api/instances/vm-1/console/ws" {
			req.Header.Set("Authorization", "Bearer "+adminToken)
		}
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		return rec
	}

	if rec := doReq(http.MethodGet, "/api/instances/vm-1/console/ws", ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 missing ws ticket, got %d", rec.Code)
	}
	if rec := doReq(http.MethodPost, "/api/host/vfio-xml", `{"bdf":"0000:04:00.0","hideRom":true}`); rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte("hostdev")) {
		t.Fatalf("unexpected vfio xml: %d %s", rec.Code, rec.Body.String())
	}
	if rec := doReq(http.MethodPost, "/api/tenants/quota/check", `{"quota":{"tenantId":"t1","maxVcpus":4,"maxMemoryGb":8,"maxStorageGb":100,"maxVms":2},"current":{"vcpus":2,"memoryGb":4,"storageGb":20,"vms":1},"request":{"vcpus":4,"memoryGb":2,"storageGb":10,"vms":1}}`); rec.Code != http.StatusConflict {
		t.Fatalf("expected 409 quota exceeded, got %d %s", rec.Code, rec.Body.String())
	}
	if rec := doReq(http.MethodPost, "/api/tenants/quota/check", `{"quota":{"tenantId":"t1","maxVcpus":8,"maxMemoryGb":16,"maxStorageGb":100,"maxVms":4},"current":{"vcpus":2,"memoryGb":4,"storageGb":20,"vms":1},"request":{"vcpus":2,"memoryGb":4,"storageGb":10,"vms":1},"rates":{"perVcpuHour":0.02,"perGbRamHour":0.01,"perGbStorageMonth":0.1}}`); rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte(`"allowed":true`)) {
		t.Fatalf("unexpected quota allow: %d %s", rec.Code, rec.Body.String())
	}
	if rec := doReq(http.MethodPost, "/api/network/dry-run", `{"current":"auto lo\n","proposed":"auto lo\nauto vmbr0\n"}`); rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte(`"changed":true`)) {
		t.Fatalf("unexpected network dry-run: %d %s", rec.Code, rec.Body.String())
	}
}

func TestV100EnterpriseEngines(t *testing.T) {
	store := NewStore(&hypervisor.UnavailableDriver{Reason: "no kvm"})
	store.RegisterToken(adminToken, "admin@test.local", models.RoleSuperAdmin)
	router := NewRouter(store)

	doReq := func(method, path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, bytes.NewBufferString(body))
		req.Header.Set("Authorization", "Bearer "+adminToken)
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		return rec
	}

	if rec := doReq(http.MethodPost, "/api/windows/domain-xml", `{"name":"win11-01","osId":"win11-26h2","vcpus":4,"memoryMb":8192,"diskPath":"/var/lib/libvirt/images/w11.qcow2","networkBridge":"vmbr0","secureBoot":true,"vtpm2":true}`); rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte("tpm-crb")) {
		t.Fatalf("unexpected windows domain xml: %d %s", rec.Code, rec.Body.String())
	}
	if rec := doReq(http.MethodPost, "/api/cluster/fence/plan", `{"bmcHost":"192.0.2.9","username":"admin","op":"reset","members":[{"vmId":"db","order":1,"priority":100}]}`); rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte("ipmitool")) {
		t.Fatalf("unexpected fence plan: %d %s", rec.Code, rec.Body.String())
	}
	if rec := doReq(http.MethodGet, "/api/storage/discovery", ""); rec.Code != http.StatusOK {
		t.Fatalf("expected storage discovery 200, got %d", rec.Code)
	}
	if rec := doReq(http.MethodGet, "/api/network/runtime", ""); rec.Code != http.StatusOK {
		t.Fatalf("expected network runtime 200, got %d", rec.Code)
	}
	if rec := doReq(http.MethodGet, "/api/orchestrators/docker/runtime", ""); rec.Code != http.StatusOK {
		t.Fatalf("expected orch runtime 200, got %d", rec.Code)
	}
	if rec := doReq(http.MethodPost, "/api/cluster/slo/calculate", `{"scenario":"power-loss","faultStart":"2027-01-01T00:00:00Z","detectedAt":"2027-01-01T00:00:05Z","fencedAt":"2027-01-01T00:00:15Z","recoveredAt":"2027-01-01T00:01:00Z","lastBackupAt":"2026-12-31T23:55:00Z","integrityOk":true,"maxRtoSeconds":90,"maxRpoSeconds":600}`); rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte(`"passed":true`)) {
		t.Fatalf("unexpected slo report: %d %s", rec.Code, rec.Body.String())
	}
	if rec := doReq(http.MethodGet, "/api/lxc/containers", ""); rec.Code != http.StatusOK && rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("unexpected lxc status: %d", rec.Code)
	}
}

func TestV110RoutesAndSecurity(t *testing.T) {
	drv := &fakeLiveDriver{
		vms: []models.VMInstance{
			{ID: "vm-live-01", VMID: 1, Name: "vm-live-01", Status: models.VMRunning, VCPUs: 2, MemoryGB: 4},
		},
	}
	store := NewStore(drv)
	store.RegisterToken(adminToken, "admin@test.local", models.RoleSuperAdmin)
	store.RegisterToken(auditorToken, "audit@test.local", models.RoleAuditor)
	router := NewRouter(store)

	doAuth := func(method, path, body, tok string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, bytes.NewBufferString(body))
		if tok != "" {
			req.Header.Set("Authorization", "Bearer "+tok)
		}
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		return rec
	}

	// 1. Desired-state RBAC, validation, drift detection & deletion
	if rec := doAuth(http.MethodPut, "/api/cluster/desired-state/vm-live-01", `{"powerState":"stopped"}`, ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 unauth desired-state, got %d", rec.Code)
	}
	if rec := doAuth(http.MethodPut, "/api/cluster/desired-state/vm-live-01", `{"powerState":"stopped"}`, auditorToken); rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 auditor desired-state, got %d", rec.Code)
	}
	if rec := doAuth(http.MethodPut, "/api/cluster/desired-state/vm-live-01", `{"powerState":"reboot"}`, adminToken); rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 invalid powerState, got %d", rec.Code)
	}
	if rec := doAuth(http.MethodPut, "/api/cluster/desired-state/vm-live-01", `{"powerState":"stopped","vcpus":4,"memoryMb":8192}`, adminToken); rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte(`"memoryGb":8`)) {
		t.Fatalf("expected 200 desired-state set, got %d: %s", rec.Code, rec.Body.String())
	}
	if rec := doAuth(http.MethodGet, "/api/cluster/reconcile", "", adminToken); rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte(`"stop"`)) || !bytes.Contains(rec.Body.Bytes(), []byte(`"resize"`)) {
		t.Fatalf("expected reconcile drift with stop & resize, got %d: %s", rec.Code, rec.Body.String())
	}
	if rec := doAuth(http.MethodDelete, "/api/cluster/desired-state/vm-live-01", "", adminToken); rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte(`"desiredCount":0`)) {
		t.Fatalf("expected 200 desired-state delete, got %d: %s", rec.Code, rec.Body.String())
	}

	// 2. Storage path absolute & control-char enforcement
	for _, body := range []string{
		`{"name":"relpool","type":"Local","content":"ISOs","path":"relative/pool","shared":false,"totalGb":500}`,
		`{"name":"crlfpool","type":"Local","content":"ISOs","path":"/var/lib/vz\n","shared":false,"totalGb":500}`,
		`{"name":"nulpool","type":"Local","content":"ISOs","path":"/var/lib/vz\u0000","shared":false,"totalGb":500}`,
	} {
		if rec := doAuth(http.MethodPost, "/api/storages", body, adminToken); rec.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 for invalid storage path %s, got %d", body, rec.Code)
		}
	}
	createdRec := doAuth(http.MethodPost, "/api/storages", `{"name":"abspool","type":"Local","content":"ISOs","path":"/var/lib/vz","shared":false,"totalGb":500}`, adminToken)
	if createdRec.Code != http.StatusCreated {
		t.Fatalf("expected 201 for valid abs storage path, got %d: %s", createdRec.Code, createdRec.Body.String())
	}
	var poolOut struct {
		Pool models.StoragePool `json:"pool"`
	}
	if err := json.Unmarshal(createdRec.Body.Bytes(), &poolOut); err != nil {
		t.Fatalf("decode storage pool: %v", err)
	}
	if rec := doAuth(http.MethodPut, "/api/storages/"+poolOut.Pool.ID, `{"path":"relative/update"}`, adminToken); rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for relative storage path PUT, got %d", rec.Code)
	}

	// 3. Migration plan bounds aligned with PostgreSQL CHECK constraints
	if rec := doAuth(http.MethodPost, "/api/migrations", `{"sourceType":"kvm-live","vmName":"big-vm","sourceRef":"qemu+tls://src/system","targetNode":"node2","targetStorage":"local","mode":"offline","vcpus":129,"memoryMb":1024}`, adminToken); rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for vcpus>128 migration plan, got %d", rec.Code)
	}
	if rec := doAuth(http.MethodPost, "/api/migrations", `{"sourceType":"kvm-live","vmName":"big-ram","sourceRef":"qemu+tls://src/system","targetNode":"node2","targetStorage":"local","mode":"offline","vcpus":4,"memoryMb":1048577}`, adminToken); rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for memoryMb>1048576 migration plan, got %d", rec.Code)
	}

	// 4. WebSocket Origin mismatch returns 403; matching host / CORS passes Origin check to 401
	wsReq := httptest.NewRequest(http.MethodGet, "/api/instances/vm-live-01/console/ws", nil)
	wsReq.Host = "sparkve.local:8080"
	wsReq.Header.Set("Origin", "https://evil.example")
	wsRec := httptest.NewRecorder()
	router.ServeHTTP(wsRec, wsReq)
	if wsRec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for mismatched WS Origin, got %d", wsRec.Code)
	}
	wsReq = httptest.NewRequest(http.MethodGet, "/api/instances/vm-live-01/console/ws", nil)
	wsReq.Host = "sparkve.local:8080"
	wsReq.Header.Set("Origin", "https://sparkve.local:8080")
	wsRec = httptest.NewRecorder()
	router.ServeHTTP(wsRec, wsReq)
	if wsRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for same-host WS Origin without ticket, got %d", wsRec.Code)
	}
	t.Setenv("SPARKVE_CORS_ORIGIN", "https://console.example.com")
	wsReq = httptest.NewRequest(http.MethodGet, "/api/instances/vm-live-01/console/ws", nil)
	wsReq.Host = "127.0.0.1:8080"
	wsReq.Header.Set("Origin", "https://console.example.com")
	wsRec = httptest.NewRecorder()
	router.ServeHTTP(wsRec, wsReq)
	if wsRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for exact CORS WS Origin without ticket, got %d", wsRec.Code)
	}

	// 5. TOTP rate limiting across verify & enroll
	for i := 0; i < 12; i++ {
		if rec := doAuth(http.MethodPost, "/api/auth/mfa/totp/verify", `{"secret":"JBSWY3DPEHPK3PXP","code":"000000"}`, adminToken); rec.Code != http.StatusOK {
			t.Fatalf("expected 200 on attempt %d, got %d", i+1, rec.Code)
		}
	}
	if rec := doAuth(http.MethodPost, "/api/auth/mfa/totp/verify", `{"secret":"JBSWY3DPEHPK3PXP","code":"000000"}`, adminToken); rec.Code != http.StatusTooManyRequests {
		t.Fatalf("expected 429 on 13th TOTP verify attempt, got %d", rec.Code)
	}
	if rec := doAuth(http.MethodPost, "/api/auth/mfa/totp/enroll", `{}`, adminToken); rec.Code != http.StatusTooManyRequests {
		t.Fatalf("expected 429 on TOTP enroll while rate-limited, got %d", rec.Code)
	}
}

func TestV120EnterprisePackages(t *testing.T) {
	store := NewStore(&fakeLiveDriver{})
	store.RegisterToken(adminToken, "admin@test.local", models.RoleSuperAdmin)
	router := NewRouter(store)
	doAuth := func(method, target, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, target, bytes.NewBufferString(body))
		req.Header.Set("Authorization", "Bearer "+adminToken)
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		return rec
	}

	// ABAC deny-overrides-allow
	abacRec := doAuth(http.MethodPost, "/api/auth/abac/check", `{"bindings":[{"effect":"allow","actions":["vm:*"],"scope":"dc1/prod/**"},{"effect":"deny","actions":["vm:delete"],"scope":"dc1/prod/node1/vm-1"}],"action":"vm:delete","scope":"dc1/prod/node1/vm-1"}`)
	if abacRec.Code != http.StatusOK || !bytes.Contains(abacRec.Body.Bytes(), []byte(`"allowed":false`)) {
		t.Fatalf("expected ABAC deny override, got %d: %s", abacRec.Code, abacRec.Body.String())
	}

	// Backup RPO + GFS
	rpoRec := doAuth(http.MethodPost, "/api/backups/rpo/check", `{"lastVerifiedAt":"2027-01-01T10:00:00Z","targetRpoSeconds":3600,"policy":{"keepDaily":1,"keepWeekly":1,"keepMonthly":1},"archives":[{"id":"a1","createdAt":"2027-01-01T09:00:00Z"},{"id":"a2","createdAt":"2027-01-01T08:00:00Z"}]}`)
	if rpoRec.Code != http.StatusOK || !bytes.Contains(rpoRec.Body.Bytes(), []byte(`"keepIds":["a1"]`)) {
		t.Fatalf("expected GFS retention keep a1, got %d: %s", rpoRec.Code, rpoRec.Body.String())
	}

	// Quorum & drain evaluation
	qRec := doAuth(http.MethodPost, "/api/cluster/quorum/evaluate", `{"totalNodes":3,"healthyNodes":3}`)
	if qRec.Code != http.StatusOK || !bytes.Contains(qRec.Body.Bytes(), []byte(`"quorumRequired":2`)) || !bytes.Contains(qRec.Body.Bytes(), []byte(`"drainAllowed":true`)) {
		t.Fatalf("expected quorum=2 drainAllowed=true, got %d: %s", qRec.Code, qRec.Body.String())
	}

	// QEMU argv builder with DisableVhostNet mitigation
	qemuRec := doAuth(http.MethodPost, "/api/instances/qemu-args", `{"vm":{"id":"vm-101","vmid":101,"name":"win-db","macAddress":"52:54:00:12:34:56","vcpus":4,"memoryGb":8,"diskGb":64,"diskFormat":"qcow2","storagePool":"local-lvm","networkBridge":"vmbr0"},"options":{"disableVhostNet":true,"disableBalloon":true}}`)
	if qemuRec.Code != http.StatusOK || bytes.Contains(qemuRec.Body.Bytes(), []byte("vhost=on")) {
		t.Fatalf("expected valid QEMU args without vhost=on, got %d: %s", qemuRec.Code, qemuRec.Body.String())
	}

	// LDAP rejects plaintext ldap:// & escapes RFC 4515 filter
	if bad := doAuth(http.MethodPost, "/api/auth/ldap/validate", `{"config":{"url":"ldap://ad.example.com","baseDn":"dc=example,dc=com","bindSecretRef":"env:SPARKVE_LDAP_PASS"}}`); bad.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for ldap://, got %d", bad.Code)
	}
	if ok := doAuth(http.MethodPost, "/api/auth/ldap/validate", `{"config":{"url":"ldaps://ad.example.com","baseDn":"dc=example,dc=com","bindSecretRef":"env:SPARKVE_LDAP_PASS"},"username":"alice*(admin)"}`); ok.Code != http.StatusOK || !bytes.Contains(ok.Body.Bytes(), []byte(`\2a`)) {
		t.Fatalf("expected escaped RFC 4515 filter, got %d: %s", ok.Code, ok.Body.String())
	}

	// SAML rejects XXE DOCTYPE/ENTITY & builds AuthnRequest
	if xxe := doAuth(http.MethodPost, "/api/auth/saml/validate", `{"rawXml":"<!DOCTYPE foo [<!ENTITY xxe SYSTEM \"file:///etc/passwd\">]><Response/>"}`); xxe.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for SAML XXE, got %d", xxe.Code)
	}
	if reqXML := doAuth(http.MethodPost, "/api/auth/saml/validate", `{"issuer":"https://sparkve.example.com","acsUrl":"https://sparkve.example.com/acs","destination":"https://idp.example.com/sso"}`); reqXML.Code != http.StatusOK || !bytes.Contains(reqXML.Body.Bytes(), []byte("AuthnRequest")) {
		t.Fatalf("expected AuthnRequest XML, got %d: %s", reqXML.Code, reqXML.Body.String())
	}
}

func TestV130Features(t *testing.T) {
	const clusterAdminToken = "test-cluster-admin-token-0123456789"
	t.Setenv("SPARKVE_CAPTCHA_REQUIRED", "1")
	dir := t.TempDir()
	store := NewStore(&fakeLiveDriver{})
	if err := store.EnablePersistence(dir, "test-v130-hmac-key"); err != nil {
		t.Fatalf("enable persistence: %v", err)
	}
	store.RegisterToken(adminToken, "admin@test.local", models.RoleSuperAdmin)
	store.RegisterToken(clusterAdminToken, "cluster@test.local", models.RoleClusterAdmin)
	store.RegisterToken(auditorToken, "audit@test.local", models.RoleAuditor)
	router := NewRouter(store)

	// Setup local account for CAPTCHA login test
	setupReq := httptest.NewRequest(http.MethodPost, "/api/auth/setup", bytes.NewBufferString(`{"name":"V130 Admin","email":"v130@sparkve.test","password":"StrongV130Password!"}`))
	setupRec := httptest.NewRecorder()
	router.ServeHTTP(setupRec, setupReq)
	if setupRec.Code != http.StatusCreated {
		t.Fatalf("expected 201 setup, got %d: %s", setupRec.Code, setupRec.Body.String())
	}

	// 1. CAPTCHA generation returns 6-char unambiguous mixed-case Go Mono Bold 2x Retina PNG
	capReq := httptest.NewRequest(http.MethodGet, "/api/auth/captcha", nil)
	capRec := httptest.NewRecorder()
	router.ServeHTTP(capRec, capReq)
	if capRec.Code != http.StatusOK {
		t.Fatalf("expected 200 captcha, got %d: %s", capRec.Code, capRec.Body.String())
	}
	var capResp struct {
		CaptchaID string `json:"captchaId"`
		Image     string `json:"image"`
		MimeType  string `json:"mimeType"`
		Length    int    `json:"length"`
		ExpiresAt string `json:"expiresAt"`
	}
	if err := json.Unmarshal(capRec.Body.Bytes(), &capResp); err != nil {
		t.Fatalf("decode captcha response: %v", err)
	}
	if capResp.CaptchaID == "" || capResp.Length != 6 || capResp.MimeType != "image/png" || !strings.HasPrefix(capResp.Image, "data:image/png;base64,") || capResp.ExpiresAt == "" {
		t.Fatalf("unexpected captcha payload: %+v", capResp)
	}

	// Missing CAPTCHA rejected with 400 RFC 9457 problem+json
	loginNoCap := httptest.NewRequest(http.MethodPost, "/api/auth/login", bytes.NewBufferString(`{"email":"v130@sparkve.test","password":"StrongV130Password!"}`))
	recNoCap := httptest.NewRecorder()
	router.ServeHTTP(recNoCap, loginNoCap)
	if recNoCap.Code != http.StatusBadRequest || !strings.Contains(recNoCap.Header().Get("Content-Type"), "application/problem+json") {
		t.Fatalf("expected 400 problem+json for missing captcha, got %d CT=%q body=%s", recNoCap.Code, recNoCap.Header().Get("Content-Type"), recNoCap.Body.String())
	}

	// Wrong CAPTCHA rejected with 400
	badCapBody := `{"email":"v130@sparkve.test","password":"StrongV130Password!","captchaId":"` + capResp.CaptchaID + `","captchaAnswer":"ZZZZZZ"}`
	loginBadCap := httptest.NewRequest(http.MethodPost, "/api/auth/login", bytes.NewBufferString(badCapBody))
	recBadCap := httptest.NewRecorder()
	router.ServeHTTP(recBadCap, loginBadCap)
	if recBadCap.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for wrong captcha, got %d: %s", recBadCap.Code, recBadCap.Body.String())
	}

	// Hardened PNG CAPTCHA emits a raster PNG data URI (zero XML/text nodes).
	t.Run("captcha-raster-png-and-auth-gate", func(t *testing.T) {
		freshReq := httptest.NewRequest(http.MethodGet, "/api/auth/captcha", nil)
		freshRec := httptest.NewRecorder()
		router.ServeHTTP(freshRec, freshReq)
		if freshRec.Code != http.StatusOK {
			t.Fatalf("expected 200 fresh captcha, got %d", freshRec.Code)
		}
		var fresh struct {
			CaptchaID string `json:"captchaId"`
			Image     string `json:"image"`
			SVG       string `json:"svg"`
		}
		if err := json.Unmarshal(freshRec.Body.Bytes(), &fresh); err != nil {
			t.Fatalf("decode fresh captcha: %v", err)
		}
		if !strings.HasPrefix(fresh.Image, "data:image/png;base64,") || fresh.SVG != "" {
			t.Fatalf("expected raster PNG without SVG/text node, got mime prefix=%q svg=%q", fresh.Image[:min(len(fresh.Image), 32)], fresh.SVG)
		}
		badBody := `{"email":"v130@sparkve.test","password":"StrongV130Password!","captchaId":"` + fresh.CaptchaID + `","captchaAnswer":"WRONG1"}`
		badRec := httptest.NewRecorder()
		router.ServeHTTP(badRec, httptest.NewRequest(http.MethodPost, "/api/auth/login", bytes.NewBufferString(badBody)))
		if badRec.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 wrong captcha, got %d: %s", badRec.Code, badRec.Body.String())
		}
		// Ensure non-interactive mode (explicit SPARKVE_CAPTCHA_REQUIRED=0) still authenticates cleanly.
		t.Setenv("SPARKVE_CAPTCHA_REQUIRED", "0")
		okBody := `{"email":"v130@sparkve.test","password":"StrongV130Password!"}`
		okRec := httptest.NewRecorder()
		router.ServeHTTP(okRec, httptest.NewRequest(http.MethodPost, "/api/auth/login", bytes.NewBufferString(okBody)))
		if okRec.Code != http.StatusOK {
			t.Fatalf("expected 200 login when CAPTCHA disabled, got %d: %s", okRec.Code, okRec.Body.String())
		}
		// Restore CAPTCHA requirement check for remaining subtests.
		t.Setenv("SPARKVE_CAPTCHA_REQUIRED", "1")
	})

	doAuth := func(method, target, body, tok string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, target, bytes.NewBufferString(body))
		if tok != "" {
			req.Header.Set("Authorization", "Bearer "+tok)
		}
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		return rec
	}

	// 2. Deep telemetry & boot logo
	if rec := doAuth(http.MethodGet, "/api/telemetry/deep", "", adminToken); rec.Code != http.StatusOK {
		t.Fatalf("expected 200 deep telemetry, got %d: %s", rec.Code, rec.Body.String())
	}
	if rec := doAuth(http.MethodGet, "/api/meta/boot-logo", "", adminToken); rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte(`"banner"`)) {
		t.Fatalf("expected 200 boot-logo with banner, got %d: %s", rec.Code, rec.Body.String())
	}

	// 3. SLA summary endpoint math verification
	slaPayload, err := json.Marshal(observability.SLARequest{
		TargetSLOPct:     99.9,
		ProbeDowntimeMin: 10.8,
		ErrorRate1hPct:   0.5,
		LatencySamplesMs: []float64{10, 20, 30, 40, 100},
	})
	if err != nil {
		t.Fatalf("marshal SLARequest: %v", err)
	}
	slaRec := doAuth(http.MethodPost, "/api/observability/sla/summary", string(slaPayload), adminToken)
	if slaRec.Code != http.StatusOK {
		t.Fatalf("expected 200 SLA summary, got %d: %s", slaRec.Code, slaRec.Body.String())
	}
	var slaOut observability.SLAResummary
	if err := json.Unmarshal(slaRec.Body.Bytes(), &slaOut); err != nil {
		t.Fatalf("decode SLA summary: %v", err)
	}
	if slaOut.ErrorBudgetMin != 43.2 || slaOut.ConsumedMin != 10.8 || slaOut.RemainingPct != 75 || slaOut.BurnRate1h != 5 || slaOut.AlertSeverity != "ok" {
		t.Fatalf("unexpected SLA summary math: %+v", slaOut)
	}

	// 4. VMDK/OVA/CT traversal rejection returns 400 problem+json
	for _, tc := range []struct{ path, body string }{
		{"/api/images/inspect-vmdk", `{"filename":"../secret.vmdk"}`},
		{"/api/images/inspect-ova", `{"filename":"sub/evil.ova"}`},
		{"/api/images/inspect-ct", `{"filename":"..\\evil.tar.gz"}`},
	} {
		rec := doAuth(http.MethodPost, tc.path, tc.body, adminToken)
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Header().Get("Content-Type"), "application/problem+json") {
			t.Fatalf("expected 400 problem+json for %s traversal, got %d CT=%q body=%s", tc.path, rec.Code, rec.Header().Get("Content-Type"), rec.Body.String())
		}
	}

	// 5. Interactive PTY ticket RBAC (strictly SuperAdmin only) & WS Origin / ticket checks
	if rec := doAuth(http.MethodPost, "/api/terminal/ticket", `{}`, auditorToken); rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for Auditor terminal/ticket, got %d", rec.Code)
	}
	if rec := doAuth(http.MethodPost, "/api/terminal/ticket", `{}`, clusterAdminToken); rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for ClusterAdmin terminal/ticket, got %d", rec.Code)
	}
	saTicketRec := doAuth(http.MethodPost, "/api/terminal/ticket", `{}`, adminToken)
	if saTicketRec.Code != http.StatusCreated && saTicketRec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 201 or 503 for SuperAdmin terminal/ticket, got %d: %s", saTicketRec.Code, saTicketRec.Body.String())
	}

	wsBadOrigin := httptest.NewRequest(http.MethodGet, "/api/terminal/ws?ticket=fake", nil)
	wsBadOrigin.Host = "sparkve.local:8080"
	wsBadOrigin.Header.Set("Origin", "https://evil.example")
	wsBadOriginRec := httptest.NewRecorder()
	router.ServeHTTP(wsBadOriginRec, wsBadOrigin)
	if wsBadOriginRec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for bad terminal WS Origin, got %d", wsBadOriginRec.Code)
	}

	wsNoTicket := httptest.NewRequest(http.MethodGet, "/api/terminal/ws", nil)
	wsNoTicket.Host = "sparkve.local:8080"
	wsNoTicket.Header.Set("Origin", "https://sparkve.local:8080")
	wsNoTicketRec := httptest.NewRecorder()
	router.ServeHTTP(wsNoTicketRec, wsNoTicket)
	if wsNoTicketRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for missing terminal WS ticket, got %d", wsNoTicketRec.Code)
	}

	// 6. RFC 6585 Retry-After header on 429
	rateLimitStore := NewStore(&fakeLiveDriver{})
	rateLimitRouter := NewRouter(rateLimitStore)
	for i := 0; i < 12; i++ {
		rateLimitStore.limiter.RecordFailure("login:192.0.2.1", time.Now().UTC())
	}
	rlReq := httptest.NewRequest(http.MethodPost, "/api/auth/login", bytes.NewBufferString(`{"email":"a@b.test","password":"x"}`))
	rlReq.RemoteAddr = "192.0.2.1:12345"
	rlRec := httptest.NewRecorder()
	rateLimitRouter.ServeHTTP(rlRec, rlReq)
	if rlRec.Code != http.StatusTooManyRequests || rlRec.Header().Get("Retry-After") == "" {
		t.Fatalf("expected 429 with Retry-After header, got %d Retry-After=%q", rlRec.Code, rlRec.Header().Get("Retry-After"))
	}
}

func TestTelemetryMergesPeersAndRespectsLocalFlag(t *testing.T) {
	var sawLocalQuery bool
	peerSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/telemetry" {
			http.NotFound(w, r)
			return
		}
		if r.Header.Get("Authorization") != "Bearer peer-test-secret-012345" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if r.URL.Query().Get("local") == "1" {
			sawLocalQuery = true
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"nodes":[{"id":"node2.test.local","hostname":"node2.test.local","status":"online","haState":"standalone","os":"Debian 13","kernel":"7.3","cpuModel":"x86","cpuCores":8,"memoryTotalGb":32,"memoryUsedGb":2,"storageTotalTb":0.5,"storageUsedTb":0.01,"uptimeSeconds":100,"quorumVotes":1,"fenceAgent":"unavailable","loadAverage":[0.1,0.1,0.1]}]}`))
	}))
	defer peerSrv.Close()

	t.Setenv("SPARKVE_CLUSTER_PEERS", peerSrv.URL)
	t.Setenv("SPARKVE_CLUSTER_TOKEN", "peer-test-secret-012345")

	store := NewStore(&fakeLiveDriver{})
	store.RegisterToken(adminToken, "admin@test.local", models.RoleSuperAdmin)
	router := NewRouter(store)

	// Full /api/telemetry must include local + peer nodes so 5s GUI polling never drops cluster peers.
	req := httptest.NewRequest(http.MethodGet, "/api/telemetry", nil)
	req.Header.Set("Authorization", "Bearer "+adminToken)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 /api/telemetry, got %d: %s", rec.Code, rec.Body.String())
	}
	var fullResp struct {
		Nodes []struct {
			Hostname string `json:"hostname"`
		} `json:"nodes"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &fullResp); err != nil {
		t.Fatalf("unmarshal telemetry: %v", err)
	}
	if len(fullResp.Nodes) != 2 {
		t.Fatalf("expected 2 merged nodes in /api/telemetry, got %d (%+v)", len(fullResp.Nodes), fullResp.Nodes)
	}
	if !sawLocalQuery {
		t.Fatal("expected peer poll to request /api/telemetry?local=1 to avoid recursion")
	}

	// ?local=1 must return only the single local node.
	localReq := httptest.NewRequest(http.MethodGet, "/api/telemetry?local=1", nil)
	localReq.Header.Set("Authorization", "Bearer "+adminToken)
	localRec := httptest.NewRecorder()
	router.ServeHTTP(localRec, localReq)
	if localRec.Code != http.StatusOK {
		t.Fatalf("expected 200 /api/telemetry?local=1, got %d", localRec.Code)
	}
	var localResp struct {
		Nodes []struct {
			Hostname string `json:"hostname"`
		} `json:"nodes"`
	}
	if err := json.Unmarshal(localRec.Body.Bytes(), &localResp); err != nil {
		t.Fatalf("unmarshal local telemetry: %v", err)
	}
	if len(localResp.Nodes) != 1 {
		t.Fatalf("expected 1 node in /api/telemetry?local=1, got %d", len(localResp.Nodes))
	}
}

func TestV141HardeningAndFixes(t *testing.T) {
	store := NewStore(&fakeLiveDriver{})
	store.RegisterToken(adminToken, "admin@test.local", models.RoleSuperAdmin)
	router := NewRouter(store)

	doAuth := func(method, target, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, target, bytes.NewBufferString(body))
		req.Header.Set("Authorization", "Bearer "+adminToken)
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		return rec
	}

	// 1. Dual-table nftables config emits bridge table, conntrack baseline, and PMTUD rules.
	fwRec := doAuth(http.MethodGet, "/api/firewall/nftables-config", "")
	if fwRec.Code != http.StatusOK {
		t.Fatalf("expected 200 nftables-config, got %d: %s", fwRec.Code, fwRec.Body.String())
	}
	for _, want := range []string{
		"table bridge sparkve_firewall_guests",
		"ct state invalid counter drop",
		"frag-needed",
		"packet-too-big",
	} {
		if !bytes.Contains(fwRec.Body.Bytes(), []byte(want)) {
			t.Fatalf("expected %q in nftables-config output: %s", want, fwRec.Body.String())
		}
	}

	// 2. SAML response validation explicitly reports signatureVerified: false.
	now := time.Now().UTC()
	nb := now.Add(-5 * time.Minute).Format(time.RFC3339)
	noa := now.Add(5 * time.Minute).Format(time.RFC3339)
	samlXML := fmt.Sprintf(`<Response InResponseTo="req-1"><Assertion><Issuer>https://idp.example.com</Issuer><Subject><NameID>alice@example.com</NameID></Subject><Conditions NotBefore="%s" NotOnOrAfter="%s"><AudienceRestriction><Audience>https://sparkve.example.com</Audience></AudienceRestriction></Conditions></Assertion></Response>`, nb, noa)
	samlBody, err := json.Marshal(map[string]string{
		"rawXml":            samlXML,
		"expectedIssuer":    "https://idp.example.com",
		"expectedAudience":  "https://sparkve.example.com",
		"expectedRequestId": "req-1",
	})
	if err != nil {
		t.Fatalf("marshal saml body: %v", err)
	}
	samlRec := doAuth(http.MethodPost, "/api/auth/saml/validate", string(samlBody))
	if samlRec.Code != http.StatusOK || !bytes.Contains(samlRec.Body.Bytes(), []byte(`"signatureVerified":false`)) {
		t.Fatalf("expected 200 with signatureVerified:false, got %d: %s", samlRec.Code, samlRec.Body.String())
	}

	// 3. inspect-ct rejects magic-byte compression mismatch with HTTP 400.
	isoDir := t.TempDir()
	t.Setenv("SPARKVE_ISO_DIR", isoDir)
	badCT := "vzdump-lxc-100-2027_01_01-00_00_00.tar.gz"
	if err := os.WriteFile(isoDir+"/"+badCT, []byte("not-a-gzip-archive"), 0o600); err != nil {
		t.Fatalf("write bad ct file: %v", err)
	}
	ctRec := doAuth(http.MethodPost, "/api/images/inspect-ct", `{"filename":"`+badCT+`"}`)
	if ctRec.Code != http.StatusBadRequest || !bytes.Contains(ctRec.Body.Bytes(), []byte(`CT_COMPRESSION_MISMATCH`)) {
		t.Fatalf("expected 400 CT_COMPRESSION_MISMATCH, got %d: %s", ctRec.Code, ctRec.Body.String())
	}

	// 4. LoginRateLimiter.pruneLocked evicts oldest entry rather than random map entry.
	lim := NewLoginRateLimiter(5, 5*time.Minute, 2)
	lim.RecordFailure("oldest", now.Add(-2*time.Minute))
	lim.RecordFailure("middle", now.Add(-1*time.Minute))
	lim.RecordFailure("newest", now)
	lim.mu.Lock()
	lim.pruneLocked(now)
	_, hasOldest := lim.attempts["oldest"]
	_, hasMiddle := lim.attempts["middle"]
	_, hasNewest := lim.attempts["newest"]
	lim.mu.Unlock()
	if hasOldest || !hasMiddle || !hasNewest {
		t.Fatalf("expected oldest evicted and middle/newest retained, got oldest=%t middle=%t newest=%t", hasOldest, hasMiddle, hasNewest)
	}

	// 5. appendSessionLocked enforces maxSessions cap even without JSON persistence.
	expFuture := now.Add(time.Hour).Format(time.RFC3339Nano)
	store.mu.Lock()
	seed := make([]models.StoredSession, maxSessions)
	for i := range maxSessions {
		seed[i] = models.StoredSession{
			ID:        fmt.Sprintf("ses-%d", i),
			TokenHash: fmt.Sprintf("hash-%d", i),
			UserID:    "usr-1",
			CreatedAt: now.Format(time.RFC3339Nano),
			ExpiresAt: expFuture,
		}
	}
	store.sessions = seed
	for i := range 5 {
		store.appendSessionLocked(models.StoredSession{
			ID:        fmt.Sprintf("ses-%d", maxSessions+i),
			TokenHash: fmt.Sprintf("hash-%d", maxSessions+i),
			UserID:    "usr-1",
			CreatedAt: now.Format(time.RFC3339Nano),
			ExpiresAt: expFuture,
		})
	}
	gotSessCount := len(store.sessions)
	lastSessID := store.sessions[len(store.sessions)-1].ID
	store.mu.Unlock()
	if gotSessCount != maxSessions || lastSessID != fmt.Sprintf("ses-%d", maxSessions+4) {
		t.Fatalf("expected %d sessions ending with newest, got count=%d last=%s", maxSessions, gotSessCount, lastSessID)
	}

	// 6. Control-plane SLA metrics omitted when empty and populated with BurnRate3d from real counters.
	emptyTracker := NewHTTPLatencyTracker(0, 0)
	store.SetHTTPLatencyTracker(emptyTracker)
	emptyMetrics := doAuth(http.MethodGet, "/api/metrics", "")
	if emptyMetrics.Code != http.StatusOK || bytes.Contains(emptyMetrics.Body.Bytes(), []byte("sparkve_sla_error_budget_remaining_ratio")) {
		t.Fatalf("expected SLA metrics omitted when no samples exist, got %d", emptyMetrics.Code)
	}
	for range 999 {
		emptyTracker.RecordAt("GET /api/health", http.StatusOK, time.Millisecond, now)
	}
	emptyTracker.RecordAt("GET /api/health", http.StatusInternalServerError, 5*time.Millisecond, now)
	slaSnap := emptyTracker.ControlPlaneSLASnapshot(now)
	if slaSnap == nil || slaSnap.BurnRate3d == nil || math.Abs(*slaSnap.BurnRate3d-1.0) > 0.01 {
		t.Fatalf("unexpected control-plane SLA snapshot: %+v", slaSnap)
	}
	liveMetrics := doAuth(http.MethodGet, "/api/metrics", "")
	if liveMetrics.Code != http.StatusOK || !bytes.Contains(liveMetrics.Body.Bytes(), []byte(`sparkve_sla_burn_rate_3d{plane="control"} 1.000`)) {
		t.Fatalf("expected live sparkve_sla_burn_rate_3d metric, got %d: %s", liveMetrics.Code, liveMetrics.Body.String())
	}

	// 7. keyringTOTPEnvelope seals/opens cleanly with AAD binding.
	key := bytes.Repeat([]byte{0x42}, 32)
	kr, err := secrets.NewKeyring("k1", key, "")
	if err != nil {
		t.Fatalf("NewKeyring: %v", err)
	}
	env := &keyringTOTPEnvelope{kr: kr}
	sealed, err := env.Seal("JBSWY3DPEHPK3PXP")
	if err != nil || !strings.HasPrefix(sealed, totpKeyringPrefix) {
		t.Fatalf("Seal failed: %q %v", sealed, err)
	}
	rawJSON, err := stripKeyringPrefix(sealed)
	if err != nil || extractEnvelopeKeyID(rawJSON) != "k1" {
		t.Fatalf("expected envelope key_id k1, got err=%v keyId=%q", err, extractEnvelopeKeyID(rawJSON))
	}
	opened, err := env.Open(sealed)
	if err != nil || opened != "JBSWY3DPEHPK3PXP" {
		t.Fatalf("Open failed: %q %v", opened, err)
	}
}

func TestV150CaptchaLockoutAndConsoleEndpoints(t *testing.T) {
	t.Setenv("SPARKVE_CAPTCHA_REQUIRED", "1")
	drv := &fakeLiveDriver{
		vms: []models.VMInstance{
			{ID: "vm-101", VMID: 101, Name: "vm-101", Status: models.VMRunning, VCPUs: 2, MemoryGB: 4},
		},
	}
	store := NewStore(drv)
	store.RegisterToken(adminToken, "admin@test.local", models.RoleSuperAdmin)
	store.RegisterToken(auditorToken, "audit@test.local", models.RoleAuditor)
	router := NewRouter(store)

	// 1. 9 invalid CAPTCHAs return 400 INVALID_CAPTCHA with attemptsRemaining 9..1;
	// 10th locks client IP for 15 minutes (429 CAPTCHA_LOCKED + Retry-After ~900s);
	// 11th stays locked.
	for attempt := 1; attempt <= 9; attempt++ {
		req := httptest.NewRequest(http.MethodPost, "/api/auth/login", bytes.NewBufferString(`{"email":"admin@example.com","password":"dummy-password-123","captchaId":"missing","captchaAnswer":"wrong1"}`))
		req.RemoteAddr = "198.51.100.10:40000"
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("attempt %d: expected 400, got %d: %s", attempt, rec.Code, rec.Body.String())
		}
		var resp struct {
			Code              string `json:"code"`
			AttemptsRemaining int    `json:"attemptsRemaining"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatalf("attempt %d decode: %v", attempt, err)
		}
		wantRem := 10 - attempt
		if resp.Code != "INVALID_CAPTCHA" || resp.AttemptsRemaining != wantRem {
			t.Fatalf("attempt %d: got code=%q rem=%d, want INVALID_CAPTCHA/%d", attempt, resp.Code, resp.AttemptsRemaining, wantRem)
		}
	}

	for _, attempt := range []int{10, 11} {
		req := httptest.NewRequest(http.MethodPost, "/api/auth/login", bytes.NewBufferString(`{"email":"admin@example.com","password":"dummy-password-123","captchaId":"missing","captchaAnswer":"wrong1"}`))
		req.RemoteAddr = "198.51.100.10:40000"
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusTooManyRequests {
			t.Fatalf("attempt %d: expected 429 CAPTCHA_LOCKED, got %d: %s", attempt, rec.Code, rec.Body.String())
		}
		retryHdr := rec.Header().Get("Retry-After")
		retrySec, err := strconv.Atoi(retryHdr)
		if err != nil || retrySec < 890 || retrySec > 905 {
			t.Fatalf("attempt %d: expected Retry-After ~900s, got %q", attempt, retryHdr)
		}
		var resp struct {
			Code              string `json:"code"`
			RetryAfterSeconds int    `json:"retryAfterSeconds"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatalf("attempt %d decode: %v", attempt, err)
		}
		if resp.Code != "CAPTCHA_LOCKED" || resp.RetryAfterSeconds < 890 {
			t.Fatalf("attempt %d: unexpected locked payload: %+v", attempt, resp)
		}
	}

	// 2. console-ticket lowercases/trims kind and supports spice.
	tktReq := httptest.NewRequest(http.MethodPost, "/api/instances/vm-101/console-ticket", bytes.NewBufferString(`{"kind":" SPICE "}`))
	tktReq.Header.Set("Authorization", "Bearer "+adminToken)
	tktRec := httptest.NewRecorder()
	router.ServeHTTP(tktRec, tktReq)
	if tktRec.Code != http.StatusOK {
		t.Fatalf("expected 200 spice console-ticket, got %d: %s", tktRec.Code, tktRec.Body.String())
	}
	var tkt console.Ticket
	if err := json.Unmarshal(tktRec.Body.Bytes(), &tkt); err != nil || tkt.Kind != console.KindSPICE || tkt.Token == "" {
		t.Fatalf("unexpected ticket response: %+v err=%v", tkt, err)
	}

	// Per-kind console WS env resolution returns 503 naming the specific missing env var.
	t.Setenv("SPARKVE_SPICE_TARGET", "")
	t.Setenv("SPARKVE_CONSOLE_TARGET", "")
	wsReq := httptest.NewRequest(http.MethodGet, "/api/instances/vm-101/console/ws?ticket="+tkt.Token, nil)
	wsRec := httptest.NewRecorder()
	router.ServeHTTP(wsRec, wsReq)
	if wsRec.Code != http.StatusServiceUnavailable || !strings.Contains(wsRec.Body.String(), "SPARKVE_SPICE_TARGET") {
		t.Fatalf("expected 503 referencing SPARKVE_SPICE_TARGET, got %d: %s", wsRec.Code, wsRec.Body.String())
	}
	t.Setenv("SPARKVE_SERIAL_TARGET", "127.0.0.1:5999")
	t.Setenv("SPARKVE_VNC_TARGET", "127.0.0.1:5901")
	t.Setenv("SPARKVE_SPICE_TARGET", "127.0.0.1:5931")
	if got, name := resolveConsoleTarget(console.KindSerial); got != "127.0.0.1:5999" || name != "SPARKVE_SERIAL_TARGET" {
		t.Fatalf("serial target mismatch: got=%q name=%q", got, name)
	}
	if got, name := resolveConsoleTarget(console.KindVNC); got != "127.0.0.1:5901" || name != "SPARKVE_VNC_TARGET" {
		t.Fatalf("vnc target mismatch: got=%q name=%q", got, name)
	}
	if got, name := resolveConsoleTarget(console.KindSPICE); got != "127.0.0.1:5931" || name != "SPARKVE_SPICE_TARGET" {
		t.Fatalf("spice target mismatch: got=%q name=%q", got, name)
	}

	// 3. virt-viewer (.vv) descriptor: RBAC, 503 when unset, 200 attachment when set, CRLF/bad-port rejection.
	vvReq := httptest.NewRequest(http.MethodGet, "/api/instances/vm-101/console/virt-viewer", nil)
	vvRec := httptest.NewRecorder()
	router.ServeHTTP(vvRec, vvReq)
	if vvRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 unauth virt-viewer, got %d", vvRec.Code)
	}
	vvReq = httptest.NewRequest(http.MethodGet, "/api/instances/vm-101/console/virt-viewer", nil)
	vvReq.Header.Set("Authorization", "Bearer "+auditorToken)
	vvRec = httptest.NewRecorder()
	router.ServeHTTP(vvRec, vvReq)
	if vvRec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 auditor virt-viewer, got %d", vvRec.Code)
	}

	t.Setenv("SPARKVE_SPICE_HOST", "")
	t.Setenv("SPARKVE_SPICE_PORT", "")
	vvReq = httptest.NewRequest(http.MethodGet, "/api/instances/vm-101/console/virt-viewer", nil)
	vvReq.Header.Set("Authorization", "Bearer "+adminToken)
	vvRec = httptest.NewRecorder()
	router.ServeHTTP(vvRec, vvReq)
	if vvRec.Code != http.StatusServiceUnavailable || !strings.Contains(vvRec.Body.String(), "CONSOLE_UNAVAILABLE") {
		t.Fatalf("expected 503 CONSOLE_UNAVAILABLE when spice host/port unset, got %d: %s", vvRec.Code, vvRec.Body.String())
	}

	t.Setenv("SPARKVE_SPICE_HOST", "203.0.113.10")
	t.Setenv("SPARKVE_SPICE_PORT", "5900")
	t.Setenv("SPARKVE_SPICE_TLS_PORT", "5901")
	vvReq = httptest.NewRequest(http.MethodGet, "/api/instances/vm-101/console/virt-viewer?kind=spice", nil)
	vvReq.Header.Set("Authorization", "Bearer "+adminToken)
	vvRec = httptest.NewRecorder()
	router.ServeHTTP(vvRec, vvReq)
	if vvRec.Code != http.StatusOK {
		t.Fatalf("expected 200 virt-viewer spice, got %d: %s", vvRec.Code, vvRec.Body.String())
	}
	if ct := vvRec.Header().Get("Content-Type"); ct != "application/x-virt-viewer; charset=utf-8" {
		t.Fatalf("unexpected Content-Type: %q", ct)
	}
	if cd := vvRec.Header().Get("Content-Disposition"); cd != `attachment; filename="vm-101.vv"` {
		t.Fatalf("unexpected Content-Disposition: %q", cd)
	}
	if cc := vvRec.Header().Get("Cache-Control"); cc != "no-store" {
		t.Fatalf("unexpected Cache-Control: %q", cc)
	}
	bodyStr := vvRec.Body.String()
	if strings.Contains(bodyStr, "\r") {
		t.Fatalf("virt-viewer descriptor must not contain CR bytes: %q", bodyStr)
	}
	for _, line := range []string{"[virt-viewer]", "type=spice", "host=203.0.113.10", "port=5900", "tls-port=5901", "title=SparkVE vm-101"} {
		if !strings.Contains(bodyStr, line) {
			t.Fatalf("missing %q in virt-viewer descriptor:\n%s", line, bodyStr)
		}
	}

	// VNC kind support.
	t.Setenv("SPARKVE_VNC_HOST", "203.0.113.11")
	t.Setenv("SPARKVE_VNC_PORT", "5902")
	t.Setenv("SPARKVE_VNC_TLS_PORT", "")
	vvReq = httptest.NewRequest(http.MethodGet, "/api/instances/vm-101/console/virt-viewer?kind=vnc", nil)
	vvReq.Header.Set("Authorization", "Bearer "+adminToken)
	vvRec = httptest.NewRecorder()
	router.ServeHTTP(vvRec, vvReq)
	if vvRec.Code != http.StatusOK || !strings.Contains(vvRec.Body.String(), "type=vnc\nhost=203.0.113.11\nport=5902\n") {
		t.Fatalf("expected 200 vnc virt-viewer, got %d: %s", vvRec.Code, vvRec.Body.String())
	}

	// CRLF/whitespace host and invalid port must be rejected with 400.
	t.Setenv("SPARKVE_SPICE_HOST", "203.0.113.10\r\nevil=1")
	vvReq = httptest.NewRequest(http.MethodGet, "/api/instances/vm-101/console/virt-viewer?kind=spice", nil)
	vvReq.Header.Set("Authorization", "Bearer "+adminToken)
	vvRec = httptest.NewRecorder()
	router.ServeHTTP(vvRec, vvReq)
	if vvRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for CRLF spice host, got %d: %s", vvRec.Code, vvRec.Body.String())
	}

	t.Setenv("SPARKVE_SPICE_HOST", "203.0.113.10")
	t.Setenv("SPARKVE_SPICE_PORT", "70000")
	vvReq = httptest.NewRequest(http.MethodGet, "/api/instances/vm-101/console/virt-viewer?kind=spice", nil)
	vvReq.Header.Set("Authorization", "Bearer "+adminToken)
	vvRec = httptest.NewRecorder()
	router.ServeHTTP(vvRec, vvReq)
	if vvRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for out-of-range spice port, got %d: %s", vvRec.Code, vvRec.Body.String())
	}

	vvReq = httptest.NewRequest(http.MethodGet, "/api/instances/vm-101/console/virt-viewer?kind=rdp", nil)
	vvReq.Header.Set("Authorization", "Bearer "+adminToken)
	vvRec = httptest.NewRecorder()
	router.ServeHTTP(vvRec, vvReq)
	if vvRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid virt-viewer kind, got %d", vvRec.Code)
	}

	vvReq = httptest.NewRequest(http.MethodGet, "/api/instances/vm..1/console/virt-viewer?kind=spice", nil)
	vvReq.Header.Set("Authorization", "Bearer "+adminToken)
	vvRec = httptest.NewRecorder()
	router.ServeHTTP(vvRec, vvReq)
	if vvRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for traversal VM ID, got %d", vvRec.Code)
	}
}
