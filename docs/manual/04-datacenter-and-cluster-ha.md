# 04 — Datacenter, Cluster, Quorum, HA & Fencing (`G.6`)

## 1. Fungsi & Kapan Dipakai

Bab ini digunakan saat mempromosikan node `standalone` ke cluster produksi — baik topologi **2-node + external arbiter (`corosync-qnetd` + non-PG 3rd `etcd` voter)** maupun **3+ node** — serta saat memverifikasi quorum, PostgreSQL HA (Patroni v4.0), VIP (Keepalived), dan fencing fisik/Redfish.

> **Aturan anti-split-brain**: Host witness/arbiter eksternal **tidak boleh** dijalankan sebagai VM di dalam Node 1 atau Node 2, dan tidak boleh menjalankan PostgreSQL atau Patroni.

## 2. Prasyarat & RBAC

- `SPARKVE_MODE=cluster` dan interface khusus interconnect privat (mis. subnet `/28` seperti `10.200.0.96/28`, bukan `/29` agar alamat `.103` tidak menjadi broadcast).
- Sinkronisasi waktu UTC (`chrony` dengan `makestep 1 3` dari `deploy/chrony/chrony.conf.tmpl`), `/etc/hosts` statis, dan `libvirt-guests.service` **dinonaktifkan** (`systemctl disable --now libvirt-guests`) agar guest HA tidak autostart ganda (`G.6 #1`).
- Invarian port & protokol firewall:

| Layanan | Protokol / Port | Fungsi |
| --- | --- | --- |
| `corosync` (`knet`) | `UDP 5404–5405` | Ring cluster terenkripsi |
| `corosync-qnetd` | `TCP 5403` | QDevice `model: net`, `algorithm: ffsplit`, NSS TLS (`tls: required`) |
| `etcd` v3.7 mTLS | `TCP 2379–2380` | Client & Raft peer (3 voting member ganjil) |
| Patroni REST | `TCP 8008` | `failsafe_mode: true` lintas anggota Patroni |
| Keepalived VRRP | IP proto `112` | VIP aktif-pasif unicast (`nopreempt`) |

- RBAC: baca `cluster:read`; maintenance/enroll/revoke/fence `cluster:manage`.

## 3. Langkah GUI (UI Aktual)

1. Buka **OPERATIONS → Cluster** (`#cluster`) untuk memeriksa **Discovered Hosts**, status Corosync/etcd, **Advisory DRS**, dan **HA N+1 Admission**.
2. Buka **OPERATIONS → Cluster Ops** (`#cluster-ops`) untuk **Node Maintenance Controls**, **Desired vs Observed Drift**, dan **Cluster & Hypervisor Readiness Checklist**.
3. Pastikan state HA mengikuti 7 state kanonik `ha_policies`: `Healthy`, `Suspected`, `FencingPending`, `FencingConfirmed`, `Recovering`, `Recovered`, `Failed`.

## 4. Langkah CLI (`sparkve-cli`) & HTTP API

```bash
# Rencana dry-run promosi Standalone -> Cluster (wajib sebelum eksekusi manual)
sparkve-cli cluster promote --mode=2node-arbiter --cluster-name=sparkve-prod \
  --node-name=<NODE1_NAME> --node-ip=<NODE1_IP> --arbiter-ip=<WITNESS_IP> --interface=<PRIVATE_IFACE>

sparkve-cli overview
sparkve-cli nodes
sparkve-cli reconcile

# Verifikasi runtime host cluster
corosync-quorumtool -s
etcdctl --endpoints=<ETCD_ENDPOINTS> --cacert=<CA> --cert=<CERT> --key=<KEY> member list -w table
patronictl -c /etc/patroni/patroni.yml list
```

| Method & Endpoint | Permission | Fungsi |
| --- | --- | --- |
| `GET /api/cluster/overview`, `GET /api/cluster/reconcile` | `cluster:read` | Ringkasan node & deteksi drift desired vs observed |
| `GET /api/cluster/ha/admission`, `GET /api/cluster/drs/recommendations` | `cluster:read` | Kapasitas HA N+1 & rekomendasi DRS |
| `POST /api/cluster/quorum/evaluate` | `cluster:read` | Evaluasi konfigurasi quorum |
| `GET/POST /api/nodes/{id}/maintenance` | `cluster:read` / `cluster:manage` | Status & toggle mode maintenance |
| `PUT/DELETE /api/cluster/desired-state/{id}` | `cluster:manage` | Mutasi state VM deklaratif (`desired_vms`) |
| `POST /api/cluster/enroll`, `POST /api/cluster/ca/revoke` | `cluster:manage` | Enroll node mTLS & cabut serial CA |
| `POST /api/cluster/fence/plan`, `/api/cluster/fence/redfish-reset` | `cluster:manage` | Rencana fencing & reset Redfish BMC |

## 5. Dampak Host / Cluster / DB

- **Watchdog eksklusif (`G.6 #8`)**: Linux hanya mengizinkan satu pemilik `/dev/watchdog` (`EBUSY` bila ganda). Set `RuntimeWatchdogSec=0` pada systemd dan nonaktifkan `watchdog.service` agar **Patroni** memegang penuh `/dev/watchdog` (`chown postgres:postgres`, mode `0600`). Catatan: `sparkved.service WatchdogSec=30s` memakai `sd_notify`, bukan `/dev/watchdog`.
- **Invarian timeout Patroni (`G.6 #8`)**: `loop_wait + 2 * retry_timeout <= ttl` (template `deploy/patroni/patroni.yml.tmpl`: `8 + 2 * 8 = 24 <= 30`, `safety_margin: 5`, `failsafe_mode: true`, `archive_mode: "on"` untuk PITR).
- **Invarian Corosync 2-node (`G.6 #9`)**: wajib `two_node: 0` (atau hapus) saat `quorum.device` aktif; sertifikat QDevice wajib memakai **NSS DB** (`corosync-qnetd-certutil` / `corosync-qdevice-net-certutil`), bukan file PEM mentah.

## 6. Troubleshooting & Rollback

- **Corosync gagal start setelah tambah QDevice**: periksa `two_node: 1` (kombinasi fatal yang juga ditolak `fence.ValidateCorosyncQuorumConfig`). Ubah ke `two_node: 0`, muat ulang `corosync-cfgtool -R`, lalu cek flag `Quorate Qdevice` (`A`, `V`).
- **Patroni gagal membuka `/dev/watchdog` (`EBUSY`)**: matikan `watchdog.service`, verifikasi `RuntimeWatchdogSec=0`, lalu restart `patroni`.
- **Rollback promosi**: aktifkan kembali `SPARKVE_MODE=standalone` di `/etc/sparkve/sparkved.env`, hentikan QDevice/Patroni hanya setelah backup `pg_dump` dan isolasi workload dari node lain agar tidak terjadi split-brain.
