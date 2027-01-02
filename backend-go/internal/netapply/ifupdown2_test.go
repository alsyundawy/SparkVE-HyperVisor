package netapply

import (
	"slices"
	"testing"
)

func TestBuildIfreloadCheckArgs(t *testing.T) {
	got := BuildIfreloadCheckArgs()
	want := []string{"ifreload", "-s"}
	if !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestBuildDeadManRollbackArgs(t *testing.T) {
	got, err := BuildDeadManRollbackArgs("/var/lib/sparkve/netapply-backups/interfaces-abc.bak", 0)
	if err != nil {
		t.Fatalf("BuildDeadManRollbackArgs default timeout failed: %v", err)
	}
	want := []string{
		"systemd-run",
		"--unit=sparkve-netapply-rollback",
		"--on-active=30s",
		"--collect",
		"--property=ExecStartPost=/usr/sbin/ifreload -a",
		"--",
		"/usr/bin/cp",
		"--preserve=mode,ownership,timestamps",
		"--",
		"/var/lib/sparkve/netapply-backups/interfaces-abc.bak",
		"/etc/network/interfaces",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}

	custom, err := BuildDeadManRollbackArgs("/var/lib/sparkve/netapply-backups/interfaces-abc.bak", 45)
	if err != nil || !slices.Contains(custom, "--on-active=45s") {
		t.Fatalf("expected custom 45s timer, got %v err=%v", custom, err)
	}

	cancel := BuildDeadManRollbackCancelArgs()
	if !slices.Equal(cancel, []string{"systemctl", "stop", "sparkve-netapply-rollback.timer"}) {
		t.Fatalf("unexpected cancel argv: %v", cancel)
	}

	for _, tc := range []struct {
		name string
		path string
		sec  int
	}{
		{"empty path", "", 30},
		{"relative path", "bak/interfaces.bak", 30},
		{"traversal", "/var/lib/../etc/interfaces.bak", 30},
		{"inside interfaces.d", "/etc/network/interfaces.d/backup.bak", 30},
		{"newline", "/var/lib/a\nb.bak", 30},
		{"root dir", "/", 30},
		{"too short", "/var/lib/sparkve/netapply-backups/a.bak", 2},
		{"too long", "/var/lib/sparkve/netapply-backups/a.bak", 999},
		{"negative", "/var/lib/sparkve/netapply-backups/a.bak", -5},
	} {
		if _, err := BuildDeadManRollbackArgs(tc.path, tc.sec); err == nil {
			t.Errorf("expected error for %s", tc.name)
		}
	}
}
