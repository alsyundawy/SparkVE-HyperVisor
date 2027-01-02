// Package storage implements Proxmox-style storage pool classification, validation,
// retention policy bounds, and non-destructive probe contracts.
package storage

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// PoolClass classifies a storage backend by allocation model.
type PoolClass string

// Supported storage pool classes.
const (
	ClassFile   PoolClass = "File"
	ClassBlock  PoolClass = "Block"
	ClassHybrid PoolClass = "Hybrid"
)

// Canonical Proxmox-style content type identifiers.
const (
	ContentImages   = "images"
	ContentRootdir  = "rootdir"
	ContentISO      = "iso"
	ContentVZTmpl   = "vztmpl"
	ContentBackup   = "backup"
	ContentSnippets = "snippets"
)

// ProbeStatus reports the result of a read-only storage probe.
type ProbeStatus string

// Non-destructive probe status values.
const (
	ProbeVerified    ProbeStatus = "verified"
	ProbeUnavailable ProbeStatus = "unavailable"
	ProbeInvalid     ProbeStatus = "invalid"
)

const (
	minPoolTotalGB         = 64
	maxPruneCount          = 10000
	maxProtectedBackupsCap = 1000
)

var (
	validPoolID    = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{1,48}$`)
	validToken     = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,62}$`)
	validS3Bucket  = regexp.MustCompile(`^[a-z0-9][a-z0-9.-]{1,61}[a-z0-9]$`)
	validIQN       = regexp.MustCompile(`^(iqn\.[0-9]{4}-[0-9]{2}\.[a-zA-Z0-9.-]+(:[a-zA-Z0-9._-]+)?|eui\.[0-9a-fA-F]{16})$`)
	allContentList = []string{ContentImages, ContentRootdir, ContentISO, ContentVZTmpl, ContentBackup, ContentSnippets}
	allContentSet  = map[string]bool{
		ContentImages:   true,
		ContentRootdir:  true,
		ContentISO:      true,
		ContentVZTmpl:   true,
		ContentBackup:   true,
		ContentSnippets: true,
	}
)

// ErrInvalidPoolConfig indicates a storage pool configuration violated validation rules.
var ErrInvalidPoolConfig = errors.New("invalid storage pool configuration")

// BackendSpec describes capabilities and constraints of a supported storage backend.
type BackendSpec struct {
	Type                  string    `json:"type"`
	Class                 PoolClass `json:"class"`
	RequiresShared        bool      `json:"requiresShared"`
	ForbidsShared         bool      `json:"forbidsShared"`
	RequiresPath          bool      `json:"requiresPath"`
	RequiresEndpoint      bool      `json:"requiresEndpoint"`
	AllowedContentTypes   []string  `json:"allowedContentTypes"`
	SupportsSnapshots     bool      `json:"supportsSnapshots"`
	SupportsThinProvision bool      `json:"supportsThinProvision"`
	SupportsClones        bool      `json:"supportsClones"`
}

// PrunePolicy configures GFS retention bounds on a storage pool.
type PrunePolicy struct {
	KeepLast    int `json:"keepLast,omitempty"`
	KeepHourly  int `json:"keepHourly,omitempty"`
	KeepDaily   int `json:"keepDaily,omitempty"`
	KeepWeekly  int `json:"keepWeekly,omitempty"`
	KeepMonthly int `json:"keepMonthly,omitempty"`
	KeepYearly  int `json:"keepYearly,omitempty"`
}

