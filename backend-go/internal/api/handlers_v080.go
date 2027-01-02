// Package api — v0.8.0 live DB entity counts, persistent TOTP enrollment, migration argv preview & read-only APT pending probe.
package api

import (
	"context"
	"errors"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/sparkve/sparkved/internal/agent"
	"github.com/sparkve/sparkved/internal/migrate"
	"github.com/sparkve/sparkved/internal/models"
	"github.com/sparkve/sparkved/internal/rbac"
	"github.com/sparkve/sparkved/internal/totp"
	"github.com/sparkve/sparkved/internal/upgrade"
)

func requireMFAAccountKey(w http.ResponseWriter, r *http.Request, p tokenPrincipal, apiTokenMsg string) (string, bool) {
	if isEnvSuperAdmin(p) {
		writeProblem(w, r, http.StatusBadRequest, "MFA_UNSUPPORTED_FOR_ENV_USER", "Environment bootstrap SuperAdmin does not support per-user TOTP MFA enrollment.")
		return "", false
	}
	accountKey, ok := mfaAccountKey(p)
	if !ok {
		writeProblem(w, r, http.StatusForbidden, "API_TOKEN_MFA_FORBIDDEN", apiTokenMsg)
		return "", false
	}
	return accountKey, true
}

func (store *Store) registerV080Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/system/db-entities", store.withPerm(rbac.ActionReadCluster, func(w http.ResponseWriter, r *http.Request, _ tokenPrincipal) {
		store.mu.RLock()
		dbc := store.dbClient
		store.mu.RUnlock()
		if dbc == nil {
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{
				"error": "SPARKVE_DATABASE_URL not configured",
				"code":  "DB_UNAVAILABLE",
			})
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 4*time.Second)
		defer cancel()
		counts, err := dbc.CountEntities(ctx)
		if err != nil {
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": err.Error(), "code": "DB_QUERY_FAILED"})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"counts":    counts,
			"pgDropped": store.pgDropped.Load(),
			"pgErrors":  store.pgErrors.Load(),
			"checkedAt": time.Now().UTC(),
		})
	}))

	mux.HandleFunc("POST /api/auth/mfa/totp/enroll", store.withPerm(rbac.ActionReadCluster, func(w http.ResponseWriter, r *http.Request, p tokenPrincipal) {
		accountKey, ok := requireMFAAccountKey(w, r, p, "API tokens cannot enroll or modify MFA.")
		if !ok {
			return
		}
		rlKey, rlNow, allowed := store.allowTOTPRateLimit(w, r)
		if !allowed {
			return
		}
		store.mfaOpMu.Lock()
		if store.totpStore.Status(accountKey).Enabled {
			var req struct {
				CurrentCode string `json:"currentCode"`
			}
			if err := decodeJSON(w, r, 1024, &req); err != nil {
				store.mfaOpMu.Unlock()
				store.totpLimiter.RecordFailure(rlKey, rlNow)
				writeProblem(w, r, http.StatusBadRequest, "INVALID_JSON", "Invalid JSON payload.")
				return
			}
			if !store.totpStore.VerifyActive(accountKey, req.CurrentCode, rlNow) {
				store.mfaOpMu.Unlock()
				store.totpLimiter.RecordFailure(rlKey, rlNow)
				writeProblem(w, r, http.StatusForbidden, "CURRENT_MFA_REQUIRED", "Valid current TOTP or recovery code is required to replace active MFA.")
				return
			}
		}
		store.totpLimiter.RecordFailure(rlKey, rlNow)
		res, err := store.totpStore.Begin("SparkVE", accountKey)
		store.mfaOpMu.Unlock()
		if err != nil {
			if errors.Is(err, errTOTPPGSync) {
				writeProblem(w, r, http.StatusServiceUnavailable, "DB_SYNC_FAILED", "Unable to persist TOTP enrollment to PostgreSQL.")
				return
			}
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		store.mu.Lock()
		store.recordAuditLocked(p.Actor, p.Role, "mfa:totp-enroll", accountKey, "local", "success", "started pending TOTP enrollment")
		store.mu.Unlock()
		writeJSON(w, http.StatusOK, res)
	}))

	mux.HandleFunc("POST /api/auth/mfa/totp/confirm", store.withPerm(rbac.ActionReadCluster, func(w http.ResponseWriter, r *http.Request, p tokenPrincipal) {
		accountKey, ok := requireMFAAccountKey(w, r, p, "API tokens cannot confirm or modify MFA.")
		if !ok {
			return
		}
		rlKey, rlNow, allowed := store.allowTOTPRateLimit(w, r)
		if !allowed {
			return
		}
		var req struct {
			Code string `json:"code"`
		}
		if err := decodeJSON(w, r, 1024, &req); err != nil {
			store.totpLimiter.RecordFailure(rlKey, rlNow)
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json payload"})
			return
		}
		now := time.Now().UTC()
		store.mfaOpMu.Lock()
		prevSnap := store.totpStore.Snapshot(accountKey)
		res, err := store.totpStore.Confirm(accountKey, req.Code, now)
		if err != nil {
			store.mfaOpMu.Unlock()
			if errors.Is(err, errTOTPPGSync) {
				writeProblem(w, r, http.StatusServiceUnavailable, "DB_SYNC_FAILED", "Unable to persist TOTP activation to PostgreSQL.")
				return
			}
			store.totpLimiter.RecordFailure(rlKey, rlNow)
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		if err := store.syncUserMFAFlag(r.Context(), accountKey, true); err != nil {
			store.restoreTOTPSnapshotBestEffort(prevSnap, now)
			store.mfaOpMu.Unlock()
			writeProblem(w, r, http.StatusServiceUnavailable, "DB_SYNC_FAILED", "Unable to sync user MFA status to PostgreSQL.")
			return
		}
		store.mfaOpMu.Unlock()
		store.totpLimiter.Clear(rlKey)
		store.mu.Lock()
		store.recordAuditLocked(p.Actor, p.Role, "mfa:totp-confirm", accountKey, "local", "success", "activated TOTP MFA with recovery codes")
		store.mu.Unlock()
		writeJSON(w, http.StatusOK, map[string]any{
			"enabled":       true,
			"recoveryCodes": res.RecoveryCodes,
		})
	}))

	mux.HandleFunc("POST /api/auth/mfa/totp/disable", store.withPerm(rbac.ActionReadCluster, func(w http.ResponseWriter, r *http.Request, p tokenPrincipal) {
		accountKey, ok := requireMFAAccountKey(w, r, p, "API tokens cannot disable MFA.")
		if !ok {
			return
		}
		rlKey, rlNow, allowed := store.allowTOTPRateLimit(w, r)
		if !allowed {
			return
		}
		var req struct {
			Code string `json:"code"`
		}
		if err := decodeJSON(w, r, 1024, &req); err != nil {
			store.totpLimiter.RecordFailure(rlKey, rlNow)
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json payload"})
			return
		}
		now := time.Now().UTC()
		store.mfaOpMu.Lock()
		prevSnap := store.totpStore.Snapshot(accountKey)
		if !store.totpStore.VerifyActive(accountKey, req.Code, now) {
			store.mfaOpMu.Unlock()
			store.totpLimiter.RecordFailure(rlKey, rlNow)
			writeProblem(w, r, http.StatusUnauthorized, "INVALID_TOTP_CODE", "Invalid TOTP or recovery code.")
			return
		}
		if err := store.totpStore.Disable(accountKey); err != nil {
			store.mfaOpMu.Unlock()
			if errors.Is(err, errTOTPPGSync) {
				writeProblem(w, r, http.StatusServiceUnavailable, "DB_SYNC_FAILED", "Unable to delete TOTP enrollment from PostgreSQL.")
				return
			}
			writeProblem(w, r, http.StatusBadRequest, "TOTP_DISABLE_FAILED", err.Error())
			return
		}
		if err := store.syncUserMFAFlag(r.Context(), accountKey, false); err != nil {
			store.restoreTOTPSnapshotBestEffort(prevSnap, now)
			store.mfaOpMu.Unlock()
			writeProblem(w, r, http.StatusServiceUnavailable, "DB_SYNC_FAILED", "Unable to sync user MFA status to PostgreSQL.")
			return
		}
		store.mfaOpMu.Unlock()
		store.totpLimiter.Clear(rlKey)
		store.mu.Lock()
		store.recordAuditLocked(p.Actor, p.Role, "mfa:totp-disable", accountKey, "local", "success", "disabled TOTP MFA")
		store.mu.Unlock()
		writeJSON(w, http.StatusOK, map[string]bool{"enabled": false})
	}))

	mux.HandleFunc("GET /api/auth/mfa/status", store.withPerm(rbac.ActionReadCluster, func(w http.ResponseWriter, r *http.Request, p tokenPrincipal) {
		accountKey, ok := requireMFAAccountKey(w, r, p, "API tokens do not have MFA enrollment state.")
		if !ok {
			return
		}
		writeJSON(w, http.StatusOK, store.totpStore.Status(accountKey))
	}))

	mux.HandleFunc("POST /api/cluster/migrate/command-preview", store.withPerm(rbac.ActionMigrateVM, func(w http.ResponseWriter, r *http.Request, _ tokenPrincipal) {
		var req struct {
			Kind       string `json:"kind"` // rbd-move | virt-v2v
			SrcPool    string `json:"srcPool,omitempty"`
			SrcImage   string `json:"srcImage,omitempty"`
			DstPool    string `json:"dstPool,omitempty"`
			DstImage   string `json:"dstImage,omitempty"`
			SourceURI  string `json:"sourceUri,omitempty"`
			VMName     string `json:"vmName,omitempty"`
			OutStorage string `json:"outStorage,omitempty"`
		}
		if err := decodeJSON(w, r, 4096, &req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json payload"})
			return
		}
		switch strings.ToLower(strings.TrimSpace(req.Kind)) {
		case "rbd-move":
			cmd, err := migrate.BuildRBDMoveCommand(req.SrcPool, req.SrcImage, req.DstPool, req.DstImage)
			if err != nil {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"executed": false, "command": cmd})
		case "virt-v2v":
			cmd, err := migrate.BuildVirtV2VCommand(req.SourceURI, req.VMName, req.OutStorage)
			if err != nil {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"executed": false, "command": cmd})
		default:
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid kind; expected rbd-move or virt-v2v"})
		}
	}))

	mux.HandleFunc("GET /api/system/updates/pending", store.withPerm(rbac.ActionReadCluster, func(w http.ResponseWriter, r *http.Request, _ tokenPrincipal) {
		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()
		pkgs, err := upgrade.ProbePendingPackages(ctx)
		if err != nil {
			code := "APT_PROBE_FAILED"
			if errors.Is(err, upgrade.ErrAPTUnavailable) {
				code = "APT_UNAVAILABLE"
			}
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": err.Error(), "code": code})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"hostname":  agent.DiscoverHost().Hostname,
			"readOnly":  true,
			"count":     len(pkgs),
			"packages":  pkgs,
			"checkedAt": time.Now().UTC(),
		})
	}))
}

