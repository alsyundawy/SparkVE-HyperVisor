// Package db — live PostgreSQL entity table row-count snapshot (ARCH-05) and
// bounded read-only pg_stat_* internals queries/scanners (T1.9).
package db

import (
	"context"
	"math"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	defaultBloatLimit      = 20
	maxBloatLimit          = 100
	defaultSlowQueryLimit  = 10
	maxSlowQueryLimit      = 10
	defaultMaxQueryTextLen = 256
)

// RowScanner matches pgx.Row for testable, driver-agnostic single-row scanning.
type RowScanner interface {
	Scan(dest ...any) error
}

// RowsScanner matches pgx.Rows for testable, driver-agnostic multi-row scanning.
type RowsScanner interface {
	Next() bool
	Scan(dest ...any) error
	Err() error
	Close()
}

// EntityCounts captures real row counts from SparkVE's durable PostgreSQL schema.
type EntityCounts struct {
	StoragePools           int64 `json:"storagePools"`
	Networks               int64 `json:"networks"`
	FirewallRules          int64 `json:"firewallRules"`
	SnapshotPolicies       int64 `json:"snapshotPolicies"`
	IntegrationConnections int64 `json:"integrationConnections"`
	MigrationPlans         int64 `json:"migrationPlans"`
	BackupJobs             int64 `json:"backupJobs"`
	AuditLog               int64 `json:"auditLog"`
	DomainEvents           int64 `json:"domainEvents"`
}

// ActivitySummary summarizes pg_stat_activity client backends by state and lock waits.
type ActivitySummary struct {
	Active                   int64   `json:"active"`
	Idle                     int64   `json:"idle"`
	IdleInTransaction        int64   `json:"idleInTransaction"`
	IdleInTransactionAborted int64   `json:"idleInTransactionAborted"`
	WaitingLocks             int64   `json:"waitingLocks"`
	Other                    int64   `json:"other"`
	Total                    int64   `json:"total"`
	MaxIdleInTxSeconds       float64 `json:"maxIdleInTxSeconds"`
	LongestActiveSeconds     float64 `json:"longestActiveSeconds"`
}

// CheckpointerStats captures pg_stat_checkpointer counters and timed vs requested ratio.
type CheckpointerStats struct {
	NumTimed       int64   `json:"numTimed"`
	NumRequested   int64   `json:"numRequested"`
	RequestedRatio float64 `json:"requestedRatio"`
	WriteTimeMs    float64 `json:"writeTimeMs"`
	SyncTimeMs     float64 `json:"syncTimeMs"`
	BuffersWritten int64   `json:"buffersWritten"`
}

// TableBloatStat describes dead tuples, table size, and autovacuum freshness for one user table.
type TableBloatStat struct {
	SchemaName           string     `json:"schemaName"`
	TableName            string     `json:"tableName"`
	LiveTuples           int64      `json:"liveTuples"`
	DeadTuples           int64      `json:"deadTuples"`
	DeadTuplePct         float64    `json:"deadTuplePct"`
	TableBytes           int64      `json:"tableBytes"`
	LastAutovacuum       *time.Time `json:"lastAutovacuum,omitempty"`
	AutovacuumAgeSeconds *float64   `json:"autovacuumAgeSeconds,omitempty"`
	SeqScan              int64      `json:"seqScan"`
	IdxScan              int64      `json:"idxScan"`
}

// DatabaseSizeStat captures pg_database_size and buffer cache hit ratio for the active database.
type DatabaseSizeStat struct {
	DatabaseName     string  `json:"databaseName"`
	SizeBytes        int64   `json:"sizeBytes"`
	BlksHit          int64   `json:"blksHit"`
	BlksRead         int64   `json:"blksRead"`
	CacheHitRatioPct float64 `json:"cacheHitRatioPct"`
}

