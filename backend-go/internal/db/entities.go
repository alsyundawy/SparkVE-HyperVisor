// Package db — parameterized PostgreSQL CRUD repositories, cursor-paginated audit reads, and outbox relay helpers.
package db

import (
	"context"
	"encoding/json"
	"errors"
	"net/netip"
	"strings"
	"time"

	"github.com/sparkve/sparkved/internal/models"
)

const (
	defaultPageLimit = 100
	maxPageLimit     = 500
	bytesPerGiB      = int64(1024 * 1024 * 1024)
)

// DomainEventRecord represents one row read from the transactional domain_events outbox table.
type DomainEventRecord struct {
	Seq           int64           `json:"seq"`
	EventID       string          `json:"eventId"`
	EventType     string          `json:"eventType"`
	AggregateType string          `json:"aggregateType"`
	AggregateID   string          `json:"aggregateId"`
	CorrelationID string          `json:"correlationId"`
	Payload       json.RawMessage `json:"payload"`
	CreatedAt     time.Time       `json:"createdAt"`
}

// AuditEventPage returns cursor-paginated audit records from audit_log.
type AuditEventPage struct {
	Entries    []models.AuditEvent `json:"entries"`
	NextCursor int64               `json:"nextCursor,omitempty"`
}

// ClampPageLimit bounds caller-supplied pagination limits to [1, maxPageLimit].
func ClampPageLimit(limit int) int {
	if limit <= 0 {
		return defaultPageLimit
	}
	if limit > maxPageLimit {
		return maxPageLimit
	}
	return limit
}

func (c *Client) requirePool() error {
	if c == nil || c.pool == nil {
		return errors.New("database client not connected")
	}
	return nil
}

// ListAuditEvents returns audit_log records with seq > afterSeq ordered ascending (bounded by ClampPageLimit).
func (c *Client) ListAuditEvents(ctx context.Context, afterSeq int64, limit int) (AuditEventPage, error) {
	if err := c.requirePool(); err != nil {
		return AuditEventPage{}, err
	}
	if afterSeq < 0 {
		afterSeq = 0
	}
	lim := ClampPageLimit(limit)
	rows, err := c.pool.Query(ctx,
		`SELECT seq, id, timestamp, actor, role, action, resource, node_id, outcome, detail, prev_hash, hash
		 FROM audit_log WHERE seq > $1 ORDER BY seq ASC LIMIT $2`,
		afterSeq, lim,
	)
	if err != nil {
		return AuditEventPage{}, err
	}
	defer rows.Close()

	entries := make([]models.AuditEvent, 0, lim)
	var lastSeq int64
	for rows.Next() {
		var seq int64
		var evt models.AuditEvent
		var role string
		if scanErr := rows.Scan(&seq, &evt.ID, &evt.Timestamp, &evt.Actor, &role, &evt.Action, &evt.Resource, &evt.NodeID, &evt.Outcome, &evt.Detail, &evt.PrevHash, &evt.Hash); scanErr != nil {
			return AuditEventPage{}, scanErr
		}
		evt.Role = models.Role(role)
		entries = append(entries, evt)
		lastSeq = seq
	}
	if err := rows.Err(); err != nil {
		return AuditEventPage{}, err
	}
	return AuditEventPage{Entries: entries, NextCursor: lastSeq}, nil
}

