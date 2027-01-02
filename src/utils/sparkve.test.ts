import test from 'node:test';
import assert from 'node:assert/strict';
import {
  buildCsvReport,
  calculateClusterSummary,
  calculateIPPoolStats,
  DEFAULT_WIDGETS,
  filterInstances,
  formatPercent,
  formatUptime,
  generateInterfacesConfig,
  generateMacAddress,
  generateNftablesConfig,
  hasPermission,
  ipPoolUtilization,
  isDisallowedProbeHost,
  isSafeVmaFilename,
  isValidCidr,
  isValidPortSpec,
  reorderWidgets,
  sanitizeImageFilename,
  validateFirewallRule,
  validateIntegrationEndpointUrl,
  validateNewVMInput,
  validateOrchestratorInput,
} from './sparkve';
import {
  GUEST_OS_CATEGORIES,
  GUEST_OS_PRESETS,
  buildQemuPreviewArgs,
  getGuestPresetById,
  getPresetsByCategory,
} from '../data/guestOsPresets';
import type { ClusterNode, IPPool, NetworkBridge, StoragePool, VMInstance } from '../types/sparkve';

const sampleNode: ClusterNode = {
  id: 'sve-n01',
  hostname: 'sve-n01.dc1.local',
  role: 'Primary Controller',
  ip: '10.20.1.11',
  status: 'online',
  os: 'Debian 13 (Trixie)',
  kernel: '7.3.11-sparkve-lts',
  qemuVersion: '11.2.0',
  cpuModel: 'AMD EPYC 9554',
  cpuCores: 64,
  cpuUsagePct: 40,
  memoryTotalGb: 256,
  memoryUsedGb: 128,
  storageTotalTb: 12,
  storageUsedTb: 4,
  uptimeSeconds: 90061,
  quorumVotes: 1,
  haState: 'active',
  fenceAgent: 'ipmi-lan',
  temperatureC: 44,
  loadAverage: [1.4, 1.2, 1.1],
  nicSpeedGbps: 25,
};

const sampleVm: VMInstance = {
  id: 'vm-101',
  vmid: 101,
  name: 'k8s-ctrl-01',
  nodeId: 'sve-n01',
  status: 'running',
  osType: 'Debian 13',
  vcpus: 8,
  memoryGb: 16,
  diskGb: 120,
  diskFormat: 'rbd',
  storagePool: 'Ceph-RBD',
  networkBridge: 'vmbr0',
  vlan: 20,
  ipAddress: '10.20.20.10',
  macAddress: '52:54:00:AA:11:00',
  tpm2Enabled: true,
  cloudInit: true,
  virtio: true,
  uefi: true,
  haEnabled: true,
  haPriority: 100,
  tags: ['prod', 'k8s'],
  cpuUsagePct: 24,
  memoryUsedGb: 11.2,
  netRxMbps: 120,
  netTxMbps: 95,
  diskIops: 2400,
  uptimeSeconds: 36000,
  lastSnapshot: '2026-12-31T02:00:00Z',
  createdAt: '2026-10-01T00:00:00Z',
  description: 'Control plane',
};

const sampleStorage: StoragePool = {
  id: 'str-1',
  name: 'Ceph-RBD',
  type: 'Ceph-RBD',
  content: 'Disk images',
  path: 'rbd:sparkve',
  shared: true,
  enabled: true,
  verified: false,
  verificationNote: 'Test fixture',
  totalGb: 10240,
  usedGb: 4096,
  iops: 18500,
  latencyMs: 0.9,
};

test('hasPermission enforces least-privilege RBAC', () => {
  assert.equal(hasPermission('SuperAdmin', 'rbac:manage'), true);
  assert.equal(hasPermission('ClusterAdmin', 'rbac:manage'), false);
  assert.equal(hasPermission('ClusterAdmin', 'storage:manage'), true);
  assert.equal(hasPermission('VMOperator', 'vm:migrate'), true);
  assert.equal(hasPermission('VMOperator', 'vm:delete'), false);
  assert.equal(hasPermission('Auditor', 'vm:read'), true);
  assert.equal(hasPermission('Auditor', 'vm:operate'), false);
});

