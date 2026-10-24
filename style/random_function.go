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
	h := fnv.New64a()
	_, _ = h.Write([]byte(s))
	v := float64(h.Sum64()>>11) / float64(uint64(1)<<53)
	if v >= 1 || math.IsNaN(v) {
		v = math.Nextafter(1, 0)
	}
	return v
}

func numberUnit(s string) (float64, string, bool) {
	s = strings.TrimSpace(s)
	for _, u := range []string{"vmin", "vmax", "px", "%", "em", "rem", "vw", "vh", "deg", "rad", "turn", "ms", "s"} {
		if strings.HasSuffix(s, u) {
			f, err := strconv.ParseFloat(strings.TrimSuffix(s, u), 64)
			return f, u, err == nil
		}
	}
	f, err := strconv.ParseFloat(s, 64)
	return f, "", err == nil
}

func parseRandomNumber(v string) (float64, string, bool) {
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

func evalRandomBound(v string) string {
	v = strings.TrimSpace(v)
	if strings.ContainsAny(v, "+*/") && !strings.HasPrefix(v, "-") {
		if f, unit, err := calc(nil, "calc("+v+")"); err == nil {
			return strconv.FormatFloat(f, 'g', -1, 64) + unit
		}
	}
	return v
}

type randomKey struct {
	name   string
	shared bool
	fixed  *float64
}

func randomElementKey(cs *Map) string {
	if cs == nil || cs.DomTree == nil {
		return "no-element"
	}
	return fmt.Sprintf("%p", cs.DomTree)
}

func cacheKeyString(k randomKey, cs *Map, prop string, index int) string {
	if k.shared {
		if k.name == "" {
			return "shared:element-shared"
		}
		return "shared:" + k.name
	}
	if k.name != "" {
		return "element:" + randomElementKey(cs) + ":" + k.name
	}
	return fmt.Sprintf("element:%s:auto:%s:%d", randomElementKey(cs), strings.ToLower(prop), index)
}

func parseRandomKey(arg string) (randomKey, bool) {
	var k randomKey
	fields := strings.Fields(strings.TrimSpace(arg))
	if len(fields) == 0 {
		return k, false
	}
	for _, f := range fields {
		low := strings.ToLower(f)
		switch {
		case strings.HasPrefix(f, "--"):
			if k.name != "" {
				return k, false
			}
			k.name = f
		case low == "element-shared":
			k.shared = true
		case low == "element-scoped":
			// Element-scoped is the default for explicit identifiers.
		case strings.HasPrefix(low, "ua-"):
			k.name = f
		default:
			return k, false
		}
	}
	if k.name == "" && !k.shared {
		return k, false
	}
	return k, true
}

func computeCSSRandomValue(randomBase, min, max float64, step *float64) float64 {
	if max < min {
		max = min
	}
	if math.IsInf(min, 0) {
		return min
	}
	if math.IsInf(max-min, 0) || math.IsNaN(min) || math.IsNaN(max) {
		return math.NaN()
	}
	if step == nil {
		return min + randomBase*(max-min)
	}
	if math.IsInf(*step, 0) {
		return min
	}
	if math.IsNaN(*step) {
		return math.NaN()
	}
	if *step <= 0 {
		return min + randomBase*(max-min)
	}
	n := int((max - min) / (*step))
	stepIndex := int(math.Floor(randomBase * float64(n+1)))
	if stepIndex > n {
		stepIndex = n
	}
	return min + float64(stepIndex)*(*step)
}

func resolveOneRandom(body string, randomIndex *int, prop string, cs *Map) (string, bool) {
	args := splitRandomArgs(body)
	if len(args) < 2 {
		return "", false
	}

	var key randomKey
	// fixed <number>
	if fields := strings.Fields(strings.TrimSpace(args[0])); len(fields) >= 2 && strings.EqualFold(fields[0], "fixed") {
		raw := strings.TrimSpace(args[0][len("fixed "):])
		var f float64
		var err error
		if strings.Contains(strings.ToLower(raw), "calc(") || strings.Contains(strings.ToLower(raw), "random(") {
			f, _, err = calc(nil, "calc("+raw+")")
			if err != nil {
				// A nested random base is resolved later; fall back to a stable hash.
				f = randomHash("fixed:" + raw)
			}
		} else {
			f, err = strconv.ParseFloat(raw, 64)
		}
		if err != nil || f < 0 || f > 1 {
			return "", false
		}
		if f == 1 {
			f = math.Nextafter(1, 0)
		}
		key.fixed = &f
		args = args[1:]
	} else {
		first := evalRandomBound(args[0])
		if _, _, numeric := numberUnit(first); !numeric {
			k, ok := parseRandomKey(args[0])
			if !ok {
				return "", false
			}
			key = k
			args = args[1:]
		}
	}
	if len(args) < 2 || len(args) > 3 {
		return "", false
	}
	minStr, maxStr := evalRandomBound(args[0]), evalRandomBound(args[1])
	stepStr := ""
	if len(args) == 3 {
		stepStr = evalRandomBound(args[2])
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

	var step *float64
	if stepStr != "" {
		sv, _, ok := parseRandomNumber(stepStr)
		if !ok {
			return "", false
		}
		if math.IsInf(sv, 0) && sv < 0 {
			// Negative infinite steps are ignored.
			step = nil
		} else {
			step = &sv
		}
	}

	base := 0.0
	if key.fixed != nil {
		base = *key.fixed
	} else {
		base = randomHash(cacheKeyString(key, cs, prop, *randomIndex))
	}
	*randomIndex = *randomIndex + 1
	v := computeCSSRandomValue(base, minV, maxV, step)
	if math.IsNaN(v) {
		return "NaN", true
	}
	if math.IsInf(v, 0) {
		if v > 0 {
			v = 1e9
		} else {
			return "NaN", true
		}
	}
	return fmt.Sprintf("%g%s", v, minU), true
}

// ResolveRandom replaces random() functions with deterministic cached values.
func ResolveRandom(cs *Map, prop, v string) string {
	index := 0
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
		repl, ok := resolveOneRandom(v[idx+len("random("):end], &index, prop, cs)
		if !ok {
			return v
		}
		v = v[:idx] + repl + v[end+1:]
	}
}

// ValidRandomPropertyValue validates random() function syntax and whether its
// result type is allowed for the given property.
func ValidRandomPropertyValue(prop, value string) bool {
	low := strings.ToLower(value)
	for {
		idx := strings.Index(low, "random(")
		if idx < 0 {
			return true
		}
		depth := 0
		end := -1
		for i := idx + len("random("); i < len(value); i++ {
			switch value[i] {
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
		if !validOneRandom(value[idx+len("random("):end], prop) {
			return false
		}
		value = value[end+1:]
		low = strings.ToLower(value)
	}
}

func validOneRandom(body, prop string) bool {
	args := splitRandomArgs(body)
	if len(args) < 2 {
		return false
	}
	for _, a := range args {
		if strings.TrimSpace(a) == "" {
			return false
		}
	}
	if fields := strings.Fields(strings.TrimSpace(args[0])); len(fields) > 0 && strings.EqualFold(fields[0], "fixed") {
		if len(fields) != 2 {
			return false
		}
		raw := strings.TrimSpace(args[0][len("fixed "):])
		if strings.Contains(strings.ToLower(raw), "random(") {
			args = args[1:]
		} else {
			f, err := strconv.ParseFloat(raw, 64)
			if err != nil || f < 0 || f > 1 {
				return false
			}
			args = args[1:]
		}
	} else {
		first := evalRandomBound(args[0])
		if _, _, numeric := numberUnit(first); !numeric {
			if _, ok := parseRandomKey(args[0]); !ok {
				return false
			}
			args = args[1:]
		}
	}
	if len(args) < 2 || len(args) > 3 {
		return false
	}
	minV, minU, ok1 := parseRandomNumber(evalRandomBound(args[0]))
	maxV, maxU, ok2 := parseRandomNumber(evalRandomBound(args[1]))
	if !ok1 || !ok2 {
		return false
	}
	if math.IsNaN(minV) || math.IsNaN(maxV) {
		return true
	}
	if maxU == "" && minU != "" {
		maxU = minU
	}
	if minU == "" && maxU != "" {
		minU = maxU
	}
	if minU != maxU {
		return false
	}
	if len(args) == 3 {
		sv, su, ok := parseRandomNumber(evalRandomBound(args[2]))
		if !ok {
			return false
		}
		if su != "" && su != minU {
			return false
		}
		_ = sv
	}
	cat := ifUnitCategory(minU)
	if cat == "%" {
		cat = "percentage"
	}
	if cat == "length" && !MathTypeAllowedForProperty(prop, body, "length") {
		return false
	}
	if cat != "" && !MathTypeAllowedForProperty(prop, body, cat) {
		return false
	}
	return true
}
