# SparkVE-HyperVisor Troubleshooting Guide (`v0.15.1`)

Operational runbook for recurring live issues observed on Debian 13 (`trixie`) and Debian 14 (`forky`) standalone and 3-node clusters. Every command uses placeholder values (`node1.example.com`, `sparkve.example.com`, `<SSH_PORT>`, `<PRIV_IF>`) and matches the actual runtime paths in `v0.15.1` (`04ba578`+).

For DR backup/restore, `etcd-defrag.sh`, NUT shutdown ordering, and `support-bundle`, see [`docs/manual/16-troubleshooting-dr-and-support.md`](manual/16-troubleshooting-dr-and-support.md).

## 1. Quick Single-Shot Triage Bundle

Run on an affected node to gather live state before changing anything:

```bash
sudo systemctl status sparkved-helper.service sparkved.service podman.socket docker.socket --no-pager
sudo aa-status | grep -E 'sparkved|profiles are in enforce'
sudo journalctl -u sparkved -n 60 --no-pager
sudo journalctl -u sparkved-helper -n 40 --no-pager
sudo journalctl -k --since "-15 min" --no-pager | grep -iE 'apparmor.*DENIED.*sparkved' | tail -n 30
curl -fsS http://127.0.0.1:8080/api/health | jq .
```

If `/api/health` is healthy, test the authenticated endpoints with `SPARKVE_TOKEN` exported via environment variable (never paste tokens into CLI flags or URLs):

```bash
for k in docker podman vagrant kubernetes; do
  echo "=== $k ==="
  curl -fsS -H "Authorization: Bearer ${SPARKVE_TOKEN}" "http://127.0.0.1:8080/api/orchestrators/${k}" | jq '{runtimeAvailable, runtimeSource, runtimeReason}'
done
curl -fsS -H "Authorization: Bearer ${SPARKVE_TOKEN}" "http://127.0.0.1:8080/api/ceph/status" | jq .
curl -fsS -H "Authorization: Bearer ${SPARKVE_TOKEN}" "http://127.0.0.1:8080/api/host/discovery" | jq '.subsystems[] | select(.id=="ceph" or .id=="ovmf" or .id=="uefi")'
```

---

## 2. Terminal PTY WebSocket `503` / `code 1006` (`NoNewPrivileges` vs AppArmor)

### Symptom

```text
[*] Requesting single-use PTY ticket…
[!] PTY WebSocket error: backend rejected upgrade or dropped connection.
[-] Session closed: code 1006
```

Nginx logs `GET /api/terminal/ws?ticket=... 503`, while `journalctl -u sparkved` logs:

```text
console: pty start failed: fork/exec /bin/bash: operation not permitted
```

And `journalctl -k` logs:

```text
apparmor="DENIED" operation="exec" class="file" info="no new privs" error=-1 profile="/usr/local/bin/sparkved" name="/bin/bash"
```

### Root Cause

`sparkved.service` enforces `NoNewPrivileges=true` (`PR_SET_NO_NEW_PRIVS`). Under Linux LSM rules, `PR_SET_NO_NEW_PRIVS` forbids AppArmor domain transitions (`cx -> child_profile` or `px -> profile`), failing `exec("/bin/bash")` with `EPERM`.

### Fix

1. Keep `NoNewPrivileges=true` enabled in `sparkved.service` (do not weaken systemd hardening).
2. Ensure `/etc/apparmor.d/usr.local.bin.sparkved` uses **`/{usr/,}bin/bash ix,`** (inherit parent profile) instead of `cx -> pty_shell`, and keeps all strict kernel `deny` rules directly in the parent profile (`/proc/[0-9]*/environ`, `/proc/[0-9]*/mem`, `/etc/sparkve/*.env`, `/etc/sparkve/kubeconfig`, `/etc/ssl/private/**`, `/etc/ssh/ssh_host_*_key`, `/etc/corosync/authkey`, `/etc/wireguard/**`, `/etc/ceph/*.keyring`, `/etc/shadow`, `/etc/gshadow`, `/root/**`, `/usr/bin/dash`).
3. Ensure PTY device rules exist (`/dev/ptmx rw,`, `/dev/pts/ r,`, `/dev/pts/[0-9]* rw,`, `/dev/tty rw,`).
4. Reload the profile and restart `sparkved`:

