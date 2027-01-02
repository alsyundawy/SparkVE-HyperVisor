// Package agent collects live Linux host, cluster, storage, and peer telemetry.
package agent

import (
	"context"
	"math"
	"net"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/sparkve/sparkved/internal/observability"
)

const (
	// TierCore classifies mandatory control-plane, virtualization, and base storage dependencies.
	TierCore = "core"
	// TierCluster classifies multi-node clustering, quorum, fencing, and HCI dependencies.
	TierCluster = "cluster"
	// TierHardware classifies physical host/BMC/firmware capabilities (IPMI, TPM, UEFI, IOMMU).
	TierHardware = "hardware"
	// TierOptional classifies hardware-dependent or optional orchestrator integrations.
	TierOptional = "optional"
	// TierIntegration classifies external import/conversion tooling.
	TierIntegration = "integration"

	kvmDevicePath      = "/dev/kvm"
	osReleasePath      = "/etc/os-release"
	procStatPath       = "/proc/stat"
	procMeminfoPath    = "/proc/meminfo"
	procNetDevPath     = "/proc/net/dev"
	procCPUInfoPath    = "/proc/cpuinfo"
	procLoadAvgPath    = "/proc/loadavg"
	procUptimePath     = "/proc/uptime"
	subsystemCacheTTL  = 30 * time.Second
	qemuVerCacheTTL    = 5 * time.Minute
	maxTelemetryPoints = 30
)

// SubsystemStatus reports real availability of a host virtualization, storage, or cluster dependency.
type SubsystemStatus struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Category  string `json:"category"`
	Tier      string `json:"tier"`
	Available bool   `json:"available"`
	Path      string `json:"path,omitempty"`
	Reason    string `json:"reason"`
	CheckedAt string `json:"checkedAt"`
}

// HostNetworkInterface exposes live kernel interface addresses and counters.
type HostNetworkInterface struct {
	Name      string   `json:"name"`
	Addresses []string `json:"addresses"`
	MAC       string   `json:"mac"`
	Internal  bool     `json:"internal"`
	RxBytes   uint64   `json:"rxBytes"`
	TxBytes   uint64   `json:"txBytes"`
	RxErrors  uint64   `json:"rxErrors"`
	TxErrors  uint64   `json:"txErrors"`
}

// HostDiscovery matches the React 19 UI HostDiscovery contract 1:1 with real Linux observations.
type HostDiscovery struct {
	Hostname             string                 `json:"hostname"`
	OSName               string                 `json:"osName"`
	OSID                 string                 `json:"osId"`
	OSVersion            string                 `json:"osVersion"`
	Kernel               string                 `json:"kernel"`
	Arch                 string                 `json:"arch"`
	CPUModel             string                 `json:"cpuModel"`
	CPUCores             int                    `json:"cpuCores"`
	CPUFlags             []string               `json:"cpuFlags"`
	VirtCapable          bool                   `json:"virtCapable"`
	VirtExtension        string                 `json:"virtExtension"`
	MemoryTotalBytes     uint64                 `json:"memoryTotalBytes"`
	MemoryAvailableBytes uint64                 `json:"memoryAvailableBytes"`
	RootDiskTotalBytes   *uint64                `json:"rootDiskTotalBytes"`
	RootDiskUsedBytes    *uint64                `json:"rootDiskUsedBytes"`
	RootDiskAvailBytes   *uint64                `json:"rootDiskAvailBytes"`
	UptimeSeconds        int64                  `json:"uptimeSeconds"`
	LoadAverage          [3]float64             `json:"loadAverage"`
	Interfaces           []HostNetworkInterface `json:"interfaces"`
	Subsystems           []SubsystemStatus      `json:"subsystems"`
	HypervisorAvailable  bool                   `json:"hypervisorAvailable"`
	SampledAt            string                 `json:"sampledAt"`
	Warnings             []string               `json:"warnings"`
}

// ClusterNodeView matches the UI ClusterNode JSON shape for real local node telemetry.
type ClusterNodeView struct {
	ID             string     `json:"id"`
	Hostname       string     `json:"hostname"`
	Role           string     `json:"role"`
	IP             string     `json:"ip"`
	Status         string     `json:"status"`
	OS             string     `json:"os"`
	Kernel         string     `json:"kernel"`
	QEMUVersion    string     `json:"qemuVersion"`
	CPUModel       string     `json:"cpuModel"`
	CPUCores       int        `json:"cpuCores"`
	CPUUsagePct    float64    `json:"cpuUsagePct"`
	MemoryTotalGB  float64    `json:"memoryTotalGb"`
	MemoryUsedGB   float64    `json:"memoryUsedGb"`
	StorageTotalTB float64    `json:"storageTotalTb"`
	StorageUsedTB  float64    `json:"storageUsedTb"`
	UptimeSeconds  int64      `json:"uptimeSeconds"`
	QuorumVotes    int        `json:"quorumVotes"`
	HAState        string     `json:"haState"`
	FenceAgent     string     `json:"fenceAgent"`
	TemperatureC   *float64   `json:"temperatureC"`
	LoadAverage    [3]float64 `json:"loadAverage"`
	NICSpeedGbps   *float64   `json:"nicSpeedGbps"`
}

