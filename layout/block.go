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

type exclusion struct {
	top, bottom float64
	left, right float64
}

// exclusionSpace is the float exclusion space of a block formatting context.
type exclusionSpace struct {
	items []exclusion
}

func (e *exclusionSpace) at(y float64) (left, right float64) {
	if e == nil {
		return 0, 0
	}
	for _, it := range e.items {
		if y >= it.top && y < it.bottom {
			left += it.left
			right += it.right
		}
	}
	return left, right
}

func (e *exclusionSpace) add(it exclusion) {
	if e != nil {
		e.items = append(e.items, it)
	}
}

func (e *exclusionSpace) bottom() float64 {
	b := 0.0
	if e == nil {
		return 0
	}
	for _, it := range e.items {
		if it.bottom > b {
			b = it.bottom
		}
	}
	return b
}

// clearY moves y below the floats selected by clear.
func (e *exclusionSpace) clearY(y float64, clear string) float64 {
	if e == nil || clear == "" || clear == "none" {
		return y
	}
	for _, it := range e.items {
		use := false
		switch clear {
		case "both":
			use = true
		case "left":
			use = it.left > 0
		case "right":
			use = it.right > 0
		}
		if use && it.bottom > y {
			y = it.bottom
		}
	}
	return y
}

// nextY returns the next y at which the horizontal exclusions change.
func (e *exclusionSpace) nextY(y float64) float64 {
	if e == nil {
		return y
	}
	best := 0.0
	for _, it := range e.items {
		if it.bottom > y && (best == 0 || it.bottom < best) {
			best = it.bottom
		}
	}
	if best == 0 {
		return y
	}
	return best
}

type layoutContext struct {
	measurer   Measurer
	viewport   image.Point
	exclusions *exclusionSpace
	cbHeight   float64
}

// blockMetrics is the result of laying out one block box. Top and bottom are
// the struts that may collapse with the parent's margins.
type blockMetrics struct {
	borderH        float64
	top, bottom    marginStrut
	selfCollapsing bool
}

func (c *layoutContext) layoutRoot(b *Box, viewport image.Point) {
	c.exclusions = &exclusionSpace{}
	c.cbHeight = float64(viewport.Y)
	metrics := c.layoutBlock(b, float64(viewport.X), 0)
	c.place(b, 0, 0)
	// Margins of the root element do not collapse with the viewport, so the
	// exported top strut offsets the whole document.
	if v := metrics.top.value(); v != 0 {
		for _, ch := range b.Children {
			ch.translate(0, int(math.Round(v)))
		}
	}
	c.positionOutOfFlow(b, image.Rect(0, 0, viewport.X, viewport.Y))
	var markStatic func(*Box)
	markStatic = func(cur *Box) {
		if cur == nil {
			return
		}
		cur.Static = cur.Rect
		for _, ch := range cur.Children {
			markStatic(ch)
		}
	}
	markStatic(b)
	applySticky(b, image.Rect(0, 0, viewport.X, viewport.Y))
	applyTransforms(b)
}

