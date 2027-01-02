import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import {
  Area,
  AreaChart,
  CartesianGrid,
  ResponsiveContainer,
  Tooltip,
  XAxis,
  YAxis,
} from 'recharts';
import { Activity, Database, HardDrive, RefreshCw, Server, ShieldCheck, Wrench } from 'lucide-react';
import {
  OPS_WINDOWS,
  type AvailabilityState,
  type OpsTelemetryResponse,
  type OpsWindow,
} from '../../../utils/ops-analytics/contract';
import {
  fetchClusterTelemetry,
  groupClusterSeries,
  parseClusterTelemetrySummary,
  type ClusterMetricBundle,
} from '../../../utils/ops-analytics/cluster';
import { WCAG_SERIES_DASH_PATTERNS, downsampleLttb } from '../../../utils/lttb';
import { MetricCard, type MetricTone } from '../../ui/MetricCard';
import { SectionHeader, type SectionHeaderTone } from '../../ui/SectionHeader';

export interface ClusterTelemetryTabProps {
  token?: string | null;
  dark?: boolean;
  defaultWindow?: OpsWindow;
  pollIntervalMs?: number;
  localOnly?: boolean;
  baseUrl?: string;
}

const CHART_LTTB_THRESHOLD = 180;
const DEFAULT_POLL_INTERVAL_MS = 30_000;
const SERIES_COLORS = ['#4f46e5', '#0891b2', '#059669', '#7c3aed', '#d97706'] as const;

const AVAILABILITY_BADGE: Record<AvailabilityState, { label: string; tone: SectionHeaderTone }> = {
  available: { label: 'Live', tone: 'success' },
  degraded: { label: 'Degraded', tone: 'warning' },
  unavailable: { label: 'Runtime Unavailable (Optional)', tone: 'warning' },
  standalone_na: { label: 'Standalone N/A', tone: 'neutral' },
};

interface ChartPoint {
  ts: number;
  time: string;
  value: number;
}

function formatBucketTime(ts: number, windowKey: OpsWindow): string {
  const date = new Date(ts);
  if (windowKey === '1h' || windowKey === '24h') {
    return date.toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' });
  }
  return date.toLocaleDateString([], { month: 'short', day: 'numeric' });
}

function formatStat(val: number | null, unit: string): string {
  if (val === null || !Number.isFinite(val)) return '—';
  const decimals = Math.abs(val) >= 100 ? 1 : 2;
  const formatted = Number.isInteger(val) ? String(val) : val.toFixed(decimals);
  return unit ? `${formatted}${unit === '%' ? '%' : ` ${unit}`}` : formatted;
}

function formatMetricTitle(metric: string): string {
  return metric
    .replace(/[_-]+/g, ' ')
    .replace(/\b\w/g, (char) => char.toUpperCase());
}

function computeRatioPct(used: number | null | undefined, total: number | null | undefined): number | null {
  if (typeof used !== 'number' || typeof total !== 'number' || total <= 0) return null;
  if (!Number.isFinite(used) || !Number.isFinite(total)) return null;
  return Number(((used / total) * 100).toFixed(1));
}

