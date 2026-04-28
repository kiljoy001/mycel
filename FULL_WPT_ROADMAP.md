# Roadmap to Full WPT Compliance (60,470 tests)

## Current State
- **Implemented**: ~1,150-2,000 tests passing (~3%)
- **Remaining**: ~58,000-59,000 tests (~97%)

## Goal: 100% WPT Compliance

This means implementing **everything** modern browsers support. You're building a full browser engine.

## What Full Compliance Requires

### Phase 1: Complete Core DOM/HTML/CSS (Current Focus)
**Timeline**: 6-12 months | **Tests**: ~8,000

#### Already Strong (70-85% done):
- ✅ dom/nodes - Polish to 95%+
- ✅ dom/events - Edge cases + all event types
- ✅ dom/collections - Strict mode fixes
- ✅ domparsing - Error handling

#### Needs Major Work (20-60% done):
- ⚠️ **html/semantics** (~1,500 tests)
  - Forms: validation, submission, form controls
  - Tables: complex layouts, accessibility
  - Links: navigation, anchors
  - Media: <audio>, <video>, <picture>
  - Interactive elements: <details>, <dialog>
  
- ⚠️ **CSS** (~3,000 tests)
  - Complete all CSS properties (500+ properties)
  - Grid layout (you have code, needs testing)
  - Transforms, transitions, animations
  - CSS Variables (custom properties)
  - Media queries (comprehensive)
  - Pseudo-elements, pseudo-classes
  - CSS cascade/specificity edge cases
  - CSS containment, scroll-snap

- ⚠️ **CSSOM** (~800 tests)
  - CSSStyleSheet, CSSRule APIs
  - getComputedStyle completeness
  - CSS typed OM
  - CSS font loading

- ⚠️ **html/dom** (~1,200 tests)
  - All HTML element interfaces
  - IDL attributes for every element
  - Document lifecycle
  - iframe, embed, object

#### Not Started (0% done):
- ❌ **html/canvas** (~2,000 tests)
  - Canvas 2D context
  - Path2D, ImageData, ImageBitmap
  - OffscreenCanvas
  - Canvas text rendering

- ❌ **SVG** (~3,000 tests)
  - SVG DOM
  - SVG rendering
  - SVG animations
  - SVG filters, gradients, patterns

### Phase 2: Rendering & Graphics
**Timeline**: 12-18 months | **Tests**: ~10,000

- ❌ **WebGL** (~2,000 tests)
  - WebGL 1.0 full conformance
  - WebGL 2.0
  - WebGL extensions
  - GLSL shader support

- ❌ **Canvas 2D** (see above)

- ❌ **SVG** (see above)

- ❌ **CSS Animations/Transitions** (~1,500 tests)
  - @keyframes
  - transition events
  - Animation API
  - Web Animations API

- ❌ **Intersection Observer** (~300 tests)
- ❌ **Resize Observer** (~200 tests)
- ❌ **Mutation Observer** (~400 tests) - You have partial implementation

- ❌ **Paint/Compositor APIs** (~600 tests)
  - Compositing and blending
  - CSS masking, clipping
  - Filter effects

### Phase 3: JavaScript & APIs
**Timeline**: 12-18 months | **Tests**: ~15,000

- ❌ **Web Workers** (~1,500 tests)
  - Dedicated Workers
  - Shared Workers
  - Worker lifecycle, messaging
  - importScripts

- ❌ **Service Workers** (~1,000 tests)
  - Registration, activation
  - Fetch interception
  - Cache API
  - Background sync

- ❌ **WebAssembly** (~800 tests)
  - WASM loading, compilation
  - WASM/JS interop
  - WASM memory, tables
  - WASM streaming

- ❌ **IndexedDB** (~1,200 tests)
  - Full transactional database
  - Indexes, cursors
  - Versioning

- ❌ **Web Storage** (~200 tests)
  - localStorage (you have basic)
  - sessionStorage (you have basic)
  - Storage events
  - Quota management

