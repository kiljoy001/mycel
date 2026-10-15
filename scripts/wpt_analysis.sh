#!/bin/bash

REPORT_DIR="${MYCEL_WPT_REPORT_DIR:-/home/scott/Repo/mycel/wpt-reports/latest}"
LOGFILE="${MYCEL_WPT_LEGACY_LOG:-${REPORT_DIR}/full_wpt_results.log}"
REPORT_MD="${REPORT_DIR}/report.md"
SUMMARY_JSON="${REPORT_DIR}/summary.json"

echo "=========================================="
echo "WPT Test Run - Category Analysis"
echo "=========================================="
echo ""

if [ -f "$REPORT_MD" ]; then
    echo "Structured report: $REPORT_MD"
    echo "Summary JSON: $SUMMARY_JSON"
    echo ""
    sed -n '/^## By Category/,$p' "$REPORT_MD" | sed -n '1,80p'
    exit 0
fi

# Get all unique test categories from completed tests
if [ -f "$LOGFILE" ]; then
    # Extract categories from completed tests
    grep -oE "^[^/]*/[^/]*" "$LOGFILE" | sort | uniq -c | sort -rn | head -30
fi

echo ""
echo "=========================================="
echo "Detailed Results by Category"
echo "=========================================="

# For each major category, show pass/fail
for cat in dom xhr fetch css html url; do
    cat_results=$(grep "^[^/]*/$cat/" "$LOGFILE" 2>/dev/null || echo "")
    if [ -n "$cat_results" ]; then
        passed=$(echo "$cat_results" | grep -o "Passed: [0-9]*" | sed 's/Passed: //' | paste -sd+ | bc 2>/dev/null || echo "0")
        failed=$(echo "$cat_results" | grep -o "Failed: [0-9]*" | sed 's/Failed: //' | paste -sd+ | bc 2>/dev/null || echo "0")
        total=$((passed + failed))
        if [ $total -gt 0 ]; then
            rate=$(echo "scale=1; $passed * 100 / $total" | bc 2>/dev/null || echo "N/A")
            echo "$cat: $passed/$total passed ($rate%)"
        fi
    fi
done

echo ""
echo "=========================================="
echo "Recent Failures"
echo "=========================================="
grep "Failed: [1-9]" "$LOGFILE" | tail -20
