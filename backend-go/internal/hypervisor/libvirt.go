// Package hypervisor abstracts real KVM/QEMU/libvirt domain lifecycle operations.
package hypervisor

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	libvirt "github.com/digitalocean/go-libvirt"
	"github.com/digitalocean/go-libvirt/socket/dialers"
	"github.com/sparkve/sparkved/internal/bootsplash"
	"github.com/sparkve/sparkved/internal/models"
)

const (
	// DefaultLibvirtSocket is the standard Debian 13 libvirtd read-write Unix socket.
	DefaultLibvirtSocket = "/var/run/libvirt/libvirt-sock"
	ovmfCodePath         = "/usr/share/OVMF/OVMF_CODE_4M.fd"
	ovmfVarsTemplatePath = "/usr/share/OVMF/OVMF_VARS_4M.fd"
	swtpmPath            = "/usr/bin/swtpm"
)

var (
	safeDomainNameRe = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,62}$`)
	safeSnapNameRe   = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,62}$`)
	safeBridgeNameRe = regexp.MustCompile(`^[a-zA-Z0-9._-]{1,15}$`)
	safeMACRe        = regexp.MustCompile(`^([0-9A-Fa-f]{2}:){5}[0-9A-Fa-f]{2}$`)
)

// LibvirtOptions configures pure-Go RPC connections to libvirtd (zero CGO).
type LibvirtOptions struct {
	SocketPath      string
	Timeout         time.Duration
	DisableVhostNet bool
}

// LibvirtDriver talks directly to libvirtd over Unix socket using digitalocean/go-libvirt.
// All state is read from and mutated against the real host hypervisor — zero simulation.
type LibvirtDriver struct {
	mu              sync.Mutex
	socketPath      string
	timeout         time.Duration
	disableVhostNet bool
	conn            *libvirt.Libvirt
}

// NewLibvirtDriver connects to libvirtd via Unix socket and verifies the QEMU driver URI.
func NewLibvirtDriver(opts LibvirtOptions) (*LibvirtDriver, error) {
	sock := strings.TrimSpace(opts.SocketPath)
	if sock == "" {
		sock = DefaultLibvirtSocket
	}
	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = 5 * time.Second
	}
	d := &LibvirtDriver{
		socketPath:      sock,
		timeout:         timeout,
		disableVhostNet: opts.DisableVhostNet,
	}
	if err := d.ensureConnectedLocked(); err != nil {
		return nil, err
	}
	return d, nil
}

func (d *LibvirtDriver) ensureConnectedLocked() error {
	if d.conn != nil && d.conn.IsConnected() {
		return nil
	}
	dialer := dialers.NewLocal(
		dialers.WithSocket(d.socketPath),
		dialers.WithLocalTimeout(d.timeout),
	)
	l := libvirt.NewWithDialer(dialer)
	if err := l.ConnectToURI(libvirt.QEMUSystem); err != nil {
		return fmt.Errorf("libvirt connect %s: %w", d.socketPath, err)
	}
	d.conn = l
	return nil
}

// Close cleanly disconnects the libvirt RPC socket.
func (d *LibvirtDriver) Close() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.conn == nil {
		return nil
	}
	err := d.conn.ConnectClose()
	d.conn = nil
	return err
}

// Capabilities queries live libvirt, QEMU, KVM, OVMF, and swtpm capabilities.
func (d *LibvirtDriver) Capabilities(_ context.Context) (Capabilities, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if err := d.ensureConnectedLocked(); err != nil {
		return Capabilities{Reason: err.Error()}, err
	}
	libVer, libErr := d.conn.ConnectGetLibVersion()
	hvVer, hvErr := d.conn.ConnectGetVersion()
	if libErr != nil || hvErr != nil {
		d.conn = nil
		err := errors.Join(libErr, hvErr)
		return Capabilities{Reason: err.Error()}, fmt.Errorf("libvirt capabilities probe failed: %w", err)
	}
	_, kvmErr := os.Stat("/dev/kvm")
	_, ovmfErr := os.Stat(ovmfCodePath)
	_, tpmErr := os.Stat(swtpmPath)
	return Capabilities{
		KVMAvailable:     kvmErr == nil,
		QEMUPath:         "/usr/bin/qemu-system-x86_64",
		LibvirtConnected: true,
		OVMFAvailable:    ovmfErr == nil,
		SWTPMAvailable:   tpmErr == nil,
		Reason: fmt.Sprintf(
			"connected to libvirt %s / QEMU %s via %s",
			formatLibvirtVersion(libVer),
			formatLibvirtVersion(hvVer),
			d.socketPath,
		),
	}, nil
}

