// Package api — v0.6.0 Windows profile guard, snapshot/hotplug validators, LXC argv builders & SIEM RFC 5424 export.
package api

import (
	"net/http"
	"strings"

	"github.com/sparkve/sparkved/internal/agent"
	"github.com/sparkve/sparkved/internal/lxc"
	"github.com/sparkve/sparkved/internal/rbac"
	"github.com/sparkve/sparkved/internal/siem"
	"github.com/sparkve/sparkved/internal/vmops"
	"github.com/sparkve/sparkved/internal/winprofile"
)

func (store *Store) registerV060Routes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/windows/profiles/validate", store.withPerm(rbac.ActionReadCluster, func(w http.ResponseWriter, r *http.Request, _ tokenPrincipal) {
		var req winprofile.CheckRequest
		if err := decodeJSON(w, r, 4096, &req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json payload"})
			return
		}
		res, err := winprofile.Validate(req)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, res)
	}))

	mux.HandleFunc("POST /api/instances/hotplug/validate", store.withPerm(rbac.ActionOperateVM, func(w http.ResponseWriter, r *http.Request, _ tokenPrincipal) {
		var req vmops.HotplugRequest
		if err := decodeJSON(w, r, 4096, &req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json payload"})
			return
		}
		if err := vmops.ValidateHotplug(req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"valid": true, "executed": false})
	}))

	mux.HandleFunc("POST /api/instances/snapshots/validate-chain", store.withPerm(rbac.ActionReadVM, func(w http.ResponseWriter, r *http.Request, _ tokenPrincipal) {
		var req struct {
			Nodes         []vmops.SnapshotNode `json:"nodes"`
			DeleteTarget  string               `json:"deleteTarget,omitempty"`
			MergeChildren bool                 `json:"mergeChildren,omitempty"`
		}
		if err := decodeJSON(w, r, 16384, &req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json payload"})
			return
		}
		if req.DeleteTarget != "" {
			if err := vmops.CanDeleteSnapshot(req.Nodes, req.DeleteTarget, req.MergeChildren); err != nil {
				writeJSON(w, http.StatusConflict, map[string]string{"error": err.Error()})
				return
			}
		} else if err := vmops.ValidateChain(req.Nodes); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]bool{"valid": true})
	}))

	mux.HandleFunc("POST /api/lxc/command-preview", store.withPerm(rbac.ActionManageCluster, func(w http.ResponseWriter, r *http.Request, _ tokenPrincipal) {
		var req struct {
			Op       string `json:"op"`
			Name     string `json:"name"`
			DestName string `json:"destName,omitempty"`
			Linked   bool   `json:"linked,omitempty"`
			MemoryMB int    `json:"memoryMb,omitempty"`
			CPUCores int    `json:"cpuCores,omitempty"`
		}
		if err := decodeJSON(w, r, 4096, &req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json payload"})
			return
		}
		switch strings.ToLower(strings.TrimSpace(req.Op)) {
		case "clone":
			cmd, err := lxc.BuildCloneCommand(req.Name, req.DestName, req.Linked)
			if err != nil {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"executed": false, "command": cmd})
		case "limits":
			cfg, err := lxc.FormatCgroupLimits(req.MemoryMB, req.CPUCores)
			if err != nil {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"executed": false, "cgroup2": cfg})
		default:
			cmd, err := lxc.BuildLifecycleCommand(req.Op, req.Name)
			if err != nil {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"executed": false, "command": cmd})
		}
	}))

	mux.HandleFunc("GET /api/audit/siem-export", store.withPerm(rbac.ActionReadCluster, func(w http.ResponseWriter, _ *http.Request, _ tokenPrincipal) {
		host := agent.DiscoverHost().Hostname
		store.mu.RLock()
		lines := make([]string, 0, len(store.auditLog))
		for _, evt := range store.auditLog {
			lines = append(lines, siem.FormatRFC5424(host, evt))
		}
		store.mu.RUnlock()
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		if len(lines) > 0 {
			_, _ = w.Write([]byte(strings.Join(lines, "\n") + "\n"))
		}
	}))
}
