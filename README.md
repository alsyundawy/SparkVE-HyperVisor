<!-- markdownlint-disable-file MD041 -->

<p align="center">
  <a href="https://sparkve.example.com">
    <img src="docs/screenshots/01-overview.png" width="100%" alt="SparkVE-HyperVisor v0.15.1 — Overview Dashboard (Dark Theme)" />
  </a>
</p>

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="public/sparkve-logo-dark.png" />
    <img src="public/sparkve-logo.png" width="260" alt="SparkVE-HyperVisor Logo" />
  </picture>
</p>

<h1 align="center">SparkVE-HyperVisor</h1>

<p align="center">
  <b>Enterprise bare-metal hypervisor management platform for Debian 13 / 14 powered by Go 1.27, React 19, QEMU/KVM &amp; libvirt.</b><br>
  <i>Engineered as a credible, zero-simulation open-source alternative to VMware vSphere/ESXi, Proxmox VE, and Citrix XenServer</i>
</p>

<p align="center">
  <b>English</b> &nbsp;|&nbsp; <a href="README.id.md"><b>Bahasa Indonesia</b></a>
</p>

<p align="center">
  <a href="https://github.com/alsyundawy/SparkVE-HyperVisor/releases/latest"><img src="https://img.shields.io/badge/Release-v0.15.1-2ea44f?style=for-the-badge&logo=github&logoColor=white" alt="Release v0.15.1"></a>
  <a href="https://www.debian.org"><img src="https://img.shields.io/badge/Host_OS-Debian_13.8_Trixie-A81D33?style=for-the-badge&logo=debian&logoColor=white" alt="Debian 13.8"></a>
  <a href="https://go.dev"><img src="https://img.shields.io/badge/Backend-Go_1.27.5_(Zero--CGO)-00ADD8?style=for-the-badge&logo=go&logoColor=white" alt="Go 1.27.5"></a>
  <a href="https://react.dev"><img src="https://img.shields.io/badge/UI-React_19_%2B_TypeScript-61DAFB?style=for-the-badge&logo=react&logoColor=black" alt="React 19"></a>
  <a href="https://www.qemu.org"><img src="https://img.shields.io/badge/Hypervisor-QEMU_11.1_%2B_KVM_%2B_libvirt_12.9-FF6600?style=for-the-badge&logo=linux&logoColor=white" alt="QEMU KVM libvirt"></a>
  <a href="https://ceph.io"><img src="https://img.shields.io/badge/Storage-Ceph_18.2_%2B_OpenZFS_2.4-EF5C55?style=for-the-badge" alt="Ceph and OpenZFS"></a>
  <a href="https://github.com/alsyundawy/SparkVE-HyperVisor/actions/workflows/ci.yml"><img src="https://github.com/alsyundawy/SparkVE-HyperVisor/actions/workflows/ci.yml/badge.svg?branch=main" alt="SparkVE CI, Security & Build"></a>
  <a href="https://github.com/alsyundawy/SparkVE-HyperVisor/actions/workflows/mega-linter.yml"><img src="https://github.com/alsyundawy/SparkVE-HyperVisor/actions/workflows/mega-linter.yml/badge.svg?branch=main" alt="MegaLinter v10"></a>
  <a href="https://github.com/alsyundawy/SparkVE-HyperVisor/actions/workflows/codeql.yml"><img src="https://github.com/alsyundawy/SparkVE-HyperVisor/actions/workflows/codeql.yml/badge.svg?branch=main" alt="CodeQL Advanced"></a>
</p>

<p align="center">
  <b>SparkVE-HyperVisor</b> delivers a single-binary Go control-plane daemon (<code>sparkved</code>) with an embedded React 19 management console (zero Node.js runtime in production), live 3-node cluster federation, pure-Go <code>go-libvirt</code> RPC, real <code>qemu-img</code> / Ceph-RBD disk &amp; Cloud-Init provisioning, quorum-safe maintenance, streaming <code>os.OpenRoot</code> ISO uploads, OWASP-hardened auth, and honest fail-closed HTTP <code>503</code> reporting wherever a backend daemon is unavailable.
