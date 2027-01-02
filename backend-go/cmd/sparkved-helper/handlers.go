// Package main implements the sparkved-helper privileged Unix-socket RPC daemon.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/sparkve/sparkved/internal/firewall"
	"github.com/sparkve/sparkved/internal/helperproto"
	"github.com/sparkve/sparkved/internal/ksm"
	"github.com/sparkve/sparkved/internal/netapply"
	"github.com/sparkve/sparkved/internal/smart"
	"github.com/sparkve/sparkved/internal/vma"
)

const (
	maxCmdOutputBytes = 512 * 1024
	maxStubParamBytes = 64 * 1024
	maxBrowseEntries  = 500
	maxFailedUnits    = 200
)

var (
	safeRBDPoolRe       = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{1,48}$`)
	safeRBDImageRe      = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{1,62}$`)
	safeLXCNameRe       = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,62}$`)
	safeVMAFileRe       = regexp.MustCompile(`(?i)^[a-zA-Z0-9][a-zA-Z0-9._-]{0,180}\.vma(\.(zst|gz|lzo))?$`)
	safeIDMapRe         = regexp.MustCompile(`^[0-9]{1,10}:[0-9]{1,10}:[0-9]{1,10}$`)
	safeMountOptTokenRe = regexp.MustCompile(`^[a-zA-Z0-9._=:/-]{1,64}$`)
	safeAPTPkgRe        = regexp.MustCompile(`^[a-z0-9][a-z0-9+.-]{0,63}(=[a-zA-Z0-9.+:~-]{1,64})?$`)
	errBinMissing       = errors.New("required host binary not installed")
)

type limitedOutput struct {
	mu  sync.Mutex
	buf bytes.Buffer
	max int
}

func (b *limitedOutput) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	rem := b.max - b.buf.Len()
	if rem > 0 {
		chunk := p
		if len(chunk) > rem {
			chunk = chunk[:rem]
		}
		_, _ = b.buf.Write(chunk)
	}
	return len(p), nil
}

func (b *limitedOutput) Bytes() []byte {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := make([]byte, b.buf.Len())
	copy(out, b.buf.Bytes())
	return out
}

func subsystemForMethod(m helperproto.Method) string {
	switch m {
	case helperproto.MethodNetworkApply:
		return "network"
	case helperproto.MethodFirewallApply:
		return "firewall"
	case helperproto.MethodSDNApply:
		return "sdn"
	case helperproto.MethodLXCExec, helperproto.MethodLXCUsernsExec:
		return "lxc"
	case helperproto.MethodVirtV2VRun, helperproto.MethodVMAExtract:
		return "migrate"
	case helperproto.MethodStorageMount:
		return "storage"
	case helperproto.MethodBackupFileBrowse:
		return "backup"
	case helperproto.MethodSmartProbe:
		return "smart"
	case helperproto.MethodSystemdFailedUnits:
		return "systemd"
	case helperproto.MethodCephStats, helperproto.MethodCephRBD:
		return "ceph"
	case helperproto.MethodOrchProbe:
		return "orch"
	case helperproto.MethodKSMSet:
		return "ksm"
	case helperproto.MethodAPTApply:
		return "apt"
	default:
		return "default"
	}
}

func (s *helperServer) dispatch(ctx context.Context, req helperproto.Request) helperproto.Response {
	sub := subsystemForMethod(req.Method)
	if mu, ok := s.subsysMu[sub]; ok {
		mu.Lock()
		defer mu.Unlock()
	}

	switch req.Method {
	case helperproto.MethodOrchProbe:
		return s.handleOrchProbe(ctx, req)
	case helperproto.MethodSmartProbe:
		return s.handleSmartProbe(ctx, req)
	case helperproto.MethodCephStats:
		return s.handleCephStats(ctx, req)
	case helperproto.MethodCephRBD:
		return s.handleCephRBD(ctx, req)
	case helperproto.MethodSystemdFailedUnits:
		return s.handleSystemdFailedUnits(ctx, req)
	case helperproto.MethodBackupFileBrowse:
		return s.handleBackupFileBrowse(req)
	case helperproto.MethodKSMSet:
		return s.handleKSMSet(req)
	case helperproto.MethodVMAExtract:
		return s.handleVMAExtract(req)
	case helperproto.MethodNetworkApply:
		return s.handleNetworkApply(ctx, req)
	case helperproto.MethodFirewallApply:
		return s.handleFirewallApply(ctx, req)
	case helperproto.MethodSDNApply:
		return s.handleSDNApply(ctx, req)
	case helperproto.MethodLXCExec:
		return s.handleLXCExec(ctx, req)
	case helperproto.MethodLXCUsernsExec:
		return s.handleLXCUsernsExec(ctx, req)
	case helperproto.MethodVirtV2VRun:
		return s.handleVirtV2VRun(ctx, req)
	case helperproto.MethodStorageMount:
		return s.handleStorageMount(ctx, req)
	case helperproto.MethodAPTApply:
		return s.handleAPTApply(ctx, req)
	default:
		return errResponse(req.ID, "METHOD_NOT_ALLOWED", helperproto.ErrMethodNotAllowed.Error())
	}
}

func decodeEmptyParams(raw json.RawMessage) error {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return nil
	}
	var empty struct{}
	return helperproto.DecodeStrict(bytes.NewReader(trimmed), &empty)
}

func resolveFixedBinary(candidates ...string) (string, error) {
	for _, p := range candidates {
		info, err := os.Stat(p)
		if err == nil && info.Mode().IsRegular() && info.Mode()&0o111 != 0 {
			return p, nil
		}
	}
	return "", errBinMissing
}

func runFixedCommand(ctx context.Context, timeout time.Duration, env []string, binary string, args ...string) ([]byte, []byte, error) {
	cCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	// #nosec G204 -- constant absolute binary path and strictly validated args; zero shell.
	cmd := exec.CommandContext(cCtx, binary, args...)
	cmd.WaitDelay = time.Second
	if len(env) > 0 {
		cmd.Env = env
	} else {
		cmd.Env = []string{"PATH=/usr/sbin:/usr/bin:/sbin:/bin", "LC_ALL=C"}
	}
	stdout := limitedOutput{max: maxCmdOutputBytes}
	stderr := limitedOutput{max: 16 * 1024}
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	return stdout.Bytes(), stderr.Bytes(), err
}

func (s *helperServer) handleSmartProbe(ctx context.Context, req helperproto.Request) helperproto.Response {
	if err := decodeEmptyParams(req.Params); err != nil {
		return errResponse(req.ID, "INVALID_ARGUMENT", "smart.probe accepts no parameters")
	}
	disks, err := smart.ProbeHostDevicesCached(ctx)
	if err != nil {
		if errors.Is(err, smart.ErrSmartUnavailable) {
			return errResponse(req.ID, "NOT_CONFIGURED", "smartctl not installed or unavailable on this host")
		}
		return errResponse(req.ID, "SMART_ERROR", err.Error())
	}
	return okResponse(req.ID, disks)
}

func (s *helperServer) handleCephStats(ctx context.Context, req helperproto.Request) helperproto.Response {
	if err := decodeEmptyParams(req.Params); err != nil {
		return errResponse(req.ID, "INVALID_ARGUMENT", "ceph.stats accepts no parameters")
	}
	cephBin, err := resolveFixedBinary("/usr/bin/ceph")
	if err != nil {
		return errResponse(req.ID, "NOT_CONFIGURED", "ceph binary is not installed on this host")
	}
	stdout, stderr, runErr := runFixedCommand(ctx, 5*time.Second, nil, cephBin, "status", "--format", "json")
	if runErr != nil {
		msg := strings.TrimSpace(string(stderr))
		if msg == "" {
			msg = "ceph status failed"
		}
		return errResponse(req.ID, "CEPH_UNAVAILABLE", msg)
	}
	if !json.Valid(stdout) {
		return errResponse(req.ID, "CEPH_UNAVAILABLE", "ceph status returned invalid JSON")
	}
	return okResponse(req.ID, json.RawMessage(stdout))
}

func validateCephRBDParams(p helperproto.CephRBDParams) error {
	if !safeRBDPoolRe.MatchString(p.Pool) || strings.Contains(p.Pool, "..") {
		return errors.New("invalid RBD pool name")
	}
	action := strings.ToLower(strings.TrimSpace(p.Action))
	switch action {
	case "ls", "scrub":
		if p.Image != "" {
			return fmt.Errorf("rbd %s does not accept an image name", action)
		}
		if p.SizeMB != 0 {
			return fmt.Errorf("rbd %s does not accept sizeMb", action)
		}
	case "create":
		if !safeRBDImageRe.MatchString(p.Image) || strings.Contains(p.Image, "..") {
			return errors.New("invalid RBD image name")
		}
		if p.SizeMB < 1 || p.SizeMB > 65536*1024 {
			return errors.New("sizeMb must be between 1 and 67108864")
		}
	case "rm", "info", "export-diff":
		if !safeRBDImageRe.MatchString(p.Image) || strings.Contains(p.Image, "..") {
			return errors.New("invalid RBD image name")
		}
		if p.SizeMB != 0 {
			return fmt.Errorf("rbd %s does not accept sizeMb", action)
		}
	default:
		return fmt.Errorf("unsupported rbd action %q", p.Action)
	}
	return nil
}

func verifyCephPool(ctx context.Context, cephBin, pool string) error {
	stdout, _, err := runFixedCommand(ctx, 5*time.Second, nil, cephBin, "osd", "pool", "ls", "--format", "json")
	if err != nil {
		return errors.New("CEPH_UNAVAILABLE: unable to list ceph pools")
	}
	var pools []string
	if err := json.Unmarshal(stdout, &pools); err != nil {
		return errors.New("CEPH_UNAVAILABLE: malformed ceph pools JSON")
	}
	for _, existing := range pools {
		if existing == pool {
			return nil
		}
	}
	return fmt.Errorf("ceph pool %q not found", pool)
}

func (s *helperServer) handleCephRBD(ctx context.Context, req helperproto.Request) helperproto.Response {
	if len(bytes.TrimSpace(req.Params)) == 0 {
		return errResponse(req.ID, "INVALID_ARGUMENT", "ceph.rbd requires params")
	}
	var p helperproto.CephRBDParams
	if err := helperproto.DecodeStrict(bytes.NewReader(req.Params), &p); err != nil {
		return errResponse(req.ID, "INVALID_ARGUMENT", fmt.Sprintf("invalid ceph.rbd params: %v", err))
	}
	p.Action = strings.ToLower(strings.TrimSpace(p.Action))
	if err := validateCephRBDParams(p); err != nil {
		return errResponse(req.ID, "INVALID_ARGUMENT", err.Error())
	}
	if p.Action == "export-diff" {
		return errResponse(req.ID, "NOT_CONFIGURED", "ceph.rbd export-diff streaming target is not yet configured")
	}

	cephBin, cephErr := resolveFixedBinary("/usr/bin/ceph")
	rbdBin, rbdErr := resolveFixedBinary("/usr/bin/rbd")
	if cephErr != nil || rbdErr != nil {
		return errResponse(req.ID, "CEPH_UNAVAILABLE", "ceph/rbd binaries are not installed on this host")
	}
	if err := verifyCephPool(ctx, cephBin, p.Pool); err != nil {
		code := "INVALID_ARGUMENT"
		if strings.HasPrefix(err.Error(), "CEPH_UNAVAILABLE:") {
			code = "CEPH_UNAVAILABLE"
		}
		return errResponse(req.ID, code, strings.TrimPrefix(err.Error(), "CEPH_UNAVAILABLE: "))
	}

	switch p.Action {
	case "ls":
		stdout, stderr, err := runFixedCommand(ctx, 5*time.Second, nil, rbdBin, "ls", "-l", "--format", "json", p.Pool)
		if err != nil {
			return errResponse(req.ID, "CEPH_UNAVAILABLE", firstNonEmpty(string(stderr), "rbd ls failed"))
		}
		if !json.Valid(stdout) {
			return errResponse(req.ID, "CEPH_UNAVAILABLE", "rbd ls returned invalid JSON")
		}
		return okResponse(req.ID, json.RawMessage(stdout))
	case "info":
		spec := p.Pool + "/" + p.Image
		stdout, stderr, err := runFixedCommand(ctx, 5*time.Second, nil, rbdBin, "info", "--format", "json", spec)
		if err != nil {
			return errResponse(req.ID, "CEPH_ERROR", firstNonEmpty(string(stderr), "rbd info failed"))
		}
		if !json.Valid(stdout) {
			return errResponse(req.ID, "CEPH_ERROR", "rbd info returned invalid JSON")
		}
		return okResponse(req.ID, json.RawMessage(stdout))
	case "create":
		spec := p.Pool + "/" + p.Image
		sizeArg := strconv.FormatInt(p.SizeMB, 10)
		_, stderr, err := runFixedCommand(ctx, 10*time.Second, nil, rbdBin, "create", "--image-format", "2", "--size", sizeArg, spec)
		if err != nil {
			return errResponse(req.ID, "CEPH_ERROR", firstNonEmpty(string(stderr), "rbd create failed"))
		}
		return okResponse(req.ID, map[string]any{"created": true, "pool": p.Pool, "image": p.Image, "sizeMb": p.SizeMB})
	case "rm":
		listOut, stderr, err := runFixedCommand(ctx, 5*time.Second, nil, rbdBin, "ls", "-l", "--format", "json", p.Pool)
		if err != nil {
			return errResponse(req.ID, "CEPH_UNAVAILABLE", firstNonEmpty(string(stderr), "rbd ls failed"))
		}
		var entries []struct {
			Image     string `json:"image"`
			Protected string `json:"protected"`
			LockType  string `json:"lock_type"`
		}
		if err := json.Unmarshal(listOut, &entries); err != nil {
			return errResponse(req.ID, "CEPH_ERROR", "malformed rbd ls JSON")
		}
		found := false
		for _, e := range entries {
			if e.Image == p.Image {
				if strings.EqualFold(e.Protected, "true") || strings.TrimSpace(e.LockType) != "" {
					return errResponse(req.ID, "CONFLICT", fmt.Sprintf("rbd image %q is protected or currently in use", p.Image))
				}
				found = true
				break
			}
		}
		if !found {
			return errResponse(req.ID, "NOT_FOUND", fmt.Sprintf("rbd image %q not found in pool %q", p.Image, p.Pool))
		}
		spec := p.Pool + "/" + p.Image
		_, stderr, err = runFixedCommand(ctx, 10*time.Second, nil, rbdBin, "rm", spec)
		if err != nil {
			return errResponse(req.ID, "CEPH_ERROR", firstNonEmpty(string(stderr), "rbd rm failed"))
		}
		return okResponse(req.ID, map[string]any{"deleted": true, "pool": p.Pool, "image": p.Image})
	case "scrub":
		_, stderr, err := runFixedCommand(ctx, 10*time.Second, nil, cephBin, "osd", "pool", "scrub", p.Pool)
		if err != nil {
			return errResponse(req.ID, "CEPH_ERROR", firstNonEmpty(string(stderr), "ceph osd pool scrub failed"))
		}
		return okResponse(req.ID, map[string]any{"scrubbed": true, "pool": p.Pool})
	default:
		return errResponse(req.ID, "INVALID_ARGUMENT", "unsupported rbd action")
	}
}

type failedUnit struct {
	Unit        string `json:"unit"`
	Load        string `json:"load"`
	Active      string `json:"active"`
	Sub         string `json:"sub"`
	Description string `json:"description"`
}

func (s *helperServer) handleSystemdFailedUnits(ctx context.Context, req helperproto.Request) helperproto.Response {
	if err := decodeEmptyParams(req.Params); err != nil {
		return errResponse(req.ID, "INVALID_ARGUMENT", "systemd.failed_units accepts no parameters")
	}
	bin, err := resolveFixedBinary("/usr/bin/systemctl", "/bin/systemctl")
	if err != nil {
		return errResponse(req.ID, "NOT_CONFIGURED", "systemctl binary is not installed on this host")
	}
	stdout, stderr, runErr := runFixedCommand(ctx, 5*time.Second, nil, bin, "list-units", "--failed", "--no-pager", "--no-legend", "--output=json")
	if runErr != nil && !json.Valid(stdout) {
		return errResponse(req.ID, "SYSTEMD_UNAVAILABLE", firstNonEmpty(string(stderr), "systemctl failed"))
	}
	trimmed := bytes.TrimSpace(stdout)
	if len(trimmed) == 0 {
		return okResponse(req.ID, []failedUnit{})
	}
	var units []failedUnit
	if err := json.Unmarshal(trimmed, &units); err != nil {
		return errResponse(req.ID, "SYSTEMD_UNAVAILABLE", "systemctl returned invalid JSON")
	}
	if len(units) > maxFailedUnits {
		units = units[:maxFailedUnits]
	}
	return okResponse(req.ID, units)
}

type backupBrowseParams struct {
	Root    string `json:"root,omitempty"`
	RelPath string `json:"relPath,omitempty"`
}

type backupEntry struct {
	Name      string `json:"name"`
	IsDir     bool   `json:"isDir"`
	IsSymlink bool   `json:"isSymlink,omitempty"`
	SizeBytes int64  `json:"sizeBytes"`
	ModTime   string `json:"modTime"`
}

func resolveBackupRoots() []string {
	raw := strings.TrimSpace(os.Getenv("SPARKVE_BACKUP_ROOTS"))
	if raw == "" {
		return []string{"/var/lib/sparkve/backups", "/mnt/backups"}
	}
	parts := strings.Split(raw, ":")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" || !filepath.IsAbs(p) {
			continue
		}
		clean := filepath.Clean(p)
		if clean == "/" || strings.ContainsRune(clean, 0) {
			continue
		}
		out = append(out, clean)
	}
	if len(out) == 0 {
		return []string{"/var/lib/sparkve/backups", "/mnt/backups"}
	}
	return out
}

func validateRelPath(rel string) (string, error) {
	if rel == "" || rel == "." {
		return ".", nil
	}
	if strings.ContainsRune(rel, 0) || strings.ContainsRune(rel, '\\') || strings.HasPrefix(rel, "/") {
		return "", errors.New("relPath must be a clean relative path")
	}
	for _, seg := range strings.Split(rel, "/") {
		if seg == ".." {
			return "", errors.New("relPath must not contain parent traversal")
		}
	}
	clean := filepath.Clean(rel)
	if clean == ".." || strings.HasPrefix(clean, "../") || filepath.IsAbs(clean) {
		return "", errors.New("relPath escapes backup root")
	}
	return clean, nil
}

func (s *helperServer) handleBackupFileBrowse(req helperproto.Request) helperproto.Response {
	var p backupBrowseParams
	if len(bytes.TrimSpace(req.Params)) > 0 {
		if err := helperproto.DecodeStrict(bytes.NewReader(req.Params), &p); err != nil {
			return errResponse(req.ID, "INVALID_ARGUMENT", fmt.Sprintf("invalid backup.file_browse params: %v", err))
		}
	}
	selectedRoot := ""
	if strings.TrimSpace(p.Root) == "" {
		if len(s.backupRoots) == 0 {
			return errResponse(req.ID, "NOT_CONFIGURED", "no backup roots configured")
		}
		selectedRoot = s.backupRoots[0]
	} else {
		candidate := filepath.Clean(strings.TrimSpace(p.Root))
		for _, allowed := range s.backupRoots {
			if candidate == allowed {
				selectedRoot = allowed
				break
			}
		}
		if selectedRoot == "" {
			return errResponse(req.ID, "FORBIDDEN", "requested backup root is not in allowlist")
		}
	}

	rel, err := validateRelPath(p.RelPath)
	if err != nil {
		return errResponse(req.ID, "INVALID_ARGUMENT", err.Error())
	}

	root, err := os.OpenRoot(selectedRoot)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return errResponse(req.ID, "NOT_CONFIGURED", "configured backup root does not exist on this host")
		}
		return errResponse(req.ID, "BACKUP_ERROR", err.Error())
	}
	defer func() { _ = root.Close() }()

	if rel != "." {
		info, statErr := root.Lstat(rel)
		if statErr != nil {
			return errResponse(req.ID, "NOT_FOUND", "backup path not found")
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return errResponse(req.ID, "FORBIDDEN", "symlinks are not traversable")
		}
		if !info.IsDir() {
			return errResponse(req.ID, "INVALID_ARGUMENT", "backup path is not a directory")
		}
	}

	dirFile, err := root.Open(rel)
	if err != nil {
		return errResponse(req.ID, "BACKUP_ERROR", err.Error())
	}
	defer func() { _ = dirFile.Close() }()

	dirEntries, err := dirFile.ReadDir(maxBrowseEntries + 1)
	if err != nil && !errors.Is(err, io.EOF) {
		return errResponse(req.ID, "BACKUP_ERROR", err.Error())
	}
	truncated := len(dirEntries) > maxBrowseEntries
	if truncated {
		dirEntries = dirEntries[:maxBrowseEntries]
	}

	entries := make([]backupEntry, 0, len(dirEntries))
	for _, de := range dirEntries {
		info, infoErr := de.Info()
		if infoErr != nil {
			continue
		}
		isLink := de.Type()&os.ModeSymlink != 0
		entries = append(entries, backupEntry{
			Name:      de.Name(),
			IsDir:     !isLink && de.IsDir(),
			IsSymlink: isLink,
			SizeBytes: info.Size(),
			ModTime:   info.ModTime().UTC().Format(time.RFC3339),
		})
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Name < entries[j].Name })

	return okResponse(req.ID, map[string]any{
		"root":      selectedRoot,
		"relPath":   rel,
		"truncated": truncated,
		"entries":   entries,
	})
}

func (s *helperServer) handleKSMSet(req helperproto.Request) helperproto.Response {
	if len(bytes.TrimSpace(req.Params)) == 0 {
		return errResponse(req.ID, "INVALID_ARGUMENT", "ksm.set requires params")
	}
	var p helperproto.KSMParams
	if err := helperproto.DecodeStrict(bytes.NewReader(req.Params), &p); err != nil {
		return errResponse(req.ID, "INVALID_ARGUMENT", fmt.Sprintf("invalid ksm.set params: %v", err))
	}
	plan, err := ksm.BuildWritePlan(p.Run, p.PagesToScan, p.SleepMillisecs)
	if err != nil {
		return errResponse(req.ID, "INVALID_ARGUMENT", err.Error())
	}
	if _, err := ksm.ApplyKSM(s.ksmSysfsRoot, p.Run, p.PagesToScan, p.SleepMillisecs); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return errResponse(req.ID, "NOT_CONFIGURED", "kernel KSM sysfs interface unavailable on this host")
		}
		return errResponse(req.ID, "KSM_ERROR", err.Error())
	}
	return okResponse(req.ID, map[string]any{"applied": true, "plan": plan})
}

func applyEnabled() bool {
	return os.Getenv("SPARKVE_HELPER_ENABLE_APPLY") == "1"
}

func isTmpPath(p string) bool {
	clean := filepath.Clean(strings.TrimSpace(p))
	return clean == "/tmp" || strings.HasPrefix(clean, "/tmp/")
}

func validateStrictAbsPath(raw, field string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || strings.ContainsAny(trimmed, "\r\n\x00;") {
		return "", fmt.Errorf("%s is empty or contains forbidden characters", field)
	}
	if !filepath.IsAbs(trimmed) || strings.Contains(trimmed, "..") {
		return "", fmt.Errorf("%s must be an absolute path without traversal", field)
	}
	clean := filepath.Clean(trimmed)
	if clean == "/" {
		return "", fmt.Errorf("%s must reference a path below /", field)
	}
	if isTmpPath(clean) {
		return "", fmt.Errorf("/tmp paths are forbidden across PrivateTmp daemon boundary (%s)", field)
	}
	return clean, nil
}

func decodeStrictObject(raw json.RawMessage, method helperproto.Method, dst any) error {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return fmt.Errorf("%s requires a JSON object payload", method)
	}
	if len(trimmed) > maxStubParamBytes {
		return errors.New("params exceed validation limit")
	}
	if bytes.ContainsRune(trimmed, 0) || trimmed[0] != '{' {
		return errors.New("params must be a valid JSON object without NUL bytes")
	}
	if err := helperproto.DecodeStrict(bytes.NewReader(trimmed), dst); err != nil {
		return fmt.Errorf("invalid params for %s: %v", method, err)
	}
	return nil
}

type vmaExtractParams struct {
	BaseDir  string `json:"baseDir"`
	Filename string `json:"filename"`
}

func (s *helperServer) handleVMAExtract(req helperproto.Request) helperproto.Response {
	var p vmaExtractParams
	if err := decodeStrictObject(req.Params, req.Method, &p); err != nil {
		return errResponse(req.ID, "INVALID_ARGUMENT", err.Error())
	}
	cleanBase, err := validateStrictAbsPath(p.BaseDir, "baseDir")
	if err != nil {
		return errResponse(req.ID, "INVALID_ARGUMENT", err.Error())
	}
	filename := strings.TrimSpace(p.Filename)
	if !safeVMAFileRe.MatchString(filename) || strings.Contains(filename, "..") || strings.ContainsAny(filename, `/\`) {
		return errResponse(req.ID, "INVALID_ARGUMENT", "invalid VMA filename")
	}
	root, err := os.OpenRoot(cleanBase)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return errResponse(req.ID, "NOT_CONFIGURED", "VMA baseDir does not exist on this host")
		}
		return errResponse(req.ID, "VMA_ERROR", err.Error())
	}
	defer func() { _ = root.Close() }()

	infoStat, statErr := root.Lstat(filename)
	if statErr != nil {
		if errors.Is(statErr, os.ErrNotExist) {
			return errResponse(req.ID, "NOT_FOUND", "VMA archive not found")
		}
		return errResponse(req.ID, "VMA_ERROR", statErr.Error())
	}
	if infoStat.Mode()&os.ModeSymlink != 0 {
		return errResponse(req.ID, "FORBIDDEN", "symlinks are forbidden in VMA directory")
	}
	if !infoStat.Mode().IsRegular() {
		return errResponse(req.ID, "INVALID_ARGUMENT", "VMA target must be a regular file")
	}
	f, err := root.Open(filename)
	if err != nil {
		return errResponse(req.ID, "VMA_ERROR", err.Error())
	}
	defer func() { _ = f.Close() }()

	info, err := vma.InspectArchive(f)
	if err != nil {
		return errResponse(req.ID, "INVALID_VMA", err.Error())
	}
	return okResponse(req.ID, map[string]any{
		"baseDir":     cleanBase,
		"filename":    filename,
		"pureGo":      true,
		"header":      info.Header,
		"configNames": info.ConfigNames,
		"configText":  info.ConfigText,
		"devices":     info.Devices,
	})
}

type networkApplyParams struct {
	ConfigPath string `json:"configPath"`
	DryRun     bool   `json:"dryRun"`
}

func (s *helperServer) handleNetworkApply(ctx context.Context, req helperproto.Request) helperproto.Response {
	var p networkApplyParams
	if err := decodeStrictObject(req.Params, req.Method, &p); err != nil {
		return errResponse(req.ID, "INVALID_ARGUMENT", err.Error())
	}
	cleanConfig, err := validateStrictAbsPath(p.ConfigPath, "configPath")
	if err != nil {
		return errResponse(req.ID, "INVALID_ARGUMENT", err.Error())
	}
	if !p.DryRun && !applyEnabled() {
		return errResponse(req.ID, "APPLY_DISABLED", "SPARKVE_HELPER_ENABLE_APPLY=1 is required for live network.apply")
	}
	ifreloadBin, err := resolveFixedBinary("/usr/sbin/ifreload", "/sbin/ifreload")
	if err != nil {
		return errResponse(req.ID, "BINARY_MISSING", "ifreload binary is not installed on this host")
	}
	checkOut, checkErrOut, checkErr := runFixedCommand(ctx, 10*time.Second, nil, ifreloadBin, "-a", "-n")
	if checkErr != nil {
		return errResponse(req.ID, "NETWORK_CHECK_FAILED", firstNonEmpty(string(checkErrOut), firstNonEmpty(string(checkOut), "ifreload dry-run check failed")))
	}
	if p.DryRun {
		return okResponse(req.ID, map[string]any{
			"applied":    false,
			"dryRun":     true,
			"valid":      true,
			"configPath": cleanConfig,
			"output":     strings.TrimSpace(string(checkOut)),
		})
	}
	backupPath := filepath.Join(netapply.DefaultBackupDir, netapply.BackupFileName(cleanConfig))
	if err := verifyStrictRegularNonEmptyFile(backupPath); err != nil {
		return errResponse(req.ID, "BACKUP_MISSING", "non-empty network backup file is required before arming dead-man rollback")
	}
	rbArgs, err := netapply.BuildDeadManRollbackArgs(backupPath, netapply.DefaultDeadManTimeoutSec)
	if err != nil {
		return errResponse(req.ID, "INVALID_ARGUMENT", err.Error())
	}
	systemdRunBin, err := resolveFixedBinary("/usr/bin/systemd-run", "/bin/systemd-run")
	if err != nil {
		return errResponse(req.ID, "BINARY_MISSING", "systemd-run binary is required to arm dead-man rollback")
	}
	if _, rbErrOut, rbErr := runFixedCommand(ctx, 10*time.Second, nil, systemdRunBin, rbArgs[1:]...); rbErr != nil {
		return errResponse(req.ID, "ROLLBACK_ARM_FAILED", firstNonEmpty(string(rbErrOut), "failed to arm network dead-man rollback timer"))
	}
	if _, applyErrOut, applyErr := runFixedCommand(ctx, 30*time.Second, nil, ifreloadBin, "-a"); applyErr != nil {
		return errResponse(req.ID, "NETWORK_APPLY_FAILED", firstNonEmpty(string(applyErrOut), "ifreload -a failed; dead-man rollback timer remains armed"))
	}
	return okResponse(req.ID, map[string]any{
		"applied":       true,
		"dryRun":        false,
		"configPath":    cleanConfig,
		"rollbackArmed": true,
		"cancelArgs":    netapply.BuildDeadManRollbackCancelArgs(),
	})
}

type firewallApplyParams struct {
	RulesetPath string `json:"rulesetPath"`
	BackupPath  string `json:"backupPath,omitempty"`
	DryRun      bool   `json:"dryRun"`
}

func (s *helperServer) handleFirewallApply(ctx context.Context, req helperproto.Request) helperproto.Response {
	var p firewallApplyParams
	if err := decodeStrictObject(req.Params, req.Method, &p); err != nil {
		return errResponse(req.ID, "INVALID_ARGUMENT", err.Error())
	}
	cleanRuleset, err := validateStrictAbsPath(p.RulesetPath, "rulesetPath")
	if err != nil {
		return errResponse(req.ID, "INVALID_ARGUMENT", err.Error())
	}
	var cleanBackup string
	if strings.TrimSpace(p.BackupPath) != "" {
		cleanBackup, err = validateStrictAbsPath(p.BackupPath, "backupPath")
		if err != nil {
			return errResponse(req.ID, "INVALID_ARGUMENT", err.Error())
		}
	}
	if !p.DryRun && !applyEnabled() {
		return errResponse(req.ID, "APPLY_DISABLED", "SPARKVE_HELPER_ENABLE_APPLY=1 is required for live firewall.apply")
	}
	if !p.DryRun && cleanBackup == "" {
		return errResponse(req.ID, "INVALID_ARGUMENT", "backupPath is required for live firewall.apply")
	}
	if !p.DryRun {
		if !strings.HasPrefix(cleanBackup, "/var/backups/sparkve/") {
			return errResponse(req.ID, "FORBIDDEN", "firewall backupPath must reside under /var/backups/sparkve/")
		}
		if err := verifyStrictRegularNonEmptyFile(cleanBackup); err != nil {
			return errResponse(req.ID, "BACKUP_MISSING", "non-empty firewall backup file is required before arming dead-man rollback")
		}
	}
	nftBin, err := resolveFixedBinary("/usr/sbin/nft", "/sbin/nft")
	if err != nil {
		return errResponse(req.ID, "BINARY_MISSING", "nft binary is not installed on this host")
	}
	checkArgs, err := firewall.BuildCheckArgs(cleanRuleset)
	if err != nil {
		return errResponse(req.ID, "INVALID_ARGUMENT", err.Error())
	}
	if _, checkErrOut, checkErr := runFixedCommand(ctx, 10*time.Second, nil, nftBin, checkArgs[1:]...); checkErr != nil {
		return errResponse(req.ID, "FIREWALL_CHECK_FAILED", firstNonEmpty(string(checkErrOut), "nft syntax check failed"))
	}
	if p.DryRun {
		return okResponse(req.ID, map[string]any{
			"applied":     false,
			"dryRun":      true,
			"valid":       true,
			"rulesetPath": cleanRuleset,
		})
	}
	rbArgs, err := firewall.BuildDeadManRollbackArgs(cleanBackup, firewall.DefaultDeadManTimeoutSec)
	if err != nil {
		return errResponse(req.ID, "INVALID_ARGUMENT", err.Error())
	}
	systemdRunBin, err := resolveFixedBinary("/usr/bin/systemd-run", "/bin/systemd-run")
	if err != nil {
		return errResponse(req.ID, "BINARY_MISSING", "systemd-run binary is required to arm dead-man rollback")
	}
	if _, rbErrOut, rbErr := runFixedCommand(ctx, 10*time.Second, nil, systemdRunBin, rbArgs[1:]...); rbErr != nil {
		return errResponse(req.ID, "ROLLBACK_ARM_FAILED", firstNonEmpty(string(rbErrOut), "failed to arm firewall dead-man rollback timer"))
	}
	applyArgs, err := firewall.BuildApplyArgs(cleanRuleset)
	if err != nil {
		return errResponse(req.ID, "INVALID_ARGUMENT", err.Error())
	}
	if _, applyErrOut, applyErr := runFixedCommand(ctx, 15*time.Second, nil, nftBin, applyArgs[1:]...); applyErr != nil {
		return errResponse(req.ID, "FIREWALL_APPLY_FAILED", firstNonEmpty(string(applyErrOut), "nft apply failed; dead-man rollback timer remains armed"))
	}
	return okResponse(req.ID, map[string]any{
		"applied":       true,
		"dryRun":        false,
		"rulesetPath":   cleanRuleset,
		"rollbackArmed": true,
		"cancelArgs":    firewall.BuildDeadManRollbackCancelArgs(),
	})
}

type sdnApplyParams struct {
	Backend    string `json:"backend"`
	ConfigPath string `json:"configPath"`
	DryRun     bool   `json:"dryRun"`
}

var (
	allowedOVSSubcommands = map[string]bool{
		"show": true, "add-br": true, "del-br": true,
		"add-port": true, "del-port": true, "set": true,
		"list-br": true, "list-ports": true,
	}
	allowedLXCUsernsBins = map[string]bool{
		"/usr/bin/id": true, "/usr/bin/whoami": true, "/usr/bin/hostname": true,
		"/usr/bin/uname": true, "/usr/bin/ls": true, "/usr/bin/stat": true,
		"/usr/bin/true": true, "/usr/bin/test": true, "/usr/bin/cat": true,
		"/bin/ls": true, "/bin/uname": true, "/bin/hostname": true,
		"/bin/true": true, "/bin/cat": true,
	}
	disallowedMountOpts = map[string]bool{
		"suid": true, "dev": true, "exec": true,
		"remount": true, "loop": true, "rbind": true, "move": true,
	}
	allowedV2VURISchemes = []string{"vpx://", "esx://", "ssh://", "qemu+ssh://", "libvirt://"}
)

func verifyStrictRegularNonEmptyFile(cleanPath string) error {
	root, err := os.OpenRoot(filepath.Dir(cleanPath))
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	info, err := root.Lstat(filepath.Base(cleanPath))
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() || info.Size() == 0 {
		return errors.New("expected non-empty regular non-symlink file")
	}
	return nil
}

func validateNonRootIDMap(spec string) error {
	if !safeIDMapRe.MatchString(spec) {
		return errors.New("id map must match ns:host:count")
	}
	parts := strings.Split(spec, ":")
	nsStart, err1 := strconv.ParseUint(parts[0], 10, 32)
	hostStart, err2 := strconv.ParseUint(parts[1], 10, 32)
	count, err3 := strconv.ParseUint(parts[2], 10, 32)
	if err1 != nil || err2 != nil || err3 != nil || count == 0 {
		return errors.New("id map values must fit uint32 with count > 0")
	}
	if hostStart == 0 {
		return errors.New("mapping host UID/GID 0 in lxc.usernsexec is forbidden")
	}
	if nsStart+count > (1<<32) || hostStart+count > (1<<32) {
		return errors.New("id map range overflows uint32")
	}
	return nil
}

func openStrictRegularFile(cleanPath string, maxBytes int64) ([]byte, os.FileInfo, error) {
	dir := filepath.Dir(cleanPath)
	base := filepath.Base(cleanPath)
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = root.Close() }()
	info, err := root.Lstat(base)
	if err != nil {
		return nil, nil, err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return nil, nil, errors.New("symlinks are forbidden")
	}
	if !info.Mode().IsRegular() {
		return nil, nil, errors.New("target must be a regular file")
	}
	if info.Size() > maxBytes {
		return nil, nil, fmt.Errorf("file exceeds %d byte limit", maxBytes)
	}
	f, err := root.Open(base)
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = f.Close() }()
	data, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
	if err != nil {
		return nil, nil, err
	}
	if int64(len(data)) > maxBytes {
		return nil, nil, fmt.Errorf("file exceeds %d byte limit", maxBytes)
	}
	return data, info, nil
}

func verifyStrictDir(cleanPath string) error {
	root, err := os.OpenRoot(cleanPath)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	info, err := root.Stat(".")
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return errors.New("path is not a directory")
	}
	return nil
}

func parseOVSConfigCommands(data []byte) ([][]string, error) {
	var cmds [][]string
	for idx, rawLine := range strings.Split(string(data), "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.ContainsAny(line, ";|&$`<>\"'\x00\r") {
			return nil, fmt.Errorf("forbidden shell character on line %d", idx+1)
		}
		tokens := strings.Fields(line)
		if len(tokens) == 0 || len(tokens) > 24 {
			return nil, fmt.Errorf("invalid token count on line %d", idx+1)
		}
		subIdx := 0
		for subIdx < len(tokens) && (tokens[subIdx] == "--may-exist" || tokens[subIdx] == "--if-exists") {
			subIdx++
		}
		if subIdx >= len(tokens) || !allowedOVSSubcommands[tokens[subIdx]] {
			return nil, fmt.Errorf("disallowed ovs-vsctl subcommand on line %d", idx+1)
		}
		cmds = append(cmds, tokens)
	}
	if len(cmds) == 0 {
		return nil, errors.New("OVS config contains no commands")
	}
	return cmds, nil
}

