import { useCallback, useEffect, useMemo, useRef, useState, type FormEvent } from 'react';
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
import { Activity, Download, Gauge, HeartPulse, Info, RefreshCw, ShieldCheck, SlidersHorizontal } from 'lucide-react';
import type { ClusterOverview } from '../types/sparkve';
import { buildCsvReport } from '../utils/sparkve';
import { handleTabListKeyDown } from '../utils/tabKeyboard';
import {
  WCAG_SERIES_DASH_PATTERNS,
  computeMrtgStats,
  downsampleLttb,
  type MrtgStats,
} from '../utils/lttb';
import { MetricCard } from './ui/MetricCard';
import { SectionHeader } from './ui/SectionHeader';

type HistoryWindow = '1h' | '24h' | '7d' | '30d';
type SlaTab = 'live' | 'simulator';

interface HistorySample {
  timestamp: string;
  cpuPct: number;
  memoryPct: number;
  netRxMbps: number;
  netTxMbps: number;
}

interface CoreStat {
  name: string;
  user: number;
  nice: number;
  system: number;
  idle: number;
  iowait: number;
  irq: number;
  softirq: number;
  steal: number;
  guest: number;
  total: number;
  busy: number;
  busyPct: number;
}

interface MeminfoExtended {
  totalKib: number;
  freeKib: number;
  availableKib: number;
  buffersKib: number;
  cachedKib: number;
  slabKib: number;
  sreclaimableKib: number;
  dirtyKib: number;
  pageTablesKib: number;
  shmemKib: number;
  kernelStackKib: number;
  swapTotalKib: number;
  swapFreeKib: number;
}

interface VMStat {
  ctxt: number;
  processes: number;
  pgfault: number;
  pgmajfault: number;
  pgpgin: number;
  pgpgout: number;
  pswpin: number;
  pswpout: number;
  oomKill: number;
}

interface PSIWindow {
  avg10: number;
  avg60: number;
  avg300: number;
  totalUs: number;
}

interface PSISubsystem {
  some: PSIWindow;
  full?: PSIWindow;
}

interface DeepTelemetry {
  collectedAt: string;
  available: boolean;
  cores: CoreStat[];
  meminfo: MeminfoExtended;
  vmstat: VMStat;
  psi: {
    available: boolean;
    cpu?: PSISubsystem;
    memory?: PSISubsystem;
    io?: PSISubsystem;
  };
}

interface SLAResummary {
  targetSloPct: number;
  errorBudgetMin: number;
  consumedMin: number;
  remainingPct: number;
  burnRate1h: number;
  burnRate6h: number;
  alertSeverity: 'ok' | 'warning' | 'critical';
  suppressedMaintenance: boolean;
  mttdMin?: number;
  mttrMin?: number;
  p50Ms: number;
  p95Ms: number;
  p99Ms: number;
  heatmapScale?: number[];
  // Optional v2 dual-plane fields — rendered as Insufficient Data when omitted by the API.
  rawUptimePct?: number | null;
  slaAdjustedUptimePct?: number | null;
  controlPlaneUptimePct?: number | null;
  dataPlaneUptimePct?: number | null;
  probeSampleCount?: number | null;
  incidentCount?: number | null;
  controlPlaneAvailable?: boolean | null;
  controlPlaneSummary?: string;
  dataPlaneAvailable?: boolean | null;
  dataPlaneSummary?: string;
}

interface ChartPoint {
  time: string;
  cpuPct: number;
  memoryPct: number;
  netRxMbps: number;
  netTxMbps: number;
  diskIops: number | null;
  readLatencyMs: number | null;
  cpuReadyMs: number | null;
}

interface ReportsViewProps {
  data: ClusterOverview;
  dark: boolean;
  apiFetch: <T,>(url: string, options?: RequestInit) => Promise<T>;
}

const CHART_LTTB_THRESHOLD = 180;

function formatKib(kib: number, available: boolean): string {
  if (!available) return 'Unavailable';
  const bytes = kib * 1024;
  if (bytes >= 1024 ** 3) return `${(bytes / 1024 ** 3).toFixed(2)} GiB`;
  if (bytes >= 1024 ** 2) return `${(bytes / 1024 ** 2).toFixed(1)} MiB`;
  return `${kib.toLocaleString()} KiB`;
}

function formatMrtgValue(value: number | null, unit: string, decimals = 1): string {
  if (value === null || !Number.isFinite(value)) return '—';
  return `${value.toFixed(decimals)}${unit}`;
}

function burnRateClass(rate: number | null): string {
  if (rate === null) {
    return 'bg-slate-100 text-slate-700 dark:bg-slate-800 dark:text-slate-300 border-slate-300 dark:border-slate-700';
  }
  if (rate >= 14.4) {
    return 'bg-rose-500/15 text-rose-800 dark:text-rose-200 border-rose-500/40';
  }
  if (rate >= 6) {
    return 'bg-orange-500/15 text-orange-800 dark:text-orange-200 border-orange-500/40';
  }
  if (rate >= 1) {
    return 'bg-amber-500/15 text-amber-800 dark:text-amber-200 border-amber-500/40';
  }
  return 'bg-emerald-500/15 text-emerald-800 dark:text-emerald-200 border-emerald-500/40';
}

function severityBadgeClass(severity: SLAResummary['alertSeverity']): string {
  if (severity === 'critical') {
    return 'bg-rose-500/15 text-rose-800 dark:text-rose-200 border-rose-500/40';
  }
  if (severity === 'warning') {
    return 'bg-amber-500/15 text-amber-800 dark:text-amber-200 border-amber-500/40';
  }
  return 'bg-emerald-500/15 text-emerald-800 dark:text-emerald-200 border-emerald-500/40';
}

function parseLatencyList(raw: string): number[] {
  return raw
    .split(/[\s,;]+/)
    .map((s) => Number(s.trim()))
    .filter((n) => Number.isFinite(n) && n >= 0)
    .slice(0, 500);
}

function MrtgHeaderStrip({
  label,
  stats,
  unit,
  decimals = 1,
}: {
  label: string;
  stats: MrtgStats;
  unit: string;
  decimals?: number;
}) {
  return (
    <div className="flex flex-wrap items-center gap-x-3 gap-y-1 text-[11px] font-mono text-slate-600 dark:text-slate-300 tabular-nums">
      <span className="font-semibold text-slate-800 dark:text-slate-100">{label}</span>
      <span>Cur {formatMrtgValue(stats.current, unit, decimals)}</span>
      <span>Avg {formatMrtgValue(stats.avg, unit, decimals)}</span>
      <span>P95 {formatMrtgValue(stats.p95, unit, decimals)}</span>
      <span>Max {formatMrtgValue(stats.max, unit, decimals)}</span>
    </div>
  );
}

function formatFiniteOrInsufficient(value: number | null | undefined, suffix: string, decimals = 2): string | null {
  if (typeof value !== 'number' || !Number.isFinite(value)) return null;
  return `${value.toFixed(decimals)}${suffix}`;
}

