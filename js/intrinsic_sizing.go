package js

import (
	"math"
	"strconv"
	"strings"
	"unicode/utf8"

	"golang.org/x/net/html"

	"github.com/psilva261/mycel/nodes"
	"github.com/psilva261/mycel/style"
)

// normalizeSizingValue maps the spelling variants of the intrinsic sizing
// keywords to their canonical form. "initial" is handled by the individual
// property resolvers because its initial value differs between properties.
func normalizeSizingValue(v string) string {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "-webkit-fill-available", "-moz-available":
		return "stretch"
	}
	return strings.ToLower(strings.TrimSpace(v))
}

func isIntrinsicSizingKeyword(v string) bool {
	switch normalizeSizingValue(v) {
	case "min-content", "max-content", "fit-content", "stretch":
		return true
	}
	return false
}

func isFlexContainer(n *nodes.Node) bool {
	if n == nil {
		return false
	}
	display := strings.ToLower(strings.TrimSpace(n.Css("display")))
	return strings.Contains(display, "flex")
}

func isFlexItem(n *nodes.Node) bool {
	return n != nil && isFlexContainer(n.ParentNode())
}

func intrinsicSideExtras(n *nodes.Node, vertical bool) float64 {
	if n == nil {
		return 0
	}
	if vertical {
		return replacedSideLength(n, "margin-top") + replacedSideLength(n, "margin-bottom") +
			float64(n.Map.VerticalPadding()+n.Map.VerticalBorder())
	}
	return replacedSideLength(n, "margin-left") + replacedSideLength(n, "margin-right") +
		float64(n.Map.HorizontalPadding()+n.Map.HorizontalBorder())
}

func intrinsicBoxExtras(n *nodes.Node, vertical bool) float64 {
	if n == nil {
		return 0
	}
	if vertical {
		return float64(n.Map.VerticalPadding() + n.Map.VerticalBorder())
	}
	return float64(n.Map.HorizontalPadding() + n.Map.HorizontalBorder())
}

// definiteContentSize returns the content-box size from a definite specified
// size. It deliberately avoids the cascade helpers that themselves depend on
// intrinsic sizing, so it is safe to use while computing intrinsic sizes.
func definiteContentSize(n *nodes.Node, vertical bool) (float64, bool) {
	if n == nil {
		return 0, false
	}
	prop := "width"
	if vertical {
		prop = "height"
	}
	v := normalizeSizingValue(rawPropertyValue(n, prop))
	if v == "" || v == "auto" || v == "initial" || isIntrinsicSizingKeyword(v) {
		return 0, false
	}
	f, unit, err := style.ParseLength(&n.Map, v)
	if err != nil {
		return 0, false
	}
	if unit == "%" {
		base, ok := intrinsicAvailableContentSize(n.ParentNode(), vertical)
		if !ok {
			return 0, false
		}
		pct, perr := strconv.ParseFloat(strings.TrimSuffix(v, "%"), 64)
		if perr != nil {
			return 0, false
		}
		f = base * pct / 100
	} else if unit != "px" && unit != "" {
		return 0, false
	}
	if n.Map.BoxSizing() == "border-box" {
		f -= intrinsicBoxExtras(n, vertical)
	}
	if f < 0 {
		f = 0
	}
	return f, true
}

func parentMaxContentSize(n *nodes.Node, vertical bool) (float64, bool) {
	if n == nil {
		return 0, false
	}
	prop := "max-height"
	if !vertical {
		prop = "max-width"
	}
	v := normalizeSizingValue(rawPropertyValue(n, prop))
	if v == "" || v == "none" || v == "auto" || isIntrinsicSizingKeyword(v) {
		return 0, false
	}
	f, unit, err := style.ParseLength(&n.Map, v)
	if err != nil || (unit != "px" && unit != "") {
		return 0, false
	}
	return f, true
}

