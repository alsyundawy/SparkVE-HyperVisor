import { useCallback, useEffect, useRef, useState, type FormEvent } from 'react';
import {
  Activity,
  Box,
  Boxes,
  CheckCircle2,
  Container,
  Download,
  HardDrive,
  Layers,
  Play,
  Plus,
  RefreshCw,
  RotateCcw,
  Server,
  ShieldAlert,
  TrendingUp,
  Wrench,
} from 'lucide-react';
import type { ClusterOverview, OrchestratorKind, OrchestratorPlan, Role } from '../types/sparkve';
import { hasPermission } from '../utils/sparkve';
import { handleTabListKeyDown } from '../utils/tabKeyboard';
import { exportTableToPdf } from '../utils/pdfExport';
import { DockerAnalyticsTab } from './ops-analytics/docker/DockerAnalyticsTab';
import { DockerTelemetryTab } from './ops-analytics/docker/DockerTelemetryTab';
import { KubernetesAnalyticsTab } from './ops-analytics/kubernetes/KubernetesAnalyticsTab';
import { KubernetesTelemetryTab } from './ops-analytics/kubernetes/KubernetesTelemetryTab';
import { PodmanAnalyticsTab } from './ops-analytics/podman/PodmanAnalyticsTab';
import { PodmanTelemetryTab } from './ops-analytics/podman/PodmanTelemetryTab';
import { VagrantAnalyticsTab } from './ops-analytics/vagrant/VagrantAnalyticsTab';
import { VagrantTelemetryTab } from './ops-analytics/vagrant/VagrantTelemetryTab';
import { RibbonBanner, RibbonKpiCard, type RibbonTone } from './RibbonKpiCard';
import { ConfirmButton } from './ConfirmButton';

interface OrchestratorMeta {
  title: string;
  subtitle: string;
  ribbon: string;
  tone: RibbonTone;
  defaultImage: string;
  defaultPort: number;
  icon: typeof Box;
  modeLabels: [string, string];
  primaryLabel: string;
  workerLabel: string;
}

const ORCH_META: Record<OrchestratorKind, OrchestratorMeta> = {
  docker: {
    title: 'Docker Orchestrator',
    subtitle: 'Plan and inspect Docker Swarm clusters and standalone engine nodes backed by SparkVE-HyperVisor storage and bridges.',
    ribbon: 'DOCKER',
    tone: 'blue',
    defaultImage: 'debian-13-docker-ce',
    defaultPort: 2376,
    icon: Container,
    modeLabels: ['Swarm Cluster', 'Standalone Engine'],
    primaryLabel: 'Manager Nodes',
    workerLabel: 'Worker Nodes',
  },
  podman: {
    title: 'Podman Orchestrator',
    subtitle: 'Configure rootless Podman hosts and multi-node container pods without a privileged central daemon.',
    ribbon: 'PODMAN',
    tone: 'violet',
    defaultImage: 'debian-13-podman',
    defaultPort: 8443,
    icon: Boxes,
    modeLabels: ['Multi-Node Pod Cluster', 'Standalone Host'],
    primaryLabel: 'Controller Nodes',
    workerLabel: 'Compute Nodes',
  },
  vagrant: {
    title: 'Vagrant Orchestrator',
    subtitle: 'Define reproducible libvirt-backed development environments and lab boxes from cloud base images.',
    ribbon: 'VAGRANT',
    tone: 'cyan',
    defaultImage: 'debian-13-vagrant-box',
    defaultPort: 2222,
    icon: Box,
    modeLabels: ['Multi-VM Environment', 'Single Box'],
    primaryLabel: 'Primary Boxes',
    workerLabel: 'Secondary Boxes',
  },
  kubernetes: {
    title: 'Kubernetes Orchestrator',
    subtitle: 'Design HA control planes and worker pools for K3s or upstream kubeadm clusters on SparkVE-HyperVisor hypervisors.',
    ribbon: 'K8S',
    tone: 'emerald',
    defaultImage: 'debian-13-k3s-node',
    defaultPort: 6443,
    icon: Layers,
    modeLabels: ['HA Control Plane', 'Single-Node K3s'],
    primaryLabel: 'Control Plane Nodes',
    workerLabel: 'Worker Nodes',
  },
};

interface OrchestratorViewProps {
  kind: OrchestratorKind;
  data: ClusterOverview;
  role: Role;
  token?: string | null;
  dark?: boolean;
  apiFetch: <T,>(url: string, options?: RequestInit) => Promise<T>;
  onUpdateOverview: (overview: ClusterOverview) => void;
  onNotify: (message: string, kind?: 'ok' | 'err') => void;
}

type OrchestratorSubTab = 'overview' | 'telemetry' | 'analytics';

function renderOrchestratorTelemetry(kind: OrchestratorKind, token: string | null, dark: boolean) {
  switch (kind) {
    case 'docker':
      return <DockerTelemetryTab token={token} dark={dark} />;
    case 'podman':
      return <PodmanTelemetryTab token={token} dark={dark} />;
    case 'vagrant':
      return <VagrantTelemetryTab token={token} dark={dark} />;
    case 'kubernetes':
      return <KubernetesTelemetryTab token={token} dark={dark} />;
  }
}

function renderOrchestratorAnalytics(kind: OrchestratorKind, token: string | null, dark: boolean) {
  switch (kind) {
    case 'docker':
      return <DockerAnalyticsTab token={token} dark={dark} />;
    case 'podman':
      return <PodmanAnalyticsTab token={token} dark={dark} />;
    case 'vagrant':
      return <VagrantAnalyticsTab token={token} dark={dark} />;
    case 'kubernetes':
      return <KubernetesAnalyticsTab token={token} dark={dark} />;
  }
}

