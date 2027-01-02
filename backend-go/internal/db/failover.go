// Package db — multi-host failover DSN handling, bounded exponential-backoff reconnect,
// fail-closed schema_migrations boot gate, and monthly metric rollup partition maintenance.
package db

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"math/big"
	"net/url"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// DefaultTargetSessionAttrs enforces primary routing on multi-host PostgreSQL DSNs.
const DefaultTargetSessionAttrs = "read-write"

var rollupParentTables = []string{
	"metric_rollups_5m",
	"metric_rollups_1h",
	"metric_rollups_1d",
}

// RetryOptions configures bounded exponential-backoff database connection retries.
type RetryOptions struct {
	MaxAttempts  int
	InitialDelay time.Duration
	MaxDelay     time.Duration
	Jitter       bool
	// Optional hooks for deterministic unit testing.
	Dial  func(ctx context.Context, dsn string) (*Client, error)
	Sleep func(ctx context.Context, d time.Duration) error
}

// PartitionSpec describes one UTC monthly range partition for a metric rollup parent table.
type PartitionSpec struct {
	Parent string
	Name   string
	Start  time.Time
	End    time.Time
}

// IsMultiHostDSN reports whether dsn specifies multiple comma-separated PostgreSQL hosts.
func IsMultiHostDSN(dsn string) bool {
	trimmed := strings.TrimSpace(dsn)
	if trimmed == "" {
		return false
	}
	if strings.HasPrefix(trimmed, "postgres://") || strings.HasPrefix(trimmed, "postgresql://") {
		u, err := url.Parse(trimmed)
		if err != nil {
			return false
		}
		return strings.Contains(u.Host, ",")
	}
	// Keyword/value libpq DSN (e.g. "host=h1,h2 dbname=sparkve").
	for _, field := range strings.Fields(trimmed) {
		if strings.HasPrefix(field, "host=") {
			val := strings.TrimPrefix(field, "host=")
			if strings.Contains(val, ",") {
				return true
			}
		}
	}
	return false
}

// NormalizeFailoverDSN trims dsn and defaults target_session_attrs=read-write on multi-host DSNs
// when the caller has not explicitly selected a session mode.
func NormalizeFailoverDSN(dsn string) (string, error) {
	trimmed := strings.TrimSpace(dsn)
	if trimmed == "" {
		return "", errors.New("database DSN is empty")
	}
	if !IsMultiHostDSN(trimmed) {
		return trimmed, nil
	}
	if strings.HasPrefix(trimmed, "postgres://") || strings.HasPrefix(trimmed, "postgresql://") {
		u, err := url.Parse(trimmed)
		if err != nil {
			return "", fmt.Errorf("invalid postgres URI: %w", err)
		}
		q := u.Query()
		if strings.TrimSpace(q.Get("target_session_attrs")) == "" {
			q.Set("target_session_attrs", DefaultTargetSessionAttrs)
			u.RawQuery = q.Encode()
		}
		return u.String(), nil
	}
	// Keyword/value libpq DSN.
	hasTSA := false
	for _, field := range strings.Fields(trimmed) {
		if strings.HasPrefix(field, "target_session_attrs=") {
			hasTSA = true
			break
		}
	}
	if !hasTSA {
		return trimmed + " target_session_attrs=" + DefaultTargetSessionAttrs, nil
	}
	return trimmed, nil
}

