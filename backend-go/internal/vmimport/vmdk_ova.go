// Package vmimport validates VMDK headers, OVA archives, and LXC CT backup streams
// using pure Go stdlib with strict XXE, zip-slip, and argv injection defenses.
package vmimport

import (
	"archive/tar"
	"bytes"
	"encoding/binary"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

const (
	vmdkSparseMagic = "KDMV"
	vmdkDescHeader  = "# Disk DescriptorFile"
	maxVMDKProbe    = 64 << 10
	maxOVAEntries   = 64
	maxOVFBytes     = 2 << 20
	maxOVAMetaBytes = 4 << 20
)

var (
	safeCreateTypeRe = regexp.MustCompile(`^[a-zA-Z0-9._-]{1,64}$`)
	extentLineRe     = regexp.MustCompile(`^(RW|RDONLY)\s+([0-9]+)\s+[A-Z]+\s+"([^"]+)"`)
	createTypeRe     = regexp.MustCompile(`^createType="([^"]+)"$`)
)

// VMDKInfo summarizes validated metadata extracted from a VMDK sparse header or text descriptor.
type VMDKInfo struct {
	Format          string   `json:"format"`
	CreateType      string   `json:"createType"`
	Version         uint32   `json:"version,omitempty"`
	CapacitySectors uint64   `json:"capacitySectors,omitempty"`
	Extents         []string `json:"extents,omitempty"`
}

// OVAInfo summarizes validated metadata extracted from an OVA POSIX tar stream.
type OVAInfo struct {
	VMName       string   `json:"vmName"`
	GuestOS      string   `json:"guestOs"`
	VCPUs        int      `json:"vcpus"`
	MemoryMB     int64    `json:"memoryMb"`
	OVFFile      string   `json:"ovfFile"`
	Disks        []string `json:"disks,omitempty"`
	ArchiveDisks []string `json:"archiveDisks,omitempty"`
	TotalFiles   int      `json:"totalFiles"`
}

// ValidateVMDKHeader inspects the leading bytes of a VMDK stream for either the KDMV
// sparse header magic or a safe `# Disk DescriptorFile` text descriptor.
func ValidateVMDKHeader(r io.Reader) (VMDKInfo, error) {
	if r == nil {
		return VMDKInfo{}, errors.New("vmdk reader is nil")
	}
	probe, err := io.ReadAll(io.LimitReader(r, maxVMDKProbe))
	if err != nil {
		return VMDKInfo{}, fmt.Errorf("read vmdk header: %w", err)
	}
	if len(probe) == 0 {
		return VMDKInfo{}, errors.New("empty vmdk header")
	}

	if len(probe) >= 4 && string(probe[:4]) == vmdkSparseMagic {
		if len(probe) < 20 {
			return VMDKInfo{}, errors.New("truncated KDMV sparse header")
		}
		version := binary.LittleEndian.Uint32(probe[4:8])
		flags := binary.LittleEndian.Uint32(probe[8:12])
		capacity := binary.LittleEndian.Uint64(probe[12:20])
		if version < 1 || version > 3 {
			return VMDKInfo{}, fmt.Errorf("unsupported VMDK sparse version %d", version)
		}
		createType := "monolithicSparse"
		if flags&0x30000 != 0 {
			createType = "streamOptimized"
		}
		return VMDKInfo{
			Format:          "sparse",
			CreateType:      createType,
			Version:         version,
			CapacitySectors: capacity,
		}, nil
	}

	trimmed := strings.TrimLeft(string(probe), " \t\r\n")
	if !strings.HasPrefix(trimmed, vmdkDescHeader) {
		return VMDKInfo{}, errors.New("unrecognized VMDK header: expected KDMV magic or Disk DescriptorFile")
	}
	if hasUnsafeControlChars(trimmed) {
		return VMDKInfo{}, errors.New("vmdk descriptor contains unsafe control characters")
	}

	info := VMDKInfo{Format: "descriptor"}
	for _, rawLine := range strings.Split(trimmed, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if m := createTypeRe.FindStringSubmatch(line); len(m) == 2 {
			if !safeCreateTypeRe.MatchString(m[1]) {
				return VMDKInfo{}, fmt.Errorf("invalid VMDK createType %q", m[1])
			}
			info.CreateType = m[1]
			continue
		}
		if m := extentLineRe.FindStringSubmatch(line); len(m) == 4 {
			sectors, parseErr := strconv.ParseUint(m[2], 10, 64)
			if parseErr != nil {
				return VMDKInfo{}, fmt.Errorf("invalid VMDK extent sector count: %w", parseErr)
			}
			extName, pathErr := validateSafeRelativeName(m[3])
			if pathErr != nil {
				return VMDKInfo{}, fmt.Errorf("invalid VMDK extent filename: %w", pathErr)
			}
			info.CapacitySectors += sectors
			info.Extents = append(info.Extents, extName)
		}
	}
	if info.CreateType == "" {
		return VMDKInfo{}, errors.New("vmdk descriptor missing createType")
	}
	return info, nil
}

// InspectVMDKCommand builds a shell-free argv slice for `qemu-img info --output=json`.
func InspectVMDKCommand(filePath string) ([]string, error) {
	clean, err := validateAbsFilePath(filePath, ".vmdk")
	if err != nil {
		return nil, fmt.Errorf("invalid vmdk path: %w", err)
	}
	return []string{"qemu-img", "info", "--output=json", clean}, nil
}

// ConvertVMDKToQCOW2Command builds a shell-free argv slice for converting a VMDK to QCOW2.
func ConvertVMDKToQCOW2Command(src, dst string) ([]string, error) {
	cleanSrc, err := validateAbsFilePath(src, ".vmdk")
	if err != nil {
		return nil, fmt.Errorf("invalid source vmdk path: %w", err)
	}
	cleanDst, err := validateAbsFilePath(dst, ".qcow2")
	if err != nil {
		return nil, fmt.Errorf("invalid destination qcow2 path: %w", err)
	}
	return []string{"qemu-img", "convert", "-p", "-f", "vmdk", "-O", "qcow2", cleanSrc, cleanDst}, nil
}

// InspectOVA scans a POSIX tar OVA archive without extracting files, enforcing strict
// zip-slip, special-entry, size-cap, and XXE protections before parsing the OVF XML.
func InspectOVA(r io.Reader) (OVAInfo, error) {
	if r == nil {
		return OVAInfo{}, errors.New("ova reader is nil")
	}

	tr := tar.NewReader(r)
	var info OVAInfo
	var ovfBytes []byte
	var metaRead int64

	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return OVAInfo{}, fmt.Errorf("read ova tar entry: %w", err)
		}
		info.TotalFiles++
		if info.TotalFiles > maxOVAEntries {
			return OVAInfo{}, fmt.Errorf("ova exceeds maximum entry count (%d)", maxOVAEntries)
		}

		cleanName, err := validateSafeTarPath(hdr.Name)
		if err != nil {
			return OVAInfo{}, fmt.Errorf("unsafe ova entry %q: %w", hdr.Name, err)
		}

		switch hdr.Typeflag {
		case tar.TypeDir:
			continue
		case tar.TypeReg:
			// Allowed regular file.
		default:
			return OVAInfo{}, fmt.Errorf("forbidden special tar entry type %d for %q", hdr.Typeflag, cleanName)
		}

		lower := strings.ToLower(cleanName)
		if strings.HasSuffix(lower, ".ovf") {
			if info.OVFFile != "" {
				return OVAInfo{}, errors.New("ova contains multiple OVF descriptors")
			}
			if hdr.Size < 0 || hdr.Size > maxOVFBytes {
				return OVAInfo{}, fmt.Errorf("ovf descriptor exceeds maximum size (%d bytes)", maxOVFBytes)
			}
			data, readErr := io.ReadAll(io.LimitReader(tr, maxOVFBytes+1))
			if readErr != nil {
				return OVAInfo{}, fmt.Errorf("read ovf descriptor: %w", readErr)
			}
			if len(data) > maxOVFBytes {
				return OVAInfo{}, fmt.Errorf("ovf descriptor exceeds maximum size (%d bytes)", maxOVFBytes)
			}
			metaRead += int64(len(data))
			if metaRead > maxOVAMetaBytes {
				return OVAInfo{}, fmt.Errorf("ova metadata exceeds cap (%d bytes)", maxOVAMetaBytes)
			}
			info.OVFFile = cleanName
			ovfBytes = data
			continue
		}

		if strings.HasSuffix(lower, ".vmdk") {
			info.ArchiveDisks = append(info.ArchiveDisks, cleanName)
		}
	}

	if info.OVFFile == "" || len(ovfBytes) == 0 {
		return OVAInfo{}, errors.New("ova archive missing .ovf descriptor")
	}
	if err := parseOVFMetadata(ovfBytes, &info); err != nil {
		return OVAInfo{}, err
	}
	return info, nil
}

