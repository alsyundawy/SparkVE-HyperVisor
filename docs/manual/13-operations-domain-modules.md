# 13 — 9 Modul Domain OPERATIONS (`opsanalytics/*`)

## 1. Fungsi & Kapan Dipakai

SparkVE menyediakan kontrak telemetri dan analitik terpadu (`internal/opsanalytics`, `schemaVersion: "1.0.0"`) untuk **9 domain OPERATIONS** dengan *singleflight coalescing* dan proteksi anti-loop cluster (`?local=1`). Setiap domain menampilkan data nyata tanpa fallback sintetis menggunakan 4 status ketersediaan: `available` (`Live`), `degraded` (`Degraded`), `unavailable` (`Runtime Unavailable (Optional)`), dan `standalone_na` (`Standalone N/A`).

| Domain ID | Paket Go | Menu UI | Fan-Out Cluster | Cakupan Utama |
| --- | --- | --- | --- | --- |
| `cluster` | `cluster` | Cluster (`#cluster`) | Ya | Keanggotaan, quorum, kapasitas agregat |
| `cluster-ops` | `clusterops` | Cluster Ops (`#cluster-ops`) | Ya | HA admission, fencing readiness, DRS, upgrade, drift |
| `docker` | `docker` | Docker Orchestrator (`#docker`) | Ya | Engine / Swarm runtime |
| `podman` | `podman` | Podman Orchestrator (`#podman`) | Ya | Runtime container rootful/rootless |
| `vagrant` | `vagrant` | Vagrant Orchestrator (`#vagrant`) | Ya | Lingkungan VM Vagrant terkelola |
| `kubernetes` | `kubernetes` | Kubernetes (`#kubernetes`) | Ya | Node & workload Kubernetes / k3s |
| `migration` | `migration` | Migration (`#migration`) | Ya | Throughput, downtime, preflight migrasi |
| `vmware` | `vmware` | VMware (`#vmware`) | Tidak | Integrasi vSphere / `govc` / `virt-v2v` |
| `proxmox` | `proxmox` | Proxmox (`#proxmox`) | Tidak | Integrasi Proxmox VE / impor VMA |

## 2. Prasyarat & RBAC

- Binary runtime opsional sesuai domain (`docker`, `podman`, `vagrant`, `kubectl`) terpasang bila domain tersebut diaktifkan; bila tidak terpasang, API jujur mengembalikan `unavailable`.
- RBAC: baca ringkasan, telemetri, analitik, runtime & inspeksi command `cluster:read`; CRUD / aksi orkestrator dan konektor provider `cluster:manage`.

## 3. Langkah GUI (UI Aktual)

1. Pilih salah satu dari 9 menu di grup **OPERATIONS** sidebar.
2. Pada setiap modul, gunakan dua tab standar (`DomainOpsTabs.tsx`):
   - **Telemetry Tab**: area chart metrik live (`DomainSeriesAreaChart`), badge status ketersediaan, dan ringkasan node.
   - **Analytics Tab**: bar chart severitas temuan (`DomainSeverityBarChart`), daftar `findings` (`info` / `warning` / `critical`), serta rekomendasi deterministik.

## 4. Langkah CLI (`sparkve-cli`) & HTTP API

```bash
sparkve-cli orch-runtime docker
sparkve-cli orch-runtime podman
sparkve-cli orch-runtime vagrant
sparkve-cli orch-runtime kubernetes

# Kueri langsung domain lokal tanpa memicu fan-out rekursif antar peer
curl -fsS -H "Authorization: Bearer ${SPARKVE_TOKEN}" \
  "https://<SERVER_NAME>/api/ops/summary?local=1"
curl -fsS -H "Authorization: Bearer ${SPARKVE_TOKEN}" \
  "https://<SERVER_NAME>/api/ops/cluster-ops/analytics?window=1h&local=1"
```

| Method & Endpoint | Permission | Fungsi |
| --- | --- | --- |
| `GET /api/ops/summary` | `cluster:read` | Ringkasan lintas 9 domain |
| `GET /api/ops/{domain}/telemetry` | `cluster:read` | Snapshot telemetri ter-normalisasi (`?local=1`) |
| `GET /api/ops/{domain}/analytics` | `cluster:read` | Laporan temuan & rekomendasi (`?local=1`) |
| `GET /api/orchestrators/{kind}`, `GET .../runtime`, `POST .../inspect-command` | `cluster:read` | Inventaris, runtime probe, & validasi argv |
| `POST/DELETE /api/orchestrators/{kind}[/{id}]`, `POST .../action` | `cluster:manage` | Manajemen objek orkestrator |
| `GET/POST/PUT/DELETE/POST test /api/integrations/{provider}` | `cluster:read` / `cluster:manage` | Konektor eksternal (`vmware`, `proxmox`) |

## 5. Dampak Host / Cluster / DB

- `Registry.Collect` memakai `singleflight.Group` dengan timeout `15s` di luar mutex sehingga permintaan paralel tidak membebani daemon atau CLI runtime host.
- Parameter `?local=1` mencegah loop fan-out peer-to-peer pada polling multi-node.
- Sampel null diserialisasi sebagai `null` (`Value *float64`), bukan nol sintetis. Rollup PostgreSQL `0004` mendukung penyimpanan historis dengan `scope='ops:<domain>'`.
- Pada `SPARKVE_MODE=standalone`, domain `cluster` dan `cluster-ops` mengembalikan `AvailabilityStandaloneNA` (`standalone_na`).

## 6. Troubleshooting & Rollback

- **Badge `Runtime Unavailable (Optional)`**: runtime host belum terpasang atau tidak dapat diakses `sparkved-helper` (`orch.probe`); tidak berdampak pada VM KVM inti.
- **Podman `cannot clone: Permission denied`**: aktifkan `sudo systemctl enable --now podman.socket` agar `sparkved-helper` membaca `/run/podman/podman.sock` (`/info` & `/containers/json?all=1`) tanpa melemahkan sandbox `sparkved`.
- **Vagrant `Errno::EROFS` pada `/usr/share/vagrant-plugins/plugins.json*`**: pastikan `VAGRANT_HOME=/var/lib/sparkve/vagrant` terpasang di `/etc/sparkve/sparkved-helper.env` (`0600 root:root`) dan `orchestrator_probe.go` merutekan probe `vagrant` lewat `sparkved-helper` (`04ba578`+).
- **Badge `Standalone N/A` pada `cluster`/`cluster-ops`**: normal pada single-node; ikuti Bab 04 bila hendak promosi ke cluster.
- **Integrasi VMware/Proxmox gagal test koneksi**: periksa URL endpoint, sertifikat TLS CA, dan pastikan secret disimpan di env/vault (bukan hardcoded di database).
- **Rujukan lengkap semua error live**: lihat [`docs/TROUBLESHOOTING.md`](../TROUBLESHOOTING.md).
