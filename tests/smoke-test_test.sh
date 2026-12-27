#!/usr/bin/env bash
set -euo pipefail

TEST_TMP_DIR=""
TEST_ORIG_PATH=""
TEST_IMAGE="ghcr.io/example/immich-server:4.0.1-amd64"

set_up() {
  SMOKE_TEST_SOURCED=1 source ./.github/scripts/smoke-test.sh
  TEST_ORIG_PATH="${PATH}"
  TEST_TMP_DIR="$(mktemp -d)"
  mkdir -p "${TEST_TMP_DIR}/bin" "${TEST_TMP_DIR}/repo/.github/scripts"
  printf 'process.stdout.write("SMOKE_OK\\n");\n' >"${TEST_TMP_DIR}/repo/.github/scripts/smoke-test.mjs"
  SMOKE_REPO_ROOT="${TEST_TMP_DIR}/repo"
  SMOKE_TMP_DIR=""
}

tear_down() {
  case "${TEST_TMP_DIR:-}" in
  "") ;;
  *)
    rm -rf "${TEST_TMP_DIR}"
    TEST_TMP_DIR=""
    ;;
  esac
}

install_mock_docker() {
  local mode
  mode="${1:-happy}"
  cat >"${TEST_TMP_DIR}/bin/docker" <<EOF
#!/usr/bin/env bash
set -euo pipefail
MODE="${mode}"
case "\$*" in
*"--entrypoint /bin/sh"*)
  case "\${MODE}" in
  shell_present) exit 0 ;;
  *) exit 1 ;;
  esac
  ;;
*"--entrypoint /bin/bash"* | *"--entrypoint /usr/bin/curl"*)
  exit 1
  ;;
*"--entrypoint /usr/local/bin/restic"*)
  case "\${MODE}" in
  restic_present) exit 0 ;;
  *) exit 1 ;;
  esac
  ;;
*"IMMICH_WORKERS_EXCLUDE=api"*)
  case "\${MODE}" in
  hc_skip_fail) exit 1 ;;
  *) exit 0 ;;
  esac
  ;;
*"IMMICH_HOST=example.com"*)
  case "\${MODE}" in
  hc_host_pass) exit 0 ;;
  *) exit 1 ;;
  esac
  ;;
*"healthcheck extra"*)
  case "\${MODE}" in
  hc_extra_pass) exit 0 ;;
  *) exit 1 ;;
  esac
  ;;
*"healthcheck"*)
  case "\${MODE}" in
  hc_fail_closed_broken) exit 0 ;;
  *) exit 1 ;;
  esac
  ;;
*"--input-type=module"*)
  case "\${MODE}" in
  node_fail) exit 1 ;;
  node_bad_output)
    printf 'WRONG\n'
    exit 0
    ;;
  *)
    printf 'SMOKE_OK\n'
    exit 0
    ;;
  esac
  ;;
*)
  exit 0
  ;;
esac
EOF
  chmod 0755 "${TEST_TMP_DIR}/bin/docker"
}

test_die_messages() {
  local exit_code
  local output
  set +e
  output="$(
    set -e
    (die) 2>&1
  )"
  exit_code=$?
  set -e
  assert_equals "1" "${exit_code}"
  assert_contains "Unexpected failure" "${output}"

  set +e
  output="$(
    set -e
    (die "custom failure") 2>&1
  )"
  exit_code=$?
  set -e
  assert_equals "1" "${exit_code}"
  assert_contains "custom failure" "${output}"
}

test_main_help_and_missing_args() {
  local output
  output="$(
    set -e
    main -h
  )"
  assert_contains "Usage:" "${output}"
  output="$(
    set -e
    main --help
  )"
  assert_contains "Usage:" "${output}"

  local exit_code
  set +e
  output="$(
    set -e
    (main) 2>&1
  )"
  exit_code=$?
  set -e
  assert_equals "1" "${exit_code}"
  assert_contains "Missing required argument" "${output}"
}

test_check_dependencies() {
  install_mock_docker happy
  PATH="${TEST_TMP_DIR}/bin:${TEST_ORIG_PATH}" check_dependencies
  assert_successful_code

  local exit_code
  local output
  set +e
  output="$(
    set -e
    (PATH="${TEST_TMP_DIR}/bin" check_dependencies) 2>&1
  )"
  exit_code=$?
  set -e
  assert_equals "1" "${exit_code}"
  assert_contains "Missing required commands" "${output}"
}

