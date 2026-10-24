package style

import (
	"fmt"
	"hash/fnv"
	"math"
	"regexp"
	"strconv"
	"strings"

	log "github.com/psilva261/mycel/logger"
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
	x := h.Sum64()
	// Mix the FNV result so keys that differ only in their final byte (for
	// example adjacent value indexes) do not produce correlated outputs.
	x ^= x >> 30
	x *= 0xbf58476d1ce4e5b9
	x ^= x >> 27
	x *= 0x94d049bb133111eb
	x ^= x >> 31
	v := float64(x>>11) / float64(uint64(1)<<53)
	if v >= 1 || math.IsNaN(v) {
		v = math.Nextafter(1, 0)
	}
	return v
}

func numberUnit(s string) (float64, string, bool) {
	s = strings.TrimSpace(s)
	for _, u := range []string{"vmin", "vmax", "rem", "em", "px", "%", "vw", "vh", "deg", "rad", "turn", "ms", "s"} {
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
	auto   bool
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
			// A shorthand shares one value across all of its longhands; the
			// source slot still distinguishes the individual shorthand values.
			if prop == "margin" || prop == "padding" {
				index = 0
			}
			return fmt.Sprintf("shared:%s:%d", strings.ToLower(prop), index)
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
		case low == "auto":
			k.auto = true
		case strings.HasPrefix(low, "ua-"):
			k.name = f
		default:
			return k, false
		}
	}
	if k.name == "" && !k.shared && !k.auto {
		return k, false
	}
	return k, true
}

