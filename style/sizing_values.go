package style

import (
	"strconv"
	"strings"
)

func CanonicalAspectRatio(value string) (string, bool) {
	v := strings.ToLower(strings.TrimSpace(value))
	switch v {
	case "inherit", "initial", "unset", "revert", "revert-layer":
		return v, true
	}
	v = strings.ReplaceAll(v, "/", " / ")
	fields := strings.Fields(v)
	auto := false
	if len(fields) > 0 && fields[0] == "auto" {
		auto = true
		fields = fields[1:]
	}
	if len(fields) > 0 && fields[len(fields)-1] == "auto" {
		if auto {
			return "", false
		}
		auto = true
		fields = fields[:len(fields)-1]
	}
	if len(fields) == 0 {
		if auto {
			return "auto", true
		}
		return "", false
	}
	num := func(s string) (float64, bool) {
		f, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
		return f, err == nil && f >= 0
	}
	var w, h float64
	var ok bool
	if len(fields) == 1 {
		if strings.Contains(fields[0], "/") {
			parts := strings.Split(fields[0], "/")
			if len(parts) != 2 {
				return "", false
			}
			w, ok = num(parts[0])
			if !ok {
				return "", false
			}
			h, ok = num(parts[1])
			if !ok {
				return "", false
			}
		} else {
			w, ok = num(fields[0])
			if !ok {
				return "", false
			}
			h = 1
		}
	} else if len(fields) == 3 && fields[1] == "/" {
		w, ok = num(fields[0])
		if !ok {
			return "", false
		}
		h, ok = num(fields[2])
		if !ok {
			return "", false
		}
	} else {
		return "", false
	}
	res := formatNum(w) + " / " + formatNum(h)
	if auto {
		res = "auto " + res
	}
	return res, true
}

func IsAspectRatioProperty(prop string) bool { return prop == "aspect-ratio" }

func IsContainIntrinsicSizeProperty(prop string) bool {
	switch prop {
	case "contain-intrinsic-size", "contain-intrinsic-width", "contain-intrinsic-height",
		"contain-intrinsic-inline-size", "contain-intrinsic-block-size":
		return true
	}
	return false
}

func CanonicalContainIntrinsicSize(prop, value string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "inherit", "initial", "unset", "revert", "revert-layer":
		return strings.ToLower(strings.TrimSpace(value)), true
	}
	parts, ok := splitTopLevel(strings.TrimSpace(value))
	if !ok || len(parts) == 0 {
		return "", false
	}
	longhand := prop != "contain-intrinsic-size"
	lengthOK := func(s string) bool {
		lp := strings.ToLower(strings.TrimSpace(s))
		return !strings.Contains(lp, "%") && isNonNegativeLengthPercentage(lp)
	}
	if longhand {
		if len(parts) == 1 {
			lp := strings.ToLower(parts[0])
			if lp == "auto" {
				return "", false
			}
			if lp != "none" && !lengthOK(parts[0]) {
				return "", false
			}
		} else if len(parts) == 2 {
			first := strings.ToLower(parts[0])
			if first != "auto" && first != "from-element" {
				return "", false
			}
			lp := strings.ToLower(parts[1])
			if lp != "none" && !lengthOK(parts[1]) {
				return "", false
			}
		} else {
			return "", false
		}
	} else {
		components := 0
		for i := 0; i < len(parts); {
			lp := strings.ToLower(parts[i])
			if lp == "none" || lengthOK(parts[i]) {
				i++
				components++
				continue
			}
			if lp == "auto" || lp == "from-element" {
				if i+1 >= len(parts) {
					return "", false
				}
				next := strings.ToLower(parts[i+1])
				if next != "none" && !lengthOK(parts[i+1]) {
					return "", false
				}
				i += 2
				components++
				continue
			}
			return "", false
		}
		if components < 1 || components > 2 {
			return "", false
		}
	}
	// Collapse equal halves in the shorthand form.
	if len(parts)%2 == 0 && len(parts) > 1 {
		half := len(parts) / 2
		same := true
		for i := 0; i < half; i++ {
			if parts[i] != parts[i+half] {
				same = false
				break
			}
		}
		if same {
			parts = parts[:half]
		}
	}
	return strings.Join(parts, " "), true
}

func formatNum(f float64) string {
	return strconv.FormatFloat(f, 'g', -1, 64)
}

func IsSizingProperty(prop string) bool {
	switch prop {
	case "width", "height", "min-width", "min-height", "max-width", "max-height",
		"inline-size", "block-size", "min-inline-size", "min-block-size", "max-inline-size", "max-block-size":
		return true
	}
	return false
}

