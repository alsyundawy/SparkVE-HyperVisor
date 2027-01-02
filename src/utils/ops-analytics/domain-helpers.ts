import { computeMrtgStats, type MrtgStats } from '../lttb';
import type {
  AnalyticsFinding,
  AnalyticsSeverity,
  AvailabilityState,
  OpsAnalyticsResponse,
  OpsDomain,
  OpsTelemetryResponse,
  OpsWindow,
  SeriesPoint,
} from './contract';

export interface DomainTimedObservation {
  ts: number;
  timestamp: string;
  value: number | null;
}

export interface DomainSeriesStats extends MrtgStats {
  observedCount: number;
  nullCount: number;
  unit: string;
}

export interface DomainMetricBundle {
  metric: string;
  unit: string;
  points: DomainTimedObservation[];
  stats: DomainSeriesStats;
}

export interface DomainInsight {
  id: string;
  severity: AnalyticsSeverity;
  title: string;
  detail: string;
  metric?: string;
  observed?: number | null;
  threshold?: number | null;
  recommendation?: string;
}

export interface DomainInsightsReport<TSummary, TAnalyticsSummary> {
  domain: OpsDomain;
  availability: AvailabilityState;
  reason: string | null;
  nodeId: string;
  window: OpsWindow;
  telemetrySummary: TSummary;
  analyticsSummary: TAnalyticsSummary;
  metricStats: Record<string, DomainSeriesStats>;
  severityCounts: {
    critical: number;
    warning: number;
    info: number;
  };
  insights: DomainInsight[];
  hasRealData: boolean;
}

const SEVERITY_RANK: Record<AnalyticsSeverity, number> = {
  critical: 0,
  warning: 1,
  info: 2,
};

export function groupDomainSeries(series: readonly SeriesPoint[]): DomainMetricBundle[] {
  const buckets = new Map<string, { unit: string; points: DomainTimedObservation[] }>();

  for (const point of series) {
    const ts = Date.parse(point.timestamp);
    if (!Number.isFinite(ts)) continue;
    const existing = buckets.get(point.metric);
    const observation: DomainTimedObservation = {
      ts,
      timestamp: point.timestamp,
      value: point.value !== null && Number.isFinite(point.value) ? point.value : null,
    };
    if (existing) {
      if (!existing.unit && point.unit) existing.unit = point.unit;
      existing.points.push(observation);
    } else {
      buckets.set(point.metric, {
        unit: point.unit ?? '',
        points: [observation],
      });
    }
  }

  const bundles: DomainMetricBundle[] = [];
  for (const [metric, entry] of buckets.entries()) {
    entry.points.sort((a, b) => a.ts - b.ts);
    const finiteValues: number[] = [];
    let nullCount = 0;
    for (const point of entry.points) {
      if (point.value === null) {
        nullCount += 1;
      } else {
        finiteValues.push(point.value);
      }
    }
    const baseStats = computeMrtgStats(finiteValues);
    bundles.push({
      metric,
      unit: entry.unit,
      points: entry.points,
      stats: {
        ...baseStats,
        observedCount: finiteValues.length,
        nullCount,
        unit: entry.unit,
      },
    });
  }

  bundles.sort((a, b) => a.metric.localeCompare(b.metric));
  return bundles;
}

export function resolveCombinedDomainAvailability(
  telemetry: OpsTelemetryResponse | null,
  analytics: OpsAnalyticsResponse | null,
): AvailabilityState {
  if (!telemetry && !analytics) return 'unavailable';
  if (telemetry && !analytics) return telemetry.availability;
  if (!telemetry && analytics) return analytics.availability;

  const a = telemetry!.availability;
  const b = analytics!.availability;

  if (a === 'standalone_na' && b === 'standalone_na') return 'standalone_na';
  if (
    (a === 'standalone_na' && b === 'unavailable') ||
    (b === 'standalone_na' && a === 'unavailable')
  ) {
    return 'standalone_na';
  }
  if (a === 'unavailable' && b === 'unavailable') return 'unavailable';
  if (a === 'degraded' || b === 'degraded') return 'degraded';
  if (a === 'unavailable' || b === 'unavailable') return 'degraded';
  if (a === 'standalone_na' || b === 'standalone_na') return 'degraded';
  return 'available';
}

