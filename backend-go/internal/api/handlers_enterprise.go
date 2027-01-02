// Package api implements the SparkVE-HyperVisor HTTP REST control-plane API.
package api

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/sparkve/sparkved/internal/agent"
	"github.com/sparkve/sparkved/internal/console"
	"github.com/sparkve/sparkved/internal/db"
	"github.com/sparkve/sparkved/internal/firewall"
	"github.com/sparkve/sparkved/internal/helperclient"
	"github.com/sparkve/sparkved/internal/helperproto"
	"github.com/sparkve/sparkved/internal/models"
	"github.com/sparkve/sparkved/internal/orchestrator"
	"github.com/sparkve/sparkved/internal/rbac"
	"github.com/sparkve/sparkved/internal/upgrade"
	"github.com/sparkve/sparkved/internal/vma"
)

func (store *Store) registerEnterpriseRoutes(mux *http.ServeMux) {
	// Orchestrator Plans (Docker, Podman, Vagrant, Kubernetes)
	mux.HandleFunc("GET /api/orchestrators/{kind}", store.withPerm(rbac.ActionReadCluster, func(w http.ResponseWriter, r *http.Request, _ tokenPrincipal) {
		kind := r.PathValue("kind")
		if !validOrchestrators[kind] {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid orchestrator kind"})
			return
		}
		plans := make([]models.OrchestratorPlan, 0)
		store.mu.RLock()
		for _, pl := range store.orchestrators {
			if pl.Kind == kind {
				plans = append(plans, pl)
			}
		}
		store.mu.RUnlock()
		rtCtx, cancel := context.WithTimeout(r.Context(), 4*time.Second)
		probe, pErr := orchestrator.ProbeRuntime(rtCtx, kind)
		cancel()
		runtimeAvailable := pErr == nil && probe.Available
		runtimeReason := ""
		if pErr != nil {
			runtimeReason = pErr.Error()
		} else if !probe.Available {
			runtimeReason = fmt.Sprintf("%s CLI not found in host PATH", probe.Binary)
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"kind":             kind,
			"metadataOnly":     true,
			"appliedToHost":    false,
			"runtimeAvailable": runtimeAvailable,
			"runtimeReason":    runtimeReason,
			"plans":            plans,
		})
	}))

	mux.HandleFunc("POST /api/orchestrators/{kind}", store.withPerm(rbac.ActionManageCluster, func(w http.ResponseWriter, r *http.Request, p tokenPrincipal) {
		kind := r.PathValue("kind")
		if !validOrchestrators[kind] {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid orchestrator kind"})
			return
		}
		var req models.OrchestratorPlan
		if err := decodeJSON(w, r, 16384, &req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json payload"})
			return
		}
		if !validOrchNameSafe(req.Name) || (req.Mode != "cluster" && req.Mode != "standalone") || req.PrimaryCount < 1 || req.PrimaryCount > 7 || req.WorkerCount < 0 || req.WorkerCount > 64 || req.PrimaryVCPUs < 1 || req.PrimaryVCPUs > 64 || req.PrimaryMemoryGB < 1 || req.PrimaryMemoryGB > 512 || req.PrimaryDiskGB < 10 || req.PrimaryDiskGB > 4096 {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid orchestrator plan"})
			return
		}
		status, payload := func() (int, map[string]any) {
			store.mu.Lock()
			defer store.mu.Unlock()
			for _, pl := range store.orchestrators {
				if pl.Kind == kind && strings.EqualFold(pl.Name, req.Name) {
					return http.StatusConflict, map[string]any{"error": "orchestrator plan name already exists"}
				}
			}
			now := time.Now().UTC()
			req.ID = store.nextIDLocked("orc")
			req.Kind = kind
			req.Status = "planned"
			req.MetadataOnly = true
			req.AppliedToHost = false
			req.CreatedAt = now
			req.UpdatedAt = now
			store.orchestrators = append([]models.OrchestratorPlan{req}, store.orchestrators...)
			store.recordAuditLocked(p.Actor, p.Role, "orchestrator:plan-create", req.Name, "local", "success", "saved "+kind+" deployment plan (metadata only)")
			store.enqueuePGLocked(pgWriteOp{kind: pgOpUpsertOrchestratorPlan, orchestrator: req})
			return http.StatusCreated, map[string]any{"metadataOnly": true, "appliedToHost": false, "plan": req}
		}()
		if status < 300 {
			payload["overview"] = store.buildOverview()
		}
		writeJSON(w, status, payload)
	}))

	mux.HandleFunc("DELETE /api/orchestrators/{kind}/{id}", store.withPerm(rbac.ActionManageCluster, func(w http.ResponseWriter, r *http.Request, p tokenPrincipal) {
		kind := r.PathValue("kind")
		id := r.PathValue("id")
		if !validOrchestrators[kind] {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid orchestrator kind"})
			return
		}
		status, payload := func() (int, map[string]any) {
			store.mu.Lock()
			defer store.mu.Unlock()
			for i, pl := range store.orchestrators {
				if pl.Kind == kind && pl.ID == id {
					store.orchestrators = append(store.orchestrators[:i], store.orchestrators[i+1:]...)
					store.recordAuditLocked(p.Actor, p.Role, "orchestrator:plan-delete", pl.Name, "local", "success", "removed "+kind+" deployment plan")
					store.enqueuePGLocked(pgWriteOp{kind: pgOpDeleteOrchestratorPlan, id: id})
					return http.StatusOK, map[string]any{"deletedId": id}
				}
			}
			return http.StatusNotFound, map[string]any{"error": "orchestrator plan not found"}
		}()
		if status < 300 {
			payload["overview"] = store.buildOverview()
		}
		writeJSON(w, status, payload)
	}))

	mux.HandleFunc("POST /api/orchestrators/{kind}/{id}/action", store.withPerm(rbac.ActionManageCluster, func(w http.ResponseWriter, r *http.Request, p tokenPrincipal) {
		kind := r.PathValue("kind")
		if !validOrchestrators[kind] {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid orchestrator kind"})
			return
		}
		msg := kind + " runtime actions require the orchestrator binary and connected hypervisor"
		store.mu.Lock()
		store.recordAuditLocked(p.Actor, p.Role, "orchestrator:action", r.PathValue("id"), "local", "warning", msg)
		store.mu.Unlock()
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": msg, "code": "ORCHESTRATOR_UNAVAILABLE"})
	}))

	// Ceph Monitoring & Management Plans (live when Ceph cluster is reachable)
	mux.HandleFunc("GET /api/ceph/status", store.withPerm(rbac.ActionReadCluster, func(w http.ResponseWriter, _ *http.Request, _ tokenPrincipal) {
		st := agent.ProbeCephStatus()
		if !st.Available {
			writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": st.Reason, "code": "CEPH_UNAVAILABLE", "available": false})
			return
		}
		writeJSON(w, http.StatusOK, st)
	}))

	mux.HandleFunc("POST /api/ceph/actions", store.withPerm(rbac.ActionManageStorage, func(w http.ResponseWriter, r *http.Request, p tokenPrincipal) {
		var req struct {
			Action string `json:"action"`
			Pool   string `json:"pool"`
		}
		if err := decodeJSON(w, r, 4096, &req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json payload"})
			return
		}
		action := strings.ToLower(strings.TrimSpace(req.Action))
		switch action {
		case "refresh", "status":
			st := agent.ProbeCephStatusFresh()
			if !st.Available {
				writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": st.Reason, "code": "CEPH_UNAVAILABLE", "available": false})
				return
			}
			store.mu.Lock()
			store.recordAuditLocked(p.Actor, p.Role, "ceph:refresh", "cluster", "local", "success", "refreshed live ceph status ("+st.Health+")")
			store.mu.Unlock()
			writeJSON(w, http.StatusOK, map[string]any{"ok": true, "action": action, "ceph": st})
		case "scrub", "scrub-pool":
			pool := strings.TrimSpace(req.Pool)
			if pool == "" || !validPoolName.MatchString(pool) || strings.Contains(pool, "..") {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": "valid 'pool' name required for scrub action"})
				return
			}
			hc := helperclient.New("", 0)
			if err := hc.Call(r.Context(), helperproto.MethodCephRBD, helperproto.CephRBDParams{Action: "scrub", Pool: pool}, nil); err != nil {
				if !errors.Is(err, helperclient.ErrHelperUnavailable) {
					if strings.Contains(err.Error(), "CEPH_UNAVAILABLE") || strings.Contains(err.Error(), "NOT_CONFIGURED") {
						writeJSON(w, http.StatusServiceUnavailable, map[string]string{
							"error": err.Error(),
							"code":  "CEPH_UNAVAILABLE",
						})
						return
					}
					writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
					return
				}
				if os.Getenv("SPARKVE_DIRECT_RBD") != "1" {
					writeJSON(w, http.StatusServiceUnavailable, map[string]string{
						"error": "sparkved-helper unavailable for Ceph scrub (set SPARKVE_DIRECT_RBD=1 for legacy direct CLI)",
						"code":  "CEPH_UNAVAILABLE",
					})
					return
				}
				if fallbackErr := agent.ScrubCephPool(r.Context(), pool); fallbackErr != nil {
					if errors.Is(fallbackErr, agent.ErrCephUnavailable) {
						writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "Ceph CLI or cluster unreachable", "code": "CEPH_UNAVAILABLE"})
						return
					}
					writeJSON(w, http.StatusBadRequest, map[string]string{"error": fallbackErr.Error()})
					return
				}
			}
			store.mu.Lock()
			store.recordAuditLocked(p.Actor, p.Role, "ceph:scrub", pool, "local", "success", "scheduled Ceph PG scrub on pool "+pool)
			store.mu.Unlock()
			writeJSON(w, http.StatusOK, map[string]any{"ok": true, "action": action, "pool": pool})
		default:
			writeJSON(w, http.StatusBadRequest, map[string]string{
				"error": "unsupported or destructive Ceph action refused; allowed: refresh, status, scrub, scrub-pool",
			})
		}
	}))

	mux.HandleFunc("GET /api/ceph/plans", store.withPerm(rbac.ActionReadCluster, func(w http.ResponseWriter, _ *http.Request, _ tokenPrincipal) {
		store.mu.RLock()
		defer store.mu.RUnlock()
		writeJSON(w, http.StatusOK, map[string]any{"metadataOnly": true, "appliedToHost": false, "plans": store.cephPlans})
	}))

	mux.HandleFunc("POST /api/ceph/plans", store.withPerm(rbac.ActionManageStorage, func(w http.ResponseWriter, r *http.Request, p tokenPrincipal) {
		var req models.CephClusterPlan
		if err := decodeJSON(w, r, 16384, &req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json payload"})
			return
		}
		_, _, pubErr := net.ParseCIDR(req.PublicNetworkCIDR)
		_, _, cluErr := net.ParseCIDR(req.ClusterNetworkCIDR)
		if !validPoolName.MatchString(req.Name) || net.ParseIP(req.AdminNodeIP) == nil || pubErr != nil || cluErr != nil || req.DesiredOSDs < 1 {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid Ceph cluster plan"})
			return
		}
		status, payload := func() (int, map[string]any) {
			store.mu.Lock()
			defer store.mu.Unlock()
			for _, pl := range store.cephPlans {
				if strings.EqualFold(pl.Name, req.Name) {
					return http.StatusConflict, map[string]any{"error": "Ceph plan name already exists"}
				}
			}
			req.ID = store.nextIDLocked("ceph")
			req.Status = "planned"
			req.MetadataOnly = true
			req.AppliedToHost = false
			req.UpdatedAt = time.Now().UTC()
			store.cephPlans = append([]models.CephClusterPlan{req}, store.cephPlans...)
			planCopy := req
			if req.Nodes != nil {
				nodes := make([]models.CephClusterNodePlan, len(req.Nodes))
				copy(nodes, req.Nodes)
				planCopy.Nodes = nodes
			}
			if req.DesiredPools != nil {
				pools := make([]string, len(req.DesiredPools))
				copy(pools, req.DesiredPools)
				planCopy.DesiredPools = pools
			}
			store.recordAuditLocked(p.Actor, p.Role, "ceph:plan-create", req.Name, "local", "success", "saved Ceph bootstrap plan (metadata only)")
			store.enqueuePGLocked(pgWriteOp{kind: pgOpUpsertCephPlan, cephPlan: planCopy})
			return http.StatusCreated, map[string]any{"metadataOnly": true, "appliedToHost": false, "plan": planCopy}
		}()
		if status < 300 {
			payload["overview"] = store.buildOverview()
		}
		writeJSON(w, status, payload)
	}))

	mux.HandleFunc("DELETE /api/ceph/plans/{id}", store.withPerm(rbac.ActionManageStorage, func(w http.ResponseWriter, r *http.Request, p tokenPrincipal) {
		id := r.PathValue("id")
		status, payload := func() (int, map[string]any) {
			store.mu.Lock()
			defer store.mu.Unlock()
			for i, pl := range store.cephPlans {
				if pl.ID == id {
					store.cephPlans = append(store.cephPlans[:i], store.cephPlans[i+1:]...)
					store.recordAuditLocked(p.Actor, p.Role, "ceph:plan-delete", pl.Name, "local", "success", "removed Ceph bootstrap plan")
					store.enqueuePGLocked(pgWriteOp{kind: pgOpDeleteCephPlan, id: id})
					return http.StatusOK, map[string]any{"deletedId": id}
				}
			}
			return http.StatusNotFound, map[string]any{"error": "Ceph plan not found"}
		}()
		if status < 300 {
			payload["overview"] = store.buildOverview()
		}
		writeJSON(w, status, payload)
	}))

	// Firewall Rules & Debian /etc/nftables.conf Preview
	mux.HandleFunc("GET /api/firewall/rules", store.withPerm(rbac.ActionReadCluster, func(w http.ResponseWriter, _ *http.Request, _ tokenPrincipal) {
		store.mu.RLock()
		defer store.mu.RUnlock()
		writeJSON(w, http.StatusOK, map[string]any{"metadataOnly": true, "appliedToHost": false, "rules": store.firewallRules})
	}))

	mux.HandleFunc("GET /api/firewall/nftables-config", store.withPerm(rbac.ActionReadCluster, func(w http.ResponseWriter, _ *http.Request, _ tokenPrincipal) {
		store.mu.RLock()
		fwRules := make([]firewall.Rule, 0, len(store.firewallRules))
		for _, rule := range store.firewallRules {
			srcCIDR := strings.TrimSpace(rule.SourceCIDR)
			if srcCIDR == "0.0.0.0/0" {
				srcCIDR = "any"
			}
			dstCIDR := strings.TrimSpace(rule.DestCIDR)
			if dstCIDR == "0.0.0.0/0" {
				dstCIDR = "any"
			}
			fwRules = append(fwRules, firewall.Rule{
				Name:       rule.Name,
				Direction:  rule.Direction,
				Protocol:   rule.Protocol,
				Port:       rule.Port,
				SourceCIDR: srcCIDR,
				DestCIDR:   dstCIDR,
				Action:     rule.Action,
				Enabled:    rule.Enabled,
				Comment:    rule.Comment,
			})
		}
		store.mu.RUnlock()

		content, err := firewall.Render(firewall.Config{
			EnableConntrackBaseline: true,
			HostRules:               fwRules,
		})
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"path": "/etc/nftables.conf", "appliedToHost": false, "content": content})
	}))

	mux.HandleFunc("POST /api/firewall/rules", store.withPerm(rbac.ActionManageNetwork, func(w http.ResponseWriter, r *http.Request, p tokenPrincipal) {
		var req models.FirewallRule
		if err := decodeJSON(w, r, 16384, &req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json payload"})
			return
		}
		if !validFirewallRuleGo(req) {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid firewall rule"})
			return
		}
		status, payload := func() (int, map[string]any) {
			store.mu.Lock()
			defer store.mu.Unlock()
			req.ID = store.nextIDLocked("fw")
			req.CreatedAt = time.Now().UTC()
			store.firewallRules = append([]models.FirewallRule{req}, store.firewallRules...)
			store.recordAuditLocked(p.Actor, p.Role, "firewall:rule-create", req.Name, "local", "success", "saved firewall rule definition")
			store.enqueuePGLocked(pgWriteOp{kind: pgOpUpsertFirewallRule, firewallRule: req})
			return http.StatusCreated, map[string]any{"metadataOnly": true, "appliedToHost": false, "rule": req}
		}()
		if status < 300 {
			payload["overview"] = store.buildOverview()
		}
		writeJSON(w, status, payload)
	}))

	mux.HandleFunc("PUT /api/firewall/rules/{id}", store.withPerm(rbac.ActionManageNetwork, func(w http.ResponseWriter, r *http.Request, p tokenPrincipal) {
		id := r.PathValue("id")
		var req models.FirewallRule
		if err := decodeJSON(w, r, 16384, &req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json payload"})
			return
		}
		if !validFirewallRuleGo(req) {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid firewall rule"})
			return
		}
		status, payload := func() (int, map[string]any) {
			store.mu.Lock()
			defer store.mu.Unlock()
			for i, existing := range store.firewallRules {
				if existing.ID == id {
					req.ID = existing.ID
					req.CreatedAt = existing.CreatedAt
					store.firewallRules[i] = req
					store.recordAuditLocked(p.Actor, p.Role, "firewall:rule-update", req.Name, "local", "success", "updated firewall rule definition")
					store.enqueuePGLocked(pgWriteOp{kind: pgOpUpsertFirewallRule, firewallRule: req})
					return http.StatusOK, map[string]any{"metadataOnly": true, "appliedToHost": false, "rule": req}
				}
			}
			return http.StatusNotFound, map[string]any{"error": "firewall rule not found"}
		}()
		if status < 300 {
			payload["overview"] = store.buildOverview()
		}
		writeJSON(w, status, payload)
	}))

	mux.HandleFunc("DELETE /api/firewall/rules/{id}", store.withPerm(rbac.ActionManageNetwork, func(w http.ResponseWriter, r *http.Request, p tokenPrincipal) {
		id := r.PathValue("id")
		status, payload := func() (int, map[string]any) {
			store.mu.Lock()
			defer store.mu.Unlock()
			for i, rule := range store.firewallRules {
				if rule.ID == id {
					store.firewallRules = append(store.firewallRules[:i], store.firewallRules[i+1:]...)
					store.recordAuditLocked(p.Actor, p.Role, "firewall:rule-delete", rule.Name, "local", "success", "removed firewall rule")
					store.enqueuePGLocked(pgWriteOp{kind: pgOpDeleteFirewallRule, id: id})
					return http.StatusOK, map[string]any{"deletedId": id}
				}
			}
			return http.StatusNotFound, map[string]any{"error": "firewall rule not found"}
		}()
		if status < 300 {
			payload["overview"] = store.buildOverview()
		}
		writeJSON(w, status, payload)
	}))

	// Snapshot Policies
	mux.HandleFunc("GET /api/snapshots/policies", store.withPerm(rbac.ActionReadCluster, func(w http.ResponseWriter, _ *http.Request, _ tokenPrincipal) {
		store.mu.RLock()
		defer store.mu.RUnlock()
		writeJSON(w, http.StatusOK, map[string]any{"metadataOnly": true, "policies": store.snapshotPolicies})
	}))

	mux.HandleFunc("POST /api/snapshots/policies", store.withPerm(rbac.ActionManageBackup, func(w http.ResponseWriter, r *http.Request, p tokenPrincipal) {
		var req models.SnapshotPolicy
		if err := decodeJSON(w, r, 16384, &req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json payload"})
			return
		}
		req.Name = strings.TrimSpace(req.Name)
		req.Schedule = strings.TrimSpace(req.Schedule)
		if len(req.Name) < 2 || req.Schedule == "" || strings.ContainsAny(req.Name+req.Schedule, "\r\n") || req.RetentionCount < 1 || req.RetentionCount > 365 {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid snapshot policy"})
			return
		}
		status, payload := func() (int, map[string]any) {
			store.mu.Lock()
			defer store.mu.Unlock()
			for _, pol := range store.snapshotPolicies {
				if strings.EqualFold(pol.Name, req.Name) {
					return http.StatusConflict, map[string]any{"error": "snapshot policy name already exists"}
				}
			}
			req.ID = store.nextIDLocked("snp")
			req.Status = "scheduled"
			req.CreatedAt = time.Now().UTC()
			store.snapshotPolicies = append([]models.SnapshotPolicy{req}, store.snapshotPolicies...)
			store.recordAuditLocked(p.Actor, p.Role, "snapshot:policy-create", req.Name, "local", "success", "saved snapshot policy metadata")
			store.enqueuePGLocked(pgWriteOp{kind: pgOpUpsertSnapshotPolicy, snapshotPolicy: req})
			return http.StatusCreated, map[string]any{"metadataOnly": true, "policy": req}
		}()
		if status < 300 {
			payload["overview"] = store.buildOverview()
		}
		writeJSON(w, status, payload)
	}))

	mux.HandleFunc("PUT /api/snapshots/policies/{id}", store.withPerm(rbac.ActionManageBackup, func(w http.ResponseWriter, r *http.Request, p tokenPrincipal) {
		id := r.PathValue("id")
		var req models.SnapshotPolicy
		if err := decodeJSON(w, r, 16384, &req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json payload"})
			return
		}
		req.Name = strings.TrimSpace(req.Name)
		req.Schedule = strings.TrimSpace(req.Schedule)
		if len(req.Name) < 2 || req.Schedule == "" || strings.ContainsAny(req.Name+req.Schedule, "\r\n") || req.RetentionCount < 1 || req.RetentionCount > 365 {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid snapshot policy"})
			return
		}
		status, payload := func() (int, map[string]any) {
			store.mu.Lock()
			defer store.mu.Unlock()
			for _, pol := range store.snapshotPolicies {
				if pol.ID != id && strings.EqualFold(pol.Name, req.Name) {
					return http.StatusConflict, map[string]any{"error": "snapshot policy name already exists"}
				}
			}
			for i, pol := range store.snapshotPolicies {
				if pol.ID == id {
					store.snapshotPolicies[i].Name = req.Name
					store.snapshotPolicies[i].TargetScope = req.TargetScope
					store.snapshotPolicies[i].Schedule = req.Schedule
					store.snapshotPolicies[i].RetentionCount = req.RetentionCount
					store.snapshotPolicies[i].IncludeRAM = req.IncludeRAM
					store.snapshotPolicies[i].Enabled = req.Enabled
					polCopy := store.snapshotPolicies[i]
					store.recordAuditLocked(p.Actor, p.Role, "snapshot:policy-update", req.Name, "local", "success", "updated snapshot policy metadata")
					store.enqueuePGLocked(pgWriteOp{kind: pgOpUpsertSnapshotPolicy, snapshotPolicy: polCopy})
					return http.StatusOK, map[string]any{"metadataOnly": true, "policy": polCopy}
				}
			}
			return http.StatusNotFound, map[string]any{"error": "snapshot policy not found"}
		}()
		if status < 300 {
			payload["overview"] = store.buildOverview()
		}
		writeJSON(w, status, payload)
	}))

	mux.HandleFunc("DELETE /api/snapshots/policies/{id}", store.withPerm(rbac.ActionManageBackup, func(w http.ResponseWriter, r *http.Request, p tokenPrincipal) {
		id := r.PathValue("id")
		status, payload := func() (int, map[string]any) {
			store.mu.Lock()
			defer store.mu.Unlock()
			for i, pol := range store.snapshotPolicies {
				if pol.ID == id {
					store.snapshotPolicies = append(store.snapshotPolicies[:i], store.snapshotPolicies[i+1:]...)
					store.recordAuditLocked(p.Actor, p.Role, "snapshot:policy-delete", pol.Name, "local", "success", "removed snapshot policy")
					store.enqueuePGLocked(pgWriteOp{kind: pgOpDeleteSnapshotPolicy, id: id})
					return http.StatusOK, map[string]any{"deletedId": id}
				}
			}
			return http.StatusNotFound, map[string]any{"error": "snapshot policy not found"}
		}()
		if status < 300 {
			payload["overview"] = store.buildOverview()
		}
		writeJSON(w, status, payload)
	}))

	mux.HandleFunc("POST /api/snapshots/run", store.withPerm(rbac.ActionManageBackup, func(w http.ResponseWriter, r *http.Request, p tokenPrincipal) {
		if _, err := store.driver.Capabilities(r.Context()); err != nil {
			store.mu.Lock()
			sErr := err.Error()
			store.recordAuditLocked(p.Actor, p.Role, "snapshot:run", r.URL.Path, "local", "warning", sErr)
			store.mu.Unlock()
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": sErr, "code": "HYPERVISOR_UNAVAILABLE"})
			return
		}
		var req struct {
			PolicyID    string `json:"policyId"`
			TargetScope string `json:"targetScope"`
		}
		if err := decodeJSON(w, r, 4096, &req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json payload"})
			return
		}
		scope := strings.TrimSpace(req.TargetScope)
		if scope == "" && req.PolicyID != "" {
			foundPolicy := false
			store.mu.RLock()
			for _, pol := range store.snapshotPolicies {
				if pol.ID == req.PolicyID {
					scope = pol.TargetScope
					foundPolicy = true
					break
				}
			}
			store.mu.RUnlock()
			if !foundPolicy {
				writeJSON(w, http.StatusNotFound, map[string]string{"error": "snapshot policy not found"})
				return
			}
		}
		if scope == "" {
			scope = "all-running-vms"
		}
		vms, err := store.driver.ListDomains(r.Context())
		if err != nil {
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": err.Error(), "code": "HYPERVISOR_UNAVAILABLE"})
			return
		}
		snapName := fmt.Sprintf("pol-%d", time.Now().UTC().Unix())
		created := make([]map[string]string, 0)
		errs := make([]map[string]string, 0)
		matched := 0
		trimmedVM := strings.TrimPrefix(scope, "vm:")
		for _, vm := range vms {
			hit := false
			switch scope {
			case "all-running-vms":
				hit = vm.Status == models.VMRunning
			case "all-vms":
				hit = true
			default:
				hit = vm.Name == trimmedVM || vm.ID == trimmedVM
			}
			if !hit {
				continue
			}
			matched++
			if sErr := store.driver.CreateSnapshot(r.Context(), vm.Name, snapName); sErr != nil {
				errs = append(errs, map[string]string{"vm": vm.Name, "error": sErr.Error()})
			} else {
				created = append(created, map[string]string{"vm": vm.Name, "snapshot": snapName})
			}
		}
		if matched == 0 {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "no libvirt domains matched targetScope"})
			return
		}
		store.mu.Lock()
		store.recordAuditLocked(p.Actor, p.Role, "snapshot:run", scope, "local", "success", fmt.Sprintf("created %d snapshot(s), %d error(s)", len(created), len(errs)))
		store.mu.Unlock()
		writeJSON(w, http.StatusOK, map[string]any{"scope": scope, "checked": matched, "created": created, "errors": errs})
	}))

	// VMware & Proxmox Integrations (no plaintext passwords; SSRF-guarded)
	mux.HandleFunc("GET /api/integrations/{provider}", store.withPerm(rbac.ActionReadCluster, func(w http.ResponseWriter, r *http.Request, _ tokenPrincipal) {
		provider := r.PathValue("provider")
		if !validProviders[provider] {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid integration provider"})
			return
		}
		store.mu.RLock()
		defer store.mu.RUnlock()
		conns := make([]models.IntegrationConnection, 0)
		for _, c := range store.integrations {
			if c.Provider == provider {
				conns = append(conns, c)
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{"provider": provider, "metadataOnly": true, "connections": conns})
	}))

	mux.HandleFunc("POST /api/integrations/{provider}", store.withPerm(rbac.ActionManageCluster, func(w http.ResponseWriter, r *http.Request, p tokenPrincipal) {
		provider := r.PathValue("provider")
		if !validProviders[provider] {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid integration provider"})
			return
		}
		var req models.IntegrationConnection
		if err := decodeJSON(w, r, 16384, &req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json payload"})
			return
		}
		normalized, ok := validateIntegrationURLGo(req.EndpointURL)
		if !ok || len(strings.TrimSpace(req.Name)) < 2 || strings.TrimSpace(req.Username) == "" || !isValidSecretRefGo(req.SecretRef) {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid integration connection profile (secretRef must start with env: or vault:)"})
			return
		}
		status, payload := func() (int, map[string]any) {
			store.mu.Lock()
			defer store.mu.Unlock()
			for _, existing := range store.integrations {
				if existing.Provider == provider && strings.EqualFold(existing.Name, req.Name) {
					return http.StatusConflict, map[string]any{"error": "integration connection name already exists"}
				}
			}
			req.ID = store.nextIDLocked("int")
			req.Provider = provider
			req.EndpointURL = normalized
			req.Status = "unverified"
			req.LastCheckedAt = nil
			req.LastError = nil
			req.MetadataOnly = true
			req.CreatedAt = time.Now().UTC()
			store.integrations = append([]models.IntegrationConnection{req}, store.integrations...)
			store.recordAuditLocked(p.Actor, p.Role, "integration:"+provider+"-create", req.Name, "local", "success", "saved "+provider+" connection metadata (no plaintext secret)")
			store.enqueuePGLocked(pgWriteOp{kind: pgOpUpsertIntegration, integration: req})
			return http.StatusCreated, map[string]any{"metadataOnly": true, "connection": req}
		}()
		if status < 300 {
			payload["overview"] = store.buildOverview()
		}
		writeJSON(w, status, payload)
	}))

	mux.HandleFunc("PUT /api/integrations/{provider}/{id}", store.withPerm(rbac.ActionManageCluster, func(w http.ResponseWriter, r *http.Request, p tokenPrincipal) {
		provider := r.PathValue("provider")
		id := r.PathValue("id")
		if !validProviders[provider] {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid integration provider"})
			return
		}
		var req models.IntegrationConnection
		if err := decodeJSON(w, r, 16384, &req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json payload"})
			return
		}
		normalized, ok := validateIntegrationURLGo(req.EndpointURL)
		if !ok || len(strings.TrimSpace(req.Name)) < 2 || strings.TrimSpace(req.Username) == "" || !isValidSecretRefGo(req.SecretRef) {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid integration connection profile (secretRef must start with env: or vault:)"})
			return
		}
		status, payload := func() (int, map[string]any) {
			store.mu.Lock()
			defer store.mu.Unlock()
			for _, existing := range store.integrations {
				if existing.Provider == provider && existing.ID != id && strings.EqualFold(existing.Name, req.Name) {
					return http.StatusConflict, map[string]any{"error": "integration connection name already exists"}
				}
			}
			for i, c := range store.integrations {
				if c.Provider == provider && c.ID == id {
					store.integrations[i].Name = req.Name
					store.integrations[i].EndpointURL = normalized
					store.integrations[i].Username = req.Username
					store.integrations[i].Datacenter = req.Datacenter
					store.integrations[i].SecretRef = req.SecretRef
					store.integrations[i].VerifyTLS = req.VerifyTLS
					store.integrations[i].Status = "unverified"
					store.integrations[i].LastCheckedAt = nil
					store.integrations[i].LastError = nil
					store.integrations[i].MetadataOnly = true
					connCopy := store.integrations[i]
					store.recordAuditLocked(p.Actor, p.Role, "integration:"+provider+"-update", req.Name, "local", "success", "updated "+provider+" connection metadata (no plaintext secret)")
					store.enqueuePGLocked(pgWriteOp{kind: pgOpUpsertIntegration, integration: connCopy})
					return http.StatusOK, map[string]any{"metadataOnly": true, "connection": connCopy}
				}
			}
			return http.StatusNotFound, map[string]any{"error": "connection profile not found"}
		}()
		if status < 300 {
			payload["overview"] = store.buildOverview()
		}
		writeJSON(w, status, payload)
	}))

	mux.HandleFunc("DELETE /api/integrations/{provider}/{id}", store.withPerm(rbac.ActionManageCluster, func(w http.ResponseWriter, r *http.Request, p tokenPrincipal) {
		provider := r.PathValue("provider")
		id := r.PathValue("id")
		if !validProviders[provider] {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid integration provider"})
			return
		}
		status, payload := func() (int, map[string]any) {
			store.mu.Lock()
			defer store.mu.Unlock()
			for i, c := range store.integrations {
				if c.Provider == provider && c.ID == id {
					store.integrations = append(store.integrations[:i], store.integrations[i+1:]...)
					store.recordAuditLocked(p.Actor, p.Role, "integration:"+provider+"-delete", c.Name, "local", "success", "removed integration connection profile")
					store.enqueuePGLocked(pgWriteOp{kind: pgOpDeleteIntegration, id: id})
					return http.StatusOK, map[string]any{"deletedId": id}
				}
			}
			return http.StatusNotFound, map[string]any{"error": "connection profile not found"}
		}()
		if status < 300 {
			payload["overview"] = store.buildOverview()
		}
		writeJSON(w, status, payload)
	}))

	mux.HandleFunc("POST /api/integrations/{provider}/{id}/test", store.withPerm(rbac.ActionManageCluster, func(w http.ResponseWriter, r *http.Request, p tokenPrincipal) {
		provider := r.PathValue("provider")
		id := r.PathValue("id")
		if !validProviders[provider] {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid integration provider"})
			return
		}
		store.mu.RLock()
		var target models.IntegrationConnection
		found := false
		for _, c := range store.integrations {
			if c.Provider == provider && c.ID == id {
				target = c
				found = true
				break
			}
		}
		store.mu.RUnlock()
		if !found {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "connection profile not found"})
			return
		}
		parsed, err := url.Parse(target.EndpointURL)
		if err != nil || parsed.Hostname() == "" {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "stored endpoint URL is invalid"})
			return
		}
		// Perform DNS SSRF checks outside store.mu so slow lookups never stall the control plane.
		blocked, reason := checkProbeHostBlockedGo(parsed.Hostname(), parsed.Port())
		now := time.Now().UTC()
		msg := provider + " connector daemon is not active on this host; metadata persisted safely"
		errCode := "INTEGRATION_UNAVAILABLE"
		if blocked {
			msg = fmt.Sprintf("server-side connectivity test blocked: %s", reason)
			errCode = "INTEGRATION_PROBE_BLOCKED"
		}
		store.mu.Lock()
		for i, c := range store.integrations {
			if c.Provider == provider && c.ID == id {
				store.integrations[i].Status = "unavailable"
				store.integrations[i].LastCheckedAt = &now
				store.integrations[i].LastError = &msg
				store.recordAuditLocked(p.Actor, p.Role, "integration:"+provider+"-test", c.Name, "local", "warning", msg)
				store.enqueuePGLocked(pgWriteOp{kind: pgOpUpsertIntegration, integration: store.integrations[i]})
				store.mu.Unlock()
				writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": msg, "code": errCode})
				return
			}
		}
		store.mu.Unlock()
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "connection profile not found"})
	}))

	// Proxmox VMA Backup Scanner & Import (confined under SPARKVE_VMA_BACKUP_DIR)
	mux.HandleFunc("POST /api/integrations/proxmox/vma/scan", store.withPerm(rbac.ActionReadCluster, func(w http.ResponseWriter, r *http.Request, _ tokenPrincipal) {
		var req struct {
			SubDir string `json:"subDir"`
		}
		if err := decodeJSON(w, r, 4096, &req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json payload"})
			return
		}
		sub := strings.TrimSpace(req.SubDir)
		if strings.Contains(sub, "\x00") || strings.Contains(sub, "..") || strings.Contains(sub, `\`) || filepath.IsAbs(sub) {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "relative subdirectory without traversal segments required"})
			return
		}
		relSub := "."
		if sub != "" {
			relSub = filepath.Clean(sub)
			if relSub == ".." || strings.HasPrefix(relSub, ".."+string(filepath.Separator)) || filepath.IsAbs(relSub) {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": "requested directory escapes configured VMA backup directory"})
				return
			}
		}
		baseDir := strings.TrimSpace(os.Getenv("SPARKVE_VMA_BACKUP_DIR"))
		if baseDir == "" {
			baseDir = ".sparkve-vma-backups"
		}
		absBase, err := filepath.Abs(baseDir)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "unable to resolve VMA backup directory"})
			return
		}
		_, vmaErr := exec.LookPath("vma")
		_, zstdErr := exec.LookPath("zstd")
		root, err := os.OpenRoot(absBase)
		if err != nil {
			if os.IsNotExist(err) {
				writeJSON(w, http.StatusOK, map[string]any{
					"baseDir":           absBase,
					"scannedDir":        absBase,
					"vmaToolAvailable":  vmaErr == nil,
					"zstdToolAvailable": zstdErr == nil,
					"files":             []any{},
				})
				return
			}
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "unable to open VMA backup directory"})
			return
		}
		defer func() { _ = root.Close() }()

		stat, err := root.Lstat(relSub)
		if err != nil {
			if os.IsNotExist(err) {
				writeJSON(w, http.StatusOK, map[string]any{
					"baseDir":           absBase,
					"scannedDir":        filepath.Join(absBase, relSub),
					"vmaToolAvailable":  vmaErr == nil,
					"zstdToolAvailable": zstdErr == nil,
					"files":             []any{},
				})
				return
			}
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "symlink or target escapes VMA backup directory"})
			return
		}
		if !stat.IsDir() {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "requested path is not a directory"})
			return
		}
		dirFile, err := root.Open(relSub)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "unable to open VMA directory"})
			return
		}
		defer func() { _ = dirFile.Close() }()
		entries, err := dirFile.ReadDir(-1)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "unable to read VMA directory"})
			return
		}
		files := make([]map[string]any, 0)
		for _, entry := range entries {
			if entry.IsDir() || entry.Type()&os.ModeSymlink != 0 || !validVMAFile.MatchString(entry.Name()) {
				continue
			}
			info, err := entry.Info()
			if err != nil {
				continue
			}
			relPath := entry.Name()
			if relSub != "" && relSub != "." {
				relPath = filepath.ToSlash(filepath.Join(relSub, entry.Name()))
			}
			files = append(files, map[string]any{
				"name":         entry.Name(),
				"relativePath": relPath,
				"sizeBytes":    info.Size(),
				"modifiedAt":   info.ModTime().UTC(),
			})
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"baseDir":           absBase,
			"scannedDir":        filepath.Join(absBase, relSub),
			"vmaToolAvailable":  vmaErr == nil,
			"zstdToolAvailable": zstdErr == nil,
			"files":             files,
		})
	}))

	mux.HandleFunc("POST /api/integrations/proxmox/vma/import", store.withPerm(rbac.ActionCreateVM, func(w http.ResponseWriter, r *http.Request, p tokenPrincipal) {
		var req struct {
			VMAPath string `json:"vmaPath"`
		}
		if err := decodeJSON(w, r, 4096, &req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json payload"})
			return
		}
		trimmed := strings.TrimSpace(req.VMAPath)
		if trimmed == "" || strings.HasPrefix(trimmed, "/") || strings.Contains(trimmed, "..") || strings.ContainsRune(trimmed, '\\') || !validVMAFile.MatchString(filepath.Base(trimmed)) {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "provide a valid VMA archive path without traversal or leading slash"})
			return
		}
		var vmaInfo *vma.ArchiveInfo
		vmaInspected := false
		if rawDir := strings.TrimSpace(os.Getenv("SPARKVE_VMA_BACKUP_DIR")); rawDir != "" {
			if absBase, absErr := filepath.Abs(filepath.Clean(rawDir)); absErr == nil {
				if root, openErr := os.OpenRoot(absBase); openErr == nil {
					if stat, statErr := root.Lstat(trimmed); statErr == nil && stat.Mode().IsRegular() && stat.Mode()&os.ModeSymlink == 0 {
						if f, fErr := root.Open(trimmed); fErr == nil {
							if info, inspErr := vma.InspectArchive(f); inspErr == nil {
								vmaInfo = &info
								vmaInspected = true
							}
							_ = f.Close()
						}
					}
					_ = root.Close()
				}
			}
		}
		_, drvErr := store.driver.Capabilities(r.Context())
		msg := "VMA import unavailable: requires vma, zstd, and connected KVM/QEMU hypervisor runtime"
		if vmaInspected && drvErr != nil {
			msg = "VMA header inspected via pure-Go decoder; hypervisor runtime unavailable for VM import"
		} else if vmaInspected {
			msg = "VMA header inspected via pure-Go decoder; disk extraction and VM creation executor is not yet wired"
		}
		store.mu.Lock()
		store.recordAuditLocked(p.Actor, p.Role, "proxmox:vma-import", filepath.Base(trimmed), "local", "warning", msg)
		store.mu.Unlock()
		resp := map[string]any{
			"error":        msg,
			"code":         "VMA_IMPORT_UNAVAILABLE",
			"vmaInspected": vmaInspected,
		}
		if vmaInfo != nil {
			resp["vmaHeader"] = vmaInfo.Header
			resp["configNames"] = vmaInfo.ConfigNames
			resp["devices"] = vmaInfo.Devices
			resp["configText"] = vmaInfo.ConfigText
		}
		writeJSON(w, http.StatusServiceUnavailable, resp)
	}))

	mux.HandleFunc("POST /api/cluster/locks/force-unlock", store.withPerm(rbac.ActionManageCluster, func(w http.ResponseWriter, r *http.Request, p tokenPrincipal) {
		if p.Role != models.RoleSuperAdmin {
			store.mu.Lock()
			store.recordAuditLocked(p.Actor, p.Role, "cluster:lock-force-unlock", "resource_locks", "local", "denied", "force-unlock requires SuperAdmin role")
			store.mu.Unlock()
			writeProblem(w, r, http.StatusForbidden, "SUPERADMIN_REQUIRED", "Force-unlocking resource locks requires SuperAdmin role.")
			return
		}
		var req struct {
			VMID    string `json:"vmid"`
			Reason  string `json:"reason"`
			Confirm bool   `json:"confirm"`
		}
		if err := decodeJSON(w, r, 4096, &req); err != nil {
			writeProblem(w, r, http.StatusBadRequest, "INVALID_JSON", "Invalid JSON payload.")
			return
		}
		vmid := strings.TrimSpace(req.VMID)
		if !safeSWTPMVMIDRe.MatchString(vmid) || vmid == "." || vmid == ".." || strings.Contains(vmid, "..") {
			writeProblem(w, r, http.StatusBadRequest, "INVALID_VMID", "vmid must match ^[a-zA-Z0-9._-]{1,64}$ without '..'.")
			return
		}
		reason := strings.TrimSpace(req.Reason)
		if reason == "" || len(reason) > 500 || hasControlChars(reason) {
			writeProblem(w, r, http.StatusBadRequest, "INVALID_REASON", "reason must be 1..500 characters without control characters.")
			return
		}
		if !req.Confirm {
			writeProblem(w, r, http.StatusBadRequest, "CONFIRMATION_REQUIRED", "confirm must be true to force-unlock a resource lock.")
			return
		}
		store.mu.RLock()
		dbc := store.dbClient
		store.mu.RUnlock()
		if dbc == nil {
			writeProblem(w, r, http.StatusServiceUnavailable, "DB_UNAVAILABLE", "PostgreSQL is required for resource_locks force-unlock.")
			return
		}
		resourceKey := "vm:" + vmid
		ctx, cancel := context.WithTimeout(r.Context(), 4*time.Second)
		removed, err := dbc.DeleteResourceLock(ctx, resourceKey)
		cancel()
		if err != nil {
			if errors.Is(err, db.ErrResourceLockNotFound) {
				writeProblem(w, r, http.StatusNotFound, "LOCK_NOT_FOUND", "No active resource lock found for "+resourceKey+".")
				return
			}
			writeProblem(w, r, http.StatusServiceUnavailable, "DB_QUERY_FAILED", "Failed to delete resource lock from PostgreSQL.")
			return
		}
		store.mu.Lock()
		store.recordAuditLocked(
			p.Actor,
			p.Role,
			"cluster:lock-force-unlock",
			resourceKey,
			"local",
			"success",
			fmt.Sprintf("force-unlocked %s (holder=%s kind=%s): %s", resourceKey, removed.HolderID, removed.LockKind, reason),
		)
		store.mu.Unlock()
		writeJSON(w, http.StatusOK, map[string]any{
			"unlocked":    true,
			"executed":    true,
			"resourceKey": resourceKey,
			"removedLock": removed,
			"reason":      reason,
			"actor":       p.Actor,
		})
	}))

	// Migration Plans Queue
	mux.HandleFunc("GET /api/migrations", store.withPerm(rbac.ActionReadCluster, func(w http.ResponseWriter, r *http.Request, _ tokenPrincipal) {
		_, drvErr := store.driver.Capabilities(r.Context())
		store.mu.RLock()
		defer store.mu.RUnlock()
		writeJSON(w, http.StatusOK, map[string]any{"metadataOnly": true, "executionAvailable": drvErr == nil, "plans": store.migrationPlans})
	}))

	mux.HandleFunc("POST /api/migrations", store.withPerm(rbac.ActionMigrateVM, func(w http.ResponseWriter, r *http.Request, p tokenPrincipal) {
		var req models.MigrationPlan
		if err := decodeJSON(w, r, 16384, &req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json payload"})
			return
		}
		if !validMigSources[req.SourceType] || !validMigModes[req.Mode] || !validOrchNameSafe(req.VMName) || strings.TrimSpace(req.SourceRef) == "" || strings.TrimSpace(req.TargetNode) == "" || strings.TrimSpace(req.TargetStorage) == "" || req.VCPUs < 1 || req.VCPUs > 128 || req.MemoryMB < 256 || req.MemoryMB > 1048576 {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid migration plan"})
			return
		}
		status, payload := func() (int, map[string]any) {
			store.mu.Lock()
			defer store.mu.Unlock()
			req.ID = store.nextIDLocked("mig")
			req.Status = "planned"
			req.MetadataOnly = true
			req.CreatedAt = time.Now().UTC()
			store.migrationPlans = append([]models.MigrationPlan{req}, store.migrationPlans...)
			store.recordAuditLocked(p.Actor, p.Role, "migration:plan-create", req.VMName, "local", "success", "queued "+req.SourceType+" migration plan")
			store.enqueuePGLocked(pgWriteOp{kind: pgOpUpsertMigrationPlan, migrationPlan: req})
			return http.StatusCreated, map[string]any{"metadataOnly": true, "plan": req}
		}()
		if status < 300 {
			payload["overview"] = store.buildOverview()
		}
		writeJSON(w, status, payload)
	}))

	mux.HandleFunc("DELETE /api/migrations/{id}", store.withPerm(rbac.ActionMigrateVM, func(w http.ResponseWriter, r *http.Request, p tokenPrincipal) {
		id := r.PathValue("id")
		status, payload := func() (int, map[string]any) {
			store.mu.Lock()
			defer store.mu.Unlock()
			for i, m := range store.migrationPlans {
				if m.ID == id {
					store.migrationPlans = append(store.migrationPlans[:i], store.migrationPlans[i+1:]...)
					store.recordAuditLocked(p.Actor, p.Role, "migration:plan-delete", m.VMName, "local", "success", "removed migration plan")
					store.enqueuePGLocked(pgWriteOp{kind: pgOpDeleteMigrationPlan, id: id})
					return http.StatusOK, map[string]any{"deletedId": id}
				}
			}
			return http.StatusNotFound, map[string]any{"error": "migration plan not found"}
		}()
		if status < 300 {
			payload["overview"] = store.buildOverview()
		}
		writeJSON(w, status, payload)
	}))

	// System Updates & Safe Allowlisted Read-Only Terminal Diagnostics
	mux.HandleFunc("GET /api/system/updates", store.withPerm(rbac.ActionReadCluster, func(w http.ResponseWriter, r *http.Request, _ tokenPrincipal) {
		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()
		pkgs, probeErr := upgrade.ProbePendingPackages(ctx)
		available := true
		pkgMgr := "apt-get"
		var pendingCount any = len(pkgs)
		reason := "Read-only apt-get --just-print upgrade probe completed"
		if probeErr != nil {
			available = false
			pendingCount = nil
			if errors.Is(probeErr, upgrade.ErrAPTUnavailable) {
				pkgMgr = "unavailable"
				reason = "apt-get not found in PATH"
			} else {
				reason = sanitizeLine(probeErr.Error())
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"available":      available,
			"packageManager": pkgMgr,
			"reason":         reason,
			"pendingCount":   pendingCount,
			"checkedAt":      time.Now().UTC().Format(time.RFC3339),
		})
	}))

	mux.HandleFunc("GET /api/terminal/status", store.withPerm(rbac.ActionReadCluster, func(w http.ResponseWriter, _ *http.Request, _ tokenPrincipal) {
		writeJSON(w, http.StatusOK, map[string]any{
			"interactivePtyAvailable": console.IsPTYEnabled(),
			"allowlistedDiagnostics": []map[string]string{
				{"id": "uname", "label": "Kernel & Architecture Summary"},
				{"id": "uptime", "label": "Host Uptime & Load Average"},
				{"id": "memory", "label": "Memory Allocation (/proc/meminfo)"},
				{"id": "network", "label": "Network Interfaces & Counters"},
				{"id": "subsystems", "label": "Hypervisor & Runtime Probes"},
			},
		})
	}))

	mux.HandleFunc("POST /api/terminal/run-diagnostic", store.withPerm(rbac.ActionReadCluster, func(w http.ResponseWriter, r *http.Request, p tokenPrincipal) {
		var req struct {
			CommandID string `json:"commandId"`
		}
		if err := decodeJSON(w, r, 4096, &req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json payload"})
			return
		}
		disc := agent.DiscoverHost()
		cmdID := strings.TrimSpace(req.CommandID)
		var label, output string
		switch cmdID {
		case "uname":
			label = "Kernel & Architecture Summary"
			output = fmt.Sprintf("Hostname: %s\nOS: %s\nKernel: %s\nArch: %s\nCPU: %s (%d cores, %s)", disc.Hostname, disc.OSName, disc.Kernel, disc.Arch, disc.CPUModel, disc.CPUCores, disc.VirtExtension)
		case "uptime":
			label = "Host Uptime & Load Average"
			output = fmt.Sprintf("Uptime: %ds\nLoad Average (1m / 5m / 15m): %.2f / %.2f / %.2f", disc.UptimeSeconds, disc.LoadAverage[0], disc.LoadAverage[1], disc.LoadAverage[2])
		case "memory":
			label = "Memory Allocation (/proc/meminfo)"
			totalGiB := float64(disc.MemoryTotalBytes) / (1024 * 1024 * 1024)
			availGiB := float64(disc.MemoryAvailableBytes) / (1024 * 1024 * 1024)
			usedGiB := 0.0
			if disc.MemoryTotalBytes > disc.MemoryAvailableBytes {
				usedGiB = float64(disc.MemoryTotalBytes-disc.MemoryAvailableBytes) / (1024 * 1024 * 1024)
			}
			output = fmt.Sprintf("Total: %.2f GiB\nUsed:  %.2f GiB\nAvail: %.2f GiB", totalGiB, usedGiB, availGiB)
		case "network":
			label = "Network Interfaces & Counters"
			var nb strings.Builder
			for _, nic := range disc.Interfaces {
				kind := "external"
				if nic.Internal {
					kind = "loopback"
				}
				fmt.Fprintf(&nb, "%s (%s) MAC=%s\n  Addrs: %s\n  RX=%d bytes (%d err) · TX=%d bytes (%d err)\n", nic.Name, kind, nic.MAC, strings.Join(nic.Addresses, ", "), nic.RxBytes, nic.RxErrors, nic.TxBytes, nic.TxErrors)
			}
			output = strings.TrimSpace(nb.String())
		case "subsystems":
			label = "Hypervisor & Runtime Probes"
			var sb strings.Builder
			for _, sub := range disc.Subsystems {
				tag := "MISS"
				if sub.Available {
					tag = "OK  "
				}
				fmt.Fprintf(&sb, "[%s] %-11s %s\n", tag, sub.ID, sub.Reason)
			}
			output = strings.TrimSpace(sb.String())
		default:
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "command not in allowlisted read-only diagnostics"})
			return
		}
		store.mu.Lock()
		store.recordAuditLocked(p.Actor, p.Role, "terminal:diagnostic", cmdID, disc.Hostname, "success", "executed allowlisted read-only probe")
		store.mu.Unlock()
		writeJSON(w, http.StatusOK, map[string]any{"commandId": cmdID, "label": label, "output": output, "readOnly": true, "checkedAt": time.Now().UTC().Format(time.RFC3339)})
	}))

}
