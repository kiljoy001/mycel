package style

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
)

var reSizeWord = regexp.MustCompile(`\bsize\b`)
var reCalcSizePercent = regexp.MustCompile(`-?(?:[0-9]+(?:\.[0-9]*)?|\.[0-9]+)%`)

func isIntrinsicSizeKeyword(s string) bool {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "auto", "min-content", "max-content", "fit-content", "stretch":
		return true
	}
	return false
}

func (cs Map) pseudoSize(prop string) (float64, bool) {
	physical := prop
	switch prop {
	case "block-size", "min-block-size", "max-block-size":
		physical = "height"
	case "inline-size", "min-inline-size", "max-inline-size":
		physical = "width"
	}
	for _, name := range []string{"before", "after"} {
		if pm, ok := cs.Pseudo(name); ok {
			for _, p := range []string{prop, physical} {
				if f, _, err := ParseLength(&pm, pm.RawCss(p)); err == nil && f > 0 {
					return f, true
				}
			}
		}
	}
	return 0, false
}

func (cs Map) childContentSize(prop string) (float64, bool) {
	if cs.DomTree == nil {
		return 0, false
	}
	if p, ok := cs.DomTree.(interface {
		ContentSize(string) (float64, bool)
	}); ok {
		return p.ContentSize(prop)
	}
	return 0, false
}

func (cs Map) PercentageBasis(prop string) float64 {
	return cs.percentageBasis(prop)
}

func (cs Map) percentageBasis(prop string) float64 {
	if cs.DomTree == nil {
		return 0
	}
	p, ok := cs.DomTree.Parent()
	if !ok {
		return 0
	}
	switch prop {
	case "height", "min-height", "max-height", "block-size", "min-block-size", "max-block-size":
		if h := p.Style().Height(); h > 0 {
			return float64(h)
		}
		if raw := strings.ToLower(strings.TrimSpace(p.Style().RawCss("height"))); raw == "100%" || raw == "100vh" {
			_, vh := viewportSize(&cs)
			return float64(vh)
		}
		return 0
	default:
		return float64(p.Style().Width())
	}
}

// IntrinsicSize resolves an intrinsic sizing keyword used inside calc-size().
func (cs Map) IntrinsicSize(prop, keyword string) (float64, bool) {
	kw := strings.ToLower(strings.TrimSpace(keyword))
	vertical := prop == "height" || strings.HasSuffix(prop, "-height")
	switch kw {
	case "any":
		return 0, true
	case "auto", "stretch":
		if !vertical {
			if cs.DomTree != nil {
				for p, ok := cs.DomTree.Parent(); ok; p, ok = p.Parent() {
					if w := p.Style().Width(); w > 0 {
						return float64(w), true
					}
					if _, hasParent := p.Parent(); !hasParent {
						break
					}
				}
			}
			return float64(WindowWidth), true
		}
		if kw == "stretch" && cs.DomTree != nil {
			if p, ok := cs.DomTree.Parent(); ok {
				if h := p.Style().Height(); h > 0 {
					return float64(h), true
				}
			}
		}
		if f, ok := cs.pseudoSize("height"); ok {
			return f, true
		}
		if f, ok := cs.childContentSize("height"); ok {
			return f, true
		}
		return 0, true
	case "min-content", "max-content", "fit-content":
		if cs.DomTree != nil {
			if provider, ok := cs.DomTree.(interface {
				IntrinsicSize(string, string) (float64, bool)
			}); ok {
				if f, ok := provider.IntrinsicSize(prop, kw); ok {
					return f, true
				}
			}
		}
		if f, ok := cs.pseudoSize(prop); ok {
			return f, true
		}
		if f, ok := cs.childContentSize(prop); ok {
			return f, true
		}
		if !vertical {
			return 100, true
		}
		return 100, true
	}
	return 0, false
}

