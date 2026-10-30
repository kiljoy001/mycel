package browser

import (
	"image"
	"math"
	"strconv"
	"strings"

	"github.com/kjk/flex"
	"github.com/mjl-/duit"
	"github.com/psilva261/mycel/js"
	"github.com/psilva261/mycel/layout"
	"github.com/psilva261/mycel/nodes"
	"github.com/psilva261/mycel/style"
	"golang.org/x/net/html"
)

type SimpleRect struct {
	r image.Rectangle
}

func (s SimpleRect) Rect() image.Rectangle {
	return s.r
}

var (
	lastBoxTree *layout.Box
	lastBoxRoot *nodes.Node
)

func init() {
	js.TextHitHook = func(root *nodes.Node, x, y float64) (*nodes.Node, int, bool) {
		if lastBoxTree == nil || lastBoxRoot != root {
			return nil, 0, false
		}
		return layout.CaretHit(lastBoxTree, x, y)
	}
	js.LayoutHook = func(root *nodes.Node) {
		lastBoxTree = nil
		lastBoxRoot = nil
		// The box-tree engine handles pure block/inline documents with real
		// margin collapsing and line boxes. Flex/grid/table content still goes
		// through the Yoga-backed engine until those formatting contexts are
		// migrated.
		if layout.CanLayout(root) {
			var measurer layout.Measurer = layout.DefaultMeasurer{}
			if headlessMode {
				measurer = layout.HarnessMeasurer{}
			}
			if res := layout.LayoutDocumentWith(root, image.Pt(style.WindowWidth, style.WindowHeight), measurer); res != nil {
				lastBoxTree = res.Root
				lastBoxRoot = root
				return
			}
		}
		fRoot := Flexify(root)
		if fRoot == nil {
			return
		}
		var apply func(*flex.Node, float32, float32)
		apply = func(fn *flex.Node, parentX, parentY float32) {
			if fn == nil {
				return
			}
			n, ok := fn.Context.(*nodes.Node)
			if ok && n != nil {
				x := parentX + fn.LayoutGetLeft()
				y := parentY + fn.LayoutGetTop()
				w := fn.LayoutGetWidth()
				h := fn.LayoutGetHeight()
				n.Rectangular = SimpleRect{
					r: image.Rect(int(x), int(y), int(x+w), int(y+h)),
				}
				for _, child := range fn.Children {
					apply(child, x, y)
				}
			}
		}
		apply(fRoot, 0, 0)
	}
}

// Flexify converts a nodes.Node tree into a flex.Node tree,
// applies the CSS styles, calculates the layout, and returns the root flex node.
func Flexify(root *nodes.Node) *flex.Node {
	fRoot := createFlexNode(root)

	// Default to window width if not set
	w := float32(root.Style().Width())
	if w == 0 {
		w = 1280 // Default window width fallback
	}
	h := float32(root.Style().Height())
	if h == 0 {
		h = 1080
	}

	flex.CalculateLayout(fRoot, w, h, flex.DirectionLTR)
	return fRoot
}

