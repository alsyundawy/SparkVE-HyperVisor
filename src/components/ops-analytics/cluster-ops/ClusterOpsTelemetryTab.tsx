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
import {
  Activity,
  ArrowUpCircle,
  GitCompare,
  RefreshCw,
  Send,
  ShieldCheck,
  SlidersHorizontal,
} from 'lucide-react';
import {
  OPS_WINDOWS,
  type AvailabilityState,
  type OpsTelemetryResponse,
  type OpsWindow,
} from '../../../utils/ops-analytics/contract';
import {
  fetchClusterOpsTelemetry,
  groupClusterOpsSeries,
  parseClusterOpsTelemetrySummary,
  type ClusterOpsMetricBundle,
} from '../../../utils/ops-analytics/cluster-ops';
import { WCAG_SERIES_DASH_PATTERNS, downsampleLttb } from '../../../utils/lttb';
import { MetricCard } from '../../ui/MetricCard';
import { SectionHeader, type SectionHeaderTone } from '../../ui/SectionHeader';

export interface ClusterOpsTelemetryTabProps {
  token?: string | null;
  dark?: boolean;
  defaultWindow?: OpsWindow;
  pollIntervalMs?: number;
  localOnly?: boolean;
  baseUrl?: string;
}

const CHART_LTTB_THRESHOLD = 180;
const DEFAULT_POLL_INTERVAL_MS = 30_000;
const SERIES_COLORS = ['#0891b2', '#4f46e5', '#7c3aed', '#059669', '#d97706'] as const;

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

