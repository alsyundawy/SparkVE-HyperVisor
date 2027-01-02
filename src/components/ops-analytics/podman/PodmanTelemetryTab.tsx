import { Box, Boxes, HardDrive, Layers, ShieldCheck, Zap } from 'lucide-react';
import {
  derivePodmanInsights,
  fetchPodmanAnalytics,
  fetchPodmanTelemetry,
  parsePodmanTelemetrySummary,
  type PodmanAnalyticsSummary,
  type PodmanTelemetrySummary,
} from '../../../utils/ops-analytics/podman';
import {
  DomainTelemetryTab,
  type DomainOpsConfig,
  type DomainOpsTabProps,
} from '../DomainOpsTabs';

export type PodmanTelemetryTabProps = DomainOpsTabProps;

export const PODMAN_OPS_CONFIG: DomainOpsConfig<PodmanTelemetrySummary, PodmanAnalyticsSummary> = {
  domain: 'podman',
  label: 'Podman',
  telemetryTitle: 'Podman Telemetry',
  telemetrySubtitle: 'Rootless Podman socket probes, active pods, Quadlet systemd units, and local image counts.',
  telemetryEmptyHint: 'Optional Podman CLI/socket is not installed on this host. Saved rootless Podman plans remain available.',
  analyticsTitle: 'Podman Analytics',
  analyticsSubtitle: 'Deterministic diagnostics for failed Quadlets, unhealthy pods, and overlay graphroot pressure.',
  analyticsEmptyHint: 'Podman analytics require an active Podman telemetry stream.',
  standaloneHint: 'Podman telemetry is not enabled on this standalone host profile.',
  fetchTelemetry: fetchPodmanTelemetry,
  fetchAnalytics: fetchPodmanAnalytics,
  parseTelemetrySummary: parsePodmanTelemetrySummary,
  deriveInsights: derivePodmanInsights,
  icon: <Boxes className="w-4 h-4" aria-hidden="true" />,
  buildTelemetryCards: (summary) => [
    {
      id: 'socket',
      label: 'Podman Socket',
      value: typeof summary.socketReachable === 'boolean' ? (summary.socketReachable ? 'Reachable' : 'Offline') : null,
      tone: summary.socketReachable === true ? 'success' : summary.socketReachable === false ? 'warning' : 'neutral',
      icon: <ShieldCheck className="w-4 h-4" aria-hidden="true" />,
    },
    {
      id: 'mode',
      label: 'Execution Mode',
      value: typeof summary.rootlessMode === 'boolean' ? (summary.rootlessMode ? 'Rootless' : 'Rootful') : null,
      tone: summary.rootlessMode === true ? 'success' : 'neutral',
      icon: <Zap className="w-4 h-4" aria-hidden="true" />,
    },
    {
      id: 'pods',
      label: 'Running Pods',
      value: summary.runningPods ?? null,
      tone: 'info',
      icon: <Boxes className="w-4 h-4" aria-hidden="true" />,
    },
    {
      id: 'containers',
      label: 'Running Containers',
      value: summary.runningContainers ?? null,
      subtext: typeof summary.exitedContainers === 'number' ? `${summary.exitedContainers} exited` : undefined,
      icon: <Box className="w-4 h-4" aria-hidden="true" />,
    },
    {
      id: 'units',
      label: 'Active Quadlet Units',
      value: summary.systemdUnitsActive ?? null,
      tone: 'accent',
      icon: <Layers className="w-4 h-4" aria-hidden="true" />,
    },
    {
      id: 'images',
      label: 'Local Images',
      value: summary.imageCount ?? null,
      icon: <HardDrive className="w-4 h-4" aria-hidden="true" />,
    },
  ],
  buildAnalyticsCards: (report) => [
    {
      id: 'failed-quadlets',
      label: 'Failed Quadlets',
      value: report.analyticsSummary.failedQuadlets ?? null,
      tone:
        typeof report.analyticsSummary.failedQuadlets === 'number' &&
        report.analyticsSummary.failedQuadlets > 0
          ? 'warning'
          : 'neutral',
      icon: <Zap className="w-4 h-4" aria-hidden="true" />,
    },
  ],
};

export function PodmanTelemetryTab(props: PodmanTelemetryTabProps) {
  return <DomainTelemetryTab config={PODMAN_OPS_CONFIG} {...props} />;
}
