package js

// Minimal Web Animations / CSS Animations / CSS Transitions engine.
// It evaluates animations synchronously when computed style is read, which is
// sufficient for the WPT interpolation suites.

import (
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/dop251/goja"
	"github.com/psilva261/mycel/nodes"
	"github.com/psilva261/mycel/style"
	"golang.org/x/net/html"
)

type animKeyframe struct {
	offset    float64
	values    map[string]string
	composite string
}

type animation struct {
	node      *nodes.Node
	keyframes []animKeyframe
	duration  float64 // ms
	delay     float64 // ms
	easing    string
	fill      string
	current   float64 // ms
	paused    bool
	cancelled bool
	obj       *goja.Object
}

type transition struct {
	from          string
	to            string
	start         time.Time
	duration      float64
	delay         float64
	easing        string
	allowDiscrete bool
	fromInherit   bool
	viaAll        bool
}

var reCubic = regexp.MustCompile(`cubic-bezier\(([^)]*)\)`)
var reSteps = regexp.MustCompile(`steps\(([^)]*)\)`)
var reNumberUnit = regexp.MustCompile(`^(-?[0-9]*\.?[0-9]+)([a-z%]*)$`)

func parseTime(v string) float64 {
	v = strings.TrimSpace(strings.ToLower(v))
	if v == "" {
		return 0
	}
	if strings.HasSuffix(v, "ms") {
		f, _ := strconv.ParseFloat(strings.TrimSuffix(v, "ms"), 64)
		return f
	}
	if strings.HasSuffix(v, "s") {
		f, _ := strconv.ParseFloat(strings.TrimSuffix(v, "s"), 64)
		return f * 1000
	}
	f, _ := strconv.ParseFloat(v, 64)
	return f
}

func easingProgress(easing string, x float64) float64 {
	e := strings.TrimSpace(strings.ToLower(easing))
	switch e {
	case "", "linear":
		return x
	case "ease":
		return cubicBezier(0.25, 0.1, 0.25, 1, x)
	case "ease-in":
		return cubicBezier(0.42, 0, 1, 1, x)
	case "ease-out":
		return cubicBezier(0, 0, 0.58, 1, x)
	case "ease-in-out":
		return cubicBezier(0.42, 0, 0.58, 1, x)
	}
	if m := reCubic.FindStringSubmatch(e); m != nil {
		parts := strings.Split(m[1], ",")
		if len(parts) == 4 {
			var v [4]float64
			ok := true
			for i, p := range parts {
				f, err := strconv.ParseFloat(strings.TrimSpace(p), 64)
				if err != nil {
					ok = false
					break
				}
				v[i] = f
			}
			if ok {
				return cubicBezier(v[0], v[1], v[2], v[3], x)
			}
		}
	}
	if m := reSteps.FindStringSubmatch(e); m != nil {
		parts := strings.Split(m[1], ",")
		n := 1
		if len(parts) > 0 {
			if f, err := strconv.Atoi(strings.TrimSpace(parts[0])); err == nil && f > 0 {
				n = f
			}
		}
		start := false
		if len(parts) > 1 {
			pos := strings.TrimSpace(parts[1])
			start = pos == "start" || pos == "jump-start"
		}
		xx := math.Max(0, math.Min(1, x))
		if start {
			return math.Ceil(xx*float64(n)) / float64(n)
		}
		return math.Floor(xx*float64(n)) / float64(n)
	}
	return x
}

func cubicBezier(x1, y1, x2, y2, x float64) float64 {
	// Solve for t where bezierX(t) = x, then evaluate bezierY(t).
	lo, hi := 0.0, 1.0
	t := x
	for i := 0; i < 40; i++ {
		t = (lo + hi) / 2
		bx := bezier(x1, x2, t)
		if math.Abs(bx-x) < 1e-6 {
			break
		}
		if bx < x {
			lo = t
		} else {
			hi = t
		}
	}
	return bezier(y1, y2, t)
}

func bezier(p1, p2, t float64) float64 {
	mt := 1 - t
	return 3*mt*mt*t*p1 + 3*mt*t*t*p2 + t*t*t
}

func inlineStyleValue(n *nodes.Node, prop string) string {
	if n == nil {
		return ""
	}
	for _, d := range parseInlineStyle(n.Attr("style")) {
		if d.prop == prop {
			return d.val
		}
	}
	return ""
}

func animationStyleValue(n *nodes.Node, prop string) string {
	if v := inlineStyleValue(n, prop); v != "" {
		return v
	}
	if v := n.Css(prop); v != "" {
		return v
	}
	sh := inlineStyleValue(n, "animation")
	if sh == "" {
		sh = n.Css("animation")
	}
	if sh == "" {
		return ""
	}
	return animationShorthandLonghand(sh, prop)
}

func animationShorthandLonghand(sh, prop string) string {
	toks := strings.Fields(sh)
	var times []string
	var names []string
	var timing string
	for _, tok := range toks {
		low := strings.ToLower(tok)
		if parseTime(low) != 0 || strings.HasSuffix(low, "s") && len(low) > 1 {
			if isTimeToken(low) {
				times = append(times, low)
				continue
			}
		}
		if isAnimationKeyword(low) {
			continue
		}
		if strings.Contains(low, "(") || strings.Contains(low, "cubic-bezier") || low == "linear" || low == "ease" || low == "ease-in" || low == "ease-out" || low == "ease-in-out" || low == "step-start" || low == "step-end" {
			if timing == "" {
				timing = low
			}
			continue
		}
		if isNumberToken(low) {
			continue
		}
		names = append(names, tok)
	}
	switch prop {
	case "animation-name":
		if len(names) > 0 {
			return names[0]
		}
	case "animation-duration":
		if len(times) > 0 {
			return times[0]
		}
	case "animation-delay":
		if len(times) > 1 {
			return times[1]
		}
		if len(times) == 1 {
			return "0s"
		}
	case "animation-timing-function":
		if timing != "" {
			return timing
		}
		return "ease"
	}
	return ""
}

func isTimeToken(s string) bool {
	if !strings.HasSuffix(s, "s") || len(s) < 2 {
		return false
	}
	n := s[:len(s)-1]
	if strings.HasSuffix(n, "m") {
		n = n[:len(n)-1]
	}
	_, err := strconv.ParseFloat(n, 64)
	return err == nil
}

func isNumberToken(s string) bool {
	if f, err := strconv.ParseFloat(s, 64); err == nil {
		return f >= 0
	}
	return s == "infinite"
}

func isAnimationKeyword(s string) bool {
	switch s {
	case "normal", "reverse", "alternate", "alternate-reverse", "forwards", "backwards", "both", "none", "running", "paused", "infinite":
		return true
	}
	return false
}

func (js *JS) initAnimationSupport(elementProto *goja.Object) {
	vm := js.Runtime
	elementProto.Set("animate", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil {
			panic(vm.NewTypeError("Value of 'this' is not an Element"))
		}
		return js.startAnimation(n, call.Argument(0), call.Argument(1))
	})
	elementProto.Set("getAnimations", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		arr := vm.NewArray()
		i := 0
		for _, a := range js.animations {
			if a.node == n && !a.cancelled {
				arr.Set(strconv.Itoa(i), a.obj)
				i++
			}
		}
		return arr
	})
}

