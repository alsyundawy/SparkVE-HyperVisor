// Package analytics provides capacity forecasting, contention, CRS, rightsizing, root-cause, and showback analysis.
package analytics

import (
	"math"
	"sort"
)

// Rightsizing classification values.
const (
	ClassRightSized       = "right_sized"
	ClassOverProvisioned  = "over_provisioned"
	ClassUnderProvisioned = "under_provisioned"
	ClassIdleZombie       = "idle_zombie"
	ClassInsufficientData = "insufficient_data"

	DefaultMinRightsizingSamples = 24
	DefaultIdleMinDurationHours  = 168.0 // 7 days
)

// RightsizingConfig defines deterministic thresholds for VM/CT rightsizing classification.
type RightsizingConfig struct {
	MinSamples           int     `json:"minSamples,omitempty"`
	IdleMinDurationHours float64 `json:"idleMinDurationHours,omitempty"`
	IdleCPUP95Max        float64 `json:"idleCpuP95Max,omitempty"`
	IdleNetKBpsP95Max    float64 `json:"idleNetKbpsP95Max,omitempty"`
	IdleDiskKBpsP95Max   float64 `json:"idleDiskKbpsP95Max,omitempty"`
	OverCPUP95Max        float64 `json:"overCpuP95Max,omitempty"`
	OverMemP95Max        float64 `json:"overMemP95Max,omitempty"`
	UnderCPUP95Min       float64 `json:"underCpuP95Min,omitempty"`
	UnderMemP95Min       float64 `json:"underMemP95Min,omitempty"`
	UnderPSIIOFullMin    float64 `json:"underPsiIoFullMin,omitempty"`
	UnderPSICPUSomeMin   float64 `json:"underPsiCpuSomeMin,omitempty"`
}

// GuestUsageProfile holds rollup-derived p95 usage statistics for one VM or container.
type GuestUsageProfile struct {
	ID               string  `json:"id"`
	Name             string  `json:"name"`
	Kind             string  `json:"kind"`
	NodeID           string  `json:"nodeId"`
	Running          bool    `json:"running"`
	AllocatedVCPUs   int     `json:"allocatedVcpus"`
	AllocatedMemGiB  float64 `json:"allocatedMemGib"`
	AllocatedDiskGiB float64 `json:"allocatedDiskGib"`
	SampleCount      int     `json:"sampleCount"`
	ObservedHours    float64 `json:"observedHours"`
	CPUP95Pct        float64 `json:"cpuP95Pct"`
	MemP95Pct        float64 `json:"memP95Pct"`
	NetKBpsP95       float64 `json:"netKbpsP95"`
	DiskKBpsP95      float64 `json:"diskKbpsP95"`
	PSICPUSomePct    float64 `json:"psiCpuSomePct"`
	PSIIOFullPct     float64 `json:"psiIoFullPct"`
}

// RightsizingDecision records the classification and reclaimable resources for one guest.
type RightsizingDecision struct {
	ID                 string  `json:"id"`
	Name               string  `json:"name"`
	Kind               string  `json:"kind"`
	NodeID             string  `json:"nodeId"`
	Classification     string  `json:"classification"`
	Reason             string  `json:"reason"`
	RecommendedVCPUs   int     `json:"recommendedVcpus"`
	RecommendedMemGiB  float64 `json:"recommendedMemGib"`
	ReclaimableVCPUs   int     `json:"reclaimableVcpus"`
	ReclaimableMemGiB  float64 `json:"reclaimableMemGib"`
	ReclaimableDiskGiB float64 `json:"reclaimableDiskGib"`
}

// RightsizingSummary aggregates guest decisions and total reclaimable capacity.
type RightsizingSummary struct {
	Items              []RightsizingDecision `json:"items"`
	Counts             map[string]int        `json:"counts"`
	ReclaimableVCPUs   int                   `json:"reclaimableVcpus"`
	ReclaimableMemGiB  float64               `json:"reclaimableMemGib"`
	ReclaimableDiskGiB float64               `json:"reclaimableDiskGib"`
}

func resolveRightsizingConfig(cfg RightsizingConfig) RightsizingConfig {
	if cfg.MinSamples <= 0 {
		cfg.MinSamples = DefaultMinRightsizingSamples
	}
	if !isFinite(cfg.IdleMinDurationHours) || cfg.IdleMinDurationHours <= 0 {
		cfg.IdleMinDurationHours = DefaultIdleMinDurationHours
	}
	if !isFinite(cfg.IdleCPUP95Max) || cfg.IdleCPUP95Max <= 0 {
		cfg.IdleCPUP95Max = 1.0
	}
	if !isFinite(cfg.IdleNetKBpsP95Max) || cfg.IdleNetKBpsP95Max <= 0 {
		cfg.IdleNetKBpsP95Max = 5.0
	}
	if !isFinite(cfg.IdleDiskKBpsP95Max) || cfg.IdleDiskKBpsP95Max <= 0 {
		cfg.IdleDiskKBpsP95Max = 5.0
	}
	if !isFinite(cfg.OverCPUP95Max) || cfg.OverCPUP95Max <= 0 {
		cfg.OverCPUP95Max = 15.0
	}
	if !isFinite(cfg.OverMemP95Max) || cfg.OverMemP95Max <= 0 {
		cfg.OverMemP95Max = 35.0
	}
	if !isFinite(cfg.UnderCPUP95Min) || cfg.UnderCPUP95Min <= 0 {
		cfg.UnderCPUP95Min = 85.0
	}
	if !isFinite(cfg.UnderMemP95Min) || cfg.UnderMemP95Min <= 0 {
		cfg.UnderMemP95Min = 90.0
	}
	if !isFinite(cfg.UnderPSIIOFullMin) || cfg.UnderPSIIOFullMin <= 0 {
		cfg.UnderPSIIOFullMin = 10.0
	}
	if !isFinite(cfg.UnderPSICPUSomeMin) || cfg.UnderPSICPUSomeMin <= 0 {
		cfg.UnderPSICPUSomeMin = 20.0
	}
	return cfg
}