// ListLatestAuditEvents returns up to limit most recent audit_log rows ordered ascending
// (oldest returned row at index 0) without assuming dense seq numbering.
func (c *Client) ListLatestAuditEvents(ctx context.Context, limit int) (AuditEventPage, error) {
	if err := c.requirePool(); err != nil {
		return AuditEventPage{}, err
	}
	lim := ClampPageLimit(limit)
	rows, err := c.pool.Query(ctx,
		`SELECT seq, id, timestamp, actor, role, action, resource, node_id, outcome, detail, prev_hash, hash
		 FROM audit_log ORDER BY seq DESC LIMIT $1`,
		lim,
	)
	if err != nil {
		return AuditEventPage{}, err
	}
	defer rows.Close()

	entries := make([]models.AuditEvent, 0, lim)
	var maxSeq int64
	for rows.Next() {
		var seq int64
		var evt models.AuditEvent
		var role string
		if scanErr := rows.Scan(&seq, &evt.ID, &evt.Timestamp, &evt.Actor, &role, &evt.Action, &evt.Resource, &evt.NodeID, &evt.Outcome, &evt.Detail, &evt.PrevHash, &evt.Hash); scanErr != nil {
			return AuditEventPage{}, scanErr
		}
		evt.Role = models.Role(role)
		entries = append(entries, evt)
		if seq > maxSeq {
			maxSeq = seq
		}
	}
	if err := rows.Err(); err != nil {
		return AuditEventPage{}, err
	}
	// Reverse DESC query results to ascending order so entries[0] is the oldest returned row.
	for i, j := 0, len(entries)-1; i < j; i, j = i+1, j-1 {
		entries[i], entries[j] = entries[j], entries[i]
	}
	return AuditEventPage{Entries: entries, NextCursor: maxSeq}, nil
}

// MaxAuditIDSeq returns the highest numeric suffix across existing "aud-<N>" IDs in audit_log.
func (c *Client) MaxAuditIDSeq(ctx context.Context) (int64, error) {
	if err := c.requirePool(); err != nil {
		return 0, err
	}
	var maxID int64
	err := c.pool.QueryRow(ctx,
		`SELECT COALESCE(MAX(CAST(SUBSTRING(id FROM '^aud-([0-9]+)$') AS BIGINT)), 0) FROM audit_log`,
	).Scan(&maxID)
	if err != nil {
		return 0, err
	}
	return maxID, nil
}

// CountUnpublishedDomainEvents returns the number of outbox rows awaiting relay.
func (c *Client) CountUnpublishedDomainEvents(ctx context.Context) (int64, error) {
	if err := c.requirePool(); err != nil {
		return 0, err
	}
	var count int64
	if err := c.pool.QueryRow(ctx, `SELECT COUNT(*) FROM domain_events WHERE published_at IS NULL`).Scan(&count); err != nil {
		return 0, err
	}
	return count, nil
}

// ListUnpublishedDomainEvents fetches oldest unpublished domain_events rows for transactional relay.
func (c *Client) ListUnpublishedDomainEvents(ctx context.Context, limit int) ([]DomainEventRecord, error) {
	if err := c.requirePool(); err != nil {
		return nil, err
	}
	lim := ClampPageLimit(limit)
	rows, err := c.pool.Query(ctx,
		`SELECT seq, event_id::text, event_type, aggregate_type, aggregate_id, correlation_id, payload, created_at
		 FROM domain_events WHERE published_at IS NULL ORDER BY seq ASC LIMIT $1`,
		lim,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]DomainEventRecord, 0, lim)
	for rows.Next() {
		var rec DomainEventRecord
		if scanErr := rows.Scan(&rec.Seq, &rec.EventID, &rec.EventType, &rec.AggregateType, &rec.AggregateID, &rec.CorrelationID, &rec.Payload, &rec.CreatedAt); scanErr != nil {
			return nil, scanErr
		}
		out = append(out, rec)
	}
	return out, rows.Err()
}

// ClaimUnpublishedDomainEvents atomically claims up to limit pending outbox rows using FOR UPDATE SKIP LOCKED.
func (c *Client) ClaimUnpublishedDomainEvents(ctx context.Context, limit int) ([]DomainEventRecord, error) {
	if err := c.requirePool(); err != nil {
		return nil, err
	}
	lim := ClampPageLimit(limit)
	rows, err := c.pool.Query(ctx,
		`WITH claimed AS (
		   SELECT seq FROM domain_events
		   WHERE published_at IS NULL
		   ORDER BY seq ASC
		   LIMIT $1
		   FOR UPDATE SKIP LOCKED
		 )
		 UPDATE domain_events d
		 SET published_at = NOW()
		 FROM claimed
		 WHERE d.seq = claimed.seq
		 RETURNING d.seq, d.event_id::text, d.event_type, d.aggregate_type, d.aggregate_id, d.correlation_id, d.payload, d.created_at`,
		lim,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]DomainEventRecord, 0, lim)
	for rows.Next() {
		var rec DomainEventRecord
		if scanErr := rows.Scan(&rec.Seq, &rec.EventID, &rec.EventType, &rec.AggregateType, &rec.AggregateID, &rec.CorrelationID, &rec.Payload, &rec.CreatedAt); scanErr != nil {
			return nil, scanErr
		}
		out = append(out, rec)
	}
	return out, rows.Err()
}

