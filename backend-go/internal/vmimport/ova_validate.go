// Package vmimport — hardened VMDK transport-only policy, OVA ordering/anti-XXE/zip-slip
// validation, and Proxmox CT unprivileged subordinate UID/GID mapping verification.
package vmimport

import (
	"archive/tar"
	"bufio"
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"
)

const (
	// DefaultCTSubIDUser is the host account owning unprivileged LXC container ID ranges.
	DefaultCTSubIDUser = "root"
	// DefaultCTSubIDStart is the minimum subordinate UID/GID base expected for unprivileged CT restore.
	DefaultCTSubIDStart = 100000
	// DefaultCTSubIDCount is the minimum subordinate UID/GID span expected for unprivileged CT restore.
	DefaultCTSubIDCount = 65536

	maxSubIDBytes  = 1 << 20 // 1 MiB cap for /etc/subuid or /etc/subgid
	maxVMDKPeekLen = 4096
)

// ErrStreamOptimizedDirectMount is returned when a caller attempts to attach a transport-only
// streamOptimized VMDK directly to a production VM instead of converting it first.
var ErrStreamOptimizedDirectMount = errors.New("streamOptimized VMDK is transport-only and cannot be mounted directly as a production disk")

// VMDKMountPolicy reports whether a VMDK subformat may be attached directly or must be converted.
type VMDKMountPolicy struct {
	CreateType         string `json:"createType"`
	TransportOnly      bool   `json:"transportOnly"`
	DirectMountAllowed bool   `json:"directMountAllowed"`
	RecommendedFormat  string `json:"recommendedFormat"`
	Warning            string `json:"warning,omitempty"`
}

// OVAValidationResult captures validated OVA metadata, member ordering status, and warnings.
type OVAValidationResult struct {
	Info          OVAInfo  `json:"info"`
	OrderingValid bool     `json:"orderingValid"`
	Warnings      []string `json:"warnings,omitempty"`
}

// SubIDRange represents one parsed `<user>:<start>:<count>` line from /etc/subuid or /etc/subgid.
type SubIDRange struct {
	User  string `json:"user"`
	Start uint32 `json:"start"`
	Count uint32 `json:"count"`
}

// ValidateVMDKProductionUse evaluates whether a VMDK descriptor/header can be mounted directly
// for production VM workloads. streamOptimized VMDKs are strictly transport-only and return
// ErrStreamOptimizedDirectMount together with a populated warning policy.
func ValidateVMDKProductionUse(info VMDKInfo) (VMDKMountPolicy, error) {
	ct := strings.TrimSpace(info.CreateType)
	if ct == "" {
		return VMDKMountPolicy{}, errors.New("vmdk createType is empty")
	}

	switch strings.ToLower(ct) {
	case "streamoptimized":
		policy := VMDKMountPolicy{
			CreateType:         ct,
			TransportOnly:      true,
			DirectMountAllowed: false,
			RecommendedFormat:  "qcow2",
			Warning:            "streamOptimized VMDK is compressed transport-only (no random write, online resize, snapshots, or dirty-bitmap backups); convert to qcow2, raw, or rbd before production use",
		}
		return policy, fmt.Errorf("%w: convert to qcow2, raw, or rbd", ErrStreamOptimizedDirectMount)
	case "sesparse":
		return VMDKMountPolicy{
			CreateType:         ct,
			TransportOnly:      true,
			DirectMountAllowed: false,
			RecommendedFormat:  "qcow2",
			Warning:            "seSparse delta snapshot VMDK should be flattened/converted to qcow2, raw, or rbd before production attach",
		}, nil
	default:
		return VMDKMountPolicy{
			CreateType:         ct,
			TransportOnly:      false,
			DirectMountAllowed: true,
			RecommendedFormat:  "qcow2",
			Warning:            "convert imported VMDK to qcow2, raw, or rbd for full live snapshot and dirty-bitmap backup support",
		}, nil
	}
}

// CheckVMDKMountAllowed enforces transport-only blocking for streamOptimized VMDKs even when
// allowDirect is true.
func CheckVMDKMountAllowed(info VMDKInfo, allowDirect bool) (VMDKMountPolicy, error) {
	policy, err := ValidateVMDKProductionUse(info)
	if err != nil {
		return policy, err
	}
	if !policy.DirectMountAllowed && !allowDirect {
		return policy, fmt.Errorf("vmdk createType %q requires conversion to %s before mount", policy.CreateType, policy.RecommendedFormat)
	}
	return policy, nil
}

