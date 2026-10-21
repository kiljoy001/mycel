package style

import "math"

// evaluateModRem mirrors Chromium's fmod-based mod()/rem() implementation,
// including signed-zero and infinite-operand semantics.
func evaluateModRem(isMod bool, a, b float64) float64 {
	if math.IsNaN(a) || math.IsNaN(b) || b == 0 || (math.IsInf(a, 0) && math.IsInf(b, 0)) {
		return math.NaN()
	}
	if math.IsInf(a, 0) {
		return math.NaN()
	}
	if isMod && math.IsInf(b, 0) && math.Signbit(a) != math.Signbit(b) {
		return math.NaN()
	}
	result := math.Mod(a, b)
	if !isMod {
		return result
	}
	if result == 0 {
		return math.Copysign(0, b)
	}
	if math.Signbit(result) != math.Signbit(b) {
		return result + b
	}
	return result
}

// tanDegrees mirrors Blink's exact table for multiples of 45 degrees.
func tanDegrees(degrees float64) float64 {
	if degrees > -90000000.0 && degrees < 90000000.0 {
		n45 := degrees / 45.0
		octant := int(n45)
		if float64(octant) == n45 {
			table := [8]float64{
				0, 1, math.Inf(1), -1,
				0, 1, math.Inf(-1), -1,
			}
			return table[octant&7]
		}
	}
	return math.Tan(degrees * math.Pi / 180)
}

// evaluateSign mirrors Blink's sign(): NaN and signed zero are preserved.
func evaluateSign(v float64) float64 {
	if v == 0 || math.IsNaN(v) {
		return v
	}
	if v > 0 {
		return 1
	}
	return -1
}
