// Package pki — CA loader, CSR signature verifier/signer, and serial normalization for mTLS enrollment (AGENT-02 / IAM-04).
package pki

import (
	"crypto/ecdsa"
	"crypto/rand"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	maxCSRPEMBytes = 16 * 1024
	minLeafTTL     = time.Hour
	maxLeafTTL     = 90 * 24 * time.Hour
)

// SignedNodeCert holds an issued leaf certificate bundle produced from a verified node CSR.
type SignedNodeCert struct {
	CertPEM   string    `json:"certPem"`
	CACertPEM string    `json:"caCertPem"`
	Serial    string    `json:"serial"`
	SubjectCN string    `json:"subjectCn"`
	ExpiresAt time.Time `json:"expiresAt"`
}

func readAbsolutePEM(p string) ([]byte, error) {
	cleaned := filepath.Clean(strings.TrimSpace(p))
	if !filepath.IsAbs(cleaned) || strings.Contains(cleaned, "..") {
		return nil, errors.New("path must be absolute without traversal")
	}
	dir := filepath.Dir(cleaned)
	base := filepath.Base(cleaned)
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer func() { _ = root.Close() }()
	return root.ReadFile(base)
}

// LoadRootCA loads an ECDSA P-256 certificate authority certificate and private key from absolute paths.
func LoadRootCA(certPath, keyPath string) (*RootCA, error) {
	certPEM, err := readAbsolutePEM(certPath)
	if err != nil {
		return nil, err
	}
	keyPEM, err := readAbsolutePEM(keyPath)
	if err != nil {
		return nil, err
	}
	certBlock, _ := pem.Decode(certPEM)
	if certBlock == nil || certBlock.Type != "CERTIFICATE" {
		return nil, errors.New("invalid CA certificate PEM")
	}
	caCert, err := x509.ParseCertificate(certBlock.Bytes)
	if err != nil || !caCert.IsCA {
		return nil, errors.New("certificate is not a valid CA")
	}
	keyBlock, _ := pem.Decode(keyPEM)
	if keyBlock == nil {
		return nil, errors.New("invalid CA private key PEM")
	}
	var ecKey *ecdsa.PrivateKey
	if parsed, ecErr := x509.ParseECPrivateKey(keyBlock.Bytes); ecErr == nil {
		ecKey = parsed
	} else if parsed8, p8Err := x509.ParsePKCS8PrivateKey(keyBlock.Bytes); p8Err == nil {
		k, ok := parsed8.(*ecdsa.PrivateKey)
		if !ok {
			return nil, errors.New("CA private key must be ECDSA")
		}
		ecKey = k
	} else {
		return nil, errors.New("unsupported CA private key encoding")
	}
	return &RootCA{
		Cert:    caCert,
		CertPEM: certPEM,
		Key:     ecKey,
		Revoked: make(map[string]bool),
	}, nil
}

// NormalizeSerial validates and lowercases a hexadecimal certificate serial number.
func NormalizeSerial(raw string) (*big.Int, string, error) {
	clean := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(raw)), "0x")
	clean = strings.ReplaceAll(clean, ":", "")
	if clean == "" || len(clean) > 64 {
		return nil, "", errors.New("invalid certificate serial")
	}
	if _, err := hex.DecodeString(clean); err != nil && len(clean)%2 == 0 {
		return nil, "", errors.New("certificate serial must be hexadecimal")
	}
	val := new(big.Int)
	if _, ok := val.SetString(clean, 16); !ok || val.Sign() <= 0 {
		return nil, "", errors.New("certificate serial must be positive hex")
	}
	return val, val.Text(16), nil
}

// SignOptions constrains optional SANs accepted when signing a node enrollment CSR.
type SignOptions struct {
	AllowedIPs []net.IP
}

func isDisallowedCSRIP(addr netip.Addr) bool {
	return addr.IsUnspecified() ||
		addr.IsLoopback() ||
		addr.IsLinkLocalUnicast() ||
		addr.IsLinkLocalMulticast() ||
		addr.IsMulticast()
}

