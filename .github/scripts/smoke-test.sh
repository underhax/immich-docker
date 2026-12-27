#!/usr/bin/env bash
set -euo pipefail

SMOKE_TMP_DIR=""
SMOKE_REPO_ROOT="${SMOKE_REPO_ROOT:-}"
SMOKE_SCRIPT_PATH="${SMOKE_SCRIPT_PATH:-$0}"

die() {
  local message
  message="${1:-Unexpected failure}"
  printf 'Error: %s\n' "${message}" >&2
  exit 1
}

usage() {
  printf 'Usage: %s [OPTIONS] <IMAGE_TAG>\n' "$0"
  printf 'Run runtime smoke tests against a scratch Immich Server image.\n'
  printf 'Options:\n'
  printf '  -h, --help    Display usage instructions\n'
  printf 'Environment:\n'
  printf '  TRACE=1          Enable bash execution tracing\n'
  printf '  SMOKE_REPO_ROOT  Override repository root containing .github/scripts/\n'
}

cleanup() {
  trap - EXIT INT TERM
  case "${SMOKE_TMP_DIR:-}" in
  ?*)
    rm -rf "${SMOKE_TMP_DIR}"
    SMOKE_TMP_DIR=""
    ;;
  *)
    :
    ;;
  esac
}

check_dependencies() {
  local cmd
  local missing
  missing=""
  for cmd in docker mktemp; do
    if ! command -v "${cmd}" >/dev/null 2>&1; then
      missing="${missing}${missing:+ }${cmd}"
    fi
  done
  test -z "${missing}" || die "Missing required commands: ${missing}"
}

resolve_repo_root() {
  local script_dir
  case "${SMOKE_REPO_ROOT}" in
  "")
    script_dir="$(dirname "${SMOKE_SCRIPT_PATH}")"
    script_dir="$(cd "${script_dir}" && pwd)" || die "Failed to determine script directory"
    SMOKE_REPO_ROOT="$(cd "${script_dir}/../.." && pwd)" || die "Failed to determine repository root"
    ;;
  *)
    :
    ;;
  esac
}

validate_inputs() {
  local image_tag
  local smoke_script
  image_tag="${1:-}"
  test -n "${image_tag}" || die "Missing required argument: <IMAGE_TAG>"
  smoke_script="${SMOKE_REPO_ROOT}/.github/scripts/smoke-test.mjs"
  test -f "${smoke_script}" || die "Missing smoke script: ${smoke_script}"
}

verify_absent_binaries() {
  local image_tag
  local entry
  image_tag="${1}"
  printf '[smoke] Verifying shell and excluded binaries are absent in %s\n' "${image_tag}"
  for entry in /bin/sh /bin/bash /usr/bin/curl /usr/local/bin/restic; do
    if docker run --rm --network=none --entrypoint "${entry}" "${image_tag}" >/dev/null 2>&1; then
      die "${entry} unexpectedly exists in ${image_tag}"
    fi
  done
}

verify_launcher_healthcheck() {
  local image_tag
  image_tag="${1}"
  printf '[smoke] Verifying immich-launcher healthcheck behavior\n'
  docker run --rm --read-only --network=none --cap-drop=ALL --security-opt=no-new-privileges --user 65534:65534 \
    -e IMMICH_WORKERS_EXCLUDE=api \
    --entrypoint /usr/local/bin/immich-launcher "${image_tag}" healthcheck >/dev/null ||
    die "immich-launcher healthcheck did not skip when api worker is excluded"

  if docker run --rm --read-only --network=none --cap-drop=ALL --security-opt=no-new-privileges --user 65534:65534 \
    --entrypoint /usr/local/bin/immich-launcher "${image_tag}" healthcheck >/dev/null 2>&1; then
    die "immich-launcher healthcheck unexpectedly passed without running server"
  fi

  if docker run --rm --read-only --network=none --cap-drop=ALL --security-opt=no-new-privileges --user 65534:65534 \
    -e IMMICH_HOST=example.com \
    --entrypoint /usr/local/bin/immich-launcher "${image_tag}" healthcheck >/dev/null 2>&1; then
    die "immich-launcher healthcheck unexpectedly accepted non-loopback host"
  fi

  if docker run --rm --read-only --network=none --cap-drop=ALL --security-opt=no-new-privileges --user 65534:65534 \
    --entrypoint /usr/local/bin/immich-launcher "${image_tag}" healthcheck extra >/dev/null 2>&1; then
    die "immich-launcher healthcheck unexpectedly accepted extra arguments"
  fi
}

run_node_runtime_smoke() {
  local image_tag
  local smoke_script
  local output_file
  local status
  image_tag="${1}"
  smoke_script="${SMOKE_REPO_ROOT}/.github/scripts/smoke-test.mjs"
  output_file="${SMOKE_TMP_DIR}/smoke.out"
  printf '[smoke] Executing Node.js runtime verification inside %s\n' "${image_tag}"
  status=0
  docker run --rm -i \
    --read-only \
    --network=none \
    --cap-drop=ALL \
    --security-opt=no-new-privileges \
    --user 65534:65534 \
    --workdir /usr/src/app/server \
    --tmpfs /tmp:mode=1777,noexec,nosuid,nodev,size=64m \
    --entrypoint /usr/local/bin/node \
    "${image_tag}" --input-type=module <"${smoke_script}" >"${output_file}" || status=$?
  case "${status}" in
  [1-9]*)
    die "Node.js runtime smoke test exited with status ${status}"
    ;;
  *)
    :
    ;;
  esac
  if ! grep -qx 'SMOKE_OK' "${output_file}"; then
    die "Node.js runtime smoke test did not report SMOKE_OK"
  fi
}

main() {
  case "${TRACE:-0}" in
  1)
    set -x
    ;;
  *)
    :
    ;;
  esac

  local first_arg
  first_arg="${1:-}"
  case "${first_arg}" in
  -h | --help)
    usage
    cleanup
    return 0
    ;;
  "")
    usage >&2
    die "Missing required argument: <IMAGE_TAG>"
    ;;
  *)
    :
    ;;
  esac

  local image_tag
  image_tag="${1}"

  resolve_repo_root
  check_dependencies
  validate_inputs "${image_tag}"

  SMOKE_TMP_DIR="$(mktemp -d)" || die "Failed to create temporary directory"

  verify_absent_binaries "${image_tag}"
  verify_launcher_healthcheck "${image_tag}"
  run_node_runtime_smoke "${image_tag}"

  printf '[smoke] All checks passed for %s\n' "${image_tag}"
  cleanup
  return 0
}

case "${SMOKE_TEST_SOURCED:-0}" in
0)
  trap cleanup EXIT INT TERM
  main "$@"
  ;;
*)
  :
  ;;
esac
