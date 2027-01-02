import { Activity, ArrowLeftRight, Database, Monitor, Server, ShieldCheck } from 'lucide-react';
import {
  deriveProxmoxInsights,
  fetchProxmoxAnalytics,
  fetchProxmoxTelemetry,
  parseProxmoxTelemetrySummary,
  type ProxmoxAnalyticsSummary,
  type ProxmoxTelemetrySummary,
} from '../../../utils/ops-analytics/proxmox';
import {
  DomainTelemetryTab,
  type DomainOpsConfig,
  type DomainOpsTabProps,
} from '../DomainOpsTabs';

export type ProxmoxTelemetryTabProps = DomainOpsTabProps;

export const PROXMOX_OPS_CONFIG: DomainOpsConfig<ProxmoxTelemetrySummary, ProxmoxAnalyticsSummary> = {
  domain: 'proxmox',
  label: 'Proxmox',
  telemetryTitle: 'Proxmox VE Telemetry',
  telemetrySubtitle: 'Observed Proxmox VE API connectivity, cluster quorum, guest inventory, and VMA import queue.',
  telemetryEmptyHint: 'Optional Proxmox VE integration is not connected. Saved API profiles and VMA/CT inspection remain available.',
  analyticsTitle: 'Proxmox VE Analytics',
  analyticsSubtitle: 'Readiness diagnostics for source quorum health, corosync ring errors, and stale vzdump backups.',
  analyticsEmptyHint: 'Proxmox VE analytics require an active Proxmox API telemetry feed.',
  standaloneHint: 'Proxmox VE telemetry is not configured for this standalone deployment.',
  fetchTelemetry: fetchProxmoxTelemetry,
  fetchAnalytics: fetchProxmoxAnalytics,
  parseTelemetrySummary: parseProxmoxTelemetrySummary,
  deriveInsights: deriveProxmoxInsights,
  icon: <Database className="w-4 h-4" aria-hidden="true" />,
  buildTelemetryCards: (summary) => [
    {
      id: 'api',
      label: 'Proxmox VE API',
      value: typeof summary.apiConnected === 'boolean' ? (summary.apiConnected ? 'Connected' : 'Offline') : null,
      subtext: typeof summary.savedConnections === 'number' ? `${summary.savedConnections} saved profile(s)` : undefined,
      tone: summary.apiConnected === true ? 'success' : summary.apiConnected === false ? 'warning' : 'neutral',
      icon: <Database className="w-4 h-4" aria-hidden="true" />,
    },
    {
      id: 'nodes',
      label: 'Cluster Nodes',
      value: summary.clusterNodes ?? null,
      icon: <Server className="w-4 h-4" aria-hidden="true" />,
    },
    {
      id: 'quorum',
      label: 'Source Quorum',
      value: typeof summary.quorate === 'boolean' ? (summary.quorate ? 'Quorate' : 'Lost Quorum') : null,
      tone: summary.quorate === true ? 'success' : summary.quorate === false ? 'danger' : 'neutral',
      icon: <ShieldCheck className="w-4 h-4" aria-hidden="true" />,
    },
    {
      id: 'guests',
      label: 'Discovered Guests',
      value: summary.discoveredGuests ?? null,
      tone: 'info',
      icon: <Monitor className="w-4 h-4" aria-hidden="true" />,
    },
    {
      id: 'imports',
      label: 'Pending VMA Imports',
      value: summary.pendingVmaImports ?? null,
      tone: 'accent',
      icon: <ArrowLeftRight className="w-4 h-4" aria-hidden="true" />,
    },
    {
      id: 'latency',
      label: 'API Latency P95',
      value: typeof summary.apiLatencyP95Ms === 'number' ? `${summary.apiLatencyP95Ms.toFixed(1)} ms` : null,
      icon: <Activity className="w-4 h-4" aria-hidden="true" />,
    },
  ],
  buildAnalyticsCards: (report) => [
    {
      id: 'ring-errors',
      label: 'Corosync Errors',
      value: report.analyticsSummary.corosyncRingErrors ?? null,
      tone:
        typeof report.analyticsSummary.corosyncRingErrors === 'number' &&
        report.analyticsSummary.corosyncRingErrors > 0
          ? 'warning'
          : 'neutral',
      icon: <Activity className="w-4 h-4" aria-hidden="true" />,
    },
  ],
};

export function ProxmoxTelemetryTab(props: ProxmoxTelemetryTabProps) {
  return <DomainTelemetryTab config={PROXMOX_OPS_CONFIG} {...props} />;
}