// positionOutOfFlow places absolutely positioned boxes against their
// containing block (or the viewport for fixed positioning) after the normal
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
			if cb == nil {
				cbRect = viewport
			} else {
				cbRect = paddingBox(cb)
			}
			cbW := float64(cbRect.Dx())
			cbH := float64(cbRect.Dy())
			if cbH <= 0 {
				cbH = float64(viewport.Dy())
			}
			left, hasL := insetFor(ch, "left", cbW)
			right, hasR := insetFor(ch, "right", cbW)
			top, hasT := insetFor(ch, "top", cbH)
			bottom, hasB := insetFor(ch, "bottom", cbH)
			resolveEdges(ch, cbW)
			borderBox := ch.Node != nil && strings.EqualFold(strings.TrimSpace(ch.Node.Css("box-sizing")), "border-box")
			autoL := isAutoMargin(ch, "margin-left")
			autoR := isAutoMargin(ch, "margin-right")
			autoT := isAutoMargin(ch, "margin-top")
			autoB := isAutoMargin(ch, "margin-bottom")
			rtl := ch.Style.Direction == "rtl"
			orthogonal := cb != nil && cb.Node != nil && isVerticalWritingMode(cb.Node) && !isVerticalWritingMode(ch.Node)
			adjL, adjR, adjT, adjB := left, right, top, bottom
			if hasL && hasR && cbW-left-right < 0 {
				if rtl {
					adjL = cbW - right
				} else {
					adjR = cbW - left
				}
			}
			if hasT && hasB && cbH-top-bottom < 0 {
				adjB = cbH - top
			}

			// Keyword widths on absolutely positioned boxes resolve against
			// their intrinsic content.
			widthKeyword := ""
			if ch.Node != nil {
				for _, raw := range []string{ch.Node.Css("width"), ch.Node.Map.RawCss("width")} {
					low := strings.ToLower(strings.TrimSpace(raw))
					if strings.Contains(low, "min-content") || strings.Contains(low, "max-content") || strings.Contains(low, "fit-content") {
						widthKeyword = low
						break
					}
				}
			}
			if widthKeyword != "" {
				var w float64
				if strings.Contains(widthKeyword, "min-content") {
					w = c.minContentWidth(ch)
				} else if strings.Contains(widthKeyword, "max-content") {
					w = c.maxContentWidth(ch)
				} else {
					mw, xw := c.minContentWidth(ch), c.maxContentWidth(ch)
					if xw < mw {
						xw = mw
					}
					avail := cbW - adjL - adjR - ch.Margin[Left] - ch.Margin[Right] - ch.Padding[Left] - ch.Padding[Right] - ch.Border[Left] - ch.Border[Right]
					w = xw
					if avail >= 0 && w > avail {
						w = avail
					}
					if w < mw {
						w = mw
					}
				}
				if w < 0 {
					w = 0
				}
				if autoL || autoR {
					// keep shrink-to-fit with auto margins
				}
				ch.WidthSet, ch.Width = true, w
				ch.Style.WidthAuto = false
			} else if ch.Style.WidthAuto && (autoL || autoR) {
				mw := c.minContentWidth(ch)
				w := c.maxContentWidth(ch)
				if w < mw {
					w = mw
				}
				limit := cbW - adjL - adjR - ch.Margin[Left] - ch.Margin[Right] - ch.Padding[Left] - ch.Padding[Right] - ch.Border[Left] - ch.Border[Right]
				if hasL && hasR && limit >= 0 && w > limit {
					w = limit
					if w < mw {
						w = mw
					}
				}
				if w < 0 {
					w = 0
				}
				ch.WidthSet, ch.Width = true, w
			} else if ch.Style.WidthAuto && hasL && hasR {
				w := cbW - adjL - adjR - ch.Margin[Left] - ch.Margin[Right]
				if !borderBox {
					w -= ch.Padding[Left] + ch.Padding[Right] + ch.Border[Left] + ch.Border[Right]
				}
				if w < 0 {
					w = 0
				}
				ch.WidthSet, ch.Width = true, w
			} else if ch.Style.WidthAuto && !hasL && !hasR {
				available := cbW - ch.Margin[Left] - ch.Margin[Right] - ch.Padding[Left] - ch.Padding[Right] - ch.Border[Left] - ch.Border[Right]
				var w float64
				if isFlexDisplay(ch.Style.Display) {
					w = c.flexIntrinsicContentWidth(ch, cbH)
				} else {
					w = c.maxContentWidth(ch)
					if mw := c.minContentWidth(ch); w < mw {
						w = mw
					}
				}
				if available > 0 && w > available {
					w = available
				}
				if w < 0 {
					w = 0
				}
				ch.WidthSet, ch.Width = true, w
			}
			if ch.Style.HeightAuto && !(autoT || autoB) && hasT && hasB {
				h := cbH - adjT - adjB - ch.Margin[Top] - ch.Margin[Bottom]
				if !borderBox {
					h -= ch.Padding[Top] + ch.Padding[Bottom] + ch.Border[Top] + ch.Border[Bottom]
				}
				if h < 0 {
					h = 0
				}
				ch.HeightSet, ch.Height = true, h
			}
			resetGeometry(ch)
			prevCB := c.cbHeight
			c.cbHeight = cbH
			c.layoutBlock(ch, cbW, 0)
			c.cbHeight = prevCB
			c.place(ch, 0, 0)
			bw := ch.borderW - ch.Margin[Left] - ch.Margin[Right]
			bh := ch.borderH
			x, y := staticX, staticY
			justify, alignSelf := "", ""
			place := ""
			if ch.Node != nil {
				justify = strings.ToLower(strings.TrimSpace(ch.Node.Css("justify-self")))
				alignSelf = strings.ToLower(strings.TrimSpace(ch.Node.Css("align-self")))
				place = strings.ToLower(strings.TrimSpace(ch.Node.Css("place-self")))
			}
			if place != "" {
				if !isBoxAlignment(justify) && strings.Contains(place, "center") {
					justify = "center"
				}
				if !isBoxAlignment(alignSelf) && strings.Contains(place, "center") {
					alignSelf = "center"
				}
			}
			aligned := false
			if hasL && hasR && ((!autoL && !autoR) || orthogonal) && isBoxAlignment(justify) {
				imcb := cbW - adjL - adjR
				if imcb < 0 {
					imcb = 0
				}
				switch {
				case strings.HasSuffix(justify, "center"):
					if rtl {
						x = float64(cbRect.Max.X) - adjR - bw - (imcb-bw)/2
					} else {
						x = float64(cbRect.Min.X) + adjL + (imcb-bw)/2
					}
				case strings.HasSuffix(justify, "start"):
					if rtl {
						x = float64(cbRect.Max.X) - adjR - bw
					} else {
						x = float64(cbRect.Min.X) + adjL
					}
				case strings.HasSuffix(justify, "end"):
					if rtl {
						x = float64(cbRect.Min.X) + adjL
					} else {
						x = float64(cbRect.Max.X) - adjR - bw
					}
				}
				aligned = true
			}
			if !aligned {
				if (autoL || autoR) && (hasL || hasR) {
					free := cbW - adjL - adjR - bw
					if !autoL {
						free -= ch.Margin[Left]
					}
					if !autoR {
						free -= ch.Margin[Right]
					}
					ml, mr := ch.Margin[Left], ch.Margin[Right]
					switch {
					case autoL && autoR:
						if free < 0 {
							if rtl {
								mr = 0
								ml = free
							} else {
								ml = 0
								mr = free
							}
						} else {
							ml, mr = free/2, free/2
						}
					case autoL:
						ml = free
					case autoR:
						mr = free
					}
					if hasL {
						x = float64(cbRect.Min.X) + adjL + ml
					} else {
						x = float64(cbRect.Max.X) - adjR - bw - mr
					}
				} else if hasL {
					x = float64(cbRect.Min.X) + adjL + ch.Margin[Left]
				} else if hasR {
					x = float64(cbRect.Max.X) - bw - adjR - ch.Margin[Right]
				}
			}
			alignedY := false
			if hasT && hasB && ((!autoT && !autoB) || orthogonal) && isBoxAlignment(alignSelf) {
				imcb := cbH - adjT - adjB
				if imcb < 0 {
					imcb = 0
				}
				switch {
				case strings.HasSuffix(alignSelf, "center"):
					y = float64(cbRect.Min.Y) + adjT + (imcb-bh)/2
				case strings.HasSuffix(alignSelf, "start"):
					y = float64(cbRect.Min.Y) + adjT
				case strings.HasSuffix(alignSelf, "end"):
					y = float64(cbRect.Max.Y) - adjB - bh
				}
				alignedY = true
			}
			if !alignedY {
				if (autoT || autoB) && (hasT || hasB) {
					free := cbH - adjT - adjB - bh
					if !autoT {
						free -= ch.Margin[Top]
					}
					if !autoB {
						free -= ch.Margin[Bottom]
					}
					mt, mb := ch.Margin[Top], ch.Margin[Bottom]
					switch {
					case autoT && autoB:
						mt, mb = free/2, free/2
					case autoT:
						mt = free
					case autoB:
						mb = free
					}
					if hasT {
						y = float64(cbRect.Min.Y) + adjT + mt
					} else {
						y = float64(cbRect.Max.Y) - adjB - bh - mb
					}
				} else if hasT {
					y = float64(cbRect.Min.Y) + adjT + ch.Margin[Top]
				} else if hasB {
					y = float64(cbRect.Max.Y) - bh - adjB - ch.Margin[Bottom]
				}
			}
			ch.translate(int(math.Round(x))-ch.Rect.Min.X, int(math.Round(y))-ch.Rect.Min.Y)
			c.positionOutOfFlow(ch, viewport)
			continue
		}
		c.positionOutOfFlow(ch, viewport)
	}
}