// SlowQueryStat describes one opt-in pg_stat_statements entry with scrubbed query text.
type SlowQueryStat struct {
	QueryID         int64   `json:"queryId"`
	Calls           int64   `json:"calls"`
	TotalExecTimeMs float64 `json:"totalExecTimeMs"`
	MeanExecTimeMs  float64 `json:"meanExecTimeMs"`
	Rows            int64   `json:"rows"`
	NormalizedQuery string  `json:"normalizedQuery"`
}

// PGInternalsSnapshot aggregates live read-only pg_stat_* observations.
type PGInternalsSnapshot struct {
	CollectedAt  time.Time         `json:"collectedAt"`
	Activity     ActivitySummary   `json:"activity"`
	Checkpointer CheckpointerStats `json:"checkpointer"`
	Database     DatabaseSizeStat  `json:"database"`
	TableBloat   []TableBloatStat  `json:"tableBloat"`
	SlowQueries  []SlowQueryStat   `json:"slowQueries,omitempty"`
}

// Bounded, read-only static SQL queries for PostgreSQL internals (T1.9).
const (
	SQLActivitySummary = `
SELECT
	COUNT(*) FILTER (WHERE state = 'active')::bigint,
	COUNT(*) FILTER (WHERE state = 'idle')::bigint,
	COUNT(*) FILTER (WHERE state = 'idle in transaction')::bigint,
	COUNT(*) FILTER (WHERE state = 'idle in transaction (aborted)')::bigint,
	COUNT(*) FILTER (WHERE wait_event_type = 'Lock')::bigint,
	COUNT(*) FILTER (WHERE state IS NULL OR state NOT IN ('active', 'idle', 'idle in transaction', 'idle in transaction (aborted)'))::bigint,
	COUNT(*)::bigint,
	COALESCE(MAX(EXTRACT(EPOCH FROM (NOW() - xact_start))) FILTER (WHERE state LIKE 'idle in transaction%'), 0)::double precision,
	COALESCE(MAX(EXTRACT(EPOCH FROM (NOW() - query_start))) FILTER (WHERE state = 'active'), 0)::double precision
FROM pg_stat_activity
WHERE pid <> pg_backend_pid() AND (backend_type = 'client backend' OR backend_type IS NULL)`

	SQLCheckpointerStats = `
SELECT
	COALESCE(num_timed, 0)::bigint,
	COALESCE(num_requested, 0)::bigint,
	COALESCE(write_time, 0)::double precision,
	COALESCE(sync_time, 0)::double precision,
	COALESCE(buffers_written, 0)::bigint
FROM pg_stat_checkpointer`

	SQLTableBloat = `
SELECT
	schemaname::text,
	relname::text,
	COALESCE(n_live_tup, 0)::bigint,
	COALESCE(n_dead_tup, 0)::bigint,
	COALESCE(pg_total_relation_size(relid), 0)::bigint,
	last_autovacuum,
	EXTRACT(EPOCH FROM (NOW() - last_autovacuum))::double precision,
	COALESCE(seq_scan, 0)::bigint,
	COALESCE(idx_scan, 0)::bigint
FROM pg_stat_user_tables
ORDER BY n_dead_tup DESC, relid ASC
LIMIT $1`

	SQLDatabaseSizeAndCache = `
SELECT
	datname::text,
	COALESCE(pg_database_size(datname), 0)::bigint,
	COALESCE(blks_hit, 0)::bigint,
	COALESCE(blks_read, 0)::bigint
FROM pg_stat_database
WHERE datname = current_database()`

	SQLSlowQueries = `
SELECT
	COALESCE(queryid, 0)::bigint,
	COALESCE(calls, 0)::bigint,
	COALESCE(total_exec_time, 0)::double precision,
	COALESCE(mean_exec_time, 0)::double precision,
	COALESCE(rows, 0)::bigint,
	COALESCE(LEFT(query, 512), '')::text
FROM pg_stat_statements
WHERE dbid = (SELECT oid FROM pg_database WHERE datname = current_database()) AND calls > 0
ORDER BY mean_exec_time DESC, calls DESC
LIMIT $1`
)

