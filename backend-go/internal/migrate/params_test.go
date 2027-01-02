package migrate

import (
	"strings"
	"testing"
)

func TestMigrationFlagsAndTLSParams(t *testing.T) {
	flags, err := MigrationFlags(MigrationFlagOptions{Live: true, SharedStorage: true})
	if err != nil {
		t.Fatalf("MigrationFlags failed: %v", err)
	}
	if err := ValidateMigrateFlags(flags); err != nil {
		t.Fatalf("ValidateMigrateFlags failed: %v", err)
	}
	if flags&VirMigratePostcopy != 0 {
		t.Fatal("expected VIR_MIGRATE_POSTCOPY disabled by default")
	}
	if flags&VirMigrateLive == 0 || flags&VirMigrateTLS == 0 || flags&VirMigratePeer2Peer == 0 ||
		flags&VirMigratePersistDest == 0 || flags&VirMigrateUndefineSource == 0 {
		t.Fatalf("missing expected flags: %v", FormatMigrateFlags(flags))
	}

	if err := EnsureMigrateTLS(VirMigratePeer2Peer | VirMigratePersistDest | VirMigrateUndefineSource); err == nil {
		t.Fatal("expected EnsureMigrateTLS failure when VIR_MIGRATE_TLS missing")
	}
	if err := ValidateMigrateFlags(VirMigrateTLS | VirMigratePeer2Peer); err == nil || !strings.Contains(err.Error(), "VIR_MIGRATE_PERSIST_DEST") {
		t.Fatalf("expected missing mandatory flag error, got %v", err)
	}

	params, err := BuildMigrateParams(ParamsRequest{
		VMName:     "app-01",
		DestHost:   "10.10.20.12",
		MigrateTLS: true,
		Options:    MigrationFlagOptions{Live: true, SharedStorage: false, AutoConverge: true},
	})
	if err != nil {
		t.Fatalf("BuildMigrateParams failed: %v", err)
	}
	if !params.TLSEnforced || params.PostcopyEnabled || !params.PrivateTarget || params.DestURI != "qemu+tls://10.10.20.12:16514/system" {
		t.Fatalf("unexpected params: %+v", params)
	}
	if params.Flags&VirMigrateNonSharedDisk == 0 {
		t.Fatalf("expected NON_SHARED_DISK when SharedStorage=false: %+v", params.FlagNames)
	}

	// Public IP, IPv4-mapped public IP, loopback, migrate_tls=false, and opt-out postcopy must fail.
	for _, tc := range []struct {
		name string
		req  ParamsRequest
	}{
		{"tls disabled", ParamsRequest{VMName: "vm1", DestHost: "10.0.0.2", MigrateTLS: false}},
		{"public ipv4", ParamsRequest{VMName: "vm1", DestHost: "203.0.113.10", MigrateTLS: true}},
		{"mapped public ipv6", ParamsRequest{VMName: "vm1", DestHost: "::ffff:203.0.113.10", MigrateTLS: true}},
		{"loopback", ParamsRequest{VMName: "vm1", DestHost: "127.0.0.1", MigrateTLS: true}},
		{"explicit postcopy without opt-in", ParamsRequest{VMName: "vm1", DestHost: "192.168.1.5", MigrateTLS: true, ExplicitFlags: RequiredMigrateFlags | VirMigrateLive | VirMigratePostcopy}},
	} {
		if _, err := BuildMigrateParams(tc.req); err == nil {
			t.Fatalf("%s: expected error", tc.name)
		}
	}

	// Explicit opt-in for live postcopy is allowed.
	pc, err := BuildMigrateParams(ParamsRequest{
		VMName:     "db-01",
		DestHost:   "fd00::22",
		MigrateTLS: true,
		Options:    MigrationFlagOptions{Live: true, SharedStorage: true, AllowPostcopy: true},
	})
	if err != nil || !pc.PostcopyEnabled || !pc.PrivateTarget {
		t.Fatalf("expected live postcopy opt-in success: %+v err=%v", pc, err)
	}
}

func TestCheckTLSMigratePreflight(t *testing.T) {
	base := PreflightRequest{
		VMName:           "web-2",
		SourceNode:       "node1",
		DestNode:         "node2",
		VCPUs:            4,
		MemoryGB:         8,
		DestFreeMemoryGB: 64,
		DestCPUCores:     16,
		SharedStorage:    true,
	}
	ok := CheckTLSMigratePreflight(TLSPreflightRequest{
		PreflightRequest: base,
		DestHost:         "172.16.4.20",
		MigrateTLS:       true,
		RequirePrivateIP: true,
	})
	if !ok.Allowed {
		t.Fatalf("expected allowed TLS preflight, got blockers=%v", ok.Blockers)
	}
	blocked := CheckTLSMigratePreflight(TLSPreflightRequest{
		PreflightRequest: base,
		DestHost:         "198.51.100.7",
		MigrateTLS:       false,
		RequirePrivateIP: true,
	})
	if blocked.Allowed || len(blocked.Blockers) < 2 {
		t.Fatalf("expected migrate_tls and private-subnet blockers, got %+v", blocked)
	}
}
