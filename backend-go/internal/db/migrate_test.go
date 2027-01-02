package db

import "testing"

func TestLoadMigrationManifestFindsOrderedSQL(t *testing.T) {
	files, err := LoadMigrationManifest("../../migrations")
	if err != nil {
		t.Fatalf("LoadMigrationManifest failed: %v", err)
	}
	if len(files) < 3 {
		t.Fatalf("expected at least 3 forward migrations, got %d", len(files))
	}
	if files[0].Version != "0001_initial_schema" || files[2].Version != "0003_constraints_triggers_migrations" {
		t.Fatalf("unexpected migration order: %+v", files)
	}
	if len(files[0].SHA256) != 64 {
		t.Fatalf("expected 64-char SHA-256 checksum, got %q", files[0].SHA256)
	}
}
