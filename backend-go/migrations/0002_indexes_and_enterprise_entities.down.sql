-- Rollback migration 0002_indexes_and_enterprise_entities.sql

DROP INDEX IF EXISTS idx_migration_plans_status;
DROP INDEX IF EXISTS idx_integration_connections_provider;
DROP INDEX IF EXISTS idx_firewall_rules_enabled_dir;
DROP INDEX IF EXISTS idx_orchestrator_plans_kind;

DROP TABLE IF EXISTS migration_plans;
DROP TABLE IF EXISTS integration_connections;
DROP TABLE IF EXISTS snapshot_policies;
DROP TABLE IF EXISTS firewall_rules;
DROP TABLE IF EXISTS ceph_cluster_plans;
DROP TABLE IF EXISTS orchestrator_plans;

DROP INDEX IF EXISTS idx_audit_log_outcome;
DROP INDEX IF EXISTS idx_audit_log_actor;
DROP INDEX IF EXISTS idx_backup_archives_created_at;
DROP INDEX IF EXISTS idx_backup_archives_storage_id;
DROP INDEX IF EXISTS idx_backup_archives_vm_id;
DROP INDEX IF EXISTS idx_backup_archives_job_id;
DROP INDEX IF EXISTS idx_vms_owner_id;
DROP INDEX IF EXISTS idx_vms_network_id;
DROP INDEX IF EXISTS idx_vms_storage_pool_id;
DROP INDEX IF EXISTS idx_vms_node_id;
DROP INDEX IF EXISTS idx_networks_node_id;
DROP INDEX IF EXISTS idx_api_tokens_active;
DROP INDEX IF EXISTS idx_api_tokens_created_by;
