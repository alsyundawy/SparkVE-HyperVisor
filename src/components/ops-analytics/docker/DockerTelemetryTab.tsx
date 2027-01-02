import { Box, HardDrive, Layers, RefreshCw, Server, ShieldCheck } from 'lucide-react';
import {
  deriveDockerInsights,
  fetchDockerAnalytics,
  fetchDockerTelemetry,
  parseDockerTelemetrySummary,
  type DockerAnalyticsSummary,
  type DockerTelemetrySummary,
} from '../../../utils/ops-analytics/docker';
import {
  DomainTelemetryTab,
  type DomainOpsConfig,
  type DomainOpsTabProps,
} from '../DomainOpsTabs';

export type DockerTelemetryTabProps = DomainOpsTabProps;

export const DOCKER_OPS_CONFIG: DomainOpsConfig<DockerTelemetrySummary, DockerAnalyticsSummary> = {
  domain: 'docker',
  label: 'Docker',
  telemetryTitle: 'Docker Telemetry',
  telemetrySubtitle: 'Observed Docker Engine socket health, containers, Swarm roles, and restart counters.',
  telemetryEmptyHint: 'Optional Docker Engine CLI/socket is not installed or unreachable on this host. Saved Swarm plans remain available.',
  analyticsTitle: 'Docker Analytics',
  analyticsSubtitle: 'Deterministic diagnostics for container restarts, OOM events, and reclaimable image layers.',
  analyticsEmptyHint: 'Docker analytics require an active Docker Engine telemetry stream.',
  standaloneHint: 'Docker telemetry is disabled for this standalone host profile.',
  fetchTelemetry: fetchDockerTelemetry,
  fetchAnalytics: fetchDockerAnalytics,
  parseTelemetrySummary: parseDockerTelemetrySummary,
  deriveInsights: deriveDockerInsights,
  icon: <Box className="w-4 h-4" aria-hidden="true" />,
  buildTelemetryCards: (summary) => [
    {
      id: 'engine',
      label: 'Engine Socket',
      value: typeof summary.engineReachable === 'boolean' ? (summary.engineReachable ? 'Reachable' : 'Offline') : null,
      tone: summary.engineReachable === true ? 'success' : summary.engineReachable === false ? 'warning' : 'neutral',
      icon: <ShieldCheck className="w-4 h-4" aria-hidden="true" />,
    },
    {
      id: 'running',
      label: 'Running Containers',
      value: summary.runningContainers ?? null,
      subtext: typeof summary.stoppedContainers === 'number' ? `${summary.stoppedContainers} stopped` : undefined,
      tone: 'info',
      icon: <Box className="w-4 h-4" aria-hidden="true" />,
    },
    {
      id: 'swarm',
      label: 'Swarm Managers / Workers',
      value:
        typeof summary.swarmManagers === 'number' && typeof summary.swarmWorkers === 'number'
          ? `${summary.swarmManagers} / ${summary.swarmWorkers}`
          : null,
      tone: 'accent',
      icon: <Server className="w-4 h-4" aria-hidden="true" />,
    },
    {
      id: 'images',
      label: 'Local Images',
      value: summary.imageCount ?? null,
      subtext: summary.storageDriver ? `Driver: ${summary.storageDriver}` : undefined,
      icon: <Layers className="w-4 h-4" aria-hidden="true" />,
    },
    {
      id: 'restarts',
      label: 'Restarts (24h)',
      value: summary.restarts24h ?? null,
      tone: typeof summary.restarts24h === 'number' && summary.restarts24h >= 5 ? 'warning' : 'neutral',
      icon: <RefreshCw className="w-4 h-4" aria-hidden="true" />,
    },
    {
      id: 'driver',
      label: 'Storage Driver',
      value: summary.storageDriver ?? null,
      icon: <HardDrive className="w-4 h-4" aria-hidden="true" />,
    },
  ],
  buildAnalyticsCards: (report) => [
    {
      id: 'reclaimable',
      label: 'Reclaimable Space',
      value:
        typeof report.analyticsSummary.reclaimableGb === 'number'
          ? `${report.analyticsSummary.reclaimableGb.toFixed(1)} GiB`
          : null,
      tone:
        typeof report.analyticsSummary.reclaimableGb === 'number' &&
        report.analyticsSummary.reclaimableGb >= 20
          ? 'warning'
          : 'neutral',
      icon: <HardDrive className="w-4 h-4" aria-hidden="true" />,
    },
  ],
};

export function DockerTelemetryTab(props: DockerTelemetryTabProps) {
  return <DomainTelemetryTab config={DOCKER_OPS_CONFIG} {...props} />;
}
