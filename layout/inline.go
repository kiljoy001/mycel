package layout

import (
	"image"
	"math"
	"sort"
	"strconv"
	"strings"

	"github.com/psilva261/mycel/nodes"
	"golang.org/x/text/unicode/bidi"
)

// inlineTokenKind classifies an entry in the flattened inline stream.
type inlineTokenKind uint8

const (
	tokWord inlineTokenKind = iota
	tokSpace
	tokAtomic
	tokBreak
)

// inlineToken is one unit of the inline stream: a word (with per-rune
// advances), a run of spaces, an atomic inline (replaced/inline-block), or a
// forced line break.
type inlineToken struct {
	kind      inlineTokenKind
	box       *Box
	runes     []rune
	widths    []float64
	width     float64
	lineH     float64
	ascent    float64
	fragH     float64
	fragOff   float64
	valign    string
	owners    []*Box
	atomicW   float64
	atomicH   float64
	breakable bool
}

// textStyle holds the inline formatting properties of a text run.
type textStyle struct {
	whiteSpace    string
	breakAny      bool
	overflowBreak bool
	letterSpacing float64
	wordSpacing   float64
	direction     string
}

func (c *layoutContext) collectInline(b *Box, avail float64, owners []*Box, out *[]inlineToken) {
	for _, ch := range b.Children {
		if ch == nil {
			continue
		}
		switch ch.Kind {
		case Text:
			ts := textStyleFor(ch.Node, b)
			appendTextTokens(c, ch, ts, owners, out)
		case Inline:
			resolveEdges(ch, avail)
			next := append(append([]*Box(nil), owners...), ch)
			c.collectInline(ch, avail, next, out)
		case InlineBlock, Replaced:
			resolveEdges(ch, avail)
			va := ch.Style.VerticalAlign
			if va == "" {
				va = "baseline"
			}
			if ch.Kind == Replaced && (ch.WidthSet || ch.Style.WidthPctSet || ch.HeightSet || ch.Style.HeightPctSet) {
				c.layoutBlockIsolated(ch, avail, 0)
				bh := ch.borderH
				*out = append(*out, inlineToken{
					kind: tokAtomic, box: ch, atomicW: ch.borderW, atomicH: bh,
					lineH: bh, ascent: bh, fragH: bh, valign: va,
					owners: append(append([]*Box(nil), owners...), ch),
				})
				continue
			}
			if ch.Kind == Replaced {
				w := ch.IntrinsicW + ch.Margin[Left] + ch.Margin[Right]
				h := ch.IntrinsicH + ch.Margin[Top] + ch.Margin[Bottom]
				lh := h
				if lh <= 0 {
					lh = c.measurer.LineHeight(ch.Node)
				}
				*out = append(*out, inlineToken{
					kind: tokAtomic, box: ch, atomicW: w, atomicH: h,
					lineH: lh, ascent: h, fragH: h, valign: va,
					owners: append(append([]*Box(nil), owners...), ch),
				})
				continue
			}
			w := 0.0
			if ch.WidthSet {
				w = ch.Width
				if ch.Node != nil && strings.EqualFold(strings.TrimSpace(ch.Node.Css("box-sizing")), "border-box") {
					w -= ch.Padding[Left] + ch.Padding[Right] + ch.Border[Left] + ch.Border[Right]
					if w < 0 {
						w = 0
					}
				}
			} else {
				w = c.maxContentWidth(ch)
				if avail > 0 && w > avail {
					w = avail
				}
				ch.WidthSet = true
			}
			ch.Width = w
			c.layoutBlockIsolated(ch, w, 0)
			c.place(ch, 0, 0)
			bw := ch.borderW
			bh := ch.borderH
			*out = append(*out, inlineToken{
				kind: tokAtomic, box: ch, atomicW: bw, atomicH: bh,
				lineH: bh, ascent: bh, fragH: bh, valign: va,
				owners: append(append([]*Box(nil), owners...), ch),
			})
		default:
			if isBR(ch.Node) {
				*out = append(*out, inlineToken{kind: tokBreak})
				continue
			}
			resolveEdges(ch, avail)
			maxW := c.maxContentWidth(ch)
			w := maxW
			if avail > 0 && w > avail {
				w = avail
			}
			ch.WidthSet = true
			ch.Width = w
			c.layoutBlockIsolated(ch, w, 0)
			c.place(ch, 0, 0)
			bh := ch.borderH
			*out = append(*out, inlineToken{
				kind: tokAtomic, box: ch, atomicW: ch.borderW, atomicH: bh,
				lineH: bh, ascent: bh, fragH: bh, valign: ch.Style.VerticalAlign,
				owners: append(append([]*Box(nil), owners...), ch),
			})
		}
	}
}

