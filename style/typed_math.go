package style

import (
	"math"
	"strconv"
	"strings"
)

// typedDim tracks the dimensional exponents of a math value. Percentages are
// kept separate so that pure-percentage expressions can simplify to a
// percentage, while mixed percentage/length expressions can be resolved when a
// percentage basis is available.
type typedDim struct {
	length float64
	angle  float64
	time   float64
	res    float64
	pct    float64
	fr     float64
}

func (d typedDim) zero() bool {
	return d.length == 0 && d.angle == 0 && d.time == 0 && d.res == 0 && d.pct == 0 && d.fr == 0
}

func (d typedDim) add(o typedDim) typedDim {
	return typedDim{
		length: d.length + o.length,
		angle:  d.angle + o.angle,
		time:   d.time + o.time,
		res:    d.res + o.res,
		pct:    d.pct + o.pct,
		fr:     d.fr + o.fr,
	}
}

func (d typedDim) sub(o typedDim) typedDim {
	return typedDim{
		length: d.length - o.length,
		angle:  d.angle - o.angle,
		time:   d.time - o.time,
		res:    d.res - o.res,
		pct:    d.pct - o.pct,
		fr:     d.fr - o.fr,
	}
}

func (d typedDim) equal(o typedDim) bool {
	return d == o
}

type typedVal struct {
	v    float64
	d    typedDim
	hint string
}

// SimplifyTypedArithmetic evaluates calc()/min()/max()/clamp() expressions
// that use multiplication or division so unit dimensions cancel as required by
// CSS typed arithmetic. Relative units and percentages are resolved against the
// supplied style context. The function leaves values it cannot evaluate
// untouched.
func SimplifyTypedArithmetic(cs *Map, prop, value string) string {
	if !strings.ContainsAny(value, "*/") {
		return value
	}
	if !strings.Contains(value, "(") {
		return value
	}
	s := &typedSimplifier{cs: cs, prop: strings.ToLower(strings.TrimSpace(prop))}
	return s.simplify(value)
}

type typedSimplifier struct {
	cs       *Map
	prop     string
	computed bool
}

// SimplifyComputedMath evaluates math functions at computed-value time, where
// percentage and relative-unit bases are available. Plain calc/min/max/clamp
// expressions are left to the existing computed-value pipeline unless they
// contain a function whose result must be resolved numerically.
func SimplifyComputedMath(cs *Map, prop, value string) string {
	if !ContainsMathFunction(value) {
		return value
	}
	s := &typedSimplifier{cs: cs, prop: strings.ToLower(strings.TrimSpace(prop)), computed: true}
	return s.simplify(value)
}

// SimplifyPercentMath resolves math functions whose percentage arguments need
// an element context (containing-block width or font size) even at inline-style
// assignment time.
func SimplifyPercentMath(cs *Map, prop, value string) string {
	if !strings.Contains(value, "%") || !containsResolvableFunction(value) {
		return value
	}
	s := &typedSimplifier{cs: cs, prop: strings.ToLower(strings.TrimSpace(prop)), computed: true}
	return s.simplify(value)
}

func (s *typedSimplifier) simplify(v string) string {
	var b strings.Builder
	for i := 0; i < len(v); {
		if !isIdentStart(v[i]) {
			b.WriteByte(v[i])
			i++
			continue
		}
		start := i
		for i < len(v) && isIdentPart(v[i]) {
			i++
		}
		name := strings.ToLower(v[start:i])
		if i >= len(v) || v[i] != '(' {
			b.WriteString(v[start:i])
			continue
		}
		end := matchParen(v, i)
		if end < 0 {
			b.WriteString(v[start:])
			break
		}
		if name == "calc" && s.computed && s.percentBase() <= 0 && additivePercentMinMax(v[i+1:end]) {
			b.WriteString(v[start : end+1])
			i = end + 1
			continue
		}
		if name == "calc" && !s.computed {
			if _, ok := scalarOneTimesClamp(v[i+1 : end]); ok {
				b.WriteString(v[start : end+1])
				i = end + 1
				continue
			}
		}
		innerCall := v[i+1 : end]
		if name == "calc" && !s.computed && mathStringHasRelativeUnit(innerCall) &&
			(strings.Contains(innerCall, "min(") || strings.Contains(innerCall, "max(") || strings.Contains(innerCall, "clamp(")) &&
			!strings.Contains(strings.ToLower(innerCall), "nan") && !strings.Contains(strings.ToLower(innerCall), "infinity") {
			b.WriteString(v[start : end+1])
			i = end + 1
			continue
		}
		if res, ok := s.evalCall(name, v[i+1:end]); ok {
			b.WriteString(res)
		} else {
			b.WriteString(v[start : i+1])
			b.WriteString(s.simplify(v[i+1 : end]))
			b.WriteString(")")
		}
		i = end + 1
	}
	return b.String()
}

func isIdentStart(c byte) bool {
	return c == '_' || c == '-' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
}

func isIdentPart(c byte) bool {
	return c == '_' || c == '-' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9')
}

