package api

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFirstLineBounded(t *testing.T) {
	got := firstLineBounded("first line\x1b[31m\nsecond line", 50)
	if strings.Contains(got, "\n") || strings.Contains(got, "\x1b") {
		t.Fatalf("expected sanitized single line, got %q", got)
	}
	if len(firstLineBounded(strings.Repeat("a", 80), 20)) != 23 {
		t.Fatalf("expected 20 chars + ellipsis")
	}
}

func TestProbeOrchestratorSummaryInstalledBinaryReportsActualError(t *testing.T) {
	dir := t.TempDir()
	fake := filepath.Join(dir, "vagrant")
	// Always exits 1 with a specific error message so LookPath succeeds but probe fails.
	if err := os.WriteFile(fake, []byte("#!/bin/sh\necho 'ruby load error' >&2\nexit 1\n"), 0o755); err != nil {
		t.Fatalf("write fake binary: %v", err)
	}
	t.Setenv("PATH", dir)
	avail, reason, source := probeOrchestratorSummary(context.Background(), "vagrant")
	if avail {
		t.Fatalf("expected unavailable for failing fake binary, got avail=true reason=%q", reason)
	}
	if strings.Contains(reason, "CLI not found in host PATH") {
		t.Fatalf("must not falsely report missing CLI when binary exists in PATH, got %q", reason)
	}
	if !strings.Contains(reason, "ruby load error") || source != "host-cli" {
		t.Fatalf("expected actual error message from host-cli, got reason=%q source=%q", reason, source)
	}
}

func TestFormatOrchContainersResultAllowsExtraDockerFields(t *testing.T) {
	payload := []byte(`{"kind":"docker","path":"/containers/json?all=1","data":[{"Id":"abcdef1234567890","Names":["/web-1"],"Status":"Up 2 hours","Image":"nginx:alpine","Labels":{"app":"web"}}]}`)
	out, ok := formatOrchContainersResult(payload)
	if !ok {
		t.Fatal("expected formatOrchContainersResult to accept extra docker fields")
	}
	if out != "abcdef123456\tweb-1\tUp 2 hours" {
		t.Fatalf("unexpected formatted output: %q", out)
	}
}

func TestProbeOrchestratorSummaryMissingBinaryReportsNotFound(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	avail, reason, _ := probeOrchestratorSummary(context.Background(), "kubernetes")
	if avail {
		t.Fatalf("expected unavailable when kubectl absent")
	}
	if !strings.Contains(reason, "kubectl CLI not found in host PATH") {
		t.Fatalf("expected honest missing-CLI reason, got %q", reason)
	}
}
