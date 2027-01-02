import { Box, CheckCircle2, FileCode, HardDrive, Layers, PauseCircle } from 'lucide-react';
import {
  deriveVagrantInsights,
  fetchVagrantAnalytics,
  fetchVagrantTelemetry,
  parseVagrantTelemetrySummary,
  type VagrantAnalyticsSummary,
  type VagrantTelemetrySummary,
} from '../../../utils/ops-analytics/vagrant';
import {
  DomainTelemetryTab,
  type DomainOpsConfig,
  type DomainOpsTabProps,
} from '../DomainOpsTabs';

export type VagrantTelemetryTabProps = DomainOpsTabProps;

export const VAGRANT_OPS_CONFIG: DomainOpsConfig<VagrantTelemetrySummary, VagrantAnalyticsSummary> = {
  domain: 'vagrant',
  label: 'Vagrant',
  telemetryTitle: 'Vagrant Telemetry',
  telemetrySubtitle: 'Observed Vagrant CLI status, libvirt dev/staging environments, saved plans, and cached box storage.',
  telemetryEmptyHint: 'Optional Vagrant CLI is not installed on this host. Saved Vagrantfile plans and bridge mappings remain available.',
  analyticsTitle: 'Vagrant Analytics',
  analyticsSubtitle: 'Drift analysis comparing saved Vagrantfile plans against active host environments and cached boxes.',
  analyticsEmptyHint: 'Vagrant analytics require live Vagrant CLI telemetry.',
  standaloneHint: 'Vagrant telemetry is disabled for this standalone host profile.',
  fetchTelemetry: fetchVagrantTelemetry,
  fetchAnalytics: fetchVagrantAnalytics,
  parseTelemetrySummary: parseVagrantTelemetrySummary,
  deriveInsights: deriveVagrantInsights,
  icon: <Layers className="w-4 h-4" aria-hidden="true" />,
  buildTelemetryCards: (summary) => [
    {
      id: 'cli',
      label: 'Vagrant CLI',
      value: typeof summary.cliAvailable === 'boolean' ? (summary.cliAvailable ? 'Available' : 'Missing') : null,
      subtext: summary.provider ? `Provider: ${summary.provider}` : undefined,
      tone: summary.cliAvailable === true ? 'success' : summary.cliAvailable === false ? 'warning' : 'neutral',
      icon: <CheckCircle2 className="w-4 h-4" aria-hidden="true" />,
    },
    {
      id: 'running',
      label: 'Running Environments',
      value: summary.runningEnvironments ?? null,
      tone: 'info',
      icon: <Box className="w-4 h-4" aria-hidden="true" />,
    },
    {
      id: 'suspended',
      label: 'Suspended',
      value: summary.suspendedEnvironments ?? null,
      icon: <PauseCircle className="w-4 h-4" aria-hidden="true" />,
    },
    {
      id: 'plans',
      label: 'Saved Plans',
      value: summary.savedPlans ?? null,
      tone: 'accent',
      icon: <FileCode className="w-4 h-4" aria-hidden="true" />,
    },
    {
      id: 'boxes',
      label: 'Cached Boxes',
      value: summary.cachedBoxCount ?? null,
      icon: <Layers className="w-4 h-4" aria-hidden="true" />,
    },
    {
      id: 'box-disk',
      label: 'Box Cache Size',
      value: typeof summary.cachedBoxesGb === 'number' ? `${summary.cachedBoxesGb.toFixed(1)} GiB` : null,
      icon: <HardDrive className="w-4 h-4" aria-hidden="true" />,
    },
  ],
  buildAnalyticsCards: (report) => [
    {
      id: 'drift',
      label: 'Config Drift',
      value: report.analyticsSummary.configDriftCount ?? null,
      tone:
        typeof report.analyticsSummary.configDriftCount === 'number' &&
        report.analyticsSummary.configDriftCount > 0
          ? 'warning'
          : 'neutral',
      icon: <FileCode className="w-4 h-4" aria-hidden="true" />,
    },
  ],
};

export function VagrantTelemetryTab(props: VagrantTelemetryTabProps) {
  return <DomainTelemetryTab config={VAGRANT_OPS_CONFIG} {...props} />;
}
