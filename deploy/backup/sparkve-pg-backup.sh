#!/usr/bin/env bash
# SparkVE-HyperVisor — PostgreSQL 17+ Encrypted Backup & Restore-Test Tool
# Format: pg_dump -Fc -> zstd -> SHA-256 -> optional age encryption -> optional off-node hook.
# No secrets are hardcoded; configure authentication via PGPASSFILE, Unix socket peer auth, or environment.
set -euo pipefail
umask 077
export LC_ALL=C

BACKUP_DIR="${BACKUP_DIR:-/var/backups/sparkve/postgres}"
RETENTION_DAYS="${RETENTION_DAYS:-30}"
ZSTD_LEVEL="${ZSTD_LEVEL:-3}"
ZSTD_THREADS="${ZSTD_THREADS:-0}"
AGE_RECIPIENT="${AGE_RECIPIENT:-}"
AGE_RECIPIENTS_FILE="${AGE_RECIPIENTS_FILE:-}"
AGE_IDENTITY_FILE="${AGE_IDENTITY_FILE:-}"
OFFNODE_HOOK_SCRIPT="${OFFNODE_HOOK_SCRIPT:-}"
RESTORE_TEST_DB="${RESTORE_TEST_DB:-sparkve_restore_test}"
KEEP_RESTORE_TEST_DB="${KEEP_RESTORE_TEST_DB:-0}"
PG_DB="${SPARKVE_PG_DB:-${PGDATABASE:-sparkve}}"

log() {
  printf '[sparkve-pg-backup] %s %s\n' "$(date -u +'%Y-%m-%dT%H:%M:%SZ')" "$*" >&2
}

die() {
  log "ERROR: $*"
  exit 1
}

require_cmd() {
  local cmd="$1"
  command -v "${cmd}" > /dev/null 2>&1 || die "required command not found: ${cmd}"
}