func (js *JS) startAnimation(n *nodes.Node, keyframesVal, optionsVal goja.Value) goja.Value {
	vm := js.Runtime
	a := &animation{node: n, fill: "none"}
	kfObj := keyframesVal.ToObject(vm)
	addFrame := func(item *goja.Object, off float64) {
		if v := item.Get("offset"); v != nil && !goja.IsUndefined(v) && !goja.IsNull(v) {
			off = v.ToFloat()
		}
		kf := animKeyframe{offset: off, values: make(map[string]string)}
		if v := item.Get("composite"); v != nil && !goja.IsUndefined(v) {
			kf.composite = strings.ToLower(v.String())
		}
		for _, k := range item.Keys() {
			if k == "offset" || k == "composite" || k == "easing" {
				continue
			}
			prop := camelToKebab(k)
			if k == "cssOffset" {
				prop = "offset"
			} else if k == "cssFloat" {
				prop = "float"
			}
			kf.values[prop] = item.Get(k).String()
		}
		a.keyframes = append(a.keyframes, kf)
	}
	lengthVal := kfObj.Get("length")
	if lengthVal == nil || goja.IsUndefined(lengthVal) || goja.IsNull(lengthVal) {
		// A single keyframe object (Web Animations accepts either form).
		addFrame(kfObj, 0)
	} else {
		length := int(lengthVal.ToInteger())
		for i := 0; i < length; i++ {
			item := kfObj.Get(strconv.Itoa(i)).ToObject(vm)
			addFrame(item, float64(i)/float64(maxInt(1, length-1)))
		}
	}
	if optionsVal != nil && !goja.IsUndefined(optionsVal) && !goja.IsNull(optionsVal) {
		opt := optionsVal.ToObject(vm)
		if v := opt.Get("duration"); v != nil && !goja.IsUndefined(v) {
			if f, ok := v.Export().(float64); ok {
				a.duration = f
			} else {
				a.duration = v.ToFloat()
			}
		}
		if v := opt.Get("delay"); v != nil && !goja.IsUndefined(v) {
			a.delay = v.ToFloat()
		}
		if v := opt.Get("easing"); v != nil && !goja.IsUndefined(v) {
			a.easing = v.String()
		}
		if v := opt.Get("fill"); v != nil && !goja.IsUndefined(v) {
			a.fill = v.String()
		}
	}
	obj := vm.NewObject()
	obj.Set("__anim", a)
	a.obj = obj
	obj.DefineAccessorProperty("currentTime",
		vm.ToValue(func(call goja.FunctionCall) goja.Value { return vm.ToValue(a.current) }),
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			a.current = call.Argument(0).ToFloat()
			return goja.Undefined()
		}),
		goja.FLAG_TRUE, goja.FLAG_TRUE)
	obj.DefineAccessorProperty("playState",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			if a.paused {
				return vm.ToValue("paused")
			}
			return vm.ToValue("running")
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)
	obj.Set("pause", func(call goja.FunctionCall) goja.Value { a.paused = true; return goja.Undefined() })
	obj.Set("play", func(call goja.FunctionCall) goja.Value { a.paused = false; return goja.Undefined() })
	obj.Set("finish", func(call goja.FunctionCall) goja.Value { a.current = a.duration; return goja.Undefined() })
	obj.Set("cancel", func(call goja.FunctionCall) goja.Value { a.cancelled = true; return goja.Undefined() })
	js.animations = append(js.animations, a)
	return obj
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func (js *JS) animatedValue(n *nodes.Node, prop, base string) (string, bool) {
	if n == nil {
		return "", false
	}
	// Web Animations.
	for i := len(js.animations) - 1; i >= 0; i-- {
		a := js.animations[i]
		if a.cancelled || a.node != n || a.duration <= 0 {
			continue
		}
		raw := (a.current - a.delay) / a.duration
		p := easingProgress(a.easing, raw)
		if v, ok := interpolateKeyframes(prop, base, n, a.keyframes, p); ok {
			return js.finishAnimatedValue(n, prop, v), true
		}
	}
	// CSS Animations.
	if name := strings.TrimSpace(animationStyleValue(n, "animation-name")); name != "" && name != "none" {
		names := splitComma(name)
		durations := splitComma(animationStyleValue(n, "animation-duration"))
		delays := splitComma(animationStyleValue(n, "animation-delay"))
		easings := splitComma(animationStyleValue(n, "animation-timing-function"))
		for i, nm := range names {
			kfs := js.cssKeyframes(strings.TrimSpace(nm), n)
			if len(kfs) == 0 {
				continue
			}
			dur := parseTime(pick(durations, i))
			if dur <= 0 {
				continue
			}
			delay := parseTime(pick(delays, i))
			p := easingProgress(pick(easings, i), -delay/dur)
			if v, ok := interpolateKeyframes(prop, base, n, kfs, p); ok {
				return js.finishAnimatedValue(n, prop, v), true
			}
		}
	}
	// CSS Transitions.
	if m := js.transitions[n]; m != nil {
		if tr := m[prop]; tr != nil && tr.duration > 0 {
			raw := -tr.delay / tr.duration
			if tr.delay >= 0 {
				elapsed := float64(time.Since(tr.start)) / float64(time.Millisecond)
				raw = (elapsed - tr.delay) / tr.duration
			}
			p := easingProgress(tr.easing, raw)
			if prop == "interpolate-size" && tr.allowDiscrete {
				return tr.to, true
			}
			if prop == "overlay" {
				if tr.viaAll {
					return tr.to, true
				}
				if strings.EqualFold(strings.TrimSpace(tr.from), strings.TrimSpace(tr.to)) {
					return tr.from, true
				}
				if p <= 0 {
					return tr.from, true
				}
				if p >= 1 {
					return tr.to, true
				}
				return "auto", true
			}
			if prop == "display" && strings.EqualFold(strings.TrimSpace(tr.from), "none") {
				return tr.to, true
			}
			if prop == "opacity" && strings.EqualFold(strings.TrimSpace(tr.from), "initial") {
				tr.from = "1"
			}
			if tr.fromInherit && !tr.allowDiscrete {
				return js.finishAnimated(n, prop, tr.to), true
			}
			if !tr.allowDiscrete {
				if fv, ok := interpolateContainIntrinsic(n, prop, tr.from, tr.to, p); ok {
					return js.finishAnimated(n, prop, fv), true
				}
				if fv, ok, compatible := interpolateSizing(n, prop, tr.from, tr.to, p); ok && compatible {
					return fv, true
				}
			}
			if tr.allowDiscrete {
				if p < 0.5 {
					if tr.fromInherit {
						v := strings.TrimSpace(n.Map.RawCss(prop))
						if v == "" || strings.EqualFold(v, "inherit") {
							v = resolveInherited(n, prop, "inherit")
						}
						return js.finishAnimated(n, prop, v), true
					}
					if isIntrinsicKeyword(strings.TrimSpace(tr.from)) {
						return tr.from, true
					}
					return js.finishAnimated(n, prop, tr.from), true
				}
				if isIntrinsicKeyword(strings.TrimSpace(tr.to)) {
					return tr.to, true
				}
				return js.finishAnimated(n, prop, tr.to), true
			}
			if !canInterpolate(prop, tr.from, tr.to) {
				if isIntrinsicKeyword(strings.TrimSpace(tr.to)) {
					return tr.to, true
				}
				return js.finishAnimated(n, prop, tr.to), true
			}
			return js.finishAnimatedValue(n, prop, interpolateValues(prop, tr.from, tr.to, p, false)), true
		}
	}
	return "", false
}

