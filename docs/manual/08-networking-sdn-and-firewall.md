# 08 — Jaringan, SDN (`ifupdown2`/OVS/FRR), IPAM & Firewall (`nftables`)

## 1. Fungsi & Kapan Dipakai

Bab ini mengatur bridge Linux, VLAN tagging, overlay SDN (OVS/VXLAN/FRR), alokasi IPAM (`ip_pools`), aturan firewall host/VM (`nftables`), security groups / IP alias (`0004`), serta reverse proxy HTTPS Nginx untuk akses control plane.

## 2. Prasyarat & RBAC

- Paket host: `ifupdown2`, `bridge-utils`, `vlan`, `openvswitch-switch`, `frr`, dan `nftables`.
- Pastikan konsistensi **MTU 9000** end-to-end (switch → NIC → bridge/OVS, ditambah overhead `+50B` untuk VXLAN) serta **izinkan ICMPv4 type 3 code 4** (*fragmentation-needed*) dan **ICMPv6 packet-too-big** agar handshake TLS dan live migration tidak hang karena PMTUD (`G.4 #7`).
- Untuk jaringan cluster privat, gunakan subnet `/28` (mis. `10.200.0.96/28`, usable `.97`–`.110`), bukan `/29`.
- RBAC: baca `cluster:read`; mutasi jaringan, IPAM, SDN preview, dry-run, dan firewall `network:manage`.

## 3. Langkah GUI (UI Aktual)

1. Buka **MAIN MENU → Networks** (`#networks`) untuk membuat/mengubah bridge, VLAN, dan **IP Pools** (assign/release IP dan statistik utilisasi).
2. Buka **MAIN MENU → Topology** (`#topology`) untuk memverifikasi relasi visual host, bridge, VM, dan uplink.
3. Buka **MAIN MENU → Firewall** (`#firewall`) untuk mengelola aturan `nftables` dan meninjau konfigurasi yang dihasilkan (`GET /api/firewall/nftables-config`).

## 4. Langkah CLI (`sparkve-cli`) & HTTP API

```bash
sparkve-cli networks
sparkve-cli network-runtime
sparkve-cli firewall
```

| Method & Endpoint | Permission | Fungsi |
| --- | --- | --- |
| `GET /api/networks`, `GET /api/networks/interfaces-config`, `GET /api/network/runtime` | `cluster:read` | Konfigurasi & state runtime interface |
| `POST/PUT/DELETE /api/networks[/{id}]` | `network:manage` | CRUD jaringan/bridge |
| `POST /api/network/sdn/preview`, `POST /api/network/dry-run` | `network:manage` | Pratinjau diff SDN & validasi `ifupdown2` sebelum apply |
| `GET/POST/PUT/DELETE /api/ip-pools[/{id}]`, `GET .../stats`, `POST .../assign`, `.../release` | `cluster:read` / `network:manage` | Manajemen IPAM terpusat |
| `GET /api/firewall/rules`, `GET /api/firewall/nftables-config` | `cluster:read` | Daftar aturan & render `nftables` |
| `POST/PUT/DELETE /api/firewall/rules[/{id}]` | `network:manage` | CRUD aturan firewall |

## 5. Dampak Host / Cluster / DB

- `deploy/nginx/sparkve.conf` memaksa HTTPS (`301` dari port `80`), TLS 1.2/1.3, header keamanan (HSTS, `X-Frame-Options: DENY`, CSP ketat), `proxy_buffering off` untuk SSE `/api/events` dan WebSocket `/api/.+/ws$`, serta batas body `10m` (kecuali `/api/images/upload` `512m` sesuai default `SPARKVE_MAX_UPLOAD_BYTES`).
- `deploy/sysctl/99-sparkve.conf` menaikkan buffer socket (`rmem_max`/`wmem_max = 16777216`) untuk live migration, Ceph, dan replikasi.
- Tabel PostgreSQL `firewall_security_groups` dan `firewall_ip_aliases` (`0004`) mendukung pengelompokan aturan lintas node. Pada `v0.15.0`, `sparkved-helper` menjalankan **`network.apply`** (`ifreload -a -n` / `ifreload -a` dengan dead-man rollback), **`firewall.apply`** (`nft -c -f` / `nft -f` dengan `backupPath` + dead-man rollback), dan **`sdn.apply`** (`ovs` subcommand allowlist, `frr` `vtysh -C -f` / `-f`, `wireguard` `0600` tanpa hook shell + `wg syncconf`, dan `dnsmasq --test -C` / reload) di bawah AppArmor `enforce`, dengan mutasi live ber-gate `SPARKVE_HELPER_ENABLE_APPLY=1` melalui `/etc/sparkve/sparkved-helper.env`.

## 6. Troubleshooting & Rollback

- **Live migration / TLS macet pada jaringan jumbo frame**: uji dengan `ping -M do -s 8972 <PEER_IP>` dan pastikan aturan ICMP PMTUD tidak diblokir `nftables`.
- **Perubahan bridge memutus akses remote**: selalu jalankan `POST /api/network/dry-run` terlebih dulu; simpan akses IPMI/konsol out-of-band dan pulihkan `/etc/network/interfaces` cadangan lalu jalankan `ifreload -a`.
- **WebSocket terminal / SSE terputus tiap 60 detik**: periksa timeout Nginx (`proxy_read_timeout 3600s` dan `proxy_buffering off` pada blok `/api/events` dan `^/api/.+/ws$`).
