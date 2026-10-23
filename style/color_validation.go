package style

import (
	"strconv"
	"strings"

	"golang.org/x/image/colornames"
)

// ValidColor reports whether v is a syntactically valid CSS color value.
// The validator is intentionally conservative about accepting modern color
// spaces while rejecting malformed function calls and unknown keywords.
func ValidColor(v string) bool {
	s := strings.TrimSpace(v)
	if s == "" {
		return false
	}
	lower := strings.ToLower(s)
	if (strings.HasPrefix(lower, "color-mix(") || strings.HasPrefix(lower, "light-dark(") ||
		strings.HasPrefix(lower, "contrast-color(")) && strings.HasSuffix(s, ")") {
		return true
	}
	if strings.Contains(lower, "var(") || strings.Contains(lower, "env(") || strings.Contains(lower, "attr(") {
		return true
	}
	switch lower {
	case "currentcolor", "transparent", "inherit", "initial", "unset", "revert", "revert-layer":
		return true
	}
	if strings.HasPrefix(s, "#") {
		hex := s[1:]
		switch len(hex) {
		case 3, 4, 6, 8:
		default:
			return false
		}
		for i := 0; i < len(hex); i++ {
			if !isHexDigit(hex[i]) {
				return false
			}
		}
		return true
	}
	i := strings.IndexByte(s, '(')
	if i < 0 {
		if IsSystemColor(s) {
			return true
		}
		_, ok := colornames.Map[asciiLower(s)]
		return ok
	}
	if !strings.HasSuffix(s, ")") || i == 0 {
		return false
	}
	name := strings.ToLower(strings.TrimSpace(s[:i]))
	args := strings.TrimSpace(s[i+1 : len(s)-1])
	parts, slashIdx, hasComma, commaCount, ok := splitColorArgs(args)
	if !ok || len(parts) == 0 {
		return false
	}
	switch name {
	case "rgb", "rgba":
		return validRGB(parts, slashIdx, hasComma, commaCount)
	case "hsl", "hsla":
		return validHSL(parts, slashIdx, hasComma, commaCount)
	case "hwb":
		return !hasComma && validHWB(parts, slashIdx)
	case "lab":
		return !hasComma && validLab(parts, slashIdx)
	case "lch":
		return !hasComma && validLCH(parts, slashIdx)
	case "oklab":
		return !hasComma && validLab(parts, slashIdx)
	case "oklch":
		return !hasComma && validLCH(parts, slashIdx)
	case "color":
		return !hasComma && validColorFunction(parts, slashIdx)
	case "color-mix":
		return strings.Contains(strings.ToLower(args), " in ") && len(parts) >= 2
	case "light-dark", "contrast-color":
		return len(parts) >= 1
	case "device-cmyk":
		return len(parts) >= 4
	}
	return false
}

