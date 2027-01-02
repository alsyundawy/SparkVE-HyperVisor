# SparkVE — Engineering Decision Records (ADRs)

**Version:** `0.15.1` · **Reference Date:** `2027-01-03`

## ADR-001: Zero Dummy Data & Fail-Closed `503` on Missing Hypervisor

- **Decision:** Remove `createSeedCluster()`, `Math.random()`, and `Math.sin()` from all production paths. Endpoints requiring unavailable KVM/QEMU/libvirt/Ceph/backup/console daemons return `503 Service Unavailable` with explicit diagnostics.
- **Rationale:** Fabricated metrics hide real failures and violate operator trust.

## ADR-002: Replace `X-SparkVE-Role` with Server-Side Auth + Bearer Tokens

- **Decision:** Delete all client-controlled role headers from TS, Go, and React. Authenticate via server-verified `Authorization: Bearer <token>` held strictly in React memory (never `localStorage`/`sessionStorage`), backed by SHA-256-hashed sessions, scoped API tokens, PBKDF2 (`600k` iter, Go) / `scrypt` (TS), and rate-limited TOTP MFA (`v0.12.1`).
- **Fresh-Install Default:** `admin@sparkve.local` / `sparkve-admin` (`RoleSuperAdmin`) is seeded on every fresh install when zero users exist and `SPARKVE_ADMIN_PASSWORD` is unset (rotate after first sign-in; disable via `SPARKVE_DEV_DEFAULT_LOGIN=0` or override via `SPARKVE_ADMIN_PASSWORD`).

## ADR-003: Authoritative State Ownership Split

- **Decision:** PostgreSQL (`17.12` live / `19` target, migrations `0001`–`0004` + `*.down.sql`) owns durable inventory, IAM, audit hash chain, partitioned `metric_rollups_{5m,1h,1d}`, `sla_*`, `resource_locks`, `tasks`, and transactional outbox (`domain_events`), checked at startup via `db.VerifySchemaVersion`. Corosync + etcd/Raft own ephemeral quorum, leases, and leader election. Preview JSON (`.sparkve-data/state.json`, fail-closed `os.OpenRoot`) is fallback only when `SPARKVE_DATABASE_URL` is unset.
- **Rationale:** Prevents split-brain competing sources of truth between SQL and consensus stores.

## ADR-004: Modular Monolith Go Control Plane + Explicit `HypervisorDriver`

- **Decision:** Keep `sparkved` as a modular monolith with `HypervisorDriver`, shared `internal/executil/` (`v0.12.1`), and clear internal packages rather than premature microservices.
- **Rationale:** Simplifies transactional consistency, failure recovery, and single-binary deployment on Debian `13`.

## ADR-005: Separate LXC Subsystem (Never Emulate via QEMU)

- **Decision:** LXC support lives exclusively in `backend-go/internal/lxc/{spec,lifecycle,exec}.go` (unprivileged ID map, cgroups v2, AppArmor, read-only `lxc-ls` host probe via `GET /api/lxc/containers`). Daemon `lxc-start`/`lxc-stop` mutation orchestration remains pending; QEMU is never used to imitate LXC.

## ADR-006: TypeScript / Go API Contract Convergence

- **Decision (`v0.15.1`):** `docs/openapi.yaml` (OpenAPI `3.1.0`, `version: "0.15.1"`) covers **`143` unique Go API paths / `168` HTTP ops** (including `GET /api/instances/{id}/console/virt-viewer`, `POST /api/auth/login/mfa`, `POST /api/auth/mfa/totp/disable`, `POST /api/auth/webauthn/validate`, `POST /api/secrets/openbao/validate`, `POST /api/backups/swtpm/package`, and `POST /api/cluster/locks/force-unlock`). `sparkved` wraps its HTTP mux with **Gin `v1.13.0`** (`gzip v1.2.12`, `cors v1.7.13`, `requestid v1.0.12`, `gin.Recovery()`), registers `SPARKVE_CLUSTER_TOKEN` as least-privilege `models.RoleAuditor` (`3fcdaf9`), enforces priority load-shedding (`PriorityLimiter`, `SPARKVE_BULK_MAX_CONCURRENT`, HTTP `503 LOAD_SHED_BULK` + `Retry-After: 2`), and emits **RFC 9457 Problem Details** (`application/problem+json`) plus **RFC 6585 `Retry-After`** headers (see [`SPARKVE_RFC_COMPLIANCE.md`](./SPARKVE_RFC_COMPLIANCE.md)). Both Go `sparkved` and dev-only `server.ts` enforce Bearer auth (`401`/`403`) without `X-SparkVE-Role`, start empty, and return `503` (never `501`) for unwired runtime actions.

## ADR-007: VM Runtime State Reconciliation Model

- **Decision (`v0.12.1`):** Control plane persists `desired_state` explicitly via **`PUT /api/cluster/desired-state/{id}`**; in-process `internal/agent/` reports `observed_state` from `libvirt`. `GET /api/cluster/reconcile` (`internal/reconcile/loop.go`) reports advisory drift without silently overwriting observed state.

