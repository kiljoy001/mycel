# MYCEL FORK COMPARISON: Original (psilva261) vs Fork (kiljoy001/scott)

## Repository Information
- Original: https://github.com/psilva261/mycel
- Fork: https://github.com/kiljoy001/mycel
- Branch: js-engine (16 commits ahead of master)

## Size Comparison
- Original: 46 Go files, ~213 lines in js/js.go
- Fork: 172+ Go files (125+ new files added)
- Changes: 191 files changed, 296,247 insertions(+), 920 deletions(-)
- New test files: 21 additional test files

## Original Mycel Features (master branch)
Supported features:

- rudimentary HTML5 and CSS support, large parts like float/flex layout are just stub implementations
- Server-side rendered websites
- Images (pre-loaded all at once though)
- TLS

### Original JavaScript Architecture:
- External process-based: Used "sparklefs" executable
- Communication: File I/O through /mnt/sparkle
- Limited DOM: Only computed initially and on click events
- Capability: Basic jQuery UI widgets (e.g., tab view)
- Lines of code: ~213 lines in js/js.go


## Fork Additions (js-engine branch)

### 1. Complete JavaScript/DOM Rewrite (8,381 lines across 5 core files)
**New Architecture:**
- In-process execution: Embedded Goja runtime (no external process)
- Full DOM implementation: Complete W3C compliance
- Real-time updates: Not just initial load and clicks

**New JS Files:**
- js/js.go (expanded to 236+ lines with microtask queue)
- js/element.go (3,360 lines) - Complete Element API
- js/node.go (1,918 lines) - Full Node/DOM manipulation
- js/document.go (1,105 lines) - Document interface
- js/events.go (663 lines) - Event system with propagation
- js/collections.go (472 lines) - HTMLCollection, NodeList
- js/traversal.go (464 lines) - TreeWalker, NodeIterator
- js/bridge.go (326 lines) - Goja bridge layer
- js/util.go (288 lines) - DOM utilities
- js/scripts.go (133 lines) - Script execution
- js/style.go (116 lines) - CSSOM
- js/dom_parsing.go (102 lines) - DOMParser, XMLSerializer
- js/prototypes.go (77 lines) - Prototype chain
- js/xpath.go - XPath queries

**Capabilities Added:**
✅ Prototype-based DOM (matches browser behavior)
✅ UTF-16 compliant string handling
✅ innerHTML/outerHTML serialization
✅ Event propagation (capture/bubble phases)
✅ DOM Traversal API (TreeWalker, NodeIterator)
✅ XMLSerializer and DOMParser
✅ Microtask scheduling
✅ Script execution ordering (defer, async)
✅ HTMLCollection live collections
✅ CSS selector queries (querySelector*)
✅ XPath support
✅ CSSOM (CSSStyleDeclaration)

### 2. CSS Grid Layout (567 lines)
**New Files:**
- browser/grid.go - Full CSS Grid implementation
- browser/grid_container_test.go (313 lines)
- browser/grid_layout_test.go (417 lines)
- browser/grid_integration.go (221 lines)
- style/grid_parse.go - Grid property parsing
- style/grid_parse_test.go
- style/grid_test.go

**Features:**
- Grid container/item properties
- grid-template-areas, grid-template-columns/rows
- Grid auto-placement algorithm
- Gap support (row-gap, column-gap)
- align-items, justify-items, place-items

### 3. Flexbox Layout (235 lines)
**New Files:**
- browser/flex.go - Complete flexbox implementation
- browser/flex_integration.go (166 lines)
- browser/flex_render_test.go (127 lines)

**Features:**
- flex-direction, flex-wrap
- justify-content, align-items, align-content
- flex-grow, flex-shrink, flex-basis
- Cross-axis and main-axis alignment

### 4. WebDriver/Control API (388 lines)
**New File:** browser/control.go

**HTTP Endpoints:**
- /url - Navigate/get current URL
- /title - Get page title
- /find - Find elements (CSS/XPath)
- /click - Click elements
- /keys - Send keys to elements
- /back, /forward, /refresh - Navigation
- /screenshot - Capture (stub)
- /source - Get page HTML
- /eval - Execute JavaScript
- /eval_async - Async JavaScript with callbacks

**Use Cases:**
- Headless browser automation
- Selenium/WebDriver integration
- Testing frameworks
- Remote browser control

### 5. Headless Mode
**New File:** browser/headless_test.go (62 lines)

- Run without GUI (browser.Headless flag)
- Programmatic control
- CI/CD integration

### 6. Extensive Testing Infrastructure
**New Test Files (21 total):**

