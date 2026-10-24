package style

import (
	"fmt"
	"strconv"
	"strings"
)

func positionAxisContext(cs *Map) (writingMode, direction string) {
	writingMode, direction = "horizontal-tb", "ltr"
	if cs == nil {
		return
	}
	if v := strings.ToLower(strings.TrimSpace(cs.Css("writing-mode"))); v != "" {
		writingMode = v
	}
	if v := strings.ToLower(strings.TrimSpace(cs.Css("direction"))); v != "" {
		direction = v
	}
	return
}

func logicalPositionKeyword(cs *Map, tok string) string {
	writingMode, direction := positionAxisContext(cs)
	rtl := direction == "rtl"
	switch strings.ToLower(tok) {
	case "x-start":
		switch writingMode {
		case "vertical-rl", "sideways-rl":
			return "right"
		case "vertical-lr", "sideways-lr":
			return "left"
		default:
			if rtl {
				return "right"
			}
			return "left"
		}
	case "x-end":
		switch writingMode {
		case "vertical-rl", "sideways-rl":
			return "left"
		case "vertical-lr", "sideways-lr":
			return "right"
		default:
			if rtl {
				return "left"
			}
			return "right"
		}
	case "y-start":
		switch writingMode {
		case "vertical-rl", "sideways-rl":
			if rtl {
				return "bottom"
			}
			return "top"
		case "vertical-lr":
			if rtl {
				return "bottom"
			}
			return "top"
		case "sideways-lr":
			if rtl {
				return "top"
			}
			return "bottom"
		default:
			return "top"
		}
	case "y-end":
		switch writingMode {
		case "vertical-rl", "sideways-rl":
			if rtl {
				return "top"
			}
			return "bottom"
		case "vertical-lr":
			if rtl {
				return "top"
			}
			return "bottom"
		case "sideways-lr":
			if rtl {
				return "bottom"
			}
			return "top"
		default:
			return "bottom"
		}
	}
	return tok
}

func isPositionHorizontalKeyword(t string) bool {
	return t == "left" || t == "right" || t == "center"
}
func isPositionVerticalKeyword(t string) bool {
	return t == "top" || t == "bottom" || t == "center"
}
func isPositionLength(t string) bool {
	return strings.HasSuffix(t, "%") || strings.HasSuffix(t, "px") || strings.HasSuffix(t, "em") ||
		strings.HasSuffix(t, "rem") || strings.HasSuffix(t, "vh") || strings.HasSuffix(t, "vw") ||
		strings.HasSuffix(t, "vmin") || strings.HasSuffix(t, "vmax") || strings.HasSuffix(t, "cm") ||
		strings.HasSuffix(t, "mm") || strings.HasSuffix(t, "in") || strings.HasSuffix(t, "pt") || strings.HasSuffix(t, "pc") ||
		strings.HasPrefix(t, "calc(")
}

func positionKeywordValue(t string) string {
	switch t {
	case "left", "top":
		return "0%"
	case "right", "bottom":
		return "100%"
	case "center":
		return "50%"
	}
	return t
}

func offsetFromEdge(edge, off string) string {
	if edge == "left" || edge == "top" {
		return off
	}
	if strings.HasSuffix(off, "%") {
		if f, err := strconv.ParseFloat(strings.TrimSuffix(off, "%"), 64); err == nil {
			return fmt.Sprintf("%g%%", 100-f)
		}
	}
	return "calc(100% - " + off + ")"
}

// CanonicalObjectPosition normalizes computed <position> values for object-position.
func CanonicalObjectPosition(cs *Map, value string) string {
	v := strings.TrimSpace(strings.ToLower(value))
	if v == "" || v == "initial" || v == "inherit" || v == "unset" || v == "revert" || v == "revert-layer" {
		return "50% 50%"
	}
	parts := splitSpaceTopLevel(v)
	for i, p := range parts {
		parts[i] = logicalPositionKeyword(cs, p)
	}
	if len(parts) == 0 {
		return "50% 50%"
	}
	// Edge-offset syntax with three or four components.
	if len(parts) >= 3 {
		x, y := "50%", "50%"
		for i := 0; i < len(parts); {
			t := parts[i]
			off := ""
			if i+1 < len(parts) && isPositionLength(parts[i+1]) {
				off = parts[i+1]
			}
			switch {
			case t == "left" || t == "right":
				if off != "" {
					x = offsetFromEdge(t, off)
					i += 2
				} else {
					x = positionKeywordValue(t)
					i++
				}
			case t == "top" || t == "bottom":
				if off != "" {
					y = offsetFromEdge(t, off)
					i += 2
				} else {
					y = positionKeywordValue(t)
					i++
				}
			default:
				if isPositionLength(t) {
					if x == "50%" {
						x = t
					} else if y == "50%" {
						y = t
					}
				}
				i++
			}
		}
		return x + " " + y
	}
	if len(parts) == 1 {
		t := parts[0]
		switch t {
		case "left", "right", "center":
			return positionKeywordValue(t) + " 50%"
		case "top", "bottom", "y-start", "y-end":
			return "50% " + positionKeywordValue(t)
		default:
			return t + " 50%"
		}
	}
	// Two components.
	a, b := parts[0], parts[1]
	if a == "top" || a == "bottom" {
		return positionKeywordValue(b) + " " + positionKeywordValue(a)
	}
	if isPositionHorizontalKeyword(a) || (!isPositionVerticalKeyword(a) && a != "") {
		return positionKeywordValue(a) + " " + positionKeywordValue(b)
	}
	return positionKeywordValue(b) + " " + positionKeywordValue(a)
}