func parseOVFMetadata(raw []byte, info *OVAInfo) error {
	upper := bytes.ToUpper(raw)
	if bytes.Contains(upper, []byte("<!DOCTYPE")) || bytes.Contains(upper, []byte("<!ENTITY")) {
		return errors.New("ovf XML contains forbidden DOCTYPE or ENTITY declaration (XXE blocked)")
	}

	dec := xml.NewDecoder(bytes.NewReader(raw))
	dec.Strict = true
	dec.Entity = map[string]string{}

	var (
		stack         []string
		inVirtualSys  bool
		inOSSection   bool
		inItem        bool
		itemResType   string
		itemQty       string
		itemAllocUnit string
		textBuf       strings.Builder
	)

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
			if strings.Contains(dirUpper, "DOCTYPE") || strings.Contains(dirUpper, "ENTITY") {
				return errors.New("ovf XML directive blocked (XXE protection)")
			}
		case xml.StartElement:
			local := t.Name.Local
			stack = append(stack, local)
			textBuf.Reset()

			switch local {
			case "VirtualSystem":
				inVirtualSys = true
			case "OperatingSystemSection":
				inOSSection = true
			case "Item":
				inItem = true
				itemResType = ""
				itemQty = ""
				itemAllocUnit = ""
			case "File":
				for _, attr := range t.Attr {
					if attr.Name.Local == "href" {
						diskName, pathErr := validateSafeRelativeName(attr.Value)
						if pathErr != nil {
							return fmt.Errorf("invalid OVF disk href %q: %w", attr.Value, pathErr)
						}
						if strings.HasSuffix(strings.ToLower(diskName), ".vmdk") {
							info.Disks = append(info.Disks, diskName)
						}
					}
				}
			}
		case xml.CharData:
			if inVirtualSys || inOSSection || inItem {
				textBuf.Write(t)
			}
		case xml.EndElement:
			local := t.Name.Local
			val := strings.TrimSpace(textBuf.String())
			textBuf.Reset()

			parent := ""
			if len(stack) >= 2 {
				parent = stack[len(stack)-2]
			}
			switch {
			case inVirtualSys && local == "Name" && parent == "VirtualSystem" && info.VMName == "":
				info.VMName = val
			case inOSSection && local == "Description" && info.GuestOS == "":
				info.GuestOS = val
			case inItem && local == "ResourceType":
				itemResType = val
			case inItem && local == "VirtualQuantity":
				itemQty = val
			case inItem && local == "AllocationUnits":
				itemAllocUnit = val
			case local == "Item" && inItem:
				applyOVFItem(itemResType, itemQty, itemAllocUnit, info)
				inItem = false
			case local == "OperatingSystemSection":
				inOSSection = false
			case local == "VirtualSystem":
				inVirtualSys = false
			}

			if len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}
		}
	}
	return nil
}

