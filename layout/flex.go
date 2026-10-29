package layout

import (
	"math"
	"strings"

	"github.com/psilva261/mycel/style"
)

func isFlexDisplay(d string) bool {
	return d == "flex" || d == "inline-flex"
}

// layoutFlex lays out a single-line flex container. It covers the fixed-size
// row/column cases; flexible items are handled by the legacy engine (see
// simpleFlexContainer).
func (c *layoutContext) layoutFlex(b *Box, contentW, contentY float64, hEdges float64) blockMetrics {
	dir := "row"
	if b.Node != nil {
		if v := strings.ToLower(strings.TrimSpace(b.Node.Css("flex-direction"))); v != "" {
			dir = v
		}
	}
	row := dir == "row" || dir == "row-reverse"
	reverse := strings.HasSuffix(dir, "-reverse")
	rtl := b.Style.Direction == "rtl"
	gap := flexGap(b, row)

	definiteH := 0.0
	if b.HeightSet {
		definiteH = b.Height
	}
	prevCB := c.cbHeight
	c.cbHeight = definiteH
	defer func() { c.cbHeight = prevCB }()

	type flexItem struct {
		box   *Box
		main  float64
		cross float64
	}
	var items []flexItem
	for _, ch := range b.Children {
		if ch == nil {
			continue
		}
		if ch.Style.Position == "absolute" || ch.Style.Position == "fixed" {
			continue
		}
		resolveEdges(ch, contentW)
		var main, cross float64
		if row {
			if ch.Style.WidthAuto && ch.IntrinsicRatio && definiteH > 0 {
				innerH := definiteH - ch.Margin[Top] - ch.Margin[Bottom] - ch.Padding[Top] - ch.Padding[Bottom] - ch.Border[Top] - ch.Border[Bottom]
				if innerH < 0 {
					innerH = 0
				}
				ch.WidthSet, ch.Width = true, innerH*ch.IntrinsicW/ch.IntrinsicH
				ch.HeightSet, ch.Height = true, innerH
			} else if !ch.WidthSet {
				if ch.IntrinsicRatio && definiteH > 0 {
					innerH := definiteH - ch.Margin[Top] - ch.Margin[Bottom] - ch.Padding[Top] - ch.Padding[Bottom] - ch.Border[Top] - ch.Border[Bottom]
					if innerH < 0 {
						innerH = 0
					}
					ch.WidthSet, ch.Width = true, innerH*ch.IntrinsicW/ch.IntrinsicH
					ch.HeightSet, ch.Height = true, innerH
				} else {
					ch.WidthSet, ch.Width = true, c.maxContentWidth(ch)
				}
			}
			if ch.Style.HeightAuto && definiteH > 0 {
				h := definiteH - ch.Padding[Top] - ch.Padding[Bottom] - ch.Border[Top] - ch.Border[Bottom] - ch.Margin[Top] - ch.Margin[Bottom]
				if h < 0 {
					h = 0
				}
				ch.HeightSet, ch.Height = true, h
			}
			c.layoutBlockIsolated(ch, contentW, contentY)
			main, cross = ch.borderW, ch.borderH
		} else {
			if !ch.WidthSet {
				w := contentW - ch.Margin[Left] - ch.Margin[Right] - ch.Padding[Left] - ch.Padding[Right] - ch.Border[Left] - ch.Border[Right]
				if w < 0 {
					w = 0
				}
				ch.WidthSet, ch.Width = true, w
			}
			c.layoutBlockIsolated(ch, contentW, contentY)
			main, cross = ch.borderH, ch.borderW
		}
		items = append(items, flexItem{box: ch, main: main, cross: cross})
	}

	total := 0.0
	crossMax := 0.0
	for i, it := range items {
		if i > 0 {
			total += gap
		}
		total += it.main
		if it.cross > crossMax {
			crossMax = it.cross
		}
	}
	contentH := crossMax
	if !row {
		contentH = total
	}
	if b.HeightSet {
		contentH = b.Height
	}

	startAtEnd := false
	cursor := 0.0
	if row {
		startAtEnd = (dir == "row" && rtl) || (dir == "row-reverse" && !rtl)
		if startAtEnd {
			cursor = contentW
		}
	} else {
		startAtEnd = reverse
		if startAtEnd {
			cursor = contentH
		}
	}

	for i, it := range items {
		align := flexAlign(b, it.box)
		var x, y float64
		if row {
			switch align {
			case "center":
				y = (contentH - it.cross) / 2
			case "end", "flex-end", "self-end":
				y = contentH - it.cross
			default:
				y = 0
			}
			if startAtEnd {
				cursor -= it.main
				x = cursor
			} else {
				x = cursor
				cursor += it.main
			}
		} else {
			switch align {
			case "center":
				x = (contentW - it.cross) / 2
			case "end", "flex-end", "self-end":
				x = contentW - it.cross
			default:
				if rtl {
					x = contentW - it.cross
				}
			}
			if startAtEnd {
				cursor -= it.main
				y = cursor
			} else {
				y = cursor
				cursor += it.main
			}
		}
		c.place(it.box, x, y)
		if i != len(items)-1 {
			if startAtEnd {
				cursor -= gap
			} else {
				cursor += gap
			}
		}
	}

	b.contentW = contentW + hEdges
	b.borderW = contentW + hEdges
	b.contentH = contentH
	b.borderH = contentH + b.borderHeight()
	return blockMetrics{
		borderH: b.borderH,
		top:     marginStrut{pos: math.Max(0, b.Margin[Top]), neg: math.Min(0, b.Margin[Top])},
		bottom:  marginStrut{pos: math.Max(0, b.Margin[Bottom]), neg: math.Min(0, b.Margin[Bottom])},
	}
}

func flexAlign(container, item *Box) string {
	if item != nil && item.Node != nil {
		if v := strings.ToLower(strings.TrimSpace(item.Node.Css("align-self"))); v != "" && v != "auto" {
			return v
		}
	}
	if container != nil && container.Node != nil {
		if v := strings.ToLower(strings.TrimSpace(container.Node.Css("align-items"))); v != "" {
			return v
		}
	}
	return "stretch"
}

func flexGap(b *Box, row bool) float64 {
	if b == nil || b.Node == nil {
		return 0
	}
	prop := "row-gap"
	if row {
		prop = "column-gap"
	}
	raw := strings.TrimSpace(b.Node.Css(prop))
	if raw == "" || strings.EqualFold(raw, "normal") || strings.EqualFold(raw, "auto") {
		raw = strings.TrimSpace(b.Node.Css("gap"))
		if raw != "" {
			parts := strings.Fields(raw)
			if len(parts) > 0 {
				if row && len(parts) > 1 {
					raw = parts[1]
				} else {
					raw = parts[0]
				}
			}
		}
	}
	if raw == "" {
		return 0
	}
	if f, _, err := style.ParseLength(&b.Node.Map, raw); err == nil {
		return f
	}
	return 0
}
