<!-- markdownlint-disable-file MD041 MD033 -->

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="public/sparkve-logo-dark.png" />
    <img src="public/sparkve-logo.png" width="290" alt="SparkVE-HyperVisor Logo" />
  </picture>
</p>

<h1 align="center">SparkVE-HyperVisor</h1>

<p align="center">
  <b>Enterprise bare-metal hypervisor management platform for Debian 13 / 14 built with Go 1.27, React 19, QEMU/KVM &amp; libvirt.</b><br />
  <i>Zero-simulation open-source alternative to VMware vSphere/ESXi, Proxmox VE, and Citrix XenServer</i>
</p>

<p align="center">
  <b>English</b> &nbsp;|&nbsp; <a href="README.id.md"><b>Bahasa Indonesia</b></a>
</p>

<p align="center">
  <a href="https://github.com/alsyundawy/SparkVE-HyperVisor/releases/latest"><img src="https://img.shields.io/badge/Release-v0.15.1-2ea44f?style=for-the-badge&logo=github&logoColor=white" alt="Release v0.15.1" /></a>
  <a href="https://www.debian.org"><img src="https://img.shields.io/badge/Host_OS-Debian_13_%2F_14-A81D33?style=for-the-badge&logo=debian&logoColor=white" alt="Debian 13/14" /></a>
  <a href="https://go.dev"><img src="https://img.shields.io/badge/Backend-Go_1.27.5_(Zero--CGO)-00ADD8?style=for-the-badge&logo=go&logoColor=white" alt="Go 1.27.5" /></a>
  <a href="https://react.dev"><img src="https://img.shields.io/badge/UI-React_19_%2B_TypeScript-61DAFB?style=for-the-badge&logo=react&logoColor=black" alt="React 19" /></a>
  <a href="https://www.qemu.org"><img src="https://img.shields.io/badge/Hypervisor-QEMU_11.1_%2B_libvirt_12.9-FF6600?style=for-the-badge&logo=linux&logoColor=white" alt="QEMU and libvirt" /></a>
  <a href="https://ceph.io"><img src="https://img.shields.io/badge/Storage-Ceph_18.2_%2B_OpenZFS_2.4-EF5C55?style=for-the-badge" alt="Ceph and OpenZFS" /></a>
  <a href="https://github.com/alsyundawy/SparkVE-HyperVisor/actions/workflows/ci.yml"><img src="https://github.com/alsyundawy/SparkVE-HyperVisor/actions/workflows/ci.yml/badge.svg?branch=main" alt="CI" /></a>
  <a href="https://github.com/alsyundawy/SparkVE-HyperVisor/actions/workflows/mega-linter.yml"><img src="https://github.com/alsyundawy/SparkVE-HyperVisor/actions/workflows/mega-linter.yml/badge.svg?branch=main" alt="MegaLinter v10" /></a>
  <a href="https://github.com/alsyundawy/SparkVE-HyperVisor/actions/workflows/codeql.yml"><img src="https://github.com/alsyundawy/SparkVE-HyperVisor/actions/workflows/codeql.yml/badge.svg?branch=main" alt="CodeQL" /></a>
</p>

<p align="center">
  <a href="https://sparkve.example.com">
    <img src="docs/screenshots/01-overview.png" width="100%" alt="SparkVE-HyperVisor v0.15.1 Overview Dashboard (Dark Theme)" />
  </a>
</p>

<p align="center">
  <a href="docs/DEPLOYMENT_GUIDE.md"><img src="https://img.shields.io/badge/Deploy-4--Mode_Guide-238636?style=for-the-badge" alt="4-Mode Deployment Guide" /></a>
  <a href="docs/openapi.yaml"><img src="https://img.shields.io/badge/API-OpenAPI_3.1.0_(196_ops)-8957e5?style=for-the-badge" alt="OpenAPI 3.1.0" /></a>
  <a href="docs/manual/README.md"><img src="https://img.shields.io/badge/Manual-16_Chapters-0ea5e9?style=for-the-badge" alt="Admin Manual" /></a>
  <a href="CHANGELOG.md"><img src="https://img.shields.io/badge/Changelog-v0.15.1-f59e0b?style=for-the-badge" alt="Changelog" /></a>
  <a href="docs/dev/PRR_SCORECARD_v0.15.1.md"><img src="https://img.shields.io/badge/SRE_PRR-NOT_GA_READY-dc2626?style=for-the-badge" alt="SRE PRR Status" /></a>
