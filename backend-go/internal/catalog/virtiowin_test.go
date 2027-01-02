package catalog

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"
)

func TestVirtIOWinFamiliesAndSHA256Verifier(t *testing.T) {
	fams := VirtIOWinFamilies()
	if len(fams) != 9 {
		t.Fatalf("expected 9 driver families (incl. qxldod), got %d", len(fams))
	}
	foundQXL := false
	for _, f := range fams {
		if f.Name == "qxldod" {
			foundQXL = true
		}
	}
	if !foundQXL {
		t.Fatal("missing qxldod driver family")
	}

	dir := t.TempDir()
	data := []byte("verified-virtio-payload")
	sum := sha256.Sum256(data)
	hexSum := hex.EncodeToString(sum[:])
	if err := os.WriteFile(filepath.Join(dir, "virtio-win.iso"), data, 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := VerifyFileSHA256(dir, "virtio-win.iso", hexSum); err != nil || got != hexSum {
		t.Fatalf("expected checksum match, got=%q err=%v", got, err)
	}
	if _, err := VerifyFileSHA256(dir, "../escape.iso", hexSum); err == nil {
		t.Fatal("expected traversal filename rejection")
	}
	if _, err := VerifyFileSHA256(dir, "virtio-win.iso", "0000000000000000000000000000000000000000000000000000000000000000"); err == nil {
		t.Fatal("expected checksum mismatch error")
	}
}