// ResolveCalcSize evaluates calc-size(<basis>, <expression>) for a property.
// The returned kind describes the basis: a keyword name, "length", or "any".
func ResolveCalcSize(cs *Map, prop, value string) (px float64, kind string, ok bool) {
	v := strings.TrimSpace(value)
	low := strings.ToLower(v)
	if !strings.HasPrefix(low, "calc-size(") || !strings.HasSuffix(low, ")") {
		return 0, "", false
	}
	inner := strings.TrimSpace(v[len("calc-size(") : len(v)-1])
	parts := splitCalcSizeArgs(inner)
	if len(parts) != 2 {
		return 0, "", false
	}
	basis := strings.TrimSpace(parts[0])
	expr := strings.TrimSpace(parts[1])
	lowBasis := strings.ToLower(basis)
	var base float64
	if isIntrinsicSizeKeyword(lowBasis) || lowBasis == "any" {
		if lowBasis == "any" {
			kind = "any"
			base = 0
		} else {
			f, good := cs.IntrinsicSize(prop, lowBasis)
			if !good {
				return 0, "", false
			}
			kind = lowBasis
			base = f
		}
	} else if strings.HasPrefix(lowBasis, "calc-size(") {
		f, innerKind, good := ResolveCalcSize(cs, prop, basis)
		if !good {
			return 0, "", false
		}
		base = f
		kind = innerKind
	} else {
		if strings.HasSuffix(strings.TrimSpace(basis), "%") {
			f, err := strconv.ParseFloat(strings.TrimSuffix(strings.TrimSpace(basis), "%"), 64)
			if err != nil {
				return 0, "", false
			}
			base = f * cs.percentageBasis(prop) / 100
			kind = "percentage"
		} else {
			f, unit, err := ParseLength(cs, basis)
			if err != nil || (unit != "px" && unit != "") {
				return 0, "", false
			}
			base = f
			kind = "length"
		}
	}
	if strings.EqualFold(expr, "size") {
		if kind == "percentage" && base == 0 {
			if f, ok := cs.IntrinsicSize(prop, "auto"); ok {
				return f, kind, true
			}
		}
		return base, kind, true
	}
	sub := reSizeWord.ReplaceAllString(expr, fmt.Sprintf("(%gpx)", base))
	pctBasis := cs.percentageBasis(prop)
	sub = reCalcSizePercent.ReplaceAllStringFunc(sub, func(tok string) string {
		f, err := strconv.ParseFloat(strings.TrimSuffix(tok, "%"), 64)
		if err != nil {
			return tok
		}
		return "(" + strconv.FormatFloat(f*pctBasis/100, 'g', -1, 64) + "px)"
	})
	resolved, unit, err := calc(cs, "calc("+sub+")")
	if err != nil {
		// A bare length expression (for example "50px").
		if f, u, e := ParseLength(cs, sub); e == nil && (u == "px" || u == "") {
			return f, kind, true
		}
		return 0, "", false
	}
	if unit == "%" {
		return resolved * cs.percentageBasis(prop) / 100, kind, true
	}
	if unit != "px" && unit != "" {
		return 0, "", false
	}
	return resolved, kind, true
}

func splitCalcSizeArgs(s string) []string {
	var out []string
	depth := 0
	start := 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '(':
			depth++
		case ')':
			if depth > 0 {
				depth--
			}
		case ',':
			if depth == 0 {
				out = append(out, strings.TrimSpace(s[start:i]))
				start = i + 1
			}
		}
	}
	out = append(out, strings.TrimSpace(s[start:]))
	if len(out) != 2 {
		return nil
	}
	return out
}

func FormatCalcSizePx(f float64) string {
	return strconv.FormatFloat(f, 'g', 6, 64) + "px"
}

func isComputedLengthProperty(prop string) bool {
	switch prop {
	case "width", "height", "min-width", "min-height", "max-width", "max-height",
		"inline-size", "block-size", "min-inline-size", "min-block-size", "max-inline-size", "max-block-size",
		"top", "right", "bottom", "left", "font-size", "line-height", "letter-spacing", "word-spacing",
		"border-radius", "border-top-left-radius", "border-top-right-radius", "border-bottom-left-radius", "border-bottom-right-radius",
		"outline-width", "outline-offset", "text-indent", "gap", "row-gap", "column-gap", "flex-basis", "border-spacing", "vertical-align":
		return true
	}
	for _, p := range []string{"margin-", "padding-", "border-", "inset-", "scroll-margin-", "scroll-padding-"} {
		if strings.HasPrefix(prop, p) && (strings.HasSuffix(prop, "-width") || strings.Contains(p, "margin") || strings.Contains(p, "padding") || strings.Contains(p, "inset")) {
			return true
		}
	}
	return false
}

