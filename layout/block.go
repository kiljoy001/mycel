package layout

import (
	"image"
	"math"
	"strings"

	"github.com/psilva261/mycel/nodes"
	"golang.org/x/net/html"
)

// marginStrut accumulates adjoining vertical margins per CSS 2.1 §8.3.1:
// the collapsed result is the largest positive margin plus the smallest
// negative margin.
type marginStrut struct {
	pos float64
	neg float64
}

func (s *marginStrut) add(m float64) {
	if m > s.pos {
		s.pos = m
	}
	if m < s.neg {
		s.neg = m
	}
}

func (s *marginStrut) addStrut(o marginStrut) {
	if o.pos > s.pos {
		s.pos = o.pos
	}
	if o.neg < s.neg {
		s.neg = o.neg
	}
}

func (s marginStrut) value() float64 { return s.pos + s.neg }
func (s marginStrut) isZero() bool   { return s.pos == 0 && s.neg == 0 }

type layoutContext struct {
	measurer Measurer
	viewport image.Point
}

// blockMetrics is the result of laying out one block box. Top and bottom are
// the struts that may collapse with the parent's margins.
type blockMetrics struct {
	borderH        float64
	top, bottom    marginStrut
	selfCollapsing bool
}

func (c *layoutContext) layoutRoot(b *Box, viewport image.Point) {
	metrics := c.layoutBlock(b, float64(viewport.X))
	c.place(b, 0, 0)
	// Margins of the root element do not collapse with the viewport, so the
	// exported top strut offsets the whole document.
	if v := metrics.top.value(); v != 0 {
		for _, ch := range b.Children {
			ch.translate(0, int(math.Round(v)))
		}
	}
	c.positionOutOfFlow(b, image.Rect(0, 0, viewport.X, viewport.Y))
}

// positionOutOfFlow places absolutely positioned boxes against their nearest
// positioned ancestor (or the viewport for fixed positioning) after the normal
// flow has been positioned.
func (c *layoutContext) positionOutOfFlow(b *Box, viewport image.Rectangle) {
	if b == nil {
		return
	}
	for _, ch := range b.Children {
		if ch.Style.Position == "absolute" || ch.Style.Position == "fixed" {
			staticX, staticY := float64(ch.Rect.Min.X), float64(ch.Rect.Min.Y)
			cb := c.containingBlockFor(ch)
			var cbRect image.Rectangle
			if ch.Style.Position == "fixed" || cb == nil {
				cbRect = viewport
			} else {
				cbRect = cb.Content
			}
			cbW := float64(cbRect.Dx())
			cbH := float64(cbRect.Dy())
			resetGeometry(ch)
			c.layoutBlock(ch, cbW)
			c.place(ch, 0, 0)
			x, y := staticX, staticY
			if v, ok := explicitLength(ch.Node, "left", cbW); ok {
				x = float64(cbRect.Min.X) + v
			} else if v, ok := explicitLength(ch.Node, "right", cbW); ok {
				x = float64(cbRect.Max.X) - ch.borderW - v
			}
			if v, ok := explicitLength(ch.Node, "top", cbH); ok {
				y = float64(cbRect.Min.Y) + v
			} else if v, ok := explicitLength(ch.Node, "bottom", cbH); ok {
				y = float64(cbRect.Max.Y) - ch.borderH - v
			}
			ch.translate(int(math.Round(x))-ch.Rect.Min.X, int(math.Round(y))-ch.Rect.Min.Y)
			c.positionOutOfFlow(ch, viewport)
			continue
		}
		c.positionOutOfFlow(ch, viewport)
	}
}

// containingBlockFor returns the nearest positioned ancestor of b.
func (c *layoutContext) containingBlockFor(b *Box) *Box {
	for p := b.Parent; p != nil; p = p.Parent {
		if p.Style.Position == "relative" || p.Style.Position == "absolute" || p.Style.Position == "sticky" {
			return p
		}
	}
	return nil
}

// resetGeometry clears computed geometry below b before a re-layout.
func resetGeometry(b *Box) {
	if b == nil {
		return
	}
	b.Rect = image.Rectangle{}
	b.Content = image.Rectangle{}
	b.Fragments = nil
	if b.Node != nil {
		b.Node.Rectangular = nil
		b.Node.LayoutFragments = nil
	}
	for _, ch := range b.Children {
		resetGeometry(ch)
	}
}