export function ReportsView({ data, dark, apiFetch }: ReportsViewProps) {
  const [windowKey, setWindowKey] = useState<HistoryWindow>('1h');
  const [slaTab, setSlaTab] = useState<SlaTab>('live');
  const [histSamples, setHistSamples] = useState<HistorySample[] | null>(null);
  const [histErr, setHistErr] = useState('');

  const [deep, setDeep] = useState<DeepTelemetry | null>(null);
  const [deepLoading, setDeepLoading] = useState(false);
  const [deepErr, setDeepErr] = useState('');

  // Live SLA summary (only populated by backend response without fabricated zeros)
  const [liveSla, setLiveSla] = useState<SLAResummary | null>(null);
  const [liveSlaLoading, setLiveSlaLoading] = useState(false);
  const [liveSlaErr, setLiveSlaErr] = useState('');

  // What-If Simulator inputs (isolated from Live SLA Report)
  const [targetSloPct, setTargetSloPct] = useState<number>(99.9);
  const [probeDowntimeMin, setProbeDowntimeMin] = useState<number>(0);
  const [incidentDowntimeMin, setIncidentDowntimeMin] = useState<number>(0);
  const [errorRate1hPct, setErrorRate1hPct] = useState<number>(0);
  const [errorRate6hPct, setErrorRate6hPct] = useState<number>(0);
  const [mttdInputMin, setMttdInputMin] = useState<number>(0);
  const [mttrInputMin, setMttrInputMin] = useState<number>(0);
  const [latencySamplesText, setLatencySamplesText] = useState<string>('');
  const [maintenanceActive, setMaintenanceActive] = useState<boolean>(false);
  const [simResult, setSimResult] = useState<SLAResummary | null>(null);
  const [simHasRun, setSimHasRun] = useState(false);
  const [simLoading, setSimLoading] = useState(false);
  const [simErr, setSimErr] = useState('');

  useEffect(() => {
    let active = true;
    setHistErr('');
    apiFetch<{ window: string; count: number; samples: HistorySample[] }>(
      `/api/telemetry/history?window=${encodeURIComponent(windowKey)}`,
    )
      .then((res) => {
        if (active) setHistSamples(Array.isArray(res.samples) ? res.samples : []);
      })
      .catch((err) => {
        if (active) {
          setHistSamples(null);
          setHistErr(err instanceof Error ? err.message : 'TSDB history unavailable');
        }
      });
    return () => {
      active = false;
    };
  }, [windowKey, apiFetch]);

  const deepSeqRef = useRef(0);
  const deepAbortRef = useRef<AbortController | null>(null);
  const liveSlaSeqRef = useRef(0);
  const liveSlaAbortRef = useRef<AbortController | null>(null);

  const loadDeepTelemetry = useCallback(async () => {
    const seq = ++deepSeqRef.current;
    deepAbortRef.current?.abort();
    const controller = new AbortController();
    deepAbortRef.current = controller;
    setDeepLoading(true);
    setDeepErr('');
    try {
      const res = await apiFetch<DeepTelemetry>('/api/telemetry/deep', { signal: controller.signal });
      if (deepSeqRef.current !== seq || controller.signal.aborted) return;
      setDeep(res);
    } catch (err) {
      if (deepSeqRef.current !== seq || controller.signal.aborted || (err instanceof DOMException && err.name === 'AbortError')) return;
      setDeep(null);
      setDeepErr(err instanceof Error ? err.message : 'Deep kernel telemetry unavailable on this host.');
    } finally {
      if (deepSeqRef.current === seq && !controller.signal.aborted) setDeepLoading(false);
    }
  }, [apiFetch]);

  useEffect(() => {
    void loadDeepTelemetry();
    return () => deepAbortRef.current?.abort();
  }, [loadDeepTelemetry]);

  const rawSeries = useMemo<ChartPoint[]>(
    () =>
      histSamples && histSamples.length > 0
        ? histSamples.map((s) => ({
            time: new Date(s.timestamp).toLocaleTimeString([], {
              hour: '2-digit',
              minute: '2-digit',
              second: '2-digit',
            }),
            cpuPct: Number(s.cpuPct.toFixed(1)),
            memoryPct: Number(s.memoryPct.toFixed(1)),
            netRxMbps: Number(s.netRxMbps.toFixed(2)),
            netTxMbps: Number(s.netTxMbps.toFixed(2)),
            diskIops: null,
            readLatencyMs: null,
            cpuReadyMs: null,
          }))
        : data.telemetry,
    [histSamples, data.telemetry],
  );

  // MRTG summary statistics computed from full observed series before LTTB downsampling.
  const cpuStats = useMemo(() => computeMrtgStats(rawSeries.map((p) => p.cpuPct)), [rawSeries]);
  const memStats = useMemo(() => computeMrtgStats(rawSeries.map((p) => p.memoryPct)), [rawSeries]);
  const netRxStats = useMemo(() => computeMrtgStats(rawSeries.map((p) => p.netRxMbps)), [rawSeries]);
  const netTxStats = useMemo(() => computeMrtgStats(rawSeries.map((p) => p.netTxMbps)), [rawSeries]);

  // LTTB downsampling keeps chart rendering fast while preserving spikes and endpoints.
  const cpuMemChartSeries = useMemo(() => {
    const indexed = rawSeries.map((point, idx) => ({ ts: idx, value: point.cpuPct, point }));
    return downsampleLttb(indexed, CHART_LTTB_THRESHOLD).map((d) => d.point);
  }, [rawSeries]);

  const netChartSeries = useMemo(() => {
    const indexed = rawSeries.map((point, idx) => ({
      ts: idx,
      value: Math.max(point.netRxMbps, point.netTxMbps),
      point,
    }));
    return downsampleLttb(indexed, CHART_LTTB_THRESHOLD).map((d) => d.point);
  }, [rawSeries]);

  // Real integer counts derived from live /proc CPU% samples for server-side log1p heatmap scaling.
  const realHeatmapCounts = useMemo(
    () => rawSeries.slice(-24).map((p) => Math.max(0, Math.round(p.cpuPct))),
    [rawSeries],
  );

  // Avoid unnecessary SLA refetches when live samples have not changed; track target SLO & sample buckets.
  const heatmapBucketKey = realHeatmapCounts.join(',');
  const loadLiveSla = useCallback(async () => {
    const seq = ++liveSlaSeqRef.current;
    liveSlaAbortRef.current?.abort();
    const controller = new AbortController();
    liveSlaAbortRef.current = controller;
    setLiveSlaLoading(true);
    setLiveSlaErr('');
    try {
      // Do not submit fabricated zero downtime or error-rate inputs for live SLA status.
      const counts = heatmapBucketKey.length > 0 ? heatmapBucketKey.split(',').map(Number) : undefined;
      const res = await apiFetch<SLAResummary>('/api/observability/sla/summary', {
        method: 'POST',
        signal: controller.signal,
        body: JSON.stringify({
          targetSloPct,
          heatmapCounts: counts,
        }),
      });
      if (liveSlaSeqRef.current !== seq || controller.signal.aborted) return;
      setLiveSla(res);
    } catch (err) {
      if (liveSlaSeqRef.current !== seq || controller.signal.aborted || (err instanceof DOMException && err.name === 'AbortError')) return;
      setLiveSla(null);
      setLiveSlaErr(err instanceof Error ? err.message : 'Live SLA endpoint unavailable.');
    } finally {
      if (liveSlaSeqRef.current === seq && !controller.signal.aborted) setLiveSlaLoading(false);
    }
  }, [apiFetch, targetSloPct, heatmapBucketKey]);

  useEffect(() => {
    void loadLiveSla();
    return () => liveSlaAbortRef.current?.abort();
  }, [loadLiveSla]);

  const runSimulation = useCallback(async () => {
    setSimLoading(true);
    setSimErr('');
    try {
      const incidents =
        mttdInputMin > 0 || mttrInputMin > 0
          ? (() => {
              const detected = Date.now() - Math.max(mttdInputMin, mttrInputMin, 1) * 60_000;
              return [
                {
                  detectedAt: new Date(detected).toISOString(),
                  ...(mttdInputMin > 0
                    ? { acknowledgedAt: new Date(detected + mttdInputMin * 60_000).toISOString() }
                    : {}),
                  ...(mttrInputMin > 0
                    ? { resolvedAt: new Date(detected + mttrInputMin * 60_000).toISOString() }
                    : {}),
                },
              ];
            })()
          : undefined;

      const parsedLatencies = parseLatencyList(latencySamplesText);
      const res = await apiFetch<SLAResummary>('/api/observability/sla/summary', {
        method: 'POST',
        body: JSON.stringify({
          targetSloPct,
          probeDowntimeMin: Math.max(0, probeDowntimeMin),
          incidentDowntimeMin: Math.max(0, incidentDowntimeMin),
          errorRate1hPct: Math.max(0, errorRate1hPct),
          errorRate6hPct: Math.max(0, errorRate6hPct),
          maintenanceActive,
          incidents,
          latencySamplesMs: parsedLatencies.length > 0 ? parsedLatencies : undefined,
          heatmapCounts: realHeatmapCounts.length > 0 ? realHeatmapCounts : undefined,
        }),
      });
      setSimResult(res);
      setSimHasRun(true);
    } catch (err) {
      setSimResult(null);
      setSimErr(err instanceof Error ? err.message : 'SLA simulator endpoint unavailable.');
    } finally {
      setSimLoading(false);
    }
  }, [
    apiFetch,
    targetSloPct,
    probeDowntimeMin,
    incidentDowntimeMin,
    errorRate1hPct,
    errorRate6hPct,
    maintenanceActive,
    mttdInputMin,
    mttrInputMin,
    latencySamplesText,
    realHeatmapCounts,
  ]);

  const activeHeatmapSource = slaTab === 'simulator' && simResult?.heatmapScale ? simResult : liveSla;

  // Perceptual log1p bars strictly derived from real CPU samples (or backend-scaled copy of them).
  const heatmapBars = useMemo(() => {
    if (activeHeatmapSource?.heatmapScale && activeHeatmapSource.heatmapScale.length > 0) {
      return {
        ratios: activeHeatmapSource.heatmapScale,
        label: 'Server log1p perceptual intensity (live telemetry buckets)',
        rawValues: realHeatmapCounts,
      };
    }
    const maxVal = realHeatmapCounts.reduce((acc, v) => (v > acc ? v : acc), 0);
    const denom = Math.log1p(Math.max(maxVal, 1e-9));
    return {
      ratios: realHeatmapCounts.map((v) => (v <= 0 ? 0 : Math.min(1, Math.log1p(v) / denom))),
      label: 'Perceptual log1p CPU % intensity (live /proc samples)',
      rawValues: realHeatmapCounts,
    };
  }, [activeHeatmapSource, realHeatmapCounts]);

  const axisColor = dark ? '#94a3b8' : '#475569';
  const gridColor = dark ? '#1e293b' : '#e2e8f0';
  const tooltipBg = dark ? '#0f172a' : '#ffffff';
  const tooltipBorder = dark ? '#334155' : '#cbd5e1';

  const hasBlockTelemetry = data.telemetry.some((p) => p.diskIops !== null || p.readLatencyMs !== null);
  const hasCpuReady = data.telemetry.some((p) => p.cpuReadyMs !== null);

  const handleExportCsv = () => {
    const csv = buildCsvReport(data.instances);
    const blob = new Blob([csv], { type: 'text/csv;charset=utf-8;' });
    const url = URL.createObjectURL(blob);
    const a = document.createElement('a');
    a.href = url;
    a.download = 'sparkve-live-inventory.csv';
    document.body.appendChild(a);
    a.click();
    a.remove();
    window.setTimeout(() => URL.revokeObjectURL(url), 1000);
  };

  const handleSimulatorSubmit = (e: FormEvent) => {
    e.preventDefault();
    void runSimulation();
  };

  // Detect whether backend returned real probe/incident telemetry rather than empty defaults.
  const hasProbeData =
    typeof liveSla?.probeSampleCount === 'number' && Number.isFinite(liveSla.probeSampleCount) && liveSla.probeSampleCount > 0;
  const hasIncidentData =
    typeof liveSla?.incidentCount === 'number' && Number.isFinite(liveSla.incidentCount) && liveSla.incidentCount > 0;
  const hasLiveRawSla = hasProbeData && typeof liveSla?.rawUptimePct === 'number' && Number.isFinite(liveSla.rawUptimePct);
  const hasLiveAdjustedSla =
    hasProbeData &&
    typeof liveSla?.slaAdjustedUptimePct === 'number' &&
    Number.isFinite(liveSla.slaAdjustedUptimePct);

  const hasControlPlane =
    typeof liveSla?.controlPlaneAvailable === 'boolean' ? liveSla.controlPlaneAvailable : null;
  const hasDataPlane =
    typeof liveSla?.dataPlaneAvailable === 'boolean' ? liveSla.dataPlaneAvailable : null;

  const simHasLatencies = parseLatencyList(latencySamplesText).length > 0;
  const simBudgetPct = simResult ? simResult.remainingPct : null;
  const simBudgetBarClass =
    simBudgetPct === null
      ? 'bg-slate-400'
      : simBudgetPct >= 50
        ? 'sparkve-bar-emerald'
        : simBudgetPct >= 20
          ? 'sparkve-bar-amber'
          : 'sparkve-bar-rose';

  const psiEntries: Array<{ label: string; sub: PSISubsystem }> = [];
  if (deep?.psi.cpu) psiEntries.push({ label: 'CPU', sub: deep.psi.cpu });
  if (deep?.psi.memory) psiEntries.push({ label: 'Memory', sub: deep.psi.memory });
  if (deep?.psi.io) psiEntries.push({ label: 'I/O', sub: deep.psi.io });

  return (
    <div className="space-y-5 min-w-0">
      <section className="rounded-xl border border-slate-200 dark:border-slate-800 bg-white dark:bg-[#121922] p-4 sm:p-5 min-w-0">
        <SectionHeader
          as="h1"
          title="Live Host Reports, Deep Telemetry & SRE SLA"
          subtitle={`Observed /proc samples via bounded TSDB ring (${rawSeries.length} points · window ${windowKey.toUpperCase()}) · zero synthetic interpolation`}
          badge="Observability"
          tone="accent"
          icon={<Activity className="w-4 h-4" aria-hidden="true" />}
          actions={
            <>
              <div
                className="inline-flex rounded-lg border border-slate-200 dark:border-slate-700 overflow-hidden"
                role="group"
                aria-label="TSDB window"
              >
                {(['1h', '24h', '7d', '30d'] as const).map((w) => (
                  <button
                    key={w}
                    type="button"
                    onClick={() => setWindowKey(w)}
                    className={`px-2.5 py-1.5 text-[11px] font-mono uppercase cursor-pointer ${
                      windowKey === w
                        ? 'bg-indigo-600 text-white'
                        : 'bg-white dark:bg-[#0B1016] text-slate-600 dark:text-slate-300 hover:bg-slate-50 dark:hover:bg-slate-800'
                    }`}
                  >
                    {w}
                  </button>
                ))}
              </div>
              <button
                type="button"
                onClick={handleExportCsv}
                className="inline-flex items-center gap-1.5 px-3 py-1.5 text-xs font-semibold rounded-lg bg-indigo-600 hover:bg-indigo-700 text-white whitespace-nowrap cursor-pointer"
              >
                <Download className="w-3.5 h-3.5" aria-hidden="true" />
                Export CSV ({data.instances.length})
              </button>
            </>
          }
        />
      </section>

      {histErr && (
        <div className="px-4 py-2.5 rounded-lg border border-amber-300/70 dark:border-amber-600/40 bg-amber-50/70 dark:bg-amber-950/25 text-xs text-amber-900 dark:text-amber-200 break-words">
          TSDB API fallback to live /api/telemetry stream: {histErr}
        </div>
      )}

      {/* Real TSDB Charts with MRTG Header Stats & LTTB Downsampling */}
      <div className="grid grid-cols-1 lg:grid-cols-2 gap-5 min-w-0">
        <section className="bg-white dark:bg-[#121922] border border-slate-200 dark:border-slate-800 rounded-xl p-4 sm:p-5 min-w-0 space-y-3">
          <div className="space-y-1.5 min-w-0">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <h2 className="text-sm font-semibold text-slate-900 dark:text-slate-100">Host CPU & Memory %</h2>
              <span className="text-[10px] font-mono text-slate-500 dark:text-slate-400">
                LTTB {cpuMemChartSeries.length}/{rawSeries.length} pts · solid=CPU, dashed=Mem
              </span>
            </div>
            <p className="text-xs text-slate-600 dark:text-slate-400">Direct /proc/stat delta and /proc/meminfo</p>
            <div className="flex flex-col gap-1 pt-1 border-t border-slate-100 dark:border-slate-800/80">
              <MrtgHeaderStrip label="CPU" stats={cpuStats} unit="%" />
              <MrtgHeaderStrip label="MEM" stats={memStats} unit="%" />
            </div>
          </div>
          <div className="h-[240px] w-full min-w-0">
            {cpuMemChartSeries.length === 0 ? (
              <div className="h-full flex items-center justify-center rounded-lg border border-dashed border-slate-300 dark:border-slate-700 text-xs text-slate-500 dark:text-slate-400">
                Insufficient Data — no CPU/memory samples recorded for window {windowKey.toUpperCase()}.
              </div>
            ) : (
              <ResponsiveContainer width="100%" height="100%">
                <AreaChart data={cpuMemChartSeries} margin={{ top: 4, right: 16, left: -8, bottom: 0 }}>
                  <CartesianGrid strokeDasharray="3 3" stroke={gridColor} vertical={false} />
                  <XAxis dataKey="time" stroke={axisColor} minTickGap={24} tick={{ fontSize: 11, fontFamily: 'JetBrains Mono' }} />
                  <YAxis domain={[0, 100]} stroke={axisColor} tick={{ fontSize: 11, fontFamily: 'JetBrains Mono' }} unit="%" />
                  <Tooltip contentStyle={{ backgroundColor: tooltipBg, borderColor: tooltipBorder, borderRadius: '8px', fontSize: '12px', fontFamily: 'JetBrains Mono' }} />
                  <Area
                    type="monotone"
                    dataKey="cpuPct"
                    name="CPU %"
                    stroke="#4f46e5"
                    strokeDasharray={WCAG_SERIES_DASH_PATTERNS[0]}
                    fill="#4f46e5"
                    fillOpacity={0.18}
                    strokeWidth={2}
                    isAnimationActive={false}
                  />
                  <Area
                    type="monotone"
                    dataKey="memoryPct"
                    name="Memory %"
                    stroke="#059669"
                    strokeDasharray={WCAG_SERIES_DASH_PATTERNS[1]}
                    fill="#059669"
                    fillOpacity={0.14}
                    strokeWidth={2}
                    isAnimationActive={false}
                  />
                </AreaChart>
              </ResponsiveContainer>
            )}
          </div>
        </section>

        <section className="bg-white dark:bg-[#121922] border border-slate-200 dark:border-slate-800 rounded-xl p-4 sm:p-5 min-w-0 space-y-3">
          <div className="space-y-1.5 min-w-0">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <h2 className="text-sm font-semibold text-slate-900 dark:text-slate-100">Network Throughput (Mbps)</h2>
              <span className="text-[10px] font-mono text-slate-500 dark:text-slate-400">
                LTTB {netChartSeries.length}/{rawSeries.length} pts
              </span>
            </div>
            <p className="text-xs text-slate-600 dark:text-slate-400">Measured non-loopback delta from /proc/net/dev</p>
            <div className="flex flex-col gap-1 pt-1 border-t border-slate-100 dark:border-slate-800/80">
              <MrtgHeaderStrip label="RX" stats={netRxStats} unit=" Mbps" decimals={2} />
              <MrtgHeaderStrip label="TX" stats={netTxStats} unit=" Mbps" decimals={2} />
            </div>
          </div>
          <div className="h-[240px] w-full min-w-0">
            {netChartSeries.length === 0 ? (
              <div className="h-full flex items-center justify-center rounded-lg border border-dashed border-slate-300 dark:border-slate-700 text-xs text-slate-500 dark:text-slate-400">
                Insufficient Data — no network throughput samples recorded for window {windowKey.toUpperCase()}.
              </div>
            ) : (
              <ResponsiveContainer width="100%" height="100%">
                <BarChart data={netChartSeries} margin={{ top: 4, right: 16, left: -4, bottom: 0 }}>
                  <CartesianGrid strokeDasharray="3 3" stroke={gridColor} vertical={false} />
                  <XAxis dataKey="time" stroke={axisColor} minTickGap={24} tick={{ fontSize: 11, fontFamily: 'JetBrains Mono' }} />
                  <YAxis stroke={axisColor} tick={{ fontSize: 11, fontFamily: 'JetBrains Mono' }} />
                  <Tooltip contentStyle={{ backgroundColor: tooltipBg, borderColor: tooltipBorder, borderRadius: '8px', fontSize: '12px', fontFamily: 'JetBrains Mono' }} />
                  <Bar
                    dataKey="netRxMbps"
                    name="Ingress Mbps"
                    fill="#0891b2"
                    stroke="#0e7490"
                    strokeWidth={1.5}
                    strokeDasharray={WCAG_SERIES_DASH_PATTERNS[0]}
                    radius={[3, 3, 0, 0]}
                    isAnimationActive={false}
                  />
                  <Bar
                    dataKey="netTxMbps"
                    name="Egress Mbps"
                    fill="#7c3aed"
                    stroke="#5b21b6"
                    strokeWidth={1.5}
                    strokeDasharray={WCAG_SERIES_DASH_PATTERNS[1]}
                    radius={[3, 3, 0, 0]}
                    isAnimationActive={false}
                  />
                </BarChart>
              </ResponsiveContainer>
            )}
          </div>
        </section>
      </div>

      {/* Deep Kernel Telemetry Panel (GET /api/telemetry/deep) */}
      <section className="rounded-xl border border-slate-200 dark:border-slate-800 bg-white dark:bg-[#121922] p-4 sm:p-5 space-y-4 min-w-0">
        <SectionHeader
          title="Deep Kernel Telemetry (Per-Core, Meminfo, vmstat & Linux PSI)"
          subtitle={`Live Linux /proc probe via GET /api/telemetry/deep${deep?.collectedAt ? ` · ${new Date(deep.collectedAt).toLocaleTimeString()}` : ''}`}
          tone="success"
          icon={<HeartPulse className="w-4 h-4" aria-hidden="true" />}
          actions={
            <button
              type="button"
              onClick={() => void loadDeepTelemetry()}
              disabled={deepLoading}
              className="inline-flex items-center gap-1.5 px-3 py-1.5 text-xs font-medium rounded-lg border border-emerald-300 dark:border-emerald-700 bg-emerald-50 dark:bg-emerald-950/30 text-emerald-800 dark:text-emerald-200 hover:bg-emerald-100 dark:hover:bg-emerald-900/40 disabled:opacity-50 cursor-pointer shrink-0"
            >
              <RefreshCw className={`w-3.5 h-3.5 ${deepLoading ? 'motion-safe:animate-spin' : ''}`} aria-hidden="true" />
              Refresh Deep Probe
            </button>
          }
        />

        {deepErr && (
          <div
            role="alert"
            className="px-3 py-2.5 rounded-lg border border-amber-300 dark:border-amber-700 bg-amber-50/70 dark:bg-amber-950/30 text-xs text-amber-900 dark:text-amber-200 break-words"
          >
            Deep kernel telemetry unavailable: {deepErr}
          </div>
        )}

        {deep && (
          <div className="space-y-3 min-w-0">
            {!deep.available && (
              <div className="px-3 py-2 rounded-lg border border-slate-300 dark:border-slate-700 bg-slate-50 dark:bg-slate-900/60 text-xs text-slate-600 dark:text-slate-300 break-words">
                Linux <span className="font-mono">/proc</span> deep telemetry is unavailable on this host (<span className="font-mono">available: false</span>). No synthetic kernel counters are shown.
              </div>
            )}

            <div className="grid grid-cols-1 xl:grid-cols-12 gap-4 min-w-0">
              <div className="xl:col-span-5 rounded-xl border border-slate-200 dark:border-slate-800 bg-slate-50/60 dark:bg-[#0B1016] p-3.5 space-y-2.5 min-w-0">
                <div className="flex flex-wrap items-center justify-between gap-2 text-xs font-semibold text-slate-800 dark:text-slate-200">
                  <span>Per-Core CPU Breakdown</span>
                  <span className="flex flex-wrap items-center gap-2 font-mono text-[10px] font-normal text-slate-500">
                    <span className="inline-flex items-center gap-1"><span className="w-2 h-2 rounded-xs bg-indigo-500" />busy</span>
                    <span className="inline-flex items-center gap-1"><span className="w-2 h-2 rounded-xs bg-cyan-500" />sys</span>
                    <span className="inline-flex items-center gap-1"><span className="w-2 h-2 rounded-xs bg-amber-500" />iowait</span>
                  </span>
                </div>
                {deep.cores.length === 0 ? (
                  <p className="text-xs text-slate-500 dark:text-slate-400">
                    Per-core <span className="font-mono">/proc/stat</span> counters unavailable on this host.
                  </p>
                ) : (
                  <div className="space-y-2 max-h-56 overflow-y-auto pr-1">
                    {deep.cores.map((c) => {
                      const sysPct = c.total > 0 ? (c.system / c.total) * 100 : 0;
                      const iowaitPct = c.total > 0 ? (c.iowait / c.total) * 100 : 0;
                      const nonSysBusyPct = Math.max(0, c.busyPct - sysPct);
                      return (
                        <div key={c.name} className="space-y-0.5 min-w-0">
                          <div className="flex flex-wrap items-center justify-between gap-2 text-[11px] font-mono">
                            <span className="text-slate-700 dark:text-slate-300 font-semibold">{c.name}</span>
                            <span className="text-slate-500 dark:text-slate-400 tabular-nums">
                              {c.busyPct.toFixed(1)}% · sys {sysPct.toFixed(1)}% · io {iowaitPct.toFixed(1)}%
                            </span>
                          </div>
                          <div className="h-2 w-full rounded-full bg-slate-200 dark:bg-slate-800 overflow-hidden flex">
                            <div className="bg-indigo-500 h-full" style={{ width: `${Math.min(100, nonSysBusyPct)}%` }} />
                            <div className="bg-cyan-500 h-full" style={{ width: `${Math.min(100, sysPct)}%` }} />
                            <div className="bg-amber-500 h-full" style={{ width: `${Math.min(100, iowaitPct)}%` }} />
                          </div>
                        </div>
                      );
                    })}
                  </div>
                )}
              </div>

              <div className="xl:col-span-4 space-y-3 min-w-0">
                <div className="rounded-xl border border-slate-200 dark:border-slate-800 bg-slate-50/60 dark:bg-[#0B1016] p-3.5 space-y-2 min-w-0">
                  <div className="text-xs font-semibold text-slate-800 dark:text-slate-200">Kernel Memory Breakdown</div>
                  <div className="grid grid-cols-1 sm:grid-cols-2 gap-2">
                    {[
                      { label: 'Slab', val: deep.meminfo.slabKib },
                      { label: 'SReclaimable', val: deep.meminfo.sreclaimableKib },
                      { label: 'Dirty', val: deep.meminfo.dirtyKib },
                      { label: 'PageTables', val: deep.meminfo.pageTablesKib },
                      { label: 'Shmem', val: deep.meminfo.shmemKib },
                      { label: 'KernelStack', val: deep.meminfo.kernelStackKib },
                    ].map((m) => (
                      <div key={m.label} className="rounded-lg border border-slate-200 dark:border-slate-800 bg-white dark:bg-[#121922] px-2.5 py-1.5 min-w-0">
                        <div className="text-[10px] font-mono text-slate-500 dark:text-slate-400 truncate">{m.label}</div>
                        <div className="text-xs font-mono font-semibold text-slate-900 dark:text-slate-100 tabular-nums truncate">
                          {formatKib(m.val, deep.available)}
                        </div>
                      </div>
                    ))}
                  </div>
                </div>

                <div className="rounded-xl border border-slate-200 dark:border-slate-800 bg-slate-50/60 dark:bg-[#0B1016] p-3.5 space-y-2 min-w-0">
                  <div className="text-xs font-semibold text-slate-800 dark:text-slate-200">vmstat Counters</div>
                  <div className="space-y-1.5">
                    {[
                      { label: 'Context Switches (ctxt)', val: deep.vmstat.ctxt },
                      { label: 'Processes Spawned', val: deep.vmstat.processes },
                      { label: 'Page Faults (pgfault)', val: deep.vmstat.pgfault },
                    ].map((v) => (
                      <div key={v.label} className="flex items-center justify-between gap-2 text-xs font-mono min-w-0">
                        <span className="text-slate-600 dark:text-slate-400 truncate">{v.label}</span>
                        <span className="text-slate-900 dark:text-slate-100 font-semibold tabular-nums shrink-0">
                          {deep.available ? v.val.toLocaleString() : 'Unavailable'}
                        </span>
                      </div>
                    ))}
                  </div>
                </div>
              </div>

              <div className="xl:col-span-3 rounded-xl border border-slate-200 dark:border-slate-800 bg-slate-50/60 dark:bg-[#0B1016] p-3.5 space-y-3 min-w-0">
                <div className="text-xs font-semibold text-slate-800 dark:text-slate-200 flex items-center gap-1.5">
                  <Gauge className="w-3.5 h-3.5 text-cyan-600 dark:text-cyan-400" aria-hidden="true" />
                  Linux PSI Pressure
                </div>
                {!deep.psi.available || psiEntries.length === 0 ? (
                  <p className="text-xs text-slate-500 dark:text-slate-400">
                    <span className="font-mono">/proc/pressure/*</span> unavailable on this kernel.
                  </p>
                ) : (
                  <div className="space-y-3">
                    {psiEntries.map(({ label, sub }) => {
                      const avg10 = sub.some.avg10;
                      const barCls =
                        avg10 >= 25 ? 'sparkve-bar-rose' : avg10 >= 10 ? 'sparkve-bar-amber' : 'sparkve-bar-cyan';
                      return (
                        <div key={label} className="space-y-1 min-w-0">
                          <div className="flex items-center justify-between gap-2 text-xs font-semibold">
                            <span className="text-slate-800 dark:text-slate-200">{label}</span>
                            <span className="font-mono text-[10px] text-slate-500 dark:text-slate-400 tabular-nums">
                              some {avg10.toFixed(2)}%
                            </span>
                          </div>
                          <div className="h-1.5 w-full rounded-full bg-slate-200 dark:bg-slate-800 overflow-hidden">
                            <div className={`h-full ${barCls}`} style={{ width: `${Math.min(100, Math.max(0, avg10))}%` }} />
                          </div>
                          <div className="font-mono text-[10px] text-slate-500 dark:text-slate-400 flex flex-wrap gap-x-2 tabular-nums">
                            <span>10s: {sub.some.avg10.toFixed(2)}</span>
                            <span>60s: {sub.some.avg60.toFixed(2)}</span>
                            <span>300s: {sub.some.avg300.toFixed(2)}</span>
                          </div>
                          {sub.full && (
                            <div className="font-mono text-[10px] text-slate-500 dark:text-slate-500 flex flex-wrap gap-x-2 tabular-nums">
                              <span>full 10s: {sub.full.avg10.toFixed(2)}</span>
                              <span>60s: {sub.full.avg60.toFixed(2)}</span>
                            </div>
                          )}
                        </div>
                      );
                    })}
                  </div>
                )}
              </div>
            </div>
          </div>
        )}
      </section>

      {/* Dual-Plane SLA Reporting vs Isolated What-If Simulator */}
      <section className="rounded-xl border border-slate-200 dark:border-slate-800 bg-white dark:bg-[#121922] p-4 sm:p-5 space-y-4 min-w-0">
        <SectionHeader
          bordered
          title="SLA Reliability & Error Budget"
          subtitle="Live SLA measurements are strictly separated from What-If simulations. Missing probe or incident telemetry displays Insufficient Data instead of synthetic zeros."
          badge={slaTab === 'live' ? 'Live Plane' : 'Simulated Scenario'}
          tone={slaTab === 'live' ? 'info' : 'warning'}
          icon={
            slaTab === 'live' ? (
              <ShieldCheck className="w-4 h-4" aria-hidden="true" />
            ) : (
              <SlidersHorizontal className="w-4 h-4" aria-hidden="true" />
            )
          }
          actions={
            <div
              role="tablist"
              aria-label="SLA mode selector"
              onKeyDown={(e) => handleTabListKeyDown(e, ['live', 'simulator'] as const, slaTab, setSlaTab)}
              className="inline-flex rounded-lg border border-slate-200 dark:border-slate-700 overflow-hidden bg-slate-50 dark:bg-[#0B1016] p-0.5"
            >
              <button
                type="button"
                role="tab"
                id="sla-tab-live"
                aria-selected={slaTab === 'live'}
                aria-controls="sla-panel-live"
                tabIndex={slaTab === 'live' ? 0 : -1}
                onClick={() => setSlaTab('live')}
                className={`px-3 py-1.5 text-xs font-semibold rounded-md whitespace-nowrap cursor-pointer ${
                  slaTab === 'live'
                    ? 'bg-cyan-700 text-white'
                    : 'text-slate-700 dark:text-slate-300 hover:bg-slate-200/70 dark:hover:bg-slate-800'
                }`}
              >
                Live SLA Report
              </button>
              <button
                type="button"
                role="tab"
                id="sla-tab-simulator"
                aria-selected={slaTab === 'simulator'}
                aria-controls="sla-panel-simulator"
                tabIndex={slaTab === 'simulator' ? 0 : -1}
                onClick={() => setSlaTab('simulator')}
                className={`px-3 py-1.5 text-xs font-semibold rounded-md whitespace-nowrap cursor-pointer ${
                  slaTab === 'simulator'
                    ? 'bg-amber-600 text-white'
                    : 'text-slate-700 dark:text-slate-300 hover:bg-slate-200/70 dark:hover:bg-slate-800'
                }`}
              >
                What-If Simulator
              </button>
            </div>
          }
        />

        {slaTab === 'live' && (
          <div role="tabpanel" id="sla-panel-live" aria-labelledby="sla-tab-live" className="space-y-4 min-w-0">
            <div className="flex flex-wrap items-center justify-between gap-3">
              <div className="flex flex-wrap items-center gap-2 text-xs text-slate-600 dark:text-slate-400">
                <label htmlFor="live-sla-target" className="font-semibold text-slate-800 dark:text-slate-200">
                  Target SLO
                </label>
                <select
                  id="live-sla-target"
                  value={targetSloPct}
                  onChange={(e) => setTargetSloPct(Number(e.target.value))}
                  className="px-2.5 py-1 text-xs font-mono rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016] text-slate-900 dark:text-slate-100"
                >
                  <option value={99.9}>99.9% (43.2m / 30d)</option>
                  <option value={99.95}>99.95% (21.6m / 30d)</option>
                  <option value={99.99}>99.99% (4.32m / 30d)</option>
                </select>
              </div>
              <button
                type="button"
                onClick={() => void loadLiveSla()}
                disabled={liveSlaLoading}
                className="inline-flex items-center gap-1.5 px-3 py-1.5 text-xs font-medium rounded-lg border border-slate-300 dark:border-slate-700 text-slate-800 dark:text-slate-200 hover:bg-slate-100 dark:hover:bg-slate-800 disabled:opacity-50 cursor-pointer"
              >
                <RefreshCw className={`w-3.5 h-3.5 ${liveSlaLoading ? 'motion-safe:animate-spin' : ''}`} aria-hidden="true" />
                Refresh Live SLA
              </button>
            </div>

            {liveSlaErr && (
              <div
                role="alert"
                className="px-3 py-2.5 rounded-lg border border-amber-300 dark:border-amber-700 bg-amber-50/70 dark:bg-amber-950/30 text-xs text-amber-900 dark:text-amber-200 break-words"
              >
                Live SLA summary unavailable: {liveSlaErr}
              </div>
            )}

            {/* Dual-Plane Cards: Control Plane vs Data Plane */}
            <div className="grid grid-cols-1 md:grid-cols-2 gap-3 min-w-0">
              <MetricCard
                label="Control Plane"
                value={hasControlPlane === null ? null : hasControlPlane ? 'Healthy' : 'Unavailable'}
                emptyText="Insufficient Data"
                badge={hasControlPlane === null ? 'No Probe Feed' : hasControlPlane ? 'Online' : 'Offline'}
                tone={hasControlPlane === null ? 'neutral' : hasControlPlane ? 'success' : 'danger'}
                subtext={
                  liveSla?.controlPlaneSummary ??
                  'API, scheduler, and quorum probe telemetry not yet emitted by the backend SLA endpoint.'
                }
              />
              <MetricCard
                label="Data Plane"
                value={hasDataPlane === null ? null : hasDataPlane ? 'Healthy' : 'Unavailable'}
                emptyText="Insufficient Data"
                badge={hasDataPlane === null ? 'No Probe Feed' : hasDataPlane ? 'Online' : 'Offline'}
                tone={hasDataPlane === null ? 'neutral' : hasDataPlane ? 'success' : 'danger'}
                subtext={
                  liveSla?.dataPlaneSummary ??
                  'Guest I/O, bridge forwarding, and storage path probe telemetry not yet emitted by the backend SLA endpoint.'
                }
              />
            </div>

            {/* Raw vs SLA-Adjusted Uptime Slots */}
            <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-4 gap-3 min-w-0">
              <MetricCard
                label="Raw Uptime"
                value={hasLiveRawSla ? formatFiniteOrInsufficient(liveSla?.rawUptimePct, '%', 3) : null}
                emptyText="Insufficient Data"
                badge="Unadjusted"
                tone={hasLiveRawSla ? 'info' : 'neutral'}
                subtext={
                  hasProbeData
                    ? `${liveSla?.probeSampleCount?.toLocaleString()} observed probe samples`
                    : 'No continuous probe samples returned by backend.'
                }
              />
              <MetricCard
                label="SLA-Adjusted Uptime"
                value={hasLiveAdjustedSla ? formatFiniteOrInsufficient(liveSla?.slaAdjustedUptimePct, '%', 3) : null}
                emptyText="Insufficient Data"
                badge="Policy-Adjusted"
                tone={hasLiveAdjustedSla ? 'success' : 'neutral'}
                subtext={
                  hasProbeData
                    ? 'Excludes approved maintenance windows.'
                    : 'Requires probe samples and maintenance-window feed.'
                }
              />
              <MetricCard
                label="Monthly Error Budget"
                value={
                  liveSla && Number.isFinite(liveSla.errorBudgetMin)
                    ? `${liveSla.errorBudgetMin.toFixed(2)} min`
                    : null
                }
                emptyText="—"
                badge={`${targetSloPct}% Target`}
                tone="accent"
                subtext={
                  hasProbeData
                    ? `${liveSla?.consumedMin.toFixed(2)} min consumed · ${liveSla?.remainingPct.toFixed(2)}% left`
                    : 'Derived from target SLO; live consumption awaiting probe stream.'
                }
              />
              <MetricCard
                label="Incident MTTD / MTTR"
                value={
                  hasIncidentData &&
                  typeof liveSla?.mttdMin === 'number' &&
                  typeof liveSla?.mttrMin === 'number'
                    ? `${liveSla.mttdMin.toFixed(1)}m / ${liveSla.mttrMin.toFixed(1)}m`
                    : null
                }
                emptyText="—"
                badge={hasIncidentData ? `${liveSla?.incidentCount} Incidents` : 'Insufficient Data'}
                tone={hasIncidentData ? 'warning' : 'neutral'}
                subtext={
                  hasIncidentData
                    ? 'Observed mean detect and resolution durations.'
                    : 'No incident records returned by backend.'
                }
              />
            </div>

            {!hasProbeData && (
              <div className="flex items-start gap-2.5 rounded-lg border border-slate-200 dark:border-slate-700 bg-slate-50/80 dark:bg-[#0B1016] px-3.5 py-2.5 text-xs text-slate-700 dark:text-slate-300">
                <Info className="w-4 h-4 text-cyan-700 dark:text-cyan-400 mt-0.5 shrink-0" aria-hidden="true" />
                <p className="break-words">
                  Live probe uptime, burn rates, and latency percentiles are currently reported as{' '}
                  <span className="font-semibold">Insufficient Data</span> because{' '}
                  <span className="font-mono">POST /api/observability/sla/summary</span> only receives an on-demand
                  calculation request today. Use the <span className="font-semibold">What-If Simulator</span> tab to
                  model hypothetical downtime and burn-rate scenarios without mixing them into live reporting.
                </p>
              </div>
            )}

            <div className="grid grid-cols-2 sm:grid-cols-5 gap-2.5 min-w-0">
              <div className={`rounded-lg border px-3 py-2 min-w-0 ${burnRateClass(hasProbeData ? liveSla?.burnRate1h ?? null : null)}`}>
                <div className="text-[10px] font-mono uppercase opacity-80">1h Burn</div>
                <div className="text-sm font-mono font-bold tabular-nums">
                  {hasProbeData && typeof liveSla?.burnRate1h === 'number' ? `${liveSla.burnRate1h.toFixed(2)}x` : '—'}
                </div>
              </div>
              <div className={`rounded-lg border px-3 py-2 min-w-0 ${burnRateClass(hasProbeData ? liveSla?.burnRate6h ?? null : null)}`}>
                <div className="text-[10px] font-mono uppercase opacity-80">6h Burn</div>
                <div className="text-sm font-mono font-bold tabular-nums">
                  {hasProbeData && typeof liveSla?.burnRate6h === 'number' ? `${liveSla.burnRate6h.toFixed(2)}x` : '—'}
                </div>
              </div>
              <div className="rounded-lg border border-slate-200 dark:border-slate-800 bg-slate-50/70 dark:bg-[#0B1016] px-3 py-2 min-w-0">
                <div className="text-[10px] font-mono uppercase text-slate-500 dark:text-slate-400">p50 Latency</div>
                <div className="text-sm font-mono font-bold tabular-nums text-slate-700 dark:text-slate-200">
                  {hasProbeData && typeof liveSla?.p50Ms === 'number' ? `${liveSla.p50Ms.toFixed(1)}ms` : '—'}
                </div>
              </div>
              <div className="rounded-lg border border-slate-200 dark:border-slate-800 bg-slate-50/70 dark:bg-[#0B1016] px-3 py-2 min-w-0">
                <div className="text-[10px] font-mono uppercase text-slate-500 dark:text-slate-400">p95 Latency</div>
                <div className="text-sm font-mono font-bold tabular-nums text-slate-700 dark:text-slate-200">
                  {hasProbeData && typeof liveSla?.p95Ms === 'number' ? `${liveSla.p95Ms.toFixed(1)}ms` : '—'}
                </div>
              </div>
              <div className="rounded-lg border border-slate-200 dark:border-slate-800 bg-slate-50/70 dark:bg-[#0B1016] px-3 py-2 min-w-0">
                <div className="text-[10px] font-mono uppercase text-slate-500 dark:text-slate-400">p99 Latency</div>
                <div className="text-sm font-mono font-bold tabular-nums text-slate-700 dark:text-slate-200">
                  {hasProbeData && typeof liveSla?.p99Ms === 'number' ? `${liveSla.p99Ms.toFixed(1)}ms` : '—'}
                </div>
              </div>
            </div>
          </div>
        )}

        {slaTab === 'simulator' && (
          <div role="tabpanel" id="sla-panel-simulator" aria-labelledby="sla-tab-simulator" className="space-y-4 min-w-0">
            <div className="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-amber-300/80 dark:border-amber-500/35 bg-amber-50/80 dark:bg-amber-950/25 px-3.5 py-2 text-xs text-amber-900 dark:text-amber-200">
              <span>
                <span className="font-semibold">What-If Simulator:</span> values below are operator-entered inputs sent to{' '}
                <span className="font-mono">POST /api/observability/sla/summary</span> and do not represent live cluster telemetry.
              </span>
              <div className="flex flex-wrap items-center gap-1.5 shrink-0">
                {simHasRun && simResult && (
                  <span
                    className={`px-2 py-0.5 rounded-md border text-[10px] font-mono font-bold uppercase ${severityBadgeClass(simResult.alertSeverity)}`}
                  >
                    {simResult.alertSeverity}
                  </span>
                )}
                {simHasRun && simResult?.suppressedMaintenance && (
                  <span className="px-2 py-0.5 rounded-md text-[10px] font-mono font-bold uppercase bg-violet-500/15 text-violet-800 dark:text-violet-200 border border-violet-500/35">
                    Maintenance Suppressed
                  </span>
                )}
              </div>
            </div>

            <form onSubmit={handleSimulatorSubmit} className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-6 gap-3 items-end min-w-0">
              <div className="min-w-0">
                <label htmlFor="sla-target" className="block text-[11px] font-semibold uppercase text-slate-600 dark:text-slate-400 mb-1">
                  Target SLO
                </label>
                <select
                  id="sla-target"
                  value={targetSloPct}
                  onChange={(e) => setTargetSloPct(Number(e.target.value))}
                  className="w-full min-w-0 px-2.5 py-1.5 text-xs font-mono rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016] text-slate-900 dark:text-slate-100"
                >
                  <option value={99.9}>99.9% (43.2m / 30d)</option>
                  <option value={99.95}>99.95% (21.6m / 30d)</option>
                  <option value={99.99}>99.99% (4.32m / 30d)</option>
                </select>
              </div>

              <div className="min-w-0">
                <label htmlFor="sla-probe-down" className="block text-[11px] font-semibold uppercase text-slate-600 dark:text-slate-400 mb-1">
                  Probe Down (Min)
                </label>
                <input
                  id="sla-probe-down"
                  type="number"
                  min={0}
                  step="0.1"
                  value={probeDowntimeMin}
                  onChange={(e) => setProbeDowntimeMin(Number(e.target.value))}
                  className="w-full min-w-0 px-2.5 py-1.5 text-xs font-mono rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016] text-slate-900 dark:text-slate-100"
                />
              </div>

              <div className="min-w-0">
                <label htmlFor="sla-inc-down" className="block text-[11px] font-semibold uppercase text-slate-600 dark:text-slate-400 mb-1">
                  Incident Down (Min)
                </label>
                <input
                  id="sla-inc-down"
                  type="number"
                  min={0}
                  step="0.1"
                  value={incidentDowntimeMin}
                  onChange={(e) => setIncidentDowntimeMin(Number(e.target.value))}
                  className="w-full min-w-0 px-2.5 py-1.5 text-xs font-mono rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016] text-slate-900 dark:text-slate-100"
                />
              </div>

              <div className="min-w-0">
                <label htmlFor="sla-err-1h" className="block text-[11px] font-semibold uppercase text-slate-600 dark:text-slate-400 mb-1">
                  1h Error Rate (%)
                </label>
                <input
                  id="sla-err-1h"
                  type="number"
                  min={0}
                  step="0.01"
                  value={errorRate1hPct}
                  onChange={(e) => setErrorRate1hPct(Number(e.target.value))}
                  className="w-full min-w-0 px-2.5 py-1.5 text-xs font-mono rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016] text-slate-900 dark:text-slate-100"
                />
              </div>

              <div className="min-w-0">
                <label htmlFor="sla-err-6h" className="block text-[11px] font-semibold uppercase text-slate-600 dark:text-slate-400 mb-1">
                  6h Error Rate (%)
                </label>
                <input
                  id="sla-err-6h"
                  type="number"
                  min={0}
                  step="0.01"
                  value={errorRate6hPct}
                  onChange={(e) => setErrorRate6hPct(Number(e.target.value))}
                  className="w-full min-w-0 px-2.5 py-1.5 text-xs font-mono rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016] text-slate-900 dark:text-slate-100"
                />
              </div>

              <button
                type="submit"
                disabled={simLoading}
                className="w-full px-3 py-1.5 text-xs font-semibold rounded-lg bg-amber-600 hover:bg-amber-700 text-white disabled:opacity-50 cursor-pointer"
              >
                {simLoading ? 'Simulating…' : 'Run Simulation'}
              </button>

              <div className="min-w-0">
                <label htmlFor="sla-mttd" className="block text-[11px] font-semibold uppercase text-slate-600 dark:text-slate-400 mb-1">
                  Ack Lag (MTTD m)
                </label>
                <input
                  id="sla-mttd"
                  type="number"
                  min={0}
                  step="0.5"
                  value={mttdInputMin}
                  onChange={(e) => setMttdInputMin(Number(e.target.value))}
                  className="w-full min-w-0 px-2.5 py-1.5 text-xs font-mono rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016] text-slate-900 dark:text-slate-100"
                />
              </div>

              <div className="min-w-0">
                <label htmlFor="sla-mttr" className="block text-[11px] font-semibold uppercase text-slate-600 dark:text-slate-400 mb-1">
                  Resolve (MTTR m)
                </label>
                <input
                  id="sla-mttr"
                  type="number"
                  min={0}
                  step="0.5"
                  value={mttrInputMin}
                  onChange={(e) => setMttrInputMin(Number(e.target.value))}
                  className="w-full min-w-0 px-2.5 py-1.5 text-xs font-mono rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016] text-slate-900 dark:text-slate-100"
                />
              </div>

              <div className="sm:col-span-2 lg:col-span-2 min-w-0">
                <label htmlFor="sla-latencies" className="block text-[11px] font-semibold uppercase text-slate-600 dark:text-slate-400 mb-1">
                  Sample Latencies (ms, comma-separated)
                </label>
                <input
                  id="sla-latencies"
                  type="text"
                  value={latencySamplesText}
                  onChange={(e) => setLatencySamplesText(e.target.value)}
                  placeholder="e.g. 12, 18, 22, 45, 110"
                  className="w-full min-w-0 px-2.5 py-1.5 text-xs font-mono rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-[#0B1016] text-slate-900 dark:text-slate-100"
                />
              </div>

              <label className="sm:col-span-2 lg:col-span-2 flex items-center gap-2 text-xs text-slate-700 dark:text-slate-300 cursor-pointer pb-1.5">
                <input
                  type="checkbox"
                  checked={maintenanceActive}
                  onChange={(e) => setMaintenanceActive(e.target.checked)}
                  className="rounded border-slate-300 dark:border-slate-700 text-amber-600"
                />
                Suppress alerts during planned maintenance
              </label>
            </form>

            {simErr && (
              <div
                role="alert"
                className="px-3 py-2.5 rounded-lg border border-amber-300 dark:border-amber-700 bg-amber-50/70 dark:bg-amber-950/30 text-xs text-amber-900 dark:text-amber-200 break-words"
              >
                SLA simulator unavailable: {simErr}
              </div>
            )}

            {!simHasRun && !simErr && (
              <div className="rounded-lg border border-dashed border-slate-300 dark:border-slate-700 px-4 py-3 text-xs text-slate-600 dark:text-slate-400">
                Adjust the scenario inputs above and click <span className="font-semibold">Run Simulation</span> to calculate modeled error budget consumption, burn rates, and percentiles.
              </div>
            )}

            {simHasRun && simResult && (
              <div className="space-y-4 min-w-0">
                <div className="rounded-xl border border-slate-200 dark:border-slate-800 bg-slate-50/70 dark:bg-[#0B1016] p-3.5 space-y-2 min-w-0">
                  <div className="flex flex-wrap items-center justify-between gap-2 text-xs">
                    <span className="font-semibold text-slate-800 dark:text-slate-200">
                      Simulated Error Budget Remaining ({simResult.targetSloPct}% monthly SLO)
                    </span>
                    <span className="font-mono font-bold tabular-nums text-slate-900 dark:text-white">
                      {simResult.remainingPct.toFixed(2)}%
                      <span className="font-normal text-slate-500 dark:text-slate-400">
                        {' '}
                        ({simResult.consumedMin.toFixed(2)} / {simResult.errorBudgetMin.toFixed(2)} min used)
                      </span>
                    </span>
                  </div>
                  <div className="h-3 w-full rounded-full bg-slate-200 dark:bg-slate-800 overflow-hidden">
                    <div
                      className={`h-full transition-all ${simBudgetBarClass}`}
                      style={{ width: `${Math.min(100, Math.max(0, simResult.remainingPct))}%` }}
                    />
                  </div>
                </div>

                <div className="grid grid-cols-2 sm:grid-cols-3 lg:grid-cols-7 gap-2.5 min-w-0">
                  <div className={`rounded-xl border px-3 py-2.5 min-w-0 ${burnRateClass(simResult.burnRate1h)}`}>
                    <div className="text-[10px] font-mono uppercase opacity-80">1h Burn</div>
                    <div className="text-sm font-mono font-bold tabular-nums">{simResult.burnRate1h.toFixed(2)}x</div>
                  </div>
                  <div className={`rounded-xl border px-3 py-2.5 min-w-0 ${burnRateClass(simResult.burnRate6h)}`}>
                    <div className="text-[10px] font-mono uppercase opacity-80">6h Burn</div>
                    <div className="text-sm font-mono font-bold tabular-nums">{simResult.burnRate6h.toFixed(2)}x</div>
                  </div>
                  <div className="rounded-xl border border-indigo-200 dark:border-indigo-500/25 bg-indigo-50/40 dark:bg-indigo-950/20 px-3 py-2.5 min-w-0">
                    <div className="text-[10px] font-mono uppercase text-slate-500 dark:text-slate-400">MTTD</div>
                    <div className="text-sm font-mono font-bold tabular-nums text-indigo-800 dark:text-indigo-200">
                      {typeof simResult.mttdMin === 'number' ? `${simResult.mttdMin.toFixed(1)}m` : '—'}
                    </div>
                  </div>
                  <div className="rounded-xl border border-cyan-200 dark:border-cyan-500/25 bg-cyan-50/40 dark:bg-cyan-950/20 px-3 py-2.5 min-w-0">
                    <div className="text-[10px] font-mono uppercase text-slate-500 dark:text-slate-400">MTTR</div>
                    <div className="text-sm font-mono font-bold tabular-nums text-cyan-800 dark:text-cyan-200">
                      {typeof simResult.mttrMin === 'number' ? `${simResult.mttrMin.toFixed(1)}m` : '—'}
                    </div>
                  </div>
                  <div className="rounded-xl border border-emerald-200 dark:border-emerald-500/25 bg-emerald-50/40 dark:bg-emerald-950/20 px-3 py-2.5 min-w-0">
                    <div className="text-[10px] font-mono uppercase text-slate-500 dark:text-slate-400">p50</div>
                    <div className="text-sm font-mono font-bold tabular-nums text-emerald-800 dark:text-emerald-200">
                      {simHasLatencies ? `${simResult.p50Ms.toFixed(1)}ms` : '—'}
                    </div>
                  </div>
                  <div className="rounded-xl border border-amber-200 dark:border-amber-500/25 bg-amber-50/40 dark:bg-amber-950/20 px-3 py-2.5 min-w-0">
                    <div className="text-[10px] font-mono uppercase text-slate-500 dark:text-slate-400">p95</div>
                    <div className="text-sm font-mono font-bold tabular-nums text-amber-800 dark:text-amber-200">
                      {simHasLatencies ? `${simResult.p95Ms.toFixed(1)}ms` : '—'}
                    </div>
                  </div>
                  <div className="rounded-xl border border-rose-200 dark:border-rose-500/25 bg-rose-50/40 dark:bg-rose-950/20 px-3 py-2.5 min-w-0">
                    <div className="text-[10px] font-mono uppercase text-slate-500 dark:text-slate-400">p99</div>
                    <div className="text-sm font-mono font-bold tabular-nums text-rose-800 dark:text-rose-200">
                      {simHasLatencies ? `${simResult.p99Ms.toFixed(1)}ms` : '—'}
                    </div>
                  </div>
                </div>
              </div>
            )}
          </div>
        )}

        {/* Perceptual log1p Heatmap Intensity Bars */}
        <div className="rounded-xl border border-slate-200 dark:border-slate-800 bg-slate-50/70 dark:bg-[#0B1016] p-3.5 space-y-2 min-w-0">
          <div className="flex flex-wrap items-center justify-between gap-2 text-xs">
            <span className="font-semibold text-slate-800 dark:text-slate-200">{heatmapBars.label}</span>
            <span className="font-mono text-[10px] text-slate-500 dark:text-slate-400">
              scale: log1p(x) / log1p(max)
            </span>
          </div>
          {heatmapBars.ratios.length === 0 ? (
            <p className="text-xs text-slate-500 dark:text-slate-400">Insufficient Data — no samples available yet.</p>
          ) : (
            <div className="grid grid-cols-6 sm:grid-cols-12 lg:grid-cols-24 gap-1 items-end">
              {heatmapBars.ratios.map((ratio, idx) => {
                const clamped = Math.max(0, Math.min(1, ratio));
                const pct = Math.max(8, Math.round(clamped * 100));
                const toneClass =
                  clamped >= 0.8
                    ? 'bg-gradient-to-t from-rose-600 to-amber-400'
                    : clamped >= 0.55
                      ? 'bg-gradient-to-t from-amber-500 to-yellow-300'
                      : clamped >= 0.3
                        ? 'bg-gradient-to-t from-cyan-600 to-sky-400'
                        : 'bg-gradient-to-t from-indigo-600 to-blue-400';
                const rawVal = heatmapBars.rawValues[idx] ?? 0;
                return (
                  <div
                    key={idx}
                    className="h-10 flex items-end"
                    title={`Bucket #${idx + 1}: ${rawVal}% CPU (log1p=${clamped.toFixed(3)})`}
                  >
                    <div
                      className={`w-full rounded-t-sm ${toneClass}`}
                      style={{ height: `${pct}%`, opacity: 0.4 + clamped * 0.6 }}
                    />
                  </div>
                );
              })}
            </div>
          )}
        </div>
      </section>

      <div className="grid grid-cols-1 lg:grid-cols-2 gap-5 min-w-0">
        <section className="bg-white dark:bg-[#121922] border border-slate-200 dark:border-slate-800 rounded-xl p-5 flex flex-col justify-center min-w-0">
          <h2 className="text-sm font-semibold text-slate-900 dark:text-slate-100 mb-2">Storage IOPS & Block Latency</h2>
          {hasBlockTelemetry ? (
            <p className="text-xs text-slate-600 dark:text-slate-400">Live block telemetry available.</p>
          ) : (
            <div className="flex items-start gap-2.5 text-xs text-slate-600 dark:text-slate-400">
              <Info className="w-4 h-4 text-amber-600 dark:text-amber-400 mt-0.5 shrink-0" aria-hidden="true" />
              <p className="break-words">
                <span className="font-semibold text-slate-800 dark:text-slate-200">Unavailable on this host.</span> No hypervisor block driver (<span className="font-mono">io_uring</span> / QEMU / <span className="font-mono">rbd</span>) or hardware diskstat counters are exposed. SparkVE-HyperVisor will not render fabricated IOPS or latency curves.
              </p>
            </div>
          )}
        </section>

        <section className="bg-white dark:bg-[#121922] border border-slate-200 dark:border-slate-800 rounded-xl p-5 flex flex-col justify-center min-w-0">
          <h2 className="text-sm font-semibold text-slate-900 dark:text-slate-100 mb-2">Prometheus & CPU Ready Time</h2>
          {hasCpuReady ? (
            <p className="text-xs text-slate-600 dark:text-slate-400">Live vCPU scheduler telemetry available.</p>
          ) : (
            <div className="flex items-start gap-2.5 text-xs text-slate-600 dark:text-slate-400">
              <Info className="w-4 h-4 text-cyan-600 dark:text-cyan-400 mt-0.5 shrink-0" aria-hidden="true" />
              <p className="break-words">
                <span className="font-semibold text-slate-800 dark:text-slate-200">Prometheus exporter active at </span>
                <span className="font-mono">GET /api/metrics</span> (Bearer <span className="font-mono">cluster:read</span>). vCPU ready time requires active KVM guest scheduling counters; samples persist in-process across <span className="font-mono">1h/24h/7d/30d</span> rings since daemon start.
              </p>
            </div>
          )}
        </section>
      </div>
    </div>
  );
}
