package netapply

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestApplyAtomicCommitsAndRollsBack(t *testing.T) {
	dir := t.TempDir()
	backupDir := filepath.Join(t.TempDir(), "backups")
	cfg := filepath.Join(dir, "interfaces")
	orig := []byte("auto vmbr0\niface vmbr0 inet manual\n")
	if err := os.WriteFile(cfg, orig, 0o640); err != nil {
		t.Fatal(err)
	}
	opts := Options{BackupDir: backupDir}

	// Failing verifyFn must restore original bytes and mode deterministically.
	res, err := ApplyAtomicWithOptions(cfg, []byte("BROKEN\n"), opts, nil, func() error {
		return errors.New("gateway unreachable")
	})
	if err == nil || res.Committed || !res.RolledBack {
		t.Fatalf("expected rollback on failed verify, got res=%+v err=%v", res, err)
	}
	if res.BackupPath == "" || filepath.Dir(res.BackupPath) != backupDir || !strings.HasSuffix(res.BackupPath, ".bak") {
		t.Fatalf("expected backup inside %s, got %q", backupDir, res.BackupPath)
	}
	got, err := os.ReadFile(cfg)
	if err != nil || string(got) != string(orig) {
		t.Fatalf("expected original content restored, got %q err=%v", got, err)
	}
	info, err := os.Stat(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o640 {
		t.Fatalf("expected mode 0640 preserved on rollback, got %v", info.Mode().Perm())
	}
	bakInfo, err := os.Stat(res.BackupPath)
	if err != nil {
		t.Fatal(err)
	}
	if bakInfo.Mode().Perm() != 0o640 {
		t.Fatalf("expected backup mode 0640 preserved, got %v", bakInfo.Mode().Perm())
	}

	// Target directory must never contain backup or temp files.
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "interfaces" {
		t.Fatalf("unexpected artifacts in target dir: %+v", entries)
	}

	// Passing verifyFn commits cleanly while preserving original file mode.
	updated := []byte("auto vmbr0\niface vmbr0 inet static\n")
	res, err = ApplyAtomicWithOptions(cfg, updated, opts, nil, func() error { return nil })
	if err != nil || !res.Committed || res.RolledBack {
		t.Fatalf("expected commit, got res=%+v err=%v", res, err)
	}
	got, err = os.ReadFile(cfg)
	if err != nil || string(got) != string(updated) {
		t.Fatalf("expected updated content, got %q err=%v", got, err)
	}
	info, err = os.Stat(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o640 {
		t.Fatalf("expected mode 0640 preserved on commit, got %v", info.Mode().Perm())
	}

	// Creating a new file and failing verify must remove the staged file.
	newCfg := filepath.Join(dir, "vmbr1")
	res, err = ApplyAtomicWithOptions(newCfg, []byte("auto vmbr1\n"), opts, nil, func() error {
		return errors.New("link down")
	})
	if err == nil || res.Committed || !res.RolledBack || res.BackupPath != "" {
		t.Fatalf("expected rollback removal for new file, got res=%+v err=%v", res, err)
	}
	if _, statErr := os.Stat(newCfg); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("expected newly staged file removed, got err=%v", statErr)
	}

	// BackupDir inside /etc/network/interfaces.d/ or target dir must be rejected.
	for _, badDir := range []string{"/etc/network/interfaces.d", "/etc/network/interfaces.d/bak", dir} {
		if _, err := ApplyAtomicWithOptions(cfg, updated, Options{BackupDir: badDir}, nil, nil); err == nil {
			t.Fatalf("expected rejection for backupDir=%q", badDir)
		}
	}
}