validate_abs_dir() {
  local path="$1"
  [[ "${path}" == /* ]] || die "directory must be absolute: ${path}"
  [[ "${path}" != *".."* ]] || die "directory must not contain '..': ${path}"
}

validate_safe_dbname() {
  local db="$1"
  [[ "${db}" =~ ^[a-zA-Z_][a-zA-Z0-9_]{0,62}$ ]] || die "invalid database identifier: ${db}"
}

# Build psql/pg_dump connection args cleanly without eval or leaking credentials on argv.
build_pg_args() {
  local -n _out="$1"
  _out=()
  if [[ -n "${SPARKVE_PG_DSN:-}" ]]; then
    if [[ "${SPARKVE_PG_DSN}" =~ ://[^/@]+:[^/@]+@ || "${SPARKVE_PG_DSN}" == *password=* ]]; then
      die "SPARKVE_PG_DSN must not embed passwords on argv; use PGPASSFILE or PGHOST/PGPORT/PGUSER/PG_DB env vars"
    fi
    _out+=("--dbname=${SPARKVE_PG_DSN}")
    return 0
  fi
  if [[ -n "${PGHOST:-}" ]]; then
    _out+=("--host=${PGHOST}")
  fi
  if [[ -n "${PGPORT:-}" ]]; then
    _out+=("--port=${PGPORT}")
  fi
  if [[ -n "${PGUSER:-}" ]]; then
    _out+=("--username=${PGUSER}")
  fi
  _out+=("--dbname=${PG_DB}")
}

TMP_FILES=()
RESTORE_ADMIN_ARGS=()
cleanup_tmp() {
  local f
  for f in "${TMP_FILES[@]:-}"; do
    if [[ -n "${f}" && -e "${f}" ]]; then
      rm -f -- "${f}"
    fi
  done
}
trap cleanup_tmp EXIT

do_backup() {
  require_cmd pg_dump
  require_cmd zstd
  require_cmd sha256sum
  validate_abs_dir "${BACKUP_DIR}"
  [[ "${ZSTD_LEVEL}" =~ ^[0-9]+$ ]] || die "ZSTD_LEVEL must be numeric"
  [[ "${ZSTD_THREADS}" =~ ^[0-9]+$ ]] || die "ZSTD_THREADS must be numeric"
  [[ "${RETENTION_DAYS}" =~ ^[0-9]+$ ]] || die "RETENTION_DAYS must be numeric"

  install -d -m 0700 -- "${BACKUP_DIR}"

  local ts base raw_tmp final_file sha_file
  ts="$(date -u +'%Y%m%dT%H%M%SZ')"
  base="sparkve-pg-${ts}"
  raw_tmp="$(mktemp "${BACKUP_DIR}/.${base}.XXXXXX.dump.zst")"
  TMP_FILES+=("${raw_tmp}")

  local -a pg_args
  build_pg_args pg_args

  log "starting pg_dump -Fc + zstd (level=${ZSTD_LEVEL}, threads=${ZSTD_THREADS})"
  pg_dump -Fc --no-owner --no-privileges "${pg_args[@]}" \
    | zstd -"${ZSTD_LEVEL}" -T"${ZSTD_THREADS}" --quiet -o "${raw_tmp}" -f

  if [[ -n "${AGE_RECIPIENT}" || -n "${AGE_RECIPIENTS_FILE}" ]]; then
    require_cmd age
    local enc_tmp
    enc_tmp="$(mktemp "${BACKUP_DIR}/.${base}.XXXXXX.dump.zst.age")"
    TMP_FILES+=("${enc_tmp}")
    local -a age_args=("--encrypt" "--output" "${enc_tmp}")
    if [[ -n "${AGE_RECIPIENTS_FILE}" ]]; then
      [[ -r "${AGE_RECIPIENTS_FILE}" ]] || die "AGE_RECIPIENTS_FILE not readable: ${AGE_RECIPIENTS_FILE}"
      age_args+=("--recipients-file" "${AGE_RECIPIENTS_FILE}")
    fi
    if [[ -n "${AGE_RECIPIENT}" ]]; then
      age_args+=("--recipient" "${AGE_RECIPIENT}")
    fi
    age "${age_args[@]}" "${raw_tmp}"
    rm -f -- "${raw_tmp}"
    final_file="${BACKUP_DIR}/${base}.dump.zst.age"
    mv -f -- "${enc_tmp}" "${final_file}"
  else
    final_file="${BACKUP_DIR}/${base}.dump.zst"
    mv -f -- "${raw_tmp}" "${final_file}"
  fi

  sha_file="${final_file}.sha256"
  (
    cd -- "${BACKUP_DIR}"
    sha256sum -- "$(basename -- "${final_file}")" > "$(basename -- "${sha_file}")"
    sha256sum --check --strict --quiet -- "$(basename -- "${sha_file}")"
  )
  chmod 0600 -- "${final_file}" "${sha_file}"
  log "backup verified: ${final_file}"

  if [[ -n "${OFFNODE_HOOK_SCRIPT}" ]]; then
    [[ "${OFFNODE_HOOK_SCRIPT}" == /* ]] || die "OFFNODE_HOOK_SCRIPT must be an absolute path"
    [[ "${OFFNODE_HOOK_SCRIPT}" != *".."* ]] || die "OFFNODE_HOOK_SCRIPT must not contain '..'"
    [[ -x "${OFFNODE_HOOK_SCRIPT}" ]] || die "OFFNODE_HOOK_SCRIPT is not executable: ${OFFNODE_HOOK_SCRIPT}"
    log "running off-node copy hook: ${OFFNODE_HOOK_SCRIPT}"
    "${OFFNODE_HOOK_SCRIPT}" "${final_file}" "${sha_file}"
  fi

  if ((RETENTION_DAYS > 0)); then
    find "${BACKUP_DIR}" -maxdepth 1 -type f \
      \( -name 'sparkve-pg-*.dump.zst' -o -name 'sparkve-pg-*.dump.zst.age' -o -name 'sparkve-pg-*.sha256' \) \
      -mtime +"${RETENTION_DAYS}" -print0 | xargs -0 -r rm -f --
  fi
}

do_restore_test() {
  local archive="${1:-}"
  [[ -n "${archive}" ]] || die "usage: $0 --restore-test <archive-path>"
  [[ -r "${archive}" ]] || die "archive not readable: ${archive}"
  [[ -r "${archive}.sha256" ]] || die "checksum file missing: ${archive}.sha256"

  validate_safe_dbname "${RESTORE_TEST_DB}"
  if [[ "${RESTORE_TEST_DB}" != "sparkve_restore_test" && "${RESTORE_TEST_DB}" != *_test ]]; then
    die "RESTORE_TEST_DB must be 'sparkve_restore_test' or end with '_test' for safety"
  fi

  require_cmd sha256sum
  require_cmd zstd
  require_cmd psql
  require_cmd pg_restore

  local archive_dir archive_base
  archive_dir="$(dirname -- "${archive}")"
  archive_base="$(basename -- "${archive}")"
  (
    cd -- "${archive_dir}"
    sha256sum --check --strict --quiet -- "${archive_base}.sha256"
  )
  log "checksum verified for ${archive}"

  local plain_dump
  plain_dump="$(mktemp "${TMPDIR:-/tmp}/sparkve-restore.XXXXXX.dump")"
  TMP_FILES+=("${plain_dump}")

  if [[ "${archive}" == *.age ]]; then
    require_cmd age
    [[ -n "${AGE_IDENTITY_FILE}" && -r "${AGE_IDENTITY_FILE}" ]] || die "AGE_IDENTITY_FILE must point to a readable age identity file"
    age --decrypt --identity "${AGE_IDENTITY_FILE}" -- "${archive}" \
      | zstd -dc --quiet > "${plain_dump}"
  else
    zstd -dc --quiet -- "${archive}" > "${plain_dump}"
  fi

  RESTORE_ADMIN_ARGS=("--dbname=postgres")
  if [[ -n "${PGHOST:-}" ]]; then
    RESTORE_ADMIN_ARGS+=("--host=${PGHOST}")
  fi
  if [[ -n "${PGPORT:-}" ]]; then
    RESTORE_ADMIN_ARGS+=("--port=${PGPORT}")
  fi
  if [[ -n "${PGUSER:-}" ]]; then
    RESTORE_ADMIN_ARGS+=("--username=${PGUSER}")
  fi

  drop_test_db() {
    if [[ "${KEEP_RESTORE_TEST_DB}" != "1" ]]; then
      psql -v ON_ERROR_STOP=1 "${RESTORE_ADMIN_ARGS[@]}" \
        -c "DROP DATABASE IF EXISTS \"${RESTORE_TEST_DB}\" WITH (FORCE);" > /dev/null 2>&1 || true
    fi
    cleanup_tmp
  }
  trap drop_test_db EXIT

  log "recreating scratch restore database ${RESTORE_TEST_DB}"
  psql -v ON_ERROR_STOP=1 "${RESTORE_ADMIN_ARGS[@]}" \
    -c "DROP DATABASE IF EXISTS \"${RESTORE_TEST_DB}\" WITH (FORCE);" > /dev/null
  psql -v ON_ERROR_STOP=1 "${RESTORE_ADMIN_ARGS[@]}" \
    -c "CREATE DATABASE \"${RESTORE_TEST_DB}\";" > /dev/null

  local -a restore_args=("--dbname=${RESTORE_TEST_DB}" "--no-owner" "--no-privileges" "--exit-on-error")
  if [[ -n "${PGHOST:-}" ]]; then
    restore_args+=("--host=${PGHOST}")
  fi
  if [[ -n "${PGPORT:-}" ]]; then
    restore_args+=("--port=${PGPORT}")
  fi
  if [[ -n "${PGUSER:-}" ]]; then
    restore_args+=("--username=${PGUSER}")
  fi
  pg_restore "${restore_args[@]}" "${plain_dump}"

  local -a verify_args=("--dbname=${RESTORE_TEST_DB}" "--tuples-only" "--no-align" "-v" "ON_ERROR_STOP=1")
  if [[ -n "${PGHOST:-}" ]]; then
    verify_args+=("--host=${PGHOST}")
  fi
  if [[ -n "${PGPORT:-}" ]]; then
    verify_args+=("--port=${PGPORT}")
  fi
  if [[ -n "${PGUSER:-}" ]]; then
    verify_args+=("--username=${PGUSER}")
  fi

  local tbl_count mig_count
  tbl_count="$(psql "${verify_args[@]}" -c "SELECT COUNT(*) FROM information_schema.tables WHERE table_schema = 'public';")"
  mig_count="$(psql "${verify_args[@]}" -c "SELECT COUNT(*) FROM schema_migrations;")"
  log "restore-test succeeded: tables=${tbl_count} migrations=${mig_count} db=${RESTORE_TEST_DB}"
}

usage() {
  printf 'Usage: %s [--backup | --restore-test <archive-path>]\n' "$0" >&2
  exit 2
}

main() {
  local mode="${1:---backup}"
  case "${mode}" in
    --backup | backup)
      do_backup
      ;;
    --restore-test | restore-test)
      do_restore_test "${2:-}"
      ;;
    *)
      usage
      ;;
  esac
}

main "$@"
