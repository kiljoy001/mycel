// Package layout builds a CSS box tree from the styled DOM and computes used
// geometry for block and inline formatting contexts.
//
// It is intentionally independent of the browser's widget toolkit: the same
// box tree can drive painting, hit testing and the DOM geometry APIs
// (getBoundingClientRect, offset*, client*, Range fragments).
package layout

import (
	"encoding/base64"
	"encoding/binary"
	"image"
	"math"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/psilva261/mycel/nodes"
	"github.com/psilva261/mycel/style"
	"golang.org/x/net/html"
)

// Kind classifies a box in the layout tree.
type Kind uint8

const (
	// Block is a block-level box participating in a block formatting context.
	Block Kind = iota
	// Inline is an inline-level box that generates fragments in line boxes.
	Inline
	// Text is a text run box.
	Text
	// Replaced is a replaced element (img, input, ...).
	Replaced
	// AnonymousBlock wraps a run of inline-level children of a block container.
	AnonymousBlock
	// InlineBlock is an inline-level box that establishes a block container.
	InlineBlock
)

// Side indexes for margin/padding/border arrays.
const (
	Top = iota
	Right
	Bottom
	Left
)

// Box is a node in the layout tree. Boxes are not DOM nodes: anonymous boxes
// have no Node, and text is represented as its own box.
type Box struct {
	Node *nodes.Node
	// Parent is the containing box in the layout tree.
	Parent *Box
	// MetricsNode supplies font metrics for anonymous boxes.
	MetricsNode *nodes.Node
	Kind        Kind
	Text        string
	Style       Style
	Children    []*Box

	// Margin/padding/border widths in CSS px.
	Margin  [4]float64
	Padding [4]float64
	Border  [4]float64

	// Rect is the border box in viewport coordinates.
	Rect image.Rectangle
	// Content is the content box (padding edge) in viewport coordinates.
	Content image.Rectangle
	// Fragments are the per-line border boxes for inline-level boxes, or the
	// single border box for block-level boxes.
	Fragments []image.Rectangle

	// Static is the in-flow rectangle before sticky positioning and
	// transforms are applied.
	Static image.Rectangle
	// IntrinsicRatio reports whether IntrinsicW/H form an aspect ratio.
	IntrinsicRatio bool
	// IntrinsicAutoFill marks a replaced element that has a ratio but no
	// intrinsic size; auto width fills the available space.
	IntrinsicAutoFill bool
	// Intrinsic size for replaced/inline-block boxes.
	IntrinsicW float64
	IntrinsicH float64

	// Explicit size flags (auto when false).
	WidthSet, HeightSet bool
	Width, Height       float64

	// Baseline distance from the border box top (inline-level boxes).
	Ascent float64
	// Used box dimensions (border-box width/height and content-box height).
	borderW  float64
	borderH  float64
	contentW float64
	contentH float64
}

// Style is the subset of computed style the layout engine consumes.
type Style struct {
	Display                                              string
	Position                                             string
	InlineLevel                                          bool
	BlockLevel                                           bool
	Width, Height                                        float64
	WidthPct                                             float64
	WidthPctSet                                          bool
	WidthKeyword                                         string
	HeightPct                                            float64
	HeightPctSet                                         bool
	HeightStretch                                        bool
	WidthAuto, HeightAuto                                bool
	MinWidth, MaxWidth, MinHeight, MaxHeight             float64
	HasMinWidth, HasMaxWidth, HasMinHeight, HasMaxHeight bool
	MinHeightPct, MaxHeightPct                           float64
	MinHeightPctSet, MaxHeightPctSet                     bool
	FontSize                                             float64
	LineHeight                                           float64
	TextAlign                                            string
	WhiteSpace                                           string
	Overflow                                             string
	Float                                                string
	VerticalAlign                                        string
	WordBreak                                            string
	OverflowWrap                                         string
	Direction                                            string
	LetterSpacing                                        float64
	WordSpacing                                          float64
}

// Result is the output of a layout pass.
type Result struct {
	Root     *Box
	Viewport image.Point
}

// Measurer measures text and resolves line heights. The default implementation
// uses the computed font when one is available and Ahem-like metrics otherwise.
type Measurer interface {
	Measure(text string, n *nodes.Node) (width, height float64)
	Advance(r rune, n *nodes.Node) float64
	LineHeight(n *nodes.Node) float64
	Ascent(n *nodes.Node) float64
}

// DefaultMeasurer is the standard text measurer.
type DefaultMeasurer struct{}

// Measure returns the advance width and font height of text.
func (DefaultMeasurer) Measure(text string, n *nodes.Node) (float64, float64) {
	if n == nil || text == "" {
		return 0, 0
	}
	m := n.Style()
	if f := m.Font(); f != nil {
		if w := float64(f.StringWidth(text)); w > 0 {
			return w, float64(f.Height)
		}
	}
	// Headless/Ahem-like fallback: 10px advance, 20px line box. This matches
	// the metrics the WPT harness calibrates expectations against.
	return float64(utf8.RuneCountInString(text)) * 10, 20
}

// Advance returns the advance width of one rune.
func (DefaultMeasurer) Advance(r rune, n *nodes.Node) float64 {
	if n != nil {
		if f := n.Style().Font(); f != nil {
			if w := f.RunesWidth([]rune{r}); w > 0 {
				return float64(w)
			}
		}
	}
	return 10
}

// HarnessMeasurer matches the headless test harness metrics: 10px per glyph
// and a 20px line box, while still honouring an explicit line-height.
type HarnessMeasurer struct{}

// Measure returns the headless advance width and line height of text.
func (HarnessMeasurer) Measure(text string, n *nodes.Node) (float64, float64) {
	return float64(utf8.RuneCountInString(text)) * 10, 20
}

