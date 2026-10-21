package style

import (
	"fmt"
	"hash/fnv"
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
	args := splitRandomArgs(body)
	if len(args) < 2 {
		return "", false
	}
	id := ""
	if len(args) >= 3 {
		id = strings.Join(args[:len(args)-2], ",")
		args = args[len(args)-2:]
	}
	minStr, maxStr := args[0], args[1]
	minV, minU, ok1 := numberUnit(minStr)
	maxV, maxU, ok2 := numberUnit(maxStr)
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
	t := randomHash(id + ":" + minStr + ":" + maxStr)
	v := minV + (maxV-minV)*t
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
