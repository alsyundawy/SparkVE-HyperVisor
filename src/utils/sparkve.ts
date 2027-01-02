import type {
  ClusterNode,
  IPPool,
  NetworkBridge,
  RBACAction,
  Role,
  StoragePool,
  VMInstance,
  WidgetConfig,
} from '../types/sparkve';

export const ROLE_PERMISSIONS: Record<Role, RBACAction[]> = {
  SuperAdmin: [
    'cluster:read',
    'cluster:manage',
    'vm:read',
    'vm:operate',
    'vm:create',
    'vm:delete',
    'vm:migrate',
    'storage:manage',
    'network:manage',
    'backup:manage',
    'rbac:manage',
  ],
  ClusterAdmin: [
    'cluster:read',
    'cluster:manage',
    'vm:read',
    'vm:operate',
    'vm:create',
    'vm:delete',
    'vm:migrate',
    'storage:manage',
    'network:manage',
    'backup:manage',
  ],
  VMOperator: [
    'cluster:read',
    'vm:read',
    'vm:operate',
    'vm:create',
    'vm:migrate',
  ],
  Auditor: ['cluster:read', 'vm:read'],
};

export function hasPermission(role: Role, action: RBACAction): boolean {
  return ROLE_PERMISSIONS[role]?.includes(action) ?? false;
}

export function formatUptime(seconds: number): string {
  if (!Number.isFinite(seconds) || seconds <= 0) return '0m';
  const days = Math.floor(seconds / 86400);
  const hours = Math.floor((seconds % 86400) / 3600);
  const mins = Math.floor((seconds % 3600) / 60);
  if (days > 0) return `${days}d ${hours}h`;
  if (hours > 0) return `${hours}h ${mins}m`;
  return `${mins}m`;
}

export function formatPercent(used: number, total: number): number {
  if (!Number.isFinite(used) || !Number.isFinite(total) || total <= 0) return 0;
  return Math.min(100, Math.max(0, Math.round((used / total) * 1000) / 10));
}

export function calculateClusterSummary(
  nodes: ClusterNode[],
  instances: VMInstance[],
  storages: StoragePool[],
) {
  const onlineNodes = nodes.filter((n) => n.status === 'online').length;
  const totalCores = nodes.reduce((acc, n) => acc + n.cpuCores, 0);
  const weightedCpu =
    totalCores > 0
      ? nodes.reduce((acc, n) => acc + n.cpuUsagePct * n.cpuCores, 0) / totalCores
      : 0;
  const memoryTotalGb = nodes.reduce((acc, n) => acc + n.memoryTotalGb, 0);
  const memoryUsedGb = nodes.reduce((acc, n) => acc + n.memoryUsedGb, 0);
  const storageTotalGb = storages.reduce((acc, s) => acc + s.totalGb, 0);
  const storageUsedGb = storages.reduce((acc, s) => acc + s.usedGb, 0);
  const runningVms = instances.filter((vm) => vm.status === 'running').length;
  const haProtectedVms = instances.filter((vm) => vm.haEnabled).length;
  const totalVcpus = instances.reduce((acc, vm) => acc + vm.vcpus, 0);
  const overcommitRatio = totalCores > 0 ? Math.round((totalVcpus / totalCores) * 100) / 100 : 0;
  const quorumVotes = nodes.filter((n) => n.status !== 'offline').reduce((a, n) => a + n.quorumVotes, 0);
  const quorumTotal = nodes.reduce((a, n) => a + n.quorumVotes, 0);

  return {
    onlineNodes,
    totalNodes: nodes.length,
    totalCores,
    cpuUsagePct: Math.round(weightedCpu * 10) / 10,
    memoryTotalGb,
    memoryUsedGb: Math.round(memoryUsedGb * 10) / 10,
    memoryPct: formatPercent(memoryUsedGb, memoryTotalGb),
    storageTotalTb: Math.round((storageTotalGb / 1024) * 100) / 100,
    storageUsedTb: Math.round((storageUsedGb / 1024) * 100) / 100,
    storagePct: formatPercent(storageUsedGb, storageTotalGb),
    runningVms,
    totalVms: instances.length,
    haProtectedVms,
    overcommitRatio,
    quorumVotes,
    quorumTotal,
    quorumHealthy: quorumVotes > quorumTotal / 2,
  };
}

