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
		if strings.HasPrefix(p, "<") || strings.HasSuffix(p, ">") {
			if !strings.HasPrefix(p, "<") || !strings.HasSuffix(p, ">") {
				return nil, false
			}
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
			if _, _, err := cssmodel.ParseLength(nil, v); err == nil {
				return !strings.ContainsAny(v, "abcdefghijklmnopqrstuvwxyz%")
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
			return strings.HasSuffix(strings.ToLower(strings.TrimSpace(v)), "ms") || strings.HasSuffix(strings.ToLower(strings.TrimSpace(v)), "s")
		case "resolution":
			lv := strings.ToLower(strings.TrimSpace(v))
			return strings.HasSuffix(lv, "dpi") || strings.HasSuffix(lv, "dpcm") || strings.HasSuffix(lv, "dppx")
		}
		return false
	}
	if strings.ContainsAny(a, "<>\"'+!") {
		return false
	}
	return strings.EqualFold(a, strings.TrimSpace(v))
}

func attrTypeValid(typeArg, v string) bool {
	alts, ok := attrAlternatives(typeArg)
	if !ok {
		return false
	}
	for _, a := range alts {
		if attrTypeMatches(a, v) {
			return true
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
		unit := ""
		typeArg := ""
		rawString := false
		for _, f := range fields[1:] {
			lf := strings.ToLower(f)
			if strings.HasPrefix(lf, "type(") && strings.HasSuffix(f, ")") {
				typeArg = strings.TrimSpace(f[len("type(") : len(f)-1])
			} else if lf == "raw-string" {
				rawString = true
			} else if f != "" {
				unit = f
			}
		}
		_ = spec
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
			attrVal = strings.TrimSpace(attrVal) + unit
		}
		if typeArg != "" {
			if attrPresent {
				if !attrTypeValid(typeArg, strings.TrimSpace(attrVal)) {
					if fallback != "" && attrTypeValid(typeArg, fallback) {
						attrVal = fallback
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