// ValidateOVFXML enforces anti-XXE, encoding, and strict XML validation rules on raw OVF bytes.
func ValidateOVFXML(raw []byte) error {
	var tmp OVAInfo
	return parseOVFXMLValidated(raw, &tmp)
}

func parseOVFXMLValidated(raw []byte, info *OVAInfo) error {
	if len(raw) == 0 {
		return errors.New("ovf XML is empty")
	}
	if len(raw) > maxOVFBytes {
		return fmt.Errorf("ovf XML exceeds maximum size (%d bytes)", maxOVFBytes)
	}
	// Block non-UTF-8 BOM encodings (UTF-16/UTF-32) and embedded NUL bytes used to evade ASCII XXE checks.
	if hasNonUTF8BOM(raw) || bytes.IndexByte(raw, 0) >= 0 {
		return errors.New("ovf XML uses unsupported encoding or contains NUL bytes (XXE defense)")
	}
	clean := bytes.TrimPrefix(raw, []byte{0xEF, 0xBB, 0xBF})

	upper := bytes.ToUpper(clean)
	for _, token := range [][]byte{
		[]byte("<!DOCTYPE"),
		[]byte("<!ENTITY"),
		[]byte("<!NOTATION"),
		[]byte("<!ATTLIST"),
		[]byte("<!ELEMENT"),
		[]byte("<?XML-STYLESHEET"),
	} {
		if bytes.Contains(upper, token) {
			return fmt.Errorf("ovf XML contains forbidden declaration %s (XXE blocked)", string(token))
		}
	}

	// Extra directive/proc-inst pass before delegating to parseOVFMetadata for strict extraction.
	dec := xml.NewDecoder(bytes.NewReader(clean))
	dec.Strict = true
	dec.Entity = map[string]string{}
	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return fmt.Errorf("parse ovf XML: %w", err)
		}
		switch t := tok.(type) {
		case xml.Directive:
			dirUpper := strings.ToUpper(string(t))
			if strings.Contains(dirUpper, "DOCTYPE") ||
				strings.Contains(dirUpper, "ENTITY") ||
				strings.Contains(dirUpper, "SYSTEM") ||
				strings.Contains(dirUpper, "PUBLIC") {
				return errors.New("ovf XML directive blocked (XXE protection)")
			}
		case xml.ProcInst:
			if strings.EqualFold(t.Target, "xml-stylesheet") {
				return errors.New("ovf XML stylesheet processing instruction blocked")
			}
		}
	}
	return parseOVFMetadata(clean, info)
}

func hasNonUTF8BOM(raw []byte) bool {
	if len(raw) >= 4 {
		if bytes.Equal(raw[:4], []byte{0x00, 0x00, 0xFE, 0xFF}) || bytes.Equal(raw[:4], []byte{0xFF, 0xFE, 0x00, 0x00}) {
			return true
		}
	}
	if len(raw) >= 2 {
		if bytes.Equal(raw[:2], []byte{0xFF, 0xFE}) || bytes.Equal(raw[:2], []byte{0xFE, 0xFF}) {
			return true
		}
	}
	return false
}

