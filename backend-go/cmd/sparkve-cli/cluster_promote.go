// Package main — sparkve-cli cluster promote dry-run migration plan emitter (G.1 / G.6).
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/netip"
	"os"
	"regexp"
	"strings"
)

const (
	promoteMode2NodeArbiter = "2node-arbiter"
	promoteMode3Node        = "3node"
)

var (
	clusterNameRe = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,62}$`)
	clusterIfRe   = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,14}$`)
)

type promoteStep struct {
	Order   int      `json:"order"`
	ID      string   `json:"id"`
	Title   string   `json:"title"`
	Detail  string   `json:"detail"`
	Checks  []string `json:"checks"`
	Caution string   `json:"caution,omitempty"`
}

type clusterPromotePlan struct {
	Command     string        `json:"command"`
	Mode        string        `json:"mode"`
	DryRun      bool          `json:"dryRun"`
	ClusterName string        `json:"clusterName"`
	NodeName    string        `json:"nodeName"`
	NodeIP      string        `json:"nodeIp,omitempty"`
	ArbiterIP   string        `json:"arbiterIp,omitempty"`
	Interface   string        `json:"interface"`
	Invariants  []string      `json:"invariants"`
	Warnings    []string      `json:"warnings,omitempty"`
	Steps       []promoteStep `json:"steps"`
}

func runClusterCommand(args []string, rawDefault bool, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] != "promote" {
		_, _ = fmt.Fprintln(stderr, "usage: sparkve-cli cluster promote --mode=2node-arbiter|3node [--cluster-name NAME] [--node-name NAME] [--node-ip IP] [--arbiter-ip IP] [--interface IFACE] [--dry-run] [--raw]")
		return 2
	}
	return runClusterPromote(args[1:], rawDefault, stdout, stderr)
}

func runClusterPromote(args []string, rawDefault bool, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("cluster promote", flag.ContinueOnError)
	fs.SetOutput(stderr)

	defaultNode := "sve-node-01"
	if hn, err := os.Hostname(); err == nil && clusterNameRe.MatchString(strings.TrimSpace(hn)) {
		defaultNode = strings.TrimSpace(hn)
	}

	var (
		mode        string
		clusterName string
		nodeName    string
		nodeIP      string
		arbiterIP   string
		iface       string
		dryRun      bool
		rawFlag     bool
	)
	fs.StringVar(&mode, "mode", "", "target cluster topology: 2node-arbiter | 3node")
	fs.StringVar(&clusterName, "cluster-name", "sparkve-prod", "logical Corosync/cluster name")
	fs.StringVar(&nodeName, "node-name", defaultNode, "initial standalone node hostname being promoted")
	fs.StringVar(&nodeIP, "node-ip", "", "optional static cluster-ring IP for node 1")
	fs.StringVar(&arbiterIP, "arbiter-ip", "", "optional external arbiter IP (2node-arbiter only)")
	fs.StringVar(&iface, "interface", "ens224", "dedicated cluster network interface")
	fs.BoolVar(&dryRun, "dry-run", true, "emit promotion plan/checklist without modifying the host")
	fs.BoolVar(&rawFlag, "raw", false, "compact JSON output")

	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() != 0 {
		_, _ = fmt.Fprintln(stderr, "usage: sparkve-cli cluster promote --mode=2node-arbiter|3node [flags]")
		return 2
	}

	mode = strings.TrimSpace(mode)
	if mode != promoteMode2NodeArbiter && mode != promoteMode3Node {
		_, _ = fmt.Fprintf(stderr, "error: invalid --mode %q (allowed: %s, %s)\n", mode, promoteMode2NodeArbiter, promoteMode3Node)
		return 2
	}

	clusterName = strings.TrimSpace(clusterName)
	if !clusterNameRe.MatchString(clusterName) {
		_, _ = fmt.Fprintf(stderr, "error: invalid --cluster-name %q\n", clusterName)
		return 2
	}
	nodeName = strings.TrimSpace(nodeName)
	if !clusterNameRe.MatchString(nodeName) {
		_, _ = fmt.Fprintf(stderr, "error: invalid --node-name %q\n", nodeName)
		return 2
	}
	iface = strings.TrimSpace(iface)
	if !clusterIfRe.MatchString(iface) {
		_, _ = fmt.Fprintf(stderr, "error: invalid --interface %q\n", iface)
		return 2
	}

	nodeIP = strings.TrimSpace(nodeIP)
	if nodeIP != "" {
		if _, err := netip.ParseAddr(nodeIP); err != nil {
			_, _ = fmt.Fprintf(stderr, "error: invalid --node-ip %q: %v\n", nodeIP, err)
			return 2
		}
	}

	arbiterIP = strings.TrimSpace(arbiterIP)
	if arbiterIP != "" {
		if mode != promoteMode2NodeArbiter {
			_, _ = fmt.Fprintln(stderr, "error: --arbiter-ip is only valid when --mode=2node-arbiter")
			return 2
		}
		if _, err := netip.ParseAddr(arbiterIP); err != nil {
			_, _ = fmt.Fprintf(stderr, "error: invalid --arbiter-ip %q: %v\n", arbiterIP, err)
			return 2
		}
	}

	if !dryRun {
		_, _ = fmt.Fprintln(stderr, "error: live mutation is not supported by sparkve-cli cluster promote; use --dry-run (default) and execute each checklist step via the operator runbook")
		return 2
	}

	plan := buildClusterPromotePlan(mode, clusterName, nodeName, nodeIP, arbiterIP, iface)
	raw, err := json.Marshal(plan)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "error: failed to encode promotion plan: %v\n", err)
		return 1
	}
	if err := formatOutput(stdout, raw, rawDefault || rawFlag); err != nil {
		_, _ = fmt.Fprintf(stderr, "error: failed to format output: %v\n", err)
		return 1
	}
	return 0
}

