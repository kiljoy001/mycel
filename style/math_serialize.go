package style

import (
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

func formatMathNumber(v float64) string {
	if math.IsNaN(v) {
		return "NaN"
	}
	if math.IsInf(v, 1) {
		return "infinity"
	}
	if math.IsInf(v, -1) {
		return "-infinity"
	}
	return strconv.FormatFloat(v, 'g', 6, 64)
}

func evalMathNumber(expr string) (float64, bool) {
	e := strings.TrimSpace(strings.ToLower(expr))
	e = strings.ReplaceAll(e, "pi", strconv.FormatFloat(math.Pi, 'g', 17, 64))
	e = strings.ReplaceAll(e, "infinity", strconv.FormatFloat(math.Inf(1), 'g', 17, 64))
	e = strings.ReplaceAll(e, "nan", "NaN")
	if e == "nan" {
		return math.NaN(), true
	}
	if f, err := strconv.ParseFloat(e, 64); err == nil {
		return f, true
	}
	if v, err := evalExpr(e); err == nil {
		return v, true
	}
	return 0, false
}

var mathValueUnits = func() []string {
	units := []string{"deg", "grad", "rad", "turn", "ms", "s", "cm", "mm", "q", "in", "pt", "pc", "em", "rem", "ex", "ch", "cap", "ic", "lh", "rlh", "vw", "vh", "vmin", "vmax", "cqw", "cqh", "cqi", "cqb", "cqmin", "cqmax", "dppx", "dpi", "dpcm", "px", "x", "%"}
	// Match the longest suffix first so that vmin is not seen as in and rem
	// is not seen as em.
	sort.SliceStable(units, func(i, j int) bool { return len(units[i]) > len(units[j]) })
	return units
}()

func parseMathValue(arg string) (float64, string, bool) {
	orig := strings.TrimSpace(arg)
	a := strings.ToLower(orig)
	if a == "e" {
		return math.E, "", true
	}
	if a == "pi" {
		return math.Pi, "", true
	}
	for _, u := range mathValueUnits {
		if strings.HasSuffix(a, u) {
			f, ok := evalMathNumber(strings.TrimSpace(strings.TrimSuffix(a, u)))
			if !ok {
				return 0, "", false
			}
			switch u {
			case "dpi":
				return f, "dppx", true
			case "dpcm":
				return f * 2.54, "dppx", true
			case "x":
				return f, "dppx", true
			default:
				// Preserve the author spelling of the unit (for example Q).
				return f, orig[len(orig)-len(u):], true
			}
		}
	}
	hasLetter := false
	for _, r := range a {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') {
			hasLetter = true
			break
		}
	}
	if hasLetter && a != "nan" && a != "infinity" && a != "pi" && a != "e" {
		return 0, "", false
	}
	if f, ok := evalMathNumber(a); ok {
		return f, "", true
	}
	return 0, "", false
}

func formatMathValue(v float64, unit string) string {
	if unit != "" && (math.IsNaN(v) || math.IsInf(v, 0)) {
		return formatMathNumber(v) + " * 1" + unit
	}
	if unit == "deg" && math.Abs(v) < 1e15 {
		v = math.Round(v*1e6) / 1e6
	}
	if unit == "s" && math.Abs(v) < 1e15 {
		v = math.Round(v*1e9) / 1e9
	}
	if unit == "" {
		if math.Abs(v) < 1e15 {
			v = math.Round(v*1e12) / 1e12
		}
		return formatMathNumber(v)
	}
	return formatMathNumber(v) + unit
}

func isRelativeMathUnit(u string) bool {
	switch strings.ToLower(u) {
	case "em", "rem", "ex", "ch", "cap", "ic", "lh", "rlh", "vw", "vh", "vmin", "vmax", "vi", "vb", "svi", "svb", "lvi", "lvb", "dvi", "dvb", "cqw", "cqh", "cqi", "cqb", "cqmin", "cqmax", "%":
		return true
	}
	return false
}

func mathUnitsNeedContext(units []string) bool {
	if len(units) < 2 {
		return false
	}
	differ := false
	allTime, allRes := true, true
	for _, u := range units {
		if u != units[0] {
			differ = true
		}
		if u != "s" && u != "ms" {
			allTime = false
		}
		switch u {
		case "dppx", "dpi", "dpcm", "x":
		default:
			allRes = false
		}
	}
	if !differ {
		return false
	}
	// Time and resolution units have fixed conversions and need no layout
	// context, so they can be canonicalized immediately.
	return !(allTime || allRes)
}

