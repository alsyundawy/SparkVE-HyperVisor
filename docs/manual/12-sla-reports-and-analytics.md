# 12 — Laporan SLA Dual-Plane v2, Kapasitas & Analitik

## 1. Fungsi & Kapan Dipakai

Bab ini digunakan tim SRE, arsitek kapasitas, dan manajemen operasional untuk melacak kepatuhan **Dual-Plane SLA v2** (`control` vs `data` plane), menerbitkan laporan **`sla_reports` append-only** bersidik jari SHA-256, mengevaluasi penempatan workload **TOPSIS CRS**, memperkirakan runway kapasitas, mengklasifikasikan rightsizing, dan menghasilkan ringkasan showback biaya.

## 2. Prasyarat & RBAC

- Migrasi PostgreSQL `0004` terpasang (`sla_targets`, `maintenance_windows`, `sla_incidents`, `sla_reports`).
- Untuk data live akurat, pastikan `sla_targets` dan insiden (`sla_incidents`) dicatat; apabila data probe/insiden tidak tersedia, UI dan API melaporkan `Insufficient Data` (bukan `100%` sintetis).
- RBAC: baca SLA live, daftar laporan, simulasi summary & SLO `cluster:read`; terbitkan snapshot laporan immutable `cluster:manage`.

## 3. Langkah GUI (UI Aktual)

1. Buka **MAIN MENU → Monitoring** (`#reports`) → bagian **SLA Reliability & Error Budget**.
2. Pisahkan pembacaan **Live SLA v2** (`GET /api/observability/sla/live`) dari kalkulator **What-If** (`POST /api/observability/sla/summary`).
3. Terbitkan atau tinjau snapshot laporan periode (`monthly`, `quarterly`, `custom`) yang menampilkan `doc_id` unik dan `fingerprint_sha256`.
4. Cek rekomendasi penempatan dan kapasitas pada **OPERATIONS → Cluster** (`#cluster`, bagian **Advisory DRS** & **HA N+1 Admission**).

## 4. Langkah CLI & HTTP API

```bash
# Ambil status Dual-Plane SLA v2 live
curl -fsS -H "Authorization: Bearer ${SPARKVE_TOKEN}" \
  "https://<SERVER_NAME>/api/observability/sla/live"

# Terbitkan laporan SLA immutable (membutuhkan cluster:manage)
curl -fsS -X POST "https://<SERVER_NAME>/api/observability/sla/reports" \
  -H "Authorization: Bearer ${SPARKVE_TOKEN}" \
  -H "Content-Type: application/json" \
  -d '{"periodKind":"monthly","periodStart":"2026-12-01T00:00:00Z","periodEnd":"2027-01-01T00:00:00Z"}'
```

| Method & Endpoint | Permission | Fungsi |
| --- | --- | --- |
| `GET /api/observability/sla/live` | `cluster:read` | Kalkulasi SLA dual-plane live |
| `POST /api/observability/sla/summary` | `cluster:read` | Ringkasan / kalkulasi error budget What-If |
| `GET /api/observability/sla/reports` | `cluster:read` | Daftar snapshot laporan SLA |
| `POST /api/observability/sla/reports` | `cluster:manage` | Buat snapshot laporan SLA append-only |
| `POST /api/cluster/slo/calculate` | `cluster:read` | Kalkulator SLO & hasil uji drill |
| `POST /api/tenants/quota/check` | `cluster:read` | Validasi kuota tenant |

## 5. Dampak Host / Cluster / DB

- **Immutability & Anti-Retroaktif (`0004`)**:
  - `sla_reports` dilindungi trigger `trg_sla_reports_no_update`, `trg_sla_reports_no_delete`, dan `trg_sla_reports_no_truncate` (`sparkve_forbid_immutable_mutation`) serta `REVOKE UPDATE, DELETE, TRUNCATE` dari role `sparkve` / `sparkve_app`.
  - `maintenance_windows` dilindungi trigger `trg_maintenance_windows_no_retroactive` yang menolak window dengan `starts_at < NOW()` agar SLA tidak dapat dimanipulasi mundur.
- **Mesin analitik Go murni (`internal/analytics/`)**:
  - `crs.go`: ranking penempatan **TOPSIS** (`basic` / `static` / `dynamic`), batas memori default `90%`, `ImbalanceTracker` default threshold `30%` dan `3` ronde hold anti-flap.
  - `forecast.go` (`EstimateCapacityRunway`), `contention.go` (`ComputeContention`, `SimulateHAEvacuation`), `rightsizing.go` (`ClassifyRightsizing`), `rootcause.go` (`EvaluateRootCauseHints`), dan `showback.go` (`AggregateShowback`).
- **Statistik DB (`internal/db/stats.go`)**: `ScanActivitySummary`, `ScanCheckpointerStats`, `ScanTableBloatRows`, `ScanDatabaseSizeAndCache`, `ScanSlowQueryRows` dengan sanitasi query untuk memantau bloat dan cache hit ratio PostgreSQL.

## 6. Troubleshooting & Rollback

- **ERROR `retroactive maintenance_windows rejected`**: jadwalkan maintenance window di masa depan (`starts_at >= NOW()`); untuk insiden lampau, catat di `sla_incidents`.
- **ERROR `sla_reports is append-only`**: laporan tidak dapat diedit atau dihapus; bila periode salah, terbitkan `doc_id` koreksi baru dengan catatan referensi pada `snapshot_json`.
- **Nilai `Insufficient Data` pada SLA live**: periksa apakah tabel `sla_targets` memiliki target aktif untuk plane `control`/`data` dan apakah konektor PostgreSQL sehat (`sparkve-cli db-status`).
