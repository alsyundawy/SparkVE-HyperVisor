// Package migrate — libvirt migration flag enforcement, private subnet verification,
// and TLS-only parameter builders (POSTCOPY disabled by default).
package migrate

import (
	"errors"
	"fmt"
	"net/netip"
	"strings"
)

// Libvirt virDomainMigrateFlags ABI bit definitions.
const (
	VirMigrateLive             uint32 = 1 << 0
	VirMigratePeer2Peer        uint32 = 1 << 1
	VirMigrateTunnelled        uint32 = 1 << 2
	VirMigratePersistDest      uint32 = 1 << 3
	VirMigrateUndefineSource   uint32 = 1 << 4
	VirMigratePaused           uint32 = 1 << 5
	VirMigrateNonSharedDisk    uint32 = 1 << 6
	VirMigrateNonSharedInc     uint32 = 1 << 7
	VirMigrateChangeProtection uint32 = 1 << 8
	VirMigrateUnsafe           uint32 = 1 << 9
	VirMigrateOffline          uint32 = 1 << 10
	VirMigrateCompressed       uint32 = 1 << 11
	VirMigrateAbortOnError     uint32 = 1 << 12
	VirMigrateAutoConverge     uint32 = 1 << 13
	VirMigrateRDMAPinAll       uint32 = 1 << 14
	VirMigratePostcopy         uint32 = 1 << 15
	VirMigrateTLS              uint32 = 1 << 16
)

// RequiredMigrateFlags is the mandatory baseline enforced for all SparkVE VM migrations.
const RequiredMigrateFlags = VirMigratePeer2Peer | VirMigratePersistDest | VirMigrateUndefineSource | VirMigrateTLS

var (
	privatePrefixes = []netip.Prefix{
		netip.MustParsePrefix("10.0.0.0/8"),
		netip.MustParsePrefix("172.16.0.0/12"),
		netip.MustParsePrefix("192.168.0.0/16"),
		netip.MustParsePrefix("100.64.0.0/10"),
		netip.MustParsePrefix("fc00::/7"),
	}

	flagLabels = []struct {
		bit  uint32
		name string
	}{
		{VirMigrateLive, "VIR_MIGRATE_LIVE"},
		{VirMigratePeer2Peer, "VIR_MIGRATE_PEER2PEER"},
		{VirMigrateTunnelled, "VIR_MIGRATE_TUNNELLED"},
		{VirMigratePersistDest, "VIR_MIGRATE_PERSIST_DEST"},
		{VirMigrateUndefineSource, "VIR_MIGRATE_UNDEFINE_SOURCE"},
		{VirMigratePaused, "VIR_MIGRATE_PAUSED"},
		{VirMigrateNonSharedDisk, "VIR_MIGRATE_NON_SHARED_DISK"},
		{VirMigrateNonSharedInc, "VIR_MIGRATE_NON_SHARED_INC"},
		{VirMigrateChangeProtection, "VIR_MIGRATE_CHANGE_PROTECTION"},
		{VirMigrateUnsafe, "VIR_MIGRATE_UNSAFE"},
		{VirMigrateOffline, "VIR_MIGRATE_OFFLINE"},
		{VirMigrateCompressed, "VIR_MIGRATE_COMPRESSED"},
		{VirMigrateAbortOnError, "VIR_MIGRATE_ABORT_ON_ERROR"},
		{VirMigrateAutoConverge, "VIR_MIGRATE_AUTO_CONVERGE"},
		{VirMigrateRDMAPinAll, "VIR_MIGRATE_RDMA_PIN_ALL"},
		{VirMigratePostcopy, "VIR_MIGRATE_POSTCOPY"},
		{VirMigrateTLS, "VIR_MIGRATE_TLS"},
	}
)

// MigrationFlagOptions selects optional libvirt migration behaviors on top of RequiredMigrateFlags.
// Postcopy is disabled by default unless AllowPostcopy is explicitly set to true for a live migration.
type MigrationFlagOptions struct {
	Live          bool `json:"live"`
	Offline       bool `json:"offline"`
	SharedStorage bool `json:"sharedStorage"`
	AutoConverge  bool `json:"autoConverge"`
	AbortOnError  bool `json:"abortOnError"`
	AllowPostcopy bool `json:"allowPostcopy"`
}