// Advance returns the harness 10px advance for every rune.
func (HarnessMeasurer) Advance(r rune, n *nodes.Node) float64 {
	return 10
}

// Ascent returns 16px of the 20px harness line box.
func (HarnessMeasurer) Ascent(n *nodes.Node) float64 {
	return 16
}

// LineHeight returns 20px unless an explicit line-height is set.
func (HarnessMeasurer) LineHeight(n *nodes.Node) float64 {
	if n != nil {
		m := n.Style()
		fs := m.FontSize()
		if fs <= 0 {
			fs = 16
		}
		if lh, ok := computedLineHeight(n, fs); ok {
			return lh
		}
	}
	return 20
}

// computedLineHeight resolves the used line-height for n.
func computedLineHeight(n *nodes.Node, fontSize float64) (float64, bool) {
	if n == nil {
		return 0, false
	}
	raw := strings.ToLower(strings.TrimSpace(n.Css("line-height")))
	if raw == "" || raw == "normal" {
		return 0, false
	}
	if f, err := strconv.ParseFloat(raw, 64); err == nil {
		return f * fontSize, true
	}
	if f, _, err := style.ParseLength(&n.Map, raw); err == nil && f > 0 {
		return f, true
	}
	return 0, false
}

// Ascent returns the distance from the font box top to the baseline.
func (DefaultMeasurer) Ascent(n *nodes.Node) float64 {
	if n == nil {
		return 0
	}
	if f := n.Style().Font(); f != nil && f.Ascent > 0 {
		return float64(f.Ascent)
	}
	_, h := DefaultMeasurer{}.Measure("x", n)
	if h <= 0 {
		h = 20
	}
	return h * 0.8
}

// LineHeight returns the used line height for n.
func (DefaultMeasurer) LineHeight(n *nodes.Node) float64 {
	if n == nil {
		return 0
	}
	m := n.Style()
	fs := m.FontSize()
	if fs <= 0 {
		fs = 16
	}
	if lh, ok := computedLineHeight(n, fs); ok {
		return lh
	}
	if m.Font() != nil {
		if h := m.FontHeight(); h > 0 {
			return h
		}
	}
	return 20
}

// LayoutDocument builds and lays out the box tree for root.
func LayoutDocument(root *nodes.Node, viewport image.Point) *Result {
	return LayoutDocumentWith(root, viewport, DefaultMeasurer{})
}

// LayoutDocumentWith lays out root using the supplied text measurer.
func LayoutDocumentWith(root *nodes.Node, viewport image.Point, m Measurer) *Result {
	if root == nil {
		return nil
	}
	if viewport.X <= 0 {
		viewport.X = style.WindowWidth
	}
	if viewport.Y <= 0 {
		viewport.Y = style.WindowHeight
	}
	box := Build(root)
	if box == nil {
		return nil
	}
	ctx := &layoutContext{measurer: m, viewport: viewport}
	ctx.layoutRoot(box, viewport)
	Apply(box)
	return &Result{Root: box, Viewport: viewport}
}

// CanLayout reports whether the document only contains formatting contexts the
// box-tree engine implements (block and inline). Flex, grid and table layout
// are still handled by the legacy engine.
func CanLayout(root *nodes.Node) bool {
	if root == nil {
		return false
	}
	ok := true
	var walk func(*nodes.Node)
	walk = func(n *nodes.Node) {
		if !ok || n == nil {
			return
		}
		if n.Type() == html.ElementNode {
			tag := strings.ToLower(n.Data())
			if tag == "table" {
				if !simpleAbsTable(n) {
					ok = false
					return
				}
			} else if isTablePartTag(tag) {
				if !insideSimpleAbsTable(n) {
					ok = false
					return
				}
			}
			switch tag {
			case "table", "thead", "tbody", "tfoot", "tr", "td", "th", "caption", "colgroup", "col":
				// Allowed for simple absolutely positioned tables.
			}
			d := strings.ToLower(strings.TrimSpace(n.Css("display")))
			if d == "table" {
				if !simpleAbsTable(n) && !simpleAbsTableCSS(n) {
					ok = false
					return
				}
			} else if strings.HasPrefix(d, "table-") {
				if !insideSimpleAbsTable(n) {
					ok = false
					return
				}
			}
			if strings.Contains(d, "flex") {
				if !simpleFlexContainer(n) {
					ok = false
					return
				}
			} else if strings.Contains(d, "grid") {
				ok = false
				return
			}
			pos := strings.ToLower(strings.TrimSpace(n.Css("position")))
			if pos != "absolute" && pos != "fixed" {
				for _, prop := range []string{"width", "height", "min-width", "min-height", "max-width", "max-height"} {
					d, declared := n.Map.Declarations[prop]
					if !declared {
						continue
					}
					raw := strings.ToLower(strings.TrimSpace(d.Val))
					if strings.Contains(raw, "min-content") || strings.Contains(raw, "max-content") || strings.Contains(raw, "fit-content") {
						ok = false
						return
					}
				}
			}
			for _, prop := range []string{"contain-intrinsic-size", "contain-intrinsic-width", "contain-intrinsic-height", "aspect-ratio", "column-count", "column-width"} {
				if v := strings.TrimSpace(n.Css(prop)); v != "" && !strings.EqualFold(v, "none") && !strings.EqualFold(v, "auto") && !strings.EqualFold(v, "normal") {
					ok = false
					return
				}
			}
			if v := strings.ToLower(strings.TrimSpace(n.Css("contain"))); v != "" && v != "none" {
				ok = false
				return
			}
			if v := strings.ToLower(strings.TrimSpace(n.Css("content-visibility"))); v != "" && v != "visible" {
				ok = false
				return
			}
			if v := strings.ToLower(strings.TrimSpace(n.Css("writing-mode"))); strings.HasPrefix(v, "vertical") && subtreeHasInlineContent(n) {
				ok = false
				return
			}
		}
		for _, c := range n.RenderedChildren() {
			walk(c)
		}
		if n.ShadowRootNode != nil {
			walk(n.ShadowRootNode)
		}
	}
	walk(root)
	return ok
}