test('formatUptime and formatPercent handle edge cases', () => {
  assert.equal(formatUptime(90061), '1d 1h');
  assert.equal(formatUptime(3660), '1h 1m');
  assert.equal(formatUptime(0), '0m');
  assert.equal(formatPercent(50, 200), 25);
  assert.equal(formatPercent(250, 200), 100);
  assert.equal(formatPercent(10, 0), 0);
});

test('calculateClusterSummary computes quorum and overcommit accurately', () => {
  const summary = calculateClusterSummary([sampleNode], [sampleVm], [sampleStorage]);
  assert.equal(summary.onlineNodes, 1);
  assert.equal(summary.memoryPct, 50);
  assert.equal(summary.storagePct, 40);
  assert.equal(summary.overcommitRatio, 0.13);
  assert.equal(summary.quorumHealthy, true);
});

test('generateMacAddress avoids collisions and uses QEMU OUI', () => {
  const mac = generateMacAddress('AA11', ['52:54:00:AA:11:00']);
  assert.equal(mac, '52:54:00:AA:11:01');
  assert.match(mac, /^52:54:00:/);
});

test('validateNewVMInput catches invalid names and out-of-range allocations', () => {
  const errs = validateNewVMInput({ name: '', vcpus: 0, memoryGb: 2048, diskGb: 5, vlan: 5000 });
  assert.ok(errs.name);
  assert.ok(errs.vcpus);
  assert.ok(errs.memoryGb);
  assert.ok(errs.diskGb);
  assert.ok(errs.vlan);

  const ok = validateNewVMInput({ name: 'pg-primary-01', vcpus: 4, memoryGb: 16, diskGb: 100, vlan: 120 });
  assert.equal(Object.keys(ok).length, 0);
});

test('filterInstances filters by query, status, and node', () => {
  assert.equal(filterInstances([sampleVm], 'k8s', 'running', 'sve-n01').length, 1);
  assert.equal(filterInstances([sampleVm], 'k8s', 'stopped', 'sve-n01').length, 0);
  assert.equal(filterInstances([sampleVm], '10.20.20.10', 'all', 'all').length, 1);
});

test('ipPoolUtilization returns accurate counts and percentage', () => {
  const pool: IPPool = {
    id: 'p1',
    name: 'vmbr2',
    interfaceName: 'vmbr2',
    network: '192.168.204.0/24',
    gateway: '192.168.204.254',
    dns1: '1.1.1.1',
    dns2: '9.9.9.9',
    startIp: '192.168.204.1',
    endIp: '192.168.204.250',
    totalIps: 250,
    assignedIps: { '192.168.204.1': 'k8s-ctrl-01', '192.168.204.2': 'pg-db-01' },
    enabled: true,
  };
  const util = ipPoolUtilization(pool);
  assert.equal(util.assigned, 2);
  assert.equal(util.free, 248);
  assert.equal(util.pct, 0.8);
});

test('buildCsvReport neutralizes formula injection payloads', () => {
  const csv = buildCsvReport([{ ...sampleVm, name: '=CMD|calc!A0' }]);
  assert.ok(csv.includes('"\'=CMD|calc!A0"'));
});

test('isValidCidr validates IPv4 and IPv6 prefixes strictly and reorderWidgets is deterministic', () => {
  assert.equal(isValidCidr('10.20.20.0/24'), true);
  assert.equal(isValidCidr('192.168.1.1/32'), true);
  assert.equal(isValidCidr('fd00:10::/64'), true);
  assert.equal(isValidCidr('999.999.999.999/24'), false);
  assert.equal(isValidCidr('10.20.20.0/33'), false);
  assert.equal(isValidCidr('10.20.20.0'), false);
  assert.equal(isValidCidr('manual'), false);

  const reordered = reorderWidgets(DEFAULT_WIDGETS, 'telemetry', 'up');
  assert.equal(reordered[0].id, 'telemetry');
  assert.equal(reordered[1].id, 'kpis');
  // Boundary no-op checks
  const stayTop = reorderWidgets(DEFAULT_WIDGETS, 'kpis', 'up');
  assert.equal(stayTop[0].id, 'kpis');
  const stayBottom = reorderWidgets(DEFAULT_WIDGETS, 'audit', 'down');
  assert.equal(stayBottom[stayBottom.length - 1].id, 'audit');
});

