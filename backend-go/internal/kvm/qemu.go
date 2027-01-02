// Package kvm builds validated QEMU command-line arguments for KVM guests.
package kvm

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/sparkve/sparkved/internal/bootsplash"
	"github.com/sparkve/sparkved/internal/models"
)

var (
	safeIDPattern   = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{0,61}[a-zA-Z0-9]?$`)
	safeNamePattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9.-]{0,61}[a-zA-Z0-9]?$`)
	safeMACPattern  = regexp.MustCompile(`^([0-9A-Fa-f]{2}:){5}[0-9A-Fa-f]{2}$`)
	allowedDiskFmts = map[string]bool{"qcow2": true, "raw": true, "rbd": true}
)

// QEMUOptions controls hypervisor hardware profiles (A-L) and security flags
// (e.g. CVE-2026-137688 vhost-net mitigation).
type QEMUOptions struct {
	DisableVhostNet bool
	DisableBalloon  bool   // Disable virtio-balloon-pci (recommended for SQL/AD/DB Profiles D/E/I/K)
	SecureBoot      bool   // Use OVMF_CODE_4M.secboot.fd + smm=on
	DiskBus         string // virtio (default), virtio-scsi, sata, ide, scsi
	Multiqueue      int    // Optional NIC queues (0 = single queue, 1..16 = mq=on)
	USBTablet       bool   // Attach usb-tablet for smooth pointer tracking
	ISOFile         string // Optional basename ISO file under /var/lib/sparkve/iso/
	BootSplashFile  string // Optional absolute .bmp path passed via SeaBIOS -fw_cfg
}

var (
	allowedDiskBuses = map[string]bool{"": true, "virtio": true, "virtio-scsi": true, "sata": true, "ide": true, "scsi": true}
	safeISOFile      = regexp.MustCompile(`(?i)^[a-zA-Z0-9][a-zA-Z0-9._-]{2,118}\.iso$`)
)

// BuildQEMUArgs constructs a strict argv slice for qemu-system-x86_64 without invoking any shell.
func BuildQEMUArgs(vm models.VMInstance) ([]string, error) {
	return BuildQEMUArgsWithOptions(vm, QEMUOptions{})
}

