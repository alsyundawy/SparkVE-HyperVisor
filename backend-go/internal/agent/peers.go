// Package agent collects live Linux host, cluster, storage, and peer telemetry.
package agent

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	peerTransitionWindow = time.Hour
	maxPeerTransitions   = 32
)

// PeerProbeStat records real observed peer telemetry probe health, latency, and flapping transitions.
type PeerProbeStat struct {
	Endpoint    string    `json:"endpoint"`
	Hostname    string    `json:"hostname,omitempty"`
	Reachable   bool      `json:"reachable"`
	LatencyMs   float64   `json:"latencyMs,omitempty"`
	Transitions int       `json:"transitions"`
	TLSMode     string    `json:"tlsMode,omitempty"`
	Error       string    `json:"error,omitempty"`
	CheckedAt   time.Time `json:"checkedAt"`
}

type peerHistory struct {
	initialized bool
	lastOK      bool
	transitions []time.Time
	stat        PeerProbeStat
}

var (
	peersCacheMu  sync.Mutex
	peersVal      []ClusterNodeView
	peersCacheKey string
	peersAt       time.Time
	peerHistMap   = make(map[string]*peerHistory)
)

// SnapshotPeerProbeStats returns a defensive, deterministically sorted copy of observed peer probe stats.
func SnapshotPeerProbeStats() []PeerProbeStat {
	peersCacheMu.Lock()
	defer peersCacheMu.Unlock()
	if len(peerHistMap) == 0 {
		return nil
	}
	now := time.Now().UTC()
	out := make([]PeerProbeStat, 0, len(peerHistMap))
	for _, h := range peerHistMap {
		st := h.stat
		st.Transitions = countRecentTransitions(h.transitions, now)
		out = append(out, st)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Endpoint < out[j].Endpoint
	})
	return out
}

func recordPeerProbeOutcome(ep, hostname string, reachable bool, latencyMs float64, tlsMode, errMsg string, now time.Time) {
	h, exists := peerHistMap[ep]
	if !exists {
		h = &peerHistory{}
		peerHistMap[ep] = h
	}
	if h.initialized && h.lastOK != reachable {
		h.transitions = append(h.transitions, now)
		if len(h.transitions) > maxPeerTransitions {
			h.transitions = h.transitions[len(h.transitions)-maxPeerTransitions:]
		}
	}
	h.initialized = true
	h.lastOK = reachable
	h.transitions = pruneTransitions(h.transitions, now)
	if hostname == "" {
		hostname = h.stat.Hostname
	}
	h.stat = PeerProbeStat{
		Endpoint:    ep,
		Hostname:    hostname,
		Reachable:   reachable,
		LatencyMs:   latencyMs,
		Transitions: len(h.transitions),
		TLSMode:     tlsMode,
		Error:       errMsg,
		CheckedAt:   now,
	}
}

func pruneTransitions(ts []time.Time, now time.Time) []time.Time {
	cutoff := now.Add(-peerTransitionWindow)
	idx := 0
	for idx < len(ts) && ts[idx].Before(cutoff) {
		idx++
	}
	if idx == 0 {
		return ts
	}
	return append([]time.Time(nil), ts[idx:]...)
}

func countRecentTransitions(ts []time.Time, now time.Time) int {
	cutoff := now.Add(-peerTransitionWindow)
	count := 0
	for _, t := range ts {
		if !t.Before(cutoff) {
			count++
		}
	}
	return count
}

func prunePeerHistory(active map[string]bool) {
	for ep := range peerHistMap {
		if !active[ep] {
			delete(peerHistMap, ep)
		}
	}
}

