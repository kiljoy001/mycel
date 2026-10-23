package style

import (
	"math"
	"strconv"
	"strings"
)

func parseProgressComponent(cs *Map, s string) (float64, bool) {
	v := strings.TrimSpace(s)
	for strings.HasPrefix(v, "(") && strings.HasSuffix(v, ")") {
		v = strings.TrimSpace(v[1 : len(v)-1])
	}
	if strings.ContainsAny(v, "+-*/()") {
		if f, _, err := calc(cs, "calc("+v+")"); err == nil && !math.IsNaN(f) && !math.IsInf(f, 0) {
			return f, true
		}
	}
	if f, unit, err := ParseLength(cs, v); err == nil && unit != "" {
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
	if !ok1 || !ok2 || !ok3 || to == from {
		return 0, false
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
		if !computed {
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
