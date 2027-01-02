# On-Call Escalation & Ownership Matrix

> **PRR Traceability:** `G.5 #10.1` — Replace `<PLACEHOLDER>` values with active team handles, channels, and paging schedules before production cutover. Never commit phone numbers, credentials, tokens, or private endpoints to the repository.

## Severity Definitions & Escalation SLA Matrix

| Severity | Scope & Examples | Initial Ack SLA | Tier Escalation Timeout | Status Update Cadence | Postmortem |
| --- | --- | --- | --- | --- | --- |
| `sev1` (Critical) | Data-plane outage, lost quorum, active fencing/split-brain, suspected security breach, unrecoverable PG primary | `<= 5 min` (24x7 page) | `L1 -> L2` after `10 min`; `L2 -> L3` after `20 min` | Every `15 min` | Mandatory (draft `< 24h`) |
| `sev2` (High) | Control-plane API outage (`sparkved`/PG), degraded HA redundancy (`N+0`), failed backup/PITR past RPO | `<= 15 min` (24x7 page) | `L1 -> L2` after `30 min`; `L2 -> L3` after `60 min` | Every `30 min` | Mandatory (draft `< 48h`) |
| `sev3` (Medium) | Single non-critical alert, `3d+6h` ticket burn rate, SMART predictive warning, certificate `< 30d` expiry | `<= 4 business hours` | `L1 -> L2` next business day | Daily | Recommended if novel |
| `sev4` (Low) | Cosmetic UI defect, routine toil, non-urgent documentation or capacity trend | Next business day | Optional weekly triage | Weekly | Optional |

## Support Tiers (L1 / L2 / L3)

| Tier | Role | Responsibilities | Contact Placeholder |
| --- | --- | --- | --- |
| **L1** | Primary On-Call Operator | Acknowledge page, collect redacted `sparkve-cli support-bundle`, execute documented `docs/manual/` mitigations, declare `sev1`/`sev2` early, track `sla_incidents`. | `<L1_ONCALL_SCHEDULE>` / `<INCIDENT_CHANNEL>` |
| **L2** | Secondary / Platform SRE | Deep triage across KVM/libvirt, Corosync/etcd/Patroni, ZFS/Ceph, `nftables`, and backups; approve guarded recovery (`sparkve-cli lock force-unlock --reason ...`, staggered `etcd-defrag.sh`). | `<L2_ONCALL_SCHEDULE>` / `<SRE_LEAD_HANDLE>` |
| **L3** | Principal Architect / Vendor / Security | Architecture-level decisions, cold-start quorum recovery, emergency PKI/KEK rotation, security containment, and bare-metal BMC/hardware vendor escalation. | `<L3_ARCHITECT_HANDLE>` / `<SECURITY_LEAD_HANDLE>` |

## Component Ownership (`Primary -> Secondary -> Architect`)

| Component | Primary (L1) | Secondary (L2) | Architect (L3) | Primary Runbook |
| --- | --- | --- | --- | --- |
| `sparkved` & `sparkved-helper` Control Plane | `<OPS_PRIMARY>` | `<PLATFORM_SRE>` | `<BACKEND_ARCH>` | [Ch. 01](../manual/01-architecture-and-modes.md), [Ch. 16](../manual/16-troubleshooting-dr-and-support.md) |
| IAM, MFA, mTLS, AppArmor & Audit Chain | `<SEC_ONCALL>` | `<PLATFORM_SRE>` | `<SECURITY_ARCH>` | [Ch. 03](../manual/03-first-login-iam-and-mfa.md), [Ch. 15](../manual/15-security-apparmor-mtls-and-audit.md) |
| Corosync / `qnetd`, `etcd`, Patroni & Watchdog | `<OPS_PRIMARY>` | `<HA_DB_SRE>` | `<INFRA_ARCH>` | [Ch. 04](../manual/04-datacenter-and-cluster-ha.md) |
| KVM/QEMU, Windows Profiles, VFIO & LXC | `<OPS_PRIMARY>` | `<VIRT_SRE>` | `<INFRA_ARCH>` | [Ch. 05](../manual/05-vms-kvm-qemu-and-windows.md), [Ch. 06](../manual/06-lxc-containers.md) |
| Storage (ZFS, Ceph, SAN, Boot Mirror) | `<OPS_PRIMARY>` | `<STORAGE_SRE>` | `<INFRA_ARCH>` | [Ch. 07](../manual/07-storage-zfs-ceph-san.md) |
| SDN, Bridges, `nftables`, WireGuard & Nginx | `<OPS_PRIMARY>` | `<NET_SRE>` | `<INFRA_ARCH>` | [Ch. 08](../manual/08-networking-sdn-and-firewall.md) |
| Backups (`SPKVBKP2`, PG, Host Config, `swtpm`) | `<OPS_PRIMARY>` | `<HA_DB_SRE>` | `<PLATFORM_ARCH>` | [Ch. 09](../manual/09-backup-restore-and-prune.md), [Ch. 16](../manual/16-troubleshooting-dr-and-support.md) |
| Telemetry, Prometheus Alerts & Dual-Plane SLA | `<OPS_PRIMARY>` | `<OBSERVABILITY_SRE>` | `<PLATFORM_ARCH>` | [Ch. 11](../manual/11-monitoring-telemetry-and-alerts.md), [Ch. 12](../manual/12-sla-reports-and-analytics.md) |

## Immediate Escalation Triggers

Escalate immediately to L2/L3 without waiting for timeout when:

1. Any `sev1` incident or multi-node outage is detected.
2. Active split-brain, repeated fencing, or unexpected `/dev/watchdog` reset occurs.
3. Suspected credential compromise, audit hash-chain mismatch (`sparkve-cli audit-verify`), or unauthorized privileged action is observed.
4. Root cause remains unclear after `30 min` of active L1 triage.
5. Any destructive recovery action (`lock force-unlock`, offline `etcdutl defrag`, cold quorum rebuild, emergency cert rotation) is required.

## Rotation, Handoff & Alert-Fatigue Hygiene

- **Rotation Cadence:** Weekly primary/secondary rotation with a 30-minute synchronous handoff covering active `sla_incidents`, maintenance windows, recent upgrades, and backup status.
- **Pre-Shift Check:** Confirm paging route, read-only dashboard access, `SPARKVE_TOKEN` scope, and reachable break-glass jump access (never store secrets in shift notes).
- **Quarterly Alert Review:** Review top noisy alerts, false-positive rates in `standalone` vs `cluster` modes, SLA burn-rate thresholds, and action-item completion using [`POSTMORTEM_TEMPLATE.md`](POSTMORTEM_TEMPLATE.md).
