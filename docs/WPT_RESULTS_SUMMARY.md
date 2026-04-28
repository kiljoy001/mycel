# Mycel Completeness Assessment Report

## WPT Results Overview
A partial run of the full WPT suite (~6,000 tests) shows a significant gap between Mycel and modern browser standards.

- **Total Tests Processed:** 5,850+
- **Primary Failure Mode:** `ReferenceError` (Missing Global APIs).
- **Core Stabilities Issues:** 
    - Multiple `PANIC` events in `golang.org/x/net/html` during `innerHTML` serialization.
    - Many tests hang or skip due to missing `testharness.js` infrastructure.

### Identified Missing/Stubbed APIs
- **Storage/State:** `LocalStorage`, `SessionStorage`, `IndexedDB` (partially missing globals like `IDBKeyRange`).
- **Networking:** `XMLHttpRequest` (broken/missing), `Fetch` (rudimentary/non-compliant), `ServiceWorker`.
- **Media/Graphics:** `Canvas`, `video`, `audio`, `reporting` APIs.
- **Utilities:** `URL`, `Blob`, `FileReader`, `ReportingObserver`, `PerformanceObserver`.

## Goja DOM Bridge Analysis
The `js/js.go` implementation follows a manual "bridge" pattern, which is currently the project's biggest bottleneck.

### Critical Implementation Gaps
1. **Event System:** 
    - Missing the **Capturing Phase**. Only Target and Bubbling phases are implemented.
    - Lack of robust `Event` object property set (`isTrusted`, `composedPath`, etc.).
2. **Node Mapping:** 
    - Manual prototype assignment is error-prone.
    - Prototype inheritance issues in `goja` forced the implementation to assign accessors like `outerHTML` directly on instances rather than the prototype, increasing memory overhead and breaking some spec-compliant inheritance checks.
3. **Live Collections:**
    - Uses `Proxy` objects for `HTMLCollection`. While clever, it adds significant overhead during DOM-heavy operations.
4. **Parsing Inconsistencies:**
    - The bridge often has to "force-fix" node types for `html`, `head`, and `body` due to inconsistencies between the Go HTML parser and WPT expectations.

## Reassessment of "Daily Driver" Status
For Mycel to become a "daily driver" for the modern web (Gmail, GitHub, Social Media):

1. **JavaScript Engine:** `goja` (ES5.1) is approaching its limit. Modern sites expect ES6+, requiring heavy transpilation (already partly done via `esbuild` integration, but runtime gaps remain).
2. **API Surface:** Thousands of missing properties/methods need implementation in `js/js.go`.
3. **Layout:** Layout stubs for Flexbox/Grid need full implementation to render modern UIs correctly.

**Verdict:** Mycel remains an excellent tool for minimalist/retro-web browsing on Plan 9, but requires a massive investment in Web API implementations (roughly 10-20% complete in terms of modern surface area) for general-purpose use.
