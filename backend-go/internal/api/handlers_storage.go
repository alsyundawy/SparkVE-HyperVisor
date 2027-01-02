// Package api — storage pools, Ceph RBD images, and Cloud-Init template handlers.
package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/sparkve/sparkved/internal/agent"
	"github.com/sparkve/sparkved/internal/models"
	"github.com/sparkve/sparkved/internal/rbac"
	"github.com/sparkve/sparkved/internal/storage"
)

type liveStorageProber struct{}

func (liveStorageProber) Probe(ctx context.Context, cfg storage.PoolConfig) storage.ProbeResult {
	now := time.Now().UTC()
	spec, _ := storage.LookupBackend(cfg.Type)
	res := storage.ProbeResult{
		PoolName:       cfg.Name,
		Backend:        spec.Type,
		Class:          spec.Class,
		Status:         storage.ProbeUnavailable,
		NonDestructive: true,
		CheckedAt:      now,
	}
	switch spec.Type {
	case "ZFS":
		target := cfg.PoolName
		if target == "" {
			target = cfg.Name
		}
		for _, hp := range agent.ProbeZFSPools() {
			if strings.EqualFold(hp.Name, target) || strings.EqualFold(hp.Name, cfg.Name) {
				totalGB := hp.SizeBytes / (1024 * 1024 * 1024)
				availGB := hp.FreeBytes / (1024 * 1024 * 1024)
				res.Status = storage.ProbeVerified
				res.TotalGB = &totalGB
				res.AvailableGB = &availGB
				res.Message = "Verified live OpenZFS pool " + hp.Name + " (" + hp.Health + ")"
				return res
			}
		}
		res.Message = "OpenZFS pool not found on host"
		return res
	case "Ceph-RBD":
		cephStatus := agent.ProbeCephStatus()
		if !cephStatus.Available {
			res.Message = "Ceph cluster unavailable on host"
			return res
		}
		poolName := cfg.PoolName
		if poolName == "" {
			poolName = cfg.Name
		}
		if _, err := agent.ListRBDImages(ctx, poolName); err == nil {
			res.Status = storage.ProbeVerified
			res.Message = "Verified live Ceph-RBD pool " + poolName + " (" + cephStatus.Health + ")"
			return res
		}
		res.Message = "Ceph-RBD pool could not be queried read-only"
		return res
	case "Local", "Btrfs":
		if !isValidStoragePath(cfg.Path) {
			res.Status = storage.ProbeInvalid
			res.Message = "invalid storage path"
			return res
		}
		info, err := os.Stat(cfg.Path)
		if err != nil || !info.IsDir() {
			res.Message = "storage directory not accessible on host"
			return res
		}
		res.Status = storage.ProbeVerified
		res.Message = "Verified existing host directory (read-only stat)"
		return res
	default:
		res.Message = fmt.Sprintf("read-only live probe adapter not wired for backend %s on this host", spec.Type)
		return res
	}
}

func storagePoolToConfig(p models.StoragePool) storage.PoolConfig {
	contents := storage.NormalizeLegacyContent(p.Content)
	if len(contents) == 0 {
		if spec, ok := storage.LookupBackend(p.Type); ok && len(spec.AllowedContentTypes) > 0 {
			contents = []string{spec.AllowedContentTypes[0]}
		}
	}
	return storage.PoolConfig{
		Name:         p.Name,
		Type:         p.Type,
		Path:         p.Path,
		PoolName:     p.PoolName,
		Monitors:     p.Monitors,
		SecretRef:    p.SecretRef,
		ContentTypes: contents,
		Shared:       p.Shared,
		Enabled:      p.Enabled,
		TotalGB:      p.TotalGB,
	}
}

func isValidStoragePath(p string) bool {
	if strings.TrimSpace(p) == "" || strings.Contains(p, "..") || strings.ContainsAny(p, "\r\n\x00") {
		return false
	}
	return filepath.IsAbs(p)
}

