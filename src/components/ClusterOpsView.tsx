import { useCallback, useEffect, useState, type FormEvent } from 'react';
import { AlertCircle, CheckCircle2, KeyRound, MinusCircle, Package, RefreshCw, Send, Server, ShieldAlert, Terminal, Wrench, XCircle } from 'lucide-react';
import type { ClusterOverview, Role, SystemUpdateStatus } from '../types/sparkve';
import { hasPermission } from '../utils/sparkve';
import { handleTabListKeyDown } from '../utils/tabKeyboard';
import { getSubsystemBadge } from '../utils/subsystemTier';
import { RibbonBanner, RibbonKpiCard } from './RibbonKpiCard';
import { ClusterOpsTelemetryTab } from './ops-analytics/cluster-ops/ClusterOpsTelemetryTab';
import { ClusterOpsAnalyticsTab } from './ops-analytics/cluster-ops/ClusterOpsAnalyticsTab';

interface ClusterOpsViewProps {
  data: ClusterOverview;
  role: Role;
  token?: string | null;
  dark?: boolean;
  apiFetch: <T,>(url: string, options?: RequestInit) => Promise<T>;
  onToggleMaintenance: (nodeId: string) => Promise<void>;
}

export function ClusterOpsView({ data, role, token, dark, apiFetch, onToggleMaintenance }: ClusterOpsViewProps) {
  const canManage = hasPermission(role, 'cluster:manage');
  const [opsTab, setOpsTab] = useState<'overview' | 'telemetry' | 'analytics'>('overview');
  const [updates, setUpdates] = useState<SystemUpdateStatus | null>(null);
  const [updatesError, setUpdatesError] = useState('');
  const [loadingUpdates, setLoadingUpdates] = useState(false);
  const [reconcileState, setReconcileState] = useState<{
    mode: string;
    desiredCount: number;
    observedCount: number;
    driftCount: number;
    actions: Array<{ kind: string; vmId: string; name: string; nodeId: string; reason: string }>;
  } | null>(null);
  const [reconcileError, setReconcileError] = useState('');
  const [outboxState, setOutboxState] = useState<{
    configured: boolean;
    connected: boolean;
    unpublishedCount?: number;
    hubLastSeq?: number;
    hubDropped?: number;
  } | null>(null);
  const [outboxError, setOutboxError] = useState('');
  const [dispatchMsg, setDispatchMsg] = useState('');
  const [dispatching, setDispatching] = useState(false);

  const [pendingPkgs, setPendingPkgs] = useState<Array<{
    name: string;
    currentVersion?: string;
    targetVersion: string;
    archive?: string;
  }> | null>(null);
  const [pendingError, setPendingError] = useState('');

  const [csrPem, setCsrPem] = useState('');
  const [enrollNode, setEnrollNode] = useState('');
  const [enrollTtl, setEnrollTtl] = useState(30);
  const [enrollResult, setEnrollResult] = useState<{
    certPem: string;
    caCertPem: string;
    serial: string;
    subjectCn: string;
    expiresAt: string;
  } | null>(null);
  const [enrollError, setEnrollError] = useState('');
  const [enrolling, setEnrolling] = useState(false);

  const [revokeSerial, setRevokeSerial] = useState('');
  const [revokeReason, setRevokeReason] = useState('');
  const [revokeResult, setRevokeResult] = useState<{ revoked: boolean; serial: string; revokedCount: number } | null>(null);
  const [revokeError, setRevokeError] = useState('');
  const [revoking, setRevoking] = useState(false);

  const [previewKind, setPreviewKind] = useState<'rbd-move' | 'virt-v2v'>('rbd-move');
  const [srcPool, setSrcPool] = useState('');
  const [srcImage, setSrcImage] = useState('');
  const [dstPool, setDstPool] = useState('');
  const [dstImage, setDstImage] = useState('');
  const [sourceUri, setSourceUri] = useState('');
  const [previewVmName, setPreviewVmName] = useState('');
  const [outStorage, setOutStorage] = useState('');
  const [cmdPreview, setCmdPreview] = useState<{ executed: boolean; command: { binary: string; args: string[] } } | null>(null);
  const [cmdError, setCmdError] = useState('');
  const [cmdLoading, setCmdLoading] = useState(false);

  const clusterSubsystems = data.host.subsystems.filter(
    (s) => s.category === 'cluster' || s.category === 'hypervisor',
  );
  const readyCount = clusterSubsystems.filter((s) => s.available).length;

  const loadUpdates = useCallback(async () => {
    setLoadingUpdates(true);
    setUpdatesError('');
    setReconcileError('');
    setOutboxError('');
    setPendingError('');
    const [updRes, recRes, obRes, pendRes] = await Promise.allSettled([
      apiFetch<SystemUpdateStatus>('/api/system/updates'),
      apiFetch<{
        mode: string;
        desiredCount: number;
        observedCount: number;
        driftCount: number;
        actions: Array<{ kind: string; vmId: string; name: string; nodeId: string; reason: string }>;
      }>('/api/cluster/reconcile'),
      apiFetch<{
        configured: boolean;
        connected: boolean;
        unpublishedCount?: number;
        hubLastSeq?: number;
        hubDropped?: number;
      }>('/api/system/outbox'),
      apiFetch<{
        packages: Array<{ name: string; currentVersion?: string; targetVersion: string; archive?: string }>;
      }>('/api/system/updates/pending'),
    ]);
    if (updRes.status === 'fulfilled') {
      setUpdates(updRes.value);
    } else {
      setUpdates(null);
      setUpdatesError(updRes.reason instanceof Error ? updRes.reason.message : 'Unable to probe package manager status.');
    }
    if (recRes.status === 'fulfilled') {
      setReconcileState(recRes.value);
    } else {
      setReconcileState(null);
      setReconcileError(recRes.reason instanceof Error ? recRes.reason.message : 'Reconciliation drift probe unavailable.');
    }
    if (obRes.status === 'fulfilled') {
      setOutboxState(obRes.value);
    } else {
      setOutboxState(null);
      setOutboxError(obRes.reason instanceof Error ? obRes.reason.message : 'Outbox status unavailable.');
    }
    if (pendRes.status === 'fulfilled') {
      setPendingPkgs(pendRes.value.packages ?? []);
    } else {
      setPendingPkgs(null);
      setPendingError(pendRes.reason instanceof Error ? pendRes.reason.message : 'Pending APT package probe unavailable.');
    }
    setLoadingUpdates(false);
  }, [apiFetch]);

  const handleDispatchOutbox = async () => {
    setDispatching(true);
    setDispatchMsg('');
    setOutboxError('');
    try {
      const res = await apiFetch<{ dispatched: number }>('/api/system/outbox/dispatch', {
        method: 'POST',
        body: '{}',
      });
      setDispatchMsg(`Dispatched ${res.dispatched} pending outbox event(s).`);
      void loadUpdates();
    } catch (err) {
      setOutboxError(err instanceof Error ? err.message : 'Outbox dispatch failed.');
    } finally {
      setDispatching(false);
    }
  };

  const handleEnrollCSR = async (e: FormEvent) => {
    e.preventDefault();
    setEnrollError('');
    setEnrollResult(null);
    setEnrolling(true);
    try {
      const res = await apiFetch<{
        certPem: string;
        caCertPem: string;
        serial: string;
        subjectCn: string;
        expiresAt: string;
      }>('/api/cluster/enroll', {
        method: 'POST',
        body: JSON.stringify({
          csrPem: csrPem.trim(),
          nodeName: enrollNode.trim() || undefined,
          ttlDays: Number(enrollTtl),
        }),
      });
      setEnrollResult(res);
    } catch (err) {
      setEnrollError(err instanceof Error ? err.message : 'CSR enrollment failed.');
    } finally {
      setEnrolling(false);
    }
  };

  const handleRevokeCert = async (e: FormEvent) => {
    e.preventDefault();
    setRevokeError('');
    setRevokeResult(null);
    setRevoking(true);
    try {
      const res = await apiFetch<{ revoked: boolean; serial: string; revokedCount: number }>('/api/cluster/ca/revoke', {
        method: 'POST',
        body: JSON.stringify({
          serial: revokeSerial.trim(),
          reason: revokeReason.trim() || undefined,
        }),
      });
      setRevokeResult(res);
      setRevokeSerial('');
      setRevokeReason('');
    } catch (err) {
      setRevokeError(err instanceof Error ? err.message : 'Certificate revocation failed.');
    } finally {
      setRevoking(false);
    }
  };

  const handleCommandPreview = async (e: FormEvent) => {
    e.preventDefault();
    setCmdError('');
    setCmdPreview(null);
    setCmdLoading(true);
    try {
      const payload = previewKind === 'rbd-move'
        ? { kind: 'rbd-move', srcPool: srcPool.trim(), srcImage: srcImage.trim(), dstPool: dstPool.trim(), dstImage: dstImage.trim() }
        : { kind: 'virt-v2v', sourceUri: sourceUri.trim(), vmName: previewVmName.trim(), outStorage: outStorage.trim() };
      const res = await apiFetch<{ executed: boolean; command: { binary: string; args: string[] } }>(
        '/api/cluster/migrate/command-preview',
        { method: 'POST', body: JSON.stringify(payload) },
      );
      setCmdPreview(res);
    } catch (err) {
      setCmdError(err instanceof Error ? err.message : 'Command preview validation failed.');
    } finally {
      setCmdLoading(false);
    }
  };

  useEffect(() => {
    void loadUpdates();
  }, [loadUpdates]);

  return (
    <div className="space-y-5">
      <RibbonBanner
        title="Cluster Operations"
        subtitle="Host maintenance controls, Corosync/etcd readiness checks, and read-only Debian package manager status."
        ribbon="OPS"
        tone="cyan"
        icon={<Wrench className="w-5 h-5" />}
        actions={
          <button
            type="button"
            onClick={() => void loadUpdates()}
            disabled={loadingUpdates}
            className="inline-flex items-center gap-1.5 px-3 py-1.5 text-xs font-medium rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016] text-slate-700 dark:text-slate-200 hover:bg-slate-50 dark:hover:bg-slate-800 whitespace-nowrap shrink-0 cursor-pointer"
          >
            <RefreshCw className={`w-3.5 h-3.5 ${loadingUpdates ? 'motion-safe:animate-spin' : ''}`} aria-hidden="true" />
            Refresh Status
          </button>
        }
      />

      {updatesError && (
        <div role="alert" className="px-4 py-2.5 rounded-lg border border-rose-300/60 dark:border-rose-700/50 bg-rose-50 dark:bg-rose-950/30 text-xs text-rose-800 dark:text-rose-200">
          {updatesError}
        </div>
      )}

      <div className="grid grid-cols-1 sm:grid-cols-2 xl:grid-cols-4 gap-4">
        <RibbonKpiCard label="MANAGED NODES" value={data.nodes.length} subtext={data.host.hostname} ribbon="NODES" tone="blue" icon={<Server className="w-4 h-4" />} />
        <RibbonKpiCard label="PROBES READY" value={`${readyCount}/${clusterSubsystems.length}`} subtext="Cluster & hypervisor binaries" ribbon="PROBE" tone={readyCount === clusterSubsystems.length ? 'emerald' : 'amber'} icon={<ShieldAlert className="w-4 h-4" />} />
        <RibbonKpiCard label="QUORUM" value={data.quorumHealthy === null ? 'N/A' : data.quorumHealthy ? 'Healthy' : 'Degraded'} subtext={`${data.quorumVotes}/${data.quorumTotal} votes`} ribbon="HA" tone={data.quorumHealthy ? 'emerald' : 'slate'} icon={<CheckCircle2 className="w-4 h-4" />} />
        <RibbonKpiCard label="APT MANAGER" value={updates?.available ? 'Detected' : 'Missing'} subtext={updates?.packageManager ?? 'checking'} ribbon="APT" tone={updates?.available ? 'emerald' : 'amber'} icon={<Package className="w-4 h-4" />} />
      </div>

      <div
        role="tablist"
        aria-label="Cluster Operations sections"
        onKeyDown={(e) => handleTabListKeyDown(e, ['overview', 'telemetry', 'analytics'] as const, opsTab, setOpsTab)}
        className="flex items-center gap-1 p-1 rounded-lg bg-slate-200/70 dark:bg-[#121922] border border-slate-200 dark:border-slate-800 max-w-full w-fit overflow-x-auto"
      >
        {([
          ['overview', 'Overview / Controls'],
          ['telemetry', 'Telemetry'],
          ['analytics', 'Analytics'],
        ] as const).map(([id, label]) => (
          <button
            key={id}
            type="button"
            role="tab"
            id={`cluster-ops-tab-${id}`}
            aria-selected={opsTab === id}
            aria-controls={`cluster-ops-panel-${id}`}
            tabIndex={opsTab === id ? 0 : -1}
            onClick={() => setOpsTab(id)}
            className={`px-3 py-1.5 text-xs font-medium rounded-md transition-colors whitespace-nowrap shrink-0 cursor-pointer ${
              opsTab === id
                ? 'bg-white dark:bg-slate-800 text-slate-900 dark:text-slate-100 shadow-xs'
                : 'text-slate-600 dark:text-slate-400 hover:text-slate-900 dark:hover:text-slate-100'
            }`}
          >
            {label}
          </button>
        ))}
      </div>

      {opsTab === 'telemetry' && (
        <div role="tabpanel" id="cluster-ops-panel-telemetry" aria-labelledby="cluster-ops-tab-telemetry">
          <ClusterOpsTelemetryTab token={token} dark={dark} />
        </div>
      )}
      {opsTab === 'analytics' && (
        <div role="tabpanel" id="cluster-ops-panel-analytics" aria-labelledby="cluster-ops-tab-analytics">
          <ClusterOpsAnalyticsTab token={token} dark={dark} />
        </div>
      )}
      {opsTab === 'overview' && (
      <div role="tabpanel" id="cluster-ops-panel-overview" aria-labelledby="cluster-ops-tab-overview" className="space-y-5">
      <div className="grid grid-cols-1 lg:grid-cols-2 gap-5">
        <section className="rounded-xl border border-slate-200 dark:border-slate-800 bg-white dark:bg-[#121922] p-5 space-y-3">
          <h2 className="text-sm font-semibold text-slate-900 dark:text-slate-100">Node Maintenance Controls</h2>
          <div className="space-y-2.5">
            {data.nodes.map((node) => (
              <div key={node.id} className="flex items-center justify-between gap-3 rounded-lg border border-slate-200 dark:border-slate-800 p-3">
                <div className="min-w-0">
                  <div className="text-xs font-semibold text-slate-900 dark:text-slate-100">{node.hostname}</div>
                  <div className="text-[11px] font-mono text-slate-500 dark:text-slate-400">
                    {node.ip} · {node.status} · HA: {node.haState}
                  </div>
                </div>
                <button
                  type="button"
                  disabled={!canManage}
                  onClick={() => void onToggleMaintenance(node.id)}
                  className="px-3 py-1.5 text-xs font-medium rounded-lg border border-amber-300 dark:border-amber-700 text-amber-800 dark:text-amber-300 hover:bg-amber-50 dark:hover:bg-amber-950/30 disabled:opacity-45 whitespace-nowrap cursor-pointer"
                >
                  {node.status === 'maintenance' ? 'Exit Maintenance' : 'Enter Maintenance'}
                </button>
              </div>
            ))}
          </div>
        </section>

        <section className="rounded-xl border border-slate-200 dark:border-slate-800 bg-white dark:bg-[#121922] p-5 space-y-3">
          <h2 className="text-sm font-semibold text-slate-900 dark:text-slate-100">System Updates (Read-Only)</h2>
          <div className="rounded-lg border border-slate-200 dark:border-slate-800 p-4 text-xs space-y-1.5">
            <div className="flex items-center justify-between">
              <span className="font-semibold text-slate-900 dark:text-slate-100">Package Manager</span>
              <span className="font-mono text-slate-600 dark:text-slate-300">{updates?.packageManager ?? 'checking…'}</span>
            </div>
            <div className="text-slate-500 dark:text-slate-400">
              {updates?.reason ?? 'Probing host package manager availability…'}
            </div>
            <div className="text-[11px] font-mono text-slate-600 dark:text-slate-400 pt-1">
              Kernel: {data.host.kernel} · OS: {data.host.osName}
              {pendingPkgs !== null ? ` · Pending APT upgrades: ${pendingPkgs.length}` : ''}
            </div>
            {pendingError && (
              <p role="alert" className="text-xs text-amber-700 dark:text-amber-300 pt-1">
                Pending APT probe: {pendingError}
              </p>
            )}
            {pendingPkgs && pendingPkgs.length > 0 && (
              <div className="pt-2 space-y-1 max-h-36 overflow-y-auto border-t border-slate-200 dark:border-slate-800">
                {pendingPkgs.slice(0, 12).map((pkg) => (
                  <div key={pkg.name} className="flex items-center justify-between gap-2 text-[11px] font-mono">
                    <span className="truncate text-slate-800 dark:text-slate-200">{pkg.name}</span>
                    <span className="text-amber-700 dark:text-amber-300 shrink-0">{pkg.currentVersion ?? '?'} → {pkg.targetVersion}</span>
                  </div>
                ))}
              </div>
            )}
          </div>
        </section>
      </div>

      <section className="rounded-xl border border-slate-200 dark:border-slate-800 bg-white dark:bg-[#121922] p-5 space-y-3">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div>
            <h2 className="text-sm font-semibold text-slate-900 dark:text-slate-100">Desired vs Observed Drift</h2>
            <p className="text-xs text-slate-500 dark:text-slate-400">Live advisory reconciliation against libvirt observed domains (no silent mutations).</p>
          </div>
          {reconcileState && (
            <span className="font-mono text-[11px] px-2 py-0.5 rounded bg-slate-100 dark:bg-slate-800 text-slate-700 dark:text-slate-200">
              {reconcileState.mode} · desired {reconcileState.desiredCount} · observed {reconcileState.observedCount} · drift {reconcileState.driftCount}
            </span>
          )}
        </div>
        {reconcileError && (
          <p className="text-xs text-amber-700 dark:text-amber-300">{reconcileError}</p>
        )}
        {reconcileState && reconcileState.actions.length === 0 && (
          <p className="text-xs text-emerald-700 dark:text-emerald-300">No drift detected between desired specs and observed libvirt domains.</p>
        )}
        {reconcileState && reconcileState.actions.length > 0 && (
          <div className="space-y-1.5">
            {reconcileState.actions.slice(0, 10).map((act, idx) => (
              <div key={`${act.vmId}-${idx}`} className="flex flex-wrap items-center justify-between gap-2 rounded border border-slate-200 dark:border-slate-800 px-3 py-2 text-xs">
                <span className="font-mono font-semibold text-slate-900 dark:text-slate-100">{act.name || act.vmId}</span>
                <span className="font-mono text-[11px] text-amber-700 dark:text-amber-300">{act.kind}</span>
                <span className="text-slate-500 dark:text-slate-400 truncate max-w-md">{act.reason}</span>
              </div>
            ))}
          </div>
        )}
        <div className="flex flex-wrap items-center justify-between gap-2 pt-2 border-t border-slate-200 dark:border-slate-800">
          <div className="space-y-0.5 min-w-0">
            <div className="text-[11px] font-mono text-slate-600 dark:text-slate-400">
              {outboxState
                ? `Outbox DB: ${outboxState.connected ? `connected (${outboxState.unpublishedCount ?? 0} pending)` : 'unavailable'} · SSE hub seq ${outboxState.hubLastSeq ?? 0} (dropped ${outboxState.hubDropped ?? 0})`
                : 'Outbox DB status unavailable'}
            </div>
            {outboxError && (
              <p role="alert" className="text-[11px] text-rose-700 dark:text-rose-300">{outboxError}</p>
            )}
            {dispatchMsg && (
              <p role="status" className="text-[11px] text-emerald-700 dark:text-emerald-300">{dispatchMsg}</p>
            )}
          </div>
          <button
            type="button"
            disabled={!canManage || dispatching}
            onClick={() => void handleDispatchOutbox()}
            className="inline-flex items-center gap-1.5 px-3 py-1.5 text-xs font-medium rounded-lg border border-blue-600 text-blue-700 dark:text-blue-300 hover:bg-blue-50 dark:hover:bg-blue-500/10 disabled:opacity-45 whitespace-nowrap cursor-pointer"
          >
            <Send className="w-3.5 h-3.5" aria-hidden="true" />
            {dispatching ? 'Dispatching…' : 'Dispatch Outbox'}
          </button>
        </div>
      </section>

      <div className="grid grid-cols-1 xl:grid-cols-2 gap-5">
        <section className="rounded-xl border border-slate-200 dark:border-slate-800 bg-white dark:bg-[#121922] p-5 space-y-4">
          <h2 className="text-sm font-semibold text-slate-900 dark:text-slate-100 flex items-center gap-2">
            <KeyRound className="w-4 h-4 text-blue-600 dark:text-blue-400" aria-hidden="true" />
            Cluster mTLS Enrollment &amp; Revocation
          </h2>
          <form onSubmit={handleEnrollCSR} className="space-y-2.5">
            <div>
              <label htmlFor="enroll-csr" className="block text-[11px] font-semibold uppercase text-slate-600 dark:text-slate-400 mb-1">Node CSR (PEM)</label>
              <textarea
                id="enroll-csr"
                required
                rows={3}
                value={csrPem}
                onChange={(e) => setCsrPem(e.target.value)}
                placeholder="-----BEGIN CERTIFICATE REQUEST-----"
                className="w-full px-3 py-2 text-xs font-mono rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016] text-slate-900 dark:text-slate-100"
              />
            </div>
            <div className="grid grid-cols-1 sm:grid-cols-3 gap-2">
              <div className="sm:col-span-2">
                <label htmlFor="enroll-node" className="block text-[11px] font-semibold uppercase text-slate-600 dark:text-slate-400 mb-1">Node Label (optional)</label>
                <input
                  id="enroll-node"
                  value={enrollNode}
                  onChange={(e) => setEnrollNode(e.target.value)}
                  placeholder="pve-node-02"
                  className="w-full px-3 py-1.5 text-xs font-mono rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016] text-slate-900 dark:text-slate-100"
                />
              </div>
              <div>
                <label htmlFor="enroll-ttl" className="block text-[11px] font-semibold uppercase text-slate-600 dark:text-slate-400 mb-1">TTL (days)</label>
                <input
                  id="enroll-ttl"
                  type="number"
                  min={1}
                  max={90}
                  value={enrollTtl}
                  onChange={(e) => setEnrollTtl(Number(e.target.value))}
                  className="w-full px-3 py-1.5 text-xs font-mono rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016] text-slate-900 dark:text-slate-100"
                />
              </div>
            </div>
            <button
              type="submit"
              disabled={!canManage || enrolling}
              className="px-3.5 py-1.5 text-xs font-semibold rounded-lg bg-blue-600 hover:bg-blue-700 text-white disabled:opacity-45 cursor-pointer"
            >
              {enrolling ? 'Signing CSR…' : 'Sign Node CSR'}
            </button>
            {enrollError && (
              <p role="alert" className="text-xs text-rose-700 dark:text-rose-300 bg-rose-50 dark:bg-rose-950/30 border border-rose-200 dark:border-rose-800 rounded px-3 py-2">
                {enrollError}
              </p>
            )}
            {enrollResult && (
              <div className="space-y-1.5 rounded-lg border border-emerald-300 dark:border-emerald-700 bg-emerald-50/70 dark:bg-emerald-950/30 p-3 text-[11px] font-mono">
                <div className="text-emerald-800 dark:text-emerald-200 font-semibold">
                  Issued CN={enrollResult.subjectCn} · Serial {enrollResult.serial} · Expires {enrollResult.expiresAt.slice(0, 10)}
                </div>
                <pre className="p-2 rounded bg-slate-950 text-slate-100 overflow-x-auto max-h-28">{enrollResult.certPem}</pre>
              </div>
            )}
          </form>

          <form onSubmit={handleRevokeCert} className="pt-3 border-t border-slate-200 dark:border-slate-800 space-y-2.5">
            <div className="text-xs font-semibold text-slate-800 dark:text-slate-200">Revoke Issued Certificate Serial</div>
            <div className="grid grid-cols-1 sm:grid-cols-2 gap-2">
              <input
                required
                aria-label="Certificate hex serial number"
                value={revokeSerial}
                onChange={(e) => setRevokeSerial(e.target.value)}
                placeholder="Hex serial (e.g. 1a:2b:3c)"
                className="px-3 py-1.5 text-xs font-mono rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016] text-slate-900 dark:text-slate-100"
              />
              <input
                aria-label="Revocation reason"
                value={revokeReason}
                onChange={(e) => setRevokeReason(e.target.value)}
                placeholder="Reason (optional)"
                className="px-3 py-1.5 text-xs rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016] text-slate-900 dark:text-slate-100"
              />
            </div>
            <button
              type="submit"
              disabled={!canManage || revoking}
              className="px-3 py-1.5 text-xs font-semibold rounded-lg border border-rose-500 text-rose-700 dark:text-rose-300 hover:bg-rose-50 dark:hover:bg-rose-950/30 disabled:opacity-45 cursor-pointer"
            >
              {revoking ? 'Revoking…' : 'Revoke Serial'}
            </button>
            {revokeError && (
              <p role="alert" className="text-xs text-rose-700 dark:text-rose-300">{revokeError}</p>
            )}
            {revokeResult && (
              <p role="status" className="text-xs font-mono text-amber-800 dark:text-amber-300">
                Revoked {revokeResult.serial} · Total CRL count: {revokeResult.revokedCount}
              </p>
            )}
          </form>
        </section>

        <section className="rounded-xl border border-slate-200 dark:border-slate-800 bg-white dark:bg-[#121922] p-5 space-y-3">
          <div>
            <h2 className="text-sm font-semibold text-slate-900 dark:text-slate-100 flex items-center gap-2">
              <Terminal className="w-4 h-4 text-cyan-600 dark:text-cyan-400" aria-hidden="true" />
              Migration Command Preview (Shell-Free Argv)
            </h2>
            <p className="text-xs text-slate-600 dark:text-slate-400 mt-0.5">
              Validates <span className="font-mono">rbd cp</span> and <span className="font-mono">virt-v2v</span> arguments via Go API without executing commands.
            </p>
          </div>
          <div className="flex gap-2">
            {(['rbd-move', 'virt-v2v'] as const).map((k) => (
              <button
                key={k}
                type="button"
                onClick={() => { setPreviewKind(k); setCmdPreview(null); setCmdError(''); }}
                className={`px-3 py-1.5 text-xs font-medium rounded-lg border cursor-pointer ${
                  previewKind === k
                    ? 'border-blue-600 bg-blue-50 text-blue-700 dark:bg-blue-500/15 dark:text-blue-300'
                    : 'border-slate-300 dark:border-slate-700 text-slate-600 dark:text-slate-400'
                }`}
              >
                {k === 'rbd-move' ? 'Ceph RBD Move' : 'virt-v2v Import'}
              </button>
            ))}
          </div>
          <form onSubmit={handleCommandPreview} className="space-y-2.5">
            {previewKind === 'rbd-move' ? (
              <div className="grid grid-cols-1 sm:grid-cols-2 gap-2">
                <input required aria-label="Source RBD pool" value={srcPool} onChange={(e) => setSrcPool(e.target.value)} placeholder="Source pool (rbd-fast)" className="px-3 py-1.5 text-xs font-mono rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016] text-slate-900 dark:text-slate-100" />
                <input required aria-label="Source RBD image" value={srcImage} onChange={(e) => setSrcImage(e.target.value)} placeholder="Source image (vm-100-disk-0)" className="px-3 py-1.5 text-xs font-mono rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016] text-slate-900 dark:text-slate-100" />
                <input required aria-label="Destination RBD pool" value={dstPool} onChange={(e) => setDstPool(e.target.value)} placeholder="Destination pool (rbd-archive)" className="px-3 py-1.5 text-xs font-mono rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016] text-slate-900 dark:text-slate-100" />
                <input required aria-label="Destination RBD image" value={dstImage} onChange={(e) => setDstImage(e.target.value)} placeholder="Destination image (vm-100-disk-0)" className="px-3 py-1.5 text-xs font-mono rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016] text-slate-900 dark:text-slate-100" />
              </div>
            ) : (
              <div className="space-y-2">
                <input required aria-label="vCenter or libvirt source URI" value={sourceUri} onChange={(e) => setSourceUri(e.target.value)} placeholder="qemu+tls://src-host/system (tcp:// blocked)" className="w-full px-3 py-1.5 text-xs font-mono rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016] text-slate-900 dark:text-slate-100" />
                <div className="grid grid-cols-1 sm:grid-cols-2 gap-2">
                  <input required aria-label="Source VM name" value={previewVmName} onChange={(e) => setPreviewVmName(e.target.value)} placeholder="VM name (app-01)" className="px-3 py-1.5 text-xs font-mono rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016] text-slate-900 dark:text-slate-100" />
                  <input required aria-label="Output libvirt storage pool" value={outStorage} onChange={(e) => setOutStorage(e.target.value)} placeholder="Output pool (default)" className="px-3 py-1.5 text-xs font-mono rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016] text-slate-900 dark:text-slate-100" />
                </div>
              </div>
            )}
            <button
              type="submit"
              disabled={cmdLoading}
              className="px-3.5 py-1.5 text-xs font-semibold rounded-lg bg-slate-900 dark:bg-slate-700 hover:bg-slate-800 dark:hover:bg-slate-600 text-white disabled:opacity-45 cursor-pointer"
            >
              {cmdLoading ? 'Validating…' : 'Preview Argv Command'}
            </button>
          </form>
          {cmdError && (
            <p role="alert" className="text-xs text-rose-700 dark:text-rose-300 bg-rose-50 dark:bg-rose-950/30 border border-rose-200 dark:border-rose-800 rounded px-3 py-2">
              {cmdError}
            </p>
          )}
          {cmdPreview && (
            <div className="space-y-1">
              <div className="text-[11px] font-mono text-slate-600 dark:text-slate-400">executed: {String(cmdPreview.executed)}</div>
              <pre className="p-3 rounded-md bg-slate-950 text-slate-100 font-mono text-xs overflow-x-auto">
                {[cmdPreview.command.binary, ...cmdPreview.command.args].join(' ')}
              </pre>
            </div>
          )}
        </section>
      </div>

      <section className="rounded-xl border border-slate-200 dark:border-slate-800 bg-white dark:bg-[#121922] p-5">
        <h2 className="text-sm font-semibold text-slate-900 dark:text-slate-100 mb-3">Cluster & Hypervisor Readiness Checklist</h2>
        <div className="grid grid-cols-1 md:grid-cols-2 gap-2.5">
          {clusterSubsystems.map((sub) => {
            const badge = getSubsystemBadge(sub);
            return (
              <div key={sub.id} className="flex items-start justify-between gap-3 rounded-lg border border-slate-200 dark:border-slate-800 p-3">
                <div className="flex items-start gap-2 min-w-0">
                  {badge.tone === 'ok' ? (
                    <CheckCircle2 className="w-4 h-4 text-emerald-500 shrink-0 mt-0.5" aria-hidden="true" />
                  ) : badge.tone === 'error' ? (
                    <XCircle className="w-4 h-4 text-rose-500 shrink-0 mt-0.5" aria-hidden="true" />
                  ) : badge.tone === 'warn' ? (
                    <AlertCircle className="w-4 h-4 text-amber-500 shrink-0 mt-0.5" aria-hidden="true" />
                  ) : (
                    <MinusCircle className="w-4 h-4 text-slate-400 shrink-0 mt-0.5" aria-hidden="true" />
                  )}
                  <div className="min-w-0">
                    <div className="text-xs font-semibold text-slate-900 dark:text-slate-100">{sub.name}</div>
                    <div className="text-[11px] text-slate-500 dark:text-slate-400 mt-0.5">{sub.reason}</div>
                  </div>
                </div>
                <span className={`inline-flex items-center rounded-md border px-2 py-0.5 font-mono text-[10px] uppercase whitespace-nowrap shrink-0 ${badge.pillCls}`}>
                  {badge.shortLabel}
                </span>
              </div>
            );
          })}
        </div>
      </section>
      </div>
      )}
    </div>
  );
}
