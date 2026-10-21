package style

import "strings"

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
		v = v[:idx] + chosen + v[end+1:]
	}
}

func (cs Map) ifCondition(cond string) bool {
	c := strings.TrimSpace(cond)
	low := strings.ToLower(c)
	if strings.HasPrefix(low, "not ") {
		return !cs.ifCondition(c[4:])
	}
	if strings.HasPrefix(low, "style(") && strings.HasSuffix(c, ")") {
		inner := strings.TrimSpace(c[len("style(") : len(c)-1])
		name, expected, hasExpected := splitIfCondition(inner)
		if name == "" {
			name = inner
		}
		actual := strings.TrimSpace(cs.RawCss(name))
		if actual == "" {
			actual = strings.TrimSpace(cs.ResolveVars(cs.RawCss(name)))
		}
		if !hasExpected {
			return actual != "" && !strings.EqualFold(actual, "initial")
		}
		expected = strings.TrimSpace(expected)
		if strings.EqualFold(expected, "initial") && actual == "" {
			return true
		}
		return strings.EqualFold(strings.TrimSpace(actual), expected)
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