func canonicalRotateAngle(s string) string {
	t := strings.TrimSpace(s)
	low := strings.ToLower(t)
	if (strings.HasPrefix(low, "min(") || strings.HasPrefix(low, "max(")) && strings.HasSuffix(t, ")") {
		name := low[:3]
		args := splitTopLevelArgs(t[4 : len(t)-1])
		if len(args) > 0 {
			vals := make([]float64, 0, len(args))
			allAngle := true
			for _, a := range args {
				f, u, ok := parseMathValue(a)
				if !ok {
					allAngle = false
					break
				}
				switch strings.ToLower(u) {
				case "deg":
				case "grad":
					f *= 0.9
				case "turn":
					f *= 360
				case "rad":
					f = f * 180 / math.Pi
				default:
					allAngle = false
				}
				vals = append(vals, f)
			}
			if allAngle && len(vals) > 0 {
				best := vals[0]
				for _, v := range vals[1:] {
					if name == "min" {
						best = math.Min(best, v)
					} else {
						best = math.Max(best, v)
					}
				}
				return "calc(" + formatMathValue(best, "deg") + ")"
			}
		}
	}
	if !strings.HasPrefix(low, "calc(") || !strings.HasSuffix(t, ")") {
		return s
	}
	inner := strings.TrimSpace(t[len("calc(") : len(t)-1])
	if !simpleMathValue(inner) {
		return s
	}
	unit := ""
	for _, u := range []string{"grad", "turn", "rad"} {
		if strings.HasSuffix(strings.ToLower(inner), u) {
			unit = u
			break
		}
	}
	if unit == "" {
		return s
	}
	numStr := strings.TrimSpace(inner[:len(inner)-len(unit)])
	f, err := strconv.ParseFloat(numStr, 64)
	if err != nil {
		return s
	}
	switch unit {
	case "grad":
		f *= 0.9
	case "turn":
		f *= 360
	case "rad":
		f = f * 180 / math.Pi
	}
	return "calc(" + formatMathValue(f, "deg") + ")"
}

func scalarOneTimesClamp(s string) (string, bool) {
	t := strings.TrimSpace(s)
	low := strings.ToLower(t)
	for _, prefix := range []string{"1 * ", "1*"} {
		if strings.HasPrefix(low, prefix) {
			rest := strings.TrimSpace(t[len(prefix):])
			if strings.HasPrefix(strings.ToLower(rest), "clamp(") && strings.Contains(strings.ToLower(rest), "nan") {
				return rest, true
			}
		}
	}
	return "", false
}

func canonicalNaNClamp(call string) string {
	t := strings.TrimSpace(call)
	if !strings.HasPrefix(strings.ToLower(t), "clamp(") || !strings.HasSuffix(t, ")") {
		return call
	}
	args := splitTopLevelArgs(t[len("clamp(") : len(t)-1])
	for i, a := range args {
		low := strings.ToLower(strings.TrimSpace(a))
		if !strings.HasPrefix(low, "nan") {
			continue
		}
		star := strings.LastIndex(a, "*")
		if star < 0 {
			continue
		}
		u := strings.ToLower(strings.TrimSpace(a[star+1:]))
		for _, suffix := range mathValueUnits {
			if strings.HasSuffix(u, suffix) {
				unit := suffix
				if class, _, canon, ok := mathUnitInfo(unit); ok && class != "percentage" && unit != "em" && unit != "rem" {
					unit = canon
				}
				args[i] = "NaN * 1" + unit
				break
			}
		}
	}
	return "clamp(" + strings.Join(args, ", ") + ")"
}

func reorderCalcAdditive(s string) (string, bool) {
	if !strings.Contains(s, "%") {
		return "", false
	}
	var parts []string
	depth := 0
	start := 0
	for i := 1; i < len(s); i++ {
		switch s[i] {
		case '(':
			depth++
		case ')':
			depth--
		case '+', '-':
			if depth == 0 {
				if s[i] == '-' {
					return "", false
				}
				parts = append(parts, strings.TrimSpace(s[start:i]))
				start = i
			}
		}
	}
	parts = append(parts, strings.TrimSpace(s[start:]))
	if len(parts) < 2 {
		return "", false
	}
	var simple, funcs []string
	for _, part := range parts {
		p := strings.TrimSpace(part)
		if p == "" {
			return "", false
		}
		neg := strings.HasPrefix(p, "-")
		p = strings.TrimSpace(strings.TrimPrefix(p, "+"))
		if isSingleMathCall(p) {
			if neg {
				p = "- " + p
			}
			funcs = append(funcs, p)
			continue
		}
		if strings.ContainsAny(p, "()*/") {
			return "", false
		}
		if neg {
			p = "- " + p
		}
		simple = append(simple, p)
	}
	if len(funcs) == 0 || len(simple) == 0 {
		return "", false
	}
	reordered := strings.Join(append(simple, funcs...), " + ")
	if reordered == strings.TrimSpace(s) {
		return "", false
	}
	return reordered, true
}

