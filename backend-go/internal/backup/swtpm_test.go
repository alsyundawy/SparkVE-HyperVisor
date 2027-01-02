package backup

import (
	"archive/tar"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func sha256HexForTest(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func TestSWTPMCollectPackageAndDeterminism(t *testing.T) {
	dir := t.TempDir()
	primary := []byte("nvram-primary-state-payload")
	extra := []byte("nvram-secondary-state")

	if err := os.WriteFile(filepath.Join(dir, "tpm2-00.permall"), primary, 0o600); err != nil {
		t.Fatalf("write primary permall: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "aux-01.permall"), extra, 0o600); err != nil {
		t.Fatalf("write aux permall: %v", err)
	}
	// Non-permall auxiliary files must be ignored.
	if err := os.WriteFile(filepath.Join(dir, "tpm2-00.lock"), []byte("lock"), 0o600); err != nil {
		t.Fatalf("write lock file: %v", err)
	}

	pkg1, m1, err := PackageSWTPMState(dir, "vm-101")
	if err != nil {
		t.Fatalf("PackageSWTPMState run 1 failed: %v", err)
	}
	pkg2, m2, err := PackageSWTPMState(dir, "vm-101")
	if err != nil {
		t.Fatalf("PackageSWTPMState run 2 failed: %v", err)
	}

	if !bytes.Equal(pkg1, pkg2) {
		t.Fatalf("expected deterministic tar archive bytes across identical runs")
	}
	if m1.ManifestHash != m2.ManifestHash {
		t.Fatalf("expected deterministic manifest hash: %s != %s", m1.ManifestHash, m2.ManifestHash)
	}
	if len(m1.Files) != 2 || m1.Files[0].Name != "aux-01.permall" || m1.Files[1].Name != "tpm2-00.permall" {
		t.Fatalf("expected sorted permall entries, got %+v", m1.Files)
	}
	if m1.Files[1].SHA256 != sha256HexForTest(primary) || m1.TotalBytes != int64(len(primary)+len(extra)) {
		t.Fatalf("unexpected manifest digest or size: %+v", m1)
	}
	if err := ValidateSWTPMManifest(m1); err != nil {
		t.Fatalf("ValidateSWTPMManifest rejected valid manifest: %v", err)
	}

	// Verify tar contents round-trip cleanly and embed matching manifest JSON.
	tr := tar.NewReader(bytes.NewReader(pkg1))
	entries := make(map[string][]byte)
	for {
		hdr, nextErr := tr.Next()
		if nextErr == io.EOF {
			break
		}
		if nextErr != nil {
			t.Fatalf("tar next: %v", nextErr)
		}
		body, readErr := io.ReadAll(tr)
		if readErr != nil {
			t.Fatalf("tar read %q: %v", hdr.Name, readErr)
		}
		entries[hdr.Name] = body
	}
	if !bytes.Equal(entries["tpm2-00.permall"], primary) || !bytes.Equal(entries["aux-01.permall"], extra) {
		t.Fatalf("archived permall payloads do not match originals")
	}
	if _, hasLock := entries["tpm2-00.lock"]; hasLock {
		t.Fatalf("unexpected non-permall file included in archive")
	}
	var embedded SWTPMManifest
	if err := json.Unmarshal(entries[SWTPMManifestFileName], &embedded); err != nil {
		t.Fatalf("decode embedded manifest: %v", err)
	}
	if embedded.ManifestHash != m1.ManifestHash {
		t.Fatalf("embedded manifest hash mismatch: %s != %s", embedded.ManifestHash, m1.ManifestHash)
	}
}

func TestSWTPMRejectsSymlinksTraversalOversizeAndInvalid(t *testing.T) {
	// 1. Symlinked permall file rejected.
	symDir := t.TempDir()
	outside := filepath.Join(t.TempDir(), "outside.permall")
	if err := os.WriteFile(outside, []byte("secret"), 0o600); err != nil {
		t.Fatalf("write outside file: %v", err)
	}
	if err := os.Symlink(outside, filepath.Join(symDir, "tpm2-00.permall")); err != nil {
		t.Fatalf("create permall symlink: %v", err)
	}
	if _, _, err := CollectSWTPMState(symDir, "vm-101"); !errors.Is(err, ErrSWTPMSymlink) {
		t.Fatalf("expected ErrSWTPMSymlink for symlinked permall, got %v", err)
	}

	// 2. Symlinked state directory rejected.
	realDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(realDir, "tpm2-00.permall"), []byte("ok"), 0o600); err != nil {
		t.Fatalf("write real permall: %v", err)
	}
	linkDir := filepath.Join(t.TempDir(), "state-link")
	if err := os.Symlink(realDir, linkDir); err != nil {
		t.Fatalf("create dir symlink: %v", err)
	}
	if _, _, err := CollectSWTPMState(linkDir, "vm-101"); !errors.Is(err, ErrSWTPMSymlink) {
		t.Fatalf("expected ErrSWTPMSymlink for symlinked stateDir, got %v", err)
	}

	// 3. Traversal paths and filenames rejected.
	if _, _, err := CollectSWTPMState(realDir+"/../"+filepath.Base(realDir), "vm-101"); !errors.Is(err, ErrSWTPMTraversal) {
		t.Fatalf("expected ErrSWTPMTraversal for traversal stateDir, got %v", err)
	}
	for _, bad := range []string{"", "../tpm2-00.permall", "sub/tpm2-00.permall", `sub\tpm2-00.permall`, "tpm2..permall"} {
		if err := ValidateSWTPMStateName(bad); !errors.Is(err, ErrSWTPMTraversal) {
			t.Errorf("ValidateSWTPMStateName(%q): expected ErrSWTPMTraversal, got %v", bad, err)
		}
	}
	if err := ValidateSWTPMStateName(".permall"); !errors.Is(err, ErrSWTPMInvalidManifest) {
		t.Errorf("ValidateSWTPMStateName(.permall): expected ErrSWTPMInvalidManifest, got %v", err)
	}

	// 4. Oversized (> 16 MiB) permall file rejected.
	bigDir := t.TempDir()
	bigPath := filepath.Join(bigDir, "tpm2-00.permall")
	bigFile, err := os.Create(bigPath)
	if err != nil {
		t.Fatalf("create oversized file: %v", err)
	}
	if truncErr := bigFile.Truncate(SWTPMMaxFileBytes + 1); truncErr != nil {
		_ = bigFile.Close()
		t.Fatalf("truncate oversized file: %v", truncErr)
	}
	if closeErr := bigFile.Close(); closeErr != nil {
		t.Fatalf("close oversized file: %v", closeErr)
	}
	if _, _, err := CollectSWTPMState(bigDir, "vm-101"); !errors.Is(err, ErrSWTPMFileTooLarge) {
		t.Fatalf("expected ErrSWTPMFileTooLarge, got %v", err)
	}

	// 5. Empty directory rejected.
	if _, _, err := CollectSWTPMState(t.TempDir(), "vm-101"); !errors.Is(err, ErrSWTPMNoStateFiles) {
		t.Fatalf("expected ErrSWTPMNoStateFiles, got %v", err)
	}

	// 6. Non-regular entry named *.permall rejected.
	subDir := t.TempDir()
	if err := os.Mkdir(filepath.Join(subDir, "fake.permall"), 0o700); err != nil {
		t.Fatalf("mkdir fake.permall: %v", err)
	}
	if _, _, err := CollectSWTPMState(subDir, "vm-101"); !errors.Is(err, ErrSWTPMNotRegular) {
		t.Fatalf("expected ErrSWTPMNotRegular, got %v", err)
	}

	// 7. Tampered manifest hash rejected.
	_, manifest, err := CollectSWTPMState(realDir, "vm-101")
	if err != nil {
		t.Fatalf("collect realDir: %v", err)
	}
	manifest.TotalBytes++
	if err := ValidateSWTPMManifest(manifest); !errors.Is(err, ErrSWTPMInvalidManifest) {
		t.Fatalf("expected ErrSWTPMInvalidManifest for tampered manifest, got %v", err)
	}
	raw, err := MarshalSWTPMManifest(SWTPMManifest{
		FormatVersion: SWTPMManifestVersion,
		Kind:          SWTPMManifestKind,
		VMID:          "vm-101",
		Files:         manifest.Files,
	})
	if err != nil || len(raw) == 0 {
		t.Fatalf("MarshalSWTPMManifest failed: len=%d err=%v", len(raw), err)
	}
}