func validateWireGuardConfig(data []byte, info os.FileInfo) error {
	if info.Mode().Perm()&0o077 != 0 {
		return errors.New("wireguard config must not be group- or world-accessible (chmod 0600)")
	}
	hasInterface := false
	for idx, rawLine := range strings.Split(string(data), "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if line == "[Interface]" {
			hasInterface = true
			continue
		}
		if line == "[Peer]" {
			continue
		}
		key, _, ok := strings.Cut(line, "=")
		if !ok {
			return fmt.Errorf("malformed wireguard directive on line %d", idx+1)
		}
		lk := strings.ToLower(strings.TrimSpace(key))
		switch lk {
		case "preup", "postup", "predown", "postdown":
			return fmt.Errorf("shell hook directive %q is forbidden on line %d", strings.TrimSpace(key), idx+1)
		}
	}
	if !hasInterface {
		return errors.New("wireguard config missing [Interface] section")
	}
	return nil
}

func (s *helperServer) handleSDNApply(ctx context.Context, req helperproto.Request) helperproto.Response {
	var p sdnApplyParams
	if err := decodeStrictObject(req.Params, req.Method, &p); err != nil {
		return errResponse(req.ID, "INVALID_ARGUMENT", err.Error())
	}
	cleanConfig, err := validateStrictAbsPath(p.ConfigPath, "configPath")
	if err != nil {
		return errResponse(req.ID, "INVALID_ARGUMENT", err.Error())
	}
	backend := strings.ToLower(strings.TrimSpace(p.Backend))
	var bins []string
	switch backend {
	case "ovs":
		bins = []string{"/usr/bin/ovs-vsctl", "/sbin/ovs-vsctl"}
	case "frr":
		bins = []string{"/usr/bin/vtysh"}
	case "wireguard":
		bins = []string{"/usr/bin/wg"}
	case "dnsmasq":
		bins = []string{"/usr/sbin/dnsmasq", "/sbin/dnsmasq"}
	default:
		return errResponse(req.ID, "INVALID_ARGUMENT", "unsupported SDN backend (allowed: ovs, frr, wireguard, dnsmasq)")
	}
	if !p.DryRun && !applyEnabled() {
		return errResponse(req.ID, "APPLY_DISABLED", "SPARKVE_HELPER_ENABLE_APPLY=1 is required for live sdn.apply")
	}
	bin, err := resolveFixedBinary(bins...)
	if err != nil {
		return errResponse(req.ID, "BINARY_MISSING", fmt.Sprintf("required SDN binary missing for backend %s", backend))
	}
	data, info, err := openStrictRegularFile(cleanConfig, 256*1024)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return errResponse(req.ID, "NOT_FOUND", "SDN configPath not found")
		}
		return errResponse(req.ID, "INVALID_ARGUMENT", fmt.Sprintf("invalid SDN configPath: %v", err))
	}

	switch backend {
	case "ovs":
		cmds, parseErr := parseOVSConfigCommands(data)
		if parseErr != nil {
			return errResponse(req.ID, "SDN_CHECK_FAILED", parseErr.Error())
		}
		if p.DryRun {
			verOut, errOut, verErr := runFixedCommand(ctx, 5*time.Second, nil, bin, "--version")
			if verErr != nil {
				return errResponse(req.ID, "SDN_CHECK_FAILED", firstNonEmpty(string(errOut), "ovs-vsctl --version failed"))
			}
			return okResponse(req.ID, map[string]any{
				"applied": false, "dryRun": true, "valid": true, "backend": backend,
				"configPath": cleanConfig, "commandCount": len(cmds),
				"output": strings.TrimSpace(string(verOut)),
			})
		}
		var out strings.Builder
		for _, argv := range cmds {
			stdout, stderr, runErr := runFixedCommand(ctx, 10*time.Second, nil, bin, argv...)
			if runErr != nil {
				return errResponse(req.ID, "SDN_APPLY_FAILED", firstNonEmpty(string(stderr), fmt.Sprintf("ovs-vsctl %s failed", argv[0])))
			}
			if s := strings.TrimSpace(string(stdout)); s != "" {
				out.WriteString(s + "\n")
			}
		}
		return okResponse(req.ID, map[string]any{
			"applied": true, "dryRun": false, "backend": backend,
			"configPath": cleanConfig, "commandCount": len(cmds),
			"output": strings.TrimSpace(out.String()),
		})
	case "frr":
		checkOut, checkErrOut, checkErr := runFixedCommand(ctx, 10*time.Second, nil, bin, "-C", "-f", cleanConfig)
		if checkErr != nil {
			return errResponse(req.ID, "SDN_CHECK_FAILED", firstNonEmpty(string(checkErrOut), firstNonEmpty(string(checkOut), "vtysh syntax check failed")))
		}
		if p.DryRun {
			return okResponse(req.ID, map[string]any{
				"applied": false, "dryRun": true, "valid": true, "backend": backend,
				"configPath": cleanConfig, "output": strings.TrimSpace(string(checkOut)),
			})
		}
		stdout, stderr, runErr := runFixedCommand(ctx, 15*time.Second, nil, bin, "-f", cleanConfig)
		if runErr != nil {
			return errResponse(req.ID, "SDN_APPLY_FAILED", firstNonEmpty(string(stderr), "vtysh apply failed"))
		}
		return okResponse(req.ID, map[string]any{
			"applied": true, "dryRun": false, "backend": backend,
			"configPath": cleanConfig, "output": strings.TrimSpace(string(stdout)),
		})
	case "wireguard":
		if vErr := validateWireGuardConfig(data, info); vErr != nil {
			return errResponse(req.ID, "SDN_CHECK_FAILED", vErr.Error())
		}
		iface := strings.TrimSuffix(filepath.Base(cleanConfig), ".conf")
		if !safeLXCNameRe.MatchString(iface) || len(iface) > 15 {
			return errResponse(req.ID, "INVALID_ARGUMENT", "wireguard interface name (derived from filename) must be 1..15 safe chars")
		}
		if p.DryRun {
			return okResponse(req.ID, map[string]any{
				"applied": false, "dryRun": true, "valid": true, "backend": backend,
				"interface": iface, "configPath": cleanConfig,
			})
		}
		stdout, stderr, runErr := runFixedCommand(ctx, 10*time.Second, nil, bin, "syncconf", iface, cleanConfig)
		if runErr != nil {
			return errResponse(req.ID, "SDN_APPLY_FAILED", firstNonEmpty(string(stderr), "wg syncconf failed"))
		}
		return okResponse(req.ID, map[string]any{
			"applied": true, "dryRun": false, "backend": backend,
			"interface": iface, "configPath": cleanConfig, "output": strings.TrimSpace(string(stdout)),
		})
	case "dnsmasq":
		checkOut, checkErrOut, checkErr := runFixedCommand(ctx, 10*time.Second, nil, bin, "--test", "-C", cleanConfig)
		if checkErr != nil {
			return errResponse(req.ID, "SDN_CHECK_FAILED", firstNonEmpty(string(checkErrOut), firstNonEmpty(string(checkOut), "dnsmasq syntax check failed")))
		}
		if p.DryRun {
			return okResponse(req.ID, map[string]any{
				"applied": false, "dryRun": true, "valid": true, "backend": backend,
				"configPath": cleanConfig, "output": firstNonEmpty(string(checkErrOut), string(checkOut)),
			})
		}
		systemctlBin, scErr := resolveFixedBinary("/usr/bin/systemctl", "/bin/systemctl")
		if scErr != nil {
			return errResponse(req.ID, "BINARY_MISSING", "systemctl binary required to reload dnsmasq")
		}
		_, stderr, runErr := runFixedCommand(ctx, 15*time.Second, nil, systemctlBin, "reload-or-restart", "dnsmasq.service")
		if runErr != nil {
			return errResponse(req.ID, "SDN_APPLY_FAILED", firstNonEmpty(string(stderr), "dnsmasq reload failed"))
		}
		return okResponse(req.ID, map[string]any{
			"applied": true, "dryRun": false, "backend": backend,
			"configPath": cleanConfig, "reloaded": true,
		})
	default:
		return errResponse(req.ID, "INVALID_ARGUMENT", "unsupported SDN backend")
	}
}

