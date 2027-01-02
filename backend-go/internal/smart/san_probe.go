// Package smart — read-only host LVM-thin, NFS/CephFS mount & multipath discovery probes (ST-01 / ST-03).
package smart

import (
	"context"
	"os/exec"
	"time"

	"github.com/sparkve/sparkved/internal/executil"
)

// HostStorageDiscovery summarizes real detected LVM-thin, shared mounts, and multipath state.
type HostStorageDiscovery struct {
	LVMAvailable       bool   `json:"lvmAvailable"`
	LVMSummary         string `json:"lvmSummary,omitempty"`
	MountsOutput       string `json:"mountsOutput,omitempty"`
	MultipathAvailable bool   `json:"multipathAvailable"`
	MultipathOutput    string `json:"multipathOutput,omitempty"`
	ISCSIAvailable     bool   `json:"iscsiAvailable"`
}

// ProbeHostStorageDiscovery inspects LVM, NFS/CephFS mounts, iSCSI, and multipath without mutation.
func ProbeHostStorageDiscovery(ctx context.Context) HostStorageDiscovery {
	lvmOK, lvmOut := executil.RunBoundedProbe(ctx, 4*time.Second, "lvs", "--noheadings", "-o", "vg_name,lv_name,lv_size,data_percent")
	_, mntOut := executil.RunBoundedProbe(ctx, 4*time.Second, "findmnt", "-n", "-t", "nfs,nfs4,ceph", "-o", "TARGET,SOURCE,FSTYPE")
	mpOK, mpOut := executil.RunBoundedProbe(ctx, 4*time.Second, "multipath", "-ll")
	_, iscsiErr := exec.LookPath("iscsiadm")
	return HostStorageDiscovery{
		LVMAvailable:       lvmOK,
		LVMSummary:         lvmOut,
		MountsOutput:       mntOut,
		MultipathAvailable: mpOK,
		MultipathOutput:    mpOut,
		ISCSIAvailable:     iscsiErr == nil,
	}
}
