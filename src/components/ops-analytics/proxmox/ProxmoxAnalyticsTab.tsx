import { DomainAnalyticsTab, type DomainOpsTabProps } from '../DomainOpsTabs';
import { PROXMOX_OPS_CONFIG } from './ProxmoxTelemetryTab';

export type ProxmoxAnalyticsTabProps = DomainOpsTabProps;

export function ProxmoxAnalyticsTab(props: ProxmoxAnalyticsTabProps) {
  return <DomainAnalyticsTab config={PROXMOX_OPS_CONFIG} {...props} />;
}
