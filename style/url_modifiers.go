package style

import "strings"

var urlModifierNames = []string{"cross-origin", "integrity", "referrer-policy"}

// CanonicalURLRequestModifiers validates and canonicalizes the request
// modifiers attached to a url() value. It returns ok=false for malformed
// modifier syntax.
func CanonicalURLRequestModifiers(v string) (string, bool) {
	orig := strings.TrimSpace(v)
	low := strings.ToLower(orig)
	if !strings.HasPrefix(low, "url(") {
		for _, name := range urlModifierNames {
			if strings.Contains(low, name+"(") {
				return "", false
			}
		}
		if strings.Contains(low, "crossorigin(") || strings.Contains(low, "referrerpolicy(") {
			return "", false
		}
		return orig, true
	}
	i := len("url(")
	skipWS := func() {
		for i < len(orig) && (orig[i] == ' ' || orig[i] == '\t' || orig[i] == '\r' || orig[i] == '\n') {
			i++
		}
	}
	readString := func() (string, bool) {
		if i >= len(orig) || (orig[i] != '"' && orig[i] != '\'') {
			return "", false
		}
		q := orig[i]
		start := i
		i++
		for i < len(orig) {
			if orig[i] == '\\' {
				i += 2
				continue
			}
			if orig[i] == q {
				i++
				return orig[start:i], true
			}
			i++
		}
		return "", false
	}
	skipWS()
	urlToken := ""
	if i < len(orig) && (orig[i] == '"' || orig[i] == '\'') {
		var ok bool
		urlToken, ok = readString()
		if !ok {
			return "", false
		}
	} else {
		start := i
		for i < len(orig) && orig[i] != ')' && !strings.ContainsRune(" \t\r\n", rune(orig[i])) {
			i++
		}
		urlToken = orig[start:i]
	}
	if urlToken == "" {
		return "", false
	}
	found := map[string]string{}
	for {
		skipWS()
		if i >= len(orig) {
			return "", false
		}
		if orig[i] == ')' {
			i++
			break
		}
		start := i
		for i < len(orig) && orig[i] != '(' && orig[i] != ')' && !strings.ContainsRune(" \t\r\n", rune(orig[i])) {
			i++
		}
		name := strings.ToLower(orig[start:i])
		if name == "" || i >= len(orig) || orig[i] != '(' {
			return "", false
		}
		if _, dup := found[name]; dup {
			return "", false
		}
		i++
		argStart := i
		depth := 1
		quote := byte(0)
		for i < len(orig) {
			c := orig[i]
			if quote != 0 {
				if c == '\\' {
					i += 2
					continue
				}
				if c == quote {
					quote = 0
				}
				i++
				continue
			}
			if c == '"' || c == '\'' {
				quote = c
				i++
				continue
			}
			if c == '(' {
				depth++
			} else if c == ')' {
				depth--
				if depth == 0 {
					break
				}
			}
			i++
		}
		if i >= len(orig) || orig[i] != ')' {
			return "", false
		}
		arg := orig[argStart:i]
		i++
		switch name {
		case "cross-origin":
			a := strings.TrimSpace(arg)
			if a != "anonymous" && a != "use-credentials" {
				return "", false
			}
			found[name] = a
		case "integrity":
			a := strings.TrimSpace(arg)
			if len(a) < 2 || (a[0] != '"' && a[0] != '\'') || a[len(a)-1] != a[0] {
				return "", false
			}
			found[name] = a
		case "referrer-policy":
			a := strings.TrimSpace(arg)
			switch a {
			case "no-referrer", "no-referrer-when-downgrade", "same-origin", "origin",
				"strict-origin", "origin-when-cross-origin", "strict-origin-when-cross-origin", "unsafe-url":
				found[name] = a
			default:
				return "", false
			}
		default:
			return "", false
		}
	}
	if i != len(orig) {
		return "", false
	}
	var sb strings.Builder
	sb.WriteString("url(")
	sb.WriteString(urlToken)
	for _, name := range urlModifierNames {
		if arg, ok := found[name]; ok {
			sb.WriteString(" ")
			sb.WriteString(name)
			sb.WriteString("(")
			sb.WriteString(arg)
			sb.WriteString(")")
		}
	}
	sb.WriteString(")")
	return sb.String(), true
}

func ContainsURLRequestModifier(v string) bool {
	low := strings.ToLower(v)
	for _, name := range urlModifierNames {
		if strings.Contains(low, name+"(") {
			return true
		}
	}
	return strings.Contains(low, "crossorigin(") || strings.Contains(low, "referrerpolicy(")
}
