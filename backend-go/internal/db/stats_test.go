package db

import (
	"context"
	"errors"
	"math"
	"strings"
	"testing"
	"time"
)

type fakeRow struct {
	vals []any
	err  error
}

func (r fakeRow) Scan(dest ...any) error {
	if r.err != nil {
		return r.err
	}
	if len(dest) != len(r.vals) {
		return errors.New("scan column count mismatch")
	}
	for i := range dest {
		switch d := dest[i].(type) {
		case *int64:
			*d = r.vals[i].(int64)
		case *float64:
			*d = r.vals[i].(float64)
		case *string:
			*d = r.vals[i].(string)
		case **time.Time:
			if r.vals[i] == nil {
				*d = nil
			} else {
				ts := r.vals[i].(time.Time)
				*d = &ts
			}
		case **float64:
			if r.vals[i] == nil {
				*d = nil
			} else {
				fv := r.vals[i].(float64)
				*d = &fv
			}
		default:
			return errors.New("unsupported fake scan dest type")
		}
	}
	return nil
}

type fakeRows struct {
	data   [][]any
	idx    int
	rowErr error
	err    error
	closed bool
}

func (r *fakeRows) Next() bool {
	if r.idx >= len(r.data) {
		return false
	}
	r.idx++
	return true
}

func (r *fakeRows) Scan(dest ...any) error {
	if r.rowErr != nil {
		return r.rowErr
	}
	return fakeRow{vals: r.data[r.idx-1]}.Scan(dest...)
}

func (r *fakeRows) Err() error { return r.err }
func (r *fakeRows) Close()     { r.closed = true }

func TestStatsSQLReadOnlyAndBounded(t *testing.T) {
	forbidden := []string{"INSERT ", "UPDATE ", "DELETE ", "DROP ", "TRUNCATE ", "ALTER "}
	queries := map[string]string{
		"activity":     SQLActivitySummary,
		"checkpointer": SQLCheckpointerStats,
		"bloat":        SQLTableBloat,
		"dbsize":       SQLDatabaseSizeAndCache,
		"slow":         SQLSlowQueries,
	}
	for name, q := range queries {
		trimmed := strings.ToUpper(strings.TrimSpace(q))
		if !strings.HasPrefix(trimmed, "SELECT") {
			t.Fatalf("%s SQL must start with SELECT", name)
		}
		for _, kw := range forbidden {
			if strings.Contains(trimmed, kw) {
				t.Fatalf("%s SQL contains mutating keyword %q", name, kw)
			}
		}
	}
	if !strings.Contains(SQLTableBloat, "LIMIT $1") || !strings.Contains(SQLSlowQueries, "LIMIT $1") {
		t.Fatal("multi-row stats queries must enforce parameterized LIMIT $1")
	}
}

func TestStatsRatioAndLimitHelpers(t *testing.T) {
	if got := ClampStatsLimit(0, 20, 100); got != 20 {
		t.Fatalf("expected default 20, got %d", got)
	}
	if got := ClampStatsLimit(-5, 20, 100); got != 20 {
		t.Fatalf("expected default 20 for negative, got %d", got)
	}
	if got := ClampStatsLimit(500, 10, 10); got != 10 {
		t.Fatalf("expected clamp 10, got %d", got)
	}
	if got := ComputeCacheHitRatio(0, 0); got != 0 {
		t.Fatalf("expected 0 ratio for zero blocks, got %v", got)
	}
	if got := ComputeCacheHitRatio(95, 5); math.Abs(got-95.0) > 1e-9 {
		t.Fatalf("expected 95%%, got %v", got)
	}
	if got := ComputeDeadTuplePct(0, 0); got != 0 {
		t.Fatalf("expected 0 dead pct, got %v", got)
	}
	if got := ComputeDeadTuplePct(80, 20); math.Abs(got-20.0) > 1e-9 {
		t.Fatalf("expected 20%%, got %v", got)
	}
	if got := ComputeRequestedRatio(0, 0); got != 0 {
		t.Fatalf("expected 0 requested ratio, got %v", got)
	}
	if got := ComputeRequestedRatio(3, 1); math.Abs(got-0.25) > 1e-9 {
		t.Fatalf("expected 0.25, got %v", got)
	}
}