- ❌ **File APIs** (~800 tests)
  - File, FileReader, Blob
  - FileList, DataTransfer
  - Drag and drop

- ❌ **Clipboard API** (~300 tests)
- ❌ **Notifications** (~200 tests)
- ❌ **Permissions** (~150 tests)

- ❌ **ECMAScript Modules** (~600 tests)
  - import/export syntax
  - Dynamic import()
  - import.meta
  - Module loading

### Phase 4: Media & Real-time
**Timeline**: 12-18 months | **Tests**: ~8,000

- ❌ **HTML Media Elements** (~2,000 tests)
  - <audio>, <video> full API
  - Media Source Extensions (MSE)
  - Encrypted Media Extensions (EME)
  - Media controls
  - Track elements, TextTrack

- ❌ **Web Audio** (~2,500 tests)
  - AudioContext, audio nodes
  - Audio processing graph
  - AudioWorklet
  - Spatial audio

- ❌ **WebRTC** (~1,500 tests)
  - RTCPeerConnection
  - MediaStream
  - getUserMedia
  - Data channels
  - STUN/TURN

- ❌ **WebCodecs** (~800 tests)
  - VideoEncoder, VideoDecoder
  - AudioEncoder, AudioDecoder
  - VideoFrame, EncodedVideoChunk

- ❌ **WebSockets** (~400 tests)
  - WebSocket protocol
  - Binary/text frames
  - Close handshake

- ❌ **WebTransport** (~200 tests)
- ❌ **Streams** (~600 tests)
  - ReadableStream, WritableStream
  - TransformStream
  - Byte streams

### Phase 5: Network & Security
**Timeline**: 6-12 months | **Tests**: ~5,000

- ⚠️ **Fetch API** (~1,500 tests) - 15% done
  - Full Request/Response
  - Headers, FormData
  - CORS (complete)
  - Streaming bodies
  - Service Worker integration

- ⚠️ **XMLHttpRequest** (~800 tests) - 25% done
  - Synchronous XHR
  - Upload events
  - responseType variants
  - CORS preflight

- ❌ **Content Security Policy** (~600 tests)
- ❌ **Mixed Content** (~200 tests)
- ❌ **Referrer Policy** (~150 tests)
- ❌ **CORS** (~400 tests) - beyond basic
- ❌ **Cookies** (~500 tests)
  - SameSite, Secure, HttpOnly
  - Cookie parsing, serialization

- ❌ **Encoding** (~300 tests)
  - TextEncoder, TextDecoder
  - All character encodings

- ❌ **URL Pattern** (~200 tests)
- ❌ **Compression** (~150 tests)
  - CompressionStream, DecompressionStream

### Phase 6: Device & Sensors
**Timeline**: 6-12 months | **Tests**: ~3,000

- ❌ **Geolocation** (~200 tests)
- ❌ **Device Orientation** (~300 tests)
- ❌ **Generic Sensors** (~400 tests)
  - Accelerometer, Gyroscope
  - Magnetometer, LinearAcceleration

- ❌ **Web Bluetooth** (~400 tests)
- ❌ **Web USB** (~300 tests)
- ❌ **Web NFC** (~150 tests)
- ❌ **Web Serial** (~200 tests)
- ❌ **Web HID** (~200 tests)

- ❌ **Gamepad** (~200 tests)
- ❌ **Vibration** (~100 tests)
- ❌ **Battery Status** (~100 tests)

- ❌ **Screen Orientation** (~150 tests)
- ❌ **Screen Wake Lock** (~100 tests)

### Phase 7: Web Platform Features
**Timeline**: 12-18 months | **Tests**: ~8,000

- ❌ **Web Components** (~1,200 tests)
  - Custom Elements
  - Shadow DOM (you have stubs)
  - HTML Templates
  - Slots

- ❌ **Payment Request** (~800 tests)
- ❌ **Web Authentication** (~600 tests)
- ❌ **Credential Management** (~400 tests)

