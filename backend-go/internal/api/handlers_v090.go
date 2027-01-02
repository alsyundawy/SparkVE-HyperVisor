// Package api — v0.9.0 WebSocket console relay, VFIO XML generator, tenant quota/showback API & read-only network dry-run diff.
package api

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/sparkve/sparkved/internal/console"
	"github.com/sparkve/sparkved/internal/iommu"
	"github.com/sparkve/sparkved/internal/netapply"
	"github.com/sparkve/sparkved/internal/rbac"
	"github.com/sparkve/sparkved/internal/tenant"
)

var (
	validVirtViewerVMID = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,63}$`)
	digitsOnlyRe        = regexp.MustCompile(`^[0-9]+$`)
)

func resolveConsoleTarget(kind console.Kind) (target, envName string) {
	switch kind {
	case console.KindSerial:
		envName = "SPARKVE_SERIAL_TARGET"
	case console.KindVNC:
		envName = "SPARKVE_VNC_TARGET"
	case console.KindSPICE:
		envName = "SPARKVE_SPICE_TARGET"
	default:
		envName = "SPARKVE_CONSOLE_TARGET"
	}
	if t := strings.TrimSpace(os.Getenv(envName)); t != "" {
		return t, envName
	}
	return strings.TrimSpace(os.Getenv("SPARKVE_CONSOLE_TARGET")), envName
}

func isValidConsoleHost(host string) bool {
	if host == "" {
		return false
	}
	for _, r := range host {
		if r <= 0x20 || r == 0x7f {
			return false
		}
	}
	return !strings.ContainsAny(host, "\r\n\x00 \t")
}

func parseConsolePort(raw string) (int, bool) {
	if !digitsOnlyRe.MatchString(raw) {
		return 0, false
	}
	p, err := strconv.Atoi(raw)
	if err != nil || p < 1 || p > 65535 {
		return 0, false
	}
	return p, true
}

func requirePTYOrigin() bool {
	return strings.TrimSpace(os.Getenv("SPARKVE_PTY_REQUIRE_ORIGIN")) != "0"
}

func isAllowedWSOrigin(r *http.Request) bool {
	origin := strings.TrimSpace(r.Header.Get("Origin"))
	if origin == "" {
		// Browser PTY WebSocket connections require an explicit Origin header by default;
		// operators may opt out for CLI tooling with SPARKVE_PTY_REQUIRE_ORIGIN=0.
		if r.URL != nil && strings.TrimSuffix(r.URL.Path, "/") == "/api/terminal/ws" && requirePTYOrigin() {
			return false
		}
		return true
	}
	if allowedCORS := strings.TrimSpace(os.Getenv("SPARKVE_CORS_ORIGIN")); allowedCORS != "" && strings.EqualFold(origin, allowedCORS) {
		return true
	}
	parsed, err := url.Parse(origin)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.User != nil || parsed.Host == "" {
		return false
	}
	if parsed.Scheme != "https" && (r.TLS != nil || strings.EqualFold(strings.TrimSpace(r.Header.Get("X-Forwarded-Proto")), "https")) {
		return false
	}
	return r.Host != "" && strings.EqualFold(parsed.Host, r.Host)
}

func (store *Store) registerV090Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/instances/{id}/console/ws", func(w http.ResponseWriter, r *http.Request) {
		if !isAllowedWSOrigin(r) {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "websocket origin forbidden"})
			return
		}
		id := r.PathValue("id")
		ticket := strings.TrimSpace(r.URL.Query().Get("ticket"))
		if ticket == "" {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "console ticket required"})
			return
		}
		tkt, err := store.consoleTickets.Consume(ticket, id, time.Now().UTC())
		if err != nil {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "invalid or expired console ticket"})
			return
		}
		target, envName := resolveConsoleTarget(tkt.Kind)
		if target == "" {
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{
				"error": fmt.Sprintf("console backend target not configured (%s / SPARKVE_CONSOLE_TARGET unset)", envName),
				"code":  "CONSOLE_UNAVAILABLE",
			})
			return
		}
		if err := console.DialAndRelay(r.Context(), w, r, target); err != nil {
			if !errors.Is(err, console.ErrPostHijack) {
				writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": err.Error(), "code": "CONSOLE_RELAY_FAILED"})
			}
		}
	})

	mux.HandleFunc("GET /api/instances/{id}/console/virt-viewer", store.withPerm(rbac.ActionOperateVM, func(w http.ResponseWriter, r *http.Request, _ tokenPrincipal) {
		id := strings.TrimSpace(r.PathValue("id"))
		if !validVirtViewerVMID.MatchString(id) || strings.Contains(id, "..") {
			writeProblem(w, r, http.StatusBadRequest, "INVALID_VM_ID", "Invalid VM identifier for virt-viewer descriptor.")
			return
		}
		kind := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("kind")))
		if kind == "" {
			kind = string(console.KindSPICE)
		}
		var hostEnv, portEnv, tlsPortEnv string
		switch kind {
		case string(console.KindSPICE):
			hostEnv = "SPARKVE_SPICE_HOST"
			portEnv = "SPARKVE_SPICE_PORT"
			tlsPortEnv = "SPARKVE_SPICE_TLS_PORT"
		case string(console.KindVNC):
			hostEnv = "SPARKVE_VNC_HOST"
			portEnv = "SPARKVE_VNC_PORT"
			tlsPortEnv = "SPARKVE_VNC_TLS_PORT"
		default:
			writeProblem(w, r, http.StatusBadRequest, "INVALID_CONSOLE_KIND", "Unsupported virt-viewer console kind; expected spice or vnc.")
			return
		}
		host := os.Getenv(hostEnv)
		portRaw := os.Getenv(portEnv)
		if host == "" || portRaw == "" {
			writeProblem(w, r, http.StatusServiceUnavailable, "CONSOLE_UNAVAILABLE", fmt.Sprintf("Console host/port not configured (%s and %s must be set).", hostEnv, portEnv))
			return
		}
		if !isValidConsoleHost(host) {
			writeProblem(w, r, http.StatusBadRequest, "INVALID_CONSOLE_HOST", fmt.Sprintf("Invalid console host configured in %s.", hostEnv))
			return
		}
		port, ok := parseConsolePort(portRaw)
		if !ok {
			writeProblem(w, r, http.StatusBadRequest, "INVALID_CONSOLE_PORT", fmt.Sprintf("Invalid numeric console port configured in %s.", portEnv))
			return
		}
		var b strings.Builder
		b.WriteString("[virt-viewer]\n")
		fmt.Fprintf(&b, "type=%s\n", kind)
		fmt.Fprintf(&b, "host=%s\n", host)
		fmt.Fprintf(&b, "port=%d\n", port)
		if tlsPortRaw := os.Getenv(tlsPortEnv); tlsPortRaw != "" {
			tlsPort, tlsOK := parseConsolePort(tlsPortRaw)
			if !tlsOK {
				writeProblem(w, r, http.StatusBadRequest, "INVALID_CONSOLE_TLS_PORT", fmt.Sprintf("Invalid numeric TLS console port configured in %s.", tlsPortEnv))
				return
			}
			fmt.Fprintf(&b, "tls-port=%d\n", tlsPort)
		}
		fmt.Fprintf(&b, "title=SparkVE %s\n", id)

		w.Header().Set("Content-Type", "application/x-virt-viewer; charset=utf-8")
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s.vv"`, id))
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(b.String()))
	}))

	mux.HandleFunc("POST /api/host/vfio-xml", store.withPerm(rbac.ActionReadCluster, func(w http.ResponseWriter, r *http.Request, _ tokenPrincipal) {
		var req struct {
			BDF     string `json:"bdf"`
			HideROM bool   `json:"hideRom,omitempty"`
		}
		if err := decodeJSON(w, r, 1024, &req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json payload"})
			return
		}
		xmlOut, err := iommu.BuildVFIOHostdevXML(req.BDF, req.HideROM)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"appliedToHost": false,
			"bdf":           strings.ToLower(strings.TrimSpace(req.BDF)),
			"xml":           xmlOut,
		})
	}))

	mux.HandleFunc("POST /api/tenants/quota/check", store.withPerm(rbac.ActionReadCluster, func(w http.ResponseWriter, r *http.Request, _ tokenPrincipal) {
		var req struct {
			Quota   tenant.Quota `json:"quota"`
			Current tenant.Usage `json:"current"`
			Request tenant.Usage `json:"request"`
			Rates   tenant.Rates `json:"rates"`
			Hours   float64      `json:"hours,omitempty"`
		}
		if err := decodeJSON(w, r, 4096, &req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json payload"})
			return
		}
		if err := tenant.CheckAllocation(req.Quota, req.Current, req.Request); err != nil {
			writeJSON(w, http.StatusConflict, map[string]any{
				"allowed": false,
				"error":   err.Error(),
			})
			return
		}
		projected := tenant.Usage{
			VCPUs:     req.Current.VCPUs + req.Request.VCPUs,
			MemoryGB:  req.Current.MemoryGB + req.Request.MemoryGB,
			StorageGB: req.Current.StorageGB + req.Request.StorageGB,
			VMs:       req.Current.VMs + req.Request.VMs,
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"allowed":         true,
			"projectedUsage":  projected,
			"monthlyShowback": tenant.EstimateMonthlyShowback(projected, req.Rates, req.Hours),
		})
	}))

	mux.HandleFunc("POST /api/network/dry-run", store.withPerm(rbac.ActionManageNetwork, func(w http.ResponseWriter, r *http.Request, _ tokenPrincipal) {
		var req struct {
			Current  string `json:"current,omitempty"`
			Proposed string `json:"proposed"`
		}
		if err := decodeJSON(w, r, 128*1024, &req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json payload"})
			return
		}
		current := req.Current
		if current == "" {
			if raw, err := os.ReadFile("/etc/network/interfaces"); err == nil {
				current = string(raw)
			}
		}
		diff, err := netapply.ComputeLineDiff(current, req.Proposed)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"appliedToHost": false,
			"diff":          diff,
		})
	}))
}
