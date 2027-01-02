// Package support builds pure-Go redacted diagnostic support bundles (.tar.gz)
// enforcing strict secret/token/password/public-IP scrubbing and tar-slip path checks.
package support

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"path"
	"regexp"
	"strings"
	"time"
)

const (
	// MaxSections limits the number of archive entries permitted in a single support bundle.
	MaxSections = 256
	// MaxSectionBytes limits the raw byte size of any single section.
	MaxSectionBytes = 16 << 20 // 16 MiB
	// MaxBundleBytes limits total uncompressed bytes written into a bundle.
	MaxBundleBytes = 64 << 20 // 64 MiB
)

var (
	pemPrivateKeyRe = regexp.MustCompile(`(?s)-----BEGIN [A-Z0-9 ]*PRIVATE KEY-----.*?-----END [A-Z0-9 ]*PRIVATE KEY-----`)
	pemTruncatedRe  = regexp.MustCompile(`(?m)-----BEGIN [A-Z0-9 ]*PRIVATE KEY-----.*$`)
	pgDSNURIRe      = regexp.MustCompile(`(?i)\b(postgres(?:ql)?://[^:@/\s'"]+:)([^@/\s'"]+)(@)`)
	bearerHeaderRe  = regexp.MustCompile(`(?i)(authorization\s*[:=]\s*bearer\s+)[A-Za-z0-9._~+/=-]+`)
	bearerTokenRe   = regexp.MustCompile(`(?i)\b(bearer\s+)[A-Za-z0-9._~+/=-]{6,}`)
	basicHeaderRe   = regexp.MustCompile(`(?i)(authorization\s*[:=]\s*basic\s+)[A-Za-z0-9+/=]{6,}`)
	sparkveTokenRe  = regexp.MustCompile(`(?i)\b(?:sv[skm]_[A-Za-z0-9._~+/=-]{4,}|sv[skm]-[A-Za-z0-9._~+/=-]{8,})`)
	sparkveEnvKeyRe = regexp.MustCompile(`(?i)\b(SPARKVE_[A-Z0-9_]*(?:KEY|SECRET|TOKEN|PASS(?:WORD)?)[A-Z0-9_]*\s*[:=]\s*)('(?:\\.|[^'])*'|"(?:\\.|[^"])*"|[^\s,;]+)`)
	jsonSecretRe    = regexp.MustCompile(`(?i)("(?:password|passwd|pwd|secret|api_?key|access_?key|private_?key|client_?secret|token|auth_?token|refresh_?token|session_?token|master_?key|signing_?key|encryption_?key)"\s*:\s*)"(?:\\.|[^"])*"`)
	kvSecretRe      = regexp.MustCompile(`(?i)\b((?:password|passwd|pwd|secret|api_?key|access_?key|private_?key|client_?secret|token|auth_?token|refresh_?token|session_?token|master_?key|signing_?key|encryption_?key)\s*[:=]\s*)('(?:\\.|[^'])*'|"(?:\\.|[^"])*"|[^\s,;'"}\]]+)`)
	ipv4QuadRe      = regexp.MustCompile(`\d{1,3}(?:\.\d{1,3}){3}`)
	memberNameRe    = regexp.MustCompile(`^[A-Za-z0-9._-]+(?:/[A-Za-z0-9._-]+)*$`)
)

// Section represents a single named diagnostic payload to include in a support bundle.
type Section struct {
	Name    string
	Content []byte
}

// EntryDigest records the sanitized member path, scrubbed byte size, and SHA-256 digest.
type EntryDigest struct {
	Name   string `json:"name"`
	Bytes  int    `json:"bytes"`
	SHA256 string `json:"sha256"`
}

// BundleManifest summarizes every scrubbed entry written to a .tar.gz support bundle.
type BundleManifest struct {
	Entries    []EntryDigest `json:"entries"`
	TotalBytes int64         `json:"totalBytes"`
}

// ScrubSensitiveText redacts passwords, bearer/basic headers, SparkVE svs_/svk_/svm_
// tokens, PEM private keys, SPARKVE_*KEY*/*SECRET*/*TOKEN*/*PASS* environment variables,
// PostgreSQL DSN passwords, and public IPv4 addresses while preserving RFC1918 and
// loopback network topology.
func ScrubSensitiveText(raw string) string {
	out := pemPrivateKeyRe.ReplaceAllString(raw, "[REDACTED_PRIVATE_KEY]")
	out = pemTruncatedRe.ReplaceAllString(out, "[REDACTED_PRIVATE_KEY]")
	out = pgDSNURIRe.ReplaceAllString(out, "${1}[REDACTED]${3}")
	out = bearerHeaderRe.ReplaceAllString(out, "${1}[REDACTED_TOKEN]")
	out = bearerTokenRe.ReplaceAllString(out, "${1}[REDACTED_TOKEN]")
	out = basicHeaderRe.ReplaceAllString(out, "${1}[REDACTED]")
	out = sparkveTokenRe.ReplaceAllString(out, "[REDACTED_TOKEN]")
	out = sparkveEnvKeyRe.ReplaceAllString(out, "${1}[REDACTED]")
	out = jsonSecretRe.ReplaceAllString(out, `${1}"[REDACTED]"`)
	out = kvSecretRe.ReplaceAllString(out, "${1}[REDACTED]")
	out = redactPublicIPv4(out)
	return out
}