// TelemetryPoint represents one real sampled host utilization point (disk latency stays nil without host metrics).
type TelemetryPoint struct {
	Time           string   `json:"time"`
	CPUPct         float64  `json:"cpuPct"`
	MemoryPct      float64  `json:"memoryPct"`
	NetRxMbps      float64  `json:"netRxMbps"`
	NetTxMbps      float64  `json:"netTxMbps"`
	DiskIOPS       *int     `json:"diskIops"`
	ReadLatencyMs  *float64 `json:"readLatencyMs"`
	WriteLatencyMs *float64 `json:"writeLatencyMs"`
	CPUReadyMs     *float64 `json:"cpuReadyMs"`
}

// HostSnapshot retains backward compatibility with existing callers/tests.
type HostSnapshot struct {
	Hostname      string            `json:"hostname"`
	Arch          string            `json:"arch"`
	NumCPU        int               `json:"numCpu"`
	KVMAvailable  bool              `json:"kvmAvailable"`
	QEMUPath      string            `json:"qemuPath,omitempty"`
	LibvirtSocket bool              `json:"libvirtSocket"`
	OVMFAvailable bool              `json:"ovmfAvailable"`
	SWTPMPath     string            `json:"swtpmPath,omitempty"`
	ZPoolPath     string            `json:"zpoolPath,omitempty"`
	RBDPath       string            `json:"rbdPath,omitempty"`
	TPMDevice     bool              `json:"tpmDevice"`
	IPMIDevice    bool              `json:"ipmiDevice"`
	UEFIMode      bool              `json:"uefiMode"`
	IOMMUGroups   int               `json:"iommuGroups"`
	OSRelease     map[string]string `json:"osRelease"`
	SampledAt     time.Time         `json:"sampledAt"`
}

type cpuSample struct {
	idle  uint64
	total uint64
}

type netCounters struct {
	rxBytes  uint64
	txBytes  uint64
	rxErrors uint64
	txErrors uint64
}

var (
	probeMu          sync.Mutex
	cachedSubsystems []SubsystemStatus
	cachedProbeAt    time.Time
	qemuVerMu        sync.Mutex
	cachedQEMUVer    string
	cachedQEMUVerAt  time.Time
)

// Collector tracks delta-based CPU/network telemetry in memory without fake values.
type Collector struct {
	mu            sync.Mutex
	prevCPU       *cpuSample
	prevCoreTicks map[string]observability.CoreCPUTicks
	lastCores     []observability.CoreStat
	prevNet       *struct {
		at time.Time
		rx uint64
		tx uint64
	}
	history []TelemetryPoint
}

// NewCollector creates a live Linux telemetry collector.
func NewCollector() *Collector {
	return &Collector{history: make([]TelemetryPoint, 0, maxTelemetryPoints)}
}

func (c *Collector) updateCPUFromProcStatLocked(statRaw string) (float64, bool) {
	if statRaw == "" {
		return 0, false
	}
	cpuPct := 0.0
	ok := false
	curCPU := parseProcStatAggregate(statRaw)
	if curCPU != nil && c.prevCPU != nil && curCPU.total >= c.prevCPU.total && curCPU.idle >= c.prevCPU.idle {
		totalDelta := float64(curCPU.total - c.prevCPU.total)
		idleDelta := float64(curCPU.idle - c.prevCPU.idle)
		if totalDelta > 0 && totalDelta >= idleDelta {
			cpuPct = round1(clamp((totalDelta-idleDelta)/totalDelta*100.0, 0, 100))
			ok = true
		}
	}
	if curCPU != nil {
		c.prevCPU = curCPU
	}
	cores, nextTicks := observability.ParseProcStatCoresDelta(statRaw, c.prevCoreTicks)
	c.prevCoreTicks = nextTicks
	c.lastCores = cores
	return cpuPct, ok
}

// CoreStats returns a copy of the latest mutex-protected per-core delta snapshot.
func (c *Collector) CoreStats() []observability.CoreStat {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]observability.CoreStat, len(c.lastCores))
	copy(out, c.lastCores)
	return out
}

