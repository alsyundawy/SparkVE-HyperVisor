// Package agent collects live Linux host, cluster, storage, and peer telemetry.
package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/sparkve/sparkved/internal/helperclient"
	"github.com/sparkve/sparkved/internal/helperproto"
)

// ErrCephUnavailable is returned when the Ceph RBD CLI or cluster keyring is absent.
var ErrCephUnavailable = errors.New("ceph RBD CLI or cluster unreachable")

// RBDImageInfo describes a real Ceph-RBD volume from `rbd ls -l --format json`.
type RBDImageInfo struct {
	Name      string  `json:"name"`
	Pool      string  `json:"pool"`
	SizeBytes int64   `json:"sizeBytes"`
	SizeGB    float64 `json:"sizeGb"`
	Format    int     `json:"format"`
	Protected bool    `json:"protected"`
	InUse     bool    `json:"inUse"`
}

var (
	safeRBDPoolRe  = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{1,48}$`)
	safeRBDImageRe = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{1,62}$`)
)

func validateRBDTarget(pool, image string) error {
	if !safeRBDPoolRe.MatchString(pool) || strings.Contains(pool, "..") {
		return fmt.Errorf("invalid RBD pool name")
	}
	if image != "" && (!safeRBDImageRe.MatchString(image) || strings.Contains(image, "..")) {
		return fmt.Errorf("invalid RBD image name")
	}
	return nil
}

// ParseRBDListJSON parses `rbd ls -l --format json <pool>` safely.
func ParseRBDListJSON(pool string, raw []byte) ([]RBDImageInfo, error) {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "[]" {
		return []RBDImageInfo{}, nil
	}
	var entries []struct {
		Image     string `json:"image"`
		Size      int64  `json:"size"`
		Format    int    `json:"format"`
		Protected string `json:"protected"`
		LockType  string `json:"lock_type"`
	}
	if err := json.Unmarshal([]byte(trimmed), &entries); err != nil {
		return nil, fmt.Errorf("parse rbd list json: %w", err)
	}
	out := make([]RBDImageInfo, 0, len(entries))
	for _, e := range entries {
		out = append(out, RBDImageInfo{
			Name:      e.Image,
			Pool:      pool,
			SizeBytes: e.Size,
			SizeGB:    math.Round((float64(e.Size)/(1024*1024*1024))*100) / 100,
			Format:    e.Format,
			Protected: strings.EqualFold(e.Protected, "true"),
			InUse:     strings.TrimSpace(e.LockType) != "",
		})
	}
	return out, nil
}

// listCephPools runs constant-argv `ceph osd pool ls --format json` to confirm real pool membership.
func listCephPools(ctx context.Context) ([]string, error) {
	if _, err := exec.LookPath("ceph"); err != nil {
		return nil, ErrCephUnavailable
	}
	cCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	raw, err := exec.CommandContext(cCtx, "ceph", "osd", "pool", "ls", "--format", "json").Output()
	if err != nil {
		return nil, ErrCephUnavailable
	}
	var pools []string
	if err := json.Unmarshal(raw, &pools); err != nil {
		return nil, fmt.Errorf("parse ceph pools json: %w", err)
	}
	return pools, nil
}

func resolveVerifiedCephPool(ctx context.Context, pool string) (string, error) {
	if err := validateRBDTarget(pool, ""); err != nil {
		return "", err
	}
	pools, err := listCephPools(ctx)
	if err != nil {
		return "", err
	}
	for _, existing := range pools {
		if existing == pool {
			return existing, nil
		}
	}
	return "", fmt.Errorf("ceph pool %q not found", pool)
}

func listRBDImagesDirect(ctx context.Context, pool string) ([]RBDImageInfo, error) {
	verifiedPool, err := resolveVerifiedCephPool(ctx, pool)
	if err != nil {
		return nil, err
	}
	if _, err := exec.LookPath("rbd"); err != nil {
		return nil, ErrCephUnavailable
	}
	cCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	// #nosec G204 -- constant binary, zero shell; pool validated via regex allowlist and confirmed against `ceph osd pool ls`.
	raw, err := exec.CommandContext(cCtx, "rbd", "ls", "-l", "--format", "json", verifiedPool).Output()
	if err != nil {
		return nil, ErrCephUnavailable
	}
	return ParseRBDListJSON(verifiedPool, raw)
}

// ListRBDImages queries real Ceph-RBD volumes in a validated pool (zero shell).
// When the sparkved-helper Unix socket exists, the query runs through helper RPC
// so unprivileged sparkved never needs direct access to /etc/ceph.
func ListRBDImages(ctx context.Context, pool string) ([]RBDImageInfo, error) {
	if err := validateRBDTarget(pool, ""); err != nil {
		return nil, err
	}
	if helperSocketExists() {
		var raw json.RawMessage
		err := helperclient.New("", 0).Call(ctx, helperproto.MethodCephRBD, helperproto.CephRBDParams{
			Action: "ls",
			Pool:   pool,
		}, &raw)
		if err == nil {
			return ParseRBDListJSON(pool, raw)
		}
		if errors.Is(err, helperclient.ErrHelperUnavailable) && os.Getenv("SPARKVE_DIRECT_RBD") == "1" {
			return listRBDImagesDirect(ctx, pool)
		}
		if errors.Is(err, helperclient.ErrHelperUnavailable) || strings.Contains(err.Error(), "CEPH_UNAVAILABLE") || strings.Contains(err.Error(), "NOT_CONFIGURED") {
			return nil, fmt.Errorf("%w: %v", ErrCephUnavailable, err)
		}
		return nil, err
	}
	return listRBDImagesDirect(ctx, pool)
}