// intrinsicAvailableContentSize returns the space available for the content
// box of n, walking through ancestors whose size is only resolvable
// indirectly. It is used to resolve fit-content()/stretch during intrinsic
// sizing.
func intrinsicAvailableContentSize(n *nodes.Node, vertical bool) (float64, bool) {
	if n == nil {
		return 0, false
	}
	if f, ok := definiteContentSize(n, vertical); ok {
		return f, true
	}
	p := n.ParentNode()
	if p != nil {
		if f, ok := definiteContentSize(p, vertical); ok {
			f -= intrinsicSideExtras(n, vertical)
			if f < 0 {
				f = 0
			}
			return f, true
		}
		if vertical {
			if f, ok := parentMaxContentSize(p, vertical); ok {
				f -= intrinsicSideExtras(n, vertical)
				if f < 0 {
					f = 0
				}
				return f, true
			}
		}
		if f, ok := intrinsicAvailableContentSize(p, vertical); ok {
			f -= intrinsicSideExtras(n, vertical)
			if f < 0 {
				f = 0
			}
			return f, true
		}
	}
	return 0, false
}

// containingBlockAvailableContentSize is like intrinsicAvailableContentSize
// but starts at n's containing block. It is what fit-content and stretch use
// for n's own size, even when n also has a definite preferred width.
func containingBlockAvailableContentSize(n *nodes.Node, vertical bool) (float64, bool) {
	if n == nil {
		return 0, false
	}
	p := n.ParentNode()
	if p == nil {
		return 0, false
	}
	if f, ok := definiteContentSize(p, vertical); ok {
		f -= intrinsicSideExtras(n, vertical)
		if f < 0 {
			f = 0
		}
		return f, true
	}
	if vertical {
		if f, ok := parentMaxContentSize(p, vertical); ok {
			f -= intrinsicSideExtras(n, vertical)
			if f < 0 {
				f = 0
			}
			return f, true
		}
	}
	if f, ok := intrinsicAvailableContentSize(p, vertical); ok {
		f -= intrinsicSideExtras(n, vertical)
		if f < 0 {
			f = 0
		}
		return f, true
	}
	return 0, false
}

func intrinsicTextSizes(n *nodes.Node, text string) (minW, maxW, height float64) {
	text = strings.Join(strings.Fields(text), " ")
	if text == "" {
		return 0, 0, 0
	}
	styleNode := n
	fontSize := 0.0
	family := ""
	for styleNode != nil {
		fontSize = styleNode.Map.FontSize()
		family = strings.ToLower(styleNode.Css("font-family"))
		if fontSize > 0 {
			break
		}
		styleNode = styleNode.ParentNode()
	}
	if fontSize <= 0 {
		fontSize = style.FontBaseSize
	}
	advance := fontSize
	if !strings.Contains(family, "ahem") {
		advance *= 0.5
	}
	maxW = float64(utf8.RuneCountInString(text)) * advance
	for _, word := range strings.Fields(text) {
		if w := float64(utf8.RuneCountInString(word)) * advance; w > minW {
			minW = w
		}
	}
	return minW, maxW, fontSize
}

func clampIntrinsic(available, minContent, maxContent float64) float64 {
	if available < minContent {
		return minContent
	}
	if available > maxContent {
		return maxContent
	}
	return available
}

func intrinsicContentLimits(n *nodes.Node) (minW, maxW, height float64, ok bool) {
	if n == nil {
		return 0, 0, 0, false
	}
	var inlineW, inlineH, blockH float64
	flushInline := func() {
		if inlineW > maxW {
			maxW = inlineW
		}
		if inlineH > 0 {
			blockH += inlineH
		}
		inlineW = 0
		inlineH = 0
	}
	for _, c := range n.Children {
		if c == nil {
			continue
		}
		if c.Type() == html.TextNode {
			if strings.TrimSpace(c.Text) == "" {
				continue
			}
			minC, maxC, h := intrinsicTextSizes(c, c.Text)
			ok = true
			if minC > minW {
				minW = minC
			}
			inlineW += maxC
			if h > inlineH {
				inlineH = h
			}
			if inlineW > maxW {
				maxW = inlineW
			}
			continue
		}
		if c.Type() != html.ElementNode {
			continue
		}
		minC, maxC, h, inline, cok := intrinsicBoxContribution(c)
		if !cok {
			continue
		}
		ok = true
		if minC > minW {
			minW = minC
		}
		if inline {
			inlineW += maxC
			if inlineW > maxW {
				maxW = inlineW
			}
			if h > inlineH {
				inlineH = h
			}
			continue
		}
		flushInline()
		if maxC > maxW {
			maxW = maxC
		}
		blockH += h
	}
	flushInline()
	if blockH > 0 {
		height = blockH
	}
	return minW, maxW, height, ok
}

