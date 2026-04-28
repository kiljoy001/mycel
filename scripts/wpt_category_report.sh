#!/usr/bin/env bash
set -euo pipefail

: "${GOCACHE:=/tmp/gocache}"
mkdir -p "${GOCACHE}"

categories=(
  "TestWPTDomparsingBatch"
  "TestWPTCSSParsingBatch"
  "TestWPTCSSOMBatch"
)

log_dir="${WPT_LOG_DIR:-/tmp/wpt-category-logs}"
mkdir -p "${log_dir}"

failed=0
for category in "${categories[@]}"; do
  echo "[wpt-category] ${category}"
  log_file="${log_dir}/${category}.log"
  if command -v timeout >/dev/null 2>&1; then
    run_cmd=(timeout "${WPT_TIMEOUT_SEC:-180}" go test ./js -run "^${category}$" -count=1)
  else
    run_cmd=(go test ./js -run "^${category}$" -count=1)
  fi

  if GOCACHE="${GOCACHE}" "${run_cmd[@]}" >"${log_file}" 2>&1; then
    echo "[wpt-category] ${category}: PASS"
  else
    status=$?
    echo "[wpt-category] ${category}: FAIL"
    if [[ "${status}" -eq 124 ]]; then
      echo "[wpt-category] ${category}: timed out after ${WPT_TIMEOUT_SEC:-180}s" | tee -a "${log_file}"
    fi
    echo "[wpt-category] tail ${log_file}:"
    tail -n 40 "${log_file}" || true
    failed=$((failed + 1))
  fi
done

if [[ "${ALLOW_FAILURES:-0}" == "1" ]]; then
  echo "[wpt-category] completed with ${failed} failing category batches (allowed)"
  exit 0
fi

if [[ "${failed}" -ne 0 ]]; then
  echo "[wpt-category] completed with ${failed} failing category batches"
  exit 1
fi

echo "[wpt-category] all category batches passed"