type lxcExecParams struct {
	Action     string `json:"action"`
	Name       string `json:"name"`
	ConfigPath string `json:"configPath,omitempty"`
}

func (s *helperServer) handleLXCExec(ctx context.Context, req helperproto.Request) helperproto.Response {
	var p lxcExecParams
	if err := decodeStrictObject(req.Params, req.Method, &p); err != nil {
		return errResponse(req.ID, "INVALID_ARGUMENT", err.Error())
	}
	name := strings.TrimSpace(p.Name)
	if !safeLXCNameRe.MatchString(name) || strings.Contains(name, "..") {
		return errResponse(req.ID, "INVALID_ARGUMENT", "invalid LXC container name")
	}
	var cleanCfg string
	if strings.TrimSpace(p.ConfigPath) != "" {
		var err error
		cleanCfg, err = validateStrictAbsPath(p.ConfigPath, "configPath")
		if err != nil {
			return errResponse(req.ID, "INVALID_ARGUMENT", err.Error())
		}
		if _, _, fileErr := openStrictRegularFile(cleanCfg, 256*1024); fileErr != nil {
			return errResponse(req.ID, "INVALID_ARGUMENT", fmt.Sprintf("invalid LXC configPath: %v", fileErr))
		}
	}
	action := strings.ToLower(strings.TrimSpace(p.Action))
	var bins []string
	var extraArgs []string
	readOnly := false
	switch action {
	case "start":
		bins = []string{"/usr/bin/lxc-start"}
		extraArgs = []string{"--daemon"}
	case "stop":
		bins = []string{"/usr/bin/lxc-stop"}
		extraArgs = []string{"--timeout", "15"}
	case "freeze":
		bins = []string{"/usr/bin/lxc-freeze"}
	case "unfreeze":
		bins = []string{"/usr/bin/lxc-unfreeze"}
	case "snapshot":
		bins = []string{"/usr/bin/lxc-snapshot"}
	case "info":
		bins = []string{"/usr/bin/lxc-info"}
		readOnly = true
	default:
		return errResponse(req.ID, "INVALID_ARGUMENT", "unsupported lxc action (allowed: start, stop, freeze, unfreeze, snapshot, info)")
	}
	if !readOnly && !applyEnabled() {
		return errResponse(req.ID, "APPLY_DISABLED", "SPARKVE_HELPER_ENABLE_APPLY=1 is required for lxc.exec")
	}
	bin, err := resolveFixedBinary(bins...)
	if err != nil {
		return errResponse(req.ID, "BINARY_MISSING", "required LXC binary is not installed on this host")
	}
	args := []string{"--name", name}
	if cleanCfg != "" {
		args = append(args, "-f", cleanCfg)
	}
	args = append(args, extraArgs...)
	stdout, stderr, runErr := runFixedCommand(ctx, 30*time.Second, nil, bin, args...)
	if runErr != nil {
		return errResponse(req.ID, "LXC_ERROR", firstNonEmpty(string(stderr), firstNonEmpty(string(stdout), fmt.Sprintf("lxc-%s failed", action))))
	}
	return okResponse(req.ID, map[string]any{
		"action": action, "name": name, "executed": true,
		"output": strings.TrimSpace(string(stdout)),
	})
}