func isSingleMathCall(s string) bool {
	t := strings.ToLower(strings.TrimSpace(s))
	for _, n := range []string{"calc", "min", "max", "clamp", "round", "mod", "rem", "abs", "sign", "sin", "cos", "tan", "asin", "acos", "atan", "atan2", "pow", "sqrt", "hypot", "log", "exp"} {
		if !strings.HasPrefix(t, n+"(") {
			continue
		}
		if matchParen(t, len(n)) == len(t)-1 {
			return true
		}
	}
	return false
}

func hasMathBinaryOperator(s string) bool {
	if strings.ContainsAny(s, "*/") {
		return true
	}
	return strings.Contains(s, " + ") || strings.Contains(s, " - ")
}

func mathStringHasRelativeUnit(s string) bool {
	low := strings.ToLower(s)
	for _, u := range []string{"%", "em", "rem", "ex", "ch", "cap", "ic", "lh", "rlh", "vw", "vh", "vmin", "vmax", "vi", "vb", "cq"} {
		if strings.Contains(low, u) {
			return true
		}
	}
	return false
}

func mathTermsAbsoluteOnly(terms map[string]float64) bool {
	for u := range terms {
		switch strings.ToLower(u) {
		case "", "px", "cm", "mm", "q", "in", "pt", "pc", "s", "ms", "deg", "rad", "grad", "turn", "dppx", "dpi", "dpcm", "x":
		default:
			return false
		}
	}
	return true
}

func mathLinearArg(a string) (float64, string, bool) {
	terms, ok := parseLinearTerms(a)
	if !ok {
		return 0, "", false
	}
	if len(terms) == 1 {
		for u, v := range terms {
			return v, u, true
		}
	}
	return 0, "", false
}

func isAbsoluteLengthUnit(u string) bool {
	switch strings.ToLower(u) {
	case "cm", "mm", "q", "in", "pt", "pc":
		return true
	}
	return false
}

func canonicalizeMinMaxUnit(vals []float64, unit string) ([]float64, string) {
	switch strings.ToLower(unit) {
	case "ms":
		for i := range vals {
			vals[i] *= 0.001
		}
		return vals, "s"
	case "dpi":
		for i := range vals {
			vals[i] /= 96
		}
		return vals, "dppx"
	case "dpcm":
		for i := range vals {
			vals[i] *= 2.54 / 96
		}
		return vals, "dppx"
	}
	if strings.EqualFold(unit, "q") {
		return vals, "Q"
	}
	if strings.EqualFold(unit, "px") {
		return vals, "px"
	}
	if isAbsoluteLengthUnit(unit) {
		if _, f, _, ok := mathUnitInfo(unit); ok && f != 1 {
			for i := range vals {
				vals[i] *= f
			}
		}
		return vals, "px"
	}
	return vals, unit
}

func mathUnitInfo(u string) (class string, factor float64, canonical string, ok bool) {
	switch strings.ToLower(u) {
	case "px":
		return "length", 1, "px", true
	case "cm":
		return "length", 96 / 2.54, "px", true
	case "mm":
		return "length", 96 / 25.4, "px", true
	case "q":
		return "length", 96 / 101.6, "px", true
	case "in":
		return "length", 96, "px", true
	case "pt":
		return "length", 96.0 / 72.0, "px", true
	case "pc":
		return "length", 16, "px", true
	case "em", "rem", "ic":
		return "length", 16, "px", true
	case "ex", "ch":
		return "length", 8, "px", true
	case "cap":
		return "length", 11.2, "px", true
	case "lh":
		return "length", 19.2, "px", true
	case "rlh":
		return "length", 19.2, "px", true
	case "vw", "vi", "svi", "lvi", "dvi":
		return "length", float64(WindowWidth) / 100, "px", true
	case "vh", "vb", "svb", "lvb", "dvb":
		return "length", float64(WindowHeight) / 100, "px", true
	case "vmin", "svmin", "lvmin", "dvmin":
		m := WindowWidth
		if WindowHeight < m {
			m = WindowHeight
		}
		return "length", float64(m) / 100, "px", true
	case "vmax", "svmax", "lvmax", "dvmax":
		m := WindowWidth
		if WindowHeight > m {
			m = WindowHeight
		}
		return "length", float64(m) / 100, "px", true
	case "cqw", "cqi", "cqmin", "cqmax", "cqh", "cqb":
		return "length", float64(WindowWidth) / 100, "px", true
	case "deg":
		return "angle", 1, "deg", true
	case "rad":
		return "angle", 180 / math.Pi, "deg", true
	case "grad":
		return "angle", 0.9, "deg", true
	case "turn":
		return "angle", 360, "deg", true
	case "s":
		return "time", 1, "s", true
	case "ms":
		return "time", 0.001, "s", true
	case "dppx", "x":
		return "resolution", 1, "dppx", true
	case "dpi":
		return "resolution", 1.0 / 96.0, "dppx", true
	case "dpcm":
		return "resolution", 2.54 / 96.0, "dppx", true
	case "%":
		return "percentage", 1, "%", true
	}
	return "", 0, "", false
}

