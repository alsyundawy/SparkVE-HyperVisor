// Package backup — swtpm vTPM 2.0 NVRAM state collection, validation, and deterministic
// SHA-256 manifest packaging confined via os.OpenRoot (PRR G.6 #5).
package backup

import (
	"archive/tar"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

const (
	// SWTPMDefaultStateFile is the primary swtpm TPM 2.0 persistent state filename.
	SWTPMDefaultStateFile = "tpm2-00.permall"
	// SWTPMManifestFileName is the manifest entry name stored inside packaged tar archives.
	SWTPMManifestFileName = "swtpm-manifest.json"
	// SWTPMManifestVersion identifies the swtpm NVRAM manifest schema version.
	SWTPMManifestVersion = "1"
	// SWTPMManifestKind identifies the manifest document kind.
	SWTPMManifestKind = "sparkve-swtpm-nvram-manifest"
	// SWTPMMaxFileBytes enforces the 16 MiB per-file limit for swtpm NVRAM state files.
	SWTPMMaxFileBytes int64 = 16 << 20
	// SWTPMMaxFileNameLen caps state filenames to remain USTAR-compatible.
	SWTPMMaxFileNameLen = 100
)

var (
	// ErrSWTPMSymlink is returned when the swtpm state directory or any collected permall entry is a symlink.
	ErrSWTPMSymlink = errors.New("swtpm state path must not be a symlink")
	// ErrSWTPMTraversal is returned when a directory path or state filename attempts path traversal.
	ErrSWTPMTraversal = errors.New("swtpm state path traversal rejected")
	// ErrSWTPMFileTooLarge is returned when a permall state file exceeds SWTPMMaxFileBytes (16 MiB).
	ErrSWTPMFileTooLarge = errors.New("swtpm state file exceeds maximum size of 16 MiB")
	// ErrSWTPMNoStateFiles is returned when no matching permall files exist in the state directory.
	ErrSWTPMNoStateFiles = errors.New("no swtpm permall state files found")
	// ErrSWTPMNotRegular is returned when a matching permall entry is not a regular file.
	ErrSWTPMNotRegular = errors.New("swtpm state entry must be a regular file")
	// ErrSWTPMInvalidManifest is returned when manifest fields or hash verification fail.
	ErrSWTPMInvalidManifest = errors.New("swtpm state manifest validation failed")
)

var (
	swtpmVMIDRe = regexp.MustCompile(`^[a-zA-Z0-9._-]{1,64}$`)
	swtpmSHA256 = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

// SWTPMStateFile holds one validated swtpm permall file and its raw bytes.
type SWTPMStateFile struct {
	Name   string `json:"name"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
	Data   []byte `json:"-"`
}

// SWTPMManifestEntry records immutable metadata for one swtpm permall file.
type SWTPMManifestEntry struct {
	Name   string `json:"name"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

// SWTPMManifest is a deterministic, timestamp-free integrity manifest for swtpm NVRAM state.
type SWTPMManifest struct {
	FormatVersion string               `json:"formatVersion"`
	Kind          string               `json:"kind"`
	VMID          string               `json:"vmid,omitempty"`
	Files         []SWTPMManifestEntry `json:"files"`
	TotalBytes    int64                `json:"totalBytes"`
	ManifestHash  string               `json:"manifestHash"`
}

type unsignedSWTPMManifest struct {
	FormatVersion string               `json:"formatVersion"`
	Kind          string               `json:"kind"`
	VMID          string               `json:"vmid,omitempty"`
	Files         []SWTPMManifestEntry `json:"files"`
	TotalBytes    int64                `json:"totalBytes"`
}

// ValidateSWTPMStateName verifies that name is a safe single-component permall filename.
func ValidateSWTPMStateName(name string) error {
	if name == "" || strings.ContainsRune(name, 0) {
		return fmt.Errorf("%w: empty or NUL filename", ErrSWTPMTraversal)
	}
	if strings.Contains(name, "/") || strings.Contains(name, `\`) || name == "." || name == ".." || strings.Contains(name, "..") {
		return fmt.Errorf("%w: %q", ErrSWTPMTraversal, name)
	}
	if len(name) > SWTPMMaxFileNameLen {
		return fmt.Errorf("%w: filename exceeds %d bytes", ErrSWTPMInvalidManifest, SWTPMMaxFileNameLen)
	}
	if !isSWTPMPermallName(name) {
		return fmt.Errorf("%w: %q is not a permall state file", ErrSWTPMInvalidManifest, name)
	}
	return nil
}

func isSWTPMPermallName(name string) bool {
	if name == SWTPMDefaultStateFile {
		return true
	}
	return strings.HasSuffix(name, ".permall") && name != ".permall"
}

func hasSWTPMTraversalSegment(rawPath string) bool {
	normalized := strings.ReplaceAll(rawPath, `\`, "/")
	for _, seg := range strings.Split(normalized, "/") {
		if seg == ".." {
			return true
		}
	}
	return false
}

func validateSWTPMVMID(vmid string) error {
	if vmid == "" {
		return nil
	}
	if !swtpmVMIDRe.MatchString(vmid) || vmid == "." || vmid == ".." || strings.Contains(vmid, "..") {
		return fmt.Errorf("%w: invalid vmid %q", ErrSWTPMTraversal, vmid)
	}
	return nil
}

// CollectSWTPMState reads tpm2-00.permall and any *.permall files from stateDir via os.OpenRoot,
// rejecting symlinks, path traversal, non-regular files, and files larger than 16 MiB.
func CollectSWTPMState(stateDir, vmid string) ([]SWTPMStateFile, SWTPMManifest, error) {
	if stateDir == "" || strings.ContainsRune(stateDir, 0) || hasSWTPMTraversalSegment(stateDir) {
		return nil, SWTPMManifest{}, fmt.Errorf("%w: invalid state directory %q", ErrSWTPMTraversal, stateDir)
	}
	if err := validateSWTPMVMID(vmid); err != nil {
		return nil, SWTPMManifest{}, err
	}

	cleanedDir := filepath.Clean(stateDir)
	dirLstat, err := os.Lstat(cleanedDir)
	if err != nil {
		return nil, SWTPMManifest{}, fmt.Errorf("stat swtpm state directory: %w", err)
	}
	if dirLstat.Mode()&os.ModeSymlink != 0 {
		return nil, SWTPMManifest{}, fmt.Errorf("%w: %s", ErrSWTPMSymlink, cleanedDir)
	}
	if !dirLstat.IsDir() {
		return nil, SWTPMManifest{}, fmt.Errorf("%w: %s is not a directory", ErrSWTPMNotRegular, cleanedDir)
	}

	root, err := os.OpenRoot(cleanedDir)
	if err != nil {
		return nil, SWTPMManifest{}, fmt.Errorf("open swtpm state root: %w", err)
	}
	defer func() { _ = root.Close() }()

	dirFile, err := root.Open(".")
	if err != nil {
		return nil, SWTPMManifest{}, fmt.Errorf("open swtpm state directory handle: %w", err)
	}
	entries, readErr := dirFile.ReadDir(-1)
	closeErr := dirFile.Close()
	if readErr != nil {
		return nil, SWTPMManifest{}, fmt.Errorf("read swtpm state directory: %w", readErr)
	}
	if closeErr != nil {
		return nil, SWTPMManifest{}, fmt.Errorf("close swtpm state directory: %w", closeErr)
	}

	var names []string
	for _, entry := range entries {
		name := entry.Name()
		if !isSWTPMPermallName(name) {
			continue
		}
		if entry.Type()&os.ModeSymlink != 0 {
			return nil, SWTPMManifest{}, fmt.Errorf("%w: %s", ErrSWTPMSymlink, name)
		}
		names = append(names, name)
	}
	if len(names) == 0 {
		return nil, SWTPMManifest{}, ErrSWTPMNoStateFiles
	}
	sort.Strings(names)

	files := make([]SWTPMStateFile, 0, len(names))
	manifestEntries := make([]SWTPMManifestEntry, 0, len(names))
	for _, name := range names {
		sf, err := readSWTPMFile(root, name)
		if err != nil {
			return nil, SWTPMManifest{}, err
		}
		files = append(files, sf)
		manifestEntries = append(manifestEntries, SWTPMManifestEntry{
			Name:   sf.Name,
			Size:   sf.Size,
			SHA256: sf.SHA256,
		})
	}

	manifest, err := BuildSWTPMManifest(vmid, manifestEntries)
	if err != nil {
		return nil, SWTPMManifest{}, err
	}
	return files, manifest, nil
}

func readSWTPMFile(root *os.Root, name string) (SWTPMStateFile, error) {
	if err := ValidateSWTPMStateName(name); err != nil {
		return SWTPMStateFile{}, err
	}
	linfo, err := root.Lstat(name)
	if err != nil {
		return SWTPMStateFile{}, fmt.Errorf("lstat swtpm state %q: %w", name, err)
	}
	if linfo.Mode()&os.ModeSymlink != 0 {
		return SWTPMStateFile{}, fmt.Errorf("%w: %s", ErrSWTPMSymlink, name)
	}
	if !linfo.Mode().IsRegular() {
		return SWTPMStateFile{}, fmt.Errorf("%w: %s", ErrSWTPMNotRegular, name)
	}
	if linfo.Size() > SWTPMMaxFileBytes {
		return SWTPMStateFile{}, fmt.Errorf("%w: %s (%d bytes)", ErrSWTPMFileTooLarge, name, linfo.Size())
	}

	f, err := root.Open(name)
	if err != nil {
		return SWTPMStateFile{}, fmt.Errorf("open swtpm state %q: %w", name, err)
	}
	defer func() { _ = f.Close() }()

	finfo, err := f.Stat()
	if err != nil {
		return SWTPMStateFile{}, fmt.Errorf("fstat swtpm state %q: %w", name, err)
	}
	if !finfo.Mode().IsRegular() {
		return SWTPMStateFile{}, fmt.Errorf("%w: %s", ErrSWTPMNotRegular, name)
	}
	if finfo.Size() > SWTPMMaxFileBytes {
		return SWTPMStateFile{}, fmt.Errorf("%w: %s (%d bytes)", ErrSWTPMFileTooLarge, name, finfo.Size())
	}

	data, err := io.ReadAll(io.LimitReader(f, SWTPMMaxFileBytes+1))
	if err != nil {
		return SWTPMStateFile{}, fmt.Errorf("read swtpm state %q: %w", name, err)
	}
	if int64(len(data)) > SWTPMMaxFileBytes {
		return SWTPMStateFile{}, fmt.Errorf("%w: %s", ErrSWTPMFileTooLarge, name)
	}

	sum := sha256.Sum256(data)
	return SWTPMStateFile{
		Name:   name,
		Size:   int64(len(data)),
		SHA256: hex.EncodeToString(sum[:]),
		Data:   data,
	}, nil
}

// BuildSWTPMManifest sorts entries deterministically and computes the manifest SHA-256 hash.
func BuildSWTPMManifest(vmid string, entries []SWTPMManifestEntry) (SWTPMManifest, error) {
	if err := validateSWTPMVMID(vmid); err != nil {
		return SWTPMManifest{}, err
	}
	if len(entries) == 0 {
		return SWTPMManifest{}, ErrSWTPMNoStateFiles
	}

	sorted := make([]SWTPMManifestEntry, len(entries))
	copy(sorted, entries)
	sort.Slice(sorted, func(i, j int) bool {
		return sorted[i].Name < sorted[j].Name
	})

	var totalBytes int64
	seen := make(map[string]struct{}, len(sorted))
	for _, entry := range sorted {
		if err := ValidateSWTPMStateName(entry.Name); err != nil {
			return SWTPMManifest{}, err
		}
		if _, dup := seen[entry.Name]; dup {
			return SWTPMManifest{}, fmt.Errorf("%w: duplicate entry %q", ErrSWTPMInvalidManifest, entry.Name)
		}
		seen[entry.Name] = struct{}{}
		if entry.Size < 0 || entry.Size > SWTPMMaxFileBytes {
			return SWTPMManifest{}, fmt.Errorf("%w: %s (%d bytes)", ErrSWTPMFileTooLarge, entry.Name, entry.Size)
		}
		if !swtpmSHA256.MatchString(entry.SHA256) {
			return SWTPMManifest{}, fmt.Errorf("%w: invalid sha256 for %q", ErrSWTPMInvalidManifest, entry.Name)
		}
		if totalBytes > math.MaxInt64-entry.Size {
			return SWTPMManifest{}, fmt.Errorf("%w: total byte count overflow", ErrSWTPMInvalidManifest)
		}
		totalBytes += entry.Size
	}

	unsigned := unsignedSWTPMManifest{
		FormatVersion: SWTPMManifestVersion,
		Kind:          SWTPMManifestKind,
		VMID:          vmid,
		Files:         sorted,
		TotalBytes:    totalBytes,
	}
	canonical, err := json.Marshal(unsigned)
	if err != nil {
		return SWTPMManifest{}, fmt.Errorf("marshal unsigned swtpm manifest: %w", err)
	}
	sum := sha256.Sum256(canonical)

	return SWTPMManifest{
		FormatVersion: unsigned.FormatVersion,
		Kind:          unsigned.Kind,
		VMID:          unsigned.VMID,
		Files:         unsigned.Files,
		TotalBytes:    unsigned.TotalBytes,
		ManifestHash:  hex.EncodeToString(sum[:]),
	}, nil
}

// MarshalSWTPMManifest returns canonical deterministic JSON bytes for m after validation.
func MarshalSWTPMManifest(m SWTPMManifest) ([]byte, error) {
	normalized, err := BuildSWTPMManifest(m.VMID, m.Files)
	if err != nil {
		return nil, err
	}
	return json.Marshal(normalized)
}

// ValidateSWTPMManifest verifies schema fields, entry constraints, total byte count, and ManifestHash.
func ValidateSWTPMManifest(m SWTPMManifest) error {
	if m.FormatVersion != SWTPMManifestVersion || m.Kind != SWTPMManifestKind {
		return ErrSWTPMInvalidManifest
	}
	expected, err := BuildSWTPMManifest(m.VMID, m.Files)
	if err != nil {
		return err
	}
	if m.TotalBytes != expected.TotalBytes || m.ManifestHash != expected.ManifestHash {
		return ErrSWTPMInvalidManifest
	}
	return nil
}

// PackageSWTPMState collects validated permall files from stateDir and packs them with
// swtpm-manifest.json into a deterministic USTAR tar archive ready for SPKVBKP2 encryption.
func PackageSWTPMState(stateDir, vmid string) ([]byte, SWTPMManifest, error) {
	files, manifest, err := CollectSWTPMState(stateDir, vmid)
	if err != nil {
		return nil, SWTPMManifest{}, err
	}
	manifestJSON, err := json.Marshal(manifest)
	if err != nil {
		return nil, SWTPMManifest{}, fmt.Errorf("marshal swtpm manifest: %w", err)
	}

	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	epoch := time.Unix(0, 0).UTC()

	for _, sf := range files {
		hdr := &tar.Header{
			Name:     sf.Name,
			Mode:     0o600,
			Size:     int64(len(sf.Data)),
			Typeflag: tar.TypeReg,
			ModTime:  epoch,
			Format:   tar.FormatUSTAR,
		}
		if err := tw.WriteHeader(hdr); err != nil {
			_ = tw.Close()
			return nil, SWTPMManifest{}, fmt.Errorf("write tar header %q: %w", sf.Name, err)
		}
		if _, err := tw.Write(sf.Data); err != nil {
			_ = tw.Close()
			return nil, SWTPMManifest{}, fmt.Errorf("write tar body %q: %w", sf.Name, err)
		}
	}

	manifestHdr := &tar.Header{
		Name:     SWTPMManifestFileName,
		Mode:     0o600,
		Size:     int64(len(manifestJSON)),
		Typeflag: tar.TypeReg,
		ModTime:  epoch,
		Format:   tar.FormatUSTAR,
	}
	if err := tw.WriteHeader(manifestHdr); err != nil {
		_ = tw.Close()
		return nil, SWTPMManifest{}, fmt.Errorf("write manifest tar header: %w", err)
	}
	if _, err := tw.Write(manifestJSON); err != nil {
		_ = tw.Close()
		return nil, SWTPMManifest{}, fmt.Errorf("write manifest tar body: %w", err)
	}
	if err := tw.Close(); err != nil {
		return nil, SWTPMManifest{}, fmt.Errorf("finalize swtpm tar archive: %w", err)
	}

	return buf.Bytes(), manifest, nil
}
