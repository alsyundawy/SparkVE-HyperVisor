package kvm

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestProbeCapabilitiesSafeOnAllHosts(t *testing.T) {
	defaultCaps := ProbeCapabilities("")
	if defaultCaps.DevicePath != DefaultKVMDevice {
		t.Fatalf("expected default DevicePath %q, got %q", DefaultKVMDevice, defaultCaps.DevicePath)
	}
	if defaultCaps.Arch != runtime.GOARCH {
		t.Fatalf("expected Arch %q, got %q", runtime.GOARCH, defaultCaps.Arch)
	}
	if runtime.GOOS != "linux" {
		if defaultCaps.Available || defaultCaps.APIVersion != 0 || !strings.Contains(defaultCaps.Reason, "Linux") {
			t.Fatalf("expected honest non-Linux unavailable stub, got %+v", defaultCaps)
		}
	} else {
		if defaultCaps.Available && (defaultCaps.APIVersion != 12 || defaultCaps.Reason != "") {
			t.Fatalf("expected APIVersion=12 and empty Reason when Available=true, got %+v", defaultCaps)
		}
		if !defaultCaps.Available && defaultCaps.Reason == "" {
			t.Fatalf("expected non-empty Reason when Available=false, got %+v", defaultCaps)
		}
	}

	missing := ProbeCapabilities(filepath.Join(t.TempDir(), "does-not-exist-kvm"))
	if missing.Available || missing.APIVersion != 0 || missing.Reason == "" {
		t.Fatalf("expected unavailable result for missing device, got %+v", missing)
	}

	rel := ProbeCapabilities("../relative/kvm")
	if rel.Available || rel.Reason == "" {
		t.Fatalf("expected unavailable result for relative path, got %+v", rel)
	}

	tmpDir := t.TempDir()
	dirCaps := ProbeCapabilities(tmpDir)
	if dirCaps.Available || dirCaps.Reason == "" {
		t.Fatalf("expected unavailable result for directory path, got %+v", dirCaps)
	}

	regular := filepath.Join(tmpDir, "not-a-kvm-device")
	if err := os.WriteFile(regular, []byte("plain"), 0o600); err != nil {
		t.Fatal(err)
	}
	fileCaps := ProbeCapabilities(regular)
	if fileCaps.Available || fileCaps.APIVersion != 0 || fileCaps.Reason == "" {
		t.Fatalf("expected unavailable result for non-KVM regular file, got %+v", fileCaps)
	}
}
