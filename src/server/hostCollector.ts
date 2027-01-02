import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import type {
  ClusterNode,
  HostDiscovery,
  HostNetworkInterface,
  SubsystemStatus,
  SubsystemTier,
  TelemetryPoint,
} from '../types/sparkve.ts';

interface CpuStatSnapshot {
  idle: number;
  total: number;
}

interface NetSnapshot {
  timestampMs: number;
  rxBytes: number;
  txBytes: number;
}

export function parseMeminfo(raw: string): {
  totalBytes: number;
  availableBytes: number;
} {
  let totalKb = 0;
  let availKb = 0;
  let freeKb = 0;
  let buffersKb = 0;
  let cachedKb = 0;

  for (const line of raw.split('\n')) {
    const m = /^([A-Za-z0-9_()]+):\s+(\d+)\s*kB/i.exec(line.trim());
    if (!m) continue;
    const key = m[1];
    const val = Number(m[2]);
    if (!Number.isFinite(val)) continue;
    if (key === 'MemTotal') totalKb = val;
    else if (key === 'MemAvailable') availKb = val;
    else if (key === 'MemFree') freeKb = val;
    else if (key === 'Buffers') buffersKb = val;
    else if (key === 'Cached') cachedKb = val;
  }

  const effectiveAvailKb = availKb > 0 ? availKb : freeKb + buffersKb + cachedKb;
  return {
    totalBytes: totalKb * 1024,
    availableBytes: Math.min(totalKb, effectiveAvailKb) * 1024,
  };
}

export function parseProcStatCpu(raw: string): CpuStatSnapshot | null {
  for (const line of raw.split('\n')) {
    if (!line.startsWith('cpu ')) continue;
    const nums = line
      .trim()
      .split(/\s+/)
      .slice(1)
      .map((s) => Number(s))
      .filter((n) => Number.isFinite(n));
    if (nums.length < 4) return null;
    const idle = (nums[3] ?? 0) + (nums[4] ?? 0);
    const total = nums.reduce((acc, n) => acc + n, 0);
    return { idle, total };
  }
  return null;
}

export function parseProcNetDev(raw: string): Map<string, { rxBytes: number; txBytes: number; rxErrors: number; txErrors: number }> {
  const result = new Map<string, { rxBytes: number; txBytes: number; rxErrors: number; txErrors: number }>();
  for (const line of raw.split('\n').slice(2)) {
    const colonIdx = line.indexOf(':');
    if (colonIdx === -1) continue;
    const iface = line.slice(0, colonIdx).trim();
    const cols = line
      .slice(colonIdx + 1)
      .trim()
      .split(/\s+/)
      .map((n) => Number(n));
    if (cols.length < 11) continue;
    result.set(iface, {
      rxBytes: Number.isFinite(cols[0]) ? cols[0] : 0,
      rxErrors: Number.isFinite(cols[2]) ? cols[2] : 0,
      txBytes: Number.isFinite(cols[8]) ? cols[8] : 0,
      txErrors: Number.isFinite(cols[10]) ? cols[10] : 0,
    });
  }
  return result;
}

