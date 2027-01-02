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

export const ProxmoxTelemetrySummarySchema = z.object({
  apiConnected: z.boolean().nullable().optional(),
  savedConnections: z.number().int().nonnegative().nullable().optional(),
  clusterNodes: z.number().int().nonnegative().nullable().optional(),
  quorate: z.boolean().nullable().optional(),
  discoveredGuests: z.number().int().nonnegative().nullable().optional(),
  pendingVmaImports: z.number().int().nonnegative().nullable().optional(),
  apiLatencyP95Ms: z.number().finite().nonnegative().nullable().optional(),
});
export type ProxmoxTelemetrySummary = z.infer<typeof ProxmoxTelemetrySummarySchema>;

export const ProxmoxAnalyticsSummarySchema = z.object({
  staleBackups: z.number().int().nonnegative().nullable().optional(),
  corosyncRingErrors: z.number().int().nonnegative().nullable().optional(),
  storageOvercommitPct: z.number().finite().nonnegative().nullable().optional(),
  criticalCount: z.number().int().nonnegative().nullable().optional(),
  warningCount: z.number().int().nonnegative().nullable().optional(),
  infoCount: z.number().int().nonnegative().nullable().optional(),
});
export type ProxmoxAnalyticsSummary = z.infer<typeof ProxmoxAnalyticsSummarySchema>;

export type ProxmoxInsightsReport = DomainInsightsReport<
  ProxmoxTelemetrySummary,
  ProxmoxAnalyticsSummary
>;

export function fetchProxmoxTelemetry(
  window: OpsWindow,
  options?: OpsFetchOptions,
): Promise<OpsTelemetryResponse> {
  return fetchOpsTelemetry('proxmox', window, options);
}

export function fetchProxmoxAnalytics(
  window: OpsWindow,
  options?: OpsFetchOptions,
): Promise<OpsAnalyticsResponse> {
  return fetchOpsAnalytics('proxmox', window, options);
}

export function parseProxmoxTelemetrySummary(
  summary: Record<string, unknown> | undefined,
): ProxmoxTelemetrySummary {
  if (!summary) return {};
  const parsed = ProxmoxTelemetrySummarySchema.safeParse(summary);
  return parsed.success ? parsed.data : {};
}

export function parseProxmoxAnalyticsSummary(
  summary: Record<string, unknown> | undefined,
): ProxmoxAnalyticsSummary {
  if (!summary) return {};
  const parsed = ProxmoxAnalyticsSummarySchema.safeParse(summary);
  return parsed.success ? parsed.data : {};
}

export const groupProxmoxSeries: typeof groupDomainSeries = groupDomainSeries;
export type ProxmoxMetricBundle = DomainMetricBundle;

export function deriveProxmoxInsights(
  telemetry: OpsTelemetryResponse | null,
  analytics: OpsAnalyticsResponse | null,
): ProxmoxInsightsReport {
  return buildDomainInsightsReport({
    domain: 'proxmox',
    telemetry,
    analytics,
    parseTelemetrySummary: parseProxmoxTelemetrySummary,
    parseAnalyticsSummary: parseProxmoxAnalyticsSummary,
    deriveExtraInsights: ({ telemetrySummary, analyticsSummary, findingMetrics }) => {
      const items: DomainInsight[] = [];
      if (telemetrySummary.quorate === false && !findingMetrics.has('proxmox_quorum')) {
        items.push({
          id: 'derived-proxmox-not-quorate',
          severity: 'critical',
          title: 'Remote Proxmox VE cluster is not quorate',
          detail: 'Proxmox VE API reported quorum loss on the connected cluster endpoint.',
          metric: 'proxmox_quorum',
          recommendation: 'Verify corosync links and node membership on the source Proxmox cluster before migrating guests.',
        });
      }
      if (
        typeof analyticsSummary.corosyncRingErrors === 'number' &&
        analyticsSummary.corosyncRingErrors > 0 &&
        !findingMetrics.has('corosync_ring_errors')
      ) {
        items.push({
          id: 'derived-proxmox-ring-errors',
          severity: 'warning',
          title: `${analyticsSummary.corosyncRingErrors} corosync ring error${analyticsSummary.corosyncRingErrors === 1 ? '' : 's'} observed`,
          detail: 'Network jitter or packet drops detected across source Proxmox cluster links.',
          metric: 'corosync_ring_errors',
          observed: analyticsSummary.corosyncRingErrors,
          threshold: 0,
          recommendation: 'Inspect MTU consistency and link redundancy before large vzdump transfers.',
        });
      }
      if (
        typeof analyticsSummary.staleBackups === 'number' &&
        analyticsSummary.staleBackups > 0 &&
        !findingMetrics.has('stale_backups')
      ) {
        items.push({
          id: 'derived-proxmox-stale-backups',
          severity: 'info',
          title: `${analyticsSummary.staleBackups} guest${analyticsSummary.staleBackups === 1 ? '' : 's'} lack fresh vzdump backups`,
          detail: 'Capture verified VMA backups before initiating cross-hypervisor cutovers.',
          metric: 'stale_backups',
          observed: analyticsSummary.staleBackups,
          threshold: 0,
          recommendation: 'Run a fresh vzdump archive and inspect it in SparkVE Archive Inspector.',
        });
      }
      return items;
    },
  });
}