</p>

<p align="center">
  <a href="https://sparkve.example.com"><img src="https://img.shields.io/badge/🌐_Live_Lab-sparkve.example.com-0284c7?style=for-the-badge" alt="Live Lab"></a>
  <a href="docs/DEPLOYMENT_GUIDE.md"><img src="https://img.shields.io/badge/🚀_Deployment_Guide-3--Node_Debian_13-238636?style=for-the-badge" alt="Deployment Guide"></a>
  <a href="docs/openapi.yaml"><img src="https://img.shields.io/badge/📘_API_Contract-OpenAPI_3.1.0-8957e5?style=for-the-badge" alt="OpenAPI 3.1.0"></a>
  <a href="CHANGELOG.md"><img src="https://img.shields.io/badge/📜_Changelog-v0.15.1-f59e0b?style=for-the-badge" alt="Changelog"></a>
  <a href="docs/manual/README.md"><img src="https://img.shields.io/badge/📚_Admin_Manual-16_Chapters-0ea5e9?style=for-the-badge" alt="Admin Manual"></a>
  <a href="docs/dev/PRR_SCORECARD_v0.15.1.md"><img src="https://img.shields.io/badge/🛡️_SRE_PRR-Scorecard_v0.15.1-64748b?style=for-the-badge" alt="SRE PRR Scorecard"></a>
  <a href="WIKI.md"><img src="https://img.shields.io/badge/📖_Operational_Wiki-Runbook-475569?style=for-the-badge" alt="Operational Wiki"></a>
</p>

---

## Web UI Screenshots (`v0.15.1` Baseline Gallery)

> All 30 screenshots below are captured from `sparkved v0.15.1` (single binary wrapping `http.ServeMux` with Gin `v1.13.0` + embedded React 19 UI + Font Awesome `7.3.1` + `@xterm/xterm 6.0.0`, **`INDEX_CACHE_CONTROL=no-store`**, **`ROTATE_45_COUNT_OVERVIEW=0`**, **`HARDWARE_NA_BADGE_COUNT=4`**, **`BUILTIN_BADGE_COUNT=2`**, **`SNIPPETS_DRAWER_OPEN=true`**, **`OVERFLOW_FAILURES=0`** across 15 viewports `360×800` to `4K` + horizontal Terminal `852×393`, **`LOGIN_DESKTOP_Y_OVERFLOW=0`** across 7 desktop heights, **`BROWSER_ERRORS=0`**) on Debian `13` (`trixie`) with host IP/MAC/hostname values redacted to RFC 5737 / RFC 3849 documentation addresses (`203.0.113.10`, `2001:db8::10`, `sve-node-01`, `52:54:00:12:34:56`). Captures show the **flat enterprise pill-badge redesign**, **tiered Host Capabilities** (`Hardware N/A`, `Optional · Not Installed`, `Built-in` VMA decoder, `JSON Fallback`), **two-step `ConfirmButton` deletes &amp; ARIA keyboard tablists**, **6-char case-sensitive disjoint `560×112` Go Mono Bold PNG CAPTCHA with `120/min` budget &amp; `10x/15m` lock** (`29-auth-login.png`), **Interactive `@xterm/xterm 6.0.0` PTY WebSocket Terminal with Snippets Drawer** (`14-terminal.png`), **guest `Serial / VNC / SPICE` console tabs + `.vv` download** (`03-instances.png`), **Backups &amp; DR (`SPKVBKP2`)** (`10-backups.png`), **Deep Kernel Telemetry &amp; Dual-Plane SRE SLA v2** (`11-monitoring.png`), **Operations `Overview / Telemetry / Analytics` tabs** (`17-docker.png`), **VMDK/OVA/CT Archive Inspector** (`05-images.png`), and **`SparkVE-HyperVisor` ASCII/SeaBIOS BMP Boot Logo Preview** (`27-deploy-vm-modal.png`).