// convertMathUnits converts compatible units to a common unit. Values that
// already share a unit are left untouched so author units such as Q survive.
func convertMathUnits(vals []float64, units []string) ([]float64, string, bool) {
	if len(units) == 0 {
		return vals, "", true
	}
	same := true
	for _, u := range units[1:] {
		if u != units[0] {
			same = false
			break
		}
	}
	if same {
		return vals, units[0], true
	}
	class, _, canon, ok := mathUnitInfo(units[0])
	if !ok || class == "percentage" {
		return nil, "", false
	}
	out := make([]float64, len(vals))
	for i, v := range vals {
		c, f, _, ok := mathUnitInfo(units[i])
		if !ok || c != class {
			return nil, "", false
		}
		out[i] = v * f
	}
	return out, canon, true
}

func evalMathFunction(name, inner string) (string, bool) {
	args := splitTopLevelArgs(inner)
	roundMode := ""
	if name == "round" && len(args) > 0 {
		switch strings.ToLower(strings.TrimSpace(args[0])) {
		case "nearest", "up", "down", "to-zero":
			roundMode = strings.ToLower(strings.TrimSpace(args[0]))
			args = args[1:]
		}
	}
	for _, a := range args {
		if reFuncCall.MatchString(strings.ToLower(a)) {
			// Nested math needs the computed-value context; leave the whole
			// expression intact for SimplifyComputedMath.
			return "", false
		}
	}
	noneIdx := make(map[int]bool)
	vals := make([]float64, 0, len(args))
	units := make([]string, 0, len(args))
	for idx, a := range args {
		if name == "clamp" && strings.EqualFold(strings.TrimSpace(a), "none") {
			noneIdx[idx] = true
			vals = append(vals, 0)
			units = append(units, "")
			continue
		}
		var v float64
		var u string
		var ok bool
		lowA := strings.ToLower(a)
		if (name == "sign" || name == "abs") && (strings.Contains(lowA, "nan") || strings.Contains(lowA, "infinity")) {
			v, u, ok = evalSpecialExpression(strings.TrimSpace(a))
		} else if hasMathBinaryOperator(a) {
			if name == "min" || name == "max" || name == "clamp" || name == "sin" || name == "cos" || name == "tan" {
				v, u, ok = mathLinearArg(a)
				if !ok {
					return "", false
				}
			} else {
				v, u, ok = parseMathValue(a)
			}
		} else {
			v, u, ok = parseMathValue(a)
		}
		if !ok {
			v, u, ok = evalSpecialExpression(strings.TrimSpace(a))
		}
		if !ok {
			return "", false
		}
		vals = append(vals, v)
		units = append(units, u)
	}
	if len(noneIdx) > 0 {
		unit := ""
		for i, u := range units {
			if !noneIdx[i] && u != "" {
				unit = u
				break
			}
		}
		for i := range noneIdx {
			units[i] = unit
			if i == 0 {
				vals[i] = math.Inf(-1)
			} else {
				vals[i] = math.Inf(1)
			}
		}
	}
	num := func(i int) float64 { return vals[i] }
	switch name {
	case "sin", "cos", "tan":
		if len(vals) != 1 {
			return "", false
		}
		r := vals[0]
		switch units[0] {
		case "deg":
			r = r * math.Pi / 180
		case "grad":
			r = r * math.Pi / 200
		case "turn":
			r = r * 2 * math.Pi
		}
		round6 := func(v float64) float64 {
			if math.IsNaN(v) || math.IsInf(v, 0) {
				return v
			}
			return math.Round(v*1e6) / 1e6
		}
		switch name {
		case "sin":
			return formatMathNumber(round6(math.Sin(r))), true
		case "cos":
			return formatMathNumber(round6(math.Cos(r))), true
		case "tan":
			if units[0] == "" {
				return formatMathNumber(round6(math.Tan(vals[0]))), true
			}
			deg := vals[0]
			switch units[0] {
			case "rad":
				deg = vals[0] * 180 / math.Pi
			case "grad":
				deg = vals[0] * 0.9
			case "turn":
				deg = vals[0] * 360
			}
			return formatMathNumber(round6(tanDegrees(deg))), true
		}
	case "asin", "acos", "atan":
		if len(vals) != 1 || units[0] != "" {
			return "", false
		}
		v := vals[0]
		var r float64
		switch name {
		case "asin":
			r = math.Asin(v)
		case "acos":
			r = math.Acos(v)
		case "atan":
			r = math.Atan(v)
		}
		return formatMathValue(r*180/math.Pi, "deg"), true
	case "atan2":
		if len(vals) != 2 {
			return "", false
		}
		a, b := vals[0], vals[1]
		if units[0] == "ms" {
			a /= 1000
		}
		if units[1] == "ms" {
			b /= 1000
		}
		r := math.Atan2(a, b) * 180 / math.Pi
		return formatMathValue(r, "deg"), true
	case "abs":
		if len(vals) != 1 {
			return "", false
		}
		if hasMathBinaryOperator(args[0]) && hasDimensionedNumber(args[0]) {
			return "", false
		}
		if math.IsNaN(num(0)) {
			return "NaN", true
		}
		return formatMathValue(math.Abs(num(0)), units[0]), true
	case "sign":
		if len(vals) != 1 {
			return "", false
		}
		if hasMathBinaryOperator(args[0]) && hasDimensionedNumber(args[0]) {
			return "", false
		}
		return formatMathNumber(evaluateSign(num(0))), true
	case "sqrt":
		if len(vals) != 1 {
			return "", false
		}
		return formatMathValue(math.Sqrt(num(0)), units[0]), true
	case "pow":
		if len(vals) != 2 {
			return "", false
		}
		return formatMathValue(math.Pow(vals[0], vals[1]), units[0]), true
	case "hypot":
		if len(vals) < 1 {
			return "", false
		}
		for _, u := range units[1:] {
			if u != units[0] {
				return "", false
			}
		}
		r := 0.0
		for _, v := range vals {
			r = math.Hypot(r, v)
		}
		return formatMathValue(r, units[0]), true
	case "log":
		if len(vals) == 1 {
			return formatMathNumber(math.Log(num(0))), true
		}
		if len(vals) == 2 {
			return formatMathNumber(math.Log(num(0)) / math.Log(num(1))), true
		}
		return "", false
	case "exp":
		if len(vals) != 1 {
			return "", false
		}
		return formatMathNumber(math.Exp(num(0))), true
	case "min", "max":
		if len(vals) == 0 {
			return "", false
		}
		if mathUnitsNeedContext(units) {
			return "", false
		}
		cv, cu, ok := convertMathUnits(vals, units)
		if !ok {
			return "", false
		}
		cv, cu = canonicalizeMinMaxUnit(cv, cu)
		best := cv[0]
		for _, v := range cv[1:] {
			if name == "min" {
				best = math.Min(best, v)
			} else {
				best = math.Max(best, v)
			}
		}
		return formatMathValue(best, cu), true
	case "clamp":
		if len(vals) != 3 {
			return "", false
		}
		if mathUnitsNeedContext(units) {
			return "", false
		}
		allSameUnit := true
		for _, u := range units[1:] {
			if u != units[0] {
				allSameUnit = false
				break
			}
		}
		if !allSameUnit && (math.IsNaN(vals[0]) || math.IsNaN(vals[1]) || math.IsNaN(vals[2])) {
			return "", false
		}
		cv, cu, ok := convertMathUnits(vals, units)
		if !ok {
			return "", false
		}
		cv, cu = canonicalizeMinMaxUnit(cv, cu)
		return formatMathValue(math.Max(cv[0], math.Min(cv[1], cv[2])), cu), true
	case "mod", "rem":
		if len(vals) != 2 {
			return "", false
		}
		cv, cu, ok := convertMathUnits(vals, units)
		if !ok {
			return "", false
		}
		return formatMathValue(evaluateModRem(name == "mod", cv[0], cv[1]), cu), true
	case "round":
		if len(vals) < 1 || len(vals) > 2 {
			return "", false
		}
		cv, cu, ok := convertMathUnits(vals, units)
		if !ok {
			return "", false
		}
		v := cv[0]
		step := 1.0
		if len(cv) >= 2 {
			step = cv[1]
		}
		if step == 0 {
			return "NaN", true
		}
		step = math.Abs(step)
		if math.IsInf(step, 0) {
			if math.IsInf(v, 0) {
				return "NaN", true
			}
			switch roundMode {
			case "up":
				if v > 0 {
					return "calc(infinity)", true
				}
				if v < 0 || math.Signbit(v) {
					return "-0", true
				}
				return "0", true
			case "down":
				if v < 0 {
					return "calc(-infinity)", true
				}
				if v > 0 {
					return "0", true
				}
				if math.Signbit(v) {
					return "-0", true
				}
				return "0", true
			default:
				if v < 0 || math.Signbit(v) {
					return "-0", true
				}
				return "0", true
			}
		}
		q := v / step
		switch roundMode {
		case "up":
			q = math.Ceil(q)
		case "down":
			q = math.Floor(q)
		case "to-zero":
			q = math.Trunc(q)
		default:
			q = math.Floor(q + 0.5)
		}
		return formatMathValue(q*step, cu), true
	}
	return "", false
}