type lxcUsernsExecParams struct {
	Name    string   `json:"name"`
	UIDMap  string   `json:"uidMap"`
	GIDMap  string   `json:"gidMap"`
	Command string   `json:"command"`
	Args    []string `json:"args,omitempty"`
}

func (s *helperServer) handleLXCUsernsExec(ctx context.Context, req helperproto.Request) helperproto.Response {
	var p lxcUsernsExecParams
	if err := decodeStrictObject(req.Params, req.Method, &p); err != nil {
		return errResponse(req.ID, "INVALID_ARGUMENT", err.Error())
	}
	name := strings.TrimSpace(p.Name)
	if !safeLXCNameRe.MatchString(name) || strings.Contains(name, "..") {
		return errResponse(req.ID, "INVALID_ARGUMENT", "invalid LXC container name")
	}
	uidMap := strings.TrimSpace(p.UIDMap)
	gidMap := strings.TrimSpace(p.GIDMap)
	if err := validateNonRootIDMap(uidMap); err != nil {
		if strings.Contains(err.Error(), "forbidden") {
			return errResponse(req.ID, "FORBIDDEN", err.Error())
		}
		return errResponse(req.ID, "INVALID_ARGUMENT", "invalid uidMap: "+err.Error())
	}
	if err := validateNonRootIDMap(gidMap); err != nil {
		if strings.Contains(err.Error(), "forbidden") {
			return errResponse(req.ID, "FORBIDDEN", err.Error())
		}
		return errResponse(req.ID, "INVALID_ARGUMENT", "invalid gidMap: "+err.Error())
	}
	cleanCmd, err := validateStrictAbsPath(p.Command, "command")
	if err != nil {
		return errResponse(req.ID, "INVALID_ARGUMENT", err.Error())
	}
	if !allowedLXCUsernsBins[cleanCmd] {
		return errResponse(req.ID, "FORBIDDEN", "binary is not in the lxc.usernsexec allowlist")
	}
	if len(p.Args) > 16 {
		return errResponse(req.ID, "INVALID_ARGUMENT", "too many args (max 16)")
	}
	for _, a := range p.Args {
		if strings.ContainsRune(a, 0) || strings.ContainsAny(a, "\r\n") {
			return errResponse(req.ID, "INVALID_ARGUMENT", "args contain forbidden control characters")
		}
	}
	if !applyEnabled() {
		return errResponse(req.ID, "APPLY_DISABLED", "SPARKVE_HELPER_ENABLE_APPLY=1 is required for lxc.usernsexec")
	}
	bin, err := resolveFixedBinary("/usr/bin/lxc-usernsexec")
	if err != nil {
		return errResponse(req.ID, "BINARY_MISSING", "lxc-usernsexec binary is not installed on this host")
	}
	if info, lErr := os.Lstat(cleanCmd); lErr != nil || info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		return errResponse(req.ID, "FORBIDDEN", "target command must be a regular non-symlink executable")
	}
	if _, err := resolveFixedBinary(cleanCmd); err != nil {
		return errResponse(req.ID, "BINARY_MISSING", fmt.Sprintf("target command %q is missing or not executable", cleanCmd))
	}
	argv := make([]string, 0, 6+len(p.Args))
	argv = append(argv, "-m", "u:"+uidMap, "-m", "g:"+gidMap, "--", cleanCmd)
	argv = append(argv, p.Args...)
	stdout, stderr, runErr := runFixedCommand(ctx, 15*time.Second, nil, bin, argv...)
	if runErr != nil {
		return errResponse(req.ID, "LXC_USERNS_ERROR", firstNonEmpty(string(stderr), firstNonEmpty(string(stdout), "lxc-usernsexec failed")))
	}
	return okResponse(req.ID, map[string]any{
		"executed": true, "name": name, "command": cleanCmd,
		"uidMap": uidMap, "gidMap": gidMap,
		"output": strings.TrimSpace(string(stdout)),
	})
}

