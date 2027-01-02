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

export const DockerTelemetrySummarySchema = z.object({
  engineReachable: z.boolean().nullable().optional(),
  runningContainers: z.number().int().nonnegative().nullable().optional(),
  stoppedContainers: z.number().int().nonnegative().nullable().optional(),
  swarmManagers: z.number().int().nonnegative().nullable().optional(),
  swarmWorkers: z.number().int().nonnegative().nullable().optional(),
  imageCount: z.number().int().nonnegative().nullable().optional(),
  restarts24h: z.number().int().nonnegative().nullable().optional(),
  storageDriver: z.string().nullable().optional(),
});
export type DockerTelemetrySummary = z.infer<typeof DockerTelemetrySummarySchema>;

export const DockerAnalyticsSummarySchema = z.object({
  unhealthyContainers: z.number().int().nonnegative().nullable().optional(),
  oomKillCount: z.number().int().nonnegative().nullable().optional(),
  reclaimableGb: z.number().finite().nonnegative().nullable().optional(),
  criticalCount: z.number().int().nonnegative().nullable().optional(),
  warningCount: z.number().int().nonnegative().nullable().optional(),
  infoCount: z.number().int().nonnegative().nullable().optional(),
});
export type DockerAnalyticsSummary = z.infer<typeof DockerAnalyticsSummarySchema>;

export type DockerInsightsReport = DomainInsightsReport<DockerTelemetrySummary, DockerAnalyticsSummary>;

export function fetchDockerTelemetry(
  window: OpsWindow,
  options?: OpsFetchOptions,
): Promise<OpsTelemetryResponse> {
  return fetchOpsTelemetry('docker', window, options);
}

export function fetchDockerAnalytics(
  window: OpsWindow,
  options?: OpsFetchOptions,
): Promise<OpsAnalyticsResponse> {
  return fetchOpsAnalytics('docker', window, options);
}

export function parseDockerTelemetrySummary(
  summary: Record<string, unknown> | undefined,
): DockerTelemetrySummary {
  if (!summary) return {};
  const parsed = DockerTelemetrySummarySchema.safeParse(summary);
  return parsed.success ? parsed.data : {};
}

export function parseDockerAnalyticsSummary(
  summary: Record<string, unknown> | undefined,
): DockerAnalyticsSummary {
  if (!summary) return {};
  const parsed = DockerAnalyticsSummarySchema.safeParse(summary);
  return parsed.success ? parsed.data : {};
}

export const groupDockerSeries: typeof groupDomainSeries = groupDomainSeries;
export type DockerMetricBundle = DomainMetricBundle;

export function deriveDockerInsights(
  telemetry: OpsTelemetryResponse | null,
  analytics: OpsAnalyticsResponse | null,
): DockerInsightsReport {
  return buildDomainInsightsReport({
    domain: 'docker',
    telemetry,
    analytics,
    parseTelemetrySummary: parseDockerTelemetrySummary,
    parseAnalyticsSummary: parseDockerAnalyticsSummary,
    deriveExtraInsights: ({ telemetrySummary, analyticsSummary, findingMetrics }) => {
      const items: DomainInsight[] = [];
      if (telemetrySummary.engineReachable === false && !findingMetrics.has('docker_engine')) {
        items.push({
          id: 'derived-docker-engine-unreachable',
          severity: 'warning',
          title: 'Docker daemon socket is unreachable',
          detail: 'Host probe could not connect to the Docker Engine API socket.',
          metric: 'docker_engine',
          recommendation: 'Verify the optional dockerd service or inspect saved Swarm metadata plans.',
        });
      }
      if (
        typeof analyticsSummary.oomKillCount === 'number' &&
        analyticsSummary.oomKillCount > 0 &&
        !findingMetrics.has('oom_kills')
      ) {
        items.push({
          id: 'derived-docker-oom-kills',
          severity: 'critical',
          title: `${analyticsSummary.oomKillCount} container OOM kill event${analyticsSummary.oomKillCount === 1 ? '' : 's'} detected`,
          detail: 'One or more containers exceeded cgroup memory limits during the selected window.',
          metric: 'oom_kills',
          observed: analyticsSummary.oomKillCount,
          threshold: 0,
          recommendation: 'Increase container memory limits or right-size JVM/heap allocations.',
        });
      }
      if (
        typeof telemetrySummary.restarts24h === 'number' &&
        telemetrySummary.restarts24h >= 5 &&
        !findingMetrics.has('container_restarts')
      ) {
        items.push({
          id: 'derived-docker-restart-churn',
          severity: 'warning',
          title: 'Elevated container restart churn',
          detail: `Observed ${telemetrySummary.restarts24h} container restarts in the past 24 hours.`,
          metric: 'container_restarts',
          observed: telemetrySummary.restarts24h,
          threshold: 5,
          recommendation: 'Inspect container exit codes and healthcheck timeouts.',
        });
      }
      return items;
    },
  });
}
