package layout

import (
	"image"
	"math"
	"strings"

	"github.com/psilva261/mycel/nodes"
)

// inlineItem is one atomic piece placed into a line box.
type inlineItem struct {
	box      *Box
	text     string
	width    float64
	height   float64
	lineH    float64
	ascent   float64
	fragH    float64
	fragOff  float64
	valign   string
	isSpace  bool
	hardBR   bool
	owners   []*Box // inline ancestors, innermost last (includes text box)
	fragment bool   // whether this item produces a fragment for its box
}

// collectInline flattens an inline formatting context rooted at b into items.
func (c *layoutContext) collectInline(b *Box, avail float64, owners []*Box, out *[]inlineItem) {
	for _, ch := range b.Children {
		if ch == nil {
			continue
		}
		switch ch.Kind {
		case Text:
			lh := c.measurer.LineHeight(ch.Node)
			ascentFont := c.measurer.Ascent(ch.Node)
			for _, tok := range textTokens(ch.Text, b.Style.WhiteSpace) {
				w, h := c.measurer.Measure(tok, ch.Node)
				if lh <= 0 {
					lh = h
				}
				leading := (lh - h) / 2
				*out = append(*out, inlineItem{
					box:      ch,
					text:     tok,
					width:    w,
					height:   lh,
					lineH:    lh,
					ascent:   leading + ascentFont,
					fragH:    h,
					fragOff:  leading,
					valign:   b.Style.VerticalAlign,
					isSpace:  tok == " ",
					owners:   append(append([]*Box(nil), owners...), ch),
					fragment: true,
				})
			}
		case Inline:
			resolveEdges(ch, avail)
			next := append(append([]*Box(nil), owners...), ch)
			c.collectInline(ch, avail, next, out)
		case InlineBlock, Replaced:
			resolveEdges(ch, avail)
			if ch.Kind == Replaced {
				w := ch.IntrinsicW + ch.Margin[Left] + ch.Margin[Right]
				h := ch.IntrinsicH + ch.Margin[Top] + ch.Margin[Bottom]
				lh := h
				if lh <= 0 {
					lh = c.measurer.LineHeight(ch.Node)
				}
				va := ch.Style.VerticalAlign
				if va == "" {
					va = "baseline"
				}
				*out = append(*out, inlineItem{
					box: ch, width: w, height: h, lineH: lh,
					ascent: h, fragH: h, valign: va,
					owners:   append(append([]*Box(nil), owners...), ch),
					fragment: true,
				})
				continue
			}
			// Shrink-to-fit inline-block.
			maxW := c.maxContentWidth(ch)
			w := maxW
			if avail > 0 && w > avail {
				w = avail
			}
			for i := range ch.Margin {
				ch.Margin[i] = 0
			}
			ch.WidthSet = true
			ch.Width = w
			c.layoutBlock(ch, w)
			c.place(ch, 0, 0)
			bw := ch.borderW
			bh := ch.borderH
			lh := bh
			va := ch.Style.VerticalAlign
			if va == "" {
				va = "baseline"
			}
			*out = append(*out, inlineItem{
				box: ch, width: bw, height: bh, lineH: lh,
				ascent: bh, fragH: bh, valign: va,
				owners:   append(append([]*Box(nil), owners...), ch),
				fragment: true,
			})
		default:
			if isBR(ch.Node) {
				*out = append(*out, inlineItem{hardBR: true})
				continue
			}
			// Inline children of an inline formatting context that are not
			// typed as inline (e.g. a block box inside an inline box) are
			// treated as inline-block for now.
			resolveEdges(ch, avail)
			maxW := c.maxContentWidth(ch)
			w := maxW
			if avail > 0 && w > avail {
				w = avail
			}
			ch.WidthSet = true
			ch.Width = w
			c.layoutBlock(ch, w)
			c.place(ch, 0, 0)
			bh := float64(ch.Rect.Dy())
			*out = append(*out, inlineItem{
				box: ch, width: float64(ch.Rect.Dx()), height: bh, lineH: bh,
				ascent: bh, fragH: bh, valign: ch.Style.VerticalAlign,
				owners:   append(append([]*Box(nil), owners...), ch),
				fragment: true,
			})
		}
	}
}