export function generateMacAddress(seedHex: string, existingMacs: string[]): string {
  const clean = seedHex.replace(/[^0-9a-fA-F]/g, '').padEnd(6, 'a').slice(0, 6).toUpperCase();
  const existing = new Set(existingMacs.map((m) => m.toUpperCase()));
  for (let i = 0; i < 256; i++) {
    const suffix = i.toString(16).padStart(2, '0').toUpperCase();
    // Locally administered unicast OUI prefix 52:54:00 (QEMU/KVM standard)
    const candidate = `52:54:00:${clean.slice(0, 2)}:${clean.slice(2, 4)}:${suffix}`;
    if (!existing.has(candidate)) {
      return candidate;
    }
  }
  return `52:54:00:${clean.slice(0, 2)}:${clean.slice(2, 4)}:FF`;
}

export function validateNewVMInput(input: {
  name: string;
  vcpus: number;
  memoryGb: number;
  diskGb: number;
  vlan: number;
}): Record<string, string> {
  const errors: Record<string, string> = {};
  const trimmedName = input.name.trim();
  if (!trimmedName) {
    errors.name = 'VM hostname is required.';
  } else if (!/^[a-zA-Z0-9][a-zA-Z0-9.-]{1,61}$/.test(trimmedName) || trimmedName.includes('..')) {
    errors.name = 'Use 2–62 letters, numbers, hyphens, or single dots (no "..").';
  }
  if (!Number.isInteger(input.vcpus) || input.vcpus < 1 || input.vcpus > 128) {
    errors.vcpus = 'vCPUs must be between 1 and 128.';
  }
  if (!Number.isInteger(input.memoryGb) || input.memoryGb < 1 || input.memoryGb > 1024) {
    errors.memoryGb = 'Memory must be between 1 and 1024 GB.';
  }
  if (!Number.isInteger(input.diskGb) || input.diskGb < 10 || input.diskGb > 16384) {
    errors.diskGb = 'Disk size must be between 10 and 16,384 GB.';
  }
  if (!Number.isInteger(input.vlan) || input.vlan < 0 || input.vlan > 4094) {
    errors.vlan = 'VLAN tag must be between 0 (untagged) and 4094.';
  }
  return errors;
}

export function ipPoolUtilization(pool: IPPool): { assigned: number; free: number; pct: number } {
  const assigned = Object.keys(pool.assignedIps).length;
  const free = Math.max(0, pool.totalIps - assigned);
  return { assigned, free, pct: formatPercent(assigned, pool.totalIps) };
}

export function filterInstances(
  instances: VMInstance[],
  query: string,
  statusFilter: string,
  nodeFilter: string,
): VMInstance[] {
  const q = query.trim().toLowerCase();
  return instances.filter((vm) => {
    if (statusFilter !== 'all' && vm.status !== statusFilter) return false;
    if (nodeFilter !== 'all' && vm.nodeId !== nodeFilter) return false;
    if (!q) return true;
    return (
      vm.name.toLowerCase().includes(q) ||
      String(vm.vmid).includes(q) ||
      vm.ipAddress.toLowerCase().includes(q) ||
      vm.osType.toLowerCase().includes(q) ||
      vm.tags.some((t) => t.toLowerCase().includes(q))
    );
  });
}

