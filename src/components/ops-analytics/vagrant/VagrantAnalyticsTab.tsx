import { DomainAnalyticsTab, type DomainOpsTabProps } from '../DomainOpsTabs';
import { VAGRANT_OPS_CONFIG } from './VagrantTelemetryTab';

export type VagrantAnalyticsTabProps = DomainOpsTabProps;

export function VagrantAnalyticsTab(props: VagrantAnalyticsTabProps) {
  return <DomainAnalyticsTab config={VAGRANT_OPS_CONFIG} {...props} />;
}