func createFlexNode(n *nodes.Node) *flex.Node {
	fn := flex.NewNode()
	fn.Context = n

	// Apply Styles
	applyStyles(n, fn)

	if n.Type() == html.TextNode {
		// Set Measure Function for Text
		fn.SetMeasureFunc(func(node *flex.Node, width float32, widthMode flex.MeasureMode, height float32, heightMode flex.MeasureMode) flex.Size {
			ws := n.Style().WhiteSpace()
			txt := n.ContentString(ws == "pre")
			if strings.TrimSpace(txt) == "" && ws != "pre" {
				// A collapsed whitespace run between inline boxes is still one
				// visible word separator. Keeping a zero width here glues
				// adjacent inline elements together ("one" + " " + "two").
				if inlineWhitespaceRun(n) {
					if font := n.Font(); font != nil {
						if w := font.StringWidth(" "); w > 0 {
							return flex.Size{Width: float32(w), Height: 0}
						}
					}
				}
				return flex.Size{Width: 0, Height: 0}
			}

			ui := NewLabelFunc(txt, n)
			kid := &duit.Kid{UI: ui}

			avail := 10000
			if widthMode == flex.MeasureModeExactly || widthMode == flex.MeasureModeAtMost {
				avail = int(width)
			}

			ui.Layout(nil, kid, image.Pt(avail, 10000), true)

			return flex.Size{
				Width:  float32(kid.R.Dx()),
				Height: float32(kid.R.Dy()),
			}
		})
		return fn
	}

	// Replaced/intrinsic-size elements: give them a measure function and opt
	// out of stretch so flex uses their intrinsic width.
	tag := strings.ToLower(n.Data())
	if tag == "input" || tag == "button" {
		if n.Css("align-self") == "" {
			fn.StyleSetAlignSelf(flex.AlignFlexStart)
		}
		fn.SetMeasureFunc(func(node *flex.Node, width float32, widthMode flex.MeasureMode, height float32, heightMode flex.MeasureMode) flex.Size {
			text := n.Attr("value")
			if text == "" {
				text = strings.TrimSpace(n.ContentString(false))
			}
			if text == "" {
				text = " "
			}
			// Use the node's font if available; fall back to 8px/char estimate.
			font := n.Font()
			var w float32
			if font != nil {
				w = float32(font.StringWidth(text))
			} else {
				w = float32(len(text) * 8)
			}
			// Add horizontal padding for button chrome (~20px) and fixed height (~30px).
			return flex.Size{Width: w + 20, Height: 30}
		})
		return fn
	}

	// Images: use HTML width/height attributes if available, else CSS explicit size.
	if tag == "img" {
		if n.Css("align-self") == "" {
			fn.StyleSetAlignSelf(flex.AlignFlexStart)
		}
		fn.SetMeasureFunc(func(node *flex.Node, width float32, widthMode flex.MeasureMode, height float32, heightMode flex.MeasureMode) flex.Size {
			// Try CSS width/height first
			w := n.Style().Width()
			h := n.Style().Height()
			// Fall back to HTML width/height attributes
			if w <= 0 {
				if attrW := n.Attr("width"); attrW != "" {
					if pw, err := strconv.Atoi(attrW); err == nil {
						w = pw
					}
				}
			}
			if h <= 0 {
				if attrH := n.Attr("height"); attrH != "" {
					if ph, err := strconv.Atoi(attrH); err == nil {
						h = ph
					}
				}
			}
			// If width mode is AtMost or Exactly, respect the constraint
			if widthMode == flex.MeasureModeExactly {
				w = int(width)
			} else if widthMode == flex.MeasureModeAtMost && w > int(width) {
				w = int(width)
			}
			if w <= 0 {
				w = 16 // Tiny fallback for layout stability
			}
			if h <= 0 {
				// Maintain aspect ratio if only width is known, else default
				h = w
			}
			return flex.Size{Width: float32(w), Height: float32(h)}
		})
		return fn
	}

	// For explicit flex/grid containers or explicit flex-direction, the author
	// controls the layout — just add children directly without reformatting.
	if n.IsFlex() || n.Css("flex-direction") != "" {
		for _, c := range n.RenderedChildren() {
			if c.IsDisplayNone() {
				continue
			}
			if c.Type() == html.ElementNode || c.Type() == html.TextNode {
				childFn := createFlexNode(c)
				fn.InsertChild(childFn, len(fn.Children))
			}
		}
		return fn
	}

	// Ladybird-style formatting context selection:
	// Scan children to determine if this is a block or inline formatting context.
	// If all children are inline-level, use IFC (row+wrap).
	// If mixed, group consecutive inline runs into anonymous row containers.
	//
	// Exception: if align-items is explicitly set, the author is treating this
	// as a flex container — respect column (BFC) mode to honour the alignment.
	if n.Css("align-items") != "" {
		fn.StyleSetFlexDirection(flex.FlexDirectionColumn)
		for _, c := range n.RenderedChildren() {
			if c.IsDisplayNone() {
				continue
			}
			if c.Type() == html.ElementNode || c.Type() == html.TextNode {
				childFn := createFlexNode(c)
				fn.InsertChild(childFn, len(fn.Children))
			}
		}
		return fn
	}

	ctx := classifyChildren(n)

	switch ctx {
	case ctxAllInline:
		// Inline formatting context — row + wrap.
		// Yoga handles line breaking via flex-wrap.
		fn.StyleSetFlexDirection(flex.FlexDirectionRow)
		fn.StyleSetFlexWrap(flex.WrapWrap)
		if n.Css("align-self") == "" {
			fn.StyleSetAlignSelf(flex.AlignFlexStart)
		}
		// Map text-align to justify-content for row containers.
		// Only for anonymous inline-run wrappers (mixed context) —
		// NOT for top-level containers. `text-align: center` on body
		// should center lines within the block, not justify-content
		// the whole page to center.
		// We detect this by checking if text-align is inherited vs
		// declared via the Css() method which traverses parents — if
		// the value is set but not in our own Declarations, it's inherited.
		if n.Css("justify-content") == "" {
			// Check that text-align is declared directly on this node, not inherited
			if _, ok := n.Declarations["text-align"]; ok {
				switch n.Style().TextAlign() {
				case duit.HalignMiddle:
					fn.StyleSetJustifyContent(flex.JustifyCenter)
				case duit.HalignRight:
					fn.StyleSetJustifyContent(flex.JustifyFlexEnd)
				}
			}
		}
		inlineChildren := collectInlineChildren(n)
		for _, c := range inlineChildren {
			childFn := createFlexNode(c)
			fn.InsertChild(childFn, len(fn.Children))
		}

	case ctxMixed:
		// Mixed block/inline — BFC (column). Group consecutive inline runs into
		// anonymous row containers, equivalent to Ladybird's anonymous block boxes.
		fn.StyleSetFlexDirection(flex.FlexDirectionColumn)
		var inlineRun []*nodes.Node
		flushInlineRun := func() {
			if len(inlineRun) == 0 {
				return
			}
			// Create anonymous row container for this inline run.
			anon := flex.NewNode()
			anon.StyleSetFlexDirection(flex.FlexDirectionRow)
			anon.StyleSetFlexWrap(flex.WrapWrap)
			// Inherit text-align from parent as justify-content.
			switch n.Style().TextAlign() {
			case duit.HalignMiddle:
				anon.StyleSetJustifyContent(flex.JustifyCenter)
			case duit.HalignRight:
				anon.StyleSetJustifyContent(flex.JustifyFlexEnd)
			}
			for _, ic := range inlineRun {
				childFn := createFlexNode(ic)
				anon.InsertChild(childFn, len(anon.Children))
			}
			fn.InsertChild(anon, len(fn.Children))
			inlineRun = nil
		}
		for _, c := range n.RenderedChildren() {
			if c.IsDisplayNone() {
				continue
			}
			if c.Type() != html.ElementNode && c.Type() != html.TextNode {
				continue
			}
			if isInlineLevel(c) {
				inlineRun = append(inlineRun, c)
			} else {
				flushInlineRun()
				childFn := createFlexNode(c)
				fn.InsertChild(childFn, len(fn.Children))
			}
		}
		flushInlineRun()

	default: // ctxAllBlock
		// Pure block formatting context — column, children stack vertically.
		fn.StyleSetFlexDirection(flex.FlexDirectionColumn)
		for _, c := range n.RenderedChildren() {
			if c.IsDisplayNone() {
				continue
			}
			if c.Type() == html.ElementNode || c.Type() == html.TextNode {
				childFn := createFlexNode(c)
				fn.InsertChild(childFn, len(fn.Children))
			}
		}
	}

	return fn
}

