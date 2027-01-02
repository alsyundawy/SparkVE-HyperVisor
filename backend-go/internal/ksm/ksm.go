// Package ksm implements an adaptive ksmtuned-style policy calculator and bounded
// os.OpenRoot reader/writer for Linux /sys/kernel/mm/ksm (X14).
package ksm

import (
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"strconv"
	"strings"
	"time"
)

const (
	// DefaultSysfsRoot is the canonical Linux kernel KSM sysfs directory.
	DefaultSysfsRoot = "/sys/kernel/mm/ksm"
	// DefaultThresholdPct matches ksmtuned KSM_THRES_COEF=20 (activate when free RAM < 20%).
	DefaultThresholdPct = 20.0
	// DefaultSleepMillisecs matches ksmtuned KSM_SLEEP_MSEC=20.
	DefaultSleepMillisecs = 20
	// DefaultMinPagesToScan matches ksmtuned KSM_NPAGES_MIN=64.
	DefaultMinPagesToScan = 64
	// DefaultMaxPagesToScan matches ksmtuned KSM_NPAGES_MAX=1250.
	DefaultMaxPagesToScan = 1250
	// DefaultBoostPages matches ksmtuned KSM_NPAGES_BOOST=300.
	DefaultBoostPages = 300
	// DefaultDecayPages matches ksmtuned KSM_NPAGES_DECAY=50 (applied negatively when idle).
	DefaultDecayPages = 50
	// DefaultMonitorInterval matches ksmtuned KSM_MONITOR_INTERVAL=60s.
	DefaultMonitorInterval = 60 * time.Second

	// MinPagesToScan is the hard lower bound for explicit non-zero pages_to_scan writes.
	MinPagesToScan = 1
	// MaxPagesToScan is the hard upper bound for explicit pages_to_scan writes.
	MaxPagesToScan = 4096
	// MinSleepMillisecs is the hard lower bound for explicit non-zero sleep_millisecs writes.
	MinSleepMillisecs = 10
	// MaxSleepMillisecs is the hard upper bound for explicit sleep_millisecs writes.
	MaxSleepMillisecs = 10000

	maxSysfsReadBytes = 64
)

// Policy describes the computed adaptive KSM tuning state derived from host memory headroom.
type Policy struct {
	Run            int     `json:"run"`
	PagesToScan    int     `json:"pagesToScan"`
	SleepMillisecs int     `json:"sleepMillisecs"`
	ThresholdPct   float64 `json:"thresholdPct"`
	FreePct        float64 `json:"freePct"`
	Reason         string  `json:"reason"`
}

// Stats captures live kernel KSM counters read safely from /sys/kernel/mm/ksm.
type Stats struct {
	Available        bool   `json:"available"`
	Run              int    `json:"run"`
	PagesToScan      int    `json:"pagesToScan"`
	SleepMillisecs   int    `json:"sleepMillisecs"`
	PagesShared      uint64 `json:"pagesShared"`
	PagesSharing     uint64 `json:"pagesSharing"`
	PagesUnshared    uint64 `json:"pagesUnshared"`
	PagesVolatile    uint64 `json:"pagesVolatile"`
	FullScans        uint64 `json:"fullScans"`
	MergeAcrossNodes *int   `json:"mergeAcrossNodes,omitempty"`
}

// WriteOp represents one bounded sysfs control-file update emitted by BuildWritePlan.
type WriteOp struct {
	File  string `json:"file"`
	Value string `json:"value"`
}

func normalizeThreshold(thresholdPct float64) float64 {
	if math.IsNaN(thresholdPct) || math.IsInf(thresholdPct, 0) || thresholdPct <= 0 || thresholdPct > 100 {
		return DefaultThresholdPct
	}
	return thresholdPct
}

