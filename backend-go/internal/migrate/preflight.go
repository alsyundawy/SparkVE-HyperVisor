// Package migrate evaluates pre-migration compatibility and builds TLS-only libvirt migration URIs.
package migrate

import (
	"errors"
	"fmt"
	"net"
	"strings"
)

// PreflightRequest describes source VM requirements and destination node capacity.
type PreflightRequest struct {
	VMName            string   `json:"vmName"`
	SourceNode        string   `json:"sourceNode"`
	DestNode          string   `json:"destNode"`
	VCPUs             int      `json:"vcpus"`
	MemoryGB          float64  `json:"memoryGb"`
	DestFreeMemoryGB  float64  `json:"destFreeMemoryGb"`
	DestCPUCores      int      `json:"destCpuCores"`
	RequiredCPUFlags  []string `json:"requiredCpuFlags"`
	DestCPUFlags      []string `json:"destCpuFlags"`
	SharedStorage     bool     `json:"sharedStorage"`
	HasPassthroughDev bool     `json:"hasPassthroughDev"`
}

// PreflightResult details compatibility checks and chosen transfer strategy.
type PreflightResult struct {
	Allowed         bool     `json:"allowed"`
	NeedsBlockCopy  bool     `json:"needsBlockCopy"`
	TransferMode    string   `json:"transferMode"`
	Blockers        []string `json:"blockers"`
	MissingCPUFlags []string `json:"missingCpuFlags,omitempty"`
}

// EvaluatePreflight verifies CPU flags, memory, passthrough devices, and storage strategy.
func EvaluatePreflight(req PreflightRequest) PreflightResult {
	res := PreflightResult{
		Allowed:      true,
		TransferMode: "live-tls-precopy",
		Blockers:     make([]string, 0),
	}
	if strings.TrimSpace(req.SourceNode) == strings.TrimSpace(req.DestNode) {
		res.Blockers = append(res.Blockers, "source and destination node must differ")
	}
	if req.HasPassthroughDev {
		res.Blockers = append(res.Blockers, "PCI/VFIO passthrough device attached; live migration unsupported")
	}
	if req.MemoryGB > req.DestFreeMemoryGB {
		res.Blockers = append(res.Blockers, fmt.Sprintf("insufficient destination memory (need %.1f GiB, free %.1f GiB)", req.MemoryGB, req.DestFreeMemoryGB))
	}
	if req.VCPUs > req.DestCPUCores && req.DestCPUCores > 0 {
		res.Blockers = append(res.Blockers, "vm vCPUs exceed destination host core count")
	}
	flagSet := make(map[string]bool, len(req.DestCPUFlags))
	for _, f := range req.DestCPUFlags {
		flagSet[strings.ToLower(strings.TrimSpace(f))] = true
	}
	for _, need := range req.RequiredCPUFlags {
		low := strings.ToLower(strings.TrimSpace(need))
		if low != "" && !flagSet[low] {
			res.MissingCPUFlags = append(res.MissingCPUFlags, low)
		}
	}
	if len(res.MissingCPUFlags) > 0 {
		res.Blockers = append(res.Blockers, "destination host missing required CPU feature flags")
	}
	if !req.SharedStorage {
		res.NeedsBlockCopy = true
		res.TransferMode = "live-tls-block-mirror"
	}
	res.Allowed = len(res.Blockers) == 0
	return res
}

// BuildTLSURI returns a strict encrypted qemu+tls:// migration URI (plaintext tcp:// is forbidden).
func BuildTLSURI(destHost string, port int) (string, error) {
	host := strings.TrimSpace(destHost)
	if host == "" || strings.ContainsAny(host, "\r\n/@? #") {
		return "", errors.New("invalid destination host")
	}
	if port == 0 {
		port = 16514
	}
	if port < 1 || port > 65535 {
		return "", errors.New("invalid migration port")
	}
	return fmt.Sprintf("qemu+tls://%s/system", net.JoinHostPort(host, fmt.Sprintf("%d", port))), nil
}