<p align="center">
  <img src="docs/screenshots/02-overview-light.png" width="49%" alt="Overview Dashboard (Light Theme)" />
  <img src="docs/screenshots/27-deploy-vm-modal.png" width="49%" alt="Deploy VM Modal with Boot Logo Preview and QEMU CLI" />
</p>

<p align="center">
  <img src="docs/screenshots/00-auth-setup.png" width="40%" alt="One-Time First-Run SuperAdmin Setup Gate" />
  <img src="docs/screenshots/29-auth-login.png" width="40%" alt="Sign In Gate with 6-Char Case-Sensitive Go Mono Bold PNG CAPTCHA and Bearer Auth" />
  <img src="docs/screenshots/28-mobile-overview.png" width="16%" alt="Mobile Responsive Overview (390x844)" />
</p>

<details>
<summary><b>Browse All 25 Control-Plane Module Screenshots</b></summary>

<br>

### Main Menu Modules

| Instances | Storages |
| :---: | :---: |
| ![Instances](docs/screenshots/03-instances.png) | ![Storages](docs/screenshots/04-storage.png) |

| Images &amp; Cloud-Init | Networks &amp; IPAM |
| :---: | :---: |
| ![Images](docs/screenshots/05-images.png) | ![Networks](docs/screenshots/06-networks.png) |

| Firewall (`nftables`) | Infrastructure Topology |
| :---: | :---: |
| ![Firewall](docs/screenshots/07-firewall.png) | ![Topology](docs/screenshots/08-topology.png) |

| Snapshots | Backups &amp; DR |
| :---: | :---: |
| ![Snapshots](docs/screenshots/09-snapshots.png) | ![Backups](docs/screenshots/10-backups.png) |

| Monitoring &amp; Charts | Ceph Monitor |
| :---: | :---: |
| ![Monitoring](docs/screenshots/11-monitoring.png) | ![Ceph Monitor](docs/screenshots/12-ceph-monitor.png) |

| Ceph Management | Interactive PTY Terminal (`@xterm/xterm 6.0.0`) |
| :---: | :---: |
| ![Ceph Management](docs/screenshots/13-ceph-management.png) | ![Terminal](docs/screenshots/14-terminal.png) |

### Cluster, Orchestrators &amp; Migrations

| Cluster &amp; HA | Cluster Operations |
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

### Governance &amp; System

| RBAC &amp; Audit Trail | System &amp; Daemon |
| :---: | :---: |
| ![RBAC &amp; Audit](docs/screenshots/25-rbac-audit.png) | ![System &amp; Daemon](docs/screenshots/26-settings.png) |

</details>

---

