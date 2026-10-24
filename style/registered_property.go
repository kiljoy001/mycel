package style

import (
	"math"
	"regexp"
	"strconv"
	"strings"
	"sync"
)

var jsRegisteredMu sync.RWMutex
var jsRegisteredProps = map[string]RegisteredProperty{}

func RegisterJSProperty(name, syntax string, inherits bool, initial string) {
	name = strings.TrimSpace(name)
	if name == "" {
		return
	}
	jsRegisteredMu.Lock()
	jsRegisteredProps[name] = RegisteredProperty{Syntax: strings.Trim(strings.TrimSpace(syntax), `"'`), Inherits: inherits, Initial: initial, HasInitial: true}
	jsRegisteredMu.Unlock()
}

func JSRegisteredProperty(name string) (RegisteredProperty, bool) {
	jsRegisteredMu.RLock()
	r, ok := jsRegisteredProps[name]
	jsRegisteredMu.RUnlock()
	return r, ok
}

func resetJSRegisteredProperties() {
	jsRegisteredMu.Lock()
	jsRegisteredProps = map[string]RegisteredProperty{}
	jsRegisteredMu.Unlock()
}

func (cs Map) registeredInitial(reg RegisteredProperty) string {
	if reg.HasInitial {
		return strings.TrimSpace(reg.Initial)
	}
	return ""
}

func (cs Map) registeredParentValue(name string) string {
	if cs.DomTree != nil {
		if p, ok := cs.DomTree.Parent(); ok {
			return p.Style().customPropertyValue(name)
		}
	}
	return ""
}

func registeredSyntaxAlternatives(syntax string) []string {
	syntax = strings.TrimSpace(syntax)
	if syntax == "" {
		return nil
	}
	var out []string
	depth := 0
	start := 0
	for i := 0; i < len(syntax); i++ {
		switch syntax[i] {
		case '(':
			depth++
		case ')':
			if depth > 0 {
				depth--
			}
		case '|':
			if depth == 0 {
				out = append(out, strings.TrimSpace(syntax[start:i]))
				start = i + 1
			}
		}
	}
	out = append(out, strings.TrimSpace(syntax[start:]))
	return out
}

func registeredValueValid(cs Map, syntax, v string) bool {
	v = strings.TrimSpace(v)
	if v == "" {
		return false
	}
	if strings.EqualFold(v, "initial") || strings.EqualFold(v, "inherit") ||
		strings.EqualFold(v, "unset") || strings.EqualFold(v, "revert") ||
		strings.EqualFold(v, "revert-layer") {
		return true
	}
	for _, alt := range registeredSyntaxAlternatives(syntax) {
		if registeredAltValid(cs, alt, v) {
			return true
		}
	}
	return false
}

func registeredAltValid(cs Map, alt, v string) bool {
	alt = strings.ToLower(strings.TrimSpace(alt))
	v = strings.TrimSpace(v)
	if alt == "*" {
		return true
	}
	if !strings.HasPrefix(alt, "<") || !strings.HasSuffix(alt, ">") {
		return false
	}
	typ := strings.TrimSuffix(strings.TrimPrefix(alt, "<"), ">")
	switch typ {
	case "number", "integer":
		if strings.Contains(strings.ToLower(v), "calc(") {
			f, unit, err := ParseLength(&cs, v)
			return err == nil && unit == "" && f == f && !math.IsInf(f, 0)
		}
		_, err := strconv.ParseFloat(v, 64)
		if typ == "integer" && err == nil {
			_, err = strconv.Atoi(v)
		}
		return err == nil
	case "length":
		if strings.EqualFold(v, "0") {
			return true
		}
		_, unit, err := ParseLength(&cs, v)
		return err == nil && ifUnitCategory(unit) == "length"
	case "percentage":
		return strings.HasSuffix(v, "%") && registeredAltValid(cs, "<number>", strings.TrimSuffix(v, "%"))
	case "color":
		return ValidColor(v)
	case "string":
		return len(v) >= 2 && ((v[0] == '"' && v[len(v)-1] == '"') || (v[0] == '\'' && v[len(v)-1] == '\''))
	case "angle", "time", "resolution", "frequency":
		_, cat, ok := ifDimensionValue(v)
		return ok && cat == typ
	case "custom-ident":
		if v == "" || isCSSWideKeyword(v) {
			return false
		}
		for _, r := range v {
			if !(r == '-' || r == '_' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9') {
				return false
			}
		}
		return true
	}
	return true
}

