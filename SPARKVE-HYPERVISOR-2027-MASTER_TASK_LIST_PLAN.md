# SPARKVE-HYPERVISOR-2027 — Master Engineering Plan & Task List

> **Single source of truth (`v0.15.1`, updated `2027-01-03`).** Historical `v0.13.x` milestones remain recorded below; `v0.14.3` clean public history (`8f24c14` / `v0.14.3-clean`), `6/6` live `sparkved-helper` executors (`16` allowlisted RPCs / `18` smoke checks per node under AppArmor `enforce`), bare-metal `7.3.11-sparkve-alsyundawy` kernel (`build-kernel.yml` run `53262739565`), greenfield UEFI `256/512/512` 3-node rollout, and `SPARKVE_CLUSTER_TOKEN` least-privilege `RoleAuditor` fix (`3fcdaf9`) are summarized in Sections 1 & 4. Task status legend:
>
> - **`[x] VERIFIED`**: Software engine, API, CLI/UI, automated tests (`-race` / unit / HTTP / CI), and/or live rollout complete and verified.
> - **`[~] PARTIAL`**: Core subsystem implemented and tested; deeper daemon mutation, federation, or rollback automation remains iterative.
> - **`[E] EXTERNAL`**: **Software engine, XML/argv builder, or harness is complete**, but *final qualification* requires assets outside repository control (licensed Microsoft Windows ISOs, physical bare-metal IPMI/Redfish BMC hardware, vendor HCL certification labs, or third-party penetration-test auditors).
>
> **Non-negotiable honesty rules:** Zero dummy telemetry, zero simulated execution, zero `HA Restart == vSphere FT` claims, zero unverified benchmark or certification claims.

