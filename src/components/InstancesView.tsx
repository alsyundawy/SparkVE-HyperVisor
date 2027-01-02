import { useState, useEffect, useRef, type FormEvent } from 'react';
import {
  Play,
  Square,
  RotateCw,
  ArrowRightLeft,
  Terminal,
  Camera,
  Search,
  X,
  Info,
  History,
  Save,
  FileDown,
  Server,
  PlayCircle,
  StopCircle,
  PauseCircle,
} from 'lucide-react';
import type { ClusterNode, NetworkBridge, Role, VMInstance } from '../types/sparkve';
import { filterInstances, formatUptime, hasPermission } from '../utils/sparkve';
import { exportTableToPdf } from '../utils/pdfExport';
import { RibbonKpiCard } from './RibbonKpiCard';
import { StatusText } from './StatusText';
import { ConfirmButton } from './ConfirmButton';

interface InstancesViewProps {
  instances: VMInstance[];
  nodes: ClusterNode[];
  networks: NetworkBridge[];
  role: Role;
  apiFetch?: <T,>(url: string, options?: RequestInit) => Promise<T>;
  onAction: (vmId: string, action: 'start' | 'stop' | 'reboot' | 'pause' | 'snapshot') => Promise<void>;
  onUpdateVM: (vmId: string, payload: Partial<Pick<VMInstance, 'name' | 'vcpus' | 'memoryGb' | 'diskGb' | 'networkBridge' | 'vlan' | 'haEnabled' | 'tpm2Enabled' | 'description'>>) => Promise<void>;
  onRollbackSnapshot: (vmId: string, snapId: string) => Promise<void>;
  onOpenMigrate: (vm: VMInstance) => void;
  onDelete: (vmId: string) => Promise<void>;
}

