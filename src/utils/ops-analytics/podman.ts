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

export const PodmanTelemetrySummarySchema = z.object({
  socketReachable: z.boolean().nullable().optional(),
  rootlessMode: z.boolean().nullable().optional(),
  runningPods: z.number().int().nonnegative().nullable().optional(),
  runningContainers: z.number().int().nonnegative().nullable().optional(),
  exitedContainers: z.number().int().nonnegative().nullable().optional(),
  systemdUnitsActive: z.number().int().nonnegative().nullable().optional(),
  imageCount: z.number().int().nonnegative().nullable().optional(),
});
export type PodmanTelemetrySummary = z.infer<typeof PodmanTelemetrySummarySchema>;

export const PodmanAnalyticsSummarySchema = z.object({
  failedQuadlets: z.number().int().nonnegative().nullable().optional(),
  unhealthyPods: z.number().int().nonnegative().nullable().optional(),
  storagePressurePct: z.number().finite().nonnegative().nullable().optional(),
  criticalCount: z.number().int().nonnegative().nullable().optional(),
  warningCount: z.number().int().nonnegative().nullable().optional(),
  infoCount: z.number().int().nonnegative().nullable().optional(),
});
export type PodmanAnalyticsSummary = z.infer<typeof PodmanAnalyticsSummarySchema>;

export type PodmanInsightsReport = DomainInsightsReport<PodmanTelemetrySummary, PodmanAnalyticsSummary>;

export function fetchPodmanTelemetry(
  window: OpsWindow,
  options?: OpsFetchOptions,
): Promise<OpsTelemetryResponse> {
  return fetchOpsTelemetry('podman', window, options);
}

export function fetchPodmanAnalytics(
  window: OpsWindow,
  options?: OpsFetchOptions,
): Promise<OpsAnalyticsResponse> {
  return fetchOpsAnalytics('podman', window, options);
}

export function parsePodmanTelemetrySummary(
  summary: Record<string, unknown> | undefined,
): PodmanTelemetrySummary {
  if (!summary) return {};
  const parsed = PodmanTelemetrySummarySchema.safeParse(summary);
  return parsed.success ? parsed.data : {};
}

export function parsePodmanAnalyticsSummary(
  summary: Record<string, unknown> | undefined,
): PodmanAnalyticsSummary {
  if (!summary) return {};
  const parsed = PodmanAnalyticsSummarySchema.safeParse(summary);
  return parsed.success ? parsed.data : {};
}

export const groupPodmanSeries: typeof groupDomainSeries = groupDomainSeries;
export type PodmanMetricBundle = DomainMetricBundle;

export function derivePodmanInsights(
  telemetry: OpsTelemetryResponse | null,
  analytics: OpsAnalyticsResponse | null,
): PodmanInsightsReport {
  return buildDomainInsightsReport({
    domain: 'podman',
    telemetry,
    analytics,
    parseTelemetrySummary: parsePodmanTelemetrySummary,
    parseAnalyticsSummary: parsePodmanAnalyticsSummary,
    deriveExtraInsights: ({ analyticsSummary, findingMetrics }) => {
      const items: DomainInsight[] = [];
      if (
        typeof analyticsSummary.failedQuadlets === 'number' &&
        analyticsSummary.failedQuadlets > 0 &&
        !findingMetrics.has('failed_quadlets')
      ) {
        items.push({
          id: 'derived-podman-failed-quadlets',
          severity: 'warning',
          title: `${analyticsSummary.failedQuadlets} Podman Quadlet unit${analyticsSummary.failedQuadlets === 1 ? '' : 's'} failed`,
          detail: 'Systemd reported failed Quadlet container/pod units.',
          metric: 'failed_quadlets',
          observed: analyticsSummary.failedQuadlets,
          threshold: 0,
          recommendation: 'Inspect systemctl --user status output and rootless userns UID/GID mappings.',
        });
      }
      if (
        typeof analyticsSummary.storagePressurePct === 'number' &&
        analyticsSummary.storagePressurePct >= 85 &&
        !findingMetrics.has('podman_storage_pct')
      ) {
        items.push({
          id: 'derived-podman-storage-pressure',
          severity: analyticsSummary.storagePressurePct >= 95 ? 'critical' : 'warning',
          title: 'Podman graphroot storage usage is elevated',
          detail: `Container overlay storage usage reached ${analyticsSummary.storagePressurePct.toFixed(1)}%.`,
          metric: 'podman_storage_pct',
          observed: Number(analyticsSummary.storagePressurePct.toFixed(1)),
          threshold: analyticsSummary.storagePressurePct >= 95 ? 95 : 85,
          recommendation: 'Prune dangling layers or expand the backing volume.',
        });
      }
      return items;
    },
  });
}
