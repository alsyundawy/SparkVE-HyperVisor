// Package main — sparkve-cli support-bundle subcommand reusing internal/support.BuildBundle.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/sparkve/sparkved/internal/support"
)

const maxDiagnosticReadBytes = 64 << 10 // 64 KiB cap per host metadata file.

var allowlistedEnvKeys = []string{
	"SPARKVE_MODE",
	"SPARKVE_ENV",
	"SPARKVE_URL",
	"SPARKVE_LISTEN_ADDR",
	"SPARKVE_STATE_DIR",
	"SPARKVE_TLS_ENABLED",
	"SPARKVE_DISABLE_VHOST_NET",
	"NODE_ENV",
}

var presenceOnlyEnvKeys = []string{
	"SPARKVE_TOKEN",
	"SPARKVE_CA_FILE",
	"SPARKVE_DATABASE_URL",
	"SPARKVE_STATE_HMAC_KEY",
	"SPARKVE_SECRETS_KEY",
	"SPARKVE_ADMIN_PASSWORD",
	"SPARKVE_ETCD_ENDPOINTS",
}

type supportBundleResult struct {
	Out      string                 `json:"out"`
	Manifest support.BundleManifest `json:"manifest"`
}

func runSupportBundle(args []string, getenv func(string) string, rawDefault bool, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("support-bundle", flag.ContinueOnError)
	fs.SetOutput(stderr)

	var outPath string
	var rawFlag bool
	fs.StringVar(&outPath, "out", "", "output path for redacted .tar.gz support bundle")
	fs.BoolVar(&rawFlag, "raw", false, "compact JSON manifest output")

	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() != 0 {
		_, _ = fmt.Fprintln(stderr, "usage: sparkve-cli support-bundle --out <path.tar.gz> [--raw]")
		return 2
	}

	parentDir, baseName, err := validateBundleOutPath(outPath)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "error: %v\n", err)
		return 2
	}

	sections := collectSupportSections(getenv)
	manifest, err := writeSupportBundleAtomic(context.Background(), parentDir, baseName, sections)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "error: failed to build support bundle: %v\n", err)
		return 1
	}

	res := supportBundleResult{
		Out:      filepath.Join(parentDir, baseName),
		Manifest: manifest,
	}
	payload, err := json.Marshal(res)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "error: failed to encode manifest: %v\n", err)
		return 1
	}
	if err := formatOutput(stdout, payload, rawDefault || rawFlag); err != nil {
		_, _ = fmt.Fprintf(stderr, "error: failed to format output: %v\n", err)
		return 1
	}
	return 0
}

func validateBundleOutPath(raw string) (string, string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", "", errors.New("--out path is required (usage: sparkve-cli support-bundle --out <path.tar.gz>)")
	}
	if strings.ContainsRune(trimmed, 0) {
		return "", "", errors.New("--out path must not contain NUL bytes")
	}
	if strings.HasSuffix(trimmed, string(os.PathSeparator)) || strings.HasSuffix(trimmed, "/") {
		return "", "", errors.New("--out path must refer to a file, not a directory")
	}
	absPath, err := filepath.Abs(filepath.Clean(trimmed))
	if err != nil {
		return "", "", fmt.Errorf("resolve --out path: %w", err)
	}
	if info, statErr := os.Stat(absPath); statErr == nil && info.IsDir() {
		return "", "", errors.New("--out path points to an existing directory")
	}
	parentDir := filepath.Dir(absPath)
	baseName := filepath.Base(absPath)
	if baseName == "" || baseName == "." || baseName == ".." || baseName == string(os.PathSeparator) {
		return "", "", errors.New("--out path must include a valid file name")
	}
	parentInfo, err := os.Stat(parentDir)
	if err != nil {
		return "", "", fmt.Errorf("output directory %q is not accessible: %w", parentDir, err)
	}
	if !parentInfo.IsDir() {
		return "", "", fmt.Errorf("output parent %q is not a directory", parentDir)
	}
	return parentDir, baseName, nil
}

func writeSupportBundleAtomic(ctx context.Context, parentDir, baseName string, sections []support.Section) (support.BundleManifest, error) {
	root, err := os.OpenRoot(parentDir)
	if err != nil {
		return support.BundleManifest{}, fmt.Errorf("open output root: %w", err)
	}
	defer func() { _ = root.Close() }()

	tmpFile, err := os.CreateTemp(parentDir, ".sparkve-support-*.tmp")
	if err != nil {
		return support.BundleManifest{}, fmt.Errorf("create temp bundle file: %w", err)
	}
	tmpName := filepath.Base(tmpFile.Name())
	committed := false
	closed := false
	defer func() {
		if !closed {
			_ = tmpFile.Close()
		}
		if !committed {
			_ = root.Remove(tmpName)
		}
	}()

	if err := tmpFile.Chmod(0o600); err != nil {
		return support.BundleManifest{}, fmt.Errorf("chmod temp bundle: %w", err)
	}
	manifest, err := support.BuildBundle(ctx, tmpFile, sections)
	if err != nil {
		return support.BundleManifest{}, err
	}
	if err := tmpFile.Sync(); err != nil {
		return support.BundleManifest{}, fmt.Errorf("sync temp bundle: %w", err)
	}
	closed = true
	if err := tmpFile.Close(); err != nil {
		return support.BundleManifest{}, fmt.Errorf("close temp bundle: %w", err)
	}
	if err := root.Rename(tmpName, baseName); err != nil {
		return support.BundleManifest{}, fmt.Errorf("commit bundle file: %w", err)
	}
	committed = true

	if d, openErr := root.Open("."); openErr == nil {
		syncErr := d.Sync()
		closeErr := d.Close()
		if syncErr != nil {
			return manifest, fmt.Errorf("sync output directory: %w", syncErr)
		}
		if closeErr != nil {
			return manifest, fmt.Errorf("close output directory: %w", closeErr)
		}
	}
	return manifest, nil
}

