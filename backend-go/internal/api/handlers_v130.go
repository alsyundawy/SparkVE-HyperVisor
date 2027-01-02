// Package api — v0.13.0 CAPTCHA, boot splash metadata, image inspectors (VMDK/OVA/CT),
// deep telemetry, SLA summary, and SuperAdmin interactive PTY WebSocket relay routes.
package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/sparkve/sparkved/internal/bootsplash"
	"github.com/sparkve/sparkved/internal/captcha"
	"github.com/sparkve/sparkved/internal/console"
	"github.com/sparkve/sparkved/internal/db"
	"github.com/sparkve/sparkved/internal/models"
	"github.com/sparkve/sparkved/internal/observability"
	"github.com/sparkve/sparkved/internal/rbac"
	"github.com/sparkve/sparkved/internal/vmimport"
)

func isSafeImportFilename(name, wantExt string) bool {
	if name == "" || len(name) > 200 {
		return false
	}
	if strings.ContainsAny(name, `/\`) || strings.Contains(name, "..") {
		return false
	}
	for _, r := range name {
		if r < 0x20 || r == 0x7f {
			return false
		}
	}
	if wantExt != "" && !strings.HasSuffix(strings.ToLower(name), wantExt) {
		return false
	}
	return filepath.Base(name) == name
}

func isSafeAbsDestDir(dir string) bool {
	if dir == "" || strings.ContainsAny(dir, "\r\n\x00") || strings.Contains(dir, "..") {
		return false
	}
	return filepath.IsAbs(dir)
}

func (store *Store) registerV130Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/auth/captcha", func(w http.ResponseWriter, r *http.Request) {
		now := time.Now().UTC()
		key := "captcha:" + clientKey(r)
		if allowed, retry := store.captchaLimiter.Check(key, now); !allowed {
			writeTooManyRequests(w, r, retry, fmt.Sprintf("Too many CAPTCHA requests. Retry in %ds.", retry))
			return
		}
		store.captchaLimiter.RecordFailure(key, now)

		ch, err := store.captcha.Create()
		if err != nil {
			if errors.Is(err, captcha.ErrBusy) {
				writeTooManyRequests(w, r, 1, "CAPTCHA renderer is busy. Retry shortly.")
				return
			}
			writeProblem(w, r, http.StatusInternalServerError, "CAPTCHA_ERROR", "Unable to generate CAPTCHA challenge.")
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"captchaId": ch.ID,
			"image":     ch.Image,
			"mimeType":  ch.MimeType,
			"length":    ch.Length,
			"expiresAt": ch.ExpiresAt,
		})
	})

	mux.HandleFunc("GET /api/meta/boot-logo", store.withPerm(rbac.ActionReadCluster, func(w http.ResponseWriter, _ *http.Request, _ tokenPrincipal) {
		store.mu.RLock()
		stateDir := store.stateDir
		store.mu.RUnlock()
		if stateDir == "" {
			stateDir = strings.TrimSpace(os.Getenv("SPARKVE_STATE_DIR"))
		}
		splashAvailable := false
		if stateDir != "" && filepath.IsAbs(stateDir) && !strings.Contains(stateDir, "..") {
			if root, err := os.OpenRoot(filepath.Join(filepath.Clean(stateDir), "branding")); err == nil {
				if info, err := root.Stat(bootsplash.SplashFilename); err == nil && !info.IsDir() {
					splashAvailable = true
				}
				_ = root.Close()
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"banner":          bootsplash.ASCIIBanner,
			"menuMessage":     bootsplash.MenuMessage,
			"splashAvailable": splashAvailable,
			"ptyEnabled":      console.IsPTYEnabled(),
		})
	}))

	mux.HandleFunc("POST /api/images/inspect-vmdk", store.withPerm(rbac.ActionManageStorage, func(w http.ResponseWriter, r *http.Request, _ tokenPrincipal) {
		var req struct {
			Filename   string `json:"filename"`
			ConvertDst string `json:"convertDst,omitempty"`
		}
		if err := decodeJSON(w, r, 4096, &req); err != nil {
			writeProblem(w, r, http.StatusBadRequest, "INVALID_JSON", "Invalid JSON payload.")
			return
		}
		filename := strings.TrimSpace(req.Filename)
		if !isSafeImportFilename(filename, ".vmdk") {
			writeProblem(w, r, http.StatusBadRequest, "INVALID_FILENAME", "Filename must be a plain .vmdk file name without path separators or traversal.")
			return
		}
		isoDir, err := resolveISODir()
		if err != nil {
			writeProblem(w, r, http.StatusInternalServerError, "ISO_DIR_ERROR", "Unable to resolve image directory.")
			return
		}
		root, err := os.OpenRoot(isoDir)
		if err != nil {
			writeProblem(w, r, http.StatusServiceUnavailable, "ISO_DIR_UNAVAILABLE", "Image directory is not accessible.")
			return
		}
		defer func() { _ = root.Close() }()

		f, err := root.Open(filename)
		if err != nil {
			if os.IsNotExist(err) {
				writeProblem(w, r, http.StatusNotFound, "IMAGE_NOT_FOUND", "VMDK file not found.")
				return
			}
			writeProblem(w, r, http.StatusInternalServerError, "IMAGE_OPEN_ERROR", "Unable to open VMDK file.")
			return
		}
		defer func() { _ = f.Close() }()

		info, err := vmimport.ValidateVMDKHeader(f)
		if err != nil {
			writeProblem(w, r, http.StatusBadRequest, "INVALID_VMDK", err.Error())
			return
		}
		srcPath := filepath.Join(isoDir, filename)
		inspectCmd, err := vmimport.InspectVMDKCommand(srcPath)
		if err != nil {
			writeProblem(w, r, http.StatusBadRequest, "INVALID_VMDK_COMMAND", err.Error())
			return
		}
		resp := map[string]any{
			"filename":       filename,
			"info":           info,
			"inspectCommand": inspectCmd,
		}
		if dst := strings.TrimSpace(req.ConvertDst); dst != "" {
			if !isSafeImportFilename(dst, ".qcow2") {
				writeProblem(w, r, http.StatusBadRequest, "INVALID_CONVERT_TARGET", "convertDst must be a plain .qcow2 file name without path separators or traversal.")
				return
			}
			convCmd, convErr := vmimport.ConvertVMDKToQCOW2Command(srcPath, filepath.Join(isoDir, dst))
			if convErr != nil {
				writeProblem(w, r, http.StatusBadRequest, "INVALID_CONVERT_COMMAND", convErr.Error())
				return
			}
			resp["convertCommand"] = convCmd
		}
		writeJSON(w, http.StatusOK, resp)
	}))

	mux.HandleFunc("POST /api/images/inspect-ova", store.withPerm(rbac.ActionManageStorage, func(w http.ResponseWriter, r *http.Request, _ tokenPrincipal) {
		var req struct {
			Filename string `json:"filename"`
		}
		if err := decodeJSON(w, r, 4096, &req); err != nil {
			writeProblem(w, r, http.StatusBadRequest, "INVALID_JSON", "Invalid JSON payload.")
			return
		}
		filename := strings.TrimSpace(req.Filename)
		if !isSafeImportFilename(filename, ".ova") {
			writeProblem(w, r, http.StatusBadRequest, "INVALID_FILENAME", "Filename must be a plain .ova file name without path separators or traversal.")
			return
		}
		isoDir, err := resolveISODir()
		if err != nil {
			writeProblem(w, r, http.StatusInternalServerError, "ISO_DIR_ERROR", "Unable to resolve image directory.")
			return
		}
		root, err := os.OpenRoot(isoDir)
		if err != nil {
			writeProblem(w, r, http.StatusServiceUnavailable, "ISO_DIR_UNAVAILABLE", "Image directory is not accessible.")
			return
		}
		defer func() { _ = root.Close() }()

		f, err := root.Open(filename)
		if err != nil {
			if os.IsNotExist(err) {
				writeProblem(w, r, http.StatusNotFound, "IMAGE_NOT_FOUND", "OVA file not found.")
				return
			}
			writeProblem(w, r, http.StatusInternalServerError, "IMAGE_OPEN_ERROR", "Unable to open OVA file.")
			return
		}
		defer func() { _ = f.Close() }()

		res, err := vmimport.ValidateOVAArchive(f)
		if err != nil {
			writeProblem(w, r, http.StatusBadRequest, "INVALID_OVA", err.Error())
			return
		}
		resp := map[string]any{
			"filename":      filename,
			"info":          res.Info,
			"orderingValid": res.OrderingValid,
		}
		if len(res.Warnings) > 0 {
			resp["warnings"] = res.Warnings
		}
		writeJSON(w, http.StatusOK, resp)
	}))

	mux.HandleFunc("POST /api/images/inspect-ct", store.withPerm(rbac.ActionManageStorage, func(w http.ResponseWriter, r *http.Request, _ tokenPrincipal) {
		var req struct {
			Filename string `json:"filename"`
			DestDir  string `json:"destDir,omitempty"`
		}
		if err := decodeJSON(w, r, 4096, &req); err != nil {
			writeProblem(w, r, http.StatusBadRequest, "INVALID_JSON", "Invalid JSON payload.")
			return
		}
		rawName := strings.TrimSpace(req.Filename)
		if !isSafeImportFilename(rawName, "") {
			writeProblem(w, r, http.StatusBadRequest, "INVALID_FILENAME", "Filename must be a plain archive name without path separators or traversal.")
			return
		}
		expectedCompression, err := vmimport.ValidateCTFilename(rawName)
		if err != nil {
			writeProblem(w, r, http.StatusBadRequest, "INVALID_CT_FILENAME", err.Error())
			return
		}
		cleanName := filepath.Base(rawName)
		isoDir, err := resolveISODir()
		if err != nil {
			writeProblem(w, r, http.StatusInternalServerError, "ISO_DIR_ERROR", "Unable to resolve image directory.")
			return
		}
		root, err := os.OpenRoot(isoDir)
		if err != nil {
			writeProblem(w, r, http.StatusServiceUnavailable, "ISO_DIR_UNAVAILABLE", "Image directory is not accessible.")
			return
		}
		defer func() { _ = root.Close() }()

		f, err := root.Open(cleanName)
		if err != nil {
			if os.IsNotExist(err) {
				writeProblem(w, r, http.StatusNotFound, "IMAGE_NOT_FOUND", "Container template archive not found.")
				return
			}
			writeProblem(w, r, http.StatusInternalServerError, "IMAGE_OPEN_ERROR", "Unable to open container template archive.")
			return
		}
		defer func() { _ = f.Close() }()

		var header [512]byte
		n, readErr := io.ReadFull(f, header[:])
		if readErr != nil && readErr != io.EOF && readErr != io.ErrUnexpectedEOF {
			writeProblem(w, r, http.StatusBadRequest, "READ_ERROR", "Unable to read container archive header.")
			return
		}
		compression := vmimport.DetectCompression(header[:n])
		if compression != expectedCompression {
			writeProblem(w, r, http.StatusBadRequest, "CT_COMPRESSION_MISMATCH",
				fmt.Sprintf("Archive magic bytes detected %q compression, which does not match expected %q from filename.", compression, expectedCompression))
			return
		}
		if _, err := f.Seek(0, io.SeekStart); err != nil {
			writeProblem(w, r, http.StatusInternalServerError, "SEEK_ERROR", "Unable to rewind container archive.")
			return
		}

		var archiveInfo *vmimport.CTArchiveInfo
		tarInspected := false
		inspectionNote := ""
		if compression != "unknown" {
			info, scanErr := vmimport.InspectCTStream(r.Context(), f, compression)
			if errors.Is(scanErr, vmimport.ErrDecompressorUnavailable) {
				inspectionNote = scanErr.Error()
			} else if scanErr != nil {
				writeProblem(w, r, http.StatusBadRequest, "INVALID_CT_ARCHIVE", scanErr.Error())
				return
			} else {
				archiveInfo = &info
				tarInspected = true
			}
		}

		destDir := strings.TrimSpace(req.DestDir)
		if destDir == "" {
			destDir = filepath.Join(isoDir, "ct-extract")
		}
		if !isSafeAbsDestDir(destDir) {
			writeProblem(w, r, http.StatusBadRequest, "INVALID_DEST_DIR", "destDir must be an absolute path without traversal.")
			return
		}
		extractCmd, err := vmimport.BuildExtractCTCommand(filepath.Join(isoDir, cleanName), filepath.Clean(destDir))
		if err != nil {
			writeProblem(w, r, http.StatusBadRequest, "INVALID_EXTRACT_COMMAND", err.Error())
			return
		}
		resp := map[string]any{
			"filename":            cleanName,
			"compression":         compression,
			"expectedCompression": expectedCompression,
			"tarInspected":        tarInspected,
			"archiveInfo":         archiveInfo,
			"extractCommand":      extractCmd,
		}
		if inspectionNote != "" {
			resp["inspectionNote"] = inspectionNote
		}
		writeJSON(w, http.StatusOK, resp)
	}))

	mux.HandleFunc("GET /api/telemetry/deep", store.withPerm(rbac.ActionReadCluster, func(w http.ResponseWriter, _ *http.Request, _ tokenPrincipal) {
		writeJSON(w, http.StatusOK, observability.CollectDeepTelemetry())
	}))

	mux.HandleFunc("POST /api/observability/sla/summary", store.withPerm(rbac.ActionReadCluster, func(w http.ResponseWriter, r *http.Request, _ tokenPrincipal) {
		var req observability.SLARequest
		if err := decodeJSON(w, r, 64*1024, &req); err != nil {
			writeProblem(w, r, http.StatusBadRequest, "INVALID_JSON", "Invalid JSON payload.")
			return
		}
		summary, err := observability.ComputeSLASummary(req)
		if err != nil {
			writeProblem(w, r, http.StatusBadRequest, "INVALID_SLA_REQUEST", err.Error())
			return
		}
		writeJSON(w, http.StatusOK, summary)
	}))

	mux.HandleFunc("POST /api/terminal/ticket", store.withPerm(rbac.ActionManageCluster, func(w http.ResponseWriter, r *http.Request, p tokenPrincipal) {
		if p.Role != models.RoleSuperAdmin {
			store.mu.Lock()
			store.recordAuditLocked(p.Actor, p.Role, "terminal:ticket-issue", "host-pty", "local", "denied", "Interactive host PTY requires SuperAdmin")
			store.mu.Unlock()
			writeProblem(w, r, http.StatusForbidden, "SUPERADMIN_REQUIRED", "Interactive host terminal requires SuperAdmin role.")
			return
		}
		if !console.IsPTYEnabled() {
			writeProblem(w, r, http.StatusServiceUnavailable, "PTY_UNAVAILABLE", "Interactive host PTY is disabled or unsupported on this platform.")
			return
		}
		tk, err := store.ptyTickets.Issue("host-pty", p.Actor, console.KindSerial, 30*time.Second, time.Now().UTC())
		if err != nil {
			writeProblem(w, r, http.StatusServiceUnavailable, "PTY_TICKET_ERROR", err.Error())
			return
		}
		store.mu.Lock()
		store.recordAuditLocked(p.Actor, p.Role, "terminal:ticket-issue", "host-pty", "local", "success", "Issued 30s single-use interactive PTY ticket")
		store.mu.Unlock()
		writeJSON(w, http.StatusCreated, map[string]any{
			"ticket":    tk.Token,
			"expiresAt": tk.ExpiresAt,
			"wsPath":    "/api/terminal/ws",
		})
	}))

	mux.HandleFunc("GET /api/terminal/ws", func(w http.ResponseWriter, r *http.Request) {
		if !isAllowedWSOrigin(r) {
			writeProblem(w, r, http.StatusForbidden, "WS_ORIGIN_FORBIDDEN", "WebSocket origin forbidden.")
			return
		}
		ticket := strings.TrimSpace(r.URL.Query().Get("ticket"))
		if ticket == "" {
			writeProblem(w, r, http.StatusUnauthorized, "PTY_TICKET_REQUIRED", "Interactive terminal ticket required.")
			return
		}
		if !console.IsPTYEnabled() {
			writeProblem(w, r, http.StatusServiceUnavailable, "PTY_UNAVAILABLE", "Interactive host PTY is disabled or unsupported on this platform.")
			return
		}
		if !strings.EqualFold(r.Header.Get("Upgrade"), "websocket") {
			writeProblem(w, r, http.StatusBadRequest, "WS_UPGRADE_REQUIRED", "Expected Upgrade: websocket header.")
			return
		}
		if _, err := console.ComputeAcceptKey(r.Header.Get("Sec-WebSocket-Key")); err != nil {
			writeProblem(w, r, http.StatusBadRequest, "WS_KEY_INVALID", "Invalid Sec-WebSocket-Key header.")
			return
		}
		tk, err := store.ptyTickets.Consume(ticket, "host-pty", time.Now().UTC())
		if err != nil {
			writeProblem(w, r, http.StatusUnauthorized, "PTY_TICKET_INVALID", "Invalid or expired interactive terminal ticket.")
			return
		}
		store.mu.Lock()
		store.recordAuditLocked(tk.Actor, models.RoleSuperAdmin, "terminal:session-open", "host-pty", "local", "success", "Opened interactive PTY WebSocket session")
		store.mu.Unlock()

		relayErr := console.ServePTYWebSocket(r.Context(), w, r)
		outcome := "success"
		detail := "Closed interactive PTY WebSocket session"
		if relayErr != nil {
			outcome = "warning"
			detail = relayErr.Error()
		}
		store.mu.Lock()
		store.recordAuditLocked(tk.Actor, models.RoleSuperAdmin, "terminal:session-close", "host-pty", "local", outcome, detail)
		store.mu.Unlock()
		if relayErr != nil && !errors.Is(relayErr, console.ErrPTYStartFailed) {
			writeProblem(w, r, http.StatusServiceUnavailable, "PTY_RELAY_FAILED", relayErr.Error())
		}
	})
}

func (store *Store) registerSLAV2Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/observability/sla/live", store.withPerm(rbac.ActionReadCluster, store.handleSLALiveV2))
	mux.HandleFunc("GET /api/observability/sla/reports", store.withPerm(rbac.ActionReadCluster, store.handleSLAReportsList))
	mux.HandleFunc("POST /api/observability/sla/reports", store.withPerm(rbac.ActionManageCluster, store.handleSLAReportsCreate))
}

func resolveSLAWindow(raw string, now time.Time) (start, end time.Time, label string) {
	end = now.UTC()
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "24h":
		return end.Add(-24 * time.Hour), end, "24h"
	case "7d":
		return end.Add(-7 * 24 * time.Hour), end, "7d"
	case "90d":
		return end.Add(-90 * 24 * time.Hour), end, "90d"
	case "month":
		s := time.Date(end.Year(), end.Month(), 1, 0, 0, 0, 0, time.UTC)
		return s, end, "month"
	case "qtd":
		qMonth := ((int(end.Month()) - 1) / 3 * 3) + 1
		s := time.Date(end.Year(), time.Month(qMonth), 1, 0, 0, 0, 0, time.UTC)
		return s, end, "qtd"
	case "ytd":
		s := time.Date(end.Year(), 1, 1, 0, 0, 0, 0, time.UTC)
		return s, end, "ytd"
	default:
		return end.Add(-30 * 24 * time.Hour), end, "30d"
	}
}

func (store *Store) handleSLALiveV2(w http.ResponseWriter, r *http.Request, _ tokenPrincipal) {
	now := time.Now().UTC()
	ws, we, label := resolveSLAWindow(r.URL.Query().Get("window"), now)
	// Honest fail-closed baseline: probe/incident history persistence is backed by sla_incidents /
	// metric_rollups_* in PostgreSQL. Until sufficient probes exist, report INSUFFICIENT_DATA.
	samples, _ := store.tsdb.Query(tsdbWindowForSLA(label))
	// Match RingStore bucket cadence (24h=5m, 7d=30m, 30d+/qtd/ytd=2h) so coverage can reach 100%.
	bucketSec := 7200.0
	switch tsdbWindowForSLA(label) {
	case "24h":
		bucketSec = 300.0
	case "7d":
		bucketSec = 1800.0
	}
	expectedSamples := int(we.Sub(ws).Seconds() / bucketSec)
	if expectedSamples < 1 {
		expectedSamples = 1
	}
	coveragePct := float64(len(samples)) / float64(expectedSamples) * 100.0
	if coveragePct > 100.0 {
		coveragePct = 100.0
	}
	rep, err := observability.ComputeSLAv2(observability.SLAv2Request{
		WindowStart:  ws,
		WindowEnd:    we,
		TargetSLOPct: 99.9,
		CoveragePct:  coveragePct,
	})
	if err != nil {
		writeProblem(w, r, http.StatusInternalServerError, "SLA_COMPUTE_ERROR", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"window":       label,
		"source":       "live-tsdb-ring",
		"standaloneNa": strings.EqualFold(strings.TrimSpace(os.Getenv("SPARKVE_MODE")), "standalone"),
		"report":       rep,
	})
}

func tsdbWindowForSLA(label string) string {
	switch label {
	case "24h":
		return "24h"
	case "7d":
		return "7d"
	default:
		return "30d"
	}
}

func (store *Store) handleSLAReportsList(w http.ResponseWriter, r *http.Request, _ tokenPrincipal) {
	store.mu.RLock()
	dbc := store.dbClient
	store.mu.RUnlock()
	if dbc == nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"available": false,
			"reason":    "PostgreSQL sla_reports archive not configured",
			"reports":   []any{},
		})
		return
	}
	limit := 100
	if rawLim := strings.TrimSpace(r.URL.Query().Get("limit")); rawLim != "" {
		if parsed, err := strconv.Atoi(rawLim); err == nil && parsed > 0 {
			limit = parsed
		}
	}
	ctx, cancel := context.WithTimeout(r.Context(), 4*time.Second)
	defer cancel()
	reports, err := dbc.ListSLAReports(ctx, limit)
	if err != nil {
		writeProblem(w, r, http.StatusServiceUnavailable, "DB_QUERY_FAILED", "Unable to list SLA reports from PostgreSQL.")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"available": true,
		"reports":   reports,
		"checkedAt": time.Now().UTC(),
	})
}

func inferSLAPeriodKind(start, end time.Time) string {
	days := end.Sub(start).Hours() / 24.0
	switch {
	case days >= 27.5 && days <= 31.5:
		return "monthly"
	case days >= 88.5 && days <= 93.5:
		return "quarterly"
	default:
		return "custom"
	}
}

func (store *Store) handleSLAReportsCreate(w http.ResponseWriter, r *http.Request, p tokenPrincipal) {
	var req observability.SLAv2Request
	if err := decodeJSON(w, r, 128*1024, &req); err != nil {
		writeProblem(w, r, http.StatusBadRequest, "INVALID_JSON", "Invalid JSON payload.")
		return
	}
	if strings.TrimSpace(req.DocID) == "" {
		req.DocID = fmt.Sprintf("SLA-%s", time.Now().UTC().Format("20060102-150405"))
	}
	rep, err := observability.ComputeSLAv2(req)
	if err != nil {
		writeProblem(w, r, http.StatusBadRequest, "INVALID_SLA_REQUEST", err.Error())
		return
	}
	store.mu.RLock()
	dbc := store.dbClient
	store.mu.RUnlock()
	reportID := fmt.Sprintf("slar-%d-%s", time.Now().UTC().UnixNano(), rep.FingerprintSHA256[:8])
	persisted := false
	if dbc != nil {
		snapJSON, mErr := json.Marshal(rep)
		if mErr != nil {
			writeProblem(w, r, http.StatusInternalServerError, "SLA_ENCODE_ERROR", "Unable to encode SLA report snapshot.")
			return
		}
		pgCtx, pgCancel := context.WithTimeout(r.Context(), criticalPGSyncTimeout)
		insErr := dbc.InsertSLAReport(pgCtx, db.SLAReportRecord{
			ID:                reportID,
			DocID:             rep.DocID,
			PeriodKind:        inferSLAPeriodKind(rep.WindowStart, rep.WindowEnd),
			PeriodStart:       rep.WindowStart,
			PeriodEnd:         rep.WindowEnd,
			SnapshotJSON:      snapJSON,
			FingerprintSHA256: rep.FingerprintSHA256,
			GeneratedBy:       p.Actor,
		})
		pgCancel()
		if insErr != nil {
			writeProblem(w, r, http.StatusServiceUnavailable, "DB_SYNC_FAILED", "Unable to persist SLA report snapshot to PostgreSQL.")
			return
		}
		persisted = true
	}
	store.mu.Lock()
	store.recordAuditLocked(p.Actor, p.Role, "sla:report-snapshot", rep.DocID, "local", "success", "computed immutable SLA v2 snapshot "+rep.FingerprintSHA256[:12])
	store.mu.Unlock()
	writeJSON(w, http.StatusCreated, map[string]any{
		"id":                reportID,
		"docId":             rep.DocID,
		"fingerprintSha256": rep.FingerprintSHA256,
		"generatedBy":       p.Actor,
		"persisted":         persisted,
		"report":            rep,
	})
}
