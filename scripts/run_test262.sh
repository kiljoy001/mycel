#!/usr/bin/env bash
# Run the official test262 suite in shards and aggregate the pass/fail/skip
# counts. Extra arguments are forwarded to `go test`, for example:
#
#   scripts/run_test262.sh -test262-exclude='^(built-ins/Temporal|intl402/)'
#   scripts/run_test262.sh -test262-filter='^built-ins/Array/'
#
# Environment:
#   MYCEL_TEST262_SHARDS  number of parallel shards (default: 8)
#   MYCEL_TEST262_ROOT    test262 checkout (default: /home/scott/Repo/test262)
set -euo pipefail

repo_root=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
shards=${MYCEL_TEST262_SHARDS:-8}
root=${MYCEL_TEST262_ROOT:-/home/scott/Repo/test262}
out_dir="$repo_root/wpt-reports/test262"
mkdir -p "$out_dir"

if [[ ! -f "$root/harness/sta.js" ]]; then
	printf 'test262 checkout not found at %s (set MYCEL_TEST262_ROOT)\n' "$root" >&2
	exit 2
fi

pass=0
fail=0
skip=0
failed_shards=0
pids=()
logs=()

for ((i = 0; i < shards; i++)); do
	log="$out_dir/shard-$i-of-$shards.log"
	logs+=("$log")
	(
		cd "$repo_root"
		go test ./js -run '^TestTest262Suite$' -count=1 -timeout 60m \
			-test262-root "$root" \
			-test262-shard "$i/$shards" \
			"$@" >"$log" 2>&1
	) &
	pids+=($!)
done

for pid in "${pids[@]}"; do
	if ! wait "$pid"; then
		failed_shards=$((failed_shards + 1))
	fi
done

for log in "${logs[@]}"; do
	line=$(grep -a "test262 shard" "$log" | tail -1 || true)
	if [[ -z $line ]]; then
		printf 'shard log without summary: %s\n' "$log" >&2
		continue
	fi
	printf '%s\n' "$line"
	p=$(sed -n 's/.*pass=\([0-9]*\).*/\1/p' <<<"$line")
	f=$(sed -n 's/.*fail=\([0-9]*\).*/\1/p' <<<"$line")
	s=$(sed -n 's/.*skip=\([0-9]*\).*/\1/p' <<<"$line")
	pass=$((pass + ${p:-0}))
	fail=$((fail + ${f:-0}))
	skip=$((skip + ${s:-0}))
done

printf 'test262 total: pass=%d fail=%d skip=%d\n' "$pass" "$fail" "$skip"
printf 'logs: %s\n' "$out_dir"
if ((failed_shards > 0 || fail > 0)); then
	exit 1
fi
