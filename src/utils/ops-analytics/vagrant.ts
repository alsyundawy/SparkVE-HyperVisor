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

export const VagrantTelemetrySummarySchema = z.object({
  cliAvailable: z.boolean().nullable().optional(),
  provider: z.string().nullable().optional(),
  runningEnvironments: z.number().int().nonnegative().nullable().optional(),
  suspendedEnvironments: z.number().int().nonnegative().nullable().optional(),
  savedPlans: z.number().int().nonnegative().nullable().optional(),
  cachedBoxCount: z.number().int().nonnegative().nullable().optional(),
  cachedBoxesGb: z.number().finite().nonnegative().nullable().optional(),
});
export type VagrantTelemetrySummary = z.infer<typeof VagrantTelemetrySummarySchema>;

export const VagrantAnalyticsSummarySchema = z.object({
  staleEnvironments: z.number().int().nonnegative().nullable().optional(),
  configDriftCount: z.number().int().nonnegative().nullable().optional(),
  outdatedBoxCount: z.number().int().nonnegative().nullable().optional(),
  criticalCount: z.number().int().nonnegative().nullable().optional(),
  warningCount: z.number().int().nonnegative().nullable().optional(),
  infoCount: z.number().int().nonnegative().nullable().optional(),
});
export type VagrantAnalyticsSummary = z.infer<typeof VagrantAnalyticsSummarySchema>;

export type VagrantInsightsReport = DomainInsightsReport<VagrantTelemetrySummary, VagrantAnalyticsSummary>;

export function fetchVagrantTelemetry(
  window: OpsWindow,
  options?: OpsFetchOptions,
): Promise<OpsTelemetryResponse> {
  return fetchOpsTelemetry('vagrant', window, options);
}

export function fetchVagrantAnalytics(
  window: OpsWindow,
  options?: OpsFetchOptions,
): Promise<OpsAnalyticsResponse> {
  return fetchOpsAnalytics('vagrant', window, options);
}

export function parseVagrantTelemetrySummary(
  summary: Record<string, unknown> | undefined,
): VagrantTelemetrySummary {
  if (!summary) return {};
  const parsed = VagrantTelemetrySummarySchema.safeParse(summary);
  return parsed.success ? parsed.data : {};
}

export function parseVagrantAnalyticsSummary(
  summary: Record<string, unknown> | undefined,
): VagrantAnalyticsSummary {
  if (!summary) return {};
  const parsed = VagrantAnalyticsSummarySchema.safeParse(summary);
  return parsed.success ? parsed.data : {};
}

export const groupVagrantSeries: typeof groupDomainSeries = groupDomainSeries;
export type VagrantMetricBundle = DomainMetricBundle;

export function deriveVagrantInsights(
  telemetry: OpsTelemetryResponse | null,
  analytics: OpsAnalyticsResponse | null,
): VagrantInsightsReport {
  return buildDomainInsightsReport({
    domain: 'vagrant',
    telemetry,
    analytics,
    parseTelemetrySummary: parseVagrantTelemetrySummary,
    parseAnalyticsSummary: parseVagrantAnalyticsSummary,
    deriveExtraInsights: ({ analyticsSummary, findingMetrics }) => {
      const items: DomainInsight[] = [];
      if (
        typeof analyticsSummary.configDriftCount === 'number' &&
        analyticsSummary.configDriftCount > 0 &&
        !findingMetrics.has('vagrant_drift')
      ) {
        items.push({
          id: 'derived-vagrant-drift',
          severity: 'warning',
          title: `${analyticsSummary.configDriftCount} Vagrant environment${analyticsSummary.configDriftCount === 1 ? '' : 's'} drifted`,
          detail: 'Observed libvirt/guest definitions differ from persisted Vagrantfile plans.',
          metric: 'vagrant_drift',
          observed: analyticsSummary.configDriftCount,
          threshold: 0,
          recommendation: 'Review bridge/IPAM mappings and re-provision affected dev environments.',
        });
      }
      if (
        typeof analyticsSummary.outdatedBoxCount === 'number' &&
        analyticsSummary.outdatedBoxCount > 0 &&
        !findingMetrics.has('outdated_boxes')
      ) {
        items.push({
          id: 'derived-vagrant-outdated-boxes',
          severity: 'info',
          title: `${analyticsSummary.outdatedBoxCount} cached Vagrant box${analyticsSummary.outdatedBoxCount === 1 ? '' : 'es'} outdated`,
          detail: 'Cached local base boxes have newer verified upstream releases available.',
          metric: 'outdated_boxes',
          observed: analyticsSummary.outdatedBoxCount,
          threshold: 0,
          recommendation: 'Refresh base box images during scheduled lab maintenance.',
        });
      }
      return items;
    },
  });
}