// Build constructs the box tree for n (which must be a Document or Element).
func Build(n *nodes.Node) *Box {
	if n == nil {
		return nil
	}
	return build(n)
}

func build(n *nodes.Node) *Box {
	if n == nil {
		return nil
	}
	if n.Type() == html.TextNode {
		if n.Map.IsDisplayNone() {
			return nil
		}
		text := n.Data()
		if text == "" {
			return nil
		}
		return &Box{Node: n, Kind: Text, Text: text, Style: styleFor(n)}
	}
	if n.Type() != html.ElementNode && n.Type() != html.DocumentNode && n.Type() != html.NodeType(11) {
		return nil
	}
	if n.Type() == html.ElementNode && n.Map.IsDisplayNone() {
		return nil
	}
	st := styleFor(n)
	display := st.Display
	if display == "contents" {
		// Hoist children into the parent; represent with an anonymous block
		// only when the box tree needs a container.
		return nil
	}

	box := &Box{Node: n, Kind: Block, Style: st}
	box.WidthSet, box.Width = !st.WidthAuto, st.Width
	box.HeightSet, box.Height = !st.HeightAuto, st.Height
	if n.Type() == html.DocumentNode || n.Type() == html.NodeType(11) {
		box.Kind = Block
	} else if isReplaced(n) {
		box.IntrinsicW, box.IntrinsicH = replacedIntrinsic(n)
		box.IntrinsicRatio = replacedHasIntrinsicRatio(n)
		box.IntrinsicAutoFill = replacedIntrinsicAutoFill(n)
		if st.InlineLevel {
			box.Kind = Replaced
		} else {
			// Block-level replaced elements participate in block flow with
			// their intrinsic size.
			box.Kind = Block
		}
		// Replaced element contents are not rendered as child boxes.
		return box
	} else if st.InlineLevel {
		if display == "inline-block" || display == "inline-flex" || display == "inline-grid" {
			box.Kind = InlineBlock
		} else {
			box.Kind = Inline
		}
	} else {
		box.Kind = Block
	}

	for _, c := range n.RenderedChildren() {
		if c == nil {
			continue
		}
		if c.Type() == html.ElementNode && c.Map.IsDisplayNone() {
			continue
		}
		if c.Type() == html.ElementNode && strings.EqualFold(strings.TrimSpace(c.Css("display")), "contents") {
			for _, gc := range c.RenderedChildren() {
				if cb := build(gc); cb != nil {
					box.Children = append(box.Children, cb)
				}
			}
			continue
		}
		if cb := build(c); cb != nil {
			box.Children = append(box.Children, cb)
		}
	}
	if box.Kind == Block || box.Kind == AnonymousBlock || box.Kind == InlineBlock {
		box.Children = wrapInlineRuns(box)
	}
	for _, c := range box.Children {
		c.Parent = box
	}
	return box
}

// wrapInlineRuns groups consecutive inline-level children into anonymous block
// boxes when a block container has a mix of block-level and inline-level
// children (CSS 2.1 §9.2.1.1).
func wrapInlineRuns(parent *Box) []*Box {
	hasBlock, hasInline := false, false
	for _, c := range parent.Children {
		if c.isInlineLevel() {
			hasInline = true
		} else {
			hasBlock = true
		}
	}
	if !hasBlock || !hasInline {
		return parent.Children
	}
	out := make([]*Box, 0, len(parent.Children))
	var run []*Box
	flush := func() {
		if len(run) == 0 {
			return
		}
		anon := &Box{Kind: AnonymousBlock, Style: parent.Style, MetricsNode: parent.Node, Parent: parent}
		anon.Children = run
		// Anonymous boxes have no margins/padding/border.
		out = append(out, anon)
		run = nil
	}
	preserveWS := parent.Style.WhiteSpace == "pre" || parent.Style.WhiteSpace == "pre-wrap" ||
		parent.Style.WhiteSpace == "break-spaces"
	for _, c := range parent.Children {
		if c.isInlineLevel() {
			if c.Kind == Text && !preserveWS && strings.TrimSpace(c.Text) == "" {
				// Whitespace between block-level boxes does not generate an
				// anonymous block.
				continue
			}
			run = append(run, c)
			continue
		}
		flush()
		out = append(out, c)
	}
	flush()
	return out
}

func (b *Box) isInlineLevel() bool {
	switch b.Kind {
	case Inline, Text, Replaced, InlineBlock:
		return true
	}
	return false
}