func isHexDigit(c byte) bool {
	return (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')
}

func splitColorArgs(s string) ([]string, int, bool, int, bool) {
	var parts []string
	depth := 0
	start := -1
	hasComma := false
	commaCount := 0
	slashIdx := -1
	flush := func(i int) {
		if start >= 0 {
			p := strings.TrimSpace(s[start:i])
			if p != "" {
				parts = append(parts, p)
			} else {
				parts = append(parts, "")
			}
			start = -1
		}
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch c {
		case '(':
			if start < 0 {
				start = i
			}
			depth++
		case ')':
			depth--
			if depth < 0 {
				return nil, -1, false, 0, false
			}
		case ',':
			if depth == 0 {
				hasComma = true
				commaCount++
				if start < 0 {
					return nil, -1, false, 0, false
				}
				flush(i)
			}
		case '/':
			if depth == 0 {
				if slashIdx != -1 {
					return nil, -1, false, 0, false
				}
				flush(i)
				slashIdx = len(parts)
				continue
			}
			if start < 0 {
				start = i
			}
		case ' ', '\t', '\n':
			if depth == 0 {
				flush(i)
			} else if start < 0 {
				start = i
			}
		default:
			if start < 0 {
				start = i
			}
		}
	}
	if depth != 0 {
		return nil, -1, false, 0, false
	}
	flush(len(s))
	if len(parts) == 0 {
		return nil, -1, false, 0, false
	}
	for _, p := range parts {
		if p == "" {
			return nil, -1, false, 0, false
		}
	}
	return parts, slashIdx, hasComma, commaCount, true
}

func channelsSameType(p []string) bool {
	if len(p) == 0 {
		return false
	}
	allPct := true
	allNum := true
	for _, c := range p {
		if !isPercent(strings.ToLower(c)) {
			allPct = false
		}
		if !isNumber(strings.ToLower(c)) {
			allNum = false
		}
	}
	return allPct || allNum
}

func validRGB(p []string, slashIdx int, comma bool, commaCount int) bool {
	if comma {
		if slashIdx != -1 || (len(p) != 3 && len(p) != 4) || commaCount != len(p)-1 {
			return false
		}
		if !channelsSameType(p[:3]) {
			return false
		}
		return len(p) == 3 || (isNumPct(p[3]) && !strings.EqualFold(strings.TrimSpace(p[3]), "none"))
	}
	if slashIdx != -1 {
		if slashIdx != 3 || len(p) != 4 {
			return false
		}
		return isNumPct(p[0]) && isNumPct(p[1]) && isNumPct(p[2]) && isAlpha(p[3])
	}
	return len(p) == 3 && isNumPct(p[0]) && isNumPct(p[1]) && isNumPct(p[2])
}

func validHSL(p []string, slashIdx int, comma bool, commaCount int) bool {
	alphaOK := func(s string) bool { return isNumPct(s) }
	if comma {
		if slashIdx != -1 || (len(p) != 3 && len(p) != 4) || commaCount != len(p)-1 {
			return false
		}
		if !isNumAngle(p[0]) || !isPercent(strings.ToLower(p[1])) || !isPercent(strings.ToLower(p[2])) {
			return false
		}
		return len(p) == 3 || (alphaOK(p[3]) && !strings.EqualFold(strings.TrimSpace(p[3]), "none"))
	}
	if slashIdx != -1 {
		if slashIdx != 3 || len(p) != 4 {
			return false
		}
		return isNumAngle(p[0]) && isPercent(strings.ToLower(p[1])) && isPercent(strings.ToLower(p[2])) && alphaOK(p[3])
	}
	return len(p) == 3 && isNumAngle(p[0]) && isPercent(strings.ToLower(p[1])) && isPercent(strings.ToLower(p[2]))
}

func validHWB(p []string, slashIdx int) bool {
	if slashIdx != -1 {
		if slashIdx != 3 || len(p) != 4 {
			return false
		}
		return isNumAngle(p[0]) && isPctNum(p[1]) && isPctNum(p[2]) && isAlpha(p[3])
	}
	return len(p) == 3 && isNumAngle(p[0]) && isPctNum(p[1]) && isPctNum(p[2])
}

func validLab(p []string, slashIdx int) bool {
	if slashIdx != -1 {
		if slashIdx != 3 || len(p) != 4 {
			return false
		}
		return isNumPctNone(p[0]) && isNumPctNone(p[1]) && isNumPctNone(p[2]) && isAlpha(p[3])
	}
	return len(p) == 3 && isNumPctNone(p[0]) && isNumPctNone(p[1]) && isNumPctNone(p[2])
}

func validLCH(p []string, slashIdx int) bool {
	if slashIdx != -1 {
		if slashIdx != 3 || len(p) != 4 {
			return false
		}
		return isNumPctNone(p[0]) && isNumPctNone(p[1]) && isNumAngle(p[2]) && isAlpha(p[3])
	}
	return len(p) == 3 && isNumPctNone(p[0]) && isNumPctNone(p[1]) && isNumAngle(p[2])
}

func validColorFunction(p []string, slashIdx int) bool {
	n := len(p)
	if slashIdx != -1 {
		if slashIdx != 4 || n != 5 {
			return false
		}
		if !isAlpha(p[4]) {
			return false
		}
		n = 4
	}
	if n != 4 {
		return false
	}
	switch strings.ToLower(p[0]) {
	case "srgb", "srgb-linear", "display-p3", "display-p3-linear", "a98-rgb", "prophoto-rgb", "rec2020", "xyz", "xyz-d50", "xyz-d65":
	default:
		return false
	}
	for i := 1; i <= 3; i++ {
		if !isNumPctNone(p[i]) {
			return false
		}
	}
	return true
}

func isAlpha(s string) bool {
	return isNumPctNone(s) && !isAngleToken(s)
}

func isNumPctNone(s string) bool {
	s = strings.TrimSpace(strings.ToLower(s))
	return isNumber(s) || isPercent(s) || s == "none" || isComplexToken(s)
}

func isNumPct(s string) bool {
	s = strings.TrimSpace(strings.ToLower(s))
	return isNumber(s) || isPercent(s) || isComplexToken(s)
}

func isPctNum(s string) bool {
	return isNumPct(s)
}

func isNumAngle(s string) bool {
	s = strings.TrimSpace(strings.ToLower(s))
	return isNumber(s) || isAngleToken(s) || isComplexToken(s)
}

func asciiLower(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= 'A' && r <= 'Z' {
			r += 'a' - 'A'
		}
		b.WriteRune(r)
	}
	return b.String()
}

