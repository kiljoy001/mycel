package style

import (
	"strconv"
	"strings"
)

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
	if strings.Contains(low, "progress(") {
		masked := maskProgressMathFunctions(v)
		if strings.Contains(strings.ToLower(masked), "progress(") {
			return ""
		}
		if t := MathValueType(masked); t != "" {
			return t
		}
		if t := MathValueTypeForArg(masked); t != "" {
			return t
		}
		if _, err := strconv.ParseFloat(strings.TrimSpace(masked), 64); err == nil {
			return "number"
		}
	}
	if strings.Contains(low, "sibling-index(") || strings.Contains(low, "sibling-count(") {
		return ""
	}
	if !strings.HasPrefix(low, "calc(") && strings.Contains(low, "sign(") && strings.Contains(low, " * ") && mathHasLengthUnit(low) {
		idx := strings.Index(low, "sign(")
		if idx >= 0 {
			end := mathMatchParen(low, idx+len("sign")-1)
			if end > idx {
				at := MathValueTypeForArg(v[idx+len("sign(") : end])
				if at == "" || at == "invalid" || at == "percentage" {
					return "invalid"
				}
			}
		}
		return "length"
	}
	if strings.Contains(low, "abs(") && strings.Contains(low, "*") && strings.Contains(low, "%") && mathHasLengthUnit(low) {
		return "invalid"
	}
	if strings.HasPrefix(low, "calc(") && strings.HasSuffix(v, ")") {
		inner := v[len("calc(") : len(v)-1]
		if terms, ok := parseLinearTerms(inner); ok {
			return MathValueTypeForArg(formatLinearTerms(terms))
		}
		if isSingleMathCall(inner) {
			if t := MathValueType(inner); t != "" {
				return t
			}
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
	firstFn, firstIdx := firstMathCall(low)
	for _, fn := range []string{"atan2(", "atan(", "acos(", "asin(", "round(", "mod(", "rem(", "abs(", "sign(", "sqrt(", "hypot(", "log(", "exp(", "pow(", "sin(", "cos(", "tan("} {
		if firstFn != "" && fn != firstFn {
			continue
		}
		idx := findMathCall(low, fn)
		if firstFn != "" {
			idx = firstIdx
		}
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
		name := strings.TrimSuffix(fn, "(")
		args := splitTopLevelArgs(v[idx+len(fn) : end])
		switch name {
		case "round":
			if len(args) > 0 {
				switch strings.ToLower(strings.TrimSpace(args[0])) {
				case "nearest", "up", "down", "to-zero":
					args = args[1:]
				}
			}
			if len(args) == 1 {
				return "number"
			}
			if len(args) != 2 {
				return "invalid"
			}
			at := MathValueTypeForArg(args[0])
			bt := MathValueTypeForArg(args[1])
			if at == "" {
				at = MathValueType(args[0])
			}
			if bt == "" {
				bt = MathValueType(args[1])
			}
			if at == "" && strings.ContainsAny(args[0], "*/") {
				at = "number"
			}
			if bt == "" && strings.ContainsAny(args[1], "*/") {
				bt = "number"
			}
			return mathSameArgTypeVals(at, bt)
		case "mod", "rem":
			if len(args) != 2 {
				return "invalid"
			}
			at := MathValueTypeForArg(args[0])
			bt := MathValueTypeForArg(args[1])
			if at == "" {
				at = MathValueType(args[0])
			}
			if bt == "" {
				bt = MathValueType(args[1])
			}
			if at == "" && strings.ContainsAny(args[0], "*/") {
				at = bt
			}
			if bt == "" && strings.ContainsAny(args[1], "*/") {
				bt = at
			}
			return mathSameArgTypeVals(at, bt)
		case "abs":
			if len(args) != 1 {
				return "invalid"
			}
			at := MathValueTypeForArg(args[0])
			if at == "" {
				at = MathValueType(args[0])
			}
			if at == "" {
				return "invalid"
			}
			return at
		case "sign":
			if len(args) != 1 {
				return "invalid"
			}
			at := MathValueTypeForArg(args[0])
			if at == "" {
				at = MathValueType(args[0])
			}
			if at == "" && strings.ContainsAny(args[0], "*/") {
				at = "number"
			}
			if at == "" || at == "invalid" || at == "percentage" {
				return "invalid"
			}
			return "number"
		case "sin", "cos", "tan":
			if len(args) != 1 {
				return "invalid"
			}
			at := MathValueTypeForArg(args[0])
			if at == "" {
				at = MathValueType(args[0])
			}
			if at == "" && strings.ContainsAny(args[0], "*/") {
				at = "number"
			}
			if at != "number" && at != "angle" {
				return "invalid"
			}
			return "number"
		case "asin", "acos", "atan":
			if len(args) != 1 {
				return "invalid"
			}
			at := MathValueTypeForArg(args[0])
			if at == "" {
				at = MathValueType(args[0])
			}
			if at != "number" {
				return "invalid"
			}
			return "angle"
		case "atan2":
			if len(args) != 2 {
				return "invalid"
			}
			at := MathValueTypeForArg(args[0])
			bt := MathValueTypeForArg(args[1])
			if at == "" && strings.ContainsAny(args[0], "*/") {
				at = "number"
			}
			if bt == "" && strings.ContainsAny(args[1], "*/") {
				bt = "number"
			}
			if at == "" || bt == "" || at == "invalid" || bt == "invalid" || at != bt {
				return "invalid"
			}
			return "angle"
		case "hypot":
			if len(args) < 1 {
				return "invalid"
			}
			t := MathValueTypeForArg(args[0])
			if t == "" {
				t = MathValueType(args[0])
			}
			if t == "" || t == "invalid" {
				return "invalid"
			}
			for _, a := range args[1:] {
				at := MathValueTypeForArg(a)
				if at == "" {
					at = MathValueType(a)
				}
				if at == "" || at == "invalid" {
					return "invalid"
				}
				if at != t {
					if mathLengthLike(t) && mathLengthLike(at) {
						t = "length-percentage"
						continue
					}
					return "invalid"
				}
			}
			return t
		case "pow", "sqrt", "log", "exp":
			for _, a := range args {
				at := MathValueTypeForArg(a)
				if at == "" {
					at = MathValueType(a)
				}
				if at == "" && strings.ContainsAny(a, "*/") {
					at = "number"
				}
				if at != "number" {
					return "invalid"
				}
			}
			return "number"
		}
	}
	for _, fn := range []string{"min(", "max(", "clamp("} {
		idx := findMathCall(low, fn)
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
	if strings.Contains(low, "sign(") && strings.Contains(low, "*") {
		if mathHasLengthUnit(low) {
			return "length"
		}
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
	case "opacity", "z-index", "order", "flex-grow", "flex-shrink", "scale", "font-weight", "tab-size":
		return typ == "number"
	case "animation-duration", "animation-delay", "transition-duration", "transition-delay":
		return typ == "time"
	case "font-size", "width", "height", "min-width", "min-height", "max-width", "max-height",
		"margin-top", "margin-right", "margin-bottom", "margin-left",
		"padding-top", "padding-right", "padding-bottom", "padding-left",
		"top", "right", "bottom", "left", "text-indent", "letter-spacing", "word-spacing", "gap", "row-gap", "column-gap", "outline-offset":
		return typ == "length" || typ == "percentage" || typ == "length-percentage"
	}
	return true
}

func mathSameArgType(a, b string) string {
	return mathSameArgTypeVals(MathValueTypeForArg(a), MathValueTypeForArg(b))
}

func mathLengthLike(t string) bool {
	return t == "length" || t == "percentage" || t == "length-percentage"
}

func mathSameArgTypeVals(at, bt string) string {
	if at == "" || bt == "" || at == "invalid" || bt == "invalid" {
		return "invalid"
	}
	if at == bt {
		return at
	}
	if mathLengthLike(at) && mathLengthLike(bt) {
		return "length-percentage"
	}
	return "invalid"
}

func mathMatchParen(s string, open int) int {
	depth := 0
	for i := open; i < len(s); i++ {
		switch s[i] {
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

func findMathCall(s, fn string) int {
	off := 0
	for {
		i := strings.Index(s[off:], fn)
		if i < 0 {
			return -1
		}
		i += off
		if i == 0 || !isMathIdentChar(s[i-1]) {
			return i
		}
		off = i + 1
	}
}

func isMathIdentChar(c byte) bool {
	return c == '_' || c == '-' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9')
}

func firstMathCall(s string) (string, int) {
	names := []string{"round(", "mod(", "rem(", "abs(", "sign(", "atan2(", "atan(", "acos(", "asin(", "sqrt(", "hypot(", "log(", "exp(", "pow(", "sin(", "cos(", "tan(", "min(", "max(", "clamp("}
	for i := 0; i < len(s); i++ {
		if i > 0 && isMathIdentChar(s[i-1]) {
			continue
		}
		for _, n := range names {
			if strings.HasPrefix(s[i:], n) {
				return n, i
			}
		}
	}
	return "", -1
}
