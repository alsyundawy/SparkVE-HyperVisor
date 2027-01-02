#!/usr/bin/env bash
# SparkVE-HyperVisor - Unattended Debian 13/14 Host Installer (INS-01 / INS-02 / B22 / G.1)
# Usage: sudo ./install-sparkve-debian13.sh [--mode=standalone|cluster] [--offline] [--official-repos] [--dry-run] [--sparkved PATH] [--helper PATH] [--cli PATH]
# Zero hardcoded secrets: operator configures TLS, DB, and secrets in /etc/sparkve/sparkved.env after install.
set -Eeuo pipefail
IFS=$'\n\t'

DRY_RUN=0
OFFLINE=0
OFFICIAL_REPOS=0
MODE="standalone"
SPARKVED_BIN=""
HELPER_BIN=""
CLI_BIN=""
BACKUP_DIR=""

CORE_PACKAGES=(
  qemu-system-x86
  qemu-utils
  libvirt-daemon-system
  libvirt-clients
  ovmf
  swtpm
  cloud-image-utils
  bridge-utils
  vlan
  curl
  jq
  nginx
  certbot
  python3-certbot-nginx
  zfsutils-linux
  zfs-dkms
  zfs-zed
  lvm2
  nfs-common
  dnsmasq
  wireguard-tools
  open-iscsi
  multipath-tools
  nvme-cli
  ipmitool
  mokutil
  sbsigntool
  nut
  fail2ban
  ifupdown2
  openvswitch-switch
  frr
  age
  lxc
  virt-v2v
  zstd
  smartmontools
  chrony
  nftables
  apparmor-utils
  bash-completion
)

CLUSTER_PACKAGES=(
  corosync
  corosync-qdevice
  etcd
  ceph-common
  patroni
  keepalived
)

usage() {
  cat << 'EOF'
Usage: install-sparkve-debian13.sh [options]

Options:
  --mode=MODE           Deployment mode: standalone (default) or cluster
  --offline             Skip apt-get update (install only from local cache/repos)
  --official-repos      Configure official upstream APT repos (Ceph/Docker/Vagrant/Kubernetes) via setup-official-repos.sh
  --dry-run             Print planned actions without modifying host state
  --sparkved PATH       Path to verified sparkved binary (optional checksum check via .sha256)
  --helper PATH         Path to verified sparkved-helper binary (optional; auto-detected next to --sparkved)
  --cli PATH            Path to verified sparkve-cli binary (optional checksum check via .sha256)
  -h, --help            Show this help message
EOF
}

log() { printf '[sparkve-install] %s\n' "$*"; }
die() {
  printf '[sparkve-install] ERROR: %s\n' "$*" >&2
  exit 1
}

validate_mode() {
  case "$1" in
    standalone | cluster) ;;
    *) die "Invalid --mode value: $1 (expected standalone or cluster)" ;;
  esac
}

