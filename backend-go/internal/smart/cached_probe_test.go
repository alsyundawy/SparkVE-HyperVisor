package smart

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sparkve/sparkved/internal/helperproto"
)

func TestProbeCacheTTLAndSingleflight(t *testing.T) {
	var calls atomic.Int32
	gate := make(chan struct{})
	temp := 40
	cache := NewProbeCache(5*time.Minute, func(_ context.Context) ([]DiskHealth, error) {
		n := calls.Add(1)
		if n == 1 {
			<-gate
		}
		v := temp
		return []DiskHealth{{Device: "/dev/nvme0n1", Healthy: true, TemperatureC: &v}}, nil
	})

	now := time.Unix(1700000000, 0)
	cache.mu.Lock()
	cache.now = func() time.Time { return now }
	cache.mu.Unlock()

	const workers = 6
	var wg sync.WaitGroup
	wg.Add(workers)
	errs := make(chan error, workers)
	for range workers {
		go func() {
			defer wg.Done()
			res, err := cache.Probe(context.Background())
			if err != nil {
				errs <- err
				return
			}
			if len(res) != 1 || res[0].TemperatureC == nil || *res[0].TemperatureC != 40 {
				errs <- errors.New("unexpected probe result")
				return
			}
			// Mutate returned pointer to confirm defensive cloning.
			*res[0].TemperatureC = 99
		}()
	}

	time.Sleep(25 * time.Millisecond)
	close(gate)
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("worker error: %v", err)
	}
	if calls.Load() != 1 {
		t.Fatalf("expected 1 coalesced call, got %d", calls.Load())
	}

	// Within TTL: returns cloned cached result without calling probe again.
	cached, err := cache.Probe(context.Background())
	if err != nil || *cached[0].TemperatureC != 40 || calls.Load() != 1 {
		t.Fatalf("expected unmutated cached hit, err=%v res=%+v calls=%d", err, cached, calls.Load())
	}

	// Advance past 5m TTL: refreshes.
	temp = 44
	cache.mu.Lock()
	now = now.Add(5*time.Minute + time.Second)
	cache.mu.Unlock()
	refreshed, err := cache.Probe(context.Background())
	if err != nil || *refreshed[0].TemperatureC != 44 || calls.Load() != 2 {
		t.Fatalf("expected refreshed probe after TTL, err=%v res=%+v calls=%d", err, refreshed, calls.Load())
	}
}

func TestProbeHostDevicesViaHelper(t *testing.T) {
	sock := filepath.Join(t.TempDir(), "helper.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatalf("listen unix: %v", err)
	}
	defer func() { _ = ln.Close() }()
	t.Setenv("SPARKVE_HELPER_SOCKET", sock)

	done := make(chan struct{})
	go func() {
		defer close(done)
		conn, acceptErr := ln.Accept()
		if acceptErr != nil {
			return
		}
		defer func() { _ = conn.Close() }()
		var req helperproto.Request
		if decErr := helperproto.DecodeStrict(conn, &req); decErr != nil {
			return
		}
		if req.Method != helperproto.MethodSmartProbe {
			return
		}
		res, _ := json.Marshal([]DiskHealth{{Device: "/dev/sda", Model: "SSD", Healthy: true}})
		resp, _ := json.Marshal(helperproto.Response{
			Version: helperproto.ProtocolVersion,
			ID:      req.ID,
			OK:      true,
			Result:  res,
		})
		_, _ = conn.Write(append(resp, '\n'))
	}()

	disks, err := ProbeHostDevicesViaHelper(context.Background())
	if err != nil || len(disks) != 1 || disks[0].Device != "/dev/sda" {
		t.Fatalf("unexpected helper smart probe result: err=%v disks=%+v", err, disks)
	}
	<-done
}