```bash
sudo apparmor_parser -r -T /etc/apparmor.d/usr.local.bin.sparkved
sudo systemctl restart sparkved.service
```

### Other Causes of `code 1006`

- `SPARKVE_PTY_ENABLED` missing or set to `0` in `/etc/sparkve/sparkved.env`. Set `SPARKVE_PTY_ENABLED=1` and restart `sparkved`.
- `Origin` mismatch (`403 WS_ORIGIN_FORBIDDEN`): confirm `SPARKVE_CORS_ORIGIN=https://sparkve.example.com` matches the exact browser origin.
- Reverse proxy missing WebSocket upgrade headers: confirm Nginx includes `location ~ ^/api/.+/ws$` from `deploy/nginx/sparkve.conf` with `proxy_http_version 1.1`, `Upgrade $http_upgrade`, and `Connection $sparkve_connection_upgrade`.
- Note: `GET /api/terminal/ws` validates `Upgrade: websocket`, `Sec-WebSocket-Key`, and `IsPTYEnabled()` before consuming the single-use ticket (`v0.15.1`+), so failed probes do not burn tickets.

### Verification

Test with `setpriv --no-new-privs` (simulating `sparkved.service` accurately):

```bash
SPV_PID="$(systemctl show -p MainPID --value sparkved.service)"
sudo setpriv --reuid="$(id -u sparkve)" --regid="$(id -g sparkve)" --clear-groups --no-new-privs -- \
  aa-exec -p /usr/local/bin/sparkved -- env HOME=/var/lib/sparkve /bin/bash -ic '
echo BASH_OK=1
echo DF_OK=$(df -hT / | tail -n 1 | wc -l)
echo SS_OK=$(ss -tln | wc -l)
if cat /proc/'"${SPV_PID}"'/environ >/dev/null 2>&1; then echo PROC_ENVIRON_LEAK=FAIL; else echo PROC_ENVIRON_DENIED=OK; fi
if cat /etc/sparkve/sparkved.env >/dev/null 2>&1; then echo SECRET_ENV_LEAK=FAIL; else echo SECRET_ENV_DENIED=OK; fi
if cat /etc/shadow >/dev/null 2>&1; then echo SHADOW_LEAK=FAIL; else echo SHADOW_DENIED=OK; fi
'
```

Expected: `BASH_OK=1`, `DF_OK=1`, `SS_OK>1`, `PROC_ENVIRON_DENIED=OK`, `SECRET_ENV_DENIED=OK`, `SHADOW_DENIED=OK`.

---

## 3. Terminal Snippets `Permission denied`, `ss` Shows Only Header, or No `bash-completion`

### Symptom

- Running built-in snippets (`df -hT`, `free -h`, `uptime`, `ip -br a`, `ss -tln`) prints `Permission denied` or `ss -tln` returns only `1` header line.
- Tab completion does not work inside the web PTY console.

### Root Cause

- Missing AppArmor `ix`/`r` entries for `/proc/[0-9]*/net/**`, `/run/systemd/sessions/**`, `/etc/bash_completion.d/**`, `/etc/init.d/`, `/usr/share/bash-completion/**`, or snippet CLI binaries.
- `bash-completion` package omitted (for example when Debian was installed with `apt-get --no-install-recommends`).

### Fix

```bash
sudo apt-get update && sudo apt-get install -y bash-completion
sudo install -m 0644 deploy/apparmor/usr.local.bin.sparkved /etc/apparmor.d/usr.local.bin.sparkved
sudo apparmor_parser -r -T /etc/apparmor.d/usr.local.bin.sparkved
sudo systemctl restart sparkved.service
```

### Verification

```bash
sudo setpriv --reuid="$(id -u sparkve)" --regid="$(id -g sparkve)" --clear-groups --no-new-privs -- \
  aa-exec -p /usr/local/bin/sparkved -- env HOME=/var/lib/sparkve /bin/bash -ic '
[[ -f /usr/share/bash-completion/bash_completion ]] && source /usr/share/bash-completion/bash_completion
echo BC_FN=$(type -t _init_completion || echo MISSING)
echo SS_LINES=$(ss -tln | wc -l)
'
```

Expected: `BC_FN=function` and `SS_LINES` matching the host's listening sockets (`>1`).

---

## 4. Podman Orchestrator (`cannot clone: Permission denied`)

### Symptom

```text
Runtime unavailable — Metadata planning mode: podman CLI installed, runtime check failed: cannot clone: Permission denied.
```

