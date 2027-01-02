package db

import (
	"context"
	"testing"
)

func TestVerifyManifestMatchAndDisconnectedClient(t *testing.T) {
	disk := []MigrationFile{{Version: "0001_initial_schema", SHA256: "abc"}}
	if err := VerifyManifestMatch(disk, map[string]string{"0001_initial_schema": "abc"}); err != nil {
		t.Fatalf("matching manifest rejected: %v", err)
	}
	if err := VerifyManifestMatch(disk, map[string]string{"0001_initial_schema": "def"}); err == nil {
		t.Fatal("expected drift rejection")
	}
	var c *Client
	if _, err := c.ApplyMigrations(context.Background(), "."); err == nil {
		t.Fatal("expected error for nil db client")
	}
	if err := c.EnqueueDomainEvent(context.Background(), "vm.created", "vm", "vm-1", "corr-1", map[string]string{"id": "1"}); err == nil {
		t.Fatal("expected error for nil db client outbox enqueue")
	}
}
