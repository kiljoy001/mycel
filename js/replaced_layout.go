package js

import (
	"bytes"
	"encoding/base64"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"math"
	"regexp"
	"strconv"
	"strings"

	"golang.org/x/net/html"

	"github.com/psilva261/mycel/nodes"
	"github.com/psilva261/mycel/style"
)

func isReplacedElementTag(tag string) bool {
	switch strings.ToLower(tag) {
	case "canvas", "img", "video", "audio", "iframe", "embed", "object", "input":
		return true
	}
	return false
}

func isKeywordSize(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "", "auto", "min-content", "max-content", "fit-content", "stretch",
		"-webkit-fill-available", "-moz-available":
		return true
	}
	return false
}

func replacedSideLength(n *nodes.Node, prop string) float64 {
	if f, _, err := style.ParseLength(&n.Map, n.Css(prop)); err == nil {
		return f
	}
	return 0
}

func replacedAvailableSize(n *nodes.Node, vertical bool) (float64, bool) {
	avail, ok := containingBlockContentSize(n.ParentNode(), vertical)
	if !ok {
		return 0, false
	}
	if vertical {
		avail -= replacedSideLength(n, "margin-top") + replacedSideLength(n, "margin-bottom")
		avail -= float64(n.Map.VerticalPadding() + n.Map.VerticalBorder())
	} else {
		avail -= replacedSideLength(n, "margin-left") + replacedSideLength(n, "margin-right")
		avail -= float64(n.Map.HorizontalPadding() + n.Map.HorizontalBorder())
	}
	if avail < 0 {
		avail = 0
	}
	return avail, true
}

func replacedKeywordValueDef(n *nodes.Node, prop string, intrinsic, other, ratio float64) (float64, bool) {
	v := strings.ToLower(strings.TrimSpace(n.Css(prop)))
	switch v {
	case "stretch", "-webkit-fill-available", "-moz-available":
		vertical := strings.Contains(prop, "height")
		if avail, ok := replacedAvailableSize(n, vertical); ok {
			return avail, true
		}
		if strings.HasPrefix(prop, "min-") {
			return 0, true
		}
		if strings.HasPrefix(prop, "max-") {
			return 0, false
		}
	}
	if other > 0 && ratio > 0 {
		if strings.Contains(prop, "width") {
			return other * ratio, true
		}
		return other / ratio, true
	}
	return intrinsic, true
}

func replacedKeywordValue(n *nodes.Node, prop string, intrinsic, other, ratio float64) float64 {
	f, _ := replacedKeywordValueDef(n, prop, intrinsic, other, ratio)
	return f
}

func widthHeightFromHTMLAttributeOnly(n *nodes.Node, prop string) bool {
	if n == nil || n.Attr(prop) == "" {
		return false
	}
	d, ok := n.Map.Declarations[prop]
	if !ok {
		return false
	}
	if d.Specificity != [3]int{} {
		return false
	}
	return inlineStyleValue(n, prop) == ""
}

func resolveReplacedCSSLength(n *nodes.Node, prop string, intrinsic float64) (float64, bool, bool) {
	if widthHeightFromHTMLAttributeOnly(n, prop) {
		return intrinsic, false, true
	}
	v := strings.TrimSpace(n.Css(prop))
	if iv := strings.TrimSpace(inlineStyleValue(n, prop)); iv != "" {
		if f, _, err := style.ParseLength(&n.Map, iv); err == nil {
			if cf, _, cerr := style.ParseLength(&n.Map, v); cerr != nil || math.Abs(f-cf) > 0.0001 {
				v = iv
			}
		}
	}
	if isKeywordSize(v) {
		return replacedKeywordValue(n, prop, intrinsic, 0, 0), false, true
	}
	if f, unit, err := style.ParseLength(&n.Map, v); err == nil {
		if unit == "%" {
			vertical := strings.Contains(prop, "height")
			pct, perr := strconv.ParseFloat(strings.TrimSpace(strings.TrimSuffix(v, "%")), 64)
			base, ok := containingBlockContentSize(n.ParentNode(), vertical)
			if perr == nil && ok {
				return base * pct / 100, true, true
			}
			return 0, false, false
		}
		return f, true, true
	}
	return 0, false, false
}

