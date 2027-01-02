import { z } from 'zod';
import {
  fetchOpsAnalytics,
  fetchOpsTelemetry,
  type OpsAnalyticsResponse,
  type OpsFetchOptions,
  type OpsTelemetryResponse,
  type OpsWindow,
} from './contract';
import {
  buildDomainInsightsReport,
  groupDomainSeries,
  type DomainInsight,
  type DomainInsightsReport,
  type DomainMetricBundle,
} from './domain-helpers';

export const VMwareTelemetrySummarySchema = z.object({
  vcenterConnected: z.boolean().nullable().optional(),
  savedConnections: z.number().int().nonnegative().nullable().optional(),
  discoveredHosts: z.number().int().nonnegative().nullable().optional(),
  discoveredVms: z.number().int().nonnegative().nullable().optional(),
  pendingConversions: z.number().int().nonnegative().nullable().optional(),
  apiLatencyP95Ms: z.number().finite().nonnegative().nullable().optional(),
  datastoreFreePct: z.number().finite().nonnegative().nullable().optional(),
});
export type VMwareTelemetrySummary = z.infer<typeof VMwareTelemetrySummarySchema>;

export const VMwareAnalyticsSummarySchema = z.object({
  agedSnapshots: z.number().int().nonnegative().nullable().optional(),
  v2vIncompatibleVms: z.number().int().nonnegative().nullable().optional(),
  authErrorCount: z.number().int().nonnegative().nullable().optional(),
  criticalCount: z.number().int().nonnegative().nullable().optional(),
  warningCount: z.number().int().nonnegative().nullable().optional(),
  infoCount: z.number().int().nonnegative().nullable().optional(),
});
export type VMwareAnalyticsSummary = z.infer<typeof VMwareAnalyticsSummarySchema>;

export type VMwareInsightsReport = DomainInsightsReport<
  VMwareTelemetrySummary,
  VMwareAnalyticsSummary
>;

export function fetchVMwareTelemetry(
  window: OpsWindow,
  options?: OpsFetchOptions,
): Promise<OpsTelemetryResponse> {
  return fetchOpsTelemetry('vmware', window, options);
}

export function fetchVMwareAnalytics(
  window: OpsWindow,
  options?: OpsFetchOptions,
): Promise<OpsAnalyticsResponse> {
  return fetchOpsAnalytics('vmware', window, options);
}

export function parseVMwareTelemetrySummary(
  summary: Record<string, unknown> | undefined,
): VMwareTelemetrySummary {
  if (!summary) return {};
  const parsed = VMwareTelemetrySummarySchema.safeParse(summary);
  return parsed.success ? parsed.data : {};
}

export function parseVMwareAnalyticsSummary(
  summary: Record<string, unknown> | undefined,
): VMwareAnalyticsSummary {
  if (!summary) return {};
  const parsed = VMwareAnalyticsSummarySchema.safeParse(summary);
  return parsed.success ? parsed.data : {};
}

export const groupVMwareSeries: typeof groupDomainSeries = groupDomainSeries;
export type VMwareMetricBundle = DomainMetricBundle;

export function deriveVMwareInsights(
  telemetry: OpsTelemetryResponse | null,
  analytics: OpsAnalyticsResponse | null,
): VMwareInsightsReport {
  return buildDomainInsightsReport({
    domain: 'vmware',
    telemetry,
    analytics,
    parseTelemetrySummary: parseVMwareTelemetrySummary,
    parseAnalyticsSummary: parseVMwareAnalyticsSummary,
    deriveExtraInsights: ({ telemetrySummary, analyticsSummary, findingMetrics }) => {
      const items: DomainInsight[] = [];
      if (
        typeof telemetrySummary.datastoreFreePct === 'number' &&
        telemetrySummary.datastoreFreePct <= 15 &&
        !findingMetrics.has('vmware_datastore_free_pct')
      ) {
        items.push({
          id: 'derived-vmware-datastore-low',
          severity: telemetrySummary.datastoreFreePct <= 5 ? 'critical' : 'warning',
          title: 'vSphere datastore free headroom is low',
          detail: `Lowest observed datastore free space is ${telemetrySummary.datastoreFreePct.toFixed(1)}%.`,
          metric: 'vmware_datastore_free_pct',
          observed: Number(telemetrySummary.datastoreFreePct.toFixed(1)),
          threshold: 15,
          recommendation: 'Consolidate old snapshots or migrate workloads before starting virt-v2v exports.',
        });
      }
      if (
        typeof analyticsSummary.agedSnapshots === 'number' &&
        analyticsSummary.agedSnapshots > 0 &&
        !findingMetrics.has('aged_snapshots')
      ) {
        items.push({
          id: 'derived-vmware-aged-snapshots',
          severity: 'warning',
          title: `${analyticsSummary.agedSnapshots} aged ESXi snapshot${analyticsSummary.agedSnapshots === 1 ? '' : 's'} found`,
          detail: 'Snapshots older than policy slow v2v conversion and increase delta disk overhead.',
          metric: 'aged_snapshots',
          observed: analyticsSummary.agedSnapshots,
          threshold: 0,
          recommendation: 'Consolidate or remove stale snapshots prior to cutover.',
        });
      }
      return items;
    },
  });
}
