# Mycel vs Ladybird: Layout Engine Comparison

## 1. Architecture Overview

### Ladybird (C++)
```
DOM → StyleComputer → LayoutTree (TreeBuilder) → FormattingContexts (BFC/IFC/FFC/TFC) → PaintTree → StackingContextTree → Painting
```

### Mycel (Go)
```
DOM → Flexify + createFlexNode → Yoga (flex library) → duit.Place → Element.Draw
```

**Key difference:** Ladybird has a dedicated LayoutTree that sits between the DOM and formatting. Layout nodes are NOT DOM nodes — they're box tree nodes with computed styles. Anonymous block boxes are created here (wrapping inline runs). Mycel skips this layer entirely and maps DOM nodes directly to Yoga flex nodes.

## 2. Formatting Context Detection

### Ladybird — TreeBuilder
The TreeBuilder walks the DOM, evaluates `display` property, and generates layout nodes:
- `display:none` → no layout node at all
- `display:block` → creates BlockContainer
- `display:inline` → creates InlineNode (inside an anonymous block wrapper if needed)
- `display:flex` → creates FlexContainer
- Mixed inline/block children → wraps inline runs in **anonymous BlockContainer** (this is CSS spec required behavior)

Then formatting contexts are created per layout type:
- **BFC** (BlockFormattingContext): stacks children vertically, collapses margins, handles floats
- **IFC** (InlineFormattingContext): generates line boxes with text wrapping, alignment, and float avoidance
- **FFC** (FlexFormattingContext): delegates to Yoga (same as Mycel!)
- **TFC** (TableFormattingContext): implements CSS table layout

### Mycel — classifyChildren + createFlexNode
Mycel's `classifyChildren()` detects `ctxAllBlock`, `ctxAllInline`, `ctxMixed` and then:
- `ctxAllInline` → row + wrap (simplified IFC)
- `ctxMixed` → column (BFC) + anonymous row containers for inline runs
- `ctxAllBlock` → column (BFC)

**What Mycel does right:** The anonymous row container wrapping for mixed contexts is exactly what Ladybird does.

**What Mycel does wrong:**
1. **No float support.** Ladybird's BFC tracks floating boxes and adjusts line widths. Mycel just ignores `float`.
2. **No margin collapsing.** Ladybird's BFC collapses adjacent block-axis margins. Mycel applies margins raw through Yoga.
3. **IFC is Yoga row+wrap, not line boxes.** Ladybird generates actual line boxes with proper text alignment, float avoidance, and vertical alignment. Mycel just wraps to a new Yoga row.
4. **`display:inline-block` vs `display:inline` treated identically.** Ladybird handles inline-block sizing differently.

## 3. Layout Pipeline Comparison

### Step: Style Computation
| Feature | Ladybird | Mycel |
|---------|----------|-------|
| Cascade | Full cascading with specificity, origins, `!important` | Property merging via `MergeNodeMaps` |
| Variables (custom properties) | Resolved during cascade | Not supported |
| `font-family` | CSS font selection with system fallback chain | `webFontToLocal` mapping file in `fonts_unix.go` |
| Computed → Used values | `StyleProperties` object | `style.Map` directly on DOM node |

### Step: Layout Tree Building
| Feature | Ladybird | Mycel |
|---------|----------|-------|
| Separate box tree | Yes (Layout::Node) | No (DOM nodes ARE layout nodes) |
| Anonymous boxes | Wraps inline runs in anonymous block | Anonymous row containers in Yoga tree |
| `display:none` | Skips layout node entirely | Checked but still can appear in tree |
| Pseudo-elements | ::before/::after get layout nodes | Not supported |

### Step: Block Formatting Context (BFC)
| Feature | Ladybird | Mycel |
|---------|----------|-------|
| Column layout | BlockContainer + BFC | Yoga column direction |
| Margin collapsing | Yes (CSS2 spec algorithm) | No (raw Yoga margins) |
| Floats | Yes (float line tracking, clearance) | Not implemented |
| Auto-height | Computed from content + floats | Yoga natural height |
| `overflow` | Creates new BFC, scroll/clip | Yoga overflow mapping |

### Step: Inline Formatting Context (IFC)
| Feature | Ladybird | Mycel |
|---------|----------|-------|
| Line boxes | True line box generation with breaking | Yoga row+wrap |
| Text alignment per line | Yes | Text-align → justify-content mapping |
| Float avoidance | Line boxes avoid floats | Not implemented |
| `vertical-align` | Sub/super/top/bottom/baseline | Not mapped to Yoga |
| `line-height` | Sets minimum line box height | Not implemented (falls back to font height) |
| Letter/word spacing | Yes | Not implemented |
| Inline-block sizing | Respects intrinsic size + margin | Goes through same flex path as block |