// Sample captures one real /proc delta point and appends it to the bounded ring buffer.
func (c *Collector) Sample() TelemetryPoint {
	now := time.Now()
	label := now.Format("15:04:05")

	c.mu.Lock()
	defer c.mu.Unlock()

	statRaw, _ := readProcStatRaw()
	cpuPct, ok := c.updateCPUFromProcStatLocked(statRaw)
	if !ok {
		load := readLoadAvg()
		cores := float64(max(1, runtime.NumCPU()))
		cpuPct = round1(clamp(load[0]/cores*100.0, 0, 100))
	}

	memTotal, memAvail := readMeminfo()
	memPct := 0.0
	if memTotal > 0 {
		used := float64(0)
		if memTotal > memAvail {
			used = float64(memTotal - memAvail)
		}
		memPct = round1(used / float64(memTotal) * 100.0)
	}

	var rxTotal, txTotal uint64
	for iface, cnt := range readProcNetDev() {
		if iface == "lo" || strings.HasPrefix(iface, "veth") || strings.HasPrefix(iface, "docker") || strings.HasPrefix(iface, "br-") {
			continue
		}
		rxTotal += cnt.rxBytes
		txTotal += cnt.txBytes
	}
	rxMbps, txMbps := 0.0, 0.0
	if c.prevNet != nil {
		elapsed := now.Sub(c.prevNet.at).Seconds()
		if elapsed > 0 {
			if rxTotal >= c.prevNet.rx {
				rxMbps = round2(float64(rxTotal-c.prevNet.rx) * 8 / elapsed / 1_000_000)
			}
			if txTotal >= c.prevNet.tx {
				txMbps = round2(float64(txTotal-c.prevNet.tx) * 8 / elapsed / 1_000_000)
			}
		}
	}
	c.prevNet = &struct {
		at time.Time
		rx uint64
		tx uint64
	}{at: now, rx: rxTotal, tx: txTotal}

	pt := TelemetryPoint{
		Time:      label,
		CPUPct:    cpuPct,
		MemoryPct: memPct,
		NetRxMbps: rxMbps,
		NetTxMbps: txMbps,
	}
	c.history = append(c.history, pt)
	if len(c.history) > maxTelemetryPoints {
		c.history = c.history[len(c.history)-maxTelemetryPoints:]
	}
	return pt
}

// History returns a copy of collected telemetry samples, seeding one real sample if empty.
func (c *Collector) History() []TelemetryPoint {
	c.mu.Lock()
	empty := len(c.history) == 0
	c.mu.Unlock()
	if empty {
		c.Sample()
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]TelemetryPoint, len(c.history))
	copy(out, c.history)
	return out
}

// BuildLocalNode projects live HostDiscovery and latest telemetry into the UI ClusterNode view.
func (c *Collector) BuildLocalNode(d HostDiscovery) ClusterNodeView {
	hist := c.History()
	latest := hist[len(hist)-1]
	primaryIP := "127.0.0.1"
	for _, nic := range d.Interfaces {
		if nic.Internal {
			continue
		}
		for _, addr := range nic.Addresses {
			if !strings.Contains(addr, ":") {
				ip, _, _ := strings.Cut(addr, "/")
				if ip != "" {
					primaryIP = ip
					break
				}
			}
		}
		if primaryIP != "127.0.0.1" {
			break
		}
	}

	memTotalGB := round1(float64(d.MemoryTotalBytes) / (1024 * 1024 * 1024))
	memUsedBytes := uint64(0)
	if d.MemoryTotalBytes > d.MemoryAvailableBytes {
		memUsedBytes = d.MemoryTotalBytes - d.MemoryAvailableBytes
	}
	memUsedGB := round1(float64(memUsedBytes) / (1024 * 1024 * 1024))

	storageTotalTB, storageUsedTB := 0.0, 0.0
	if d.RootDiskTotalBytes != nil {
		storageTotalTB = round3(float64(*d.RootDiskTotalBytes) / (1024 * 1024 * 1024 * 1024))
	}
	if d.RootDiskUsedBytes != nil {
		storageUsedTB = round3(float64(*d.RootDiskUsedBytes) / (1024 * 1024 * 1024 * 1024))
	}

	qemuVer := "unavailable"
	if subAvailable(d.Subsystems, "qemu") {
		qemuVer = probeQEMUVersion()
	}
	fenceAgent := "unavailable"
	if subAvailable(d.Subsystems, "ipmi") {
		fenceAgent = "ipmi-lanplus"
	}

	return ClusterNodeView{
		ID:             d.Hostname,
		Hostname:       d.Hostname,
		Role:           "Control Plane Host",
		IP:             primaryIP,
		Status:         "online",
		OS:             d.OSName,
		Kernel:         d.Kernel,
		QEMUVersion:    qemuVer,
		CPUModel:       d.CPUModel,
		CPUCores:       d.CPUCores,
		CPUUsagePct:    latest.CPUPct,
		MemoryTotalGB:  memTotalGB,
		MemoryUsedGB:   memUsedGB,
		StorageTotalTB: storageTotalTB,
		StorageUsedTB:  storageUsedTB,
		UptimeSeconds:  d.UptimeSeconds,
		QuorumVotes:    1,
		HAState:        "standalone",
		FenceAgent:     fenceAgent,
		LoadAverage:    d.LoadAverage,
	}
}