test_validate_inputs_failures() {
  local exit_code
  set +e
  (validate_inputs "") >/dev/null 2>&1
  exit_code=$?
  set -e
  assert_equals "1" "${exit_code}"

  rm -f "${TEST_TMP_DIR}/repo/.github/scripts/smoke-test.mjs"
  set +e
  (validate_inputs "${TEST_IMAGE}") >/dev/null 2>&1
  exit_code=$?
  set -e
  assert_equals "1" "${exit_code}"
}

test_cleanup_removes_tmp_dir() {
  local temp_dir
  temp_dir="$(mktemp -d)"
  SMOKE_TMP_DIR="${temp_dir}"
  cleanup
  cleanup
  assert_directory_not_exists "${temp_dir}"
}

test_verify_absent_binaries() {
  install_mock_docker happy
  PATH="${TEST_TMP_DIR}/bin:${TEST_ORIG_PATH}" verify_absent_binaries "${TEST_IMAGE}" >/dev/null
  assert_successful_code

  local mode
  local exit_code
  for mode in shell_present restic_present; do
    install_mock_docker "${mode}"
    set +e
    (PATH="${TEST_TMP_DIR}/bin:${TEST_ORIG_PATH}" verify_absent_binaries "${TEST_IMAGE}") >/dev/null 2>&1
    exit_code=$?
    set -e
    assert_equals "1" "${exit_code}"
  done
}

test_verify_launcher_healthcheck() {
  install_mock_docker happy
  PATH="${TEST_TMP_DIR}/bin:${TEST_ORIG_PATH}" verify_launcher_healthcheck "${TEST_IMAGE}" >/dev/null
  assert_successful_code

  local mode
  local exit_code
  for mode in hc_skip_fail hc_fail_closed_broken hc_host_pass hc_extra_pass; do
    install_mock_docker "${mode}"
    set +e
    (PATH="${TEST_TMP_DIR}/bin:${TEST_ORIG_PATH}" verify_launcher_healthcheck "${TEST_IMAGE}") >/dev/null 2>&1
    exit_code=$?
    set -e
    assert_equals "1" "${exit_code}"
  done
}

test_run_node_runtime_smoke() {
  SMOKE_TMP_DIR="$(mktemp -d)"
  install_mock_docker happy
  PATH="${TEST_TMP_DIR}/bin:${TEST_ORIG_PATH}" run_node_runtime_smoke "${TEST_IMAGE}" >/dev/null
  assert_successful_code

  local mode
  local exit_code
  for mode in node_fail node_bad_output; do
    install_mock_docker "${mode}"
    set +e
    (PATH="${TEST_TMP_DIR}/bin:${TEST_ORIG_PATH}" run_node_runtime_smoke "${TEST_IMAGE}") >/dev/null 2>&1
    exit_code=$?
    set -e
    assert_equals "1" "${exit_code}"
  done
  cleanup
}

test_main_happy_path_and_trace() {
  install_mock_docker happy
  local output
  output="$(
    set -e
    PATH="${TEST_TMP_DIR}/bin:${TEST_ORIG_PATH}" main "${TEST_IMAGE}"
  )"
  assert_contains "All checks passed" "${output}"

  local trace_output
  trace_output="$(
    set -e
    PATH="${TEST_TMP_DIR}/bin:${TEST_ORIG_PATH}" TRACE=1 main "${TEST_IMAGE}" 2>&1
  )"
  assert_contains "All checks passed" "${trace_output}"
}

test_resolve_repo_root() {
  SMOKE_REPO_ROOT=""
  SMOKE_SCRIPT_PATH="./.github/scripts/smoke-test.sh"
  resolve_repo_root
  assert_file_exists "${SMOKE_REPO_ROOT}/.github/scripts/smoke-test.mjs"

  SMOKE_REPO_ROOT="${TEST_TMP_DIR}/repo"
  resolve_repo_root
  assert_equals "${TEST_TMP_DIR}/repo" "${SMOKE_REPO_ROOT}"
}

test_entrypoint_execution() {
  local output
  output="$(
    set -e
    SMOKE_TEST_SOURCED=0 source ./.github/scripts/smoke-test.sh --help
  )"
  assert_contains "Usage:" "${output}"
}