// ValidateOVAArchive validates a tar-based OVA stream without extracting files:
//   - enforces DSP0243 member ordering (first file member must be `.ovf`)
//   - rejects zip-slip paths, duplicates, symlinks, hardlinks, FIFOs, and char/block devices
//   - validates OVF XML with anti-XXE defenses and verifies referenced VMDKs exist in archive
//   - flags transport-only `streamOptimized` VMDKs as conversion-required warnings
func ValidateOVAArchive(r io.Reader) (OVAValidationResult, error) {
	if r == nil {
		return OVAValidationResult{}, errors.New("ova reader is nil")
	}

	tr := tar.NewReader(r)
	var (
		res          OVAValidationResult
		ovfBytes     []byte
		metaRead     int64
		sawFirstFile bool
		seenMembers  = make(map[string]bool)
		archiveDisks = make(map[string]bool)
	)

	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return OVAValidationResult{}, fmt.Errorf("read ova tar entry: %w", err)
		}
		res.Info.TotalFiles++
		if res.Info.TotalFiles > maxOVAEntries {
			return OVAValidationResult{}, fmt.Errorf("ova exceeds maximum entry count (%d)", maxOVAEntries)
		}
		if hdr.Size < 0 {
			return OVAValidationResult{}, fmt.Errorf("negative size on ova entry %q", hdr.Name)
		}

		cleanName, err := validateSafeTarPath(hdr.Name)
		if err != nil {
			return OVAValidationResult{}, fmt.Errorf("unsafe ova entry %q: %w", hdr.Name, err)
		}

		switch hdr.Typeflag {
		case tar.TypeDir:
			continue
		case tar.TypeReg:
			if strings.HasSuffix(hdr.Name, "/") {
				return OVAValidationResult{}, fmt.Errorf("regular ova entry %q has trailing slash", hdr.Name)
			}
		case tar.TypeSymlink, tar.TypeLink:
			return OVAValidationResult{}, fmt.Errorf("forbidden link entry type %d for %q", hdr.Typeflag, cleanName)
		case tar.TypeChar, tar.TypeBlock, tar.TypeFifo:
			return OVAValidationResult{}, fmt.Errorf("forbidden device/fifo entry type %d for %q", hdr.Typeflag, cleanName)
		default:
			return OVAValidationResult{}, fmt.Errorf("forbidden special tar entry type %d for %q", hdr.Typeflag, cleanName)
		}

		lower := strings.ToLower(cleanName)
		if seenMembers[lower] {
			return OVAValidationResult{}, fmt.Errorf("duplicate ova member %q", cleanName)
		}
		seenMembers[lower] = true

		if !sawFirstFile {
			sawFirstFile = true
			if !strings.HasSuffix(lower, ".ovf") {
				return OVAValidationResult{}, fmt.Errorf("ova member ordering violation: first file must be .ovf descriptor, got %q", cleanName)
			}
		}

		switch {
		case strings.HasSuffix(lower, ".ovf"):
			if res.Info.OVFFile != "" {
				return OVAValidationResult{}, errors.New("ova contains multiple OVF descriptors")
			}
			if hdr.Size > maxOVFBytes {
				return OVAValidationResult{}, fmt.Errorf("ovf descriptor exceeds maximum size (%d bytes)", maxOVFBytes)
			}
			data, readErr := io.ReadAll(io.LimitReader(tr, maxOVFBytes+1))
			if readErr != nil {
				return OVAValidationResult{}, fmt.Errorf("read ovf descriptor: %w", readErr)
			}
			if len(data) > maxOVFBytes {
				return OVAValidationResult{}, fmt.Errorf("ovf descriptor exceeds maximum size (%d bytes)", maxOVFBytes)
			}
			if int64(len(data)) > maxOVAMetaBytes-metaRead {
				return OVAValidationResult{}, fmt.Errorf("ova metadata exceeds cap (%d bytes)", maxOVAMetaBytes)
			}
			metaRead += int64(len(data))
			res.Info.OVFFile = cleanName
			ovfBytes = data

		case strings.HasSuffix(lower, ".mf"), strings.HasSuffix(lower, ".cert"):
			if hdr.Size > maxOVAMetaBytes-metaRead {
				return OVAValidationResult{}, fmt.Errorf("ova metadata exceeds cap (%d bytes)", maxOVAMetaBytes)
			}
			metaRead += hdr.Size

		case strings.HasSuffix(lower, ".vmdk"):
			res.Info.ArchiveDisks = append(res.Info.ArchiveDisks, cleanName)
			archiveDisks[lower] = true
			if warning := inspectEmbeddedVMDKWarning(tr, cleanName); warning != "" {
				res.Warnings = append(res.Warnings, warning)
			}
		}
	}

	if res.Info.OVFFile == "" || len(ovfBytes) == 0 {
		return OVAValidationResult{}, errors.New("ova archive missing .ovf descriptor")
	}
	if err := parseOVFXMLValidated(ovfBytes, &res.Info); err != nil {
		return OVAValidationResult{}, err
	}
	for _, disk := range res.Info.Disks {
		if !archiveDisks[strings.ToLower(disk)] {
			return OVAValidationResult{}, fmt.Errorf("ova archive missing referenced disk %q", disk)
		}
	}
	res.OrderingValid = true
	return res, nil
}

func inspectEmbeddedVMDKWarning(r io.Reader, name string) string {
	peek, err := io.ReadAll(io.LimitReader(r, maxVMDKPeekLen))
	if err != nil || len(peek) == 0 {
		return ""
	}
	isSparse := len(peek) >= 20 && string(peek[:4]) == vmdkSparseMagic
	isDesc := strings.HasPrefix(strings.TrimLeft(string(peek), " \t\r\n"), vmdkDescHeader)
	if !isSparse && !isDesc {
		return ""
	}
	vInfo, err := ValidateVMDKHeader(bytes.NewReader(peek))
	if err != nil {
		return ""
	}
	policy, _ := ValidateVMDKProductionUse(vInfo)
	if policy.Warning == "" {
		return ""
	}
	return fmt.Sprintf("%s: %s", name, policy.Warning)
}

