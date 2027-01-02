// Package db manages optional PostgreSQL control-plane connectivity and SQL migration manifests.
package db

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// MigrationFile describes one ordered forward SQL migration and its SHA-256 digest.
type MigrationFile struct {
	Version  string `json:"version"`
	Filename string `json:"filename"`
	SHA256   string `json:"sha256"`
}

// LoadMigrationManifest reads forward *.sql migrations (excluding *.down.sql) sorted lexicographically.
func LoadMigrationManifest(dir string) ([]MigrationFile, error) {
	cleaned := filepath.Clean(dir)
	root, err := os.OpenRoot(cleaned)
	if err != nil {
		return nil, err
	}
	defer func() { _ = root.Close() }()

	entries, err := os.ReadDir(cleaned)
	if err != nil {
		return nil, err
	}
	files := make([]MigrationFile, 0, len(entries))
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasSuffix(name, ".sql") || strings.HasSuffix(name, ".down.sql") {
			continue
		}
		if strings.Contains(name, "..") {
			return nil, errors.New("unsafe migration filename")
		}
		raw, readErr := root.ReadFile(name)
		if readErr != nil {
			return nil, readErr
		}
		sum := sha256.Sum256(raw)
		files = append(files, MigrationFile{
			Version:  strings.TrimSuffix(name, ".sql"),
			Filename: name,
			SHA256:   hex.EncodeToString(sum[:]),
		})
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Filename < files[j].Filename })
	return files, nil
}
