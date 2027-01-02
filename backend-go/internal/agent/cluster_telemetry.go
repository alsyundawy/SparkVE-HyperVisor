// Package agent — read-only cluster telemetry parsers and probes (chrony, corosync knet, etcd /metrics).
package agent

import (
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"math"
	"os/exec"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/sparkve/sparkved/internal/executil"
)

const (
	clusterTelemetryTimeout = 3 * time.Second
	maxInt64FloatBound      = 0x1p63
	maxUint64FloatBound     = 0x1p64
)

type boundedProbeFunc func(ctx context.Context, timeout time.Duration, binary string, args ...string) (string, error)

// ChronyTracking captures parsed output from `chronyc -c tracking`.
type ChronyTracking struct {
	Available         bool    `json:"available"`
	Synchronized      bool    `json:"synchronized"`
	ReferenceID       string  `json:"referenceId,omitempty"`
	ReferenceName     string  `json:"referenceName,omitempty"`
	Stratum           int     `json:"stratum"`
	RefTimeUnix       float64 `json:"refTimeUnix"`
	SystemTimeSec     float64 `json:"systemTimeSec"`
	OffsetMs          float64 `json:"offsetMs"`
	LastOffsetSec     float64 `json:"lastOffsetSec"`
	RMSOffsetSec      float64 `json:"rmsOffsetSec"`
	FrequencyPPM      float64 `json:"frequencyPpm"`
	ResidualFreqPPM   float64 `json:"residualFreqPpm"`
	SkewPPM           float64 `json:"skewPpm"`
	RootDelaySec      float64 `json:"rootDelaySec"`
	RootDispersionSec float64 `json:"rootDispersionSec"`
	UpdateIntervalSec float64 `json:"updateIntervalSec"`
	LeapStatus        string  `json:"leapStatus,omitempty"`
	Reason            string  `json:"reason,omitempty"`
}

// KnetPeerState represents one peer entry reported for a Corosync knet link.
type KnetPeerState struct {
	NodeID    int      `json:"nodeId"`
	State     string   `json:"state"`
	Connected bool     `json:"connected"`
	Localhost bool     `json:"localhost"`
	RTTMs     *float64 `json:"rttMs,omitempty"`
	LossPct   *float64 `json:"lossPct,omitempty"`
}

// KnetLinkStatus represents one Corosync knet/ring link parsed from `corosync-cfgtool -s`.
type KnetLinkStatus struct {
	LinkID      int             `json:"linkId"`
	Transport   string          `json:"transport,omitempty"`
	LocalNodeID int             `json:"localNodeId,omitempty"`
	Address     string          `json:"address,omitempty"`
	State       string          `json:"state"`
	Healthy     bool            `json:"healthy"`
	Peers       []KnetPeerState `json:"peers,omitempty"`
	RTTMs       *float64        `json:"rttMs,omitempty"`
	LossPct     *float64        `json:"lossPct,omitempty"`
}

// EtcdMetricSample captures a low-cardinality subset of etcd /metrics exposition values.
type EtcdMetricSample struct {
	DBTotalSizeBytes   int64    `json:"dbTotalSizeBytes"`
	DBSizeInUseBytes   int64    `json:"dbSizeInUseBytes"`
	QuotaBackendBytes  int64    `json:"quotaBackendBytes"`
	DBQuotaRatio       *float64 `json:"dbQuotaRatio,omitempty"`
	WALFsyncP99Sec     *float64 `json:"walFsyncP99Sec,omitempty"`
	WALFsyncSumSec     float64  `json:"walFsyncSumSec"`
	WALFsyncCount      uint64   `json:"walFsyncCount"`
	LeaderChangesTotal uint64   `json:"leaderChangesTotal"`
	HasLeader          *bool    `json:"hasLeader,omitempty"`
	MetricsSeen        int      `json:"metricsSeen"`
}