export function parseOsRelease(raw: string): { name: string; id: string; version: string } {
  const map: Record<string, string> = {};
  for (const line of raw.split('\n')) {
    const trimmed = line.trim();
    if (!trimmed || trimmed.startsWith('#')) continue;
    const eq = trimmed.indexOf('=');
    if (eq === -1) continue;
    const k = trimmed.slice(0, eq).trim();
    const v = trimmed.slice(eq + 1).trim().replace(/^["']|["']$/g, '');
    map[k] = v;
  }
  return {
    name: map.PRETTY_NAME || map.NAME || 'Linux',
    id: map.ID || 'linux',
    version: map.VERSION_ID || map.VERSION || 'unknown',
  };
}

export function parseCpuInfoFlags(raw: string): { model: string; flags: string[] } {
  let model = '';
  const flagSet = new Set<string>();
  for (const line of raw.split('\n')) {
    const idx = line.indexOf(':');
    if (idx === -1) continue;
    const key = line.slice(0, idx).trim().toLowerCase();
    const val = line.slice(idx + 1).trim();
    if (!model && (key === 'model name' || key === 'hardware')) {
      model = val;
    } else if (key === 'flags' && flagSet.size === 0) {
      for (const f of val.split(/\s+/)) {
        if (f) flagSet.add(f);
      }
    }
  }
  return { model: model || 'Unknown CPU', flags: [...flagSet] };
}

function readTextSafe(filePath: string): string | null {
  try {
    return fs.readFileSync(filePath, 'utf8');
  } catch {
    return null;
  }
}

function findBinaryInPath(binaryName: string): string | null {
  const envPath = process.env.PATH ?? '/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin';
  for (const dir of envPath.split(path.delimiter)) {
    if (!dir) continue;
    const candidate = path.join(dir, binaryName);
    try {
      fs.accessSync(candidate, fs.constants.X_OK);
      return candidate;
    } catch {
      // Keep checking
    }
  }
  return null;
}

function probePath(targetPath: string, mode = fs.constants.F_OK): { ok: boolean; reason: string } {
  try {
    fs.accessSync(targetPath, mode);
    return { ok: true, reason: `Accessible at ${targetPath}` };
  } catch (err) {
    const code = (err as NodeJS.ErrnoException).code ?? 'ERR';
    return { ok: false, reason: `${targetPath} unavailable (${code})` };
  }
}

export type { SubsystemTier };

export interface TieredSubsystemStatus extends SubsystemStatus {
  tier: SubsystemTier;
}

export function probeSubsystems(checkedAt = new Date().toISOString()): TieredSubsystemStatus[] {
  const kvm = probePath('/dev/kvm', fs.constants.R_OK | fs.constants.W_OK);
  const qemuBin = findBinaryInPath('qemu-system-x86_64');
  const libvirtSock = probePath('/run/libvirt/libvirt-sock', fs.constants.F_OK);
  const virshBin = findBinaryInPath('virsh');
  const ovmf4m = probePath('/usr/share/OVMF/OVMF_CODE_4M.fd');
  const ovmfLegacy = probePath('/usr/share/OVMF/OVMF_CODE.fd');
  const swtpmBin = findBinaryInPath('swtpm');
  const zpoolBin = findBinaryInPath('zpool');
  const lvsBin = findBinaryInPath('lvs');
  const rbdBin = findBinaryInPath('rbd');
  const cephConf = probePath('/etc/ceph/ceph.conf');
  const corosyncConf = probePath('/etc/corosync/corosync.conf');
  const corosyncTool = findBinaryInPath('corosync-quorumtool');
  const ipmi = probePath('/dev/ipmi0');
  const tpm0 = probePath('/dev/tpmrm0');
  const tpmLegacy = probePath('/dev/tpm0');
  const uefi = probePath('/sys/firmware/efi');
  const dockerBin = findBinaryInPath('docker');
  const podmanBin = findBinaryInPath('podman');
  const vagrantBin = findBinaryInPath('vagrant');
  const kubectlBin = findBinaryInPath('kubectl');
  const k3sBin = findBinaryInPath('k3s');
  const cephBin = findBinaryInPath('ceph');
  const cephadmBin = findBinaryInPath('cephadm');
  const vmaBin = findBinaryInPath('vma');
  const zstdBin = findBinaryInPath('zstd');
  const nftBin = findBinaryInPath('nft');
  const govcBin = findBinaryInPath('govc');
  const v2vBin = findBinaryInPath('virt-v2v');
  const aptBin = findBinaryInPath('apt-get');

  let iommuCount = 0;
  try {
    iommuCount = fs.readdirSync('/sys/kernel/iommu_groups').length;
  } catch {
    iommuCount = 0;
  }

  const pgConfigured = Boolean(process.env.SPARKVE_DATABASE_URL?.trim());
  const etcdConfigured = Boolean(process.env.SPARKVE_ETCD_ENDPOINTS?.trim());

  return [
    {
      id: 'kvm',
      name: 'KVM Kernel Acceleration (/dev/kvm)',
      category: 'hypervisor',
      tier: 'core',
      available: kvm.ok,
      path: kvm.ok ? '/dev/kvm' : undefined,
      reason: kvm.ok ? 'Hardware virtualization device ready' : `${kvm.reason} — requires bare-metal or nested KVM host`,
      checkedAt,
    },
    {
      id: 'qemu',
      name: 'QEMU Emulator (qemu-system-x86_64)',
      category: 'hypervisor',
      tier: 'core',
      available: Boolean(qemuBin),
      path: qemuBin ?? undefined,
      reason: qemuBin ? `Found executable at ${qemuBin}` : 'qemu-system-x86_64 not installed in PATH',
      checkedAt,
    },
    {
      id: 'libvirt',
      name: 'libvirt Daemon / virsh',
      category: 'hypervisor',
      tier: 'core',
      available: libvirtSock.ok && Boolean(virshBin),
      path: libvirtSock.ok ? '/run/libvirt/libvirt-sock' : virshBin ?? undefined,
      reason: libvirtSock.ok && virshBin ? 'libvirt socket and virsh accessible' : `Socket: ${libvirtSock.reason}; virsh: ${virshBin ? 'present' : 'not installed'}`,
      checkedAt,
    },
    {
      id: 'ovmf',
      name: 'OVMF UEFI Firmware',
      category: 'hypervisor',
      tier: 'core',
      available: ovmf4m.ok || ovmfLegacy.ok,
      path: ovmf4m.ok ? '/usr/share/OVMF/OVMF_CODE_4M.fd' : ovmfLegacy.ok ? '/usr/share/OVMF/OVMF_CODE.fd' : undefined,
      reason: ovmf4m.ok || ovmfLegacy.ok ? 'UEFI firmware image available' : 'OVMF firmware not found under /usr/share/OVMF/',
      checkedAt,
    },
    {
      id: 'swtpm',
      name: 'Software TPM 2.0 Emulator (swtpm)',
      category: 'security',
      tier: 'optional',
      available: Boolean(swtpmBin),
      path: swtpmBin ?? undefined,
      reason: swtpmBin ? `Found ${swtpmBin}` : 'swtpm binary not installed in PATH',
      checkedAt,
    },
    {
      id: 'zfs',
      name: 'OpenZFS Storage (zpool)',
      category: 'storage',
      tier: 'core',
      available: Boolean(zpoolBin),
      path: zpoolBin ?? undefined,
      reason: zpoolBin ? `Found ${zpoolBin}` : 'zpool binary not installed in PATH',
      checkedAt,
    },
    {
      id: 'lvm',
      name: 'LVM / LVM-thin (lvs)',
      category: 'storage',
      tier: 'core',
      available: Boolean(lvsBin),
      path: lvsBin ?? undefined,
      reason: lvsBin ? `Found ${lvsBin}` : 'lvm2 tools not installed in PATH',
      checkedAt,
    },
    {
      id: 'ceph',
      name: 'Ceph RBD Client',
      category: 'storage',
      tier: 'cluster',
      available: Boolean(rbdBin) && cephConf.ok,
      path: rbdBin ?? undefined,
      reason: rbdBin && cephConf.ok ? 'rbd CLI and ceph.conf present' : `rbd: ${rbdBin ? 'present' : 'not installed'}; config: ${cephConf.reason}`,
      checkedAt,
    },
    {
      id: 'corosync',
      name: 'Corosync Quorum Ring',
      category: 'cluster',
      tier: 'cluster',
      available: corosyncConf.ok && Boolean(corosyncTool),
      path: corosyncConf.ok ? '/etc/corosync/corosync.conf' : undefined,
      reason: corosyncConf.ok && corosyncTool ? 'Corosync configuration and quorum tool present' : `corosync.conf: ${corosyncConf.reason}; tool: ${corosyncTool ? 'present' : 'not installed'}`,
      checkedAt,
    },
    {
      id: 'ipmi',
      name: 'IPMI BMC Fencing (/dev/ipmi0)',
      category: 'cluster',
      tier: 'hardware',
      available: ipmi.ok,
      path: ipmi.ok ? '/dev/ipmi0' : undefined,
      reason: ipmi.ok ? 'IPMI character device available' : `${ipmi.reason} — requires bare-metal server BMC`,
      checkedAt,
    },
    {
      id: 'tpm',
      name: 'Hardware TPM 2.0',
      category: 'security',
      tier: 'hardware',
      available: tpm0.ok || tpmLegacy.ok,
      path: tpm0.ok ? '/dev/tpmrm0' : tpmLegacy.ok ? '/dev/tpm0' : undefined,
      reason: tpm0.ok || tpmLegacy.ok ? 'Hardware TPM device exposed' : 'No /dev/tpmrm0 or /dev/tpm0 exposed',
      checkedAt,
    },
    {
      id: 'uefi',
      name: 'Host UEFI Firmware Mode',
      category: 'security',
      tier: 'hardware',
      available: uefi.ok,
      path: uefi.ok ? '/sys/firmware/efi' : undefined,
      reason: uefi.ok ? 'Host booted in UEFI mode' : 'EFI sysfs not exposed in this environment',
      checkedAt,
    },
    {
      id: 'iommu',
      name: 'IOMMU Groups (VFIO Passthrough)',
      category: 'hypervisor',
      tier: 'hardware',
      available: iommuCount > 0,
      path: iommuCount > 0 ? '/sys/kernel/iommu_groups' : undefined,
      reason: iommuCount > 0 ? `${iommuCount} IOMMU groups exposed` : 'No IOMMU groups exposed in /sys/kernel/iommu_groups',
      checkedAt,
    },
    {
      id: 'postgresql',
      name: 'PostgreSQL Authoritative DB',
      category: 'database',
      tier: 'core',
      available: pgConfigured,
      reason: pgConfigured
        ? 'SPARKVE_DATABASE_URL configured (pgx/v5 driver wired)'
        : 'SPARKVE_DATABASE_URL not configured — using atomic local JSON store',
      checkedAt,
    },
    {
      id: 'etcd',
      name: 'etcd / Raft Consensus Endpoints',
      category: 'database',
      tier: 'cluster',
      available: etcdConfigured,
      reason: etcdConfigured
        ? 'SPARKVE_ETCD_ENDPOINTS configured'
        : 'SPARKVE_ETCD_ENDPOINTS not configured — standalone single-host control plane',
      checkedAt,
    },
    {
      id: 'docker',
      name: 'Docker Engine / Swarm CLI',
      category: 'orchestrator',
      tier: 'optional',
      available: Boolean(dockerBin),
      path: dockerBin ?? undefined,
      reason: dockerBin ? `Found executable at ${dockerBin}` : 'docker binary not installed in PATH',
      checkedAt,
    },
    {
      id: 'podman',
      name: 'Podman Container Engine',
      category: 'orchestrator',
      tier: 'optional',
      available: Boolean(podmanBin),
      path: podmanBin ?? undefined,
      reason: podmanBin ? `Found executable at ${podmanBin}` : 'podman binary not installed in PATH',
      checkedAt,
    },
    {
      id: 'vagrant',
      name: 'Vagrant VM Orchestrator',
      category: 'orchestrator',
      tier: 'optional',
      available: Boolean(vagrantBin),
      path: vagrantBin ?? undefined,
      reason: vagrantBin ? `Found executable at ${vagrantBin}` : 'vagrant binary not installed in PATH',
      checkedAt,
    },
    {
      id: 'kubernetes',
      name: 'Kubernetes CLI / k3s',
      category: 'orchestrator',
      tier: 'optional',
      available: Boolean(kubectlBin) || Boolean(k3sBin),
      path: kubectlBin ?? k3sBin ?? undefined,
      reason: kubectlBin || k3sBin ? `Found ${kubectlBin ?? k3sBin}` : 'kubectl and k3s binaries not installed in PATH',
      checkedAt,
    },
    {
      id: 'ceph_cli',
      name: 'Ceph Admin CLI / cephadm',
      category: 'storage',
      tier: 'cluster',
      available: Boolean(cephBin) || Boolean(cephadmBin),
      path: cephBin ?? cephadmBin ?? undefined,
      reason: cephBin || cephadmBin ? `Found ${cephBin ?? cephadmBin}` : 'ceph and cephadm binaries not installed in PATH',
      checkedAt,
    },
    {
      id: 'vma',
      name: 'Proxmox VMA Archive Extractor',
      category: 'integration',
      tier: 'integration',
      available: true,
      path: vmaBin ?? 'builtin:internal/vma',
      reason: vmaBin
        ? `Found executable at ${vmaBin} (native Go VMA decoder also built in)`
        : 'Native Go VMA header/cluster decoder built in (external vma CLI optional)',
      checkedAt,
    },
    {
      id: 'zstd',
      name: 'Zstandard Compression (zstd)',
      category: 'storage',
      tier: 'core',
      available: Boolean(zstdBin),
      path: zstdBin ?? undefined,
      reason: zstdBin ? `Found executable at ${zstdBin}` : 'zstd binary not installed in PATH',
      checkedAt,
    },
    {
      id: 'nftables',
      name: 'nftables Packet Filter (nft)',
      category: 'security',
      tier: 'core',
      available: Boolean(nftBin),
      path: nftBin ?? undefined,
      reason: nftBin ? `Found executable at ${nftBin}` : 'nft binary not installed in PATH',
      checkedAt,
    },
    {
      id: 'govc',
      name: 'VMware vSphere CLI (govc)',
      category: 'integration',
      tier: 'integration',
      available: Boolean(govcBin),
      path: govcBin ?? undefined,
      reason: govcBin ? `Found executable at ${govcBin}` : 'govc binary not installed in PATH',
      checkedAt,
    },
    {
      id: 'virt_v2v',
      name: 'VMware Conversion Engine (virt-v2v)',
      category: 'integration',
      tier: 'integration',
      available: Boolean(v2vBin),
      path: v2vBin ?? undefined,
      reason: v2vBin ? `Found executable at ${v2vBin}` : 'virt-v2v binary not installed in PATH',
      checkedAt,
    },
    {
      id: 'apt',
      name: 'Debian Package Manager (apt-get)',
      category: 'cluster',
      tier: 'core',
      available: Boolean(aptBin),
      path: aptBin ?? undefined,
      reason: aptBin ? `Found executable at ${aptBin}` : 'apt-get not found in PATH',
      checkedAt,
    },
  ];
}

const SUBSYSTEM_CACHE_TTL_MS = 30_000;
let cachedSubsystems: { atMs: number; items: TieredSubsystemStatus[] } | null = null;

function getCachedSubsystems(checkedAt: string): TieredSubsystemStatus[] {
  const nowMs = Date.now();
  if (cachedSubsystems && nowMs - cachedSubsystems.atMs < SUBSYSTEM_CACHE_TTL_MS) {
    return cachedSubsystems.items;
  }
  const items = probeSubsystems(checkedAt);
  cachedSubsystems = { atMs: nowMs, items };
  return items;
}

export class HostCollector {
  private prevCpu: CpuStatSnapshot | null = null;
  private prevNet: NetSnapshot | null = null;
  private readonly history: TelemetryPoint[] = [];
  private readonly maxHistory = 30;

  public discoverHost(): HostDiscovery {
    const checkedAt = new Date().toISOString();
    const warnings: string[] = [];

    const osReleaseRaw = readTextSafe('/etc/os-release') ?? '';
    const osRel = parseOsRelease(osReleaseRaw);

    const cpuInfoRaw = readTextSafe('/proc/cpuinfo') ?? '';
    const parsedCpu = parseCpuInfoFlags(cpuInfoRaw);
    const cpus = os.cpus();
    const cpuModel = parsedCpu.model !== 'Unknown CPU' ? parsedCpu.model : cpus[0]?.model || 'Unknown CPU';
    const virtExtension: 'vmx' | 'svm' | 'none' = parsedCpu.flags.includes('vmx')
      ? 'vmx'
      : parsedCpu.flags.includes('svm')
        ? 'svm'
        : 'none';

    const memRaw = readTextSafe('/proc/meminfo');
    const mem = memRaw
      ? parseMeminfo(memRaw)
      : { totalBytes: os.totalmem(), availableBytes: os.freemem() };

    let rootDiskTotalBytes: number | null = null;
    let rootDiskUsedBytes: number | null = null;
    let rootDiskAvailBytes: number | null = null;
    try {
      const stat = fs.statfsSync('/');
      const total = stat.bsize * stat.blocks;
      const avail = stat.bsize * stat.bavail;
      const free = stat.bsize * stat.bfree;
      rootDiskTotalBytes = total;
      rootDiskAvailBytes = avail;
      rootDiskUsedBytes = Math.max(0, total - free);
    } catch {
      warnings.push('Unable to inspect root filesystem capacity via statfsSync.');
    }

    const netDevRaw = readTextSafe('/proc/net/dev') ?? '';
    const netStats = parseProcNetDev(netDevRaw);
    const osIfaces = os.networkInterfaces();
    const interfaces: HostNetworkInterface[] = [];
    for (const [name, list] of Object.entries(osIfaces)) {
      if (!list || list.length === 0) continue;
      const stat = netStats.get(name) ?? { rxBytes: 0, txBytes: 0, rxErrors: 0, txErrors: 0 };
      interfaces.push({
        name,
        addresses: list.map((a) => `${a.address}/${a.cidr?.split('/')[1] ?? (a.family === 'IPv4' ? '32' : '128')}`),
        mac: list[0].mac,
        internal: list[0].internal,
        rxBytes: stat.rxBytes,
        txBytes: stat.txBytes,
        rxErrors: stat.rxErrors,
        txErrors: stat.txErrors,
      });
    }

    const subsystems = getCachedSubsystems(checkedAt);
    const kvmReady = subsystems.find((s) => s.id === 'kvm')?.available ?? false;
    const qemuReady = subsystems.find((s) => s.id === 'qemu')?.available ?? false;
    const libvirtReady = subsystems.find((s) => s.id === 'libvirt')?.available ?? false;
    const hypervisorAvailable = kvmReady && qemuReady && libvirtReady;

    if (!hypervisorAvailable) {
      warnings.push('Hypervisor execution runtime (KVM + QEMU + libvirt) is unavailable on this host. VM lifecycle, live migration, and backup execution return 503 Service Unavailable.');
    }

    const load = os.loadavg();
    return {
      hostname: os.hostname(),
      osName: osRel.name,
      osId: osRel.id,
      osVersion: osRel.version,
      kernel: os.release(),
      arch: os.arch(),
      cpuModel,
      cpuCores: Math.max(1, cpus.length),
      cpuFlags: parsedCpu.flags.slice(0, 48),
      virtCapable: virtExtension !== 'none',
      virtExtension,
      memoryTotalBytes: mem.totalBytes,
      memoryAvailableBytes: mem.availableBytes,
      rootDiskTotalBytes,
      rootDiskUsedBytes,
      rootDiskAvailBytes,
      uptimeSeconds: Math.floor(os.uptime()),
      loadAverage: [
        Math.round((load[0] ?? 0) * 100) / 100,
        Math.round((load[1] ?? 0) * 100) / 100,
        Math.round((load[2] ?? 0) * 100) / 100,
      ],
      interfaces,
      subsystems,
      hypervisorAvailable,
      sampledAt: checkedAt,
      warnings,
    };
  }

  public sampleTelemetry(): TelemetryPoint {
    const now = new Date();
    const label = `${String(now.getHours()).padStart(2, '0')}:${String(now.getMinutes()).padStart(2, '0')}:${String(now.getSeconds()).padStart(2, '0')}`;

    // Real CPU utilization delta from /proc/stat
    let cpuPct = 0;
    const statRaw = readTextSafe('/proc/stat');
    const curCpu = statRaw ? parseProcStatCpu(statRaw) : null;
    if (curCpu && this.prevCpu) {
      const totalDelta = curCpu.total - this.prevCpu.total;
      const idleDelta = curCpu.idle - this.prevCpu.idle;
      if (totalDelta > 0) {
        cpuPct = Math.round(Math.max(0, Math.min(100, ((totalDelta - idleDelta) / totalDelta) * 100)) * 10) / 10;
      }
    } else {
      // Fallback solely to real kernel loadavg / core ratio on first sample (never random)
      const load1 = os.loadavg()[0] ?? 0;
      const cores = Math.max(1, os.cpus().length);
      cpuPct = Math.round(Math.max(0, Math.min(100, (load1 / cores) * 100)) * 10) / 10;
    }
    if (curCpu) this.prevCpu = curCpu;

    // Real Memory % from /proc/meminfo
    const memRaw = readTextSafe('/proc/meminfo');
    const mem = memRaw
      ? parseMeminfo(memRaw)
      : { totalBytes: os.totalmem(), availableBytes: os.freemem() };
    const usedBytes = Math.max(0, mem.totalBytes - mem.availableBytes);
    const memoryPct = mem.totalBytes > 0 ? Math.round((usedBytes / mem.totalBytes) * 1000) / 10 : 0;

    // Real physical/non-virtual network RX/TX delta in Mbps from /proc/net/dev
    const netRaw = readTextSafe('/proc/net/dev') ?? '';
    const netMap = parseProcNetDev(netRaw);
    let rxTotal = 0;
    let txTotal = 0;
    for (const [iface, counters] of netMap.entries()) {
      if (
        iface === 'lo' ||
        iface.startsWith('veth') ||
        iface.startsWith('docker') ||
        iface.startsWith('br-')
      ) {
        continue;
      }
      rxTotal += counters.rxBytes;
      txTotal += counters.txBytes;
    }
    const nowMs = performance.now();
    let netRxMbps = 0;
    let netTxMbps = 0;
    if (this.prevNet && nowMs > this.prevNet.timestampMs) {
      const elapsedSec = (nowMs - this.prevNet.timestampMs) / 1000;
      const rxDelta = Math.max(0, rxTotal - this.prevNet.rxBytes);
      const txDelta = Math.max(0, txTotal - this.prevNet.txBytes);
      netRxMbps = Math.round(((rxDelta * 8) / elapsedSec / 1_000_000) * 100) / 100;
      netTxMbps = Math.round(((txDelta * 8) / elapsedSec / 1_000_000) * 100) / 100;
    }
    this.prevNet = { timestampMs: nowMs, rxBytes: rxTotal, txBytes: txTotal };

    const point: TelemetryPoint = {
      time: label,
      cpuPct,
      memoryPct,
      netRxMbps,
      netTxMbps,
      // Explicitly unavailable when host exposes no hypervisor block latency / diskstats
      diskIops: null,
      readLatencyMs: null,
      writeLatencyMs: null,
      cpuReadyMs: null,
    };

    this.history.push(point);
    if (this.history.length > this.maxHistory) {
      this.history.shift();
    }
    return point;
  }

  public getTelemetryHistory(): TelemetryPoint[] {
    if (this.history.length === 0) {
      this.sampleTelemetry();
    }
    return [...this.history];
  }

  public buildLocalNodeSnapshot(discovery?: HostDiscovery): ClusterNode {
    const info = discovery ?? this.discoverHost();
    const latest = this.history[this.history.length - 1] ?? this.sampleTelemetry();
    const primaryIface = info.interfaces.find((i) => !i.internal && i.addresses.some((a) => !a.includes(':')));
    const primaryIp = primaryIface?.addresses.find((a) => !a.includes(':'))?.split('/')[0] ?? '127.0.0.1';
    const memTotalGb = Math.round((info.memoryTotalBytes / 1024 ** 3) * 10) / 10;
    const memUsedGb = Math.round((Math.max(0, info.memoryTotalBytes - info.memoryAvailableBytes) / 1024 ** 3) * 10) / 10;
    const storageTotalTb = info.rootDiskTotalBytes !== null ? Math.round((info.rootDiskTotalBytes / 1024 ** 4) * 1000) / 1000 : 0;
    const storageUsedTb = info.rootDiskUsedBytes !== null ? Math.round((info.rootDiskUsedBytes / 1024 ** 4) * 1000) / 1000 : 0;
    const qemuSub = info.subsystems.find((s) => s.id === 'qemu');

    return {
      id: info.hostname,
      hostname: info.hostname,
      role: 'Control Plane Host',
      ip: primaryIp,
      status: 'online',
      os: info.osName,
      kernel: info.kernel,
      qemuVersion: qemuSub?.available ? 'installed (unprobed version)' : 'unavailable',
      cpuModel: info.cpuModel,
      cpuCores: info.cpuCores,
      cpuUsagePct: latest.cpuPct,
      memoryTotalGb: memTotalGb,
      memoryUsedGb: memUsedGb,
      storageTotalTb,
      storageUsedTb,
      uptimeSeconds: info.uptimeSeconds,
      quorumVotes: 1,
      haState: 'standalone',
      fenceAgent: info.subsystems.find((s) => s.id === 'ipmi')?.available ? 'ipmi-lanplus' : 'unavailable',
      temperatureC: null,
      loadAverage: info.loadAverage,
      nicSpeedGbps: null,
    };
  }
}
