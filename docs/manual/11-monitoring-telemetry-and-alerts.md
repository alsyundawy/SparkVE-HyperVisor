# 11 — Monitoring, Deep Kernel Telemetry, Prometheus & Alerting

## 1. Fungsi & Kapan Dipakai

Bab ini digunakan untuk observasi real-time CPU/memori/jaringan/disk host, **Deep Kernel Telemetry** (per-core CPU, `meminfo`, `vmstat`, Linux PSI), scrape **Prometheus** (`/api/metrics`), penyimpanan rollup PostgreSQL berpartisi (`5m`, `1h`, `1d`), serta aturan alerting di Prometheus/Alertmanager maupun tabel alert native.

## 2. Prasyarat & RBAC

- Akses baca ke `/proc/{stat,meminfo,vmstat,pressure/*,diskstats}` dan `/proc/spl/kstat/zfs/arcstats` (sudah diizinkan profil AppArmor `sparkved`).
- Untuk scrape Prometheus, terbitkan API token dengan scope **`metrics:scrape`** (`api_tokens.scopes` di migrasi `0004`).
- Untuk retensi historis rollup di PostgreSQL, jalankan migrasi `0004` (`metric_rollups_5m`, `metric_rollups_1h`, `metric_rollups_1d`, `metric_annotations`, `notification_channels`, `alert_rules`, `alert_events`).
- RBAC: `cluster:read` (atau token scope `metrics:scrape` khusus `GET /api/metrics`).

## 3. Langkah GUI (UI Aktual)

1. Buka **MAIN MENU → Monitoring** (`#reports`).
2. Amati panel berikut (seluruhnya berbasis sampel aktual `/proc` tanpa interpolasi sintetis):
   - **Host CPU & Memory %** dan **Network Throughput (Mbps)** (dengan downsampling LTTB)
   - **Deep Kernel Telemetry (Per-Core, Meminfo, vmstat & Linux PSI)** (`GET /api/telemetry/deep`)
   - **Heatmap CPU (`log1p` perceptual intensity)**, **Storage IOPS & Block Latency**, dan **Prometheus & CPU Ready Time**
3. Pastikan panel `SLA Reliability & Error Budget` memisahkan pengukuran live dari simulasi What-If (data kosong tampil sebagai `Insufficient Data`).

## 4. Langkah CLI (`sparkve-cli`) & HTTP API

```bash
sparkve-cli smart

# Scrape metrik Prometheus dengan token berscope metrics:scrape
curl -fsS -H "Authorization: Bearer ${SPARKVE_METRICS_TOKEN}" \
  "https://<SERVER_NAME>/api/metrics" | head -n 40
```

| Method & Endpoint | Permission / Scope | Fungsi |
| --- | --- | --- |
| `GET /api/telemetry`, `GET /api/telemetry/history` | `cluster:read` | Ring buffer TSDB live & riwayat |
| `GET /api/telemetry/deep` | `cluster:read` | Per-core, `meminfo`, `vmstat`, Linux PSI |
| `GET /api/metrics` | `metrics:scrape` / `cluster:read` | Exposition format Prometheus |
| `GET /api/observability/http-latency` | `cluster:read` | Histogram latensi HTTP control plane |
| `GET /api/host/hardware`, `GET /api/host/smart` | `cluster:read` | Inventaris sysfs & SMART/NVMe disk |
| `GET /api/events` | `cluster:read` | Stream SSE event real-time |

## 5. Dampak Host / Cluster / DB

- Rollup `metric_rollups_{5m,1h,1d}` dipartisi bulanan UTC dengan indeks BRIN (`idx_metric_rollups_*_bucket_brin`) dan mendukung `scope` `node`, `vm`, `ct`, `storage`, serta `ops:<domain>`. `EnsureMonthlyPartitions` (`internal/db/failover.go`) memastikan partisi bulan berjalan + 2 bulan ke depan tersedia.
- Aturan alert Prometheus bawaan di `deploy/observability/sparkve-alerts.yml` mencakup:
  - `SparkVECorosyncQuorumLost` (`quorate == 0` selama `30s`, `critical`)
  - `SparkVEHighMemoryUsage` (`> 88%`, `5m`), `SparkVEHighCPUUsage` (`> 85%`, `10m`)
  - `SparkVECephDegraded`, `SparkVEEtcdMemberDown`
  - `SparkVEHighDiskLatency` (`> 50 ms`), `SparkVEPSIMemoryStall` (`full > 0.10`), `SparkVEPSIIOStall` (`full > 0.15`)
  - `SparkVEOOMKillDetected`, `SparkVESmartHealthDegraded`, `SparkVENvmeWearHigh` (`>= 85%`), `SparkVESystemdUnitFailed`
- Dasbor siap pakai tersedia di `deploy/observability/grafana-dashboard.json` dan konfigurasi scrape di `deploy/observability/prometheus.yml`.

## 6. Troubleshooting & Rollback

- **HTTP `403` saat Prometheus scrape `/api/metrics`**: periksa apakah token memiliki scope `metrics:scrape` dan belum kedaluwarsa/dicabut.
- **Metrik `sparkve_smart_healthy` tidak muncul**: pastikan `smartmontools` terpasang dan `sparkved-helper` berjalan (`smart.probe`).
- **Tekanan memori tinggi pada host (`SparkVEPSIMemoryStall`)**: periksa `zfs_arc_max`, status KSM (`/sys/kernel/mm/ksm`), dan rekomendasi DRS/rightsizing sebelum menaikkan limit `MemoryMax` daemon.