function ClusterMetricChartCard({
  bundle,
  index,
  windowKey,
  gridColor,
  axisColor,
  tooltipBg,
  tooltipBorder,
}: {
  bundle: ClusterMetricBundle;
  index: number;
  windowKey: OpsWindow;
  gridColor: string;
  axisColor: string;
  tooltipBg: string;
  tooltipBorder: string;
}) {
  const chartData = useMemo<ChartPoint[]>(() => {
    const finite: ChartPoint[] = [];
    for (const point of bundle.points) {
      if (point.value === null || !Number.isFinite(point.value)) continue;
      finite.push({
        ts: point.ts,
        time: formatBucketTime(point.ts, windowKey),
        value: point.value,
      });
    }
    return downsampleLttb(finite, CHART_LTTB_THRESHOLD);
  }, [bundle.points, windowKey]);

  const color = SERIES_COLORS[index % SERIES_COLORS.length];
  const dashPattern = WCAG_SERIES_DASH_PATTERNS[index % WCAG_SERIES_DASH_PATTERNS.length];
  const isPercent = bundle.unit === '%';

  return (
    <section className="rounded-xl border border-slate-200 dark:border-slate-800 bg-white dark:bg-[#121922] p-4 sm:p-5 min-w-0 space-y-3">
      <div className="space-y-1.5 min-w-0">
        <div className="flex flex-wrap items-center justify-between gap-2 min-w-0">
          <h3 className="text-sm font-semibold text-slate-900 dark:text-slate-100 truncate">
            {formatMetricTitle(bundle.metric)}
          </h3>
          <span className="text-[10px] font-mono text-slate-500 dark:text-slate-400 whitespace-nowrap">
            LTTB {chartData.length}/{bundle.stats.observedCount} pts
            {bundle.stats.nullCount > 0 ? ` · ${bundle.stats.nullCount} null` : ''}
            {dashPattern ? ` · dash ${dashPattern}` : ' · solid'}
          </span>
        </div>
        <div className="flex flex-wrap items-center gap-x-4 gap-y-1 pt-1 border-t border-slate-100 dark:border-slate-800/80 text-[11px] font-mono tabular-nums text-slate-600 dark:text-slate-300">
          <span>Cur {formatStat(bundle.stats.current, bundle.unit)}</span>
          <span>Avg {formatStat(bundle.stats.avg, bundle.unit)}</span>
          <span>P95 {formatStat(bundle.stats.p95, bundle.unit)}</span>
          <span>Max {formatStat(bundle.stats.max, bundle.unit)}</span>
          <span>Min {formatStat(bundle.stats.min, bundle.unit)}</span>
        </div>
      </div>

      <div className="h-[240px] min-h-[240px] w-full min-w-0">
        {chartData.length === 0 ? (
          <div
            role="status"
            className="h-full flex items-center justify-center rounded-lg border border-dashed border-slate-300 dark:border-slate-700 px-4 text-center text-xs text-slate-500 dark:text-slate-400"
          >
            No finite observations recorded for {bundle.metric} ({bundle.stats.nullCount} null samples).
          </div>
        ) : (
          <ResponsiveContainer width="100%" height="100%">
            <AreaChart data={chartData} margin={{ top: 4, right: 28, left: -8, bottom: 0 }}>
              <CartesianGrid strokeDasharray="3 3" stroke={gridColor} vertical={false} />
              <XAxis
                dataKey="time"
                stroke={axisColor}
                minTickGap={24}
                tick={{ fontSize: 11, fontFamily: 'JetBrains Mono' }}
              />
              <YAxis
                domain={isPercent ? [0, 100] : ['auto', 'auto']}
                stroke={axisColor}
                tick={{ fontSize: 11, fontFamily: 'JetBrains Mono' }}
                unit={isPercent ? '%' : undefined}
              />
              <Tooltip
                contentStyle={{
                  backgroundColor: tooltipBg,
                  borderColor: tooltipBorder,
                  borderRadius: '8px',
                  fontSize: '12px',
                  fontFamily: 'JetBrains Mono',
                }}
              />
              <Area
                type="monotone"
                dataKey="value"
                name={bundle.unit ? `${bundle.metric} (${bundle.unit})` : bundle.metric}
                stroke={color}
                strokeDasharray={dashPattern}
                fill={color}
                fillOpacity={0.14}
                strokeWidth={2}
                connectNulls={false}
                isAnimationActive={false}
              />
            </AreaChart>
          </ResponsiveContainer>
        )}
      </div>
    </section>
  );
}

