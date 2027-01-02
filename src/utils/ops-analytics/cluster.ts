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

export const ClusterTelemetrySummarySchema = z.object({
  nodeCount: z.number().int().nonnegative().nullable().optional(),
  onlineNodeCount: z.number().int().nonnegative().nullable().optional(),
  quorumHealthy: z.boolean().nullable().optional(),
  quorumVotes: z.number().int().nonnegative().nullable().optional(),
  quorumExpectedVotes: z.number().int().nonnegative().nullable().optional(),
  totalVcpus: z.number().finite().nonnegative().nullable().optional(),
  allocatedVcpus: z.number().finite().nonnegative().nullable().optional(),
  totalMemoryGb: z.number().finite().nonnegative().nullable().optional(),
  usedMemoryGb: z.number().finite().nonnegative().nullable().optional(),
  totalStorageGb: z.number().finite().nonnegative().nullable().optional(),
  usedStorageGb: z.number().finite().nonnegative().nullable().optional(),
  maintenanceNodeCount: z.number().int().nonnegative().nullable().optional(),
  cpuAvgPct: z.number().finite().nonnegative().nullable().optional(),
  memoryAvgPct: z.number().finite().nonnegative().nullable().optional(),
});
export type ClusterTelemetrySummary = z.infer<typeof ClusterTelemetrySummarySchema>;

export const ClusterAnalyticsSummarySchema = z.object({
  healthyNodes: z.number().int().nonnegative().nullable().optional(),
  degradedNodes: z.number().int().nonnegative().nullable().optional(),
  offlineNodes: z.number().int().nonnegative().nullable().optional(),
  criticalCount: z.number().int().nonnegative().nullable().optional(),
  warningCount: z.number().int().nonnegative().nullable().optional(),
  infoCount: z.number().int().nonnegative().nullable().optional(),
  capacityPressurePct: z.number().finite().nonnegative().nullable().optional(),
  imbalanceScore: z.number().finite().nonnegative().nullable().optional(),
});
export type ClusterAnalyticsSummary = z.infer<typeof ClusterAnalyticsSummarySchema>;

export interface ClusterTimedObservation {
  ts: number;
  timestamp: string;
  value: number | null;
}

export interface ClusterSeriesStats extends MrtgStats {
  observedCount: number;
  nullCount: number;
  unit: string;
}

export interface ClusterMetricBundle {
  metric: string;
  unit: string;
  points: ClusterTimedObservation[];
  stats: ClusterSeriesStats;
}

export interface ClusterInsight {
  id: string;
  severity: AnalyticsSeverity;
  title: string;
  detail: string;
  metric?: string;
  observed?: number | null;
  threshold?: number | null;
  recommendation?: string;
}

export interface ClusterInsightsReport {
  availability: AvailabilityState;
  reason: string | null;
  nodeId: string;
  window: OpsWindow;
  telemetrySummary: ClusterTelemetrySummary;
  analyticsSummary: ClusterAnalyticsSummary;
  metricStats: Record<string, ClusterSeriesStats>;
  severityCounts: {
    critical: number;
    warning: number;
    info: number;
  };
  insights: ClusterInsight[];
  hasRealData: boolean;
}

const SEVERITY_RANK: Record<AnalyticsSeverity, number> = {
  critical: 0,
  warning: 1,
  info: 2,
};

export function fetchClusterTelemetry(
  window: OpsWindow,
  options?: OpsFetchOptions,
): Promise<OpsTelemetryResponse> {
  return fetchOpsTelemetry('cluster', window, options);
}

export function fetchClusterAnalytics(
  window: OpsWindow,
  options?: OpsFetchOptions,
): Promise<OpsAnalyticsResponse> {
  return fetchOpsAnalytics('cluster', window, options);
}

export function parseClusterTelemetrySummary(
  summary: Record<string, unknown> | undefined,
): ClusterTelemetrySummary {
  if (!summary) return {};
  const parsed = ClusterTelemetrySummarySchema.safeParse(summary);
  return parsed.success ? parsed.data : {};
}

export function parseClusterAnalyticsSummary(
  summary: Record<string, unknown> | undefined,
): ClusterAnalyticsSummary {
  if (!summary) return {};
  const parsed = ClusterAnalyticsSummarySchema.safeParse(summary);
  return parsed.success ? parsed.data : {};
}

