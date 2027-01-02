// Package agent collects live Linux host, cluster, storage, and peer telemetry.
package agent

import (
	"context"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"
)

// HostZFSPool represents real observed OpenZFS pool metrics from `zpool list -Hp`.
type HostZFSPool struct {
	Name      string `json:"name"`
	SizeBytes int64  `json:"sizeBytes"`
	Alloc     int64  `json:"allocBytes"`
	FreeBytes int64  `json:"freeBytes"`
	Health    string `json:"health"`
}

var (
	zfsCacheMu  sync.Mutex
	zfsCacheVal []HostZFSPool
	zfsCacheAt  time.Time
)

// ProbeZFSPools reads real OpenZFS pools with constant argv and a 30s TTL cache.
// Returns an empty slice when zpool is absent or unprivileged — never fabricates pools.
func ProbeZFSPools() []HostZFSPool {
	zfsCacheMu.Lock()
	defer zfsCacheMu.Unlock()
	if time.Since(zfsCacheAt) < 30*time.Second && zfsCacheVal != nil {
		out := make([]HostZFSPool, len(zfsCacheVal))
		copy(out, zfsCacheVal)
		return out
	}

	zfsCacheAt = time.Now()
	zfsCacheVal = make([]HostZFSPool, 0)
	if _, err := exec.LookPath("zpool"); err != nil {
		return []HostZFSPool{}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	raw, err := exec.CommandContext(ctx, "zpool", "list", "-Hp", "-o", "name,size,alloc,free,health").Output()
	if err != nil {
		return []HostZFSPool{}
	}
	parsed := ParseZPoolListOutput(string(raw))
	zfsCacheVal = parsed
	out := make([]HostZFSPool, len(parsed))
	copy(out, parsed)
	return out
}

// ParseZPoolListOutput parses tab-separated `zpool list -Hp -o name,size,alloc,free,health`.
func ParseZPoolListOutput(raw string) []HostZFSPool {
	pools := make([]HostZFSPool, 0)
	for _, line := range strings.Split(strings.TrimSpace(raw), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 5 {
			continue
		}
		size, err1 := strconv.ParseInt(fields[1], 10, 64)
		alloc, err2 := strconv.ParseInt(fields[2], 10, 64)
		free, err3 := strconv.ParseInt(fields[3], 10, 64)
		if err1 != nil || err2 != nil || err3 != nil || size < 0 || alloc < 0 || free < 0 {
			continue
		}
		pools = append(pools, HostZFSPool{
			Name:      fields[0],
			SizeBytes: size,
			Alloc:     alloc,
			FreeBytes: free,
			Health:    fields[4],
		})
	}
	return pools
}
