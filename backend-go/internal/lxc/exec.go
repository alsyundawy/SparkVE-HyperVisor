// Package lxc — shell-free host LXC container listing probe (LXC-01 / LXC-02).
package lxc

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"os/exec"
	"strings"
	"time"
)

// ContainerStatus describes one real host LXC container returned by `lxc-ls --fancy`.
type ContainerStatus struct {
	Name   string `json:"name"`
	State  string `json:"state"`
	IPv4   string `json:"ipv4,omitempty"`
	Memory string `json:"memory,omitempty"`
}

// ErrLXCUnavailable is returned when lxc-ls is not installed on the current host.
var ErrLXCUnavailable = errors.New("lxc-ls binary not installed on this host")

// ParseLXCLSFancy parses `lxc-ls --fancy --fancy-format name,state,ipv4,memory` output.
func ParseLXCLSFancy(raw []byte) []ContainerStatus {
	out := make([]ContainerStatus, 0)
	scanner := bufio.NewScanner(bytes.NewReader(raw))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "NAME") || strings.HasPrefix(line, "---") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		item := ContainerStatus{Name: fields[0], State: fields[1]}
		if len(fields) >= 3 && fields[2] != "-" {
			item.IPv4 = fields[2]
		}
		if len(fields) >= 4 && fields[3] != "-" {
			item.Memory = fields[3]
		}
		out = append(out, item)
	}
	return out
}

// ListHostContainers runs read-only `lxc-ls` without shell interpolation.
func ListHostContainers(ctx context.Context) ([]ContainerStatus, error) {
	bin, err := exec.LookPath("lxc-ls")
	if err != nil {
		return nil, ErrLXCUnavailable
	}
	cCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	// #nosec G204 -- constant binary looked up in PATH, zero shell, fixed read-only flags.
	out, err := exec.CommandContext(cCtx, bin, "--fancy", "--fancy-format", "name,state,ipv4,memory").Output()
	if err != nil && len(out) == 0 {
		return []ContainerStatus{}, nil
	}
	return ParseLXCLSFancy(out), nil
}
