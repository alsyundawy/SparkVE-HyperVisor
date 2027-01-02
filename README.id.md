<!-- markdownlint-disable-file MD041 MD033 -->

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="public/sparkve-logo-dark.png" />
    <img src="public/sparkve-logo.png" width="290" alt="Logo SparkVE-HyperVisor" />
  </picture>
</p>

<h1 align="center">SparkVE-HyperVisor</h1>

<p align="center">
  <b>Platform manajemen hypervisor bare-metal enterprise untuk Debian 13 / 14 berbasis Go 1.27, React 19, QEMU/KVM &amp; libvirt.</b><br />
  <i>Alternatif open-source tanpa simulasi terhadap VMware vSphere/ESXi, Proxmox VE, dan Citrix XenServer</i>
</p>

<p align="center">
  <a href="README.md"><b>English</b></a> &nbsp;|&nbsp; <b>Bahasa Indonesia</b>
</p>

<p align="center">
  <a href="https://github.com/alsyundawy/SparkVE-HyperVisor/releases/latest"><img src="https://img.shields.io/badge/Release-v0.15.1-2ea44f?style=for-the-badge&logo=github&logoColor=white" alt="Rilis v0.15.1" /></a>
  <a href="https://www.debian.org"><img src="https://img.shields.io/badge/Host_OS-Debian_13_%2F_14-A81D33?style=for-the-badge&logo=debian&logoColor=white" alt="Debian 13/14" /></a>
  <a href="https://go.dev"><img src="https://img.shields.io/badge/Backend-Go_1.27.5_(Zero--CGO)-00ADD8?style=for-the-badge&logo=go&logoColor=white" alt="Go 1.27.5" /></a>
  <a href="https://react.dev"><img src="https://img.shields.io/badge/UI-React_19_%2B_TypeScript-61DAFB?style=for-the-badge&logo=react&logoColor=black" alt="React 19" /></a>
  <a href="https://www.qemu.org"><img src="https://img.shields.io/badge/Hypervisor-QEMU_11.1_%2B_libvirt_12.9-FF6600?style=for-the-badge&logo=linux&logoColor=white" alt="QEMU dan libvirt" /></a>
  <a href="https://ceph.io"><img src="https://img.shields.io/badge/Storage-Ceph_18.2_%2B_OpenZFS_2.4-EF5C55?style=for-the-badge" alt="Ceph dan OpenZFS" /></a>
  <a href="https://github.com/alsyundawy/SparkVE-HyperVisor/actions/workflows/ci.yml"><img src="https://github.com/alsyundawy/SparkVE-HyperVisor/actions/workflows/ci.yml/badge.svg?branch=main" alt="CI" /></a>
  <a href="https://github.com/alsyundawy/SparkVE-HyperVisor/actions/workflows/mega-linter.yml"><img src="https://github.com/alsyundawy/SparkVE-HyperVisor/actions/workflows/mega-linter.yml/badge.svg?branch=main" alt="MegaLinter v10" /></a>
  <a href="https://github.com/alsyundawy/SparkVE-HyperVisor/actions/workflows/codeql.yml"><img src="https://github.com/alsyundawy/SparkVE-HyperVisor/actions/workflows/codeql.yml/badge.svg?branch=main" alt="CodeQL" /></a>
</p>

<p align="center">
  <a href="https://sparkve.example.com">
    <img src="docs/screenshots/01-overview.png" width="100%" alt="SparkVE-HyperVisor v0.15.1 Overview Dashboard (Tema Gelap)" />
  </a>
</p>

<p align="center">
  <a href="docs/DEPLOYMENT_GUIDE.md"><img src="https://img.shields.io/badge/Deploy-Panduan_4_Mode-238636?style=for-the-badge" alt="Panduan Deploy 4 Mode" /></a>
  <a href="docs/openapi.yaml"><img src="https://img.shields.io/badge/API-OpenAPI_3.1.0_(196_ops)-8957e5?style=for-the-badge" alt="OpenAPI 3.1.0" /></a>
  <a href="docs/manual/README.md"><img src="https://img.shields.io/badge/Manual-16_Bab-0ea5e9?style=for-the-badge" alt="Manual Admin" /></a>
  <a href="CHANGELOG.md"><img src="https://img.shields.io/badge/Changelog-v0.15.1-f59e0b?style=for-the-badge" alt="Changelog" /></a>
  <a href="docs/dev/PRR_SCORECARD_v0.15.1.md"><img src="https://img.shields.io/badge/SRE_PRR-BELUM_SIAP_GA-dc2626?style=for-the-badge" alt="Status SRE PRR" /></a>
