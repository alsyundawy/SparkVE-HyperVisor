// Package api implements the SparkVE-HyperVisor HTTP REST control-plane API.
package api

import (
	"net/http"

	"github.com/sparkve/sparkved/internal/rbac"
)

type windowsProfileSummary struct {
	ID         string `json:"id"`
	Code       string `json:"code"`
	Name       string `json:"name"`
	CPU        string `json:"cpu"`
	Storage    string `json:"storage"`
	Network    string `json:"network"`
	Ballooning string `json:"ballooning"`
}

var windowsProfileSummaries = []windowsProfileSummary{
	{ID: "prof-a", Code: "A", Name: "Windows Desktop General Purpose", CPU: "x86-64-v3 + Hyper-V", Storage: "vioscsi + io_uring + discard", Network: "NetKVM", Ballooning: "enabled"},
	{ID: "prof-b", Code: "B", Name: "Windows 10/11 Performance", CPU: "host-passthrough + Hyper-V", Storage: "vioscsi + io_uring + discard", Network: "NetKVM mq + vhost-net", Ballooning: "disabled"},
	{ID: "prof-c", Code: "C", Name: "Windows Server General Purpose", CPU: "x86-64-v3 + Hyper-V", Storage: "vioscsi + io_uring + discard", Network: "NetKVM mq + vhost-net", Ballooning: "enabled"},
	{ID: "prof-d", Code: "D", Name: "Windows Server Database", CPU: "baseline + vCPU pin", Storage: "vioscsi multi-IOThread writethrough", Network: "NetKVM mq + vhost-net", Ballooning: "disabled"},
	{ID: "prof-e", Code: "E", Name: "Windows Server Active Directory", CPU: "x86-64-v3 + Hyper-V", Storage: "vioscsi writethrough native", Network: "NetKVM", Ballooning: "disabled"},
	{ID: "prof-f", Code: "F", Name: "Windows Server File Server", CPU: "x86-64-v3 + Hyper-V", Storage: "vioscsi + io_uring + discard", Network: "NetKVM mq / SR-IOV", Ballooning: "cautious"},
	{ID: "prof-g", Code: "G", Name: "Windows Server RDS", CPU: "x86-64-v3 + Hyper-V", Storage: "vioscsi + io_uring + discard", Network: "NetKVM mq + vhost-net", Ballooning: "disabled"},
	{ID: "prof-h", Code: "H", Name: "Windows Server IIS", CPU: "x86-64-v3 + Hyper-V", Storage: "vioscsi + io_uring + discard", Network: "NetKVM mq + vhost-net", Ballooning: "enabled"},
	{ID: "prof-i", Code: "I", Name: "Windows Server SQL", CPU: "baseline + NUMA pin", Storage: "vioscsi per Data/Log/TempDB writethrough", Network: "NetKVM mq / SR-IOV", Ballooning: "disabled"},
	{ID: "prof-j", Code: "J", Name: "Windows Developer Workstation", CPU: "host-passthrough (nested opt-in)", Storage: "vioscsi / NVMe io_uring", Network: "NetKVM mq + vhost-net", Ballooning: "disabled"},
	{ID: "prof-k", Code: "K", Name: "Windows GPU Workstation", CPU: "host-passthrough + VFIO", Storage: "vioscsi IOThread io_uring", Network: "NetKVM mq / SR-IOV", Ballooning: "disabled"},
	{ID: "prof-l", Code: "L", Name: "Windows Legacy Compatibility", CPU: "x86-64-v2 (SeaBIOS)", Storage: "SATA / legacy fallback", Network: "e1000e isolated VLAN (avoid e1000 CVE-2026-144214)", Ballooning: "cautious"},
}

var virtioDrivers = []string{"viostor", "vioscsi", "NetKVM", "Balloon", "vioserial", "viorng", "qxldod", "virtiofs", "qemu-ga"}

func (s *Store) registerWindowsRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/windows/profiles", s.withPerm(rbac.ActionReadCluster, func(w http.ResponseWriter, _ *http.Request, _ tokenPrincipal) {
		writeJSON(w, http.StatusOK, map[string]any{
			"virtioWinVersion":   "0.1.302",
			"source":             "Fedora/Red Hat virtio-win catalog metadata",
			"benchmarksVerified": false,
			"profiles":           windowsProfileSummaries,
			"virtioDrivers":      virtioDrivers,
		})
	}))
}