// ParseChronyTracking parses one CSV line emitted by `chronyc -c tracking`.
func ParseChronyTracking(csvLine string) (ChronyTracking, error) {
	line := firstNonEmptyLine(csvLine)
	if line == "" {
		return ChronyTracking{}, errors.New("chrony tracking output is empty")
	}

	r := csv.NewReader(strings.NewReader(line))
	r.FieldsPerRecord = -1
	fields, err := r.Read()
	if err != nil {
		return ChronyTracking{}, fmt.Errorf("parse chrony csv: %w", err)
	}
	if len(fields) < 14 {
		return ChronyTracking{}, fmt.Errorf("expected at least 14 chrony csv fields, got %d", len(fields))
	}

	stratum, err := strconv.Atoi(strings.TrimSpace(fields[2]))
	if err != nil || stratum < 0 || stratum > 16 {
		return ChronyTracking{}, fmt.Errorf("invalid chrony stratum %q", fields[2])
	}
	refTime, err := parseFiniteFloat(fields[3], "refTimeUnix")
	if err != nil {
		return ChronyTracking{}, err
	}
	sysTime, err := parseFiniteFloat(fields[4], "systemTimeSec")
	if err != nil {
		return ChronyTracking{}, err
	}
	lastOffset, err := parseFiniteFloat(fields[5], "lastOffsetSec")
	if err != nil {
		return ChronyTracking{}, err
	}
	rmsOffset, err := parseFiniteFloat(fields[6], "rmsOffsetSec")
	if err != nil {
		return ChronyTracking{}, err
	}
	freqPPM, err := parseFiniteFloat(fields[7], "frequencyPpm")
	if err != nil {
		return ChronyTracking{}, err
	}
	residualFreq, err := parseFiniteFloat(fields[8], "residualFreqPpm")
	if err != nil {
		return ChronyTracking{}, err
	}
	skewPPM, err := parseFiniteFloat(fields[9], "skewPpm")
	if err != nil {
		return ChronyTracking{}, err
	}
	rootDelay, err := parseFiniteFloat(fields[10], "rootDelaySec")
	if err != nil {
		return ChronyTracking{}, err
	}
	rootDisp, err := parseFiniteFloat(fields[11], "rootDispersionSec")
	if err != nil {
		return ChronyTracking{}, err
	}
	updateInterval, err := parseFiniteFloat(fields[12], "updateIntervalSec")
	if err != nil {
		return ChronyTracking{}, err
	}

	leapStatus := strings.TrimSpace(fields[13])
	unsyncedLeap := strings.EqualFold(leapStatus, "Not synchronised") || strings.EqualFold(leapStatus, "Not synchronized")
	synchronized := stratum > 0 && stratum < 16 && !unsyncedLeap

	return ChronyTracking{
		Available:         true,
		Synchronized:      synchronized,
		ReferenceID:       strings.TrimSpace(fields[0]),
		ReferenceName:     strings.TrimSpace(fields[1]),
		Stratum:           stratum,
		RefTimeUnix:       refTime,
		SystemTimeSec:     sysTime,
		OffsetMs:          sysTime * 1000.0,
		LastOffsetSec:     lastOffset,
		RMSOffsetSec:      rmsOffset,
		FrequencyPPM:      freqPPM,
		ResidualFreqPPM:   residualFreq,
		SkewPPM:           skewPPM,
		RootDelaySec:      rootDelay,
		RootDispersionSec: rootDisp,
		UpdateIntervalSec: updateInterval,
		LeapStatus:        leapStatus,
	}, nil
}

// ProbeChronyTracking executes `chronyc -c tracking` without a shell and fails closed when unavailable.
func ProbeChronyTracking() ChronyTracking {
	return ProbeChronyTrackingContext(context.Background())
}

// ProbeChronyTrackingContext executes `chronyc -c tracking` with caller cancellation and fails closed when unavailable.
func ProbeChronyTrackingContext(ctx context.Context) ChronyTracking {
	return probeChronyTrackingWith(ctx, executil.RunBoundedProbeErr)
}

func probeChronyTrackingWith(ctx context.Context, run boundedProbeFunc) ChronyTracking {
	if ctx == nil {
		ctx = context.Background()
	}
	out, err := run(ctx, clusterTelemetryTimeout, "chronyc", "-c", "tracking")
	if err != nil {
		return ChronyTracking{Available: false, Reason: "chronyc tracking unavailable"}
	}
	parsed, parseErr := ParseChronyTracking(out)
	if parseErr != nil {
		return ChronyTracking{Available: false, Reason: parseErr.Error()}
	}
	return parsed
}