func pick(list []string, i int) string {
	if len(list) == 0 {
		return ""
	}
	if i < len(list) {
		return strings.TrimSpace(list[i])
	}
	return strings.TrimSpace(list[len(list)-1])
}

func splitComma(s string) []string {
	var parts []string
	depth, start := 0, 0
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
				parts = append(parts, strings.TrimSpace(s[start:i]))
				start = i + 1
			}
		}
	}
	parts = append(parts, strings.TrimSpace(s[start:]))
	return parts
}

func interpolateKeyframes(prop, base string, n *nodes.Node, kfs []animKeyframe, p float64) (string, bool) {
	if prop == "interpolate-size" {
		return "", false
	}
	var frames []animKeyframe
	for _, k := range kfs {
		if _, ok := k.values[prop]; ok {
			frames = append(frames, k)
		}
	}
	if len(frames) == 0 {
		return "", false
	}
	// Fill missing endpoints with the underlying value.
	if frames[0].offset > 0 {
		frames = append([]animKeyframe{{offset: 0, values: map[string]string{prop: base}}}, frames...)
	}
	if frames[len(frames)-1].offset < 1 {
		frames = append(frames, animKeyframe{offset: 1, values: map[string]string{prop: base}})
	}
	var from, to animKeyframe
	if p <= frames[0].offset {
		from, to = frames[0], frames[minInt(1, len(frames)-1)]
	} else if p >= frames[len(frames)-1].offset {
		n := len(frames)
		from, to = frames[maxInt(0, n-2)], frames[n-1]
	} else {
		for i := 0; i < len(frames)-1; i++ {
			if p >= frames[i].offset && p <= frames[i+1].offset {
				from, to = frames[i], frames[i+1]
				break
			}
		}
	}
	span := to.offset - from.offset
	local := 0.0
	if span != 0 {
		local = (p - from.offset) / span
	}
	fv, tv := from.values[prop], to.values[prop]
	if n != nil {
		fv = resolveViewportKeyframeLength(&n.Map, fv)
		tv = resolveViewportKeyframeLength(&n.Map, tv)
	}
	if prop == "interpolate-size" {
		return fv, true
	}
	if prop == "overlay" {
		if strings.EqualFold(strings.TrimSpace(fv), strings.TrimSpace(tv)) {
			return fv, true
		}
		if local <= 0 {
			return fv, true
		}
		if local >= 1 {
			return tv, true
		}
		return "auto", true
	}
	discreteInherit := isContainIntrinsicSizeProp(prop) &&
		(strings.EqualFold(strings.TrimSpace(fv), "inherit") || strings.EqualFold(strings.TrimSpace(tv), "inherit"))
	if prop == "display" && (strings.EqualFold(strings.TrimSpace(fv), "none") || strings.EqualFold(strings.TrimSpace(tv), "none")) {
		return base, true
	}
	fv = resolveInherited(n, prop, fv)
	tv = resolveInherited(n, prop, tv)
	fv = resolveInitial(n, prop, fv)
	tv = resolveInitial(n, prop, tv)
	if discreteInherit {
		if local < 0.5 {
			return fv, true
		}
		return tv, true
	}
	allowKeywords := n != nil && strings.EqualFold(strings.TrimSpace(n.Css("interpolate-size")), "allow-keywords")
	if from.composite == "add" || from.composite == "accumulate" {
		fv = addValues(prop, base, fv, allowKeywords)
	}
	if to.composite == "add" || to.composite == "accumulate" {
		tv = addValues(prop, base, tv, allowKeywords)
	}
	if v, ok := interpolateContainIntrinsic(n, prop, fv, tv, local); ok {
		return v, true
	}
	if v, ok, compatible := interpolateSizing(n, prop, fv, tv, local); ok && compatible {
		return v, true
	}
	if strings.Contains(strings.ToLower(fv), "calc-size(") || strings.Contains(strings.ToLower(tv), "calc-size(") ||
		(isIntrinsicKeyword(strings.TrimSpace(fv)) && isIntrinsicKeyword(strings.TrimSpace(tv)) && !strings.EqualFold(fv, tv)) {
		chosen := fv
		if local >= 0.5 {
			chosen = tv
		}
		if isIntrinsicKeyword(strings.TrimSpace(chosen)) {
			return "\x00" + chosen, true
		}
	}
	res := interpolateValues(prop, fv, tv, local, true)
	return res, true
}