function ClusterOpsMetricChartCard({
  bundle,
  index,
  windowKey,
  gridColor,
  axisColor,
  tooltipBg,
  tooltipBorder,
}: {
  bundle: ClusterOpsMetricBundle;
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
            <AreaChart data={chartData} margin={{ top: 4, right: 16, left: -8, bottom: 0 }}>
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

export function ClusterOpsTelemetryTab({
  token,
  dark = false,
  defaultWindow = '1h',
  pollIntervalMs = DEFAULT_POLL_INTERVAL_MS,
  localOnly,
  baseUrl,
}: ClusterOpsTelemetryTabProps) {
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
      const response = await fetchClusterOpsTelemetry(windowKey, {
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
        setRefreshError(
          err instanceof Error ? err.message : 'Unable to load cluster operations telemetry.',
        );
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
    () => (isOperational ? parseClusterOpsTelemetrySummary(telemetry?.summary) : {}),
    [isOperational, telemetry?.summary],
  );

  const bundles = useMemo(
    () => (isOperational && telemetry ? groupClusterOpsSeries(telemetry.series) : []),
    [isOperational, telemetry],
  );

  const haValue =
    typeof summary.haAdmissionAdmitted === 'boolean'
      ? summary.haAdmissionAdmitted
        ? 'Admitted'
        : 'Blocked'
      : null;

  const fenceValue =
    typeof summary.fenceReady === 'boolean'
      ? summary.fenceReady
        ? 'Ready'
        : 'Unready'
      : null;

  const upgradeValue =
    typeof summary.upgradeAllowed === 'boolean'
      ? summary.upgradeAllowed
        ? 'Allowed'
        : 'Blocked'
      : null;

  const outboxValue =
    summary.outboxConfigured === false
      ? 'Not Configured'
      : typeof summary.outboxConnected === 'boolean'
        ? summary.outboxConnected
          ? 'Connected'
          : 'Disconnected'
        : null;

  const gridColor = dark ? '#1e293b' : '#e2e8f0';
  const axisColor = dark ? '#94a3b8' : '#64748b';
  const tooltipBg = dark ? '#0f172a' : '#ffffff';
  const tooltipBorder = dark ? '#334155' : '#cbd5e1';

  return (
    <div className="space-y-5 min-w-0">
      <section className="rounded-xl border border-slate-200 dark:border-slate-800 bg-white dark:bg-[#121922] p-4 sm:p-5 min-w-0">
        <SectionHeader
          as="h2"
          title="Cluster Operations Telemetry"
          subtitle={
            telemetry
              ? `Node ${telemetry.nodeId} · Window ${windowKey.toUpperCase()} · ${telemetry.series.length} observations · Collected ${new Date(telemetry.collectedAt).toLocaleTimeString()}`
              : 'Live HA admission, fencing, DRS, reconciliation, rolling upgrade, and outbox telemetry.'
          }
          badge={badgeMeta.label}
          tone={badgeMeta.tone}
          icon={<Activity className="w-4 h-4" aria-hidden="true" />}
          actions={
            <>
              <div
                className="inline-flex rounded-lg border border-slate-200 dark:border-slate-700 overflow-hidden"
                role="group"
                aria-label="Cluster operations telemetry window"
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
                ? 'Cluster operations telemetry is not applicable on a standalone single-host deployment.'
                : 'Live cluster operations telemetry collector is currently unavailable.')}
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
          label="HA Admission"
          value={haValue}
          emptyText={emptyText}
          tone={
            typeof summary.haAdmissionAdmitted !== 'boolean'
              ? 'neutral'
              : summary.haAdmissionAdmitted
                ? 'success'
                : 'danger'
          }
          subtext={
            typeof summary.haFreeAfterFailureGb === 'number'
              ? `${summary.haFreeAfterFailureGb.toFixed(1)} GiB free after largest failure`
              : undefined
          }
          icon={<ShieldCheck className="w-4 h-4" aria-hidden="true" />}
        />
        <MetricCard
          label="Fencing Readiness"
          value={fenceValue}
          emptyText={emptyText}
          tone={
            typeof summary.fenceReady !== 'boolean'
              ? 'neutral'
              : summary.fenceReady
                ? 'success'
                : 'warning'
          }
          subtext={
            typeof summary.watchdogAvailable === 'boolean'
              ? `Watchdog: ${summary.watchdogAvailable ? 'available' : 'missing'}`
              : undefined
          }
          icon={<Activity className="w-4 h-4" aria-hidden="true" />}
        />
        <MetricCard
          label="Reconcile Drift"
          value={typeof summary.reconcileDriftCount === 'number' ? summary.reconcileDriftCount : null}
          emptyText={emptyText}
          tone={
            typeof summary.reconcileDriftCount === 'number' && summary.reconcileDriftCount > 0
              ? 'warning'
              : 'neutral'
          }
          subtext={
            typeof summary.reconcileObservedCount === 'number' &&
            typeof summary.reconcileDesiredCount === 'number'
              ? `Observed ${summary.reconcileObservedCount} / Desired ${summary.reconcileDesiredCount}`
              : undefined
          }
          icon={<GitCompare className="w-4 h-4" aria-hidden="true" />}
        />
        <MetricCard
          label="DRS Recommendations"
          value={
            typeof summary.drsRecommendationCount === 'number'
              ? summary.drsRecommendationCount
              : null
          }
          emptyText={emptyText}
          tone="info"
          subtext={summary.drsMode ? `Mode: ${summary.drsMode}` : undefined}
          icon={<SlidersHorizontal className="w-4 h-4" aria-hidden="true" />}
        />
        <MetricCard
          label="Upgrade Gate"
          value={upgradeValue}
          emptyText={emptyText}
          tone={
            typeof summary.upgradeAllowed !== 'boolean'
              ? 'neutral'
              : summary.upgradeAllowed
                ? 'success'
                : 'warning'
          }
          subtext={
            typeof summary.upgradePendingCount === 'number'
              ? `${summary.upgradePendingCount} pending package updates`
              : undefined
          }
          icon={<ArrowUpCircle className="w-4 h-4" aria-hidden="true" />}
        />
        <MetricCard
          label="Event Outbox"
          value={outboxValue}
          emptyText={emptyText}
          tone={
            summary.outboxConfigured === true && summary.outboxConnected === false
              ? 'warning'
              : summary.outboxConnected === true
                ? 'success'
                : 'neutral'
          }
          subtext={
            typeof summary.outboxUnpublishedCount === 'number' ||
            typeof summary.outboxDroppedCount === 'number'
              ? `${summary.outboxUnpublishedCount ?? '—'} queued · ${summary.outboxDroppedCount ?? '—'} dropped`
              : undefined
          }
          icon={<Send className="w-4 h-4" aria-hidden="true" />}
        />
      </div>

      {isOperational && (
        bundles.length === 0 ? (
          <div
            role="status"
            className="rounded-xl border border-dashed border-slate-300 dark:border-slate-700 bg-white dark:bg-[#121922] px-5 py-8 text-center text-xs text-slate-500 dark:text-slate-400"
          >
            Insufficient data — no cluster operations time series returned for window {windowKey.toUpperCase()}.
          </div>
        ) : (
          <div className="grid grid-cols-1 lg:grid-cols-2 gap-5 min-w-0">
            {bundles.map((bundle, idx) => (
              <ClusterOpsMetricChartCard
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