// paddingBox returns the padding box of b. For inline boxes the padding box
// is the union of the fragments generated by the inline.
func paddingBox(b *Box) image.Rectangle {
	if b == nil {
		return image.Rectangle{}
	}
	if (b.Kind == Inline || b.Kind == Text) && len(b.Fragments) > 0 {
		r := b.Fragments[0]
		for _, f := range b.Fragments[1:] {
			r = r.Union(f)
		}
		return r
	}
	r := b.Rect
	// Border width includes horizontal margins in the box tree while the
	// origin is the border edge; remove the margins from the far edge only.
	r.Min.X += int(math.Ceil(b.Border[Left]))
	r.Min.Y += int(math.Ceil(b.Border[Top]))
	r.Max.X -= int(math.Ceil(b.Margin[Left] + b.Margin[Right] + b.Border[Right]))
	r.Max.Y -= int(math.Ceil(b.Border[Bottom]))
	if r.Max.X < r.Min.X {
		r.Max.X = r.Min.X
	}
	if r.Max.Y < r.Min.Y {
		r.Max.Y = r.Min.Y
	}
	return r
}

// insetFor resolves a physical inset, honouring logical inset properties and
// the inset shorthand.
func insetFor(b *Box, side string, cb float64) (float64, bool) {
	if b == nil || b.Node == nil {
		return 0, false
	}
	n := b.Node
	dir := b.Style.Direction
	var logical string
	switch side {
	case "left":
		if dir == "rtl" {
			logical = "inset-inline-end"
		} else {
			logical = "inset-inline-start"
		}
	case "right":
		if dir == "rtl" {
			logical = "inset-inline-start"
		} else {
			logical = "inset-inline-end"
		}
	case "top":
		logical = "inset-block-start"
	case "bottom":
		logical = "inset-block-end"
	}
	if logical != "" {
		if raw := strings.TrimSpace(n.Map.RawCss(logical)); raw != "" && !strings.EqualFold(raw, "auto") {
			if v, ok := explicitLength(n, logical, cb); ok {
				return v, true
			}
		}
	}
	if v, ok := explicitLength(n, side, cb); ok {
		return v, true
	}
	if raw := strings.TrimSpace(n.Css("inset")); raw != "" {
		parts := strings.Fields(raw)
		if len(parts) > 0 {
			var top, right, bottom, left string
			switch len(parts) {
			case 1:
				top, right, bottom, left = parts[0], parts[0], parts[0], parts[0]
			case 2:
				top, bottom = parts[0], parts[0]
				right, left = parts[1], parts[1]
			case 3:
				top, right, bottom, left = parts[0], parts[1], parts[2], parts[1]
			default:
				top, right, bottom, left = parts[0], parts[1], parts[2], parts[3]
			}
			val := map[string]string{"top": top, "right": right, "bottom": bottom, "left": left}[side]
			if val != "" && val != "auto" {
				if v, _, err := parseCSSLength(n, val); err == nil {
					return v, true
				}
			}
		}
	}
	return 0, false
}