export function isValidCidr(value: string): boolean {
  const trimmed = value.trim();
  const slash = trimmed.indexOf('/');
  if (slash === -1 || trimmed.indexOf('/', slash + 1) !== -1) return false;
  const addr = trimmed.slice(0, slash);
  const prefixStr = trimmed.slice(slash + 1);
  if (!/^\d+$/.test(prefixStr)) return false;
  const prefix = Number(prefixStr);

  // IPv4 strict check
  if (addr.includes('.')) {
    const octets = addr.split('.');
    if (octets.length !== 4) return false;
    if (!octets.every((o) => /^\d{1,3}$/.test(o) && Number(o) >= 0 && Number(o) <= 255)) return false;
    return prefix >= 0 && prefix <= 32;
  }

  // IPv6 check (compressed or full hex groups)
  if (addr.includes(':')) {
    if (!/^[0-9a-fA-F:]+$/.test(addr) || addr.includes(':::')) return false;
    const parts = addr.split('::');
    if (parts.length > 2) return false;
    const left = parts[0] ? parts[0].split(':') : [];
    const right = parts.length === 2 && parts[1] ? parts[1].split(':') : [];
    const groups = [...left, ...right];
    if (!groups.every((g) => g.length >= 1 && g.length <= 4)) return false;
    if (parts.length === 1 ? groups.length !== 8 : groups.length >= 8) return false;
    return prefix >= 0 && prefix <= 128;
  }
  return false;
}

export function buildCsvReport(instances: VMInstance[]): string {
  const escape = (v: string | number | boolean) => {
    const str = String(v);
    // Neutralize CSV formula injection for spreadsheet apps
    const safe = /^[=+\-@\t\r]/.test(str) ? `'${str}` : str;
    return `"${safe.replace(/"/g, '""')}"`;
  };
  const header = ['VMID', 'Name', 'Node', 'Status', 'OS', 'vCPUs', 'MemoryGB', 'DiskGB', 'Format', 'IP', 'CPU%', 'IOPS', 'HA'];
  const rows = instances.map((vm) => [
    vm.vmid,
    vm.name,
    vm.nodeId,
    vm.status,
    vm.osType,
    vm.vcpus,
    vm.memoryGb,
    vm.diskGb,
    vm.diskFormat,
    vm.ipAddress,
    vm.cpuUsagePct,
    vm.diskIops,
    vm.haEnabled ? 'yes' : 'no',
  ]);
  return [header.map(escape).join(','), ...rows.map((r) => r.map(escape).join(','))].join('\n');
}

export const DEFAULT_WIDGETS: WidgetConfig[] = [
  { id: 'kpis', label: 'Cluster KPI Summary', visible: true, order: 0 },
  { id: 'telemetry', label: 'Compute & Memory Telemetry', visible: true, order: 1 },
  { id: 'network', label: 'Network & Storage Throughput', visible: true, order: 2 },
  { id: 'nodes', label: 'Hypervisor Node Health', visible: true, order: 3 },
  { id: 'workloads', label: 'Active Workloads Snapshot', visible: true, order: 4 },
  { id: 'audit', label: 'Recent Audit Events', visible: true, order: 5 },
];

export function reorderWidgets(widgets: WidgetConfig[], id: string, direction: 'up' | 'down'): WidgetConfig[] {
  const sorted = [...widgets].sort((a, b) => a.order - b.order);
  const idx = sorted.findIndex((w) => w.id === id);
  if (idx === -1) return sorted;
  const swapIdx = direction === 'up' ? idx - 1 : idx + 1;
  if (swapIdx < 0 || swapIdx >= sorted.length) return sorted;
  const next = [...sorted];
  const temp = next[idx];
  next[idx] = next[swapIdx];
  next[swapIdx] = temp;
  return next.map((w, i) => ({ ...w, order: i }));
}

export function sanitizeImageFilename(filename: string): string | null {
  const trimmed = filename.trim();
  if (!trimmed || trimmed.includes('..') || trimmed.includes('/') || trimmed.includes('\\')) {
    return null;
  }
  if (!/^[a-zA-Z0-9][a-zA-Z0-9._-]{2,118}\.(iso|qcow2|raw|img)$/i.test(trimmed)) {
    return null;
  }
  return trimmed;
}