func styleFor(n *nodes.Node) Style {
	if n == nil {
		return Style{Display: "block", InlineLevel: false, BlockLevel: true, WidthAuto: true, HeightAuto: true}
	}
	st := Style{WidthAuto: true, HeightAuto: true}
	display := strings.ToLower(strings.TrimSpace(n.Css("display")))
	if display == "" {
		if n.Type() == html.ElementNode || n.Type() == html.DocumentNode || n.Type() == html.NodeType(11) {
			display = defaultDisplay(n)
		} else {
			display = "inline"
		}
	}
	st.Display = display
	switch display {
	case "inline", "inline-block", "inline-flex", "inline-grid", "inline-table":
		st.InlineLevel = true
	default:
		st.BlockLevel = !st.InlineLevel
	}
	st.Position = strings.ToLower(strings.TrimSpace(n.Css("position")))
	if st.Position == "" {
		st.Position = "static"
	}
	st.WhiteSpace = strings.ToLower(strings.TrimSpace(n.Css("white-space")))
	st.TextAlign = strings.ToLower(strings.TrimSpace(n.Css("text-align")))
	st.Overflow = strings.ToLower(strings.TrimSpace(n.Css("overflow")))
	st.Float = strings.ToLower(strings.TrimSpace(n.Css("float")))
	st.VerticalAlign = strings.ToLower(strings.TrimSpace(n.Css("vertical-align")))
	if st.VerticalAlign == "" {
		st.VerticalAlign = "baseline"
	}
	st.Direction = strings.ToLower(strings.TrimSpace(n.Css("direction")))
	if st.Direction == "" {
		st.Direction = "ltr"
	}
	st.WordBreak = strings.ToLower(strings.TrimSpace(n.Css("word-break")))
	st.OverflowWrap = strings.ToLower(strings.TrimSpace(n.Css("overflow-wrap")))
	if st.OverflowWrap == "" {
		st.OverflowWrap = strings.ToLower(strings.TrimSpace(n.Css("word-wrap")))
	}
	st.LetterSpacing = cssPx(n, "letter-spacing")
	st.WordSpacing = cssPx(n, "word-spacing")
	st.FontSize = n.Style().FontSize()
	if st.FontSize <= 0 {
		st.FontSize = 16
	}
	rawWidth := strings.ToLower(strings.TrimSpace(n.Map.RawCss("width")))
	replacedTag := false
	if n.Type() == html.ElementNode {
		switch strings.ToLower(n.Data()) {
		case "img", "canvas", "video", "iframe", "embed", "object":
			replacedTag = true
		}
	}
	if replacedTag && attrDerivedLength(n, "width") {
		rawWidth = ""
	}
	autoKeyword := false
	switch rawWidth {
	case "auto", "", "initial", "inherit", "unset", "revert", "revert-layer", "none":
		autoKeyword = true
	}
	if false {
	} else if !autoKeyword && !isSizingKeyword(rawWidth) {
		if w, ok := explicitLength(n, "width", 0); ok {
			st.Width, st.WidthAuto = w, false
		} else if raw := lengthValue(n, "width"); strings.HasSuffix(raw, "%") {
			if pct, err := strconv.ParseFloat(strings.TrimSpace(strings.TrimSuffix(raw, "%")), 64); err == nil {
				st.WidthPct, st.WidthPctSet = pct/100, true
			}
		}
	}
	rawHeight := strings.ToLower(strings.TrimSpace(n.Map.RawCss("height")))
	ignoreHeight := replacedTag && attrDerivedLength(n, "height")
	if ignoreHeight {
		rawHeight = ""
	}
	if h, ok := authoredPxLength(n, "height"); ok && !ignoreHeight {
		st.Height, st.HeightAuto = h, false
	} else if h, ok := explicitLength(n, "height", 0); ok && !ignoreHeight {
		st.Height, st.HeightAuto = h, false
	} else if raw := rawHeight; raw == "stretch" {
		st.HeightStretch = true
	} else if raw := lengthValue(n, "height"); strings.HasSuffix(raw, "%") {
		if pct, err := strconv.ParseFloat(strings.TrimSpace(strings.TrimSuffix(raw, "%")), 64); err == nil {
			st.HeightPct, st.HeightPctSet = pct/100, true
		}
	}
	if v, ok := explicitLength(n, "min-width", 0); ok {
		st.MinWidth, st.HasMinWidth = v, true
	}
	if v, ok := explicitLength(n, "max-width", 0); ok {
		st.MaxWidth, st.HasMaxWidth = v, true
	}
	if raw := strings.ToLower(strings.TrimSpace(lengthValue(n, "min-height"))); strings.HasSuffix(raw, "%") {
		if pct, err := strconv.ParseFloat(strings.TrimSpace(strings.TrimSuffix(raw, "%")), 64); err == nil {
			st.MinHeightPct, st.MinHeightPctSet = pct/100, true
		}
	} else if v, ok := explicitLength(n, "min-height", 0); ok {
		st.MinHeight, st.HasMinHeight = v, true
	}
	if raw := strings.ToLower(strings.TrimSpace(lengthValue(n, "max-height"))); strings.HasSuffix(raw, "%") {
		if pct, err := strconv.ParseFloat(strings.TrimSpace(strings.TrimSuffix(raw, "%")), 64); err == nil {
			st.MaxHeightPct, st.MaxHeightPctSet = pct/100, true
		}
	} else if v, ok := explicitLength(n, "max-height", 0); ok {
		st.MaxHeight, st.HasMaxHeight = v, true
	}
	return st
}

func defaultDisplay(n *nodes.Node) string {
	switch strings.ToLower(n.Data()) {
	case "html", "body", "div", "p", "h1", "h2", "h3", "h4", "h5", "h6", "ul", "ol", "li",
		"dl", "dt", "dd", "section", "article", "aside", "nav", "header", "footer", "main",
		"form", "fieldset", "figure", "figcaption", "blockquote", "pre", "hr", "address",
		"center", "details", "dialog", "summary", "table", "caption", "thead", "tbody",
		"tfoot", "tr", "td", "th", "colgroup", "col", "legend":
		return "block"
	case "script", "style", "template", "noscript", "title", "head", "meta", "link", "base":
		return "none"
	case "input", "button", "textarea", "select":
		return "inline-block"
	}
	return "inline"
}

func isReplaced(n *nodes.Node) bool {
	if n == nil || n.Type() != html.ElementNode {
		return false
	}
	switch strings.ToLower(n.Data()) {
	case "img", "input", "button", "select", "textarea", "canvas", "video", "audio",
		"iframe", "object", "embed", "svg", "meter", "progress":
		return true
	}
	return false
}