func matchParen(v string, open int) int {
	depth := 0
	for i := open; i < len(v); i++ {
		switch v[i] {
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

// evalCall evaluates a math function call. Only functions that can return a
// fully typed value without losing information are handled.
func (s *typedSimplifier) evalCall(name, inner string) (string, bool) {
	switch name {
	case "calc":
		if !s.computed && !strings.ContainsAny(inner, "*/") {
			return "", false
		}
		if !s.computed && mathStringHasRelativeUnit(inner) &&
			(strings.Contains(inner, "min(") || strings.Contains(inner, "max(") || strings.Contains(inner, "clamp(")) &&
			!strings.Contains(strings.ToLower(inner), "nan") && !strings.Contains(strings.ToLower(inner), "infinity") {
			return "", false
		}
		if s.computed && !ContainsMathFunction(inner) && !strings.ContainsAny(inner, "*/") {
			if !(strings.Contains(inner, "%") && s.percentBase() > 0) {
				return "", false
			}
		}
		v, ok := s.evalExpr(inner)
		if !ok {
			return "", false
		}
		res, ok := s.format(v)
		if !ok {
			return "", false
		}
		if !s.computed && !strings.HasPrefix(res, "calc(") {
			res = "calc(" + res + ")"
		}
		return res, true
	case "min", "max", "clamp":
		if name != "clamp" && strings.Contains(inner, "%") && s.percentBase() <= 0 {
			if res, ok := s.canonicalPercentMinMax(name, inner); ok {
				return res, true
			}
		}
		args := splitTopLevelArgs(inner)
		if len(args) == 0 {
			return "", false
		}
		vals := make([]typedVal, 0, len(args))
		noneIdx := make(map[int]bool)
		for idx, a := range args {
			if name == "clamp" && strings.EqualFold(strings.TrimSpace(a), "none") {
				noneIdx[idx] = true
				vals = append(vals, typedVal{})
				continue
			}
			v, ok := s.evalExpr(a)
			if !ok {
				return "", false
			}
			vals = append(vals, v)
		}
		if len(noneIdx) > 0 {
			dim := typedDim{}
			for i, v := range vals {
				if !noneIdx[i] {
					dim = v.d
					break
				}
			}
			for i := range noneIdx {
				vals[i] = typedVal{d: dim}
				if i == 0 {
					vals[i].v = math.Inf(-1)
				} else {
					vals[i].v = math.Inf(1)
				}
			}
		}
		if name == "clamp" {
			if len(vals) != 3 {
				return "", false
			}
			if strings.Contains(strings.ToLower(inner), "nan") && (strings.Contains(strings.ToLower(inner), "em") || strings.Contains(strings.ToLower(inner), "rem") || strings.Contains(inner, "%")) {
				return "", false
			}
			if s.usedPercentContext() && (hasNonPercentValue(vals) || !containsNestedMinMax(inner)) {
				for i := range vals {
					if vals[i].d.pct != 0 {
						if r, ok := s.resolvePct(vals[i]); ok {
							vals[i] = r
						}
					}
				}
			}
			mn := vals[0]
			val := vals[1]
			mx := vals[2]
			if math.IsNaN(mn.v) || math.IsNaN(val.v) || math.IsNaN(mx.v) {
				return s.format(typedVal{v: math.NaN(), d: mn.d})
			}
			cv, cm, ok := s.comparable(val, mn)
			if !ok {
				return "", false
			}
			cx, _, ok := s.comparable(mx, cv)
			if !ok {
				return "", false
			}
			r := cv.v
			if r > cx.v {
				r = cx.v
			}
			if r < cm.v {
				r = cm.v
			}
			return s.format(typedVal{v: r, d: cm.d})
		}
		if s.usedPercentContext() && (hasNonPercentValue(vals) || !containsNestedMinMax(inner)) {
			for i := range vals {
				if vals[i].d.pct != 0 {
					if r, ok := s.resolvePct(vals[i]); ok {
						vals[i] = r
					}
				}
			}
		}
		best := vals[0]
		for _, v := range vals[1:] {
			cv, cb, ok := s.comparable(v, best)
			if !ok {
				return "", false
			}
			if math.IsNaN(cv.v) || math.IsNaN(cb.v) {
				return s.format(typedVal{v: math.NaN(), d: cv.d})
			}
			if name == "min" {
				if cv.v < cb.v {
					best = cv
				} else {
					best = cb
				}
			} else if cv.v > cb.v {
				best = cv
			} else {
				best = cb
			}
		}
		return s.format(best)
	}
	switch name {
	case "sign", "abs", "sin", "cos", "tan", "asin", "acos", "atan", "atan2", "sqrt", "pow", "exp", "log", "hypot", "round", "mod", "rem":
		p := &typedParser{src: name + "(" + inner + ")", s: s}
		v, ok := p.parseSum()
		if !ok || p.pos != len(p.src) {
			return "", false
		}
		return s.format(v)
	}
	return "", false
}

func (s *typedSimplifier) canonicalPercentMinMax(name, inner string) (string, bool) {
	args := splitTopLevelArgs(inner)
	if len(args) == 0 {
		return "", false
	}
	out := make([]string, 0, len(args))
	for _, a := range args {
		terms, ok := parseLinearTerms(a)
		if !ok {
			return "", false
		}
		for u, f := range terms {
			var px float64
			switch u {
			case "px", "%", "", "deg", "s", "dppx":
				continue
			case "em":
				px = f * mathFontSize(s.cs)
			case "rem":
				h := 16.0
				if s.cs != nil {
					if s.cs.DomTree != nil {
						root := s.cs.DomTree.Root().Style()
						if _, ok := root.Declarations["font-size"]; ok {
							h = root.FontSize()
						} else if fs := mathFontSize(s.cs); fs > 0 && fs < h {
							h = fs
						}
					} else if fs := mathFontSize(s.cs); fs > 0 && fs < h {
						h = fs
					}
				}
				px = f * h
			case "ex", "ch":
				px = f * mathFontSize(s.cs) * 0.5
			case "cap":
				px = f * mathFontSize(s.cs) * 0.7
			case "ic", "lh", "rlh":
				px = f * mathFontSize(s.cs)
			case "vw", "vi", "svi", "lvi", "dvi", "svw", "lvw", "dvw":
				vw, _ := viewportSize(s.cs)
				px = f * float64(vw) / 100
			case "vh", "vb", "svb", "lvb", "dvb", "svh", "lvh", "dvh":
				_, vh := viewportSize(s.cs)
				px = f * float64(vh) / 100
			case "vmin", "svmin", "lvmin", "dvmin":
				vw, vh := viewportSize(s.cs)
				m := vw
				if vh < m {
					m = vh
				}
				px = f * float64(m) / 100
			case "vmax", "svmax", "lvmax", "dvmax":
				vw, vh := viewportSize(s.cs)
				m := vw
				if vh > m {
					m = vh
				}
				px = f * float64(m) / 100
			default:
				return "", false
			}
			delete(terms, u)
			terms["px"] += px
		}
		out = append(out, formatLinearTerms(terms))
	}
	if len(out) == 1 {
		return out[0], true
	}
	return name + "(" + strings.Join(out, ", ") + ")", true
}

func containsResolvableFunction(s string) bool {
	low := strings.ToLower(s)
	for _, n := range []string{"abs(", "sign(", "round(", "mod(", "rem("} {
		if strings.Contains(low, n) {
			return true
		}
	}
	return false
}

// comparable converts values to a common representation. Percentage-only
// values remain percentages; mixed length/percentage values are resolved to
// lengths when a basis exists.
func (s *typedSimplifier) comparable(a, b typedVal) (typedVal, typedVal, bool) {
	a, okA := s.resolveMixed(a)
	b, okB := s.resolveMixed(b)
	if !okA || !okB {
		return typedVal{}, typedVal{}, false
	}
	if a.d.equal(b.d) {
		return a, b, true
	}
	if a.d.pct != 0 && b.d.pct == 0 {
		if v, ok := s.resolvePct(a); ok && v.d.equal(b.d) {
			return v, b, true
		}
	}
	if b.d.pct != 0 && a.d.pct == 0 {
		if v, ok := s.resolvePct(b); ok && v.d.equal(a.d) {
			return a, v, true
		}
	}
	return typedVal{}, typedVal{}, false
}

func (s *typedSimplifier) resolveMixed(v typedVal) (typedVal, bool) {
	if v.d.pct != 0 && v.d.length != 0 {
		return s.resolvePct(v)
	}
	return v, true
}

func containsNestedMinMax(inner string) bool {
	low := strings.ToLower(inner)
	return strings.Contains(low, "min(") || strings.Contains(low, "max(") || strings.Contains(low, "clamp(")
}

func hasNonPercentValue(vals []typedVal) bool {
	for _, v := range vals {
		if v.d.pct == 0 && !v.d.zero() {
			return true
		}
	}
	return false
}

func (s *typedSimplifier) usedPercentContext() bool {
	return s.percentBase() > 0
}

func (s *typedSimplifier) resolvePct(v typedVal) (typedVal, bool) {
	if v.v == 0 {
		v.d.length += v.d.pct
		v.d.pct = 0
		return v, true
	}
	base := s.percentBase()
	if base <= 0 || math.IsNaN(base) || math.IsInf(base, 0) {
		return typedVal{}, false
	}
	v.v *= math.Pow(base, v.d.pct)
	v.d.length += v.d.pct
	v.d.pct = 0
	return v, true
}

func mathFontSize(cs *Map) float64 {
	if cs == nil {
		return 16
	}
	fs := cs.FontSize()
	if fs == FontBaseSize {
		// Match the browser default used by the WPT suite for math evaluation.
		return 16
	}
	return fs
}

func (s *typedSimplifier) percentBase() float64 {
	if s.cs == nil {
		return 0
	}
	switch s.prop {
	case "line-height", "font-size":
		return mathFontSize(s.cs)
	case "height", "min-height", "max-height", "top", "bottom":
		if s.cs.DomTree != nil {
			if p, ok := s.cs.DomTree.Parent(); ok {
				if h := p.Style().Height(); h > 0 {
					return float64(h)
				}
				if raw := strings.ToLower(strings.TrimSpace(p.Style().RawCss("height"))); raw == "100%" || raw == "100vh" {
					_, vh := viewportSize(s.cs)
					return float64(vh)
				}
			}
		}
		return 0
	}
	if !PercentResolvesForProperty(s.prop) {
		return 0
	}
	if s.cs.DomTree != nil {
		if p, ok := s.cs.DomTree.Parent(); ok {
			return float64(p.Style().Width())
		}
	}
	return 0
}

func (s *typedSimplifier) format(v typedVal) (string, bool) {
	v, ok := s.resolveMixed(v)
	if !ok {
		return "", false
	}
	if math.IsNaN(v.v) && IsIntegerProperty(s.prop) {
		return "0", true
	}
	// Remove floating point noise from ratios such as 10em / 10px.
	if !math.IsNaN(v.v) && !math.IsInf(v.v, 0) {
		r := math.Round(v.v)
		if math.Abs(v.v-r) <= 1e-9*math.Max(1, math.Abs(v.v)) {
			v.v = r
		}
	}
	if v.d.zero() {
		if v.v == 0 && v.hint == "sign" {
			return "0", true
		}
		return s.formatScalar(v.v, ""), true
	}
	if math.IsNaN(v.v) || math.IsInf(v.v, 0) {
		switch {
		case v.d.length == 1 && v.d.angle == 0 && v.d.time == 0 && v.d.res == 0 && v.d.pct == 0:
			return s.formatScalar(v.v, "px"), true
		case v.d.pct == 1 && v.d.length == 0 && v.d.angle == 0 && v.d.time == 0 && v.d.res == 0:
			return s.formatScalar(v.v, "%"), true
		case v.d.angle == 1 && v.d.length == 0 && v.d.time == 0 && v.d.res == 0 && v.d.pct == 0:
			return s.formatScalar(v.v, "deg"), true
		case v.d.time == 1 && v.d.length == 0 && v.d.angle == 0 && v.d.res == 0 && v.d.pct == 0:
			return s.formatScalar(v.v, "s"), true
		case v.d.res == 1 && v.d.length == 0 && v.d.angle == 0 && v.d.time == 0 && v.d.pct == 0:
			return s.formatScalar(v.v, "dppx"), true
		case v.d.fr == 1:
			return s.formatScalar(v.v, "fr"), true
		}
		return "", false
	}
	switch {
	case v.d.length == 1 && v.d.angle == 0 && v.d.time == 0 && v.d.res == 0 && v.d.pct == 0:
		return formatMathValue(cleanMathNumber(v.v), "px"), true
	case v.d.pct == 1 && v.d.length == 0 && v.d.angle == 0 && v.d.time == 0 && v.d.res == 0:
		n := v.v * 100
		if r := math.Round(n); math.Abs(n-r) <= 1e-9*math.Max(1, math.Abs(n)) {
			n = r
		}
		return formatMathValue(n, "%"), true
	case v.d.angle == 1 && v.d.length == 0 && v.d.time == 0 && v.d.res == 0 && v.d.pct == 0:
		switch v.hint {
		case "rad":
			return formatMathValue(cleanMathNumber(v.v*math.Pi/180), "rad"), true
		case "grad":
			return formatMathValue(cleanMathNumber(v.v/0.9), "grad"), true
		case "turn":
			return formatMathValue(cleanMathNumber(v.v/360), "turn"), true
		}
		return formatMathValue(cleanMathNumber(v.v), "deg"), true
	case v.d.time == 1 && v.d.length == 0 && v.d.angle == 0 && v.d.res == 0 && v.d.pct == 0:
		if v.hint == "ms" {
			return formatMathValue(cleanMathNumber(v.v*1000), "ms"), true
		}
		return formatMathValue(cleanMathNumber(v.v), "s"), true
	case v.d.res == 1 && v.d.length == 0 && v.d.angle == 0 && v.d.time == 0 && v.d.pct == 0:
		switch v.hint {
		case "dpi":
			return formatMathValue(v.v*96, "dpi"), true
		case "dpcm":
			return formatMathValue(v.v*96/2.54, "dpcm"), true
		}
		return formatMathValue(cleanMathNumber(v.v), "dppx"), true
	case v.d.fr == 1 && v.d.length == 0 && v.d.angle == 0 && v.d.time == 0 && v.d.res == 0 && v.d.pct == 0:
		return formatMathValue(cleanMathNumber(v.v), "fr"), true
	}
	return "", false
}

func cleanMathNumber(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) || math.Abs(v) > 1e15 {
		return v
	}
	// Collapse floating point noise from unit conversions while keeping
	// sub-pixel precision used by other tests.
	return math.Round(v*1e12) / 1e12
}

func (s *typedSimplifier) formatScalar(v float64, unit string) string {
	if v == 0 {
		if math.Signbit(v) {
			return "-0" + unit
		}
		return "0" + unit
	}
	if math.IsNaN(v) {
		if unit == "" {
			return "calc(NaN)"
		}
		return "calc(NaN * 1" + unit + ")"
	}
	if math.IsInf(v, 0) {
		sign := ""
		if v < 0 {
			sign = "-"
		}
		if unit == "" {
			return "calc(" + sign + "infinity)"
		}
		return "calc(" + sign + "infinity * 1" + unit + ")"
	}
	return formatMathValue(v, unit)
}

// evalExpr evaluates a typed CSS math expression (no calc() wrapper).
func (s *typedSimplifier) evalExpr(expr string) (typedVal, bool) {
	p := &typedParser{src: expr, s: s}
	v, ok := p.parseSum()
	if !ok {
		return typedVal{}, false
	}
	p.skipSpace()
	if p.pos != len(p.src) {
		return typedVal{}, false
	}
	return v, true
}

type typedParser struct {
	src string
	pos int
	s   *typedSimplifier
}

func (p *typedParser) skipSpace() {
	for p.pos < len(p.src) && (p.src[p.pos] == ' ' || p.src[p.pos] == '\t' || p.src[p.pos] == '\n' || p.src[p.pos] == '\r') {
		p.pos++
	}
}

func (p *typedParser) parseSum() (typedVal, bool) {
	left, ok := p.parseProduct()
	if !ok {
		return typedVal{}, false
	}
	for {
		p.skipSpace()
		if p.pos >= len(p.src) || (p.src[p.pos] != '+' && p.src[p.pos] != '-') {
			return left, true
		}
		op := p.src[p.pos]
		p.pos++
		right, ok := p.parseProduct()
		if !ok {
			return typedVal{}, false
		}
		l, r, ok := p.s.comparable(left, right)
		if !ok {
			return typedVal{}, false
		}
		if op == '+' {
			l.v += r.v
		} else {
			l.v -= r.v
		}
		left = l
	}
}

func (p *typedParser) parseProduct() (typedVal, bool) {
	left, ok := p.parseUnary()
	if !ok {
		return typedVal{}, false
	}
	for {
		p.skipSpace()
		if p.pos >= len(p.src) || (p.src[p.pos] != '*' && p.src[p.pos] != '/') {
			return left, true
		}
		op := p.src[p.pos]
		p.pos++
		right, ok := p.parseUnary()
		if !ok {
			return typedVal{}, false
		}
		if op == '*' {
			hint := left.hint
			if hint == "" {
				hint = right.hint
			}
			left = typedVal{v: left.v * right.v, d: left.d.add(right.d), hint: hint}
		} else {
			if right.v == 0 {
				neg := math.Signbit(left.v) != math.Signbit(right.v)
				if left.v == 0 {
					left = typedVal{v: math.NaN(), d: left.d.sub(right.d)}
				} else if neg {
					left = typedVal{v: math.Inf(-1), d: left.d.sub(right.d)}
				} else {
					left = typedVal{v: math.Inf(1), d: left.d.sub(right.d)}
				}
			} else {
				left = typedVal{v: left.v / right.v, d: left.d.sub(right.d)}
			}
		}
		if left.d.pct != 0 && left.d.length != 0 {
			if v, ok := p.s.resolvePct(left); ok {
				left = v
			}
		}
	}
}

func (p *typedParser) parseUnary() (typedVal, bool) {
	p.skipSpace()
	if p.pos < len(p.src) && (p.src[p.pos] == '+' || p.src[p.pos] == '-') {
		neg := p.src[p.pos] == '-'
		p.pos++
		v, ok := p.parseUnary()
		if !ok {
			return typedVal{}, false
		}
		if neg {
			v.v = -v.v
		}
		return v, true
	}
	return p.parsePrimary()
}

func (p *typedParser) parsePrimary() (typedVal, bool) {
	p.skipSpace()
	if p.pos >= len(p.src) {
		return typedVal{}, false
	}
	if p.src[p.pos] == '(' {
		p.pos++
		v, ok := p.parseSum()
		if !ok {
			return typedVal{}, false
		}
		p.skipSpace()
		if p.pos >= len(p.src) || p.src[p.pos] != ')' {
			return typedVal{}, false
		}
		p.pos++
		return v, true
	}
	if isIdentStart(p.src[p.pos]) {
		start := p.pos
		for p.pos < len(p.src) && isIdentPart(p.src[p.pos]) {
			p.pos++
		}
		name := strings.ToLower(p.src[start:p.pos])
		p.skipSpace()
		if p.pos < len(p.src) && p.src[p.pos] == '(' {
			end := matchParen(p.src, p.pos)
			if end < 0 {
				return typedVal{}, false
			}
			inner := p.src[p.pos+1 : end]
			p.pos = end + 1
			return p.call(name, inner)
		}
		return p.constant(name)
	}
	// Number with optional unit.
	start := p.pos
	for p.pos < len(p.src) && ((p.src[p.pos] >= '0' && p.src[p.pos] <= '9') || p.src[p.pos] == '.') {
		p.pos++
	}
	if start == p.pos {
		return typedVal{}, false
	}
	num := p.src[start:p.pos]
	unitStart := p.pos
	for p.pos < len(p.src) && ((p.src[p.pos] >= 'a' && p.src[p.pos] <= 'z') || (p.src[p.pos] >= 'A' && p.src[p.pos] <= 'Z') || p.src[p.pos] == '%') {
		p.pos++
	}
	unit := strings.ToLower(p.src[unitStart:p.pos])
	f, err := strconv.ParseFloat(num, 64)
	if err != nil {
		return typedVal{}, false
	}
	return p.unitValue(f, unit)
}

func (p *typedParser) constant(name string) (typedVal, bool) {
	switch name {
	case "pi":
		return typedVal{v: math.Pi}, true
	case "e":
		return typedVal{v: math.E}, true
	case "nan":
		return typedVal{v: math.NaN()}, true
	case "infinity":
		return typedVal{v: math.Inf(1)}, true
	}
	return typedVal{}, false
}

func (p *typedParser) call(name, inner string) (typedVal, bool) {
	if name == "calc" {
		return p.s.evalExpr(inner)
	}
	args := splitTopLevelArgs(inner)
	roundMode := ""
	if name == "round" && len(args) > 0 {
		switch strings.ToLower(strings.TrimSpace(args[0])) {
		case "nearest", "up", "down", "to-zero":
			roundMode = strings.ToLower(strings.TrimSpace(args[0]))
			args = args[1:]
		}
	}
	vals := make([]typedVal, 0, len(args))
	noneIdx := make(map[int]bool)
	for idx, a := range args {
		if name == "clamp" && strings.EqualFold(strings.TrimSpace(a), "none") {
			noneIdx[idx] = true
			vals = append(vals, typedVal{})
			continue
		}
		v, ok := p.s.evalExpr(a)
		if !ok {
			return typedVal{}, false
		}
		vals = append(vals, v)
	}
	if len(noneIdx) > 0 {
		dim := typedDim{}
		for i, v := range vals {
			if !noneIdx[i] {
				dim = v.d
				break
			}
		}
		for i := range noneIdx {
			vals[i] = typedVal{d: dim}
			if i == 0 {
				vals[i].v = math.Inf(-1)
			} else {
				vals[i].v = math.Inf(1)
			}
		}
	}
	switch name {
	case "abs":
		if len(vals) != 1 {
			return typedVal{}, false
		}
		v := vals[0]
		if v.d.pct != 0 {
			if r, ok := p.s.resolvePct(v); ok {
				v = r
			}
		}
		return typedVal{v: math.Abs(v.v), d: v.d}, true
	case "sign":
		if len(vals) != 1 {
			return typedVal{}, false
		}
		if math.IsNaN(vals[0].v) {
			return typedVal{v: math.NaN()}, true
		}
		return typedVal{v: evaluateSign(vals[0].v), hint: "sign"}, true
	case "clamp":
		if len(vals) != 3 {
			return typedVal{}, false
		}
		mn, val, mx := vals[0], vals[1], vals[2]
		if math.IsNaN(mn.v) || math.IsNaN(val.v) || math.IsNaN(mx.v) {
			return typedVal{v: math.NaN(), d: mn.d}, true
		}
		cv, cm, ok := p.s.comparable(val, mn)
		if !ok {
			return typedVal{}, false
		}
		cx, _, ok := p.s.comparable(mx, cv)
		if !ok {
			return typedVal{}, false
		}
		r := cv.v
		if r > cx.v {
			r = cx.v
		}
		if r < cm.v {
			r = cm.v
		}
		return typedVal{v: r, d: cm.d}, true
	case "min", "max":
		if len(vals) == 0 {
			return typedVal{}, false
		}
		best := vals[0]
		for _, v := range vals[1:] {
			cv, cb, ok := p.s.comparable(v, best)
			if !ok {
				return typedVal{}, false
			}
			if math.IsNaN(cv.v) || math.IsNaN(cb.v) {
				return typedVal{v: math.NaN(), d: cv.d}, true
			}
			if name == "min" {
				if cv.v < cb.v {
					best = cv
				} else {
					best = cb
				}
			} else if cv.v > cb.v {
				best = cv
			} else {
				best = cb
			}
		}
		return best, true
	case "sin", "cos", "tan":
		if len(vals) != 1 {
			return typedVal{}, false
		}
		rad := vals[0].v
		if vals[0].d.angle == 1 {
			rad = rad * math.Pi / 180
		}
		switch name {
		case "sin":
			return typedVal{v: math.Sin(rad)}, true
		case "cos":
			return typedVal{v: math.Cos(rad)}, true
		default:
			if vals[0].d.angle == 1 {
				return typedVal{v: tanDegrees(vals[0].v)}, true
			}
			return typedVal{v: math.Tan(vals[0].v)}, true
		}
	case "asin", "acos", "atan":
		if len(vals) != 1 {
			return typedVal{}, false
		}
		var r float64
		switch name {
		case "asin":
			r = math.Asin(vals[0].v)
		case "acos":
			r = math.Acos(vals[0].v)
		default:
			r = math.Atan(vals[0].v)
		}
		return typedVal{v: r * 180 / math.Pi, d: typedDim{angle: 1}}, true
	case "atan2":
		if len(vals) != 2 {
			return typedVal{}, false
		}
		return typedVal{v: math.Atan2(vals[0].v, vals[1].v) * 180 / math.Pi, d: typedDim{angle: 1}}, true
	case "sqrt":
		if len(vals) != 1 || !vals[0].d.zero() {
			return typedVal{}, false
		}
		return typedVal{v: math.Sqrt(vals[0].v)}, true
	case "round":
		if len(vals) < 1 || len(vals) > 2 {
			return typedVal{}, false
		}
		var v, step float64
		var dim typedDim
		if len(vals) == 2 {
			cv, cs, ok := p.s.comparable(vals[0], vals[1])
			if !ok {
				return typedVal{}, false
			}
			v, step, dim = cv.v, cs.v, cv.d
		} else {
			vv, ok := p.s.resolveMixed(vals[0])
			if !ok {
				return typedVal{}, false
			}
			v, step, dim = vv.v, 1, vv.d
		}
		if step == 0 {
			return typedVal{v: math.NaN(), d: dim}, true
		}
		step = math.Abs(step)
		if math.IsInf(step, 0) {
			if math.IsInf(v, 0) {
				return typedVal{v: math.NaN(), d: dim}, true
			}
			switch roundMode {
			case "up":
				if v > 0 {
					return typedVal{v: math.Inf(1), d: dim}, true
				}
				if v < 0 || math.Signbit(v) {
					return typedVal{v: math.Copysign(0, -1), d: dim}, true
				}
				return typedVal{v: 0, d: dim}, true
			case "down":
				if v < 0 {
					return typedVal{v: math.Inf(-1), d: dim}, true
				}
				if v > 0 {
					return typedVal{v: 0, d: dim}, true
				}
				if math.Signbit(v) {
					return typedVal{v: math.Copysign(0, -1), d: dim}, true
				}
				return typedVal{v: 0, d: dim}, true
			default:
				if v < 0 || math.Signbit(v) {
					return typedVal{v: math.Copysign(0, -1), d: dim}, true
				}
				return typedVal{v: 0, d: dim}, true
			}
		}
		q := v / step
		switch roundMode {
		case "up":
			q = math.Ceil(q)
		case "down":
			q = math.Floor(q)
		case "to-zero":
			q = math.Trunc(q)
		default:
			q = math.Floor(q + 0.5)
		}
		return typedVal{v: q * step, d: dim}, true
	case "mod", "rem":
		if len(vals) != 2 {
			return typedVal{}, false
		}
		a, b, ok := p.s.comparable(vals[0], vals[1])
		if !ok {
			return typedVal{}, false
		}
		return typedVal{v: evaluateModRem(name == "mod", a.v, b.v), d: a.d}, true
	case "pow":
		if len(vals) != 2 || !vals[0].d.zero() || !vals[1].d.zero() {
			return typedVal{}, false
		}
		return typedVal{v: math.Pow(vals[0].v, vals[1].v)}, true
	case "exp":
		if len(vals) != 1 || !vals[0].d.zero() {
			return typedVal{}, false
		}
		return typedVal{v: math.Exp(vals[0].v)}, true
	case "log":
		if len(vals) == 1 && vals[0].d.zero() {
			return typedVal{v: math.Log(vals[0].v)}, true
		}
		if len(vals) == 2 && vals[0].d.zero() && vals[1].d.zero() {
			return typedVal{v: math.Log(vals[0].v) / math.Log(vals[1].v)}, true
		}
		return typedVal{}, false
	case "hypot":
		if len(vals) == 0 {
			return typedVal{}, false
		}
		for _, v := range vals[1:] {
			if !v.d.equal(vals[0].d) {
				return typedVal{}, false
			}
		}
		r := 0.0
		for _, v := range vals {
			r = math.Hypot(r, v.v)
		}
		return typedVal{v: r, d: vals[0].d}, true
	}
	return typedVal{}, false
}

func (p *typedParser) unitValue(f float64, unit string) (typedVal, bool) {
	switch unit {
	case "":
		return typedVal{v: f}, true
	case "%":
		return typedVal{v: f / 100, d: typedDim{pct: 1}}, true
	case "px":
		return typedVal{v: f, d: typedDim{length: 1}}, true
	case "cm":
		return typedVal{v: f * 96 / 2.54, d: typedDim{length: 1}}, true
	case "mm":
		return typedVal{v: f * 96 / 25.4, d: typedDim{length: 1}}, true
	case "q":
		return typedVal{v: f * 96 / 101.6, d: typedDim{length: 1}}, true
	case "in":
		return typedVal{v: f * 96, d: typedDim{length: 1}}, true
	case "pt":
		return typedVal{v: f * 96 / 72, d: typedDim{length: 1}}, true
	case "pc":
		return typedVal{v: f * 16, d: typedDim{length: 1}}, true
	case "em":
		h := mathFontSize(p.s.cs)
		return typedVal{v: f * h, d: typedDim{length: 1}}, true
	case "rem":
		h := 16.0
		if p.s.cs != nil {
			if p.s.cs.DomTree != nil {
				root := p.s.cs.DomTree.Root().Style()
				if _, ok := root.Declarations["font-size"]; ok {
					h = root.FontSize()
				} else if fs := mathFontSize(p.s.cs); fs > 0 && fs < h {
					h = fs
				}
			} else if fs := mathFontSize(p.s.cs); fs > 0 && fs < h {
				h = fs
			}
		}
		return typedVal{v: f * h, d: typedDim{length: 1}}, true
	case "ex", "ch":
		h := FontBaseSize * 0.5
		if p.s.cs != nil {
			h = mathFontSize(p.s.cs) * 0.5
		}
		return typedVal{v: f * h, d: typedDim{length: 1}}, true
	case "cap":
		h := FontBaseSize * 0.7
		if p.s.cs != nil {
			h = mathFontSize(p.s.cs) * 0.7
		}
		return typedVal{v: f * h, d: typedDim{length: 1}}, true
	case "ic":
		h := 16.0
		if p.s.cs != nil {
			h = mathFontSize(p.s.cs)
		}
		return typedVal{v: f * h, d: typedDim{length: 1}}, true
	case "lh":
		h := FontBaseSize
		if p.s.cs != nil {
			h = p.s.cs.LineHeight()
		}
		return typedVal{v: f * h, d: typedDim{length: 1}}, true
	case "rlh":
		h := FontBaseSize
		if p.s.cs != nil && p.s.cs.DomTree != nil {
			h = p.s.cs.DomTree.Root().Style().LineHeight()
		}
		return typedVal{v: f * h, d: typedDim{length: 1}}, true
	case "vw", "svi", "lvi", "dvi", "svw", "lvw", "dvw", "vi":
		vw, _ := viewportSize(p.s.cs)
		return typedVal{v: f * float64(vw) / 100, d: typedDim{length: 1}}, true
	case "vh", "svb", "lvb", "dvb", "svh", "lvh", "dvh", "vb":
		_, vh := viewportSize(p.s.cs)
		return typedVal{v: f * float64(vh) / 100, d: typedDim{length: 1}}, true
	case "vmin", "svmin", "lvmin", "dvmin":
		vw, vh := viewportSize(p.s.cs)
		m := vw
		if vh < m {
			m = vh
		}
		return typedVal{v: f * float64(m) / 100, d: typedDim{length: 1}}, true
	case "vmax", "svmax", "lvmax", "dvmax":
		vw, vh := viewportSize(p.s.cs)
		m := vw
		if vh > m {
			m = vh
		}
		return typedVal{v: f * float64(m) / 100, d: typedDim{length: 1}}, true
	case "cqw", "cqi":
		base := 0.0
		if p.s.cs != nil && p.s.cs.DomTree != nil {
			if parent, ok := p.s.cs.DomTree.Parent(); ok {
				base = float64(parent.Style().Width())
			}
		}
		if base <= 0 {
			base = float64(WindowWidth)
		}
		return typedVal{v: f * base / 100, d: typedDim{length: 1}}, true
	case "cqh", "cqb":
		base := 0.0
		if p.s.cs != nil && p.s.cs.DomTree != nil {
			if parent, ok := p.s.cs.DomTree.Parent(); ok {
				base = float64(parent.Style().Height())
			}
		}
		if base <= 0 {
			base = float64(WindowHeight)
		}
		return typedVal{v: f * base / 100, d: typedDim{length: 1}}, true
	case "cqmin":
		base := float64(WindowWidth)
		if p.s.cs != nil && p.s.cs.DomTree != nil {
			if parent, ok := p.s.cs.DomTree.Parent(); ok {
				base = float64(parent.Style().Width())
			}
		}
		return typedVal{v: f * base / 100, d: typedDim{length: 1}}, true
	case "cqmax":
		base := float64(WindowWidth)
		if p.s.cs != nil && p.s.cs.DomTree != nil {
			if parent, ok := p.s.cs.DomTree.Parent(); ok {
				base = float64(parent.Style().Width())
			}
		}
		return typedVal{v: f * base / 100, d: typedDim{length: 1}}, true
	case "deg":
		return typedVal{v: f, d: typedDim{angle: 1}, hint: "deg"}, true
	case "rad":
		return typedVal{v: f * 180 / math.Pi, d: typedDim{angle: 1}, hint: "rad"}, true
	case "grad":
		return typedVal{v: f * 0.9, d: typedDim{angle: 1}, hint: "grad"}, true
	case "turn":
		return typedVal{v: f * 360, d: typedDim{angle: 1}, hint: "turn"}, true
	case "s":
		return typedVal{v: f, d: typedDim{time: 1}, hint: "s"}, true
	case "ms":
		return typedVal{v: f / 1000, d: typedDim{time: 1}, hint: "ms"}, true
	case "fr":
		return typedVal{v: f, d: typedDim{fr: 1}}, true
	case "dppx", "x":
		return typedVal{v: f, d: typedDim{res: 1}, hint: "dppx"}, true
	case "dpi":
		return typedVal{v: f / 96, d: typedDim{res: 1}, hint: "dpi"}, true
	case "dpcm":
		return typedVal{v: f, d: typedDim{res: 1}, hint: "dpcm"}, true
	}
	return typedVal{}, false
}

// TypedArithmeticDimensionInvalid reports calc() expressions whose dimension
// algebra produces an impossible type, such as percent^3 divided by a length.
func TypedArithmeticDimensionInvalid(cs *Map, prop, value string) bool {
	if !strings.Contains(value, "*") || !strings.Contains(value, "%") {
		return false
	}
	s := &typedSimplifier{cs: cs, prop: strings.ToLower(strings.TrimSpace(prop)), computed: true}
	low := strings.ToLower(value)
	for i := 0; i+4 <= len(value); i++ {
		if !strings.HasPrefix(low[i:], "calc(") {
			continue
		}
		end := matchParen(value, i+len("calc")-1)
		if end < 0 {
			continue
		}
		inner := value[i+len("calc(") : end]
		if !strings.Contains(inner, "*") {
			continue
		}
		v, ok := s.evalExpr(inner)
		if !ok {
			continue
		}
		if _, ok := s.format(v); !ok {
			return true
		}
	}
	return false
}

// PercentResolvesForProperty reports whether percentages in a math expression
// are resolved to used values for the given property.
func PercentResolvesForProperty(prop string) bool {
	prop = strings.ToLower(strings.TrimSpace(prop))
	for _, p := range []string{"margin-", "padding-", "border-", "inset-", "scroll-margin-", "scroll-padding-"} {
		if strings.HasPrefix(prop, p) {
			return true
		}
	}
	switch prop {
	case "top", "right", "bottom", "left", "width", "min-width", "max-width", "height", "min-height", "max-height":
		return true
	}
	return false
}

// SimplifyAbsoluteMath evaluates math functions that only use absolute units,
// where no element context is needed, while preserving a calc() wrapper for
// top-level calc expressions.
func SimplifyAbsoluteMath(cs *Map, prop, value string) string {
	if !ContainsMathFunction(value) {
		return value
	}
	low := strings.ToLower(value)
	for _, u := range []string{"%", "em", "rem", "ex", "ch", "cap", "ic", "lh", "rlh", "vw", "vh", "vmin", "vmax", "vi", "vb", "cq"} {
		if strings.Contains(low, u) {
			return value
		}
	}
	res := SimplifyComputedMath(cs, prop, value)
	if res == value {
		return value
	}
	if strings.HasPrefix(strings.ToLower(strings.TrimSpace(value)), "calc(") && !strings.Contains(strings.ToLower(res), "calc(") {
		return "calc(" + res + ")"
	}
	return res
}

func additivePercentMinMax(inner string) bool {
	if !strings.Contains(inner, "%") || !strings.Contains(inner, "+") {
		return false
	}
	if strings.Contains(inner, "-") || strings.Contains(inner, "*") || strings.Contains(inner, "/") {
		return false
	}
	return strings.Contains(inner, "min(") || strings.Contains(inner, "max(") || strings.Contains(inner, "clamp(")
}

// PercentUsedValueProperty reports box-model properties whose computed style
// exposes percentages as used pixel values.
func PercentUsedValueProperty(prop string) bool {
	prop = strings.ToLower(strings.TrimSpace(prop))
	for _, p := range []string{"margin-", "padding-", "inset-", "scroll-margin-", "scroll-padding-"} {
		if strings.HasPrefix(prop, p) {
			return true
		}
	}
	switch prop {
	case "top", "right", "bottom", "left":
		return true
	}
	return false
}