// layoutInline lays out b's inline content, returning the used height.
func (c *layoutContext) layoutInline(b *Box, width float64) float64 {
	var items []inlineItem
	c.collectInline(b, width, nil, &items)
	if len(items) == 0 {
		return 0
	}
	nowrap := b.Style.WhiteSpace == "nowrap" || b.Style.WhiteSpace == "pre"
	align := b.Style.TextAlign

	type placedItem struct {
		idx  int
		rect image.Rectangle
	}
	var line []placedItem
	lineW := 0.0
	lineH := 0.0
	y := 0.0

	// Line strut: the containing block's own font and line-height contribute
	// to every line box.
	strutH := 0.0
	strutAscent := 0.0
	if metricsNode := inlineMetricsNode(b); metricsNode != nil {
		strutH = c.measurer.LineHeight(metricsNode)
		_, fontH := c.measurer.Measure("x", metricsNode)
		strutAscent = c.measurer.Ascent(metricsNode) + (strutH-fontH)/2
	}

	flush := func(last bool) {
		if len(line) == 0 {
			return
		}
		// Trailing collapsible spaces do not contribute to line width.
		for len(line) > 0 && items[line[len(line)-1].idx].isSpace {
			lineW -= items[line[len(line)-1].idx].width
			line = line[:len(line)-1]
		}
		if len(line) == 0 {
			lineH = 0
			return
		}
		lineAscent := strutAscent
		lineDescent := strutH - strutAscent
		for _, pi := range line {
			it := &items[pi.idx]
			if it.isSpace {
				continue
			}
			switch it.valign {
			case "top", "bottom", "middle", "text-top", "text-bottom":
				// Handled after the line height is known.
			default:
				if it.ascent > lineAscent {
					lineAscent = it.ascent
				}
				if d := it.height - it.ascent; d > lineDescent {
					lineDescent = d
				}
			}
		}
		if lineAscent < 0 {
			lineAscent = 0
		}
		if lineDescent < 0 {
			lineDescent = 0
		}
		lineH = lineAscent + lineDescent
		if lineH <= 0 {
			lineH = 16
		}
		baseline := y + lineAscent

		offset := 0.0
		if width > 0 {
			switch align {
			case "center":
				offset = (width - lineW) / 2
			case "right", "end":
				offset = width - lineW
			}
		}
		if offset < 0 {
			offset = 0
		}
		x := offset
		lineTop := y
		ownerUnion := make(map[*Box]image.Rectangle)
		for _, pi := range line {
			it := &items[pi.idx]
			top := baseline - it.ascent
			switch it.valign {
			case "middle":
				top = baseline - it.height/2
			case "top", "text-top":
				top = lineTop
			case "bottom", "text-bottom":
				top = lineTop + lineH - it.height
			case "sub":
				top = baseline - it.ascent + it.height*0.2
			case "super":
				top = baseline - it.ascent - it.height*0.4
			}
			fragTop := top + it.fragOff
			r := image.Rect(
				int(math.Round(x)), int(math.Round(fragTop)),
				int(math.Round(x+it.width)), int(math.Round(fragTop+it.fragH)),
			)
			if it.fragment && it.box != nil {
				switch it.box.Kind {
				case Replaced:
					it.box.Rect = r
					it.box.Content = r
					it.box.Fragments = []image.Rectangle{r}
					it.box.Ascent = it.fragH
					it.box.translate(0, 0)
				case InlineBlock, Block, Inline:
					if it.box.Kind != Inline {
						dx := r.Min.X - it.box.Rect.Min.X
						dy := int(math.Round(top)) - it.box.Rect.Min.Y
						it.box.translate(dx, dy)
					}
					it.box.Fragments = append(it.box.Fragments, r)
				default:
					it.box.Fragments = append(it.box.Fragments, r)
				}
			}
			for _, ow := range it.owners {
				if ow == it.box {
					continue
				}
				if u, ok := ownerUnion[ow]; ok {
					ownerUnion[ow] = u.Union(r)
				} else {
					ownerUnion[ow] = r
				}
			}
			x += it.width
		}
		for ow, r := range ownerUnion {
			ow.Fragments = append(ow.Fragments, r)
			if ow.Ascent == 0 {
				ow.Ascent = float64(r.Min.Y)
			}
		}
		y += lineH
		line = line[:0]
		lineW = 0
		lineH = 0
	}

	for i := range items {
		it := &items[i]
		if it.hardBR {
			flush(false)
			continue
		}
		if it.isSpace && len(line) == 0 {
			continue
		}
		if !nowrap && len(line) > 0 && width > 0 && lineW+it.width > width && !it.isSpace {
			flush(false)
			if it.isSpace {
				continue
			}
		}
		line = append(line, placedItem{idx: i})
		lineW += it.width
		if it.lineH > lineH {
			lineH = it.lineH
		}
	}
	flush(true)

	// Merge adjacent fragments on the same line.
	var merge func(*Box)
	merge = func(bx *Box) {
		bx.Fragments = mergeFragments(bx.Fragments)
		for _, ch := range bx.Children {
			merge(ch)
		}
	}
	merge(b)
	finalizeInlineGeometry(b)
	return y
}

