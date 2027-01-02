package api

import (
	"bytes"
	// #nosec G501 -- Format-mandated Proxmox VMA header checksum test fixture.
	"crypto/md5"
	"encoding/binary"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sparkve/sparkved/internal/backup"
	"github.com/sparkve/sparkved/internal/hypervisor"
	"github.com/sparkve/sparkved/internal/models"
	"github.com/sparkve/sparkved/internal/secrets"
)

func buildAPISyntheticVMA(t *testing.T, cfgName, cfgText, devName string, devSize uint64) []byte {
	t.Helper()
	const (
		headerSize        = 12800
		blobOff           = 12288
		blobSize          = 512
		md5Off            = 32
		md5End            = 48
		blobOffField      = 48
		blobSizeField     = 52
		headerSizeField   = 56
		configNamesOffset = 2044
		configDataOffset  = 3068
		devInfoOffset     = 4096
	)
	buf := make([]byte, headerSize)
	copy(buf[0:4], "VMA\x00")
	binary.BigEndian.PutUint32(buf[4:8], 1)
	copy(buf[8:24], []byte{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16})
	binary.BigEndian.PutUint64(buf[24:32], 1798780000)
	binary.BigEndian.PutUint32(buf[blobOffField:blobOffField+4], blobOff)
	binary.BigEndian.PutUint32(buf[blobSizeField:blobSizeField+4], blobSize)
	binary.BigEndian.PutUint32(buf[headerSizeField:headerSizeField+4], headerSize)

	blob := buf[blobOff : blobOff+blobSize]
	cursor := uint32(1)
	writeBlob := func(payload string) uint32 {
		off := cursor
		b := append([]byte(payload), 0)
		binary.LittleEndian.PutUint16(blob[off:off+2], uint16(len(b)))
		copy(blob[off+2:], b)
		cursor += uint32(2 + len(b))
		return off
	}
	binary.BigEndian.PutUint32(buf[configNamesOffset:configNamesOffset+4], writeBlob(cfgName))
	binary.BigEndian.PutUint32(buf[configDataOffset:configDataOffset+4], writeBlob(cfgText))
	binary.BigEndian.PutUint32(buf[devInfoOffset:devInfoOffset+4], writeBlob(devName))
	binary.BigEndian.PutUint64(buf[devInfoOffset+8:devInfoOffset+16], devSize)

	// #nosec G401 -- Format-mandated Proxmox VMA header checksum test fixture.
	sum := md5.Sum(buf)
	copy(buf[md5Off:md5End], sum[:])
	return buf
}

