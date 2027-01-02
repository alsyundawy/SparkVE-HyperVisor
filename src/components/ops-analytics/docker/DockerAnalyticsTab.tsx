import { DomainAnalyticsTab, type DomainOpsTabProps } from '../DomainOpsTabs';
import { DOCKER_OPS_CONFIG } from './DockerTelemetryTab';

export type DockerAnalyticsTabProps = DomainOpsTabProps;

export function DockerAnalyticsTab(props: DockerAnalyticsTabProps) {
  return <DomainAnalyticsTab config={DOCKER_OPS_CONFIG} {...props} />;
}