// MarkDomainEventPublished marks an outbox event sequence number as relayed.
func (c *Client) MarkDomainEventPublished(ctx context.Context, seq int64) error {
	if err := c.requirePool(); err != nil {
		return err
	}
	if seq <= 0 {
		return errors.New("event seq must be positive")
	}
	_, err := c.pool.Exec(ctx, `UPDATE domain_events SET published_at = NOW() WHERE seq = $1 AND published_at IS NULL`, seq)
	return err
}

// UpsertStoragePool persists a storage pool definition using parameterized SQL.
func (c *Client) UpsertStoragePool(ctx context.Context, p models.StoragePool) error {
	if err := c.requirePool(); err != nil {
		return err
	}
	if strings.TrimSpace(p.ID) == "" || strings.TrimSpace(p.Name) == "" {
		return errors.New("storage pool id and name required")
	}
	totalB := int64(p.TotalGB) * bytesPerGiB
	usedB := int64(p.UsedGB) * bytesPerGiB
	_, err := c.pool.Exec(ctx,
		`INSERT INTO storage_pools (id, name, pool_type, content, path, shared, enabled, verified, total_bytes, used_bytes, secret_ref, monitors, updated_at)
		 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,NULLIF($11,''),NULLIF($12,''),NOW())
		 ON CONFLICT (id) DO UPDATE SET
		   name=EXCLUDED.name, pool_type=EXCLUDED.pool_type, content=EXCLUDED.content, path=EXCLUDED.path,
		   shared=EXCLUDED.shared, enabled=EXCLUDED.enabled, verified=EXCLUDED.verified,
		   total_bytes=EXCLUDED.total_bytes, used_bytes=EXCLUDED.used_bytes,
		   secret_ref=EXCLUDED.secret_ref, monitors=EXCLUDED.monitors, updated_at=NOW()`,
		p.ID, p.Name, p.Type, p.Content, p.Path, p.Shared, p.Enabled, p.Verified, totalB, usedB, p.SecretRef, p.Monitors,
	)
	return err
}

// ListStoragePools reads all persisted storage_pools rows ordered by name.
func (c *Client) ListStoragePools(ctx context.Context) ([]models.StoragePool, error) {
	if err := c.requirePool(); err != nil {
		return nil, err
	}
	rows, err := c.pool.Query(ctx,
		`SELECT id, name, pool_type, content, path, shared, enabled, verified,
		        COALESCE(total_bytes, 0), COALESCE(used_bytes, 0), COALESCE(secret_ref, ''), COALESCE(monitors, '')
		 FROM storage_pools ORDER BY name ASC`,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]models.StoragePool, 0)
	for rows.Next() {
		var p models.StoragePool
		var totalB, usedB int64
		if scanErr := rows.Scan(&p.ID, &p.Name, &p.Type, &p.Content, &p.Path, &p.Shared, &p.Enabled, &p.Verified, &totalB, &usedB, &p.SecretRef, &p.Monitors); scanErr != nil {
			return nil, scanErr
		}
		p.TotalGB = int(totalB / bytesPerGiB)
		p.UsedGB = int(usedB / bytesPerGiB)
		out = append(out, p)
	}
	return out, rows.Err()
}