func replacedIntrinsic(n *nodes.Node) (float64, float64) {
	w, h := 0.0, 0.0
	tag := strings.ToLower(n.Data())
	if w <= 0 {
		if v, err := strconv.ParseFloat(strings.TrimSpace(n.Attr("width")), 64); err == nil {
			w = v
		}
	}
	if h <= 0 {
		if v, err := strconv.ParseFloat(strings.TrimSpace(n.Attr("height")), 64); err == nil {
			h = v
		}
	}
	if tag == "canvas" {
		if w <= 0 && h > 0 {
			w = 300
		} else if h <= 0 && w > 0 {
			h = 150
		}
	}
	if (w > 0) != (h > 0) && tag == "img" {
		if iw, ih := dataURLImageSize(n.Attr("src")); iw > 0 && ih > 0 {
			if w > 0 {
				h = w * ih / iw
			} else {
				w = h * iw / ih
			}
		}
	}
	if w > 0 && h <= 0 {
		h = w
	}
	if h > 0 && w <= 0 {
		w = h
	}
	if w > 0 {
		return w, h
	}
	switch tag {
	case "img":
		if w, h := dataURLImageSize(n.Attr("src")); w > 0 && h > 0 {
			return w, h
		}
		return 300, 150
	case "input":
		return 160, 24
	case "button":
		return 80, 24
	case "select", "textarea":
		return 160, 24
	case "canvas":
		return 300, 150
	case "iframe":
		return 300, 150
	case "video":
		return 300, 150
	}
	return 0, 0
}

// lengthValue returns the authored length, preserving percentages that Css
// would otherwise resolve against the parent width.
func lengthValue(n *nodes.Node, prop string) string {
	if n == nil {
		return ""
	}
	if raw := strings.TrimSpace(n.Map.RawCss(prop)); raw != "" && strings.HasSuffix(raw, "%") {
		return raw
	}
	return strings.TrimSpace(n.Css(prop))
}

// explicitLength resolves a length property against an optional containing
// block size. It reports false for auto/empty values.
func explicitLength(n *nodes.Node, prop string, cb float64) (float64, bool) {
	if n == nil {
		return 0, false
	}
	raw := lengthValue(n, prop)
	switch strings.ToLower(raw) {
	case "", "auto", "none", "initial", "inherit", "unset", "revert", "revert-layer",
		"min-content", "max-content", "fit-content", "stretch", "content",
		"-webkit-fill-available", "-moz-available", "available":
		return 0, false
	}
	if strings.HasSuffix(raw, "%") {
		pct, err := strconv.ParseFloat(strings.TrimSpace(strings.TrimSuffix(raw, "%")), 64)
		if err != nil {
			return 0, false
		}
		if cb <= 0 {
			return 0, false
		}
		return pct * cb / 100, true
	}
	f, unit, err := style.ParseLength(&n.Map, raw)
	if err != nil || unit == "" {
		return 0, false
	}
	return f, true
}

// sideLength resolves a margin/padding/border side. Percentages resolve
// against the containing block width per CSS 2.1.
func sideLength(n *nodes.Node, prop string, cb float64) float64 {
	if n == nil {
		return 0
	}
	raw := lengthValue(n, prop)
	if raw == "" || strings.EqualFold(raw, "auto") {
		return 0
	}
	if strings.HasSuffix(raw, "%") && cb > 0 {
		if pct, err := strconv.ParseFloat(strings.TrimSpace(strings.TrimSuffix(raw, "%")), 64); err == nil {
			return pct * cb / 100
		}
	}
	if f, _, err := style.ParseLength(&n.Map, raw); err == nil {
		return f
	}
	return 0
}

// borderWidth resolves a border side width (0 for none/hidden).
func borderWidth(n *nodes.Node, side string) float64 {
	if n == nil {
		return 0
	}
	styleVal := strings.ToLower(strings.TrimSpace(n.Css("border-" + side + "-style")))
	if styleVal == "" {
		styleVal = strings.ToLower(strings.TrimSpace(n.Css("border-style")))
	}
	if styleVal == "" || styleVal == "none" || styleVal == "hidden" {
		return 0
	}
	raw := strings.TrimSpace(n.Css("border-" + side + "-width"))
	if raw == "" || raw == "medium" {
		return 3
	}
	if raw == "thin" {
		return 1
	}
	if raw == "thick" {
		return 5
	}
	if f, _, err := style.ParseLength(&n.Map, raw); err == nil {
		return f
	}
	return 0
}

// resolveEdges fills margin/padding/border for b against the containing block
// width.
func resolveEdges(b *Box, cb float64) {
	n := b.Node
	if n == nil {
		return
	}
	// Margins may be negative; sideLength keeps the sign and resolves
	// percentages against the containing block width.
	b.Margin[Top] = sideLength(n, "margin-top", cb)
	b.Margin[Right] = sideLength(n, "margin-right", cb)
	b.Margin[Bottom] = sideLength(n, "margin-bottom", cb)
	b.Margin[Left] = sideLength(n, "margin-left", cb)
	for i, side := range []string{"top", "right", "bottom", "left"} {
		b.Padding[i] = sideLength(n, "padding-"+side, cb)
		b.Border[i] = borderWidth(n, side)
	}
}

func isAuto(v string) bool {
	v = strings.TrimSpace(v)
	return v == "" || strings.EqualFold(v, "auto")
}

