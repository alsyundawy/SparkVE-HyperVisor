// Package netapply implements atomic network config apply with deterministic auto-rollback (NW-01).
// Prevents locking an operator out of a remote bare-metal host when a change breaks connectivity.
package netapply

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const (
	// DefaultBackupDir stores netapply backups outside /etc/network/interfaces.d/
	// so ifupdown/ifupdown2 never parses backup artifacts as live network config.
	DefaultBackupDir    = "/var/lib/sparkve/netapply-backups"
	interfacesDropInDir = "/etc/network/interfaces.d"
)

// Options configures transactional backup placement for ApplyAtomicWithOptions.
type Options struct {
	BackupDir string
}

// Result reports whether a transactional config change committed or rolled back.
type Result struct {
	Committed  bool   `json:"committed"`
	RolledBack bool   `json:"rolledBack"`
	BackupPath string `json:"backupPath,omitempty"`
}

// ApplyAtomic backs up targetPath into DefaultBackupDir, writes newContent atomically via
// fsync+rename preserving the original file mode, executes applyFn and verifyFn, and restores
// the prior file automatically on any failure.
func ApplyAtomic(targetPath string, newContent []byte, applyFn, verifyFn func() error) (Result, error) {
	return ApplyAtomicWithOptions(targetPath, newContent, Options{}, applyFn, verifyFn)
}

// ApplyAtomicWithOptions performs an atomic config apply with an explicit backup directory
// outside the target directory and /etc/network/interfaces.d/.
func ApplyAtomicWithOptions(targetPath string, newContent []byte, opts Options, applyFn, verifyFn func() error) (Result, error) {
	absTarget, err := filepath.Abs(targetPath)
	if err != nil {
		return Result{}, fmt.Errorf("resolve target path: %w", err)
	}
	dir := filepath.Clean(filepath.Dir(absTarget))
	base := filepath.Base(absTarget)
	if base == "" || base == "." || base == string(filepath.Separator) {
		return Result{}, errors.New("invalid target config path")
	}

	backupDir := strings.TrimSpace(opts.BackupDir)
	if backupDir == "" {
		backupDir = DefaultBackupDir
	}
	backupDir = filepath.Clean(backupDir)
	if !filepath.IsAbs(backupDir) || strings.Contains(backupDir, "..") {
		return Result{}, errors.New("backup directory must be an absolute path without traversal")
	}
	if backupDir == interfacesDropInDir || strings.HasPrefix(backupDir, interfacesDropInDir+string(filepath.Separator)) {
		return Result{}, fmt.Errorf("backup directory must not reside inside %s", interfacesDropInDir)
	}
	if backupDir == dir {
		return Result{}, errors.New("backup directory must be separate from target config directory")
	}

	root, err := os.OpenRoot(dir)
	if err != nil {
		return Result{}, fmt.Errorf("open target directory: %w", err)
	}
	defer func() { _ = root.Close() }()

	hadPrev := false
	origPerm := os.FileMode(0o644)
	var prev []byte

	info, statErr := root.Lstat(base)
	if statErr == nil {
		if !info.Mode().IsRegular() {
			return Result{}, errors.New("target config must be a regular file")
		}
		origPerm = info.Mode().Perm()
		existing, readErr := root.ReadFile(base)
		if readErr != nil {
			if !errors.Is(readErr, os.ErrNotExist) {
				return Result{}, fmt.Errorf("read existing config: %w", readErr)
			}
		} else {
			hadPrev = true
			prev = existing
		}
	} else if !errors.Is(statErr, os.ErrNotExist) {
		return Result{}, fmt.Errorf("stat existing config: %w", statErr)
	}

	res := Result{}
	if hadPrev {
		if err := os.MkdirAll(backupDir, 0o700); err != nil {
			return Result{}, fmt.Errorf("create backup directory: %w", err)
		}
		backupRoot, err := os.OpenRoot(backupDir)
		if err != nil {
			return Result{}, fmt.Errorf("open backup directory: %w", err)
		}
		defer func() { _ = backupRoot.Close() }()

		backupName := BackupFileName(absTarget)
		if err := writeAtomic(backupDir, backupRoot, backupName, prev, origPerm); err != nil {
			return Result{}, fmt.Errorf("write backup: %w", err)
		}
		res.BackupPath = filepath.Join(backupDir, backupName)
	}

	if err := writeAtomic(dir, root, base, newContent, origPerm); err != nil {
		return res, fmt.Errorf("stage config: %w", err)
	}

	rollback := func() error {
		if hadPrev {
			if rbErr := writeAtomic(dir, root, base, prev, origPerm); rbErr != nil {
				return fmt.Errorf("restore backup: %w", rbErr)
			}
			res.RolledBack = true
			if applyFn != nil {
				if rbApplyErr := applyFn(); rbApplyErr != nil {
					return fmt.Errorf("re-apply restored config: %w", rbApplyErr)
				}
			}
			return nil
		}
		if rmErr := root.Remove(base); rmErr != nil {
			return fmt.Errorf("remove staged config: %w", rmErr)
		}
		if syncErr := syncDir(root); syncErr != nil {
			res.RolledBack = true
			return fmt.Errorf("sync target directory after rollback: %w", syncErr)
		}
		res.RolledBack = true
		return nil
	}

	if applyFn != nil {
		if err := applyFn(); err != nil {
			if rbErr := rollback(); rbErr != nil {
				return res, errors.Join(fmt.Errorf("apply failed (rolled_back=%t): %w", res.RolledBack, err), rbErr)
			}
			return res, fmt.Errorf("apply failed (rolled_back=%t): %w", res.RolledBack, err)
		}
	}
	if verifyFn != nil {
		if err := verifyFn(); err != nil {
			if rbErr := rollback(); rbErr != nil {
				return res, errors.Join(fmt.Errorf("connectivity verification failed (rolled_back=%t): %w", res.RolledBack, err), rbErr)
			}
			return res, fmt.Errorf("connectivity verification failed (rolled_back=%t): %w", res.RolledBack, err)
		}
	}
	res.Committed = true
	return res, nil
}