// ParseCorosyncCfgtool parses `corosync-cfgtool -s` output into structured knet/ring link records.
func ParseCorosyncCfgtool(out string) []KnetLinkStatus {
	links := make([]KnetLinkStatus, 0)
	var cur *KnetLinkStatus
	localNodeID := 0
	globalTransport := ""

	flush := func() {
		if cur == nil {
			return
		}
		finalizeKnetLink(cur)
		links = append(links, *cur)
		cur = nil
	}

	for _, rawLine := range strings.Split(out, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" {
			continue
		}
		lower := strings.ToLower(line)

		if strings.HasPrefix(lower, "local node id ") {
			localNodeID, globalTransport = parseCorosyncHeader(line)
			continue
		}

		if strings.HasPrefix(lower, "link id ") || strings.HasPrefix(lower, "ring id ") {
			flush()
			linkID, transport := parseLinkHeader(line, globalTransport)
			cur = &KnetLinkStatus{
				LinkID:      linkID,
				Transport:   transport,
				LocalNodeID: localNodeID,
				Peers:       make([]KnetPeerState, 0),
			}
			continue
		}

		if cur == nil {
			continue
		}

		if peer, ok := parseKnetPeerLine(line); ok {
			cur.Peers = append(cur.Peers, peer)
			continue
		}

		if key, val, ok := splitKeyValueLine(line); ok {
			switch strings.ToLower(key) {
			case "addr", "id":
				cur.Address = val
			case "status":
				if val != "" {
					cur.State = val
					cur.Healthy = strings.Contains(strings.ToLower(val), "active with no faults")
				}
			case "rtt", "latency":
				if v, ok := parseMetricWithUnit(val, "ms"); ok && v >= 0 {
					cur.RTTMs = &v
				}
			case "loss":
				if v, ok := parseMetricWithUnit(val, "%"); ok && v >= 0 && v <= 100 {
					cur.LossPct = &v
				}
			}
		}
	}
	flush()
	return links
}

// ProbeKnetLinks executes `corosync-cfgtool -s` without a shell and fails closed on error.
func ProbeKnetLinks() ([]KnetLinkStatus, error) {
	return ProbeKnetLinksContext(context.Background())
}

// ProbeKnetLinksContext executes `corosync-cfgtool -s` with caller cancellation and fails closed on error.
func ProbeKnetLinksContext(ctx context.Context) ([]KnetLinkStatus, error) {
	return probeKnetLinksWith(ctx, executil.RunBoundedProbeErr)
}

func probeKnetLinksWith(ctx context.Context, run boundedProbeFunc) ([]KnetLinkStatus, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	out, err := run(ctx, clusterTelemetryTimeout, "corosync-cfgtool", "-s")
	if err != nil && errors.Is(err, exec.ErrNotFound) {
		out, err = run(ctx, clusterTelemetryTimeout, "/usr/sbin/corosync-cfgtool", "-s")
	}
	if err != nil {
		return []KnetLinkStatus{}, fmt.Errorf("corosync-cfgtool unavailable: %w", err)
	}
	return ParseCorosyncCfgtool(out), nil
}