</p>

---

> [!WARNING]
> **Honest Production Readiness Status (`v0.15.1`):** SparkVE-HyperVisor `v0.15.1` is suitable for **lab, evaluation, and internal 3-node testing**. It is **NOT** approved for `v1.0.0` enterprise GA production yet. Several external gates and runtime gaps remain open: physical BMC/Redfish/power-loss/Windows ISO drills, Ceph `18.2.7 -> 20.2.6 -> 21.2.2` staged migration, live TLS migration & dirty-bitmap backup (`503`), `4` unwired `opsanalytics` domains (`proxmox`, `vmware`, `migration`, `kubernetes`), and `3` ready-library Go packages awaiting runtime wiring. Full details live in [`docs/dev/PRR_SCORECARD_v0.15.1.md`](docs/dev/PRR_SCORECARD_v0.15.1.md).

---

## Navigation

- [Documentation & Admin Manual Hub](#documentation--admin-manual-hub)
- [Overview & Value Proposition](#overview--value-proposition)
- [Web UI Screenshots (`v0.15.1`)](#web-ui-screenshots-v0151)
- [Key Features & Capabilities Matrix](#key-features--capabilities-matrix)
- [System Architecture & Component Topology](#system-architecture--component-topology)
- [Installation Matrix (4 Supported Modes)](#installation-matrix-4-supported-modes)
- [Downloads & Artifact Catalog](#downloads--artifact-catalog)
- [Developer Setup, VM Offload & CI Verification](#developer-setup-vm-offload--ci-verification)
- [Changelog Highlights](#changelog-highlights)
- [Frequently Asked Questions (FAQ)](#frequently-asked-questions-faq)
- [Maintainer & Contact](#maintainer--contact)
- [License](#license)

---

## Documentation & Admin Manual Hub

| Document | Scope |
| --- | --- |
| [`docs/DEPLOYMENT_GUIDE.md`](docs/DEPLOYMENT_GUIDE.md) | Complete copy-pasteable guides: Standalone ISO, Standalone Fresh Debian, 3-Node ISO, 3-Node Fresh Debian, PG `0001`-`0004`, Corosync, `etcd`, Ceph, Nginx TLS, `ufw`, backups |
| [`docs/manual/README.md`](docs/manual/README.md) | 16-chapter administrator manual with vSphere/Proxmox/SparkVE glossary |
| [`docs/openapi.yaml`](docs/openapi.yaml) | OpenAPI `3.1.0` contract (`170` paths, `196` HTTP operations, `0` duplicate `operationId`) |
| [`docs/dev/PRR_SCORECARD_v0.15.1.md`](docs/dev/PRR_SCORECARD_v0.15.1.md) | Google SRE Production Readiness Review scorecard & honest `NO-GO` GA gate list |
| [`DOCNOTE.md`](DOCNOTE.md) · [`ROADMAP.md`](ROADMAP.md) · [`TODO.md`](TODO.md) | Architecture notes, roadmap phases, and tracked backlog |
| [`CHANGELOG.md`](CHANGELOG.md) · [`WIKI.md`](WIKI.md) | Full Keep a Changelog history and operational runbook |

---

## Overview & Value Proposition

SparkVE-HyperVisor delivers a single static, zero-CGO Go control-plane daemon (`sparkved`) with an embedded React 19 + Tailwind CSS v4 management UI (zero Node.js runtime in production), paired with a minimal privileged Unix-socket RPC daemon (`sparkved-helper`, `16` allowlisted methods, `SO_PEERCRED` verified) and a stdlib-only CLI (`sparkve-cli`, `29` commands).

- **Zero Simulation Contract:** Missing hardware, unconfigured credentials, or unavailable backends return explicit `HTTP 503 Service Unavailable` with structured RFC 9457 Problem Details rather than fake progress bars or synthetic metrics.
- **Explicit Mode Separation:** Run cleanly as `SPARKVE_MODE=standalone` (no Corosync, no `etcd`, no Ceph required) or `SPARKVE_MODE=cluster` (3-node Corosync `knet` + `etcd` `3.7.5` + Ceph `18.2.7` + PostgreSQL `17.12`).
- **Dual-Theme Transparent Branding:** Dedicated light (`public/sparkve-logo.png`, `sparkve-emblem.png`) and dark (`public/sparkve-logo-dark.png`, `sparkve-emblem-dark.png`) transparent PNGs across UI headers, SeaBIOS BMP boot splash, and GitHub READMEs.

---

## Web UI Screenshots (`v0.15.1`)

> Captures reflect `sparkved v0.15.1` running on Debian `13` (`trixie`) with host IP/MAC/hostname values redacted to RFC 5737 / RFC 3849 placeholders (`203.0.113.10`, `2001:db8::10`, `sve-node-01`, `52:54:00:12:34:56`). Notice the high-contrast dark-mode logo, **Go Bold tilted random-position 6-char PNG CAPTCHA** (`29-auth-login.png`), **xterm.js 6.0.0 PTY terminal with 42-snippet drawer** (`14-terminal.png`), and **Serial/VNC/SPICE guest console tabs** (`03-instances.png`).

<p align="center">
  <img src="docs/screenshots/02-overview-light.png" width="49%" alt="Overview Dashboard (Light Theme)" />
  <img src="docs/screenshots/27-deploy-vm-modal.png" width="49%" alt="Deploy VM Modal with Boot Logo Preview and QEMU CLI" />
</p>

<p align="center">
  <img src="docs/screenshots/00-auth-setup.png" width="40%" alt="One-Time First-Run SuperAdmin Setup Gate" />
  <img src="docs/screenshots/29-auth-login.png" width="40%" alt="Sign In Gate with 6-Char Go Bold Tilted PNG CAPTCHA" />
  <img src="docs/screenshots/28-mobile-overview.png" width="16%" alt="Mobile Responsive Overview (390x844)" />
</p>

<details>
<summary><b>Browse All 25 Control-Plane Module Screenshots</b></summary>

<br />

### Main Menu Modules

| Instances | Storages |
| :---: | :---: |
| ![Instances](docs/screenshots/03-instances.png) | ![Storages](docs/screenshots/04-storage.png) |

| Images & Cloud-Init | Networks & IPAM |
| :---: | :---: |
| ![Images](docs/screenshots/05-images.png) | ![Networks](docs/screenshots/06-networks.png) |

| Firewall (`nftables`) | Infrastructure Topology |
| :---: | :---: |
| ![Firewall](docs/screenshots/07-firewall.png) | ![Topology](docs/screenshots/08-topology.png) |

| Snapshots | Backups & DR |
| :---: | :---: |
| ![Snapshots](docs/screenshots/09-snapshots.png) | ![Backups](docs/screenshots/10-backups.png) |

| Monitoring & Charts | Ceph Monitor |
| :---: | :---: |
| ![Monitoring](docs/screenshots/11-monitoring.png) | ![Ceph Monitor](docs/screenshots/12-ceph-monitor.png) |

| Ceph Management | Interactive PTY Terminal (`@xterm/xterm 6.0.0`) |
| :---: | :---: |
| ![Ceph Management](docs/screenshots/13-ceph-management.png) | ![Terminal](docs/screenshots/14-terminal.png) |

### Cluster, Orchestrators & Migrations

| Cluster & HA | Cluster Operations |
| :---: | :---: |
| ![Cluster](docs/screenshots/15-cluster.png) | ![Cluster Ops](docs/screenshots/16-cluster-ops.png) |

| Docker Orchestrator | Podman Orchestrator |
| :---: | :---: |
| ![Docker](docs/screenshots/17-docker.png) | ![Podman](docs/screenshots/18-podman.png) |

| Vagrant Orchestrator | Kubernetes Orchestrator |
| :---: | :---: |
| ![Vagrant](docs/screenshots/19-vagrant.png) | ![Kubernetes](docs/screenshots/20-kubernetes.png) |

| Migration Center | VMware Integration |
| :---: | :---: |
| ![Migration](docs/screenshots/21-migration.png) | ![VMware](docs/screenshots/22-vmware.png) |

| Proxmox Integration | Windows Hardware Profiles |
| :---: | :---: |
| ![Proxmox](docs/screenshots/23-proxmox.png) | ![Windows Profiles](docs/screenshots/24-windows-profiles.png) |

### Governance & System

| RBAC & Audit Trail | System & Daemon |
| :---: | :---: |
| ![RBAC & Audit](docs/screenshots/25-rbac-audit.png) | ![System & Daemon](docs/screenshots/26-settings.png) |

</details>

---

## Key Features & Capabilities Matrix

| Area | Implemented Today (`v0.15.1`) | Open / Honest Caveat |
| --- | --- | --- |
| **Compute & Guests** | Pure-Go `go-libvirt` RPC, QEMU/KVM lifecycle, Cloud-Init NoCloud, SeaBIOS BMP boot splash, Windows guardrails (`A`-`H`) & workload profiles (`A`-`L`), VFIO/IOMMU XML check | Live TLS migration & `migrate-rbd` return `503`; licensed Windows ISO + DiskSpd benchmarks pending |
| **Consoles & Terminal** | `@xterm/xterm 6.0.0` PTY WebSocket (`creack/pty`, `SuperAdmin`, AppArmor `bash ix` under `NoNewPrivileges=true` + `bash-completion`), `42` built-in snippets (`localStorage` CRUD + JSON import/export), Serial/VNC/SPICE tabs, `.vv` descriptor download | Guest relay returns `503 CONSOLE_UNAVAILABLE` until `SPARKVE_{SERIAL,VNC,SPICE}_TARGET` is set |
| **Storage** | Local dir, OpenZFS `2.4.5` pools, Ceph-RBD (`ceph.stats` & `ceph.rbd` routed via `sparkved-helper` + live Ceph management banner), SMART probe via `sparkved-helper`, NFS/iSCSI/NVMe-oF validation | Upstream Debian 13 `ceph-mgr 18.2.7` PyO3 `HEALTH_WARN`; staged `18.2 -> 20.2 -> 21.2` pending |
| **Auth & Security** | Fresh-install default `admin@sparkve.local` / `sparkve-admin`, PBKDF2-SHA256 `600k`, 6-char disjoint **bright 6-color Go Bold `600x108` PNG CAPTCHA** (`18` chars, `10x/15m` lock), RFC 6238 TOTP MFA (`SPARKVE_SECRETS_KEY`), RBAC/ScopeRule/ABAC, AppArmor `enforce` (`sparkved` denying `/proc/[0-9]*/environ`, `sparkved-helper`), centered `DashboardFooter`, ECDSA P-256 mTLS, hash-chained audit + SIEM RFC 5424 | MFA returns `503 MFA_UNAVAILABLE` until `SPARKVE_SECRETS_KEY` is configured; third-party pen-test open |
| **Observability** | `110` non-meta + `2` meta = `112` Prometheus `sparkve_*` metrics, `29` alert rules, `42` Grafana entries, Dual-Plane SLA v2, Linux PSI, deep `/proc` telemetry, helper-backed `docker`/`podman`/`vagrant` + `kubernetes` client runtime probes | `opsanalytics` returns `503` on `kubernetes`, `proxmox`, `vmware`, and `migration` until external sources are wired; `podman.socket` and `VAGRANT_HOME=/var/lib/sparkve/vagrant` required |
| **Packaging & ISO** | Reproducible `.deb` (ships `migrations/*.sql`, socket drop-ins, AppArmor `ptrace`), hybrid BIOS/UEFI ISO + `.iso.tar.xz` + `.img` + `.img.xz`, `server-slim` firmware profile, custom `7.3.11-sparkve-alsyundawy` kernel | `v0.15.1-iso` not yet published (`v0.14.3-iso` is latest published ISO release) |

---

## System Architecture & Component Topology

```mermaid
flowchart LR
  UI["React 19 SPA (Embedded dist)"] -->|HTTPS / Bearer / SSE / WS| NGX["Nginx Reverse Proxy (TLS, Rate Limits)"]
  NGX --> SPV["sparkved (Go 1.27.5, non-root, AppArmor enforce)"]
  SPV -->|Unix SO_PEERCRED /run/sparkve-helper/helper.sock| HLP["sparkved-helper (16 allowlisted RPCs)"]
  SPV -->|Unix /run/libvirt/libvirt-sock 0660| LIB["libvirtd / QEMU / KVM"]
  SPV -->|PG17 0001-0004 Primary only| PG["PostgreSQL 17.12"]
  HLP --> SYS["Ceph / SMART / LXC / nftables / ifreload / apt / mount"]
  SPV -->|Cluster mode private net| CL["Corosync 3.1.9 + etcd 3.7.5 + Peers"]
```

- **Codebase Footprint:** `298` `.go` files (`123` `*_test.go`, `71` package dirs), `88` `src/*.{ts,tsx}` (`54` `src/components/*.tsx`), `server.ts` (`2,492`L dev harness only), `src/App.tsx` (`1,272`L), `docs/openapi.yaml` (`170` paths / `196` ops), `8` SQL migration files (`0001`-`0004` + `.down.sql`).

---

## Installation Matrix (4 Supported Modes)

Full step-by-step commands live in [`docs/DEPLOYMENT_GUIDE.md`](docs/DEPLOYMENT_GUIDE.md):

| Mode | Entry Point | Command / Boot Profile |
| --- | --- | --- |
| **Standalone via ISO** | Boot `sparkve-debian-{trixie,forky}-*-amd64.iso` / `.img` | Select `Install SparkVE - Standalone Mode` |
| **Standalone via Fresh Debian 13/14** | `.deb` or installer script | `sudo dpkg -i sparkve-hypervisor_*.deb` or `install-sparkve-debian13.sh --mode=standalone` |
| **3-Node Cluster via ISO** | Boot all 3 nodes from ISO/IMG | Select `Install SparkVE - Cluster Node Mode (3+ Nodes)`, then bootstrap Corosync/`etcd`/Ceph/PG |
| **3-Node Cluster via Fresh Debian 13/14** | Fresh Debian 13/14 on 3 nodes | `install-sparkve-debian13.sh --mode=cluster`, apply PG `0001`-`0004`, configure `SPARKVE_CLUSTER_PEERS` |

**Default Fresh-Install SuperAdmin Login:** `admin@sparkve.local` / `sparkve-admin` (rotate after first sign-in; override with `SPARKVE_ADMIN_PASSWORD` or set `SPARKVE_DEV_DEFAULT_LOGIN=0` to open One-Time First-Run Setup).

---

## Downloads & Artifact Catalog

- **Control-Plane Release:** [`v0.15.1` on GitHub Releases](https://github.com/alsyundawy/SparkVE-HyperVisor/releases)
- **Latest Published Hybrid ISO & Custom Kernel (`22` assets):** [`v0.14.3-iso`](https://github.com/alsyundawy/SparkVE-HyperVisor/releases/tag/v0.14.3-iso) (Debian 13 `trixie` & Debian 14 `forky` `.iso`, `.iso.tar.xz`, `.img`, `.img.xz`, `7.3.11-sparkve-alsyundawy`, OpenZFS `2.4.5`, `SHA256SUMS.txt` + keyless Sigstore Cosign bundle)

Verify downloads before installation:

```bash
sha256sum -c SHA256SUMS.txt
./deploy/packaging/verify-release.sh <ARTIFACT_DIR>
```

---

## Developer Setup, VM Offload & CI Verification

All builds, tests, linters, and Playwright captures run strictly on a Debian 13/14 build VM (`.env.vm` + `vm-exec.sh`) and SHA-pinned GitHub Actions (`ci.yml`, `mega-linter.yml`, `codeql.yml`, `build-kernel.yml`, `build-iso.yml`, `publish-iso-release.yml`).

```bash
# Run full lint & security checks on build-vm
/usr/local/bin/bash ~/.gemini/config/scripts/vm-exec.sh lint --all

# Build & test frontend dev harness + Vite SPA bundle
/usr/local/bin/bash ~/.gemini/config/scripts/vm-exec.sh run -- 'bun install --frozen-lockfile && bun audit && npm test && npm run build'

# Build & race-test Go daemon, helper & CLI
/usr/local/bin/bash ~/.gemini/config/scripts/vm-exec.sh run -- 'cd backend-go && gofmt -l . && go vet ./... && go test -race -count=1 ./... && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o sparkved ./cmd/sparkved'
```

---

## Changelog Highlights

- **`v0.15.1` Audit & Polish:** Dark/light transparent brand logos (`sparkve-logo-dark.png`, `sparkve-emblem-dark.png`), **Go Bold tilted random-position PNG CAPTCHA**, Ceph & SMART reads routed through `sparkved-helper` (via dedicated `internal/smartclient` so `sparkved-helper` never imports `internal/helperclient`), per-probe cluster mutexes (`corosyncMu`/`etcdMu`/`cephMu`), helper backup-file & `uid/gid 0` / bind-prefix guards, `build-deb.sh` / `install-sparkve-debian13.sh` / `playbook.yml` / preseeds / BIOS `isolinux` boot profile fixes, `migrations/*.sql` shipped in `.deb`, Windows Profiles `A`-`L` synced across Go & TypeScript, OpenAPI `3.1.0` completed to `170` paths / `196` ops, and 4-mode `docs/DEPLOYMENT_GUIDE.md`.
- **`v0.15.0`:** 6-char disjoint CAPTCHA with `10x/15m` lockout, redesigned zero-scroll login & footer, `@xterm/xterm 6.0.0` `42`-snippet drawer, Serial/VNC/SPICE tabs & `.vv` download, `setup-official-repos.sh`, and `server-slim` ISO audit.
- Full history: [`CHANGELOG.md`](CHANGELOG.md).

---

## Frequently Asked Questions (FAQ)

- **Is `v0.15.1` ready for enterprise GA production?** No. Use it for labs and internal evaluation until external hardware gates, Ceph upgrade path, and remaining `503` runtime endpoints are complete (`PRR_SCORECARD_v0.15.1.md`).
- **Does standalone mode require Corosync, `etcd`, or Ceph?** No. Set `SPARKVE_MODE=standalone` and omit `SPARKVE_CLUSTER_PEERS`, `SPARKVE_CLUSTER_TOKEN`, and `SPARKVE_ETCD_ENDPOINTS`.
- **Why does `sparkved` exit on startup when `SPARKVE_DATABASE_URL` is set?** Apply `0001_initial_schema.sql` through `0004_enterprise_iam_and_tasks.sql` from `/usr/share/sparkve-hypervisor/migrations/` first; `sparkved` verifies the schema version and fails closed rather than auto-mutating production databases.
- **Hit PTY `code 1006`, Podman `cannot clone`, Vagrant `Errno::EROFS`, or Ceph `503`?** Follow the copy-paste runbook in [`docs/TROUBLESHOOTING.md`](docs/TROUBLESHOOTING.md).
- **Why do my ISOs exceed `1 GiB`?** Upstream Debian `netinst` is already `758 MiB` (`trixie`) / `940 MiB` (`forky`), XZ-compressed; SparkVE adds the custom kernel, OpenZFS, firmware, `.deb`, and `xorriso` metadata. See Section 7 of [`docs/DEPLOYMENT_GUIDE.md`](docs/DEPLOYMENT_GUIDE.md).

---

## Maintainer & Contact

**Harry Dertin Sutisna Alsyundawy (`@alsyundawy`)**
ALSYUNDAWY IT SOLUTION · [https://alsyundawy.com](https://alsyundawy.com) · [GitHub](https://github.com/alsyundawy) · [WhatsApp](https://wa.me/alsyundawy)

---

## License

No `LICENSE` file is currently committed in this repository root. Until an explicit license file is added by the repository owner, standard all-rights-reserved copyright applies outside any bundled upstream components governed by their respective licenses (Linux kernel GPL-2.0, OpenZFS CDDL, Go/React/Tailwind MIT/BSD/Apache-2.0).
