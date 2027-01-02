import { useEffect, useState, type FormEvent } from 'react';
import { Activity, ArrowLeftRight, CheckCircle2, Cloud, Plus, Server, TrendingUp } from 'lucide-react';
import type { ClusterOverview, MigrationPlan, Role } from '../types/sparkve';
import { hasPermission } from '../utils/sparkve';
import { handleTabListKeyDown } from '../utils/tabKeyboard';
import { MigrationAnalyticsTab } from './ops-analytics/migration/MigrationAnalyticsTab';
import { MigrationTelemetryTab } from './ops-analytics/migration/MigrationTelemetryTab';
import { RibbonBanner, RibbonKpiCard } from './RibbonKpiCard';
import { ConfirmButton } from './ConfirmButton';

interface MigrationViewProps {
  data: ClusterOverview;
  role: Role;
  token?: string | null;
  dark?: boolean;
  apiFetch: <T,>(url: string, options?: RequestInit) => Promise<T>;
  onUpdateOverview: (overview: ClusterOverview) => void;
  onNotify: (message: string, kind?: 'ok' | 'err') => void;
}

type MigrationSubTab = 'overview' | 'telemetry' | 'analytics';

export function MigrationView({ data, role, token, dark, apiFetch, onUpdateOverview, onNotify }: MigrationViewProps) {
  const canMigrate = hasPermission(role, 'vm:migrate');
  const [activeTab, setActiveTab] = useState<MigrationSubTab>('overview');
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

  const [sourceType, setSourceType] = useState<'kvm-live' | 'proxmox-vma' | 'vmware-v2v'>('vmware-v2v');
  const [vmName, setVmName] = useState('');
  const [sourceRef, setSourceRef] = useState('');
  const [targetNode, setTargetNode] = useState(data.nodes[0]?.hostname ?? '');
  const [targetStorage, setTargetStorage] = useState(data.storages[0]?.name ?? '');
  const [mode, setMode] = useState<'live-precopy' | 'live-postcopy' | 'offline' | 'import'>('import');
  const [vcpus, setVcpus] = useState(2);
  const [memoryMb, setMemoryMb] = useState(4096);
  const [formError, setFormError] = useState('');
  const [submitting, setSubmitting] = useState(false);
  const matchedDestNode = data.nodes.find((n) => n.hostname === targetNode || n.id === targetNode) ?? data.nodes[0];
  const initialDestFreeGb = matchedDestNode && matchedDestNode.memoryTotalGb > 0
    ? Math.max(0, Math.round(matchedDestNode.memoryTotalGb - matchedDestNode.memoryUsedGb))
    : 0;
  const [destFreeMemoryGb, setDestFreeMemoryGb] = useState<number>(initialDestFreeGb);
  const [preflight, setPreflight] = useState<{ tlsUri: string; preflight: { allowed: boolean; transferMode: string; blockers: string[] } } | null>(null);

  const handleTargetNodeChange = (nextNode: string) => {
    setTargetNode(nextNode);
    const found = data.nodes.find((n) => n.hostname === nextNode || n.id === nextNode);
    if (found && found.memoryTotalGb > 0) {
      setDestFreeMemoryGb(Math.max(0, Math.round(found.memoryTotalGb - found.memoryUsedGb)));
    }
  };

  const handlePreflight = async () => {
    setFormError('');
    try {
      const destNodeObj = data.nodes.find((n) => n.hostname === targetNode.trim() || n.id === targetNode.trim());
      const res = await apiFetch<{ tlsUri: string; preflight: { allowed: boolean; transferMode: string; blockers: string[] } }>(
        '/api/cluster/migrate/preflight',
        {
          method: 'POST',
          body: JSON.stringify({
            vmName: vmName.trim() || 'candidate-vm',
            sourceNode: data.nodes[0]?.hostname ?? 'node-1',
            destNode: targetNode.trim() || data.nodes[1]?.hostname || 'node-2',
            vcpus: Number(vcpus),
            memoryGb: Math.max(1, Math.round(Number(memoryMb) / 1024)),
            destFreeMemoryGb: Math.max(0, Number(destFreeMemoryGb)),
            destCpuCores: destNodeObj?.cpuCores ?? data.nodes[0]?.cpuCores ?? 0,
            sharedStorage: false,
          }),
        },
      );
      setPreflight(res);
    } catch (err) {
      setFormError(err instanceof Error ? err.message : 'Preflight check failed.');
    }
  };

  const handleQueuePlan = async (e: FormEvent) => {
    e.preventDefault();
    setFormError('');
    setSubmitting(true);
    try {
      const res = await apiFetch<{ plan: MigrationPlan; overview: ClusterOverview }>('/api/migrations', {
        method: 'POST',
        body: JSON.stringify({
          sourceType,
          vmName: vmName.trim(),
          sourceRef: sourceRef.trim(),
          targetNode: targetNode.trim(),
          targetStorage: targetStorage.trim(),
          mode,
          vcpus: Number(vcpus),
          memoryMb: Number(memoryMb),
        }),
      });
      onUpdateOverview(res.overview);
      setVmName('');
      setSourceRef('');
      onNotify(`Queued migration plan "${res.plan.vmName}"`);
    } catch (err) {
      setFormError(err instanceof Error ? err.message : 'Unable to queue migration plan.');
    } finally {
      setSubmitting(false);
    }
  };

  const handleDelete = async (plan: MigrationPlan) => {
    try {
      const res = await apiFetch<{ overview: ClusterOverview }>(
        `/api/migrations/${encodeURIComponent(plan.id)}`,
        { method: 'DELETE' },
      );
      onUpdateOverview(res.overview);
      onNotify(`Removed migration plan "${plan.vmName}"`);
    } catch (err) {
      onNotify(err instanceof Error ? err.message : 'Delete failed', 'err');
    }
  };

  const inputClass =
    'w-full px-3 py-2 text-xs rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016] text-slate-900 dark:text-slate-100 focus:outline-none focus:ring-2 focus:ring-blue-500/40';
  const labelClass = 'block text-[11px] font-semibold uppercase tracking-wide text-slate-500 dark:text-slate-400 mb-1';

  return (
    <div className="space-y-5">
      <RibbonBanner
        title="Migration Center"
        subtitle="Stage cross-hypervisor VM migration and import plans (KVM live, Proxmox VMA, VMware virt-v2v). Execution requires native host daemons."
        ribbon="MIGRATE"
        tone="amber"
        icon={<ArrowLeftRight className="w-5 h-5" />}
      />

      <div
        role="tablist"
        aria-label="Migration Center sections"
        onKeyDown={(e) => handleTabListKeyDown(e, ['overview', 'telemetry', 'analytics'] as const, activeTab, setActiveTab)}
        className="flex flex-wrap items-center gap-1.5"
      >
        {(
          [
            { id: 'overview', label: 'Overview / Plans', icon: ArrowLeftRight },
            { id: 'telemetry', label: 'Telemetry', icon: Activity },
            { id: 'analytics', label: 'Analytics', icon: TrendingUp },
          ] as const
        ).map(({ id, label, icon: TabIcon }) => {
          const active = activeTab === id;
          return (
            <button
              key={id}
              type="button"
              role="tab"
              id={`migration-tab-${id}`}
              aria-selected={active}
              aria-controls={`migration-panel-${id}`}
              tabIndex={active ? 0 : -1}
              onClick={() => setActiveTab(id)}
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

      {activeTab === 'overview' && (
        <div
          role="tabpanel"
          id="migration-panel-overview"
          aria-labelledby="migration-tab-overview"
          className="space-y-5"
        >
      <div className="grid grid-cols-1 sm:grid-cols-2 xl:grid-cols-4 gap-4">
        <RibbonKpiCard label="QUEUED PLANS" value={data.migrationPlans.length} subtext="Persisted staging queue" ribbon="QUEUE" tone="amber" icon={<ArrowLeftRight className="w-4 h-4" />} />
        <RibbonKpiCard label="VMWARE V2V" value={data.migrationPlans.filter((m) => m.sourceType === 'vmware-v2v').length} subtext="vCenter conversion jobs" ribbon="V2V" tone="blue" icon={<Cloud className="w-4 h-4" />} />
        <RibbonKpiCard label="PROXMOX VMA" value={data.migrationPlans.filter((m) => m.sourceType === 'proxmox-vma').length} subtext="vzdump archive imports" ribbon="VMA" tone="violet" icon={<Server className="w-4 h-4" />} />
        <RibbonKpiCard label="RUNTIME" value={data.hypervisorAvailable ? 'Ready' : 'Offline'} subtext={data.hypervisorAvailable ? 'Hypervisor available' : 'Metadata planning only'} ribbon={data.hypervisorAvailable ? 'OK' : 'PLAN'} tone={data.hypervisorAvailable ? 'emerald' : 'slate'} icon={<CheckCircle2 className="w-4 h-4" />} />
      </div>

      <div className="grid grid-cols-1 xl:grid-cols-12 gap-5">
        <section className="xl:col-span-4 rounded-xl border border-slate-200 dark:border-slate-800 bg-white dark:bg-[#121922] p-5">
          <h2 className="text-sm font-semibold text-slate-900 dark:text-slate-100 mb-3">Stage Migration Plan</h2>
          <form onSubmit={handleQueuePlan} className="space-y-3">
            <div>
              <label className={labelClass} htmlFor="mig-src-type">Source Type</label>
              <select
                id="mig-src-type"
                value={sourceType}
                onChange={(e) => setSourceType(e.target.value as 'kvm-live' | 'proxmox-vma' | 'vmware-v2v')}
                className={inputClass}
              >
                <option value="vmware-v2v">VMware vSphere (virt-v2v)</option>
                <option value="proxmox-vma">Proxmox VE (VMA Backup)</option>
                <option value="kvm-live">KVM Live Migration</option>
              </select>
            </div>
            <div>
              <label className={labelClass} htmlFor="mig-vm">Target VM Name</label>
              <input id="mig-vm" required value={vmName} onChange={(e) => setVmName(e.target.value)} placeholder="app-migrated-01" className={inputClass} />
            </div>
            <div>
              <label className={labelClass} htmlFor="mig-ref">Source Reference</label>
              <input id="mig-ref" required value={sourceRef} onChange={(e) => setSourceRef(e.target.value)} placeholder="vcenter://DC1/app-01 or vzdump-100.vma.zst" className={inputClass} />
            </div>
            <div className="grid grid-cols-1 sm:grid-cols-2 gap-2">
              <div>
                <label className={labelClass} htmlFor="mig-node">Target Node</label>
                <input id="mig-node" required value={targetNode} onChange={(e) => handleTargetNodeChange(e.target.value)} className={inputClass} />
              </div>
              <div>
                <label className={labelClass} htmlFor="mig-store">Target Storage</label>
                <input id="mig-store" required value={targetStorage} onChange={(e) => setTargetStorage(e.target.value)} className={inputClass} />
              </div>
            </div>
            <div className="grid grid-cols-1 sm:grid-cols-3 gap-2">
              <div>
                <label className={labelClass} htmlFor="mig-mode">Mode</label>
                <select id="mig-mode" value={mode} onChange={(e) => setMode(e.target.value as typeof mode)} className={inputClass}>
                  <option value="import">Import</option>
                  <option value="live-precopy">Live Pre</option>
                  <option value="live-postcopy">Live Post</option>
                  <option value="offline">Offline</option>
                </select>
              </div>
              <div>
                <label className={labelClass} htmlFor="mig-cpu">vCPUs</label>
                <input id="mig-cpu" type="number" min={1} max={128} value={vcpus} onChange={(e) => setVcpus(Number(e.target.value))} className={inputClass} />
              </div>
              <div>
                <label className={labelClass} htmlFor="mig-ram">RAM MiB</label>
                <input id="mig-ram" type="number" min={256} max={1048576} value={memoryMb} onChange={(e) => setMemoryMb(Number(e.target.value))} className={inputClass} />
              </div>
            </div>
            {formError && (
              <div className="text-xs text-rose-600 dark:text-rose-400 bg-rose-50 dark:bg-rose-950/30 border border-rose-200 dark:border-rose-800 rounded-lg px-3 py-2">
                {formError}
              </div>
            )}
            <button
              type="submit"
              disabled={!canMigrate || submitting}
              className="w-full inline-flex items-center justify-center gap-1.5 px-4 py-2 text-xs font-semibold rounded-lg bg-blue-600 hover:bg-blue-700 text-white disabled:opacity-45 cursor-pointer"
            >
              <Plus className="w-3.5 h-3.5" aria-hidden="true" />
              {submitting ? 'Staging…' : 'Queue Migration Plan'}
            </button>
          </form>
        </section>

        <section className="xl:col-span-8 rounded-xl border border-slate-200 dark:border-slate-800 bg-white dark:bg-[#121922] p-5 min-w-0">
          <h2 className="text-sm font-semibold text-slate-900 dark:text-slate-100 mb-3">Migration Staging Queue</h2>
          {data.migrationPlans.length === 0 ? (
            <div className="rounded-lg border border-dashed border-slate-300 dark:border-slate-700 px-6 py-12 text-center">
              <ArrowLeftRight className="w-8 h-8 mx-auto text-slate-400 dark:text-slate-600 mb-2" aria-hidden="true" />
              <div className="text-sm font-medium text-slate-700 dark:text-slate-300">No migration plans queued</div>
              <p className="text-xs text-slate-500 dark:text-slate-400 mt-1">Stage a VMware, Proxmox VMA, or live KVM migration plan to track sizing and targets.</p>
            </div>
          ) : (
            <div className="overflow-x-auto">
              <table className="w-full min-w-[600px] text-left text-xs">
                <thead>
                  <tr className="border-b border-slate-200 dark:border-slate-800 text-[11px] uppercase tracking-wide text-slate-500 dark:text-slate-400">
                    <th scope="col" className="py-2 pr-3">VM Name</th>
                    <th scope="col" className="py-2 px-3">Source</th>
                    <th scope="col" className="py-2 px-3">Target</th>
                    <th scope="col" className="py-2 px-3">Sizing</th>
                    <th scope="col" className="py-2 px-3">Status</th>
                    <th scope="col" className="py-2 pl-3 text-right">Ops</th>
                  </tr>
                </thead>
                <tbody className="divide-y divide-slate-100 dark:divide-slate-800/80">
                  {data.migrationPlans.map((m) => (
                    <tr key={m.id}>
                      <td className="py-2.5 pr-3 font-semibold text-slate-900 dark:text-slate-100">{m.vmName}</td>
                      <td className="py-2.5 px-3 font-mono text-[11px] text-slate-600 dark:text-slate-400">
                        <div className="uppercase text-[10px] text-slate-500">{m.sourceType}</div>
                        <div className="truncate max-w-[180px]">{m.sourceRef}</div>
                      </td>
                      <td className="py-2.5 px-3 font-mono text-[11px]">{m.targetNode} / {m.targetStorage}</td>
                      <td className="py-2.5 px-3 font-mono tabular-nums text-[11px]">{m.vcpus} vCPU · {m.memoryMb} MiB</td>
                      <td className="py-2.5 px-3">
                        <span className="px-2 py-0.5 rounded font-mono text-[10px] uppercase bg-amber-100 text-amber-800 dark:bg-amber-500/15 dark:text-amber-300">
                          {m.status}
                        </span>
                      </td>
                      <td className="py-2.5 pl-3 text-right">
                        <ConfirmButton
                          disabled={!canMigrate}
                          onConfirm={() => void handleDelete(m)}
                          ariaLabel={`Delete ${m.vmName}`}
                          title={`Delete ${m.vmName}`}
                          className="p-1.5 rounded border border-rose-200 dark:border-rose-900 text-rose-600 dark:text-rose-400 hover:bg-rose-50 dark:hover:bg-rose-950/40 disabled:opacity-40 cursor-pointer"
                        />
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </section>
      </div>
      <section className="rounded-xl border border-slate-200 dark:border-slate-800 bg-white dark:bg-[#121922] p-5 flex flex-wrap items-end justify-between gap-3">
        <div className="space-y-1 flex-1 min-w-[260px]">
          <h2 className="text-sm font-semibold text-slate-900 dark:text-slate-100">Live TLS Migration Preflight Check</h2>
          <p className="text-xs text-slate-600 dark:text-slate-400">
            Validates CPU/memory/PCI compatibility and generates an encrypted <span className="font-mono">qemu+tls://</span> URI (plaintext <span className="font-mono">tcp://</span> forbidden).
          </p>
          {preflight && (
            <p className={`text-xs font-mono ${preflight.preflight.allowed ? 'text-emerald-600 dark:text-emerald-400' : 'text-rose-600 dark:text-rose-400'}`}>
              {preflight.preflight.allowed ? 'ALLOWED' : 'BLOCKED'} · {preflight.preflight.transferMode} · {preflight.tlsUri}
              {preflight.preflight.blockers.length > 0 ? ` (${preflight.preflight.blockers.join('; ')})` : ''}
            </p>
          )}
        </div>
        <div className="flex flex-wrap items-end gap-2">
          <div className="w-36">
            <label className={labelClass} htmlFor="mig-dest-free-mem">Dest Free RAM (GiB)</label>
            <input
              id="mig-dest-free-mem"
              type="number"
              min={0}
              max={65536}
              value={destFreeMemoryGb}
              onChange={(e) => setDestFreeMemoryGb(Number(e.target.value))}
              className={inputClass}
            />
          </div>
          <button
            type="button"
            disabled={!canMigrate}
            onClick={() => void handlePreflight()}
            className="px-3 py-2 text-xs font-medium rounded-lg border border-blue-600 text-blue-600 dark:text-blue-400 hover:bg-blue-50 dark:hover:bg-blue-500/10 disabled:opacity-40 cursor-pointer whitespace-nowrap"
          >
            Run TLS Preflight
          </button>
        </div>
      </section>
        </div>
      )}

      {activeTab === 'telemetry' && (
        <div
          role="tabpanel"
          id="migration-panel-telemetry"
          aria-labelledby="migration-tab-telemetry"
        >
          <MigrationTelemetryTab token={token ?? null} dark={resolvedDark} />
        </div>
      )}

      {activeTab === 'analytics' && (
        <div
          role="tabpanel"
          id="migration-panel-analytics"
          aria-labelledby="migration-tab-analytics"
        >
          <MigrationAnalyticsTab token={token ?? null} dark={resolvedDark} />
        </div>
      )}
    </div>
  );
}
