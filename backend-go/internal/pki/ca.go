// Package pki implements a self-contained P-256 ECDSA root CA, node certificate issuance,
// serial revocation checks, and strict TLS 1.3 mTLS configuration (IAM-04 / AGENT-02).
package pki

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net"
	"sync"
	"time"
)

// RootCA holds an ECDSA P-256 certificate authority and its revoked serial registry.
type RootCA struct {
	mu      sync.RWMutex
	Cert    *x509.Certificate
	CertPEM []byte
	Key     *ecdsa.PrivateKey
	Revoked map[string]bool
}

// NewRootCA generates a fresh self-signed ECDSA P-256 certificate authority valid for validFor.
func NewRootCA(commonName string, validFor time.Duration) (*RootCA, error) {
	if validFor <= 0 {
		validFor = 5 * 365 * 24 * time.Hour
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	serial, err := randomSerial()
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	tmpl := &x509.Certificate{
		SerialNumber:          serial,
		Subject:               pkix.Name{CommonName: commonName, Organization: []string{"SparkVE"}},
		NotBefore:             now.Add(-5 * time.Minute),
		NotAfter:              now.Add(validFor),
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
		BasicConstraintsValid: true,
		IsCA:                  true,
		MaxPathLenZero:        true,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		return nil, err
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		return nil, err
	}
	return &RootCA{
		Cert:    cert,
		CertPEM: pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}),
		Key:     key,
		Revoked: make(map[string]bool),
	}, nil
}

// IssueNodeCert signs a short-lived mTLS client/server certificate bound to dnsNames and ips.
func (ca *RootCA) IssueNodeCert(nodeCN string, dnsNames []string, ips []net.IP, validFor time.Duration) (tls.Certificate, *x509.Certificate, error) {
	if ca == nil || ca.Cert == nil || ca.Key == nil {
		return tls.Certificate{}, nil, errors.New("root CA not initialized")
	}
	if validFor <= 0 {
		validFor = 90 * 24 * time.Hour
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return tls.Certificate{}, nil, err
	}
	serial, err := randomSerial()
	if err != nil {
		return tls.Certificate{}, nil, err
	}
	now := time.Now().UTC()
	tmpl := &x509.Certificate{
		SerialNumber: serial,
		Subject:      pkix.Name{CommonName: nodeCN, Organization: []string{"SparkVE"}},
		NotBefore:    now.Add(-5 * time.Minute),
		NotAfter:     now.Add(validFor),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth, x509.ExtKeyUsageClientAuth},
		DNSNames:     dnsNames,
		IPAddresses:  ips,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, ca.Cert, &key.PublicKey, ca.Key)
	if err != nil {
		return tls.Certificate{}, nil, err
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		return tls.Certificate{}, nil, err
	}
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return tls.Certificate{}, nil, err
	}
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})
	pair, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		return tls.Certificate{}, nil, err
	}
	return pair, cert, nil
}

// Revoke adds a certificate serial number to the in-memory revocation registry.
func (ca *RootCA) Revoke(serial *big.Int) {
	if ca == nil || serial == nil {
		return
	}
	ca.mu.Lock()
	defer ca.mu.Unlock()
	if ca.Revoked == nil {
		ca.Revoked = make(map[string]bool)
	}
	ca.Revoked[serial.Text(16)] = true
}

// SetRevokedSerials merges revoked hex serial entries (revoked=true) under the CA mutex.
func (ca *RootCA) SetRevokedSerials(serials map[string]bool) {
	if ca == nil {
		return
	}
	ca.mu.Lock()
	defer ca.mu.Unlock()
	if ca.Revoked == nil {
		ca.Revoked = make(map[string]bool, len(serials))
	}
	for serial, revoked := range serials {
		if revoked {
			ca.Revoked[serial] = true
		}
	}
}

// IsRevoked reports whether cert's serial number has been revoked.
func (ca *RootCA) IsRevoked(cert *x509.Certificate) bool {
	if ca == nil || cert == nil || cert.SerialNumber == nil {
		return false
	}
	ca.mu.RLock()
	defer ca.mu.RUnlock()
	return ca.Revoked[cert.SerialNumber.Text(16)]
}

// ServerMTLSConfig returns a strict TLS 1.3 mutual-TLS server configuration checking revocation.
func (ca *RootCA) ServerMTLSConfig(serverCert tls.Certificate) (*tls.Config, error) {
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(ca.CertPEM) {
		return nil, errors.New("failed to load CA cert into pool")
	}
	return &tls.Config{
		MinVersion:             tls.VersionTLS13,
		SessionTicketsDisabled: true,
		Certificates:           []tls.Certificate{serverCert},
		ClientCAs:              pool,
		ClientAuth:             tls.RequireAndVerifyClientCert,
		VerifyConnection: func(cs tls.ConnectionState) error {
			if len(cs.VerifiedChains) == 0 || len(cs.VerifiedChains[0]) == 0 {
				return errors.New("missing verified peer certificate chain")
			}
			if ca.IsRevoked(cs.VerifiedChains[0][0]) {
				return fmt.Errorf("peer certificate serial %s is revoked", cs.VerifiedChains[0][0].SerialNumber.Text(16))
			}
			return nil
		},
	}, nil
}

func randomSerial() (*big.Int, error) {
	limit := new(big.Int).Lsh(big.NewInt(1), 128)
	return rand.Int(rand.Reader, limit)
}
