import { lazy, Suspense, useCallback, useEffect, useMemo, useRef, useState, type ReactNode } from 'react';
import { Activity, AlertTriangle, CheckCircle2, Info, RefreshCw, ShieldAlert, TrendingUp } from 'lucide-react';
import {
  OPS_WINDOWS,
  type AnalyticsSeverity,
  type AvailabilityState,
  type OpsAnalyticsResponse,
  type OpsDomain,
  type OpsFetchOptions,
  type OpsTelemetryResponse,
  type OpsWindow,
} from '../../utils/ops-analytics/contract';
import {
  groupDomainSeries,
  type DomainInsightsReport,
} from '../../utils/ops-analytics/domain-helpers';
import { MetricCard, type MetricTone } from '../ui/MetricCard';
import { SectionHeader, type SectionHeaderTone } from '../ui/SectionHeader';

const LazyDomainSeriesAreaChart = lazy(() =>
  import('./DomainOpsCharts').then((mod) => ({ default: mod.DomainSeriesAreaChart })),
);

const LazyDomainSeverityBarChart = lazy(() =>
  import('./DomainOpsCharts').then((mod) => ({ default: mod.DomainSeverityBarChart })),
);

export interface DomainOpsTabProps {
  token?: string | null;
  dark?: boolean;
  defaultWindow?: OpsWindow;
  pollIntervalMs?: number;
  localOnly?: boolean;
  baseUrl?: string;
}

export interface DomainMetricCardDef {
  id: string;
  label: string;
  value: string | number | null;
  subtext?: string;
  tone?: MetricTone;
  badge?: string;
  icon?: ReactNode;
}

export interface DomainOpsConfig<TSummary, TAnalyticsSummary> {
  domain: OpsDomain;
  label: string;
  telemetryTitle: string;
  telemetrySubtitle: string;
  telemetryEmptyHint: string;
  analyticsTitle: string;
  analyticsSubtitle: string;
  analyticsEmptyHint: string;
  standaloneHint: string;
  fetchTelemetry: (window: OpsWindow, options?: OpsFetchOptions) => Promise<OpsTelemetryResponse>;
  fetchAnalytics: (window: OpsWindow, options?: OpsFetchOptions) => Promise<OpsAnalyticsResponse>;
  parseTelemetrySummary: (raw: Record<string, unknown> | undefined) => TSummary;
  deriveInsights: (
    telemetry: OpsTelemetryResponse | null,
    analytics: OpsAnalyticsResponse | null,
  ) => DomainInsightsReport<TSummary, TAnalyticsSummary>;
  buildTelemetryCards: (summary: TSummary) => DomainMetricCardDef[];
  buildAnalyticsCards?: (
    report: DomainInsightsReport<TSummary, TAnalyticsSummary>,
  ) => DomainMetricCardDef[];
  icon?: ReactNode;
}

const DEFAULT_TELEMETRY_POLL_MS = 30_000;
const DEFAULT_ANALYTICS_POLL_MS = 60_000;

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

function ChartSkeleton() {
  return (
    <div
      role="status"
      className="h-[240px] min-h-[240px] rounded-xl border border-dashed border-slate-300 dark:border-slate-700 bg-slate-50/70 dark:bg-[#0E141C] flex items-center justify-center text-xs font-mono text-slate-500 dark:text-slate-400"
    >
      Loading chart module…
    </div>
  );
}