// NormalizeMathSerialization rewrites math functions into the specified-value
// serialization used by browsers: results are exposed as calc(...) values.
func NormalizeMathSerialization(value string) (out string) {
	defer func() {
		out = spaceFunctionCommas(out)
		out = strings.ReplaceAll(out, "-0%", "0%")
	}()
	lowv := strings.ToLower(strings.TrimSpace(value))
	if strings.HasPrefix(lowv, "calc(") && strings.Contains(lowv, "min(") && strings.Contains(value, "*") {
		if c := CanonicalizeMathAlgebra(nil, value); c != value {
			return c
		}
	}
	if strings.HasPrefix(lowv, "max(") && strings.Contains(lowv, "min(") && strings.Contains(value, "*") {
		if c := CanonicalizeMathAlgebra(nil, value); c != value {
			return c
		}
	}
	if strings.Contains(value, "max(") && !strings.Contains(value, "*") && strings.Contains(strings.ToLower(value), "1in") {
		t := strings.TrimSpace(value)
		low := strings.ToLower(t)
		if strings.HasPrefix(low, "calc(") && strings.HasSuffix(t, ")") {
			if c, ok := canonicalizeAdditiveMath(t[len("calc("):len(t)-1], nil); ok {
				return "calc(" + c + ")"
			}
		} else if (strings.HasPrefix(low, "max(") || strings.HasPrefix(low, "min(")) && strings.HasSuffix(t, ")") {
			args := splitTopLevelArgs(t[4 : len(t)-1])
			if len(args) == 1 {
				if terms, ok := parseLinearTerms(args[0]); ok {
					return "calc(" + formatLinearTerms(terms) + ")"
				}
				return "calc(" + strings.TrimSpace(args[0]) + ")"
			}
			if c, ok := canonicalizeAdditiveMath(t, nil); ok {
				if !strings.Contains(c, "(") {
					return "calc(" + c + ")"
				}
				return c
			}
		}
	}
	return normalizeMathValue(value, false)
}