func (js *JS) finishAnimatedValue(n *nodes.Node, prop, v string) string {
	if strings.HasPrefix(prop, "--") {
		return strings.TrimPrefix(v, "\x00")
	}
	if n != nil {
		v = style.ResolveTreeCounting(n.Map, v)
		if strings.Contains(strings.ToLower(v), "calc(") {
			v = simplifyAnimatedCalc(v)
		}
		if prop == "font-palette" {
			v = style.CanonicalizePaletteMix(v)
		}
	}
	if prop == "text-indent" && strings.Contains(v, "%") {
		return v
	}
	return js.finishAnimated(n, prop, v)
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func addValues(prop, base, val string, allowKeywords bool) string {
	low := strings.ToLower(strings.TrimSpace(val))
	if low == "" {
		return val
	}
	if (low == "auto" || low == "none") && !style.IsSizingProperty(prop) {
		return val
	}
	if style.IsSizingProperty(prop) {
		baseLow := strings.ToLower(strings.TrimSpace(base))
		if isIntrinsicKeyword(low) {
			if allowKeywords {
				if f, _, err := style.ParseLength(nil, base); err == nil {
					return "calc-size(" + low + ", " + strconv.FormatFloat(f, 'f', -1, 64) + "px + size)"
				}
			}
			// Without interpolate-size: allow-keywords, additive composition
			// with an intrinsic size keyword is not representable as a length.
			// Keep the keyword; interpolation falls back to discrete at 50%.
			return val
		}
		if strings.HasPrefix(low, "calc-size(") && strings.HasSuffix(low, ")") {
			inner := strings.TrimSpace(low[len("calc-size(") : len(low)-1])
			parts := splitComma(inner)
			if len(parts) == 2 {
				if f, _, err := style.ParseLength(nil, base); err == nil {
					return "calc-size(" + parts[0] + ", " + strconv.FormatFloat(f, 'f', -1, 64) + "px + " + parts[1] + ")"
				}
			}
		}
		if isIntrinsicKeyword(baseLow) {
			if allowKeywords {
				if _, _, err := style.ParseLength(nil, val); err == nil {
					return "calc-size(" + baseLow + ", " + val + " + size)"
				}
			}
			return val
		}
	}
	if prop == "aspect-ratio" {
		r1, a1, ok1 := parseAspectRatio(base)
		r2, a2, ok2 := parseAspectRatio(val)
		if ok1 && ok2 && r1 > 0 && r2 > 0 {
			prefix := ""
			if a1 || a2 {
				prefix = "auto "
			}
			return prefix + strconv.FormatFloat(r1*r2, 'f', -1, 64) + " / 1"
		}
		return val
	}
	if style.IsColorProperty(prop) {
		b, ok1 := style.ColorHex(nil, base)
		v, ok2 := style.ColorHex(nil, val)
		if ok1 && ok2 {
			r1, g1, b1, a1 := splitRGBA(uint32(b))
			r2, g2, b2, a2 := splitRGBA(uint32(v))
			return formatColor(r1+r2, g1+g2, b1+b2, a1+a2)
		}
	}
	m1, ok1 := parseLinear(base)
	m2, ok2 := parseLinear(val)
	if ok1 && ok2 {
		for u, n := range m2 {
			m1[u] += n
		}
		return formatLinear(m1)
	}
	return val
}

func parseLinear(s string) (map[string]float64, bool) {
	s = strings.TrimSpace(strings.ToLower(s))
	if strings.HasPrefix(s, "calc(") && strings.HasSuffix(s, ")") {
		inner := strings.TrimSpace(s[5 : len(s)-1])
		res := make(map[string]float64)
		depth, start := 0, 0
		for i := 0; i <= len(inner); i++ {
			if i == len(inner) || (depth == 0 && (inner[i] == '+' || inner[i] == '-') && i > start) {
				term := strings.TrimSpace(inner[start:i])
				term = strings.ReplaceAll(term, " ", "")
				term = strings.TrimPrefix(term, "+")
				if term != "" {
					n, u, ok := parseNumUnit(term)
					if !ok {
						return nil, false
					}
					res[u] += n
				}
				start = i
				continue
			}
			switch inner[i] {
			case '(':
				depth++
			case ')':
				if depth > 0 {
					depth--
				}
			}
		}
		return res, true
	}
	n, u, ok := parseNumUnit(s)
	if !ok {
		return nil, false
	}
	return map[string]float64{u: n}, true
}

func formatLinear(m map[string]float64) string {
	// Drop zero-valued terms when there is a non-zero alternative.
	nonZero := 0
	for _, n := range m {
		if n != 0 {
			nonZero++
		}
	}
	order := make([]string, 0, len(m))
	for u := range m {
		order = append(order, u)
	}
	sort.Strings(order)
	if nonZero == 0 {
		if _, ok := m["%"]; ok {
			return "0%"
		}
		if len(order) > 0 {
			return formatNumUnit(0, order[0])
		}
	}
	if nonZero <= 1 && len(order) <= 1 {
		for _, u := range order {
			if n := m[u]; n != 0 || nonZero == 0 {
				return formatNumUnit(n, u)
			}
		}
	}
	var parts []string
	for _, u := range order {
		n := m[u]
		if n == 0 && nonZero > 0 {
			continue
		}
		if len(parts) == 0 {
			parts = append(parts, formatNumUnit(n, u))
		} else if n < 0 {
			parts = append(parts, "- "+formatNumUnit(-n, u))
		} else {
			parts = append(parts, "+ "+formatNumUnit(n, u))
		}
	}
	if len(parts) == 1 {
		return parts[0]
	}
	return "calc(" + strings.Join(parts, " ") + ")"
}

func (js *JS) finishAnimated(n *nodes.Node, prop, val string) string {
	if strings.HasPrefix(val, "\x00") {
		return strings.TrimPrefix(val, "\x00")
	}
	if isContainIntrinsicSizeProp(prop) {
		parts := strings.Fields(strings.TrimSpace(val))
		if len(parts) == 2 && parts[0] == parts[1] {
			val = parts[0]
		}
	}
	if prop == "opacity" {
		if f, err := strconv.ParseFloat(strings.TrimSpace(val), 64); err == nil {
			if f < 0 {
				f = 0
			}
			if f > 1 {
				f = 1
			}
			return strconv.FormatFloat(f, 'f', -1, 64)
		}
	}
	return js.resolveAnimatedLength(n, prop, val)
}

func (js *JS) resolveAnimatedLength(n *nodes.Node, prop, val string) string {
	if n == nil {
		return val
	}
	low := strings.ToLower(strings.TrimSpace(val))
	if low == "initial" || low == "unset" || low == "revert" || low == "revert-layer" {
		switch prop {
		case "contain-intrinsic-size", "contain-intrinsic-width", "contain-intrinsic-height",
			"contain-intrinsic-inline-size", "contain-intrinsic-block-size":
			return "none"
		case "box-sizing":
			return "content-box"
		case "top", "right", "bottom", "left", "inset", "inset-block", "inset-block-start",
			"inset-block-end", "inset-inline", "inset-inline-start", "inset-inline-end",
			"z-index":
			return "auto"
		case "position":
			return "static"
		}
	}
	if low == "" || low == "auto" || low == "none" || low == "initial" || low == "inherit" || low == "unset" {
		return val
	}
	if style.IsSizingProperty(prop) && (low == "min-content" || low == "max-content" || low == "fit-content") {
		if f := beforeIntrinsicSize(n, prop); f > 0 {
			return strconv.FormatFloat(f, 'f', -1, 64) + "px"
		}
	}
	if strings.Contains(low, "infinity") || strings.Contains(low, "nan") {
		return "NaNpx"
	}
	if strings.Contains(low, "calc-size(") {
		if f, _, ok := style.ResolveCalcSize(&n.Map, prop, val); ok {
			return style.FormatCalcSizePx(f)
		}
	}
	if !strings.Contains(val, "calc(") {
		f, unit, err := simpleLength(val)
		if err != nil {
			return val
		}
		if style.IsSizingProperty(prop) && unit == "%" && (prop == "width" || prop == "height") {
			if p := n.ParentNode(); p != nil {
				pw := strings.TrimSpace(p.Css(prop))
				if strings.HasSuffix(pw, "px") {
					if pf, pu, perr := style.ParseLength(&n.Map, val); perr == nil {
						if pu == "%" {
							pu = "px"
						} else if pu != "px" {
							pu = "px"
						}
						return clampAnimatedLength(prop, pf, pu)
					}
				}
			}
		}
		if style.IsSizingProperty(prop) && unit != "" && unit != "px" && unit != "%" {
			if pf, pu, perr := style.ParseLength(&n.Map, val); perr == nil {
				if pu != "%" && pu != "px" {
					pu = "px"
				}
				return clampAnimatedLength(prop, pf, pu)
			}
		}
		return clampAnimatedLength(prop, f, unit)
	}
	if f, unit, err := style.ParseLength(&n.Map, val); err == nil {
		if unit == "" {
			return strconv.FormatFloat(f, 'f', -1, 64)
		}
		if unit != "%" && unit != "px" {
			unit = "px"
		}
		return clampAnimatedLength(prop, f, unit)
	}
	return val
}

func simpleLength(val string) (float64, string, error) {
	val = strings.TrimSpace(val)
	for _, suffix := range []string{"px", "rem", "em", "vw", "vh", "%"} {
		if strings.HasSuffix(val, suffix) {
			f, err := strconv.ParseFloat(strings.TrimSuffix(val, suffix), 64)
			return f, suffix, err
		}
	}
	f, err := strconv.ParseFloat(val, 64)
	return f, "", err
}

func clampAnimatedLength(prop string, f float64, unit string) string {
	switch prop {
	case "width", "height", "max-width", "max-height",
		"padding-top", "padding-right", "padding-bottom", "padding-left",
		"margin-top", "margin-right", "margin-bottom", "margin-left",
		"font-size", "border-width", "outline-width":
		if f < 0 {
			f = 0
		}
	}
	fmtChar := byte('f')
	if f != 0 && (math.Abs(f) >= 1e6 || math.Abs(f) < 1e-4) {
		fmtChar = 'g'
	}
	if unit == "%" {
		return strconv.FormatFloat(f, fmtChar, -1, 64) + "%"
	}
	if unit == "" {
		return strconv.FormatFloat(f, fmtChar, -1, 64)
	}
	return strconv.FormatFloat(f, fmtChar, -1, 64) + unit
}

func resolveInitial(n *nodes.Node, prop, val string) string {
	low := strings.ToLower(strings.TrimSpace(val))
	if low != "initial" && low != "unset" {
		return val
	}
	if prop == "opacity" {
		return "1"
	}
	if style.IsSizingProperty(prop) {
		if strings.HasPrefix(prop, "max-") {
			return "none"
		}
		return "auto"
	}
	if style.IsColorProperty(prop) {
		if low == "unset" {
			if p := n.ParentNode(); p != nil {
				return p.Css(prop)
			}
		}
		return "rgb(0 0 0)"
	}
	return val
}

func resolveInherited(n *nodes.Node, prop, val string) string {
	if !strings.EqualFold(strings.TrimSpace(val), "inherit") || n == nil {
		return val
	}
	if p := n.ParentNode(); p != nil {
		if v := strings.TrimSpace(p.Css(prop)); v != "" && !strings.EqualFold(v, "inherit") {
			return v
		}
		if v := strings.TrimSpace(p.RawCss(prop)); v != "" && !strings.EqualFold(v, "inherit") {
			return v
		}
		if prop == "height" {
			if h := p.Style().Height(); h > 0 {
				return strconv.Itoa(h) + "px"
			}
		}
		if prop == "width" {
			if w := p.Style().Width(); w > 0 {
				return strconv.Itoa(w) + "px"
			}
		}
	}
	if isContainIntrinsicSizeProp(prop) {
		if v := strings.TrimSpace(n.Css(prop)); v != "" && !strings.EqualFold(v, "inherit") {
			return v
		}
	}
	return val
}

func canInterpolate(prop, from, to string) bool {
	if strings.Contains(strings.ToLower(from), "infinity") || strings.Contains(strings.ToLower(to), "infinity") {
		return true
	}
	if prop == "aspect-ratio" {
		r1, a1, ok1 := parseAspectRatio(from)
		r2, a2, ok2 := parseAspectRatio(to)
		return ok1 && ok2 && a1 == a2 && r1 > 0 && r2 > 0 && !math.IsInf(r1, 0) && !math.IsInf(r2, 0)
	}
	if style.IsColorProperty(prop) {
		_, _, _, _, ok1 := parseColorAny(strings.TrimSpace(from))
		_, _, _, _, ok2 := parseColorAny(strings.TrimSpace(to))
		return ok1 && ok2
	}
	if m1, ok1 := parseLinear(from); ok1 {
		if m2, ok2 := parseLinear(to); ok2 {
			return canCombineUnits(m1, m2)
		}
	}
	return false
}

func sizingInfo(n *nodes.Node, prop, val string) (float64, string, bool) {
	if n == nil || !style.IsSizingProperty(prop) {
		return 0, "", false
	}
	v := strings.TrimSpace(val)
	low := strings.ToLower(v)
	if v == "" {
		return style.ResolveCalcSize(&n.Map, prop, "calc-size(auto, size)")
	}
	if strings.Contains(low, "calc-size(") {
		return style.ResolveCalcSize(&n.Map, prop, v)
	}
	switch low {
	case "auto", "min-content", "max-content", "fit-content", "stretch":
		return style.ResolveCalcSize(&n.Map, prop, "calc-size("+low+", size)")
	}
	if strings.HasSuffix(v, "%") {
		if pct, err := strconv.ParseFloat(strings.TrimSuffix(v, "%"), 64); err == nil {
			return pct * n.Map.PercentageBasis(prop) / 100, "length", true
		}
	}
	if f, unit, err := style.ParseLength(&n.Map, v); err == nil {
		if unit == "%" || unit == "" || unit == "px" {
			return f, "length", true
		}
		if unit != "" {
			return f, "length", true
		}
	}
	return 0, "", false
}

func interpolateSizing(n *nodes.Node, prop, from, to string, p float64) (string, bool, bool) {
	lowF, lowT := strings.ToLower(from), strings.ToLower(to)
	if strings.Count(lowF, "calc-size(") > 10 || strings.Count(lowT, "calc-size(") > 10 {
		return "", false, false
	}
	if n != nil && strings.Contains(lowF, "calc-size(") && strings.Contains(lowT, "calc-size(") &&
		(strings.Contains(lowF, "%") || strings.Contains(lowT, "%")) && n.Map.PercentageBasis(prop) == 0 {
		if f, _, ok := style.ResolveCalcSize(&n.Map, prop, "calc-size(auto, size)"); ok {
			return style.FormatCalcSizePx(f), true, true
		}
	}
	if !strings.Contains(lowF, "calc-size(") && !strings.Contains(lowT, "calc-size(") &&
		!isIntrinsicKeyword(lowF) && !isIntrinsicKeyword(lowT) &&
		strings.TrimSpace(from) != "" && strings.TrimSpace(to) != "" {
		return "", false, true
	}
	f1, k1, ok1 := sizingInfo(n, prop, from)
	f2, k2, ok2 := sizingInfo(n, prop, to)
	if !ok1 || !ok2 {
		return "", false, false
	}
	allowKeywords := n != nil && strings.EqualFold(strings.TrimSpace(n.Css("interpolate-size")), "allow-keywords")
	fKeyword := isIntrinsicKeyword(lowF)
	tKeyword := isIntrinsicKeyword(lowT)
	if fKeyword != tKeyword && !allowKeywords && !strings.Contains(lowF, "calc-size(") && !strings.Contains(lowT, "calc-size(") {
		return "", false, false
	}
	hasCalcSize := strings.Contains(lowF, "calc-size(") || strings.Contains(lowT, "calc-size(")
	bothCalcSize := strings.Contains(lowF, "calc-size(") && strings.Contains(lowT, "calc-size(")
	keywordKind := func(k string) bool { return k != "length" && k != "any" }
	calcLengthSide := (k1 == "length" && strings.Contains(lowF, "calc-size(")) ||
		(k2 == "length" && strings.Contains(lowT, "calc-size("))
	if k1 != k2 && k1 != "any" && k2 != "any" {
		if hasCalcSize && !calcLengthSide {
			if keywordKind(k1) && keywordKind(k2) {
				return "", false, false
			}
			// A plain length can interpolate with a keyword basis.
		} else if !((allowKeywords || bothCalcSize) && ((k1 == "length" && keywordKind(k2)) || (k2 == "length" && keywordKind(k1)))) {
			return "", false, false
		}
	}
	res := f1 + (f2-f1)*p
	clampNegative := prop == "width" || prop == "height"
	if !clampNegative && (strings.HasPrefix(prop, "max-") ||
		(strings.HasPrefix(prop, "min-") && prop != "min-inline-size" && prop != "min-block-size")) &&
		!fKeyword && !tKeyword && !strings.Contains(lowF, "calc-size(") && !strings.Contains(lowT, "calc-size(") {
		clampNegative = true
	}
	if res < 0 && clampNegative {
		res = 0
	}
	return style.FormatCalcSizePx(res), true, true
}

func isIntrinsicKeyword(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "auto", "min-content", "max-content", "fit-content", "stretch":
		return true
	}
	return false
}