// DeleteStoragePool removes a storage pool row by ID.
func (c *Client) DeleteStoragePool(ctx context.Context, id string) error {
	if err := c.requirePool(); err != nil {
		return err
	}
	_, err := c.pool.Exec(ctx, `DELETE FROM storage_pools WHERE id = $1`, id)
	return err
}

// UpsertNetwork persists a network bridge/bond/VLAN definition.
func (c *Client) UpsertNetwork(ctx context.Context, n models.NetworkBridge) error {
	if err := c.requirePool(); err != nil {
		return err
	}
	if strings.TrimSpace(n.ID) == "" || strings.TrimSpace(n.Name) == "" {
		return errors.New("network id and name required")
	}
	if n.CIDR != "" {
		if _, err := netip.ParsePrefix(n.CIDR); err != nil {
			return errors.New("invalid network cidr")
		}
	}
	if n.Gateway != "" {
		if _, err := netip.ParseAddr(n.Gateway); err != nil {
			return errors.New("invalid network gateway")
		}
	}
	slaves := n.Slaves
	if slaves == nil {
		slaves = []string{}
	}
	_, err := c.pool.Exec(ctx,
		`INSERT INTO networks (id, name, net_type, slaves, cidr, gateway, vlan_id, mtu, applied, comment)
		 VALUES ($1,$2,$3,$4,NULLIF($5,'')::cidr,NULLIF($6,'')::inet,$7,$8,$9,$10)
		 ON CONFLICT (id) DO UPDATE SET
		   name=EXCLUDED.name, net_type=EXCLUDED.net_type, slaves=EXCLUDED.slaves,
		   cidr=EXCLUDED.cidr, gateway=EXCLUDED.gateway, vlan_id=EXCLUDED.vlan_id,
		   mtu=EXCLUDED.mtu, applied=EXCLUDED.applied, comment=EXCLUDED.comment`,
		n.ID, n.Name, n.Type, slaves, n.CIDR, n.Gateway, n.VLANID, n.MTU, !n.MetadataOnly, n.Comment,
	)
	return err
}

// ListNetworks reads persisted networks ordered by name.
func (c *Client) ListNetworks(ctx context.Context) ([]models.NetworkBridge, error) {
	if err := c.requirePool(); err != nil {
		return nil, err
	}
	rows, err := c.pool.Query(ctx,
		`SELECT id, name, net_type, slaves, COALESCE(cidr::text,''), COALESCE(gateway::text,''), COALESCE(vlan_id,0), mtu, applied, comment
		 FROM networks ORDER BY name ASC`,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]models.NetworkBridge, 0)
	for rows.Next() {
		var n models.NetworkBridge
		var applied bool
		if scanErr := rows.Scan(&n.ID, &n.Name, &n.Type, &n.Slaves, &n.CIDR, &n.Gateway, &n.VLANID, &n.MTU, &applied, &n.Comment); scanErr != nil {
			return nil, scanErr
		}
		n.MetadataOnly = !applied
		out = append(out, n)
	}
	return out, rows.Err()
}

// DeleteNetwork removes a network row by ID.
func (c *Client) DeleteNetwork(ctx context.Context, id string) error {
	if err := c.requirePool(); err != nil {
		return err
	}
	_, err := c.pool.Exec(ctx, `DELETE FROM networks WHERE id = $1`, id)
	return err
}

// UpsertFirewallRule persists a scoped nftables rule definition.
func (c *Client) UpsertFirewallRule(ctx context.Context, f models.FirewallRule) error {
	if err := c.requirePool(); err != nil {
		return err
	}
	if strings.TrimSpace(f.ID) == "" || strings.TrimSpace(f.Name) == "" {
		return errors.New("firewall rule id and name required")
	}
	_, err := c.pool.Exec(ctx,
		`INSERT INTO firewall_rules (id, name, direction, protocol, port_spec, source_cidr, dest_cidr, action, enabled, comment)
		 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)
		 ON CONFLICT (id) DO UPDATE SET
		   name=EXCLUDED.name, direction=EXCLUDED.direction, protocol=EXCLUDED.protocol,
		   port_spec=EXCLUDED.port_spec, source_cidr=EXCLUDED.source_cidr, dest_cidr=EXCLUDED.dest_cidr,
		   action=EXCLUDED.action, enabled=EXCLUDED.enabled, comment=EXCLUDED.comment`,
		f.ID, f.Name, f.Direction, f.Protocol, f.Port, f.SourceCIDR, f.DestCIDR, f.Action, f.Enabled, f.Comment,
	)
	return err
}