function mapFindingToInsight(finding: AnalyticsFinding): DomainInsight {
  return {
    id: finding.id,
    severity: finding.severity,
    title: finding.title,
    detail: finding.detail,
    metric: finding.metric,
    observed: finding.observed,
    threshold: finding.threshold,
    recommendation: finding.recommendation,
  };
}

function hasSummaryValues(summary: Record<string, unknown>): boolean {
  return Object.values(summary).some((v) => v !== undefined && v !== null);
}

export function buildDomainInsightsReport<TSummary, TAnalyticsSummary>(params: {
  domain: OpsDomain;
  telemetry: OpsTelemetryResponse | null;
  analytics: OpsAnalyticsResponse | null;
  parseTelemetrySummary: (raw: Record<string, unknown> | undefined) => TSummary;
  parseAnalyticsSummary: (raw: Record<string, unknown> | undefined) => TAnalyticsSummary;
  deriveExtraInsights?: (context: {
    telemetrySummary: TSummary;
    analyticsSummary: TAnalyticsSummary;
    findingMetrics: Set<string>;
  }) => DomainInsight[];
}): DomainInsightsReport<TSummary, TAnalyticsSummary> {
  const {
    domain,
    telemetry,
    analytics,
    parseTelemetrySummary,
    parseAnalyticsSummary,
    deriveExtraInsights,
  } = params;

  const availability = resolveCombinedDomainAvailability(telemetry, analytics);
  const reasonParts: string[] = [];
  if (telemetry?.reason) reasonParts.push(telemetry.reason);
  if (analytics?.reason && analytics.reason !== telemetry?.reason) {
    reasonParts.push(analytics.reason);
  }
  const reason = reasonParts.length > 0 ? reasonParts.join(' · ') : null;

  const telemetrySummary = parseTelemetrySummary(telemetry?.summary);
  const analyticsSummary = parseAnalyticsSummary(analytics?.summary);

  const bundles = telemetry ? groupDomainSeries(telemetry.series) : [];
  const metricStats: Record<string, DomainSeriesStats> = {};
  for (const bundle of bundles) {
    metricStats[bundle.metric] = bundle.stats;
  }

  const insights: DomainInsight[] = [];
  const seenIds = new Set<string>();
  const findingMetrics = new Set<string>();

  if (analytics) {
    for (const finding of analytics.findings) {
      if (seenIds.has(finding.id)) continue;
      seenIds.add(finding.id);
      if (finding.metric) findingMetrics.add(finding.metric);
      insights.push(mapFindingToInsight(finding));
    }
  }

  const isOperational = availability === 'available' || availability === 'degraded';
  if (isOperational && deriveExtraInsights) {
    const derived = deriveExtraInsights({
      telemetrySummary,
      analyticsSummary,
      findingMetrics,
    });
    for (const item of derived) {
      if (seenIds.has(item.id)) continue;
      seenIds.add(item.id);
      insights.push(item);
    }
  }

  insights.sort((a, b) => {
    const rankDiff = SEVERITY_RANK[a.severity] - SEVERITY_RANK[b.severity];
    if (rankDiff !== 0) return rankDiff;
    return a.id.localeCompare(b.id);
  });

  const severityCounts = { critical: 0, warning: 0, info: 0 };
  for (const item of insights) {
    severityCounts[item.severity] += 1;
  }

  const hasRealData =
    (telemetry !== null &&
      (telemetry.series.length > 0 || hasSummaryValues(telemetry.summary))) ||
    (analytics !== null &&
      (analytics.findings.length > 0 || hasSummaryValues(analytics.summary)));

  return {
    domain,
    availability,
    reason,
    nodeId: telemetry?.nodeId ?? analytics?.nodeId ?? 'local',
    window: telemetry?.window ?? analytics?.window ?? '1h',
    telemetrySummary,
    analyticsSummary,
    metricStats,
    severityCounts,
    insights,
    hasRealData,
  };
}