test('hasPermission fails closed for unknown roles and buildCsvReport escapes quotes', () => {
  assert.equal(hasPermission('Unknown' as never, 'cluster:read'), false);
  const csv = buildCsvReport([{ ...sampleVm, name: 'vm-"quoted"' }]);
  assert.ok(csv.includes('"vm-""quoted"""'));
});

test('filterInstances matches tags case-insensitively and handles empty queries', () => {
  assert.equal(filterInstances([sampleVm], 'K8S', 'all', 'all').length, 1);
  assert.equal(filterInstances([sampleVm], '   ', 'all', 'all').length, 1);
  assert.equal(filterInstances([sampleVm], 'nonexistent-tag', 'all', 'all').length, 0);
});

test('sanitizeImageFilename accepts safe images and rejects traversal paths', () => {
  assert.equal(sanitizeImageFilename('debian-13-genericcloud.qcow2'), 'debian-13-genericcloud.qcow2');
  assert.equal(sanitizeImageFilename('virtio-win-0.1.302.iso'), 'virtio-win-0.1.302.iso');
  assert.equal(sanitizeImageFilename('../etc/passwd.iso'), null);
  assert.equal(sanitizeImageFilename('subdir/image.qcow2'), null);
  assert.equal(sanitizeImageFilename('shell.sh'), null);
});

test('generateInterfacesConfig outputs Debian bridge, bond, and VLAN blocks', () => {
  const nets: NetworkBridge[] = [
    {
      id: 'n1',
      name: 'bond0',
      type: 'bond',
      nodeId: 'sve-n01',
      slaves: ['ens3f0', 'ens3f1'],
      cidr: 'LACP 802.3ad',
      gateway: '-',
      mtu: 9000,
      status: 'up',
      linkMbps: 50000,
      rxMbps: 0,
      txMbps: 0,
      persistent: true,
      comment: 'uplink',
    },
    {
      id: 'n2',
      name: 'vmbr0',
      type: 'bridge',
      nodeId: 'sve-n01',
      slaves: ['bond0.20'],
      cidr: '10.20.20.0/24',
      gateway: '10.20.20.1',
      vlanId: 20,
      mtu: 1500,
      status: 'up',
      linkMbps: 25000,
      rxMbps: 0,
      txMbps: 0,
      persistent: true,
      comment: 'prod',
    },
  ];
  const cfg = generateInterfacesConfig(nets, 'sve-n01');
  assert.ok(cfg.includes('bond-mode 802.3ad'));
  assert.ok(cfg.includes('bridge-ports bond0.20'));
  assert.ok(cfg.includes('bridge-vlan-aware yes'));
  assert.ok(cfg.includes('address 10.20.20.0/24'));
});

test('calculateIPPoolStats and validateNewVMInput enforce accurate metrics and bounds', () => {
  const pool: IPPool = {
    id: 'p1',
    name: 'prod-pool',
    interfaceName: 'vmbr0',
    network: '10.20.20.0/24',
    gateway: '10.20.20.1',
    dns1: '1.1.1.1',
    dns2: '9.9.9.9',
    startIp: '10.20.20.10',
    endIp: '10.20.20.109',
    totalIps: 100,
    assignedIps: { '10.20.20.10': 'vm-1', '10.20.20.11': 'vm-2' },
    enabled: true,
  };
  const stats = calculateIPPoolStats(pool);
  assert.equal(stats.assignedCount, 2);
  assert.equal(stats.availableCount, 98);
  assert.equal(stats.utilizationPct, 2);

  const badEdit = validateNewVMInput({ name: 'bad..name', vcpus: 0, memoryGb: 0, diskGb: 2, vlan: 9999 });
  assert.ok(badEdit.name);
  assert.ok(badEdit.vcpus);
  assert.ok(badEdit.memoryGb);
  assert.ok(badEdit.diskGb);
  assert.ok(badEdit.vlan);
});