func interpolateValues(prop, from, to string, p float64, animationInfinity bool) string {
	from = strings.TrimSpace(from)
	to = strings.TrimSpace(to)
	if from == to {
		return to
	}
	lf, lt := strings.ToLower(from), strings.ToLower(to)
	if strings.Contains(lf, "infinity") || strings.Contains(lt, "infinity") {
		const approxInfinity = 1e9
		unit := "px"
		if prop == "opacity" || prop == "scale" {
			unit = ""
		}
		if animationInfinity {
			if p < 0 {
				return "-" + strconv.FormatFloat(approxInfinity, 'g', -1, 64) + unit
			}
			if p == 0 {
				return from
			}
			return strconv.FormatFloat(approxInfinity, 'g', -1, 64) + unit
		}
		return strconv.FormatFloat(approxInfinity*p, 'g', -1, 64) + unit
	}
	if strings.Contains(lf, "nan") || strings.Contains(lt, "nan") {
		if p == 0 {
			return from
		}
		return "NaNpx"
	}
	if prop == "aspect-ratio" {
		if r1, a1, ok1 := parseAspectRatio(from); ok1 {
			if r2, a2, ok2 := parseAspectRatio(to); ok2 && a1 == a2 && r1 > 0 && r2 > 0 && !math.IsInf(r1, 0) && !math.IsInf(r2, 0) {
				r := r1 * math.Pow(r2/r1, p)
				prefix := ""
				if a1 {
					prefix = "auto "
				}
				return prefix + strconv.FormatFloat(r, 'f', -1, 64) + " / 1"
			}
		}
	}
	if style.IsColorProperty(prop) || strings.Contains(strings.ToLower(from), "rgb") || strings.Contains(strings.ToLower(to), "rgb") || strings.Contains(lf, "color(srgb") || strings.Contains(lt, "color(srgb") {
		r1, g1, b1, a1, ok1 := parseColorAny(from)
		r2, g2, b2, a2, ok2 := parseColorAny(to)
		if ok1 && ok2 {
			if strings.Contains(lf, "color(srgb") || strings.Contains(lt, "color(srgb") {
				l1, aa1, bb1 := rgbToOklab(r1, g1, b1)
				l2, aa2, bb2 := rgbToOklab(r2, g2, b2)
				l := l1 + (l2-l1)*p
				if l < 0 {
					l = 0
				}
				if l > 1 {
					l = 1
				}
				aa := aa1 + (aa2-aa1)*p
				bb := bb1 + (bb2-bb1)*p
				return formatOklab(l, aa, bb)
			}
			return formatColor(lerpInt(r1, r2, p), lerpInt(g1, g2, p), lerpInt(b1, b2, p), lerpInt(a1, a2, p))
		}
	}
	if prop == "text-indent" {
		if v, ok := interpolateTextIndent(from, to, p); ok {
			return v
		}
	}
	if p == 0 {
		return from
	}
	if m1, ok1 := parseLinear(from); ok1 {
		if m2, ok2 := parseLinear(to); ok2 {
			res := make(map[string]float64)
			for u, n1 := range m1 {
				res[u] = n1 + (m2[u]-n1)*p
			}
			for u, n2 := range m2 {
				if _, ok := m1[u]; !ok {
					res[u] = n2 * p
				}
			}
			if canCombineUnits(m1, m2) {
				out := formatLinear(res)
				if (prop == "min-width" || prop == "min-height") &&
					!isIntrinsicKeyword(from) && !isIntrinsicKeyword(to) &&
					!strings.Contains(lf, "calc-size(") && !strings.Contains(lt, "calc-size(") {
					if f, unit, err := simpleLength(out); err == nil && f < 0 && (unit == "px" || unit == "") {
						return "0px"
					}
				}
				return out
			}
		}
	}
	if p < 0.5 {
		return from
	}
	return to
}

