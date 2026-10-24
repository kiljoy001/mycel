package style

import (
	"math"
	"strconv"
	"strings"
)

// ComputedTransform serializes a computed transform value. Browsers expose 2D
// transforms as a matrix, so rotate() values are converted here. Other
// transform functions are left untouched.
func ComputedTransform(cs *Map, value string) string {
	v := strings.TrimSpace(value)
	if v == "" {
		return v
	}
	low := strings.ToLower(v)
	if (strings.HasPrefix(low, "matrix(") || strings.HasPrefix(low, "matrix3d(")) && strings.HasSuffix(v, ")") {
		open := strings.IndexByte(v, '(')
		parts := strings.Split(v[open+1:len(v)-1], ",")
		for i := range parts {
			parts[i] = strings.TrimSpace(parts[i])
		}
		return v[:open+1] + strings.Join(parts, ", ") + ")"
	}
	if strings.HasPrefix(low, "translatex(") && strings.HasSuffix(v, ")") {
		inner := strings.TrimSpace(v[len("translatex(") : len(v)-1])
		if f, unit, err := ParseLength(cs, inner); err == nil && (unit == "px" || unit == "") {
			return "matrix(1, 0, 0, 1, " + strconv.FormatFloat(f, 'g', 10, 64) + ", 0)"
		}
	}
	if strings.HasPrefix(low, "translatey(") && strings.HasSuffix(v, ")") {
		inner := strings.TrimSpace(v[len("translatey(") : len(v)-1])
		if f, unit, err := ParseLength(cs, inner); err == nil && (unit == "px" || unit == "") {
			return "matrix(1, 0, 0, 1, 0, " + strconv.FormatFloat(f, 'g', 10, 64) + ")"
		}
	}
	if strings.HasPrefix(low, "scale(") && strings.HasSuffix(v, ")") {
		if res, ok := computedScale(cs, v[len("scale("):len(v)-1]); ok {
			return res
		}
		return v
	}
	if !strings.HasPrefix(low, "rotate(") || !strings.HasSuffix(v, ")") {
		return v
	}
	inner := strings.TrimSpace(v[len("rotate(") : len(v)-1])
	rad, ok := transformAngleRadians(cs, inner)
	if !ok {
		return v
	}
	if math.IsNaN(rad) || math.IsInf(rad, 0) {
		rad = 0
	}
	c, s := math.Cos(rad), math.Sin(rad)
	// Snap values that are within rounding noise of 0 to 0 for stable output.
	snap := func(f float64) float64 {
		if math.Abs(f) < 1e-12 {
			return 0
		}
		return f
	}
	return "matrix(" + strconv.FormatFloat(snap(c), 'g', 10, 64) + ", " +
		strconv.FormatFloat(snap(s), 'g', 10, 64) + ", " +
		strconv.FormatFloat(snap(-s), 'g', 10, 64) + ", " +
		strconv.FormatFloat(snap(c), 'g', 10, 64) + ", 0, 0)"
}

func computedScale(cs *Map, inner string) (string, bool) {
	args := splitTopLevelArgs(inner)
	if len(args) < 1 || len(args) > 2 {
		return "", false
	}
	s := &typedSimplifier{cs: cs, prop: "transform", computed: true}
	sx, ok := scaleNumber(s, args[0])
	if !ok {
		return "", false
	}
	sy := sx
	if len(args) == 2 {
		sy, ok = scaleNumber(s, args[1])
		if !ok {
			return "", false
		}
	}
	if math.IsNaN(sx) || math.IsInf(sx, 0) {
		sx = 0
	}
	if math.IsNaN(sy) || math.IsInf(sy, 0) {
		sy = 0
	}
	fmtNum := func(f float64) string {
		return strconv.FormatFloat(f, 'g', 10, 64)
	}
	return "matrix(" + fmtNum(sx) + ", 0, 0, " + fmtNum(sy) + ", 0, 0)", true
}

func scaleNumber(s *typedSimplifier, arg string) (float64, bool) {
	v, ok := s.evalExpr(arg)
	if !ok || !v.d.zero() {
		return 0, false
	}
	return v.v, true
}

func transformAngleRadians(cs *Map, s string) (float64, bool) {
	low := strings.ToLower(s)
	if strings.Contains(low, "infinity") || strings.Contains(low, "nan") {
		// Non-finite angles compute to 0deg.
		return 0, true
	}
	if strings.HasPrefix(low, "calc(") {
		if f, unit, err := calc(cs, s); err == nil {
			switch unit {
			case "rad":
				return f, true
			case "deg":
				return f * math.Pi / 180, true
			}
		}
		return 0, false
	}
	for _, u := range []string{"turn", "grad", "deg", "rad"} {
		if strings.HasSuffix(low, u) {
			f, err := strconv.ParseFloat(strings.TrimSpace(s[:len(s)-len(u)]), 64)
			if err != nil {
				return 0, false
			}
			switch u {
			case "turn":
				return f * 2 * math.Pi, true
			case "grad":
				return f * math.Pi / 200, true
			case "deg":
				return f * math.Pi / 180, true
			default:
				return f, true
			}
		}
	}
	return 0, false
}
