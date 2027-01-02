import { DomainAnalyticsTab, type DomainOpsTabProps } from '../DomainOpsTabs';
import { PODMAN_OPS_CONFIG } from './PodmanTelemetryTab';

export type PodmanAnalyticsTabProps = DomainOpsTabProps;

export function PodmanAnalyticsTab(props: PodmanAnalyticsTabProps) {
  return <DomainAnalyticsTab config={PODMAN_OPS_CONFIG} {...props} />;
}