// PoolConfig models a Proxmox-style storage pool definition.
type PoolConfig struct {
	Name                string      `json:"name"`
	Type                string      `json:"type"`
	Path                string      `json:"path,omitempty"`
	Endpoint            string      `json:"endpoint,omitempty"`
	PoolName            string      `json:"poolName,omitempty"`
	Bucket              string      `json:"bucket,omitempty"`
	Datastore           string      `json:"datastore,omitempty"`
	Monitors            string      `json:"monitors,omitempty"`
	SecretRef           string      `json:"secretRef,omitempty"`
	ContentTypes        []string    `json:"contentTypes"`
	NodeScope           []string    `json:"nodeScope,omitempty"`
	Shared              bool        `json:"shared"`
	Enabled             bool        `json:"enabled"`
	TotalGB             int         `json:"totalGb,omitempty"`
	PrunePolicy         PrunePolicy `json:"prunePolicy,omitempty"`
	MaxProtectedBackups int         `json:"maxProtectedBackups,omitempty"`
}

// ProbeResult describes a read-only, non-destructive storage probe outcome.
type ProbeResult struct {
	PoolName       string      `json:"poolName"`
	Backend        string      `json:"backend"`
	Class          PoolClass   `json:"class"`
	Status         ProbeStatus `json:"status"`
	NonDestructive bool        `json:"nonDestructive"`
	Writable       *bool       `json:"writable,omitempty"`
	AvailableGB    *int64      `json:"availableGb,omitempty"`
	TotalGB        *int64      `json:"totalGb,omitempty"`
	Message        string      `json:"message"`
	CheckedAt      time.Time   `json:"checkedAt"`
}

// Prober defines the read-only, non-destructive probe contract implemented by backend adapters.
// Implementations must never create, format, wipe, or delete storage artifacts.
type Prober interface {
	Probe(ctx context.Context, cfg PoolConfig) ProbeResult
}

func cloneStrings(in []string) []string {
	out := make([]string, len(in))
	copy(out, in)
	return out
}

var backendRegistry = map[string]BackendSpec{
	"Local": {
		Type:                "Local",
		Class:               ClassFile,
		ForbidsShared:       true,
		RequiresPath:        true,
		AllowedContentTypes: []string{ContentImages, ContentRootdir, ContentISO, ContentVZTmpl, ContentBackup, ContentSnippets},
	},
	"ZFS": {
		Type:                  "ZFS",
		Class:                 ClassHybrid,
		ForbidsShared:         true,
		AllowedContentTypes:   []string{ContentImages, ContentRootdir, ContentISO, ContentVZTmpl, ContentBackup, ContentSnippets},
		SupportsSnapshots:     true,
		SupportsThinProvision: true,
		SupportsClones:        true,
	},
	"Ceph-RBD": {
		Type:                  "Ceph-RBD",
		Class:                 ClassBlock,
		RequiresShared:        true,
		AllowedContentTypes:   []string{ContentImages, ContentRootdir},
		SupportsSnapshots:     true,
		SupportsThinProvision: true,
		SupportsClones:        true,
	},
	"NFS": {
		Type:                "NFS",
		Class:               ClassFile,
		RequiresShared:      true,
		AllowedContentTypes: []string{ContentImages, ContentRootdir, ContentISO, ContentVZTmpl, ContentBackup, ContentSnippets},
	},
	"iSCSI": {
		Type:                "iSCSI",
		Class:               ClassBlock,
		RequiresShared:      true,
		AllowedContentTypes: []string{ContentImages},
	},
	"CIFS/SMB": {
		Type:                "CIFS/SMB",
		Class:               ClassFile,
		RequiresShared:      true,
		AllowedContentTypes: []string{ContentImages, ContentRootdir, ContentISO, ContentVZTmpl, ContentBackup, ContentSnippets},
	},
	"Btrfs": {
		Type:                  "Btrfs",
		Class:                 ClassHybrid,
		ForbidsShared:         true,
		RequiresPath:          true,
		AllowedContentTypes:   []string{ContentImages, ContentRootdir, ContentISO, ContentVZTmpl, ContentBackup, ContentSnippets},
		SupportsSnapshots:     true,
		SupportsThinProvision: true,
		SupportsClones:        true,
	},
	"S3": {
		Type:                "S3",
		Class:               ClassFile,
		RequiresShared:      true,
		RequiresEndpoint:    true,
		AllowedContentTypes: []string{ContentBackup, ContentISO, ContentVZTmpl, ContentSnippets},
	},
	"PBS": {
		Type:                "PBS",
		Class:               ClassFile,
		RequiresShared:      true,
		RequiresEndpoint:    true,
		AllowedContentTypes: []string{ContentBackup},
	},
}

