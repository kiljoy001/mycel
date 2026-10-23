package style

import (
	"math"
	"strconv"
	"strings"
)

func splitIfClauses(s string) []string {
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
		case ';':
			if depth == 0 {
				out = append(out, s[start:i])
				start = i + 1
			}
		}
	}
	out = append(out, s[start:])
	return out
}

func splitIfCondition(s string) (cond, val string, ok bool) {
	depth := 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '(':
			depth++
		case ')':
			if depth > 0 {
				depth--
			}
		case ':':
			if depth == 0 {
				return strings.TrimSpace(s[:i]), strings.TrimLeft(s[i+1:], " \t\r\n"), true
			}
		}
	}
	return "", "", false
}

func trimOuterParens(s string) string {
	for {
		s = strings.TrimSpace(s)
		if !strings.HasPrefix(s, "(") || !strings.HasSuffix(s, ")") {
			return s
		}
		depth := 0
		ok := true
		for i := 0; i < len(s); i++ {
			switch s[i] {
			case '(':
				depth++
			case ')':
				depth--
				if depth == 0 && i != len(s)-1 {
					ok = false
				}
			}
		}
		if !ok {
			return s
		}
		s = s[1 : len(s)-1]
	}
}

func splitTopLevelWord(s, word string) []string {
	var out []string
	depth := 0
	start := 0
	low := strings.ToLower(s)
	for i := 0; i+len(word) <= len(s); i++ {
		switch s[i] {
		case '(':
			depth++
		case ')':
			if depth > 0 {
				depth--
			}
		}
		if depth == 0 && low[i:i+len(word)] == word {
			out = append(out, strings.TrimSpace(s[start:i]))
			start = i + len(word)
			i += len(word) - 1
		}
	}
	if len(out) == 0 {
		return nil
	}
	out = append(out, strings.TrimSpace(s[start:]))
	return out
}

func (cs Map) customPropertyValue(name string) string {
	name = strings.TrimSpace(name)
	if d, ok := cs.Declarations[name]; ok {
		v := strings.TrimSpace(d.Val)
		if strings.EqualFold(v, "inherit") || strings.EqualFold(v, "unset") {
			if cs.DomTree != nil {
				if p, ok := cs.DomTree.Parent(); ok {
					return p.Style().customPropertyValue(name)
				}
			}
		}
		return v
	}
	if cs.DomTree != nil {
		if p, ok := cs.DomTree.Parent(); ok {
			if v := p.Style().customPropertyValue(name); v != "" {
				return v
			}
		}
	}
	return ""
}

func ifValueNumber(cs Map, v string) (float64, string, bool) {
	v = strings.TrimSpace(v)
	if strings.Contains(strings.ToLower(v), "calc(") || strings.ContainsAny(v, "+*/") {
		if f, _, err := calc(&cs, "calc("+v+")"); err == nil {
			return f, "", true
		}
	}
	if f, err := strconv.ParseFloat(v, 64); err == nil {
		return f, "", true
	}
	if f, unit, err := ParseLength(&cs, v); err == nil {
		switch unit {
		case "turn":
			f *= 360
		case "rad":
			f = f * 180 / math.Pi
		case "grad":
			f *= 0.9
		case "s":
			f *= 1000
		case "dppx":
			f *= 96
		case "dpcm":
			f *= 96 / 2.54
		}
		return f, unit, true
	}
	return 0, "", false
}

func ifValuesEqual(cs Map, a, b string) bool {
	a, b = strings.TrimSpace(a), strings.TrimSpace(b)
	if strings.EqualFold(a, b) {
		return true
	}
	if fa, ua, oka := ifValueNumber(cs, a); oka {
		if fb, ub, okb := ifValueNumber(cs, b); okb {
			_ = ua
			_ = ub
			return math.Abs(fa-fb) < 1e-9
		}
	}
	if ca := CanonicalizeColor(&cs, a); ca != a {
		if cb := CanonicalizeColor(&cs, b); cb != b {
			return strings.EqualFold(ca, cb)
		}
	}
	return false
}

