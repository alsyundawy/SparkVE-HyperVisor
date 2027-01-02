import { useCallback, useEffect, useRef, useState } from 'react';
import { Activity, AlertTriangle, Database, HardDrive, Layers, RefreshCw, Server } from 'lucide-react';
import type { ClusterOverview, SubsystemStatus } from '../types/sparkve';
import { getSubsystemBadge } from '../utils/subsystemTier';
import { RibbonBanner, RibbonKpiCard } from './RibbonKpiCard';

interface CephMonitorViewProps {
  data: ClusterOverview;
  apiFetch: <T,>(url: string, options?: RequestInit) => Promise<T>;
}

interface CephLiveStatus {
  available: boolean;
  health: string;
  fsid?: string;
  mons: number;
  osdsTotal: number;
  osdsUp: number;
  osdsIn: number;
  totalBytes: number;
  usedBytes: number;
  availBytes: number;
  pgs: number;
  checkedAt?: string;
}

export function CephMonitorView({ data, apiFetch }: CephMonitorViewProps) {
  const [checking, setChecking] = useState(true);
  const [probeError, setProbeError] = useState<string>('');
  const [liveStatus, setLiveStatus] = useState<CephLiveStatus | null>(null);
  const [lastChecked, setLastChecked] = useState<string | null>(null);
  const probeAbortRef = useRef<AbortController | null>(null);
  const mountedRef = useRef(true);

  const cephSubsystems: SubsystemStatus[] = data.host.subsystems.filter(
    (s) => s.id === 'ceph_cli' || s.id === 'ceph',
  );
  const available = Boolean(liveStatus?.available) || (cephSubsystems.length > 0 && cephSubsystems.every((s) => s.available));

  const probeStatus = useCallback(async () => {
    probeAbortRef.current?.abort();
    const ctrl = new AbortController();
    probeAbortRef.current = ctrl;
    setChecking(true);
    setProbeError('');
    try {
      const st = await apiFetch<CephLiveStatus>('/api/ceph/status', { signal: ctrl.signal });
      if (!mountedRef.current || ctrl.signal.aborted) return;
      setLiveStatus(st);
      setLastChecked(st.checkedAt || new Date().toISOString());
    } catch (err) {
      if (!mountedRef.current || ctrl.signal.aborted) return;
      setLiveStatus(null);
      setProbeError(err instanceof Error ? err.message : 'Ceph cluster unavailable.');
      setLastChecked(new Date().toISOString());
    } finally {
      if (mountedRef.current && !ctrl.signal.aborted) {
        setChecking(false);
      }
    }
  }, [apiFetch]);

  useEffect(() => {
    mountedRef.current = true;
    void probeStatus();
    return () => {
      mountedRef.current = false;
      probeAbortRef.current?.abort();
    };
  }, [probeStatus]);

  return (
    <div className="space-y-5">
      <RibbonBanner
        title="Ceph Cluster Monitoring"
        subtitle="Real-time monitor quorum, OSD distribution, pool capacity, and RBD I/O telemetry reported directly from host Ceph probes."
        ribbon="CEPH"
        tone="amber"
        icon={<Activity className="w-5 h-5" />}
        actions={
          <button
            type="button"
            onClick={() => void probeStatus()}
            disabled={checking}
            className="inline-flex items-center gap-1.5 px-3 py-1.5 text-xs font-medium rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016] text-slate-700 dark:text-slate-200 hover:bg-slate-50 dark:hover:bg-slate-800 whitespace-nowrap shrink-0 cursor-pointer"
          >
            <RefreshCw className={`w-3.5 h-3.5 ${checking ? 'motion-safe:animate-spin' : ''}`} aria-hidden="true" />
            Refresh Probe
          </button>
        }
      />

      <div
        className={`flex items-start gap-3 px-4 py-3 rounded-xl border text-xs ${
          liveStatus?.available
            ? 'border-emerald-200 dark:border-emerald-800/70 bg-emerald-50/80 dark:bg-emerald-950/30 text-emerald-800 dark:text-emerald-200'
            : 'border-amber-200 dark:border-amber-800/70 bg-amber-50/80 dark:bg-amber-950/30 text-amber-800 dark:text-amber-200'
        }`}
      >
        <AlertTriangle className="w-4 h-4 shrink-0 mt-0.5" aria-hidden="true" />
        <div>
          <span className="font-semibold">
            {liveStatus?.available
              ? `Live Ceph cluster connected (${liveStatus.health})`
              : available
                ? 'Ceph CLI detected:'
                : 'Ceph backend unavailable (HTTP 503):'}
          </span>{' '}
          {liveStatus?.available
            ? `FSID ${liveStatus.fsid || 'unknown'} · ${liveStatus.mons} MONs · ${liveStatus.osdsUp}/${liveStatus.osdsTotal} OSDs up · ${liveStatus.pgs} PGs`
            : probeError || 'Live cluster health cannot be retrieved on this host without ceph/cephadm CLI and /etc/ceph/ceph.conf.'}
          {lastChecked && (
            <span className="ml-2 font-mono text-[11px] opacity-80">
              Checked {new Date(lastChecked).toLocaleTimeString()}
            </span>
          )}
        </div>
      </div>

      <div className="grid grid-cols-1 sm:grid-cols-2 xl:grid-cols-4 gap-4">
        <RibbonKpiCard
          label="CLUSTER HEALTH"
          value={liveStatus?.available ? liveStatus.health : probeError ? 'Unavailable' : checking ? 'Probing…' : available ? 'Pending' : 'N/A'}
          subtext={liveStatus?.available ? `${liveStatus.mons} MON quorum · ${liveStatus.pgs} PGs` : 'No synthetic health state fabricated'}
          ribbon="HEALTH"
          tone={liveStatus?.health === 'HEALTH_OK' ? 'emerald' : liveStatus?.available ? 'amber' : 'slate'}
          icon={<Activity className="w-4 h-4" />}
        />
        <RibbonKpiCard
          label="ACTIVE OSDS"
          value={liveStatus?.available ? `${liveStatus.osdsUp}/${liveStatus.osdsTotal}` : '—'}
          subtext={liveStatus?.available ? `${liveStatus.osdsIn} in · ${(liveStatus.totalBytes / (1024 ** 3)).toFixed(1)} GiB raw` : 'Not connected · requires ceph osd tree'}
          ribbon="OSDS"
          tone={liveStatus?.available && liveStatus.osdsUp === liveStatus.osdsTotal ? 'emerald' : 'amber'}
          icon={<HardDrive className="w-4 h-4" />}
        />
        <RibbonKpiCard
          label="CONFIGURED POOLS"
          value={data.storages.filter((s) => s.type === 'Ceph-RBD').length}
          subtext="SparkVE-HyperVisor Ceph-RBD storage entries"
          ribbon="POOLS"
          tone="blue"
          icon={<Database className="w-4 h-4" />}
        />
        <RibbonKpiCard
          label="BOOTSTRAP PLANS"
          value={data.cephPlans.length}
          subtext="Managed under Ceph Management"
          ribbon="PLANS"
          tone="violet"
          icon={<Layers className="w-4 h-4" />}
        />
      </div>

      <div className="grid grid-cols-1 lg:grid-cols-2 gap-5">
        <section className="rounded-xl border border-slate-200 dark:border-slate-800 bg-white dark:bg-[#121922] p-5">
          <h2 className="text-sm font-semibold text-slate-900 dark:text-slate-100 mb-3">Host Ceph Subsystem Probes</h2>
          <div className="space-y-2.5">
            {cephSubsystems.map((sub) => {
              const badge = getSubsystemBadge(sub);
              return (
                <div
                  key={sub.id}
                  className="flex items-start justify-between gap-3 rounded-lg border border-slate-200 dark:border-slate-800 p-3"
                >
                  <div className="min-w-0">
                    <div className="text-xs font-semibold text-slate-900 dark:text-slate-100">{sub.name}</div>
                    <div className="text-[11px] text-slate-500 dark:text-slate-400 mt-0.5">{sub.reason}</div>
                  </div>
                  <span
                    className={`px-2 py-0.5 rounded-md border font-mono text-[10px] uppercase shrink-0 ${badge.pillCls}`}
                  >
                    {badge.shortLabel}
                  </span>
                </div>
              );
            })}
          </div>
        </section>

        <section className="rounded-xl border border-slate-200 dark:border-slate-800 bg-white dark:bg-[#121922] p-5">
          <h2 className="text-sm font-semibold text-slate-900 dark:text-slate-100 mb-3">Live Monitors &amp; OSD Topology</h2>
          {liveStatus?.available ? (
            <div className="space-y-3 text-xs">
              <div className="grid grid-cols-2 sm:grid-cols-3 gap-2 font-mono">
                <div className="rounded-lg border border-slate-200 dark:border-slate-800 bg-slate-50 dark:bg-[#0B1016] p-3">
                  <div className="text-[10px] uppercase text-slate-600 dark:text-slate-400">Health</div>
                  <div className="mt-1 font-semibold text-slate-900 dark:text-slate-100">{liveStatus.health}</div>
                </div>
                <div className="rounded-lg border border-slate-200 dark:border-slate-800 bg-slate-50 dark:bg-[#0B1016] p-3">
                  <div className="text-[10px] uppercase text-slate-600 dark:text-slate-400">Monitors</div>
                  <div className="mt-1 font-semibold text-slate-900 dark:text-slate-100">{liveStatus.mons} quorum</div>
                </div>
                <div className="rounded-lg border border-slate-200 dark:border-slate-800 bg-slate-50 dark:bg-[#0B1016] p-3">
                  <div className="text-[10px] uppercase text-slate-600 dark:text-slate-400">Placement Groups</div>
                  <div className="mt-1 font-semibold text-slate-900 dark:text-slate-100">{liveStatus.pgs}</div>
                </div>
                <div className="rounded-lg border border-slate-200 dark:border-slate-800 bg-slate-50 dark:bg-[#0B1016] p-3">
                  <div className="text-[10px] uppercase text-slate-600 dark:text-slate-400">OSDs Up / In / Total</div>
                  <div className="mt-1 font-semibold text-slate-900 dark:text-slate-100">{liveStatus.osdsUp} / {liveStatus.osdsIn} / {liveStatus.osdsTotal}</div>
                </div>
                <div className="rounded-lg border border-slate-200 dark:border-slate-800 bg-slate-50 dark:bg-[#0B1016] p-3">
                  <div className="text-[10px] uppercase text-slate-600 dark:text-slate-400">Used / Raw</div>
                  <div className="mt-1 font-semibold text-slate-900 dark:text-slate-100">
                    {(liveStatus.usedBytes / (1024 ** 3)).toFixed(1)} / {(liveStatus.totalBytes / (1024 ** 3)).toFixed(1)} GiB
                  </div>
                </div>
                <div className="rounded-lg border border-slate-200 dark:border-slate-800 bg-slate-50 dark:bg-[#0B1016] p-3">
                  <div className="text-[10px] uppercase text-slate-600 dark:text-slate-400">Available</div>
                  <div className="mt-1 font-semibold text-slate-900 dark:text-slate-100">
                    {(liveStatus.availBytes / (1024 ** 3)).toFixed(1)} GiB
                  </div>
                </div>
              </div>
              <div className="text-[11px] font-mono text-slate-600 dark:text-slate-400">
                FSID: {liveStatus.fsid || 'unavailable'}
                {liveStatus.checkedAt ? ` · Sampled ${liveStatus.checkedAt.replace('T', ' ').slice(0, 19)}Z` : ''}
              </div>
            </div>
          ) : (
            <div className="rounded-lg border border-dashed border-slate-300 dark:border-slate-700 px-6 py-10 text-center">
              <Server className="w-8 h-8 mx-auto text-slate-400 dark:text-slate-600 mb-2" aria-hidden="true" />
              <div className="text-sm font-medium text-slate-700 dark:text-slate-300">No live Ceph cluster telemetry</div>
              <p className="text-xs text-slate-600 dark:text-slate-400 mt-1">
                Connect a Debian host running <span className="font-mono">cephadm</span> with <span className="font-mono">/etc/ceph/ceph.conf</span> to stream real PG, OSD, and RBD throughput metrics.
              </p>
            </div>
          )}
        </section>
      </div>

      <section className="rounded-xl border border-slate-200 dark:border-slate-800 bg-white dark:bg-[#121922] p-5">
        <h2 className="text-sm font-semibold text-slate-900 dark:text-slate-100 mb-3">Registered Ceph-RBD Pools</h2>
        {data.storages.filter((s) => s.type === 'Ceph-RBD').length === 0 ? (
          <div className="text-xs text-slate-500 dark:text-slate-400 py-4">
            No Ceph-RBD storage pools registered yet. Add one in Storage or define a cluster bootstrap plan under Ceph Management.
          </div>
        ) : (
          <div className="overflow-x-auto">
            <table className="w-full min-w-[540px] text-left text-xs">
              <thead>
                <tr className="border-b border-slate-200 dark:border-slate-800 text-[11px] uppercase tracking-wide text-slate-500 dark:text-slate-400">
                  <th scope="col" className="py-2 pr-3">Name</th>
                  <th scope="col" className="py-2 px-3">Monitors</th>
                  <th scope="col" className="py-2 px-3">Pool</th>
                  <th scope="col" className="py-2 px-3">Verified</th>
                  <th scope="col" className="py-2 pl-3">Note</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-slate-100 dark:divide-slate-800/80">
                {data.storages
                  .filter((s) => s.type === 'Ceph-RBD')
                  .map((s) => (
                    <tr key={s.id}>
                      <td className="py-2.5 pr-3 font-semibold text-slate-900 dark:text-slate-100">{s.name}</td>
                      <td className="py-2.5 px-3 font-mono text-slate-600 dark:text-slate-400">{s.monitors || '—'}</td>
                      <td className="py-2.5 px-3 font-mono text-slate-600 dark:text-slate-400">{s.poolName || '—'}</td>
                      <td className="py-2.5 px-3">{s.verified ? 'Yes' : 'No'}</td>
                      <td className="py-2.5 pl-3 text-slate-500 dark:text-slate-400">{s.verificationNote}</td>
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
