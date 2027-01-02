// Package cluster provides cluster mTLS configuration, CRL validation, and version checks.
package cluster

import (
	"bytes"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	// DefaultPrivateSubnet is the canonical private cluster interconnect CIDR for UFW rules.
	DefaultPrivateSubnet = "10.200.0.96/28"
	// VRRPProtocolNumber is IANA protocol number 112 for keepalived/VRRP.
	VRRPProtocolNumber = 112
	maxTLSFileBytes    = 1 << 20
	crlClockSkewGrace  = 2 * time.Minute
)

// PortRule defines an allowed UFW private-subnet transport rule for cluster control-plane traffic.
type PortRule struct {
	Name      string `json:"name"`
	Protocol  string `json:"protocol"` // "tcp" | "udp" | "vrrp"
	StartPort int    `json:"startPort"`
	EndPort   int    `json:"endPort"`
	ProtoNum  int    `json:"protoNum,omitempty"`
	Subnet    string `json:"subnet"`
	Notes     string `json:"notes,omitempty"`
}

// TLSConfigSpec describes strict TLS 1.3 mTLS, optional CRL revocation, and private-subnet port rules.
type TLSConfigSpec struct {
	CAFile        string     `json:"caFile"`
	CertFile      string     `json:"certFile"`
	KeyFile       string     `json:"keyFile"`
	CRLFile       string     `json:"crlFile,omitempty"`
	ServerName    string     `json:"serverName,omitempty"`
	PrivateSubnet string     `json:"privateSubnet"`
	AllowedPorts  []PortRule `json:"allowedPorts"`
	RequireMTLS   bool       `json:"requireMtls"`
	MinVersion    uint16     `json:"minVersion"`
}

// DefaultClusterPortRules returns the canonical UFW private-subnet rules for SparkVE HA clusters.
func DefaultClusterPortRules(subnet string) ([]PortRule, error) {
	cidr := strings.TrimSpace(subnet)
	if cidr == "" {
		cidr = DefaultPrivateSubnet
	}
	if _, err := parseAllowedSubnet(cidr); err != nil {
		return nil, err
	}
	return []PortRule{
		{Name: "etcd-client-peer", Protocol: "tcp", StartPort: 2379, EndPort: 2380, Subnet: cidr, Notes: "etcd mTLS client (:2379) and peer (:2380)"},
		{Name: "corosync-qnetd", Protocol: "tcp", StartPort: 5403, EndPort: 5403, Subnet: cidr, Notes: "Corosync qnetd/arbiter"},
		{Name: "corosync-knet", Protocol: "udp", StartPort: 5404, EndPort: 5405, Subnet: cidr, Notes: "Corosync knet ring transport"},
		{Name: "postgresql", Protocol: "tcp", StartPort: 5432, EndPort: 5432, Subnet: cidr, Notes: "PostgreSQL HA & streaming replication"},
		{Name: "patroni", Protocol: "tcp", StartPort: 8008, EndPort: 8008, Subnet: cidr, Notes: "Patroni REST API & leader health"},
		{Name: "libvirt-tls", Protocol: "tcp", StartPort: 16514, EndPort: 16514, Subnet: cidr, Notes: "libvirtd mTLS remote socket"},
		{Name: "qemu-migration", Protocol: "tcp", StartPort: 49152, EndPort: 49215, Subnet: cidr, Notes: "QEMU live migration data channels"},
		{Name: "sparkved-api", Protocol: "tcp", StartPort: 8080, EndPort: 8080, Subnet: cidr, Notes: "sparkved API and peer telemetry"},
		{Name: "keepalived-vrrp", Protocol: "vrrp", StartPort: 0, EndPort: 0, ProtoNum: VRRPProtocolNumber, Subnet: cidr, Notes: "VRRP IP protocol 112"},
	}, nil
}

