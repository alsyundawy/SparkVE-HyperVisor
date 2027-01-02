package vagrant

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/sparkve/sparkved/internal/opsanalytics"
)

func TestCollectAndAnalyzeAvailableAndPathScrubbing(t *testing.T) {
	fixedNow := time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC)
	sample := `id       name      provider   state    directory
--------------------------------------------------------------------
a1b2c3d  web       libvirt    running  /var/lib/vagrant/secret-tenant/web
e4f5a6b  db        libvirt    saved    /home/alice/projects/db
9988776  oldbox    virtualbox aborted  /var/lib/vagrant/oldbox (does not exist)
1234567  staging   libvirt    poweroff C:\Users\alice\vagrant\staging
The above shows information about all known Vagrant environments.`

	c := NewCollector(Sources{
		Now: func() time.Time { return fixedNow },
		Probe: func(_ context.Context) (string, error) {
			return sample, nil
		},
		Extras: func(_ context.Context) (InventoryExtras, bool, error) {
			return InventoryExtras{
				TotalBoxes:       5,
				StaleBoxes:       3,
				OrphanVMs:        1,
				ReclaimableBytes: 12 * 1024 * 1024 * 1024,
				HasReclaimable:   true,
			}, true, nil
		},
	})

	snap, err := c.Collect(context.Background(), opsanalytics.CollectRequest{Domain: opsanalytics.DomainVagrant})
	if err != nil {
		t.Fatalf("Collect error = %v", err)
	}
	if snap.Availability != opsanalytics.AvailabilityAvailable {
		t.Fatalf("Availability = %s, want available (reason=%s)", snap.Availability, snap.Reason)
	}
	blob, err := json.Marshal(snap)
	if err != nil {
		t.Fatalf("marshal snapshot: %v", err)
	}
	for _, leak := range []string{"/var/lib/vagrant", "/home/alice", "secret-tenant", `C:\Users\alice`} {
		if strings.Contains(string(blob), leak) {
			t.Fatalf("host path leaked in snapshot JSON: %q", leak)
		}
	}

	got := metricMap(snap)
	if got["vagrant_envs_total"] != 4 || got["vagrant_envs_active"] != 1 || got["vagrant_envs_saved"] != 1 || got["vagrant_envs_poweroff"] != 1 || got["vagrant_envs_orphan"] != 1 {
		t.Fatalf("unexpected counts: %v", got)
	}
	if math.Abs(got["vagrant_reclaimable_gib"]-12.0) > 0.01 {
		t.Fatalf("vagrant_reclaimable_gib = %v, want 12.0", got["vagrant_reclaimable_gib"])
	}

	rep, err := c.Analyze(snap)
	if err != nil {
		t.Fatalf("Analyze error = %v", err)
	}
	codes := findingCodes(rep)
	for _, want := range []string{
		"VAGRANT_ORPHAN_ENVS",
		"VAGRANT_STALE_BOXES",
		"VAGRANT_RECLAIMABLE_HIGH",
		"VAGRANT_SAVED_ENVS",
	} {
		if !codes[want] {
			t.Errorf("missing expected finding code %s (got %v)", want, codes)
		}
	}
}

func TestCollectDegradedWithNullReclaimable(t *testing.T) {
	c := NewCollector(Sources{
		Probe: func(_ context.Context) (string, error) {
			return "a1b2c3d web libvirt running /var/lib/vagrant/web\ngarbage unparseable line", nil
		},
		Extras: func(_ context.Context) (InventoryExtras, bool, error) {
			return InventoryExtras{}, false, errors.New("box list timed out at /var/lib/vagrant")
		},
	})
	snap, err := c.Collect(context.Background(), opsanalytics.CollectRequest{Domain: opsanalytics.DomainVagrant})
	if err != nil {
		t.Fatalf("Collect error = %v", err)
	}
	if snap.Availability != opsanalytics.AvailabilityDegraded {
		t.Fatalf("Availability = %s, want degraded", snap.Availability)
	}
	if strings.Contains(snap.Reason, "/var/lib/vagrant") {
		t.Fatalf("path leaked in Reason: %q", snap.Reason)
	}
	foundNull := false
	for _, pt := range snap.Series {
		if pt.Metric == "vagrant_reclaimable_gib" && pt.Value == nil {
			foundNull = true
		}
	}
	if !foundNull {
		t.Fatalf("expected vagrant_reclaimable_gib with nil value when unavailable")
	}
}

func TestCollectUnavailableFailClosed(t *testing.T) {
	c := NewCollector(Sources{
		Probe: func(_ context.Context) (string, error) {
			return "", errors.New("NOT_CONFIGURED: /var/lib/vagrant missing")
		},
	})
	snap, err := c.Collect(context.Background(), opsanalytics.CollectRequest{Domain: opsanalytics.DomainVagrant})
	if err != nil {
		t.Fatalf("Collect error = %v", err)
	}
	if snap.Availability != opsanalytics.AvailabilityUnavailable || len(snap.Series) != 0 {
		t.Fatalf("want unavailable empty snapshot, got %s len=%d", snap.Availability, len(snap.Series))
	}
	if strings.Contains(snap.Reason, "/var/lib/vagrant") {
		t.Fatalf("path leaked in unavailable reason: %q", snap.Reason)
	}
}

func metricMap(snap opsanalytics.TelemetrySnapshot) map[string]float64 {
	out := make(map[string]float64, len(snap.Series))
	for _, pt := range snap.Series {
		if pt.Value != nil {
			out[pt.Metric] = *pt.Value
		}
	}
	return out
}

func findingCodes(rep opsanalytics.AnalyticsReport) map[string]bool {
	out := make(map[string]bool, len(rep.Findings))
	for _, f := range rep.Findings {
		out[f.Code] = true
	}
	return out
}