test('isValidPortSpec, validateFirewallRule, and generateNftablesConfig enforce strict rules', () => {
  assert.equal(isValidPortSpec('443'), true);
  assert.equal(isValidPortSpec('8000-8080'), true);
  assert.equal(isValidPortSpec('any'), true);
  assert.equal(isValidPortSpec('0'), false);
  assert.equal(isValidPortSpec('70000'), false);
  assert.equal(isValidPortSpec('8080-8000'), false);

  const badRule = validateFirewallRule({
    name: 'x',
    protocol: 'tcp',
    port: '99999',
    sourceCidr: 'bad-cidr',
    destCidr: 'any',
  });
  assert.ok(badRule.name);
  assert.ok(badRule.port);
  assert.ok(badRule.sourceCidr);

  const nft = generateNftablesConfig([
    {
      name: 'Allow "HTTPS"\nEvil',
      direction: 'in',
      protocol: 'tcp',
      port: '443',
      sourceCidr: '10.0.0.0/8',
      destCidr: 'any',
      action: 'accept',
      enabled: true,
      comment: '',
    },
    {
      name: 'Disabled Rule',
      direction: 'in',
      protocol: 'tcp',
      port: '22',
      sourceCidr: 'any',
      destCidr: 'any',
      action: 'drop',
      enabled: false,
      comment: '',
    },
  ]);
  assert.ok(nft.includes('table inet sparkve_firewall'));
  assert.ok(nft.includes('ip saddr 10.0.0.0/8 tcp dport 443 accept comment "Allow HTTPSEvil"'));
  assert.equal(nft.includes('Disabled Rule'), false);
});

test('isDisallowedProbeHost and validateIntegrationEndpointUrl block SSRF targets', () => {
  assert.equal(isDisallowedProbeHost('127.0.0.1'), true);
  assert.equal(isDisallowedProbeHost('localhost'), true);
  assert.equal(isDisallowedProbeHost('169.254.169.254'), true);
  assert.equal(isDisallowedProbeHost('10.20.1.10'), true);
  assert.equal(isDisallowedProbeHost('192.168.1.1'), true);
  assert.equal(isDisallowedProbeHost('172.16.0.5'), true);
  assert.equal(isDisallowedProbeHost('::1'), true);
  assert.equal(isDisallowedProbeHost('fe80::1'), true);
  assert.equal(isDisallowedProbeHost('vcenter.example.com'), false);

  assert.equal(validateIntegrationEndpointUrl('https://vcenter.example.com:443/').normalized, 'https://vcenter.example.com');
  assert.equal(validateIntegrationEndpointUrl('http://vcenter.example.com:8006').valid, true);
  assert.equal(validateIntegrationEndpointUrl('ftp://vcenter.example.com').valid, false);
  const basicAuthProbeUrl = ['https://example-user', 'example-pass@vcenter.example.com'].join(':');
  assert.equal(validateIntegrationEndpointUrl(basicAuthProbeUrl).valid, false);
});

test('isSafeVmaFilename and validateOrchestratorInput reject traversal and invalid sizing', () => {
  assert.equal(isSafeVmaFilename('vzdump-qemu-100.vma.zst'), true);
  assert.equal(isSafeVmaFilename('vzdump-qemu-101.vma.gz'), true);
  assert.equal(isSafeVmaFilename('vzdump-qemu-102.vma.lzo'), true);
  assert.equal(isSafeVmaFilename('vzdump-qemu-103.vma'), true);
  assert.equal(isSafeVmaFilename('../secret.vma.zst'), false);
  assert.equal(isSafeVmaFilename('/etc/passwd.vma'), false);
  assert.equal(isSafeVmaFilename('backup.tar.gz'), false);

  const badOrch = validateOrchestratorInput({
    name: 'INVALID NAME!',
    primaryCount: 0,
    workerCount: 99,
    primaryVcpus: 0,
    primaryMemoryGb: 0,
    primaryDiskGb: 5,
    workerVcpus: 0,
    workerMemoryGb: 0,
    workerDiskGb: 5,
  });
  assert.ok(badOrch.name);
  assert.ok(badOrch.primaryCount);
  assert.ok(badOrch.workerCount);
  assert.ok(badOrch.primaryVcpus);
  assert.ok(badOrch.workerDiskGb);

  const okOrch = validateOrchestratorInput({
    name: 'k3s-prod-01',
    primaryCount: 3,
    workerCount: 4,
    primaryVcpus: 2,
    primaryMemoryGb: 4,
    primaryDiskGb: 40,
    workerVcpus: 4,
    workerMemoryGb: 8,
    workerDiskGb: 80,
  });
  assert.equal(Object.keys(okOrch).length, 0);
});

