-- SparkVE Production PostgreSQL 17+ Schema — Forward-Compatible Migration 0002
-- Adds missing foreign-key / query-plan indexes and normalized tables for
-- orchestrators, Ceph bootstrap plans, firewall rules, snapshot policies,
-- external integrations (secret_ref only — never plaintext passwords), and migrations.

CREATE INDEX IF NOT EXISTS idx_api_tokens_created_by ON api_tokens(created_by);
CREATE INDEX IF NOT EXISTS idx_api_tokens_active ON api_tokens(revoked, expires_at);
CREATE INDEX IF NOT EXISTS idx_networks_node_id ON networks(node_id);
CREATE INDEX IF NOT EXISTS idx_vms_node_id ON vms(node_id);
CREATE INDEX IF NOT EXISTS idx_vms_storage_pool_id ON vms(storage_pool_id);
CREATE INDEX IF NOT EXISTS idx_vms_network_id ON vms(network_id);
CREATE INDEX IF NOT EXISTS idx_vms_owner_id ON vms(owner_id);
CREATE INDEX IF NOT EXISTS idx_backup_archives_job_id ON backup_archives(job_id);
CREATE INDEX IF NOT EXISTS idx_backup_archives_vm_id ON backup_archives(vm_id);
CREATE INDEX IF NOT EXISTS idx_backup_archives_storage_id ON backup_archives(storage_id);
CREATE INDEX IF NOT EXISTS idx_backup_archives_created_at ON backup_archives(created_at DESC);
CREATE INDEX IF NOT EXISTS idx_audit_log_actor ON audit_log(actor);
CREATE INDEX IF NOT EXISTS idx_audit_log_outcome ON audit_log(outcome);

CREATE TABLE IF NOT EXISTS orchestrator_plans (
  id                TEXT PRIMARY KEY,
  kind              TEXT NOT NULL CHECK (kind IN ('docker', 'podman', 'vagrant', 'kubernetes')),
  name              TEXT NOT NULL,
  mode              TEXT NOT NULL CHECK (mode IN ('cluster', 'standalone')),
  primary_count     INTEGER NOT NULL CHECK (primary_count BETWEEN 1 AND 32),
  worker_count      INTEGER NOT NULL CHECK (worker_count BETWEEN 0 AND 128),
  primary_vcpus     INTEGER NOT NULL CHECK (primary_vcpus >= 1),
  primary_memory_gb INTEGER NOT NULL CHECK (primary_memory_gb >= 1),
  primary_disk_gb   INTEGER NOT NULL CHECK (primary_disk_gb >= 10),
  worker_vcpus      INTEGER NOT NULL DEFAULT 0,
  worker_memory_gb  INTEGER NOT NULL DEFAULT 0,
  worker_disk_gb    INTEGER NOT NULL DEFAULT 0,
  base_image        TEXT NOT NULL,
  storage_pool      TEXT NOT NULL,
  network_bridge    TEXT NOT NULL,
  console_port      INTEGER CHECK (console_port IS NULL OR console_port BETWEEN 1 AND 65535),
  login_user        TEXT NOT NULL DEFAULT '',
  status            TEXT NOT NULL DEFAULT 'planned' CHECK (status IN ('planned', 'unavailable')),
  created_at        TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  updated_at        TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  UNIQUE (kind, name)
);

CREATE TABLE IF NOT EXISTS ceph_cluster_plans (
  id                   TEXT PRIMARY KEY,
  name                 TEXT NOT NULL UNIQUE,
  admin_node_ip        INET NOT NULL,
  public_network_cidr  CIDR NOT NULL,
  cluster_network_cidr CIDR NOT NULL,
  nodes                JSONB NOT NULL DEFAULT '[]'::jsonb,
  desired_osds         INTEGER NOT NULL CHECK (desired_osds >= 1),
  desired_pools        TEXT[] NOT NULL DEFAULT '{}',
  status               TEXT NOT NULL DEFAULT 'planned' CHECK (status IN ('planned', 'unavailable')),
  updated_at           TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS firewall_rules (
  id          TEXT PRIMARY KEY,
  name        TEXT NOT NULL,
  direction   TEXT NOT NULL CHECK (direction IN ('in', 'out', 'forward')),
  protocol    TEXT NOT NULL CHECK (protocol IN ('tcp', 'udp', 'icmp', 'all')),
  port_spec   TEXT NOT NULL DEFAULT 'any',
  source_cidr TEXT NOT NULL DEFAULT 'any',
  dest_cidr   TEXT NOT NULL DEFAULT 'any',
  action      TEXT NOT NULL CHECK (action IN ('accept', 'drop', 'reject')),
  enabled     BOOLEAN NOT NULL DEFAULT TRUE,
  comment     TEXT NOT NULL DEFAULT '',
  created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS snapshot_policies (
  id              TEXT PRIMARY KEY,
  name            TEXT NOT NULL UNIQUE,
  target_scope    TEXT NOT NULL,
  schedule_cron   TEXT NOT NULL,
  retention_count INTEGER NOT NULL CHECK (retention_count BETWEEN 1 AND 365),
  include_ram     BOOLEAN NOT NULL DEFAULT FALSE,
  enabled         BOOLEAN NOT NULL DEFAULT TRUE,
  status          TEXT NOT NULL DEFAULT 'scheduled' CHECK (status IN ('scheduled', 'unavailable')),
  created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS integration_connections (
  id              TEXT PRIMARY KEY,
  provider        TEXT NOT NULL CHECK (provider IN ('vmware', 'proxmox')),
  name            TEXT NOT NULL,
  endpoint_url    TEXT NOT NULL,
  username        TEXT NOT NULL,
  datacenter      TEXT NOT NULL DEFAULT '',
  secret_ref      TEXT NOT NULL DEFAULT '',
  verify_tls      BOOLEAN NOT NULL DEFAULT TRUE,
  status          TEXT NOT NULL DEFAULT 'unverified' CHECK (status IN ('unverified', 'unreachable', 'unavailable')),
  last_checked_at TIMESTAMPTZ,
  last_error      TEXT,
  created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  UNIQUE (provider, name)
);

CREATE TABLE IF NOT EXISTS migration_plans (
  id             TEXT PRIMARY KEY,
  source_type    TEXT NOT NULL CHECK (source_type IN ('kvm-live', 'proxmox-vma', 'vmware-v2v')),
  vm_name        TEXT NOT NULL,
  source_ref     TEXT NOT NULL,
  target_node    TEXT NOT NULL,
  target_storage TEXT NOT NULL,
  mode           TEXT NOT NULL CHECK (mode IN ('live-precopy', 'live-postcopy', 'offline', 'import')),
  vcpus          INTEGER NOT NULL CHECK (vcpus BETWEEN 1 AND 128),
  memory_mb      INTEGER NOT NULL CHECK (memory_mb BETWEEN 256 AND 1048576),
  status         TEXT NOT NULL DEFAULT 'planned' CHECK (status IN ('planned', 'unavailable')),
  created_at     TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_orchestrator_plans_kind ON orchestrator_plans(kind);
CREATE INDEX IF NOT EXISTS idx_firewall_rules_enabled_dir ON firewall_rules(enabled, direction);
CREATE INDEX IF NOT EXISTS idx_integration_connections_provider ON integration_connections(provider);
CREATE INDEX IF NOT EXISTS idx_migration_plans_status ON migration_plans(status);