func formatLibvirtVersion(v uint64) string {
	major := v / 1_000_000
	minor := (v % 1_000_000) / 1_000
	patch := v % 1_000
	return fmt.Sprintf("%d.%d.%d", major, minor, patch)
}

func mapDomainState(raw uint8) models.VMStatus {
	switch libvirt.DomainState(raw) {
	case libvirt.DomainRunning, libvirt.DomainBlocked:
		return models.VMRunning
	case libvirt.DomainPaused, libvirt.DomainPmsuspended:
		return models.VMPaused
	default:
		return models.VMStopped
	}
}

// ListDomains returns active and inactive libvirt domains from the host daemon.
func (d *LibvirtDriver) ListDomains(_ context.Context) ([]models.VMInstance, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if err := d.ensureConnectedLocked(); err != nil {
		return nil, err
	}
	// NeedResults=1 is required by libvirt RPC so rDomains is populated (0 returns count only).
	doms, _, err := d.conn.ConnectListAllDomains(1, libvirt.ConnectListDomainsActive|libvirt.ConnectListDomainsInactive)
	if err != nil {
		d.conn = nil
		return nil, fmt.Errorf("libvirt list domains: %w", err)
	}
	host, _ := os.Hostname()
	out := make([]models.VMInstance, 0, len(doms))
	for _, dom := range doms {
		state, maxMemKiB, memKiB, nrVCPU, _, infoErr := d.conn.DomainGetInfo(dom)
		if infoErr != nil {
			continue
		}
		memGBU := maxMemKiB / (1024 * 1024)
		var memTotalGB int
		if memGBU > 1_000_000 {
			memTotalGB = 1_000_000
		} else {
			memTotalGB = int(memGBU)
		}
		if memTotalGB < 1 && maxMemKiB > 0 {
			memTotalGB = 1
		}
		memUsedGB := float64(memKiB) / (1024 * 1024)
		xmlDesc, _ := d.conn.DomainGetXMLDesc(dom, 0)
		mac, bridge, osType, uefi := parseDomainSummaryXML(xmlDesc)
		out = append(out, models.VMInstance{
			ID:            dom.Name,
			VMID:          int(dom.ID),
			Name:          dom.Name,
			NodeID:        host,
			Status:        mapDomainState(state),
			OSType:        osType,
			VCPUs:         int(nrVCPU),
			MemoryGB:      memTotalGB,
			MemoryUsedGB:  memUsedGB,
			NetworkBridge: bridge,
			MACAddress:    mac,
			UEFI:          uefi,
			VirtIO:        true,
			Tags:          []string{},
		})
	}
	return out, nil
}

// CreateDomain provisions disk storage and defines a KVM domain without a Cloud-Init seed ISO.
func (d *LibvirtDriver) CreateDomain(ctx context.Context, vm models.VMInstance) error {
	return d.CreateDomainWithSeed(ctx, vm, "")
}

// CreateDomainWithSeed provisions disk storage and defines a KVM domain with an optional Cloud-Init seed ISO.
func (d *LibvirtDriver) CreateDomainWithSeed(ctx context.Context, vm models.VMInstance, seedISOPath string) error {
	cleanupDisk, err := ProvisionDomainDisk(ctx, vm)
	if err != nil {
		return err
	}
	xmlDesc, err := BuildDomainXMLWithSeed(vm, d.disableVhostNet, seedISOPath)
	if err != nil {
		if cleanupDisk != nil {
			cleanupDisk()
		}
		return err
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if err := d.ensureConnectedLocked(); err != nil {
		if cleanupDisk != nil {
			cleanupDisk()
		}
		return err
	}
	if _, err := d.conn.DomainDefineXML(xmlDesc); err != nil {
		if cleanupDisk != nil {
			cleanupDisk()
		}
		return fmt.Errorf("libvirt define domain: %w", err)
	}
	return nil
}

// UpdateDomainResources redefines vCPU and memory allocations in the domain XML.
func (d *LibvirtDriver) UpdateDomainResources(_ context.Context, id string, vcpus, memoryGB int) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	dom, err := d.lookupLocked(id)
	if err != nil {
		return err
	}
	rawXML, err := d.conn.DomainGetXMLDesc(dom, libvirt.DomainXMLInactive)
	if err != nil {
		rawXML, err = d.conn.DomainGetXMLDesc(dom, 0)
		if err != nil {
			return fmt.Errorf("libvirt read domain xml: %w", err)
		}
	}
	updatedXML, err := UpdateDomainXMLResources(rawXML, vcpus, memoryGB)
	if err != nil {
		return err
	}
	if _, err := d.conn.DomainDefineXML(updatedXML); err != nil {
		return fmt.Errorf("libvirt redefine domain: %w", err)
	}
	return nil
}

