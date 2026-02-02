# GEMINI.md - Context for Mycel Project

## Project Overview

**Mycel** is a basic, portable web browser written in **Go**. It is primarily optimized for **Plan 9** systems (9front, 9legacy) but also supports **plan9port** on macOS and Linux.

The application uses the **duit** UI toolkit for its interface. It focuses on rendering server-side websites and includes rudimentary support for HTML5 and CSS.

**Key Features:**
*   **Target Platforms:** Plan 9, macOS/Linux (with Plan9Port).
*   **UI Engine:** `duit` (pure Go UI toolkit).
*   **Rendering:** Basic HTML5/CSS, Images (pre-loaded), TLS support.
*   **JavaScript:** Experimental support via `goja` (requires `-jsinsecure` flag).
*   **Architecture:** Modular design with separate packages for browser logic, styling, DOM nodes, and JS execution.

## Directory Structure

*   `cmd/mycel/`: Contains the `main.go` entry point.
*   `browser/`: Core browser logic (navigation, history, page rendering).
*   `browser/duitx/`: Extensions to the `duit` UI library.
*   `browser/fs/`: File system interactions (likely 9P related).
*   `browser/history/`: Browser history management.
*   `img/`: Image processing and handling.
*   `js/`: JavaScript engine integration (experimental).
*   `logger/`: Logging utilities.
*   `nodes/`: DOM node manipulation and structure.
*   `style/`: CSS parsing and application logic.
*   `package.rc`: Plan 9 `rc` script for building and packaging releases.

## Building and Running

### Prerequisites
*   **Go Compiler:** 1.23.0 or later.
*   **Plan 9 Environment:** A native Plan 9 system or `plan9port` installed on Linux/macOS.

### Compilation
Standard Go commands are used for development:

```bash
# Install dependencies
go mod download

# Build and install the binary
go install ./cmd/mycel
```

### Running
Run the browser from the command line:

```bash
mycel [options] [url]
```

**Common Options:**
*   `-v`: Verbose output.
*   `-vv`: Debug level output (very verbose).
*   `-jsinsecure`: Activate experimental JavaScript support.
*   `-cpu <filename>`: Write CPU profile to file.
*   `-mem <filename>`: Write memory profile to file.

**Example:**
```bash
mycel -v https://google.com
```

### Packaging (Plan 9)
The `package.rc` script is used to build release tarballs for `amd64` and `386`. It runs tests, builds the binary, and packages it with necessary assets.

## Development Conventions

*   **Language:** Go (Golang).
*   **Styling:** Follows standard Go formatting (`gofmt`).
*   **Testing:** Unit tests are co-located with source files (e.g., `browser_test.go`). Run them with `go test ./...`.
*   **Experimental Features:** JavaScript support is considered experimental and potentially insecure ("Use on your own Risk!").
*   **UI Logic:** heavily relies on the `duit` library. Understanding `duit`'s layout model (Boxes, Grids, UIs) is crucial for UI work.

## Key Files
*   `README.md`: General documentation and TODOs.
*   `cmd/mycel/main.go`: Application entry point and event loop.
*   `browser/browser.go`: Central controller for the browser session.
*   `go.mod`: Dependency definitions.
