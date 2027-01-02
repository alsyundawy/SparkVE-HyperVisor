-- Rollback migration 0001_initial_schema.sql

DROP INDEX IF EXISTS idx_domain_events_unpublished;
DROP TABLE IF EXISTS domain_events;
DROP INDEX IF EXISTS idx_audit_log_timestamp;
DROP TABLE IF EXISTS audit_log;
DROP TABLE IF EXISTS backup_archives;
DROP TABLE IF EXISTS backup_jobs;
DROP TABLE IF EXISTS ha_policies;
DROP TABLE IF EXISTS vms;
DROP TABLE IF EXISTS networks;
DROP TABLE IF EXISTS storage_pools;
DROP TABLE IF EXISTS hardware_inventory;
DROP TABLE IF EXISTS nodes;
DROP TABLE IF EXISTS api_tokens;
DROP INDEX IF EXISTS idx_sessions_expires_at;
DROP INDEX IF EXISTS idx_sessions_user_id;
DROP TABLE IF EXISTS sessions;
DROP TABLE IF EXISTS users;
