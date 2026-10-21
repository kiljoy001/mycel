package style

import (
	"strconv"
	"strings"
)

func CanonicalAspectRatio(value string) (string, bool) {
	value = strings.ReplaceAll(value, "/", " / ")
	parts, ok := splitTopLevel(strings.TrimSpace(value))
	if !ok || len(parts) == 0 {
		return "", false
	}
	auto := false
	if len(parts) > 0 && strings.EqualFold(parts[0], "auto") {
		auto = true
		parts = parts[1:]
	}
	if len(parts) > 0 && strings.EqualFold(parts[len(parts)-1], "auto") {
		auto = true
		parts = parts[:len(parts)-1]
	}
	if len(parts) == 0 {
		if auto {
			return "auto", true
		}
		return "", false
	}
	num := func(s string) (float64, bool) {
		f, err := strconv.ParseFloat(s, 64)
		return f, err == nil && f >= 0
	}
	w, ok := num(parts[0])
	if !ok {
		return "", false
	}
	h := 1.0
	if len(parts) >= 2 {
		if strings.ToLower(parts[1]) == "/" {
			parts = append(parts[:1], parts[2:]...)
		}
	}
	if len(parts) >= 2 {
		h, ok = num(parts[1])
		if !ok {
			return "", false
		}
		parts = parts[2:]
	} else {
		parts = parts[1:]
	}
	if len(parts) > 0 {
		return "", false
	}
	s := formatNum(w) + " / " + formatNum(h)
	if auto {
		s = "auto " + s
	}
	return s, true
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

func CanonicalContainIntrinsicSize(value string) (string, bool) {
	parts, ok := splitTopLevel(strings.TrimSpace(value))
	if !ok || len(parts) == 0 {
		return "", false
	}
	for _, p := range parts {
		lp := strings.ToLower(p)
		if lp == "none" || lp == "auto" || isInsetComponent(lp) {
			continue
		}
		return "", false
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
	if strings.HasPrefix(v, "calc-size(") {
		if !strings.HasSuffix(v, ")") {
			return "", false
		}
		return v, true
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