// ParamsRequest supplies inputs for BuildMigrateParams.
type ParamsRequest struct {
	VMName        string               `json:"vmName"`
	DestHost      string               `json:"destHost"`
	DestPort      int                  `json:"destPort,omitempty"`
	BandwidthMbps uint64               `json:"bandwidthMbps,omitempty"`
	Options       MigrationFlagOptions `json:"options"`
	ExplicitFlags uint32               `json:"explicitFlags,omitempty"`
	MigrateTLS    bool                 `json:"migrateTls"`
	AllowPublicIP bool                 `json:"allowPublicIp,omitempty"`
}

// Params describes validated TLS-enforced migration parameters.
type Params struct {
	VMName          string   `json:"vmName"`
	DestURI         string   `json:"destUri"`
	Flags           uint32   `json:"flags"`
	FlagNames       []string `json:"flagNames"`
	PostcopyEnabled bool     `json:"postcopyEnabled"`
	TLSEnforced     bool     `json:"tlsEnforced"`
	PrivateTarget   bool     `json:"privateTarget"`
	BandwidthMbps   uint64   `json:"bandwidthMbps,omitempty"`
}

// TLSPreflightRequest extends PreflightRequest with mandatory migrate_tls and private-subnet checks.
type TLSPreflightRequest struct {
	PreflightRequest
	DestHost         string `json:"destHost,omitempty"`
	DestPort         int    `json:"destPort,omitempty"`
	MigrateTLS       bool   `json:"migrateTls"`
	RequirePrivateIP bool   `json:"requirePrivateIp,omitempty"`
}

// MigrationFlags builds a libvirt migration bitmask enforcing PEER2PEER | PERSIST_DEST |
// UNDEFINE_SOURCE | TLS while leaving POSTCOPY disabled unless explicitly opted in.
func MigrationFlags(opts MigrationFlagOptions) (uint32, error) {
	if opts.Live && opts.Offline {
		return 0, errors.New("migration cannot be both live and offline")
	}
	if opts.Offline && opts.AllowPostcopy {
		return 0, errors.New("postcopy migration is incompatible with offline mode")
	}
	flags := RequiredMigrateFlags
	if opts.Offline {
		flags |= VirMigrateOffline
	} else if opts.Live {
		flags |= VirMigrateLive
	}
	if !opts.Offline && !opts.SharedStorage {
		flags |= VirMigrateNonSharedDisk
	}
	if opts.AutoConverge {
		flags |= VirMigrateAutoConverge
	}
	if opts.AbortOnError {
		flags |= VirMigrateAbortOnError
	}
	if opts.AllowPostcopy && opts.Live {
		flags |= VirMigratePostcopy
	}
	return flags, nil
}

// EnsureMigrateTLS verifies that VIR_MIGRATE_TLS is set in flags.
func EnsureMigrateTLS(flags uint32) error {
	if flags&VirMigrateTLS == 0 {
		return errors.New("VIR_MIGRATE_TLS flag is required for encrypted VM migration")
	}
	return nil
}

// ValidateMigrateFlags verifies that PEER2PEER, PERSIST_DEST, UNDEFINE_SOURCE, and TLS are set
// and rejects contradictory LIVE/OFFLINE or OFFLINE/POSTCOPY flag combinations.
func ValidateMigrateFlags(flags uint32) error {
	missing := make([]string, 0, 4)
	if flags&VirMigratePeer2Peer == 0 {
		missing = append(missing, "VIR_MIGRATE_PEER2PEER")
	}
	if flags&VirMigratePersistDest == 0 {
		missing = append(missing, "VIR_MIGRATE_PERSIST_DEST")
	}
	if flags&VirMigrateUndefineSource == 0 {
		missing = append(missing, "VIR_MIGRATE_UNDEFINE_SOURCE")
	}
	if flags&VirMigrateTLS == 0 {
		missing = append(missing, "VIR_MIGRATE_TLS")
	}
	if len(missing) > 0 {
		return fmt.Errorf("missing mandatory migration flags: %s", strings.Join(missing, ", "))
	}
	if flags&VirMigrateLive != 0 && flags&VirMigrateOffline != 0 {
		return errors.New("conflicting flags: VIR_MIGRATE_LIVE and VIR_MIGRATE_OFFLINE")
	}
	if flags&VirMigrateOffline != 0 && flags&VirMigratePostcopy != 0 {
		return errors.New("conflicting flags: VIR_MIGRATE_OFFLINE and VIR_MIGRATE_POSTCOPY")
	}
	return nil
}