- ❌ **Pointer Events** (~800 tests)
- ❌ **Touch Events** (~400 tests)
- ❌ **Input Events** (~500 tests)

- ❌ **Fullscreen API** (~300 tests)
- ❌ **Picture-in-Picture** (~200 tests)
- ❌ **Screen Capture** (~300 tests)

- ❌ **Web Share** (~150 tests)
- ❌ **Web App Manifest** (~400 tests)
- ❌ **Background Fetch** (~200 tests)
- ❌ **Background Sync** (~150 tests)

- ❌ **Idle Detection** (~100 tests)
- ❌ **Page Visibility** (~150 tests)
- ❌ **Navigation Timing** (~300 tests)
- ❌ **Performance APIs** (~800 tests)
  - PerformanceObserver
  - Resource Timing
  - User Timing

### Phase 8: Advanced & Experimental
**Timeline**: 6-12 months | **Tests**: ~3,000

- ❌ **WebGPU** (~500 tests)
- ❌ **WebXR** (~400 tests)
- ❌ **WebMIDI** (~200 tests)
- ❌ **WebCodecs** (see Phase 4)

- ❌ **Portals** (~100 tests)
- ❌ **Fenced Frames** (~150 tests)
- ❌ **Shared Storage** (~100 tests)

- ❌ **Attribution Reporting** (~200 tests)
- ❌ **Topics API** (~100 tests)
- ❌ **FLEDGE/Protected Audience** (~150 tests)

- ❌ **Compute Pressure** (~100 tests)
- ❌ **Eyedropper** (~50 tests)
- ❌ **File System Access** (~400 tests)
- ❌ **Local Font Access** (~150 tests)

- ❌ **Web Locks** (~150 tests)
- ❌ **Scheduler** (~200 tests)
- ❌ **WebOTP** (~100 tests)

## Total Timeline for Full Compliance

### Conservative Estimate (Realistic)
**Team Size**: 1 engineer full-time

| Phase | Duration | Cumulative |
|-------|----------|------------|
| Phase 1: Core (complete) | 12 months | 12 months |
| Phase 2: Rendering | 18 months | 30 months |
| Phase 3: JS/APIs | 18 months | 48 months |
| Phase 4: Media/RT | 18 months | 66 months |
| Phase 5: Network | 12 months | 78 months |
| Phase 6: Devices | 12 months | 90 months |
| Phase 7: Platform | 18 months | 108 months |
| Phase 8: Advanced | 12 months | 120 months |

**Total: 120 months = 10 years (single developer)**

### With a Team
**Team Size**: 5 engineers full-time

- **Parallel work**: 2-3 years for basic compliance (Phases 1-5)
- **Full compliance**: 4-5 years

**Team Size**: 10+ engineers (Chrome/Firefox scale)

- **Basic compliance**: 1-2 years
- **Full compliance**: 2-3 years
- **Ongoing**: Continuous updates as specs evolve

## What You're Really Signing Up For

### Code Volume Estimate
Based on other browser engines:

- **Chromium**: ~35 million lines of code
- **Firefox**: ~21 million lines of code  
- **WebKit**: ~10 million lines of code

Your current Mycel: ~50,000 lines of Go

**For full WPT compliance, estimate**:
- Core engine: 500,000-1,000,000 lines
- Platform APIs: 2,000,000-3,000,000 lines
- Total: **2.5-4 million lines of code**

### Infrastructure Required

1. **Rendering Pipeline**
   - Complete layout engine
   - Paint/compositing layers
   - GPU acceleration
   - Font rendering, shaping, subsetting

2. **JavaScript Engine**
   - You're using Goja (good start)
   - Need WebAssembly support
   - Need Workers (separate runtimes)
   - Performance optimization (JIT?)

3. **Networking Stack**
   - HTTP/2, HTTP/3 (QUIC)
   - WebSockets, WebRTC
   - Full CORS, CSP, cookie handling
   - Certificate validation
   - Proxy support

