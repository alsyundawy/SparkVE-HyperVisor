<!-- markdownlint-disable-file MD041 -->

<p align="center">
  <a href="https://sparkve.example.com">
    <img src="docs/screenshots/01-overview.png" width="100%" alt="SparkVE-HyperVisor v0.15.1 — Overview Dashboard (Tema Gelap)" />
  </a>
</p>

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="public/sparkve-logo-dark.png" />
    <img src="public/sparkve-logo.png" width="260" alt="Logo SparkVE-HyperVisor" />
  </picture>
</p>

<h1 align="center">SparkVE-HyperVisor</h1>

<p align="center">
  <b>Platform manajemen hypervisor bare-metal enterprise untuk Debian 13 / 14 berbasis Go 1.27, React 19, QEMU/KVM &amp; libvirt.</b><br>
  <i>Dirancang sebagai alternatif open-source tanpa simulasi terhadap VMware vSphere/ESXi, Proxmox VE, dan Citrix XenServer</i>
</p>

<p align="center">
  <a href="README.md"><b>English</b></a> &nbsp;|&nbsp; <b>Bahasa Indonesia</b>
</p>

<p align="center">
  <a href="https://github.com/alsyundawy/SparkVE-HyperVisor/releases/latest"><img src="https://img.shields.io/badge/Release-v0.15.1-2ea44f?style=for-the-badge&logo=github&logoColor=white" alt="Rilis v0.15.1"></a>
  <a href="https://www.debian.org"><img src="https://img.shields.io/badge/Host_OS-Debian_13.8_Trixie-A81D33?style=for-the-badge&logo=debian&logoColor=white" alt="Debian 13.8"></a>
  <a href="https://go.dev"><img src="https://img.shields.io/badge/Backend-Go_1.27.5_(Zero--CGO)-00ADD8?style=for-the-badge&logo=go&logoColor=white" alt="Go 1.27.5"></a>
  <a href="https://react.dev"><img src="https://img.shields.io/badge/UI-React_19_%2B_TypeScript-61DAFB?style=for-the-badge&logo=react&logoColor=black" alt="React 19"></a>
  <a href="https://www.qemu.org"><img src="https://img.shields.io/badge/Hypervisor-QEMU_11.1_%2B_KVM_%2B_libvirt_12.9-FF6600?style=for-the-badge&logo=linux&logoColor=white" alt="QEMU KVM libvirt"></a>
  <a href="https://ceph.io"><img src="https://img.shields.io/badge/Storage-Ceph_18.2_%2B_OpenZFS_2.4-EF5C55?style=for-the-badge" alt="Ceph dan OpenZFS"></a>
  <a href="https://github.com/alsyundawy/SparkVE-HyperVisor/actions/workflows/ci.yml"><img src="https://github.com/alsyundawy/SparkVE-HyperVisor/actions/workflows/ci.yml/badge.svg?branch=main" alt="SparkVE CI, Security & Build"></a>
  <a href="https://github.com/alsyundawy/SparkVE-HyperVisor/actions/workflows/mega-linter.yml"><img src="https://github.com/alsyundawy/SparkVE-HyperVisor/actions/workflows/mega-linter.yml/badge.svg?branch=main" alt="MegaLinter v10"></a>
  <a href="https://github.com/alsyundawy/SparkVE-HyperVisor/actions/workflows/codeql.yml"><img src="https://github.com/alsyundawy/SparkVE-HyperVisor/actions/workflows/codeql.yml/badge.svg?branch=main" alt="CodeQL Advanced"></a>
</p>

<p align="center">
  <b>SparkVE-HyperVisor</b> menghadirkan daemon control-plane Go single-binary (<code>sparkved</code>) dengan antarmuka React 19 tertanam (tanpa runtime Node.js di produksi), federasi cluster 3-node live, driver pure-Go <code>go-libvirt</code>, provisioning disk nyata <code>qemu-img</code> / Ceph-RBD &amp; Cloud-Init, mode maintenance berpenjaga kuorum, upload ISO streaming <code>os.OpenRoot</code>, autentikasi berstandar OWASP, serta pelaporan jujur HTTP <code>503</code> bila backend belum tersedia.
