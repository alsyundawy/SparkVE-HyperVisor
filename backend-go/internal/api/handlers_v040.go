// Package api — v0.4.0 console tickets, QGA guard, migration preflight, rolling upgrades, Cloud-Init, SDN, SAN, IOMMU, TOTP, OIDC PKCE & orchestrator argv routes.
package api

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/sparkve/sparkved/internal/cloudinit"
	"github.com/sparkve/sparkved/internal/console"
	"github.com/sparkve/sparkved/internal/iommu"
	"github.com/sparkve/sparkved/internal/migrate"
	"github.com/sparkve/sparkved/internal/oidc"
	"github.com/sparkve/sparkved/internal/orchestrator"
	"github.com/sparkve/sparkved/internal/rbac"
	"github.com/sparkve/sparkved/internal/sdn"
	"github.com/sparkve/sparkved/internal/smart"
	"github.com/sparkve/sparkved/internal/totp"
	"github.com/sparkve/sparkved/internal/upgrade"
)

func (store *Store) allowTOTPRateLimit(w http.ResponseWriter, r *http.Request) (key string, now time.Time, ok bool) {
	now = time.Now().UTC()
	key = "totp:" + clientKey(r)
	allowed, retry := store.totpLimiter.Check(key, now)
	if !allowed {
		writeTooManyRequests(w, r, retry, fmt.Sprintf("Too many TOTP attempts. Retry in %ds.", retry))
		return key, now, false
	}
	return key, now, true
}

func sanitizeQGAError(err error) string {
	msg := sanitizeLine(strings.ReplaceAll(err.Error(), "\x00", ""))
	if len(msg) > 256 {
		msg = msg[:256]
	}
	return msg
}