// DefaultTLSConfigSpec constructs a TLS 1.3 mTLS specification bound to DefaultPrivateSubnet.
func DefaultTLSConfigSpec(caFile, certFile, keyFile, crlFile, serverName string) (TLSConfigSpec, error) {
	rules, err := DefaultClusterPortRules(DefaultPrivateSubnet)
	if err != nil {
		return TLSConfigSpec{}, err
	}
	return TLSConfigSpec{
		CAFile:        strings.TrimSpace(caFile),
		CertFile:      strings.TrimSpace(certFile),
		KeyFile:       strings.TrimSpace(keyFile),
		CRLFile:       strings.TrimSpace(crlFile),
		ServerName:    strings.TrimSpace(serverName),
		PrivateSubnet: DefaultPrivateSubnet,
		AllowedPorts:  rules,
		RequireMTLS:   true,
		MinVersion:    tls.VersionTLS13,
	}, nil
}

// Configured reports whether any TLS file field is populated.
func (s TLSConfigSpec) Configured() bool {
	return strings.TrimSpace(s.CAFile) != "" ||
		strings.TrimSpace(s.CertFile) != "" ||
		strings.TrimSpace(s.KeyFile) != "" ||
		strings.TrimSpace(s.CRLFile) != ""
}

// Validate checks TLS file paths, TLS 1.3 floor, private-subnet CIDR, and port rules fail-closed.
func (s TLSConfigSpec) Validate() error {
	subnet := strings.TrimSpace(s.PrivateSubnet)
	if subnet == "" {
		subnet = DefaultPrivateSubnet
	}
	if _, err := parseAllowedSubnet(subnet); err != nil {
		return err
	}
	minVer := s.MinVersion
	if minVer == 0 {
		minVer = tls.VersionTLS13
	}
	if minVer < tls.VersionTLS13 {
		return errors.New("cluster tls: MinVersion must be TLS 1.3 or higher")
	}
	if _, err := validateAbsTLSPath("caFile", s.CAFile, true); err != nil {
		return err
	}
	if s.RequireMTLS {
		if _, err := validateAbsTLSPath("certFile", s.CertFile, true); err != nil {
			return err
		}
		if _, err := validateAbsTLSPath("keyFile", s.KeyFile, true); err != nil {
			return err
		}
	} else {
		if strings.TrimSpace(s.CertFile) != "" || strings.TrimSpace(s.KeyFile) != "" {
			if _, err := validateAbsTLSPath("certFile", s.CertFile, true); err != nil {
				return err
			}
			if _, err := validateAbsTLSPath("keyFile", s.KeyFile, true); err != nil {
				return err
			}
		}
	}
	if strings.TrimSpace(s.CRLFile) != "" {
		if _, err := validateAbsTLSPath("crlFile", s.CRLFile, true); err != nil {
			return err
		}
	}
	for _, r := range s.AllowedPorts {
		if err := validatePortRule(r); err != nil {
			return err
		}
	}
	return nil
}

// AllowsTarget reports whether ip/proto/port is permitted by PrivateSubnet (or loopback) and AllowedPorts.
func (s TLSConfigSpec) AllowsTarget(ip net.IP, proto string, port int) bool {
	if ip == nil {
		return false
	}
	addr, ok := netip.AddrFromSlice(ip)
	if !ok {
		return false
	}
	addr = addr.Unmap()
	subnet := strings.TrimSpace(s.PrivateSubnet)
	if subnet == "" {
		subnet = DefaultPrivateSubnet
	}
	prefix, err := parseAllowedSubnet(subnet)
	if err != nil {
		return false
	}
	if !addr.IsLoopback() && !prefix.Contains(addr) {
		return false
	}
	p := strings.ToLower(strings.TrimSpace(proto))
	for _, r := range s.AllowedPorts {
		if strings.ToLower(strings.TrimSpace(r.Protocol)) != p {
			continue
		}
		if p == "vrrp" {
			if r.ProtoNum == VRRPProtocolNumber && (port == 0 || port == VRRPProtocolNumber) {
				return true
			}
			continue
		}
		if port >= r.StartPort && port <= r.EndPort {
			return true
		}
	}
	return false
}

