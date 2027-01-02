import { useEffect, useRef, useState, type FormEvent } from 'react';
import {
  CheckCircle2,
  ChevronDown,
  ChevronRight,
  Database,
  HardDrive,
  Play,
  Plus,
  Server,
  ShieldAlert,
  Trash2,
} from 'lucide-react';
import type { CephClusterNodePlan, CephClusterPlan, ClusterOverview, Role } from '../types/sparkve';
import { hasPermission } from '../utils/sparkve';
import { RibbonBanner, RibbonKpiCard } from './RibbonKpiCard';
import { ConfirmButton } from './ConfirmButton';

interface CephManagementViewProps {
  data: ClusterOverview;
  role: Role;
  apiFetch: <T,>(url: string, options?: RequestInit) => Promise<T>;
  onUpdateOverview: (overview: ClusterOverview) => void;
  onNotify: (message: string, kind?: 'ok' | 'err') => void;
}

export function CephManagementView({
  data,
  role,
  apiFetch,
  onUpdateOverview,
  onNotify,
}: CephManagementViewProps) {
  const canManage = hasPermission(role, 'storage:manage');

  const [bootstrapOpen, setBootstrapOpen] = useState(true);
  const [nodeOpsOpen, setNodeOpsOpen] = useState(true);
  const [scrubPool, setScrubPool] = useState('sparkve-rbd');
  const [liveActionOut, setLiveActionOut] = useState('');
  const [runningAction, setRunningAction] = useState(false);
  const [liveCeph, setLiveCeph] = useState<{
    available: boolean;
    health?: string;
    mons?: number;
    osdsUp?: number;
    osdsTotal?: number;
    pgs?: number;
    reason?: string;
  } | null>(null);
  const mountedRef = useRef(true);

  useEffect(() => {
    mountedRef.current = true;
    const ctrl = new AbortController();
    void apiFetch<{ available?: boolean; health?: string; mons?: number; osdsUp?: number; osdsTotal?: number; pgs?: number }>(
      '/api/ceph/status',
      { signal: ctrl.signal },
    )
      .then((res) => {
        if (!mountedRef.current) return;
        setLiveCeph({
          available: Boolean(res.available ?? true),
          health: res.health,
          mons: res.mons,
          osdsUp: res.osdsUp,
          osdsTotal: res.osdsTotal,
          pgs: res.pgs,
        });
      })
      .catch((err) => {
        if (!mountedRef.current || ctrl.signal.aborted) return;
        setLiveCeph({
          available: false,
          reason: err instanceof Error ? err.message : 'Ceph status unavailable (HTTP 503).',
        });
      });
    return () => {
      mountedRef.current = false;
      ctrl.abort();
    };
  }, [apiFetch]);

  const [name, setName] = useState('');
  const [adminNodeIp, setAdminNodeIp] = useState('');
  const [publicNetworkCidr, setPublicNetworkCidr] = useState('');
  const [clusterNetworkCidr, setClusterNetworkCidr] = useState('');
  const [desiredOsds, setDesiredOsds] = useState(3);
  const [poolsInput, setPoolsInput] = useState('');
  const [nodes, setNodes] = useState<CephClusterNodePlan[]>([]);
  const [newNodeHost, setNewNodeHost] = useState('');
  const [newNodeIp, setNewNodeIp] = useState('');
  const [formError, setFormError] = useState('');
  const [submitting, setSubmitting] = useState(false);

  const totalPlannedNodes = data.cephPlans.reduce((sum, p) => sum + p.nodes.length, 0);
  const totalPlannedOsds = data.cephPlans.reduce((sum, p) => sum + p.desiredOsds, 0);
  const totalPlannedPools = data.cephPlans.reduce((sum, p) => sum + p.desiredPools.length, 0);

  const addNodeRow = () => {
    if (!newNodeHost.trim() || !newNodeIp.trim()) return;
    setNodes((prev) => [...prev, { hostname: newNodeHost.trim(), ip: newNodeIp.trim(), admin: false }]);
    setNewNodeHost('');
    setNewNodeIp('');
  };

  const removeNodeRow = (index: number) => {
    setNodes((prev) => prev.filter((_, i) => i !== index));
  };

  const handleSavePlan = async (e: FormEvent) => {
    e.preventDefault();
    setFormError('');
    setSubmitting(true);
    try {
      const desiredPools = poolsInput
        .split(',')
        .map((s) => s.trim())
        .filter(Boolean);
      const res = await apiFetch<{ plan: CephClusterPlan; overview: ClusterOverview }>('/api/ceph/plans', {
        method: 'POST',
        body: JSON.stringify({
          name: name.trim(),
          adminNodeIp: adminNodeIp.trim(),
          publicNetworkCidr: publicNetworkCidr.trim(),
          clusterNetworkCidr: clusterNetworkCidr.trim(),
          nodes,
          desiredOsds: Number(desiredOsds),
          desiredPools,
        }),
      });
      onUpdateOverview(res.overview);
      setName('');
      setNodes((prev) => prev.slice(0, 1));
      onNotify(`Saved Ceph bootstrap plan "${res.plan.name}" (metadata only)`);
    } catch (err) {
      setFormError(err instanceof Error ? err.message : 'Unable to save Ceph plan.');
    } finally {
      setSubmitting(false);
    }
  };

  const handleDeletePlan = async (plan: CephClusterPlan) => {
    try {
      const res = await apiFetch<{ overview: ClusterOverview }>(`/api/ceph/plans/${encodeURIComponent(plan.id)}`, {
        method: 'DELETE',
      });
      onUpdateOverview(res.overview);
      onNotify(`Deleted Ceph plan "${plan.name}"`);
    } catch (err) {
      onNotify(err instanceof Error ? err.message : 'Delete failed', 'err');
    }
  };

  const handleCephAction = async (action: string, pool?: string) => {
    setRunningAction(true);
    setLiveActionOut('');
    try {
      const res = await apiFetch<{ ok?: boolean; action?: string; pool?: string; ceph?: { health?: string; mons?: number; osdsUp?: number; osdsTotal?: number; pgs?: number } }>('/api/ceph/actions', {
        method: 'POST',
        body: JSON.stringify(pool ? { action, pool } : { action }),
      });
      if (res.ceph) {
        setLiveCeph({
          available: true,
          health: res.ceph.health,
          mons: res.ceph.mons,
          osdsUp: res.ceph.osdsUp,
          osdsTotal: res.ceph.osdsTotal,
          pgs: res.ceph.pgs,
        });
      }
      const detail = res.ceph
        ? `Live status: ${res.ceph.health ?? 'unknown'} · ${res.ceph.mons ?? 0} MONs · ${res.ceph.osdsUp ?? 0}/${res.ceph.osdsTotal ?? 0} OSDs up · ${res.ceph.pgs ?? 0} PGs`
        : res.pool
          ? `PG scrub scheduled on pool "${res.pool}".`
          : `Ceph action '${action}' executed.`;
      setLiveActionOut(detail);
      onNotify(detail);
    } catch (err) {
      const msg = err instanceof Error ? err.message : 'Ceph action unavailable';
      setLiveActionOut(msg);
      onNotify(msg, 'err');
    } finally {
      setRunningAction(false);
    }
  };

  const inputClass =
    'w-full px-3 py-2 text-xs rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016] text-slate-900 dark:text-slate-100 focus:outline-none focus:ring-2 focus:ring-blue-500/40';
  const labelClass = 'block text-[11px] font-semibold uppercase tracking-wide text-slate-500 dark:text-slate-400 mb-1';

  return (
    <div className="space-y-5">
      <RibbonBanner
        title="Ceph Cluster Management"
        subtitle="Define cephadm bootstrap topology, public/cluster CIDRs, monitor quorum nodes, and target RBD pools."
        ribbon="CEPHADM"
        tone="amber"
        icon={<Database className="w-5 h-5" />}
      />

      {liveCeph === null ? (
        <div className="flex items-start gap-3 px-4 py-3 rounded-xl border border-slate-200 dark:border-slate-700 bg-slate-50/80 dark:bg-slate-900/40 text-xs text-slate-700 dark:text-slate-300">
          <Database className="w-4 h-4 shrink-0 mt-0.5" aria-hidden="true" />
          <div>Probing live Ceph cluster status via <span className="font-mono">sparkved-helper</span>…</div>
        </div>
      ) : liveCeph.available ? (
        <div className="flex items-start gap-3 px-4 py-3 rounded-xl border border-emerald-200 dark:border-emerald-800/70 bg-emerald-50/80 dark:bg-emerald-950/30 text-xs text-emerald-900 dark:text-emerald-200">
          <CheckCircle2 className="w-4 h-4 shrink-0 mt-0.5" aria-hidden="true" />
          <div>
            <span className="font-semibold">Live Ceph cluster connected via sparkved-helper:</span>{' '}
            <span className="font-mono">
              {liveCeph.health ?? 'UNKNOWN'} · {liveCeph.mons ?? 0} MON · {liveCeph.osdsUp ?? 0}/{liveCeph.osdsTotal ?? 0} OSD up · {liveCeph.pgs ?? 0} PG
            </span>
            . Safe operations (<span className="font-mono">refresh</span>, <span className="font-mono">scrub-pool</span>) execute live. Topology plans remain durable metadata (<span className="font-mono">appliedToHost: false</span>); <span className="font-mono">bootstrap</span>, OSD creation, and pool creation remain SSH-only.
          </div>
        </div>
      ) : (
        <div className="flex items-start gap-3 px-4 py-3 rounded-xl border border-amber-200 dark:border-amber-800/70 bg-amber-50/80 dark:bg-amber-950/30 text-xs text-amber-800 dark:text-amber-200">
          <ShieldAlert className="w-4 h-4 shrink-0 mt-0.5" aria-hidden="true" />
          <div>
            Plans are saved as durable metadata (<span className="font-mono">appliedToHost: false</span>). Executing bootstrap, OSD creation, or pool commands requires <span className="font-mono">ceph</span> CLI and cluster keyring via <span className="font-mono">sparkved-helper</span> (HTTP 503 otherwise).
            {liveCeph?.reason ? <span className="block mt-1 font-mono text-[11px] opacity-90">{liveCeph.reason}</span> : null}
          </div>
        </div>
      )}

      <div className="grid grid-cols-1 sm:grid-cols-2 xl:grid-cols-4 gap-4">
        <RibbonKpiCard
          label="CLUSTER PLANS"
          value={data.cephPlans.length}
          subtext="Saved cephadm topologies"
          ribbon="PLANS"
          tone="amber"
          icon={<Database className="w-4 h-4" />}
        />
        <RibbonKpiCard
          label="PLANNED NODES"
          value={totalPlannedNodes}
          subtext="Monitor & storage hosts"
          ribbon="NODES"
          tone="blue"
          icon={<Server className="w-4 h-4" />}
        />
        <RibbonKpiCard
          label="DESIRED OSDS"
          value={totalPlannedOsds}
          subtext="Target block devices"
          ribbon="OSDS"
          tone="emerald"
          icon={<HardDrive className="w-4 h-4" />}
        />
        <RibbonKpiCard
          label="TARGET POOLS"
          value={totalPlannedPools}
          subtext="RBD & backup pools"
          ribbon="POOLS"
          tone="violet"
          icon={<Database className="w-4 h-4" />}
        />
      </div>

      <section className="rounded-xl border border-slate-200 dark:border-slate-800 bg-white dark:bg-[#121922] overflow-hidden">
        <button
          type="button"
          aria-expanded={bootstrapOpen}
          onClick={() => setBootstrapOpen((o) => !o)}
          className="w-full px-5 py-4 flex items-center justify-between text-left hover:bg-slate-50 dark:hover:bg-slate-800/40 cursor-pointer"
        >
          <div className="flex items-center gap-2 text-sm font-semibold text-slate-900 dark:text-slate-100">
            {bootstrapOpen ? <ChevronDown className="w-4 h-4" /> : <ChevronRight className="w-4 h-4" />}
            Bootstrap New Ceph Cluster Plan
          </div>
          <span className="text-[11px] font-mono text-slate-500 dark:text-slate-400">cephadm metadata</span>
        </button>

        {bootstrapOpen && (
          <form onSubmit={handleSavePlan} className="px-5 pb-5 pt-2 border-t border-slate-200 dark:border-slate-800 space-y-4">
            <div className="grid grid-cols-1 md:grid-cols-2 xl:grid-cols-5 gap-3">
              <div>
                <label className={labelClass} htmlFor="ceph-name">Cluster Name</label>
                <input id="ceph-name" required value={name} onChange={(e) => setName(e.target.value)} className={inputClass} />
              </div>
              <div>
                <label className={labelClass} htmlFor="ceph-admin">Admin Node IP</label>
                <input id="ceph-admin" required value={adminNodeIp} onChange={(e) => setAdminNodeIp(e.target.value)} className={inputClass} />
              </div>
              <div>
                <label className={labelClass} htmlFor="ceph-pub">Public Network CIDR</label>
                <input id="ceph-pub" required value={publicNetworkCidr} onChange={(e) => setPublicNetworkCidr(e.target.value)} className={inputClass} />
              </div>
              <div>
                <label className={labelClass} htmlFor="ceph-cls">Cluster Network CIDR</label>
                <input id="ceph-cls" value={clusterNetworkCidr} onChange={(e) => setClusterNetworkCidr(e.target.value)} className={inputClass} />
              </div>
              <div>
                <label className={labelClass} htmlFor="ceph-osds">Desired OSDs</label>
                <input id="ceph-osds" type="number" min={0} max={1024} value={desiredOsds} onChange={(e) => setDesiredOsds(Number(e.target.value))} className={inputClass} />
              </div>
            </div>

            <div>
              <label className={labelClass} htmlFor="ceph-pools">Target Pools (comma-separated)</label>
              <input id="ceph-pools" value={poolsInput} onChange={(e) => setPoolsInput(e.target.value)} className={inputClass} />
            </div>

            <div className="rounded-lg border border-slate-200 dark:border-slate-800 p-3 space-y-2.5">
              <div className="text-[11px] font-semibold uppercase tracking-wide text-slate-500 dark:text-slate-400">
                Cluster Nodes ({nodes.length})
              </div>
              <div className="space-y-1.5">
                {nodes.map((node, idx) => (
                  <div key={`${node.hostname}-${idx}`} className="flex items-center justify-between gap-2 text-xs font-mono bg-slate-50 dark:bg-[#0B1016] px-3 py-2 rounded-md border border-slate-200 dark:border-slate-800">
                    <div className="flex items-center gap-3 min-w-0 truncate">
                      <span className="font-semibold text-slate-900 dark:text-slate-100">{node.hostname}</span>
                      <span className="text-slate-500 dark:text-slate-400">{node.ip}</span>
                      {node.admin && (
                        <span className="px-1.5 py-0.5 rounded bg-amber-100 text-amber-800 dark:bg-amber-500/15 dark:text-amber-300 text-[10px]">
                          ADMIN
                        </span>
                      )}
                    </div>
                    <button
                      type="button"
                      onClick={() => removeNodeRow(idx)}
                      aria-label={`Remove ${node.hostname}`}
                      className="min-w-6 min-h-6 inline-flex items-center justify-center p-1 text-rose-600 dark:text-rose-400 hover:bg-rose-50 dark:hover:bg-rose-950/40 rounded cursor-pointer"
                    >
                      <Trash2 className="w-3.5 h-3.5" aria-hidden="true" />
                    </button>
                  </div>
                ))}
              </div>
              <div className="flex flex-wrap sm:flex-nowrap gap-2 pt-1">
                <input
                  value={newNodeHost}
                  onChange={(e) => setNewNodeHost(e.target.value)}
                  aria-label="Ceph node hostname"
                  placeholder="hostname (e.g. pve-node-04)"
                  className={inputClass}
                />
                <input
                  value={newNodeIp}
                  onChange={(e) => setNewNodeIp(e.target.value)}
                  aria-label="Ceph node IPv4 address"
                  placeholder="IPv4 address (e.g. 10.200.0.101)"
                  className={inputClass}
                />
                <button
                  type="button"
                  onClick={addNodeRow}
                  className="inline-flex items-center gap-1 px-3 py-2 text-xs font-medium rounded-lg border border-slate-300 dark:border-slate-700 hover:bg-slate-50 dark:hover:bg-slate-800 whitespace-nowrap shrink-0 cursor-pointer"
                >
                  <Plus className="w-3.5 h-3.5" aria-hidden="true" />
                  Add Node
                </button>
              </div>
            </div>

            {formError && (
              <div className="text-xs text-rose-600 dark:text-rose-400 bg-rose-50 dark:bg-rose-950/30 border border-rose-200 dark:border-rose-800 rounded-lg px-3 py-2">
                {formError}
              </div>
            )}

            <div className="flex flex-wrap items-center gap-2">
              <button
                type="submit"
                disabled={!canManage || submitting}
                className="inline-flex items-center gap-1.5 px-4 py-2 text-xs font-semibold rounded-lg bg-blue-600 hover:bg-blue-700 text-white disabled:opacity-45 cursor-pointer"
              >
                <Plus className="w-3.5 h-3.5" aria-hidden="true" />
                {submitting ? 'Saving…' : 'Save Bootstrap Plan'}
              </button>
              <span className="text-[11px] text-slate-500 dark:text-slate-400">
                Destructive bootstrap/OSD operations require host SSH (<span className="font-mono">cephadm</span>) and are intentionally refused over HTTP.
              </span>
            </div>
          </form>
        )}
      </section>

      <section className="rounded-xl border border-slate-200 dark:border-slate-800 bg-white dark:bg-[#121922] overflow-hidden">
        <button
          type="button"
          aria-expanded={nodeOpsOpen}
          onClick={() => setNodeOpsOpen((o) => !o)}
          className="w-full px-5 py-4 flex items-center justify-between text-left hover:bg-slate-50 dark:hover:bg-slate-800/40 cursor-pointer"
        >
          <div className="flex items-center gap-2 text-sm font-semibold text-slate-900 dark:text-slate-100">
            {nodeOpsOpen ? <ChevronDown className="w-4 h-4" /> : <ChevronRight className="w-4 h-4" />}
            Live Safe Ceph Operations
          </div>
          <span className="text-[11px] font-mono text-emerald-600 dark:text-emerald-400">refresh &amp; scrub-pool</span>
        </button>

        {nodeOpsOpen && (
          <div className="px-5 pb-5 pt-3 border-t border-slate-200 dark:border-slate-800 space-y-3">
            <div className="flex flex-wrap items-end gap-2">
              <button
                type="button"
                disabled={!canManage || runningAction}
                onClick={() => void handleCephAction('refresh')}
                className="inline-flex items-center gap-1.5 px-3 py-2 text-xs font-medium rounded-lg border border-slate-300 dark:border-slate-700 hover:bg-slate-100 dark:hover:bg-slate-800 disabled:opacity-45 whitespace-nowrap cursor-pointer"
              >
                <Play className="w-3.5 h-3.5" aria-hidden="true" />
                Refresh Live Status
              </button>
              <div className="w-48">
                <label htmlFor="ceph-scrub-pool" className={labelClass}>Pool to Scrub</label>
                <input
                  id="ceph-scrub-pool"
                  value={scrubPool}
                  onChange={(e) => setScrubPool(e.target.value)}
                  placeholder="sparkve-rbd"
                  className={inputClass}
                />
              </div>
              <button
                type="button"
                disabled={!canManage || runningAction || !scrubPool.trim()}
                onClick={() => void handleCephAction('scrub-pool', scrubPool.trim())}
                className="inline-flex items-center gap-1.5 px-3 py-2 text-xs font-medium rounded-lg bg-blue-600 hover:bg-blue-700 text-white disabled:opacity-45 whitespace-nowrap cursor-pointer"
              >
                <Play className="w-3.5 h-3.5" aria-hidden="true" />
                Scrub Pool
              </button>
            </div>
            {liveActionOut && (
              <p className="text-xs font-mono text-slate-700 dark:text-slate-300 bg-slate-50 dark:bg-[#0B1016] border border-slate-200 dark:border-slate-800 rounded-lg px-3 py-2">
                {liveActionOut}
              </p>
            )}
            <p className="text-[11px] text-slate-500 dark:text-slate-400">
              Host CLI only (refused via API for safety): <span className="font-mono">bootstrap</span>, <span className="font-mono">add-osd</span>, <span className="font-mono">create-pool</span>, <span className="font-mono">rebalance</span>. Private keyrings are never exposed over HTTP.
            </p>
          </div>
        )}
      </section>

      <section className="rounded-xl border border-slate-200 dark:border-slate-800 bg-white dark:bg-[#121922] p-5">
        <h2 className="text-sm font-semibold text-slate-900 dark:text-slate-100 mb-3">Saved Ceph Cluster Plans</h2>
        {data.cephPlans.length === 0 ? (
          <div className="text-xs text-slate-500 dark:text-slate-400 py-4">
            No Ceph cluster plans saved yet. Use the form above to record a cluster architecture plan.
          </div>
        ) : (
          <div className="overflow-x-auto">
            <table className="w-full min-w-[560px] text-left text-xs">
              <thead>
                <tr className="border-b border-slate-200 dark:border-slate-800 text-[11px] uppercase tracking-wide text-slate-500 dark:text-slate-400">
                  <th scope="col" className="py-2 pr-3">Cluster</th>
                  <th scope="col" className="py-2 px-3">Admin IP</th>
                  <th scope="col" className="py-2 px-3">Networks</th>
                  <th scope="col" className="py-2 px-3">Nodes / OSDs</th>
                  <th scope="col" className="py-2 px-3">Pools</th>
                  <th scope="col" className="py-2 pl-3 text-right">Actions</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-slate-100 dark:divide-slate-800/80">
                {data.cephPlans.map((p) => (
                  <tr key={p.id}>
                    <td className="py-2.5 pr-3 font-semibold text-slate-900 dark:text-slate-100">{p.name}</td>
                    <td className="py-2.5 px-3 font-mono text-slate-600 dark:text-slate-400">{p.adminNodeIp}</td>
                    <td className="py-2.5 px-3 font-mono text-[11px] text-slate-600 dark:text-slate-400">
                      <div>Pub: {p.publicNetworkCidr}</div>
                      <div>Cls: {p.clusterNetworkCidr || '—'}</div>
                    </td>
                    <td className="py-2.5 px-3 font-mono tabular-nums">
                      {p.nodes.length} nodes · {p.desiredOsds} OSDs
                    </td>
                    <td className="py-2.5 px-3 font-mono text-[11px] text-slate-600 dark:text-slate-400">
                      {p.desiredPools.join(', ') || '—'}
                    </td>
                    <td className="py-2.5 pl-3 text-right">
                      <ConfirmButton
                        disabled={!canManage}
                        onConfirm={() => void handleDeletePlan(p)}
                        ariaLabel={`Delete ${p.name}`}
                        title={`Delete ${p.name}`}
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
  );
}