func applyOVFItem(resType, qtyRaw, allocUnit string, info *OVAInfo) {
	qty, err := strconv.ParseInt(strings.TrimSpace(qtyRaw), 10, 64)
	if err != nil || qty <= 0 {
		return
	}
	switch strings.TrimSpace(resType) {
	case "3": // Processor / vCPU
		if qty > 4096 {
			info.VCPUs = 4096
		} else {
			info.VCPUs = int(qty)
		}
	case "4": // Memory
		info.MemoryMB = ovfMemoryToMiB(qty, allocUnit)
	}
}

func ovfMemoryToMiB(qty int64, allocUnit string) int64 {
	unit := strings.ToLower(strings.TrimSpace(allocUnit))
	switch {
	case strings.Contains(unit, "2^30"), strings.Contains(unit, "giga"), unit == "gb", unit == "gib":
		if qty > (1 << 20) {
			return 1 << 30
		}
		return qty * 1024
	case strings.Contains(unit, "2^10"), strings.Contains(unit, "kilo"), unit == "kb", unit == "kib":
		return qty / 1024
	case unit == "byte" || unit == "bytes":
		return qty / (1024 * 1024)
	default:
		// Standard OVF uses "byte * 2^20" (MiB).
		return qty
	}
}

func hasUnsafeControlChars(s string) bool {
	for i := range len(s) {
		b := s[i]
		if b < 0x20 && b != '\n' && b != '\r' && b != '\t' {
			return true
		}
		if b == 0x7f {
			return true
		}
	}
	return false
}