### Step: Flex Formatting Context (FFC)
| Feature | Ladybird | Mycel |
|---------|----------|-------|
| Engine | Delegates to Yoga | Uses Yoga directly |
| `flex-basis` | Full CSS parsing | Basic px/% |
| `flex` shorthand | Full expansion | Via `ExpandShorthand` in stylesheets.go |
| `order` | Reorders flex items | Applied via z-index sort in flexToUI (WRONG — should be reordering, not z-index) |
| `gap` | CSS gap property | Margin simulation |

## 4. Paint Tree

### Ladybird
After layout, creates a Paintable tree:
- Each paint node has finalized metrics
- Stacking contexts computed for z-order
- Painting phases: back-to-front, backgrounds/borders → floats → foreground → outlines

### Mycel
No separate paint tree. Uses duit widgets directly:
- `duit.Place` with Yoga-computed positions
- `Element.Draw` for visual rendering (backgrounds, borders, shadows)
- Z-index sorting in flexToUI Places (sort by z-index before placing)

**What Mycel misses:**
- No stacking context tree — all z-index is flat sorting at the container level
- No paint phases — backgrounds, borders, and text are drawn in widget tree order
- Hit testing is done by duit widget bounds, not by paint tree traversal

## 5. Specific Gaps Causing "Stuff All Over The Place"

### Critical:

1. **No margin collapsing**
   - Two `<div>` elements each with `margin: 20px` should have 20px between them (collapsed). Mycel puts 40px (both margins added by Yoga).
   - *Fix:* Need to detect BFC margin collapsing before setting edge margins in Yoga.

2. **`order` property sorted into z-index**
   - In `flexToUI` (flex_integration.go:145), `order` isn't used — instead `z-index` sorts the **rendering order** of children. This scrambles element positions because sorting changes the duit Kids array order, but Yoga already computed positions based on the original order.
   - *Fix:* `order` should reorder the flex children BEFORE Yoga layout, not after. z-index should only affect paint order, not layout position.

3. **No `box-sizing: border-box`**
   - Yoga defaults to content-box. If a page sets `width: 100px; padding: 10px; border: 5px`, Mycel renders content at 100px + 20px padding + 10px border = 130px total. CSS expects 100px total. Every site using `box-sizing: border-box` (which is most of them via `*, *::before, *::after { box-sizing: border-box }` in modern CSS resets) gets wrong widths.
   - *Fix:* Adjust width/height in `applyStyles` when `box-sizing: border-box`.

4. **Anonymous inline containers stretched to parent width**
   - In the mixed context path, anonymous row containers get `align-items: stretch` (Yoga default), so their content fills the full container width even when it should be packed to content width.
   - *Fix:* Set `align-items: flex-start` on anonymous containers.

### High Priority:

5. **No `width/height: auto` resolution for replaced elements**
   - `<img>` without explicit dimensions gets Yoga's default (0x0) unless it has a measure function. Images show as zero-width unless the page sets dimensions.

6. **`position: absolute` baseline problem**
   - Yoga's `PositionTypeAbsolute` is correct but the parent collapses to zero height. Ladybird handles this because the BFC tracks absolute children separately and the parent still reports its non-absolute content height.

### Medium:

7. **No `vertical-align` in IFC**
   - Inline elements with different font sizes (e.g., `<sup>`, `<sub>`) won't align baseline-correctly. Ladybird's IFC handles this per CSS.

8. **`white-space: pre` text overflow**
   - Pre-formatted text doesn't wrap, but the flex container may try to shrink it. Need `overflow: visible` (or scroll) handling.

## 6. Quick Wins vs Architecture Changes

| Fix | Impact | Effort |
|-----|--------|--------|
| 1. Order property fix (stop sorting by z-index in flexToUI) | High — fixes scrambled element order | Low (~10 lines) |
| 2. box-sizing: border-box adjustment | High — fixes width on most modern sites | Low (one function in applyStyles) |
| 3. Anonymous container stretch fix | Medium — fixes over-wide inline content | Low (one line) |
| 4. Margin collapsing | Medium — fixes vertical spacing on block pages | Medium (~50 lines) |
| 5. Image measure function | Medium — fixes invisible images | Low (~20 lines) |
| 6. Separate paint tree | Low priority — nice to have | Very high |
| 7. Float support | Low priority — few sites use floats | High |
