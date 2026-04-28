# Mycel WPT Full Test Report
**Date:** 2026-02-07
**Total Tests Processed:** ~68,500
**Total Passing:** 2,028 (2.9%)
**Total Failing:** 66,465 (97.1%)

## 1. Executive Summary
The full WPT run reveals significant compliance gaps in the Mycel DOM and JS bridge. While basic node tree structures and parentage checks are relatively stable, modern DOM methods, CSS inheritance via JS, and high-level Web APIs are largely unimplemented or incorrectly bridged.

## 2. Results Breakdown by Category

| Category | Status | Highlights |
| :--- | :--- | :--- |
| **DOM Core** | 🟡 Partial | `appendChild`, `parentElement` pass. `compareDocumentPosition` and `contains` frequently fail. |
| **HTML DOM** | 🔴 Low | `HTMLElement` properties often fail due to missing accessors or Proxy trap errors. |
| **CSS Values/OM** | 🔴 Low | Unit rounding and complex `calc()` expressions are not fully supported. |
| **Events** | 🔴 Low | Basic dispatching works, but complex capturing/bubbling and standard properties are missing. |
| **Collections** | 🟠 Implementation Issues | `HTMLCollection` and `NodeList` implementations suffer from performance and proxy-related bugs. |
| **URL** | 🔴 Incomplete | Standard URL parsing behavior often deviates from WPT expectations. |

## 3. Top Failure Modes

### A. Missing DOM Methods (High Frequency)
- `compareDocumentPosition`: ~1,400+ failures.
- `contains`: ~400+ failures.
- `parentNode` (unexpected undefined): ~1,100+ failures.

### B. JavaScript Bridge & Proxy Issues
A recurrent error is `'set' on proxy: trap returned falsish for property '...'`. This indicates that Mycel's internal `style` proxy is rejecting updates for certain CSS properties, preventing script-driven style changes. This affects:
- `transform`, `opacity`, `width`, `margin-left`, `border-width`, etc.

### C. Missing Global APIs (ReferenceErrors)
Many tests abort early because expected global objects are missing:
- `performance`
- `CSS`
- `XMLHttpRequest`
- `EventSource`
- `XPathEvaluator`

### D. Harness Limitations
The WPT runner uses a "Light Harness" that lacks several standard `testharness.js` functions, leading to false negatives:
- `assert_approx_equals`
- `assert_implements_optional`
- `assert_greater_than_equal`

## 4. Stability Analysis
- **Panics:** 62 panics recorded. Most occur in the Go HTML parser or during serialization of complex/circular node trees.
- **Hangs:** Successfully mitigated by test timeouts, but several `TestWptAll` entries were skipped due to extreme execution time.

## 5. Path to Compliance
1. **Implement Missing Core DOM Methods:** Prioritize `compareDocumentPosition` and `contains` as they are foundational for many JS libraries.
2. **Fix Style Proxy Traps:** Debug the `js/js.go` style proxy to ensure it correctly handles all CSS properties defined in `style/style.go`.
3. **Expand Global API Surface:** Stub essential globals like `performance` and `XMLHttpRequest` to allow more tests to proceed to their actual logic.
4. **Improve Test Harness:** Integrate the full `testharness.js` or implement the missing `assert_*` functions in the light harness.