func canonicalizeComputedLength(cs Map, prop, val string) string {
	if !isComputedLengthProperty(prop) || val == "" || strings.ContainsAny(val, "()") {
		return val
	}
	low := strings.ToLower(strings.TrimSpace(val))
	switch low {
	case "auto", "none", "normal", "inherit", "initial", "unset", "revert", "revert-layer":
		return val
	}
	if f, unit, err := ParseLength(&cs, val); err == nil && unit != "" && unit != "%" && unit != "fr" {
		if math.IsNaN(f) || math.IsInf(f, 0) {
			switch prop {
			case "width", "height", "min-width", "min-height", "max-width", "max-height", "inline-size", "block-size", "min-inline-size", "min-block-size", "max-inline-size", "max-block-size", "font-size":
				return "0px"
			}
		}
		return FormatCalcSizePx(f)
	}
	return val
}

func ResolveNestedCalc(cs *Map, value string) string {
	v := value
	for {
		low := strings.ToLower(v)
		idx := strings.Index(low, "calc(")
		if idx < 0 {
			return v
		}
		depth := 0
		end := -1
		for i := idx + len("calc("); i < len(v); i++ {
			if v[i] == '(' {
				depth++
			} else if v[i] == ')' {
				if depth == 0 {
					end = i
					break
				}
				depth--
			}
		}
		if end < 0 {
			return v
		}
		inner := strings.TrimSpace(v[idx+len("calc(") : end])
		if simpleMathValue(inner) {
			v = v[:idx] + inner + v[end+1:]
			continue
		}
		f, unit, err := calc(cs, v[idx:end+1])
		if err != nil {
			return v
		}
		var repl string
		switch unit {
		case "px":
			repl = fmt.Sprintf("%gpx", f)
		case "%":
			repl = fmt.Sprintf("%g%%", f)
		case "rad":
			repl = fmt.Sprintf("%gdeg", f*180/math.Pi)
		case "":
			repl = fmt.Sprintf("%g", f)
		default:
			repl = fmt.Sprintf("%g%s", f, unit)
		}
		v = v[:idx] + repl + v[end+1:]
	}
}

func IsSingleCalcExpression(v string) bool {
	s := strings.TrimSpace(strings.ToLower(v))
	if !strings.HasPrefix(s, "calc(") {
		return false
	}
	depth := 0
	for i := 0; i < len(s); i++ {
		if s[i] == '(' {
			depth++
		} else if s[i] == ')' {
			depth--
			if depth == 0 {
				return i == len(s)-1
			}
		}
	}
	return false
}

func CanonicalizeRelativeCalcs(cs *Map, value string) string {
	v := value
	pos := 0
	for pos < len(v) {
		idxRel := strings.Index(strings.ToLower(v[pos:]), "calc(")
		if idxRel < 0 {
			return v
		}
		idx := pos + idxRel
		depth := 0
		end := -1
		for i := idx + len("calc(") - 1; i < len(v); i++ {
			if v[i] == '(' {
				depth++
			} else if v[i] == ')' {
				depth--
				if depth == 0 {
					end = i
					break
				}
			}
		}
		if end < 0 {
			return v
		}
		inner := v[idx+len("calc(") : end]
		terms, ok := parseLinearTerms(inner)
		if !ok {
			pos = end + 1
			continue
		}
		for u, f := range terms {
			if u == "px" || u == "%" || u == "" || u == "deg" || u == "s" || u == "dppx" {
				continue
			}
			if u == "em" {
				delete(terms, u)
				terms["px"] += f * mathFontSize(cs)
				continue
			}
			if pf, pu, err := ParseLength(cs, formatMathNumber(f)+u); err == nil && pu == "px" {
				delete(terms, u)
				terms["px"] += pf
			}
		}
		repl := "calc(" + formatLinearTerms(terms) + ")"
		v = v[:idx] + repl + v[end+1:]
		pos = idx + len(repl)
	}
	return v
}

var reViewportPercentTerm = regexp.MustCompile(`-?(?:[0-9]+(?:\.[0-9]*)?|\.[0-9]+)%`)

