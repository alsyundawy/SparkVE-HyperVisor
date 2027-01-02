-- Rollback migration 0003_constraints_triggers_migrations.sql

DELETE FROM schema_migrations WHERE version = '0003_constraints_triggers_migrations';

ALTER TABLE integration_connections DROP CONSTRAINT IF EXISTS integration_connections_status_check;
ALTER TABLE integration_connections ADD CONSTRAINT integration_connections_status_check
  CHECK (status IN ('unverified', 'unreachable', 'unavailable'));

ALTER TABLE storage_pools DROP CONSTRAINT IF EXISTS chk_storage_secret_ref_scheme;
ALTER TABLE integration_connections DROP CONSTRAINT IF EXISTS chk_integration_secret_ref_scheme;
ALTER TABLE users DROP COLUMN IF EXISTS password_iter;
ALTER TABLE users DROP COLUMN IF EXISTS password_algo;
ALTER TABLE ha_policies DROP CONSTRAINT IF EXISTS chk_ha_policies_priority_nonneg;
ALTER TABLE api_tokens DROP CONSTRAINT IF EXISTS chk_api_tokens_expiry_after_create;
ALTER TABLE sessions DROP CONSTRAINT IF EXISTS chk_sessions_expiry_after_create;
ALTER TABLE storage_pools DROP CONSTRAINT IF EXISTS chk_storage_pools_total_nonneg;
ALTER TABLE storage_pools DROP CONSTRAINT IF EXISTS chk_storage_pools_used_nonneg;

DROP TRIGGER IF EXISTS trg_audit_log_no_delete ON audit_log;
DROP TRIGGER IF EXISTS trg_audit_log_no_update ON audit_log;
DROP FUNCTION IF EXISTS sparkve_forbid_audit_mutation();
DROP TABLE IF EXISTS schema_migrations;