export function calculateIPPoolStats(pool: IPPool): {
  id: string;
  name: string;
  totalIps: number;
  assignedCount: number;
  availableCount: number;
  utilizationPct: number;
  enabled: boolean;
} {
  const util = ipPoolUtilization(pool);
  return {
    id: pool.id,
    name: pool.name,
    totalIps: pool.totalIps,
    assignedCount: util.assigned,
    availableCount: util.free,
    utilizationPct: util.pct,
    enabled: pool.enabled,
  };
}

export function generateInterfacesConfig(networks: NetworkBridge[], nodeFilter?: string): string {
  const safeSlaveRe = /^[a-zA-Z0-9._-]{1,15}$/;
  const safeNetNameRe = /^(vmbr|bond|vlan)[0-9]{1,4}(\.[0-9]{1,4})?$/;
  const isValidIp = (value: string): boolean => {
    const trimmed = value.trim();
    if (/^\d{1,3}(\.\d{1,3}){3}$/.test(trimmed)) {
      return trimmed.split('.').every((o) => Number(o) >= 0 && Number(o) <= 255);
    }
    if (trimmed.includes(':')) {
      return /^[0-9a-fA-F:]+$/.test(trimmed) && isValidCidr(`${trimmed}/128`);
    }
    return false;
  };
  const sanitizeLine = (s: string) => s.replace(/[\r\n]+/g, ' ').trim();

  const selected = nodeFilter ? networks.filter((n) => n.nodeId === nodeFilter) : networks;
  const header = [
    '# /etc/network/interfaces — generated by SparkVE-HyperVisor control plane\n# Persistent Debian 13/14 bridge, LACP bond, and VLAN configuration',
    'auto lo\niface lo inet loopback',
  ];

  const blocks = selected
    .filter((net) => safeNetNameRe.test(net.name))
    .map((net) => {
      const comment = sanitizeLine(net.comment);
      const nodeId = sanitizeLine(net.nodeId);
      const lines = [`# ${net.name} (${nodeId})${comment ? ` — ${comment}` : ''}`, `auto ${net.name}`];
      const hasStatic = isValidCidr(net.cidr);
      const family = hasStatic && net.cidr.includes(':') ? 'inet6' : 'inet';
      lines.push(`iface ${net.name} ${family} ${hasStatic ? 'static' : 'manual'}`);
      if (hasStatic) {
        lines.push(`\taddress ${net.cidr.trim()}`);
        const gw = net.gateway.trim();
        if (gw && gw !== '-' && isValidIp(gw)) {
          lines.push(`\tgateway ${gw}`);
        }
      }
      const safeSlaves = net.slaves.map((s) => s.trim()).filter((s) => safeSlaveRe.test(s));
      if (net.type === 'bridge') {
        lines.push(`\tbridge-ports ${safeSlaves.join(' ') || 'none'}`);
        lines.push('\tbridge-stp off');
        lines.push('\tbridge-fd 0');
        if (net.vlanId && net.vlanId > 0) {
          lines.push('\tbridge-vlan-aware yes');
          lines.push(`\tbridge-pvid ${net.vlanId}`);
        }
      } else if (net.type === 'bond') {
        lines.push(`\tbond-slaves ${safeSlaves.join(' ') || 'none'}`);
        lines.push('\tbond-miimon 100');
        lines.push('\tbond-mode 802.3ad');
        lines.push('\tbond-xmit-hash-policy layer3+4');
      } else if (net.type === 'vlan' && net.vlanId && net.vlanId > 0) {
        lines.push(`\tvlan-raw-device ${safeSlaves[0] || 'bond0'}`);
        lines.push(`\tvlan-id ${net.vlanId}`);
      }
      lines.push(`\tmtu ${net.mtu}`);
      return lines.join('\n');
    });

  return [...header, ...blocks].join('\n\n') + '\n';
}