test('GUEST_OS_PRESETS covers all 10 categories and every requested OS matrix range', () => {
  assert.equal(GUEST_OS_CATEGORIES.length, 10);
  for (const cat of GUEST_OS_CATEGORIES) {
    assert.ok(getPresetsByCategory(cat.id).length > 0, `Category ${cat.id} should not be empty`);
  }
  assert.ok(GUEST_OS_PRESETS.length >= 70);

  const uniqueIds = new Set(GUEST_OS_PRESETS.map((p) => p.id));
  assert.equal(uniqueIds.size, GUEST_OS_PRESETS.length);

  // Verify complete presence of every requested OS version matrix
  const requiredIds = [
    // Debian 9-14
    'debian-9', 'debian-10', 'debian-11', 'debian-12', 'debian-13', 'debian-14',
    // Ubuntu 12.04-26.10
    'ubuntu-12-04', 'ubuntu-14-04', 'ubuntu-16-04', 'ubuntu-18-04', 'ubuntu-20-04',
    'ubuntu-22-04', 'ubuntu-24-04', 'ubuntu-26-04', 'ubuntu-26-10',
    // RHEL 5-10
    'rhel-5', 'rhel-6', 'rhel-7', 'rhel-8', 'rhel-9', 'rhel-10',
    // CentOS 5-7
    'centos-5', 'centos-6', 'centos-7',
    // Rocky & Alma 8-10
    'rocky-8', 'rocky-9', 'rocky-10', 'almalinux-8', 'almalinux-9', 'almalinux-10',
    // Oracle Linux 5-10
    'oracle-linux-5', 'oracle-linux-6', 'oracle-linux-7', 'oracle-linux-8', 'oracle-linux-9', 'oracle-linux-10',
    // openSUSE 11-latest
    'opensuse-11-4', 'opensuse-12-3', 'opensuse-13-2', 'opensuse-leap-42-3',
    'opensuse-leap-15-6', 'opensuse-leap-16-0', 'opensuse-leap-16-1', 'opensuse-tumbleweed',
    // Kernels 2.4-6.1
    'linux-kernel-2-4', 'linux-kernel-2-6', 'linux-kernel-3-x', 'linux-kernel-4-x', 'linux-kernel-5-x', 'linux-kernel-6-1',
    // FreeBSD 7-15, OpenBSD, NetBSD
    'freebsd-7', 'freebsd-8', 'freebsd-9', 'freebsd-10', 'freebsd-11', 'freebsd-12', 'freebsd-13', 'freebsd-14', 'freebsd-15',
    'openbsd-7', 'openbsd-8', 'netbsd-9', 'netbsd-10', 'netbsd-11',
    // Windows 98-11
    'windows-98', 'windows-2000', 'windows-xp', 'windows-vista', 'windows-7', 'windows-8-1', 'windows-10', 'windows-11',
    // Windows Server 2003-2025
    'windows-server-2003', 'windows-server-2008-r2', 'windows-server-2012-r2',
    'windows-server-2016', 'windows-server-2019', 'windows-server-2022', 'windows-server-2025',
    // Nested hypervisors
    'nested-esxi-7', 'nested-esxi-8', 'nested-esxi-9-1',
    'nested-proxmox-8', 'nested-proxmox-9',
    'nested-xenserver-9', 'nested-xcpng-8-3',
    // macOS & MikroTik
    'macos-26-tahoe', 'macos-27-golden-gate', 'mikrotik-ros-6', 'mikrotik-ros-7',
  ];
  for (const id of requiredIds) {
    assert.ok(getGuestPresetById(id), `Missing preset ID: ${id}`);
  }

  // Generic legacy kernel 2.4 uses non-VirtIO PIIX/IDE/RTL8139/SeaBIOS profile
  const k24 = getGuestPresetById('linux-kernel-2-4')!;
  assert.equal(k24.machineType, 'pc-i440fx');
  assert.equal(k24.diskBus, 'ide');
  assert.equal(k24.nicModel, 'rtl8139');
  assert.equal(k24.firmware, 'seabios');
  assert.equal(k24.virtio, false);
  assert.equal(k24.lifecycle, 'eol-legacy');

  // Debian 13 & Enterprise Linux 10 x86-64-v3 baselines
  const deb13 = getGuestPresetById('debian-13')!;
  assert.equal(deb13.machineType, 'q35');
  assert.equal(deb13.diskBus, 'virtio-scsi');
  assert.equal(deb13.nicModel, 'virtio-net-pci');
  for (const el10Id of ['rhel-10', 'rocky-10', 'almalinux-10', 'oracle-linux-10']) {
    assert.equal(getGuestPresetById(el10Id)!.cpuModel, 'x86-64-v3');
  }

  // openSUSE Leap 16.1 baseline
  const suse161 = getGuestPresetById('opensuse-leap-16-1')!;
  assert.equal(suse161.cpuModel, 'x86-64-v2-AES');
  assert.equal(suse161.machineType, 'q35');

  // Legacy Windows 98 SE & Server 2003
  const win98 = getGuestPresetById('windows-98')!;
  assert.equal(win98.cpuModel, 'pentium3');
  assert.equal(win98.defaultVcpus, 1);
  assert.equal(win98.machineType, 'pc-i440fx');
  assert.equal(win98.diskBus, 'ide');
  assert.equal(win98.nicModel, 'rtl8139');
  assert.equal(win98.lifecycle, 'eol-legacy');
  const srv03 = getGuestPresetById('windows-server-2003')!;
  assert.equal(srv03.diskBus, 'ide');
  assert.equal(srv03.nicModel, 'e1000');

  // Nested hypervisors expose +vmx & disable ballooning
  for (const nhvId of ['nested-esxi-9-1', 'nested-proxmox-9', 'nested-xenserver-9', 'nested-xcpng-8-3']) {
    const nhv = getGuestPresetById(nhvId)!;
    assert.equal(nhv.cpuModel, 'host');
    assert.ok(nhv.cpuExtraFlags.includes('+vmx'));
    assert.equal(nhv.balloonVirtio, false);
  }
  assert.equal(getGuestPresetById('nested-esxi-9-1')!.nicModel, 'vmxnet3');
  assert.equal(getGuestPresetById('nested-proxmox-9')!.diskBus, 'virtio-scsi');

  // MikroTik RouterOS v7 uses VirtIO multi-queue over q35 with SeaBIOS
  const ros7 = getGuestPresetById('mikrotik-ros-7')!;
  assert.equal(ros7.machineType, 'q35');
  assert.equal(ros7.cpuModel, 'host');
  assert.equal(ros7.diskBus, 'virtio-blk');
  assert.equal(ros7.nicModel, 'virtio-net-pci');
  assert.equal(ros7.defaultDiskFormat, 'qcow2');
  assert.equal(ros7.nicMultiqueue, true);

  // Windows 11 & Server 2025 enforce UEFI + Secure Boot + vTPM 2.0 + Hyper-V enlightenments
  for (const id of ['windows-11', 'windows-server-2025']) {
    const win = getGuestPresetById(id)!;
    assert.equal(win.tpm2Enabled, true);
    assert.equal(win.secureBoot, true);
    assert.equal(win.firmware, 'ovmf-uefi');
    assert.ok(win.cpuExtraFlags.includes('hv_relaxed'));
  }

  // macOS 26 reference profile vs macOS 27 Apple Silicon only
  const mac26 = getGuestPresetById('macos-26-tahoe')!;
  assert.equal(mac26.nicModel, 'vmxnet3');
  assert.ok(mac26.cpuExtraFlags.includes('vendor=GenuineIntel'));
  assert.equal(mac26.lifecycle, 'reference-only');
  assert.equal(getGuestPresetById('macos-27-golden-gate')!.intelKvmSupported, false);
});

