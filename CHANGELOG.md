# Changelog

All notable changes to **SparkVE-HyperVisor** are documented in this file.

The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/) and [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [0.15.1] - 2027-01-03 (Deep Audit Fixes Across Go Backend, React UI, CI/ISO/Kernel Pipelines, Installer, Packaging, Nginx, Ansible & Docs)

### Changed

- **Version Bump (`0.15.0` -> `0.15.1`):** Updated active release references across Track 3 (`docs/openapi.yaml`, `deploy/ansible/playbook.yml`, `deploy/observability/prometheus.yml`, `docs/manual/`, and active root/docs living references). Historical `PRR_SCORECARD_v0.14.{0,1,2,3}.md`, `PRR_SCORECARD_v0.15.0.md`, past `[0.15.0]`/`[0.14.x]` changelog entries, and `docs/SPARKVE_V014_PHASE_1_2_3_BLUEPRINT.md` remain untouched. Prior companion ISO release `v0.14.3-iso` (`22` assets) stays honestly documented; `v0.15.1-iso` is not yet published.
- **New PRR Scorecard:** Added `docs/dev/PRR_SCORECARD_v0.15.1.md` keeping `6` `EXTERNAL_GATE` items open.

### Fixed

- **Track 1 - Go Backend, Helper & Security (`backend-go/`):**
  - Bumped `router.go` (`Version`) and `sparkve-cli/main.go` (`cliVersion`) to `0.15.1` (plus `router_test.go` and `prometheus_test.go`).
  - `cmd/sparkved-helper/main.go`: replaced fixed 15s/14s RPC deadline with `methodTimeout(method)` (`15s` reads, `75s` network/firewall/sdn/lxc/mount, `6m` `apt.apply`, `11m` `virtv2v.run`).
  - `internal/api/auth.go` & `handlers_v080.go`: rejected MFA enrollment/disable/status for `env-superadmin` (`400 MFA_UNSUPPORTED_FOR_ENV_USER`); changed `CURRENT_MFA_REQUIRED` from `401` to `403` so active sessions are not logged out on step-up; allowed up to `3` verification retries per MFA `challengeToken` before deleting it; returned `error` from `syncUserMFAFlag` (`503 DB_SYNC_FAILED` on PG error + explicit `persistLocked()` in non-PG mode + rollback on PG failure); logged non-`ErrNotEnrolled` `totpStore.Disable(id)` errors.
  - `cmd/sparkved/main.go`, `internal/db/entities_v140.go`, `internal/api/auth.go`: bounded `HydrateFromDBStrict` with a `15s` context and skipped `SeedDevDefaultAdmin()` when PG hydration fails; added `UpsertUserIfAbsent` (`ON CONFLICT (id) DO NOTHING`) so concurrent fresh boots never overwrite password/MFA/status changes.
  - `internal/db/entities.go` & `internal/api/pg_sync.go`: added `ListLatestAuditEvents` (`ORDER BY seq DESC LIMIT $1`, reversed ascending) so sparse `audit_log.seq` gaps never hydrate stale events.
  - `internal/api/auth.go`: stopped `clientKey` falling through to `X-Real-IP` when `X-Forwarded-For` is malformed; updated `LoginRateLimiter.pruneLocked` to evict unlocked lowest-count entries first (preserving active lockouts); bounded `apiTokenLastTouch` with opportunistic pruning.
  - `internal/vmimport/ct_archive.go` & `handlers_v130.go`: rejected `TypeChar`/`TypeBlock`/`TypeFifo` and symlink-chain traversal in CT archives; switched `POST /api/images/inspect-ova` to `vmimport.ValidateOVAArchive(f)`.
  - `internal/pki/{ca,crl}.go` & `handlers_v070.go`: guarded `RootCA.Revoked` with `sync.RWMutex` (`SetRevokedSerials` + snapshot under `RLock`).
  - `internal/api/validators.go`, `internal/captcha/captcha.go`, `internal/api/router.go`, `internal/saml/saml.go`: trimmed trailing `.` in probe hosts and blocked `240.0.0.0/4`, `::/96`, `2001::/32`; bounded PNG rendering with an 8-slot semaphore (subsequently upgraded to `600x108` bright 6-color Go Bold tilted PNG below); aligned `endpointCapabilities` (`webauthn/validate`, `secrets/openbao/validate` -> `cluster:manage`, `saml/validate` `signatureVerified: false`); hardened `saml.go` with strict XML token pre-scan and empty entity map.
  - Added/updated regression tests in `v0151_test.go`, `v0150_audit_test.go`, `auth_trusted_proxy_test.go`, `helper_test.go`, `vmdk_ova_test.go`, `ca_test.go`, and `saml_test.go`.
- **Track 2 - React UI, Dev Harness & Parity (`src/`, `server.ts`, `package.json`):**
  - Bumped `package.json`, `src/utils/version.ts`, and `server.ts` to `0.15.1`.
  - `RBACSettingsView.tsx`: added `currentCode` re-enrollment input and `Disable MFA` form calling `/api/auth/mfa/totp/disable`, plus `mountedRef` guards around async MFA status refreshes.
  - `AuthGate.tsx`: deduplicated `"attempts remaining"` error suffix, separated `RATE_LIMITED` vs `CAPTCHA_LOCKED` lockout messaging, added 1s `mfaExpiresInSec` countdown, aligned alphabet copy to `(ADEHMRT, bfgnpy, 23478)`, enlarged close button to `>=24x24px`, added `aria-expanded`/`aria-controls` on help toggles, and improved placeholder contrast without breaking 720p zero-scroll fit.
  - `terminalSnippets.ts`: defaulted omitted imported `risk` to `'mutating'` and stripped C1 (`0x80..0x9f`), `U+2028..U+2029`, and bidi override/isolate chars.
  - `TerminalView.tsx`: stripped C1 in `sanitizeClipboardPaste`, synced `fontSize` across `pty`/`diagnostics` tab switches, adopted `handleTabListKeyDown` (`tabKeyboard.ts`), added snippet titles to button `aria-label`s, added `role="dialog"`/`aria-modal` to fullscreen overlay, and deferred `URL.revokeObjectURL` by `1000ms`.
  - `InstancesView.tsx`: derived `consoleVm` from `consoleVmId` (preventing WS churn on telemetry polls), wired `onUnauthorized` for `401` on `.vv` downloads, adopted `handleTabListKeyDown` + `Escape` close shortcut, and deferred `URL.revokeObjectURL` by `1000ms`.
  - `useEventStream.ts` & `App.tsx`: reset `lastSeqRef` on token change, normalized `\r\n` SSE line endings, cleared session state immediately in `handleLogout`, skipped auto-logout on `CURRENT_MFA_REQUIRED`/`INVALID_TOTP_CODE`, guarded post-`await` `setData` calls with `sessionGenRef`, and cleared the `20ms` search focus timeout.
  - `server.ts`, `src/utils/sparkve.ts`, `src/server/hostCollector.ts`, `src/server/captcha.ts`: tightened `isValidSecretRef`, expanded SSRF CIDRs + trailing-dot trim, validated `:id` on `virt-viewer` (`400 INVALID_VM_ID`), tightened CSP to `connect-src 'self';`, added `Retry-After` on setup `429`, corrected TS `vma` probe honesty (`available: Boolean(vmaBin)`), removed dead `curves = []`, and updated `core.test.ts`, `server.test.ts`, and `sparkve.test.ts`.
- **Track 3 - CI/ISO/Kernel Workflows (`.github/workflows/`):**
  - `build-iso.yml`: added `INCLUDE_DKMS` to the offline APT pool step `env:`; prefixed suite-specific published metadata/reports/SBOM with `${SUITE}-` (`build-manifest.env`, `kernel-manifest.env`, `fw-sizes.txt`, `iso-overhead-breakdown.txt`, `iso-size-report.txt`, `sparkve-iso-sbom.cdx.json`) so `trixie` and `forky` do not collide under `target=both`; emitted a clear warning and fell back to `debian-stock` metadata when `trixie` selects `zabbly-7.3-lts` without bundled Zabbly `.deb`s; anchored `COSIGN_IDENTITY_REGEXP` to `^https://github\.com/alsyundawy/SparkVE-HyperVisor/\.github/workflows/.*$`; bumped example `release_tag` to `v0.15.1-iso`.
  - `publish-iso-release.yml`: updated default `release_tag` to `v0.15.1-iso` and matched both `${SUITE}-`-prefixed and legacy unprefixed manifest/report/SBOM filenames.
  - `build-kernel.yml`: changed Realtek DKMS `.deb` output filename from `${tag}` to `${deb_ver}` to match `DEBIAN/control` `Version:`; added optional `realtek_sha256` / `REALTEK_SHA256` verification (verifies caller pin or upstream checksum asset when present, fails on invalid/mismatched pin, and logs an unpinned warning when neither is available).
- **Track 3 - Installer, Packaging, Nginx, Ansible & Observability (`deploy/`):**
  - `deploy/installer/preseed-debian13.cfg` and `preseed-debian14.cfg`: replaced unguarded literal `dpkg -i` globs with a safe POSIX loop checking `[ -e "$f" ]`, supporting `sparkve-r8125-modules-*.deb` / `sparkve-r8126-modules-*.deb`, and skipping custom kernel/module `.deb`s when `sparkve.kernel=stock` is set on `/proc/cmdline`.
  - `deploy/installer/install-sparkve-debian13.sh`: accepted `VERSION_CODENAME` in `(trixie|forky)` alongside `VERSION_ID` `13*`/`14*`, and selected `postgresql-17` when available or `postgresql` as fallback on Debian 14.
  - `deploy/packaging/build-deb.sh`: added `sparkved-helper.service` `try-restart` in `DEBIAN/postinst` and `stop`/`disable` in `DEBIAN/prerm` when the unit file exists.
  - `deploy/packaging/verify-release.sh`: anchored `COSIGN_IDENTITY_REGEXP` with `^...$` for both default and custom values.
  - `deploy/nginx/sparkve.conf`: added `location = /api/auth/login/mfa` sharing `limit_req zone=sparkve_auth_login burst=5 nodelay`.
  - `deploy/ansible/playbook.yml`: bumped `sparkve_version` to `"0.15.1"`, added `kvm` to `sparkve` user groups, created `/var/lib/sparkve/staging`, and accepted Debian testing/forky `ansible_distribution_major_version == "NA"`.
  - `deploy/observability/prometheus.yml`: bumped header comment to `v0.15.1`.
- **Final `v0.15.1` Deep-Audit Hardening (`backend-go/`, `src/`, `server.ts`, `.github/`, `deploy/`, `docs/`):**
  - `internal/totp/store.go`, `internal/api/{router,handlers_v080}.go`: added `RecordSnapshot`/`Snapshot`/`Restore`, serialized MFA enroll/confirm/disable behind `store.mfaOpMu`, restored TOTP snapshot if `syncUserMFAFlag` fails (closing split-brain lockout), and returned `400 INVALID_JSON` before `403 CURRENT_MFA_REQUIRED` on malformed step-up JSON.
  - `internal/captcha/captcha.go` & `internal/api/handlers_v130.go`: added `RenderWaitTimeout` (`250ms`) + `ErrBusy` returning HTTP `429` + `Retry-After: 1` when all 8 render slots are busy.
  - `internal/db/entities_v140.go`, `internal/api/{auth,pg_sync}.go`: switched `UpsertUserIfAbsent` to `INSERT ... SELECT ... WHERE NOT EXISTS (SELECT 1 FROM users) ON CONFLICT DO NOTHING`; replaced MFA `lookup`/`recordFailure` with atomic `reserveAttempt`/`finalizeFailure`; moved `integrityError` check before `VerifyActive` on `login/mfa`; cleared `s.limiter` on MFA success; aligned `pg_sync.go` inner hydration timeout `8s` -> `15s`.
  - `internal/api/validators.go`, `internal/pki/ca.go`, `internal/vmimport/{ct_archive,vmdk_ova_test}.go`, `internal/api/v0151_test.go`, `go.mod`/`go.sum`: `isDisallowedIPGo(nil)` returns `true` plus `192.0.0.0/24`, `192.88.99.0/24`, `100::/64`, `2001:2::/48`, `2001:10::/28`, `2001:20::/28`, `3fff::/20`; clarified `SetRevokedSerials` merge-only comment; allowlisted only `TypeDir`/`TypeReg`/`TypeSymlink`/`TypeLink` and added two-pass `resolveSafeTarLink` checking every intermediate symlink segment (eliminated `gosec G305` cleanly with regression tests); ran `go mod tidy` promoting `golang.org/x/image v0.49.0` to direct `require`.
  - `src/components/{AuthGate,RBACSettingsView,InstancesView,TerminalView}.tsx`, `src/utils/sparkve.ts`, `server.ts`: added `captchaSeqRef`/`captchaAbortRef` stale-response guard, `login/mfa` `429 Retry-After` reuse, `role="status"` lockout banner, expired MFA submit disable; fixed `0001-0004`, visible `<label htmlFor="mfa-current-code">`, disabled `Generate Secret` on status error, wrapped TOTP confirm in `<form onSubmit>`, removed conflicting `aria-label` (WCAG 2.5.3); added `AbortController` + `consoleVmIdRef` on `.vv` downloads and `Escape` guard when console is open; added fullscreen dialog focus-trap (`Tab`/`Shift+Tab`) and restore on `Escape`; added fail-closed `503 STATE_STORE_LOCKED` on local login in `server.ts`; matched extended SSRF CIDRs in `src/utils/sparkve.ts`.
  - `.github/workflows/{build-kernel,build-iso}.yml`, `deploy/packaging/{verify-release,build-deb}.sh`, `deploy/nginx/sparkve.conf`, `docs/openapi.yaml`, `docs/manual/05-vms-kvm-qemu-and-windows.md`: removed duplicate `realtek_sha256` input, tightened checksum verification (fail closed when unpinned, strip whitespace, disallow bare hash), fixed unescaped single quotes inside `bash -c` (`actionlint` clean); forwarded `realtek_sha256` and `${REPO}` in `build-iso.yml`; wrapped Cosign identity body in `^(?:...)$`; restarted `sparkved-helper.service` before `sparkved.service` in `postinst`; added dedicated `sparkve_auth_mfa` (`20r/m burst=10 nodelay`); added 4 missing paths to `docs/openapi.yaml` (`143` paths / `168` ops) plus `400 MFA_UNSUPPORTED_FOR_ENV_USER`, `403 CURRENT_MFA_REQUIRED`, `503 DB_SYNC_FAILED`; fixed `A-L` in manual chapter `05`.
- **Track 3 - Stale Documentation Claims:**
  - `docs/openapi.yaml`: updated `version: "0.15.1"` and replaced `vector SVG` with raster PNG specification (finalized as `600x108` bright 6-color Go Bold tilted PNG below; dev SVG fallback).
  - `docs/manual/03-first-login-iam-and-mfa.md`: fixed `/api/auth/captcha` Nginx rate limit to `120r/m (burst=40 nodelay)` and reordered Step 1 to default Sign In (`29-auth-login.png`, noting `00-auth-setup.png` appears only when `SPARKVE_DEV_DEFAULT_LOGIN=0`).
  - `docs/manual/02-installation-and-iso.md`: stated `custom-korg-pve-7.3-lts` is the default `kernel_source`.
  - `docs/DEPLOYMENT_GUIDE.md`: updated `/etc/sparkve/sparkved.env` comment (unset seeds `admin@sparkve.local / sparkve-admin`; `SPARKVE_DEV_DEFAULT_LOGIN=0` opens Setup).
  - `docs/SPARKVE_ENGINEERING_DECISIONS.md`: updated `ADR-009` live kernel (`7.3.11-sparkve-alsyundawy`, `7.3.11-zabbly+` fallback, `v0.14.3-iso` `22` assets) and `ADR-006` (`GET /api/instances/{id}/console/virt-viewer`).
  - `docs/SPARKVE_TESTING_STRATEGY.md`: updated Go counts (`291` `.go`, `120` `*_test.go`) and `v0.15.1` baseline (`AUTH_LCP_MS=324`).
  - `docs/SPARKVE_RFC_COMPLIANCE.md`: added `SPARKVE_{SERIAL,VNC,SPICE}_TARGET` and replaced `<SVE1_PUBLIC_IP>` with `203.0.113.10`.
  - `walkthrough.md`: marked the `v0.14.3` `SPARKVE_ENV=production` default-login note as superseded in `v0.15.0` by `98ac8f6`.

- **Post-Tag Audit & Hardening (`2027-01-03`):**
  - **Dual Dark/Light Transparent Logos & SeaBIOS Splash:** Generated crisp high-contrast `public/sparkve-logo-dark.png` and `public/sparkve-emblem-dark.png` (`SPARKVE` bright white, `HYPERVISOR` electric cyan, zero background box), wired theme-aware logos across `AuthShowcase.tsx`, `TerminalView.tsx`, `Sidebar.tsx`, `OverviewView.tsx`, `DeployVMModal.tsx`, and updated `backend-go/internal/bootsplash/sparkve-emblem.png`.
  - **Go Bold Tilted Random-Position CAPTCHA:** Replaced `gomonobold.TTF` with `gobold.TTF` (`golang.org/x/image/font/gofont/gobold`, Go Bold typeface, `Size: 68`, `1px` bold dilation, radial glow orbs, dot grid, sine waves, bokeh dots, randomized `X`/`Y` jitter, `-11..+11 deg` bilinear rotation, drop shadow) in `backend-go/internal/captcha/captcha.go` with matching vector SVG fallback in `src/server/captcha.ts`. Preserves the 18-char disjoint alphabet (`ADEHMRT`, `bfgnpy`, `23478`), 2U/2L/2D, zero duplicates, and `10x/15m` lockout.
  - **Helper Privilege-Separation & Packaging Fixes:** Routed `agent.ProbeCephStatus` (`ceph.stats`), `agent.ListRBDImages` (`ceph.rbd ls`), and `handlers_v070.go` SMART probing (`smart.ProbeHostDevicesViaHelper`) through `sparkved-helper` (and removed unprivileged `ScrubCephPool` fallback unless `SPARKVE_DIRECT_RBD=1`); updated `usr.local.bin.sparkved` AppArmor profile (`/var/lib/libvirt/swtpm/** r`, `/usr/bin/debsecan ix`), `sparkved.service` (`WorkingDirectory=/var/lib/sparkve`, `SPARKVE_VMA_BACKUP_DIR=/var/lib/sparkve/backups/vma`), and backup systemd unit `ExecStart` paths (`/usr/local/sbin/`).
  - **Installer, `.deb`, Ansible, Preseed & ISO Fixes:** Updated `deploy/packaging/build-deb.sh` (bundles `migrations/*.sql`, `libvirtd` socket drop-ins, `usr.sbin.libvirtd` local AppArmor `ptrace` rule, full env templates, enables/starts services), `deploy/installer/install-sparkve-debian13.sh`, `deploy/ansible/playbook.yml`, `deploy/installer/preseed-debian{13,14}.cfg` (added PostgreSQL to Debian 14, full core packages, `sparkve.mode=` boot parsing, install logging to `/var/log/sparkve-install.log`), and `.github/workflows/build-iso.yml` (mirrored SparkVE boot profiles into BIOS `isolinux/`).
  - **OpenAPI, Windows Profiles & 4-Mode Manuals:** Completed `docs/openapi.yaml` (`170` paths / `196` HTTP ops, `0` duplicate `operationId`), synced `windows_profiles.go` (`A`-`L`) with `src/data/windowsProfiles.ts`, distinguished `winprofile/guard.go` (`A`-`H` OS guardrails), fixed `/api/metrics` capability doc (`metrics:scrape`), reformatted `README.md` / `README.id.md`, and rewrote `docs/DEPLOYMENT_GUIDE.md` covering all 4 modes (Standalone ISO, Standalone Fresh Debian, 3-Node ISO, 3-Node Fresh Debian) with an honest `v0.15.1` NOT-GA-ready verdict.
- **Final `v0.15.1` Full-Stack Audit Remediation (`2027-01-03`):**
  - **Go (`backend-go/`):** Moved `ProbeHostDevicesViaHelper` into dedicated `internal/smartclient` so `cmd/sparkved-helper` no longer transitively imports `internal/helperclient` (`298` `.go` / `123` `*_test.go` / `71` pkg dirs); split `clusterCacheMu` into per-probe `corosyncMu`/`etcdMu`/`cephMu` in `internal/agent/cluster.go`; factored `listRBDImagesDirect` in `internal/agent/rbd.go` to honor `SPARKVE_DIRECT_RBD=1` fallback; mapped helper Ceph scrub unavailability to HTTP `503` and forwarded `parsed.Port()` into `ResolveAndValidateProbeHost`; hardened `sparkved-helper` (`network.apply`/`firewall.apply` verify non-empty regular backup file before arming dead-man rollback, `lxc.usernsexec` rejects host UID/GID `0`, `storage.mount` allowlists `bind` source prefixes); aligned `/api/metrics` and CAPTCHA notes in `router.go`.
  - **Frontend & Dev Harness (`src/`, `server.ts`):** Added `; object-src 'none'` CSP and required `SPARKVE_DEV_DEFAULT_LOGIN === '1'` under `NODE_ENV=production` in `server.ts` (preserving Go `sparkved` fresh-install seeding per operator policy); removed dead `.sparkve-mesh-bg`/`.sparkve-glow-blue` CSS in `index.css`; added unmount abort in `AuthGate.tsx`, request-sequence/abort guards in `ReportsView.tsx`, window `Escape` listener in `Sidebar.tsx`, mobile `100dvh` clamps & `min-h-6` / `min-w-6` touch targets and `dark:text-slate-400` contrast fixes across `App.tsx`, `InstancesView.tsx`, `DeployVMModal.tsx`, `OverviewView.tsx`, and `TerminalView.tsx`.
  - **Deploy, CI & Docs (`deploy/`, `.github/workflows/build-iso.yml`, `docs/`):** Fixed `/usr/local/sbin/sparkve-*.sh` paths in `etcd-defrag.service` & `upsmon.conf.tmpl`; rejected embedded DSN credentials on `pg_dump` argv in `sparkve-pg-backup.sh`; created strict `/var/backups/sparkve{,/postgres,/host-config,/firewall}` dirs in `install-sparkve-debian13.sh`; guarded `sparkve-kernel-pin` copy in `preseed-debian{13,14}.cfg`; switched `ansible/playbook.yml` `usr.sbin.libvirtd` to `lineinfile` + unconditional `SPARKVE_DISABLE_VHOST_NET` sync + guarded `apparmor_parser`; warned on systemd unit shadowing in `build-deb.sh`; stripped `iso-publish/` prefix in `.sha256` files and prefixed `img-partition-table.txt` with `${SUITE}-` in `build-iso.yml`; fixed certbot TLS bootstrap order, `<PRIV_IF>`, backup dirs, `LSM=lockdown,yama,integrity,apparmor`, and `SPARKVE_{SPICE,VNC}_{HOST,PORT,TLS_PORT}` in `docs/DEPLOYMENT_GUIDE.md`; reconciled `Go Bold` font naming, `170`/`196` OpenAPI counts, `298`/`123`/`71` Go counts, `16` allowlisted RPCs / `18` smoke checks, and `CVE-2026-137688`/`CVE-2025-12464`/`CVE-2026-15268`/`CVE-2026-77158` tracking across active docs.
  - **Final Security & UX Hardening (`backend-go/`, `deploy/`, `src/`):** Blocked `/proc/[0-9]*/environ` and `/proc/[0-9]*/mem` reads inside AppArmor `sparkved` (switching back from `cx -> pty_shell` to `/{usr/,}bin/bash ix` in `04ba578` because `NoNewPrivileges=true` forbids AppArmor domain transitions with `EPERM`) plus added `mrwklx` denies for `/etc/sparkve/*.env`, `/etc/sparkve/kubeconfig`, `/etc/ssl/private/**`, `/etc/ssh/ssh_host_*_key`, `/etc/corosync/authkey`, `/etc/wireguard/**`, `/etc/ceph/*.keyring`, `/etc/shadow`, `/etc/gshadow`, and `/root/**` (plus `bash-completion`, `/proc/[0-9]*/net/**`, `/run/systemd/sessions/**`, and `rix` parity + `/usr/local/bin/kubectl` + Vagrant/Ruby rules on `sparkved-helper`); routed `vagrant` probes via `sparkved-helper` (`orch.probe`, `VAGRANT_HOME=/var/lib/sparkve/vagrant`) and enabled `podman.socket` across `node1`-`node3`; added [`docs/TROUBLESHOOTING.md`](docs/TROUBLESHOOTING.md) covering all recurring live issues; fixed `storage.mount` comma-joined `suid`/`dev` bypass (split tokens, block `exec`/`remount`/`loop`/`rbind`/`move`, always append `nosuid,nodev` last, `EvalSymlinks` bind/target checks); hardened `lxc.usernsexec` with uint32 overflow-checked ID-map parsing + explicit absolute-path binary allowlist; exported `netapply.BackupFileName`, confined `firewall.apply` live `backupPath` to `/var/backups/sparkve/`, and validated backups with `os.OpenRoot`/`Lstat`; updated `discovery.go` `ceph` probe to fall back to `ProbeCephStatus().Available` under AppArmor; made `ensurePTYRCFile` atomic and symlink-safe; validated PTY WS headers before consuming tickets; added `object-src 'none'` CSP to Go `sparkved` and Nginx; rune-safe truncation + sanitized helper notes in `orchestrator_probe.go`; allowed dotted Ceph pool names in `scrub-pool`; hardened `validators.go` (control chars, nftables delimiters, `*.localhost`, default ports `443`/`80`); added `bash-completion` and `/var/backups/sparkve/firewall` across `build-deb.sh`, `install-sparkve-debian13.sh` (plus helper unit shadowing backup/restore), `preseed-debian{13,14}.cfg`, and `ansible/playbook.yml` (plus missing `sparkved.env` template comments); fixed right-edge X-axis clipping on `6` charts (`OverviewView`, `ReportsView`, `ClusterOpsTelemetryTab`, `ClusterTelemetryTab`, `DomainOpsCharts`), orphan dot & `object-contain` `600x108` CAPTCHA & focus rings in `AuthGate.tsx`, stale cross-orchestrator state reset & `AbortController` & emerald banner in `OrchestratorView.tsx`, probing state & form reset in `CephManagementView.tsx`, `AbortController` & `'Unavailable'` KPI in `CephMonitorView.tsx`, `AbortController` & `min-h-6` snippet targets in `TerminalView.tsx`, `DashboardFooter` contrast/selectability, and `App.tsx` bell popover `role="region"` + disabled `Deploy VM` tooltip.
  - **Bright 6-Color Full-Box CAPTCHA (`internal/captcha/`, `src/server/captcha.ts`, `AuthGate.tsx`):** Switched glyphs to a CSPRNG-shuffled bright high-contrast palette (red `#ff5570`, pink `#ff66d9`, blue `#4da3ff`, yellow `#ffe63b`, purple `#c47dff`, cyan `#33f0ff`) with matching neutral legend (`Case-sensitive · 2 CAPS · 2 lower · 2 digit`), resized canvas to `600x108` (`300x54` dev SVG) with `marginX=56`, switched `<img>` to `object-cover` matching container gradient `#070f23 -> #162446` so the background fills edge-to-edge on both mobile `360px` and desktop `424px` boxes.
  - **Terminal PTY `1006`, Orchestrator Helper Probes, Ceph Banner & Centered Dashboard Footprint:** Added `/dev/ptmx`, `/dev/pts/`, `/dev/tty`, minimal bash/terminfo reads, `apt.conf.d`/`dpkg`/`sources.list`/`var/cache/apt` reads, `rix` rules for `docker`/`podman`/`vagrant`/`kubectl` (including `/usr/local/bin/kubectl`), `owner /proc/[0-9]*/{fd/,cmdline}`, and dedicated `cx -> pty_shell` child profile in `deploy/apparmor/usr.local.bin.sparkved` (resolving snippet `Permission denied` errors while keeping `/etc/sparkve/sparkved.env`, `/etc/shadow`, and `/root/**` kernel-denied); wrote idempotent `<home>/.sparkve-pty.bashrc` loading `/usr/share/bash-completion/bash_completion` with readline completion in `internal/console/pty_relay.go` (`--rcfile ... -i`), set `cmd.Dir = ptyHomeDir()`, and logged PTY start failures; added `bash-completion` to `build-deb.sh` `Recommends:`; added `probeOrchestratorSummary` / `probeOrchContainersViaHelper` (`internal/api/orchestrator_probe.go` + tests) routing `docker`/`podman` checks via `sparkved-helper` and reporting real `LookPath`/error output instead of falsely claiming CLIs are missing; updated `CephManagementView.tsx` to query live `GET /api/ceph/status` (emerald live banner vs amber `503`); added compact centered `DashboardFooter.tsx` inside `src/App.tsx`.

### Verified (`v0.15.1`)

- **VM (`build-vm`, 16 vCPU / 31 GiB RAM):** `gofmt -l backend-go/` (`0` unformatted), `go vet ./...` (`0`), `go test -race -count=1 ./...` (`internal/vmimport 1.155s` re-verified after two-pass symlink fix; all test packages `ok` after remediation), `golangci-lint run --concurrency=16 ./...` (`0 issues.`), `gosec -quiet -concurrency=16 ./...` (`0` issues), `govulncheck ./...` (`No vulnerabilities found.`), `npx tsc --noEmit` (`0`), `npm test` (`44/44` pass), `bun audit` (`0` vulnerabilities), `npm run build` (`vite 8.4.6`, `1.76s`), `shellcheck -S warning` (`0`), `actionlint` (`0`), `yamllint` (`0`), `markdownlint-cli2` (`54 files`, `0 issues in 0 files`), and static zero-CGO `-tags embedui` binaries (`sparkved`, `sparkved-helper`, `sparkve-cli v0.15.1`).
- **Playwright Gallery & Responsive Matrix (`docs/screenshots/`):** `30` refreshed `v0.15.1` RFC 5737/3849-redacted PNGs, `INDEX_CACHE_CONTROL=no-store`, `ROTATE_45_COUNT_OVERVIEW=0`, `HARDWARE_NA_BADGE_COUNT=4`, `BUILTIN_BADGE_COUNT=2`, `SNIPPETS_DRAWER_OPEN=true`, `TAB_CHECK` `aria-selected=true` on `15-cluster.png` & `16-cluster-ops.png` `[Telemetry, Analytics]`, `AUTH_LCP_MS=512`, **`OVERFLOW_FAILURES=0`** across `18` viewports (`360x780`, `360x800`, `393x852`, `402x874`, `412x891`, `412x915`, `430x932`, `440x956`, `640x480`, `768x1024`, `780x360`, `852x393`, `1024x768`, `1280x720`, `1366x768`, `1440x900`, `1920x1080`, `3840x2160`) + `Terminal-Landscape (852x393)`, **`LOGIN_DESKTOP_Y_OVERFLOW=0`** across `7` desktop heights (`1024x768` to `3840x2160`), and `BROWSER_ERRORS=0` (Chromium only; Firefox/WebKit absent on `build-vm`).

## [0.15.0] - 2027-01-02 (6-Char Disjoint CAPTCHA + 10x/15m Lock, Login Redesign & Zero-Scroll Desktop Fit, TOTP MFA Step, Xterm Snippets, VNC/SPICE Console & .vv, Official APT Repos, ISO Size Audit & Deep Audit Fixes)

### Added

- **6-Character Case-Sensitive Disjoint `560×112` PNG CAPTCHA, `120/min` Rate Limit & 10x/15m Lockout (`backend-go/internal/captcha/`, `internal/api/{auth,router}.go`, `src/server/{captcha,auth}.ts`, `server.ts`, `deploy/nginx/sparkve.conf`, `src/components/AuthGate.tsx`):**
  - Switched both Go and TypeScript generators to an **18-character disjoint unambiguous alphabet** (`ADEHMRT`, `bfgnpy`, `23478`: zero duplicate characters, zero case-pair collisions, zero `0/O/1/I/l/5/S/6/9/B/C/G/Q/Z/u/v/w/m` lookalikes). Production Go (`backend-go/internal/captcha/`) renders **`560x112` 2x Retina raster PNGs** (`data:image/png;base64,...`, zero XML `<text>` or vector `<path>`) using Bigelow & Holmes **Go Mono Bold** (`golang.org/x/image v0.49.0`, zero-CGO) with upright high-contrast White/Cyan/Amber glyphs and clean dot/grid background texture; dev harness `src/server/captcha.ts` renders upright bold SVG fallback.
  - Enforced case-sensitive constant-time verification (`subtle.ConstantTimeCompare` / `timingSafeEqual`) with single-use consumption. Wrong answers clear and auto-regenerate the challenge in `AuthGate.tsx`.
  - Added `captchaFailLimiter` (`10` wrong attempts, `15`-minute lock): attempts 1-9 return HTTP `400 INVALID_CAPTCHA` with `attemptsRemaining` (9 down to 1); attempt 10 locks the client IP with HTTP `429 CAPTCHA_LOCKED`, `Retry-After`, and `retryAfterSeconds` (~900s). `AuthGate.tsx` displays a live `MM:SS` countdown, disables submission until expiry, and reads `Retry-After` on refresh `429` responses.
  - Raised `GET /api/auth/captcha` limit from `30/min` to `120/min` (`burst=40 nodelay` in `deploy/nginx/sparkve.conf`, dedicated `captchaRouteLimiter` in `server.ts`, `captcha.NewStore(5m, 8192)` in Go), and set `SPARKVE_TRUSTED_PROXIES=127.0.0.1,::1` on `node1` so quotas apply per real client IP behind Nginx instead of collapsing onto `127.0.0.1`.
- **Login Page Redesign, Two-Line Brand Footer & Zero-Scroll 720p Desktop Fit (`src/components/auth/AuthShowcase.tsx`, `src/components/auth/AuthFooter.tsx`, `src/components/AuthGate.tsx`):**
  - Rebuilt the login stage with inline SVG dotted waves, `useId()`-scoped brand gradient (fixing duplicate-ID fill bug), 2x2 capability cards (`Docker Orchestrator`, `Kubernetes Engine`, `Ceph Distributed Storage`, `KVM & Live Migration`), and removed the unused hero `.webp`.
  - Added a full-width two-line desktop footer aligned flush left (`SPARKVE-HYPERVISOR - ENTERPRISE VIRTUALIZATION CONTROL PLANE` + `HARRY DERTIN SUTISNA ALSYUNDAWY | ALSYUNDAWY IT SOLUTION | COPYLEFT <reversed-C SVG> 2026-<year>. ALL LEFTS RESERVED.`) with 8 `@alsyundawy` social icon buttons aligned flush right (including WhatsApp `https://wa.me/alsyundawy`, no LinkedIn, no `Source`/`Releases` links).
  - Compacted vertical spacing so desktop viewports (`1024x768`, `1280x720`, `1366x768`, `1440x780`, `1440x900`, `1920x1080`, `3840x2160`) render full height with zero scroll and zero clipping in both `env` and `setup` modes.
- **Server & Guest Console Upgrades (`src/utils/terminalSnippets.ts`, `src/components/TerminalView.tsx`, `src/components/InstancesView.tsx`, `backend-go/internal/console/ws_relay.go`, `internal/api/handlers_v090.go`):**
  - Added `src/utils/terminalSnippets.ts` (42 built-in Linux and hypervisor snippets across 7 categories, adapted from `SparkleSFTP` conventions) with `zod`-validated `localStorage` persistence, CRUD, reset defaults, JSON export/import (256 KB / 200-item caps), and control-byte stripping.
  - Added toggleable Snippets Drawer (search, category chips, Insert without Enter, Run with two-step confirm for mutating commands), font size `11-18px`, Copy, sanitized `.txt` Transcript Download, Fullscreen (`Escape` exits), session timer, Paste, and Reconnect to `TerminalView.tsx`.
  - Added `Sec-WebSocket-Protocol: binary` negotiation in `ws_relay.go`, protocol-specific `SPARKVE_{SERIAL,VNC,SPICE}_TARGET` env resolution (falling back to `SPARKVE_CONSOLE_TARGET`), and `GET /api/instances/{id}/console/virt-viewer?kind=spice|vnc` (`vm:operate`, LF-only `.vv` INI attachment, CRLF/port/ID-traversal guards, fail-closed `503 CONSOLE_UNAVAILABLE` when unset).
  - Upgraded `InstancesView.tsx` guest console to accessible `Serial (xterm.js WS)`, `VNC`, and `SPICE` tabs with real `@xterm/xterm` serial attachment, ticket check, and `.vv` download.
- **Official Upstream APT Repository Setup (`deploy/installer/setup-official-repos.sh`, `install-sparkve-debian13.sh`):**
  - Added `setup-official-repos.sh` (`--dry-run` default, `--apply`, `--codename`, `--ceph-release`, `--k8s-minor`, `--components ceph,docker,podman,vagrant,kubernetes`) covering official upstream repos for Ceph (`download.ceph.com`), Docker (`download.docker.com/linux/debian`), Podman (Debian native), Vagrant (`apt.releases.hashicorp.com`, now probed via `curl -fsI`), and Kubernetes (`pkgs.k8s.io/core:/stable:/v1.33/deb/` with `apt-mark hold` and `etcd` conflict warning). Probes Ceph `dists/<codename>/Release` via `curl -fsI` before writing `ceph.list`.
  - Added `--official-repos` flag (incompatible with `--offline`) to `install-sparkve-debian13.sh`.
- **ISO Size Audit (`>1 GiB`), Firmware Profiling & Pipeline Hardening (`.github/workflows/build-iso.yml`, `build-kernel.yml`, `publish-iso-release.yml`, `docs/DEPLOYMENT_GUIDE.md`):**
  - Documented the exact byte breakdown behind the `>1 GiB` ISOs: upstream `debian-13.8.0-amd64-netinst.iso` is `794,820,608` B (`758 MiB`) and `debian-testing-amd64-netinst.iso` is `985,661,440` B (`940 MiB`), already XZ-compressed; `sparkve-nic-firmware` adds `79 MiB` (incl. Radeon/AMDGPU blobs), `linux-image` `32 MiB`, `sparkve-hypervisor` `10.6 MiB`, `linux-headers` `9.5 MiB`, `openzfs` `1.7 MiB`, and `linux-libc-dev` `1.5 MiB`, with `xorriso` extract/repack overhead adding `~194 MiB` (`trixie`) / `~323 MiB` (`forky`).
  - Added `firmware_profile: server-slim | full-amd-gpu` (default `server-slim`, keeping Dell `Rx1x`+ / HPE `Gen7`+ server NIC/storage/microcode firmware and `phanfw.bin`), `iso-size-report.txt`, and `iso-overhead-breakdown.txt` emission.
- **OpenAPI, Parity & Release Scorecard:**
  - Updated `docs/openapi.yaml` to `0.15.0` (`139` unique paths, `164` HTTP operations) adding `/api/instances/{id}/console/virt-viewer`, `560x112` Go Mono Bold PNG / `120/min` CAPTCHA specs, and `429 CAPTCHA_LOCKED` details.
  - Added `docs/dev/PRR_SCORECARD_v0.15.0.md` (preserving `v0.14.{0,1,2,3}.md` untouched). Deleted all `18` prior GitHub Actions runs (`REMAINING_RUNS=0`).

### Changed

- **Fresh-Install Default SuperAdmin Credentials (`98ac8f6`, `backend-go/internal/api/auth.go`, `cmd/sparkved/main.go`, `server.ts`, `src/components/AuthGate.tsx`, `deploy/installer/install-sparkve-debian13.sh`):** Every fresh install (ISO, `.deb`, Standalone, or Cluster) now automatically seeds `admin@sparkve.local` / `sparkve-admin` (`RoleSuperAdmin`, persisted to PostgreSQL/`state.json`) when zero users exist and `SPARKVE_ADMIN_PASSWORD` is unset. Rotate the password after first sign-in; set `SPARKVE_DEV_DEFAULT_LOGIN=0` to disable default seeding or set `SPARKVE_ADMIN_PASSWORD` to override it.
- **2× Retina Go Mono Bold PNG CAPTCHA (`04f764a`, `backend-go/internal/captcha/captcha.go`, `golang.org/x/image v0.49.0`):** Replaced vector `<path>` SVG rendering in production Go `sparkved` with upright crisp `560×112` raster PNG glyphs (`image/png`, zero XML/text/path, White/Cyan/Amber classes) while retaining SVG fallback in the TypeScript dev harness (`server.ts`).

### Fixed

- **Deep Audit Remediation (`v0.15.0` Final Audit):**
  - **TOTP MFA Login & Re-Enrollment Security (`AuthGate.tsx`, `backend-go/internal/api/{auth,handlers_v080,pg_sync}.go`):** Added the missing second-step TOTP/recovery code prompt in `AuthGate.tsx` calling `POST /api/auth/login/mfa`; failed closed (`503 MFA_UNAVAILABLE`) when `matched.MFAEnabled` is true without `SPARKVE_SECRETS_KEY`; required `currentCode` verification before replacing active TOTP enrollment; purged `totpStore` on user delete and `apiTokenLastTouch` on token revoke; guarded `SeedDevDefaultAdmin` and local/MFA login against `state.json` `integrityError`.
  - **Live `.vv` Download Fix (`src/App.tsx`):** Passed `authToken={token}` into `<InstancesView />` so plain INI `virt-viewer` downloads succeed directly against `sparkved` instead of failing JSON parsing.
  - **Go Correctness & Hardening (`backend-go/`):** Fixed `GET /api/observability/sla/live` coverage math to match `RingStore` bucket intervals (`5m`/`30m`/`2h`); fixed `vma/scan` to include `subDir` in `relativePath`; fixed tar hardlink validation in `ct_archive.go` to start depth at archive root (added regression test); logged non-core `HydrateFromDBStrict` read errors; expanded SSRF CIDR blocks (`198.51.100.0/24`, `203.0.113.0/24`, `2002::/16`, `2001:db8::/32`) and rejected empty `env:`/`vault:` `secretRef`; registered all 16 missing routes in `endpointCapabilities`.
  - **Frontend & Dev-Harness Parity (`src/`, `server.ts`):** Stopped infinite SSE reconnects on `401`/`403` (`useEventStream.ts`); debounced SSE-triggered `loadCluster()` refreshes (`300ms` trailing timer in `App.tsx`); fixed `TerminalView.tsx` WS ticket race on unmount; added `remainingAttempts()` to TS `LoginRateLimiter` removing dual-map `captchaFailCounts`; added `POST /api/storages/:id/rbd-images` (`503`) and `integrityError` guard in `server.ts`; added `Escape`/visibility hiding on mobile `Sidebar`, `role="listitem"` on Bell audit rows, `aria-pressed` on instance filters, and `aria-expanded` on Ceph collapsible panels.
  - **ISO / Kernel / Installer Pipeline (`.github/workflows/`, `deploy/`):** Fixed `firmware_profile` to toggle `amdgpu`/`radeon` plus broken-symlink cleanup and subdir size report; fixed `forky` + `zabbly-7.3-lts` fallback wiring; excluded `linux-libc-dev` (and `linux-headers` unless `include_dkms=true`) from `pool/sparkve/`; removed unused `xorriso` from offline-pool container; switched `md5sum.txt` to NUL-safe `xargs -0`; rejected `Empty` in `fdisk` check; updated `publish-iso-release.yml` default tag to `v0.15.0-iso` and added manifest/report artifacts; enforced OpenZFS SHA-256 verification and stripped leading `v` from DKMS `Version:` in `build-kernel.yml`; fixed `sha256sum -c` CWD and restarted `libvirtd*.socket` in `install-sparkve-debian13.sh`; added `kvm` group in `build-deb.sh`; added Cosign certificate identity/issuer flags in `verify-release.sh`; updated `docs/manual/02-installation-and-iso.md`.
- **Cross-Track CAPTCHA Lockout Parity (`server.ts`, `src/components/AuthGate.tsx`):** Unified `retryAfterSeconds` field across Go and TypeScript `429 CAPTCHA_LOCKED` payloads (avoiding double-charging `loginLimiter` on invalid CAPTCHA) and updated `src/server/server.test.ts` to assert `6`-char CAPTCHA, `attemptsRemaining: 9`, `429 CAPTCHA_LOCKED` lockout, and fail-closed `503` on `/console/virt-viewer`.

### Verified (`v0.15.0`)

- **VM (`build-vm`):** `tsc --noEmit` (`0`), `npm test` (TS suite), `vite build`, `gofmt`, `go vet ./...`, `go test -race -count=1 ./...`, static zero-CGO `-tags embedui` binaries built (`sparkved`, `sparkved-helper`, `sparkve-cli v0.15.0`), Playwright desktop 720p zero-scroll & 13-viewport overflow checks (`OVERFLOW_FAILURES=0`, `BROWSER_ERRORS=0`).
- **Live Cluster (`node3 -> node2 -> node1`):** Rolled out `sparkved`, `sparkved-helper`, and `sparkve-cli v0.15.0` (`NEW_AA=0`, `FAILED_UNITS=0`, `SPARKVE_TRUSTED_PROXIES=127.0.0.1,::1`, Nginx `120r/m burst=40 nodelay`, `HTTPS_CAPTCHA_BURST_40=40/40`, `PNG_560x112 image/png NO_SVG`, `ENV_ADMIN_PW_SET=NO`, `PG_USERS=default-superadmin|admin@sparkve.local|SuperAdmin|active`, `PW_MATCH=MATCH`, `HTTPS_HEALTH=healthy 0.15.0 True`, `FED_NODES=3`, `INDEX_CC=cache-control: no-store`).

## [0.14.3] — 2027-01-02 (Live Helper Executors, AppArmor Enforce Profiles, Host CLIs & 3-Node `7.3.11-sparkve-alsyundawy` Kernel Rollout)

### Added

- **All 6 Privileged `sparkved-helper` Executors Implemented (`backend-go/cmd/sparkved-helper/`):**
  - Replaced remaining `NOT_CONFIGURED` stubs in `handlers.go` with strict argv-only executors (zero shell, `os.OpenRoot`, `SPARKVE_HELPER_ENABLE_APPLY=1` opt-in): `sdn.apply` (`ovs` subcommand allowlist, `frr` `vtysh -C -f`, `wireguard` `0600` + hook rejection, `dnsmasq --test -C`), `lxc.exec` (`start`/`stop`/`freeze`/`unfreeze`/`snapshot`/`info`), `lxc.usernsexec` (shell/interpreter blocklist), `virtv2v.run` (URI scheme allowlist + `--print-source` dry-run), `storage.mount` (target root confinement + `nosuid,nodev` + `suid`/`dev` rejection + `--fake` dry-run), and `apt.apply` (`update`/`upgrade`/`install` + `-s` simulate). Added `TestNewHelperExecutorsSecurityGuards`.
- **Systemd Env Drop-In & Hardened AppArmor `enforce` Profiles (`deploy/`):**
  - Added `EnvironmentFile=-/etc/sparkve/sparkved-helper.env` to `deploy/systemd/sparkved-helper.service`.
  - Updated `deploy/apparmor/usr.local.bin.sparkved` and `deploy/apparmor/usr.local.bin.sparkved-helper` based on live kernel audit denials (`/run/sparkve-helper/ rw`, `/run/lxc/**`, `/run/mount/**`, `/var/tmp/network/**`, `/usr/share/{apt,dpkg,ifupdown2,iproute2}/`, `/etc/{frr,dpkg,machine-id,network/if-*.d}/`, `userns`, `/proc/[0-9]*/{uid_map,gid_map,setgroups}`, `/usr/bin/env ix`, `/usr/bin/python3* ix`, `/usr/lib/apt/methods/* ix`, `/usr/bin/{gpgv,sqv,id,ischroot} ix`, `corosync-cmapctl`, `journalctl`, `qemu-system-x86_64`). Both profiles run in **`enforce`** mode on all 3 nodes with `APPARMOR_ZERO_DENIALS_POSTBOOT`.
- **Bare-Metal Dell `Rx1x`+ & HPE `Gen7`+ Driver Coverage (`8fb347e`, `252974c`):**
  - Enabled storage/HBA (`FUSION`, `FUSION_SAS`, `FUSION_SPI`, `MEGARAID_SAS`, `SCSI_MPT3SAS`, `SCSI_HPSA`, `SCSI_SMARTPQI`, `SCSI_ISCI`, `SCSI_AACRAID`, `SCSI_QLA_FC`, `SCSI_LPFC`, `VMD`, `MD_RAID{0,1,10,456}`, `DM_RAID`, `BLK_DEV_INTEGRITY`, `CRC_T10DIF`), NIC/SR-IOV (`BNX2`, `BNX2X`, `BNX2X_SRIOV`, `BNXT`, `TIGON3` + HWMON, `QLCNIC`, `NETXEN_NIC`, `BE2NET`, `QED`, `QEDE`, `QED_SRIOV`, `MLX4_EN`, `MLX5_CORE`, `PCI_IOV`), IPMI/platform (`IPMI_*`, `HP_ILO`, `HP_WATCHDOG`, `DCDBAS`, `DELL_SMBIOS_{SMM,WMI}`, `DELL_RBU`, `DELL_WMI`, `I6300ESB_WDT`, `ITCO_WDT`), RAS/EDAC/thermal (`EDAC_*`, `SENSORS_{CORETEMP,K10TEMP}`, `X86_PKG_TEMP_THERMAL`, `POWERCAP`, `INTEL_RAPL`), GPU (`DRM_{RADEON,AMDGPU,NOUVEAU}`), and compressed firmware loading (`FW_LOADER_COMPRESS_{XZ,ZSTD}`) plus Kconfig parent switches (`X86_PLATFORM_DEVICES`, `X86_PLATFORM_DRIVERS_{DELL,HP}`, `ACPI_WMI`, `RAS`, `MEMORY_FAILURE`) in `.github/workflows/build-kernel.yml`, and bundled `phanfw.bin` in `.github/workflows/build-iso.yml`.

### Fixed

- **Custom Kernel `7.3.11-sparkve-alsyundawy` Critical Driver, LSM, UEFI Console & Partition Fixes (`.github/workflows/build-kernel.yml`):**
  - Enabled `CONFIG_VMWARE_PVSCSI`, container/SDN/storage/nftables modules, `CONFIG_SECURITY_APPARMOR` / `SECURITYFS` / `SECURITY_YAMA` / `SECCOMP_FILTER` / `CFS_BANDWIDTH` / `BRIDGE_VLAN_FILTERING` (`build-iso.yml` run `53245310026`, `7/7` `success`, legacy `v0.14.3-iso.1`, `15` assets).
  - Published clean **`v0.14.3-iso`** release (`build-iso.yml` run `53275632897`, `da867d7`, `7/7` `success`, `22` assets, `Latest`, `SHA256SUMS.txt` + keyless Sigstore Cosign `SHA256SUMS.txt.bundle`) for both Debian `13` (`trixie`) and Debian `14` (`forky`), including hybrid BIOS/UEFI `.iso`, high-compression `.iso.tar.xz` (`xz -9 -T0`, `xz -t` verified), raw hybrid `.img` & `.img.xz` (`dd` / BalenaEtcher, `fdisk -l` + QEMU BIOS/UEFI raw-disk smoke verified), control-plane `.deb`, custom `7.3.11-sparkve-alsyundawy` kernel, and OpenZFS `2.4.5` modules (`sparkve-nic-firmware` `20261224` embedded in offline pool).
  - Fixed frozen UEFI boot screen (`Loading initial ramdisk ... _`) by enabling `CONFIG_FB`, `FB_CORE`, `FB_DEVICE`, `FB_EFI`, `FB_VESA`, `FB_SIMPLE`, `FRAMEBUFFER_CONSOLE`, `FRAMEBUFFER_CONSOLE_DETECT_PRIMARY`, `DRM`, `DRM_FBDEV_EMULATION`, `DRM_SIMPLEDRM`, `DRM_VMWGFX`, `DRM_BOCHS`, `DRM_QXL`, `DRM_AST`, `DRM_MGAG200`, and `SERIAL_8250_CONSOLE` (`1f26abf`).
  - Explicitly enabled and asserted `CONFIG_PARTITION_ADVANCED`, `MSDOS_PARTITION` (MBR), `EFI_PARTITION` (GPT), `EFI`/`EFI_STUB`/`EFIVAR_FS` (UEFI), `BLK_DEV_INITRD`/`RD_GZIP`/`RD_ZSTD`, and `MICROCODE`, with full missing-symbol reporting after `olddefconfig` (`c0e0cd2`, `252974c`). Rebuilt `trixie` via `build-kernel.yml` run `53262739565` (`success`).
- **Least-Privilege Peer Telemetry Auth (`3fcdaf9`, `backend-go/cmd/sparkved/main.go`, `main_test.go`):**
  - Extracted `registerEnvTokens(store)` so `SPARKVE_CLUSTER_TOKEN` is registered with least-privilege `models.RoleAuditor` (`len >= 16`), fixing peer `GET /api/telemetry?local=1` `HTTP 401` while mutating `POST` requests return `HTTP 403`. Added `TestRegisterEnvTokensClusterPeerLeastPrivilege`.
- **Fresh-Deploy SuperAdmin Bootstrap UX, Standalone Guide & Installer Hardening (`backend-go/`, `src/components/AuthGate.tsx`, `deploy/installer/`, `docs/`):**
  - Added `Store.AuthBootstrapStatus()` and explicit startup logs in `cmd/sparkved/main.go` explaining whether `SPARKVE_ADMIN_PASSWORD` is active or One-Time First-Run Setup is required (while keeping dev default `admin@sparkve.local` / `sparkve-admin` strictly disabled under `SPARKVE_ENV=production` for `CWE-798`/`CWE-1188` safety). Added `TestAuthBootstrapStatus`.
  - Updated `src/components/AuthGate.tsx` to guide operators on both first-run setup and retrieving `SPARKVE_ADMIN_PASSWORD` from `/etc/sparkve/sparkved.env`.
  - Updated `deploy/installer/install-sparkve-debian13.sh` to install `libvirtd{,-ro}.socket.d/10-sparkve-perms.conf` (`0660 root:libvirt`) automatically and print post-install SuperAdmin bootstrap instructions.
  - Added a complete **Standalone Single-Node Installation (Debian 13 / 14)** section (`SPARKVE_MODE=standalone`, no Corosync/etcd/Ceph) to `docs/DEPLOYMENT_GUIDE.md`, promoted **First-Time SuperAdmin Login & Installation Modes** in `README.md` / `README.id.md`, and cleared stale `NOT_CONFIGURED` lines in `docs/manual/01-architecture-and-modes.md` and `TODO.md`.
- **Dependabot Ecosystem Config & Secretlint/CodeQL Clean (`11f37b0`, `.github/dependabot.yml`, `docs/DEPLOYMENT_GUIDE.md`):**
  - Switched `package-ecosystem` from `"npm"` to `"bun"` to match `bun.lock` as the sole JS lockfile (`3/3` Dependabot runs `success`). Replaced URI placeholder in `DEPLOYMENT_GUIDE.md` with `<POSTGRES_DSN_GENERATED_ON_HOST>` (`MegaLinter v10` `53271237172` `success`); dismissed false-positive CodeQL Alert `#1` on `computeAuditHash` (`CODEQL_OPEN_ALERTS=0`).
- **Sanitized Clean Public History (`8f24c14`, tag `v0.14.3-clean`):**
  - Replaced real infrastructure hostnames and IPs across tracked docs, code defaults, and test fixtures with RFC 5737 / RFC 1918 / RFC 2606 dummy values (`node1`–`node3.example.com`, `sparkve.example.com`, `10.200.0.96/28`, `203.0.113.10`–`12`). Legacy releases remain archived privately.

### Verified (`v0.14.3`)

- **VM (`build-vm`):** `tsc --noEmit` (`0`), `npm test` (`41/41`), `vite build` (`1.64s`), `bun audit` (`0 / 280`), `gofmt` (`ok`), `go vet` (`0`), `go test -race -count=1 ./...` (`68/68` test pkgs, incl. `TestRegisterEnvTokensClusterPeerLeastPrivilege`), `golangci-lint` (`0`), `gosec` (`0`), `govulncheck` (`0`).
- **Playwright Gallery & Responsive Matrix:** `30` refreshed `v0.14.3` RFC 5737/3849-redacted PNGs, `INDEX_CACHE_CONTROL=no-store`, `ROTATE_45_COUNT_OVERVIEW=0`, `HARDWARE_NA_BADGE_COUNT=4`, `BUILTIN_BADGE_COUNT=2`, `AUTH_LCP_MS=368`, `OVERFLOW_FAILURES=0` across `13` viewports + horizontal Terminal (`852×393`), `BROWSER_ERRORS=0`.
- **Greenfield 3-Node UEFI Cluster (`node3 → node2 → node1`, `256/512/512`):**
  - Provisioned fresh cloned UEFI nodes with unique `machine-id`, SSH host keys, `systemd-creds`, regenerated libvirt encryption key, ordered `/etc/hosts`, `ifupdown2` (`IFRELOAD_DRY=OK`), `-net.ipv6.conf.*` sysctl (`SYSCTL_V6_ERR=0`, `IP6=0`), `AddressFamily inet`, and `LXC_IPV6_ENABLE="false"`.
  - Installed `7.3.11-sparkve-alsyundawy` (`build-kernel.yml` run `53262739565`, `BAREMETAL_SYM_CHECK_BAD=0`, `MISS_MOD=0` across `43/43` modules, `initramfs` includes microcode + `vmw_pvscsi`/`vmxnet3`/`megaraid_sas`/`mpt3sas`/`mptsas`/`hpsa`/`smartpqi`) + MOK-signed OpenZFS `2.4.5` (`508G ONLINE` per node; `7.3.11-zabbly+` kept as fallback).
  - Hardened `/etc/systemd/system/libvirtd{,-ro}.socket.d/10-sparkve-perms.conf` (`0660 root:libvirt`, `CVE-2026-15268`), `/etc/corosync/uidgid.d/sparkve`, `/etc/apparmor.d/local/usr.sbin.libvirtd` (`ptrace (read) peer=/usr/local/bin/sparkved`), `/dev/zfs rw` + `/sys/module/zfs/** r` + `/proc/sys/kernel/spl/hostid r` + `/etc/hostid r` in `deploy/apparmor/usr.local.bin.sparkved` (fixes `zpool list` AppArmor denial under non-root `sparkved`), and Ceph `auth_allow_insecure_global_id_reclaim=false`.
  - Passed **`18/18` live helper RPC checks (`HELPER_SMOKE_FAILS=0`)** on all 3 nodes under AppArmor **`enforce`** (`0` denials), `federated /api/telemetry` `3/3` nodes (`HTTP 200`), mutating `POST` with cluster token `HTTP 403`, Corosync `3/3`, `etcd 3/3`, Ceph `3` MON / `3` MGR / `3` OSD (`32 active+clean`, `1.5 TiB`), PG `17.12` (`0001`–`0004`), `0` failed systemd units, Nginx IPv4-only + Let's Encrypt TLS (`cache-control: no-store`), and `https://sparkve.example.com/api/health` returning `0.14.3` / `healthy`.
  - Verified Ceph `trixie` upstream empirically: `debian-squid/trixie` and `debian-tentacle/trixie` return HTTP `404` while `debian-umbrella/trixie` (`21.2.2`) returns HTTP `200`; skipping Reef `18.2` directly to Umbrella `21.2` remains unsupported and tracked as `EXTERNAL_GATE` in `docs/dev/PRR_SCORECARD_v0.14.3.md`.

## [0.14.2] — 2027-01-02 (Typed Helper Executors, SWTPM Package, Live Force-Unlock, Priority Shedding, SSE WriteTimeout Fix, ConfirmButton/ARIA Tablists & Fresh Cluster Ops Tabs)

### Added

- **Go Control Plane, Typed Helper & CLI (`backend-go/`):**
  - Replaced stub handler in `cmd/sparkved-helper/handlers.go` with pure-Go `vma.extract` (via `internal/vma` + `os.OpenRoot`), `SPARKVE_HELPER_ENABLE_APPLY=1`-gated `network.apply` (`ifreload -a -n` + `netapply.BuildDeadManRollbackArgs`) and `firewall.apply` (`nft -c -f` + `firewall.BuildDeadManRollbackArgs`), and strict typed decoders (`DisallowUnknownFields`, allowlists, `/tmp` rejection, returning `APPLY_DISABLED`/`BINARY_MISSING`/`NOT_CONFIGURED`) for `sdn.apply`, `lxc.exec`, `lxc.usernsexec`, `virtv2v.run`, `storage.mount`, and `apt.apply`.
  - Added `POST /api/backups/swtpm/package` (`internal/api/handlers_backups.go`, `os.OpenRoot` confinement, `dryRun: true` default, `SPKVBKP2` envelope encryption with `(*Keyring).DeriveSubkey` HKDF-SHA256 domain separation) and `POST /api/cluster/locks/force-unlock` (`internal/api/handlers_enterprise.go`, `RoleSuperAdmin` guard, atomic PG `DELETE ... RETURNING` in `internal/db/entities_v140.go`), plus live remote execution in `sparkve-cli lock force-unlock`.
  - Added `internal/api/priority_limit.go` (`PriorityLimiter` non-blocking concurrency cap via `SPARKVE_BULK_MAX_CONCURRENT`, reserving `/api/health`, `/api/metrics`, fencing, and maintenance endpoints while shedding saturated bulk routes with HTTP `503 LOAD_SHED_BULK` + `Retry-After: 2`).
  - Added pure-Go `internal/vma` header inspection into `POST /api/integrations/proxmox/vma/import`, exported `NewPinnedProbeHTTPClient`, and added `ResolveGuestCPUXML()` (`x86-64-v2-AES` cluster default via `SPARKVE_CPU_MODE` / `SPARKVE_MODE`) in `internal/hypervisor/libvirt.go` and `internal/winprofile/domain_xml.go`.
- **Frontend Confirmations, Keyboard A11y & Dev Harness (`src/`, `server.ts`):**
  - Replaced single-click `<Trash2>` deletes with two-step `ConfirmButton` across `FirewallView`, `SnapshotsView`, `NetworksView`, `StorageImagesView`, `CephManagementView`, `OrchestratorView`, `MigrationView`, `VMwareView`, and `ProxmoxView`, and added empty states in `NetworksView` and `StorageImagesView`.
  - Added `src/utils/tabKeyboard.ts` (`ArrowLeft`/`ArrowRight`/`Home`/`End` roving focus) and upgraded `role="tablist"`/`tabpanel` ARIA semantics across `ClusterHAView`, `ClusterOpsView`, `ReportsView`, `BackupsView`, `StorageImagesView`, `OrchestratorView`, `MigrationView`, `VMwareView`, and `ProxmoxView`.
  - Replaced bare `animate-spin` with `motion-safe:animate-spin`, added `scope="col"` headers, raised `Sidebar`/`App` contrast, cleaned stale version strings in `RBACSettingsView`, and registered `/api/backups/swtpm/package` and `/api/cluster/locks/force-unlock` in `server.ts` `ENDPOINT_CAPABILITIES` (honest `503` dev-harness handlers).
- **OpenAPI, Manuals, Deploy & PRR (`docs/`, `deploy/`):**
  - Synced `docs/openapi.yaml` (`0.14.2`, `138` paths / `163` ops / `0` dup `operationId`), `deploy/ansible/playbook.yml`, `deploy/observability/prometheus.yml`, `docs/manual/{README,01,06,07,08,10}` (fixed stale `16g` -> `512m` upload cap in `07`/`08`), `docs/DEPLOYMENT_GUIDE.md`, living `docs/SPARKVE_*.md` & root docs, and added `docs/dev/PRR_SCORECARD_v0.14.2.md`.

### Fixed

- **SSE `WriteTimeout` Unwrap Bug (`backend-go/cmd/sparkved/main.go`, `main_test.go`):** Added `Unwrap() http.ResponseWriter` to both `statusRecorder` and `hijackTracker` so `http.NewResponseController(w).SetWriteDeadline(time.Time{})` clears the `30s` `WriteTimeout` on `GET /api/events` instead of dropping every live SSE stream at `30.001s` with `net::ERR_INCOMPLETE_CHUNKED_ENCODING`. Added regression test `TestResponseControllerUnwrapsForSSEWriteDeadline`.
- **SPA Shell `Cache-Control` (`backend-go/cmd/sparkved/main.go`, `main_test.go`):** Added explicit `Cache-Control: no-store` on `index.html` responses (previously only present on the unreachable fallback branch), preventing browsers from serving stale cached shells after control-plane upgrades while keeping `public, max-age=31536000, immutable` on content-hashed `/assets/*` bundles.

### Verified (`v0.14.2`)

- **VM (`build-vm`):** `tsc --noEmit` (`0`), `npm test` (`41/41`), `vite build` (`1.56s`), `bun audit` (`0 / 280`), `gofmt` (`ok`), `go vet` (`0`), `go test -race -count=1 ./...` (`68/68` test pkgs + `TestResponseControllerUnwrapsForSSEWriteDeadline` `-race` `ok`; `2` pkgs without test files: `helperproto`, `models`), `golangci-lint` (`0 issues`), `gosec` (`0`), `govulncheck` (`0`), and `vm-exec.sh lint` (`0` across all `27` Track 3 docs/deploy files).
- **Playwright Gallery & Responsive Matrix:** `30` refreshed `v0.14.2` RFC 5737/3849-redacted PNGs (`docs/screenshots/`), `INDEX_CACHE_CONTROL=no-store`, `ROTATE_45_COUNT_OVERVIEW=0`, `HARDWARE_NA_BADGE_COUNT=4`, `BUILTIN_BADGE_COUNT=2`, `AUTH_LCP_MS=380`, `TAB_CHECK` green on both `ClusterHAView` and `ClusterOpsView` `Telemetry`/`Analytics` tabs, **`BROWSER_ERRORS=0`**, **`OVERFLOW_FAILURES=0`** across `13` viewports (`360×800`–`3840×2160`) + horizontal Terminal (`852×393`).

## [0.14.1] — 2027-01-02 (Deep PRR Audit Remediation: PG Sync, TOTP Keyring, SLA v2 Metrics/Archive, nftables PMTUD, Tiered Capabilities, Responsive VGA–4K UI & Debian 13/14 Installer)

### Fixed & Hardened

- **Go Control Plane, Auth & Durable PostgreSQL (`backend-go/`, 29 files):**
  - Wired fail-closed `syncCriticalPG` (with rollback) on `setup`, `login`, `login/mfa`, `logout`, `users` create/delete, `tokens/{id}` revoke, and TOTP `enroll`/`confirm`/`disable` (plus `DeleteUser` / `DeleteTOTPEnrollment` in `internal/db/entities_v140.go`), closing the CWE-613 revoked-token resurrection gap on PG restarts; wired `enqueuePGLocked` across `ipPools`, `images`, `ciTpls`, `orchestrators`, `cephPlans`, and `desiredVMs`.
  - Wired `keyringTOTPEnvelope` (AES-256-GCM via `secrets.Keyring`) and `totpStore.SetPersistence` during `HydrateFromDBStrict` (initializing `secrets.NewKeyringFromEnv()` in `cmd/sparkved/main.go`).
  - Wired append-only `InsertSLAReport` / `ListSLAReports` in `handleSLAReports{List,Create}`, added `BurnRate3d` (`sparkve_sla_burn_rate_3d`) + 4,320-slot 1-minute UTC control-plane SLA ring populating `Snapshot.SLA` only when real samples exist.
  - Replaced inline nftables builder in `GET /api/firewall/nftables-config` with `firewall.Render(...)` (emitting `bridge sparkve_firewall_guests`, conntrack baseline, ICMPv4 `frag-needed`, ICMPv6 `packet-too-big`) and added `BuildDeadManRollbackArgs` / `BuildDeadManRollbackCancelArgs` helpers.
  - Defaulted `db.VerifySchemaVersion` strict in `SPARKVE_ENV=production`; replaced hardcoded `"clusterName":"standalone-local"` with `disc.Hostname`; added explicit `"signatureVerified": false` on `POST /api/auth/saml/validate`; re-exported `ca.crl.pem` via `pki.RootCA.ExportX509CRL` on CA revoke; added `dir.Sync()` after `state.json` rename, deterministic oldest-entry eviction in `LoginRateLimiter.pruneLocked`, `maxSessions` enforcement on append, `ErrPostHijack` sentinel in `ws_relay.go`, `/bin/bash`-only `pty_relay.go` shell resolution, `inspect-ct` compression mismatch `400`, `root.Lstat` checks, `os.Chown` fail-fast in `sparkved-helper`, caller `ctx` propagation in `cluster_telemetry.go`, and sanitized `handlers_v080.go` log (`#nosec G706`).
  - Added `TierHardware` in `internal/agent/discovery.go` (`ipmi`, `tpm` with `/dev/tpm0` fallback, `uefi`, `iommu`), reported `vma` as `Available: true` (`builtin:internal/vma` when CLI absent), clarified `postgresql` probe reason, and updated stale `endpointCapabilities` notes.
- **Frontend SPA, Host Capabilities UI, Responsive Layout & `server.ts` (30 files):**
  - Restricted `server.ts` dev default SuperAdmin seed strictly to loopback binds or `SPARKVE_DEV_DEFAULT_LOGIN === '1'`; aligned `clusterName` and `ENDPOINT_CAPABILITIES` (`/api/auth/captcha`, `POST /api/storages/:id/rbd-images`).
  - Fixed `InstancesView` VM Details form wipe on 5s telemetry polls (`initializedVmIdRef` + `dirtyRef`), added `max-h-[90dvh] overflow-y-auto` (+ backdrop close) across all 11 modals, moved `TerminalView` imports above helpers, stripped C1 controls (`0x80–0x9f`), and changed terminal height to `h-[clamp(220px,55dvh,500px)]`.
  - Created shared `src/utils/subsystemTier.ts` (`Hardware N/A`, `Optional · Not Installed`, `Standalone / Offline`, `Built-in` VMA, `JSON Fallback`) reused across `OverviewView`, `CephMonitorView`, `VMwareView`, `ProxmoxView`, and `ClusterOpsView`.
  - Added per-view `<ErrorBoundary key={section} inline>`, HTTP `404` retry stop in `useEventStream`, `sessionGenRef` / `401` poll guards, `handleCreateRbd` refresh, strict `WIDGETS_KEY` validation, `grid-cols-1 sm:grid-cols-2` across 9 views, `safe-area-inset-*`, Bell `role="menu"`, focus rings, `Sidebar` contrast fix, CSP-safe non-blocking Google Fonts (`data-deferred-style` + `src/main.tsx`), and explicit `240×64` CAPTCHA dimensions.
- **Deploy, CI, OpenAPI, PRR & Docs (29 files):**
  - Added `runbook:` deep-links on all `26/29` remaining alerts (`29/29` linked to `docs/manual/`), lowered `nginx` upload limit to `512m` + `ipv6.disable=1` comments, added `CPUQuota=` + `sparkve-failure-notify@.service` + `OnFailure=`, packaged examples in `build-deb.sh`, extended `install-sparkve-debian13.sh` & `playbook.yml` for Debian `13`/`14` + `sparkved-helper` + OOM/backup staging, added `--require-signature` to `verify-release.sh`, switched `ci.yml` version to dynamic `package.json`, added OpenZFS/firmware SHA-256 verification + QEMU non-empty log assertions, synced `openapi.yaml` & living docs to `0.14.1`, and added `docs/dev/PRR_SCORECARD_v0.14.1.md`.

### Verified (`v0.14.1`)

- **VM (`build-vm`):** `tsc --noEmit` (`0`), `npm test` (`41/41`), `vite build` (`1.46s`), `bun audit` (`0`), `gofmt` (`ok`), `go vet` (`0`), `go test -race -count=1 ./...` (`69/69` test pkgs), `golangci-lint` (`0`), `gosec` (`0`), `govulncheck` (`0`), `actionlint` / `yamllint` / `shellcheck` / `shfmt` / `markdownlint-cli2` (`0`), and `sparkve-hypervisor_0.14.1_amd64.deb` built with `sparkved-helper`.
- **Playwright Gallery & Responsive Matrix:** `30` refreshed `v0.14.1` RFC 5737/3849-redacted PNGs (`docs/screenshots/`), `ROTATE_45_COUNT_OVERVIEW=0`, `HARDWARE_NA_BADGE_COUNT=4`, `AUTH_LCP_MS=300`, `BROWSER_ERRORS=0`, **`OVERFLOW_FAILURES=0`** across `13` viewports (`360×800` Galaxy S25/S26/Xiaomi/POCO through `3840×2160` 4K) + landscape Terminal (`852×393`).
- **Post-Tag `v0.14.1` Release Automation & Cluster Ops Tabs (`main` @ `e6d3ec0`, companion release `v0.14.1-iso.1`):**
  - Added `.github/workflows/publish-iso-release.yml` (draft-first creation → cloud upload of `.deb`/`.tar.xz`/`.iso` `< 1.9 GiB` + `SHA256SUMS.txt` → atomic publish compatible with GitHub Immutable Releases) and `publish_release` / `release_tag` inputs in `.github/workflows/build-iso.yml`.
  - Added keyless Sigstore `cosign sign-blob` (`v3.1.5` via `sigstore/cosign-installer@v4.1.4`, `id-token: write` scoped to `go-daemon`) generating `SHA256SUMS.txt.bundle` (`11K`) in `.github/workflows/ci.yml`.
  - Mounted the 4 cluster ops analytics tabs (`ClusterTelemetryTab`, `ClusterAnalyticsTab`, `ClusterOpsTelemetryTab`, `ClusterOpsAnalyticsTab`) into `ClusterHAView` and `ClusterOpsView` (passing `token` and `dark` from `src/App.tsx`).
  - Verified green on `e6d3ec0`: CI (`53229239587`), MegaLinter v10 (`53229239595`), CodeQL (`53229239637`, `0` open alerts), and `publish-iso-release` (`53229265542`) publishing **`v0.14.1-iso.1`** (`15` assets including both `sparkve-debian-trixie-v0.14.0-amd64.iso` and `sparkve-debian-forky-v0.14.0-amd64.iso`).

## [0.14.0] — 2027-01-02 (Privilege Separation, PG 0004, Dual-Plane SLA v2, 9/9 Ops Analytics, SPKVBKP2, Flat Enterprise UI, G.4/G.6/PRR & ISO/Kernel CI)

### Added

- **PostgreSQL 17+ Migration `0004` & Secrets KEK (`migrations/0004_enterprise_iam_and_tasks.{sql,down.sql}`, `internal/secrets/`, `internal/db/{failover,entities_v140,stats}.go`, `deploy/backup/sparkve-pg-backup.{sh,service,timer}`):**
  - Added monthly range-partitioned `metric_rollups_{5m,1h,1d}` with composite PK `(scope, entity_id, metric_name, schema_version, bucket_ts)`, `DEFAULT` partition, BRIN indexes, `sla_targets`, non-retroactive `maintenance_windows`, `sla_incidents`, immutable `sla_reports` (`sparkve_forbid_immutable_mutation()`), `api_tokens.scopes`, `totp_enrollments`, `webauthn_credentials`, `tasks`, `resource_locks`, `replication_jobs`, `vmid_seq`, and widened storage/backup constraints (`vmdk`, `cifs/smb/btrfs/s3/pbs`, `pigz/lzo/none`).
  - Added AES-256-GCM + HKDF envelope keyring (`SPARKVE_SECRETS_KEY`, refusing reuse of `SPARKVE_STATE_HMAC_KEY`), optional OpenBao/Vault KV v2 SSRF-guarded client (`internal/secrets/openbao.go`), multi-host `target_session_attrs=read-write` DSN normalization, backoff retry (`crypto/rand` jitter), fail-closed `VerifySchemaVersion`, and `pg_stat_*` read-only internals queries.
- **Privilege Separation (`cmd/sparkved-helper/`, `internal/helper{proto,client}/`, `internal/sdnotify/`, `internal/ksm/`, `internal/lxc/confinement.go`, `deploy/apparmor/`, `deploy/systemd/`):**
  - Added root `sparkved-helper` daemon over isolated `/run/sparkve-helper/helper.sock` (`0750`/`0660 root:sparkve`) with `SO_PEERCRED` peer auth, strict JSON allowlist RPC (`DisallowUnknownFields`), GET-only Docker/Podman socket probe (`Config.Env` stripped), Vagrant allowlist, `ceph.rbd` (incl. `scrub`), 5m TTL `smart.probe`, `systemd.failed_units`, `backup.file_browse`, and adaptive `ksm.set`.
  - Added pure-Go `internal/sdnotify` wired into `cmd/sparkved/main.go` (`Type=notify`, `WatchdogSec=30s`, `AF_INET6` preserved, `ceph` group removed from `sparkved.service`, `/etc/ceph/** r` removed from `usr.local.bin.sparkved`), plus `internal/lxc` X9 mount confinement (`os.OpenRoot`, forbidding writable `/sys`/`/proc`).
- **9/9 `OPERATIONS` Telemetry & Analytics Modules, Observability & SLA v2 (`internal/opsanalytics/**`, `internal/observability/sla.go`, `internal/metrics/prometheus.go`, `internal/alerts/`, `internal/support/`, `internal/analytics/`, `internal/chaos/soak.go`, `deploy/observability/`, `src/utils/{lttb,pdfExport,ops-analytics/**}`, `src/components/ops-analytics/**`):**
  - Implemented `internal/opsanalytics/contract.go` + 9 disjoint domain collectors & analyzers (`cluster`, `cluster-ops`, `docker`, `podman`, `vagrant`, `kubernetes`, `migration`, `vmware`, `proxmox`) wired to `/api/ops/summary` and `/api/ops/{domain}/{telemetry,analytics}` with fail-closed `503`/`unavailable`/`standalone_na`, plus matching strict Zod v4 TS helpers & lazy Recharts panels.
  - Upgraded `internal/observability/sla.go` to Dual-Plane SLA v2 (calendar window, interval union merge, `Raw` vs `SLA-Adjusted`, `1h+5m`/`6h+30m`/`3d+6h` burn rates normalized to 30d rolling, `INSUFFICIENT_DATA` `<95%`, canonical JSON SHA-256 fingerprint, safe `postmortem_ref`) and `src/utils/pdfExport.ts` with executive SLA PDF export.
  - Expanded Prometheus exporter `19 → 108` metric families (low-cardinality allowlist + `5,000` series cap), alert rules `5 → 28`, Grafana dashboard `6 → 42` entries (`36` panels + `6` rows), added anti-flap `internal/alerts/`, redacted `.tar.gz` `internal/support/`, `internal/analytics/` (`forecast`, clean-room TOPSIS `crs`, `contention` N+k evacuation, `rootcause`, `rightsizing`, `showback`), bounded `internal/chaos/soak.go`, and `internal/api/http_latency.go`.
- **Storage, `SPKVBKP2`, Migration, VMA/OVA/KVM, IAM, CLI & Quality/ISO CI (`internal/{backup,storage,migrate,vmops,vma,vmimport,kvm,webauthn,rbac,fence,cluster}/`, `cmd/sparkve-cli/`, `deploy/{patroni,keepalived,etcd,ups,zfs,chrony,sysctl,apt,kdump,fail2ban,corosync,kernel}/`, `.github/workflows/build-{iso,kernel}.yml`, `docs/{manual,dev}/`):**
  - Added `SPKVBKP2` streaming chunked envelope (`SPKVBKP1` read-compat) + ISO-week `SimulatePrune`, Proxmox-style `internal/storage/` validator & non-destructive probe, `VIR_MIGRATE_TLS` migration params, `vmops` `vmdk` import-only guard + QMP hotplug builders, pure-Go `VMAE` decoder, DSP0243 anti-XXE OVA validator, Linux `/dev/kvm` ioctl probe, `internal/webauthn/` bare-domain `RPID`, `internal/rbac/scope.go`, `internal/fence/ops_gates.go` (G.6 #2/#8/#9), `internal/cluster/{tls,version}.go`, `sparkve-cli {support-bundle,cluster promote}`, `G.4`/`G.6` host config templates, Debian 13/14 `build-iso.yml` & `build-kernel.yml`, `trunk.yaml`, `sonar-project.properties`, `playwright.config.ts`, `tsconfig.json` (`allowJs: false`), 16-chapter `docs/manual/`, and `docs/dev/PRR_SCORECARD_v0.14.0.md`.

### Changed & Fixed

- **Wave 0–3 Hardening & UI Redesign:** fixed `internal/backup` digest/ISO-week GFS (`B1`), `netapply/tx.go` backup path & `os.OpenRoot` (`B4`), `internal/pki` X.509 CRL export & SAN IP validation (`B6`), SSRF pinned-IP dialer (`B10`), configurable streaming upload deadline (`B8`), `deep.go` per-core deltas & `tsdb/ring.go` `min`/`avg`/`max` (`B11`), `inspect-ct` streaming decompressor (`B13`), `vma/header.go` official offsets (`B14`), `SPARKVE_TRUSTED_PROXIES` (`B17`), PTY sandbox env/origin (`B18`), `libvirt` `discard='unmap'` (`B21`), `CVE-2026-144214` `e1000` warnings, `executil/probe.go:71` exit-status bug, `auth.go` `tok:` MFA takeover fix + `RLock` + `POST /api/auth/login/mfa` + `withScope`, `agent/discovery.go` & `hostCollector.ts` 26-probe `tier` parity, renamed `16` active `sparkve_filter` occurrences to `sparkve_firewall`, removed all `5` `rotate-45` corner ribbons and `20` internal ticket codes from `src/components/`, redesigned `RibbonKpiCard`, `OverviewView` tier badges, `BackupsView`, `StorageImagesView`, and `ReportsView` (`Live SLA` vs `What-If Simulator`).
- **Verification Scope Notice:** all Go/TS unit, race, lint, `gosec`, `govulncheck`, `shellcheck`, and build gates ran exclusively on the build VM (`exit 0`). Live cluster rollout (`node1`–`node3`), DR rebuild drill, `v0.13.3 → v0.14.0` upgrade drill, fresh UI screenshots recapture, and 6 external GA gates remain explicitly tracked as pending in `docs/dev/PRR_SCORECARD_v0.14.0.md` before tagging `v0.14.0` / `v1.0.0`.
- **Public GitHub Actions CI, Security & MegaLinter v10 Alignment (`dafd6fc`, `b297f70`):**
  - Enabled automatic CI, MegaLinter v10, and CodeQL Advanced triggers on `release/**` alongside `main`, passed `SPARKVED_HELPER_BIN` from `ci.yml` into `deploy/packaging/build-deb.sh` and bundled optional `sparkved-helper.service` + `usr.local.bin.sparkved-helper` AppArmor profile inside the `.deb` package.
  - Resolved CodeQL Alert `#14` (`go/incorrect-integer-conversion` in `backend-go/cmd/sparkved-helper/main.go`), `gofmt` across `15` Go files, `41` `revive` findings (package comments, const doc comments, receiver consistency `s`, unused parameter `_`, and stuttering type names `sdn.{Hook,InterfaceSpec}`, `migrate.{Params,ParamsRequest}`, `migration.{Job,Payload}`), `betterleaks`/`secretlint` false positives on synthetic `*_test.go` literals, and `markdownlint` spacing/table/ordered-list warnings in `5` docs.
  - Verified **100% green** on `release/v0.14.0` @ `b297f70`: `SparkVE CI, Security & Build` (`53213798705` — TS `13s`, Go `2m38s` + `.deb`, OSS Security `2m54s`), `MegaLinter v10` (`53213798592` — `3m30s`), and `CodeQL Advanced` (`53213798583` — `3/3`, **`0` open alerts**). All prior Actions logs (`94` runs) were purged prior to validation.
- **Measured Live 3-Node Rollout (`node3 → node2 → node1`) & `v0.14.0` Screenshot Recapture:**
  - Backed up PostgreSQL `sparkve` DB (`pg_dump -Fc`, `/var/backups/sparkve-pre-v0140/sparkve-pre-v0140.dump`) on `node1`, applied `0004_enterprise_iam_and_tasks.sql` atomically (`ON_ERROR_STOP=1 --single-transaction`, checksum recorded), granted least-privilege DML/sequence rights to `sparkve` DB role (preserving `REVOKE UPDATE, DELETE, TRUNCATE` on `audit_log` & `sla_reports`), and fixed `deploy/systemd/sparkved.service` (`-/var/lib/sparkve/staging` preventing `226/NAMESPACE` on fresh upgrades).
  - Rolled out static zero-CGO `sparkved`, `sparkved-helper` (`660 root:sparkve /run/sparkve-helper/helper.sock`, `Type=notify`, `WatchdogSec=30s`), and `sparkve-cli v0.14.0` with AppArmor profiles in `complain` mode (`denied: none`) sequentially across `node3 → node2 → node1`; all 3 nodes healthy (`corosync quorate 3/3`, `etcd 3/3`, `zpool` healthy, `https://sparkve.example.com/api/health` → `0.14.0`, zero `SQLSTATE 42501` warnings).
  - Verified live `PEER_TELEMETRY 200`, `OPS_SUMMARY 200` (`cluster`/`cluster-ops` active, 7 optional domains fail-closed `unavailable`), `METRICS 200`, and `GET /api/auth/captcha` SVG `<path>` (`3,900` bytes). Recaptured all `30` RFC 5737/3849-redacted `v0.14.0` UI screenshots (`docs/screenshots/`, `ROTATE_45_COUNT_OVERVIEW=0`, `BROWSER_ERRORS=0`) on VM `build-vm` and refreshed `README.md` / `README.id.md` / `DOCNOTE.md`.
- **Verified Post-Tag Kernel `7.3.11-sparkve-pve` + OpenZFS `2.4.5` & Hybrid ISO CI Builds (`main` @ `b58a937` / `5b5aa54`):**
  - Curated GPL-2.0 patches in `deploy/kernel/patches/` against Linux `7.3.11` LTS (`4/7` passed `git apply --check`: `0001`, `0003`, `0006`, `0008`; `3/7` deferred pending rebase from `proxmox/pve-kernel` `6.17` context: `0004`, `0005`, `0009`).
  - Added `libdw-dev`, `lsb-release`, and `KDEB_CHANGELOG_DIST="trixie"` to `build-kernel.yml` after `53217442560` failed `dpkg-checkbuilddeps`; run [`53218085344`](https://github.com/alsyundawy/SparkVE-HyperVisor/actions/runs/53218085344) (`17m57s`, `success`) passed Kernel.org GPG WKD verification, applied `4/4` patches, produced `linux-image-7.3.11-sparkve-pve_7.3.11-1_amd64.deb` (`17M`), `linux-headers-7.3.11-sparkve-pve_7.3.11-1_amd64.deb` (`9.4M`), `linux-libc-dev_7.3.11-1_amd64.deb` (`1.5M`), and compiled/signed OpenZFS `2.4.5` `spl.ko` & `zfs.ko` (`sparkve-openzfs-2.4.5-k7.3.11-amd64.tar.xz`, `1.9M`, non-fatal `common.sh` install path warning noted). Artifact: `sparkve-kernel-7.3-lts-amd64` (ID `18433716723`, `30,962,326` bytes, `sha256:7c7f997a20d43a9bf6d61e54c45413c60cb77f70d7e374ed898f2753dcf10f2d`).
  - Remastered bootable Debian `13.8.0` hybrid BIOS/UEFI ISO in `build-iso.yml` run [`53217448003`](https://github.com/alsyundawy/SparkVE-HyperVisor/actions/runs/53217448003) (`5m19s`, `success`): `sparkve-debian-trixie-v0.14.0-amd64.iso` (`1,002,438,656` bytes, `489472` sectors, `xorriso 1.5.6`), artifact `sparkve-iso-trixie-manifest` (`1,003,070,069` bytes), `sparkve-deb-amd64` (`11,404,992` bytes, `sha256:a3d069890e0ec747b859f204daa77f593989261816207af2fa1d04cb48172e80`), QEMU smoke `BIOS smoke exit=124 bytes=443` and `UEFI smoke exit=124 bytes=404`. Live cluster nodes `node1`–`node3` remain on `7.3.11-zabbly+`.
- **Unified Debian 13 (`trixie`) + Debian 14 (`forky`) Kernel `7.3.11-sparkve-alsyundawy`, OpenZFS `2.4.5` `.deb`, NIC Firmware & Hybrid ISO Pipeline (`main` @ `05e8028`, `v0.14.0-kernel.1`):**
  - Updated `build-kernel.yml` (`workflow_call` with explicit `secrets:`, matrix `trixie`/`forky`, `CONFIG_LOCALVERSION="-sparkve-alsyundawy"`, auto-latest `7.3.x` & OpenZFS resolution, enterprise NIC/storage modules, `mkdir -p usr/local/share/zfs` eliminating the `common.sh` warning, APT-installable `sparkve-openzfs-modules-*` `.deb`, and optional `r8125`/`r8126` out-of-tree modules) and `build-iso.yml` (isolated per-suite four-line APT sources + `full-upgrade -y --purge autoremove -y`, calling `build-kernel.yml` directly, bundling `sparkve-nic-firmware_20261224` `78M` under `/lib/firmware/updates`, and remastering bootable hybrid BIOS/UEFI ISOs for both `trixie` and `forky`).
  - Updated `deploy/packaging/build-deb.sh` (allow `+`/`~` Debian revisions), `deploy/installer/preseed-debian{13,14}.cfg`, and `deploy/kernel/patches/README.md`.
  - Run [`53220730988`](https://github.com/alsyundawy/SparkVE-HyperVisor/actions/runs/53220730988) passed **6/6 jobs (`success`)**: `sparkve-hypervisor_0.14.0+deb13_amd64.deb` (`1m1s`), `sparkve-hypervisor_0.14.0+deb14_amd64.deb` (`1m25s`), `7.3.11-sparkve-alsyundawy` + OpenZFS `2.4.5` `.deb` (`trixie` `12m38s`, `forky` `13m43s`, `0` `common.sh` warnings), `sparkve-debian-trixie-v0.14.0-amd64.iso` (`1,115,291,648` bytes, `BIOS exit=124 bytes=443`, `UEFI exit=124 bytes=404`), and `sparkve-debian-forky-v0.14.0-amd64.iso` (`1,428,750,336` bytes, `BIOS exit=124 bytes=443`, `UEFI exit=124 bytes=570`).
  - Published 13 SHA-256 verified `.deb`/`.tar.xz` assets on companion release [`v0.14.0-kernel.1`](https://github.com/alsyundawy/SparkVE-HyperVisor/releases/tag/v0.14.0-kernel.1) because GitHub immutable releases lock `v0.14.0` against post-publish uploads. Deleted failed runs `53217442560` and `53220631935`.

## [0.13.3] — 2027-01-02 (Fix 3-Node Cluster Peer Visibility Across 5s Telemetry Polls)

### Fixed

- **3-Node GUI Peer Wipe Fix (`backend-go/internal/agent/peers.go`, `backend-go/internal/api/{handlers_observability,router}.go`, `src/App.tsx`, `src/components/ClusterHAView.tsx`, `backend-go/internal/api/router_test.go`):**
  - Previously, `GET /api/cluster/overview` merged peer nodes (`node1`–`node3`), but `GET /api/telemetry` returned only the single local node while `App.tsx` overwrote `data.nodes` every 5 seconds with `update.nodes` — causing peer nodes (`node2`/`node3`) to vanish from the UI 5 seconds after login.
  - Added unified `mergeClusterNodes(localNode, peers, maint, quorum)` (eliminating duplicate merge logic between `buildOverview` and `mergedClusterNodes`), sorted peers deterministically by hostname, overlaid Corosync `haState` (`quorate`/`degraded`/`standalone`, `maintenance` takes precedence), returned merged peers + live `quorumHealthy`/`quorumVotes`/`quorumTotal` from `GET /api/telemetry`, guarded empty `update.nodes` in `App.tsx`, and updated `ProbePeerNodes()` to query `/api/telemetry?local=1` with a `(rawPeers, tok)` cache key so bi-directional peer configs never recurse or serve stale caches.
  - Added `TestTelemetryMergesPeersAndRespectsLocalFlag` verifying both merged `/api/telemetry` responses and non-recursive `?local=1` polling.

## [0.13.2] — 2027-01-02 (Deep Parallel Audit Remediation: DB/PG Sync, WS/PTY Races, Vector CAPTCHA, Auth Hardening & UI Contracts)

### Fixed

- **PostgreSQL Migrations & Transactional Sync (`internal/db/repo.go`, `migrations/0003_constraints_triggers_migrations.sql`, `internal/db/entities.go`, `internal/api/pg_sync.go`, `cmd/sparkved/main.go`):**
  - Fixed `ApplyMigrations` schema mismatch (`checksum` column added idempotently, manifest drift verified via `VerifyManifestMatch`, `ON CONFLICT DO UPDATE`), added `BEFORE TRUNCATE` immutability trigger on `audit_log`, and fixed anonymous `chk_users_password_iter_floor` constraint naming.
  - Added `AppendAuditAndEvent` (atomic audit + outbox transaction), `ClaimUnpublishedDomainEvents` (`FOR UPDATE SKIP LOCKED` preventing double-publish races in `POST /api/system/outbox/dispatch`), and persisted `last_checked_at`/`last_error` in `UpsertIntegrationConnection`.
  - Fixed startup hydration order (`EnablePersistence` before `HydrateFromDB`), advanced `s.seq` past max IDs of all hydrated entity slices (`advanceSeqPastEntitiesLocked`), and restored `s.auditLog`/`s.auditAnchorHash` from PostgreSQL.
- **WebSocket & PTY Concurrency Safety (`internal/console/ws_relay.go`, `internal/console/ws_relay_test.go`, `internal/console/pty_relay.go`, `internal/api/handlers_v130.go`, `internal/api/handlers_v090.go`):**
  - Added `writeMu`, single-buffer `WriteServerFrame`, 10s write deadlines, `SetDeadline(time.Time{})` after hijack, `FIN`/`RSV` frame checks, and control-opcode isolation (never forwarding Pong/reserved frames to raw VNC sockets) in `ws_relay.go`.
  - Updated `pty_relay.go` to signal/kill the entire PTY process group (`-pgid`), apply 10s WS write deadlines, and return `ErrPTYStartFailed` so failed starts audit as `"warning"` instead of `"success"`.
  - Enforced `https://` WS `Origin` when TLS or `X-Forwarded-Proto: https` is active; tightened CSP in `cmd/sparkved/main.go` from `connect-src 'self' ws: wss:` to `connect-src 'self'`.
- **Auth, CAPTCHA, Rate Limiter & Input Validation (`internal/captcha/captcha.go`, `src/server/captcha.ts`, `internal/api/{auth,handlers_v040,handlers_v070,handlers_v080,handlers_v100,handlers_v120,handlers_enterprise,handlers_images,handlers_network,handlers_storage,handlers_backups,problem,validators,router}.go`):**
  - Replaced plaintext `<text>` SVG CAPTCHA glyphs with jittered vector `<path>` strokes in both Go (`internal/captcha`) and TypeScript dev harness (`src/server/captcha.ts`), eliminating XML/regex answer extraction; updated `captcha_test.go`, `router_test.go`, and `src/server/server.test.ts`.
  - Isolated `captchaLimiter` and `totpLimiter` from `limiter` (and stopped `/totp/verify` from calling `Clear`), added dummy PBKDF2 work for nonexistent users (timing equalization), capped `VerifyPasswordPBKDF2` iterations (`maxPBKDF2Iterations=5_000_000`), logged swallowed `persistLocked`/`LoadRevokedSerials` errors, returned errors on corrupt/tampered `state.json`, removed duplicate synchronous `persistLocked` calls, bounded `s.sessions` (`maxSessions=5_000`), avoided backing-array retention on session pruning, checked `integrityError` under lock for setup & env-admin login, and passed `r` to `writeTooManyRequests` (RFC 9457 `instance`).
  - Added image upload concurrency cap (`2`), single-`file`-part check, and pre-rename duplicate checks; moved SSRF DNS check out of `store.mu.Lock()` in integration tests; fixed `POST /api/snapshots/run` unknown `policyId` → `404`; fixed IPv6 ICMP `nftables` (`meta l4proto ipv6-icmp`), `POST /api/cluster/enroll` CSR CN check, CRL persistence failure rollback/500, Redfish failed-reset audit trail, RPO `time.Duration` overflow, NAT64/TEST-NET/benchmark SSRF blocks, `PUT /api/storages/{id}` lock-merge/`Enabled`/`TotalGB` check, backup-pool delete conflict check, `PUT /api/networks/{id}` VLAN untag (`*int`), `POST /api/ip-pools` DNS/interface validation & disabled-pool assign block, Cloud-Init `userDataSnippet` length check, VMA `filepath.Abs` + non-dir check, and `relativePath` parity in VMA scan response.
- **Frontend Contracts, Bundle Split, Responsive & UX (`src/`, `vite.config.ts`):**
  - Fixed `App.tsx` VM create/action/migrate/rollback response handling (`res.vm?.name ?? res.name ?? ...`, applied returned `overview`), `ClusterHAView.tsx` HA N+1 badge contract (`satisfied`/`minFreeMemAfterGb`), `ProxmoxView.tsx` VMA `relativePath ?? name`, `OrchestratorView.tsx` `key={section}` + `probeSeqRef` race guard (with Go backend returning `runtimeAvailable`/`runtimeReason`), `ClusterOpsView.tsx` `Promise.allSettled` parallel probes, `SnapshotsView.tsx` partial error reporting, `InstancesView.tsx` live `POST /api/instances/{id}/qga` wiring, `BackupsView.tsx` required storage option, and `ReportsView.tsx` DOM-attached CSV download.
  - Added reusable `ConfirmButton.tsx` two-step inline delete/revoke confirmation across `InstancesView`, `BackupsView`, and `RBACSettingsView`; added single-source `src/utils/version.ts` (`v0.13.2`); lazy-loaded `OverviewView` + separated `vendor-react` in `vite.config.ts` (`chartsOnAuth=false`, `index` chunk reduced `82.2 KB` → `17.7 KB` gzip); fixed `min-w-*` on 11 tables, `grid-cols-1 sm:grid-cols-3` on 4 form grids, and `DeployVMModal` `lg:grid-cols-5`.
- **Live Cluster Ops (carried from `9a71b7c`–`b9322b9`):** `hijackTracker` HTTP `101` WS logging, `ovs-vsctl` socket gating, `404` for unknown bot paths in `buildRootHandler`, `zfs-zed` & `LXC_IPV6_ENABLE="false"` runbook, and tuned AppArmor complain profile (`/sys/kernel/iommu_groups/`, `/proc/[0-9]/*`, `/dev/kvm`, `/dev/shm/qb-*`, `libvirtd` `ptrace`).

### Verified

- **Backend Go (`v0.13.2`):** `gofmt`, `go vet -composites=false ./...`, `golangci-lint` (`0` issues), `gosec` (`0` issues), `govulncheck` (`0` vulnerabilities), and **`46/46` tested packages `ok` (`-race`)** across **`169` `.go` files**, **`69` `*_test.go`**, and **`47` Go packages** (`1` no test files: `internal/models`).
- **Frontend, Shell, YAML & Contract:** `shfmt`, `shellcheck`, `yamllint`, `actionlint`, `tsc --noEmit --noUnusedLocals --noUnusedParameters`, `bun run test` (`31/31` pass), `vite build` (`1.72s`), and OpenAPI `3.1.0` (`GO_ROUTES=161 OAS_ROUTES=161 ONLY_GO=0 ONLY_OAS=0`).
- **Playwright, Bundle Split & CWV (embedded `sparkved v0.13.2` on VM):** **`chartsOnAuth=false`**, **`LCP 380 ms`**, **`CLS 0.0055`**, **`TTFB 10 ms`**, **`DCL 172 ms`**, `15` reqs (`226.5 KB` gzip JS / `40.9 KB` gzip CSS), **`22` viewports / `230` authenticated checks**, `overflowsCount=0`, `pageErrors=0`, `cspViolations=0`; refreshed `docs/screenshots/29-auth-login.png` showing vector `<path>` CAPTCHA (`0` `<text>` elements).

## [0.13.1] — 2027-01-01 (Recursive Audit Hardening, AppArmor PTY/PSI, Dev-Harness CAPTCHA Parity & Config Hygiene)

### Fixed

- **AppArmor Profile Parity (`deploy/apparmor/usr.local.bin.sparkved`):** Allowed `/proc/vmstat` and `/proc/pressure/{cpu,memory,io}` reads for `v0.13.0` deep kernel telemetry, and permitted `/bin/bash` + `/bin/sh` (`ix`) strictly for SuperAdmin-gated PTY sessions (`internal/console/pty_relay.go`) while keeping `/usr/bin/dash` denied.
- **Dev Harness Security & CAPTCHA Parity (`server.ts`, `src/server/captcha.ts`, `src/server/auth.ts`, `src/server/server.test.ts`):** Added self-hosted 8-char SVG CAPTCHA (`GET /api/auth/captcha`, enforced on `POST /api/auth/login` when `SPARKVE_CAPTCHA_REQUIRED != "0"`), fixed TOCTOU async races in `/api/auth/setup` and `/api/auth/users`, equalized missing-user timing via dummy `scrypt` verification, hardened `storageSchema.path` (absolute path, no `\0`/`\`/`..`), added `ws: wss:` to CSP `connect-src`, bound default dev listener to `127.0.0.1` (`SPARKVE_LISTEN_HOST` opt-in), and improved `LoginRateLimiter` eviction so churn prefers evicting non-locked keys.
- **SSRF & `nftables` Syntax (`src/utils/sparkve.ts`, `src/utils/sparkve.test.ts`):** Scoped IPv6 prefix checks (`fe80:`/`fc`/`fd`/`ff`) to actual IPv6 literals (`h.includes(':')`) so valid hostnames like `fc-vcenter.example.com` are not falsely rejected; wrapped comma-separated port lists in `{ ... }` nftables set braces (`dport { 80,443 }`).
- **Frontend Races, Security, Responsive, A11y & Bundle (`src/`):** Fixed Disconnect-during-ticket race and stripped ANSI/C0 control bytes in `TerminalView.tsx` (plus ARIA `tabpanel`/arrow-key tabs & lazy-loaded `xterm.css` out of `src/main.tsx`); added session-generation logout guard, skip-to-main-content link, notification bell click-outside/`aria-expanded`, and split `DeployVMModal`/`MigrateVMModal` mounting in `App.tsx`; fixed mobile `log1p` heatmap bar height in `ReportsView.tsx` and `grid-cols-1 sm:grid-cols-3` in `StorageImagesView.tsx`/`MigrationView.tsx`; updated `AuthGate.tsx` footer copy (`PBKDF2-HMAC-SHA256` / `scrypt`); fixed `'unverified-pending-upload'` display label; deferred `URL.revokeObjectURL` on downloads; surfaced MFA refresh errors; removed 4 dead CSS classes in `src/index.css`.
- **MegaLinter & Documentation Hygiene:** Added `BASH_SHFMT_ARGUMENTS: -i 2 -ci -bn -sr` in `.mega-linter.yml`, synced `"MD041": false` in `.markdownlint-cli2.jsonc`, formatted `deploy/observability/grafana-dashboard.json` and 4 shell scripts (`shfmt`), reconciled stale `pending parent` / `ADR-001–ADR-009` / line-count / local URI drift across docs.

## [0.13.0] — 2027-01-01

### Added

- **Custom 8-Character Non-Ambiguous SVG CAPTCHA (`backend-go/internal/captcha/`, `src/components/AuthGate.tsx`):** Added `GET /api/auth/captcha` generating inline SVG challenges using CSPRNG selection from the 26-character non-ambiguous alphabet `ACDEFGHJKLMNPQRTUVWXY34679`, strictly single-use with a `5m` TTL and zero external CAPTCHA service dependency.
- **VMDK, OVA & Proxmox VE CT Inspection/Conversion Engines (`backend-go/internal/vmimport/`):** Added `POST /api/images/inspect-vmdk`, `POST /api/images/inspect-ova`, and `POST /api/images/inspect-ct` (for `vzdump-lxc-*.tar.*` archives) with anti-XXE XML parsing and zip-slip-confined `os.OpenRoot` extraction/inspection.
- **QEMU/KVM `SparkVE-HyperVisor` ASCII-Art Boot Logo (`backend-go/internal/bootsplash/`):** Added pure-Go 24-bit `640×480` BMP boot splash generator injected via SeaBIOS `fw_cfg` alongside SMBIOS `manufacturer=SparkVE-HyperVisor` for all non-LXC VMs, exposed read-only at `GET /api/meta/boot-logo`.
- **Interactive Full PTY WebSocket Terminal (`@xterm/xterm 6.0.0`, `@xterm/addon-fit 0.11.0`, `@xterm/addon-web-links 0.12.0`, `github.com/creack/pty v1.1.25`):** Added `POST /api/terminal/ticket` (SuperAdmin-only) and `GET /api/terminal/ws` while preserving existing allowlisted read-only host diagnostics.
- **Deep Telemetry & SRE SLA Observatory (`backend-go/internal/observability/`, `src/components/ReportsView.tsx`):** Adapted from sibling repositories `SparkDNSGuard`, `SparkMailServer`, `SparkPanelHost`, and `SparkVPN-Manager`. Added `GET /api/telemetry/deep` and `POST /api/observability/sla/summary` exposing per-core `/proc/stat`, kernel slab/dirty/pageTables memory breakdowns, Linux PSI, error budgets, `1h`/`6h` burn rates, MTTD/MTTR, `p50`/`p95`/`p99` latency percentiles, and perceptual `log1p` heatmaps.
- **Gin Web Framework `v1.13.0` + Plugins & RFC Error Standards:** Wrapped the `sparkved` HTTP mux with Gin `v1.13.0`, `gin-contrib/gzip v1.2.12`, `gin-contrib/cors v1.7.13`, `gin-contrib/requestid v1.0.12`, and `gin.Recovery()`. Standardized error responses on **RFC 9457 Problem Details** (`application/problem+json`) with **RFC 6585 `Retry-After`** headers on rate-limited responses; documented in [`docs/SPARKVE_RFC_COMPLIANCE.md`](./docs/SPARKVE_RFC_COMPLIANCE.md).
- **Modern Tailwind v4 + Font Awesome `7.3.1` UI/UX:** Upgraded iconography and visual hierarchy with `@fortawesome/fontawesome-free 7.3.1` and colorful modern Tailwind CSS v4 tokens. Intentionally excluded **Bootstrap** and **jQuery** to avoid global CSS cascade collisions with Tailwind v4 `@layer`, imperative DOM mutations conflicting with React `19` reconciliation, and redundant bundle overhead.
- **OpenAPI 3.1.0 Expansion (`docs/openapi.yaml`):** Expanded from `127` → **`136`** unique paths (`152` → **`161`** HTTP operations) covering all 9 new `v0.13.0` endpoints.

### Verified

- **Backend Go (`v0.13.0`):** `gofmt`, `go vet`, `golangci-lint` (`0` issues), `gosec` (`0` issues), `govulncheck` (`0` vulnerabilities), and **`45/45` tested packages `ok` (`-race`)** across **`167` `.go` files**, **`67` `*_test.go`**, and **`47` Go packages**.
- **Frontend & Contract:** `tsc --noEmit` (`0` errors), `bun run test` (`31/31` pass), `vite build` (`1.94s`), `bun audit` (`0 / 280` packages), and OpenAPI `3.1.0` (`136` unique paths / `161` HTTP ops).
- **UI Screenshots, Responsive Matrix & CWV (`v0.13.0`):** Captured `30` fresh RFC 5737 / RFC 3849-redacted PNGs in `docs/screenshots/`; verified **`22` viewports / `175/175` full-tier / `265` total checks** with `PAGE_ERRORS=0` and `OVERFLOW_ISSUES=0`. Measured CWV on embedded `sparkved v0.13.0`: `LCP 452 ms`, `INP 104 ms`, `CLS 0.0249`, `TTFB 10 ms`, `DCL/Load 228 ms`, `10` requests (`222.6 KB` gzip JS / `41.2 KB` gzip CSS).

## [0.12.1] — `2027-01-01` (Fix PostgreSQL `audit_log` Sequence Collision Across Restarts)

### Fixed

- **Non-Contiguous `audit_log` ID Collision (`SQLSTATE 23505`, `backend-go/internal/db/entities.go`, `backend-go/internal/api/pg_sync.go`):** Added `MaxAuditIDSeq(ctx)` querying `COALESCE(MAX(CAST(SUBSTRING(id FROM '^aud-([0-9]+)$') AS BIGINT)), 0)` and advanced `s.seq` past `max(counts.AuditLog, counts.DomainEvents, maxAudID)` during `HydrateFromDB`. Eliminates duplicate `audit_log_id_key` write errors after daemon restarts when `s.seq` advances from non-audit entities (`pgErrors: 0`).

## [0.12.0] — `2027-01-01` (Zero Unused Go Packages, 22-Viewport VGA→4K Responsive Fix & Core Web Vitals Verification)

### Added

- **Remaining 6 Standalone Go Packages Wired (`backend-go/internal/api/handlers_v120.go`, `router_test.go`):** Eliminated all unused Go packages across `backend-go/` (`153` `.go` files, `62` `*_test.go`, `41` tested packages, `0` unreferenced packages):
  - `POST /api/auth/abac/check` (`internal/abac`) — Deny-overrides-allow ABAC scope evaluator (`IAM-03`).
  - `POST /api/backups/rpo/check` (`internal/backup`) — Backup RPO compliance and deterministic GFS retention selector (`BKP-03`).
  - `POST /api/cluster/quorum/evaluate` (`internal/cluster`) — Strict majority quorum and safe maintenance drain evaluator.
  - `POST /api/instances/qemu-args` (`internal/kvm`) — Shell-free `qemu-system-x86_64` argv builder incl. `DisableVhostNet` mitigation (`CVE-2026-137688`).
  - `POST /api/auth/ldap/validate` (`internal/ldapauth`) — LDAPS-only config validator and RFC 4515 filter escaper (`CWE-90`).
  - `POST /api/auth/saml/validate` (`internal/saml`) — SAML 2.0 `AuthnRequest` builder and anti-XXE response validator (`CWE-611`).
- **OpenAPI 3.1.0 Parity (`docs/openapi.yaml`):** Expanded to `127` unique paths / `152` HTTP operations matching the Go router 1:1.

### Fixed

- **320px VGA Compact Overflow (`src/components/OrchestratorView.tsx`, `src/components/VMwareView.tsx`):** Eliminated `+23px` overflow in `docker` (`flex-wrap` + `min-w-0` + `min-[360px]:grid-cols-2`) and `+32px` overflow in `vmware` (`flex-wrap w-full sm:w-auto` + `w-full sm:w-44` search input). Verified **`175/175` checks (`25` views × `7` tiers `320×568`–`3840×2160`) with `PAGE_ERRORS=0` and `OVERFLOW_ISSUES=0`**.

### Verified

- **Core Web Vitals (VM Playwright against embedded `sparkved v0.12.0`):** `LCP: 336 ms` (`≤ 2,500 ms`), `INP: 48–56 ms` (`≤ 200 ms`), `CLS: 0.0267` (`≤ 0.1`), `TTFB: 10 ms`, `DCL/Load: 180 ms`, `9` requests (`741 KB` JS / `61 KB` CSS uncompressed).
- **18 Reference Screenshots Parity Audit:** Confirmed all 18 module layouts (`Overview`, `Instances`, `Images`, `Ceph Monitor/Management`, `Cluster`, `Docker`, `Podman`, `Vagrant`, `Kubernetes`, `VMware`, `Proxmox` incl. VMA inspect, `Auth Sign-In`) exist in SparkVE with zero third-party branding.

## [0.11.0] — `2027-01-01` (Full 9-Table PG Write-Through, Shared `executil`, Redfish `env:` Allowlist, Atomic CRL, Desired-State API, WS Origin Check, TOTP Rate Limit, CLI SDK Reuse, 22 UI Panels & Full OpenAPI 3.1)

### Added

- **Full 9-Table PostgreSQL Write-Through + Drop/Error Counters (`ARCH-05`/`06`, `backend-go/internal/api/pg_sync.go`):** Expanded non-blocking write-through persistence across all 9 durable tables (`storage_pools`, `networks`, `firewall_rules`, `snapshot_policies`, `integration_connections`, `migration_plans`, `backup_jobs`, `audit_log`, `domain_events`) with observable drop/error counters.
- **Desired-State API (`ADR-007`, `PUT /api/cluster/desired-state/{id}`):** Persists explicit desired VM state separately from observed `libvirt` runtime state for advisory reconciliation.
- **Shared Command Helper (`backend-go/internal/executil/`):** Consolidated bounded shell-free command execution logic into a dedicated shared internal package.
- **22 Newly Wired UI Panels (`src/components/`):** Exposed existing `v0.4`–`v0.11` backend endpoints in the React SPA with zero simulated data.
- **Complete OpenAPI 3.1.0 Path Coverage (`docs/openapi.yaml`):** Expanded specification to cover all unique Go API paths.

### Security

- **Redfish `env:` Prefix Allowlist (`HA-01`, `backend-go/internal/fence/fence.go`):** Enforced strict `env:` secret reference allowlist on top of `SPARKVE_REDFISH_ALLOWED_HOSTS` SSRF protection (zero request-tainted URL fields).
- **Atomic `os.OpenRoot` CRL Save (`AGENT-02`/`IAM-04`, `backend-go/internal/pki/crl.go`):** Upgraded CRL persistence to confined `os.OpenRoot` atomic temp-file writes.
- **WebSocket `Origin` Validation (`HYP-04`, `GET /api/instances/{id}/console/ws`):** Added `Origin` verification to prevent cross-site WebSocket hijacking.
- **TOTP Rate Limiting (`IAM-02`):** Added rate limiting on TOTP MFA endpoints.

### Fixed

- **QGA Dead-Branch Cleanup (`HYP-04`):** Removed unreachable dead branch in QGA Unix-socket handling.

### Changed

- **CLI SDK Reuse (`ECO-01`, `backend-go/cmd/sparkve-cli/`):** Refactored `sparkve-cli` (`25` commands) to reuse `pkg/sparkveclient`.
- **Orphan Cleanup & Full Docs Sync (`v0.11.0`):** Deleted `4` orphaned root screenshots (`v6-auth-setup.png`, `v6-overview-live.png`, `v6-rbac-audit.png`, `v6-windows-profiles.png`), removed stale references, added Section 34 Implementation Status Matrix to `SPARKVE_ENTERPRISE_HYPERVISOR.md` (fixing repo URL and `sparkve-agent` in-process note), and reconciled all `24` `.md` docs to **`0.11.0`** alongside fresh `v0.11.0` `docs/screenshots/` captures.

## [0.10.0] — `2027-01-01` (Full Windows Libvirt XML + DiskSpd Harness, IPMI/Redfish Fencing Engine, LXC/SAN/SDN/Orchestrator Runtime Probes, Native VMA Inspector, SLO Evaluator & Unattended ISO Builder)

### Added

- **Complete Windows Hypervisor Engine (`WIN-03`/`04`, `backend-go/internal/winprofile/domain_xml.go` + `deploy/benchmarks/run-windows-diskspd.ps1`):** Production libvirt KVM XML renderer (OVMF Secure Boot, `smm=on`, `swtpm` vTPM 2.0 `tpm-crb`, Hyper-V enlightenments, VirtIO-Win ISO attach, `org.qemu.guest_agent.0` channel) via `POST /api/windows/domain-xml`, plus runnable Microsoft DiskSpd benchmark PowerShell harness (zero fabricated scores).
- **IPMI / Redfish HTTPS / Watchdog Fencing Engine (`HA-01`/`03`, `backend-go/internal/fence/fence.go` + `fence_test.go`):** Shell-free `ipmitool -E` argv builder, HTTPS-only Redfish v1 `ComputerSystem.Reset` client (`env:`/`vault:` `secretRef` only), `/dev/watchdog` probe, and failover priority/order planner (`POST /api/cluster/fence/plan`, `POST /api/cluster/fence/redfish-reset`).
- **Live Host Runtime Probes (`LXC-02`, `ST-01`–`03`, `NW-02`–`04`, `ECO-04`):** Added shell-free `internal/lxc/exec.go` (`GET /api/lxc/containers`), `internal/smart/san_probe.go` (`GET /api/storage/discovery`), `internal/sdn/probe.go` (`GET /api/network/runtime`), and `internal/orchestrator/runtime.go` (`GET /api/orchestrators/{kind}/runtime`).
- **Native Go Proxmox `.vma` Inspector (`MIG-04`, `backend-go/internal/vma/extract.go` + `extract_test.go`):** Reads `.vma` headers & embedded config blobs without requiring external `vma` binary (`POST /api/integrations/proxmox/vma/inspect`, `os.OpenRoot` confined).
- **Empirical SLO Evaluator (`FI-01`/`02`, `backend-go/internal/chaos/slo.go` + `slo_test.go`):** Computes measured `detectionMs`, `fencingMs`, `RTO`, and `RPO` via `POST /api/cluster/slo/calculate`.
- **Unattended Debian 13 ISO Remastering (`INS-01`/`02`):** Added `deploy/installer/preseed-debian13.cfg` and `deploy/installer/build-iso.sh` (`xorriso` + `.sha256`).
- **CLI (`sparkve-cli v0.10.0`):** Added `lxc-list`, `storage-discovery`, `network-runtime`, and `orch-runtime` (`150` `.go`, `61` `*_test.go`, `40` tested Go packages, `144` Go routes, `79` capabilities).

### Changed

- Synchronized **`0.10.0`** across code, CLI, OpenAPI, CI `.deb`, Ansible playbook, `SPARKVE-HYPERVISOR-2027-MASTER_TASK_LIST_PLAN.md`, `DOCNOTE.md`, `ROADMAP.md`, `TODO.md`, `WIKI.md`, `walkthrough.md`, `README*.md`, and all `docs/SPARKVE_*.md` files.

## [0.9.0] — `2027-01-01` (PG Write-Through & Hydration, RFC 6455 WebSocket Console Relay, VFIO XML, Persistent CRL, Network Dry-Run Diff, Tenant Quota API & Release Verifier)

### Added

- **PostgreSQL Hydration & Non-Blocking Write-Through Worker (`ARCH-05`/`06`, `backend-go/internal/api/pg_sync.go`):** Loads durable entities & advances `seq` past existing `audit_log` rows at startup; drains buffered `audit_log` & `domain_events` outbox rows asynchronously without blocking HTTP handlers or holding `store.mu`; wired live 9-table row counts into `SettingsView` (`RBACSettingsView.tsx`).
- **Stdlib RFC 6455 WebSocket Console Relay (`HYP-04`, `backend-go/internal/console/ws_relay.go` + `ws_relay_test.go`):** Verified against RFC 6455 §1.3 vector, enforces mandatory client masking & 64 KiB frame cap, wired to `GET /api/instances/{id}/console/ws?ticket=...` (single-use ticket + `ValidateBackendTarget` confinement + `503` when target unset).
- **Persistent File-Backed CRL Registry (`AGENT-02`/`IAM-04`, `backend-go/internal/pki/crl.go` + `crl_test.go`):** Atomic `0600` `revoked-serials.json` saved on `POST /api/cluster/ca/revoke` and reloaded on startup.
- **VFIO PCI `<hostdev>` XML Generator (`VM-04`, `backend-go/internal/iommu/vfio_xml.go` + `vfio_xml_test.go`):** `encoding/xml`-rendered snippet via `POST /api/host/vfio-xml` and `sparkve-cli vfio-xml`.
- **Read-Only Network Dry-Run Diff (`NW-01`, `backend-go/internal/netapply/diff.go` + `diff_test.go`):** Non-destructive line diff vs `/etc/network/interfaces` via `POST /api/network/dry-run`.
- **Multi-Tenant Quota & Showback API (`TEN-01`):** Wired `POST /api/tenants/quota/check` (returns `409` on breach, projected usage & monthly showback otherwise).
- **Release Verifier & Ansible Example (`SC-01`/`ECO-03`):** Added `deploy/packaging/verify-release.sh` (SHA-256 + optional Cosign bundle) and RFC 5737 `deploy/ansible/sparkve-inventory.example.ini`.
- **UI & CLI (`v0.9.0`):** Wired persistent TOTP `enroll` → `confirm` + 6 recovery codes and live PG 9-table counts into `RBACSettingsView.tsx` (`SettingsView`); added `vfio-xml` to `sparkve-cli v0.9.0` (`135` `.go`, `55` `*_test.go`, `38` tested Go packages, `135` Go routes, `71` capabilities).

### Changed

- Synchronized **`0.9.0`** across code, CLI, OpenAPI, CI `.deb`, Ansible playbook, `SPARKVE-HYPERVISOR-2027-MASTER_TASK_LIST_PLAN.md`, `DOCNOTE.md`, `ROADMAP.md`, `TODO.md`, `WIKI.md`, `walkthrough.md`, `README*.md`, and all `docs/SPARKVE_*.md` files.

## [0.8.0] — `2027-01-01` (Live QGA Unix-Socket Client, Per-User TOTP Enrollment, DB Entity Telemetry, Migrate Argv Preview & Read-Only APT Pending Probe)

### Added

- **Confined QGA Unix-Socket Client (`HYP-04`, `backend-go/internal/console/qga_client.go` + `qga_client_test.go`):** `os.Lstat`-checked socket locator under `/var/lib/libvirt/qemu/channel/target` + bounded 64 KiB JSON-RPC transport wired into `POST /api/instances/{id}/qga` (forbids `guest-exec`, returns `503 QGA_UNAVAILABLE` when socket absent).
- **Per-User TOTP Enrollment Store (`IAM-02`, `backend-go/internal/totp/store.go` + `store_test.go`):** Replay-protected timestep guard + 6 SHA-256-hashed one-time recovery codes wired to `POST /api/auth/mfa/totp/enroll`, `POST /api/auth/mfa/totp/confirm`, and `GET /api/auth/mfa/status`.
- **Live PostgreSQL Entity Counts (`ARCH-05`, `backend-go/internal/db/stats.go`):** Static SQL row counts across all 9 durable tables via `GET /api/system/db-entities`.
- **Migration Argv Preview (`MIG-02`/`04`, `backend-go/internal/migrate/exec.go` + `exec_test.go`):** Shell-free `rbd cp` & TLS-only `virt-v2v` builder (rejects `tcp://` and embedded credentials) via `POST /api/cluster/migrate/command-preview`.
- **Read-Only Pending APT Upgrade Probe (`UPD-01`, `backend-go/internal/upgrade/apt_probe.go` + `apt_probe_test.go`):** Shell-free `apt-get --just-print --quiet upgrade` parser wired to `GET /api/system/updates/pending` and `ClusterOpsView.tsx`.
- **CLI (`sparkve-cli v0.8.0`):** Added `db-entities`, `pending-updates`, and `mfa-status` commands (`125` `.go` files, `51` `*_test.go`, `38` tested Go packages, `131` Go routes, `67` capabilities).

### Changed

- Synchronized **`0.8.0`** across code, CLI, OpenAPI, CI `.deb`, Ansible playbook, `SPARKVE-HYPERVISOR-2027-MASTER_TASK_LIST_PLAN.md`, `DOCNOTE.md`, `ROADMAP.md`, `TODO.md`, `WIKI.md`, `walkthrough.md`, `README*.md`, and all `docs/SPARKVE_*.md` files.

## [0.7.0] — `2027-01-01` (PostgreSQL Entity CRUD, mTLS CSR Sign/Revoke, Live Drift Reconcile, Host SMART Probe, Audit Pagination & Outbox Relay)

### Added

- **PostgreSQL Parameterized Entity CRUD & Outbox Repository (`ARCH-05`/`06`, `backend-go/internal/db/entities.go` + `entities_test.go`):** Full `pgx/v5` CRUD helpers for `storage_pools`, `networks`, `firewall_rules`, `snapshot_policies`, `integration_connections`, `migration_plans`, and `backup_jobs`, plus cursor-paginated `ListAuditEvents`, `CountUnpublishedDomainEvents`, `ListUnpublishedDomainEvents`, and `MarkDomainEventPublished`.
- **Real mTLS Root CA Loader & CSR Signer (`AGENT-02`/`IAM-04`, `backend-go/internal/pki/enroll.go` + `enroll_test.go`):** `os.OpenRoot`-confined `LoadRootCA`, signature-verifying `SignNodeCSR` (blocks wildcards, bounds TTL `1h`–`90d`), and hex `NormalizeSerial`.
- **Shell-Free Host SMART Probe (`ST-04`, `backend-go/internal/smart/probe.go` + `probe_test.go`):** Physical block-device allowlist (`loop`/`ram`/`dm-`/`zram`/`sr`/`md`/`zd` excluded) running `smartctl --json -H -A` with `4s` per-device timeouts (fails closed `503` when `smartctl` is absent).
- **5 New/Upgraded Runtime Endpoints (`115` `.go` files, `47` `*_test.go`, `38` tested Go packages, `125` Go routes, `63` capabilities) in `backend-go/internal/api/handlers_v070.go`:**
  - `POST /api/cluster/enroll` (real CSR signing when CA cert/key configured; `503 CA_UNAVAILABLE` otherwise).
  - `POST /api/cluster/ca/revoke` (admin revocation serial registry).
  - `GET /api/cluster/reconcile` (`ADR-007` advisory drift report against live `libvirt` domains).
  - `GET /api/host/smart` (live SMART JSON telemetry; `503` when unavailable).
  - `GET /api/system/outbox` & `POST /api/system/outbox/dispatch` (PG `domain_events` pending count & live SSE hub relay).
- **Audit Cursor Pagination (`ARCH-03`):** Added `?limit=&after=` (`total`, `nextCursor`) on `GET /api/audit` in `router.go`.
- **UI & CLI Wiring:** Added live **Desired vs Observed Drift** & **Outbox DB** panel to `ClusterOpsView.tsx`, live **Host Disk SMART Health (`ST-04`)** panel to `StorageView` (`StorageImagesView.tsx`), and `reconcile`, `smart`, `outbox`, `siem-export` commands to `sparkve-cli v0.7.0`.

### Changed

- Rewrote `SPARKVE-HYPERVISOR-2027-MASTER_TASK_LIST_PLAN.md` and `DOCNOTE.md` end-to-end, eliminating every stale `v0.1.0`/`v0.4.0`/`v0.5.0`/`package-lock.json` reference and reconciling all empirical counts and task statuses to **`v0.7.0`**.
- Synchronized **`0.7.0`** across code, CLI, OpenAPI, CI `.deb` packaging, Ansible playbook, `ROADMAP.md`, `TODO.md`, `WIKI.md`, `walkthrough.md`, `README*.md`, and all `docs/SPARKVE_*.md` files.

## [0.6.0] — `2027-01-01` (Windows Guard Engine, Snapshot/Hotplug Validators, LXC Lifecycle Builders, Verified Restore Gate, RFC 5424 SIEM, Terraform Starter & Node mTLS Gate)

### Added

- **5 New Verified Go Engines (`108` `.go` files, `44` `*_test.go`, `38` tested Go packages):**
  - `backend-go/internal/winprofile/` (`WIN-01`): Windows A–L Secure Boot / vTPM 2.0 / UEFI downgrade blocker & EOL VLAN isolation warnings + live UI **Security Guard** panel in `WindowsProfilesView.tsx`.
  - `backend-go/internal/vmops/` (`VM-01`/`VM-02`): Snapshot volume-chain cycle/orphan validator, child-dependency delete guard (`mergeChildren`), and live vCPU/RAM hotplug bounds checker (no unsafe live shrink).
  - `backend-go/internal/lxc/lifecycle.go` (`LXC-02`): Shell-free argv-only `lxc-copy` (full/linked clone), `lxc-start`/`lxc-stop`/`lxc-destroy`/`lxc-info`, and cgroups v2 limit formatters.
  - `backend-go/internal/backup/restore.go` (`BKP-03`): Constant-time SHA-256 + `SPKVBKP1` AES-256-GCM verified restore unseal gate and RPO compliance evaluator.
  - `backend-go/internal/siem/` (`HOSTSEC-02`): Anti-CRLF RFC 5424 structured syslog formatter for audit events + GDPR retention window pruner.
- **6 New REST Endpoints (`120` Go routes, `59` capabilities) in `backend-go/internal/api/handlers_v060.go`:** `POST /api/windows/profiles/validate`, `POST /api/instances/hotplug/validate`, `POST /api/instances/snapshots/validate-chain`, `POST /api/lxc/command-preview`, `GET /api/audit/siem-export`, and fail-closed `POST /api/cluster/enroll` (`503` without `SPARKVE_CA_KEY_PATH`), covered by `TestV060EnterpriseEndpoints` in `router_test.go`.
- **Terraform Integration Starter (`ECO-02`, `deploy/terraform/{main.tf,README.md}`):** Standard `hashicorp/http` module consuming SparkVE REST health/overview with `TF_VAR_bearer_token` (no embedded secrets).

### Changed

- Synchronized **`0.6.0`** across code, CLI, OpenAPI, CI `.deb` packaging, Ansible playbook, `DOCNOTE.md`, `ROADMAP.md`, `TODO.md`, `WIKI.md`, `walkthrough.md`, `README*.md`, `SPARKVE-HYPERVISOR-2027-MASTER_TASK_LIST_PLAN.md`, and all `docs/SPARKVE_*.md` files.

## [0.5.0] — `2027-01-01` (Full UI ↔ Go API Wiring, Complete Docs Sync & Fresh `v0.5.0` UI Screenshots)

### Added

- **Live `v0.2–v0.4` API Wiring Across 5 React Views (zero dead backend routes):**
  - `src/components/ReportsView.tsx`: interactive `1h` / `24h` / `7d` / `30d` TSDB selector bound to `GET /api/telemetry/history` + Prometheus `/api/metrics` note.
  - `src/components/ClusterHAView.tsx`: live **Advisory DRS (`MIG-03`)**, **HA N+1 Memory Admission (`HA-02`)**, and **Rolling Upgrade Drain Planner (`UPD-01`)** cards bound to `/api/cluster/drs/recommendations`, `/api/cluster/ha/admission`, and `POST /api/cluster/upgrade/plan`.
  - `src/components/WindowsProfilesView.tsx`: live `GET /api/catalog/virtio-win` backend catalog verification badge.
  - `src/components/MigrationView.tsx`: **Live TLS Migration Preflight Check (`MIG-01/02`)** panel calling `POST /api/cluster/migrate/preflight`.
  - `src/components/RBACSettingsView.tsx` (`SettingsView`): live **Extended Sysfs Hardware Inventory (`AGENT-01`)**, **RFC 6238 TOTP Generator (`IAM-02`)**, and **OIDC Issuer / PKCE S256 Validator (`IAM-01`)**.
- **Fresh `v0.5.0` UI Screenshots (`docs/screenshots/`):** Recaptured all 30 RFC 5737 / RFC 3849-redacted Web UI screens on Debian 13 build VM (`build-vm`) with Playwright/Chromium against live `sparkved v0.5.0` and updated `README.md` & `README.id.md`.

### Changed

- Deep-synced version **`0.5.0`** across every root `.md` and all `docs/SPARKVE_*.md` files (eliminating residual `v0.1.9`/`v0.1.10` references), `package.json`, `server.ts`, `Sidebar.tsx`, `router.go`, `router_test.go`, `sparkve-cli/main.go`, `docs/openapi.yaml`, `.github/workflows/ci.yml`, and `deploy/ansible/playbook.yml`.
- Verified `tsc --noEmit --noUnusedLocals --noUnusedParameters` (`0` dead locals/params), `CVE-2026-137688` (CVSS 8.2, Debian `#1158776`), `CVE-2026-41889` (`pgx/v5 v5.14.1`), and `express-rate-limit v8.7.6`.

## [0.4.1] — `2027-01-01` (Fix All 10 CodeQL High Alerts & Pre-`1.0.0` Dev-Only Default Login)

### Security

- **Fixed CodeQL `#9` & `#10` (`backend-go/internal/api/auth.go` — `go/weak-sensitive-data-hashing`):** Replaced bare `sha256.Sum256` inside `safeStringEqual` with CSPRNG-keyed `hmac.New(sha256.New, key)` + `hmac.Equal`.
- **Fixed CodeQL `#1` & `#2` (`src/server/auth.ts` — `js/insufficient-password-hash`):** Replaced bare `createHash('sha256')` inside `safeCompareStrings` with CSPRNG-keyed `createHmac('sha256', key)` + `timingSafeEqual`.
- **Fixed CodeQL `#3` (`src/server/store.ts` via `server.ts` — `js/insufficient-password-hash`):** Cut `apiTokens` taint flow into audit chain hashing by logging token record `id` instead of `tok.name`/`tok.prefix`.
- **Fixed CodeQL `#4`–`#8` (`server.ts` — `js/missing-rate-limiting`):** Added `express-rate-limit` (`authRouteLimiter` on `/api/auth/login` & `/api/auth/setup`, `apiLimiter` on `/api`, `staticLimiter` on SPA `sendFile` fallback).
- **Hardened `deploy/systemd/sparkved.service`:** Explicitly pinned `Environment=SPARKVE_ENV=production`.

### Added

- **Pre-`1.0.0` Dev-Only Default Login (`admin@sparkve.local` / `sparkve-admin`):** Seeded only in non-production dev mode (`Version` `0.x`, `SPARKVE_ENV != production`, `NODE_ENV != production`, `SPARKVE_DEV_DEFAULT_LOGIN != 0`, no existing users, no `SPARKVE_ADMIN_PASSWORD`) via `Store.SeedDevDefaultAdmin()` (Go `pbkdf2-sha256` 600k) and `seedDevDefaultAdminIfNeeded()` (TS `scrypt`), with regression test `TestSeedDevDefaultAdminGuards`. Permanently documented in `README.md`, `README.id.md`, `DOCNOTE.md`, and `WIKI.md`.

### Changed

- Synchronized version **`0.4.1`** across code, CLI, OpenAPI, CI `.deb` packaging, Ansible playbook, and documentation.

## [0.4.0] — `2027-01-01` (Console/QGA Guard, OIDC/SAML/LDAP, Cloud-Init, IOMMU, SDN, SMART/SAN, Cluster Lease, Migrate Preflight, Signed Rolling Upgrade, Orchestrator Argv, DB Runner & Fetch-SSE UI)

### Added

- **12 Enterprise Go Packages (`35` tested Go packages total):**
  - `backend-go/internal/console/` (`HYP-04`): single-use HMAC-SHA256 console tickets, loopback/libvirt-socket target guard, allowlisted QGA JSON command builder (forbids `guest-exec`).
  - `backend-go/internal/oidc/` (`IAM-01`): SSRF-safe HTTPS issuer validator, RFC 7636 PKCE S256 pair generator, RS256/ES256 JWK ID-token verifier, group-to-role mapper.
  - `backend-go/internal/saml/` (`IAM-01`): safe `encoding/xml` AuthnRequest builder & Assertion validator rejecting `<!DOCTYPE`/`<!ENTITY` (`CWE-611`).
  - `backend-go/internal/ldapauth/` (`IAM-01`): RFC 4514 DN escaping, RFC 4515 filter escaping (`CWE-90`), `ldaps://` + `secretRef` validation, `memberOf` role mapping.
  - `backend-go/internal/cloudinit/` (`VM-03`): validated anti-CRLF NoCloud `meta-data`, `user-data` & `network-config` v2 generator.
  - `backend-go/internal/iommu/` (`VM-04`): PCI BDF validator & sysfs IOMMU group isolation checker.
  - `backend-go/internal/sdn/` (`NW-02`–`04`): validated OVS/VXLAN argv, FRR EVPN-BGP, WireGuard (`secretRef`-only) & dual-stack `dnsmasq` generators.
  - `backend-go/internal/smart/` (`ST-03`/`04`): real `smartctl -j` parser & NFS/iSCSI/NVMe-oF SAN target URI validator.
  - `backend-go/internal/cluster/` (`CL-02`/`03`): monotonic fencing-epoch VM lease manager, majority quorum math & drain guard.
  - `backend-go/internal/migrate/` (`MIG-01`/`02`): CPU/NUMA/PCI/`block-mirror` preflight engine & strict `qemu+tls://` URI builder.
  - `backend-go/internal/upgrade/` (`UPD-01`): Ed25519 manifest signature verifier & quorum-safe non-leader-first rolling drain planner.
  - `backend-go/internal/orchestrator/` (`ECO-04`): shell-free argv-only inspection builders for Docker, Podman, Vagrant & K3s.
- **Transactional PostgreSQL Migration Runner & Outbox Helpers (`ARCH-05`, `backend-go/internal/db/repo.go`):** `ApplyMigrations`, `VerifyManifestMatch`, `AppendAuditEvent`, and `EnqueueDomainEvent` aligned to `0001_initial_schema.sql` using strictly parameterized SQL.
- **Wired `v0.4.0` REST Endpoints (`backend-go/internal/api/handlers_v040.go`):** `console-ticket`, `qga`, `migrate/preflight`, `upgrade/plan`, `cloudinit/preview`, `network/sdn/preview`, `storage/san/validate`, `host/iommu-check`, `auth/mfa/totp/{setup,verify}`, `auth/oidc/pkce`, and `orchestrators/{kind}/inspect-command` with regression tests in `router_test.go`.
- **Authenticated Fetch-SSE Client & Hash Routing (`ARCH-06`/`ARCH-01`, `src/hooks/useEventStream.ts`, `src/utils/hashRoute.ts`):** Custom `Authorization: Bearer` SSE reader with `Last-Event-ID`, `AbortController`, visibility pause, and `#section` URL hash navigation wired into `src/App.tsx`.

### Removed

- Deleted untracked competing `package-lock.json` (`HYG-04`); `bun.lock` is the sole canonical JS/TS lockfile.

### Changed

- Rewrote `DOCNOTE.md` completely to remove stale `v0.1.2`/`v0.1.9`/`v0.1.10` inline tables and reflect verified `v0.4.0` counts (`97` Go files, `35` tested packages, `114` Go routes, `6` SQL migration files).
- Synchronized **`0.4.0`** across `package.json`, `server.ts`, `Sidebar.tsx`, `router.go`, `router_test.go`, `sparkve-cli/main.go`, `docs/openapi.yaml`, `.github/workflows/ci.yml`, `deploy/ansible/playbook.yml`, `README*.md`, `ROADMAP.md`, `TODO.md`, `WIKI.md`, `walkthrough.md`, and `SPARKVE-HYPERVISOR-2027-MASTER_TASK_LIST_PLAN.md`.

## [0.3.0] — `2027-01-01` (TSDB History, AES-256-GCM Backup/GFS, ABAC, mTLS PKI, Multi-Tenant Quotas, Network Rollback, VirtIO Verifier, LXC Spec, DB Manifest & VMA Parser)

### Added

- **Bounded Historical TSDB (`OBS-02`, `backend-go/internal/tsdb/` + `GET /api/telemetry/history`):** Thread-safe downsampled `1h`/`24h`/`7d`/`30d` ring buffers fed directly by `StartTelemetryLoop` (zero fabricated points).
- **Backup Crypto & GFS Retention (`BKP-01`/`BKP-02`, `backend-go/internal/backup/`):** Authenticated `SPKVBKP1` AES-256-GCM envelope encrypt/decrypt with AAD, SHA-256 digest, and deterministic daily/weekly/monthly `SelectGFS` retention.
- **ABAC Policy Engine (`IAM-03`, `backend-go/internal/abac/`):** Deny-overrides-allow authorization over hierarchical scopes with wildcard segments and tenant isolation.
- **mTLS PKI CA (`IAM-04`/`AGENT-02`, `backend-go/internal/pki/`):** ECDSA P-256 root CA, SAN node cert signing, revocation registry, and strict TLS 1.3 `ServerMTLSConfig`.
- **Multi-Tenant Quota & Showback (`TEN-01`, `backend-go/internal/tenant/`):** Hard resource ceiling verification (`vCPUs`, RAM, storage, VMs) and monthly showback estimator.
- **Transactional Network Config Rollback (`NW-01`, `backend-go/internal/netapply/`):** `os.OpenRoot` atomic backup/`fsync`/rename with automatic rollback on apply or connectivity verification failure.
- **VirtIO-Win `0.1.302` Catalog & SHA-256 Verifier (`WIN-02`, `backend-go/internal/catalog/` + `GET /api/catalog/virtio-win`):** All 9 official driver families including `qxldod` + `os.OpenRoot` checksum check.
- **Separate LXC cgroups v2 Spec Engine (`LXC-01`, `backend-go/internal/lxc/`):** Unprivileged ID mapping, `/var/lib/lxc/` rootfs confinement, anti-CRLF validation (`ADR-005`).
- **SQL Migration Manifest Verifier (`ARCH-05`, `backend-go/internal/db/migrate.go`):** Ordered forward SQL discovery + SHA-256 integrity manifest.
- **Proxmox VMA Header Parser (`MIG-04`, `backend-go/internal/vma/`):** Bounded `VMA\0` big-endian header validation.

## [0.2.0] — `2027-01-01` (Enterprise Core Packages: Prometheus, Advisory DRS, HA State Machine, Reconciler, TOTP MFA, Sysfs Inventory, QEMU A–L, Go SDK, Hardening & `.deb`/SBOM)

### Added

- **Prometheus Metrics Exporter (`OBS-01`, `backend-go/internal/metrics/` + `GET /api/metrics`):** OpenMetrics `0.0.4` output (Bearer `cluster:read` protected) covering CPU, RAM, disk, load, uptime, running VMs, Corosync quorum, etcd health, Ceph health, SSE hub counters, and 26 subsystem readiness gauges, plus `deploy/observability/{sparkve-alerts.yml,grafana-dashboard.json}`.
- **Advisory-First DRS Engine (`MIG-03`, `backend-go/internal/drs/` + `GET /api/cluster/drs/recommendations`):** Deterministic read-only placement scorer honoring maintenance evacuation, RAM/CPU thresholds, and `anti-affinity:<tag>` VM constraints (never migrates automatically).
- **Fail-Closed HA State Machine & N+1 Admission Check (`HA-02`, `backend-go/internal/ha/` + `GET /api/cluster/ha/admission`):** Enforces `Healthy → Suspected → FencingPending → FencingConfirmed → Recovering → Recovered/Failed` (forbids skipping fencing) and evaluates single-node failure RAM surplus.
- **ADR-007 VM Reconciler (`HYP-03`, `backend-go/internal/reconcile/`):** Deterministic `desired` vs `observed` drift planner emitting `start`, `stop`, `create_missing`, `resize`, and `report_unmanaged` actions without mutating observed state.
- **RFC 6238 TOTP MFA (`IAM-02`, `backend-go/internal/totp/`):** Constant-time 6-digit TOTP generator/verifier with `otpauth://` URI helper verified against RFC 6238 Appendix B test vector.
- **Extended Linux Sysfs Hardware Inventory (`AGENT-01`, `backend-go/internal/agent/hardware.go` + `GET /api/host/hardware`):** Probes NUMA nodes, IOMMU groups, hugepages, TPM presence, and PCI/GPU devices directly from `/sys`.
- **QEMU Hardware Profiles A–L (`HYP-02`, `backend-go/internal/kvm/qemu.go`):** Added `virtio-scsi`, `sata`, `ide`, `scsi`, `OVMF_CODE_4M.secboot.fd` (`smm=on`), multiqueue NIC (`mq=on`), conditional `DisableBalloon`, `USBTablet`, and validated `ISOFile` basename flags.
- **Official Go SDK (`ECO-01`, `backend-go/pkg/sparkveclient/`):** Stdlib-only client with TLS 1.2+, CA bundle support, no embedded credentials, no redirects, `16 MiB` response cap, and typed helpers.
- **Production Deployment, Packaging & Supply Chain (`HOSTSEC-01`, `SC-01`, `INS-01`/`02`, `ECO-03`):** Added hardened `deploy/systemd/sparkved.service`, `deploy/apparmor/usr.local.bin.sparkved`, strict-mode `deploy/installer/install-sparkve-debian13.sh` (`--dry-run` + rollback trap), `deploy/packaging/build-deb.sh` (`.deb` + `.sha256`), `deploy/ansible/playbook.yml`, and CycloneDX SBOM (`sbom.cdx.json`) artifact generation in `.github/workflows/ci.yml`.

## [0.1.10] — `2027-01-01` (`sparkve-cli`, Firewall Toggle Bug Fix, Modal A11y & Edit CRUD UIs, Go Handler Split & `ADR-008`/`ADR-009`)

### Added

- **`sparkve-cli` (`ECO-01`, `backend-go/cmd/sparkve-cli/{main,main_test}.go`):** Stdlib-only, zero-CGO Go CLI client for `sparkved` reading `SPARKVE_TOKEN` strictly from environment (never CLI flags), enforcing TLS 1.2+ certificate verification (`SPARKVE_CA_FILE` opt-in), disabling redirects, capping responses at `16 MiB`, and covering `health`, `overview`, `nodes`, `vms`, `vm <op> <id>`, `storages`, `networks`, `firewall`, `snapshots`, `backups`, `capabilities`, `audit-verify`, and `db-status`. Built and published in `.github/workflows/ci.yml`.
- **Edit CRUD UIs & Modal Accessibility (`HYG-05`):** Added `Edit` forms (`PUT`) for **Firewall Rules**, **IPAM Pools**, **Snapshot Policies** (+ enable/disable toggle), **VMware Profiles**, and **Proxmox Profiles**; added `role="dialog"`, `aria-modal="true"`, `aria-labelledby`, and `Escape` dismissal across `FirewallView`, `VMwareView`, `ProxmoxView`, and the `App.tsx` `/` search modal, plus a Copy button on `/etc/nftables.conf` preview.
- **`ADR-008` & `ADR-009` (`docs/SPARKVE_ENGINEERING_DECISIONS.md`):** Recorded single-binary Go + embedded React UI (`server.ts` dev-only, Rust/C post-`v1.0`, `HA Restart != vSphere FT`) and Debian 13 Stable kernel baseline + `CVE-2026-137688` cold power-cycle policy.
- **Regression Tests (`backend-go/internal/api/router_test.go`):** Added `TestFullPutEditContractsFirewallIPPoolAndSnapshots` and `503` (not `501`) assertions on `/api/backups/{id}/run` and `/api/backups/archives/{id}/restore`.

### Fixed

- **Firewall Enable/Disable Toggle Against Go `sparkved` (`src/components/FirewallView.tsx`):** Previously sent partial `{ enabled }` payload which failed Go strict validation with `400 invalid firewall rule`; now sends full rule payload.
- **IPAM Pool Defaults (`src/components/NetworksView.tsx`):** Replaced hardcoded `10.20.50.*` initial state values with placeholders per ADR-001.
- **`SettingsView` (`src/components/RBACSettingsView.tsx`):** Updated migration display from `0001 & 0002` to `0001, 0002 & 0003 (incl. *.down.sql)` and accurate Go/TS password hashing details.

### Changed

- **Modularized Go REST Router (`ARCH-02`):** Extracted `handlers_storage.go` (`352L`), `handlers_network.go` (`496L`), and `handlers_backups.go` (`102L`) from `backend-go/internal/api/router.go` (`1974L → 1070L`).
- **Eliminated Duplicate MegaLinter Runs:** Removed the redundant `megalinter` job and `run_megalinter` input from `.github/workflows/ci.yml`; `.github/workflows/mega-linter.yml` is now the single dedicated MegaLinter `v10.2.0` workflow.
- **Enabled Automatic GitHub Actions:** Switched `ci.yml` (`push` on `main`/`v*`, `pull_request`), `mega-linter.yml` (`push` on `main`, `pull_request`), and `codeql.yml` (`push` on `main`, `pull_request`, weekly `schedule`) to automatic triggers (retaining `workflow_dispatch` for optional manual re-runs).
- **Updated `README.md` & `README.id.md`:** Added live GitHub Actions workflow status badges and replaced legacy `v6-*.png` embeds with the full 30-screenshot `v0.1.9` gallery in `docs/screenshots/` (host IPs/MACs redacted to RFC 5737 / RFC 3849).
- Synchronized **`0.1.10`** across code, CLI, OpenAPI `3.1.0`, and all `docs/SPARKVE_*.md`, `DOCNOTE.md`, `WIKI.md`, `ROADMAP.md`, `TODO.md`, `walkthrough.md`, and `SPARKVE-HYPERVISOR-2027-MASTER_TASK_LIST_PLAN.md`.

## [0.1.9] — `2027-01-01` (Full 38-Pillar Audit: Public CI Green, Deadlock-Free Live Overview Envelopes, CWE-200 Health Redaction & Mobile `dvh`/Favicon)

### Fixed

- **Critical UI State Regression Across 35 Mutating Go Handlers (`backend-go/internal/api/{router,handlers_images,handlers_enterprise}.go`)**: Every create/update/delete route for storage pools, Cloud-Init templates, networks, IP pools, backups, ISO images, orchestrators, Ceph plans, firewall rules, snapshot policies, integrations, and migrations previously returned `store.buildOverviewLocked()` (hardcoded `instances: []`, `standalone-local`, and missing `hostPools`/`corosync`/`etcd`/`ceph` live state). Refactored all 35 handlers to release `store.mu` before calling `store.buildOverview()` (copying structs/maps to stay `-race` safe), keeping live VMs and 3-node cluster telemetry intact on every mutation.
- **Consistent `503` Contract (`router.go`)**: Changed `unavailableVM` fallback from `501 Not Implemented` to `503 Service Unavailable` (`BACKEND_UNAVAILABLE`) for unwired `migrate`/`migrate-rbd`/backup execution endpoints so runtime matches `docs/openapi.yaml`.
- **Responsive Mobile Viewport & Missing Favicon (`index.html`, `src/App.tsx`, `src/components/{AuthGate,ErrorBoundary}.tsx`)**: Added `viewport-fit=cover`, inline SVG SparkVE favicon (matching CSP `img-src 'self' data:` and eliminating `GET /favicon.ico` HTML fallback), accurate `linux-zabbly` meta description, `min-h-dvh` dynamic viewport height, and safe-area-aware mobile toast insets.

### Security

- **`CWE-200` Public Health Information Exposure (`backend-go/internal/api/router.go`)**: Redacted internal RFC1918 `etcd` endpoint URLs (`endpoints` / `unhealthy`) from unauthenticated `GET /api/health` responses (`configured`, `total`, `healthy` remain); authenticated `/api/cluster/overview` retains full details.
- Added regression tests in `backend-go/internal/api/router_test.go` covering public `/api/health` redaction, mutation live-instance preservation, and `503` `migrate-rbd`.

### Changed

- Transitioned `alsyundawy/SparkVE-HyperVisor` to **`PUBLIC`** visibility (verified clean against git-history secret and lab-exposure scans).
- Aligned all GitHub Actions workflows to **public open-source standard** with manual-only `workflow_dispatch` triggers, SHA-pinned latest actions, and least-privilege permissions (`ci.yml`, `mega-linter.yml`, `codeql.yml`).
- Resolved all 7 MegaLinter `v10.2.0` findings (`docs/openapi.yaml` 19 Spectral `path-params`, `.checkov.yml`, `.yamllint.yml`, `.htmlhintrc`, `src/utils/sparkve.test.ts` dynamic negative URL, Go `revive` doc comments + `APIToken*` naming, `tsconfig.json` Prettier) and disabled duplicate `GO_GOLANGCI_LINT` inside MegaLinter (runs on Go `1.27.5` in `ci.yml`). Verified all 3 workflows (8/8 jobs) green on `8b06896` before purging run history and artifacts.
- Rebuilt `walkthrough.md` and synchronized **`0.1.9`** across code, OpenAPI `3.1.0`, and all documentation (`DOCNOTE.md`, `WIKI.md`, `ROADMAP.md`, `TODO.md`, `README*`, `docs/SPARKVE_*.md`).

### Removed

- Purged obsolete GitHub Actions workflow run history and artifacts before and after verifying all 3 workflows pass cleanly. (Active test suites `8 × *_test.go` / `3 × *.test.ts` and README screenshots `v6-*.png` were preserved; zero obsolete test files exist.)

## [0.1.8] — `2027-01-01` (69-Pillar Audit: Real Disk & Cloud-Init Seed Provisioning, Live VM Resize, Snapshot Runner, HTTP/2 + Gzip CWV)

### Added

- **Real VM Disk & NoCloud Seed ISO Provisioning (`backend-go/internal/hypervisor/provision.go`, `libvirt.go`)**: `ProvisionDomainDisk` creates real sparse `qcow2`/`raw` disks (`qemu-img create`, never overwriting existing files) or Ceph-RBD format v2 volumes (`agent.CreateRBDImage`) with atomic rollback on `DomainDefineXML` failure; `BuildCloudInitISO` writes validated `user-data`/`meta-data` in private `0700` temp dirs and generates seed ISOs via `cloud-localds`/`genisoimage` confined to `SPARKVE_ISO_DIR`.
- **Live `POST /api/instances/cloudinit` & `PUT /api/instances/{id}` (`backend-go/internal/api/router.go`)**: Wired Cloud-Init template deployment (disk + seed ISO + CD-ROM XML + libvirt define) and live VM resource updates (`UpdateDomainXMLResources`: bounded `1..256` vCPU and `1..2048` GiB RAM).
- **Live `POST /api/snapshots/run` (`backend-go/internal/api/handlers_enterprise.go`)**: Runs real libvirt snapshots across domains matching `policyId` or `targetScope` (`all-running-vms`, `all-vms`, or exact VM name).

### Performance & Infrastructure

- **Core Web Vitals (LCP/TTFB):** Enabled **`http2 on;`** and **Gzip level 6** compression (`text/plain`, `text/css`, `application/json`, `application/javascript`, `image/svg+xml`) in Nginx on `node1`, shrinking JS/CSS payload transfer over HTTPS.
- Granted `root:sparkve` `0775` permissions on `/sparkve-zfs/vms` & `/sparkve-zfs/backups` and added them to `ReadWritePaths` in `sparkved.service` on all 3 nodes.

### Fixed

- Fixed critical `go-libvirt` RPC bug: changed `ConnectListAllDomains(0, 0)` (which returned count only, hiding every defined VM) to `ConnectListAllDomains(1, ConnectListDomainsActive|ConnectListDomainsInactive)` in `backend-go/internal/hypervisor/libvirt.go`.
- Fixed `seedISOPath` traversal validation order in `BuildDomainXMLWithSeed` (check `..` before `filepath.Clean`).
- Updated `POST /api/instances`, `POST /api/instances/{id}/action`, `POST /api/instances/{id}/snapshots/{snapId}/rollback`, and `DELETE /api/instances/{id}` to return refreshed live `buildOverview()` snapshots instead of empty `buildOverviewLocked()` `instances: []`.
- Synchronized version **`0.1.8`** across code, OpenAPI 3.1, and all documentation.

## [0.1.7] — `2027-01-01` (Full 40-Dimension Audit: UI/Backend Crash Fixes, Upload Deadlines, Libvirt Socket & Nginx Hardening, RBD XML)

### Added

- **Interactive RBD Create & ISO Upload UI (`src/components/StorageImagesView.tsx`, `src/App.tsx`)**: Added live **Create RBD Volume** form (`POST /api/storages/{id}/rbd-images`) in the RBD browser modal and real multipart **Upload ISO / Image** modal (`POST /api/images/upload`, `512 MiB` streaming cap, SHA-256 display).
- **Live Safe Ceph Operations UI (`src/components/CephManagementView.tsx`)**: Added **Refresh Live Status** (`action: "refresh"`) and **Scrub Pool** (`action: "scrub-pool"`) controls wired directly to `POST /api/ceph/actions`; removed the `export-keyring` button so keyrings are never exposed via HTTP.
- **Ceph-RBD Disk Format in Libvirt XML (`backend-go/internal/hypervisor/libvirt.go`)**: Added validated `<disk type='network'><source protocol='rbd' name='pool/name'/>` support to `BuildDomainXML` with unit test coverage in `libvirt_test.go`.

### Fixed

- **Critical RBD Browser Crash & `FormData` Header Bug**: Aligned `RBDImage` in `src/types/sparkve.ts` and `agent.RBDImageInfo` (`sizeGb` added from `sizeBytes`), eliminated `img.usedGb.toFixed(1)` crash in `StorageImagesView.tsx`, guarded `handleDeleteRbd` when Go returns `{ deleted: true }` without `overview`, and preserved browser multipart boundaries in `apiFetch` when `body instanceof FormData`.
- **Large ISO Upload Timeout & Nginx Body Limit**: Extended per-request read/write deadlines (`15m`) via `http.ResponseController` inside `POST /api/images/upload` ([handlers_images.go](backend-go/internal/api/handlers_images.go)) so uploads are not killed by `main.go`'s `ReadTimeout: 15s` / `WriteTimeout: 30s`, and added a scoped `location = /api/images/upload` block (`client_max_body_size 512m; proxy_request_buffering off; proxy_read_timeout 900s;`) on `node1` Nginx.
- **PostgreSQL & Libvirt Hygiene**: Checked `rows.Err()` after scanning `schema_migrations` in `backend-go/internal/db/postgres.go`, removed synthetic `CreatedAt: time.Now().UTC()` in `LibvirtDriver.ListDomains`, and added `'maintenance'` to `ClusterNode.haState`.

### Security

- **Hardened `libvirtd.socket` & `libvirtd-ro.socket` (`CVE-2026-15268` surface)** via systemd drop-ins (`SocketGroup=libvirt`, `SocketMode=0660`) across all 3 cluster nodes (`node1`–`node3`), replacing world-accessible `0666` sockets while keeping `sparkve` connected.
- Synchronized version **`0.1.7`** across source, OpenAPI 3.1, and documentation.

## [0.1.6] — `2027-01-01` (Live Ceph-RBD CRUD, Quorum-Safe Maintenance, Streaming ISO Upload, Live Storage Verification & Dead-Code Cleanup)

### Added

- **Live Ceph-RBD Browser & Volume CRUD (`backend-go/internal/agent/rbd.go`, `api/router.go`)**: Wired `GET /api/storages/{id}/rbd-images`, `POST /api/storages/{id}/rbd-images` (format v2, `1..65536 GiB`), and `DELETE /api/storages/{id}/rbd-images/{imageName}` directly to zero-shell `rbd` CLI with strict pool/image regex validation (`503 CEPH_UNAVAILABLE` when absent).
- **Quorum-Safe Node Maintenance Toggle (`GET`/`POST /api/nodes/{id}/maintenance`)**: Persists `maintenanceNodes` durably in `state.json`, surfaces `status: "maintenance"` across federated `nodes` in `GET /api/cluster/overview`, and refuses `409 QUORUM_REQUIRED` if toggling would leave remaining votes below Corosync quorum (`503 CLUSTER_UNAVAILABLE` when Corosync absent).
- **Streaming Bounded ISO/Image Upload (`backend-go/internal/api/handlers_images.go`, `POST /api/images/upload`)**: Zero-RAM-buffer `MultipartReader` upload confined via `os.OpenRoot(SPARKVE_ISO_DIR)` (default `/sparkve-zfs/isos`), `512 MiB` hard cap (`413`), strict extension allowlist (`.iso`, `.qcow2`, `.raw`, `.img`), streaming SHA-256 checksum, atomic temp+`Sync()`+`Rename()`, duplicate `409` guard, and live disk directory merge on `GET /api/images`.
- **Safe Live Ceph Actions (`POST /api/ceph/actions`)**: Added `refresh`/`status` (cache-bypassing `agent.ProbeCephStatusFresh()`) and `scrub`/`scrub-pool` (`agent.ScrubCephPool`), explicitly refusing unsupported/destructive actions (`bootstrap`, `add-osd`, `export-keyring`, etc.) with `400`.
- **Live Storage Verification & `secretRef` Parity (`POST`/`PUT`/`GET /api/storages`)**: Enforced `isValidSecretRefGo` (`env:`/`vault:` only) matching `server.ts`, lock-free verification against live OpenZFS (`zpool list -Hp`) and Ceph-RBD pools (`rbd ls`), and truthful `verified`/`metadataOnly`/`usedGb` reporting.

### Fixed

- Removed dead symbols `models.Node`, `NodeStatus`/`NodeOnline`/`NodeMaintenance`/`NodeOffline` (`backend-go/internal/models/types.go`), and `VerifyAuditChain` (`backend-go/internal/api/router.go`).
- Updated stale PostgreSQL subsystem label in `backend-go/internal/agent/discovery.go` to reflect the live `pgx/v5` driver wiring.
- Synchronized `endpointCapabilities`, `docs/openapi.yaml`, and all documentation to **`0.1.6`**.

## [0.1.5] — `2027-01-01` (Live 3-Node Production Cluster: Corosync, etcd, PostgreSQL 17, Ceph 18.2.7, Peer Federation & `ufw`)

### Added

- **Live 3-Node Corosync `3.1.9` Quorum (`knet`, AES-256/SHA-256 on `10.200.0.101–103`)**: `Nodes: 3`, `Total votes: 3`, `Quorum: 2`, `Quorate: Yes` — probed live by `agent.ProbeCorosyncQuorum()`.
- **Live 3-Node etcd `3.7.5` Consensus (`10.200.0.101–103:2379/2380`)**: Hardened systemd unit (`User=etcd`, `ProtectSystem=strict`), `3/3` healthy endpoints — probed live by `agent.ProbeEtcdHealth()` via strict loopback/RFC1918 IP-pinned HTTP/1.1 helper (`clusterGetJSON`, zero DNS, zero redirects, zero `gosec` issues).
- **Live PostgreSQL `17.12` + `pgx/v5 v5.14.1` (`backend-go/internal/db/postgres.go`, `CVE-2026-41889` patched)**: Bound strictly to `127.0.0.1,10.200.0.101` (`scram-sha-256`). Empirically verified `0001 → 0002 → 0003` UP, `audit_log` `DELETE` immutability trigger rejection, `0003 → 0002 → 0001` DOWN rollback, and clean re-UP. Surfaced in `GET /api/health` and `GET /api/system/db-status`.
- **Live 3-Node Ceph `18.2.7` (Reef) on Raw `3× 100 GB /dev/sdc`**: Native `ceph-mon` ×3 (quorum `node1,node2,node3`), `ceph-mgr` ×2 (`node1` active, `node2` standby), `ceph-osd` BlueStore ×3 (`3 up, 3 in`, `300 GiB` raw), hardened `auth_allow_insecure_global_id_reclaim false`, replicated `sparkve-rbd` pool initialized, probed live via `agent.ProbeCephStatus()` (`GET /api/ceph/status` returns live `200`) and rendered in `CephMonitorView.tsx`.
- **Live 3-Node Peer Telemetry Federation (`backend-go/internal/agent/peers.go`)**: `node1` aggregates live `ClusterNodeView` metrics from `node2` (`10.200.0.102:8080`) and `node3` (`10.200.0.103:8080`) over the private mesh using a shared CSPRNG Bearer token (`SPARKVE_CLUSTER_TOKEN`), zero public exposure on `node2`/`node3`.
- **Host Firewall Hardening (`ufw`) on All 3 Nodes**: `default deny incoming`, SSH management port + `ens224` private cluster mesh allowed on all 3 nodes (`80/443` only on `node1`).

### Changed

- Deployed **`sparkved v0.1.5`** (`14M` static zero-CGO binary with embedded React 19 UI) across **all 3 nodes** (`node1` behind Nginx Let's Encrypt HTTPS at `https://sparkve.example.com`, `node2`/`node3` private-only).
- Synchronized version **`0.1.5`** across source, OpenAPI 3.1, and all documentation.

## [0.1.4] — `2027-01-01` (Zero Transitive Advisories, Lazy Route Chunks, Live ZFS/NIC UI, Reboot/Suspend/Resume & `handlers_enterprise.go`)

### Added

- **Live Host OpenZFS Pools Panel (`src/components/StorageImagesView.tsx`, `src/types/sparkve.ts`)**: Surfaces real `zpool list -Hp` data (`hostPools`, e.g., `sparkve-zfs` `ONLINE`) directly in **Storages** and inside `GET /api/cluster/overview`.
- **Live Host Network Interfaces Panel (`src/components/NetworksView.tsx`)**: Surfaces real `/proc/net/dev` & OS interface table (`ens192`, `ens224`, MAC, IPv4, RX/TX MiB) directly in **Networks & IPAM**.
- **Full Libvirt Domain Power Controls (`backend-go/internal/hypervisor/driver.go`, `libvirt.go`, `api/router.go`)**: Added `RebootDomain` (`DomainReboot` / `DomainReset`), `SuspendDomain` (`DomainSuspend`), and `ResumeDomain` (`DomainResume`) mapped to `POST /api/instances/{id}/action` (`reboot`, `reset`, `pause`/`suspend`, `resume`).
- **Modular Go Enterprise Handlers (`backend-go/internal/api/handlers_enterprise.go`)**: Extracted 773 lines (Orchestrators, Ceph, Firewall, Snapshot Policies, Integrations, VMA Scanner, Migrations, System Updates, Terminal Diagnostics) out of `router.go` (`ARCH-02`).

### Security

- Upgraded transitive Go modules **`golang.org/x/crypto` (`v0.48.0 → v0.62.0`)** and **`golang.org/x/sys` (`v0.41.0 → v0.51.0`)**, eliminating all **16 package-level `govulncheck` advisories** (`GO-2026-6355`, `6354`, `6303`, `5033`, `5023`, `5021`, `5020`, etc.).

### Performance

- **Route-Level Code Splitting (`src/App.tsx`)**: Converted 23 secondary views and modals to `React.lazy` + `<Suspense>` (keeping `AuthGate`, `LiveClock`, `Sidebar`, and `OverviewView` eager), shrinking the initial entry bundle below Vite's 500 kB threshold for improved LCP/TTI.

### Fixed

- Normalized `MD022`/`MD032`/`MD012` formatting directly inside local repository `.md` files so `markdownlint-cli2 "**/*.md"` passes **`Summary: 0 issues in 0 files`** without `--fix`.
- Synchronized version **`0.1.4`** across code, OpenAPI 3.1, and all documentation.

## [0.1.3] — `2027-01-01` (Live Pure-Go `go-libvirt`, OpenZFS Probe, SSE Hub, PG19 `0003` & Full Linter Audit)

### Added

- **Pure-Go `LibvirtDriver` (`backend-go/internal/hypervisor/libvirt.go` & `libvirt_test.go`)**: Zero-CGO RPC/XDR integration via `github.com/digitalocean/go-libvirt` over `/var/run/libvirt/libvirt-sock` (`SPARKVE_LIBVIRT_SOCKET` / `SPARKVE_DISABLE_VHOST_NET`). Implements live `Capabilities`, `ListDomains`, `CreateDomain` (validated XML-escaped `<domain type='kvm'>`, `q35`, OVMF dual `pflash`, Windows Hyper-V enlightenments, optional `<driver name='qemu'/>` `CVE-2026-137688` mitigation, vTPM 2.0, QGA channel), `StartDomain`, `ShutdownDomain` (graceful & forced), `CreateSnapshot`, `RollbackSnapshot`, and `DeleteDomain` (keeping NVRAM/TPM safe). Multi-node `MigrateDomain` honestly fails closed until Track 6 TLS migration + Corosync leases.
- **Live OpenZFS Pool Probe (`backend-go/internal/agent/zfs.go` & `zfs_test.go`)**: Constant-argv `zpool list -Hp -o name,size,alloc,free,health` with 30s TTL cache surfaced in `GET /api/host/discovery` and `GET /api/storages` (`hostPools`).
- **Real-Time SSE Event Stream (`backend-go/internal/events/hub.go`, `hub_test.go`, `GET /api/events`)**: Authenticated `text/event-stream` hub with monotonic `seq`, bounded replay buffer (`Last-Event-ID` / `?since=`), keepalive heartbeats, backpressure drop counter, and `SetWriteDeadline(time.Time{})`. Wired directly to real audit events inside `recordAuditLocked()`.
- **PostgreSQL 19 Migration `0003` & Rollback Scripts (`backend-go/migrations/`)**: Added `0003_constraints_triggers_migrations.sql` (`schema_migrations`, `audit_log` append-only immutability trigger, `CHECK` constraints for non-negative sizes/expiry/priority/PBKDF2 iterations/`env:`/`vault:` `secret_ref`, and `connected`/`verified` integration statuses) plus `0001`–`0003` `*.down.sql` rollback scripts. *(Documented `pgx/v5 >= v5.9.2` requirement for `CVE-2026-41889`; runtime PG19 driver deferred until DB instance is provisioned.)*
- **Monolith Helper Extraction (`backend-go/internal/api/validators.go`)**: Extracted pure validation, CIDR/IPAM, firewall port, SSRF, and JSON helpers out of `router.go` (`ARCH-02`).
- **Repository Markdown Lint Config (`.markdownlint-cli2.jsonc`)** and updated [`docs/openapi.yaml`](./docs/openapi.yaml) (`v0.1.3`, fixed YAML syntax error on `/api/integrations/{provider}` `post.summary`, documented `/api/events`, live `/api/instances`, and ZFS `hostPools`).

### Changed

- Auto-wired `LibvirtDriver` in `backend-go/cmd/sparkved/main.go` (falls back honestly to `UnavailableDriver` `503` when libvirt socket is unreachable) and wired `/api/instances` `GET`, `GET /{id}`, `POST`, `POST /{id}/action`, `POST /{id}/snapshots/{snapId}/rollback`, and `DELETE /{id}` to real driver calls.
- Removed residual Google AI Studio / `compile_applet` / `lint_applet` phrasing from `README.md`, `README.id.md`, `DOCNOTE.md`, and `walkthrough.md`.
- Bumped version to **`0.1.3`** across `package.json`, `server.ts`, `src/components/Sidebar.tsx`, `backend-go/internal/api/router.go`, `router_test.go`, `docs/openapi.yaml`, `README.md`, `README.id.md`, `WIKI.md`, `DOCNOTE.md`, `ROADMAP.md`, `TODO.md`, and `docs/SPARKVE_*.md`.

### Fixed

- Fixed YAML syntax error in `docs/openapi.yaml` (`env:/vault:` unquoted colon inside flow mapping).
- Fixed `gosec` `G115` (`maxMemKiB` overflow bound in `libvirt.go`) and `G706` (static log strings in `main.go`) with zero `#nosec`.

## [0.1.2] — `2027-01-01` (Track 1 Single-Binary Go Control Plane, OpenAPI 3.1 & Live VIP Deploy)

### Added

- **`ARCH-07` Single-Binary Go + Embedded React 19 UI (`backend-go/cmd/sparkved/{main,embed_ui,embed_ui_stub}.go`)**: Optional `-tags embedui` `//go:embed all:dist` build produces a `9.2M` statically linked `sparkved` (`CGO_ENABLED=0 -trimpath -ldflags="-s -w"`) with immutable `/assets/*` caching, SPA fallback (never intercepting `/api/*`), `os.OpenRoot` `SPARKVE_STATIC_DIR` override, and background 5s telemetry loop — zero Node.js runtime required in production.
- **`ARCH-04` Full Go Auth, Persistence & Catalog Parity**:
  - `backend-go/internal/api/auth.go`: Zero-dependency Go `1.27.5` stdlib `crypto/pbkdf2` (`pbkdf2-sha256`, `600,000` iterations, 16-byte CSPRNG salt, `subtle.ConstantTimeCompare`), sliding-window `LoginRateLimiter` (`maxKeys=10_000`), CSPRNG opaque `svs_`/`svk_` tokens (SHA-256 digests at rest), fail-closed `os.OpenRoot` `state.json` persistence with `0600` atomic temp+`Sync()`+`Rename()`, optional HMAC-SHA256, `.corrupt.<ts>` forensic copy, and full `/api/auth/{status,setup,login,me,logout,users,users/{id},tokens,tokens/{id}}` routes.
  - `backend-go/internal/api/windows_profiles.go`: `GET /api/windows/profiles` (Profiles A–L, VirtIO-win `0.1.302`, `qxldod`, `benchmarksVerified: false`).
  - `backend-go/internal/agent/discovery.go`: Rewritten zero-dep Linux `/proc` & `syscall.Statfs` collector with 30-point ring buffer (excluding `lo`/`veth*`/`docker*`/`br-*`), 26 subsystem probes (30s TTL cache), constant-command `probeQEMUVersion()` (5m cache), and `b <= 0` guard in `readKernelRelease()`.
  - `backend-go/internal/api/router.go` & `router_test.go`: Wired `GET /api/host/discovery`, `GET /api/telemetry`, full `ClusterOverview`-shaped `GET /api/cluster/overview`, `"overview"` envelopes on 21 mutating resource handlers, `5/5` allowlisted read-only terminal diagnostics (`uname`, `uptime`, `memory`, `network`, `subsystems`), `persistLocked()` inside `recordAuditLocked()`, and `TestGoAuthPersistenceWindowsAndDiscovery` (`-race` PASS).
- **`ARCH-03` OpenAPI 3.1.0 Contract (`docs/openapi.yaml`)**: Documents control-plane routes, RBAC permissions, error envelopes, and honest `503` availability modes.
- **Live VIP HTTPS Deployment (`https://sparkve.example.com`)**: Deployed `sparkved v0.1.2` on `node1.example.com` (Debian `13.8`, Linux `7.3.11-zabbly+`, QEMU `11.1.4`, libvirt `12.9.0`) as a hardened `systemd` unit (`sparkve` user in `kvm,libvirt`, `ProtectSystem=strict`, `NoNewPrivileges=true`, `SPARKVE_ADMIN_PASSWORD` + `SPARKVE_STATE_HMAC_KEY` CSPRNG inside `/etc/sparkve/sparkve.env` `0600`) behind IPv4-only Nginx with Let's Encrypt TLS (`certbot`, valid until `2027-04-01`, HTTP→HTTPS `301`, HSTS/CSP/XFO/nosniff verified, `/api/auth/setup` `409`, `/api/storages` & spoofed `X-SparkVE-Role` `401`).
- Updated [`docs/DEPLOYMENT_GUIDE.md`](./docs/DEPLOYMENT_GUIDE.md) with secret-free single-binary systemd + IPv4-only Nginx/Certbot HTTPS deployment steps.

### Changed

- Bumped version to **`0.1.2`** across `package.json`, `server.ts`, `src/components/Sidebar.tsx`, `backend-go/internal/api/router.go`, `router_test.go`, `README.md`, `README.id.md`, `WIKI.md`, `DOCNOTE.md`, `ROADMAP.md`, `TODO.md`, and `docs/SPARKVE_*.md`.
- Removed unused `resolveToken` helper from `backend-go/internal/api/router.go`.
- Verified `0` `golangci-lint`, `0` `gosec` (`0 nosec`), `0` `govulncheck`, `31/31` TS tests, `7/7` Go `-race` tests, and Playwright E2E directly against the native Go `/tmp/sparkved-embed` binary (`8/8` views at `1440px` & `360px`, zero Node.js runtime).

## [0.1.1] — `2027-01-01` (Track 0 Security Hardening, Zero-Dummy & Verified Lab Baseline)

### Added

- [`docs/DEPLOYMENT_GUIDE.md`](./docs/DEPLOYMENT_GUIDE.md): Complete secret-free 3-node Debian 13.8 nested cluster deployment runbook (vSphere prep, `trixie-backports` QEMU `11.1.4` / libvirt `12.9.0` / OpenZFS `2.4.5`, post-clone identity & `libvirtd` credential fix, IPv4-only config, `ens224` `/28` private network, `2× 100 GB` ZFS/Ceph raw disks, SHA-256 verified Go `1.27.5` / Bun `1.5.0` / Node `v26.15.1` / etcd `3.7.5`, and DNS layout for `sparkve.example.com` / `node1`–`node3.example.com`).
- `src/server/server.test.ts` (`QA-01`): Real HTTP integration suite covering security headers (`CSP`, `X-Frame-Options: DENY`, `nosniff`), `401` on spoofed `X-SparkVE-Role`, JSON error middleware, one-time `/api/auth/setup` lock, CRLF injection rejection, scoped `nftables` preview, `env:`/`vault:` `secretRef` enforcement, hex-canonicalized `::ffff:7f00:1` SSRF block, backslash VMA scan rejection, allowlisted terminal diagnostics, audit verification, and fail-closed corrupt `state.json` locking.
- `backend-go/internal/kvm/qemu.go` (`CVE-QEMU-01`): Added `BuildQEMUArgsWithOptions` and `QEMUOptions{DisableVhostNet}` (tested in `qemu_test.go`).
- `PUT /api/snapshots/policies/:id` parity route in both `server.ts` and `backend-go/internal/api/router.go`.
- Even-node `corosync-qnetd` QDevice warning banner restored in `ClusterHAView.tsx`.

### Security

- **`SEC-FIX-01` (Critical)**: Made `DurableStore.load()` fail-closed (`lockedReason`, forensic `.corrupt.<ts>` copy, `persist()` refusal while corrupted, optional `SPARKVE_STATE_HMAC_KEY`); `/api/auth/setup` returns `503 STATE_STORE_LOCKED` on integrity failure.
- **`SEC-FIX-02` (High)**: Closed CRLF/directive injection in `/etc/network/interfaces` preview (`server.ts`, `src/utils/sparkve.ts`, `router.go`) with strict slave/gateway/comment validation and IPv6 `inet6 static` support.
- **`SEC-FIX-03` (High)**: Hardened SSRF guard in TS & Go with DNS lookup resolution, `.local`/`.internal` blocking, and unconditional `::ffff:` IPv4-mapped IPv6 blocking (closing Node URL hex canonicalization `::ffff:7f00:1`); enforced `env:`/`vault:` prefix on integration/storage `secretRef`.
- **`SEC-FIX-04` (High)**: Replaced global `flush ruleset` with scoped `table inet sparkve_filter {}` + `flush table inet sparkve_filter` to protect host Docker/Podman/libvirt tables; aligned multi-port bounds (`1–65535`, `start < end`, max 64 chars) and rendered sanitized comments.
- **`SEC-FIX-05` (High)**: Added expired-entry pruning and `maxKeys` cap (`10_000`) to `LoginRateLimiter`, bounded `envSessions`, called `recordFailure()` on `/api/auth/setup`, and added Express JSON error middleware.
- **`SEC-FIX-06` (High)**: Added `auditAnchorHash` / `auditTruncatedCount` in both TS & Go so deleting leading audit entries invalidates `/api/audit/verify`.
- **`SEC-FIX-07` (Medium)**: Added `Content-Security-Policy`, `X-Frame-Options: DENY`, optional `HSTS` (`SPARKVE_TLS_ENABLED=true`), controlled `SPARKVE_TRUST_PROXY`, Go `io.EOF` trailing JSON rejection, `srv.Shutdown` error logging, `os.OpenRoot` confinement in Go VMA scan, per-entry symlink skip & sanitized errors in TS VMA scan, and typed port validation in `cmd/sparkved/main.go`.
- Resolved all Go static analysis findings: `0` `gofmt`, `0` `go vet`, `0` `golangci-lint` (`QF1003` fixed), `0` `gosec` (`G703`/`G304`/`G706` fixed with zero `#nosec`), `0` `govulncheck`.

### Changed

- Unified current release version to **`0.1.1`** across `package.json`, `server.ts`, `backend-go/internal/api/router.go`, `router_test.go`, `Sidebar.tsx`, `README.md`, `README.id.md`, `WIKI.md`, `DOCNOTE.md`, `ROADMAP.md`, `TODO.md`, and `docs/SPARKVE_*.md`.
- Tightened `package.json` dependency minimum floors to match verified patched versions (`vite ^8.4.6` for `CVE-2026-140097`, `react`/`react-dom ^19.3.1` for `CVE-2026-126187`, `@tailwindcss/vite`/`tailwindcss ^4.3.5`, `@vitejs/plugin-react ^6.4.0`, `@types/react ^19.3.4`, `tsx ^4.23.18`, `typescript ^7.1.2`).
- Cleaned `vite.config.ts` for Vite `8.4.6` / Rolldown (`import.meta.dirname` replacing `__dirname`, `build.rolldownOptions.output.codeSplitting`, removed dead `copy-unbundled-src-assets` plugin and AI Studio comments).
- Updated `.github/workflows/ci.yml`: removed missing `backend-go/go.sum` cache reference, added `gofmt -l`, `govulncheck`, and `golangci-lint` checks (`actionlint` exit `0`).
- Fixed `buildQemuPreviewArgs` (`#vlan=` removed, emitted `virtio-balloon-pci`, `virtio-rng-pci`, `usb-tablet`, and audio flags), added `qxldod` to `VIRTIO_DRIVER_FAMILIES`, aligned `Windows 10` (`eol-legacy`) & `Windows 11` (`26H2`) metadata.
- Added 30s TTL cache to `hostCollector.ts` subsystem probes, excluded `veth*`/`docker*`/`br-*` from throughput deltas, switched to `performance.now()`, moved Go `agent.Discover()` outside `store.mu.RLock()`, added `AbortController` + visibility pause in `App.tsx`, fixed `Sidebar.tsx` Docker badge count, sanitized `pdfExport.ts` filename, preserved `ipDraft` on failed assignment, removed all `eslint-disable` comments in `src/`, and updated `RBACSettingsView.tsx` to cite migrations `0001 & 0002`.
- Aligned Go/TS validation parity (`..` in orchestrator/migration names, `primaryCount 1..7` / `workerCount 0..64`, duplicate `409` checks, IPAM CIDR/range/shrink checks, complete Go `PUT` fields on `networks`, `ip-pools`, `cloudinit-templates`).
- Updated `WIKI.md`, `metadata.json`, and `.env.example` to reflect verified Debian `13.8` backports stack and clean SparkVE-only configuration.

### Removed

- **`SEC-FIX-08` (High)**: Removed simulated QGA console responses (`InstancesView.tsx`), fake migration progress timer (`MigrateVMModal.tsx`), and hardcoded node/IP/pool/user defaults (`CephManagementView.tsx`, `NetworksView.tsx`, `OrchestratorView.tsx`, `MigrationView.tsx`, `VMwareView.tsx`, `ProxmoxView.tsx`, `StorageImagesView.tsx`).
- Removed unused dependencies `@google/genai`, `dotenv`, and redundant Tailwind v4 `autoprefixer` from `package.json` + regenerated canonical `bun.lock`.
- Removed Google AI Studio `MAJOR_CAPABILITY_SERVER_SIDE_GEMINI_API` capability from `metadata.json` and `GEMINI_API_KEY` from `.env.example`.

## [0.1.0] — 2027-01-01

Initial rebased repository baseline for **SparkVE-HyperVisor** (squashed to root commit and tagged `v0.1.0`). Previous draft version labels (`2.0.0`, `3.11.10`, `3.11.11`) have been consolidated into this single `0.1.0` initial baseline ahead of Track 0 hardening and bare-metal Debian 13 KVM validation.

### Added

- **Control-Plane Web UI (`src/`, 30 `.tsx` files / 25 views)**:
  - React 19, TypeScript (`strict: true`), Tailwind CSS v4, Recharts, Lucide React (`1.98.0`), Light/Dark theme, responsive layouts, root `ErrorBoundary`, isolated `<LiveClock />`, global `/` module search, audit bell popover, and diagonal ribbon KPI cards (`RibbonKpiCard.tsx`).
  - Views: `OverviewView`, `ClusterHAView`, `ClusterOpsView`, `InstancesView`, `WindowsProfilesView`, `StorageView`, `ImagesCloudInitView`, `NetworksView`, `FirewallView`, `TopologyView`, `SnapshotsView`, `BackupsView`, `ReportsView`, `CephMonitorView`, `CephManagementView`, `TerminalView`, `OrchestratorView` (Docker, Podman, Vagrant, Kubernetes), `MigrationView`, `VMwareView`, `ProxmoxView` (incl. VMA backup scanner), `RBACView`, `SettingsView`, plus `AuthGate`, `DeployVMModal`, and `MigrateVMModal`.
  - Lazy dynamic PDF table export (`src/utils/pdfExport.ts` using `jspdf` + `jspdf-autotable`) and Vite vendor chunk splitting (`vendor-charts`, `vendor-icons`).
- **Guest OS ISO Presets & Windows Reference Catalog (`src/data/`)**:
  - `guestOsPresets.ts`: `10` OS categories and `80+` presets spanning Debian (`9–14`), Ubuntu (`12.04–26.10`), RHEL/Oracle Linux (`5–10`), CentOS (`5–7`), Rocky/AlmaLinux (`8–10`), openSUSE (`11.4–16.1`/Tumbleweed), Fedora 45, Arch, Generic Linux Kernels (`2.4–6.1`), FreeBSD (`7–15`), OpenBSD, NetBSD, Windows (`98 SE–11`), Windows Server (`2003–2025`), nested hypervisors (ESXi, Proxmox VE, XenServer, XCP-ng), macOS reference notes, and MikroTik RouterOS (`v6`/`v7`), with live QEMU preview builder.
  - `windowsProfiles.ts`: Reference hardware Profiles `A–L`, compatibility matrix, and VirtIO-win `0.1.302` metadata catalog (`benchmarksVerified: false`).
- **TypeScript Control-Plane API (`server.ts`, `src/server/`)**:
  - Express `5.3.0` server (`91` route handlers, `41` `ENDPOINT_CAPABILITIES` entries) with Zod validation, `scrypt` password hashing, CSPRNG opaque session/API tokens stored as SHA-256 digests, one-time first-run `SuperAdmin` setup claim, sliding-window login rate limiter, server-side `Authorization: Bearer` RBAC (`X-SparkVE-Role` removed), global security headers (`nosniff`, `Referrer-Policy`, `Permissions-Policy`), and graceful shutdown.
  - `HostCollector` (`hostCollector.ts`) reading live Linux `/proc/stat`, `/proc/meminfo`, `/proc/net/dev`, `statfsSync`, `/etc/os-release`, and `26` real subsystem probes; `DurableStore` (`store.ts`) atomic JSON store (`.sparkve-data/state.json`) with SHA-256 envelope checksum and hash-chained audit log (`/api/audit/verify`).
  - Fail-closed `HTTP 503` responses for unavailable hypervisor, Ceph, orchestrator, backup execution, and VMA import backends; SSRF-guarded integration tests and `SPARKVE_VMA_BACKUP_DIR`-confined VMA scanner; allowlisted read-only diagnostic terminal (zero `child_process`/`exec`).
- **Go Control-Plane Daemon (`backend-go/`)**:
  - `cmd/sparkved/main.go` and `internal/{agent,api,hypervisor,kvm,models,rbac}` targeting Go `1.27.5` (`80` `mux.HandleFunc` routes, `33` `endpointCapabilities` entries, stdlib-only).
  - `HypervisorDriver` interface + fail-closed `UnavailableDriver`, argv-only `kvm.BuildQEMUArgs` (`server=on,wait=off` QMP, `rbd:<pool>/<id>`, dual `pflash` OVMF NVRAM, Windows-scoped Hyper-V flags), SHA-256 audit hash-chain helpers, and unit tests (`router_test.go`, `qemu_test.go`, `policy_test.go`).
- **PostgreSQL 19 Migrations (`backend-go/migrations/`)**:
  - `0001_initial_schema.sql` (`13` core tables incl. `audit_log` & transactional outbox `domain_events`) and `0002_indexes_and_enterprise_entities.sql` (`17` FK/query indexes + `6` enterprise entity tables storing `secret_ref` only).
- **CI/CD, Reference Archive & 2027 Master Plan**:
  - Consolidated `.github/workflows/ci.yml` (`frontend-and-api`, `go-daemon`, `security-codeql`) and `.github/dependabot.yml` (`npm`, `gomod`, `github-actions`).
  - Engineering docs under `docs/`, [`SPARKVE_ENTERPRISE_HYPERVISOR.md`](./SPARKVE_ENTERPRISE_HYPERVISOR.md), and the audited 2027 execution roadmap [`SPARKVE-HYPERVISOR-2027-MASTER_TASK_LIST_PLAN.md`](./SPARKVE-HYPERVISOR-2027-MASTER_TASK_LIST_PLAN.md). *(Legacy third-party reference screenshot archives under `docs/reference-attachments/` and `public/assets/aistudio/` were subsequently removed.)*

### Changed

- **Repository Baseline Rebase (`v0.1.0`)**: Aligned version identifiers to `0.1.0` across `package.json`, `server.ts`, `backend-go/internal/api/router.go`, `backend-go/internal/api/router_test.go`, `src/components/Sidebar.tsx`, `README.md`, `README.id.md`, `WIKI.md`, `DOCNOTE.md`, `CHANGELOG.md`, `docs/SPARKVE_CURRENT_STATE_AUDIT.md`, and `docs/SPARKVE_MASTER_PLAN.md`, and rebuilt `DOCNOTE.md` and `CHANGELOG.md` from empirical codebase inspection.

### Known Limitations & Pending Track 0 Remediation

- **Not yet verified in this baseline (no `.env.vm`, `go`, `/dev/kvm`, `qemu`, `libvirtd`, `postgresql`, or `ceph` in local environment)**: Go compilation/tests, bare-metal KVM VM lifecycle, storage/network provisioning, multi-node Corosync/HA/fencing, Windows benchmarks, and live backup/restore.
- **Tracked Security & Hygiene Findings (`SPARKVE-HYPERVISOR-2027-MASTER_TASK_LIST_PLAN.md`)**:
  - Critical: `DurableStore.load()` fail-open reset risk on corrupted `state.json` (`SEC-FIX-01`).
  - High: `/etc/network/interfaces` newline/directive injection (`SEC-FIX-02`), SSRF DNS-rebinding & `::ffff:127.0.0.1` gap (`SEC-FIX-03`), `flush ruleset` in `/etc/nftables.conf` preview (`SEC-FIX-04`), `LoginRateLimiter` unbounded map & `/api/auth/setup` missing `recordFailure()` (`SEC-FIX-05`), remaining UI simulations in `InstancesView.tsx` & `MigrateVMModal.tsx` and hardcoded defaults (`SEC-FIX-08`).
  - Medium/Low: Audit truncation anchor, uncached `20×` sync `findBinaryInPath`, invalid `#vlan=` in `buildQemuPreviewArgs`, Go `/api/auth/*` & `/api/windows/profiles` parity + PostgreSQL wiring, `server.ts` HTTP tests, unused `@google/genai` & `dotenv` deps, missing `backend-go/go.sum` cache path in `ci.yml`, and SQL `0003` constraints/triggers/rollback scripts.
