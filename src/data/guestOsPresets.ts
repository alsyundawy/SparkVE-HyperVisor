import type { DiskFormat } from '../types/sparkve.ts';

export type GuestOsCategory =
  | 'debian-ubuntu'
  | 'rhel-family'
  | 'opensuse-other'
  | 'linux-kernel'
  | 'bsd'
  | 'windows'
  | 'windows-server'
  | 'nested-hypervisor'
  | 'macos'
  | 'mikrotik';

export type QemuMachineType = 'q35' | 'pc-i440fx';
export type QemuDiskBus = 'virtio-scsi' | 'virtio-blk' | 'sata' | 'ide' | 'scsi';
export type QemuNicModel = 'virtio-net-pci' | 'e1000' | 'e1000e' | 'rtl8139' | 'vmxnet3';
export type QemuFirmware = 'ovmf-uefi' | 'seabios';
export type QemuDisplay = 'virtio-gpu' | 'qxl' | 'std' | 'cirrus';
export type QemuSound = 'ich9' | 'ac97' | 'none';
export type SupportLifecycle = 'supported' | 'eol-legacy' | 'reference-only';

export interface GuestOsPreset {
  id: string;
  category: GuestOsCategory;
  group?: string;
  label: string;
  version: string;
  releaseNote: string;
  lifecycle: SupportLifecycle;
  intelKvmSupported: boolean;
  defaultVcpus: number;
  defaultMemoryGb: number;
  defaultDiskGb: number;
  defaultDiskFormat: DiskFormat;
  machineType: QemuMachineType;
  cpuModel: string;
  cpuExtraFlags: string[];
  diskBus: QemuDiskBus;
  nicModel: QemuNicModel;
  nicMultiqueue: boolean;
  firmware: QemuFirmware;
  display: QemuDisplay;
  sound: QemuSound;
  tpm2Enabled: boolean;
  secureBoot: boolean;
  cloudInit: boolean;
  virtio: boolean;
  tabletUsb: boolean;
  rngVirtio: boolean;
  balloonVirtio: boolean;
  suggestedIsoPattern: string;
  notes: string[];
  caveat?: string;
}

export const GUEST_OS_CATEGORIES: Array<{ id: GuestOsCategory; label: string; shortLabel: string }> = [
  { id: 'debian-ubuntu', label: 'Debian (9–14) & Ubuntu (12.04–26.10)', shortLabel: 'Debian / Ubuntu' },
  { id: 'rhel-family', label: 'RHEL (5–10), CentOS (5–7), Rocky/Alma (8–10), Oracle Linux (5–10)', shortLabel: 'RHEL / CentOS / OL' },
  { id: 'opensuse-other', label: 'openSUSE (11–16.1 / Tumbleweed), Fedora & Arch', shortLabel: 'openSUSE & Other' },
  { id: 'linux-kernel', label: 'Generic Linux Kernel (2.4–6.1)', shortLabel: 'Kernel 2.4–6.1' },
  { id: 'bsd', label: 'FreeBSD (7–15), OpenBSD & NetBSD', shortLabel: 'BSD' },
  { id: 'windows', label: 'Microsoft Windows (98–11)', shortLabel: 'Windows' },
  { id: 'windows-server', label: 'Windows Server (2003–2025)', shortLabel: 'Win Server' },
  { id: 'nested-hypervisor', label: 'Nested Hypervisors (ESXi, Proxmox VE, XenServer)', shortLabel: 'Nested HV' },
  { id: 'macos', label: 'Apple macOS (OpenCore)', shortLabel: 'macOS' },
  { id: 'mikrotik', label: 'MikroTik RouterOS', shortLabel: 'MikroTik' },
];

type PresetSeed = Pick<GuestOsPreset, 'id' | 'category' | 'label' | 'version' | 'releaseNote' | 'suggestedIsoPattern'> &
  Partial<Omit<GuestOsPreset, 'id' | 'category' | 'label' | 'version' | 'releaseNote' | 'suggestedIsoPattern'>>;

const MODERN_LINUX_BASE: Omit<GuestOsPreset, 'id' | 'category' | 'label' | 'version' | 'releaseNote' | 'suggestedIsoPattern'> = {
  lifecycle: 'supported',
  intelKvmSupported: true,
  defaultVcpus: 2,
  defaultMemoryGb: 4,
  defaultDiskGb: 40,
  defaultDiskFormat: 'qcow2',
  machineType: 'q35',
  cpuModel: 'host',
  cpuExtraFlags: [],
  diskBus: 'virtio-scsi',
  nicModel: 'virtio-net-pci',
  nicMultiqueue: true,
  firmware: 'ovmf-uefi',
  display: 'virtio-gpu',
  sound: 'none',
  tpm2Enabled: false,
  secureBoot: false,
  cloudInit: true,
  virtio: true,
  tabletUsb: true,
  rngVirtio: true,
  balloonVirtio: true,
  notes: ['Native VirtIO-SCSI & VirtIO-Net out of box', 'Supports qemu-guest-agent & Cloud-Init'],
};

const LEGACY_NON_VIRTIO_BASE: Partial<GuestOsPreset> = {
  lifecycle: 'eol-legacy',
  defaultVcpus: 1,
  defaultMemoryGb: 2,
  defaultDiskGb: 20,
  machineType: 'pc-i440fx',
  cpuModel: 'kvm64',
  diskBus: 'ide',
  nicModel: 'e1000',
  nicMultiqueue: false,
  firmware: 'seabios',
  display: 'std',
  cloudInit: false,
  virtio: false,
  tabletUsb: false,
  rngVirtio: false,
  balloonVirtio: false,
};

const LEGACY_VIRTIO_BASE: Partial<GuestOsPreset> = {
  lifecycle: 'eol-legacy',
  defaultVcpus: 2,
  defaultMemoryGb: 2,
  defaultDiskGb: 24,
  machineType: 'pc-i440fx',
  cpuModel: 'kvm64',
  diskBus: 'virtio-blk',
  nicModel: 'virtio-net-pci',
  nicMultiqueue: false,
  firmware: 'seabios',
  display: 'std',
  cloudInit: true,
  virtio: true,
  tabletUsb: true,
  rngVirtio: false,
  balloonVirtio: true,
};

const WIN_HV_BASE = ['hv_relaxed', 'hv_spinlocks=0x1fff', 'hv_vapic', 'hv_time'];
const WIN_HV_MODERN = [...WIN_HV_BASE, 'hv_vpindex', 'hv_synic', 'hv_stimer'];

function makePreset(seed: PresetSeed, base: Partial<GuestOsPreset> = {}): GuestOsPreset {
  return {
    ...MODERN_LINUX_BASE,
    ...base,
    ...seed,
    notes: seed.notes ?? base.notes ?? MODERN_LINUX_BASE.notes,
    cpuExtraFlags: seed.cpuExtraFlags ?? base.cpuExtraFlags ?? [],
  };
}