// LookupBackend returns the BackendSpec for a storage type, accepting CIFS and SMB aliases
// for CIFS/SMB.
func LookupBackend(backendType string) (BackendSpec, bool) {
	trimmed := strings.TrimSpace(backendType)
	if trimmed == "CIFS" || trimmed == "SMB" {
		trimmed = "CIFS/SMB"
	}
	spec, ok := backendRegistry[trimmed]
	if !ok {
		return BackendSpec{}, false
	}
	spec.AllowedContentTypes = cloneStrings(spec.AllowedContentTypes)
	return spec, true
}

// IsValidBackend reports whether backendType is supported.
func IsValidBackend(backendType string) bool {
	_, ok := LookupBackend(backendType)
	return ok
}

// SupportedBackends returns all supported storage backend specifications sorted by Type.
func SupportedBackends() []BackendSpec {
	out := make([]BackendSpec, 0, len(backendRegistry))
	for _, spec := range backendRegistry {
		spec.AllowedContentTypes = cloneStrings(spec.AllowedContentTypes)
		out = append(out, spec)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Type < out[j].Type
	})
	return out
}

// ContentAllowlist returns the canonical Proxmox-style storage content types.
func ContentAllowlist() []string {
	return cloneStrings(allContentList)
}

// NormalizeLegacyContent maps legacy display labels (e.g. "Disks", "ISOs", "Backups") to
// canonical content type identifiers for non-breaking probe enrichment.
func NormalizeLegacyContent(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	seen := make(map[string]bool)
	out := make([]string, 0)
	for _, part := range strings.Split(raw, ",") {
		tok := strings.ToLower(strings.TrimSpace(part))
		switch tok {
		case "disks", "disk", "images", "image", "vm":
			tok = ContentImages
		case "containers", "container", "rootdir", "lxc":
			tok = ContentRootdir
		case "isos", "iso":
			tok = ContentISO
		case "templates", "template", "vztmpl":
			tok = ContentVZTmpl
		case "backups", "backup":
			tok = ContentBackup
		case "snippets", "snippet":
			tok = ContentSnippets
		default:
			continue
		}
		if !seen[tok] {
			seen[tok] = true
			out = append(out, tok)
		}
	}
	return out
}

func hasUnsafeChars(s string) bool {
	return strings.Contains(s, "..") || strings.ContainsAny(s, "\r\n\x00")
}

func isValidSecretRef(ref string) bool {
	trimmed := strings.TrimSpace(ref)
	if trimmed == "" {
		return true
	}
	if strings.ContainsAny(trimmed, " \t\r\n\x00") {
		return false
	}
	switch {
	case strings.HasPrefix(trimmed, "env:"):
		return len(trimmed) > len("env:")
	case strings.HasPrefix(trimmed, "vault:"):
		return len(trimmed) > len("vault:")
	default:
		return false
	}
}

func isValidHost(host string) bool {
	if host == "" || hasUnsafeChars(host) || strings.ContainsAny(host, " \t/@?#") {
		return false
	}
	if _, err := netip.ParseAddr(host); err == nil {
		return true
	}
	return validToken.MatchString(host)
}