func (store *Store) registerV040Routes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/instances/{id}/console-ticket", store.withPerm(rbac.ActionOperateVM, func(w http.ResponseWriter, r *http.Request, p tokenPrincipal) {
		ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
		defer cancel()
		if _, err := store.driver.Capabilities(ctx); err != nil {
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": err.Error(), "code": "HYPERVISOR_UNAVAILABLE"})
			return
		}
		var req struct {
			Kind string `json:"kind"`
		}
		if err := decodeJSON(w, r, 4096, &req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json payload"})
			return
		}
		req.Kind = strings.ToLower(strings.TrimSpace(req.Kind))
		if req.Kind == "" {
			req.Kind = string(console.KindVNC)
		}
		id := r.PathValue("id")
		vms, err := store.driver.ListDomains(ctx)
		if err != nil {
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": err.Error(), "code": "HYPERVISOR_UNAVAILABLE"})
			return
		}
		found := false
		for _, vm := range vms {
			if vm.ID == id || vm.Name == id {
				found = true
				break
			}
		}
		if !found {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "domain not found"})
			return
		}
		tkt, err := store.consoleTickets.Issue(id, p.Actor, console.Kind(req.Kind), 60*time.Second, time.Now().UTC())
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		store.mu.Lock()
		store.recordAuditLocked(p.Actor, p.Role, "vm:console-ticket", id, "local", "success", "issued "+req.Kind+" ticket")
		store.mu.Unlock()
		writeJSON(w, http.StatusOK, tkt)
	}))

	mux.HandleFunc("POST /api/instances/{id}/qga", store.withPerm(rbac.ActionReadVM, func(w http.ResponseWriter, r *http.Request, p tokenPrincipal) {
		var req struct {
			Operation string `json:"operation"`
		}
		if err := decodeJSON(w, r, 4096, &req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json payload"})
			return
		}
		cmd, err := console.BuildQGACommand(req.Operation)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		if cmd.Mutating && !rbac.CanPerform(p.Role, rbac.ActionOperateVM) {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "vm:operate permission required for mutating QGA operation"})
			return
		}
		id := r.PathValue("id")
		if sock, sockErr := console.FindQGASocket(os.Getenv("SPARKVE_QGA_DIR"), id); sockErr == nil {
			qCtx, qCancel := context.WithTimeout(r.Context(), 4*time.Second)
			reply, sendErr := console.SendQGA(qCtx, sock, cmd)
			qCancel()
			if sendErr == nil {
				writeJSON(w, http.StatusOK, map[string]any{
					"operation": cmd.Operation,
					"mutating":  cmd.Mutating,
					"reply":     reply,
				})
				return
			}
			writeJSON(w, http.StatusServiceUnavailable, map[string]any{
				"error":     sanitizeQGAError(sendErr),
				"code":      "QGA_RPC_ERROR",
				"operation": cmd.Operation,
				"mutating":  cmd.Mutating,
			})
			return
		}
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{
			"error":     "QEMU Guest Agent socket channel not wired on this host",
			"code":      "QGA_UNAVAILABLE",
			"operation": cmd.Operation,
			"mutating":  cmd.Mutating,
		})
	}))

	mux.HandleFunc("POST /api/cluster/migrate/preflight", store.withPerm(rbac.ActionMigrateVM, func(w http.ResponseWriter, r *http.Request, _ tokenPrincipal) {
		var req struct {
			migrate.PreflightRequest
			DestPort int `json:"destPort"`
		}
		if err := decodeJSON(w, r, 16384, &req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json payload"})
			return
		}
		res := migrate.EvaluatePreflight(req.PreflightRequest)
		tlsURI, uriErr := migrate.BuildTLSURI(req.DestNode, req.DestPort)
		if uriErr != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": uriErr.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"preflight": res,
			"tlsUri":    tlsURI,
		})
	}))

	mux.HandleFunc("POST /api/cluster/upgrade/plan", store.withPerm(rbac.ActionManageCluster, func(w http.ResponseWriter, r *http.Request, _ tokenPrincipal) {
		var req struct {
			Nodes []upgrade.ClusterNode `json:"nodes"`
		}
		if err := decodeJSON(w, r, 16384, &req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json payload"})
			return
		}
		writeJSON(w, http.StatusOK, upgrade.BuildRollingPlan(req.Nodes))
	}))

	mux.HandleFunc("POST /api/cloudinit/preview", store.withPerm(rbac.ActionManageStorage, func(w http.ResponseWriter, r *http.Request, _ tokenPrincipal) {
		var spec cloudinit.Spec
		if err := decodeJSON(w, r, 16384, &spec); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json payload"})
			return
		}
		bundle, err := cloudinit.Render(spec)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"appliedToHost": false,
			"seed":          bundle,
		})
	}))

	mux.HandleFunc("POST /api/network/sdn/preview", store.withPerm(rbac.ActionManageNetwork, func(w http.ResponseWriter, r *http.Request, _ tokenPrincipal) {
		var req struct {
			Kind      string                `json:"kind"`
			VXLAN     sdn.VXLANSpec         `json:"vxlan"`
			EVPN      sdn.EVPNBGPSpec       `json:"evpn"`
			WireGuard sdn.WireGuardSpec     `json:"wireguard"`
			DHCP      sdn.DHCPDualStackSpec `json:"dhcp"`
		}
		if err := decodeJSON(w, r, 16384, &req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json payload"})
			return
		}
		switch req.Kind {
		case "vxlan":
			cmds, err := sdn.RenderOVSVXLAN(req.VXLAN)
			if err != nil {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"appliedToHost": false, "commands": cmds})
		case "evpn":
			cfg, err := sdn.RenderFRREVPN(req.EVPN)
			if err != nil {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"appliedToHost": false, "config": cfg})
		case "wireguard":
			if err := sdn.ValidateWireGuard(req.WireGuard); err != nil {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"appliedToHost": false, "valid": true})
		case "dhcp":
			cfg, err := sdn.RenderDnsmasqDualStack(req.DHCP)
			if err != nil {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"appliedToHost": false, "config": cfg})
		default:
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid kind; expected vxlan, evpn, wireguard, or dhcp"})
		}
	}))

	mux.HandleFunc("POST /api/storage/san/validate", store.withPerm(rbac.ActionManageStorage, func(w http.ResponseWriter, r *http.Request, _ tokenPrincipal) {
		var target smart.SANTarget
		if err := decodeJSON(w, r, 4096, &target); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json payload"})
			return
		}
		if err := smart.ValidateSANTarget(target); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"valid": true, "appliedToHost": false, "target": target})
	}))

	mux.HandleFunc("GET /api/host/iommu-check", store.withPerm(rbac.ActionReadCluster, func(w http.ResponseWriter, r *http.Request, _ tokenPrincipal) {
		bdf := r.URL.Query().Get("bdf")
		rep, err := iommu.CheckIsolation("/sys", bdf)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, rep)
	}))

	mux.HandleFunc("POST /api/auth/mfa/totp/setup", store.withPerm(rbac.ActionReadCluster, func(w http.ResponseWriter, r *http.Request, p tokenPrincipal) {
		accountKey, ok := mfaAccountKey(p)
		if !ok {
			writeProblem(w, r, http.StatusForbidden, "API_TOKEN_MFA_FORBIDDEN", "API tokens cannot configure MFA.")
			return
		}
		w.Header().Set("Deprecation", "true")
		w.Header().Set("Link", `</api/auth/mfa/totp/enroll>; rel="successor-version"`)
		rlKey, rlNow, allowed := store.allowTOTPRateLimit(w, r)
		if !allowed {
			return
		}
		store.totpLimiter.RecordFailure(rlKey, rlNow)
		secret, err := totp.GenerateSecret()
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "failed to generate totp secret"})
			return
		}
		uri := totp.KeyURI("SparkVE-HyperVisor", accountKey, secret)
		writeJSON(w, http.StatusOK, map[string]any{
			"secret":    secret,
			"uri":       uri,
			"persisted": false,
		})
	}))

	mux.HandleFunc("POST /api/auth/mfa/totp/verify", store.withPerm(rbac.ActionReadCluster, func(w http.ResponseWriter, r *http.Request, p tokenPrincipal) {
		if _, ok := mfaAccountKey(p); !ok {
			writeProblem(w, r, http.StatusForbidden, "API_TOKEN_MFA_FORBIDDEN", "API tokens cannot verify MFA.")
			return
		}
		w.Header().Set("Deprecation", "true")
		w.Header().Set("Link", `</api/auth/mfa/totp/confirm>; rel="successor-version"`)
		rlKey, rlNow, allowed := store.allowTOTPRateLimit(w, r)
		if !allowed {
			return
		}
		var req struct {
			Secret string `json:"secret"`
			Code   string `json:"code"`
		}
		if err := decodeJSON(w, r, 4096, &req); err != nil {
			store.totpLimiter.RecordFailure(rlKey, rlNow)
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json payload"})
			return
		}
		ok := totp.Verify(req.Secret, req.Code, time.Now().UTC(), 1)
		// Always count /totp/verify calls against totpLimiter (caller supplies secret).
		store.totpLimiter.RecordFailure(rlKey, rlNow)
		writeJSON(w, http.StatusOK, map[string]bool{"valid": ok})
	}))

	mux.HandleFunc("POST /api/auth/oidc/pkce", store.withPerm(rbac.ActionReadCluster, func(w http.ResponseWriter, r *http.Request, _ tokenPrincipal) {
		var req struct {
			IssuerURL string `json:"issuerUrl"`
		}
		if err := decodeJSON(w, r, 4096, &req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json payload"})
			return
		}
		issuer, err := oidc.ValidateIssuerURL(req.IssuerURL)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		pair, err := oidc.GeneratePKCE()
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "failed to generate pkce bundle"})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"issuer": issuer.String(),
			"pkce":   pair,
		})
	}))

	mux.HandleFunc("POST /api/orchestrators/{kind}/inspect-command", store.withPerm(rbac.ActionReadCluster, func(w http.ResponseWriter, r *http.Request, _ tokenPrincipal) {
		var req struct {
			Name string `json:"name"`
		}
		if err := decodeJSON(w, r, 4096, &req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json payload"})
			return
		}
		cmd, err := orchestrator.BuildInspectCommand(r.PathValue("kind"), req.Name)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"executed": false, "command": cmd})
	}))
}