// ResolveViewportPercentMath resolves percentages in a calc() expression when
// the property has a definite percentage basis.
func ResolveViewportPercentMath(cs *Map, prop, value string) string {
	if cs == nil || !strings.Contains(value, "%") {
		return value
	}
	low := strings.ToLower(value)
	if !strings.Contains(low, "vw") && !strings.Contains(low, "vh") &&
		!strings.Contains(low, "vi") && !strings.Contains(low, "vb") && !strings.Contains(low, "vmin") && !strings.Contains(low, "vmax") {
		return value
	}
	basis := cs.percentageBasis(prop)
	if basis <= 0 {
		return value
	}
	resolved := reViewportPercentTerm.ReplaceAllStringFunc(value, func(tok string) string {
		f, err := strconv.ParseFloat(strings.TrimSuffix(tok, "%"), 64)
		if err != nil {
			return tok
		}
		return strconv.FormatFloat(f*basis/100, 'g', -1, 64) + "px"
	})
	if strings.HasPrefix(strings.ToLower(strings.TrimSpace(resolved)), "calc(") {
		if f, unit, err := calc(cs, resolved); err == nil && unit == "px" {
			return FormatCalcSizePx(f)
		}
	}
	return value
}

var reTypedOMRelativeLength = regexp.MustCompile(`-?(?:[0-9]+(?:\.[0-9]*)?|\.[0-9]+)(?:em|rem|ex|ch|cap|ic|lh|rlh|vw|vh|vmin|vmax|vi|vb|cm|mm|q|in|pt|pc)`)

func replaceTypedOMRelativeLengths(cs *Map, expr string) string {
	return reTypedOMRelativeLength.ReplaceAllStringFunc(expr, func(tok string) string {
		if f, unit, err := ParseLength(cs, tok); err == nil && unit != "%" {
			return strconv.FormatFloat(f, 'g', -1, 64) + "px"
		}
		return tok
	})
}

func simplifyTypedOMMinMax(expr string) string {
	low := strings.ToLower(strings.TrimSpace(expr))
	for _, fn := range []string{"min", "max"} {
		if !strings.HasPrefix(low, fn+"(") || !strings.HasSuffix(expr, ")") {
			continue
		}
		inner := strings.TrimSpace(expr[len(fn)+1 : len(expr)-1])
		parts := splitTopLevelArgs(inner)
		if len(parts) < 2 {
			return expr
		}
		vals := make([]float64, 0, len(parts))
		for _, p := range parts {
			if !strings.HasSuffix(strings.TrimSpace(p), "px") {
				return expr
			}
			f, err := strconv.ParseFloat(strings.TrimSuffix(strings.TrimSpace(p), "px"), 64)
			if err != nil {
				return expr
			}
			vals = append(vals, f)
		}
		best := vals[0]
		for _, v := range vals[1:] {
			if (fn == "min" && v < best) || (fn == "max" && v > best) {
				best = v
			}
		}
		return strconv.FormatFloat(best, 'g', -1, 64) + "px"
	}
	return expr
}

func normalizeTypedOMCalcSize(cs *Map, prop, value string) string {
	v := strings.TrimSpace(value)
	low := strings.ToLower(v)
	idx := strings.Index(low, "calc-size(")
	if idx < 0 {
		return v
	}
	depth, end := 0, -1
	for i := idx + len("calc-size("); i < len(v); i++ {
		switch v[i] {
		case '(':
			depth++
		case ')':
			if depth == 0 {
				end = i
			} else {
				depth--
			}
		}
		if end >= 0 {
			break
		}
	}
	if end < 0 {
		return v
	}
	parts := splitCalcSizeArgs(v[idx+len("calc-size(") : end])
	if len(parts) != 2 {
		return v
	}
	basis := strings.TrimSpace(parts[0])
	if strings.Contains(strings.ToLower(basis), "calc-size(") {
		if cb, ok := CanonicalSizing(prop, basis); ok {
			basis = normalizeTypedOMCalcSize(cs, prop, cb)
		} else {
			basis = normalizeTypedOMCalcSize(cs, prop, basis)
		}
	}
	expr := replaceTypedOMRelativeLengths(cs, strings.TrimSpace(parts[1]))
	expr = simplifyTypedOMMinMax(expr)
	if strings.HasSuffix(expr, "* size") {
		coef := strings.TrimSpace(strings.TrimSuffix(expr, "* size"))
		if strings.Contains(coef, ".") {
			expr = "(" + expr + ")"
		}
	}
	return v[:idx] + "calc-size(" + basis + ", " + expr + ")" + normalizeTypedOMCalcSize(cs, prop, v[end+1:])
}

// CanonicalizeTypedOMCalcSize returns the computedStyleMap serialization of a
// calc-size() value.
func CanonicalizeTypedOMCalcSize(cs *Map, prop, raw string) string {
	if canon, ok := CanonicalSizing(prop, raw); ok {
		return normalizeTypedOMCalcSize(cs, prop, canon)
	}
	return ""
}