interface OrchestratorStatusResponse {
  kind: OrchestratorKind;
  metadataOnly: boolean;
  appliedToHost: boolean;
  runtimeAvailable: boolean;
  runtimeReason: string;
  plans: OrchestratorPlan[];
}

export function OrchestratorView({
  kind,
  data,
  role,
  token,
  dark,
  apiFetch,
  onUpdateOverview,
  onNotify,
}: OrchestratorViewProps) {
  const meta = ORCH_META[kind];
  const Icon = meta.icon;
  const canManage = hasPermission(role, 'cluster:manage');
  const [activeTab, setActiveTab] = useState<OrchestratorSubTab>('overview');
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

  const [runtimeAvailable, setRuntimeAvailable] = useState(false);
  const [runtimeReason, setRuntimeReason] = useState('Checking host runtime probe…');
  const [cliProbe, setCliProbe] = useState<{ kind: string; binary: string; available: boolean; output?: string } | null>(null);
  const [cliProbeError, setCliProbeError] = useState('');
  const [lxcContainers, setLxcContainers] = useState<Array<{ name: string; state: string; ipv4?: string; memory?: string }> | null>(null);
  const [lxcError, setLxcError] = useState('');
  const [lxcLoading, setLxcLoading] = useState(false);
  const [lxcOp, setLxcOp] = useState<'start' | 'stop' | 'destroy' | 'info' | 'clone' | 'limits'>('info');
  const [lxcName, setLxcName] = useState('');
  const [lxcDestName, setLxcDestName] = useState('');
  const [lxcLinked, setLxcLinked] = useState(false);
  const [lxcMemMb, setLxcMemMb] = useState(1024);
  const [lxcCores, setLxcCores] = useState(2);
  const [lxcPreview, setLxcPreview] = useState<{
    executed: boolean;
    command?: { binary: string; args: string[] };
    cgroup2?: string;
  } | null>(null);
  const [lxcPreviewErr, setLxcPreviewErr] = useState('');
  const [refreshing, setRefreshing] = useState(false);
  const [submitting, setSubmitting] = useState(false);
  const [formError, setFormError] = useState('');

  const [name, setName] = useState('');
  const [mode, setMode] = useState<'cluster' | 'standalone'>('cluster');
  const [primaryCount, setPrimaryCount] = useState(kind === 'kubernetes' ? 3 : 1);
  const [workerCount, setWorkerCount] = useState(2);
  const [primaryVcpus, setPrimaryVcpus] = useState(2);
  const [primaryMemoryGb, setPrimaryMemoryGb] = useState(4);
  const [primaryDiskGb, setPrimaryDiskGb] = useState(40);
  const [workerVcpus, setWorkerVcpus] = useState(2);
  const [workerMemoryGb, setWorkerMemoryGb] = useState(4);
  const [workerDiskGb, setWorkerDiskGb] = useState(40);
  const [baseImage, setBaseImage] = useState(meta.defaultImage);
  const [storagePool, setStoragePool] = useState(data.storages[0]?.name ?? '');
  const [networkBridge, setNetworkBridge] = useState(data.networks[0]?.name ?? '');
  const [consolePort, setConsolePort] = useState<string>(String(meta.defaultPort));
  const [loginUser, setLoginUser] = useState('');

  const plans = data.orchestrators.filter((p) => p.kind === kind);
  const totalNodes = plans.reduce((acc, p) => acc + p.primaryCount + (p.mode === 'cluster' ? p.workerCount : 0), 0);
  const totalVcpus = plans.reduce(
    (acc, p) => acc + p.primaryCount * p.primaryVcpus + (p.mode === 'cluster' ? p.workerCount * p.workerVcpus : 0),
    0,
  );
  const totalRamGb = plans.reduce(
    (acc, p) => acc + p.primaryCount * p.primaryMemoryGb + (p.mode === 'cluster' ? p.workerCount * p.workerMemoryGb : 0),
    0,
  );

  const probeSeqRef = useRef(0);
  const probeAbortRef = useRef<AbortController | null>(null);
  const loadRuntimeStatus = useCallback(async () => {
    probeAbortRef.current?.abort();
    const ctrl = new AbortController();
    probeAbortRef.current = ctrl;
    const seq = ++probeSeqRef.current;
    setRefreshing(true);
    setCliProbeError('');
    try {
      const res = await apiFetch<OrchestratorStatusResponse>(`/api/orchestrators/${kind}`, { signal: ctrl.signal });
      if (probeSeqRef.current !== seq || ctrl.signal.aborted) return;
      setRuntimeAvailable(Boolean(res.runtimeAvailable));
      setRuntimeReason(res.runtimeReason ?? '');
    } catch (err) {
      if (probeSeqRef.current !== seq || ctrl.signal.aborted) return;
      setRuntimeReason(err instanceof Error ? err.message : 'Unable to probe host runtime.');
    }
    try {
      const probe = await apiFetch<{ kind: string; binary: string; available: boolean; output?: string }>(
        `/api/orchestrators/${kind}/runtime`,
        { signal: ctrl.signal },
      );
      if (probeSeqRef.current !== seq || ctrl.signal.aborted) return;
      setCliProbe(probe);
    } catch (err) {
      if (probeSeqRef.current !== seq || ctrl.signal.aborted) return;
      setCliProbe(null);
      setCliProbeError(err instanceof Error ? err.message : 'Live CLI runtime probe failed.');
    } finally {
      if (probeSeqRef.current === seq && !ctrl.signal.aborted) {
        setRefreshing(false);
      }
    }
  }, [apiFetch, kind]);

  const loadLxcContainers = async () => {
    setLxcLoading(true);
    setLxcError('');
    try {
      const res = await apiFetch<{ count: number; containers: Array<{ name: string; state: string; ipv4?: string; memory?: string }> }>(
        '/api/lxc/containers',
      );
      setLxcContainers(res.containers ?? []);
    } catch (err) {
      setLxcContainers(null);
      setLxcError(err instanceof Error ? err.message : 'LXC runtime unavailable.');
    } finally {
      setLxcLoading(false);
    }
  };

  const handleLxcPreview = async (e: FormEvent) => {
    e.preventDefault();
    setLxcPreviewErr('');
    setLxcPreview(null);
    try {
      const payload = lxcOp === 'clone'
        ? { op: 'clone', name: lxcName.trim(), destName: lxcDestName.trim(), linked: lxcLinked }
        : lxcOp === 'limits'
          ? { op: 'limits', name: lxcName.trim() || 'ct-limits', memoryMb: Number(lxcMemMb), cpuCores: Number(lxcCores) }
          : { op: lxcOp, name: lxcName.trim() };
      const res = await apiFetch<{
        executed: boolean;
        command?: { binary: string; args: string[] };
        cgroup2?: string;
      }>('/api/lxc/command-preview', {
        method: 'POST',
        body: JSON.stringify(payload),
      });
      setLxcPreview(res);
    } catch (err) {
      setLxcPreviewErr(err instanceof Error ? err.message : 'LXC command preview failed.');
    }
  };

  useEffect(() => {
    setBaseImage(ORCH_META[kind].defaultImage);
    setConsolePort(String(ORCH_META[kind].defaultPort));
    setPrimaryCount(kind === 'kubernetes' ? 3 : 1);
    setMode('standalone');
    setStoragePool('zfs-main');
    setNetworkBridge('vmbr0');
    setRuntimeAvailable(false);
    setRuntimeReason('');
    setCliProbe(null);
    setCliProbeError('');
    setLxcError('');
    setLxcPreview(null);
    setLxcPreviewErr('');
    setFormError('');
    setActiveTab('overview');
    void loadRuntimeStatus();
    return () => {
      probeAbortRef.current?.abort();
    };
  }, [kind, loadRuntimeStatus]);

  const handleSubmit = async (e: FormEvent) => {
    e.preventDefault();
    setFormError('');
    setSubmitting(true);
    try {
      const parsedPort = consolePort.trim() === '' ? null : Number(consolePort);
      const res = await apiFetch<{ plan: OrchestratorPlan; overview: ClusterOverview }>(`/api/orchestrators/${kind}`, {
        method: 'POST',
        body: JSON.stringify({
          name: name.trim(),
          mode,
          primaryCount: Number(primaryCount),
          workerCount: mode === 'standalone' ? 0 : Number(workerCount),
          primaryVcpus: Number(primaryVcpus),
          primaryMemoryGb: Number(primaryMemoryGb),
          primaryDiskGb: Number(primaryDiskGb),
          workerVcpus: Number(workerVcpus),
          workerMemoryGb: Number(workerMemoryGb),
          workerDiskGb: Number(workerDiskGb),
          baseImage: baseImage.trim(),
          storagePool: storagePool.trim(),
          networkBridge: networkBridge.trim(),
          consolePort: parsedPort !== null && Number.isFinite(parsedPort) ? parsedPort : null,
          loginUser: loginUser.trim(),
        }),
      });
      onUpdateOverview(res.overview);
      setName('');
      onNotify(`Saved ${meta.title} plan "${res.plan.name}" (metadata only)`);
    } catch (err) {
      setFormError(err instanceof Error ? err.message : 'Failed to save deployment plan.');
    } finally {
      setSubmitting(false);
    }
  };

  const handleDelete = async (plan: OrchestratorPlan) => {
    try {
      const res = await apiFetch<{ overview: ClusterOverview }>(`/api/orchestrators/${kind}/${encodeURIComponent(plan.id)}`, {
        method: 'DELETE',
      });
      onUpdateOverview(res.overview);
      onNotify(`Removed plan "${plan.name}"`);
    } catch (err) {
      onNotify(err instanceof Error ? err.message : 'Failed to delete plan.', 'err');
    }
  };

  const handleAction = async (plan: OrchestratorPlan, action: 'build' | 'deploy' | 'restart' | 'token') => {
    try {
      await apiFetch(`/api/orchestrators/${kind}/${encodeURIComponent(plan.id)}/action`, {
        method: 'POST',
        body: JSON.stringify({ action }),
      });
      onNotify(`${action} executed on ${plan.name}`);
    } catch (err) {
      onNotify(err instanceof Error ? err.message : `${meta.title} action unavailable`, 'err');
    }
  };

  const handleExportPdf = () => {
    void exportTableToPdf({
      title: `${meta.title} Plans`,
      subtitle: `${plans.length} persisted deployment plan(s) · Metadata only`,
      filename: `sparkve-${kind}-plans.pdf`,
      columns: ['Plan Name', 'Mode', 'Primary', 'Workers', 'vCPU Total', 'RAM (GiB)', 'Base Image', 'Storage', 'Bridge', 'Status'],
      rows: plans.map((p) => {
        const w = p.mode === 'cluster' ? p.workerCount : 0;
        const cpu = p.primaryCount * p.primaryVcpus + w * p.workerVcpus;
        const ram = p.primaryCount * p.primaryMemoryGb + w * p.workerMemoryGb;
        return [p.name, p.mode, p.primaryCount, w, cpu, ram, p.baseImage, p.storagePool, p.networkBridge, p.status];
      }),
    }).catch((err: unknown) => {
      onNotify(err instanceof Error ? err.message : 'PDF export failed.', 'err');
    });
  };

  const inputClass =
    'w-full px-3 py-2 text-xs rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016] text-slate-900 dark:text-slate-100 focus:outline-none focus:ring-2 focus:ring-blue-500/40';
  const labelClass = 'block text-[11px] font-semibold uppercase tracking-wide text-slate-500 dark:text-slate-400 mb-1';

  return (
    <div className="space-y-5">
      <RibbonBanner
        title={meta.title}
        subtitle={meta.subtitle}
        ribbon={meta.ribbon}
        tone={meta.tone}
        icon={<Icon className="w-5 h-5" />}
        actions={
          <>
            <button
              type="button"
              onClick={() => void loadRuntimeStatus()}
              disabled={refreshing}
              className="inline-flex items-center gap-1.5 px-3 py-1.5 text-xs font-medium rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016] text-slate-700 dark:text-slate-200 hover:bg-slate-50 dark:hover:bg-slate-800 whitespace-nowrap shrink-0 cursor-pointer"
            >
              <RefreshCw className={`w-3.5 h-3.5 ${refreshing ? 'motion-safe:animate-spin' : ''}`} aria-hidden="true" />
              Probe Runtime
            </button>
            <button
              type="button"
              onClick={handleExportPdf}
              className="inline-flex items-center gap-1.5 px-3 py-1.5 text-xs font-medium rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016] text-slate-700 dark:text-slate-200 hover:bg-slate-50 dark:hover:bg-slate-800 whitespace-nowrap shrink-0 cursor-pointer"
            >
              <Download className="w-3.5 h-3.5" aria-hidden="true" />
              Export PDF
            </button>
          </>
        }
      />

      <div
        role="tablist"
        aria-label={`${meta.title} sections`}
        onKeyDown={(e) => handleTabListKeyDown(e, ['overview', 'telemetry', 'analytics'] as const, activeTab, setActiveTab)}
        className="flex flex-wrap items-center gap-1.5"
      >
        {(
          [
            { id: 'overview', label: 'Overview / Plans', icon: Icon },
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
              id={`orch-${kind}-tab-${id}`}
              aria-selected={active}
              aria-controls={`orch-${kind}-panel-${id}`}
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
          id={`orch-${kind}-panel-overview`}
          aria-labelledby={`orch-${kind}-tab-overview`}
          className="space-y-5"
        >
      <div
        className={`flex items-start gap-3 px-4 py-3 rounded-xl border text-xs ${
          runtimeAvailable
            ? 'border-emerald-200 dark:border-emerald-800/70 bg-emerald-50/80 dark:bg-emerald-950/30 text-emerald-900 dark:text-emerald-200'
            : 'border-amber-200 dark:border-amber-800/70 bg-amber-50/80 dark:bg-amber-950/30 text-amber-800 dark:text-amber-200'
        }`}
      >
        {runtimeAvailable ? (
          <CheckCircle2 className="w-4 h-4 shrink-0 mt-0.5" aria-hidden="true" />
        ) : (
          <ShieldAlert className="w-4 h-4 shrink-0 mt-0.5" aria-hidden="true" />
        )}
        <div className="min-w-0">
          <span className="font-semibold">
            {runtimeAvailable ? 'Runtime detected:' : 'Runtime unavailable — Metadata planning mode:'}
          </span>{' '}
          <span>{runtimeReason ? `${runtimeReason.replace(/\.+$/, '')}.` : 'Probe pending.'}</span> Saved plans persist durably in SparkVE-HyperVisor control-plane state. Plan deploy/build/restart actions remain HTTP 503 until automated daemon runners are enabled.
        </div>
      </div>

      <div className="grid grid-cols-1 sm:grid-cols-2 xl:grid-cols-4 gap-4">
        <RibbonKpiCard
          label="SAVED PLANS"
          value={plans.length}
          subtext="Persisted topology definitions"
          ribbon="PLANS"
          tone={meta.tone}
          icon={<Icon className="w-4 h-4" />}
        />
        <RibbonKpiCard
          label="PLANNED NODES"
          value={totalNodes}
          subtext="Primaries and workers combined"
          ribbon="NODES"
          tone="cyan"
          icon={<Server className="w-4 h-4" />}
        />
        <RibbonKpiCard
          label="TOTAL VCPUS"
          value={totalVcpus}
          subtext={`${totalRamGb} GiB planned memory`}
          ribbon="COMPUTE"
          tone="violet"
          icon={<HardDrive className="w-4 h-4" />}
        />
        <RibbonKpiCard
          label="RUNTIME STATUS"
          value={runtimeAvailable ? 'Ready' : 'Offline'}
          subtext={runtimeAvailable ? 'Host runtime verified' : 'Actions return HTTP 503'}
          ribbon={runtimeAvailable ? 'ONLINE' : '503'}
          tone={runtimeAvailable ? 'emerald' : 'amber'}
          icon={<Wrench className="w-4 h-4" />}
        />
      </div>

      <div className="grid grid-cols-1 xl:grid-cols-12 gap-5">
        <section className="xl:col-span-5 rounded-xl border border-slate-200 dark:border-slate-800 bg-white dark:bg-[#121922] p-5">
          <div className="flex items-center justify-between gap-2 mb-4">
            <h2 className="text-sm font-semibold text-slate-900 dark:text-slate-100">Create Deployment Plan</h2>
            <span className="text-[10px] font-mono uppercase tracking-wider text-slate-500 dark:text-slate-400">
              metadataOnly: true
            </span>
          </div>

          <form onSubmit={handleSubmit} className="space-y-4">
            <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
              <div>
                <label className={labelClass} htmlFor={`${kind}-name`}>Plan Name</label>
                <input
                  id={`${kind}-name`}
                  required
                  value={name}
                  onChange={(e) => setName(e.target.value)}
                  placeholder={`prod-${kind}-01`}
                  className={inputClass}
                />
              </div>
              <div>
                <label className={labelClass} htmlFor={`${kind}-user`}>Login User</label>
                <input
                  id={`${kind}-user`}
                  required
                  value={loginUser}
                  onChange={(e) => setLoginUser(e.target.value)}
                  placeholder="opsadmin"
                  className={inputClass}
                />
              </div>
            </div>

            <div>
              <span className={labelClass}>Deployment Mode</span>
              <div className="grid grid-cols-1 min-[360px]:grid-cols-2 gap-2">
                {(['cluster', 'standalone'] as const).map((m, idx) => (
                  <button
                    key={m}
                    type="button"
                    onClick={() => setMode(m)}
                    className={`px-2.5 py-2 text-xs font-medium rounded-lg border transition-colors min-w-0 cursor-pointer ${
                      mode === m
                        ? 'border-blue-600 bg-blue-50 text-blue-700 dark:bg-blue-500/15 dark:text-blue-300 dark:border-blue-500'
                        : 'border-slate-300 dark:border-slate-700 text-slate-600 dark:text-slate-300 hover:bg-slate-50 dark:hover:bg-slate-800/60'
                    }`}
                  >
                    {meta.modeLabels[idx]}
                  </button>
                ))}
              </div>
            </div>

            <div className="rounded-lg border border-slate-200 dark:border-slate-800 p-3 space-y-2.5">
              <div className="text-[11px] font-semibold text-slate-700 dark:text-slate-200">{meta.primaryLabel}</div>
              <div className="grid grid-cols-2 sm:grid-cols-4 gap-2">
                <div>
                  <label className={labelClass} htmlFor={`${kind}-pc`}>Count</label>
                  <input id={`${kind}-pc`} type="number" min={1} max={7} value={primaryCount} onChange={(e) => setPrimaryCount(Number(e.target.value))} className={inputClass} />
                </div>
                <div>
                  <label className={labelClass} htmlFor={`${kind}-pcpu`}>vCPU</label>
                  <input id={`${kind}-pcpu`} type="number" min={1} max={64} value={primaryVcpus} onChange={(e) => setPrimaryVcpus(Number(e.target.value))} className={inputClass} />
                </div>
                <div>
                  <label className={labelClass} htmlFor={`${kind}-pram`}>RAM GiB</label>
                  <input id={`${kind}-pram`} type="number" min={1} max={512} value={primaryMemoryGb} onChange={(e) => setPrimaryMemoryGb(Number(e.target.value))} className={inputClass} />
                </div>
                <div>
                  <label className={labelClass} htmlFor={`${kind}-pdisk`}>Disk GiB</label>
                  <input id={`${kind}-pdisk`} type="number" min={10} max={4096} value={primaryDiskGb} onChange={(e) => setPrimaryDiskGb(Number(e.target.value))} className={inputClass} />
                </div>
              </div>
            </div>

            {mode === 'cluster' && (
              <div className="rounded-lg border border-slate-200 dark:border-slate-800 p-3 space-y-2.5">
                <div className="text-[11px] font-semibold text-slate-700 dark:text-slate-200">{meta.workerLabel}</div>
                <div className="grid grid-cols-2 sm:grid-cols-4 gap-2">
                  <div>
                    <label className={labelClass} htmlFor={`${kind}-wc`}>Count</label>
                    <input id={`${kind}-wc`} type="number" min={0} max={64} value={workerCount} onChange={(e) => setWorkerCount(Number(e.target.value))} className={inputClass} />
                  </div>
                  <div>
                    <label className={labelClass} htmlFor={`${kind}-wcpu`}>vCPU</label>
                    <input id={`${kind}-wcpu`} type="number" min={1} max={64} value={workerVcpus} onChange={(e) => setWorkerVcpus(Number(e.target.value))} className={inputClass} />
                  </div>
                  <div>
                    <label className={labelClass} htmlFor={`${kind}-wram`}>RAM GiB</label>
                    <input id={`${kind}-wram`} type="number" min={1} max={512} value={workerMemoryGb} onChange={(e) => setWorkerMemoryGb(Number(e.target.value))} className={inputClass} />
                  </div>
                  <div>
                    <label className={labelClass} htmlFor={`${kind}-wdisk`}>Disk GiB</label>
                    <input id={`${kind}-wdisk`} type="number" min={10} max={4096} value={workerDiskGb} onChange={(e) => setWorkerDiskGb(Number(e.target.value))} className={inputClass} />
                  </div>
                </div>
              </div>
            )}

            <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
              <div>
                <label className={labelClass} htmlFor={`${kind}-img`}>Base Image</label>
                <input id={`${kind}-img`} value={baseImage} onChange={(e) => setBaseImage(e.target.value)} className={inputClass} />
              </div>
              <div>
                <label className={labelClass} htmlFor={`${kind}-port`}>API / Console Port</label>
                <input id={`${kind}-port`} type="number" min={1} max={65535} value={consolePort} onChange={(e) => setConsolePort(e.target.value)} className={inputClass} />
              </div>
              <div>
                <label className={labelClass} htmlFor={`${kind}-storage`}>Storage Pool</label>
                <input id={`${kind}-storage`} list={`${kind}-storages`} value={storagePool} onChange={(e) => setStoragePool(e.target.value)} className={inputClass} />
                <datalist id={`${kind}-storages`}>
                  {data.storages.map((s) => <option key={s.id} value={s.name} />)}
                </datalist>
              </div>
              <div>
                <label className={labelClass} htmlFor={`${kind}-bridge`}>Network Bridge</label>
                <input id={`${kind}-bridge`} list={`${kind}-bridges`} value={networkBridge} onChange={(e) => setNetworkBridge(e.target.value)} className={inputClass} />
                <datalist id={`${kind}-bridges`}>
                  {data.networks.map((n) => <option key={n.id} value={n.name} />)}
                </datalist>
              </div>
            </div>

            {formError && (
              <div className="text-xs text-rose-600 dark:text-rose-400 bg-rose-50 dark:bg-rose-950/30 border border-rose-200 dark:border-rose-800 rounded-lg px-3 py-2">
                {formError}
              </div>
            )}

            <button
              type="submit"
              disabled={!canManage || submitting}
              className="w-full inline-flex items-center justify-center gap-2 px-4 py-2 text-xs font-semibold rounded-lg bg-blue-600 hover:bg-blue-700 text-white disabled:opacity-45 cursor-pointer"
            >
              <Plus className="w-3.5 h-3.5" aria-hidden="true" />
              {submitting ? 'Saving Plan…' : `Save ${meta.title} Plan`}
            </button>
          </form>
        </section>

        <section className="xl:col-span-7 rounded-xl border border-slate-200 dark:border-slate-800 bg-white dark:bg-[#121922] p-5 min-w-0">
          <div className="flex items-center justify-between gap-2 mb-4">
            <h2 className="text-sm font-semibold text-slate-900 dark:text-slate-100">Persisted Deployment Plans</h2>
            <span className="text-xs font-mono tabular-nums text-slate-500 dark:text-slate-400">{plans.length} record(s)</span>
          </div>

          {plans.length === 0 ? (
            <div className="rounded-lg border border-dashed border-slate-300 dark:border-slate-700 px-6 py-12 text-center">
              <Icon className="w-8 h-8 mx-auto text-slate-400 dark:text-slate-600 mb-2" aria-hidden="true" />
              <div className="text-sm font-medium text-slate-700 dark:text-slate-300">No {meta.title} plans yet</div>
              <p className="text-xs text-slate-500 dark:text-slate-400 mt-1">
                Create a topology plan to store node sizing, image, storage pool, and bridge metadata.
              </p>
            </div>
          ) : (
            <div className="overflow-x-auto">
              <table className="w-full min-w-[640px] text-left text-xs">
                <thead>
                  <tr className="border-b border-slate-200 dark:border-slate-800 text-[11px] uppercase tracking-wide text-slate-500 dark:text-slate-400">
                    <th scope="col" className="py-2.5 pr-3">Plan</th>
                    <th scope="col" className="py-2.5 px-3">Topology</th>
                    <th scope="col" className="py-2.5 px-3">Storage / Net</th>
                    <th scope="col" className="py-2.5 px-3">State</th>
                    <th scope="col" className="py-2.5 pl-3 text-right">Actions</th>
                  </tr>
                </thead>
                <tbody className="divide-y divide-slate-100 dark:divide-slate-800/80">
                  {plans.map((p) => {
                    const w = p.mode === 'cluster' ? p.workerCount : 0;
                    const cpu = p.primaryCount * p.primaryVcpus + w * p.workerVcpus;
                    const ram = p.primaryCount * p.primaryMemoryGb + w * p.workerMemoryGb;
                    return (
                      <tr key={p.id} className="hover:bg-slate-50/70 dark:hover:bg-slate-800/30">
                        <td className="py-3 pr-3 align-top">
                          <div className="font-semibold text-slate-900 dark:text-slate-100">{p.name}</div>
                          <div className="text-[11px] text-slate-500 dark:text-slate-400 font-mono">
                            {p.baseImage} · {p.loginUser}
                          </div>
                        </td>
                        <td className="py-3 px-3 align-top font-mono tabular-nums text-slate-700 dark:text-slate-300">
                          <div>{p.primaryCount}P / {w}W ({p.mode})</div>
                          <div className="text-[11px] text-slate-500 dark:text-slate-400">{cpu} vCPU · {ram} GiB</div>
                        </td>
                        <td className="py-3 px-3 align-top font-mono text-[11px] text-slate-600 dark:text-slate-400">
                          <div>{p.storagePool}</div>
                          <div>{p.networkBridge}{p.consolePort ? ` :${p.consolePort}` : ''}</div>
                        </td>
                        <td className="py-3 px-3 align-top">
                          <span className="inline-block px-2 py-0.5 rounded-md text-[10px] font-mono uppercase bg-amber-100 text-amber-800 dark:bg-amber-500/15 dark:text-amber-300">
                            {p.status}
                          </span>
                        </td>
                        <td className="py-3 pl-3 align-top">
                          <div className="flex items-center justify-end gap-1.5 flex-wrap">
                            <button
                              type="button"
                              disabled={!canManage}
                              onClick={() => void handleAction(p, 'build')}
                              title="Build (requires host runtime)"
                              className="px-2 py-1 rounded border border-slate-300 dark:border-slate-700 text-[11px] hover:bg-slate-100 dark:hover:bg-slate-800 disabled:opacity-40 whitespace-nowrap cursor-pointer"
                            >
                              Build
                            </button>
                            <button
                              type="button"
                              disabled={!canManage}
                              onClick={() => void handleAction(p, 'deploy')}
                              title="Deploy (requires host runtime)"
                              className="inline-flex items-center gap-1 px-2 py-1 rounded border border-blue-300 dark:border-blue-700 text-blue-700 dark:text-blue-300 text-[11px] hover:bg-blue-50 dark:hover:bg-blue-500/10 disabled:opacity-40 whitespace-nowrap cursor-pointer"
                            >
                              <Play className="w-3 h-3" aria-hidden="true" />
                              Deploy
                            </button>
                            <button
                              type="button"
                              disabled={!canManage}
                              onClick={() => void handleAction(p, 'restart')}
                              title="Restart"
                              aria-label={`Restart ${p.name}`}
                              className="min-w-6 min-h-6 inline-flex items-center justify-center p-1 rounded border border-slate-300 dark:border-slate-700 text-slate-600 dark:text-slate-300 hover:bg-slate-100 dark:hover:bg-slate-800 disabled:opacity-40 cursor-pointer"
                            >
                              <RotateCcw className="w-3 h-3" aria-hidden="true" />
                            </button>
                            <button
                              type="button"
                              disabled={!canManage}
                              onClick={() => void handleAction(p, 'token')}
                              title="Fetch Join Token"
                              className="px-2 py-1 rounded border border-slate-300 dark:border-slate-700 text-[11px] hover:bg-slate-100 dark:hover:bg-slate-800 disabled:opacity-40 whitespace-nowrap cursor-pointer"
                            >
                              Token
                            </button>
                            <ConfirmButton
                              disabled={!canManage}
                              onConfirm={() => void handleDelete(p)}
                              ariaLabel={`Delete ${p.name}`}
                              title={`Delete ${p.name}`}
                              className="p-1 rounded border border-rose-200 dark:border-rose-900 text-rose-600 dark:text-rose-400 hover:bg-rose-50 dark:hover:bg-rose-950/40 disabled:opacity-40 cursor-pointer"
                            />
                          </div>
                        </td>
                      </tr>
                    );
                  })}
                </tbody>
              </table>
            </div>
          )}
        </section>
      </div>

      <div className="grid grid-cols-1 xl:grid-cols-2 gap-5">
        <section className="rounded-xl border border-slate-200 dark:border-slate-800 bg-white dark:bg-[#121922] p-5 space-y-3 min-w-0">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <div className="min-w-0">
              <h2 className="text-sm font-semibold text-slate-900 dark:text-slate-100">Live CLI Probe ({meta.title})</h2>
              <p className="text-xs text-slate-600 dark:text-slate-400 break-words">Shell-free output from <span className="font-mono break-all">GET /api/orchestrators/{kind}/runtime</span>.</p>
            </div>
            {cliProbe && (
              <span className={`px-2 py-0.5 rounded font-mono text-[10px] uppercase ${
                cliProbe.available
                  ? 'bg-emerald-100 text-emerald-800 dark:bg-emerald-500/15 dark:text-emerald-300'
                  : 'bg-amber-100 text-amber-800 dark:bg-amber-500/15 dark:text-amber-300'
              }`}>
                {cliProbe.binary}: {cliProbe.available ? 'OK' : 'MISSING'}
              </span>
            )}
          </div>
          {cliProbeError && (
            <p role="alert" className="text-xs text-rose-700 dark:text-rose-300 bg-rose-50 dark:bg-rose-950/30 border border-rose-200 dark:border-rose-800 rounded px-3 py-2">
              {cliProbeError}
            </p>
          )}
          {cliProbe ? (
            cliProbe.output ? (
              <pre className="p-3 rounded-md bg-slate-950 text-slate-100 font-mono text-xs overflow-x-auto max-h-48">
                {cliProbe.output}
              </pre>
            ) : (
              <p className="text-xs text-slate-600 dark:text-slate-400">
                {cliProbe.available
                  ? `Binary "${cliProbe.binary}" responded with empty output (no running workloads).`
                  : `Binary "${cliProbe.binary}" returned no output or could not run (verify daemon socket, kubeconfig, or AppArmor).`}
              </p>
            )
          ) : (
            <p className="text-xs text-slate-600 dark:text-slate-400">Probing host runtime…</p>
          )}
        </section>

        <section className="rounded-xl border border-slate-200 dark:border-slate-800 bg-white dark:bg-[#121922] p-5 space-y-3 min-w-0">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <div>
              <h2 className="text-sm font-semibold text-slate-900 dark:text-slate-100">Host LXC Containers &amp; Command Preview</h2>
              <p className="text-xs text-slate-600 dark:text-slate-400">Read-only <span className="font-mono">lxc-ls</span> listing and shell-free argv / cgroups v2 builder.</p>
            </div>
            <button
              type="button"
              onClick={() => void loadLxcContainers()}
              disabled={lxcLoading}
              className="px-2.5 py-1.5 text-xs font-medium rounded-lg border border-slate-300 dark:border-slate-700 hover:bg-slate-50 dark:hover:bg-slate-800 disabled:opacity-45 cursor-pointer"
            >
              {lxcLoading ? 'Listing…' : 'List LXC'}
            </button>
          </div>
          {lxcError && (
            <p role="alert" className="text-xs text-amber-800 dark:text-amber-200 bg-amber-50 dark:bg-amber-950/30 border border-amber-200 dark:border-amber-800 rounded px-3 py-2">
              {lxcError}
            </p>
          )}
          {lxcContainers && (
            lxcContainers.length === 0 ? (
              <p className="text-xs text-slate-600 dark:text-slate-400">No host LXC containers reported by <span className="font-mono">lxc-ls</span>.</p>
            ) : (
              <div className="overflow-x-auto border border-slate-200 dark:border-slate-800 rounded-md">
                <table className="w-full min-w-[520px] text-xs font-mono">
                  <thead className="bg-slate-50 dark:bg-[#0E141C] text-slate-600 dark:text-slate-400">
                    <tr className="border-b border-slate-200 dark:border-slate-800">
                      <th className="text-left px-3 py-1.5">Name</th>
                      <th className="text-left px-3 py-1.5">State</th>
                      <th className="text-left px-3 py-1.5">IPv4</th>
                      <th className="text-right px-3 py-1.5">Memory</th>
                    </tr>
                  </thead>
                  <tbody className="divide-y divide-slate-200 dark:divide-slate-800">
                    {lxcContainers.map((ct) => (
                      <tr key={ct.name}>
                        <td className="px-3 py-1.5">{ct.name}</td>
                        <td className="px-3 py-1.5">{ct.state}</td>
                        <td className="px-3 py-1.5">{ct.ipv4 || '—'}</td>
                        <td className="px-3 py-1.5 text-right">{ct.memory || '—'}</td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            )
          )}
          <form onSubmit={handleLxcPreview} className="pt-2 border-t border-slate-200 dark:border-slate-800 space-y-2">
            <div className="grid grid-cols-1 sm:grid-cols-3 gap-2">
              <select
                aria-label="LXC operation"
                value={lxcOp}
                onChange={(e) => setLxcOp(e.target.value as typeof lxcOp)}
                className={inputClass}
              >
                <option value="info">info</option>
                <option value="start">start</option>
                <option value="stop">stop</option>
                <option value="destroy">destroy</option>
                <option value="clone">clone</option>
                <option value="limits">limits (cgroup2)</option>
              </select>
              {lxcOp !== 'limits' ? (
                <input
                  required
                  aria-label="LXC container name"
                  value={lxcName}
                  onChange={(e) => setLxcName(e.target.value)}
                  placeholder="ct-app-01"
                  className={inputClass}
                />
              ) : (
                <input
                  type="number"
                  min={64}
                  max={1048576}
                  aria-label="LXC memory limit in MiB"
                  value={lxcMemMb}
                  onChange={(e) => setLxcMemMb(Number(e.target.value))}
                  className={inputClass}
                />
              )}
              {lxcOp === 'clone' ? (
                <input
                  required
                  aria-label="Clone destination container name"
                  value={lxcDestName}
                  onChange={(e) => setLxcDestName(e.target.value)}
                  placeholder="ct-app-02"
                  className={inputClass}
                />
              ) : lxcOp === 'limits' ? (
                <input
                  type="number"
                  min={1}
                  max={256}
                  aria-label="LXC CPU cores limit"
                  value={lxcCores}
                  onChange={(e) => setLxcCores(Number(e.target.value))}
                  className={inputClass}
                />
              ) : (
                <button
                  type="submit"
                  disabled={!canManage}
                  className="px-3 py-2 text-xs font-semibold rounded-lg bg-slate-900 dark:bg-slate-700 text-white disabled:opacity-45 cursor-pointer"
                >
                  Preview Argv
                </button>
              )}
            </div>
            {(lxcOp === 'clone' || lxcOp === 'limits') && (
              <div className="flex flex-wrap items-center justify-between gap-2">
                {lxcOp === 'clone' ? (
                  <label className="flex items-center gap-2 text-xs text-slate-700 dark:text-slate-300">
                    <input type="checkbox" checked={lxcLinked} onChange={(e) => setLxcLinked(e.target.checked)} />
                    Linked snapshot clone (-s)
                  </label>
                ) : (
                  <span className="text-[11px] text-slate-600 dark:text-slate-400">Memory (MiB) / CPU cores ceiling</span>
                )}
                <button
                  type="submit"
                  disabled={!canManage}
                  className="px-3 py-1.5 text-xs font-semibold rounded-lg bg-slate-900 dark:bg-slate-700 text-white disabled:opacity-45 cursor-pointer"
                >
                  Preview
                </button>
              </div>
            )}
          </form>
          {lxcPreviewErr && (
            <p role="alert" className="text-xs text-rose-700 dark:text-rose-300">{lxcPreviewErr}</p>
          )}
          {lxcPreview && (
            <div className="space-y-1">
              <div className="text-[11px] font-mono text-slate-600 dark:text-slate-400">executed: {String(lxcPreview.executed)}</div>
              <pre className="p-2.5 rounded-md bg-slate-950 text-slate-100 font-mono text-xs overflow-x-auto">
                {lxcPreview.cgroup2
                  ? lxcPreview.cgroup2.trim()
                  : lxcPreview.command
                    ? [lxcPreview.command.binary, ...lxcPreview.command.args].join(' ')
                    : ''}
              </pre>
            </div>
          )}
        </section>
      </div>
        </div>
      )}

      {activeTab === 'telemetry' && (
        <div
          role="tabpanel"
          id={`orch-${kind}-panel-telemetry`}
          aria-labelledby={`orch-${kind}-tab-telemetry`}
        >
          {renderOrchestratorTelemetry(kind, token ?? null, resolvedDark)}
        </div>
      )}

      {activeTab === 'analytics' && (
        <div
          role="tabpanel"
          id={`orch-${kind}-panel-analytics`}
          aria-labelledby={`orch-${kind}-tab-analytics`}
        >
          {renderOrchestratorAnalytics(kind, token ?? null, resolvedDark)}
        </div>
      )}
    </div>
  );
}
