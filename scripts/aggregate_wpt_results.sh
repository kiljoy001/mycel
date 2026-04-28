#!/bin/bash
LOG_FILE="/home/scott/Repo/mycel/full_wpt_results.log"

if [ ! -f "$LOG_FILE" ]; then
    echo "Log file not found."
    exit 1
fi

TOTAL=$(cat "$LOG_FILE" | wc -l)
PASSED=$(grep -o "Passed: [0-9]*" "$LOG_FILE" | awk '{sum+=$2} END {print sum}')
FAILED=$(grep -o "Failed: [0-9]*" "$LOG_FILE" | awk '{sum+=$2} END {print sum}')
TOTAL_SUBTESTS=$(grep -o "Total: [0-9]*" "$LOG_FILE" | awk '{sum+=$2} END {print sum}')

echo "=== WPT Results Summary ==="
echo "Files processed: $TOTAL"
echo "Subtests found: $TOTAL_SUBTESTS"
echo "Subtests passed: ${PASSED:-0}"
echo "Subtests failed: ${FAILED:-0}"

echo -e "\n=== Top Failing Categories ==="
awk -F'] ' '{print $2}' "$LOG_FILE" | awk -F'/' '{print $2}' | sort | uniq -c | sort -nr | head -n 10
