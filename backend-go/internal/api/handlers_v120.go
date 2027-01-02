// Package api — v0.12.0 ABAC evaluator, backup RPO/GFS, quorum/drain check, QEMU argv builder,
// LDAPS validator, and SAML 2.0 anti-XXE validator wiring the remaining standalone packages.
package api

import (
	"math"
	"net/http"
	"strings"
	"time"

	"github.com/sparkve/sparkved/internal/abac"
	"github.com/sparkve/sparkved/internal/backup"
	"github.com/sparkve/sparkved/internal/cluster"
	"github.com/sparkve/sparkved/internal/kvm"
	"github.com/sparkve/sparkved/internal/ldapauth"
	"github.com/sparkve/sparkved/internal/models"
	"github.com/sparkve/sparkved/internal/rbac"
	"github.com/sparkve/sparkved/internal/saml"
	"github.com/sparkve/sparkved/internal/secrets"
	"github.com/sparkve/sparkved/internal/webauthn"
)

func (store *Store) registerV120Routes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/auth/abac/check", store.withPerm(rbac.ActionReadCluster, func(w http.ResponseWriter, r *http.Request, _ tokenPrincipal) {
		var req struct {
			Bindings []abac.Binding `json:"bindings"`
			Action   string         `json:"action"`
			Scope    string         `json:"scope"`
			TenantID string         `json:"tenantId"`
		}
		if err := decodeJSON(w, r, 32*1024, &req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json payload"})
			return
		}
		if len(req.Bindings) > 256 {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "too many bindings (max 256)"})
			return
		}
		allowed := abac.Evaluate(req.Bindings, abac.Request{
			Action:   req.Action,
			Scope:    req.Scope,
			TenantID: req.TenantID,
		})
		writeJSON(w, http.StatusOK, map[string]any{"allowed": allowed})
	}))

	mux.HandleFunc("POST /api/backups/rpo/check", store.withPerm(rbac.ActionReadCluster, func(w http.ResponseWriter, r *http.Request, _ tokenPrincipal) {
		var req struct {
			LastVerifiedAt  time.Time `json:"lastVerifiedAt"`
			TargetRPOSecond int64     `json:"targetRpoSeconds"`
			Policy          struct {
				KeepDaily   int `json:"keepDaily"`
				KeepWeekly  int `json:"keepWeekly"`
				KeepMonthly int `json:"keepMonthly"`
			} `json:"policy"`
			Archives []struct {
				ID        string    `json:"id"`
				CreatedAt time.Time `json:"createdAt"`
			} `json:"archives,omitempty"`
		}
		if err := decodeJSON(w, r, 64*1024, &req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json payload"})
			return
		}
		if len(req.Archives) > 1000 {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "too many archives (max 1000)"})
			return
		}
		const maxRPOSeconds = int64(math.MaxInt64 / int64(time.Second))
		if req.TargetRPOSecond < 0 || req.TargetRPOSecond > maxRPOSeconds {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "targetRpoSeconds out of range"})
			return
		}
		compliant, ageSec := backup.RPOCheck(req.LastVerifiedAt, time.Now().UTC(), time.Duration(req.TargetRPOSecond)*time.Second)
		metas := make([]backup.ArchiveMeta, 0, len(req.Archives))
		for _, a := range req.Archives {
			metas = append(metas, backup.ArchiveMeta{ID: a.ID, CreatedAt: a.CreatedAt})
		}
		keep, prune := backup.SelectGFS(metas, backup.GFSPolicy{
			KeepDaily:   req.Policy.KeepDaily,
			KeepWeekly:  req.Policy.KeepWeekly,
			KeepMonthly: req.Policy.KeepMonthly,
		})
		keepIDs := make([]string, 0, len(keep))
		for _, k := range keep {
			keepIDs = append(keepIDs, k.ID)
		}
		pruneIDs := make([]string, 0, len(prune))
		for _, p := range prune {
			pruneIDs = append(pruneIDs, p.ID)
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"rpoCompliant": compliant,
			"ageSeconds":   ageSec,
			"keepIds":      keepIDs,
			"pruneIds":     pruneIDs,
		})
	}))

	mux.HandleFunc("POST /api/cluster/quorum/evaluate", store.withPerm(rbac.ActionReadCluster, func(w http.ResponseWriter, r *http.Request, _ tokenPrincipal) {
		var req struct {
			TotalNodes   int `json:"totalNodes"`
			HealthyNodes int `json:"healthyNodes"`
		}
		if err := decodeJSON(w, r, 1024, &req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json payload"})
			return
		}
		if req.TotalNodes < 1 || req.TotalNodes > 1024 || req.HealthyNodes < 0 || req.HealthyNodes > req.TotalNodes {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "node counts out of range"})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"quorumRequired": cluster.QuorumRequired(req.TotalNodes),
			"hasQuorum":      cluster.HasQuorum(req.TotalNodes, req.HealthyNodes),
			"drainAllowed":   cluster.DrainAllowed(req.TotalNodes, req.HealthyNodes),
		})
	}))

	mux.HandleFunc("POST /api/instances/qemu-args", store.withPerm(rbac.ActionCreateVM, func(w http.ResponseWriter, r *http.Request, _ tokenPrincipal) {
		var req struct {
			VM      models.VMInstance `json:"vm"`
			Options kvm.QEMUOptions   `json:"options"`
		}
		if err := decodeJSON(w, r, 8192, &req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json payload"})
			return
		}
		args, err := kvm.BuildQEMUArgsWithOptions(req.VM, req.Options)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"executed": false,
			"binary":   "qemu-system-x86_64",
			"args":     args,
		})
	}))

	mux.HandleFunc("POST /api/auth/ldap/validate", store.withPerm(rbac.ActionManageCluster, func(w http.ResponseWriter, r *http.Request, _ tokenPrincipal) {
		var req struct {
			Config   ldapauth.Config `json:"config"`
			Username string          `json:"username,omitempty"`
		}
		if err := decodeJSON(w, r, 8192, &req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json payload"})
			return
		}
		if err := ldapauth.ValidateConfig(req.Config); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		out := map[string]any{"valid": true, "executed": false}
		if req.Username != "" {
			out["filterPreview"] = ldapauth.BuildUserFilter(req.Config.UserAttr, req.Username)
		}
		writeJSON(w, http.StatusOK, out)
	}))

	mux.HandleFunc("POST /api/auth/saml/validate", store.withPerm(rbac.ActionManageCluster, func(w http.ResponseWriter, r *http.Request, _ tokenPrincipal) {
		var req struct {
			RawXML            string `json:"rawXml,omitempty"`
			ExpectedIssuer    string `json:"expectedIssuer,omitempty"`
			ExpectedAudience  string `json:"expectedAudience,omitempty"`
			ExpectedRequestID string `json:"expectedRequestId,omitempty"`
			Issuer            string `json:"issuer,omitempty"`
			ACSURL            string `json:"acsUrl,omitempty"`
			Destination       string `json:"destination,omitempty"`
		}
		if err := decodeJSON(w, r, 300*1024, &req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json payload"})
			return
		}
		if req.RawXML != "" {
			summary, err := saml.ParseAndValidateResponse([]byte(req.RawXML), req.ExpectedIssuer, req.ExpectedAudience, req.ExpectedRequestID, time.Now().UTC())
			if err != nil {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{
				"valid":             true,
				"signatureVerified": false,
				"note":              "Structural and anti-XXE SAML 2.0 validation only; XML-DSig cryptographic signature verification is not implemented.",
				"summary":           summary,
			})
			return
		}
		id, xmlOut, err := saml.BuildAuthnRequest(req.Issuer, req.ACSURL, req.Destination, time.Now().UTC())
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"valid": true, "requestId": id, "authnRequestXml": xmlOut})
	}))

	mux.HandleFunc("POST /api/auth/webauthn/validate", store.withPerm(rbac.ActionManageCluster, func(w http.ResponseWriter, r *http.Request, _ tokenPrincipal) {
		var req struct {
			RPID   string `json:"rpid"`
			Origin string `json:"origin,omitempty"`
		}
		if err := decodeJSON(w, r, 4096, &req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json payload"})
			return
		}
		if err := webauthn.ValidateRPID(req.RPID); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		out := map[string]any{
			"valid":        true,
			"executed":     false,
			"adapterReady": true,
			"rpid":         strings.ToLower(req.RPID),
		}
		if req.Origin != "" {
			if err := webauthn.ValidateOriginMatchesRPID(req.Origin, req.RPID); err != nil {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
				return
			}
			out["originMatched"] = true
		}
		writeJSON(w, http.StatusOK, out)
	}))

	mux.HandleFunc("POST /api/secrets/openbao/validate", store.withPerm(rbac.ActionManageCluster, func(w http.ResponseWriter, r *http.Request, _ tokenPrincipal) {
		var req struct {
			Address      string   `json:"address"`
			Mount        string   `json:"mount,omitempty"`
			Namespace    string   `json:"namespace,omitempty"`
			AllowPrivate bool     `json:"allowPrivate,omitempty"`
			AllowedHosts []string `json:"allowedHosts,omitempty"`
			SecretRef    string   `json:"secretRef,omitempty"`
		}
		if err := decodeJSON(w, r, 8192, &req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json payload"})
			return
		}
		if len(req.AllowedHosts) > 32 {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "too many allowedHosts entries (max 32)"})
			return
		}
		cfg := secrets.OpenBaoConfig{
			Address:      req.Address,
			Mount:        req.Mount,
			Namespace:    req.Namespace,
			AllowPrivate: req.AllowPrivate,
			AllowedHosts: req.AllowedHosts,
		}
		if err := secrets.ValidateOpenBaoConfig(cfg); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		out := map[string]any{"valid": true, "executed": false}
		if req.SecretRef != "" {
			scheme, key, err := secrets.ParseSecretRef(req.SecretRef)
			if err != nil {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
				return
			}
			out["secretRefScheme"] = scheme
			out["secretRefKey"] = key
		}
		writeJSON(w, http.StatusOK, out)
	}))

	mux.HandleFunc("POST /api/auth/rbac/scope/check", store.withPerm(rbac.ActionReadCluster, func(w http.ResponseWriter, r *http.Request, _ tokenPrincipal) {
		var req struct {
			Role         models.Role      `json:"role"`
			Action       rbac.Action      `json:"action"`
			ResourcePool string           `json:"resourcePool"`
			Rules        []rbac.ScopeRule `json:"rules"`
		}
		if err := decodeJSON(w, r, 32*1024, &req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json payload"})
			return
		}
		if len(req.Rules) > 256 {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "too many scope rules (max 256)"})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"allowed": rbac.CanPerformInScope(req.Role, req.Action, req.ResourcePool, req.Rules),
		})
	}))
}
