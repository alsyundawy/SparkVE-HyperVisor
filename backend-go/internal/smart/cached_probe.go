// Package smart — 5m TTL + singleflight cached probing and helper RPC integration.
package smart

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"

	"github.com/sparkve/sparkved/internal/helperclient"
	"github.com/sparkve/sparkved/internal/helperproto"
)

// DefaultProbeCacheTTL is the default cache lifetime for host smartctl probes.
const DefaultProbeCacheTTL = 5 * time.Minute

const singleflightProbeTimeout = 30 * time.Second

// ProbeCache caches SMART health slices with a bounded TTL and coalesces concurrent callers via singleflight.
type ProbeCache struct {
	mu        sync.RWMutex
	ttl       time.Duration
	now       func() time.Time
	probe     func(context.Context) ([]DiskHealth, error)
	group     singleflight.Group
	expiresAt time.Time
	cached    []DiskHealth
	hasValue  bool
}

// NewProbeCache builds a ProbeCache with the given TTL and underlying probe function.
// Passing ttl <= 0 uses DefaultProbeCacheTTL; passing fn == nil uses ProbeHostDevices.
func NewProbeCache(ttl time.Duration, fn func(context.Context) ([]DiskHealth, error)) *ProbeCache {
	if ttl <= 0 {
		ttl = DefaultProbeCacheTTL
	}
	if fn == nil {
		fn = ProbeHostDevices
	}
	return &ProbeCache{
		ttl:   ttl,
		now:   time.Now,
		probe: fn,
	}
}

// Probe returns cached DiskHealth entries when fresh, or runs a single coalesced probe.
// Returned slices and pointer fields are cloned so callers cannot mutate cached state.
func (c *ProbeCache) Probe(ctx context.Context) ([]DiskHealth, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	now := c.now()
	c.mu.RLock()
	if c.hasValue && now.Before(c.expiresAt) {
		out := cloneDiskHealthSlice(c.cached)
		c.mu.RUnlock()
		return out, nil
	}
	c.mu.RUnlock()

	ch := c.group.DoChan("smart.probe", func() (any, error) {
		innerNow := c.now()
		c.mu.RLock()
		if c.hasValue && innerNow.Before(c.expiresAt) {
			out := cloneDiskHealthSlice(c.cached)
			c.mu.RUnlock()
			return out, nil
		}
		c.mu.RUnlock()

		probeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), singleflightProbeTimeout)
		defer cancel()
		disks, err := c.probe(probeCtx)
		if err != nil {
			return nil, err
		}
		stored := cloneDiskHealthSlice(disks)
		c.mu.Lock()
		c.cached = stored
		c.hasValue = true
		c.expiresAt = c.now().Add(c.ttl)
		c.mu.Unlock()
		return cloneDiskHealthSlice(stored), nil
	})

	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case res := <-ch:
		if res.Err != nil {
			return nil, res.Err
		}
		disks, ok := res.Val.([]DiskHealth)
		if !ok {
			return nil, errors.New("unexpected smart cache value type")
		}
		return cloneDiskHealthSlice(disks), nil
	}
}

// Invalidate drops any cached SMART probe result so the next Probe refreshes immediately.
func (c *ProbeCache) Invalidate() {
	c.mu.Lock()
	c.cached = nil
	c.hasValue = false
	c.expiresAt = time.Time{}
	c.mu.Unlock()
}

func cloneDiskHealthSlice(in []DiskHealth) []DiskHealth {
	if in == nil {
		return nil
	}
	out := make([]DiskHealth, len(in))
	for i, d := range in {
		cp := d
		if d.TemperatureC != nil {
			v := *d.TemperatureC
			cp.TemperatureC = &v
		}
		if d.PowerOnHours != nil {
			v := *d.PowerOnHours
			cp.PowerOnHours = &v
		}
		if d.PercentageUsed != nil {
			v := *d.PercentageUsed
			cp.PercentageUsed = &v
		}
		if d.MediaErrors != nil {
			v := *d.MediaErrors
			cp.MediaErrors = &v
		}
		out[i] = cp
	}
	return out
}

var defaultProbeCache = NewProbeCache(DefaultProbeCacheTTL, ProbeHostDevices)

// ProbeHostDevicesCached runs local smartctl probing backed by a 5-minute TTL + singleflight cache.
func ProbeHostDevicesCached(ctx context.Context) ([]DiskHealth, error) {
	return defaultProbeCache.Probe(ctx)
}

// ProbeHostDevicesViaHelper calls sparkved-helper's cached smart.probe RPC.
// Direct local probing is used only if the helper socket is unavailable and SPARKVE_DIRECT_SMART=1.
func ProbeHostDevicesViaHelper(ctx context.Context) ([]DiskHealth, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	var disks []DiskHealth
	err := helperclient.New("", 0).Call(ctx, helperproto.MethodSmartProbe, struct{}{}, &disks)
	if err == nil {
		return disks, nil
	}
	if errors.Is(err, helperclient.ErrHelperUnavailable) && os.Getenv("SPARKVE_DIRECT_SMART") == "1" {
		return ProbeHostDevicesCached(ctx)
	}
	if strings.Contains(err.Error(), "NOT_CONFIGURED") || strings.Contains(err.Error(), "SMART_UNAVAILABLE") {
		return nil, fmt.Errorf("%w: %v", ErrSmartUnavailable, err)
	}
	return nil, err
}
