package js

import (
	"strconv"
	"strings"

	"github.com/psilva261/mycel/nodes"
	cssmodel "github.com/psilva261/mycel/style"
)

func splitAttrArgs(s string) []string {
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
				out = append(out, s[start:i])
				start = i + 1
			}
		}
	}
	out = append(out, s[start:])
	return out
}

func attrCallIndex(s string) int {
	var quote byte
	low := strings.ToLower(s)
	for i := 0; i+5 <= len(s); i++ {
		c := s[i]
		if quote != 0 {
			if c == quote {
				quote = 0
			}
			continue
		}
		if c == '\'' || c == '"' {
			quote = c
			continue
		}
		if strings.HasPrefix(low[i:], "attr(") {
			return i
		}
	}
	return -1
}

func attrAlternatives(typeArg string) ([]string, bool) {
	t := strings.TrimSpace(typeArg)
	if t == "*" {
		return []string{"*"}, true
	}
	parts := strings.Split(t, "|")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" {
			return nil, false
		}
		plus := strings.HasSuffix(p, "+")
		base := strings.TrimSuffix(p, "+")
		if strings.HasPrefix(base, "<") || strings.HasSuffix(base, ">") {
			if !strings.HasPrefix(base, "<") || !strings.HasSuffix(base, ">") {
				return nil, false
			}
		}
		if plus {
			p = base + "+"
		}
		out = append(out, p)
	}
	return out, true
}

func attrIdentValid(v string) bool {
	v = strings.TrimSpace(v)
	if v == "" || strings.ContainsAny(v, "\"' \t\r\n()") {
		return false
	}
	switch strings.ToLower(v) {
	case "initial", "inherit", "unset", "revert", "revert-layer", "default":
		return false
	}
	return true
}

func attrTypeMatches(alt, v string) bool {
	a := strings.ToLower(strings.TrimSpace(alt))
	if a == "*" {
		return true
	}
	if strings.HasPrefix(a, "<") && strings.HasSuffix(a, ">") {
		typ := strings.TrimSpace(a[1 : len(a)-1])
		switch typ {
		case "string":
			return true
		case "custom-ident", "ident":
			return attrIdentValid(v)
		case "number":
			if strings.Contains(strings.ToLower(v), "calc(") {
				if f, unit, err := cssmodel.ParseLength(nil, v); err == nil && unit == "" && f == f {
					return true
				}
			}
			_, err := strconv.ParseFloat(strings.TrimSpace(v), 64)
			return err == nil
		case "integer":
			_, err := strconv.Atoi(strings.TrimSpace(v))
			return err == nil
		case "length":
			f, unit, err := cssmodel.ParseLength(nil, v)
			_ = f
			if err != nil || unit == "%" || unit == "" {
				return false
			}
			switch unit {
			case "px", "em", "rem", "ex", "ch", "cap", "ic", "lh", "rlh", "vw", "vh", "vi", "vb", "vmin", "vmax", "cm", "mm", "q", "in", "pt", "pc", "cqw", "cqh", "cqi", "cqb", "cqmin", "cqmax":
				return true
			}
			return false
		case "percentage":
			return strings.HasSuffix(strings.TrimSpace(v), "%")
		case "length-percentage":
			if strings.HasSuffix(strings.TrimSpace(v), "%") {
				return true
			}
			return attrTypeMatches("<length>", v)
		case "color":
			return cssmodel.ValidColor(v)
		case "angle":
			for _, u := range []string{"deg", "grad", "rad", "turn"} {
				if strings.HasSuffix(strings.ToLower(strings.TrimSpace(v)), u) {
					return true
				}
			}
			return false
		case "time":
			lv := strings.ToLower(strings.TrimSpace(v))
			if strings.ContainsAny(lv, " \t\r\n") {
				return false
			}
			if strings.HasSuffix(lv, "ms") {
				_, err := strconv.ParseFloat(strings.TrimSuffix(lv, "ms"), 64)
				return err == nil
			}
			if strings.HasSuffix(lv, "s") {
				_, err := strconv.ParseFloat(strings.TrimSuffix(lv, "s"), 64)
				return err == nil
			}
			return false
		case "resolution":
			lv := strings.ToLower(strings.TrimSpace(v))
			return strings.HasSuffix(lv, "dpi") || strings.HasSuffix(lv, "dpcm") || strings.HasSuffix(lv, "dppx")
		case "url":
			return strings.HasPrefix(strings.ToLower(strings.TrimSpace(v)), "url(")
		case "image":
			return true
		case "frequency":
			lv := strings.ToLower(strings.TrimSpace(v))
			return strings.HasSuffix(lv, "hz") || strings.HasSuffix(lv, "khz")
		}
		if strings.HasSuffix(typ, "+") {
			return attrTypeMatches("<"+strings.TrimSuffix(typ, "+")+">", v)
		}
		return false
	}
	if strings.ContainsAny(a, "<>\"'+!") {
		return false
	}
	return strings.EqualFold(a, strings.TrimSpace(v))
}

