# SparkVE-HyperVisor — Release Roadmap (Evidence-Gated)

**Project:** `SparkVE-HyperVisor`
**Current Release:** `v0.15.1` *(clean initial commit `8f24c14` / `v0.14.3-clean`, live rollout updated on `node3 -> node2 -> node1`, custom bare-metal kernel `7.3.11-sparkve-alsyundawy` from `build-kernel.yml` run `53262739565`, companion ISO release [`v0.14.3-iso`](https://github.com/alsyundawy/SparkVE-HyperVisor/releases/tag/v0.14.3-iso) `22` assets; dual dark/light transparent logos, 6-char case-sensitive disjoint bright 6-color `600×108` Go Bold tilted PNG CAPTCHA + `120/min` budget + `10x/15m` lockout, fresh-install default `admin@sparkve.local` / `sparkve-admin`, redesigned zero-scroll 720p login + two-line footer + centered `DashboardFooter` + TOTP MFA step, `xterm.js` `42`-snippet drawer + AppArmor `bash ix` under `NoNewPrivileges=true` (`/proc/[0-9]*/environ` denied) + `bash-completion`, Serial/VNC/SPICE tabs + `.vv` descriptor (`authToken` wired), helper-backed `docker`/`podman`/`vagrant` + `kubernetes` client probes + live Ceph management banner, official upstream APT repo scripts, ISO >1 GiB audit + `server-slim` profile + BIOS `isolinux` entries, `6/6` `sparkved-helper` live executors `16` allowlisted RPCs (`18` smoke checks) under AppArmor `enforce`, `ceph.stats`/`ceph.rbd`/`smart.probe` routed via helper + `internal/smartclient`, per-probe cluster mutexes, `SPARKVE_CLUSTER_TOKEN` least-privilege `RoleAuditor`, `298` `.go` / `123` `*_test.go` / `71` pkg dirs, `88` `.ts`/`.tsx` / `5` `*.test.ts` / `54` `.tsx` in `src/components/`, `29` CLI commands / `28` excl. `version`, `0001`–`0004` migrations shipped in `.deb`, `110` non-meta `sparkve_*` metrics + `2` meta gauges, `29` runbook-linked alert rules, `42` Grafana entries (`36` panels + `6` rows), `6` CI workflows, OpenAPI `3.1.0` `170` paths / `196` ops, and `PRR_SCORECARD_v0.15.1.md`; `6` `EXTERNAL_GATE` items remain open; NOT enterprise GA production-ready; reference date `2027-01-03`)*
**Target Bare-Metal Host OS:** Debian `13` Stable (`trixie`) & Debian `14` (`forky` preview/canary) (`x86_64`)
**Synced References:** [`docs/SPARKVE_RELEASE_ROADMAP.md`](./docs/SPARKVE_RELEASE_ROADMAP.md) · [`docs/dev/PRR_SCORECARD_v0.15.1.md`](./docs/dev/PRR_SCORECARD_v0.15.1.md) · [`docs/SPARKVE_V014_PHASE_1_2_3_BLUEPRINT.md`](./docs/SPARKVE_V014_PHASE_1_2_3_BLUEPRINT.md) · [`docs/SPARKVE_RFC_COMPLIANCE.md`](./docs/SPARKVE_RFC_COMPLIANCE.md) · [`SPARKVE-HYPERVISOR-2027-MASTER_TASK_LIST_PLAN.md`](./SPARKVE-HYPERVISOR-2027-MASTER_TASK_LIST_PLAN.md) · [`TODO.md`](./TODO.md)

> **Governance Rule:** Milestones advance **strictly by passing verifiable evidence on Linux VM / bare-metal runners**, never by UI completeness, static inspection alone, or calendar dates. Existing stable capabilities (auth helpers, SHA-256 audit chain, fail-closed `503` `HypervisorDriver`, real `/proc` collector, allowlisted read-only diagnostics, lazy PDF export, Windows A–L catalog, and Guest OS presets) are preserved across every release.

---

## Release Progression Overview

```mermaid
flowchart LR
  V010["v0.1.0 Baseline (6a8e145)"] --> V011["v0.1.1 Track 0 Hardening"]
  V011 --> V012["v0.1.2–v0.12.1 Single-Binary Go, PG, Probes & Zero Unused Pkgs"]
  V012 --> V0130["v0.13.0–v0.13.3 CAPTCHA, Import, Boot Splash, PTY WS, SRE, Gin, RFC 9457 & Peer Merge"]
  V0130 --> V0140["v0.14.0 Blueprint v5.1 (Phase 1–3, Track T/T.7, S/U/M/Q/G.1–G.6/I/X/W, PRR)"]
  V0140 --> R05["0.5–0.7 Live Migration, Dirty-Bitmap Backup & External BMC Drills"]
  R05 --> R08["0.8–0.9 Federated IAM, Full TF Provider & Rolling Apply"]
  R08 --> R10["1.0 Fault Injection, HCL & Production GA"]
```

---

## Evidence-Gated Milestones

| Milestone | Scope | Gate Status (`2027-01-02`) | Key Exit Criteria / External Requirements |
| --- | --- | --- | --- |
| **0.0 — Secure Control-Plane Base (`v0.1.0`)** | Auth (`scrypt`, CSPRNG Bearer, SHA-256 tokens), no `X-SparkVE-Role`, audit chain, 26 Linux `/proc` probes, durable JSON store, PG `0001`/`0002` DDL | **VERIFIED (superseded)** | Upgraded continuously through `v0.13.0`. |
| **0.0.1 — Track 0 Hardening (`v0.1.1`)** | `SEC-FIX-01`–`08`, `DEP-SEC-01`, `CVE-QEMU-01`, `HYG-01`–`06`, `QA-01`–`03`, CI Go checks | **VERIFIED** | `bun audit` `0` vuln, `package-lock.json` removed (`bun.lock` canonical), VM & CI green. |
| **0.0.2 — Control-Plane Convergence (`v0.1.2`–`v0.13.3`)** | Single-binary `sparkved` wrapped with Gin `v1.13.0` (`gzip`/`cors`/`requestid`/`Recovery()`), RFC 9457 Problem Details + RFC 6585 `Retry-After`, vector `<path>` 8-char SVG CAPTCHA, VMDK/OVA/CT inspector, pure-Go BMP boot splash + SMBIOS, SuperAdmin PTY WS terminal (`@xterm/xterm 6.0.0`, `creack/pty v1.1.25`), Deep Telemetry & SRE SLA Observatory, Font Awesome `7.3.1` + Tailwind v4 UI, OpenAPI `3.1.0` (`136` unique paths / `161` HTTP ops), PG `17.12` + `pgx/v5 v5.14.1` (atomic audit/outbox `SKIP LOCKED`), `sparkve-cli` (`25` commands reusing `pkg/sparkveclient`), `ADR-008`–`ADR-011`, automatic public CI, peer merge in `/api/telemetry` (`3c9e6e8`) | **VERIFIED** | `sparkved v0.13.3` (`169` `.go` / `69` tests / `46/46` `-race` `ok`, `22` viewports / `230` checks, `LCP 380 ms`, `CLS 0.0055`, `chartsOnAuth=false`). |
| **0.1 — Functional Hypervisor (KVM Lab)** | Pure-Go `go-libvirt` (`libvirt 12.9.0`, `QEMU 11.1.4`, `0660` socket, `SPARKVE_DISABLE_VHOST_NET`), `qemu-img`/RBD + `cloud-localds`, VM resize, snapshot runner, streaming `512 MiB` ISO upload, QGA Unix-socket client (dead-branch fix), RFC 6455 WS relay + `Origin` check, Debian `13` installer + preseed + `build-iso.sh` | **PARTIAL** | Core KVM/provisioning/console engines verified; bare-metal UEFI/RAID/HBA ISO boot qualification is `EXTERNAL`. |
| **0.2 — Enterprise VM, Windows & LXC** | Hotplug/chain validators, Cloud-Init NoCloud, IOMMU/VFIO XML, Windows Guard + Domain XML + VirtIO-Win `0.1.302` (`qxldod`) + DiskSpd harness, separate LXC/cgroups v2 spec/argv/probe (`ADR-005`) | **PARTIAL / EXTERNAL** | Live QMP hotplug & LXC start/stop orchestration pending; licensed Windows ISO boot & DiskSpd scores require Microsoft media (`EXTERNAL`). |
| **0.3 — Storage & Networking** | OpenZFS `2.4.5` + Ceph `18.2.7` RBD CRUD + SMART/SAN discovery probes + anti-CRLF `/etc/network/interfaces` + dry-run diff + SDN preview + live `network/runtime` probe + IPAM/Firewall full-PUT CRUD | **PARTIAL** | Automated NFS/iSCSI/NVMe-oF mount lifecycle & netlink/OVS/FRR EVPN apply + watchdog rollback pending. |
| **0.4 — Cluster & Consensus** | Corosync `3.1.9` (`3/3`), etcd `3.7.5` (`3/3`), peer federation, quorum-safe maintenance, fencing-epoch leases, advisory `ADR-007` drift + `PUT /api/cluster/desired-state/{id}` | **PARTIAL** | External QDevice host & automated node evacuation pending. |
| **0.5 — High Availability** | HA state machine + N+1 admission check, IPMI argv, watchdog probe, Redfish HTTPS client (`env:` prefix allowlist + `SPARKVE_REDFISH_ALLOWED_HOSTS` SSRF guard) *(explicitly: **HA Restart != vSphere FT**)* | **EXTERNAL (engine complete)** | Physical bare-metal BMC/Redfish fencing drills required. |
| **0.6 — Migration, DRS & Cross-Hypervisor Import** | Preflight engine, TLS-only `qemu+tls://` & `rbd cp`/`virt-v2v` builders, advisory DRS scorer, native Go `.vma` inspector (`os.OpenRoot`), VMDK/OVA/Proxmox VE CT (`vzdump-lxc-*.tar.*`) inspection/conversion (`internal/vmimport/`) | **PARTIAL** | Live libvirt migration stream & `migrate-rbd` remain `503`. |
| **0.7 — Backup & DR** | `SPKVBKP1` AES-256-GCM envelope, constant-time SHA-256 verify, GFS selector, RPO evaluator, durable schedules & live libvirt snapshots | **PARTIAL** | QEMU dirty-bitmap runner, S3/NFS offload & bootable restore drills remain `503`. |
| **0.8 — Enterprise Security** | RBAC/ABAC, replay-guarded TOTP store + rate limiting, OIDC/SAML/LDAP core validators, ECDSA P-256 CA + atomic `os.OpenRoot` CRL, RFC 5424 SIEM export, AppArmor/systemd hardening, `.deb` + SHA-256 + CycloneDX SBOM + `verify-release.sh` | **PARTIAL / EXTERNAL** | Persistent federated sessions, WebAuthn, Vault rotation pending; independent pen-test is `EXTERNAL`. |
| **0.9 — Enterprise Operations** | `sparkve-cli` (`29` commands / `28` excl. `version`, reusing `pkg/sparkveclient`), Terraform starter, Ansible playbook + example inventory, orchestrator runtime probes, Prometheus/TSDB/Grafana/alerts, tenant quota/showback API, Ed25519 upgrade planner + APT pending probe | **PARTIAL** | Full Terraform Plugin Framework binary, orchestrator daemon runners & live package apply/rollback pending. |
| **0.14.0–0.15.1 — Phase 1–3, Live Helper Executors, Bare-Metal Kernel & Greenfield UEFI Rollout** | `Gelombang 0–5`, `6/6` `sparkved-helper` live executors (`16` allowlisted RPCs / `18` smoke checks), AppArmor `enforce` (`0` denials), custom `7.3.11-sparkve-alsyundawy` kernel (UEFI FB/DRM, MBR/GPT/EFI, microcode, Dell `Rx1x`+ & HPE `Gen7`+ drivers, `build-kernel.yml` run `53262739565`, `MISS_MOD=0`), `SPARKVE_CLUSTER_TOKEN` least-privilege `RoleAuditor` (`3fcdaf9`), greenfield UEFI `256/512/512` 3-node cluster (`Corosync 3/3`, `etcd 3/3`, `Ceph 3 MON/OSD`, `ZFS 508G`, `PG 17.12`), sanitized repo (`8f24c14` / `v0.14.3-clean`), `.github/dependabot.yml` `bun` fix, `v0.15.0` auth/CAPTCHA/MFA/console/ISO audit fixes, `v0.15.1` dark-mode logo, Gobold tilted CAPTCHA, helper-routed Ceph/SMART, packaging/installer/preseed/OpenAPI (`170`/`196`) fixes, 4-mode `DEPLOYMENT_GUIDE.md`, `PRR_SCORECARD_v0.15.1.md` | **v0.15.1 LAB (GA NO-GO)** | Staged Ceph `18.2 → 20.2 → 21.2` `cephadm` migration, `5` physical/independent GA gates, unwired `opsanalytics` domains, and remaining `503` runtime items tracked in [`docs/dev/PRR_SCORECARD_v0.15.1.md`](./docs/dev/PRR_SCORECARD_v0.15.1.md). |
| **1.0 — Production Enterprise** | Empirical SLO evaluator (`internal/chaos/slo.go`) | **EXTERNAL** | Power-loss drills, vendor HCL cert (Dell/HPE/Lenovo/Supermicro), and external security sign-off. |

---

## `v0.14.0` Phase 1–3 Blueprint (`v5.1`) — Execution Summary (`CODE COMPLETE — LIVE DRILLS PENDING`)

> **Full Technical Specification:** [`docs/SPARKVE_V014_PHASE_1_2_3_BLUEPRINT.md`](./docs/SPARKVE_V014_PHASE_1_2_3_BLUEPRINT.md) · **PRR Scorecard:** [`docs/dev/PRR_SCORECARD_v0.14.0.md`](./docs/dev/PRR_SCORECARD_v0.14.0.md) *(implemented on branch `release/v0.14.0`; live cluster rollout & external GA gates pending).*

### Wave Progression (`Gelombang 0–5`)

| Wave | Primary Scope | Key Exit Gates |
| --- | --- | --- |
| **Gelombang 0** | Immediate security & data integrity fixes (`B1`–`B22` triage, `deep.go` per-core delta, `tsdb/ring.go` true `min`/`avg`/`max`, `sync.Pool`, Nginx + Go upload limit `512 MiB`+) | Unit & `-race` green on VM; live `node1`–`node3` baseline verified |
| **Gelombang 1** | Authoritative PG `0004` migration (`metric_rollups_{5m,1h,1d}` monthly partitions + composite PK + `DEFAULT` + BRIN + `scope='ops:<domain>'`, `sla_targets`, `maintenance_windows`, `sla_incidents`, `sla_reports` immutable trigger, `api_tokens.scopes`), Gin latency histograms, `opsanalytics/contract.go` & `src/utils/ops-analytics/contract.ts`, fix `executil/probe.go:71` & TOTP API-token takeover, Dual-Plane SLA Engine v2 (`T3.1`) | Expand/contract migration + restore drill + zero fabricated `100%` SLA |
| **Gelombang 2** | `prometheus.yml` mTLS scrape, `chrony`/Corosync `knet`/`etcd` telemetry (`T1.7`–`T1.8`), **`opsanalytics/{cluster,clusterops}`** (`T.7` #1–#2), SSH key-gated script (`D2`) | `<= 5,000` series/node; quorum/TLS verified |
| **Gelombang 3** | Privilege-split **`sparkved-helper`** (`SO_PEERCRED`, `/run/sparkve-helper/helper.sock`, `B19`, `I2`), AppArmor `enforce` (`B9`, revoke `/etc/ceph/** r`), read-only helper allowlist (`smart.probe`, `ceph.stats`/`ceph.rbd`, `systemd.failed_units`, `backup.file_browse`, `orch.probe` strict `GET` for `docker.sock`/`podman.sock` + `T.7`) | Zero `ceph.client.admin.keyring` or `sparkved.env` exposure to web process |
| **Gelombang 4** | Per-VM `libvirt` & per-CT `cgroup v2` stats, adaptive `1s`/`15s` + OTLP/Influx/Graphite push (`T1.10`), **`7` remaining `T.7` Ops Analytics modules + `18+1` `/api/ops/*` APIs**, `70+` metrics / `24+` alerts / `32+` Grafana panels, Executive SLA PDF/CSV/JSON (`T3.4`), `SPKVBKP1` read-compat + `SPKVBKP2`, scrubbed `support-bundle` (`T3.10`), `internal/alerts` | Full `available`, `standalone_na` & fail-closed `503` (`unavailable`) verification |
| **Gelombang 5** | Capacity forecasting (`runwayDays`), seasonal `p10`/`p50`/`p90` baseline, anomaly detection (z-score/MAD), `N+1`/`N+2` evacuation simulator (`T3.5`), deterministic root-cause hints (`T3.6`), rightsizing → DRS (`T3.8`), optional showback (`T3.9`), `pg_stat_*` internals (`T1.9`), Patroni PG HA (`D3`) + Keepalived (`D4`) + WebAuthn bare-domain `RPID` | Load/soak/chaos tests (`pprof`) + **`G.5` Mandatory Google SRE PRR (`0` `FAIL`s)** |
| **Release Gate `v0.14.0`** | Modular Storage/Backup (`S.1`/`S.2`), canonical IA (`U`, `/api/storages/*`), zero diagonal ribbons (`U.5`), 16-ch manual (`docs/manual/`, `M`), Debian 13/14 ISO Builder (`I`), `X1`–`X16` clean-room improvements, `Q.0`–`Q.7` QA + fresh screenshots | `docs/dev/PRR_SCORECARD_v0.14.0.md` signed (`0` `FAIL`, `[E] EXTERNAL` kept explicit) |

### Dedicated `OPERATIONS` Telemetry & Analytics Modules (`T.7`)

Each of the `9` `OPERATIONS` submenu items (`src/components/Sidebar.tsx:68-81`, items `71–79`) gets its own isolated pure-Go package (`backend-go/internal/opsanalytics/<domain>/`), strict-TS module pair (`src/components/ops-analytics/<domain>/` + `src/utils/ops-analytics/<domain>.ts`), PG rollup `scope = 'ops:<domain>'`, and fail-closed HTTP `503` / `unavailable` (plus `standalone_na` for cluster modules) APIs (`GET /api/ops/{domain}/{telemetry,analytics}` + `GET /api/ops/summary`):

| # | Submenu (`domain`) | Go Package | Dedicated Functions (Go) | Canonical `v0.14.0` Location |
| --- | --- | --- | --- | --- |
| 1 | `cluster` | `opsanalytics/cluster` | `CollectClusterTelemetry`, `AnalyzeClusterHealth` | Datacenter → Cluster & HA |
| 2 | `cluster-ops` | `opsanalytics/clusterops` | `CollectClusterOpsTelemetry`, `AnalyzeClusterOps` | Datacenter → Cluster & HA (Ops) · Host → System & Updates |
| 3 | `docker` | `opsanalytics/docker` | `CollectDockerTelemetry`, `AnalyzeDockerWorkloads` | Extensions → Orchestrators → Docker *(optional)* |
| 4 | `podman` | `opsanalytics/podman` | `CollectPodmanTelemetry`, `AnalyzePodmanWorkloads` | Extensions → Orchestrators → Podman *(optional)* |
| 5 | `vagrant` | `opsanalytics/vagrant` | `CollectVagrantTelemetry`, `AnalyzeVagrantEnvironments` | Extensions → Orchestrators → Vagrant *(optional)* |
| 6 | `kubernetes` | `opsanalytics/kubernetes` | `CollectKubernetesTelemetry`, `AnalyzeKubernetesCluster` | Extensions → Orchestrators → Kubernetes *(optional)* |
| 7 | `migration` | `opsanalytics/migration` | `CollectMigrationTelemetry`, `AnalyzeMigrationPerformance` | Datacenter → Migration & Imports → Live Migrations |
| 8 | `vmware` | `opsanalytics/vmware` | `CollectVMwareTelemetry`, `AnalyzeVMwareImports` | Datacenter → Migration & Imports → VMware |
| 9 | `proxmox` | `opsanalytics/proxmox` | `CollectProxmoxTelemetry`, `AnalyzeProxmoxImports` | Datacenter → Migration & Imports → Proxmox |

---

## Verified Platform & Security Baselines (`2027-01-02`)

| Stack Layer | Baseline / Target | Verification Note |
| --- | --- | --- |
| **Host OS & Kernel** | Debian `13` Stable (`v0.13.x` active per `ADR-009`; `v0.14.0` target `D10`) | `v0.13.x` uses Debian `13` Stable (`linux-zabbly` `7.x` opt-in lab); `v0.14.0` reconciles `ADR-009` with `D10` (`zabbly-7.3-lts` pinned `7.3.*` + stock Debian signed GRUB fallback). |
| **Virtualization** | **QEMU `11.1.4`** (`1:11.1.4+ds-1~bpo13+2`), KVM, `libvirt 12.9.0`, `virtio-win-0.1.302` | Enforce **`CVE-2026-137688`** (`vhost-net` UAF) cold power-cycle / `SPARKVE_DISABLE_VHOST_NET=true` policy. |
| **Control Plane** | Go `1.27.5` · Node.js `26.15.1` LTS · Bun `1.5.0` · PG `17.12` live (`19` target) · etcd `3.7.5` | `pgx/v5 v5.14.1` patches `CVE-2026-41889`; Go `1.27.5` stdlib clean on `govulncheck`. |
| **Frontend Floors** | `vite ^8.4.6` · `react ^19.3.1` · `jspdf ^4.2.1` · `typescript ^7.1.2` | Locked versions **and** `package.json` caret floors are patched (`bun audit`: `0` vulnerabilities). |
| **Competitor Benchmarks** | Proxmox VE `9.3` · VMware vSphere/ESX `9.1.2` (`ESXi 8.0` EoGS Oct 11, 2027) · XenServer `9` | Functional targets only — zero proprietary code or unverified parity claims. |

## Non-Negotiable Preservation Commitments

- Do **not** replace working auth/audit/collector primitives with rewrites; fix targeted defects atomically.
- Do **not** claim VMware Fault Tolerance parity (`HA Restart != vSphere FT`) or mock/simulate production telemetry or console execution.
- Do **not** run builds, tests, or linters locally on macOS — execute 100% via `.env.vm` + `~/.gemini/config/scripts/vm-exec.sh`.
- Do **not** bump `package.json` ranges without regenerating `bun.lock` on the VM so `bun install --frozen-lockfile` CI remains green.