// splitRandomKeyArgument separates a leading <random-cache-key> from the
// first comma-separated argument, e.g. "element-shared 0px".
func splitRandomKeyArgument(arg string) (randomKey, string, bool) {
	fields := strings.Fields(strings.TrimSpace(arg))
	for n := len(fields) - 1; n >= 1; n-- {
		k, ok := parseRandomKey(strings.Join(fields[:n], " "))
		if !ok {
			continue
		}
		return k, strings.Join(fields[n:], " "), true
	}
	return randomKey{}, "", false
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
		lowRaw := strings.ToLower(raw)
		var f float64
		var err error
		nestedRandom := strings.Contains(lowRaw, "random(")
		if nestedRandom {
			resolved := ResolveRandom(cs, prop, raw)
			f, err = strconv.ParseFloat(strings.TrimSpace(resolved), 64)
		} else if strings.Contains(lowRaw, "calc(") {
			f, _, err = calc(nil, "calc("+raw+")")
		} else {
			f, err = strconv.ParseFloat(raw, 64)
		}
		if err != nil {
			return "", false
		}
		if f < 0 {
			f = 0
		}
		if !nestedRandom {
			if f > 1 {
				return "", false
			}
			if f == 1 {
				f = math.Nextafter(1, 0)
			}
		}
		key.fixed = &f
		args = args[1:]
	} else {
		first := evalRandomBound(args[0])
		if _, _, numeric := numberUnit(first); !numeric {
			if k, ok := parseRandomKey(args[0]); ok {
				key = k
				args = args[1:]
			} else {
				k, remainder, ok := splitRandomKeyArgument(args[0])
				if !ok {
					return "", false
				}
				key = k
				args = append([]string{remainder}, args[1:]...)
			}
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
	catMin, catMax := ifUnitCategory(minU), ifUnitCategory(maxU)
	if catMin == "" {
		catMin = catMax
	}
	if catMax == "" {
		catMax = catMin
	}
	if catMin != catMax && !((catMin == "length" && catMax == "%") || (catMin == "%" && catMax == "length")) {
		return "", false
	}
	if minU == "" {
		minU = maxU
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
	if prop == "margin" && maxV == 100000 {
		log.Printf("DBG rand margin key=%q start=%d", cacheKeyString(key, cs, prop, *randomIndex), *randomIndex)
	}
	if key.fixed != nil {
		base = *key.fixed
	} else {
		base = randomHash(cacheKeyString(key, cs, prop, *randomIndex))
	}
	*randomIndex = *randomIndex + 1
	if strings.EqualFold(prop, "translate") && minU == "%" && maxU == "%" {
		argsOut := []string{"fixed " + strconv.FormatFloat(base, 'g', -1, 64), minStr, maxStr}
		if stepStr != "" {
			argsOut = append(argsOut, stepStr)
		}
		return "random(" + strings.Join(argsOut, ", ") + ")", true
	}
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
	if prop == "margin" && maxV == 100000 {
		log.Printf("DBG rand margin value=%g", v)
	}
	return fmt.Sprintf("%g%s", v, minU), true
}

// ResolveRandom replaces random() functions with deterministic cached values.
func ResolveRandom(cs *Map, prop, v string) string {
	return ResolveRandomFrom(cs, prop, 0, v)
}

// ResolveRandomFrom is ResolveRandom with an initial property value index.
func ResolveRandomFrom(cs *Map, prop string, startIndex int, v string) string {
	index := startIndex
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
		if strings.HasPrefix(strings.ToLower(strings.TrimSpace(repl)), "random(") {
			return v[:idx] + repl + ResolveRandomFrom(cs, prop, index, v[end+1:])
		}
		v = v[:idx] + repl + v[end+1:]
	}
}

// ValidRandomPropertyValue validates random() function syntax and whether its
// result type is allowed for the given property.
func ValidRandomPropertyValue(prop, value string) bool {
	if prop == "color" && strings.Contains(strings.ToLower(value), "from ") {
		return true
	}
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
	if strings.HasPrefix(strings.ToLower(strings.TrimSpace(args[0])), "fixed ") {
		raw := strings.TrimSpace(args[0][len("fixed "):])
		lowRaw := strings.ToLower(raw)
		if strings.Contains(lowRaw, "random(") || strings.Contains(lowRaw, "calc(") {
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
			if _, ok := parseRandomKey(args[0]); ok {
				args = args[1:]
			} else {
				k, remainder, ok := splitRandomKeyArgument(args[0])
				if !ok || (k.shared && k.name == "") {
					// An anonymous element-shared key must be separated from its
					// bounds by a comma.
					return false
				}
				args = append([]string{remainder}, args[1:]...)
			}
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
	catMin, catMax := ifUnitCategory(minU), ifUnitCategory(maxU)
	if minU == "" {
		catMin = ""
	}
	if maxU == "" {
		catMax = ""
	}
	if catMin == "" {
		catMin = catMax
	}
	if catMax == "" {
		catMax = catMin
	}
	compatible := catMin == catMax
	if !compatible {
		lr := (catMin == "length" && catMax == "%") || (catMin == "%" && catMax == "length")
		if !lr {
			return false
		}
	}
	if len(args) == 3 {
		sv, su, ok := parseRandomNumber(evalRandomBound(args[2]))
		if !ok {
			return false
		}
		if su != "" && ifUnitCategory(su) != catMin {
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

func canonicalRandomBound(v string) string {
	v = strings.TrimSpace(v)
	if f, u, ok := numberUnit(v); ok {
		switch u {
		case "turn":
			return strconv.FormatFloat(f*360, 'g', -1, 64) + "deg"
		case "rad":
			return strconv.FormatFloat(f*180/math.Pi, 'g', -1, 64) + "deg"
		case "grad":
			return strconv.FormatFloat(f*0.9, 'g', -1, 64) + "deg"
		case "ms":
			return strconv.FormatFloat(f/1000, 'g', -1, 64) + "s"
		}
	}
	// Preserve compound expressions that already contain functions.
	if strings.ContainsAny(v, "()") {
		return v
	}
	fields := strings.Fields(v)
	if len(fields) == 3 && (fields[1] == "*" || fields[1] == "/") {
		a, au, oka := numberUnit(fields[0])
		b, bu, okb := numberUnit(fields[2])
		if oka && okb {
			if fields[1] == "*" {
				if au == "" && bu != "" {
					return strconv.FormatFloat(a*b, 'g', -1, 64) + bu
				}
				if bu == "" && au != "" {
					return strconv.FormatFloat(a*b, 'g', -1, 64) + au
				}
			} else if bu == "" && b != 0 && au != "" {
				return strconv.FormatFloat(a/b, 'g', -1, 64) + au
			}
		}
	}
	return v
}

// CanonicalizeRandomValue serializes random() functions for inline style.
func CanonicalizeRandomValue(value string) string {
	low := strings.ToLower(value)
	var out strings.Builder
	for {
		idx := strings.Index(low, "random(")
		if idx < 0 {
			out.WriteString(value)
			break
		}
		out.WriteString(value[:idx])
		depth, end := 0, -1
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
			out.WriteString(value[idx:])
			break
		}
		args := splitRandomArgs(value[idx+len("random(") : end])
		if len(args) == 0 {
			out.WriteString(value[idx : end+1])
			value = value[end+1:]
			low = strings.ToLower(value)
			continue
		}
		var keyParts []string
		first := strings.TrimSpace(args[0])
		if fields := strings.Fields(strings.ToLower(first)); len(fields) > 0 && fields[0] == "fixed" {
			raw := strings.TrimSpace(first[len("fixed "):])
			if strings.Contains(strings.ToLower(raw), "calc(") {
				if f, _, err := calc(nil, raw); err == nil {
					first = "fixed calc(" + strconv.FormatFloat(f, 'g', -1, 64) + ")"
				}
			}
			args[0] = first
		} else if _, _, numeric := numberUnit(evalRandomBound(first)); !numeric {
			fields := strings.Fields(first)
			name := ""
			shared := false
			hasKey := false
			for _, f := range fields {
				lf := strings.ToLower(f)
				if strings.HasPrefix(f, "--") || strings.HasPrefix(lf, "ua-") {
					name = f
					hasKey = true
				} else if lf == "element-shared" || lf == "element-scoped" {
					shared = lf == "element-shared"
					hasKey = true
				} else if lf == "auto" {
					hasKey = true
				}
			}
			if hasKey {
				if name != "" {
					keyParts = append(keyParts, name)
				}
				if shared {
					keyParts = append(keyParts, "element-shared")
				}
				if len(keyParts) > 0 {
					args[0] = strings.Join(keyParts, " ")
				} else {
					args = args[1:]
				}
			}
		}
		if len(args) >= 2 {
			args[0] = canonicalRandomBound(args[0])
			args[1] = canonicalRandomBound(args[1])
			if len(args) >= 3 {
				args[2] = canonicalRandomBound(args[2])
			}
		}
		out.WriteString("random(")
		out.WriteString(strings.Join(args, ", "))
		out.WriteString(")")
		value = value[end+1:]
		low = strings.ToLower(value)
	}
	return out.String()
}

var reRelativeColorChannel = regexp.MustCompile(`\b[rgb]\b`)

// SubstituteRelativeColorRandom resolves channel references inside random()
// bounds in a relative color, e.g. random(g + 51, g).
func SubstituteRelativeColorRandom(cs *Map, v string) string {
	low := strings.ToLower(v)
	fi := strings.Index(low, "from ")
	if fi < 0 {
		return v
	}
	rest := v[fi+5:]
	end := strings.IndexAny(rest, " \t\r\n")
	if end < 0 {
		return v
	}
	source := strings.TrimSpace(rest[:end])
	r, g, b, ok := colorChannelRGBA(cs, source)
	if !ok {
		return v
	}
	env := map[string]float64{"r": float64(r), "g": float64(g), "b": float64(b)}
	out := v
	for off := 0; ; {
		li := strings.ToLower(out)
		idx := strings.Index(li[off:], "random(")
		if idx < 0 {
			break
		}
		idx += off
		depth := 0
		e := -1
		for i := idx + len("random("); i < len(out); i++ {
			switch out[i] {
			case '(':
				depth++
			case ')':
				if depth == 0 {
					e = i
				} else {
					depth--
				}
			}
			if e >= 0 {
				break
			}
		}
		if e < 0 {
			break
		}
		body := out[idx+len("random(") : e]
		body = reRelativeColorChannel.ReplaceAllStringFunc(body, func(tok string) string {
			return strconv.FormatFloat(env[strings.ToLower(tok)], 'g', -1, 64)
		})
		out = out[:idx+len("random(")] + body + out[e:]
		off = idx + len("random(") + len(body) + 1
	}
	return out
}