func defaultSleep(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func nextBackoffDelay(attempt int, opts RetryOptions) time.Duration {
	delay := opts.InitialDelay
	for i := 0; i < attempt && delay < opts.MaxDelay; i++ {
		if delay > opts.MaxDelay/2 {
			delay = opts.MaxDelay
			break
		}
		delay *= 2
	}
	if delay > opts.MaxDelay {
		delay = opts.MaxDelay
	}
	if opts.Jitter && delay > 0 {
		half := delay / 2
		// Add bounded +/-25% jitter around 0.75*delay..1.0*delay without exceeding MaxDelay.
		jitterSpan := half / 2
		if jitterSpan > 0 {
			n, err := rand.Int(rand.Reader, big.NewInt(int64(jitterSpan)+1))
			if err == nil {
				delay = delay - jitterSpan + time.Duration(n.Int64())
			}
		}
	}
	return delay
}

// ConnectWithRetry dials PostgreSQL with bounded exponential backoff until connected or ctx expires.
func ConnectWithRetry(ctx context.Context, dsn string, opts RetryOptions) (*Client, error) {
	normalized, err := NormalizeFailoverDSN(dsn)
	if err != nil {
		return nil, err
	}
	if opts.MaxAttempts <= 0 {
		opts.MaxAttempts = 5
	}
	if opts.InitialDelay <= 0 {
		opts.InitialDelay = 250 * time.Millisecond
	}
	if opts.MaxDelay <= 0 {
		opts.MaxDelay = 10 * time.Second
	}
	if opts.MaxDelay < opts.InitialDelay {
		opts.MaxDelay = opts.InitialDelay
	}
	dial := opts.Dial
	if dial == nil {
		dial = Connect
	}
	sleep := opts.Sleep
	if sleep == nil {
		sleep = defaultSleep
	}

	var lastErr error
	for attempt := 0; attempt < opts.MaxAttempts; attempt++ {
		if ctxErr := ctx.Err(); ctxErr != nil {
			if lastErr != nil {
				return nil, fmt.Errorf("database connect aborted: %w (last error: %v)", ctxErr, lastErr)
			}
			return nil, ctxErr
		}
		client, dialErr := dial(ctx, normalized)
		if dialErr == nil {
			return client, nil
		}
		lastErr = dialErr
		if attempt == opts.MaxAttempts-1 {
			break
		}
		if sleepErr := sleep(ctx, nextBackoffDelay(attempt, opts)); sleepErr != nil {
			return nil, fmt.Errorf("database connect aborted during backoff: %w (last error: %v)", sleepErr, lastErr)
		}
	}
	return nil, fmt.Errorf("database connect failed after %d attempts: %w", opts.MaxAttempts, lastErr)
}

// VerifySchemaVersion is a fail-closed boot gate ensuring expected migration version is recorded in schema_migrations.
func VerifySchemaVersion(ctx context.Context, pool *pgxpool.Pool, expected string) error {
	if pool == nil {
		return errors.New("database pool is nil")
	}
	target := strings.TrimSpace(expected)
	if target == "" {
		return errors.New("expected schema version must not be empty")
	}
	var found string
	err := pool.QueryRow(ctx, `SELECT version FROM schema_migrations WHERE version = $1`, target).Scan(&found)
	if err != nil {
		return fmt.Errorf("schema version gate failed for %q: %w", target, err)
	}
	if found != target {
		return fmt.Errorf("schema version mismatch: expected %q, got %q", target, found)
	}
	return nil
}

// VerifySchemaVersion checks that expected migration version is applied on this Client.
func (c *Client) VerifySchemaVersion(ctx context.Context, expected string) error {
	if err := c.requirePool(); err != nil {
		return err
	}
	return VerifySchemaVersion(ctx, c.pool, expected)
}

// BuildMonthlyPartitionSpecs computes UTC partition definitions for current, current+1, and current+2 months.
func BuildMonthlyPartitionSpecs(now time.Time) []PartitionSpec {
	utc := now.UTC()
	baseMonth := time.Date(utc.Year(), utc.Month(), 1, 0, 0, 0, 0, time.UTC)
	specs := make([]PartitionSpec, 0, len(rollupParentTables)*3)
	for _, parent := range rollupParentTables {
		for offset := 0; offset <= 2; offset++ {
			start := baseMonth.AddDate(0, offset, 0)
			end := baseMonth.AddDate(0, offset+1, 0)
			specs = append(specs, PartitionSpec{
				Parent: parent,
				Name:   fmt.Sprintf("%s_%04d_%02d", parent, start.Year(), int(start.Month())),
				Start:  start,
				End:    end,
			})
		}
	}
	return specs
}

// EnsureMonthlyPartitions pre-creates current + 2 future UTC monthly partitions for metric_rollups_{5m,1h,1d}.
func EnsureMonthlyPartitions(ctx context.Context, pool *pgxpool.Pool, now time.Time) ([]string, error) {
	if pool == nil {
		return nil, errors.New("database pool is nil")
	}
	specs := BuildMonthlyPartitionSpecs(now)
	created := make([]string, 0, len(specs))
	for _, spec := range specs {
		stmt := fmt.Sprintf(
			"CREATE TABLE IF NOT EXISTS %s PARTITION OF %s FOR VALUES FROM ('%s') TO ('%s')",
			pgx.Identifier{spec.Name}.Sanitize(),
			pgx.Identifier{spec.Parent}.Sanitize(),
			spec.Start.Format(time.RFC3339),
			spec.End.Format(time.RFC3339),
		)
		if _, err := pool.Exec(ctx, stmt); err != nil {
			return created, fmt.Errorf("create partition %s: %w", spec.Name, err)
		}
		created = append(created, spec.Name)
	}
	return created, nil
}

// EnsureMonthlyPartitions pre-creates current + 2 future UTC monthly partitions using this Client.
func (c *Client) EnsureMonthlyPartitions(ctx context.Context, now time.Time) ([]string, error) {
	if err := c.requirePool(); err != nil {
		return nil, err
	}
	return EnsureMonthlyPartitions(ctx, c.pool, now)
}
