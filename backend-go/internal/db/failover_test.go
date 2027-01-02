package db

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestNormalizeFailoverDSN(t *testing.T) {
	single := "postgres://sparkve@127.0.0.1:5432/sparkve?sslmode=disable"
	got, err := NormalizeFailoverDSN(single)
	if err != nil || got != single {
		t.Fatalf("single-host DSN altered: got=%q err=%v", got, err)
	}

	multiURI := "postgres://sparkve@10.200.0.101:5432,10.200.0.102:5432/sparkve?sslmode=verify-full"
	got, err = NormalizeFailoverDSN(multiURI)
	if err != nil {
		t.Fatalf("multi-host URI failed: %v", err)
	}
	if !strings.Contains(got, "target_session_attrs=read-write") || !strings.Contains(got, "sslmode=verify-full") {
		t.Fatalf("expected target_session_attrs=read-write preserved with sslmode, got %q", got)
	}

	explicit := "postgres://sparkve@10.200.0.101:5432,10.200.0.102:5432/sparkve?target_session_attrs=prefer-standby"
	got, err = NormalizeFailoverDSN(explicit)
	if err != nil || !strings.Contains(got, "target_session_attrs=prefer-standby") {
		t.Fatalf("explicit target_session_attrs overwritten: got=%q err=%v", got, err)
	}

	kv := "host=10.200.0.101,10.200.0.102 port=5432 dbname=sparkve sslmode=verify-full"
	got, err = NormalizeFailoverDSN(kv)
	if err != nil || !strings.Contains(got, "target_session_attrs=read-write") {
		t.Fatalf("multi-host kv DSN missing target_session_attrs: got=%q err=%v", got, err)
	}

	if _, err := NormalizeFailoverDSN("   "); err == nil {
		t.Fatal("expected error for empty DSN")
	}
}

func TestConnectWithRetryBackoffAndContext(t *testing.T) {
	attempts := 0
	var sleeps []time.Duration
	sentinel := &Client{}

	client, err := ConnectWithRetry(context.Background(), "postgres://h1:5432,h2:5432/sparkve", RetryOptions{
		MaxAttempts:  4,
		InitialDelay: 10 * time.Millisecond,
		MaxDelay:     25 * time.Millisecond,
		Dial: func(_ context.Context, dsn string) (*Client, error) {
			attempts++
			if !strings.Contains(dsn, "target_session_attrs=read-write") {
				t.Fatalf("expected normalized failover DSN in Dial, got %q", dsn)
			}
			if attempts < 3 {
				return nil, errors.New("temporary failure")
			}
			return sentinel, nil
		},
		Sleep: func(_ context.Context, d time.Duration) error {
			sleeps = append(sleeps, d)
			return nil
		},
	})
	if err != nil || client != sentinel {
		t.Fatalf("expected success on 3rd attempt: client=%v err=%v", client, err)
	}
	if attempts != 3 || len(sleeps) != 2 || sleeps[0] != 10*time.Millisecond || sleeps[1] != 20*time.Millisecond {
		t.Fatalf("unexpected retry profile: attempts=%d sleeps=%v", attempts, sleeps)
	}

	ctx, cancel := context.WithCancel(context.Background())
	attempts = 0
	_, err = ConnectWithRetry(ctx, "postgres://h1:5432/sparkve", RetryOptions{
		MaxAttempts:  5,
		InitialDelay: 5 * time.Millisecond,
		MaxDelay:     20 * time.Millisecond,
		Dial: func(_ context.Context, _ string) (*Client, error) {
			attempts++
			return nil, errors.New("down")
		},
		Sleep: func(_ context.Context, _ time.Duration) error {
			cancel()
			return ctx.Err()
		},
	})
	if err == nil || attempts != 1 {
		t.Fatalf("expected cancel stop after 1 attempt, got attempts=%d err=%v", attempts, err)
	}
}

func TestBuildMonthlyPartitionSpecsYearRollover(t *testing.T) {
	now := time.Date(2026, time.December, 15, 23, 59, 0, 0, time.UTC)
	specs := BuildMonthlyPartitionSpecs(now)
	if len(specs) != 9 {
		t.Fatalf("expected 9 partitions (3 tables x 3 months), got %d", len(specs))
	}
	if specs[0].Name != "metric_rollups_5m_2026_12" || specs[1].Name != "metric_rollups_5m_2027_01" || specs[2].Name != "metric_rollups_5m_2027_02" {
		t.Fatalf("unexpected rollover names: %+v", specs[:3])
	}
	if !specs[1].Start.Equal(time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)) || !specs[1].End.Equal(time.Date(2027, 2, 1, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("unexpected UTC range bounds: %+v", specs[1])
	}
}

func TestBootGateAndPartitionsFailClosedNilPool(t *testing.T) {
	ctx := context.Background()
	if err := VerifySchemaVersion(ctx, nil, "0004_enterprise_iam_and_tasks"); err == nil {
		t.Fatal("expected error when pool is nil")
	}
	if _, err := EnsureMonthlyPartitions(ctx, nil, time.Now()); err == nil {
		t.Fatal("expected error when pool is nil")
	}
	var c *Client
	if err := c.VerifySchemaVersion(ctx, "0004_enterprise_iam_and_tasks"); err == nil {
		t.Fatal("expected error on nil Client")
	}
	if _, err := c.EnsureMonthlyPartitions(ctx, time.Now()); err == nil {
		t.Fatal("expected error on nil Client")
	}
}
