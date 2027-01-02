import { DomainAnalyticsTab, type DomainOpsTabProps } from '../DomainOpsTabs';
import { MIGRATION_OPS_CONFIG } from './MigrationTelemetryTab';

export type MigrationAnalyticsTabProps = DomainOpsTabProps;

export function MigrationAnalyticsTab(props: MigrationAnalyticsTabProps) {
  return <DomainAnalyticsTab config={MIGRATION_OPS_CONFIG} {...props} />;
}
