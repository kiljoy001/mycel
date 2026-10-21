package style

import (
	"math"
	"strconv"
	"strings"
)

type specialParser struct {
	s string
	i int
}

func (p *specialParser) skip() {
	for p.i < len(p.s) && (p.s[p.i] == ' ' || p.s[p.i] == '\t' || p.s[p.i] == '\n' || p.s[p.i] == '\r') {
		p.i++
	}
}

func (p *specialParser) ident() string {
	start := p.i
	for p.i < len(p.s) {
		c := p.s[p.i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_' || c == '-' {
			p.i++
		} else {
			break
		}
	}
	return strings.ToLower(p.s[start:p.i])
}

func normalizeSpecialUnit(u string) string {
	switch strings.ToLower(u) {
	case "in", "cm", "mm", "q", "pt", "pc":
		return "px"
	case "ms":
		return "s"
	case "rad", "grad", "turn":
		return "deg"
	case "x", "dpi", "dpcm":
		return "dppx"
	}
	return strings.ToLower(u)
}

func (p *specialParser) number() (float64, string, bool) {
	p.skip()
	start := p.i
	for p.i < len(p.s) {
		c := p.s[p.i]
		if (c >= '0' && c <= '9') || c == '.' {
			p.i++
		} else if (c == 'e' || c == 'E') && p.i+1 < len(p.s) {
			p.i += 2
		} else {
			break
		}
	}
	if p.i == start {
		return 0, "", false
	}
	f, err := strconv.ParseFloat(p.s[start:p.i], 64)
	if err != nil {
		return 0, "", false
	}
	if p.i < len(p.s) && p.s[p.i] == '%' {
		p.i++
		return f, "%", true
	}
	u := strings.ToLower(p.ident())
	switch u {
	case "rad":
		f = f * 180 / math.Pi
		u = "deg"
	case "grad":
		f = f * 0.9
		u = "deg"
	case "turn":
		f = f * 360
		u = "deg"
	case "ms":
		f = f / 1000
		u = "s"
	case "cm":
		f = f * 96 / 2.54
		u = "px"
	case "mm":
		f = f * 96 / 25.4
		u = "px"
	case "q":
		f = f * 96 / 101.6
		u = "px"
	case "in":
		f = f * 96
		u = "px"
	case "pt":
		f = f * 96 / 72
		u = "px"
	case "pc":
		f = f * 16
		u = "px"
	case "dpi":
		u = "dppx"
	case "dpcm":
		f = f * 2.54
		u = "dppx"
	case "x":
		u = "dppx"
	}
	return f, u, true
}

func (p *specialParser) expr() (float64, string, bool) {
	return p.add()
}

func (p *specialParser) add() (float64, string, bool) {
	v, u, ok := p.mul()
	if !ok {
		return 0, "", false
	}
	for {
		p.skip()
		if p.i >= len(p.s) || (p.s[p.i] != '+' && p.s[p.i] != '-') {
			break
		}
		op := p.s[p.i]
		p.i++
		v2, u2, ok := p.mul()
		if !ok {
			return 0, "", false
		}
		if u != "" && u2 != "" && u != u2 {
			if math.IsInf(v, 0) || math.IsNaN(v) || math.IsInf(v2, 0) || math.IsNaN(v2) {
				u = "px"
			} else {
				return 0, "", false
			}
		} else if u == "" {
			u = u2
		}
		if op == '+' {
			v += v2
		} else {
			v -= v2
		}
	}
	return v, u, true
}

func (p *specialParser) mul() (float64, string, bool) {
	v, u, ok := p.unary()
	if !ok {
		return 0, "", false
	}
	for {
		p.skip()
		if p.i >= len(p.s) || (p.s[p.i] != '*' && p.s[p.i] != '/') {
			break
		}
		op := p.s[p.i]
		p.i++
		v2, u2, ok := p.unary()
		if !ok {
			return 0, "", false
		}
		if op == '*' {
			if u != "" && u2 != "" {
				return 0, "", false
			}
			if u == "" {
				u = u2
			}
			v *= v2
		} else {
			if u2 != "" {
				return 0, "", false
			}
			v /= v2
		}
	}
	return v, u, true
}

