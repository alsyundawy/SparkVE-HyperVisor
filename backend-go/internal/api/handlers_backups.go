// Package api — backup schedule and archive management handlers.
package api

import (
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/sparkve/sparkved/internal/backup"
	"github.com/sparkve/sparkved/internal/models"
	"github.com/sparkve/sparkved/internal/rbac"
)

var safeSWTPMVMIDRe = regexp.MustCompile(`^[a-zA-Z0-9._-]{1,64}$`)

func (store *Store) handleBackupPruneSimulate(w http.ResponseWriter, r *http.Request, _ tokenPrincipal) {
	var req struct {
		Archives []backup.PruneArchive `json:"archives,omitempty"`
		Policy   backup.PrunePolicy    `json:"policy"`
		Now      *time.Time            `json:"now,omitempty"`
	}
	if err := decodeJSON(w, r, 128*1024, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json payload"})
		return
	}
	if len(req.Archives) > 2000 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "too many archives (max 2000)"})
		return
	}
	for _, v := range []int{
		req.Policy.KeepLast,
		req.Policy.KeepHourly,
		req.Policy.KeepDaily,
		req.Policy.KeepWeekly,
		req.Policy.KeepMonthly,
		req.Policy.KeepYearly,
	} {
		if v < 0 || v > 10000 {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "retention policy values must be within 0..10000"})
			return
		}
	}
	if req.Policy.MaxProtectedBackups < 0 || req.Policy.MaxProtectedBackups > 1000 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "maxProtectedBackups must be within 0..1000"})
		return
	}
	archives := req.Archives
	if len(archives) == 0 {
		store.mu.RLock()
		archives = make([]backup.PruneArchive, 0, len(store.archives))
		for _, a := range store.archives {
			archives = append(archives, backup.PruneArchive{
				ID:        a.ID,
				VMID:      a.VMID,
				VMName:    a.VMName,
				Storage:   a.Storage,
				CreatedAt: a.CreatedAt,
				SizeGB:    a.SizeGB,
				Protected: false,
			})
		}
		store.mu.RUnlock()
	}
	refNow := time.Now().UTC()
	if req.Now != nil && !req.Now.IsZero() {
		refNow = req.Now.UTC()
	}
	summary := backup.SimulatePruneSummary(archives, req.Policy, refNow)
	writeJSON(w, http.StatusOK, map[string]any{
		"dryRun":              true,
		"appliedToHost":       false,
		"evaluatedAt":         refNow,
		"total":               summary.Total,
		"keepCount":           summary.KeepCount,
		"removeCount":         summary.RemoveCount,
		"protectedCount":      summary.ProtectedCount,
		"reclaimableGb":       summary.ReclaimableGB,
		"maxProtectedReached": summary.MaxProtectedReached,
		"decisions":           summary.Decisions,
	})
}

func writeSWTPMArchiveAtomic(dir string, root *os.Root, fileName string, data []byte) error {
	tmpFile, err := os.CreateTemp(dir, ".sparkve-swtpm-*.tmp")
	if err != nil {
		return err
	}
	tmpName := filepath.Base(tmpFile.Name())
	closed := false
	committed := false
	defer func() {
		if !closed {
			_ = tmpFile.Close()
		}
		if !committed {
			_ = root.Remove(tmpName)
		}
	}()
	if err := tmpFile.Chmod(0o600); err != nil {
		return err
	}
	if _, err := tmpFile.Write(data); err != nil {
		return err
	}
	if err := tmpFile.Sync(); err != nil {
		return err
	}
	closed = true
	if err := tmpFile.Close(); err != nil {
		return err
	}
	if err := root.Rename(tmpName, fileName); err != nil {
		return err
	}
	committed = true
	d, err := root.Open(".")
	if err != nil {
		return err
	}
	syncErr := d.Sync()
	closeErr := d.Close()
	if syncErr != nil {
		return syncErr
	}
	return closeErr
}