</p>

---

> [!WARNING]
> **Status Kesiapan Produksi Jujur (`v0.15.1`):** SparkVE-HyperVisor `v0.15.1` cocok untuk **lab, evaluasi, dan pengujian cluster 3-node internal**. Versi ini **BELUM** disetujui untuk produksi enterprise GA `v1.0.0`. Gerbang eksternal dan celah runtime yang masih terbuka meliputi uji fisik BMC/Redfish/mati-listrik/ISO Windows berlisensi, migrasi bertahap Ceph `18.2.7 -> 20.2.6 -> 21.2.2`, endpoint migrasi TLS & backup dirty-bitmap (`503`), `4` domain `opsanalytics` yang belum terhubung (`proxmox`, `vmware`, `migration`, `kubernetes`), serta `3` paket library Go yang belum di-wire ke runtime. Rincian penuh ada di [`docs/dev/PRR_SCORECARD_v0.15.1.md`](docs/dev/PRR_SCORECARD_v0.15.1.md).

---

## Navigasi

- [Pusat Dokumentasi & Manual Admin](#pusat-dokumentasi--manual-admin)
- [Ringkasan & Nilai Utama](#ringkasan--nilai-utama)
- [Galeri Screenshot UI Web (`v0.15.1`)](#galeri-screenshot-ui-web-v0151)
- [Fitur Utama & Matriks Kemampuan](#fitur-utama--matriks-kemampuan)
- [Arsitektur Sistem & Topologi Komponen](#arsitektur-sistem--topologi-komponen)
- [Matriks Instalasi (4 Mode)](#matriks-instalasi-4-mode)
- [Unduhan & Katalog Artefak](#unduhan--katalog-artefak)
- [Setup Developer, Offload VM & Verifikasi CI](#setup-developer-offload-vm--verifikasi-ci)
- [Sorotan Changelog](#sorotan-changelog)
- [Tanya Jawab (FAQ)](#tanya-jawab-faq)
- [Maintainer & Kontak](#maintainer--kontak)
- [Lisensi](#lisensi)

---

## Pusat Dokumentasi & Manual Admin

| Dokumen | Cakupan |
| --- | --- |
| [`docs/DEPLOYMENT_GUIDE.md`](docs/DEPLOYMENT_GUIDE.md) | Panduan copy-paste lengkap: Standalone ISO, Standalone Debian Baru, Cluster 3-Node ISO, Cluster 3-Node Debian Baru, PG `0001`-`0004`, Corosync, `etcd`, Ceph, Nginx TLS, `ufw`, backup |
| [`docs/manual/README.md`](docs/manual/README.md) | Manual administrator 16 bab dengan glosarium vSphere/Proxmox/SparkVE |
| [`docs/openapi.yaml`](docs/openapi.yaml) | Kontrak OpenAPI `3.1.0` (`170` path, `196` operasi HTTP, `0` duplikat `operationId`) |
| [`docs/dev/PRR_SCORECARD_v0.15.1.md`](docs/dev/PRR_SCORECARD_v0.15.1.md) | Scorecard Google SRE PRR & daftar jujur gate `NO-GO` GA |
| [`DOCNOTE.md`](DOCNOTE.md) · [`ROADMAP.md`](ROADMAP.md) · [`TODO.md`](TODO.md) | Catatan arsitektur, roadmap, dan daftar tugas |
| [`CHANGELOG.md`](CHANGELOG.md) · [`WIKI.md`](WIKI.md) | Riwayat rilis lengkap & runbook operasional |

---

## Ringkasan & Nilai Utama

SparkVE-HyperVisor menggabungkan daemon control-plane Go statis zero-CGO (`sparkved`) dengan UI React 19 + Tailwind CSS v4 tertanam (tanpa runtime Node.js di produksi), didampingi helper RPC berhak terbatas (`sparkved-helper`, `16` metode allowlist terverifikasi `SO_PEERCRED`) serta CLI stdlib (`sparkve-cli`, `29` perintah).

- **Kontrak Tanpa Simulasi:** Perangkat keras yang tidak tersedia, kredensial belum diset, atau backend nonaktif mengembalikan `HTTP 503 Service Unavailable` (RFC 9457 Problem Details), bukan data atau progres palsu.
- **Pemisahan Mode Jelas:** Jalankan sebagai `SPARKVE_MODE=standalone` (tanpa Corosync, `etcd`, maupun Ceph) atau `SPARKVE_MODE=cluster` (3-node Corosync `knet` + `etcd` `3.7.5` + Ceph `18.2.7` + PostgreSQL `17.12`).
- **Branding Transparan Ganda (Terang & Gelap):** Aset PNG transparan khusus tema terang (`public/sparkve-logo.png`, `sparkve-emblem.png`) dan tema gelap (`public/sparkve-logo-dark.png`, `sparkve-emblem-dark.png`) dipakai konsisten di UI, boot splash SeaBIOS BMP, dan README GitHub.

---

## Galeri Screenshot UI Web (`v0.15.1`)

> Seluruh screenshot diambil dari `sparkved v0.15.1` di Debian `13` (`trixie`) dengan IP/MAC/hostname disamarkan ke rentang dokumentasi RFC 5737 / RFC 3849 (`203.0.113.10`, `2001:db8::10`, `sve-node-01`, `52:54:00:12:34:56`). Termasuk logo dark-mode kontras tinggi, **CAPTCHA PNG 6 karakter Go Bold miring posisi acak** (`29-auth-login.png`), **terminal PTY xterm.js 6.0.0 dengan drawer 42 snippet** (`14-terminal.png`), serta **tab konsol guest Serial/VNC/SPICE** (`03-instances.png`).

<p align="center">
  <img src="docs/screenshots/02-overview-light.png" width="49%" alt="Overview Dashboard (Tema Terang)" />
  <img src="docs/screenshots/27-deploy-vm-modal.png" width="49%" alt="Modal Deploy VM dengan Pratinjau Boot Logo dan CLI QEMU" />
</p>

<p align="center">
  <img src="docs/screenshots/00-auth-setup.png" width="40%" alt="Setup Awal SuperAdmin Satu Kali" />
  <img src="docs/screenshots/29-auth-login.png" width="40%" alt="Halaman Sign In dengan CAPTCHA PNG Go Bold Miring 6 Karakter" />
  <img src="docs/screenshots/28-mobile-overview.png" width="16%" alt="Tampilan Mobile Responsif (390x844)" />
</p>

<details>
<summary><b>Lihat Seluruh 25 Screenshot Modul Control Plane</b></summary>

<br />

### Modul Menu Utama

| Instances | Storages |
| :---: | :---: |
| ![Instances](docs/screenshots/03-instances.png) | ![Storages](docs/screenshots/04-storage.png) |

| Images & Cloud-Init | Networks & IPAM |
| :---: | :---: |
| ![Images](docs/screenshots/05-images.png) | ![Networks](docs/screenshots/06-networks.png) |

| Firewall (`nftables`) | Topologi Infrastruktur |
| :---: | :---: |
| ![Firewall](docs/screenshots/07-firewall.png) | ![Topology](docs/screenshots/08-topology.png) |

| Snapshots | Backups & DR |
| :---: | :---: |
| ![Snapshots](docs/screenshots/09-snapshots.png) | ![Backups](docs/screenshots/10-backups.png) |

| Monitoring & Grafik | Ceph Monitor |
| :---: | :---: |
| ![Monitoring](docs/screenshots/11-monitoring.png) | ![Ceph Monitor](docs/screenshots/12-ceph-monitor.png) |

| Ceph Management | Terminal Interaktif PTY (`@xterm/xterm 6.0.0`) |
| :---: | :---: |
| ![Ceph Management](docs/screenshots/13-ceph-management.png) | ![Terminal](docs/screenshots/14-terminal.png) |

### Cluster, Orchestrator & Migrasi

| Cluster & HA | Cluster Ops |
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

### Governance & Sistem

| RBAC & Audit Trail | System & Daemon |
| :---: | :---: |
| ![RBAC & Audit](docs/screenshots/25-rbac-audit.png) | ![System & Daemon](docs/screenshots/26-settings.png) |

</details>

---

## Fitur Utama & Matriks Kemampuan

| Area | Aktif Hari Ini (`v0.15.1`) | Catatan / Celah Jujur |
| --- | --- | --- |
| **Compute & Guest** | RPC pure-Go `go-libvirt`, lifecycle QEMU/KVM, Cloud-Init NoCloud, boot splash BMP SeaBIOS, guard Windows (`A`-`H`) & profil workload (`A`-`L`), cek XML VFIO/IOMMU | Migrasi TLS live & `migrate-rbd` mengembalikan `503`; uji ISO Windows berlisensi + DiskSpd belum selesai |
| **Konsol & Terminal** | WebSocket PTY `@xterm/xterm 6.0.0` (`creack/pty`, `SuperAdmin`, AppArmor `bash ix` di bawah `NoNewPrivileges=true` + `bash-completion`), `42` snippet bawaan (CRUD `localStorage` + impor/ekspor JSON), tab Serial/VNC/SPICE, unduh `.vv` | Relay guest mengembalikan `503 CONSOLE_UNAVAILABLE` sebelum `SPARKVE_{SERIAL,VNC,SPICE}_TARGET` diset |
| **Storage** | Direktori lokal, OpenZFS `2.4.5`, Ceph-RBD (`ceph.stats` & `ceph.rbd` lewat `sparkved-helper` + banner Ceph live), probe SMART lewat `sparkved-helper`, validasi NFS/iSCSI/NVMe-oF | Bug upstream Debian 13 `ceph-mgr 18.2.7` PyO3 `HEALTH_WARN`; upgrade bertahap `18.2 -> 20.2 -> 21.2` belum dijalankan |
| **Auth & Keamanan** | Login default instalasi baru `admin@sparkve.local` / `sparkve-admin`, PBKDF2-SHA256 `600k`, **CAPTCHA PNG 6-warna cerah Go Bold `600x108`** (`18` karakter, kunci `10x/15m`), MFA TOTP RFC 6238 (`SPARKVE_SECRETS_KEY`), RBAC/ScopeRule/ABAC, AppArmor `enforce` (`sparkved` menolak `/proc/[0-9]*/environ`, `sparkved-helper`), `DashboardFooter` rata tengah, mTLS ECDSA P-256, audit hash-chain + SIEM RFC 5424 | MFA mengembalikan `503 MFA_UNAVAILABLE` sebelum `SPARKVE_SECRETS_KEY` diset; pen-test pihak ketiga belum selesai |
| **Observability** | `110` metrik non-meta + `2` meta = `112` metrik Prometheus `sparkve_*`, `29` alert rule, `42` entri Grafana, Dual-Plane SLA v2, Linux PSI, telemetri `/proc`, probe runtime `docker`/`podman`/`vagrant` via helper + klien `kubernetes` | `opsanalytics` mengembalikan `503` untuk `kubernetes`, `proxmox`, `vmware`, dan `migration` sebelum sumber eksternal disambungkan; `podman.socket` dan `VAGRANT_HOME=/var/lib/sparkve/vagrant` wajib aktif |
| **Paket & ISO** | `.deb` reproduktif (memuat `migrations/*.sql`, drop-in socket, AppArmor `ptrace`), ISO hybrid BIOS/UEFI + `.iso.tar.xz` + `.img` + `.img.xz`, profil firmware `server-slim`, kernel `7.3.11-sparkve-alsyundawy` | `v0.15.1-iso` belum dipublikasikan (`v0.14.3-iso` adalah rilis ISO terbaru) |

---

## Arsitektur Sistem & Topologi Komponen

```mermaid
flowchart LR
  UI["React 19 SPA (Embedded dist)"] -->|HTTPS / Bearer / SSE / WS| NGX["Nginx Reverse Proxy (TLS, Rate Limit)"]
  NGX --> SPV["sparkved (Go 1.27.5, non-root, AppArmor enforce)"]
  SPV -->|Unix SO_PEERCRED /run/sparkve-helper/helper.sock| HLP["sparkved-helper (16 RPC allowlist)"]
  SPV -->|Unix /run/libvirt/libvirt-sock 0660| LIB["libvirtd / QEMU / KVM"]
  SPV -->|PG17 0001-0004 Primary saja| PG["PostgreSQL 17.12"]
  HLP --> SYS["Ceph / SMART / LXC / nftables / ifreload / apt / mount"]
  SPV -->|Mode cluster jaringan privat| CL["Corosync 3.1.9 + etcd 3.7.5 + Peers"]
```

- **Ukuran Codebase:** `298` file `.go` (`123` `*_test.go`, `71` direktori paket), `88` `src/*.{ts,tsx}` (`54` `src/components/*.tsx`), `server.ts` (`2,492` baris, dev harness saja), `src/App.tsx` (`1,272` baris), `docs/openapi.yaml` (`170` path / `196` operasi), `8` file migrasi SQL (`0001`-`0004` + `.down.sql`).

---

## Matriks Instalasi (4 Mode)

Langkah copy-paste lengkap tersedia di [`docs/DEPLOYMENT_GUIDE.md`](docs/DEPLOYMENT_GUIDE.md):

| Mode | Media Awal | Perintah / Profil Boot |
| --- | --- | --- |
| **Standalone lewat ISO** | Boot `sparkve-debian-{trixie,forky}-*-amd64.iso` / `.img` | Pilih `Install SparkVE - Standalone Mode` |
| **Standalone lewat Debian 13/14 Baru** | `.deb` atau skrip installer | `sudo dpkg -i sparkve-hypervisor_*.deb` atau `install-sparkve-debian13.sh --mode=standalone` |
| **Cluster 3-Node lewat ISO** | Boot 3 node dari ISO/IMG | Pilih `Install SparkVE - Cluster Node Mode (3+ Nodes)`, lanjut bootstrap Corosync/`etcd`/Ceph/PG |
| **Cluster 3-Node lewat Debian 13/14 Baru** | Debian 13/14 baru di 3 node | `install-sparkve-debian13.sh --mode=cluster`, terapkan PG `0001`-`0004`, atur `SPARKVE_CLUSTER_PEERS` |

**Login Default Instalasi Baru:** `admin@sparkve.local` / `sparkve-admin` (segera ganti setelah login pertama; override lewat `SPARKVE_ADMIN_PASSWORD` atau isi `SPARKVE_DEV_DEFAULT_LOGIN=0` untuk membuka Setup Awal Satu Kali).

---

## Unduhan & Katalog Artefak

- **Rilis Control Plane:** [`v0.15.1` di GitHub Releases](https://github.com/alsyundawy/SparkVE-HyperVisor/releases)
- **ISO Hybrid & Kernel Kustom Terbaru (`22` aset):** [`v0.14.3-iso`](https://github.com/alsyundawy/SparkVE-HyperVisor/releases/tag/v0.14.3-iso) (Debian 13 `trixie` & Debian 14 `forky` `.iso`, `.iso.tar.xz`, `.img`, `.img.xz`, `7.3.11-sparkve-alsyundawy`, OpenZFS `2.4.5`, `SHA256SUMS.txt` + bundle Cosign)

Verifikasi sebelum instalasi:

```bash
sha256sum -c SHA256SUMS.txt
./deploy/packaging/verify-release.sh <ARTIFACT_DIR>
```

---

## Setup Developer, Offload VM & Verifikasi CI

Seluruh build, test, linter, dan tangkapan layar Playwright dijalankan di VM build Debian 13/14 (`.env.vm` + `vm-exec.sh`) serta GitHub Actions ter-pin SHA (`ci.yml`, `mega-linter.yml`, `codeql.yml`, `build-kernel.yml`, `build-iso.yml`, `publish-iso-release.yml`).

```bash
/usr/local/bin/bash ~/.gemini/config/scripts/vm-exec.sh lint --all
/usr/local/bin/bash ~/.gemini/config/scripts/vm-exec.sh run -- 'bun install --frozen-lockfile && bun audit && npm test && npm run build'
/usr/local/bin/bash ~/.gemini/config/scripts/vm-exec.sh run -- 'cd backend-go && gofmt -l . && go vet ./... && go test -race -count=1 ./... && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o sparkved ./cmd/sparkved'
```

---

## Sorotan Changelog

- **Perbaikan Audit `v0.15.1`:** Logo transparan tema gelap/terang (`sparkve-logo-dark.png`, `sparkve-emblem-dark.png`), **CAPTCHA PNG 6 karakter Go Bold miring posisi acak**, rute baca Ceph & SMART lewat `sparkved-helper` (memisahkan `internal/smartclient` agar `sparkved-helper` tidak mengimpor `internal/helperclient`), mutex per-probe cluster (`corosyncMu`/`etcdMu`/`cephMu`), validasi backup/uid0/bind-prefix helper, perbaikan `build-deb.sh` / `install-sparkve-debian13.sh` / `playbook.yml` / preseed / menu BIOS `isolinux`, penyertaan `migrations/*.sql` dalam `.deb`, penyelarasan profil Windows `A`-`L` Go & TypeScript, pelengkapan OpenAPI `3.1.0` ke `170` path / `196` operasi, dan panduan `docs/DEPLOYMENT_GUIDE.md` 4 mode.
- **`v0.15.0`:** CAPTCHA disjoin 6 karakter dengan kunci `10x/15m`, redesain login & footer tanpa scroll, drawer `42` snippet `@xterm/xterm 6.0.0`, tab Serial/VNC/SPICE & `.vv`, `setup-official-repos.sh`, dan audit ISO `server-slim`.
- Riwayat lengkap: [`CHANGELOG.md`](CHANGELOG.md).

---

## Tanya Jawab (FAQ)

- **Apakah `v0.15.1` sudah siap produksi GA enterprise?** Belum. Gunakan untuk lab dan evaluasi internal hingga gate hardware eksternal, upgrade Ceph bertahap, serta endpoint `503` selesai (`PRR_SCORECARD_v0.15.1.md`).
- **Apakah mode standalone butuh Corosync, `etcd`, atau Ceph?** Tidak. Cukup set `SPARKVE_MODE=standalone` dan kosongkan `SPARKVE_CLUSTER_PEERS`, `SPARKVE_CLUSTER_TOKEN`, serta `SPARKVE_ETCD_ENDPOINTS`.
- **Mengapa `sparkved` berhenti saat `SPARKVE_DATABASE_URL` diisi?** Terapkan `0001_initial_schema.sql` sampai `0004_enterprise_iam_and_tasks.sql` dari `/usr/share/sparkve-hypervisor/migrations/` terlebih dulu; `sparkved` memverifikasi versi skema dan tidak mengubah database produksi secara otomatis.
- **Menemui error PTY `code 1006`, Podman `cannot clone`, Vagrant `Errno::EROFS`, atau Ceph `503`?** Ikuti panduan cepat di [`docs/TROUBLESHOOTING.md`](docs/TROUBLESHOOTING.md).
- **Mengapa ukuran ISO melebihi `1 GiB`?** Base Debian `netinst` upstream sendiri sudah `758 MiB` (`trixie`) / `940 MiB` (`forky`) dalam kondisi terkompresi XZ; rincian lengkap ada di Bagian 7 [`docs/DEPLOYMENT_GUIDE.md`](docs/DEPLOYMENT_GUIDE.md).

---

## Maintainer & Kontak

**Harry Dertin Sutisna Alsyundawy (`@alsyundawy`)**
ALSYUNDAWY IT SOLUTION · [https://alsyundawy.com](https://alsyundawy.com) · [GitHub](https://github.com/alsyundawy) · [WhatsApp](https://wa.me/alsyundawy)

---

## Lisensi

Saat ini belum ada file `LICENSE` di root repositori. Hingga pemilik repositori menambahkan file lisensi resmi, hak cipta default berlaku untuk kode asli, sedangkan komponen upstream (kernel Linux GPL-2.0, OpenZFS CDDL, Go/React/Tailwind MIT/BSD/Apache-2.0) mengikuti lisensi masing-masing.