// ParseEtcdMetrics extracts a bounded subset of etcd Prometheus exposition metrics.
func ParseEtcdMetrics(promText string) EtcdMetricSample {
	sample := EtcdMetricSample{}
	buckets := make(map[float64]float64)
	var infCount float64
	hasInf := false

	for _, rawLine := range strings.Split(promText, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		name, labelsRaw, valRaw, ok := splitPromSample(line)
		if !ok {
			continue
		}
		val, err := parseFiniteFloat(valRaw, name)
		if err != nil {
			continue
		}

		switch name {
		case "etcd_mvcc_db_total_size_in_bytes":
			if iv, ok := safeNonNegInt64(val); ok {
				sample.DBTotalSizeBytes = iv
				sample.MetricsSeen++
			}
		case "etcd_mvcc_db_total_size_in_use_in_bytes":
			if iv, ok := safeNonNegInt64(val); ok {
				sample.DBSizeInUseBytes = iv
				sample.MetricsSeen++
			}
		case "etcd_server_quota_backend_bytes":
			if iv, ok := safeNonNegInt64(val); ok {
				sample.QuotaBackendBytes = iv
				sample.MetricsSeen++
			}
		case "etcd_disk_wal_fsync_duration_seconds_bucket":
			le, ok := parsePromLabelLE(labelsRaw)
			if !ok || val < 0 {
				continue
			}
			if math.IsInf(le, 1) {
				infCount = val
				hasInf = true
			} else {
				buckets[le] = val
			}
			sample.MetricsSeen++
		case "etcd_disk_wal_fsync_duration_seconds_sum":
			if val >= 0 {
				sample.WALFsyncSumSec = val
				sample.MetricsSeen++
			}
		case "etcd_disk_wal_fsync_duration_seconds_count":
			if uv, ok := safeNonNegUint64(val); ok {
				sample.WALFsyncCount = uv
				sample.MetricsSeen++
			}
		case "etcd_server_leader_changes_seen_total":
			if uv, ok := safeNonNegUint64(val); ok {
				sample.LeaderChangesTotal = uv
				sample.MetricsSeen++
			}
		case "etcd_server_has_leader":
			hasLeader := val >= 1
			sample.HasLeader = &hasLeader
			sample.MetricsSeen++
		}
	}

	if sample.QuotaBackendBytes > 0 {
		ratio := float64(sample.DBTotalSizeBytes) / float64(sample.QuotaBackendBytes)
		sample.DBQuotaRatio = &ratio
	}

	totalCount := float64(sample.WALFsyncCount)
	if hasInf && infCount > totalCount {
		totalCount = infCount
	}
	if p99, ok := computeHistogramQuantile(0.99, buckets, totalCount); ok {
		sample.WALFsyncP99Sec = &p99
	}

	return sample
}

func firstNonEmptyLine(raw string) string {
	for _, line := range strings.Split(raw, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed != "" {
			return trimmed
		}
	}
	return ""
}

func parseFiniteFloat(raw, field string) (float64, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0, fmt.Errorf("empty numeric value for %s", field)
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
		return 0, fmt.Errorf("invalid finite float for %s: %q", field, s)
	}
	return v, nil
}

func safeNonNegInt64(v float64) (int64, bool) {
	if v < 0 || v >= maxInt64FloatBound {
		return 0, false
	}
	return int64(v), true
}

func safeNonNegUint64(v float64) (uint64, bool) {
	if v < 0 || v >= maxUint64FloatBound {
		return 0, false
	}
	return uint64(v), true
}

func parseCorosyncHeader(line string) (localNodeID int, transport string) {
	// Example: "Local node ID 1, transport knet"
	rest := line[len("Local node id "):]
	idPart, tail, _ := strings.Cut(rest, ",")
	if n, err := strconv.Atoi(strings.TrimSpace(idPart)); err == nil && n >= 0 {
		localNodeID = n
	}
	fields := strings.Fields(tail)
	for i := 0; i+1 < len(fields); i++ {
		if strings.EqualFold(fields[i], "transport") {
			transport = strings.TrimSpace(fields[i+1])
			break
		}
	}
	return localNodeID, transport
}

func parseLinkHeader(line, fallbackTransport string) (linkID int, transport string) {
	// Examples: "LINK ID 0 udp", "LINK ID 1", "RING ID 0"
	fields := strings.Fields(line)
	if len(fields) >= 3 {
		if n, err := strconv.Atoi(fields[2]); err == nil && n >= 0 {
			linkID = n
		}
	}
	if len(fields) >= 4 {
		transport = fields[3]
	} else {
		transport = fallbackTransport
	}
	return linkID, transport
}