func attrTypeValid(typeArg, v string) bool {
	if strings.Contains(typeArg, "< ") || strings.Contains(typeArg, " >") || strings.ContainsAny(typeArg, "()") {
		return false
	}
	trimmedType := strings.TrimSpace(typeArg)
	if len(trimmedType) >= 2 && ((trimmedType[0] == '"' && trimmedType[len(trimmedType)-1] == '"') || (trimmedType[0] == '\'' && trimmedType[len(trimmedType)-1] == '\'')) {
		trimmedType = strings.TrimSpace(trimmedType[1 : len(trimmedType)-1])
		if strings.Contains(strings.ToLower(trimmedType), "<invalid>") {
			return false
		}
		typeArg = trimmedType
	}
	alts, ok := attrAlternatives(typeArg)
	if !ok {
		return false
	}
	for _, a := range alts {
		if attrTypeMatches(a, v) {
			return true
		}
		trimmed := strings.TrimSpace(a)
		if !strings.HasPrefix(trimmed, "<") && !strings.HasSuffix(trimmed, ">") {
			if strings.Contains(typeArg, "|") {
				return true
			}
			continue
		}
	}
	return false
}

func (js *JS) resolveAttrFunction(n *nodes.Node, prop, value string) (string, bool) {
	if n == nil || !strings.Contains(strings.ToLower(value), "attr(") {
		return value, true
	}
	res := value
	iterations := 0
	fallbackFromAttr := false
	for {
		iterations++
		if iterations > 64 || len(res) > 1<<20 {
			return "", false
		}
		idx := attrCallIndex(res)
		if idx < 0 {
			break
		}
		depth := 0
		end := -1
		for i := idx + 5; i < len(res); i++ {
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
			return "", false
		}
		body := res[idx+5 : end]
		args := splitAttrArgs(body)
		name := strings.TrimSpace(args[0])
		if name == "" {
			return "", false
		}
		fallback := ""
		if len(args) > 1 {
			fallback = strings.TrimSpace(args[1])
		}
		spec := name
		fields := strings.Fields(name)
		attrName := fields[0]
		rest := strings.TrimSpace(name[len(attrName):])
		unit := ""
		typeArg := ""
		rawString := false
		stringMissing := false
		if i := strings.Index(strings.ToLower(rest), "type("); i >= 0 {
			depth := 0
			end := -1
			for j := i + len("type("); j < len(rest); j++ {
				if rest[j] == '(' {
					depth++
				} else if rest[j] == ')' {
					if depth == 0 {
						end = j
						break
					}
					depth--
				}
			}
			if end >= 0 {
				typeArg = strings.TrimSpace(rest[i+len("type(") : end])
				rest = strings.TrimSpace(rest[:i] + " " + rest[end+1:])
			}
		}
		for _, f := range strings.Fields(rest) {
			if strings.EqualFold(f, "raw-string") {
				rawString = true
			} else if strings.EqualFold(f, "string") {
				if n.HasAttr(attrName) {
					return "", false
				}
				stringMissing = true
			} else if strings.HasPrefix(f, "<") {
				return "", false
			} else if f != "" {
				unit = f
			}
		}

		_ = spec
		attrQuotedContext := strings.HasPrefix(prop, "--") && (strings.Contains(strings.ToLower(value), "image-set(") || strings.Contains(strings.ToLower(value), "src(") || strings.Contains(strings.ToLower(value), "image(") || strings.Contains(strings.ToLower(value), "string(") || strings.Contains(strings.ToLower(value), "url("))
		attrPresent := n.HasAttr(attrName)
		attrVal := ""
		if attrPresent {
			attrVal = n.Attr(attrName)
		}
		if !attrPresent {
			if fallback != "" {
				attrVal = fallback
			} else {
				attrVal = ""
			}
		} else if unit != "" {
			if strings.EqualFold(unit, "number") {
				if _, err := strconv.ParseFloat(strings.TrimSpace(attrVal), 64); err != nil {
					attrVal = ""
				}
			} else if _, err := strconv.ParseFloat(strings.TrimSpace(attrVal), 64); err != nil {
				if fallback != "" {
					attrVal = fallback
				} else {
					attrVal = ""
				}
			} else {
				attrVal = strings.TrimSpace(attrVal) + unit
			}
		}
		substitutionInvalid := false
		if attrPresent {
			if containsUnquotedCSSFunction(attrVal, "var(") {
				attrVal = n.Map.ResolveVars(attrVal)
			}
			if containsUnquotedCSSFunction(attrVal, "var(") || containsUnquotedCSSFunction(attrVal, "attr(") {
				substitutionInvalid = true
			}
		}
		if attrPresent && typeArg != "" && strings.HasPrefix(strings.ToLower(strings.TrimSpace(attrVal)), "attr(") && !containsUnquotedCSSFunction(attrVal, "attr(") {
			substitutionInvalid = true
		}
		if attrPresent && substitutionInvalid {
			if fallback != "" {
				attrVal = fallback
				if strings.HasPrefix(strings.ToLower(strings.TrimSpace(fallback)), "attr(") {
					fallbackFromAttr = true
				}
				substitutionInvalid = false
			} else {
				return "", false
			}
		}
		if typeArg != "" {
			if attrPresent {
				if !attrTypeValid(typeArg, strings.TrimSpace(attrVal)) {
					if fallback != "" {
						attrVal = fallback
					} else if substitutionInvalid {
						attrVal = ""
					} else {
						return "", false
					}
				}
			} else if fallback != "" {
				if !attrTypeValid(typeArg, fallback) {
					return "", false
				}
				attrVal = fallback
			} else {
				return "", false
			}
		}
		if typeArg == "" && !attrPresent && fallback == "" && !rawString && !stringMissing {
			attrVal = "\"\""
		}
		if typeArg == "" && attrQuotedContext && attrVal != "" && !strings.HasPrefix(attrVal, "\"") && !strings.HasPrefix(attrVal, "'") {
			attrVal = strconv.Quote(attrVal)
		}
		if strings.EqualFold(strings.TrimSpace(typeArg), "<url>") {
			lv := strings.ToLower(strings.TrimSpace(attrVal))
			if strings.HasPrefix(lv, "url(") && strings.HasSuffix(lv, ")") {
				inner := strings.TrimSpace(attrVal[4 : len(attrVal)-1])
				if !strings.HasPrefix(inner, "\"") && !strings.HasPrefix(inner, "'") {
					attrVal = "url(" + strconv.Quote(inner) + ")"
				}
			}
		}
		if fallbackFromAttr && isBareCSSIdent(attrVal) {
			attrVal = strconv.Quote(attrVal)
		}
		if strings.HasPrefix(typeArg, "<") {
			typ := strings.ToLower(strings.TrimSuffix(strings.TrimPrefix(typeArg, "<"), ">"))
			if typ == "string" && prop == "content" {
				if !strings.HasPrefix(attrVal, "\"") && !strings.HasPrefix(attrVal, "'") {
					attrVal = "\"" + attrVal + "\""
				}
			}
		} else if prop == "content" || rawString {
			if !strings.HasPrefix(attrVal, "\"") && !strings.HasPrefix(attrVal, "'") {
				attrVal = "\"" + attrVal + "\""
			}
		}
		res = res[:idx] + attrVal + res[end+1:]
	}
	return res, true
}