func isPctNumNone(s string) bool {
	return isNumPctNone(s)
}

func isNumAngleNone(s string) bool {
	s = strings.TrimSpace(strings.ToLower(s))
	return isNumber(s) || isAngleToken(s) || s == "none" || isComplexToken(s)
}

func isNumber(s string) bool {
	_, err := strconv.ParseFloat(s, 64)
	return err == nil
}

func isPercent(s string) bool {
	return strings.HasSuffix(s, "%") && isNumber(strings.TrimSuffix(s, "%"))
}

func isAngleToken(s string) bool {
	for _, u := range []string{"deg", "grad", "rad", "turn"} {
		if strings.HasSuffix(s, u) {
			return isNumber(strings.TrimSuffix(s, u))
		}
	}
	return false
}

func isComplexToken(s string) bool {
	return strings.HasPrefix(s, "calc(") || strings.HasPrefix(s, "clamp(") || strings.HasPrefix(s, "min(") || strings.HasPrefix(s, "max(") || strings.HasPrefix(s, "sin(") || strings.HasPrefix(s, "cos(") || strings.HasPrefix(s, "tan(") || strings.HasPrefix(s, "asin(") || strings.HasPrefix(s, "acos(") || strings.HasPrefix(s, "atan(")
}

func ValidOpacity(v string) bool {
	s := strings.TrimSpace(strings.ToLower(v))
	if s == "" {
		return false
	}
	if strings.Contains(s, "var(") || strings.Contains(s, "env(") || strings.Contains(s, "progress(") || isComplexToken(s) {
		return true
	}
	switch s {
	case "inherit", "initial", "unset", "revert", "revert-layer":
		return true
	}
	return isNumber(s) || isPercent(s)
}

// SupportedRelativeColor reports relative-color forms implemented by this runtime.
func SupportedRelativeColor(v string) bool {
	low := strings.ToLower(strings.TrimSpace(v))
	if strings.HasPrefix(low, "rgb(from currentcolor ") && strings.HasSuffix(low, " r g b)") {
		return true
	}
	if strings.HasPrefix(low, "oklch(from oklch(") && strings.HasSuffix(low, ")") {
		inner := strings.TrimSpace(v[len("oklch(from ") : len(v)-1])
		fields := splitSpaceTopLevel(inner)
		if len(fields) != 4 {
			return false
		}
		valid := func(tok string, ident string) bool {
			t := strings.ToLower(strings.TrimSpace(tok))
			if t == ident || t == "none" {
				return true
			}
			if strings.Contains(t, "deg") || strings.Contains(t, "%") {
				return false
			}
			if strings.HasPrefix(t, "calc(") && strings.HasSuffix(t, ")") {
				return true
			}
			_, err := strconv.ParseFloat(t, 64)
			return err == nil
		}
		return valid(fields[1], "l") && valid(fields[2], "c") && valid(fields[3], "h")
	}
	return false
}
