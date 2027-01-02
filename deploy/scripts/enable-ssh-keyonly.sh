#!/usr/bin/env bash
# SparkVE-HyperVisor — Safe SSH Key-Only Hardening Operator Script
# Installs/verifies an Ed25519 public key, validates sshd configuration via sshd -t,
# tests key-only SSH login before disabling password/keyboard-interactive authentication,
# and configures AllowUsers via a drop-in file.
# Default mode is --dry-run (no host changes). Pass --apply to execute.
# Zero hardcoded secrets, IP addresses, or SSH ports.
set -euo pipefail
umask 077
export LC_ALL=C

DRY_RUN=1
TARGET_USER=""
ALLOW_USERS_RAW=""
PUBKEY_FILE=""
VERIFY_HOST=""
VERIFY_PORT=""
VERIFY_IDENTITY=""
SKIP_REMOTE_TEST=0
SSHD_CONFIG="/etc/ssh/sshd_config"
DROPIN_PATH="/etc/ssh/sshd_config.d/99-sparkve-keyonly.conf"

TMP_DIR=""
BACKUP_FILE=""
DROPIN_MODIFIED=0
DROPIN_EXISTED=0

log() {
  printf '[enable-ssh-keyonly] %s %s\n' "$(date -u +'%Y-%m-%dT%H:%M:%SZ')" "$*" >&2
}

die() {
  log "ERROR: $*"
  exit 1
}

usage() {
  cat >&2 << 'EOF'
Usage: enable-ssh-keyonly.sh --user <username> [options]

Options:
  --user <username>         Target account to verify and authorize (required)
  --allow-users <list>      Space- or comma-separated AllowUsers list (default: --user)
  --pubkey-file <path>      Ed25519 public key file to verify/install into authorized_keys
  --verify-host <host>      Host or SSH alias used to test key-only login before hardening
  --verify-port <port>      Optional SSH port (1-65535) used for --verify-host test
  --verify-identity <path>  Optional private key path used only for ssh -i test
  --skip-remote-test        Allow --apply without running remote SSH login verification
  --sshd-config <path>      Path to main sshd_config (default: /etc/ssh/sshd_config)
  --dropin-path <path>      Drop-in config path (default: /etc/ssh/sshd_config.d/99-sparkve-keyonly.conf)
  --dry-run                 Print planned actions without modifying the host (default)
  --apply                   Apply changes after validation and backup
  -h, --help                Show this help message
EOF
}

cleanup() {
  local rc=$?
  set +e
  if ((rc != 0 && DROPIN_MODIFIED == 1)); then
    if ((DROPIN_EXISTED == 1)) && [[ -n "${BACKUP_FILE}" && -f "${BACKUP_FILE}" ]]; then
      log "rolling back drop-in ${DROPIN_PATH} from backup"
      cp -p -- "${BACKUP_FILE}" "${DROPIN_PATH}"
    else
      log "removing partially applied drop-in ${DROPIN_PATH}"
      rm -f -- "${DROPIN_PATH}"
    fi
  fi
  if [[ -n "${TMP_DIR}" && -d "${TMP_DIR}" ]]; then
    rm -rf -- "${TMP_DIR}"
  fi
  exit "${rc}"
}
trap cleanup EXIT INT TERM

require_cmd() {
  local cmd="$1"
  command -v "${cmd}" > /dev/null 2>&1 || die "required command not found: ${cmd}"
}

validate_username() {
  local user="$1"
  [[ "${user}" =~ ^[a-z_][a-z0-9_-]{0,31}$ ]] || die "invalid username: ${user}"
}