export function ClusterTelemetryTab({
  token,
  dark = false,
  defaultWindow = '1h',
  pollIntervalMs = DEFAULT_POLL_INTERVAL_MS,
  localOnly,
  baseUrl,
}: ClusterTelemetryTabProps) {
  const [windowKey, setWindowKey] = useState<OpsWindow>(defaultWindow);
  const [telemetry, setTelemetry] = useState<OpsTelemetryResponse | null>(null);
  const [loading, setLoading] = useState<boolean>(true);
  const [refreshError, setRefreshError] = useState<string>('');
  const activeControllerRef = useRef<AbortController | null>(null);
  const mountedRef = useRef<boolean>(true);

  const loadTelemetry = useCallback(async () => {
    activeControllerRef.current?.abort();
    const controller = new AbortController();
    activeControllerRef.current = controller;

    setLoading(true);
    setRefreshError('');
    try {
      const response = await fetchClusterTelemetry(windowKey, {
        signal: controller.signal,
        token,
        localOnly,
        baseUrl,
      });
      if (!controller.signal.aborted && mountedRef.current) {
        setTelemetry(response);
      }
    } catch (err) {
      if (controller.signal.aborted || (err instanceof Error && err.name === 'AbortError')) {
        return;
      }
      if (mountedRef.current) {
        setRefreshError(err instanceof Error ? err.message : 'Unable to load cluster telemetry.');
      }
    } finally {
      if (!controller.signal.aborted && mountedRef.current) {
        setLoading(false);
      }
    }
  }, [windowKey, token, localOnly, baseUrl]);

  useEffect(() => {
    mountedRef.current = true;
    let timerId: number | null = null;

    const clearTimer = () => {
      if (timerId !== null) {
        window.clearInterval(timerId);
        timerId = null;
      }
    };

    const startPolling = () => {
      clearTimer();
      if (pollIntervalMs > 0 && !document.hidden) {
        timerId = window.setInterval(() => {
          if (!document.hidden) {
            void loadTelemetry();
          }
        }, pollIntervalMs);
      }
    };

    const handleVisibilityChange = () => {
      if (document.hidden || document.visibilityState === 'hidden') {
        clearTimer();
        activeControllerRef.current?.abort();
      } else {
        void loadTelemetry();
        startPolling();
      }
    };

    document.addEventListener('visibilitychange', handleVisibilityChange);
    if (!document.hidden) {
      void loadTelemetry();
      startPolling();
    } else {
      setLoading(false);
    }

    return () => {
      mountedRef.current = false;
      clearTimer();
      activeControllerRef.current?.abort();
      document.removeEventListener('visibilitychange', handleVisibilityChange);
    };
  }, [loadTelemetry, pollIntervalMs]);

  const availability: AvailabilityState = telemetry?.availability ?? 'unavailable';
  const badgeMeta = AVAILABILITY_BADGE[availability];
  const isOperational = availability === 'available' || availability === 'degraded';
  const emptyText = availability === 'standalone_na' ? 'N/A' : '—';

  const summary = useMemo(
    () => (isOperational ? parseClusterTelemetrySummary(telemetry?.summary) : {}),
    [isOperational, telemetry?.summary],
  );

  const bundles = useMemo(
    () => (isOperational && telemetry ? groupClusterSeries(telemetry.series) : []),
    [isOperational, telemetry],
  );

  const nodesOnlineValue =
    typeof summary.onlineNodeCount === 'number' && typeof summary.nodeCount === 'number'
      ? `${summary.onlineNodeCount}/${summary.nodeCount}`
      : typeof summary.onlineNodeCount === 'number'
        ? summary.onlineNodeCount
        : null;

  const quorumVotesValue =
    typeof summary.quorumVotes === 'number' && typeof summary.quorumExpectedVotes === 'number'
      ? `${summary.quorumVotes}/${summary.quorumExpectedVotes}`
      : typeof summary.quorumVotes === 'number'
        ? summary.quorumVotes
        : null;

  const quorumStatusValue =
    typeof summary.quorumHealthy === 'boolean'
      ? summary.quorumHealthy
        ? 'Healthy'
        : 'Unhealthy'
      : null;

  const quorumTone: MetricTone =
    typeof summary.quorumHealthy !== 'boolean'
      ? 'neutral'
      : summary.quorumHealthy
        ? 'success'
        : 'danger';

  const memPct = computeRatioPct(summary.usedMemoryGb, summary.totalMemoryGb) ?? summary.memoryAvgPct ?? null;
  const storagePct = computeRatioPct(summary.usedStorageGb, summary.totalStorageGb);

  const gridColor = dark ? '#1e293b' : '#e2e8f0';
  const axisColor = dark ? '#94a3b8' : '#64748b';
  const tooltipBg = dark ? '#0f172a' : '#ffffff';
  const tooltipBorder = dark ? '#334155' : '#cbd5e1';

  return (
    <div className="space-y-5 min-w-0">
      <section className="rounded-xl border border-slate-200 dark:border-slate-800 bg-white dark:bg-[#121922] p-4 sm:p-5 min-w-0">
        <SectionHeader
          as="h2"
          title="Cluster Telemetry"
          subtitle={
            telemetry
              ? `Node ${telemetry.nodeId} · Window ${windowKey.toUpperCase()} · ${telemetry.series.length} observations · Collected ${new Date(telemetry.collectedAt).toLocaleTimeString()}`
              : 'Observed cluster quorum, membership, and capacity telemetry without synthetic fill.'
          }
          badge={badgeMeta.label}
          tone={badgeMeta.tone}
          icon={<Activity className="w-4 h-4" aria-hidden="true" />}
          actions={
            <>
              <div
                className="inline-flex rounded-lg border border-slate-200 dark:border-slate-700 overflow-hidden"
                role="group"
                aria-label="Cluster telemetry window"
              >
                {OPS_WINDOWS.map((win) => (
                  <button
                    key={win}
                    type="button"
                    onClick={() => setWindowKey(win)}
                    className={`px-2.5 py-1.5 text-[11px] font-mono uppercase cursor-pointer ${
                      windowKey === win
                        ? 'bg-indigo-600 text-white'
                        : 'bg-white dark:bg-[#0B1016] text-slate-600 dark:text-slate-300 hover:bg-slate-50 dark:hover:bg-slate-800'
                    }`}
                  >
                    {win}
                  </button>
                ))}
              </div>
              <button
                type="button"
                onClick={() => void loadTelemetry()}
                disabled={loading}
                className="inline-flex items-center gap-1.5 px-3 py-1.5 text-xs font-semibold rounded-lg border border-slate-200 dark:border-slate-700 bg-white dark:bg-[#0B1016] text-slate-700 dark:text-slate-200 hover:bg-slate-50 dark:hover:bg-slate-800 disabled:opacity-60 whitespace-nowrap cursor-pointer"
              >
                <RefreshCw className={`w-3.5 h-3.5 ${loading ? 'motion-safe:animate-spin' : ''}`} aria-hidden="true" />
                Refresh
              </button>
            </>
          }
        />
      </section>

      {refreshError && (
        <div
          role="alert"
          className="px-4 py-2.5 rounded-lg border border-rose-300/70 dark:border-rose-500/40 bg-rose-50/70 dark:bg-rose-950/25 text-xs text-rose-900 dark:text-rose-200 break-words"
        >
          {refreshError}
        </div>
      )}

      {!loading && !isOperational && (
        <div
          role="status"
          className="rounded-xl border border-dashed border-slate-300 dark:border-slate-700 bg-white dark:bg-[#121922] px-5 py-6 text-center space-y-1.5"
        >
          <p className="text-sm font-semibold text-slate-900 dark:text-slate-100">{badgeMeta.label}</p>
          <p className="text-xs text-slate-600 dark:text-slate-400 max-w-2xl mx-auto break-words">
            {telemetry?.reason ??
              (availability === 'standalone_na'
                ? 'Cluster telemetry is not applicable on a standalone single-host deployment.'
                : 'Live cluster telemetry collector is currently unavailable.')}
          </p>
        </div>
      )}

      {isOperational && telemetry?.reason && (
        <div
          role="status"
          className="px-4 py-2.5 rounded-lg border border-amber-300/70 dark:border-amber-500/40 bg-amber-50/70 dark:bg-amber-950/25 text-xs text-amber-900 dark:text-amber-200 break-words"
        >
          {telemetry.reason}
        </div>
      )}

      <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-3 gap-4 min-w-0">
        <MetricCard
          label="Nodes Online"
          value={nodesOnlineValue}
          emptyText={emptyText}
          tone={
            typeof summary.onlineNodeCount === 'number' &&
            typeof summary.nodeCount === 'number' &&
            summary.onlineNodeCount < summary.nodeCount
              ? 'warning'
              : 'neutral'
          }
          subtext={
            typeof summary.allocatedVcpus === 'number' && typeof summary.totalVcpus === 'number'
              ? `${summary.allocatedVcpus}/${summary.totalVcpus} vCPUs allocated`
              : undefined
          }
          icon={<Server className="w-4 h-4" aria-hidden="true" />}
        />
        <MetricCard
          label="Quorum Status"
          value={quorumStatusValue}
          emptyText={emptyText}
          tone={quorumTone}
          icon={<ShieldCheck className="w-4 h-4" aria-hidden="true" />}
        />
        <MetricCard
          label="Quorum Votes"
          value={quorumVotesValue}
          emptyText={emptyText}
          tone="info"
          icon={<Activity className="w-4 h-4" aria-hidden="true" />}
        />
        <MetricCard
          label="Memory Utilization"
          value={memPct !== null ? `${memPct.toFixed(1)}%` : null}
          emptyText={emptyText}
          tone={memPct !== null && memPct >= 95 ? 'danger' : memPct !== null && memPct >= 85 ? 'warning' : 'neutral'}
          subtext={
            typeof summary.usedMemoryGb === 'number' && typeof summary.totalMemoryGb === 'number'
              ? `${summary.usedMemoryGb.toFixed(1)} / ${summary.totalMemoryGb.toFixed(1)} GiB`
              : undefined
          }
          icon={<Database className="w-4 h-4" aria-hidden="true" />}
        />
        <MetricCard
          label="Storage Utilization"
          value={storagePct !== null ? `${storagePct.toFixed(1)}%` : null}
          emptyText={emptyText}
          tone={storagePct !== null && storagePct >= 90 ? 'warning' : 'neutral'}
          subtext={
            typeof summary.usedStorageGb === 'number' && typeof summary.totalStorageGb === 'number'
              ? `${summary.usedStorageGb.toFixed(1)} / ${summary.totalStorageGb.toFixed(1)} GiB`
              : undefined
          }
          icon={<HardDrive className="w-4 h-4" aria-hidden="true" />}
        />
        <MetricCard
          label="Maintenance Nodes"
          value={typeof summary.maintenanceNodeCount === 'number' ? summary.maintenanceNodeCount : null}
          emptyText={emptyText}
          tone={typeof summary.maintenanceNodeCount === 'number' && summary.maintenanceNodeCount > 0 ? 'info' : 'neutral'}
          icon={<Wrench className="w-4 h-4" aria-hidden="true" />}
        />
      </div>

      {isOperational && (
        bundles.length === 0 ? (
          <div
            role="status"
            className="rounded-xl border border-dashed border-slate-300 dark:border-slate-700 bg-white dark:bg-[#121922] px-5 py-8 text-center text-xs text-slate-500 dark:text-slate-400"
          >
            Insufficient data — no cluster telemetry time series returned for window {windowKey.toUpperCase()}.
          </div>
        ) : (
          <div className="grid grid-cols-1 lg:grid-cols-2 gap-5 min-w-0">
            {bundles.map((bundle, idx) => (
              <ClusterMetricChartCard
                key={bundle.metric}
                bundle={bundle}
                index={idx}
                windowKey={windowKey}
                gridColor={gridColor}
                axisColor={axisColor}
                tooltipBg={tooltipBg}
                tooltipBorder={tooltipBorder}
              />
            ))}
          </div>
        )
      )}
    </div>
  );
}