// ParseSubIDMap parses /etc/subuid or /etc/subgid content with bounded memory and overflow checks.
func ParseSubIDMap(r io.Reader) ([]SubIDRange, error) {
	if r == nil {
		return nil, errors.New("subid reader is nil")
	}
	raw, err := io.ReadAll(io.LimitReader(r, maxSubIDBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read subid map: %w", err)
	}
	if len(raw) > maxSubIDBytes {
		return nil, fmt.Errorf("subid map exceeds maximum size (%d bytes)", maxSubIDBytes)
	}

	var ranges []SubIDRange
	scanner := bufio.NewScanner(bytes.NewReader(raw))
	lineNo := 0
	for scanner.Scan() {
		lineNo++
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		parts := strings.Split(line, ":")
		if len(parts) != 3 {
			return nil, fmt.Errorf("invalid subid entry at line %d", lineNo)
		}
		user := strings.TrimSpace(parts[0])
		if user == "" || hasUnsafeControlChars(user) || strings.ContainsAny(user, " \t") {
			return nil, fmt.Errorf("invalid subid username at line %d", lineNo)
		}
		start, err := strconv.ParseUint(parts[1], 10, 32)
		if err != nil {
			return nil, fmt.Errorf("invalid subid start at line %d: %w", lineNo, err)
		}
		count, err := strconv.ParseUint(parts[2], 10, 32)
		if err != nil {
			return nil, fmt.Errorf("invalid subid count at line %d: %w", lineNo, err)
		}
		if count == 0 {
			return nil, fmt.Errorf("subid count must be positive at line %d", lineNo)
		}
		if start+count > math.MaxUint32 {
			return nil, fmt.Errorf("subid range overflows uint32 at line %d", lineNo)
		}
		ranges = append(ranges, SubIDRange{
			User:  user,
			Start: uint32(start), // #nosec G115 -- ParseUint(..., 10, 32) bounds value to uint32.
			Count: uint32(count), // #nosec G115 -- ParseUint(..., 10, 32) bounds value to uint32.
		})
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("scan subid map: %w", err)
	}
	return ranges, nil
}

// ValidateCTDefaultSubIDMaps verifies both /etc/subuid and /etc/subgid contain at least
// `root:100000:65536` (required for safe unprivileged LXC vzdump-lxc-* restore via lxc-usernsexec).
func ValidateCTDefaultSubIDMaps(subuid, subgid io.Reader) error {
	return ValidateCTUnprivilegedUIDMap(subuid, subgid, DefaultCTSubIDUser, DefaultCTSubIDStart, DefaultCTSubIDCount)
}

// ValidateCTUnprivilegedUIDMap checks that both subordinate UID and GID maps define a safe
// non-zero range for requiredUser satisfying Start >= minStart and Count >= minCount.
func ValidateCTUnprivilegedUIDMap(subuid, subgid io.Reader, requiredUser string, minStart, minCount uint32) error {
	user := strings.TrimSpace(requiredUser)
	if user == "" {
		user = DefaultCTSubIDUser
	}
	if minStart == 0 {
		minStart = DefaultCTSubIDStart
	}
	if minCount == 0 {
		minCount = DefaultCTSubIDCount
	}

	uids, err := ParseSubIDMap(subuid)
	if err != nil {
		return fmt.Errorf("parse subuid map: %w", err)
	}
	gids, err := ParseSubIDMap(subgid)
	if err != nil {
		return fmt.Errorf("parse subgid map: %w", err)
	}

	if !hasSafeSubIDRange(uids, user, minStart, minCount) {
		return fmt.Errorf("missing unprivileged subuid mapping for %q (require start>=%d count>=%d, e.g. %s:%d:%d)", user, minStart, minCount, user, minStart, minCount)
	}
	if !hasSafeSubIDRange(gids, user, minStart, minCount) {
		return fmt.Errorf("missing unprivileged subgid mapping for %q (require start>=%d count>=%d, e.g. %s:%d:%d)", user, minStart, minCount, user, minStart, minCount)
	}
	return nil
}

func hasSafeSubIDRange(ranges []SubIDRange, user string, minStart, minCount uint32) bool {
	for _, r := range ranges {
		if r.User == user && r.Start != 0 && r.Start >= minStart && r.Count >= minCount {
			return true
		}
	}
	return false
}
