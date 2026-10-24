package style

import (
	"regexp"
	"strconv"
	"strings"
)

var reMinMaxSingleRel = regexp.MustCompile(`-?(?:[0-9]+(?:\.[0-9]*)?|\.[0-9]+)(?:em|rem|ex|ch|cap|ic|lh|rlh|vw|vh|vmin|vmax|vi|vb|cm|mm|q|in|pt|pc)`)

func canonicalSingleMinMaxArg(cs *Map, arg string, computed bool) string {
	v := strings.TrimSpace(arg)
	if computed {
		v = reMinMaxSingleRel.ReplaceAllStringFunc(v, func(tok string) string {
			if f, unit, err := ParseLength(cs, tok); err == nil && unit != "%" {
				return strconv.FormatFloat(f, 'g', -1, 64) + "px"
			}
			return tok
		})
	}
	parts := strings.Split(v, " + ")
	if len(parts) == 2 {
		a, b := strings.TrimSpace(parts[0]), strings.TrimSpace(parts[1])
		if strings.HasSuffix(a, "px") && strings.HasSuffix(b, "%") {
			v = b + " + " + a
		}
	}
	return v
}

// CanonicalizeSingleMinMax handles the degenerate single-argument min()/max()
// forms. It returns ok=false if the value is not such a form.
func CanonicalizeSingleMinMax(cs *Map, value string, computed bool) (string, bool) {
	v := strings.TrimSpace(value)
	low := strings.ToLower(v)
	name := ""
	for _, n := range []string{"min", "max"} {
		if strings.HasPrefix(low, n+"(") && strings.HasSuffix(v, ")") {
			name = n
			break
		}
	}
	if name == "" {
		return value, false
	}
	inner := strings.TrimSpace(v[len(name)+1 : len(v)-1])
	if strings.Contains(inner, ",") || inner == "" {
		return value, false
	}
	arg := canonicalSingleMinMaxArg(cs, inner, computed)
	if computed {
		noOps := !strings.ContainsAny(arg, " +-*/%")
		if noOps {
			if f, unit, err := ParseLength(cs, arg); err == nil && unit != "%" {
				return strconv.FormatFloat(f, 'g', -1, 64) + unit, true
			}
		}
	}
	return "calc(" + arg + ")", true
}
