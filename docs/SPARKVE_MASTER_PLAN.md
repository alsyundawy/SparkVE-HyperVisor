# SparkVE — Master Engineering Plan

**Project:** SparkVE Enterprise Hypervisor (`alsyundawy/SparkVE-HyperVisor`)
**Target OS:** Debian `13` Stable (`trixie`) & Debian `14` (`forky` preview/canary) (`x86_64`)
**Reference Date:** `2027-01-03`
**Current Release:** `v0.15.1` *(clean public history `8f24c14` / `v0.14.3-clean`, live rollout on `node3 -> node2 -> node1` with custom bare-metal kernel `7.3.11-sparkve-alsyundawy` from `build-kernel.yml` run `53262739565`; companion release [`v0.14.3-iso`](https://github.com/alsyundawy/SparkVE-HyperVisor/releases/tag/v0.14.3-iso) `22` assets; `298` `.go` / `123` `*_test.go` / `71` pkg dirs; `88` `.ts`/`.tsx` / `54` `src/components/*.tsx` / `5` `*.test.ts`; `29` CLI commands / `28` excl. `version`; `0001`–`0004` migrations; `110` non-meta `sparkve_*` metrics + `2` meta gauges; `29` runbook-linked alert rules; `42` Grafana entries; `6` CI workflows + `.github/dependabot.yml` `bun`)*

## 1. Architecture Overview

```text
SparkVE Web Management (React 19 + Strict TS + Tailwind v4 + Font Awesome 7.3.1, embedded via //go:embed)
            |  (HTTPS + Authorization: Bearer <token>, RFC 9457 errors, zero client-controlled role headers)
            v
sparkved Single Binary (Go 1.27.5 + Gin v1.13.0 wrapper + in-process internal/agent/)
            |  (PostgreSQL 9-table write-through/audit/outbox + Corosync/etcd quorum & leases)
            v
Linux Bare-Metal Hypervisor (Debian 13 Stable)
  +-- KVM / QEMU 11.1.4 / libvirt 12.9.0 (pure-Go go-libvirt + SeaBIOS fw_cfg boot splash)
  +-- OVMF / swtpm / VFIO / VirtIO
  +-- Linux bridge / Bond (802.3ad) / VLAN / OVS / FRR / WireGuard
  +-- ZFS 2.4.5 / Ceph 18.2.7 RBD / LVM-thin / NFS / iSCSI / NVMe-oF
```

Note: `sparkve-agent` is compiled directly inside `sparkved` (`backend-go/internal/agent/`), not a separate binary (`ADR-008`). `server.ts` (`2,491`L) is strictly a dev/preview harness. Bootstrap and jQuery are intentionally excluded from the React 19 + Tailwind v4 SPA (`ADR-010`). See [`SPARKVE_RFC_COMPLIANCE.md`](./SPARKVE_RFC_COMPLIANCE.md) for RFC 9457 / RFC 6585 details.

## 2. Non-Negotiable Engineering Rules

1. **Zero Dummy Data in Production:** Never fabricate telemetry, IOPS, node health, or execution progress. Unavailable services return explicit `503 Service Unavailable`.
2. **Server-Side Identity Only:** `X-SparkVE-Role` is prohibited. Protected routes validate SHA-256-hashed Bearer tokens (plus rate-limited TOTP MFA and WS `Origin` check).
3. **Explicit State Ownership (`ADR-003`):**
   - **PostgreSQL (`17.12` live / `19` target):** Full 9-table write-through inventory, IAM, hash-chained `audit_log`, and `domain_events` outbox.
   - **Corosync + etcd/Raft:** Ephemeral cluster membership, quorum votes, leader election, and VM leases.
   - **Preview Sandbox Store:** Fail-closed `os.OpenRoot` `.sparkve-data/state.json` (used solely when `SPARKVE_DATABASE_URL` is unset).
4. **Honest Qualification (`ADR-008`):** `HA Restart != vSphere FT`. Never claim physical BMC fencing, Windows DiskSpd scores, HCL certification, or pen-test sign-off without external empirical evidence.

## 3. Execution Sequence (`v0.1.0` → `v1.0.0`)

1. **Completed (`v0.1.0`–`v0.14.3`):** Track 0 hardening, single-binary `sparkved` (`SPARKVE_CLUSTER_TOKEN` least-privilege `RoleAuditor` `3fcdaf9`) + privilege-separated `sparkved-helper` (`SO_PEERCRED`, `Type=notify`, `CPUQuota`, `OnFailure=sparkve-failure-notify@%n.service`, pure-Go `vma.extract`, `SPARKVE_HELPER_ENABLE_APPLY=1`-gated `network.apply`/`firewall.apply` dead-man rollback + `6/6` live executors `18/18` RPCs/node under AppArmor **`enforce`**), `POST /api/backups/swtpm/package`, `POST /api/cluster/locks/force-unlock` + live `sparkve-cli lock force-unlock`, `PriorityLimiter` (`SPARKVE_BULK_MAX_CONCURRENT`, `503 LOAD_SHED_BULK`), `x86-64-v2-AES` cluster CPU default, `sparkve-cli` (`29` cmds / `28` excl. `version`), `0001`–`0004` PG partitioned rollups + `VerifySchemaVersion` boot check, `9/9` `opsanalytics/*`, Dual-Plane SLA v2, `SPKVBKP2`, `110` non-meta `sparkve_*` metrics (`+ 2` meta gauges) / `29` runbook-linked alerts / `42` Grafana entries, custom bare-metal `7.3.11-sparkve-alsyundawy` kernel (`build-kernel.yml` run `53262739565`, UEFI FB/DRM, MBR/GPT/EFI, Dell `Rx1x`+/HPE `Gen7`+, `phanfw.bin`, `MISS_MOD=0`), greenfield UEFI `256/512/512` 3-node rollout (`libvirtd.socket 0660`, `uidgid.d/sparkve`, `-net.ipv6.conf.*`, `auth_allow_insecure_global_id_reclaim=false`, Let's Encrypt TLS), clean public repo (`8f24c14` / `v0.14.3-clean`), `.github/dependabot.yml` `bun` fix, `16`-chapter `docs/manual/`, `ONCALL_ESCALATION_MATRIX.md`, `POSTMORTEM_TEMPLATE.md`, and `PRR_SCORECARD_v0.15.1.md`.
2. **Remaining Software Integration (`PARTIAL`):** Live QMP hotplug & linked clones, LXC start/stop daemon orchestration, automated SAN mount lifecycle, netlink/OVS/FRR EVPN apply + watchdog rollback, live TLS migration & `migrate-rbd`, QEMU dirty-bitmap backup/S3/bootable restore, persistent federated IAM/WebAuthn/Vault, full Terraform Plugin Framework provider, orchestrator daemon runners, and rolling package apply/rollback.
3. **External Qualification (`EXTERNAL`):** Bare-metal UEFI/RAID/HBA installer boot, physical IPMI/Redfish BMC fencing drills, licensed Windows ISO boot + DiskSpd scores, power-loss fault injection, vendor HCL certification, and third-party pen-test sign-off.
