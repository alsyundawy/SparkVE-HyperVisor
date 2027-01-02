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

export const MigrationTelemetrySummarySchema = z.object({
  queuedPlans: z.number().int().nonnegative().nullable().optional(),
  activeTransfers: z.number().int().nonnegative().nullable().optional(),
  completedCount: z.number().int().nonnegative().nullable().optional(),
  failedCount: z.number().int().nonnegative().nullable().optional(),
  avgThroughputMbps: z.number().finite().nonnegative().nullable().optional(),
  avgCutoverSec: z.number().finite().nonnegative().nullable().optional(),
  tlsEnforced: z.boolean().nullable().optional(),
});
export type MigrationTelemetrySummary = z.infer<typeof MigrationTelemetrySummarySchema>;

export const MigrationAnalyticsSummarySchema = z.object({
  preflightBlockers: z.number().int().nonnegative().nullable().optional(),
  retryRatePct: z.number().finite().nonnegative().nullable().optional(),
  estimatedQueueHours: z.number().finite().nonnegative().nullable().optional(),
  criticalCount: z.number().int().nonnegative().nullable().optional(),
  warningCount: z.number().int().nonnegative().nullable().optional(),
  infoCount: z.number().int().nonnegative().nullable().optional(),
});
export type MigrationAnalyticsSummary = z.infer<typeof MigrationAnalyticsSummarySchema>;

export type MigrationInsightsReport = DomainInsightsReport<
  MigrationTelemetrySummary,
  MigrationAnalyticsSummary
>;

export function fetchMigrationTelemetry(
  window: OpsWindow,
  options?: OpsFetchOptions,
): Promise<OpsTelemetryResponse> {
  return fetchOpsTelemetry('migration', window, options);
}

export function fetchMigrationAnalytics(
  window: OpsWindow,
  options?: OpsFetchOptions,
): Promise<OpsAnalyticsResponse> {
  return fetchOpsAnalytics('migration', window, options);
}

export function parseMigrationTelemetrySummary(
  summary: Record<string, unknown> | undefined,
): MigrationTelemetrySummary {
  if (!summary) return {};
  const parsed = MigrationTelemetrySummarySchema.safeParse(summary);
  return parsed.success ? parsed.data : {};
}

export function parseMigrationAnalyticsSummary(
  summary: Record<string, unknown> | undefined,
): MigrationAnalyticsSummary {
  if (!summary) return {};
  const parsed = MigrationAnalyticsSummarySchema.safeParse(summary);
  return parsed.success ? parsed.data : {};
}

export const groupMigrationSeries: typeof groupDomainSeries = groupDomainSeries;
export type MigrationMetricBundle = DomainMetricBundle;

export function deriveMigrationInsights(
  telemetry: OpsTelemetryResponse | null,
  analytics: OpsAnalyticsResponse | null,
): MigrationInsightsReport {
  return buildDomainInsightsReport({
    domain: 'migration',
    telemetry,
    analytics,
    parseTelemetrySummary: parseMigrationTelemetrySummary,
    parseAnalyticsSummary: parseMigrationAnalyticsSummary,
    deriveExtraInsights: ({ telemetrySummary, analyticsSummary, findingMetrics }) => {
      const items: DomainInsight[] = [];
      if (telemetrySummary.tlsEnforced === false && !findingMetrics.has('migration_tls')) {
        items.push({
          id: 'derived-migration-tls-disabled',
          severity: 'critical',
          title: 'Migration TLS enforcement is disabled',
          detail: 'Live VM migration traffic must use qemu+tls:// rather than plaintext tcp://.',
          metric: 'migration_tls',
          recommendation: 'Provision mTLS certificates and re-run live TLS migration preflight checks.',
        });
      }
      if (
        typeof telemetrySummary.failedCount === 'number' &&
        telemetrySummary.failedCount > 0 &&
        !findingMetrics.has('migration_failures')
      ) {
        items.push({
          id: 'derived-migration-failures',
          severity: 'warning',
          title: `${telemetrySummary.failedCount} migration job${telemetrySummary.failedCount === 1 ? '' : 's'} failed`,
          detail: 'One or more conversion or live transfer jobs exited with errors in the active window.',
          metric: 'migration_failures',
          observed: telemetrySummary.failedCount,
          threshold: 0,
          recommendation: 'Inspect preflight memory headroom, CPU baseline flags, and storage reachability.',
        });
      }
      if (
        typeof analyticsSummary.preflightBlockers === 'number' &&
        analyticsSummary.preflightBlockers > 0 &&
        !findingMetrics.has('preflight_blockers')
      ) {
        items.push({
          id: 'derived-migration-blockers',
          severity: 'info',
          title: `${analyticsSummary.preflightBlockers} queued plan${analyticsSummary.preflightBlockers === 1 ? '' : 's'} have preflight blockers`,
          detail: 'Resolve CPU, RAM, or passthrough constraints prior to scheduling maintenance cutovers.',
          metric: 'preflight_blockers',
          observed: analyticsSummary.preflightBlockers,
          threshold: 0,
          recommendation: 'Open the Migration preflight check to inspect each blocker.',
        });
      }
      return items;
    },
  });
}
