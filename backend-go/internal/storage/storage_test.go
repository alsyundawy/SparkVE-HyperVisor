package storage

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

type stubProber struct {
	res ProbeResult
}

func (s stubProber) Probe(_ context.Context, _ PoolConfig) ProbeResult {
	return s.res
}

func TestValidatePoolConfigAllBackends(t *testing.T) {
	valid := []PoolConfig{
		{Name: "local-dir", Type: "Local", Path: "/var/lib/vz", ContentTypes: []string{"images", "iso", "backup", "snippets"}, Shared: false, TotalGB: 500},
		{Name: "zfs-tank", Type: "ZFS", PoolName: "tank", ContentTypes: []string{"images", "rootdir"}, Shared: false, TotalGB: 2048},
		{Name: "ceph-prod", Type: "Ceph-RBD", PoolName: "rbd-prod", Monitors: "10.0.0.1:6789,10.0.0.2:6789", SecretRef: "vault:secret/ceph", ContentTypes: []string{"images", "rootdir"}, Shared: true, TotalGB: 10240},
		{Name: "nfs-share", Type: "NFS", Endpoint: "10.0.0.5:/exports/vms", ContentTypes: []string{"images", "iso", "backup"}, Shared: true},
		{Name: "iscsi-san", Type: "iSCSI", Endpoint: "iqn.2027-01.com.sparkve:san01", ContentTypes: []string{"images"}, Shared: true},
		{Name: "cifs-alias", Type: "CIFS", Endpoint: "//10.0.0.8/backups", SecretRef: "env:CIFS_PASS", ContentTypes: []string{"backup", "iso"}, Shared: true},
		{Name: "smb-alias", Type: "SMB", Endpoint: "smb://10.0.0.8/isos", ContentTypes: []string{"iso", "vztmpl"}, Shared: true},
		{Name: "cifs-smb", Type: "CIFS/SMB", Endpoint: "cifs://10.0.0.8/shared", ContentTypes: []string{"snippets"}, Shared: true},
		{Name: "btrfs-local", Type: "Btrfs", Path: "/mnt/btrfs", ContentTypes: []string{"images", "rootdir", "backup"}, Shared: false},
		{Name: "s3-archive", Type: "S3", Endpoint: "https://s3.internal.example", Bucket: "sparkve-backups-01", SecretRef: "env:S3_KEY", ContentTypes: []string{"backup", "snippets"}, Shared: true, PrunePolicy: PrunePolicy{KeepDaily: 7, KeepWeekly: 4}, MaxProtectedBackups: 10},
		{Name: "pbs-offsite", Type: "PBS", Endpoint: "https://pbs.internal.example:8007", Datastore: "prod-ds", SecretRef: "vault:secret/pbs", ContentTypes: []string{"backup"}, Shared: true, NodeScope: []string{"node1", "node2"}},
	}
	for _, cfg := range valid {
		if err := ValidatePoolConfig(cfg); err != nil {
			t.Fatalf("expected valid pool %s (%s), got %v", cfg.Name, cfg.Type, err)
		}
	}
}