func spaceFunctionCommas(v string) string {
	var b strings.Builder
	quote := byte(0)
	urlDepth := 0
	for i := 0; i < len(v); i++ {
		c := v[i]
		if quote != 0 {
			b.WriteByte(c)
			if c == '\\' && i+1 < len(v) {
				i++
				b.WriteByte(v[i])
				continue
			}
			if c == quote {
				quote = 0
			}
			continue
		}
		if c == '\'' || c == '"' {
			quote = c
			b.WriteByte(c)
			continue
		}
		if urlDepth > 0 {
			if c == '(' {
				urlDepth++
			} else if c == ')' {
				urlDepth--
			}
			b.WriteByte(c)
			continue
		}
		if c == 'u' || c == 'U' {
			if i+3 < len(v) && strings.EqualFold(v[i:i+4], "url(") {
				b.WriteString(v[i : i+4])
				i += 3
				urlDepth = 1
				continue
			}
		}
		if c == ',' {
			b.WriteByte(c)
			if i+1 < len(v) && v[i+1] != ' ' && v[i+1] != ')' {
				b.WriteByte(' ')
			}
			continue
		}
		b.WriteByte(c)
	}
	return b.String()
}

var reSimpleMathValue = regexp.MustCompile(`^[+-]?(?:\d+(?:\.\d*)?|\.\d+)(?:[eE][+-]?\d+)?(?:[a-zA-Z%]+)?$`)

func simpleMathValue(s string) bool {
	return reSimpleMathValue.MatchString(strings.TrimSpace(s))
}