// BuildTLSConfig loads CA, mTLS key pair, and optional X.509 CRL into a strict TLS 1.3 *tls.Config.
func (s TLSConfigSpec) BuildTLSConfig() (*tls.Config, error) {
	if err := s.Validate(); err != nil {
		return nil, err
	}
	caPath, err := validateAbsTLSPath("caFile", s.CAFile, true)
	if err != nil {
		return nil, err
	}
	caPEM, err := readBoundedRegularFile(caPath, maxTLSFileBytes)
	if err != nil {
		return nil, fmt.Errorf("cluster tls: read CA file: %w", err)
	}
	caPool, caCerts, err := ParseCABundle(caPEM)
	if err != nil {
		return nil, err
	}

	var certs []tls.Certificate
	if strings.TrimSpace(s.CertFile) != "" || strings.TrimSpace(s.KeyFile) != "" {
		certPath, err := validateAbsTLSPath("certFile", s.CertFile, true)
		if err != nil {
			return nil, err
		}
		keyPath, err := validateAbsTLSPath("keyFile", s.KeyFile, true)
		if err != nil {
			return nil, err
		}
		certPEM, err := readBoundedRegularFile(certPath, maxTLSFileBytes)
		if err != nil {
			return nil, fmt.Errorf("cluster tls: read cert file: %w", err)
		}
		keyPEM, err := readBoundedRegularFile(keyPath, maxTLSFileBytes)
		if err != nil {
			return nil, fmt.Errorf("cluster tls: read key file: %w", err)
		}
		pair, err := tls.X509KeyPair(certPEM, keyPEM)
		if err != nil {
			return nil, fmt.Errorf("cluster tls: load key pair: %w", err)
		}
		certs = []tls.Certificate{pair}
	}

	var crls []*x509.RevocationList
	if strings.TrimSpace(s.CRLFile) != "" {
		crlPath, err := validateAbsTLSPath("crlFile", s.CRLFile, true)
		if err != nil {
			return nil, err
		}
		crls, err = LoadCRLsFromFile(crlPath, caCerts)
		if err != nil {
			return nil, err
		}
	}

	minVer := s.MinVersion
	if minVer == 0 {
		minVer = tls.VersionTLS13
	}
	cfg := &tls.Config{
		MinVersion:   minVer,
		RootCAs:      caPool,
		ClientCAs:    caPool,
		Certificates: certs,
		ServerName:   strings.TrimSpace(s.ServerName),
	}
	if s.RequireMTLS {
		cfg.ClientAuth = tls.RequireAndVerifyClientCert
	}
	if len(crls) > 0 {
		crlVerifier := BuildCRLVerifier(crls, time.Now)
		cfg.SessionTicketsDisabled = true
		cfg.ClientSessionCache = nil
		cfg.VerifyConnection = func(cs tls.ConnectionState) error {
			return crlVerifier(nil, cs.VerifiedChains)
		}
	}
	return cfg, nil
}

// ParseCABundle decodes all PEM CERTIFICATE blocks into a cert pool and slice for CRL signature checks.
func ParseCABundle(pemBytes []byte) (*x509.CertPool, []*x509.Certificate, error) {
	pool := x509.NewCertPool()
	var certs []*x509.Certificate
	rest := pemBytes
	for {
		var block *pem.Block
		block, rest = pem.Decode(rest)
		if block == nil {
			break
		}
		if block.Type != "CERTIFICATE" {
			continue
		}
		cert, err := x509.ParseCertificate(block.Bytes)
		if err != nil {
			return nil, nil, fmt.Errorf("cluster tls: parse CA certificate: %w", err)
		}
		pool.AddCert(cert)
		certs = append(certs, cert)
	}
	if len(certs) == 0 {
		return nil, nil, errors.New("cluster tls: CA bundle contains no certificates")
	}
	return pool, certs, nil
}