func (cs Map) normalizeRegisteredValue(reg RegisteredProperty, v string) string {
	v = strings.TrimSpace(cs.ResolveVars(v))
	v = cs.resolveCustomAttr(v)
	syntax := strings.ToLower(strings.TrimSpace(reg.Syntax))
	if syntax == "<number>" && strings.Contains(strings.ToLower(v), "calc(") {
		if f, _, err := calc(&cs, v); err == nil {
			return strconv.FormatFloat(f, 'g', -1, 64)
		}
	}
	if syntax == "<color>" {
		if c := CanonicalizeColor(&cs, v); c != v {
			return c
		}
	}
	return v
}

func (cs Map) resolveCustomAttr(v string) string {
	low := strings.ToLower(strings.TrimSpace(v))
	if !strings.HasPrefix(low, "attr(") || !strings.HasSuffix(v, ")") {
		return v
	}
	inner := strings.TrimSpace(v[len("attr(") : len(v)-1])
	if inner == "" {
		return v
	}
	name := inner
	typeArg := ""
	if sp := strings.IndexAny(inner, " \t\r\n,"); sp > 0 {
		name = strings.TrimSpace(inner[:sp])
		rest := strings.TrimSpace(inner[sp:])
		if i := strings.Index(strings.ToLower(rest), "type("); i >= 0 {
			if j := strings.LastIndex(rest[i:], ")"); j >= 0 {
				typeArg = strings.TrimSpace(rest[i+len("type(") : i+j])
			}
		}
	}
	ad, ok := cs.DomTree.(interface{ Attr(string) string })
	if !ok {
		return v
	}
	val := ad.Attr(name)
	if val == "" {
		return v
	}
	if typeArg == "" || strings.TrimSpace(typeArg) == "*" {
		if typeArg == "*" {
			return val
		}
		return strconv.Quote(val)
	}
	return val
}

func (cs Map) registeredCustomPropertyValue(name string, reg RegisteredProperty) string {
	initial := cs.registeredInitial(reg)
	if d, ok := cs.Declarations[name]; ok {
		v := strings.TrimSpace(d.Val)
		switch strings.ToLower(v) {
		case "initial":
			return initial
		case "inherit":
			if pv := cs.registeredParentValue(name); pv != "" {
				return pv
			}
			return initial
		case "unset":
			if reg.Inherits {
				if pv := cs.registeredParentValue(name); pv != "" {
					return pv
				}
			}
			return initial
		case "revert", "revert-layer":
			if reg.Inherits {
				if pv := cs.registeredParentValue(name); pv != "" {
					return pv
				}
			}
			return initial
		}
		v = ResolveTreeCounting(cs, v)
		if strings.Contains(strings.ToLower(v), "random(") {
			v = ResolveRandom(&cs, name, v)
		}
		if ContainsMathFunction(v) {
			v = SimplifyComputedMath(&cs, name, v)
		}
		v = cs.normalizeRegisteredValue(reg, v)
		if !registeredValueValid(cs, reg.Syntax, v) {
			return initial
		}
		return v
	}
	if reg.Inherits {
		if pv := cs.registeredParentValue(name); pv != "" {
			return pv
		}
	}
	return initial
}

func (cs Map) registeredExpectedValue(name string, reg RegisteredProperty, expected string) (string, bool) {
	expected = strings.TrimSpace(expected)
	switch strings.ToLower(expected) {
	case "initial":
		return cs.registeredInitial(reg), true
	case "inherit":
		return cs.registeredParentValue(name), true
	case "unset":
		if reg.Inherits {
			return cs.registeredParentValue(name), true
		}
		return cs.registeredInitial(reg), true
	case "revert", "revert-layer":
		if reg.Inherits {
			return cs.registeredParentValue(name), true
		}
		return cs.registeredInitial(reg), true
	}
	if !registeredValueValid(cs, reg.Syntax, expected) {
		return "", false
	}
	return cs.normalizeRegisteredValue(reg, expected), true
}

func (cs Map) registeredValuesEqual(reg RegisteredProperty, a, b string) bool {
	syntax := strings.ToLower(strings.TrimSpace(reg.Syntax))
	switch syntax {
	case "<color>":
		ca, cb := CanonicalizeColor(&cs, a), CanonicalizeColor(&cs, b)
		return strings.EqualFold(ca, cb)
	case "<string>":
		return strings.EqualFold(strings.TrimSpace(a), strings.TrimSpace(b))
	case "<number>", "<integer>", "<length>", "<percentage>", "<angle>", "<time>", "<resolution>", "<frequency>":
		return ifValuesEqual(cs, a, b)
	}
	if len(registeredSyntaxAlternatives(syntax)) > 1 {
		return ifValuesEqual(cs, a, b) || strings.EqualFold(strings.TrimSpace(a), strings.TrimSpace(b))
	}
	return strings.EqualFold(strings.TrimSpace(a), strings.TrimSpace(b))
}