// intrinsicBoxContribution computes the min-content and max-content
// contributions of an element to its parent. The returned sizes are
// border-box contributions, matching what a shrink-to-fit parent sums.
func intrinsicBoxContribution(n *nodes.Node) (minC, maxC, height float64, inline, ok bool) {
	if n == nil {
		return 0, 0, 0, false, false
	}
	if isReplacedElementTag(n.Data()) {
		rawW := normalizeSizingValue(rawPropertyValue(n, "width"))
		rawH := normalizeSizingValue(rawPropertyValue(n, "height"))
		wPct := strings.Contains(rawW, "%")
		hPct := strings.Contains(rawH, "%")
		if wPct || hPct {
			if iw, ih, ratio, rok := replacedIntrinsicSize(n); rok {
				if iw <= 0 && ih > 0 && ratio > 0 {
					iw = ih * ratio
				}
				if ih <= 0 && iw > 0 && ratio > 0 {
					ih = iw / ratio
				}
				minW, maxW := iw, iw
				maxH := ih
				if wPct {
					minW = 0
				}
				if hPct {
					if ph, ok := definiteContentSize(n.ParentNode(), true); ok {
						maxH = ph
					}
				}
				return minW, maxW, maxH, true, true
			}
		}
		if w, h, rok := replacedBoundingSize(n); rok {
			return w, w, h, true, true
		}
	}
	contentMin, contentMax, contentH, cok := intrinsicContentLimits(n)
	if !cok && n.Rectangular != nil && !hasIntrinsicSizingKeyword(n) {
		r := n.Rectangular.Rect()
		contentMin, contentMax, contentH = float64(r.Dx()), float64(r.Dx()), float64(r.Dy())
		cok = true
	}
	rawW := normalizeSizingValue(rawPropertyValue(n, "width"))
	rawH := normalizeSizingValue(rawPropertyValue(n, "height"))
	avail, haveAvail := containingBlockAvailableContentSize(n, false)
	minContentBox, maxContentBox := contentMin, contentMax
	switch rawW {
	case "", "auto", "initial":
	case "min-content":
		maxContentBox = minContentBox
	case "max-content":
		minContentBox = maxContentBox
	case "fit-content":
		if haveAvail {
			maxContentBox = clampIntrinsic(avail, contentMin, contentMax)
		}
	case "stretch":
		if haveAvail {
			maxContentBox = clampIntrinsic(avail, contentMin, contentMax)
		}
	default:
		if f, fok := definiteContentSize(n, false); fok {
			minContentBox = math.Min(f, contentMin)
			maxContentBox = f
		}
	}
	for _, prop := range []string{"min-width", "max-width"} {
		v := normalizeSizingValue(rawPropertyValue(n, prop))
		if v == "" || v == "auto" || v == "none" || v == "initial" {
			continue
		}
		cf, ok := resolveIntrinsicKeywordContent(n, prop, v, contentMin, contentMax)
		if !ok {
			var unit string
			var err error
			cf, unit, err = style.ParseLength(&n.Map, v)
			if err != nil || (unit != "px" && unit != "") {
				continue
			}
		}
		if strings.HasPrefix(prop, "min-") {
			p := n.ParentNode()
			_, parentDefinite := definiteContentSize(p, false)
			if v == "stretch" && !parentDefinite {
				continue
			}
			if minContentBox < cf {
				minContentBox = cf
			}
			if maxContentBox < cf {
				maxContentBox = cf
			}
		} else {
			p := n.ParentNode()
			_, parentDefinite := definiteContentSize(p, false)
			if v == "stretch" && !parentDefinite {
				continue
			}
			if minContentBox > cf {
				minContentBox = cf
			}
			if maxContentBox > cf {
				maxContentBox = cf
			}
		}
	}
	hw := intrinsicBoxExtras(n, false)
	minC = minContentBox + hw
	maxC = maxContentBox + hw
	if minC > maxC {
		minC = maxC
	}

	switch rawH {
	case "min-content", "max-content", "fit-content", "stretch", "", "auto", "initial":
		height = contentH
	default:
		if f, fok := definiteContentSize(n, true); fok {
			height = f
		} else {
			height = contentH
		}
	}
	height += intrinsicBoxExtras(n, true)
	height += replacedSideLength(n, "margin-top") + replacedSideLength(n, "margin-bottom")

	display := strings.ToLower(strings.TrimSpace(n.Css("display")))
	float := strings.ToLower(strings.TrimSpace(n.Css("float")))
	inline = float == "left" || float == "right" ||
		strings.HasPrefix(display, "inline") || isReplacedElementTag(n.Data())
	return minC, maxC, height, inline, true
}

