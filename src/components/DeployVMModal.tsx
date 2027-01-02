import { useEffect, useMemo, useState, type FormEvent } from 'react';
import { AlertTriangle, Check, Copy, Cpu, HardDrive, Info, Terminal, X } from 'lucide-react';
import type { ClusterNode, DiskFormat, NetworkBridge, OSImage, StoragePool, VMInstance } from '../types/sparkve';
import { validateNewVMInput } from '../utils/sparkve';
import {
  buildQemuPreviewArgs,
  getGuestPresetById,
  getPresetsByCategory,
  GUEST_OS_CATEGORIES,
  type GuestOsCategory,
  type GuestOsPreset,
  type QemuDiskBus,
  type QemuDisplay,
  type QemuFirmware,
  type QemuMachineType,
  type QemuNicModel,
} from '../data/guestOsPresets';

export interface DeployVMPayload {
  name: string;
  nodeId: string;
  osType: VMInstance['osType'];
  vcpus: number;
  memoryGb: number;
  diskGb: number;
  diskFormat: DiskFormat;
  storagePool: string;
  networkBridge: string;
  vlan: number;
  tpm2Enabled: boolean;
  cloudInit: boolean;
  virtio: boolean;
  uefi: boolean;
  haEnabled: boolean;
  description: string;
  isoImage?: string;
  qemuProfile?: {
    presetId: string;
    machineType: QemuMachineType;
    cpuModel: string;
    diskBus: QemuDiskBus;
    nicModel: QemuNicModel;
    firmware: QemuFirmware;
    display: QemuDisplay;
    secureBoot: boolean;
  };
}

interface BootLogoMeta {
  banner: string;
  menuMessage: string;
  splashAvailable: boolean;
  ptyEnabled: boolean;
}

interface DeployVMModalProps {
  open: boolean;
  onClose: () => void;
  nodes: ClusterNode[];
  storages: StoragePool[];
  networks: NetworkBridge[];
  images?: OSImage[];
  apiFetch?: <T,>(url: string, options?: RequestInit) => Promise<T>;
  onDeploy: (payload: DeployVMPayload) => Promise<void>;
}

const DEFAULT_PRESET_ID = 'debian-13';