type virtV2VParams struct {
	OVAPath    string `json:"ovaPath,omitempty"`
	SourceURI  string `json:"sourceUri,omitempty"`
	VMName     string `json:"vmName,omitempty"`
	OutStorage string `json:"outStorage,omitempty"`
	Format     string `json:"format,omitempty"`
	DryRun     bool   `json:"dryRun,omitempty"`
}

func isAllowedV2VURI(uri string) bool {
	if strings.HasPrefix(uri, "-") || strings.ContainsAny(uri, " \t\r\n\x00;") || isTmpPath(uri) || strings.Contains(uri, "/tmp/") {
		return false
	}
	lower := strings.ToLower(uri)
	for _, scheme := range allowedV2VURISchemes {
		if strings.HasPrefix(lower, scheme) {
			return true
		}
	}
	return false
}

func (s *helperServer) handleVirtV2VRun(ctx context.Context, req helperproto.Request) helperproto.Response {
	var p virtV2VParams
	if err := decodeStrictObject(req.Params, req.Method, &p); err != nil {
		return errResponse(req.ID, "INVALID_ARGUMENT", err.Error())
	}
	rawOVA := strings.TrimSpace(p.OVAPath)
	rawURI := strings.TrimSpace(p.SourceURI)
	if rawOVA == "" && rawURI == "" {
		return errResponse(req.ID, "INVALID_ARGUMENT", "ovaPath or sourceUri is required")
	}
	var cleanOVA string
	if rawOVA != "" {
		var err error
		cleanOVA, err = validateStrictAbsPath(rawOVA, "ovaPath")
		if err != nil {
			return errResponse(req.ID, "INVALID_ARGUMENT", err.Error())
		}
	}
	var cleanOut string
	if strings.TrimSpace(p.OutStorage) != "" {
		var err error
		cleanOut, err = validateStrictAbsPath(p.OutStorage, "outStorage")
		if err != nil {
			return errResponse(req.ID, "INVALID_ARGUMENT", err.Error())
		}
	}
	if rawURI != "" && !isAllowedV2VURI(rawURI) {
		return errResponse(req.ID, "INVALID_ARGUMENT", "invalid or forbidden sourceUri (allowed schemes: vpx, esx, ssh, qemu+ssh, libvirt)")
	}
	vmName := strings.TrimSpace(p.VMName)
	if vmName != "" && (!safeLXCNameRe.MatchString(vmName) || strings.Contains(vmName, "..")) {
		return errResponse(req.ID, "INVALID_ARGUMENT", "invalid vmName")
	}
	if rawURI != "" && vmName == "" {
		return errResponse(req.ID, "INVALID_ARGUMENT", "vmName is required when sourceUri is specified")
	}
	fmtName := strings.ToLower(strings.TrimSpace(p.Format))
	if fmtName == "" {
		fmtName = "qcow2"
	} else if fmtName != "qcow2" && fmtName != "raw" {
		return errResponse(req.ID, "INVALID_ARGUMENT", "format must be qcow2 or raw")
	}
	if !p.DryRun && !applyEnabled() {
		return errResponse(req.ID, "APPLY_DISABLED", "SPARKVE_HELPER_ENABLE_APPLY=1 is required for live virtv2v.run")
	}
	if !p.DryRun && cleanOut == "" {
		return errResponse(req.ID, "INVALID_ARGUMENT", "outStorage is required for live virtv2v.run")
	}
	v2vBin, err := resolveFixedBinary("/usr/bin/virt-v2v")
	if err != nil {
		return errResponse(req.ID, "BINARY_MISSING", "virt-v2v binary is not installed on this host")
	}
	var argv []string
	if cleanOVA != "" {
		root, rootErr := os.OpenRoot(filepath.Dir(cleanOVA))
		if rootErr != nil {
			return errResponse(req.ID, "NOT_FOUND", "ovaPath directory unavailable")
		}
		stat, statErr := root.Lstat(filepath.Base(cleanOVA))
		_ = root.Close()
		if statErr != nil {
			return errResponse(req.ID, "NOT_FOUND", "ovaPath archive not found")
		}
		if stat.Mode()&os.ModeSymlink != 0 || !stat.Mode().IsRegular() {
			return errResponse(req.ID, "FORBIDDEN", "ovaPath must be a regular non-symlink file")
		}
		argv = []string{"-i", "ova", cleanOVA}
	} else {
		argv = []string{"-i", "libvirt", "-ic", rawURI, vmName}
	}
	timeout := 30 * time.Second
	if p.DryRun {
		argv = append(argv, "--print-source")
	} else {
		if err := verifyStrictDir(cleanOut); err != nil {
			return errResponse(req.ID, "INVALID_ARGUMENT", fmt.Sprintf("invalid outStorage directory: %v", err))
		}
		argv = append(argv, "-o", "local", "-os", cleanOut, "-of", fmtName)
		timeout = 10 * time.Minute
	}
	stdout, stderr, runErr := runFixedCommand(ctx, timeout, nil, v2vBin, argv...)
	if runErr != nil {
		return errResponse(req.ID, "VIRTV2V_FAILED", firstNonEmpty(string(stderr), firstNonEmpty(string(stdout), "virt-v2v failed")))
	}
	return okResponse(req.ID, map[string]any{
		"converted": !p.DryRun, "dryRun": p.DryRun, "format": fmtName,
		"output": strings.TrimSpace(string(stdout)),
	})
}

