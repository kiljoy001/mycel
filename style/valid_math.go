package style

import (
	"regexp"
	"strconv"
	"strings"
)

var reFuncCall = regexp.MustCompile(`[a-zA-Z][a-zA-Z0-9-]*\(`)
var reNumericUnit = regexp.MustCompile(`^[+-]?(?:\d+(?:\.\d*)?|\.\d+)([a-zA-Z%]+)$`)
var reCSSComment = regexp.MustCompile(`(?s)/\*.*?\*/`)
var reSpaceBeforeParen = regexp.MustCompile(`\s+\)`)
var reExpSign = regexp.MustCompile(`([0-9.])([eE])([+-])([0-9])`)
var reExponentUnit = regexp.MustCompile(`^[+-]?(?:\d+(?:\.\d*)?|\.\d+)[eE][+-]?\d+[a-zA-Z%]*$`)

func knownUnit(u string) bool {
	switch strings.ToLower(u) {
	case "px", "%", "x", "em", "rem", "ex", "ch", "cap", "ic", "lh", "rlh", "vw", "vh", "vmin", "vmax", "vi", "vb", "svi", "svb", "lvi", "lvb", "dvi", "dvb", "cqw", "cqh", "cqi", "cqb", "cqmin", "cqmax", "cm", "mm", "q", "in", "pt", "pc", "deg", "grad", "rad", "turn", "s", "ms", "hz", "khz", "dpi", "dpcm", "dppx", "fr":
		return true
	}
	return false
}

func splitTopLevelArgs(s string) []string {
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
	return out
}

func validMathExpression(arg string) bool {
	a := strings.TrimSpace(arg)
	if a == "" {
		return false
	}
	if strings.HasSuffix(a, "+") || strings.HasSuffix(a, "-") || strings.HasSuffix(a, "*") || strings.HasSuffix(a, "/") {
		return false
	}
	if strings.HasPrefix(a, "*") || strings.HasPrefix(a, "/") {
		return false
	}
	if strings.HasPrefix(a, "+ ") || strings.HasPrefix(a, "- ") {
		return false
	}
	if len(strings.Fields(a)) > 1 && !strings.ContainsAny(a, "+-*/") && !strings.Contains(a, "(") {
		return false
	}
	// Reject invalid numeric units, while allowing constants and identifiers.
	tokenSrc := reExpSign.ReplaceAllString(a, "$1$2$4")
	for _, tok := range strings.FieldsFunc(tokenSrc, func(r rune) bool {
		return r == ' ' || r == '+' || r == '-' || r == '*' || r == '/' || r == '(' || r == ')' || r == ','
	}) {
		t := strings.TrimSpace(tok)
		if t == "" {
			continue
		}
		if reExponentUnit.MatchString(t) {
			continue
		}
		if m := reNumericUnit.FindStringSubmatch(t); m != nil {
			if !knownUnit(m[1]) {
				return false
			}
			continue
		}
		// Bare numbers are fine; only known math constants are allowed when
		// the argument does not contain nested functions.
		if _, err := strconv.ParseFloat(t, 64); err == nil {
			continue
		}
		if !reFuncCall.MatchString(a) {
			switch strings.ToLower(t) {
			case "pi", "e", "nan", "infinity", "size", "none", "-infinity", "+infinity":
			default:
				if t != "" {
					return false
				}
			}
		}
	}
	return true
}

func mathArityOK(name string, args []string) bool {
	for _, a := range args {
		if a == "" {
			return false
		}
	}
	switch name {
	case "asin", "acos", "atan", "sin", "cos", "tan", "sqrt", "abs", "sign", "exp":
		return len(args) == 1
	case "atan2", "pow", "mod", "rem":
		return len(args) == 2
	case "log":
		return len(args) == 1 || len(args) == 2
	case "hypot", "min", "max":
		return len(args) >= 1
	case "clamp":
		return len(args) == 3
	case "progress":
		return len(args) == 3
	case "round":
		return len(args) >= 1 && len(args) <= 3
	case "calc":
		return len(args) == 1
	}
	return true
}

func mathFunction(name string) bool {
	switch name {
	case "calc", "min", "max", "clamp", "round", "mod", "rem", "sin", "cos", "tan", "asin", "acos", "atan", "atan2", "pow", "sqrt", "hypot", "log", "exp", "abs", "sign", "progress":
		return true
	}
	return false
}

