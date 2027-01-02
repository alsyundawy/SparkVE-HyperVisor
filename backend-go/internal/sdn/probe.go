// Package sdn — read-only runtime probe for OVS, FRR EVPN/BGP, WireGuard & scoped nftables (NW-02 / NW-03).
package sdn

import (
	"context"
	"os"
	"os/exec"
	"time"

	"github.com/sparkve/sparkved/internal/executil"
)

func anySocketExists(paths ...string) bool {
	for _, p := range paths {
		if info, err := os.Stat(p); err == nil && !info.IsDir() {
			return true
		}
	}
	return false
}

// RuntimeStatus summarizes live host SDN and firewall subsystems without modifying rules.
type RuntimeStatus struct {
	NFTAvailable       bool   `json:"nftAvailable"`
	SparkveTableOutput string `json:"sparkveTableOutput,omitempty"`
	OVSAvailable       bool   `json:"ovsAvailable"`
	OVSBridges         string `json:"ovsBridges,omitempty"`
	WireGuardAvailable bool   `json:"wireguardAvailable"`
	WireGuardIfaces    string `json:"wireguardInterfaces,omitempty"`
	FRRAvailable       bool   `json:"frrAvailable"`
}

// ProbeRuntime collects live read-only status across nftables, OVS, WireGuard, and FRR.
func ProbeRuntime(ctx context.Context) RuntimeStatus {
	nftOK, nftOut := executil.RunBoundedProbe(ctx, 4*time.Second, "nft", "list", "table", "inet", "sparkve_firewall")
	// Skip invoking ovs-vsctl when the OVS DB socket is absent to avoid syslog/journal ERR noise.
	var ovsOK bool
	var ovsOut string
	if anySocketExists("/run/openvswitch/db.sock", "/var/run/openvswitch/db.sock") {
		ovsOK, ovsOut = executil.RunBoundedProbe(ctx, 4*time.Second, "ovs-vsctl", "list-br")
	}
	wgOK, wgOut := executil.RunBoundedProbe(ctx, 4*time.Second, "wg", "show", "interfaces")
	_, frrErr := exec.LookPath("vtysh")
	return RuntimeStatus{
		NFTAvailable:       nftOK,
		SparkveTableOutput: nftOut,
		OVSAvailable:       ovsOK,
		OVSBridges:         ovsOut,
		WireGuardAvailable: wgOK,
		WireGuardIfaces:    wgOut,
		FRRAvailable:       frrErr == nil,
	}
}