func TestSanitizeNormalizedQuery(t *testing.T) {
	raw := "SELECT  *  FROM users\n\tWHERE email = 'alice@example.com' AND note = 'it''s secret'\x00 LIMIT $1"
	got := SanitizeNormalizedQuery(raw, 256)
	want := "SELECT * FROM users WHERE email = ? AND note = ? LIMIT $1"
	if got != want {
		t.Fatalf("got %q want %q", got, want)
	}
	trunc := SanitizeNormalizedQuery("SELECT column_a, column_b FROM metric_rollups_1h", 12)
	if trunc != "SELECT colum" {
		t.Fatalf("unexpected truncation: %q", trunc)
	}
}

func TestScanners(t *testing.T) {
	act, err := ScanActivitySummary(fakeRow{vals: []any{int64(3), int64(10), int64(2), int64(1), int64(1), int64(0), int64(17), math.NaN(), float64(4.5)}})
	if err != nil || act.Total != 17 || act.IdleInTransaction != 2 || act.MaxIdleInTxSeconds != 0 || act.LongestActiveSeconds != 4.5 {
		t.Fatalf("unexpected activity summary: %+v err=%v", act, err)
	}

	ckpt, err := ScanCheckpointerStats(fakeRow{vals: []any{int64(6), int64(4), float64(120.5), math.Inf(1), int64(900)}})
	if err != nil || math.Abs(ckpt.RequestedRatio-0.4) > 1e-9 || ckpt.SyncTimeMs != 0 {
		t.Fatalf("unexpected checkpointer stats: %+v err=%v", ckpt, err)
	}

	ts := time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)
	bloatRows := &fakeRows{data: [][]any{
		{"public", "audit_log", int64(800), int64(200), int64(4096), ts, float64(600), int64(10), int64(99)},
		{"public", "domain_events", int64(0), int64(0), int64(1024), nil, nil, int64(0), int64(0)},
	}}
	bloat, err := ScanTableBloatRows(bloatRows)
	if err != nil || !bloatRows.closed || len(bloat) != 2 || math.Abs(bloat[0].DeadTuplePct-20.0) > 1e-9 || bloat[1].LastAutovacuum != nil {
		t.Fatalf("unexpected bloat stats: %+v closed=%v err=%v", bloat, bloatRows.closed, err)
	}

	errRows := &fakeRows{data: [][]any{{"public", "x", int64(1), int64(1), int64(1), nil, nil, int64(0), int64(0)}}, err: errors.New("boom")}
	if _, err := ScanTableBloatRows(errRows); err == nil || !errRows.closed {
		t.Fatalf("expected rows.Err() propagation and close, got err=%v closed=%v", err, errRows.closed)
	}

	dbStat, err := ScanDatabaseSizeAndCache(fakeRow{vals: []any{"sparkve", int64(1048576), int64(980), int64(20)}})
	if err != nil || dbStat.DatabaseName != "sparkve" || math.Abs(dbStat.CacheHitRatioPct-98.0) > 1e-9 {
		t.Fatalf("unexpected db stat: %+v err=%v", dbStat, err)
	}

	slowRows := &fakeRows{data: [][]any{
		{int64(42), int64(12), float64(240), float64(20), int64(120), "SELECT * FROM sessions WHERE token = 'secret'"},
	}}
	slow, err := ScanSlowQueryRows(slowRows)
	if err != nil || !slowRows.closed || len(slow) != 1 || strings.Contains(slow[0].NormalizedQuery, "secret") {
		t.Fatalf("unexpected slow query stats: %+v err=%v", slow, err)
	}
}

func TestNilClientReturnsError(t *testing.T) {
	var c *Client
	ctx := context.Background()
	if _, err := c.QueryActivitySummary(ctx); err == nil {
		t.Fatal("expected nil client error for QueryActivitySummary")
	}
	if _, err := c.QueryCheckpointerStats(ctx); err == nil {
		t.Fatal("expected nil client error for QueryCheckpointerStats")
	}
	if _, err := c.QueryTableBloat(ctx, 10); err == nil {
		t.Fatal("expected nil client error for QueryTableBloat")
	}
	if _, err := c.QueryDatabaseSizeAndCache(ctx); err == nil {
		t.Fatal("expected nil client error for QueryDatabaseSizeAndCache")
	}
	if _, err := c.QuerySlowQueries(ctx, 10); err == nil {
		t.Fatal("expected nil client error for QuerySlowQueries")
	}
	if _, err := c.QueryInternalsSnapshot(ctx, false); err == nil {
		t.Fatal("expected nil client error for QueryInternalsSnapshot")
	}
}
