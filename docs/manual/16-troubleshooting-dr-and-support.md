# 16 — Troubleshooting, DR, `etcd-defrag.sh`, NUT Shutdown & Support Bundle

## 1. Fungsi & Kapan Dipakai

Bab ini menjadi rujukan cepat saat insiden produksi: pengumpulan bundle diagnostik ter-redaksi (`support-bundle`), defragmentasi `etcd` *follower-first* (`G.6 #7`), pemadaman terurut berbasis UPS NUT (`G.6 #2`), pemulihan bencana PostgreSQL/Patroni/outbox, serta verifikasi stabilitas (*soak test* & *smoke test*).

## 2. Prasyarat & RBAC

- Perintah `support-bundle` berjalan lokal tanpa memerlukan `SPARKVE_TOKEN` dan otomatis menulis arsip dengan permission `0600` secara atomik.
- `etcd-defrag.sh` memerlukan `etcdctl`, `jq`, `awk`, dan sertifikat mTLS `etcd`.
- `nut-shutdown.sh` memerlukan `upsmon.conf` yang memenuhi invarian waktu **`G.6 #2`**: `FINALDELAY > max(SHUTDOWN_TIMEOUT) + PG_stop_timeout + OS_buffer`.
- RBAC untuk API diagnostik/outbox: `cluster:read` (inspeksi), `cluster:manage` (dispatch outbox).

## 3. Langkah GUI (UI Aktual)

1. Buka **MAIN MENU → Terminal** (`#terminal`) untuk menjalankan diagnostik allowlist (`POST /api/terminal/run-diagnostic`) atau sesi PTY `SuperAdmin`.
2. Buka **OPERATIONS → Cluster Ops** (`#cluster-ops`) untuk melihat status unit gagal systemd, drift `desired_vms` vs state aktual, dan checklist kesiapan.
3. Pantau alert aktif di Grafana/Alertmanager (`deploy/observability/sparkve-alerts.yml`) sebelum memulai pemulihan.

## 4. Langkah CLI (`sparkve-cli`) & Script Operasional DR

```bash
# 1. Buat bundle diagnostik ter-redaksi (mode 0600, pure Go tar.gz)
sparkve-cli support-bundle --out /var/tmp/sparkve-support.tar.gz

# 2. Inspeksi outbox event & unit kesehatan cepat
sparkve-cli health
sparkve-cli outbox
sparkve-cli smart
sparkve-cli audit-verify

# 3. Defragmentasi etcd follower-first (default --dry-run; G.6 #7)
sudo /usr/local/sbin/etcd-defrag.sh --endpoints=<ETCD_ENDPOINTS> \
  --cacert=<CA> --cert=<CERT> --key=<KEY> --dry-run
sudo /usr/local/sbin/etcd-defrag.sh --endpoints=<ETCD_ENDPOINTS> \
  --cacert=<CA> --cert=<CERT> --key=<KEY> --apply

# 4. Validasi invarian waktu UPS NUT (default --dry-run; G.6 #2)
sudo /usr/local/sbin/nut-shutdown.sh --cluster-mode=cluster \
  --final-delay=600 --max-shutdown-timeout=300 --pg-stop-timeout=120 --os-buffer=60 --check-timing

# 5. Live VM smoke test (dijalankan di VM lab/staging, bukan workstation dev)
sudo ./deploy/tests/live-vm-smoke.sh
```

| Method & Endpoint | Permission | Fungsi |
| --- | --- | --- |
| `GET /api/system/outbox`, `POST /api/system/outbox/dispatch` | `cluster:read` / `cluster:manage` | Inspeksi & kirim ulang event outbox tertahan |
| `GET /api/terminal/status`, `POST /api/terminal/run-diagnostic` | `cluster:read` | Status terminal & diagnostik aman |

## 5. Dampak Host / Cluster / DB

- **Kebijakan redaksi `support-bundle` (`internal/support/bundle.go`)**: menyaring otomatis kunci privat PEM, password DSN PostgreSQL, header `Authorization` Bearer/Basic, token `svs_`/`svk_`/`svm_`, variabel `SPARKVE_*KEY*/*SECRET*/*TOKEN*/*PASS*`, field JSON/KV sensitif, serta **alamat IPv4 publik** (RFC 1918 dan loopback dipertahankan). Path member arsip dilindungi dari tar-slip.
- **`etcd-defrag.sh` (`G.6 #7`)**: mengurutkan defrag **follower → `move-leader` → former leader**. Jika `dbSize` melampaui ambang `1 GiB` (`--offline-threshold-bytes 1073741824`), script menolak defrag online agar tidak memblokir bbolt melewati TTL Patroni dan mencetak perintah offline `systemctl stop etcd && etcdutl defrag --data-dir /var/lib/etcd && systemctl start etcd`.
- **`nut-shutdown.sh` (`G.6 #2`)**: urutan wajib **guests → PostgreSQL/Patroni → `sync && systemctl poweroff --no-block`**. Pada mode `cluster`, `libvirt-guests` dilewati karena dinonaktifkan (`G.6 #1`) sehingga domain lokal dimatikan via `virsh shutdown`.
- **Verifikasi ketahanan**: paket `internal/chaos/soak.go` (`RunSoakCheck`) mengukur stabilitas iterasi, panic, error rate, dan delta heap selama uji ketahanan rilis.

## 6. Troubleshooting & Rollback

- **Tabel quick-triage**:

| Gejala | Cek Cepat | Langkah Pemulihan |
| --- | --- | --- |
| `SparkVECorosyncQuorumLost` | `corosync-quorumtool -s`, `corosync-qdevice-tool -s` | Pulihkan link interconnect / host arbiter eksternal; jangan paksa `expected_votes` tanpa isolasi node lain |
| `etcd` kuota penuh / lambat | `etcdctl endpoint status -w table` | Jalankan `etcd-defrag.sh` (atau offline `etcdutl defrag` bila `dbSize > 1 GiB`) |
| `sparkved` restart loop | `journalctl -u sparkved -n 100` | Cek `sparkved.env` (`0600`), PostgreSQL `db-status`, dan denial AppArmor |
| Event outbox menumpuk | `sparkve-cli outbox` | Perbaiki konektivitas target lalu panggil `POST /api/system/outbox/dispatch` |
| Recovery DR penuh | Backup `sparkve-pg-backup.sh` + escrow KEK | Pulihkan PG 17 (`--restore-test` lebih dulu), pulihkan `/etc/sparkve/` + CA + `SPARKVE_SECRETS_KEY`, lalu start `sparkved-helper` → `sparkved` |

- **Rujukan error live PTY `1006` / Podman / Vagrant / Docker / Ceph / CAPTCHA / AppArmor**: lihat [`docs/TROUBLESHOOTING.md`](../TROUBLESHOOTING.md).
- **Rollback insiden**: setiap tindakan DR wajib didahului pengambilan `support-bundle` dan pencatatan waktu/actor pada `sla_incidents` agar audit dan postmortem tetap lengkap.