</p>

<p align="center">
  <a href="https://sparkve.example.com"><img src="https://img.shields.io/badge/🌐_Lab_Live-sparkve.example.com-0284c7?style=for-the-badge" alt="Lab Live"></a>
  <a href="docs/DEPLOYMENT_GUIDE.md"><img src="https://img.shields.io/badge/🚀_Panduan_Deploy-Cluster_3--Node-238636?style=for-the-badge" alt="Panduan Deploy"></a>
  <a href="docs/openapi.yaml"><img src="https://img.shields.io/badge/📘_Kontrak_API-OpenAPI_3.1.0-8957e5?style=for-the-badge" alt="OpenAPI 3.1.0"></a>
  <a href="CHANGELOG.md"><img src="https://img.shields.io/badge/📜_Changelog-v0.15.1-f59e0b?style=for-the-badge" alt="Changelog"></a>
  <a href="docs/manual/README.md"><img src="https://img.shields.io/badge/📚_Manual_Admin-16_Bab-0ea5e9?style=for-the-badge" alt="Manual Admin"></a>
  <a href="docs/dev/PRR_SCORECARD_v0.15.1.md"><img src="https://img.shields.io/badge/🛡️_SRE_PRR-Scorecard_v0.15.1-64748b?style=for-the-badge" alt="SRE PRR Scorecard"></a>
  <a href="WIKI.md"><img src="https://img.shields.io/badge/📖_Wiki_Operasional-Runbook-475569?style=for-the-badge" alt="Wiki Operasional"></a>
</p>

---

## Galeri Screenshot UI Web (`v0.15.1` Baseline)

> Seluruh 30 screenshot berikut diambil dari `sparkved v0.15.1` (single binary dengan wrapper Gin `v1.13.0` + React 19 UI tertanam + Font Awesome `7.3.1` + `@xterm/xterm 6.0.0`, **`INDEX_CACHE_CONTROL=no-store`**, **`ROTATE_45_COUNT_OVERVIEW=0`**, **`HARDWARE_NA_BADGE_COUNT=4`**, **`BUILTIN_BADGE_COUNT=2`**, **`SNIPPETS_DRAWER_OPEN=true`**, **`OVERFLOW_FAILURES=0`** di 15 viewport `360×800` sampai `4K` + Terminal horizontal `852×393`, **`LOGIN_DESKTOP_Y_OVERFLOW=0`** di 7 tinggi desktop, **`AUTH_LCP_MS=492`**, **`BROWSER_ERRORS=0`**) di Debian `13` (`trixie`) dengan IP/MAC/hostname host disamarkan ke rentang dokumentasi RFC 5737 / RFC 3849 (`203.0.113.10`, `2001:db8::10`, `sve-node-01`, `52:54:00:12:34:56`).

<p align="center">
  <img src="docs/screenshots/02-overview-light.png" width="49%" alt="Overview Dashboard (Tema Terang)" />
  <img src="docs/screenshots/27-deploy-vm-modal.png" width="49%" alt="Modal Deploy VM dengan Pratinjau Boot Logo dan CLI QEMU" />
</p>

<p align="center">
  <img src="docs/screenshots/00-auth-setup.png" width="40%" alt="Setup Awal SuperAdmin Satu Kali" />
  <img src="docs/screenshots/29-auth-login.png" width="40%" alt="Halaman Sign In dengan CAPTCHA PNG Go Mono Bold 6 Karakter Case-Sensitive dan Bearer Auth" />
  <img src="docs/screenshots/28-mobile-overview.png" width="16%" alt="Tampilan Mobile Responsif (390x844)" />
</p>

<details>
<summary><b>Lihat Seluruh 25 Screenshot Modul Control Plane</b></summary>

<br>

### Modul Menu Utama

| Instances | Storages |
| :---: | :---: |
| ![Instances](docs/screenshots/03-instances.png) | ![Storages](docs/screenshots/04-storage.png) |

