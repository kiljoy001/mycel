#!/bin/bash

REPORT_DIR="${MYCEL_WPT_REPORT_DIR:-/home/scott/Repo/mycel/wpt-reports/latest}"
LOGFILE="${MYCEL_WPT_LEGACY_LOG:-${REPORT_DIR}/full_wpt_results.log}"
STDOUT_LOG="${REPORT_DIR}/stdout.log"
STATSFILE="${REPORT_DIR}/wpt_run_stats.txt"
PIDFILE="${REPORT_DIR}/wpt_run_pid.txt"

mkdir -p "$REPORT_DIR"

echo "Starting WPT test runner in background..."
echo "Report dir: $REPORT_DIR"
echo "Markdown report: ${REPORT_DIR}/report.md"
echo "Summary JSON: ${REPORT_DIR}/summary.json"
echo "JSONL results: ${REPORT_DIR}/results.jsonl"
echo "Legacy log: $LOGFILE"
echo "Stats file: $STATSFILE"
echo "PID file: $PIDFILE"

# Get starting time
START_TIME=$(date +%s)

# Run tests in background with nohup. Use setsid when available so command
# runners that clean up their own process group do not kill the WPT run.
cd /home/scott/Repo/mycel

WPT_ENV=(
    MYCEL_WPT_REPORT_DIR="$REPORT_DIR"
    MYCEL_WPT_LEGACY_LOG="$LOGFILE"
    MYCEL_WPT_RUNNER="${MYCEL_WPT_RUNNER:-light}"
    MYCEL_WPT_RESUME="${MYCEL_WPT_RESUME:-1}"
    MYCEL_WPT_OFFSET="${MYCEL_WPT_OFFSET:-0}"
    MYCEL_WPT_LIMIT="${MYCEL_WPT_LIMIT:-0}"
    MYCEL_WPT_SHARD_INDEX="${MYCEL_WPT_SHARD_INDEX:-0}"
    MYCEL_WPT_SHARD_COUNT="${MYCEL_WPT_SHARD_COUNT:-1}"
    MYCEL_WPT_TIMEOUT_SEC="${MYCEL_WPT_TIMEOUT_SEC:-60}"
    MYCEL_WPT_LIGHT_TIMEOUT_MS="${MYCEL_WPT_LIGHT_TIMEOUT_MS:-250}"
)

if command -v setsid >/dev/null 2>&1; then
    nohup setsid env "${WPT_ENV[@]}" go test -v ./js -run '^TestWPTAllRunner$' -count=1 -timeout 0 > "$STDOUT_LOG" 2>&1 &
else
    nohup env "${WPT_ENV[@]}" go test -v ./js -run '^TestWPTAllRunner$' -count=1 -timeout 0 > "$STDOUT_LOG" 2>&1 &
fi
TEST_PID=$!
echo $TEST_PID > "$PIDFILE"

echo "WPT test runner started with PID: $TEST_PID"
echo "Started at: $(date)" > "$STATSFILE"
echo "PID: $TEST_PID" >> "$STATSFILE"

# Give it a moment to start
sleep 2

# Check if it's running
if ps -p $TEST_PID > /dev/null; then
    echo "Process is running"
    # Initial status
    if [ -f "$LOGFILE" ]; then
        INITIAL_COUNT=$(wc -l < "$LOGFILE")
    else
        INITIAL_COUNT=0
    fi
    echo "Initial test count: $INITIAL_COUNT" >> "$STATSFILE"
else
    echo "Process exited early!"
    tail -50 "$STDOUT_LOG"
fi

echo "Monitoring progress..."
echo "Check report with: sed -n '1,220p' ${REPORT_DIR}/report.md"
echo "Follow legacy log with: tail -f $LOGFILE"
echo "Full output: tail -f $STDOUT_LOG"