// DiscoverHost collects complete real Linux OS, hardware, interface, and 26 subsystem probes.
func DiscoverHost() HostDiscovery {
	checkedAt := time.Now().UTC().Format(time.RFC3339)
	hostname, _ := os.Hostname()
	osRel := readOSRelease()
	osName := osRel["PRETTY_NAME"]
	if osName == "" {
		osName = osRel["NAME"]
	}
	if osName == "" {
		osName = "Linux"
	}
	osID := osRel["ID"]
	if osID == "" {
		osID = "linux"
	}
	osVer := osRel["VERSION_ID"]
	if osVer == "" {
		osVer = "unknown"
	}

	cpuModel, cpuFlags := readCPUInfo()
	virtExt := "none"
	for _, f := range cpuFlags {
		if f == "vmx" {
			virtExt = "vmx"
			break
		}
		if f == "svm" {
			virtExt = "svm"
			break
		}
	}
	if len(cpuFlags) > 48 {
		cpuFlags = cpuFlags[:48]
	}

	memTotal, memAvail := readMeminfo()

	var diskTotal, diskUsed, diskAvail *uint64
	var warnings []string
	var stat syscall.Statfs_t
	if err := syscall.Statfs("/", &stat); err == nil {
		bsize := uint64(0)
		if stat.Bsize > 0 {
			bsize = uint64(stat.Bsize)
		}
		t := stat.Blocks * bsize
		a := stat.Bavail * bsize
		f := stat.Bfree * bsize
		u := uint64(0)
		if t > f {
			u = t - f
		}
		diskTotal, diskUsed, diskAvail = &t, &u, &a
	} else {
		warnings = append(warnings, "Unable to inspect root filesystem capacity via statfs.")
	}

	netStats := readProcNetDev()
	ifaces := make([]HostNetworkInterface, 0)
	if netIfaces, err := net.Interfaces(); err == nil {
		for _, nic := range netIfaces {
			addrs, _ := nic.Addrs()
			addrList := make([]string, 0, len(addrs))
			for _, a := range addrs {
				addrList = append(addrList, a.String())
			}
			if len(addrList) == 0 {
				continue
			}
			cnt := netStats[nic.Name]
			mac := nic.HardwareAddr.String()
			if mac == "" {
				mac = "00:00:00:00:00:00"
			}
			ifaces = append(ifaces, HostNetworkInterface{
				Name:      nic.Name,
				Addresses: addrList,
				MAC:       mac,
				Internal:  nic.Flags&net.FlagLoopback != 0,
				RxBytes:   cnt.rxBytes,
				TxBytes:   cnt.txBytes,
				RxErrors:  cnt.rxErrors,
				TxErrors:  cnt.txErrors,
			})
		}
	}

	subs := getCachedSubsystems(checkedAt)
	hypervisorAvailable := subAvailable(subs, "kvm") && subAvailable(subs, "qemu") && subAvailable(subs, "libvirt")
	if !hypervisorAvailable {
		warnings = append(warnings, "Hypervisor execution runtime (KVM + QEMU + libvirt) is unavailable on this host. VM lifecycle, live migration, and backup execution return 503 Service Unavailable.")
	}
	if warnings == nil {
		warnings = make([]string, 0)
	}

	return HostDiscovery{
		Hostname:             hostname,
		OSName:               osName,
		OSID:                 osID,
		OSVersion:            osVer,
		Kernel:               readKernelRelease(),
		Arch:                 runtime.GOARCH,
		CPUModel:             cpuModel,
		CPUCores:             max(1, runtime.NumCPU()),
		CPUFlags:             cpuFlags,
		VirtCapable:          virtExt != "none",
		VirtExtension:        virtExt,
		MemoryTotalBytes:     memTotal,
		MemoryAvailableBytes: memAvail,
		RootDiskTotalBytes:   diskTotal,
		RootDiskUsedBytes:    diskUsed,
		RootDiskAvailBytes:   diskAvail,
		UptimeSeconds:        readUptimeSeconds(),
		LoadAverage:          readLoadAvg(),
		Interfaces:           ifaces,
		Subsystems:           subs,
		HypervisorAvailable:  hypervisorAvailable,
		SampledAt:            checkedAt,
		Warnings:             warnings,
	}
}

