// Package api implements the SparkVE-HyperVisor HTTP REST control-plane API.
package api

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/sparkve/sparkved/internal/models"
	"github.com/sparkve/sparkved/internal/rbac"
)

const (
	defaultISODir              = "/sparkve-zfs/isos"
	defaultMaxImageUploadBytes = int64(512 << 20) // 512 MiB default per upload
	hardCapImageUploadBytes    = int64(64 << 30)  // 64 GiB safety cap
	uploadIOIdleTimeout        = 5 * time.Minute  // sliding per-chunk read deadline
	uploadMinTotalDuration     = 15 * time.Minute
	uploadMaxTotalDuration     = 24 * time.Hour
	uploadDeadlineExtendStep   = 5 * time.Second
	uploadWriteResponseTimeout = 2 * time.Minute
)

func resolveMaxImageUploadBytes() int64 {
	raw := strings.TrimSpace(os.Getenv("SPARKVE_MAX_UPLOAD_BYTES"))
	if raw == "" {
		return defaultMaxImageUploadBytes
	}
	v, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || v <= 0 {
		safeRaw := strings.ReplaceAll(strings.ReplaceAll(raw, "\r", ""), "\n", "")
		log.Printf("WARNING: invalid SPARKVE_MAX_UPLOAD_BYTES=%q; falling back to %d bytes", safeRaw, defaultMaxImageUploadBytes)
		return defaultMaxImageUploadBytes
	}
	if v > hardCapImageUploadBytes {
		log.Printf("WARNING: SPARKVE_MAX_UPLOAD_BYTES=%d exceeds safety cap; clamping to %d bytes", v, hardCapImageUploadBytes)
		return hardCapImageUploadBytes
	}
	return v
}

func formatUploadLimit(limit int64) string {
	switch {
	case limit >= (1<<30) && limit%(1<<30) == 0:
		return fmt.Sprintf("%d GiB", limit>>30)
	case limit >= (1<<20) && limit%(1<<20) == 0:
		return fmt.Sprintf("%d MiB", limit>>20)
	default:
		return fmt.Sprintf("%d bytes", limit)
	}
}

func uploadMaxDuration(maxBytes int64) time.Duration {
	// Allow at least 64 KiB/s average throughput for slow links, bounded to [15m, 24h].
	const floorBytesPerSec = int64(64 << 10)
	secs := maxBytes / floorBytesPerSec
	if secs < int64(uploadMinTotalDuration/time.Second) {
		return uploadMinTotalDuration
	}
	if secs > int64(uploadMaxTotalDuration/time.Second) {
		return uploadMaxTotalDuration
	}
	return time.Duration(secs) * time.Second
}

type deadlineExtendingReader struct {
	rc           *http.ResponseController
	r            io.ReadCloser
	idleTimeout  time.Duration
	hardDeadline time.Time
	minStep      time.Duration
	lastExtend   time.Time
}

func (d *deadlineExtendingReader) Read(p []byte) (int, error) {
	n, err := d.r.Read(p)
	if n > 0 && d.rc != nil {
		now := time.Now()
		if now.Sub(d.lastExtend) >= d.minStep {
			next := now.Add(d.idleTimeout)
			if next.After(d.hardDeadline) {
				next = d.hardDeadline
			}
			_ = d.rc.SetReadDeadline(next)
			d.lastExtend = now
		}
	}
	return n, err
}

func (d *deadlineExtendingReader) Close() error {
	return d.r.Close()
}

func resolveISODir() (string, error) {
	dir := strings.TrimSpace(os.Getenv("SPARKVE_ISO_DIR"))
	if dir == "" {
		dir = defaultISODir
	}
	return filepath.Abs(dir)
}

func imageFormatFromExt(filename string) (format, defaultKind string) {
	switch strings.ToLower(filepath.Ext(filename)) {
	case ".iso":
		return "iso", "iso"
	case ".qcow2":
		return "qcow2", "base-image"
	default:
		return "raw", "base-image"
	}
}

