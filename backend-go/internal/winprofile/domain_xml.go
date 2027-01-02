// Package winprofile — full libvirt KVM Windows domain XML generator with OVMF Secure Boot,
// swtpm vTPM 2.0, Hyper-V enlightenments, VirtIO-Win ISO attach, and QGA channel (WIN-03 / WIN-04).
package winprofile

import (
	"encoding/xml"
	"errors"
	"os"
	"regexp"
	"strings"
)

var validWinName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,62}$`)

// DomainSpec captures validated parameters for rendering a Windows KVM/libvirt XML definition.
type DomainSpec struct {
	Name          string `json:"name"`
	OSID          string `json:"osId"`
	VCPUs         int    `json:"vcpus"`
	MemoryMB      int    `json:"memoryMb"`
	DiskPath      string `json:"diskPath"`
	VirtIOWinISO  string `json:"virtioWinIso,omitempty"`
	NetworkBridge string `json:"networkBridge"`
	SecureBoot    bool   `json:"secureBoot"`
	VTPM2         bool   `json:"vtpm2"`
}

type winDomainXML struct {
	XMLName  xml.Name       `xml:"domain"`
	Type     string         `xml:"type,attr"`
	Name     string         `xml:"name"`
	Memory   winMemXML      `xml:"memory"`
	VCPU     int            `xml:"vcpu"`
	SysInfo  *winSysInfoXML `xml:"sysinfo,omitempty"`
	OS       winOSXML       `xml:"os"`
	Features winFeatXML     `xml:"features"`
	CPU      winCPUXML      `xml:"cpu"`
	Clock    winClockXML    `xml:"clock"`
	Devices  winDevXML      `xml:"devices"`
}

type winSysInfoXML struct {
	Type   string           `xml:"type,attr"`
	System winSysInfoSysXML `xml:"system"`
}

type winSysInfoSysXML struct {
	Entries []winSysInfoEntryXML `xml:"entry"`
}

type winSysInfoEntryXML struct {
	Name  string `xml:"name,attr"`
	Value string `xml:",chardata"`
}

type winMemXML struct {
	Unit  string `xml:"unit,attr"`
	Value int    `xml:",chardata"`
}

type winOSXML struct {
	Type     winOSTypeXML     `xml:"type"`
	Loader   *winLoadXML      `xml:"loader,omitempty"`
	NVRAM    string           `xml:"nvram,omitempty"`
	BootMenu *winBootMenuXML  `xml:"bootmenu,omitempty"`
	SMBIOS   *winSMBIOSRefXML `xml:"smbios,omitempty"`
}

type winBootMenuXML struct {
	Enable  string `xml:"enable,attr"`
	Timeout int    `xml:"timeout,attr"`
}

type winSMBIOSRefXML struct {
	Mode string `xml:"mode,attr"`
}

type winOSTypeXML struct {
	Arch    string `xml:"arch,attr"`
	Machine string `xml:"machine,attr"`
	Value   string `xml:",chardata"`
}

type winLoadXML struct {
	ReadOnly string `xml:"readonly,attr"`
	Secure   string `xml:"secure,attr,omitempty"`
	Type     string `xml:"type,attr"`
	Path     string `xml:",chardata"`
}

type winFeatXML struct {
	ACPI   struct{}     `xml:"acpi"`
	APIC   struct{}     `xml:"apic"`
	SMM    *winStateXML `xml:"smm,omitempty"`
	HyperV *winHVXML    `xml:"hyperv,omitempty"`
}

type winStateXML struct {
	State string `xml:"state,attr"`
}

type winHVXML struct {
	Relaxed   winStateXML `xml:"relaxed"`
	VAPIC     winStateXML `xml:"vapic"`
	Spinlocks struct {
		State   string `xml:"state,attr"`
		Retries int    `xml:"retries,attr"`
	} `xml:"spinlocks"`
	VPIndex     winStateXML `xml:"vpindex"`
	SynIC       winStateXML `xml:"synic"`
	STimer      winStateXML `xml:"stimer"`
	Reset       winStateXML `xml:"reset"`
	Frequencies winStateXML `xml:"frequencies"`
}

type winCPUXML struct {
	Mode  string          `xml:"mode,attr"`
	Match string          `xml:"match,attr,omitempty"`
	Model *winCPUModelXML `xml:"model,omitempty"`
}

type winCPUModelXML struct {
	Fallback string `xml:"fallback,attr,omitempty"`
	Value    string `xml:",chardata"`
}

func resolveGuestCPU() winCPUXML {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("SPARKVE_CPU_MODE"))) {
	case "host-passthrough":
		return winCPUXML{Mode: "host-passthrough"}
	case "x86-64-v2-aes":
		return winCPUXML{
			Mode:  "custom",
			Match: "exact",
			Model: &winCPUModelXML{Fallback: "allow", Value: "x86-64-v2-AES"},
		}
	case "x86-64-v3":
		return winCPUXML{
			Mode:  "custom",
			Match: "exact",
			Model: &winCPUModelXML{Fallback: "allow", Value: "x86-64-v3"},
		}
	}
	if strings.EqualFold(strings.TrimSpace(os.Getenv("SPARKVE_MODE")), "cluster") {
		return winCPUXML{
			Mode:  "custom",
			Match: "exact",
			Model: &winCPUModelXML{Fallback: "allow", Value: "x86-64-v2-AES"},
		}
	}
	return winCPUXML{Mode: "host-passthrough"}
}

// ResolveGuestCPUXML returns the effective libvirt <cpu .../> XML snippet based on
// SPARKVE_CPU_MODE (host-passthrough, x86-64-v2-AES, x86-64-v3) and SPARKVE_MODE.
func ResolveGuestCPUXML() string {
	cpu := resolveGuestCPU()
	if cpu.Model != nil {
		return `<cpu mode='` + cpu.Mode + `' match='` + cpu.Match + `'><model fallback='` + cpu.Model.Fallback + `'>` + cpu.Model.Value + `</model></cpu>`
	}
	return `<cpu mode='host-passthrough'/>`
}

type winClockXML struct {
	Offset string        `xml:"offset,attr"`
	Timers []winTimerXML `xml:"timer"`
}

type winTimerXML struct {
	Name    string `xml:"name,attr"`
	Present string `xml:"present,attr"`
}

type winDevXML struct {
	Disks      []winDiskXML   `xml:"disk"`
	Interfaces []winIfaceXML  `xml:"interface"`
	Channels   []winChanXML   `xml:"channel"`
	TPM        *winTPMXML     `xml:"tpm,omitempty"`
	Graphics   winGraphicsXML `xml:"graphics"`
}

type winDiskXML struct {
	Type   string `xml:"type,attr"`
	Device string `xml:"device,attr"`
	Driver struct {
		Name string `xml:"name,attr"`
		Type string `xml:"type,attr"`
	} `xml:"driver"`
	Source struct {
		File string `xml:"file,attr"`
	} `xml:"source"`
	Target struct {
		Dev string `xml:"dev,attr"`
		Bus string `xml:"bus,attr"`
	} `xml:"target"`
}

type winIfaceXML struct {
	Type   string `xml:"type,attr"`
	Source struct {
		Bridge string `xml:"bridge,attr"`
	} `xml:"source"`
	Model struct {
		Type string `xml:"type,attr"`
	} `xml:"model"`
}

type winChanXML struct {
	Type   string `xml:"type,attr"`
	Target struct {
		Type string `xml:"type,attr"`
		Name string `xml:"name,attr"`
	} `xml:"target"`
}

type winTPMXML struct {
	Model   string `xml:"model,attr"`
	Backend struct {
		Type    string `xml:"type,attr"`
		Version string `xml:"version,attr"`
	} `xml:"backend"`
}

type winGraphicsXML struct {
	Type     string `xml:"type,attr"`
	Port     int    `xml:"port,attr"`
	AutoPort string `xml:"autoport,attr"`
	Listen   string `xml:"listen,attr"`
}

// BuildDomainXML validates Windows security guardrails and renders a production libvirt KVM XML definition.
func BuildDomainXML(spec DomainSpec) (string, error) {
	name := strings.TrimSpace(spec.Name)
	if !validWinName.MatchString(name) || strings.Contains(name, "..") {
		return "", errors.New("invalid Windows VM name")
	}
	if spec.VCPUs < 1 || spec.VCPUs > 256 || spec.MemoryMB < 1024 {
		return "", errors.New("invalid Windows vCPU or memory allocation")
	}
	if !strings.HasPrefix(spec.DiskPath, "/") || strings.Contains(spec.DiskPath, "..") {
		return "", errors.New("diskPath must be an absolute path without traversal")
	}
	bridge := strings.TrimSpace(spec.NetworkBridge)
	if !validWinName.MatchString(bridge) {
		return "", errors.New("invalid networkBridge")
	}
	chk, err := Validate(CheckRequest{
		OSID:       spec.OSID,
		UEFI:       true,
		SecureBoot: spec.SecureBoot,
		VTPM2:      spec.VTPM2,
	})
	if err != nil {
		return "", err
	}
	if !chk.Allowed {
		return "", errors.New(strings.Join(chk.Blockers, "; "))
	}

	dom := winDomainXML{
		Type:   "kvm",
		Name:   name,
		Memory: winMemXML{Unit: "MiB", Value: spec.MemoryMB},
		VCPU:   spec.VCPUs,
		SysInfo: &winSysInfoXML{
			Type: "smbios",
			System: winSysInfoSysXML{
				Entries: []winSysInfoEntryXML{
					{Name: "manufacturer", Value: "SparkVE-HyperVisor"},
					{Name: "product", Value: "SparkVE KVM Guest"},
				},
			},
		},
		OS: winOSXML{
			Type:     winOSTypeXML{Arch: "x86_64", Machine: "q35", Value: "hvm"},
			BootMenu: &winBootMenuXML{Enable: "yes", Timeout: 3000},
			SMBIOS:   &winSMBIOSRefXML{Mode: "sysinfo"},
		},
		CPU: resolveGuestCPU(),
		Clock: winClockXML{
			Offset: "localtime",
			Timers: []winTimerXML{
				{Name: "rtc", Present: "yes"},
				{Name: "hpet", Present: "no"},
				{Name: "hypervclock", Present: "yes"},
			},
		},
	}
	if spec.SecureBoot {
		dom.OS.Loader = &winLoadXML{
			ReadOnly: "yes",
			Secure:   "yes",
			Type:     "pflash",
			Path:     "/usr/share/OVMF/OVMF_CODE_4M.secboot.fd",
		}
		dom.OS.NVRAM = "/var/lib/libvirt/qemu/nvram/" + name + "_VARS.fd"
		dom.Features.SMM = &winStateXML{State: "on"}
	} else {
		dom.OS.Loader = &winLoadXML{
			ReadOnly: "yes",
			Type:     "pflash",
			Path:     "/usr/share/OVMF/OVMF_CODE_4M.fd",
		}
	}
	if chk.Requirement.HyperVEnlighten {
		hv := &winHVXML{
			Relaxed:     winStateXML{State: "on"},
			VAPIC:       winStateXML{State: "on"},
			VPIndex:     winStateXML{State: "on"},
			SynIC:       winStateXML{State: "on"},
			STimer:      winStateXML{State: "on"},
			Reset:       winStateXML{State: "on"},
			Frequencies: winStateXML{State: "on"},
		}
		hv.Spinlocks.State = "on"
		hv.Spinlocks.Retries = 8191
		dom.Features.HyperV = hv
	}

	disk := winDiskXML{Type: "file", Device: "disk"}
	disk.Driver.Name = "qemu"
	disk.Driver.Type = "qcow2"
	disk.Source.File = spec.DiskPath
	disk.Target.Dev = "sda"
	if chk.Requirement.RecommendedStorage == "sata" {
		disk.Target.Bus = "sata"
	} else {
		disk.Target.Bus = "scsi"
	}
	dom.Devices.Disks = append(dom.Devices.Disks, disk)

	if iso := strings.TrimSpace(spec.VirtIOWinISO); iso != "" {
		if !strings.HasPrefix(iso, "/") || strings.Contains(iso, "..") || !strings.HasSuffix(strings.ToLower(iso), ".iso") {
			return "", errors.New("virtioWinIso must be an absolute .iso path without traversal")
		}
		cd := winDiskXML{Type: "file", Device: "cdrom"}
		cd.Driver.Name = "qemu"
		cd.Driver.Type = "raw"
		cd.Source.File = iso
		cd.Target.Dev = "sdb"
		cd.Target.Bus = "sata"
		dom.Devices.Disks = append(dom.Devices.Disks, cd)
	}

	iface := winIfaceXML{Type: "bridge"}
	iface.Source.Bridge = bridge
	nic := chk.Requirement.RecommendedNIC
	if nic == "virtio-net-pci" {
		nic = "virtio"
	}
	iface.Model.Type = nic
	dom.Devices.Interfaces = append(dom.Devices.Interfaces, iface)

	qga := winChanXML{Type: "unix"}
	qga.Target.Type = "virtio"
	qga.Target.Name = "org.qemu.guest_agent.0"
	dom.Devices.Channels = append(dom.Devices.Channels, qga)

	if spec.VTPM2 {
		tpm := &winTPMXML{Model: "tpm-crb"}
		tpm.Backend.Type = "emulator"
		tpm.Backend.Version = "2.0"
		dom.Devices.TPM = tpm
	}

	dom.Devices.Graphics = winGraphicsXML{Type: "vnc", Port: -1, AutoPort: "yes", Listen: "127.0.0.1"}

	raw, err := xml.MarshalIndent(dom, "", "  ")
	if err != nil {
		return "", err
	}
	return string(raw), nil
}