func (d *LibvirtDriver) lookupLocked(id string) (libvirt.Domain, error) {
	if !safeDomainNameRe.MatchString(id) || strings.Contains(id, "..") {
		return libvirt.Domain{}, fmt.Errorf("invalid domain identifier")
	}
	if err := d.ensureConnectedLocked(); err != nil {
		return libvirt.Domain{}, err
	}
	dom, err := d.conn.DomainLookupByName(id)
	if err != nil {
		return libvirt.Domain{}, fmt.Errorf("domain %q not found: %w", id, err)
	}
	return dom, nil
}

// StartDomain boots a defined libvirt domain.
func (d *LibvirtDriver) StartDomain(_ context.Context, id string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	dom, err := d.lookupLocked(id)
	if err != nil {
		return err
	}
	if err := d.conn.DomainCreate(dom); err != nil {
		return fmt.Errorf("libvirt start domain: %w", err)
	}
	return nil
}

// ShutdownDomain gracefully shuts down or forcibly destroys a libvirt domain.
func (d *LibvirtDriver) ShutdownDomain(_ context.Context, id string, force bool) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	dom, err := d.lookupLocked(id)
	if err != nil {
		return err
	}
	if force {
		if err := d.conn.DomainDestroy(dom); err != nil {
			return fmt.Errorf("libvirt destroy domain: %w", err)
		}
		return nil
	}
	if err := d.conn.DomainShutdown(dom); err != nil {
		return fmt.Errorf("libvirt shutdown domain: %w", err)
	}
	return nil
}

// RebootDomain performs a graceful reboot or hard reset of a libvirt domain.
func (d *LibvirtDriver) RebootDomain(_ context.Context, id string, force bool) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	dom, err := d.lookupLocked(id)
	if err != nil {
		return err
	}
	if force {
		if err := d.conn.DomainReset(dom, 0); err != nil {
			return fmt.Errorf("libvirt reset domain: %w", err)
		}
		return nil
	}
	if err := d.conn.DomainReboot(dom, 0); err != nil {
		return fmt.Errorf("libvirt reboot domain: %w", err)
	}
	return nil
}

// SuspendDomain pauses execution of a running libvirt domain.
func (d *LibvirtDriver) SuspendDomain(_ context.Context, id string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	dom, err := d.lookupLocked(id)
	if err != nil {
		return err
	}
	if err := d.conn.DomainSuspend(dom); err != nil {
		return fmt.Errorf("libvirt suspend domain: %w", err)
	}
	return nil
}

// ResumeDomain resumes a paused libvirt domain.
func (d *LibvirtDriver) ResumeDomain(_ context.Context, id string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	dom, err := d.lookupLocked(id)
	if err != nil {
		return err
	}
	if err := d.conn.DomainResume(dom); err != nil {
		return fmt.Errorf("libvirt resume domain: %w", err)
	}
	return nil
}

// DeleteDomain undefines a libvirt domain while preserving NVRAM and TPM state.
func (d *LibvirtDriver) DeleteDomain(_ context.Context, id string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	dom, err := d.lookupLocked(id)
	if err != nil {
		return err
	}
	flags := libvirt.DomainUndefineManagedSave |
		libvirt.DomainUndefineSnapshotsMetadata |
		libvirt.DomainUndefineKeepNvram |
		libvirt.DomainUndefineKeepTpm
	if err := d.conn.DomainUndefineFlags(dom, flags); err != nil {
		return fmt.Errorf("libvirt undefine domain: %w", err)
	}
	return nil
}

// MigrateDomain fails closed until multi-node TLS migration and Corosync leases are implemented.
func (d *LibvirtDriver) MigrateDomain(_ context.Context, _ MigrationRequest) error {
	return errors.New("live migration requires Track 6 multi-node TLS migration URI and Corosync ownership leases")
}

