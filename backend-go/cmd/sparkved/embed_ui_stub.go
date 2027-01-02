//go:build !embedui

// Package main implements the sparkved control-plane daemon binary.
package main

import "io/fs"

func embeddedDistFS() fs.FS {
	return nil
}