type storageMountParams struct {
	Kind    string   `json:"kind"`
	Source  string   `json:"source"`
	Target  string   `json:"target"`
	Options []string `json:"options,omitempty"`
	DryRun  bool     `json:"dryRun"`
}

func isAllowedMountTarget(cleanTarget string) bool {
	for _, prefix := range []string{"/mnt/", "/sparkve-zfs/", "/var/lib/sparkve/"} {
		if strings.HasPrefix(cleanTarget, prefix) {
			return true
		}
	}
	return false
}

func (s *helperServer) handleStorageMount(ctx context.Context, req helperproto.Request) helperproto.Response {
	var p storageMountParams
	if err := decodeStrictObject(req.Params, req.Method, &p); err != nil {
		return errResponse(req.ID, "INVALID_ARGUMENT", err.Error())
	}
	kind := strings.ToLower(strings.TrimSpace(p.Kind))
	switch kind {
	case "nfs", "cifs", "iscsi", "nvme", "bind":
	default:
		return errResponse(req.ID, "INVALID_ARGUMENT", "unsupported mount kind (allowed: nfs, cifs, iscsi, nvme, bind)")
	}
	src := strings.TrimSpace(p.Source)
	if src == "" || strings.HasPrefix(src, "-") || strings.ContainsAny(src, "\r\n\x00;") || strings.Contains(src, "..") || isTmpPath(src) {
		return errResponse(req.ID, "INVALID_ARGUMENT", "invalid mount source")
	}
	if kind == "bind" {
		cleanSrc := filepath.Clean(src)
		if !isAllowedMountTarget(cleanSrc) && !strings.HasPrefix(cleanSrc, "/var/lib/lxc/") {
			return errResponse(req.ID, "FORBIDDEN", "bind mount source must reside under /mnt/, /sparkve-zfs/, /var/lib/sparkve/, or /var/lib/lxc/")
		}
		src = cleanSrc
	}
	cleanTarget, err := validateStrictAbsPath(p.Target, "target")
	if err != nil {
		return errResponse(req.ID, "INVALID_ARGUMENT", err.Error())
	}
	if !isAllowedMountTarget(cleanTarget) {
		return errResponse(req.ID, "FORBIDDEN", "mount target must reside under /mnt/, /sparkve-zfs/, or /var/lib/sparkve/")
	}
	if len(p.Options) > 16 {
		return errResponse(req.ID, "INVALID_ARGUMENT", "too many mount options (max 16)")
	}
	opts := make([]string, 0, len(p.Options)+3)
	for _, rawOpt := range p.Options {
		for _, tok := range strings.Split(rawOpt, ",") {
			opt := strings.TrimSpace(tok)
			if opt == "" || !safeMountOptTokenRe.MatchString(opt) {
				return errResponse(req.ID, "INVALID_ARGUMENT", fmt.Sprintf("invalid mount option %q", opt))
			}
			lo := strings.ToLower(opt)
			key := lo
			if eq := strings.IndexByte(lo, '='); eq >= 0 {
				key = lo[:eq]
			}
			if disallowedMountOpts[lo] || disallowedMountOpts[key] {
				return errResponse(req.ID, "FORBIDDEN", fmt.Sprintf("unsafe mount option %q forbidden", opt))
			}
			if lo == "nosuid" || lo == "nodev" {
				continue
			}
			opts = append(opts, opt)
		}
	}
	// Always append nosuid,nodev last so earlier tokens cannot override them.
	opts = append(opts, "nosuid", "nodev")
	if !p.DryRun && !applyEnabled() {
		return errResponse(req.ID, "APPLY_DISABLED", "SPARKVE_HELPER_ENABLE_APPLY=1 is required for live storage.mount")
	}
	if kind == "bind" {
		if resolved, rErr := filepath.EvalSymlinks(src); rErr == nil {
			if !isAllowedMountTarget(resolved) && !strings.HasPrefix(resolved, "/var/lib/lxc/") {
				return errResponse(req.ID, "FORBIDDEN", "resolved bind mount source escapes allowed roots")
			}
			src = resolved
		} else if !p.DryRun {
			return errResponse(req.ID, "INVALID_ARGUMENT", "bind mount source could not be resolved")
		}
	}
	if resolvedTarget, rErr := filepath.EvalSymlinks(cleanTarget); rErr == nil {
		if !isAllowedMountTarget(resolvedTarget) {
			return errResponse(req.ID, "FORBIDDEN", "resolved mount target escapes allowed roots")
		}
		cleanTarget = resolvedTarget
	} else if !p.DryRun {
		return errResponse(req.ID, "INVALID_ARGUMENT", "mount target could not be resolved")
	}
	mountBin, err := resolveFixedBinary("/usr/bin/mount", "/bin/mount")
	if err != nil {
		return errResponse(req.ID, "BINARY_MISSING", "mount binary is not installed on this host")
	}
	if err := verifyStrictDir(cleanTarget); err != nil {
		return errResponse(req.ID, "INVALID_ARGUMENT", fmt.Sprintf("invalid mount target directory: %v", err))
	}
	argv := make([]string, 0, 8)
	if p.DryRun {
		argv = append(argv, "--fake", "--verbose")
	}
	switch kind {
	case "bind":
		argv = append(argv, "--bind", "-o", strings.Join(opts, ","))
	case "nfs":
		argv = append(argv, "-t", "nfs", "-o", strings.Join(opts, ","))
	case "cifs":
		argv = append(argv, "-t", "cifs", "-o", strings.Join(opts, ","))
	case "iscsi", "nvme":
		argv = append(argv, "-t", "auto", "-o", strings.Join(opts, ","))
	}
	argv = append(argv, "--", src, cleanTarget)
	stdout, stderr, runErr := runFixedCommand(ctx, 20*time.Second, nil, mountBin, argv...)
	if runErr != nil {
		return errResponse(req.ID, "MOUNT_FAILED", firstNonEmpty(string(stderr), firstNonEmpty(string(stdout), "mount failed")))
	}
	return okResponse(req.ID, map[string]any{
		"mounted": !p.DryRun, "dryRun": p.DryRun, "valid": true,
		"kind": kind, "source": src, "target": cleanTarget,
		"output": strings.TrimSpace(firstNonEmpty(string(stdout), string(stderr))),
	})
}

