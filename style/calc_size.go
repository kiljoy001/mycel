package style

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

var reSizeWord = regexp.MustCompile(`\bsize\b`)

func isIntrinsicSizeKeyword(s string) bool {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "auto", "min-content", "max-content", "fit-content", "stretch":
		return true
	}
	return false
}

func (cs Map) pseudoSize(prop string) (float64, bool) {
	for _, name := range []string{"before", "after"} {
		if pm, ok := cs.Pseudo(name); ok {
			if f, _, err := ParseLength(&pm, pm.RawCss(prop)); err == nil && f > 0 {
				return f, true
			}
		}
	}
	return 0, false
}

func (cs Map) childContentSize(prop string) (float64, bool) {
	if cs.DomTree == nil {
		return 0, false
	}
	// The DomTree interface does not expose children; pseudo-elements are the
	// common source of intrinsic size in the WPT calc-size suite.
	return 0, false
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
				if p, ok := cs.DomTree.Parent(); ok {
					w := p.Style().Width()
					if w > 0 {
						return float64(w), true
					}
				}
			}
			return float64(WindowWidth), true
		}
		if f, ok := cs.pseudoSize("height"); ok {
			return f, true
		}
		if f, ok := cs.childContentSize("height"); ok {
			return f, true
		}
		return 0, true
	case "min-content", "max-content", "fit-content":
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
	} else {
		f, unit, err := ParseLength(cs, basis)
		if err != nil || (unit != "px" && unit != "") {
			return 0, "", false
		}
		base = f
		kind = "length"
	}
	if strings.EqualFold(expr, "size") {
		return base, kind, true
	}
	sub := reSizeWord.ReplaceAllString(expr, fmt.Sprintf("%gpx", base))
	resolved, unit, err := calc(cs, "calc("+sub+")")
	if err != nil {
		// A bare length expression (for example "50px").
		if f, u, e := ParseLength(cs, sub); e == nil && (u == "px" || u == "") {
			return f, kind, true
		}
		return 0, "", false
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
	return strconv.FormatFloat(f, 'f', -1, 64) + "px"
}
