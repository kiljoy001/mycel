package browser

import (
	"image"
	"strconv"
	"strings"

	"github.com/kjk/flex"
	"github.com/mjl-/duit"
	"github.com/psilva261/mycel/nodes"
	"github.com/psilva261/mycel/style"
	"golang.org/x/net/html"
)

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

	for _, c := range n.Children {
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

func applyStyles(n *nodes.Node, fn *flex.Node) {
	// Dimensions
	if w, err := n.CssPx("width"); err == nil {
		fn.StyleSetWidth(float32(w))
	}
	if h, err := n.CssPx("height"); err == nil {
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

	// Flex Direction — only set on flex containers, let Yoga default for others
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

	// Margin
	applyEdgeStyles(fn, n, "margin", fn.StyleSetMargin, fn.StyleSetMarginPercent)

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
