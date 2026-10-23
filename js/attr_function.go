package js

import (
	"strings"

	"github.com/psilva261/mycel/nodes"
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