func resolveIntrinsicKeywordContent(n *nodes.Node, prop, val string, minC, maxC float64) (float64, bool) {
	vertical := strings.Contains(prop, "height")
	avail, haveAvail := containingBlockAvailableContentSize(n, vertical)
	switch normalizeSizingValue(val) {
	case "min-content":
		return minC, true
	case "max-content":
		return maxC, true
	case "fit-content":
		if !haveAvail {
			return maxC, true
		}
		return clampIntrinsic(avail, minC, maxC), true
	case "stretch":
		if vertical {
			flexCross := false
			if isFlexItem(n) {
				p := n.ParentNode()
				flexCross = p != nil && !strings.Contains(strings.ToLower(p.Css("flex-direction")), "column")
			}
			definite := false
			if p := n.ParentNode(); p != nil {
				_, definite = definiteContentSize(p, true)
			}
			if !definite && !flexCross {
				if strings.HasPrefix(prop, "min-") {
					return 0, true
				}
				if strings.HasPrefix(prop, "max-") {
					return math.Inf(1), true
				}
				return maxC, true
			}
		}
		if haveAvail {
			return avail, true
		}
		return maxC, true
	}
	return 0, false
}

func constrainIntrinsicContent(n *nodes.Node, prop string, current, minC, maxC float64) float64 {
	v := normalizeSizingValue(rawPropertyValue(n, prop))
	if v == "" || v == "auto" || v == "none" || v == "initial" {
		return current
	}
	f, ok := resolveIntrinsicKeywordContent(n, prop, v, minC, maxC)
	if !ok {
		var unit string
		var err error
		f, unit, err = style.ParseLength(&n.Map, v)
		if err != nil {
			return current
		}
		if unit == "%" {
			vertical := strings.Contains(prop, "height")
			avail, availOK := containingBlockAvailableContentSize(n, vertical)
			if p := n.ParentNode(); hasIntrinsicSizingKeyword(p) {
				if bw, bh, ok := intrinsicBorderBoxSize(p); ok {
					if vertical {
						avail = float64(bh) - float64(p.Map.VerticalPadding()+p.Map.VerticalBorder())
					} else {
						avail = float64(bw) - float64(p.Map.HorizontalPadding()+p.Map.HorizontalBorder())
					}
					avail -= intrinsicSideExtras(n, vertical)
					if avail < 0 {
						avail = 0
					}
					availOK = true
				}
			}
			pct, pctErr := strconv.ParseFloat(strings.TrimSuffix(strings.TrimSpace(v), "%"), 64)
			if !availOK || pctErr != nil {
				return current
			}
			f = avail * pct / 100
		} else if unit != "px" && unit != "" {
			return current
		}
	}
	if strings.HasPrefix(prop, "min-") && current < f {
		return f
	}
	if strings.HasPrefix(prop, "max-") && current > f {
		return f
	}
	return current
}

func definiteSizeMissing(n *nodes.Node, vertical bool) bool {
	if n == nil {
		return false
	}
	_, ok := definiteContentSize(n, vertical)
	return !ok
}

func hasIntrinsicSizingKeyword(n *nodes.Node) bool {
	if n == nil {
		return false
	}
	for _, prop := range []string{"width", "height", "min-width", "max-width", "min-height", "max-height"} {
		if isIntrinsicSizingKeyword(rawPropertyValue(n, prop)) {
			return true
		}
	}
	return false
}