func (store *Store) registerStorageRoutes(mux *http.ServeMux) {
	// Storage definitions verified live against OpenZFS and Ceph-RBD pools
	mux.HandleFunc("GET /api/storages", store.withPerm(rbac.ActionReadCluster, func(w http.ResponseWriter, r *http.Request, _ tokenPrincipal) {
		hostPools := agent.ProbeZFSPools()
		cephStatus := agent.ProbeCephStatus()
		store.mu.RLock()
		storagesCopy := make([]models.StoragePool, len(store.storages))
		copy(storagesCopy, store.storages)
		store.mu.RUnlock()
		enriched := enrichStorages(r.Context(), storagesCopy, hostPools, cephStatus)
		writeJSON(w, http.StatusOK, map[string]any{
			"metadataOnly":      len(hostPools) == 0 && !cephStatus.Available,
			"appliedToHost":     false,
			"storages":          enriched,
			"hostPools":         hostPools,
			"cephStatus":        cephStatus,
			"supportedBackends": storage.SupportedBackends(),
			"contentAllowlist":  storage.ContentAllowlist(),
		})
	}))

	mux.HandleFunc("GET /api/storages/capabilities", store.withPerm(rbac.ActionReadCluster, func(w http.ResponseWriter, _ *http.Request, _ tokenPrincipal) {
		writeJSON(w, http.StatusOK, map[string]any{
			"backends":           storage.SupportedBackends(),
			"contentAllowlist":   storage.ContentAllowlist(),
			"poolClasses":        []storage.PoolClass{storage.ClassFile, storage.ClassBlock, storage.ClassHybrid},
			"nonDestructiveOnly": true,
			"appliedToHost":      false,
		})
	}))

	mux.HandleFunc("POST /api/storages/validate", store.withPerm(rbac.ActionManageStorage, func(w http.ResponseWriter, r *http.Request, _ tokenPrincipal) {
		var cfg storage.PoolConfig
		if err := decodeJSON(w, r, 16384, &cfg); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json payload"})
			return
		}
		if err := storage.ValidatePoolConfig(cfg); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		spec, _ := storage.LookupBackend(cfg.Type)
		writeJSON(w, http.StatusOK, map[string]any{
			"valid":              true,
			"appliedToHost":      false,
			"nonDestructiveOnly": true,
			"backendSpec":        spec,
		})
	}))

	mux.HandleFunc("POST /api/storages/{id}/probe", store.withPerm(rbac.ActionReadCluster, func(w http.ResponseWriter, r *http.Request, _ tokenPrincipal) {
		id := r.PathValue("id")
		store.mu.RLock()
		var target *models.StoragePool
		for i := range store.storages {
			if store.storages[i].ID == id || strings.EqualFold(store.storages[i].Name, id) {
				cp := store.storages[i]
				target = &cp
				break
			}
		}
		store.mu.RUnlock()
		if target == nil {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "storage pool not found"})
			return
		}
		cfg := storagePoolToConfig(*target)
		probeRes, err := storage.ValidateAndProbe(r.Context(), cfg, liveStorageProber{})
		status := http.StatusOK
		if err != nil {
			status = http.StatusBadRequest
		}
		writeJSON(w, status, map[string]any{
			"appliedToHost": false,
			"probe":         probeRes,
		})
	}))

	mux.HandleFunc("POST /api/storages", store.withPerm(rbac.ActionManageStorage, func(w http.ResponseWriter, r *http.Request, p tokenPrincipal) {
		var req models.StoragePool
		if err := decodeJSON(w, r, 16384, &req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json payload"})
			return
		}
		if !validPoolName.MatchString(req.Name) || !validStorageTypes[req.Type] || req.TotalGB < 64 || !isValidStoragePath(req.Path) || !isValidSecretRefGo(req.SecretRef) {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid storage pool configuration (secretRef must start with env: or vault:)"})
			return
		}
		hostPools := agent.ProbeZFSPools()
		cephStatus := agent.ProbeCephStatus()
		req = verifyStoragePoolHost(r.Context(), req, hostPools, cephStatus)
		status, payload := func() (int, map[string]any) {
			store.mu.Lock()
			defer store.mu.Unlock()
			for _, s := range store.storages {
				if strings.EqualFold(s.Name, req.Name) {
					return http.StatusConflict, map[string]any{"error": "storage pool already exists"}
				}
			}
			req.ID = store.nextIDLocked("str")
			req.Enabled = true
			req.IOPS = nil
			req.LatencyMs = nil
			store.storages = append(store.storages, req)
			store.recordAuditLocked(p.Actor, p.Role, "storage:create", req.Name, "local", "success", req.VerificationNote)
			store.enqueuePGLocked(pgWriteOp{kind: pgOpUpsertStoragePool, storagePool: req})
			return http.StatusCreated, map[string]any{"metadataOnly": req.MetadataOnly, "appliedToHost": false, "pool": req}
		}()
		if status < 300 {
			payload["overview"] = store.buildOverview()
		}
		writeJSON(w, status, payload)
	}))

	mux.HandleFunc("PUT /api/storages/{id}", store.withPerm(rbac.ActionManageStorage, func(w http.ResponseWriter, r *http.Request, p tokenPrincipal) {
		id := r.PathValue("id")
		var req models.StoragePool
		if err := decodeJSON(w, r, 16384, &req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json payload"})
			return
		}
		if (req.Name != "" && !validPoolName.MatchString(req.Name)) || (req.Type != "" && !validStorageTypes[req.Type]) || (req.Path != "" && !isValidStoragePath(req.Path)) || !isValidSecretRefGo(req.SecretRef) {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid storage pool update (secretRef must start with env: or vault:)"})
			return
		}
		if req.TotalGB != 0 && req.TotalGB < 64 {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "totalGb must be at least 64 GiB"})
			return
		}
		hostPools := agent.ProbeZFSPools()
		cephStatus := agent.ProbeCephStatus()
		store.mu.RLock()
		var candidate models.StoragePool
		found := false
		for _, s := range store.storages {
			if s.ID == id {
				candidate = s
				found = true
				break
			}
		}
		store.mu.RUnlock()
		if !found {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "storage pool not found"})
			return
		}
		if req.Name != "" {
			candidate.Name = req.Name
		}
		if req.Type != "" {
			candidate.Type = req.Type
		}
		if req.Content != "" {
			candidate.Content = req.Content
		}
		if req.Path != "" {
			candidate.Path = req.Path
		}
		if req.TotalGB >= 64 {
			candidate.TotalGB = req.TotalGB
		}
		if req.PoolName != "" {
			candidate.PoolName = req.PoolName
		}
		if req.Monitors != "" {
			candidate.Monitors = req.Monitors
		}
		if req.SecretRef != "" {
			candidate.SecretRef = req.SecretRef
		}
		candidate.Shared = req.Shared
		candidate.Enabled = req.Enabled
		candidate = verifyStoragePoolHost(r.Context(), candidate, hostPools, cephStatus)

		status, payload := func() (int, map[string]any) {
			store.mu.Lock()
			defer store.mu.Unlock()
			idx := -1
			for i, s := range store.storages {
				if s.ID == id {
					idx = i
					break
				}
			}
			if idx == -1 {
				return http.StatusNotFound, map[string]any{"error": "storage pool not found"}
			}
			for _, s := range store.storages {
				if s.ID != id && strings.EqualFold(s.Name, candidate.Name) {
					return http.StatusConflict, map[string]any{"error": "storage pool name already exists"}
				}
			}
			// Merge onto live entry under lock so concurrent metadata fields are not clobbered.
			live := store.storages[idx]
			if req.Name != "" {
				live.Name = candidate.Name
			}
			if req.Type != "" {
				live.Type = candidate.Type
			}
			if req.Content != "" {
				live.Content = candidate.Content
			}
			if req.Path != "" {
				live.Path = candidate.Path
			}
			if req.TotalGB >= 64 {
				live.TotalGB = candidate.TotalGB
			}
			if req.PoolName != "" {
				live.PoolName = candidate.PoolName
			}
			if req.Monitors != "" {
				live.Monitors = candidate.Monitors
			}
			if req.SecretRef != "" {
				live.SecretRef = candidate.SecretRef
			}
			live.Shared = candidate.Shared
			live.Enabled = candidate.Enabled
			live.Verified = candidate.Verified
			live.MetadataOnly = candidate.MetadataOnly
			live.VerificationNote = candidate.VerificationNote
			live.UsedGB = candidate.UsedGB
			store.storages[idx] = live
			store.recordAuditLocked(p.Actor, p.Role, "storage:update", live.Name, "local", "success", live.VerificationNote)
			store.enqueuePGLocked(pgWriteOp{kind: pgOpUpsertStoragePool, storagePool: live})
			return http.StatusOK, map[string]any{"metadataOnly": live.MetadataOnly, "appliedToHost": false, "pool": live}
		}()
		if status < 300 {
			payload["overview"] = store.buildOverview()
		}
		writeJSON(w, status, payload)
	}))

	mux.HandleFunc("DELETE /api/storages/{id}", store.withPerm(rbac.ActionManageStorage, func(w http.ResponseWriter, r *http.Request, p tokenPrincipal) {
		id := r.PathValue("id")
		status, payload := func() (int, map[string]any) {
			store.mu.Lock()
			defer store.mu.Unlock()
			for i, s := range store.storages {
				if s.ID == id {
					for _, b := range store.backups {
						if b.TargetStorage == s.ID || strings.EqualFold(b.TargetStorage, s.Name) {
							return http.StatusConflict, map[string]any{"error": "storage pool is referenced by backup schedule " + b.Name}
						}
					}
					store.storages = append(store.storages[:i], store.storages[i+1:]...)
					store.recordAuditLocked(p.Actor, p.Role, "storage:delete", s.Name, "local", "success", "removed storage definition")
					store.enqueuePGLocked(pgWriteOp{kind: pgOpDeleteStoragePool, id: id})
					return http.StatusOK, map[string]any{"deletedId": id}
				}
			}
			return http.StatusNotFound, map[string]any{"error": "storage pool not found"}
		}()
		if status < 300 {
			payload["overview"] = store.buildOverview()
		}
		writeJSON(w, status, payload)
	}))

	mux.HandleFunc("GET /api/storages/{id}/rbd-images", store.withPerm(rbac.ActionReadCluster, func(w http.ResponseWriter, r *http.Request, _ tokenPrincipal) {
		pool, errMsg, bad := store.resolveRBDPool(r.PathValue("id"))
		if bad {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": errMsg})
			return
		}
		imgs, err := agent.ListRBDImages(r.Context(), pool)
		if err != nil {
			if errors.Is(err, agent.ErrCephUnavailable) {
				writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "Ceph RBD CLI/cluster is unavailable on this host", "code": "CEPH_UNAVAILABLE"})
				return
			}
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"pool": pool, "images": imgs})
	}))

	mux.HandleFunc("POST /api/storages/{id}/rbd-images", store.withPerm(rbac.ActionManageStorage, func(w http.ResponseWriter, r *http.Request, p tokenPrincipal) {
		pool, errMsg, bad := store.resolveRBDPool(r.PathValue("id"))
		if bad {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": errMsg})
			return
		}
		var req struct {
			Name   string `json:"name"`
			SizeGB int    `json:"sizeGb"`
		}
		if err := decodeJSON(w, r, 4096, &req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json payload"})
			return
		}
		if err := agent.CreateRBDImage(r.Context(), pool, req.Name, req.SizeGB); err != nil {
			if errors.Is(err, agent.ErrCephUnavailable) {
				writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "Ceph RBD CLI/cluster is unavailable on this host", "code": "CEPH_UNAVAILABLE"})
				return
			}
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		store.mu.Lock()
		store.recordAuditLocked(p.Actor, p.Role, "storage:rbd-create", pool+"/"+req.Name, "local", "success", fmt.Sprintf("created %d GiB RBD format v2 volume", req.SizeGB))
		store.mu.Unlock()
		writeJSON(w, http.StatusCreated, map[string]any{"created": true, "pool": pool, "name": req.Name, "sizeGb": req.SizeGB})
	}))

	mux.HandleFunc("DELETE /api/storages/{id}/rbd-images/{imageName}", store.withPerm(rbac.ActionManageStorage, func(w http.ResponseWriter, r *http.Request, p tokenPrincipal) {
		pool, errMsg, bad := store.resolveRBDPool(r.PathValue("id"))
		if bad {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": errMsg})
			return
		}
		imageName := r.PathValue("imageName")
		if err := agent.DeleteRBDImage(r.Context(), pool, imageName); err != nil {
			if errors.Is(err, agent.ErrCephUnavailable) {
				writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "Ceph RBD CLI/cluster is unavailable on this host", "code": "CEPH_UNAVAILABLE"})
				return
			}
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		store.mu.Lock()
		store.recordAuditLocked(p.Actor, p.Role, "storage:rbd-delete", pool+"/"+imageName, "local", "success", "deleted RBD volume")
		store.mu.Unlock()
		writeJSON(w, http.StatusOK, map[string]any{"deleted": true, "pool": pool, "imageName": imageName})
	}))

	// Images & Cloud-Init metadata + bounded streaming ISO upload
	store.registerImageRoutes(mux)

	mux.HandleFunc("GET /api/cloudinit-templates", store.withPerm(rbac.ActionReadCluster, func(w http.ResponseWriter, _ *http.Request, _ tokenPrincipal) {
		store.mu.RLock()
		defer store.mu.RUnlock()
		writeJSON(w, http.StatusOK, map[string]any{"metadataOnly": true, "templates": store.ciTpls})
	}))

	mux.HandleFunc("POST /api/cloudinit-templates", store.withPerm(rbac.ActionManageStorage, func(w http.ResponseWriter, r *http.Request, p tokenPrincipal) {
		var req models.CloudInitTemplate
		if err := decodeJSON(w, r, 16384, &req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json payload"})
			return
		}
		if !validTemplateName.MatchString(req.Name) || len(req.UserDataSnippet) < 10 {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid cloud-init template"})
			return
		}
		status, payload := func() (int, map[string]any) {
			store.mu.Lock()
			defer store.mu.Unlock()
			for _, t := range store.ciTpls {
				if strings.EqualFold(t.Name, req.Name) {
					return http.StatusConflict, map[string]any{"error": "cloud-init template name already exists"}
				}
			}
			req.ID = store.nextIDLocked("ci")
			req.UpdatedAt = time.Now().UTC()
			store.ciTpls = append([]models.CloudInitTemplate{req}, store.ciTpls...)
			tplCopy := req
			if req.Packages != nil {
				pkgs := make([]string, len(req.Packages))
				copy(pkgs, req.Packages)
				tplCopy.Packages = pkgs
			}
			store.recordAuditLocked(p.Actor, p.Role, "cloudinit:create", req.Name, "local", "success", "saved cloud-init profile")
			store.enqueuePGLocked(pgWriteOp{kind: pgOpUpsertCloudInitTemplate, cloudInitTpl: tplCopy})
			return http.StatusCreated, map[string]any{"metadataOnly": true, "template": tplCopy}
		}()
		if status < 300 {
			payload["overview"] = store.buildOverview()
		}
		writeJSON(w, status, payload)
	}))

	mux.HandleFunc("PUT /api/cloudinit-templates/{id}", store.withPerm(rbac.ActionManageStorage, func(w http.ResponseWriter, r *http.Request, p tokenPrincipal) {
		id := r.PathValue("id")
		var req models.CloudInitTemplate
		if err := decodeJSON(w, r, 16384, &req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json payload"})
			return
		}
		status, payload := func() (int, map[string]any) {
			store.mu.Lock()
			defer store.mu.Unlock()
			idx := -1
			for i, t := range store.ciTpls {
				if t.ID == id {
					idx = i
					break
				}
			}
			if idx == -1 {
				return http.StatusNotFound, map[string]any{"error": "cloud-init template not found"}
			}
			if req.Name != "" {
				if !validTemplateName.MatchString(req.Name) {
					return http.StatusBadRequest, map[string]any{"error": "invalid template name"}
				}
				for _, t := range store.ciTpls {
					if t.ID != id && strings.EqualFold(t.Name, req.Name) {
						return http.StatusConflict, map[string]any{"error": "cloud-init template name already exists"}
					}
				}
				store.ciTpls[idx].Name = req.Name
			}
			if req.OSFamily != "" {
				store.ciTpls[idx].OSFamily = req.OSFamily
			}
			if req.DefaultUser != "" {
				store.ciTpls[idx].DefaultUser = req.DefaultUser
			}
			if req.Packages != nil {
				store.ciTpls[idx].Packages = req.Packages
			}
			store.ciTpls[idx].SSHKeyConfigured = req.SSHKeyConfigured
			if req.UserDataSnippet != "" {
				if len(strings.TrimSpace(req.UserDataSnippet)) < 10 {
					return http.StatusBadRequest, map[string]any{"error": "userDataSnippet must be at least 10 characters"}
				}
				store.ciTpls[idx].UserDataSnippet = req.UserDataSnippet
			}
			store.ciTpls[idx].UpdatedAt = time.Now().UTC()
			tplCopy := store.ciTpls[idx]
			if tplCopy.Packages != nil {
				pkgs := make([]string, len(tplCopy.Packages))
				copy(pkgs, tplCopy.Packages)
				tplCopy.Packages = pkgs
			}
			store.recordAuditLocked(p.Actor, p.Role, "cloudinit:update", tplCopy.Name, "local", "success", "updated cloud-init profile")
			store.enqueuePGLocked(pgWriteOp{kind: pgOpUpsertCloudInitTemplate, cloudInitTpl: tplCopy})
			return http.StatusOK, map[string]any{"metadataOnly": true, "template": tplCopy}
		}()
		if status < 300 {
			payload["overview"] = store.buildOverview()
		}
		writeJSON(w, status, payload)
	}))

	mux.HandleFunc("DELETE /api/cloudinit-templates/{id}", store.withPerm(rbac.ActionManageStorage, func(w http.ResponseWriter, r *http.Request, p tokenPrincipal) {
		id := r.PathValue("id")
		status, payload := func() (int, map[string]any) {
			store.mu.Lock()
			defer store.mu.Unlock()
			for i, t := range store.ciTpls {
				if t.ID == id {
					store.ciTpls = append(store.ciTpls[:i], store.ciTpls[i+1:]...)
					store.recordAuditLocked(p.Actor, p.Role, "cloudinit:delete", t.Name, "local", "success", "deleted cloud-init profile")
					store.enqueuePGLocked(pgWriteOp{kind: pgOpDeleteCloudInitTemplate, id: id})
					return http.StatusOK, map[string]any{"deletedId": id}
				}
			}
			return http.StatusNotFound, map[string]any{"error": "cloud-init template not found"}
		}()
		if status < 300 {
			payload["overview"] = store.buildOverview()
		}
		writeJSON(w, status, payload)
	}))

}