// Discover performs non-destructive host discovery against real Linux interfaces.
func Discover() HostSnapshot {
	hostname, _ := os.Hostname()
	qemuPath, _ := exec.LookPath("qemu-system-x86_64")
	swtpmPath, _ := exec.LookPath("swtpm")
	zpoolPath, _ := exec.LookPath("zpool")
	rbdPath, _ := exec.LookPath("rbd")

	iommuCount := 0
	if entries, err := os.ReadDir("/sys/kernel/iommu_groups"); err == nil {
		iommuCount = len(entries)
	}

	return HostSnapshot{
		Hostname:      hostname,
		Arch:          runtime.GOARCH,
		NumCPU:        runtime.NumCPU(),
		KVMAvailable:  kvmAccessible(),
		QEMUPath:      qemuPath,
		LibvirtSocket: fileExists("/run/libvirt/libvirt-sock"),
		OVMFAvailable: fileExists("/usr/share/OVMF/OVMF_CODE_4M.fd") || fileExists("/usr/share/OVMF/OVMF_CODE.fd"),
		SWTPMPath:     swtpmPath,
		ZPoolPath:     zpoolPath,
		RBDPath:       rbdPath,
		TPMDevice:     fileExists("/dev/tpmrm0") || fileExists("/dev/tpm0"),
		IPMIDevice:    fileExists("/dev/ipmi0"),
		UEFIMode:      fileExists("/sys/firmware/efi"),
		IOMMUGroups:   iommuCount,
		OSRelease:     readOSRelease(),
		SampledAt:     time.Now().UTC(),
	}
}

// ProbeQEMUVersionString exposes the cached real qemu-system-x86_64 version string when present.
func ProbeQEMUVersionString() string {
	return probeQEMUVersion()
}

func probeQEMUVersion() string {
	qemuVerMu.Lock()
	defer qemuVerMu.Unlock()
	if cachedQEMUVer != "" && time.Since(cachedQEMUVerAt) < qemuVerCacheTTL {
		return cachedQEMUVer
	}
	if _, err := exec.LookPath("qemu-system-x86_64"); err != nil {
		return "unavailable"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "qemu-system-x86_64", "--version").Output()
	if err != nil {
		return "installed (unprobed)"
	}
	firstLine, _, _ := strings.Cut(strings.TrimSpace(string(out)), "\n")
	if idx := strings.Index(firstLine, "version "); idx != -1 {
		rest := firstLine[idx+len("version "):]
		ver, _, _ := strings.Cut(rest, " ")
		if ver != "" {
			cachedQEMUVer = strings.TrimSpace(ver)
			cachedQEMUVerAt = time.Now()
			return cachedQEMUVer
		}
	}
	cachedQEMUVer = firstLine
	cachedQEMUVerAt = time.Now()
	return cachedQEMUVer
}

func getCachedSubsystems(checkedAt string) []SubsystemStatus {
	probeMu.Lock()
	defer probeMu.Unlock()
	if len(cachedSubsystems) > 0 && time.Since(cachedProbeAt) < subsystemCacheTTL {
		return cachedSubsystems
	}
	cachedSubsystems = probeSubsystems(checkedAt)
	cachedProbeAt = time.Now()
	return cachedSubsystems
}

