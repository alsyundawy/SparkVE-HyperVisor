// Package cluster enforces majority quorum checks, monotonically fenced VM ownership leases,
// cluster join version compatibility (X6), and TLS 1.3 mTLS/CRL transport policies.
package cluster

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)

const maxAllowedMinorSkew = 1

var (
	// ErrInvalidClusterVersion indicates a missing or malformed semantic version string.
	ErrInvalidClusterVersion = errors.New("cluster: invalid semantic version")
	// ErrIncompatibleMajorVersion indicates a major version mismatch blocking cluster join.
	ErrIncompatibleMajorVersion = errors.New("cluster: incompatible major version")
	// ErrVersionSkewExceeded indicates minor version skew exceeds the rolling-upgrade window.
	ErrVersionSkewExceeded = errors.New("cluster: minor version skew exceeds allowed window")
)

type semVer struct {
	raw        string
	major      uint64
	minor      uint64
	patch      uint64
	prerelease string
}

// VersionCheckResult captures X6 join-info version compatibility and skew warnings.
type VersionCheckResult struct {
	Local       string `json:"local"`
	Remote      string `json:"remote"`
	Highest     string `json:"highest"`
	Compatible  bool   `json:"compatible"`
	SkewWarning string `json:"skewWarning,omitempty"`
}

func parseSemVer(raw string) (semVer, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return semVer{}, fmt.Errorf("%w: empty version", ErrInvalidClusterVersion)
	}
	s := strings.TrimPrefix(trimmed, "v")
	if s == "" {
		return semVer{}, fmt.Errorf("%w: %q", ErrInvalidClusterVersion, raw)
	}
	// Strip optional +build metadata before parsing core and -prerelease.
	if idx := strings.IndexByte(s, '+'); idx >= 0 {
		if idx == len(s)-1 {
			return semVer{}, fmt.Errorf("%w: empty build metadata in %q", ErrInvalidClusterVersion, raw)
		}
		s = s[:idx]
	}
	var pre string
	if idx := strings.IndexByte(s, '-'); idx >= 0 {
		pre = s[idx+1:]
		if pre == "" {
			return semVer{}, fmt.Errorf("%w: empty prerelease in %q", ErrInvalidClusterVersion, raw)
		}
		s = s[:idx]
	}
	parts := strings.Split(s, ".")
	if len(parts) != 3 {
		return semVer{}, fmt.Errorf("%w: %q (expected major.minor.patch)", ErrInvalidClusterVersion, raw)
	}
	nums := [3]uint64{}
	for i, part := range parts {
		if part == "" || (len(part) > 1 && part[0] == '0') {
			return semVer{}, fmt.Errorf("%w: %q", ErrInvalidClusterVersion, raw)
		}
		for j := 0; j < len(part); j++ {
			if part[j] < '0' || part[j] > '9' {
				return semVer{}, fmt.Errorf("%w: %q", ErrInvalidClusterVersion, raw)
			}
		}
		v, err := strconv.ParseUint(part, 10, 64)
		if err != nil {
			return semVer{}, fmt.Errorf("%w: %q", ErrInvalidClusterVersion, raw)
		}
		nums[i] = v
	}
	return semVer{
		raw:        trimmed,
		major:      nums[0],
		minor:      nums[1],
		patch:      nums[2],
		prerelease: pre,
	}, nil
}

func compareParsedSemVer(a, b semVer) int {
	if a.major != b.major {
		if a.major < b.major {
			return -1
		}
		return 1
	}
	if a.minor != b.minor {
		if a.minor < b.minor {
			return -1
		}
		return 1
	}
	if a.patch != b.patch {
		if a.patch < b.patch {
			return -1
		}
		return 1
	}
	switch {
	case a.prerelease == "" && b.prerelease != "":
		return 1
	case a.prerelease != "" && b.prerelease == "":
		return -1
	default:
		return strings.Compare(a.prerelease, b.prerelease)
	}
}

// CompareSemVer compares two semantic version strings (accepting optional leading "v").
func CompareSemVer(a, b string) (int, error) {
	pa, err := parseSemVer(a)
	if err != nil {
		return 0, err
	}
	pb, err := parseSemVer(b)
	if err != nil {
		return 0, err
	}
	return compareParsedSemVer(pa, pb), nil
}

// HighestClusterVersion returns the highest valid semantic version across join-info members (X6).
func HighestClusterVersion(versions []string) (string, error) {
	if len(versions) == 0 {
		return "", fmt.Errorf("%w: no versions provided", ErrInvalidClusterVersion)
	}
	best, err := parseSemVer(versions[0])
	if err != nil {
		return "", err
	}
	for _, raw := range versions[1:] {
		cur, err := parseSemVer(raw)
		if err != nil {
			return "", err
		}
		if compareParsedSemVer(cur, best) > 0 {
			best = cur
		}
	}
	return best.raw, nil
}

// CheckVersionSkew evaluates X6 cluster join version compatibility and surfaces skew warnings
// when a joining node runs a newer or adjacent minor/patch version within the N/N-1 window.
func CheckVersionSkew(localVer, remoteVer string) (VersionCheckResult, error) {
	local, err := parseSemVer(localVer)
	if err != nil {
		return VersionCheckResult{}, fmt.Errorf("local version: %w", err)
	}
	remote, err := parseSemVer(remoteVer)
	if err != nil {
		return VersionCheckResult{}, fmt.Errorf("remote version: %w", err)
	}
	highest := local.raw
	cmp := compareParsedSemVer(local, remote)
	if cmp < 0 {
		highest = remote.raw
	}
	res := VersionCheckResult{
		Local:   local.raw,
		Remote:  remote.raw,
		Highest: highest,
	}
	if local.major != remote.major {
		return res, fmt.Errorf("%w: local %s vs remote %s", ErrIncompatibleMajorVersion, local.raw, remote.raw)
	}
	var minorDiff uint64
	if local.minor >= remote.minor {
		minorDiff = local.minor - remote.minor
	} else {
		minorDiff = remote.minor - local.minor
	}
	if minorDiff > maxAllowedMinorSkew {
		return res, fmt.Errorf("%w: local %s vs remote %s (diff %d > %d)", ErrVersionSkewExceeded, local.raw, remote.raw, minorDiff, maxAllowedMinorSkew)
	}
	res.Compatible = true
	if cmp != 0 {
		if cmp > 0 {
			res.SkewWarning = fmt.Sprintf("joining node %s is newer than cluster version %s; upgrade remaining nodes to prevent feature drift", local.raw, remote.raw)
		} else {
			res.SkewWarning = fmt.Sprintf("cluster highest version %s is newer than local node %s; upgrade local node during rolling window", remote.raw, local.raw)
		}
	}
	return res, nil
}

// ValidateClusterJoinVersion enforces X6 semantic version compatibility before joining a cluster.
// Major version mismatches, minor skew greater than 1 (outside the N/N-1 rolling-upgrade window),
// and malformed or empty version strings are rejected fail-closed.
func ValidateClusterJoinVersion(localVer, remoteVer string) error {
	_, err := CheckVersionSkew(localVer, remoteVer)
	return err
}
