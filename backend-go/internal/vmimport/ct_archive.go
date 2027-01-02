// Package vmimport inspects Proxmox VE LXC CT backup archives (vzdump-lxc-*.tar.*)
// with strict path-traversal protection and shell-free extraction command builders.
package vmimport

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

const (
	maxCTScanEntries       = 2048
	maxCTDecompressedBytes = 1 << 30 // 1 GiB cap against decompression bombs during inspection
	ctDecompressTimeout    = 30 * time.Second
	maxCTStderrBytes       = 4096
)

// ErrDecompressorUnavailable is returned when an external zstd or xz binary is not installed.
var ErrDecompressorUnavailable = errors.New("required external decompressor is not installed")

var safeCTFilenameRe = regexp.MustCompile(`^vzdump-lxc-[a-zA-Z0-9][a-zA-Z0-9._-]{0,180}$`)

// CTArchiveInfo summarizes the contents detected while scanning an LXC vzdump tar stream.
type CTArchiveInfo struct {
	HasPCTConf   bool     `json:"hasPctConf"`
	HasOSRelease bool     `json:"hasOsRelease"`
	HasRootFS    bool     `json:"hasRootfs"`
	Entries      int      `json:"entries"`
	Truncated    bool     `json:"truncated"`
	Markers      []string `json:"markers,omitempty"`
}

// ValidateCTFilename checks that a vzdump LXC archive basename matches allowed extensions
// and contains no directory separators or traversal tokens.
func ValidateCTFilename(name string) (string, error) {
	if name == "" {
		return "", errors.New("ct archive filename is empty")
	}
	if strings.ContainsAny(name, "/\\\r\n\x00") || strings.Contains(name, "..") {
		return "", errors.New("ct archive filename contains forbidden path characters")
	}
	if !safeCTFilenameRe.MatchString(name) {
		return "", errors.New("ct archive filename must match vzdump-lxc-*")
	}
	lower := strings.ToLower(name)
	switch {
	case strings.HasSuffix(lower, ".tar.zst"):
		return "zstd", nil
	case strings.HasSuffix(lower, ".tar.gz"):
		return "gzip", nil
	case strings.HasSuffix(lower, ".tar.xz"):
		return "xz", nil
	case strings.HasSuffix(lower, ".tar"):
		return "tar", nil
	default:
		return "", errors.New("ct archive must end with .tar, .tar.gz, .tar.zst, or .tar.xz")
	}
}

// DetectCompression identifies archive compression strictly from leading magic bytes.
func DetectCompression(header []byte) string {
	switch {
	case len(header) >= 4 && header[0] == 0x28 && header[1] == 0xb5 && header[2] == 0x2f && header[3] == 0xfd:
		return "zstd"
	case len(header) >= 2 && header[0] == 0x1f && header[1] == 0x8b:
		return "gzip"
	case len(header) >= 6 &&
		header[0] == 0xfd && header[1] == 0x37 && header[2] == 0x7a &&
		header[3] == 0x58 && header[4] == 0x5a && header[5] == 0x00:
		return "xz"
	case len(header) >= 262 && string(header[257:262]) == "ustar":
		return "tar"
	default:
		return "unknown"
	}
}

// InspectCTStream decompresses (when needed) and performs a bounded scan of an LXC vzdump
// archive stream for container markers while rejecting path traversal and escaping links.
// Uses stdlib compress/gzip for gzip and shell-free external zstd/xz binaries when installed.
func InspectCTStream(ctx context.Context, r io.Reader, compression string) (CTArchiveInfo, error) {
	if r == nil {
		return CTArchiveInfo{}, errors.New("ct archive reader is nil")
	}
	switch compression {
	case "tar":
		return inspectCTTarStreamBounded(r, maxCTDecompressedBytes)
	case "gzip":
		gz, err := gzip.NewReader(r)
		if err != nil {
			return CTArchiveInfo{}, fmt.Errorf("open gzip ct archive: %w", err)
		}
		defer func() { _ = gz.Close() }()
		return inspectCTTarStreamBounded(gz, maxCTDecompressedBytes)
	case "zstd", "xz":
		return inspectCTExternalDecompress(ctx, r, compression)
	default:
		return CTArchiveInfo{}, fmt.Errorf("unsupported ct archive compression %q", compression)
	}
}