func (store *Store) mergeImagesWithDisk(absDir string, reg []models.OSImage) ([]models.OSImage, bool) {
	root, err := os.OpenRoot(absDir)
	if err != nil {
		out := make([]models.OSImage, len(reg))
		copy(out, reg)
		return out, false
	}
	defer func() { _ = root.Close() }()

	dirFile, err := root.Open(".")
	if err != nil {
		out := make([]models.OSImage, len(reg))
		copy(out, reg)
		return out, false
	}
	defer func() { _ = dirFile.Close() }()

	entries, err := dirFile.ReadDir(-1)
	if err != nil {
		out := make([]models.OSImage, len(reg))
		copy(out, reg)
		return out, false
	}

	seen := make(map[string]bool, len(reg))
	out := make([]models.OSImage, 0, len(reg)+len(entries))
	for _, img := range reg {
		seen[strings.ToLower(img.Filename)] = true
		out = append(out, img)
	}
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || entry.Type()&os.ModeSymlink != 0 || !validImageFile.MatchString(name) {
			continue
		}
		if seen[strings.ToLower(name)] {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		fmtName, kind := imageFormatFromExt(name)
		sizeGB := math.Round((float64(info.Size())/(1024*1024*1024))*10000) / 10000
		out = append(out, models.OSImage{
			ID:             "disk-" + name,
			Name:           name,
			Filename:       name,
			Kind:           kind,
			OSFamily:       "Linux",
			Version:        "on-disk",
			SizeGB:         sizeGB,
			Format:         fmtName,
			StoragePool:    "local-iso",
			ChecksumSHA256: "on-disk-unhashed",
			UploadedAt:     info.ModTime().UTC(),
		})
	}
	return out, true
}

var imageUploadSem = make(chan struct{}, 2)