export function isValidPortSpec(port: string): boolean {
  const trimmed = port.trim();
  if (!trimmed || trimmed === 'any' || trimmed === '*') return true;
  if (trimmed.length > 64) return false;
  if (!/^[0-9]{1,5}(-[0-9]{1,5})?(,[0-9]{1,5}(-[0-9]{1,5})?)*$/.test(trimmed)) return false;
  for (const token of trimmed.split(',')) {
    if (token.includes('-')) {
      const [s, e] = token.split('-', 2);
      const start = Number(s);
      const end = Number(e);
      if (start < 1 || end > 65535 || start >= end) return false;
    } else {
      const n = Number(token);
      if (n < 1 || n > 65535) return false;
    }
  }
  return true;
}

export function validateFirewallRule(rule: {
  name: string;
  protocol: string;
  port: string;
  sourceCidr: string;
  destCidr: string;
}): Record<string, string> {
  const errors: Record<string, string> = {};
  if (rule.name.trim().length < 2 || rule.name.trim().length > 64) {
    errors.name = 'Rule name must be 2–64 characters.';
  }
  if (!['tcp', 'udp', 'icmp', 'all'].includes(rule.protocol)) {
    errors.protocol = 'Protocol must be tcp, udp, icmp, or all.';
  }
  if (rule.protocol !== 'icmp' && rule.protocol !== 'all' && !isValidPortSpec(rule.port)) {
    errors.port = 'Use "any", a port (1–65535), or a range like 8000-8080.';
  }
  if (rule.sourceCidr.trim() && rule.sourceCidr.trim() !== 'any' && !isValidCidr(rule.sourceCidr)) {
    errors.sourceCidr = 'Source must be "any" or a valid IPv4/IPv6 CIDR.';
  }
  if (rule.destCidr.trim() && rule.destCidr.trim() !== 'any' && !isValidCidr(rule.destCidr)) {
    errors.destCidr = 'Destination must be "any" or a valid IPv4/IPv6 CIDR.';
  }
  return errors;
}