> Lead Architect &amp; Maintainer:<br>
> **[`HARRY DERTIN SUTISNA ALSYUNDAWY (@alsyundawy)`](https://github.com/alsyundawy)** — [`ALSYUNDAWY IT SOLUTION`](https://alsyundawy.com)<br>
>
> 🌐 **[`Live Lab (sparkve.example.com)`](https://sparkve.example.com)** &nbsp;|&nbsp;
> 📘 **[`OpenAPI 3.1 Spec`](docs/openapi.yaml)** &nbsp;|&nbsp;
> 🚀 **[`3-Node Deployment Guide`](docs/DEPLOYMENT_GUIDE.md)** &nbsp;|&nbsp;
> 📜 **[`Changelog`](CHANGELOG.md)** &nbsp;|&nbsp;
> 🧠 **[`DOCNOTE`](DOCNOTE.md)** &nbsp;|&nbsp;
> 📖 **[`WIKI Runbook`](WIKI.md)** &nbsp;|&nbsp;
> 🗺️ **[`ROADMAP`](ROADMAP.md)** &nbsp;|&nbsp;
> ✅ **[`TODO`](TODO.md)** &nbsp;|&nbsp;
> 📋 **[`Master Task List`](SPARKVE-HYPERVISOR-2027-MASTER_TASK_LIST_PLAN.md)**

---

> [!IMPORTANT]
>
> ### Honest Engineering &amp; Zero-Fabrication Contract
>
> - **Zero Dummy Telemetry:** Unavailable hardware/backends explicitly return **`HTTP 503 Service Unavailable`** with structured error codes — never simulated progress, fake IOPS, or synthetic health states.
> - **Honest Parity:** `HA Restart != vSphere FT`. Software engines/APIs/harnesses exist for Windows KVM XML (`OVMF` Secure Boot + `swtpm` `tpm-crb` + Hyper-V + QGA + DiskSpd harness), IPMI/Redfish fencing, WebSocket PTY &amp; guest Serial/VNC/SPICE console relay (`creack/pty v1.1.25`, `binary` subprotocol, LF-only `.vv` download, `42`-item terminal snippet drawer), 6-char case-sensitive disjoint `560×112` Go Mono Bold PNG CAPTCHA (`120/min` budget, `10x/15m` lock; SVG fallback in dev harness), VMDK/OVA/CT inspection, SeaBIOS BMP boot splash + SMBIOS, Deep Kernel Telemetry &amp; SRE SLA Observatory, RFC 9457 / RFC 6585 compliance, OIDC/SAML/LDAP/TOTP, LXC runtime probes, and native Go `.vma` inspection; Bootstrap &amp; jQuery are intentionally excluded from the React 19 + Tailwind v4 SPA (`ADR-010`). External physical execution (licensed Windows ISO boot &amp; empirical DiskSpd scores, bare-metal BMC silicon, HCL vendor certification, third-party pen-test, and multi-node dirty-bitmap backup/TLS live migration runtime wiring) remains honestly tracked in [`ROADMAP.md`](./ROADMAP.md).
> - **Upstream Lab Note:** Debian 13 `ceph-mgr 18.2.7` reports `HEALTH_WARN` due to an upstream PyO3 subinterpreter issue; SparkVE displays the real cluster status verbatim.

---

## Architecture

```mermaid
flowchart TB
  UI["React 19 + Strict TS + Tailwind v4 SPA (Embedded via //go:embed)"] -->|"HTTPS · HTTP/2 · Gzip · Bearer Auth"| NGX["Nginx Reverse Proxy (IPv4-Only TLS, 512m /api/images/upload)"]
  NGX --> SV1["node1 · sparkved v0.15.1 + helper (AppArmor enforce, Go 1.27.5)"]
  SV1 <-->|"SPARKVE_CLUSTER_PEERS (Private 10.200.0.96/28)"| SV2["node2 · sparkved v0.15.1 + helper"]
  SV1 <-->|"SPARKVE_CLUSTER_PEERS (Private 10.200.0.96/28)"| SV3["node3 · sparkved v0.15.1 + helper"]
  SV1 --> PG["PostgreSQL 17.12 (pgx/v5 v5.14.1, Migrations 0001-0004)"]
  SV1 --> LV["libvirt 12.9 (0660 root:libvirt) · QEMU 11.1.4 · KVM"]
  SV1 --> ZFS["OpenZFS 2.4.5 (sparkve-zfs: vms, isos, backups)"]
  SV1 --> CEPH["Ceph 18.2.7 Reef (3 MON · 2 MGR · 3 OSD · sparkve-rbd)"]
  SV1 --> CORO["Corosync 3.1.9 (knet AES-256/SHA-256, 3/3 Quorate)"]
  SV1 --> ETCD["etcd 3.7.5 (3/3 Healthy Raft Consensus)"]
```

## Verified 3-Node Lab Baseline (`v0.15.1`)

| Component | Verified Version / Config | Status |
| --- | --- | --- |
| **Nodes (`node1`–`node3`)** | Debian `13.8` (Trixie), custom **`7.3.11-sparkve-alsyundawy`** (`LSM=lockdown,capability,yama,apparmor`), `8 vCPU`, `31 GiB RAM` each | Live (`ufw` + AppArmor `enforce`) |
| **Control Plane** | `sparkved v0.15.1` + `sparkved-helper` (`18/18` live RPCs) + `sparkve-cli` (`Go 1.27.5`, Gin `v1.13.0`, `CGO_ENABLED=0`, `292` `.go` / `121` tests / `70` pkg dirs, PG `17.12` `0001`–`0004`) | Target `v0.15.1` (prior `v0.15.0` live `3/3`) |
| **API &amp; CLI** | `168` HTTP ops across `143` OpenAPI `3.1.0` paths (RFC 9457 / RFC 6585) · `29` `sparkve-cli` commands (`28` excl. `version`) | Verified (`pkg/sparkveclient`) |
| **Web Frontend** | React `19.3.1`, Vite `8.4.6`, Tailwind CSS `4.3.5`, Font Awesome `7.3.1`, `@xterm/xterm 6.0.0`, `23` lazy routes | Verified (`HTTP/2` + Gzip) |
| **Virtualization** | `QEMU 11.1.4`, `libvirt 12.9.0` (`0660` socket), `OVMF`, `swtpm` | Live (`hv=True`) |
| **Storage** | `OpenZFS 2.4.5` (`sparkve-zfs`) + `Ceph 18.2.7` (`3× OSD`, `sparkve-rbd`) | Live (RBD CRUD verified) |
| **Cluster & DB** | `Corosync 3.1.9` (`3/3`), `etcd 3.7.5` (`3/3`), `PostgreSQL 17.12` (9/9 write-through) | Live (`UP/DOWN` verified) |

## Feature Matrix

| Domain | Capabilities Implemented &amp; Verified (`v0.15.1`) |
| --- | --- |
| **Auth, PTY, Consoles &amp; RFC (`v0.15.1`)** | Self-hosted **6-char case-sensitive disjoint `560×112` Go Mono Bold PNG CAPTCHA** (`GET /api/auth/captcha`, single-use `5m` TTL, `120/min` budget, auto-regenerate, **`10x/15m` lock `429 CAPTCHA_LOCKED`**, dev SVG fallback), two-step TOTP MFA prompt, fresh-install default `admin@sparkve.local` / `sparkve-admin`, **Gin `v1.13.0`** wrapper, **RFC 9457** + **RFC 6585**, **`@xterm/xterm 6.0.0` PTY Terminal with `42`-snippet drawer**, and guest **Serial/VNC/SPICE console tabs + LF-only `.vv` download** (`GET /api/instances/{id}/console/virt-viewer`) |
| **VMDK/OVA/CT &amp; Boot Splash (`v0.13.0`)** | `os.OpenRoot` anti-XXE / zip-slip-safe inspection &amp; conversion engines for **`.vmdk`**, **`.ova`**, and **Proxmox VE CT (`vzdump-lxc-*.tar.*`)**; pure-Go 24-bit `640×480` BMP **`SparkVE-HyperVisor` ASCII boot logo** injected via SeaBIOS `fw_cfg` + SMBIOS `manufacturer=SparkVE-HyperVisor` for all non-LXC VMs (`GET /api/meta/boot-logo`) |
| **Observatory &amp; SRE SLA (`v0.13.0`)** | Adapted from sibling `spark*` repositories: per-core `/proc/stat`, kernel slab/dirty/pageTables/vmstat, **Linux PSI (`cpu`/`memory`/`io`)**, SRE error budget (`43200*(100-target)/100`), `1h`/`6h` burn rates, MTTD/MTTR, `p50`/`p95`/`p99` percentiles, and `log1p` heatmap (`GET /api/telemetry/deep`, `POST /api/observability/sla/summary`) |
| **VM Lifecycle &amp; Provisioning** | Pure-Go `go-libvirt` list (`Active\|Inactive`), define, start, stop, force-stop, reboot, reset, pause/suspend, resume, delete; real `qemu-img` (`qcow2`/`raw`) &amp; Ceph-RBD disk creation with atomic rollback; real `cloud-localds`/`genisoimage` NoCloud seed ISO (`POST /api/instances/cloudinit`); live XML vCPU/RAM resize (`PUT /api/instances/{id}`); snapshot create, policy runner (`POST /api/snapshots/run`) &amp; rollback |
| **Storage &amp; Images** | Live OpenZFS (`zpool list -Hp`) &amp; Ceph-RBD pool verification (`env:`/`vault:` `secretRef` enforced); interactive Ceph-RBD create/list/delete browser (protects active/locked volumes); streaming `512 MiB` ISO/image upload (`os.OpenRoot`, raw `Content-Disposition` guard, `15m` deadlines, SHA-256) + on-disk merge |
| **Ceph &amp; Cluster Ops** | Live `ceph status -f json` monitor, safe `refresh` &amp; `scrub-pool` actions (`export-keyring` refused), Corosync quorum-guarded maintenance toggle (`409 QUORUM_REQUIRED`, short-hostname/FQDN canonicalized), 3-node peer telemetry federation, SSE event stream (`/api/events` with `Last-Event-ID`) |
| **Networking &amp; Firewall** | Live kernel NIC &amp; counter panel, Linux bridge/bond/VLAN CRUD, CRLF-safe `/etc/network/interfaces` preview (`inet`/`inet6`), IPAM CIDR/range/capacity CRUD, Firewall CRUD with scoped `/etc/nftables.conf` preview (no global `flush ruleset`) |
| **Security &amp; RBAC** | Zero client-trusted role headers; OWASP `crypto/pbkdf2` (`600k` iter), CSPRNG opaque Bearer tokens (SHA-256 at rest), `os.OpenRoot` fail-closed `state.json` (+ HMAC-SHA256), DNS-resolving SSRF guard (blocks `::ffff:*`, `.local`, `.internal`, private/CGNAT), SHA-256 hash-chained audit trail with truncation anchor, `CSP`/`HSTS`/`X-Frame-Options: DENY` |
| **Governance &amp; Planning** | Windows Profiles A–L + Domain XML Generator (`OVMF` SB + `swtpm` `tpm-crb` + Hyper-V + QGA) + VirtIO-Win `0.1.302` catalog, 80+ Guest OS presets &amp; QEMU CLI preview, live Docker/Podman/Vagrant/K8s/LXC probes, IPMI/Redfish fence planner (`env:` prefix allowlist), SLO evaluator, VMware/Proxmox native `.vma` inspector, tenant quota/showback check, RFC 5424 SIEM export, desired-state drift API, and CSV (formula-safe) / lazy PDF export |

## Quick Start

### Frontend &amp; Express Dev Harness

```bash
bun install --frozen-lockfile
npm run lint
npm test
npm run build
npm run dev
```

### Single-Binary Production Build (`sparkved` + Embedded UI)

```bash
npm run build
cp -r dist backend-go/cmd/sparkved/dist
cd backend-go
gofmt -l . && go vet ./... && go test -race -count=1 ./...
CGO_ENABLED=0 go build -tags embedui -trimpath -ldflags="-s -w" -o /usr/local/bin/sparkved ./cmd/sparkved
rm -rf cmd/sparkved/dist
SPARKVE_LISTEN_ADDR=127.0.0.1:8080 SPARKVE_STATE_DIR=/var/lib/sparkve /usr/local/bin/sparkved
```

## GitHub Actions CI/CD (Automatic — MegaLinter v10, CodeQL v4, Security &amp; Build)

All `6` workflows in [`.github/workflows/`](.github/workflows/) use SHA-pinned actions and least-privilege permissions (`permissions: {}`, `persist-credentials: false`), with `ci`, `mega-linter`, and `codeql` running **automatically** on `push` and `pull_request`:

| Workflow | Triggers | Scope |
| --- | --- | --- |
| [`ci.yml`](.github/workflows/ci.yml) | `push` (`main`, `release/**`, `v*`), `pull_request`, `workflow_dispatch` | TypeScript strict check/tests/build, single-binary Go `1.27.5` `sparkved` + `sparkved-helper` + `sparkve-cli` + `.deb` (`SHA256SUMS.txt` + keyless Cosign `SHA256SUMS.txt.bundle`), and OSS security (`bun audit`, `govulncheck`, `gosec`, `trivy`) |
| [`mega-linter.yml`](.github/workflows/mega-linter.yml) | `push` (`main`, `release/**`), `pull_request`, `workflow_dispatch` | Single dedicated `oxsecurity/megalinter@v10.2.0` runner across Go, TS/JS, Bash, Markdown, YAML, JSON, SQL, HTML, CSS, OpenAPI, Actions, Trivy, Checkov &amp; Secretlint |
| [`codeql.yml`](.github/workflows/codeql.yml) | `push` (`main`, `release/**`), `pull_request`, weekly `schedule`, `workflow_dispatch` | CodeQL v4 Advanced static security analysis (`actions`, `go`, `javascript-typescript`) uploading SARIF to GitHub Code Scanning |
| [`build-kernel.yml`](.github/workflows/build-kernel.yml) / [`build-iso.yml`](.github/workflows/build-iso.yml) / [`publish-iso-release.yml`](.github/workflows/publish-iso-release.yml) | `workflow_call` / `workflow_dispatch` | Debian `13`/`14` `7.3.x` LTS `-sparkve-alsyundawy` kernel + OpenZFS `.deb` + `sparkve-nic-firmware`, hybrid BIOS/UEFI ISO remastering, and draft-first immutable release publisher |

## Security Verification Summary

- **Zero vulnerabilities:** `govulncheck` (`0`), `bun audit` (`0 / 280 packages`), `gosec` (`0 issues`), `golangci-lint` (`0 issues`), `markdownlint-cli2` (`0 issues`), `yamllint` (`0`), `actionlint` (`0`), `shellcheck` (`0`).
- **Live socket hardening:** `libvirtd.socket` &amp; `libvirtd-ro.socket` restricted to `0660 root:libvirt` (`CVE-2026-15268` mitigation); `ufw` default-deny incoming on all 3 nodes.
- **Responsive UI &amp; CWV verified (`v0.15.1`):** `15` viewports (`360×800` Galaxy S25/S26/Xiaomi/POCO, `393×852` iPhone 16/Redmi Note, `402×874` iPhone 16/17 Pro, `412×891` Galaxy S25/S26 Ultra, `430×932` iPhone 16 Pro Max, `440×956` iPhone 17 Pro Max, `852×393` landscape, `640×480` VGA, `768×1024`/`1024×768` iPad, `1280×720`, `1366×768`, `1440×900`, `1920×1080`, `3840×2160` 4K) plus horizontal Terminal (`852×393`) with `OVERFLOW_FAILURES=0`, `LOGIN_DESKTOP_Y_OVERFLOW=0` across `7` desktop heights (`1024×768` to `3840×2160`), `BROWSER_ERRORS=0`, `ROTATE_45_COUNT_OVERVIEW=0`, `HARDWARE_NA_BADGE_COUNT=4`, `BUILTIN_BADGE_COUNT=2`, `INDEX_CACHE_CONTROL=no-store`, and auth **`LCP 492 ms`**.
- **Custom Kernel &amp; ISO Releases (`v0.14.3-iso`):** Live `7.3.11-sparkve-alsyundawy` (`CONFIG_VMWARE_PVSCSI`, `OVERLAY_FS`, `DM_THIN_PROVISIONING`, `VXLAN`, `NF_TABLES_*`, `SECURITY_APPARMOR`, `SECURITY_YAMA`, `SECURITYFS`, `SECCOMP_FILTER`, `CFS_BANDWIDTH`, `BRIDGE_VLAN_FILTERING`) + MOK-signed OpenZFS `2.4.5` DKMS running on all 3 nodes (`node3 → node2 → node1`), plus `22` assets on [`v0.14.3-iso`](https://github.com/alsyundawy/SparkVE-HyperVisor/releases/tag/v0.14.3-iso) including Debian `13` &amp; Debian `14` hybrid BIOS/UEFI `.iso`, high-compression `.iso.tar.xz` (`xz -9`), raw `.img` &amp; `.img.xz` (`dd` / BalenaEtcher), kernel/OpenZFS `.deb`, `SHA256SUMS.txt` &amp; Cosign `SHA256SUMS.txt.bundle` (`build-iso.yml` run `#53275632897`, `7/7` green).

## First-Time SuperAdmin Login &amp; Installation Modes

- **Fresh Install Default Login (ISO, `.deb`, Standalone, or Cluster):** When zero users exist and `SPARKVE_ADMIN_PASSWORD` is unset, `sparkved` automatically seeds **`admin@sparkve.local`** / **`sparkve-admin`** (`RoleSuperAdmin`, persisted to PostgreSQL/`state.json`). Rotate the password immediately after first sign-in under **RBAC &amp; Audit**.
  1. **Disable Default Seeding (One-Time First-Run Setup):** Set `SPARKVE_DEV_DEFAULT_LOGIN=0` in `/etc/sparkve/sparkved.env` (`0600 root:root`), restart `sparkved`, open `https://<HOST>/`, and create the initial `SuperAdmin` account (password `min 10 chars`; locks permanently after creation).
  2. **Environment Override (headless / automation):** Set `SPARKVE_ADMIN_PASSWORD=<strong-password>` in `/etc/sparkve/sparkved.env` (`0600 root:root`), restart `sparkved`, and sign in as **`admin@sparkve.local`**.
- **Deployment Guides:** [Standalone Single-Node Install (Debian 13/14)](./docs/DEPLOYMENT_GUIDE.md#0-standalone-single-node-installation-debian-13--14--no-cluster-required) · [3-Node Cluster Install](./docs/DEPLOYMENT_GUIDE.md#1-3-node-cluster-topology--dns-plan-greenfield-from-scratch)

## Documentation

- [README.id.md](./README.id.md) — Panduan Bahasa Indonesia (`v0.15.1`)
- [docs/dev/PRR_SCORECARD_v0.15.1.md](./docs/dev/PRR_SCORECARD_v0.15.1.md) — Google SRE PRR Scorecard (`v0.15.1`)
- [docs/dev/ONCALL_ESCALATION_MATRIX.md](./docs/dev/ONCALL_ESCALATION_MATRIX.md) &amp; [docs/dev/POSTMORTEM_TEMPLATE.md](./docs/dev/POSTMORTEM_TEMPLATE.md) — On-call &amp; postmortem templates
- [docs/SPARKVE_RFC_COMPLIANCE.md](./docs/SPARKVE_RFC_COMPLIANCE.md) — RFC compliance matrix (`RFC 9457`, `RFC 6585`, `RFC 6455`, `RFC 9110`, etc.)
- [docs/DEPLOYMENT_GUIDE.md](./docs/DEPLOYMENT_GUIDE.md) — Secret-free Standalone Single-Node &amp; 3-Node Cluster Debian `13`/`14` installation guide
- [docs/openapi.yaml](./docs/openapi.yaml) — OpenAPI `3.1.0` control-plane specification
- [CHANGELOG.md](./CHANGELOG.md) — Complete release history
- [DOCNOTE.md](./DOCNOTE.md) — Architecture notes &amp; state ownership
- [WIKI.md](./WIKI.md) — Operational runbook, quorum &amp; RBAC guide
- [ROADMAP.md](./ROADMAP.md) &amp; [TODO.md](./TODO.md) — Evidence-gated roadmap &amp; open tasks
- [walkthrough.md](./walkthrough.md) — Security audit &amp; verification summary
