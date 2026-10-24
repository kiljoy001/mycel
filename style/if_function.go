package style

import (
	"math"
	"regexp"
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

func (cs Map) customStackHas(name string) bool {
	for _, n := range cs.CustomStack {
		if n == name {
			return true
		}
	}
	return false
}

func (cs Map) markCustomCycle() string {
	if cs.CustomCycle != nil {
		*cs.CustomCycle = true
	}
	return ""
}

func (cs Map) customPropertyValue(name string) string {
	name = strings.TrimSpace(name)
	if cs.customStackHas(name) {
		return cs.markCustomCycle()
	}
	if reg, ok := cs.Registered[name]; ok {
		return cs.registeredCustomPropertyValue(name, reg)
	}
	if reg, ok := JSRegisteredProperty(name); ok {
		return cs.registeredCustomPropertyValue(name, reg)
	}
	if d, ok := cs.Declarations[name]; ok {
		v := strings.TrimSpace(d.Val)
		if strings.EqualFold(v, "inherit") || strings.EqualFold(v, "unset") {
			if cs.DomTree != nil {
				if p, ok := cs.DomTree.Parent(); ok {
					return p.Style().customPropertyValue(name)
				}
			}
		}
		if cs.customValueDependsOnStack(v, map[string]bool{}) {
			return cs.markCustomCycle()
		}
		if strings.Contains(v, "var(") {
			v = cs.ResolveVars(v)
			if cs.CustomCycle != nil && *cs.CustomCycle {
				return ""
			}
		}
		v = cs.resolveCustomAttr(v)
		if strings.Contains(strings.ToLower(v), "if(") {
			v = cs.resolveIfValue(v)
			if cs.CustomCycle != nil && *cs.CustomCycle {
				return ""
			}
			v = cs.resolveCustomAttr(v)
		}
		if cs.customValueDependsOnStack(v, map[string]bool{}) {
			return cs.markCustomCycle()
		}
		lowv := strings.ToLower(v)
		if strings.Contains(lowv, "attr(") || strings.Contains(lowv, "var(") {
			// Unresolved substitutions indicate a local dependency cycle.
			return ""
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

func ifUnitCategory(unit string) string {
	switch strings.ToLower(strings.TrimSpace(unit)) {
	case "", "number":
		return ""
	case "%":
		return "%"
	case "deg", "grad", "rad", "turn":
		return "angle"
	case "s", "ms":
		return "time"
	case "hz", "khz":
		return "frequency"
	case "dpi", "dpcm", "dppx":
		return "resolution"
	default:
		return "length"
	}
}

func ifDimensionValue(v string) (float64, string, bool) {
	v = strings.ToLower(strings.TrimSpace(v))
	if v == "" {
		return 0, "", false
	}
	i := len(v)
	for i > 0 {
		c := v[i-1]
		if (c >= 'a' && c <= 'z') || c == '%' {
			i--
			continue
		}
		break
	}
	num, unit := strings.TrimSpace(v[:i]), v[i:]
	if num == "" || unit == "" {
		return 0, "", false
	}
	f, err := strconv.ParseFloat(num, 64)
	if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
		return 0, "", false
	}
	switch unit {
	case "turn":
		f *= 360
	case "grad":
		f *= 0.9
	case "rad":
		f = f * 180 / math.Pi
	case "s":
		f *= 1000
	case "khz":
		f *= 1000
	case "dppx":
		f *= 96
	case "dpcm":
		f *= 96 / 2.54
	}
	return f, ifUnitCategory(unit), true
}

func ifValueNumber(cs Map, v string) (float64, string, bool) {
	v = strings.TrimSpace(v)
	if isCSSWideKeyword(v) {
		return 0, "", false
	}
	low := strings.ToLower(v)
	if strings.Contains(low, "calc(") || strings.ContainsAny(v, "+*/") {
		if f, unit, err := ParseLength(&cs, v); err == nil {
			if cat := ifUnitCategory(unit); cat != "" {
				return f, cat, true
			}
		}
		if f, _, err := calc(&cs, "calc("+v+")"); err == nil {
			return f, "", true
		}
	}
	if f, err := strconv.ParseFloat(v, 64); err == nil {
		return f, "", true
	}
	if f, cat, ok := ifDimensionValue(v); ok {
		if cat == "length" {
			if pf, _, err := ParseLength(&cs, v); err == nil {
				return pf, "length", true
			}
		}
		return f, cat, true
	}
	if f, unit, err := ParseLength(&cs, v); err == nil {
		return f, ifUnitCategory(unit), true
	}
	return 0, "", false
}

func ifUnitsCompatible(a float64, ua string, b float64, ub string) bool {
	if ua == ub {
		return true
	}
	// A unitless zero is compatible with absolute lengths, but not percentages.
	if ua == "" && ub == "length" {
		return a == 0
	}
	if ub == "" && ua == "length" {
		return b == 0
	}
	return false
}

func normalizeIfValue(v string) string {
	return strings.Join(strings.Fields(v), " ")
}

func ifCustomValuesEqual(cs Map, a, b string) bool {
	a = strings.TrimSpace(cs.ResolveVars(strings.TrimSpace(a)))
	b = strings.TrimSpace(cs.ResolveVars(strings.TrimSpace(b)))
	if strings.EqualFold(normalizeIfValue(a), normalizeIfValue(b)) {
		return true
	}
	unquote := func(v string) string {
		if len(v) >= 2 && ((v[0] == '"' && v[len(v)-1] == '"') || (v[0] == '\'' && v[len(v)-1] == '\'')) {
			return v[1 : len(v)-1]
		}
		return v
	}
	if strings.EqualFold(unquote(normalizeIfValue(a)), unquote(normalizeIfValue(b))) {
		return true
	}
	if ca := CanonicalizeColor(&cs, a); ca != a {
		if cb := CanonicalizeColor(&cs, b); cb != b {
			return strings.EqualFold(ca, cb)
		}
	}
	return false
}

func ifValuesEqual(cs Map, a, b string) bool {
	a, b = strings.TrimSpace(a), strings.TrimSpace(b)
	if strings.EqualFold(a, b) {
		return true
	}
	if fa, ua, oka := ifValueNumber(cs, a); oka {
		if fb, ub, okb := ifValueNumber(cs, b); okb {
			return ifUnitsCompatible(fa, ua, fb, ub) && math.Abs(fa-fb) < 1e-9
		}
	}
	if ca := CanonicalizeColor(&cs, a); ca != a {
		if cb := CanonicalizeColor(&cs, b); cb != b {
			return strings.EqualFold(ca, cb)
		}
	}
	return false
}

func ifOperandValue(cs Map, v string) string {
	v = strings.TrimSpace(v)
	if strings.HasPrefix(v, "--") && !strings.ContainsAny(v, " \t\r\n") {
		return cs.customPropertyValue(v)
	}
	if strings.Contains(v, "var(") {
		return strings.TrimSpace(cs.ResolveVars(v))
	}
	return v
}

func (cs Map) evalIfExpr(expr string) bool {
	e := trimOuterParens(expr)
	if e == "" {
		return false
	}
	low := strings.ToLower(e)
	if strings.HasPrefix(low, "not ") {
		if parts := splitTopLevelWord(e, " or "); len(parts) > 1 {
			return false
		}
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
		q := normalizeIfMediaQuery(strings.TrimSpace(e[len("media(") : len(e)-1]))
		ok, err := MatchQuery(q, MediaValues)
		return err == nil && ok
	}
	if strings.HasPrefix(low, "supports(") && strings.HasSuffix(e, ")") {
		return cs.evalSupports(strings.TrimSpace(e[len("supports(") : len(e)-1]))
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
				if cs.customValueDependsOnStack(expected, map[string]bool{}) {
					cs.markCustomCycle()
					return false
				}
				expected = cs.resolveCustomAttr(strings.TrimSpace(cs.ResolveVars(expected)))
				actual := cs.customPropertyValue(name)
				if reg, ok := cs.Registered[name]; ok {
					exp, valid := cs.registeredExpectedValue(name, reg, expected)
					if !valid || actual == "" {
						return false
					}
					return cs.registeredValuesEqual(reg, actual, exp)
				}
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
				return ifCustomValuesEqual(cs, actual, expected)
			}
		}
		if !strings.ContainsAny(e, " \t\r\n=<>!+*/") {
			return cs.customPropertyValue(e) != ""
		}
	}
	// Numeric/string comparisons, including chained ranges.
	vals, ops := splitIfComparisons(e)
	if len(ops) > 0 {
		for i, op := range ops {
			if i+1 >= len(vals) {
				return false
			}
			left := strings.TrimSpace(vals[i])
			right := strings.TrimSpace(vals[i+1])
			lv, rv := ifOperandValue(cs, left), ifOperandValue(cs, right)
			if !ifCompareValues(cs, op, left, right, lv, rv) {
				return false
			}
		}
		return true
	}
	return false
}

func splitIfComparisons(e string) (vals, ops []string) {
	depth := 0
	start := 0
	for i := 0; i < len(e); i++ {
		switch e[i] {
		case '(':
			depth++
			continue
		case ')':
			if depth > 0 {
				depth--
			}
			continue
		}
		if depth != 0 {
			continue
		}
		op := ""
		if i+1 < len(e) {
			switch e[i : i+2] {
			case ">=", "<=", "!=":
				op = e[i : i+2]
			}
		}
		if op == "" {
			switch e[i] {
			case '>', '<', '=':
				op = e[i : i+1]
			}
		}
		if op == "" {
			continue
		}
		vals = append(vals, strings.TrimSpace(e[start:i]))
		ops = append(ops, op)
		i += len(op) - 1
		start = i + 1
	}
	if len(ops) == 0 {
		return nil, nil
	}
	vals = append(vals, strings.TrimSpace(e[start:]))
	return vals, ops
}

func ifCompareValues(cs Map, op, rawLeft, rawRight, left, right string) bool {
	fl, ul, okl := ifValueNumber(cs, left)
	fr, ur, okr := ifValueNumber(cs, right)
	if okl && okr && ifUnitsCompatible(fl, ul, fr, ur) {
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
	switch op {
	case "=":
		if isCSSWideKeyword(rawLeft) || isCSSWideKeyword(rawRight) {
			return false
		}
		return ifValuesEqual(cs, left, right)
	case "!=":
		return !ifCompareValues(cs, "=", rawLeft, rawRight, left, right)
	}
	return false
}

func isCSSWideKeyword(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "initial", "inherit", "unset", "revert", "revert-layer":
		return true
	}
	return false
}

var reIfMediaRange = regexp.MustCompile(`(?i)([a-z][a-z0-9-]*)\s*(<=|>=|<|>)\s*([0-9.]+[a-z%]*)`)

func normalizeIfMediaQuery(q string) string {
	q = strings.TrimSpace(q)
	q = reIfMediaRange.ReplaceAllStringFunc(q, func(m string) string {
		sub := reIfMediaRange.FindStringSubmatch(m)
		if len(sub) != 4 {
			return m
		}
		prop, op, val := sub[1], sub[2], sub[3]
		switch op {
		case "<=":
			prop = "max-" + prop
		case ">=":
			prop = "min-" + prop
		case "<":
			prop = "max-" + prop
		case ">":
			prop = "min-" + prop
		}
		return prop + ": " + val
	})
	if !strings.HasPrefix(q, "(") {
		q = "(" + q + ")"
	}
	return q
}

func (cs Map) evalSupports(s string) bool {
	s = trimOuterParens(s)
	if s == "" {
		return false
	}
	low := strings.ToLower(s)
	if strings.HasPrefix(low, "not ") {
		return !cs.evalSupports(s[4:])
	}
	if parts := splitTopLevelWord(s, " or "); len(parts) > 1 {
		for _, p := range parts {
			if cs.evalSupports(p) {
				return true
			}
		}
		return false
	}
	if parts := splitTopLevelWord(s, " and "); len(parts) > 1 {
		for _, p := range parts {
			if !cs.evalSupports(p) {
				return false
			}
		}
		return true
	}
	if strings.HasPrefix(low, "selector(") && strings.HasSuffix(s, ")") {
		return true
	}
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
				prop := strings.ToLower(strings.TrimSpace(s[:i]))
				val := strings.TrimSpace(s[i+1:])
				return validSupportsDeclaration(prop, val)
			}
		}
	}
	return false
}

