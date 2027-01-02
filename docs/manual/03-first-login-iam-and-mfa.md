# 03 — Login Pertama, IAM, MFA, SSO & RBAC Scoped

## 1. Fungsi & Kapan Dipakai

Bab ini mengatur login default instalasi baru (`admin@sparkve.local` / `sparkve-admin`), opsi **One-Time First-Run Setup** (`SPARKVE_DEV_DEFAULT_LOGIN=0`), perlindungan login dengan CAPTCHA **`560×112` Gobold Bold PNG 6 karakter case-sensitive disjoin miring posisi acak** (`18` karakter: `ADEHMRT` + `bfgnpy` + `23478`, tanpa duplikat atau karakter mirip, fallback SVG di dev harness, budget `120/min`, auto-regenerate saat salah, **10× gagal = kunci 15 menit / HTTP `429 CAPTCHA_LOCKED`**), MFA (`RFC 6238` TOTP dua langkah dan validasi WebAuthn/passkey), federasi IdP (`OIDC` PKCE S256, `SAML`, `LDAP`), serta otorisasi berlapis (`RBAC` role matrix, `ScopeRule` berbasis `resource_pool`, dan `ABAC`).

## 2. Prasyarat & RBAC

- Setiap instalasi baru (ISO, `.deb`, Standalone, atau Cluster) otomatis membuat akun default **`admin@sparkve.local` / `sparkve-admin`** (`RoleSuperAdmin`) saat belum ada user di database dan `SPARKVE_ADMIN_PASSWORD` kosong. Segera ganti password setelah login pertama. Untuk menonaktifkan default seed, isi `SPARKVE_DEV_DEFAULT_LOGIN=0` di `/etc/sparkve/sparkved.env` (`0600 root:root`) agar membuka **One-Time First-Run Setup** (`/api/auth/setup`, minimal 10 karakter), atau isi `SPARKVE_ADMIN_PASSWORD` untuk override. Status bootstrap juga dicetak pada `journalctl -u sparkved`.
- Database telah menjalankan migrasi `0004_enterprise_iam_and_tasks.sql` (`totp_enrollments`, `webauthn_credentials`, `idp_configs`, `auth_challenges`, `user_groups`, `resource_pools`, `api_tokens.scopes`).
- Role matriks server-side (`internal/rbac/policy.go`):

| Role | Cakupan Permission Utama |
| --- | --- |
| `SuperAdmin` | Seluruh 11 permission termasuk `rbac:manage` dan PTY Terminal WebSocket |
| `ClusterAdmin` | Semua kecuali `rbac:manage` |
| `VMOperator` | `cluster:read`, `vm:read`, `vm:operate`, `vm:create`, `vm:migrate` |
| `Auditor` | Read-only (`cluster:read`, `vm:read`) |

## 3. Langkah GUI (UI Aktual)

1. Saat pertama kali membuka URL SparkVE pada instalasi baru, halaman **Sign In** (`29-auth-login.png`) tampil sebagai default (menggunakan akun awal `admin@sparkve.local` / `sparkve-admin` kecuali `SPARKVE_ADMIN_PASSWORD` diisi). Selesaikan tantangan **Gobold Bold `560×112` PNG CAPTCHA miring 6 karakter case-sensitive** (`2` huruf besar + `2` huruf kecil + `2` angka dari `18` karakter disjoin `ADEHMRT`/`bfgnpy`/`23478`, tanpa duplikat; otomatis berganti jika salah, dan IP terkunci 15 menit setelah 10 kegagalan berturut-turut) lalu masukkan email dan kata sandi (ditambah kode TOTP pada langkah kedua bila MFA aktif).
2. Jika `SPARKVE_DEV_DEFAULT_LOGIN=0` diset di `/etc/sparkve/sparkved.env` saat database belum memiliki user, halaman **One-Time First-Run Setup** (`00-auth-setup.png`) muncul lebih dulu untuk membuat kredensial `SuperAdmin` pertama.
3. Buka **GOVERNANCE → RBAC & Audit** (`#rbac`):
   - Tinjau **Permission Matrix**.
   - Buat/hapus akun pada **Local Accounts** dan token pada **Scoped API Tokens** (misalnya scope `metrics:scrape` untuk Prometheus).