4. **Media Pipeline**
   - Video/audio decoders (ffmpeg?)
   - WebRTC stack
   - Media Source Extensions
   - DRM (Encrypted Media)

5. **Graphics Stack**
   - WebGL (OpenGL ES bindings)
   - WebGPU (Vulkan/Metal/D3D)
   - Canvas 2D (Cairo/Skia)
   - SVG renderer

6. **Platform Integration**
   - Bluetooth, USB, Serial stacks
   - Sensor APIs (system integration)
   - Filesystem APIs
   - Permissions system

## Recommended Approach

### Option A: Build Incrementally (Your Path)
Continue adding APIs one category at a time:

**Year 1-2**: Complete Phases 1-2 (Core + Rendering)
**Year 3-4**: Add Phase 3 (JS/APIs)
**Year 5+**: Media, Network, Devices

**Pros**:
- Learn as you go
- Can prioritize based on need
- Manageable scope

**Cons**:
- 10+ year timeline
- Always playing catch-up with evolving specs
- Hard to compete with major browsers

### Option B: Fork an Existing Engine
Consider forking/embedding:

1. **Chromium Embedded Framework (CEF)**
   - Full Chrome engine
   - C++ API
   - Plan 9 port would be massive effort

2. **WebKit**
   - Smaller than Chromium
   - Used by Safari
   - Still ~10M LOC

3. **Servo** (Rust)
   - Modern, parallel architecture
   - Still incomplete
   - Easier to understand than Chromium

4. **Flow** (Ladybird project)
   - New browser being built from scratch
   - Modern C++
   - Active development

**Pros**:
- Start with WPT compliance
- Focus on Plan 9 integration
- Leverage existing work

**Cons**:
- Huge dependencies
- Platform integration complexity
- Lose "pure Go" benefit

### Option C: Hybrid Approach
Keep Mycel for what it does well, but embed WebView for full compliance:

- Mycel handles UI, Plan 9 integration
- Embed WebView/WebKit for rendering
- Expose through 9p filesystem

**Pros**:
- Best of both worlds
- Faster to full compliance
- Smaller codebase

**Cons**:
- Not "pure" implementation
- Platform dependencies

## My Recommendation

Given your goal of **full WPT compliance**:

### Phase 1 (Current): Prove the Architecture
- ✅ Complete your current Phase 1 (Core DOM/CSS)
- ✅ Get to 80%+ in your 10 priority areas
- ✅ Prove the Go + Goja architecture works

### Phase 2 (6-12 months): Add Critical Missing Pieces
- Implement Canvas 2D (essential for modern web)
- Implement SVG basics
- Implement Web Workers
- Complete Fetch/XHR

### Phase 3 (12 months): Decision Point
At this point, you'll have ~20-30% WPT compliance.

**Ask yourself**:
1. Is the Go architecture scaling?
2. Can Goja handle Workers, WASM?
3. How's rendering performance?
4. Can you attract contributors?

**Then decide**:
- **Continue pure Go**: 10-year journey, but you own it all
- **Embed existing engine**: 2-3 years to full compliance
- **Hybrid approach**: Balance purity with practicality

## The Hard Truth

**Full WPT compliance is a ~10-year solo journey** or a **3-5 year team effort**.

The specs evolve faster than you can implement. Chrome/Firefox have hundreds of engineers and still struggle to keep up.

**But**:
- You've already built something impressive
- The foundation is solid
- If you stay focused, Mycel could be a real alternative for Plan 9 users

**Question**: What's your true goal?
- **Full modern browser**: Embed an engine
- **Best Plan 9 browser**: Continue your path (80% compliance in core areas)
- **Research/learning**: Pure Go is perfect
- **Production use**: Need to evaluate tradeoffs

Your current trajectory gets you to ~30% WPT compliance in 2-3 years if you stay focused. That's enough for most non-multimedia websites and would make Mycel the most capable Plan 9 browser by far.

