-- SparkVE Production PostgreSQL 17+ Schema — Initial Migration
-- Reference Date: 2027-01-01
-- Ownership: PostgreSQL is authoritative for durable IAM, inventory, audit chain, and outbox events.
-- Corosync + etcd/Raft own ephemeral cluster quorum, leases, and leader election.

CREATE EXTENSION IF NOT EXISTS pgcrypto;

CREATE TABLE IF NOT EXISTS users (
  id                TEXT PRIMARY KEY,
  name              TEXT NOT NULL,
  email             TEXT NOT NULL UNIQUE,
  role              TEXT NOT NULL CHECK (role IN ('SuperAdmin', 'ClusterAdmin', 'VMOperator', 'Auditor')),
  realm             TEXT NOT NULL CHECK (realm IN ('sparkve-local', 'oidc', 'saml', 'ldap')),
  password_salt_hex TEXT,
  password_hash_hex TEXT,
  mfa_enabled       BOOLEAN NOT NULL DEFAULT FALSE,
  status            TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'locked')),
  last_active_at    TIMESTAMPTZ,
  created_at        TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  updated_at        TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS sessions (
  id          TEXT PRIMARY KEY,
  token_hash  CHAR(64) NOT NULL UNIQUE,
  user_id     TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  expires_at  TIMESTAMPTZ NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_sessions_user_id ON sessions(user_id);
CREATE INDEX IF NOT EXISTS idx_sessions_expires_at ON sessions(expires_at);

CREATE TABLE IF NOT EXISTS api_tokens (
  id           TEXT PRIMARY KEY,
  name         TEXT NOT NULL,
  prefix       TEXT NOT NULL,
  token_hash   CHAR(64) NOT NULL UNIQUE,
  role         TEXT NOT NULL CHECK (role IN ('SuperAdmin', 'ClusterAdmin', 'VMOperator', 'Auditor')),
  created_by   TEXT NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
  revoked      BOOLEAN NOT NULL DEFAULT FALSE,
  last_used_at TIMESTAMPTZ,
  expires_at   TIMESTAMPTZ,
  created_at   TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS nodes (
  id               TEXT PRIMARY KEY,
  hostname         TEXT NOT NULL UNIQUE,
  role             TEXT NOT NULL,
  mgmt_ip          INET NOT NULL,
  status           TEXT NOT NULL CHECK (status IN ('online', 'maintenance', 'offline', 'suspected', 'fenced')),
  os_name          TEXT NOT NULL,
  kernel_version   TEXT NOT NULL,
  qemu_version     TEXT,
  cpu_model        TEXT NOT NULL,
  cpu_cores        INTEGER NOT NULL CHECK (cpu_cores >= 1),
  memory_total_b   BIGINT NOT NULL CHECK (memory_total_b > 0),
  quorum_votes     INTEGER NOT NULL DEFAULT 1,
  fence_agent      TEXT,
  last_heartbeat   TIMESTAMPTZ,
  generation       BIGINT NOT NULL DEFAULT 0,
  created_at       TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  updated_at       TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS hardware_inventory (
  node_id       TEXT PRIMARY KEY REFERENCES nodes(id) ON DELETE CASCADE,
  cpu_flags     JSONB NOT NULL DEFAULT '[]'::jsonb,
  numa_topology JSONB NOT NULL DEFAULT '{}'::jsonb,
  pci_devices   JSONB NOT NULL DEFAULT '[]'::jsonb,
  iommu_groups  JSONB NOT NULL DEFAULT '[]'::jsonb,
  block_devices JSONB NOT NULL DEFAULT '[]'::jsonb,
  nic_devices   JSONB NOT NULL DEFAULT '[]'::jsonb,
  subsystems    JSONB NOT NULL DEFAULT '[]'::jsonb,
  sampled_at    TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS storage_pools (
  id             TEXT PRIMARY KEY,
  name           TEXT NOT NULL UNIQUE,
  pool_type      TEXT NOT NULL CHECK (pool_type IN ('Local', 'Ceph-RBD', 'CephFS', 'NFS', 'ZFS', 'LVM-thin', 'iSCSI', 'FC', 'NVMe-oF')),
  content        TEXT NOT NULL,
  path           TEXT NOT NULL,
  shared         BOOLEAN NOT NULL DEFAULT FALSE,
  enabled        BOOLEAN NOT NULL DEFAULT TRUE,
  verified       BOOLEAN NOT NULL DEFAULT FALSE,
  total_bytes    BIGINT,
  used_bytes     BIGINT,
  secret_ref     TEXT,
  monitors       TEXT,
  created_at     TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  updated_at     TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS networks (
  id          TEXT PRIMARY KEY,
  name        TEXT NOT NULL UNIQUE,
  net_type    TEXT NOT NULL CHECK (net_type IN ('bridge', 'bond', 'vlan', 'ovs', 'vxlan')),
  node_id     TEXT REFERENCES nodes(id) ON DELETE SET NULL,
  slaves      TEXT[] NOT NULL DEFAULT '{}',
  cidr        CIDR,
  gateway     INET,
  vlan_id     INTEGER CHECK (vlan_id BETWEEN 0 AND 4094),
  mtu         INTEGER NOT NULL DEFAULT 1500 CHECK (mtu BETWEEN 576 AND 9216),
  applied     BOOLEAN NOT NULL DEFAULT FALSE,
  comment     TEXT NOT NULL DEFAULT '',
  created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS vms (
  id              TEXT PRIMARY KEY,
  vmid            INTEGER NOT NULL UNIQUE,
  name            TEXT NOT NULL UNIQUE,
  node_id         TEXT NOT NULL REFERENCES nodes(id) ON DELETE RESTRICT,
  desired_state   TEXT NOT NULL CHECK (desired_state IN ('running', 'stopped', 'paused')),
  observed_state  TEXT NOT NULL DEFAULT 'unknown' CHECK (observed_state IN ('running', 'stopped', 'paused', 'migrating', 'unknown', 'error')),
  os_family       TEXT NOT NULL,
  windows_profile CHAR(1) CHECK (windows_profile IN ('A','B','C','D','E','F','G','H','I','J','K','L')),
  vcpus           INTEGER NOT NULL CHECK (vcpus BETWEEN 1 AND 256),
  memory_mb       INTEGER NOT NULL CHECK (memory_mb >= 256),
  disk_gb         INTEGER NOT NULL CHECK (disk_gb >= 1),
  disk_format     TEXT NOT NULL CHECK (disk_format IN ('qcow2', 'raw', 'rbd')),
  storage_pool_id TEXT NOT NULL REFERENCES storage_pools(id) ON DELETE RESTRICT,
  network_id      TEXT REFERENCES networks(id) ON DELETE SET NULL,
  vlan_id         INTEGER NOT NULL DEFAULT 0 CHECK (vlan_id BETWEEN 0 AND 4094),
  mac_address     MACADDR NOT NULL UNIQUE,
  uefi            BOOLEAN NOT NULL DEFAULT TRUE,
  secure_boot     BOOLEAN NOT NULL DEFAULT FALSE,
  vtpm2_enabled   BOOLEAN NOT NULL DEFAULT FALSE,
  ha_enabled      BOOLEAN NOT NULL DEFAULT FALSE,
  generation      BIGINT NOT NULL DEFAULT 1,
  owner_id        TEXT REFERENCES users(id) ON DELETE SET NULL,
  created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  updated_at      TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS ha_policies (
  id            TEXT PRIMARY KEY,
  vm_id         TEXT NOT NULL UNIQUE REFERENCES vms(id) ON DELETE CASCADE,
  primary_node  TEXT NOT NULL REFERENCES nodes(id),
  failover_list TEXT[] NOT NULL DEFAULT '{}',
  priority      INTEGER NOT NULL DEFAULT 100,
  max_restart   INTEGER NOT NULL DEFAULT 3,
  max_relocate  INTEGER NOT NULL DEFAULT 3,
  state         TEXT NOT NULL CHECK (state IN ('Healthy','Degraded','Suspected','Unreachable','FencingPending','FencingConfirmed','RecoveryPending','Recovering','Recovered','Failed'))
);

CREATE TABLE IF NOT EXISTS backup_jobs (
  id             TEXT PRIMARY KEY,
  name           TEXT NOT NULL UNIQUE,
  storage_id     TEXT NOT NULL REFERENCES storage_pools(id) ON DELETE RESTRICT,
  scope          TEXT NOT NULL,
  schedule_cron  TEXT NOT NULL,
  retention_gfs  TEXT NOT NULL,
  mode           TEXT NOT NULL CHECK (mode IN ('snapshot', 'suspend', 'stop')),
  compression    TEXT NOT NULL CHECK (compression IN ('zstd', 'lz4', 'gzip')),
  encryption     BOOLEAN NOT NULL DEFAULT TRUE,
  created_at     TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS backup_archives (
  id              TEXT PRIMARY KEY,
  job_id          TEXT REFERENCES backup_jobs(id) ON DELETE SET NULL,
  vm_id           TEXT REFERENCES vms(id) ON DELETE SET NULL,
  vm_name         TEXT NOT NULL,
  storage_id      TEXT NOT NULL REFERENCES storage_pools(id),
  archive_uri     TEXT NOT NULL,
  size_bytes      BIGINT NOT NULL CHECK (size_bytes >= 0),
  duration_s      INTEGER NOT NULL CHECK (duration_s >= 0),
  checksum_sha256 CHAR(64) NOT NULL,
  encrypted       BOOLEAN NOT NULL DEFAULT TRUE,
  verified_at     TIMESTAMPTZ,
  created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS audit_log (
  seq        BIGSERIAL PRIMARY KEY,
  id         TEXT NOT NULL UNIQUE,
  timestamp  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  actor      TEXT NOT NULL,
  role       TEXT NOT NULL,
  action     TEXT NOT NULL,
  resource   TEXT NOT NULL,
  node_id    TEXT NOT NULL,
  outcome    TEXT NOT NULL CHECK (outcome IN ('success', 'denied', 'warning')),
  detail     TEXT NOT NULL,
  prev_hash  CHAR(64) NOT NULL,
  hash       CHAR(64) NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_audit_log_timestamp ON audit_log(timestamp DESC);

-- Transactional outbox for durable WebSocket/event streaming
CREATE TABLE IF NOT EXISTS domain_events (
  seq            BIGSERIAL PRIMARY KEY,
  event_id       UUID NOT NULL UNIQUE DEFAULT gen_random_uuid(),
  event_type     TEXT NOT NULL,
  aggregate_type TEXT NOT NULL,
  aggregate_id   TEXT NOT NULL,
  correlation_id TEXT NOT NULL,
  payload        JSONB NOT NULL,
  published_at   TIMESTAMPTZ,
  created_at     TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_domain_events_unpublished ON domain_events(seq) WHERE published_at IS NULL;
