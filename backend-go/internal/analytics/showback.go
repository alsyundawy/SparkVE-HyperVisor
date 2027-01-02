// Package analytics provides capacity forecasting, contention, CRS, rightsizing, root-cause, and showback analysis.
package analytics

import "strings"

const unassignedBucket = "unassigned"

// UsageRecord captures metered resource consumption for one guest over a billing/showback slice.
type UsageRecord struct {
	Pool            string  `json:"pool"`
	Tenant          string  `json:"tenant"`
	GuestID         string  `json:"guestId"`
	GuestName       string  `json:"guestName,omitempty"`
	Kind            string  `json:"kind,omitempty"`
	VCPUHours       float64 `json:"vcpuHours"`
	GiBRAMHours     float64 `json:"gibRamHours"`
	GiBStorageMonth float64 `json:"gibStorageMonth"`
	EgressGiB       float64 `json:"egressGib"`
}

// RateCard optionally attaches unit weights to usage metrics.
// Leaving all rates at 0 outputs pure resource consumption without currency.
type RateCard struct {
	Currency           string  `json:"currency,omitempty"`
	PerVCPUHour        float64 `json:"perVcpuHour,omitempty"`
	PerGiBRAMHour      float64 `json:"perGibRamHour,omitempty"`
	PerGiBStorageMonth float64 `json:"perGibStorageMonth,omitempty"`
	PerEgressGiB       float64 `json:"perEgressGib,omitempty"`
}

// ShowbackTotals holds aggregated consumption and optional weighted cost for one dimension key.
type ShowbackTotals struct {
	VCPUHours       float64 `json:"vcpuHours"`
	GiBRAMHours     float64 `json:"gibRamHours"`
	GiBStorageMonth float64 `json:"gibStorageMonth"`
	EgressGiB       float64 `json:"egressGib"`
	EstimatedCost   float64 `json:"estimatedCost,omitempty"`
	GuestCount      int     `json:"guestCount"`
}

// ShowbackReport summarizes aggregated resource consumption by pool, tenant, and guest.
type ShowbackReport struct {
	Currency       string                    `json:"currency,omitempty"`
	CostEnabled    bool                      `json:"costEnabled"`
	ByPool         map[string]ShowbackTotals `json:"byPool"`
	ByTenant       map[string]ShowbackTotals `json:"byTenant"`
	ByGuest        map[string]ShowbackTotals `json:"byGuest"`
	GrandTotal     ShowbackTotals            `json:"grandTotal"`
	SkippedInvalid int                       `json:"skippedInvalid,omitempty"`
}

func bucketKey(v string) string {
	s := strings.TrimSpace(v)
	if s == "" {
		return unassignedBucket
	}
	return s
}

func sanitizeRate(r float64) float64 {
	if !isFinite(r) || r <= 0 {
		return 0
	}
	return r
}

func isValidUsageRecord(r UsageRecord) bool {
	return isFinite(r.VCPUHours) && r.VCPUHours >= 0 &&
		isFinite(r.GiBRAMHours) && r.GiBRAMHours >= 0 &&
		isFinite(r.GiBStorageMonth) && r.GiBStorageMonth >= 0 &&
		isFinite(r.EgressGiB) && r.EgressGiB >= 0
}

// AggregateShowback rolls up vCPU-hours, GiB-RAM-hours, GiB-storage-month, and egress GiB
// across pool, tenant, and guest dimensions. Records containing negative, NaN, or Inf values
// are skipped and counted in SkippedInvalid without corrupting totals.
func AggregateShowback(records []UsageRecord, rates RateCard) ShowbackReport {
	rCPU := sanitizeRate(rates.PerVCPUHour)
	rMem := sanitizeRate(rates.PerGiBRAMHour)
	rStor := sanitizeRate(rates.PerGiBStorageMonth)
	rEgress := sanitizeRate(rates.PerEgressGiB)
	costEnabled := rCPU > 0 || rMem > 0 || rStor > 0 || rEgress > 0

	currency := ""
	if costEnabled {
		currency = strings.TrimSpace(rates.Currency)
	}

	report := ShowbackReport{
		Currency:    currency,
		CostEnabled: costEnabled,
		ByPool:      make(map[string]ShowbackTotals),
		ByTenant:    make(map[string]ShowbackTotals),
		ByGuest:     make(map[string]ShowbackTotals),
	}

	poolGuests := make(map[string]map[string]struct{})
	tenantGuests := make(map[string]map[string]struct{})
	guestGuests := make(map[string]map[string]struct{})
	allGuests := make(map[string]struct{})

	addToBucket := func(m map[string]ShowbackTotals, seen map[string]map[string]struct{}, key, guestID string, rec UsageRecord, cost float64) {
		cur := m[key]
		cur.VCPUHours += rec.VCPUHours
		cur.GiBRAMHours += rec.GiBRAMHours
		cur.GiBStorageMonth += rec.GiBStorageMonth
		cur.EgressGiB += rec.EgressGiB
		if costEnabled {
			cur.EstimatedCost += cost
		}
		if guestID != "" {
			if seen[key] == nil {
				seen[key] = make(map[string]struct{})
			}
			if _, exists := seen[key][guestID]; !exists {
				seen[key][guestID] = struct{}{}
				cur.GuestCount++
			}
		}
		m[key] = cur
	}

	for _, rec := range records {
		if !isValidUsageRecord(rec) {
			report.SkippedInvalid++
			continue
		}
		cost := 0.0
		if costEnabled {
			cost = rec.VCPUHours*rCPU +
				rec.GiBRAMHours*rMem +
				rec.GiBStorageMonth*rStor +
				rec.EgressGiB*rEgress
			if !isFinite(cost) {
				report.SkippedInvalid++
				continue
			}
		}

		rawGuest := strings.TrimSpace(rec.GuestID)
		pool := bucketKey(rec.Pool)
		tenant := bucketKey(rec.Tenant)
		guestKey := bucketKey(rawGuest)

		addToBucket(report.ByPool, poolGuests, pool, rawGuest, rec, cost)
		addToBucket(report.ByTenant, tenantGuests, tenant, rawGuest, rec, cost)
		addToBucket(report.ByGuest, guestGuests, guestKey, rawGuest, rec, cost)

		report.GrandTotal.VCPUHours += rec.VCPUHours
		report.GrandTotal.GiBRAMHours += rec.GiBRAMHours
		report.GrandTotal.GiBStorageMonth += rec.GiBStorageMonth
		report.GrandTotal.EgressGiB += rec.EgressGiB
		if costEnabled {
			report.GrandTotal.EstimatedCost += cost
		}
		if rawGuest != "" {
			allGuests[rawGuest] = struct{}{}
		}
	}
	report.GrandTotal.GuestCount = len(allGuests)
	return report
}
