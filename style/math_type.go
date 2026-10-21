package style

import "strings"

func mathLengthUnit(u string) bool {
	switch strings.ToLower(u) {
	case "", "px", "%", "em", "rem", "ex", "ch", "cap", "ic", "lh", "rlh", "vw", "vh", "vmin", "vmax", "vi", "vb", "svi", "svb", "lvi", "lvb", "dvi", "dvb", "cm", "mm", "q", "in", "pt", "pc", "cqw", "cqh", "cqi", "cqb", "cqmin", "cqmax":
		return true
	}
	return false
}

func MathValueTypeForArg(arg string) string {
	terms, ok := parseLinearTerms(arg)
	if !ok {
		return ""
	}
	units := make([]string, 0, len(terms))
	for u, f := range terms {
		if f != 0 || len(terms) == 1 {
			units = append(units, u)
		}
	}
	if len(units) == 0 {
		return "number"
	}
	first := units[0]
	same := true
	for _, u := range units {
		if u != first {
			same = false
			break
		}
	}
	if same {
		switch first {
		case "":
			return "number"
		case "%":
			return "percentage"
		case "deg", "grad", "rad", "turn":
			return "angle"
		case "s", "ms":
			return "time"
		case "dppx", "dpi", "dpcm", "x":
			return "resolution"
		default:
			if mathLengthUnit(first) {
				return "length"
			}
			return "invalid"
		}
	}
	onlyLenPct := true
	for _, u := range units {
		if u == "" || !mathLengthUnit(u) {
			onlyLenPct = false
		}
	}
	if onlyLenPct {
		return "length-percentage"
	}
	return ""
}

func MathValueType(value string) string {
	v := strings.TrimSpace(value)
	low := strings.ToLower(v)
	if strings.HasPrefix(low, "calc(") && strings.HasSuffix(v, ")") {
		inner := v[len("calc(") : len(v)-1]
		if terms, ok := parseLinearTerms(inner); ok {
			return MathValueTypeForArg(formatLinearTerms(terms))
		}
		return ""
	}
	if idx := strings.Index(low, "calc("); idx >= 0 {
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
		if end > idx {
			return MathValueType(v[idx : end+1])
		}
	}
	for _, fn := range []string{"min(", "max(", "clamp("} {
		idx := strings.Index(low, fn)
		if idx < 0 {
			continue
		}
		depth := 0
		end := -1
		for i := idx + len(fn) - 1; i < len(v); i++ {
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
			return ""
		}
		args := splitTopLevelArgs(v[idx+len(fn) : end])
		t := ""
		for _, a := range args {
			if strings.EqualFold(strings.TrimSpace(a), "none") {
				continue
			}
			at := MathValueTypeForArg(a)
			if at == "" {
				if strings.ContainsAny(a, "*/") {
					continue
				}
				at = MathValueType(a)
				if at == "" {
					return "invalid"
				}
			}
			if t == "" {
				t = at
			} else if t != at {
				if (t == "length" && at == "percentage") || (t == "percentage" && at == "length") {
					t = "length-percentage"
				} else {
					return "invalid"
				}
			}
		}
		return t
	}
	return ""
}

func MathTypeAllowedForProperty(prop, value, typ string) bool {
	if typ == "invalid" {
		return false
	}
	low := strings.ToLower(value)
	if prop == "transform" || prop == "translate" || prop == "rotate" || prop == "scale" {
		// Validate the type expected by the first transform function.
		for _, fn := range []string{"rotate3d", "rotatex", "rotatey", "rotatez", "rotate", "skewx", "skewy", "skew", "scalex", "scaley", "scalez", "scale", "translate3d", "translatex", "translatey", "translatez", "translate"} {
			idx := strings.Index(low, fn+"(")
			if idx < 0 {
				continue
			}
			start := idx + len(fn) + 1
			depth := 1
			end := -1
			for i := start; i < len(low); i++ {
				if low[i] == '(' {
					depth++
				} else if low[i] == ')' {
					depth--
					if depth == 0 {
						end = i
						break
					}
				}
			}
			if end < 0 {
				return true
			}
			inner := value[start:end]
			argType := typ
			if strings.Contains(inner, "min(") || strings.Contains(inner, "max(") || strings.Contains(inner, "clamp(") || strings.HasPrefix(strings.TrimSpace(inner), "calc(") {
				argType = MathValueType(inner)
			}
			switch {
			case strings.HasPrefix(fn, "rotate") || strings.HasPrefix(fn, "skew"):
				return argType == "angle"
			case strings.HasPrefix(fn, "scale"):
				return argType == "number" || argType == ""
			case strings.HasPrefix(fn, "translate"):
				return argType == "length" || argType == "percentage" || argType == "length-percentage"
			}
			return true
		}
		return true
	}
	if strings.HasPrefix(prop, "border-") && strings.HasSuffix(prop, "-width") || prop == "outline-width" {
		return typ == "length"
	}
	switch prop {
	case "opacity", "z-index", "order", "flex-grow", "flex-shrink", "scale":
		return typ == "number"
	case "animation-duration", "animation-delay", "transition-duration", "transition-delay":
		return typ == "time"
	case "font-size", "width", "height", "min-width", "min-height", "max-width", "max-height",
		"margin-top", "margin-right", "margin-bottom", "margin-left",
		"padding-top", "padding-right", "padding-bottom", "padding-left",
		"top", "right", "bottom", "left", "text-indent", "letter-spacing", "word-spacing", "gap", "row-gap", "column-gap":
		return typ == "length" || typ == "percentage" || typ == "length-percentage"
	}
	return true
}
