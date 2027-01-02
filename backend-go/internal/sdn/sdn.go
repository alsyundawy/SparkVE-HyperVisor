// Package sdn generates validated OVS, VXLAN, FRR EVPN, WireGuard, nftables SG, and dnsmasq configs without CRLF injection.
package sdn

import (
	"errors"
	"fmt"
	"net/netip"
	"regexp"
	"strings"
)

var (
	validName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,14}$`)
	validFQDN = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9.-]{0,252}$`)
)

// VXLANSpec describes an overlay VXLAN bridge tunnel.
type VXLANSpec struct {
	BridgeName string `json:"bridgeName"`
	VXLANDev   string `json:"vxlanDev"`
	VNI        int    `json:"vni"`
	LocalIP    string `json:"localIp"`
	RemoteIP   string `json:"remoteIp"`
	MTU        int    `json:"mtu"`
}

// RenderOVSVXLAN returns deterministic ovs-vsctl argv lists (never executed via shell).
func RenderOVSVXLAN(spec VXLANSpec) ([][]string, error) {
	if !validName.MatchString(spec.BridgeName) || !validName.MatchString(spec.VXLANDev) {
		return nil, errors.New("invalid bridge or vxlan device name")
	}
	if spec.VNI < 1 || spec.VNI > 16_777_215 {
		return nil, errors.New("vni must be between 1 and 16777215")
	}
	localAddr, err := netip.ParseAddr(strings.TrimSpace(spec.LocalIP))
	if err != nil {
		return nil, errors.New("invalid localIp")
	}
	remoteAddr, err := netip.ParseAddr(strings.TrimSpace(spec.RemoteIP))
	if err != nil || localAddr.Is4() != remoteAddr.Is4() {
		return nil, errors.New("invalid remoteIp or address family mismatch")
	}
	mtu := spec.MTU
	if mtu == 0 {
		mtu = 1450
	}
	if mtu < 1280 || mtu > 9216 {
		return nil, errors.New("mtu must be between 1280 and 9216")
	}
	return [][]string{
		{"ovs-vsctl", "--may-exist", "add-br", spec.BridgeName},
		{"ovs-vsctl", "--may-exist", "add-port", spec.BridgeName, spec.VXLANDev, "--", "set", "interface", spec.VXLANDev, "type=vxlan",
			fmt.Sprintf("options:key=%d", spec.VNI),
			"options:local_ip=" + localAddr.String(),
			"options:remote_ip=" + remoteAddr.String(),
			fmt.Sprintf("mtu_request=%d", mtu),
		},
	}, nil
}

// EVPNBGPSpec describes an FRR BGP EVPN stanza.
type EVPNBGPSpec struct {
	ASN       uint32   `json:"asn"`
	RouterID  string   `json:"routerId"`
	Neighbors []string `json:"neighbors"`
}

// RenderFRREVPN generates a validated FRR EVPN configuration preview.
func RenderFRREVPN(spec EVPNBGPSpec) (string, error) {
	if spec.ASN == 0 {
		return "", errors.New("asn must be positive")
	}
	rid, err := netip.ParseAddr(strings.TrimSpace(spec.RouterID))
	if err != nil || !rid.Is4() {
		return "", errors.New("routerId must be IPv4")
	}
	if len(spec.Neighbors) == 0 {
		return "", errors.New("at least one BGP neighbor required")
	}
	var b strings.Builder
	_, _ = fmt.Fprintf(&b, "router bgp %d\n bgp router-id %s\n no bgp ebgp-requires-policy\n", spec.ASN, rid.String())
	for _, raw := range spec.Neighbors {
		n, err := netip.ParseAddr(strings.TrimSpace(raw))
		if err != nil {
			return "", errors.New("invalid BGP neighbor ip")
		}
		_, _ = fmt.Fprintf(&b, " neighbor %s remote-as %d\n", n.String(), spec.ASN)
	}
	b.WriteString(" address-family l2vpn evpn\n")
	for _, raw := range spec.Neighbors {
		n, _ := netip.ParseAddr(strings.TrimSpace(raw))
		_, _ = fmt.Fprintf(&b, "  neighbor %s activate\n", n.String())
	}
	b.WriteString("  advertise-all-vni\n exit-address-family\n")
	return b.String(), nil
}

