// Package catalog exposes curated, non-proprietary reference catalogs (e.g. VirtIO-Win 0.1.302).
// SparkVE never redistributes Microsoft Windows ISOs or unsigned guest drivers.
package catalog

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// VirtIOWinVersion pins the curated upstream Fedora/Red Hat virtio-win release.
const VirtIOWinVersion = "0.1.302"

// VirtIODriverFamily describes one official signed driver family inside virtio-win.
type VirtIODriverFamily struct {
	Name        string `json:"name"`
	Purpose     string `json:"purpose"`
	INFPathHint string `json:"infPathHint"`
	RequiredFor string `json:"requiredFor"`
}

// VirtIOWinFamilies returns all 9 official driver families (including qxldod).
func VirtIOWinFamilies() []VirtIODriverFamily {
	return []VirtIODriverFamily{
		{Name: "viostor", Purpose: "VirtIO-BLK storage driver", INFPathHint: "viostor/w11/amd64/viostor.inf", RequiredFor: "virtio-blk boot"},
		{Name: "vioscsi", Purpose: "VirtIO-SCSI storage controller driver", INFPathHint: "vioscsi/w11/amd64/vioscsi.inf", RequiredFor: "virtio-scsi + discard/UNMAP"},
		{Name: "NetKVM", Purpose: "VirtIO paravirtual NIC driver", INFPathHint: "NetKVM/w11/amd64/netkvm.inf", RequiredFor: "high-throughput multiqueue NIC"},
		{Name: "Balloon", Purpose: "Memory ballooning driver", INFPathHint: "Balloon/w11/amd64/balloon.inf", RequiredFor: "dynamic RAM (disabled for SQL/AD)"},
		{Name: "vioserial", Purpose: "VirtIO serial transport driver", INFPathHint: "vioserial/w11/amd64/vioser.inf", RequiredFor: "QEMU Guest Agent channel"},
		{Name: "viorng", Purpose: "VirtIO entropy RNG driver", INFPathHint: "viorng/w11/amd64/viorng.inf", RequiredFor: "hardware-backed guest entropy"},
		{Name: "qxldod", Purpose: "QXL display-only driver", INFPathHint: "qxldod/w11/amd64/qxldod.inf", RequiredFor: "SPICE/QXL display resolution"},
		{Name: "virtiofs", Purpose: "Shared host filesystem driver", INFPathHint: "viofs/w11/amd64/viofs.inf", RequiredFor: "virtiofs host shares"},
		{Name: "qemu-ga", Purpose: "QEMU Guest Agent MSI", INFPathHint: "guest-agent/qemu-ga-x86_64.msi", RequiredFor: "freeze/thaw snapshots & telemetry"},
	}
}

// VerifyFileSHA256 verifies filename inside baseDir (via os.OpenRoot) matches expectedHex.
func VerifyFileSHA256(baseDir, filename, expectedHex string) (string, error) {
	if strings.Contains(filename, "/") || strings.Contains(filename, "\\") || strings.Contains(filename, "..") || filename == "" {
		return "", errors.New("invalid filename")
	}
	want := strings.ToLower(strings.TrimSpace(expectedHex))
	if len(want) != 64 {
		return "", errors.New("expected SHA-256 hex digest must be 64 characters")
	}
	root, err := os.OpenRoot(filepath.Clean(baseDir))
	if err != nil {
		return "", err
	}
	defer func() { _ = root.Close() }()

	f, err := root.Open(filename)
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()

	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	got := hex.EncodeToString(h.Sum(nil))
	if got != want {
		return got, errors.New("SHA-256 checksum mismatch")
	}
	return got, nil
}
