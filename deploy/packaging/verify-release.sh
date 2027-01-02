#!/usr/bin/env bash
set -euo pipefail

# Verifies SparkVE release artifact checksums and Cosign signatures (SC-01).
# Usage: ./verify-release.sh [--require-signature] [artifact-dir]
REQUIRE_SIGNATURE=0
ARTIFACT_DIR=""

for arg in "$@"; do
  case "${arg}" in
    --require-signature)
      REQUIRE_SIGNATURE=1
      ;;
    -h | --help)
      echo "Usage: $0 [--require-signature] [artifact-dir]"
      exit 0
      ;;
    -*)
      echo "error: unknown option: ${arg}" >&2
      exit 2
      ;;
    *)
      if [[ -n "${ARTIFACT_DIR}" ]]; then
        echo "error: unexpected extra argument: ${arg}" >&2
        exit 2
      fi
      ARTIFACT_DIR="${arg}"
      ;;
  esac
done

ARTIFACT_DIR="${ARTIFACT_DIR:-.}"

if [[ ! -d "${ARTIFACT_DIR}" ]]; then
  echo "error: artifact directory not found: ${ARTIFACT_DIR}" >&2
  exit 2
fi
if [[ ! -f "${ARTIFACT_DIR}/SHA256SUMS.txt" ]]; then
  echo "error: missing SHA256SUMS.txt in ${ARTIFACT_DIR}" >&2
  exit 1
fi

(
  cd "${ARTIFACT_DIR}"
  sha256sum -c SHA256SUMS.txt
)

COSIGN_IDENTITY_REGEXP="${COSIGN_IDENTITY_REGEXP:-^https://github\.com/alsyundawy/SparkVE-HyperVisor/\.github/workflows/.*$}"
COSIGN_IDENTITY_BODY="${COSIGN_IDENTITY_REGEXP#^}"
COSIGN_IDENTITY_BODY="${COSIGN_IDENTITY_BODY%\$}"
COSIGN_OIDC_ISSUER="${COSIGN_OIDC_ISSUER:-https://token.actions.githubusercontent.com}"
BUNDLE_PATH="${ARTIFACT_DIR}/SHA256SUMS.txt.bundle"
if [[ "${REQUIRE_SIGNATURE}" -eq 1 ]]; then
  if [[ ! -f "${BUNDLE_PATH}" ]]; then
    echo "error: --require-signature set, but missing ${BUNDLE_PATH}" >&2
    exit 1
  fi
  if ! command -v cosign > /dev/null 2>&1; then
    echo "error: --require-signature set, but cosign is not installed" >&2
    exit 1
  fi
  cosign verify-blob --bundle "${BUNDLE_PATH}" \
    --certificate-identity-regexp="^(?:${COSIGN_IDENTITY_BODY})$" \
    --certificate-oidc-issuer="${COSIGN_OIDC_ISSUER}" \
    "${ARTIFACT_DIR}/SHA256SUMS.txt"
elif command -v cosign > /dev/null 2>&1 && [[ -f "${BUNDLE_PATH}" ]]; then
  cosign verify-blob --bundle "${BUNDLE_PATH}" \
    --certificate-identity-regexp="^(?:${COSIGN_IDENTITY_BODY})$" \
    --certificate-oidc-issuer="${COSIGN_OIDC_ISSUER}" \
    "${ARTIFACT_DIR}/SHA256SUMS.txt"
else
  echo "info: cosign bundle not present; SHA-256 verification passed"
fi
