package style

import "strings"

func IsInsetProperty(prop string) bool {
	switch prop {
	case "top", "right", "bottom", "left", "inset", "inset-block", "inset-block-start", "inset-block-end",
		"inset-inline", "inset-inline-start", "inset-inline-end":
		return true
	}
	return false
}

func IsInsetShorthand(prop string) bool {
	switch prop {
	case "inset", "inset-block", "inset-inline":
		return true
	}
	return false
}

// CanonicalInset validates and canonicalizes top/right/bottom/left/inset values.
func CanonicalInset(value string, shorthand bool) (string, bool) {
	if strings.Contains(strings.ToLower(value), "inherit(") {
		if !ValidInheritFunction(value) {
			return "", false
		}
		return strings.TrimSpace(value), true
	}
	if strings.Contains(strings.ToLower(value), "sibling-index(") || strings.Contains(strings.ToLower(value), "sibling-count(") {
		return strings.TrimSpace(value), true
	}
	if strings.Contains(strings.ToLower(value), "random(") {
		return strings.TrimSpace(value), true
	}
	parts, ok := splitTopLevel(value)
	if !ok || len(parts) == 0 {
		return "", false
	}
	max := 1
	if shorthand {
		max = 4
	}
	if len(parts) > max {
		return "", false
	}
	for i, p := range parts {
		low := strings.ToLower(strings.TrimSpace(p))
		if len(parts) > 1 && (low == "inherit" || low == "initial" || low == "unset" || low == "revert" || low == "revert-layer") {
			return "", false
		}
		if !isInsetComponent(p) {
			return "", false
		}
		if strings.TrimSpace(p) == "0" {
			parts[i] = "0px"
		}
	}
	if shorthand {
		// Serialize shorthands without redundant trailing components.
		if len(parts) == 4 && parts[3] == parts[1] {
			parts = parts[:3]
		}
		if len(parts) == 3 && parts[2] == parts[0] {
			parts = parts[:2]
		}
		if len(parts) == 2 && parts[1] == parts[0] {
			parts = parts[:1]
		}
	}
	return strings.Join(parts, " "), true
}

func splitTopLevel(s string) ([]string, bool) {
	var parts []string
	depth := 0
	start := -1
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
				return nil, false
			}
		case ' ', '\t', '\n':
			if depth == 0 {
				if start >= 0 {
					parts = append(parts, strings.TrimSpace(s[start:i]))
					start = -1
				}
			}
		default:
			if start < 0 {
				start = i
			}
		}
	}
	if depth != 0 {
		return nil, false
	}
	if start >= 0 {
		parts = append(parts, strings.TrimSpace(s[start:]))
	}
	return parts, true
}

func isInsetComponent(s string) bool {
	s = strings.TrimSpace(strings.ToLower(s))
	if s == "auto" || s == "inherit" || s == "initial" || s == "unset" || s == "revert" {
		return true
	}
	if strings.HasPrefix(s, "calc(") || strings.HasPrefix(s, "min(") || strings.HasPrefix(s, "max(") || strings.HasPrefix(s, "clamp(") {
		if !strings.HasSuffix(s, ")") {
			return false
		}
		for _, angle := range []string{"deg", "grad", "rad", "turn"} {
			if strings.Contains(s, angle) {
				return false
			}
		}
		return true
	}
	if strings.HasPrefix(s, "anchor(") {
		return strings.HasSuffix(s, ")")
	}
	if strings.HasPrefix(s, "var(") || strings.HasPrefix(s, "env(") {
		return true
	}
	for _, suffix := range []string{"cqmin", "cqmax", "cqw", "cqh", "cqi", "cqb", "rem", "rlh", "vmin", "vmax", "lh", "ch", "ex", "em", "vw", "vh", "px", "cm", "mm", "in", "pt", "pc", "%"} {
		if strings.HasSuffix(s, suffix) {
			return isNumber(strings.TrimSuffix(s, suffix))
		}
	}
	return s == "0"
}
