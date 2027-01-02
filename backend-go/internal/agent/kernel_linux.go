//go:build linux

// Package agent collects live Linux host, cluster, storage, and peer telemetry.
package agent

import (
	"runtime"
	"syscall"
)

func readKernelRelease() string {
	var u syscall.Utsname
	if err := syscall.Uname(&u); err != nil {
		return runtime.GOOS
	}
	buf := make([]byte, 0, len(u.Release))
	for _, b := range u.Release {
		if b <= 0 {
			break
		}
		buf = append(buf, byte(b))
	}
	return string(buf)
}