// LoadCRLsFromFile parses PEM-encoded X.509 CRLs from path via os.OpenRoot and verifies
// each CRL signature against issuers and freshness fail-closed.
func LoadCRLsFromFile(path string, issuers []*x509.Certificate) ([]*x509.RevocationList, error) {
	clean, err := validateAbsTLSPath("crlFile", path, true)
	if err != nil {
		return nil, err
	}
	raw, err := readBoundedRegularFile(clean, maxTLSFileBytes)
	if err != nil {
		return nil, fmt.Errorf("cluster tls: read CRL file: %w", err)
	}
	return ParseAndVerifyCRLs(raw, issuers, time.Now().UTC())
}

// ParseAndVerifyCRLs parses one or more PEM X509 CRL blocks and checks issuer signature and expiry.
func ParseAndVerifyCRLs(pemBytes []byte, issuers []*x509.Certificate, now time.Time) ([]*x509.RevocationList, error) {
	var crls []*x509.RevocationList
	rest := pemBytes
	for {
		var block *pem.Block
		block, rest = pem.Decode(rest)
		if block == nil {
			break
		}
		if block.Type != "X509 CRL" {
			continue
		}
		crl, err := x509.ParseRevocationList(block.Bytes)
		if err != nil {
			return nil, fmt.Errorf("cluster tls: parse X.509 CRL: %w", err)
		}
		if len(issuers) == 0 {
			return nil, errors.New("cluster tls: no CA issuers supplied to verify CRL signature")
		}
		trusted := false
		for _, issuer := range issuers {
			if crl.CheckSignatureFrom(issuer) == nil {
				trusted = true
				break
			}
		}
		if !trusted {
			return nil, errors.New("cluster tls: CRL signature not trusted by configured CA bundle")
		}
		if !crl.ThisUpdate.IsZero() && now.Add(crlClockSkewGrace).Before(crl.ThisUpdate) {
			return nil, fmt.Errorf("cluster tls: CRL is not yet valid (thisUpdate %s)", crl.ThisUpdate.UTC().Format(time.RFC3339))
		}
		if !crl.NextUpdate.IsZero() && now.After(crl.NextUpdate) {
			return nil, fmt.Errorf("cluster tls: CRL expired at %s", crl.NextUpdate.UTC().Format(time.RFC3339))
		}
		crls = append(crls, crl)
	}
	if len(crls) == 0 {
		return nil, errors.New("cluster tls: CRL file contains no X509 CRL blocks")
	}
	return crls, nil
}

// BuildCRLVerifier returns a tls.Config.VerifyPeerCertificate callback that checks every verified
// chain for revoked certificates and CRL expiry (fail-closed).
func BuildCRLVerifier(crls []*x509.RevocationList, nowFn func() time.Time) func([][]byte, [][]*x509.Certificate) error {
	if nowFn == nil {
		nowFn = time.Now
	}
	snapshot := append([]*x509.RevocationList(nil), crls...)
	return func(_ [][]byte, verifiedChains [][]*x509.Certificate) error {
		if len(verifiedChains) == 0 {
			return errors.New("cluster tls: peer certificate chain missing for CRL verification")
		}
		now := nowFn().UTC()
		var lastErr error
		for _, chain := range verifiedChains {
			err := verifyChainAgainstCRLs(chain, snapshot, now)
			if err == nil {
				return nil
			}
			lastErr = err
		}
		return lastErr
	}
}

