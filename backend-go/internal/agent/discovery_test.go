package agent

import (
	"sync"
	"testing"
)

func TestCollectorCoreDeltasAndResetSafety(t *testing.T) {
	c := NewCollector()

	stat1 := `cpu  100 0 50 800 50 0 0 0 0 0
cpu0 100 0 50 800 50 0 0 0 0 0
`
	stat2 := `cpu  150 0 75 900 75 0 0 0 0 0
cpu0 150 0 75 900 75 0 0 0 0 0
`
	statReset := `cpu  10 0 5 100 0 0 0 0 0 0
cpu0 10 0 5 100 0 0 0 0 0 0
`

	c.mu.Lock()
	_, ok := c.updateCPUFromProcStatLocked(stat1)
	c.mu.Unlock()
	if ok {
		t.Fatal("expected first sample to initialize baseline without delta")
	}
	first := c.CoreStats()
	if len(first) != 1 || first[0].Total != 0 || first[0].BusyPct != 0 {
		t.Fatalf("expected zeroed initial core delta, got %+v", first)
	}

	c.mu.Lock()
	pct, ok := c.updateCPUFromProcStatLocked(stat2)
	c.mu.Unlock()
	if !ok || pct != 37.5 {
		t.Fatalf("expected aggregate cpuPct=37.5 ok=true, got pct=%v ok=%v", pct, ok)
	}
	second := c.CoreStats()
	if len(second) != 1 || second[0].BusyPct != 37.5 || second[0].UserPct != 25.0 || second[0].SystemPct != 12.5 || second[0].IOwaitPct != 12.5 {
		t.Fatalf("unexpected second core delta: %+v", second)
	}

	c.mu.Lock()
	_, ok = c.updateCPUFromProcStatLocked(statReset)
	c.mu.Unlock()
	if ok {
		t.Fatal("expected counter reset to suppress delta calculation")
	}
	afterReset := c.CoreStats()
	if len(afterReset) != 1 || afterReset[0].Total != 0 || afterReset[0].BusyPct != 0 {
		t.Fatalf("expected zeroed core delta after reset, got %+v", afterReset)
	}

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		for range 50 {
			c.mu.Lock()
			_, _ = c.updateCPUFromProcStatLocked(stat2)
			c.mu.Unlock()
		}
	}()
	go func() {
		defer wg.Done()
		for range 50 {
			_ = c.CoreStats()
		}
	}()
	wg.Wait()
}

func TestProbeSubsystemsTiers(t *testing.T) {
	subs := probeSubsystems("2026-01-01T00:00:00Z")
	if len(subs) != 26 {
		t.Fatalf("expected 26 subsystem probes, got %d", len(subs))
	}

	validTiers := map[string]bool{
		TierCore:        true,
		TierCluster:     true,
		TierHardware:    true,
		TierOptional:    true,
		TierIntegration: true,
	}
	wantTier := map[string]string{
		"kvm":        TierCore,
		"qemu":       TierCore,
		"libvirt":    TierCore,
		"ovmf":       TierCore,
		"zfs":        TierCore,
		"lvm":        TierCore,
		"postgresql": TierCore,
		"zstd":       TierCore,
		"nftables":   TierCore,
		"apt":        TierCore,
		"corosync":   TierCluster,
		"ipmi":       TierHardware,
		"etcd":       TierCluster,
		"ceph":       TierCluster,
		"ceph_cli":   TierCluster,
		"swtpm":      TierOptional,
		"tpm":        TierHardware,
		"uefi":       TierHardware,
		"iommu":      TierHardware,
		"docker":     TierOptional,
		"podman":     TierOptional,
		"vagrant":    TierOptional,
		"kubernetes": TierOptional,
		"vma":        TierIntegration,
		"govc":       TierIntegration,
		"virt_v2v":   TierIntegration,
	}

	seen := make(map[string]bool, len(subs))
	for _, s := range subs {
		if s.ID == "" {
			t.Fatal("subsystem probe has empty ID")
		}
		if seen[s.ID] {
			t.Fatalf("duplicate subsystem probe ID %q", s.ID)
		}
		seen[s.ID] = true
		if !validTiers[s.Tier] {
			t.Fatalf("subsystem %q has invalid tier %q", s.ID, s.Tier)
		}
		if want, ok := wantTier[s.ID]; ok && s.Tier != want {
			t.Fatalf("subsystem %q tier = %q, want %q", s.ID, s.Tier, want)
		}
		if s.ID == "vma" && !s.Available {
			t.Fatalf("expected vma probe to report built-in Go decoder available, got %+v", s)
		}
	}
}