func inspectCTExternalDecompress(ctx context.Context, r io.Reader, compression string) (CTArchiveInfo, error) {
	var binName string
	switch compression {
	case "zstd":
		binName = "zstd"
	case "xz":
		binName = "xz"
	default:
		return CTArchiveInfo{}, fmt.Errorf("unsupported external decompressor %q", compression)
	}
	binPath, err := exec.LookPath(binName)
	if err != nil {
		return CTArchiveInfo{}, fmt.Errorf("%w: %s", ErrDecompressorUnavailable, binName)
	}
	if ctx == nil {
		ctx = context.Background()
	}
	subCtx, cancel := context.WithTimeout(ctx, ctDecompressTimeout)
	defer cancel()

	// #nosec G204 -- binPath resolved via exec.LookPath for fixed "zstd"/"xz" allowlist with constant argv.
	cmd := exec.CommandContext(subCtx, binPath, "-d", "-c")
	cmd.Stdin = r
	stderr := &limitedWriter{max: maxCTStderrBytes}
	cmd.Stderr = stderr
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return CTArchiveInfo{}, fmt.Errorf("pipe %s stdout: %w", binName, err)
	}
	if err := cmd.Start(); err != nil {
		_ = stdout.Close()
		return CTArchiveInfo{}, fmt.Errorf("start %s decompressor: %w", binName, err)
	}

	info, scanErr := inspectCTTarStreamBounded(stdout, maxCTDecompressedBytes)
	if info.Truncated {
		cancel()
		_ = stdout.Close()
		_ = cmd.Wait()
		return info, nil
	}
	if scanErr != nil {
		cancel()
		_ = stdout.Close()
		_ = cmd.Wait()
		return CTArchiveInfo{}, scanErr
	}
	_ = stdout.Close()
	if waitErr := cmd.Wait(); waitErr != nil {
		if msg := strings.TrimSpace(stderr.buf.String()); msg != "" {
			return CTArchiveInfo{}, fmt.Errorf("%s decompression failed: %w: %s", binName, waitErr, msg)
		}
		return CTArchiveInfo{}, fmt.Errorf("%s decompression failed: %w", binName, waitErr)
	}
	return info, nil
}

type boundedReader struct {
	r         io.Reader
	remaining int64
	truncated bool
}

func (b *boundedReader) Read(p []byte) (int, error) {
	if b.remaining <= 0 {
		b.truncated = true
		return 0, io.EOF
	}
	if int64(len(p)) > b.remaining {
		p = p[:b.remaining]
	}
	n, err := b.r.Read(p)
	b.remaining -= int64(n)
	return n, err
}

type limitedWriter struct {
	buf bytes.Buffer
	max int
}

func (w *limitedWriter) Write(p []byte) (int, error) {
	if rem := w.max - w.buf.Len(); rem > 0 {
		if len(p) > rem {
			w.buf.Write(p[:rem])
		} else {
			w.buf.Write(p)
		}
	}
	return len(p), nil
}

// InspectCTTarStream performs a bounded scan of an uncompressed tar stream for LXC container
// markers while rejecting path traversal and escaping symlinks/hardlinks.
func InspectCTTarStream(r io.Reader) (CTArchiveInfo, error) {
	return inspectCTTarStreamBounded(r, maxCTDecompressedBytes)
}