export const GUEST_OS_PRESETS: GuestOsPreset[] = [
  // =========================================================================
  // 1. Debian (9–14) & Ubuntu (12.04–26.10)
  // =========================================================================
  makePreset({
    id: 'debian-13',
    category: 'debian-ubuntu',
    group: 'Debian (9–14)',
    label: 'Debian 13 (Trixie)',
    version: '13.8',
    releaseNote: 'Stable · Nov 2026',
    suggestedIsoPattern: 'debian-13.8.0-amd64-netinst.iso',
  }),
  makePreset({
    id: 'debian-14',
    category: 'debian-ubuntu',
    group: 'Debian (9–14)',
    label: 'Debian 14 (Forky)',
    version: 'testing',
    releaseNote: 'Testing / Next-Stable',
    suggestedIsoPattern: 'debian-testing-amd64-netinst.iso',
    notes: ['Modern PCIe q35 topology with io_uring storage', 'Recommended for staging and kernel validation'],
  }),
  makePreset({
    id: 'debian-12',
    category: 'debian-ubuntu',
    group: 'Debian (9–14)',
    label: 'Debian 12 (Bookworm)',
    version: '12.13',
    releaseNote: 'Oldstable · LTS Active',
    suggestedIsoPattern: 'debian-12.13.0-amd64-netinst.iso',
    notes: ['Mature Bookworm kernel 6.1 LTS with full VirtIO & io_uring support'],
  }),
  makePreset({
    id: 'debian-11',
    category: 'debian-ubuntu',
    group: 'Debian (9–14)',
    label: 'Debian 11 (Bullseye)',
    version: '11.11',
    releaseNote: 'Legacy LTS / ELTS',
    lifecycle: 'eol-legacy',
    suggestedIsoPattern: 'debian-11.11.0-amd64-netinst.iso',
    notes: ['Kernel 5.10 LTS supports VirtIO-SCSI & OVMF UEFI'],
    caveat: 'Debian 11 standard security support has ended (ELTS only). Plan upgrade to Debian 12/13.',
  }),
  makePreset(
    {
      id: 'debian-10',
      category: 'debian-ubuntu',
      group: 'Debian (9–14)',
      label: 'Debian 10 (Buster)',
      version: '10.13',
      releaseNote: 'EOL · q35 / SeaBIOS / VirtIO',
      suggestedIsoPattern: 'debian-10.13.0-amd64-netinst.iso',
      machineType: 'q35',
      cpuModel: 'x86-64-v2-AES',
      diskBus: 'virtio-scsi',
      rngVirtio: true,
      notes: ['Kernel 4.19 LTS with VirtIO-SCSI & SeaBIOS boot default'],
      caveat: 'Debian 10 is end-of-life. Restrict to isolated migration or archival networks.',
    },
    LEGACY_VIRTIO_BASE,
  ),
  makePreset(
    {
      id: 'debian-9',
      category: 'debian-ubuntu',
      group: 'Debian (9–14)',
      label: 'Debian 9 (Stretch)',
      version: '9.13',
      releaseNote: 'EOL · pc-i440fx / VirtIO-Blk',
      suggestedIsoPattern: 'debian-9.13.0-amd64-netinst.iso',
      notes: ['Kernel 4.9 LTS on pc-i440fx + SeaBIOS for maximum Stretch installer compatibility'],
      caveat: 'Debian 9 is end-of-life with unpatched vulnerabilities. Isolate on a non-routed VLAN.',
    },
    LEGACY_VIRTIO_BASE,
  ),

  // Ubuntu 12.04 – 26.10
  makePreset({
    id: 'ubuntu-26-04',
    category: 'debian-ubuntu',
    group: 'Ubuntu (12.04–26.10)',
    label: 'Ubuntu 26.04 LTS (Resolute Raccoon)',
    version: '26.04 LTS',
    releaseNote: 'Latest LTS · Apr 2026',
    suggestedIsoPattern: 'ubuntu-26.04-live-server-amd64.iso',
    notes: ['Full VirtIO & io_uring support', 'Compatible with Cloud-Init NoCloud seed ISOs'],
  }),
  makePreset({
    id: 'ubuntu-26-10',
    category: 'debian-ubuntu',
    group: 'Ubuntu (12.04–26.10)',
    label: 'Ubuntu 26.10 (Stonking Stingray)',
    version: '26.10',
    releaseNote: 'Interim · Oct 2026',
    suggestedIsoPattern: 'ubuntu-26.10-live-server-amd64.iso',
    notes: ['Short-term interim release with latest userspace & kernel'],
  }),
  makePreset({
    id: 'ubuntu-24-04',
    category: 'debian-ubuntu',
    group: 'Ubuntu (12.04–26.10)',
    label: 'Ubuntu 24.04 LTS (Noble Numbat)',
    version: '24.04.5 LTS',
    releaseNote: 'Active LTS',
    suggestedIsoPattern: 'ubuntu-24.04.5-live-server-amd64.iso',
    notes: ['Widely validated enterprise LTS baseline'],
  }),
  makePreset({
    id: 'ubuntu-22-04',
    category: 'debian-ubuntu',
    group: 'Ubuntu (12.04–26.10)',
    label: 'Ubuntu 22.04 LTS (Jammy Jellyfish)',
    version: '22.04.5 LTS',
    releaseNote: 'Active LTS (Standard until 2027)',
    suggestedIsoPattern: 'ubuntu-22.04.5-live-server-amd64.iso',
    notes: ['Kernel 5.15/6.8 HWE with full VirtIO-SCSI & Cloud-Init'],
  }),
  makePreset({
    id: 'ubuntu-20-04',
    category: 'debian-ubuntu',
    group: 'Ubuntu (12.04–26.10)',
    label: 'Ubuntu 20.04 LTS (Focal Fossa)',
    version: '20.04.6 LTS',
    releaseNote: 'ESM Only · Standard EOL',
    lifecycle: 'eol-legacy',
    suggestedIsoPattern: 'ubuntu-20.04.6-live-server-amd64.iso',
    notes: ['Kernel 5.4 LTS with VirtIO-SCSI & OVMF UEFI'],
    caveat: 'Ubuntu 20.04 standard support ended in 2025 (ESM required). Plan upgrade to 24.04/26.04 LTS.',
  }),
  makePreset(
    {
      id: 'ubuntu-18-04',
      category: 'debian-ubuntu',
      group: 'Ubuntu (12.04–26.10)',
      label: 'Ubuntu 18.04 LTS (Bionic Beaver)',
      version: '18.04.6 LTS',
      releaseNote: 'Legacy · ESM Only',
      suggestedIsoPattern: 'ubuntu-18.04.6-live-server-amd64.iso',
      machineType: 'q35',
      cpuModel: 'x86-64-v2-AES',
      diskBus: 'virtio-scsi',
      notes: ['Kernel 4.15 LTS with VirtIO-SCSI & SeaBIOS compatibility boot'],
      caveat: 'Ubuntu 18.04 standard support ended (ESM only). Restrict to isolated or upgraded hosts.',
    },
    LEGACY_VIRTIO_BASE,
  ),
  makePreset(
    {
      id: 'ubuntu-16-04',
      category: 'debian-ubuntu',
      group: 'Ubuntu (12.04–26.10)',
      label: 'Ubuntu 16.04 LTS (Xenial Xerus)',
      version: '16.04.7 LTS',
      releaseNote: 'EOL · pc-i440fx / VirtIO-Blk',
      suggestedIsoPattern: 'ubuntu-16.04.7-server-amd64.iso',
      notes: ['Kernel 4.4 LTS on pc-i440fx + SeaBIOS for installer reliability'],
      caveat: 'Ubuntu 16.04 standard support has ended. Use isolated networking for archival workloads.',
    },
    LEGACY_VIRTIO_BASE,
  ),
  makePreset(
    {
      id: 'ubuntu-14-04',
      category: 'debian-ubuntu',
      group: 'Ubuntu (12.04–26.10)',
      label: 'Ubuntu 14.04 LTS (Trusty Tahr)',
      version: '14.04.6 LTS',
      releaseNote: 'EOL · pc-i440fx / VirtIO-Blk',
      suggestedIsoPattern: 'ubuntu-14.04.6-server-amd64.iso',
      notes: ['Kernel 3.13 LTS with basic VirtIO-Blk & VirtIO-Net'],
      caveat: 'Ubuntu 14.04 is end-of-life. Isolate on a non-routed VLAN for migration only.',
    },
    LEGACY_VIRTIO_BASE,
  ),
  makePreset(
    {
      id: 'ubuntu-12-04',
      category: 'debian-ubuntu',
      group: 'Ubuntu (12.04–26.10)',
      label: 'Ubuntu 12.04 LTS (Precise Pangolin)',
      version: '12.04.5 LTS',
      releaseNote: 'EOL · pc-i440fx / IDE / E1000',
      suggestedIsoPattern: 'ubuntu-12.04.5-server-amd64.iso',
      notes: ['Kernel 3.2 LTS; IDE + Intel E1000 ensures reliable legacy ISO installation'],
      caveat: 'Ubuntu 12.04 is end-of-life with unpatched vulnerabilities. Isolate strictly for archival recovery.',
    },
    LEGACY_NON_VIRTIO_BASE,
  ),

  // =========================================================================
  // 2. RHEL (5–10), CentOS (5–7), Rocky (8–10), AlmaLinux (8–10), Oracle (5–10)
  // =========================================================================
  makePreset({
    id: 'rhel-10',
    category: 'rhel-family',
    group: 'Red Hat Enterprise Linux (5–10)',
    label: 'RHEL 10.3',
    version: '10.3',
    releaseNote: 'Stable · Nov 2026 (x86-64-v3)',
    defaultVcpus: 4,
    defaultMemoryGb: 8,
    defaultDiskGb: 60,
    cpuModel: 'x86-64-v3',
    suggestedIsoPattern: 'rhel-10.3-x86_64-dvd.iso',
    notes: ['RHEL 10 baseline requires x86-64-v3 CPU instructions (AVX2/BMI2)', 'Use host model on homogeneous clusters'],
  }),
  makePreset({
    id: 'rhel-9',
    category: 'rhel-family',
    group: 'Red Hat Enterprise Linux (5–10)',
    label: 'RHEL 9.9',
    version: '9.9',
    releaseNote: 'Stable · Nov 2026 (x86-64-v2)',
    defaultDiskGb: 50,
    cpuModel: 'x86-64-v2-AES',
    suggestedIsoPattern: 'rhel-9.9-x86_64-dvd.iso',
    notes: ['Requires x86-64-v2 CPU baseline for broad migration compatibility'],
  }),
  makePreset({
    id: 'rhel-8',
    category: 'rhel-family',
    group: 'Red Hat Enterprise Linux (5–10)',
    label: 'RHEL 8.10',
    version: '8.10',
    releaseNote: 'Maintenance Support',
    defaultDiskGb: 40,
    cpuModel: 'x86-64-v2-AES',
    firmware: 'seabios',
    suggestedIsoPattern: 'rhel-8.10-x86_64-dvd.iso',
    notes: ['Kernel 4.18 with VirtIO-SCSI; SeaBIOS maximizes compatibility across existing Kickstart configs'],
  }),
  makePreset(
    {
      id: 'rhel-7',
      category: 'rhel-family',
      group: 'Red Hat Enterprise Linux (5–10)',
      label: 'RHEL 7.9',
      version: '7.9',
      releaseNote: 'Legacy · ELS Only',
      suggestedIsoPattern: 'rhel-server-7.9-x86_64-dvd.iso',
      notes: ['Kernel 3.10 with VirtIO-Blk & VirtIO-Net over pc-i440fx + SeaBIOS'],
      caveat: 'RHEL 7 standard maintenance ended in 2024 (ELS only). Plan upgrade to RHEL 9/10.',
    },
    LEGACY_VIRTIO_BASE,
  ),
  makePreset(
    {
      id: 'rhel-6',
      category: 'rhel-family',
      group: 'Red Hat Enterprise Linux (5–10)',
      label: 'RHEL 6.10',
      version: '6.10',
      releaseNote: 'EOL · pc-i440fx / VirtIO-Blk',
      suggestedIsoPattern: 'rhel-server-6.10-x86_64-dvd.iso',
      notes: ['Kernel 2.6.32 supports VirtIO-Blk & VirtIO-Net (non-multiqueue)'],
      caveat: 'RHEL 6 is end-of-life. Restrict to isolated legacy migration workloads.',
    },
    LEGACY_VIRTIO_BASE,
  ),
  makePreset(
    {
      id: 'rhel-5',
      category: 'rhel-family',
      group: 'Red Hat Enterprise Linux (5–10)',
      label: 'RHEL 5.11',
      version: '5.11',
      releaseNote: 'EOL · pc-i440fx / IDE / E1000',
      suggestedIsoPattern: 'rhel-server-5.11-x86_64-dvd.iso',
      notes: ['Kernel 2.6.18 lacks built-in VirtIO — uses IDE & Intel E1000'],
      caveat: 'RHEL 5 is end-of-life with unpatched vulnerabilities. Isolate strictly on a non-routed VLAN.',
    },
    LEGACY_NON_VIRTIO_BASE,
  ),

  // CentOS 5–7
  makePreset(
    {
      id: 'centos-7',
      category: 'rhel-family',
      group: 'CentOS Linux (5–7)',
      label: 'CentOS 7.9',
      version: '7.9.2009',
      releaseNote: 'EOL (Jun 2024) · pc-i440fx / VirtIO',
      suggestedIsoPattern: 'CentOS-7-x86_64-Minimal-2009.iso',
      notes: ['VirtIO-Blk & VirtIO-Net built into kernel 3.10'],
      caveat: 'CentOS 7 is end-of-life. Migrate to AlmaLinux, Rocky Linux, RHEL, or Oracle Linux 9/10.',
    },
    LEGACY_VIRTIO_BASE,
  ),
  makePreset(
    {
      id: 'centos-6',
      category: 'rhel-family',
      group: 'CentOS Linux (5–7)',
      label: 'CentOS 6.10',
      version: '6.10',
      releaseNote: 'EOL · pc-i440fx / VirtIO-Blk',
      suggestedIsoPattern: 'CentOS-6.10-x86_64-minimal.iso',
      notes: ['Kernel 2.6.32 supports VirtIO-Blk & VirtIO-Net (non-multiqueue)'],
      caveat: 'CentOS 6 is end-of-life. Use isolated networking only.',
    },
    LEGACY_VIRTIO_BASE,
  ),
  makePreset(
    {
      id: 'centos-5',
      category: 'rhel-family',
      group: 'CentOS Linux (5–7)',
      label: 'CentOS 5.11',
      version: '5.11',
      releaseNote: 'EOL · pc-i440fx / IDE / E1000',
      suggestedIsoPattern: 'CentOS-5.11-x86_64-bin-DVD-1of2.iso',
      notes: ['Kernel 2.6.18 uses IDE disk & Intel E1000 NIC for installer compatibility'],
      caveat: 'CentOS 5 is end-of-life with unpatched vulnerabilities. Isolate strictly for archival recovery.',
    },
    LEGACY_NON_VIRTIO_BASE,
  ),

  // Rocky Linux 8–10
  makePreset({
    id: 'rocky-10',
    category: 'rhel-family',
    group: 'Rocky Linux (8–10)',
    label: 'Rocky Linux 10.3',
    version: '10.3',
    releaseNote: 'Stable · Nov 2026 (x86-64-v3)',
    defaultDiskGb: 50,
    cpuModel: 'x86-64-v3',
    suggestedIsoPattern: 'Rocky-10.3-x86_64-minimal.iso',
    notes: ['RHEL 10-compatible enterprise clone using x86-64-v3 baseline'],
  }),
  makePreset({
    id: 'rocky-9',
    category: 'rhel-family',
    group: 'Rocky Linux (8–10)',
    label: 'Rocky Linux 9.9',
    version: '9.9',
    releaseNote: 'Stable · Nov 2026 (x86-64-v2)',
    defaultDiskGb: 50,
    cpuModel: 'x86-64-v2-AES',
    suggestedIsoPattern: 'Rocky-9.9-x86_64-minimal.iso',
    notes: ['RHEL 9-compatible clone using x86-64-v2 CPU baseline'],
  }),
  makePreset({
    id: 'rocky-8',
    category: 'rhel-family',
    group: 'Rocky Linux (8–10)',
    label: 'Rocky Linux 8.10',
    version: '8.10',
    releaseNote: 'Security Support',
    defaultDiskGb: 40,
    cpuModel: 'x86-64-v2-AES',
    firmware: 'seabios',
    suggestedIsoPattern: 'Rocky-8.10-x86_64-minimal.iso',
    notes: ['RHEL 8-compatible clone; VirtIO-SCSI & SeaBIOS default'],
  }),

  // AlmaLinux 8–10
  makePreset({
    id: 'almalinux-10',
    category: 'rhel-family',
    group: 'AlmaLinux (8–10)',
    label: 'AlmaLinux 10.3 (Mauve Lion)',
    version: '10.3',
    releaseNote: 'Stable · Nov 2026 (x86-64-v3)',
    defaultDiskGb: 50,
    cpuModel: 'x86-64-v3',
    suggestedIsoPattern: 'AlmaLinux-10.3-x86_64-minimal.iso',
    notes: ['RHEL 10-compatible binary clone using x86-64-v3 baseline'],
  }),
  makePreset({
    id: 'almalinux-9',
    category: 'rhel-family',
    group: 'AlmaLinux (8–10)',
    label: 'AlmaLinux 9.9',
    version: '9.9',
    releaseNote: 'Stable · Nov 2026 (x86-64-v2)',
    defaultDiskGb: 50,
    cpuModel: 'x86-64-v2-AES',
    suggestedIsoPattern: 'AlmaLinux-9.9-x86_64-minimal.iso',
    notes: ['RHEL 9-compatible enterprise clone using x86-64-v2 baseline'],
  }),
  makePreset({
    id: 'almalinux-8',
    category: 'rhel-family',
    group: 'AlmaLinux (8–10)',
    label: 'AlmaLinux 8.10',
    version: '8.10',
    releaseNote: 'Security Support',
    defaultDiskGb: 40,
    cpuModel: 'x86-64-v2-AES',
    firmware: 'seabios',
    suggestedIsoPattern: 'AlmaLinux-8.10-x86_64-minimal.iso',
    notes: ['RHEL 8-compatible clone; VirtIO-SCSI & SeaBIOS default'],
  }),

  // Oracle Linux 5–10
  makePreset({
    id: 'oracle-linux-10',
    category: 'rhel-family',
    group: 'Oracle Linux (5–10)',
    label: 'Oracle Linux 10.3 (UEK 8 / RHCK 6.12)',
    version: '10.3',
    releaseNote: 'Stable · Nov 2026 (x86-64-v3)',
    defaultVcpus: 4,
    defaultMemoryGb: 8,
    defaultDiskGb: 60,
    cpuModel: 'x86-64-v3',
    suggestedIsoPattern: 'OracleLinux-R10-U3-x86_64-dvd.iso',
    notes: ['Supports UEK 8 & RHCK 6.12 with native VirtIO-SCSI & io_uring', 'Requires x86-64-v3 CPU baseline'],
  }),
  makePreset({
    id: 'oracle-linux-9',
    category: 'rhel-family',
    group: 'Oracle Linux (5–10)',
    label: 'Oracle Linux 9.9 (UEK 7/8)',
    version: '9.9',
    releaseNote: 'Stable · Nov 2026 (x86-64-v2)',
    defaultDiskGb: 50,
    cpuModel: 'x86-64-v2-AES',
    suggestedIsoPattern: 'OracleLinux-R9-U9-x86_64-dvd.iso',
    notes: ['RHEL 9-compatible with UEK 7/8 & RHCK 5.14 kernels'],
  }),
  makePreset({
    id: 'oracle-linux-8',
    category: 'rhel-family',
    group: 'Oracle Linux (5–10)',
    label: 'Oracle Linux 8.10 (UEK 7)',
    version: '8.10',
    releaseNote: 'Active Lifecycle Support',
    defaultDiskGb: 40,
    cpuModel: 'x86-64-v2-AES',
    firmware: 'seabios',
    suggestedIsoPattern: 'OracleLinux-R8-U10-x86_64-dvd.iso',
    notes: ['UEK R7U3 & RHCK 4.18 support VirtIO-SCSI cleanly'],
  }),
  makePreset(
    {
      id: 'oracle-linux-7',
      category: 'rhel-family',
      group: 'Oracle Linux (5–10)',
      label: 'Oracle Linux 7.9 (UEK 5/6)',
      version: '7.9',
      releaseNote: 'Extended Support Only',
      suggestedIsoPattern: 'OracleLinux-R7-U9-Server-x86_64-dvd.iso',
      notes: ['Uses pc-i440fx + SeaBIOS + VirtIO-Blk for installer stability'],
      caveat: 'Oracle Linux 7 premier support ended in 2024 (Extended Support only). Plan upgrade to OL 9/10.',
    },
    LEGACY_VIRTIO_BASE,
  ),
  makePreset(
    {
      id: 'oracle-linux-6',
      category: 'rhel-family',
      group: 'Oracle Linux (5–10)',
      label: 'Oracle Linux 6.10',
      version: '6.10',
      releaseNote: 'EOL · pc-i440fx / VirtIO-Blk',
      suggestedIsoPattern: 'OracleLinux-R6-U10-Server-x86_64-dvd.iso',
      notes: ['Legacy kernel 2.6.32 / UEK R4 with basic VirtIO-Blk & VirtIO-Net'],
      caveat: 'Oracle Linux 6 is end-of-life. Restrict to isolated migration workloads.',
    },
    LEGACY_VIRTIO_BASE,
  ),
  makePreset(
    {
      id: 'oracle-linux-5',
      category: 'rhel-family',
      group: 'Oracle Linux (5–10)',
      label: 'Oracle Linux 5.11',
      version: '5.11',
      releaseNote: 'EOL · pc-i440fx / IDE / E1000',
      suggestedIsoPattern: 'OracleLinux-R5-U11-Server-x86_64-dvd.iso',
      notes: ['Uses IDE disk & Intel E1000 NIC for legacy OL5 installer compatibility'],
      caveat: 'Oracle Linux 5 is end-of-life with unpatched vulnerabilities. Isolate on a non-routed VLAN.',
    },
    LEGACY_NON_VIRTIO_BASE,
  ),

  // =========================================================================
  // 3. openSUSE (11–16.1 / Tumbleweed), Fedora 45 & Arch Linux
  // =========================================================================
  makePreset({
    id: 'opensuse-leap-16-1',
    category: 'opensuse-other',
    group: 'openSUSE (11–Latest)',
    label: 'openSUSE Leap 16.1',
    version: '16.1',
    releaseNote: 'Latest · Nov 2026 (Agama / x86-64-v2)',
    cpuModel: 'x86-64-v2-AES',
    suggestedIsoPattern: 'openSUSE-Leap-16.1-x86_64-Agama.iso',
    notes: ['Linux 6.12 LTS, systemd 257, Standard or Immutable mode', 'Requires x86-64-v2 CPU baseline'],
  }),
  makePreset({
    id: 'opensuse-leap-16-0',
    category: 'opensuse-other',
    group: 'openSUSE (11–Latest)',
    label: 'openSUSE Leap 16.0',
    version: '16.0',
    releaseNote: 'SLE 16 Base · Oct 2025',
    cpuModel: 'x86-64-v2-AES',
    suggestedIsoPattern: 'openSUSE-Leap-16.0-x86_64.iso',
    notes: ['Upgradable to Leap 16.1; requires x86-64-v2 CPU baseline'],
  }),
  makePreset({
    id: 'opensuse-tumbleweed',
    category: 'opensuse-other',
    group: 'openSUSE (11–Latest)',
    label: 'openSUSE Tumbleweed (Rolling)',
    version: 'Rolling 2026',
    releaseNote: 'Rolling Release',
    suggestedIsoPattern: 'openSUSE-Tumbleweed-DVD-x86_64-Current.iso',
    notes: ['Latest upstream Linux kernel & full VirtIO-SCSI / io_uring support'],
  }),
  makePreset({
    id: 'opensuse-leap-15-6',
    category: 'opensuse-other',
    group: 'openSUSE (11–Latest)',
    label: 'openSUSE Leap 15.6',
    version: '15.6',
    releaseNote: 'Legacy Leap 15 · Maintenance Ending',
    lifecycle: 'eol-legacy',
    suggestedIsoPattern: 'openSUSE-Leap-15.6-DVD-x86_64.iso',
    notes: ['Final Leap 15 minor series with YaST installer & VirtIO-SCSI'],
    caveat: 'Leap 15.x is superseded by Leap 16.x. Plan migration to openSUSE Leap 16.1.',
  }),
  makePreset(
    {
      id: 'opensuse-leap-42-3',
      category: 'opensuse-other',
      group: 'openSUSE (11–Latest)',
      label: 'openSUSE Leap 42.3',
      version: '42.3',
      releaseNote: 'EOL · pc-i440fx / VirtIO-Blk',
      suggestedIsoPattern: 'openSUSE-Leap-42.3-DVD-x86_64.iso',
      notes: ['Kernel 4.4 LTS on pc-i440fx + SeaBIOS'],
      caveat: 'openSUSE Leap 42.3 is end-of-life. Restrict to isolated legacy migration workloads.',
    },
    LEGACY_VIRTIO_BASE,
  ),
  makePreset(
    {
      id: 'opensuse-13-2',
      category: 'opensuse-other',
      group: 'openSUSE (11–Latest)',
      label: 'openSUSE 13.2',
      version: '13.2',
      releaseNote: 'EOL · pc-i440fx / VirtIO-Blk',
      suggestedIsoPattern: 'openSUSE-13.2-DVD-x86_64.iso',
      notes: ['Kernel 3.16 with basic VirtIO-Blk & VirtIO-Net'],
      caveat: 'openSUSE 13.2 is end-of-life. Isolate on a non-routed VLAN.',
    },
    LEGACY_VIRTIO_BASE,
  ),
  makePreset(
    {
      id: 'opensuse-12-3',
      category: 'opensuse-other',
      group: 'openSUSE (11–Latest)',
      label: 'openSUSE 12.3',
      version: '12.3',
      releaseNote: 'EOL · pc-i440fx / IDE / E1000',
      suggestedIsoPattern: 'openSUSE-12.3-DVD-x86_64.iso',
      notes: ['IDE disk & Intel E1000 NIC ensure smooth legacy YaST installation'],
      caveat: 'openSUSE 12.3 is end-of-life. Isolate strictly for archival workloads.',
    },
    LEGACY_NON_VIRTIO_BASE,
  ),
  makePreset(
    {
      id: 'opensuse-11-4',
      category: 'opensuse-other',
      group: 'openSUSE (11–Latest)',
      label: 'openSUSE 11.4',
      version: '11.4',
      releaseNote: 'EOL · pc-i440fx / IDE / E1000',
      suggestedIsoPattern: 'openSUSE-11.4-DVD-x86_64.iso',
      notes: ['Kernel 2.6.37 legacy profile using IDE disk & Intel E1000 NIC'],
      caveat: 'openSUSE 11.4 is end-of-life with unpatched vulnerabilities. Isolate on a non-routed VLAN.',
    },
    LEGACY_NON_VIRTIO_BASE,
  ),
  makePreset({
    id: 'fedora-45',
    category: 'opensuse-other',
    group: 'Fedora & Arch',
    label: 'Fedora Linux 45',
    version: '45',
    releaseNote: 'Stable · Nov 2026',
    sound: 'ich9',
    suggestedIsoPattern: 'Fedora-Server-dvd-x86_64-45.iso',
    notes: ['Full UEFI + VirtIO-GPU acceleration support'],
  }),
  makePreset({
    id: 'arch-linux',
    category: 'opensuse-other',
    group: 'Fedora & Arch',
    label: 'Arch Linux (Rolling)',
    version: 'Rolling 2026',
    releaseNote: 'Rolling Release',
    defaultDiskGb: 32,
    cloudInit: false,
    suggestedIsoPattern: 'archlinux-2026.12.01-x86_64.iso',
    notes: ['Manual ISO installation; VirtIO drivers built into linux kernel'],
  }),

  // =========================================================================
  // 4. Generic Linux Kernels (2.4 – 6.1)
  // =========================================================================
  makePreset(
    {
      id: 'linux-kernel-2-4',
      category: 'linux-kernel',
      label: 'Linux Kernel 2.4 (Legacy)',
      version: '2.4.x',
      releaseNote: 'Legacy · pc-i440fx / IDE / RTL8139',
      defaultDiskGb: 10,
      defaultMemoryGb: 1,
      cpuModel: 'qemu64',
      nicModel: 'rtl8139',
      display: 'cirrus',
      sound: 'ac97',
      suggestedIsoPattern: 'linux-2.4-legacy-x86.iso',
      notes: ['No VirtIO support — uses PIIX IDE disk & Realtek RTL8139 NIC', 'SeaBIOS legacy boot only (no UEFI/PCIe)'],
      caveat: 'Kernel 2.4 is end-of-life with unpatched vulnerabilities. Isolate on a non-routed VLAN for archival or migration only.',
    },
    LEGACY_NON_VIRTIO_BASE,
  ),
  makePreset(
    {
      id: 'linux-kernel-2-6',
      category: 'linux-kernel',
      label: 'Linux Kernel 2.6 (Legacy)',
      version: '2.6.x',
      releaseNote: 'Legacy · pc-i440fx / IDE / E1000',
      defaultVcpus: 1,
      defaultMemoryGb: 2,
      defaultDiskGb: 20,
      sound: 'ac97',
      suggestedIsoPattern: 'linux-2.6-legacy-amd64.iso',
      notes: ['Intel E1000 Gigabit NIC & IDE controller maximize installer compatibility', 'Early 2.6 (< 2.6.25) lacks native VirtIO drivers'],
      caveat: 'Kernel 2.6 is end-of-life. Use isolated networking until upgraded to a supported kernel.',
    },
    LEGACY_NON_VIRTIO_BASE,
  ),
  makePreset(
    {
      id: 'linux-kernel-3-x',
      category: 'linux-kernel',
      label: 'Linux Kernel 3.x',
      version: '3.0–3.19',
      releaseNote: 'Legacy · pc-i440fx / VirtIO-Blk',
      defaultDiskGb: 20,
      suggestedIsoPattern: 'linux-3.x-amd64.iso',
      notes: ['Basic VirtIO-Blk & VirtIO-Net supported; pc-i440fx avoids older PCIe/IRQ quirks'],
      caveat: 'Linux 3.x kernels are end-of-life. Restrict to isolated maintenance or migration workloads.',
    },
    LEGACY_VIRTIO_BASE,
  ),
  makePreset(
    {
      id: 'linux-kernel-4-x',
      category: 'linux-kernel',
      label: 'Linux Kernel 4.x',
      version: '4.4–4.19 LTS',
      releaseNote: 'Legacy LTS · q35 / VirtIO-SCSI',
      defaultMemoryGb: 4,
      defaultDiskGb: 32,
      machineType: 'q35',
      cpuModel: 'x86-64-v2-AES',
      diskBus: 'virtio-scsi',
      nicMultiqueue: true,
      rngVirtio: true,
      suggestedIsoPattern: 'linux-4.x-amd64.iso',
      notes: ['q35 chipset with SeaBIOS default for reliable compatibility across 4.4–4.19 ISOs'],
      caveat: 'Linux 4.x kernels are end-of-life. Plan upgrade to 6.1 LTS or newer.',
    },
    LEGACY_VIRTIO_BASE,
  ),
  makePreset({
    id: 'linux-kernel-5-x',
    category: 'linux-kernel',
    label: 'Linux Kernel 5.x (5.4 / 5.10 / 5.15)',
    version: '5.x LTS',
    releaseNote: 'Transition LTS · q35 / OVMF / VirtIO',
    suggestedIsoPattern: 'linux-5.15-lts-amd64.iso',
    notes: ['Full PCIe q35 + UEFI + VirtIO-SCSI & io_uring support (5.10+)'],
  }),
  makePreset({
    id: 'linux-kernel-6-1',
    category: 'linux-kernel',
    label: 'Linux Kernel 6.1 LTS',
    version: '6.1 LTS',
    releaseNote: 'Long-Term Support · q35 / io_uring',
    suggestedIsoPattern: 'linux-6.1-lts-amd64.iso',
    notes: ['Mature LTS kernel with full VirtIO, io_uring, and OVMF UEFI support'],
  }),

  // =========================================================================
  // 5. BSD Family: FreeBSD (7–15), OpenBSD, NetBSD
  // =========================================================================
  makePreset({
    id: 'freebsd-15',
    category: 'bsd',
    group: 'FreeBSD (7–15)',
    label: 'FreeBSD 15.2',
    version: '15.2-RELEASE',
    releaseNote: 'Latest · Dec 2026',
    defaultDiskGb: 32,
    diskBus: 'virtio-blk',
    display: 'std',
    cloudInit: false,
    suggestedIsoPattern: 'FreeBSD-15.2-RELEASE-amd64-disc1.iso',
    notes: ['Native vtbd (virtio-blk) and vtnet (virtio-net) drivers included', 'Use std VGA for reliable console resolution'],
  }),
  makePreset({
    id: 'freebsd-14',
    category: 'bsd',
    group: 'FreeBSD (7–15)',
    label: 'FreeBSD 14.5',
    version: '14.5-RELEASE',
    releaseNote: 'Active Stable · 2026',
    defaultDiskGb: 32,
    diskBus: 'virtio-blk',
    display: 'std',
    cloudInit: false,
    suggestedIsoPattern: 'FreeBSD-14.5-RELEASE-amd64-disc1.iso',
    notes: ['Widely deployed ZFS & pfSense/OPNsense-compatible BSD baseline'],
  }),
  makePreset({
    id: 'freebsd-13',
    category: 'bsd',
    group: 'FreeBSD (7–15)',
    label: 'FreeBSD 13.5',
    version: '13.5-RELEASE',
    releaseNote: 'Legacy Stable',
    lifecycle: 'eol-legacy',
    defaultDiskGb: 32,
    diskBus: 'virtio-blk',
    display: 'std',
    cloudInit: false,
    suggestedIsoPattern: 'FreeBSD-13.5-RELEASE-amd64-disc1.iso',
    notes: ['Supports vtbd, vtnet & UEFI boot cleanly'],
    caveat: 'FreeBSD 13.x is approaching/at end-of-life. Prefer FreeBSD 14.5 or 15.2.',
  }),
  makePreset(
    {
      id: 'freebsd-12',
      category: 'bsd',
      group: 'FreeBSD (7–15)',
      label: 'FreeBSD 12.4',
      version: '12.4-RELEASE',
      releaseNote: 'EOL · pc-i440fx / VirtIO-Blk',
      cloudInit: false,
      suggestedIsoPattern: 'FreeBSD-12.4-RELEASE-amd64-disc1.iso',
      notes: ['Native VirtIO drivers with SeaBIOS default for installer reliability'],
      caveat: 'FreeBSD 12.x is end-of-life. Upgrade to FreeBSD 14.5/15.2.',
    },
    LEGACY_VIRTIO_BASE,
  ),
  makePreset(
    {
      id: 'freebsd-11',
      category: 'bsd',
      group: 'FreeBSD (7–15)',
      label: 'FreeBSD 11.4',
      version: '11.4-RELEASE',
      releaseNote: 'EOL · pc-i440fx / VirtIO-Blk',
      cloudInit: false,
      suggestedIsoPattern: 'FreeBSD-11.4-RELEASE-amd64-disc1.iso',
      notes: ['Supports vtbd (virtio-blk) and vtnet (virtio-net)'],
      caveat: 'FreeBSD 11.x is end-of-life. Use isolated networking only.',
    },
    LEGACY_VIRTIO_BASE,
  ),
  makePreset(
    {
      id: 'freebsd-10',
      category: 'bsd',
      group: 'FreeBSD (7–15)',
      label: 'FreeBSD 10.4',
      version: '10.4-RELEASE',
      releaseNote: 'EOL · pc-i440fx / VirtIO-Blk',
      cloudInit: false,
      suggestedIsoPattern: 'FreeBSD-10.4-RELEASE-amd64-disc1.iso',
      notes: ['First FreeBSD line with out-of-box GENERIC kernel VirtIO drivers'],
      caveat: 'FreeBSD 10.x is end-of-life. Isolate on a non-routed VLAN.',
    },
    LEGACY_VIRTIO_BASE,
  ),
  makePreset(
    {
      id: 'freebsd-9',
      category: 'bsd',
      group: 'FreeBSD (7–15)',
      label: 'FreeBSD 9.3',
      version: '9.3-RELEASE',
      releaseNote: 'EOL · pc-i440fx / IDE / E1000',
      suggestedIsoPattern: 'FreeBSD-9.3-RELEASE-amd64-disc1.iso',
      notes: ['Uses IDE & em(4) Intel E1000 because VirtIO required manual kernel modules on early 9.x'],
      caveat: 'FreeBSD 9.x is end-of-life. Isolate strictly for archival workloads.',
    },
    LEGACY_NON_VIRTIO_BASE,
  ),
  makePreset(
    {
      id: 'freebsd-8',
      category: 'bsd',
      group: 'FreeBSD (7–15)',
      label: 'FreeBSD 8.4',
      version: '8.4-RELEASE',
      releaseNote: 'EOL · pc-i440fx / IDE / E1000',
      suggestedIsoPattern: 'FreeBSD-8.4-RELEASE-amd64-disc1.iso',
      notes: ['Legacy em(4) Intel E1000 + IDE disk profile'],
      caveat: 'FreeBSD 8.x is end-of-life with unpatched vulnerabilities. Isolate strictly.',
    },
    LEGACY_NON_VIRTIO_BASE,
  ),
  makePreset(
    {
      id: 'freebsd-7',
      category: 'bsd',
      group: 'FreeBSD (7–15)',
      label: 'FreeBSD 7.4',
      version: '7.4-RELEASE',
      releaseNote: 'EOL · pc-i440fx / IDE / E1000',
      defaultMemoryGb: 1,
      defaultDiskGb: 12,
      cpuModel: 'qemu64',
      suggestedIsoPattern: 'FreeBSD-7.4-RELEASE-amd64-disc1.iso',
      notes: ['Uses qemu64 CPU, IDE storage & Intel E1000 NIC for legacy FreeBSD 7 stability'],
      caveat: 'FreeBSD 7.x is end-of-life with unpatched vulnerabilities. Isolate strictly on a non-routed VLAN.',
    },
    LEGACY_NON_VIRTIO_BASE,
  ),

  // OpenBSD
  makePreset({
    id: 'openbsd-8',
    category: 'bsd',
    group: 'OpenBSD',
    label: 'OpenBSD 8.0',
    version: '8.0',
    releaseNote: 'Latest · Oct 2026',
    defaultMemoryGb: 2,
    defaultDiskGb: 20,
    diskBus: 'virtio-blk',
    nicMultiqueue: false,
    firmware: 'seabios',
    display: 'std',
    cloudInit: false,
    tabletUsb: false,
    balloonVirtio: false,
    suggestedIsoPattern: 'install80.iso',
    notes: ['Uses OpenBSD vio(4) and vioblk(4) paravirt drivers', 'Memory ballooning disabled for security/stability'],
  }),
  makePreset({
    id: 'openbsd-7',
    category: 'bsd',
    group: 'OpenBSD',
    label: 'OpenBSD 7.x (7.8 / 7.7)',
    version: '7.x',
    releaseNote: 'Previous Stable Line',
    lifecycle: 'eol-legacy',
    defaultMemoryGb: 2,
    defaultDiskGb: 20,
    diskBus: 'virtio-blk',
    nicMultiqueue: false,
    firmware: 'seabios',
    display: 'std',
    cloudInit: false,
    tabletUsb: false,
    balloonVirtio: false,
    suggestedIsoPattern: 'install78.iso',
    notes: ['Uses OpenBSD vio(4) and vioblk(4) paravirt drivers'],
    caveat: 'OpenBSD supports only the latest two releases. Upgrade to OpenBSD 8.0 when possible.',
  }),

  // NetBSD
  makePreset({
    id: 'netbsd-11',
    category: 'bsd',
    group: 'NetBSD',
    label: 'NetBSD 11.1',
    version: '11.1',
    releaseNote: 'Latest · 2026',
    defaultMemoryGb: 2,
    defaultDiskGb: 20,
    diskBus: 'virtio-blk',
    nicMultiqueue: false,
    display: 'std',
    cloudInit: false,
    tabletUsb: false,
    balloonVirtio: false,
    suggestedIsoPattern: 'NetBSD-11.1-amd64.iso',
    notes: ['Supports ld(4) virtio-blk and vioif(4) virtio-net drivers'],
  }),
  makePreset({
    id: 'netbsd-10',
    category: 'bsd',
    group: 'NetBSD',
    label: 'NetBSD 10.2',
    version: '10.2',
    releaseNote: 'Stable · 2026',
    defaultVcpus: 1,
    defaultMemoryGb: 2,
    defaultDiskGb: 16,
    machineType: 'pc-i440fx',
    diskBus: 'virtio-blk',
    nicMultiqueue: false,
    firmware: 'seabios',
    display: 'std',
    cloudInit: false,
    tabletUsb: false,
    rngVirtio: false,
    balloonVirtio: false,
    suggestedIsoPattern: 'NetBSD-10.2-amd64.iso',
    notes: ['Conservative SeaBIOS + pc-i440fx profile for NetBSD 10.x'],
  }),
  makePreset(
    {
      id: 'netbsd-9',
      category: 'bsd',
      group: 'NetBSD',
      label: 'NetBSD 9.4',
      version: '9.4',
      releaseNote: 'Legacy · pc-i440fx / VirtIO-Blk',
      defaultVcpus: 1,
      defaultMemoryGb: 2,
      defaultDiskGb: 16,
      cloudInit: false,
      tabletUsb: false,
      balloonVirtio: false,
      suggestedIsoPattern: 'NetBSD-9.4-amd64.iso',
      notes: ['Uses SeaBIOS + pc-i440fx with ld(4) virtio-blk & vioif(4) virtio-net'],
      caveat: 'NetBSD 9.x is legacy maintenance. Prefer NetBSD 10.2 or 11.1 for new VMs.',
    },
    LEGACY_VIRTIO_BASE,
  ),

  // =========================================================================
  // 6. Microsoft Windows Client (98 – 11)
  // =========================================================================
  makePreset({
    id: 'windows-11',
    category: 'windows',
    group: 'Modern Windows (10–11)',
    label: 'Windows 11 (25H2 / 26H2)',
    version: '11 x64',
    releaseNote: 'Client · UEFI + Secure Boot + vTPM 2.0',
    defaultVcpus: 4,
    defaultMemoryGb: 8,
    defaultDiskGb: 80,
    cpuExtraFlags: WIN_HV_MODERN,
    display: 'qxl',
    sound: 'ich9',
    tpm2Enabled: true,
    secureBoot: true,
    cloudInit: false,
    suggestedIsoPattern: 'Win11_English_x64.iso',
    notes: ['Attach virtio-win-0.1.302.iso during setup to load viostor/vioscsi & NetKVM drivers', 'Requires swtpm emulator for vTPM 2.0'],
  }),
  makePreset({
    id: 'windows-10',
    category: 'windows',
    group: 'Modern Windows (10–11)',
    label: 'Windows 10 (22H2)',
    version: '10 22H2',
    releaseNote: 'Legacy Client · EOL',
    lifecycle: 'eol-legacy',
    defaultMemoryGb: 4,
    defaultDiskGb: 64,
    cpuExtraFlags: WIN_HV_BASE,
    display: 'qxl',
    sound: 'ich9',
    cloudInit: false,
    suggestedIsoPattern: 'Win10_22H2_English_x64.iso',
    notes: ['Attach virtio-win-0.1.302.iso for VirtIO drivers'],
    caveat: 'Windows 10 mainstream support has ended. Prefer Windows 11 or isolate on a restricted VLAN.',
  }),
  makePreset({
    id: 'windows-8-1',
    category: 'windows',
    group: 'Legacy Windows (98–8.1)',
    label: 'Windows 8 / 8.1',
    version: '8.1 x64',
    releaseNote: 'EOL · q35 / SeaBIOS / VirtIO',
    lifecycle: 'eol-legacy',
    defaultVcpus: 2,
    defaultMemoryGb: 4,
    defaultDiskGb: 48,
    cpuExtraFlags: WIN_HV_BASE,
    diskBus: 'virtio-blk',
    firmware: 'seabios',
    display: 'qxl',
    sound: 'ich9',
    cloudInit: false,
    suggestedIsoPattern: 'Win8.1_English_x64.iso',
    notes: ['Uses older virtio-win ISO (0.1.225–0.1.240) if modern driver refuses Win8.1 signature'],
    caveat: 'Windows 8/8.1 reached end-of-life in 2023. Isolate on a non-routed VLAN.',
  }),
  makePreset(
    {
      id: 'windows-7',
      category: 'windows',
      group: 'Legacy Windows (98–8.1)',
      label: 'Windows 7 (SP1)',
      version: '7 SP1 x64',
      releaseNote: 'EOL · pc-i440fx / SATA / E1000',
      defaultVcpus: 2,
      defaultMemoryGb: 4,
      defaultDiskGb: 40,
      cpuExtraFlags: WIN_HV_BASE,
      diskBus: 'sata',
      nicModel: 'e1000',
      sound: 'ich9',
      tabletUsb: true,
      suggestedIsoPattern: 'Win7_SP1_English_x64.iso',
      notes: ['SATA AHCI & Intel E1000 work out of box during setup without extra driver ISO', 'Optional: switch to VirtIO after installing virtio-win 0.1.173 (e1000 is legacy — CVE-2026-144214)'],
      caveat: 'Windows 7 is end-of-life with unpatched vulnerabilities. Legacy e1000 is affected by QEMU PHY loopback UAF (CVE-2026-144214); isolate strictly on a non-routed VLAN and migrate to VirtIO-Net where possible.',
    },
    LEGACY_NON_VIRTIO_BASE,
  ),
  makePreset(
    {
      id: 'windows-vista',
      category: 'windows',
      group: 'Legacy Windows (98–8.1)',
      label: 'Windows Vista (SP2)',
      version: 'Vista SP2',
      releaseNote: 'EOL · pc-i440fx / SATA / E1000',
      defaultVcpus: 2,
      defaultMemoryGb: 2,
      defaultDiskGb: 32,
      diskBus: 'sata',
      nicModel: 'e1000',
      sound: 'ac97',
      suggestedIsoPattern: 'WinVista_SP2_x64.iso',
      notes: ['Uses pc-i440fx + SATA AHCI + Intel E1000 + SeaBIOS for Vista SP2 installer compatibility', 'Legacy e1000 is affected by QEMU PHY loopback UAF (CVE-2026-144214) — use isolated VLAN only'],
      caveat: 'Windows Vista is end-of-life. Isolate strictly on a non-routed VLAN for archival/legacy software; legacy e1000 requires host QEMU patch verification (CVE-2026-144214).',
    },
    LEGACY_NON_VIRTIO_BASE,
  ),
  makePreset(
    {
      id: 'windows-xp',
      category: 'windows',
      group: 'Legacy Windows (98–8.1)',
      label: 'Windows XP (SP3)',
      version: 'XP SP3',
      releaseNote: 'EOL · pc-i440fx / IDE / E1000',
      defaultVcpus: 1,
      defaultMemoryGb: 2,
      defaultDiskGb: 20,
      cpuExtraFlags: ['hv_relaxed', 'hv_spinlocks=0x1fff'],
      diskBus: 'ide',
      nicModel: 'e1000',
      display: 'std',
      sound: 'ac97',
      suggestedIsoPattern: 'en_windows_xp_professional_with_service_pack_3.iso',
      notes: ['Uses IDE disk & Intel E1000 (PRO/1000) for native/simple XP driver support (CVE-2026-144214 — isolate VLAN)', 'Keep -smp 1 during initial XP setup to avoid HAL mismatch'],
      caveat: 'Windows XP is end-of-life with unpatched vulnerabilities. Never expose directly to the internet; legacy e1000 is affected by QEMU PHY loopback UAF (CVE-2026-144214).',
    },
    LEGACY_NON_VIRTIO_BASE,
  ),
  makePreset(
    {
      id: 'windows-2000',
      category: 'windows',
      group: 'Legacy Windows (98–8.1)',
      label: 'Windows 2000 (SP4)',
      version: '2000 SP4',
      releaseNote: 'EOL · pc-i440fx / IDE / RTL8139',
      defaultVcpus: 1,
      defaultMemoryGb: 1,
      defaultDiskGb: 10,
      cpuModel: 'qemu64',
      diskBus: 'ide',
      nicModel: 'rtl8139',
      display: 'cirrus',
      sound: 'ac97',
      suggestedIsoPattern: 'en_windows_2000_pro_sp4.iso',
      notes: ['Single-core PIIX IDE + Cirrus VGA + RTL8139 ensures stable Windows 2000 installation'],
      caveat: 'Windows 2000 is end-of-life. Restrict strictly to isolated archival VLANs.',
    },
    LEGACY_NON_VIRTIO_BASE,
  ),
  makePreset(
    {
      id: 'windows-98',
      category: 'windows',
      group: 'Legacy Windows (98–8.1)',
      label: 'Windows 98 SE',
      version: '98 SE (4.10.2222)',
      releaseNote: 'EOL · pc-i440fx / pentium3 / IDE / RTL8139',
      defaultVcpus: 1,
      defaultMemoryGb: 1,
      defaultDiskGb: 10,
      cpuModel: 'pentium3',
      diskBus: 'ide',
      nicModel: 'rtl8139',
      display: 'cirrus',
      sound: 'ac97',
      suggestedIsoPattern: 'Windows_98_SE_Bootable.iso',
      notes: ['Requires 1 vCPU, legacy pc-i440fx chipset, pentium3 CPU model, IDE disk & Cirrus VGA', 'Form uses 1 GB min integer; cap QEMU RAM to -m 512 manually unless HIMEMX/PATCHMEM is installed'],
      caveat: 'Windows 98 SE is end-of-life and cannot address >512 MB RAM safely without patches or run modern nested hypervisors. Isolate strictly.',
    },
    LEGACY_NON_VIRTIO_BASE,
  ),

  // =========================================================================
  // 7. Microsoft Windows Server (2003 – 2025)
  // =========================================================================
  makePreset({
    id: 'windows-server-2025',
    category: 'windows-server',
    group: 'Modern Server (2016–2025)',
    label: 'Windows Server 2025',
    version: 'Server 2025',
    releaseNote: 'Enterprise LTSC · UEFI + vTPM 2.0',
    defaultVcpus: 4,
    defaultMemoryGb: 8,
    defaultDiskGb: 100,
    cpuExtraFlags: WIN_HV_MODERN,
    tpm2Enabled: true,
    secureBoot: true,
    cloudInit: false,
    suggestedIsoPattern: 'SERVER_EVAL_x64FRE_en-us_2025.iso',
    notes: ['Includes Hyper-V enlightenments for low CPU overhead', 'Attach virtio-win-0.1.302.iso during installation'],
  }),
  makePreset({
    id: 'windows-server-2022',
    category: 'windows-server',
    group: 'Modern Server (2016–2025)',
    label: 'Windows Server 2022',
    version: 'Server 2022',
    releaseNote: 'LTSC · Active Support',
    defaultVcpus: 4,
    defaultMemoryGb: 8,
    defaultDiskGb: 80,
    cpuExtraFlags: WIN_HV_BASE,
    display: 'std',
    cloudInit: false,
    suggestedIsoPattern: 'SERVER_EVAL_x64FRE_en-us_2022.iso',
    notes: ['Stable server LTSC with VirtIO-SCSI & NetKVM (virtio-win 0.1.302)'],
  }),
  makePreset({
    id: 'windows-server-2019',
    category: 'windows-server',
    group: 'Modern Server (2016–2025)',
    label: 'Windows Server 2019',
    version: 'Server 2019',
    releaseNote: 'LTSC · Extended Support',
    defaultVcpus: 4,
    defaultMemoryGb: 8,
    defaultDiskGb: 80,
    cpuExtraFlags: WIN_HV_BASE,
    display: 'std',
    cloudInit: false,
    suggestedIsoPattern: 'SERVER_EVAL_x64FRE_en-us_2019.iso',
    notes: ['Attach virtio-win-0.1.302.iso for vioscsi & NetKVM drivers'],
  }),
  makePreset({
    id: 'windows-server-2016',
    category: 'windows-server',
    group: 'Modern Server (2016–2025)',
    label: 'Windows Server 2016',
    version: 'Server 2016',
    releaseNote: 'LTSC · Extended Support Ending',
    lifecycle: 'eol-legacy',
    defaultVcpus: 2,
    defaultMemoryGb: 4,
    defaultDiskGb: 64,
    cpuExtraFlags: WIN_HV_BASE,
    display: 'std',
    cloudInit: false,
    suggestedIsoPattern: 'SERVER_EVAL_x64FRE_en-us_2016.iso',
    notes: ['Uses UEFI + VirtIO-SCSI with Hyper-V enlightenments'],
    caveat: 'Windows Server 2016 approaches end of extended support (Jan 2027). Plan upgrade to 2022/2025.',
  }),
  makePreset({
    id: 'windows-server-2012-r2',
    category: 'windows-server',
    group: 'Legacy Server (2003–2012 R2)',
    label: 'Windows Server 2012 / 2012 R2',
    version: 'Server 2012 R2',
    releaseNote: 'EOL (ESU Only) · q35 / SeaBIOS / VirtIO',
    lifecycle: 'eol-legacy',
    defaultVcpus: 2,
    defaultMemoryGb: 4,
    defaultDiskGb: 60,
    cpuExtraFlags: WIN_HV_BASE,
    diskBus: 'virtio-blk',
    firmware: 'seabios',
    display: 'std',
    cloudInit: false,
    suggestedIsoPattern: 'en_windows_server_2012_r2_x64_dvd.iso',
    notes: ['Use virtio-win 0.1.240 or older if modern signed drivers reject 2012 R2'],
    caveat: 'Windows Server 2012/R2 standard support ended in 2023 (ESU only). Isolate or migrate.',
  }),
  makePreset(
    {
      id: 'windows-server-2008-r2',
      category: 'windows-server',
      group: 'Legacy Server (2003–2012 R2)',
      label: 'Windows Server 2008 / 2008 R2',
      version: 'Server 2008 R2 SP1',
      releaseNote: 'EOL · pc-i440fx / SATA / E1000',
      defaultVcpus: 2,
      defaultMemoryGb: 4,
      defaultDiskGb: 48,
      cpuExtraFlags: WIN_HV_BASE,
      diskBus: 'sata',
      nicModel: 'e1000',
      display: 'std',
      tabletUsb: true,
      suggestedIsoPattern: 'en_windows_server_2008_r2_sp1_x64_dvd.iso',
      notes: ['SATA AHCI & Intel E1000 allow clean setup without external VirtIO ISO', 'Switch to VirtIO-Net after setup: legacy e1000 is affected by QEMU PHY loopback UAF (CVE-2026-144214)'],
      caveat: 'Windows Server 2008/R2 is end-of-life. Restrict strictly to isolated VLANs and avoid untrusted exposure on legacy e1000 (CVE-2026-144214).',
    },
    LEGACY_NON_VIRTIO_BASE,
  ),
  makePreset(
    {
      id: 'windows-server-2003',
      category: 'windows-server',
      group: 'Legacy Server (2003–2012 R2)',
      label: 'Windows Server 2003 / 2003 R2',
      version: 'Server 2003 R2 SP2',
      releaseNote: 'EOL · pc-i440fx / IDE / E1000',
      defaultVcpus: 1,
      defaultMemoryGb: 2,
      defaultDiskGb: 24,
      cpuExtraFlags: ['hv_relaxed', 'hv_spinlocks=0x1fff'],
      diskBus: 'ide',
      nicModel: 'e1000',
      display: 'std',
      sound: 'ac97',
      suggestedIsoPattern: 'en_win_srv_2003_r2_enterprise_x64.iso',
      notes: ['IDE + Intel E1000 + hv_relaxed/hv_spinlocks avoids timer BSODs on legacy NT 5.2 kernels', 'Legacy e1000 is affected by QEMU PHY loopback UAF (CVE-2026-144214) — air-gapped or isolated VLAN mandatory'],
      caveat: 'Windows Server 2003/R2 is end-of-life with unpatched vulnerabilities. Never expose to untrusted networks; legacy e1000 is affected by CVE-2026-144214.',
    },
    LEGACY_NON_VIRTIO_BASE,
  ),

  // =========================================================================
  // 8. Nested Hypervisors (VMware vSphere/ESXi, Proxmox VE, XenServer / XCP-ng)
  // =========================================================================
  makePreset({
    id: 'nested-esxi-9-1',
    category: 'nested-hypervisor',
    group: 'VMware vSphere / ESX (Nested)',
    label: 'VMware ESXi / ESX 9.1 (Nested)',
    version: '9.1 (VCF 9)',
    releaseNote: 'Latest · May/Dec 2026 (L0 nested=1)',
    defaultVcpus: 4,
    defaultMemoryGb: 16,
    defaultDiskGb: 120,
    machineType: 'q35',
    cpuModel: 'host',
    cpuExtraFlags: ['+vmx', 'vmware-cpuid-freq=on', '+invtsc'],
    diskBus: 'sata',
    nicModel: 'vmxnet3',
    nicMultiqueue: false,
    firmware: 'ovmf-uefi',
    display: 'std',
    sound: 'none',
    cloudInit: false,
    virtio: false,
    rngVirtio: false,
    balloonVirtio: false,
    suggestedIsoPattern: 'VMware-VMvisor-Installer-9.1.iso',
    notes: ['Requires bare-metal L0 kvm_intel nested=1 (replace +vmx with +svm on AMD EPYC/Ryzen)', 'Disable memory ballooning; prefer vmxnet3 NIC + SATA AHCI boot disk (e1000e is legacy non-VirtIO requiring caution & host QEMU verification)'],
    caveat: 'Nested ESXi is for lab, validation, or migration staging only. Verify Broadcom licensing compliance.',
  }),
  makePreset({
    id: 'nested-esxi-8',
    category: 'nested-hypervisor',
    group: 'VMware vSphere / ESX (Nested)',
    label: 'VMware ESXi 8.0 (Nested)',
    version: '8.0 U3',
    releaseNote: 'Nested Lab · SATA / vmxnet3',
    defaultVcpus: 4,
    defaultMemoryGb: 12,
    defaultDiskGb: 100,
    machineType: 'q35',
    cpuModel: 'host',
    cpuExtraFlags: ['+vmx', 'vmware-cpuid-freq=on', '+invtsc'],
    diskBus: 'sata',
    nicModel: 'vmxnet3',
    nicMultiqueue: false,
    firmware: 'ovmf-uefi',
    display: 'std',
    sound: 'none',
    cloudInit: false,
    virtio: false,
    rngVirtio: false,
    balloonVirtio: false,
    suggestedIsoPattern: 'VMware-VMvisor-Installer-8.0U3.iso',
    notes: ['Requires L0 nested=1; replace +vmx with +svm on AMD hosts', 'Enable promiscuous mode / MAC spoofing on virtual bridge for nested VM traffic'],
    caveat: 'Intended for lab & v2v migration testing only.',
  }),
  makePreset({
    id: 'nested-esxi-7',
    category: 'nested-hypervisor',
    group: 'VMware vSphere / ESX (Nested)',
    label: 'VMware ESXi 7.0 (Nested)',
    version: '7.0 U3',
    releaseNote: 'Legacy Lab · SATA / e1000e',
    lifecycle: 'eol-legacy',
    defaultVcpus: 4,
    defaultMemoryGb: 8,
    defaultDiskGb: 80,
    machineType: 'q35',
    cpuModel: 'host',
    cpuExtraFlags: ['+vmx', 'vmware-cpuid-freq=on'],
    diskBus: 'sata',
    nicModel: 'e1000e',
    nicMultiqueue: false,
    firmware: 'ovmf-uefi',
    display: 'std',
    sound: 'none',
    cloudInit: false,
    virtio: false,
    rngVirtio: false,
    balloonVirtio: false,
    suggestedIsoPattern: 'VMware-VMvisor-Installer-7.0U3.iso',
    notes: ['Uses e1000e + SATA AHCI for reliable nested ESXi 7.0 installation', 'e1000e is a legacy non-VirtIO emulated NIC (distinct from e1000 CVE-2026-144214) — isolate on lab VLAN & verify host QEMU patches'],
    caveat: 'VMware ESXi 7.0 general support has ended. Use only in isolated migration labs with verified host QEMU patches for legacy e1000e.',
  }),
  makePreset({
    id: 'nested-proxmox-9',
    category: 'nested-hypervisor',
    group: 'Proxmox VE (Nested)',
    label: 'Proxmox VE 9.3 (Nested)',
    version: '9.3',
    releaseNote: 'Latest · Nov 2026 (Debian 13 base)',
    defaultVcpus: 4,
    defaultMemoryGb: 16,
    defaultDiskGb: 120,
    machineType: 'q35',
    cpuModel: 'host',
    cpuExtraFlags: ['+vmx'],
    diskBus: 'virtio-scsi',
    nicModel: 'virtio-net-pci',
    nicMultiqueue: true,
    firmware: 'ovmf-uefi',
    display: 'std',
    sound: 'none',
    cloudInit: false,
    virtio: true,
    balloonVirtio: false,
    suggestedIsoPattern: 'proxmox-ve_9.3-1.iso',
    notes: ['Requires bare-metal L0 nested=1 (replace +vmx with +svm on AMD EPYC/Ryzen hosts)', 'VirtIO-SCSI & VirtIO-Net multi-queue run natively inside Proxmox VE 9.3 (Debian 13)'],
  }),
  makePreset({
    id: 'nested-proxmox-8',
    category: 'nested-hypervisor',
    group: 'Proxmox VE (Nested)',
    label: 'Proxmox VE 8.x (Nested)',
    version: '8.4',
    releaseNote: 'Previous Stable (Debian 12 base)',
    defaultVcpus: 4,
    defaultMemoryGb: 12,
    defaultDiskGb: 100,
    machineType: 'q35',
    cpuModel: 'host',
    cpuExtraFlags: ['+vmx'],
    diskBus: 'virtio-scsi',
    nicModel: 'virtio-net-pci',
    nicMultiqueue: true,
    firmware: 'ovmf-uefi',
    display: 'std',
    sound: 'none',
    cloudInit: false,
    virtio: true,
    balloonVirtio: false,
    suggestedIsoPattern: 'proxmox-ve_8.4-1.iso',
    notes: ['Requires L0 nested=1; replace +vmx with +svm on AMD hosts', 'Memory ballooning disabled to avoid L1/L2 double-reclaim overhead'],
  }),
  makePreset({
    id: 'nested-xenserver-9',
    category: 'nested-hypervisor',
    group: 'XenServer / XCP-ng (Nested)',
    label: 'XenServer 9 (Nested)',
    version: '9.0 (Xen 4.21)',
    releaseNote: 'Latest · Jul 2026 (Dom0 Linux 6.x)',
    defaultVcpus: 4,
    defaultMemoryGb: 12,
    defaultDiskGb: 100,
    machineType: 'q35',
    cpuModel: 'host',
    cpuExtraFlags: ['+vmx'],
    diskBus: 'sata',
    nicModel: 'e1000',
    nicMultiqueue: false,
    firmware: 'ovmf-uefi',
    display: 'std',
    sound: 'none',
    cloudInit: false,
    virtio: false,
    rngVirtio: false,
    balloonVirtio: false,
    suggestedIsoPattern: 'XenServer-9.0-install-cd.iso',
    notes: ['Xen 4.21 nested Dom0 requires bare-metal L0 nested=1 (use +svm on AMD hosts)', 'Uses SATA AHCI & Intel E1000 NIC for stable XenServer installer compatibility — isolate lab VLAN (CVE-2026-144214)'],
    caveat: 'Disable host memory ballooning; nested Xen HVM guests require nested VT-x/AMD-V passthrough. Legacy e1000 is affected by QEMU PHY loopback UAF (CVE-2026-144214) — isolate strictly.',
  }),
  makePreset({
    id: 'nested-xcpng-8-3',
    category: 'nested-hypervisor',
    group: 'XenServer / XCP-ng (Nested)',
    label: 'XCP-ng 8.3 (Nested)',
    version: '8.3 LTS',
    releaseNote: 'Open-Source XenServer Fork',
    defaultVcpus: 4,
    defaultMemoryGb: 8,
    defaultDiskGb: 80,
    machineType: 'q35',
    cpuModel: 'host',
    cpuExtraFlags: ['+vmx'],
    diskBus: 'sata',
    nicModel: 'e1000',
    nicMultiqueue: false,
    firmware: 'seabios',
    display: 'std',
    sound: 'none',
    cloudInit: false,
    virtio: false,
    rngVirtio: false,
    balloonVirtio: false,
    suggestedIsoPattern: 'xcp-ng-8.3.0.iso',
    notes: ['Requires L0 nested=1 (use +svm on AMD hosts); SATA AHCI + E1000 + SeaBIOS maximizes lab reliability', 'Legacy e1000 is affected by QEMU PHY loopback UAF (CVE-2026-144214) — isolate strictly on a non-routed lab VLAN'],
    caveat: 'Legacy e1000 NIC is exposed to QEMU PHY loopback UAF (CVE-2026-144214). Restrict nested XCP-ng lab guests to isolated VLANs and verify host QEMU patches.',
  }),

  // =========================================================================
  // 9. Apple macOS (OpenCore / Intel x86_64 caveats)
  // =========================================================================
  makePreset({
    id: 'macos-26-tahoe',
    category: 'macos',
    label: 'macOS 26 (Tahoe) — Intel x86_64',
    version: '26.7.5',
    releaseNote: 'Final Intel-patched line · 2026',
    lifecycle: 'reference-only',
    defaultVcpus: 4,
    defaultMemoryGb: 8,
    defaultDiskGb: 100,
    cpuModel: 'Haswell-noTSX',
    cpuExtraFlags: ['vendor=GenuineIntel', '+invtsc', 'vmware-cpuid-freq=on', '+ssse3', '+sse4.2', '+avx', '+avx2'],
    diskBus: 'sata',
    nicModel: 'vmxnet3',
    nicMultiqueue: false,
    display: 'std',
    sound: 'ich9',
    cloudInit: false,
    virtio: false,
    rngVirtio: false,
    balloonVirtio: false,
    suggestedIsoPattern: 'macOS-26-Tahoe-OpenCore.iso',
    notes: ['Requires OpenCore bootloader ISO + SATA AHCI + vmxnet3 NIC', 'Apple SMC device key must be supplied separately on host'],
    caveat: 'Apple macOS SLA permits virtualization only on genuine Apple-branded hardware. Reference QEMU profile only; no Apple binaries or keys are bundled.',
  }),
  makePreset({
    id: 'macos-27-golden-gate',
    category: 'macos',
    label: 'macOS 27 (Golden Gate)',
    version: '27.3.1',
    releaseNote: 'Latest · Dec 2026 (Apple Silicon only)',
    lifecycle: 'reference-only',
    intelKvmSupported: false,
    defaultVcpus: 4,
    defaultMemoryGb: 8,
    defaultDiskGb: 120,
    cpuModel: 'Haswell-noTSX',
    cpuExtraFlags: ['vendor=GenuineIntel'],
    diskBus: 'sata',
    nicModel: 'vmxnet3',
    nicMultiqueue: false,
    display: 'std',
    sound: 'ich9',
    cloudInit: false,
    virtio: false,
    rngVirtio: false,
    balloonVirtio: false,
    suggestedIsoPattern: 'macOS-27-GoldenGate.ipsw',
    notes: ['Apple Silicon (ARM64) only — use macOS 26 (Tahoe) for Intel x86_64 hosts'],
    caveat: 'macOS 27 is not bootable under x86_64 QEMU/KVM. Use genuine Apple Silicon hardware (Virtualization.framework) or select macOS 26 (Tahoe) reference profile.',
  }),

  // =========================================================================
  // 10. MikroTik RouterOS / CHR
  // =========================================================================
  makePreset({
    id: 'mikrotik-ros-7',
    category: 'mikrotik',
    label: 'MikroTik RouterOS v7 (7.20+ Stable)',
    version: '7.20+',
    releaseNote: 'Stable · Optimized VirtIO multi-queue',
    defaultVcpus: 2,
    defaultMemoryGb: 1,
    defaultDiskGb: 10,
    diskBus: 'virtio-blk',
    firmware: 'seabios',
    display: 'std',
    cloudInit: false,
    tabletUsb: false,
    rngVirtio: false,
    balloonVirtio: false,
    suggestedIsoPattern: 'mikrotik-7.20-x86_64.iso',
    notes: ['RouterOS 7.20+ overhauled VirtIO-Net throughput for multi-Gbps routing', 'host CPU exposes AES-NI for IPsec/WireGuard acceleration'],
  }),
  makePreset(
    {
      id: 'mikrotik-ros-6',
      category: 'mikrotik',
      label: 'MikroTik RouterOS v6 (Legacy)',
      version: '6.49.x',
      releaseNote: 'Legacy · pc-i440fx / IDE / E1000',
      defaultVcpus: 1,
      defaultMemoryGb: 1,
      defaultDiskGb: 10,
      suggestedIsoPattern: 'mikrotik-6.49-x86.iso',
      notes: ['Uses IDE disk & Intel E1000 NIC for legacy RouterOS v6 compatibility'],
      caveat: 'RouterOS v6 is legacy long-term maintenance only. Prefer RouterOS v7 (7.20+) for new deployments.',
    },
    LEGACY_NON_VIRTIO_BASE,
  ),
];

