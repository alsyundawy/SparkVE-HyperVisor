// Package smart — shell-free host smartctl device probing for ST-04 disk health telemetry.
package smart

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"regexp"
	"sort"
	"strings"
	"time"
)

const maxSmartDevices = 16

var validBlockDevName = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,32}$`)

// ErrSmartUnavailable is returned when smartctl is missing or no readable physical disks exist.
var ErrSmartUnavailable = errors.New("smartctl binary not installed on this host")

// IsPhysicalBlockDevice reports whether name is a safe physical block device candidate.
func IsPhysicalBlockDevice(name string) bool {
	if !validBlockDevName.MatchString(name) {
		return false
	}
	for _, prefix := range []string{"loop", "ram", "dm-", "zram", "sr", "md", "zd"} {
		if strings.HasPrefix(name, prefix) {
			return false
		}
	}
	return true
}

// ProbeHostDevices enumerates physical block devices in /sys/block and parses real smartctl JSON.
func ProbeHostDevices(ctx context.Context) ([]DiskHealth, error) {
	bin, err := exec.LookPath("smartctl")
	if err != nil {
		return nil, ErrSmartUnavailable
	}
	entries, err := os.ReadDir("/sys/block")
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		if IsPhysicalBlockDevice(e.Name()) {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	if len(names) > maxSmartDevices {
		names = names[:maxSmartDevices]
	}
	results := make([]DiskHealth, 0, len(names))
	for _, dev := range names {
		devCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
		// #nosec G204 -- constant binary looked up in PATH, zero shell; dev strictly matched against validBlockDevName allowlist.
		cmd := exec.CommandContext(devCtx, bin, "--json", "-H", "-A", "/dev/"+dev)
		out, _ := cmd.Output()
		cancel()
		if len(out) == 0 {
			continue
		}
		h, parseErr := ParseSmartctlJSON(out)
		if parseErr != nil {
			continue
		}
		if h.Device == "" {
			h.Device = "/dev/" + dev
		}
		results = append(results, h)
	}
	return results, nil
}