func textStyleFor(n *nodes.Node, parent *Box) textStyle {
	ts := textStyle{}
	if parent != nil {
		ts.whiteSpace = parent.Style.WhiteSpace
		ts.letterSpacing = parent.Style.LetterSpacing
		ts.wordSpacing = parent.Style.WordSpacing
		ts.direction = parent.Style.Direction
		switch parent.Style.WordBreak {
		case "break-all", "break-word":
			ts.breakAny = true
		}
		switch parent.Style.OverflowWrap {
		case "break-word", "anywhere":
			ts.overflowBreak = true
		}
	}
	if n != nil {
		if ws := strings.ToLower(strings.TrimSpace(n.Css("white-space"))); ws != "" {
			ts.whiteSpace = ws
		}
	}
	return ts
}

func cssPx(n *nodes.Node, prop string) float64 {
	if n == nil {
		return 0
	}
	raw := strings.TrimSpace(n.Css(prop))
	if raw == "" || raw == "normal" {
		return 0
	}
	if f, _, err := parseCSSLength(n, raw); err == nil {
		return f
	}
	return 0
}

// appendTextTokens splits a text node into word/space tokens with per-rune
// advances.
func appendTextTokens(c *layoutContext, ch *Box, ts textStyle, owners []*Box, out *[]inlineToken) {
	preserve := ts.whiteSpace == "pre" || ts.whiteSpace == "pre-wrap" || ts.whiteSpace == "break-spaces"
	hardBreaks := preserve || ts.whiteSpace == "pre-line"
	text := ch.Text
	if !preserve {
		text = collapseSpaces(text)
	}
	lh := c.measurer.LineHeight(ch.Node)
	ascentFont := c.measurer.Ascent(ch.Node)
	_, fontH := c.measurer.Measure("x", ch.Node)
	if lh <= 0 {
		lh = fontH
	}
	leading := (lh - fontH) / 2
	allOwners := append(append([]*Box(nil), owners...), ch)
	emit := func(kind inlineTokenKind, runes []rune) {
		if len(runes) == 0 {
			return
		}
		base := bidi.LeftToRight
		if ts.direction == "rtl" {
			base = bidi.RightToLeft
		}
		runes = visualOrderRunes(runes, base)
		widths := make([]float64, len(runes))
		w := 0.0
		for i, r := range runes {
			widths[i] = c.measurer.Advance(r, ch.Node) + ts.letterSpacing
			if r == ' ' {
				widths[i] += ts.wordSpacing
			}
			w += widths[i]
		}
		*out = append(*out, inlineToken{
			kind: kind, box: ch, runes: runes, widths: widths, width: w,
			lineH: lh, ascent: leading + ascentFont, fragH: fontH, fragOff: leading,
			valign: "baseline", owners: allOwners, breakable: ts.breakAny || ts.overflowBreak,
		})
	}
	var word []rune
	var space []rune
	flushWord := func() {
		if len(word) == 0 {
			return
		}
		if ts.breakAny {
			for _, r := range word {
				emit(tokWord, []rune{r})
			}
		} else {
			emit(tokWord, append([]rune(nil), word...))
		}
		word = word[:0]
	}
	flushSpace := func() {
		if len(space) == 0 {
			return
		}
		emit(tokSpace, append([]rune(nil), space...))
		space = space[:0]
	}
	for _, r := range text {
		if r == '\n' && hardBreaks {
			flushWord()
			flushSpace()
			*out = append(*out, inlineToken{kind: tokBreak})
			continue
		}
		if isSpace(r) && r != '\n' {
			flushWord()
			if preserve || len(space) == 0 {
				space = append(space, r)
			}
			continue
		}
		flushSpace()
		word = append(word, r)
	}
	flushWord()
	flushSpace()
}

