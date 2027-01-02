package agent

import (
	"context"
	"errors"
	"math"
	"os/exec"
	"testing"
	"time"
)

func TestParseChronyTrackingValidAndUnsynced(t *testing.T) {
	syncedLine := "C0A80101,time.example.internal,3,1735768800.123456789,-0.000012345,0.000004321,0.000054321,-12.345,0.001,0.123,0.012345678,0.001234567,64.2,Normal"
	got, err := ParseChronyTracking(syncedLine)
	if err != nil {
		t.Fatalf("unexpected parse error: %v", err)
	}
	if !got.Available || !got.Synchronized {
		t.Fatalf("expected available & synchronized, got %+v", got)
	}
	if got.Stratum != 3 || got.ReferenceID != "C0A80101" || got.ReferenceName != "time.example.internal" {
		t.Fatalf("unexpected identity fields: %+v", got)
	}
	if math.Abs(got.SystemTimeSec-(-0.000012345)) > 1e-12 {
		t.Fatalf("unexpected systemTimeSec: %v", got.SystemTimeSec)
	}
	if math.Abs(got.OffsetMs-(-0.012345)) > 1e-9 {
		t.Fatalf("unexpected offsetMs: %v", got.OffsetMs)
	}
	if math.Abs(got.SkewPPM-0.123) > 1e-9 || got.LeapStatus != "Normal" {
		t.Fatalf("unexpected skew/leap fields: %+v", got)
	}

	unsyncedLine := "00000000,,0,0.000000000,0.000000000,0.000000000,0.000000000,0.000,0.000,0.000,0.000000000,0.000000000,0.0,Not synchronised"
	unsynced, err := ParseChronyTracking(unsyncedLine)
	if err != nil {
		t.Fatalf("unexpected error on unsynced line: %v", err)
	}
	if !unsynced.Available || unsynced.Synchronized {
		t.Fatalf("expected available=true synchronized=false, got %+v", unsynced)
	}
}

func TestParseChronyTrackingRejectsMalformedInput(t *testing.T) {
	cases := []struct {
		name  string
		input string
	}{
		{"empty", "   \n  "},
		{"too few fields", "C0A80101,ntp,3,0"},
		{"bad stratum", "C0A80101,ntp,99,0,0,0,0,0,0,0,0,0,0,Normal"},
		{"NaN float", "C0A80101,ntp,2,0,NaN,0,0,0,0,0,0,0,0,Normal"},
		{"Inf float", "C0A80101,ntp,2,0,0,0,0,0,0,Inf,0,0,0,Normal"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := ParseChronyTracking(tc.input); err == nil {
				t.Fatalf("expected error for %s input %q", tc.name, tc.input)
			}
		})
	}
}

func TestProbeChronyTrackingFailsClosed(t *testing.T) {
	got := probeChronyTrackingWith(context.Background(), func(_ context.Context, _ time.Duration, bin string, args ...string) (string, error) {
		if bin != "chronyc" || len(args) != 2 || args[0] != "-c" || args[1] != "tracking" {
			t.Fatalf("unexpected command invocation: %s %v", bin, args)
		}
		return "", errors.New("exit status 1")
	})
	if got.Available || got.Synchronized || got.Reason == "" {
		t.Fatalf("expected fail-closed result, got %+v", got)
	}

	malformed := probeChronyTrackingWith(context.Background(), func(_ context.Context, _ time.Duration, _ string, _ ...string) (string, error) {
		return "bad,csv", nil
	})
	if malformed.Available {
		t.Fatalf("expected fail-closed on malformed output, got %+v", malformed)
	}
}

func TestParseCorosyncCfgtoolKnetAndLegacy(t *testing.T) {
	sample := `Local node ID 1, transport knet
LINK ID 0 udp
	addr	= 10.200.0.101
	status:
		nodeid:          1:	localhost
		nodeid:          2:	connected (rtt: 0.42 ms, loss: 0.0%)
		nodeid:          3:	connected (rtt: 0.88 ms, loss: 0.5%)
LINK ID 1 udp
	addr	= 10.5.89.101
	status:
		nodeid:          1:	localhost
		nodeid:          2:	disconnected
		nodeid:          3:	connected
`
	links := ParseCorosyncCfgtool(sample)
	if len(links) != 2 {
		t.Fatalf("expected 2 links, got %d: %+v", len(links), links)
	}

	l0 := links[0]
	if l0.LinkID != 0 || l0.Transport != "udp" || l0.LocalNodeID != 1 || l0.Address != "10.200.0.101" {
		t.Fatalf("unexpected link 0 metadata: %+v", l0)
	}
	if !l0.Healthy || l0.State != "connected" || len(l0.Peers) != 3 {
		t.Fatalf("unexpected link 0 state: %+v", l0)
	}
	if l0.RTTMs == nil || math.Abs(*l0.RTTMs-0.88) > 1e-9 {
		t.Fatalf("expected max peer RTT 0.88ms, got %v", l0.RTTMs)
	}
	if l0.LossPct == nil || math.Abs(*l0.LossPct-0.5) > 1e-9 {
		t.Fatalf("expected max peer loss 0.5%%, got %v", l0.LossPct)
	}

	l1 := links[1]
	if l1.Healthy || l1.State != "degraded" || l1.RTTMs != nil || l1.LossPct != nil {
		t.Fatalf("expected degraded link 1 with nil RTT/loss, got %+v", l1)
	}

	legacy := `RING ID 0
	id	= 10.200.0.101
	status	= ring 0 active with no faults
`
	legacyLinks := ParseCorosyncCfgtool(legacy)
	if len(legacyLinks) != 1 || !legacyLinks[0].Healthy || legacyLinks[0].Address != "10.200.0.101" {
		t.Fatalf("unexpected legacy ring parse: %+v", legacyLinks)
	}

	if empty := ParseCorosyncCfgtool("corosync not running"); len(empty) != 0 {
		t.Fatalf("expected empty slice on non-link output, got %+v", empty)
	}
}