func isValidMonitors(monitors string) bool {
	for _, entry := range strings.Split(monitors, ",") {
		m := strings.TrimSpace(entry)
		if m == "" || hasUnsafeChars(m) || strings.ContainsAny(m, " \t/@?#") {
			return false
		}
		host := m
		if idx := strings.LastIndex(m, ":"); idx != -1 {
			if strings.HasPrefix(m, "[") && strings.Contains(m, "]:") {
				closeIdx := strings.Index(m, "]:")
				host = m[1:closeIdx]
				portStr := m[closeIdx+2:]
				port, err := strconv.Atoi(portStr)
				if err != nil || port < 1 || port > 65535 {
					return false
				}
			} else if strings.Count(m, ":") == 1 {
				host = m[:idx]
				portStr := m[idx+1:]
				port, err := strconv.Atoi(portStr)
				if err != nil || port < 1 || port > 65535 {
					return false
				}
			}
		}
		if !isValidHost(host) {
			return false
		}
	}
	return true
}

func validateHTTPSURL(ep, label string) error {
	if hasUnsafeChars(ep) || strings.ContainsAny(ep, " \t") {
		return fmt.Errorf("%w: invalid %s endpoint", ErrInvalidPoolConfig, label)
	}
	u, err := url.Parse(ep)
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return fmt.Errorf("%w: %s endpoint must use https://", ErrInvalidPoolConfig, label)
	}
	if u.User != nil {
		return fmt.Errorf("%w: embedded credentials forbidden in %s endpoint", ErrInvalidPoolConfig, label)
	}
	return nil
}

func validateBackendEndpoint(spec BackendSpec, ep string) error {
	if ep == "" {
		if spec.RequiresEndpoint {
			return fmt.Errorf("%w: %s requires endpoint", ErrInvalidPoolConfig, spec.Type)
		}
		return nil
	}
	if hasUnsafeChars(ep) || strings.ContainsAny(ep, " \t") {
		return fmt.Errorf("%w: unsafe characters in %s endpoint", ErrInvalidPoolConfig, spec.Type)
	}
	switch spec.Type {
	case "S3":
		return validateHTTPSURL(ep, "S3")
	case "PBS":
		return validateHTTPSURL(ep, "PBS")
	case "NFS":
		if strings.HasPrefix(ep, "nfs://") {
			u, err := url.Parse(ep)
			if err != nil || u.Host == "" || u.User != nil || !strings.HasPrefix(u.Path, "/") {
				return fmt.Errorf("%w: invalid nfs:// endpoint", ErrInvalidPoolConfig)
			}
			return nil
		}
		parts := strings.SplitN(ep, ":", 2)
		if len(parts) != 2 || !isValidHost(parts[0]) || !strings.HasPrefix(parts[1], "/") {
			return fmt.Errorf("%w: NFS endpoint must be host:/export or nfs://host/export", ErrInvalidPoolConfig)
		}
	case "CIFS/SMB":
		if strings.HasPrefix(ep, "smb://") || strings.HasPrefix(ep, "cifs://") {
			u, err := url.Parse(ep)
			if err != nil || u.Host == "" || u.User != nil || len(strings.Trim(u.Path, "/")) == 0 {
				return fmt.Errorf("%w: invalid smb/cifs endpoint", ErrInvalidPoolConfig)
			}
			return nil
		}
		if strings.HasPrefix(ep, "//") {
			trimmed := strings.TrimPrefix(ep, "//")
			parts := strings.SplitN(trimmed, "/", 2)
			if len(parts) != 2 || !isValidHost(parts[0]) || strings.TrimSpace(parts[1]) == "" {
				return fmt.Errorf("%w: CIFS/SMB endpoint must be //server/share or smb://server/share", ErrInvalidPoolConfig)
			}
			return nil
		}
		return fmt.Errorf("%w: invalid CIFS/SMB endpoint format", ErrInvalidPoolConfig)
	case "iSCSI":
		if validIQN.MatchString(ep) {
			return nil
		}
		if strings.HasPrefix(ep, "iscsi://") {
			u, err := url.Parse(ep)
			if err != nil || u.Host == "" || u.User != nil {
				return fmt.Errorf("%w: invalid iscsi:// endpoint", ErrInvalidPoolConfig)
			}
			return nil
		}
		if !isValidMonitors(ep) {
			return fmt.Errorf("%w: iSCSI endpoint must be an IQN/EUI target, host:port, or iscsi:// URI", ErrInvalidPoolConfig)
		}
	}
	return nil
}

