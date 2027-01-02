// Package cloudinit generates validated NoCloud user-data, meta-data, and network-config v2 documents.
package cloudinit

import (
	"errors"
	"fmt"
	"net/netip"
	"regexp"
	"strings"
)

var (
	validHostname = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9-]{0,62}$`)
	validUser     = regexp.MustCompile(`^[a-z_][a-z0-9_-]{0,31}$`)
	validSSHKey   = regexp.MustCompile(`^(ssh-ed25519|ssh-rsa|ecdsa-sha2-nistp256)\s+[A-Za-z0-9+/=]{20,}(\s+[A-Za-z0-9._@:-]{1,64})?$`)
)

// Spec defines validated NoCloud seed parameters.
type Spec struct {
	InstanceID    string   `json:"instanceId"`
	Hostname      string   `json:"hostname"`
	Username      string   `json:"username"`
	SSHPublicKeys []string `json:"sshPublicKeys"`
	Packages      []string `json:"packages"`
	InstallQGA    bool     `json:"installQga"`
	IPv4CIDR      string   `json:"ipv4Cidr,omitempty"`
	IPv4Gateway   string   `json:"ipv4Gateway,omitempty"`
	Nameservers   []string `json:"nameservers,omitempty"`
}

// SeedBundle holds rendered NoCloud seed files.
type SeedBundle struct {
	MetaData      string `json:"metaData"`
	UserData      string `json:"userData"`
	NetworkConfig string `json:"networkConfig"`
}

func hasControlChars(s string) bool {
	return strings.ContainsAny(s, "\r\n\x00")
}

// Render validates spec and produces deterministic NoCloud YAML files free of CRLF injection.
func Render(spec Spec) (SeedBundle, error) {
	if strings.TrimSpace(spec.InstanceID) == "" || hasControlChars(spec.InstanceID) {
		return SeedBundle{}, errors.New("invalid instanceId")
	}
	if !validHostname.MatchString(spec.Hostname) {
		return SeedBundle{}, errors.New("invalid hostname")
	}
	user := strings.TrimSpace(spec.Username)
	if user == "" {
		user = "debian"
	}
	if !validUser.MatchString(user) {
		return SeedBundle{}, errors.New("invalid username")
	}
	for _, k := range spec.SSHPublicKeys {
		k = strings.TrimSpace(k)
		if hasControlChars(k) || !validSSHKey.MatchString(k) {
			return SeedBundle{}, errors.New("invalid ssh public key format")
		}
	}
	var meta strings.Builder
	_, _ = fmt.Fprintf(&meta, "instance-id: %s\nlocal-hostname: %s\n", spec.InstanceID, spec.Hostname)

	var ud strings.Builder
	ud.WriteString("#cloud-config\n")
	_, _ = fmt.Fprintf(&ud, "hostname: %s\n", spec.Hostname)
	_, _ = fmt.Fprintf(&ud, "users:\n  - name: %s\n    groups: [sudo]\n    shell: /bin/bash\n    sudo: ['ALL=(ALL) NOPASSWD:ALL']\n", user)
	if len(spec.SSHPublicKeys) > 0 {
		ud.WriteString("    ssh_authorized_keys:\n")
		for _, k := range spec.SSHPublicKeys {
			_, _ = fmt.Fprintf(&ud, "      - %s\n", strings.TrimSpace(k))
		}
	}
	pkgs := make([]string, 0, len(spec.Packages)+1)
	if spec.InstallQGA {
		pkgs = append(pkgs, "qemu-guest-agent")
	}
	validPkg := regexp.MustCompile(`^[a-z0-9][a-z0-9+.-]{0,63}$`)
	for _, p := range spec.Packages {
		p = strings.TrimSpace(p)
		if !validPkg.MatchString(p) {
			return SeedBundle{}, errors.New("invalid package name")
		}
		pkgs = append(pkgs, p)
	}
	if len(pkgs) > 0 {
		ud.WriteString("packages:\n")
		for _, p := range pkgs {
			_, _ = fmt.Fprintf(&ud, "  - %s\n", p)
		}
	}
	if spec.InstallQGA {
		ud.WriteString("runcmd:\n  - [systemctl, enable, --now, qemu-guest-agent]\n")
	}

	var netCfg strings.Builder
	netCfg.WriteString("version: 2\nethernets:\n  ens3:\n")
	if strings.TrimSpace(spec.IPv4CIDR) == "" {
		netCfg.WriteString("    dhcp4: true\n")
	} else {
		pfx, err := netip.ParsePrefix(strings.TrimSpace(spec.IPv4CIDR))
		if err != nil || !pfx.Addr().Is4() {
			return SeedBundle{}, errors.New("invalid ipv4Cidr")
		}
		_, _ = fmt.Fprintf(&netCfg, "    dhcp4: false\n    addresses:\n      - %s\n", pfx.String())
		if gw := strings.TrimSpace(spec.IPv4Gateway); gw != "" {
			addr, err := netip.ParseAddr(gw)
			if err != nil || !addr.Is4() {
				return SeedBundle{}, errors.New("invalid ipv4Gateway")
			}
			_, _ = fmt.Fprintf(&netCfg, "    routes:\n      - to: default\n        via: %s\n", addr.String())
		}
		if len(spec.Nameservers) > 0 {
			netCfg.WriteString("    nameservers:\n      addresses:\n")
			for _, ns := range spec.Nameservers {
				addr, err := netip.ParseAddr(strings.TrimSpace(ns))
				if err != nil {
					return SeedBundle{}, errors.New("invalid nameserver address")
				}
				_, _ = fmt.Fprintf(&netCfg, "        - %s\n", addr.String())
			}
		}
	}

	return SeedBundle{
		MetaData:      meta.String(),
		UserData:      ud.String(),
		NetworkConfig: netCfg.String(),
	}, nil
}
