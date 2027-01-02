#!/usr/bin/env bash
# SparkVE-HyperVisor — Encrypted Host Configuration Backup Tool (PRR G.6 #6)
# Installs to: /usr/local/bin/sparkve-host-config-backup.sh (mode 0755 root:root)
#
# Archives existing allowlisted /etc/{sparkve,corosync,ceph,network,libvirt/qemu,patroni,keepalived,etcd,nut}
# directories into tar.zst (+ optional age encryption) with SHA-256 verification and optional off-node hook.
# Defaults to --dry-run; pass --apply explicitly to create an archive.
# Zero hardcoded passwords, tokens, keys, SSH ports, or public IPs.
set -euo pipefail
umask 077
export LC_ALL=C

BACKUP_DIR="${BACKUP_DIR:-/var/backups/sparkve/host-config}"
RETENTION_DAYS="${RETENTION_DAYS:-30}"
ZSTD_LEVEL="${ZSTD_LEVEL:-3}"
ZSTD_THREADS="${ZSTD_THREADS:-0}"
AGE_RECIPIENT="${AGE_RECIPIENT:-}"
AGE_RECIPIENTS_FILE="${AGE_RECIPIENTS_FILE:-}"
OFFNODE_HOOK_SCRIPT="${OFFNODE_HOOK_SCRIPT:-}"
DRY_RUN=1

readonly -a ALLOWLIST_DIRS=(
  "/etc/sparkve"
  "/etc/corosync"
  "/etc/ceph"
  "/etc/network"
  "/etc/libvirt/qemu"
  "/etc/patroni"
  "/etc/keepalived"
  "/etc/etcd"
  "/etc/nut"
)

TMP_FILES=()

log() {
  printf '[sparkve-host-config-backup] %s %s\n' "$(date -u +'%Y-%m-%dT%H:%M:%SZ')" "$*" >&2
}

die() {
  log "ERROR: $*"
  exit 1
}

usage() {
  cat >&2 << 'EOF'
Usage: sparkve-host-config-backup.sh [options]

Options:
  --dry-run                    Inspect allowlisted directories and print plan (default)
  --apply                      Create compressed archive, SHA-256 checksum, and optional age encryption
  --backup-dir <abs-path>      Destination directory (default: /var/backups/sparkve/host-config)
  --retention-days <days>      Remove archives older than N days, 0 disables (default: 30)
  --age-recipient <recipient>  Optional age public key recipient for encryption
  --age-recipients-file <path> Optional absolute path to readable age recipients file
  --offnode-hook <abs-path>    Optional executable hook invoked with <archive> <sha256>
  -h, --help                   Show this help message
EOF
}

require_cmd() {
  local cmd="$1"
  command -v "${cmd}" > /dev/null 2>&1 || die "required command not found: ${cmd}"
}

