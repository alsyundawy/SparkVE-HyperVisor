// Package lxc validates and renders separate LXC / cgroups v2 container configs (ADR-005).
// Containers are never emulated via QEMU/KVM.
package lxc

import (
	"fmt"
	"regexp"
	"strings"
)

var (
	safeContainerName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{1,61}$`)
	safeBridgeName    = regexp.MustCompile(`^(vmbr|br|lxcbr)[0-9]{1,4}$`)
)

// Spec defines an unprivileged, AppArmor-confined Debian 13 LXC container.
type Spec struct {
	Name         string
	RootFS       string
	Bridge       string
	MemoryMB     int
	CPUShares    int
	Unprivileged bool
	AppArmorProf string
}

// Validate enforces container safety invariants prior to writing /var/lib/lxc/<name>/config.
func (s Spec) Validate() error {
	if !safeContainerName.MatchString(s.Name) || strings.Contains(s.Name, "..") {
		return fmt.Errorf("invalid container name")
	}
	if !strings.HasPrefix(s.RootFS, "/var/lib/lxc/") || strings.Contains(s.RootFS, "..") || strings.ContainsAny(s.RootFS, "\x00\r\n") {
		return fmt.Errorf("rootfs must stay confined inside /var/lib/lxc/")
	}
	if !safeBridgeName.MatchString(s.Bridge) {
		return fmt.Errorf("invalid bridge interface name")
	}
	if s.MemoryMB < 64 || s.MemoryMB > 1048576 {
		return fmt.Errorf("memory limit out of safe bounds (64..1048576 MiB)")
	}
	if s.CPUShares < 1 || s.CPUShares > 10000 {
		return fmt.Errorf("cpu weight out of cgroups v2 bounds (1..10000)")
	}
	return nil
}

// RenderConfig generates a strict cgroups v2 LXC config without shell interpolation.
func RenderConfig(s Spec) (string, error) {
	if err := s.Validate(); err != nil {
		return "", err
	}
	profile := strings.TrimSpace(s.AppArmorProf)
	if profile == "" {
		profile = "generated"
	}
	if strings.ContainsAny(profile, "\r\n") {
		return "", fmt.Errorf("invalid apparmor profile")
	}
	var b strings.Builder
	fmt.Fprintf(&b, "lxc.uts.name = %s\n", s.Name)
	fmt.Fprintf(&b, "lxc.rootfs.path = dir:%s\n", s.RootFS)
	fmt.Fprintf(&b, "lxc.cgroup2.memory.max = %dM\n", s.MemoryMB)
	fmt.Fprintf(&b, "lxc.cgroup2.cpu.weight = %d\n", s.CPUShares)
	fmt.Fprintf(&b, "lxc.net.0.type = veth\n")
	fmt.Fprintf(&b, "lxc.net.0.link = %s\n", s.Bridge)
	fmt.Fprintf(&b, "lxc.net.0.flags = up\n")
	fmt.Fprintf(&b, "lxc.apparmor.profile = %s\n", profile)
	if s.Unprivileged {
		fmt.Fprintf(&b, "lxc.idmap = u 0 100000 65536\n")
		fmt.Fprintf(&b, "lxc.idmap = g 0 100000 65536\n")
	}
	return b.String(), nil
}