func parseKnetPeerLine(line string) (KnetPeerState, bool) {
	// Examples:
	// "nodeid:          2:	connected"
	// "nodeid:          2:	connected (rtt: 0.42 ms, loss: 0.0%)"
	lower := strings.ToLower(line)
	if !strings.HasPrefix(lower, "nodeid") {
		return KnetPeerState{}, false
	}
	rest := strings.TrimSpace(line[len("nodeid"):])
	rest = strings.TrimPrefix(rest, ":")
	rest = strings.TrimSpace(rest)
	idStr, stateRaw, ok := strings.Cut(rest, ":")
	if !ok {
		return KnetPeerState{}, false
	}
	nodeID, err := strconv.Atoi(strings.TrimSpace(idStr))
	if err != nil || nodeID < 0 {
		return KnetPeerState{}, false
	}
	stateText := strings.TrimSpace(stateRaw)
	if stateText == "" {
		return KnetPeerState{}, false
	}

	primaryFields := strings.Fields(stateText)
	stateWord := strings.TrimRight(strings.ToLower(primaryFields[0]), ",;(")
	peer := KnetPeerState{
		NodeID:    nodeID,
		State:     stateWord,
		Localhost: stateWord == "localhost",
		Connected: stateWord == "connected" || stateWord == "localhost",
	}

	if rtt, ok := extractInlineMetric(stateText, "rtt", "ms"); ok && rtt >= 0 {
		peer.RTTMs = &rtt
	}
	if loss, ok := extractInlineMetric(stateText, "loss", "%"); ok && loss >= 0 && loss <= 100 {
		peer.LossPct = &loss
	}
	return peer, true
}

func splitKeyValueLine(line string) (key, val string, ok bool) {
	if eq := strings.IndexByte(line, '='); eq >= 0 {
		return strings.TrimSpace(line[:eq]), strings.TrimSpace(line[eq+1:]), true
	}
	if colon := strings.IndexByte(line, ':'); colon >= 0 {
		return strings.TrimSpace(line[:colon]), strings.TrimSpace(line[colon+1:]), true
	}
	return "", "", false
}

func parseMetricWithUnit(raw, unit string) (float64, bool) {
	s := strings.TrimSpace(raw)
	s = strings.TrimSuffix(strings.ToLower(s), strings.ToLower(unit))
	s = strings.Trim(s, " ,;()")
	v, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
		return 0, false
	}
	return v, true
}

func extractInlineMetric(text, key, unit string) (float64, bool) {
	// Tokenize around delimiters so "rtt" matches "rtt:" / "rtt=" cleanly without substring accidents.
	cleaned := strings.NewReplacer("(", " ", ")", " ", ",", " ", ";", " ").Replace(text)
	tokens := strings.Fields(cleaned)
	for i := range tokens {
		tokLower := strings.ToLower(tokens[i])
		if tokLower == key+":" || tokLower == key+"=" || tokLower == key {
			if i+1 < len(tokens) {
				if v, ok := parseMetricWithUnit(tokens[i+1], unit); ok {
					return v, true
				}
			}
			continue
		}
		prefixColon := key + ":"
		prefixEq := key + "="
		if strings.HasPrefix(tokLower, prefixColon) {
			if v, ok := parseMetricWithUnit(tokens[i][len(prefixColon):], unit); ok {
				return v, true
			}
		} else if strings.HasPrefix(tokLower, prefixEq) {
			if v, ok := parseMetricWithUnit(tokens[i][len(prefixEq):], unit); ok {
				return v, true
			}
		}
	}
	return 0, false
}

func finalizeKnetLink(link *KnetLinkStatus) {
	if len(link.Peers) == 0 {
		return
	}
	remoteTotal := 0
	remoteConnected := 0
	hasLocalhost := false
	var maxRTT float64
	hasRTT := false
	var maxLoss float64
	hasLoss := false

	for _, p := range link.Peers {
		if p.Localhost {
			hasLocalhost = true
			continue
		}
		remoteTotal++
		if p.Connected {
			remoteConnected++
		}
		if p.RTTMs != nil && (!hasRTT || *p.RTTMs > maxRTT) {
			maxRTT = *p.RTTMs
			hasRTT = true
		}
		if p.LossPct != nil && (!hasLoss || *p.LossPct > maxLoss) {
			maxLoss = *p.LossPct
			hasLoss = true
		}
	}

	if link.State == "" {
		switch {
		case remoteTotal > 0 && remoteConnected == remoteTotal:
			link.State = "connected"
			link.Healthy = true
		case remoteConnected > 0:
			link.State = "degraded"
			link.Healthy = false
		case hasLocalhost && remoteTotal == 0:
			link.State = "localhost"
			link.Healthy = true
		default:
			link.State = "disconnected"
			link.Healthy = false
		}
	}
	if link.RTTMs == nil && hasRTT {
		v := maxRTT
		link.RTTMs = &v
	}
	if link.LossPct == nil && hasLoss {
		v := maxLoss
		link.LossPct = &v
	}
}