func collectSupportSections(getenv func(string) string) []support.Section {
	if getenv == nil {
		getenv = func(string) string { return "" }
	}
	hostname, err := os.Hostname()
	if err != nil {
		hostname = "unknown"
	}

	meta := map[string]any{
		"cliVersion":  cliVersion,
		"goVersion":   runtime.Version(),
		"goos":        runtime.GOOS,
		"goarch":      runtime.GOARCH,
		"hostname":    hostname,
		"collectedAt": time.Now().UTC().Format(time.RFC3339),
		"format":      "tar.gz",
	}
	metaBytes, _ := json.MarshalIndent(meta, "", "  ")
	metaBytes = append(metaBytes, '\n')

	var envBuf strings.Builder
	envBuf.WriteString("# Allowlisted non-secret configuration\n")
	for _, k := range allowlistedEnvKeys {
		v := strings.TrimSpace(getenv(k))
		if v == "" {
			_, _ = fmt.Fprintf(&envBuf, "%s=<unset>\n", k)
		} else {
			_, _ = fmt.Fprintf(&envBuf, "%s=%s\n", k, v)
		}
	}
	envBuf.WriteString("\n# Sensitive variable presence only (values never collected)\n")
	for _, k := range presenceOnlyEnvKeys {
		isSet := strings.TrimSpace(getenv(k)) != ""
		_, _ = fmt.Fprintf(&envBuf, "%s present=%t\n", k, isSet)
	}

	policy := strings.Join([]string{
		"SparkVE Diagnostic Support Bundle Redaction Policy",
		"Engine: internal/support.BuildBundle (pure Go tar.gz)",
		"All entries pass through support.ScrubSensitiveText before archiving:",
		"- PEM private keys and truncated key blocks",
		"- PostgreSQL DSN passwords",
		"- HTTP Authorization Bearer/Basic headers and SparkVE svs_/svk_/svm_ tokens",
		"- SPARKVE_*KEY*/*SECRET*/*TOKEN*/*PASS* environment variables",
		"- JSON and key=value secret fields",
		"- Public IPv4 addresses (RFC1918 and loopback addresses preserved)",
		"Archive member paths are validated against tar-slip traversal and written with mode 0600.",
		"",
	}, "\n")

	return []support.Section{
		{Name: "meta/cli.json", Content: metaBytes},
		{Name: "meta/env-flags.txt", Content: []byte(envBuf.String())},
		{Name: "meta/redaction-policy.txt", Content: []byte(policy)},
		{Name: "system/host.txt", Content: []byte(collectHostSnapshot(hostname))},
		{Name: "system/network-interfaces.txt", Content: []byte(collectNetworkSnapshot())},
	}
}

func collectHostSnapshot(hostname string) string {
	var b strings.Builder
	_, _ = fmt.Fprintf(&b, "hostname=%s\n", hostname)
	_, _ = fmt.Fprintf(&b, "os=%s arch=%s cpus=%d\n", runtime.GOOS, runtime.GOARCH, runtime.NumCPU())

	appendRootSnapshot(&b, "/etc", "os-release")
	appendRootSnapshot(&b, "/proc", "version")
	appendRootSnapshot(&b, "/proc", "uptime")
	appendRootSnapshot(&b, "/proc", "loadavg")
	return b.String()
}

func appendRootSnapshot(b *strings.Builder, rootDir, name string) {
	_, _ = fmt.Fprintf(b, "\n--- %s/%s ---\n", rootDir, name)
	root, err := os.OpenRoot(rootDir)
	if err != nil {
		b.WriteString("unavailable\n")
		return
	}
	defer func() { _ = root.Close() }()

	f, err := root.Open(name)
	if err != nil {
		b.WriteString("unavailable\n")
		return
	}
	defer func() { _ = f.Close() }()

	data, err := io.ReadAll(io.LimitReader(f, maxDiagnosticReadBytes))
	if err != nil {
		b.WriteString("unreadable\n")
		return
	}
	b.Write(data)
	if len(data) > 0 && data[len(data)-1] != '\n' {
		b.WriteByte('\n')
	}
}

func collectNetworkSnapshot() string {
	ifaces, err := net.Interfaces()
	if err != nil {
		return fmt.Sprintf("interfaces unavailable: %v\n", err)
	}
	sort.Slice(ifaces, func(i, j int) bool {
		return ifaces[i].Name < ifaces[j].Name
	})

	var b strings.Builder
	for _, iface := range ifaces {
		_, _ = fmt.Fprintf(&b, "%s mtu=%d flags=%q\n", iface.Name, iface.MTU, iface.Flags.String())
		addrs, addrErr := iface.Addrs()
		if addrErr != nil {
			_, _ = fmt.Fprintf(&b, "  addr-error=%v\n", addrErr)
			continue
		}
		for _, addr := range addrs {
			_, _ = fmt.Fprintf(&b, "  addr=%s\n", addr.String())
		}
	}
	return b.String()
}
