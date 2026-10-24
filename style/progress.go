package style

import (
	"math"
	"strconv"
	"strings"
)

func parseProgressComponent(cs *Map, s string) (float64, bool) {
	v := strings.TrimSpace(s)
	if strings.Contains(strings.ToLower(v), "progress(") {
		v = SimplifyProgress(cs, v, true)
		if strings.Contains(strings.ToLower(v), "progress(") {
			return 0, false
		}
	}
	for strings.HasPrefix(v, "(") && strings.HasSuffix(v, ")") {
		v = strings.TrimSpace(v[1 : len(v)-1])
	}
	v = replaceProgressSignCalls(cs, v)
	lowv := strings.ToLower(v)
	if strings.HasPrefix(lowv, "sign(") && strings.HasSuffix(v, ")") {
		if f, ok := parseProgressComponent(cs, v[len("sign("):len(v)-1]); ok {
			switch {
			case f < 0:
				return -1, true
			case f > 0:
				return 1, true
			default:
				return 0, true
			}
		}
	}
	if strings.HasPrefix(lowv, "abs(") && strings.HasSuffix(v, ")") {
		if f, ok := parseProgressComponent(cs, v[len("abs("):len(v)-1]); ok {
			return math.Abs(f), true
		}
	}
	if strings.HasPrefix(lowv, "hypot(") && strings.HasSuffix(v, ")") {
		args := splitColorMixArgs(v[len("hypot(") : len(v)-1])
		sum := 0.0
		ok := len(args) > 0
		for _, a := range args {
			f, good := parseProgressComponent(cs, a)
			if !good {
				ok = false
				break
			}
			sum += f * f
		}
		if ok {
			return math.Sqrt(sum), true
		}
	}
	if strings.ContainsAny(v, "+-*/()") {
		if f, _, err := calc(cs, "calc("+v+")"); err == nil && !math.IsNaN(f) && !math.IsInf(f, 0) {
			return f, true
		}
	}
	if f, unit, err := ParseLength(cs, v); err == nil && unit != "" && unit != "deg" && unit != "rad" && unit != "grad" && unit != "turn" && unit != "ms" && unit != "s" {
		return f, true
	}
	if f, unit, ok := numberUnit(v); ok {
		switch unit {
		case "rad":
			f = f * 180 / math.Pi
		case "grad":
			f = f * 0.9
		case "turn":
			f = f * 360
		case "ms":
			f = f / 1000
		}
		return f, true
	}
	if f, err := strconv.ParseFloat(v, 64); err == nil {
		return f, true
	}
	return 0, false
}

func progressRatio(cs *Map, body string) (float64, bool) {
	args := splitColorMixArgs(body)
	if len(args) != 3 {
		return 0, false
	}
	v, ok1 := parseProgressComponent(cs, args[0])
	from, ok2 := parseProgressComponent(cs, args[1])
	to, ok3 := parseProgressComponent(cs, args[2])
	if !ok1 || !ok2 || !ok3 {
		return 0, false
	}
	if to == from {
		return 0, true
	}
	r := (v - from) / (to - from)
	if r < 0 {
		r = 0
	}
	if r > 1 {
		r = 1
	}
	return r, true
}

func replaceProgress(cs *Map, value string, computed bool) (string, bool) {
	res := value
	changed := false
	for {
		low := strings.ToLower(res)
		idx := strings.Index(low, "progress(")
		if idx < 0 {
			break
		}
		depth := 0
		end := -1
		for i := idx + len("progress("); i < len(res); i++ {
			switch res[i] {
			case '(':
				depth++
			case ')':
				if depth == 0 {
					end = i
				} else {
					depth--
				}
			}
			if end >= 0 {
				break
			}
		}
		if end < 0 {
			break
		}
		body := res[idx+len("progress(") : end]
		if !computed {
			lb := strings.ToLower(body)
			if strings.Contains(lb, "em") || strings.Contains(lb, "rem") || strings.Contains(lb, "ch") || strings.Contains(lb, "lh") {
				break
			}
		}
		ratio, ok := progressRatio(cs, body)
		if !ok {
			break
		}
		repl := strconv.FormatFloat(ratio, 'g', -1, 64)
		if !computed && !strings.HasSuffix(strings.ToLower(strings.TrimSpace(res[:idx])), "calc(") {
			repl = "calc(" + repl + ")"
		}
		res = res[:idx] + repl + res[end+1:]
		changed = true
	}
	return res, changed
}

func SimplifyProgress(cs *Map, value string, computed bool) string {
	if !strings.Contains(strings.ToLower(value), "progress(") {
		return value
	}
	if res, ok := replaceProgress(cs, value, computed); ok {
		return res
	}
	return value
}

