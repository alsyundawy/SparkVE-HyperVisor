# 09 — Backup (`SPKVBKP2`), Restore, GFS Prune & Backup PostgreSQL

## 1. Fungsi & Kapan Dipakai

Bab ini mengatur jadwal backup VM/CT, enkripsi arsip streaming **`SPKVBKP2`** (kompatibel penuh untuk baca arsip legacy **`SPKVBKP1`**), simulasi retensi GFS (*Grandfather-Father-Son*), evaluasi kepatuhan RPO, serta backup PostgreSQL 17+ terenkripsi `age` lengkap dengan uji restore otomatis.

## 2. Prasyarat & RBAC

- Root backup yang diizinkan `sparkved-helper` dikonfigurasi via `SPARKVE_BACKUP_ROOTS` (default: `/var/lib/sparkve/backups:/mnt/backups`).
- Kunci enkripsi envelope berbeda dari `SPARKVE_STATE_HMAC_KEY` dan di-escrow off-host; backup PostgreSQL memakai `pg_dump`, `zstd`, `sha256sum`, dan opsional `age`.
- RBAC: lihat jadwal/arsip, simulasi prune, dan cek RPO `cluster:read`; buat/hapus jadwal & arsip serta eksekusi run/restore `backup:manage`.

## 3. Langkah GUI (UI Aktual)

1. Buka **MAIN MENU → Backups & DR** (`#backups`).
2. Gunakan tiga tab yang tersedia:
   - **Backup Jobs**: buat/hapus jadwal backup (`schedule_cron` / `calendar_event`, `compression`: `zstd`/`lz4`/`gzip`/`pigz`/`lzo`/`none`, `bwlimit_kbps`, `zstd_threads`, `fleecing_storage_id`, `protected_default`).
   - **Archives**: daftar arsip terverifikasi beserta checksum, flag `protected`, dan `format_version`.
   - **Prune Simulator**: uji parameter `keep-hourly`, `keep-daily`, `keep-weekly`, `keep-monthly`, dan `keep-yearly` secara dry-run sebelum penghapusan nyata.

## 4. Langkah CLI (`sparkve-cli`), Script PG & HTTP API

```bash
sparkve-cli backups

# Backup PostgreSQL 17+ -> zstd -> SHA-256 -> optional age encryption
sudo AGE_RECIPIENTS_FILE=/etc/sparkve/age-recipients.txt \
  /usr/local/sbin/sparkve-pg-backup.sh --backup

# Uji restore ke scratch DB (sparkve_restore_test) + verifikasi jumlah tabel & migrasi
sudo AGE_IDENTITY_FILE=/etc/sparkve/age-identity.txt \
  /usr/local/sbin/sparkve-pg-backup.sh --restore-test /var/backups/sparkve/postgres/<ARCHIVE>.dump.zst.age
```

| Method & Endpoint | Permission | Fungsi |
| --- | --- | --- |
| `GET /api/backups` | `cluster:read` | Daftar jadwal & arsip |
| `POST /api/backups`, `DELETE /api/backups/{id}` | `backup:manage` | Buat / hapus jadwal backup |
| `DELETE /api/backups/archives/{id}` | `backup:manage` | Hapus arsip backup |
| `POST /api/backups/prune/simulate` | `cluster:read` | Simulasi GFS prune tanpa menghapus data |
| `POST /api/backups/rpo/check` | `cluster:read` | Evaluasi kepatuhan RPO (`lastVerified` vs `targetRPO`) |
| `POST /api/backups/{id}/run`, `POST /api/backups/archives/{id}/restore` | `backup:manage` | Saat ini mengembalikan HTTP `503` (fail-closed hingga worker VM aktif) |

## 5. Dampak Host / Cluster / DB

- Format **`SPKVBKP2`** (`internal/backup/v2.go`): streaming chunked AES-256-GCM (default chunk `4 MiB`, rentang `4 KiB`–`64 MiB`, batas `MaxV2Chunks = 1 << 20`), kompresi `zstd` / `lz4` / `none`, nonce unik monotonik per chunk + AAD terikat urutan frame, trailer terautentikasi (`ChunkCount`, `PlainBytes`, `CompressedBytes`, `PlaintextSHA256`), menolak trailing byte maupun chunk hilang/duplikat. `OpenEnvelopeAny` membaca baik `SPKVBKP2` maupun `SPKVBKP1`.
- `sparkved-helper` (`backup.file_browse`) menggunakan `os.OpenRoot`, menolak path traversal `..`, symlink, dan root di luar allowlist (batas `500` entri).
- `sparkve-pg-backup.sh` membatasi `RESTORE_TEST_DB` hanya ke `sparkve_restore_test` atau pola `*_test` dan menghapus scratch DB secara otomatis setelah verifikasi. Untuk PITR `RPO < 5 menit`, aktifkan `archive_mode: "on"` dan `archive_timeout: 300` pada `patroni.yml.tmpl` (`G.4 #8`).

## 6. Troubleshooting & Rollback

- **HTTP `503` saat klik run/restore via API**: behavior fail-closed yang disengaja sampai executor backup VM live terpasang pada host; jangan mengasumsikan backup selesai jika status bukan `200`/`succeeded`.
- **Gagal dekripsi `SPKVBKP2` (`ErrChunkSequence` / `ErrCorruptArchive`)**: arsip terpotong, berubah, atau AAD/kunci salah — jangan pakai arsip tersebut untuk restore produksi; ulangi dari salinan off-host terverifikasi SHA-256.
- **Gagal `--restore-test`**: pastikan file `.sha256` berada di direktori yang sama dan `AGE_IDENTITY_FILE` sesuai penerima enkripsi.
