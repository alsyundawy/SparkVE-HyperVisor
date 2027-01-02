//go:build !linux

// Package kvm provides an honest non-Linux stub for /dev/kvm capability probing.
package kvm

import (
	"fmt"
	"runtime"
	"strings"
)

// DefaultKVMDevice is the canonical Linux KVM character device path.
const DefaultKVMDevice = "/dev/kvm"

// Capabilities reports host KVM availability and kernel extension flags.
type Capabilities struct {
	Available  bool   `json:"available"`
	APIVersion int    `json:"apiVersion"`
	DevicePath string `json:"devicePath"`
	Arch       string `json:"arch"`
	VirtFlag   string `json:"virtFlag,omitempty"`
	Nested     bool   `json:"nested,omitempty"`
	HasIRQChip bool   `json:"hasIrqChip,omitempty"`
	NrVCPUs    int    `json:"nrVcpus,omitempty"`
	MaxVCPUs   int    `json:"maxVcpus,omitempty"`
	Reason     string `json:"reason,omitempty"`
}

// ProbeCapabilities returns Available=false on non-Linux hosts without panicking.
func ProbeCapabilities(devPath string) Capabilities {
	target := strings.TrimSpace(devPath)
	if target == "" {
		target = DefaultKVMDevice
	}
	return Capabilities{
		Available:  false,
		APIVersion: 0,
		DevicePath: target,
		Arch:       runtime.GOARCH,
		Reason:     fmt.Sprintf("KVM ioctl probe requires Linux (current OS: %s)", runtime.GOOS),
	}
}
