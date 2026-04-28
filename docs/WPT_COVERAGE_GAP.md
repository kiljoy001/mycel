# WPT Test Coverage Gap Analysis

This document outlines the current state of Web Platform Tests (WPT) coverage for Mycel and identifies critical areas that are not currently being tested.

## Current Coverage

Mycel currently runs batch tests for the following WPT categories in [js/wpt_runner_test.go](file:///home/scott/Repo/mycel/js/wpt_runner_test.go):

| Category | Description |
| :--- | :--- |
| `dom/nodes` | Core DOM node manipulation (appendChild, lastElementChild, etc.) |
| `dom/events` | Basic DOM event dispatching and listeners |
| `dom/collections` | HTMLCollections, NodeLists, and related interfaces |
| `domparsing` | InnerHTML, OuterHTML, and XML serialization |
| `domxpath` | XPath evaluation and results |
| `css/css-flexbox` | Flexbox layout engine tests |

## Major Missing Categories (High Priority)

The following areas are fundamental to a web browser but are currently entirely or mostly missing from the test suite:

### 1. HTML Specification (`html/`)
- **`html/dom`**: Elements, document structure, global attributes.
- **`html/semantics`**: Forms, tables, sections, and interactive elements.
- **`html/syntax`**: HTML parsing rules and edge cases.

### 2. Cascading Style Sheets (`css/`)
- **`css/css-values`**: Unit parsing (px, em, vh, etc.).
- **`css/css-color`**: Color parsing and conversion.
- **`css/css-display`**: Box model, block/inline layout.
- **`css/css-position`**: Sticky, fixed, absolute positioning.
- **`css/css-sizing`**: Intrinstic and extrinsic sizing.
- **`css/cssom`**: JavaScript API for interacting with styles.

### 3. Networking and Infrastructure
- **`url/`**: URL parsing and resolution (Standard URL spec).
- **`fetch/`**: Fetch API for network requests.
- **`xhr/`**: Legacy XMLHttpRequest support.
- **`mimesniff/`**: MIME type sniffing logic.
- **`encoding/`**: Character encoding support.

### 4. DOM Extensions and UI
- **`dom/ranges`**: Range API (selections and manual ranges).
- **`dom/traversal`**: NodeIterator and TreeWalker.
- **`dom/abort`**: AbortController and AbortSignal.
- **`uievents/`**: Standard UI events (mouse, keyboard, focus).
- **`selection/`**: Text selection API.

## Recommendations

1.  **Prioritize `url/`**: Correct URL parsing is critical for navigation and resource loading.
2.  **Add `html/dom`**: Ensure basic element behavior matches the spec.
3.  **Expand `css/`**: Add basic `css-values` and `css-color` to stabilize styling logic.
4.  **Implement `dom/ranges`**: Needed for many editor and selection-based features.