export function generateNftablesConfig(
  rules: Array<{
    name: string;
    direction: 'in' | 'out' | 'forward';
    protocol: 'tcp' | 'udp' | 'icmp' | 'all';
    port: string;
    sourceCidr: string;
    destCidr: string;
    action: 'accept' | 'drop' | 'reject';
    enabled: boolean;
    comment: string;
  }>,
): string {
  const header = [
    '#!/usr/sbin/nft -f',
    '# /etc/nftables.conf — generated by SparkVE-HyperVisor control plane (preview only, not applied)',
    '# Scoped flush preserves host Docker/Podman/libvirt nftables tables.',
    'table inet sparkve_firewall {}',
    'flush table inet sparkve_firewall',
    '',
    'table inet sparkve_firewall {',
  ];

  const renderChain = (dir: 'in' | 'out' | 'forward', chainName: string, hook: string) => {
    const chainRules = rules.filter((r) => r.enabled && r.direction === dir);
    const lines = [
      `\tchain ${chainName} {`,
      `\t\ttype filter hook ${hook} priority 0; policy accept;`,
    ];
    for (const r of chainRules) {
      const parts: string[] = [];
      const src = r.sourceCidr.trim();
      const dst = r.destCidr.trim();
      if (src && src !== 'any') parts.push(`${src.includes(':') ? 'ip6' : 'ip'} saddr ${src}`);
      if (dst && dst !== 'any') parts.push(`${dst.includes(':') ? 'ip6' : 'ip'} daddr ${dst}`);
      if (r.protocol !== 'all') {
        parts.push(r.protocol);
        const port = r.port.trim();
        if ((r.protocol === 'tcp' || r.protocol === 'udp') && port && port !== 'any' && port !== '*') {
          parts.push(`dport ${port.includes(',') ? `{ ${port} }` : port}`);
        }
      }
      parts.push(r.action);
      const commentRaw = r.comment?.trim() ? `${r.name}: ${r.comment.trim()}` : r.name;
      const safeComment = commentRaw.replace(/["\\\r\n]/g, '');
      lines.push(`\t\t${parts.join(' ')} comment "${safeComment}"`);
    }
    lines.push('\t}');
    return lines.join('\n');
  };

  return [
    ...header,
    renderChain('in', 'input', 'input'),
    renderChain('forward', 'forward', 'forward'),
    renderChain('out', 'output', 'output'),
    '}',
    '',
  ].join('\n');
}

function parseIpv6Groups(addr: string): number[] | null {
  if (!/^[0-9a-f:]+$/.test(addr) || addr.includes(':::')) return null;
  const halves = addr.split('::');
  if (halves.length > 2) return null;
  const left = halves[0] ? halves[0].split(':') : [];
  const right = halves.length === 2 && halves[1] ? halves[1].split(':') : [];
  if ([...left, ...right].some((g) => g.length < 1 || g.length > 4)) return null;
  const missing = 8 - (left.length + right.length);
  if (halves.length === 1 ? missing !== 0 : missing < 1) return null;
  const full = halves.length === 2 ? [...left, ...Array<string>(missing).fill('0'), ...right] : left;
  return full.map((g) => Number.parseInt(g, 16));
}

export function isDisallowedProbeHost(hostname: string): boolean {
  const raw = hostname.trim().toLowerCase().replace(/^\[|\]$/g, '').replace(/\.+$/, '');
  if (
    !raw ||
    raw === 'localhost' ||
    raw.endsWith('.localhost') ||
    raw.endsWith('.local') ||
    raw.endsWith('.internal') ||
    raw === '0.0.0.0' ||
    raw === '::1' ||
    raw === '::' ||
    raw.startsWith('::ffff:') ||
    raw.includes(':ffff:')
  ) {
    return true;
  }
  const h = raw;
  const ipv4 = /^(\d{1,3})\.(\d{1,3})\.(\d{1,3})\.(\d{1,3})$/.exec(h);
  if (ipv4) {
    const a = Number(ipv4[1]);
    const b = Number(ipv4[2]);
    const c = Number(ipv4[3]);
    if (a === 127 || a === 10 || a === 0) return true;
    if (a === 169 && b === 254) return true;
    if (a === 172 && b >= 16 && b <= 31) return true;
    if (a === 192 && b === 168) return true;
    if (a === 100 && b >= 64 && b <= 127) return true;
    // Block TEST-NET-1/2/3 (RFC 5737), 192.0.0.0/24, 192.88.99.0/24, and benchmarking space (RFC 2544) from SSRF probes.
    if (a === 192 && b === 0 && c === 0) return true;
    if (a === 192 && b === 0 && c === 2) return true;
    if (a === 192 && b === 88 && c === 99) return true;
    if (a === 198 && b === 51 && c === 100) return true;
    if (a === 203 && b === 0 && c === 113) return true;
    if (a === 198 && (b === 18 || b === 19)) return true;
    if (a >= 224) return true;
  }
  if (h.includes(':')) {
    const v6 = parseIpv6Groups(h);
    if (v6) {
      // Unspecified (::), loopback (::1), and IPv4-compatible (::/96)
      if (v6.slice(0, 6).every((g) => g === 0)) return true;
      // Link-local fe80::/10, ULA fc00::/7, multicast ff00::/8
      if ((v6[0] & 0xffc0) === 0xfe80 || (v6[0] & 0xfe00) === 0xfc00 || (v6[0] & 0xff00) === 0xff00) return true;
      // Teredo (2001::/32), NAT64 (64:ff9b::/96, 64:ff9b:1::/48), 6to4 (2002::/16), RFC 3849 docs (2001:db8::/32), 3fff::/20
      if (
        (v6[0] === 0x2001 && v6[1] === 0x0000) ||
        (v6[0] === 0x0064 && v6[1] === 0xff9b) ||
        v6[0] === 0x2002 ||
        (v6[0] === 0x2001 && v6[1] === 0x0db8) ||
        (v6[0] === 0x3fff && (v6[1] & 0xf000) === 0x0000)
      ) {
        return true;
      }
    } else if (
      h.startsWith('fe80:') ||
      h.startsWith('fc') ||
      h.startsWith('fd') ||
      h.startsWith('ff') ||
      h.startsWith('::')
    ) {
      return true;
    }
  }
  return false;
}

export function validateIntegrationEndpointUrl(rawUrl: string): { valid: boolean; reason?: string; normalized?: string } {
  let parsed: URL;
  try {
    parsed = new URL(rawUrl.trim());
  } catch {
    return { valid: false, reason: 'Provide a valid HTTP or HTTPS URL.' };
  }
  if (parsed.protocol !== 'https:' && parsed.protocol !== 'http:') {
    return { valid: false, reason: 'Only https:// and http:// endpoints are allowed.' };
  }
  if (parsed.username || parsed.password) {
    return { valid: false, reason: 'Do not embed credentials inside the endpoint URL.' };
  }
  return { valid: true, normalized: parsed.origin + parsed.pathname.replace(/\/+$/, '') };
}

export function isSafeVmaFilename(inputPath: string): boolean {
  const trimmed = inputPath.trim();
  if (!trimmed || trimmed.startsWith('/') || trimmed.includes('\0') || trimmed.includes('..') || trimmed.includes('\\')) {
    return false;
  }
  return /\.(vma|vma\.zst|vma\.gz|vma\.lzo)$/i.test(trimmed);
}

export function validateOrchestratorInput(input: {
  name: string;
  primaryCount: number;
  workerCount: number;
  primaryVcpus: number;
  primaryMemoryGb: number;
  primaryDiskGb: number;
  workerVcpus: number;
  workerMemoryGb: number;
  workerDiskGb: number;
}): Record<string, string> {
  const errors: Record<string, string> = {};
  if (!/^[a-zA-Z0-9][a-zA-Z0-9_-]{1,48}$/.test(input.name.trim()) || input.name.includes('..')) {
    errors.name = 'Use 2–49 letters, numbers, dashes, or underscores.';
  }
  if (!Number.isInteger(input.primaryCount) || input.primaryCount < 1 || input.primaryCount > 7) {
    errors.primaryCount = 'Primary/manager count must be 1–7.';
  }
  if (!Number.isInteger(input.workerCount) || input.workerCount < 0 || input.workerCount > 64) {
    errors.workerCount = 'Worker count must be 0–64.';
  }
  if (!Number.isInteger(input.primaryVcpus) || input.primaryVcpus < 1 || input.primaryVcpus > 64) {
    errors.primaryVcpus = 'Primary vCPUs must be 1–64.';
  }
  if (!Number.isInteger(input.primaryMemoryGb) || input.primaryMemoryGb < 1 || input.primaryMemoryGb > 512) {
    errors.primaryMemoryGb = 'Primary RAM must be 1–512 GB.';
  }
  if (!Number.isInteger(input.primaryDiskGb) || input.primaryDiskGb < 10 || input.primaryDiskGb > 4096) {
    errors.primaryDiskGb = 'Primary disk must be 10–4096 GB.';
  }
  if (input.workerCount > 0) {
    if (!Number.isInteger(input.workerVcpus) || input.workerVcpus < 1 || input.workerVcpus > 64) {
      errors.workerVcpus = 'Worker vCPUs must be 1–64.';
    }
    if (!Number.isInteger(input.workerMemoryGb) || input.workerMemoryGb < 1 || input.workerMemoryGb > 512) {
      errors.workerMemoryGb = 'Worker RAM must be 1–512 GB.';
    }
    if (!Number.isInteger(input.workerDiskGb) || input.workerDiskGb < 10 || input.workerDiskGb > 4096) {
      errors.workerDiskGb = 'Worker disk must be 10–4096 GB.';
    }
  }
  return errors;
}