// CheckCRL verifies a single certificate against crls using issuer for signature matching.
func CheckCRL(cert, issuer *x509.Certificate, crls []*x509.RevocationList, now time.Time) error {
	if cert == nil {
		return errors.New("cluster tls: nil certificate")
	}
	for _, crl := range crls {
		if !crl.NextUpdate.IsZero() && now.After(crl.NextUpdate) {
			return fmt.Errorf("cluster tls: CRL expired at %s", crl.NextUpdate.UTC().Format(time.RFC3339))
		}
		if issuer != nil {
			if crl.CheckSignatureFrom(issuer) != nil {
				continue
			}
		} else if !bytes.Equal(crl.RawIssuer, cert.RawIssuer) {
			continue
		}
		for _, entry := range crl.RevokedCertificateEntries {
			if entry.SerialNumber != nil && entry.SerialNumber.Cmp(cert.SerialNumber) == 0 {
				return fmt.Errorf("cluster tls: certificate serial %s is revoked", cert.SerialNumber.Text(16))
			}
		}
	}
	return nil
}

func verifyChainAgainstCRLs(chain []*x509.Certificate, crls []*x509.RevocationList, now time.Time) error {
	if len(chain) == 0 {
		return errors.New("cluster tls: empty verified certificate chain")
	}
	if len(chain) == 1 {
		return CheckCRL(chain[0], nil, crls, now)
	}
	for i := 0; i < len(chain)-1; i++ {
		if err := CheckCRL(chain[i], chain[i+1], crls, now); err != nil {
			return err
		}
	}
	return nil
}

func parseAllowedSubnet(cidr string) (netip.Prefix, error) {
	prefix, err := netip.ParsePrefix(strings.TrimSpace(cidr))
	if err != nil {
		return netip.Prefix{}, fmt.Errorf("cluster tls: invalid private subnet %q: %w", cidr, err)
	}
	prefix = prefix.Masked()
	addr := prefix.Addr().Unmap()
	if prefix.Bits() == 0 || (!addr.IsPrivate() && !addr.IsLoopback()) {
		return netip.Prefix{}, fmt.Errorf("cluster tls: subnet %q must be a bounded RFC1918/ULA/loopback CIDR", cidr)
	}
	return prefix, nil
}

func validatePortRule(r PortRule) error {
	p := strings.ToLower(strings.TrimSpace(r.Protocol))
	switch p {
	case "tcp", "udp":
		if r.StartPort < 1 || r.EndPort > 65535 || r.StartPort > r.EndPort {
			return fmt.Errorf("cluster tls: invalid port range %d-%d for %s", r.StartPort, r.EndPort, r.Name)
		}
	case "vrrp":
		if r.ProtoNum != VRRPProtocolNumber {
			return fmt.Errorf("cluster tls: VRRP rule %q must specify protoNum %d", r.Name, VRRPProtocolNumber)
		}
	default:
		return fmt.Errorf("cluster tls: unsupported protocol %q for rule %q", r.Protocol, r.Name)
	}
	if strings.TrimSpace(r.Subnet) != "" {
		if _, err := parseAllowedSubnet(r.Subnet); err != nil {
			return err
		}
	}
	return nil
}

func validateAbsTLSPath(field, raw string, required bool) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		if required {
			return "", fmt.Errorf("cluster tls: %s is required", field)
		}
		return "", nil
	}
	if strings.ContainsRune(s, 0) {
		return "", fmt.Errorf("cluster tls: %s contains NUL byte", field)
	}
	if strings.Contains(s, "..") {
		return "", fmt.Errorf("cluster tls: %s must not contain path traversal", field)
	}
	cleaned := filepath.Clean(s)
	if !filepath.IsAbs(cleaned) {
		return "", fmt.Errorf("cluster tls: %s must be an absolute path", field)
	}
	return cleaned, nil
}

func readBoundedRegularFile(cleanAbs string, maxBytes int64) ([]byte, error) {
	root, err := os.OpenRoot(filepath.Dir(cleanAbs))
	if err != nil {
		return nil, err
	}
	defer func() { _ = root.Close() }()
	f, err := root.Open(filepath.Base(cleanAbs))
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("path must refer to a regular file")
	}
	data, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > maxBytes {
		return nil, fmt.Errorf("file exceeds %d byte limit", maxBytes)
	}
	return data, nil
}