validate_abs_path() {
  local path="$1"
  local label="$2"
  [[ "${path}" == /* ]] || die "${label} must be an absolute path: ${path}"
  [[ "${path}" != *".."* ]] || die "${label} must not contain '..': ${path}"
  [[ "${path}" != *$'\n'* && "${path}" != *$'\r'* ]] || die "${label} must not contain newlines"
}

validate_uint() {
  local val="$1"
  local label="$2"
  [[ "${val}" =~ ^[0-9]+$ ]] || die "${label} must be a non-negative integer: ${val}"
}

cleanup_tmp() {
  local f
  if ((${#TMP_FILES[@]} == 0)); then
    return 0
  fi
  for f in "${TMP_FILES[@]}"; do
    if [[ -n "${f}" && -e "${f}" ]]; then
      rm -f -- "${f}"
    fi
  done
}
trap cleanup_tmp EXIT

parse_args() {
  while (($# > 0)); do
    case "$1" in
      --dry-run)
        DRY_RUN=1
        shift
        ;;
      --apply)
        DRY_RUN=0
        shift
        ;;
      --backup-dir)
        (($# >= 2)) || die "--backup-dir requires a value"
        BACKUP_DIR="$2"
        shift 2
        ;;
      --retention-days)
        (($# >= 2)) || die "--retention-days requires a value"
        RETENTION_DAYS="$2"
        shift 2
        ;;
      --age-recipient)
        (($# >= 2)) || die "--age-recipient requires a value"
        AGE_RECIPIENT="$2"
        shift 2
        ;;
      --age-recipients-file)
        (($# >= 2)) || die "--age-recipients-file requires a value"
        AGE_RECIPIENTS_FILE="$2"
        shift 2
        ;;
      --offnode-hook)
        (($# >= 2)) || die "--offnode-hook requires a value"
        OFFNODE_HOOK_SCRIPT="$2"
        shift 2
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

  validate_abs_path "${BACKUP_DIR}" "BACKUP_DIR"
  validate_uint "${RETENTION_DAYS}" "RETENTION_DAYS"
  validate_uint "${ZSTD_LEVEL}" "ZSTD_LEVEL"
  validate_uint "${ZSTD_THREADS}" "ZSTD_THREADS"

  if [[ -n "${AGE_RECIPIENT}" ]]; then
    [[ "${AGE_RECIPIENT}" != -* ]] || die "AGE_RECIPIENT must not start with '-'"
    [[ "${AGE_RECIPIENT}" != *$'\n'* && "${AGE_RECIPIENT}" != *$'\r'* ]] || die "AGE_RECIPIENT must not contain newlines"
  fi
  if [[ -n "${AGE_RECIPIENTS_FILE}" ]]; then
    validate_abs_path "${AGE_RECIPIENTS_FILE}" "AGE_RECIPIENTS_FILE"
  fi
  if [[ -n "${OFFNODE_HOOK_SCRIPT}" ]]; then
    validate_abs_path "${OFFNODE_HOOK_SCRIPT}" "OFFNODE_HOOK_SCRIPT"
  fi
}

collect_allowlisted_dirs() {
  local -n _out_rel="$1"
  _out_rel=()
  local dir
  for dir in "${ALLOWLIST_DIRS[@]}"; do
    if [[ -L "${dir}" ]]; then
      log "WARNING: skipping symlinked allowlisted path: ${dir}"
      continue
    fi
    if [[ -d "${dir}" ]]; then
      _out_rel+=("${dir#/}")
    fi
  done
}

main() {
  parse_args "$@"

  local -a rel_dirs=()
  collect_allowlisted_dirs rel_dirs

  if ((DRY_RUN == 1)); then
    log "DRY-RUN: destination=${BACKUP_DIR} retention_days=${RETENTION_DAYS}"
    if ((${#rel_dirs[@]} == 0)); then
      log "DRY-RUN: no existing allowlisted configuration directories found"
    else
      local rel
      for rel in "${rel_dirs[@]}"; do
        log "DRY-RUN: would archive /${rel}"
      done
    fi
    if [[ -n "${AGE_RECIPIENT}" || -n "${AGE_RECIPIENTS_FILE}" ]]; then
      log "DRY-RUN: would encrypt archive with age (.tar.zst.age) and write .sha256"
    else
      log "DRY-RUN: would write unencrypted .tar.zst and .sha256 (configure AGE_RECIPIENT or AGE_RECIPIENTS_FILE for encryption)"
    fi
    if [[ -n "${OFFNODE_HOOK_SCRIPT}" ]]; then
      log "DRY-RUN: would invoke off-node hook ${OFFNODE_HOOK_SCRIPT}"
    fi
    return 0
  fi

  ((${#rel_dirs[@]} > 0)) || die "no existing allowlisted configuration directories found to archive"

  require_cmd tar
  require_cmd zstd
  require_cmd sha256sum
  if [[ -n "${AGE_RECIPIENT}" || -n "${AGE_RECIPIENTS_FILE}" ]]; then
    require_cmd age
  fi
  if [[ -n "${AGE_RECIPIENTS_FILE}" ]]; then
    [[ -r "${AGE_RECIPIENTS_FILE}" ]] || die "AGE_RECIPIENTS_FILE is not readable: ${AGE_RECIPIENTS_FILE}"
  fi
  if [[ -n "${OFFNODE_HOOK_SCRIPT}" ]]; then
    [[ -x "${OFFNODE_HOOK_SCRIPT}" ]] || die "OFFNODE_HOOK_SCRIPT is not executable: ${OFFNODE_HOOK_SCRIPT}"
  fi

  install -d -m 0700 -- "${BACKUP_DIR}"

  local ts base raw_tmp final_file sha_file final_base sha_base
  ts="$(date -u +'%Y%m%dT%H%M%SZ')"
  base="sparkve-host-config-${ts}"
  raw_tmp="$(mktemp "${BACKUP_DIR}/.${base}.XXXXXX.tar.zst")"
  TMP_FILES+=("${raw_tmp}")

  log "archiving ${#rel_dirs[@]} allowlisted config directories (zstd level=${ZSTD_LEVEL}, threads=${ZSTD_THREADS})"
  tar -C / --numeric-owner -cf - -- "${rel_dirs[@]}" \
    | zstd -"${ZSTD_LEVEL}" -T"${ZSTD_THREADS}" --quiet -o "${raw_tmp}" -f

  if [[ -n "${AGE_RECIPIENT}" || -n "${AGE_RECIPIENTS_FILE}" ]]; then
    local enc_tmp
    enc_tmp="$(mktemp "${BACKUP_DIR}/.${base}.XXXXXX.tar.zst.age")"
    TMP_FILES+=("${enc_tmp}")
    local -a age_args=("--encrypt" "--output" "${enc_tmp}")
    if [[ -n "${AGE_RECIPIENTS_FILE}" ]]; then
      age_args+=("--recipients-file" "${AGE_RECIPIENTS_FILE}")
    fi
    if [[ -n "${AGE_RECIPIENT}" ]]; then
      age_args+=("--recipient" "${AGE_RECIPIENT}")
    fi
    age "${age_args[@]}" -- "${raw_tmp}"
    rm -f -- "${raw_tmp}"
    final_file="${BACKUP_DIR}/${base}.tar.zst.age"
    mv -f -- "${enc_tmp}" "${final_file}"
  else
    final_file="${BACKUP_DIR}/${base}.tar.zst"
    mv -f -- "${raw_tmp}" "${final_file}"
  fi

  sha_file="${final_file}.sha256"
  final_base="$(basename -- "${final_file}")"
  sha_base="$(basename -- "${sha_file}")"
  (
    cd -- "${BACKUP_DIR}"
    sha256sum -- "${final_base}" > "${sha_base}"
    sha256sum --check --strict --quiet -- "${sha_base}"
  )
  chmod 0600 -- "${final_file}" "${sha_file}"
  log "host config backup verified: ${final_file}"

  if [[ -n "${OFFNODE_HOOK_SCRIPT}" ]]; then
    log "running off-node copy hook: ${OFFNODE_HOOK_SCRIPT}"
    "${OFFNODE_HOOK_SCRIPT}" "${final_file}" "${sha_file}"
  fi

  if ((RETENTION_DAYS > 0)); then
    find "${BACKUP_DIR}" -maxdepth 1 -type f \
      \( -name 'sparkve-host-config-*.tar.zst' -o -name 'sparkve-host-config-*.tar.zst.age' -o -name 'sparkve-host-config-*.sha256' \) \
      -mtime +"${RETENTION_DAYS}" -print0 | xargs -0 -r rm -f --
  fi
}

main "$@"