// layoutBlock resolves b's box and lays out its contents relative to its own
// border-box origin (0,0). The caller places it with place().
func (c *layoutContext) layoutBlock(b *Box, cbW float64) blockMetrics {
	if b == nil {
		return blockMetrics{selfCollapsing: true}
	}
	b.Margin = [4]float64{}
	b.Padding = [4]float64{}
	b.Border = [4]float64{}
	if b.Node != nil && b.Node.Type() == html.DocumentNode {
		b.WidthSet, b.Width = true, cbW
	}
	resolveEdges(b, cbW)

	hEdges := b.borderWidth()
	var contentW float64
	if b.WidthSet {
		contentW = b.Width
		if b.Node != nil && strings.EqualFold(strings.TrimSpace(b.Node.Css("box-sizing")), "border-box") {
			contentW -= b.Padding[Left] + b.Padding[Right] + b.Border[Left] + b.Border[Right]
		}
	} else {
		contentW = cbW - hEdges
	}
	if b.Style.HasMinWidth && contentW < b.Style.MinWidth {
		contentW = b.Style.MinWidth
	}
	if b.Style.HasMaxWidth && b.Style.MaxWidth > 0 && contentW > b.Style.MaxWidth {
		contentW = b.Style.MaxWidth
	}
	if contentW < 0 {
		contentW = 0
	}

	hasBlockChild := false
	for _, ch := range b.Children {
		if !ch.isInlineLevel() {
			hasBlockChild = true
			break
		}
	}

	if !hasBlockChild {
		usedH := c.layoutInline(b, contentW)
		contentH := usedH
		if b.Node != nil && isReplaced(b.Node) && b.IntrinsicH > 0 {
			contentH = b.IntrinsicH
			if !b.WidthSet && b.IntrinsicW > 0 {
				contentW = b.IntrinsicW
			}
		}
		if b.HeightSet {
			contentH = b.Height
			if b.Node != nil && strings.EqualFold(strings.TrimSpace(b.Node.Css("box-sizing")), "border-box") {
				contentH -= b.Padding[Top] + b.Padding[Bottom] + b.Border[Top] + b.Border[Bottom]
			}
		} else {
			if b.Style.HasMinHeight && contentH < b.Style.MinHeight {
				contentH = b.Style.MinHeight
			}
			if b.Style.HasMaxHeight && b.Style.MaxHeight > 0 && contentH > b.Style.MaxHeight {
				contentH = b.Style.MaxHeight
			}
		}
		if contentH < 0 {
			contentH = 0
		}
		b.contentW = contentW + hEdges
		b.contentH = contentH
		b.borderW = contentW + hEdges
		b.borderH = contentH + b.borderHeight()
		if len(b.Children) == 0 {
			// A box with no in-flow content collapses its own margins through
			// when it has no border/padding and no definite height.
			if !b.HeightSet && b.borderH == 0 && !isBFCRoot(b) {
				m := blockMetrics{selfCollapsing: true}
				m.top.add(b.Margin[Top])
				m.bottom.add(b.Margin[Bottom])
				return m
			}
		}
		return blockMetrics{
			borderH: b.borderH,
			top:     marginStrut{pos: math.Max(0, b.Margin[Top]), neg: math.Min(0, b.Margin[Top])},
			bottom:  marginStrut{pos: math.Max(0, b.Margin[Bottom]), neg: math.Min(0, b.Margin[Bottom])},
		}
	}

	bfcRoot := isBFCRoot(b)
	canCollapseTop := !bfcRoot && b.Border[Top] == 0 && b.Padding[Top] == 0
	canCollapseBottom := !bfcRoot && b.Border[Bottom] == 0 && b.Padding[Bottom] == 0 && !b.HeightSet

	var strut marginStrut
	flowY := 0.0
	firstPlaced := false
	anyInFlow := false
	exportedTop := marginStrut{pos: math.Max(0, b.Margin[Top]), neg: math.Min(0, b.Margin[Top])}

	for _, ch := range b.Children {
		if ch.isInlineLevel() {
			continue
		}
		abs := ch.Style.Position == "absolute" || ch.Style.Position == "fixed"
		metrics := c.layoutBlock(ch, contentW)
		if abs {
			// Out of flow. Resolve inset offsets against this box's content
			// box; fall back to the static position.
			dx := 0.0
			if v, ok := explicitLength(ch.Node, "left", contentW); ok {
				dx = v
			} else if v, ok := explicitLength(ch.Node, "right", contentW); ok {
				dx = contentW - ch.borderW - v
			}
			dy := flowY
			if v, ok := explicitLength(ch.Node, "top", 0); ok {
				dy = v
			} else if v, ok := explicitLength(ch.Node, "bottom", 0); ok {
				dy = flowY - v
			}
			c.place(ch, dx, dy)
			continue
		}
		if metrics.selfCollapsing {
			// Margins of a self-collapsing box collapse through it; it
			// contributes no height and its margins join the strut.
			strut.add(ch.Margin[Top])
			strut.add(ch.Margin[Bottom])
			strut.addStrut(metrics.top)
			strut.addStrut(metrics.bottom)
			continue
		}
		childTop := metrics.top
		if !firstPlaced && canCollapseTop {
			// The first child's top margin collapses with the parent's.
			exportedTop.addStrut(childTop)
			c.place(ch, 0, 0)
			flowY = 0
		} else {
			strut.addStrut(childTop)
			flowY += strut.value()
			strut = marginStrut{}
			c.place(ch, 0, flowY)
		}
		if ch.Style.Position == "relative" {
			rdx, rdy := 0.0, 0.0
			if v, ok := explicitLength(ch.Node, "left", contentW); ok {
				rdx = v
			} else if v, ok := explicitLength(ch.Node, "right", contentW); ok {
				rdx = -v
			}
			if v, ok := explicitLength(ch.Node, "top", 0); ok {
				rdy = v
			} else if v, ok := explicitLength(ch.Node, "bottom", 0); ok {
				rdy = -v
			}
			if rdx != 0 || rdy != 0 {
				ch.translate(int(math.Round(rdx)), int(math.Round(rdy)))
			}
		}
		flowY += ch.borderH
		strut = metrics.bottom
		firstPlaced = true
		anyInFlow = true
	}

	contentH := flowY
	exportedBottom := marginStrut{pos: math.Max(0, b.Margin[Bottom]), neg: math.Min(0, b.Margin[Bottom])}
	if canCollapseBottom && anyInFlow {
		exportedBottom.addStrut(strut)
	} else {
		contentH += strut.value()
	}
	if b.HeightSet {
		contentH = b.Height
		if b.Node != nil && strings.EqualFold(strings.TrimSpace(b.Node.Css("box-sizing")), "border-box") {
			contentH -= b.Padding[Top] + b.Padding[Bottom] + b.Border[Top] + b.Border[Bottom]
		}
	} else {
		if b.Style.HasMinHeight && contentH < b.Style.MinHeight {
			contentH = b.Style.MinHeight
		}
		if b.Style.HasMaxHeight && b.Style.MaxHeight > 0 && contentH > b.Style.MaxHeight {
			contentH = b.Style.MaxHeight
		}
	}
	if contentH < 0 {
		contentH = 0
	}

	b.contentW = contentW + hEdges
	b.contentH = contentH
	b.borderW = contentW + hEdges
	b.borderH = contentH + b.borderHeight()

	if !anyInFlow && !b.HeightSet && b.borderH == 0 && b.Border[Top] == 0 && b.Border[Bottom] == 0 &&
		b.Padding[Top] == 0 && b.Padding[Bottom] == 0 && !bfcRoot {
		m := blockMetrics{selfCollapsing: true}
		m.top = exportedTop
		m.bottom = exportedBottom
		return m
	}

	return blockMetrics{borderH: b.borderH, top: exportedTop, bottom: exportedBottom}
}