export function getPresetsByCategory(category: GuestOsCategory): GuestOsPreset[] {
  return GUEST_OS_PRESETS.filter((p) => p.category === category);
}

export function getGuestPresetById(id: string): GuestOsPreset | undefined {
  return GUEST_OS_PRESETS.find((p) => p.id === id);
}

function sanitizeToken(value: string, fallback: string): string {
  const cleaned = value.trim().replace(/[^a-zA-Z0-9._-]/g, '');
  if (!cleaned || cleaned.includes('..')) return fallback;
  return cleaned;
}

export interface QemuPreviewOptions {
  vmName: string;
  vcpus: number;
  memoryGb: number;
  diskGb: number;
  diskFormat: DiskFormat;
  machineType: QemuMachineType;
  cpuModel: string;
  diskBus: QemuDiskBus;
  nicModel: QemuNicModel;
  firmware: QemuFirmware;
  display: QemuDisplay;
  tpm2Enabled: boolean;
  secureBoot: boolean;
  cloudInit: boolean;
  isoFilename?: string;
  extraCpuFlags?: string[];
  nicMultiqueue?: boolean;
  vlan?: number;
  networkBridge?: string;
  storagePool?: string;
  balloonVirtio?: boolean;
  sound?: string;
  usbTablet?: boolean;
  rngVirtio?: boolean;
}