// BuildQEMUArgsWithOptions constructs a strict argv slice with explicit hypervisor hardening options.
// Setting DisableVhostNet removes vhost=on to mitigate vhost-net UAF exposure (CVE-2026-137688) for
// untrusted guests until host QEMU binaries are patched and VMs undergo a cold stop/start cycle.
func BuildQEMUArgsWithOptions(vm models.VMInstance, opts QEMUOptions) ([]string, error) {
	if !safeIDPattern.MatchString(vm.ID) || strings.Contains(vm.ID, "..") {
		return nil, fmt.Errorf("invalid vm identifier")
	}
	if !safeNamePattern.MatchString(vm.Name) || strings.Contains(vm.Name, "..") {
		return nil, fmt.Errorf("invalid vm name")
	}
	if !safeMACPattern.MatchString(vm.MACAddress) {
		return nil, fmt.Errorf("invalid mac address format")
	}
	if !allowedDiskFmts[vm.DiskFormat] {
		return nil, fmt.Errorf("unsupported disk format: %s", vm.DiskFormat)
	}
	if vm.VMID < 1 || vm.VMID > 999999999 {
		return nil, fmt.Errorf("vmid out of valid range")
	}
	if vm.VLAN < 0 || vm.VLAN > 4094 {
		return nil, fmt.Errorf("vlan out of valid range")
	}
	if vm.VCPUs < 1 || vm.VCPUs > 256 || vm.MemoryGB < 1 || vm.MemoryGB > 2048 {
		return nil, fmt.Errorf("resource allocation out of safe bounds")
	}

	if !allowedDiskBuses[opts.DiskBus] {
		return nil, fmt.Errorf("unsupported disk bus: %s", opts.DiskBus)
	}
	if opts.Multiqueue < 0 || opts.Multiqueue > 16 {
		return nil, fmt.Errorf("multiqueue count out of safe bounds (0..16)")
	}
	if opts.ISOFile != "" && (!safeISOFile.MatchString(opts.ISOFile) || strings.Contains(opts.ISOFile, "..")) {
		return nil, fmt.Errorf("invalid ISO filename")
	}

	cpuArg := "host"
	if strings.HasPrefix(strings.ToLower(strings.TrimSpace(vm.OSType)), "windows") {
		cpuArg = "host,hv_relaxed,hv_spinlocks=0x1fff,hv_vapic,hv_time,hv_synic,hv_stimer,hv_vpindex"
	}

	diskBus := opts.DiskBus
	if diskBus == "" {
		diskBus = "virtio"
	}
	var driveArg string
	driveFile := fmt.Sprintf("format=%s,file=/var/lib/sparkve/images/%s.%s", vm.DiskFormat, vm.ID, vm.DiskFormat)
	if vm.DiskFormat == "rbd" {
		if !safeIDPattern.MatchString(vm.StoragePool) || strings.Contains(vm.StoragePool, "..") {
			return nil, fmt.Errorf("invalid rbd storage pool name")
		}
		driveFile = fmt.Sprintf("format=raw,file=rbd:%s/%s", vm.StoragePool, vm.ID)
	}
	switch diskBus {
	case "virtio-scsi":
		driveArg = "if=none,id=drive0,cache=none,aio=io_uring,discard=unmap," + driveFile
	case "sata", "ide", "scsi":
		driveArg = fmt.Sprintf("if=%s,cache=none,aio=io_uring,%s", diskBus, driveFile)
	default:
		driveArg = "if=virtio,cache=none,aio=io_uring," + driveFile
	}

	netdevArg := fmt.Sprintf("tap,id=net0,ifname=tap%di0,script=no,downscript=no", vm.VMID)
	if !opts.DisableVhostNet {
		netdevArg += ",vhost=on"
	}
	nicDevice := fmt.Sprintf("virtio-net-pci,netdev=net0,mac=%s", vm.MACAddress)
	if opts.Multiqueue > 0 {
		netdevArg += ",queues=" + strconv.Itoa(opts.Multiqueue)
		vectors := opts.Multiqueue*2 + 2
		nicDevice += fmt.Sprintf(",mq=on,vectors=%d", vectors)
	}

	machineArg := "type=q35,accel=kvm,kernel-irqchip=on"
	if opts.SecureBoot {
		machineArg += ",smm=on"
	}

	args := []string{
		"-name", vm.Name,
		"-machine", machineArg,
		"-smbios", "type=1,manufacturer=SparkVE-HyperVisor,product=SparkVE-KVM",
		"-cpu", cpuArg,
		"-smp", strconv.Itoa(vm.VCPUs),
		"-m", strconv.Itoa(vm.MemoryGB * 1024),
		"-enable-kvm",
		"-qmp", fmt.Sprintf("unix:/run/sparkve/qmp/%s.sock,server=on,wait=off", vm.ID),
		"-drive", driveArg,
		"-netdev", netdevArg,
		"-device", nicDevice,
		"-device", "virtio-rng-pci",
	}
	if diskBus == "virtio-scsi" {
		args = append(args,
			"-device", "virtio-scsi-pci,id=scsi0",
			"-device", "scsi-hd,bus=scsi0.0,drive=drive0",
		)
	}
	if !opts.DisableBalloon {
		args = append(args, "-device", "virtio-balloon-pci")
	}
	if opts.USBTablet {
		args = append(args, "-device", "qemu-xhci", "-device", "usb-tablet")
	}

	if vm.TPM2Enabled {
		args = append(args,
			"-chardev", fmt.Sprintf("socket,id=chrtpm,path=/run/sparkve/tpm/%s.sock", vm.ID),
			"-tpmdev", "emulator,id=tpm0,chardev=chrtpm",
			"-device", "tpm-tis,tpmdev=tpm0",
		)
	}
	if vm.UEFI {
		ovmfCode := "/usr/share/OVMF/OVMF_CODE_4M.fd"
		if opts.SecureBoot {
			ovmfCode = "/usr/share/OVMF/OVMF_CODE_4M.secboot.fd"
		}
		args = append(args,
			"-drive", "if=pflash,format=raw,readonly=on,file="+ovmfCode,
			"-drive", fmt.Sprintf("if=pflash,format=raw,file=/var/lib/sparkve/nvram/%s_VARS.fd", vm.ID),
		)
	}
	if opts.ISOFile != "" {
		args = append(args, "-drive", fmt.Sprintf("file=/var/lib/sparkve/iso/%s,media=cdrom,readonly=on", opts.ISOFile))
	}
	if vm.CloudInit {
		args = append(args, "-drive", fmt.Sprintf("file=/var/lib/sparkve/cloudinit/%s-seed.iso,media=cdrom,readonly=on", vm.ID))
	}
	if trimmedSplash := strings.TrimSpace(opts.BootSplashFile); trimmedSplash != "" {
		fwArgs, err := bootsplash.FWCfgArgs(trimmedSplash, bootsplash.DefaultWaitMs)
		if err != nil {
			return nil, fmt.Errorf("invalid bootsplash file: %w", err)
		}
		args = append(args, fwArgs...)
	}
	return args, nil
}
