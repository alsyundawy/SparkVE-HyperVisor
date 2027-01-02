import { useEffect, useState, type FormEvent } from 'react';
import {
  Activity,
  ArchiveRestore,
  ArrowLeftRight,
  Database,
  Edit3,
  FolderSearch,
  HardDrive,
  Link2,
  Monitor,
  Play,
  Plus,
  RefreshCw,
  Server,
  Settings2,
  TrendingUp,
  Zap,
} from 'lucide-react';
import type { ClusterOverview, IntegrationConnection, NavSection, Role } from '../types/sparkve';
import { hasPermission } from '../utils/sparkve';
import { handleTabListKeyDown } from '../utils/tabKeyboard';
import { getSubsystemBadge } from '../utils/subsystemTier';
import { ProxmoxAnalyticsTab } from './ops-analytics/proxmox/ProxmoxAnalyticsTab';
import { ProxmoxTelemetryTab } from './ops-analytics/proxmox/ProxmoxTelemetryTab';
import { RibbonBanner, RibbonKpiCard } from './RibbonKpiCard';
import { ConfirmButton } from './ConfirmButton';

interface ProxmoxViewProps {
  data: ClusterOverview;
  role: Role;
  token?: string | null;
  dark?: boolean;
  apiFetch: <T,>(url: string, options?: RequestInit) => Promise<T>;
  onUpdateOverview: (overview: ClusterOverview) => void;
  onNotify: (message: string, kind?: 'ok' | 'err') => void;
  onNavigate?: (section: NavSection) => void;
}

type ProxmoxSectionTab = 'overview' | 'telemetry' | 'analytics';
type ProxmoxTab = 'vms' | 'nodes' | 'storage' | 'migrations' | 'vma' | 'connections';

interface VmaScanFile {
  name: string;
  relativePath?: string;
  sizeBytes: number;
  modifiedAt: string;
}

interface VmaScanResponse {
  baseDir: string;
  scannedDir: string;
  vmaToolAvailable: boolean;
  zstdToolAvailable: boolean;
  files: VmaScanFile[];
  note?: string;
}

