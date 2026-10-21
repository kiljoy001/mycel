package style

import (
	"strconv"
	"strings"
)

// canonicalizeAdditiveMath canonicalizes sums containing simple terms and
// single math function calls. Absolute units fold to pixels and simple terms
// are placed before function terms.
func canonicalizeAdditiveMath(expr string, cs *Map) (string, bool) {
	if strings.Contains(expr, "/") {
		return expr, false
	}
	parts, ok := splitAdditiveTerms(expr)
	if !ok || len(parts) == 0 {
		return expr, false
	}
	var simpleTerms []string
	var funcTerms []string
	var prodTerms []string
	for _, part := range parts {
		p := strings.TrimSpace(part)
		if p == "" {
			return expr, false
		}
		p = strings.TrimSpace(strings.TrimPrefix(p, "+"))
		if isSingleMathCall(p) {
			f, ok := canonicalizeSingleMathCall(p, cs)
			if !ok {
				return expr, false
			}
			if strings.Contains(f, "(") {
				funcTerms = append(funcTerms, f)
			} else {
				simpleTerms = append(simpleTerms, f)
			}
			continue
		}
		if strings.Contains(p, "*") {
			if prod, ok := canonicalizeProductTerm(p, cs); ok {
				prodTerms = append(prodTerms, prod)
				continue
			}
		}
		if strings.ContainsAny(p, "()") {
			return expr, false
		}
		simpleTerms = append(simpleTerms, p)
	}
	if len(funcTerms) == 0 && len(prodTerms) == 0 {
		return expr, false
	}
	simple := ""
	if len(simpleTerms) > 0 {
		joined := strings.Join(simpleTerms, " + ")
		terms, ok := parseLinearTerms(joined)
		if !ok {
			return expr, false
		}
		resolveAlgebraTerms(cs, terms)
		simple = formatLinearTerms(terms)
	}
	out := simpleTerms[:0]
	if simple != "" {
		out = append(out, simple)
	}
	for _, p := range prodTerms {
		out = append(out, "("+p+")")
	}
	out = append(out, funcTerms...)
	return strings.Join(out, " + "), true
}

func canonicalizeProductTerm(term string, cs *Map) (string, bool) {
	factors, ok := splitProductFactors(term)
	if !ok || len(factors) == 0 {
		return "", false
	}
	scalar := 1.0
	base := ""
	for _, factor := range factors {
		f := strings.TrimSpace(factor)
		if f == "" {
			return "", false
		}
		if strings.HasPrefix(f, "(") && strings.HasSuffix(f, ")") {
			inner := strings.TrimSpace(f[1 : len(f)-1])
			if strings.Contains(inner, "*") {
				sub, ok := canonicalizeProductTerm(inner, cs)
				if !ok {
					return "", false
				}
				// Extract scalar prefix from nested product.
				if star := strings.Index(sub, " * "); star > 0 {
					if v, err := strconv.ParseFloat(strings.TrimSpace(sub[:star]), 64); err == nil {
						scalar *= v
						base = strings.TrimSpace(sub[star+3:])
						continue
					}
				}
				return "", false
			}
			if sum, ok := canonicalizeAdditiveMath(inner, cs); ok {
				base = "(" + sum + ")"
			} else {
				base = "(" + inner + ")"
			}
			continue
		}
		if terms, ok := parseLinearTerms(f); ok && len(terms) == 1 {
			for u, v := range terms {
				if u == "" {
					scalar *= v
				} else {
					if base != "" {
						return "", false
					}
					base = formatLinearTerms(terms)
				}
			}
			continue
		}
		if isSingleMathCall(f) {
			if base != "" {
				return "", false
			}
			b, ok := canonicalizeSingleMathCall(f, cs)
			if !ok {
				return "", false
			}
			base = b
			continue
		}
		return "", false
	}
	if base == "" {
		return formatMathNumber(scalar), true
	}
	if scalar == 1 {
		return base, true
	}
	return formatMathNumber(scalar) + " * " + base, true
}

