// Package backup — dry-run GFS prune simulator with ISO-week bucketing and protected preservation.
package backup

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"
)

// PruneArchive describes a backup archive candidate evaluated by SimulatePrune.
type PruneArchive struct {
	ID        string    `json:"id"`
	VMID      int       `json:"vmid,omitempty"`
	VMName    string    `json:"vmName,omitempty"`
	Storage   string    `json:"storage,omitempty"`
	CreatedAt time.Time `json:"createdAt"`
	SizeGB    float64   `json:"sizeGb,omitempty"`
	Protected bool      `json:"protected"`
}

// PrunePolicy configures GFS retention buckets and optional protected-backup cap awareness.
type PrunePolicy struct {
	KeepLast            int `json:"keepLast,omitempty"`
	KeepHourly          int `json:"keepHourly,omitempty"`
	KeepDaily           int `json:"keepDaily"`
	KeepWeekly          int `json:"keepWeekly"`
	KeepMonthly         int `json:"keepMonthly"`
	KeepYearly          int `json:"keepYearly,omitempty"`
	MaxProtectedBackups int `json:"maxProtectedBackups,omitempty"`
}

// PruneDecision records the dry-run disposition for one backup archive.
type PruneDecision struct {
	ID        string    `json:"id"`
	CreatedAt time.Time `json:"createdAt"`
	SizeGB    float64   `json:"sizeGb,omitempty"`
	Protected bool      `json:"protected"`
	Action    string    `json:"action"` // keep | remove
	Reasons   []string  `json:"reasons"`
	Reason    string    `json:"reason"`
}

// PruneSummary aggregates counts and reclaimable capacity across a prune simulation.
type PruneSummary struct {
	Total               int             `json:"total"`
	KeepCount           int             `json:"keepCount"`
	RemoveCount         int             `json:"removeCount"`
	ProtectedCount      int             `json:"protectedCount"`
	ReclaimableGB       float64         `json:"reclaimableGb"`
	MaxProtectedReached bool            `json:"maxProtectedReached,omitempty"`
	Decisions           []PruneDecision `json:"decisions"`
}

func clampNonNegative(v int) int {
	if v < 0 {
		return 0
	}
	return v
}

// SimulatePrune executes a deterministic, side-effect-free GFS prune dry-run (newest wins per
// bucket using ISO-week numbering). Archives marked Protected are always retained with action
// "keep" and do not consume regular GFS retention slots.
func SimulatePrune(archives []PruneArchive, policy PrunePolicy, now time.Time) []PruneDecision {
	_ = now.UTC()
	sorted := make([]PruneArchive, len(archives))
	copy(sorted, archives)
	sort.Slice(sorted, func(i, j int) bool {
		if !sorted[i].CreatedAt.Equal(sorted[j].CreatedAt) {
			return sorted[i].CreatedAt.After(sorted[j].CreatedAt)
		}
		return sorted[i].ID < sorted[j].ID
	})

	keepLast := clampNonNegative(policy.KeepLast)
	keepHourly := clampNonNegative(policy.KeepHourly)
	keepDaily := clampNonNegative(policy.KeepDaily)
	keepWeekly := clampNonNegative(policy.KeepWeekly)
	keepMonthly := clampNonNegative(policy.KeepMonthly)
	keepYearly := clampNonNegative(policy.KeepYearly)

	lastKept := 0
	hourlySeen := make(map[string]bool)
	dailySeen := make(map[string]bool)
	weeklySeen := make(map[string]bool)
	monthlySeen := make(map[string]bool)
	yearlySeen := make(map[string]bool)

	decisions := make([]PruneDecision, 0, len(sorted))
	for _, a := range sorted {
		if a.Protected {
			decisions = append(decisions, PruneDecision{
				ID:        a.ID,
				CreatedAt: a.CreatedAt.UTC(),
				SizeGB:    a.SizeGB,
				Protected: true,
				Action:    "keep",
				Reasons:   []string{"protected"},
				Reason:    "protected",
			})
			continue
		}
		if a.CreatedAt.IsZero() {
			decisions = append(decisions, PruneDecision{
				ID:        a.ID,
				CreatedAt: a.CreatedAt,
				SizeGB:    a.SizeGB,
				Protected: false,
				Action:    "keep",
				Reasons:   []string{"invalid-timestamp"},
				Reason:    "invalid-timestamp",
			})
			continue
		}

		t := a.CreatedAt.UTC()
		hKey := t.Format("2006-01-02T15")
		dKey := t.Format("2006-01-02")
		yr, wk := t.ISOWeek()
		wKey := fmt.Sprintf("%04d-W%02d", yr, wk)
		mKey := t.Format("2006-01")
		yKey := t.Format("2006")

		reasons := make([]string, 0, 3)
		if lastKept < keepLast {
			lastKept++
			reasons = append(reasons, fmt.Sprintf("keep-last:%d", lastKept))
		}
		if !hourlySeen[hKey] && len(hourlySeen) < keepHourly {
			hourlySeen[hKey] = true
			reasons = append(reasons, "keep-hourly:"+hKey)
		}
		if !dailySeen[dKey] && len(dailySeen) < keepDaily {
			dailySeen[dKey] = true
			reasons = append(reasons, "keep-daily:"+dKey)
		}
		if !weeklySeen[wKey] && len(weeklySeen) < keepWeekly {
			weeklySeen[wKey] = true
			reasons = append(reasons, "keep-weekly:"+wKey)
		}
		if !monthlySeen[mKey] && len(monthlySeen) < keepMonthly {
			monthlySeen[mKey] = true
			reasons = append(reasons, "keep-monthly:"+mKey)
		}
		if !yearlySeen[yKey] && len(yearlySeen) < keepYearly {
			yearlySeen[yKey] = true
			reasons = append(reasons, "keep-yearly:"+yKey)
		}

		action := "remove"
		if len(reasons) > 0 {
			action = "keep"
		} else {
			reasons = []string{"outside-retention"}
		}
		decisions = append(decisions, PruneDecision{
			ID:        a.ID,
			CreatedAt: t,
			SizeGB:    a.SizeGB,
			Protected: false,
			Action:    action,
			Reasons:   reasons,
			Reason:    strings.Join(reasons, ", "),
		})
	}
	return decisions
}

// SimulatePruneSummary runs SimulatePrune and aggregates counts, reclaimable size, and
// whether MaxProtectedBackups has been reached.
func SimulatePruneSummary(archives []PruneArchive, policy PrunePolicy, now time.Time) PruneSummary {
	decisions := SimulatePrune(archives, policy, now)
	summary := PruneSummary{
		Total:     len(decisions),
		Decisions: decisions,
	}
	var reclaim float64
	for _, d := range decisions {
		if d.Protected {
			summary.ProtectedCount++
		}
		if d.Action == "keep" {
			summary.KeepCount++
		} else {
			summary.RemoveCount++
			if d.SizeGB > 0 {
				reclaim += d.SizeGB
			}
		}
	}
	summary.ReclaimableGB = math.Round(reclaim*1000) / 1000
	if policy.MaxProtectedBackups > 0 && summary.ProtectedCount >= policy.MaxProtectedBackups {
		summary.MaxProtectedReached = true
	}
	return summary
}