func redactPublicIPv4(s string) string {
	matches := ipv4QuadRe.FindAllStringIndex(s, -1)
	if len(matches) == 0 {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	cursor := 0
	for _, m := range matches {
		start, end := m[0], m[1]
		// Skip quads embedded inside longer dot-separated identifiers/OIDs or digit runs.
		if (start > 0 && isDigitOrDot(s[start-1])) || (end < len(s) && isDigitOrDot(s[end])) {
			continue
		}
		candidate := s[start:end]
		addr, err := netip.ParseAddr(candidate)
		if err != nil || !addr.Is4() {
			continue
		}
		if addr.IsLoopback() || addr.IsPrivate() || addr.IsUnspecified() {
			continue
		}
		b.WriteString(s[cursor:start])
		b.WriteString("[REDACTED_IP]")
		cursor = end
	}
	if cursor == 0 {
		return s
	}
	b.WriteString(s[cursor:])
	return b.String()
}

func isDigitOrDot(ch byte) bool {
	return ch == '.' || (ch >= '0' && ch <= '9')
}

// ValidateMemberName rejects empty, absolute, backslash, control-char, duplicate-slash,
// and dot/dot-dot traversal member names to prevent tar-slip extraction vulnerabilities.
func ValidateMemberName(name string) (string, error) {
	if strings.TrimSpace(name) == "" {
		return "", errors.New("support: bundle member name must not be empty")
	}
	if strings.ContainsRune(name, 0) || strings.ContainsAny(name, "\\:") {
		return "", fmt.Errorf("support: invalid characters in bundle member name %q", name)
	}
	if strings.HasPrefix(name, "/") || strings.HasSuffix(name, "/") {
		return "", fmt.Errorf("support: bundle member name must be relative: %q", name)
	}
	if strings.Contains(name, "//") {
		return "", fmt.Errorf("support: bundle member name contains empty path segment: %q", name)
	}
	parts := strings.Split(name, "/")
	for _, seg := range parts {
		if seg == "" || seg == "." || seg == ".." {
			return "", fmt.Errorf("support: path traversal rejected in bundle member name %q", name)
		}
	}
	clean := path.Clean(name)
	if !memberNameRe.MatchString(clean) || strings.HasPrefix(clean, "/") || strings.HasPrefix(clean, "..") {
		return "", fmt.Errorf("support: bundle member name %q contains disallowed characters", name)
	}
	return clean, nil
}

// BuildBundle writes a pure-Go gzipped tar archive (.tar.gz) of redacted sections to w.
// Every member name is strictly validated against absolute and traversal paths, and every
// section payload passes through ScrubSensitiveText before entering the archive.
func BuildBundle(ctx context.Context, w io.Writer, sections []Section) (BundleManifest, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if w == nil {
		return BundleManifest{}, errors.New("support: bundle writer must not be nil")
	}
	if len(sections) > MaxSections {
		return BundleManifest{}, fmt.Errorf("support: section count %d exceeds limit %d", len(sections), MaxSections)
	}

	seen := make(map[string]struct{}, len(sections))
	manifest := BundleManifest{Entries: make([]EntryDigest, 0, len(sections))}
	gzw := gzip.NewWriter(w)
	tw := tar.NewWriter(gzw)
	epoch := time.Unix(0, 0).UTC()

	closeFail := func(cause error) (BundleManifest, error) {
		_ = tw.Close()
		_ = gzw.Close()
		return BundleManifest{}, cause
	}

	for _, sec := range sections {
		if err := ctx.Err(); err != nil {
			return closeFail(err)
		}
		memberName, err := ValidateMemberName(sec.Name)
		if err != nil {
			return closeFail(err)
		}
		if _, dup := seen[memberName]; dup {
			return closeFail(fmt.Errorf("support: duplicate bundle member name %q", memberName))
		}
		seen[memberName] = struct{}{}

		if len(sec.Content) > MaxSectionBytes {
			return closeFail(fmt.Errorf("support: section %q exceeds size limit %d bytes", memberName, MaxSectionBytes))
		}
		scrubbed := []byte(ScrubSensitiveText(string(sec.Content)))
		if manifest.TotalBytes+int64(len(scrubbed)) > MaxBundleBytes {
			return closeFail(fmt.Errorf("support: bundle exceeds max size limit %d bytes", MaxBundleBytes))
		}

		hdr := &tar.Header{
			Name:     memberName,
			Mode:     0o600,
			Size:     int64(len(scrubbed)),
			Typeflag: tar.TypeReg,
			Uid:      0,
			Gid:      0,
			Uname:    "sparkve",
			Gname:    "sparkve",
			ModTime:  epoch,
		}
		if err := tw.WriteHeader(hdr); err != nil {
			return closeFail(fmt.Errorf("support: write tar header %q: %w", memberName, err))
		}
		if _, err := tw.Write(scrubbed); err != nil {
			return closeFail(fmt.Errorf("support: write tar entry %q: %w", memberName, err))
		}

		sum := sha256.Sum256(scrubbed)
		manifest.TotalBytes += int64(len(scrubbed))
		manifest.Entries = append(manifest.Entries, EntryDigest{
			Name:   memberName,
			Bytes:  len(scrubbed),
			SHA256: hex.EncodeToString(sum[:]),
		})
	}

	if err := tw.Close(); err != nil {
		_ = gzw.Close()
		return BundleManifest{}, fmt.Errorf("support: close tar writer: %w", err)
	}
	if err := gzw.Close(); err != nil {
		return BundleManifest{}, fmt.Errorf("support: close gzip writer: %w", err)
	}
	return manifest, nil
}