| Images &amp; Cloud-Init | Networks &amp; IPAM |
| :---: | :---: |
| ![Images](docs/screenshots/05-images.png) | ![Networks](docs/screenshots/06-networks.png) |

| Firewall (`nftables`) | Topologi Infrastruktur |
| :---: | :---: |
| ![Firewall](docs/screenshots/07-firewall.png) | ![Topology](docs/screenshots/08-topology.png) |

| Snapshots | Backups &amp; DR |
| :---: | :---: |
| ![Snapshots](docs/screenshots/09-snapshots.png) | ![Backups](docs/screenshots/10-backups.png) |

| Monitoring &amp; Grafik | Ceph Monitor |
| :---: | :---: |
| ![Monitoring](docs/screenshots/11-monitoring.png) | ![Ceph Monitor](docs/screenshots/12-ceph-monitor.png) |

| Ceph Management | Terminal Interaktif PTY (`@xterm/xterm 6.0.0`) |
| :---: | :---: |
| ![Ceph Management](docs/screenshots/13-ceph-management.png) | ![Terminal](docs/screenshots/14-terminal.png) |

### Cluster, Orchestrator &amp; Migrasi

| Cluster &amp; HA | Cluster Ops |
| :---: | :---: |
| ![Cluster](docs/screenshots/15-cluster.png) | ![Cluster Ops](docs/screenshots/16-cluster-ops.png) |

| Docker Orchestrator | Podman Orchestrator |
| :---: | :---: |
| ![Docker](docs/screenshots/17-docker.png) | ![Podman](docs/screenshots/18-podman.png) |

| Vagrant Orchestrator | Kubernetes Orchestrator |
| :---: | :---: |
| ![Vagrant](docs/screenshots/19-vagrant.png) | ![Kubernetes](docs/screenshots/20-kubernetes.png) |

| Migration Center | Integrasi VMware |
| :---: | :---: |
| ![Migration](docs/screenshots/21-migration.png) | ![VMware](docs/screenshots/22-vmware.png) |

| Integrasi Proxmox | Profil Hardware Windows |
| :---: | :---: |
| ![Proxmox](docs/screenshots/23-proxmox.png) | ![Windows Profiles](docs/screenshots/24-windows-profiles.png) |

### Governance &amp; Sistem

| RBAC &amp; Audit Trail | System &amp; Daemon |
| :---: | :---: |
| ![RBAC &amp; Audit](docs/screenshots/25-rbac-audit.png) | ![System &amp; Daemon](docs/screenshots/26-settings.png) |

</details>

---