// place positions b at (x,y) in its containing block and translates its
// already laid-out contents into place.
func (c *layoutContext) place(b *Box, x, y float64) {
	if b == nil {
		return
	}
	b.setBorderBoxF(x, y, b.borderW, b.borderH)
	dx := float64(b.Content.Min.X)
	dy := float64(b.Content.Min.Y)
	if dx != 0 || dy != 0 {
		for _, ch := range b.Children {
			ch.translate(int(math.Round(dx)), int(math.Round(dy)))
		}
	}
}

// isBFCRoot reports whether b establishes a block formatting context, which
// prevents margin collapsing with its children.
func isBFCRoot(b *Box) bool {
	if b == nil {
		return true
	}
	if b.Kind == InlineBlock {
		return true
	}
	if b.Style.Position == "absolute" || b.Style.Position == "fixed" {
		return true
	}
	if b.Style.Float == "left" || b.Style.Float == "right" {
		return true
	}
	switch strings.ToLower(strings.TrimSpace(b.Style.Overflow)) {
	case "hidden", "auto", "scroll", "clip":
		return true
	}
	switch b.Style.Display {
	case "flow-root", "inline-block", "table-cell", "table-caption", "inline-flex", "inline-grid":
		return true
	}
	return false
}

func (b *Box) setBorderBoxF(x, y, w, h float64) {
	b.Rect = image.Rect(
		int(math.Round(x)), int(math.Round(y)),
		int(math.Round(x+w)), int(math.Round(y+h)),
	)
	b.Content = image.Rect(
		b.Rect.Min.X+int(math.Round(b.Border[Left]+b.Padding[Left])),
		b.Rect.Min.Y+int(math.Round(b.Border[Top]+b.Padding[Top])),
		b.Rect.Max.X-int(math.Round(b.Border[Right]+b.Padding[Right])),
		b.Rect.Max.Y-int(math.Round(b.Border[Bottom]+b.Padding[Bottom])),
	)
}

// maxContentWidth returns the max-content width of a box (used for
// shrink-to-fit inline blocks).
func (c *layoutContext) maxContentWidth(b *Box) float64 {
	_, mx := b.contentSize(c.measurer)
	return mx
}

// textTokens splits a text run into inline items according to white-space.
func textTokens(text string, whiteSpace string) []string {
	preserve := whiteSpace == "pre" || whiteSpace == "pre-wrap" || whiteSpace == "break-spaces"
	if !preserve {
		text = collapseSpaces(text)
	}
	var out []string
	var cur strings.Builder
	flush := func() {
		if cur.Len() > 0 {
			out = append(out, cur.String())
			cur.Reset()
		}
	}
	for _, r := range text {
		if isSpace(r) {
			flush()
			out = append(out, " ")
			continue
		}
		cur.WriteRune(r)
	}
	flush()
	return out
}

// isBR reports whether n is a forced line break element.
func isBR(n *nodes.Node) bool {
	return n != nil && n.Type() == html.ElementNode && strings.EqualFold(n.Data(), "br")
}
