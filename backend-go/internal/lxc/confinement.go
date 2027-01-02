// Package lxc — X9 mount entry guards and os.OpenRoot rootfs confinement helpers.
package lxc

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
)

// DefaultBaseDir is the canonical host directory housing LXC container directories.
const DefaultBaseDir = "/var/lib/lxc"

var safeMountOption = regexp.MustCompile(`^[a-z0-9_.-]+(=[a-z0-9_.:-]+)?$`)

var allowedVirtualSources = map[string]bool{
	"none":   true,
	"tmpfs":  true,
	"proc":   true,
	"sysfs":  true,
	"sys":    true,
	"devpts": true,
}

var blockedHostPrefixes = []string{
	"/etc",
	"/root",
	"/boot",
	"/dev",
	"/run",
	"/var/run",
	"/usr",
	"/bin",
	"/sbin",
	"/lib",
	"/lib32",
	"/lib64",
	"/var/lib/sparkve",
	"/var/lib/docker",
	"/var/lib/containerd",
}

func hasUnsafePathChars(s string) bool {
	for _, r := range s {
		if r < 0x20 || r == 0x7f || r == ' ' || r == '\\' {
			return true
		}
	}
	return false
}

func hasTraversal(s string) bool {
	return strings.Contains(s, "..")
}

func isProcOrSysPath(cleanAbs string) bool {
	return cleanAbs == "/proc" || strings.HasPrefix(cleanAbs, "/proc/") ||
		cleanAbs == "/sys" || strings.HasPrefix(cleanAbs, "/sys/")
}

func isBlockedHostSource(cleanAbs string) bool {
	if cleanAbs == "/" || cleanAbs == DefaultBaseDir {
		return true
	}
	for _, prefix := range blockedHostPrefixes {
		if cleanAbs == prefix || strings.HasPrefix(cleanAbs, prefix+"/") {
			return true
		}
	}
	return false
}

// ValidateMountEntry enforces X9 mount confinement rules for lxc.mount.entry specs.
// It rejects control/whitespace characters, backslashes, '..' traversal segments,
// host escape source paths, and any writable (or non-explicitly read-only) mount
// targeting /sys or /proc (or any subpath beneath them).
func ValidateMountEntry(src, dst, mode string) error {
	if src == "" || dst == "" || mode == "" {
		return errors.New("mount src, dst, and mode must be non-empty")
	}
	if hasUnsafePathChars(src) || hasUnsafePathChars(dst) || hasUnsafePathChars(mode) {
		return errors.New("mount entry must not contain control characters, whitespace, or backslashes")
	}
	if hasTraversal(src) || hasTraversal(dst) {
		return errors.New("mount entry must not contain path traversal ('..')")
	}

	opts := strings.Split(strings.ToLower(mode), ",")
	var hasRO, hasRW bool
	for _, opt := range opts {
		if opt == "" || !safeMountOption.MatchString(opt) {
			return fmt.Errorf("invalid mount option %q", opt)
		}
		switch opt {
		case "ro":
			hasRO = true
		case "rw":
			hasRW = true
		}
	}
	// Fail closed: unless 'ro' is explicitly set without 'rw', treat the mount as writable.
	isWritable := hasRW || !hasRO

	normDst := path.Clean("/" + strings.TrimPrefix(dst, "/"))
	if normDst == "/" {
		return errors.New("mount dst must not replace container root '/'")
	}

	lowerSrc := strings.ToLower(src)
	srcIsProcSys := false
	if allowedVirtualSources[lowerSrc] {
		srcIsProcSys = lowerSrc == "proc" || lowerSrc == "sysfs" || lowerSrc == "sys"
	} else {
		if !strings.HasPrefix(src, "/") {
			return fmt.Errorf("mount src %q must be an absolute path or allowed virtual source", src)
		}
		normSrc := path.Clean(src)
		if isBlockedHostSource(normSrc) {
			return fmt.Errorf("mount src %q escapes container boundary", normSrc)
		}
		srcIsProcSys = isProcOrSysPath(normSrc)
	}

	if (srcIsProcSys || isProcOrSysPath(normDst)) && isWritable {
		return errors.New("read-write mount targeting /proc or /sys is forbidden")
	}
	return nil
}

// OpenContainerRoot opens /var/lib/lxc/<name>/rootfs strictly confined with os.OpenRoot.
// Callers must close the returned *os.Root.
func OpenContainerRoot(name string) (*os.Root, error) {
	return OpenContainerRootIn(DefaultBaseDir, name)
}

// OpenContainerRootIn opens <baseDir>/<name>/rootfs using nested os.OpenRoot handles
// so symlink or '..' traversal cannot escape baseDir or the container rootfs.
// Callers must close the returned *os.Root.
func OpenContainerRootIn(baseDir, name string) (*os.Root, error) {
	if !safeContainerName.MatchString(name) || strings.Contains(name, "..") || strings.ContainsAny(name, "/\\\x00") {
		return nil, errors.New("invalid container name")
	}
	if baseDir == "" || hasUnsafePathChars(baseDir) || hasTraversal(baseDir) || !filepath.IsAbs(baseDir) {
		return nil, errors.New("invalid lxc base directory")
	}
	cleanBase := filepath.Clean(baseDir)
	baseRoot, err := os.OpenRoot(cleanBase)
	if err != nil {
		return nil, fmt.Errorf("open lxc base dir: %w", err)
	}
	defer func() { _ = baseRoot.Close() }()

	ctRoot, err := baseRoot.OpenRoot(name)
	if err != nil {
		return nil, fmt.Errorf("open container dir %q: %w", name, err)
	}
	defer func() { _ = ctRoot.Close() }()

	rootfs, err := ctRoot.OpenRoot("rootfs")
	if err != nil {
		return nil, fmt.Errorf("open container rootfs for %q: %w", name, err)
	}
	return rootfs, nil
}

// ReadRootFSFile reads a bounded regular file strictly relative to a confined container *os.Root.
func ReadRootFSFile(root *os.Root, relPath string, maxBytes int64) ([]byte, error) {
	if root == nil {
		return nil, errors.New("container root is nil")
	}
	if maxBytes <= 0 {
		return nil, errors.New("maxBytes must be positive")
	}
	if relPath == "" || hasUnsafePathChars(relPath) || hasTraversal(relPath) || strings.HasPrefix(relPath, "/") {
		return nil, errors.New("invalid relative rootfs path")
	}
	cleaned := path.Clean(relPath)
	if cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, "../") || strings.HasPrefix(cleaned, "/") {
		return nil, errors.New("rootfs path escapes container root")
	}
	f, err := root.Open(cleaned)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()

	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("rootfs target is not a regular file")
	}
	data, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > maxBytes {
		return nil, fmt.Errorf("rootfs file exceeds %d byte limit", maxBytes)
	}
	return data, nil
}