test('buildQemuPreviewArgs emits valid flags and sanitizes untrusted tokens', () => {
  const win11 = getGuestPresetById('windows-11');
  assert.ok(win11);
  const winCmd = buildQemuPreviewArgs({
    vmName: 'win11-ws$(id);rm -rf /',
    vcpus: win11.defaultVcpus,
    memoryGb: win11.defaultMemoryGb,
    diskGb: win11.defaultDiskGb,
    diskFormat: win11.defaultDiskFormat,
    machineType: win11.machineType,
    cpuModel: win11.cpuModel,
    diskBus: win11.diskBus,
    nicModel: win11.nicModel,
    firmware: win11.firmware,
    display: win11.display,
    tpm2Enabled: win11.tpm2Enabled,
    secureBoot: win11.secureBoot,
    cloudInit: win11.cloudInit,
    isoFilename: 'Win11_English_x64.iso',
    extraCpuFlags: win11.cpuExtraFlags,
    nicMultiqueue: win11.nicMultiqueue,
    vlan: 100,
    networkBridge: 'vmbr0',
    storagePool: 'local',
  }).join(' ');
  assert.ok(winCmd.includes('OVMF_CODE_4M.secboot.fd'));
  assert.ok(winCmd.includes('hv_relaxed'));
  assert.ok(winCmd.includes('tpm-tis,tpmdev=tpm0'));
  assert.ok(winCmd.includes('media=cdrom,readonly=on,if=none,id=cdrom0'));
  assert.ok(winCmd.includes('server=on,wait=off'));
  assert.equal(winCmd.includes('$('), false);
  assert.equal(winCmd.includes(';rm'), false);

  // Rejects traversal and non-.iso filenames
  const badIsoCmd = buildQemuPreviewArgs({
    vmName: '../evil',
    vcpus: 2,
    memoryGb: 2,
    diskGb: 20,
    diskFormat: 'qcow2',
    machineType: 'pc-i440fx',
    cpuModel: 'kvm64',
    diskBus: 'ide',
    nicModel: 'e1000',
    firmware: 'seabios',
    display: 'std',
    tpm2Enabled: false,
    secureBoot: false,
    cloudInit: false,
    isoFilename: '../secret.iso',
  }).join(' ');
  assert.ok(badIsoCmd.includes('-name vm-guest'));
  assert.equal(badIsoCmd.includes('secret.iso'), false);
  assert.equal(badIsoCmd.includes('-boot order=dc'), false);

  const shIsoCmd = buildQemuPreviewArgs({
    vmName: 'ros-gw01',
    vcpus: 2,
    memoryGb: 1,
    diskGb: 10,
    diskFormat: 'qcow2',
    machineType: 'q35',
    cpuModel: 'host',
    diskBus: 'virtio-blk',
    nicModel: 'virtio-net-pci',
    firmware: 'seabios',
    display: 'std',
    tpm2Enabled: false,
    secureBoot: false,
    cloudInit: false,
    isoFilename: 'payload.sh',
  }).join(' ');
  assert.equal(shIsoCmd.includes('payload.sh'), false);
});