func validSupportsDeclaration(prop, val string) bool {
	prop, val = strings.ToLower(strings.TrimSpace(prop)), strings.TrimSpace(val)
	if prop == "" || val == "" {
		return false
	}
	switch prop {
	case "display":
		switch strings.ToLower(val) {
		case "none", "contents", "block", "inline", "inline-block", "flex", "inline-flex",
			"grid", "inline-grid", "table", "inline-table", "table-row", "table-cell",
			"table-column", "table-caption", "table-row-group", "table-header-group",
			"table-footer-group", "table-column-group", "list-item", "flow-root", "ruby":
			return true
		}
		return false
	case "transform-origin":
		fields := strings.Fields(val)
		if len(fields) == 0 || len(fields) > 3 {
			return false
		}
		for _, f := range fields {
			switch strings.ToLower(f) {
			case "left", "right", "top", "bottom", "center":
				continue
			}
			if _, _, err := ParseLength(nil, f); err != nil {
				return false
			}
		}
		return true
	}
	if !isKnownCSSProperty(prop) {
		return false
	}
	return true
}

func isKnownCSSProperty(prop string) bool {
	switch prop {
	case "color", "background", "background-color", "width", "height", "min-width", "min-height",
		"max-width", "max-height", "margin", "padding", "border", "opacity", "position",
		"top", "right", "bottom", "left", "font", "font-size", "font-family", "font-weight",
		"line-height", "text-align", "text-indent", "text-transform", "overflow", "visibility",
		"z-index", "transform", "transform-origin", "transition", "animation", "content",
		"inset", "gap", "row-gap", "column-gap", "grid", "grid-template-columns",
		"grid-template-rows", "flex", "flex-direction", "align-items", "justify-content":
		return true
	}
	return strings.HasPrefix(prop, "--")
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
		clauses := splitIfClauses(body)
		conds := make([]string, 0, len(clauses))
		vals := make([]string, 0, len(clauses))
		for _, clause := range clauses {
			if strings.TrimSpace(clause) == "" {
				continue
			}
			cond, val, ok := splitIfCondition(clause)
			if !ok {
				return ""
			}
			if strings.Contains(val, "!") {
				return ""
			}
			if !strings.EqualFold(strings.TrimSpace(cond), "else") && !cs.validIfCondition(cond) {
				return ""
			}
			conds = append(conds, cond)
			vals = append(vals, val)
		}
		var chosen string
		for i, cond := range conds {
			if strings.EqualFold(strings.TrimSpace(cond), "else") || cs.ifCondition(cond) {
				if cs.CustomCycle != nil && *cs.CustomCycle {
					return ""
				}
				chosen = vals[i]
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

func (cs Map) validIfCondition(cond string) bool {
	c := strings.TrimSpace(cond)
	if c == "" || strings.HasPrefix(c, "!") {
		return false
	}
	if strings.HasPrefix(strings.ToLower(c), "not ") {
		return cs.validIfCondition(c[4:])
	}
	if parts := splitTopLevelWord(c, " or "); len(parts) > 1 {
		for _, p := range parts {
			if !cs.validIfCondition(p) {
				return false
			}
		}
		return true
	}
	if parts := splitTopLevelWord(c, " and "); len(parts) > 1 {
		for _, p := range parts {
			if !cs.validIfCondition(p) {
				return false
			}
		}
		return true
	}
	c = trimOuterParens(c)
	low := strings.ToLower(c)
	switch {
	case strings.HasPrefix(low, "style(") && strings.HasSuffix(c, ")"):
		return cs.validStyleQuery(strings.TrimSpace(c[len("style(") : len(c)-1]))
	case strings.HasPrefix(low, "media(") && strings.HasSuffix(c, ")"):
		return true
	case strings.HasPrefix(low, "supports(") && strings.HasSuffix(c, ")"):
		return true
	}
	return false
}

func (cs Map) validStyleQuery(q string) bool {
	q = strings.TrimSpace(q)
	if q == "" {
		return false
	}
	wrapped := strings.HasPrefix(q, "(")
	low := strings.ToLower(q)
	if strings.HasPrefix(low, "not ") {
		if !wrapped {
			if parts := splitTopLevelWord(q, " or "); len(parts) > 1 {
				return false
			}
			if parts := splitTopLevelWord(q, " and "); len(parts) > 1 {
				return false
			}
		}
		return cs.validStyleQuery(strings.TrimSpace(q[4:]))
	}
	if parts := splitTopLevelWord(q, " or "); len(parts) > 1 {
		for _, p := range parts {
			if !cs.validStyleQuery(p) {
				return false
			}
		}
		return true
	}
	if parts := splitTopLevelWord(q, " and "); len(parts) > 1 {
		for _, p := range parts {
			if !cs.validStyleQuery(p) {
				return false
			}
		}
		return true
	}
	q = trimOuterParens(q)
	low = strings.ToLower(q)
	if strings.HasPrefix(low, "not ") {
		return cs.validStyleQuery(q[4:])
	}
	if strings.HasPrefix(low, "style(") || strings.HasPrefix(low, "var(") {
		return true
	}
	if strings.HasPrefix(q, "--") {
		return true
	}
	vals, ops := splitIfComparisons(q)
	if len(ops) > 0 {
		for _, v := range vals {
			if strings.TrimSpace(v) == "" {
				return false
			}
		}
		return true
	}
	depth := 0
	for i := 0; i < len(q); i++ {
		switch q[i] {
		case '(':
			depth++
		case ')':
			if depth > 0 {
				depth--
			}
		case ':':
			if depth == 0 {
				return strings.TrimSpace(q[:i]) != "" && strings.TrimSpace(q[i+1:]) != ""
			}
		}
	}
	return true
}

func (cs Map) ifCondition(cond string) bool {
	return cs.evalIfExpr(cond)
}

// customValueDependsOnStack reports whether v refers, directly or through
// var()/attr() dependencies, to a custom property currently being computed.
func (cs Map) customValueDependsOnStack(v string, seen map[string]bool) bool {
	low := strings.ToLower(v)
	for _, fn := range []string{"var(", "attr("} {
		for off := 0; ; {
			idx := strings.Index(low[off:], fn)
			if idx < 0 {
				break
			}
			idx += off
			end := mathMatchParen(v, idx+len(fn)-1)
			if end < 0 {
				break
			}
			body := strings.TrimSpace(v[idx+len(fn) : end])
			if fn == "var(" {
				name := body
				if i := strings.Index(body, ","); i >= 0 {
					name = strings.TrimSpace(body[:i])
				}
				if cs.customStackHas(name) {
					return true
				}
				if !seen[name] {
					seen[name] = true
					if raw := cs.RawCss(name); raw != "" && cs.customValueDependsOnStack(raw, seen) {
						return true
					}
				}
			} else if cs.DomTree != nil {
				name := body
				if i := strings.IndexAny(name, " \t\r\n,"); i >= 0 {
					name = name[:i]
				}
				if el, ok := cs.DomTree.(interface{ Attr(string) string }); ok && !seen["@"+name] {
					if val := el.Attr(name); val != "" {
						seen["@"+name] = true
						if cs.customValueDependsOnStack(val, seen) {
							return true
						}
					}
				}
			}
			off = end
		}
	}
	return false
}