## ADR-008: Single-Binary Go Control Plane + Embedded React UI (`server.ts` Dev-Only)

- **Decision:** Production bare-metal hosts run static zero-CGO `sparkved` (`-tags embedui` `//go:embed all:dist`, with `sparkve-agent` in-process at `backend-go/internal/agent/`), privilege-separated `sparkved-helper` (`SO_PEERCRED` over `/run/sparkve-helper/helper.sock`, `Type=notify`, `CPUQuota=100%`, pure-Go `vma.extract`, `SPARKVE_HELPER_ENABLE_APPLY=1`-gated `network.apply`/`firewall.apply` dead-man rollback, and all `6` live argv-only executors `sdn.apply`/`lxc.exec`/`lxc.usernsexec`/`virtv2v.run`/`storage.mount`/`apt.apply`), and `sparkve-cli` (`29` commands / `28` excl. `version`, reusing `pkg/sparkveclient`). `ResolveGuestCPUXML()` defaults to migration-safe `x86-64-v2-AES` in `SPARKVE_MODE=cluster` (`host-passthrough` in `standalone`; override via `SPARKVE_CPU_MODE`). Express `server.ts` is strictly **dev/preview only**.
- **Language Boundary:** No Rust or C/C++ in `v0.1`–`v1.0`; optional post-`v1.0` evaluation only for chunk-dedup backup engines or eBPF dataplanes.
- **Honest Parity Policy:** **`HA Restart != vSphere FT`**. DRS starts in **advisory** mode.

## ADR-009: Kernel Baseline, QEMU `vhost-net` Mitigation & Upstream Pins (CLOSED)

- **Decision:** Production Debian `13` Stable (`trixie`) hosts default to Debian `13` Stable security-patched kernel, with Debian `14` (`forky`) supported in installer/Ansible/CI as preview/canary. Live lab `node1`-`node3` run **`7.3.11-sparkve-alsyundawy`** (`7.3.11-zabbly+` fallback); companion ISO release [`v0.14.3-iso`](https://github.com/alsyundawy/SparkVE-HyperVisor/releases/tag/v0.14.3-iso) publishes `22` SHA-256 verified Debian 13/14 `7.3.11-sparkve-alsyundawy` + OpenZFS `2.4.5` assets (`v0.14.0-kernel.1` retained historically).
- **QEMU `CVE-2026-137688` Policy:** `sparkved` exposes `SPARKVE_DISABLE_VHOST_NET=true`. After patching host `qemu` (`11.1.4`), perform a **cold stop/start power-cycle** (or live migration) of running guests.
- **Upstream Verification (`2027-01-01`):** Pins `Go 1.27.5`, `Node 26 LTS`, `Bun 1.5.0`, `pgx/v5 v5.14.1` (`CVE-2026-41889` patched), `go-libvirt`, `gin v1.13.0`, `creack/pty v1.1.25`, `@xterm/xterm 6.0.0`, `@fortawesome/fontawesome-free 7.3.1`, `vite ^8.4.6`, `react ^19.3.1`, `MegaLinter v10.2.0`, `CodeQL v4`, and SHA-pinned GitHub Actions.

## ADR-010: Frontend UI Toolkit (`Tailwind v4 + Font Awesome 7.3.1`, No Bootstrap / No jQuery)

- **Decision (`v0.13.0`):** Use **Tailwind CSS v4 (`^4.3.5`)**, **Font Awesome `7.3.1`** (`@fortawesome/fontawesome-free`), and Lucide icons inside React `19.3.1`. Do **not** add Bootstrap or jQuery.
- **Rationale:** Bootstrap CSS resets and utility classes collide with Tailwind v4 `@layer` styling, while jQuery's imperative DOM mutation fights React 19 virtual DOM reconciliation and inflates bundle size without adding value.

## ADR-011: First-Party Offline PNG/SVG CAPTCHA, Confined VM Import & SeaBIOS Boot Splash

- **Decision (`v0.13.0`, updated `v0.15.0`):**
  - Generate login CAPTCHAs locally via `internal/captcha/` (`560×112` 2× Retina **Go Bold** tilted random-position raster PNG in Go `sparkved` via `golang.org/x/image v0.49.0`, `gofont/gobold`, zero XML/text/path; SVG fallback in TS dev harness) with 6 unique non-similar chars from disjoint `ADEHMRT` + `bfgnpy` + `23478`, CSPRNG, single-use, `5m` TTL, `120/min` budget, and `10x/15m` lockout — zero external CAPTCHA service dependency or data egress.
  - Inspect VMDK, OVA, and Proxmox VE CT (`vzdump-lxc-*.tar.*`) archives in `internal/vmimport/` with anti-XXE XML parsing and zip-slip-confined `os.OpenRoot`.
  - Render the `SparkVE-HyperVisor` ASCII-art boot logo in pure Go (`internal/bootsplash/`, 24-bit `640×480` BMP) injected via SeaBIOS `fw_cfg` with SMBIOS `manufacturer=SparkVE-HyperVisor` for all non-LXC VMs (`GET /api/meta/boot-logo`).
