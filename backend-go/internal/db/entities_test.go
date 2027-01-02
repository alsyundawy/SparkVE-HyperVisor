package db

import (
	"context"
	"os"
	"testing"

	"github.com/sparkve/sparkved/internal/models"
)

func TestClampPageLimit(t *testing.T) {
	if got := ClampPageLimit(0); got != defaultPageLimit {
		t.Fatalf("expected default %d, got %d", defaultPageLimit, got)
	}
	if got := ClampPageLimit(-5); got != defaultPageLimit {
		t.Fatalf("expected default for negative, got %d", got)
	}
	if got := ClampPageLimit(9999); got != maxPageLimit {
		t.Fatalf("expected max %d, got %d", maxPageLimit, got)
	}
	if got := ClampPageLimit(42); got != 42 {
		t.Fatalf("expected 42, got %d", got)
	}
}

func TestEntitiesFailClosedWithoutPool(t *testing.T) {
	ctx := context.Background()
	var c *Client
	if _, err := c.ListAuditEvents(ctx, 0, 10); err == nil {
		t.Fatal("expected error listing audit without pool")
	}
	if _, err := c.CountUnpublishedDomainEvents(ctx); err == nil {
		t.Fatal("expected error counting outbox without pool")
	}
	if _, err := c.ListUnpublishedDomainEvents(ctx, 10); err == nil {
		t.Fatal("expected error listing outbox without pool")
	}
	if err := c.MarkDomainEventPublished(ctx, 1); err == nil {
		t.Fatal("expected error marking outbox without pool")
	}
	if err := c.UpsertStoragePool(ctx, models.StoragePool{ID: "s1", Name: "pool"}); err == nil {
		t.Fatal("expected error upserting storage without pool")
	}
	if _, err := c.ListStoragePools(ctx); err == nil {
		t.Fatal("expected error listing storage without pool")
	}
	if err := c.UpsertNetwork(ctx, models.NetworkBridge{ID: "n1", Name: "vmbr0"}); err == nil {
		t.Fatal("expected error upserting network without pool")
	}
	if err := c.UpsertFirewallRule(ctx, models.FirewallRule{ID: "f1", Name: "allow"}); err == nil {
		t.Fatal("expected error upserting firewall without pool")
	}
	if err := c.UpsertSnapshotPolicy(ctx, models.SnapshotPolicy{ID: "p1", Name: "daily"}); err == nil {
		t.Fatal("expected error upserting snapshot policy without pool")
	}
	if err := c.UpsertIntegrationConnection(ctx, models.IntegrationConnection{ID: "i1", Name: "pve"}); err == nil {
		t.Fatal("expected error upserting integration without pool")
	}
	if err := c.UpsertMigrationPlan(ctx, models.MigrationPlan{ID: "m1", VMName: "vm1"}); err == nil {
		t.Fatal("expected error upserting migration plan without pool")
	}
	if err := c.UpsertBackupJob(ctx, models.BackupJob{ID: "b1", Name: "job1"}); err == nil {
		t.Fatal("expected error upserting backup job without pool")
	}
}

func TestPostgresIntegrationOptional(t *testing.T) {
	dsn := os.Getenv("SPARKVE_TEST_PG_DSN")
	if dsn == "" {
		t.Skip("SPARKVE_TEST_PG_DSN unset; live PostgreSQL integration test skipped")
	}
	ctx := context.Background()
	client, err := Connect(ctx, dsn)
	if err != nil {
		t.Fatalf("connect failed: %v", err)
	}
	defer client.Close()
	if _, err := client.ApplyMigrations(ctx, "../../migrations"); err != nil {
		t.Fatalf("apply migrations failed: %v", err)
	}
	st := client.CheckStatus(ctx)
	if !st.Connected || len(st.AppliedMigrations) < 3 {
		t.Fatalf("unexpected db status: %+v", st)
	}
	if _, err := client.ListAuditEvents(ctx, 0, 5); err != nil {
		t.Fatalf("list audit failed: %v", err)
	}
	if _, err := client.CountUnpublishedDomainEvents(ctx); err != nil {
		t.Fatalf("count outbox failed: %v", err)
	}
}