func interpolateTextIndent(from, to string, p float64) (string, bool) {
	lf, lt := strings.ToLower(strings.TrimSpace(from)), strings.ToLower(strings.TrimSpace(to))
	if strings.Contains(lf, "%") || strings.Contains(lt, "%") {
		if p == 0 {
			return from, true
		}
		if lf == "0%" {
			if f, u, ok := parseNumUnit(strings.TrimSpace(to)); ok {
				return fmt.Sprintf("calc(0%% + %g%s)", f*p, u), true
			}
		}
		if lt == "0%" {
			if f, u, ok := parseNumUnit(strings.TrimSpace(from)); ok {
				return fmt.Sprintf("calc(0%% + %g%s)", f*(1-p), u), true
			}
		}
		if p == 1 {
			return to, true
		}
		unwrap := func(v string) string {
			v = strings.TrimSpace(v)
			if strings.HasPrefix(strings.ToLower(v), "calc(") && strings.HasSuffix(v, ")") {
				return strings.TrimSpace(v[len("calc(") : len(v)-1])
			}
			return v
		}
		a, b := 1-p, p
		return fmt.Sprintf("calc(((%s) * %s) + ((%s) * %s))", unwrap(from), strconv.FormatFloat(a, 'g', -1, 64), unwrap(to), strconv.FormatFloat(b, 'g', -1, 64)), true
	}
	if p == 0 && lf == "0em" {
		return "0px", true
	}
	return "", false
}

func canCombineUnits(a, b map[string]float64) bool {
	for u := range a {
		if !isLengthUnit(u) {
			return false
		}
	}
	for u := range b {
		if !isLengthUnit(u) {
			return false
		}
	}
	return true
}

func isLengthUnit(u string) bool {
	switch u {
	case "", "px", "%", "em", "rem", "ex", "ch", "cap", "ic", "lh", "rlh", "vw", "vh", "vmin", "vmax", "vi", "vb", "svw", "svh", "lvw", "lvh", "dvw", "dvh", "cm", "mm", "q", "in", "pt", "pc", "cqw", "cqh", "cqi", "cqb", "cqmin", "cqmax":
		return true
	}
	return false
}

func parseColorAny(s string) (int, int, int, int, bool) {
	low := strings.ToLower(strings.TrimSpace(s))
	if strings.HasPrefix(low, "color(srgb") && strings.HasSuffix(low, ")") {
		inner := strings.TrimSpace(low[len("color(srgb") : len(low)-1])
		fields := strings.Fields(inner)
		if len(fields) >= 3 {
			var vals [3]float64
			ok := true
			for i := 0; i < 3; i++ {
				f := fields[i]
				scale := 1.0
				if strings.HasSuffix(f, "%") {
					f = strings.TrimSuffix(f, "%")
					scale = 100.0
				}
				v, err := strconv.ParseFloat(f, 64)
				if err != nil {
					ok = false
					break
				}
				vals[i] = v / scale
			}
			if ok {
				return clamp255(int(math.Round(vals[0] * 255))), clamp255(int(math.Round(vals[1] * 255))), clamp255(int(math.Round(vals[2] * 255))), 255, true
			}
		}
		return 0, 0, 0, 0, false
	}
	c, ok := style.ColorHex(nil, s)
	if !ok {
		return 0, 0, 0, 0, false
	}
	r, g, b, a := splitRGBA(uint32(c))
	return r, g, b, a, true
}