func maskProgressMathFunctions(v string) string {
	for _, fn := range []string{"progress", "sign"} {
		for {
			low := strings.ToLower(v)
			idx := strings.Index(low, fn+"(")
			if idx < 0 {
				break
			}
			depth := 0
			end := -1
			for i := idx + len(fn) + 1; i < len(v); i++ {
				switch v[i] {
				case '(':
					depth++
				case ')':
					if depth == 0 {
						end = i
					} else {
						depth--
					}
				}
				if end >= 0 {
					break
				}
			}
			if end < 0 {
				break
			}
			v = v[:idx] + "1" + v[end+1:]
		}
	}
	return v
}

func progressCategory(v string) (string, bool) {
	s := strings.TrimSpace(v)
	s = maskProgressMathFunctions(s)
	if s == "" {
		return "", false
	}
	low := strings.ToLower(s)
	if strings.Contains(low, "from") || strings.Contains(low, " to ") {
		return "", false
	}
	units := []struct {
		suffix string
		cat    string
	}{
		{"deg", "angle"}, {"grad", "angle"}, {"rad", "angle"}, {"turn", "angle"},
		{"ms", "time"}, {"s", "time"},
		{"dppx", "resolution"}, {"dpcm", "resolution"}, {"dpi", "resolution"},
		{"cqmin", "length"}, {"cqmax", "length"}, {"cqw", "length"}, {"cqh", "length"}, {"cqi", "length"}, {"cqb", "length"},
		{"vmin", "length"}, {"vmax", "length"}, {"vw", "length"}, {"vh", "length"}, {"vi", "length"}, {"vb", "length"},
		{"rem", "length"}, {"em", "length"}, {"ex", "length"}, {"ch", "length"}, {"cap", "length"}, {"ic", "length"}, {"lh", "length"}, {"rlh", "length"},
		{"px", "length"}, {"cm", "length"}, {"mm", "length"}, {"q", "length"}, {"in", "length"}, {"pt", "length"}, {"pc", "length"},
		{"%", "percent"},
	}
	cat := "number"
	found := ""
	count := 0
	for _, u := range units {
		if strings.HasSuffix(s, u.suffix) || strings.Contains(low, u.suffix) {
			// Only count unit tokens, not unit-like letters inside identifiers.
			if strings.HasSuffix(s, u.suffix) || strings.Contains(low, " "+u.suffix) || strings.Contains(low, u.suffix+" ") || strings.Contains(low, u.suffix+")") || strings.Contains(low, u.suffix+"+") || strings.Contains(low, u.suffix+"-") || strings.Contains(low, u.suffix+"*") || strings.Contains(low, u.suffix+"/") {
				cat = u.cat
				found = u.suffix
				count++
				break
			}
		}
	}
	_ = found
	if strings.Contains(low, "*") {
		n := 0
		for _, u := range []string{"px", "em", "rem", "%", "deg", "s", "ms"} {
			n += strings.Count(low, u)
		}
		if n >= 2 {
			return "", false
		}
	}
	if cat == "number" {
		if _, err := strconv.ParseFloat(strings.TrimSpace(s), 64); err != nil {
			if !strings.Contains(low, "calc(") && !strings.Contains(low, "(") {
				return "", false
			}
		}
	}
	return cat, true
}

func ValidProgress(prop, value string) bool {
	res := value
	for {
		low := strings.ToLower(res)
		idx := strings.Index(low, "progress(")
		if idx < 0 {
			return true
		}
		depth := 0
		end := -1
		for i := idx + len("progress("); i < len(res); i++ {
			switch res[i] {
			case '(':
				depth++
			case ')':
				if depth == 0 {
					end = i
				} else {
					depth--
				}
			}
			if end >= 0 {
				break
			}
		}
		if end < 0 {
			return false
		}
		args := splitColorMixArgs(res[idx+len("progress(") : end])
		if len(args) != 3 || strings.TrimSpace(args[0]) == "" || strings.TrimSpace(args[1]) == "" || strings.TrimSpace(args[2]) == "" {
			return false
		}
		c0, ok0 := progressCategory(args[0])
		c1, ok1 := progressCategory(args[1])
		c2, ok2 := progressCategory(args[2])
		if !ok0 || !ok1 || !ok2 || c0 != c1 || c1 != c2 {
			return false
		}
		res = res[end+1:]
	}
}

func replaceProgressSignCalls(cs *Map, v string) string {
	for {
		low := strings.ToLower(v)
		idx := strings.Index(low, "sign(")
		if idx < 0 {
			return v
		}
		end := mathMatchParen(v, idx+len("sign")-1)
		if end < 0 {
			return v
		}
		f, ok := parseProgressComponent(cs, v[idx+len("sign("):end])
		if !ok {
			return v
		}
		val := "0"
		if f < 0 {
			val = "-1"
		} else if f > 0 {
			val = "1"
		}
		v = v[:idx] + val + v[end+1:]
	}
}