export function groupClusterSeries(series: readonly SeriesPoint[]): ClusterMetricBundle[] {
  const buckets = new Map<string, { unit: string; points: ClusterTimedObservation[] }>();

  for (const point of series) {
    const ts = Date.parse(point.timestamp);
    if (!Number.isFinite(ts)) continue;
    const existing = buckets.get(point.metric);
    const observation: ClusterTimedObservation = {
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

  const bundles: ClusterMetricBundle[] = [];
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

function mapFindingToInsight(finding: AnalyticsFinding): ClusterInsight {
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
 * Derives deterministic cluster insights strictly from real telemetry snapshots
 * and backend analytics findings without fabricating missing metrics.
 */
export function deriveClusterInsights(
  telemetry: OpsTelemetryResponse | null,
  analytics: OpsAnalyticsResponse | null,
): ClusterInsightsReport {
  const availability = resolveCombinedAvailability(telemetry, analytics);
  const reasonParts: string[] = [];
  if (telemetry?.reason) reasonParts.push(telemetry.reason);
  if (analytics?.reason && analytics.reason !== telemetry?.reason) {
    reasonParts.push(analytics.reason);
  }
  const reason = reasonParts.length > 0 ? reasonParts.join(' · ') : null;

  const telemetrySummary = parseClusterTelemetrySummary(telemetry?.summary);
  const analyticsSummary = parseClusterAnalyticsSummary(analytics?.summary);

  const bundles = telemetry ? groupClusterSeries(telemetry.series) : [];
  const metricStats: Record<string, ClusterSeriesStats> = {};
  for (const bundle of bundles) {
    metricStats[bundle.metric] = bundle.stats;
  }

  const insights: ClusterInsight[] = [];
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
    if (telemetrySummary.quorumHealthy === false && !findingMetrics.has('quorum_healthy')) {
      insights.push({
        id: 'derived-quorum-unhealthy',
        severity: 'critical',
        title: 'Cluster quorum is unhealthy',
        detail: 'Reported quorum health flag is false. Guest failover and consensus operations are impaired.',
        metric: 'quorum_healthy',
        observed: telemetrySummary.quorumVotes ?? null,
        threshold: telemetrySummary.quorumExpectedVotes ?? null,
        recommendation: 'Verify corosync ring connectivity and restore missing voting nodes.',
      });
    }

    if (
      typeof telemetrySummary.nodeCount === 'number' &&
      typeof telemetrySummary.onlineNodeCount === 'number' &&
      telemetrySummary.onlineNodeCount < telemetrySummary.nodeCount &&
      !findingMetrics.has('online_nodes')
    ) {
      const offline = telemetrySummary.nodeCount - telemetrySummary.onlineNodeCount;
      insights.push({
        id: 'derived-nodes-offline',
        severity: offline >= telemetrySummary.nodeCount / 2 ? 'critical' : 'warning',
        title: `${offline} cluster node${offline === 1 ? '' : 's'} not online`,
        detail: `${telemetrySummary.onlineNodeCount} of ${telemetrySummary.nodeCount} registered cluster nodes are reporting online.`,
        metric: 'online_nodes',
        observed: telemetrySummary.onlineNodeCount,
        threshold: telemetrySummary.nodeCount,
        recommendation: 'Inspect node agent reachability, power state, and cluster network links.',
      });
    }

    if (
      typeof telemetrySummary.maintenanceNodeCount === 'number' &&
      telemetrySummary.maintenanceNodeCount > 0
    ) {
      insights.push({
        id: 'derived-nodes-maintenance',
        severity: 'info',
        title: `${telemetrySummary.maintenanceNodeCount} node${telemetrySummary.maintenanceNodeCount === 1 ? '' : 's'} in maintenance`,
        detail: 'Nodes placed in maintenance reduce available scheduling and failover capacity.',
        metric: 'maintenance_nodes',
        observed: telemetrySummary.maintenanceNodeCount,
        threshold: 0,
        recommendation: 'Exit maintenance mode after planned host work completes.',
      });
    }

    if (
      typeof telemetrySummary.totalMemoryGb === 'number' &&
      telemetrySummary.totalMemoryGb > 0 &&
      typeof telemetrySummary.usedMemoryGb === 'number' &&
      !findingMetrics.has('memory_pct')
    ) {
      const memPct = (telemetrySummary.usedMemoryGb / telemetrySummary.totalMemoryGb) * 100;
      if (memPct >= 85) {
        insights.push({
          id: 'derived-memory-pressure',
          severity: memPct >= 95 ? 'critical' : 'warning',
          title: 'Cluster memory utilization is elevated',
          detail: `Observed memory usage is ${memPct.toFixed(1)}% (${telemetrySummary.usedMemoryGb.toFixed(1)} of ${telemetrySummary.totalMemoryGb.toFixed(1)} GiB).`,
          metric: 'memory_pct',
          observed: Number(memPct.toFixed(1)),
          threshold: memPct >= 95 ? 95 : 85,
          recommendation: 'Rebalance workloads or reclaim memory headroom before admitting new guests.',
        });
      }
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
