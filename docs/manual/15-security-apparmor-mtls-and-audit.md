# 15 — Keamanan: AppArmor, Hardening, mTLS, OpenBao & Audit SIEM

## 1. Fungsi & Kapan Dipakai

Bab ini mendokumentasikan pertahanan berlapis (**defense-in-depth**) SparkVE pada host produksi: isolasi AppArmor & systemd, PKI ECDSA P-256 mTLS untuk komunikasi cluster, integrasi secret manager **OpenBao / Vault KV v2**, pembatasan akses SSH (`enable-ssh-keyonly.sh` & `fail2ban`), serta jejak audit hash-chain SHA-256 dengan ekspor **SIEM RFC 5424**.

## 2. Prasyarat & RBAC

- `apparmor-utils`, `nftables`, dan `fail2ban` aktif pada Debian 13/14.
- Secret dikelola melalui file environment root-only (`/etc/sparkve/sparkved.env`, mode `0600 root:root`) atau OpenBao/Vault (`secret_ref` berawalan `env:` atau `vault:`); `SPARKVE_SECRETS_KEY` **wajib berbeda** dari `SPARKVE_STATE_HMAC_KEY` (`ErrKeyReuse`).
- RBAC: baca & verifikasi audit/SIEM `cluster:read`; cabut CA & validasi OpenBao `cluster:manage`; kelola user/token `rbac:manage`.

## 3. Langkah GUI (UI Aktual)

1. Buka **GOVERNANCE → RBAC & Audit** (`#rbac`) → tinjau panel **Tamper-Evident Audit Stream** untuk memeriksa rantai hash audit dan tombol verifikasi integritas.
2. Gunakan **MAIN MENU → Terminal** (`#terminal`) hanya melalui akun `SuperAdmin`; koneksi PTY WebSocket (`/api/terminal/ws`) membutuhkan tiket satu kali (`POST /api/terminal/ticket`) dan pemeriksaan `Origin`.

## 4. Langkah CLI (`sparkve-cli`) & HTTP API

```bash
sparkve-cli audit-verify
sparkve-cli siem-export

# Verifikasi status profil AppArmor host
sudo aa-status | grep sparkved

# Hardening SSH key-only (lakukan dry-run dan pastikan sesi cadangan terbuka)
sudo ./deploy/scripts/enable-ssh-keyonly.sh --help
```

| Method & Endpoint | Permission | Fungsi |
| --- | --- | --- |
| `GET /api/audit`, `GET /api/audit/verify` | `cluster:read` | Daftar log & verifikasi integritas SHA-256 hash-chain |
| `GET /api/audit/siem-export` | `cluster:read` | Stream RFC 5424 structured syslog (anti-CRLF) |
| `POST /api/cluster/enroll`, `POST /api/cluster/ca/revoke` | `cluster:manage` | Signing CSR mTLS ECDSA P-256 & revokasi CRL persisten |
| `POST /api/secrets/openbao/validate` | `cluster:manage` | Validasi konfigurasi & kebijakan SSRF OpenBao |
| `POST /api/terminal/ticket`, `GET /api/terminal/ws` | `SuperAdmin` saja / ticket | Sesi PTY WebSocket terautentikasi |

## 5. Dampak Host / Cluster / DB

- **AppArmor (`deploy/apparmor/`)**:
  - `usr.local.bin.sparkved`: menolak tegas `/proc/[0-9]*/environ`, `/proc/[0-9]*/mem`, `/etc/sparkve/sparkved.env`, `/etc/sparkve/*.env`, `/etc/sparkve/kubeconfig`, `/etc/ssl/private/**`, `/etc/ssh/ssh_host_*_key`, `/etc/corosync/authkey`, `/etc/wireguard/**`, `/etc/ceph/*.keyring`, `/etc/shadow`, `/etc/gshadow`, `/root/**`, dan `/usr/bin/dash`; hanya membaca `/etc/sparkve/ca.crt` dan `/etc/sparkve/certs/**`. Sesi PTY interaktif `SuperAdmin` berjalan dengan `/{usr/,}bin/bash ix` (bukan `cx -> pty_shell`, karena `NoNewPrivileges=true` di systemd menolak transisi domain AppArmor dengan `EPERM`), sehingga `bash-completion` dan seluruh snippet berjalan lancar dengan seluruh deny induk tetap berlaku penuh di kernel.
  - `usr.local.bin.sparkved-helper`: bounded `CapabilityBoundingSet` (14 capability), allowlist binary argv-only tanpa shell, `rix` parity untuk `docker`/`podman`/`kubectl` (termasuk `/usr/local/bin/kubectl`)/`vagrant`, akses `/etc/ceph/**`, `/sys/kernel/mm/ksm/*`, `/dev/sd*`, `/dev/nvme*`, serta menolak keras `sparkved.env`, `sparkved-helper.env`, `*-backup.env`, `kubeconfig`, `/etc/shadow`, `/etc/gshadow`, dan `/root/**`.
- **OpenBao (`internal/secrets/openbao.go`)**: KV v2 client dengan proteksi **SSRF block**, **redirect disabled**, timeout `5s`, dan batas respons `1 MiB`.
- **Audit DB (`0004`)**: constraint `chk_audit_log_hash_hex64` dan `chk_audit_log_prev_hash_hex64` memaksa format SHA-256 hex 64 karakter pada `audit_log`.
- **SSH & `fail2ban` (`deploy/fail2ban/sparkve.local`)**: backend systemd, `banaction = nftables-multiport`, jail `sshd` (`maxretry = 3`, `bantime = 2h`), menggunakan placeholder `<SSH_PORT>` dan `<ADMIN_TRUSTED_CIDR>`.

## 6. Troubleshooting & Rollback

- **Akses ditolak AppArmor saat operasional sah**: periksa `dmesg | grep apparmor` atau `journalctl -k | grep DENIED`; uji sementara dengan `aa-complain` hanya selama diagnosis terbatas lalu perbarui profil dan kembalikan ke `aa-enforce`.
- **`audit-verify` melaporkan rantai hash rusak**: perlakukan sebagai insiden keamanan prioritas tinggi (`sev1`); bekukan ekspor bukti, kumpulkan `sparkve-cli support-bundle`, dan audit akses PostgreSQL.
- **Terkunci oleh `fail2ban` / SSH key-only**: masuk melalui konsol IPMI/KVM lokal, periksa `fail2ban-client status sshd`, unban IP sah (`fail2ban-client set sshd unbanip <IP>`), dan tambahkan CIDR admin ke `ignoreip`.
