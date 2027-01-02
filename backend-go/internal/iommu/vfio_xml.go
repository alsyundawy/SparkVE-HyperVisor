// Package iommu — safe libvirt VFIO PCI hostdev XML generator (VM-04).
package iommu

import (
	"encoding/xml"
	"strconv"
	"strings"
)

type pciHostdev struct {
	XMLName xml.Name   `xml:"hostdev"`
	Mode    string     `xml:"mode,attr"`
	Type    string     `xml:"type,attr"`
	Managed string     `xml:"managed,attr"`
	Source  pciSource  `xml:"source"`
	ROM     *pciROMTag `xml:"rom,omitempty"`
}

type pciSource struct {
	Address pciAddress `xml:"address"`
}

type pciAddress struct {
	Domain   string `xml:"domain,attr"`
	Bus      string `xml:"bus,attr"`
	Slot     string `xml:"slot,attr"`
	Function string `xml:"function,attr"`
}

type pciROMTag struct {
	Bar string `xml:"bar,attr"`
}

// BuildVFIOHostdevXML renders a validated libvirt <hostdev> snippet for a PCI/GPU BDF address.
func BuildVFIOHostdevXML(bdf string, hideROM bool) (string, error) {
	norm, err := ValidateBDF(bdf)
	if err != nil {
		return "", err
	}
	parts := strings.Split(norm, ":")
	slotFunc := strings.Split(parts[2], ".")
	dev := pciHostdev{
		Mode:    "subsystem",
		Type:    "pci",
		Managed: "yes",
		Source: pciSource{
			Address: pciAddress{
				Domain:   "0x" + parts[0],
				Bus:      "0x" + parts[1],
				Slot:     "0x" + slotFunc[0],
				Function: "0x" + strconv.Itoa(int(slotFunc[1][0]-'0')),
			},
		},
	}
	if hideROM {
		dev.ROM = &pciROMTag{Bar: "off"}
	}
	raw, err := xml.MarshalIndent(dev, "", "  ")
	if err != nil {
		return "", err
	}
	return string(raw), nil
}