func buildClusterPromotePlan(mode, clusterName, nodeName, nodeIP, arbiterIP, iface string) clusterPromotePlan {
	nodeEndpoint := nodeName
	if nodeIP != "" {
		nodeEndpoint = fmt.Sprintf("%s (%s)", nodeName, nodeIP)
	}
	arbiterTarget := "<external-arbiter-ip>"
	if arbiterIP != "" {
		arbiterTarget = arbiterIP
	}

	invariants := []string{
		"Preserve existing local VMs, LXC containers, and PostgreSQL 17 data during promotion.",
		"Corosync manages guest quorum/HA while Patroni manages PostgreSQL exclusively via etcd Raft.",
		"chrony must use slew-only runtime policy (makestep 1 3); never makestep 1.0 -1 at runtime.",
		"Keep host timezone set to UTC and maintain static /etc/hosts entries for all cluster peers.",
		"Enforce Patroni timeout invariant: loop_wait + 2 * retry_timeout <= ttl with REST port 8008 reachable for failsafe_mode.",
		"Assign /dev/watchdog exclusively to Patroni (RuntimeWatchdogSec=0, watchdog.service disabled).",
		"Disable libvirt-guests.service before enabling cluster HA to prevent duplicate guest autostart.",
	}

	warnings := []string{
		"Dry-run plan only: this command makes no changes to host services, disks, network, or databases.",
		"Verify end-to-end MTU consistency and allow ICMP fragmentation-needed (type 3 code 4) / packet-too-big before live migration.",
	}

	steps := []promoteStep{
		{
			Order:  1,
			ID:     "precheck",
			Title:  "Validate standalone baseline and host prerequisites",
			Detail: fmt.Sprintf("Inspect %s on interface %s for cluster %q: verify SPARKVE_MODE=standalone, PostgreSQL 17 health, schema_migrations parity, UTC clock, chrony makestep 1 3, static /etc/hosts, and MTU.", nodeEndpoint, iface, clusterName),
			Checks: []string{
				"sparkve-cli db-status",
				"sparkve-cli audit-verify",
				"chronyc tracking",
			},
		},
		{
			Order:  2,
			ID:     "backup-escrow",
			Title:  "Create off-host encrypted backup and key escrow snapshot",
			Detail: "Capture pre-promotion pg_dump, /etc/sparkve/, root CA material, and encrypted SPARKVE_SECRETS_KEY escrow off-host before altering cluster configuration.",
			Checks: []string{
				"Verify off-host archive SHA-256 checksum",
				"Confirm local VM/CT disks are excluded from destructive repartitioning",
			},
			Caution: "Do not proceed without a verified off-host backup and recoverable KEK escrow.",
		},
		{
			Order:  3,
			ID:     "pki-mtls",
			Title:  "Prepare ECDSA P-256 Root CA and node mTLS certificates",
			Detail: "Issue mutually authenticated TLS certificates for etcd (TCP 2379-2380), libvirtd (VIR_MIGRATE_TLS), and cluster peer federation.",
			Checks: []string{
				"Verify CA CRL persistence and certificate SANs match static cluster IPs/hostnames",
			},
		},
		{
			Order:  4,
			ID:     "corosync-init",
			Title:  "Initialize Corosync knet ring on dedicated interface",
			Detail: fmt.Sprintf("Configure cluster_name %q bound to %s using static node addresses and knet encryption.", clusterName, iface),
			Checks: []string{
				"corosync-cfgtool -s",
				"Confirm dedicated cluster link isolation from guest traffic",
			},
		},
		{
			Order:  5,
			ID:     "etcd-init",
			Title:  "Initialize etcd v3.7 mTLS with auto-compaction",
			Detail: "Enable --auto-compaction-mode=periodic --auto-compaction-retention=1h, alert at 70% DB quota, and document follower-first defrag procedure.",
			Checks: []string{
				"etcdctl endpoint health",
				"etcdctl endpoint status --write-out=table",
			},
		},
		{
			Order:  6,
			ID:     "patroni-init",
			Title:  "Configure Patroni v4.0 over etcd Raft and exclusive watchdog",
			Detail: "Enforce loop_wait + 2 * retry_timeout <= ttl, keep REST port 8008 reachable for failsafe_mode: true, and transfer /dev/watchdog exclusively to Patroni (RuntimeWatchdogSec=0).",
			Checks: []string{
				"Verify RuntimeWatchdogSec=0 and watchdog.service disabled",
				"Verify patronictl list shows node 1 healthy",
			},
		},
		{
			Order:  7,
			ID:     "libvirt-guests-disable",
			Title:  "Disable libvirt-guests before enabling HA ownership",
			Detail: "Run systemctl disable --now libvirt-guests for HA-managed guests so workloads do not autostart outside Corosync/etcd/Patroni quorum.",
			Checks: []string{
				"systemctl is-enabled libvirt-guests (expect disabled)",
			},
		},
	}

	nextOrder := 8
	if mode == promoteMode2NodeArbiter {
		invariants = append(invariants,
			"2-node cluster MUST remove/zero two_node (two_node: 0) when quorum.device is configured.",
			"External arbiter host (corosync-qnetd + 3rd non-PG etcd voter) MUST NOT run as a VM inside node 1 or node 2.",
		)
		warnings = append(warnings,
			"Never combine Corosync two_node: 1 with quorum.device (fatal Corosync configuration error).",
		)
		steps = append(steps,
			promoteStep{
				Order:  nextOrder,
				ID:     "arbiter-qnetd",
				Title:  "Deploy external corosync-qnetd (ffsplit) on arbiter host",
				Detail: fmt.Sprintf("On external arbiter %s, enable corosync-qnetd with model: net, algorithm: ffsplit, votes: 1, tls: required (TCP 5403 using corosync-qdevice-net-certutil NSS cert DB), set two_node: 0, and configure explicit wait_for_all.", arbiterTarget),
				Checks: []string{
					"Verify corosync-quorumtool displays A and V flags",
					"Confirm arbiter is physically/fault-domain independent from nodes 1 and 2",
				},
				Caution: "Do NOT host the arbiter inside a VM on node 1 or node 2.",
			},
			promoteStep{
				Order:  nextOrder + 1,
				ID:     "arbiter-etcd-witness",
				Title:  "Deploy non-PG 3rd etcd voter on external arbiter host",
				Detail: fmt.Sprintf("Join a lightweight non-PostgreSQL etcd voter on %s (TCP 2379-2380 mTLS) so Raft quorum remains odd (3 voters).", arbiterTarget),
				Checks: []string{
					"etcdctl member list (expect 3 voting members)",
				},
			},
		)
		nextOrder += 2
	} else {
		warnings = append(warnings,
			"If enabling Ceph HCI, plan sequential upgrade away from EOL Ceph Reef 18.2 -> Tentacle 20.2 -> Umbrella 21.2; do not deploy EOL 18.2 for new production.",
		)
		steps = append(steps, promoteStep{
			Order:  nextOrder,
			ID:     "ceph-optional",
			Title:  "Optional: prepare shared storage / Ceph HCI and VIP",
			Detail: "Optionally deploy Keepalived VIP and shared ZFS/NFS/Ceph storage across nodes 1-3; validate supported Ceph release (20.2 -> 21.2 path) before production cutover.",
			Checks: []string{
				"Confirm N+1 HA admission capacity before moving production guests",
			},
		})
		nextOrder++
	}

	joinTarget := "node 2"
	if mode == promoteMode3Node {
		joinTarget = "nodes 2 and 3"
	}

	steps = append(steps,
		promoteStep{
			Order:  nextOrder,
			ID:     "mode-switch",
			Title:  "Switch node 1 to SPARKVE_MODE=cluster",
			Detail: "Update /etc/sparkve/sparkved.env to SPARKVE_MODE=cluster (preserve 0600 root:root), restart sparkved, and verify running local VMs/CTs and PostgreSQL inventory remain intact.",
			Checks: []string{
				"sparkve-cli health",
				"sparkve-cli overview",
				"sparkve-cli vms",
			},
		},
		promoteStep{
			Order:  nextOrder + 1,
			ID:     "node-join",
			Title:  fmt.Sprintf("Enroll and join %s, then verify quorum", joinTarget),
			Detail: fmt.Sprintf("Enroll %s via ECDSA P-256 mTLS, join Corosync/etcd/Patroni, validate VIR_MIGRATE_TLS live migration, and capture a redacted support bundle.", joinTarget),
			Checks: []string{
				"corosync-quorumtool -s",
				"etcdctl endpoint health",
				"sparkve-cli support-bundle --out /tmp/sparkve-post-promote.tar.gz",
			},
		},
	)

	return clusterPromotePlan{
		Command:     "cluster promote",
		Mode:        mode,
		DryRun:      true,
		ClusterName: clusterName,
		NodeName:    nodeName,
		NodeIP:      nodeIP,
		ArbiterIP:   arbiterIP,
		Interface:   iface,
		Invariants:  invariants,
		Warnings:    warnings,
		Steps:       steps,
	}
}
