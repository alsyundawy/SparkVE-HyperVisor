import { useState } from 'react';
import { APP_VERSION_LABEL } from '../utils/version';
import {
  ResponsiveContainer,
  AreaChart,
  Area,
  BarChart,
  Bar,
  XAxis,
  YAxis,
  CartesianGrid,
  Tooltip,
} from 'recharts';
import { AlertCircle, ArrowDown, ArrowUp, CheckCircle2, MinusCircle, RotateCcw, SlidersHorizontal, XCircle } from 'lucide-react';
import type { ClusterOverview, NavSection, WidgetConfig } from '../types/sparkve';
import { DEFAULT_WIDGETS, formatPercent, formatUptime, reorderWidgets } from '../utils/sparkve';
import { getSubsystemBadge } from '../utils/subsystemTier';
import { RibbonKpiCard } from './RibbonKpiCard';
import { StatusText } from './StatusText';

interface OverviewViewProps {
  data: ClusterOverview;
  widgets: WidgetConfig[];
  onChangeWidgets: (next: WidgetConfig[]) => void;
  onNavigate: (section: NavSection) => void;
  dark: boolean;
}

export function OverviewView({ data, widgets, onChangeWidgets, onNavigate, dark }: OverviewViewProps) {
  const [customizeOpen, setCustomizeOpen] = useState(false);

  const axisColor = dark ? '#94a3b8' : '#475569';
  const gridColor = dark ? '#1e293b' : '#e2e8f0';
  const tooltipBg = dark ? '#0f172a' : '#ffffff';
  const tooltipBorder = dark ? '#334155' : '#cbd5e1';

  const host = data.host;
  const memTotalGb = Math.round((host.memoryTotalBytes / 1024 ** 3) * 10) / 10;
  const memUsedGb = Math.round((Math.max(0, host.memoryTotalBytes - host.memoryAvailableBytes) / 1024 ** 3) * 10) / 10;
  const memPct = formatPercent(memUsedGb, memTotalGb);
  const diskTotalGb = host.rootDiskTotalBytes !== null ? Math.round((host.rootDiskTotalBytes / 1024 ** 3) * 10) / 10 : null;
  const diskUsedGb = host.rootDiskUsedBytes !== null ? Math.round((host.rootDiskUsedBytes / 1024 ** 3) * 10) / 10 : null;
  const diskPct = diskTotalGb !== null && diskUsedGb !== null ? formatPercent(diskUsedGb, diskTotalGb) : null;
  const latest = data.telemetry[data.telemetry.length - 1];
  const readyCount = host.subsystems.filter((s) => s.available).length;

  const dockerPlans = data.orchestrators.filter((o) => o.kind === 'docker');
  const k8sPlans = data.orchestrators.filter((o) => o.kind === 'kubernetes');
  const podmanPlans = data.orchestrators.filter((o) => o.kind === 'podman');
  const vagrantPlans = data.orchestrators.filter((o) => o.kind === 'vagrant');

  const sortedWidgets = [...widgets].sort((a, b) => a.order - b.order);

  const toggleWidget = (id: string) => {
    onChangeWidgets(widgets.map((w) => (w.id === id ? { ...w, visible: !w.visible } : w)));
  };

  const renderWidget = (id: string) => {
    switch (id) {
      case 'kpis':
        return (
          <section key="kpis" aria-label="Live host and platform KPIs" className="grid grid-cols-1 sm:grid-cols-2 xl:grid-cols-3 2xl:grid-cols-6 gap-4 min-w-0">
            <RibbonKpiCard
              label="Instances"
              value={data.instances.length}
              subtext={data.hypervisorAvailable ? 'Live KVM workloads' : 'Hypervisor unavailable'}
              ribbon="VMS"
              tone="blue"
              icon={<i className="fa-solid fa-server text-sm" />}
              onClick={() => onNavigate('instances')}
            />
            <RibbonKpiCard
              label="Docker Plans"
              value={dockerPlans.length}
              subtext={host.subsystems.find((s) => s.id === 'docker')?.available ? 'CLI detected' : 'Metadata plans only'}
              ribbon="DOCKER"
              tone="cyan"
              icon={<i className="fa-solid fa-cube text-sm" />}
              onClick={() => onNavigate('docker')}
            />
            <RibbonKpiCard
              label="Kubernetes"
              value={k8sPlans.length}
              subtext={host.subsystems.find((s) => s.id === 'kubernetes')?.available ? 'CLI detected' : 'Metadata plans only'}
              ribbon="KUBES"
              tone="violet"
              icon={<i className="fa-solid fa-cubes text-sm" />}
              onClick={() => onNavigate('kubernetes')}
            />
            <RibbonKpiCard
              label="CPU Usage"
              value={`${(latest?.cpuPct ?? 0).toFixed(1)}%`}
              subtext={`${host.cpuCores} cores · load ${host.loadAverage[0]}`}
              ribbon="CPU"
              tone="emerald"
              icon={<i className="fa-solid fa-microchip text-sm" />}
            />
            <RibbonKpiCard
              label="Memory"
              value={`${memPct}%`}
              subtext={`${memUsedGb} / ${memTotalGb} GiB`}
              ribbon="RAM"
              tone="amber"
              icon={<i className="fa-solid fa-memory text-sm" />}
            />
            <RibbonKpiCard
              label="Storage"
              value={diskPct !== null ? `${diskPct}%` : 'N/A'}
              subtext={diskTotalGb !== null && diskUsedGb !== null ? `${diskUsedGb} / ${diskTotalGb} GiB` : `${readyCount}/${host.subsystems.length} probes`}
              ribbon="DISK"
              tone="rose"
              icon={<i className="fa-solid fa-hard-drive text-sm" />}
              onClick={() => onNavigate('storage')}
            />
          </section>
        );

      case 'telemetry':
        return (
          <div key="telemetry" className="grid grid-cols-1 xl:grid-cols-2 gap-5 min-w-0">
            <section aria-label="Live host compute and memory telemetry" className="bg-white dark:bg-[#121922] border border-indigo-200/70 dark:border-indigo-500/25 rounded-xl p-4 sm:p-5 min-w-0 shadow-xs">
              <div className="flex flex-wrap items-baseline justify-between gap-2 mb-4">
                <div className="min-w-0">
                  <h2 className="text-sm font-semibold text-slate-900 dark:text-slate-100 flex items-center gap-2">
                    <img src="/sparkve-emblem.png" alt="" width={512} height={220} draggable={false} className="h-4 w-auto shrink-0 object-contain select-none dark:hidden" />
                    <img src="/sparkve-emblem-dark.png" alt="" width={512} height={220} draggable={false} className="hidden h-4 w-auto shrink-0 object-contain select-none dark:block" />
                    CPU & Memory Usage
                  </h2>
                  <p className="text-xs text-slate-500 dark:text-slate-400 mt-0.5 break-words">
                    Live deltas from /proc/stat and /proc/meminfo · Kernel {host.kernel}
                  </p>
                </div>
                <div className="flex items-center gap-3 text-xs text-slate-600 dark:text-slate-400 font-mono">
                  <span className="inline-flex items-center gap-1.5">
                    <span className="w-2.5 h-0.5 bg-indigo-600 inline-block" aria-hidden="true" />
                    CPU
                  </span>
                  <span className="inline-flex items-center gap-1.5">
                    <span className="w-2.5 h-0.5 bg-emerald-500 inline-block" aria-hidden="true" />
                    RAM
                  </span>
                </div>
              </div>
              <div className="h-[220px] w-full min-w-0">
                <ResponsiveContainer width="100%" height="100%">
                  <AreaChart data={data.telemetry} margin={{ top: 6, right: 16, left: -12, bottom: 0 }}>
                    <defs>
                      <linearGradient id="cpuGrad" x1="0" y1="0" x2="0" y2="1">
                        <stop offset="5%" stopColor="#4f46e5" stopOpacity={0.32} />
                        <stop offset="95%" stopColor="#4f46e5" stopOpacity={0} />
                      </linearGradient>
                      <linearGradient id="memGrad" x1="0" y1="0" x2="0" y2="1">
                        <stop offset="5%" stopColor="#10b981" stopOpacity={0.26} />
                        <stop offset="95%" stopColor="#10b981" stopOpacity={0} />
                      </linearGradient>
                    </defs>
                    <CartesianGrid strokeDasharray="3 3" stroke={gridColor} vertical={false} />
                    <XAxis dataKey="time" stroke={axisColor} minTickGap={28} tick={{ fontSize: 11, fontFamily: 'JetBrains Mono' }} />
                    <YAxis domain={[0, 100]} stroke={axisColor} tick={{ fontSize: 11, fontFamily: 'JetBrains Mono' }} unit="%" />
                    <Tooltip
                      contentStyle={{
                        backgroundColor: tooltipBg,
                        borderColor: tooltipBorder,
                        borderRadius: '8px',
                        fontSize: '12px',
                        fontFamily: 'JetBrains Mono',
                      }}
                    />
                    <Area type="monotone" dataKey="cpuPct" name="CPU %" stroke="#4f46e5" strokeWidth={2} fill="url(#cpuGrad)" isAnimationActive={false} />
                    <Area type="monotone" dataKey="memoryPct" name="Memory %" stroke="#10b981" strokeWidth={2} fill="url(#memGrad)" isAnimationActive={false} />
                  </AreaChart>
                </ResponsiveContainer>
              </div>
            </section>

            <section aria-label="Real network traffic throughput" className="bg-white dark:bg-[#121922] border border-cyan-200/70 dark:border-cyan-500/25 rounded-xl p-4 sm:p-5 min-w-0 shadow-xs">
              <div className="flex flex-wrap items-baseline justify-between gap-2 mb-4">
                <div className="min-w-0">
                  <h2 className="text-sm font-semibold text-slate-900 dark:text-slate-100 flex items-center gap-2">
                    <i className="fa-solid fa-network-wired text-cyan-500 text-xs" aria-hidden="true" />
                    Network Traffic
                  </h2>
                  <p className="text-xs text-slate-500 dark:text-slate-400 mt-0.5 break-words">
                    Non-loopback Inbound & Outbound Mbps from /proc/net/dev
                  </p>
                </div>
                <button
                  type="button"
                  onClick={() => onNavigate('reports')}
                  className="text-xs font-medium text-cyan-600 dark:text-cyan-400 hover:underline whitespace-nowrap cursor-pointer"
                >
                  Open monitoring
                </button>
              </div>
              <div className="h-[220px] w-full min-w-0">
                <ResponsiveContainer width="100%" height="100%">
                  <BarChart data={data.telemetry.slice(-12)} margin={{ top: 6, right: 16, left: -8, bottom: 0 }}>
                    <CartesianGrid strokeDasharray="3 3" stroke={gridColor} vertical={false} />
                    <XAxis dataKey="time" stroke={axisColor} minTickGap={24} tick={{ fontSize: 11, fontFamily: 'JetBrains Mono' }} />
                    <YAxis stroke={axisColor} tick={{ fontSize: 11, fontFamily: 'JetBrains Mono' }} />
                    <Tooltip
                      cursor={{ fill: dark ? 'rgba(148, 163, 184, 0.12)' : 'rgba(15, 23, 42, 0.06)' }}
                      contentStyle={{
                        backgroundColor: tooltipBg,
                        borderColor: tooltipBorder,
                        borderRadius: '8px',
                        fontSize: '12px',
                        fontFamily: 'JetBrains Mono',
                      }}
                    />
                    <Bar dataKey="netRxMbps" name="Inbound Mbps" fill="#06b6d4" radius={[3, 3, 0, 0]} isAnimationActive={false} />
                    <Bar dataKey="netTxMbps" name="Outbound Mbps" fill="#8b5cf6" radius={[3, 3, 0, 0]} isAnimationActive={false} />
                  </BarChart>
                </ResponsiveContainer>
              </div>
            </section>
          </div>
        );

      case 'network':
        return (
          <section key="network" aria-label="Orchestrator quick access" className="grid grid-cols-1 md:grid-cols-2 xl:grid-cols-4 gap-4 min-w-0">
            {[
              {
                id: 'docker' as NavSection,
                title: 'Docker Orchestrator',
                count: dockerPlans.length,
                desc: 'Swarm managers, workers, Portainer console planning.',
                avail: host.subsystems.find((s) => s.id === 'docker')?.available ?? false,
                tone: 'text-cyan-600 dark:text-cyan-400',
                faIcon: 'fa-solid fa-cube',
                cardCls: 'border-cyan-200/80 dark:border-cyan-500/25 bg-gradient-to-br from-white via-cyan-50/35 to-sky-50/25 dark:from-[#121922] dark:via-cyan-950/20 dark:to-[#121922]',
                iconCls: 'bg-cyan-500/15 text-cyan-600 dark:text-cyan-300',
              },
              {
                id: 'kubernetes' as NavSection,
                title: 'Kubernetes Orchestrator',
                count: k8sPlans.length,
                desc: 'Control-plane, worker nodes & kubeconfig profiles.',
                avail: host.subsystems.find((s) => s.id === 'kubernetes')?.available ?? false,
                tone: 'text-violet-600 dark:text-violet-400',
                faIcon: 'fa-solid fa-cubes',
                cardCls: 'border-violet-200/80 dark:border-violet-500/25 bg-gradient-to-br from-white via-violet-50/35 to-indigo-50/25 dark:from-[#121922] dark:via-violet-950/20 dark:to-[#121922]',
                iconCls: 'bg-violet-500/15 text-violet-600 dark:text-violet-300',
              },
              {
                id: 'podman' as NavSection,
                title: 'Podman Orchestrator',
                count: podmanPlans.length,
                desc: 'Rootless Podman fleet & Cockpit (:9090) plans.',
                avail: host.subsystems.find((s) => s.id === 'podman')?.available ?? false,
                tone: 'text-indigo-600 dark:text-indigo-400',
                faIcon: 'fa-solid fa-box-open',
                cardCls: 'border-indigo-200/80 dark:border-indigo-500/25 bg-gradient-to-br from-white via-indigo-50/35 to-blue-50/25 dark:from-[#121922] dark:via-indigo-950/20 dark:to-[#121922]',
                iconCls: 'bg-indigo-500/15 text-indigo-600 dark:text-indigo-300',
              },
              {
                id: 'vagrant' as NavSection,
                title: 'Vagrant Orchestrator',
                count: vagrantPlans.length,
                desc: 'Dev/staging VM box plans, bridges & IPAM mapping.',
                avail: host.subsystems.find((s) => s.id === 'vagrant')?.available ?? false,
                tone: 'text-emerald-600 dark:text-emerald-400',
                faIcon: 'fa-solid fa-layer-group',
                cardCls: 'border-emerald-200/80 dark:border-emerald-500/25 bg-gradient-to-br from-white via-emerald-50/35 to-teal-50/25 dark:from-[#121922] dark:via-emerald-950/20 dark:to-[#121922]',
                iconCls: 'bg-emerald-500/15 text-emerald-600 dark:text-emerald-300',
              },
            ].map((card) => (
              <div
                key={card.id}
                className={`rounded-xl border p-4 sm:p-5 flex flex-col justify-between gap-3 min-w-0 shadow-xs ${card.cardCls}`}
              >
                <div className="min-w-0">
                  <div className="flex items-start justify-between gap-2 min-w-0">
                    <div className="flex items-center gap-2 min-w-0">
                      <span className={`w-7 h-7 rounded-lg flex items-center justify-center shrink-0 ${card.iconCls}`} aria-hidden="true">
                        <i className={`${card.faIcon} text-xs`} />
                      </span>
                      <h3 className="text-sm font-semibold text-slate-900 dark:text-slate-100 break-words">{card.title}</h3>
                    </div>
                    <span className={`font-mono text-xs font-bold tabular-nums shrink-0 ${card.tone}`}>{card.count}</span>
                  </div>
                  <p className="text-xs text-slate-600 dark:text-slate-400 mt-2 leading-relaxed break-words">{card.desc}</p>
                </div>
                <div className="flex items-center justify-between pt-2 border-t border-slate-200/80 dark:border-slate-800 text-xs">
                  <span className={card.avail ? 'text-emerald-600 dark:text-emerald-400 font-semibold' : 'text-slate-500 dark:text-slate-400'}>
                    {card.avail ? 'CLI available' : 'Runtime unavailable'}
                  </span>
                  <button
                    type="button"
                    onClick={() => onNavigate(card.id)}
                    className="font-semibold text-indigo-600 dark:text-cyan-300 hover:underline whitespace-nowrap cursor-pointer"
                  >
                    Open <i className="fa-solid fa-arrow-right text-[10px] ml-0.5" aria-hidden="true" />
                  </button>
                </div>
              </div>
            ))}
          </section>
        );

      case 'nodes':
        return (
          <section key="nodes" aria-label="Hypervisor subsystem availability" className="bg-white dark:bg-[#121922] border border-slate-200 dark:border-slate-800 rounded-xl overflow-hidden min-w-0 shadow-xs">
            <div className="px-4 sm:px-5 py-3.5 border-b border-slate-200 dark:border-slate-800 flex flex-wrap items-center justify-between gap-2">
              <h2 className="text-sm font-semibold text-slate-900 dark:text-slate-100 flex items-center gap-2 break-words">
                <i className="fa-solid fa-shield-halved text-emerald-500 text-xs" aria-hidden="true" />
                Real Host Subsystem Probes ({readyCount}/{host.subsystems.length} ready on {host.hostname})
              </h2>
              <button
                type="button"
                onClick={() => onNavigate('settings')}
                className="text-xs font-medium text-indigo-600 dark:text-cyan-400 hover:underline whitespace-nowrap cursor-pointer"
              >
                Full host discovery
              </button>
            </div>
            <div className="overflow-x-auto">
              <table className="w-full min-w-[740px] text-xs">
                <thead>
                  <tr className="border-b border-slate-200 dark:border-slate-800 text-slate-500 dark:text-slate-400 bg-slate-50/70 dark:bg-[#0E141C]">
                    <th className="text-left font-medium px-5 py-2.5 whitespace-nowrap">Subsystem</th>
                    <th className="text-left font-medium px-4 py-2.5 whitespace-nowrap">Tier</th>
                    <th className="text-left font-medium px-4 py-2.5 whitespace-nowrap">Category</th>
                    <th className="text-left font-medium px-4 py-2.5 whitespace-nowrap">Status</th>
                    <th className="text-left font-medium px-5 py-2.5">Observed Reason / Path</th>
                  </tr>
                </thead>
                <tbody className="divide-y divide-slate-200 dark:divide-slate-800/80">
                  {host.subsystems.map((sub) => {
                    const badge = getSubsystemBadge(sub);
                    return (
                      <tr key={sub.id} className="hover:bg-slate-50 dark:hover:bg-slate-800/35">
                        <td className="px-5 py-2 font-medium text-slate-900 dark:text-slate-100 whitespace-nowrap">{sub.name}</td>
                        <td className="px-4 py-2 whitespace-nowrap">
                          <span className={`inline-flex items-center rounded-md border px-1.5 py-0.5 text-[10px] font-mono font-semibold uppercase tracking-wide ${badge.tierPillCls}`}>
                            {badge.tierLabel}
                          </span>
                        </td>
                        <td className="px-4 py-2 font-mono text-slate-500 dark:text-slate-400 capitalize whitespace-nowrap">{sub.category}</td>
                        <td className="px-4 py-2 whitespace-nowrap">
                          <span className={`inline-flex items-center gap-1 rounded-md border px-2 py-0.5 text-[11px] font-medium ${badge.pillCls}`}>
                            {badge.tone === 'ok' ? (
                              <CheckCircle2 className="w-3 h-3" aria-hidden="true" />
                            ) : badge.tone === 'error' ? (
                              <XCircle className="w-3 h-3" aria-hidden="true" />
                            ) : badge.tone === 'warn' ? (
                              <AlertCircle className="w-3 h-3" aria-hidden="true" />
                            ) : (
                              <MinusCircle className="w-3 h-3" aria-hidden="true" />
                            )}
                            {badge.label}
                          </span>
                        </td>
                        <td className="px-5 py-2 font-mono text-slate-600 dark:text-slate-400">{sub.reason}</td>
                      </tr>
                    );
                  })}
                </tbody>
              </table>
            </div>
          </section>
        );

      case 'workloads':
        return (
          <section key="workloads" aria-label="Discovered host summary" className="bg-white dark:bg-[#121922] border border-slate-200 dark:border-slate-800 rounded-xl p-4 sm:p-5 min-w-0 shadow-xs">
            <div className="flex flex-wrap items-center justify-between gap-2 mb-3">
              <h2 className="text-sm font-semibold text-slate-900 dark:text-slate-100 flex items-center gap-2">
                <i className="fa-solid fa-server text-blue-500 text-xs" aria-hidden="true" />
                Virtual Machine Inventory
              </h2>
              <button
                type="button"
                onClick={() => onNavigate('instances')}
                className="text-xs font-medium text-indigo-600 dark:text-cyan-400 hover:underline whitespace-nowrap cursor-pointer"
              >
                Open instances
              </button>
            </div>
            <p className="text-xs text-slate-600 dark:text-slate-400 break-words">
              {data.instances.length === 0
                ? '0 virtual machines discovered. Hypervisor backend (KVM/QEMU/libvirt) is unavailable on this host — no synthetic VMs are displayed.'
                : `${data.instances.length} verified virtual machines discovered.`}
            </p>
            <div className="mt-3 pt-3 border-t border-slate-200 dark:border-slate-800 flex flex-wrap gap-x-6 gap-y-1 text-xs font-mono text-slate-500 dark:text-slate-400">
              <span>Host uptime: {formatUptime(host.uptimeSeconds)}</span>
              <span>CPU virt flag: {host.virtExtension}</span>
              <span>Arch: {host.arch}</span>
              <span>Checked: {host.sampledAt.replace('T', ' ').slice(0, 19)}Z</span>
            </div>
          </section>
        );

      case 'audit':
        return (
          <section key="audit" aria-label="Recent audit events" className="bg-white dark:bg-[#121922] border border-slate-200 dark:border-slate-800 rounded-xl overflow-hidden min-w-0 shadow-xs">
            <div className="px-4 sm:px-5 py-3.5 border-b border-slate-200 dark:border-slate-800 flex flex-wrap items-center justify-between gap-2">
              <h2 className="text-sm font-semibold text-slate-900 dark:text-slate-100 flex items-center gap-2">
                <i className="fa-solid fa-shield text-indigo-500 text-xs" aria-hidden="true" />
                Recent SHA-256 Chained Audit Events
              </h2>
              <button
                type="button"
                onClick={() => onNavigate('rbac')}
                className="text-xs font-medium text-indigo-600 dark:text-cyan-400 hover:underline whitespace-nowrap cursor-pointer"
              >
                Verify chain
              </button>
            </div>
            {data.auditLog.length === 0 ? (
              <div className="px-5 py-4 text-xs text-slate-500 dark:text-slate-400">No audit events recorded yet.</div>
            ) : (
              <ul className="divide-y divide-slate-200 dark:divide-slate-800/80">
                {data.auditLog.slice(0, 5).map((entry) => (
                  <li key={entry.id} className="px-4 sm:px-5 py-3 flex flex-wrap items-start justify-between gap-2 text-xs min-w-0">
                    <div className="min-w-0">
                      <div className="text-slate-900 dark:text-slate-100 font-medium break-words">
                        {entry.action} — <span className="font-mono">{entry.resource}</span>
                      </div>
                      <div className="text-slate-500 dark:text-slate-400 mt-0.5 break-words">
                        {entry.actor} · {entry.role} · {entry.detail}
                      </div>
                    </div>
                    <StatusText status={entry.outcome} />
                  </li>
                ))}
              </ul>
            )}
          </section>
        );

      default:
        return null;
    }
  };

  return (
    <div className="space-y-5 min-w-0">
      <div className="rounded-xl border border-indigo-200/80 dark:border-indigo-500/25 sparkve-hero-card px-4 sm:px-5 py-4 flex flex-wrap items-center justify-between gap-3 min-w-0 shadow-xs">
        <div className="min-w-0">
          <div className="flex flex-wrap items-center gap-2">
            <h1 className="text-xl font-bold text-slate-900 dark:text-white flex items-center gap-2 break-words">
              <img src="/sparkve-emblem.png" alt="" width={512} height={220} draggable={false} className="h-6 w-auto shrink-0 object-contain select-none dark:hidden" />
              <img src="/sparkve-emblem-dark.png" alt="" width={512} height={220} draggable={false} className="hidden h-6 w-auto shrink-0 object-contain select-none dark:block" />
              Overview Dashboard
            </h1>
            <span className="px-2 py-0.5 rounded-full text-[10px] font-mono font-bold bg-gradient-to-r from-indigo-600 to-cyan-600 text-white">
              {APP_VERSION_LABEL}
            </span>
          </div>
          <p className="text-xs text-slate-600 dark:text-slate-300 mt-1 break-words">
            {host.hostname} · {host.osName} · Kernel {host.kernel} · Data source: live host probes
          </p>
        </div>
        <button
          type="button"
          onClick={() => setCustomizeOpen((prev) => !prev)}
          aria-expanded={customizeOpen}
          className="inline-flex items-center gap-2 px-3 py-1.5 text-xs font-medium rounded-lg border border-indigo-300 dark:border-indigo-600/50 text-indigo-700 dark:text-indigo-200 bg-white/90 dark:bg-[#121922]/90 hover:bg-indigo-50 dark:hover:bg-indigo-950/40 whitespace-nowrap cursor-pointer shrink-0"
        >
          <SlidersHorizontal className="w-3.5 h-3.5" aria-hidden="true" />
          Customize Layout
        </button>
      </div>

      {!data.hypervisorAvailable && (
        <div className="px-4 py-3 rounded-xl border border-amber-300/80 dark:border-amber-600/40 bg-amber-50/85 dark:bg-amber-950/25 text-xs text-amber-900 dark:text-amber-200 flex items-start gap-2.5 break-words">
          <i className="fa-solid fa-triangle-exclamation mt-0.5 shrink-0" aria-hidden="true" />
          <div className="min-w-0 break-words">
            <span className="font-semibold">Hypervisor Backend Unavailable:</span> This host does not expose <span className="font-mono">/dev/kvm</span>, <span className="font-mono">qemu-system-x86_64</span>, or <span className="font-mono">libvirt</span>. Live VM creation, migration, Ceph CLI, orchestrator runtime execution, and backup runs return HTTP <span className="font-mono">503</span> rather than simulated success.
          </div>
        </div>
      )}

      {customizeOpen && (
        <div className="p-4 rounded-xl bg-white dark:bg-[#121922] border border-slate-200 dark:border-slate-800 space-y-3 min-w-0">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <div className="text-xs font-semibold text-slate-900 dark:text-slate-100">Dashboard Widgets (saved locally)</div>
            <button
              type="button"
              onClick={() => onChangeWidgets(DEFAULT_WIDGETS)}
              className="inline-flex items-center gap-1.5 text-xs text-slate-600 dark:text-slate-400 hover:text-slate-900 dark:hover:text-slate-100 cursor-pointer"
            >
              <RotateCcw className="w-3 h-3" aria-hidden="true" />
              Reset defaults
            </button>
          </div>
          <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-3 gap-2">
            {sortedWidgets.map((w, idx) => (
              <div
                key={w.id}
                className="flex items-center justify-between px-3 py-2 rounded-lg border border-slate-200 dark:border-slate-800 bg-slate-50/70 dark:bg-[#0B1016] min-w-0"
              >
                <label className="flex items-center gap-2 text-xs text-slate-800 dark:text-slate-200 cursor-pointer min-w-0">
                  <input
                    type="checkbox"
                    checked={w.visible}
                    onChange={() => toggleWidget(w.id)}
                    className="rounded border-slate-300 dark:border-slate-700 text-indigo-600"
                  />
                  <span className="truncate">{w.label}</span>
                </label>
                <div className="flex items-center gap-1 shrink-0">
                  <button
                    type="button"
                    disabled={idx === 0}
                    aria-label={`Move ${w.label} up`}
                    onClick={() => onChangeWidgets(reorderWidgets(widgets, w.id, 'up'))}
                    className="min-w-6 min-h-6 inline-flex items-center justify-center p-1.5 text-slate-500 dark:text-slate-400 hover:text-slate-900 dark:hover:text-slate-100 disabled:opacity-30 cursor-pointer"
                  >
                    <ArrowUp className="w-3.5 h-3.5" />
                  </button>
                  <button
                    type="button"
                    disabled={idx === sortedWidgets.length - 1}
                    aria-label={`Move ${w.label} down`}
                    onClick={() => onChangeWidgets(reorderWidgets(widgets, w.id, 'down'))}
                    className="min-w-6 min-h-6 inline-flex items-center justify-center p-1.5 text-slate-500 dark:text-slate-400 hover:text-slate-900 dark:hover:text-slate-100 disabled:opacity-30 cursor-pointer"
                  >
                    <ArrowDown className="w-3.5 h-3.5" />
                  </button>
                </div>
              </div>
            ))}
          </div>
        </div>
      )}

      {sortedWidgets.filter((w) => w.visible).map((w) => renderWidget(w.id))}
    </div>
  );
}