func inspectCTTarStreamBounded(r io.Reader, maxBytes int64) (CTArchiveInfo, error) {
	if r == nil {
		return CTArchiveInfo{}, errors.New("ct tar reader is nil")
	}

	br := &boundedReader{r: r, remaining: maxBytes}
	tr := tar.NewReader(br)
	info := CTArchiveInfo{}
	seenMarkers := map[string]bool{}
	addMarker := func(m string) {
		if !seenMarkers[m] {
			seenMarkers[m] = true
			info.Markers = append(info.Markers, m)
		}
	}

	for {
		if info.Entries >= maxCTScanEntries {
			info.Truncated = true
			break
		}
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			if br.truncated {
				info.Truncated = true
			}
			break
		}
		if err != nil {
			if br.truncated && errors.Is(err, io.ErrUnexpectedEOF) {
				info.Truncated = true
				break
			}
			return CTArchiveInfo{}, fmt.Errorf("read ct tar entry: %w", err)
		}

		cleanName, err := validateSafeTarPath(hdr.Name)
		if err != nil {
			return CTArchiveInfo{}, fmt.Errorf("unsafe ct tar entry %q: %w", hdr.Name, err)
		}
		if cleanName == "." {
			continue
		}
		info.Entries++

		if hdr.Typeflag == tar.TypeSymlink || hdr.Typeflag == tar.TypeLink {
			if err := validateTarLinkTarget(cleanName, hdr.Linkname, hdr.Typeflag == tar.TypeLink); err != nil {
				return CTArchiveInfo{}, fmt.Errorf("unsafe link %q -> %q: %w", cleanName, hdr.Linkname, err)
			}
		}

		switch {
		case cleanName == "etc/vzdump/pct.conf":
			info.HasPCTConf = true
			addMarker("etc/vzdump/pct.conf")
		case cleanName == "etc/os-release" || cleanName == "usr/lib/os-release":
			info.HasOSRelease = true
			info.HasRootFS = true
			addMarker(cleanName)
		case cleanName == "bin" || strings.HasPrefix(cleanName, "bin/"):
			info.HasRootFS = true
			addMarker("bin/")
		case cleanName == "usr" || strings.HasPrefix(cleanName, "usr/"):
			info.HasRootFS = true
			addMarker("usr/")
		}
	}

	return info, nil
}

// BuildExtractCTCommand builds a shell-free argv slice to safely extract a validated LXC archive.
func BuildExtractCTCommand(archivePath, destDir string) ([]string, error) {
	cleanArchive, err := validateAbsFilePath(archivePath)
	if err != nil {
		return nil, fmt.Errorf("invalid ct archive path: %w", err)
	}
	if _, err := ValidateCTFilename(filepath.Base(cleanArchive)); err != nil {
		return nil, fmt.Errorf("invalid ct archive filename: %w", err)
	}
	cleanDest, err := validateAbsFilePath(destDir)
	if err != nil {
		return nil, fmt.Errorf("invalid extraction destination: %w", err)
	}
	return []string{"tar", "--no-same-owner", "--numeric-owner", "-xf", cleanArchive, "-C", cleanDest}, nil
}

func validateTarLinkTarget(entryName, linkTarget string, isHardlink bool) error {
	if strings.TrimSpace(linkTarget) == "" {
		return errors.New("empty link target")
	}
	if strings.ContainsAny(linkTarget, "\r\n\x00\\") {
		return errors.New("link target contains forbidden characters")
	}
	if strings.HasPrefix(linkTarget, "/") {
		return errors.New("absolute symlink escapes container root")
	}
	depth := 0
	if !isHardlink {
		baseDir := path.Dir(entryName)
		if baseDir != "." && baseDir != "" {
			for _, seg := range strings.Split(baseDir, "/") {
				if seg != "" && seg != "." {
					depth++
				}
			}
		}
	}
	for _, seg := range strings.Split(linkTarget, "/") {
		switch seg {
		case "", ".":
			continue
		case "..":
			depth--
			if depth < 0 {
				return errors.New("relative symlink escapes container root")
			}
		default:
			depth++
		}
	}
	return nil
}