// ListFirewallRules reads persisted firewall_rules rows ordered by created_at ascending.
func (c *Client) ListFirewallRules(ctx context.Context) ([]models.FirewallRule, error) {
	if err := c.requirePool(); err != nil {
		return nil, err
	}
	rows, err := c.pool.Query(ctx,
		`SELECT id, name, direction, protocol, port_spec, source_cidr, dest_cidr, action, enabled, comment, created_at
		 FROM firewall_rules ORDER BY created_at ASC`,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]models.FirewallRule, 0)
	for rows.Next() {
		var f models.FirewallRule
		if scanErr := rows.Scan(&f.ID, &f.Name, &f.Direction, &f.Protocol, &f.Port, &f.SourceCIDR, &f.DestCIDR, &f.Action, &f.Enabled, &f.Comment, &f.CreatedAt); scanErr != nil {
			return nil, scanErr
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// DeleteFirewallRule removes a firewall rule by ID.
func (c *Client) DeleteFirewallRule(ctx context.Context, id string) error {
	if err := c.requirePool(); err != nil {
		return err
	}
	_, err := c.pool.Exec(ctx, `DELETE FROM firewall_rules WHERE id = $1`, id)
	return err
}

// UpsertSnapshotPolicy persists a snapshot policy row.
func (c *Client) UpsertSnapshotPolicy(ctx context.Context, s models.SnapshotPolicy) error {
	if err := c.requirePool(); err != nil {
		return err
	}
	if strings.TrimSpace(s.ID) == "" || strings.TrimSpace(s.Name) == "" {
		return errors.New("snapshot policy id and name required")
	}
	_, err := c.pool.Exec(ctx,
		`INSERT INTO snapshot_policies (id, name, target_scope, schedule_cron, retention_count, include_ram, enabled, status)
		 VALUES ($1,$2,$3,$4,$5,$6,$7,$8)
		 ON CONFLICT (id) DO UPDATE SET
		   name=EXCLUDED.name, target_scope=EXCLUDED.target_scope, schedule_cron=EXCLUDED.schedule_cron,
		   retention_count=EXCLUDED.retention_count, include_ram=EXCLUDED.include_ram, enabled=EXCLUDED.enabled, status=EXCLUDED.status`,
		s.ID, s.Name, s.TargetScope, s.Schedule, s.RetentionCount, s.IncludeRAM, s.Enabled, s.Status,
	)
	return err
}

// ListSnapshotPolicies reads snapshot_policies rows ordered by name.
func (c *Client) ListSnapshotPolicies(ctx context.Context) ([]models.SnapshotPolicy, error) {
	if err := c.requirePool(); err != nil {
		return nil, err
	}
	rows, err := c.pool.Query(ctx,
		`SELECT id, name, target_scope, schedule_cron, retention_count, include_ram, enabled, status, created_at
		 FROM snapshot_policies ORDER BY name ASC`,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]models.SnapshotPolicy, 0)
	for rows.Next() {
		var s models.SnapshotPolicy
		if scanErr := rows.Scan(&s.ID, &s.Name, &s.TargetScope, &s.Schedule, &s.RetentionCount, &s.IncludeRAM, &s.Enabled, &s.Status, &s.CreatedAt); scanErr != nil {
			return nil, scanErr
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// DeleteSnapshotPolicy removes a snapshot policy by ID.
func (c *Client) DeleteSnapshotPolicy(ctx context.Context, id string) error {
	if err := c.requirePool(); err != nil {
		return err
	}
	_, err := c.pool.Exec(ctx, `DELETE FROM snapshot_policies WHERE id = $1`, id)
	return err
}

// UpsertIntegrationConnection persists a VMware or Proxmox integration profile using secretRef only.
func (c *Client) UpsertIntegrationConnection(ctx context.Context, ic models.IntegrationConnection) error {
	if err := c.requirePool(); err != nil {
		return err
	}
	if strings.TrimSpace(ic.ID) == "" || strings.TrimSpace(ic.Name) == "" {
		return errors.New("integration id and name required")
	}
	_, err := c.pool.Exec(ctx,
		`INSERT INTO integration_connections (id, provider, name, endpoint_url, username, datacenter, secret_ref, verify_tls, status, last_checked_at, last_error)
		 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)
		 ON CONFLICT (id) DO UPDATE SET
		   provider=EXCLUDED.provider, name=EXCLUDED.name, endpoint_url=EXCLUDED.endpoint_url,
		   username=EXCLUDED.username, datacenter=EXCLUDED.datacenter, secret_ref=EXCLUDED.secret_ref,
		   verify_tls=EXCLUDED.verify_tls, status=EXCLUDED.status,
		   last_checked_at=EXCLUDED.last_checked_at, last_error=EXCLUDED.last_error`,
		ic.ID, ic.Provider, ic.Name, ic.EndpointURL, ic.Username, ic.Datacenter, ic.SecretRef, ic.VerifyTLS, ic.Status, ic.LastCheckedAt, ic.LastError,
	)
	return err
}

// ListIntegrationConnections reads persisted integration_connections rows ordered by provider, name.
func (c *Client) ListIntegrationConnections(ctx context.Context) ([]models.IntegrationConnection, error) {
	if err := c.requirePool(); err != nil {
		return nil, err
	}
	rows, err := c.pool.Query(ctx,
		`SELECT id, provider, name, endpoint_url, username, datacenter, secret_ref, verify_tls, status, last_checked_at, last_error, created_at
		 FROM integration_connections ORDER BY provider ASC, name ASC`,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]models.IntegrationConnection, 0)
	for rows.Next() {
		var ic models.IntegrationConnection
		if scanErr := rows.Scan(&ic.ID, &ic.Provider, &ic.Name, &ic.EndpointURL, &ic.Username, &ic.Datacenter, &ic.SecretRef, &ic.VerifyTLS, &ic.Status, &ic.LastCheckedAt, &ic.LastError, &ic.CreatedAt); scanErr != nil {
			return nil, scanErr
		}
		ic.MetadataOnly = true
		out = append(out, ic)
	}
	return out, rows.Err()
}

// DeleteIntegrationConnection removes an integration connection by ID.
func (c *Client) DeleteIntegrationConnection(ctx context.Context, id string) error {
	if err := c.requirePool(); err != nil {
		return err
	}
	_, err := c.pool.Exec(ctx, `DELETE FROM integration_connections WHERE id = $1`, id)
	return err
}

// UpsertMigrationPlan persists a staged migration plan.
func (c *Client) UpsertMigrationPlan(ctx context.Context, m models.MigrationPlan) error {
	if err := c.requirePool(); err != nil {
		return err
	}
	if strings.TrimSpace(m.ID) == "" || strings.TrimSpace(m.VMName) == "" {
		return errors.New("migration plan id and vmName required")
	}
	_, err := c.pool.Exec(ctx,
		`INSERT INTO migration_plans (id, source_type, vm_name, source_ref, target_node, target_storage, mode, vcpus, memory_mb, status)
		 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)
		 ON CONFLICT (id) DO UPDATE SET
		   source_type=EXCLUDED.source_type, vm_name=EXCLUDED.vm_name, source_ref=EXCLUDED.source_ref,
		   target_node=EXCLUDED.target_node, target_storage=EXCLUDED.target_storage, mode=EXCLUDED.mode,
		   vcpus=EXCLUDED.vcpus, memory_mb=EXCLUDED.memory_mb, status=EXCLUDED.status`,
		m.ID, m.SourceType, m.VMName, m.SourceRef, m.TargetNode, m.TargetStorage, m.Mode, m.VCPUs, m.MemoryMB, m.Status,
	)
	return err
}

// ListMigrationPlans reads migration_plans rows ordered by created_at descending.
func (c *Client) ListMigrationPlans(ctx context.Context) ([]models.MigrationPlan, error) {
	if err := c.requirePool(); err != nil {
		return nil, err
	}
	rows, err := c.pool.Query(ctx,
		`SELECT id, source_type, vm_name, source_ref, target_node, target_storage, mode, vcpus, memory_mb, status, created_at
		 FROM migration_plans ORDER BY created_at DESC`,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]models.MigrationPlan, 0)
	for rows.Next() {
		var m models.MigrationPlan
		if scanErr := rows.Scan(&m.ID, &m.SourceType, &m.VMName, &m.SourceRef, &m.TargetNode, &m.TargetStorage, &m.Mode, &m.VCPUs, &m.MemoryMB, &m.Status, &m.CreatedAt); scanErr != nil {
			return nil, scanErr
		}
		m.MetadataOnly = true
		out = append(out, m)
	}
	return out, rows.Err()
}

// DeleteMigrationPlan removes a migration plan by ID.
func (c *Client) DeleteMigrationPlan(ctx context.Context, id string) error {
	if err := c.requirePool(); err != nil {
		return err
	}
	_, err := c.pool.Exec(ctx, `DELETE FROM migration_plans WHERE id = $1`, id)
	return err
}

// UpsertBackupJob persists a backup schedule policy.
func (c *Client) UpsertBackupJob(ctx context.Context, b models.BackupJob) error {
	if err := c.requirePool(); err != nil {
		return err
	}
	if strings.TrimSpace(b.ID) == "" || strings.TrimSpace(b.Name) == "" {
		return errors.New("backup job id and name required")
	}
	_, err := c.pool.Exec(ctx,
		`INSERT INTO backup_jobs (id, name, storage_id, scope, schedule_cron, retention_gfs, mode, compression, encryption)
		 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)
		 ON CONFLICT (id) DO UPDATE SET
		   name=EXCLUDED.name, storage_id=EXCLUDED.storage_id, scope=EXCLUDED.scope,
		   schedule_cron=EXCLUDED.schedule_cron, retention_gfs=EXCLUDED.retention_gfs,
		   mode=EXCLUDED.mode, compression=EXCLUDED.compression, encryption=EXCLUDED.encryption`,
		b.ID, b.Name, b.TargetStorage, b.Scope, b.Schedule, b.RetentionGFS, b.Mode, b.Compression, b.Encryption,
	)
	return err
}

// ListBackupJobs reads backup_jobs rows ordered by name.
func (c *Client) ListBackupJobs(ctx context.Context) ([]models.BackupJob, error) {
	if err := c.requirePool(); err != nil {
		return nil, err
	}
	rows, err := c.pool.Query(ctx,
		`SELECT id, name, storage_id, scope, COALESCE(schedule_cron, ''), COALESCE(retention_gfs, ''), mode, compression, encryption
		 FROM backup_jobs ORDER BY name ASC`,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]models.BackupJob, 0)
	for rows.Next() {
		var b models.BackupJob
		if scanErr := rows.Scan(&b.ID, &b.Name, &b.TargetStorage, &b.Scope, &b.Schedule, &b.RetentionGFS, &b.Mode, &b.Compression, &b.Encryption); scanErr != nil {
			return nil, scanErr
		}
		b.Status = "scheduled"
		out = append(out, b)
	}
	return out, rows.Err()
}

// DeleteBackupJob removes a backup job by ID.
func (c *Client) DeleteBackupJob(ctx context.Context, id string) error {
	if err := c.requirePool(); err != nil {
		return err
	}
	_, err := c.pool.Exec(ctx, `DELETE FROM backup_jobs WHERE id = $1`, id)
	return err
}