rollback() {
  local rc=$?
  if [[ "$rc" -ne 0 && -n "$BACKUP_DIR" && -d "$BACKUP_DIR" && "$DRY_RUN" -eq 0 ]]; then
    log "Failure detected (exit=$rc); restoring previous sparkved configuration from $BACKUP_DIR"
    if [[ -f "$BACKUP_DIR/sparkved" ]]; then
      install -m 0755 "$BACKUP_DIR/sparkved" /usr/local/bin/sparkved || true
    fi
    if [[ -f "$BACKUP_DIR/sparkved-helper" ]]; then
      install -m 0755 "$BACKUP_DIR/sparkved-helper" /usr/local/bin/sparkved-helper || true
    fi
    if [[ -f "$BACKUP_DIR/sparkved.service.lib" ]]; then
      install -m 0644 "$BACKUP_DIR/sparkved.service.lib" /lib/systemd/system/sparkved.service || true
    fi
    if [[ -f "$BACKUP_DIR/sparkved.service.etc" ]]; then
      install -m 0644 "$BACKUP_DIR/sparkved.service.etc" /etc/systemd/system/sparkved.service || true
    fi
    if [[ -f "$BACKUP_DIR/sparkved-helper.service.lib" ]]; then
      install -m 0644 "$BACKUP_DIR/sparkved-helper.service.lib" /lib/systemd/system/sparkved-helper.service || true
    fi
    if [[ -f "$BACKUP_DIR/sparkved-helper.service.etc" ]]; then
      install -m 0644 "$BACKUP_DIR/sparkved-helper.service.etc" /etc/systemd/system/sparkved-helper.service || true
    fi
    if [[ -f "$BACKUP_DIR/usr.local.bin.sparkved" ]]; then
      install -m 0644 "$BACKUP_DIR/usr.local.bin.sparkved" /etc/apparmor.d/usr.local.bin.sparkved || true
      if command -v apparmor_parser > /dev/null 2>&1 && [[ -d /sys/kernel/security/apparmor ]]; then
        apparmor_parser -r /etc/apparmor.d/usr.local.bin.sparkved || true
      fi
    fi
    if [[ -f "$BACKUP_DIR/usr.local.bin.sparkved-helper" ]]; then
      install -m 0644 "$BACKUP_DIR/usr.local.bin.sparkved-helper" /etc/apparmor.d/usr.local.bin.sparkved-helper || true
      if command -v apparmor_parser > /dev/null 2>&1 && [[ -d /sys/kernel/security/apparmor ]]; then
        apparmor_parser -r /etc/apparmor.d/usr.local.bin.sparkved-helper || true
      fi
    fi
    systemctl daemon-reload || true
  fi
  if [[ -n "$BACKUP_DIR" && -d "$BACKUP_DIR" ]]; then
    rm -rf "$BACKUP_DIR"
  fi
  exit "$rc"
}
trap rollback EXIT

run_cmd() {
  if [[ "$DRY_RUN" -eq 1 ]]; then
    log "DRY-RUN: $*"
    return 0
  fi
  "$@"
}

verify_binary() {
  local label="$1"
  local bin_path="$2"
  [[ -f "$bin_path" ]] || die "${label} binary not found: ${bin_path}"
  if [[ -f "${bin_path}.sha256" ]]; then
    log "Verifying SHA-256 checksum for ${bin_path}"
    (cd -- "$(dirname -- "$bin_path")" && sha256sum -c "$(basename -- "$bin_path").sha256")
  fi
}

install_packages() {
  local -a packages=("${CORE_PACKAGES[@]}")
  if [[ "$MODE" == "cluster" ]]; then
    packages+=("${CLUSTER_PACKAGES[@]}")
  fi

  local pg_pkg="postgresql"
  if [[ "$OFFLINE" -eq 1 ]]; then
    if dpkg-query -W -f="\${Status}" postgresql-17 2> /dev/null | grep -q 'install ok installed' \
      || (command -v apt-cache > /dev/null 2>&1 && apt-cache show postgresql-17 > /dev/null 2>&1); then
      pg_pkg="postgresql-17"
    fi
    packages+=("$pg_pkg")
    log "Offline mode enabled; skipping apt-get update (selected ${pg_pkg})"
    local -a missing=()
    local pkg
    for pkg in "${packages[@]}"; do
      if ! dpkg-query -W -f="\${Status}" "$pkg" 2> /dev/null | grep -q 'install ok installed'; then
        missing+=("$pkg")
      fi
    done
    if [[ "${#missing[@]}" -eq 0 ]]; then
      log "All required packages are already installed."
      return 0
    fi
    run_cmd env DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends "${missing[@]}"
    return 0
  fi

  run_cmd apt-get update -qq
  if [[ "$DRY_RUN" -eq 1 ]]; then
    packages+=("postgresql-17")
    log "DRY-RUN: selects postgresql-17 when available, otherwise postgresql"
  elif command -v apt-cache > /dev/null 2>&1 && apt-cache show postgresql-17 > /dev/null 2>&1; then
    packages+=("postgresql-17")
  else
    packages+=("postgresql")
  fi
  run_cmd env DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends "${packages[@]}"
}