func splitPromSample(line string) (name, labelsRaw, valueRaw string, ok bool) {
	braceStart := strings.IndexByte(line, '{')
	if braceStart == -1 {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			return "", "", "", false
		}
		return fields[0], "", fields[1], true
	}

	name = strings.TrimSpace(line[:braceStart])
	if name == "" {
		return "", "", "", false
	}
	inQuotes := false
	escaped := false
	braceEnd := -1
	for i := braceStart + 1; i < len(line); i++ {
		ch := line[i]
		if escaped {
			escaped = false
			continue
		}
		if ch == '\\' && inQuotes {
			escaped = true
			continue
		}
		if ch == '"' {
			inQuotes = !inQuotes
			continue
		}
		if ch == '}' && !inQuotes {
			braceEnd = i
			break
		}
	}
	if braceEnd == -1 {
		return "", "", "", false
	}
	labelsRaw = line[braceStart+1 : braceEnd]
	rest := strings.Fields(line[braceEnd+1:])
	if len(rest) == 0 {
		return "", "", "", false
	}
	return name, labelsRaw, rest[0], true
}

func parsePromLabelLE(labelsRaw string) (float64, bool) {
	i := 0
	n := len(labelsRaw)
	for i < n {
		for i < n && (labelsRaw[i] == ' ' || labelsRaw[i] == '\t' || labelsRaw[i] == ',') {
			i++
		}
		keyStart := i
		for i < n && labelsRaw[i] != '=' && labelsRaw[i] != ',' {
			i++
		}
		if i >= n || labelsRaw[i] != '=' {
			return 0, false
		}
		key := strings.TrimSpace(labelsRaw[keyStart:i])
		i++ // skip '='
		if i >= n || labelsRaw[i] != '"' {
			return 0, false
		}
		i++ // skip opening '"'
		var valBuf strings.Builder
		escaped := false
		closed := false
		for i < n {
			ch := labelsRaw[i]
			i++
			if escaped {
				valBuf.WriteByte(ch)
				escaped = false
				continue
			}
			if ch == '\\' {
				escaped = true
				continue
			}
			if ch == '"' {
				closed = true
				break
			}
			valBuf.WriteByte(ch)
		}
		if !closed {
			return 0, false
		}
		if key == "le" {
			val := strings.TrimSpace(valBuf.String())
			if val == "+Inf" || val == "Inf" {
				return math.Inf(1), true
			}
			f, err := strconv.ParseFloat(val, 64)
			if err != nil || math.IsNaN(f) || math.IsInf(f, -1) || f < 0 {
				return 0, false
			}
			return f, true
		}
	}
	return 0, false
}

func computeHistogramQuantile(q float64, finiteBuckets map[float64]float64, total float64) (float64, bool) {
	if len(finiteBuckets) == 0 || total <= 0 || math.IsNaN(total) || math.IsInf(total, 0) {
		return 0, false
	}
	type bucket struct {
		le    float64
		count float64
	}
	list := make([]bucket, 0, len(finiteBuckets))
	for le, count := range finiteBuckets {
		list = append(list, bucket{le: le, count: count})
	}
	sort.Slice(list, func(i, j int) bool { return list[i].le < list[j].le })

	rank := q * total
	if rank <= list[0].count {
		if list[0].count <= 0 {
			return 0, false
		}
		return list[0].le * (rank / list[0].count), true
	}
	for i := 1; i < len(list); i++ {
		if rank <= list[i].count {
			prev := list[i-1]
			cur := list[i]
			deltaCount := cur.count - prev.count
			if deltaCount <= 0 {
				return prev.le, true
			}
			return prev.le + (cur.le-prev.le)*((rank-prev.count)/deltaCount), true
		}
	}
	return list[len(list)-1].le, true
}
