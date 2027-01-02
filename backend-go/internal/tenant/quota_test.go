package tenant

import (
	"errors"
	"math"
	"testing"
)

func TestCheckAllocationAndShowback(t *testing.T) {
	q := Quota{TenantID: "org-a", MaxVCPUs: 16, MaxMemoryGB: 64, MaxStorageGB: 500, MaxVMs: 8}
	cur := Usage{VCPUs: 12, MemoryGB: 48, StorageGB: 300, VMs: 5}
	if err := CheckAllocation(q, cur, Usage{VCPUs: 4, MemoryGB: 16, StorageGB: 100, VMs: 1}); err != nil {
		t.Fatalf("expected allocation within quota to succeed, got %v", err)
	}
	if err := CheckAllocation(q, cur, Usage{VCPUs: 8, MemoryGB: 8, StorageGB: 10, VMs: 1}); !errors.Is(err, ErrQuotaExceeded) {
		t.Fatalf("expected ErrQuotaExceeded on vCPU breach, got %v", err)
	}
	cost := EstimateMonthlyShowback(Usage{VCPUs: 4, MemoryGB: 8, StorageGB: 100}, Rates{PerVCPUHour: 0.01, PerGBRAMHour: 0.005, PerGBStorageMon: 0.1}, 100)
	if math.Abs(cost-18.0) > 1e-6 {
		t.Fatalf("expected showback 18.0, got %.4f", cost)
	}
}
