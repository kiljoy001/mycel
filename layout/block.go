package layout

import (
	"image"
	"math"
	"strings"

	"github.com/psilva261/mycel/nodes"
	"golang.org/x/net/html"
)

type layoutContext struct {
	measurer Measurer
	viewport image.Point
}

func (c *layoutContext) layoutRoot(b *Box, viewport image.Point) {
	c.layoutBlock(b, float64(viewport.X), 0, 0)
}

// layoutBlock lays out b as a block-level box inside a containing block of
// width cbW. The box is positioned relative to the returned origin (the
// caller translates it into place).
func (c *layoutContext) layoutBlock(b *Box, cbW float64, x, y int) float64 {
	if b == nil {
		return 0
	}
	b.Margin = [4]float64{}
	b.Padding = [4]float64{}
	b.Border = [4]float64{}
	if b.Node != nil && b.Node.Type() == html.DocumentNode {
		// The document box fills the viewport and has no margins.
		b.WidthSet, b.Width = true, cbW
	}
	resolveEdges(b, cbW)

	// Resolve the used width.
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

	// Inline formatting context: the box only contains inline-level children.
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
		} else if b.Style.HasMinHeight && contentH < b.Style.MinHeight {
			contentH = b.Style.MinHeight
		} else if b.Style.HasMaxHeight && b.Style.MaxHeight > 0 && contentH > b.Style.MaxHeight {
			contentH = b.Style.MaxHeight
		}
		if contentH < 0 {
			contentH = 0
		}
		b.setBorderBox(x, y, contentW+hEdges, contentH+b.borderHeight())
		b.translateContentOrigin()
		b.Fragments = []image.Rectangle{b.Rect}
		return float64(b.Rect.Dy())
	}

	// Block formatting context: stack in-flow children, collapsing adjoining
	// vertical margins.
	flowY := 0.0
	prevMargin := 0.0
	first := true
	for _, ch := range b.Children {
		if ch.isInlineLevel() {
			// Should have been wrapped into an anonymous block box.
			continue
		}
		abs := ch.Style.Position == "absolute" || ch.Style.Position == "fixed"
		if abs {
			c.layoutBlock(ch, contentW, 0, 0)
			// Position out of flow without advancing the cursor.
			dx := 0.0
			if v, ok := explicitLength(ch.Node, "left", contentW); ok {
				dx = v
			} else if v, ok := explicitLength(ch.Node, "right", contentW); ok {
				dx = contentW - float64(ch.Rect.Dx()) - v
			}
			dy := 0.0
			if v, ok := explicitLength(ch.Node, "top", 0); ok {
				dy = v
			}
			ch.translate(dxToInt(b, dx), dyToInt(b, flowY+dy))
			continue
		}
		c.layoutBlock(ch, contentW, 0, 0)
		gap := ch.Margin[Top]
		if !first {
			gap = collapseMargins(prevMargin, ch.Margin[Top])
		}
		flowY += gap
		ch.translate(b.Content.Min.X, b.Content.Min.Y+int(math.Round(flowY)))
		flowY += float64(ch.Rect.Dy())
		prevMargin = ch.Margin[Bottom]
		first = false
	}

	contentH := flowY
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
	b.setBorderBox(x, y, contentW+hEdges, contentH+b.borderHeight())
	// Children were positioned relative to (0,0); move them into the content
	// box now that it is known.
	b.translateContentOrigin()
	b.Fragments = []image.Rectangle{b.Rect}
	return float64(b.Rect.Dy())
}

// translateContentOrigin shifts children from the provisional (0,0) origin to
// the final content origin.
func (b *Box) translateContentOrigin() {
	dx := b.Content.Min.X
	dy := b.Content.Min.Y
	if dx == 0 && dy == 0 {
		return
	}
	for _, ch := range b.Children {
		ch.translate(dx, dy)
	}
}

func dxToInt(b *Box, v float64) int {
	return b.Content.Min.X + int(math.Round(v))
}

func dyToInt(b *Box, v float64) int {
	return b.Content.Min.Y + int(math.Round(v))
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