func normalizeMathValue(v string, insideCalc bool) string {
	var b strings.Builder
	for i := 0; i < len(v); {
		if !(v[i] == '_' || v[i] == '-' || (v[i] >= 'a' && v[i] <= 'z') || (v[i] >= 'A' && v[i] <= 'Z') || (v[i] >= '0' && v[i] <= '9')) {
			b.WriteByte(v[i])
			i++
			continue
		}
		start := i
		for i < len(v) && (v[i] == '_' || v[i] == '-' || (v[i] >= 'a' && v[i] <= 'z') || (v[i] >= 'A' && v[i] <= 'Z') || (v[i] >= '0' && v[i] <= '9')) {
			i++
		}
		name := strings.ToLower(v[start:i])
		if i >= len(v) || v[i] != '(' {
			b.WriteString(v[start:i])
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
			b.WriteString(v[start:])
			break
		}
		inner := v[i+1 : end]
		if name == "calc" {
			ni := normalizeMathValue(inner, true)
			if strings.HasPrefix(strings.ToLower(strings.TrimSpace(ni)), "calc(") && strings.HasSuffix(strings.TrimSpace(ni), ")") {
				t := strings.TrimSpace(ni)
				ni = strings.TrimSpace(t[len("calc(") : len(t)-1])
			}
			lowInner := strings.ToLower(ni)
			if strings.Contains(lowInner, "nan") || strings.Contains(lowInner, "infinity") {
				if v, u, ok := evalSpecialExpression(ni); ok {
					b.WriteString(formatSpecialCalc(v, u))
					i = end + 1
					continue
				}
			}
			if rest, ok := scalarOneTimesClamp(ni); ok {
				b.WriteString(canonicalNaNClamp(rest))
				i = end + 1
				continue
			}
			if reordered, ok := reorderCalcAdditive(ni); ok {
				if insideCalc {
					b.WriteString(reordered)
				} else {
					b.WriteString("calc(" + reordered + ")")
				}
				i = end + 1
				continue
			}
			if isSingleMathCall(ni) {
				b.WriteString(ni)
				i = end + 1
				continue
			}
			if simpleMathValue(ni) {
				if insideCalc {
					b.WriteString(ni)
				} else {
					b.WriteString("calc(" + ni + ")")
				}
				i = end + 1
				continue
			}
			if terms, ok := parseLinearTerms(ni); ok && len(terms) > 0 {
				if mathTermsAbsoluteOnly(terms) {
					res := ""
					if len(terms) == 1 {
						res = formatLinearTerms(terms)
					} else {
						simp := &typedSimplifier{computed: true}
						if tv, ok := simp.evalExpr(ni); ok {
							res, _ = simp.format(tv)
						}
					}
					if res != "" {
						if insideCalc {
							b.WriteString(res)
						} else {
							b.WriteString("calc(" + res + ")")
						}
						i = end + 1
						continue
					}
				}
				res := formatLinearTerms(terms)
				if insideCalc {
					b.WriteString(res)
				} else {
					b.WriteString("calc(" + res + ")")
				}
				i = end + 1
				continue
			}
			if ContainsMathFunction(ni) && !mathStringHasRelativeUnit(ni) {
				simp := &typedSimplifier{computed: true}
				if tv, ok := simp.evalExpr(ni); ok {
					if res, ok := simp.format(tv); ok {
						if insideCalc {
							b.WriteString(res)
						} else {
							b.WriteString("calc(" + res + ")")
						}
						i = end + 1
						continue
					}
				}
			}
			if ContainsMathFunction(ni) || strings.Contains(strings.ToLower(ni), "round(") || strings.Contains(strings.ToLower(ni), "mod(") || strings.Contains(strings.ToLower(ni), "rem(") {
				if insideCalc {
					b.WriteString(ni)
				} else {
					b.WriteString("calc(" + ni + ")")
				}
				i = end + 1
				continue
			}
			if f, unit, err := calc(&Map{}, "calc("+ni+")"); err == nil {
				if unit == "rad" {
					f = f * 180 / math.Pi
					unit = "deg"
				}
				res := formatMathValue(f, unit)
				if insideCalc {
					b.WriteString(res)
				} else {
					b.WriteString("calc(" + res + ")")
				}
			} else if ni != strings.TrimSpace(inner) {
				if insideCalc {
					b.WriteString(ni)
				} else {
					b.WriteString("calc(" + ni + ")")
				}
			} else {
				b.WriteString(v[start : end+1])
			}
		} else if mathFunction(name) {
			ni := normalizeMathValue(inner, true)
			if name == "min" || name == "max" || name == "clamp" {
				args, argsOK := canonicalMathArgs(ni)
				if argsOK {
					for ai, a := range args {
						if !strings.ContainsAny(a, "()*/") {
							if terms, ok := parseLinearTerms(a); ok {
								args[ai] = formatLinearTerms(terms)
							}
						}
					}
					hasPct := false
					classes := make(map[string]bool)
					for _, a := range args {
						if strings.Contains(a, "%") {
							hasPct = true
						}
						if c, ok := mathArgClass(a); ok {
							classes[c] = true
						}
					}
					if hasPct {
						if len(args) == 1 && (name == "min" || name == "max") {
							res := "calc(" + args[0] + ")"
							if insideCalc {
								b.WriteString(args[0])
							} else {
								b.WriteString(res)
							}
							i = end + 1
							continue
						}
						if len(classes) >= 1 {
							res := name + "(" + strings.Join(args, ", ") + ")"
							b.WriteString(res)
							i = end + 1
							continue
						}
					}
				}
			}
			if res, ok := evalMathFunction(name, ni); ok {
				switch {
				case strings.HasPrefix(res, "calc(") && strings.HasSuffix(res, ")"):
					b.WriteString(res)
				case insideCalc:
					b.WriteString(res)
				default:
					b.WriteString("calc(" + res + ")")
				}
			} else {
				b.WriteString(v[start : end+1])
			}
		} else {
			normInner := normalizeMathValue(inner, insideCalc)
			if strings.EqualFold(name, "rotate") {
				normInner = canonicalRotateAngle(normInner)
			}
			b.WriteString(v[start : i+1])
			b.WriteString(normInner)
			b.WriteString(")")
		}
		i = end + 1
	}
	return b.String()
}

func ContainsMathFunction(v string) bool {
	low := strings.ToLower(v)
	for _, n := range []string{"min(", "max(", "clamp(", "round(", "mod(", "rem(", "sin(", "cos(", "tan(", "asin(", "acos(", "atan(", "atan2(", "pow(", "sqrt(", "hypot(", "log(", "exp(", "abs(", "sign("} {
		if strings.Contains(low, n) {
			return true
		}
	}
	return false
}