func applyStyles(n *nodes.Node, fn *flex.Node) {
	// Dimensions — use Style().Width()/Height() which handle box-sizing: border-box
	if w := n.Style().Width(); w > 0 {
		fn.StyleSetWidth(float32(w))
	}
	if h := n.Style().Height(); h > 0 {
		fn.StyleSetHeight(float32(h))
	}

	// Min/Max Dimensions — allow zero values (min-width:0 is meaningful in flex)
	if minW, err := n.CssPx("min-width"); err == nil {
		fn.StyleSetMinWidth(float32(minW))
	}
	if maxW, err := n.CssPx("max-width"); err == nil {
		fn.StyleSetMaxWidth(float32(maxW))
	}
	if minH, err := n.CssPx("min-height"); err == nil {
		fn.StyleSetMinHeight(float32(minH))
	}
	if maxH, err := n.CssPx("max-height"); err == nil {
		fn.StyleSetMaxHeight(float32(maxH))
	}

	// Box model spacing. Yoga positions children using margins and offsets the
	// content box by padding, so both are needed for inline gaps (e.g. HN's
	// .hnname margin) and cell/table spacing.
	edges := []struct {
		prop string
		edge flex.Edge
	}{
		{"margin-left", flex.EdgeLeft},
		{"margin-top", flex.EdgeTop},
		{"margin-right", flex.EdgeRight},
		{"margin-bottom", flex.EdgeBottom},
	}
	for _, e := range edges {
		if v, err := n.CssPx(e.prop); err == nil {
			fn.StyleSetMargin(e.edge, float32(v))
		}
	}
	paddings := []struct {
		prop string
		edge flex.Edge
	}{
		{"padding-left", flex.EdgeLeft},
		{"padding-top", flex.EdgeTop},
		{"padding-right", flex.EdgeRight},
		{"padding-bottom", flex.EdgeBottom},
	}
	for _, e := range paddings {
		if v, err := n.CssPx(e.prop); err == nil {
			fn.StyleSetPadding(e.edge, float32(v))
		}
	}

	// Aspect Ratio
	if arW, arH, ok := n.Style().AspectRatio(); ok && arW > 0 && arH > 0 {
		fn.Style.AspectRatio = float32(arW / arH)
	}

	// Position Type (absolute / relative)
	// Note: Yoga's PositionTypeAbsolute removes the node from its parent's
	// flow. This is correct for CSS absolute positioning — the absolutely
	// positioned element overlays on top and its parent collapses as expected.
	// Without this, absolutely-positioned elements occupy space in the flex
	// layout and distort the whole page (e.g. Google.com's search bar).
	switch n.Style().Position() {
	case "absolute":
		fn.StyleSetPositionType(flex.PositionTypeAbsolute)
	case "relative":
		fn.StyleSetPositionType(flex.PositionTypeRelative)
	case "fixed", "sticky":
		// Yoga doesn't support fixed/sticky natively, treat as absolute
		fn.StyleSetPositionType(flex.PositionTypeAbsolute)
	}

	// Position offsets (top/left/right/bottom)
	if posType := n.Style().Position(); posType == "absolute" || posType == "relative" || posType == "fixed" || posType == "sticky" {
		if top, ok := n.Style().Top(); ok {
			fn.StyleSetPosition(flex.EdgeTop, float32(top))
		}
		if left, ok := n.Style().Left(); ok {
			fn.StyleSetPosition(flex.EdgeLeft, float32(left))
		}
		if right, ok := n.Style().Right(); ok {
			fn.StyleSetPosition(flex.EdgeRight, float32(right))
		}
		if bottom, ok := n.Style().Bottom(); ok {
			fn.StyleSetPosition(flex.EdgeBottom, float32(bottom))
		}
	}

	// Overflow — map to Yoga for sizing behavior. overflow:auto should NOT
	// map to OverflowScroll (that forces scrollbar sizing and balloons layouts).
	// Scrollable overflow is handled at the duit UI level.
	switch n.Style().Overflow() {
	case "hidden":
		fn.StyleSetOverflow(flex.OverflowHidden)
	case "scroll":
		fn.StyleSetOverflow(flex.OverflowScroll)
	default:
		fn.StyleSetOverflow(flex.OverflowVisible)
	}

	// Flex Basis
	if basis := n.Css("flex-basis"); basis != "" && basis != "auto" {
		// Basic parsing for px/%, simplified
		if f, err := strconv.ParseFloat(strings.TrimSuffix(basis, "px"), 32); err == nil {
			fn.StyleSetFlexBasis(float32(f))
		} else if strings.HasSuffix(basis, "%") {
			if f, err := strconv.ParseFloat(strings.TrimSuffix(basis, "%"), 32); err == nil {
				fn.StyleSetFlexBasisPercent(float32(f))
			}
		}
	}

	// Display
	if n.IsFlex() {
		fn.StyleSetDisplay(flex.DisplayFlex)
	}

	// Flex Direction — only set for explicit flex containers here.
	// For non-flex containers, direction is set by createFlexNode based on
	// classifyChildren() (Ladybird-style formatting context detection).
	if n.IsFlex() || n.Css("flex-direction") != "" {
		if n.IsFlexDirectionRow() {
			fn.StyleSetFlexDirection(flex.FlexDirectionRow)
		} else {
			fn.StyleSetFlexDirection(flex.FlexDirectionColumn)
		}
	}

	// Flex Grow/Shrink
	if val := n.Css("flex-grow"); val != "" {
		if f, err := strconv.ParseFloat(val, 32); err == nil {
			fn.StyleSetFlexGrow(float32(f))
		}
	}
	if val := n.Css("flex-shrink"); val != "" {
		if f, err := strconv.ParseFloat(val, 32); err == nil {
			fn.StyleSetFlexShrink(float32(f))
		}
	} else if n.Style().WhiteSpace() == "nowrap" {
		fn.StyleSetFlexShrink(0)
	}

	// Wrap
	if val := n.Css("flex-wrap"); val != "" {
		fn.StyleSetFlexWrap(parseWrap(val))
	}

	// Alignments
	fn.StyleSetJustifyContent(parseJustify(n.Style().JustifyContent()))
	fn.StyleSetAlignItems(parseAlign(n.Style().AlignItems()))
	fn.StyleSetAlignSelf(parseAlign(n.Style().AlignSelf()))
	fn.StyleSetAlignContent(parseAlign(n.Style().AlignContent()))

	// Padding
	applyEdgeStyles(fn, n, "padding", fn.StyleSetPadding, fn.StyleSetPaddingPercent)

	// Margin — with basic BFC margin collapsing for column contexts.
	// CSS spec: in a block formatting context, adjacent vertical margins
	// collapse to the larger value (not additive).
	applyEdgeStyles(fn, n, "margin", fn.StyleSetMargin, fn.StyleSetMarginPercent)

	// Simple margin collapsing: if this node is in a column context (BFC)
	// and has a previous visible block sibling, collapse top margins.
	if p, ok := n.Parent(); ok {
		pStyle := p.Style()
		isBFC := !pStyle.IsFlex() && pStyle.Css("flex-direction") == ""
		if isBFC {
			var prevMarginBottom float32
			for s := n.PrevSibling(); s != nil; s = s.PrevSibling() {
				if s.IsDisplayNone() {
					continue
				}
				if s.Type() != html.ElementNode && s.Type() != html.TextNode {
					continue
				}
				// Found the previous visible sibling — get its bottom margin.
				prevMarginBottom = getMarginEdge(s, flex.EdgeBottom)
				break
			}
			if prevMarginBottom > 0 {
				myTop := getMarginEdge(n, flex.EdgeTop)
				if myTop > 0 {
					collapsed := float32(math.Max(float64(prevMarginBottom), float64(myTop)))
					fn.StyleSetMargin(flex.EdgeTop, collapsed)
					// Don't modify the previous sibling's margin — it may be shared
					// with other elements. Yoga will use the larger value.
				}
			}
		}
	}

	// Gap simulation (overrides/augments margins if needed)
	if p, ok := n.Parent(); ok && p.Style().IsFlex() {
		rowGap, colGap, hasGap := p.Style().Gap()
		if hasGap {
			isFirst := true
			for s := n.PrevSibling(); s != nil; s = s.PrevSibling() {
				if !s.IsDisplayNone() && (s.Type() == html.ElementNode || s.Type() == html.TextNode) {
					isFirst = false
					break
				}
			}
			if !isFirst {
				if p.Style().IsFlexDirectionRow() {
					m, _, _ := n.Style().Length("margin-left")
					fn.StyleSetMargin(flex.EdgeLeft, float32(m+colGap))
				} else {
					m, _, _ := n.Style().Length("margin-top")
					fn.StyleSetMargin(flex.EdgeTop, float32(m+rowGap))
				}
			}
		}
	}

	// Border
	// Tlbr usually handles top/bottom/left/right properties.
	// We try "border-width" first, then fallbacks.
	if b, err := n.Tlbr("border-width"); err == nil {
		fn.StyleSetBorder(flex.EdgeTop, float32(b.Top))
		fn.StyleSetBorder(flex.EdgeBottom, float32(b.Bottom))
		fn.StyleSetBorder(flex.EdgeLeft, float32(b.Left))
		fn.StyleSetBorder(flex.EdgeRight, float32(b.Right))
	}
}

