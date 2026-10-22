package js

import (
	"math"
	"strconv"
	"strings"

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

func replacedAvailableSize(n *nodes.Node, vertical bool) float64 {
	var avail float64
	for p := n.ParentNode(); p != nil; p = p.ParentNode() {
		if vertical {
			avail = float64(p.Style().Height())
			if avail <= 0 {
				if f, _, err := style.ParseLength(&p.Map, p.Css("height")); err == nil {
					avail = f
				}
			}
		} else {
			avail = float64(p.Style().Width())
			if avail <= 0 {
				if f, _, err := style.ParseLength(&p.Map, p.Css("width")); err == nil {
					avail = f
				}
			}
		}
		if avail > 0 {
			break
		}
	}
	if avail <= 0 {
		return 0
	}
	if vertical {
		avail -= replacedSideLength(n, "margin-top") + replacedSideLength(n, "margin-bottom")
		avail -= float64(n.Map.VerticalPadding() + n.Map.VerticalBorder())
	} else {
		avail -= replacedSideLength(n, "margin-left") + replacedSideLength(n, "margin-right")
		avail -= float64(n.Map.HorizontalPadding() + n.Map.HorizontalBorder())
	}
	if avail < 0 {
		return 0
	}
	return avail
}

func replacedKeywordValue(n *nodes.Node, prop string, intrinsic, other, ratio float64) float64 {
	v := strings.ToLower(strings.TrimSpace(n.Css(prop)))
	switch v {
	case "stretch", "-webkit-fill-available", "-moz-available":
		vertical := strings.Contains(prop, "height")
		if avail := replacedAvailableSize(n, vertical); avail > 0 {
			return avail
		}
	}
	if other > 0 && ratio > 0 {
		if strings.Contains(prop, "width") {
			return other * ratio
		}
		return other / ratio
	}
	return intrinsic
}

func resolveReplacedCSSLength(n *nodes.Node, prop string, intrinsic float64) (float64, bool, bool) {
	v := strings.TrimSpace(n.Css(prop))
	if isKeywordSize(v) {
		return replacedKeywordValue(n, prop, intrinsic, 0, 0), false, true
	}
	if f, unit, err := style.ParseLength(&n.Map, v); err == nil && unit != "%" {
		return f, true, true
	}
	return 0, false, false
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
	if w <= 0 || h <= 0 {
		return 0, 0, 0, false
	}
	ratio := w / h
	if ar := strings.ToLower(strings.TrimSpace(n.Css("aspect-ratio"))); ar != "" && ar != "auto" {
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

func applyReplacedConstraint(n *nodes.Node, prop string, intrinsic, other, ratio, current float64) float64 {
	v := strings.TrimSpace(n.Css(prop))
	if v == "" || strings.EqualFold(v, "auto") || strings.EqualFold(v, "none") {
		return current
	}
	var f float64
	if isKeywordSize(v) {
		f = replacedKeywordValue(n, prop, intrinsic, other, ratio)
	} else {
		var ok bool
		f, _, ok = resolveReplacedCSSLength(n, prop, intrinsic)
		if !ok {
			return current
		}
	}
	switch {
	case strings.HasPrefix(prop, "min-"):
		if current < f {
			return f
		}
	case strings.HasPrefix(prop, "max-"):
		if current > f {
			return f
		}
	}
	return current
}

func replacedBoundingSize(n *nodes.Node) (float64, float64, bool) {
	if n == nil || !isReplacedElementTag(n.Data()) {
		return 0, 0, false
	}
	iw, ih, ratio, ok := replacedIntrinsicSize(n)
	if !ok {
		return 0, 0, false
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
		w, h = iw, ih
	}
	otherH := 0.0
	if hExplicit {
		otherH = h
	}
	w = applyReplacedConstraint(n, "min-width", iw, otherH, ratio, w)
	w = applyReplacedConstraint(n, "max-width", iw, otherH, ratio, w)
	if !hExplicit && ratio > 0 {
		h = w / ratio
	}
	otherW := 0.0
	if wExplicit {
		otherW = w
	}
	h = applyReplacedConstraint(n, "min-height", ih, otherW, ratio, h)
	h = applyReplacedConstraint(n, "max-height", ih, otherW, ratio, h)
	// Preserve the ratio when only one axis was constrained by a keyword or
	// auto value.
	if !wExplicit && !hExplicit {
		w, h = iw, ih
	}
	if math.IsNaN(w) || math.IsNaN(h) || w < 0 || h < 0 {
		return 0, 0, false
	}
	w += float64(n.Map.HorizontalPadding() + n.Map.HorizontalBorder())
	h += float64(n.Map.VerticalPadding() + n.Map.VerticalBorder())
	return w, h, true
}

func elementBoxSize(n *nodes.Node) (int, int, bool) {
	if n == nil {
		return 0, 0, false
	}
	if n.Rectangular != nil {
		r := n.Rectangular.Rect()
		if r.Dx() != 0 || r.Dy() != 0 {
			return r.Dx(), r.Dy(), true
		}
	}
	if w, h, ok := replacedBoundingSize(n); ok {
		return int(math.Round(w)), int(math.Round(h)), true
	}
	return 0, 0, false
}