func resolveSWTPMStateDir(vmid string) (string, error) {
	swtpmRoot := strings.TrimSpace(os.Getenv("SPARKVE_SWTPM_DIR"))
	if swtpmRoot == "" {
		swtpmRoot = "/var/lib/libvirt/swtpm"
	}
	absRoot, err := filepath.Abs(filepath.Clean(swtpmRoot))
	if err != nil || absRoot == "/" || strings.Contains(absRoot, "..") {
		return "", errors.New("invalid swtpm root directory")
	}
	root, err := os.OpenRoot(absRoot)
	if err != nil {
		return "", err
	}
	defer func() { _ = root.Close() }()

	vmInfo, err := root.Lstat(vmid)
	if err != nil {
		return "", err
	}
	if vmInfo.Mode()&os.ModeSymlink != 0 {
		return "", backup.ErrSWTPMSymlink
	}
	if !vmInfo.IsDir() {
		return "", backup.ErrSWTPMNotRegular
	}
	tpm2Rel := filepath.Join(vmid, "tpm2")
	tpm2Info, err := root.Lstat(tpm2Rel)
	if err == nil {
		if tpm2Info.Mode()&os.ModeSymlink != 0 {
			return "", backup.ErrSWTPMSymlink
		}
		if tpm2Info.IsDir() {
			return filepath.Join(absRoot, tpm2Rel), nil
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	return filepath.Join(absRoot, vmid), nil
}

func (store *Store) handleBackupSWTPMPackage(w http.ResponseWriter, r *http.Request, p tokenPrincipal) {
	var req struct {
		VMID   string `json:"vmid"`
		DryRun *bool  `json:"dryRun,omitempty"`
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
	dryRun := true
	if req.DryRun != nil {
		dryRun = *req.DryRun
	}

	stateDir, err := resolveSWTPMStateDir(vmid)
	if err != nil {
		switch {
		case errors.Is(err, os.ErrNotExist):
			writeProblem(w, r, http.StatusNotFound, "SWTPM_STATE_NOT_FOUND", "swtpm NVRAM state directory not found for VM.")
		case errors.Is(err, backup.ErrSWTPMSymlink), errors.Is(err, backup.ErrSWTPMTraversal), errors.Is(err, backup.ErrSWTPMNotRegular):
			writeProblem(w, r, http.StatusBadRequest, "INVALID_SWTPM_PATH", err.Error())
		default:
			writeProblem(w, r, http.StatusServiceUnavailable, "SWTPM_DIR_UNAVAILABLE", "Unable to resolve swtpm state directory.")
		}
		return
	}

	tarBytes, manifest, err := backup.PackageSWTPMState(stateDir, vmid)
	if err != nil {
		switch {
		case errors.Is(err, backup.ErrSWTPMNoStateFiles), errors.Is(err, os.ErrNotExist):
			writeProblem(w, r, http.StatusNotFound, "SWTPM_STATE_NOT_FOUND", err.Error())
		case errors.Is(err, backup.ErrSWTPMFileTooLarge):
			writeProblem(w, r, http.StatusRequestEntityTooLarge, "SWTPM_STATE_TOO_LARGE", err.Error())
		case errors.Is(err, backup.ErrSWTPMSymlink), errors.Is(err, backup.ErrSWTPMTraversal), errors.Is(err, backup.ErrSWTPMNotRegular):
			writeProblem(w, r, http.StatusBadRequest, "INVALID_SWTPM_STATE", err.Error())
		default:
			writeProblem(w, r, http.StatusInternalServerError, "SWTPM_PACKAGE_FAILED", "Failed to package swtpm NVRAM state.")
		}
		return
	}

	if dryRun {
		writeJSON(w, http.StatusOK, map[string]any{
			"dryRun":    true,
			"manifest":  manifest,
			"encrypted": false,
			"archived":  false,
		})
		return
	}

	store.mu.RLock()
	kr := store.keyring
	store.mu.RUnlock()
	if kr == nil {
		writeProblem(w, r, http.StatusServiceUnavailable, "ENCRYPTION_KEY_MISSING", "Backup encryption keyring (SPARKVE_SECRETS_KEY) is not configured.")
		return
	}
	rawBackupDir := strings.TrimSpace(os.Getenv("SPARKVE_BACKUP_DIR"))
	if rawBackupDir == "" {
		writeProblem(w, r, http.StatusServiceUnavailable, "BACKUP_DIR_UNAVAILABLE", "SPARKVE_BACKUP_DIR is not configured.")
		return
	}
	absBackupDir, err := filepath.Abs(filepath.Clean(rawBackupDir))
	if err != nil || absBackupDir == "/" || strings.Contains(absBackupDir, "..") {
		writeProblem(w, r, http.StatusServiceUnavailable, "BACKUP_DIR_UNAVAILABLE", "SPARKVE_BACKUP_DIR is invalid.")
		return
	}
	backupRoot, err := os.OpenRoot(absBackupDir)
	if err != nil {
		writeProblem(w, r, http.StatusServiceUnavailable, "BACKUP_DIR_UNAVAILABLE", "SPARKVE_BACKUP_DIR does not exist or is not a directory.")
		return
	}
	defer func() { _ = backupRoot.Close() }()

	subkey, keyID, err := kr.DeriveSubkey("swtpm-backup")
	if err != nil {
		writeProblem(w, r, http.StatusServiceUnavailable, "ENCRYPTION_KEY_MISSING", "Unable to derive swtpm backup encryption key.")
		return
	}
	defer clear(subkey)

	now := time.Now().UTC()
	encBytes, encRes, err := backup.EncryptEnvelopeV2(
		subkey,
		tarBytes,
		[]byte("sparkve:swtpm:"+vmid),
		backup.EnvelopeV2Options{
			Compression: backup.CompressionNone,
			CreatedAt:   now,
			SourceID:    "swtpm:" + vmid,
		},
	)
	if err != nil {
		writeProblem(w, r, http.StatusInternalServerError, "SWTPM_ENCRYPT_FAILED", "Failed to encrypt swtpm NVRAM archive.")
		return
	}
	fileName := fmt.Sprintf("swtpm-%s-%s-%s.spkvbkp2", vmid, now.Format("20060102T150405Z"), encRes.CiphertextSHA256[:8])
	if err := writeSWTPMArchiveAtomic(absBackupDir, backupRoot, fileName, encBytes); err != nil {
		writeProblem(w, r, http.StatusServiceUnavailable, "BACKUP_WRITE_FAILED", "Failed to write encrypted swtpm archive.")
		return
	}

	store.mu.Lock()
	store.recordAuditLocked(p.Actor, p.Role, "backup:swtpm-package", vmid, "local", "success", "archived encrypted swtpm NVRAM state "+fileName)
	store.mu.Unlock()

	writeJSON(w, http.StatusCreated, map[string]any{
		"dryRun":    false,
		"encrypted": true,
		"archived":  true,
		"keyId":     keyID,
		"fileName":  fileName,
		"sha256":    encRes.CiphertextSHA256,
		"manifest":  manifest,
	})
}

func (store *Store) registerBackupRoutes(mux *http.ServeMux) {
	// Backups — schedules persist durably, execution/restore return 503 when hypervisor unavailable
	mux.HandleFunc("GET /api/backups", store.withPerm(rbac.ActionReadCluster, func(w http.ResponseWriter, r *http.Request, _ tokenPrincipal) {
		_, drvErr := store.driver.Capabilities(r.Context())
		store.mu.RLock()
		defer store.mu.RUnlock()
		writeJSON(w, http.StatusOK, map[string]any{
			"metadataOnly":       true,
			"executionAvailable": drvErr == nil,
			"jobs":               store.backups,
			"archives":           store.archives,
		})
	}))

	mux.HandleFunc("POST /api/backups", store.withPerm(rbac.ActionManageBackup, func(w http.ResponseWriter, r *http.Request, p tokenPrincipal) {
		var req models.BackupJob
		if err := decodeJSON(w, r, 16384, &req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json payload"})
			return
		}
		req.Name = strings.TrimSpace(req.Name)
		req.Schedule = strings.TrimSpace(req.Schedule)
		req.TargetStorage = strings.TrimSpace(req.TargetStorage)
		req.Scope = strings.TrimSpace(req.Scope)
		if len(req.Name) < 3 || req.TargetStorage == "" || strings.ContainsAny(req.Name+req.Schedule+req.TargetStorage+req.Scope, "\r\n") || !validBackupModes[req.Mode] || !validCompressions[req.Compression] {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid backup schedule configuration"})
			return
		}
		status, payload := func() (int, map[string]any) {
			store.mu.Lock()
			defer store.mu.Unlock()
			var matchedPool *models.StoragePool
			for i := range store.storages {
				if store.storages[i].ID == req.TargetStorage || strings.EqualFold(store.storages[i].Name, req.TargetStorage) {
					pool := store.storages[i]
					matchedPool = &pool
					break
				}
			}
			if matchedPool == nil {
				return http.StatusBadRequest, map[string]any{"error": "targetStorage does not match any configured storage pool"}
			}
			for _, b := range store.backups {
				if strings.EqualFold(b.Name, req.Name) {
					return http.StatusConflict, map[string]any{"error": "backup schedule name already exists"}
				}
			}
			req.TargetStorage = matchedPool.ID
			req.ID = store.nextIDLocked("bkp")
			req.Status = "scheduled"
			req.LastRunAt = nil
			req.LastDurationS = nil
			req.LastSizeGB = nil
			req.DedupeRatio = nil
			store.backups = append([]models.BackupJob{req}, store.backups...)
			store.recordAuditLocked(p.Actor, p.Role, "backup:create", req.Name, "local", "success", "saved backup schedule metadata")
			store.enqueuePGLocked(pgWriteOp{kind: pgOpUpsertBackupJob, backupJob: req, storagePool: *matchedPool})
			return http.StatusCreated, map[string]any{"metadataOnly": true, "job": req}
		}()
		if status < 300 {
			payload["overview"] = store.buildOverview()
		}
		writeJSON(w, status, payload)
	}))

	mux.HandleFunc("POST /api/backups/prune/simulate", store.withPerm(rbac.ActionReadCluster, store.handleBackupPruneSimulate))
	mux.HandleFunc("POST /api/backups/swtpm/package", store.withPerm(rbac.ActionManageBackup, store.handleBackupSWTPMPackage))
	mux.HandleFunc("POST /api/backups/{id}/run", store.withPerm(rbac.ActionManageBackup, store.unavailableVM("backup:run")))
	mux.HandleFunc("POST /api/backups/archives/{id}/restore", store.withPerm(rbac.ActionManageBackup, store.unavailableVM("backup:restore")))

	mux.HandleFunc("DELETE /api/backups/{id}", store.withPerm(rbac.ActionManageBackup, func(w http.ResponseWriter, r *http.Request, p tokenPrincipal) {
		id := r.PathValue("id")
		status, payload := func() (int, map[string]any) {
			store.mu.Lock()
			defer store.mu.Unlock()
			for i, b := range store.backups {
				if b.ID == id {
					store.backups = append(store.backups[:i], store.backups[i+1:]...)
					store.recordAuditLocked(p.Actor, p.Role, "backup:delete", b.Name, "local", "success", "deleted backup schedule")
					store.enqueuePGLocked(pgWriteOp{kind: pgOpDeleteBackupJob, id: id})
					return http.StatusOK, map[string]any{"deletedId": id}
				}
			}
			return http.StatusNotFound, map[string]any{"error": "backup schedule not found"}
		}()
		if status < 300 {
			payload["overview"] = store.buildOverview()
		}
		writeJSON(w, status, payload)
	}))

	mux.HandleFunc("DELETE /api/backups/archives/{id}", store.withPerm(rbac.ActionManageBackup, func(w http.ResponseWriter, r *http.Request, p tokenPrincipal) {
		id := r.PathValue("id")
		status, payload := func() (int, map[string]any) {
			store.mu.Lock()
			defer store.mu.Unlock()
			for i, a := range store.archives {
				if a.ID == id {
					store.archives = append(store.archives[:i], store.archives[i+1:]...)
					store.recordAuditLocked(p.Actor, p.Role, "backup:archive-delete", a.VMName, "local", "success", "deleted backup archive record")
					store.enqueuePGLocked(pgWriteOp{kind: pgOpDeleteBackupArchive, id: id})
					return http.StatusOK, map[string]any{"deletedId": id}
				}
			}
			return http.StatusNotFound, map[string]any{"error": "backup archive not found"}
		}()
		if status < 300 {
			payload["overview"] = store.buildOverview()
		}
		writeJSON(w, status, payload)
	}))

}