export function DomainTelemetryTab<TSummary, TAnalyticsSummary>({
  config,
  token,
  dark = false,
  defaultWindow = '1h',
  pollIntervalMs = DEFAULT_TELEMETRY_POLL_MS,
  localOnly,
  baseUrl,
}: DomainOpsTabProps & { config: DomainOpsConfig<TSummary, TAnalyticsSummary> }) {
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
      const response = await config.fetchTelemetry(windowKey, {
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
          err instanceof Error ? err.message : `Unable to load ${config.label} telemetry.`,
        );
      }
    } finally {
      if (!controller.signal.aborted && mountedRef.current) {
        setLoading(false);
      }
    }
  }, [config, windowKey, token, localOnly, baseUrl]);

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
    () => config.parseTelemetrySummary(isOperational ? telemetry?.summary : undefined),
    [config, isOperational, telemetry?.summary],
  );

  const cards = useMemo(() => config.buildTelemetryCards(summary), [config, summary]);
  const bundles = useMemo(
    () => (isOperational && telemetry ? groupDomainSeries(telemetry.series) : []),
    [isOperational, telemetry],
  );

  return (
    <div className="space-y-5 min-w-0">
      <section className="rounded-xl border border-slate-200 dark:border-slate-800 bg-white dark:bg-[#121922] p-4 sm:p-5 min-w-0">
        <SectionHeader
          as="h2"
          title={config.telemetryTitle}
          subtitle={
            telemetry
              ? `Node ${telemetry.nodeId} · Window ${windowKey.toUpperCase()} · ${telemetry.series.length} observations · Collected ${new Date(telemetry.collectedAt).toLocaleTimeString()}`
              : config.telemetrySubtitle
          }
          badge={badgeMeta.label}
          tone={badgeMeta.tone}
          icon={config.icon ?? <Activity className="w-4 h-4" aria-hidden="true" />}
          actions={
            <>
              <div
                className="inline-flex rounded-lg border border-slate-200 dark:border-slate-700 overflow-hidden"
                role="group"
                aria-label={`${config.label} telemetry window`}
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
          className="rounded-xl border border-dashed border-amber-300/80 dark:border-amber-500/35 bg-amber-50/40 dark:bg-amber-950/15 px-5 py-6 text-center space-y-1.5"
        >
          <p className="text-sm font-semibold text-slate-900 dark:text-slate-100">{badgeMeta.label}</p>
          <p className="text-xs text-slate-600 dark:text-slate-400 max-w-2xl mx-auto break-words">
            {telemetry?.reason ??
              (availability === 'standalone_na'
                ? config.standaloneHint
                : config.telemetryEmptyHint)}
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
        {cards.map((card) => (
          <MetricCard
            key={card.id}
            label={card.label}
            value={card.value}
            emptyText={emptyText}
            subtext={card.subtext}
            tone={card.tone ?? 'neutral'}
            badge={card.badge}
            icon={card.icon}
          />
        ))}
      </div>

      {isOperational && (
        bundles.length === 0 ? (
          <div
            role="status"
            className="rounded-xl border border-dashed border-slate-300 dark:border-slate-700 bg-white dark:bg-[#121922] px-5 py-8 text-center text-xs text-slate-500 dark:text-slate-400"
          >
            Insufficient data — no {config.label} telemetry time series returned for window {windowKey.toUpperCase()}.
          </div>
        ) : (
          <div className="grid grid-cols-1 lg:grid-cols-2 gap-5 min-w-0">
            {bundles.map((bundle, idx) => (
              <Suspense key={bundle.metric} fallback={<ChartSkeleton />}>
                <LazyDomainSeriesAreaChart
                  bundle={bundle}
                  index={idx}
                  windowKey={windowKey}
                  dark={dark}
                />
              </Suspense>
            ))}
          </div>
        )
      )}
    </div>
  );
}

