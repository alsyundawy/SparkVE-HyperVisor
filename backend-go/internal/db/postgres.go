// Package db manages optional PostgreSQL control-plane connectivity and schema status.
package db

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Status describes live PostgreSQL connectivity and applied schema migrations.
type Status struct {
	Configured        bool     `json:"configured"`
	Connected         bool     `json:"connected"`
	ServerVersion     string   `json:"serverVersion,omitempty"`
	AppliedMigrations []string `json:"appliedMigrations,omitempty"`
	Error             string   `json:"error,omitempty"`
}

// Client wraps a pgx/v5 pool (>= v5.9.2 to mitigate CVE-2026-41889) using default extended protocol.
type Client struct {
	pool *pgxpool.Pool
}

// Connect opens a bounded PostgreSQL connection pool and pings the database.
// Multi-host DSNs automatically default to target_session_attrs=read-write when unset.
func Connect(ctx context.Context, dsn string) (*Client, error) {
	normalized, err := NormalizeFailoverDSN(dsn)
	if err != nil {
		return nil, err
	}
	cfg, err := pgxpool.ParseConfig(normalized)
	if err != nil {
		return nil, err
	}
	cfg.MaxConns = 8
	cfg.MinConns = 1
	cfg.MaxConnLifetime = 30 * time.Minute
	cfg.MaxConnIdleTime = 5 * time.Minute
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, err
	}
	pingCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	if err := pool.Ping(pingCtx); err != nil {
		pool.Close()
		return nil, err
	}
	return &Client{pool: pool}, nil
}

// Pool exposes the underlying pgxpool.Pool for boot gates and partition maintenance helpers.
func (c *Client) Pool() *pgxpool.Pool {
	if c == nil {
		return nil
	}
	return c.pool
}

// Close releases all pooled database connections.
func (c *Client) Close() {
	if c != nil && c.pool != nil {
		c.pool.Close()
	}
}

// CheckStatus verifies live connectivity and lists applied versions from schema_migrations.
func (c *Client) CheckStatus(ctx context.Context) Status {
	if c == nil || c.pool == nil {
		return Status{Configured: false, Connected: false}
	}
	qCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	var srvVer string
	if err := c.pool.QueryRow(qCtx, "SELECT current_setting('server_version')").Scan(&srvVer); err != nil {
		return Status{Configured: true, Connected: false, Error: err.Error()}
	}
	rows, err := c.pool.Query(qCtx, "SELECT version FROM schema_migrations ORDER BY version")
	if err != nil {
		return Status{Configured: true, Connected: true, ServerVersion: srvVer, Error: err.Error()}
	}
	defer rows.Close()
	applied := make([]string, 0, 4)
	for rows.Next() {
		var v string
		if scanErr := rows.Scan(&v); scanErr != nil {
			return Status{Configured: true, Connected: true, ServerVersion: srvVer, AppliedMigrations: applied, Error: scanErr.Error()}
		}
		applied = append(applied, v)
	}
	if err := rows.Err(); err != nil {
		return Status{Configured: true, Connected: true, ServerVersion: srvVer, AppliedMigrations: applied, Error: err.Error()}
	}
	return Status{
		Configured:        true,
		Connected:         true,
		ServerVersion:     srvVer,
		AppliedMigrations: applied,
	}
}