func helperSocketExists() bool {
	sock := strings.TrimSpace(os.Getenv("SPARKVE_HELPER_SOCKET"))
	if sock == "" {
		sock = helperproto.SocketPath
	}
	cleaned := filepath.Clean(sock)
	if !filepath.IsAbs(cleaned) {
		return false
	}
	root, err := os.OpenRoot(filepath.Dir(cleaned))
	if err != nil {
		return false
	}
	defer func() { _ = root.Close() }()
	info, err := root.Lstat(filepath.Base(cleaned))
	if err != nil {
		return false
	}
	return info.Mode()&os.ModeSocket != 0
}

func callHelperCephRBD(ctx context.Context, params helperproto.CephRBDParams) (bool, error) {
	if helperSocketExists() {
		err := helperclient.New("", 0).Call(ctx, helperproto.MethodCephRBD, params, nil)
		if err == nil {
			return true, nil
		}
		if errors.Is(err, helperclient.ErrHelperUnavailable) && os.Getenv("SPARKVE_DIRECT_RBD") == "1" {
			return false, nil
		}
		if errors.Is(err, helperclient.ErrHelperUnavailable) {
			return true, fmt.Errorf("%w: %w", ErrCephUnavailable, err)
		}
		if strings.Contains(err.Error(), "CEPH_UNAVAILABLE") || strings.Contains(err.Error(), "NOT_CONFIGURED") {
			return true, fmt.Errorf("%w: %v", ErrCephUnavailable, err)
		}
		return true, err
	}
	if os.Getenv("SPARKVE_DIRECT_RBD") == "1" {
		return false, nil
	}
	return true, fmt.Errorf("%w: %w (set SPARKVE_DIRECT_RBD=1 for legacy direct rbd CLI)", ErrCephUnavailable, helperclient.ErrHelperUnavailable)
}

// CreateRBDImage provisions a real Ceph-RBD format v2 volume (sizeGB 1..65536, zero shell).
// When the sparkved-helper Unix socket exists, the mutation is delegated over RPC.
// Direct rbd CLI fallback requires SPARKVE_DIRECT_RBD=1.
func CreateRBDImage(ctx context.Context, pool, image string, sizeGB int) error {
	if err := validateRBDTarget(pool, image); err != nil {
		return err
	}
	if sizeGB < 1 || sizeGB > 65536 {
		return fmt.Errorf("sizeGb must be between 1 and 65536")
	}
	sizeMB := int64(sizeGB) * 1024
	if handled, err := callHelperCephRBD(ctx, helperproto.CephRBDParams{
		Action: "create",
		Pool:   pool,
		Image:  image,
		SizeMB: sizeMB,
	}); handled {
		return err
	}
	verifiedPool, err := resolveVerifiedCephPool(ctx, pool)
	if err != nil {
		return err
	}
	if _, err := exec.LookPath("rbd"); err != nil {
		return ErrCephUnavailable
	}
	sizeMBStr := strconv.FormatInt(sizeMB, 10)
	spec := verifiedPool + "/" + image
	cCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	// #nosec G204 -- constant binary, zero shell; pool verified against cluster, image matches alphanumeric allowlist, sizeMB is bounded integer.
	if out, err := exec.CommandContext(cCtx, "rbd", "create", "--image-format", "2", "--size", sizeMBStr, spec).CombinedOutput(); err != nil {
		return fmt.Errorf("rbd create failed: %s", strings.TrimSpace(string(out)))
	}
	return nil
}

// DeleteRBDImage deletes an unattached/unprotected Ceph-RBD volume (zero shell).
// When the sparkved-helper Unix socket exists, the mutation is delegated over RPC.
// Direct rbd CLI fallback requires SPARKVE_DIRECT_RBD=1.
func DeleteRBDImage(ctx context.Context, pool, image string) error {
	if err := validateRBDTarget(pool, image); err != nil {
		return err
	}
	if handled, err := callHelperCephRBD(ctx, helperproto.CephRBDParams{
		Action: "rm",
		Pool:   pool,
		Image:  image,
	}); handled {
		return err
	}
	imgs, err := listRBDImagesDirect(ctx, pool)
	if err != nil {
		return err
	}
	var verifiedName string
	for _, img := range imgs {
		if img.Name == image {
			if img.Protected || img.InUse {
				return fmt.Errorf("rbd image %q is protected or currently in use", image)
			}
			verifiedName = img.Name
			break
		}
	}
	if verifiedName == "" {
		return fmt.Errorf("rbd image %q not found in pool %q", image, pool)
	}
	spec := pool + "/" + verifiedName
	cCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	// #nosec G204 -- constant binary, zero shell; pool and image confirmed against live cluster metadata and alphanumeric allowlist.
	if out, err := exec.CommandContext(cCtx, "rbd", "rm", spec).CombinedOutput(); err != nil {
		return fmt.Errorf("rbd rm failed: %s", strings.TrimSpace(string(out)))
	}
	return nil
}

// ScrubCephPool triggers a safe non-destructive Ceph PG scrub on a validated pool.
func ScrubCephPool(ctx context.Context, pool string) error {
	verifiedPool, err := resolveVerifiedCephPool(ctx, pool)
	if err != nil {
		return err
	}
	cCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	// #nosec G204 -- constant binary, zero shell; pool verified against `ceph osd pool ls` and alphanumeric allowlist.
	if out, err := exec.CommandContext(cCtx, "ceph", "osd", "pool", "scrub", verifiedPool).CombinedOutput(); err != nil {
		return fmt.Errorf("ceph scrub failed: %s", strings.TrimSpace(string(out)))
	}
	return nil
}