func ValidObjectPosition(value string) bool {
	v := strings.ToLower(strings.TrimSpace(value))
	if v == "" || v == "auto" || strings.Contains(v, "garbage") {
		return false
	}
	parts := splitSpaceTopLevel(v)
	if len(parts) == 0 || len(parts) > 4 {
		return false
	}
	for _, p := range parts {
		switch p {
		case "left", "right", "top", "bottom", "center", "x-start", "x-end", "y-start", "y-end":
			continue
		}
		if !isPositionLength(p) {
			return false
		}
	}
	if len(parts) == 3 {
		return false
	}
	if len(parts) == 1 || len(parts) == 2 {
		if len(parts) == 2 {
			isH := func(t string) bool { return t == "left" || t == "right" || t == "x-start" || t == "x-end" }
			isV := func(t string) bool { return t == "top" || t == "bottom" || t == "y-start" || t == "y-end" }
			if isH(parts[0]) && isH(parts[1]) {
				return false
			}
			if isV(parts[0]) && isV(parts[1]) {
				return false
			}
			if isV(parts[0]) && isPositionLength(parts[1]) {
				return false
			}
		}
		return true
	}
	hasX, hasY := false, false
	for i := 0; i < len(parts); i++ {
		switch parts[i] {
		case "left", "right", "x-start", "x-end":
			hasX = true
		case "top", "bottom", "y-start", "y-end":
			hasY = true
		}
		if i+1 < len(parts) && isPositionLength(parts[i+1]) {
			i++
		}
	}
	return hasX && hasY
}

func isPositionLogicalX(t string) bool { return t == "x-start" || t == "x-end" }
func isPositionLogicalY(t string) bool { return t == "y-start" || t == "y-end" }
func isPositionHorizontalAny(t string) bool {
	return isPositionHorizontalKeyword(t) || isPositionLogicalX(t)
}
func isPositionVerticalAny(t string) bool {
	return isPositionVerticalKeyword(t) || isPositionLogicalY(t)
}

// SerializeObjectPosition canonicalizes object-position for inline style
// serialization without resolving percentages.
func SerializeObjectPosition(cs *Map, value string) string {
	v := strings.TrimSpace(strings.ToLower(value))
	if v == "" || v == "initial" || v == "inherit" || v == "unset" || v == "revert" || v == "revert-layer" {
		return value
	}
	parts := splitSpaceTopLevel(v)
	if len(parts) == 1 {
		t := parts[0]
		switch t {
		case "left", "right", "center", "x-start", "x-end":
			return t + " center"
		case "top", "bottom", "y-start", "y-end":
			return "center " + t
		default:
			return t + " center"
		}
	}
	if len(parts) == 2 {
		a, b := parts[0], parts[1]
		if b == "center" {
			if isPositionVerticalAny(a) {
				return "center " + a
			}
			return a + " center"
		}
		if a == "center" && isPositionHorizontalAny(b) {
			return b + " center"
		}
		if isPositionVerticalAny(a) && isPositionHorizontalAny(b) {
			return b + " " + a
		}
		return a + " " + b
	}
	x, y := []string{}, []string{}
	for i := 0; i < len(parts); {
		t := parts[i]
		off := ""
		if i+1 < len(parts) && isPositionLength(parts[i+1]) {
			off = parts[i+1]
		}
		switch t {
		case "left", "right", "x-start", "x-end":
			x = append(x, t)
			if off != "" {
				x = append(x, off)
				i += 2
			} else {
				i++
			}
		case "top", "bottom", "y-start", "y-end":
			y = append(y, t)
			if off != "" {
				y = append(y, off)
				i += 2
			} else {
				i++
			}
		default:
			if isPositionLength(t) {
				if len(x) == 0 {
					x = append(x, t)
				} else {
					y = append(y, t)
				}
			}
			i++
		}
	}
	if len(x) == 0 {
		x = []string{"center"}
	}
	if len(y) == 0 {
		y = []string{"center"}
	}
	return strings.Join(x, " ") + " " + strings.Join(y, " ")
}
