import { Activity, AlertTriangle, Clock, Database, Layers, Server, ShieldCheck } from 'lucide-react';
import {
  deriveKubernetesInsights,
  fetchKubernetesAnalytics,
  fetchKubernetesTelemetry,
  parseKubernetesTelemetrySummary,
  type KubernetesAnalyticsSummary,
  type KubernetesTelemetrySummary,
} from '../../../utils/ops-analytics/kubernetes';
import {
  DomainTelemetryTab,
  type DomainOpsConfig,
  type DomainOpsTabProps,
} from '../DomainOpsTabs';

export type KubernetesTelemetryTabProps = DomainOpsTabProps;

export const KUBERNETES_OPS_CONFIG: DomainOpsConfig<
  KubernetesTelemetrySummary,
  KubernetesAnalyticsSummary
> = {
  domain: 'kubernetes',
  label: 'Kubernetes',
  telemetryTitle: 'Kubernetes Telemetry',
  telemetrySubtitle: 'Observed API server reachability, Ready nodes, pod states, API P95 latency, and etcd health.',
  telemetryEmptyHint: 'Optional Kubernetes CLI/kubeconfig is not configured on this host. Saved cluster profiles remain available.',
  analyticsTitle: 'Kubernetes Analytics',
  analyticsSubtitle: 'Deterministic diagnostics for NotReady nodes, CrashLoopBackOff pods, evictions, and certificate expiry.',
  analyticsEmptyHint: 'Kubernetes analytics require an active Kubernetes control-plane telemetry stream.',
  standaloneHint: 'Kubernetes telemetry is disabled for this standalone host profile.',
  fetchTelemetry: fetchKubernetesTelemetry,
  fetchAnalytics: fetchKubernetesAnalytics,
  parseTelemetrySummary: parseKubernetesTelemetrySummary,
  deriveInsights: deriveKubernetesInsights,
  icon: <Layers className="w-4 h-4" aria-hidden="true" />,
  buildTelemetryCards: (summary) => [
    {
      id: 'api',
      label: 'API Server',
      value: typeof summary.apiReachable === 'boolean' ? (summary.apiReachable ? 'Reachable' : 'Offline') : null,
      tone: summary.apiReachable === true ? 'success' : summary.apiReachable === false ? 'warning' : 'neutral',
      icon: <ShieldCheck className="w-4 h-4" aria-hidden="true" />,
    },
    {
      id: 'nodes',
      label: 'Ready Nodes',
      value:
        typeof summary.readyNodeCount === 'number' && typeof summary.nodeCount === 'number'
          ? `${summary.readyNodeCount}/${summary.nodeCount}`
          : null,
      tone:
        typeof summary.readyNodeCount === 'number' &&
        typeof summary.nodeCount === 'number' &&
        summary.readyNodeCount < summary.nodeCount
          ? 'warning'
          : 'info',
      icon: <Server className="w-4 h-4" aria-hidden="true" />,
    },
    {
      id: 'pods',
      label: 'Running Pods',
      value: summary.runningPods ?? null,
      subtext: typeof summary.pendingPods === 'number' ? `${summary.pendingPods} pending` : undefined,
      icon: <Layers className="w-4 h-4" aria-hidden="true" />,
    },
    {
      id: 'crashloop',
      label: 'CrashLoop Pods',
      value: summary.crashLoopPods ?? null,
      tone: typeof summary.crashLoopPods === 'number' && summary.crashLoopPods > 0 ? 'warning' : 'neutral',
      icon: <AlertTriangle className="w-4 h-4" aria-hidden="true" />,
    },
    {
      id: 'latency',
      label: 'API Latency P95',
      value: typeof summary.apiLatencyP95Ms === 'number' ? `${summary.apiLatencyP95Ms.toFixed(1)} ms` : null,
      icon: <Activity className="w-4 h-4" aria-hidden="true" />,
    },
    {
      id: 'etcd',
      label: 'etcd Consensus',
      value: typeof summary.etcdHealthy === 'boolean' ? (summary.etcdHealthy ? 'Healthy' : 'Degraded') : null,
      tone: summary.etcdHealthy === true ? 'success' : summary.etcdHealthy === false ? 'danger' : 'neutral',
      icon: <Database className="w-4 h-4" aria-hidden="true" />,
    },
  ],
  buildAnalyticsCards: (report) => [
    {
      id: 'cert-days',
      label: 'Min Cert Lifetime',
      value:
        typeof report.analyticsSummary.certDaysRemaining === 'number'
          ? `${report.analyticsSummary.certDaysRemaining.toFixed(0)} d`
          : null,
      tone:
        typeof report.analyticsSummary.certDaysRemaining === 'number' &&
        report.analyticsSummary.certDaysRemaining <= 30
          ? 'warning'
          : 'neutral',
      icon: <Clock className="w-4 h-4" aria-hidden="true" />,
    },
  ],
};

export function KubernetesTelemetryTab(props: KubernetesTelemetryTabProps) {
  return <DomainTelemetryTab config={KUBERNETES_OPS_CONFIG} {...props} />;
}