func parseLinearTerms(s string) (map[string]float64, bool) {
	t := strings.TrimSpace(s)
	if t == "" || strings.ContainsAny(t, "()*/") {
		return nil, false
	}
	terms := make(map[string]float64)
	// Split on top-level + and -.
	var parts []string
	start := 0
	for i := 1; i < len(t); i++ {
		if t[i] == '+' || t[i] == '-' {
			if i > 0 && (t[i-1] == 'e' || t[i-1] == 'E') {
				continue
			}
			parts = append(parts, strings.TrimSpace(t[start:i]))
			start = i
		}
	}
	parts = append(parts, strings.TrimSpace(t[start:]))
	for _, part := range parts {
		p := strings.TrimSpace(part)
		if p == "" {
			continue
		}
		sign := 1.0
		if strings.HasPrefix(p, "+") {
			p = strings.TrimSpace(p[1:])
		} else if strings.HasPrefix(p, "-") {
			sign = -1
			p = strings.TrimSpace(p[1:])
		}
		f, u, ok := parseMathValue(p)
		if !ok {
			return nil, false
		}
		if isAbsoluteLengthUnit(u) {
			if _, factor, _, ok := mathUnitInfo(u); ok {
				f *= factor
				u = "px"
			}
		}
		switch strings.ToLower(u) {
		case "ms":
			f /= 1000
			u = "s"
		case "rad":
			f *= 180 / math.Pi
			u = "deg"
		case "grad":
			f *= 0.9
			u = "deg"
		case "turn":
			f *= 360
			u = "deg"
		case "dpi":
			f /= 96
			u = "dppx"
		case "dpcm":
			f *= 2.54 / 96
			u = "dppx"
		case "x":
			u = "dppx"
		default:
			u = strings.ToLower(u)
		}
		terms[u] += sign * f
	}
	return terms, true
}

func formatLinearTerms(terms map[string]float64) string {
	order := []string{"%", ""}
	var extra []string
	for u := range terms {
		if u != "%" && u != "" {
			extra = append(extra, u)
		}
	}
	sort.Strings(extra)
	order = append(order, extra...)
	var parts []string
	seen := make(map[string]bool)
	add := func(u string) {
		if seen[u] {
			return
		}
		seen[u] = true
		f, ok := terms[u]
		if !ok {
			return
		}
		if u == "" && math.Abs(f) < 1e15 {
			f = math.Round(f*1e12) / 1e12
		}
		if u == "s" && math.Abs(f) < 1e15 {
			f = math.Round(f*1e9) / 1e9
		}
		if u == "deg" && math.Abs(f) < 1e15 {
			f = math.Round(f*1e6) / 1e6
		}
		s := formatMathNumber(f) + u
		if len(parts) == 0 {
			parts = append(parts, s)
		} else if f < 0 {
			parts = append(parts, "- "+formatMathNumber(-f)+u)
		} else {
			parts = append(parts, "+ "+s)
		}
	}
	for _, u := range order {
		add(u)
	}
	for u := range terms {
		add(u)
	}
	if len(parts) == 0 {
		if _, ok := terms[""]; ok {
			return "0"
		}
		if _, ok := terms["%"]; ok {
			return "0%"
		}
		if _, ok := terms["s"]; ok {
			return "0s"
		}
		if _, ok := terms["deg"]; ok {
			return "0deg"
		}
		return "0px"
	}
	return strings.Join(parts, " ")
}

func mathArgClass(arg string) (string, bool) {
	terms, ok := parseLinearTerms(arg)
	if !ok {
		return "", false
	}
	units := make([]string, 0, len(terms))
	for u, f := range terms {
		if f != 0 || len(terms) == 1 {
			units = append(units, u)
		}
	}
	if len(units) == 0 {
		return "number", true
	}
	single := units[0]
	allSame := true
	for _, u := range units {
		if u != single {
			allSame = false
			break
		}
	}
	if allSame {
		switch single {
		case "%":
			return "percentage", true
		case "deg", "rad", "grad", "turn":
			return "angle", true
		case "s", "ms":
			return "time", true
		case "dppx", "dpi", "dpcm", "x":
			return "resolution", true
		case "":
			return "number", true
		default:
			return "length", true
		}
	}
	onlyLenPct := true
	for _, u := range units {
		if u == "" || !mathLengthUnit(u) {
			onlyLenPct = false
		}
	}
	if onlyLenPct {
		return "length-percentage", true
	}
	return "", false
}

func canonicalMathArgs(inner string) ([]string, bool) {
	args := splitTopLevelArgs(inner)
	out := make([]string, 0, len(args))
	for _, a := range args {
		if terms, ok := parseLinearTerms(a); ok {
			out = append(out, formatLinearTerms(terms))
		} else {
			return nil, false
		}
	}
	return out, true
}