// ComputeAdaptiveKSM computes a ksmtuned-style KSM policy from host memory totals and headroom.
// When free memory is at or above thresholdPct, KSM remains disabled (Run=0) to avoid wasting CPU.
// Below thresholdPct, pages_to_scan scales linearly from DefaultMinPagesToScan to DefaultMaxPagesToScan.
func ComputeAdaptiveKSM(totalBytes, availBytes uint64, freePct, thresholdPct float64) Policy {
	threshold := normalizeThreshold(thresholdPct)
	if totalBytes == 0 {
		return Policy{
			Run:            0,
			PagesToScan:    DefaultMinPagesToScan,
			SleepMillisecs: DefaultSleepMillisecs,
			ThresholdPct:   threshold,
			FreePct:        0,
			Reason:         "total memory unavailable; KSM disabled",
		}
	}

	effectiveFree := freePct
	if math.IsNaN(effectiveFree) || math.IsInf(effectiveFree, 0) || (effectiveFree <= 0 && availBytes > 0) {
		clampedAvail := availBytes
		if clampedAvail > totalBytes {
			clampedAvail = totalBytes
		}
		effectiveFree = (float64(clampedAvail) / float64(totalBytes)) * 100.0
	}
	if effectiveFree < 0 {
		effectiveFree = 0
	}
	if effectiveFree > 100 {
		effectiveFree = 100
	}

	if effectiveFree >= threshold {
		return Policy{
			Run:            0,
			PagesToScan:    DefaultMinPagesToScan,
			SleepMillisecs: DefaultSleepMillisecs,
			ThresholdPct:   threshold,
			FreePct:        effectiveFree,
			Reason:         "free memory at or above threshold; KSM idle",
		}
	}

	deficitRatio := (threshold - effectiveFree) / threshold
	span := float64(DefaultMaxPagesToScan - DefaultMinPagesToScan)
	pages := DefaultMinPagesToScan + int(math.Round(deficitRatio*span))
	if pages < DefaultMinPagesToScan {
		pages = DefaultMinPagesToScan
	}
	if pages > DefaultMaxPagesToScan {
		pages = DefaultMaxPagesToScan
	}

	sleepMs := DefaultSleepMillisecs
	if deficitRatio >= 0.75 {
		sleepMs = MinSleepMillisecs
	}

	return Policy{
		Run:            1,
		PagesToScan:    pages,
		SleepMillisecs: sleepMs,
		ThresholdPct:   threshold,
		FreePct:        effectiveFree,
		Reason:         "free memory below threshold; adaptive KSM active",
	}
}

// StepAdaptivePages adjusts pages_to_scan by ksmtuned boost (+300) or decay (-50) bounds.
func StepAdaptivePages(currentPages int, freePct, thresholdPct float64) int {
	threshold := normalizeThreshold(thresholdPct)
	pages := currentPages
	if freePct < threshold {
		pages += DefaultBoostPages
	} else {
		pages -= DefaultDecayPages
	}
	if pages < DefaultMinPagesToScan {
		return DefaultMinPagesToScan
	}
	if pages > DefaultMaxPagesToScan {
		return DefaultMaxPagesToScan
	}
	return pages
}

// ValidateParams enforces hard safety bounds for KSM sysfs writes.
// Run must be 0 (stop), 1 (run), or 2 (stop and unmerge).
// Optional zero values for pagesToScan and sleepMillisecs leave those files untouched.
func ValidateParams(run, pagesToScan, sleepMillisecs int) error {
	if run < 0 || run > 2 {
		return fmt.Errorf("ksm run must be 0, 1, or 2 (got %d)", run)
	}
	if pagesToScan != 0 && (pagesToScan < MinPagesToScan || pagesToScan > MaxPagesToScan) {
		return fmt.Errorf("ksm pagesToScan must be %d..%d (got %d)", MinPagesToScan, MaxPagesToScan, pagesToScan)
	}
	if sleepMillisecs != 0 && (sleepMillisecs < MinSleepMillisecs || sleepMillisecs > MaxSleepMillisecs) {
		return fmt.Errorf("ksm sleepMillisecs must be %d..%d (got %d)", MinSleepMillisecs, MaxSleepMillisecs, sleepMillisecs)
	}
	return nil
}

// BuildWritePlan validates KSM parameters and returns ordered sysfs write operations.
// Tuning knobs are written before run so merging begins with bounded settings.
func BuildWritePlan(run, pagesToScan, sleepMillisecs int) ([]WriteOp, error) {
	if err := ValidateParams(run, pagesToScan, sleepMillisecs); err != nil {
		return nil, err
	}
	plan := make([]WriteOp, 0, 3)
	if pagesToScan > 0 {
		plan = append(plan, WriteOp{File: "pages_to_scan", Value: strconv.Itoa(pagesToScan)})
	}
	if sleepMillisecs > 0 {
		plan = append(plan, WriteOp{File: "sleep_millisecs", Value: strconv.Itoa(sleepMillisecs)})
	}
	plan = append(plan, WriteOp{File: "run", Value: strconv.Itoa(run)})
	return plan, nil
}