func splitProductFactors(s string) ([]string, bool) {
	var parts []string
	depth := 0
	start := 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '(':
			depth++
		case ')':
			depth--
		case '*':
			if depth == 0 {
				parts = append(parts, strings.TrimSpace(s[start:i]))
				start = i + 1
			}
		}
	}
	parts = append(parts, strings.TrimSpace(s[start:]))
	return parts, true
}

// CanonicalizeMathAlgebra canonicalizes additive and simple multiplicative
// calc expressions using the supplied style context for relative units.
func CanonicalizeMathAlgebra(cs *Map, value string) string {
	t := strings.TrimSpace(value)
	low := strings.ToLower(t)
	if strings.HasPrefix(low, "calc(") && strings.HasSuffix(t, ")") {
		if c, ok := canonicalizeAdditiveMath(t[len("calc("):len(t)-1], cs); ok {
			return "calc(" + c + ")"
		}
		return value
	}
	if (strings.HasPrefix(low, "max(") || strings.HasPrefix(low, "min(")) && strings.HasSuffix(t, ")") {
		if c, ok := canonicalizeAdditiveMath(t, cs); ok {
			return c
		}
	}
	return value
}

func resolveAlgebraTerms(cs *Map, terms map[string]float64) {
	if cs == nil {
		return
	}
	if v, ok := terms["em"]; ok {
		terms["px"] += v * mathFontSize(cs)
		delete(terms, "em")
	}
	if v, ok := terms["rem"]; ok {
		h := 16.0
		if cs.DomTree != nil {
			root := cs.DomTree.Root().Style()
			if _, ok := root.Declarations["font-size"]; ok {
				h = root.FontSize()
			}
		}
		terms["px"] += v * h
		delete(terms, "rem")
	}
}

func splitAdditiveTerms(s string) ([]string, bool) {
	var parts []string
	depth := 0
	start := 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '(':
			depth++
		case ')':
			depth--
		case '+', '-':
			if depth == 0 && i > 0 {
				if s[i] == '-' {
					return nil, false
				}
				parts = append(parts, strings.TrimSpace(s[start:i]))
				start = i
			}
		}
	}
	parts = append(parts, strings.TrimSpace(s[start:]))
	return parts, true
}

func canonicalizeSingleMathCall(call string, cs *Map) (string, bool) {
	t := strings.TrimSpace(call)
	low := strings.ToLower(t)
	name := ""
	for _, n := range []string{"min", "max", "clamp"} {
		if strings.HasPrefix(low, n+"(") && strings.HasSuffix(t, ")") {
			name = n
			break
		}
	}
	if name == "" {
		return call, false
	}
	args := splitTopLevelArgs(t[len(name)+1 : len(t)-1])
	canonArgs := make([]string, 0, len(args))
	for _, a := range args {
		if c, ok := canonicalizeAdditiveMath(a, cs); ok {
			canonArgs = append(canonArgs, c)
			continue
		}
		if terms, ok := parseLinearTerms(a); ok {
			resolveAlgebraTerms(cs, terms)
			canonArgs = append(canonArgs, formatLinearTerms(terms))
			continue
		}
		canonArgs = append(canonArgs, strings.TrimSpace(a))
	}
	if name == "min" || name == "max" {
		vals := make([]float64, 0, len(canonArgs))
		unit := ""
		allAbsolute := true
		for _, a := range canonArgs {
			terms, ok := parseLinearTerms(a)
			if !ok || len(terms) > 1 {
				allAbsolute = false
				break
			}
			var u string
			var v float64
			for termUnit, f := range terms {
				u, v = termUnit, f
			}
			if u != "" && u != "px" {
				allAbsolute = false
				break
			}
			if unit == "" {
				unit = u
			} else if unit != u {
				allAbsolute = false
				break
			}
			vals = append(vals, v)
		}
		if allAbsolute && len(vals) == len(canonArgs) && len(vals) > 0 {
			best := vals[0]
			for _, v := range vals[1:] {
				if name == "min" {
					if v < best {
						best = v
					}
				} else if v > best {
					best = v
				}
			}
			return formatMathValue(best, unit), true
		}
	}
	return name + "(" + strings.Join(canonArgs, ", ") + ")", true
}