// ValidateCSRIPAddresses verifies CSR IP SANs against an explicit per-node allowlist,
// rejecting loopback, link-local, unspecified, multicast, and unallowlisted addresses.
func ValidateCSRIPAddresses(ips []net.IP, allowed []net.IP) ([]net.IP, error) {
	if len(ips) == 0 {
		return nil, nil
	}
	if len(allowed) == 0 {
		return nil, errors.New("CSR IP SANs are disallowed unless explicitly allowlisted for the node")
	}
	allowSet := make(map[netip.Addr]struct{}, len(allowed))
	for _, a := range allowed {
		addr, ok := netip.AddrFromSlice(a)
		if !ok || !addr.IsValid() {
			continue
		}
		addr = addr.Unmap()
		if isDisallowedCSRIP(addr) {
			continue
		}
		allowSet[addr] = struct{}{}
	}
	if len(allowSet) == 0 {
		return nil, errors.New("CSR IP SANs are disallowed: no permitted allowlist addresses configured")
	}
	out := make([]net.IP, 0, len(ips))
	for _, raw := range ips {
		addr, ok := netip.AddrFromSlice(raw)
		if !ok || !addr.IsValid() {
			return nil, errors.New("CSR contains invalid IP SAN")
		}
		addr = addr.Unmap()
		if isDisallowedCSRIP(addr) {
			return nil, fmt.Errorf("CSR IP SAN %s is disallowed", addr.String())
		}
		if _, ok := allowSet[addr]; !ok {
			return nil, fmt.Errorf("CSR IP SAN %s is not allowed for this node", addr.String())
		}
		out = append(out, net.IP(addr.AsSlice()))
	}
	return out, nil
}

// SignNodeCSR verifies a PEM-encoded PKCS#10 CSR and signs a bounded leaf mTLS certificate.
// IP SANs are rejected by default; use SignNodeCSRWithOptions with an explicit node allowlist to permit them.
func (ca *RootCA) SignNodeCSR(csrPEM []byte, validFor time.Duration) (SignedNodeCert, error) {
	return ca.SignNodeCSRWithOptions(csrPEM, validFor, SignOptions{})
}

// SignNodeCSRWithOptions verifies a PEM-encoded PKCS#10 CSR, enforces IP SAN allowlisting via opts,
// and signs a bounded leaf mTLS certificate.
func (ca *RootCA) SignNodeCSRWithOptions(csrPEM []byte, validFor time.Duration, opts SignOptions) (SignedNodeCert, error) {
	if ca == nil || ca.Cert == nil || ca.Key == nil {
		return SignedNodeCert{}, errors.New("root CA not initialized")
	}
	if len(csrPEM) == 0 || len(csrPEM) > maxCSRPEMBytes {
		return SignedNodeCert{}, errors.New("invalid CSR PEM size")
	}
	block, _ := pem.Decode(csrPEM)
	if block == nil || block.Type != "CERTIFICATE REQUEST" {
		return SignedNodeCert{}, errors.New("invalid PEM CERTIFICATE REQUEST block")
	}
	csr, err := x509.ParseCertificateRequest(block.Bytes)
	if err != nil {
		return SignedNodeCert{}, errors.New("malformed certificate request")
	}
	if err := csr.CheckSignature(); err != nil {
		return SignedNodeCert{}, errors.New("CSR signature verification failed")
	}
	cn := strings.TrimSpace(csr.Subject.CommonName)
	if cn == "" || strings.Contains(cn, "*") || strings.ContainsAny(cn, "\r\n\x00 ") {
		return SignedNodeCert{}, errors.New("CSR common name invalid or wildcard disallowed")
	}
	for _, dns := range csr.DNSNames {
		if strings.TrimSpace(dns) == "" || strings.Contains(dns, "*") || strings.ContainsAny(dns, "\r\n\x00 ") {
			return SignedNodeCert{}, errors.New("CSR DNS SAN invalid or wildcard disallowed")
		}
	}
	validatedIPs, err := ValidateCSRIPAddresses(csr.IPAddresses, opts.AllowedIPs)
	if err != nil {
		return SignedNodeCert{}, err
	}
	if validFor < minLeafTTL {
		validFor = 24 * time.Hour
	}
	if validFor > maxLeafTTL {
		validFor = maxLeafTTL
	}
	serial, err := randomSerial()
	if err != nil {
		return SignedNodeCert{}, err
	}
	now := time.Now().UTC()
	exp := now.Add(validFor)
	tmpl := &x509.Certificate{
		SerialNumber: serial,
		Subject:      csr.Subject,
		NotBefore:    now.Add(-5 * time.Minute),
		NotAfter:     exp,
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth, x509.ExtKeyUsageClientAuth},
		DNSNames:     csr.DNSNames,
		IPAddresses:  validatedIPs,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, ca.Cert, csr.PublicKey, ca.Key)
	if err != nil {
		return SignedNodeCert{}, err
	}
	leafPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	return SignedNodeCert{
		CertPEM:   string(leafPEM),
		CACertPEM: string(ca.CertPEM),
		Serial:    serial.Text(16),
		SubjectCN: cn,
		ExpiresAt: exp,
	}, nil
}