func round2(v float64) float64 {
	return math.Round(v*100) / 100
}

// ClassifyRightsizing categorizes each guest into right_sized, over_provisioned,
// under_provisioned, idle_zombie, or insufficient_data and totals reclaimable capacity.
func ClassifyRightsizing(profiles []GuestUsageProfile, cfg RightsizingConfig) RightsizingSummary {
	c := resolveRightsizingConfig(cfg)
	summary := RightsizingSummary{
		Items: make([]RightsizingDecision, 0, len(profiles)),
		Counts: map[string]int{
			ClassRightSized:       0,
			ClassOverProvisioned:  0,
			ClassUnderProvisioned: 0,
			ClassIdleZombie:       0,
			ClassInsufficientData: 0,
		},
	}

	sorted := make([]GuestUsageProfile, len(profiles))
	copy(sorted, profiles)
	sort.Slice(sorted, func(i, j int) bool {
		return sorted[i].ID < sorted[j].ID
	})

	for _, p := range sorted {
		allocCPU := p.AllocatedVCPUs
		if allocCPU < 0 {
			allocCPU = 0
		}
		allocMem := finiteNonNeg(p.AllocatedMemGiB)
		allocDisk := finiteNonNeg(p.AllocatedDiskGiB)

		dec := RightsizingDecision{
			ID:                p.ID,
			Name:              p.Name,
			Kind:              p.Kind,
			NodeID:            p.NodeID,
			RecommendedVCPUs:  allocCPU,
			RecommendedMemGiB: allocMem,
		}

		if !p.Running {
			dec.Classification = ClassInsufficientData
			dec.Reason = "guest_not_running"
		} else if p.SampleCount < c.MinSamples ||
			!isFinite(p.ObservedHours) || p.ObservedHours <= 0 ||
			!isFinite(p.CPUP95Pct) || !isFinite(p.MemP95Pct) ||
			!isFinite(p.NetKBpsP95) || !isFinite(p.DiskKBpsP95) ||
			!isFinite(p.PSICPUSomePct) || !isFinite(p.PSIIOFullPct) {
			dec.Classification = ClassInsufficientData
			dec.Reason = "insufficient_or_invalid_samples"
		} else if p.ObservedHours >= c.IdleMinDurationHours &&
			p.CPUP95Pct < c.IdleCPUP95Max &&
			p.NetKBpsP95 < c.IdleNetKBpsP95Max &&
			p.DiskKBpsP95 < c.IdleDiskKBpsP95Max {
			dec.Classification = ClassIdleZombie
			dec.Reason = "near_zero_cpu_network_disk_over_7d"
			dec.RecommendedVCPUs = 0
			dec.RecommendedMemGiB = 0
			dec.ReclaimableVCPUs = allocCPU
			dec.ReclaimableMemGiB = round2(allocMem)
			dec.ReclaimableDiskGiB = round2(allocDisk)
		} else if p.CPUP95Pct >= c.UnderCPUP95Min ||
			p.MemP95Pct >= c.UnderMemP95Min ||
			p.PSICPUSomePct >= c.UnderPSICPUSomeMin ||
			p.PSIIOFullPct >= c.UnderPSIIOFullMin {
			dec.Classification = ClassUnderProvisioned
			dec.Reason = "sustained_high_utilization_or_psi_stall"
			if p.CPUP95Pct >= c.UnderCPUP95Min || p.PSICPUSomePct >= c.UnderPSICPUSomeMin {
				bump := int(math.Ceil(float64(allocCPU) * 0.5))
				if bump < 1 {
					bump = 1
				}
				dec.RecommendedVCPUs = allocCPU + bump
			}
			if p.MemP95Pct >= c.UnderMemP95Min {
				dec.RecommendedMemGiB = round2(allocMem * 1.25)
			}
		} else if p.CPUP95Pct < c.OverCPUP95Max && p.MemP95Pct < c.OverMemP95Max {
			dec.Classification = ClassOverProvisioned
			dec.Reason = "low_p95_cpu_and_memory"
			targetCPU := allocCPU
			if allocCPU > 1 {
				targetCPU = int(math.Ceil(float64(allocCPU) * math.Max(p.CPUP95Pct, 10.0) / 50.0))
				if targetCPU < 1 {
					targetCPU = 1
				}
				if targetCPU > allocCPU {
					targetCPU = allocCPU
				}
			}
			targetMem := allocMem
			if allocMem > 0.5 {
				targetMem = round2(allocMem * math.Max(p.MemP95Pct, 15.0) / 60.0)
				if targetMem < 0.5 {
					targetMem = 0.5
				}
				if targetMem > allocMem {
					targetMem = allocMem
				}
			}
			dec.RecommendedVCPUs = targetCPU
			dec.RecommendedMemGiB = targetMem
			dec.ReclaimableVCPUs = allocCPU - targetCPU
			dec.ReclaimableMemGiB = round2(allocMem - targetMem)
		} else {
			dec.Classification = ClassRightSized
			dec.Reason = "within_target_utilization_band"
		}

		summary.Items = append(summary.Items, dec)
		summary.Counts[dec.Classification]++
		summary.ReclaimableVCPUs += dec.ReclaimableVCPUs
		summary.ReclaimableMemGiB = round2(summary.ReclaimableMemGiB + dec.ReclaimableMemGiB)
		summary.ReclaimableDiskGiB = round2(summary.ReclaimableDiskGiB + dec.ReclaimableDiskGiB)
	}
	return summary
}
