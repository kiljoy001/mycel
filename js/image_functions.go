package js

import (
	"strconv"
	"strings"
)

func quotedStrings(s string) ([]string, bool) {
	var out []string
	for i := 0; i < len(s); {
		if strings.ContainsRune(" \t\r\n", rune(s[i])) {
			i++
			continue
		}
		if s[i] != '"' && s[i] != '\'' {
			return nil, false
		}
		q := s[i]
		start := i
		i++
		for i < len(s) {
			if s[i] == '\\' {
				i += 2
				continue
			}
			if s[i] == q {
				i++
				break
			}
			i++
		}
		if i > len(s) || s[i-1] != q {
			return nil, false
		}
		v, err := strconv.Unquote(s[start:i])
		if err != nil {
			v = strings.Trim(s[start:i], "\"'")
		}
		out = append(out, v)
	}
	return out, true
}

func canonicalizeImageFunction(v string) string {
	v = strings.TrimSpace(v)
	low := strings.ToLower(v)
	for _, fn := range []string{"image-set", "src", "image"} {
		prefix := fn + "("
		if !strings.HasPrefix(low, prefix) || !strings.HasSuffix(v, ")") {
			continue
		}
		inner := strings.TrimSpace(v[len(prefix) : len(v)-1])
		if fn == "src" && strings.HasPrefix(strings.ToLower(inner), "string(") && strings.HasSuffix(inner, ")") {
			strs, ok := quotedStrings(strings.TrimSpace(inner[len("string(") : len(inner)-1]))
			if !ok {
				return v
			}
			return "src(url(" + strconv.Quote(strings.Join(strs, "")) + "))"
		}
		strs, ok := quotedStrings(inner)
		if !ok || len(strs) != 1 {
			return v
		}
		u := "url(" + strconv.Quote(strs[0]) + ")"
		switch fn {
		case "image-set":
			return "image-set(" + u + " 1dppx)"
		default:
			return fn + "(" + u + ")"
		}
	}
	return v
}