// CreateSnapshot creates a named libvirt domain snapshot.
func (d *LibvirtDriver) CreateSnapshot(_ context.Context, vmID, snapName string) error {
	if !safeSnapNameRe.MatchString(snapName) || strings.Contains(snapName, "..") {
		return fmt.Errorf("invalid snapshot name")
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	dom, err := d.lookupLocked(vmID)
	if err != nil {
		return err
	}
	var buf bytes.Buffer
	buf.WriteString("<domainsnapshot><name>")
	if err := xml.EscapeText(&buf, []byte(snapName)); err != nil {
		return err
	}
	buf.WriteString("</name></domainsnapshot>")
	if _, err := d.conn.DomainSnapshotCreateXML(dom, buf.String(), 0); err != nil {
		return fmt.Errorf("libvirt create snapshot: %w", err)
	}
	return nil
}

// RollbackSnapshot reverts a libvirt domain to a named snapshot.
func (d *LibvirtDriver) RollbackSnapshot(_ context.Context, vmID, snapName string) error {
	if !safeSnapNameRe.MatchString(snapName) || strings.Contains(snapName, "..") {
		return fmt.Errorf("invalid snapshot name")
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	dom, err := d.lookupLocked(vmID)
	if err != nil {
		return err
	}
	snap, err := d.conn.DomainSnapshotLookupByName(dom, snapName, 0)
	if err != nil {
		return fmt.Errorf("snapshot %q not found: %w", snapName, err)
	}
	if err := d.conn.DomainRevertToSnapshot(snap, 0); err != nil {
		return fmt.Errorf("libvirt revert snapshot: %w", err)
	}
	return nil
}

type xmlDomainSummary struct {
	OS struct {
		Type   string `xml:"type"`
		Loader string `xml:"loader"`
	} `xml:"os"`
	Devices struct {
		Interfaces []struct {
			MAC struct {
				Address string `xml:"address,attr"`
			} `xml:"mac"`
			Source struct {
				Bridge string `xml:"bridge,attr"`
			} `xml:"source"`
		} `xml:"interface"`
	} `xml:"devices"`
	Features struct {
		HyperV *struct{} `xml:"hyperv"`
	} `xml:"features"`
}

func parseDomainSummaryXML(raw string) (mac, bridge, osType string, uefi bool) {
	osType = "linux"
	if strings.TrimSpace(raw) == "" {
		return "", "", osType, false
	}
	var parsed xmlDomainSummary
	if err := xml.Unmarshal([]byte(raw), &parsed); err != nil {
		return "", "", osType, false
	}
	if parsed.Features.HyperV != nil {
		osType = "windows"
	}
	uefi = strings.Contains(strings.ToUpper(parsed.OS.Loader), "OVMF")
	if len(parsed.Devices.Interfaces) > 0 {
		mac = parsed.Devices.Interfaces[0].MAC.Address
		bridge = parsed.Devices.Interfaces[0].Source.Bridge
	}
	return mac, bridge, osType, uefi
}

// resolveDiskIOMode selects the libvirt disk driver I/O backend ("io_uring", "threads", or "native"),
// falling back safely to "threads" when io_uring is disabled by env or host sysctl.
func resolveDiskIOMode() string {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("SPARKVE_QEMU_IO_MODE"))) {
	case "threads":
		return "threads"
	case "native":
		return "native"
	case "io_uring":
		return "io_uring"
	}
	disable := strings.TrimSpace(os.Getenv("SPARKVE_DISABLE_IO_URING"))
	if disable == "1" || strings.EqualFold(disable, "true") {
		return "threads"
	}
	if raw, err := os.ReadFile("/proc/sys/kernel/io_uring_disabled"); err == nil {
		if val := strings.TrimSpace(string(raw)); val == "1" || val == "2" {
			return "threads"
		}
	}
	return "io_uring"
}

// ResolveGuestCPUXML returns the effective libvirt <cpu .../> element for guest domains.
// SPARKVE_CPU_MODE overrides the model (host-passthrough, x86-64-v2-AES, x86-64-v3);
// when unset, SPARKVE_MODE=cluster defaults to migration-safe x86-64-v2-AES while standalone
// keeps host-passthrough.
func ResolveGuestCPUXML() string {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("SPARKVE_CPU_MODE"))) {
	case "host-passthrough":
		return `<cpu mode='host-passthrough' check='none'/>`
	case "x86-64-v2-aes":
		return `<cpu mode='custom' match='exact'><model fallback='allow'>x86-64-v2-AES</model></cpu>`
	case "x86-64-v3":
		return `<cpu mode='custom' match='exact'><model fallback='allow'>x86-64-v3</model></cpu>`
	}
	if strings.EqualFold(strings.TrimSpace(os.Getenv("SPARKVE_MODE")), "cluster") {
		return `<cpu mode='custom' match='exact'><model fallback='allow'>x86-64-v2-AES</model></cpu>`
	}
	return `<cpu mode='host-passthrough' check='none'/>`
}

