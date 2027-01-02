// Package observability provides real Linux /proc deep kernel telemetry parsers
// and pure SRE SLA/SLO calculation primitives with zero synthetic or dummy data.
package observability

import (
	"io"
	"math"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

const maxProcReadBytes = 512 << 10

var (
	deepCoreMu        sync.Mutex
	prevDeepCoreTicks map[string]CoreCPUTicks
)

// CoreCPUTicks stores cumulative /proc/stat jiffies for one logical CPU core
// so subsequent polls can compute accurate interval deltas.
type CoreCPUTicks struct {
	User    uint64 `json:"user"`
	Nice    uint64 `json:"nice"`
	System  uint64 `json:"system"`
	Idle    uint64 `json:"idle"`
	IOwait  uint64 `json:"iowait"`
	IRQ     uint64 `json:"irq"`
	SoftIRQ uint64 `json:"softirq"`
	Steal   uint64 `json:"steal"`
	Guest   uint64 `json:"guest"`
}

func (t CoreCPUTicks) total() uint64 {
	// Linux /proc/stat includes Guest inside User, so Guest is not added separately.
	return t.User + t.Nice + t.System + t.Idle + t.IOwait + t.IRQ + t.SoftIRQ + t.Steal
}

// CoreStat holds raw monotonic jiffies (or interval deltas) and busy ratio parsed from a /proc/stat cpuN line.
type CoreStat struct {
	Name       string  `json:"name"`
	User       uint64  `json:"user"`
	Nice       uint64  `json:"nice"`
	System     uint64  `json:"system"`
	Idle       uint64  `json:"idle"`
	IOwait     uint64  `json:"iowait"`
	IRQ        uint64  `json:"irq"`
	SoftIRQ    uint64  `json:"softirq"`
	Steal      uint64  `json:"steal"`
	Guest      uint64  `json:"guest"`
	Total      uint64  `json:"total"`
	Busy       uint64  `json:"busy"`
	BusyPct    float64 `json:"busyPct"`
	UserPct    float64 `json:"userPct,omitempty"`
	SystemPct  float64 `json:"systemPct,omitempty"`
	IOwaitPct  float64 `json:"iowaitPct,omitempty"`
	IRQPct     float64 `json:"irqPct,omitempty"`
	SoftIRQPct float64 `json:"softirqPct,omitempty"`
	StealPct   float64 `json:"stealPct,omitempty"`
	GuestPct   float64 `json:"guestPct,omitempty"`
}

// MeminfoExtended holds kernel memory accounting fields from /proc/meminfo (in KiB).
type MeminfoExtended struct {
	TotalKiB        uint64 `json:"totalKib"`
	FreeKiB         uint64 `json:"freeKib"`
	AvailableKiB    uint64 `json:"availableKib"`
	BuffersKiB      uint64 `json:"buffersKib"`
	CachedKiB       uint64 `json:"cachedKib"`
	SlabKiB         uint64 `json:"slabKib"`
	SReclaimableKiB uint64 `json:"sreclaimableKib"`
	DirtyKiB        uint64 `json:"dirtyKib"`
	PageTablesKiB   uint64 `json:"pageTablesKib"`
	ShmemKiB        uint64 `json:"shmemKib"`
	KernelStackKiB  uint64 `json:"kernelStackKib"`
	SwapTotalKiB    uint64 `json:"swapTotalKib"`
	SwapFreeKiB     uint64 `json:"swapFreeKib"`
}

// VMStat captures context switches, forks, and virtual memory counters from /proc/stat and /proc/vmstat.
type VMStat struct {
	Ctxt       uint64 `json:"ctxt"`
	Processes  uint64 `json:"processes"`
	PgFault    uint64 `json:"pgfault"`
	PgMajFault uint64 `json:"pgmajfault"`
	PgPgIn     uint64 `json:"pgpgin"`
	PgPgOut    uint64 `json:"pgpgout"`
	PSwpIn     uint64 `json:"pswpin"`
	PSwpOut    uint64 `json:"pswpout"`
	OOMKill    uint64 `json:"oomKill"`
}

// PSIWindow holds Linux Pressure Stall Information averages and cumulative stall microseconds.
type PSIWindow struct {
	Avg10  float64 `json:"avg10"`
	Avg60  float64 `json:"avg60"`
	Avg300 float64 `json:"avg300"`
	Total  uint64  `json:"totalUs"`
}

// PSISubsystem groups Linux PSI "some" and optional "full" stall lines.
type PSISubsystem struct {
	Some PSIWindow  `json:"some"`
	Full *PSIWindow `json:"full,omitempty"`
}

// PSIMetrics aggregates /proc/pressure/{cpu,memory,io} stall telemetry.
type PSIMetrics struct {
	Available bool          `json:"available"`
	CPU       *PSISubsystem `json:"cpu,omitempty"`
	Memory    *PSISubsystem `json:"memory,omitempty"`
	IO        *PSISubsystem `json:"io,omitempty"`
}

// DeepTelemetry represents a point-in-time snapshot read from Linux /proc.
// Available is false when /proc files cannot be read (e.g. non-Linux hosts).
type DeepTelemetry struct {
	CollectedAt time.Time       `json:"collectedAt"`
	Available   bool            `json:"available"`
	Cores       []CoreStat      `json:"cores"`
	Meminfo     MeminfoExtended `json:"meminfo"`
	VMStat      VMStat          `json:"vmstat"`
	PSI         PSIMetrics      `json:"psi"`
}

type rawCoreTicks struct {
	name  string
	ticks CoreCPUTicks
}

func parseRawCoreTicks(raw string) []rawCoreTicks {
	entries := make([]rawCoreTicks, 0)
	for _, line := range strings.Split(raw, "\n") {
		f := strings.Fields(line)
		if len(f) < 5 {
			continue
		}
		name := f[0]
		if !isPerCoreName(name) {
			continue
		}
		u := func(idx int) uint64 {
			if idx >= len(f) {
				return 0
			}
			v, _ := strconv.ParseUint(f[idx], 10, 64)
			return v
		}
		entries = append(entries, rawCoreTicks{
			name: name,
			ticks: CoreCPUTicks{
				User:    u(1),
				Nice:    u(2),
				System:  u(3),
				Idle:    u(4),
				IOwait:  u(5),
				IRQ:     u(6),
				SoftIRQ: u(7),
				Steal:   u(8),
				Guest:   u(9),
			},
		})
	}
	return entries
}

func ticksRegressed(cur, old CoreCPUTicks) bool {
	return cur.User < old.User ||
		cur.Nice < old.Nice ||
		cur.System < old.System ||
		cur.Idle < old.Idle ||
		cur.IOwait < old.IOwait ||
		cur.IRQ < old.IRQ ||
		cur.SoftIRQ < old.SoftIRQ ||
		cur.Steal < old.Steal ||
		cur.Guest < old.Guest
}

// ParseProcStatCores extracts cumulative per-core tick counters (cpu0, cpu1, ...) from /proc/stat text.
func ParseProcStatCores(raw string) []CoreStat {
	entries := parseRawCoreTicks(raw)
	cores := make([]CoreStat, 0, len(entries))
	for _, entry := range entries {
		t := entry.ticks
		c := CoreStat{
			Name:    entry.name,
			User:    t.User,
			Nice:    t.Nice,
			System:  t.System,
			Idle:    t.Idle,
			IOwait:  t.IOwait,
			IRQ:     t.IRQ,
			SoftIRQ: t.SoftIRQ,
			Steal:   t.Steal,
			Guest:   t.Guest,
			Total:   t.total(),
		}
		if c.Total >= c.Idle+c.IOwait {
			c.Busy = c.Total - c.Idle - c.IOwait
		}
		if c.Total > 0 {
			c.BusyPct = round1((float64(c.Busy) / float64(c.Total)) * 100.0)
		}
		cores = append(cores, c)
	}
	return cores
}

// ParseProcStatCoresDelta computes interval per-core tick deltas and percentage breakdowns
// against prev. Cores absent from prev (first sample or hotplug) or showing counter resets
// return zeroed deltas while initializing the returned snapshot map.
func ParseProcStatCoresDelta(raw string, prev map[string]CoreCPUTicks) ([]CoreStat, map[string]CoreCPUTicks) {
	entries := parseRawCoreTicks(raw)
	cores := make([]CoreStat, 0, len(entries))
	next := make(map[string]CoreCPUTicks, len(entries))
	for _, entry := range entries {
		cur := entry.ticks
		next[entry.name] = cur
		old, hasPrev := prev[entry.name]
		if !hasPrev || ticksRegressed(cur, old) {
			cores = append(cores, CoreStat{Name: entry.name})
			continue
		}
		dUser := cur.User - old.User
		dNice := cur.Nice - old.Nice
		dSys := cur.System - old.System
		dIdle := cur.Idle - old.Idle
		dIO := cur.IOwait - old.IOwait
		dIRQ := cur.IRQ - old.IRQ
		dSoft := cur.SoftIRQ - old.SoftIRQ
		dSteal := cur.Steal - old.Steal
		dGuest := cur.Guest - old.Guest
		dTotal := dUser + dNice + dSys + dIdle + dIO + dIRQ + dSoft + dSteal
		c := CoreStat{
			Name:    entry.name,
			User:    dUser,
			Nice:    dNice,
			System:  dSys,
			Idle:    dIdle,
			IOwait:  dIO,
			IRQ:     dIRQ,
			SoftIRQ: dSoft,
			Steal:   dSteal,
			Guest:   dGuest,
			Total:   dTotal,
		}
		if dTotal >= dIdle+dIO {
			c.Busy = dTotal - dIdle - dIO
		}
		if dTotal > 0 {
			inv := 100.0 / float64(dTotal)
			c.BusyPct = round1(float64(c.Busy) * inv)
			c.UserPct = round1(float64(dUser) * inv)
			c.SystemPct = round1(float64(dSys) * inv)
			c.IOwaitPct = round1(float64(dIO) * inv)
			c.IRQPct = round1(float64(dIRQ) * inv)
			c.SoftIRQPct = round1(float64(dSoft) * inv)
			c.StealPct = round1(float64(dSteal) * inv)
			c.GuestPct = round1(float64(dGuest) * inv)
		}
		cores = append(cores, c)
	}
	return cores, next
}

// ParseMeminfoExtended parses kernel memory accounting counters (in KiB) from /proc/meminfo text.
func ParseMeminfoExtended(raw string) MeminfoExtended {
	var m MeminfoExtended
	for _, line := range strings.Split(raw, "\n") {
		f := strings.Fields(line)
		if len(f) < 2 {
			continue
		}
		v, err := strconv.ParseUint(f[1], 10, 64)
		if err != nil {
			continue
		}
		switch strings.TrimSuffix(f[0], ":") {
		case "MemTotal":
			m.TotalKiB = v
		case "MemFree":
			m.FreeKiB = v
		case "MemAvailable":
			m.AvailableKiB = v
		case "Buffers":
			m.BuffersKiB = v
		case "Cached":
			m.CachedKiB = v
		case "Slab":
			m.SlabKiB = v
		case "SReclaimable":
			m.SReclaimableKiB = v
		case "Dirty":
			m.DirtyKiB = v
		case "PageTables":
			m.PageTablesKiB = v
		case "Shmem":
			m.ShmemKiB = v
		case "KernelStack":
			m.KernelStackKiB = v
		case "SwapTotal":
			m.SwapTotalKiB = v
		case "SwapFree":
			m.SwapFreeKiB = v
		}
	}
	return m
}

// ParseVMStat parses /proc/vmstat counters (and ctxt/processes when provided via /proc/stat text).
func ParseVMStat(raw string) VMStat {
	var vm VMStat
	for _, line := range strings.Split(raw, "\n") {
		f := strings.Fields(line)
		if len(f) < 2 {
			continue
		}
		v, err := strconv.ParseUint(f[1], 10, 64)
		if err != nil {
			continue
		}
		switch f[0] {
		case "ctxt":
			vm.Ctxt = v
		case "processes":
			vm.Processes = v
		case "pgfault":
			vm.PgFault = v
		case "pgmajfault":
			vm.PgMajFault = v
		case "pgpgin":
			vm.PgPgIn = v
		case "pgpgout":
			vm.PgPgOut = v
		case "pswpin":
			vm.PSwpIn = v
		case "pswpout":
			vm.PSwpOut = v
		case "oom_kill":
			vm.OOMKill = v
		}
	}
	return vm
}

// ParsePSI parses /proc/pressure/{cpu,memory,io} text into structured stall windows.
func ParsePSI(cpuRaw, memRaw, ioRaw string) PSIMetrics {
	c := parsePSISubsystem(cpuRaw)
	m := parsePSISubsystem(memRaw)
	ioSub := parsePSISubsystem(ioRaw)
	return PSIMetrics{
		Available: c != nil || m != nil || ioSub != nil,
		CPU:       c,
		Memory:    m,
		IO:        ioSub,
	}
}

// CollectDeepTelemetry reads live Linux /proc metrics via os.OpenRoot("/proc").
// On non-Linux hosts or when /proc files are unreadable, it honestly returns Available=false.
func CollectDeepTelemetry() DeepTelemetry {
	out := DeepTelemetry{
		CollectedAt: time.Now().UTC(),
		Available:   false,
		Cores:       []CoreStat{},
		PSI:         PSIMetrics{Available: false},
	}
	root, err := os.OpenRoot("/proc")
	if err != nil {
		return out
	}
	defer func() { _ = root.Close() }()

	statRaw, statOK := readRootBounded(root, "stat")
	memRaw, memOK := readRootBounded(root, "meminfo")
	vmRaw, vmOK := readRootBounded(root, "vmstat")
	psiCPU, _ := readRootBounded(root, "pressure/cpu")
	psiMem, _ := readRootBounded(root, "pressure/memory")
	psiIO, _ := readRootBounded(root, "pressure/io")

	if statOK {
		deepCoreMu.Lock()
		cores, nextTicks := ParseProcStatCoresDelta(statRaw, prevDeepCoreTicks)
		prevDeepCoreTicks = nextTicks
		deepCoreMu.Unlock()
		out.Cores = cores
		statVM := ParseVMStat(statRaw)
		out.VMStat.Ctxt = statVM.Ctxt
		out.VMStat.Processes = statVM.Processes
	}
	if memOK {
		out.Meminfo = ParseMeminfoExtended(memRaw)
	}
	if vmOK {
		parsedVM := ParseVMStat(vmRaw)
		out.VMStat.PgFault = parsedVM.PgFault
		out.VMStat.PgMajFault = parsedVM.PgMajFault
		out.VMStat.PgPgIn = parsedVM.PgPgIn
		out.VMStat.PgPgOut = parsedVM.PgPgOut
		out.VMStat.PSwpIn = parsedVM.PSwpIn
		out.VMStat.PSwpOut = parsedVM.PSwpOut
		out.VMStat.OOMKill = parsedVM.OOMKill
	}
	out.PSI = ParsePSI(psiCPU, psiMem, psiIO)
	out.Available = statOK || memOK || vmOK || out.PSI.Available
	return out
}

func readRootBounded(root *os.Root, rel string) (string, bool) {
	f, err := root.Open(rel)
	if err != nil {
		return "", false
	}
	defer func() { _ = f.Close() }()
	data, err := io.ReadAll(io.LimitReader(f, maxProcReadBytes))
	if err != nil || len(data) == 0 {
		return "", false
	}
	return string(data), true
}

func isPerCoreName(name string) bool {
	if len(name) <= 3 || !strings.HasPrefix(name, "cpu") {
		return false
	}
	for i := 3; i < len(name); i++ {
		if name[i] < '0' || name[i] > '9' {
			return false
		}
	}
	return true
}

func parsePSISubsystem(raw string) *PSISubsystem {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	sub := &PSISubsystem{}
	found := false
	for _, line := range strings.Split(raw, "\n") {
		f := strings.Fields(line)
		if len(f) < 5 {
			continue
		}
		var win PSIWindow
		for _, tok := range f[1:] {
			k, v, ok := strings.Cut(tok, "=")
			if !ok {
				continue
			}
			switch k {
			case "avg10":
				win.Avg10, _ = strconv.ParseFloat(v, 64)
			case "avg60":
				win.Avg60, _ = strconv.ParseFloat(v, 64)
			case "avg300":
				win.Avg300, _ = strconv.ParseFloat(v, 64)
			case "total":
				win.Total, _ = strconv.ParseUint(v, 10, 64)
			}
		}
		switch f[0] {
		case "some":
			sub.Some = win
			found = true
		case "full":
			copyWin := win
			sub.Full = &copyWin
			found = true
		}
	}
	if !found {
		return nil
	}
	return sub
}

func round1(v float64) float64 {
	return math.Round(v*10) / 10
}
