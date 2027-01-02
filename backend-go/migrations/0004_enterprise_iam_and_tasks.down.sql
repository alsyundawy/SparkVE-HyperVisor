-- Rollback migration 0004_enterprise_iam_and_tasks.sql

DELETE FROM schema_migrations WHERE version = '0004_enterprise_iam_and_tasks';

-- Restore ha_policies.state superset check from 0001
ALTER TABLE ha_policies DROP CONSTRAINT IF EXISTS ha_policies_state_check;
ALTER TABLE ha_policies ADD CONSTRAINT ha_policies_state_check
  CHECK (state IN (
    'Healthy', 'Degraded', 'Suspected', 'Unreachable', 'FencingPending',
    'FencingConfirmed', 'RecoveryPending', 'Recovering', 'Recovered', 'Failed'
  ));

-- Drop added integrity constraints and indexes
ALTER TABLE audit_log DROP CONSTRAINT IF EXISTS chk_audit_log_prev_hash_hex64;
ALTER TABLE audit_log DROP CONSTRAINT IF EXISTS chk_audit_log_hash_hex64;
DROP INDEX IF EXISTS idx_audit_log_id_seq_num;
DROP INDEX IF EXISTS idx_migration_plans_created_at;
DROP INDEX IF EXISTS idx_domain_events_created_at;
DROP INDEX IF EXISTS idx_users_email_lower;

-- Revert table alters
ALTER TABLE api_tokens DROP COLUMN IF EXISTS scopes;

ALTER TABLE backup_archives DROP COLUMN IF EXISTS key_id;
ALTER TABLE backup_archives DROP COLUMN IF EXISTS checkpoint_name;
ALTER TABLE backup_archives DROP COLUMN IF EXISTS parent_archive_id;
ALTER TABLE backup_archives DROP COLUMN IF EXISTS notes;
ALTER TABLE backup_archives DROP COLUMN IF EXISTS compression;
ALTER TABLE backup_archives DROP COLUMN IF EXISTS format_version;
ALTER TABLE backup_archives DROP COLUMN IF EXISTS ciphertext_sha256;
ALTER TABLE backup_archives DROP COLUMN IF EXISTS protected;
ALTER TABLE backup_archives DROP COLUMN IF EXISTS vmid;
ALTER TABLE backup_archives DROP COLUMN IF EXISTS guest_kind;

ALTER TABLE backup_jobs DROP COLUMN IF EXISTS key_id;
ALTER TABLE backup_jobs DROP COLUMN IF EXISTS notification_mode;
ALTER TABLE backup_jobs DROP COLUMN IF EXISTS protected_default;
ALTER TABLE backup_jobs DROP COLUMN IF EXISTS prune_policy;
ALTER TABLE backup_jobs DROP COLUMN IF EXISTS calendar_event;
ALTER TABLE backup_jobs DROP COLUMN IF EXISTS notes_template;
ALTER TABLE backup_jobs DROP COLUMN IF EXISTS exclude_paths;
ALTER TABLE backup_jobs DROP COLUMN IF EXISTS fleecing_storage_id;
ALTER TABLE backup_jobs DROP COLUMN IF EXISTS zstd_threads;
ALTER TABLE backup_jobs DROP COLUMN IF EXISTS bwlimit_kbps;
ALTER TABLE backup_jobs DROP COLUMN IF EXISTS guest_kind;
UPDATE backup_jobs SET schedule_cron = '' WHERE schedule_cron IS NULL;
UPDATE backup_jobs SET retention_gfs = '' WHERE retention_gfs IS NULL;
ALTER TABLE backup_jobs ALTER COLUMN retention_gfs SET NOT NULL;
ALTER TABLE backup_jobs ALTER COLUMN schedule_cron SET NOT NULL;
UPDATE backup_jobs SET compression = 'zstd' WHERE compression NOT IN ('zstd', 'lz4', 'gzip');
ALTER TABLE backup_jobs DROP CONSTRAINT IF EXISTS backup_jobs_compression_check;
ALTER TABLE backup_jobs ADD CONSTRAINT backup_jobs_compression_check
  CHECK (compression IN ('zstd', 'lz4', 'gzip'));