write_env_file() {
  local env_file="/etc/sparkve/sparkved.env"
  local legacy_env="/etc/sparkve/sparkve.env"
  local upgraded=0

  if [[ "$DRY_RUN" -eq 1 ]]; then
    log "DRY-RUN: ensure ${env_file} (0600 root:root) contains SPARKVE_MODE=${MODE}"
    log "DRY-RUN: migrate legacy ${legacy_env} with transitional symlink only if present as regular file"
    return 0
  fi

  if [[ -f "$legacy_env" && ! -L "$legacy_env" ]]; then
    if [[ ! -f "$env_file" ]]; then
      log "Migrating legacy ${legacy_env} to canonical ${env_file}"
      mv "$legacy_env" "$env_file"
      ln -sfn sparkved.env "$legacy_env"
      upgraded=1
    else
      cp -a "$legacy_env" "${legacy_env}.pre-migration"
      chmod 0600 "${legacy_env}.pre-migration"
      chown root:root "${legacy_env}.pre-migration"
      log "WARNING: both ${legacy_env} and ${env_file} exist as regular files; backed up legacy file to ${legacy_env}.pre-migration"
    fi
  elif [[ -L "$legacy_env" ]]; then
    upgraded=1
  fi

  if [[ ! -f "$env_file" ]]; then
    (
      umask 077
      cat > "$env_file" << EOF
SPARKVE_MODE=${MODE}
SPARKVE_LISTEN_ADDR=127.0.0.1:8080
SPARKVE_STATE_DIR=/var/lib/sparkve
SPARKVE_LIBVIRT_SOCKET=/run/libvirt/libvirt-sock
SPARKVE_VMA_BACKUP_DIR=/var/lib/sparkve/backups/vma
# Production cutover settings (never commit real secrets or hostnames):
# SPARKVE_DATABASE_URL=<POSTGRES_DSN_GENERATED_ON_HOST>
# SPARKVE_SECRETS_KEY=
# SPARKVE_STATE_HMAC_KEY=
# SPARKVE_TRUSTED_PROXIES=127.0.0.1/32
# SPARKVE_CORS_ORIGIN=https://sparkve.example.com
# SPARKVE_CLUSTER_PEERS=
# SPARKVE_CONSOLE_TARGET=
# SPARKVE_SERIAL_TARGET=
# SPARKVE_VNC_TARGET=
# SPARKVE_SPICE_TARGET=
# SPARKVE_REDFISH_ALLOWED_HOSTS=
# SPARKVE_BACKUP_DIR=/var/backups/sparkve
# SPARKVE_DISABLE_VHOST_NET=true
EOF
    )
  elif grep -q '^SPARKVE_MODE=' "$env_file"; then
    sed -i "s/^SPARKVE_MODE=.*/SPARKVE_MODE=${MODE}/" "$env_file"
  else
    printf '\nSPARKVE_MODE=%s\n' "$MODE" >> "$env_file"
  fi

  chmod 0600 "$env_file"
  chown root:root "$env_file"

  local helper_env="/etc/sparkve/sparkved-helper.env"
  if [[ ! -f "$helper_env" ]]; then
    (
      umask 077
      cat > "$helper_env" << 'HENVEOF'
# Optional privileged helper overrides (0600 root:root).
# SPARKVE_HELPER_BACKUP_ROOTS=/var/lib/sparkve/backups,/var/backups/sparkve
# VAGRANT_HOME=/var/lib/sparkve/vagrant
# KUBECONFIG=/etc/sparkve/kubeconfig
HENVEOF
    )
    chmod 0600 "$helper_env"
    chown root:root "$helper_env"
  fi

  if [[ "$upgraded" -eq 1 ]]; then
    log "Legacy upgrade detected; transitional symlink ${legacy_env} -> sparkved.env preserved."
  fi
}

