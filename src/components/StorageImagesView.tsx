import { useState, useEffect, type FormEvent } from 'react';
import { Plus, X, Edit3, Database, Rocket, Upload, HardDrive, Cpu, Copy, Check, Layers, Search } from 'lucide-react';
import type {
  CloudInitTemplate,
  ClusterOverview,
  RBDImage,
  Role,
  StoragePool,
  StorageType,
} from '../types/sparkve';
import { formatPercent, hasPermission } from '../utils/sparkve';
import { handleTabListKeyDown } from '../utils/tabKeyboard';
import { StatusText } from './StatusText';
import { SectionHeader } from './ui/SectionHeader';
import { ConfirmButton } from './ConfirmButton';

type StorageTab = 'pool' | 'content' | 'health' | 'passthrough';
type ImageTab = 'pool' | 'content' | 'upload' | 'inspector';

interface StorageViewProps {
  data: ClusterOverview;
  role: Role;
  apiFetch?: <T,>(url: string, options?: RequestInit) => Promise<T>;
  onAddStorage: (payload: {
    name: string;
    type: StorageType;
    content: string;
    path: string;
    shared: boolean;
    totalGb: number;
    monitors?: string;
    secretRef?: string;
  }) => Promise<void>;
  onUpdateStorage: (id: string, payload: Partial<StoragePool>) => Promise<void>;
  onDeleteStorage: (id: string) => Promise<void>;
  onListRbd: (poolId: string) => Promise<RBDImage[]>;
  onCreateRbd: (poolId: string, name: string, sizeGb: number) => Promise<void>;
  onDeleteRbd: (poolId: string, imageName: string) => Promise<void>;
}