test('Track 0 hardening: interfaces CRLF/IPv6, multi-port nftables, SSRF IPv4-mapped IPv6, QEMU preview flags', () => {
  const ifCfg = generateInterfacesConfig([
    {
      id: 'n-bad',
      name: 'vmbr1',
      type: 'bridge',
      nodeId: 'node1\npost-up id',
      slaves: ['ens192', 'eth0\npost-up id'],
      cidr: '2001:db8::/64',
      gateway: '2001:db8::1',
      mtu: 1500,
      status: 'configured',
      linkMbps: null,
      rxMbps: null,
      txMbps: null,
      persistent: true,
      comment: 'line1\npost-up pwned',
    },
  ]);
  assert.ok(ifCfg.includes('iface vmbr1 inet6 static'));
  assert.equal(ifCfg.includes('\tpost-up'), false);
  assert.equal(ifCfg.includes('\npost-up'), false);
  assert.equal(ifCfg.includes('eth0\n'), false);

  assert.equal(isValidPortSpec('80,443,8000-8080'), true);
  assert.equal(isValidPortSpec('9000-80'), false);
  assert.equal(isValidPortSpec('1,'.repeat(40) + '2'), false);

  const nft = generateNftablesConfig([
    {
      name: 'web',
      direction: 'in',
      protocol: 'tcp',
      port: '80,443',
      sourceCidr: 'any',
      destCidr: 'any',
      action: 'accept',
      enabled: true,
      comment: 'prod "web"\ninjected',
    },
  ]);
  assert.equal(nft.includes('flush ruleset'), false);
  assert.ok(nft.includes('flush table inet sparkve_firewall'));
  assert.ok(nft.includes('dport { 80,443 }'));
  assert.ok(nft.includes('comment "web: prod webinjected"'));

  assert.equal(isDisallowedProbeHost('::ffff:127.0.0.1'), true);
  assert.equal(isDisallowedProbeHost('::ffff:7f00:1'), true);
  assert.equal(isDisallowedProbeHost('::ffff:169.254.169.254'), true);
  assert.equal(isDisallowedProbeHost('svc.internal'), true);
  assert.equal(isDisallowedProbeHost('printer.local'), true);
  assert.equal(isDisallowedProbeHost('fc-vcenter.example.com'), false);
  assert.equal(isDisallowedProbeHost('fd01.example.com'), false);
  assert.equal(isDisallowedProbeHost('fd00::1'), true);
  assert.equal(isDisallowedProbeHost('fe80::1'), true);
  assert.equal(isDisallowedProbeHost('192.0.2.10'), true);
  assert.equal(isDisallowedProbeHost('198.51.100.10'), true);
  assert.equal(isDisallowedProbeHost('203.0.113.10'), true);
  assert.equal(isDisallowedProbeHost('198.18.0.1'), true);
  assert.equal(isDisallowedProbeHost('198.19.255.1'), true);
  assert.equal(isDisallowedProbeHost('64:ff9b::1'), true);
  assert.equal(isDisallowedProbeHost('64:ff9b:1::1'), true);
  assert.equal(isDisallowedProbeHost('2002:0a00:0001::1'), true);
  assert.equal(isDisallowedProbeHost('2001:db8::1'), true);
  assert.equal(isDisallowedProbeHost('2001:0db8::1'), true);
  assert.equal(isDisallowedProbeHost('localhost.'), true);
  assert.equal(isDisallowedProbeHost('svc.internal.'), true);

  assert.ok(
    validateOrchestratorInput({
      name: 'bad..plan',
      primaryCount: 1,
      workerCount: 0,
      primaryVcpus: 2,
      primaryMemoryGb: 4,
      primaryDiskGb: 20,
      workerVcpus: 2,
      workerMemoryGb: 4,
      workerDiskGb: 20,
    }).name,
  );

  const qemuArgs = buildQemuPreviewArgs({
    vmName: 'win11-ws',
    vcpus: 4,
    memoryGb: 8,
    diskGb: 80,
    diskFormat: 'qcow2',
    machineType: 'q35',
    cpuModel: 'host',
    diskBus: 'virtio-scsi',
    nicModel: 'virtio-net-pci',
    firmware: 'ovmf-uefi',
    display: 'qxl',
    tpm2Enabled: true,
    secureBoot: true,
    cloudInit: false,
    vlan: 20,
    balloonVirtio: false,
    rngVirtio: true,
    usbTablet: true,
    sound: 'ich9',
  }).join(' ');
  assert.equal(qemuArgs.includes('#vlan='), false);
  assert.equal(qemuArgs.includes('virtio-balloon-pci'), false);
  assert.ok(qemuArgs.includes('virtio-rng-pci'));
  assert.ok(qemuArgs.includes('usb-tablet'));
  assert.ok(qemuArgs.includes('ich9-intel-hda'));
});