func TestSWTPMPackageRouteDryRunAndEncryptedArchive(t *testing.T) {
	swtpmDir := t.TempDir()
	backupDir := t.TempDir()
	t.Setenv("SPARKVE_SWTPM_DIR", swtpmDir)
	t.Setenv("SPARKVE_BACKUP_DIR", "")

	vmStateDir := filepath.Join(swtpmDir, "vm-win11", "tpm2")
	if err := os.MkdirAll(vmStateDir, 0o700); err != nil {
		t.Fatalf("mkdir swtpm state: %v", err)
	}
	if err := os.WriteFile(filepath.Join(vmStateDir, "tpm2-00.permall"), []byte("synthetic-nvram-state-bytes"), 0o600); err != nil {
		t.Fatalf("write permall: %v", err)
	}

	store := NewStore(&hypervisor.UnavailableDriver{})
	store.RegisterToken(adminToken, "admin@test.local", models.RoleSuperAdmin)
	router := NewRouter(store)

	// Invalid VMID rejected.
	req := httptest.NewRequest(http.MethodPost, "/api/backups/swtpm/package", bytes.NewBufferString(`{"vmid":"../evil"}`))
	req.Header.Set("Authorization", "Bearer "+adminToken)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for traversal vmid, got %d", rec.Code)
	}

	// Default dryRun returns manifest without raw bytes.
	req = httptest.NewRequest(http.MethodPost, "/api/backups/swtpm/package", bytes.NewBufferString(`{"vmid":"vm-win11"}`))
	req.Header.Set("Authorization", "Bearer "+adminToken)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 dry-run, got %d: %s", rec.Code, rec.Body.String())
	}
	if bytes.Contains(rec.Body.Bytes(), []byte("synthetic-nvram-state-bytes")) {
		t.Fatalf("dry-run response leaked raw NVRAM bytes")
	}
	if !bytes.Contains(rec.Body.Bytes(), []byte(`"dryRun":true`)) || !bytes.Contains(rec.Body.Bytes(), []byte(`"archived":false`)) {
		t.Fatalf("unexpected dry-run body: %s", rec.Body.String())
	}

	// dryRun:false without keyring fails closed with 503 ENCRYPTION_KEY_MISSING.
	req = httptest.NewRequest(http.MethodPost, "/api/backups/swtpm/package", bytes.NewBufferString(`{"vmid":"vm-win11","dryRun":false}`))
	req.Header.Set("Authorization", "Bearer "+adminToken)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusServiceUnavailable || !bytes.Contains(rec.Body.Bytes(), []byte(`ENCRYPTION_KEY_MISSING`)) {
		t.Fatalf("expected 503 ENCRYPTION_KEY_MISSING, got %d: %s", rec.Code, rec.Body.String())
	}

	// Attach keyring; missing SPARKVE_BACKUP_DIR fails closed with 503 BACKUP_DIR_UNAVAILABLE.
	key := bytes.Repeat([]byte{0x42}, 32)
	kr, err := secrets.NewKeyring("k1", key, "")
	if err != nil {
		t.Fatalf("NewKeyring: %v", err)
	}
	store.SetKeyring(kr)
	req = httptest.NewRequest(http.MethodPost, "/api/backups/swtpm/package", bytes.NewBufferString(`{"vmid":"vm-win11","dryRun":false}`))
	req.Header.Set("Authorization", "Bearer "+adminToken)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusServiceUnavailable || !bytes.Contains(rec.Body.Bytes(), []byte(`BACKUP_DIR_UNAVAILABLE`)) {
		t.Fatalf("expected 503 BACKUP_DIR_UNAVAILABLE, got %d: %s", rec.Code, rec.Body.String())
	}

	// Configure SPARKVE_BACKUP_DIR and verify encrypted SPKVBKP2 archive written with 0600 mode.
	t.Setenv("SPARKVE_BACKUP_DIR", backupDir)
	req = httptest.NewRequest(http.MethodPost, "/api/backups/swtpm/package", bytes.NewBufferString(`{"vmid":"vm-win11","dryRun":false}`))
	req.Header.Set("Authorization", "Bearer "+adminToken)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201 archived swtpm package, got %d: %s", rec.Code, rec.Body.String())
	}
	var archived struct {
		Archived bool   `json:"archived"`
		FileName string `json:"fileName"`
		SHA256   string `json:"sha256"`
		KeyID    string `json:"keyId"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &archived); err != nil {
		t.Fatalf("decode archived resp: %v", err)
	}
	if !archived.Archived || archived.FileName == "" || len(archived.SHA256) != 64 || archived.KeyID != "k1" {
		t.Fatalf("unexpected archived resp: %+v", archived)
	}
	archPath := filepath.Join(backupDir, archived.FileName)
	archInfo, err := os.Stat(archPath)
	if err != nil {
		t.Fatalf("stat written archive: %v", err)
	}
	if archInfo.Mode().Perm() != 0o600 {
		t.Fatalf("expected archive mode 0600, got %o", archInfo.Mode().Perm())
	}
	encBytes, err := os.ReadFile(archPath)
	if err != nil {
		t.Fatalf("read written archive: %v", err)
	}
	subkey, _, err := kr.DeriveSubkey("swtpm-backup")
	if err != nil {
		t.Fatalf("DeriveSubkey: %v", err)
	}
	defer clear(subkey)
	plainTar, _, err := backup.DecryptEnvelopeV2(subkey, encBytes, []byte("sparkve:swtpm:vm-win11"), nil)
	if err != nil || !bytes.Contains(plainTar, []byte("synthetic-nvram-state-bytes")) {
		t.Fatalf("decrypt written archive failed: err=%v len=%d", err, len(plainTar))
	}
}

func TestForceUnlockGuardsAndVMAImportInspectAndPinnedClient(t *testing.T) {
	vmaDir := t.TempDir()
	t.Setenv("SPARKVE_VMA_BACKUP_DIR", vmaDir)
	if err := os.WriteFile(filepath.Join(vmaDir, "vm-105.vma"), buildAPISyntheticVMA(t, "qemu-server.conf", "cores: 2", "drive-virtio0", 1073741824), 0o600); err != nil {
		t.Fatalf("write vma fixture: %v", err)
	}

	clusterAdminToken := "test-clusteradmin-token-012345678"
	store := NewStore(&hypervisor.UnavailableDriver{Reason: "no kvm"})
	store.RegisterToken(adminToken, "admin@test.local", models.RoleSuperAdmin)
	store.RegisterToken(clusterAdminToken, "ca@test.local", models.RoleClusterAdmin)
	router := NewRouter(store)

	// Force-unlock denies non-SuperAdmin (even ClusterAdmin with ActionManageCluster) with 403.
	req := httptest.NewRequest(http.MethodPost, "/api/cluster/locks/force-unlock", bytes.NewBufferString(`{"vmid":"101","reason":"stale","confirm":true}`))
	req.Header.Set("Authorization", "Bearer "+clusterAdminToken)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for non-SuperAdmin force-unlock, got %d: %s", rec.Code, rec.Body.String())
	}

	// Validation errors for missing confirm and control chars in reason.
	for _, body := range []string{
		`{"vmid":"../bad","reason":"stale","confirm":true}`,
		`{"vmid":"101","reason":"bad\nline","confirm":true}`,
		`{"vmid":"101","reason":"stale","confirm":false}`,
	} {
		req = httptest.NewRequest(http.MethodPost, "/api/cluster/locks/force-unlock", bytes.NewBufferString(body))
		req.Header.Set("Authorization", "Bearer "+adminToken)
		rec = httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 for %s, got %d: %s", body, rec.Code, rec.Body.String())
		}
	}

	// Nil DB fails closed with 503 DB_UNAVAILABLE.
	req = httptest.NewRequest(http.MethodPost, "/api/cluster/locks/force-unlock", bytes.NewBufferString(`{"vmid":"101","reason":"holder fenced","confirm":true}`))
	req.Header.Set("Authorization", "Bearer "+adminToken)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusServiceUnavailable || !bytes.Contains(rec.Body.Bytes(), []byte(`DB_UNAVAILABLE`)) {
		t.Fatalf("expected 503 DB_UNAVAILABLE, got %d: %s", rec.Code, rec.Body.String())
	}

	// Pure-Go VMA import inspect attaches vmaInspected:true while still failing closed with 503.
	req = httptest.NewRequest(http.MethodPost, "/api/integrations/proxmox/vma/import", bytes.NewBufferString(`{"vmaPath":"vm-105.vma"}`))
	req.Header.Set("Authorization", "Bearer "+adminToken)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusServiceUnavailable || !bytes.Contains(rec.Body.Bytes(), []byte(`"vmaInspected":true`)) || !bytes.Contains(rec.Body.Bytes(), []byte(`drive-virtio0`)) {
		t.Fatalf("expected 503 with vmaInspected:true and device info, got %d: %s", rec.Code, rec.Body.String())
	}

	// NewPinnedProbeHTTPClient blocks loopback and refuses redirects.
	t.Setenv("SPARKVE_INTEGRATION_ALLOWED_HOSTS", "")
	client := NewPinnedProbeHTTPClient(0)
	if client.Timeout != 10*time.Second {
		t.Fatalf("expected default timeout 10s, got %v", client.Timeout)
	}
	if err := client.CheckRedirect(nil, nil); !errors.Is(err, http.ErrUseLastResponse) {
		t.Fatalf("expected ErrUseLastResponse redirect guard, got %v", err)
	}
	if _, err := client.Get("http://127.0.0.1:80/"); err == nil || !strings.Contains(err.Error(), "disallowed") {
		t.Fatalf("expected pinned probe client to block loopback, got %v", err)
	}
}
