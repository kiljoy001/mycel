#!/usr/bin/env bash
set -euo pipefail

# Render a page in the real Mycel UI and save a PNG for visual review.
# Usage: scripts/capture_visual.sh URL OUTPUT.png [WINDOW_SIZE]

if (($# < 2 || $# > 3)); then
	printf 'usage: %s URL OUTPUT.png [WINDOW_SIZE]\n' "$0" >&2
	exit 2
fi

for tool in xvfb-run xwininfo import identify python3 realpath; do
	if ! command -v "$tool" >/dev/null 2>&1; then
		printf 'missing required tool: %s\n' "$tool" >&2
		exit 1
	fi
done

repo_root=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
page_url=$1
output_path=$(realpath -m "$2")
window_size=${3:-1280x900}
if [[ ! $window_size =~ ^[0-9]+x[0-9]+$ ]]; then
	printf 'invalid window size: %s (expected WIDTHxHEIGHT)\n' "$window_size" >&2
	exit 2
fi

work_dir=$(mktemp -d)
trap 'rm -rf "$work_dir"' EXIT
mkdir -p "$work_dir/config/duit/mycel" "$(dirname "$output_path")"
printf '%s\n' "$window_size" >"$work_dir/config/duit/mycel/dimensions"

mycel_bin=${MYCEL_VISUAL_BIN:-$work_dir/mycel}
if [[ ! -x $mycel_bin ]]; then
	(cd "$repo_root" && go build -o "$mycel_bin" ./cmd/mycel)
fi

export APPDATA="$work_dir/config"
export MYCEL_VISUAL_BIN_PATH="$mycel_bin"
export MYCEL_VISUAL_PAGE_URL="$page_url"
export MYCEL_VISUAL_OUTPUT_PATH="$output_path"
export MYCEL_VISUAL_LOG_PATH="$work_dir/mycel.log"

screen_width=${window_size%x*}
screen_height=${window_size#*x}
xvfb-run -a -s "-screen 0 ${screen_width}x${screen_height}x24" bash -c '
	set -euo pipefail
	"$MYCEL_VISUAL_BIN_PATH" "$MYCEL_VISUAL_PAGE_URL" >"$MYCEL_VISUAL_LOG_PATH" 2>&1 &
	mycel_pid=$!
	trap '\''kill "$mycel_pid" 2>/dev/null || true; wait "$mycel_pid" 2>/dev/null || true'\'' EXIT
	ready=0
	for ((attempt=0; attempt<30; attempt++)); do
		if xwininfo -name mycel >/dev/null 2>&1; then ready=1; break; fi
		if ! kill -0 "$mycel_pid" 2>/dev/null; then
			cat "$MYCEL_VISUAL_LOG_PATH" >&2
			exit 1
		fi
		sleep 0.2
	done
	if ((ready == 0)); then
		printf "Mycel window did not appear\n" >&2
		cat "$MYCEL_VISUAL_LOG_PATH" >&2
		exit 1
	fi
	# duit waits for the first devdraw mouse event before returning from NewDUI.
	python3 - <<'\''PY'\''
import ctypes

x11 = ctypes.CDLL("libX11.so.6")
x11.XOpenDisplay.restype = ctypes.c_void_p
display = x11.XOpenDisplay(None)
if not display:
    raise RuntimeError("cannot open X display")
x11.XWarpPointer(ctypes.c_void_p(display), 0, 0, 0, 0, 0, 0, 20, 20)
x11.XFlush(ctypes.c_void_p(display))
x11.XCloseDisplay(ctypes.c_void_p(display))
PY
	# Give page loading and its first draw time to finish before capture.
	sleep "${MYCEL_VISUAL_SETTLE_SECONDS:-2}"
	for ((attempt=0; attempt<40; attempt++)); do
		if ! kill -0 "$mycel_pid" 2>/dev/null; then
			cat "$MYCEL_VISUAL_LOG_PATH" >&2
			exit 1
		fi
		if import -window mycel "$MYCEL_VISUAL_OUTPUT_PATH" 2>/dev/null; then
			colors=$(identify -format "%k" "$MYCEL_VISUAL_OUTPUT_PATH")
			if ((colors > 1)); then exit 0; fi
		fi
		sleep 0.5
	done
	printf "Mycel window stayed blank\n" >&2
	cat "$MYCEL_VISUAL_LOG_PATH" >&2
	exit 1
'

printf 'Captured %s\n' "$output_path"