validate_abs_path() {
  local path="$1"
  local label="$2"
  [[ "${path}" == /* ]] || die "${label} must be an absolute path: ${path}"
  [[ "${path}" != *".."* ]] || die "${label} must not contain '..': ${path}"
  [[ "${path}" != *$'\n'* ]] || die "${label} must not contain newlines"
}

validate_port() {
  local port="$1"
  [[ "${port}" =~ ^[0-9]+$ ]] || die "port must be numeric: ${port}"
  if ((port < 1 || port > 65535)); then
    die "port out of range (1-65535): ${port}"
  fi
}

validate_ed25519_keyfile() {
  local keyfile="$1"
  [[ -f "${keyfile}" && -r "${keyfile}" ]] || die "public key file not readable: ${keyfile}"

  local line_count
  line_count="$(grep -cvE '^[[:space:]]*(#|$)' -- "${keyfile}" || true)"
  if ((line_count != 1)); then
    die "public key file must contain exactly one non-comment key line: ${keyfile}"
  fi

  local key_line
  key_line="$(grep -vE '^[[:space:]]*(#|$)' -- "${keyfile}")"
  if [[ ! "${key_line}" =~ ^ssh-ed25519[[:space:]]+[A-Za-z0-9+/]+={0,2}([[:space:]]+[^[:space:][:cntrl:]].*)?$ ]]; then
    die "public key must be a valid bare ssh-ed25519 entry (no forced options prefix): ${keyfile}"
  fi

  local fp_out
  fp_out="$(ssh-keygen -lf "${keyfile}" 2>&1)" || die "ssh-keygen rejected public key: ${fp_out}"
  [[ "${fp_out}" == *"(ED25519)"* ]] || die "public key is not recognized as ED25519: ${fp_out}"
  log "verified ed25519 key fingerprint: ${fp_out}"
}

build_allow_users_list() {
  local raw="$1"
  local -n _out="$2"
  _out=()
  local normalized
  normalized="${raw//,/ }"
  local -a tokens=()
  IFS=' ' read -r -a tokens <<< "${normalized}"
  local token
  for token in "${tokens[@]}"; do
    [[ -n "${token}" ]] || continue
    validate_username "${token}"
    _out+=("${token}")
  done
  if ((${#_out[@]} == 0)); then
    die "AllowUsers list must contain at least one valid username"
  fi
}

parse_args() {
  while (($# > 0)); do
    case "$1" in
      --user)
        (($# >= 2)) || die "--user requires a value"
        TARGET_USER="$2"
        shift 2
        ;;
      --allow-users)
        (($# >= 2)) || die "--allow-users requires a value"
        ALLOW_USERS_RAW="$2"
        shift 2
        ;;
      --pubkey-file)
        (($# >= 2)) || die "--pubkey-file requires a value"
        PUBKEY_FILE="$2"
        shift 2
        ;;
      --verify-host)
        (($# >= 2)) || die "--verify-host requires a value"
        VERIFY_HOST="$2"
        shift 2
        ;;
      --verify-port)
        (($# >= 2)) || die "--verify-port requires a value"
        VERIFY_PORT="$2"
        shift 2
        ;;
      --verify-identity)
        (($# >= 2)) || die "--verify-identity requires a value"
        VERIFY_IDENTITY="$2"
        shift 2
        ;;
      --skip-remote-test)
        SKIP_REMOTE_TEST=1
        shift
        ;;
      --sshd-config)
        (($# >= 2)) || die "--sshd-config requires a value"
        SSHD_CONFIG="$2"
        shift 2
        ;;
      --dropin-path)
        (($# >= 2)) || die "--dropin-path requires a value"
        DROPIN_PATH="$2"
        shift 2
        ;;
      --dry-run)
        DRY_RUN=1
        shift
        ;;
      --apply)
        DRY_RUN=0
        shift
        ;;
      -h | --help)
        usage
        exit 0
        ;;
      *)
        die "unknown argument: $1"
        ;;
    esac
  done
}

verify_user_ed25519_authorized_key() {
  local auth_file="$1"
  [[ -f "${auth_file}" && -r "${auth_file}" ]] || die "authorized_keys not found or unreadable: ${auth_file}"

  local found=0
  local line fp_tmp
  fp_tmp="$(mktemp "${TMP_DIR}/authkey.XXXXXX")"
  while IFS= read -r line || [[ -n "${line}" ]]; do
    if [[ "${line}" =~ ^[[:space:]]*ssh-ed25519[[:space:]]+[A-Za-z0-9+/]+={0,2}([[:space:]]+.*)?$ ]]; then
      printf '%s\n' "${line}" > "${fp_tmp}"
      if ssh-keygen -lf "${fp_tmp}" > /dev/null 2>&1; then
        found=1
        break
      fi
    fi
  done < "${auth_file}"
  rm -f -- "${fp_tmp}"

  if ((found == 0)); then
    die "no valid ssh-ed25519 key found in ${auth_file}"
  fi
  log "confirmed at least one valid ssh-ed25519 key in ${auth_file}"
}

install_pubkey_if_needed() {
  local home_dir="$1"
  local user_uid="$2"
  local user_gid="$3"
  local ssh_dir="${home_dir}/.ssh"
  local auth_file="${ssh_dir}/authorized_keys"

  local key_line key_body
  key_line="$(grep -vE '^[[:space:]]*(#|$)' -- "${PUBKEY_FILE}")"
  key_body="$(printf '%s\n' "${key_line}" | awk '{print $1" "$2}')"

  if ((DRY_RUN == 1)); then
    log "[DRY-RUN] would ensure ${ssh_dir} (mode 0700, owner ${user_uid}:${user_gid})"
    log "[DRY-RUN] would install verified ed25519 key into ${auth_file} (mode 0600, deduplicated)"
    return 0
  fi

  install -d -m 0700 -o "${user_uid}" -g "${user_gid}" -- "${ssh_dir}"
  if [[ ! -f "${auth_file}" ]]; then
    install -m 0600 -o "${user_uid}" -g "${user_gid}" /dev/null "${auth_file}"
  fi

  if grep -Fq -- "${key_body}" "${auth_file}"; then
    log "ed25519 public key already present in ${auth_file}"
  else
    printf '%s\n' "${key_line}" >> "${auth_file}"
    log "installed ed25519 public key into ${auth_file}"
  fi
  chmod 0600 -- "${auth_file}"
  chown "${user_uid}:${user_gid}" -- "${auth_file}"
}

check_sshd_dropin_included() {
  local dropin_dir
  dropin_dir="$(dirname -- "${DROPIN_PATH}")"
  if ! grep -Eq "^[[:space:]]*Include[[:space:]]+${dropin_dir}/\*\.conf([[:space:]]|$)" -- "${SSHD_CONFIG}"; then
    die "${SSHD_CONFIG} does not contain an active Include directive for ${dropin_dir}/*.conf"
  fi
}

run_pre_hardening_ssh_test() {
  if [[ -z "${VERIFY_HOST}" ]]; then
    if ((SKIP_REMOTE_TEST == 1)); then
      log "WARNING: skipping remote SSH key-auth test per --skip-remote-test"
      return 0
    fi
    if ((DRY_RUN == 1)); then
      log "[DRY-RUN] no --verify-host supplied; --apply requires --verify-host or --skip-remote-test"
      return 0
    fi
    die "refusing to disable password auth without --verify-host login test (or explicit --skip-remote-test)"
  fi

  if [[ "${VERIFY_HOST}" =~ [[:space:][:cntrl:]] ]] || [[ "${VERIFY_HOST}" == -* ]]; then
    die "invalid --verify-host value: ${VERIFY_HOST}"
  fi

  local -a ssh_cmd=(
    "ssh"
    "-o" "BatchMode=yes"
    "-o" "PasswordAuthentication=no"
    "-o" "KbdInteractiveAuthentication=no"
    "-o" "PreferredAuthentications=publickey"
    "-o" "StrictHostKeyChecking=yes"
    "-o" "ConnectTimeout=10"
  )
  if [[ -n "${VERIFY_PORT}" ]]; then
    ssh_cmd+=("-p" "${VERIFY_PORT}")
  fi
  if [[ -n "${VERIFY_IDENTITY}" ]]; then
    validate_abs_path "${VERIFY_IDENTITY}" "--verify-identity"
    [[ -r "${VERIFY_IDENTITY}" ]] || die "identity file not readable: ${VERIFY_IDENTITY}"
    ssh_cmd+=("-i" "${VERIFY_IDENTITY}")
  fi
  ssh_cmd+=("${TARGET_USER}@${VERIFY_HOST}" "true")

  if ((DRY_RUN == 1)); then
    log "[DRY-RUN] would test key-only login via: ssh -o BatchMode=yes -o StrictHostKeyChecking=yes ${TARGET_USER}@${VERIFY_HOST} true"
    return 0
  fi

  log "testing key-only SSH login for ${TARGET_USER}@${VERIFY_HOST} before modifying sshd"
  "${ssh_cmd[@]}" || die "pre-hardening key-only SSH login test failed; aborting without modifying sshd"
  log "pre-hardening key-only SSH login test succeeded"
}

reload_sshd_service() {
  if command -v systemctl > /dev/null 2>&1; then
    if systemctl is-active --quiet ssh.service 2> /dev/null; then
      systemctl reload ssh.service
      log "reloaded ssh.service"
      return 0
    fi
    if systemctl is-active --quiet sshd.service 2> /dev/null; then
      systemctl reload sshd.service
      log "reloaded sshd.service"
      return 0
    fi
  fi
  die "could not determine active systemd unit (ssh.service/sshd.service) to reload safely; reload manually after inspecting ${DROPIN_PATH}"
}

main() {
  parse_args "$@"

  [[ -n "${TARGET_USER}" ]] || {
    usage
    die "--user is required"
  }
  validate_username "${TARGET_USER}"
  validate_abs_path "${SSHD_CONFIG}" "--sshd-config"
  validate_abs_path "${DROPIN_PATH}" "--dropin-path"
  [[ "${DROPIN_PATH}" == *.conf ]] || die "--dropin-path must end with .conf: ${DROPIN_PATH}"

  if [[ -n "${VERIFY_PORT}" ]]; then
    validate_port "${VERIFY_PORT}"
  fi

  local -a allow_users=()
  if [[ -n "${ALLOW_USERS_RAW}" ]]; then
    build_allow_users_list "${ALLOW_USERS_RAW}" allow_users
  else
    allow_users=("${TARGET_USER}")
  fi

  require_cmd ssh-keygen
  require_cmd sshd
  require_cmd ssh
  require_cmd getent
  require_cmd awk
  require_cmd grep

  if ((DRY_RUN == 0)) && ((EUID != 0)); then
    die "--apply requires root privileges"
  fi

  local passwd_entry user_uid user_gid home_dir
  passwd_entry="$(getent passwd "${TARGET_USER}")" || die "user does not exist: ${TARGET_USER}"
  user_uid="$(printf '%s\n' "${passwd_entry}" | cut -d: -f3)"
  user_gid="$(printf '%s\n' "${passwd_entry}" | cut -d: -f4)"
  home_dir="$(printf '%s\n' "${passwd_entry}" | cut -d: -f6)"
  validate_abs_path "${home_dir}" "user home directory"

  [[ -f "${SSHD_CONFIG}" && -r "${SSHD_CONFIG}" ]] || die "sshd config not readable: ${SSHD_CONFIG}"
  check_sshd_dropin_included

  TMP_DIR="$(mktemp -d "${TMPDIR:-/tmp}/sparkve-ssh-hardening.XXXXXX")"

  if [[ -n "${PUBKEY_FILE}" ]]; then
    validate_abs_path "${PUBKEY_FILE}" "--pubkey-file"
    validate_ed25519_keyfile "${PUBKEY_FILE}"
    install_pubkey_if_needed "${home_dir}" "${user_uid}" "${user_gid}"
  fi

  if ((DRY_RUN == 0)); then
    verify_user_ed25519_authorized_key "${home_dir}/.ssh/authorized_keys"
  elif [[ -f "${home_dir}/.ssh/authorized_keys" && -r "${home_dir}/.ssh/authorized_keys" ]]; then
    verify_user_ed25519_authorized_key "${home_dir}/.ssh/authorized_keys"
  else
    log "[DRY-RUN] authorized_keys not currently readable at ${home_dir}/.ssh/authorized_keys"
  fi

  local allow_users_str
  allow_users_str="${allow_users[*]}"

  local staged_dropin="${TMP_DIR}/99-sparkve-keyonly.conf"
  cat > "${staged_dropin}" << EOF
# Managed by SparkVE-HyperVisor enable-ssh-keyonly.sh
PubkeyAuthentication yes
PasswordAuthentication no
KbdInteractiveAuthentication no
PermitEmptyPasswords no
AuthenticationMethods publickey
AllowUsers ${allow_users_str}
EOF

  log "validating baseline sshd configuration"
  sshd -t -f "${SSHD_CONFIG}" || die "baseline sshd -t failed; refusing to proceed"

  run_pre_hardening_ssh_test

  if ((DRY_RUN == 1)); then
    log "[DRY-RUN] would write drop-in ${DROPIN_PATH} with:"
    sed 's/^/[DRY-RUN]   /' -- "${staged_dropin}" >&2
    log "[DRY-RUN] would run sshd -t -f ${SSHD_CONFIG} and reload ssh/sshd service"
    log "[DRY-RUN] no files were modified"
    return 0
  fi

  local dropin_dir
  dropin_dir="$(dirname -- "${DROPIN_PATH}")"
  install -d -m 0755 -- "${dropin_dir}"

  if [[ -f "${DROPIN_PATH}" ]]; then
    DROPIN_EXISTED=1
    BACKUP_FILE="${TMP_DIR}/backup-dropin.conf"
    cp -p -- "${DROPIN_PATH}" "${BACKUP_FILE}"
    log "backed up existing drop-in before replacement"
  fi

  DROPIN_MODIFIED=1
  install -m 0644 -o 0 -g 0 -- "${staged_dropin}" "${DROPIN_PATH}"

  log "validating updated sshd configuration via sshd -t"
  sshd -t -f "${SSHD_CONFIG}" || die "updated sshd -t failed; rollback triggered"

  reload_sshd_service
  DROPIN_MODIFIED=0
  log "SSH key-only hardening completed cleanly (AllowUsers: ${allow_users_str})"
}

main "$@"