func validatePruneBounds(policy PrunePolicy, maxProtected int) error {
	for name, val := range map[string]int{
		"keepLast":    policy.KeepLast,
		"keepHourly":  policy.KeepHourly,
		"keepDaily":   policy.KeepDaily,
		"keepWeekly":  policy.KeepWeekly,
		"keepMonthly": policy.KeepMonthly,
		"keepYearly":  policy.KeepYearly,
	} {
		if val < 0 || val > maxPruneCount {
			return fmt.Errorf("%w: %s out of bounds (0..%d)", ErrInvalidPoolConfig, name, maxPruneCount)
		}
	}
	if maxProtected < 0 || maxProtected > maxProtectedBackupsCap {
		return fmt.Errorf("%w: maxProtectedBackups out of bounds (0..%d)", ErrInvalidPoolConfig, maxProtectedBackupsCap)
	}
	return nil
}

// ValidatePoolConfig validates a Proxmox-style storage pool definition including backend rules,
// content type allowlist, node scoping, shared semantics, secret references, and prune bounds.
func ValidatePoolConfig(cfg PoolConfig) error {
	name := strings.TrimSpace(cfg.Name)
	if !validPoolID.MatchString(name) || strings.Contains(name, "..") {
		return fmt.Errorf("%w: invalid pool name", ErrInvalidPoolConfig)
	}
	spec, ok := LookupBackend(cfg.Type)
	if !ok {
		return fmt.Errorf("%w: unsupported storage backend %q", ErrInvalidPoolConfig, cfg.Type)
	}
	if spec.RequiresShared && !cfg.Shared {
		return fmt.Errorf("%w: backend %s must be marked shared=true", ErrInvalidPoolConfig, spec.Type)
	}
	if spec.ForbidsShared && cfg.Shared {
		return fmt.Errorf("%w: node-local backend %s cannot be marked shared=true", ErrInvalidPoolConfig, spec.Type)
	}
	if len(cfg.ContentTypes) == 0 {
		return fmt.Errorf("%w: at least one contentType is required", ErrInvalidPoolConfig)
	}
	allowedSet := make(map[string]bool, len(spec.AllowedContentTypes))
	for _, ct := range spec.AllowedContentTypes {
		allowedSet[ct] = true
	}
	seenContent := make(map[string]bool, len(cfg.ContentTypes))
	for _, ct := range cfg.ContentTypes {
		norm := strings.ToLower(strings.TrimSpace(ct))
		if !allContentSet[norm] {
			return fmt.Errorf("%w: invalid content type %q", ErrInvalidPoolConfig, ct)
		}
		if seenContent[norm] {
			return fmt.Errorf("%w: duplicate content type %q", ErrInvalidPoolConfig, norm)
		}
		if !allowedSet[norm] {
			return fmt.Errorf("%w: content type %q is not supported by %s", ErrInvalidPoolConfig, norm, spec.Type)
		}
		seenContent[norm] = true
	}

	seenNodes := make(map[string]bool, len(cfg.NodeScope))
	for _, node := range cfg.NodeScope {
		n := strings.TrimSpace(node)
		if !validToken.MatchString(n) || strings.Contains(n, "..") {
			return fmt.Errorf("%w: invalid nodeScope entry %q", ErrInvalidPoolConfig, node)
		}
		key := strings.ToLower(n)
		if seenNodes[key] {
			return fmt.Errorf("%w: duplicate nodeScope entry %q", ErrInvalidPoolConfig, node)
		}
		seenNodes[key] = true
	}

	if spec.RequiresPath && strings.TrimSpace(cfg.Path) == "" {
		return fmt.Errorf("%w: backend %s requires an absolute path", ErrInvalidPoolConfig, spec.Type)
	}
	if p := strings.TrimSpace(cfg.Path); p != "" {
		if hasUnsafeChars(p) || !filepath.IsAbs(p) {
			return fmt.Errorf("%w: path must be absolute without traversal or control characters", ErrInvalidPoolConfig)
		}
	}
	if err := validateBackendEndpoint(spec, strings.TrimSpace(cfg.Endpoint)); err != nil {
		return err
	}
	if poolName := strings.TrimSpace(cfg.PoolName); poolName != "" {
		if !validToken.MatchString(poolName) || strings.Contains(poolName, "..") {
			return fmt.Errorf("%w: invalid poolName", ErrInvalidPoolConfig)
		}
	}
	if spec.Type == "S3" {
		bucket := strings.TrimSpace(cfg.Bucket)
		if !validS3Bucket.MatchString(bucket) || strings.Contains(bucket, "..") {
			return fmt.Errorf("%w: S3 requires a valid DNS-safe bucket name", ErrInvalidPoolConfig)
		}
	} else if b := strings.TrimSpace(cfg.Bucket); b != "" && (!validS3Bucket.MatchString(b) || strings.Contains(b, "..")) {
		return fmt.Errorf("%w: invalid bucket name", ErrInvalidPoolConfig)
	}
	if spec.Type == "PBS" {
		ds := strings.TrimSpace(cfg.Datastore)
		if !validToken.MatchString(ds) || strings.Contains(ds, "..") {
			return fmt.Errorf("%w: PBS requires a valid datastore name", ErrInvalidPoolConfig)
		}
	} else if ds := strings.TrimSpace(cfg.Datastore); ds != "" && (!validToken.MatchString(ds) || strings.Contains(ds, "..")) {
		return fmt.Errorf("%w: invalid datastore name", ErrInvalidPoolConfig)
	}
	if mon := strings.TrimSpace(cfg.Monitors); mon != "" && !isValidMonitors(mon) {
		return fmt.Errorf("%w: invalid monitors list", ErrInvalidPoolConfig)
	}
	if !isValidSecretRef(cfg.SecretRef) {
		return fmt.Errorf("%w: secretRef must use env or vault prefix", ErrInvalidPoolConfig)
	}
	if cfg.TotalGB != 0 && cfg.TotalGB < minPoolTotalGB {
		return fmt.Errorf("%w: totalGb must be at least %d GiB", ErrInvalidPoolConfig, minPoolTotalGB)
	}
	if err := validatePruneBounds(cfg.PrunePolicy, cfg.MaxProtectedBackups); err != nil {
		return err
	}
	return nil
}

