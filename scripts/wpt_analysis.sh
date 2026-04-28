#!/bin/bash

LOGFILE="/home/scott/Repo/mycel/full_wpt_results.log"
STATSFILE="/home/scott/Repo/mycel/wpt_run_stats.txt"

echo "=========================================="
echo "WPT Test Run - Category Analysis"
echo "=========================================="
echo ""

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