// Apply writes the computed geometry back to the DOM nodes so the geometry
// APIs and hit testing can consume it.
func Apply(b *Box) {
	if b == nil {
		return
	}
	if b.Node != nil {
		rect := b.Rect
		if b.Node.Type() == html.TextNode && len(b.Fragments) > 0 {
			rect = unionRects(b.Fragments)
		}
		b.Node.Rectangular = rectValue{rect}
		if len(b.Fragments) > 0 {
			b.Node.LayoutFragments = append(b.Node.LayoutFragments[:0], b.Fragments...)
		} else {
			b.Node.LayoutFragments = nil
		}
		if b.Static != (image.Rectangle{}) {
			b.Node.StaticRect = b.Static
			b.Node.HasStaticRect = true
		}
	}
	for _, c := range b.Children {
		Apply(c)
	}
}

type rectValue struct {
	r image.Rectangle
}

func (r rectValue) Rect() image.Rectangle { return r.r }

func unionRects(rs []image.Rectangle) image.Rectangle {
	if len(rs) == 0 {
		return image.Rectangle{}
	}
	u := rs[0]
	for _, r := range rs[1:] {
		u = u.Union(r)
	}
	return u
}

func (b *Box) translate(dx, dy int) {
	b.Rect = b.Rect.Add(image.Pt(dx, dy))
	b.Content = b.Content.Add(image.Pt(dx, dy))
	for i := range b.Fragments {
		b.Fragments[i] = b.Fragments[i].Add(image.Pt(dx, dy))
	}
	for _, c := range b.Children {
		c.translate(dx, dy)
	}
}

func (b *Box) borderWidth() float64 {
	return b.Margin[Left] + b.Margin[Right] + b.Padding[Left] + b.Padding[Right] + b.Border[Left] + b.Border[Right]
}

func (b *Box) borderHeight() float64 {
	return b.Padding[Top] + b.Padding[Bottom] + b.Border[Top] + b.Border[Bottom]
}

// collapseMargins implements the CSS 2.1 adjoining-margin rule for two
// margins: the largest positive plus the smallest negative.
func collapseMargins(a, b float64) float64 {
	pos := math.Max(0, math.Max(a, b))
	neg := math.Min(0, math.Min(a, b))
	return pos + neg
}

// contentSize returns the max-content and min-content widths of b.
func (b *Box) contentSize(m Measurer) (minW, maxW float64) {
	if b.Kind == Text {
		w, _ := m.Measure(b.Text, b.Node)
		tokens := strings.Fields(b.Text)
		longest := 0.0
		for _, tok := range tokens {
			if w, _ := m.Measure(tok, b.Node); w > longest {
				longest = w
			}
		}
		if strings.TrimSpace(b.Text) == "" {
			return 0, 0
		}
		return longest, w
	}
	if b.Kind == Replaced && (b.IntrinsicW > 0 || b.IntrinsicH > 0) {
		return b.IntrinsicW, b.IntrinsicW
	}
	if b.Kind == Inline || b.Kind == InlineBlock {
		sum := 0.0
		best := 0.0
		for _, c := range b.Children {
			mn, mx := c.contentSize(m)
			sum += mx
			if mn > best {
				best = mn
			}
		}
		return best, sum
	}
	maxChild := 0.0
	first := true
	for _, c := range b.Children {
		mn, mx := c.contentSize(m)
		if first || mx > maxChild {
			maxChild = mx
		}
		if mn > maxChild {
			maxChild = mn
		}
		first = false
	}
	return maxChild, maxChild
}

func joinText(a, b string) string {
	if a == "" {
		return b
	}
	if b == "" {
		return a
	}
	return a + " " + b
}

// isSpace reports whether r is collapsible white space.
func isSpace(r rune) bool {
	return r == ' ' || r == '\t' || r == '\n' || r == '\r' || r == '\f'
}

func collapseSpaces(s string) string {
	var b strings.Builder
	prevSpace := true
	for _, r := range s {
		if isSpace(r) {
			if prevSpace {
				continue
			}
			b.WriteRune(' ')
			prevSpace = true
			continue
		}
		b.WriteRune(r)
		prevSpace = false
	}
	return b.String()
}

func trimSpaceLeft(s string) string { return strings.TrimLeftFunc(s, unicode.IsSpace) }

// parseCSSLength resolves a CSS length against the node's font/viewport
// context. Percentages are not resolved here.
func parseCSSLength(n *nodes.Node, raw string) (float64, string, error) {
	if n == nil {
		return 0, "", nil
	}
	return style.ParseLength(&n.Map, raw)
}