func absFillContentSize(n *nodes.Node, vertical bool) (float64, bool) {
	if n == nil {
		return 0, false
	}
	pos := strings.ToLower(strings.TrimSpace(n.Css("position")))
	if pos != "absolute" && pos != "fixed" {
		return 0, false
	}
	parent := positionedAncestor(n)
	if parent == nil {
		return 0, false
	}
	start, end := "left", "right"
	if vertical {
		start, end = "top", "bottom"
	}
	sv, ev := normalizeSizingValue(insetValue(n, start)), normalizeSizingValue(insetValue(n, end))
	if sv == "" || ev == "" || sv == "auto" || ev == "auto" {
		return 0, false
	}
	sf, _, serr := style.ParseLength(&n.Map, sv)
	ef, _, eerr := style.ParseLength(&n.Map, ev)
	if serr != nil || eerr != nil {
		return 0, false
	}
	cbW, okW := absoluteContainingBoxSize(parent, false)
	cbH, okH := absoluteContainingBoxSize(parent, true)
	if vertical {
		if !okH {
			return 0, false
		}
	} else if !okW {
		return 0, false
	}
	avail := cbW - sf - ef
	if vertical {
		avail = cbH - sf - ef
	}
	avail -= intrinsicSideExtras(n, vertical)
	if avail < 0 {
		avail = 0
	}
	return avail, true
}

func directTextIntrinsicHeight(n *nodes.Node, width float64) (float64, bool) {
	if n == nil || width <= 0 {
		return 0, false
	}
	var b strings.Builder
	for _, c := range n.Children {
		if c == nil {
			continue
		}
		if c.Type() == html.ElementNode {
			return 0, false
		}
		if c.Type() == html.TextNode {
			b.WriteString(c.Text)
		}
	}
	text := strings.Join(strings.Fields(b.String()), " ")
	if text == "" {
		return 0, false
	}
	_, _, fontSize := intrinsicTextSizes(n, text)
	advance := fontSize
	family := strings.ToLower(n.Css("font-family"))
	if !strings.Contains(family, "ahem") {
		advance *= 0.5
	}
	lines := 1
	lineW := 0.0
	space := advance
	for _, word := range strings.Fields(text) {
		ww := float64(utf8.RuneCountInString(word)) * advance
		if lineW > 0 && lineW+space+ww > width {
			lines++
			lineW = ww
		} else if lineW == 0 {
			lineW = ww
		} else {
			lineW += space + ww
		}
	}
	return float64(lines) * fontSize, true
}