Kernel logs show `apparmor="DENIED" operation="userns_create" ... comm="podman"`.

### Root Cause

`sparkved` runs non-root with `NoNewPrivileges=true` and blocks `userns_create`, so invoking the rootless `podman` CLI directly inside `sparkved` fails. Meanwhile, `podman.socket` (`/run/podman/podman.sock`) is `disabled` by default on Debian 13/14, so `sparkved-helper` cannot probe `/info` over the Unix socket.

### Fix

Enable `podman.socket` so `sparkved-helper` performs read-only `GET` probes (`/info`, `/containers/json?all=1`, stripping `Config.Env` and sensitive labels) without relaxing the `sparkved` sandbox:

```bash
sudo systemctl enable --now podman.socket
ls -la /run/podman/podman.sock
```

*(Never add user `sparkve` to the `docker` group and never enable `userns_create` inside the web daemon profile.)*

### Verification

```bash
curl -fsS -H "Authorization: Bearer ${SPARKVE_TOKEN}" http://127.0.0.1:8080/api/orchestrators/podman | jq '{runtimeAvailable, runtimeSource, runtimeReason}'
```

Expected: `runtimeAvailable: true`, `runtimeSource: "sparkved-helper"`.

---

## 5. Vagrant Orchestrator (`Errno::EROFS` on `/usr/share/vagrant-plugins/plugins.json*`)

### Symptom

```text
Runtime unavailable — Metadata planning mode: vagrant CLI installed, runtime check failed:
/usr/lib/ruby/3.3.0/tempfile.rb:159:in `initialize': Read-only file system @ rb_sysopen - /usr/share/vagrant-plugins/plugins.json... (Errno::EROFS).
```

### Root Cause

Vagrant's Ruby runtime writes a temporary `plugins.json*` file under `/usr/share/vagrant-plugins/`. When `sparkved` runs `vagrant` directly under systemd `ProtectSystem=strict`, `/usr` is mounted read-only and raises `Errno::EROFS`.

### Fix

1. Run `v0.15.1` (`04ba578`+), where `orchestrator_probe.go` routes `vagrant` probes through `sparkved-helper` (`orch.probe`, `kind: "vagrant"`, 5-minute cache, path redaction).
2. Provision `VAGRANT_HOME` inside the helper allowlist (`/var/lib/sparkve/vagrant` or `/var/lib/vagrant`) and set it in `/etc/sparkve/sparkved-helper.env` (`0600 root:root`):

```bash
sudo install -d -m 0750 -o root -g sparkve /var/lib/sparkve/vagrant
sudo touch /etc/sparkve/sparkved-helper.env
sudo chmod 0600 /etc/sparkve/sparkved-helper.env
if sudo grep -qE '^#?\s*VAGRANT_HOME=' /etc/sparkve/sparkved-helper.env; then
  sudo sed -i 's|^#\?\s*VAGRANT_HOME=.*|VAGRANT_HOME=/var/lib/sparkve/vagrant|' /etc/sparkve/sparkved-helper.env
else
  echo 'VAGRANT_HOME=/var/lib/sparkve/vagrant' | sudo tee -a /etc/sparkve/sparkved-helper.env >/dev/null