func probeSubsystems(checkedAt string) []SubsystemStatus {
	kvmOK := kvmAccessible()
	qemuBin, _ := exec.LookPath("qemu-system-x86_64")
	libvirtSock := fileExists("/run/libvirt/libvirt-sock")
	virshBin, _ := exec.LookPath("virsh")
	ovmf4m := fileExists("/usr/share/OVMF/OVMF_CODE_4M.fd")
	ovmfLegacy := fileExists("/usr/share/OVMF/OVMF_CODE.fd")
	swtpmBin, _ := exec.LookPath("swtpm")
	zpoolBin, _ := exec.LookPath("zpool")
	lvsBin, _ := exec.LookPath("lvs")
	rbdBin, _ := exec.LookPath("rbd")
	cephConf := fileExists("/etc/ceph/ceph.conf")
	corosyncConf := fileExists("/etc/corosync/corosync.conf")
	corosyncTool, _ := exec.LookPath("corosync-quorumtool")
	ipmi := fileExists("/dev/ipmi0")
	tpm0 := fileExists("/dev/tpmrm0")
	tpmLegacy := fileExists("/dev/tpm0")
	uefi := fileExists("/sys/firmware/efi")
	dockerBin, _ := exec.LookPath("docker")
	podmanBin, _ := exec.LookPath("podman")
	vagrantBin, _ := exec.LookPath("vagrant")
	kubectlBin, _ := exec.LookPath("kubectl")
	k3sBin, _ := exec.LookPath("k3s")
	cephBin, _ := exec.LookPath("ceph")
	cephadmBin, _ := exec.LookPath("cephadm")
	vmaBin, _ := exec.LookPath("vma")
	zstdBin, _ := exec.LookPath("zstd")
	nftBin, _ := exec.LookPath("nft")
	govcBin, _ := exec.LookPath("govc")
	v2vBin, _ := exec.LookPath("virt-v2v")
	aptBin, _ := exec.LookPath("apt-get")

	iommuCount := 0
	if entries, err := os.ReadDir("/sys/kernel/iommu_groups"); err == nil {
		iommuCount = len(entries)
	}
	pgConfigured := strings.TrimSpace(os.Getenv("SPARKVE_DATABASE_URL")) != ""
	etcdConfigured := strings.TrimSpace(os.Getenv("SPARKVE_ETCD_ENDPOINTS")) != ""
	k8sPath := kubectlBin
	if k8sPath == "" {
		k8sPath = k3sBin
	}
	cephPath := cephBin
	if cephPath == "" {
		cephPath = cephadmBin
	}

	ovmfPath := ""
	if ovmf4m {
		ovmfPath = "/usr/share/OVMF/OVMF_CODE_4M.fd"
	} else if ovmfLegacy {
		ovmfPath = "/usr/share/OVMF/OVMF_CODE.fd"
	}
	tpmPath := condStr(tpm0, "/dev/tpmrm0")
	if tpmPath == "" && tpmLegacy {
		tpmPath = "/dev/tpm0"
	}
	vmaPath := "builtin:internal/vma"
	vmaReason := "Built-in pure-Go VMA decoder available (external vma CLI not installed in PATH)"
	if vmaBin != "" {
		vmaPath = vmaBin
		vmaReason = "Found external vma at " + vmaBin + " (built-in pure-Go decoder also available)"
	}

	return []SubsystemStatus{
		{ID: "kvm", Name: "KVM Kernel Acceleration (/dev/kvm)", Category: "hypervisor", Tier: TierCore, Available: kvmOK, Path: condStr(kvmOK, "/dev/kvm"), Reason: condReason(kvmOK, "Hardware virtualization device ready", "/dev/kvm unavailable — requires bare-metal or nested KVM host"), CheckedAt: checkedAt},
		{ID: "qemu", Name: "QEMU Emulator (qemu-system-x86_64)", Category: "hypervisor", Tier: TierCore, Available: qemuBin != "", Path: qemuBin, Reason: binReason(qemuBin, "qemu-system-x86_64"), CheckedAt: checkedAt},
		{ID: "libvirt", Name: "libvirt Daemon / virsh", Category: "hypervisor", Tier: TierCore, Available: libvirtSock && virshBin != "", Path: condStr(libvirtSock, "/run/libvirt/libvirt-sock"), Reason: condReason(libvirtSock && virshBin != "", "libvirt socket and virsh accessible", "libvirt socket or virsh unavailable"), CheckedAt: checkedAt},
		{ID: "ovmf", Name: "OVMF UEFI Firmware", Category: "hypervisor", Tier: TierCore, Available: ovmfPath != "", Path: ovmfPath, Reason: condReason(ovmfPath != "", "UEFI firmware image available", "OVMF firmware not found under /usr/share/OVMF/"), CheckedAt: checkedAt},
		{ID: "swtpm", Name: "Software TPM 2.0 Emulator (swtpm)", Category: "security", Tier: TierOptional, Available: swtpmBin != "", Path: swtpmBin, Reason: binReason(swtpmBin, "swtpm"), CheckedAt: checkedAt},
		{ID: "zfs", Name: "OpenZFS Storage (zpool)", Category: "storage", Tier: TierCore, Available: zpoolBin != "", Path: zpoolBin, Reason: binReason(zpoolBin, "zpool"), CheckedAt: checkedAt},
		{ID: "lvm", Name: "LVM / LVM-thin (lvs)", Category: "storage", Tier: TierCore, Available: lvsBin != "", Path: lvsBin, Reason: binReason(lvsBin, "lvs"), CheckedAt: checkedAt},
		{ID: "ceph", Name: "Ceph RBD Client", Category: "storage", Tier: TierCluster, Available: rbdBin != "" && cephConf, Path: rbdBin, Reason: condReason(rbdBin != "" && cephConf, "rbd CLI and ceph.conf present", "rbd CLI or /etc/ceph/ceph.conf unavailable"), CheckedAt: checkedAt},
		{ID: "corosync", Name: "Corosync Quorum Ring", Category: "cluster", Tier: TierCluster, Available: corosyncConf && corosyncTool != "", Path: condStr(corosyncConf, "/etc/corosync/corosync.conf"), Reason: condReason(corosyncConf && corosyncTool != "", "Corosync configuration and quorum tool present", "corosync.conf not configured"), CheckedAt: checkedAt},
		{ID: "ipmi", Name: "IPMI BMC Fencing (/dev/ipmi0)", Category: "cluster", Tier: TierHardware, Available: ipmi, Path: condStr(ipmi, "/dev/ipmi0"), Reason: condReason(ipmi, "IPMI character device available", "/dev/ipmi0 unavailable — requires bare-metal server BMC"), CheckedAt: checkedAt},
		{ID: "tpm", Name: "Hardware TPM 2.0", Category: "security", Tier: TierHardware, Available: tpm0 || tpmLegacy, Path: tpmPath, Reason: condReason(tpm0 || tpmLegacy, "Hardware TPM device exposed", "No /dev/tpmrm0 or /dev/tpm0 exposed"), CheckedAt: checkedAt},
		{ID: "uefi", Name: "Host UEFI Firmware Mode", Category: "security", Tier: TierHardware, Available: uefi, Path: condStr(uefi, "/sys/firmware/efi"), Reason: condReason(uefi, "Host booted in UEFI mode", "EFI sysfs not exposed in this environment"), CheckedAt: checkedAt},
		{ID: "iommu", Name: "IOMMU Groups (VFIO Passthrough)", Category: "hypervisor", Tier: TierHardware, Available: iommuCount > 0, Path: condStr(iommuCount > 0, "/sys/kernel/iommu_groups"), Reason: condReason(iommuCount > 0, strconv.Itoa(iommuCount)+" IOMMU groups exposed", "No IOMMU groups exposed in /sys/kernel/iommu_groups"), CheckedAt: checkedAt},
		{ID: "postgresql", Name: "PostgreSQL Authoritative DB", Category: "database", Tier: TierCore, Available: pgConfigured, Reason: condReason(pgConfigured, "SPARKVE_DATABASE_URL configured (config-level check; live status at /api/system/db-status)", "SPARKVE_DATABASE_URL not configured — using atomic local JSON store"), CheckedAt: checkedAt},
		{ID: "etcd", Name: "etcd / Raft Consensus Endpoints", Category: "database", Tier: TierCluster, Available: etcdConfigured, Reason: condReason(etcdConfigured, "SPARKVE_ETCD_ENDPOINTS configured", "SPARKVE_ETCD_ENDPOINTS not configured — standalone single-host control plane"), CheckedAt: checkedAt},
		{ID: "docker", Name: "Docker Engine / Swarm CLI", Category: "orchestrator", Tier: TierOptional, Available: dockerBin != "", Path: dockerBin, Reason: binReason(dockerBin, "docker"), CheckedAt: checkedAt},
		{ID: "podman", Name: "Podman Container Engine", Category: "orchestrator", Tier: TierOptional, Available: podmanBin != "", Path: podmanBin, Reason: binReason(podmanBin, "podman"), CheckedAt: checkedAt},
		{ID: "vagrant", Name: "Vagrant VM Orchestrator", Category: "orchestrator", Tier: TierOptional, Available: vagrantBin != "", Path: vagrantBin, Reason: binReason(vagrantBin, "vagrant"), CheckedAt: checkedAt},
		{ID: "kubernetes", Name: "Kubernetes CLI / k3s", Category: "orchestrator", Tier: TierOptional, Available: k8sPath != "", Path: k8sPath, Reason: binReason(k8sPath, "kubectl/k3s"), CheckedAt: checkedAt},
		{ID: "ceph_cli", Name: "Ceph Admin CLI / cephadm", Category: "storage", Tier: TierCluster, Available: cephPath != "", Path: cephPath, Reason: binReason(cephPath, "ceph/cephadm"), CheckedAt: checkedAt},
		{ID: "vma", Name: "Proxmox VMA Archive Extractor", Category: "integration", Tier: TierIntegration, Available: true, Path: vmaPath, Reason: vmaReason, CheckedAt: checkedAt},
		{ID: "zstd", Name: "Zstandard Compression (zstd)", Category: "storage", Tier: TierCore, Available: zstdBin != "", Path: zstdBin, Reason: binReason(zstdBin, "zstd"), CheckedAt: checkedAt},
		{ID: "nftables", Name: "nftables Packet Filter (nft)", Category: "security", Tier: TierCore, Available: nftBin != "", Path: nftBin, Reason: binReason(nftBin, "nft"), CheckedAt: checkedAt},
		{ID: "govc", Name: "VMware vSphere CLI (govc)", Category: "integration", Tier: TierIntegration, Available: govcBin != "", Path: govcBin, Reason: binReason(govcBin, "govc"), CheckedAt: checkedAt},
		{ID: "virt_v2v", Name: "VMware Conversion Engine (virt-v2v)", Category: "integration", Tier: TierIntegration, Available: v2vBin != "", Path: v2vBin, Reason: binReason(v2vBin, "virt-v2v"), CheckedAt: checkedAt},
		{ID: "apt", Name: "Debian Package Manager (apt-get)", Category: "cluster", Tier: TierCore, Available: aptBin != "", Path: aptBin, Reason: binReason(aptBin, "apt-get"), CheckedAt: checkedAt},
	}
}