func srgbToLinear(v float64) float64 {
	v /= 255.0
	if v <= 0.04045 {
		return v / 12.92
	}
	return math.Pow((v+0.055)/1.055, 2.4)
}

func rgbToOklab(r, g, b int) (float64, float64, float64) {
	rl := srgbToLinear(float64(r))
	gl := srgbToLinear(float64(g))
	bl := srgbToLinear(float64(b))
	l := 0.4122214708*rl + 0.5363325363*gl + 0.0514459929*bl
	m := 0.2119034982*rl + 0.6806995451*gl + 0.1073969566*bl
	ss := 0.0883024619*rl + 0.2817188376*gl + 0.6299787005*bl
	l = math.Cbrt(l)
	m = math.Cbrt(m)
	ss = math.Cbrt(ss)
	return 0.2104542553*l + 0.7936177850*m - 0.0040720468*ss,
		1.9779984951*l - 2.4285922050*m + 0.4505937099*ss,
		0.0259040371*l + 0.7827717662*m - 0.8086757660*ss
}

func formatOklab(l, a, b float64) string {
	f := func(v float64) string {
		v = math.Round(v*1e6) / 1e6
		if math.Abs(v) < 1e-9 {
			v = 0
		}
		return strconv.FormatFloat(v, 'f', -1, 64)
	}
	return "oklab(" + f(l) + " " + f(a) + " " + f(b) + ")"
}

func parseAspectRatio(s string) (float64, bool, bool) {
	s = strings.TrimSpace(strings.ToLower(s))
	auto := false
	if strings.HasPrefix(s, "auto ") {
		auto = true
		s = strings.TrimSpace(strings.TrimPrefix(s, "auto"))
	}
	parts := strings.Split(s, "/")
	if len(parts) == 2 {
		w, err1 := strconv.ParseFloat(strings.TrimSpace(parts[0]), 64)
		h, err2 := strconv.ParseFloat(strings.TrimSpace(parts[1]), 64)
		if err1 == nil && err2 == nil && h != 0 {
			return w / h, auto, true
		}
		return 0, false, false
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0, false, false
	}
	return f, auto, true
}

func parseNumUnit(s string) (float64, string, bool) {
	s = strings.TrimSpace(strings.ToLower(s))
	if s == "auto" || s == "none" {
		return 0, "", false
	}
	m := reNumberUnit.FindStringSubmatch(s)
	if m == nil {
		return 0, "", false
	}
	f, err := strconv.ParseFloat(m[1], 64)
	if err != nil {
		return 0, "", false
	}
	return f, m[2], true
}

func formatNumUnit(f float64, unit string) string {
	return strconv.FormatFloat(f, 'f', -1, 64) + unit
}

func lerpInt(a, b int, p float64) int {
	return int(math.Round(float64(a) + (float64(b)-float64(a))*p))
}

func splitRGBA(c uint32) (int, int, int, int) {
	return int((c >> 24) & 0xff), int((c >> 16) & 0xff), int((c >> 8) & 0xff), int(c & 0xff)
}

func formatColor(r, g, b, a int) string {
	r = clamp255(r)
	g = clamp255(g)
	b = clamp255(b)
	a = clamp255(a)
	if a == 255 {
		return "rgb(" + strconv.Itoa(r) + " " + strconv.Itoa(g) + " " + strconv.Itoa(b) + ")"
	}
	af := float64(a) / 255.0
	return "rgb(" + strconv.Itoa(r) + " " + strconv.Itoa(g) + " " + strconv.Itoa(b) + " / " + strconv.FormatFloat(af, 'g', 4, 64) + ")"
}

func clamp255(v int) int {
	if v < 0 {
		return 0
	}
	if v > 255 {
		return 255
	}
	return v
}

// cssKeyframes parses @keyframes rules from document style elements.
func (js *JS) cssKeyframes(name string, n *nodes.Node) []animKeyframe {
	if js.keyframesCache == nil {
		js.keyframesCache = make(map[string][]animKeyframe)
	}
	root := js.Root
	if n != nil {
		if od := n.OwnerDocument(); od != nil {
			root = od
		}
	}
	cacheKey := fmt.Sprintf("%p/%s", root, name)
	if kfs, ok := js.keyframesCache[cacheKey]; ok {
		return kfs
	}
	var css string
	var walk func(*nodes.Node)
	walk = func(n *nodes.Node) {
		if n.Type() == html.ElementNode && strings.EqualFold(n.Data(), "style") {
			css += "\n" + n.ContentString(true)
		}
		for _, c := range n.Children {
			walk(c)
		}
	}
	walk(root)
	var result []animKeyframe
	idx := 0
	for {
		i := strings.Index(css[idx:], "@keyframes")
		if i < 0 {
			break
		}
		i += idx
		j := strings.Index(css[i:], "{")
		if j < 0 {
			break
		}
		j += i
		header := strings.TrimSpace(css[i+len("@keyframes") : j])
		if header != name {
			// Skip this block.
			depth := 0
			k := j
			for ; k < len(css); k++ {
				if css[k] == '{' {
					depth++
				} else if css[k] == '}' {
					depth--
					if depth == 0 {
						break
					}
				}
			}
			idx = k + 1
			continue
		}
		// Find matching close brace.
		depth := 0
		end := j
		for ; end < len(css); end++ {
			if css[end] == '{' {
				depth++
			} else if css[end] == '}' {
				depth--
				if depth == 0 {
					break
				}
			}
		}
		body := css[j+1 : end]
		for _, block := range splitRules(body) {
			sel, decls, ok := parseRuleBlock(block)
			if !ok {
				continue
			}
			off := -1.0
			switch strings.TrimSpace(strings.ToLower(sel)) {
			case "from":
				off = 0
			case "to":
				off = 1
			default:
				if strings.HasSuffix(strings.TrimSpace(sel), "%") {
					f, err := strconv.ParseFloat(strings.TrimSuffix(strings.TrimSpace(sel), "%"), 64)
					if err == nil {
						off = f / 100
					}
				}
			}
			if off < 0 {
				continue
			}
			kf := animKeyframe{offset: off, values: make(map[string]string)}
			for _, d := range decls {
				if d.prop == "animation-composition" || d.prop == "composite" {
					kf.composite = strings.ToLower(strings.TrimSpace(d.val))
					continue
				}
				if strings.TrimSpace(d.val) != "" {
					kf.values[d.prop] = d.val
				}
			}
			result = append(result, kf)
		}
		break
	}
	js.keyframesCache[cacheKey] = result
	return result
}

func splitRules(s string) []string {
	var out []string
	depth, start := 0, 0
	for i := 0; i < len(s); i++ {
		if s[i] == '{' {
			depth++
		} else if s[i] == '}' {
			depth--
			if depth == 0 {
				out = append(out, s[start:i+1])
				start = i + 1
			}
		}
	}
	return out
}

func parseRuleBlock(s string) (string, []cssDecl, bool) {
	i := strings.Index(s, "{")
	j := strings.LastIndex(s, "}")
	if i < 0 || j < i {
		return "", nil, false
	}
	sel := strings.TrimSpace(s[:i])
	body := s[i+1 : j]
	var decls []cssDecl
	for _, d := range parseInlineStyle(body) {
		decls = append(decls, cssDecl{prop: d.prop, val: d.val})
	}
	return sel, decls, true
}