ALTER TABLE storage_pools DROP COLUMN IF EXISTS node_scope;
ALTER TABLE storage_pools DROP COLUMN IF EXISTS max_protected_backups;
ALTER TABLE storage_pools DROP COLUMN IF EXISTS prune_policy;
ALTER TABLE storage_pools DROP COLUMN IF EXISTS level;
ALTER TABLE storage_pools DROP COLUMN IF EXISTS content_types;
UPDATE storage_pools SET pool_type = 'Local'
  WHERE pool_type NOT IN ('Local', 'Ceph-RBD', 'CephFS', 'NFS', 'ZFS', 'LVM-thin', 'iSCSI', 'FC', 'NVMe-oF');
ALTER TABLE storage_pools DROP CONSTRAINT IF EXISTS storage_pools_pool_type_check;
ALTER TABLE storage_pools ADD CONSTRAINT storage_pools_pool_type_check
  CHECK (pool_type IN ('Local', 'Ceph-RBD', 'CephFS', 'NFS', 'ZFS', 'LVM-thin', 'iSCSI', 'FC', 'NVMe-oF'));

UPDATE vms SET disk_format = 'qcow2' WHERE disk_format NOT IN ('qcow2', 'raw', 'rbd');
ALTER TABLE vms DROP CONSTRAINT IF EXISTS vms_disk_format_check;
ALTER TABLE vms ADD CONSTRAINT vms_disk_format_check
  CHECK (disk_format IN ('qcow2', 'raw', 'rbd'));

-- Drop PVE parity tables
DROP TABLE IF EXISTS resource_pools;
DROP TABLE IF EXISTS user_groups;
DROP TABLE IF EXISTS firewall_ip_aliases;
DROP TABLE IF EXISTS firewall_security_groups;
DROP TABLE IF EXISTS replication_jobs;
DROP INDEX IF EXISTS idx_resource_locks_expires_at;
DROP TABLE IF EXISTS resource_locks;
DROP TABLE IF EXISTS vmid_seq;
DROP TABLE IF EXISTS cluster_settings;

-- Drop alerting tables
DROP INDEX IF EXISTS idx_alert_events_rule_fired;
DROP INDEX IF EXISTS idx_alert_events_status_fired;
DROP TABLE IF EXISTS alert_events;
DROP TABLE IF EXISTS alert_rules;
DROP TABLE IF EXISTS notification_channels;

-- Drop immutable SLA reports and trigger function
DROP TRIGGER IF EXISTS trg_sla_reports_no_truncate ON sla_reports;
DROP TRIGGER IF EXISTS trg_sla_reports_no_delete ON sla_reports;
DROP TRIGGER IF EXISTS trg_sla_reports_no_update ON sla_reports;
DROP FUNCTION IF EXISTS sparkve_forbid_immutable_mutation();
DROP INDEX IF EXISTS idx_sla_reports_period;
DROP TABLE IF EXISTS sla_reports;

DROP INDEX IF EXISTS idx_sla_incidents_service_detected;
DROP INDEX IF EXISTS idx_sla_incidents_plane_detected;
DROP TABLE IF EXISTS sla_incidents;

DROP TRIGGER IF EXISTS trg_maintenance_windows_no_retroactive ON maintenance_windows;
DROP FUNCTION IF EXISTS sparkve_forbid_retroactive_maintenance();
DROP INDEX IF EXISTS idx_maintenance_windows_range;
DROP TABLE IF EXISTS maintenance_windows;
DROP TABLE IF EXISTS sla_targets;

-- Drop telemetry rollups and annotations
DROP INDEX IF EXISTS idx_metric_annotations_lookup;
DROP TABLE IF EXISTS metric_annotations;
DROP TABLE IF EXISTS metric_rollups_1d;
DROP TABLE IF EXISTS metric_rollups_1h;
DROP TABLE IF EXISTS metric_rollups_5m;

-- Drop IAM, auth challenges, reconciler & task engine tables
DROP TABLE IF EXISTS cloudinit_templates;
DROP TABLE IF EXISTS os_images;
DROP TABLE IF EXISTS ip_pools;
DROP INDEX IF EXISTS idx_tasks_resource;
DROP INDEX IF EXISTS idx_tasks_node_created;
DROP INDEX IF EXISTS idx_tasks_status_created;
DROP TABLE IF EXISTS tasks;
DROP TABLE IF EXISTS desired_vms;
DROP INDEX IF EXISTS idx_auth_challenges_user_kind;
DROP INDEX IF EXISTS idx_auth_challenges_expires_at;
DROP TABLE IF EXISTS auth_challenges;
DROP TABLE IF EXISTS idp_configs;
DROP INDEX IF EXISTS idx_webauthn_credentials_user_id;
DROP TABLE IF EXISTS webauthn_credentials;
DROP TABLE IF EXISTS totp_enrollments;
