import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import {
  Bar,
  BarChart,
  CartesianGrid,
  ResponsiveContainer,
  Tooltip,
  XAxis,
  YAxis,
} from 'recharts';
import {
  AlertTriangle,
  Clock,
  Info,
  RefreshCw,
  ShieldAlert,
  ShieldCheck,
  TrendingUp,
} from 'lucide-react';
import {
  OPS_WINDOWS,
  type AnalyticsSeverity,
  type AvailabilityState,
  type OpsAnalyticsResponse,
  type OpsTelemetryResponse,
  type OpsWindow,
} from '../../../utils/ops-analytics/contract';
import {
  deriveClusterOpsInsights,
  fetchClusterOpsAnalytics,
  fetchClusterOpsTelemetry,
} from '../../../utils/ops-analytics/cluster-ops';
import { WCAG_SERIES_DASH_PATTERNS } from '../../../utils/lttb';
import { MetricCard } from '../../ui/MetricCard';
import { SectionHeader, type SectionHeaderTone } from '../../ui/SectionHeader';

export interface ClusterOpsAnalyticsTabProps {
  token?: string | null;
  dark?: boolean;
  defaultWindow?: OpsWindow;
  pollIntervalMs?: number;
  localOnly?: boolean;
  baseUrl?: string;
}

const DEFAULT_POLL_INTERVAL_MS = 60_000;

const AVAILABILITY_BADGE: Record<AvailabilityState, { label: string; tone: SectionHeaderTone }> = {
  available: { label: 'Live', tone: 'success' },
  degraded: { label: 'Degraded', tone: 'warning' },
  unavailable: { label: 'Runtime Unavailable (Optional)', tone: 'warning' },
  standalone_na: { label: 'Standalone N/A', tone: 'neutral' },
};

const SEVERITY_BADGE_CLASSES: Record<AnalyticsSeverity, string> = {
  critical: 'bg-rose-50 text-rose-800 border-rose-300 dark:bg-rose-950/60 dark:text-rose-200 dark:border-rose-500/40',
  warning: 'bg-amber-50 text-amber-800 border-amber-300 dark:bg-amber-950/60 dark:text-amber-200 dark:border-amber-500/40',
  info: 'bg-cyan-50 text-cyan-800 border-cyan-300 dark:bg-cyan-950/60 dark:text-cyan-200 dark:border-cyan-500/40',
};

type SeverityFilter = 'all' | AnalyticsSeverity;