func (js *JS) recordTransition(n *nodes.Node, prop, oldVal, newVal string) {
	if n == nil || prop == "" || strings.HasPrefix(prop, "transition") || strings.HasPrefix(prop, "animation") {
		return
	}
	fromInherit := isContainIntrinsicSizeProp(prop) && strings.EqualFold(strings.TrimSpace(oldVal), "inherit")
	oldVal = resolveInherited(n, prop, oldVal)
	oldVal = resolveInitial(n, prop, oldVal)
	newVal = resolveInherited(n, prop, newVal)
	newVal = resolveInitial(n, prop, newVal)
	if style.IsColorProperty(prop) && (strings.EqualFold(oldVal, "initial") || strings.EqualFold(oldVal, "unset")) {
		oldVal = n.Css(prop)
	}
	list := animationStyleValue(n, "transition-property")
	if list == "" {
		return
	}
	props := splitComma(list)
	matched := false
	explicit := false
	viaAll := false
	for _, p := range props {
		p = strings.ToLower(strings.TrimSpace(p))
		if p == prop {
			matched = true
			explicit = true
			break
		}
		if p == "all" {
			matched = true
			viaAll = true
		}
	}
	if !matched {
		return
	}
	viaAll = viaAll && !explicit
	dur := parseTime(pick(splitComma(animationStyleValue(n, "transition-duration")), 0))
	if dur <= 0 {
		return
	}
	delay := parseTime(pick(splitComma(animationStyleValue(n, "transition-delay")), 0))
	easing := pick(splitComma(animationStyleValue(n, "transition-timing-function")), 0)
	if js.transitions == nil {
		js.transitions = make(map[*nodes.Node]map[string]*transition)
	}
	if js.transitions[n] == nil {
		js.transitions[n] = make(map[string]*transition)
	}
	allowDiscrete := strings.Contains(strings.ToLower(animationStyleValue(n, "transition-behavior")), "allow-discrete")
	js.transitions[n][prop] = &transition{from: oldVal, to: newVal, start: time.Now(), duration: dur, delay: delay, easing: easing, allowDiscrete: allowDiscrete, fromInherit: fromInherit, viaAll: viaAll}
}

func isContainIntrinsicSizeProp(prop string) bool {
	switch prop {
	case "contain-intrinsic-size", "contain-intrinsic-width", "contain-intrinsic-height",
		"contain-intrinsic-inline-size", "contain-intrinsic-block-size":
		return true
	}
	return false
}

func parseContainIntrinsicPair(n *nodes.Node, val string, shorthand bool) (bool, []float64, bool) {
	switch strings.ToLower(strings.TrimSpace(val)) {
	case "initial", "inherit", "unset", "revert", "revert-layer", "none":
		return false, nil, false
	}
	parts := strings.Fields(strings.TrimSpace(val))
	if len(parts) == 0 {
		return false, nil, false
	}
	auto := false
	if strings.EqualFold(parts[0], "auto") {
		auto = true
		parts = parts[1:]
	}
	if len(parts) == 0 {
		return false, nil, false
	}
	if len(parts) > 2 || (!shorthand && len(parts) > 1) {
		return false, nil, false
	}
	vals := make([]float64, 0, 2)
	for _, p := range parts {
		if strings.EqualFold(p, "none") {
			return false, nil, false
		}
		f, unit, err := style.ParseLength(&n.Map, p)
		if err != nil || unit == "%" {
			return false, nil, false
		}
		if f < 0 {
			f = 0
		}
		vals = append(vals, f)
	}
	if shorthand && len(vals) == 1 {
		vals = append(vals, vals[0])
	}
	return auto, vals, true
}

func interpolateContainIntrinsic(n *nodes.Node, prop, from, to string, p float64) (string, bool) {
	if n == nil || !isContainIntrinsicSizeProp(prop) {
		return "", false
	}
	shorthand := prop == "contain-intrinsic-size"
	a1, v1, ok1 := parseContainIntrinsicPair(n, from, shorthand)
	a2, v2, ok2 := parseContainIntrinsicPair(n, to, shorthand)
	if !ok1 || !ok2 || a1 != a2 || len(v1) != len(v2) {
		return "", false
	}
	out := make([]string, len(v1))
	for i := range v1 {
		f := v1[i] + (v2[i]-v1[i])*p
		if f < 0 {
			f = 0
		}
		out[i] = strconv.FormatFloat(f, 'g', 6, 64) + "px"
	}
	res := strings.Join(out, " ")
	if a1 {
		res = "auto " + res
	}
	return res, true
}

var (
	reCalcProduct    = regexp.MustCompile(`calc\(\s*(-?[0-9]+(?:\.[0-9]+)?)([a-zA-Z%]*)\s*\*\s*(-?[0-9]+(?:\.[0-9]+)?)\s*\)`)
	reCalcProductRev = regexp.MustCompile(`calc\(\s*(-?[0-9]+(?:\.[0-9]+)?)\s*\*\s*(-?[0-9]+(?:\.[0-9]+)?)([a-zA-Z%]*)\s*\)`)
	reSingleCalcUnit = regexp.MustCompile(`calc\(\s*(-?[0-9]+(?:\.[0-9]+)?)([a-zA-Z%]*)\s*\)`)
)

func simplifyAnimatedCalc(v string) string {
	for {
		next := reCalcProduct.ReplaceAllStringFunc(v, func(m string) string {
			s := reCalcProduct.FindStringSubmatch(m)
			a, _ := strconv.ParseFloat(s[1], 64)
			b, _ := strconv.ParseFloat(s[3], 64)
			return formatAnimatedProduct(a*b) + s[2]
		})
		if next == v {
			break
		}
		v = next
	}
	for {
		next := reCalcProductRev.ReplaceAllStringFunc(v, func(m string) string {
			s := reCalcProductRev.FindStringSubmatch(m)
			a, _ := strconv.ParseFloat(s[1], 64)
			b, _ := strconv.ParseFloat(s[2], 64)
			return formatAnimatedProduct(a*b) + s[3]
		})
		if next == v {
			break
		}
		v = next
	}
	return reSingleCalcUnit.ReplaceAllString(v, "$1$2")
}

func formatAnimatedProduct(v float64) string {
	rounded := math.Round(v*1e9) / 1e9
	return strconv.FormatFloat(rounded, 'g', -1, 64)
}

func resolveViewportKeyframeLength(cs *style.Map, v string) string {
	v = strings.TrimSpace(v)
	if len(strings.Fields(v)) != 1 {
		return v
	}
	low := strings.ToLower(v)
	for _, u := range []string{"svmin", "svmax", "lvmin", "lvmax", "dvmin", "dvmax", "vmin", "vmax", "svh", "svb", "svw", "lvh", "lvb", "lvw", "dvh", "dvb", "dvw", "vh", "vb", "vw", "vi"} {
		if strings.HasSuffix(low, u) {
			if f, unit, err := style.ParseLength(cs, v); err == nil && unit != "" && unit != "%" {
				return strconv.FormatFloat(f, 'g', -1, 64) + "px"
			}
			break
		}
	}
	return v
}
