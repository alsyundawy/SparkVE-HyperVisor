// Package db manages optional PostgreSQL control-plane connectivity, migration runner, and outbox repository helpers.
package db

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/sparkve/sparkved/internal/models"
)

// AppliedMigration captures a recorded row from schema_migrations.
type AppliedMigration struct {
	Version string `json:"version"`
	SHA256  string `json:"sha256,omitempty"`
}

// VerifyManifestMatch rejects checksum drift between applied DB migrations and disk SQL files.
func VerifyManifestMatch(disk []MigrationFile, applied map[string]string) error {
	for _, f := range disk {
		if existing, ok := applied[f.Version]; ok && existing != "" && existing != f.SHA256 {
			return errors.New("migration checksum drift detected for " + f.Version)
		}
	}
	return nil
}

// ApplyMigrations executes unapplied forward SQL migrations transactionally with parameterized tracking.
func (c *Client) ApplyMigrations(ctx context.Context, dir string) ([]string, error) {
	if c == nil || c.pool == nil {
		return nil, errors.New("database client not connected")
	}
	manifest, err := LoadMigrationManifest(dir)
	if err != nil {
		return nil, err
	}
	if _, err := c.pool.Exec(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (version TEXT PRIMARY KEY, checksum CHAR(64), applied_at TIMESTAMPTZ NOT NULL DEFAULT NOW())`); err != nil {
		return nil, err
	}
	if _, err := c.pool.Exec(ctx, `ALTER TABLE schema_migrations ADD COLUMN IF NOT EXISTS checksum CHAR(64)`); err != nil {
		return nil, err
	}
	rows, err := c.pool.Query(ctx, `SELECT version, COALESCE(checksum, '') FROM schema_migrations ORDER BY version`)
	if err != nil {
		return nil, err
	}
	applied := make(map[string]bool)
	appliedChecksums := make(map[string]string)
	for rows.Next() {
		var v, cs string
		if scanErr := rows.Scan(&v, &cs); scanErr != nil {
			rows.Close()
			return nil, scanErr
		}
		applied[v] = true
		appliedChecksums[v] = strings.TrimSpace(cs)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()
	if err := VerifyManifestMatch(manifest, appliedChecksums); err != nil {
		return nil, err
	}

	cleaned := filepath.Clean(dir)
	root, err := os.OpenRoot(cleaned)
	if err != nil {
		return nil, err
	}
	defer func() { _ = root.Close() }()

	executed := make([]string, 0)
	for _, m := range manifest {
		if applied[m.Version] {
			continue
		}
		raw, readErr := root.ReadFile(m.Filename)
		if readErr != nil {
			return executed, readErr
		}
		tx, txErr := c.pool.Begin(ctx)
		if txErr != nil {
			return executed, txErr
		}
		if _, execErr := tx.Exec(ctx, string(raw)); execErr != nil {
			_ = tx.Rollback(ctx)
			return executed, execErr
		}
		if _, recErr := tx.Exec(ctx, `INSERT INTO schema_migrations (version, checksum) VALUES ($1, $2) ON CONFLICT (version) DO UPDATE SET checksum = COALESCE(schema_migrations.checksum, EXCLUDED.checksum)`, m.Version, m.SHA256); recErr != nil {
			_ = tx.Rollback(ctx)
			return executed, recErr
		}
		if commitErr := tx.Commit(ctx); commitErr != nil {
			return executed, commitErr
		}
		executed = append(executed, m.Version)
	}
	return executed, nil
}

// AppendAuditEvent persists a hash-chained audit record into PostgreSQL audit_log using parameterized SQL.
func (c *Client) AppendAuditEvent(ctx context.Context, evt models.AuditEvent) error {
	if c == nil || c.pool == nil {
		return errors.New("database client not connected")
	}
	if strings.TrimSpace(evt.ID) == "" || strings.TrimSpace(evt.Hash) == "" {
		return errors.New("audit event id and hash required")
	}
	_, err := c.pool.Exec(ctx,
		`INSERT INTO audit_log (id, timestamp, actor, role, action, resource, node_id, outcome, detail, prev_hash, hash)
		 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)`,
		evt.ID, evt.Timestamp, evt.Actor, string(evt.Role), evt.Action,
		evt.Resource, evt.NodeID, evt.Outcome, evt.Detail, evt.PrevHash, evt.Hash,
	)
	return err
}

// AppendAuditAndEvent writes both an audit_log entry and its matching domain_events outbox row atomically.
func (c *Client) AppendAuditAndEvent(ctx context.Context, evt models.AuditEvent, topic, aggregateType, aggregateID, correlationID string, payload any) error {
	if c == nil || c.pool == nil {
		return errors.New("database client not connected")
	}
	if strings.TrimSpace(evt.ID) == "" || strings.TrimSpace(evt.Hash) == "" {
		return errors.New("audit event id and hash required")
	}
	if strings.TrimSpace(topic) == "" {
		return errors.New("event topic required")
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	tx, err := c.pool.Begin(ctx)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx,
		`INSERT INTO audit_log (id, timestamp, actor, role, action, resource, node_id, outcome, detail, prev_hash, hash)
		 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)`,
		evt.ID, evt.Timestamp, evt.Actor, string(evt.Role), evt.Action,
		evt.Resource, evt.NodeID, evt.Outcome, evt.Detail, evt.PrevHash, evt.Hash,
	); err != nil {
		_ = tx.Rollback(ctx)
		return err
	}
	if _, err := tx.Exec(ctx,
		`INSERT INTO domain_events (event_type, aggregate_type, aggregate_id, correlation_id, payload, created_at)
		 VALUES ($1, $2, $3, $4, $5::jsonb, $6)`,
		topic, aggregateType, aggregateID, correlationID, string(body), time.Now().UTC(),
	); err != nil {
		_ = tx.Rollback(ctx)
		return err
	}
	return tx.Commit(ctx)
}

// EnqueueDomainEvent writes an outbox event into domain_events transactionally.
func (c *Client) EnqueueDomainEvent(ctx context.Context, topic string, aggregateType string, aggregateID string, correlationID string, payload any) error {
	if c == nil || c.pool == nil {
		return errors.New("database client not connected")
	}
	if strings.TrimSpace(topic) == "" {
		return errors.New("event topic required")
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	_, err = c.pool.Exec(ctx,
		`INSERT INTO domain_events (event_type, aggregate_type, aggregate_id, correlation_id, payload, created_at)
		 VALUES ($1, $2, $3, $4, $5::jsonb, $6)`,
		topic, aggregateType, aggregateID, correlationID, string(body), time.Now().UTC(),
	)
	return err
}
