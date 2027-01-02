import { DomainAnalyticsTab, type DomainOpsTabProps } from '../DomainOpsTabs';
import { VMWARE_OPS_CONFIG } from './VMwareTelemetryTab';

export type VMwareAnalyticsTabProps = DomainOpsTabProps;

export function VMwareAnalyticsTab(props: VMwareAnalyticsTabProps) {
  return <DomainAnalyticsTab config={VMWARE_OPS_CONFIG} {...props} />;
}
