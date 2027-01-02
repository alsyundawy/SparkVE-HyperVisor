#!/usr/bin/env bash
set -euo pipefail

# Remasters an official Debian 13 netinst ISO with SparkVE preseed (INS-01 / INS-02).
# Requires xorriso and official Debian 13 ISO downloaded & SHA-256 verified by operator.
SRC_ISO="${1:-}"
OUT_ISO="${2:-sparkve-debian13-autoinstall.iso}"
PRESEED_CFG="$(dirname "$0")/preseed-debian13.cfg"

if [[ -z "${SRC_ISO}" || ! -f "${SRC_ISO}" ]]; then
  echo "usage: $0 <path-to-official-debian13-netinst.iso> [output.iso]" >&2
  exit 2
fi
if ! command -v xorriso > /dev/null 2>&1; then
  echo "error: xorriso is required (apt install xorriso)" >&2
  exit 1
fi
if [[ ! -f "${PRESEED_CFG}" ]]; then
  echo "error: missing ${PRESEED_CFG}" >&2
  exit 1
fi

xorriso -indev "${SRC_ISO}" \
  -outdev "${OUT_ISO}" \
  -map "${PRESEED_CFG}" /preseed.cfg \
  -boot_image any replay

sha256sum "${OUT_ISO}" > "${OUT_ISO}.sha256"
echo "Built ${OUT_ISO} (checksum: ${OUT_ISO}.sha256)"