export function StorageView({
  data,
  role,
  apiFetch,
  onAddStorage,
  onUpdateStorage,
  onDeleteStorage,
  onListRbd,
  onCreateRbd,
  onDeleteRbd,
}: StorageViewProps) {
  const canManage = hasPermission(role, 'storage:manage');
  const [activeTab, setActiveTab] = useState<StorageTab>('pool');
  const [modalOpen, setModalOpen] = useState(false);
  const [editingPool, setEditingPool] = useState<StoragePool | null>(null);
  const [name, setName] = useState('');
  const [type, setType] = useState<StorageType>('NFS');
  const [path, setPath] = useState('');
  const [content, setContent] = useState('Disk images, Backups');
  const [totalGb, setTotalGb] = useState(4096);
  const [shared, setShared] = useState(true);
  const [secretRef, setSecretRef] = useState('');
  const [formError, setFormError] = useState('');

  const [rbdPool, setRbdPool] = useState<StoragePool | null>(null);
  const [rbdImages, setRbdImages] = useState<RBDImage[]>([]);
  const [rbdErr, setRbdErr] = useState('');
  const [newRbdName, setNewRbdName] = useState('');
  const [newRbdSizeGb, setNewRbdSizeGb] = useState(20);
  const [rbdCreating, setRbdCreating] = useState(false);
  const [smartDisks, setSmartDisks] = useState<Array<{
    device: string;
    model: string;
    healthy: boolean;
    temperatureC?: number;
    powerOnHours?: number;
    percentageUsed?: number;
  }>>([]);
  const [smartMessage, setSmartMessage] = useState('');
  const [smartLoading, setSmartLoading] = useState(false);

  const [discovery, setDiscovery] = useState<{
    lvmAvailable: boolean;
    lvmSummary?: string;
    mountsOutput?: string;
    multipathAvailable: boolean;
    multipathOutput?: string;
    iscsiAvailable: boolean;
  } | null>(null);
  const [discoveryError, setDiscoveryError] = useState('');
  const [discoveryLoading, setDiscoveryLoading] = useState(false);

  const [vfioBdf, setVfioBdf] = useState('');
  const [vfioHideRom, setVfioHideRom] = useState(false);
  const [vfioResult, setVfioResult] = useState<{ appliedToHost: boolean; bdf: string; xml: string } | null>(null);
  const [vfioError, setVfioError] = useState('');
  const [vfioLoading, setVfioLoading] = useState(false);
  const [vfioCopied, setVfioCopied] = useState(false);

  const loadStorageDiscovery = async () => {
    if (!apiFetch) return;
    setDiscoveryLoading(true);
    setDiscoveryError('');
    try {
      const res = await apiFetch<{
        lvmAvailable: boolean;
        lvmSummary?: string;
        mountsOutput?: string;
        multipathAvailable: boolean;
        multipathOutput?: string;
        iscsiAvailable: boolean;
      }>('/api/storage/discovery');
      setDiscovery(res);
    } catch (err) {
      setDiscovery(null);
      setDiscoveryError(err instanceof Error ? err.message : 'Storage discovery probe failed.');
    } finally {
      setDiscoveryLoading(false);
    }
  };

  const handleBuildVfioXml = async (e: FormEvent) => {
    e.preventDefault();
    if (!apiFetch) return;
    setVfioError('');
    setVfioCopied(false);
    setVfioLoading(true);
    try {
      const res = await apiFetch<{ appliedToHost: boolean; bdf: string; xml: string }>('/api/host/vfio-xml', {
        method: 'POST',
        body: JSON.stringify({ bdf: vfioBdf.trim(), hideRom: vfioHideRom }),
      });
      setVfioResult(res);
    } catch (err) {
      setVfioResult(null);
      setVfioError(err instanceof Error ? err.message : 'Failed to generate VFIO hostdev XML.');
    } finally {
      setVfioLoading(false);
    }
  };

  const handleCopyVfio = async () => {
    if (!vfioResult?.xml) return;
    try {
      await navigator.clipboard.writeText(vfioResult.xml);
      setVfioCopied(true);
      window.setTimeout(() => setVfioCopied(false), 2000);
    } catch {
      setVfioError('Clipboard access denied. Copy the XML manually.');
    }
  };

  const loadSmartHealth = async () => {
    if (!apiFetch) return;
    setSmartLoading(true);
    setSmartMessage('');
    try {
      const res = await apiFetch<{
        count: number;
        disks: Array<{
          device: string;
          model: string;
          healthy: boolean;
          temperatureC?: number;
          powerOnHours?: number;
          percentageUsed?: number;
        }>;
      }>('/api/host/smart');
      setSmartDisks(res.disks ?? []);
      if ((res.disks ?? []).length === 0) {
        setSmartMessage('No physical SMART-capable disks reported by smartctl on this host.');
      }
    } catch (err) {
      setSmartDisks([]);
      setSmartMessage(err instanceof Error ? err.message : 'SMART probe unavailable on this host.');
    } finally {
      setSmartLoading(false);
    }
  };

  useEffect(() => {
    if (!modalOpen && !rbdPool) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        setModalOpen(false);
        setRbdPool(null);
      }
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [modalOpen, rbdPool]);

  const openCreate = () => {
    setEditingPool(null);
    setName('');
    setType('NFS');
    setPath('');
    setContent('Disk images, Backups');
    setTotalGb(4096);
    setShared(true);
    setSecretRef('');
    setFormError('');
    setModalOpen(true);
  };

  const openEdit = (pool: StoragePool) => {
    setEditingPool(pool);
    setName(pool.name);
    setType(pool.type);
    setPath(pool.path);
    setContent(pool.content);
    setTotalGb(pool.totalGb);
    setShared(pool.shared);
    setSecretRef(pool.secretRef ?? '');
    setFormError('');
    setModalOpen(true);
  };

  const openRbd = async (pool: StoragePool) => {
    setRbdPool(pool);
    setRbdErr('');
    try {
      const list = await onListRbd(pool.id);
      setRbdImages(list);
    } catch (err) {
      setRbdErr(err instanceof Error ? err.message : 'Unable to load RBD volumes.');
      setRbdImages([]);
    }
  };

  const handleSubmit = async (e: FormEvent) => {
    e.preventDefault();
    setFormError('');
    if (!editingPool && !/^[a-zA-Z0-9][a-zA-Z0-9_-]{1,48}$/.test(name.trim())) {
      setFormError('Pool name must use letters, numbers, dashes, or underscores.');
      return;
    }
    if (path.trim().length < 2) {
      setFormError('Provide a valid mount path, RBD pool, or export URI.');
      return;
    }
    try {
      if (editingPool) {
        await onUpdateStorage(editingPool.id, {
          path: path.trim(),
          content: content.trim(),
          shared,
          totalGb,
          secretRef: secretRef.trim() || undefined,
        });
      } else {
        await onAddStorage({
          name: name.trim(),
          type,
          path: path.trim(),
          content: content.trim(),
          shared,
          totalGb,
          secretRef: secretRef.trim() || undefined,
        });
      }
      setModalOpen(false);
    } catch (err) {
      setFormError(err instanceof Error ? err.message : 'Failed to save pool.');
    }
  };

  const storageTabs: ReadonlyArray<{ id: StorageTab; label: string; count?: number; icon: typeof HardDrive }> = [
    { id: 'pool', label: 'Pool', count: data.storages.length + (data.hostPools?.length ?? 0), icon: HardDrive },
    { id: 'content', label: 'Content', count: data.images.length + data.cloudInitTemplates.length, icon: Layers },
    { id: 'health', label: 'Health & Discovery', icon: Database },
    { id: 'passthrough', label: 'Passthrough', icon: Cpu },
  ];

  return (
    <div className="space-y-5 min-w-0">
      <section className="rounded-xl border border-slate-200 dark:border-slate-800 bg-white dark:bg-[#121922] p-4 sm:p-5 min-w-0">
        <SectionHeader
          as="h1"
          title="Storage Pools"
          subtitle="Ceph-RBD volume browser, ZFS NVMe, NFS, iSCSI, and local pools · Secret references via env/vault only"
          badge={data.hostPools && data.hostPools.length > 0 ? `${data.hostPools.length} Live ZFS` : `${data.storages.length} Pools`}
          tone={data.hostPools && data.hostPools.length > 0 ? 'success' : 'info'}
          icon={<HardDrive className="w-4 h-4" aria-hidden="true" />}
          actions={
            <button
              type="button"
              disabled={!canManage}
              onClick={openCreate}
              className="inline-flex items-center gap-2 px-3.5 py-2 text-xs font-medium rounded-lg bg-blue-600 hover:bg-blue-700 text-white disabled:opacity-45 whitespace-nowrap cursor-pointer"
            >
              <Plus className="w-3.5 h-3.5" aria-hidden="true" />
              Add Pool
            </button>
          }
        />

        <div
          role="tablist"
          aria-label="Storage management tabs"
          onKeyDown={(e) => handleTabListKeyDown(e, storageTabs.map((t) => t.id), activeTab, setActiveTab)}
          className="mt-4 flex flex-wrap gap-1.5 border-t border-slate-200 dark:border-slate-800 pt-3.5"
        >
          {storageTabs.map((tab) => {
            const Icon = tab.icon;
            const active = activeTab === tab.id;
            return (
              <button
                key={tab.id}
                type="button"
                role="tab"
                id={`storage-tab-${tab.id}`}
                aria-selected={active}
                aria-controls={`storage-panel-${tab.id}`}
                tabIndex={active ? 0 : -1}
                onClick={() => setActiveTab(tab.id)}
                className={`inline-flex items-center gap-2 px-3 py-1.5 text-xs font-semibold rounded-lg border transition-colors whitespace-nowrap cursor-pointer ${
                  active
                    ? 'bg-indigo-600 text-white border-indigo-600'
                    : 'bg-slate-50 dark:bg-[#0B1016] text-slate-700 dark:text-slate-300 border-slate-200 dark:border-slate-700 hover:bg-slate-100 dark:hover:bg-slate-800'
                }`}
              >
                <Icon className="w-3.5 h-3.5" aria-hidden="true" />
                {tab.label}
                {typeof tab.count === 'number' && (
                  <span
                    className={`rounded px-1.5 py-0.5 font-mono text-[10px] tabular-nums ${
                      active
                        ? 'bg-white/20 text-white'
                        : 'bg-slate-200/80 dark:bg-slate-800 text-slate-700 dark:text-slate-300'
                    }`}
                  >
                    {tab.count}
                  </span>
                )}
              </button>
            );
          })}
        </div>
      </section>

      {activeTab === 'pool' && (
      <div role="tabpanel" id="storage-panel-pool" aria-labelledby="storage-tab-pool" className="space-y-5">
      {data.hostPools && data.hostPools.length > 0 && (
        <section className="bg-white dark:bg-[#121922] border border-emerald-200 dark:border-emerald-900/60 rounded-lg overflow-hidden">
          <div className="px-5 py-3 border-b border-emerald-100 dark:border-emerald-900/40 bg-emerald-50/50 dark:bg-emerald-950/20 flex items-center justify-between gap-2">
            <div>
              <h2 className="text-sm font-semibold text-slate-900 dark:text-slate-100">
                Live Host OpenZFS Pools
              </h2>
              <p className="text-[11px] text-slate-500 dark:text-slate-400">
                Observed directly from host <code className="font-mono">zpool list</code> (read-only live probe)
              </p>
            </div>
            <span className="text-[11px] font-mono font-semibold text-emerald-700 dark:text-emerald-400">
              {data.hostPools.length} LIVE
            </span>
          </div>
          <div className="overflow-x-auto">
            <table className="w-full min-w-[540px] text-sm">
              <thead>
                <tr className="border-b border-slate-200 dark:border-slate-800 text-xs text-slate-500 dark:text-slate-400 bg-slate-50/70 dark:bg-[#0E141C]">
                  <th scope="col" className="text-left font-medium px-5 py-2">Pool</th>
                  <th scope="col" className="text-left font-medium px-4 py-2">Health</th>
                  <th scope="col" className="text-right font-medium px-4 py-2">Allocated</th>
                  <th scope="col" className="text-right font-medium px-4 py-2">Free</th>
                  <th scope="col" className="text-right font-medium px-5 py-2">Total</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-slate-200 dark:divide-slate-800/80">
                {data.hostPools.map((hp) => {
                  const gib = (b: number) => `${(b / (1024 ** 3)).toFixed(2)} GiB`;
                  return (
                    <tr key={hp.name} className="hover:bg-slate-50 dark:hover:bg-slate-800/40">
                      <td className="px-5 py-2.5 font-mono text-xs font-semibold text-slate-900 dark:text-slate-100">{hp.name}</td>
                      <td className="px-4 py-2.5">
                        <StatusText status={hp.health === 'ONLINE' ? 'online' : 'warning'} label={hp.health} />
                      </td>
                      <td className="px-4 py-2.5 text-right font-mono text-xs tabular-nums">{gib(hp.allocBytes)}</td>
                      <td className="px-4 py-2.5 text-right font-mono text-xs tabular-nums">{gib(hp.freeBytes)}</td>
                      <td className="px-5 py-2.5 text-right font-mono text-xs tabular-nums font-medium">{gib(hp.sizeBytes)}</td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>
        </section>
      )}

      <section className="bg-white dark:bg-[#121922] border border-slate-200 dark:border-slate-800 rounded-lg overflow-hidden">
        <div className="overflow-x-auto">
          <table className="w-full min-w-[760px] text-sm">
            <thead>
              <tr className="border-b border-slate-200 dark:border-slate-800 text-xs text-slate-500 dark:text-slate-400 bg-slate-50/70 dark:bg-[#0E141C]">
                <th scope="col" className="text-left font-medium px-5 py-2.5 whitespace-nowrap">Pool</th>
                <th scope="col" className="text-left font-medium px-4 py-2.5 whitespace-nowrap">Backend / Path</th>
                <th scope="col" className="text-left font-medium px-4 py-2.5 whitespace-nowrap">Scope</th>
                <th scope="col" className="text-left font-medium px-4 py-2.5 w-44 whitespace-nowrap">Utilization</th>
                <th scope="col" className="text-right font-medium px-4 py-2.5 whitespace-nowrap">IOPS / Lat</th>
                <th scope="col" className="text-right font-medium px-5 py-2.5 whitespace-nowrap">Actions</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-slate-200 dark:divide-slate-800/80">
              {data.storages.length === 0 ? (
                <tr>
                  <td colSpan={6} className="px-6 py-12 text-center">
                    <HardDrive className="w-8 h-8 mx-auto text-slate-400 dark:text-slate-600 mb-2" aria-hidden="true" />
                    <div className="text-sm font-medium text-slate-700 dark:text-slate-300">No storage pools configured</div>
                    <p className="text-xs text-slate-500 dark:text-slate-400 mt-1">
                      Register a Ceph-RBD, ZFS, NFS, iSCSI, or local pool to provision VM disks and backups.
                    </p>
                    {canManage && (
                      <button
                        type="button"
                        onClick={openCreate}
                        className="mt-3 inline-flex items-center gap-1.5 px-3 py-1.5 text-xs font-medium rounded-md border border-slate-300 dark:border-slate-700 text-slate-700 dark:text-slate-200 hover:bg-slate-50 dark:hover:bg-slate-800 cursor-pointer"
                      >
                        <Plus className="w-3.5 h-3.5" aria-hidden="true" />
                        Add Pool
                      </button>
                    )}
                  </td>
                </tr>
              ) : data.storages.map((pool) => {
                const pct = formatPercent(pool.usedGb, pool.totalGb);
                return (
                  <tr key={pool.id} className="hover:bg-slate-50 dark:hover:bg-slate-800/35">
                    <td className="px-5 py-3">
                      <div className="font-medium text-slate-900 dark:text-slate-100">{pool.name}</div>
                      <div className="text-xs text-slate-500 dark:text-slate-400">{pool.content}</div>
                    </td>
                    <td className="px-4 py-3 text-xs">
                      <div className="font-mono text-slate-800 dark:text-slate-200">{pool.type} · {pool.path}</div>
                      {pool.secretRef && (
                        <div className="font-mono text-[11px] text-slate-500 dark:text-slate-400 mt-0.5">
                          Key ref: {pool.secretRef}
                        </div>
                      )}
                    </td>
                    <td className="px-4 py-3 text-xs text-slate-700 dark:text-slate-300 whitespace-nowrap">
                      {pool.shared ? 'Shared cluster' : 'Node-local'}
                    </td>
                    <td className="px-4 py-3">
                      <div className="flex justify-between text-xs font-mono tabular-nums text-slate-700 dark:text-slate-300 mb-1">
                        <span>{(pool.usedGb / 1024).toFixed(1)} / {(pool.totalGb / 1024).toFixed(1)} TB</span>
                        <span>{pct}%</span>
                      </div>
                      <div className="h-1.5 w-full rounded bg-slate-200 dark:bg-slate-800 overflow-hidden">
                        <div className={`h-full ${pct > 80 ? 'bg-amber-500' : 'bg-blue-600'}`} style={{ width: `${pct}%` }} />
                      </div>
                    </td>
                    <td className="px-4 py-3 text-right font-mono tabular-nums text-xs text-slate-800 dark:text-slate-200 whitespace-nowrap">
                      {pool.iops !== null && pool.latencyMs !== null
                        ? `${pool.iops.toLocaleString()} · ${pool.latencyMs.toFixed(2)}ms`
                        : 'Unprobed'}
                    </td>
                    <td className="px-5 py-3 text-right whitespace-nowrap">
                      <div className="inline-flex items-center gap-1">
                        {pool.type === 'Ceph-RBD' && (
                          <button
                            type="button"
                            onClick={() => openRbd(pool)}
                            aria-label={`Browse RBD volumes on ${pool.name}`}
                            title="Browse RBD Volumes"
                            className="inline-flex items-center gap-1 px-2 py-1 text-xs font-medium rounded border border-slate-300 dark:border-slate-700 hover:bg-slate-100 dark:hover:bg-slate-800"
                          >
                            <Database className="w-3 h-3" aria-hidden="true" />
                            RBD
                          </button>
                        )}
                        <button
                          type="button"
                          disabled={!canManage}
                          onClick={() => openEdit(pool)}
                          aria-label={`Edit ${pool.name}`}
                          title="Edit Pool"
                          className="p-1.5 rounded hover:bg-slate-200 dark:hover:bg-slate-700 text-slate-600 dark:text-slate-300 disabled:opacity-35"
                        >
                          <Edit3 className="w-3.5 h-3.5" />
                        </button>
                        <ConfirmButton
                          disabled={!canManage}
                          onConfirm={() => void onDeleteStorage(pool.id)}
                          ariaLabel={`Delete ${pool.name}`}
                          title="Delete Pool"
                        />
                      </div>
                    </td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        </div>
      </section>
      </div>
      )}

      {activeTab === 'content' && (
        <section
          role="tabpanel"
          id="storage-panel-content"
          aria-labelledby="storage-tab-content"
          className="bg-white dark:bg-[#121922] border border-slate-200 dark:border-slate-800 rounded-xl overflow-hidden"
        >
          <div className="px-5 py-3.5 border-b border-slate-200 dark:border-slate-800 flex flex-wrap items-center justify-between gap-2">
            <div>
              <h2 className="text-sm font-semibold text-slate-900 dark:text-slate-100">Pool Content Inventory</h2>
              <p className="text-xs text-slate-500 dark:text-slate-400">
                Registered ISOs, base cloud images, and Cloud-Init templates mapped across storage pools.
              </p>
            </div>
            <span className="text-[11px] font-mono text-slate-500 dark:text-slate-400">
              {data.images.length} images · {data.cloudInitTemplates.length} templates
            </span>
          </div>
          <div className="overflow-x-auto">
            <table className="w-full min-w-[620px] text-xs">
              <thead>
                <tr className="border-b border-slate-200 dark:border-slate-800 text-slate-500 dark:text-slate-400 bg-slate-50/70 dark:bg-[#0E141C]">
                  <th scope="col" className="text-left font-medium px-5 py-2.5">Asset</th>
                  <th scope="col" className="text-left font-medium px-4 py-2.5">Pool</th>
                  <th scope="col" className="text-left font-medium px-4 py-2.5">Kind / Format</th>
                  <th scope="col" className="text-right font-medium px-5 py-2.5">Size</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-slate-200 dark:divide-slate-800/80">
                {data.images.length === 0 ? (
                  <tr>
                    <td colSpan={4} className="px-5 py-7 text-center text-slate-500 dark:text-slate-400">
                      No OS images or ISOs registered yet. Use the Images &amp; Cloud-Init section to upload or register artifacts.
                    </td>
                  </tr>
                ) : (
                  data.images.map((img) => (
                    <tr key={img.id} className="hover:bg-slate-50 dark:hover:bg-slate-800/35">
                      <td className="px-5 py-2.5">
                        <div className="font-medium text-slate-900 dark:text-slate-100">{img.name}</div>
                        <div className="font-mono text-slate-500 dark:text-slate-400">{img.filename}</div>
                      </td>
                      <td className="px-4 py-2.5 font-mono text-slate-700 dark:text-slate-300">{img.storagePool}</td>
                      <td className="px-4 py-2.5 font-mono text-slate-600 dark:text-slate-400">{img.kind} · {img.format.toUpperCase()}</td>
                      <td className="px-5 py-2.5 text-right font-mono tabular-nums text-slate-700 dark:text-slate-300">{img.sizeGb.toFixed(2)} GB</td>
                    </tr>
                  ))
                )}
              </tbody>
            </table>
          </div>
        </section>
      )}

      {activeTab === 'health' && (
      <div role="tabpanel" id="storage-panel-health" aria-labelledby="storage-tab-health" className="space-y-5">
      {!apiFetch && (
        <section className="rounded-xl border border-dashed border-slate-300 dark:border-slate-700 bg-white dark:bg-[#121922] px-5 py-7 text-center text-xs text-slate-500 dark:text-slate-400">
          Host SMART health and live storage discovery probes require an active API session.
        </section>
      )}
      {apiFetch && (
        <section className="rounded-xl border border-slate-200 dark:border-slate-800 bg-white dark:bg-[#121922] p-5 space-y-3">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <div>
              <h2 className="text-sm font-semibold text-slate-900 dark:text-slate-100">Host Disk SMART Health</h2>
              <p className="text-xs text-slate-500 dark:text-slate-400">Live smartctl --json telemetry across physical block devices (zero simulated readings).</p>
            </div>
            <button
              type="button"
              onClick={() => void loadSmartHealth()}
              disabled={smartLoading}
              className="px-3 py-1.5 text-xs font-medium rounded-md border border-slate-300 dark:border-slate-700 hover:bg-slate-50 dark:hover:bg-slate-800 disabled:opacity-45 cursor-pointer"
            >
              {smartLoading ? 'Probing…' : 'Probe SMART'}
            </button>
          </div>
          {smartMessage && (
            <p className="text-xs text-amber-700 dark:text-amber-300">{smartMessage}</p>
          )}
          {smartDisks.length > 0 && (
            <div className="overflow-x-auto border border-slate-200 dark:border-slate-800 rounded-md">
              <table className="w-full min-w-[540px] text-xs">
                <thead className="bg-slate-50 dark:bg-[#0E141C] text-slate-500">
                  <tr className="border-b border-slate-200 dark:border-slate-800">
                    <th scope="col" className="text-left font-medium px-4 py-2">Device</th>
                    <th scope="col" className="text-left font-medium px-3 py-2">Model</th>
                    <th scope="col" className="text-left font-medium px-3 py-2">Health</th>
                    <th scope="col" className="text-right font-medium px-3 py-2">Temp</th>
                    <th scope="col" className="text-right font-medium px-4 py-2">Hours / Wear</th>
                  </tr>
                </thead>
                <tbody className="divide-y divide-slate-200 dark:divide-slate-800">
                  {smartDisks.map((d) => (
                    <tr key={d.device}>
                      <td className="px-4 py-2 font-mono">{d.device}</td>
                      <td className="px-3 py-2">{d.model || 'Unknown'}</td>
                      <td className="px-3 py-2 font-mono">{d.healthy ? 'PASSED' : 'FAIL'}</td>
                      <td className="px-3 py-2 text-right font-mono">{d.temperatureC != null ? `${d.temperatureC}°C` : '—'}</td>
                      <td className="px-4 py-2 text-right font-mono">
                        {d.powerOnHours != null ? `${d.powerOnHours}h` : '—'}
                        {d.percentageUsed != null ? ` · ${d.percentageUsed}%` : ''}
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </section>
      )}

      {apiFetch && (
        <section className="rounded-xl border border-slate-200 dark:border-slate-800 bg-white dark:bg-[#121922] p-5 space-y-3">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <div>
                <h2 className="text-sm font-semibold text-slate-900 dark:text-slate-100 flex items-center gap-2">
                  <HardDrive className="w-4 h-4 text-blue-600 dark:text-blue-400" aria-hidden="true" />
                  Live Storage Discovery
                </h2>
                <p className="text-xs text-slate-600 dark:text-slate-400">Read-only host probe for LVM-thin, NFS/CephFS mounts, multipath, and iSCSI tools.</p>
              </div>
              <button
                type="button"
                onClick={() => void loadStorageDiscovery()}
                disabled={discoveryLoading}
                className="px-3 py-1.5 text-xs font-medium rounded-md border border-slate-300 dark:border-slate-700 hover:bg-slate-50 dark:hover:bg-slate-800 disabled:opacity-45 cursor-pointer"
              >
                {discoveryLoading ? 'Probing…' : 'Probe Host Storage'}
              </button>
            </div>
            {discoveryError && (
              <p role="alert" className="text-xs text-rose-700 dark:text-rose-300 bg-rose-50 dark:bg-rose-950/30 border border-rose-200 dark:border-rose-800 rounded px-3 py-2">
                {discoveryError}
              </p>
            )}
            {discovery && (
              <div className="space-y-2.5 text-xs font-mono">
                <div className="grid grid-cols-1 sm:grid-cols-3 gap-2">
                  <div className="rounded border border-slate-200 dark:border-slate-800 px-2.5 py-2">
                    LVM: <strong className={discovery.lvmAvailable ? 'text-emerald-700 dark:text-emerald-400' : 'text-amber-700 dark:text-amber-400'}>{discovery.lvmAvailable ? 'OK' : 'MISS'}</strong>
                  </div>
                  <div className="rounded border border-slate-200 dark:border-slate-800 px-2.5 py-2">
                    Multipath: <strong className={discovery.multipathAvailable ? 'text-emerald-700 dark:text-emerald-400' : 'text-amber-700 dark:text-amber-400'}>{discovery.multipathAvailable ? 'OK' : 'MISS'}</strong>
                  </div>
                  <div className="rounded border border-slate-200 dark:border-slate-800 px-2.5 py-2">
                    iSCSI: <strong className={discovery.iscsiAvailable ? 'text-emerald-700 dark:text-emerald-400' : 'text-amber-700 dark:text-amber-400'}>{discovery.iscsiAvailable ? 'OK' : 'MISS'}</strong>
                  </div>
                </div>
                {discovery.lvmSummary && (
                  <pre className="p-2.5 rounded bg-slate-950 text-slate-100 overflow-x-auto max-h-28">{discovery.lvmSummary}</pre>
                )}
                {discovery.mountsOutput && (
                  <pre className="p-2.5 rounded bg-slate-950 text-slate-100 overflow-x-auto max-h-28">{discovery.mountsOutput}</pre>
                )}
                {discovery.multipathOutput && (
                  <pre className="p-2.5 rounded bg-slate-950 text-slate-100 overflow-x-auto max-h-28">{discovery.multipathOutput}</pre>
                )}
                {!discovery.lvmSummary && !discovery.mountsOutput && !discovery.multipathOutput && (
                  <p className="text-xs font-sans text-slate-600 dark:text-slate-400">No LVM volumes, shared NFS/CephFS mounts, or multipath maps reported on this host.</p>
                )}
              </div>
            )}
          </section>
      )}
      </div>
      )}

      {activeTab === 'passthrough' && (
      <div role="tabpanel" id="storage-panel-passthrough" aria-labelledby="storage-tab-passthrough">
      {!apiFetch ? (
        <section className="rounded-xl border border-dashed border-slate-300 dark:border-slate-700 bg-white dark:bg-[#121922] px-5 py-7 text-center text-xs text-slate-500 dark:text-slate-400">
          VFIO PCI passthrough XML generation requires an active API session.
        </section>
      ) : (
          <section className="rounded-xl border border-slate-200 dark:border-slate-800 bg-white dark:bg-[#121922] p-5 space-y-3">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <div>
                <h2 className="text-sm font-semibold text-slate-900 dark:text-slate-100 flex items-center gap-2">
                  <Cpu className="w-4 h-4 text-violet-600 dark:text-violet-400" aria-hidden="true" />
                  VFIO PCI Passthrough XML Preview
                </h2>
                <p className="text-xs text-slate-600 dark:text-slate-400">Generates a validated libvirt <span className="font-mono">&lt;hostdev&gt;</span> snippet without modifying host PCI bindings.</p>
              </div>
              {vfioResult && (
                <button
                  type="button"
                  onClick={() => void handleCopyVfio()}
                  className="inline-flex items-center gap-1 px-2.5 py-1 text-xs rounded border border-slate-300 dark:border-slate-700 hover:bg-slate-50 dark:hover:bg-slate-800 cursor-pointer"
                >
                  {vfioCopied ? <Check className="w-3.5 h-3.5 text-emerald-600 dark:text-emerald-400" aria-hidden="true" /> : <Copy className="w-3.5 h-3.5" aria-hidden="true" />}
                  {vfioCopied ? 'Copied' : 'Copy XML'}
                </button>
              )}
            </div>
            <form onSubmit={handleBuildVfioXml} className="flex flex-wrap items-end gap-2">
              <div className="flex-1 min-w-[160px]">
                <label htmlFor="vfio-bdf" className="block text-[11px] font-semibold uppercase text-slate-600 dark:text-slate-400 mb-1">PCI Address (BDF)</label>
                <input
                  id="vfio-bdf"
                  required
                  value={vfioBdf}
                  onChange={(e) => setVfioBdf(e.target.value)}
                  placeholder="0000:01:00.0"
                  className="w-full px-3 py-1.5 text-xs font-mono rounded-md border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016] text-slate-900 dark:text-slate-100"
                />
              </div>
              <label className="flex items-center gap-1.5 text-xs text-slate-700 dark:text-slate-300 pb-1.5">
                <input type="checkbox" checked={vfioHideRom} onChange={(e) => setVfioHideRom(e.target.checked)} />
                Hide ROM bar
              </label>
              <button
                type="submit"
                disabled={vfioLoading}
                className="px-3 py-1.5 text-xs font-semibold rounded-md bg-blue-600 hover:bg-blue-700 text-white disabled:opacity-45 cursor-pointer"
              >
                {vfioLoading ? 'Rendering…' : 'Preview XML'}
              </button>
            </form>
            {vfioError && (
              <p role="alert" className="text-xs text-rose-700 dark:text-rose-300 bg-rose-50 dark:bg-rose-950/30 border border-rose-200 dark:border-rose-800 rounded px-3 py-2">
                {vfioError}
              </p>
            )}
            {vfioResult && (
              <div className="space-y-1">
                <div className="text-[11px] font-mono text-slate-600 dark:text-slate-400">
                  appliedToHost: {String(vfioResult.appliedToHost)} · BDF {vfioResult.bdf}
                </div>
                <pre className="p-3 rounded-md bg-slate-950 text-slate-100 font-mono text-xs overflow-x-auto max-h-48">
                  {vfioResult.xml}
                </pre>
              </div>
            )}
          </section>
      )}
      </div>
      )}

      {rbdPool && (
        <div
          className="fixed inset-0 z-50 flex items-center justify-center bg-slate-950/65 p-4"
          role="dialog"
          aria-modal="true"
          aria-labelledby="rbd-browser-title"
          onClick={() => setRbdPool(null)}
        >
          <div
            className="w-full max-w-2xl max-h-[90dvh] overflow-y-auto rounded-lg bg-white dark:bg-[#121922] border border-slate-200 dark:border-slate-800 shadow-xl"
            onClick={(e) => e.stopPropagation()}
          >
            <div className="px-6 py-4 flex items-center justify-between border-b border-slate-200 dark:border-slate-800">
              <div>
                <h2 id="rbd-browser-title" className="text-base font-semibold text-slate-900 dark:text-slate-100">
                  Ceph-RBD Volumes — {rbdPool.name}
                </h2>
                <p className="text-xs font-mono text-slate-500 dark:text-slate-400">{rbdPool.path}</p>
              </div>
              <button type="button" onClick={() => setRbdPool(null)} aria-label="Close RBD browser" className="p-1 text-slate-500"><X className="w-4 h-4" /></button>
            </div>
            <div className="p-6 space-y-4">
              {rbdErr && <p className="text-xs text-rose-600 dark:text-rose-400">{rbdErr}</p>}
              {canManage && (
                <form
                  onSubmit={async (e) => {
                    e.preventDefault();
                    setRbdErr('');
                    setRbdCreating(true);
                    try {
                      await onCreateRbd(rbdPool.id, newRbdName.trim(), Number(newRbdSizeGb));
                      setNewRbdName('');
                      const list = await onListRbd(rbdPool.id);
                      setRbdImages(list);
                    } catch (err) {
                      setRbdErr(err instanceof Error ? err.message : 'Failed to create RBD volume.');
                    } finally {
                      setRbdCreating(false);
                    }
                  }}
                  className="flex flex-wrap sm:flex-nowrap items-end gap-2 pb-3 border-b border-slate-200 dark:border-slate-800"
                >
                  <div className="flex-1 min-w-[160px]">
                    <label htmlFor="new-rbd-name" className="block text-[11px] font-medium text-slate-600 dark:text-slate-400 mb-1">New Volume Name</label>
                    <input
                      id="new-rbd-name"
                      required
                      value={newRbdName}
                      onChange={(e) => setNewRbdName(e.target.value)}
                      placeholder="vm-100-disk-0"
                      className="w-full px-2.5 py-1.5 text-xs font-mono rounded-md border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016]"
                    />
                  </div>
                  <div className="w-28">
                    <label htmlFor="new-rbd-size" className="block text-[11px] font-medium text-slate-600 dark:text-slate-400 mb-1">Size (GiB)</label>
                    <input
                      id="new-rbd-size"
                      type="number"
                      min={1}
                      max={65536}
                      required
                      value={newRbdSizeGb}
                      onChange={(e) => setNewRbdSizeGb(Number(e.target.value))}
                      className="w-full px-2.5 py-1.5 text-xs font-mono rounded-md border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016]"
                    />
                  </div>
                  <button
                    type="submit"
                    disabled={rbdCreating}
                    className="inline-flex items-center gap-1 px-3 py-1.5 text-xs font-medium rounded-md bg-blue-600 hover:bg-blue-700 text-white disabled:opacity-45 whitespace-nowrap cursor-pointer"
                  >
                    <Plus className="w-3.5 h-3.5" aria-hidden="true" />
                    {rbdCreating ? 'Creating…' : 'Create Volume'}
                  </button>
                </form>
              )}
              {rbdImages.length === 0 ? (
                <p className="text-xs text-slate-500 dark:text-slate-400 text-center py-6">No RBD volumes found in this pool.</p>
              ) : (
                <div className="overflow-x-auto border border-slate-200 dark:border-slate-800 rounded-md">
                  <table className="w-full min-w-[540px] text-xs">
                    <thead className="bg-slate-50 dark:bg-[#0E141C] text-slate-500">
                      <tr className="border-b border-slate-200 dark:border-slate-800">
                        <th scope="col" className="text-left font-medium px-4 py-2">Volume</th>
                        <th scope="col" className="text-left font-medium px-3 py-2">Status</th>
                        <th scope="col" className="text-right font-medium px-3 py-2">Size</th>
                        <th scope="col" className="text-right font-medium px-4 py-2">Action</th>
                      </tr>
                    </thead>
                    <tbody className="divide-y divide-slate-200 dark:divide-slate-800">
                      {rbdImages.map((img) => {
                        const displaySizeGb = typeof img.sizeGb === 'number'
                          ? img.sizeGb
                          : typeof img.sizeBytes === 'number'
                            ? img.sizeBytes / (1024 ** 3)
                            : 0;
                        const locked = img.protected || Boolean(img.attachedVm) || Boolean(img.inUse);
                        const statusText = img.attachedVm
                          ? `attached: ${img.attachedVm}`
                          : img.inUse
                            ? 'in use (locked)'
                            : img.protected
                              ? 'protected'
                              : `v${img.format} · unattached`;
                        return (
                          <tr key={img.name}>
                            <td className="px-4 py-2.5 font-mono text-slate-900 dark:text-slate-100">{img.name}</td>
                            <td className="px-3 py-2.5 font-mono text-slate-600 dark:text-slate-400">{statusText}</td>
                            <td className="px-3 py-2.5 text-right font-mono tabular-nums">
                              {typeof img.usedGb === 'number'
                                ? `${img.usedGb.toFixed(1)} / ${displaySizeGb.toFixed(1)} GiB`
                                : `${displaySizeGb.toFixed(2)} GiB`}
                            </td>
                            <td className="px-4 py-2.5 text-right">
                              {locked ? (
                                <span className="text-slate-400 dark:text-slate-500">Protected</span>
                              ) : (
                                <ConfirmButton
                                  disabled={!canManage}
                                  ariaLabel={`Delete RBD volume ${img.name}`}
                                  title="Delete RBD volume"
                                  onConfirm={() => {
                                    void (async () => {
                                      try {
                                        await onDeleteRbd(rbdPool.id, img.name);
                                        setRbdImages((prev) => prev.filter((item) => item.name !== img.name));
                                      } catch (err) {
                                        setRbdErr(err instanceof Error ? err.message : 'Failed to delete RBD image.');
                                      }
                                    })();
                                  }}
                                />
                              )}
                            </td>
                          </tr>
                        );
                      })}
                    </tbody>
                  </table>
                </div>
              )}
            </div>
          </div>
        </div>
      )}

      {modalOpen && (
        <div
          className="fixed inset-0 z-50 flex items-center justify-center bg-slate-950/65 p-4"
          role="dialog"
          aria-modal="true"
          aria-labelledby="add-pool-title"
          onClick={() => setModalOpen(false)}
        >
          <div
            className="w-full max-w-lg max-h-[90dvh] overflow-y-auto rounded-lg bg-white dark:bg-[#121922] border border-slate-200 dark:border-slate-800 shadow-xl"
            onClick={(e) => e.stopPropagation()}
          >
            <div className="px-6 py-4 flex items-center justify-between border-b border-slate-200 dark:border-slate-800">
              <h2 id="add-pool-title" className="text-base font-semibold text-slate-900 dark:text-slate-100">
                {editingPool ? `Edit Pool — ${editingPool.name}` : 'Add Storage Pool'}
              </h2>
              <button type="button" onClick={() => setModalOpen(false)} aria-label="Close modal" className="p-1 text-slate-500"><X className="w-4 h-4" /></button>
            </div>
            <form onSubmit={handleSubmit} className="p-6 space-y-4">
              {formError && <p className="text-xs text-rose-600 dark:text-rose-400">{formError}</p>}
              <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
                <div>
                  <label htmlFor="pool-name" className="block text-xs font-medium text-slate-700 dark:text-slate-300 mb-1">Pool Name</label>
                  <input id="pool-name" type="text" disabled={Boolean(editingPool)} value={name} onChange={(e) => setName(e.target.value)} placeholder="NFS-Vault" className="w-full px-3 py-2 text-sm rounded-md border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016] disabled:opacity-50" />
                </div>
                <div>
                  <label htmlFor="pool-type" className="block text-xs font-medium text-slate-700 dark:text-slate-300 mb-1">Type</label>
                  <select id="pool-type" disabled={Boolean(editingPool)} value={type} onChange={(e) => setType(e.target.value as StorageType)} className="w-full px-3 py-2 text-sm rounded-md border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016] disabled:opacity-50">
                    <option value="NFS">NFS</option>
                    <option value="Ceph-RBD">Ceph-RBD</option>
                    <option value="ZFS">ZFS</option>
                    <option value="Local">Local</option>
                    <option value="iSCSI">iSCSI</option>
                  </select>
                </div>
              </div>
              <div>
                <label htmlFor="pool-path" className="block text-xs font-medium text-slate-700 dark:text-slate-300 mb-1">Path / Export Target</label>
                <input id="pool-path" type="text" value={path} onChange={(e) => setPath(e.target.value)} placeholder="10.20.40.8:/export/vms" className="w-full px-3 py-2 text-sm font-mono rounded-md border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016]" />
              </div>
              <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
                <div>
                  <label htmlFor="pool-content" className="block text-xs font-medium text-slate-700 dark:text-slate-300 mb-1">Content Types</label>
                  <input id="pool-content" type="text" value={content} onChange={(e) => setContent(e.target.value)} className="w-full px-3 py-2 text-sm rounded-md border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016]" />
                </div>
                <div>
                  <label htmlFor="pool-size" className="block text-xs font-medium text-slate-700 dark:text-slate-300 mb-1">Capacity (GB)</label>
                  <input id="pool-size" type="number" min={64} value={totalGb} onChange={(e) => setTotalGb(Number(e.target.value))} className="w-full px-3 py-2 text-sm font-mono rounded-md border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016]" />
                </div>
              </div>
              <div>
                <label htmlFor="pool-secret" className="block text-xs font-medium text-slate-700 dark:text-slate-300 mb-1">Credential Reference (optional)</label>
                <input id="pool-secret" type="text" value={secretRef} onChange={(e) => setSecretRef(e.target.value)} placeholder="env:CEPH_RBD_KEYRING_DR" className="w-full px-3 py-2 text-sm font-mono rounded-md border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016]" />
              </div>
              <label className="flex items-center gap-2 text-xs text-slate-700 dark:text-slate-300">
                <input type="checkbox" checked={shared} onChange={(e) => setShared(e.target.checked)} />
                Shared across all cluster nodes
              </label>
              <div className="pt-3 border-t border-slate-200 dark:border-slate-800 flex justify-end gap-2">
                <button type="button" onClick={() => setModalOpen(false)} className="px-3.5 py-2 text-xs font-medium rounded-md border border-slate-300 dark:border-slate-700">Cancel</button>
                <button type="submit" className="px-3.5 py-2 text-xs font-medium rounded-md bg-blue-600 text-white hover:bg-blue-700">Save Pool</button>
              </div>
            </form>
          </div>
        </div>
      )}
    </div>
  );
}

interface ImagesCloudInitViewProps {
  data: ClusterOverview;
  role: Role;
  apiFetch?: <T,>(url: string, options?: RequestInit) => Promise<T>;
  onAddImage: (payload: {
    name: string;
    filename: string;
    kind: 'iso' | 'base-image';
    osFamily: string;
    version: string;
    sizeGb: number;
    format: 'iso' | 'qcow2' | 'raw';
    storagePool: string;
  }) => Promise<void>;
  onUploadImage: (formData: FormData) => Promise<string>;
  onDeleteImage: (id: string) => Promise<void>;
  onSaveTemplate: (
    id: string | null,
    payload: {
      name: string;
      osFamily: string;
      defaultUser: string;
      packages: string[];
      sshKeyConfigured: boolean;
      userDataSnippet: string;
    },
  ) => Promise<void>;
  onDeleteTemplate: (id: string) => Promise<void>;
  onDeployFromTemplate: (payload: {
    templateId: string;
    name: string;
    nodeId: string;
    storagePool: string;
    networkBridge: string;
    vlan: number;
    vcpus: number;
    memoryGb: number;
    diskGb: number;
    haEnabled: boolean;
    ipPoolId?: string;
  }) => Promise<void>;
}

interface VMDKInspectResponse {
  filename: string;
  info: {
    format: string;
    createType: string;
    version?: number;
    capacitySectors?: number;
    extents?: string[];
  };
  inspectCommand: string[];
  convertCommand?: string[];
}

interface OVAInspectResponse {
  filename: string;
  info: {
    vmName: string;
    guestOs: string;
    vcpus: number;
    memoryMb: number;
    ovfFile: string;
    disks?: string[];
    archiveDisks?: string[];
    totalFiles: number;
  };
}

interface CTInspectResponse {
  filename: string;
  compression: string;
  tarInspected: boolean;
  archiveInfo?: {
    hasPctConf: boolean;
    hasOsRelease: boolean;
    hasRootfs: boolean;
    entries: number;
    truncated: boolean;
    markers?: string[];
  } | null;
  extractCommand: string[];
}

export function ImagesCloudInitView({
  data,
  role,
  apiFetch,
  onAddImage,
  onUploadImage,
  onDeleteImage,
  onSaveTemplate,
  onDeleteTemplate,
  onDeployFromTemplate,
}: ImagesCloudInitViewProps) {
  const canManage = hasPermission(role, 'storage:manage');
  const canCreateVm = hasPermission(role, 'vm:create');
  const [activeTab, setActiveTab] = useState<ImageTab>('content');
  const [selectedTemplateId, setSelectedTemplateId] = useState(data.cloudInitTemplates[0]?.id ?? '');
  const selected = data.cloudInitTemplates.find((t) => t.id === selectedTemplateId) ?? data.cloudInitTemplates[0];

  const [imgModal, setImgModal] = useState(false);
  const [imgName, setImgName] = useState('');
  const [imgFile, setImgFile] = useState('');
  const [imgKind, setImgKind] = useState<'iso' | 'base-image'>('iso');
  const [imgOs, setImgOs] = useState('Debian');
  const [imgVer, setImgVer] = useState('13.8');
  const [imgSize, setImgSize] = useState(0.75);
  const [imgPool, setImgPool] = useState(data.storages[0]?.name ?? '');
  const [imgErr, setImgErr] = useState('');
  const [uploadModal, setUploadModal] = useState(false);
  const [uploadFile, setUploadFile] = useState<File | null>(null);
  const [uploadOs, setUploadOs] = useState('Debian');
  const [uploadVer, setUploadVer] = useState('13.8');
  const [uploadErr, setUploadErr] = useState('');
  const [uploading, setUploading] = useState(false);

  const [tplModal, setTplModal] = useState(false);
  const [editingTpl, setEditingTpl] = useState<CloudInitTemplate | null>(null);
  const [tplName, setTplName] = useState('');
  const [tplOs, setTplOs] = useState('Debian 13');
  const [tplUser, setTplUser] = useState('opsadmin');
  const [tplPkgs, setTplPkgs] = useState('qemu-guest-agent, chrony');
  const [tplYaml, setTplYaml] = useState('#cloud-config\npackage_update: true\nssh_pwauth: false\n');
  const [tplErr, setTplErr] = useState('');

  const [deployTpl, setDeployTpl] = useState<CloudInitTemplate | null>(null);
  const [depName, setDepName] = useState('');
  const [depNode, setDepNode] = useState(data.nodes[0]?.id ?? 'local');
  const [depPool, setDepPool] = useState(data.storages[0]?.name ?? '');
  const [depBridge, setDepBridge] = useState(data.networks[0]?.name ?? '');
  const [depIpPool, setDepIpPool] = useState('');
  const [depErr, setDepErr] = useState('');

  // Archive & Disk Inspector (VMDK / OVA / CT)
  const [inspectMode, setInspectMode] = useState<'vmdk' | 'ova' | 'ct'>('vmdk');
  const [inspectFilename, setInspectFilename] = useState('');
  const [inspectExtra, setInspectExtra] = useState('');
  const [inspectLoading, setInspectLoading] = useState(false);
  const [inspectErr, setInspectErr] = useState('');
  const [vmdkRes, setVmdkRes] = useState<VMDKInspectResponse | null>(null);
  const [ovaRes, setOvaRes] = useState<OVAInspectResponse | null>(null);
  const [ctRes, setCtRes] = useState<CTInspectResponse | null>(null);
  const [copiedCmd, setCopiedCmd] = useState(false);

  const handleRunInspect = async (e: FormEvent) => {
    e.preventDefault();
    if (!apiFetch) return;
    const filename = inspectFilename.trim();
    if (!filename) {
      setInspectErr('Enter a plain archive/image filename inside the managed ISO/image directory.');
      return;
    }
    setInspectErr('');
    setCopiedCmd(false);
    setVmdkRes(null);
    setOvaRes(null);
    setCtRes(null);
    setInspectLoading(true);
    try {
      if (inspectMode === 'vmdk') {
        const payload = inspectExtra.trim()
          ? { filename, convertDst: inspectExtra.trim() }
          : { filename };
        const res = await apiFetch<VMDKInspectResponse>('/api/images/inspect-vmdk', {
          method: 'POST',
          body: JSON.stringify(payload),
        });
        setVmdkRes(res);
      } else if (inspectMode === 'ova') {
        const res = await apiFetch<OVAInspectResponse>('/api/images/inspect-ova', {
          method: 'POST',
          body: JSON.stringify({ filename }),
        });
        setOvaRes(res);
      } else {
        const payload = inspectExtra.trim()
          ? { filename, destDir: inspectExtra.trim() }
          : { filename };
        const res = await apiFetch<CTInspectResponse>('/api/images/inspect-ct', {
          method: 'POST',
          body: JSON.stringify(payload),
        });
        setCtRes(res);
      }
    } catch (err) {
      setInspectErr(err instanceof Error ? err.message : 'Archive inspection failed.');
    } finally {
      setInspectLoading(false);
    }
  };

  const handleCopyCommand = async (argv: string[]) => {
    try {
      await navigator.clipboard.writeText(argv.join(' '));
      setCopiedCmd(true);
      window.setTimeout(() => setCopiedCmd(false), 1800);
    } catch {
      setInspectErr('Clipboard access denied. Copy the command preview manually.');
    }
  };

  useEffect(() => {
    if (!imgModal && !uploadModal && !tplModal && !deployTpl) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        setImgModal(false);
        setUploadModal(false);
        setTplModal(false);
        setDeployTpl(null);
      }
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [imgModal, uploadModal, tplModal, deployTpl]);

  const openNewTpl = () => {
    setEditingTpl(null);
    setTplName('');
    setTplOs('Debian 13');
    setTplUser('opsadmin');
    setTplPkgs('qemu-guest-agent, chrony, htop');
    setTplYaml('#cloud-config\npackage_update: true\nssh_pwauth: false\nruncmd:\n  - systemctl enable --now qemu-guest-agent');
    setTplErr('');
    setTplModal(true);
  };

  const openEditTpl = (tpl: CloudInitTemplate) => {
    setEditingTpl(tpl);
    setTplName(tpl.name);
    setTplOs(tpl.osFamily);
    setTplUser(tpl.defaultUser);
    setTplPkgs(tpl.packages.join(', '));
    setTplYaml(tpl.userDataSnippet);
    setTplErr('');
    setTplModal(true);
  };

  const imageTabs: ReadonlyArray<{ id: ImageTab; label: string; count?: number; icon: typeof Layers }> = [
    { id: 'pool', label: 'Pool', count: data.storages.length + (data.hostPools?.length ?? 0), icon: HardDrive },
    { id: 'content', label: 'Content', count: data.images.length + data.cloudInitTemplates.length, icon: Layers },
    { id: 'upload', label: 'Upload', icon: Upload },
    { id: 'inspector', label: 'Inspector', icon: Search },
  ];

  return (
    <div className="space-y-5 min-w-0">
      <section className="rounded-xl border border-slate-200 dark:border-slate-800 bg-white dark:bg-[#121922] p-4 sm:p-5 min-w-0">
        <SectionHeader
          as="h1"
          title="Images & Cloud-Init Templates"
          subtitle="Debian 13/14 base cloud images, VirtIO ISOs, archive inspection, and full Cloud-Init profile lifecycle"
          badge={`${data.images.length} Images`}
          tone="info"
          icon={<Layers className="w-4 h-4" aria-hidden="true" />}
          actions={
            <>
              <button
                type="button"
                disabled={!canManage}
                onClick={() => { setUploadErr(''); setUploadFile(null); setUploadModal(true); }}
                className="inline-flex items-center gap-2 px-3.5 py-2 text-xs font-medium rounded-lg bg-blue-600 hover:bg-blue-700 text-white disabled:opacity-45 whitespace-nowrap cursor-pointer"
              >
                <Upload className="w-3.5 h-3.5" aria-hidden="true" />
                Upload ISO / Image
              </button>
              <button
                type="button"
                disabled={!canManage}
                onClick={() => { setImgErr(''); setImgModal(true); }}
                className="inline-flex items-center gap-2 px-3.5 py-2 text-xs font-medium rounded-lg border border-slate-300 dark:border-slate-700 text-slate-700 dark:text-slate-200 hover:bg-slate-50 dark:hover:bg-slate-800 disabled:opacity-45 whitespace-nowrap cursor-pointer"
              >
                <Plus className="w-3.5 h-3.5" aria-hidden="true" />
                Register Metadata
              </button>
            </>
          }
        />

        <div
          role="tablist"
          aria-label="Image management tabs"
          onKeyDown={(e) => handleTabListKeyDown(e, imageTabs.map((t) => t.id), activeTab, setActiveTab)}
          className="mt-4 flex flex-wrap gap-1.5 border-t border-slate-200 dark:border-slate-800 pt-3.5"
        >
          {imageTabs.map((tab) => {
            const Icon = tab.icon;
            const active = activeTab === tab.id;
            return (
              <button
                key={tab.id}
                type="button"
                role="tab"
                id={`images-tab-${tab.id}`}
                aria-selected={active}
                aria-controls={`images-panel-${tab.id}`}
                tabIndex={active ? 0 : -1}
                onClick={() => setActiveTab(tab.id)}
                className={`inline-flex items-center gap-2 px-3 py-1.5 text-xs font-semibold rounded-lg border transition-colors whitespace-nowrap cursor-pointer ${
                  active
                    ? 'bg-indigo-600 text-white border-indigo-600'
                    : 'bg-slate-50 dark:bg-[#0B1016] text-slate-700 dark:text-slate-300 border-slate-200 dark:border-slate-700 hover:bg-slate-100 dark:hover:bg-slate-800'
                }`}
              >
                <Icon className="w-3.5 h-3.5" aria-hidden="true" />
                {tab.label}
                {typeof tab.count === 'number' && (
                  <span
                    className={`rounded px-1.5 py-0.5 font-mono text-[10px] tabular-nums ${
                      active
                        ? 'bg-white/20 text-white'
                        : 'bg-slate-200/80 dark:bg-slate-800 text-slate-700 dark:text-slate-300'
                    }`}
                  >
                    {tab.count}
                  </span>
                )}
              </button>
            );
          })}
        </div>
      </section>

      {activeTab === 'pool' && (
        <section
          role="tabpanel"
          id="images-panel-pool"
          aria-labelledby="images-tab-pool"
          className="bg-white dark:bg-[#121922] border border-slate-200 dark:border-slate-800 rounded-xl overflow-hidden"
        >
          <div className="px-5 py-3.5 border-b border-slate-200 dark:border-slate-800">
            <h2 className="text-sm font-semibold text-slate-900 dark:text-slate-100">Target Storage Pools</h2>
            <p className="text-xs text-slate-500 dark:text-slate-400">
              Configured datastores and registered image footprints available for VM provisioning.
            </p>
          </div>
          <div className="overflow-x-auto">
            <table className="w-full min-w-[620px] text-xs">
              <thead>
                <tr className="border-b border-slate-200 dark:border-slate-800 text-slate-500 dark:text-slate-400 bg-slate-50/70 dark:bg-[#0E141C]">
                  <th scope="col" className="text-left font-medium px-5 py-2.5">Pool</th>
                  <th scope="col" className="text-left font-medium px-4 py-2.5">Type / Path</th>
                  <th scope="col" className="text-right font-medium px-4 py-2.5">Images</th>
                  <th scope="col" className="text-right font-medium px-4 py-2.5">Image Footprint</th>
                  <th scope="col" className="text-right font-medium px-5 py-2.5">Pool Utilization</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-slate-200 dark:divide-slate-800/80">
                {data.storages.length === 0 ? (
                  <tr>
                    <td colSpan={5} className="px-5 py-7 text-center text-slate-500 dark:text-slate-400">
                      No storage pools configured yet.
                    </td>
                  </tr>
                ) : (
                  data.storages.map((pool) => {
                    const matched = data.images.filter((img) => img.storagePool === pool.name);
                    const totalImgGb = matched.reduce((acc, img) => acc + img.sizeGb, 0);
                    return (
                      <tr key={pool.id} className="hover:bg-slate-50 dark:hover:bg-slate-800/35">
                        <td className="px-5 py-2.5 font-medium text-slate-900 dark:text-slate-100">{pool.name}</td>
                        <td className="px-4 py-2.5 font-mono text-slate-600 dark:text-slate-400">{pool.type} · {pool.path}</td>
                        <td className="px-4 py-2.5 text-right font-mono tabular-nums">{matched.length}</td>
                        <td className="px-4 py-2.5 text-right font-mono tabular-nums">{totalImgGb.toFixed(2)} GB</td>
                        <td className="px-5 py-2.5 text-right font-mono tabular-nums">{formatPercent(pool.usedGb, pool.totalGb)}%</td>
                      </tr>
                    );
                  })
                )}
              </tbody>
            </table>
          </div>
        </section>
      )}

      {activeTab === 'upload' && (
        <section
          role="tabpanel"
          id="images-panel-upload"
          aria-labelledby="images-tab-upload"
          className="bg-white dark:bg-[#121922] border border-slate-200 dark:border-slate-800 rounded-xl p-5 space-y-4"
        >
          <div className="flex flex-wrap items-center justify-between gap-2">
            <div>
              <h2 className="text-sm font-semibold text-slate-900 dark:text-slate-100">Stream ISO / Cloud Image Upload</h2>
              <p className="text-xs text-slate-500 dark:text-slate-400">
                Direct atomic upload (max 512 MiB) into <span className="font-mono">/sparkve-zfs/isos</span> (or <span className="font-mono">SPARKVE_ISO_DIR</span>) with SHA-256 verification.
              </p>
            </div>
            <button
              type="button"
              disabled={!canManage}
              onClick={() => { setImgErr(''); setImgModal(true); }}
              className="inline-flex items-center gap-1.5 px-3 py-1.5 text-xs font-medium rounded-lg border border-slate-300 dark:border-slate-700 hover:bg-slate-50 dark:hover:bg-slate-800 disabled:opacity-45 cursor-pointer"
            >
              <Plus className="w-3.5 h-3.5" aria-hidden="true" />
              Register Metadata Only
            </button>
          </div>
          <form
            onSubmit={async (e) => {
              e.preventDefault();
              if (!uploadFile) {
                setUploadErr('Select an .iso, .qcow2, .raw, or .img file first.');
                return;
              }
              if (uploadFile.size > 512 * 1024 * 1024) {
                setUploadErr('File exceeds the 512 MiB streaming upload limit.');
                return;
              }
              setUploadErr('');
              setUploading(true);
              try {
                const fd = new FormData();
                fd.append('osFamily', uploadOs.trim() || 'Linux');
                fd.append('version', uploadVer.trim() || 'uploaded');
                fd.append('file', uploadFile);
                await onUploadImage(fd);
                setUploadFile(null);
              } catch (err) {
                setUploadErr(err instanceof Error ? err.message : 'Upload failed.');
              } finally {
                setUploading(false);
              }
            }}
            className="space-y-4 max-w-2xl"
          >
            {uploadErr && <p role="alert" className="text-xs text-rose-600 dark:text-rose-400">{uploadErr}</p>}
            <div>
              <label htmlFor="upload-inline-file" className="block text-xs font-medium mb-1">Image File (.iso / .qcow2 / .raw / .img)</label>
              <input
                id="upload-inline-file"
                type="file"
                accept=".iso,.qcow2,.raw,.img"
                disabled={!canManage || uploading}
                required
                onChange={(e) => setUploadFile(e.target.files?.[0] ?? null)}
                className="w-full text-xs file:mr-3 file:px-3 file:py-1.5 file:rounded file:border-0 file:bg-blue-600 file:text-white file:cursor-pointer disabled:opacity-50"
              />
              {uploadFile && (
                <p className="text-[11px] font-mono text-slate-500 dark:text-slate-400 mt-1">
                  {uploadFile.name} · {(uploadFile.size / (1024 * 1024)).toFixed(2)} MiB
                </p>
              )}
            </div>
            <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
              <div>
                <label htmlFor="upload-inline-os" className="block text-xs font-medium mb-1">OS Family</label>
                <input id="upload-inline-os" value={uploadOs} onChange={(e) => setUploadOs(e.target.value)} className="w-full px-2.5 py-2 text-sm rounded-md border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016]" />
              </div>
              <div>
                <label htmlFor="upload-inline-ver" className="block text-xs font-medium mb-1">Version</label>
                <input id="upload-inline-ver" value={uploadVer} onChange={(e) => setUploadVer(e.target.value)} className="w-full px-2.5 py-2 text-sm font-mono rounded-md border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016]" />
              </div>
            </div>
            <button
              type="submit"
              disabled={!canManage || uploading}
              className="inline-flex items-center gap-2 px-4 py-2 text-xs font-semibold rounded-lg bg-blue-600 hover:bg-blue-700 text-white disabled:opacity-45 cursor-pointer"
            >
              <Upload className="w-3.5 h-3.5" aria-hidden="true" />
              {uploading ? 'Uploading…' : 'Upload to Managed Store'}
            </button>
          </form>
        </section>
      )}

      {activeTab === 'content' && (
      <section role="tabpanel" id="images-panel-content" aria-labelledby="images-tab-content" className="bg-white dark:bg-[#121922] border border-slate-200 dark:border-slate-800 rounded-xl overflow-hidden">
        <div className="px-5 py-3.5 border-b border-slate-200 dark:border-slate-800">
          <h2 className="text-sm font-semibold text-slate-900 dark:text-slate-100">OS Images & ISOs</h2>
        </div>
        <div className="overflow-x-auto">
          <table className="w-full min-w-[680px] text-sm">
            <thead>
              <tr className="border-b border-slate-200 dark:border-slate-800 text-xs text-slate-500 dark:text-slate-400 bg-slate-50/70 dark:bg-[#0E141C]">
                <th scope="col" className="text-left font-medium px-5 py-2.5 whitespace-nowrap">Image</th>
                <th scope="col" className="text-left font-medium px-4 py-2.5 whitespace-nowrap">Kind / Format</th>
                <th scope="col" className="text-left font-medium px-4 py-2.5 whitespace-nowrap">Pool</th>
                <th scope="col" className="text-right font-medium px-4 py-2.5 whitespace-nowrap">Size</th>
                <th scope="col" className="text-left font-medium px-4 py-2.5 whitespace-nowrap">SHA-256 Prefix</th>
                <th scope="col" className="text-right font-medium px-5 py-2.5 whitespace-nowrap">Action</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-slate-200 dark:divide-slate-800/80">
              {data.images.length === 0 ? (
                <tr>
                  <td colSpan={6} className="px-6 py-12 text-center">
                    <Layers className="w-8 h-8 mx-auto text-slate-400 dark:text-slate-600 mb-2" aria-hidden="true" />
                    <div className="text-sm font-medium text-slate-700 dark:text-slate-300">No OS images or ISOs registered</div>
                    <p className="text-xs text-slate-500 dark:text-slate-400 mt-1">
                      Upload an ISO or cloud base image, or register image metadata to deploy VMs.
                    </p>
                    {canManage && (
                      <div className="mt-3 inline-flex flex-wrap items-center justify-center gap-2">
                        <button
                          type="button"
                          onClick={() => { setUploadErr(''); setUploadFile(null); setUploadModal(true); }}
                          className="inline-flex items-center gap-1.5 px-3 py-1.5 text-xs font-medium rounded-md bg-blue-600 hover:bg-blue-700 text-white cursor-pointer"
                        >
                          <Upload className="w-3.5 h-3.5" aria-hidden="true" />
                          Upload ISO / Image
                        </button>
                        <button
                          type="button"
                          onClick={() => { setImgErr(''); setImgModal(true); }}
                          className="inline-flex items-center gap-1.5 px-3 py-1.5 text-xs font-medium rounded-md border border-slate-300 dark:border-slate-700 text-slate-700 dark:text-slate-200 hover:bg-slate-50 dark:hover:bg-slate-800 cursor-pointer"
                        >
                          <Plus className="w-3.5 h-3.5" aria-hidden="true" />
                          Register Metadata
                        </button>
                      </div>
                    )}
                  </td>
                </tr>
              ) : data.images.map((img) => (
                <tr key={img.id}>
                  <td className="px-5 py-3">
                    <div className="font-medium text-slate-900 dark:text-slate-100">{img.name}</div>
                    <div className="font-mono text-xs text-slate-500 dark:text-slate-400">{img.filename}</div>
                  </td>
                  <td className="px-4 py-3 font-mono text-xs text-slate-700 dark:text-slate-300">{img.kind} · {img.format.toUpperCase()}</td>
                  <td className="px-4 py-3 text-xs text-slate-600 dark:text-slate-300">{img.storagePool}</td>
                  <td className="px-4 py-3 text-right font-mono tabular-nums text-xs text-slate-700 dark:text-slate-300">{img.sizeGb.toFixed(2)} GB</td>
                  <td className="px-4 py-3 font-mono text-xs text-slate-500 dark:text-slate-400">
                    {img.checksumSha256 === 'unverified-pending-upload'
                      ? 'Pending upload'
                      : `${img.checksumSha256.slice(0, 16)}…`}
                  </td>
                  <td className="px-5 py-3 text-right">
                    <ConfirmButton
                      disabled={!canManage}
                      onConfirm={() => void onDeleteImage(img.id)}
                      ariaLabel={`Delete image ${img.filename}`}
                      title={`Delete image ${img.filename}`}
                    />
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      </section>
      )}

      {activeTab === 'inspector' && (
      <div role="tabpanel" id="images-panel-inspector" aria-labelledby="images-tab-inspector">
      {!apiFetch && (
        <section className="rounded-xl border border-dashed border-slate-300 dark:border-slate-700 bg-white dark:bg-[#121922] px-5 py-7 text-center text-xs text-slate-500 dark:text-slate-400">
          VMDK / OVA / LXC CT archive inspection requires an active API session.
        </section>
      )}
      {apiFetch && (
        <section className="rounded-xl border border-cyan-200/80 dark:border-cyan-500/25 bg-white dark:bg-[#121922] p-4 sm:p-5 space-y-4 min-w-0 shadow-xs">
          <div className="flex flex-wrap items-center justify-between gap-2 min-w-0">
            <div className="min-w-0">
              <h2 className="text-sm font-bold text-slate-900 dark:text-slate-100 flex items-center gap-2 break-words">
                <i className="fa-solid fa-box-archive text-cyan-500" aria-hidden="true" />
                VMDK / OVA / LXC CT Archive Inspector
              </h2>
              <p className="text-xs text-slate-600 dark:text-slate-400 break-words">
                Confined <span className="font-mono">os.OpenRoot</span> validation (anti-XXE, zip-slip guarded) with shell-free <span className="font-mono">qemu-img</span> / <span className="font-mono">tar</span> command previews.
              </p>
            </div>
            <div className="inline-flex flex-wrap rounded-lg border border-slate-200 dark:border-slate-700 overflow-hidden shrink-0" role="group" aria-label="Inspector archive format">
              {(
                [
                  { id: 'vmdk', label: 'VMDK' },
                  { id: 'ova', label: 'OVA' },
                  { id: 'ct', label: 'CT' },
                ] as const
              ).map((m) => (
                <button
                  key={m.id}
                  type="button"
                  onClick={() => {
                    setInspectMode(m.id);
                    setInspectErr('');
                    setVmdkRes(null);
                    setOvaRes(null);
                    setCtRes(null);
                    setInspectExtra('');
                  }}
                  className={`px-3 py-1.5 text-[11px] font-mono font-semibold cursor-pointer ${
                    inspectMode === m.id
                      ? 'bg-gradient-to-r from-cyan-600 to-blue-600 text-white'
                      : 'bg-white dark:bg-[#0B1016] text-slate-600 dark:text-slate-300 hover:bg-slate-50 dark:hover:bg-slate-800'
                  }`}
                >
                  {m.label}
                </button>
              ))}
            </div>
          </div>

          <form onSubmit={handleRunInspect} className="grid grid-cols-1 md:grid-cols-12 gap-3 items-end min-w-0">
            <div className={inspectMode === 'ova' ? 'md:col-span-9 min-w-0' : 'md:col-span-5 min-w-0'}>
              <label htmlFor="inspect-filename" className="block text-[11px] font-semibold uppercase text-slate-600 dark:text-slate-400 mb-1">
                {inspectMode === 'vmdk'
                  ? 'VMDK Filename (.vmdk)'
                  : inspectMode === 'ova'
                    ? 'OVA Filename (.ova)'
                    : 'CT Archive (vzdump-lxc-*.tar[.gz|.zst|.xz])'}
              </label>
              <input
                id="inspect-filename"
                type="text"
                required
                value={inspectFilename}
                onChange={(e) => setInspectFilename(e.target.value)}
                placeholder={
                  inspectMode === 'vmdk'
                    ? 'disk-flat.vmdk'
                    : inspectMode === 'ova'
                      ? 'appliance.ova'
                      : 'vzdump-lxc-100-debian13.tar.zst'
                }
                className="w-full min-w-0 px-3 py-1.5 text-xs font-mono rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016] text-slate-900 dark:text-slate-100"
              />
            </div>

            {inspectMode !== 'ova' && (
              <div className="md:col-span-4 min-w-0">
                <label htmlFor="inspect-extra" className="block text-[11px] font-semibold uppercase text-slate-600 dark:text-slate-400 mb-1">
                  {inspectMode === 'vmdk' ? 'Convert Target (.qcow2 · optional)' : 'Extract Dir (abs · optional)'}
                </label>
                <input
                  id="inspect-extra"
                  type="text"
                  value={inspectExtra}
                  onChange={(e) => setInspectExtra(e.target.value)}
                  placeholder={inspectMode === 'vmdk' ? 'converted-disk.qcow2' : '/sparkve-zfs/isos/ct-extract'}
                  className="w-full min-w-0 px-3 py-1.5 text-xs font-mono rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016] text-slate-900 dark:text-slate-100"
                />
              </div>
            )}

            <div className="md:col-span-3 min-w-0">
              <button
                type="submit"
                disabled={!canManage || inspectLoading}
                className="w-full inline-flex items-center justify-center gap-1.5 px-3 py-1.5 text-xs font-semibold rounded-lg bg-gradient-to-r from-cyan-600 to-indigo-600 hover:from-cyan-700 hover:to-indigo-700 text-white disabled:opacity-45 cursor-pointer"
              >
                <i className={`fa-solid fa-magnifying-glass text-[11px] ${inspectLoading ? 'motion-safe:animate-pulse' : ''}`} aria-hidden="true" />
                {inspectLoading ? 'Inspecting…' : `Inspect ${inspectMode.toUpperCase()}`}
              </button>
            </div>
          </form>

          {!canManage && (
            <p className="text-[11px] text-amber-700 dark:text-amber-300">
              Requires <span className="font-mono">storage:manage</span> permission to inspect archive headers.
            </p>
          )}

          {inspectErr && (
            <p role="alert" className="text-xs text-rose-700 dark:text-rose-300 bg-rose-50 dark:bg-rose-950/30 border border-rose-200 dark:border-rose-800 rounded-lg px-3 py-2 break-words">
              {inspectErr}
            </p>
          )}

          {vmdkRes && (
            <div className="rounded-lg border border-emerald-300/80 dark:border-emerald-700/60 bg-emerald-50/50 dark:bg-emerald-950/20 p-3.5 space-y-2.5 text-xs font-mono min-w-0">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <span className="font-bold text-emerald-800 dark:text-emerald-200 break-all">
                  VMDK: {vmdkRes.filename}
                </span>
                <span className="px-2 py-0.5 rounded bg-emerald-500/15 text-emerald-700 dark:text-emerald-300 text-[10px] uppercase">
                  {vmdkRes.info.format} · {vmdkRes.info.createType}
                </span>
              </div>
              <div className="flex flex-wrap gap-x-4 gap-y-1 text-[11px] text-slate-700 dark:text-slate-300">
                {typeof vmdkRes.info.version === 'number' && <span>version: {vmdkRes.info.version}</span>}
                {typeof vmdkRes.info.capacitySectors === 'number' && (
                  <span>
                    sectors: {vmdkRes.info.capacitySectors.toLocaleString()} ({((vmdkRes.info.capacitySectors * 512) / 1024 ** 3).toFixed(2)} GiB)
                  </span>
                )}
                {vmdkRes.info.extents && vmdkRes.info.extents.length > 0 && (
                  <span className="break-all">extents: {vmdkRes.info.extents.join(', ')}</span>
                )}
              </div>
              <div className="space-y-1.5">
                <div className="flex flex-wrap items-center justify-between gap-2 text-[10px] text-slate-600 dark:text-slate-400">
                  <span>qemu-img inspect command</span>
                  <button
                    type="button"
                    onClick={() => void handleCopyCommand(vmdkRes.inspectCommand)}
                    className="inline-flex items-center gap-1 px-2 py-0.5 rounded border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016] cursor-pointer"
                  >
                    <i className={`fa-solid ${copiedCmd ? 'fa-check text-emerald-500' : 'fa-copy'}`} aria-hidden="true" />
                    {copiedCmd ? 'Copied' : 'Copy'}
                  </button>
                </div>
                <pre className="p-2.5 rounded bg-slate-950 text-cyan-200 text-[11px] overflow-x-auto whitespace-pre-wrap break-all">
                  {vmdkRes.inspectCommand.join(' ')}
                </pre>
                {vmdkRes.convertCommand && (
                  <>
                    <div className="text-[10px] text-slate-600 dark:text-slate-400">qemu-img convert command</div>
                    <pre className="p-2.5 rounded bg-slate-950 text-emerald-200 text-[11px] overflow-x-auto whitespace-pre-wrap break-all">
                      {vmdkRes.convertCommand.join(' ')}
                    </pre>
                  </>
                )}
              </div>
            </div>
          )}

          {ovaRes && (
            <div className="rounded-lg border border-indigo-300/80 dark:border-indigo-700/60 bg-indigo-50/50 dark:bg-indigo-950/20 p-3.5 space-y-2 text-xs font-mono min-w-0">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <span className="font-bold text-indigo-800 dark:text-indigo-200 break-all">
                  OVA: {ovaRes.info.vmName || ovaRes.filename}
                </span>
                <span className="px-2 py-0.5 rounded bg-indigo-500/15 text-indigo-700 dark:text-indigo-300 text-[10px]">
                  {ovaRes.info.totalFiles} files
                </span>
              </div>
              <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-4 gap-2 text-[11px] text-slate-700 dark:text-slate-300">
                <div className="break-words">OS: {ovaRes.info.guestOs || 'unspecified'}</div>
                <div>vCPUs: {ovaRes.info.vcpus}</div>
                <div>Memory: {ovaRes.info.memoryMb} MiB</div>
                <div className="break-all">OVF: {ovaRes.info.ovfFile}</div>
              </div>
              {ovaRes.info.disks && ovaRes.info.disks.length > 0 && (
                <div className="text-[11px] text-slate-600 dark:text-slate-400 break-all">
                  OVF disks: {ovaRes.info.disks.join(', ')}
                </div>
              )}
              {ovaRes.info.archiveDisks && ovaRes.info.archiveDisks.length > 0 && (
                <div className="text-[11px] text-slate-600 dark:text-slate-400 break-all">
                  Archive VMDKs: {ovaRes.info.archiveDisks.join(', ')}
                </div>
              )}
            </div>
          )}

          {ctRes && (
            <div className="rounded-lg border border-amber-300/80 dark:border-amber-700/60 bg-amber-50/50 dark:bg-amber-950/20 p-3.5 space-y-2.5 text-xs font-mono min-w-0">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <span className="font-bold text-amber-900 dark:text-amber-200 break-all">
                  CT: {ctRes.filename}
                </span>
                <span className="px-2 py-0.5 rounded bg-amber-500/15 text-amber-800 dark:text-amber-300 text-[10px] uppercase">
                  {ctRes.compression} · {ctRes.tarInspected ? 'tar inspected' : 'header magic only'}
                </span>
              </div>
              {ctRes.archiveInfo && (
                <div className="flex flex-wrap gap-2 text-[11px] text-slate-700 dark:text-slate-300">
                  <span>entries: {ctRes.archiveInfo.entries}{ctRes.archiveInfo.truncated ? ' (truncated)' : ''}</span>
                  <span>pct.conf: {ctRes.archiveInfo.hasPctConf ? 'yes' : 'no'}</span>
                  <span>os-release: {ctRes.archiveInfo.hasOsRelease ? 'yes' : 'no'}</span>
                  <span>rootfs: {ctRes.archiveInfo.hasRootfs ? 'yes' : 'no'}</span>
                  {ctRes.archiveInfo.markers && ctRes.archiveInfo.markers.length > 0 && (
                    <span className="break-all">markers: {ctRes.archiveInfo.markers.join(', ')}</span>
                  )}
                </div>
              )}
              <div className="space-y-1">
                <div className="flex flex-wrap items-center justify-between gap-2 text-[10px] text-slate-600 dark:text-slate-400">
                  <span>tar extract command preview</span>
                  <button
                    type="button"
                    onClick={() => void handleCopyCommand(ctRes.extractCommand)}
                    className="inline-flex items-center gap-1 px-2 py-0.5 rounded border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016] cursor-pointer"
                  >
                    <i className={`fa-solid ${copiedCmd ? 'fa-check text-emerald-500' : 'fa-copy'}`} aria-hidden="true" />
                    {copiedCmd ? 'Copied' : 'Copy'}
                  </button>
                </div>
                <pre className="p-2.5 rounded bg-slate-950 text-amber-200 text-[11px] overflow-x-auto whitespace-pre-wrap break-all">
                  {ctRes.extractCommand.join(' ')}
                </pre>
              </div>
            </div>
          )}
        </section>
      )}
      </div>
      )}

      {activeTab === 'content' && (
      <section className="grid grid-cols-1 lg:grid-cols-3 gap-5">
        <div className="bg-white dark:bg-[#121922] border border-slate-200 dark:border-slate-800 rounded-lg overflow-hidden">
          <div className="px-5 py-3.5 border-b border-slate-200 dark:border-slate-800 flex items-center justify-between">
            <h2 className="text-sm font-semibold text-slate-900 dark:text-slate-100">Cloud-Init Profiles</h2>
            <button
              type="button"
              disabled={!canManage}
              onClick={openNewTpl}
              className="inline-flex items-center gap-1 px-2 py-1 text-xs font-medium rounded border border-slate-300 dark:border-slate-700 hover:bg-slate-100 dark:hover:bg-slate-800 disabled:opacity-40"
            >
              <Plus className="w-3 h-3" aria-hidden="true" />
              New
            </button>
          </div>
          <ul className="divide-y divide-slate-200 dark:divide-slate-800/80">
            {data.cloudInitTemplates.length === 0 ? (
              <li className="px-5 py-8 text-center text-xs text-slate-500 dark:text-slate-400">
                No Cloud-Init profiles created yet.
              </li>
            ) : data.cloudInitTemplates.map((tpl) => (
              <li key={tpl.id}>
                <button
                  type="button"
                  onClick={() => setSelectedTemplateId(tpl.id)}
                  className={`w-full text-left px-5 py-3 transition-colors ${
                    selected?.id === tpl.id ? 'bg-blue-50 dark:bg-blue-500/15' : 'hover:bg-slate-50 dark:hover:bg-slate-800/40'
                  }`}
                >
                  <div className="font-mono text-xs font-medium text-slate-900 dark:text-slate-100">{tpl.name}</div>
                  <div className="text-xs text-slate-500 dark:text-slate-400 mt-0.5">{tpl.osFamily} · user: {tpl.defaultUser}</div>
                </button>
              </li>
            ))}
          </ul>
        </div>
        {selected ? (
          <div className="lg:col-span-2 bg-white dark:bg-[#121922] border border-slate-200 dark:border-slate-800 rounded-lg p-5 space-y-3">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <div>
                <h3 className="font-mono text-sm font-semibold text-slate-900 dark:text-slate-100">{selected.name}</h3>
                <p className="text-xs text-slate-500 dark:text-slate-400 mt-0.5">
                  Packages: {selected.packages.join(', ') || 'none'}
                </p>
              </div>
              <div className="flex items-center gap-2">
                <StatusText
                  status={selected.sshKeyConfigured ? 'verified' : 'warning'}
                  label={selected.sshKeyConfigured ? 'SSH Key Ready' : 'Password'}
                />
                <button
                  type="button"
                  disabled={!canCreateVm}
                  onClick={() => {
                    setDeployTpl(selected);
                    setDepName(`${selected.name.slice(0, 12)}-01`);
                    setDepErr('');
                  }}
                  className="inline-flex items-center gap-1 px-2.5 py-1 text-xs font-medium rounded bg-blue-600 text-white hover:bg-blue-700 disabled:opacity-40"
                >
                  <Rocket className="w-3 h-3" aria-hidden="true" />
                  Deploy VM
                </button>
                <button
                  type="button"
                  disabled={!canManage}
                  onClick={() => openEditTpl(selected)}
                  aria-label="Edit template"
                  className="p-1.5 rounded border border-slate-300 dark:border-slate-700 disabled:opacity-40"
                >
                  <Edit3 className="w-3.5 h-3.5" />
                </button>
                <ConfirmButton
                  disabled={!canManage}
                  onConfirm={() => void onDeleteTemplate(selected.id)}
                  ariaLabel={`Delete template ${selected.name}`}
                  title="Delete template"
                  className="p-1.5 rounded border border-slate-300 dark:border-slate-700 text-rose-600 dark:text-rose-400 hover:bg-rose-50 dark:hover:bg-rose-950/40 disabled:opacity-40 cursor-pointer"
                />
              </div>
            </div>
            <pre className="p-4 rounded-md bg-slate-950 text-slate-100 font-mono text-xs overflow-x-auto leading-relaxed">
              {selected.userDataSnippet}
            </pre>
          </div>
        ) : (
          <div className="lg:col-span-2 rounded-lg border border-dashed border-slate-300 dark:border-slate-700 bg-white dark:bg-[#121922] px-6 py-12 text-center flex flex-col items-center justify-center">
            <Database className="w-8 h-8 text-slate-400 dark:text-slate-600 mb-2" aria-hidden="true" />
            <div className="text-sm font-medium text-slate-700 dark:text-slate-300">No Cloud-Init profile selected</div>
            <p className="text-xs text-slate-500 dark:text-slate-400 mt-1 max-w-md">
              Create a Cloud-Init YAML template to define default users, SSH keys, packages, and first-boot automation for new VMs.
            </p>
            {canManage && (
              <button
                type="button"
                onClick={openNewTpl}
                className="mt-3 inline-flex items-center gap-1.5 px-3 py-1.5 text-xs font-medium rounded-md border border-slate-300 dark:border-slate-700 text-slate-700 dark:text-slate-200 hover:bg-slate-50 dark:hover:bg-slate-800 cursor-pointer"
              >
                <Plus className="w-3.5 h-3.5" aria-hidden="true" />
                New Profile
              </button>
            )}
          </div>
        )}
      </section>
      )}

      {uploadModal && (
        <div
          className="fixed inset-0 z-50 flex items-center justify-center bg-slate-950/65 p-4"
          role="dialog"
          aria-modal="true"
          aria-labelledby="upload-img-title"
          onClick={() => setUploadModal(false)}
        >
          <div
            className="w-full max-w-lg max-h-[90dvh] overflow-y-auto rounded-lg bg-white dark:bg-[#121922] border border-slate-200 dark:border-slate-800 shadow-xl"
            onClick={(e) => e.stopPropagation()}
          >
            <div className="px-6 py-4 flex items-center justify-between border-b border-slate-200 dark:border-slate-800">
              <h2 id="upload-img-title" className="text-base font-semibold">Upload ISO / Image (max 512 MiB)</h2>
              <button type="button" onClick={() => setUploadModal(false)} aria-label="Close upload modal" className="p-1 text-slate-500"><X className="w-4 h-4" /></button>
            </div>
            <form
              onSubmit={async (e) => {
                e.preventDefault();
                if (!uploadFile) {
                  setUploadErr('Select an .iso, .qcow2, .raw, or .img file first.');
                  return;
                }
                if (uploadFile.size > 512 * 1024 * 1024) {
                  setUploadErr('File exceeds the 512 MiB streaming upload limit.');
                  return;
                }
                setUploadErr('');
                setUploading(true);
                try {
                  const fd = new FormData();
                  fd.append('osFamily', uploadOs.trim() || 'Linux');
                  fd.append('version', uploadVer.trim() || 'uploaded');
                  fd.append('file', uploadFile);
                  await onUploadImage(fd);
                  setUploadFile(null);
                  setUploadModal(false);
                } catch (err) {
                  setUploadErr(err instanceof Error ? err.message : 'Upload failed.');
                } finally {
                  setUploading(false);
                }
              }}
              className="p-6 space-y-4"
            >
              {uploadErr && <p className="text-xs text-rose-600 dark:text-rose-400">{uploadErr}</p>}
              <div>
                <label htmlFor="upload-file-input" className="block text-xs font-medium mb-1">Image File (.iso / .qcow2 / .raw / .img)</label>
                <input
                  id="upload-file-input"
                  type="file"
                  accept=".iso,.qcow2,.raw,.img"
                  required
                  onChange={(e) => setUploadFile(e.target.files?.[0] ?? null)}
                  className="w-full text-xs file:mr-3 file:px-3 file:py-1.5 file:rounded file:border-0 file:bg-blue-600 file:text-white file:cursor-pointer"
                />
                {uploadFile && (
                  <p className="text-[11px] font-mono text-slate-500 dark:text-slate-400 mt-1">
                    {uploadFile.name} · {(uploadFile.size / (1024 * 1024)).toFixed(2)} MiB
                  </p>
                )}
              </div>
              <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
                <div>
                  <label htmlFor="upload-os" className="block text-xs font-medium mb-1">OS Family</label>
                  <input id="upload-os" value={uploadOs} onChange={(e) => setUploadOs(e.target.value)} className="w-full px-2.5 py-2 text-sm rounded-md border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016]" />
                </div>
                <div>
                  <label htmlFor="upload-ver" className="block text-xs font-medium mb-1">Version</label>
                  <input id="upload-ver" value={uploadVer} onChange={(e) => setUploadVer(e.target.value)} className="w-full px-2.5 py-2 text-sm font-mono rounded-md border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016]" />
                </div>
              </div>
              <p className="text-[11px] text-slate-500 dark:text-slate-400">
                Streamed directly into <span className="font-mono">/sparkve-zfs/isos</span> (or <span className="font-mono">SPARKVE_ISO_DIR</span>) with atomic write and SHA-256 verification.
              </p>
              <div className="pt-3 border-t border-slate-200 dark:border-slate-800 flex justify-end gap-2">
                <button type="button" onClick={() => setUploadModal(false)} className="px-3.5 py-2 text-xs font-medium rounded-md border border-slate-300 dark:border-slate-700">Cancel</button>
                <button type="submit" disabled={uploading} className="px-3.5 py-2 text-xs font-medium rounded-md bg-blue-600 text-white hover:bg-blue-700 disabled:opacity-45 cursor-pointer">
                  {uploading ? 'Uploading…' : 'Upload'}
                </button>
              </div>
            </form>
          </div>
        </div>
      )}

      {imgModal && (
        <div
          className="fixed inset-0 z-50 flex items-center justify-center bg-slate-950/65 p-4"
          role="dialog"
          aria-modal="true"
          aria-labelledby="reg-img-title"
          onClick={() => setImgModal(false)}
        >
          <div
            className="w-full max-w-lg max-h-[90dvh] overflow-y-auto rounded-lg bg-white dark:bg-[#121922] border border-slate-200 dark:border-slate-800 shadow-xl"
            onClick={(e) => e.stopPropagation()}
          >
            <div className="px-6 py-4 flex items-center justify-between border-b border-slate-200 dark:border-slate-800">
              <h2 id="reg-img-title" className="text-base font-semibold">Register ISO / Base Cloud Image</h2>
              <button type="button" onClick={() => setImgModal(false)} aria-label="Close modal" className="p-1 text-slate-500"><X className="w-4 h-4" /></button>
            </div>
            <form
              onSubmit={async (e) => {
                e.preventDefault();
                setImgErr('');
                try {
                  await onAddImage({
                    name: imgName.trim(),
                    filename: imgFile.trim(),
                    kind: imgKind,
                    osFamily: imgOs.trim(),
                    version: imgVer.trim(),
                    sizeGb: imgSize,
                    format: imgKind === 'iso' ? 'iso' : 'qcow2',
                    storagePool: imgPool,
                  });
                  setImgName('');
                  setImgFile('');
                  setImgModal(false);
                } catch (err) {
                  setImgErr(err instanceof Error ? err.message : 'Failed to register image.');
                }
              }}
              className="p-6 space-y-4"
            >
              {imgErr && <p className="text-xs text-rose-600 dark:text-rose-400">{imgErr}</p>}
              <div>
                <label htmlFor="img-name" className="block text-xs font-medium mb-1">Display Name</label>
                <input id="img-name" required value={imgName} onChange={(e) => setImgName(e.target.value)} placeholder="Alpine Linux 3.21 Virt" className="w-full px-3 py-2 text-sm rounded-md border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016]" />
              </div>
              <div>
                <label htmlFor="img-file" className="block text-xs font-medium mb-1">Filename (.iso / .qcow2 / .raw)</label>
                <input id="img-file" required value={imgFile} onChange={(e) => setImgFile(e.target.value)} placeholder="alpine-virt-3.21.0-x86_64.iso" className="w-full px-3 py-2 text-sm font-mono rounded-md border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016]" />
              </div>
              <div className="grid grid-cols-1 sm:grid-cols-3 gap-3">
                <div>
                  <label htmlFor="img-kind" className="block text-xs font-medium mb-1">Kind</label>
                  <select id="img-kind" value={imgKind} onChange={(e) => setImgKind(e.target.value as 'iso' | 'base-image')} className="w-full px-2.5 py-2 text-sm rounded-md border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016]">
                    <option value="iso">ISO</option>
                    <option value="base-image">Base Image</option>
                  </select>
                </div>
                <div>
                  <label htmlFor="img-os" className="block text-xs font-medium mb-1">OS Family</label>
                  <input id="img-os" required value={imgOs} onChange={(e) => setImgOs(e.target.value)} className="w-full px-2.5 py-2 text-sm rounded-md border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016]" />
                </div>
                <div>
                  <label htmlFor="img-ver" className="block text-xs font-medium mb-1">Version</label>
                  <input id="img-ver" required value={imgVer} onChange={(e) => setImgVer(e.target.value)} className="w-full px-2.5 py-2 text-sm font-mono rounded-md border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016]" />
                </div>
              </div>
              <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
                <div>
                  <label htmlFor="img-pool" className="block text-xs font-medium mb-1">Storage Pool</label>
                  <select id="img-pool" value={imgPool} onChange={(e) => setImgPool(e.target.value)} className="w-full px-2.5 py-2 text-sm rounded-md border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016]">
                    {data.storages.length === 0 ? (
                      <option value="">No storage pools configured</option>
                    ) : (
                      data.storages.map((s) => <option key={s.id} value={s.name}>{s.name}</option>)
                    )}
                  </select>
                </div>
                <div>
                  <label htmlFor="img-size" className="block text-xs font-medium mb-1">Size (GB)</label>
                  <input id="img-size" type="number" step="0.05" min="0.05" value={imgSize} onChange={(e) => setImgSize(Number(e.target.value))} className="w-full px-2.5 py-2 text-sm font-mono rounded-md border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016]" />
                </div>
              </div>
              <div className="pt-3 border-t border-slate-200 dark:border-slate-800 flex justify-end gap-2">
                <button type="button" onClick={() => setImgModal(false)} className="px-3.5 py-2 text-xs font-medium rounded-md border border-slate-300 dark:border-slate-700">Cancel</button>
                <button type="submit" className="px-3.5 py-2 text-xs font-medium rounded-md bg-blue-600 text-white">Register</button>
              </div>
            </form>
          </div>
        </div>
      )}

      {tplModal && (
        <div
          className="fixed inset-0 z-50 flex items-center justify-center bg-slate-950/65 p-4"
          role="dialog"
          aria-modal="true"
          aria-labelledby="tpl-modal-title"
          onClick={() => setTplModal(false)}
        >
          <div
            className="w-full max-w-xl max-h-[90dvh] overflow-y-auto rounded-lg bg-white dark:bg-[#121922] border border-slate-200 dark:border-slate-800 shadow-xl"
            onClick={(e) => e.stopPropagation()}
          >
            <div className="px-6 py-4 flex items-center justify-between border-b border-slate-200 dark:border-slate-800">
              <h2 id="tpl-modal-title" className="text-base font-semibold">{editingTpl ? 'Edit Cloud-Init Profile' : 'New Cloud-Init Profile'}</h2>
              <button type="button" onClick={() => setTplModal(false)} aria-label="Close modal" className="p-1 text-slate-500"><X className="w-4 h-4" /></button>
            </div>
            <form
              onSubmit={async (e) => {
                e.preventDefault();
                setTplErr('');
                try {
                  await onSaveTemplate(editingTpl?.id ?? null, {
                    name: tplName.trim(),
                    osFamily: tplOs,
                    defaultUser: tplUser.trim(),
                    packages: tplPkgs.split(',').map((p) => p.trim()).filter(Boolean),
                    sshKeyConfigured: true,
                    userDataSnippet: tplYaml,
                  });
                  setTplModal(false);
                } catch (err) {
                  setTplErr(err instanceof Error ? err.message : 'Failed to save template.');
                }
              }}
              className="p-6 space-y-4"
            >
              {tplErr && <p className="text-xs text-rose-600 dark:text-rose-400">{tplErr}</p>}
              <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
                <div>
                  <label htmlFor="tpl-name" className="block text-xs font-medium mb-1">Profile Name</label>
                  <input id="tpl-name" required value={tplName} onChange={(e) => setTplName(e.target.value)} placeholder="debian13-web-edge" className="w-full px-3 py-2 text-sm font-mono rounded-md border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016]" />
                </div>
                <div>
                  <label htmlFor="tpl-os" className="block text-xs font-medium mb-1">OS Family</label>
                  <select id="tpl-os" value={tplOs} onChange={(e) => setTplOs(e.target.value)} className="w-full px-3 py-2 text-sm rounded-md border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016]">
                    <option value="Debian 13">Debian 13</option>
                    <option value="Debian 14">Debian 14</option>
                    <option value="Ubuntu 24.04">Ubuntu 24.04</option>
                    <option value="RHEL 9">RHEL 9</option>
                    <option value="FreeBSD 14">FreeBSD 14</option>
                  </select>
                </div>
              </div>
              <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
                <div>
                  <label htmlFor="tpl-user" className="block text-xs font-medium mb-1">Default User</label>
                  <input id="tpl-user" required value={tplUser} onChange={(e) => setTplUser(e.target.value)} className="w-full px-3 py-2 text-sm font-mono rounded-md border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016]" />
                </div>
                <div>
                  <label htmlFor="tpl-pkgs" className="block text-xs font-medium mb-1">Packages (comma-separated)</label>
                  <input id="tpl-pkgs" value={tplPkgs} onChange={(e) => setTplPkgs(e.target.value)} className="w-full px-3 py-2 text-sm font-mono rounded-md border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016]" />
                </div>
              </div>
              <div>
                <label htmlFor="tpl-yaml" className="block text-xs font-medium mb-1">user-data YAML</label>
                <textarea id="tpl-yaml" rows={6} value={tplYaml} onChange={(e) => setTplYaml(e.target.value)} className="w-full px-3 py-2 text-xs font-mono rounded-md border border-slate-300 dark:border-slate-700 bg-slate-950 text-slate-100" />
              </div>
              <div className="pt-3 border-t border-slate-200 dark:border-slate-800 flex justify-end gap-2">
                <button type="button" onClick={() => setTplModal(false)} className="px-3.5 py-2 text-xs font-medium rounded-md border border-slate-300 dark:border-slate-700">Cancel</button>
                <button type="submit" className="px-3.5 py-2 text-xs font-medium rounded-md bg-blue-600 text-white">Save Profile</button>
              </div>
            </form>
          </div>
        </div>
      )}

      {deployTpl && (
        <div
          className="fixed inset-0 z-50 flex items-center justify-center bg-slate-950/65 p-4"
          role="dialog"
          aria-modal="true"
          aria-labelledby="dep-tpl-title"
          onClick={() => setDeployTpl(null)}
        >
          <div
            className="w-full max-w-lg max-h-[90dvh] overflow-y-auto rounded-lg bg-white dark:bg-[#121922] border border-slate-200 dark:border-slate-800 shadow-xl"
            onClick={(e) => e.stopPropagation()}
          >
            <div className="px-6 py-4 flex items-center justify-between border-b border-slate-200 dark:border-slate-800">
              <h2 id="dep-tpl-title" className="text-base font-semibold">Deploy from {deployTpl.name}</h2>
              <button type="button" onClick={() => setDeployTpl(null)} aria-label="Close modal" className="p-1 text-slate-500"><X className="w-4 h-4" /></button>
            </div>
            <form
              onSubmit={async (e) => {
                e.preventDefault();
                setDepErr('');
                try {
                  await onDeployFromTemplate({
                    templateId: deployTpl.id,
                    name: depName.trim(),
                    nodeId: depNode,
                    storagePool: depPool,
                    networkBridge: depBridge,
                    vlan: 20,
                    vcpus: 4,
                    memoryGb: 8,
                    diskGb: 60,
                    haEnabled: true,
                    ipPoolId: depIpPool || undefined,
                  });
                  setDeployTpl(null);
                } catch (err) {
                  setDepErr(err instanceof Error ? err.message : 'Deploy failed.');
                }
              }}
              className="p-6 space-y-4"
            >
              {depErr && <p className="text-xs text-rose-600 dark:text-rose-400">{depErr}</p>}
              <div>
                <label htmlFor="dep-name" className="block text-xs font-medium mb-1">VM Hostname</label>
                <input id="dep-name" required value={depName} onChange={(e) => setDepName(e.target.value)} className="w-full px-3 py-2 text-sm font-mono rounded-md border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016]" />
              </div>
              <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
                <div>
                  <label htmlFor="dep-node" className="block text-xs font-medium mb-1">Target Node</label>
                  <select id="dep-node" value={depNode} onChange={(e) => setDepNode(e.target.value)} className="w-full px-2.5 py-2 text-sm font-mono rounded-md border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016]">
                    {data.nodes.length === 0 ? (
                      <option value="">No nodes available</option>
                    ) : (
                      data.nodes.map((n) => <option key={n.id} value={n.id}>{n.id}</option>)
                    )}
                  </select>
                </div>
                <div>
                  <label htmlFor="dep-pool" className="block text-xs font-medium mb-1">Storage Pool</label>
                  <select id="dep-pool" value={depPool} onChange={(e) => setDepPool(e.target.value)} className="w-full px-2.5 py-2 text-sm rounded-md border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016]">
                    {data.storages.length === 0 ? (
                      <option value="">No storage pools configured</option>
                    ) : (
                      data.storages.map((s) => <option key={s.id} value={s.name}>{s.name}</option>)
                    )}
                  </select>
                </div>
              </div>
              <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
                <div>
                  <label htmlFor="dep-bridge" className="block text-xs font-medium mb-1">Bridge</label>
                  <select id="dep-bridge" value={depBridge} onChange={(e) => setDepBridge(e.target.value)} className="w-full px-2.5 py-2 text-sm font-mono rounded-md border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016]">
                    {data.networks.length === 0 ? (
                      <option value="">No network bridges configured</option>
                    ) : (
                      data.networks.map((n) => <option key={n.id} value={n.name}>{n.name}</option>)
                    )}
                  </select>
                </div>
                <div>
                  <label htmlFor="dep-ippool" className="block text-xs font-medium mb-1">IPAM Pool (optional)</label>
                  <select id="dep-ippool" value={depIpPool} onChange={(e) => setDepIpPool(e.target.value)} className="w-full px-2.5 py-2 text-sm rounded-md border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016]">
                    <option value="">Auto-assign</option>
                    {data.ipPools.map((p) => <option key={p.id} value={p.id}>{p.name}</option>)}
                  </select>
                </div>
              </div>
              <div className="pt-3 border-t border-slate-200 dark:border-slate-800 flex justify-end gap-2">
                <button type="button" onClick={() => setDeployTpl(null)} className="px-3.5 py-2 text-xs font-medium rounded-md border border-slate-300 dark:border-slate-700">Cancel</button>
                <button type="submit" className="px-3.5 py-2 text-xs font-medium rounded-md bg-blue-600 text-white">Provision VM</button>
              </div>
            </form>
          </div>
        </div>
      )}
    </div>
  );
}
