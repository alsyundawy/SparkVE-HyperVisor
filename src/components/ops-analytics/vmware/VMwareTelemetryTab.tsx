import { Activity, ArrowLeftRight, Cloud, HardDrive, Monitor, Server } from 'lucide-react';
import {
  deriveVMwareInsights,
  fetchVMwareAnalytics,
  fetchVMwareTelemetry,
  parseVMwareTelemetrySummary,
  type VMwareAnalyticsSummary,
  type VMwareTelemetrySummary,
} from '../../../utils/ops-analytics/vmware';
import {
  DomainTelemetryTab,
  type DomainOpsConfig,
  type DomainOpsTabProps,
} from '../DomainOpsTabs';

export type VMwareTelemetryTabProps = DomainOpsTabProps;

export const VMWARE_OPS_CONFIG: DomainOpsConfig<VMwareTelemetrySummary, VMwareAnalyticsSummary> = {
  domain: 'vmware',
  label: 'VMware',
  telemetryTitle: 'VMware vCenter Telemetry',
  telemetrySubtitle: 'Observed vCenter API connectivity, ESXi host/VM inventory, v2v conversion queue, and datastore headroom.',
  telemetryEmptyHint: 'Optional VMware vCenter integration is not connected. Saved endpoint profiles and VMDK inspection remain available.',
  analyticsTitle: 'VMware Analytics',
  analyticsSubtitle: 'Readiness diagnostics for aged ESXi snapshots, datastore headroom, and virt-v2v compatibility.',
  analyticsEmptyHint: 'VMware analytics require an active vCenter telemetry feed.',
  standaloneHint: 'VMware vCenter telemetry is not configured for this standalone deployment.',
  fetchTelemetry: fetchVMwareTelemetry,
  fetchAnalytics: fetchVMwareAnalytics,
  parseTelemetrySummary: parseVMwareTelemetrySummary,
  deriveInsights: deriveVMwareInsights,
  icon: <Cloud className="w-4 h-4" aria-hidden="true" />,
  buildTelemetryCards: (summary) => [
    {
      id: 'vcenter',
      label: 'vCenter API',
      value: typeof summary.vcenterConnected === 'boolean' ? (summary.vcenterConnected ? 'Connected' : 'Offline') : null,
      subtext: typeof summary.savedConnections === 'number' ? `${summary.savedConnections} saved profile(s)` : undefined,
      tone: summary.vcenterConnected === true ? 'success' : summary.vcenterConnected === false ? 'warning' : 'neutral',
      icon: <Cloud className="w-4 h-4" aria-hidden="true" />,
    },
    {
      id: 'hosts',
      label: 'Discovered ESXi Hosts',
      value: summary.discoveredHosts ?? null,
      icon: <Server className="w-4 h-4" aria-hidden="true" />,
    },
    {
      id: 'vms',
      label: 'Discovered VMs',
      value: summary.discoveredVms ?? null,
      tone: 'info',
      icon: <Monitor className="w-4 h-4" aria-hidden="true" />,
    },
    {
      id: 'v2v',
      label: 'Pending v2v Jobs',
      value: summary.pendingConversions ?? null,
      tone: 'accent',
      icon: <ArrowLeftRight className="w-4 h-4" aria-hidden="true" />,
    },
    {
      id: 'latency',
      label: 'API Latency P95',
      value: typeof summary.apiLatencyP95Ms === 'number' ? `${summary.apiLatencyP95Ms.toFixed(1)} ms` : null,
      icon: <Activity className="w-4 h-4" aria-hidden="true" />,
    },
    {
      id: 'datastore',
      label: 'Min Datastore Free',
      value: typeof summary.datastoreFreePct === 'number' ? `${summary.datastoreFreePct.toFixed(1)}%` : null,
      tone:
        typeof summary.datastoreFreePct === 'number' && summary.datastoreFreePct <= 15
          ? 'warning'
          : 'neutral',
      icon: <HardDrive className="w-4 h-4" aria-hidden="true" />,
    },
  ],
  buildAnalyticsCards: (report) => [
    {
      id: 'snapshots',
      label: 'Aged Snapshots',
      value: report.analyticsSummary.agedSnapshots ?? null,
      tone:
        typeof report.analyticsSummary.agedSnapshots === 'number' &&
        report.analyticsSummary.agedSnapshots > 0
          ? 'warning'
          : 'neutral',
      icon: <HardDrive className="w-4 h-4" aria-hidden="true" />,
    },
  ],
};

export function VMwareTelemetryTab(props: VMwareTelemetryTabProps) {
  return <DomainTelemetryTab config={VMWARE_OPS_CONFIG} {...props} />;
}