func CanonicalSizing(prop, value string) (string, bool) {
	v := strings.TrimSpace(strings.ToLower(value))
	v = strings.ReplaceAll(v, "nan", "NaN")
	if v == "" {
		return "", false
	}
	maxProp := strings.HasPrefix(prop, "max-")
	switch v {
	case "auto":
		return v, !maxProp
	case "none":
		return v, maxProp
	case "min-content", "max-content", "fit-content", "stretch":
		return v, true
	case "inherit", "initial", "unset", "revert":
		return v, true
	}
	if strings.HasPrefix(v, "fit-content(") && strings.HasSuffix(v, ")") {
		inner := strings.TrimSpace(v[len("fit-content(") : len(v)-1])
		if isNonNegativeLengthPercentage(inner) {
			return "fit-content(" + inner + ")", true
		}
		return "", false
	}
	if strings.Contains(v, "sibling-index(") || strings.Contains(v, "sibling-count(") {
		return v, true
	}
	if strings.Contains(v, "random(") {
		return v, true
	}
	if strings.Contains(v, "calc-size(") && !strings.HasPrefix(v, "calc-size(") {
		return "", false
	}
	if strings.HasPrefix(v, "calc(") && (strings.Contains(v, "size") || strings.Contains(v, "calc-size(")) {
		return "", false
	}
	if strings.HasPrefix(v, "calc-size(") {
		if !strings.HasSuffix(v, ")") {
			return "", false
		}
		inner := strings.TrimSpace(value[len("calc-size(") : len(value)-1])
		parts := splitCalcSizeArgs(inner)
		if len(parts) != 2 {
			return "", false
		}
		basis := strings.ToLower(strings.TrimSpace(parts[0]))
		expr := strings.TrimSpace(parts[1])
		lowExpr := strings.ToLower(expr)
		if strings.Contains(lowExpr, "calc-size(") {
			return "", false
		}
		if basis == "none" || basis == "content" {
			return "", false
		}
		if basis == "0" || basis == "-0" || basis == "+0" || expr == "0" || expr == "-0" || expr == "+0" {
			return "", false
		}
		if strings.HasPrefix(basis, "calc-size(") && strings.HasSuffix(parts[0], ")") {
			innerBasis := strings.TrimSpace(parts[0][len("calc-size(") : len(parts[0])-1])
			ip := splitCalcSizeArgs(innerBasis)
			if len(ip) == 2 {
				innerBasis := strings.ToLower(strings.TrimSpace(ip[0]))
				if !isIntrinsicSizeKeyword(innerBasis) && innerBasis != "any" && !strings.HasSuffix(innerBasis, "%") {
					if f, unit, err := ParseLength(nil, ip[0]); err == nil && unit != "%" {
						parts[0] = "calc-size(" + strconv.FormatFloat(f, 'g', -1, 64) + "px, " + ip[1] + ")"
					}
				}
			}
		}
		if strings.HasPrefix(prop, "max-") && basis == "auto" {
			return "", false
		}
		if basis == "any" && (lowExpr == "size" || strings.Contains(lowExpr, "min-content") ||
			strings.Contains(lowExpr, "max-content") || strings.Contains(lowExpr, "fit-content") ||
			strings.Contains(lowExpr, "stretch") || strings.Contains(lowExpr, "auto")) {
			return "", false
		}
		expr = canonicalCalcSizeExpr(expr)
		return "calc-size(" + parts[0] + ", " + expr + ")", true
	}
	if strings.HasPrefix(v, "calc(") || strings.HasPrefix(v, "min(") || strings.HasPrefix(v, "max(") || strings.HasPrefix(v, "clamp(") {
		if !strings.HasSuffix(v, ")") {
			return "", false
		}
		for _, angle := range []string{"deg", "grad", "rad", "turn"} {
			if strings.Contains(v, angle) {
				return "", false
			}
		}
		return v, true
	}
	if isNonNegativeLengthPercentage(v) {
		if v == "0" {
			return "0px", true
		}
		return v, true
	}
	return "", false
}

