-- SparkVE Production PostgreSQL 17+ Schema — Forward-Compatible Migration 0003
-- Adds schema_migrations tracking, audit_log immutability triggers, tighter CHECK
-- constraints, and connected/verified integration statuses.
-- Note: Go runtime pgx/v5 integration must pin >= v5.9.2 to mitigate CVE-2026-41889.

CREATE TABLE IF NOT EXISTS schema_migrations (
  version     TEXT PRIMARY KEY,
  checksum    CHAR(64),
  applied_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
ALTER TABLE schema_migrations ADD COLUMN IF NOT EXISTS checksum CHAR(64);

-- Enforce append-only immutability on audit_log (SEC-FIX-06 / compliance invariant)
CREATE OR REPLACE FUNCTION sparkve_forbid_audit_mutation()
RETURNS TRIGGER AS $$
BEGIN
  IF TG_LEVEL = 'STATEMENT' THEN
    RAISE EXCEPTION 'audit_log is append-only; % operation rejected', TG_OP
      USING ERRCODE = 'integrity_constraint_violation';
  END IF;
  RAISE EXCEPTION 'audit_log is append-only; % operation rejected on seq %', TG_OP, OLD.seq
    USING ERRCODE = 'integrity_constraint_violation';
END;
$$ LANGUAGE plpgsql;

DROP TRIGGER IF EXISTS trg_audit_log_no_update ON audit_log;
CREATE TRIGGER trg_audit_log_no_update
  BEFORE UPDATE ON audit_log
  FOR EACH ROW EXECUTE FUNCTION sparkve_forbid_audit_mutation();

DROP TRIGGER IF EXISTS trg_audit_log_no_delete ON audit_log;
CREATE TRIGGER trg_audit_log_no_delete
  BEFORE DELETE ON audit_log
  FOR EACH ROW EXECUTE FUNCTION sparkve_forbid_audit_mutation();

DROP TRIGGER IF EXISTS trg_audit_log_no_truncate ON audit_log;
CREATE TRIGGER trg_audit_log_no_truncate
  BEFORE TRUNCATE ON audit_log
  FOR EACH STATEMENT EXECUTE FUNCTION sparkve_forbid_audit_mutation();

-- Additional defensive CHECK constraints (idempotent via DO block)
DO $$
BEGIN
  IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'chk_storage_pools_used_nonneg') THEN
    ALTER TABLE storage_pools ADD CONSTRAINT chk_storage_pools_used_nonneg
      CHECK (used_bytes IS NULL OR used_bytes >= 0);
  END IF;

  IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'chk_storage_pools_total_nonneg') THEN
    ALTER TABLE storage_pools ADD CONSTRAINT chk_storage_pools_total_nonneg
      CHECK (total_bytes IS NULL OR total_bytes >= 0);
  END IF;

  IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'chk_sessions_expiry_after_create') THEN
    ALTER TABLE sessions ADD CONSTRAINT chk_sessions_expiry_after_create
      CHECK (expires_at > created_at);
  END IF;

  IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'chk_api_tokens_expiry_after_create') THEN
    ALTER TABLE api_tokens ADD CONSTRAINT chk_api_tokens_expiry_after_create
      CHECK (expires_at IS NULL OR expires_at > created_at);
  END IF;

  IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'chk_ha_policies_priority_nonneg') THEN
    ALTER TABLE ha_policies ADD CONSTRAINT chk_ha_policies_priority_nonneg
      CHECK (priority >= 0 AND max_restart >= 0 AND max_relocate >= 0);
  END IF;

  ALTER TABLE users ADD COLUMN IF NOT EXISTS password_algo TEXT NOT NULL DEFAULT 'pbkdf2-sha256';
  ALTER TABLE users ADD COLUMN IF NOT EXISTS password_iter INTEGER NOT NULL DEFAULT 600000;
  IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'chk_users_password_iter_floor') THEN
    ALTER TABLE users ADD CONSTRAINT chk_users_password_iter_floor
      CHECK (password_iter >= 100000);
  END IF;

  IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'chk_integration_secret_ref_scheme') THEN
    ALTER TABLE integration_connections ADD CONSTRAINT chk_integration_secret_ref_scheme
      CHECK (secret_ref = '' OR secret_ref LIKE 'env:%' OR secret_ref LIKE 'vault:%');
  END IF;

  IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'chk_storage_secret_ref_scheme') THEN
    ALTER TABLE storage_pools ADD CONSTRAINT chk_storage_secret_ref_scheme
      CHECK (secret_ref IS NULL OR secret_ref = '' OR secret_ref LIKE 'env:%' OR secret_ref LIKE 'vault:%');
  END IF;
END;
$$;

-- Allow verified/connected statuses once live provider probes run
ALTER TABLE integration_connections DROP CONSTRAINT IF EXISTS integration_connections_status_check;
ALTER TABLE integration_connections ADD CONSTRAINT integration_connections_status_check
  CHECK (status IN ('unverified', 'connected', 'verified', 'unreachable', 'unavailable'));

INSERT INTO schema_migrations (version)
VALUES ('0001_initial_schema'), ('0002_indexes_and_enterprise_entities'), ('0003_constraints_triggers_migrations')
ON CONFLICT (version) DO NOTHING;