// ClampStatsLimit constrains SQL LIMIT parameters within [1, maxLimit].
func ClampStatsLimit(limit, defaultLimit, maxLimit int) int {
	if maxLimit < 1 {
		maxLimit = 1
	}
	if defaultLimit < 1 || defaultLimit > maxLimit {
		defaultLimit = maxLimit
	}
	if limit <= 0 {
		return defaultLimit
	}
	if limit > maxLimit {
		return maxLimit
	}
	return limit
}

func finiteOrZero(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) || v < 0 {
		return 0
	}
	return v
}

// ComputeCacheHitRatio returns percentage [0, 100] of block reads served from shared buffers.
func ComputeCacheHitRatio(blksHit, blksRead int64) float64 {
	if blksHit < 0 {
		blksHit = 0
	}
	if blksRead < 0 {
		blksRead = 0
	}
	total := float64(blksHit) + float64(blksRead)
	if total <= 0 {
		return 0
	}
	return (float64(blksHit) / total) * 100.0
}

// ComputeDeadTuplePct returns percentage [0, 100] of dead tuples relative to live+dead tuples.
func ComputeDeadTuplePct(live, dead int64) float64 {
	if live < 0 {
		live = 0
	}
	if dead < 0 {
		dead = 0
	}
	total := float64(live) + float64(dead)
	if total <= 0 {
		return 0
	}
	return (float64(dead) / total) * 100.0
}

// ComputeRequestedRatio returns the fraction [0, 1] of requested vs total checkpoints.
func ComputeRequestedRatio(numTimed, numRequested int64) float64 {
	if numTimed < 0 {
		numTimed = 0
	}
	if numRequested < 0 {
		numRequested = 0
	}
	total := float64(numTimed) + float64(numRequested)
	if total <= 0 {
		return 0
	}
	return float64(numRequested) / total
}

// SanitizeNormalizedQuery defensively strips single-quoted string literals (preventing
// accidental bind PII exposure), collapses whitespace, removes control characters, and
// truncates safely on a UTF-8 rune boundary.
func SanitizeNormalizedQuery(q string, maxLen int) string {
	if maxLen <= 0 {
		maxLen = defaultMaxQueryTextLen
	}
	var b strings.Builder
	b.Grow(len(q))
	inQuote := false
	lastSpace := true
	for i := 0; i < len(q); {
		r, size := utf8.DecodeRuneInString(q[i:])
		i += size
		if inQuote {
			if r == '\'' {
				if i < len(q) && q[i] == '\'' {
					i++ // escaped quote ''
					continue
				}
				inQuote = false
			}
			continue
		}
		if r == '\'' {
			b.WriteByte('?')
			inQuote = true
			lastSpace = false
			continue
		}
		if unicode.IsSpace(r) || unicode.IsControl(r) {
			if !lastSpace {
				b.WriteByte(' ')
				lastSpace = true
			}
			continue
		}
		b.WriteRune(r)
		lastSpace = false
	}
	out := strings.TrimSpace(b.String())
	if utf8.RuneCountInString(out) > maxLen {
		runes := []rune(out)
		out = string(runes[:maxLen])
	}
	return out
}

// ScanActivitySummary scans one row from SQLActivitySummary into ActivitySummary.
func ScanActivitySummary(row RowScanner) (ActivitySummary, error) {
	var out ActivitySummary
	if err := row.Scan(
		&out.Active,
		&out.Idle,
		&out.IdleInTransaction,
		&out.IdleInTransactionAborted,
		&out.WaitingLocks,
		&out.Other,
		&out.Total,
		&out.MaxIdleInTxSeconds,
		&out.LongestActiveSeconds,
	); err != nil {
		return ActivitySummary{}, err
	}
	out.MaxIdleInTxSeconds = finiteOrZero(out.MaxIdleInTxSeconds)
	out.LongestActiveSeconds = finiteOrZero(out.LongestActiveSeconds)
	return out, nil
}