func isNonNegativeLengthPercentage(s string) bool {
	s = strings.TrimSpace(strings.ToLower(s))
	if s == "0" {
		return true
	}
	if strings.HasPrefix(s, "calc(") || strings.HasPrefix(s, "min(") || strings.HasPrefix(s, "max(") || strings.HasPrefix(s, "clamp(") {
		return strings.HasSuffix(s, ")")
	}
	for _, suffix := range []string{"cqmin", "cqmax", "cqw", "cqh", "cqi", "cqb", "svw", "svh", "svi", "svb", "svmin", "svmax", "lvw", "lvh", "lvi", "lvb", "lvmin", "lvmax", "dvw", "dvh", "dvi", "dvb", "dvmin", "dvmax", "vi", "vb", "rem", "rlh", "vmin", "vmax", "lh", "ch", "ex", "em", "vw", "vh", "px", "cm", "mm", "in", "pt", "pc", "%"} {
		if strings.HasSuffix(s, suffix) {
			raw := strings.TrimSuffix(s, suffix)
			if strings.HasPrefix(raw, "-") {
				return false
			}
			_, err := strconv.ParseFloat(raw, 64)
			return err == nil
		}
	}
	return false
}

// ExpandContainIntrinsicSize expands the shorthand into width and height
// longhand values.
func ExpandContainIntrinsicSize(value string) (width, height string, ok bool) {
	parts, ok := splitTopLevel(strings.TrimSpace(value))
	if !ok || len(parts) == 0 {
		return "", "", false
	}
	lengthOK := func(s string) bool {
		lp := strings.ToLower(strings.TrimSpace(s))
		return !strings.Contains(lp, "%") && isNonNegativeLengthPercentage(lp)
	}
	components := make([]string, 0, 2)
	for i := 0; i < len(parts); {
		lp := strings.ToLower(parts[i])
		if lp == "none" || lengthOK(parts[i]) {
			components = append(components, lp)
			i++
			continue
		}
		if lp == "auto" || lp == "from-element" {
			if i+1 >= len(parts) {
				return "", "", false
			}
			next := strings.ToLower(parts[i+1])
			if next != "none" && !lengthOK(parts[i+1]) {
				return "", "", false
			}
			components = append(components, lp+" "+next)
			i += 2
			continue
		}
		return "", "", false
	}
	if len(components) == 1 {
		components = append(components, components[0])
	}
	if len(components) != 2 {
		return "", "", false
	}
	return components[0], components[1], true
}

func resolveContainIntrinsicComponent(cs *Map, s string) string {
	s = strings.TrimSpace(s)
	low := strings.ToLower(s)
	if low == "" || low == "none" {
		return low
	}
	if strings.HasPrefix(low, "auto ") {
		return "auto " + resolveContainIntrinsicComponent(cs, s[len("auto "):])
	}
	if f, unit, err := ParseLength(cs, s); err == nil && unit != "%" {
		return strconv.FormatFloat(f, 'g', 6, 64) + "px"
	}
	return s
}

// CanonicalizeContainIntrinsicComputed resolves relative units and collapses
// equivalent shorthand components for computed style serialization.
func CanonicalizeContainIntrinsicComputed(cs *Map, prop, value string) string {
	v := strings.TrimSpace(value)
	if v == "" {
		return v
	}
	if prop == "contain-intrinsic-size" {
		w, h, ok := ExpandContainIntrinsicSize(v)
		if !ok {
			return v
		}
		w = resolveContainIntrinsicComponent(cs, w)
		h = resolveContainIntrinsicComponent(cs, h)
		if w == h {
			return w
		}
		return w + " " + h
	}
	return resolveContainIntrinsicComponent(cs, v)
}

func canonicalCalcSizeExpr(expr string) string {
	e := strings.TrimSpace(expr)
	if strings.HasPrefix(e, "size * ") {
		rest := strings.TrimSpace(e[len("size * "):])
		if rest != "" && !strings.ContainsAny(rest, " \t\r\n+-*/()") {
			return rest + " * size"
		}
	}
	if i := strings.Index(e, "size / "); i >= 0 {
		rest := e[i+len("size / "):]
		end := len(rest)
		for j := 0; j < len(rest); j++ {
			if rest[j] == ' ' || rest[j] == ')' {
				end = j
				break
			}
		}
		if n, err := strconv.ParseFloat(strings.TrimSpace(rest[:end]), 64); err == nil && n != 0 {
			repl := strconv.FormatFloat(1/n, 'g', -1, 64) + " * size"
			if i > 0 {
				repl = "(" + repl + ")"
			}
			e = strings.TrimSpace(e[:i] + repl + rest[end:])
		}
	}
	if strings.HasSuffix(e, "%") {
		if i := strings.LastIndex(e, " + "); i > 0 {
			left := strings.TrimSpace(e[:i])
			right := strings.TrimSpace(e[i+3:])
			if strings.HasSuffix(left, "px") && strings.HasSuffix(right, "%") {
				e = right + " + " + left
			}
		}
	}
	return e
}