// BackupFileName returns the deterministic backup filename inside BackupDir for absTarget.
func BackupFileName(absTarget string) string {
	sum := sha256.Sum256([]byte(absTarget))
	suffix := hex.EncodeToString(sum[:8])
	var b strings.Builder
	for _, r := range absTarget {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '.' || r == '-' || r == '_':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}
	stem := strings.Trim(b.String(), "._")
	stem = strings.ReplaceAll(stem, "..", "_")
	if stem == "" {
		stem = "config"
	}
	if len(stem) > 120 {
		stem = stem[len(stem)-120:]
	}
	return stem + "-" + suffix + ".bak"
}

func writeAtomic(dir string, root *os.Root, name string, data []byte, perm os.FileMode) error {
	tmpFile, err := os.CreateTemp(dir, ".sparkve-netapply-*.tmp")
	if err != nil {
		return err
	}
	tmpName := filepath.Base(tmpFile.Name())
	closed := false
	committed := false
	defer func() {
		if !closed {
			_ = tmpFile.Close()
		}
		if !committed {
			_ = root.Remove(tmpName)
		}
	}()

	if err := tmpFile.Chmod(perm); err != nil {
		return err
	}
	if _, err := tmpFile.Write(data); err != nil {
		return err
	}
	if err := tmpFile.Sync(); err != nil {
		return err
	}
	closed = true
	if err := tmpFile.Close(); err != nil {
		return err
	}
	if err := root.Rename(tmpName, name); err != nil {
		return err
	}
	committed = true
	return syncDir(root)
}

func syncDir(root *os.Root) error {
	d, err := root.Open(".")
	if err != nil {
		return err
	}
	syncErr := d.Sync()
	closeErr := d.Close()
	if syncErr != nil {
		return syncErr
	}
	return closeErr
}