func TestProbeKnetLinksFallbackAndFailClosed(t *testing.T) {
	calls := make([]string, 0, 2)
	links, err := probeKnetLinksWith(context.Background(), func(_ context.Context, _ time.Duration, bin string, args ...string) (string, error) {
		calls = append(calls, bin)
		if len(args) != 1 || args[0] != "-s" {
			t.Fatalf("unexpected args: %v", args)
		}
		if bin == "corosync-cfgtool" {
			return "", exec.ErrNotFound
		}
		return "Local node ID 1, transport knet\nLINK ID 0 udp\n\taddr = 10.200.0.101\n\tstatus:\n\t\tnodeid: 1: localhost\n\t\tnodeid: 2: connected\n", nil
	})
	if err != nil {
		t.Fatalf("expected fallback to succeed, got error: %v", err)
	}
	if len(calls) != 2 || calls[1] != "/usr/sbin/corosync-cfgtool" {
		t.Fatalf("expected fallback binary call, got %v", calls)
	}
	if len(links) != 1 || !links[0].Healthy {
		t.Fatalf("unexpected fallback links: %+v", links)
	}

	failed, err := probeKnetLinksWith(context.Background(), func(_ context.Context, _ time.Duration, _ string, _ ...string) (string, error) {
		return "", errors.New("permission denied")
	})
	if err == nil || len(failed) != 0 {
		t.Fatalf("expected fail-closed error and empty links, got links=%+v err=%v", failed, err)
	}
}

func TestParseEtcdMetricsSubsetAndHistogramP99(t *testing.T) {
	prom := `# HELP etcd_mvcc_db_total_size_in_bytes Total size of the underlying database physically allocated in bytes.
# TYPE etcd_mvcc_db_total_size_in_bytes gauge
etcd_mvcc_db_total_size_in_bytes 1.048576e+06
etcd_mvcc_db_total_size_in_use_in_bytes 524288
# HELP etcd_server_quota_backend_bytes Current backend storage quota size in bytes.
# TYPE etcd_server_quota_backend_bytes gauge
etcd_server_quota_backend_bytes 2.147483648e+09
# TYPE etcd_disk_wal_fsync_duration_seconds histogram
etcd_disk_wal_fsync_duration_seconds_bucket{le="0.001"} 50
etcd_disk_wal_fsync_duration_seconds_bucket{le="0.004"} 95
etcd_disk_wal_fsync_duration_seconds_bucket{le="0.008"} 100
etcd_disk_wal_fsync_duration_seconds_bucket{le="+Inf"} 100
etcd_disk_wal_fsync_duration_seconds_sum 0.25
etcd_disk_wal_fsync_duration_seconds_count 100
# TYPE etcd_server_leader_changes_seen_total counter
etcd_server_leader_changes_seen_total 4
# TYPE etcd_server_has_leader gauge
etcd_server_has_leader 1
`
	got := ParseEtcdMetrics(prom)
	if got.DBTotalSizeBytes != 1048576 || got.DBSizeInUseBytes != 524288 {
		t.Fatalf("unexpected DB sizes: %+v", got)
	}
	if got.QuotaBackendBytes != 2147483648 {
		t.Fatalf("unexpected quota: %d", got.QuotaBackendBytes)
	}
	if got.DBQuotaRatio == nil || math.Abs(*got.DBQuotaRatio-(1048576.0/2147483648.0)) > 1e-12 {
		t.Fatalf("unexpected quota ratio: %v", got.DBQuotaRatio)
	}
	// p99 rank = 99 between (0.004, 95) and (0.008, 100) => 0.004 + 0.004*(4/5) = 0.0072
	if got.WALFsyncP99Sec == nil || math.Abs(*got.WALFsyncP99Sec-0.0072) > 1e-9 {
		t.Fatalf("expected WAL fsync p99=0.0072, got %v", got.WALFsyncP99Sec)
	}
	if got.WALFsyncCount != 100 || math.Abs(got.WALFsyncSumSec-0.25) > 1e-9 {
		t.Fatalf("unexpected WAL fsync summary: %+v", got)
	}
	if got.LeaderChangesTotal != 4 || got.HasLeader == nil || !*got.HasLeader {
		t.Fatalf("unexpected leader metrics: %+v", got)
	}

	// Empty exposition must leave optional pointers nil (zero fabrication).
	empty := ParseEtcdMetrics("# empty\netcd_server_has_leader 0\n")
	if empty.HasLeader == nil || *empty.HasLeader {
		t.Fatalf("expected explicit HasLeader=false, got %+v", empty.HasLeader)
	}
	if empty.WALFsyncP99Sec != nil || empty.DBQuotaRatio != nil {
		t.Fatalf("expected nil p99 and quota ratio on empty metrics, got %+v", empty)
	}

	// Quoted label with comma/brace must not break bucket parsing.
	quoted := `etcd_disk_wal_fsync_duration_seconds_bucket{note="a,b}c",le="0.002"} 10
etcd_disk_wal_fsync_duration_seconds_bucket{note="a,b}c",le="+Inf"} 10
etcd_disk_wal_fsync_duration_seconds_count 10
`
	qSample := ParseEtcdMetrics(quoted)
	if qSample.WALFsyncP99Sec == nil || math.Abs(*qSample.WALFsyncP99Sec-0.00198) > 1e-9 {
		t.Fatalf("expected quoted label p99=0.00198, got %v", qSample.WALFsyncP99Sec)
	}
}