func (cs Map) evalIfExpr(expr string) bool {
	e := trimOuterParens(expr)
	if e == "" {
		return false
	}
	low := strings.ToLower(e)
	if strings.HasPrefix(low, "not ") {
		return !cs.evalIfExpr(e[4:])
	}
	if parts := splitTopLevelWord(e, " or "); len(parts) > 1 {
		for _, p := range parts {
			if cs.evalIfExpr(p) {
				return true
			}
		}
		return false
	}
	if parts := splitTopLevelWord(e, " and "); len(parts) > 1 {
		for _, p := range parts {
			if !cs.evalIfExpr(p) {
				return false
			}
		}
		return true
	}
	if strings.HasPrefix(low, "style(") && strings.HasSuffix(e, ")") {
		inner := strings.TrimSpace(e[len("style(") : len(e)-1])
		if strings.HasPrefix(strings.ToLower(inner), "style(") || strings.HasPrefix(strings.ToLower(inner), "var(") {
			return false
		}
		return cs.evalIfExpr(inner)
	}
	if strings.HasPrefix(low, "media(") && strings.HasSuffix(e, ")") {
		ok, err := MatchQuery(strings.TrimSpace(e[len("media("):len(e)-1]), MediaValues)
		return err == nil && ok
	}
	if strings.HasPrefix(low, "supports(") && strings.HasSuffix(e, ")") {
		return true
	}
	// Custom property comparison.
	if strings.HasPrefix(e, "--") {
		depth := 0
		for i := 2; i < len(e); i++ {
			if e[i] == '(' {
				depth++
			} else if e[i] == ')' {
				depth--
			} else if e[i] == ':' && depth == 0 {
				name := strings.TrimSpace(e[:i])
				expected := strings.TrimSpace(e[i+1:])
				actual := cs.customPropertyValue(name)
				if strings.EqualFold(expected, "inherit") || strings.EqualFold(expected, "unset") {
					if cs.DomTree != nil {
						if p, ok := cs.DomTree.Parent(); ok {
							return actual != "" && actual == p.Style().customPropertyValue(name)
						}
					}
					return false
				}
				if strings.EqualFold(expected, "initial") && actual == "" {
					return true
				}
				if actual == "" {
					return false
				}
				return ifValuesEqual(cs, actual, expected)
			}
		}
		return cs.customPropertyValue(e) != ""
	}
	// Numeric/string comparisons.
	for _, op := range []string{">=", "<=", "!=", "=", ">", "<"} {
		if idx := strings.Index(e, op); idx > 0 {
			left := strings.TrimSpace(e[:idx])
			right := strings.TrimSpace(e[idx+len(op):])
			if fl, _, okl := ifValueNumber(cs, left); okl {
				if fr, _, okr := ifValueNumber(cs, right); okr {
					switch op {
					case ">":
						return fl > fr
					case "<":
						return fl < fr
					case ">=":
						return fl >= fr
					case "<=":
						return fl <= fr
					case "=":
						return math.Abs(fl-fr) < 1e-9
					case "!=":
						return math.Abs(fl-fr) >= 1e-9
					}
				}
			}
			if op == "=" {
				return ifValuesEqual(cs, left, right)
			}
			if op == "!=" {
				return !ifValuesEqual(cs, left, right)
			}
		}
	}
	return false
}

func (cs Map) resolveIfValue(v string) string {
	for {
		idx := strings.Index(strings.ToLower(v), "if(")
		if idx < 0 {
			return v
		}
		// Find the matching close paren.
		depth := 0
		end := -1
		for i := idx + 3; i < len(v); i++ {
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
		body := v[idx+3 : end]
		var chosen string
		for _, clause := range splitIfClauses(body) {
			cond, val, ok := splitIfCondition(clause)
			if !ok {
				continue
			}
			if strings.EqualFold(strings.TrimSpace(cond), "else") || cs.ifCondition(cond) {
				chosen = val
				break
			}
		}
		suffix := v[end+1:]
		insert := ""
		if chosen != "" && suffix != "" {
			last := chosen[len(chosen)-1]
			next := suffix[0]
			isIdent := func(c byte) bool {
				return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_' || c == '-'
			}
			if isIdent(last) && isIdent(next) {
				insert = "/**/"
			}
		}
		v = v[:idx] + chosen + insert + suffix
	}
}

func (cs Map) ifCondition(cond string) bool {
	c := strings.TrimSpace(cond)
	low := strings.ToLower(c)
	if strings.HasPrefix(low, "not ") {
		return !cs.ifCondition(c[4:])
	}
	if strings.HasPrefix(low, "style(") && strings.HasSuffix(c, ")") {
		return cs.evalIfExpr(c[len("style(") : len(c)-1])
	}
	if strings.HasPrefix(low, "media(") && strings.HasSuffix(c, ")") {
		q := strings.TrimSpace(c[len("media(") : len(c)-1])
		ok, err := MatchQuery(q, MediaValues)
		return err == nil && ok
	}
	if strings.HasPrefix(low, "supports(") && strings.HasSuffix(c, ")") {
		q := strings.TrimSpace(c[len("supports(") : len(c)-1])
		if colon := strings.Index(q, ":"); colon > 0 {
			return true
		}
		return true
	}
	return false
}
