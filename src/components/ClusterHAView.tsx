import { useCallback, useEffect, useRef, useState, type FormEvent } from 'react';
import { Activity, Boxes, CheckCircle2, Info, RefreshCw, Server, Shield, Wrench } from 'lucide-react';
import type { ClusterOverview, Role, SystemUpdateStatus } from '../types/sparkve';
import { formatUptime, hasPermission } from '../utils/sparkve';
import { handleTabListKeyDown } from '../utils/tabKeyboard';
import { RibbonBanner, RibbonKpiCard } from './RibbonKpiCard';
import { StatusText } from './StatusText';
import { ClusterTelemetryTab } from './ops-analytics/cluster/ClusterTelemetryTab';
import { ClusterAnalyticsTab } from './ops-analytics/cluster/ClusterAnalyticsTab';

interface ClusterHAViewProps {
  data: ClusterOverview;
  role: Role;
  token?: string | null;
  dark?: boolean;
  onToggleMaintenance: (nodeId: string) => Promise<void>;
  apiFetch: <T>(url: string, options?: RequestInit) => Promise<T>;
}

export function ClusterHAView({ data, role, token, dark, onToggleMaintenance, apiFetch }: ClusterHAViewProps) {
  const canManage = hasPermission(role, 'cluster:manage');
  const corosyncReady =
    data.quorumHealthy === true ||
    (data.host.subsystems.find((s) => s.id === 'corosync')?.available ?? false);
  const ipmiReady = data.host.subsystems.find((s) => s.id === 'ipmi')?.available ?? false;

  const [tab, setTab] = useState<'overview' | 'instances' | 'storage' | 'networks' | 'telemetry' | 'analytics'>('overview');
  const [showMetrics, setShowMetrics] = useState(true);
  const [updates, setUpdates] = useState<SystemUpdateStatus | null>(null);
  const [updatesErr, setUpdatesErr] = useState('');
  const [drsRecs, setDrsRecs] = useState<{ mode: string; recommendations?: { vmName: string; fromNode: string; toNode: string; reason: string }[]; note?: string } | null>(null);
  const [drsError, setDrsError] = useState('');
  const [haAdmission, setHaAdmission] = useState<{
    satisfied?: boolean;
    admitted?: boolean;
    minFreeMemAfterGb?: number;
    freeAfterLargestFailureGb?: number;
    worstCaseNodeId?: string;
    reason?: string;
  } | null>(null);
  const [haError, setHaError] = useState('');
  const [upgradePlan, setUpgradePlan] = useState<{ allowed: boolean; maxUnavailable: number; order?: string[]; reason?: string } | null>(null);

  const [bmcHost, setBmcHost] = useState('');
  const [bmcUser, setBmcUser] = useState('');
  const [ipmiOp, setIpmiOp] = useState<'status' | 'off' | 'on' | 'reset' | 'cycle'>('status');
  const [fencePlan, setFencePlan] = useState<{
    watchdogAvailable: boolean;
    watchdogDevice: string;
    failoverOrder: { vmId: string; priority: number; order: number }[];
    ipmiCommand?: string[];
  } | null>(null);
  const [fenceError, setFenceError] = useState('');
  const [fenceLoading, setFenceLoading] = useState(false);

  const [sloScenario, setSloScenario] = useState('');
  const [sloFaultStart, setSloFaultStart] = useState('');
  const [sloDetectedAt, setSloDetectedAt] = useState('');
  const [sloFencedAt, setSloFencedAt] = useState('');
  const [sloRecoveredAt, setSloRecoveredAt] = useState('');
  const [sloLastBackupAt, setSloLastBackupAt] = useState('');
  const [sloMaxRto, setSloMaxRto] = useState(60);
  const [sloMaxRpo, setSloMaxRpo] = useState(300);
  const [sloIntegrityOk, setSloIntegrityOk] = useState(true);
  const [sloReport, setSloReport] = useState<{
    scenario: string;
    detectionMs: number;
    fencingMs: number;
    rtoSeconds: number;
    rpoSeconds: number;
    integrityOk: boolean;
    passed: boolean;
  } | null>(null);
  const [sloError, setSloError] = useState('');
  const [sloLoading, setSloLoading] = useState(false);

  const mountedRef = useRef(true);
  useEffect(() => {
    mountedRef.current = true;
    return () => {
      mountedRef.current = false;
    };
  }, []);

  const loadUpdates = useCallback(async () => {
    setUpdatesErr('');
    try {
      const res = await apiFetch<SystemUpdateStatus>('/api/system/updates');
      if (mountedRef.current) setUpdates(res);
    } catch (err) {
      if (mountedRef.current) setUpdatesErr(err instanceof Error ? err.message : 'Unable to probe package manager.');
    }
  }, [apiFetch]);

  const loadGovernance = useCallback(async () => {
    setDrsError('');
    setHaError('');
    const [d, h] = await Promise.allSettled([
      apiFetch<{ mode: string; recommendations?: { vmName: string; fromNode: string; toNode: string; reason: string }[]; note?: string }>('/api/cluster/drs/recommendations'),
      apiFetch<{
        satisfied?: boolean;
        admitted?: boolean;
        minFreeMemAfterGb?: number;
        freeAfterLargestFailureGb?: number;
        worstCaseNodeId?: string;
        reason?: string;
      }>('/api/cluster/ha/admission'),
    ]);
    if (!mountedRef.current) return;
    if (d.status === 'fulfilled') {
      setDrsRecs(d.value);
    } else {
      setDrsRecs(null);
      setDrsError(d.reason instanceof Error ? d.reason.message : 'Unable to load DRS recommendations.');
    }
    if (h.status === 'fulfilled') {
      setHaAdmission(h.value);
    } else {
      setHaAdmission(null);
      setHaError(h.reason instanceof Error ? h.reason.message : 'Unable to evaluate HA N+1 admission.');
    }
  }, [apiFetch]);

  const handleFencePlan = async (e: FormEvent) => {
    e.preventDefault();
    setFenceError('');
    setFenceLoading(true);
    try {
      const members = data.haRules.map((rule, idx) => ({
        vmId: rule.vmName || `vm-${rule.vmid}`,
        priority: rule.priority,
        order: idx + 1,
      }));
      const payload: {
        bmcHost?: string;
        username?: string;
        op?: string;
        members: { vmId: string; priority: number; order: number }[];
      } = { members };
      if (bmcHost.trim()) {
        payload.bmcHost = bmcHost.trim();
        payload.username = bmcUser.trim();
        payload.op = ipmiOp;
      }
      const res = await apiFetch<{
        watchdogAvailable: boolean;
        watchdogDevice: string;
        failoverOrder: { vmId: string; priority: number; order: number }[];
        ipmiCommand?: string[];
      }>('/api/cluster/fence/plan', {
        method: 'POST',
        body: JSON.stringify(payload),
      });
      setFencePlan(res);
    } catch (err) {
      setFencePlan(null);
      setFenceError(err instanceof Error ? err.message : 'Fence plan evaluation failed.');
    } finally {
      setFenceLoading(false);
    }
  };

  const handleCalculateSlo = async (e: FormEvent) => {
    e.preventDefault();
    setSloError('');
    setSloLoading(true);
    try {
      const toIso = (val: string) => {
        const trimmed = val.trim();
        if (!trimmed) return undefined;
        const parsed = new Date(trimmed);
        return Number.isNaN(parsed.getTime()) ? trimmed : parsed.toISOString();
      };
      const res = await apiFetch<{
        scenario: string;
        detectionMs: number;
        fencingMs: number;
        rtoSeconds: number;
        rpoSeconds: number;
        integrityOk: boolean;
        passed: boolean;
      }>('/api/cluster/slo/calculate', {
        method: 'POST',
        body: JSON.stringify({
          scenario: sloScenario.trim(),
          faultStart: toIso(sloFaultStart),
          detectedAt: toIso(sloDetectedAt),
          fencedAt: toIso(sloFencedAt),
          recoveredAt: toIso(sloRecoveredAt),
          lastBackupAt: toIso(sloLastBackupAt),
          integrityOk: sloIntegrityOk,
          maxRtoSeconds: Number(sloMaxRto),
          maxRpoSeconds: Number(sloMaxRpo),
        }),
      });
      setSloReport(res);
    } catch (err) {
      setSloReport(null);
      setSloError(err instanceof Error ? err.message : 'SLO calculation failed.');
    } finally {
      setSloLoading(false);
    }
  };

  const handlePlanUpgrade = async () => {
    try {
      const nodes = data.nodes.map((n, idx) => ({
        id: n.hostname || n.id,
        isLeader: idx === 0,
        quorate: n.status === 'online',
      }));
      const res = await apiFetch<{ allowed: boolean; maxUnavailable: number; order?: string[]; reason?: string }>('/api/cluster/upgrade/plan', {
        method: 'POST',
        body: JSON.stringify({ nodes }),
      });
      setUpgradePlan(res);
    } catch (err) {
      setUpgradePlan({ allowed: false, maxUnavailable: 1, reason: err instanceof Error ? err.message : 'Upgrade plan failed' });
    }
  };

  useEffect(() => {
    void loadUpdates();
    void loadGovernance();
  }, [loadUpdates, loadGovernance]);

  return (
    <div className="space-y-5">
      <RibbonBanner
        title="Cluster Control Plane"
        subtitle="Observed host membership, Corosync/etcd quorum status, hardware fencing, and system updates"
        ribbon="CLUSTER"
        tone="blue"
        icon={<Boxes className="w-5 h-5" />}
        actions={
          <>
            <button
              type="button"
              onClick={() => setShowMetrics((prev) => !prev)}
              className="px-3 py-1.5 text-xs font-medium rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016] text-slate-700 dark:text-slate-200 hover:bg-slate-50 dark:hover:bg-slate-800 whitespace-nowrap"
            >
              {showMetrics ? 'Hide Metrics Cards' : 'Show Metrics Cards'}
            </button>
            <button
              type="button"
              onClick={() => void loadUpdates()}
              className="inline-flex items-center gap-1.5 px-3 py-1.5 text-xs font-medium rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016] text-slate-700 dark:text-slate-200 hover:bg-slate-50 dark:hover:bg-slate-800 whitespace-nowrap"
            >
              <RefreshCw className="w-3.5 h-3.5" aria-hidden="true" />
              Check Updates
            </button>
          </>
        }
      />

      {!corosyncReady && (
        <div className="px-4 py-3 rounded-xl border border-amber-300/70 dark:border-amber-600/40 bg-amber-50/80 dark:bg-amber-950/25 text-xs text-amber-900 dark:text-amber-200 flex items-start gap-2.5">
          <Info className="w-4 h-4 shrink-0 mt-0.5" aria-hidden="true" />
          <div>
            <span className="font-semibold">Standalone Host (No Cluster Ring):</span> Corosync (<span className="font-mono">/etc/corosync/corosync.conf</span>) and etcd consensus endpoints are not configured. Multi-node quorum, HA failover, and fencing ({ipmiReady ? 'IPMI present' : 'IPMI unavailable'}) are inactive.
          </div>
        </div>
      )}

      {data.nodes.length >= 2 && data.nodes.length % 2 === 0 && (
        <div className="px-4 py-3 rounded-xl border border-amber-300/70 dark:border-amber-600/40 bg-amber-50/80 dark:bg-amber-950/25 text-xs text-amber-900 dark:text-amber-200 flex items-start gap-2.5" role="alert">
          <Info className="w-4 h-4 shrink-0 mt-0.5" aria-hidden="true" />
          <div>
            <span className="font-semibold">Even-Node Cluster Warning (QDevice Recommended):</span> {data.nodes.length} nodes can split 50/50 during a network partition. Deploy an external <span className="font-mono">corosync-qnetd</span> witness host (<span className="font-mono">corosync-qdevice</span>) to preserve an odd quorum vote count.
          </div>
        </div>
      )}

      {showMetrics && (
        <section className="grid grid-cols-1 sm:grid-cols-2 xl:grid-cols-4 gap-4">
          <RibbonKpiCard
            label="Cluster Status"
            value={corosyncReady ? 'Quorate' : 'Standalone'}
            subtext={corosyncReady ? 'Active Corosync ring' : 'Single-host control plane'}
            ribbon="HEALTH"
            tone={corosyncReady ? 'emerald' : 'amber'}
            icon={<CheckCircle2 className="w-4 h-4" />}
          />
          <RibbonKpiCard
            label="Total Nodes"
            value={data.nodes.length}
            subtext="Observed control-plane hosts"
            ribbon="NODES"
            tone="blue"
            icon={<Boxes className="w-4 h-4" />}
          />
          <RibbonKpiCard
            label="Total VMs"
            value={data.instances.length}
            subtext={data.hypervisorAvailable ? 'Live KVM inventory' : 'Hypervisor unavailable'}
            ribbon="VMS"
            tone="violet"
            icon={<Server className="w-4 h-4" />}
          />
          <RibbonKpiCard
            label="Quorum Status"
            value={corosyncReady ? `${data.quorumVotes} / ${data.quorumTotal}` : 'Inactive'}
            subtext={`Fencing: ${ipmiReady ? 'IPMI ready' : 'no /dev/ipmi0'}`}
            ribbon="QUORUM"
            tone={corosyncReady ? 'emerald' : 'slate'}
            icon={<Shield className="w-4 h-4" />}
          />
        </section>
      )}

      <div
        role="tablist"
        aria-label="Cluster Control Plane sections"
        onKeyDown={(e) => handleTabListKeyDown(e, ['overview', 'instances', 'storage', 'networks', 'telemetry', 'analytics'] as const, tab, setTab)}
        className="flex items-center gap-1 p-1 rounded-lg bg-slate-200/70 dark:bg-[#121922] border border-slate-200 dark:border-slate-800 max-w-full w-fit overflow-x-auto"
      >
        {([
          ['overview', 'Overview'],
          ['instances', `Instances (${data.instances.length})`],
          ['storage', `Storage (${data.storages.length})`],
          ['networks', `Networks (${data.networks.length})`],
          ['telemetry', 'Telemetry'],
          ['analytics', 'Analytics'],
        ] as const).map(([id, label]) => (
          <button
            key={id}
            type="button"
            role="tab"
            id={`cluster-tab-${id}`}
            aria-selected={tab === id}
            aria-controls={`cluster-panel-${id}`}
            tabIndex={tab === id ? 0 : -1}
            onClick={() => setTab(id)}
            className={`px-3 py-1.5 text-xs font-medium rounded-md transition-colors whitespace-nowrap shrink-0 cursor-pointer ${
              tab === id
                ? 'bg-white dark:bg-slate-800 text-slate-900 dark:text-slate-100 shadow-xs'
                : 'text-slate-600 dark:text-slate-400 hover:text-slate-900 dark:hover:text-slate-100'
            }`}
          >
            {label}
          </button>
        ))}
      </div>

      {tab === 'telemetry' && (
        <div role="tabpanel" id="cluster-panel-telemetry" aria-labelledby="cluster-tab-telemetry">
          <ClusterTelemetryTab token={token} dark={dark} />
        </div>
      )}

      {tab === 'analytics' && (
        <div role="tabpanel" id="cluster-panel-analytics" aria-labelledby="cluster-tab-analytics">
          <ClusterAnalyticsTab token={token} dark={dark} />
        </div>
      )}

      {tab === 'overview' && (
        <div role="tabpanel" id="cluster-panel-overview" aria-labelledby="cluster-tab-overview" className="space-y-5">
          <section className="bg-white dark:bg-[#121922] border border-slate-200 dark:border-slate-800 rounded-xl overflow-hidden">
            <div className="px-5 py-3.5 border-b border-slate-200 dark:border-slate-800 flex items-center justify-between">
              <h2 className="text-sm font-semibold text-slate-900 dark:text-slate-100">Discovered Hosts ({data.nodes.length})</h2>
              {!canManage && <span className="text-xs text-amber-700 dark:text-amber-400">Read-only ({role})</span>}
            </div>
            <div className="overflow-x-auto">
              <table className="w-full min-w-[740px] text-sm">
                <thead>
                  <tr className="border-b border-slate-200 dark:border-slate-800 text-xs text-slate-500 dark:text-slate-400 bg-slate-50/70 dark:bg-[#0E141C]">
                    <th scope="col" className="text-left font-medium px-5 py-2.5 whitespace-nowrap">Host</th>
                    <th scope="col" className="text-left font-medium px-4 py-2.5 whitespace-nowrap">Status</th>
                    <th scope="col" className="text-left font-medium px-4 py-2.5 whitespace-nowrap">Hardware / Kernel</th>
                    <th scope="col" className="text-left font-medium px-4 py-2.5 whitespace-nowrap">Fence Agent</th>
                    <th scope="col" className="text-right font-medium px-4 py-2.5 whitespace-nowrap">Temp</th>
                    <th scope="col" className="text-right font-medium px-4 py-2.5 whitespace-nowrap">Uptime</th>
                    <th scope="col" className="text-right font-medium px-5 py-2.5 whitespace-nowrap">Action</th>
                  </tr>
                </thead>
                <tbody className="divide-y divide-slate-200 dark:divide-slate-800/80">
                  {data.nodes.map((node) => (
                    <tr key={node.id} className="hover:bg-slate-50 dark:hover:bg-slate-800/35">
                      <td className="px-5 py-3">
                        <div className="font-mono font-medium text-slate-900 dark:text-slate-100">{node.id}</div>
                        <div className="text-xs text-slate-500 dark:text-slate-400">
                          {node.ip} · {node.nicSpeedGbps !== null ? `${node.nicSpeedGbps}GbE` : 'speed N/A'}
                        </div>
                      </td>
                      <td className="px-4 py-3"><StatusText status={node.status} /></td>
                      <td className="px-4 py-3 text-xs">
                        <div className="text-slate-800 dark:text-slate-200">{node.cpuModel}</div>
                        <div className="font-mono text-slate-500 dark:text-slate-400">{node.os} · {node.kernel}</div>
                      </td>
                      <td className="px-4 py-3 font-mono text-xs text-slate-600 dark:text-slate-300">{node.fenceAgent}</td>
                      <td className="px-4 py-3 text-right font-mono tabular-nums text-slate-700 dark:text-slate-300">
                        {node.temperatureC !== null ? `${node.temperatureC}°C` : 'N/A'}
                      </td>
                      <td className="px-4 py-3 text-right font-mono tabular-nums text-xs text-slate-600 dark:text-slate-400">
                        {formatUptime(node.uptimeSeconds)}
                      </td>
                      <td className="px-5 py-3 text-right">
                        <button
                          type="button"
                          disabled={!canManage}
                          onClick={() => onToggleMaintenance(node.id)}
                          className="inline-flex items-center gap-1.5 px-3 py-1.5 text-xs font-medium rounded-lg border border-slate-300 dark:border-slate-700 text-slate-700 dark:text-slate-200 hover:bg-slate-100 dark:hover:bg-slate-800 disabled:opacity-40 whitespace-nowrap"
                        >
                          <Wrench className="w-3.5 h-3.5" aria-hidden="true" />
                          Maintenance Mode
                        </button>
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          </section>

          <section className="rounded-xl border border-slate-200 dark:border-slate-800 bg-white dark:bg-[#121922] p-5 space-y-2">
            <div className="flex items-center justify-between gap-2">
              <h2 className="text-sm font-semibold text-slate-900 dark:text-slate-100">System Updates</h2>
              <span className="font-mono text-xs text-slate-500 dark:text-slate-400">
                {updates ? updates.packageManager : 'checking…'}
              </span>
            </div>
            {updatesErr ? (
              <p className="text-xs text-rose-600 dark:text-rose-400">{updatesErr}</p>
            ) : updates ? (
              <p className="text-xs text-slate-600 dark:text-slate-400">
                {updates.reason} · Last checked {updates.checkedAt.replace('T', ' ').slice(0, 19)}Z
              </p>
            ) : (
              <p className="text-xs text-slate-500">Probing package manager availability…</p>
            )}
          </section>
        </div>
      )}

      {tab === 'instances' && (
        <section role="tabpanel" id="cluster-panel-instances" aria-labelledby="cluster-tab-instances" className="rounded-xl border border-slate-200 dark:border-slate-800 bg-white dark:bg-[#121922] p-6 text-xs text-slate-500 dark:text-slate-400">
          {data.instances.length === 0
            ? 'No live virtual machines discovered on this cluster. Requires KVM + QEMU + libvirt runtime.'
            : `${data.instances.length} virtual machines registered.`}
        </section>
      )}

      {tab === 'storage' && (
        <section role="tabpanel" id="cluster-panel-storage" aria-labelledby="cluster-tab-storage" className="rounded-xl border border-slate-200 dark:border-slate-800 bg-white dark:bg-[#121922] overflow-hidden">
          {data.storages.length === 0 ? (
            <div className="p-6 text-xs text-slate-500 dark:text-slate-400">No storage pool definitions saved yet.</div>
          ) : (
            <ul className="divide-y divide-slate-200 dark:divide-slate-800">
              {data.storages.map((s) => (
                <li key={s.id} className="px-5 py-3 flex items-center justify-between text-xs">
                  <div>
                    <div className="font-semibold text-slate-900 dark:text-slate-100">{s.name}</div>
                    <div className="font-mono text-slate-500 dark:text-slate-400">{s.type} · {s.path}</div>
                  </div>
                  <span className="font-mono tabular-nums text-slate-600 dark:text-slate-300">{s.totalGb} GB</span>
                </li>
              ))}
            </ul>
          )}
        </section>
      )}

      {tab === 'networks' && (
        <section role="tabpanel" id="cluster-panel-networks" aria-labelledby="cluster-tab-networks" className="rounded-xl border border-slate-200 dark:border-slate-800 bg-white dark:bg-[#121922] overflow-hidden">
          {data.networks.length === 0 ? (
            <div className="p-6 text-xs text-slate-500 dark:text-slate-400">No bridge/bond/VLAN definitions saved yet.</div>
          ) : (
            <ul className="divide-y divide-slate-200 dark:divide-slate-800">
              {data.networks.map((n) => (
                <li key={n.id} className="px-5 py-3 flex items-center justify-between text-xs">
                  <div>
                    <div className="font-mono font-semibold text-slate-900 dark:text-slate-100">{n.name}</div>
                    <div className="text-slate-500 dark:text-slate-400">{n.type} · {n.cidr} · MTU {n.mtu}</div>
                  </div>
                  <StatusText status={n.status} />
                </li>
              ))}
            </ul>
          )}
        </section>
      )}

      <div className="grid grid-cols-1 lg:grid-cols-3 gap-4">
        <section className="rounded-xl border border-slate-200 dark:border-slate-800 bg-white dark:bg-[#121922] p-4 space-y-2">
          <div className="flex items-center justify-between gap-2">
            <h2 className="text-xs font-semibold uppercase tracking-wide text-slate-700 dark:text-slate-200">Advisory DRS</h2>
            <span className="font-mono text-[10px] px-2 py-0.5 rounded bg-blue-50 text-blue-700 dark:bg-blue-500/15 dark:text-blue-300">
              {drsError ? 'error' : drsRecs?.mode ?? 'checking'}
            </span>
          </div>
          {drsError ? (
            <p role="alert" className="text-xs text-rose-700 dark:text-rose-300 bg-rose-50 dark:bg-rose-950/30 border border-rose-200 dark:border-rose-800 rounded px-2.5 py-1.5">
              {drsError}
            </p>
          ) : drsRecs === null ? (
            <p className="text-xs text-slate-600 dark:text-slate-400">Loading DRS recommendations…</p>
          ) : drsRecs.recommendations && drsRecs.recommendations.length > 0 ? (
            <ul className="space-y-1.5 text-xs">
              {drsRecs.recommendations.map((rec) => (
                <li key={`${rec.vmName}-${rec.toNode}`} className="font-mono text-[11px] text-slate-700 dark:text-slate-300">
                  {rec.vmName}: {rec.fromNode} → {rec.toNode} ({rec.reason})
                </li>
              ))}
            </ul>
          ) : (
            <p className="text-xs text-slate-600 dark:text-slate-400">
              Cluster balanced — zero automatic migrations triggered (read-only advisory mode).
            </p>
          )}
        </section>

        <section className="rounded-xl border border-slate-200 dark:border-slate-800 bg-white dark:bg-[#121922] p-4 space-y-2">
          <div className="flex items-center justify-between gap-2">
            <h2 className="text-xs font-semibold uppercase tracking-wide text-slate-700 dark:text-slate-200">HA N+1 Admission</h2>
            {(() => {
              const haOk = Boolean(haAdmission?.satisfied ?? haAdmission?.admitted);
              return (
                <span className={`font-mono text-[10px] px-2 py-0.5 rounded ${
                  haError
                    ? 'bg-rose-50 text-rose-700 dark:bg-rose-500/15 dark:text-rose-300'
                    : haOk
                      ? 'bg-emerald-50 text-emerald-700 dark:bg-emerald-500/15 dark:text-emerald-300'
                      : 'bg-amber-50 text-amber-700 dark:bg-amber-500/15 dark:text-amber-300'
                }`}>
                  {haError ? 'ERROR' : haAdmission ? (haOk ? 'ADMITTED' : 'RESERVE LOW') : 'CHECKING'}
                </span>
              );
            })()}
          </div>
          {haError ? (
            <p role="alert" className="text-xs text-rose-700 dark:text-rose-300 bg-rose-50 dark:bg-rose-950/30 border border-rose-200 dark:border-rose-800 rounded px-2.5 py-1.5">
              {haError}
            </p>
          ) : (
            <p className="text-xs text-slate-600 dark:text-slate-400">
              {haAdmission?.reason ?? 'Evaluating single-node failure RAM surplus across online cluster hosts.'}
              {(() => {
                const spare = haAdmission?.minFreeMemAfterGb ?? haAdmission?.freeAfterLargestFailureGb;
                return typeof spare === 'number'
                  ? ` Spare after largest node loss: ${spare.toFixed(1)} GiB${haAdmission?.worstCaseNodeId ? ` (worst-case: ${haAdmission.worstCaseNodeId})` : ''}.`
                  : '';
              })()}
            </p>
          )}
        </section>

        <section className="rounded-xl border border-slate-200 dark:border-slate-800 bg-white dark:bg-[#121922] p-4 space-y-2">
          <div className="flex items-center justify-between gap-2">
            <h2 className="text-xs font-semibold uppercase tracking-wide text-slate-700 dark:text-slate-200">Rolling Upgrade Plan</h2>
            <button
              type="button"
              onClick={() => void handlePlanUpgrade()}
              disabled={!canManage}
              className="px-2.5 py-1 text-[11px] font-medium rounded border border-slate-300 dark:border-slate-700 hover:bg-slate-50 dark:hover:bg-slate-800 disabled:opacity-40 cursor-pointer"
            >
              Compute Order
            </button>
          </div>
          {upgradePlan ? (
            <p className="text-xs text-slate-600 dark:text-slate-400 font-mono">
              {upgradePlan.allowed
                ? `Safe (maxUnavailable=${upgradePlan.maxUnavailable}): ${(upgradePlan.order ?? []).join(' → ')}`
                : `Blocked: ${upgradePlan.reason ?? 'quorum unsafe'}`}
            </p>
          ) : (
            <p className="text-xs text-slate-600 dark:text-slate-400">
              Sequences non-leader nodes first while enforcing majority quorum.
            </p>
          )}
        </section>
      </div>

      <div className="grid grid-cols-1 xl:grid-cols-2 gap-4">
        <section className="rounded-xl border border-slate-200 dark:border-slate-800 bg-white dark:bg-[#121922] p-5 space-y-3">
          <div>
            <h2 className="text-sm font-semibold text-slate-900 dark:text-slate-100 flex items-center gap-2">
              <Shield className="w-4 h-4 text-blue-600 dark:text-blue-400" aria-hidden="true" />
              IPMI / Watchdog Fence &amp; Failover Planner
            </h2>
            <p className="text-xs text-slate-600 dark:text-slate-400 mt-0.5">
              Probes host watchdog device, renders shell-free <span className="font-mono">ipmitool</span> argv preview, and orders {data.haRules.length} HA rule(s).
            </p>
          </div>
          <form onSubmit={handleFencePlan} className="space-y-3">
            <div className="grid grid-cols-1 sm:grid-cols-3 gap-2">
              <div>
                <label htmlFor="fence-bmc" className="block text-[11px] font-semibold uppercase text-slate-600 dark:text-slate-400 mb-1">BMC Host (optional)</label>
                <input
                  id="fence-bmc"
                  value={bmcHost}
                  onChange={(e) => setBmcHost(e.target.value)}
                  placeholder="bmc-node1.internal"
                  className="w-full px-2.5 py-1.5 text-xs font-mono rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016] text-slate-900 dark:text-slate-100"
                />
              </div>
              <div>
                <label htmlFor="fence-user" className="block text-[11px] font-semibold uppercase text-slate-600 dark:text-slate-400 mb-1">BMC Username</label>
                <input
                  id="fence-user"
                  value={bmcUser}
                  onChange={(e) => setBmcUser(e.target.value)}
                  placeholder="ipmi-admin"
                  className="w-full px-2.5 py-1.5 text-xs font-mono rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016] text-slate-900 dark:text-slate-100"
                />
              </div>
              <div>
                <label htmlFor="fence-op" className="block text-[11px] font-semibold uppercase text-slate-600 dark:text-slate-400 mb-1">IPMI Op</label>
                <select
                  id="fence-op"
                  value={ipmiOp}
                  onChange={(e) => setIpmiOp(e.target.value as typeof ipmiOp)}
                  className="w-full px-2.5 py-1.5 text-xs font-mono rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016] text-slate-900 dark:text-slate-100"
                >
                  <option value="status">status</option>
                  <option value="reset">reset</option>
                  <option value="cycle">cycle</option>
                  <option value="off">off</option>
                  <option value="on">on</option>
                </select>
              </div>
            </div>
            <button
              type="submit"
              disabled={!canManage || fenceLoading}
              className="px-3.5 py-1.5 text-xs font-semibold rounded-lg bg-blue-600 hover:bg-blue-700 text-white disabled:opacity-45 cursor-pointer"
            >
              {fenceLoading ? 'Planning…' : 'Plan Fencing & Failover Order'}
            </button>
          </form>
          {fenceError && (
            <p role="alert" className="text-xs text-rose-700 dark:text-rose-300 bg-rose-50 dark:bg-rose-950/30 border border-rose-200 dark:border-rose-800 rounded px-3 py-2">
              {fenceError}
            </p>
          )}
          {fencePlan && (
            <div className="space-y-2 rounded-lg border border-slate-200 dark:border-slate-800 bg-slate-50 dark:bg-[#0B1016] p-3 text-xs font-mono">
              <div className="text-slate-700 dark:text-slate-300">
                Watchdog: {fencePlan.watchdogAvailable ? `AVAILABLE (${fencePlan.watchdogDevice})` : 'NOT PRESENT'}
              </div>
              {fencePlan.ipmiCommand && fencePlan.ipmiCommand.length > 0 && (
                <div className="text-slate-800 dark:text-slate-200 break-all">
                  IPMI argv (not executed): {fencePlan.ipmiCommand.join(' ')}
                </div>
              )}
              <div className="text-slate-600 dark:text-slate-400">
                Failover order: {fencePlan.failoverOrder.length > 0
                  ? fencePlan.failoverOrder.map((m) => `#${m.order} ${m.vmId} (p${m.priority})`).join(' → ')
                  : 'No HA rules defined'}
              </div>
            </div>
          )}
        </section>

        <section className="rounded-xl border border-slate-200 dark:border-slate-800 bg-white dark:bg-[#121922] p-5 space-y-3">
          <div>
            <h2 className="text-sm font-semibold text-slate-900 dark:text-slate-100 flex items-center gap-2">
              <Activity className="w-4 h-4 text-emerald-600 dark:text-emerald-400" aria-hidden="true" />
              Empirical Drill RTO / RPO Evaluator
            </h2>
            <p className="text-xs text-slate-600 dark:text-slate-400 mt-0.5">
              Enter measured ISO 8601 UTC drill timestamps to evaluate real detection, fencing, RTO, and RPO compliance.
            </p>
          </div>
          <form onSubmit={handleCalculateSlo} className="space-y-2.5">
            <div className="grid grid-cols-1 sm:grid-cols-3 gap-2">
              <div>
                <label htmlFor="slo-scenario" className="block text-[11px] font-semibold uppercase text-slate-600 dark:text-slate-400 mb-1">Scenario</label>
                <input
                  id="slo-scenario"
                  required
                  value={sloScenario}
                  onChange={(e) => setSloScenario(e.target.value)}
                  placeholder="node-loss-drill"
                  className="w-full px-2.5 py-1.5 text-xs font-mono rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016] text-slate-900 dark:text-slate-100"
                />
              </div>
              <div>
                <label htmlFor="slo-max-rto" className="block text-[11px] font-semibold uppercase text-slate-600 dark:text-slate-400 mb-1">Max RTO (s)</label>
                <input
                  id="slo-max-rto"
                  type="number"
                  min={0}
                  value={sloMaxRto}
                  onChange={(e) => setSloMaxRto(Number(e.target.value))}
                  className="w-full px-2.5 py-1.5 text-xs font-mono rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016] text-slate-900 dark:text-slate-100"
                />
              </div>
              <div>
                <label htmlFor="slo-max-rpo" className="block text-[11px] font-semibold uppercase text-slate-600 dark:text-slate-400 mb-1">Max RPO (s)</label>
                <input
                  id="slo-max-rpo"
                  type="number"
                  min={0}
                  value={sloMaxRpo}
                  onChange={(e) => setSloMaxRpo(Number(e.target.value))}
                  className="w-full px-2.5 py-1.5 text-xs font-mono rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016] text-slate-900 dark:text-slate-100"
                />
              </div>
            </div>
            <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-3 gap-2">
              <div>
                <label htmlFor="slo-fault" className="block text-[11px] font-semibold uppercase text-slate-600 dark:text-slate-400 mb-1">Fault Start (UTC)</label>
                <input id="slo-fault" required value={sloFaultStart} onChange={(e) => setSloFaultStart(e.target.value)} placeholder="2026-11-22T10:00:00Z" className="w-full px-2.5 py-1.5 text-xs font-mono rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016] text-slate-900 dark:text-slate-100" />
              </div>
              <div>
                <label htmlFor="slo-detected" className="block text-[11px] font-semibold uppercase text-slate-600 dark:text-slate-400 mb-1">Detected At</label>
                <input id="slo-detected" value={sloDetectedAt} onChange={(e) => setSloDetectedAt(e.target.value)} placeholder="2026-11-22T10:00:05Z" className="w-full px-2.5 py-1.5 text-xs font-mono rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016] text-slate-900 dark:text-slate-100" />
              </div>
              <div>
                <label htmlFor="slo-fenced" className="block text-[11px] font-semibold uppercase text-slate-600 dark:text-slate-400 mb-1">Fenced At</label>
                <input id="slo-fenced" value={sloFencedAt} onChange={(e) => setSloFencedAt(e.target.value)} placeholder="2026-11-22T10:00:12Z" className="w-full px-2.5 py-1.5 text-xs font-mono rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016] text-slate-900 dark:text-slate-100" />
              </div>
              <div>
                <label htmlFor="slo-recovered" className="block text-[11px] font-semibold uppercase text-slate-600 dark:text-slate-400 mb-1">Recovered At (UTC)</label>
                <input id="slo-recovered" required value={sloRecoveredAt} onChange={(e) => setSloRecoveredAt(e.target.value)} placeholder="2026-11-22T10:00:45Z" className="w-full px-2.5 py-1.5 text-xs font-mono rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016] text-slate-900 dark:text-slate-100" />
              </div>
              <div>
                <label htmlFor="slo-backup" className="block text-[11px] font-semibold uppercase text-slate-600 dark:text-slate-400 mb-1">Last Backup At</label>
                <input id="slo-backup" value={sloLastBackupAt} onChange={(e) => setSloLastBackupAt(e.target.value)} placeholder="2026-11-22T09:57:00Z" className="w-full px-2.5 py-1.5 text-xs font-mono rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016] text-slate-900 dark:text-slate-100" />
              </div>
              <div className="flex items-end pb-1">
                <label className="flex items-center gap-2 text-xs text-slate-700 dark:text-slate-300">
                  <input type="checkbox" checked={sloIntegrityOk} onChange={(e) => setSloIntegrityOk(e.target.checked)} />
                  Data integrity verified
                </label>
              </div>
            </div>
            <button
              type="submit"
              disabled={sloLoading}
              className="px-3.5 py-1.5 text-xs font-semibold rounded-lg bg-emerald-600 hover:bg-emerald-700 text-white disabled:opacity-45 cursor-pointer"
            >
              {sloLoading ? 'Evaluating…' : 'Calculate Empirical SLO'}
            </button>
          </form>
          {sloError && (
            <p role="alert" className="text-xs text-rose-700 dark:text-rose-300 bg-rose-50 dark:bg-rose-950/30 border border-rose-200 dark:border-rose-800 rounded px-3 py-2">
              {sloError}
            </p>
          )}
          {sloReport && (
            <div className={`rounded-lg border p-3 text-xs font-mono space-y-1 ${
              sloReport.passed
                ? 'border-emerald-300 dark:border-emerald-700 bg-emerald-50 dark:bg-emerald-950/30 text-emerald-800 dark:text-emerald-200'
                : 'border-rose-300 dark:border-rose-700 bg-rose-50 dark:bg-rose-950/30 text-rose-800 dark:text-rose-200'
            }`}>
              <div className="font-semibold">
                {sloReport.scenario}: {sloReport.passed ? 'SLO PASSED' : 'SLO BREACHED'}
              </div>
              <div>
                Detection: {sloReport.detectionMs} ms · Fencing: {sloReport.fencingMs} ms · RTO: {sloReport.rtoSeconds} s · RPO: {sloReport.rpoSeconds} s · Integrity: {sloReport.integrityOk ? 'OK' : 'FAIL'}
              </div>
            </div>
          )}
        </section>
      </div>
    </div>
  );
}