// FormatMigrateFlags returns human-readable names for every set flag bit.
func FormatMigrateFlags(flags uint32) []string {
	out := make([]string, 0, 8)
	for _, item := range flagLabels {
		if flags&item.bit != 0 {
			out = append(out, item.name)
		}
	}
	return out
}

// IsPrivateMigrateIP reports whether host parses as an RFC 1918, RFC 6598, or IPv6 ULA address
// (excluding loopback, link-local, unspecified, and multicast targets).
func IsPrivateMigrateIP(host string) (isIP bool, isPrivate bool) {
	cleaned := strings.TrimSpace(host)
	cleaned = strings.TrimPrefix(cleaned, "[")
	cleaned = strings.TrimSuffix(cleaned, "]")
	addr, err := netip.ParseAddr(cleaned)
	if err != nil {
		return false, false
	}
	addr = addr.Unmap()
	if addr.IsLoopback() || addr.IsUnspecified() || addr.IsMulticast() || addr.IsLinkLocalUnicast() || addr.IsLinkLocalMulticast() {
		return true, false
	}
	for _, pfx := range privatePrefixes {
		if pfx.Contains(addr) {
			return true, true
		}
	}
	return true, false
}

// BuildMigrateParams validates migrate_tls, target subnet, TLS URI, and mandatory migration flags
// (PEER2PEER | PERSIST_DEST | UNDEFINE_SOURCE | TLS), with POSTCOPY disabled by default.
func BuildMigrateParams(req ParamsRequest) (Params, error) {
	vmName := strings.TrimSpace(req.VMName)
	if !validRBDToken.MatchString(vmName) || strings.Contains(vmName, "..") {
		return Params{}, errors.New("invalid VM name")
	}
	if !req.MigrateTLS {
		return Params{}, errors.New("migrate_tls must be enabled for VM migration")
	}
	uri, err := BuildTLSURI(req.DestHost, req.DestPort)
	if err != nil {
		return Params{}, err
	}
	isIP, isPriv := IsPrivateMigrateIP(req.DestHost)
	if isIP && !isPriv && !req.AllowPublicIP {
		return Params{}, errors.New("migration target IP must reside on an allowed private subnet")
	}

	var flags uint32
	if req.ExplicitFlags != 0 {
		if err := ValidateMigrateFlags(req.ExplicitFlags); err != nil {
			return Params{}, err
		}
		if req.ExplicitFlags&VirMigratePostcopy != 0 && !req.Options.AllowPostcopy {
			return Params{}, errors.New("VIR_MIGRATE_POSTCOPY is disabled by default; set allowPostcopy=true explicitly")
		}
		flags = req.ExplicitFlags
	} else {
		flags, err = MigrationFlags(req.Options)
		if err != nil {
			return Params{}, err
		}
	}
	if err := ValidateMigrateFlags(flags); err != nil {
		return Params{}, err
	}

	return Params{
		VMName:          vmName,
		DestURI:         uri,
		Flags:           flags,
		FlagNames:       FormatMigrateFlags(flags),
		PostcopyEnabled: flags&VirMigratePostcopy != 0,
		TLSEnforced:     flags&VirMigrateTLS != 0,
		PrivateTarget:   isPriv,
		BandwidthMbps:   req.BandwidthMbps,
	}, nil
}

// CheckTLSMigratePreflight extends EvaluatePreflight by verifying migrate_tls enablement,
// encrypted qemu+tls:// URI construction, and private migration subnet compliance.
func CheckTLSMigratePreflight(req TLSPreflightRequest) PreflightResult {
	res := EvaluatePreflight(req.PreflightRequest)
	if !req.MigrateTLS {
		res.Blockers = append(res.Blockers, "migrate_tls is disabled; encrypted TLS migration required")
	}
	target := strings.TrimSpace(req.DestHost)
	if target == "" {
		target = strings.TrimSpace(req.DestNode)
	}
	if _, err := BuildTLSURI(target, req.DestPort); err != nil {
		res.Blockers = append(res.Blockers, err.Error())
	} else {
		isIP, isPriv := IsPrivateMigrateIP(target)
		if isIP && !isPriv {
			res.Blockers = append(res.Blockers, "destination IP is not on an allowed private migration subnet")
		} else if req.RequirePrivateIP && (!isIP || !isPriv) {
			res.Blockers = append(res.Blockers, "private subnet IP address required for migration target")
		}
	}
	res.Allowed = len(res.Blockers) == 0
	return res
}
