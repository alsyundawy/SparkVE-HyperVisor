import { z } from 'zod';
import { computeMrtgStats, type MrtgStats } from '../lttb';
import {
  fetchOpsAnalytics,
  fetchOpsTelemetry,
  type AnalyticsFinding,
  type AnalyticsSeverity,
  type AvailabilityState,
  type OpsAnalyticsResponse,
  type OpsFetchOptions,
  type OpsTelemetryResponse,
  type OpsWindow,
  type SeriesPoint,
} from './contract';

export const ClusterOpsTelemetrySummarySchema = z.object({
  haAdmissionAdmitted: z.boolean().nullable().optional(),
  haFreeAfterFailureGb: z.number().finite().nullable().optional(),
  fenceReady: z.boolean().nullable().optional(),
  watchdogAvailable: z.boolean().nullable().optional(),
  drsRecommendationCount: z.number().int().nonnegative().nullable().optional(),
  drsMode: z.string().min(1).nullable().optional(),
  reconcileDriftCount: z.number().int().nonnegative().nullable().optional(),
  reconcileDesiredCount: z.number().int().nonnegative().nullable().optional(),
  reconcileObservedCount: z.number().int().nonnegative().nullable().optional(),
  upgradePendingCount: z.number().int().nonnegative().nullable().optional(),
  upgradeAllowed: z.boolean().nullable().optional(),
  outboxConfigured: z.boolean().nullable().optional(),
  outboxConnected: z.boolean().nullable().optional(),
  outboxUnpublishedCount: z.number().int().nonnegative().nullable().optional(),
  outboxDroppedCount: z.number().int().nonnegative().nullable().optional(),
  lastRtoSeconds: z.number().finite().nonnegative().nullable().optional(),
  lastRpoSeconds: z.number().finite().nonnegative().nullable().optional(),
});
export type ClusterOpsTelemetrySummary = z.infer<typeof ClusterOpsTelemetrySummarySchema>;

export const ClusterOpsAnalyticsSummarySchema = z.object({
  criticalCount: z.number().int().nonnegative().nullable().optional(),
  warningCount: z.number().int().nonnegative().nullable().optional(),
  infoCount: z.number().int().nonnegative().nullable().optional(),
  haCompliant: z.boolean().nullable().optional(),
  fencingCompliant: z.boolean().nullable().optional(),
  driftDetected: z.boolean().nullable().optional(),
  upgradeReady: z.boolean().nullable().optional(),
  lastRtoSeconds: z.number().finite().nonnegative().nullable().optional(),
  lastRpoSeconds: z.number().finite().nonnegative().nullable().optional(),
});
export type ClusterOpsAnalyticsSummary = z.infer<typeof ClusterOpsAnalyticsSummarySchema>;

export interface ClusterOpsTimedObservation {
  ts: number;
  timestamp: string;
  value: number | null;
}

export interface ClusterOpsSeriesStats extends MrtgStats {
  observedCount: number;
  nullCount: number;
  unit: string;
}

export interface ClusterOpsMetricBundle {
  metric: string;
  unit: string;
  points: ClusterOpsTimedObservation[];
  stats: ClusterOpsSeriesStats;
}

export interface ClusterOpsInsight {
  id: string;
  severity: AnalyticsSeverity;
  title: string;
  detail: string;
  metric?: string;
  observed?: number | null;
  threshold?: number | null;
  recommendation?: string;
}

export interface ClusterOpsInsightsReport {
  availability: AvailabilityState;
  reason: string | null;
  nodeId: string;
  window: OpsWindow;
  telemetrySummary: ClusterOpsTelemetrySummary;
  analyticsSummary: ClusterOpsAnalyticsSummary;
  metricStats: Record<string, ClusterOpsSeriesStats>;
  severityCounts: {
    critical: number;
    warning: number;
    info: number;
  };
  insights: ClusterOpsInsight[];
  hasRealData: boolean;
}