> Arsitek Utama &amp; Maintainer:<br>
> **[`HARRY DERTIN SUTISNA ALSYUNDAWY (@alsyundawy)`](https://github.com/alsyundawy)** — [`ALSYUNDAWY IT SOLUTION`](https://alsyundawy.com)<br>
>
> 🌐 **[`Lab Live (sparkve.example.com)`](https://sparkve.example.com)** &nbsp;|&nbsp;
> 📘 **[`Spesifikasi OpenAPI 3.1`](docs/openapi.yaml)** &nbsp;|&nbsp;
> 🚀 **[`Panduan Deploy 3-Node`](docs/DEPLOYMENT_GUIDE.md)** &nbsp;|&nbsp;
> 📜 **[`Changelog`](CHANGELOG.md)** &nbsp;|&nbsp;
> 🧠 **[`DOCNOTE`](DOCNOTE.md)** &nbsp;|&nbsp;
> 📖 **[`WIKI Runbook`](WIKI.md)** &nbsp;|&nbsp;
> 🗺️ **[`ROADMAP`](ROADMAP.md)** &nbsp;|&nbsp;
> ✅ **[`TODO`](TODO.md)** &nbsp;|&nbsp;
> 📋 **[`Master Task List`](SPARKVE-HYPERVISOR-2027-MASTER_TASK_LIST_PLAN.md)**

---

> [!IMPORTANT]
>
> ### Prinsip Rekayasa Jujur &amp; Tanpa Simulasi
>
> - **Nol Data Palsu:** Backend/perangkat keras yang tidak tersedia selalu mengembalikan **`HTTP 503 Service Unavailable`** dengan kode galat eksplisit — tidak ada progres palsu, IOPS fiktif, atau status kesehatan buatan.
> - **Paritas Jujur:** `HA Restart != vSphere FT`. Engine software, API, dan harness sudah tersedia untuk XML Windows KVM (`OVMF` Secure Boot + `swtpm` `tpm-crb` + Hyper-V + QGA + harness DiskSpd), fencing IPMI/Redfish, relay PTY &amp; konsol guest Serial/VNC/SPICE (`creack/pty v1.1.25`, subprotocol `binary`, unduh `.vv` LF-only, drawer `42` snippet terminal), CAPTCHA PNG Go Mono Bold `560×112` 6 karakter case-sensitive disjoin (`120/min` budget, `10x/15m` lock; fallback SVG di dev harness), inspektor VMDK/OVA/CT, boot splash SeaBIOS BMP + SMBIOS, Deep Kernel Telemetry &amp; SRE SLA Observatory, kepatuhan RFC 9457 / RFC 6585, OIDC/SAML/LDAP/TOTP, probe LXC, dan pembaca `.vma` native Go; Bootstrap &amp; jQuery sengaja tidak ditambahkan ke SPA React 19 + Tailwind v4 (`ADR-010`). Eksekusi eksternal (boot ISO Windows berlisensi &amp; skor DiskSpd riil, BMC bare-metal fisik, sertifikasi vendor HCL, pen-test pihak ketiga, serta integrasi runtime backup dirty-bitmap / TLS live migration multi-node) tetap dilacak jujur di [`ROADMAP.md`](./ROADMAP.md).
> - **Catatan Upstream Lab:** `ceph-mgr 18.2.7` pada Debian 13 melaporkan `HEALTH_WARN` karena bug upstream PyO3 subinterpreter; SparkVE menampilkan status tersebut apa adanya.

---

## Arsitektur Cluster (`v0.15.1`)

```mermaid
flowchart TB
  UI["React 19 + Strict TS + Tailwind v4 SPA (Embedded //go:embed)"] -->|"HTTPS · HTTP/2 · Gzip · Bearer Auth"| NGX["Nginx Reverse Proxy (TLS IPv4-Only, 512m /api/images/upload)"]
  NGX --> SV1["node1 · sparkved v0.15.1 + helper (AppArmor enforce, Go 1.27.5)"]
  SV1 <-->|"SPARKVE_CLUSTER_PEERS (Privat 10.200.0.96/28)"| SV2["node2 · sparkved v0.15.1 + helper"]
  SV1 <-->|"SPARKVE_CLUSTER_PEERS (Privat 10.200.0.96/28)"| SV3["node3 · sparkved v0.15.1 + helper"]
  SV1 --> PG["PostgreSQL 17.12 (pgx/v5 v5.14.1, Migrasi 0001-0004)"]
  SV1 --> LV["libvirt 12.9 (0660 root:libvirt) · QEMU 11.1.4 · KVM"]
  SV1 --> ZFS["OpenZFS 2.4.5 (sparkve-zfs: vms, isos, backups)"]
  SV1 --> CEPH["Ceph 18.2.7 Reef (3 MON · 2 MGR · 3 OSD · sparkve-rbd)"]
  SV1 --> CORO["Corosync 3.1.9 (knet AES-256/SHA-256, 3/3 Quorate)"]
  SV1 --> ETCD["etcd 3.7.5 (3/3 Healthy Raft Consensus)"]
```

## Baseline Cluster 3-Node Terverifikasi (`v0.15.1`)

| Komponen | Versi / Konfigurasi Terverifikasi | Status |
| --- | --- | --- |
| **Node (`node1`–`node3`)** | Debian `13.8` (Trixie), kernel **`7.3.11-sparkve-alsyundawy`** (`LSM=lockdown,capability,yama,apparmor`), `8 vCPU`, `31 GiB RAM`/node | Live (`ufw` + AppArmor `enforce`) |
| **Control Plane** | `sparkved v0.15.1` + `sparkved-helper` (`18/18` RPC live) + `sparkve-cli` (`Go 1.27.5`, Gin `v1.13.0`, `CGO_ENABLED=0`, `292` `.go` / `121` test / `70` pkg dir, PG `17.12` `0001`–`0004`) | Target `v0.15.1` (baseline `v0.15.0` live `3/3`) |
| **API &amp; CLI** | `168` operasi HTTP di `143` path OpenAPI `3.1.0` (RFC 9457 / RFC 6585) · `29` perintah `sparkve-cli` (`28` excl. `version`) | Terverifikasi (`pkg/sparkveclient`) |
| **Web Frontend** | React `19.3.1`, Vite `8.4.6`, Tailwind CSS `4.3.5`, Font Awesome `7.3.1`, `@xterm/xterm 6.0.0`, `23` lazy route | Terverifikasi (`HTTP/2` + Gzip) |
| **Virtualisasi** | `QEMU 11.1.4`, `libvirt 12.9.0` (socket `0660`), `OVMF`, `swtpm` | Live (`hv=True`) |
| **Storage** | `OpenZFS 2.4.5` (`sparkve-zfs`) + `Ceph 18.2.7` (`3× OSD`, `sparkve-rbd`) | Live (RBD CRUD teruji) |
| **Cluster &amp; DB** | `Corosync 3.1.9` (`3/3`), `etcd 3.7.5` (`3/3`), `PostgreSQL 17.12` (write-through 9/9) | Live (`UP/DOWN` teruji) |

## Ringkasan Fitur

- **Auth CAPTCHA, PTY Interaktif, Konsol &amp; RFC (`v0.15.1`):** CAPTCHA **PNG Go Mono Bold `560×112` 2× Retina** 6 karakter case-sensitive disjoin non-ambigu (`GET /api/auth/captcha`, single-use TTL `5m`, budget `120/min`, auto-regenerate saat salah, **`10x/15m` lock `429 CAPTCHA_LOCKED`**, fallback SVG di dev harness), prompt MFA TOTP dua langkah, login default instalasi baru `admin@sparkve.local` / `sparkve-admin`, wrapper **Gin `v1.13.0`**, **RFC 9457** + **RFC 6585**, **terminal PTY WebSocket `@xterm/xterm 6.0.0` dengan drawer `42` snippet**, serta tab konsol guest **Serial/VNC/SPICE + unduh `.vv` LF-only** (`GET /api/instances/{id}/console/virt-viewer`).
- **VMDK/OVA/CT, Boot Splash &amp; SRE Observatory (`v0.13.0`):** Inspektor/konverter aman `os.OpenRoot` anti-XXE/zip-slip untuk `.vmdk`, `.ova`, dan **Proxmox VE CT (`vzdump-lxc-*.tar.*`)**; boot logo **`SparkVE-HyperVisor` 24-bit `640×480` BMP + ASCII art** via SeaBIOS `fw_cfg` &amp; SMBIOS untuk semua VM non-LXC; **Deep Kernel Telemetry &amp; SRE SLA Observatory** (`per-core /proc/stat`, slab/dirty/pageTables, Linux PSI, error budget, burn rate `1h`/`6h`, MTTD/MTTR, `p50`/`p95`/`p99`, heatmap `log1p`).
- **Siklus Hidup &amp; Provisioning VM Nyata:** Driver pure-Go `go-libvirt` (`Active|Inactive`), alokasi disk `qemu-img` (`qcow2`/`raw`) &amp; Ceph-RBD dengan rollback atomik, generator seed ISO NoCloud (`cloud-localds`/`genisoimage`) via `POST /api/instances/cloudinit`, resize vCPU/RAM XML (`PUT /api/instances/{id}`), snapshot policy runner (`POST /api/snapshots/run`), serta rollback snapshot.
- **Storage, RBD Browser &amp; Upload ISO:** Verifikasi live pool OpenZFS/Ceph-RBD (`secretRef` wajib `env:`/`vault:`), UI tambah/hapus volume Ceph-RBD (melindungi volume terkunci/aktif), upload ISO streaming `512 MiB` (`os.OpenRoot`, validasi `Content-Disposition` mentah, deadline `15m`, SHA-256).
- **Ceph &amp; Operasi Cluster:** Probe live `ceph status -f json`, aksi aman `refresh` &amp; `scrub-pool` (`export-keyring` ditolak), toggle mode maintenance berpenjaga kuorum Corosync (`409 QUORUM_REQUIRED`), federasi 3-node, dan stream event SSE `/api/events`.
- **Jaringan, Firewall &amp; Keamanan:** Panel NIC kernel live, CRUD bridge/bond/VLAN + pratinjau `/etc/network/interfaces` aman CRLF (`inet`/`inet6`), IPAM CIDR/kapasitas, firewall + `/etc/nftables.conf` ter-scope, autentikasi OWASP `pbkdf2-sha256` (`600k` iter), fail-closed `state.json`, guard SSRF DNS-resolving, audit trail SHA-256 hash-chain, `CSP`/`HSTS`/`X-Frame-Options: DENY`.
- **Katalog, Windows, Fencing &amp; Otomasi:** Profil Windows A–L + Generator Domain XML (`OVMF` SB + `swtpm` `tpm-crb` + Hyper-V + QGA) + `virtio-win 0.1.302`, 80+ preset Guest OS, probe live Docker/Podman/Vagrant/K8s/LXC, planner fencing IPMI/Redfish (allowlist prefix `env:`), evaluator SLO, inspektor `.vma` native Go, cek kuota/showback tenant, ekspor SIEM RFC 5424, API drift `desired-state`, serta ekspor CSV aman formula &amp; PDF lazy.

## Menjalankan Proyek

```bash
bun install --frozen-lockfile
npm run lint
npm test
npm run build
npm run dev
```

### Build Binary Tunggal Produksi (`sparkved` + Embedded UI)

```bash
npm run build
cp -r dist backend-go/cmd/sparkved/dist
cd backend-go
gofmt -l . && go vet ./... && go test -race -count=1 ./...
CGO_ENABLED=0 go build -tags embedui -trimpath -ldflags="-s -w" -o /usr/local/bin/sparkved ./cmd/sparkved
rm -rf cmd/sparkved/dist
```

## GitHub Actions CI/CD (Otomatis — MegaLinter v10, CodeQL v4, Security &amp; Build)

Seluruh `6` workflow di [`.github/workflows/`](.github/workflows/) memakai action ter-pin SHA dan izin least-privilege (`permissions: {}`, `persist-credentials: false`), dengan `ci`, `mega-linter`, dan `codeql` berjalan **otomatis** pada `push` dan `pull_request`:

| Workflow | Trigger | Cakupan |
| --- | --- | --- |
| [`ci.yml`](.github/workflows/ci.yml) | `push` (`main`, `release/**`, `v*`), `pull_request`, `workflow_dispatch` | Lint/test/build TypeScript, build single-binary Go `1.27.5` `sparkved` + `sparkved-helper` + `sparkve-cli` + `.deb` (`SHA256SUMS.txt` + keyless Cosign `SHA256SUMS.txt.bundle`), dan security OSS (`bun audit`, `govulncheck`, `gosec`, `trivy`) |
| [`mega-linter.yml`](.github/workflows/mega-linter.yml) | `push` (`main`, `release/**`), `pull_request`, `workflow_dispatch` | Satu runner khusus `oxsecurity/megalinter@v10.2.0` untuk Go, TS/JS, Bash, Markdown, YAML, JSON, SQL, HTML, CSS, OpenAPI, Actions, Trivy, Checkov &amp; Secretlint |
| [`codeql.yml`](.github/workflows/codeql.yml) | `push` (`main`, `release/**`), `pull_request`, jadwal mingguan, `workflow_dispatch` | Analisis keamanan statis CodeQL v4 Advanced (`actions`, `go`, `javascript-typescript`) dengan unggahan SARIF ke GitHub Code Scanning |
| [`build-kernel.yml`](.github/workflows/build-kernel.yml) / [`build-iso.yml`](.github/workflows/build-iso.yml) / [`publish-iso-release.yml`](.github/workflows/publish-iso-release.yml) | `workflow_call` / `workflow_dispatch` | Kernel Debian `13`/`14` `7.3.x` LTS `-sparkve-alsyundawy` + OpenZFS `.deb` + `sparkve-nic-firmware`, remaster ISO hybrid BIOS/UEFI, dan publisher release immutable draft-first |

## Login Awal SuperAdmin &amp; Mode Instalasi

- **Login Default Instalasi Baru (ISO, `.deb`, Standalone, atau Cluster):** Saat belum ada user di database dan `SPARKVE_ADMIN_PASSWORD` kosong, `sparkved` otomatis membuat akun **`admin@sparkve.local`** / **`sparkve-admin`** (`RoleSuperAdmin`, tersimpan persisten di PostgreSQL/`state.json`). Segera ganti password setelah login pertama melalui menu **RBAC &amp; Audit**.
  1. **Nonaktifkan Default Seed (One-Time First-Run Setup):** Isi `SPARKVE_DEV_DEFAULT_LOGIN=0` di `/etc/sparkve/sparkved.env` (`0600 root:root`), restart `sparkved`, buka `https://<HOST>/`, lalu buat akun `SuperAdmin` pertama (password minimal `10` karakter; otomatis terkunci setelah dibuat).
  2. **Override Environment (headless / otomasi):** Isi `SPARKVE_ADMIN_PASSWORD=<password-kuat>` di `/etc/sparkve/sparkved.env` (`0600 root:root`), restart `sparkved`, lalu login dengan email **`admin@sparkve.local`**.
- **Panduan Instalasi:** [Standalone Single-Node (Debian 13/14)](./docs/DEPLOYMENT_GUIDE.md#0-standalone-single-node-installation-debian-13--14--no-cluster-required) · [Cluster 3-Node](./docs/DEPLOYMENT_GUIDE.md#1-3-node-cluster-topology--dns-plan-greenfield-from-scratch)

## Dokumentasi Terkait

- [README.md](./README.md) — Dokumentasi Bahasa Inggris (`v0.15.1`)
- [docs/dev/PRR_SCORECARD_v0.15.1.md](./docs/dev/PRR_SCORECARD_v0.15.1.md) — Google SRE PRR Scorecard (`v0.15.1`)
- [docs/dev/ONCALL_ESCALATION_MATRIX.md](./docs/dev/ONCALL_ESCALATION_MATRIX.md) &amp; [docs/dev/POSTMORTEM_TEMPLATE.md](./docs/dev/POSTMORTEM_TEMPLATE.md) — Template on-call &amp; postmortem
- [docs/SPARKVE_RFC_COMPLIANCE.md](./docs/SPARKVE_RFC_COMPLIANCE.md) — Matriks kepatuhan RFC (`RFC 9457`, `RFC 6585`, `RFC 6455`, `RFC 9110`, dll.)
- [docs/DEPLOYMENT_GUIDE.md](./docs/DEPLOYMENT_GUIDE.md) — Panduan instalasi Standalone Single-Node &amp; Cluster 3-Node Debian `13`/`14` tanpa secret
- [docs/openapi.yaml](./docs/openapi.yaml) — Spesifikasi API OpenAPI `3.1.0`
- [CHANGELOG.md](./CHANGELOG.md) — Riwayat rilis lengkap
- [DOCNOTE.md](./DOCNOTE.md) — Catatan arsitektur &amp; kepemilikan state
- [WIKI.md](./WIKI.md) — Runbook operasional, kuorum &amp; RBAC
- [ROADMAP.md](./ROADMAP.md) &amp; [TODO.md](./TODO.md) — Peta jalan berbasis bukti &amp; tugas terbuka
- [walkthrough.md](./walkthrough.md) — Ringkasan audit keamanan &amp; verifikasi