// ReadKSMStats reads kernel KSM telemetry from sysfsRoot using os.OpenRoot to prevent symlink escapes.
func ReadKSMStats(sysfsRoot string) (Stats, error) {
	if strings.TrimSpace(sysfsRoot) == "" {
		sysfsRoot = DefaultSysfsRoot
	}
	root, err := os.OpenRoot(sysfsRoot)
	if err != nil {
		return Stats{Available: false}, err
	}
	defer func() { _ = root.Close() }()

	stats := Stats{Available: true}
	var parseErr error
	readInt := func(name string) (int, error) {
		u, rErr := readBoundedUint(root, name)
		if rErr != nil {
			return 0, rErr
		}
		if u > math.MaxInt {
			return 0, fmt.Errorf("ksm %s overflows int", name)
		}
		return int(u), nil
	}

	if v, rErr := readInt("run"); rErr == nil {
		stats.Run = v
	} else {
		parseErr = errors.Join(parseErr, rErr)
	}
	if v, rErr := readInt("pages_to_scan"); rErr == nil {
		stats.PagesToScan = v
	} else {
		parseErr = errors.Join(parseErr, rErr)
	}
	if v, rErr := readInt("sleep_millisecs"); rErr == nil {
		stats.SleepMillisecs = v
	} else {
		parseErr = errors.Join(parseErr, rErr)
	}
	if v, rErr := readBoundedUint(root, "pages_shared"); rErr == nil {
		stats.PagesShared = v
	} else {
		parseErr = errors.Join(parseErr, rErr)
	}
	if v, rErr := readBoundedUint(root, "pages_sharing"); rErr == nil {
		stats.PagesSharing = v
	} else {
		parseErr = errors.Join(parseErr, rErr)
	}
	if v, rErr := readBoundedUint(root, "pages_unshared"); rErr == nil {
		stats.PagesUnshared = v
	} else {
		parseErr = errors.Join(parseErr, rErr)
	}
	if v, rErr := readBoundedUint(root, "pages_volatile"); rErr == nil {
		stats.PagesVolatile = v
	} else {
		parseErr = errors.Join(parseErr, rErr)
	}
	if v, rErr := readBoundedUint(root, "full_scans"); rErr == nil {
		stats.FullScans = v
	} else {
		parseErr = errors.Join(parseErr, rErr)
	}
	if v, rErr := readInt("merge_across_nodes"); rErr == nil {
		stats.MergeAcrossNodes = &v
	} else if !errors.Is(rErr, os.ErrNotExist) {
		parseErr = errors.Join(parseErr, rErr)
	}

	return stats, parseErr
}

// ApplyKSM validates bounds and applies the resulting write plan under sysfsRoot via os.OpenRoot.
func ApplyKSM(sysfsRoot string, run, pagesToScan, sleepMillisecs int) ([]WriteOp, error) {
	plan, err := BuildWritePlan(run, pagesToScan, sleepMillisecs)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(sysfsRoot) == "" {
		sysfsRoot = DefaultSysfsRoot
	}
	root, err := os.OpenRoot(sysfsRoot)
	if err != nil {
		return nil, err
	}
	defer func() { _ = root.Close() }()

	for _, op := range plan {
		if err := writeBoundedValue(root, op.File, op.Value); err != nil {
			return nil, fmt.Errorf("write ksm %s: %w", op.File, err)
		}
	}
	return plan, nil
}

func readBoundedUint(root *os.Root, name string) (uint64, error) {
	f, err := root.Open(name)
	if err != nil {
		return 0, err
	}
	defer func() { _ = f.Close() }()
	raw, err := io.ReadAll(io.LimitReader(f, maxSysfsReadBytes+1))
	if err != nil {
		return 0, err
	}
	if len(raw) > maxSysfsReadBytes {
		return 0, fmt.Errorf("ksm %s exceeds %d bytes", name, maxSysfsReadBytes)
	}
	s := strings.TrimSpace(string(raw))
	if s == "" {
		return 0, fmt.Errorf("ksm %s is empty", name)
	}
	return strconv.ParseUint(s, 10, 64)
}

func writeBoundedValue(root *os.Root, name, val string) error {
	f, err := root.OpenFile(name, os.O_WRONLY, 0)
	if err != nil {
		return err
	}
	_, writeErr := io.WriteString(f, val+"\n")
	closeErr := f.Close()
	if writeErr != nil {
		return writeErr
	}
	return closeErr
}
