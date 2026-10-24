package style

import (
	"fmt"
	"hash/fnv"
	"math"
	"strconv"
	"strings"
)

func splitRandomArgs(s string) []string {
	var out []string
	depth := 0
	start := 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '(':
			depth++
		case ')':
			if depth > 0 {
				depth--
			}
		case ',':
			if depth == 0 {
				out = append(out, strings.TrimSpace(s[start:i]))
				start = i + 1
			}
		}
	}
	out = append(out, strings.TrimSpace(s[start:]))
	return out
}

func randomHash(s string) float64 {
	h := fnv.New32a()
	_, _ = h.Write([]byte(s))
	return float64(h.Sum32()%10000) / 10000.0
}

func numberUnit(s string) (float64, string, bool) {
	s = strings.TrimSpace(s)
	for _, u := range []string{"px", "%", "em", "rem", "vw", "vh", "vmin", "vmax", "deg", "rad", "turn", "ms", "s"} {
		if strings.HasSuffix(s, u) {
			f, err := strconv.ParseFloat(strings.TrimSuffix(s, u), 64)
			return f, u, err == nil
		}
	}
	f, err := strconv.ParseFloat(s, 64)
	return f, "", err == nil
}

func resolveOneRandom(body string) (string, bool) {
	if strings.HasPrefix(strings.ToLower(strings.TrimSpace(body)), "fixed") {
		return "random(" + body + ")", true
	}
	if strings.HasPrefix(strings.ToLower(strings.TrimSpace(body)), "fixed") {
		return "random(" + body + ")", true
	}
	args := splitRandomArgs(body)
	if len(args) < 2 {
		return "", false
	}
	evalBound := func(v string) string {
		v = strings.TrimSpace(v)
		if strings.ContainsAny(v, "+*/") && !strings.HasPrefix(v, "-") {
			if f, unit, err := calc(nil, "calc("+v+")"); err == nil {
				return strconv.FormatFloat(f, 'g', -1, 64) + unit
			}
		}
		return v
	}
	id := ""
	minStr, maxStr := "", ""
	stepStr := ""
	if len(args) < 2 {
		return "", false
	}
	if len(args) == 2 {
		minStr, maxStr = evalBound(args[0]), evalBound(args[1])
	} else {
		first := evalBound(args[0])
		if _, _, ok := numberUnit(first); ok {
			minStr, maxStr = first, evalBound(args[1])
			if len(args) >= 3 {
				stepStr = evalBound(args[2])
			}
		} else {
			id = args[0]
			if len(args) < 3 {
				return "", false
			}
			minStr, maxStr = evalBound(args[1]), evalBound(args[2])
			if len(args) >= 4 {
				stepStr = evalBound(args[3])
			}
		}
	}
	parseRandomNumber := func(v string) (float64, string, bool) {
		low := strings.ToLower(strings.TrimSpace(v))
		switch low {
		case "infinity", "+infinity":
			return math.Inf(1), "", true
		case "-infinity":
			return math.Inf(-1), "", true
		case "nan":
			return math.NaN(), "", true
		}
		return numberUnit(v)
	}
	minV, minU, ok1 := parseRandomNumber(minStr)
	maxV, maxU, ok2 := parseRandomNumber(maxStr)
	if !ok1 || !ok2 {
		return "", false
	}
	if maxU == "" && minU != "" {
		maxU = minU
	}
	if minU == "" && maxU != "" {
		minU = maxU
	}
	if minU != maxU {
		return "", false
	}
	if math.IsNaN(minV) || math.IsNaN(maxV) {
		return "NaN", true
	}
	if math.IsInf(minV, 1) {
		return "1e9", true
	}
	if math.IsInf(minV, -1) {
		return "NaN", true
	}
	if math.IsInf(maxV, 0) || math.IsInf(maxV-minV, 0) {
		return "NaN", true
	}
	if maxV < minV {
		maxV = minV
	}
	var stepV float64
	hasStep := false
	if stepStr != "" {
		var su string
		var ok bool
		stepV, su, ok = parseRandomNumber(stepStr)
		if !ok {
			return "", false
		}
		_ = su
		if math.IsNaN(stepV) {
			return "NaN", true
		}
		if math.IsInf(stepV, 0) {
			return fmt.Sprintf("%g%s", minV, minU), true
		}
		hasStep = true
	}
	t := randomHash(id + ":" + minStr + ":" + maxStr + ":" + stepStr)
	v := minV + t*(maxV-minV)
	if hasStep && stepV > 0 {
		n := int((maxV - minV) / stepV)
		stepIndex := int(math.Floor(t * float64(n+1)))
		if stepIndex > n {
			stepIndex = n
		}
		v = minV + float64(stepIndex)*stepV
	}
	return fmt.Sprintf("%g%s", v, minU), true
}

// ResolveRandom replaces random() functions with deterministic concrete values.
// fixed() forms are preserved because their computed serialization is still
// the random() notation.
func ResolveRandom(v string) string {
	for {
		low := strings.ToLower(v)
		idx := strings.Index(low, "random(")
		if idx < 0 {
			return v
		}
		depth := 0
		end := -1
		for i := idx + len("random("); i < len(v); i++ {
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
			return v
		}
		repl, ok := resolveOneRandom(v[idx+len("random(") : end])
		if !ok {
			return v
		}
		if strings.HasPrefix(strings.ToLower(repl), "random(") {
			// Preserve fixed forms, but continue after this occurrence.
			next := strings.Index(strings.ToLower(v[end+1:]), "random(")
			if next < 0 {
				return v
			}
			prefix := v[:end+1+next]
			suffix := v[end+1+next:]
			return prefix + ResolveRandom(suffix)
		}
		v = v[:idx] + repl + v[end+1:]
	}
}