type aptApplyParams struct {
	Action   string   `json:"action"`
	Packages []string `json:"packages,omitempty"`
	DryRun   bool     `json:"dryRun"`
}

func (s *helperServer) handleAPTApply(ctx context.Context, req helperproto.Request) helperproto.Response {
	var p aptApplyParams
	if err := decodeStrictObject(req.Params, req.Method, &p); err != nil {
		return errResponse(req.ID, "INVALID_ARGUMENT", err.Error())
	}
	action := strings.ToLower(strings.TrimSpace(p.Action))
	switch action {
	case "update", "upgrade":
		if len(p.Packages) > 0 {
			return errResponse(req.ID, "INVALID_ARGUMENT", fmt.Sprintf("apt %s does not accept package list", action))
		}
	case "install":
		if len(p.Packages) == 0 || len(p.Packages) > 64 {
			return errResponse(req.ID, "INVALID_ARGUMENT", "apt install requires 1..64 valid package names")
		}
		for _, pkg := range p.Packages {
			if !safeAPTPkgRe.MatchString(pkg) {
				return errResponse(req.ID, "INVALID_ARGUMENT", fmt.Sprintf("invalid Debian package specification %q", pkg))
			}
		}
	default:
		return errResponse(req.ID, "INVALID_ARGUMENT", "unsupported apt action (allowed: update, upgrade, install)")
	}
	if !p.DryRun && !applyEnabled() {
		return errResponse(req.ID, "APPLY_DISABLED", "SPARKVE_HELPER_ENABLE_APPLY=1 is required for live apt.apply")
	}
	aptBin, err := resolveFixedBinary("/usr/bin/apt-get")
	if err != nil {
		return errResponse(req.ID, "BINARY_MISSING", "apt-get binary is not installed on this host")
	}
	env := []string{"PATH=/usr/sbin:/usr/bin:/sbin:/bin", "LC_ALL=C", "DEBIAN_FRONTEND=noninteractive"}
	var argv []string
	timeout := 120 * time.Second
	switch action {
	case "update":
		if p.DryRun {
			cacheBin, cErr := resolveFixedBinary("/usr/bin/apt-cache")
			if cErr != nil {
				return errResponse(req.ID, "BINARY_MISSING", "apt-cache binary is not installed on this host")
			}
			stdout, stderr, runErr := runFixedCommand(ctx, 15*time.Second, env, cacheBin, "stats")
			if runErr != nil {
				return errResponse(req.ID, "APT_FAILED", firstNonEmpty(string(stderr), "apt-cache stats failed"))
			}
			return okResponse(req.ID, map[string]any{
				"applied": false, "dryRun": true, "valid": true, "action": action,
				"output": strings.TrimSpace(string(stdout)),
			})
		}
		argv = []string{"-q", "update"}
	case "upgrade":
		if p.DryRun {
			argv = []string{"-s", "-o", "Debug::NoLocking=true", "upgrade"}
			timeout = 30 * time.Second
		} else {
			argv = []string{"-y", "-o", "Dpkg::Options::=--force-confdef", "-o", "Dpkg::Options::=--force-confold", "upgrade"}
			timeout = 5 * time.Minute
		}
	case "install":
		if p.DryRun {
			argv = append([]string{"-s", "-o", "Debug::NoLocking=true", "--no-install-recommends", "install", "--"}, p.Packages...)
			timeout = 30 * time.Second
		} else {
			argv = append([]string{"-y", "--no-install-recommends", "install", "--"}, p.Packages...)
			timeout = 5 * time.Minute
		}
	}
	stdout, stderr, runErr := runFixedCommand(ctx, timeout, env, aptBin, argv...)
	if runErr != nil {
		return errResponse(req.ID, "APT_FAILED", firstNonEmpty(string(stderr), firstNonEmpty(string(stdout), fmt.Sprintf("apt-get %s failed", action))))
	}
	return okResponse(req.ID, map[string]any{
		"applied": !p.DryRun, "dryRun": p.DryRun, "valid": true, "action": action,
		"output": strings.TrimSpace(string(stdout)),
	})
}

func firstNonEmpty(a, fallback string) string {
	s := strings.TrimSpace(a)
	if s != "" {
		return s
	}
	return fallback
}
