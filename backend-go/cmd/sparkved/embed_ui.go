//go:build embedui

// Package main implements the sparkved control-plane daemon binary.
package main

import (
	"embed"
	"io/fs"
)

//go:embed all:dist
var rawDistFS embed.FS

func embeddedDistFS() fs.FS {
	sub, err := fs.Sub(rawDistFS, "dist")
	if err != nil {
		return nil
	}
	return sub
}