export function ProxmoxView({ data, role, token, dark, apiFetch, onUpdateOverview, onNotify, onNavigate }: ProxmoxViewProps) {
  const canManage = hasPermission(role, 'cluster:manage');
  const canCreateVm = hasPermission(role, 'vm:create');
  const connections = data.integrations.filter((c) => c.provider === 'proxmox');
  const migrationJobs = data.migrationPlans.filter((m) => m.sourceType === 'proxmox-vma');
  const toolProbes = data.host.subsystems.filter((s) => s.id === 'vma' || s.id === 'zstd');
  const primaryConn = connections[0] ?? null;

  const [sectionTab, setSectionTab] = useState<ProxmoxSectionTab>('overview');
  const [domDark, setDomDark] = useState<boolean>(
    () => typeof document !== 'undefined' && document.documentElement.classList.contains('dark'),
  );

  useEffect(() => {
    if (dark !== undefined || typeof document === 'undefined') return;
    const root = document.documentElement;
    const observer = new MutationObserver(() => {
      setDomDark(root.classList.contains('dark'));
    });
    observer.observe(root, { attributes: true, attributeFilter: ['class'] });
    return () => observer.disconnect();
  }, [dark]);

  const resolvedDark = dark ?? domDark;
  const [tab, setTab] = useState<ProxmoxTab>('vms');
  const [modalOpen, setModalOpen] = useState(false);
  const [editingConn, setEditingConn] = useState<IntegrationConnection | null>(null);

  const [connName, setConnName] = useState('');
  const [endpointUrl, setEndpointUrl] = useState('');
  const [username, setUsername] = useState('');
  const [datacenter, setDatacenter] = useState('');
  const [secretRef, setSecretRef] = useState('');
  const [verifyTls, setVerifyTls] = useState(true);
  const [formError, setFormError] = useState('');
  const [saving, setSaving] = useState(false);

  // VMA scanner & import state
  const [subDir, setSubDir] = useState('');
  const [scanning, setScanning] = useState(false);
  const [scanResult, setScanResult] = useState<VmaScanResponse | null>(null);
  const [scanError, setScanError] = useState('');
  const [selectedVma, setSelectedVma] = useState('');
  const [importVmName, setImportVmName] = useState('');
  const [importVcpus, setImportVcpus] = useState(2);
  const [importRamMb, setImportRamMb] = useState(4096);
  const [importStorage, setImportStorage] = useState(data.storages[0]?.name ?? '');
  const [importing, setImporting] = useState(false);
  const [inspectInfo, setInspectInfo] = useState<{
    header: { version: number; uuid: string; createdAt: string; headerSize: number };
    configNames: string[];
    configText?: string;
  } | null>(null);
  const [inspectError, setInspectError] = useState('');
  const [inspecting, setInspecting] = useState(false);

  useEffect(() => {
    if (!modalOpen) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') setModalOpen(false);
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [modalOpen]);

  const openCreateModal = () => {
    setEditingConn(null);
    setConnName('');
    setEndpointUrl('');
    setUsername('');
    setDatacenter('');
    setSecretRef('');
    setVerifyTls(true);
    setFormError('');
    setModalOpen(true);
  };

  const openEditModal = (conn: IntegrationConnection) => {
    setEditingConn(conn);
    setConnName(conn.name);
    setEndpointUrl(conn.endpointUrl);
    setUsername(conn.username);
    setDatacenter(conn.datacenter ?? '');
    setSecretRef(conn.secretRef ?? '');
    setVerifyTls(conn.verifyTls);
    setFormError('');
    setModalOpen(true);
  };

  const handleSaveConnection = async (e: FormEvent) => {
    e.preventDefault();
    setFormError('');
    setSaving(true);
    try {
      const url = editingConn
        ? `/api/integrations/proxmox/${encodeURIComponent(editingConn.id)}`
        : '/api/integrations/proxmox';
      const method = editingConn ? 'PUT' : 'POST';
      const res = await apiFetch<{ connection: IntegrationConnection; overview: ClusterOverview }>(
        url,
        {
          method,
          body: JSON.stringify({
            name: connName.trim(),
            endpointUrl: endpointUrl.trim(),
            username: username.trim(),
            datacenter: datacenter.trim(),
            secretRef: secretRef.trim(),
            verifyTls,
          }),
        },
      );
      onUpdateOverview(res.overview);
      setModalOpen(false);
      setEditingConn(null);
      setEndpointUrl('');
      onNotify(`${editingConn ? 'Updated' : 'Saved'} Proxmox VE connection "${res.connection.name}" (no plaintext secret stored)`);
    } catch (err) {
      setFormError(err instanceof Error ? err.message : 'Unable to save Proxmox connection.');
    } finally {
      setSaving(false);
    }
  };

  const handleTestConn = async (conn: IntegrationConnection) => {
    try {
      await apiFetch(`/api/integrations/proxmox/${encodeURIComponent(conn.id)}/test`, { method: 'POST' });
      onNotify(`Connection "${conn.name}" verified`);
    } catch (err) {
      onNotify(err instanceof Error ? err.message : 'Proxmox probe unavailable', 'err');
    }
  };

  const handleDeleteConn = async (conn: IntegrationConnection) => {
    try {
      const res = await apiFetch<{ overview: ClusterOverview }>(
        `/api/integrations/proxmox/${encodeURIComponent(conn.id)}`,
        { method: 'DELETE' },
      );
      onUpdateOverview(res.overview);
      onNotify(`Removed Proxmox connection "${conn.name}"`);
    } catch (err) {
      onNotify(err instanceof Error ? err.message : 'Delete failed', 'err');
    }
  };

  const handleScanVma = async (e?: FormEvent) => {
    e?.preventDefault();
    setScanError('');
    setScanning(true);
    try {
      const res = await apiFetch<VmaScanResponse>('/api/integrations/proxmox/vma/scan', {
        method: 'POST',
        body: JSON.stringify({ subDir: subDir.trim() }),
      });
      setScanResult(res);
      if (res.files.length > 0 && !selectedVma) {
        setSelectedVma(res.files[0].relativePath ?? res.files[0].name);
      }
    } catch (err) {
      setScanError(err instanceof Error ? err.message : 'Directory scan failed.');
      setScanResult(null);
    } finally {
      setScanning(false);
    }
  };

  const handleInspectVma = async () => {
    if (!selectedVma.trim()) {
      setInspectError('Enter or select a VMA archive filename first.');
      return;
    }
    setInspectError('');
    setInspectInfo(null);
    setInspecting(true);
    try {
      const res = await apiFetch<{
        header: { version: number; uuid: string; createdAt: string; headerSize: number };
        configNames: string[];
        configText?: string;
      }>('/api/integrations/proxmox/vma/inspect', {
        method: 'POST',
        body: JSON.stringify({ filename: selectedVma.trim() }),
      });
      setInspectInfo(res);
    } catch (err) {
      setInspectError(err instanceof Error ? err.message : 'VMA header inspection failed.');
    } finally {
      setInspecting(false);
    }
  };

  const handleImportVma = async (e: FormEvent) => {
    e.preventDefault();
    setImporting(true);
    try {
      await apiFetch('/api/integrations/proxmox/vma/import', {
        method: 'POST',
        body: JSON.stringify({
          vmaPath: selectedVma.trim(),
          vmName: importVmName.trim(),
          vcpus: Number(importVcpus),
          memoryMb: Number(importRamMb),
          storagePool: importStorage.trim(),
        }),
      });
      onNotify(`Imported ${selectedVma}`);
    } catch (err) {
      onNotify(err instanceof Error ? err.message : 'VMA import unavailable', 'err');
    } finally {
      setImporting(false);
    }
  };

  const inputClass =
    'w-full px-3 py-2 text-xs rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016] text-slate-900 dark:text-slate-100 focus:outline-none focus:ring-2 focus:ring-blue-500/40';
  const labelClass = 'block text-[11px] font-semibold uppercase tracking-wide text-slate-500 dark:text-slate-400 mb-1';

  return (
    <div className="space-y-5">
      <RibbonBanner
        title="Proxmox Integration"
        subtitle="Connect Proxmox VE clusters, stage VM migrations, and scan/import vzdump VMA backup archives safely."
        ribbon="PROXMOX"
        tone="amber"
        icon={<Server className="w-5 h-5" />}
        actions={
          <>
            <button
              type="button"
              disabled={!primaryConn || !canManage}
              onClick={() => primaryConn && void handleTestConn(primaryConn)}
              className="inline-flex items-center gap-1.5 px-3 py-1.5 text-xs font-medium rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016] text-slate-700 dark:text-slate-200 hover:bg-slate-50 dark:hover:bg-slate-800 disabled:opacity-45 whitespace-nowrap shrink-0 cursor-pointer"
            >
              <RefreshCw className="w-3.5 h-3.5" aria-hidden="true" />
              Refresh
            </button>
            <button
              type="button"
              disabled={!canManage}
              onClick={openCreateModal}
              className="inline-flex items-center gap-1.5 px-3 py-1.5 text-xs font-semibold rounded-lg bg-blue-600 hover:bg-blue-700 text-white disabled:opacity-45 whitespace-nowrap shrink-0 cursor-pointer"
            >
              <Settings2 className="w-3.5 h-3.5" aria-hidden="true" />
              Configure Connection
            </button>
          </>
        }
      />

      <div
        role="tablist"
        aria-label="Proxmox Integration sections"
        onKeyDown={(e) => handleTabListKeyDown(e, ['overview', 'telemetry', 'analytics'] as const, sectionTab, setSectionTab)}
        className="flex flex-wrap items-center gap-1.5"
      >
        {(
          [
            { id: 'overview', label: 'Overview / Plans', icon: Server },
            { id: 'telemetry', label: 'Telemetry', icon: Activity },
            { id: 'analytics', label: 'Analytics', icon: TrendingUp },
          ] as const
        ).map(({ id, label, icon: TabIcon }) => {
          const active = sectionTab === id;
          return (
            <button
              key={id}
              type="button"
              role="tab"
              id={`proxmox-tab-${id}`}
              aria-selected={active}
              aria-controls={`proxmox-panel-${id}`}
              tabIndex={active ? 0 : -1}
              onClick={() => setSectionTab(id)}
              className={`inline-flex items-center gap-2 px-3 py-1.5 text-xs font-semibold rounded-lg border transition-colors whitespace-nowrap shrink-0 cursor-pointer ${
                active
                  ? 'bg-indigo-600 text-white border-indigo-600'
                  : 'bg-slate-50 dark:bg-[#0B1016] text-slate-700 dark:text-slate-300 border-slate-200 dark:border-slate-700 hover:bg-slate-100 dark:hover:bg-slate-800'
              }`}
            >
              <TabIcon className="w-3.5 h-3.5" aria-hidden="true" />
              {label}
            </button>
          );
        })}
      </div>

      {sectionTab === 'overview' && (
        <div
          role="tabpanel"
          id="proxmox-panel-overview"
          aria-labelledby="proxmox-tab-overview"
          className="space-y-5"
        >
      <section className="rounded-xl border border-slate-200 dark:border-slate-800 bg-white dark:bg-[#121922] px-5 py-4">
        <div className="flex flex-wrap items-center justify-between gap-4">
          <div className="flex items-center gap-3 min-w-0">
            <div className="w-9 h-9 rounded-lg bg-amber-50 dark:bg-amber-500/15 flex items-center justify-center shrink-0">
              <Link2 className="w-4 h-4 text-amber-600 dark:text-amber-300" aria-hidden="true" />
            </div>
            <div className="min-w-0">
              <div className="flex flex-wrap items-center gap-2">
                <div className="text-sm font-semibold text-slate-900 dark:text-slate-100">Proxmox VE API Endpoint</div>
                <span className="inline-flex items-center rounded-md border border-amber-200 dark:border-amber-500/35 bg-amber-50 dark:bg-amber-950/50 px-1.5 py-0.5 text-[10px] font-mono font-semibold uppercase tracking-wide text-amber-800 dark:text-amber-200">
                  Cluster
                </span>
              </div>
              <div className="text-xs font-mono text-slate-500 dark:text-slate-400 truncate">
                {primaryConn
                  ? `${primaryConn.name} · ${primaryConn.endpointUrl} (${primaryConn.username})`
                  : 'No Proxmox VE endpoint configured — use Configure Connection to save metadata.'}
              </div>
            </div>
          </div>
          <button
            type="button"
            disabled={!primaryConn || !canManage}
            onClick={() => primaryConn && void handleTestConn(primaryConn)}
            className="inline-flex items-center gap-1.5 px-3 py-1.5 text-xs font-medium rounded-lg border border-amber-300 dark:border-amber-700 text-amber-800 dark:text-amber-300 hover:bg-amber-50 dark:hover:bg-amber-950/30 disabled:opacity-45 whitespace-nowrap shrink-0 cursor-pointer"
          >
            <Zap className="w-3.5 h-3.5" aria-hidden="true" />
            Test Connection
          </button>
        </div>
      </section>

      <div className="grid grid-cols-1 sm:grid-cols-2 xl:grid-cols-4 gap-4">
        <RibbonKpiCard label="TOTAL VMS" value="—" subtext={primaryConn ? 'Not connected · daemon required' : 'Not connected'} ribbon="VMS" tone="blue" icon={<Monitor className="w-4 h-4" />} />
        <RibbonKpiCard label="CLUSTER NODES" value="—" subtext={primaryConn ? 'Not connected · daemon required' : 'Not connected'} ribbon="NODES" tone="emerald" icon={<Server className="w-4 h-4" />} />
        <RibbonKpiCard label="MIGRATION JOBS" value={migrationJobs.length} subtext="Queued VMA import plans" ribbon="JOBS" tone="amber" icon={<ArrowLeftRight className="w-4 h-4" />} />
        <RibbonKpiCard label="CONNECTIONS" value={connections.length} subtext="Saved API profiles" ribbon="API" tone="violet" icon={<Database className="w-4 h-4" />} />
      </div>

      <div
        role="tablist"
        aria-label="Proxmox inventory views"
        onKeyDown={(e) => handleTabListKeyDown(e, ['vms', 'nodes', 'storage', 'migrations', 'vma', 'connections'] as const, tab, setTab)}
        className="inline-flex flex-wrap items-center gap-1 p-1 rounded-xl border border-slate-200 dark:border-slate-800 bg-white dark:bg-[#121922]"
      >
        {(
          [
            { id: 'vms', label: 'Virtual Machines', icon: Monitor },
            { id: 'nodes', label: 'Cluster Nodes', icon: Server },
            { id: 'storage', label: 'Storage Pools', icon: HardDrive },
            { id: 'migrations', label: 'Migration Jobs', icon: ArrowLeftRight },
            { id: 'vma', label: 'VMA Backup Import', icon: ArchiveRestore },
            { id: 'connections', label: 'Connections', icon: Link2 },
          ] as const
        ).map(({ id, label, icon: TabIcon }) => (
          <button
            key={id}
            type="button"
            role="tab"
            id={`proxmox-subtab-${id}`}
            aria-selected={tab === id}
            aria-controls={`proxmox-subpanel-${id}`}
            tabIndex={tab === id ? 0 : -1}
            onClick={() => setTab(id)}
            className={`inline-flex items-center gap-1.5 px-3 py-1.5 text-xs font-medium rounded-lg transition-colors whitespace-nowrap shrink-0 cursor-pointer ${
              tab === id
                ? 'bg-blue-600 text-white'
                : 'text-slate-600 dark:text-slate-300 hover:bg-slate-100 dark:hover:bg-slate-800'
            }`}
          >
            <TabIcon className="w-3.5 h-3.5" aria-hidden="true" />
            {label}
          </button>
        ))}
      </div>

      {(tab === 'vms' || tab === 'nodes' || tab === 'storage') && (
        <section role="tabpanel" id={`proxmox-subpanel-${tab}`} aria-labelledby={`proxmox-subtab-${tab}`} className="rounded-xl border border-slate-200 dark:border-slate-800 bg-white dark:bg-[#121922] px-6 py-12 text-center">
          <Server className="w-8 h-8 mx-auto text-slate-400 dark:text-slate-600 mb-2" aria-hidden="true" />
          <div className="text-sm font-medium text-slate-700 dark:text-slate-300">
            No live Proxmox {tab === 'vms' ? 'virtual machines' : tab === 'nodes' ? 'cluster nodes' : 'storage pools'} discovered
          </div>
          <p className="text-xs text-slate-500 dark:text-slate-400 mt-1">
            Remote Proxmox VE API polling requires the native connector daemon on the management host.
          </p>
        </section>
      )}

      {tab === 'migrations' && (
        <section role="tabpanel" id="proxmox-subpanel-migrations" aria-labelledby="proxmox-subtab-migrations" className="rounded-xl border border-slate-200 dark:border-slate-800 bg-white dark:bg-[#121922] p-5">
          <h2 className="text-sm font-semibold text-slate-900 dark:text-slate-100 mb-3">Proxmox Migration Jobs</h2>
          {migrationJobs.length === 0 ? (
            <div className="text-xs text-slate-500 dark:text-slate-400 py-4">
              No <span className="font-mono">proxmox-vma</span> migration plans queued yet.
            </div>
          ) : (
            <div className="overflow-x-auto">
              <table className="w-full min-w-[600px] text-left text-xs">
                <thead>
                  <tr className="border-b border-slate-200 dark:border-slate-800 text-[11px] uppercase tracking-wide text-slate-500 dark:text-slate-400">
                    <th scope="col" className="py-2 pr-3">VM Name</th>
                    <th scope="col" className="py-2 px-3">Source Archive</th>
                    <th scope="col" className="py-2 px-3">Target</th>
                    <th scope="col" className="py-2 pl-3">Status</th>
                  </tr>
                </thead>
                <tbody className="divide-y divide-slate-100 dark:divide-slate-800/80">
                  {migrationJobs.map((m) => (
                    <tr key={m.id}>
                      <td className="py-2.5 pr-3 font-semibold">{m.vmName}</td>
                      <td className="py-2.5 px-3 font-mono text-[11px] text-slate-500 dark:text-slate-400">{m.sourceRef}</td>
                      <td className="py-2.5 px-3 font-mono text-[11px]">{m.targetNode} / {m.targetStorage}</td>
                      <td className="py-2.5 pl-3 font-mono uppercase text-[10px]">{m.status}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </section>
      )}

      {tab === 'vma' && (
        <div role="tabpanel" id="proxmox-subpanel-vma" aria-labelledby="proxmox-subtab-vma" className="grid grid-cols-1 xl:grid-cols-12 gap-5">
          <section className="xl:col-span-7 rounded-xl border border-slate-200 dark:border-slate-800 bg-white dark:bg-[#121922] p-5 space-y-4">
            <div className="flex items-center justify-between gap-2">
              <h2 className="text-sm font-semibold text-slate-900 dark:text-slate-100">VMA Backup Directory Scanner</h2>
              <div className="flex items-center gap-1.5">
                {toolProbes.map((t) => {
                  const badge = getSubsystemBadge(t);
                  return (
                    <span
                      key={t.id}
                      className={`px-2 py-0.5 rounded border font-mono text-[10px] uppercase ${badge.pillCls}`}
                    >
                      {t.id}: {badge.shortLabel}
                    </span>
                  );
                })}
              </div>
            </div>

            <p className="text-xs text-slate-500 dark:text-slate-400">
              Scans strictly inside <span className="font-mono">SPARKVE_VMA_BACKUP_DIR</span>. Path traversal (<span className="font-mono">..</span>), absolute paths, and symlink escapes are blocked server-side.
            </p>

            <form onSubmit={handleScanVma} className="flex flex-wrap sm:flex-nowrap gap-2">
              <input
                value={subDir}
                onChange={(e) => setSubDir(e.target.value)}
                aria-label="Optional VMA relative subfolder"
                placeholder="Optional relative subfolder (e.g. dump)"
                className={inputClass}
              />
              <button
                type="submit"
                disabled={scanning}
                className="inline-flex items-center gap-1.5 px-4 py-2 text-xs font-semibold rounded-lg bg-blue-600 hover:bg-blue-700 text-white disabled:opacity-45 whitespace-nowrap shrink-0 cursor-pointer"
              >
                <FolderSearch className="w-3.5 h-3.5" aria-hidden="true" />
                {scanning ? 'Scanning…' : 'Scan Directory'}
              </button>
            </form>

            {scanError && (
              <div className="text-xs text-rose-600 dark:text-rose-400 bg-rose-50 dark:bg-rose-950/30 border border-rose-200 dark:border-rose-800 rounded-lg px-3 py-2">
                {scanError}
              </div>
            )}

            {scanResult && (
              <div className="space-y-2">
                <div className="text-[11px] font-mono text-slate-500 dark:text-slate-400">
                  Scanned: {scanResult.scannedDir} ({scanResult.files.length} archive(s))
                </div>
                {scanResult.note && (
                  <div className="text-xs text-amber-700 dark:text-amber-300 bg-amber-50 dark:bg-amber-950/30 border border-amber-200 dark:border-amber-800 rounded-lg px-3 py-2">
                    {scanResult.note}
                  </div>
                )}
                {scanResult.files.length > 0 && (
                  <div className="space-y-1.5">
                    {scanResult.files.map((f) => {
                      const rel = f.relativePath ?? f.name;
                      return (
                        <button
                          key={rel}
                          type="button"
                          onClick={() => setSelectedVma(rel)}
                          className={`w-full flex items-center justify-between gap-2 px-3 py-2 rounded-lg border text-left text-xs font-mono cursor-pointer ${
                            selectedVma === rel
                              ? 'border-blue-500 bg-blue-50 dark:bg-blue-500/10 text-blue-800 dark:text-blue-200'
                              : 'border-slate-200 dark:border-slate-800 hover:bg-slate-50 dark:hover:bg-slate-800/40'
                          }`}
                        >
                          <span className="truncate">{rel}</span>
                          <span className="tabular-nums text-slate-500 shrink-0">{(f.sizeBytes / 1024 / 1024).toFixed(1)} MiB</span>
                        </button>
                      );
                    })}
                  </div>
                )}
              </div>
            )}
          </section>

          <section className="xl:col-span-5 rounded-xl border border-slate-200 dark:border-slate-800 bg-white dark:bg-[#121922] p-5">
            <h2 className="text-sm font-semibold text-slate-900 dark:text-slate-100 mb-3">Import Configuration</h2>
            <form onSubmit={handleImportVma} className="space-y-3">
              <div>
                <label className={labelClass} htmlFor="vma-file">VMA Archive Filename</label>
                <input
                  id="vma-file"
                  required
                  value={selectedVma}
                  onChange={(e) => setSelectedVma(e.target.value)}
                  placeholder="vzdump-qemu-100.vma.zst"
                  className={inputClass}
                />
              </div>
              <div>
                <label className={labelClass} htmlFor="vma-vm">Target VM Name</label>
                <input
                  id="vma-vm"
                  required
                  value={importVmName}
                  onChange={(e) => setImportVmName(e.target.value)}
                  className={inputClass}
                />
              </div>
              <div className="grid grid-cols-1 sm:grid-cols-2 gap-2">
                <div>
                  <label className={labelClass} htmlFor="vma-cpu">vCPUs</label>
                  <input id="vma-cpu" type="number" min={1} max={128} value={importVcpus} onChange={(e) => setImportVcpus(Number(e.target.value))} className={inputClass} />
                </div>
                <div>
                  <label className={labelClass} htmlFor="vma-ram">Memory (MiB)</label>
                  <input id="vma-ram" type="number" min={256} max={1048576} value={importRamMb} onChange={(e) => setImportRamMb(Number(e.target.value))} className={inputClass} />
                </div>
              </div>
              <div>
                <label className={labelClass} htmlFor="vma-storage">Target Storage Pool</label>
                <input id="vma-storage" value={importStorage} onChange={(e) => setImportStorage(e.target.value)} className={inputClass} />
              </div>
              <div className="flex flex-col sm:flex-row gap-2">
                <button
                  type="button"
                  disabled={inspecting || !selectedVma.trim()}
                  onClick={() => void handleInspectVma()}
                  className="flex-1 px-3 py-2 text-xs font-medium rounded-lg border border-blue-600 text-blue-700 dark:text-blue-300 hover:bg-blue-50 dark:hover:bg-blue-500/10 disabled:opacity-45 cursor-pointer"
                >
                  {inspecting ? 'Inspecting…' : 'Inspect VMA Header'}
                </button>
                <button
                  type="submit"
                  disabled={!canCreateVm || importing}
                  className="flex-1 inline-flex items-center justify-center gap-1.5 px-4 py-2 text-xs font-semibold rounded-lg bg-blue-600 hover:bg-blue-700 text-white disabled:opacity-45 cursor-pointer"
                >
                  <Play className="w-3.5 h-3.5" aria-hidden="true" />
                  {importing ? 'Checking Runtime…' : 'Start VMA Import'}
                </button>
              </div>
              {inspectError && (
                <p role="alert" className="text-xs text-rose-700 dark:text-rose-300 bg-rose-50 dark:bg-rose-950/30 border border-rose-200 dark:border-rose-800 rounded px-3 py-2">
                  {inspectError}
                </p>
              )}
              {inspectInfo && (
                <div className="rounded-lg border border-emerald-300 dark:border-emerald-700 bg-emerald-50/70 dark:bg-emerald-950/30 p-3 text-[11px] font-mono space-y-1">
                  <div className="font-semibold text-emerald-800 dark:text-emerald-200">
                    VMA v{inspectInfo.header.version} · UUID {inspectInfo.header.uuid} · {inspectInfo.header.headerSize} B
                  </div>
                  <div className="text-slate-700 dark:text-slate-300">
                    Created: {inspectInfo.header.createdAt || 'unknown'} · Configs: {inspectInfo.configNames.join(', ') || 'none'}
                  </div>
                  {inspectInfo.configText && (
                    <pre className="p-2 rounded bg-slate-950 text-slate-100 overflow-x-auto max-h-32">{inspectInfo.configText}</pre>
                  )}
                </div>
              )}
              {onNavigate && (
                <div className="pt-2 border-t border-slate-200 dark:border-slate-800 flex flex-wrap items-center justify-between gap-2 text-xs min-w-0">
                  <span className="text-slate-600 dark:text-slate-400 break-words">
                    Need to inspect <span className="font-mono">.vmdk</span>, <span className="font-mono">.ova</span>, or LXC <span className="font-mono">vzdump-lxc-*</span> archives?
                  </span>
                  <button
                    type="button"
                    onClick={() => onNavigate('images')}
                    className="inline-flex items-center gap-1.5 px-2.5 py-1 rounded-lg border border-cyan-300 dark:border-cyan-700 bg-cyan-50/60 dark:bg-cyan-950/30 text-cyan-800 dark:text-cyan-200 hover:bg-cyan-100 dark:hover:bg-cyan-900/40 font-semibold whitespace-nowrap cursor-pointer shrink-0"
                  >
                    <i className="fa-solid fa-box-archive text-[11px]" aria-hidden="true" />
                    Open Archive Inspector
                  </button>
                </div>
              )}
            </form>
          </section>
        </div>
      )}

      {tab === 'connections' && (
        <section role="tabpanel" id="proxmox-subpanel-connections" aria-labelledby="proxmox-subtab-connections" className="rounded-xl border border-slate-200 dark:border-slate-800 bg-white dark:bg-[#121922] p-5 space-y-3">
          <h2 className="text-sm font-semibold text-slate-900 dark:text-slate-100">Saved Proxmox VE Connections</h2>
          {connections.length === 0 ? (
            <div className="text-xs text-slate-500 dark:text-slate-400 py-4">No connections configured yet.</div>
          ) : (
            <div className="space-y-2">
              {connections.map((c) => (
                <div key={c.id} className="flex flex-wrap items-center justify-between gap-3 rounded-lg border border-slate-200 dark:border-slate-800 p-3">
                  <div className="min-w-0">
                    <div className="text-xs font-semibold text-slate-900 dark:text-slate-100">{c.name}</div>
                    <div className="text-[11px] font-mono text-slate-500 dark:text-slate-400 truncate">{c.endpointUrl}</div>
                    <div className="text-[11px] text-slate-500 dark:text-slate-400">
                      {c.username} · Secret Ref: <span className="font-mono">{c.secretRef || 'none'}</span>
                    </div>
                  </div>
                  <div className="flex items-center gap-1.5 shrink-0">
                    <button
                      type="button"
                      disabled={!canManage}
                      onClick={() => void handleTestConn(c)}
                      className="px-2.5 py-1 rounded border border-slate-300 dark:border-slate-700 text-[11px] hover:bg-slate-100 dark:hover:bg-slate-800 disabled:opacity-40 cursor-pointer"
                    >
                      Test
                    </button>
                    <button
                      type="button"
                      disabled={!canManage}
                      onClick={() => openEditModal(c)}
                      aria-label={`Edit ${c.name}`}
                      className="p-1.5 rounded border border-slate-300 dark:border-slate-700 text-slate-600 dark:text-slate-300 hover:bg-slate-100 dark:hover:bg-slate-800 disabled:opacity-40 cursor-pointer"
                    >
                      <Edit3 className="w-3.5 h-3.5" aria-hidden="true" />
                    </button>
                    <ConfirmButton
                      disabled={!canManage}
                      onConfirm={() => void handleDeleteConn(c)}
                      ariaLabel={`Delete ${c.name}`}
                      title={`Delete ${c.name}`}
                      className="p-1.5 rounded border border-rose-200 dark:border-rose-900 text-rose-600 dark:text-rose-400 hover:bg-rose-50 dark:hover:bg-rose-950/40 disabled:opacity-40 cursor-pointer"
                    />
                  </div>
                </div>
              ))}
            </div>
          )}
        </section>
      )}
        </div>
      )}

      {sectionTab === 'telemetry' && (
        <div
          role="tabpanel"
          id="proxmox-panel-telemetry"
          aria-labelledby="proxmox-tab-telemetry"
        >
          <ProxmoxTelemetryTab token={token ?? null} dark={resolvedDark} />
        </div>
      )}

      {sectionTab === 'analytics' && (
        <div
          role="tabpanel"
          id="proxmox-panel-analytics"
          aria-labelledby="proxmox-tab-analytics"
        >
          <ProxmoxAnalyticsTab token={token ?? null} dark={resolvedDark} />
        </div>
      )}

      {modalOpen && (
        <div
          className="fixed inset-0 z-50 flex items-center justify-center p-4 bg-slate-950/60 backdrop-blur-xs"
          role="dialog"
          aria-modal="true"
          aria-labelledby="proxmox-conn-title"
          onClick={() => setModalOpen(false)}
        >
          <div
            className="w-full max-w-md max-h-[90dvh] overflow-y-auto rounded-xl border border-slate-200 dark:border-slate-800 bg-white dark:bg-[#121922] p-5 shadow-xl space-y-4"
            onClick={(e) => e.stopPropagation()}
          >
            <div className="flex items-center justify-between">
              <h2 id="proxmox-conn-title" className="text-sm font-semibold text-slate-900 dark:text-slate-100">
                {editingConn ? `Edit Proxmox — ${editingConn.name}` : 'Configure Proxmox Connection'}
              </h2>
              <button type="button" onClick={() => setModalOpen(false)} className="text-xs text-slate-500 hover:text-slate-800 dark:hover:text-slate-200 cursor-pointer">
                Close
              </button>
            </div>
            <p className="text-[11px] text-slate-500 dark:text-slate-400">
              Plaintext passwords or API token values are never stored. Reference an external secret key only (e.g. <span className="font-mono">env:PVE_API_TOKEN</span>).
            </p>
            <form onSubmit={handleSaveConnection} className="space-y-3">
              <div>
                <label htmlFor="pve-conn-name" className="block text-[11px] font-semibold uppercase text-slate-600 dark:text-slate-400 mb-1">Profile Name</label>
                <input id="pve-conn-name" required value={connName} onChange={(e) => setConnName(e.target.value)} className={inputClass} />
              </div>
              <div>
                <label htmlFor="pve-conn-url" className="block text-[11px] font-semibold uppercase text-slate-600 dark:text-slate-400 mb-1">Proxmox API URL</label>
                <input id="pve-conn-url" required type="url" value={endpointUrl} onChange={(e) => setEndpointUrl(e.target.value)} placeholder="https://pve.example.com:8006" className={inputClass} />
              </div>
              <div className="grid grid-cols-1 sm:grid-cols-2 gap-2">
                <div>
                  <label htmlFor="pve-conn-user" className="block text-[11px] font-semibold uppercase text-slate-600 dark:text-slate-400 mb-1">User / Token ID</label>
                  <input id="pve-conn-user" required value={username} onChange={(e) => setUsername(e.target.value)} className={inputClass} />
                </div>
                <div>
                  <label htmlFor="pve-conn-cluster" className="block text-[11px] font-semibold uppercase text-slate-600 dark:text-slate-400 mb-1">Cluster Name</label>
                  <input id="pve-conn-cluster" value={datacenter} onChange={(e) => setDatacenter(e.target.value)} className={inputClass} />
                </div>
              </div>
              <div>
                <label htmlFor="pve-conn-secret" className="block text-[11px] font-semibold uppercase text-slate-600 dark:text-slate-400 mb-1">Secret Reference</label>
                <input id="pve-conn-secret" value={secretRef} onChange={(e) => setSecretRef(e.target.value)} placeholder="env:PVE_API_TOKEN" className={inputClass} />
              </div>
              <label className="flex items-center gap-2 text-xs text-slate-700 dark:text-slate-300">
                <input type="checkbox" checked={verifyTls} onChange={(e) => setVerifyTls(e.target.checked)} />
                Verify TLS certificate
              </label>
              {formError && (
                <div className="text-xs text-rose-600 dark:text-rose-400 bg-rose-50 dark:bg-rose-950/30 border border-rose-200 dark:border-rose-800 rounded-lg px-3 py-2">
                  {formError}
                </div>
              )}
              <div className="flex justify-end gap-2 pt-1">
                <button type="button" onClick={() => setModalOpen(false)} className="px-3 py-1.5 text-xs rounded-lg border border-slate-300 dark:border-slate-700 cursor-pointer">
                  Cancel
                </button>
                <button type="submit" disabled={saving} className="inline-flex items-center gap-1 px-3 py-1.5 text-xs font-semibold rounded-lg bg-blue-600 hover:bg-blue-700 text-white disabled:opacity-45 cursor-pointer">
                  <Plus className="w-3.5 h-3.5" aria-hidden="true" />
                  {saving ? 'Saving…' : editingConn ? 'Update Profile' : 'Save Profile'}
                </button>
              </div>
            </form>
          </div>
        </div>
      )}
    </div>
  );
}
