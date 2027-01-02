// Package upgrade — read-only Debian apt-get simulation probe (UPD-01).
package upgrade

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"os/exec"
	"strings"
	"time"
)

// PendingPackage describes one real upgradable Debian package reported by `apt-get --just-print upgrade`.
type PendingPackage struct {
	Name       string `json:"name"`
	CurrentVer string `json:"currentVersion,omitempty"`
	TargetVer  string `json:"targetVersion"`
	Archive    string `json:"archive,omitempty"`
}

// ErrAPTUnavailable is returned when apt-get is absent on the current host.
var ErrAPTUnavailable = errors.New("apt-get binary not available on this host")

// ParseAptSimulatedOutput parses `Inst <pkg> [<old>] (<new> <archive>)` lines strictly read-only.
func ParseAptSimulatedOutput(raw []byte) []PendingPackage {
	out := make([]PendingPackage, 0)
	scanner := bufio.NewScanner(bytes.NewReader(raw))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if !strings.HasPrefix(line, "Inst ") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 3 {
			continue
		}
		pkg := PendingPackage{Name: fields[1]}
		rest := strings.Join(fields[2:], " ")
		if strings.HasPrefix(rest, "[") {
			if end := strings.Index(rest, "]"); end > 1 {
				pkg.CurrentVer = rest[1:end]
				rest = strings.TrimSpace(rest[end+1:])
			}
		}
		if strings.HasPrefix(rest, "(") {
			if end := strings.Index(rest, ")"); end > 1 {
				inner := strings.Fields(rest[1:end])
				if len(inner) >= 1 {
					pkg.TargetVer = inner[0]
				}
				if len(inner) >= 2 {
					pkg.Archive = strings.Join(inner[1:], " ")
				}
			}
		}
		if pkg.TargetVer != "" {
			out = append(out, pkg)
		}
	}
	return out
}

// ProbePendingPackages executes read-only `apt-get --just-print --quiet upgrade` without installing packages.
func ProbePendingPackages(ctx context.Context) ([]PendingPackage, error) {
	bin, err := exec.LookPath("apt-get")
	if err != nil {
		return nil, ErrAPTUnavailable
	}
	cCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	// #nosec G204 -- constant read-only apt-get simulation flags, zero shell, no package installation.
	out, _ := exec.CommandContext(cCtx, bin, "--just-print", "--quiet", "upgrade").Output()
	return ParseAptSimulatedOutput(out), nil
}