func (store *Store) registerImageRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/images", store.withPerm(rbac.ActionReadCluster, func(w http.ResponseWriter, _ *http.Request, _ tokenPrincipal) {
		absDir, dirErr := resolveISODir()
		store.mu.RLock()
		regCopy := make([]models.OSImage, len(store.images))
		copy(regCopy, store.images)
		store.mu.RUnlock()

		var images []models.OSImage
		isoAvailable := false
		if dirErr == nil {
			images, isoAvailable = store.mergeImagesWithDisk(absDir, regCopy)
		} else {
			images = regCopy
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"metadataOnly":    !isoAvailable,
			"isoDir":          absDir,
			"isoDirAvailable": isoAvailable,
			"images":          images,
		})
	}))

	mux.HandleFunc("POST /api/images/upload", store.withPerm(rbac.ActionManageStorage, func(w http.ResponseWriter, r *http.Request, p tokenPrincipal) {
		select {
		case imageUploadSem <- struct{}{}:
			defer func() { <-imageUploadSem }()
		default:
			writeTooManyRequests(w, r, 5, "Too many concurrent image uploads in progress. Retry shortly.")
			return
		}
		absDir, err := resolveISODir()
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "unable to resolve ISO directory"})
			return
		}
		root, err := os.OpenRoot(absDir)
		if err != nil {
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{
				"error": "ISO directory unavailable on this host: " + absDir,
				"code":  "ISO_DIR_UNAVAILABLE",
			})
			return
		}
		defer func() { _ = root.Close() }()

		maxUploadBytes := resolveMaxImageUploadBytes()
		limitLabel := formatUploadLimit(maxUploadBytes)
		now := time.Now()
		hardDeadline := now.Add(uploadMaxDuration(maxUploadBytes))
		initialReadDeadline := now.Add(uploadIOIdleTimeout)
		if initialReadDeadline.After(hardDeadline) {
			initialReadDeadline = hardDeadline
		}
		rc := http.NewResponseController(w)
		_ = rc.SetReadDeadline(initialReadDeadline)
		// Clear write deadline while streaming the request body; restore before sending responses.
		_ = rc.SetWriteDeadline(time.Time{})
		writeUploadJSON := func(status int, payload any) {
			_ = rc.SetWriteDeadline(time.Now().Add(uploadWriteResponseTimeout))
			writeJSON(w, status, payload)
		}
		r.Body = http.MaxBytesReader(w, &deadlineExtendingReader{
			rc:           rc,
			r:            r.Body,
			idleTimeout:  uploadIOIdleTimeout,
			hardDeadline: hardDeadline,
			minStep:      uploadDeadlineExtendStep,
			lastExtend:   now,
		}, maxUploadBytes)
		mr, err := r.MultipartReader()
		if err != nil {
			writeUploadJSON(http.StatusBadRequest, map[string]string{"error": "multipart/form-data upload required with field 'file'"})
			return
		}

		fields := map[string]string{}
		var (
			uploadedName string
			tmpName      string
			written      int64
			shaHex       string
		)
		cleanupTmp := func() {
			if tmpName != "" {
				_ = root.Remove(tmpName)
				tmpName = ""
			}
		}
		defer cleanupTmp()

		for {
			part, pErr := mr.NextPart()
			if errors.Is(pErr, io.EOF) {
				break
			}
			if pErr != nil {
				var maxErr *http.MaxBytesError
				if errors.As(pErr, &maxErr) {
					writeUploadJSON(http.StatusRequestEntityTooLarge, map[string]string{"error": "upload exceeds " + limitLabel + " limit"})
					return
				}
				writeUploadJSON(http.StatusBadRequest, map[string]string{"error": "malformed multipart upload"})
				return
			}
			formName := part.FormName()
			if formName == "file" {
				if uploadedName != "" {
					_ = part.Close()
					writeUploadJSON(http.StatusBadRequest, map[string]string{"error": "only one 'file' part is permitted per upload"})
					return
				}
				_, cdParams, _ := mime.ParseMediaType(part.Header.Get("Content-Disposition"))
				rawName := strings.TrimSpace(cdParams["filename"])
				if rawName == "" {
					rawName = strings.TrimSpace(part.FileName())
				}
				if rawName == "" || strings.Contains(rawName, "..") || strings.ContainsAny(rawName, `/\`) || filepath.Base(rawName) != rawName || !validImageFile.MatchString(rawName) {
					_ = part.Close()
					writeUploadJSON(http.StatusBadRequest, map[string]string{"error": "invalid image filename (allowlist: .iso, .qcow2, .raw, .img; no traversal)"})
					return
				}
				if _, statErr := root.Lstat(rawName); statErr == nil {
					_ = part.Close()
					writeUploadJSON(http.StatusConflict, map[string]string{"error": "image file already exists on disk"})
					return
				}
				store.mu.RLock()
				dup := false
				for _, img := range store.images {
					if strings.EqualFold(img.Filename, rawName) {
						dup = true
						break
					}
				}
				store.mu.RUnlock()
				if dup {
					_ = part.Close()
					writeUploadJSON(http.StatusConflict, map[string]string{"error": "image filename already registered"})
					return
				}

				store.mu.Lock()
				seqTag := store.nextIDLocked("upl")
				store.mu.Unlock()
				tmpName = fmt.Sprintf(".%s.%d.tmp", seqTag, os.Getpid())
				f, openErr := root.OpenFile(tmpName, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
				if openErr != nil {
					_ = part.Close()
					tmpName = ""
					writeUploadJSON(http.StatusServiceUnavailable, map[string]string{"error": "ISO directory is not writable by sparkved", "code": "ISO_DIR_READONLY"})
					return
				}
				hasher := sha256.New()
				n, copyErr := io.Copy(io.MultiWriter(f, hasher), part)
				_ = part.Close()
				if copyErr != nil {
					_ = f.Close()
					var maxErr *http.MaxBytesError
					if errors.As(copyErr, &maxErr) {
						writeUploadJSON(http.StatusRequestEntityTooLarge, map[string]string{"error": "upload exceeds " + limitLabel + " limit"})
						return
					}
					writeUploadJSON(http.StatusInternalServerError, map[string]string{"error": "failed writing uploaded image"})
					return
				}
				if n == 0 {
					_ = f.Close()
					writeUploadJSON(http.StatusBadRequest, map[string]string{"error": "uploaded image is empty"})
					return
				}
				if syncErr := f.Sync(); syncErr != nil {
					_ = f.Close()
					writeUploadJSON(http.StatusInternalServerError, map[string]string{"error": "failed syncing uploaded image"})
					return
				}
				if closeErr := f.Close(); closeErr != nil {
					writeUploadJSON(http.StatusInternalServerError, map[string]string{"error": "failed finalizing uploaded image"})
					return
				}
				uploadedName = rawName
				written = n
				shaHex = hex.EncodeToString(hasher.Sum(nil))
				continue
			}
			val, rErr := io.ReadAll(io.LimitReader(part, 1024))
			_ = part.Close()
			if rErr == nil && formName != "" {
				fields[formName] = strings.TrimSpace(string(val))
			}
		}

		if uploadedName == "" || tmpName == "" {
			writeUploadJSON(http.StatusBadRequest, map[string]string{"error": "missing 'file' part in multipart upload"})
			return
		}
		store.mu.Lock()
		dupFinal := false
		for _, img := range store.images {
			if strings.EqualFold(img.Filename, uploadedName) {
				dupFinal = true
				break
			}
		}
		if dupFinal {
			store.mu.Unlock()
			writeUploadJSON(http.StatusConflict, map[string]string{"error": "image filename already registered"})
			return
		}
		if _, statErr := root.Lstat(uploadedName); statErr == nil {
			store.mu.Unlock()
			writeUploadJSON(http.StatusConflict, map[string]string{"error": "image file already exists on disk"})
			return
		}
		if err := root.Rename(tmpName, uploadedName); err != nil {
			store.mu.Unlock()
			writeUploadJSON(http.StatusInternalServerError, map[string]string{"error": "failed moving uploaded image into place"})
			return
		}
		store.mu.Unlock()
		tmpName = ""

		fmtName, defaultKind := imageFormatFromExt(uploadedName)
		kind := defaultKind
		if k := fields["kind"]; validImageKinds[k] {
			kind = k
		}
		displayName := fields["name"]
		if displayName == "" || strings.ContainsAny(displayName, "\r\n") {
			displayName = uploadedName
		}
		osFamily := fields["osFamily"]
		if osFamily == "" || strings.ContainsAny(osFamily, "\r\n") {
			osFamily = "Linux"
		}
		ver := fields["version"]
		if ver == "" || strings.ContainsAny(ver, "\r\n") {
			ver = "uploaded"
		}
		pool := fields["storagePool"]
		if pool == "" || !validPoolName.MatchString(pool) {
			pool = "local-iso"
		}
		sizeGB := math.Round((float64(written)/(1024*1024*1024))*10000) / 10000

		store.mu.Lock()
		img := models.OSImage{
			ID:             store.nextIDLocked("img"),
			Name:           displayName,
			Filename:       uploadedName,
			Kind:           kind,
			OSFamily:       osFamily,
			Version:        ver,
			SizeGB:         sizeGB,
			Format:         fmtName,
			StoragePool:    pool,
			ChecksumSHA256: shaHex,
			UploadedAt:     time.Now().UTC(),
		}
		store.images = append([]models.OSImage{img}, store.images...)
		store.recordAuditLocked(p.Actor, p.Role, "image:upload", uploadedName, "local", "success", fmt.Sprintf("uploaded %d bytes sha256=%s", written, shaHex[:12]))
		store.enqueuePGLocked(pgWriteOp{kind: pgOpUpsertOSImage, osImage: img})
		store.mu.Unlock()
		ov := store.buildOverview()

		writeUploadJSON(http.StatusCreated, map[string]any{
			"metadataOnly": false,
			"isoDir":       absDir,
			"sizeBytes":    written,
			"image":        img,
			"overview":     ov,
		})
	}))

	mux.HandleFunc("POST /api/images", store.withPerm(rbac.ActionManageStorage, func(w http.ResponseWriter, r *http.Request, p tokenPrincipal) {
		var req models.OSImage
		if err := decodeJSON(w, r, 16384, &req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json payload"})
			return
		}
		if req.Name == "" || !validImageKinds[req.Kind] || !validImageFormats[req.Format] || req.SizeGB <= 0 || strings.Contains(req.Filename, "..") || filepath.Base(req.Filename) != req.Filename || !validImageFile.MatchString(req.Filename) {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid image metadata"})
			return
		}
		status, payload := func() (int, map[string]any) {
			store.mu.Lock()
			defer store.mu.Unlock()
			for _, img := range store.images {
				if strings.EqualFold(img.Filename, req.Filename) {
					return http.StatusConflict, map[string]any{"error": "image filename already registered"}
				}
			}
			req.ID = store.nextIDLocked("img")
			if req.ChecksumSHA256 == "" {
				req.ChecksumSHA256 = "unverified-pending-upload"
			}
			req.UploadedAt = time.Now().UTC()
			store.images = append([]models.OSImage{req}, store.images...)
			store.recordAuditLocked(p.Actor, p.Role, "image:register", req.Filename, "local", "success", "registered image metadata")
			store.enqueuePGLocked(pgWriteOp{kind: pgOpUpsertOSImage, osImage: req})
			return http.StatusCreated, map[string]any{"metadataOnly": true, "image": req}
		}()
		if status < 300 {
			payload["overview"] = store.buildOverview()
		}
		writeJSON(w, status, payload)
	}))

	mux.HandleFunc("DELETE /api/images/{id}", store.withPerm(rbac.ActionManageStorage, func(w http.ResponseWriter, r *http.Request, p tokenPrincipal) {
		id := r.PathValue("id")
		status, payload := func() (int, map[string]any) {
			store.mu.Lock()
			defer store.mu.Unlock()
			for i, img := range store.images {
				if img.ID == id {
					store.images = append(store.images[:i], store.images[i+1:]...)
					store.recordAuditLocked(p.Actor, p.Role, "image:delete", img.Filename, "local", "success", "removed image metadata")
					store.enqueuePGLocked(pgWriteOp{kind: pgOpDeleteOSImage, id: id})
					return http.StatusOK, map[string]any{"deletedId": id}
				}
			}
			return http.StatusNotFound, map[string]any{"error": "image not found"}
		}()
		if status < 300 {
			payload["overview"] = store.buildOverview()
		}
		writeJSON(w, status, payload)
	}))
}