export function InstancesView({
  instances,
  nodes,
  networks,
  role,
  apiFetch,
  onAction,
  onUpdateVM,
  onRollbackSnapshot,
  onOpenMigrate,
  onDelete,
}: InstancesViewProps) {
  const [query, setQuery] = useState('');
  const [statusFilter, setStatusFilter] = useState('all');
  const [nodeFilter, setNodeFilter] = useState('all');
  const [consoleVm, setConsoleVm] = useState<VMInstance | null>(null);
  const [detailVmId, setDetailVmId] = useState<string | null>(null);
  const [detailTab, setDetailTab] = useState<'edit' | 'snapshots' | 'json'>('edit');
  const [terminalCmd, setTerminalCmd] = useState('');
  const [terminalLines, setTerminalLines] = useState<Record<string, string[]>>({});

  const [editName, setEditName] = useState('');
  const [editVcpus, setEditVcpus] = useState(2);
  const [editMemory, setEditMemory] = useState(4);
  const [editDisk, setEditDisk] = useState(40);
  const [editBridge, setEditBridge] = useState('vmbr0');
  const [editVlan, setEditVlan] = useState(0);
  const [editHa, setEditHa] = useState(false);
  const [editTpm, setEditTpm] = useState(false);
  const [editDesc, setEditDesc] = useState('');
  const [editErr, setEditErr] = useState('');
  const [hotplugStatus, setHotplugStatus] = useState<{ ok: boolean; message: string } | null>(null);
  const [hotplugLoading, setHotplugLoading] = useState(false);
  const [chainStatus, setChainStatus] = useState<{ ok: boolean; message: string } | null>(null);
  const [chainLoading, setChainLoading] = useState(false);
  const [wsRelayStatus, setWsRelayStatus] = useState<{ ok: boolean; message: string } | null>(null);
  const [wsChecking, setWsChecking] = useState(false);

  const dirtyRef = useRef(false);
  const initializedVmIdRef = useRef<string | null>(null);

  const detailVm = instances.find((v) => v.id === detailVmId) ?? null;

  useEffect(() => {
    if (!detailVmId) {
      initializedVmIdRef.current = null;
      dirtyRef.current = false;
      return;
    }
    if (initializedVmIdRef.current === detailVmId) return;
    if (!detailVm) return;
    initializedVmIdRef.current = detailVmId;
    dirtyRef.current = false;
    setEditName(detailVm.name);
    setEditVcpus(detailVm.vcpus);
    setEditMemory(detailVm.memoryGb);
    setEditDisk(detailVm.diskGb);
    setEditBridge(detailVm.networkBridge);
    setEditVlan(detailVm.vlan);
    setEditHa(detailVm.haEnabled);
    setEditTpm(detailVm.tpm2Enabled);
    setEditDesc(detailVm.description);
    setEditErr('');
    setHotplugStatus(null);
    setChainStatus(null);
  }, [detailVmId, detailVm]);

  const handleValidateHotplug = async () => {
    if (!apiFetch || !detailVm) return;
    setHotplugLoading(true);
    setHotplugStatus(null);
    try {
      const res = await apiFetch<{ valid: boolean; executed: boolean }>('/api/instances/hotplug/validate', {
        method: 'POST',
        body: JSON.stringify({
          currentVcpus: detailVm.vcpus,
          maxVcpus: Math.max(detailVm.vcpus, 128),
          targetVcpus: Number(editVcpus),
          currentMemGb: detailVm.memoryGb,
          maxMemGb: Math.max(detailVm.memoryGb, 1024),
          targetMemGb: Number(editMemory),
        }),
      });
      setHotplugStatus({
        ok: res.valid,
        message: `Hotplug bounds valid (executed: ${String(res.executed)}).`,
      });
    } catch (err) {
      setHotplugStatus({
        ok: false,
        message: err instanceof Error ? err.message : 'Hotplug validation failed.',
      });
    } finally {
      setHotplugLoading(false);
    }
  };

  const handleValidateSnapshotChain = async (deleteTarget?: string, mergeChildren?: boolean) => {
    if (!apiFetch || !detailVm) return;
    setChainLoading(true);
    setChainStatus(null);
    try {
      const snaps = detailVm.snapshots ?? [];
      const chainNodes = snaps.map((snap, idx) => ({
        id: snap.id,
        ...(idx > 0 ? { parentId: snaps[idx - 1].id } : {}),
      }));
      const res = await apiFetch<{ valid: boolean }>('/api/instances/snapshots/validate-chain', {
        method: 'POST',
        body: JSON.stringify({
          nodes: chainNodes,
          ...(deleteTarget ? { deleteTarget, mergeChildren: Boolean(mergeChildren) } : {}),
        }),
      });
      setChainStatus({
        ok: res.valid,
        message: deleteTarget
          ? `Safe to delete snapshot "${deleteTarget}" (merge=${String(Boolean(mergeChildren))}).`
          : `Snapshot chain intact (${chainNodes.length} checkpoint(s)).`,
      });
    } catch (err) {
      setChainStatus({
        ok: false,
        message: err instanceof Error ? err.message : 'Snapshot chain validation failed.',
      });
    } finally {
      setChainLoading(false);
    }
  };

  const handleCheckConsoleRelay = async (vm: VMInstance) => {
    if (!apiFetch) return;
    setWsChecking(true);
    setWsRelayStatus(null);
    try {
      const tkt = await apiFetch<{ token: string; vmId: string; kind: string; expiresAt: string }>(
        `/api/instances/${encodeURIComponent(vm.id)}/console-ticket`,
        { method: 'POST', body: JSON.stringify({ kind: 'vnc' }) },
      );
      setWsRelayStatus({
        ok: true,
        message: `Ticket issued for GET /api/instances/${encodeURIComponent(vm.id)}/console/ws (kind=${tkt.kind}, expires ${tkt.expiresAt.replace('T', ' ').slice(0, 19)}Z). Single-use relay requires SPARKVE_CONSOLE_TARGET.`,
      });
    } catch (err) {
      setWsRelayStatus({
        ok: false,
        message: `${err instanceof Error ? err.message : 'Console ticket unavailable'} (WS relay: GET /api/instances/${vm.id}/console/ws?ticket=<ticket>)`,
      });
    } finally {
      setWsChecking(false);
    }
  };

  useEffect(() => {
    if (!detailVmId) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') setDetailVmId(null);
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [detailVmId]);

  const canOperate = hasPermission(role, 'vm:operate');
  const canMigrate = hasPermission(role, 'vm:migrate');
  const canDelete = hasPermission(role, 'vm:delete');

  const filtered = filterInstances(instances, query, statusFilter, nodeFilter);

  const runConsoleCommand = async (vm: VMInstance) => {
    const cmd = terminalCmd.trim();
    if (!cmd) return;
    if (cmd === 'clear') {
      setTerminalLines((prev) => ({ ...prev, [vm.id]: [] }));
      setTerminalCmd('');
      return;
    }
    setTerminalCmd('');
    if (!apiFetch) {
      const output =
        'Interactive QMP/QEMU Guest Agent console unavailable: API client not attached.';
      setTerminalLines((prev) => ({
        ...prev,
        [vm.id]: [...(prev[vm.id] ?? []), `${vm.name}> ${cmd}`, output],
      }));
      return;
    }
    try {
      const res = await apiFetch<{ operation?: string; reply?: unknown; output?: string }>(
        `/api/instances/${encodeURIComponent(vm.id)}/qga`,
        {
          method: 'POST',
          body: JSON.stringify({ operation: cmd }),
        },
      );
      const rendered =
        typeof res.output === 'string'
          ? res.output
          : JSON.stringify(res.reply ?? res, null, 2);
      setTerminalLines((prev) => ({
        ...prev,
        [vm.id]: [...(prev[vm.id] ?? []), `${vm.name}> ${cmd}`, rendered],
      }));
    } catch (err) {
      const msg =
        err instanceof Error
          ? err.message
          : 'QEMU Guest Agent console unavailable on this host.';
      setTerminalLines((prev) => ({
        ...prev,
        [vm.id]: [...(prev[vm.id] ?? []), `${vm.name}> ${cmd}`, `[unavailable] ${msg}`],
      }));
    }
  };

  const handleSaveEdit = async (e: FormEvent) => {
    e.preventDefault();
    if (!detailVm) return;
    setEditErr('');
    try {
      await onUpdateVM(detailVm.id, {
        name: editName.trim(),
        vcpus: editVcpus,
        memoryGb: editMemory,
        diskGb: editDisk,
        networkBridge: editBridge,
        vlan: editVlan,
        haEnabled: editHa,
        tpm2Enabled: editTpm,
        description: editDesc.trim(),
      });
      dirtyRef.current = false;
      initializedVmIdRef.current = null;
      setDetailVmId(null);
    } catch (err) {
      setEditErr(err instanceof Error ? err.message : 'Failed to update VM.');
    }
  };

  const runningCount = instances.filter((v) => v.status === 'running').length;
  const stoppedCount = instances.filter((v) => v.status === 'stopped').length;
  const pausedCount = instances.filter((v) => v.status === 'paused').length;

  const handleExportPdf = () => {
    void exportTableToPdf({
      title: 'Virtual Machine Instances',
      subtitle: `${filtered.length} matching workload(s) across ${nodes.length} discovered node(s)`,
      filename: 'sparkve-instances-report.pdf',
      columns: ['VMID', 'Instance', 'Node', 'Status', 'vCPU', 'RAM (GB)', 'Disk (GB)', 'IP Address', 'VLAN', 'Tags'],
      rows: filtered.map((vm) => [
        vm.vmid,
        vm.name,
        vm.nodeId,
        vm.status,
        vm.vcpus,
        vm.memoryGb,
        vm.diskGb,
        vm.ipAddress,
        vm.vlan,
        vm.tags.join(', ') || '—',
      ]),
    });
  };

  return (
    <div className="space-y-5">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h1 className="text-xl font-bold text-slate-900 dark:text-slate-100">
            Virtual Machine Instances
          </h1>
          <p className="text-xs text-slate-500 dark:text-slate-400 mt-0.5">
            {instances.length} total workloads · QEMU/KVM q35 · VirtIO · Cloud-Init · vTPM 2.0
          </p>
        </div>
        <button
          type="button"
          onClick={handleExportPdf}
          className="inline-flex items-center gap-1.5 px-3 py-2 text-xs font-medium rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#121922] text-slate-700 dark:text-slate-200 hover:bg-slate-50 dark:hover:bg-slate-800 whitespace-nowrap"
        >
          <FileDown className="w-3.5 h-3.5" aria-hidden="true" />
          Export PDF
        </button>
      </div>

      <section aria-label="Instance summary KPIs" className="grid grid-cols-1 sm:grid-cols-2 xl:grid-cols-4 gap-4">
        <RibbonKpiCard label="Total VMs" value={instances.length} subtext="Across discovered nodes" ribbon="TOTAL" tone="blue" icon={<Server className="w-4 h-4" />} />
        <RibbonKpiCard label="Running" value={runningCount} subtext="Active powered-on VMs" ribbon="ACTIVE" tone="emerald" icon={<PlayCircle className="w-4 h-4" />} />
        <RibbonKpiCard label="Stopped" value={stoppedCount} subtext="Powered off instances" ribbon="STOPPED" tone="slate" icon={<StopCircle className="w-4 h-4" />} />
        <RibbonKpiCard label="Paused" value={pausedCount} subtext="Suspended execution state" ribbon="PAUSED" tone="amber" icon={<PauseCircle className="w-4 h-4" />} />
      </section>

      <div className="flex flex-wrap items-center gap-3">
        <div className="relative flex-1 min-w-[220px] max-w-md">
          <Search className="w-4 h-4 text-slate-400 absolute left-3 top-1/2 -translate-y-1/2 pointer-events-none" aria-hidden="true" />
          <input
            type="search"
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            placeholder="Search name, VMID, IP, OS…"
            aria-label="Search virtual machines"
            className="w-full pl-9 pr-3 py-2 text-sm rounded-md border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#121922] text-slate-900 dark:text-slate-100"
          />
        </div>

        <div className="flex items-center gap-1 p-1 rounded-md bg-slate-200/70 dark:bg-[#121922] border border-slate-200 dark:border-slate-800" role="group" aria-label="Filter by status">
          {['all', 'running', 'stopped', 'paused'].map((st) => (
            <button
              key={st}
              type="button"
              onClick={() => setStatusFilter(st)}
              className={`px-2.5 py-1 text-xs font-medium rounded transition-colors whitespace-nowrap ${
                statusFilter === st
                  ? 'bg-white dark:bg-slate-800 text-slate-900 dark:text-slate-100 shadow-xs'
                  : 'text-slate-600 dark:text-slate-400 hover:text-slate-900 dark:hover:text-slate-100'
              }`}
            >
              {st.charAt(0).toUpperCase() + st.slice(1)}
            </button>
          ))}
        </div>

        <select
          value={nodeFilter}
          onChange={(e) => setNodeFilter(e.target.value)}
          aria-label="Filter by cluster node"
          className="px-3 py-2 text-xs font-mono rounded-md border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#121922] text-slate-900 dark:text-slate-100"
        >
          <option value="all">All nodes</option>
          {nodes.map((n) => (
            <option key={n.id} value={n.id}>{n.id}</option>
          ))}
        </select>
      </div>

      <section className="bg-white dark:bg-[#121922] border border-slate-200 dark:border-slate-800 rounded-lg overflow-hidden">
        {filtered.length === 0 ? (
          <div className="px-6 py-12 text-center space-y-2">
            <div className="text-sm font-medium text-slate-900 dark:text-slate-100">No virtual machines match your filters</div>
            <p className="text-xs text-slate-500 dark:text-slate-400">Try clearing the search query or switch node/status filters.</p>
            <button
              type="button"
              onClick={() => {
                setQuery('');
                setStatusFilter('all');
                setNodeFilter('all');
              }}
              className="mt-2 px-3 py-1.5 text-xs font-medium rounded-md border border-slate-300 dark:border-slate-700 text-slate-700 dark:text-slate-200"
            >
              Reset filters
            </button>
          </div>
        ) : (
          <div className="overflow-x-auto">
            <table className="w-full min-w-[820px] text-sm">
              <thead>
                <tr className="border-b border-slate-200 dark:border-slate-800 text-xs text-slate-500 dark:text-slate-400 bg-slate-50/70 dark:bg-[#0E141C]">
                  <th className="text-left font-medium px-5 py-2.5 whitespace-nowrap">Instance</th>
                  <th className="text-left font-medium px-4 py-2.5 whitespace-nowrap">Node</th>
                  <th className="text-left font-medium px-4 py-2.5 whitespace-nowrap">Status</th>
                  <th className="text-right font-medium px-4 py-2.5 whitespace-nowrap">Specs</th>
                  <th className="text-right font-medium px-4 py-2.5 whitespace-nowrap">CPU / RAM</th>
                  <th className="text-left font-medium px-4 py-2.5 whitespace-nowrap">Network</th>
                  <th className="text-right font-medium px-5 py-2.5 whitespace-nowrap">Controls</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-slate-200 dark:divide-slate-800/80">
                {filtered.map((vm) => (
                  <tr key={vm.id} className="hover:bg-slate-50 dark:hover:bg-slate-800/35">
                    <td className="px-5 py-3 whitespace-nowrap">
                      <button
                        type="button"
                        onClick={() => {
                          setDetailVmId(vm.id);
                          setDetailTab('edit');
                        }}
                        className="text-left group"
                      >
                        <div className="font-medium text-slate-900 dark:text-slate-100 group-hover:text-blue-600 dark:group-hover:text-blue-400">{vm.name}</div>
                        <div className="text-xs font-mono text-slate-500 dark:text-slate-400">
                          {vm.vmid} · {vm.osType} · {vm.diskFormat.toUpperCase()}
                          {vm.tpm2Enabled ? ' · TPM2' : ''}
                          {vm.haEnabled ? ' · HA' : ''}
                        </div>
                      </button>
                    </td>
                    <td className="px-4 py-3 font-mono text-xs text-slate-700 dark:text-slate-300 whitespace-nowrap">
                      {vm.nodeId}
                    </td>
                    <td className="px-4 py-3">
                      <StatusText status={vm.status} />
                      <div className="text-[11px] font-mono text-slate-500 dark:text-slate-400 mt-0.5 tabular-nums">
                        {vm.status === 'running' ? formatUptime(vm.uptimeSeconds) : '—'}
                      </div>
                    </td>
                    <td className="px-4 py-3 text-right font-mono text-xs tabular-nums text-slate-700 dark:text-slate-300 whitespace-nowrap">
                      {vm.vcpus}c · {vm.memoryGb}G · {vm.diskGb}G
                    </td>
                    <td className="px-4 py-3 text-right font-mono text-xs tabular-nums text-slate-900 dark:text-slate-100 whitespace-nowrap">
                      {vm.cpuUsagePct.toFixed(1)}% / {vm.memoryUsedGb.toFixed(1)}G
                    </td>
                    <td className="px-4 py-3 font-mono text-xs text-slate-600 dark:text-slate-400 whitespace-nowrap">
                      <div>{vm.ipAddress}</div>
                      <div className="text-[11px]">{vm.networkBridge} · VLAN {vm.vlan}</div>
                    </td>
                    <td className="px-5 py-3">
                      <div className="flex items-center justify-end gap-1">
                        <button
                          type="button"
                          aria-label={`Details ${vm.name}`}
                          title="Inspect / Edit VM"
                          onClick={() => {
                            setDetailVmId(vm.id);
                            setDetailTab('edit');
                          }}
                          className="p-1.5 rounded hover:bg-slate-200 dark:hover:bg-slate-700 text-slate-600 dark:text-slate-300"
                        >
                          <Info className="w-3.5 h-3.5" />
                        </button>
                        {vm.status !== 'running' ? (
                          <button
                            type="button"
                            disabled={!canOperate}
                            aria-label={`Start ${vm.name}`}
                            title="Start VM"
                            onClick={() => onAction(vm.id, 'start')}
                            className="p-1.5 rounded hover:bg-slate-200 dark:hover:bg-slate-700 text-emerald-600 dark:text-emerald-400 disabled:opacity-35"
                          >
                            <Play className="w-3.5 h-3.5" />
                          </button>
                        ) : (
                          <>
                            <button
                              type="button"
                              disabled={!canOperate}
                              aria-label={`Stop ${vm.name}`}
                              title="Stop VM"
                              onClick={() => onAction(vm.id, 'stop')}
                              className="p-1.5 rounded hover:bg-slate-200 dark:hover:bg-slate-700 text-amber-600 dark:text-amber-400 disabled:opacity-35"
                            >
                              <Square className="w-3.5 h-3.5" />
                            </button>
                            <button
                              type="button"
                              disabled={!canOperate}
                              aria-label={`Reboot ${vm.name}`}
                              title="Reboot VM"
                              onClick={() => onAction(vm.id, 'reboot')}
                              className="p-1.5 rounded hover:bg-slate-200 dark:hover:bg-slate-700 text-slate-600 dark:text-slate-300 disabled:opacity-35"
                            >
                              <RotateCw className="w-3.5 h-3.5" />
                            </button>
                          </>
                        )}
                        <button
                          type="button"
                          disabled={!canOperate}
                          aria-label={`Snapshot ${vm.name}`}
                          title="Take Snapshot"
                          onClick={() => onAction(vm.id, 'snapshot')}
                          className="p-1.5 rounded hover:bg-slate-200 dark:hover:bg-slate-700 text-slate-600 dark:text-slate-300 disabled:opacity-35"
                        >
                          <Camera className="w-3.5 h-3.5" />
                        </button>
                        <button
                          type="button"
                          disabled={!canMigrate}
                          aria-label={`Migrate ${vm.name}`}
                          title="Migrate Node / RBD"
                          onClick={() => onOpenMigrate(vm)}
                          className="p-1.5 rounded hover:bg-slate-200 dark:hover:bg-slate-700 text-blue-600 dark:text-blue-400 disabled:opacity-35"
                        >
                          <ArrowRightLeft className="w-3.5 h-3.5" />
                        </button>
                        <button
                          type="button"
                          aria-label={`Console ${vm.name}`}
                          title="Open Serial/noVNC Console"
                          onClick={() => setConsoleVm(vm)}
                          className="p-1.5 rounded hover:bg-slate-200 dark:hover:bg-slate-700 text-slate-700 dark:text-slate-200"
                        >
                          <Terminal className="w-3.5 h-3.5" />
                        </button>
                        <ConfirmButton
                          disabled={!canDelete}
                          ariaLabel={`Delete ${vm.name}`}
                          title={canDelete ? 'Delete VM' : 'Requires ClusterAdmin or SuperAdmin'}
                          onConfirm={() => onDelete(vm.id)}
                        />
                      </div>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </section>

      {consoleVm && (
        <section
          aria-label={`Console for ${consoleVm.name}`}
          className="rounded-lg bg-[#0A0F14] border border-slate-800 text-slate-200 overflow-hidden"
        >
          <div className="px-4 py-2.5 bg-[#121922] border-b border-slate-800 flex items-center justify-between gap-2 text-xs">
            <div className="font-mono min-w-0 truncate">
              noVNC / Serial Console — <span className="text-slate-100 font-semibold">{consoleVm.name}</span> ({consoleVm.nodeId} · {consoleVm.ipAddress})
            </div>
            <button
              type="button"
              onClick={() => setConsoleVm(null)}
              aria-label="Close console"
              className="p-1 text-slate-400 hover:text-white"
            >
              <X className="w-4 h-4" />
            </button>
          </div>
          <div className="p-4 font-mono text-xs space-y-1 max-h-56 overflow-y-auto">
            <div className="text-amber-300">
              Live QEMU Guest Agent / QMP serial console requires <span className="font-semibold">sparkved</span> attached to KVM/libvirt on {consoleVm.name}. WebSocket relay endpoint: <span className="font-mono text-slate-200">GET /api/instances/{consoleVm.id}/console/ws?ticket=&lt;single-use&gt;</span>.
            </div>
            {apiFetch && (
              <div className="flex flex-wrap items-center gap-2 pt-1">
                <button
                  type="button"
                  disabled={!canOperate || wsChecking}
                  onClick={() => void handleCheckConsoleRelay(consoleVm)}
                  className="px-2.5 py-1 text-[11px] font-medium rounded border border-blue-500/70 text-blue-300 hover:bg-blue-500/15 disabled:opacity-45 cursor-pointer"
                >
                  {wsChecking ? 'Checking Relay…' : 'Issue Ticket & Check WS Relay'}
                </button>
                {wsRelayStatus && (
                  <span role="status" className={wsRelayStatus.ok ? 'text-emerald-300' : 'text-rose-300'}>
                    {wsRelayStatus.message}
                  </span>
                )}
              </div>
            )}
            {(terminalLines[consoleVm.id] ?? []).map((line, i) => (
              <div key={i} className={line.startsWith(`${consoleVm.name}>`) ? 'text-blue-400' : 'text-amber-200/90'}>
                {line}
              </div>
            ))}
          </div>
          <form
            onSubmit={(e) => {
              e.preventDefault();
              runConsoleCommand(consoleVm);
            }}
            className="flex items-center gap-2 px-4 py-2.5 border-t border-slate-800 bg-[#0E141C]"
          >
            <span className="font-mono text-xs text-amber-400 shrink-0">{consoleVm.name}&gt;</span>
            <input
              type="text"
              value={terminalCmd}
              onChange={(e) => setTerminalCmd(e.target.value)}
              placeholder="Unavailable until KVM daemon connected"
              aria-label="Console command"
              className="flex-1 bg-transparent font-mono text-xs text-slate-100 rounded-sm focus:outline-none focus-visible:ring-2 focus-visible:ring-blue-500"
            />
            <button
              type="submit"
              className="px-2.5 py-1 text-xs font-medium rounded bg-slate-800 hover:bg-slate-700 text-slate-100"
            >
              Run
            </button>
          </form>
        </section>
      )}

      {detailVm && (
        <div
          className="fixed inset-0 z-50 flex items-center justify-center bg-slate-950/65 p-4"
          role="dialog"
          aria-modal="true"
          aria-labelledby="vm-detail-title"
          onClick={() => setDetailVmId(null)}
        >
          <div
            className="w-full max-w-2xl max-h-[90vh] flex flex-col rounded-lg bg-white dark:bg-[#121922] border border-slate-200 dark:border-slate-800 shadow-xl overflow-hidden"
            onClick={(e) => e.stopPropagation()}
          >
            <div className="px-6 py-4 flex items-center justify-between border-b border-slate-200 dark:border-slate-800 shrink-0">
              <div className="min-w-0">
                <h2 id="vm-detail-title" className="text-base font-semibold text-slate-900 dark:text-slate-100 truncate">
                  {detailVm.name} <span className="font-mono text-xs text-slate-500 ml-1">VMID {detailVm.vmid}</span>
                </h2>
                <p className="text-xs font-mono text-slate-500 dark:text-slate-400 mt-0.5">
                  {detailVm.nodeId} · {detailVm.osType} · MAC {detailVm.macAddress}
                </p>
              </div>
              <button
                type="button"
                onClick={() => setDetailVmId(null)}
                aria-label="Close VM details"
                className="p-1.5 rounded text-slate-500 hover:bg-slate-100 dark:hover:bg-slate-800"
              >
                <X className="w-4 h-4" />
              </button>
            </div>

            <div className="px-6 pt-3 border-b border-slate-200 dark:border-slate-800 flex gap-4 text-xs shrink-0">
              {([
                ['edit', 'Hardware & Config'],
                ['snapshots', `Snapshots (${detailVm.snapshots?.length ?? 0})`],
                ['json', 'Raw JSON'],
              ] as const).map(([tab, label]) => (
                <button
                  key={tab}
                  type="button"
                  onClick={() => setDetailTab(tab)}
                  className={`pb-2.5 font-medium border-b-2 transition-colors ${
                    detailTab === tab
                      ? 'border-blue-600 text-blue-600 dark:text-blue-400'
                      : 'border-transparent text-slate-500 hover:text-slate-900 dark:hover:text-slate-200'
                  }`}
                >
                  {label}
                </button>
              ))}
            </div>

            <div className="p-6 overflow-y-auto flex-1">
              {detailTab === 'edit' && (
                <form onSubmit={handleSaveEdit} className="space-y-4">
                  {editErr && <p className="text-xs text-rose-600 dark:text-rose-400">{editErr}</p>}
                  <div className="grid grid-cols-2 sm:grid-cols-4 gap-3 text-xs font-mono p-3 rounded-md bg-slate-50 dark:bg-[#0E141C] border border-slate-200 dark:border-slate-800">
                    <div>
                      <div className="text-slate-500">Storage</div>
                      <div className="text-slate-900 dark:text-slate-100 mt-0.5">{detailVm.storagePool}</div>
                    </div>
                    <div>
                      <div className="text-slate-500">Disk Format</div>
                      <div className="text-slate-900 dark:text-slate-100 mt-0.5">{detailVm.diskFormat.toUpperCase()}</div>
                    </div>
                    <div>
                      <div className="text-slate-500">Firmware</div>
                      <div className="text-slate-900 dark:text-slate-100 mt-0.5">{detailVm.uefi ? 'OVMF UEFI' : 'SeaBIOS'}</div>
                    </div>
                    <div>
                      <div className="text-slate-500">IP Address</div>
                      <div className="text-slate-900 dark:text-slate-100 mt-0.5">{detailVm.ipAddress}</div>
                    </div>
                  </div>
                  <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
                    <div>
                      <label htmlFor="edit-vm-name" className="block text-xs font-medium text-slate-700 dark:text-slate-300 mb-1">Hostname</label>
                      <input id="edit-vm-name" type="text" value={editName} onChange={(e) => { dirtyRef.current = true; setEditName(e.target.value); }} className="w-full px-3 py-2 text-sm rounded-md border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016]" />
                    </div>
                    <div>
                      <label htmlFor="edit-vm-bridge" className="block text-xs font-medium text-slate-700 dark:text-slate-300 mb-1">Bridge / VLAN</label>
                      <div className="flex gap-2">
                        <select id="edit-vm-bridge" value={editBridge} onChange={(e) => { dirtyRef.current = true; setEditBridge(e.target.value); }} className="flex-1 px-2.5 py-2 text-sm font-mono rounded-md border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016]">
                          {networks.length === 0 ? (
                            <option value={editBridge}>{editBridge || 'No networks configured'}</option>
                          ) : (
                            networks.map((n) => <option key={n.id} value={n.name}>{n.name}</option>)
                          )}
                        </select>
                        <input type="number" min={0} max={4094} aria-label="VLAN ID" value={editVlan} onChange={(e) => { dirtyRef.current = true; setEditVlan(Number(e.target.value)); }} className="w-20 px-2.5 py-2 text-sm font-mono rounded-md border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016]" />
                      </div>
                    </div>
                  </div>
                  <div className="grid grid-cols-1 sm:grid-cols-3 gap-3">
                    <div>
                      <label htmlFor="edit-vm-vcpus" className="block text-xs font-medium text-slate-700 dark:text-slate-300 mb-1">vCPUs</label>
                      <input id="edit-vm-vcpus" type="number" min={1} max={128} value={editVcpus} onChange={(e) => { dirtyRef.current = true; setEditVcpus(Number(e.target.value)); }} className="w-full px-3 py-2 text-sm font-mono rounded-md border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016]" />
                    </div>
                    <div>
                      <label htmlFor="edit-vm-mem" className="block text-xs font-medium text-slate-700 dark:text-slate-300 mb-1">Memory (GB)</label>
                      <input id="edit-vm-mem" type="number" min={1} max={1024} value={editMemory} onChange={(e) => { dirtyRef.current = true; setEditMemory(Number(e.target.value)); }} className="w-full px-3 py-2 text-sm font-mono rounded-md border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016]" />
                    </div>
                    <div>
                      <label htmlFor="edit-vm-disk" className="block text-xs font-medium text-slate-700 dark:text-slate-300 mb-1">Disk (GB, grow)</label>
                      <input id="edit-vm-disk" type="number" min={detailVm.diskGb} max={16384} value={editDisk} onChange={(e) => { dirtyRef.current = true; setEditDisk(Number(e.target.value)); }} className="w-full px-3 py-2 text-sm font-mono rounded-md border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016]" />
                    </div>
                  </div>
                  <div>
                    <label htmlFor="edit-vm-desc" className="block text-xs font-medium text-slate-700 dark:text-slate-300 mb-1">Description</label>
                    <input id="edit-vm-desc" type="text" value={editDesc} onChange={(e) => { dirtyRef.current = true; setEditDesc(e.target.value); }} className="w-full px-3 py-2 text-sm rounded-md border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016]" />
                  </div>
                  <div className="flex flex-wrap gap-5 text-xs text-slate-700 dark:text-slate-300">
                    <label className="flex items-center gap-2"><input type="checkbox" checked={editHa} onChange={(e) => { dirtyRef.current = true; setEditHa(e.target.checked); }} /> High Availability (HA)</label>
                    <label className="flex items-center gap-2"><input type="checkbox" checked={editTpm} onChange={(e) => { dirtyRef.current = true; setEditTpm(e.target.checked); }} /> vTPM 2.0 emulation</label>
                  </div>
                  {hotplugStatus && (
                    <p role={hotplugStatus.ok ? 'status' : 'alert'} className={`text-xs font-mono ${hotplugStatus.ok ? 'text-emerald-700 dark:text-emerald-300' : 'text-rose-700 dark:text-rose-300'}`}>
                      {hotplugStatus.message}
                    </p>
                  )}
                  <div className="pt-3 border-t border-slate-200 dark:border-slate-800 flex flex-wrap items-center justify-between gap-2">
                    <div>
                      {apiFetch && (
                        <button
                          type="button"
                          disabled={!canOperate || hotplugLoading}
                          onClick={() => void handleValidateHotplug()}
                          className="px-3 py-2 text-xs font-medium rounded-md border border-blue-600 text-blue-700 dark:text-blue-300 hover:bg-blue-50 dark:hover:bg-blue-500/10 disabled:opacity-45 cursor-pointer"
                        >
                          {hotplugLoading ? 'Validating…' : 'Validate Hotplug Bounds'}
                        </button>
                      )}
                    </div>
                    <div className="flex gap-2">
                      <button type="button" onClick={() => setDetailVmId(null)} className="px-3.5 py-2 text-xs font-medium rounded-md border border-slate-300 dark:border-slate-700 cursor-pointer">Close</button>
                      <button type="submit" disabled={!canOperate} className="inline-flex items-center gap-1.5 px-3.5 py-2 text-xs font-medium rounded-md bg-blue-600 text-white hover:bg-blue-700 disabled:opacity-45 cursor-pointer">
                        <Save className="w-3.5 h-3.5" aria-hidden="true" />
                        Save Changes
                      </button>
                    </div>
                  </div>
                </form>
              )}

              {detailTab === 'snapshots' && (
                <div className="space-y-3">
                  <div className="flex flex-wrap items-center justify-between gap-2">
                    <p className="text-xs text-slate-600 dark:text-slate-400">Point-in-time QCOW2 / Ceph-RBD checkpoints for {detailVm.name}.</p>
                    <div className="flex flex-wrap items-center gap-2">
                      {apiFetch && (
                        <button
                          type="button"
                          disabled={chainLoading}
                          onClick={() => void handleValidateSnapshotChain()}
                          className="px-3 py-1.5 text-xs font-medium rounded-md border border-slate-300 dark:border-slate-700 hover:bg-slate-50 dark:hover:bg-slate-800 disabled:opacity-45 cursor-pointer"
                        >
                          {chainLoading ? 'Validating…' : 'Validate Chain'}
                        </button>
                      )}
                      <button
                        type="button"
                        disabled={!canOperate}
                        onClick={() => onAction(detailVm.id, 'snapshot')}
                        className="inline-flex items-center gap-1.5 px-3 py-1.5 text-xs font-medium rounded-md bg-blue-600 text-white disabled:opacity-45 cursor-pointer"
                      >
                        <Camera className="w-3.5 h-3.5" aria-hidden="true" />
                        New Snapshot
                      </button>
                    </div>
                  </div>
                  {chainStatus && (
                    <p role={chainStatus.ok ? 'status' : 'alert'} className={`text-xs font-mono ${chainStatus.ok ? 'text-emerald-700 dark:text-emerald-300' : 'text-rose-700 dark:text-rose-300'}`}>
                      {chainStatus.message}
                    </p>
                  )}
                  {(detailVm.snapshots ?? []).length === 0 ? (
                    <div className="py-8 text-center text-xs text-slate-500 dark:text-slate-400 border border-dashed border-slate-300 dark:border-slate-700 rounded-md">
                      No snapshots recorded yet. Take one above.
                    </div>
                  ) : (
                    <ul className="divide-y divide-slate-200 dark:divide-slate-800 border border-slate-200 dark:border-slate-800 rounded-md">
                      {(detailVm.snapshots ?? []).map((snap) => (
                        <li key={snap.id} className="px-4 py-3 flex items-center justify-between gap-3">
                          <div>
                            <div className="font-mono text-xs font-medium text-slate-900 dark:text-slate-100">{snap.name}</div>
                            <div className="text-[11px] font-mono text-slate-500 dark:text-slate-400 mt-0.5 tabular-nums">
                              {snap.createdAt.replace('T', ' ').slice(0, 19)} UTC · {snap.sizeGb.toFixed(1)} GB · {snap.includeRam ? 'RAM + Disk' : 'Disk only'}
                            </div>
                          </div>
                          <button
                            type="button"
                            disabled={!canOperate}
                            onClick={() => onRollbackSnapshot(detailVm.id, snap.id)}
                            className="inline-flex items-center gap-1.5 px-2.5 py-1.5 text-xs font-medium rounded border border-slate-300 dark:border-slate-700 hover:bg-slate-100 dark:hover:bg-slate-800 disabled:opacity-40 whitespace-nowrap"
                          >
                            <History className="w-3.5 h-3.5" aria-hidden="true" />
                            Rollback
                          </button>
                        </li>
                      ))}
                    </ul>
                  )}
                </div>
              )}

              {detailTab === 'json' && (
                <pre className="p-4 rounded-md bg-slate-950 text-slate-100 font-mono text-xs overflow-x-auto leading-relaxed">
                  {JSON.stringify(detailVm, null, 2)}
                </pre>
              )}
            </div>
          </div>
        </div>
      )}
    </div>
  );
}
