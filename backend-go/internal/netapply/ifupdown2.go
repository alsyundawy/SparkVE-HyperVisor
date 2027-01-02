// Package netapply — ifupdown2 validation and systemd transient dead-man rollback argv builders (X13).
package netapply

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
)

const (
	// DefaultInterfacesPath is the Debian ifupdown2 main network configuration path.
	DefaultInterfacesPath = "/etc/network/interfaces"
	// DefaultDeadManUnit names the transient systemd timer+service unit for rollback cancellation.
	DefaultDeadManUnit = "sparkve-netapply-rollback"
	// DefaultDeadManTimeoutSec is the default rollback countdown when timeoutSec == 0.
	DefaultDeadManTimeoutSec = 30
	// MinDeadManTimeoutSec guards against instant lockout before verification completes.
	MinDeadManTimeoutSec = 5
	// MaxDeadManTimeoutSec prevents leaving stale rollback timers active indefinitely.
	MaxDeadManTimeoutSec = 300
)

// BuildIfreloadCheckArgs returns shell-free argv for ifupdown2 syntax validation (`ifreload -s`).
func BuildIfreloadCheckArgs() []string {
	return []string{"ifreload", "-s"}
}

// BuildDeadManRollbackArgs returns shell-free `systemd-run --on-active=<N>s ...` argv
// that restores backupPath to /etc/network/interfaces and triggers `ifreload -a`
// if the operator does not cancel the transient timer before timeoutSec elapses.
func BuildDeadManRollbackArgs(backupPath string, timeoutSec int) ([]string, error) {
	if backupPath == "" || strings.ContainsAny(backupPath, "\r\n\x00") {
		return nil, errors.New("backup path is empty or contains forbidden characters")
	}
	if !filepath.IsAbs(backupPath) || strings.Contains(backupPath, "..") {
		return nil, errors.New("backup path must be absolute without traversal")
	}
	cleanBackup := filepath.Clean(backupPath)
	if cleanBackup == "/" {
		return nil, errors.New("backup path must reference a regular file")
	}
	if cleanBackup == interfacesDropInDir || strings.HasPrefix(cleanBackup, interfacesDropInDir+string(filepath.Separator)) {
		return nil, fmt.Errorf("backup path must not reside inside %s", interfacesDropInDir)
	}
	if timeoutSec == 0 {
		timeoutSec = DefaultDeadManTimeoutSec
	}
	if timeoutSec < MinDeadManTimeoutSec || timeoutSec > MaxDeadManTimeoutSec {
		return nil, fmt.Errorf("dead-man rollback timeout %ds out of range [%d..%d]", timeoutSec, MinDeadManTimeoutSec, MaxDeadManTimeoutSec)
	}
	return []string{
		"systemd-run",
		"--unit=" + DefaultDeadManUnit,
		fmt.Sprintf("--on-active=%ds", timeoutSec),
		"--collect",
		"--property=ExecStartPost=/usr/sbin/ifreload -a",
		"--",
		"/usr/bin/cp",
		"--preserve=mode,ownership,timestamps",
		"--",
		cleanBackup,
		DefaultInterfacesPath,
	}, nil
}

// BuildDeadManRollbackCancelArgs returns shell-free argv to disarm the rollback timer after commit.
func BuildDeadManRollbackCancelArgs() []string {
	return []string{"systemctl", "stop", DefaultDeadManUnit + ".timer"}
}
