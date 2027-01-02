package executil

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestRunBoundedProbe(t *testing.T) {
	if ok, out := RunBoundedProbe(context.Background(), time.Second, ""); ok || out != "" {
		t.Fatalf("expected empty binary unavailable, got (%v, %q)", ok, out)
	}
	if ok, out := RunBoundedProbe(context.Background(), time.Second, "sparkve-nonexistent-binary-xyz"); ok || out != "" {
		t.Fatalf("expected missing binary unavailable, got (%v, %q)", ok, out)
	}
	ok, out := RunBoundedProbe(context.Background(), 0, "echo", "probe-ok")
	if !ok || out != "probe-ok" {
		t.Fatalf("expected echo probe output, got (%v, %q)", ok, out)
	}
	missing := filepath.Join(t.TempDir(), "does-not-exist")
	ok, out = RunBoundedProbe(context.Background(), 2*time.Second, "ls", missing)
	if ok || out == "" {
		t.Fatalf("expected false with stderr capture on non-zero exit, got (%v, %q)", ok, out)
	}
	start := time.Now()
	ok, _ = RunBoundedProbe(context.Background(), 100*time.Millisecond, "sleep", "5")
	if ok {
		t.Fatal("expected timed-out sleep probe to return false")
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("expected bounded probe timeout, took %s", elapsed)
	}
}

func TestRunBoundedProbeErr(t *testing.T) {
	if _, err := RunBoundedProbeErr(context.Background(), time.Second, ""); err == nil {
		t.Fatal("expected error for empty binary")
	}
	if _, err := RunBoundedProbeErr(context.Background(), time.Second, "sparkve-nonexistent-binary-xyz"); !errors.Is(err, exec.ErrNotFound) {
		t.Fatalf("expected exec.ErrNotFound, got %v", err)
	}
	out, err := RunBoundedProbeErr(context.Background(), time.Second, "echo", "ok")
	if err != nil || out != "ok" {
		t.Fatalf("expected success (ok, nil), got (%q, %v)", out, err)
	}

	missing := filepath.Join(t.TempDir(), "missing")
	out, err = RunBoundedProbeErr(context.Background(), 2*time.Second, "ls", missing)
	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) || out == "" {
		t.Fatalf("expected ExitError with output, got (%q, %v)", out, err)
	}

	// Non-executable file must fail closed rather than reporting available=true.
	noExec := filepath.Join(t.TempDir(), "not-exec")
	if writeErr := os.WriteFile(noExec, []byte("#!/bin/sh\necho hi\n"), 0o600); writeErr != nil {
		t.Fatal(writeErr)
	}
	if ok, _ := RunBoundedProbe(context.Background(), time.Second, noExec); ok {
		t.Fatal("expected non-executable probe target to return false")
	}
	if _, err := RunBoundedProbeErr(context.Background(), time.Second, noExec); err == nil {
		t.Fatal("expected non-executable probe target to return error")
	}

	// Timeout must surface context.DeadlineExceeded.
	if _, err := RunBoundedProbeErr(context.Background(), 100*time.Millisecond, "sleep", "5"); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected context.DeadlineExceeded on timeout, got %v", err)
	}

	// Pre-canceled context must fail closed.
	cCtx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := RunBoundedProbeErr(cCtx, time.Second, "echo", "never"); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
}

func TestLimitedBufferCapsOutput(t *testing.T) {
	buf := limitedBuffer{max: MaxProbeOutputBytes}
	chunk := []byte(strings.Repeat("a", MaxProbeOutputBytes+4096))
	n, err := buf.Write(chunk)
	if err != nil || n != len(chunk) {
		t.Fatalf("expected full logical write, got (%d, %v)", n, err)
	}
	n, err = buf.Write([]byte("extra"))
	if err != nil || n != 5 {
		t.Fatalf("expected capped follow-up write, got (%d, %v)", n, err)
	}
	if got := len(buf.String()); got != MaxProbeOutputBytes {
		t.Fatalf("expected %d bytes captured, got %d", MaxProbeOutputBytes, got)
	}
}