// mergeFragments coalesces horizontally adjacent fragments on the same line.
func mergeFragments(rs []image.Rectangle) []image.Rectangle {
	if len(rs) < 2 {
		return rs
	}
	out := make([]image.Rectangle, 0, len(rs))
	for _, r := range rs {
		if n := len(out); n > 0 {
			last := out[n-1]
			if last.Min.Y == r.Min.Y && last.Max.Y == r.Max.Y && last.Max.X == r.Min.X {
				out[n-1] = last.Union(r)
				continue
			}
		}
		out = append(out, r)
	}
	return out
}

// fragmentsFor returns the layout fragments of n, if any.
func fragmentsFor(n *nodes.Node) []image.Rectangle {
	if n == nil {
		return nil
	}
	return n.LayoutFragments
}

// textRectsForRange returns the intersection of n's text fragments with the
// given character range. It is used by Range.getClientRects.
func textRectsForRange(n *nodes.Node, start, end int) []image.Rectangle {
	if n == nil || len(n.LayoutFragments) == 0 {
		return nil
	}
	runes := []rune(n.Data())
	if start < 0 {
		start = 0
	}
	if end > len(runes) {
		end = len(runes)
	}
	if start >= end {
		return nil
	}
	total := len(runes)
	var out []image.Rectangle
	for _, r := range n.LayoutFragments {
		w := float64(r.Dx())
		_ = w
		// Distribute the fragment's width across the characters on that line.
		// Without per-character advances we approximate proportionally to the
		// full text length.
		x0 := r.Min.X + int(math.Round(float64(r.Dx())*float64(start)/float64(total)))
		x1 := r.Min.X + int(math.Round(float64(r.Dx())*float64(end)/float64(total)))
		if x1 <= x0 {
			continue
		}
		out = append(out, image.Rect(x0, r.Min.Y, x1, r.Max.Y))
	}
	return out
}

func trimTrailingSpace(s string) string { return strings.TrimRight(s, " \t\n\r\f") }

// finalizeInlineGeometry derives border/content boxes for inline boxes from
// their line fragments.
func finalizeInlineGeometry(b *Box) {
	for _, ch := range b.Children {
		finalizeInlineGeometry(ch)
	}
	if b.Kind != Inline && b.Kind != Text {
		return
	}
	if len(b.Fragments) == 0 {
		return
	}
	b.Rect = unionRects(b.Fragments)
	insetL := int(math.Round(b.Padding[Left] + b.Border[Left]))
	insetT := int(math.Round(b.Padding[Top] + b.Border[Top]))
	insetR := int(math.Round(b.Padding[Right] + b.Border[Right]))
	insetB := int(math.Round(b.Padding[Bottom] + b.Border[Bottom]))
	b.Content = image.Rect(b.Rect.Min.X+insetL, b.Rect.Min.Y+insetT, b.Rect.Max.X-insetR, b.Rect.Max.Y-insetB)
}

// inlineMetricsNode returns the node that supplies the line strut metrics for
// an inline formatting context.
func inlineMetricsNode(b *Box) *nodes.Node {
	if b == nil {
		return nil
	}
	if b.Node != nil {
		return b.Node
	}
	return b.MetricsNode
}