// CreatesContainingBlock reports whether n establishes a containing block for
// absolutely and fixed positioned descendants.
func CreatesContainingBlock(n *nodes.Node) bool { return createsContainingBlock(n) }

// createsContainingBlock reports whether n establishes a containing block for
// absolutely and fixed positioned descendants.
func createsContainingBlock(n *nodes.Node) bool {
	if n == nil {
		return false
	}
	nonNone := func(prop string) bool {
		v := strings.ToLower(strings.TrimSpace(n.Css(prop)))
		return v != "" && v != "none"
	}
	if nonNone("transform") || nonNone("filter") || nonNone("backdrop-filter") || nonNone("perspective") {
		return true
	}
	contain := strings.ToLower(strings.TrimSpace(n.Css("contain")))
	if contain == "paint" || contain == "layout" || contain == "content" || contain == "strict" ||
		strings.Contains(contain, "paint") || strings.Contains(contain, "layout") {
		return true
	}
	wc := strings.ToLower(strings.TrimSpace(n.Css("will-change")))
	if strings.Contains(wc, "transform") || strings.Contains(wc, "filter") || strings.Contains(wc, "perspective") {
		return true
	}
	ct := strings.ToLower(strings.TrimSpace(n.Css("container-type")))
	return ct != "" && ct != "normal"
}