// layoutInline lays out b's inline content and returns the used height.
func (c *layoutContext) layoutInline(b *Box, width, contentY float64) float64 {
	var tokens []inlineToken
	c.collectInline(b, width, nil, &tokens)
	if len(tokens) == 0 {
		return 0
	}

	metricsNode := inlineMetricsNode(b)
	strutH, strutAscent := 0.0, 0.0
	if metricsNode != nil {
		strutH = c.measurer.LineHeight(metricsNode)
		_, fontH := c.measurer.Measure("x", metricsNode)
		strutAscent = c.measurer.Ascent(metricsNode) + (strutH-fontH)/2
	}

	whiteSpace := b.Style.WhiteSpace
	nowrap := whiteSpace == "nowrap" || whiteSpace == "pre"
	preserveSpaces := whiteSpace == "pre" || whiteSpace == "pre-wrap" || whiteSpace == "break-spaces"
	align := b.Style.TextAlign
	rtl := b.Style.Direction == "rtl"
	if rtl && (align == "" || align == "start") {
		align = "right"
	}
	indent := c.textIndent(b, width)

	type piece struct {
		tok        int
		start, end int
		x, w       float64
	}
	var pieces []piece
	var atomics []int
	var atomX []float64
	lineW := 0.0
	lineStart := true
	x := 0.0
	firstLine := true
	y := 0.0
	avail := func(yy float64) (float64, float64) {
		left, right := 0.0, 0.0
		if c.exclusions != nil {
			left, right = c.exclusions.at(contentY + yy)
		}
		a := width - left - right
		extra := left
		if firstLine {
			a -= indent
			extra += indent
		}
		if a < 0 {
			a = 0
		}
		return a, extra
	}

	flush := func() {
		if !preserveSpaces {
			// Collapsible trailing spaces do not contribute to the line.
			for len(pieces) > 0 {
				last := pieces[len(pieces)-1]
				if tokens[last.tok].kind != tokSpace {
					break
				}
				lineW -= last.w
				x -= last.w
				pieces = pieces[:len(pieces)-1]
			}
		}
		if len(pieces) == 0 && len(atomics) == 0 {
			return
		}
		lineAscent := strutAscent
		lineDescent := strutH - strutAscent
		for _, p := range pieces {
			tk := &tokens[p.tok]
			switch tk.valign {
			case "top", "bottom", "middle", "text-top", "text-bottom":
			default:
				if tk.ascent > lineAscent {
					lineAscent = tk.ascent
				}
				if d := tk.lineH - tk.ascent; d > lineDescent {
					lineDescent = d
				}
			}
		}
		for _, ai := range atomics {
			tk := &tokens[ai]
			switch tk.valign {
			case "top", "bottom", "middle", "text-top", "text-bottom":
			default:
				if tk.ascent > lineAscent {
					lineAscent = tk.ascent
				}
				if d := tk.lineH - tk.ascent; d > lineDescent {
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
		lineH := lineAscent + lineDescent
		if lineH <= 0 {
			lineH = 16
		}
		lineAvail, lineIndent := avail(y)
		offset := lineIndent
		if width > 0 {
			switch align {
			case "center":
				offset += (lineAvail - lineW) / 2
			case "right", "end":
				offset += lineAvail - lineW
			}
		}
		if offset < 0 {
			offset = 0
		}
		baseline := y + lineAscent
		type frag struct {
			box    *Box
			owners []*Box
			r      image.Rectangle
		}
		var frags []frag
		cum := 0.0
		for _, p := range pieces {
			tk := &tokens[p.tok]
			top := baseline - tk.ascent
			fragTop := top + tk.fragOff
			px := p.x
			if rtl {
				px = lineW - cum - p.w
			}
			cum += p.w
			r := image.Rect(
				int(math.Round(offset+px)), int(math.Round(fragTop)),
				int(math.Round(offset+px+p.w)), int(math.Round(fragTop+tk.fragH)),
			)
			frags = append(frags, frag{box: tk.box, owners: tk.owners, r: r})
		}
		atomCum := 0.0
		for k, ai := range atomics {
			tk := &tokens[ai]
			top := baseline - tk.ascent
			switch tk.valign {
			case "middle":
				top = baseline - tk.atomicH/2
			case "top", "text-top":
				top = y
			case "bottom", "text-bottom":
				top = y + lineH - tk.atomicH
			}
			ax := atomX[k]
			if rtl {
				ax = lineW - atomCum - tk.atomicW
			}
			atomCum += tk.atomicW
			r := image.Rect(
				int(math.Round(offset+ax)), int(math.Round(top)),
				int(math.Round(offset+ax+tk.atomicW)), int(math.Round(top+tk.atomicH)),
			)
			if tk.box != nil {
				if tk.box.Kind == Replaced {
					tk.box.Rect = r
					tk.box.Content = r
					tk.box.Fragments = []image.Rectangle{r}
				} else {
					dx := r.Min.X - tk.box.Rect.Min.X
					dy := int(math.Round(top)) - tk.box.Rect.Min.Y
					tk.box.translate(dx, dy)
				}
			}
			frags = append(frags, frag{box: tk.box, owners: tk.owners, r: r})
		}
		sort.SliceStable(frags, func(i, j int) bool { return frags[i].r.Min.X < frags[j].r.Min.X })
		for _, f := range frags {
			if f.box == nil {
				continue
			}
			f.box.Fragments = append(f.box.Fragments, f.r)
			for _, ow := range f.owners {
				if ow == f.box {
					continue
				}
				ow.Fragments = append(ow.Fragments, f.r)
			}
		}
		y += lineH
		pieces = pieces[:0]
		atomics = atomics[:0]
		atomX = atomX[:0]
		lineW = 0
		x = 0
		lineStart = true
		firstLine = false
	}

	for i := range tokens {
		tk := &tokens[i]
		switch tk.kind {
		case tokBreak:
			flush()
		case tokAtomic:
			if a, _ := avail(y); !lineStart && width > 0 && lineW+tk.atomicW > a {
				flush()
			}
			atomics = append(atomics, i)
			atomX = append(atomX, x)
			x += tk.atomicW
			lineW += tk.atomicW
			lineStart = false
		case tokSpace:
			if lineStart && !preserveSpaces {
				continue
			}
			if a, _ := avail(y); width > 0 && lineW+tk.width > a && !nowrap {
				flush()
				if !preserveSpaces {
					continue
				}
			}
			pieces = append(pieces, piece{tok: i, start: 0, end: len(tk.runes), x: x, w: tk.width})
			x += tk.width
			lineW += tk.width
			lineStart = false
		case tokWord:
			if a, _ := avail(y); width > 0 && lineW+tk.width > a && !lineStart && !nowrap {
				flush()
			}
			// A word that cannot fit on a line by itself is broken at
			// character boundaries when the style allows it.
			if a, _ := avail(y); width > 0 && lineW+tk.width > a && lineStart && tk.breakable {
				remaining := *tk
				for len(remaining.runes) > 0 {
					w := 0.0
					n := 0
					a, _ := avail(y)
					for n < len(remaining.runes) && w+remaining.widths[n] <= a-lineW {
						w += remaining.widths[n]
						n++
					}
					if n == 0 {
						n = 1
						w = remaining.widths[0]
					}
					pieces = append(pieces, piece{tok: i, start: 0, end: n, x: x, w: w})
					x += w
					lineW += w
					lineStart = false
					remaining = sliceToken(remaining, n)
					if len(remaining.runes) > 0 {
						flush()
					}
				}
				continue
			}
			pieces = append(pieces, piece{tok: i, start: 0, end: len(tk.runes), x: x, w: tk.width})
			x += tk.width
			lineW += tk.width
			lineStart = false
		}
	}
	flush()

	// Derive inline box geometry from their fragments.
	var finalize func(*Box)
	finalize = func(bx *Box) {
		bx.Fragments = mergeFragments(bx.Fragments)
		for _, ch := range bx.Children {
			finalize(ch)
		}
	}
	finalize(b)
	finalizeInlineGeometry(b)
	return y
}

// sliceToken returns a token containing runes[n:].
func sliceToken(t inlineToken, n int) inlineToken {
	if n <= 0 {
		return t
	}
	if n >= len(t.runes) {
		return inlineToken{kind: t.kind, box: t.box, owners: t.owners}
	}
	out := t
	out.runes = t.runes[n:]
	out.widths = t.widths[n:]
	w := 0.0
	for _, x := range out.widths {
		w += x
	}
	out.width = w
	return out
}

// textIndent resolves the first-line text-indent for b.
func (c *layoutContext) textIndent(b *Box, width float64) float64 {
	if b == nil || b.Node == nil {
		return 0
	}
	raw := strings.TrimSpace(b.Node.Css("text-indent"))
	if raw == "" {
		return 0
	}
	if strings.HasSuffix(raw, "%") {
		if pct, err := strconv.ParseFloat(strings.TrimSpace(strings.TrimSuffix(raw, "%")), 64); err == nil {
			return pct * width / 100
		}
		return 0
	}
	if f, _, err := parseCSSLength(b.Node, raw); err == nil {
		return f
	}
	return 0
}

// finalizeInlineGeometry derives border/content boxes for inline boxes from
// their line fragments.
func finalizeInlineGeometry(b *Box) {
	for _, ch := range b.Children {
		finalizeInlineGeometry(ch)
	}
	if b.Kind == Inline && len(b.Fragments) > 0 {
		b.Rect = unionRects(b.Fragments)
		insetL := int(math.Round(b.Padding[Left] + b.Border[Left]))
		insetT := int(math.Round(b.Padding[Top] + b.Border[Top]))
		insetR := int(math.Round(b.Padding[Right] + b.Border[Right]))
		insetB := int(math.Round(b.Padding[Bottom] + b.Border[Bottom]))
		b.Content = image.Rect(b.Rect.Min.X+insetL, b.Rect.Min.Y+insetT, b.Rect.Max.X-insetR, b.Rect.Max.Y-insetB)
	}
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

// textRectsForRange returns the intersection of n's text fragments with the
// given character range.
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
		x0 := r.Min.X + int(math.Round(float64(r.Dx())*float64(start)/float64(total)))
		x1 := r.Min.X + int(math.Round(float64(r.Dx())*float64(end)/float64(total)))
		if x1 <= x0 {
			continue
		}
		out = append(out, image.Rect(x0, r.Min.Y, x1, r.Max.Y))
	}
	return out
}
