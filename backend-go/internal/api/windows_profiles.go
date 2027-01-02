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
	{ID: "prof-a", Code: "A", Name: "Windows 10 / 11 Desktop", CPU: "x86-64-v3 + Hyper-V", Storage: "vioscsi + discard", Network: "NetKVM mq", Ballooning: "enabled"},
	{ID: "prof-b", Code: "B", Name: "Windows 11 Security / VBS", CPU: "x86-64-v3 + Hyper-V", Storage: "vioscsi + OVMF SB + vTPM 2.0", Network: "NetKVM mq", Ballooning: "enabled"},
	{ID: "prof-c", Code: "C", Name: "Windows Server Standard", CPU: "x86-64-v3 + Hyper-V", Storage: "vioscsi + discard", Network: "NetKVM mq", Ballooning: "enabled"},
	{ID: "prof-d", Code: "D", Name: "Active Directory / Domain Controller", CPU: "x86-64-v3 (no host-time skew)", Storage: "vioscsi writeback=off", Network: "NetKVM", Ballooning: "disabled"},
	{ID: "prof-e", Code: "E", Name: "IIS / Web Application Server", CPU: "host-passthrough or v3", Storage: "vioscsi + iothread", Network: "NetKVM mq", Ballooning: "enabled"},
	{ID: "prof-f", Code: "F", Name: "File & Print Server", CPU: "x86-64-v3", Storage: "vioscsi multi-disk", Network: "NetKVM mq", Ballooning: "enabled"},
	{ID: "prof-g", Code: "G", Name: "RDS / VDI Session Host", CPU: "x86-64-v3 + Hyper-V", Storage: "vioscsi", Network: "NetKVM mq", Ballooning: "enabled"},
	{ID: "prof-h", Code: "H", Name: "GPU / VFIO Workstation", CPU: "host-passthrough", Storage: "vioscsi NVMe", Network: "NetKVM mq", Ballooning: "disabled"},
	{ID: "prof-i", Code: "I", Name: "SQL Server / Database", CPU: "host or v3 + NUMA pin", Storage: "vioscsi io_uring cache=none", Network: "NetKVM mq", Ballooning: "disabled"},
	{ID: "prof-j", Code: "J", Name: "Backup / VSS Staging Node", CPU: "x86-64-v3", Storage: "vioscsi + qemu-ga", Network: "NetKVM mq", Ballooning: "disabled"},
	{ID: "prof-k", Code: "K", Name: "Windows Server Core / Minimal", CPU: "x86-64-v3", Storage: "vioscsi", Network: "NetKVM", Ballooning: "enabled"},
	{ID: "prof-l", Code: "L", Name: "Legacy EOL Windows (Isolated)", CPU: "kvm64 / pc-i440fx", Storage: "IDE / LSI SCSI", Network: "e1000 (legacy — isolated VLAN only; CVE-2026-144214)", Ballooning: "disabled"},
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