func validateAbsFilePath(raw string, allowedExts ...string) (string, error) {
	if strings.TrimSpace(raw) == "" {
		return "", errors.New("path is empty")
	}
	if strings.ContainsAny(raw, "\r\n\x00\\") {
		return "", errors.New("path contains forbidden characters")
	}
	if strings.Contains(raw, "..") {
		return "", errors.New("path contains parent traversal")
	}
	clean := filepath.Clean(raw)
	if !filepath.IsAbs(clean) || clean == "/" {
		return "", errors.New("path must be an absolute file path")
	}
	if len(allowedExts) > 0 {
		ext := strings.ToLower(filepath.Ext(clean))
		matched := false
		for _, want := range allowedExts {
			if ext == strings.ToLower(want) {
				matched = true
				break
			}
		}
		if !matched {
			return "", fmt.Errorf("unexpected file extension %q", ext)
		}
	}
	return clean, nil
}

func validateSafeRelativeName(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", errors.New("name is empty")
	}
	if strings.ContainsAny(trimmed, "\r\n\x00\\") {
		return "", errors.New("name contains forbidden characters")
	}
	if strings.HasPrefix(trimmed, "/") || strings.Contains(trimmed, "..") {
		return "", errors.New("name must be relative without traversal")
	}
	clean := path.Clean(trimmed)
	if clean == "." || clean == ".." || strings.HasPrefix(clean, "/") || strings.HasPrefix(clean, "../") {
		return "", errors.New("name escapes archive root")
	}
	return clean, nil
}

func validateSafeTarPath(raw string) (string, error) {
	if strings.TrimSpace(raw) == "" {
		return "", errors.New("tar entry name is empty")
	}
	if strings.ContainsAny(raw, "\r\n\x00\\") {
		return "", errors.New("tar entry contains forbidden characters")
	}
	if strings.HasPrefix(raw, "/") || strings.Contains(raw, "..") {
		return "", errors.New("tar entry contains absolute path or traversal")
	}
	normalized := strings.TrimPrefix(raw, "./")
	clean := path.Clean(normalized)
	if clean == ".." || strings.HasPrefix(clean, "/") || strings.HasPrefix(clean, "../") {
		return "", errors.New("tar entry escapes archive root")
	}
	return clean, nil
}
