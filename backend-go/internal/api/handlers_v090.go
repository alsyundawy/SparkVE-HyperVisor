// Package api — v0.9.0 WebSocket console relay, VFIO XML generator, tenant quota/showback API & read-only network dry-run diff.
package api

import (
	"errors"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/sparkve/sparkved/internal/console"
	"github.com/sparkve/sparkved/internal/iommu"
	"github.com/sparkve/sparkved/internal/netapply"
	"github.com/sparkve/sparkved/internal/rbac"
	"github.com/sparkve/sparkved/internal/tenant"
)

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
		if _, err := store.consoleTickets.Consume(ticket, id, time.Now().UTC()); err != nil {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "invalid or expired console ticket"})
			return
		}
		target := strings.TrimSpace(os.Getenv("SPARKVE_CONSOLE_TARGET"))
		if target == "" {
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{
				"error": "console backend target not configured (SPARKVE_CONSOLE_TARGET unset)",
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
