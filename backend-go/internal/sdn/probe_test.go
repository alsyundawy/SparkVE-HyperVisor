// Package sdn tests socket-gated probing helpers.
package sdn

import (
	"os"
	"path/filepath"
	"testing"
)

func TestAnySocketExists(t *testing.T) {
	dir := t.TempDir()
	missing := filepath.Join(dir, "absent.sock")
	if anySocketExists(missing) {
		t.Fatalf("expected missing path %q to return false", missing)
	}
	if anySocketExists(dir) {
		t.Fatalf("expected directory %q to return false", dir)
	}
	file := filepath.Join(dir, "present.sock")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if !anySocketExists(missing, file) {
		t.Fatalf("expected existing file %q to return true", file)
	}
}
