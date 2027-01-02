// Package tenant implements multi-tenant resource quotas and showback cost calculation (TEN-01).
package tenant

import (
	"errors"
	"fmt"
)

// ErrQuotaExceeded is returned when an allocation would breach tenant limits.
var ErrQuotaExceeded = errors.New("tenant quota exceeded")

// Quota defines hard resource ceilings for a project or organization.
type Quota struct {
	TenantID     string `json:"tenantId"`
	MaxVCPUs     int    `json:"maxVcpus"`
	MaxMemoryGB  int    `json:"maxMemoryGb"`
	MaxStorageGB int    `json:"maxStorageGb"`
	MaxVMs       int    `json:"maxVms"`
}

// Usage tracks currently allocated resources for a tenant.
type Usage struct {
	VCPUs     int `json:"vcpus"`
	MemoryGB  int `json:"memoryGb"`
	StorageGB int `json:"storageGb"`
	VMs       int `json:"vms"`
}

// Rates defines hourly unit pricing for showback reporting.
type Rates struct {
	PerVCPUHour     float64 `json:"perVcpuHour"`
	PerGBRAMHour    float64 `json:"perGbRamHour"`
	PerGBStorageMon float64 `json:"perGbStorageMonth"`
}

// CheckAllocation verifies whether adding req fits inside q without breaching any hard ceiling.
func CheckAllocation(q Quota, current, req Usage) error {
	if req.VCPUs < 0 || req.MemoryGB < 0 || req.StorageGB < 0 || req.VMs < 0 {
		return errors.New("negative resource request rejected")
	}
	if current.VCPUs+req.VCPUs > q.MaxVCPUs {
		return fmt.Errorf("%w: vcpus (%d+%d > %d)", ErrQuotaExceeded, current.VCPUs, req.VCPUs, q.MaxVCPUs)
	}
	if current.MemoryGB+req.MemoryGB > q.MaxMemoryGB {
		return fmt.Errorf("%w: memoryGb (%d+%d > %d)", ErrQuotaExceeded, current.MemoryGB, req.MemoryGB, q.MaxMemoryGB)
	}
	if current.StorageGB+req.StorageGB > q.MaxStorageGB {
		return fmt.Errorf("%w: storageGb (%d+%d > %d)", ErrQuotaExceeded, current.StorageGB, req.StorageGB, q.MaxStorageGB)
	}
	if current.VMs+req.VMs > q.MaxVMs {
		return fmt.Errorf("%w: vms (%d+%d > %d)", ErrQuotaExceeded, current.VMs, req.VMs, q.MaxVMs)
	}
	return nil
}

// EstimateMonthlyShowback calculates monthly cost from steady usage and configured rates.
func EstimateMonthlyShowback(u Usage, r Rates, hours float64) float64 {
	if hours <= 0 {
		hours = 730.0
	}
	return (float64(u.VCPUs)*r.PerVCPUHour+float64(u.MemoryGB)*r.PerGBRAMHour)*hours +
		float64(u.StorageGB)*r.PerGBStorageMon
}
