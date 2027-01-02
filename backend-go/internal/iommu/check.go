// Package iommu validates PCI passthrough BDF addresses and checks IOMMU group isolation from sysfs.
package iommu

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

var validBDF = regexp.MustCompile(`^[0-9a-fA-F]{4}:[0-9a-fA-F]{2}:[0-9a-fA-F]{2}\.[0-7]$`)

// Report summarizes isolation safety for a candidate PCI/GPU passthrough device.
type Report struct {
	BDF      string   `json:"bdf"`
	Group    string   `json:"group,omitempty"`
	Members  []string `json:"members,omitempty"`
	Isolated bool     `json:"isolated"`
	Warning  string   `json:"warning,omitempty"`
}

// ValidateBDF ensures a PCI slot identifier strictly matches domain:bus:device.function format.
func ValidateBDF(bdf string) (string, error) {
	bdf = strings.ToLower(strings.TrimSpace(bdf))
	if !validBDF.MatchString(bdf) {
		return "", errors.New("invalid PCI BDF address; expected 0000:xx:yy.z")
	}
	return bdf, nil
}

// CheckIsolation inspects /sys/bus/pci/devices/<bdf>/iommu_group/devices using sysfsRoot (defaults to /sys).
func CheckIsolation(sysfsRoot string, bdf string) (Report, error) {
	norm, err := ValidateBDF(bdf)
	if err != nil {
		return Report{}, err
	}
	if strings.TrimSpace(sysfsRoot) == "" {
		sysfsRoot = "/sys"
	}
	groupLink := filepath.Join(sysfsRoot, "bus", "pci", "devices", norm, "iommu_group")
	target, err := os.Readlink(groupLink)
	if err != nil {
		return Report{BDF: norm, Isolated: false, Warning: "IOMMU group unavailable; verify VT-d / AMD-Vi enabled"}, nil
	}
	groupName := filepath.Base(target)
	devDir := filepath.Join(sysfsRoot, "kernel", "iommu_groups", groupName, "devices")
	entries, err := os.ReadDir(devDir)
	if err != nil {
		return Report{BDF: norm, Group: groupName, Isolated: false, Warning: "unable to enumerate IOMMU group members"}, nil
	}
	members := make([]string, 0, len(entries))
	for _, e := range entries {
		members = append(members, e.Name())
	}
	sort.Strings(members)
	isolated := len(members) == 1 && members[0] == norm
	warn := ""
	if !isolated {
		warn = "device shares IOMMU group with sibling PCI functions; passthrough requires binding all members or ACS isolation"
	}
	return Report{
		BDF:      norm,
		Group:    groupName,
		Members:  members,
		Isolated: isolated,
		Warning:  warn,
	}, nil
}