- **Project:** `SparkVE-HyperVisor` (internal package: `sparkve`, Go daemon: `github.com/sparkve/sparkved`)
- **Branch / Visibility:** `main` (`https://github.com/alsyundawy/SparkVE-HyperVisor.git`, **`PUBLIC`**)
- **Repository Version:** **`0.15.1`** *(clean history `8f24c14` / `v0.14.3-clean`, prior `v0.15.0` live at `98ac8f6` on `node3 → node2 → node1` + `7.3.11-sparkve-alsyundawy`; companion release [`v0.14.3-iso`](https://github.com/alsyundawy/SparkVE-HyperVisor/releases/tag/v0.14.3-iso) `22` assets)*
- **Target Production OS:** Debian `13` Stable (`trixie`) & Debian `14` (`forky` preview/canary) (`x86_64`) + QEMU/KVM + `libvirt` + PostgreSQL (`17.12` live / `19` target, `0001`–`0004`) + Corosync + etcd
- **Functional Benchmarks:** Proxmox VE `9.3`, VMware vSphere/ESX `9.1.2` (`ESXi 8.0` EoGS Oct 11, 2027), Citrix XenServer `9` *(functional reference only; 100% open-source implementation)*
- **Build / Lint Policy:** **100% Zero-Local-Build** on macOS; all verification runs on Debian `13` VM **`build-vm`** (`.env.vm` + `~/.gemini/config/scripts/vm-exec.sh`) and automatic GitHub Actions.

---

## 1. Empirical Repository Inventory (`v0.15.1`, `2027-01-03`)

| Layer / Category | Path | Verified Count / Baseline | Notes |
| --- | --- | --- | --- |
| **Go Source & Tests** | `backend-go/` | `298` `.go` (`123` `*_test.go`, `71` pkg dirs), incl. `sparkved-helper` (pure-Go `vma.extract`, `SPARKVE_HELPER_ENABLE_APPLY=1` executors), `internal/smartclient`, `9/9` `opsanalytics/*`, `swtpm.go`, `priority_limit.go`, `sdnotify`, `secrets`, `webauthn` | `go-libvirt` pure Go, `pgx/v5 v5.14.1`, `creack/pty v1.1.25`, Gin `v1.13.0`, `//go:embed all:dist`, `CGO_ENABLED=0` |
| **Go REST / WS API** | `backend-go/internal/api/` | Gin `v1.13.0` (`gzip`/`cors`/`requestid`/`Recovery()`), RFC 9457 / RFC 6585, `PriorityLimiter` | Adds `POST /api/backups/swtpm/package`, `POST /api/cluster/locks/force-unlock`, `/api/ops/summary`, `/api/ops/{domain}/{telemetry,analytics}`, Dual-Plane SLA v2, `VerifySchemaVersion` boot check |
| **Go CLI & SDK** | `backend-go/cmd/sparkve-cli/`, `backend-go/pkg/sparkveclient/` | **`29` commands (`28` excl. `version`)** reusing `pkg/sparkveclient` | Adds `support-bundle`, `cluster promote`, `lock force-unlock` (remote API when `--dry-run=false` + `SPARKVE_URL`); TLS 1.2+, env token, no redirects, `16 MiB` cap |
| **Observability Assets** | `internal/metrics/`, `deploy/observability/` | **`110` non-meta `sparkve_*` metrics (`+ 2` meta gauges)**, **`29` alert rules (`29/29` `runbook:` deep-links)**, **`42` Grafana entries (`36` panels + `6` rows)** | `SparkVESLABurnRateTicket` (`3d+6h >= 1x`) included |
| **React / TypeScript SPA** | `src/` | React `19.3.1`, Vite `8.4.6`, Tailwind `4.3.5`, Font Awesome `7.3.1`, `@xterm/xterm 6.0.0`, TypeScript `7.1.2` | `4` mounted cluster ops tabs (`e6d3ec0`), `ConfirmButton` (`12` views), ARIA tablists (`10` components), `9/9` `ops-analytics` panels, Dual-Plane SLA v2, `chartsOnAuth=false`, no Bootstrap / no jQuery |
| **Dev/Preview Harness** | `server.ts`, `src/server/` | Express 5 harness | **`DEV/PREVIEW ONLY`** (`ADR-008`); vector `<path>` CAPTCHA + HTTP tests (`src/server/server.test.ts`) |
| **SQL Migrations** | `backend-go/migrations/` | **`8`** files (`0001`–`0004` + `*.down.sql`) | Partitioned `metric_rollups_{5m,1h,1d}`, `sla_targets`, non-retroactive `maintenance_windows`, `sla_incidents`, immutable `sla_reports`, `resource_locks`, `tasks`, `webauthn_credentials` |
| **OpenAPI Specification** | `docs/openapi.yaml` | OpenAPI `3.1.0` (`version: "0.15.1"`, **`170` unique paths / `196` HTTP ops**) | Documents `GET /api/instances/{id}/console/virt-viewer`, `429 CAPTCHA_LOCKED`, `swtpm/package`, `locks/force-unlock`, `login/mfa`, `mfa/totp/disable`, `webauthn/validate`, and `openbao/validate` |
| **Lockfiles & Supply Chain** | `bun.lock`, `backend-go/go.sum` | `1` JS lockfile (`package-lock.json` removed) | Keyless Cosign `SHA256SUMS.txt.bundle`; `bun audit` `0` vuln, `govulncheck` `0` vuln |
| **CI Workflows** | `.github/workflows/` | **`6`** (`ci`, `mega-linter`, `codeql`, `build-iso`, `build-kernel`, **`publish-iso-release`**) + `.github/dependabot.yml` (`bun`) | SHA-pinned, keyless Cosign `v3.1.5` in `ci.yml`, draft-first immutable ISO release publisher (`v0.14.3-iso`, `22` assets), bare-metal kernel run `53262739565` |
| **Manual & PRR Docs** | `docs/manual/`, `docs/dev/` | `17` manual `.md` (`README.md` + `01`–`16`), `PRR_SCORECARD_v0.14.{0,1,2,3}.md`, `PRR_SCORECARD_v0.15.0.md`, **`PRR_SCORECARD_v0.15.1.md`**, `ONCALL_ESCALATION_MATRIX.md`, `POSTMORTEM_TEMPLATE.md` | Honest zero-fabrication readiness tracking |
| **UI Screenshots** | `docs/screenshots/` | **`30`** PNGs (`00-auth-setup.png`–`29-auth-login.png`) | `v0.15.1` refreshed live, RFC 5737 / RFC 3849-redacted gallery |

---

## 2. Production Architecture & Non-Negotiable Rules (`ADR-001`–`ADR-011`)

```mermaid
flowchart TB
  UI["React 19 + Strict TS SPA (54 components, embedded via //go:embed)"]
  API["sparkved v0.15.1 (Go 1.27.5 + Gin v1.13.0 + RFC 9457, OpenAPI 3.1: 170 paths / 196 ops)"]
  DEV["server.ts (Dev / Preview Harness Only — ADR-008)"]
  PG["PostgreSQL (17.12 live / 19 target): 9-Table Write-Through, Audit, Outbox"]
  ETCD["Corosync 3.1.9 + etcd 3.7.5: Quorum & Fenced VM Leases"]
  DRV["LibvirtDriver (pure Go go-libvirt) + QEMU/KVM + OVMF + swtpm"]
  STORE["OpenZFS 2.4.5 + Ceph-RBD 18.2.7 + SMART/SAN Probes"]
  PKI["ECDSA P-256 Root CA + CSR Sign/Revoke + os.OpenRoot CRL (TLS 1.3)"]

  UI -->|"HTTPS + Bearer (in-memory)"| API
  UI -.->|"Dev only"| DEV
  API --> PG
  API --> ETCD
  API --> DRV
  API --> STORE
  API --> PKI
```

1. **Zero Dummy Data (`ADR-001`):** Unavailable hardware or services fail closed with `HTTP 503`.
2. **Server-Side Identity Only (`ADR-002`):** `X-SparkVE-Role` is rejected; Bearer tokens stay in React memory and are SHA-256-hashed on the server.
3. **Fresh-Install Default Login Policy:** Every fresh install (ISO, `.deb`, Standalone, or Cluster) seeds `admin@sparkve.local` / `sparkve-admin` (`RoleSuperAdmin`) when zero users exist and `SPARKVE_ADMIN_PASSWORD` is unset. Rotate after first sign-in; set `SPARKVE_DEV_DEFAULT_LOGIN=0` to disable default seeding or `SPARKVE_ADMIN_PASSWORD` to override it.
4. **Split State (`ADR-003`):** PostgreSQL owns durable IAM, inventory, audit chain, and outbox; Corosync/etcd own quorum & leases; `state.json` is dev fallback only when `SPARKVE_DATABASE_URL` is unset.
5. **Reconciliation (`ADR-007`):** `desired_state` (`PUT /api/cluster/desired-state/{id}`) is decoupled from `observed_state` (`GET /api/cluster/reconcile` stays advisory).
6. **Separate LXC Subsystem (`ADR-005`):** LXC is never emulated on QEMU.
7. **Honest Parity (`ADR-008`):** **`HA Restart != vSphere FT`**; DRS is advisory-first; Rust/C deferred post-`v1.0`. `sparkve-agent` runs inside single-binary `sparkved` (`backend-go/internal/agent/`), not a separate binary.
8. **Kernel & QEMU (`ADR-009`):** Production baseline is Debian `13` Stable kernel (`linux-zabbly` opt-in lab); cold power-cycle of running VMs is mandatory after QEMU patches (`CVE-2026-137688`).

---

## 3. Historical Security & Hygiene Findings (`F-01`–`F-10` + CodeQL `#1`–`#12`)

| ID | Area | Status (`v0.13.0`) | Remediation Evidence |
| --- | --- | --- | --- |
| `F-01` | Fail-open `DurableStore.load()` | **`[x] VERIFIED`** | Fail-closed lock (`503 STATE_STORE_LOCKED`), forensic `.corrupt.<ts>`, `os.OpenRoot`, optional HMAC-SHA256 |
| `F-02` | Injection `/etc/network/interfaces` | **`[x] VERIFIED`** | Allowlist interface regex, IP validation, `\r\n` rejection, `inet6 static` (TS + Go) |
| `F-03` | SSRF DNS rebinding & `::ffff:*` | **`[x] VERIFIED`** | DNS-resolving guard, blocks `::ffff:*`, `.local`/`.internal`, private/CGNAT + Redfish strict `env:` prefix allowlist & `SPARKVE_REDFISH_ALLOWED_HOSTS` |
| `F-04` | Global `nftables` `flush ruleset` | **`[x] VERIFIED`** | Scoped `flush table inet sparkve_firewall` |
| `F-05` | Simulated console / progress / fake node | **`[x] VERIFIED`** | Removed; honest `503` when backend unavailable |
| `F-06` | `LoginRateLimiter` OOM & `/setup` | **`[x] VERIFIED`** | Bounded `maxKeys=10_000` + TTL sweep + `express-rate-limit v8.7.6` + TOTP rate limiting |
| `F-07` | Audit chain truncation | **`[x] VERIFIED`** | `auditAnchorHash` + `auditTruncatedCount` + PG trigger `BEFORE UPDATE OR DELETE` |
| `F-08` | 20× sync probe & Go `RLock` | **`[x] VERIFIED`** | 30s TTL cache, `agent.Discover()` outside mutex, excludes `veth*`/`docker*`/`br-*` |
| `F-09` | Invalid `#vlan=` in QEMU preview | **`[x] VERIFIED`** | Fixed in `guestOsPresets.ts` and aligned with `qemu.go` Profiles A–L |
| `F-10` | Input validation & TS/Go parity | **`[x] VERIFIED`** | `validators.go`, trailing JSON `io.EOF`, full-PUT toggles, `503` (never `501`) |
| CodeQL `#1`–`#12` | Weak hash & missing rate limiting | **`[x] VERIFIED`** | HMAC/padded `timingSafeEqual`, `express-rate-limit@8.7.6`, `#3` dismissed false positive → **`0` open alerts** |

---

## 4. `v0.13.0` Release Upgrades Summary

- [x] **`CAPTCHA-01`** — Custom **8-character non-ambiguous SVG CAPTCHA** (`backend-go/internal/captcha/`, `GET /api/auth/captcha`, `src/components/AuthGate.tsx`) using CSPRNG `ACDEFGHJKLMNPQRTUVWXY34679`, single-use, `5m` TTL, zero external service.
- [x] **`VMIMPORT-01`** — **VMDK, OVA & Proxmox VE CT (`vzdump-lxc-*.tar.*`) inspection/conversion engines** (`backend-go/internal/vmimport/`, `POST /api/images/inspect-{vmdk,ova,ct}`) with anti-XXE XML parsing and zip-slip-confined `os.OpenRoot`.
- [x] **`BOOTSPLASH-01`** — Pure-Go 24-bit `640×480` BMP **`SparkVE-HyperVisor` ASCII-art boot logo** (`backend-go/internal/bootsplash/`, `GET /api/meta/boot-logo`) injected via SeaBIOS `fw_cfg` + SMBIOS `manufacturer=SparkVE-HyperVisor` for all non-LXC VMs.
- [x] **`TERM-PTY-01`** — **Interactive full PTY WebSocket Terminal** (`@xterm/xterm 6.0.0`, `@xterm/addon-fit 0.11.0`, `@xterm/addon-web-links 0.12.0`, `github.com/creack/pty v1.1.25`, `POST /api/terminal/ticket` SuperAdmin-only + `GET /api/terminal/ws`), preserving read-only host diagnostics.
- [x] **`OBS-SRE-01`** — **Deep Telemetry & SRE SLA Observatory** adapted from `SparkDNSGuard`, `SparkMailServer`, `SparkPanelHost`, and `SparkVPN-Manager` (`backend-go/internal/observability/`, `GET /api/telemetry/deep`, `POST /api/observability/sla/summary`, `ReportsView.tsx` — per-core `/proc/stat`, slab/dirty/pageTables, Linux PSI, error budget, `1h`/`6h` burn rate, MTTD/MTTR, `p50`/`p95`/`p99`, perceptual `log1p` heatmap).
- [x] **`GIN-RFC-01`** — Wrapped `sparkved` HTTP mux with **Gin `v1.13.0`** + `gin-contrib/gzip v1.2.12`, `gin-contrib/cors v1.7.13`, `gin-contrib/requestid v1.0.12`, and `gin.Recovery()`. Standardized **RFC 9457 Problem Details** (`application/problem+json`) + **RFC 6585 `Retry-After`** ([`docs/SPARKVE_RFC_COMPLIANCE.md`](./docs/SPARKVE_RFC_COMPLIANCE.md)).
- [x] **`UI-FA-01`** — Colorful modern **Tailwind v4 + Font Awesome `7.3.1`** UI/UX (`@fortawesome/fontawesome-free 7.3.1`). Intentionally excludes **Bootstrap** and **jQuery** to avoid CSS cascade collisions with Tailwind v4 `@layer` and React 19 virtual-DOM conflicts.
- [x] **`OAS-136-01`** — Expanded **`docs/openapi.yaml`** from `127` → **`136`** unique paths (`152` → **`161`** HTTP ops). Verified `167` `.go` / `67` `*_test.go` / `45/45` `-race` `ok`, CWV `LCP 452 ms` / `INP 104 ms` / `CLS 0.0249`, and `30` fresh `v0.13.0` screenshots.

### Prior `v0.12.1` Baseline Upgrades (Retained)

- [x] **`PG-SEQ-01` (`v0.12.1`)** — `MaxAuditIDSeq(ctx)` fix resolving `SQLSTATE 23505` `audit_log_id_key` collision across restarts.

- [x] **`PG-WT-01`** — Full **9-table PostgreSQL write-through** (`storage_pools`, `networks`, `firewall_rules`, `snapshot_policies`, `integration_connections`, `migration_plans`, `backup_jobs`, `audit_log`, `domain_events`) with atomic **drop/error counters** in `internal/api/pg_sync.go`.
- [x] **`SEC-REDFISH-01`** — Strict Redfish **`env:` prefix allowlist** (no unsafe secret sources) alongside `SPARKVE_REDFISH_ALLOWED_HOSTS` SSRF guard and zero request-tainted URL fields.
- [x] **`QGA-FIX-01`** — Removed dead branch in QGA Unix-socket client/handler path.
- [x] **`CRL-ATOMIC-01`** — CRL persistence upgraded to **`os.OpenRoot` atomic temp-file save** (`internal/pki/crl.go`).
- [x] **`EXECUTIL-01`** — Extracted shared **`internal/executil`** helper for bounded shell-free command execution.
- [x] **`CLI-SDK-01`** — Refactored **`sparkve-cli`** (`25` commands) to reuse **`pkg/sparkveclient`** instead of duplicating HTTP client code.
- [x] **`RECON-DS-01`** — Added **`PUT /api/cluster/desired-state/{id}`** to persist explicit `ADR-007` desired VM state.
- [x] **`WS-ORIGIN-01`** — Added WebSocket **`Origin` check** on `GET /api/instances/{id}/console/ws`.
- [x] **`MFA-RL-01`** — Added **TOTP rate limiting** on MFA verification/confirmation routes.
- [x] **`UI-WIRE-22`** — Wired **`22` previously unexposed API panels** across the React UI.
- [x] **`OAS-FULL-01`** — Expanded **`docs/openapi.yaml`** (OpenAPI `3.1.0`) to cover all `v0.12.x` unique Go API paths (`127`/`152`; expanded to `136`/`161` in `v0.13.0`).
- [x] **`DOCS-PNG-01`** — Deleted `4` orphaned root `v6-*.png` screenshots, reconciled docs to **`v0.13.0`**, and refreshed all `30` `v0.13.0` PNGs in `docs/screenshots/` (`22` viewports / `175/175` full-tier / `265` checks, `0` errors).

---

## 5. Complete Task List by Track (`Track 0` → `Track 10`)

### Track 0 — Foundation Hardening, Security & Supply Chain (`v0.1.1`) — **VERIFIED**

- [x] **`SEC-FIX-01`–`08`** — All `F-01`–`F-10` findings closed and regression-tested.
- [x] **`DEP-SEC-01`** — Caret floors tightened (`vite ^8.4.6`, `react ^19.3.1`, `express-rate-limit ^8.7.6`), `bun.lock` sole lockfile, `bun audit` `0` vuln.
- [x] **`CVE-QEMU-01`** — `QEMUOptions{DisableVhostNet}` + cold power-cycle policy for `CVE-2026-137688`.
- [x] **`HYG-01`–`06`** — `qxldod` added, TS/Go parity closed, `AbortController`/visibility pause, dead deps & `package-lock.json` removed, modal a11y, `0` `eslint-disable`, `HA Restart != vSphere FT`.
- [x] **`QA-01`–`03`** — `src/server/server.test.ts`, TS/Go `-race` tests, VM `.env.vm` active.
- [x] **`DOC-00`–`02`** — `ADR-001`–`ADR-011` and docs reconciled to **`v0.13.0`** (incl. `docs/SPARKVE_RFC_COMPLIANCE.md`).

### Track 1 — Convergence, Single-Binary Go, Gin `v1.13.0`, OpenAPI & PostgreSQL (`v0.1.2`–`v0.13.0`)

- [~] **`ARCH-01`** — Hash routing (`src/utils/hashRoute.ts`) & `useEventStream` extracted; optional split of dev-only `server.ts` (`2,492`L) and `App.tsx` (`1,268`L) remains open.
- [x] **`ARCH-02`** — `router.go` modularized into `auth.go`, `validators.go`, `windows_profiles.go`, `pg_sync.go`, and `handlers_{storage,network,backups,enterprise,images,observability,v040,v060,v070,v080,v090,v100,v120,v130}.go` (`1,974L → 1,216L`).
- [x] **`ARCH-03`** — OpenAPI `3.1.0` (`docs/openapi.yaml`) covering all unique Go API paths + cursor pagination `GET /api/audit?limit=&after=`.
- [x] **`ARCH-04`** — Go `/api/auth/*` (`pbkdf2-sha256` `600k`), fail-closed `state.json`, `/api/windows/profiles`, 26 Linux probes, `5/5` diagnostics.
- [x] **`ARCH-05`** — Migrations `0001`–`0003` + `*.down.sql`, `pgx/v5 v5.14.1` (`CVE-2026-41889` patched), parameterized CRUD (`internal/db/entities.go`), `GET /api/system/db-entities`, and **full 9-table PG write-through + drop/error counters** (`internal/api/pg_sync.go`).
- [x] **`ARCH-06`** — SSE Hub (`GET /api/events`, `Last-Event-ID`), `useEventStream`, `GET /api/system/outbox`, and `POST /api/system/outbox/dispatch`.
- [x] **`ARCH-07`** — `//go:embed all:dist` single-binary `sparkved` live at `https://sparkve.example.com`.

### Track 2 — Functional Hypervisor Foundation & In-Process Node Agent

- [x] **`GO-01`** — Static zero-CGO build & `-race` test suite on Debian `13` VM and GitHub Actions Go `1.27.5`.
- [~] **`AGENT-01`** — In-process `sparkve-agent` (`backend-go/internal/agent/`): 26 Linux probes, ZFS, Ceph/RBD, Corosync, etcd, peer federation, `hardware.go`; BMC firmware telemetry pending.
- [x] **`AGENT-02`** — `internal/pki/{ca,enroll,crl}.go` (`LoadRootCA`, `SignNodeCSR`, **`os.OpenRoot` atomic temp-file CRL persistence**), `POST /api/cluster/enroll`, `POST /api/cluster/ca/revoke`.
- [~] **`HYP-01`** — `digitalocean/go-libvirt` pure Go live (`libvirt 12.9.0`, `0660` socket, `qemu-img`/RBD + `cloud-localds`, resize, snapshots); unwired paths return `503`.
- [x] **`HYP-02`** — `qemu.go` aligned with Profiles A–L + `DisableVhostNet`.
- [x] **`HYP-03`** — `internal/reconcile/loop.go` wired to `GET /api/cluster/reconcile` & **`PUT /api/cluster/desired-state/{id}`** (`ADR-007` advisory drift).
- [x] **`HYP-04`** — `internal/console/{ticket,qga_client,ws_relay}.go`: HMAC tickets, QGA Unix-socket client (**dead-branch fix** in `v0.12.1`), RFC 6455 WS console relay with **`Origin` check** (`v0.12.1`).
- [x] **`INS-01`–`02`** — `deploy/installer/{install-sparkve-debian13.sh,preseed-debian13.cfg,build-iso.sh}`. *(`[E] EXTERNAL`: bare-metal UEFI/RAID/HBA qualification on physical server hardware.)*

### Track 3 — Enterprise VM, Windows Optimization & LXC

- [~] **`VM-01`** — `internal/vmops/` + `POST /api/instances/hotplug/validate`; live QMP/libvirt hotplug pending.
- [x] **`IMG-UPLOAD-01`** — Streaming `512 MiB` `os.OpenRoot` ISO/QCOW2 upload.
- [~] **`VM-02`** — `internal/vmops/` snapshot chain validator + live `POST /api/snapshots/run`.
- [~] **`VM-03`** — `internal/cloudinit/` anti-CRLF NoCloud renderer + `BuildCloudInitISO`.
- [x] **`VM-04`** — `internal/iommu/{check,vfio_xml}.go` (`GET /api/host/iommu-check`, `POST /api/host/vfio-xml`, `sparkve-cli vfio-xml`).
- [x] **`WIN-01`** — `internal/winprofile/guard.go` + `POST /api/windows/profiles/validate` + UI Security Guard.
- [x] **`WIN-02`** — `internal/catalog/virtiowin.go` (9 driver families incl. `qxldod`, SHA-256) + `GET /api/catalog/virtio-win`.
- [E] **`WIN-03`–`04`** — `internal/winprofile/domain_xml.go` (`POST /api/windows/domain-xml`) + `deploy/benchmarks/run-windows-diskspd.ps1` **complete**; *final boot & DiskSpd scores require licensed Microsoft Windows ISOs*.
- [~] **`LXC-01`–`02`** — `internal/lxc/{spec,lifecycle,exec}.go` (`GET /api/lxc/containers`, `POST /api/lxc/command-preview`, `sparkve-cli lxc-list`); daemon start/stop execution pending.

### Track 4 — Storage, Ceph RBD, SMART & SDN Networking

- [~] **`ST-01`–`03`** — OpenZFS `2.4.5`, Ceph `18.2.7` RBD CRUD, `internal/smart/san_probe.go` (`GET /api/storage/discovery`, `sparkve-cli storage-discovery`); automated NFS/iSCSI/NVMe-oF mount lifecycle pending.
- [x] **`ST-04`** — `internal/smart/{smart,probe}.go` (`GET /api/host/smart`, `sparkve-cli smart`).
- [~] **`NW-01`–`04`** — `internal/netapply/{tx,diff}.go`, `internal/sdn/{sdn,probe}.go` (`GET /api/network/runtime`, `POST /api/network/dry-run`, `POST /api/network/sdn/preview`), scoped `sparkve_firewall` & IPAM full-PUT CRUD; live netlink/OVS/FRR EVPN apply + watchdog rollback pending.

### Track 5 — Cluster, Consensus & High Availability

- [~] **`CL-01`–`03`** — Corosync `3.1.9` (`3/3`), etcd `3.7.5` (`3/3`), peer federation, quorum-safe maintenance (`409`), `internal/cluster/lease.go`; external QDevice host & auto-evacuation pending.
- [E] **`HA-01` & `HA-03`** — `internal/fence/fence.go` (IPMI argv, Redfish HTTPS client with **`env:` prefix allowlist** & `SPARKVE_REDFISH_ALLOWED_HOSTS` SSRF guard, `/dev/watchdog` probe, `POST /api/cluster/fence/{plan,redfish-reset}`) **complete**; *live fencing drill requires physical BMC hardware*.
- [x] **`HA-02`** — `internal/ha/statemachine.go` + `GET /api/cluster/ha/admission` (N+1) + UI card.

### Track 6 — Live Migration, DRS & Cross-Hypervisor Imports

- [~] **`MIG-01`–`02`** — `internal/migrate/{preflight,exec}.go` (TLS-only `qemu+tls://`, `rbd cp`, `virt-v2v` builder); live libvirt migration stream & `migrate-rbd` remain `503`.
- [x] **`MIG-03`** — `internal/drs/advisor.go` + `GET /api/cluster/drs/recommendations` (advisory only).
- [x] **`MIG-04`** — `internal/vma/{header,extract}.go` native Go `.vma` inspector (`POST /api/integrations/proxmox/vma/inspect`, `os.OpenRoot`).

### Track 7 — Backup, Encryption & Disaster Recovery

- [~] **`BKP-01`–`03`** — `internal/backup/{archive,restore}.go` (`SPKVBKP1` AES-256-GCM, constant-time SHA-256, `SelectGFS`, `RPOCheck`); QEMU dirty-bitmap runner, S3/NFS offload & bootable restore disk runner remain `503`.

### Track 8 — Enterprise Security, IAM, mTLS & Supply Chain

- [~] **`IAM-01`–`02`** — `internal/{oidc,saml,ldapauth}/` + `internal/totp/store.go` (replay-guarded enrollment, 6 SHA-256 recovery codes, **`v0.12.1` TOTP rate limiting**); persistent OIDC/SAML/LDAP sessions & WebAuthn pending.
- [x] **`IAM-03`** — `internal/abac/policy.go` deny-overrides-allow + tenant isolation.
- [~] **`IAM-04`** — `internal/pki/{ca,enroll,crl}.go` TLS 1.3 mTLS + CSR sign/revoke + `os.OpenRoot` atomic CRL; Vault secret rotation pending.
- [x] **`HOSTSEC-01`** — `deploy/systemd/sparkved.service` (`SPARKVE_ENV=production`), AppArmor profile, `0660` libvirt sockets.
- [~] **`HOSTSEC-02`** — `internal/siem/rfc5424.go` + `GET /api/audit/siem-export` + `sparkve-cli siem-export`. *(`[E] EXTERNAL`: independent third-party penetration test.)*
- [x] **`SC-01`** — Packaging script (`sparkve-hypervisor_0.13.2_amd64.deb`) + `.sha256` + CycloneDX `sbom.cdx.json` + `deploy/packaging/verify-release.sh`.
- [x] **`SC-02`** — `CodeQL v4`, `gosec`, `govulncheck`, `bun audit`, Trivy, `MegaLinter v10.2.0` (`0` open CodeQL alerts).

### Track 9 — Observability, Ecosystem, Multi-Tenancy & Rolling Upgrades

- [x] **`OBS-01`–`02`** — Prometheus `GET /api/metrics`, alerts/Grafana JSON, TSDB `1h`/`24h`/`7d`/`30d` (`GET /api/telemetry/history`).
- [x] **`ECO-01`** — `sparkve-cli` (`25` commands reusing `pkg/sparkveclient` in `v0.12.1`).
- [~] **`ECO-02`–`04`** — Terraform starter (`deploy/terraform/`), Ansible playbook + example inventory (`deploy/ansible/`), `internal/orchestrator/runtime.go` (`GET /api/orchestrators/{kind}/runtime`); full Terraform Plugin Framework provider & daemon runners pending.
- [x] **`TEN-01`** — `internal/tenant/quota.go` wired to `POST /api/tenants/quota/check` (`409` on breach + showback).
- [~] **`UPD-01`** — `internal/upgrade/{plan,apt_probe}.go` (Ed25519 verifier, drain planner, `GET /api/system/updates/pending`); live package apply/rollback pending.

### Track 10 — Fault Injection, HCL & Production GA (`v1.0.0`)

- [E] **`FI-01`–`02` / `HCL-01` / `GA-01`** — `internal/chaos/slo.go` (`POST /api/cluster/slo/calculate`) **complete**; *power-loss drills, vendor HCL certification (Dell/HPE/Lenovo/Supermicro), and external pen-test require physical labs & auditors*.

---

## 6. Open Decisions

- ~~Kernel baseline (`ADR-009`)~~ — **CLOSED** (Debian `13` Stable kernel; `linux-zabbly` opt-in lab only).
- ~~Canonical JS lockfile (`package-lock.json` vs `bun.lock`)~~ — **CLOSED** (`bun.lock` sole lockfile).
- ~~Dead dependencies (`@google/genai`, `dotenv`, `autoprefixer`)~~ — **CLOSED** (removed).
- ~~`.env.vm` & 3-node nested lab~~ — **CLOSED** (`build-vm` + `node1`–`node3`).
- **Remaining:** Disposition of dev-only `server.ts` post-`v1.0.0`, plus external lab assets (physical BMC, licensed Windows ISOs, HCL servers, third-party pen-test auditor) for `[E] EXTERNAL` items.

## 7. Canonical Verification Command (VM-Only, Zero Local Build)

```bash
/usr/local/bin/bash ~/.gemini/config/scripts/vm-exec.sh run -- '
  bun install --frozen-lockfile && bun audit &&
  npm run lint && npx tsc --noEmit --noUnusedLocals --noUnusedParameters &&
  npm test && npm run build &&
  cd backend-go && test -z "$(gofmt -l .)" &&
  go vet ./... && golangci-lint run ./... &&
  gosec -quiet ./... && govulncheck ./... &&
  go test -race -count=1 ./...
'
```
