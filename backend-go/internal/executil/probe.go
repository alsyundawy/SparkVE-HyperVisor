// Package executil provides bounded, shell-free subprocess probes for host discovery.
package executil

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"sync"
	"time"
)

const (
	// MaxProbeOutputBytes caps captured stdout+stderr bytes from bounded read-only probes.
	MaxProbeOutputBytes = 16 * 1024
	defaultProbeTimeout = 4 * time.Second
)

type limitedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
	max int
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	remaining := b.max - b.buf.Len()
	if remaining > 0 {
		chunk := p
		if len(chunk) > remaining {
			chunk = chunk[:remaining]
		}
		_, _ = b.buf.Write(chunk)
	}
	// Report full consumption so child processes do not encounter broken-pipe errors when capped.
	return len(p), nil
}

func (b *limitedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return strings.TrimSpace(b.buf.String())
}

// RunBoundedProbe resolves binary in PATH, executes it directly without a shell under timeout,
// and returns true only when execution succeeds with exit code 0, along with stdout+stderr
// truncated to 16 KiB.
func RunBoundedProbe(ctx context.Context, timeout time.Duration, binary string, args ...string) (available bool, output string) {
	out, err := RunBoundedProbeErr(ctx, timeout, binary, args...)
	return err == nil, out
}

// RunBoundedProbeErr resolves binary in PATH, executes it directly without a shell under timeout,
// and returns captured stdout+stderr (truncated to 16 KiB) plus any lookup, context, permission,
// or non-zero exit error.
func RunBoundedProbeErr(ctx context.Context, timeout time.Duration, binary string, args ...string) (string, error) {
	if strings.TrimSpace(binary) == "" || strings.ContainsRune(binary, 0) {
		return "", errors.New("probe binary name is empty or invalid")
	}
	path, err := exec.LookPath(binary)
	if err != nil {
		return "", fmt.Errorf("lookup %s: %w", binary, err)
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if timeout <= 0 {
		timeout = defaultProbeTimeout
	}
	cCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	// #nosec G204 -- callers pass constant binary names and fixed allowlisted read-only flags, zero shell.
	cmd := exec.CommandContext(cCtx, path, args...)
	cmd.WaitDelay = time.Second
	buf := limitedBuffer{max: MaxProbeOutputBytes}
	cmd.Stdout = &buf
	cmd.Stderr = &buf
	if runErr := cmd.Run(); runErr != nil {
		if ctxErr := cCtx.Err(); ctxErr != nil {
			return buf.String(), fmt.Errorf("probe %s: %w", binary, ctxErr)
		}
		return buf.String(), fmt.Errorf("probe %s: %w", binary, runErr)
	}
	return buf.String(), nil
}
