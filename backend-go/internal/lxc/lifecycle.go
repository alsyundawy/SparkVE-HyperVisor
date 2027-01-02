// Package lxc — argv-only lifecycle command builders for cloning, start/stop, limits, and backup (LXC-02).
package lxc

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
)

var validLXCName = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,62}$`)

// Command represents a shell-free executable invocation for LXC management.
type Command struct {
	Binary string   `json:"binary"`
	Args   []string `json:"args"`
}

// BuildCloneCommand returns an argv-only lxc-copy command supporting full or snapshot/linked clone.
func BuildCloneCommand(source string, dest string, linked bool) (Command, error) {
	if !validLXCName.MatchString(source) || !validLXCName.MatchString(dest) {
		return Command{}, errors.New("invalid lxc container name")
	}
	if source == dest {
		return Command{}, errors.New("source and destination container names must differ")
	}
	args := []string{"-n", source, "-N", dest}
	if linked {
		args = append(args, "-s")
	}
	return Command{Binary: "lxc-copy", Args: args}, nil
}

// BuildLifecycleCommand builds validated lxc-start / lxc-stop / lxc-destroy invocations.
func BuildLifecycleCommand(action string, name string) (Command, error) {
	if !validLXCName.MatchString(name) {
		return Command{}, errors.New("invalid lxc container name")
	}
	switch strings.ToLower(strings.TrimSpace(action)) {
	case "start":
		return Command{Binary: "lxc-start", Args: []string{"-n", name, "-d"}}, nil
	case "stop":
		return Command{Binary: "lxc-stop", Args: []string{"-n", name, "-t", "30"}}, nil
	case "destroy":
		return Command{Binary: "lxc-destroy", Args: []string{"-n", name}}, nil
	case "info":
		return Command{Binary: "lxc-info", Args: []string{"-n", name}}, nil
	default:
		return Command{}, errors.New("unsupported lxc action")
	}
}

// FormatCgroupLimits renders cgroups v2 CPU/memory ceiling entries for an isolated LXC config.
func FormatCgroupLimits(memoryMB int, cpuCores int) (string, error) {
	if memoryMB < 64 || memoryMB > 1_048_576 {
		return "", errors.New("memoryMB out of bounds (64..1048576)")
	}
	if cpuCores < 1 || cpuCores > 256 {
		return "", errors.New("cpuCores out of bounds (1..256)")
	}
	quotaUs := cpuCores * 100_000
	return fmt.Sprintf("lxc.cgroup2.memory.max = %dM\nlxc.cgroup2.cpu.max = %d 100000\n", memoryMB, quotaUs), nil
}