// ValidMathSyntax rejects malformed math functions. Non-math values are
// accepted unchanged.
func ValidMathSyntax(value string) bool {
	v := strings.TrimSpace(value)
	if v == "" {
		return true
	}
	lower := strings.ToLower(v)
	hasMath := false
	for _, n := range []string{"calc(", "min(", "max(", "clamp(", "round(", "mod(", "rem(", "sin(", "cos(", "tan(", "asin(", "acos(", "atan(", "atan2(", "pow(", "sqrt(", "hypot(", "log(", "exp(", "abs(", "sign("} {
		if strings.Contains(lower, n) {
			hasMath = true
			break
		}
	}
	if strings.ContainsAny(lower, "#@[]") {
		return false
	}
	if !hasMath || strings.Contains(lower, "if(") || strings.Contains(lower, "attr(") || strings.Contains(lower, "var(") || strings.Contains(lower, "random(") || strings.Contains(lower, "calc-size(") {
		return true
	}
	return validMathValue(v)
}

func validMathValue(v string) bool {
	for i := 0; i < len(v); i++ {
		if !(v[i] == '_' || v[i] == '-' || (v[i] >= 'a' && v[i] <= 'z') || (v[i] >= 'A' && v[i] <= 'Z') || (v[i] >= '0' && v[i] <= '9')) {
			continue
		}
		start := i
		for i < len(v) && (v[i] == '_' || v[i] == '-' || (v[i] >= 'a' && v[i] <= 'z') || (v[i] >= 'A' && v[i] <= 'Z') || (v[i] >= '0' && v[i] <= '9')) {
			i++
		}
		name := strings.ToLower(v[start:i])
		if i >= len(v) || v[i] != '(' {
			continue
		}
		depth := 0
		end := -1
		for j := i; j < len(v); j++ {
			if v[j] == '(' {
				depth++
			} else if v[j] == ')' {
				depth--
				if depth == 0 {
					end = j
					break
				}
			}
		}
		if end < 0 {
			return false
		}
		inner := v[i+1 : end]
		if strings.TrimSpace(inner) == "" {
			return false
		}
		if mathFunction(name) {
			args := splitTopLevelArgs(inner)
			if name == "asin" || name == "acos" || name == "atan" || name == "atan2" ||
				name == "exp" || name == "log" || name == "pow" || name == "sqrt" ||
				name == "sin" || name == "cos" || name == "tan" {
				for _, a := range args {
					// Typed arithmetic may produce a unitless result from
					// dimensioned operands, so only inspect plain arguments.
					if strings.ContainsAny(a, "*/") {
						continue
					}
					for _, tok := range strings.Fields(a) {
						m := reNumericUnit.FindStringSubmatch(tok)
						if m == nil {
							continue
						}
						u := strings.ToLower(m[1])
						ok := false
						switch name {
						case "sin", "cos", "tan":
							ok = u == "deg" || u == "grad" || u == "rad" || u == "turn"
						case "atan2":
							ok = knownUnit(u)
						}
						if !ok {
							return false
						}
					}
				}
			}
			if !mathArityOK(name, args) {
				return false
			}
			if name == "clamp" {
				for i, a := range args {
					low := strings.ToLower(strings.TrimSpace(a))
					if strings.Contains(low, "none") {
						if low != "none" || i == 1 {
							return false
						}
					}
				}
			}
			startArg := 0
			if name == "round" && len(args) > 0 {
				switch strings.ToLower(strings.TrimSpace(args[0])) {
				case "nearest", "up", "down", "to-zero":
					if len(args) != 2 && len(args) != 3 {
						return false
					}
					if len(args) == 2 && hasDimensionedNumber(args[1]) {
						return false
					}
					startArg = 1
				}
			}
			if name == "round" && startArg == 0 && len(args) == 1 && hasDimensionedNumber(args[0]) {
				// The implicit step is the unitless value 1, so a single
				// dimensioned argument has incompatible types.
				return false
			}
			for _, a := range args[startArg:] {
				if !validMathExpression(a) || !validMathNested(a) {
					return false
				}
			}
		} else if !validMathNested(inner) {
			return false
		}
		i = end
	}
	return true
}

func validMathNested(s string) bool {
	low := strings.ToLower(s)
	for _, n := range []string{"asin(", "acos(", "atan(", "atan2(", "sin(", "cos(", "tan(", "pow(", "sqrt(", "hypot(", "log(", "exp(", "abs(", "sign(", "calc(", "min(", "max(", "clamp(", "round(", "mod(", "rem("} {
		if strings.Contains(low, n) {
			return validMathValue(s)
		}
	}
	return true
}

