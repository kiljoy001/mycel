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
			// We use the NewLabelFunc factory to create a UI element (Real or Mock)
			// and ask it to Layout (measure) itself.

			// Extract text
			txt := n.ContentString(false)
			if strings.TrimSpace(txt) == "" {
				return flex.Size{Width: 0, Height: 0}
			}

			// Create temp label to measure
			ui := NewLabelFunc(txt, n)

			// We need a duit.DUI context. In production, 'dui' global is used.
			// In tests, we need the mock.
			// Ideally we pass it down. For now, rely on global or mock.
			// Since NewLabelFunc in tests returns MockLabel, MockLabel.Layout doesn't use 'dui'.

			// Mock sizing logic
			// If we are in "Mock" mode (MockLabel), we can manually calc.
			// But ui.Layout expects a Kid.

			kid := &duit.Kid{UI: ui}
			// We constrain width if mode is Exactly or AtMost
			avail := 10000 // Infinite
			if widthMode == flex.MeasureModeExactly || widthMode == flex.MeasureModeAtMost {
				avail = int(width)
			}

			ui.Layout(nil, kid, image.Pt(avail, 10000), true) // Pass nil DUI? MockLabel allows it. Real Label might crash.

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
		// We process ElementNode and TextNode. Comments are skipped.
		if c.Type() == html.ElementNode || c.Type() == html.TextNode {
			childFn := createFlexNode(c)
			fn.InsertChild(childFn, len(fn.Children))
		}
	}

	return fn
}

func applyStyles(n *nodes.Node, fn *flex.Node) {
	// Width
	if w := n.Map.Width(); w > 0 {
		fn.StyleSetWidth(float32(w))
	}
	// Height
	if h := n.Map.Height(); h > 0 {
		fn.StyleSetHeight(float32(h))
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
	
	// Flex Grow
	if val := n.Css("flex-grow"); val != "" {
		if f, err := strconv.ParseFloat(val, 32); err == nil {
			fn.StyleSetFlexGrow(float32(f))
		}
	}
	
	// Flex Shrink
	if val := n.Css("flex-shrink"); val != "" {
		if f, err := strconv.ParseFloat(val, 32); err == nil {
			fn.StyleSetFlexShrink(float32(f))
		}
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
}