export function ClusterOpsAnalyticsTab({
  token,
  dark = false,
  defaultWindow = '24h',
  pollIntervalMs = DEFAULT_POLL_INTERVAL_MS,
  localOnly,
  baseUrl,
}: ClusterOpsAnalyticsTabProps) {
  const [windowKey, setWindowKey] = useState<OpsWindow>(defaultWindow);
  const [telemetry, setTelemetry] = useState<OpsTelemetryResponse | null>(null);
  const [analytics, setAnalytics] = useState<OpsAnalyticsResponse | null>(null);
  const [severityFilter, setSeverityFilter] = useState<SeverityFilter>('all');
  const [loading, setLoading] = useState<boolean>(true);
  const [refreshError, setRefreshError] = useState<string>('');
  const activeControllerRef = useRef<AbortController | null>(null);
  const mountedRef = useRef<boolean>(true);

  const loadAnalytics = useCallback(async () => {
    activeControllerRef.current?.abort();
    const controller = new AbortController();
    activeControllerRef.current = controller;

    setLoading(true);
    setRefreshError('');
    try {
      const opts = { signal: controller.signal, token, localOnly, baseUrl };
      const [anaRes, telRes] = await Promise.all([
        fetchClusterOpsAnalytics(windowKey, opts),
        fetchClusterOpsTelemetry(windowKey, opts),
      ]);
      if (!controller.signal.aborted && mountedRef.current) {
        setAnalytics(anaRes);
        setTelemetry(telRes);
      }
    } catch (err) {
      if (controller.signal.aborted || (err instanceof Error && err.name === 'AbortError')) {
        return;
      }
      if (mountedRef.current) {
        setRefreshError(
          err instanceof Error ? err.message : 'Unable to load cluster operations analytics.',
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
            void loadAnalytics();
          }
        }, pollIntervalMs);
      }
    };

    const handleVisibilityChange = () => {
      if (document.hidden || document.visibilityState === 'hidden') {
        clearTimer();
        activeControllerRef.current?.abort();
      } else {
        void loadAnalytics();
        startPolling();
      }
    };

    document.addEventListener('visibilitychange', handleVisibilityChange);
    if (!document.hidden) {
      void loadAnalytics();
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
  }, [loadAnalytics, pollIntervalMs]);

  const report = useMemo(
    () => deriveClusterOpsInsights(telemetry, analytics),
    [telemetry, analytics],
  );

  const badgeMeta = AVAILABILITY_BADGE[report.availability];
  const isOperational = report.availability === 'available' || report.availability === 'degraded';
  const emptyText = report.availability === 'standalone_na' ? 'N/A' : '—';

  const filteredInsights = useMemo(
    () =>
      severityFilter === 'all'
        ? report.insights
        : report.insights.filter((item) => item.severity === severityFilter),
    [report.insights, severityFilter],
  );

  const severityChartData = useMemo(
    () => [
      { severity: 'Critical', count: report.severityCounts.critical },
      { severity: 'Warning', count: report.severityCounts.warning },
      { severity: 'Info', count: report.severityCounts.info },
    ],
    [report.severityCounts],
  );

  const haCompliant = report.analyticsSummary.haCompliant ?? report.telemetrySummary.haAdmissionAdmitted;
  const fencingCompliant = report.analyticsSummary.fencingCompliant ?? report.telemetrySummary.fenceReady;
  const rtoSeconds = report.analyticsSummary.lastRtoSeconds ?? report.telemetrySummary.lastRtoSeconds ?? null;
  const rpoSeconds = report.analyticsSummary.lastRpoSeconds ?? report.telemetrySummary.lastRpoSeconds ?? null;

  const recoveryValue =
    rtoSeconds !== null && rpoSeconds !== null
      ? `${rtoSeconds.toFixed(0)}s / ${rpoSeconds.toFixed(0)}s`
      : rtoSeconds !== null
        ? `RTO ${rtoSeconds.toFixed(0)}s`
        : rpoSeconds !== null
          ? `RPO ${rpoSeconds.toFixed(0)}s`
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
          title="Cluster Operations Analytics"
          subtitle={
            analytics
              ? `Node ${report.nodeId} · Window ${windowKey.toUpperCase()} · Generated ${new Date(analytics.generatedAt).toLocaleTimeString()}`
              : 'Deterministic HA, fencing, drift, upgrade, and recovery insights from live observations.'
          }
          badge={badgeMeta.label}
          tone={badgeMeta.tone}
          icon={<TrendingUp className="w-4 h-4" aria-hidden="true" />}
          actions={
            <>
              <div
                className="inline-flex rounded-lg border border-slate-200 dark:border-slate-700 overflow-hidden"
                role="group"
                aria-label="Cluster operations analytics window"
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
                onClick={() => void loadAnalytics()}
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
            {report.reason ??
              (report.availability === 'standalone_na'
                ? 'Cluster operations analytics are not applicable on a standalone single-host deployment.'
                : 'Cluster operations analytics service is currently unavailable.')}
          </p>
        </div>
      )}

      {isOperational && report.reason && (
        <div
          role="status"
          className="px-4 py-2.5 rounded-lg border border-amber-300/70 dark:border-amber-500/40 bg-amber-50/70 dark:bg-amber-950/25 text-xs text-amber-900 dark:text-amber-200 break-words"
        >
          {report.reason}
        </div>
      )}

      <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-3 gap-4 min-w-0">
        <MetricCard
          label="Critical Findings"
          value={isOperational ? report.severityCounts.critical : null}
          emptyText={emptyText}
          tone={isOperational && report.severityCounts.critical > 0 ? 'danger' : 'neutral'}
          icon={<ShieldAlert className="w-4 h-4" aria-hidden="true" />}
        />
        <MetricCard
          label="Warning Findings"
          value={isOperational ? report.severityCounts.warning : null}
          emptyText={emptyText}
          tone={isOperational && report.severityCounts.warning > 0 ? 'warning' : 'neutral'}
          icon={<AlertTriangle className="w-4 h-4" aria-hidden="true" />}
        />
        <MetricCard
          label="Info Findings"
          value={isOperational ? report.severityCounts.info : null}
          emptyText={emptyText}
          tone={isOperational && report.severityCounts.info > 0 ? 'info' : 'neutral'}
          icon={<Info className="w-4 h-4" aria-hidden="true" />}
        />
        <MetricCard
          label="HA Compliance"
          value={
            isOperational && typeof haCompliant === 'boolean'
              ? haCompliant
                ? 'Compliant'
                : 'At Risk'
              : null
          }
          emptyText={emptyText}
          tone={
            !isOperational || typeof haCompliant !== 'boolean'
              ? 'neutral'
              : haCompliant
                ? 'success'
                : 'danger'
          }
          icon={<ShieldCheck className="w-4 h-4" aria-hidden="true" />}
        />
        <MetricCard
          label="Fencing Compliance"
          value={
            isOperational && typeof fencingCompliant === 'boolean'
              ? fencingCompliant
                ? 'Compliant'
                : 'Gap Detected'
              : null
          }
          emptyText={emptyText}
          tone={
            !isOperational || typeof fencingCompliant !== 'boolean'
              ? 'neutral'
              : fencingCompliant
                ? 'success'
                : 'warning'
          }
          icon={<ShieldCheck className="w-4 h-4" aria-hidden="true" />}
        />
        <MetricCard
          label="Last RTO / RPO"
          value={isOperational ? recoveryValue : null}
          emptyText={emptyText}
          tone="accent"
          icon={<Clock className="w-4 h-4" aria-hidden="true" />}
        />
      </div>

      {isOperational && (
        <div className="grid grid-cols-1 lg:grid-cols-3 gap-5 min-w-0">
          <section className="rounded-xl border border-slate-200 dark:border-slate-800 bg-white dark:bg-[#121922] p-4 sm:p-5 min-w-0 space-y-3">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <h3 className="text-sm font-semibold text-slate-900 dark:text-slate-100">
                Findings by Severity
              </h3>
              <span className="text-[10px] font-mono text-slate-500 dark:text-slate-400">
                {report.insights.length} total
              </span>
            </div>
            <div className="h-[240px] min-h-[240px] w-full min-w-0">
              {report.insights.length === 0 ? (
                <div
                  role="status"
                  className="h-full flex items-center justify-center rounded-lg border border-dashed border-slate-300 dark:border-slate-700 px-4 text-center text-xs text-slate-500 dark:text-slate-400"
                >
                  No findings emitted for window {windowKey.toUpperCase()}.
                </div>
              ) : (
                <ResponsiveContainer width="100%" height="100%">
                  <BarChart data={severityChartData} margin={{ top: 8, right: 16, left: -12, bottom: 0 }}>
                    <CartesianGrid strokeDasharray="3 3" stroke={gridColor} vertical={false} />
                    <XAxis
                      dataKey="severity"
                      stroke={axisColor}
                      tick={{ fontSize: 11, fontFamily: 'JetBrains Mono' }}
                    />
                    <YAxis
                      allowDecimals={false}
                      stroke={axisColor}
                      tick={{ fontSize: 11, fontFamily: 'JetBrains Mono' }}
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
                    <Bar
                      dataKey="count"
                      name="Findings"
                      fill="#0891b2"
                      stroke="#0e7490"
                      strokeWidth={1.5}
                      strokeDasharray={WCAG_SERIES_DASH_PATTERNS[0]}
                      radius={[4, 4, 0, 0]}
                      isAnimationActive={false}
                    />
                  </BarChart>
                </ResponsiveContainer>
              )}
            </div>
          </section>

          <section className="lg:col-span-2 rounded-xl border border-slate-200 dark:border-slate-800 bg-white dark:bg-[#121922] p-4 sm:p-5 min-w-0 space-y-3">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <h3 className="text-sm font-semibold text-slate-900 dark:text-slate-100">
                Actionable Insights
              </h3>
              <div
                className="inline-flex rounded-lg border border-slate-200 dark:border-slate-700 overflow-hidden"
                role="group"
                aria-label="Filter operations findings by severity"
              >
                {(['all', 'critical', 'warning', 'info'] as const).map((level) => (
                  <button
                    key={level}
                    type="button"
                    onClick={() => setSeverityFilter(level)}
                    className={`px-2.5 py-1 text-[11px] font-mono uppercase cursor-pointer ${
                      severityFilter === level
                        ? 'bg-indigo-600 text-white'
                        : 'bg-white dark:bg-[#0B1016] text-slate-600 dark:text-slate-300 hover:bg-slate-50 dark:hover:bg-slate-800'
                    }`}
                  >
                    {level}
                  </button>
                ))}
              </div>
            </div>

            {filteredInsights.length === 0 ? (
              <div
                role="status"
                className="rounded-lg border border-dashed border-slate-300 dark:border-slate-700 px-4 py-8 text-center text-xs text-slate-500 dark:text-slate-400"
              >
                {report.hasRealData
                  ? 'No insights match the selected severity filter.'
                  : 'Insufficient data — awaiting live cluster operations telemetry or findings.'}
              </div>
            ) : (
              <ul className="space-y-2.5 min-w-0">
                {filteredInsights.map((item) => (
                  <li
                    key={item.id}
                    className="rounded-lg border border-slate-200 dark:border-slate-800 bg-slate-50/70 dark:bg-[#0B1016] p-3.5 space-y-1.5 min-w-0"
                  >
                    <div className="flex flex-wrap items-center justify-between gap-2 min-w-0">
                      <span className="text-xs sm:text-sm font-semibold text-slate-900 dark:text-slate-100 break-words">
                        {item.title}
                      </span>
                      <span
                        className={`inline-flex items-center rounded-md border px-2 py-0.5 text-[10px] font-mono font-semibold uppercase tracking-wide whitespace-nowrap ${SEVERITY_BADGE_CLASSES[item.severity]}`}
                      >
                        {item.severity}
                      </span>
                    </div>
                    <p className="text-xs text-slate-600 dark:text-slate-400 leading-relaxed break-words">
                      {item.detail}
                    </p>
                    {(item.metric || item.observed != null || item.threshold != null) && (
                      <div className="flex flex-wrap items-center gap-x-4 gap-y-1 text-[11px] font-mono tabular-nums text-slate-500 dark:text-slate-400">
                        {item.metric && <span>metric={item.metric}</span>}
                        {item.observed != null && <span>observed={item.observed}</span>}
                        {item.threshold != null && <span>threshold={item.threshold}</span>}
                      </div>
                    )}
                    {item.recommendation && (
                      <p className="text-xs text-indigo-800 dark:text-indigo-300 bg-indigo-50/70 dark:bg-indigo-950/30 border border-indigo-200/70 dark:border-indigo-500/30 rounded-md px-2.5 py-1.5 break-words">
                        {item.recommendation}
                      </p>
                    )}
                  </li>
                ))}
              </ul>
            )}
          </section>
        </div>
      )}
    </div>
  );
}
