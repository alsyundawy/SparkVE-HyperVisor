// Package api — v0.10.0 Windows domain XML, IPMI/Redfish fencing, LXC listing, SAN/SDN/orchestrator live probes, native VMA inspect & SLO evaluator.
package api

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/sparkve/sparkved/internal/chaos"
	"github.com/sparkve/sparkved/internal/fence"
	"github.com/sparkve/sparkved/internal/lxc"
	"github.com/sparkve/sparkved/internal/orchestrator"
	"github.com/sparkve/sparkved/internal/rbac"
	"github.com/sparkve/sparkved/internal/sdn"
	"github.com/sparkve/sparkved/internal/smart"
	"github.com/sparkve/sparkved/internal/vma"
	"github.com/sparkve/sparkved/internal/winprofile"
)

func (store *Store) registerV100Routes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/windows/domain-xml", store.withPerm(rbac.ActionCreateVM, func(w http.ResponseWriter, r *http.Request, _ tokenPrincipal) {
		var spec winprofile.DomainSpec
		if err := decodeJSON(w, r, 8192, &spec); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json payload"})
			return
		}
		xmlOut, err := winprofile.BuildDomainXML(spec)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"appliedToHost": false,
			"xml":           xmlOut,
		})
	}))

	mux.HandleFunc("POST /api/cluster/fence/plan", store.withPerm(rbac.ActionManageCluster, func(w http.ResponseWriter, r *http.Request, _ tokenPrincipal) {
		var req struct {
			BMCHost  string                 `json:"bmcHost,omitempty"`
			Username string                 `json:"username,omitempty"`
			Op       string                 `json:"op,omitempty"`
			Redfish  *fence.RedfishRequest  `json:"redfish,omitempty"`
			Members  []fence.FailoverMember `json:"members,omitempty"`
		}
		if err := decodeJSON(w, r, 8192, &req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json payload"})
			return
		}
		wdOK, wdPath := fence.ProbeWatchdogDevice()
		out := map[string]any{
			"watchdogAvailable": wdOK,
			"watchdogDevice":    wdPath,
			"failoverOrder":     fence.PlanFailoverOrder(req.Members),
		}
		if req.BMCHost != "" {
			cmd, err := fence.BuildIPMICommand(req.BMCHost, req.Username, req.Op)
			if err != nil {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
				return
			}
			out["ipmiCommand"] = cmd
		}
		if req.Redfish != nil {
			if _, err := fence.ValidateRedfishRequest(*req.Redfish); err != nil {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
				return
			}
			out["redfishValidated"] = true
		}
		writeJSON(w, http.StatusOK, out)
	}))

	mux.HandleFunc("POST /api/cluster/fence/redfish-reset", store.withPerm(rbac.ActionManageCluster, func(w http.ResponseWriter, r *http.Request, p tokenPrincipal) {
		var req fence.RedfishRequest
		if err := decodeJSON(w, r, 4096, &req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json payload"})
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()
		status, err := fence.ExecuteRedfishReset(ctx, req)
		if err != nil {
			store.mu.Lock()
			store.recordAuditLocked(p.Actor, p.Role, "ha:redfish-reset", req.Endpoint, "local", "warning", "failed reset="+req.ResetType+": "+err.Error())
			store.mu.Unlock()
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": err.Error(), "code": "REDFISH_FAILED"})
			return
		}
		store.mu.Lock()
		store.recordAuditLocked(p.Actor, p.Role, "ha:redfish-reset", req.Endpoint, "local", "warning", "reset="+req.ResetType)
		store.mu.Unlock()
		writeJSON(w, http.StatusOK, map[string]any{"statusCode": status})
	}))

	mux.HandleFunc("GET /api/lxc/containers", store.withPerm(rbac.ActionReadCluster, func(w http.ResponseWriter, r *http.Request, _ tokenPrincipal) {
		ctx, cancel := context.WithTimeout(r.Context(), 6*time.Second)
		defer cancel()
		list, err := lxc.ListHostContainers(ctx)
		if err != nil {
			code := "LXC_FAILED"
			if errors.Is(err, lxc.ErrLXCUnavailable) {
				code = "LXC_UNAVAILABLE"
			}
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": err.Error(), "code": code})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"count": len(list), "containers": list})
	}))

	mux.HandleFunc("GET /api/storage/discovery", store.withPerm(rbac.ActionReadCluster, func(w http.ResponseWriter, r *http.Request, _ tokenPrincipal) {
		ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
		defer cancel()
		writeJSON(w, http.StatusOK, smart.ProbeHostStorageDiscovery(ctx))
	}))

	mux.HandleFunc("GET /api/network/runtime", store.withPerm(rbac.ActionReadCluster, func(w http.ResponseWriter, r *http.Request, _ tokenPrincipal) {
		ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
		defer cancel()
		writeJSON(w, http.StatusOK, sdn.ProbeRuntime(ctx))
	}))

	mux.HandleFunc("GET /api/orchestrators/{kind}/runtime", store.withPerm(rbac.ActionReadCluster, func(w http.ResponseWriter, r *http.Request, _ tokenPrincipal) {
		w.Header().Set("Deprecation", "true")
		ctx, cancel := context.WithTimeout(r.Context(), 6*time.Second)
		defer cancel()
		kind := strings.ToLower(strings.TrimSpace(r.PathValue("kind")))
		res, err := orchestrator.ProbeRuntime(ctx, kind)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		if !res.Available && (kind == "docker" || kind == "podman") {
			if out, ok := probeOrchContainersViaHelper(ctx, kind); ok {
				res.Available = true
				res.Output = out
			}
		} else if !res.Available && kind == "vagrant" {
			if out, ok := probeOrchVagrantViaHelper(ctx); ok {
				res.Available = true
				res.Output = out
			}
		}
		w.Header().Set("Link", "</api/ops/"+kind+"/telemetry>; rel=\"successor-version\"")
		writeJSON(w, http.StatusOK, res)
	}))

	mux.HandleFunc("POST /api/cluster/slo/calculate", store.withPerm(rbac.ActionReadCluster, func(w http.ResponseWriter, r *http.Request, _ tokenPrincipal) {
		var m chaos.DrillMeasurement
		if err := decodeJSON(w, r, 4096, &m); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json payload"})
			return
		}
		rep, err := chaos.Evaluate(m)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, rep)
	}))

	mux.HandleFunc("POST /api/integrations/proxmox/vma/inspect", store.withPerm(rbac.ActionReadCluster, func(w http.ResponseWriter, r *http.Request, _ tokenPrincipal) {
		var req struct {
			Filename string `json:"filename"`
		}
		if err := decodeJSON(w, r, 2048, &req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json payload"})
			return
		}
		clean := strings.TrimSpace(req.Filename)
		if !validVMAFile.MatchString(clean) || strings.Contains(clean, "..") || strings.ContainsAny(clean, "/\\") {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid VMA filename"})
			return
		}
		dir := strings.TrimSpace(os.Getenv("SPARKVE_VMA_BACKUP_DIR"))
		if dir == "" {
			dir = ".sparkve-vma-backups"
		}
		absDir, absErr := filepath.Abs(filepath.Clean(dir))
		if absErr != nil {
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "VMA backup directory unavailable", "code": "VMA_DIR_UNAVAILABLE"})
			return
		}
		root, err := os.OpenRoot(absDir)
		if err != nil {
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "VMA backup directory unavailable", "code": "VMA_DIR_UNAVAILABLE"})
			return
		}
		defer func() { _ = root.Close() }()
		infoStat, statErr := root.Stat(clean)
		if statErr != nil || infoStat.IsDir() {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "VMA archive not found"})
			return
		}
		f, err := root.Open(clean)
		if err != nil {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "VMA archive not found"})
			return
		}
		defer func() { _ = f.Close() }()
		info, err := vma.InspectArchive(f)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, info)
	}))
}
