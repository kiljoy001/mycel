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

// CanonicalizeSingleMinMax canonicalizes min()/max() for inline and computed
// serialization.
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
	if inner == "" {
		return value, false
	}
	parts := splitTopLevelArgs(inner)
	if len(parts) == 0 {
		return value, false
	}
	args := make([]string, 0, len(parts))
	for _, part := range parts {
		if strings.TrimSpace(part) == "" {
			return value, false
		}
		args = append(args, canonicalSingleMinMaxArg(cs, part, computed))
	}
	if len(args) == 1 {
		arg := args[0]
		if computed && !strings.ContainsAny(arg, " +-*/%") {
			if f, unit, err := ParseLength(cs, arg); err == nil && unit != "%" {
				return strconv.FormatFloat(f, 'g', -1, 64) + unit, true
			}
		}
		return "calc(" + arg + ")", true
	}
	allComparable := true
	var unit string
	vals := make([]float64, 0, len(args))
	for i, arg := range args {
		f, u, ok := numberUnit(arg)
		if !ok || u == "%" || strings.ContainsAny(arg, " +-*/") {
			allComparable = false
			break
		}
		switch u {
		case "px", "em", "rem", "ex", "ch", "vw", "vh", "vmin", "vmax", "vi", "vb", "cm", "mm", "q", "in", "pt", "pc", "s", "ms", "deg", "rad", "turn", "":
		default:
			return value, false
		}
		if i == 0 {
			unit = u
		} else if u != unit {
			allComparable = false
			break
		}
		vals = append(vals, f)
	}
	if allComparable && len(vals) == len(args) {
		best := vals[0]
		for _, n := range vals[1:] {
			if (name == "min" && n < best) || (name == "max" && n > best) {
				best = n
			}
		}
		res := strconv.FormatFloat(best, 'g', -1, 64) + unit
		if computed {
			return res, true
		}
		return "calc(" + res + ")", true
	}
	return name + "(" + strings.Join(args, ", ") + ")", true
}
