# SparkVE — Current State Repository Audit

**Reference Date:** `2027-01-03`
**Audited Version:** `0.15.1` *(clean public history `8f24c14` / `v0.14.3-clean`, live rollout on `node3 -> node2 -> node1`, custom bare-metal kernel `7.3.11-sparkve-alsyundawy` from `build-kernel.yml` run `53262739565`, companion ISO release [`v0.14.3-iso`](https://github.com/alsyundawy/SparkVE-HyperVisor/releases/tag/v0.14.3-iso) `22` assets; 6-char case-sensitive disjoint bright 6-color `600×108` Go Bold tilted PNG CAPTCHA + `120/min` + `10x/15m` lock, fresh-install default `admin@sparkve.local` / `sparkve-admin`, centered `DashboardFooter`, `xterm.js` `42`-snippet drawer + AppArmor `bash ix` under `NoNewPrivileges=true` + `bash-completion`, Serial/VNC/SPICE tabs + `.vv` descriptor, helper-backed `docker`/`podman`/`vagrant` + `kubernetes` client probes, official APT repo setup script, ISO >1 GiB audit + `server-slim` profile; `sparkved` + `sparkved-helper` `6/6` live executors `16` allowlisted RPCs (`18` smoke checks) under AppArmor `enforce` + `sparkve-cli` `29` commands / `28` excl. `version`; `298` `.go` / `123` `*_test.go` / `71` pkg dirs; `88` `.ts`/`.tsx` / `5` `*.test.ts` (`44/44`) / `54` `.tsx` in `src/components/`; `0001`–`0004` migrations; `110` non-meta `sparkve_*` metrics + `2` meta gauges; `29` runbook-linked alert rules; `42` Grafana entries (`36` panels + `6` rows); `6` CI workflows + `.github/dependabot.yml` `bun`)*
**Verification Environment:** Dedicated Debian `13` build/lint VM (`build-vm`, `.env.vm` + `vm-exec.sh`) + automatic SHA-pinned GitHub Actions (`SparkVE CI` w/ keyless Cosign, `MegaLinter v10.2.0`, `CodeQL v4`, plus `build-iso.yml`, `build-kernel.yml`, and `publish-iso-release.yml`).

## 1. Current Repository Architecture (`v0.15.1`)

| Path | Layer | Role | Status (`v0.15.1`) |
| --- | --- | --- | --- |
| `backend-go/cmd/sparkved/` | Go Control Plane | Production single binary (`//go:embed all:dist`, `CGO_ENABLED=0`, in-process `internal/agent/`, `SPARKVE_CLUSTER_TOKEN` least-privilege `RoleAuditor` `3fcdaf9`, `VerifySchemaVersion` boot check, `PriorityLimiter`, `Type=notify`, `CPUQuota=200%`, `OnFailure=sparkve-failure-notify@%n.service`) | `VERIFIED` (`v0.15.0` live `3/3`; `v0.15.1` pending) |
| `backend-go/cmd/sparkved-helper/` | Privileged Helper | Root RPC helper (`SO_PEERCRED` over `/run/sparkve-helper/helper.sock`, `Type=notify`, `WatchdogSec=30s`, `CPUQuota=100%`, pure-Go `vma.extract`, `SPARKVE_HELPER_ENABLE_APPLY=1`-gated `network.apply`/`firewall.apply` dead-man rollback + `6/6` live executors `sdn.apply`/`lxc.*`/`virtv2v.run`/`storage.mount`/`apt.apply`) | `VERIFIED` (`16` RPCs / `18` smoke checks live `3/3`) |
| `backend-go/cmd/sparkve-cli/` | Go CLI (`ECO-01`) | Stdlib-only CLI (`29` commands / `28` excl. `version`, reusing `pkg/sparkveclient`, incl. `support-bundle`, `cluster promote`, `lock force-unlock` w/ remote POST) | `VERIFIED` |
| `backend-go/internal/api/` | Go REST/WS/SSE API | Gin `v1.13.0` (`gzip`/`cors`/`requestid`/`Recovery()`), RFC 9457 / RFC 6585, `POST /api/backups/swtpm/package`, `POST /api/cluster/locks/force-unlock`, `PriorityLimiter`, `9/9` `/api/ops/{domain}/*`, Dual-Plane SLA v2, `pg_sync.go` | `VERIFIED` |
| `backend-go/internal/db/` & `migrations/` | PostgreSQL Pool & DDL | `pgx/v5 v5.14.1` (`CVE-2026-41889` patched), `8` files (`0001`–`0004` + `*.down.sql`), partitioned `metric_rollups_{5m,1h,1d}`, `sla_*`, `resource_locks`, `tasks`, `webauthn_credentials` | `VERIFIED` |
| `deploy/observability/` | Monitoring & Alerts | `110` non-meta `sparkve_*` metrics (`+ 2` meta gauges, `internal/metrics/prometheus.go`), `29` alert rules (`29/29` `runbook:` deep-links to `docs/manual/01`–`16-*.md`), `42` Grafana entries (`36` panels + `6` rows) | `VERIFIED` (live firing drill pending) |
| `docs/manual/` & `docs/dev/` | Manual & PRR | `16` manual chapters + `README.md`, `PRR_SCORECARD_v0.14.{0,1,2,3}.md`, `PRR_SCORECARD_v0.15.0.md`, **`PRR_SCORECARD_v0.15.1.md`**, `ONCALL_ESCALATION_MATRIX.md`, `POSTMORTEM_TEMPLATE.md` | `VERIFIED` |
| `backend-go/internal/executil/` | Shared Exec Helper | Bounded shell-free command execution helper | `VERIFIED` |
| `backend-go/internal/hypervisor/` | Virtualization Driver | Pure-Go `go-libvirt` + `qemu-img`/RBD + `cloud-localds` provisioning | `VERIFIED` (live on `node1`–`node3`) |
| `backend-go/internal/agent/` | In-Process Node Agent | 26 cached Linux probes + sysfs HW + ZFS, Ceph/RBD, Corosync, etcd, peer federation | `PARTIAL` (BMC telemetry pending) |
| `backend-go/internal/{captcha,vmimport,bootsplash,observability}/` | Core Engines | 6-char case-sensitive disjoint `600×108` Go Bold tilted PNG CAPTCHA (`120/min`, `10x/15m` lock), VMDK/OVA/CT inspector (`os.OpenRoot`, anti-XXE, zip-slip safe), pure-Go `640×480` BMP SeaBIOS `fw_cfg` boot logo + SMBIOS, Deep Telemetry & SRE SLA Observatory | `VERIFIED` |
| `backend-go/internal/{console,fence,pki,totp,winprofile,lxc,smart,sdn,vma,chaos,upgrade,migrate,backup,drs,ha,reconcile,orchestrator,tenant,abac,oidc,saml,ldapauth,siem,tsdb,metrics,events,catalog,cloudinit,cluster,iommu,kvm,netapply,vmops}/` | Enterprise Engines | Core engines, probes, validators, XML/argv builders, PTY WS (`creack/pty v1.1.25`), RFC 6455 WS relay + `Origin` check, QGA dead-branch fix, Redfish `env:` allowlist, atomic `os.OpenRoot` CRL | `VERIFIED` / `PARTIAL` / `EXTERNAL` (see Matrix) |
| `src/` | React 19 UI | `88` `.ts`/`.tsx` in `src/` (`54` `.tsx` in `src/components/` incl. `DashboardFooter.tsx`, `5` `*.test.ts`), Tailwind v4 + Font Awesome `7.3.1` (no Bootstrap / no jQuery), `@xterm/xterm 6.0.0`, `AuthGate.tsx` (PNG CAPTCHA + two-step TOTP MFA + zero-scroll 720p layout + two-line footer), `ConfirmButton`, lazy `OverviewView`/`vendor-charts`, SRE Observatory (`ReportsView.tsx`) | `VERIFIED` |
| `server.ts` | Express 5 Harness | **Dev/preview only** (`ADR-008`, `92`+ routes, dev SVG CAPTCHA fallback) | `VERIFIED` (HTTP tests in `src/server/server.test.ts`) |
| `docs/openapi.yaml` | API Contract | OpenAPI `3.1.0` (`version: "0.15.1"`, `170` unique paths / `196` HTTP ops, incl. `swtpm/package`, `locks/force-unlock`, `virt-viewer`, `login/mfa`, `mfa/totp/disable`, `webauthn/validate`, `openbao/validate`) | `VERIFIED` |
| `docs/SPARKVE_RFC_COMPLIANCE.md` | RFC Standards | RFC 9457 Problem Details, RFC 6585 `Retry-After`, RFC 6455, RFC 5424, RFC 4515 compliance map | `VERIFIED` |
| `docs/screenshots/` | UI Gallery | `30` refreshed `v0.15.1` PNGs (`18` viewports incl. `360×780`, `412×915`, `780×360` + Terminal `852×393` + `7` desktop login fit heights, `AUTH_LCP_MS=512`, `OVERFLOW_FAILURES=0`, `LOGIN_DESKTOP_Y_OVERFLOW=0`, `BROWSER_ERRORS=0`, Chromium only) | `VERIFIED` |
| `.github/workflows/` | Public CI/CD | Automatic `ci.yml` (dynamic `package.json` version + keyless Cosign `SHA256SUMS.txt.bundle`), `mega-linter.yml`, `codeql.yml`, `build-iso.yml`, `build-kernel.yml` (`53262739565`), draft-first `publish-iso-release.yml` (`v0.14.3-iso`), `.github/dependabot.yml` (`bun`) | `VERIFIED` (`0` open CodeQL alerts) |

## 2. Classification Key

- **A** — `VERIFIED` (implemented and verified in VM/CI/live lab)
- **B** — Implemented, deeper integration/automation pending (`PARTIAL`)
- **C** — Partial subsystem (`PARTIAL`)
- **E** — Engine/harness complete; final qualification requires external hardware/media/auditor (`EXTERNAL`)

## 3. Audit Matrix (`AUDIT-001` → `AUDIT-020`)

| ID | Area | Pre-Audit Class | Current Class (`v0.15.1`) | Current Verified State |
| --- | --- | --- | --- | --- |
| `AUDIT-001` | Repository structure | A | **A (`VERIFIED`)** | Clean tracked `origin/main`, `4` orphaned root `v6-*.png` deleted, `30` fresh `v0.13.0` PNGs verified |
| `AUDIT-002` | Implementation inventory | A | **A (`VERIFIED`)** | Shared `internal/executil`, `internal/smartclient`, `captcha`/`vmimport`/`bootsplash`/`observability` engines, `sparkved-helper` (`16` allowlisted RPCs / `18` smoke checks), `sparkve-cli` (`29` commands / `28` excl. `version`) |
| `AUDIT-003` | Frontend architecture | B | **A (`VERIFIED`)** | React `19.3.1`, strict TS `7.1.2`, Tailwind `4.3.5`, Font Awesome `7.3.1` (no Bootstrap / no jQuery), `@xterm/xterm 6.0.0`, PNG CAPTCHA + TOTP MFA + zero-scroll login, SRE Observatory |
| `AUDIT-004` | Go backend architecture | C | **A (`VERIFIED`)** | Single-binary `sparkved` wrapped with Gin `v1.13.0` (`gzip`/`cors`/`requestid`/`Recovery()`), RFC 9457 / RFC 6585, in-process `internal/agent/` |
| `AUDIT-005` | TypeScript API inventory | C | **A (`VERIFIED`)** | Dev/preview harness (`server.ts`) covered by `src/server/server.test.ts` (`44/44`) |
| `AUDIT-006` | API contract consistency | C | **A (`VERIFIED`)** | OpenAPI `3.1.0` (`docs/openapi.yaml`: `170` unique paths / `196` HTTP ops) + RFC 9457 Problem Details + RFC 6585 `Retry-After` + `503` fail-closed contract |
| `AUDIT-007` | QEMU/KVM implementation | E | **A (`VERIFIED`)** | Pure-Go `go-libvirt` + `qemu-img`/RBD + `cloud-localds` + pure-Go `640×480` BMP `SparkVE-HyperVisor` SeaBIOS `fw_cfg` boot logo + SMBIOS + `SPARKVE_DISABLE_VHOST_NET` (`CVE-2026-137688`) |
| `AUDIT-008` | VM lifecycle & console | H | **C (`PARTIAL`)** | Lifecycle + SuperAdmin PTY WS terminal (`creack/pty v1.1.25`) + QGA (dead-branch fix) + WS relay (`Origin` check); live QMP hotplug & linked clones pending |
| `AUDIT-009` | Storage & import | E | **C (`PARTIAL`)** | OpenZFS `2.4.5`, Ceph `18.2.7` RBD CRUD, `512 MiB` ISO upload, SMART/SAN probes, `internal/vmimport/` VMDK/OVA/CT inspector (`os.OpenRoot`); automated NFS/iSCSI/NVMe-oF mount lifecycle pending |
| `AUDIT-010` | Networking implementation | C | **C (`PARTIAL`)** | Anti-CRLF `interfaces`, dry-run diff, SDN preview, live `network/runtime` probe, IPAM/Firewall full-PUT; netlink/OVS/FRR EVPN apply + rollback pending |
| `AUDIT-011` | Cluster implementation | F | **C (`PARTIAL`)** | Corosync `3.1.9` (`3/3`), etcd `3.7.5` (`3/3`), peer federation, `PUT /api/cluster/desired-state/{id}`, advisory reconcile; QDevice host pending |
| `AUDIT-012` | HA & fencing | F | **E (`EXTERNAL`)** | HA state machine, N+1 admission, IPMI/watchdog/Redfish (`env:` allowlist + SSRF guard) complete; physical BMC drill required |
| `AUDIT-013` | Backup implementation | H | **C (`PARTIAL`)** | `SPKVBKP2` AES-256-GCM, `swtpm/package`, GFS, RPO, durable schedules & live snapshots; dirty-bitmap/S3/bootable restore return `503` |
| `AUDIT-014` | Authentication, CAPTCHA & MFA | H | **A (`VERIFIED`)** | Custom 6-char unique disjoint `600×108` Go Bold tilted PNG CAPTCHA (`internal/captcha/`, `ADEHMRT`/`bfgnpy`/`23478`, `120/min`, `10x/15m` `429 CAPTCHA_LOCKED`), fresh-install default `admin@sparkve.local` / `sparkve-admin`, PBKDF2/scrypt + Bearer SHA-256 + two-step TOTP MFA (`503` fail-closed without key) + atomic `os.OpenRoot` CRL |
| `AUDIT-015` | RBAC / ABAC | H | **A (`VERIFIED`)** | Server-side RBAC + `internal/abac/` deny-overrides-allow; SuperAdmin PTY ticket gate; `X-SparkVE-Role` removed |
| `AUDIT-016` | Telemetry & SRE | H | **A (`VERIFIED`)** | Real `/proc`, 26 cached probes, Prometheus `/api/metrics` (`110` non-meta metrics), `29` runbook-linked alerts, `42` Grafana entries, bounded TSDB, Dual-Plane SLA v2 (`internal/observability/`) |
| `AUDIT-017` | Database persistence | G | **A (`VERIFIED`)** | PG `17.12` + `pgx/v5 v5.14.1` + `0001`–`0004` + `*.down.sql` + partitioned rollups + `VerifySchemaVersion` + full 9-table write-through + `MaxAuditIDSeq` |
| `AUDIT-018` | CI/CD | B | **A (`VERIFIED`)** | Automatic SHA-pinned `ci.yml`, `mega-linter.yml`, `codeql.yml` (`0` open CodeQL alerts) |
| `AUDIT-019` | Dependencies & vulns | A | **A (`VERIFIED`)** | `bun audit` `0` vuln (patched `vite ^8.4.6`, `react ^19.3.1`), `govulncheck`/`gosec` clean, `bun.lock` sole lockfile |
| `AUDIT-020` | Documentation accuracy | C | **A (`VERIFIED`)** | Reconciled to **`0.15.1`** with `docs/manual/` (`16` ch), `PRR_SCORECARD_v0.15.1.md`, `ONCALL_ESCALATION_MATRIX.md`, `POSTMORTEM_TEMPLATE.md`, and `docs/SPARKVE_RFC_COMPLIANCE.md` |
