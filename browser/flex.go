package browser

import (
	"image"
	"strconv"
	"strings"

	"github.com/kjk/flex"
	"github.com/mjl-/duit"
	"github.com/psilva261/mycel/nodes"
	"golang.org/x/net/html"
)

// Flexify converts a nodes.Node tree into a flex.Node tree,
// applies the CSS styles, calculates the layout, and returns the root flex node.
func Flexify(root *nodes.Node) *flex.Node {
	fRoot := createFlexNode(root)

	// Default to window width if not set
	w := float32(root.Map.Width())
	if w == 0 {
		w = 1280 // Default window width fallback
	}
	h := float32(root.Map.Height())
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
			txt := n.ContentString(false)
			if strings.TrimSpace(txt) == "" {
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

	// Min/Max Dimensions
	if minW, err := n.CssPx("min-width"); err == nil && minW > 0 {
		fn.StyleSetMinWidth(float32(minW))
	}
	if maxW, err := n.CssPx("max-width"); err == nil && maxW > 0 {
		fn.StyleSetMaxWidth(float32(maxW))
	}
	if minH, err := n.CssPx("min-height"); err == nil && minH > 0 {
		fn.StyleSetMinHeight(float32(minH))
	}
	if maxH, err := n.CssPx("max-height"); err == nil && maxH > 0 {
		fn.StyleSetMaxHeight(float32(maxH))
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

	// Flex Direction
	if n.IsFlexDirectionRow() {
		fn.StyleSetFlexDirection(flex.FlexDirectionRow)
	} else {
		fn.StyleSetFlexDirection(flex.FlexDirectionColumn)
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
	}

	// Wrap
	if val := n.Css("flex-wrap"); val != "" {
		fn.StyleSetFlexWrap(parseWrap(val))
	}

	// Alignments
	if val := n.Css("justify-content"); val != "" {
		fn.StyleSetJustifyContent(parseJustify(val))
	}
	if val := n.Css("align-items"); val != "" {
		fn.StyleSetAlignItems(parseAlign(val))
	}
	if val := n.Css("align-self"); val != "" {
		fn.StyleSetAlignSelf(parseAlign(val))
	}
	if val := n.Css("align-content"); val != "" {
		fn.StyleSetAlignContent(parseAlign(val))
	}

	// Padding
	if p, err := n.Tlbr("padding"); err == nil {
		fn.StyleSetPadding(flex.EdgeTop, float32(p.Top))
		fn.StyleSetPadding(flex.EdgeBottom, float32(p.Bottom))
		fn.StyleSetPadding(flex.EdgeLeft, float32(p.Left))
		fn.StyleSetPadding(flex.EdgeRight, float32(p.Right))
	}

	// Margin
	if m, err := n.Tlbr("margin"); err == nil {
		fn.StyleSetMargin(flex.EdgeTop, float32(m.Top))
		fn.StyleSetMargin(flex.EdgeBottom, float32(m.Bottom))
		fn.StyleSetMargin(flex.EdgeLeft, float32(m.Left))
		fn.StyleSetMargin(flex.EdgeRight, float32(m.Right))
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