// WireGuardSpec references private keys strictly via secretRef (never plaintext keys).
type WireGuardSpec struct {
	Interface        string `json:"interface"`
	AddressCIDR      string `json:"addressCidr"`
	ListenPort       int    `json:"listenPort"`
	PrivateSecretRef string `json:"privateSecretRef"`
}

// ValidateWireGuard enforces secretRef-only private keys and strict CIDR/port bounds.
func ValidateWireGuard(spec WireGuardSpec) error {
	if !validName.MatchString(spec.Interface) {
		return errors.New("invalid wireguard interface name")
	}
	if _, err := netip.ParsePrefix(strings.TrimSpace(spec.AddressCIDR)); err != nil {
		return errors.New("invalid wireguard addressCidr")
	}
	if spec.ListenPort < 1 || spec.ListenPort > 65535 {
		return errors.New("listenPort must be 1..65535")
	}
	if !strings.HasPrefix(spec.PrivateSecretRef, "env:") && !strings.HasPrefix(spec.PrivateSecretRef, "vault:") {
		return errors.New("privateSecretRef must use env: or vault: scheme")
	}
	return nil
}

// DHCPDualStackSpec defines an IPv4/IPv6 dnsmasq lease scope.
type DHCPDualStackSpec struct {
	Interface string `json:"interface"`
	Domain    string `json:"domain"`
	IPv4Start string `json:"ipv4Start"`
	IPv4End   string `json:"ipv4End"`
	IPv6Start string `json:"ipv6Start,omitempty"`
	IPv6End   string `json:"ipv6End,omitempty"`
	LeaseTime string `json:"leaseTime"`
}

// RenderDnsmasqDualStack outputs a validated dnsmasq configuration snippet (appliedToHost: false).
func RenderDnsmasqDualStack(spec DHCPDualStackSpec) (string, error) {
	if !validName.MatchString(spec.Interface) {
		return "", errors.New("invalid dhcp interface")
	}
	if spec.Domain != "" && !validFQDN.MatchString(spec.Domain) {
		return "", errors.New("invalid dhcp domain")
	}
	s4, err := netip.ParseAddr(strings.TrimSpace(spec.IPv4Start))
	if err != nil || !s4.Is4() {
		return "", errors.New("invalid ipv4Start")
	}
	e4, err := netip.ParseAddr(strings.TrimSpace(spec.IPv4End))
	if err != nil || !e4.Is4() || e4.Compare(s4) < 0 {
		return "", errors.New("invalid ipv4End")
	}
	lease := strings.TrimSpace(spec.LeaseTime)
	if lease == "" {
		lease = "12h"
	}
	if strings.ContainsAny(lease, "\r\n, ") {
		return "", errors.New("invalid leaseTime")
	}
	var b strings.Builder
	_, _ = fmt.Fprintf(&b, "interface=%s\nbind-interfaces\n", spec.Interface)
	if spec.Domain != "" {
		_, _ = fmt.Fprintf(&b, "domain=%s\n", spec.Domain)
	}
	_, _ = fmt.Fprintf(&b, "dhcp-range=%s,%s,%s\n", s4.String(), e4.String(), lease)
	if strings.TrimSpace(spec.IPv6Start) != "" || strings.TrimSpace(spec.IPv6End) != "" {
		s6, err1 := netip.ParseAddr(strings.TrimSpace(spec.IPv6Start))
		e6, err2 := netip.ParseAddr(strings.TrimSpace(spec.IPv6End))
		if err1 != nil || err2 != nil || !s6.Is6() || !e6.Is6() || e6.Compare(s6) < 0 {
			return "", errors.New("invalid ipv6 range")
		}
		_, _ = fmt.Fprintf(&b, "dhcp-range=%s,%s,%s\n", s6.String(), e6.String(), lease)
	}
	return b.String(), nil
}
