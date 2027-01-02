# 01 — Arsitektur & Mode Operasi (`standalone` vs `cluster`)

## 1. Fungsi & Kapan Dipakai

SparkVE-HyperVisor memisahkan control plane tanpa hak root (`sparkved`) dari eksekutor host berhak istimewa (`sparkved-helper`) melalui Unix domain socket bervalidasi peer credentials. Arsitektur ini menjaga attack surface UI/API tetap minimal sekaligus mendukung dua mode operasi eksplisit via `SPARKVE_MODE`:

- **`standalone` (default)**: Single-node Debian 13/14 untuk lab, edge, atau server tunggal; modul multi-node (`cluster`, `cluster-ops`) mengembalikan status `standalone_na`.
- **`cluster`**: Multi-node federasi 2-node + external arbiter atau 3+ node dengan Corosync `knet`, etcd v3.7 mTLS, dan Patroni v4.0 di atas PostgreSQL 17+.

| Komponen | Lokasi Binary / Unit | Akun & Batas | Tanggung Jawab |
| --- | --- | --- | --- |
| `sparkved` | `/usr/local/bin/sparkved`, `sparkved.service` | `sparkve:sparkve` (`kvm`, `libvirt`), `CapabilityBoundingSet=` kosong | REST API, SSE `/api/events`, WebSocket, RBAC, embedded React 19 UI |
| `sparkved-helper` | `/usr/local/bin/sparkved-helper`, `sparkved-helper.service` | `root:sparkve`, socket `/run/sparkve-helper/helper.sock` (`0750`) | `16` metode allowlist: `network.apply`, `firewall.apply`, `sdn.apply`, `lxc.exec`, `lxc.usernsexec`, `virtv2v.run`, `vma.extract`, `storage.mount`, `backup.file_browse`, `smart.probe`, `systemd.failed_units`, `ceph.stats`, `ceph.rbd`, `orch.probe`, `ksm.set`, `apt.apply` |
| `sparkve-cli` | `/usr/local/bin/sparkve-cli` | User operator | Klien HTTP stdlib-only, `support-bundle`, `cluster promote --dry-run` |

## 2. Prasyarat & RBAC

- Host Debian 13 (`trixie`) atau Debian 14 (`forky`, preview) `amd64` dengan virtualisasi CPU (`VT-x`/`AMD-V`) dan `/dev/kvm`.
- PostgreSQL 17+ dengan migrasi berurutan `0001` sampai `0004_enterprise_iam_and_tasks.sql` (termasuk `totp_enrollments`, `webauthn_credentials`, `idp_configs`, `desired_vms`, `tasks`, `metric_rollups_{5m,1h,1d}`, `sla_reports`, dan tabel paritas PVE).
- RBAC baca status: `cluster:read` (`Auditor` ke atas). Aksi mutasi host/cluster: `cluster:manage` (`ClusterAdmin`/`SuperAdmin`).

## 3. Langkah GUI (UI Aktual)

1. Buka konsol SparkVE melalui reverse proxy HTTPS Nginx menuju `#overview`.
2. Periksa badge status di header sidebar: **`KVM ONLINE`** menandakan akses hypervisor aktif; **`DEGRADED MODE`** menandakan eksekusi hypervisor tidak tersedia (endpoint mutasi mengembalikan HTTP `503`).
3. Buka **GOVERNANCE → System & Daemon** (`#settings`) untuk memeriksa hostname, kernel, CPU, daftar interface, inventaris sysfs, dan jumlah entitas PostgreSQL.
4. Gunakan **OPERATIONS → Cluster** (`#cluster`) untuk mengecek `SPARKVE_MODE`; pada node tunggal, tab analytics/telemetri multi-node menampilkan badge `Standalone N/A`.

## 4. Langkah CLI (`sparkve-cli`) & HTTP API

```bash
export SPARKVE_URL="https://<SERVER_NAME>"
export SPARKVE_TOKEN="<OPERATOR_TOKEN>"

sparkve-cli health
sparkve-cli capabilities
sparkve-cli db-status
sparkve-cli db-entities
sparkve-cli cluster promote --mode=2node-arbiter --cluster-name=sparkve-prod --node-ip=<NODE1_IP> --arbiter-ip=<WITNESS_IP>
```

| Method & Endpoint | Permission | Keterangan |
| --- | --- | --- |
| `GET /api/health` | Publik | Liveness/readiness daemon (dipakai Keepalived) |
| `GET /api/meta/capabilities` | `cluster:read` | Kemampuan runtime aktual host & subsistem |
| `GET /api/system/db-status` | `cluster:read` | Koneksi PostgreSQL dan status migrasi |
| `GET /api/system/db-entities` | `cluster:read` | Jumlah entitas tabel durable PostgreSQL |

## 5. Dampak Host / Cluster / DB

- `sparkved` berjalan dengan `NoNewPrivileges=true`, `PrivateTmp=true`, `ProtectSystem=strict`, `WatchdogSec=30s` (murni `sd_notify`), `MemoryMax=1G`, dan `OOMScoreAdjust=-900`.
- `sparkved-helper` hanya menerima metode allowlist tanpa shell:
  - **Aktif read-only / pure-Go**: `smart.probe`, `ceph.stats`, `ceph.rbd`, `systemd.failed_units`, `backup.file_browse`, `orch.probe`, `ksm.set`, dan **`vma.extract`** (parser pure-Go `internal/vma.InspectArchive` terbatas `os.OpenRoot`, menolak symlink dan `/tmp`).
  - **Dry-run & apply ber-gate `SPARKVE_HELPER_ENABLE_APPLY=1`**: `network.apply` (`ifreload -a -n` / `ifreload -a` dengan `systemd-run` dead-man rollback) dan `firewall.apply` (`nft -c -f` / `nft -f` dengan `backupPath` + `systemd-run` dead-man rollback).
  - **Eksekutor ber-gate `SPARKVE_HELPER_ENABLE_APPLY=1` (live `v0.15.1`)**: `sdn.apply`, `lxc.exec`, `lxc.usernsexec`, `virtv2v.run`, `storage.mount`, dan `apt.apply` telah diimplementasikan penuh tanpa shell (validasi ketat, `os.OpenRoot`, blocklist shell/interpreter, menolak saat gate nonaktif `APPLY_DISABLED` atau binary absen `BINARY_MISSING`) dan terverifikasi (`16` metode allowlist / `18` smoke check) di bawah AppArmor `enforce`.
- Mode `sparkve-cli cluster promote` **selalu dry-run** (`--dry-run=true`); flag `--dry-run=false` ditolak untuk mencegah mutasi host tanpa runbook operator.

## 6. Troubleshooting & Rollback

- **`DEGRADED MODE` / HTTP `503` pada aksi VM**: cek `systemctl status libvirtd sparkved sparkved-helper` dan keanggotaan grup `sparkve` pada `kvm` serta `libvirt`.
- **Helper mengembalikan `FORBIDDEN` atau gagal koneksi socket**: pastikan `/run/sparkve-helper` dimiliki `root:sparkve` (`0750`) dan `sparkved-helper.service` aktif lebih dulu sebelum `sparkved.service`.
- **Kembali ke mode `standalone` setelah uji coba cluster**: hentikan workload HA, set `SPARKVE_MODE=standalone` di `/etc/sparkve/sparkved.env` (`0600 root:root`), jalankan `systemctl restart sparkved`, lalu validasi dengan `sparkve-cli overview`.