func (store *Store) restoreTOTPSnapshotBestEffort(snap totp.RecordSnapshot, now time.Time) {
	if err := store.totpStore.Restore(snap, now); err != nil {
		log.Printf("ERROR: failed to roll back TOTP store after users.mfa_enabled sync failure: %v", err)
	}
}

func (store *Store) syncUserMFAFlag(ctx context.Context, userID string, enabled bool) error {
	var updatedUser models.StoredUser
	found := false
	hasDB := false
	prevEnabled := false
	store.mu.Lock()
	hasDB = store.dbClient != nil
	for i := range store.users {
		if store.users[i].ID == userID {
			prevEnabled = store.users[i].MFAEnabled
			store.users[i].MFAEnabled = enabled
			updatedUser = store.users[i]
			found = true
			break
		}
	}
	if found && !hasDB {
		store.persistLocked()
	}
	store.mu.Unlock()
	if !found || !hasDB {
		return nil
	}
	pgCtx, pgCancel := context.WithTimeout(ctx, criticalPGSyncTimeout)
	defer pgCancel()
	if err := store.syncCriticalPG(pgCtx, pgWriteOp{kind: pgOpUpsertUser, user: updatedUser}); err != nil {
		store.mu.Lock()
		for i := range store.users {
			if store.users[i].ID == userID {
				store.users[i].MFAEnabled = prevEnabled
				break
			}
		}
		store.mu.Unlock()
		// #nosec G706 -- userID matches existing store.users record and is CR/LF-stripped + %q quoted.
		log.Printf("WARNING: failed to sync users.mfa_enabled=%t for %q: %v", enabled, strings.NewReplacer("\n", "", "\r", "").Replace(userID), err)
		return err
	}
	return nil
}