// ScanCheckpointerStats scans one row from SQLCheckpointerStats into CheckpointerStats.
func ScanCheckpointerStats(row RowScanner) (CheckpointerStats, error) {
	var out CheckpointerStats
	if err := row.Scan(
		&out.NumTimed,
		&out.NumRequested,
		&out.WriteTimeMs,
		&out.SyncTimeMs,
		&out.BuffersWritten,
	); err != nil {
		return CheckpointerStats{}, err
	}
	out.WriteTimeMs = finiteOrZero(out.WriteTimeMs)
	out.SyncTimeMs = finiteOrZero(out.SyncTimeMs)
	out.RequestedRatio = ComputeRequestedRatio(out.NumTimed, out.NumRequested)
	return out, nil
}

// ScanTableBloatRows scans bounded rows from SQLTableBloat into TableBloatStat entries.
func ScanTableBloatRows(rows RowsScanner) ([]TableBloatStat, error) {
	defer rows.Close()
	out := make([]TableBloatStat, 0)
	for rows.Next() {
		var item TableBloatStat
		if err := rows.Scan(
			&item.SchemaName,
			&item.TableName,
			&item.LiveTuples,
			&item.DeadTuples,
			&item.TableBytes,
			&item.LastAutovacuum,
			&item.AutovacuumAgeSeconds,
			&item.SeqScan,
			&item.IdxScan,
		); err != nil {
			return nil, err
		}
		item.DeadTuplePct = ComputeDeadTuplePct(item.LiveTuples, item.DeadTuples)
		if item.AutovacuumAgeSeconds != nil {
			age := finiteOrZero(*item.AutovacuumAgeSeconds)
			item.AutovacuumAgeSeconds = &age
		}
		out = append(out, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// ScanDatabaseSizeAndCache scans one row from SQLDatabaseSizeAndCache.
func ScanDatabaseSizeAndCache(row RowScanner) (DatabaseSizeStat, error) {
	var out DatabaseSizeStat
	if err := row.Scan(
		&out.DatabaseName,
		&out.SizeBytes,
		&out.BlksHit,
		&out.BlksRead,
	); err != nil {
		return DatabaseSizeStat{}, err
	}
	out.CacheHitRatioPct = ComputeCacheHitRatio(out.BlksHit, out.BlksRead)
	return out, nil
}

// ScanSlowQueryRows scans bounded rows from SQLSlowQueries and scrubs query literals.
func ScanSlowQueryRows(rows RowsScanner) ([]SlowQueryStat, error) {
	defer rows.Close()
	out := make([]SlowQueryStat, 0)
	for rows.Next() {
		var item SlowQueryStat
		var rawQuery string
		if err := rows.Scan(
			&item.QueryID,
			&item.Calls,
			&item.TotalExecTimeMs,
			&item.MeanExecTimeMs,
			&item.Rows,
			&rawQuery,
		); err != nil {
			return nil, err
		}
		item.TotalExecTimeMs = finiteOrZero(item.TotalExecTimeMs)
		item.MeanExecTimeMs = finiteOrZero(item.MeanExecTimeMs)
		item.NormalizedQuery = SanitizeNormalizedQuery(rawQuery, defaultMaxQueryTextLen)
		out = append(out, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// CountEntities reads real row counts across all 9 core entity tables using static SQL.
func (c *Client) CountEntities(ctx context.Context) (EntityCounts, error) {
	if err := c.requirePool(); err != nil {
		return EntityCounts{}, err
	}
	var out EntityCounts
	err := c.pool.QueryRow(ctx, `
		SELECT
			(SELECT COUNT(*) FROM storage_pools),
			(SELECT COUNT(*) FROM networks),
			(SELECT COUNT(*) FROM firewall_rules),
			(SELECT COUNT(*) FROM snapshot_policies),
			(SELECT COUNT(*) FROM integration_connections),
			(SELECT COUNT(*) FROM migration_plans),
			(SELECT COUNT(*) FROM backup_jobs),
			(SELECT COUNT(*) FROM audit_log),
			(SELECT COUNT(*) FROM domain_events)
	`).Scan(
		&out.StoragePools,
		&out.Networks,
		&out.FirewallRules,
		&out.SnapshotPolicies,
		&out.IntegrationConnections,
		&out.MigrationPlans,
		&out.BackupJobs,
		&out.AuditLog,
		&out.DomainEvents,
	)
	return out, err
}

// QueryActivitySummary executes SQLActivitySummary with a bounded 3s timeout.
func (c *Client) QueryActivitySummary(ctx context.Context) (ActivitySummary, error) {
	if err := c.requirePool(); err != nil {
		return ActivitySummary{}, err
	}
	qCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	return ScanActivitySummary(c.pool.QueryRow(qCtx, SQLActivitySummary))
}

// QueryCheckpointerStats executes SQLCheckpointerStats with a bounded 3s timeout.
func (c *Client) QueryCheckpointerStats(ctx context.Context) (CheckpointerStats, error) {
	if err := c.requirePool(); err != nil {
		return CheckpointerStats{}, err
	}
	qCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	return ScanCheckpointerStats(c.pool.QueryRow(qCtx, SQLCheckpointerStats))
}

// QueryTableBloat executes SQLTableBloat bounded to [1, maxBloatLimit] rows.
func (c *Client) QueryTableBloat(ctx context.Context, limit int) ([]TableBloatStat, error) {
	if err := c.requirePool(); err != nil {
		return nil, err
	}
	qCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	rows, err := c.pool.Query(qCtx, SQLTableBloat, ClampStatsLimit(limit, defaultBloatLimit, maxBloatLimit))
	if err != nil {
		return nil, err
	}
	return ScanTableBloatRows(rows)
}

// QueryDatabaseSizeAndCache executes SQLDatabaseSizeAndCache with a bounded 3s timeout.
func (c *Client) QueryDatabaseSizeAndCache(ctx context.Context) (DatabaseSizeStat, error) {
	if err := c.requirePool(); err != nil {
		return DatabaseSizeStat{}, err
	}
	qCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	return ScanDatabaseSizeAndCache(c.pool.QueryRow(qCtx, SQLDatabaseSizeAndCache))
}

// QuerySlowQueries executes the opt-in read-only pg_stat_statements query capped at 10 rows.
func (c *Client) QuerySlowQueries(ctx context.Context, limit int) ([]SlowQueryStat, error) {
	if err := c.requirePool(); err != nil {
		return nil, err
	}
	qCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	rows, err := c.pool.Query(qCtx, SQLSlowQueries, ClampStatsLimit(limit, defaultSlowQueryLimit, maxSlowQueryLimit))
	if err != nil {
		return nil, err
	}
	return ScanSlowQueryRows(rows)
}

// QueryInternalsSnapshot collects live pg_stat_* observations without fabricating missing stats.
// pg_stat_statements is queried only when includeSlowQueries is true.
func (c *Client) QueryInternalsSnapshot(ctx context.Context, includeSlowQueries bool) (PGInternalsSnapshot, error) {
	if err := c.requirePool(); err != nil {
		return PGInternalsSnapshot{}, err
	}
	activity, err := c.QueryActivitySummary(ctx)
	if err != nil {
		return PGInternalsSnapshot{}, err
	}
	ckpt, err := c.QueryCheckpointerStats(ctx)
	if err != nil {
		return PGInternalsSnapshot{}, err
	}
	dbStat, err := c.QueryDatabaseSizeAndCache(ctx)
	if err != nil {
		return PGInternalsSnapshot{}, err
	}
	bloat, err := c.QueryTableBloat(ctx, defaultBloatLimit)
	if err != nil {
		return PGInternalsSnapshot{}, err
	}
	snap := PGInternalsSnapshot{
		CollectedAt:  time.Now().UTC(),
		Activity:     activity,
		Checkpointer: ckpt,
		Database:     dbStat,
		TableBloat:   bloat,
	}
	if includeSlowQueries {
		slow, slowErr := c.QuerySlowQueries(ctx, defaultSlowQueryLimit)
		if slowErr != nil {
			return PGInternalsSnapshot{}, slowErr
		}
		snap.SlowQueries = slow
	}
	return snap, nil
}