func dataURIImageSize(src string) (float64, float64, bool) {
	src = strings.TrimSpace(src)
	if !strings.HasPrefix(strings.ToLower(src), "data:image/") {
		return 0, 0, false
	}
	comma := strings.Index(src, ",")
	if comma < 0 {
		return 0, 0, false
	}
	meta, payload := src[:comma], src[comma+1:]
	if !strings.Contains(strings.ToLower(meta), ";base64") {
		return 0, 0, false
	}
	raw, err := base64.StdEncoding.DecodeString(payload)
	if err != nil {
		return 0, 0, false
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 {
		return 0, 0, false
	}
	return float64(cfg.Width), float64(cfg.Height), true
}

func decodePercentEscapes(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '%' && i+2 < len(s) {
			hi, ok1 := hexVal(s[i+1])
			lo, ok2 := hexVal(s[i+2])
			if ok1 && ok2 {
				b.WriteByte(hi<<4 | lo)
				i += 2
				continue
			}
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

func hexVal(c byte) (byte, bool) {
	switch {
	case c >= '0' && c <= '9':
		return c - '0', true
	case c >= 'a' && c <= 'f':
		return c - 'a' + 10, true
	case c >= 'A' && c <= 'F':
		return c - 'A' + 10, true
	}
	return 0, false
}

func svgDataURISize(src string) (w, h, ratio float64, hasSize, hasRatio, ok bool) {
	low := strings.ToLower(strings.TrimSpace(src))
	if !strings.Contains(low, "data:image/svg+xml") {
		return 0, 0, 0, false, false, false
	}
	comma := strings.Index(src, ",")
	if comma < 0 {
		return 0, 0, 0, false, false, false
	}
	payload := src[comma+1:]
	payload = decodePercentEscapes(payload)
	tagStart := strings.Index(strings.ToLower(payload), "<svg")
	if tagStart < 0 {
		return 0, 0, 0, false, false, false
	}
	tag := payload[tagStart:]
	if end := strings.Index(tag, ">"); end >= 0 {
		tag = tag[:end]
	}
	lt := strings.ToLower(tag)
	attr := func(name string) string {
		i := strings.Index(lt, strings.ToLower(name)+"=")
		if i < 0 {
			return ""
		}
		rest := tag[i+len(name)+1:]
		rest = strings.TrimSpace(rest)
		if len(rest) == 0 {
			return ""
		}
		if rest[0] == '\'' || rest[0] == '"' {
			q := rest[0]
			rest = rest[1:]
			if j := strings.IndexByte(rest, q); j >= 0 {
				return rest[:j]
			}
			return rest
		}
		if j := strings.IndexAny(rest, " \t\r\n"); j >= 0 {
			return rest[:j]
		}
		return rest
	}
	parseDim := func(v string) float64 {
		v = strings.TrimSpace(strings.ToLower(v))
		v = strings.TrimSuffix(v, "px")
		f, err := strconv.ParseFloat(strings.TrimSpace(v), 64)
		if err != nil || f < 0 {
			return 0
		}
		return f
	}
	w, h = parseDim(attr("width")), parseDim(attr("height"))
	vb := strings.Fields(attr("viewBox"))
	if len(vb) == 4 {
		vw, e1 := strconv.ParseFloat(vb[2], 64)
		vh, e2 := strconv.ParseFloat(vb[3], 64)
		if e1 == nil && e2 == nil && vw > 0 && vh > 0 {
			ratio, hasRatio = vw/vh, true
		}
	}
	if w > 0 || h > 0 {
		hasSize = true
	} else if !hasRatio {
		w, h, hasSize = 300, 150, true
	}
	return w, h, ratio, hasSize, hasRatio, true
}

func replacedIntrinsicSize(n *nodes.Node) (float64, float64, float64, bool) {
	tag := strings.ToLower(n.Data())
	var w, h float64
	switch tag {
	case "canvas", "video", "iframe", "embed", "object":
		w, h = 300, 150
	case "img":
		w, h = 0, 0
	default:
		w, h = 300, 150
	}
	parseAttr := func(name string) float64 {
		s := strings.TrimSpace(n.Attr(name))
		if s == "" {
			return 0
		}
		f, err := strconv.ParseFloat(s, 64)
		if err != nil || f < 0 {
			return 0
		}
		return f
	}
	if aw := parseAttr("width"); aw > 0 {
		w = aw
	}
	if ah := parseAttr("height"); ah > 0 {
		h = ah
	}
	forceNoRatio := false
	svgRatio := 0.0
	svgHasRatio := false
	if tag == "img" && (w <= 0 || h <= 0) {
		if dw, dh, ok := dataURIImageSize(n.Attr("src")); ok {
			w, h = dw, dh
		} else if dw, dh, sr, hasSize, hasRatio, ok := svgDataURISize(n.Attr("src")); ok {
			if hasSize {
				w, h = dw, dh
				if !hasRatio {
					forceNoRatio = true
				}
			}
			svgRatio, svgHasRatio = sr, hasRatio
		}
	}
	ar := strings.ToLower(strings.TrimSpace(n.Css("aspect-ratio")))
	hasCSSRatio := ar != "" && ar != "auto"
	if w <= 0 || h <= 0 {
		display := strings.ToLower(strings.TrimSpace(n.Css("display")))
		if tag != "img" || (!hasCSSRatio && !svgHasRatio) {
			return 0, 0, 0, false
		}
		if !svgHasRatio && !strings.Contains(display, "block") {
			return 0, 0, 0, false
		}
	}
	ratio := 1.0
	if w > 0 && h > 0 {
		ratio = w / h
	}
	if forceNoRatio {
		ratio = 0
	} else if (tag == "video" || tag == "iframe") && parseAttr("width") == 0 && parseAttr("height") == 0 {
		if !hasCSSRatio {
			ratio = 0
		}
	}
	if svgHasRatio {
		ratio = svgRatio
	}
	if hasCSSRatio {
		parts := strings.Split(ar, "/")
		if len(parts) == 2 {
			rw, e1 := strconv.ParseFloat(strings.TrimSpace(parts[0]), 64)
			rh, e2 := strconv.ParseFloat(strings.TrimSpace(parts[1]), 64)
			if e1 == nil && e2 == nil && rw > 0 && rh > 0 {
				ratio = rw / rh
			}
		}
	}
	return w, h, ratio, true
}

func replacedConstraintValue(n *nodes.Node, prop string, intrinsic, other, ratio float64) (float64, bool) {
	v := strings.TrimSpace(n.Css(prop))
	if v == "" || strings.EqualFold(v, "auto") || strings.EqualFold(v, "none") {
		return 0, false
	}
	if isKeywordSize(v) {
		f, applies := replacedKeywordValueDef(n, prop, intrinsic, other, ratio)
		if strings.HasPrefix(prop, "max-") && !applies {
			return 0, false
		}
		return f, true
	}
	f, _, ok := resolveReplacedCSSLength(n, prop, intrinsic)
	return f, ok
}

func replacedBorderBoxAspectSize(n *nodes.Node, iw, ih, ratio float64) (float64, float64, bool) {
	if n == nil || ratio <= 0 {
		return 0, 0, false
	}
	minWDir, hasMinW := replacedConstraintValue(n, "min-width", iw, 0, ratio)
	maxWDir, hasMaxW := replacedConstraintValue(n, "max-width", iw, 0, ratio)
	minHDir, hasMinH := replacedConstraintValue(n, "min-height", ih, 0, ratio)
	maxHDir, hasMaxH := replacedConstraintValue(n, "max-height", ih, 0, ratio)
	if !hasMinW && !hasMaxW && !hasMinH && !hasMaxH {
		return 0, 0, false
	}
	w0 := iw + float64(n.Map.HorizontalPadding()+n.Map.HorizontalBorder())
	h0 := w0 / ratio
	if h0 <= 0 {
		h0 = ih + float64(n.Map.VerticalPadding()+n.Map.VerticalBorder())
	}
	w, h := w0, h0
	minW, maxW := 0.0, math.Inf(1)
	minH, maxH := 0.0, math.Inf(1)
	if hasMinW {
		minW = minWDir
	}
	if hasMaxW {
		maxW = maxWDir
	}
	if hasMinH {
		minH = minHDir
	}
	if hasMaxH {
		maxH = maxHDir
	}
	if maxW < minW {
		maxW = minW
	}
	if maxH < minH {
		maxH = minH
	}
	switch {
	case w > maxW && h > maxH:
		if maxW/w <= maxH/h {
			w = maxW
			h = w * h0 / w0
		} else {
			h = maxH
			w = h * w0 / h0
		}
	case w > maxW:
		w = maxW
		h = w * h0 / w0
	case h > maxH:
		h = maxH
		w = h * w0 / h0
	case w < minW && h < minH:
		if minW/w <= minH/h {
			h = minH
			w = h * w0 / h0
		} else {
			w = minW
			h = w * h0 / w0
		}
	case w < minW:
		w = minW
		h = w * h0 / w0
	case h < minH:
		h = minH
		w = h * w0 / h0
	}
	if w < 0 {
		w = 0
	}
	if h < 0 {
		h = 0
	}
	return w, h, true
}

func absoluteSVGRatioSize(n *nodes.Node, ratio float64) (float64, float64, bool) {
	if n == nil || ratio <= 0 {
		return 0, 0, false
	}
	pos := strings.ToLower(strings.TrimSpace(n.Css("position")))
	if pos != "absolute" && pos != "fixed" {
		return 0, 0, false
	}
	if strings.Contains(inlineOrCssValue(n, "display"), "table") {
		return 0, 0, false
	}
	parent := positionedAncestor(n)
	if parent == nil {
		return 0, 0, false
	}
	cbW, ok := absoluteContainingBoxSize(parent, false)
	if !ok {
		return 0, 0, false
	}
	avail := cbW
	left, right := strings.TrimSpace(insetValue(n, "left")), strings.TrimSpace(insetValue(n, "right"))
	leftAuto := left == "" || strings.EqualFold(left, "auto")
	rightAuto := right == "" || strings.EqualFold(right, "auto")
	if !leftAuto && !rightAuto {
		lf, _, e1 := style.ParseLength(&n.Map, left)
		rf, _, e2 := style.ParseLength(&n.Map, right)
		if e1 == nil && e2 == nil {
			avail -= lf + rf
		}
	}
	avail -= replacedSideLength(n, "margin-left") + replacedSideLength(n, "margin-right")
	if avail <= 0 {
		return 0, 0, false
	}
	contentW := avail - float64(n.Map.HorizontalPadding()+n.Map.HorizontalBorder())
	if contentW <= 0 {
		return 0, 0, false
	}
	contentH := contentW / ratio
	h := contentH + float64(n.Map.VerticalPadding()+n.Map.VerticalBorder())
	return avail, h, true
}

func replacedBoundingSize(n *nodes.Node) (float64, float64, bool) {
	if n == nil || !isReplacedElementTag(n.Data()) {
		return 0, 0, false
	}
	iw, ih, ratio, ok := replacedIntrinsicSize(n)
	if !ok {
		return 0, 0, false
	}
	wRaw := strings.ToLower(strings.TrimSpace(n.Css("width")))
	hRaw := strings.ToLower(strings.TrimSpace(n.Css("height")))
	ar := strings.ToLower(strings.TrimSpace(n.Css("aspect-ratio")))
	if n.Map.BoxSizing() == "border-box" && ar != "" && ar != "auto" &&
		(wRaw == "" || wRaw == "auto") && (hRaw == "" || hRaw == "auto") {
		if bw, bh, ok := replacedBorderBoxAspectSize(n, iw, ih, ratio); ok {
			return bw, bh, true
		}
	}
	if taggedImgNoIntrinsic := strings.EqualFold(n.Data(), "img") && iw <= 0 && ih <= 0 && ratio > 0 &&
		(wRaw == "" || wRaw == "auto") && (hRaw == "" || hRaw == "auto"); taggedImgNoIntrinsic {
		if bw, bh, ok := absoluteSVGRatioSize(n, ratio); ok {
			return bw, bh, true
		}
	}
	w, wExplicit, okW := resolveReplacedCSSLength(n, "width", iw)
	h, hExplicit, okH := resolveReplacedCSSLength(n, "height", ih)
	if !okW || !okH {
		return 0, 0, false
	}
	switch {
	case wExplicit && hExplicit:
	case wExplicit:
		if ratio > 0 {
			h = w / ratio
		}
	case hExplicit:
		if ratio > 0 {
			w = h * ratio
		}
	default:
		wRaw := strings.ToLower(strings.TrimSpace(n.Css("width")))
		hRaw := strings.ToLower(strings.TrimSpace(n.Css("height")))
		wStretch := wRaw == "stretch" || wRaw == "-webkit-fill-available" || wRaw == "-moz-available"
		hStretch := hRaw == "stretch" || hRaw == "-webkit-fill-available" || hRaw == "-moz-available"
		switch {
		case wStretch && hStretch:
			// Keep the available sizes from each axis.
		case wStretch:
			if ratio > 0 {
				h = w / ratio
			}
		case hStretch:
			if ratio > 0 {
				w = h * ratio
			}
		default:
			if iw <= 0 && ih > 0 && ratio > 0 {
				w = ih * ratio
				h = ih
			} else {
				w = iw
				if ratio > 0 {
					h = w / ratio
				}
			}
		}
	}
	otherH := 0.0
	if hExplicit {
		otherH = h
	}
	minWDir, hasMinWD := replacedConstraintValue(n, "min-width", iw, otherH, ratio)
	maxWDir, hasMaxWD := replacedConstraintValue(n, "max-width", iw, otherH, ratio)
	otherW := 0.0
	if wExplicit {
		otherW = w
	}
	minHDir, hasMinHD := replacedConstraintValue(n, "min-height", ih, otherW, ratio)
	maxHDir, hasMaxHD := replacedConstraintValue(n, "max-height", ih, otherW, ratio)
	// Direct constraints on the preferred axis win over transferred constraints.
	if hasMinWD && w < minWDir {
		w = minWDir
	}
	if hasMaxWD && w > maxWDir && (!hasMinWD || maxWDir >= minWDir) {
		w = maxWDir
	}
	if hasMinWD && hasMaxWD && minWDir > maxWDir {
		w = minWDir
	}
	if hasMinHD && ratio > 0 {
		req := minHDir * ratio
		if w < req {
			if hasMaxWD && req > maxWDir {
				w = maxWDir
			} else {
				w = req
			}
		}
	}
	if hasMaxHD && ratio > 0 {
		req := maxHDir * ratio
		if w > req && (!hasMinHD || req >= minHDir) {
			if hasMinWD && req < minWDir {
				w = minWDir
			} else {
				w = req
			}
		}
	}
	if !hExplicit && ratio > 0 {
		h = w / ratio
	}
	if hasMinHD && h < minHDir {
		h = minHDir
	}
	if hasMaxHD && h > maxHDir && (!hasMinHD || maxHDir >= minHDir) {
		h = maxHDir
	}
	if hasMinHD && hasMaxHD && minHDir > maxHDir {
		h = minHDir
	}
	if ratio > 0 {
		transferred := w / ratio
		if intrinsicKeywordSize(n.Css("max-height")) && h > transferred {
			h = transferred
		}
		if intrinsicKeywordSize(n.Css("min-height")) && h < transferred {
			h = transferred
		}
	}
	if math.IsNaN(w) || math.IsNaN(h) || w < 0 || h < 0 {
		return 0, 0, false
	}
	w += float64(n.Map.HorizontalPadding() + n.Map.HorizontalBorder())
	h += float64(n.Map.VerticalPadding() + n.Map.VerticalBorder())
	return w, h, true
}

func effectiveWritingMode(n *nodes.Node) string {
	for p := n; p != nil; p = p.ParentNode() {
		v := strings.ToLower(strings.TrimSpace(p.Css("writing-mode")))
		switch v {
		case "horizontal-tb", "vertical-rl", "vertical-lr", "sideways-rl", "sideways-lr":
			return v
		}
	}
	return "horizontal-tb"
}

func establishesBFC(n *nodes.Node) bool {
	if n == nil {
		return false
	}
	switch strings.ToLower(strings.TrimSpace(n.Css("display"))) {
	case "flow-root", "inline-block", "inline-flex", "inline-grid", "table", "table-cell",
		"table-caption", "flex", "grid":
		return true
	}
	if o := strings.ToLower(strings.TrimSpace(n.Css("overflow"))); o != "" && o != "visible" && o != "clip" {
		return true
	}
	if f := strings.ToLower(strings.TrimSpace(n.Css("float"))); f != "" && f != "none" {
		return true
	}
	switch strings.ToLower(strings.TrimSpace(n.Css("position"))) {
	case "absolute", "fixed":
		return true
	}
	return false
}

func borderSideWidth(n *nodes.Node, side string) float64 {
	if n == nil {
		return 0
	}
	if bw := strings.ToLower(strings.TrimSpace(n.Css("border-" + side + "-width"))); bw != "" {
		switch bw {
		case "thin":
			return 1
		case "medium":
			return 3
		case "thick":
			return 5
		}
	}
	if f, _, err := style.ParseLength(&n.Map, n.Css("border-"+side+"-width")); err == nil && f > 0 {
		return f
	}
	if bs := strings.ToLower(strings.TrimSpace(n.Css("border-" + side + "-style"))); bs != "" && bs != "none" && bs != "hidden" {
		return 3
	}
	for _, prop := range []string{"border-" + side, "border"} {
		fields := strings.Fields(strings.TrimSpace(n.Css(prop)))
		hasStyle := false
		for _, f := range fields {
			lf := strings.ToLower(f)
			if lf == "none" || lf == "hidden" {
				return 0
			}
			switch lf {
			case "solid", "dashed", "dotted", "double", "groove", "ridge", "inset", "outset":
				hasStyle = true
			}
			if w, unit, err := style.ParseLength(&n.Map, f); err == nil && unit != "%" {
				if w > 0 {
					return w
				}
			}
		}
		if hasStyle {
			return 3
		}
	}
	return 0
}

func sideBoxSpace(n *nodes.Node, side string) float64 {
	if n == nil {
		return 0
	}
	pad, _, _ := style.ParseLength(&n.Map, n.Css("padding-"+side))
	return pad + borderSideWidth(n, side)
}

func containingBlockContentSize(parent *nodes.Node, vertical bool) (float64, bool) {
	if parent == nil {
		return 0, false
	}
	if hasIntrinsicSizingKeyword(parent) {
		bw, bh, ok := intrinsicBorderBoxSize(parent)
		if ok {
			if vertical {
				f := float64(bh) - float64(parent.Map.VerticalPadding()+parent.Map.VerticalBorder())
				if f < 0 {
					f = 0
				}
				return f, true
			}
			f := float64(bw) - float64(parent.Map.HorizontalPadding()+parent.Map.HorizontalBorder())
			if f < 0 {
				f = 0
			}
			return f, true
		}
	}
	prop := "width"
	if vertical {
		prop = "height"
	}
	rawParentSize := normalizeSizingValue(rawPropertyValue(parent, prop))
	pos := strings.ToLower(strings.TrimSpace(parent.Css("position")))
	if (rawParentSize == "" || rawParentSize == "auto" || rawParentSize == "initial") &&
		(pos == "absolute" || pos == "fixed") {
		if bw, bh, ok := elementBoxSizeInternal(parent, false); ok {
			if vertical {
				f := float64(bh) - float64(parent.Map.VerticalPadding()+parent.Map.VerticalBorder())
				if f < 0 {
					f = 0
				}
				return f, true
			}
			f := float64(bw) - float64(parent.Map.HorizontalPadding()+parent.Map.HorizontalBorder())
			if f < 0 {
				f = 0
			}
			return f, true
		}
	}
	if vertical {
		prop = "height"
	}
	val := ""
	if d, ok := parent.Map.Declarations[prop]; ok {
		val = d.Val
	}
	if strings.TrimSpace(val) == "" {
		for _, d := range parseInlineStyle(parent.Attr("style")) {
			if strings.EqualFold(d.prop, prop) {
				val = d.val
				break
			}
		}
	}
	if strings.TrimSpace(val) != "" {
		v := strings.ToLower(strings.TrimSpace(val))
		if v != "" && v != "auto" && !isKeywordSize(v) {
			if f, unit, err := style.ParseLength(&parent.Map, val); err == nil {
				if unit == "%" {
					pct, perr := strconv.ParseFloat(strings.TrimSpace(strings.TrimSuffix(v, "%")), 64)
					base, ok := containingBlockContentSize(parent.ParentNode(), vertical)
					if perr != nil || !ok {
						return 0, false
					}
					f = base * pct / 100
				} else if unit != "px" && unit != "" {
					return 0, false
				}
				if parent.Map.BoxSizing() == "border-box" {
					if vertical {
						f -= float64(parent.Map.VerticalPadding() + parent.Map.VerticalBorder())
					} else {
						f -= float64(parent.Map.HorizontalPadding() + parent.Map.HorizontalBorder())
					}
					if f < 0 {
						f = 0
					}
				}
				return f, true
			}
		}
	}
	if vertical {
		if mh := applyDeclaredBoxConstraint(parent, "min-height", 0, true); mh > 0 {
			return mh, true
		}
		if h := parent.Style().Height(); h > 0 {
			return float64(h), true
		}
	} else {
		if mw := applyDeclaredBoxConstraint(parent, "min-width", 0, false); mw > 0 {
			return mw, true
		}
		if w := parent.Style().Width(); w > 0 {
			return float64(w), true
		}
	}
	return 0, false
}

func absoluteContainingBoxSize(parent *nodes.Node, vertical bool) (float64, bool) {
	sz, ok := containingBlockContentSize(parent, vertical)
	if !ok {
		return 0, false
	}
	if vertical {
		sz += float64(parent.Map.VerticalPadding())
	} else {
		sz += float64(parent.Map.HorizontalPadding())
	}
	return sz, true
}

func blockAvailableContentWidth(n *nodes.Node) (float64, bool) {
	if n == nil {
		return 0, false
	}
	p := n.ParentNode()
	if p == nil {
		return 0, false
	}
	if cw, ok := containingBlockContentSize(p, false); ok {
		return cw, true
	}
	if pw, ok := blockAvailableContentWidth(p); ok {
		cw := pw - float64(p.Map.HorizontalPadding()+p.Map.HorizontalBorder())
		if cw >= 0 {
			return cw, true
		}
	}
	return 0, false
}

func inlineOrCssValue(n *nodes.Node, prop string) string {
	if v := strings.ToLower(strings.TrimSpace(rawPropertyValue(n, prop))); v != "" {
		return v
	}
	return strings.ToLower(strings.TrimSpace(n.Css(prop)))
}

func absoluteFillSize(n *nodes.Node) (int, int, bool) {
	if n == nil {
		return 0, 0, false
	}
	pos := strings.ToLower(strings.TrimSpace(n.Css("position")))
	if pos != "absolute" && pos != "fixed" {
		return 0, 0, false
	}
	parent := positionedAncestor(n)
	if parent == nil {
		return 0, 0, false
	}
	wRaw := normalizeSizingValue(n.Css("width"))
	hRaw := normalizeSizingValue(n.Css("height"))
	if strings.EqualFold(normalizeSizingValue(rawPropertyValue(n, "width")), "initial") {
		wRaw = "auto"
	}
	if strings.EqualFold(normalizeSizingValue(rawPropertyValue(n, "height")), "initial") {
		hRaw = "auto"
	}
	if !(wRaw == "" || wRaw == "auto" || wRaw == "initial") || !(hRaw == "" || hRaw == "auto" || hRaw == "initial") {
		return 0, 0, false
	}
	left, right := strings.TrimSpace(insetValue(n, "left")), strings.TrimSpace(insetValue(n, "right"))
	top, bottom := strings.TrimSpace(insetValue(n, "top")), strings.TrimSpace(insetValue(n, "bottom"))
	if left == "" || right == "" || top == "" || bottom == "" ||
		strings.EqualFold(left, "auto") || strings.EqualFold(right, "auto") ||
		strings.EqualFold(top, "auto") || strings.EqualFold(bottom, "auto") {
		return 0, 0, false
	}
	lf, _, e1 := style.ParseLength(&n.Map, left)
	rf, _, e2 := style.ParseLength(&n.Map, right)
	tf, _, e3 := style.ParseLength(&n.Map, top)
	bf, _, e4 := style.ParseLength(&n.Map, bottom)
	if e1 != nil || e2 != nil || e3 != nil || e4 != nil {
		return 0, 0, false
	}
	cbW, okW := absoluteContainingBoxSize(parent, false)
	cbH, okH := absoluteContainingBoxSize(parent, true)
	if !okW || !okH {
		return 0, 0, false
	}
	availW := cbW - lf - rf
	availH := cbH - tf - bf
	if availW < 0 {
		availW = 0
	}
	if availH < 0 {
		availH = 0
	}
	w := availW - replacedSideLength(n, "margin-left") - replacedSideLength(n, "margin-right")
	h := availH - replacedSideLength(n, "margin-top") - replacedSideLength(n, "margin-bottom")
	minW := float64(n.Map.HorizontalPadding() + n.Map.HorizontalBorder())
	minH := float64(n.Map.VerticalPadding() + n.Map.VerticalBorder())
	if w < minW {
		w = minW
	}
	if h < minH {
		h = minH
	}
	for _, pair := range []struct {
		prop string
		val  *float64
		vert bool
	}{
		{"min-width", &w, false}, {"max-width", &w, false},
		{"min-height", &h, true}, {"max-height", &h, true},
	} {
		v := strings.TrimSpace(n.Css(pair.prop))
		if v == "" || strings.EqualFold(v, "auto") || strings.EqualFold(v, "none") {
			continue
		}
		if f, unit, err := style.ParseLength(&n.Map, v); err == nil && unit != "%" {
			if strings.HasPrefix(pair.prop, "min-") && *pair.val < f {
				*pair.val = f
			}
			if strings.HasPrefix(pair.prop, "max-") && *pair.val > f {
				*pair.val = f
			}
		}
	}
	return int(math.Round(w)), int(math.Round(h)), true
}

func blockAxisSides(n *nodes.Node) (vertical bool, start, end string) {
	switch effectiveWritingMode(n) {
	case "vertical-rl", "sideways-rl":
		return false, "right", "left"
	case "vertical-lr", "sideways-lr":
		return false, "left", "right"
	default:
		return true, "top", "bottom"
	}
}

func blockStretchMargins(n *nodes.Node, vertical bool) float64 {
	prop := "width"
	if vertical {
		prop = "height"
	}
	if !strings.EqualFold(strings.TrimSpace(n.Css(prop)), "stretch") || isReplacedElementTag(n.Data()) {
		return 0
	}
	parent := n.ParentNode()
	if parent == nil {
		return 0
	}
	blockVertical, startSide, endSide := blockAxisSides(parent)
	var sides []string
	if vertical == blockVertical {
		if establishesBFC(parent) {
			sides = []string{startSide, endSide}
		} else {
			if sideBoxSpace(parent, startSide) > 0 {
				sides = append(sides, startSide)
			}
			if sideBoxSpace(parent, endSide) > 0 {
				sides = append(sides, endSide)
			}
		}
	} else {
		if vertical {
			sides = []string{"top", "bottom"}
		} else {
			sides = []string{"left", "right"}
		}
	}
	var total float64
	for _, side := range sides {
		total += replacedSideLength(n, "margin-"+side)
	}
	return total
}

func flexItemAlignStretches(n *nodes.Node) bool {
	if n == nil {
		return false
	}
	self := strings.ToLower(strings.TrimSpace(n.Css("align-self")))
	if self != "" && self != "auto" {
		return self == "stretch"
	}
	p := n.ParentNode()
	if p == nil {
		return false
	}
	align := strings.ToLower(strings.TrimSpace(p.Css("align-items")))
	return align == "" || align == "normal" || align == "stretch"
}

func flexLineStretchSize(n *nodes.Node, vertical bool) (float64, bool) {
	return flexLineCrossSize(n, vertical, false)
}

func flexLineCrossSize(n *nodes.Node, vertical bool, allowAuto bool) (float64, bool) {
	if n == nil {
		return 0, false
	}
	prop := "width"
	if vertical {
		prop = "height"
	}
	raw := strings.ToLower(strings.TrimSpace(rawPropertyValue(n, prop)))
	if !strings.EqualFold(strings.TrimSpace(n.Css(prop)), "stretch") && !(allowAuto && (raw == "" || raw == "auto")) {
		return 0, false
	}
	parent := n.ParentNode()
	if parent == nil {
		return 0, false
	}
	display := strings.ToLower(strings.TrimSpace(parent.Css("display")))
	if display != "flex" && display != "inline-flex" {
		return 0, false
	}
	dir := strings.ToLower(strings.TrimSpace(parent.Css("flex-direction")))
	column := strings.Contains(dir, "column")
	if vertical == column {
		return 0, false
	}
	mainVertical := column
	mainSpace, haveMain := containingBlockContentSize(parent, mainVertical)
	items := make([]*nodes.Node, 0, len(parent.Children))
	for _, c := range parent.Children {
		if c != nil && c.Type() == html.ElementNode {
			items = append(items, c)
		}
	}
	if len(items) == 0 {
		return 0, false
	}
	mainSize := func(c *nodes.Node) float64 {
		if f, ok := declaredBoxSize(c, mainVertical); ok {
			return f
		}
		if mainVertical {
			if _, _, h, ok := intrinsicContentLimits(c); ok {
				return h + float64(c.Map.VerticalPadding()+c.Map.VerticalBorder())
			}
			return float64(c.Map.VerticalPadding() + c.Map.VerticalBorder())
		}
		if w, _, _, ok := intrinsicContentLimits(c); ok {
			return w + float64(c.Map.HorizontalPadding()+c.Map.HorizontalBorder())
		}
		return float64(c.Map.HorizontalPadding() + c.Map.HorizontalBorder())
	}
	wrap := strings.Contains(strings.ToLower(parent.Css("flex-wrap")), "wrap")
	lineOf := make(map[*nodes.Node]int, len(items))
	line, used := 0, 0.0
	for _, c := range items {
		if wrap {
			m := mainSize(c)
			if mainVertical {
				m += replacedSideLength(c, "margin-top") + replacedSideLength(c, "margin-bottom")
			} else {
				m += replacedSideLength(c, "margin-left") + replacedSideLength(c, "margin-right")
			}
			if used > 0 && haveMain && used+m > mainSpace+0.5 {
				line++
				used = 0
			}
			used += m
		}
		lineOf[c] = line
	}
	lineSizes := make([]float64, line+1)
	targetLine := lineOf[n]
	for _, c := range items {
		if c == n || lineOf[c] != targetLine {
			continue
		}
		cross := 0.0
		if vertical {
			if f, ok := declaredBoxSize(c, true); ok {
				cross = f
			} else if _, _, h, ok := intrinsicContentLimits(c); ok {
				cross = h + float64(c.Map.VerticalPadding()+c.Map.VerticalBorder())
			}
			cross += replacedSideLength(c, "margin-top") + replacedSideLength(c, "margin-bottom")
		} else {
			if f, ok := declaredBoxSize(c, false); ok {
				cross = f
			} else if w, _, _, ok := intrinsicContentLimits(c); ok {
				cross = w + float64(c.Map.HorizontalPadding()+c.Map.HorizontalBorder())
			}
			cross += replacedSideLength(c, "margin-left") + replacedSideLength(c, "margin-right")
		}
		if cross > lineSizes[targetLine] {
			lineSizes[targetLine] = cross
		}
	}
	if !wrap {
		avail, ok := containingBlockContentSize(parent, vertical)
		if !ok && vertical {
			avail, ok = parentMaxContentSize(parent, true)
		}
		if ok {
			if vertical {
				avail -= replacedSideLength(n, "margin-top") + replacedSideLength(n, "margin-bottom")
			} else {
				avail -= replacedSideLength(n, "margin-left") + replacedSideLength(n, "margin-right")
			}
			if avail >= 0 {
				return avail, true
			}
		}
	}
	if lineSizes[targetLine] > 0 {
		return lineSizes[targetLine], true
	}
	if column {
		if avail, ok := containingBlockContentSize(parent, false); ok {
			return avail, true
		}
	}
	if _, _, h, ok := intrinsicContentLimits(n); ok {
		return h + float64(n.Map.VerticalPadding()+n.Map.VerticalBorder()), true
	}
	return 0, false
}

func declaredBoxSize(n *nodes.Node, vertical bool) (float64, bool) {
	prop := "width"
	if vertical {
		prop = "height"
	}
	v := strings.TrimSpace(n.Css(prop))
	if v == "" {
		for _, d := range parseInlineStyle(n.Attr("style")) {
			if strings.EqualFold(d.prop, prop) {
				v = strings.TrimSpace(d.val)
				break
			}
		}
	}
	if v != "" && !isKeywordSize(v) {
		if f, unit, err := style.ParseLength(&n.Map, v); err == nil {
			if unit == "%" {
				base, ok := containingBlockContentSize(n.ParentNode(), vertical)
				pct, perr := strconv.ParseFloat(strings.TrimSpace(strings.TrimSuffix(v, "%")), 64)
				if !ok || perr != nil {
					return 0, false
				}
				f = base * pct / 100
			} else if unit != "px" && unit != "" {
				return 0, false
			}
			if vertical {
				f += float64(n.Map.VerticalPadding() + n.Map.VerticalBorder())
			} else {
				f += float64(n.Map.HorizontalPadding() + n.Map.HorizontalBorder())
			}
			return f, true
		}
	}
	if v != "" && isKeywordSize(v) && !strings.EqualFold(v, "auto") {
		return 0, false
	}
	if n.Rectangular != nil {
		r := n.Rectangular.Rect()
		if vertical && r.Dy() != 0 {
			return float64(r.Dy()), true
		}
		if !vertical && r.Dx() != 0 {
			return float64(r.Dx()), true
		}
	}
	return 0, false
}

func applyDeclaredBoxConstraint(n *nodes.Node, prop string, current float64, vertical bool) float64 {
	if n == nil {
		return current
	}
	v := strings.TrimSpace(n.Css(prop))
	if v == "" || strings.EqualFold(v, "auto") || strings.EqualFold(v, "none") {
		return current
	}
	f, unit, err := style.ParseLength(&n.Map, v)
	if err != nil {
		return current
	}
	if unit == "%" {
		pct, perr := strconv.ParseFloat(strings.TrimSpace(strings.TrimSuffix(v, "%")), 64)
		base, ok := containingBlockContentSize(n.ParentNode(), vertical)
		if perr != nil || !ok {
			return current
		}
		f = base * pct / 100
	} else if unit != "px" && unit != "" {
		return current
	}
	if strings.HasPrefix(prop, "min-") && current < f {
		return f
	}
	if strings.HasPrefix(prop, "max-") && current > f {
		return f
	}
	return current
}

func blockStretchSize(n *nodes.Node, vertical bool) (float64, bool) {
	if n == nil || isReplacedElementTag(n.Data()) {
		return 0, false
	}
	prop := "width"
	if vertical {
		prop = "height"
	}
	if !strings.EqualFold(strings.TrimSpace(n.Css(prop)), "stretch") {
		return 0, false
	}
	parent := n.ParentNode()
	avail, ok := containingBlockContentSize(parent, vertical)
	if !ok {
		return 0, false
	}
	avail -= blockStretchMargins(n, vertical)
	if avail < 0 {
		avail = 0
	}
	return avail, true
}

func stretchOffsetTop(n *nodes.Node) (int, bool) {
	if n == nil || isReplacedElementTag(n.Data()) {
		return 0, false
	}
	if !strings.EqualFold(strings.TrimSpace(n.Css("width")), "stretch") &&
		!strings.EqualFold(strings.TrimSpace(n.Css("height")), "stretch") {
		return 0, false
	}
	parent := n.ParentNode()
	if parent == nil {
		return 0, false
	}
	blockVertical, startSide, _ := blockAxisSides(parent)
	if !blockVertical {
		return 0, false
	}
	for prev := n.PrevSibling(); prev != nil; prev = prev.PrevSibling() {
		if prev.Type() != html.ElementNode {
			continue
		}
		floatSide := strings.ToLower(strings.TrimSpace(prev.Css("float")))
		if floatSide == "left" || floatSide == "right" {
			_, fh, fok := elementBoxSize(prev)
			clear := strings.ToLower(strings.TrimSpace(n.Css("clear")))
			if fok && (clear == "both" || clear == floatSide) {
				return fh, true
			}
			if fok && establishesBFC(n) {
				childW, wok := declaredBoxSize(n, false)
				floatW, fwok := declaredBoxSize(prev, false)
				if pw, pok := containingBlockContentSize(parent, false); wok && fwok && pok && childW > pw-floatW {
					return fh, true
				}
			}
		}
		break
	}
	countStart := establishesBFC(parent) || sideBoxSpace(parent, startSide) > 0
	if !countStart && startSide == "top" {
		for prev := n.PrevSibling(); prev != nil; prev = prev.PrevSibling() {
			if prev.Type() != html.ElementNode {
				continue
			}
			o := strings.ToLower(strings.TrimSpace(prev.Css("overflow")))
			if o != "" && o != "visible" && o != "clip" {
				countStart = true
			}
			break
		}
	}
	margin := 0.0
	if countStart && startSide == "top" {
		margin = replacedSideLength(n, "margin-top")
	}
	pad, _, _ := style.ParseLength(&parent.Map, parent.Css("padding-top"))
	return int(math.Round(pad + margin)), true
}

func intrinsicKeywordSize(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "min-content", "max-content", "fit-content":
		return true
	}
	return false
}

var percentNumberRe = regexp.MustCompile(`([0-9]*\.?[0-9]+)%`)

func rawPropertyValue(n *nodes.Node, prop string) string {
	if n == nil {
		return ""
	}
	if v := strings.TrimSpace(n.Map.RawCss(prop)); v != "" {
		return v
	}
	for _, d := range parseInlineStyle(n.Attr("style")) {
		if strings.EqualFold(d.prop, prop) {
			return strings.TrimSpace(d.val)
		}
	}
	return ""
}

func hasCyclicPercentMin(n *nodes.Node, prop string) bool {
	v := strings.ToLower(rawPropertyValue(n, prop))
	return strings.Contains(v, "%") && strings.Contains(v, "calc(")
}

func resolvePercentCalc(n *nodes.Node, v string, base float64) (float64, bool) {
	replaced := percentNumberRe.ReplaceAllStringFunc(v, func(tok string) string {
		pct, err := strconv.ParseFloat(strings.TrimSuffix(tok, "%"), 64)
		if err != nil {
			return "0px"
		}
		return strconv.FormatFloat(base*pct/100, 'f', -1, 64) + "px"
	})
	f, _, err := style.ParseLength(&n.Map, replaced)
	return f, err == nil
}

func nodeTextContent(n *nodes.Node) string {
	if n == nil {
		return ""
	}
	if n.Type() == html.TextNode {
		return n.Text
	}
	var b strings.Builder
	for _, c := range n.Children {
		b.WriteString(nodeTextContent(c))
	}
	return b.String()
}

func textBlockHeight(n *nodes.Node) float64 {
	lines := 1.0
	w := strings.ToLower(strings.TrimSpace(n.Css("width")))
	if !strings.HasSuffix(w, "ch") {
		for _, d := range parseInlineStyle(n.Attr("style")) {
			if d.prop == "width" {
				w = strings.ToLower(strings.TrimSpace(d.val))
				break
			}
		}
	}
	family := strings.ToLower(n.Css("font-family"))
	if strings.HasSuffix(w, "ch") && strings.Contains(family, "mono") {
		if maxChars, err := strconv.ParseFloat(strings.TrimSpace(strings.TrimSuffix(w, "ch")), 64); err == nil && maxChars > 0 {
			text := []rune(strings.TrimSpace(nodeTextContent(n)))
			if len(text) > 0 {
				lines = math.Ceil(float64(len(text)) / maxChars)
			}
		}
	}
	return float64(n.Map.FontSize()) * lines
}

func nodeHasText(n *nodes.Node) bool {
	if n == nil {
		return false
	}
	if n.Type() == html.TextNode && strings.TrimSpace(n.Text) != "" {
		return true
	}
	for _, c := range n.Children {
		if nodeHasText(c) {
			return true
		}
	}
	return false
}

func intrinsicChildSize(n *nodes.Node) (float64, float64, bool) {
	var cw, lineW, ch float64
	found := false
	for _, c := range n.Children {
		if c == nil {
			continue
		}
		if c.Type() == html.TextNode {
			if strings.TrimSpace(c.Text) == "" {
				continue
			}
			minC, maxC, th := intrinsicTextSizes(c, c.Text)
			_ = minC
			lineW += maxC
			if lineW > cw {
				cw = lineW
			}
			if th > ch {
				ch = th
			}
			found = true
			continue
		}
		if c.Type() != html.ElementNode {
			continue
		}
		var w, h float64
		var ok bool
		cyclicW := hasCyclicPercentMin(c, "min-width") &&
			(strings.TrimSpace(rawPropertyValue(c, "width")) == "" || strings.EqualFold(strings.TrimSpace(rawPropertyValue(c, "width")), "auto"))
		cyclicH := hasCyclicPercentMin(c, "min-height") &&
			(strings.TrimSpace(rawPropertyValue(c, "height")) == "" || strings.EqualFold(strings.TrimSpace(rawPropertyValue(c, "height")), "auto"))
		if cyclicW || cyclicH {
			if cyclicW {
				w = float64(c.Map.HorizontalPadding() + c.Map.HorizontalBorder())
			}
			if cyclicH {
				h = float64(c.Map.VerticalPadding() + c.Map.VerticalBorder())
			}
			ok = true
		} else if isReplacedElementTag(c.Data()) {
			w, h, ok = replacedBoundingSize(c)
		} else if c.Rectangular != nil {
			r := c.Rectangular.Rect()
			w, h, ok = float64(r.Dx()), float64(r.Dy()), true
			wv := strings.ToLower(strings.TrimSpace(c.Css("width")))
			hv := strings.ToLower(strings.TrimSpace(c.Css("height")))
			if wv == "" || hv == "" || isKeywordSize(wv) || isKeywordSize(hv) {
				ok = false
			}
		}
		if !ok || (w == 0 && h == 0) {
			if hasIntrinsicSizingKeyword(c) {
				_, maxC, ch, _, cok := intrinsicBoxContribution(c)
				w, h, ok = maxC, ch, cok
			}
			if !ok {
				var wok, hok bool
				w, wok = declaredBoxSize(c, false)
				h, hok = declaredBoxSize(c, true)
				ok = wok || hok
			}
		}
		if !ok {
			w, h, ok = intrinsicChildSize(c)
		}
		if !ok {
			ok = true
		}
		if strings.EqualFold(strings.TrimSpace(c.Css("width")), "stretch") {
			if _, iw, _, _, iok := intrinsicBoxContribution(c); iok {
				w = iw
			}
		}
		if strings.EqualFold(strings.TrimSpace(c.Css("height")), "stretch") {
			_, _, ih, _, iok := intrinsicBoxContribution(c)
			if iok {
				h = ih
			}
		}
		found = true
		float := strings.ToLower(strings.TrimSpace(c.Css("float")))
		display := strings.ToLower(strings.TrimSpace(c.Css("display")))
		inlineLevel := float == "left" || float == "right" || strings.HasPrefix(display, "inline")
		if inlineLevel {
			lineW += w
			if lineW > cw {
				cw = lineW
			}
			if h > ch {
				ch = h
			}
			continue
		}
		if lineW > cw {
			cw = lineW
		}
		lineW = 0
		if w > cw {
			cw = w
		}
		ch += h
	}
	if lineW > cw {
		cw = lineW
	}
	return cw, ch, found
}

func elementBoxSize(n *nodes.Node) (int, int, bool) {
	return elementBoxSizeInternal(n, true)
}

func elementBoxSizeInternal(n *nodes.Node, allowFlexStretch bool) (int, int, bool) {
	if n == nil {
		return 0, 0, false
	}
	if cw, ch, ok := containIntrinsicClientSize(n); ok {
		return cw + n.Map.HorizontalBorder(), ch + n.Map.VerticalBorder(), true
	}
	if aw, ah, ok := absoluteFillSize(n); ok {
		return aw, ah, true
	}
	wRaw := strings.ToLower(strings.TrimSpace(n.Css("width")))
	hRaw := strings.ToLower(strings.TrimSpace(n.Css("height")))
	display := inlineOrCssValue(n, "display")
	if display == "table" && (wRaw == "" || wRaw == "auto") && (hRaw == "" || hRaw == "auto") {
		if cw, ch, ok := intrinsicChildSize(n); ok {
			return int(math.Round(cw + float64(n.Map.HorizontalPadding()+n.Map.HorizontalBorder()))),
				int(math.Round(ch + float64(n.Map.VerticalPadding()+n.Map.VerticalBorder()))), true
		}
	}
	if w, h, ok := replacedKeywordBoxSize(n); ok {
		return int(math.Round(w)), int(math.Round(h)), true
	}
	if w, h, ok := intrinsicBorderBoxSize(n); ok {
		return w, h, true
	}
	if blockW, okW := blockStretchSize(n, false); okW {
		blockH, okH := blockStretchSize(n, true)
		if !okH {
			blockH, _ = declaredBoxSize(n, true)
		}
		return int(math.Round(blockW)), int(math.Round(blockH)), true
	}
	if blockH, okH := blockStretchSize(n, true); okH {
		blockW, okW := blockStretchSize(n, false)
		if !okW {
			blockW, _ = declaredBoxSize(n, false)
		}
		return int(math.Round(blockW)), int(math.Round(blockH)), true
	}
	if !isReplacedElementTag(n.Data()) &&
		(wRaw == "" || wRaw == "auto") &&
		(strings.EqualFold(strings.TrimSpace(n.Css("float")), "left") ||
			strings.EqualFold(strings.TrimSpace(n.Css("float")), "right") ||
			strings.HasPrefix(strings.ToLower(strings.TrimSpace(n.Css("display"))), "inline")) {
		if cw, ch, ok := intrinsicChildSize(n); ok {
			w := cw + float64(n.Map.HorizontalPadding()+n.Map.HorizontalBorder())
			h := ch + float64(n.Map.VerticalPadding()+n.Map.VerticalBorder())
			if dh, hok := declaredBoxSize(n, true); hok {
				h = dh
			}
			w = applyDeclaredBoxConstraint(n, "min-width", w, false)
			w = applyDeclaredBoxConstraint(n, "max-width", w, false)
			h = applyDeclaredBoxConstraint(n, "min-height", h, true)
			h = applyDeclaredBoxConstraint(n, "max-height", h, true)
			return int(math.Round(w)), int(math.Round(h)), true
		}
	}
	if allowFlexStretch {
		if fh, ok := flexLineStretchSize(n, true); ok {
			w, _ := declaredBoxSize(n, false)
			return int(math.Round(w)), int(math.Round(fh)), true
		}
		if fw, ok := flexLineStretchSize(n, false); ok {
			h, _ := declaredBoxSize(n, true)
			return int(math.Round(fw)), int(math.Round(h)), true
		}
		if isFlexItem(n) && flexItemAlignStretches(n) {
			parent := n.ParentNode()
			column := strings.Contains(strings.ToLower(parent.Css("flex-direction")), "column")
			if !column {
				if fh, ok := flexLineCrossSize(n, true, true); ok {
					w, wok := declaredBoxSize(n, false)
					if !wok {
						if cw, _, _, cok := intrinsicContentLimits(n); cok {
							w = cw + float64(n.Map.HorizontalPadding()+n.Map.HorizontalBorder())
						}
					}
					return int(math.Round(w)), int(math.Round(fh)), true
				}
			} else {
				if fw, ok := flexLineCrossSize(n, false, true); ok {
					h, hok := declaredBoxSize(n, true)
					if !hok {
						if _, _, ch, cok := intrinsicContentLimits(n); cok {
							h = ch + float64(n.Map.VerticalPadding()+n.Map.VerticalBorder())
						}
					}
					return int(math.Round(fw)), int(math.Round(h)), true
				}
			}
		}
	}
	blockLevel := display == "" || display == "block" || display == "flow-root" || display == "list-item"
	tag := strings.ToLower(n.Data())
	if blockLevel && tag != "html" && tag != "body" &&
		(wRaw == "" || wRaw == "auto") && (hRaw == "" || hRaw == "auto") {
		if avail, ok := blockAvailableContentWidth(n); ok {
			w := avail - replacedSideLength(n, "margin-left") - replacedSideLength(n, "margin-right")
			if w < 0 {
				w = 0
			}
			h := 0.0
			if hRaw == "" || hRaw == "auto" {
				if nodeHasText(n) {
					h = textBlockHeight(n) + float64(n.Map.VerticalPadding()+n.Map.VerticalBorder())
				} else if _, ch, ok := intrinsicChildSize(n); ok {
					h = ch + float64(n.Map.VerticalPadding()+n.Map.VerticalBorder())
				}
			} else if f, _, err := style.ParseLength(&n.Map, hRaw); err == nil {
				h = f + float64(n.Map.VerticalPadding()+n.Map.VerticalBorder())
			}
			return int(math.Round(w)), int(math.Round(h)), true
		}
	}
	if intrinsicKeywordSize(wRaw) || intrinsicKeywordSize(hRaw) {
		if cw, ch, ok := intrinsicChildSize(n); ok {
			w := cw + float64(n.Map.HorizontalPadding()+n.Map.HorizontalBorder())
			h := ch + float64(n.Map.VerticalPadding()+n.Map.VerticalBorder())
			if !intrinsicKeywordSize(wRaw) && wRaw != "" && wRaw != "auto" {
				if f, _, err := style.ParseLength(&n.Map, wRaw); err == nil {
					w = f + float64(n.Map.HorizontalPadding()+n.Map.HorizontalBorder())
				}
			}
			if !intrinsicKeywordSize(hRaw) && hRaw != "" && hRaw != "auto" {
				if f, _, err := style.ParseLength(&n.Map, hRaw); err == nil {
					h = f + float64(n.Map.VerticalPadding()+n.Map.VerticalBorder())
				}
			}
			w = applyDeclaredBoxConstraint(n, "min-width", w, false)
			w = applyDeclaredBoxConstraint(n, "max-width", w, false)
			h = applyDeclaredBoxConstraint(n, "min-height", h, true)
			h = applyDeclaredBoxConstraint(n, "max-height", h, true)
			return int(math.Round(w)), int(math.Round(h)), true
		}
	}
	if w, h, ok := replacedBoundingSize(n); ok {
		return int(math.Round(w)), int(math.Round(h)), true
	}
	dw, wok := declaredBoxSize(n, false)
	dh, hok := declaredBoxSize(n, true)
	if wok || hok {
		if !wok && n.Rectangular != nil && !isKeywordSize(strings.TrimSpace(n.Css("width"))) {
			dw = float64(n.Rectangular.Rect().Dx())
		}
		if !hok && n.Rectangular != nil && !isKeywordSize(strings.TrimSpace(n.Css("height"))) {
			dh = float64(n.Rectangular.Rect().Dy())
		}
		if (hRaw == "" || hRaw == "auto") && nodeHasText(n) {
			dh = textBlockHeight(n) + float64(n.Map.VerticalPadding()+n.Map.VerticalBorder())
			hok = true
		}
		dw = applyDeclaredBoxConstraint(n, "min-width", dw, false)
		dw = applyDeclaredBoxConstraint(n, "max-width", dw, false)
		dh = applyDeclaredBoxConstraint(n, "min-height", dh, true)
		dh = applyDeclaredBoxConstraint(n, "max-height", dh, true)
		return int(math.Round(dw)), int(math.Round(dh)), true
	}
	if n.Rectangular != nil {
		r := n.Rectangular.Rect()
		if r.Dx() != 0 || r.Dy() != 0 {
			w := float64(r.Dx())
			h := float64(r.Dy())
			w = applyDeclaredBoxConstraint(n, "min-width", w, false)
			w = applyDeclaredBoxConstraint(n, "max-width", w, false)
			h = applyDeclaredBoxConstraint(n, "min-height", h, true)
			h = applyDeclaredBoxConstraint(n, "max-height", h, true)
			return int(math.Round(w)), int(math.Round(h)), true
		}
	}
	minW := applyDeclaredBoxConstraint(n, "min-width", 0, false)
	minH := applyDeclaredBoxConstraint(n, "min-height", 0, true)
	if minW > 0 || minH > 0 {
		return int(math.Round(minW)), int(math.Round(minH)), true
	}
	return 0, 0, false
}

func containIntrinsicDimensions(n *nodes.Node) (float64, float64, bool) {
	if n == nil {
		return 0, 0, false
	}
	parseDim := func(v string) (float64, bool) {
		v = strings.TrimSpace(v)
		if v == "" || strings.EqualFold(v, "none") {
			return 0, true
		}
		if f, unit, err := style.ParseLength(&n.Map, v); err == nil && unit != "%" {
			return f, true
		}
		return 0, false
	}
	w, h, expanded := style.ExpandContainIntrinsicSize(n.Css("contain-intrinsic-size"))
	if expanded {
		wv, ok1 := parseDim(w)
		hv, ok2 := parseDim(h)
		if ok1 && ok2 {
			return wv, hv, true
		}
	}
	wv := 0.0
	hv := 0.0
	ok := false
	if v := n.Css("contain-intrinsic-width"); v != "" {
		if f, good := parseDim(v); good {
			wv, ok = f, true
		}
	}
	if v := n.Css("contain-intrinsic-height"); v != "" {
		if f, good := parseDim(v); good {
			hv, ok = f, true
		}
	}
	return wv, hv, ok
}

func beforeIntrinsicSize(n *nodes.Node, prop string) float64 {
	if n == nil {
		return 0
	}
	if d, ok := n.Map.BeforeDeclarations[prop]; ok {
		if f, unit, err := style.ParseLength(&n.Map, d.Val); err == nil && unit != "%" {
			return f
		}
	}
	return 0
}

func containIntrinsicDimensionsEx(n *nodes.Node) (float64, float64, bool, bool, bool) {
	if n == nil {
		return 0, 0, false, false, false
	}
	parseDim := func(v string) (float64, bool, bool) {
		v = strings.TrimSpace(v)
		if len(v) >= 5 && strings.EqualFold(v[:5], "auto ") {
			v = strings.TrimSpace(v[5:])
		}
		if v == "" || strings.EqualFold(v, "none") {
			return 0, false, true
		}
		if f, unit, err := style.ParseLength(&n.Map, v); err == nil && unit != "%" {
			return f, true, true
		}
		return 0, false, false
	}
	w, h, expanded := style.ExpandContainIntrinsicSize(n.Css("contain-intrinsic-size"))
	if expanded {
		wv, hasW, ok1 := parseDim(w)
		hv, hasH, ok2 := parseDim(h)
		if ok1 && ok2 {
			return wv, hv, hasW, hasH, true
		}
	}
	wv, hasW, ok1 := parseDim(n.Css("contain-intrinsic-width"))
	hv, hasH, ok2 := parseDim(n.Css("contain-intrinsic-height"))
	return wv, hv, hasW, hasH, ok1 || ok2
}

func containColumnWidth(n *nodes.Node) (float64, bool) {
	parts := strings.Fields(strings.TrimSpace(n.Css("columns")))
	width := 0.0
	count := 1
	hasWidth := false
	for _, p := range parts {
		if i, err := strconv.Atoi(p); err == nil && i > 0 {
			count = i
			continue
		}
		if f, unit, err := style.ParseLength(&n.Map, p); err == nil && unit != "%" {
			width = f
			hasWidth = true
		}
	}
	if !hasWidth {
		if f, unit, err := style.ParseLength(&n.Map, n.Css("column-width")); err == nil && unit != "%" {
			width, hasWidth = f, true
		}
	}
	if !hasWidth || count <= 0 {
		return 0, false
	}
	gap := 0.0
	if f, _, err := style.ParseLength(&n.Map, n.Css("column-gap")); err == nil {
		gap = f
	}
	return width*float64(count) + gap*float64(maxInt(0, count-1)), true
}

var lastRememberedSizes = map[*nodes.Node][2]int{}

func contentVisibilityAuto(n *nodes.Node) bool {
	return n != nil && strings.EqualFold(strings.TrimSpace(n.Css("content-visibility")), "auto")
}

func elementLikelyOffscreen(n *nodes.Node) bool {
	for prev := n.PrevSibling(); prev != nil; prev = prev.PrevSibling() {
		if prev.Type() != html.ElementNode {
			continue
		}
		if f, unit, err := style.ParseLength(&prev.Map, prev.Css("height")); err == nil {
			if (unit == "vh" && f > 100) || (unit == "px" && f > 1000) {
				return true
			}
		}
		break
	}
	return false
}

func positionedAncestor(n *nodes.Node) *nodes.Node {
	for p := n.ParentNode(); p != nil; p = p.ParentNode() {
		switch strings.ToLower(strings.TrimSpace(p.Css("position"))) {
		case "relative", "absolute", "fixed", "sticky", "-webkit-sticky":
			return p
		}
		if tr := strings.ToLower(strings.TrimSpace(p.Css("transform"))); tr != "" && tr != "none" {
			return p
		}
		if wc := strings.ToLower(strings.TrimSpace(p.Css("will-change"))); strings.Contains(wc, "transform") {
			return p
		}
		if fl := strings.ToLower(strings.TrimSpace(p.Css("filter"))); fl != "" && fl != "none" {
			return p
		}
		if pp := strings.ToLower(strings.TrimSpace(p.Css("perspective"))); pp != "" && pp != "none" {
			return p
		}
		if ct := strings.ToLower(strings.TrimSpace(p.Css("contain"))); strings.Contains(ct, "paint") {
			return p
		}
	}
	return nil
}

func insetShorthandSides(n *nodes.Node) map[string]string {
	v := strings.TrimSpace(n.Css("inset"))
	if v == "" {
		v = rawPropertyValue(n, "inset")
	}
	parts := strings.Fields(v)
	out := map[string]string{}
	if len(parts) == 0 {
		return out
	}
	top := parts[0]
	right, bottom, left := top, top, top
	if len(parts) == 2 {
		right, left = parts[1], parts[1]
	} else if len(parts) == 3 {
		right, left = parts[1], parts[1]
		bottom = parts[2]
	} else if len(parts) >= 4 {
		right, bottom, left = parts[1], parts[2], parts[3]
	}
	out["top"], out["right"], out["bottom"], out["left"] = top, right, bottom, left
	return out
}

func insetValue(n *nodes.Node, side string) string {
	v := strings.TrimSpace(n.Css(side))
	if strings.TrimSpace(rawPropertyValue(n, side)) == "" {
		if sv := insetShorthandSides(n)[side]; sv != "" {
			v = sv
		}
	}
	return v
}

func absoluteOffsetPosition(n *nodes.Node, vertical bool) (int, bool) {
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
	boxW, boxH, ok := elementBoxSize(n)
	if !ok {
		return 0, false
	}
	cw, ch := float64(boxW), float64(boxH)
	cbW, hasW := absoluteContainingBoxSize(parent, false)
	cbH, hasH := absoluteContainingBoxSize(parent, true)
	if vertical {
		if !hasH {
			return 0, false
		}
		top, bottom := strings.TrimSpace(insetValue(n, "top")), strings.TrimSpace(insetValue(n, "bottom"))
		topAuto := top == "" || strings.EqualFold(top, "auto")
		bottomAuto := bottom == "" || strings.EqualFold(bottom, "auto")
		mt, mb := replacedSideLength(n, "margin-top"), replacedSideLength(n, "margin-bottom")
		mtAuto := strings.EqualFold(strings.TrimSpace(n.Css("margin-top")), "auto")
		mbAuto := strings.EqualFold(strings.TrimSpace(n.Css("margin-bottom")), "auto")
		if topAuto && bottomAuto {
			return 0, false
		}
		if topAuto {
			if f, _, err := style.ParseLength(&n.Map, bottom); err == nil {
				return int(math.Round(cbH - f - ch - mb)), true
			}
			return 0, false
		}
		if f, _, err := style.ParseLength(&n.Map, top); err != nil {
			return 0, false
		} else if bottomAuto {
			return int(math.Round(f + mt)), true
		} else if bf, _, berr := style.ParseLength(&n.Map, bottom); berr == nil {
			extra := cbH - f - bf - ch
			center := (cbH - ch) / 2
			if mtAuto || mbAuto {
				if extra >= 0 {
					return int(math.Round(f + extra/2)), true
				}
				y := f - ch/2
				if y < center {
					y = center
				}
				return int(math.Round(y)), true
			}
			self := strings.ToLower(strings.TrimSpace(n.Css("place-self")))
			if strings.Contains(self, "center") && extra < 0 {
				return int(math.Round(f - ch/2)), true
			}
			return int(math.Round(f + mt)), true
		}
		return 0, false
	}
	if !hasW {
		return 0, false
	}
	left, right := strings.TrimSpace(insetValue(n, "left")), strings.TrimSpace(insetValue(n, "right"))
	leftAuto := left == "" || strings.EqualFold(left, "auto")
	rightAuto := right == "" || strings.EqualFold(right, "auto")
	ml, mr := replacedSideLength(n, "margin-left"), replacedSideLength(n, "margin-right")
	mlAuto := strings.EqualFold(strings.TrimSpace(n.Css("margin-left")), "auto")
	mrAuto := strings.EqualFold(strings.TrimSpace(n.Css("margin-right")), "auto")
	rtl := strings.EqualFold(strings.TrimSpace(parent.Css("direction")), "rtl")
	if leftAuto && rightAuto {
		return 0, false
	}
	if leftAuto {
		if f, _, err := style.ParseLength(&n.Map, right); err == nil {
			return int(math.Round(cbW - f - cw - mr)), true
		}
		return 0, false
	}
	if f, _, err := style.ParseLength(&n.Map, left); err != nil {
		return 0, false
	} else if rightAuto {
		return int(math.Round(f + ml)), true
	} else if rf, _, rerr := style.ParseLength(&n.Map, right); rerr == nil {
		extra := cbW - f - rf - cw
		self := strings.ToLower(strings.TrimSpace(n.Css("place-self")))
		if strings.Contains(self, "center") && extra < 0 {
			if rtl {
				return int(math.Round((cbW+cw)/2 - f)), true
			}
			return int(math.Round(f - cw/2)), true
		}
		if mlAuto || mrAuto {
			if extra >= 0 {
				return int(math.Round(f + extra/2)), true
			}
			if rtl {
				return int(math.Round(cbW - rf - cw)), true
			}
			return int(math.Round(f)), true
		}
		if rtl && (ml != 0 || mr != 0) {
			return int(math.Round(cbW - rf + mr)), true
		}
		return int(math.Round(f + ml)), true
	}
	return 0, false
}

func positionedUsedAxisSize(n *nodes.Node, vertical bool) (int, bool) {
	if n == nil {
		return 0, false
	}
	switch strings.ToLower(strings.TrimSpace(n.Css("position"))) {
	case "absolute", "fixed":
	default:
		return 0, false
	}
	prop := "width"
	if vertical {
		prop = "height"
	}
	raw := strings.ToLower(strings.TrimSpace(n.Css(prop)))
	if raw != "" && raw != "auto" {
		return 0, false
	}
	result := 0.0
	for _, c := range n.Children {
		if c == nil || c.Type() != html.ElementNode {
			continue
		}
		for _, p := range []string{"min-" + prop, prop} {
			v := strings.TrimSpace(c.Css(p))
			if v == "" || strings.EqualFold(v, "auto") || strings.EqualFold(v, "none") {
				continue
			}
			if f, unit, err := style.ParseLength(&c.Map, v); err == nil && unit != "%" && f > result {
				result = f
			}
			break
		}
	}
	if result > 0 {
		return int(math.Round(result)), true
	}
	return 0, true
}

func cyclicPercentClientSize(n *nodes.Node) (int, int, bool) {
	if n == nil {
		return 0, 0, false
	}
	wRaw := strings.TrimSpace(rawPropertyValue(n, "width"))
	hRaw := strings.TrimSpace(rawPropertyValue(n, "height"))
	if !(wRaw == "" || strings.EqualFold(wRaw, "auto")) || !(hRaw == "" || strings.EqualFold(hRaw, "auto")) {
		return 0, 0, false
	}
	if !hasCyclicPercentMin(n, "min-width") && !hasCyclicPercentMin(n, "min-height") {
		return 0, 0, false
	}
	w := 0.0
	if hasCyclicPercentMin(n, "min-width") {
		base := 0.0
		if parent := n.ParentNode(); parent != nil {
			if cw, _, ok := intrinsicChildSize(parent); ok {
				base = cw
			}
		}
		if f, ok := resolvePercentCalc(n, rawPropertyValue(n, "min-width"), base); ok {
			w = f
		}
	}
	return int(math.Round(w)), 0, true
}

func inlineBlockPercentClientWidth(n *nodes.Node) (int, bool) {
	if n == nil || !strings.EqualFold(strings.TrimSpace(n.Css("display")), "inline-block") {
		return 0, false
	}
	switch strings.ToLower(strings.TrimSpace(n.Css("width"))) {
	case "", "auto":
	default:
		return 0, false
	}
	pw, ok := containingBlockContentSize(n.ParentNode(), false)
	if !ok || pw != 0 {
		return 0, false
	}
	seen := false
	for _, c := range n.Children {
		if c == nil || c.Type() != html.ElementNode {
			continue
		}
		seen = true
		w := strings.ToLower(strings.TrimSpace(c.Css("width")))
		mw := strings.ToLower(strings.TrimSpace(c.Css("max-width")))
		if strings.HasSuffix(w, "%") || strings.HasSuffix(mw, "%") {
			continue
		}
		return 0, false
	}
	if seen {
		return 0, true
	}
	return 0, false
}

func shrinkToFitClientSize(n *nodes.Node) (int, int, bool) {
	if n == nil {
		return 0, 0, false
	}
	display := strings.ToLower(strings.TrimSpace(n.Css("display")))
	float := strings.ToLower(strings.TrimSpace(n.Css("float")))
	if display != "inline-block" && display != "inline-flex" && display != "inline-grid" &&
		float != "left" && float != "right" {
		return 0, 0, false
	}
	switch strings.ToLower(strings.TrimSpace(n.Css("width"))) {
	case "", "auto":
	default:
		return 0, 0, false
	}
	cw, ch, ok := intrinsicChildSize(n)
	if !ok {
		return 0, 0, false
	}
	return int(math.Round(cw + float64(n.Map.HorizontalPadding()))), int(math.Round(ch + float64(n.Map.VerticalPadding()))), true
}

func containIntrinsicClientSize(n *nodes.Node) (int, int, bool) {
	if n == nil {
		return 0, 0, false
	}
	containSize := strings.Contains(strings.ToLower(n.Css("contain")), "size")
	cvAuto := contentVisibilityAuto(n) && strings.Contains(strings.ToLower(n.Css("contain-intrinsic-size")), "auto")
	if !containSize && !cvAuto {
		return 0, 0, false
	}
	offscreen := elementLikelyOffscreen(n)
	if cvAuto && !containSize && !offscreen {
		bw := beforeIntrinsicSize(n, "width")
		bh := beforeIntrinsicSize(n, "height")
		w, h := int(math.Round(bw)), int(math.Round(bh))
		lastRememberedSizes[n] = [2]int{w, h}
		return w, h, true
	}
	w, h, hasW, hasH, ok := containIntrinsicDimensionsEx(n)
	if !ok {
		return 0, 0, false
	}
	if !hasW {
		if cw, ok := containColumnWidth(n); ok {
			w, hasW = cw, true
		}
	}
	if !hasH {
		h = 0
		if strings.EqualFold(n.Data(), "select") && n.HasAttr("multiple") {
			h = 10
		}
	}
	cw, ch := int(math.Round(w)), int(math.Round(h))
	if offscreen {
		if last, seen := lastRememberedSizes[n]; seen {
			return last[0], last[1], true
		}
	}
	if containSize || cvAuto {
		lastRememberedSizes[n] = [2]int{cw, ch}
	}
	return cw, ch, true
}

func containIntrinsicScrollSize(n *nodes.Node) (int, int, bool) {
	cw, ch, ok := containIntrinsicClientSize(n)
	if !ok {
		return 0, 0, false
	}
	bw := beforeIntrinsicSize(n, "width")
	bh := beforeIntrinsicSize(n, "height")
	sw := cw
	if int(math.Round(bw)) > sw {
		sw = int(math.Round(bw))
	}
	sh := ch
	if int(math.Round(bh)) > sh {
		sh = int(math.Round(bh))
	}
	return sw, sh, true
}