func TestValidatePoolConfigRejections(t *testing.T) {
	bad := []struct {
		name string
		cfg  PoolConfig
		want string
	}{
		{"unknown backend", PoolConfig{Name: "p1", Type: "Gluster", ContentTypes: []string{"images"}, Shared: true}, "unsupported"},
		{"local marked shared", PoolConfig{Name: "p1", Type: "Local", Path: "/var/lib/vz", ContentTypes: []string{"images"}, Shared: true}, "cannot be marked shared"},
		{"ceph not shared", PoolConfig{Name: "p1", Type: "Ceph-RBD", ContentTypes: []string{"images"}, Shared: false}, "shared=true"},
		{"pbs non-backup content", PoolConfig{Name: "p1", Type: "PBS", Endpoint: "https://pbs.test", Datastore: "ds1", ContentTypes: []string{"images"}, Shared: true}, "not supported"},
		{"iscsi backup content", PoolConfig{Name: "p1", Type: "iSCSI", Endpoint: "iqn.2027-01.com.test:lun1", ContentTypes: []string{"backup"}, Shared: true}, "not supported"},
		{"s3 http rejected", PoolConfig{Name: "p1", Type: "S3", Endpoint: "http://s3.test", Bucket: "bucket01", ContentTypes: []string{"backup"}, Shared: true}, "https://"},
		{"s3 embedded creds", PoolConfig{Name: "p1", Type: "S3", Endpoint: "https://ak:sk@s3.test", Bucket: "bucket01", ContentTypes: []string{"backup"}, Shared: true}, "embedded credentials"},
		{"plaintext secretRef", PoolConfig{Name: "p1", Type: "NFS", Endpoint: "10.0.0.1:/exp", SecretRef: "hunter2", ContentTypes: []string{"backup"}, Shared: true}, "secretRef"},
		{"relative path", PoolConfig{Name: "p1", Type: "Local", Path: "var/lib/vz", ContentTypes: []string{"iso"}}, "absolute"},
		{"duplicate content", PoolConfig{Name: "p1", Type: "Local", Path: "/var/lib/vz", ContentTypes: []string{"iso", "iso"}}, "duplicate"},
		{"invalid nodeScope", PoolConfig{Name: "p1", Type: "Local", Path: "/var/lib/vz", ContentTypes: []string{"iso"}, NodeScope: []string{"../node1"}}, "nodeScope"},
		{"negative prune", PoolConfig{Name: "p1", Type: "Local", Path: "/var/lib/vz", ContentTypes: []string{"backup"}, PrunePolicy: PrunePolicy{KeepDaily: -1}}, "keepDaily"},
		{"excessive protected", PoolConfig{Name: "p1", Type: "Local", Path: "/var/lib/vz", ContentTypes: []string{"backup"}, MaxProtectedBackups: 1001}, "maxProtectedBackups"},
	}
	for _, tc := range bad {
		err := ValidatePoolConfig(tc.cfg)
		if !errors.Is(err, ErrInvalidPoolConfig) || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("%s: expected error containing %q, got %v", tc.name, tc.want, err)
		}
	}
}

func TestPoolClassesAndNonDestructiveProbe(t *testing.T) {
	if spec, ok := LookupBackend("SMB"); !ok || spec.Type != "CIFS/SMB" || spec.Class != ClassFile {
		t.Fatalf("unexpected SMB lookup: %+v %v", spec, ok)
	}
	if spec, ok := LookupBackend("ZFS"); !ok || spec.Class != ClassHybrid || !spec.SupportsSnapshots {
		t.Fatalf("unexpected ZFS lookup: %+v %v", spec, ok)
	}
	if spec, ok := LookupBackend("Ceph-RBD"); !ok || spec.Class != ClassBlock {
		t.Fatalf("unexpected Ceph-RBD lookup: %+v %v", spec, ok)
	}
	if len(SupportedBackends()) != 9 || len(ContentAllowlist()) != 6 {
		t.Fatalf("unexpected registry counts: backends=%d contents=%d", len(SupportedBackends()), len(ContentAllowlist()))
	}

	cfg := PoolConfig{Name: "zfs-0", Type: "ZFS", PoolName: "rpool", ContentTypes: []string{"images"}, Shared: false}
	unavail, err := ValidateAndProbe(context.Background(), cfg, nil)
	if err != nil || unavail.Status != ProbeUnavailable || !unavail.NonDestructive {
		t.Fatalf("unexpected nil-prober result: %+v err=%v", unavail, err)
	}
	verified, err := ValidateAndProbe(context.Background(), cfg, stubProber{
		res: ProbeResult{Status: ProbeVerified, NonDestructive: false, Message: "ok", CheckedAt: time.Now().UTC()},
	})
	if err != nil || verified.Status != ProbeVerified || !verified.NonDestructive {
		t.Fatalf("expected NonDestructive forced true: %+v err=%v", verified, err)
	}
	if legacy := NormalizeLegacyContent("Disks, ISOs, Backups"); len(legacy) != 3 || legacy[0] != ContentImages || legacy[1] != ContentISO || legacy[2] != ContentBackup {
		t.Fatalf("unexpected legacy normalization: %+v", legacy)
	}
}