configure_libvirt_socket() {
  local conf="/etc/libvirt/libvirtd.conf"
  [[ -f "$conf" ]] || return 0
  if [[ "$DRY_RUN" -eq 1 ]]; then
    log "DRY-RUN: ensure unix_sock_group = \"libvirt\" and unix_sock_rw_perms = \"0660\" in ${conf} and systemd socket drop-ins"
    return 0
  fi
  # Harden libvirt Unix socket permissions (CVE-2026-15268: 0660 root:libvirt)
  if grep -qE '^#?unix_sock_group' "$conf"; then
    sed -i 's/^#\?unix_sock_group.*/unix_sock_group = "libvirt"/' "$conf"
  else
    printf '\nunix_sock_group = "libvirt"\n' >> "$conf"
  fi
  if grep -qE '^#?unix_sock_rw_perms' "$conf"; then
    sed -i 's/^#\?unix_sock_rw_perms.*/unix_sock_rw_perms = "0660"/' "$conf"
  else
    printf 'unix_sock_rw_perms = "0660"\n' >> "$conf"
  fi
  # Debian 13 systemd socket activation ignores libvirtd.conf permissions without socket drop-ins.
  local sock_unit
  for sock_unit in libvirtd.socket libvirtd-ro.socket; do
    install -d -m 0755 "/etc/systemd/system/${sock_unit}.d"
    cat > "/etc/systemd/system/${sock_unit}.d/10-sparkve-perms.conf" << 'EOF'
[Socket]
SocketGroup=libvirt
SocketMode=0660
EOF
  done
}