// ValidateAndProbe validates cfg and invokes prober in read-only, non-destructive mode.
// When prober is nil, ProbeUnavailable is returned without error after validation succeeds.
func ValidateAndProbe(ctx context.Context, cfg PoolConfig, prober Prober) (ProbeResult, error) {
	now := time.Now().UTC()
	spec, _ := LookupBackend(cfg.Type)
	if err := ValidatePoolConfig(cfg); err != nil {
		return ProbeResult{
			PoolName:       cfg.Name,
			Backend:        cfg.Type,
			Class:          spec.Class,
			Status:         ProbeInvalid,
			NonDestructive: true,
			Message:        err.Error(),
			CheckedAt:      now,
		}, err
	}
	if prober == nil {
		return ProbeResult{
			PoolName:       cfg.Name,
			Backend:        spec.Type,
			Class:          spec.Class,
			Status:         ProbeUnavailable,
			NonDestructive: true,
			Message:        "backend probe adapter not wired on this host",
			CheckedAt:      now,
		}, nil
	}
	res := prober.Probe(ctx, cfg)
	res.NonDestructive = true
	if res.PoolName == "" {
		res.PoolName = cfg.Name
	}
	if res.Backend == "" {
		res.Backend = spec.Type
	}
	if res.Class == "" {
		res.Class = spec.Class
	}
	if res.CheckedAt.IsZero() {
		res.CheckedAt = now
	}
	return res, nil
}