// dataURLImageSize returns the intrinsic size of an image embedded as a data
// URL. It understands PNG, GIF, JPEG and simple SVG payloads.
func dataURLImageSize(src string) (float64, float64) {
	const prefix = "data:image/"
	if !strings.HasPrefix(src, prefix) {
		return 0, 0
	}
	comma := strings.Index(src, ",")
	if comma < 0 {
		return 0, 0
	}
	meta := src[:comma]
	payload := src[comma+1:]
	var raw []byte
	if strings.Contains(meta, "base64") {
		b, err := base64.StdEncoding.DecodeString(payload)
		if err != nil {
			return 0, 0
		}
		raw = b
	} else {
		raw = []byte(payload)
	}
	if len(raw) > 24 && string(raw[1:4]) == "PNG" {
		return float64(binary.BigEndian.Uint32(raw[16:20])), float64(binary.BigEndian.Uint32(raw[20:24]))
	}
	if len(raw) > 10 && (string(raw[:6]) == "GIF87a" || string(raw[:6]) == "GIF89a") {
		return float64(binary.LittleEndian.Uint16(raw[6:8])), float64(binary.LittleEndian.Uint16(raw[8:10]))
	}
	if len(raw) > 4 && raw[0] == 0xFF && raw[1] == 0xD8 {
		i := 2
		for i+9 < len(raw) {
			if raw[i] != 0xFF {
				i++
				continue
			}
			marker := raw[i+1]
			if marker == 0xD8 || marker == 0xD9 || (marker >= 0xD0 && marker <= 0xD7) {
				i += 2
				continue
			}
			if i+4 > len(raw) {
				break
			}
			size := int(binary.BigEndian.Uint16(raw[i+2 : i+4]))
			switch marker {
			case 0xC0, 0xC1, 0xC2, 0xC3, 0xC5, 0xC6, 0xC7, 0xC9, 0xCA, 0xCB, 0xCD, 0xCE, 0xCF:
				if i+9 <= len(raw) {
					h := float64(binary.BigEndian.Uint16(raw[i+5 : i+7]))
					w := float64(binary.BigEndian.Uint16(raw[i+7 : i+9]))
					return w, h
				}
			}
			if size <= 0 {
				break
			}
			i += 2 + size
		}
	}
	if strings.Contains(meta, "svg") {
		text := string(raw)
		vb := svgViewBox(text)
		w := svgAttrLen(text, "width")
		h := svgAttrLen(text, "height")
		ratio := vb[2] > 0 && vb[3] > 0
		switch {
		case w > 0 && h > 0:
			return w, h
		case w > 0 && ratio:
			return w, w * vb[3] / vb[2]
		case h > 0 && ratio:
			return h * vb[2] / vb[3], h
		case ratio:
			return vb[2], vb[3]
		}
	}
	return 0, 0
}

func svgAttrLen(text, attr string) float64 {
	idx := strings.Index(text, attr+"=")
	if idx < 0 {
		return 0
	}
	rest := strings.TrimLeft(text[idx+len(attr)+1:], "\"' ")
	end := strings.IndexAny(rest, "\"' ")
	if end >= 0 {
		rest = rest[:end]
	}
	rest = strings.TrimSuffix(strings.TrimSuffix(strings.TrimSuffix(rest, "px"), "pt"), "em")
	f, _ := strconv.ParseFloat(rest, 64)
	return f
}

func svgViewBox(text string) [4]float64 {
	var out [4]float64
	idx := strings.Index(text, "viewBox=")
	if idx < 0 {
		idx = strings.Index(text, "viewbox=")
	}
	if idx < 0 {
		return out
	}
	rest := strings.TrimLeft(text[idx+len("viewBox="):], "\"' ")
	end := strings.IndexAny(rest, "\"'")
	if end >= 0 {
		rest = rest[:end]
	}
	parts := strings.FieldsFunc(rest, func(r rune) bool { return r == ',' || r == ' ' })
	if len(parts) != 4 {
		return out
	}
	for i := range out {
		out[i], _ = strconv.ParseFloat(parts[i], 64)
	}
	return out
}

// replacedHasIntrinsicRatio reports whether the replaced element has an
// intrinsic aspect ratio (as opposed to only a default object size).
func replacedHasIntrinsicRatio(n *nodes.Node) bool {
	if n == nil {
		return false
	}
	switch strings.ToLower(n.Data()) {
	case "img":
		if w, h := dataURLImageSize(n.Attr("src")); w > 0 && h > 0 {
			return true
		}
		if n.Attr("width") != "" && n.Attr("height") != "" {
			return true
		}
		return false
	case "video", "canvas", "svg", "object", "embed":
		return true
	}
	return false
}

// replacedIntrinsicAutoFill reports whether a replaced element has an aspect
// ratio but no intrinsic size (an SVG with only a viewBox).
func replacedIntrinsicAutoFill(n *nodes.Node) bool {
	if n == nil || !strings.EqualFold(n.Data(), "img") {
		return false
	}
	src := n.Attr("src")
	const p = "data:image/"
	if !strings.HasPrefix(src, p) {
		return false
	}
	comma := strings.Index(src, ",")
	if comma < 0 {
		return false
	}
	payload := src[comma+1:]
	if strings.Contains(src[:comma], "base64") {
		if b, err := base64.StdEncoding.DecodeString(payload); err == nil {
			payload = string(b)
		}
	}
	tag := svgOpenTag(payload)
	if tag == "" {
		return false
	}
	return (strings.Contains(tag, "viewBox") || strings.Contains(tag, "viewbox")) &&
		svgAttrLen(tag, "width") == 0 && svgAttrLen(tag, "height") == 0
}

func svgOpenTag(text string) string {
	idx := strings.Index(text, "<svg")
	if idx < 0 {
		idx = strings.Index(text, "%3Csvg")
		if idx < 0 {
			return ""
		}
	}
	rest := text[idx:]
	end := strings.Index(rest, ">")
	if end < 0 {
		return rest
	}
	return rest[:end]
}

func isTablePartTag(tag string) bool {
	switch tag {
	case "thead", "tbody", "tfoot", "tr", "td", "th", "caption", "colgroup", "col":
		return true
	}
	return false
}

// simpleAbsTable reports whether n is an absolutely positioned table with a
// single cell and no nested tables; the box engine supports this subset.
func simpleAbsTable(n *nodes.Node) bool {
	if n == nil || !strings.EqualFold(n.Data(), "table") {
		return false
	}
	pos := strings.ToLower(strings.TrimSpace(n.Css("position")))
	if pos != "absolute" && pos != "fixed" {
		return false
	}
	cells, nested, bad := 0, false, false
	var walk func(*nodes.Node)
	walk = func(cur *nodes.Node) {
		for _, c := range cur.Children {
			if c == nil || c.Type() != html.ElementNode {
				continue
			}
			switch strings.ToLower(c.Data()) {
			case "table":
				nested = true
			case "td", "th":
				cells++
			case "caption", "colgroup", "col":
				bad = true
			}
			walk(c)
		}
	}
	walk(n)
	return cells == 1 && !nested && !bad
}

