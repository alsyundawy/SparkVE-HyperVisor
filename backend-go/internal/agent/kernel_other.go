//go:build !linux

package agent

import "runtime"

func readKernelRelease() string {
	return runtime.GOOS
}
