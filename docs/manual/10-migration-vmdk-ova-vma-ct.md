# 10 — Migrasi: VMware VMDK/OVA, Proxmox VMA, CT Archive & Live Migration

## 1. Fungsi & Kapan Dipakai

Bab ini menangani migrasi workload masuk dari **VMware vSphere/ESXi (`VMDK`/`OVA`)**, **Proxmox VE (`VMA` & arsip CT)**, serta perpindahan VM antar node SparkVE (preflight, pratinjau perintah, dan `VIR_MIGRATE_TLS`). Seluruh inspeksi arsip dijalankan secara ketat sebelum konversi agar mencegah path traversal, XML bomb, atau penggunaan langsung format VMDK di produksi.

## 2. Prasyarat & RBAC

- Paket `virt-v2v`, `qemu-utils` (`qemu-img`), `zstd`, dan akses TLS libvirtd antar node (`VIR_MIGRATE_TLS` dengan ECDSA P-256 mTLS).
- Variabel `SPARKVE_VMA_BACKUP_DIR` mengarah ke direktori lokal terbatas yang menyimpan arsip VMA.
- Validasi MTU end-to-end dan izin ICMP PMTUD sebelum live migration (`G.4 #7`).
- RBAC: inspeksi VMA/rencana `cluster:read`; inspeksi VMDK/OVA/CT `storage:manage`; impor VMA `vm:create`; kelola rencana/preflight/eksekusi migrasi `vm:migrate`.

## 3. Langkah GUI (UI Aktual)

1. Buka **MAIN MENU → Images** (`#images`) untuk menjalankan **VMDK / OVA / CT Archive Inspector**.
2. Buka **OPERATIONS → Migration** (`#migration`) untuk membuat, memantau, atau menghapus rencana migrasi, sekaligus melihat tab Telemetri & Analitik domain `migration`.
3. Buka **OPERATIONS → VMware** (`#vmware`) dan **OPERATIONS → Proxmox** (`#proxmox`) untuk manajemen konektor sumber, pemindaian VMA, serta telemetri/analitik integrasi masing-masing provider.

## 4. Langkah CLI (`sparkve-cli`) & HTTP API

```bash
# Contoh validasi preflight migrasi melalui HTTP API
curl -fsS -X POST "https://<SERVER_NAME>/api/cluster/migrate/preflight" \
  -H "Authorization: Bearer ${SPARKVE_TOKEN}" \
  -H "Content-Type: application/json" \
  -d '{"vmId":"<VM_ID>","sourceNode":"<NODE1>","targetNode":"<NODE2>"}'
```

| Method & Endpoint | Permission | Fungsi |
| --- | --- | --- |
| `POST /api/images/inspect-vmdk`, `/inspect-ova`, `/inspect-ct` | `storage:manage` | Validasi header VMDK, XML/tar OVA, & CT `subuid`/`subgid` |
| `POST /api/integrations/proxmox/vma/scan`, `/vma/inspect` | `cluster:read` | Scan & inspeksi header arsip VMA |
| `POST /api/integrations/proxmox/vma/import` | `vm:create` | Impor definisi VM dari arsip VMA |
| `GET/POST/DELETE /api/migrations[/{id}]` | `cluster:read` / `vm:migrate` | Manajemen rencana migrasi |
| `POST /api/cluster/migrate/preflight`, `/command-preview` | `vm:migrate` | Cek kesiapan & pratinjau perintah migrasi |
| `POST /api/instances/{id}/migrate`, `/migrate-rbd` | `vm:migrate` | Saat ini mengembalikan HTTP `503` (fail-closed hingga eksekutor live aktif) |

## 5. Dampak Host / Cluster / DB

- `internal/vmimport/ova_validate.go` menerapkan kebijakan produksi VMDK (`ValidateVMDKProductionUse`), validasi OVF XML aman (`ValidateOVFXML`), validasi arsip OVA (`ValidateOVAArchive`), dan validasi `subuid`/`subgid` CT.
- `sparkved-helper` menolak path `/tmp` pada metode `virtv2v.run` dan `vma.extract` karena batas `PrivateTmp=true` pada daemon — selalu gunakan direktori staging persisten (mis. `/var/lib/sparkve/staging`). Pada `v0.14.3`, **`vma.extract`** berjalan langsung secara **pure-Go** (`internal/vma.InspectArchive` dengan confinement `os.OpenRoot`, menolak symlink/file non-reguler), dan **`virtv2v.run`** mengeksekusi `/usr/bin/virt-v2v` dengan allowlist skema URI (`vpx`, `esx`, `ssh`, `qemu+ssh`, `libvirt`), mode inspeksi `dryRun: true` (`--print-source`), serta konversi live `-o local -os <outStorage>` ber-gate `SPARKVE_HELPER_ENABLE_APPLY=1` di bawah AppArmor `enforce`.
- Riwayat rencana disimpan di tabel `migration_plans` (dengan indeks `idx_migration_plans_created_at`).
- Pada host cluster, pastikan `VIR_MIGRATE_TLS` aktif dan verifikasi konektivitas tanpa cleartext TCP libvirtd.

## 6. Troubleshooting & Rollback

- **Impor ditolak karena path `/tmp`**: pindahkan arsip sumber ke `/var/lib/sparkve/staging` dan pastikan izin baca sesuai.
- **OVA/VMDK ditolak inspektor**: konversi VMDK ke `qcow2` atau `raw`/`rbd` menggunakan `qemu-img convert` di host staging sebelum produksi; jangan mount VMDK mentah untuk VM produksi.
- **Endpoint `/migrate` mengembalikan HTTP `503`**: gunakan alur cold-migrate atau `virsh migrate --live --tls` teraudit selama eksekutor API live belum diaktifkan; jika migrasi gagal di tengah, VM tetap berada di node sumber (rollback otomatis libvirt).
