-- SparkVE Production PostgreSQL 17+ Schema — Forward-Compatible Migration 0004
-- Enterprise IAM, async tasks, multi-layer telemetry rollups, dual-plane SLA v2,
-- immutable SLA reports, alerting, PVE parity tables, and 0001 schema fixes (B20).
-- Reference Date: 2027-01-01

-- ============================================================================
-- 1. IAM, Auth Challenges, Reconciler & Async Task Engine
-- ============================================================================

CREATE TABLE IF NOT EXISTS totp_enrollments (
  user_id            TEXT PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
  pending_secret_enc BYTEA,
  active_secret_enc  BYTEA,
  key_id             TEXT,
  last_used_step     BIGINT NOT NULL DEFAULT 0 CHECK (last_used_step >= 0),
  recovery_hashes    TEXT[] NOT NULL DEFAULT '{}',
  enabled            BOOLEAN NOT NULL DEFAULT FALSE,
  enrolled_at        TIMESTAMPTZ,
  updated_at         TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  CONSTRAINT chk_totp_enabled_material CHECK (
    NOT enabled OR (active_secret_enc IS NOT NULL AND key_id IS NOT NULL AND key_id <> '')
  )
);

CREATE TABLE IF NOT EXISTS webauthn_credentials (
  id               TEXT PRIMARY KEY,
  user_id          TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  credential_id    BYTEA NOT NULL UNIQUE,
  public_key       BYTEA NOT NULL,
  attestation_type TEXT NOT NULL DEFAULT 'none',
  aaguid           UUID,
  sign_count       BIGINT NOT NULL DEFAULT 0 CHECK (sign_count >= 0),
  transports       TEXT[] NOT NULL DEFAULT '{}',
  label            TEXT NOT NULL,
  backup_eligible  BOOLEAN NOT NULL DEFAULT FALSE,
  backup_state     BOOLEAN NOT NULL DEFAULT FALSE,
  last_used_at     TIMESTAMPTZ,
  created_at       TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_webauthn_credentials_user_id ON webauthn_credentials(user_id);

CREATE TABLE IF NOT EXISTS idp_configs (
  id            TEXT PRIMARY KEY,
  kind          TEXT NOT NULL CHECK (kind IN ('oidc', 'saml', 'ldap')),
  name          TEXT NOT NULL UNIQUE,
  enabled       BOOLEAN NOT NULL DEFAULT FALSE,
  issuer_url    TEXT NOT NULL,
  client_id     TEXT NOT NULL DEFAULT '',
  secret_ref    TEXT NOT NULL DEFAULT '' CHECK (secret_ref = '' OR secret_ref LIKE 'env:%' OR secret_ref LIKE 'vault:%'),
  secret_enc    BYTEA,
  key_id        TEXT,
  metadata_json JSONB NOT NULL DEFAULT '{}'::jsonb,
  role_mapping  JSONB NOT NULL DEFAULT '{}'::jsonb,
  created_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  updated_at    TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS auth_challenges (
  id                TEXT PRIMARY KEY,
  kind              TEXT NOT NULL CHECK (kind IN ('totp_login', 'oidc_state', 'saml_request', 'webauthn')),
  user_id           TEXT REFERENCES users(id) ON DELETE CASCADE,
  challenge_hash    CHAR(64) NOT NULL UNIQUE CHECK (challenge_hash ~ '^[0-9a-f]{64}$'),
  nonce_hash        CHAR(64) CHECK (nonce_hash IS NULL OR nonce_hash ~ '^[0-9a-f]{64}$'),
  pkce_verifier_enc BYTEA,
  key_id            TEXT,
  metadata          JSONB NOT NULL DEFAULT '{}'::jsonb,
  consumed_at       TIMESTAMPTZ,
  expires_at        TIMESTAMPTZ NOT NULL,
  created_at        TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  CHECK (expires_at > created_at)
);

CREATE INDEX IF NOT EXISTS idx_auth_challenges_expires_at ON auth_challenges(expires_at);
CREATE INDEX IF NOT EXISTS idx_auth_challenges_user_kind ON auth_challenges(user_id, kind);

CREATE TABLE IF NOT EXISTS desired_vms (
  vm_id      TEXT PRIMARY KEY,
  name       TEXT NOT NULL,
  node_id    TEXT NOT NULL,
  power_state TEXT NOT NULL CHECK (power_state IN ('running', 'stopped')),
  vcpus      INTEGER NOT NULL CHECK (vcpus BETWEEN 1 AND 256),
  memory_gb  INTEGER NOT NULL CHECK (memory_gb >= 1),
  generation BIGINT NOT NULL DEFAULT 1 CHECK (generation >= 1),
  spec_json  JSONB NOT NULL DEFAULT '{}'::jsonb,
  updated_by TEXT,
  updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS tasks (
  seq             BIGINT GENERATED ALWAYS AS IDENTITY,
  id              TEXT PRIMARY KEY,
  task_type       TEXT NOT NULL,
  resource_type   TEXT NOT NULL DEFAULT '',
  resource_id     TEXT NOT NULL DEFAULT '',
  node_id         TEXT NOT NULL DEFAULT 'local',
  actor           TEXT NOT NULL,
  status          TEXT NOT NULL DEFAULT 'queued' CHECK (status IN ('queued', 'running', 'succeeded', 'failed', 'cancelled', 'timed_out')),
  progress_pct    INTEGER NOT NULL DEFAULT 0 CHECK (progress_pct BETWEEN 0 AND 100),
  payload         JSONB NOT NULL DEFAULT '{}'::jsonb,
  result          JSONB,
  error_message   TEXT,
  log_lines       JSONB NOT NULL DEFAULT '[]'::jsonb,
  started_at      TIMESTAMPTZ,
  finished_at     TIMESTAMPTZ,
  timeout_seconds INTEGER NOT NULL DEFAULT 300 CHECK (timeout_seconds > 0),
  created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  updated_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  CHECK (finished_at IS NULL OR started_at IS NULL OR finished_at >= started_at)
);

CREATE INDEX IF NOT EXISTS idx_tasks_status_created ON tasks(status, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_tasks_node_created ON tasks(node_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_tasks_resource ON tasks(resource_type, resource_id);

CREATE TABLE IF NOT EXISTS ip_pools (
  id            TEXT PRIMARY KEY,
  name          TEXT NOT NULL UNIQUE,
  interface_name TEXT NOT NULL,
  network_cidr  CIDR NOT NULL,
  gateway       INET,
  dns1          INET,
  dns2          INET,
  start_ip      INET NOT NULL,
  end_ip        INET NOT NULL,
  total_ips     INTEGER NOT NULL CHECK (total_ips >= 1),
  assigned_ips  JSONB NOT NULL DEFAULT '{}'::jsonb,
  enabled       BOOLEAN NOT NULL DEFAULT TRUE,
  created_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  updated_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  CHECK (end_ip >= start_ip)
);

CREATE TABLE IF NOT EXISTS os_images (
  id              TEXT PRIMARY KEY,
  name            TEXT NOT NULL,
  filename        TEXT NOT NULL UNIQUE,
  kind            TEXT NOT NULL CHECK (kind IN ('iso', 'base-image')),
  os_family       TEXT NOT NULL,
  version         TEXT NOT NULL DEFAULT '',
  size_bytes      BIGINT NOT NULL DEFAULT 0 CHECK (size_bytes >= 0),
  format          TEXT NOT NULL CHECK (format IN ('iso', 'qcow2', 'raw', 'vmdk')),
  storage_pool    TEXT NOT NULL,
  checksum_sha256 CHAR(64) NOT NULL DEFAULT '' CHECK (checksum_sha256 = '' OR checksum_sha256 ~ '^[0-9a-f]{64}$'),
  uploaded_at     TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS cloudinit_templates (
  id                 TEXT PRIMARY KEY,
  name               TEXT NOT NULL UNIQUE,
  os_family          TEXT NOT NULL,
  default_user       TEXT NOT NULL,
  packages           TEXT[] NOT NULL DEFAULT '{}',
  ssh_key_configured BOOLEAN NOT NULL DEFAULT FALSE,
  user_data_snippet  TEXT NOT NULL DEFAULT '',
  updated_at         TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- ============================================================================
-- 2. Partitioned Multi-Layer Telemetry Rollups (supports scope='ops:<domain>')
-- ============================================================================

CREATE TABLE IF NOT EXISTS metric_rollups_5m (
  scope          TEXT NOT NULL CHECK (scope ~ '^(node|vm|ct|storage|ops:[a-z0-9][a-z0-9_-]*)$'),
  entity_id      TEXT NOT NULL,
  metric_name    TEXT NOT NULL,
  schema_version TEXT NOT NULL,
  bucket_ts      TIMESTAMPTZ NOT NULL,
  node_id        TEXT NOT NULL DEFAULT '',
  samples_count  INTEGER NOT NULL CHECK (samples_count > 0),
  val_avg        DOUBLE PRECISION NOT NULL,
  val_min        DOUBLE PRECISION NOT NULL,
  val_max        DOUBLE PRECISION NOT NULL,
  val_sum        DOUBLE PRECISION NOT NULL,
  PRIMARY KEY (scope, entity_id, metric_name, schema_version, bucket_ts)
) PARTITION BY RANGE (bucket_ts);

CREATE TABLE IF NOT EXISTS metric_rollups_5m_default PARTITION OF metric_rollups_5m DEFAULT;
CREATE INDEX IF NOT EXISTS idx_metric_rollups_5m_bucket_brin ON metric_rollups_5m USING brin (bucket_ts);

CREATE TABLE IF NOT EXISTS metric_rollups_1h (
  scope          TEXT NOT NULL CHECK (scope ~ '^(node|vm|ct|storage|ops:[a-z0-9][a-z0-9_-]*)$'),
  entity_id      TEXT NOT NULL,
  metric_name    TEXT NOT NULL,
  schema_version TEXT NOT NULL,
  bucket_ts      TIMESTAMPTZ NOT NULL,
  node_id        TEXT NOT NULL DEFAULT '',
  samples_count  INTEGER NOT NULL CHECK (samples_count > 0),
  val_avg        DOUBLE PRECISION NOT NULL,
  val_min        DOUBLE PRECISION NOT NULL,
  val_max        DOUBLE PRECISION NOT NULL,
  val_sum        DOUBLE PRECISION NOT NULL,
  PRIMARY KEY (scope, entity_id, metric_name, schema_version, bucket_ts)
) PARTITION BY RANGE (bucket_ts);

CREATE TABLE IF NOT EXISTS metric_rollups_1h_default PARTITION OF metric_rollups_1h DEFAULT;
CREATE INDEX IF NOT EXISTS idx_metric_rollups_1h_bucket_brin ON metric_rollups_1h USING brin (bucket_ts);

CREATE TABLE IF NOT EXISTS metric_rollups_1d (
  scope          TEXT NOT NULL CHECK (scope ~ '^(node|vm|ct|storage|ops:[a-z0-9][a-z0-9_-]*)$'),
  entity_id      TEXT NOT NULL,
  metric_name    TEXT NOT NULL,
  schema_version TEXT NOT NULL,
  bucket_ts      TIMESTAMPTZ NOT NULL,
  node_id        TEXT NOT NULL DEFAULT '',
  samples_count  INTEGER NOT NULL CHECK (samples_count > 0),
  val_avg        DOUBLE PRECISION NOT NULL,
  val_min        DOUBLE PRECISION NOT NULL,
  val_max        DOUBLE PRECISION NOT NULL,
  val_sum        DOUBLE PRECISION NOT NULL,
  PRIMARY KEY (scope, entity_id, metric_name, schema_version, bucket_ts)
) PARTITION BY RANGE (bucket_ts);

CREATE TABLE IF NOT EXISTS metric_rollups_1d_default PARTITION OF metric_rollups_1d DEFAULT;
CREATE INDEX IF NOT EXISTS idx_metric_rollups_1d_bucket_brin ON metric_rollups_1d USING brin (bucket_ts);

-- Pre-create current + 2 future UTC monthly partitions for immediate writes.
DO $$
DECLARE
  parent_tbl TEXT;
  base_month TIMESTAMPTZ := date_trunc('month', NOW() AT TIME ZONE 'UTC') AT TIME ZONE 'UTC';
  part_start TIMESTAMPTZ;
  part_end   TIMESTAMPTZ;
  part_name  TEXT;
  i          INT;
BEGIN
  FOREACH parent_tbl IN ARRAY ARRAY['metric_rollups_5m', 'metric_rollups_1h', 'metric_rollups_1d'] LOOP
    FOR i IN 0..2 LOOP
      part_start := base_month + make_interval(months => i);
      part_end   := base_month + make_interval(months => i + 1);
      part_name  := format('%s_%s', parent_tbl, to_char(part_start AT TIME ZONE 'UTC', 'YYYY_MM'));
      EXECUTE format(
        'CREATE TABLE IF NOT EXISTS %I PARTITION OF %I FOR VALUES FROM (%L) TO (%L)',
        part_name, parent_tbl, part_start, part_end
      );
    END LOOP;
  END LOOP;
END;
$$;

CREATE TABLE IF NOT EXISTS metric_annotations (
  id         BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  scope      TEXT NOT NULL,
  entity_id  TEXT NOT NULL DEFAULT '',
  node_id    TEXT NOT NULL DEFAULT '',
  title      TEXT NOT NULL,
  note       TEXT NOT NULL DEFAULT '',
  category   TEXT NOT NULL DEFAULT 'ops' CHECK (category IN ('ops', 'deploy', 'incident', 'maintenance', 'upgrade')),
  actor      TEXT NOT NULL,
  ts         TIMESTAMPTZ NOT NULL,
  created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_metric_annotations_lookup ON metric_annotations(scope, entity_id, ts DESC);

-- ============================================================================
-- 3. Dual-Plane SLA v2, Maintenance Windows, Incidents & Immutable Reports
-- ============================================================================

CREATE TABLE IF NOT EXISTS sla_targets (
  id             TEXT PRIMARY KEY,
  service_key    TEXT NOT NULL,
  scope_pool_id  TEXT,
  plane          TEXT NOT NULL CHECK (plane IN ('control', 'data')),
  target_slo_pct NUMERIC(7,4) NOT NULL CHECK (target_slo_pct > 0 AND target_slo_pct < 100),
  window_days    INTEGER NOT NULL DEFAULT 30 CHECK (window_days BETWEEN 1 AND 366),
  description    TEXT NOT NULL DEFAULT '',
  enabled        BOOLEAN NOT NULL DEFAULT TRUE,
  updated_by     TEXT,
  created_at     TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  updated_at     TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  CONSTRAINT uq_sla_targets_service_scope_plane UNIQUE NULLS NOT DISTINCT (service_key, scope_pool_id, plane)
);

CREATE TABLE IF NOT EXISTS maintenance_windows (
  id            TEXT PRIMARY KEY,
  title         TEXT NOT NULL,
  plane         TEXT NOT NULL CHECK (plane IN ('control', 'data', 'both')),
  service_key   TEXT,
  scope_pool_id TEXT,
  node_id       TEXT,
  starts_at     TIMESTAMPTZ NOT NULL,
  ends_at       TIMESTAMPTZ NOT NULL,
  reason        TEXT NOT NULL DEFAULT '',
  created_by    TEXT NOT NULL,
  approved_by   TEXT,
  cancelled_at  TIMESTAMPTZ,
  created_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  CHECK (ends_at > starts_at)
);

CREATE INDEX IF NOT EXISTS idx_maintenance_windows_range ON maintenance_windows(starts_at, ends_at) WHERE cancelled_at IS NULL;

CREATE OR REPLACE FUNCTION sparkve_forbid_retroactive_maintenance()
RETURNS TRIGGER AS $$
BEGIN
  IF TG_OP = 'INSERT' AND NEW.starts_at < NOW() THEN
    RAISE EXCEPTION 'retroactive maintenance_windows rejected: starts_at (%) precedes current time', NEW.starts_at
      USING ERRCODE = 'check_violation';
  END IF;
  IF TG_OP = 'UPDATE' AND NEW.starts_at IS DISTINCT FROM OLD.starts_at AND NEW.starts_at < NOW() THEN
    RAISE EXCEPTION 'retroactive maintenance_windows update rejected: starts_at (%) precedes current time', NEW.starts_at
      USING ERRCODE = 'check_violation';
  END IF;
  RETURN NEW;
END;
$$ LANGUAGE plpgsql;

DROP TRIGGER IF EXISTS trg_maintenance_windows_no_retroactive ON maintenance_windows;
CREATE TRIGGER trg_maintenance_windows_no_retroactive
  BEFORE INSERT OR UPDATE ON maintenance_windows
  FOR EACH ROW EXECUTE FUNCTION sparkve_forbid_retroactive_maintenance();

CREATE TABLE IF NOT EXISTS sla_incidents (
  id              TEXT PRIMARY KEY,
  plane           TEXT NOT NULL CHECK (plane IN ('control', 'data')),
  severity        TEXT NOT NULL CHECK (severity IN ('sev1', 'sev2', 'sev3', 'sev4')),
  service         TEXT NOT NULL,
  scope_pool_id   TEXT,
  affected_guests TEXT[] NOT NULL DEFAULT '{}',
  summary         TEXT NOT NULL,
  root_cause      TEXT NOT NULL DEFAULT '',
  postmortem_ref  TEXT NOT NULL DEFAULT '',
  detected_at     TIMESTAMPTZ NOT NULL,
  acknowledged_at TIMESTAMPTZ,
  resolved_at     TIMESTAMPTZ,
  created_by      TEXT NOT NULL,
  created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  updated_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  CHECK (resolved_at IS NULL OR resolved_at >= detected_at),
  CHECK (acknowledged_at IS NULL OR acknowledged_at >= detected_at)
);

CREATE INDEX IF NOT EXISTS idx_sla_incidents_plane_detected ON sla_incidents(plane, detected_at DESC);
CREATE INDEX IF NOT EXISTS idx_sla_incidents_service_detected ON sla_incidents(service, detected_at DESC);

CREATE TABLE IF NOT EXISTS sla_reports (
  seq                BIGINT GENERATED ALWAYS AS IDENTITY,
  id                 TEXT PRIMARY KEY,
  doc_id             TEXT NOT NULL UNIQUE,
  period_kind        TEXT NOT NULL CHECK (period_kind IN ('monthly', 'quarterly', 'custom')),
  period_start       TIMESTAMPTZ NOT NULL,
  period_end         TIMESTAMPTZ NOT NULL,
  snapshot_json      JSONB NOT NULL,
  fingerprint_sha256 CHAR(64) NOT NULL CHECK (fingerprint_sha256 ~ '^[0-9a-f]{64}$'),
  generated_by       TEXT NOT NULL,
  generated_at       TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  CHECK (period_end > period_start)
);

CREATE INDEX IF NOT EXISTS idx_sla_reports_period ON sla_reports(period_start DESC, period_end DESC);

-- Generic append-only immutability trigger function (never hardcodes OLD.seq).
CREATE OR REPLACE FUNCTION sparkve_forbid_immutable_mutation()
RETURNS TRIGGER AS $$
BEGIN
  IF TG_LEVEL = 'STATEMENT' THEN
    RAISE EXCEPTION '% is append-only; % operation rejected', TG_TABLE_NAME, TG_OP
      USING ERRCODE = 'integrity_constraint_violation';
  END IF;
  RAISE EXCEPTION '% is append-only; % operation rejected', TG_TABLE_NAME, TG_OP
    USING ERRCODE = 'integrity_constraint_violation';
END;
$$ LANGUAGE plpgsql;

DROP TRIGGER IF EXISTS trg_sla_reports_no_update ON sla_reports;
CREATE TRIGGER trg_sla_reports_no_update
  BEFORE UPDATE ON sla_reports
  FOR EACH ROW EXECUTE FUNCTION sparkve_forbid_immutable_mutation();

DROP TRIGGER IF EXISTS trg_sla_reports_no_delete ON sla_reports;
CREATE TRIGGER trg_sla_reports_no_delete
  BEFORE DELETE ON sla_reports
  FOR EACH ROW EXECUTE FUNCTION sparkve_forbid_immutable_mutation();

DROP TRIGGER IF EXISTS trg_sla_reports_no_truncate ON sla_reports;
CREATE TRIGGER trg_sla_reports_no_truncate
  BEFORE TRUNCATE ON sla_reports
  FOR EACH STATEMENT EXECUTE FUNCTION sparkve_forbid_immutable_mutation();

DO $$
DECLARE
  app_role TEXT;
BEGIN
  FOREACH app_role IN ARRAY ARRAY['sparkve', 'sparkve_app'] LOOP
    IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = app_role) THEN
      EXECUTE format('REVOKE UPDATE, DELETE, TRUNCATE ON TABLE sla_reports FROM %I', app_role);
    END IF;
  END LOOP;
END;
$$;

-- ============================================================================
-- 4. Alerting & Notification Channels
-- ============================================================================

CREATE TABLE IF NOT EXISTS notification_channels (
  id           TEXT PRIMARY KEY,
  name         TEXT NOT NULL UNIQUE,
  channel_type TEXT NOT NULL CHECK (channel_type IN ('webhook', 'smtp', 'slack', 'pagerduty', 'telegram', 'syslog')),
  endpoint     TEXT NOT NULL,
  secret_ref   TEXT NOT NULL DEFAULT '' CHECK (secret_ref = '' OR secret_ref LIKE 'env:%' OR secret_ref LIKE 'vault:%'),
  config_json  JSONB NOT NULL DEFAULT '{}'::jsonb,
  enabled      BOOLEAN NOT NULL DEFAULT TRUE,
  created_at   TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  updated_at   TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS alert_rules (
  id               TEXT PRIMARY KEY,
  name             TEXT NOT NULL UNIQUE,
  scope            TEXT NOT NULL,
  metric_name      TEXT NOT NULL,
  operator         TEXT NOT NULL CHECK (operator IN ('gt', 'gte', 'lt', 'lte', 'eq', 'neq')),
  threshold        DOUBLE PRECISION NOT NULL,
  duration_seconds INTEGER NOT NULL DEFAULT 60 CHECK (duration_seconds >= 0),
  severity         TEXT NOT NULL CHECK (severity IN ('info', 'warning', 'critical')),
  channel_ids      TEXT[] NOT NULL DEFAULT '{}',
  labels           JSONB NOT NULL DEFAULT '{}'::jsonb,
  enabled          BOOLEAN NOT NULL DEFAULT TRUE,
  created_at       TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  updated_at       TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS alert_events (
  seq             BIGINT GENERATED ALWAYS AS IDENTITY,
  id              TEXT PRIMARY KEY,
  rule_id         TEXT REFERENCES alert_rules(id) ON DELETE SET NULL,
  rule_name       TEXT NOT NULL,
  scope           TEXT NOT NULL,
  entity_id       TEXT NOT NULL,
  severity        TEXT NOT NULL CHECK (severity IN ('info', 'warning', 'critical')),
  status          TEXT NOT NULL CHECK (status IN ('firing', 'acknowledged', 'resolved', 'silenced')),
  value           DOUBLE PRECISION,
  threshold       DOUBLE PRECISION,
  message         TEXT NOT NULL,
  labels          JSONB NOT NULL DEFAULT '{}'::jsonb,
  fired_at        TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  acknowledged_at TIMESTAMPTZ,
  acknowledged_by TEXT,
  resolved_at     TIMESTAMPTZ,
  CHECK (resolved_at IS NULL OR resolved_at >= fired_at)
);

CREATE INDEX IF NOT EXISTS idx_alert_events_status_fired ON alert_events(status, fired_at DESC);
CREATE INDEX IF NOT EXISTS idx_alert_events_rule_fired ON alert_events(rule_id, fired_at DESC);

-- ============================================================================
-- 5. PVE Parity Tables (Cluster Settings, VMID Seq, Locks, Replication, FW, IAM)
-- ============================================================================

CREATE TABLE IF NOT EXISTS cluster_settings (
  key        TEXT PRIMARY KEY,
  value_json JSONB NOT NULL DEFAULT '{}'::jsonb,
  updated_by TEXT,
  updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS vmid_seq (
  id         TEXT PRIMARY KEY,
  name       TEXT NOT NULL UNIQUE,
  low        INTEGER NOT NULL CHECK (low >= 100),
  high       INTEGER NOT NULL,
  next_val   INTEGER NOT NULL,
  updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  CHECK (high > low),
  CHECK (next_val >= low AND next_val <= high)
);

CREATE TABLE IF NOT EXISTS resource_locks (
  resource_key TEXT PRIMARY KEY,
  lock_kind    TEXT NOT NULL CHECK (lock_kind IN ('backup', 'migrate', 'snapshot', 'rollback', 'resize', 'clone', 'maintenance', 'upgrade', 'custom')),
  holder_id    TEXT NOT NULL,
  task_id      TEXT REFERENCES tasks(id) ON DELETE SET NULL,
  acquired_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  expires_at   TIMESTAMPTZ NOT NULL,
  CHECK (expires_at > acquired_at)
);

CREATE INDEX IF NOT EXISTS idx_resource_locks_expires_at ON resource_locks(expires_at);

CREATE TABLE IF NOT EXISTS replication_jobs (
  id              TEXT PRIMARY KEY,
  vm_id           TEXT NOT NULL,
  target_node     TEXT NOT NULL,
  schedule_cron   TEXT NOT NULL,
  rate_limit_mbps INTEGER CHECK (rate_limit_mbps IS NULL OR rate_limit_mbps > 0),
  enabled         BOOLEAN NOT NULL DEFAULT TRUE,
  last_sync_at    TIMESTAMPTZ,
  last_duration_s INTEGER CHECK (last_duration_s IS NULL OR last_duration_s >= 0),
  last_status     TEXT NOT NULL DEFAULT 'scheduled' CHECK (last_status IN ('scheduled', 'running', 'ok', 'error', 'disabled')),
  last_error      TEXT,
  comment         TEXT NOT NULL DEFAULT '',
  created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  updated_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  UNIQUE (vm_id, target_node)
);

CREATE TABLE IF NOT EXISTS firewall_security_groups (
  id         TEXT PRIMARY KEY,
  name       TEXT NOT NULL UNIQUE,
  comment    TEXT NOT NULL DEFAULT '',
  rules_json JSONB NOT NULL DEFAULT '[]'::jsonb,
  created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS firewall_ip_aliases (
  id         TEXT PRIMARY KEY,
  name       TEXT NOT NULL UNIQUE,
  cidr       CIDR NOT NULL,
  comment    TEXT NOT NULL DEFAULT '',
  created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS user_groups (
  id          TEXT PRIMARY KEY,
  name        TEXT NOT NULL UNIQUE,
  description TEXT NOT NULL DEFAULT '',
  members     TEXT[] NOT NULL DEFAULT '{}',
  roles       TEXT[] NOT NULL DEFAULT '{}',
  created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  updated_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS resource_pools (
  id              TEXT PRIMARY KEY,
  name            TEXT NOT NULL UNIQUE,
  comment         TEXT NOT NULL DEFAULT '',
  member_vms      TEXT[] NOT NULL DEFAULT '{}',
  member_storages TEXT[] NOT NULL DEFAULT '{}',
  created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  updated_at      TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- ============================================================================
-- 6. Forward-Compatible Alters on Existing Tables (0001–0003)
-- ============================================================================

-- vms.disk_format: widen to include vmdk
ALTER TABLE vms DROP CONSTRAINT IF EXISTS vms_disk_format_check;
ALTER TABLE vms ADD CONSTRAINT vms_disk_format_check
  CHECK (disk_format IN ('qcow2', 'raw', 'rbd', 'vmdk'));

-- storage_pools: widen pool_type + add PVE/S3/PBS metadata columns
ALTER TABLE storage_pools DROP CONSTRAINT IF EXISTS storage_pools_pool_type_check;
ALTER TABLE storage_pools ADD CONSTRAINT storage_pools_pool_type_check
  CHECK (pool_type IN (
    'Local', 'Ceph-RBD', 'CephFS', 'NFS', 'ZFS', 'LVM-thin', 'iSCSI', 'FC', 'NVMe-oF',
    'cifs', 'smb', 'btrfs', 's3', 'pbs'
  ));
ALTER TABLE storage_pools ADD COLUMN IF NOT EXISTS content_types TEXT[] NOT NULL DEFAULT '{}';
ALTER TABLE storage_pools ADD COLUMN IF NOT EXISTS level TEXT NOT NULL DEFAULT '';
ALTER TABLE storage_pools ADD COLUMN IF NOT EXISTS prune_policy JSONB NOT NULL DEFAULT '{}'::jsonb;
ALTER TABLE storage_pools ADD COLUMN IF NOT EXISTS max_protected_backups INTEGER CHECK (max_protected_backups IS NULL OR max_protected_backups >= 0);
ALTER TABLE storage_pools ADD COLUMN IF NOT EXISTS node_scope TEXT[] NOT NULL DEFAULT '{}';
ALTER TABLE storage_pools ADD COLUMN IF NOT EXISTS shared BOOLEAN NOT NULL DEFAULT FALSE;

-- backup_jobs: widen compression, relax NOT NULL for calendar_event/prune_policy transition,
-- add extended scheduling/encryption fields (mode & compression already exist in 0001).
ALTER TABLE backup_jobs DROP CONSTRAINT IF EXISTS backup_jobs_compression_check;
ALTER TABLE backup_jobs ADD CONSTRAINT backup_jobs_compression_check
  CHECK (compression IN ('zstd', 'lz4', 'gzip', 'pigz', 'lzo', 'none'));
ALTER TABLE backup_jobs ALTER COLUMN schedule_cron DROP NOT NULL;
ALTER TABLE backup_jobs ALTER COLUMN retention_gfs DROP NOT NULL;
ALTER TABLE backup_jobs ADD COLUMN IF NOT EXISTS guest_kind TEXT NOT NULL DEFAULT 'vm' CHECK (guest_kind IN ('vm', 'ct', 'all'));
ALTER TABLE backup_jobs ADD COLUMN IF NOT EXISTS bwlimit_kbps INTEGER CHECK (bwlimit_kbps IS NULL OR bwlimit_kbps >= 0);
ALTER TABLE backup_jobs ADD COLUMN IF NOT EXISTS zstd_threads INTEGER CHECK (zstd_threads IS NULL OR zstd_threads >= 0);
ALTER TABLE backup_jobs ADD COLUMN IF NOT EXISTS fleecing_storage_id TEXT REFERENCES storage_pools(id) ON DELETE SET NULL;
ALTER TABLE backup_jobs ADD COLUMN IF NOT EXISTS exclude_paths TEXT[] NOT NULL DEFAULT '{}';
ALTER TABLE backup_jobs ADD COLUMN IF NOT EXISTS notes_template TEXT NOT NULL DEFAULT '';
ALTER TABLE backup_jobs ADD COLUMN IF NOT EXISTS calendar_event TEXT;
ALTER TABLE backup_jobs ADD COLUMN IF NOT EXISTS prune_policy JSONB NOT NULL DEFAULT '{}'::jsonb;
ALTER TABLE backup_jobs ADD COLUMN IF NOT EXISTS protected_default BOOLEAN NOT NULL DEFAULT FALSE;
ALTER TABLE backup_jobs ADD COLUMN IF NOT EXISTS notification_mode TEXT NOT NULL DEFAULT 'auto' CHECK (notification_mode IN ('auto', 'always', 'failure-only', 'never'));
ALTER TABLE backup_jobs ADD COLUMN IF NOT EXISTS key_id TEXT;

-- backup_archives: add extended archive/checkpoint/encryption fields
-- (encrypted & verified_at already exist in 0001).
ALTER TABLE backup_archives ADD COLUMN IF NOT EXISTS guest_kind TEXT NOT NULL DEFAULT 'vm' CHECK (guest_kind IN ('vm', 'ct'));
ALTER TABLE backup_archives ADD COLUMN IF NOT EXISTS vmid INTEGER;
ALTER TABLE backup_archives ADD COLUMN IF NOT EXISTS protected BOOLEAN NOT NULL DEFAULT FALSE;
ALTER TABLE backup_archives ADD COLUMN IF NOT EXISTS ciphertext_sha256 CHAR(64) CHECK (ciphertext_sha256 IS NULL OR ciphertext_sha256 ~ '^[0-9a-f]{64}$');
ALTER TABLE backup_archives ADD COLUMN IF NOT EXISTS format_version TEXT NOT NULL DEFAULT 'v1';
ALTER TABLE backup_archives ADD COLUMN IF NOT EXISTS compression TEXT NOT NULL DEFAULT 'zstd' CHECK (compression IN ('zstd', 'lz4', 'gzip', 'pigz', 'lzo', 'none'));
ALTER TABLE backup_archives ADD COLUMN IF NOT EXISTS notes TEXT NOT NULL DEFAULT '';
ALTER TABLE backup_archives ADD COLUMN IF NOT EXISTS parent_archive_id TEXT REFERENCES backup_archives(id) ON DELETE SET NULL;
ALTER TABLE backup_archives ADD COLUMN IF NOT EXISTS checkpoint_name TEXT;
ALTER TABLE backup_archives ADD COLUMN IF NOT EXISTS key_id TEXT;

-- api_tokens: scoped tokens (e.g. metrics:scrape)
ALTER TABLE api_tokens ADD COLUMN IF NOT EXISTS scopes TEXT[] NOT NULL DEFAULT '{}';

-- ============================================================================
-- 7. Missing Integrity Constraints, Indexes & HA State Alignment
-- ============================================================================

CREATE UNIQUE INDEX IF NOT EXISTS idx_users_email_lower ON users (LOWER(email));
CREATE INDEX IF NOT EXISTS idx_domain_events_created_at ON domain_events(created_at DESC);
CREATE INDEX IF NOT EXISTS idx_migration_plans_created_at ON migration_plans(created_at DESC);
CREATE INDEX IF NOT EXISTS idx_audit_log_id_seq_num
  ON audit_log ((CAST(SUBSTRING(id FROM '^aud-([0-9]+)$') AS BIGINT)))
  WHERE id ~ '^aud-[0-9]+$';

DO $$
BEGIN
  IF NOT EXISTS (
    SELECT 1 FROM pg_constraint
    WHERE conname = 'chk_audit_log_hash_hex64' AND conrelid = 'audit_log'::regclass
  ) THEN
    ALTER TABLE audit_log ADD CONSTRAINT chk_audit_log_hash_hex64
      CHECK (hash ~ '^[0-9a-f]{64}$');
  END IF;

  IF NOT EXISTS (
    SELECT 1 FROM pg_constraint
    WHERE conname = 'chk_audit_log_prev_hash_hex64' AND conrelid = 'audit_log'::regclass
  ) THEN
    ALTER TABLE audit_log ADD CONSTRAINT chk_audit_log_prev_hash_hex64
      CHECK (prev_hash ~ '^[0-9a-f]{64}$');
  END IF;
END;
$$;

-- Align ha_policies.state with internal/ha/statemachine.go canonical 7-state lifecycle.
UPDATE ha_policies
SET state = CASE state
  WHEN 'Degraded' THEN 'Suspected'
  WHEN 'Unreachable' THEN 'Suspected'
  WHEN 'RecoveryPending' THEN 'FencingConfirmed'
  ELSE state
END
WHERE state IN ('Degraded', 'Unreachable', 'RecoveryPending');

ALTER TABLE ha_policies DROP CONSTRAINT IF EXISTS ha_policies_state_check;
ALTER TABLE ha_policies ADD CONSTRAINT ha_policies_state_check
  CHECK (state IN ('Healthy', 'Suspected', 'FencingPending', 'FencingConfirmed', 'Recovering', 'Recovered', 'Failed'));

INSERT INTO schema_migrations (version)
VALUES ('0004_enterprise_iam_and_tasks')
ON CONFLICT (version) DO NOTHING;