const SEVERITY_RANK: Record<AnalyticsSeverity, number> = {
  critical: 0,
  warning: 1,
  info: 2,
};

export function fetchClusterOpsTelemetry(
  window: OpsWindow,
  options?: OpsFetchOptions,
): Promise<OpsTelemetryResponse> {
  return fetchOpsTelemetry('cluster-ops', window, options);
}

export function fetchClusterOpsAnalytics(
  window: OpsWindow,
  options?: OpsFetchOptions,
): Promise<OpsAnalyticsResponse> {
  return fetchOpsAnalytics('cluster-ops', window, options);
}

export function parseClusterOpsTelemetrySummary(
  summary: Record<string, unknown> | undefined,
): ClusterOpsTelemetrySummary {
  if (!summary) return {};
  const parsed = ClusterOpsTelemetrySummarySchema.safeParse(summary);
  return parsed.success ? parsed.data : {};
}

export function parseClusterOpsAnalyticsSummary(
  summary: Record<string, unknown> | undefined,
): ClusterOpsAnalyticsSummary {
  if (!summary) return {};
  const parsed = ClusterOpsAnalyticsSummarySchema.safeParse(summary);
  return parsed.success ? parsed.data : {};
}

export function groupClusterOpsSeries(series: readonly SeriesPoint[]): ClusterOpsMetricBundle[] {
  const buckets = new Map<string, { unit: string; points: ClusterOpsTimedObservation[] }>();

  for (const point of series) {
    const ts = Date.parse(point.timestamp);
    if (!Number.isFinite(ts)) continue;
    const existing = buckets.get(point.metric);
    const observation: ClusterOpsTimedObservation = {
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

  const bundles: ClusterOpsMetricBundle[] = [];
  for (const [metric, entry] of buckets.entries()) {
    entry.points.sort((a, b) => a.ts - b.ts);
    const finiteValues: number[] = [];
    let nullCount = 0;
    for (const p of entry.points) {
      if (p.value === null) {
        nullCount += 1;
      } else {
        finiteValues.push(p.value);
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

function resolveCombinedAvailability(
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

function mapFindingToInsight(finding: AnalyticsFinding): ClusterOpsInsight {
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

/**
 * Derives deterministic cluster operations insights (HA admission, fencing,
 * DRS advice, reconciliation drift, rolling upgrades, outbox health) strictly
 * from real telemetry snapshots and findings without fabricating missing metrics.
 */
export function deriveClusterOpsInsights(
  telemetry: OpsTelemetryResponse | null,
  analytics: OpsAnalyticsResponse | null,
): ClusterOpsInsightsReport {
  const availability = resolveCombinedAvailability(telemetry, analytics);
  const reasonParts: string[] = [];
  if (telemetry?.reason) reasonParts.push(telemetry.reason);
  if (analytics?.reason && analytics.reason !== telemetry?.reason) {
    reasonParts.push(analytics.reason);
  }
  const reason = reasonParts.length > 0 ? reasonParts.join(' · ') : null;

  const telemetrySummary = parseClusterOpsTelemetrySummary(telemetry?.summary);
  const analyticsSummary = parseClusterOpsAnalyticsSummary(analytics?.summary);

  const bundles = telemetry ? groupClusterOpsSeries(telemetry.series) : [];
  const metricStats: Record<string, ClusterOpsSeriesStats> = {};
  for (const bundle of bundles) {
    metricStats[bundle.metric] = bundle.stats;
  }

  const insights: ClusterOpsInsight[] = [];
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
  if (isOperational) {
    if (telemetrySummary.haAdmissionAdmitted === false && !findingMetrics.has('ha_admission')) {
      insights.push({
        id: 'derived-ha-admission-blocked',
        severity: 'critical',
        title: 'HA admission check failed',
        detail: 'Cluster capacity does not satisfy the configured host-failure failover reserve.',
        metric: 'ha_admission',
        observed: telemetrySummary.haFreeAfterFailureGb ?? null,
        threshold: 0,
        recommendation: 'Free guest memory headroom or add healthy compute nodes before deploying HA workloads.',
      });
    }

    if (telemetrySummary.fenceReady === false && !findingMetrics.has('fence_ready')) {
      insights.push({
        id: 'derived-fencing-not-ready',
        severity: 'warning',
        title: 'STONITH / fencing readiness is incomplete',
        detail: 'One or more fencing prerequisites (IPMI/BMC or hardware watchdog) reported unready.',
        metric: 'fence_ready',
        observed: null,
        threshold: null,
        recommendation: 'Verify out-of-band BMC credentials and watchdog device health.',
      });
    }

    if (
      typeof telemetrySummary.reconcileDriftCount === 'number' &&
      telemetrySummary.reconcileDriftCount > 0 &&
      !findingMetrics.has('reconcile_drift')
    ) {
      insights.push({
        id: 'derived-reconcile-drift',
        severity: 'warning',
        title: `${telemetrySummary.reconcileDriftCount} reconciliation drift item${telemetrySummary.reconcileDriftCount === 1 ? '' : 's'} detected`,
        detail: 'Observed workload state differs from desired cluster specification.',
        metric: 'reconcile_drift',
        observed: telemetrySummary.reconcileDriftCount,
        threshold: 0,
        recommendation: 'Review pending reconciliation actions before triggering convergence.',
      });
    }

    if (
      telemetrySummary.outboxConfigured === true &&
      telemetrySummary.outboxConnected === false &&
      !findingMetrics.has('outbox_connected')
    ) {
      insights.push({
        id: 'derived-outbox-disconnected',
        severity: 'warning',
        title: 'Event outbox relay is disconnected',
        detail: 'Configured cluster event relay is currently offline; unpublished events may accumulate.',
        metric: 'outbox_connected',
        observed: telemetrySummary.outboxUnpublishedCount ?? null,
        threshold: 0,
        recommendation: 'Inspect event hub connectivity and retry pending outbox dispatch.',
      });
    }

    if (
      typeof telemetrySummary.outboxDroppedCount === 'number' &&
      telemetrySummary.outboxDroppedCount > 0
    ) {
      insights.push({
        id: 'derived-outbox-dropped',
        severity: 'warning',
        title: `${telemetrySummary.outboxDroppedCount} hub event${telemetrySummary.outboxDroppedCount === 1 ? '' : 's'} dropped`,
        detail: 'The cluster event hub reported dropped messages within the selected window.',
        metric: 'outbox_dropped',
        observed: telemetrySummary.outboxDroppedCount,
        threshold: 0,
        recommendation: 'Investigate slow subscribers or increase hub buffer headroom.',
      });
    }

    if (telemetrySummary.upgradeAllowed === false && !findingMetrics.has('upgrade_allowed')) {
      insights.push({
        id: 'derived-upgrade-blocked',
        severity: 'warning',
        title: 'Rolling upgrade gate is blocked',
        detail: 'Current cluster health or quorum policy prevents rolling host upgrades.',
        metric: 'upgrade_allowed',
        observed: telemetrySummary.upgradePendingCount ?? null,
        threshold: null,
        recommendation: 'Resolve degraded nodes or HA admission failures before starting upgrades.',
      });
    }

    if (
      typeof telemetrySummary.drsRecommendationCount === 'number' &&
      telemetrySummary.drsRecommendationCount > 0
    ) {
      insights.push({
        id: 'derived-drs-recommendations',
        severity: 'info',
        title: `${telemetrySummary.drsRecommendationCount} placement recommendation${telemetrySummary.drsRecommendationCount === 1 ? '' : 's'} available`,
        detail: `Scheduler placement analysis (${telemetrySummary.drsMode ?? 'advisory'}) identified balance improvements.`,
        metric: 'drs_recommendations',
        observed: telemetrySummary.drsRecommendationCount,
        threshold: 0,
        recommendation: 'Review DRS migration recommendations during a low-traffic window.',
      });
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