func subAvailable(subs []SubsystemStatus, id string) bool {
	for _, s := range subs {
		if s.ID == id {
			return s.Available
		}
	}
	return false
}

func condStr(ok bool, val string) string {
	if ok {
		return val
	}
	return ""
}

func condReason(ok bool, yes, no string) string {
	if ok {
		return yes
	}
	return no
}

func binReason(found, name string) string {
	if found != "" {
		return "Found executable at " + found
	}
	return name + " not installed in PATH"
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func kvmAccessible() bool {
	f, err := os.OpenFile(kvmDevicePath, syscall.O_RDWR, 0)
	if err != nil {
		return false
	}
	_ = f.Close()
	return true
}

func readOSRelease() map[string]string {
	out := map[string]string{}
	raw, err := os.ReadFile(osReleasePath)
	if err != nil {
		return out
	}
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		out[strings.TrimSpace(k)] = strings.Trim(strings.TrimSpace(v), `"'`)
	}
	return out
}

func readKernelRelease() string {
	var u syscall.Utsname
	if err := syscall.Uname(&u); err != nil {
		return runtime.GOOS
	}
	buf := make([]byte, 0, len(u.Release))
	for _, b := range u.Release {
		if b <= 0 {
			break
		}
		buf = append(buf, byte(b))
	}
	return string(buf)
}