// BuildDomainXML renders a domain XML definition without a seed ISO.
func BuildDomainXML(vm models.VMInstance, disableVhostNet bool) (string, error) {
	return BuildDomainXMLWithSeed(vm, disableVhostNet, "")
}

// BuildDomainXMLWithSeed generates domain XML with an optional read-only NoCloud seed ISO CD-ROM.
func BuildDomainXMLWithSeed(vm models.VMInstance, disableVhostNet bool, seedISOPath string) (string, error) {
	return BuildDomainXMLWithBranding(vm, disableVhostNet, seedISOPath, "")
}

// BuildDomainXMLWithBranding generates domain XML with SparkVE SMBIOS branding, SeaBIOS bootmenu,
// an optional NoCloud seed ISO CD-ROM, and optional QEMU -fw_cfg bootsplash arguments.
func BuildDomainXMLWithBranding(vm models.VMInstance, disableVhostNet bool, seedISOPath, bootSplashPath string) (string, error) {
	if !safeDomainNameRe.MatchString(vm.Name) || strings.Contains(vm.Name, "..") {
		return "", fmt.Errorf("invalid domain name")
	}
	if vm.VCPUs < 1 || vm.VCPUs > 256 || vm.MemoryGB < 1 || vm.MemoryGB > 2048 || vm.DiskGB < 1 || vm.DiskGB > 65536 {
		return "", fmt.Errorf("resource allocation out of safe bounds")
	}
	bridge := strings.TrimSpace(vm.NetworkBridge)
	if bridge == "" {
		bridge = "virbr0"
	}
	if !safeBridgeNameRe.MatchString(bridge) || strings.Contains(bridge, "..") {
		return "", fmt.Errorf("invalid network bridge name")
	}
	mac := strings.TrimSpace(vm.MACAddress)
	if mac != "" && !safeMACRe.MatchString(mac) {
		return "", fmt.Errorf("invalid mac address")
	}
	diskFmt := strings.ToLower(strings.TrimSpace(vm.DiskFormat))
	if diskFmt == "" {
		diskFmt = "qcow2"
	}
	if diskFmt != "qcow2" && diskFmt != "raw" && diskFmt != "rbd" {
		return "", fmt.Errorf("unsupported disk format %q", diskFmt)
	}
	var rbdPool string
	if diskFmt == "rbd" {
		rbdPool = strings.TrimSpace(vm.StoragePool)
		if rbdPool == "" {
			rbdPool = "sparkve-rbd"
		}
		if !safeDomainNameRe.MatchString(rbdPool) || strings.Contains(rbdPool, "..") {
			return "", fmt.Errorf("invalid rbd storage pool name")
		}
	}

	esc := func(s string) string {
		var b bytes.Buffer
		_ = xml.EscapeText(&b, []byte(s))
		return b.String()
	}

	var fwArgs []string
	if trimmedSplash := strings.TrimSpace(bootSplashPath); trimmedSplash != "" {
		var splashErr error
		fwArgs, splashErr = bootsplash.FWCfgArgs(trimmedSplash, bootsplash.DefaultWaitMs)
		if splashErr != nil {
			return "", fmt.Errorf("invalid bootsplash path: %w", splashErr)
		}
	}

	isWindows := strings.HasPrefix(strings.ToLower(strings.TrimSpace(vm.OSType)), "windows")
	var b strings.Builder
	if len(fwArgs) > 0 {
		b.WriteString(`<domain type='kvm' xmlns:qemu='http://libvirt.org/schemas/domain/qemu/1.0'>`)
	} else {
		b.WriteString(`<domain type='kvm'>`)
	}
	fmt.Fprintf(&b, `<name>%s</name>`, esc(vm.Name))
	fmt.Fprintf(&b, `<memory unit='MiB'>%d</memory>`, vm.MemoryGB*1024)
	fmt.Fprintf(&b, `<vcpu placement='static'>%d</vcpu>`, vm.VCPUs)
	b.WriteString(`<sysinfo type='smbios'><system><entry name='manufacturer'>SparkVE-HyperVisor</entry><entry name='product'>SparkVE KVM Guest</entry></system></sysinfo>`)
	b.WriteString(`<os>`)
	b.WriteString(`<type arch='x86_64' machine='q35'>hvm</type>`)
	if vm.UEFI {
		fmt.Fprintf(&b, `<loader readonly='yes' type='pflash'>%s</loader>`, esc(ovmfCodePath))
		fmt.Fprintf(&b, `<nvram template='%s'>/var/lib/libvirt/qemu/nvram/%s_VARS.fd</nvram>`, esc(ovmfVarsTemplatePath), esc(vm.Name))
	}
	b.WriteString(`<boot dev='hd'/>`)
	b.WriteString(`<bootmenu enable='yes' timeout='3000'/>`)
	b.WriteString(`<smbios mode='sysinfo'/>`)
	b.WriteString(`</os>`)
	b.WriteString(`<features><acpi/><apic/>`)
	if isWindows {
		b.WriteString(`<hyperv mode='custom'><relaxed state='on'/><vapic state='on'/><spinlocks state='on' retries='8191'/></hyperv>`)
	}
	b.WriteString(`</features>`)
	b.WriteString(ResolveGuestCPUXML())
	b.WriteString(`<devices>`)
	b.WriteString(`<emulator>/usr/bin/qemu-system-x86_64</emulator>`)
	if diskFmt == "rbd" {
		fmt.Fprintf(&b, `<disk type='network' device='disk'><driver name='qemu' type='raw' cache='none' discard='unmap' detect_zeroes='unmap'/><source protocol='rbd' name='%s/%s'/><target dev='vda' bus='virtio'/></disk>`, esc(rbdPool), esc(vm.Name))
	} else {
		vmDir, dirErr := ResolveVMDir()
		if dirErr != nil {
			return "", fmt.Errorf("unable to resolve VM disk directory")
		}
		diskPath := filepath.Join(vmDir, vm.Name+"."+diskFmt)
		fmt.Fprintf(&b, `<disk type='file' device='disk'><driver name='qemu' type='%s' cache='none' io='%s' discard='unmap' detect_zeroes='unmap'/><source file='%s'/><target dev='vda' bus='virtio'/></disk>`, diskFmt, resolveDiskIOMode(), esc(diskPath))
	}
	if trimmedSeed := strings.TrimSpace(seedISOPath); trimmedSeed != "" {
		if strings.Contains(trimmedSeed, "..") || strings.ContainsAny(trimmedSeed, "\r\n'\"<>") {
			return "", fmt.Errorf("invalid seed ISO path")
		}
		cleanSeed := filepath.Clean(trimmedSeed)
		if !filepath.IsAbs(cleanSeed) {
			return "", fmt.Errorf("invalid seed ISO path")
		}
		fmt.Fprintf(&b, `<disk type='file' device='cdrom'><driver name='qemu' type='raw'/><source file='%s'/><target dev='sda' bus='sata'/><readonly/></disk>`, esc(cleanSeed))
	}
	b.WriteString(`<interface type='bridge'>`)
	if mac != "" {
		fmt.Fprintf(&b, `<mac address='%s'/>`, esc(mac))
	}
	fmt.Fprintf(&b, `<source bridge='%s'/>`, esc(bridge))
	b.WriteString(`<model type='virtio'/>`)
	if disableVhostNet {
		// CVE-2026-137688 mitigation: keep VirtIO packet path in QEMU userspace when enabled.
		b.WriteString(`<driver name='qemu'/>`)
	}
	b.WriteString(`</interface>`)
	b.WriteString(`<channel type='unix'><target type='virtio' name='org.qemu.guest_agent.0'/></channel>`)
	b.WriteString(`<console type='pty'><target type='serial' port='0'/></console>`)
	b.WriteString(`<memballoon model='virtio'/>`)
	b.WriteString(`<rng model='virtio'><backend model='random'>/dev/urandom</backend></rng>`)
	if vm.TPM2Enabled {
		b.WriteString(`<tpm model='tpm-tis'><backend type='emulator' version='2.0'/></tpm>`)
	}
	b.WriteString(`</devices>`)
	fmt.Fprintf(&b, `<metadata><sparkve:spec xmlns:sparkve='https://sparkve.example.com/ns/1' diskGb='%s'/></metadata>`, strconv.Itoa(vm.DiskGB))
	if len(fwArgs) > 0 {
		b.WriteString(`<qemu:commandline>`)
		for _, arg := range fwArgs {
			fmt.Fprintf(&b, `<qemu:arg value='%s'/>`, esc(arg))
		}
		b.WriteString(`</qemu:commandline>`)
	}
	b.WriteString(`</domain>`)
	return b.String(), nil
}