// BalanceMathParens closes math function blocks left open at the end of a
// value. CSS tokenization implicitly closes open blocks at EOF.
func BalanceMathParens(value string) string {
	v := strings.TrimSpace(value)
	low := strings.ToLower(v)
	hasMath := false
	for _, n := range []string{"calc(", "min(", "max(", "clamp(", "round(", "mod(", "rem(", "abs(", "sign(", "sin(", "cos(", "tan(", "asin(", "acos(", "atan(", "pow(", "sqrt(", "log(", "exp(", "hypot("} {
		if strings.Contains(low, n) {
			hasMath = true
			break
		}
	}
	if !hasMath {
		return value
	}
	v = reSpaceBeforeParen.ReplaceAllString(v, ")")
	depth := 0
	inQuote := byte(0)
	for i := 0; i < len(v); i++ {
		ch := v[i]
		if inQuote != 0 {
			if ch == inQuote {
				inQuote = 0
			}
			continue
		}
		switch ch {
		case '\'', '"':
			inQuote = ch
		case '(':
			depth++
		case ')':
			if depth > 0 {
				depth--
			}
		}
	}
	if depth > 0 {
		v += strings.Repeat(")", depth)
	}
	return v
}

// StripCSSComments removes CSS comment tokens from a declaration value.
func StripCSSComments(value string) string {
	return reCSSComment.ReplaceAllString(value, " ")
}

func hasDimensionedNumber(s string) bool {
	for _, tok := range strings.FieldsFunc(s, func(r rune) bool {
		return r == ' ' || r == '+' || r == '-' || r == '*' || r == '/' || r == '(' || r == ')' || r == ','
	}) {
		if reNumericUnit.MatchString(tok) {
			return true
		}
	}
	return false
}

// CanonicalIdentFunction validates and canonicalizes the ident() function.
func CanonicalIdentFunction(value string) (string, bool) {
	v := strings.TrimSpace(value)
	low := strings.ToLower(v)
	if !strings.HasPrefix(low, "ident(") || !strings.HasSuffix(v, ")") {
		return value, true
	}
	inner := strings.TrimSpace(v[len("ident(") : len(v)-1])
	if inner == "" {
		return "", false
	}
	if reFuncCall.MatchString(inner) {
		return "", false
	}
	for _, tok := range strings.FieldsFunc(inner, func(r rune) bool {
		return r == ' ' || r == '\t' || r == '\n' || r == '\r'
	}) {
		if reNumericUnit.MatchString(tok) {
			return "", false
		}
	}
	inner = strings.Join(strings.Fields(inner), " ")
	return "ident(" + inner + ")", true
}

// ValidInheritFunction reports whether every inherit() function in value has a
// valid custom-property name and optional fallback.
func ValidInheritFunction(value string) bool {
	low := strings.ToLower(value)
	for off := 0; ; {
		i := strings.Index(low[off:], "inherit(")
		if i < 0 {
			return true
		}
		i += off
		end := mathMatchParen(value, i+len("inherit")-1)
		if end < 0 {
			return false
		}
		inner := strings.TrimSpace(value[i+len("inherit(") : end])
		if !strings.HasPrefix(inner, "--") {
			return false
		}
		j := 2
		for j < len(inner) {
			c := inner[j]
			if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_' || c == '-' {
				j++
				continue
			}
			break
		}
		rest := strings.TrimSpace(inner[j:])
		if rest != "" && !strings.HasPrefix(rest, ",") {
			return false
		}
		off = end + 1
	}
}

// ComputedIdentFunction evaluates ident() to its resulting identifier.
func ComputedIdentFunction(value string) string {
	v := strings.TrimSpace(value)
	low := strings.ToLower(v)
	if !strings.HasPrefix(low, "ident(") || !strings.HasSuffix(v, ")") {
		return value
	}
	inner := strings.TrimSpace(v[len("ident(") : len(v)-1])
	var sb strings.Builder
	for i := 0; i < len(inner); {
		c := inner[i]
		if c == '"' || c == '\'' {
			q := c
			i++
			for i < len(inner) {
				if inner[i] == '\\' && i+1 < len(inner) {
					sb.WriteByte(inner[i+1])
					i += 2
					continue
				}
				if inner[i] == q {
					i++
					break
				}
				sb.WriteByte(inner[i])
				i++
			}
			continue
		}
		if c == ' ' || c == '\t' || c == '\r' || c == '\n' {
			i++
			continue
		}
		sb.WriteByte(c)
		i++
	}
	res := sb.String()
	if res == "" {
		return "none"
	}
	if (res[0] >= '0' && res[0] <= '9') || (res[0] == '-' && len(res) > 1 && res[1] >= '0' && res[1] <= '9') {
		res = "\\3" + string(res[0]) + " " + res[1:]
	}
	return res
}
