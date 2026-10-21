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
