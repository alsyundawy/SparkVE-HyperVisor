// Package pki — file-backed persistent certificate revocation list (CRL) registry (AGENT-02 / IAM-04).
package pki

import (
	"crypto/rand"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const (
	crlFileName     = "revoked-serials.json"
	x509CRLFileName = "ca.crl.pem"
)

func cleanStateDir(stateDir string) (string, error) {
	cleaned := filepath.Clean(strings.TrimSpace(stateDir))
	if cleaned == "" || !filepath.IsAbs(cleaned) || strings.Contains(cleaned, "..") {
		return "", errors.New("state dir must be absolute without traversal")
	}
	return cleaned, nil
}

// LoadRevokedSerials reads persisted revoked hex serials from stateDir via os.OpenRoot.
func LoadRevokedSerials(stateDir string) (map[string]bool, error) {
	out := make(map[string]bool)
	cleaned, err := cleanStateDir(stateDir)
	if err != nil {
		return out, err
	}
	root, err := os.OpenRoot(cleaned)
	if err != nil {
		return out, nil
	}
	defer func() { _ = root.Close() }()
	raw, err := root.ReadFile(crlFileName)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return out, nil
		}
		return out, err
	}
	var list []string
	if err := json.Unmarshal(raw, &list); err != nil {
		return out, err
	}
	for _, s := range list {
		if _, norm, nErr := NormalizeSerial(s); nErr == nil {
			out[norm] = true
		}
	}
	return out, nil
}

// SaveRevokedSerials atomically writes revoked hex serials with 0600 permissions inside stateDir.
func SaveRevokedSerials(stateDir string, serials map[string]bool) error {
	cleaned, err := cleanStateDir(stateDir)
	if err != nil {
		return err
	}
	list := make([]string, 0, len(serials))
	for s, revoked := range serials {
		if revoked {
			list = append(list, s)
		}
	}
	sort.Strings(list)
	raw, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(cleaned, crlFileName, raw, 0o600)
}

// ExportX509CRL signs a PEM-encoded X.509 v2 CRL covering ca.Revoked using x509.CreateRevocationList.
// When stateDir is non-empty, the PEM CRL is atomically persisted to stateDir/ca.crl.pem via os.OpenRoot.
func (ca *RootCA) ExportX509CRL(stateDir string, crlNumber *big.Int, validFor time.Duration) ([]byte, error) {
	if ca == nil || ca.Cert == nil || ca.Key == nil {
		return nil, errors.New("root CA not initialized")
	}
	var num *big.Int
	if crlNumber == nil {
		num = big.NewInt(time.Now().UTC().UnixNano())
	} else {
		if crlNumber.Sign() <= 0 {
			return nil, errors.New("CRL number must be positive")
		}
		num = new(big.Int).Set(crlNumber)
	}
	if validFor <= 0 {
		validFor = 7 * 24 * time.Hour
	}

	ca.mu.RLock()
	revokedSnapshot := make([]string, 0, len(ca.Revoked))
	for rawSerial, revoked := range ca.Revoked {
		if revoked {
			revokedSnapshot = append(revokedSnapshot, rawSerial)
		}
	}
	ca.mu.RUnlock()

	dedup := make(map[string]*big.Int, len(revokedSnapshot))
	for _, rawSerial := range revokedSnapshot {
		val, norm, err := NormalizeSerial(rawSerial)
		if err != nil {
			return nil, fmt.Errorf("invalid revoked serial %q: %w", rawSerial, err)
		}
		dedup[norm] = val
	}
	serials := make([]*big.Int, 0, len(dedup))
	for _, val := range dedup {
		serials = append(serials, val)
	}
	sort.Slice(serials, func(i, j int) bool {
		return serials[i].Cmp(serials[j]) < 0
	})

	now := time.Now().UTC()
	entries := make([]x509.RevocationListEntry, 0, len(serials))
	for _, s := range serials {
		entries = append(entries, x509.RevocationListEntry{
			SerialNumber:   s,
			RevocationTime: now,
		})
	}
	tmpl := &x509.RevocationList{
		Number:                    num,
		ThisUpdate:                now.Add(-1 * time.Minute),
		NextUpdate:                now.Add(validFor),
		RevokedCertificateEntries: entries,
	}
	der, err := x509.CreateRevocationList(rand.Reader, tmpl, ca.Cert, ca.Key)
	if err != nil {
		return nil, err
	}
	crlPEM := pem.EncodeToMemory(&pem.Block{Type: "X509 CRL", Bytes: der})

	if strings.TrimSpace(stateDir) != "" {
		cleaned, err := cleanStateDir(stateDir)
		if err != nil {
			return nil, err
		}
		if err := writeFileAtomic(cleaned, x509CRLFileName, crlPEM, 0o644); err != nil {
			return nil, err
		}
	}
	return crlPEM, nil
}

func writeFileAtomic(dir, fileName string, raw []byte, perm os.FileMode) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()

	tmpFile, err := os.CreateTemp(dir, ".pki-*.tmp")
	if err != nil {
		return err
	}
	tmpName := filepath.Base(tmpFile.Name())
	committed := false
	closed := false
	defer func() {
		if !closed {
			_ = tmpFile.Close()
		}
		if !committed {
			_ = root.Remove(tmpName)
		}
	}()

	if err := tmpFile.Chmod(perm); err != nil {
		return err
	}
	if _, err := tmpFile.Write(raw); err != nil {
		return err
	}
	if err := tmpFile.Sync(); err != nil {
		return err
	}
	closed = true
	if err := tmpFile.Close(); err != nil {
		return err
	}
	if err := root.Rename(tmpName, fileName); err != nil {
		return err
	}
	committed = true

	d, err := root.Open(".")
	if err != nil {
		return err
	}
	syncErr := d.Sync()
	closeErr := d.Close()
	if syncErr != nil {
		return syncErr
	}
	return closeErr
}