export function DomainAnalyticsTab<TSummary, TAnalyticsSummary>({
  config,
  token,
  dark = false,
  defaultWindow = '24h',
  pollIntervalMs = DEFAULT_ANALYTICS_POLL_MS,
  localOnly,
  baseUrl,
}: DomainOpsTabProps & { config: DomainOpsConfig<TSummary, TAnalyticsSummary> }) {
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
        config.fetchAnalytics(windowKey, opts),
        config.fetchTelemetry(windowKey, opts),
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
          err instanceof Error ? err.message : `Unable to load ${config.label} analytics.`,
        );
      }
    } finally {
      if (!controller.signal.aborted && mountedRef.current) {
        setLoading(false);
      }
    }
  }, [config, windowKey, token, localOnly, baseUrl]);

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
    () => config.deriveInsights(telemetry, analytics),
    [config, telemetry, analytics],
  );

  const badgeMeta = AVAILABILITY_BADGE[report.availability];
  const isOperational = report.availability === 'available' || report.availability === 'degraded';
  const emptyText = report.availability === 'standalone_na' ? 'N/A' : '—';

  const extraCards = useMemo(
    () => (config.buildAnalyticsCards ? config.buildAnalyticsCards(report) : []),
    [config, report],
  );

  const filteredInsights = useMemo(
    () =>
      severityFilter === 'all'
        ? report.insights
        : report.insights.filter((item) => item.severity === severityFilter),
    [report.insights, severityFilter],
  );

  return (
    <div className="space-y-5 min-w-0">
      <section className="rounded-xl border border-slate-200 dark:border-slate-800 bg-white dark:bg-[#121922] p-4 sm:p-5 min-w-0">
        <SectionHeader
          as="h2"
          title={config.analyticsTitle}
          subtitle={
            analytics
              ? `Node ${report.nodeId} · Window ${windowKey.toUpperCase()} · Generated ${new Date(analytics.generatedAt).toLocaleTimeString()}`
              : config.analyticsSubtitle
          }
          badge={badgeMeta.label}
          tone={badgeMeta.tone}
          icon={config.icon ?? <TrendingUp className="w-4 h-4" aria-hidden="true" />}
          actions={
            <>
              <div
                className="inline-flex rounded-lg border border-slate-200 dark:border-slate-700 overflow-hidden"
                role="group"
                aria-label={`${config.label} analytics window`}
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
          className="rounded-xl border border-dashed border-amber-300/80 dark:border-amber-500/35 bg-amber-50/40 dark:bg-amber-950/15 px-5 py-6 text-center space-y-1.5"
        >
          <p className="text-sm font-semibold text-slate-900 dark:text-slate-100">{badgeMeta.label}</p>
          <p className="text-xs text-slate-600 dark:text-slate-400 max-w-2xl mx-auto break-words">
            {report.reason ??
              (report.availability === 'standalone_na'
                ? config.standaloneHint
                : config.analyticsEmptyHint)}
          </p>
        </div>
      )}

      <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-4 gap-4 min-w-0">
        <MetricCard
          label="Critical Findings"
          value={isOperational ? report.severityCounts.critical : null}
          emptyText={emptyText}
          tone={isOperational && report.severityCounts.critical > 0 ? 'danger' : 'neutral'}
          icon={<ShieldAlert className="w-4 h-4" aria-hidden="true" />}
        />
        <MetricCard
          label="Warnings"
          value={isOperational ? report.severityCounts.warning : null}
          emptyText={emptyText}
          tone={isOperational && report.severityCounts.warning > 0 ? 'warning' : 'neutral'}
          icon={<AlertTriangle className="w-4 h-4" aria-hidden="true" />}
        />
        <MetricCard
          label="Informational"
          value={isOperational ? report.severityCounts.info : null}
          emptyText={emptyText}
          tone={isOperational && report.severityCounts.info > 0 ? 'info' : 'neutral'}
          icon={<Info className="w-4 h-4" aria-hidden="true" />}
        />
        {extraCards.length > 0 ? (
          <MetricCard
            label={extraCards[0].label}
            value={isOperational ? extraCards[0].value : null}
            emptyText={emptyText}
            subtext={extraCards[0].subtext}
            tone={extraCards[0].tone ?? 'neutral'}
            icon={extraCards[0].icon}
          />
        ) : (
          <MetricCard
            label="Total Insights"
            value={isOperational ? report.insights.length : null}
            emptyText={emptyText}
            tone="accent"
            icon={<CheckCircle2 className="w-4 h-4" aria-hidden="true" />}
          />
        )}
      </div>

      {isOperational && (
        <div className="grid grid-cols-1 xl:grid-cols-3 gap-5 min-w-0">
          <section className="rounded-xl border border-slate-200 dark:border-slate-800 bg-white dark:bg-[#121922] p-4 sm:p-5 space-y-3 min-w-0">
            <h3 className="text-sm font-semibold text-slate-900 dark:text-slate-100">
              Finding Severity Distribution
            </h3>
            <Suspense fallback={<ChartSkeleton />}>
              <LazyDomainSeverityBarChart
                critical={report.severityCounts.critical}
                warning={report.severityCounts.warning}
                info={report.severityCounts.info}
                dark={dark}
              />
            </Suspense>
          </section>

          <section className="xl:col-span-2 rounded-xl border border-slate-200 dark:border-slate-800 bg-white dark:bg-[#121922] p-4 sm:p-5 space-y-3 min-w-0">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <h3 className="text-sm font-semibold text-slate-900 dark:text-slate-100">
                Actionable {config.label} Findings ({filteredInsights.length})
              </h3>
              <div className="inline-flex rounded-lg border border-slate-200 dark:border-slate-700 overflow-hidden" role="group" aria-label="Filter findings by severity">
                {(['all', 'critical', 'warning', 'info'] as const).map((sev) => (
                  <button
                    key={sev}
                    type="button"
                    onClick={() => setSeverityFilter(sev)}
                    className={`px-2.5 py-1 text-[11px] font-mono uppercase cursor-pointer ${
                      severityFilter === sev
                        ? 'bg-indigo-600 text-white'
                        : 'bg-white dark:bg-[#0B1016] text-slate-600 dark:text-slate-300 hover:bg-slate-50 dark:hover:bg-slate-800'
                    }`}
                  >
                    {sev}
                  </button>
                ))}
              </div>
            </div>

            {filteredInsights.length === 0 ? (
              <div role="status" className="rounded-lg border border-dashed border-slate-300 dark:border-slate-700 px-4 py-8 text-center text-xs text-slate-500 dark:text-slate-400">
                {report.insights.length === 0
                  ? `No ${config.label} anomalies detected during window ${windowKey.toUpperCase()}.`
                  : `No findings match the ${severityFilter} severity filter.`}
              </div>
            ) : (
              <ul className="divide-y divide-slate-200 dark:divide-slate-800/80">
                {filteredInsights.map((item) => (
                  <li key={item.id} className="py-3 space-y-1">
                    <div className="flex flex-wrap items-center justify-between gap-2">
                      <span className="text-xs font-semibold text-slate-900 dark:text-slate-100">
                        {item.title}
                      </span>
                      <span
                        className={`inline-flex items-center rounded-md border px-2 py-0.5 text-[10px] font-mono font-semibold uppercase ${SEVERITY_BADGE_CLASSES[item.severity]}`}
                      >
                        {item.severity}
                      </span>
                    </div>
                    <p className="text-xs text-slate-600 dark:text-slate-400 break-words">{item.detail}</p>
                    {(item.observed !== undefined && item.observed !== null) ||
                    (item.threshold !== undefined && item.threshold !== null) ? (
                      <p className="text-[11px] font-mono text-slate-500 dark:text-slate-400">
                        {item.metric ? `${item.metric}: ` : ''}
                        observed {item.observed ?? '—'}
                        {item.threshold !== undefined && item.threshold !== null
                          ? ` / threshold ${item.threshold}`
                          : ''}
                      </p>
                    ) : null}
                    {item.recommendation && (
                      <p className="text-[11px] text-indigo-700 dark:text-cyan-300">
                        Recommendation: {item.recommendation}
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