func (p *specialParser) unary() (float64, string, bool) {
	p.skip()
	if p.i < len(p.s) && (p.s[p.i] == '+' || p.s[p.i] == '-') {
		op := p.s[p.i]
		p.i++
		v, u, ok := p.unary()
		if !ok {
			return 0, "", false
		}
		if op == '-' {
			v = -v
		}
		return v, u, true
	}
	if p.i < len(p.s) && p.s[p.i] == '(' {
		p.i++
		v, u, ok := p.expr()
		p.skip()
		if !ok || p.i >= len(p.s) || p.s[p.i] != ')' {
			return 0, "", false
		}
		p.i++
		return v, u, true
	}
	if p.i < len(p.s) && ((p.s[p.i] >= 'a' && p.s[p.i] <= 'z') || (p.s[p.i] >= 'A' && p.s[p.i] <= 'Z')) {
		name := p.ident()
		switch name {
		case "nan":
			return math.NaN(), "", true
		case "infinity":
			return math.Inf(1), "", true
		case "pi":
			return math.Pi, "", true
		case "e":
			return math.E, "", true
		case "min", "max", "clamp":
			p.skip()
			if p.i >= len(p.s) || p.s[p.i] != '(' {
				return 0, "", false
			}
			p.i++
			var vals []float64
			unit := ""
			for {
				v, u, ok := p.expr()
				if !ok {
					return 0, "", false
				}
				if unit == "" {
					unit = u
				} else if u != "" && u != unit {
					// Mixed units are still valid for NaN propagation; use px
					// for length-like values.
					switch u {
					case "px", "%", "em", "rem", "cm", "mm", "in", "pt", "pc", "q":
						unit = "px"
					default:
						return 0, "", false
					}
				}
				vals = append(vals, v)
				p.skip()
				if p.i < len(p.s) && p.s[p.i] == ',' {
					p.i++
					continue
				}
				if p.i < len(p.s) && p.s[p.i] == ')' {
					p.i++
					break
				}
				return 0, "", false
			}
			if len(vals) == 0 {
				return 0, "", false
			}
			res := vals[0]
			for _, v := range vals {
				if math.IsNaN(v) {
					res = math.NaN()
				}
			}
			if name == "min" {
				for _, v := range vals {
					if v < res || math.IsNaN(v) {
						res = v
					}
				}
			} else if name == "max" {
				for _, v := range vals {
					if v > res || math.IsNaN(v) {
						res = v
					}
				}
			} else {
				if len(vals) != 3 {
					return 0, "", false
				}
				res = math.Min(math.Max(vals[0], vals[1]), vals[2])
				if math.IsNaN(vals[0]) || math.IsNaN(vals[1]) || math.IsNaN(vals[2]) {
					res = math.NaN()
				}
			}
			return res, unit, true
		}
		return 0, "", false
	}
	return p.number()
}

func evalSpecialExpression(expr string) (float64, string, bool) {
	p := &specialParser{s: expr}
	v, u, ok := p.expr()
	p.skip()
	if !ok || p.i != len(p.s) {
		return 0, "", false
	}
	return v, u, true
}

func formatSpecialCalc(v float64, unit string) string {
	if math.IsNaN(v) {
		if unit == "" {
			return "calc(NaN)"
		}
		return "calc(NaN * 1" + unit + ")"
	}
	if math.IsInf(v, 0) {
		s := "infinity"
		if v < 0 {
			s = "-infinity"
		}
		if unit == "" {
			return "calc(" + s + ")"
		}
		return "calc(" + s + " * 1" + unit + ")"
	}
	n := formatMathNumber(v)
	if unit != "" {
		n += unit
	}
	return "calc(" + n + ")"
}

func ResolveSpecialCalc(value string) (float64, string, bool) {
	s := strings.TrimSpace(value)
	low := strings.ToLower(s)
	if !strings.HasPrefix(low, "calc(") || !strings.HasSuffix(low, ")") {
		return 0, "", false
	}
	inner := s[len("calc(") : len(s)-1]
	v, u, ok := evalSpecialExpression(inner)
	if !ok {
		return 0, "", false
	}
	if strings.Contains(strings.ToLower(inner), "nan") || strings.Contains(strings.ToLower(inner), "infinity") || math.IsNaN(v) || math.IsInf(v, 0) {
		return v, u, true
	}
	return 0, "", false
}

func FormatComputedSpecial(prop string, v float64, unit string) string {
	isTime := false
	isNumber := false
	switch prop {
	case "animation-duration", "transition-duration", "animation-delay", "transition-delay":
		isTime = true
	case "scale", "opacity", "z-index", "order", "flex-grow", "flex-shrink", "line-height":
		isNumber = true
	}
	if math.IsNaN(v) {
		if isTime {
			return "0s"
		}
		if isNumber {
			return "0"
		}
		return "0px"
	}
	if math.IsInf(v, 0) {
		x := 1e9
		if v < 0 {
			x = -1e9
		}
		if isTime {
			return strconv.FormatFloat(x, 'g', -1, 64) + "s"
		}
		if isNumber {
			return strconv.FormatFloat(x, 'g', -1, 64)
		}
		return strconv.FormatFloat(x, 'g', -1, 64) + "px"
	}
	if unit == "%" {
		return formatMathNumber(v) + "%"
	}
	if unit != "" {
		return formatMathNumber(v) + unit
	}
	return formatMathNumber(v)
}

func ResolveSpecialFunction(value string) (float64, string, bool) {
	if !strings.Contains(strings.ToLower(value), "nan") && !strings.Contains(strings.ToLower(value), "infinity") {
		return 0, "", false
	}
	return evalSpecialExpression(value)
}