func applyEdgeStyles(fn *flex.Node, n *nodes.Node, propBase string, setFunc func(flex.Edge, float32), setPercentFunc func(flex.Edge, float32)) {
	edges := []flex.Edge{flex.EdgeTop, flex.EdgeRight, flex.EdgeBottom, flex.EdgeLeft}

	// Individual properties take precedence in CSS, but let's handle shorthand first
	if all := n.Css(propBase); all != "" {
		parts := strings.Fields(all)
		vals := make([]float32, 4)
		percents := make([]bool, 4)

		for i := 0; i < len(parts) && i < 4; i++ {
			f, unit, err := style.ParseLength(nil, parts[i])
			if err == nil {
				vals[i] = float32(f)
				percents[i] = (unit == "%")
			}
		}

		// Expand shorthand (1-4 values)
		var top, right, bottom, left float32
		var topP, rightP, bottomP, leftP bool

		switch len(parts) {
		case 1:
			top, right, bottom, left = vals[0], vals[0], vals[0], vals[0]
			topP, rightP, bottomP, leftP = percents[0], percents[0], percents[0], percents[0]
		case 2:
			top, bottom = vals[0], vals[0]
			right, left = vals[1], vals[1]
			topP, bottomP = percents[0], percents[0]
			rightP, leftP = percents[1], percents[1]
		case 3:
			top = vals[0]
			right, left = vals[1], vals[1]
			bottom = vals[2]
			topP = percents[0]
			rightP, leftP = percents[1], percents[1]
			bottomP = percents[2]
		case 4:
			top, right, bottom, left = vals[0], vals[1], vals[2], vals[3]
			topP, rightP, bottomP, leftP = percents[0], percents[1], percents[2], percents[3]
		}

		if topP {
			setPercentFunc(flex.EdgeTop, top)
		} else {
			setFunc(flex.EdgeTop, top)
		}
		if rightP {
			setPercentFunc(flex.EdgeRight, right)
		} else {
			setFunc(flex.EdgeRight, right)
		}
		if bottomP {
			setPercentFunc(flex.EdgeBottom, bottom)
		} else {
			setFunc(flex.EdgeBottom, bottom)
		}
		if leftP {
			setPercentFunc(flex.EdgeLeft, left)
		} else {
			setFunc(flex.EdgeLeft, left)
		}
	}

	// Individual properties override shorthand
	suffixes := []string{"-top", "-right", "-bottom", "-left"}
	for i, suffix := range suffixes {
		if val := n.Css(propBase + suffix); val != "" {
			f, unit, err := n.Style().Length(propBase + suffix)
			if err == nil {
				if unit == "%" {
					setPercentFunc(edges[i], float32(f))
				} else {
					setFunc(edges[i], float32(f))
				}
			}
		}
	}
}