func readProcStatRaw() (string, bool) {
	raw, err := os.ReadFile(procStatPath)
	if err != nil {
		return "", false
	}
	return string(raw), true
}

func parseProcStatAggregate(raw string) *cpuSample {
	for _, line := range strings.Split(raw, "\n") {
		if !strings.HasPrefix(line, "cpu ") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 5 {
			return nil
		}
		var total, idle uint64
		for i := 1; i < len(fields); i++ {
			v, err := strconv.ParseUint(fields[i], 10, 64)
			if err != nil {
				continue
			}
			total += v
			if i == 4 || i == 5 {
				idle += v
			}
		}
		return &cpuSample{idle: idle, total: total}
	}
	return nil
}

func readMeminfo() (totalBytes, availBytes uint64) {
	raw, err := os.ReadFile(procMeminfoPath)
	if err != nil {
		return 0, 0
	}
	var totalKB, availKB, freeKB, buffersKB, cachedKB uint64
	for _, line := range strings.Split(string(raw), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		val, err := strconv.ParseUint(fields[1], 10, 64)
		if err != nil {
			continue
		}
		switch strings.TrimSuffix(fields[0], ":") {
		case "MemTotal":
			totalKB = val
		case "MemAvailable":
			availKB = val
		case "MemFree":
			freeKB = val
		case "Buffers":
			buffersKB = val
		case "Cached":
			cachedKB = val
		}
	}
	eff := availKB
	if eff == 0 {
		eff = freeKB + buffersKB + cachedKB
	}
	if eff > totalKB {
		eff = totalKB
	}
	return totalKB * 1024, eff * 1024
}

func readProcNetDev() map[string]netCounters {
	out := make(map[string]netCounters)
	raw, err := os.ReadFile(procNetDevPath)
	if err != nil {
		return out
	}
	lines := strings.Split(string(raw), "\n")
	for i := 2; i < len(lines); i++ {
		iface, rest, ok := strings.Cut(lines[i], ":")
		if !ok {
			continue
		}
		cols := strings.Fields(rest)
		if len(cols) < 11 {
			continue
		}
		rx, _ := strconv.ParseUint(cols[0], 10, 64)
		rxErr, _ := strconv.ParseUint(cols[2], 10, 64)
		tx, _ := strconv.ParseUint(cols[8], 10, 64)
		txErr, _ := strconv.ParseUint(cols[10], 10, 64)
		out[strings.TrimSpace(iface)] = netCounters{rxBytes: rx, txBytes: tx, rxErrors: rxErr, txErrors: txErr}
	}
	return out
}

func readCPUInfo() (model string, flags []string) {
	raw, err := os.ReadFile(procCPUInfoPath)
	if err != nil {
		return "Unknown CPU", []string{}
	}
	flagSet := make(map[string]bool)
	for _, line := range strings.Split(string(raw), "\n") {
		k, v, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		key := strings.ToLower(strings.TrimSpace(k))
		val := strings.TrimSpace(v)
		if model == "" && (key == "model name" || key == "hardware") {
			model = val
		} else if key == "flags" && len(flags) == 0 {
			for _, f := range strings.Fields(val) {
				if !flagSet[f] {
					flagSet[f] = true
					flags = append(flags, f)
				}
			}
		}
	}
	if model == "" {
		model = "Unknown CPU"
	}
	if flags == nil {
		flags = make([]string, 0)
	}
	return model, flags
}

func readLoadAvg() [3]float64 {
	var out [3]float64
	raw, err := os.ReadFile(procLoadAvgPath)
	if err != nil {
		return out
	}
	fields := strings.Fields(string(raw))
	for i := 0; i < 3 && i < len(fields); i++ {
		if v, err := strconv.ParseFloat(fields[i], 64); err == nil {
			out[i] = round2(v)
		}
	}
	return out
}

func readUptimeSeconds() int64 {
	raw, err := os.ReadFile(procUptimePath)
	if err != nil {
		return 0
	}
	fields := strings.Fields(string(raw))
	if len(fields) == 0 {
		return 0
	}
	v, err := strconv.ParseFloat(fields[0], 64)
	if err != nil || v < 0 {
		return 0
	}
	return int64(v)
}

func round1(v float64) float64 { return math.Round(v*10) / 10 }
func round2(v float64) float64 { return math.Round(v*100) / 100 }
func round3(v float64) float64 { return math.Round(v*1000) / 1000 }
func clamp(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
