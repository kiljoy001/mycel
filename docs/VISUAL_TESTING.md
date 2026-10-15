# Visual testing

Mycel's layout tests exercise geometry but cannot show whether a page looks right.
Capture the real UI at a fixed window size:

```sh
scripts/capture_visual.sh file:///absolute/path/to/page.html /tmp/mycel-page.png 1280x900
```

The command builds the current source, starts an isolated Xvfb display, opens
the page in Mycel, and saves a PNG. Set `MYCEL_VISUAL_SETTLE_SECONDS` for pages
that need more time to load. `MYCEL_VISUAL_BIN` can point to a prebuilt binary.
The capture includes Mycel's navigation bar. It uses a temporary DUI settings
directory so a saved window size does not change the result.

The browser control server and WebDriver screenshot route also return a real
base64 PNG when Mycel has a display. Headless sessions have no pixels to
capture and return an error.

For automated review, keep a reference PNG captured with the same window size,
font, and environment. ImageMagick can produce a difference image:

```sh
compare reference.png /tmp/mycel-page.png /tmp/mycel-diff.png
```

Review the new image and difference image for text wrapping, clipping, wrong
colors, missing controls, and interaction states. Pixel differences alone are
not a reliable pass criterion when fonts or display backends differ.
