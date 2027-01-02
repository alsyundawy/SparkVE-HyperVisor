import { Activity, AlertTriangle, ArrowLeftRight, CheckCircle2, Clock, Lock } from 'lucide-react';
import {
  deriveMigrationInsights,
  fetchMigrationAnalytics,
  fetchMigrationTelemetry,
  parseMigrationTelemetrySummary,
  type MigrationAnalyticsSummary,
  type MigrationTelemetrySummary,
} from '../../../utils/ops-analytics/migration';
import {
  DomainTelemetryTab,
  type DomainOpsConfig,
  type DomainOpsTabProps,
} from '../DomainOpsTabs';

export type MigrationTelemetryTabProps = DomainOpsTabProps;

export const MIGRATION_OPS_CONFIG: DomainOpsConfig<
  MigrationTelemetrySummary,
  MigrationAnalyticsSummary
> = {
  domain: 'migration',
  label: 'Migration',
  telemetryTitle: 'Migration Telemetry',
  telemetrySubtitle: 'Queued plans, active TLS transfers, completion counts, transfer throughput, and cutover timing.',
  telemetryEmptyHint: 'Optional live migration telemetry requires hypervisor/libvirt runtime access. Staging plans remain accessible.',
  analyticsTitle: 'Migration Analytics',
  analyticsSubtitle: 'Preflight blocker diagnostics, TLS compliance checks, and retry-rate analysis across migrations.',
  analyticsEmptyHint: 'Migration analytics require recorded migration telemetry from the backend collector.',
  standaloneHint: 'Live host-to-host migration telemetry is not applicable on a standalone single-host deployment.',
  fetchTelemetry: fetchMigrationTelemetry,
  fetchAnalytics: fetchMigrationAnalytics,
  parseTelemetrySummary: parseMigrationTelemetrySummary,
  deriveInsights: deriveMigrationInsights,
  icon: <ArrowLeftRight className="w-4 h-4" aria-hidden="true" />,
  buildTelemetryCards: (summary) => [
    {
      id: 'queued',
      label: 'Queued Plans',
      value: summary.queuedPlans ?? null,
      tone: 'info',
      icon: <ArrowLeftRight className="w-4 h-4" aria-hidden="true" />,
    },
    {
      id: 'active',
      label: 'Active Transfers',
      value: summary.activeTransfers ?? null,
      tone: typeof summary.activeTransfers === 'number' && summary.activeTransfers > 0 ? 'accent' : 'neutral',
      icon: <Activity className="w-4 h-4" aria-hidden="true" />,
    },
    {
      id: 'completed',
      label: 'Completed / Failed',
      value:
        typeof summary.completedCount === 'number' && typeof summary.failedCount === 'number'
          ? `${summary.completedCount} / ${summary.failedCount}`
          : null,
      tone: typeof summary.failedCount === 'number' && summary.failedCount > 0 ? 'warning' : 'success',
      icon: <CheckCircle2 className="w-4 h-4" aria-hidden="true" />,
    },
    {
      id: 'throughput',
      label: 'Avg Throughput',
      value: typeof summary.avgThroughputMbps === 'number' ? `${summary.avgThroughputMbps.toFixed(1)} Mbps` : null,
      icon: <Activity className="w-4 h-4" aria-hidden="true" />,
    },
    {
      id: 'cutover',
      label: 'Avg Cutover Time',
      value: typeof summary.avgCutoverSec === 'number' ? `${summary.avgCutoverSec.toFixed(2)} s` : null,
      icon: <Clock className="w-4 h-4" aria-hidden="true" />,
    },
    {
      id: 'tls',
      label: 'TLS Enforcement',
      value: typeof summary.tlsEnforced === 'boolean' ? (summary.tlsEnforced ? 'qemu+tls' : 'Insecure') : null,
      tone: summary.tlsEnforced === true ? 'success' : summary.tlsEnforced === false ? 'danger' : 'neutral',
      icon: <Lock className="w-4 h-4" aria-hidden="true" />,
    },
  ],
  buildAnalyticsCards: (report) => [
    {
      id: 'blockers',
      label: 'Preflight Blockers',
      value: report.analyticsSummary.preflightBlockers ?? null,
      tone:
        typeof report.analyticsSummary.preflightBlockers === 'number' &&
        report.analyticsSummary.preflightBlockers > 0
          ? 'warning'
          : 'neutral',
      icon: <AlertTriangle className="w-4 h-4" aria-hidden="true" />,
    },
  ],
};

export function MigrationTelemetryTab(props: MigrationTelemetryTabProps) {
  return <DomainTelemetryTab config={MIGRATION_OPS_CONFIG} {...props} />;
}