// ProbePeerNodes fetches live ClusterNodeView telemetry from configured SPARKVE_CLUSTER_PEERS
// (e.g. "https://10.200.0.102:8080,https://10.200.0.103:8080") using SPARKVE_CLUSTER_TOKEN.
// Supports TLS 1.3 mTLS via SPARKVE_ETCD_{CA,CERT,KEY}_FILE and optional CRL via SPARKVE_PEER_CRL_FILE
// (falling back to SPARKVE_ETCD_CRL_FILE). Only loopback/RFC1918 IP literals (and optional
// SPARKVE_CLUSTER_ALLOWED_HOSTS entries) with explicit numeric ports are dialed (no redirects, no DNS).
func ProbePeerNodes() []ClusterNodeView {
	rawPeers := strings.TrimSpace(os.Getenv("SPARKVE_CLUSTER_PEERS"))
	tok := strings.TrimSpace(os.Getenv("SPARKVE_CLUSTER_TOKEN"))
	if rawPeers == "" || tok == "" {
		peersCacheMu.Lock()
		clear(peerHistMap)
		peersVal = nil
		peersCacheKey = ""
		peersAt = time.Time{}
		peersCacheMu.Unlock()
		return nil
	}

	tlsCfg, tlsEnv, tlsMode, tlsErr := loadClusterTLSConfig("peer")
	allowRaw := resolveAllowlistRaw("peer")
	cacheKey := rawPeers + "\x00" + tok + "\x00" + allowRaw + "\x00" + tlsEnv.fingerprint

	peersCacheMu.Lock()
	if peersCacheKey == cacheKey && time.Since(peersAt) < 5*time.Second && !peersAt.IsZero() {
		out := make([]ClusterNodeView, len(peersVal))
		copy(out, peersVal)
		peersCacheMu.Unlock()
		return out
	}
	peersCacheMu.Unlock()

	now := time.Now().UTC()
	allowlist, allowErr := parseClusterAllowlist(allowRaw)
	activeEndpoints := make(map[string]bool)
	targets := make([]clusterTarget, 0)

	type failedPeer struct {
		ep  string
		err string
	}
	var failed []failedPeer

	for _, part := range strings.Split(rawPeers, ",") {
		ep := strings.TrimRight(strings.TrimSpace(part), "/")
		if ep == "" {
			continue
		}
		activeEndpoints[ep] = true
		if tlsErr != nil {
			failed = append(failed, failedPeer{ep: ep, err: "TLS config error: " + tlsErr.Error()})
			continue
		}
		if allowErr != nil {
			failed = append(failed, failedPeer{ep: ep, err: "allowlist error: " + allowErr.Error()})
			continue
		}
		t, err := parseClusterTarget(ep, allowlist, tlsEnv.tlsConfigured)
		if err != nil {
			failed = append(failed, failedPeer{ep: ep, err: err.Error()})
			continue
		}
		targets = append(targets, t)
	}

	type peerOutcome struct {
		ep        string
		node      *ClusterNodeView
		hostname  string
		reachable bool
		latencyMs float64
		errMsg    string
	}
	outcomes := make([]peerOutcome, len(targets))
	var wg sync.WaitGroup

	for i, t := range targets {
		wg.Add(1)
		go func(idx int, target clusterTarget) {
			defer wg.Done()
			ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
			defer cancel()
			start := time.Now()
			// Use ?local=1 so bi-directional peer configs can never recurse across nodes.
			code, body, err := clusterGetJSON(ctx, target, tlsCfg, "/api/telemetry?local=1", tok, 256*1024)
			elapsedMs := float64(time.Since(start).Microseconds()) / 1000.0
			if err != nil {
				outcomes[idx] = peerOutcome{ep: target.raw, reachable: false, latencyMs: elapsedMs, errMsg: err.Error()}
				return
			}
			if code != http.StatusOK {
				outcomes[idx] = peerOutcome{ep: target.raw, reachable: false, latencyMs: elapsedMs, errMsg: http.StatusText(code)}
				return
			}
			var payload struct {
				Nodes []ClusterNodeView `json:"nodes"`
			}
			if json.Unmarshal(body, &payload) != nil || len(payload.Nodes) == 0 {
				outcomes[idx] = peerOutcome{ep: target.raw, reachable: false, latencyMs: elapsedMs, errMsg: "invalid peer telemetry payload"}
				return
			}
			node := payload.Nodes[0]
			outcomes[idx] = peerOutcome{
				ep:        target.raw,
				node:      &node,
				hostname:  node.Hostname,
				reachable: true,
				latencyMs: elapsedMs,
			}
		}(i, t)
	}
	wg.Wait()

	results := make([]ClusterNodeView, 0, len(targets))
	peersCacheMu.Lock()
	prunePeerHistory(activeEndpoints)
	for _, f := range failed {
		recordPeerProbeOutcome(f.ep, "", false, 0, tlsMode, f.err, now)
	}
	for _, o := range outcomes {
		recordPeerProbeOutcome(o.ep, o.hostname, o.reachable, o.latencyMs, tlsMode, o.errMsg, now)
		if o.reachable && o.node != nil {
			results = append(results, *o.node)
		}
	}
	peersCacheKey = cacheKey
	peersAt = time.Now()
	peersVal = make([]ClusterNodeView, len(results))
	copy(peersVal, results)
	peersCacheMu.Unlock()
	return results
}