// simpleAbsTableCSS reports whether n is a CSS table (non-table element with
// display:table) positioned absolutely and without nested tables.
func simpleAbsTableCSS(n *nodes.Node) bool {
	if n == nil {
		return false
	}
	pos := strings.ToLower(strings.TrimSpace(n.Css("position")))
	if pos != "absolute" && pos != "fixed" {
		return false
	}
	bad := false
	var walk func(*nodes.Node)
	walk = func(cur *nodes.Node) {
		for _, c := range cur.Children {
			if c == nil || c.Type() != html.ElementNode {
				continue
			}
			tag := strings.ToLower(c.Data())
			if tag == "table" || tag == "caption" || tag == "colgroup" || tag == "col" {
				bad = true
			}
			walk(c)
		}
	}
	walk(n)
	return !bad
}

func insideSimpleAbsTable(n *nodes.Node) bool {
	for p := n.ParentNode(); p != nil; p = p.ParentNode() {
		if p.Type() == html.ElementNode && strings.EqualFold(p.Data(), "table") {
			return simpleAbsTable(p)
		}
	}
	return false
}

func isSizingKeyword(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "min-content", "max-content", "fit-content", "stretch", "-webkit-fill-available", "-moz-available":
		return true
	}
	return false
}

// simpleFlexContainer reports whether a flex container only uses features the
// box-tree flex layout implements: single-line row/column layout with
// non-flexible items.
func simpleFlexContainer(n *nodes.Node) bool {
	if n == nil {
		return false
	}
	dir := strings.ToLower(strings.TrimSpace(n.Css("flex-direction")))
	if dir != "" && dir != "row" && dir != "row-reverse" && dir != "column" && dir != "column-reverse" {
		return false
	}
	wrap := strings.ToLower(strings.TrimSpace(n.Css("flex-wrap")))
	if wrap != "" && wrap != "nowrap" {
		return false
	}
	items := 0
	inFlow := make([]*nodes.Node, 0, len(n.RenderedChildren()))
	for _, c := range n.RenderedChildren() {
		if c == nil || c.Type() != html.ElementNode {
			continue
		}
		if pos := strings.ToLower(strings.TrimSpace(c.Css("position"))); pos == "absolute" || pos == "fixed" {
			continue
		}
		items++
		inFlow = append(inFlow, c)
	}
	_ = items
	for _, c := range inFlow {
		flex := strings.ToLower(strings.TrimSpace(c.Map.RawCss("flex")))
		if flex == "" {
			flex = strings.ToLower(strings.TrimSpace(c.Css("flex")))
		}
		if flex == "" || flex == "none" || flex == "0" || flex == "0 0 auto" {
			if grow := strings.TrimSpace(c.Css("flex-grow")); grow != "" && grow != "0" {
				return false
			}
			if shrink := strings.TrimSpace(c.Css("flex-shrink")); shrink != "" && shrink != "0" && flex == "" {
				pos := strings.ToLower(strings.TrimSpace(n.Css("position")))
				allow := len(inFlow) == 1 && (pos == "absolute" || pos == "fixed")
				if !allow {
					return false
				}
			}
			continue
		}
		grow := strings.TrimSpace(c.Css("flex-grow"))
		shrink := strings.TrimSpace(c.Css("flex-shrink"))
		if grow != "" && grow != "0" {
			return false
		}
		if shrink != "" && shrink != "0" {
			return false
		}
	}
	return true
}

// subtreeHasInlineContent reports whether n contains text or replaced content,
// which the box engine cannot lay out correctly in vertical writing modes.
func subtreeHasInlineContent(n *nodes.Node) bool {
	found := false
	var walk func(*nodes.Node)
	walk = func(cur *nodes.Node) {
		if cur == nil || found {
			return
		}
		if cur.Type() == html.TextNode {
			if strings.TrimSpace(cur.Data()) != "" {
				found = true
			}
			return
		}
		if cur.Type() == html.ElementNode {
			switch strings.ToLower(cur.Data()) {
			case "img", "canvas", "video", "iframe", "input", "textarea", "select", "object", "embed":
				found = true
				return
			}
		}
		for _, c := range cur.Children {
			walk(c)
		}
	}
	walk(n)
	return found
}

// attrDerivedLength reports whether a width/height value comes only from the
// corresponding HTML attribute rather than CSS.
func attrDerivedLength(n *nodes.Node, prop string) bool {
	if n == nil {
		return false
	}
	attr := strings.TrimSpace(n.Attr(prop))
	if attr == "" {
		return false
	}
	raw := strings.TrimSpace(n.Map.RawCss(prop))
	if raw == "" || strings.HasSuffix(raw, "%") {
		return false
	}
	f, unit, err := style.ParseLength(&n.Map, raw)
	if err != nil || (unit != "px" && unit != "") {
		return false
	}
	a, err := strconv.ParseFloat(attr, 64)
	return err == nil && math.Abs(f-a) < 0.01
}

// authoredPxLength returns an authored px/unitless length without rounding it
// through the computed-value serializer.
func authoredPxLength(n *nodes.Node, prop string) (float64, bool) {
	if n == nil {
		return 0, false
	}
	raw := strings.TrimSpace(n.Map.RawCss(prop))
	if raw == "" || strings.HasSuffix(raw, "%") {
		return 0, false
	}
	low := strings.ToLower(raw)
	switch low {
	case "auto", "none", "initial", "inherit", "unset", "revert", "revert-layer",
		"min-content", "max-content", "fit-content", "stretch", "content":
		return 0, false
	}
	f, unit, err := style.ParseLength(&n.Map, raw)
	if err != nil || (unit != "px" && unit != "") {
		return 0, false
	}
	return f, true
}