fi
```

1. Ensure `/etc/apparmor.d/usr.local.bin.sparkved-helper` includes `/usr/share/vagrant-plugins/** rwk,`, `/usr/bin/ruby* ix,`, `/usr/bin/locale ix,`, `/proc/version r,`, and RubyGems read rules.
2. Reload and restart helper first, then `sparkved`:

```bash
sudo apparmor_parser -r -T /etc/apparmor.d/usr.local.bin.sparkved-helper
sudo systemctl restart sparkved-helper.service
sudo systemctl restart sparkved.service
```

### Verification

```bash
curl -fsS -H "Authorization: Bearer ${SPARKVE_TOKEN}" http://127.0.0.1:8080/api/orchestrators/vagrant | jq '{runtimeAvailable, runtimeSource, runtimeReason}'
```

Expected: `runtimeAvailable: true`, `runtimeSource: "sparkved-helper"`, `runtimeReason: "vagrant global-status reachable via sparkved-helper"`.

---

## 6. Docker & Kubernetes Orchestrator Probe Issues

### Symptom

- `docker CLI not found in host PATH` or `kubectl CLI not found in host PATH` even when binaries are installed.
- `docker` returns unavailable even though `docker.socket` is running.

### Root Cause & Fix

1. **Docker:** verify `docker.socket` is active (`sudo systemctl enable --now docker.socket`) and `/run/docker.sock` exists. `sparkved-helper` calls `/info` and `/containers/json?all=1` using `json.RawMessage` (avoiding `DisallowUnknownFields()` rejections on extra Docker fields).
2. **Kubernetes:** verify `/etc/apparmor.d/usr.local.bin.sparkved` allows both `/usr/bin/kubectl rix,` and `/usr/local/bin/kubectl rix,`. Note: the `kubernetes` probe verifies client binary presence only (cluster API / kubeconfig is not probed). Do not run `k3s`/kubelet server on nodes hosting SparkVE's `etcd` quorum.
3. **Remember:** saving Docker/Podman/Vagrant/Kubernetes plans works durably in control-plane state, while live `deploy`/`build`/`restart` actions intentionally remain HTTP `503` until automated runners are implemented.

---

## 7. Ceph `503`, `ceph.available: false` in Discovery, or `HEALTH_WARN`

### Symptom

- Ceph Management or `/api/ceph/status` returns `503` or `/api/host/discovery` shows `ceph.available: false`.
- Ceph cluster reports `HEALTH_WARN` on Debian 13 `ceph-mgr 18.2.7`.

### Root Cause & Fix

1. **Access separation:** `sparkved` is intentionally denied `/etc/ceph/**` and admin keyrings. All live Ceph status/RBD reads go through `sparkved-helper` (`ceph.stats`, `ceph.rbd`), and `discovery.go` falls back to `ProbeCephStatus().Available` when `/etc/ceph/ceph.conf` is unreadable by `sparkved`.
2. **Check helper first:**

```bash
sudo systemctl status sparkved-helper.service --no-pager
sudo ceph -s
sudo journalctl -u sparkved-helper -n 30 --no-pager
curl -fsS -H "Authorization: Bearer ${SPARKVE_TOKEN}" http://127.0.0.1:8080/api/ceph/status | jq .
```

1. **Dotted pool names (`scrub-pool`):** `v0.15.1` (`7f2dc7e`+) allows `.` in Ceph pool validation (`validCephPoolName`), matching `rbd.go` and `sparkved-helper`.
2. **Upstream Debian 13 `HEALTH_WARN`:** `ceph-mgr 18.2.7` has a known PyO3 module warning. Never skip directly from Reef `18.2.7` to Umbrella `21.2.2`; plan a staged containerized `cephadm` upgrade (`18.2.7 -> 20.2.6 -> 21.2.2`).

---

## 8. Login, CAPTCHA `429`, Default Account & MFA `503`

### Symptom & Remediation Matrix

| Symptom | Cause | Fix |
| --- | --- | --- |
| `Unable to load CAPTCHA (429)` | Nginx `sparkve_auth_captcha` (`120r/m burst=40`) or Go 8-slot render semaphore (`250ms` `ErrBusy`, `Retry-After: 1`) | Wait `1s`–`60s` and click reload; verify `SPARKVE_TRUSTED_PROXIES=127.0.0.1,::1` so all users are not bucketed under `127.0.0.1` |
| `429 CAPTCHA_LOCKED` (`15m` lock) | `10` failed CAPTCHA attempts from the same client key | Wait for the `Retry-After` countdown to expire (do not bypass rate limiting) |
| Fresh install has no SuperAdmin setup screen | Default seeding is enabled (`admin@sparkve.local` / `sparkve-admin`) | Rotate the password immediately after login, override with `SPARKVE_ADMIN_PASSWORD`, or set `SPARKVE_DEV_DEFAULT_LOGIN=0` before first boot |
| `503 MFA_UNAVAILABLE` | `SPARKVE_SECRETS_KEY` is unset | Generate a CSPRNG hex key, set `SPARKVE_SECRETS_KEY=<HEX>` in `/etc/sparkve/sparkved.env` (`0600`), restart `sparkved` |
| Browser still shows old UI after deploy | Cached JS/CSS chunks | Hard reload (`Cmd+Shift+R` / `Ctrl+Shift+R`); `index.html` is served with `Cache-Control: no-store` |

---

## 9. `sparkved-helper` Apply Errors (`APPLY_DISABLED`, `BACKUP_MISSING`, `FORBIDDEN`)

| Error Code | Cause | Fix |
| --- | --- | --- |
| `APPLY_DISABLED` | Live mutation attempted while gate is off | Set `SPARKVE_HELPER_ENABLE_APPLY=1` in `/etc/sparkve/sparkved-helper.env` (`0600 root:root`) and restart `sparkved-helper.service` |
| `BACKUP_MISSING` (`network.apply`) | Backup file absent, empty, symlink, or mismatched filename | Generate backup via `netapply` using `netapply.BackupFileName` inside `/var/lib/sparkve/netapply-backups` |
| `FORBIDDEN` (`firewall.apply`) | `backupPath` outside `/var/backups/sparkve/` | Create `/var/backups/sparkve/firewall` (`0700 root:root`) and store the non-empty regular rollback backup there |
| `FORBIDDEN` (`storage.mount`) | Comma-joined `suid`/`dev`/`exec`/`remount`/`loop`/`rbind`/`move` or symlink escaping allowed roots | Remove forbidden options and keep bind targets under `/mnt/`, `/sparkve-zfs/`, `/var/lib/sparkve/`, or `/var/lib/lxc/` (`nosuid,nodev` are always appended last) |
| `FORBIDDEN` (`lxc.usernsexec`) | Host UID/GID `0` (including leading zeros like `0:00:1`) or binary outside explicit allowlist | Use unprivileged mapped IDs (`100000+`) and allowlisted absolute non-symlink binaries only |

---

## 10. Systemd Shadowing, Custom Kernel Boot, `ufw` IPv6 & Guest Console `503`

1. **Systemd unit shadowing (`/etc/systemd/system/` overrides `/lib/systemd/system/`):**
   - Check: `systemctl cat sparkved.service sparkved-helper.service | head -n 20`.
   - Always keep canonical units in `/lib/systemd/system/`, remove stale copies under `/etc/systemd/system/`, run `sudo systemctl daemon-reload`, and always restart **`sparkved-helper.service` before `sparkved.service`**.
2. **Custom kernel `7.3.11-sparkve-alsyundawy` hang or panic at boot:**
   - Verify `CONFIG_MSDOS_PARTITION=y`, `CONFIG_EFI_PARTITION=y`, and `CONFIG_EFI=y` are enabled, and `intel-microcode`/`amd64-microcode` are present in initramfs.
   - Select the retained `7.3.11-zabbly+` fallback entry in GRUB to recover, then inspect `journalctl -b -1` and `update-grub`.
3. **`ufw` fails reloading rules on IPv4-only hosts (`ipv6.disable=1`):**
   - Set `IPV6=no` in `/etc/default/ufw` before running `sudo ufw --force enable`.
4. **Guest Serial/VNC/SPICE console returns `503 CONSOLE_UNAVAILABLE`:**
   - Configure `SPARKVE_SERIAL_TARGET`, `SPARKVE_VNC_TARGET`, or `SPARKVE_SPICE_TARGET` (or `SPARKVE_{SPICE,VNC}_{HOST,PORT,TLS_PORT}`) in `/etc/sparkve/sparkved.env` and restart `sparkved`.
5. **Backup timer fails with `status=226/NAMESPACE`:**
   - Ensure `ReadWritePaths` directories exist before starting timers:

```bash
sudo install -d -m 0750 -o root -g sparkve /var/backups/sparkve
sudo install -d -m 0700 -o sparkve -g sparkve /var/backups/sparkve/postgres
sudo install -d -m 0700 -o root -g root /var/backups/sparkve/host-config /var/backups/sparkve/firewall
```

---

## 11. Known Non-Bug Warnings (Honest Baseline)

- `apparmor="DENIED" operation="userns_create" comm="podman"` under `/usr/local/bin/sparkved`: expected if anything invokes rootless `podman` CLI inside the web daemon; live Podman status uses `podman.socket` through `sparkved-helper` instead.
- `opsanalytics` returns `503` on `kubernetes`, `proxmox`, `vmware`, and `migration` until external sources are connected.
- Live VM migration (`migrate`, `migrate-rbd`), dirty-bitmap backups/restore, orchestrator `deploy`/`build`/`restart`, integration `test`, and `vma/import` intentionally return HTTP `503` rather than faking success.
- Always collect a redacted bundle before escalating: `sparkve-cli support-bundle --out /var/tmp/sparkve-support.tar.gz`.