// ComputedCustomProperty resolves, substitutes, and canonicalizes a custom
// property value for getComputedStyle().
func (cs Map) ResolveCustomPropertyValue(name, value string) string {
	name = strings.TrimSpace(name)
	v := strings.TrimSpace(value)
	if v == "" {
		return ""
	}
	v = cs.ResolveVars(v)
	v = ResolveTreeCounting(cs, v)
	if strings.Contains(strings.ToLower(v), "random(") {
		v = ResolveRandom(&cs, name, v)
	}
	reg, hasReg := cs.Registered[name]
	if !hasReg {
		reg, hasReg = JSRegisteredProperty(name)
	}
	if ContainsMathFunction(v) || strings.Contains(strings.ToLower(v), "calc(") {
		v = distributeScaledMathTerms(v)
		simpProp := name
		if hasReg {
			switch strings.ToLower(strings.TrimSpace(reg.Syntax)) {
			case "<angle>":
				simpProp = "rotate"
			case "<time>":
				simpProp = "transition-duration"
			case "<length>", "<percentage>", "<length-percentage>":
				simpProp = "width"
			case "<number>", "<integer>":
				simpProp = "opacity"
			}
		}
		v = SimplifyTypedArithmetic(&cs, simpProp, v)
		lowv := strings.ToLower(strings.TrimSpace(v))
		if strings.HasPrefix(lowv, "calc(") && strings.HasSuffix(v, ")") {
			inner := strings.TrimSpace(v[len("calc(") : len(v)-1])
			if len(strings.Fields(inner)) == 1 {
				v = inner
			}
		}
	}
	if hasReg {
		syntax := strings.ToLower(strings.TrimSpace(reg.Syntax))
		if (syntax == "<length-percentage>" || len(registeredSyntaxAlternatives(syntax)) > 1) && strings.Contains(v, "%") && mathHasLengthUnit(v) {
			v = CanonicalizeRelativeCalcs(&cs, v)
		}
	}
	if reg, ok := cs.Registered[name]; ok {
		v = cs.normalizeRegisteredValue(reg, v)
	} else if reg, ok := JSRegisteredProperty(name); ok {
		v = cs.normalizeRegisteredValue(reg, v)
	}
	return v
}

func (cs Map) ComputedCustomProperty(name string) string {
	name = strings.TrimSpace(name)
	v := strings.TrimSpace(cs.customPropertyValue(name))
	if v == "" {
		return ""
	}
	return cs.ResolveCustomPropertyValue(name, v)
}

func (cs Map) IsRegisteredCustomProperty(name string) bool {
	name = strings.TrimSpace(name)
	if _, ok := cs.Registered[name]; ok {
		return true
	}
	_, ok := JSRegisteredProperty(name)
	return ok
}

var reScaledMathTerm = regexp.MustCompile(`(-?[0-9]+(?:\.[0-9]+)?)\s*\*\s*(-?[0-9]+(?:\.[0-9]+)?)([a-zA-Z%]+)`)
var reScaledMathTermRev = regexp.MustCompile(`(-?[0-9]+(?:\.[0-9]+)?)([a-zA-Z%]+)\s*\*\s*(-?[0-9]+(?:\.[0-9]+)?)`)
var reRedundantMathParen = regexp.MustCompile(`([ (])\((-?[0-9]+(?:\.[0-9]+)?[a-zA-Z%]+)\)`)

func distributeScaledMathTerms(v string) string {
	for {
		next := reScaledMathTerm.ReplaceAllStringFunc(v, func(m string) string {
			sub := reScaledMathTerm.FindStringSubmatch(m)
			a, e1 := strconv.ParseFloat(sub[1], 64)
			b, e2 := strconv.ParseFloat(sub[2], 64)
			if e1 != nil || e2 != nil {
				return m
			}
			return strconv.FormatFloat(a*b, 'g', -1, 64) + sub[3]
		})
		if next == v {
			break
		}
		v = next
	}
	for {
		next := reScaledMathTermRev.ReplaceAllStringFunc(v, func(m string) string {
			sub := reScaledMathTermRev.FindStringSubmatch(m)
			a, e1 := strconv.ParseFloat(sub[1], 64)
			b, e2 := strconv.ParseFloat(sub[3], 64)
			if e1 != nil || e2 != nil {
				return m
			}
			return strconv.FormatFloat(a*b, 'g', -1, 64) + sub[2]
		})
		if next == v {
			break
		}
		v = next
	}
	for {
		next := reRedundantMathParen.ReplaceAllString(v, "$1$2")
		if next == v {
			return v
		}
		v = next
	}
}

// SimplifyScaledMathTerms folds numeric multipliers of unit terms while
// preserving symbolic percentages and relative units.
func SimplifyScaledMathTerms(v string) string {
	return distributeScaledMathTerms(v)
}