// intrinsicBorderBoxSize resolves keyword sizes and keyword min/max
// constraints. It is only called when at least one sizing property uses an
// intrinsic keyword, so ordinary block layout keeps using the established
// paths.
func intrinsicBorderBoxSize(n *nodes.Node) (int, int, bool) {
	if n == nil || !hasIntrinsicSizingKeyword(n) {
		return 0, 0, false
	}
	minC, maxC, contentH, cok := intrinsicContentLimits(n)
	if !cok {
		minC, maxC, contentH = 0, 0, 0
	}
	rawW := normalizeSizingValue(rawPropertyValue(n, "width"))
	rawH := normalizeSizingValue(rawPropertyValue(n, "height"))
	display := strings.ToLower(strings.TrimSpace(n.Css("display")))
	float := strings.ToLower(strings.TrimSpace(n.Css("float")))

	contentW := math.Max(minC, 0)
	wok := false
	if rawW == "stretch" {
		if isFlexItem(n) && strings.Contains(strings.ToLower(n.ParentNode().Css("flex-direction")), "column") {
			if bw, ok := flexLineStretchSize(n, false); ok {
				contentW = bw - intrinsicBoxExtras(n, false)
				if contentW < 0 {
					contentW = 0
				}
				wok = true
			}
		}
		if !wok {
			if bw, ok := blockStretchSize(n, false); ok {
				contentW = bw - intrinsicBoxExtras(n, false)
				if contentW < 0 {
					contentW = 0
				}
				wok = true
			}
		}
		if !wok {
			if p := n.ParentNode(); p != nil {
				display := strings.ToLower(strings.TrimSpace(p.Css("display")))
				float := strings.ToLower(strings.TrimSpace(p.Css("float")))
				parentAuto := !isIntrinsicSizingKeyword(rawPropertyValue(p, "width")) && definiteSizeMissing(p, false)
				if parentAuto && (float == "left" || float == "right" || strings.HasPrefix(display, "inline")) {
					if _, pmax, _, ok := intrinsicContentLimits(p); ok {
						contentW = pmax - intrinsicSideExtras(n, false)
						if contentW < 0 {
							contentW = 0
						}
						wok = true
					}
				}
			}
		}
	}
	switch rawW {
	case "", "auto", "initial":
		if f, ok := absFillContentSize(n, false); ok {
			contentW, wok = f, true
		} else if isFlexItem(n) {
			if strings.Contains(strings.ToLower(n.ParentNode().Css("flex-direction")), "column") {
				if avail, ok := containingBlockAvailableContentSize(n, false); ok {
					contentW = avail
				} else {
					contentW = maxC
				}
			} else {
				contentW = maxC
			}
			wok = true
		} else if float == "left" || float == "right" || strings.HasPrefix(display, "inline") {
			if avail, ok := intrinsicAvailableContentSize(n, false); ok {
				contentW = clampIntrinsic(avail, minC, maxC)
			} else {
				contentW = maxC
			}
			wok = true
		} else if isIntrinsicSizingKeyword(rawH) {
			if avail, ok := containingBlockAvailableContentSize(n, false); ok {
				contentW = avail
			} else {
				contentW = maxC
			}
			wok = true
		}
	case "stretch":
		if !wok {
			if f, ok := resolveIntrinsicKeywordContent(n, "width", rawW, minC, maxC); ok {
				contentW, wok = f, true
			}
		}
	default:
		if f, ok := resolveIntrinsicKeywordContent(n, "width", rawW, minC, maxC); ok {
			contentW, wok = f, true
		} else if f, ok := definiteContentSize(n, false); ok {
			contentW, wok = f, true
		}
	}
	if !wok {
		if isFlexItem(n) {
			contentW = maxC
		} else {
			return 0, 0, false
		}
	}

	if wrappedH, wrappedOK := directTextIntrinsicHeight(n, contentW); wrappedOK {
		contentH = wrappedH
	}
	contentHResolved := contentH
	hok := false
	if rawH == "stretch" {
		useBlock := false
		if p := n.ParentNode(); p != nil {
			if _, def := definiteContentSize(p, true); def {
				useBlock = true
			}
		}
		if isFlexItem(n) && !strings.Contains(strings.ToLower(n.ParentNode().Css("flex-direction")), "column") {
			if bh, ok := flexLineStretchSize(n, true); ok {
				contentHResolved = bh - intrinsicBoxExtras(n, true)
				if contentHResolved < 0 {
					contentHResolved = 0
				}
				hok = true
			}
			useBlock = !hok
		}
		pos := strings.ToLower(strings.TrimSpace(n.Css("position")))
		if pos == "absolute" || pos == "fixed" {
			useBlock = false
		}
		if useBlock {
			if bh, ok := blockStretchSize(n, true); ok {
				contentHResolved = bh - intrinsicBoxExtras(n, true)
				if contentHResolved < 0 {
					contentHResolved = 0
				}
				hok = true
			}
		}
	}
	switch rawH {
	case "", "auto", "initial":
		if f, ok := absFillContentSize(n, true); ok {
			contentHResolved, hok = f, true
		} else if isFlexItem(n) && !strings.Contains(strings.ToLower(n.ParentNode().Css("flex-direction")), "column") {
			if avail, ok := intrinsicAvailableContentSize(n, true); ok {
				contentHResolved, hok = avail, true
			}
		}
	case "stretch":
		if !hok {
			if f, ok := resolveIntrinsicKeywordContent(n, "height", rawH, contentH, contentH); ok {
				contentHResolved, hok = f, true
			}
		}
	default:
		if f, ok := resolveIntrinsicKeywordContent(n, "height", rawH, contentH, contentH); ok {
			contentHResolved, hok = f, true
		} else if f, ok := definiteContentSize(n, true); ok {
			contentHResolved, hok = f, true
		}
	}

	contentW = constrainIntrinsicContent(n, "min-width", contentW, minC, maxC)
	contentW = constrainIntrinsicContent(n, "max-width", contentW, minC, maxC)
	contentHResolved = constrainIntrinsicContent(n, "min-height", contentHResolved, contentH, contentH)
	contentHResolved = constrainIntrinsicContent(n, "max-height", contentHResolved, contentH, contentH)

	w := contentW + intrinsicBoxExtras(n, false)
	h := contentHResolved + intrinsicBoxExtras(n, true)
	if !hok && contentHResolved == contentH {
		h = contentH + intrinsicBoxExtras(n, true)
	}
	return int(math.Round(w)), int(math.Round(h)), true
}