// containingBlockFor returns the containing block for an out-of-flow box.
// Absolutely positioned boxes use the nearest positioned or transform-like
// ancestor; fixed boxes use the viewport unless an ancestor establishes a
// containing block (transform, filter, contain, ...).
func (c *layoutContext) containingBlockFor(b *Box) *Box {
	fixed := b.Style.Position == "fixed"
	for p := b.Parent; p != nil; p = p.Parent {
		if p.Node != nil && createsContainingBlock(p.Node) {
			return p
		}
		if !fixed {
			switch p.Style.Position {
			case "relative", "absolute", "sticky":
				return p
			}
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
func (c *layoutContext) layoutBlock(b *Box, cbW, contentY float64) blockMetrics {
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
	if b.Style.WidthPctSet && cbW > 0 {
		w := b.Style.WidthPct * cbW
		if b.Node != nil && strings.EqualFold(strings.TrimSpace(b.Node.Css("box-sizing")), "border-box") {
			w -= b.Padding[Left] + b.Padding[Right] + b.Border[Left] + b.Border[Right]
		}
		if w < 0 {
			w = 0
		}
		b.WidthSet, b.Width = true, w
		b.Style.WidthAuto = false
	}
	tableBox := isTableBox(b)
	tableContentBox := false
	tableSpecH := 0.0
	tableHadHeight := false
	if tableBox {
		padW := b.Padding[Left] + b.Padding[Right] + b.Border[Left] + b.Border[Right]
		if b.Node != nil {
			if d, ok := b.Node.Map.Declarations["box-sizing"]; ok {
				tableContentBox = strings.EqualFold(strings.TrimSpace(d.Val), "content-box")
			}
		}
		specifiedBorderW := 0.0
		if !b.Style.WidthAuto && b.Style.Width > 0 {
			specifiedBorderW = b.Style.Width
			if tableContentBox {
				specifiedBorderW += padW
			}
		}
		minW := c.minContentWidth(b)
		usedBorderW := specifiedBorderW
		if minW+padW > usedBorderW {
			usedBorderW = minW + padW
		}
		b.WidthSet = true
		if tableContentBox {
			b.Width = usedBorderW - padW
		} else if b.Node != nil && strings.EqualFold(strings.TrimSpace(b.Node.Css("box-sizing")), "border-box") {
			b.Width = usedBorderW
		} else {
			b.Width = usedBorderW - padW
		}
		if b.Width < 0 {
			b.Width = 0
		}
		if !b.Style.HeightAuto && b.Style.Height > 0 {
			tableSpecH = b.Style.Height
			tableHadHeight = true
		}
		b.HeightSet, b.Height = false, 0
	}
	if b.Node != nil && b.IntrinsicRatio && b.IntrinsicW > 0 && b.IntrinsicH > 0 {
		ratio := b.IntrinsicH / b.IntrinsicW
		switch {
		case !b.WidthSet && !b.HeightSet:
			w, h := b.IntrinsicW, b.IntrinsicH
			if b.IntrinsicAutoFill {
				w = cbW - b.borderWidth()
				h = w * ratio
			}
			w, h = constrainReplacedSize(w, h, b.Style)
			b.WidthSet, b.Width = true, w
			b.HeightSet, b.Height = true, h
		case !b.WidthSet && b.HeightSet:
			b.WidthSet, b.Width = true, b.Height/ratio
		case b.Style.HeightAuto && b.WidthSet:
			if !b.Style.HeightAuto {
				break
			}
			b.HeightSet, b.Height = true, b.Width*ratio
		}
	}
	if b.Style.HeightStretch {
		if c.cbHeight > 0 {
			// Stretch sizing treats block margins as zero when the parent
			// has no corresponding content edge and is not a BFC.
			if b.Parent != nil && !isBFCRoot(b.Parent) {
				if b.Parent.Padding[Top]+b.Parent.Border[Top] == 0 && !hasBlockingSibling(b, true) {
					b.Margin[Top] = 0
				}
				if b.Parent.Padding[Bottom]+b.Parent.Border[Bottom] == 0 && !hasBlockingSibling(b, false) {
					b.Margin[Bottom] = 0
				}
			}
			h := c.cbHeight - b.Margin[Top] - b.Margin[Bottom] - b.Padding[Top] - b.Padding[Bottom] - b.Border[Top] - b.Border[Bottom]
			if h < 0 {
				h = 0
			}
			b.HeightSet, b.Height = true, h
		}
	}
	if b.Style.HeightPctSet && c.cbHeight > 0 {
		h := b.Style.HeightPct * c.cbHeight
		if b.Node != nil && strings.EqualFold(strings.TrimSpace(b.Node.Css("box-sizing")), "border-box") {
			h -= b.Padding[Top] + b.Padding[Bottom] + b.Border[Top] + b.Border[Bottom]
		}
		if h < 0 {
			h = 0
		}
		b.HeightSet, b.Height = true, h
	}

	hEdges := b.borderWidth()
	var contentW float64
	if b.WidthSet {
		contentW = b.Width
		if b.Node != nil && strings.EqualFold(strings.TrimSpace(b.Node.Css("box-sizing")), "border-box") {
			contentW -= b.Padding[Left] + b.Padding[Right] + b.Border[Left] + b.Border[Right]
		}
	} else if b.Node != nil && isReplaced(b.Node) && b.IntrinsicW > 0 {
		contentW = b.IntrinsicW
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

	if isFlexDisplay(b.Style.Display) {
		return c.layoutFlex(b, contentW, contentY, hEdges)
	}

	// Percentage heights of children resolve against this box's definite
	// content height, or become auto when it is auto.
	prevCBHeight := c.cbHeight
	definiteH := 0.0
	if b.HeightSet {
		definiteH = b.Height
	}
	if b.Node != nil && b.Node.Type() == html.DocumentNode {
		definiteH = float64(c.viewport.Y)
	}
	c.cbHeight = definiteH
	defer func() { c.cbHeight = prevCBHeight }()

	hasBlockChild := false
	for _, ch := range b.Children {
		if !ch.isInlineLevel() {
			hasBlockChild = true
			break
		}
	}

	if !hasBlockChild {
		usedH := c.layoutInline(b, contentW, contentY+b.Border[Top]+b.Padding[Top])
		contentH := usedH
		if b.Node != nil && isReplaced(b.Node) && b.IntrinsicH > 0 {
			contentH = b.IntrinsicH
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
			if b.Style.MinHeightPctSet && c.cbHeight > 0 {
				if h := b.Style.MinHeightPct * c.cbHeight; contentH < h {
					contentH = h
				}
			}
			if b.Style.HasMaxHeight && b.Style.MaxHeight > 0 && contentH > b.Style.MaxHeight {
				contentH = b.Style.MaxHeight
			}
			if b.Style.MaxHeightPctSet && c.cbHeight > 0 {
				if h := b.Style.MaxHeightPct * c.cbHeight; contentH > h {
					contentH = h
				}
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
		floating := ch.Style.Float == "left" || ch.Style.Float == "right"
		childContentY := contentY + flowY + ch.Border[Top] + ch.Padding[Top]
		shifted := false
		if !floating && !abs {
			// A block with an explicit width (or a BFC root) that does not fit
			// beside a float moves below it.
			resolveEdges(ch, contentW)
			required := 0.0
			if ch.WidthSet {
				required = ch.Width + ch.Padding[Left] + ch.Padding[Right] + ch.Border[Left] + ch.Border[Right]
			}
			if isBFCRoot(ch) && required > 0 {
				for {
					left, right := c.exclusions.at(contentY + flowY)
					avail := contentW - left - right
					if required == 0 || required <= avail || avail >= contentW {
						break
					}
					ny := c.exclusions.nextY(contentY + flowY)
					if ny <= contentY+flowY {
						break
					}
					flowY = ny - contentY
					shifted = true
				}
			}
		}
		if floating {
			left, right := c.exclusions.at(contentY + flowY)
			avail := contentW - left - right
			if avail < 0 {
				avail = 0
			}
			if !ch.WidthSet {
				w := c.maxContentWidth(ch)
				if w > avail {
					w = avail
				}
				ch.WidthSet = true
				ch.Width = w
			}
			c.layoutBlockIsolated(ch, contentW, childContentY)
			x := left
			if ch.Style.Float == "right" {
				x = contentW - right - ch.borderW
			}
			c.place(ch, x, flowY)
			leftIntr, rightIntr := ch.borderW+ch.Margin[Left]+ch.Margin[Right], 0.0
			if ch.Style.Float == "right" {
				leftIntr, rightIntr = 0, ch.borderW+ch.Margin[Left]+ch.Margin[Right]
			}
			c.exclusions.add(exclusion{
				top:    contentY + flowY,
				bottom: contentY + flowY + ch.borderH + ch.Margin[Top] + ch.Margin[Bottom],
				left:   leftIntr,
				right:  rightIntr,
			})
			continue
		}
		// Clearance for clear:left/right/both.
		clear := ""
		if ch.Node != nil {
			clear = strings.ToLower(strings.TrimSpace(ch.Node.Css("clear")))
		}
		cleared := false
		if clear != "" && clear != "none" {
			if ny := c.exclusions.clearY(contentY+flowY, clear); ny > contentY+flowY {
				flowY = ny - contentY
				cleared = true
			}
		}
		metrics := c.layoutBlockIsolated(ch, contentW, childContentY)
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
		if !firstPlaced && canCollapseTop && !cleared && !shifted {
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
		if b.Style.MinHeightPctSet && c.cbHeight > 0 {
			if h := b.Style.MinHeightPct * c.cbHeight; contentH < h {
				contentH = h
			}
		}
		if b.Style.HasMaxHeight && b.Style.MaxHeight > 0 && contentH > b.Style.MaxHeight {
			contentH = b.Style.MaxHeight
		}
		if b.Style.MaxHeightPctSet && c.cbHeight > 0 {
			if h := b.Style.MaxHeightPct * c.cbHeight; contentH > h {
				contentH = h
			}
		}
	}
	if bfcRoot {
		if fb := c.exclusions.bottom() - contentY; fb > contentH {
			contentH = fb
		}
	}
	if contentH < 0 {
		contentH = 0
	}

	if tableBox {
		padH := b.Padding[Top] + b.Padding[Bottom] + b.Border[Top] + b.Border[Bottom]
		specifiedBorderH := 0.0
		if tableHadHeight {
			if tableContentBox {
				specifiedBorderH = tableSpecH + padH
			} else {
				specifiedBorderH = tableSpecH
			}
		}
		usedBorderH := specifiedBorderH
		if contentH+padH > usedBorderH {
			usedBorderH = contentH + padH
		}
		contentH = usedBorderH - padH
		if contentH < 0 {
			contentH = 0
		}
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

// layoutBlockIsolated lays out a box that establishes its own formatting
// context, isolating its float exclusions from the parent.
func (c *layoutContext) layoutBlockIsolated(b *Box, cbW, contentY float64) blockMetrics {
	if b == nil || !isBFCRoot(b) {
		return c.layoutBlock(b, cbW, contentY)
	}
	saved := c.exclusions
	c.exclusions = &exclusionSpace{}
	m := c.layoutBlock(b, cbW, contentY)
	c.exclusions = saved
	return m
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
	if b != nil && (b.Kind == Replaced) && b.IntrinsicW > 0 {
		return b.IntrinsicW + b.Padding[Left] + b.Padding[Right] + b.Border[Left] + b.Border[Right]
	}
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

// applySticky adjusts sticky boxes for the current scroll offsets of their
// nearest scroll container. It runs top-down so nested sticky boxes see their
// ancestors' adjusted positions.
func applySticky(b *Box, viewport image.Rectangle) {
	if b == nil {
		return
	}
	if b.Style.Position == "sticky" {
		stickyAdjust(b, viewport)
	}
	for _, ch := range b.Children {
		applySticky(ch, viewport)
	}
}

func stickyAdjust(b *Box, viewport image.Rectangle) {
	scrollport := stickyScrollport(b)
	view := viewport
	if scrollport != nil {
		view = scrollport.Content
	}
	scrollY, scrollX := 0.0, 0.0
	if scrollport != nil && scrollport.Node != nil {
		scrollY = float64(scrollport.Node.ScrollTop)
		scrollX = float64(scrollport.Node.ScrollLeft)
	} else if b.Node != nil {
		if d := b.Node.OwnerDocument(); d != nil {
			for _, c := range d.Children {
				if c.Type() == html.ElementNode && strings.EqualFold(c.Data(), "html") {
					scrollY = float64(c.ScrollTop)
					scrollX = float64(c.ScrollLeft)
					break
				}
			}
		}
	}

	// The sticky view rectangle is the scrollport inset by the sticky box's
	// inset properties and shifted by the current scroll offset.
	vTop, hasT := insetFor(b, "top", float64(view.Dy()))
	vBottom, hasB := insetFor(b, "bottom", float64(view.Dy()))
	vLeft, hasL := insetFor(b, "left", float64(view.Dx()))
	vRight, hasR := insetFor(b, "right", float64(view.Dx()))
	if !hasT && !hasB && !hasL && !hasR {
		return
	}

	h := float64(b.Rect.Dy())
	w := float64(b.Rect.Dx())
	x0, y0 := float64(b.Rect.Min.X), float64(b.Rect.Min.Y)
	nx, ny := x0, y0

	// Vertical axis.
	if hasT {
		start := float64(view.Min.Y) + vTop + scrollY
		if hasB {
			end := float64(view.Max.Y) - vBottom + scrollY
			if end-start < h {
				// The effective end inset expands so the view rectangle is at
				// least as large as the box; the start side wins.
				end = start + h
			}
			ny = clampFloat(ny, start, end-h)
		} else if ny < start {
			ny = start
		}
	} else if hasB {
		end := float64(view.Max.Y) - vBottom + scrollY
		if ny+h > end {
			ny = end - h
		}
	}

	// Horizontal axis. In an RTL containing block the inline start is the
	// right edge, which decides the over-constrained case.
	rtlStart := b.Parent != nil && b.Parent.Style.Direction == "rtl"
	leftEdge := float64(view.Min.X) + vLeft + scrollX
	rightEdge := float64(view.Max.X) - vRight + scrollX
	switch {
	case hasL && hasR:
		if rightEdge-leftEdge < w {
			// The sticky view rectangle is narrower than the box: the start
			// side wins, and the effective end inset expands.
			if rtlStart {
				nx = rightEdge - w
			} else {
				nx = leftEdge
			}
		} else {
			nx = clampFloat(nx, leftEdge, rightEdge-w)
		}
	case hasL:
		if rtlStart {
			if nx > leftEdge {
				nx = leftEdge
			}
		} else if nx < leftEdge {
			nx = leftEdge
		}
	case hasR:
		if rtlStart {
			if nx < rightEdge-w {
				nx = rightEdge - w
			}
		} else if nx > rightEdge-w {
			nx = rightEdge - w
		}
	}

	// Keep the margin box inside the containing block's scrollable bounds.
	if b.Parent != nil {
		pc := containmentBounds(b.Parent)
		limTop := float64(pc.Min.Y) + b.Margin[Top]
		limBottom := float64(pc.Max.Y) - b.Margin[Bottom] - h
		limLeft := float64(pc.Min.X) + b.Margin[Left]
		limRight := float64(pc.Max.X) - b.Margin[Right] - w
		if limTop <= limBottom {
			ny = clampFloat(ny, limTop, limBottom)
		} else {
			ny = limTop
		}
		if limLeft <= limRight {
			nx = clampFloat(nx, limLeft, limRight)
		} else {
			nx = limLeft
		}
	}
	if nx != x0 || ny != y0 {
		b.translate(int(math.Round(nx-x0)), int(math.Round(ny-y0)))
	}
}

// hasBlockingSibling reports whether a sibling on the given side prevents the
// stretch margins from collapsing through the parent's content edge.
func hasBlockingSibling(b *Box, before bool) bool {
	if b == nil || b.Parent == nil {
		return false
	}
	kids := b.Parent.Children
	idx := -1
	for i, c := range kids {
		if c == b {
			idx = i
			break
		}
	}
	if idx < 0 {
		return false
	}
	blocks := func(c *Box) bool {
		if c == nil || c.Style.Position == "absolute" || c.Style.Position == "fixed" {
			return false
		}
		if c.Style.Float != "" && c.Style.Float != "none" {
			return false
		}
		if isBFCRoot(c) {
			return true
		}
		return c.Rect.Dy() > 0 || c.Margin[Top] != 0 || c.Margin[Bottom] != 0 ||
			c.Padding[Top] != 0 || c.Padding[Bottom] != 0 ||
			c.Border[Top] != 0 || c.Border[Bottom] != 0
	}
	if before {
		for i := 0; i < idx; i++ {
			if blocks(kids[i]) {
				return true
			}
		}
		return false
	}
	for i := idx + 1; i < len(kids); i++ {
		if blocks(kids[i]) {
			return true
		}
	}
	return false
}

func clampFloat(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// containmentBounds returns the content box of b extended by the scrollable
// overflow of its descendants.
func containmentBounds(b *Box) image.Rectangle {
	r := b.Content
	var walk func(*Box)
	walk = func(cur *Box) {
		for _, c := range cur.Children {
			if c == nil {
				continue
			}
			r = r.Union(c.Rect)
			walk(c)
		}
	}
	walk(b)
	return r
}

// stickyScrollport returns the nearest ancestor scrolling box.
func stickyScrollport(b *Box) *Box {
	for p := b.Parent; p != nil; p = p.Parent {
		if p.Style.Overflow != "" && p.Style.Overflow != "visible" {
			return p
		}
	}
	return nil
}

// constrainReplacedSize applies min/max constraints to a replaced element with
// an intrinsic aspect ratio, following CSS 2.1 section 10.4.
func constrainReplacedSize(w, h float64, st Style) (float64, float64) {
	hasMaxW := st.HasMaxWidth && st.MaxWidth > 0 && w > st.MaxWidth
	hasMaxH := st.HasMaxHeight && st.MaxHeight > 0 && h > st.MaxHeight
	hasMinW := st.HasMinWidth && w < st.MinWidth
	hasMinH := st.HasMinHeight && h < st.MinHeight
	clamp := func(v, lo, hi float64, hasLo, hasHi bool) float64 {
		if hasLo && v < lo {
			v = lo
		}
		if hasHi && hi > 0 && v > hi {
			v = hi
		}
		return v
	}
	if (hasMaxW && hasMinH) || (hasMinW && hasMaxH) {
		w = clamp(w, st.MinWidth, st.MaxWidth, st.HasMinWidth, st.HasMaxWidth)
		h = clamp(h, st.MinHeight, st.MaxHeight, st.HasMinHeight, st.HasMaxHeight)
		return w, h
	}
	if hasMaxW || hasMaxH {
		scale := math.Inf(1)
		if hasMaxW {
			scale = math.Min(scale, st.MaxWidth/w)
		}
		if hasMaxH {
			scale = math.Min(scale, st.MaxHeight/h)
		}
		if !math.IsInf(scale, 1) {
			w *= scale
			h *= scale
		}
		return w, h
	}
	if hasMinW || hasMinH {
		scale := 0.0
		if hasMinW {
			scale = math.Max(scale, st.MinWidth/w)
		}
		if hasMinH {
			scale = math.Max(scale, st.MinHeight/h)
		}
		w *= scale
		h *= scale
	}
	return w, h
}

// minContentWidth returns the width of the widest unbreakable content.
func (c *layoutContext) minContentWidth(b *Box) float64 {
	best := 0.0
	var walk func(*Box)
	walk = func(cur *Box) {
		if cur == nil {
			return
		}
		if cur != b && cur.WidthSet && !cur.Style.WidthAuto && !cur.Style.WidthPctSet {
			cand := cur.Width + cur.Padding[Left] + cur.Padding[Right] + cur.Border[Left] + cur.Border[Right]
			if cand > best {
				best = cand
			}
		}
		if cur.Kind == Text && cur.Node != nil {
			text := cur.Node.Data()
			curWord := 0.0
			for _, r := range text {
				if r == ' ' || r == '\t' || r == '\n' || r == '\r' {
					if curWord > best {
						best = curWord
					}
					curWord = 0
					continue
				}
				curWord += c.measurer.Advance(r, cur.Node)
			}
			if curWord > best {
				best = curWord
			}
			return
		}
		if cur.Kind == Replaced || cur.Kind == InlineBlock {
			if w := c.maxContentWidth(cur); w > best {
				best = w
			}
			return
		}
		for _, ch := range cur.Children {
			walk(ch)
		}
	}
	walk(b)
	return best
}

// flexIntrinsicContentWidth returns the max-content width of a row flex
// container, accounting for replaced items stretched to a definite height.
func (c *layoutContext) flexIntrinsicContentWidth(b *Box, definiteH float64) float64 {
	sum := 0.0
	gap := flexGap(b, true)
	for i, ch := range b.Children {
		if ch == nil || ch.Style.Position == "absolute" || ch.Style.Position == "fixed" {
			continue
		}
		if i > 0 {
			sum += gap
		}
		resolveEdges(ch, 0)
		outer := 0.0
		switch {
		case ch.Style.WidthAuto && ch.IntrinsicRatio && definiteH > 0:
			innerH := definiteH - ch.Margin[Top] - ch.Margin[Bottom] - ch.Padding[Top] - ch.Padding[Bottom] - ch.Border[Top] - ch.Border[Bottom]
			if innerH < 0 {
				innerH = 0
			}
			w := innerH * ch.IntrinsicW / ch.IntrinsicH
			outer = w + ch.Padding[Left] + ch.Padding[Right] + ch.Border[Left] + ch.Border[Right] + ch.Margin[Left] + ch.Margin[Right]
		case ch.WidthSet:
			outer = ch.Width + ch.Padding[Left] + ch.Padding[Right] + ch.Border[Left] + ch.Border[Right] + ch.Margin[Left] + ch.Margin[Right]
		case ch.IntrinsicRatio && definiteH > 0:
			innerH := definiteH - ch.Margin[Top] - ch.Margin[Bottom] - ch.Padding[Top] - ch.Padding[Bottom] - ch.Border[Top] - ch.Border[Bottom]
			if innerH < 0 {
				innerH = 0
			}
			w := innerH * ch.IntrinsicW / ch.IntrinsicH
			outer = w + ch.Padding[Left] + ch.Padding[Right] + ch.Border[Left] + ch.Border[Right] + ch.Margin[Left] + ch.Margin[Right]
		default:
			outer = c.maxContentWidth(ch) + ch.Padding[Left] + ch.Padding[Right] + ch.Border[Left] + ch.Border[Right] + ch.Margin[Left] + ch.Margin[Right]
		}
		sum += outer
	}
	return sum
}

// isTableBox reports whether b is laid out as a table.
func isTableBox(b *Box) bool {
	if b == nil {
		return false
	}
	if b.Style.Display == "table" {
		return true
	}
	return b.Node != nil && strings.EqualFold(b.Node.Data(), "table")
}

// isAutoMargin reports whether a computed margin side is auto.
func isAutoMargin(b *Box, prop string) bool {
	if b == nil || b.Node == nil {
		return false
	}
	return strings.EqualFold(strings.TrimSpace(b.Node.Map.RawCss(prop)), "auto")
}

// isBoxAlignment reports whether v is a box-alignment keyword the layout
// applies to absolutely positioned boxes.
func isBoxAlignment(v string) bool {
	switch v {
	case "center", "start", "end", "flex-start", "flex-end", "self-start", "self-end":
		return true
	}
	return false
}

// isVerticalWritingMode reports whether n uses a vertical writing mode.
func isVerticalWritingMode(n *nodes.Node) bool {
	if n == nil {
		return false
	}
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(n.Css("writing-mode"))), "vertical")
}