while [[ $# -gt 0 ]]; do
  case "$1" in
    --mode)
      [[ $# -ge 2 ]] || die "--mode requires standalone or cluster"
      MODE="$2"
      validate_mode "$MODE"
      shift 2
      ;;
    --mode=*)
      MODE="${1#--mode=}"
      validate_mode "$MODE"
      shift
      ;;
    --offline)
      OFFLINE=1
      shift
      ;;
    --official-repos)
      OFFICIAL_REPOS=1
      shift
      ;;
    --dry-run)
      DRY_RUN=1
      shift
      ;;
    --sparkved)
      [[ $# -ge 2 ]] || die "--sparkved requires a path"
      SPARKVED_BIN="$2"
      shift 2
      ;;
    --helper)
      [[ $# -ge 2 ]] || die "--helper requires a path"
      HELPER_BIN="$2"
      shift 2
      ;;
    --cli)
      [[ $# -ge 2 ]] || die "--cli requires a path"
      CLI_BIN="$2"
      shift 2
      ;;
    -h | --help)
      usage
      exit 0
      ;;
    *)
      die "Unknown option: $1"
      ;;
  esac
done

SCRIPT_DIR="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
DEPLOY_ROOT="$(cd -- "$SCRIPT_DIR/.." && pwd)"

if [[ "$DRY_RUN" -eq 0 ]]; then
  [[ "$EUID" -eq 0 ]] || die "Run as root (or pass --dry-run)"
  [[ -r /etc/os-release ]] || die "/etc/os-release missing"
  # shellcheck disable=SC1091
  . /etc/os-release
  [[ "${ID:-}" == "debian" && ("${VERSION_ID:-}" == 13* || "${VERSION_ID:-}" == 14* || "${VERSION_CODENAME:-}" == "trixie" || "${VERSION_CODENAME:-}" == "forky") ]] || die "Expected Debian 13 (trixie) or Debian 14 (forky), found ${PRETTY_NAME:-unknown}"
fi

if [[ -z "$HELPER_BIN" && -n "$SPARKVED_BIN" && -f "$(dirname -- "$SPARKVED_BIN")/sparkved-helper" ]]; then
  HELPER_BIN="$(dirname -- "$SPARKVED_BIN")/sparkved-helper"
fi

if [[ -n "$SPARKVED_BIN" ]]; then
  verify_binary "sparkved" "$SPARKVED_BIN"
fi
if [[ -n "$HELPER_BIN" ]]; then
  verify_binary "sparkved-helper" "$HELPER_BIN"
fi
if [[ -n "$CLI_BIN" ]]; then
  verify_binary "sparkve-cli" "$CLI_BIN"
fi

if [[ "$OFFICIAL_REPOS" -eq 1 && "$OFFLINE" -eq 1 ]]; then
  die "--official-repos cannot be combined with --offline"
fi

if [[ "$OFFICIAL_REPOS" -eq 1 ]]; then
  repo_script="$SCRIPT_DIR/setup-official-repos.sh"
  if [[ -f "$repo_script" ]]; then
    if [[ "$DRY_RUN" -eq 1 ]]; then
      log "DRY-RUN: bash ${repo_script} --apply"
      bash "$repo_script" --dry-run
    else
      log "Configuring official upstream APT repositories via ${repo_script}"
      bash "$repo_script" --apply
    fi
  else
    die "Official repository setup script not found: ${repo_script}"
  fi
fi

log "Installing Debian 13/14 hypervisor prerequisites (mode=${MODE}, offline=${OFFLINE})"
install_packages

if [[ "$DRY_RUN" -eq 0 ]]; then
  if ! id -u sparkve > /dev/null 2>&1; then
    if getent group kvm > /dev/null 2>&1; then
      useradd --system --home-dir /var/lib/sparkve --shell /usr/sbin/nologin --groups kvm,libvirt sparkve
    else
      useradd --system --home-dir /var/lib/sparkve --shell /usr/sbin/nologin --groups libvirt sparkve
    fi
  fi
  BACKUP_DIR="$(mktemp -d /tmp/sparkve-install-backup.XXXXXX)"
  if [[ -f /usr/local/bin/sparkved ]]; then
    cp -a /usr/local/bin/sparkved "$BACKUP_DIR/sparkved"
  fi
  if [[ -f /usr/local/bin/sparkved-helper ]]; then
    cp -a /usr/local/bin/sparkved-helper "$BACKUP_DIR/sparkved-helper"
  fi
  if [[ -f /lib/systemd/system/sparkved.service ]]; then
    cp -a /lib/systemd/system/sparkved.service "$BACKUP_DIR/sparkved.service.lib"
  fi
  if [[ -f /etc/systemd/system/sparkved.service ]]; then
    cp -a /etc/systemd/system/sparkved.service "$BACKUP_DIR/sparkved.service.etc"
  fi
  if [[ -f /lib/systemd/system/sparkved-helper.service ]]; then
    cp -a /lib/systemd/system/sparkved-helper.service "$BACKUP_DIR/sparkved-helper.service.lib"
  fi
  if [[ -f /etc/systemd/system/sparkved-helper.service ]]; then
    cp -a /etc/systemd/system/sparkved-helper.service "$BACKUP_DIR/sparkved-helper.service.etc"
  fi
  if [[ -f /etc/apparmor.d/usr.local.bin.sparkved ]]; then
    cp -a /etc/apparmor.d/usr.local.bin.sparkved "$BACKUP_DIR/usr.local.bin.sparkved"
  fi
  if [[ -f /etc/apparmor.d/usr.local.bin.sparkved-helper ]]; then
    cp -a /etc/apparmor.d/usr.local.bin.sparkved-helper "$BACKUP_DIR/usr.local.bin.sparkved-helper"
  fi
fi

run_cmd install -d -m 0750 -o root -g sparkve /etc/sparkve
run_cmd install -d -m 0750 -o sparkve -g sparkve \
  /var/lib/sparkve \
  /var/lib/sparkve/images \
  /var/lib/sparkve/iso \
  /var/lib/sparkve/cloudinit \
  /var/lib/sparkve/nvram \
  /var/lib/sparkve/staging \
  /var/lib/sparkve/backups/vma \
  /var/log/sparkve
run_cmd install -d -m 0750 -o root -g sparkve /var/backups/sparkve
run_cmd install -d -m 0700 -o sparkve -g sparkve /var/backups/sparkve/postgres
run_cmd install -d -m 0700 -o root -g root /var/backups/sparkve/host-config
run_cmd install -d -m 0700 -o root -g root /var/backups/sparkve/firewall

# Bundle SQL migrations when running from a repository checkout.
REPO_ROOT="$(cd -- "$DEPLOY_ROOT/.." && pwd)"
if [[ -d "$REPO_ROOT/backend-go/migrations" ]]; then
  run_cmd install -d -m 0755 /usr/share/sparkve-hypervisor/migrations
  for sql_file in "$REPO_ROOT/backend-go/migrations"/*.sql; do
    [[ -f "$sql_file" ]] || continue
    run_cmd install -m 0644 "$sql_file" "/usr/share/sparkve-hypervisor/migrations/$(basename -- "$sql_file")"
  done
fi

# Install optional operational helpers (etcd defrag, UPS shutdown, UEFI ESP sync).
if [[ -f "$DEPLOY_ROOT/etcd/etcd-defrag.sh" ]]; then
  run_cmd install -d -m 0755 /usr/local/sbin
  run_cmd install -m 0755 "$DEPLOY_ROOT/etcd/etcd-defrag.sh" /usr/local/sbin/sparkve-etcd-defrag.sh
fi
if [[ -f "$DEPLOY_ROOT/ups/nut-shutdown.sh" ]]; then
  run_cmd install -d -m 0755 /usr/local/sbin
  run_cmd install -m 0755 "$DEPLOY_ROOT/ups/nut-shutdown.sh" /usr/local/sbin/sparkve-nut-shutdown.sh
fi
if [[ -f "$DEPLOY_ROOT/zfs/zz-sync-esp" ]]; then
  run_cmd install -d -m 0755 /etc/kernel/postinst.d
  run_cmd install -m 0755 "$DEPLOY_ROOT/zfs/zz-sync-esp" /etc/kernel/postinst.d/zz-sync-esp
fi

# Allow unprivileged sparkved to inspect Corosync quorum IPC when running in cluster mode.
if [[ "$MODE" == "cluster" ]]; then
  run_cmd install -d -m 0755 /etc/corosync/uidgid.d
  if [[ "$DRY_RUN" -eq 1 ]]; then
    log "DRY-RUN: write /etc/corosync/uidgid.d/sparkve"
  else
    cat > /etc/corosync/uidgid.d/sparkve << 'COROEOF'
uidgid {
  uid: sparkve
  gid: sparkve
}
COROEOF
    chmod 0644 /etc/corosync/uidgid.d/sparkve
  fi
fi

if [[ -n "$SPARKVED_BIN" ]]; then
  run_cmd install -m 0755 "$SPARKVED_BIN" /usr/local/bin/sparkved
fi
if [[ -n "$HELPER_BIN" ]]; then
  run_cmd install -m 0755 "$HELPER_BIN" /usr/local/bin/sparkved-helper
fi
if [[ -n "$CLI_BIN" ]]; then
  run_cmd install -m 0755 "$CLI_BIN" /usr/local/bin/sparkve-cli
fi

configure_libvirt_socket

# Install canonical systemd units only under /lib/systemd/system to avoid shadowing .deb upgrades.
if [[ -f "$DEPLOY_ROOT/systemd/sparkve-failure-notify@.service" ]]; then
  run_cmd install -d -m 0755 /lib/systemd/system
  run_cmd install -m 0644 "$DEPLOY_ROOT/systemd/sparkve-failure-notify@.service" /lib/systemd/system/sparkve-failure-notify@.service
fi

if [[ -f "$DEPLOY_ROOT/systemd/sparkved.service" ]]; then
  run_cmd install -d -m 0755 /lib/systemd/system
  run_cmd install -m 0644 "$DEPLOY_ROOT/systemd/sparkved.service" /lib/systemd/system/sparkved.service
  if [[ -f /etc/systemd/system/sparkved.service ]]; then
    log "Removing shadowing unit /etc/systemd/system/sparkved.service"
    run_cmd rm -f /etc/systemd/system/sparkved.service
  fi
fi

if [[ -n "$HELPER_BIN" || -x /usr/local/bin/sparkved-helper ]]; then
  if [[ -f "$DEPLOY_ROOT/systemd/sparkved-helper.service" ]]; then
    run_cmd install -d -m 0755 /lib/systemd/system
    run_cmd install -m 0644 "$DEPLOY_ROOT/systemd/sparkved-helper.service" /lib/systemd/system/sparkved-helper.service
    if [[ -f /etc/systemd/system/sparkved-helper.service ]]; then
      log "Removing shadowing unit /etc/systemd/system/sparkved-helper.service"
      run_cmd rm -f /etc/systemd/system/sparkved-helper.service
    fi
  fi
  if [[ -f "$DEPLOY_ROOT/apparmor/usr.local.bin.sparkved-helper" ]]; then
    run_cmd install -d -m 0755 /etc/apparmor.d
    run_cmd install -m 0644 "$DEPLOY_ROOT/apparmor/usr.local.bin.sparkved-helper" /etc/apparmor.d/usr.local.bin.sparkved-helper
    if [[ "$DRY_RUN" -eq 1 ]]; then
      log "DRY-RUN: apparmor_parser -r /etc/apparmor.d/usr.local.bin.sparkved-helper"
    elif command -v apparmor_parser > /dev/null 2>&1 && [[ -d /sys/kernel/security/apparmor ]]; then
      log "Reloading AppArmor profile /etc/apparmor.d/usr.local.bin.sparkved-helper"
      apparmor_parser -r /etc/apparmor.d/usr.local.bin.sparkved-helper
    fi
  fi
fi

if [[ -f "$DEPLOY_ROOT/systemd/libvirtd-oom.conf" ]]; then
  run_cmd install -d -m 0755 /etc/systemd/system/libvirtd.service.d
  run_cmd install -m 0644 "$DEPLOY_ROOT/systemd/libvirtd-oom.conf" /etc/systemd/system/libvirtd.service.d/sparkve-oom.conf
fi

if [[ -f "$DEPLOY_ROOT/systemd/postgresql-oom.conf" ]]; then
  run_cmd install -d -m 0755 /etc/systemd/system/postgresql.service.d
  run_cmd install -m 0644 "$DEPLOY_ROOT/systemd/postgresql-oom.conf" /etc/systemd/system/postgresql.service.d/sparkve-oom.conf
fi

# Stage backup scripts and systemd timers (intentionally disabled until operator configures off-host targets).
for bkp_name in sparkve-pg-backup sparkve-host-config-backup; do
  if [[ -f "$DEPLOY_ROOT/backup/${bkp_name}.sh" ]]; then
    run_cmd install -d -m 0755 /usr/local/sbin
    run_cmd install -m 0755 "$DEPLOY_ROOT/backup/${bkp_name}.sh" "/usr/local/sbin/${bkp_name}.sh"
  fi
  if [[ -f "$DEPLOY_ROOT/backup/${bkp_name}.service" ]]; then
    run_cmd install -d -m 0755 /etc/systemd/system
    if [[ "$DRY_RUN" -eq 1 ]]; then
      log "DRY-RUN: stage /etc/systemd/system/${bkp_name}.service (ExecStart -> /usr/local/sbin/${bkp_name}.sh)"
    else
      sed 's|/usr/local/bin/|/usr/local/sbin/|g' "$DEPLOY_ROOT/backup/${bkp_name}.service" > "/etc/systemd/system/${bkp_name}.service"
      chmod 0644 "/etc/systemd/system/${bkp_name}.service"
    fi
  fi
  if [[ -f "$DEPLOY_ROOT/backup/${bkp_name}.timer" ]]; then
    run_cmd install -d -m 0755 /etc/systemd/system
    run_cmd install -m 0644 "$DEPLOY_ROOT/backup/${bkp_name}.timer" "/etc/systemd/system/${bkp_name}.timer"
  fi
done
log "Backup timers staged under /etc/systemd/system (disabled until /etc/sparkve/*-backup.env and off-host target are configured)."

if [[ -f "$DEPLOY_ROOT/systemd/journald-sparkve.conf" ]]; then
  run_cmd install -d -m 0755 /etc/systemd/journald.conf.d
  run_cmd install -m 0644 "$DEPLOY_ROOT/systemd/journald-sparkve.conf" /etc/systemd/journald.conf.d/sparkve.conf
fi

if [[ -f "$DEPLOY_ROOT/logrotate/sparkve" ]]; then
  run_cmd install -d -m 0755 /etc/logrotate.d
  run_cmd install -m 0644 "$DEPLOY_ROOT/logrotate/sparkve" /etc/logrotate.d/sparkve
fi

if [[ -f "$DEPLOY_ROOT/nginx/sparkve.conf" ]]; then
  run_cmd install -d -m 0755 /etc/nginx/sites-available
  run_cmd install -m 0644 "$DEPLOY_ROOT/nginx/sparkve.conf" /etc/nginx/sites-available/sparkve.conf.template
  log "Nginx template placed at /etc/nginx/sites-available/sparkve.conf.template (replace placeholders before enabling)."
fi

if [[ -f "$DEPLOY_ROOT/apparmor/usr.local.bin.sparkved" ]]; then
  run_cmd install -d -m 0755 /etc/apparmor.d
  run_cmd install -m 0644 "$DEPLOY_ROOT/apparmor/usr.local.bin.sparkved" /etc/apparmor.d/usr.local.bin.sparkved
  if [[ "$DRY_RUN" -eq 1 ]]; then
    log "DRY-RUN: ensure /etc/apparmor.d/local/usr.sbin.libvirtd allows ptrace (read) peer=/usr/local/bin/sparkved"
    log "DRY-RUN: apparmor_parser -r /etc/apparmor.d/usr.local.bin.sparkved"
  else
    install -d -m 0755 /etc/apparmor.d/local
    if [[ ! -f /etc/apparmor.d/local/usr.sbin.libvirtd ]] || ! grep -qF 'peer=/usr/local/bin/sparkved' /etc/apparmor.d/local/usr.sbin.libvirtd; then
      printf '\nptrace (read) peer=/usr/local/bin/sparkved,\n' >> /etc/apparmor.d/local/usr.sbin.libvirtd
    fi
    if command -v apparmor_parser > /dev/null 2>&1 && [[ -d /sys/kernel/security/apparmor ]]; then
      log "Reloading AppArmor profile /etc/apparmor.d/usr.local.bin.sparkved"
      apparmor_parser -r /etc/apparmor.d/usr.local.bin.sparkved
      if [[ -f /etc/apparmor.d/usr.sbin.libvirtd ]]; then
        apparmor_parser -r /etc/apparmor.d/usr.sbin.libvirtd || true
      fi
    else
      log "WARNING: AppArmor parser or kernel interface unavailable; profile copied but not loaded."
    fi
  fi
fi

write_env_file

# Keep unconfigured cluster daemons disabled until corosync.conf / etcd / patroni / keepalived are provisioned.
if [[ "$MODE" == "cluster" ]]; then
  for svc in corosync etcd patroni keepalived; do
    if [[ "$DRY_RUN" -eq 1 ]]; then
      log "DRY-RUN: disable unconfigured ${svc}.service if config missing"
    elif systemctl list-unit-files "${svc}.service" > /dev/null 2>&1; then
      case "$svc" in
        corosync) [[ -f /etc/corosync/corosync.conf ]] || systemctl disable --now corosync.service || true ;;
        etcd) [[ -f /etc/etcd/etcd.conf.yml || -f /etc/default/etcd ]] || systemctl disable --now etcd.service || true ;;
        patroni) [[ -f /etc/patroni/patroni.yml ]] || systemctl disable --now patroni.service || true ;;
        keepalived) [[ -f /etc/keepalived/keepalived.conf ]] || systemctl disable --now keepalived.service || true ;;
      esac
    fi
  done
  log "NOTE: ifupdown2 was installed; review /etc/network/interfaces before running ifreload to avoid dropping SSH."
fi

run_cmd systemctl daemon-reload
if [[ -f /etc/systemd/journald.conf.d/sparkve.conf ]]; then
  if [[ "$DRY_RUN" -eq 1 ]]; then
    log "DRY-RUN: systemctl restart systemd-journald"
  else
    systemctl restart systemd-journald || true
  fi
fi
run_cmd systemctl enable libvirtd.service
run_cmd systemctl restart libvirtd.socket libvirtd-ro.socket libvirtd.service
if [[ -x /usr/local/bin/sparkved-helper && -f /lib/systemd/system/sparkved-helper.service ]]; then
  run_cmd systemctl enable --now sparkved-helper.service
fi
if [[ -x /usr/local/bin/sparkved ]]; then
  run_cmd systemctl enable --now sparkved.service
fi

log "SparkVE Debian 13/14 installation completed (mode=${MODE}, offline=${OFFLINE}, dry_run=${DRY_RUN})."
log "Default SuperAdmin login (fresh install): admin@sparkve.local / sparkve-admin (change password after first sign-in)."
log "  Override password: set SPARKVE_ADMIN_PASSWORD=<strong-password> in /etc/sparkve/sparkved.env (0600 root:root) and restart sparkved."
log "  Disable default seed: set SPARKVE_DEV_DEFAULT_LOGIN=0 in /etc/sparkve/sparkved.env to use One-Time First-Run Setup."
log "  Full Standalone & Cluster guide: docs/DEPLOYMENT_GUIDE.md"