func replacedKeywordContentSize(n *nodes.Node, prop string, ratio, natural, other float64, otherDefinite bool, availDefinite bool, avail float64) (float64, bool) {
	v := normalizeSizingValue(rawPropertyValue(n, prop))
	vertical := strings.Contains(prop, "height")
	switch v {
	case "":
		return 0, false
	case "auto", "initial":
		return 0, false
	case "min-content", "max-content", "fit-content":
		if vertical {
			if otherDefinite && ratio > 0 {
				return other / ratio, true
			}
			return natural, true
		}
		if otherDefinite && ratio > 0 {
			return other * ratio, true
		}
		return natural, true
	case "stretch":
		if availDefinite {
			return avail, true
		}
		if strings.HasPrefix(prop, "max-") {
			return math.Inf(1), true
		}
		return 0, true
	}
	f, unit, err := style.ParseLength(&n.Map, v)
	if err != nil || (unit != "px" && unit != "") {
		return 0, false
	}
	return f, true
}

// replacedKeywordBoxSize resolves intrinsic keyword sizes on replaced
// elements while preserving their intrinsic aspect ratio.
func replacedKeywordBoxSize(n *nodes.Node) (float64, float64, bool) {
	if n == nil || !isReplacedElementTag(n.Data()) || !hasIntrinsicSizingKeyword(n) {
		return 0, 0, false
	}
	iw, ih, ratio, ok := replacedIntrinsicSize(n)
	if !ok {
		return 0, 0, false
	}
	if ratio <= 0 {
		ratio = 1
	}
	if iw <= 0 && ih > 0 {
		iw = ih * ratio
	}
	if ih <= 0 && iw > 0 {
		ih = iw / ratio
	}
	rawW := normalizeSizingValue(rawPropertyValue(n, "width"))
	rawH := normalizeSizingValue(rawPropertyValue(n, "height"))
	availW, availWDef := containingBlockAvailableContentSize(n, false)
	availH, availHDef := containingBlockAvailableContentSize(n, true)
	if p := n.ParentNode(); p != nil {
		if _, ok := definiteContentSize(p, false); !ok {
			availWDef = false
		}
		if _, ok := definiteContentSize(p, true); !ok {
			availHDef = false
		}
	}

	w, h := iw, ih
	wDriven, hDriven := false, false
	heightDefinite := false
	if f, fok := definiteContentSize(n, true); fok {
		h, hDriven, heightDefinite = f, true, true
	} else if rawH == "stretch" && availHDef {
		h, hDriven = availH, true
	}
	widthDefinite := false
	if f, fok := definiteContentSize(n, false); fok {
		w, wDriven, widthDefinite = f, true, true
	} else if rawW == "stretch" && availWDef {
		w, wDriven = availW, true
	}
	if !hDriven && wDriven && ratio > 0 {
		h, hDriven = w/ratio, true
	}
	if !hDriven && ratio > 0 && isIntrinsicKeyword(rawW) {
		h, hDriven = w/ratio, true
	}
	if rawW == "stretch" && !availWDef {
		w, wDriven = iw, false
	}
	if rawH == "stretch" && !availHDef {
		h, hDriven = ih, false
	}

	hConstrained := false
	if cf, cok := replacedKeywordContentSize(n, "min-height", ratio, ih, w, widthDefinite, availHDef, availH); cok {
		if cf > h {
			h, hConstrained = cf, true
		}
	}
	if cf, cok := replacedKeywordContentSize(n, "max-height", ratio, ih, w, widthDefinite, availHDef, availH); cok {
		if h > cf {
			h, hConstrained = cf, true
		}
	}
	if !widthDefinite && !wDriven {
		w = h * ratio
	}

	wConstrained := false
	otherH := heightDefinite || hConstrained
	if cf, cok := replacedKeywordContentSize(n, "min-width", ratio, iw, h, otherH, availWDef, availW); cok {
		if cf > w {
			w, wConstrained = cf, true
		}
	}
	if cf, cok := replacedKeywordContentSize(n, "max-width", ratio, iw, h, otherH, availWDef, availW); cok {
		if w > cf {
			w, wConstrained = cf, true
		}
	}

	if wConstrained {
		if !heightDefinite || hConstrained {
			h = w / ratio
		}
	} else if hConstrained && !widthDefinite {
		w = h * ratio
	}
	if w < 0 {
		w = 0
	}
	if h < 0 {
		h = 0
	}
	return w + intrinsicBoxExtras(n, false), h + intrinsicBoxExtras(n, true), true
}
