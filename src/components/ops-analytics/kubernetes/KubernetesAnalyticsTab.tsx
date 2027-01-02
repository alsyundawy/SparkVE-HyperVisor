import { DomainAnalyticsTab, type DomainOpsTabProps } from '../DomainOpsTabs';
import { KUBERNETES_OPS_CONFIG } from './KubernetesTelemetryTab';

export type KubernetesAnalyticsTabProps = DomainOpsTabProps;

export function KubernetesAnalyticsTab(props: KubernetesAnalyticsTabProps) {
  return <DomainAnalyticsTab config={KUBERNETES_OPS_CONFIG} {...props} />;
}