export function buildQemuPreviewArgs(opts: QemuPreviewOptions): string[] {
  const safeName = sanitizeToken(opts.vmName || 'vm-guest', 'vm-guest');
  const safeCpu = sanitizeToken(opts.cpuModel || 'host', 'host');
  const safeBridge = sanitizeToken(opts.networkBridge || 'vmbr0', 'vmbr0');
  const safePool = sanitizeToken(opts.storagePool || 'local', 'local');
  const cpuFlags = opts.extraCpuFlags && opts.extraCpuFlags.length > 0
    ? `${safeCpu},${opts.extraCpuFlags.map((f) => f.replace(/[^a-zA-Z0-9_=+-]/g, '')).filter(Boolean).join(',')}`
    : safeCpu;

  const machineSpec = opts.machineType === 'q35'
    ? 'type=q35,accel=kvm,kernel-irqchip=on'
    : 'type=pc-i440fx,accel=kvm';

  const memoryMb = Math.max(256, Math.round(opts.memoryGb * 1024));
  const vcpus = Math.max(1, Math.min(128, Math.round(opts.vcpus)));

  const args: string[] = [
    'qemu-system-x86_64',
    '-name', safeName,
    '-machine', machineSpec,
    '-cpu', cpuFlags,
    '-smp', String(vcpus),
    '-m', String(memoryMb),
    '-enable-kvm',
  ];

  // Firmware
  if (opts.firmware === 'ovmf-uefi') {
    const codeFile = opts.secureBoot
      ? '/usr/share/OVMF/OVMF_CODE_4M.secboot.fd'
      : '/usr/share/OVMF/OVMF_CODE_4M.fd';
    args.push(
      '-drive', `if=pflash,format=raw,readonly=on,file=${codeFile}`,
      '-drive', `if=pflash,format=raw,file=/var/lib/sparkve/nvram/${safeName}_VARS.fd`,
    );
  }

  // Primary disk bus + storage format
  const diskFile = opts.diskFormat === 'rbd'
    ? `rbd:${safePool}/${safeName}`
    : `/var/lib/sparkve/images/${safeName}.${opts.diskFormat}`;
  const diskFmt = opts.diskFormat === 'rbd' ? 'raw' : opts.diskFormat;

  if (opts.diskBus === 'virtio-scsi') {
    args.push(
      '-device', 'virtio-scsi-pci,id=scsi0',
      '-drive', `file=${diskFile},if=none,id=drive0,format=${diskFmt},cache=none,aio=io_uring`,
      '-device', 'scsi-hd,bus=scsi0.0,drive=drive0',
    );
  } else if (opts.diskBus === 'virtio-blk') {
    args.push('-drive', `file=${diskFile},if=virtio,format=${diskFmt},cache=none,aio=io_uring`);
  } else if (opts.diskBus === 'sata') {
    args.push(
      '-device', 'ich9-ahci,id=sata0',
      '-drive', `file=${diskFile},if=none,id=drive0,format=${diskFmt}`,
      '-device', 'ide-hd,bus=sata0.0,drive=drive0',
    );
  } else if (opts.diskBus === 'scsi') {
    args.push(
      '-device', 'lsi53c895a,id=scsi0',
      '-drive', `file=${diskFile},if=none,id=drive0,format=${diskFmt}`,
      '-device', 'scsi-hd,bus=scsi0.0,drive=drive0',
    );
  } else {
    args.push('-drive', `file=${diskFile},if=ide,index=0,media=disk,format=${diskFmt}`);
  }

  // Install ISO media
  const rawIso = (opts.isoFilename ?? '').trim();
  if (rawIso && !rawIso.includes('..') && !rawIso.includes('/') && !rawIso.includes('\\') && /\.iso$/i.test(rawIso)) {
    const safeIso = rawIso.replace(/[^a-zA-Z0-9._-]/g, '');
    const isoIf = opts.machineType === 'pc-i440fx' || opts.diskBus === 'ide' ? 'ide' : 'none';
    if (isoIf === 'ide') {
      args.push('-drive', `file=/var/lib/sparkve/iso/${safeIso},media=cdrom,readonly=on,if=ide,index=1`);
    } else {
      args.push(
        '-drive', `file=/var/lib/sparkve/iso/${safeIso},media=cdrom,readonly=on,if=none,id=cdrom0`,
        '-device', 'ide-cd,drive=cdrom0',
      );
    }
    args.push('-boot', 'order=dc');
  }

  // Network (VLAN tagging must be configured on the host bridge/tap port, never appended as #vlan= in -netdev)
  const mqSuffix = opts.nicModel === 'virtio-net-pci' && opts.nicMultiqueue && vcpus > 1
    ? `,mq=on,vectors=${vcpus * 2 + 2}`
    : '';
  args.push(
    '-netdev', `bridge,id=net0,br=${safeBridge}`,
    '-device', `${opts.nicModel},netdev=net0${mqSuffix}`,
  );

  // Balloon, RNG, USB tablet & optional audio device
  if (opts.balloonVirtio !== false) {
    args.push('-device', 'virtio-balloon-pci');
  }
  if (opts.rngVirtio !== false) {
    args.push('-device', 'virtio-rng-pci');
  }
  if (opts.usbTablet) {
    args.push('-usb', '-device', 'usb-tablet');
  }
  if (opts.sound && opts.sound !== 'none') {
    if (opts.sound === 'ich9' || opts.sound === 'intel-hda') {
      args.push('-device', 'ich9-intel-hda', '-device', 'hda-duplex');
    } else if (opts.sound === 'ac97') {
      args.push('-device', 'AC97');
    } else if (opts.sound === 'sb16') {
      args.push('-device', 'sb16');
    }
  }

  // Display
  const vgaMap: Record<QemuDisplay, string> = {
    'virtio-gpu': 'virtio',
    qxl: 'qxl',
    std: 'std',
    cirrus: 'cirrus',
  };
  args.push('-vga', vgaMap[opts.display]);

  // vTPM 2.0
  if (opts.tpm2Enabled) {
    args.push(
      '-chardev', `socket,id=chrtpm,path=/run/sparkve/tpm/${safeName}.sock`,
      '-tpmdev', 'emulator,id=tpm0,chardev=chrtpm',
      '-device', 'tpm-tis,tpmdev=tpm0',
    );
  }

  // Cloud-Init seed
  if (opts.cloudInit) {
    args.push('-drive', `file=/var/lib/sparkve/cloudinit/${safeName}-seed.iso,media=cdrom,readonly=on`);
  }

  args.push('-qmp', `unix:/run/sparkve/qmp/${safeName}.sock,server=on,wait=off`);
  return args;
}
