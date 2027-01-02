//go:build linux

// Package kvm probes host /dev/kvm virtualization capabilities via Linux ioctls without cgo.
package kvm

import (
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
)

const (
	// DefaultKVMDevice is the canonical Linux KVM character device path.
	DefaultKVMDevice = "/dev/kvm"

	// Linux KVM UAPI ioctl request codes (include/uapi/linux/kvm.h, KVMIO = 0xAE).
	kvmGetAPIVersionIoctl = 0xAE00 // _IO(0xAE, 0x00)
	kvmCheckExtension     = 0xAE03 // _IO(0xAE, 0x03)

	// Stable KVM API version mandated by Linux kernel documentation.
	expectedKVMAPIVersion = 12

	// Verified Linux KVM capability constants (include/uapi/linux/kvm.h).
	kvmCapIRQChip  = 0
	kvmCapNrVCPUs  = 9
	kvmCapMaxVCPUs = 66

	maxCPUInfoBytes = 1 << 20 // 1 MiB cap for /proc/cpuinfo inspection
)

// Capabilities reports host KVM availability and kernel extension flags.
// Cleanly adapted from pure-Go /dev/kvm ioctl probing concepts (zero cgo).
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

// ProbeCapabilities opens devPath (defaulting to /dev/kvm) read-only and invokes the safe
// KVM_GET_API_VERSION (0xAE00) and KVM_CHECK_EXTENSION (0xAE03) ioctls. Never panics on
// non-KVM hosts or missing devices.
func ProbeCapabilities(devPath string) Capabilities {
	target := strings.TrimSpace(devPath)
	if target == "" {
		target = DefaultKVMDevice
	}
	caps := Capabilities{
		DevicePath: target,
		Arch:       runtime.GOARCH,
	}
	caps.VirtFlag, caps.Nested = probeCPUInfoVirtFlags("/proc/cpuinfo")

	if strings.ContainsAny(target, "\x00\r\n") || strings.Contains(target, "..") {
		caps.Reason = "invalid KVM device path"
		return caps
	}
	cleanPath := filepath.Clean(target)
	if !filepath.IsAbs(cleanPath) || cleanPath == "/" {
		caps.Reason = "KVM device path must be an absolute device path"
		return caps
	}
	caps.DevicePath = cleanPath

	// #nosec G304 -- cleanPath is validated as an absolute path opened read-only for KVM ioctl probing.
	f, err := os.OpenFile(cleanPath, os.O_RDONLY, 0)
	if err != nil {
		switch {
		case errors.Is(err, os.ErrNotExist):
			if caps.VirtFlag == "" && (runtime.GOARCH == "amd64" || runtime.GOARCH == "386") {
				caps.Reason = fmt.Sprintf("%s not found (no vmx/svm CPU flag detected in /proc/cpuinfo)", cleanPath)
			} else {
				caps.Reason = fmt.Sprintf("%s not found (load kvm module or enable VT-x/AMD-V)", cleanPath)
			}
		case errors.Is(err, os.ErrPermission):
			caps.Reason = fmt.Sprintf("permission denied opening %s (ensure kvm group access)", cleanPath)
		default:
			caps.Reason = fmt.Sprintf("open %s failed: %v", cleanPath, err)
		}
		return caps
	}
	defer func() { _ = f.Close() }()

	if st, statErr := f.Stat(); statErr == nil && st.IsDir() {
		caps.Reason = fmt.Sprintf("%s is a directory, not a KVM device", cleanPath)
		return caps
	}

	rawVer, errno := kvmIoctl(f, kvmGetAPIVersionIoctl, 0)
	if errno != 0 {
		caps.Reason = fmt.Sprintf("KVM_GET_API_VERSION ioctl failed on %s: %v", cleanPath, errno)
		return caps
	}
	if rawVer > math.MaxInt32 {
		caps.Reason = fmt.Sprintf("KVM_GET_API_VERSION returned out-of-range value on %s", cleanPath)
		return caps
	}
	caps.APIVersion = int(rawVer) // #nosec G115 -- guarded by rawVer <= math.MaxInt32 above.
	if caps.APIVersion != expectedKVMAPIVersion {
		caps.Reason = fmt.Sprintf("unsupported KVM API version %d (expected %d)", caps.APIVersion, expectedKVMAPIVersion)
		return caps
	}

	if v, e := kvmIoctl(f, kvmCheckExtension, kvmCapIRQChip); e == 0 && v > 0 {
		caps.HasIRQChip = true
	}
	if v, e := kvmIoctl(f, kvmCheckExtension, kvmCapNrVCPUs); e == 0 && v <= math.MaxInt32 {
		caps.NrVCPUs = int(v) // #nosec G115 -- guarded by v <= math.MaxInt32.
	}
	if v, e := kvmIoctl(f, kvmCheckExtension, kvmCapMaxVCPUs); e == 0 && v <= math.MaxInt32 {
		caps.MaxVCPUs = int(v) // #nosec G115 -- guarded by v <= math.MaxInt32.
	}
	caps.Available = true
	return caps
}

func kvmIoctl(f *os.File, req, arg uintptr) (uintptr, syscall.Errno) {
	r1, _, errno := syscall.Syscall(syscall.SYS_IOCTL, f.Fd(), req, arg)
	runtime.KeepAlive(f)
	return r1, errno
}

func probeCPUInfoVirtFlags(path string) (virtFlag string, nested bool) {
	// #nosec G304 -- constant /proc/cpuinfo path passed by ProbeCapabilities.
	f, err := os.Open(path)
	if err != nil {
		return "", false
	}
	defer func() { _ = f.Close() }()

	raw, err := io.ReadAll(io.LimitReader(f, maxCPUInfoBytes))
	if err != nil {
		return "", false
	}
	for _, line := range strings.Split(string(raw), "\n") {
		key, val, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		if strings.TrimSpace(key) != "flags" {
			continue
		}
		for _, flag := range strings.Fields(val) {
			switch flag {
			case "vmx":
				if virtFlag == "" {
					virtFlag = "vmx"
				}
			case "svm":
				if virtFlag == "" {
					virtFlag = "svm"
				}
			case "hypervisor":
				nested = true
			}
		}
		if virtFlag != "" {
			break
		}
	}
	return virtFlag, nested
}
