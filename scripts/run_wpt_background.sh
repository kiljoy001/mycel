#!/bin/bash

LOGFILE="/home/scott/Repo/mycel/full_wpt_results.log"
STATSFILE="/home/scott/Repo/mycel/wpt_run_stats.txt"
PIDFILE="/home/scott/Repo/mycel/wpt_run_pid.txt"

echo "Starting WPT test runner in background..."
echo "Log file: $LOGFILE"
echo "Stats file: $STATSFILE"
echo "PID file: $PIDFILE"

# Get starting time
START_TIME=$(date +%s)

# Run tests in background with nohup
cd /home/scott/Repo/mycel

nohup go test -v ./js/... -run "TestWPTAllRunner" -timeout 0 > /home/scott/Repo/mycel/full_run_stdout.log 2>&1 &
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
    echo "Initial test count: $(wc -l < $LOGFILE 2>/dev/null || echo 0)" >> "$STATSFILE"
else
    echo "Process exited early!"
    tail -50 /home/scott/Repo/mycel/full_run_stdout.log
fi

echo "Monitoring progress..."
echo "Check status with: tail -f $LOGFILE"
echo "Full output: tail -f /home/scott/Repo/mycel/full_run_stdout.log"