4. Buka **GOVERNANCE → System & Daemon** (`#settings`) untuk memakai utilitas **RFC 6238 TOTP Generator** dan **OIDC Issuer & PKCE S256 Validator**.

## 4. Langkah CLI (`sparkve-cli`) & HTTP API

```bash
export SPARKVE_URL="https://<SERVER_NAME>"
export SPARKVE_TOKEN="<BEARER_TOKEN>"

sparkve-cli mfa-status
```

| Method & Endpoint | Permission | Fungsi |
| --- | --- | --- |
| `GET /api/auth/status`, `GET /api/auth/captcha` | Publik | Status bootstrap & tantangan `560×112` PNG CAPTCHA (fallback SVG dev harness) |
| `POST /api/auth/setup`, `POST /api/auth/login`, `POST /api/auth/login/mfa` | Publik | Setup awal, login, verifikasi MFA |
| `POST /api/auth/logout`, `GET /api/auth/me` | Publik / `cluster:read` | Keluar sesi / profil principal aktif |
| `POST /api/auth/users`, `DELETE /api/auth/users/{id}` | `rbac:manage` | Kelola akun lokal |
| `POST /api/auth/tokens`, `DELETE /api/auth/tokens/{id}` | `rbac:manage` | Terbitkan/cabut Bearer API token (termasuk `scopes`) |
| `POST /api/auth/mfa/totp/{setup,verify,enroll,confirm,disable}` | `cluster:read` | Siklus hidup TOTP user sendiri |
| `POST /api/auth/oidc/pkce` | `cluster:read` | Validasi OIDC issuer & PKCE S256 |
| `POST /api/auth/ldap/validate`, `/saml/validate`, `/webauthn/validate` | `cluster:manage` | Validasi konfigurasi IdP & parameter WebAuthn/RP ID |
| `POST /api/auth/abac/check`, `POST /api/auth/rbac/scope/check` | `cluster:read` | Evaluasi kebijakan ABAC & `ScopeRule` pool |

## 5. Dampak Host / Cluster / DB

- Password di-hash menggunakan PBKDF2-HMAC-SHA256 `600k` iterasi pada `sparkved` Go (`scrypt` hanya pada server dev TypeScript); rahasia TOTP dienkripsi envelope dengan `SPARKVE_SECRETS_KEY` (wajib berbeda dari `SPARKVE_STATE_HMAC_KEY`) dan disimpan pada `totp_enrollments`.
- `CanPerformInScope` selalu memeriksa matriks role terlebih dulu (scope tidak pernah menaikkan hak role); aturan explicit `deny` selalu mengalahkan `allow`, dan pola pool tidak valid langsung fail-closed (`false`).
- Validasi WebAuthn (`internal/webauthn`) memeriksa kesesuaian `Origin` terhadap `RPID`, TTL challenge, serta regresi `sign_count` (deteksi cloning credential).
- Nginx template menerapkan rate-limit `10r/m` (`burst=5 nodelay`) pada `/api/auth/login`, zona terpisah `sparkve_auth_mfa` `20r/m` (`burst=10 nodelay`) pada `/api/auth/login/mfa`, serta `120r/m` (`burst=40 nodelay`) pada `/api/auth/captcha` (`HTTP 429`).

## 6. Troubleshooting & Rollback

- **TOTP selalu ditolak walau kode benar**: periksa sinkronisasi jam UTC via `chronyc tracking`; kebijakan runtime wajib `makestep 1 3` (jangan `makestep 1.0 -1` karena lompatan waktu mematahkan window TOTP).
- **Token HTTP `401` / `403`**: pastikan token dikirim melalui header `Authorization: Bearer` (atau env `SPARKVE_TOKEN`) dan memiliki `scopes` sesuai (mis. `metrics:scrape` untuk `/api/metrics`).
- **Terkunci setelah salah konfigurasi SSO/MFA**: gunakan akun `SuperAdmin` cadangan lokal atau reset baris terkait di `totp_enrollments` / `idp_configs` melalui `psql` dengan persetujuan perubahan dan catat di audit insiden.