func parseAlign(s string) flex.Align {
	switch s {
	case "auto":
		return flex.AlignAuto
	case "flex-start":
		return flex.AlignFlexStart
	case "center":
		return flex.AlignCenter
	case "flex-end":
		return flex.AlignFlexEnd
	case "stretch":
		return flex.AlignStretch
	case "baseline":
		return flex.AlignBaseline
	case "space-between":
		return flex.AlignSpaceBetween
	case "space-around":
		return flex.AlignSpaceAround
	default:
		return flex.AlignAuto
	}
}

func parseJustify(s string) flex.Justify {
	switch s {
	case "flex-start":
		return flex.JustifyFlexStart
	case "center":
		return flex.JustifyCenter
	case "flex-end":
		return flex.JustifyFlexEnd
	case "space-between":
		return flex.JustifySpaceBetween
	case "space-around":
		return flex.JustifySpaceAround
	default:
		return flex.JustifyFlexStart
	}
}

func parseWrap(s string) flex.Wrap {
	switch s {
	case "nowrap":
		return flex.WrapNoWrap
	case "wrap":
		return flex.WrapWrap
	case "wrap-reverse":
		return flex.WrapWrapReverse
	default:
		return flex.WrapNoWrap
	}
}

type childContext int

const (
	ctxAllBlock  childContext = iota // all children are block-level
	ctxAllInline                     // all children are inline-level
	ctxMixed                         // mix of block and inline children
)

