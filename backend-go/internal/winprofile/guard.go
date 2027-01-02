// Package winprofile enforces Windows OS firmware guardrails (A-H), Secure Boot/vTPM guards, and EOL VLAN isolation.
// These 8 OS-compatibility guard codes (A-H) are distinct from the 12 workload tuning profiles (A-L) returned by /api/windows/profiles.
package winprofile

import (
	"errors"
	"strings"
)

// Requirement specifies validated security and firmware guardrails for a Windows guest OS.
type Requirement struct {
	OSID               string `json:"osId"`
	Profile            string `json:"profile"`
	RequireSecureBoot  bool   `json:"requireSecureBoot"`
	RequireVTPM2       bool   `json:"requireVtpm2"`
	RequireUEFI        bool   `json:"requireUefi"`
	EOLLegacy          bool   `json:"eolLegacy"`
	IsolationWarning   string `json:"isolationWarning,omitempty"`
	HyperVEnlighten    bool   `json:"hypervEnlighten"`
	RecommendedNIC     string `json:"recommendedNic"`
	RecommendedStorage string `json:"recommendedStorage"`
}

var catalog = map[string]Requirement{
	"win11-26h2":       {OSID: "win11-26h2", Profile: "A", RequireSecureBoot: true, RequireVTPM2: true, RequireUEFI: true, HyperVEnlighten: true, RecommendedNIC: "virtio-net-pci", RecommendedStorage: "virtio-scsi"},
	"win11-24h2":       {OSID: "win11-24h2", Profile: "A", RequireSecureBoot: true, RequireVTPM2: true, RequireUEFI: true, HyperVEnlighten: true, RecommendedNIC: "virtio-net-pci", RecommendedStorage: "virtio-scsi"},
	"win10-22h2":       {OSID: "win10-22h2", Profile: "B", RequireSecureBoot: true, RequireVTPM2: false, RequireUEFI: true, EOLLegacy: true, IsolationWarning: "Windows 10 is EOL/legacy — isolate on restricted VLAN without direct WAN exposure", HyperVEnlighten: true, RecommendedNIC: "virtio-net-pci", RecommendedStorage: "virtio-scsi"},
	"win2025":          {OSID: "win2025", Profile: "C", RequireSecureBoot: true, RequireVTPM2: true, RequireUEFI: true, HyperVEnlighten: true, RecommendedNIC: "virtio-net-pci", RecommendedStorage: "virtio-scsi"},
	"win2022":          {OSID: "win2022", Profile: "D", RequireSecureBoot: true, RequireVTPM2: false, RequireUEFI: true, HyperVEnlighten: true, RecommendedNIC: "virtio-net-pci", RecommendedStorage: "virtio-scsi"},
	"win2019":          {OSID: "win2019", Profile: "E", RequireSecureBoot: true, RequireVTPM2: false, RequireUEFI: true, HyperVEnlighten: true, RecommendedNIC: "virtio-net-pci", RecommendedStorage: "virtio-scsi"},
	"win2016":          {OSID: "win2016", Profile: "F", RequireSecureBoot: false, RequireVTPM2: false, RequireUEFI: true, EOLLegacy: true, IsolationWarning: "Extended support only — isolate on restricted management VLAN", HyperVEnlighten: true, RecommendedNIC: "virtio-net-pci", RecommendedStorage: "virtio-scsi"},
	"win2012r2-legacy": {OSID: "win2012r2-legacy", Profile: "G", EOLLegacy: true, IsolationWarning: "EOL legacy OS — strict air-gapped or ACL-restricted VLAN mandatory; legacy non-VirtIO e1000e requires caution and host QEMU patch verification (prefer NetKVM/virtio-net when possible)", RecommendedNIC: "e1000e", RecommendedStorage: "sata"},
	"win7-legacy":      {OSID: "win7-legacy", Profile: "H", EOLLegacy: true, IsolationWarning: "EOL legacy OS — strict air-gapped or ACL-restricted VLAN mandatory; legacy e1000 is exposed to QEMU PHY loopback UAF (CVE-2026-144214) — isolate strictly and prefer NetKVM/virtio-net after setup", RecommendedNIC: "e1000", RecommendedStorage: "sata"},
}

// CheckRequest represents a candidate VM firmware/security configuration to validate.
type CheckRequest struct {
	OSID       string `json:"osId"`
	UEFI       bool   `json:"uefi"`
	SecureBoot bool   `json:"secureBoot"`
	VTPM2      bool   `json:"vtpm2"`
	VLAN       int    `json:"vlan"`
}

// CheckResult reports pass/fail status, blockers, warnings, and matched profile metadata.
type CheckResult struct {
	Allowed     bool        `json:"allowed"`
	Requirement Requirement `json:"requirement"`
	Blockers    []string    `json:"blockers"`
	Warnings    []string    `json:"warnings"`
}

// Validate rejects silent downgrades of Secure Boot / vTPM 2.0 / UEFI on modern Windows guests.
func Validate(req CheckRequest) (CheckResult, error) {
	id := strings.ToLower(strings.TrimSpace(req.OSID))
	spec, ok := catalog[id]
	if !ok {
		return CheckResult{}, errors.New("unknown windows osId profile")
	}
	res := CheckResult{
		Allowed:     true,
		Requirement: spec,
		Blockers:    make([]string, 0),
		Warnings:    make([]string, 0),
	}
	if spec.RequireUEFI && !req.UEFI {
		res.Blockers = append(res.Blockers, "UEFI firmware is required for "+id)
	}
	if spec.RequireSecureBoot && !req.SecureBoot {
		res.Blockers = append(res.Blockers, "Secure Boot cannot be disabled for "+id)
	}
	if spec.RequireVTPM2 && !req.VTPM2 {
		res.Blockers = append(res.Blockers, "vTPM 2.0 cannot be disabled for "+id)
	}
	if spec.EOLLegacy {
		res.Warnings = append(res.Warnings, spec.IsolationWarning)
		if req.VLAN == 0 {
			res.Warnings = append(res.Warnings, "assign a dedicated isolated VLAN ID (> 0) for legacy guest traffic")
		}
	}
	res.Allowed = len(res.Blockers) == 0
	return res, nil
}
