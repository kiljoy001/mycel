#!/bin/bash

REPORT_DIR="${MYCEL_WPT_REPORT_DIR:-/home/scott/Repo/mycel/wpt-reports/latest}"
LOGFILE="${MYCEL_WPT_LEGACY_LOG:-${REPORT_DIR}/full_wpt_results.log}"
STATSFILE="${REPORT_DIR}/wpt_run_stats.txt"
PIDFILE="${REPORT_DIR}/wpt_run_pid.txt"
REPORT_MD="${REPORT_DIR}/report.md"
SUMMARY_JSON="${REPORT_DIR}/summary.json"

echo "=========================================="
echo "WPT Test Run Status Report"
echo "=========================================="
echo "Generated: $(date)"
echo ""

# Check if running
if [ -f "$PIDFILE" ]; then
    PID=$(cat "$PIDFILE")
    if ps -p $PID > /dev/null 2>&1; then
        echo "Status: RUNNING (PID: $PID)"
    else
        echo "Status: COMPLETED or FAILED (PID: $PID)"
    fi
else
    echo "Status: NOT STARTED"
fi
echo ""

if [ -f "$REPORT_MD" ]; then
    echo "Report: $REPORT_MD"
    echo "Summary JSON: $SUMMARY_JSON"
    echo ""
    sed -n '1,80p' "$REPORT_MD"
    echo ""
    echo "Recent issues:"
    grep '^| `' "$REPORT_MD" | tail -10 || true
    echo ""
    echo "=========================================="
    exit 0
fi

# Parse results
if [ -f "$LOGFILE" ]; then
    TOTAL_TESTS=$(wc -l < "$LOGFILE")
    TOTAL_PASSED=$(grep -o "Passed: [0-9]*" "$LOGFILE" | sed 's/Passed: //' | paste -sd+ | bc 2>/dev/null || echo "0")
    TOTAL_FAILED=$(grep -o "Failed: [0-9]*" "$LOGFILE" | sed 's/Failed: //' | paste -sd+ | bc 2>/dev/null || echo "0")

    # Get last test run
    LAST_LINE=$(tail -1 "$LOGFILE")
    echo "Progress: $TOTAL_TESTS / 60470 tests processed"
    echo ""

    # Calculate pass rate for tests that actually ran
    if [ "$TOTAL_PASSED" -gt 0 ] || [ "$TOTAL_FAILED" -gt 0 ]; then
        TOTAL_RUN=$((TOTAL_PASSED + TOTAL_FAILED))
        PASS_RATE=$(echo "scale=2; $TOTAL_PASSED * 100 / $TOTAL_RUN" | bc 2>/dev/null || echo "N/A")
        echo "Tests with results: $TOTAL_RUN"
        echo "  Passed: $TOTAL_PASSED"
        echo "  Failed: $TOTAL_FAILED"
        echo "  Pass Rate: $PASS_RATE%"
    fi

    echo ""
    echo "Last 5 tests:"
    tail -5 "$LOGFILE" | while read line; do
        echo "  $line"
    done
else
    echo "No results file found yet."
fi

echo ""
echo "Log file: $LOGFILE"
echo "Report dir: $REPORT_DIR"
echo "Full output: ${REPORT_DIR}/stdout.log"
echo "=========================================="
