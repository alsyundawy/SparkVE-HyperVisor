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

export const KubernetesTelemetrySummarySchema = z.object({
  apiReachable: z.boolean().nullable().optional(),
  nodeCount: z.number().int().nonnegative().nullable().optional(),
  readyNodeCount: z.number().int().nonnegative().nullable().optional(),
  runningPods: z.number().int().nonnegative().nullable().optional(),
  pendingPods: z.number().int().nonnegative().nullable().optional(),
  crashLoopPods: z.number().int().nonnegative().nullable().optional(),
  apiLatencyP95Ms: z.number().finite().nonnegative().nullable().optional(),
  etcdHealthy: z.boolean().nullable().optional(),
});
export type KubernetesTelemetrySummary = z.infer<typeof KubernetesTelemetrySummarySchema>;

export const KubernetesAnalyticsSummarySchema = z.object({
  notReadyNodes: z.number().int().nonnegative().nullable().optional(),
  evictedPods: z.number().int().nonnegative().nullable().optional(),
  certDaysRemaining: z.number().finite().nonnegative().nullable().optional(),
  criticalCount: z.number().int().nonnegative().nullable().optional(),
  warningCount: z.number().int().nonnegative().nullable().optional(),
  infoCount: z.number().int().nonnegative().nullable().optional(),
});
export type KubernetesAnalyticsSummary = z.infer<typeof KubernetesAnalyticsSummarySchema>;

export type KubernetesInsightsReport = DomainInsightsReport<
  KubernetesTelemetrySummary,
  KubernetesAnalyticsSummary
>;

export function fetchKubernetesTelemetry(
  window: OpsWindow,
  options?: OpsFetchOptions,
): Promise<OpsTelemetryResponse> {
  return fetchOpsTelemetry('kubernetes', window, options);
}

export function fetchKubernetesAnalytics(
  window: OpsWindow,
  options?: OpsFetchOptions,
): Promise<OpsAnalyticsResponse> {
  return fetchOpsAnalytics('kubernetes', window, options);
}

export function parseKubernetesTelemetrySummary(
  summary: Record<string, unknown> | undefined,
): KubernetesTelemetrySummary {
  if (!summary) return {};
  const parsed = KubernetesTelemetrySummarySchema.safeParse(summary);
  return parsed.success ? parsed.data : {};
}

export function parseKubernetesAnalyticsSummary(
  summary: Record<string, unknown> | undefined,
): KubernetesAnalyticsSummary {
  if (!summary) return {};
  const parsed = KubernetesAnalyticsSummarySchema.safeParse(summary);
  return parsed.success ? parsed.data : {};
}

export const groupKubernetesSeries: typeof groupDomainSeries = groupDomainSeries;
export type KubernetesMetricBundle = DomainMetricBundle;

export function deriveKubernetesInsights(
  telemetry: OpsTelemetryResponse | null,
  analytics: OpsAnalyticsResponse | null,
): KubernetesInsightsReport {
  return buildDomainInsightsReport({
    domain: 'kubernetes',
    telemetry,
    analytics,
    parseTelemetrySummary: parseKubernetesTelemetrySummary,
    parseAnalyticsSummary: parseKubernetesAnalyticsSummary,
    deriveExtraInsights: ({ telemetrySummary, analyticsSummary, findingMetrics }) => {
      const items: DomainInsight[] = [];
      if (telemetrySummary.etcdHealthy === false && !findingMetrics.has('etcd_health')) {
        items.push({
          id: 'derived-k8s-etcd-unhealthy',
          severity: 'critical',
          title: 'Kubernetes etcd datastore unhealthy',
          detail: 'Control-plane etcd health probe reported degraded or lost consensus.',
          metric: 'etcd_health',
          recommendation: 'Inspect etcd peer RTT, fsync latency, and quorum member logs immediately.',
        });
      }
      if (
        typeof telemetrySummary.nodeCount === 'number' &&
        typeof telemetrySummary.readyNodeCount === 'number' &&
        telemetrySummary.readyNodeCount < telemetrySummary.nodeCount &&
        !findingMetrics.has('k8s_ready_nodes')
      ) {
        const down = telemetrySummary.nodeCount - telemetrySummary.readyNodeCount;
        items.push({
          id: 'derived-k8s-not-ready-nodes',
          severity: down >= telemetrySummary.nodeCount / 2 ? 'critical' : 'warning',
          title: `${down} Kubernetes node${down === 1 ? '' : 's'} not Ready`,
          detail: `${telemetrySummary.readyNodeCount} of ${telemetrySummary.nodeCount} registered nodes report Ready.`,
          metric: 'k8s_ready_nodes',
          observed: telemetrySummary.readyNodeCount,
          threshold: telemetrySummary.nodeCount,
          recommendation: 'Check kubelet status, CNI bridge health, and node disk/memory pressure conditions.',
        });
      }
      if (
        typeof analyticsSummary.certDaysRemaining === 'number' &&
        analyticsSummary.certDaysRemaining <= 30 &&
        !findingMetrics.has('k8s_cert_expiry')
      ) {
        items.push({
          id: 'derived-k8s-cert-expiry',
          severity: analyticsSummary.certDaysRemaining <= 7 ? 'critical' : 'warning',
          title: 'Kubernetes control-plane certificate expiring soon',
          detail: `Shortest cluster TLS certificate lifetime is ${analyticsSummary.certDaysRemaining.toFixed(0)} days.`,
          metric: 'k8s_cert_expiry',
          observed: analyticsSummary.certDaysRemaining,
          threshold: 30,
          recommendation: 'Schedule control-plane certificate rotation before expiration.',
        });
      }
      return items;
    },
  });
}
