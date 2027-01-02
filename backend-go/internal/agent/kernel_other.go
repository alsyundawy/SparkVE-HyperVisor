//go:build !linux

// Package agent collects live Linux host, cluster, storage, and peer telemetry.
package agent

import "runtime"

func readKernelRelease() string {
	return runtime.GOOS
}