// isInlineLevel returns true if a node is inline-level per CSS spec.
// Text nodes are always inline. Elements are inline if their display is
// inline/inline-block/inline-flex, or if they are known inline HTML tags.
// inlineWhitespaceRun reports whether a whitespace-only text node is part of
// an inline run (as opposed to indentation between block boxes).
func inlineWhitespaceRun(n *nodes.Node) bool {
	if n == nil || n.Type() != html.TextNode {
		return false
	}
	for s := n.PrevSibling(); s != nil; s = s.PrevSibling() {
		if s.Type() == html.CommentNode {
			continue
		}
		if s.Type() == html.TextNode && strings.TrimSpace(s.Text) == "" {
			continue
		}
		if isInlineLevel(s) {
			return true
		}
		break
	}
	for s := n.NextSibling(); s != nil; s = s.NextSibling() {
		if s.Type() == html.CommentNode {
			continue
		}
		if s.Type() == html.TextNode && strings.TrimSpace(s.Text) == "" {
			continue
		}
		if isInlineLevel(s) {
			return true
		}
		break
	}
	return false
}

func isInlineLevel(n *nodes.Node) bool {
	if n.Type() == html.TextNode {
		return true
	}
	if n.Type() != html.ElementNode {
		return false
	}
	display := n.Css("display")
	if display == "inline" || display == "inline-block" || display == "inline-flex" {
		return true
	}
	if display == "block" || display == "flex" || display == "grid" || display == "table" {
		return false
	}
	// Known inline HTML tags per CSS spec.
	switch strings.ToLower(n.Data()) {
	case "a", "abbr", "acronym", "b", "bdo", "big", "br", "button", "cite",
		"code", "dfn", "em", "i", "img", "input", "kbd", "label", "map",
		"object", "output", "q", "s", "samp", "select", "small", "span",
		"strong", "sub", "sup", "textarea", "time", "tt", "u", "var":
		return true
	}
	return false
}