func attrValueReferencesCustomProperty(n *nodes.Node, v string, seen map[string]bool) bool {
	if n == nil {
		return false
	}
	low := strings.ToLower(v)
	for off := 0; ; {
		idx := strings.Index(low[off:], "attr(")
		if idx < 0 {
			return false
		}
		idx += off
		end := attrParenEnd(v, idx+len("attr")-1)
		if end < 0 {
			return false
		}
		body := strings.TrimSpace(v[idx+len("attr(") : end])
		fields := strings.Fields(body)
		if len(fields) > 0 {
			name := fields[0]
			if !seen[name] {
				seen[name] = true
				av := n.Attr(name)
				if strings.Contains(strings.ToLower(av), "var(--") || attrValueReferencesCustomProperty(n, av, seen) {
					return true
				}
			}
		}
		off = end
	}
}

func attrParenEnd(s string, open int) int {
	depth := 0
	for i := open; i < len(s); i++ {
		switch s[i] {
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

func attrValueReferencesProperty(n *nodes.Node, v, prop string, seen map[string]bool) bool {
	if n == nil || prop == "" {
		return false
	}
	low := strings.ToLower(v)
	prop = strings.ToLower(strings.TrimSpace(prop))
	for off := 0; ; {
		idx := strings.Index(low[off:], "attr(")
		if idx < 0 {
			return false
		}
		idx += off
		end := attrParenEnd(v, idx+len("attr")-1)
		if end < 0 {
			return false
		}
		body := strings.TrimSpace(v[idx+len("attr(") : end])
		fields := strings.Fields(body)
		if len(fields) > 0 {
			name := fields[0]
			if !seen[name] {
				seen[name] = true
				av := strings.ToLower(n.Attr(name))
				for _, sep := range []string{")", ",", " "} {
					if strings.Contains(av, "var("+prop+sep) {
						return true
					}
				}
				if attrValueReferencesProperty(n, av, prop, seen) {
					return true
				}
			}
		}
		off = end
	}
}

func isBareCSSIdent(v string) bool {
	v = strings.TrimSpace(v)
	if v == "" {
		return false
	}
	for i, r := range v {
		if r == '-' || r == '_' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || (i > 0 && r >= '0' && r <= '9') {
			continue
		}
		return false
	}
	return true
}

func containsUnquotedCSSFunction(v, fn string) bool {
	low := strings.ToLower(v)
	inQuote := byte(0)
	for i := 0; i < len(v); i++ {
		if inQuote != 0 {
			if v[i] == '\\' {
				i++
				continue
			}
			if v[i] == inQuote {
				inQuote = 0
			}
			continue
		}
		if v[i] == '\'' || v[i] == '"' {
			inQuote = v[i]
			continue
		}
		if strings.HasPrefix(low[i:], fn) {
			if attrParenEnd(v, i+len(fn)-1) >= 0 {
				return true
			}
		}
	}
	return false
}