export function DeployVMModal({
  open,
  onClose,
  nodes,
  storages,
  networks,
  images = [],
  apiFetch,
  onDeploy,
}: DeployVMModalProps) {
  const initialPreset = getGuestPresetById(DEFAULT_PRESET_ID)!;

  const [name, setName] = useState('');
  const [nodeId, setNodeId] = useState(nodes[0]?.id ?? 'local');
  const [category, setCategory] = useState<GuestOsCategory>(initialPreset.category);
  const [presetId, setPresetId] = useState<string>(initialPreset.id);
  const [osType, setOsType] = useState<VMInstance['osType']>(initialPreset.label);

  const [vcpus, setVcpus] = useState(initialPreset.defaultVcpus);
  const [memoryGb, setMemoryGb] = useState(initialPreset.defaultMemoryGb);
  const [diskGb, setDiskGb] = useState(initialPreset.defaultDiskGb);
  const [diskFormat, setDiskFormat] = useState<DiskFormat>(initialPreset.defaultDiskFormat);
  const [storagePool, setStoragePool] = useState(storages[0]?.name ?? '');
  const [networkBridge, setNetworkBridge] = useState(networks.find((n) => n.type === 'bridge')?.name ?? '');
  const [vlan, setVlan] = useState(0);
  const [isoImage, setIsoImage] = useState(initialPreset.suggestedIsoPattern);

  // QEMU/KVM hardware profile (auto-populated from OS preset, user-overridable)
  const [machineType, setMachineType] = useState<QemuMachineType>(initialPreset.machineType);
  const [cpuModel, setCpuModel] = useState(initialPreset.cpuModel);
  const [diskBus, setDiskBus] = useState<QemuDiskBus>(initialPreset.diskBus);
  const [nicModel, setNicModel] = useState<QemuNicModel>(initialPreset.nicModel);
  const [firmware, setFirmware] = useState<QemuFirmware>(initialPreset.firmware);
  const [display, setDisplay] = useState<QemuDisplay>(initialPreset.display);
  const [secureBoot, setSecureBoot] = useState(initialPreset.secureBoot);

  const [tpm2Enabled, setTpm2Enabled] = useState(initialPreset.tpm2Enabled);
  const [cloudInit, setCloudInit] = useState(initialPreset.cloudInit);
  const [virtio, setVirtio] = useState(initialPreset.virtio);
  const [uefi, setUefi] = useState(initialPreset.firmware === 'ovmf-uefi');
  const [haEnabled, setHaEnabled] = useState(false);
  const [description, setDescription] = useState('');
  const [errors, setErrors] = useState<Record<string, string>>({});
  const [submitting, setSubmitting] = useState(false);
  const [submitError, setSubmitError] = useState('');
  const [showCliPreview, setShowCliPreview] = useState(true);
  const [copiedCli, setCopiedCli] = useState(false);
  const [showBootLogo, setShowBootLogo] = useState(false);
  const [bootLogo, setBootLogo] = useState<BootLogoMeta | null>(null);
  const [bootLogoErr, setBootLogoErr] = useState('');
  const [copiedFwCfg, setCopiedFwCfg] = useState(false);

  useEffect(() => {
    if (!open || !apiFetch) return;
    let active = true;
    setBootLogoErr('');
    void apiFetch<BootLogoMeta>('/api/meta/boot-logo')
      .then((res) => {
        if (active) setBootLogo(res);
      })
      .catch((err) => {
        if (active) {
          setBootLogo(null);
          setBootLogoErr(err instanceof Error ? err.message : 'Boot logo metadata unavailable.');
        }
      });
    return () => {
      active = false;
    };
  }, [open, apiFetch]);

  const activePreset = getGuestPresetById(presetId) ?? initialPreset;
  const categoryPresets = useMemo(() => getPresetsByCategory(category), [category]);
  const isoImages = useMemo(() => images.filter((img) => img.kind === 'iso' || img.format === 'iso'), [images]);

  const applyPreset = (preset: GuestOsPreset) => {
    setPresetId(preset.id);
    setCategory(preset.category);
    setOsType(preset.label);
    setVcpus(preset.defaultVcpus);
    setMemoryGb(preset.defaultMemoryGb);
    setDiskGb(preset.defaultDiskGb);
    setDiskFormat(preset.defaultDiskFormat);
    setMachineType(preset.machineType);
    setCpuModel(preset.cpuModel);
    setDiskBus(preset.diskBus);
    setNicModel(preset.nicModel);
    setFirmware(preset.firmware);
    setDisplay(preset.display);
    setSecureBoot(preset.secureBoot);
    setTpm2Enabled(preset.tpm2Enabled);
    setCloudInit(preset.cloudInit);
    setVirtio(preset.virtio);
    setUefi(preset.firmware === 'ovmf-uefi');
    setIsoImage(preset.suggestedIsoPattern);
    setErrors({});
  };

  useEffect(() => {
    if (!open || submitting) return;
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') onClose();
    };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, [open, submitting, onClose]);

  const qemuPreviewCmd = useMemo(() => {
    const args = buildQemuPreviewArgs({
      vmName: name || activePreset.id,
      vcpus,
      memoryGb,
      diskGb,
      diskFormat,
      machineType,
      cpuModel,
      diskBus,
      nicModel,
      firmware: uefi ? 'ovmf-uefi' : firmware === 'ovmf-uefi' ? 'seabios' : firmware,
      display,
      tpm2Enabled,
      secureBoot,
      cloudInit,
      isoFilename: isoImage,
      extraCpuFlags: activePreset.cpuExtraFlags,
      nicMultiqueue: activePreset.nicMultiqueue,
      vlan,
      networkBridge: networkBridge || 'vmbr0',
      storagePool: storagePool || 'local',
    });
    const lines: string[] = [];
    for (let i = 0; i < args.length; i += 1) {
      const token = args[i];
      if (token.startsWith('-') && i + 1 < args.length && !args[i + 1].startsWith('-')) {
        lines.push(`  ${token} ${args[i + 1]}`);
        i += 1;
      } else if (i === 0) {
        lines.push(token);
      } else {
        lines.push(`  ${token}`);
      }
    }
    return lines.join(' \\\n');
  }, [
    name,
    activePreset,
    vcpus,
    memoryGb,
    diskGb,
    diskFormat,
    machineType,
    cpuModel,
    diskBus,
    nicModel,
    firmware,
    uefi,
    display,
    tpm2Enabled,
    secureBoot,
    cloudInit,
    isoImage,
    vlan,
    networkBridge,
    storagePool,
  ]);

  if (!open) return null;

  const handleCopyCli = async () => {
    try {
      await navigator.clipboard.writeText(qemuPreviewCmd);
      setCopiedCli(true);
      window.setTimeout(() => setCopiedCli(false), 1800);
    } catch {
      // Ignore clipboard denials in sandboxed frames
    }
  };

  const handleSubmit = async (e: FormEvent) => {
    e.preventDefault();
    setSubmitError('');
    const validation = validateNewVMInput({ name, vcpus, memoryGb, diskGb, vlan });
    setErrors(validation);
    if (Object.keys(validation).length > 0) return;

    setSubmitting(true);
    try {
      await onDeploy({
        name: name.trim(),
        nodeId,
        osType,
        vcpus,
        memoryGb,
        diskGb,
        diskFormat,
        storagePool,
        networkBridge,
        vlan,
        tpm2Enabled,
        cloudInit,
        virtio,
        uefi,
        haEnabled,
        description: description.trim(),
        isoImage: isoImage.trim() || undefined,
        qemuProfile: {
          presetId: activePreset.id,
          machineType,
          cpuModel,
          diskBus,
          nicModel,
          firmware: uefi ? 'ovmf-uefi' : 'seabios',
          display,
          secureBoot,
        },
      });
      setName('');
      setDescription('');
      setErrors({});
      onClose();
    } catch (err) {
      setSubmitError(err instanceof Error ? err.message : 'Failed to deploy VM.');
    } finally {
      setSubmitting(false);
    }
  };

  const inputClass =
    'w-full px-3 py-2 text-sm rounded-md border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016] text-slate-900 dark:text-slate-100 focus:outline-2 focus:outline-blue-600';
  const labelClass = 'block text-xs font-medium text-slate-700 dark:text-slate-300 mb-1.5';

  return (
    <div
      className="fixed inset-0 z-50 flex items-center justify-center bg-slate-950/65 p-4"
      role="dialog"
      aria-modal="true"
      aria-labelledby="deploy-vm-title"
    >
      <div className="w-full max-w-4xl max-h-[92dvh] overflow-y-auto rounded-lg bg-white dark:bg-[#121922] border border-slate-200 dark:border-slate-800 shadow-xl">
        <div className="px-6 py-4 flex items-center justify-between border-b border-slate-200 dark:border-slate-800 sticky top-0 bg-white dark:bg-[#121922] z-10">
          <div>
            <h2 id="deploy-vm-title" className="text-lg font-semibold text-slate-900 dark:text-slate-100">
              Create Virtual Machine from ISO
            </h2>
            <p className="text-xs text-slate-500 dark:text-slate-400 mt-0.5">
              OS-aware default templates (2026 releases) with native QEMU/KVM hardware tuning
            </p>
          </div>
          <button
            type="button"
            onClick={onClose}
            aria-label="Close deploy VM dialog"
            className="p-2 rounded text-slate-500 hover:bg-slate-100 dark:text-slate-400 dark:hover:bg-slate-800"
          >
            <X className="w-4 h-4" />
          </button>
        </div>

        <form onSubmit={handleSubmit} noValidate className="p-6 space-y-5">
          {submitError && (
            <div className="p-3 rounded-md bg-rose-50 dark:bg-rose-950/40 border border-rose-200 dark:border-rose-800 text-sm text-rose-700 dark:text-rose-300">
              {submitError}
            </div>
          )}

          {/* Step 1: OS Family Tabs (VMware / VirtualBox style wizard) */}
          <div className="space-y-3">
            <div className="flex flex-wrap gap-1.5 border-b border-slate-200 dark:border-slate-800 pb-2.5">
              {GUEST_OS_CATEGORIES.map((cat) => {
                const active = cat.id === category;
                return (
                  <button
                    key={cat.id}
                    type="button"
                    onClick={() => {
                      setCategory(cat.id);
                      const first = getPresetsByCategory(cat.id)[0];
                      if (first) applyPreset(first);
                    }}
                    className={`px-3 py-1.5 text-xs font-medium rounded-md transition-colors whitespace-nowrap ${
                      active
                        ? 'bg-blue-600 text-white'
                        : 'bg-slate-100 dark:bg-[#0B1016] text-slate-700 dark:text-slate-300 hover:bg-slate-200 dark:hover:bg-slate-800 border border-slate-200 dark:border-slate-800'
                    }`}
                  >
                    {cat.shortLabel}
                  </button>
                );
              })}
            </div>

            <div className="grid grid-cols-1 sm:grid-cols-2 gap-4">
              <div>
                <label htmlFor="vm-os-preset" className={labelClass}>
                  Guest OS & Version Preset
                </label>
                <select
                  id="vm-os-preset"
                  value={presetId}
                  onChange={(e) => {
                    const next = getGuestPresetById(e.target.value);
                    if (next) applyPreset(next);
                  }}
                  className={inputClass}
                >
                  {(() => {
                    const grouped = new Map<string, GuestOsPreset[]>();
                    const ungrouped: GuestOsPreset[] = [];
                    for (const p of categoryPresets) {
                      if (p.group) {
                        const list = grouped.get(p.group) ?? [];
                        list.push(p);
                        grouped.set(p.group, list);
                      } else {
                        ungrouped.push(p);
                      }
                    }
                    return (
                      <>
                        {Array.from(grouped.entries()).map(([groupLabel, items]) => (
                          <optgroup key={groupLabel} label={groupLabel}>
                            {items.map((p) => (
                              <option key={p.id} value={p.id}>
                                {p.label} — {p.releaseNote}
                              </option>
                            ))}
                          </optgroup>
                        ))}
                        {ungrouped.map((p) => (
                          <option key={p.id} value={p.id}>
                            {p.label} — {p.releaseNote}
                          </option>
                        ))}
                      </>
                    );
                  })()}
                </select>
              </div>

              <div>
                <label htmlFor="vm-iso" className={labelClass}>
                  Install ISO Image (filename or registered image)
                </label>
                <input
                  id="vm-iso"
                  type="text"
                  list="sparkve-iso-list"
                  value={isoImage}
                  onChange={(e) => setIsoImage(e.target.value)}
                  placeholder="e.g. debian-13.8.0-amd64-netinst.iso"
                  className={`${inputClass} font-mono text-xs`}
                />
                {isoImages.length > 0 && (
                  <datalist id="sparkve-iso-list">
                    {isoImages.map((img) => (
                      <option key={img.id} value={img.filename}>
                        {img.name} ({img.sizeGb} GB)
                      </option>
                    ))}
                  </datalist>
                )}
              </div>
            </div>

            {activePreset.caveat ? (
              <div className="p-3 rounded-md bg-amber-50 dark:bg-amber-950/30 border border-amber-200 dark:border-amber-800/70 flex items-start gap-2.5 text-xs text-amber-800 dark:text-amber-300">
                <AlertTriangle className="w-4 h-4 shrink-0 mt-0.5" aria-hidden="true" />
                <div>
                  <span className="font-semibold">
                    {activePreset.lifecycle === 'eol-legacy' ? 'Legacy / EOL Notice: ' : 'Platform Notice: '}
                  </span>
                  {activePreset.caveat}
                </div>
              </div>
            ) : (
              <div className="p-2.5 rounded-md bg-slate-50 dark:bg-[#0B1016] border border-slate-200 dark:border-slate-800 flex items-start gap-2 text-xs text-slate-600 dark:text-slate-400">
                <Info className="w-3.5 h-3.5 shrink-0 mt-0.5 text-blue-500" aria-hidden="true" />
                <span>{activePreset.notes.join(' · ')}</span>
              </div>
            )}
          </div>

          {/* Step 2: Identity & Placement */}
          <div className="grid grid-cols-1 sm:grid-cols-3 gap-4">
            <div>
              <label htmlFor="vm-name" className={labelClass}>
                VM Hostname
              </label>
              <input
                id="vm-name"
                type="text"
                value={name}
                onChange={(e) => setName(e.target.value)}
                placeholder={`e.g. ${activePreset.id}-01`}
                className={inputClass}
              />
              {errors.name && <p className="text-xs text-rose-600 dark:text-rose-400 mt-1">{errors.name}</p>}
            </div>

            <div>
              <label htmlFor="vm-node" className={labelClass}>
                Target Node
              </label>
              <select
                id="vm-node"
                value={nodeId}
                onChange={(e) => setNodeId(e.target.value)}
                className={inputClass}
              >
                {nodes.map((n) => (
                  <option key={n.id} value={n.id}>
                    {n.id} — {n.cpuCores}c / {n.memoryTotalGb}GB ({n.status})
                  </option>
                ))}
              </select>
            </div>

            <div>
              <label htmlFor="vm-storage" className={labelClass}>
                Storage Pool
              </label>
              <select
                id="vm-storage"
                value={storagePool}
                onChange={(e) => setStoragePool(e.target.value)}
                className={inputClass}
              >
                {storages.length === 0 && <option value="">No pool configured (local)</option>}
                {storages.map((s) => (
                  <option key={s.id} value={s.name}>
                    {s.name} ({s.type})
                  </option>
                ))}
              </select>
            </div>
          </div>

          {/* Step 3: Compute & Storage Sizing */}
          <div className="grid grid-cols-2 sm:grid-cols-4 gap-4">
            <div>
              <label htmlFor="vm-vcpus" className={labelClass}>
                vCPUs
              </label>
              <input
                id="vm-vcpus"
                type="number"
                min={1}
                max={128}
                value={vcpus}
                onChange={(e) => setVcpus(Number(e.target.value))}
                className={`${inputClass} font-mono tabular-nums`}
              />
              {errors.vcpus && <p className="text-xs text-rose-600 dark:text-rose-400 mt-1">{errors.vcpus}</p>}
            </div>

            <div>
              <label htmlFor="vm-ram" className={labelClass}>
                Memory (GB)
              </label>
              <input
                id="vm-ram"
                type="number"
                min={1}
                max={1024}
                value={memoryGb}
                onChange={(e) => setMemoryGb(Number(e.target.value))}
                className={`${inputClass} font-mono tabular-nums`}
              />
              {errors.memoryGb && <p className="text-xs text-rose-600 dark:text-rose-400 mt-1">{errors.memoryGb}</p>}
            </div>

            <div>
              <label htmlFor="vm-disk" className={labelClass}>
                Disk (GB)
              </label>
              <input
                id="vm-disk"
                type="number"
                min={10}
                max={16384}
                value={diskGb}
                onChange={(e) => setDiskGb(Number(e.target.value))}
                className={`${inputClass} font-mono tabular-nums`}
              />
              {errors.diskGb && <p className="text-xs text-rose-600 dark:text-rose-400 mt-1">{errors.diskGb}</p>}
            </div>

            <div>
              <label htmlFor="vm-format" className={labelClass}>
                Disk Format
              </label>
              <select
                id="vm-format"
                value={diskFormat}
                onChange={(e) => setDiskFormat(e.target.value as DiskFormat)}
                className={`${inputClass} font-mono`}
              >
                <option value="qcow2">QCOW2</option>
                <option value="raw">RAW</option>
                <option value="rbd">RBD</option>
              </select>
            </div>
          </div>

          {/* Step 4: QEMU/KVM Hardware Defaults */}
          <div className="rounded-lg border border-slate-200 dark:border-slate-800 bg-slate-50/60 dark:bg-[#0B1016]/70 p-4 space-y-3">
            <div className="flex items-center gap-2 text-xs font-semibold text-slate-800 dark:text-slate-200">
              <Cpu className="w-3.5 h-3.5 text-blue-500" aria-hidden="true" />
              QEMU/KVM Hardware Profile (auto-tuned for {activePreset.label})
            </div>

            <div className="grid grid-cols-2 sm:grid-cols-3 lg:grid-cols-6 gap-3">
              <div>
                <label htmlFor="qemu-machine" className="block text-[11px] font-medium text-slate-500 dark:text-slate-400 mb-1">
                  Machine
                </label>
                <select
                  id="qemu-machine"
                  value={machineType}
                  onChange={(e) => setMachineType(e.target.value as QemuMachineType)}
                  className="w-full px-2.5 py-1.5 text-xs font-mono rounded border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#121922] text-slate-900 dark:text-slate-100"
                >
                  <option value="q35">q35 (PCIe)</option>
                  <option value="pc-i440fx">pc-i440fx</option>
                </select>
              </div>

              <div>
                <label htmlFor="qemu-cpu" className="block text-[11px] font-medium text-slate-500 dark:text-slate-400 mb-1">
                  CPU Model
                </label>
                <input
                  id="qemu-cpu"
                  type="text"
                  value={cpuModel}
                  onChange={(e) => setCpuModel(e.target.value)}
                  className="w-full px-2.5 py-1.5 text-xs font-mono rounded border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#121922] text-slate-900 dark:text-slate-100"
                />
              </div>

              <div>
                <label htmlFor="qemu-disk-bus" className="block text-[11px] font-medium text-slate-500 dark:text-slate-400 mb-1">
                  Disk Bus
                </label>
                <select
                  id="qemu-disk-bus"
                  value={diskBus}
                  onChange={(e) => setDiskBus(e.target.value as QemuDiskBus)}
                  className="w-full px-2.5 py-1.5 text-xs font-mono rounded border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#121922] text-slate-900 dark:text-slate-100"
                >
                  <option value="virtio-scsi">virtio-scsi</option>
                  <option value="virtio-blk">virtio-blk</option>
                  <option value="sata">sata (AHCI)</option>
                  <option value="scsi">scsi (LSI)</option>
                  <option value="ide">ide (legacy)</option>
                </select>
              </div>

              <div>
                <label htmlFor="qemu-nic" className="block text-[11px] font-medium text-slate-500 dark:text-slate-400 mb-1">
                  NIC Model
                </label>
                <select
                  id="qemu-nic"
                  value={nicModel}
                  onChange={(e) => setNicModel(e.target.value as QemuNicModel)}
                  className="w-full px-2.5 py-1.5 text-xs font-mono rounded border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#121922] text-slate-900 dark:text-slate-100"
                >
                  <option value="virtio-net-pci">virtio-net (recommended)</option>
                  <option value="e1000">e1000 (legacy — isolated VLAN only; CVE-2026-144214)</option>
                  <option value="e1000e">e1000e (legacy non-VirtIO — caution / verify host)</option>
                  <option value="rtl8139">rtl8139 (legacy)</option>
                  <option value="vmxnet3">vmxnet3</option>
                </select>
              </div>

              <div>
                <label htmlFor="qemu-fw" className="block text-[11px] font-medium text-slate-500 dark:text-slate-400 mb-1">
                  Firmware
                </label>
                <select
                  id="qemu-fw"
                  value={uefi ? 'ovmf-uefi' : 'seabios'}
                  onChange={(e) => {
                    const nextFw = e.target.value as QemuFirmware;
                    setFirmware(nextFw);
                    setUefi(nextFw === 'ovmf-uefi');
                    if (nextFw !== 'ovmf-uefi') setSecureBoot(false);
                  }}
                  className="w-full px-2.5 py-1.5 text-xs font-mono rounded border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#121922] text-slate-900 dark:text-slate-100"
                >
                  <option value="ovmf-uefi">OVMF UEFI</option>
                  <option value="seabios">SeaBIOS</option>
                </select>
              </div>

              <div>
                <label htmlFor="qemu-display" className="block text-[11px] font-medium text-slate-500 dark:text-slate-400 mb-1">
                  Display
                </label>
                <select
                  id="qemu-display"
                  value={display}
                  onChange={(e) => setDisplay(e.target.value as QemuDisplay)}
                  className="w-full px-2.5 py-1.5 text-xs font-mono rounded border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#121922] text-slate-900 dark:text-slate-100"
                >
                  <option value="virtio-gpu">virtio-gpu</option>
                  <option value="qxl">qxl</option>
                  <option value="std">std (VGA)</option>
                  <option value="cirrus">cirrus</option>
                </select>
              </div>
            </div>

            {nicModel === 'e1000' && (
              <div
                role="alert"
                className="flex items-start gap-2 rounded-lg border border-rose-300/80 dark:border-rose-700/60 bg-rose-50/90 dark:bg-rose-950/35 px-3 py-2 text-[11px] text-rose-900 dark:text-rose-200"
              >
                <i className="fa-solid fa-triangle-exclamation mt-0.5 shrink-0" aria-hidden="true" />
                <span>
                  <strong className="font-semibold">Legacy e1000 warning (CVE-2026-144214):</strong> QEMU{' '}
                  <code className="font-mono">e1000</code> PHY loopback use-after-free affects legacy emulation.
                  Isolate strictly on a dedicated ACL-restricted VLAN (no WAN exposure), verify host QEMU patches,
                  and switch to <code className="font-mono">virtio-net-pci</code> after driver setup.
                  {vlan === 0 ? ' Current VLAN tag is 0 (untagged) — set VLAN Tag > 0.' : ''}
                </span>
              </div>
            )}

            {nicModel === 'e1000e' && (
              <div
                role="alert"
                className="flex items-start gap-2 rounded-lg border border-amber-300/80 dark:border-amber-700/60 bg-amber-50/90 dark:bg-amber-950/35 px-3 py-2 text-[11px] text-amber-900 dark:text-amber-200"
              >
                <i className="fa-solid fa-triangle-exclamation mt-0.5 shrink-0" aria-hidden="true" />
                <span>
                  <strong className="font-semibold">Legacy non-VirtIO e1000e caution:</strong> Separate from the{' '}
                  <code className="font-mono">e1000</code> PHY loopback advisory (CVE-2026-144214),{' '}
                  <code className="font-mono">e1000e</code> remains legacy emulated hardware requiring VLAN isolation
                  and host QEMU patch verification. Prefer <code className="font-mono">virtio-net-pci</code> or{' '}
                  <code className="font-mono">vmxnet3</code> when guest drivers support it.
                  {vlan === 0 ? ' Current VLAN tag is 0 (untagged) — set VLAN Tag > 0.' : ''}
                </span>
              </div>
            )}

            <div className="grid grid-cols-1 sm:grid-cols-2 gap-3 pt-1">
              <div>
                <label htmlFor="vm-bridge" className="block text-[11px] font-medium text-slate-500 dark:text-slate-400 mb-1">
                  Network Bridge
                </label>
                <select
                  id="vm-bridge"
                  value={networkBridge}
                  onChange={(e) => setNetworkBridge(e.target.value)}
                  className="w-full px-2.5 py-1.5 text-xs font-mono rounded border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#121922] text-slate-900 dark:text-slate-100"
                >
                  {networks.length === 0 && <option value="">No bridge configured (vmbr0)</option>}
                  {networks.map((n) => (
                    <option key={n.id} value={n.name}>
                      {n.name} ({n.cidr})
                    </option>
                  ))}
                </select>
              </div>

              <div>
                <label htmlFor="vm-vlan" className="block text-[11px] font-medium text-slate-500 dark:text-slate-400 mb-1">
                  VLAN Tag (0 = untagged)
                </label>
                <input
                  id="vm-vlan"
                  type="number"
                  min={0}
                  max={4094}
                  value={vlan}
                  onChange={(e) => setVlan(Number(e.target.value))}
                  className="w-full px-2.5 py-1.5 text-xs font-mono tabular-nums rounded border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#121922] text-slate-900 dark:text-slate-100"
                />
                {errors.vlan && <p className="text-xs text-rose-600 dark:text-rose-400 mt-1">{errors.vlan}</p>}
              </div>
            </div>

            <div className="grid grid-cols-2 sm:grid-cols-3 lg:grid-cols-5 gap-2.5 pt-1">
              {[
                { id: 'opt-cloudinit', label: 'Cloud-Init', checked: cloudInit, onChange: setCloudInit },
                { id: 'opt-virtio', label: 'VirtIO', checked: virtio, onChange: setVirtio },
                { id: 'opt-secboot', label: 'Secure Boot', checked: secureBoot, onChange: (v: boolean) => { setSecureBoot(v); if (v) { setUefi(true); setFirmware('ovmf-uefi'); } } },
                { id: 'opt-tpm2', label: 'vTPM 2.0', checked: tpm2Enabled, onChange: setTpm2Enabled },
                { id: 'opt-ha', label: 'HA Rule', checked: haEnabled, onChange: setHaEnabled },
              ].map((opt) => (
                <label
                  key={opt.id}
                  htmlFor={opt.id}
                  className="flex items-center gap-2 text-xs font-medium text-slate-700 dark:text-slate-300 cursor-pointer"
                >
                  <input
                    id={opt.id}
                    type="checkbox"
                    checked={opt.checked}
                    onChange={(e) => opt.onChange(e.target.checked)}
                    className="rounded border-slate-300 dark:border-slate-700 text-blue-600 focus:ring-blue-600"
                  />
                  {opt.label}
                </label>
              ))}
            </div>
          </div>

          {/* Step 5: Live QEMU/KVM CLI Config Preview */}
          <div className="rounded-lg border border-slate-200 dark:border-slate-800 overflow-hidden">
            <div className="px-3.5 py-2 bg-slate-100 dark:bg-[#0B1016] border-b border-slate-200 dark:border-slate-800 flex items-center justify-between">
              <button
                type="button"
                onClick={() => setShowCliPreview((v) => !v)}
                className="flex items-center gap-2 text-xs font-semibold text-slate-700 dark:text-slate-200 cursor-pointer"
              >
                <Terminal className="w-3.5 h-3.5 text-emerald-500" aria-hidden="true" />
                QEMU/KVM Command Preview {showCliPreview ? '▾' : '▸'}
              </button>
              <button
                type="button"
                onClick={() => void handleCopyCli()}
                className="inline-flex items-center gap-1 px-2 py-1 text-[11px] font-medium rounded border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#121922] text-slate-700 dark:text-slate-200 hover:bg-slate-50 dark:hover:bg-slate-800 cursor-pointer"
              >
                {copiedCli ? <Check className="w-3 h-3 text-emerald-500" /> : <Copy className="w-3 h-3" />}
                {copiedCli ? 'Copied' : 'Copy'}
              </button>
            </div>
            {showCliPreview && (
              <pre className="p-3 text-[11px] leading-relaxed font-mono bg-slate-950 text-slate-200 overflow-x-auto max-h-48 whitespace-pre-wrap break-all">
                {qemuPreviewCmd}
              </pre>
            )}
          </div>

          {/* Collapsible SparkVE-HyperVisor Boot Logo (ASCII + SeaBIOS fw_cfg BMP) */}
          {apiFetch && (
            <div className="rounded-lg border border-indigo-200/80 dark:border-indigo-500/30 overflow-hidden min-w-0">
              <button
                type="button"
                onClick={() => setShowBootLogo((v) => !v)}
                aria-expanded={showBootLogo}
                className="w-full px-3.5 py-2 bg-gradient-to-r from-indigo-50/80 via-blue-50/60 to-cyan-50/60 dark:from-indigo-950/40 dark:via-[#0B1016] dark:to-cyan-950/30 flex flex-wrap items-center justify-between gap-2 text-left text-xs font-semibold text-indigo-800 dark:text-indigo-200 cursor-pointer"
              >
                <span className="flex items-center gap-2 min-w-0">
                  <img src="/sparkve-emblem.png" alt="" width={512} height={220} draggable={false} className="h-4 w-auto shrink-0 object-contain select-none dark:hidden" />
                  <img src="/sparkve-emblem-dark.png" alt="" width={512} height={220} draggable={false} className="hidden h-4 w-auto shrink-0 object-contain select-none dark:block" />
                  <span className="break-words">SparkVE-HyperVisor QEMU/KVM Boot Logo (ASCII + SeaBIOS fw_cfg BMP)</span>
                </span>
                <span className="flex items-center gap-2 shrink-0">
                  {bootLogo && (
                    <span
                      className={`px-2 py-0.5 rounded-full text-[10px] font-mono font-bold ${
                        bootLogo.splashAvailable
                          ? 'bg-emerald-500/15 text-emerald-700 dark:text-emerald-300'
                          : 'bg-slate-500/15 text-slate-600 dark:text-slate-300'
                      }`}
                    >
                      {bootLogo.splashAvailable ? 'BMP READY' : 'BMP PENDING'}
                    </span>
                  )}
                  <span aria-hidden="true">{showBootLogo ? '▾' : '▸'}</span>
                </span>
              </button>
              {showBootLogo && (
                <div className="p-3 bg-[#070b12] space-y-2.5 min-w-0">
                  {bootLogoErr && (
                    <p className="text-xs text-amber-300 break-words">{bootLogoErr}</p>
                  )}
                  {bootLogo && (
                    <>
                      <pre className="text-[10px] sm:text-[11px] leading-tight font-mono text-cyan-300 overflow-x-auto">
                        {bootLogo.banner}
                      </pre>
                      <div className="flex flex-wrap items-center justify-between gap-2 pt-2 border-t border-slate-800 text-[11px] font-mono text-slate-300">
                        <span className="break-words">
                          SeaBIOS: <span className="text-indigo-300">sparkve-bootsplash.bmp</span> (640×480 24-bit BMP) · {bootLogo.menuMessage}
                        </span>
                        <button
                          type="button"
                          onClick={async () => {
                            const snippet =
                              '-fw_cfg name=opt/bootsplash.bmp,file=/var/lib/sparkve/branding/sparkve-bootsplash.bmp -fw_cfg name=etc/boot-menu-wait,string=3000 -fw_cfg name=etc/boot-menu-message,string=SparkVE-HyperVisor';
                            try {
                              await navigator.clipboard.writeText(snippet);
                              setCopiedFwCfg(true);
                              window.setTimeout(() => setCopiedFwCfg(false), 1800);
                            } catch {
                              setBootLogoErr('Clipboard access denied.');
                            }
                          }}
                          className="inline-flex items-center gap-1 px-2 py-0.5 rounded border border-slate-700 bg-slate-900 text-slate-200 hover:bg-slate-800 cursor-pointer shrink-0"
                        >
                          <i className={`fa-solid ${copiedFwCfg ? 'fa-check text-emerald-400' : 'fa-copy'}`} aria-hidden="true" />
                          {copiedFwCfg ? 'Copied' : 'Copy fw_cfg'}
                        </button>
                      </div>
                    </>
                  )}
                </div>
              )}
            </div>
          )}

          <div>
            <label htmlFor="vm-desc" className={labelClass}>
              Description (optional)
            </label>
            <input
              id="vm-desc"
              type="text"
              value={description}
              onChange={(e) => setDescription(e.target.value)}
              placeholder="Workload purpose or owner notes"
              className={inputClass}
            />
          </div>

          <div className="pt-4 border-t border-slate-200 dark:border-slate-800 flex flex-wrap items-center justify-between gap-3">
            <span className="inline-flex items-center gap-1.5 text-[11px] text-slate-500 dark:text-slate-400">
              <HardDrive className="w-3.5 h-3.5" aria-hidden="true" />
              Preset: <span className="font-mono text-slate-700 dark:text-slate-300">{activePreset.id}</span>
            </span>
            <div className="flex items-center gap-3">
              <button
                type="button"
                onClick={onClose}
                className="px-4 py-2 text-sm font-medium rounded-md border border-slate-300 dark:border-slate-700 text-slate-700 dark:text-slate-300 hover:bg-slate-50 dark:hover:bg-slate-800"
              >
                Cancel
              </button>
              <button
                type="submit"
                disabled={submitting}
                className="px-4 py-2 text-sm font-medium rounded-md bg-blue-600 hover:bg-blue-700 text-white disabled:opacity-50"
              >
                {submitting ? 'Deploying…' : 'Create & Boot VM'}
              </button>
            </div>
          </div>
        </form>
      </div>
    </div>
  );
}