// classifyChildren scans the direct children of n and determines the
// formatting context: all inline (IFC), all block (BFC), or mixed.
// This mirrors Ladybird's TreeBuilder logic for detecting formatting contexts.
func classifyChildren(n *nodes.Node) childContext {
	hasInline := false
	hasBlock := false
	for _, c := range n.RenderedChildren() {
		if c.IsDisplayNone() {
			continue
		}
		if c.Type() != html.ElementNode && c.Type() != html.TextNode {
			continue
		}
		// Whitespace-only text nodes don't count as meaningful inline content
		// when determining mixed context (they'll be included in inline runs).
		if c.Type() == html.TextNode && strings.TrimSpace(c.Data()) == "" {
			continue
		}
		if isInlineLevel(c) {
			hasInline = true
		} else {
			hasBlock = true
		}
	}
	if hasInline && hasBlock {
		return ctxMixed
	}
	if hasInline {
		return ctxAllInline
	}
	return ctxAllBlock
}

// collectInlineChildren returns all visible inline children of n in order.
func collectInlineChildren(n *nodes.Node) []*nodes.Node {
	result := make([]*nodes.Node, 0, len(n.Children))
	for _, c := range n.RenderedChildren() {
		if c.IsDisplayNone() {
			continue
		}
		if c.Type() == html.ElementNode || c.Type() == html.TextNode {
			result = append(result, c)
		}
	}
	return result
}

// getMarginEdge reads the raw margin value for an edge from CSS.
// This is used for margin collapsing calculations.
func getMarginEdge(n *nodes.Node, edge flex.Edge) float32 {
	marginBase := "margin"
	switch edge {
	case flex.EdgeTop:
		marginBase = "margin-top"
	case flex.EdgeRight:
		marginBase = "margin-right"
	case flex.EdgeBottom:
		marginBase = "margin-bottom"
	case flex.EdgeLeft:
		marginBase = "margin-left"
	}
	if val := n.Css(marginBase); val != "" {
		f, unit, err := style.ParseLength(nil, val)
		if err == nil {
			if unit != "%" {
				return float32(f)
			}
		}
	}
	return 0
}