**Layout Tests:**
- layout_blackbox_test.go (101 lines)
- layout_compliance_test.go (159 lines)
- layout_correctness_test.go (244 lines)
- layout_property_test.go (268 lines)
- browser/testdata/layout/*.json - Test fixtures

**JS/DOM Tests:**
- js/wpt_runner_test.go - Web Platform Tests runner
- js/dom_parsing_more_test.go (222 lines)
- js/traversal_integration_test.go (86 lines)
- js/js_compat_test.go (163 lines)
- js/js_property_test.go (75 lines)
- js/transpiler_property_test.go (99 lines)
- js/debug_test.go (27 lines)
- js/repro_test.go (77 lines)

**Property-Based Tests:**
- Multiple test files using property-based testing
- WPT (Web Platform Tests) integration

### 7. Enhanced 9p Filesystem
**Modified:** browser/fs/fs.go, fs_plan9.go

- Improved DOM tree export
- Better query interface
- Enhanced XHR proxy

### 8. Other Enhancements
- nodes/nodes_xml.go - XML handling
- style/percent_resolution_test.go
- mycel_test.go - Integration tests
- cmd/webdriver/ - WebDriver server (separate binary)
- GEMINI.md - AI context documentation

## Commits Summary (16 total)
1. CSS Grid layout support
2. DOMParser XML behavior fixes
3. Full DOM Traversal API (TreeWalker, NodeIterator)
4. Modularize bridge + missing DOM APIs for WPT
5. XML attribute escaping
6. WPT harness improvements
7. XMLSerializer namespace handling
8. XML document handling
9. DOM parsing fixes (createContextualFragment, CSSStyleSheet)
10. Phase 13: Hierarchy validation, Node.remove
11. Comprehensive Event model
12. HTMLCollection, NodeList, argument handling
13. Prototype-based DOM, UTF-16, innerHTML
14. DOM compliance fixes + WPT runner
15. Full CSS property mapping for Flexbox
16. Headless testing + Flexbox integration

## Key Architectural Changes

### JavaScript Execution
**Before:** External sparklefs process, file I/O communication
**After:** In-process Goja runtime with full DOM API

### Layout Engine
**Before:** Stub implementations for flex/grid
**After:** Complete flex and grid layout algorithms

### Testing
**Before:** Basic unit tests
**After:** WPT compliance suite, property-based tests, 21 new test files

### Browser Control
**Before:** GUI only
**After:** Headless mode + WebDriver API for automation

### Standards Compliance
**Before:** Basic HTML rendering
**After:** W3C DOM Level 4, CSSOM, DOM Traversal API

## Lines of Code Impact
- JS/DOM: ~213 lines → ~8,381 lines (39x increase)
- Layout: Stub code → 1,190+ lines of flex/grid
- Testing: Basic → 21 comprehensive test files
- Control: None → 388 lines WebDriver API

## Conclusion
This fork represents a **massive rewrite** focused on:
1. **Standards compliance** - WPT passing, W3C specs
2. **Modern layout** - Complete flex/grid implementations
3. **Automation** - Headless + WebDriver for testing
4. **Architecture** - In-process JS, modular design
5. **Testing rigor** - Property-based, integration, WPT

The original was a minimal browser for Plan 9. The fork is a 
**production-capable, standards-compliant browser engine** suitable for:
- Automated testing (Selenium/WebDriver)
- Server-side rendering
- Scraping with JS support
- Plan 9 desktop browsing with modern web support

## 9p Integration Comparison

### Original (master branch)
**9p Server Capabilities:**
- Exports browser state to /mnt/mycel/
- Files: url, html, css/, js/, query
- Basic DOM tree structure at /0/
- Simple query interface
- XHR proxy for AJAX

**Architecture:**
- JS via external sparklefs (separate 9p service)
- Browser mounts sparklefs at /mnt/sparkle
- File-based IPC for JS execution

### Fork (js-engine branch)
**9p Server Enhanced:**
- Same export structure maintained
- Better DOM tree navigation
- Improved query response format
- Enhanced XHR with CORS handling
- More reliable node hierarchy

**Architecture Change:**
- ❌ Removed dependency on sparklefs
- ✅ In-process Goja runtime instead
- Still exports 9p filesystem
- No longer needs to mount external JS service

### Impact on 9p Client Integration
**What This Means:**

1. **Simplified Deployment**
   - Original: Required both mycel + sparklefs running
   - Fork: Single binary, self-contained

2. **9p as Interface** (not dependency)
   - Original: Used 9p for JS execution (client of sparklefs)
   - Fork: Only serves 9p (server role), doesn't consume it
   
3. **Potential for 9p Client**
   With a 9p client library, the fork could:
   - Re-introduce modular JS engines via 9p
   - Offload rendering to 9p services
   - Consume web resources from 9p namespaces
   - Use 9p-based caching/filtering
   - Distributed browser architecture

4. **Current State**
   - Has 9p **server** ✅ (exports browser state)
   - Lacks 9p **client** ❌ (can't mount/consume)
   - Could be added without breaking existing functionality

## Recommendation for 9p Client Integration

Given this fork's architecture, adding a 9p client would enable:

**High Priority:**
1. **Pluggable JS Engines** - Mount different engines via 9p
2. **Resource Caching** - Use 9p-based HTTP cache
3. **Content Filters** - Ad blocking, reader mode via 9p services

**Medium Priority:**
4. **Remote Resources** - Fetch from 9p-mounted filesystems
5. **Distributed Rendering** - Offload layout to 9p workers

**Low Priority (nice to have):**
6. **Browser-as-a-Service** - Export capabilities via 9p
7. **Plugin System** - Extensions mount into namespace

The fork's in-process architecture doesn't preclude 9p client use—
it actually makes it more flexible since JS isn't hard-wired to
sparklefs anymore. You could have both in-process AND 9p-based
components working together.
