package style

import (
	"math"
	"regexp"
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
	return strconv.FormatFloat(v, 'g', -1, 64)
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

func parseMathValue(arg string) (float64, string, bool) {
	a := strings.TrimSpace(strings.ToLower(arg))
	for _, u := range []string{"deg", "grad", "rad", "turn", "ms", "s", "cm", "mm", "q", "in", "pt", "pc", "em", "rem", "ex", "ch", "cap", "ic", "lh", "rlh", "vw", "vh", "vmin", "vmax", "cqw", "cqh", "cqi", "cqb", "cqmin", "cqmax", "dppx", "dpi", "dpcm", "px", "x", "%"} {
		if strings.HasSuffix(a, u) {
			f, ok := evalMathNumber(strings.TrimSpace(strings.TrimSuffix(a, u)))
			if !ok {
				return 0, "", false
			}
			switch u {
			case "deg":
				return f, "deg", true
			case "grad":
				return f * 0.9, "deg", true
			case "rad":
				return f * 180 / math.Pi, "deg", true
			case "turn":
				return f * 360, "deg", true
			case "ms":
				return f / 1000, "s", true
			case "cm":
				return f * 96 / 2.54, "px", true
			case "mm":
				return f * 96 / 25.4, "px", true
			case "q":
				return f * 96 / 101.6, "px", true
			case "in":
				return f * 96, "px", true
			case "pt":
				return f * 96 / 72, "px", true
			case "pc":
				return f * 16, "px", true
			case "dpi":
				return f, "dppx", true
			case "dpcm":
				return f * 2.54, "dppx", true
			case "x":
				return f, "dppx", true
			default:
				return f, u, true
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
	if unit == "deg" {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return formatMathNumber(v) + " * 1deg"
		}
		return formatMathNumber(v) + "deg"
	}
	if unit == "" {
		return formatMathNumber(v)
	}
	return formatMathNumber(v) + unit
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
	vals := make([]float64, 0, len(args))
	units := make([]string, 0, len(args))
	for _, a := range args {
		v, u, ok := parseMathValue(a)
		if !ok {
			v, u, ok = evalSpecialExpression(strings.TrimSpace(a))
		}
		if !ok {
			return "", false
		}
		vals = append(vals, v)
		units = append(units, u)
	}
	num := func(i int) float64 { return vals[i] }
	switch name {
	case "sin", "cos", "tan":
		if len(vals) != 1 {
			return "", false
		}
		r := vals[0]
		if units[0] == "deg" {
			r = r * math.Pi / 180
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
			return formatMathNumber(round6(math.Tan(r))), true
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
		if units[0] == "s" && units[1] == "s" {
			// both already in seconds
		}
		r := math.Atan2(a, b) * 180 / math.Pi
		return formatMathValue(r, "deg"), true
	case "abs":
		if len(vals) != 1 {
			return "", false
		}
		return formatMathValue(math.Abs(num(0)), units[0]), true
	case "sign":
		if len(vals) != 1 {
			return "", false
		}
		v := num(0)
		s := 0.0
		if v > 0 {
			s = 1
		} else if v < 0 {
			s = -1
		}
		return formatMathNumber(s), true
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
		best := vals[0]
		for _, v := range vals[1:] {
			if name == "min" {
				best = math.Min(best, v)
			} else {
				best = math.Max(best, v)
			}
		}
		return formatMathValue(best, units[0]), true
	case "clamp":
		if len(vals) != 3 {
			return "", false
		}
		return formatMathValue(math.Min(math.Max(vals[0], vals[1]), vals[2]), units[1]), true
	case "mod", "rem":
		if len(vals) != 2 || vals[1] == 0 {
			return "", false
		}
		var r float64
		if name == "mod" {
			r = vals[0] - vals[1]*math.Floor(vals[0]/vals[1])
		} else {
			r = vals[0] - vals[1]*math.Trunc(vals[0]/vals[1])
		}
		return formatMathValue(r, units[0]), true
	case "round":
		if len(vals) < 1 || len(vals) > 2 {
			return "", false
		}
		v := vals[0]
		step := 1.0
		if len(vals) >= 2 {
			step = vals[1]
		}
		if step == 0 {
			return "NaN", true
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
		return formatMathValue(q*step, units[0]), true
	}
	return "", false
}

// NormalizeMathSerialization rewrites math functions into the specified-value
// serialization used by browsers: results are exposed as calc(...) values.
func NormalizeMathSerialization(value string) string {
	return normalizeMathValue(value, false)
}

var reSimpleMathValue = regexp.MustCompile(`^[+-]?(?:\d+(?:\.\d*)?|\.\d+)(?:[a-zA-Z%]+)?$`)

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
			if simpleMathValue(ni) {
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
				if insideCalc {
					b.WriteString(res)
				} else {
					b.WriteString("calc(" + res + ")")
				}
			} else {
				b.WriteString(v[start : end+1])
			}
		} else {
			b.WriteString(v[start : i+1])
			b.WriteString(normalizeMathValue(inner, insideCalc))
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
		terms[normalizeSpecialUnit(u)] += sign * f
	}
	return terms, true
}

func formatLinearTerms(terms map[string]float64) string {
	order := []string{"%", "rem", "em", "dppx", "deg", "s", "px", ""}
	var parts []string
	seen := make(map[string]bool)
	add := func(u string) {
		if seen[u] {
			return
		}
		seen[u] = true
		f, ok := terms[u]
		if !ok || f == 0 {
			return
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
		if u != "%" && u != "px" && u != "em" && u != "rem" {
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
