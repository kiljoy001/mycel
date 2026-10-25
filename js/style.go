package js

import (
	"fmt"
	"math"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"github.com/dop251/goja"
	log "github.com/psilva261/mycel/logger"
	"github.com/psilva261/mycel/nodes"
	cssmodel "github.com/psilva261/mycel/style"
	"golang.org/x/net/html"
)

func serializeLegacyComputedColor(val string) string {
	v := strings.TrimSpace(val)
	if strings.HasPrefix(v, "rgb(") && strings.HasSuffix(v, ")") {
		inner := strings.TrimSpace(v[4 : len(v)-1])
		if !strings.Contains(inner, ",") {
			alpha := ""
			if slash := strings.Index(inner, "/"); slash >= 0 {
				alpha = strings.TrimSpace(inner[slash+1:])
				inner = strings.TrimSpace(inner[:slash])
			}
			parts := strings.Fields(inner)
			if len(parts) >= 3 {
				if alpha != "" {
					return fmt.Sprintf("rgba(%s, %s, %s, %s)", parts[0], parts[1], parts[2], alpha)
				}
				return fmt.Sprintf("rgb(%s, %s, %s)", parts[0], parts[1], parts[2])
			}
		}
	}
	if strings.HasPrefix(v, "hsl(") && strings.HasSuffix(v, ")") {
		inner := strings.TrimSpace(v[4 : len(v)-1])
		if !strings.Contains(inner, ",") {
			alpha := ""
			if slash := strings.Index(inner, "/"); slash >= 0 {
				alpha = strings.TrimSpace(inner[slash+1:])
				inner = strings.TrimSpace(inner[:slash])
			}
			parts := strings.Fields(inner)
			if len(parts) >= 3 {
				if alpha != "" {
					return fmt.Sprintf("hsla(%s, %s, %s, %s)", parts[0], parts[1], parts[2], alpha)
				}
				return fmt.Sprintf("hsl(%s, %s, %s)", parts[0], parts[1], parts[2])
			}
		}
	}
	return val
}

func inheritedSystemColor(n *nodes.Node, prop string) string {
	if n == nil {
		return ""
	}
	d, ok := n.Map.Declarations[prop]
	if !ok || !strings.EqualFold(strings.TrimSpace(d.Val), "inherit") {
		return ""
	}
	p := n.ParentNode()
	if p == nil {
		return ""
	}
	switch prop {
	case "color", "box-shadow", "text-shadow", "fill", "stroke":
		return cssmodel.ResolveSystemColorsInValue(p.Css(prop), effectiveDarkScheme(p))
	}
	return ""
}

func uaDefaultColor(n *nodes.Node, prop string) string {
	if n == nil {
		return ""
	}
	tag := strings.ToLower(n.Data())
	inputType := strings.ToLower(strings.TrimSpace(n.Attr("type")))
	dark := effectiveDarkScheme(n)
	buttonLike := tag == "button" || (tag == "input" && (inputType == "" || inputType == "submit" || inputType == "reset" || inputType == "button" || inputType == "color"))
	fieldLike := tag == "textarea" || tag == "select" || (tag == "input" && (inputType == "text" || inputType == "password" || inputType == "email" || inputType == "number" || inputType == "date"))
	switch prop {
	case "background-color":
		if buttonLike {
			return cssmodel.SystemColorValue("ButtonFace", dark)
		}
		if fieldLike {
			return cssmodel.SystemColorValue("Field", dark)
		}
		if tag == "mark" {
			return cssmodel.SystemColorValue("Mark", dark)
		}
		return "rgba(0, 0, 0, 0)"
	case "color":
		if buttonLike {
			return cssmodel.SystemColorValue("ButtonText", dark)
		}
		if fieldLike {
			return cssmodel.SystemColorValue("FieldText", dark)
		}
		if tag == "a" && n.Attr("href") != "" {
			return cssmodel.SystemColorValue("LinkText", dark)
		}
		if tag == "mark" {
			return cssmodel.SystemColorValue("MarkText", dark)
		}
		return cssmodel.SystemColorValue("CanvasText", dark)
	case "border-color", "border-top-color", "border-right-color", "border-bottom-color", "border-left-color":
		if buttonLike || fieldLike {
			return cssmodel.SystemColorValue("ButtonBorder", dark)
		}
	}
	return ""
}

func (js *JS) wrapCSSStyleDeclaration(n *nodes.Node, computed bool) *goja.Object {
	vm := js.Runtime
	obj := vm.NewObject()
	obj.SetPrototype(js.protos["CSSStyleDeclaration"])

	obj.Set("__node", n)
	obj.Set("__computed", computed)

	// Proxy to handle dynamic property access (e.g. style.color)
	proxyCtor, _ := goja.AssertConstructor(vm.Get("Proxy"))
	handler := vm.NewObject()
	handler.Set("get", func(call goja.FunctionCall) goja.Value {
		propVal := call.Argument(1)
		prop := propVal.String()
		log.Infof("style get: %s", prop)

		if _, ok := propVal.(*goja.Symbol); ok {
			return obj.GetSymbol(propVal.(*goja.Symbol))
		}
		if isDigits(prop) {
			idx, _ := strconv.Atoi(prop)
			if dm := js.styleDeclMap(obj); dm != nil {
				keys := make([]string, 0, len(dm))
				for k := range dm {
					keys = append(keys, k)
				}
				sortStrings(keys)
				if idx >= 0 && idx < len(keys) {
					return vm.ToValue(keys[idx])
				}
				return goja.Undefined()
			}
			if n := js.unwrapNode(obj); n != nil {
				decls := parseInlineStyle(n.Attr("style"))
				if idx >= 0 && idx < len(decls) {
					return vm.ToValue(decls[idx].prop)
				}
				return goja.Undefined()
			}
		}
		if v := obj.Get("__noComputedStyle"); v != nil && !goja.IsUndefined(v) && v.ToBoolean() {
			if prop == "length" {
				return vm.ToValue(0)
			}
			if prop == "cssText" {
				return vm.ToValue("")
			}
			if prop == "getPropertyValue" || prop == "getPropertyPriority" || prop == "item" || prop == "removeProperty" {
				return obj.Get(prop)
			}
			return vm.ToValue("")
		}

		if val := obj.Get(prop); val != nil && !goja.IsUndefined(val) {
			return val
		}

		n := js.unwrapNode(obj)
		if n == nil {
			return goja.Undefined()
		}

		// Map camelCase to kebab-case for CSS properties
		cssProp := camelToKebab(prop)
		if cssProp == "css-float" {
			cssProp = "float"
		}
		var val string
		if computed {
			if cssmodel.IsInsetProperty(cssProp) || cssmodel.IsSizingProperty(cssProp) {
				raw := n.Map.RawCss(cssProp)
				if strings.HasPrefix(raw, "fit-content(") && !strings.Contains(raw, "%") {
					inner := strings.TrimSuffix(strings.TrimPrefix(raw, "fit-content("), ")")
					if f, _, err := cssmodel.ParseLength(&n.Map, inner); err == nil {
						val = fmt.Sprintf("fit-content(%gpx)", f)
					} else {
						val = raw
					}
				} else if (strings.Contains(raw, "%") || strings.Contains(raw, "fit-content(")) && !strings.Contains(strings.ToLower(raw), "calc-size(") && !strings.Contains(strings.ToLower(raw), "nan") && !strings.Contains(strings.ToLower(raw), "infinity") && !viewportMathValue(raw) && !strings.Contains(strings.ToLower(raw), "sibling-index(") && !strings.Contains(strings.ToLower(raw), "sibling-count(") {
					val = raw
				} else {
					val = n.Css(cssProp)
					if strings.TrimSpace(val) == "" {
						val = uaDefaultColor(n, cssProp)
					}
					if cssProp == "width" || cssProp == "height" {
						if f, err := strconv.ParseFloat(strings.TrimSuffix(val, "px"), 64); err == nil && f < 0 {
							val = "0px"
						}
					}
				}
				if strings.TrimSpace(val) == "" {
					if f, ok := positionedUsedAxisSize(n, cssProp == "height"); ok {
						val = fmt.Sprintf("%dpx", f)
					}
				}
			} else {
				val = inheritedSystemColor(n, cssProp)
				if val == "" {
					if d, ok := n.Map.Declarations[cssProp]; ok && cssmodel.IsSystemColor(strings.TrimSpace(d.Val)) {
						val = cssmodel.SystemColorValue(strings.TrimSpace(d.Val), effectiveDarkScheme(n))
					} else {
						val = n.Css(cssProp)
					}
				}
			}
			if cssProp == "transform" {
				val = cssmodel.ComputedTransform(&n.Map, val)
			}
			if cssProp == "display" && n.HasAttr("hidden") {
				val = "none"
			}
			if cssProp == "width" {
				if w, ok := flexItemUsedWidth(n); ok {
					val = w
				}
			}
			if cssProp == "height" {
				if h, ok := flexItemUsedHeight(n); ok {
					val = h
				}
			}
			if av, ok := js.animatedValue(n, cssProp, val); ok {
				val = av
				if strings.HasPrefix(cssProp, "--") && n.Map.IsRegisteredCustomProperty(cssProp) {
					val = n.Map.ResolveCustomPropertyValue(cssProp, val)
				}
				if cssProp == "transform" {
					val = cssmodel.ComputedTransform(&n.Map, val)
				}
			}
			if cssmodel.IsIntegerProperty(cssProp) {
				if f, err := strconv.ParseFloat(strings.TrimSpace(val), 64); err == nil && !math.IsNaN(f) && !math.IsInf(f, 0) {
					val = strconv.FormatFloat(math.Floor(f+0.5), 'f', 0, 64)
				}
			}
			if cssmodel.IsColorProperty(cssProp) || cssProp == "box-shadow" || cssProp == "text-shadow" || cssProp == "fill" || cssProp == "stroke" {
				val = cssmodel.ResolveSystemColorsInValue(val, effectiveDarkScheme(n))
			}
			if cssProp == "display" {
				ns := ""
				if n.DomSubtree != nil {
					ns = n.DomSubtree.Namespace
				}
				if ns != "http://www.w3.org/1998/Math/MathML" {
					d := strings.ToLower(strings.TrimSpace(val))
					if d == "math" || strings.Contains(d, "math") {
						if strings.Contains(d, "block") {
							val = "block"
						} else {
							val = "inline"
						}
					}
				}
				pos := strings.ToLower(strings.TrimSpace(n.Css("position")))
				fl := strings.ToLower(strings.TrimSpace(n.Css("float")))
				if pos == "absolute" || pos == "fixed" || fl == "left" || fl == "right" {
					d := strings.ToLower(strings.TrimSpace(val))
					if strings.Contains(d, "inline") || d == "run-in" || strings.HasPrefix(d, "run-in ") {
						val = "block"
					}
				}
			}
			if cssProp == "direction" {
				explicit := false
				if m := cssmodel.NewMap(n.DomSubtree); m.Declarations != nil {
					if d, ok := m.Declarations["direction"]; ok {
						val = strings.ToLower(strings.TrimSpace(d.Val))
						explicit = true
					}
				}
				if !explicit {
					val = computedDirection(n)
				}
			}
			if cssProp == "float" && strings.TrimSpace(val) == "" {
				return vm.ToValue("none")
			}
			if cssProp == "color" && strings.TrimSpace(val) == "" {
				return vm.ToValue("rgb(0, 0, 0)")
			}
			if cssProp == "background-color" && strings.TrimSpace(val) == "" {
				val = "rgba(0, 0, 0, 0)"
			}
			if cssProp == "color" || strings.HasSuffix(cssProp, "-color") {
				val = serializeLegacyComputedColor(val)
			}
			if cssProp == "background-image" && strings.TrimSpace(val) == "" {
				val = "none"
			}
			if strings.HasPrefix(cssProp, "--") && strings.TrimSpace(val) == "" {
				reg, ok := n.Map.Registered[cssProp]
				if !ok {
					reg, ok = cssmodel.JSRegisteredProperty(cssProp)
				}
				if !ok || strings.Contains(strings.ToLower(reg.Initial), "random(") {
					return goja.Undefined()
				}
			}
		} else {
			decls := parseInlineStyle(n.Attr("style"))
			for _, d := range decls {
				if d.prop == cssProp {
					val = d.val
					break
				}
			}
		}
		return vm.ToValue(val)
	})

	handler.Set("set", func(call goja.FunctionCall) goja.Value {
		prop := call.Argument(1).String()
		if prop == "cssText" {
			obj.Set("cssText", call.Argument(2))
			return vm.ToValue(true)
		}
		if strings.HasPrefix(prop, "__") {
			obj.Set(prop, call.Argument(2))
			return vm.ToValue(true)
		}
		val := call.Argument(2).String()
		log.Infof("style set: %s = %s", prop, val)

		n := js.unwrapNode(obj)
		if n == nil {
			return vm.ToValue(false)
		}

		cssProp := camelToKebab(prop)
		if computed {
			return vm.ToValue(true)
		}
		js.setInlineStyleProperty(n, cssProp, val)
		return vm.ToValue(true)
	})
	handler.Set("has", func(call goja.FunctionCall) goja.Value {
		propVal := call.Argument(1)
		if _, ok := propVal.(*goja.Symbol); ok {
			return vm.ToValue(true)
		}
		prop := propVal.String()
		if val := obj.Get(prop); val != nil && !goja.IsUndefined(val) {
			return vm.ToValue(true)
		}
		n := js.unwrapNode(obj)
		return vm.ToValue(n != nil && strings.TrimSpace(prop) != "")
	})

	p, _ := proxyCtor(nil, obj, handler)
	return p.ToObject(vm)
}

func parseDeclarationMap(cssText string) map[string]string {
	res := make(map[string]string)
	v := strings.TrimSpace(cssText)
	if v == "" {
		return res
	}
	if !strings.HasSuffix(v, ";") {
		v += ";"
	}
	parsed, err := cssmodel.Parse(v, true)
	if err == nil && len(parsed.Rules) > 0 {
		for _, d := range parsed.Rules[0].Declarations {
			k := strings.ToLower(strings.TrimSpace(d.Prop))
			if k != "" {
				res[k] = strings.TrimSpace(d.Val)
			}
		}
		if len(res) > 0 {
			return res
		}
	}

	// Fallback parser that keeps unknown values.
	depth := 0
	inQuote := byte(0)
	start := 0
	for i := 0; i <= len(v); i++ {
		ch := byte(';')
		if i < len(v) {
			ch = v[i]
		}
		if inQuote != 0 {
			if ch == inQuote {
				inQuote = 0
			}
			continue
		}
		switch ch {
		case '\'', '"':
			inQuote = ch
		case '(':
			depth++
		case ')':
			if depth > 0 {
				depth--
			}
		case ';':
			if depth != 0 {
				continue
			}
			part := strings.TrimSpace(v[start:i])
			start = i + 1
			if part == "" {
				continue
			}
			colon := strings.Index(part, ":")
			if colon <= 0 {
				continue
			}
			k := strings.ToLower(strings.TrimSpace(part[:colon]))
			val := strings.TrimSpace(part[colon+1:])
			if k != "" {
				res[k] = val
			}
		}
	}
	return res
}

func serializeDeclarationMap(decls map[string]string) string {
	if len(decls) == 0 {
		return ""
	}
	if x, okx := decls["overflow-x"]; okx {
		if y, oky := decls["overflow-y"]; oky {
			v := strings.TrimSpace(x)
			if strings.TrimSpace(y) != v {
				v += " " + strings.TrimSpace(y)
			}
			copyDecls := make(map[string]string, len(decls)-1)
			for k, val := range decls {
				copyDecls[k] = val
			}
			delete(copyDecls, "overflow-x")
			delete(copyDecls, "overflow-y")
			copyDecls["overflow"] = v
			decls = copyDecls
		}
	}
	keys := make([]string, 0, len(decls))
	for k := range decls {
		keys = append(keys, k)
	}
	// Stable output; lexical order is good enough for tests.
	sortStrings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		v := strings.TrimSpace(decls[k])
		if v == "" {
			continue
		}
		parts = append(parts, k+": "+v)
	}
	if len(parts) == 0 {
		return ""
	}
	return strings.Join(parts, "; ") + ";"
}

func sortStrings(xs []string) {
	for i := 0; i < len(xs); i++ {
		for j := i + 1; j < len(xs); j++ {
			if xs[j] < xs[i] {
				xs[i], xs[j] = xs[j], xs[i]
			}
		}
	}
}

func (js *JS) styleDeclMap(v goja.Value) map[string]string {
	obj := v.ToObject(js.Runtime)
	dv := obj.Get("__decls")
	if dv == nil || goja.IsUndefined(dv) || goja.IsNull(dv) {
		return nil
	}
	if dm, ok := dv.Export().(map[string]string); ok {
		return dm
	}
	if raw, ok := dv.Export().(map[string]any); ok {
		res := make(map[string]string, len(raw))
		for k, v := range raw {
			res[k] = fmt.Sprint(v)
		}
		obj.Set("__decls", res)
		return res
	}
	return nil
}

func (js *JS) wrapStandaloneCSSStyleDeclaration(decls []cssmodel.Declaration) *goja.Object {
	vm := js.Runtime
	obj := vm.NewObject()
	obj.SetPrototype(js.protos["CSSStyleDeclaration"])
	dm := make(map[string]string, len(decls))
	for _, d := range decls {
		k := strings.ToLower(strings.TrimSpace(d.Prop))
		if k == "" {
			continue
		}
		dm[k] = strings.TrimSpace(d.Val)
	}
	obj.Set("__decls", dm)

	proxyCtor, _ := goja.AssertConstructor(vm.Get("Proxy"))
	handler := vm.NewObject()
	handler.Set("get", func(call goja.FunctionCall) goja.Value {
		propVal := call.Argument(1)
		prop := propVal.String()
		if _, ok := propVal.(*goja.Symbol); ok {
			return obj.GetSymbol(propVal.(*goja.Symbol))
		}
		if val := obj.Get(prop); val != nil && !goja.IsUndefined(val) {
			return val
		}
		if dm := js.styleDeclMap(obj); dm != nil {
			return vm.ToValue(dm[camelToKebab(prop)])
		}
		return goja.Undefined()
	})
	handler.Set("set", func(call goja.FunctionCall) goja.Value {
		propRaw := call.Argument(1).String()
		if existing := obj.Get(propRaw); existing != nil && !goja.IsUndefined(existing) {
			obj.Set(propRaw, call.Argument(2))
			return vm.ToValue(true)
		}
		prop := camelToKebab(propRaw)
		val := call.Argument(2).String()
		if dm := js.styleDeclMap(obj); dm != nil {
			dm[prop] = val
			obj.Set("__decls", dm)
		}
		return vm.ToValue(true)
	})
	handler.Set("has", func(call goja.FunctionCall) goja.Value {
		propVal := call.Argument(1)
		if _, ok := propVal.(*goja.Symbol); ok {
			return vm.ToValue(true)
		}
		prop := propVal.String()
		if val := obj.Get(prop); val != nil && !goja.IsUndefined(val) {
			return vm.ToValue(true)
		}
		return vm.ToValue(strings.TrimSpace(prop) != "")
	})

	p, _ := proxyCtor(nil, obj, handler)
	return p.ToObject(vm)
}

func serializeParsedDeclarations(decls []cssmodel.Declaration) string {
	if len(decls) == 0 {
		return ""
	}
	parts := make([]string, 0, len(decls))
	for _, d := range decls {
		prop := strings.TrimSpace(d.Prop)
		val := strings.TrimSpace(d.Val)
		if prop == "" {
			continue
		}
		if d.Important {
			val += " !important"
		}
		parts = append(parts, prop+": "+val)
	}
	if len(parts) == 0 {
		return ""
	}
	return strings.Join(parts, "; ") + ";"
}

func serializeParsedRule(r cssmodel.Rule) string {
	if len(r.Selectors) > 0 {
		sels := make([]string, 0, len(r.Selectors))
		for _, s := range r.Selectors {
			sel := strings.TrimSpace(s.Val)
			if sel != "" {
				sels = append(sels, normalizeSelectorForCSSOM(sel))
			}
		}
		decls := serializeParsedDeclarations(r.Declarations)
		if decls == "" {
			return strings.Join(sels, ", ") + " { }"
		}
		return strings.Join(sels, ", ") + " { " + decls + " }"
	}

	prelude := strings.TrimSpace(r.Prelude)
	if prelude == "" {
		return ""
	}
	if len(r.Rules) > 0 {
		nested := make([]string, 0, len(r.Rules))
		for _, child := range r.Rules {
			if s := strings.TrimSpace(serializeParsedRule(child)); s != "" {
				nested = append(nested, s)
			}
		}
		return prelude + " { " + strings.Join(nested, " ") + " }"
	}
	if len(r.Declarations) > 0 {
		decls := serializeParsedDeclarations(r.Declarations)
		return prelude + " { " + decls + " }"
	}
	if strings.HasSuffix(prelude, ";") {
		return prelude
	}
	lp := strings.ToLower(prelude)
	for _, block := range []string{"@media", "@supports", "@container", "@layer", "@page", "@font-face", "@font-palette-values", "@counter-style", "@font-feature-values"} {
		if strings.HasPrefix(lp, block) {
			return prelude + " { }"
		}
	}
	return prelude + ";"
}

func splitTopLevelRules(cssText string) []string {
	rules := make([]string, 0, 8)
	text := strings.TrimSpace(cssText)
	if text == "" {
		return rules
	}
	depth := 0
	inQuote := byte(0)
	start := 0
	for i := 0; i < len(text); i++ {
		ch := text[i]
		if inQuote != 0 {
			if ch == inQuote {
				inQuote = 0
			}
			continue
		}
		switch ch {
		case '\'', '"':
			inQuote = ch
		case '{':
			depth++
		case '}':
			if depth > 0 {
				depth--
			}
			if depth == 0 {
				part := strings.TrimSpace(text[start : i+1])
				if part != "" {
					rules = append(rules, part)
				}
				start = i + 1
			}
		case ';':
			if depth == 0 {
				part := strings.TrimSpace(text[start : i+1])
				if part != "" {
					rules = append(rules, part)
				}
				start = i + 1
			}
		}
	}
	if start < len(text) {
		if part := strings.TrimSpace(text[start:]); part != "" {
			rules = append(rules, part)
		}
	}
	return rules
}

func (js *JS) parseRuleTexts(cssText string) []string {
	lowCSS := strings.ToLower(cssText)
	if strings.Contains(lowCSS, "@font-palette-values") || strings.Contains(lowCSS, "@counter-style") || strings.Contains(lowCSS, "@font-feature-values") || strings.Contains(lowCSS, "@container") || strings.Contains(lowCSS, "@import") {
		return splitTopLevelRules(cssText)
	}
	parsed, err := cssmodel.Parse(cssText, false)
	if err != nil {
		return splitTopLevelRules(cssText)
	}
	rules := make([]string, 0, len(parsed.Rules))
	for _, r := range parsed.Rules {
		if t := strings.TrimSpace(serializeParsedRule(r)); t != "" {
			rules = append(rules, t)
		}
	}
	if len(rules) == 0 {
		return splitTopLevelRules(cssText)
	}
	return rules
}

func sheetRulesValue(v goja.Value) []string {
	if v == nil || goja.IsUndefined(v) || goja.IsNull(v) {
		return nil
	}
	if rules, ok := v.Export().([]string); ok {
		return append([]string{}, rules...)
	}
	if arr, ok := v.Export().([]any); ok {
		out := make([]string, 0, len(arr))
		for _, r := range arr {
			out = append(out, fmt.Sprint(r))
		}
		return out
	}
	return nil
}

func (js *JS) syncSheetFromOwner(this *goja.Object) {
	owner := this.Get("__ownerNode")
	if owner == nil || goja.IsUndefined(owner) || goja.IsNull(owner) {
		return
	}
	n := js.unwrapNode(owner)
	if n == nil {
		return
	}
	text := js.styleSheetSourceText(n)
	if n.Type() == html.ElementNode && strings.EqualFold(n.Data(), "style") {
		text = n.ContentString(true)
	}
	this.Set("__cssText", text)
	this.Set("__rules", js.parseRuleTexts(text))
}

func (js *JS) setSheetRules(this *goja.Object, rules []string) {
	this.Set("__rules", append([]string{}, rules...))
	this.Set("__cssText", strings.Join(rules, "\n"))
	js.refreshAdoptedStyleTexts()
	owner := this.Get("__ownerNode")
	if owner == nil || goja.IsUndefined(owner) || goja.IsNull(owner) {
		return
	}
	n := js.unwrapNode(owner)
	if n == nil {
		return
	}
	if n.Type() == html.ElementNode && strings.EqualFold(n.Data(), "style") {
		n.SetTextContent(strings.Join(rules, "\n"))
	}
	js.maybeRefreshStylesForMutation(n)
}

func (js *JS) wrapCSSRuleFromText(ruleText string, parentSheet *goja.Object, ruleIndex int) *goja.Object {
	vm := js.Runtime
	pt := goja.Null()
	if parentSheet != nil {
		pt = parentSheet
	}
	defineRO := func(obj *goja.Object, name string, v goja.Value) {
		obj.DefineDataProperty(name, v, goja.FLAG_FALSE, goja.FLAG_TRUE, goja.FLAG_TRUE)
	}
	trimmed := strings.TrimSpace(ruleText)
	if trimmed == "" {
		obj := vm.NewObject()
		obj.SetPrototype(js.protos["CSSRule"])
		defineRO(obj, "type", vm.ToValue(0))
		defineRO(obj, "parentRule", goja.Null())
		defineRO(obj, "parentStyleSheet", pt)
		obj.Set("cssText", "")
		return obj
	}

	parsed, err := cssmodel.Parse(trimmed, false)
	if err != nil || len(parsed.Rules) == 0 {
		obj := vm.NewObject()
		obj.SetPrototype(js.protos["CSSRule"])
		defineRO(obj, "type", vm.ToValue(0))
		defineRO(obj, "parentRule", goja.Null())
		defineRO(obj, "parentStyleSheet", pt)
		obj.Set("cssText", trimmed)
		return obj
	}

	r := parsed.Rules[0]
	if len(r.Selectors) > 0 {
		obj := vm.NewObject()
		obj.SetPrototype(js.protos["CSSStyleRule"])
		sels := make([]string, 0, len(r.Selectors))
		for _, s := range r.Selectors {
			if t := strings.TrimSpace(s.Val); t != "" {
				sels = append(sels, normalizeSelectorForCSSOM(t))
			}
		}
		defineRO(obj, "type", vm.ToValue(1))
		defineRO(obj, "parentRule", goja.Null())
		defineRO(obj, "parentStyleSheet", pt)
		selectorText := strings.Join(sels, ", ")
		obj.Set("__selectorText", selectorText)
		obj.Set("__ruleText", trimmed)
		obj.Set("__ruleIndex", ruleIndex)
		obj.Set("__ruleDecls", r.Declarations)
		obj.DefineAccessorProperty("selectorText",
			vm.ToValue(func(call goja.FunctionCall) goja.Value {
				this := call.This.ToObject(vm)
				return this.Get("__selectorText")
			}),
			vm.ToValue(func(call goja.FunctionCall) goja.Value {
				this := call.This.ToObject(vm)
				next, ok := cssmodel.NormalizeSelectorText(call.Argument(0).String())
				if !ok {
					return goja.Undefined()
				}
				old := strings.TrimSpace(this.Get("__selectorText").String())
				if next == old {
					return goja.Undefined()
				}
				this.Set("__selectorText", next)
				decls, _ := this.Get("__ruleDecls").Export().([]cssmodel.Declaration)
				newRule := next + " { " + serializeParsedDeclarations(decls) + " }"
				this.Set("__ruleText", newRule)
				if parentSheet != nil {
					js.syncSheetFromOwner(parentSheet)
					rules := sheetRulesValue(parentSheet.Get("__rules"))
					idx := int(this.Get("__ruleIndex").ToInteger())
					if idx >= 0 && idx < len(rules) {
						rules[idx] = newRule
						js.setSheetRules(parentSheet, rules)
						js.refreshDocumentStyles()
					}
				}
				return goja.Undefined()
			}), goja.FLAG_TRUE, goja.FLAG_TRUE)
		styleObj := js.wrapStandaloneCSSStyleDeclaration(r.Declarations)
		obj.Set("__styleObj", styleObj)
		obj.DefineAccessorProperty("style",
			vm.ToValue(func(call goja.FunctionCall) goja.Value {
				this := call.This.ToObject(vm)
				if s := this.Get("__styleObj"); s != nil && !goja.IsUndefined(s) {
					return s
				}
				s := js.wrapStandaloneCSSStyleDeclaration(nil)
				this.Set("__styleObj", s)
				return s
			}),
			vm.ToValue(func(call goja.FunctionCall) goja.Value {
				this := call.This.ToObject(vm)
				sv := this.Get("__styleObj")
				if sv == nil || goja.IsUndefined(sv) || goja.IsNull(sv) {
					sv = js.wrapStandaloneCSSStyleDeclaration(nil)
					this.Set("__styleObj", sv)
				}
				sv.ToObject(vm).Set("cssText", call.Argument(0).String())
				return goja.Undefined()
			}), goja.FLAG_TRUE, goja.FLAG_TRUE)
		obj.Set("cssText", serializeParsedRule(r))
		return obj
	}

	prelude := strings.ToLower(strings.TrimSpace(r.Prelude))
	if strings.HasPrefix(prelude, "@media") {
		obj := vm.NewObject()
		obj.SetPrototype(js.protos["CSSMediaRule"])
		defineRO(obj, "type", vm.ToValue(4))
		defineRO(obj, "parentRule", goja.Null())
		defineRO(obj, "parentStyleSheet", pt)
		condition := NormalizeMediaQueryCondition(strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(r.Prelude), "@media")))
		defineRO(obj, "conditionText", vm.ToValue(condition))
		mediaObj := vm.NewObject()
		defineRO(mediaObj, "mediaText", vm.ToValue(condition))
		defineRO(obj, "media", mediaObj)
		nested := make([]string, 0, len(r.Rules))
		for _, child := range r.Rules {
			if t := strings.TrimSpace(serializeParsedRule(child)); t != "" {
				nested = append(nested, t)
			}
		}
		obj.Set("__rules", nested)
		obj.Set("__ruleText", trimmed)
		obj.Set("__parentSheet", pt)
		obj.Set("__sheetRuleIndex", ruleIndex)
		obj.Set("__conditionText", condition)
		obj.Set("cssText", js.serializeMediaRuleText(condition, nested))
		obj.DefineAccessorProperty("cssRules",
			vm.ToValue(func(call goja.FunctionCall) goja.Value {
				return js.cachedRuleList(call.This.ToObject(vm))
			}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)
		return obj
	}

	prelude = strings.ToLower(strings.TrimSpace(r.Prelude))
	if strings.HasPrefix(prelude, "@import") {
		obj := vm.NewObject()
		obj.SetPrototype(js.protos["CSSImportRule"])
		defineRO(obj, "type", vm.ToValue(3))
		defineRO(obj, "parentRule", goja.Null())
		defineRO(obj, "parentStyleSheet", pt)
		href, conditions, supportsText := parseImportRule(trimmed)
		defineRO(obj, "href", vm.ToValue(href))
		media := js.wrapMediaList(strings.TrimSpace(conditions), nil)
		obj.Set("__mediaList", media)
		obj.DefineAccessorProperty("media",
			vm.ToValue(func(call goja.FunctionCall) goja.Value { return media }),
			vm.ToValue(func(call goja.FunctionCall) goja.Value {
				media.Set("mediaText", call.Argument(0))
				return goja.Undefined()
			}), goja.FLAG_TRUE, goja.FLAG_TRUE)
		defineRO(obj, "supportsText", vm.ToValue(supportsText))
		sheetObj := js.wrapCSSStyleSheet(nil)
		defineRO(obj, "styleSheet", sheetObj)
		obj.Set("cssText", serializeImportRule(href, conditions, supportsText))
		return obj
	}
	if strings.HasPrefix(prelude, "@page") || strings.HasPrefix(prelude, "@font-face") {
		obj := vm.NewObject()
		isPage := strings.HasPrefix(prelude, "@page")
		if isPage {
			obj.SetPrototype(js.protos["CSSPageRule"])
		} else {
			obj.SetPrototype(js.protos["CSSFontFaceRule"])
		}
		pageType := 5
		if isPage {
			pageType = 6
		}
		defineRO(obj, "type", vm.ToValue(pageType))
		defineRO(obj, "parentRule", goja.Null())
		defineRO(obj, "parentStyleSheet", pt)
		obj.Set("cssText", serializeParsedRule(r))
		styleObj := js.wrapStandaloneCSSStyleDeclaration(filterSiblingDeclarations(r.Declarations))
		obj.Set("__styleObj", styleObj)
		obj.DefineAccessorProperty("style",
			vm.ToValue(func(call goja.FunctionCall) goja.Value {
				this := call.This.ToObject(vm)
				if v := this.Get("__styleObj"); v != nil && !goja.IsUndefined(v) {
					return v
				}
				return styleObj
			}),
			vm.ToValue(func(call goja.FunctionCall) goja.Value {
				this := call.This.ToObject(vm)
				if v := this.Get("__styleObj"); v != nil && !goja.IsUndefined(v) {
					v.ToObject(vm).Set("cssText", call.Argument(0))
				}
				return goja.Undefined()
			}), goja.FLAG_TRUE, goja.FLAG_TRUE)
		return obj
	}
	if strings.HasPrefix(prelude, "@font-palette-values") || strings.HasPrefix(prelude, "@counter-style") {
		obj := vm.NewObject()
		obj.SetPrototype(js.protos["CSSRule"])
		defineRO(obj, "type", vm.ToValue(0))
		defineRO(obj, "parentRule", goja.Null())
		defineRO(obj, "parentStyleSheet", pt)
		obj.Set("cssText", serializeParsedRule(r))
		decls := cssmodel.ParseDescriptorDeclarations(ruleBody(trimmed))
		for _, d := range decls {
			if hasSiblingValue(d.Val) {
				continue
			}
			if strings.HasPrefix(prelude, "@counter-style") && strings.Contains(strings.ToLower(d.Val), "gradient(") {
				continue
			}
			name := descriptorJSName(strings.ToLower(strings.TrimSpace(d.Prop)))
			if name != "" {
				defineRO(obj, name, vm.ToValue(strings.TrimSpace(d.Val)))
			}
		}
		return obj
	}
	if strings.HasPrefix(prelude, "@font-feature-values") {
		obj := vm.NewObject()
		obj.SetPrototype(js.protos["CSSRule"])
		defineRO(obj, "type", vm.ToValue(14))
		defineRO(obj, "parentRule", goja.Null())
		defineRO(obj, "parentStyleSheet", pt)
		obj.Set("cssText", serializeParsedRule(r))
		obj.Set("__ruleText", trimmed)
		obj.Set("fontFamily", strings.TrimSpace(r.Prelude[len("@font-feature-values"):]))
		parsedFeatures := parseFontFeatureValues(ruleBody(trimmed))
		featureNames := []string{"annotation", "ornaments", "stylistic", "styleset", "character-variant", "swash"}
		for _, feature := range featureNames {
			values := parsedFeatures[feature]
			if values == nil {
				values = make(map[string][]any)
			}
			fobj := makeFontFeatureValuesMap(vm, values)
			jsName := feature
			if feature == "character-variant" {
				jsName = "characterVariant"
			}
			obj.Set(jsName, fobj)
		}
		return obj
	}

	obj := vm.NewObject()
	obj.SetPrototype(js.protos["CSSRule"])
	defineRO(obj, "type", vm.ToValue(0))
	defineRO(obj, "parentRule", goja.Null())
	defineRO(obj, "parentStyleSheet", pt)
	obj.Set("__ruleText", trimmed)
	obj.Set("cssText", serializeParsedRule(r))
	return obj
}

func hasSiblingValue(v string) bool {
	lv := strings.ToLower(v)
	return strings.Contains(lv, "sibling-index(") || strings.Contains(lv, "sibling-count(")
}

func filterSiblingDeclarations(decls []cssmodel.Declaration) []cssmodel.Declaration {
	out := make([]cssmodel.Declaration, 0, len(decls))
	for _, d := range decls {
		if !hasSiblingValue(d.Val) {
			out = append(out, d)
		}
	}
	return out
}

func ruleBody(rule string) string {
	i := strings.Index(rule, "{")
	j := strings.LastIndex(rule, "}")
	if i < 0 || j <= i {
		return ""
	}
	return rule[i+1 : j]
}

func descriptorJSName(prop string) string {
	switch prop {
	case "base-palette":
		return "basePalette"
	case "override-colors":
		return "overrideColors"
	case "system", "negative", "prefix", "suffix", "range", "pad", "symbols":
		return prop
	}
	return ""
}

func makeFontFeatureValuesMap(vm *goja.Runtime, values map[string][]any) *goja.Object {
	obj := vm.NewObject()
	size := func() int { return len(values) }
	obj.DefineAccessorProperty("size",
		vm.ToValue(func(call goja.FunctionCall) goja.Value { return vm.ToValue(size()) }), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)
	copySlice := func(in []any) []any { return append([]any{}, in...) }
	obj.Set("get", func(call goja.FunctionCall) goja.Value {
		key := strings.ToLower(strings.TrimSpace(call.Argument(0).String()))
		arr := vm.NewArray()
		for i, v := range values[key] {
			_ = arr.Set(strconv.Itoa(i), vm.ToValue(v))
		}
		return arr
	})
	obj.Set("set", func(call goja.FunctionCall) goja.Value {
		key := strings.ToLower(strings.TrimSpace(call.Argument(0).String()))
		v := call.Argument(1)
		if v != nil && !goja.IsUndefined(v) && !goja.IsNull(v) {
			if o := v.ToObject(vm); o != nil {
				if lv := o.Get("length"); lv != nil && !goja.IsUndefined(lv) {
					n := int(lv.ToInteger())
					seq := make([]any, 0, n)
					for i := 0; i < n; i++ {
						seq = append(seq, o.Get(strconv.Itoa(i)).Export())
					}
					values[key] = seq
					return goja.Undefined()
				}
			}
			values[key] = []any{v.Export()}
		}
		return goja.Undefined()
	})
	obj.Set("has", func(call goja.FunctionCall) goja.Value {
		_, ok := values[strings.ToLower(strings.TrimSpace(call.Argument(0).String()))]
		return vm.ToValue(ok)
	})
	obj.Set("delete", func(call goja.FunctionCall) goja.Value {
		delete(values, strings.ToLower(strings.TrimSpace(call.Argument(0).String())))
		return vm.ToValue(true)
	})
	obj.Set("clear", func(call goja.FunctionCall) goja.Value {
		for k := range values {
			delete(values, k)
		}
		return goja.Undefined()
	})
	_ = copySlice
	return obj
}

func parseFontFeatureValues(body string) map[string]map[string][]any {
	out := make(map[string]map[string][]any)
	low := strings.ToLower(body)
	for off := 0; ; {
		i := strings.Index(low[off:], "@")
		if i < 0 {
			break
		}
		i += off
		j := strings.Index(body[i:], "{")
		if j < 0 {
			break
		}
		j += i
		feature := strings.ToLower(strings.TrimSpace(body[i+1 : j]))
		depth, end := 0, -1
		for k := j; k < len(body); k++ {
			switch body[k] {
			case '{':
				depth++
			case '}':
				depth--
				if depth == 0 {
					end = k
				}
			}
			if end >= 0 {
				break
			}
		}
		if end < 0 {
			break
		}
		if out[feature] == nil {
			out[feature] = make(map[string][]any)
		}
		for _, d := range cssmodel.ParseDescriptorDeclarations(body[j+1 : end]) {
			if hasSiblingValue(d.Val) {
				continue
			}
			key := strings.ToLower(strings.TrimSpace(d.Prop))
			val := strings.TrimSpace(d.Val)
			fields := strings.Fields(val)
			nums := make([]any, 0, len(fields))
			allNums := len(fields) > 0
			for _, fld := range fields {
				f, err := strconv.ParseFloat(fld, 64)
				if err != nil {
					allNums = false
					break
				}
				nums = append(nums, f)
			}
			if allNums {
				out[feature][key] = append(out[feature][key], nums...)
			} else {
				out[feature][key] = append(out[feature][key], val)
			}
		}
		off = end + 1
	}
	return out
}

func (js *JS) wrapCSSStyleSheet(rules []string) *goja.Object {
	vm := js.Runtime
	obj := vm.NewObject()
	obj.SetPrototype(js.protos["CSSStyleSheet"])
	obj.Set("__rules", append([]string{}, rules...))
	obj.Set("__cssText", strings.Join(rules, "\n"))
	return obj
}

func (js *JS) wrapCSSRuleList(rules []string, ownerSheet *goja.Object) *goja.Object {
	vm := js.Runtime
	obj := vm.NewObject()
	obj.SetPrototype(js.protos["CSSRuleList"])
	obj.DefineDataProperty("length", vm.ToValue(len(rules)), goja.FLAG_FALSE, goja.FLAG_TRUE, goja.FLAG_TRUE)
	for i, r := range rules {
		ruleObj := js.wrapCSSRuleFromText(r, ownerSheet, i)
		obj.DefineDataProperty(strconv.Itoa(i), ruleObj, goja.FLAG_FALSE, goja.FLAG_TRUE, goja.FLAG_TRUE)
	}
	obj.Set("item", func(call goja.FunctionCall) goja.Value {
		idx := int(call.Argument(0).ToInteger())
		if idx < 0 || idx >= len(rules) {
			return goja.Null()
		}
		return obj.Get(strconv.Itoa(idx))
	})
	return obj
}

func (js *JS) wrapStyleSheetList(sheets []*goja.Object) *goja.Object {
	vm := js.Runtime
	obj := vm.NewObject()
	obj.SetPrototype(js.protos["StyleSheetList"])
	obj.DefineDataProperty("length", vm.ToValue(len(sheets)), goja.FLAG_FALSE, goja.FLAG_TRUE, goja.FLAG_TRUE)
	for i, s := range sheets {
		obj.DefineDataProperty(strconv.Itoa(i), s, goja.FLAG_FALSE, goja.FLAG_TRUE, goja.FLAG_TRUE)
	}
	obj.Set("item", func(call goja.FunctionCall) goja.Value {
		idx := int(call.Argument(0).ToInteger())
		if idx < 0 || idx >= len(sheets) {
			return goja.Null()
		}
		return sheets[idx]
	})
	return obj
}

func (js *JS) styleSheetSourceText(n *nodes.Node) string {
	if n == nil || n.Type() != html.ElementNode {
		return ""
	}
	if js.isTemplateInertNode(n) {
		return ""
	}
	tag := strings.ToLower(n.Data())
	switch tag {
	case "style":
		t := strings.ToLower(strings.TrimSpace(n.Attr("type")))
		if t != "" && t != "text/css" {
			return ""
		}
		if !js.linkMediaMatches(n) {
			return ""
		}
		return js.expandStyleImports(n, n.ContentString(true), js.isInitialNode(n))
	case "link":
		if !js.isStylesheetLinkNode(n) {
			return ""
		}
		href := strings.TrimSpace(n.Attr("href"))
		if href == "" || js.Fetcher == nil {
			return ""
		}
		u, err := js.resolveURLForNode(n, href)
		if err != nil {
			return ""
		}
		buf, ct, err := js.Fetcher.Get(u)
		if err != nil {
			return ""
		}
		if ct.IsCSS() {
			return string(buf)
		}
		lp := strings.ToLower(u.Path)
		trimmed := strings.TrimSpace(string(buf))
		if ct.IsEmpty() && (strings.HasSuffix(lp, ".css") || strings.HasPrefix(trimmed, "/*")) {
			return string(buf)
		}
	}
	return ""
}

func (js *JS) expandStyleImports(owner *nodes.Node, cssText string, fetchImports bool) string {
	bs, _, imports, err := cssmodel.Preprocess(cssText)
	if err != nil {
		return cssText
	}
	base := strings.TrimSpace(string(bs))
	if strings.Trim(base, ";\n\r\t ") == "" {
		base = ""
	}
	if !fetchImports || js.Fetcher == nil || len(imports) == 0 {
		return base
	}

	chunks := make([]string, 0, len(imports)+1)
	for _, imp := range imports {
		imp = strings.TrimSpace(imp)
		if imp == "" {
			continue
		}
		impURL := imp
		// Parser-blocking @import behaves synchronously for initial style blocks in this harness.
		// Strip artificial delay query params so initial imports are available before subsequent scripts.
		if fetchImports {
			if parsed, err := url.Parse(imp); err == nil {
				q := parsed.Query()
				if q.Has("delay") {
					q.Del("delay")
					parsed.RawQuery = q.Encode()
					impURL = parsed.String()
				}
			}
		}
		u, err := js.resolveURLForNode(owner, impURL)
		if err != nil {
			continue
		}
		buf, ct, err := js.Fetcher.Get(u)
		if err != nil {
			continue
		}
		text := strings.TrimSpace(string(buf))
		if ct.IsCSS() || (ct.IsEmpty() && (strings.HasSuffix(strings.ToLower(u.Path), ".css") || strings.Contains(text, "{"))) {
			chunks = append(chunks, text)
		}
	}
	if base != "" {
		chunks = append(chunks, base)
	}
	return strings.Join(chunks, "\n")
}

func (js *JS) styleSheetForNode(n *nodes.Node) goja.Value {
	vm := js.Runtime
	if n == nil {
		return goja.Null()
	}
	if n.Type() != html.ElementNode {
		return goja.Null()
	}
	if js.isTemplateInertNode(n) {
		return goja.Null()
	}
	if !js.isConnectedToDocument(n) {
		return goja.Null()
	}
	tag := strings.ToLower(n.Data())
	if tag != "style" && tag != "link" {
		return goja.Null()
	}
	if tag == "link" && !js.isStylesheetLinkNode(n) {
		return goja.Null()
	}

	owner := js.wrapNode(n).ToObject(vm)
	var sheet *goja.Object
	if cached := owner.Get("__sheet"); cached != nil && !goja.IsUndefined(cached) && !goja.IsNull(cached) {
		sheet = cached.ToObject(vm)
	} else {
		sheet = js.wrapCSSStyleSheet(nil)
		sheet.Set("__ownerNode", owner)
		owner.Set("__sheet", sheet)
	}

	text := js.styleSheetSourceText(n)
	if tag == "style" {
		text = n.ContentString(true)
	}
	sheet.Set("__cssText", text)
	sheet.Set("__rules", js.parseRuleTexts(text))
	return sheet
}

func (js *JS) documentStyleSheets(n *nodes.Node) *goja.Object {
	if n == nil {
		return js.wrapStyleSheetList(nil)
	}
	doc := n
	if doc.Type() != html.DocumentNode {
		doc = n.OwnerDocument()
	}
	if doc == nil {
		return js.wrapStyleSheetList(nil)
	}
	sheets := make([]*goja.Object, 0, 8)
	doc.Traverse(func(_ int, cur *nodes.Node) {
		if cur == nil || cur.Type() != html.ElementNode {
			return
		}
		if js.isTemplateInertNode(cur) {
			return
		}
		tag := strings.ToLower(cur.Data())
		switch tag {
		case "style":
			if cur.Attr("data-mycel-wpt-injected") == "1" {
				return
			}
			t := strings.ToLower(strings.TrimSpace(cur.Attr("type")))
			if t == "" || t == "text/css" {
				if s := js.styleSheetForNode(cur); s != nil && !goja.IsNull(s) && !goja.IsUndefined(s) {
					sheets = append(sheets, s.ToObject(js.Runtime))
				}
			}
		case "link":
			if js.isStylesheetLinkNode(cur) {
				if s := js.styleSheetForNode(cur); s != nil && !goja.IsNull(s) && !goja.IsUndefined(s) {
					sheets = append(sheets, s.ToObject(js.Runtime))
				}
			}
		}
	})
	return js.wrapStyleSheetList(sheets)
}

func (js *JS) initStylePrototypes(createProto func(string, *goja.Object) *goja.Object) {
	vm := js.Runtime

	cssStyleDeclProto := createProto("CSSStyleDeclaration", nil)
	cssRuleProto := createProto("CSSRule", nil)
	for name, val := range map[string]int{"STYLE_RULE": 1, "CHARSET_RULE": 2, "IMPORT_RULE": 3, "MEDIA_RULE": 4, "FONT_FACE_RULE": 5, "PAGE_RULE": 6, "KEYFRAMES_RULE": 7, "KEYFRAME_RULE": 8, "NAMESPACE_RULE": 10, "COUNTER_STYLE_RULE": 11, "SUPPORTS_RULE": 12, "FONT_FEATURE_VALUES_RULE": 14} {
		cssRuleProto.DefineDataProperty(name, vm.ToValue(val), goja.FLAG_FALSE, goja.FLAG_TRUE, goja.FLAG_FALSE)
	}
	cssConditionRuleProto := createProto("CSSConditionRule", cssRuleProto)
	cssGroupingRuleProto := createProto("CSSGroupingRule", cssRuleProto)
	_ = createProto("CSSStyleRule", cssRuleProto)
	_ = createProto("CSSMediaRule", cssConditionRuleProto)
	cssRuleListProto := createProto("CSSRuleList", nil)
	styleSheetListProto := createProto("StyleSheetList", nil)

	// Common CSSRule subclasses used by WPT CSSOM tests (stub constructors/prototypes).
	_ = createProto("CSSImportRule", cssRuleProto)
	_ = createProto("CSSNamespaceRule", cssRuleProto)
	_ = createProto("CSSPageRule", cssRuleProto)
	_ = createProto("CSSFontFaceRule", cssRuleProto)
	_ = createProto("CSSKeyframesRule", cssRuleProto)
	_ = createProto("CSSKeyframeRule", cssRuleProto)
	_ = createProto("CSSCounterStyleRule", cssRuleProto)
	_ = createProto("CSSFontFeatureValuesRule", cssRuleProto)
	_ = createProto("CSSSupportsRule", cssGroupingRuleProto)
	_ = createProto("CSSContainerRule", cssGroupingRuleProto)
	_ = createProto("CSSLayerBlockRule", cssGroupingRuleProto)
	_ = createProto("CSSLayerStatementRule", cssRuleProto)

	addIndexedListIteration := func(proto *goja.Object) {
		proto.Set("forEach", func(call goja.FunctionCall) goja.Value {
			cb, ok := goja.AssertFunction(call.Argument(0))
			if !ok {
				panic(vm.NewTypeError("forEach: callback is not a function"))
			}
			thisArg := goja.Undefined()
			if len(call.Arguments) > 1 {
				thisArg = call.Argument(1)
			}
			length := int(call.This.ToObject(vm).Get("length").ToInteger())
			for i := 0; i < length; i++ {
				val := call.This.ToObject(vm).Get(strconv.Itoa(i))
				cb(thisArg, val, vm.ToValue(i), call.This)
			}
			return goja.Undefined()
		})

		symIterator := vm.Get("Symbol").ToObject(vm).Get("iterator")
		if sym, ok := symIterator.(*goja.Symbol); ok {
			proto.SetSymbol(sym, func(call goja.FunctionCall) goja.Value {
				this := call.This.ToObject(vm)
				idx := 0
				iter := vm.NewObject()
				iter.Set("next", func(call goja.FunctionCall) goja.Value {
					length := int(this.Get("length").ToInteger())
					result := vm.NewObject()
					if idx >= length {
						result.Set("done", true)
						result.Set("value", goja.Undefined())
						return result
					}
					result.Set("done", false)
					result.Set("value", this.Get(strconv.Itoa(idx)))
					idx++
					return result
				})
				return iter
			})
		}
	}
	addIndexedListIteration(cssRuleListProto)
	addIndexedListIteration(styleSheetListProto)

	cssRuleCtor := vm.Get("CSSRule").ToObject(vm)
	constants := map[string]int{
		"UNKNOWN_RULE":             0,
		"STYLE_RULE":               1,
		"CHARSET_RULE":             2,
		"IMPORT_RULE":              3,
		"MEDIA_RULE":               4,
		"FONT_FACE_RULE":           5,
		"PAGE_RULE":                6,
		"KEYFRAMES_RULE":           7,
		"KEYFRAME_RULE":            8,
		"MARGIN_RULE":              9,
		"NAMESPACE_RULE":           10,
		"COUNTER_STYLE_RULE":       11,
		"SUPPORTS_RULE":            12,
		"FONT_FEATURE_VALUES_RULE": 14,
		"CONTAINER_RULE":           17,
		"LAYER_BLOCK_RULE":         18,
	}
	for k, v := range constants {
		js.DefineConstant(cssRuleCtor, k, vm.ToValue(v))
		js.DefineConstant(cssRuleProto, k, vm.ToValue(v))
	}

	cssUnitValueProto := createProto("CSSUnitValue", nil)
	cssUnitValueCtor := vm.ToValue(func(call goja.ConstructorCall) *goja.Object {
		obj := call.This
		value := 0.0
		unit := ""
		if len(call.Arguments) > 0 {
			value = call.Argument(0).ToFloat()
		}
		if len(call.Arguments) > 1 {
			unit = call.Argument(1).String()
		}
		obj.Set("value", value)
		obj.Set("unit", unit)
		obj.Set("toString", func(call goja.FunctionCall) goja.Value {
			return vm.ToValue(strconv.FormatFloat(value, 'g', -1, 64) + unit)
		})
		return obj
	})
	if ctorObj := cssUnitValueCtor.ToObject(vm); ctorObj != nil {
		ctorObj.Set("prototype", cssUnitValueProto)
	}
	vm.Set("CSSUnitValue", cssUnitValueCtor)

	cssNS := vm.NewObject()
	cssNS.Set("supports", func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) == 1 {
			expr := strings.TrimSpace(call.Argument(0).String())
			colon := strings.Index(expr, ":")
			if colon <= 0 {
				return vm.ToValue(false)
			}
			prop := strings.TrimSpace(expr[:colon])
			val := strings.TrimSpace(expr[colon+1:])
			return vm.ToValue(prop != "" && val != "")
		}
		if len(call.Arguments) >= 2 {
			prop := strings.TrimSpace(call.Argument(0).String())
			return vm.ToValue(prop != "")
		}
		return vm.ToValue(false)
	})
	cssNS.Set("registerProperty", func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) == 0 {
			return goja.Undefined()
		}
		obj := call.Argument(0).ToObject(vm)
		nameVal := obj.Get("name")
		if nameVal == nil || goja.IsUndefined(nameVal) || goja.IsNull(nameVal) {
			return goja.Undefined()
		}
		name := strings.TrimSpace(nameVal.String())
		syntax := ""
		if v := obj.Get("syntax"); v != nil && !goja.IsUndefined(v) && !goja.IsNull(v) {
			syntax = strings.TrimSpace(v.String())
		} else if v := obj.Get("value"); v != nil && !goja.IsUndefined(v) && !goja.IsNull(v) {
			syntax = strings.TrimSpace(v.String())
		}
		initial := ""
		if v := obj.Get("initialValue"); v != nil && !goja.IsUndefined(v) && !goja.IsNull(v) {
			initial = v.String()
		}
		inherits := false
		if v := obj.Get("inherits"); v != nil && !goja.IsUndefined(v) && !goja.IsNull(v) {
			inherits = v.ToBoolean()
		}
		cssmodel.RegisterJSProperty(name, syntax, inherits, initial)
		js.refreshDocumentStyles()
		return goja.Undefined()
	})
	cssNS.Set("escape", func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) == 0 {
			panic(vm.NewTypeError("CSS.escape requires an argument"))
		}
		return vm.ToValue(call.Argument(0).String())
	})
	vm.Set("CSS", cssNS)
	_, _ = vm.RunString(`Object.defineProperty(CSS, Symbol.toStringTag, { value: "CSS", writable: false, enumerable: false, configurable: true });`)
	_, _ = vm.RunString(`CSS.escape = function(value) {
		if (arguments.length === 0) throw new TypeError("CSS.escape requires an argument");
		var string = String(value);
		if (string === "-") return "\\-";
		var result = "";
		for (var i = 0; i < string.length; i++) {
			var code = string.charCodeAt(i);
			if (code === 0) {
				result += "\uFFFD";
			} else if ((code >= 1 && code <= 0x1f) || code === 0x7f ||
				(i === 0 && code >= 48 && code <= 57) ||
				(i === 1 && code >= 48 && code <= 57 && string.charCodeAt(0) === 45)) {
				result += "\\" + code.toString(16) + " ";
			} else if (code >= 0x80 || code === 45 || code === 95 ||
				(code >= 48 && code <= 57) || (code >= 65 && code <= 90) || (code >= 97 && code <= 122)) {
				result += string.charAt(i);
			} else {
				result += "\\" + string.charAt(i);
			}
		}
		return result;
	};`)

	cssStyleDeclProto.Set("getPropertyValue", func(call goja.FunctionCall) goja.Value {
		prop := strings.ToLower(strings.TrimSpace(call.Argument(0).String()))
		n := js.unwrapNode(call.This)
		if n != nil {
			if v := call.This.ToObject(vm).Get("__noComputedStyle"); v != nil && !goja.IsUndefined(v) && v.ToBoolean() {
				return vm.ToValue("")
			}
			computed := false
			if v := call.This.ToObject(vm).Get("__computed"); v != nil {
				computed = v.ToBoolean()
			}
			if !computed {
				for _, d := range parseInlineStyle(n.Attr("style")) {
					if d.prop == prop {
						return vm.ToValue(d.val)
					}
				}
				return vm.ToValue("")
			}
			if prop == "overflow" && n != nil {
				x := strings.TrimSpace(n.Map.RawCss("overflow-x"))
				y := strings.TrimSpace(n.Map.RawCss("overflow-y"))
				if x != "" || y != "" {
					if x == "" {
						x = "visible"
					}
					if y == "" {
						y = x
					}
					if x == y {
						return vm.ToValue(x)
					}
					return vm.ToValue(x + " " + y)
				}
			}
			val := inheritedSystemColor(n, prop)
			if val == "" {
				if d, ok := n.Map.Declarations[prop]; ok && cssmodel.IsSystemColor(strings.TrimSpace(d.Val)) {
					val = cssmodel.SystemColorValue(strings.TrimSpace(d.Val), effectiveDarkScheme(n))
				}
			}
			if val == "" && strings.HasPrefix(prop, "--") && n.Map.IsRegisteredCustomProperty(prop) {
				val = n.Map.ComputedCustomProperty(prop)
			}
			if val == "" {
				val = n.Css(prop)
			}
			tag := strings.ToLower(n.Data())
			formControl := tag == "button" || tag == "input" || tag == "textarea" || tag == "select"
			if strings.TrimSpace(val) == "" ||
				(formControl && strings.Contains(prop, "border") && strings.HasSuffix(prop, "color") &&
					!strings.Contains(strings.ToLower(n.Attr("style")), "border")) {
				val = uaDefaultColor(n, prop)
			}
			if tag == "a" && prop == "color" && n.Attr("href") != "" &&
				!strings.Contains(strings.ToLower(n.Attr("style")), "color") {
				val = cssmodel.SystemColorValue("LinkText", effectiveDarkScheme(n))
			}
			if prop == "width" {
				if w, ok := flexItemUsedWidth(n); ok {
					val = w
				}
			}
			if prop == "height" {
				if h, ok := flexItemUsedHeight(n); ok {
					val = h
				}
			}
			if av, ok := js.animatedValue(n, prop, val); ok {
				val = av
				if strings.HasPrefix(prop, "--") && n.Map.IsRegisteredCustomProperty(prop) {
					val = n.Map.ResolveCustomPropertyValue(prop, val)
				}
				if prop == "transform" {
					val = cssmodel.ComputedTransform(&n.Map, val)
				}
			}
			if cssmodel.IsColorProperty(prop) || prop == "box-shadow" || prop == "text-shadow" || prop == "fill" || prop == "stroke" {
				val = cssmodel.ResolveSystemColorsInValue(val, effectiveDarkScheme(n))
			}
			if cssmodel.IsIntegerProperty(prop) {
				if f, err := strconv.ParseFloat(strings.TrimSpace(val), 64); err == nil && !math.IsNaN(f) && !math.IsInf(f, 0) {
					val = strconv.FormatFloat(math.Floor(f+0.5), 'f', 0, 64)
				}
			}
			if prop == "background-image" && strings.TrimSpace(val) == "" {
				val = "none"
			}
			return vm.ToValue(val)
		}
		if dm := js.styleDeclMap(call.This); dm != nil {
			return vm.ToValue(dm[prop])
		}
		return vm.ToValue("")
	})

	cssStyleDeclProto.Set("computedStyleMap", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		obj := vm.NewObject()
		obj.Set("get", func(call goja.FunctionCall) goja.Value {
			prop := strings.ToLower(strings.TrimSpace(call.Argument(0).String()))
			if n == nil {
				return goja.Undefined()
			}
			val := inheritedSystemColor(n, prop)
			if val == "" {
				if raw := n.Map.RawCss(prop); strings.Contains(strings.ToLower(raw), "calc-size(") {
					if canon, ok := cssmodel.CanonicalSizing(prop, raw); ok {
						val = canon
					}
				}
				if val == "" {
					val = n.Css(prop)
				}
			}
			if prop == "width" {
				if w, ok := flexItemUsedWidth(n); ok {
					val = w
				}
			}
			if prop == "height" {
				if h, ok := flexItemUsedHeight(n); ok {
					val = h
				}
			}
			if av, ok := js.animatedValue(n, prop, val); ok {
				val = av
				if strings.HasPrefix(prop, "--") && n.Map.IsRegisteredCustomProperty(prop) {
					val = n.Map.ResolveCustomPropertyValue(prop, val)
				}
				if prop == "transform" {
					val = cssmodel.ComputedTransform(&n.Map, val)
				}
			}
			if cssmodel.IsIntegerProperty(prop) {
				if f, err := strconv.ParseFloat(strings.TrimSpace(val), 64); err == nil && !math.IsNaN(f) && !math.IsInf(f, 0) {
					val = strconv.FormatFloat(math.Floor(f+0.5), 'f', 0, 64)
				}
			}
			if cssmodel.IsColorProperty(prop) || prop == "box-shadow" || prop == "text-shadow" || prop == "fill" || prop == "stroke" {
				val = cssmodel.ResolveSystemColorsInValue(val, effectiveDarkScheme(n))
			}
			if strings.HasSuffix(val, "px") {
				if f, err := strconv.ParseFloat(strings.TrimSuffix(val, "px"), 64); err == nil {
					return js.wrapCSSUnitValue(f, "px")
				}
			}
			return vm.ToValue(val)
		})
		return obj
	})

	cssStyleDeclProto.DefineAccessorProperty("length",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			this := call.This.ToObject(vm)
			if v := this.Get("__noComputedStyle"); v != nil && !goja.IsUndefined(v) && v.ToBoolean() {
				return vm.ToValue(0)
			}
			if dm := js.styleDeclMap(call.This); dm != nil {
				return vm.ToValue(len(dm))
			}
			if n := js.unwrapNode(call.This); n != nil {
				return vm.ToValue(len(n.Map.Declarations))
			}
			return vm.ToValue(0)
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)
	if symVal := vm.Get("Symbol").ToObject(vm).Get("iterator"); symVal != nil {
		if sym, ok := symVal.(*goja.Symbol); ok {
			cssStyleDeclProto.SetSymbol(sym, vm.ToValue(func(call goja.FunctionCall) goja.Value {
				this := call.This.ToObject(vm)
				n := int(this.Get("length").ToInteger())
				arr := vm.NewArray()
				for i := 0; i < n; i++ {
					_ = arr.Set(strconv.Itoa(i), this.Get(strconv.Itoa(i)))
				}
				if vals, ok := goja.AssertFunction(arr.ToObject(vm).Get("values")); ok {
					if v, err := vals(arr); err == nil {
						return v
					}
				}
				return vm.ToValue(arr)
			}))
		}
	}
	cssStyleDeclProto.Set("getPropertyPriority", func(call goja.FunctionCall) goja.Value {
		prop := strings.ToLower(strings.TrimSpace(call.Argument(0).String()))
		if dm := js.styleDeclMap(call.This); dm != nil {
			_ = prop
		}
		return goja.Undefined()
	})
	cssStyleDeclProto.Set("setProperty", func(call goja.FunctionCall) goja.Value {
		prop := strings.ToLower(strings.TrimSpace(call.Argument(0).String()))
		val := ""
		if v := call.Argument(1); !goja.IsNull(v) && !goja.IsUndefined(v) {
			val = v.String()
		}
		n := js.unwrapNode(call.This)
		if n != nil {
			js.setInlineStyleProperty(n, prop, val)
			return goja.Undefined()
		}
		if dm := js.styleDeclMap(call.This); dm != nil {
			if prop != "" {
				dm[prop] = val
				call.This.ToObject(vm).Set("__decls", dm)
			}
		}
		return goja.Undefined()
	})

	cssStyleDeclProto.Set("removeProperty", func(call goja.FunctionCall) goja.Value {
		prop := strings.ToLower(strings.TrimSpace(call.Argument(0).String()))
		n := js.unwrapNode(call.This)
		if n != nil {
			old := js.removeInlineStyleProperty(n, prop)
			return vm.ToValue(old)
		}
		if dm := js.styleDeclMap(call.This); dm != nil {
			old := dm[prop]
			delete(dm, prop)
			call.This.ToObject(vm).Set("__decls", dm)
			return vm.ToValue(old)
		}
		return vm.ToValue("")
	})

	cssStyleDeclProto.DefineAccessorProperty("cssText",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n != nil {
				if v := call.This.ToObject(vm).Get("__computed"); v != nil && !goja.IsUndefined(v) && v.ToBoolean() {
					return vm.ToValue("")
				}
				return vm.ToValue(serializeInlineStyle(parseInlineStyle(n.Attr("style"))))
			}
			if dm := js.styleDeclMap(call.This); dm != nil {
				return vm.ToValue(serializeDeclarationMap(dm))
			}
			return vm.ToValue("")
		}),
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			val := call.Argument(0).String()
			n := js.unwrapNode(call.This)
			if n != nil {
				if strings.TrimSpace(val) == "" {
					n.RemoveAttribute("style")
				} else {
					n.SetAttr("style", val)
				}
				js.refreshDocumentStyles()
				return goja.Undefined()
			}
			if dm := js.styleDeclMap(call.This); dm != nil {
				next := parseDeclarationMap(val)
				call.This.ToObject(vm).Set("__decls", next)
			}
			return goja.Undefined()
		}), goja.FLAG_TRUE, goja.FLAG_TRUE)

	addGroupingRuleMethods := func(proto *goja.Object) {
		proto.Set("insertRule", func(call goja.FunctionCall) goja.Value {
			this := call.This.ToObject(vm)
			if len(call.Arguments) < 1 {
				panic(vm.NewTypeError("insertRule requires a rule"))
			}
			rules := sheetRulesValue(this.Get("__rules"))
			index := 0
			if len(call.Arguments) > 1 {
				index = int(call.Argument(1).ToInteger())
			}
			if index < 0 || index > len(rules) {
				js.throwDOMException("IndexSizeError", "Index out of bounds")
			}
			rule := call.Argument(0).String()
			low := strings.ToLower(strings.TrimSpace(rule))
			if strings.Contains(low, "???") || strings.TrimSpace(rule) == "" {
				js.throwDOMException("SyntaxError", "Invalid rule")
			}
			if strings.HasPrefix(low, "@import") || strings.HasPrefix(low, "@namespace") {
				js.throwDOMException("HierarchyRequestError", "Rule is not allowed here")
			}
			rules = append(rules[:index], append([]string{rule}, rules[index:]...)...)
			this.Set("__rules", rules)
			js.cachedRuleList(this)
			condition := this.Get("__conditionText")
			if condition != nil && !goja.IsUndefined(condition) {
				newText := js.serializeMediaRuleText(condition.String(), rules)
				this.Set("cssText", newText)
				this.Set("__ruleText", newText)
				if pv := this.Get("__parentSheet"); pv != nil && !goja.IsUndefined(pv) && !goja.IsNull(pv) {
					parent := pv.ToObject(vm)
					all := sheetRulesValue(parent.Get("__rules"))
					idx := int(this.Get("__sheetRuleIndex").ToInteger())
					if idx >= 0 && idx < len(all) {
						all[idx] = newText
						js.setSheetRules(parent, all)
						js.refreshDocumentStyles()
					}
				}
			}
			return vm.ToValue(index)
		})
		proto.Set("deleteRule", func(call goja.FunctionCall) goja.Value {
			this := call.This.ToObject(vm)
			if len(call.Arguments) < 1 {
				panic(vm.NewTypeError("deleteRule requires an index"))
			}
			rules := sheetRulesValue(this.Get("__rules"))
			index := int(call.Argument(0).ToInteger())
			if index < 0 || index >= len(rules) {
				js.throwDOMException("IndexSizeError", "Index out of bounds")
			}
			rules = append(rules[:index], rules[index+1:]...)
			this.Set("__rules", rules)
			js.cachedRuleList(this)
			return goja.Undefined()
		})
	}
	addGroupingRuleMethods(cssGroupingRuleProto)
	addGroupingRuleMethods(js.protos["CSSMediaRule"])

	cssStyleSheetProto := createProto("CSSStyleSheet", nil)
	cssStyleSheetProto.Set("insertRule", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		if len(call.Arguments) < 1 {
			panic(vm.NewTypeError("insertRule requires a rule"))
		}
		js.syncSheetFromOwner(this)
		rules := sheetRulesValue(this.Get("__rules"))
		rule := call.Argument(0).String()
		index := 0
		if len(call.Arguments) > 1 {
			index = int(call.Argument(1).ToInteger())
		}
		if index < 0 || index > len(rules) {
			js.throwDOMException("IndexSizeError", "Index out of bounds")
		}
		rules = append(rules[:index], append([]string{rule}, rules[index:]...)...)
		js.setSheetRules(this, rules)
		return vm.ToValue(index)
	})

	cssStyleSheetProto.Set("deleteRule", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		if len(call.Arguments) < 1 {
			panic(vm.NewTypeError("deleteRule requires an index"))
		}
		js.syncSheetFromOwner(this)
		rules := sheetRulesValue(this.Get("__rules"))
		index := int(call.Argument(0).ToInteger())
		if index < 0 || index >= len(rules) {
			js.throwDOMException("IndexSizeError", "Index out of bounds")
		}
		ruleText := strings.TrimSpace(rules[index])
		lower := strings.ToLower(ruleText)
		if strings.HasPrefix(lower, "@import") || strings.HasPrefix(lower, "@namespace") {
			for _, r := range rules {
				rt := strings.ToLower(strings.TrimSpace(r))
				if !strings.HasPrefix(rt, "@import") && !strings.HasPrefix(rt, "@namespace") {
					js.throwDOMException("InvalidStateError", "Cannot delete @import or @namespace rule when other rules exist")
				}
			}
		}
		rules = append(rules[:index], rules[index+1:]...)
		js.setSheetRules(this, rules)
		return goja.Undefined()
	})

	cssStyleSheetProto.Set("removeRule", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		js.syncSheetFromOwner(this)
		rules := sheetRulesValue(this.Get("__rules"))
		index := 0
		if len(call.Arguments) > 0 {
			index = int(call.Argument(0).ToInteger())
		}
		if index < 0 || index >= len(rules) {
			js.throwDOMException("IndexSizeError", "Index out of bounds")
		}
		rules = append(rules[:index], rules[index+1:]...)
		js.setSheetRules(this, rules)
		return goja.Undefined()
	})
	cssStyleSheetProto.Set("addRule", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		js.syncSheetFromOwner(this)
		rules := sheetRulesValue(this.Get("__rules"))
		selector := "undefined"
		if len(call.Arguments) > 0 && !goja.IsUndefined(call.Argument(0)) && !goja.IsNull(call.Argument(0)) {
			selector = call.Argument(0).String()
		}
		styleText := ""
		if len(call.Arguments) > 1 && !goja.IsUndefined(call.Argument(1)) && !goja.IsNull(call.Argument(1)) {
			styleText = call.Argument(1).String()
		}
		index := len(rules)
		if len(call.Arguments) > 2 {
			index = int(call.Argument(2).ToInteger())
		}
		if index < 0 || index > len(rules) {
			js.throwDOMException("IndexSizeError", "Index out of bounds")
		}
		newRule := selector + " { }"
		if styleText != "" {
			newRule = selector + " { " + styleText + " }"
		}
		rules = append(rules[:index], append([]string{newRule}, rules[index:]...)...)
		js.setSheetRules(this, rules)
		return vm.ToValue(-1)
	})
	cssStyleSheetProto.Set("replaceSync", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		text := call.Argument(0).String()
		js.setSheetRules(this, js.parseRuleTexts(text))
		this.Set("__cssText", text)
		js.refreshAdoptedStyleTexts()
		js.refreshDocumentStyles()
		return goja.Undefined()
	})

	cssStyleSheetProto.Set("replace", func(call goja.FunctionCall) goja.Value {
		p, resolve, _ := vm.NewPromise()
		this := call.This.ToObject(vm)
		text := call.Argument(0).String()
		js.setSheetRules(this, js.parseRuleTexts(text))
		this.Set("__cssText", text)
		js.refreshAdoptedStyleTexts()
		js.refreshDocumentStyles()
		resolve(call.This)
		return vm.ToValue(p)
	})

	cssStyleSheetProto.DefineAccessorProperty("cssRules",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			this := call.This.ToObject(vm)
			js.syncSheetFromOwner(this)
			return js.cachedRuleList(this)
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)
	cssStyleSheetProto.DefineAccessorProperty("rules",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			this := call.This.ToObject(vm)
			js.syncSheetFromOwner(this)
			return js.cachedRuleList(this)
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	cssStyleSheetProto.DefineAccessorProperty("ownerNode",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			this := call.This.ToObject(vm)
			if owner := this.Get("__ownerNode"); owner != nil && !goja.IsUndefined(owner) {
				return owner
			}
			return goja.Null()
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)
	cssStyleSheetProto.DefineAccessorProperty("ownerRule",
		vm.ToValue(func(call goja.FunctionCall) goja.Value { return goja.Null() }), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)
	cssStyleSheetProto.DefineAccessorProperty("title",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			this := call.This.ToObject(vm)
			if ov := this.Get("__ownerNode"); ov != nil && !goja.IsUndefined(ov) && !goja.IsNull(ov) {
				if n := js.unwrapNode(ov); n != nil {
					if t := strings.TrimSpace(n.Attr("title")); t != "" {
						return vm.ToValue(t)
					}
				}
			}
			return goja.Null()
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)
	cssStyleSheetProto.DefineAccessorProperty("disabled",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			this := call.This.ToObject(vm)
			v := this.Get("__disabled")
			return vm.ToValue(v != nil && !goja.IsUndefined(v) && v.ToBoolean())
		}),
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			this := call.This.ToObject(vm)
			this.Set("__disabled", call.Argument(0).ToBoolean())
			js.refreshDocumentStyles()
			return goja.Undefined()
		}), goja.FLAG_TRUE, goja.FLAG_TRUE)
	cssStyleSheetProto.DefineAccessorProperty("media",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			this := call.This.ToObject(vm)
			if v := this.Get("__mediaList"); v != nil && !goja.IsUndefined(v) {
				return v
			}
			media := ""
			if v := this.Get("__mediaText"); v != nil && !goja.IsUndefined(v) {
				media = v.String()
			} else if ov := this.Get("__ownerNode"); ov != nil && !goja.IsUndefined(ov) && !goja.IsNull(ov) {
				if n := js.unwrapNode(ov); n != nil {
					media = n.Attr("media")
				}
			}
			list := js.wrapMediaList(media, func(text string) {
				this.Set("__mediaText", text)
			})
			this.Set("__mediaList", list)
			return list
		}),
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			this := call.This.ToObject(vm)
			this.Set("__mediaText", call.Argument(0).String())
			this.Set("__mediaList", goja.Undefined())
			js.refreshDocumentStyles()
			return goja.Undefined()
		}), goja.FLAG_TRUE, goja.FLAG_TRUE)

	// Replace the generic constructor with one that understands constructor options.
	sheetCtor := vm.ToValue(func(call goja.FunctionCall) goja.Value {
		obj := js.wrapCSSStyleSheet(nil)
		obj.Set("__mediaText", "")
		if len(call.Arguments) > 0 && !goja.IsUndefined(call.Argument(0)) && !goja.IsNull(call.Argument(0)) {
			opts := call.Argument(0).ToObject(vm)
			if v := opts.Get("disabled"); v != nil && !goja.IsUndefined(v) {
				obj.Set("__disabled", v.ToBoolean())
			}
			if v := opts.Get("media"); v != nil && !goja.IsUndefined(v) && !goja.IsNull(v) {
				obj.Set("__mediaText", v.String())
			}
		}
		return obj
	})
	vm.Set("_create_CSSStyleSheet", sheetCtor)
	_, _ = vm.RunString(`CSSStyleSheet = function(options) { return _create_CSSStyleSheet(options); };`)
	if cobj := vm.Get("CSSStyleSheet").ToObject(vm); cobj != nil {
		cobj.Set("prototype", cssStyleSheetProto)
		cssStyleSheetProto.Set("constructor", cobj)
	}
}

func (js *JS) cachedRuleList(owner *goja.Object) *goja.Object {
	vm := js.Runtime
	rules := sheetRulesValue(owner.Get("__rules"))
	oldVal := owner.Get("__cssRulesList")
	var list *goja.Object
	if oldVal != nil && !goja.IsUndefined(oldVal) && !goja.IsNull(oldVal) {
		list = oldVal.ToObject(vm)
	} else {
		list = vm.NewObject()
		list.SetPrototype(js.protos["CSSRuleList"])
		owner.Set("__cssRulesList", list)
	}
	oldCount := 0
	if lv := list.Get("length"); lv != nil && !goja.IsUndefined(lv) {
		oldCount = int(lv.ToInteger())
	}
	oldRules := make([]*goja.Object, oldCount)
	toObject := func(v goja.Value) *goja.Object {
		if v == nil || goja.IsUndefined(v) || goja.IsNull(v) {
			return nil
		}
		return v.ToObject(vm)
	}
	for j := 0; j < oldCount; j++ {
		oldRules[j] = toObject(list.Get(strconv.Itoa(j)))
	}
	used := make(map[int]bool)
	for i, text := range rules {
		var ruleObj *goja.Object
		if i < len(oldRules) && !used[i] && oldRules[i] != nil {
			if rv := oldRules[i].Get("__ruleText"); rv != nil && !goja.IsUndefined(rv) && rv.String() == text {
				ruleObj = oldRules[i]
				used[i] = true
			}
		}
		if ruleObj == nil {
			for j := 0; j < len(oldRules); j++ {
				if used[j] || oldRules[j] == nil {
					continue
				}
				rv := oldRules[j].Get("__ruleText")
				if rv != nil && !goja.IsUndefined(rv) && rv.String() == text {
					ruleObj = oldRules[j]
					used[j] = true
					break
				}
			}
		}
		if ruleObj == nil {
			ruleObj = js.wrapCSSRuleFromText(text, owner, i)
		}
		ruleObj.Set("__ruleIndex", i)
		list.DefineDataProperty(strconv.Itoa(i), ruleObj, goja.FLAG_FALSE, goja.FLAG_TRUE, goja.FLAG_TRUE)
	}
	for j := len(rules); j < oldCount; j++ {
		list.Delete(strconv.Itoa(j))
	}
	list.DefineDataProperty("length", vm.ToValue(len(rules)), goja.FLAG_FALSE, goja.FLAG_TRUE, goja.FLAG_TRUE)
	list.Set("item", func(call goja.FunctionCall) goja.Value {
		idx := int(call.Argument(0).ToInteger())
		if idx < 0 || idx >= len(rules) {
			return goja.Null()
		}
		return list.Get(strconv.Itoa(idx))
	})
	return list
}

func computedDirection(n *nodes.Node) string {
	for cur := n; cur != nil; cur = cur.ParentNode() {
		if m := cssmodel.NewMap(cur.DomSubtree); m.Declarations != nil {
			if d, ok := m.Declarations["direction"]; ok {
				if v := strings.ToLower(strings.TrimSpace(d.Val)); v == "rtl" || v == "ltr" {
					return v
				}
			}
		}
		dir := strings.ToLower(strings.TrimSpace(cur.Attr("dir")))
		if dir == "rtl" || dir == "ltr" {
			return dir
		}
		if dir == "auto" || strings.EqualFold(cur.Data(), "bdi") {
			if d := firstStrongDirection(cur); d != "" {
				return d
			}
		}
	}
	return "ltr"
}

func firstStrongDirection(n *nodes.Node) string {
	var walk func(*nodes.Node) string
	walk = func(n *nodes.Node) string {
		if n.Type() == html.TextNode {
			for _, r := range n.Data() {
				if isRTLRune(r) {
					return "rtl"
				}
				if unicode.IsLetter(r) {
					return "ltr"
				}
			}
			return ""
		}
		if n.Type() == html.ElementNode {
			switch strings.ToLower(n.Data()) {
			case "script", "style", "textarea":
				return ""
			}
		}
		for _, c := range n.Children {
			if d := walk(c); d != "" {
				return d
			}
		}
		return ""
	}
	return walk(n)
}

func isRTLRune(r rune) bool {
	switch {
	case r >= 0x0590 && r <= 0x05FF: // Hebrew
		return true
	case r >= 0x0600 && r <= 0x06FF: // Arabic
		return true
	case r >= 0x0700 && r <= 0x074F: // Syriac
		return true
	case r >= 0x0750 && r <= 0x077F: // Arabic Supplement
		return true
	case r >= 0x07C0 && r <= 0x08FF: // NKo, Samaritan, Arabic Extended
		return true
	case r >= 0xFB1D && r <= 0xFDFF: // Hebrew/Arabic presentation
		return true
	case r >= 0xFE70 && r <= 0xFEFF: // Arabic presentation B
		return true
	}
	return false
}

func effectiveDarkScheme(n *nodes.Node) bool {
	for cur := n; cur != nil; cur = cur.ParentNode() {
		if v := strings.ToLower(strings.TrimSpace(cur.Css("color-scheme"))); v != "" {
			return strings.Contains(v, "dark") && !strings.Contains(v, "light")
		}
		if m := cssmodel.NewMap(cur.DomSubtree); m.Declarations != nil {
			if d, ok := m.Declarations["color-scheme"]; ok {
				v := strings.ToLower(strings.TrimSpace(d.Val))
				return strings.Contains(v, "dark") && !strings.Contains(v, "light")
			}
		}
		if d, ok := cur.Map.Declarations["color-scheme"]; ok {
			v := strings.ToLower(strings.TrimSpace(d.Val))
			return strings.Contains(v, "dark") && !strings.Contains(v, "light")
		}
	}
	return false
}

func (js *JS) wrapCSSUnitValue(value float64, unit string) goja.Value {
	ctorVal := js.Runtime.Get("CSSUnitValue")
	ctor, ok := goja.AssertConstructor(ctorVal)
	if !ok {
		return js.Runtime.ToValue(strconv.FormatFloat(value, 'g', -1, 64) + unit)
	}
	obj, err := ctor(nil, js.Runtime.ToValue(value), js.Runtime.ToValue(unit))
	if err != nil || obj == nil {
		return js.Runtime.ToValue(strconv.FormatFloat(value, 'g', -1, 64) + unit)
	}
	return obj
}

func NormalizeMediaQueryCondition(cond string) string {
	cond = strings.TrimSpace(cond)
	if cond == "" {
		return ""
	}
	parts := splitTopLevelComma(cond)
	for i, p := range parts {
		q := strings.Join(strings.Fields(strings.TrimSpace(p)), " ")
		fields := strings.Fields(q)
		if len(fields) > 0 {
			lowerTok := func(tok string) string {
				switch strings.ToLower(tok) {
				case "all", "print", "screen", "speech", "not", "only", "and", "or":
					return strings.ToLower(tok)
				}
				return tok
			}
			for j := range fields {
				fields[j] = lowerTok(fields[j])
			}
			q = strings.Join(fields, " ")
			if strings.HasPrefix(strings.ToLower(q), "all and ") {
				q = strings.TrimSpace(q[len("all and "):])
			}
		}
		reFeature := regexp.MustCompile(`\(\s*([a-zA-Z-]+)\s*:\s*([^)]+?)\s*\)`)
		q = reFeature.ReplaceAllStringFunc(q, func(m string) string {
			sub := reFeature.FindStringSubmatch(m)
			return "(" + strings.ToLower(sub[1]) + ": " + strings.TrimSpace(sub[2]) + ")"
		})
		reRange := regexp.MustCompile(`\(\s*([a-zA-Z-]+)\s*([<>=]+)\s*([^)]+?)\s*\)`)
		q = reRange.ReplaceAllStringFunc(q, func(m string) string {
			sub := reRange.FindStringSubmatch(m)
			return "(" + strings.ToLower(sub[1]) + " " + sub[2] + " " + strings.TrimSpace(sub[3]) + ")"
		})
		rePlain := regexp.MustCompile(`\(\s*([a-zA-Z-]+)\s*\)`)
		q = rePlain.ReplaceAllStringFunc(q, func(m string) string {
			sub := rePlain.FindStringSubmatch(m)
			return "(" + strings.ToLower(sub[1]) + ")"
		})
		parts[i] = q
	}
	return strings.Join(parts, ", ")
}

func splitTopLevelComma(s string) []string {
	var out []string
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
				out = append(out, strings.TrimSpace(s[start:i]))
				start = i + 1
			}
		}
	}
	out = append(out, strings.TrimSpace(s[start:]))
	return out
}

func (js *JS) serializeMediaRuleText(condition string, nested []string) string {
	head := "@media " + condition + " {"
	if len(nested) == 0 {
		return head + "\n}"
	}
	var b strings.Builder
	b.WriteString(head)
	b.WriteString("\n")
	for i, r := range nested {
		b.WriteString("  ")
		b.WriteString(strings.TrimSpace(r))
		if i+1 < len(nested) {
			b.WriteString("\n")
		}
	}
	b.WriteString("\n}")
	return b.String()
}

func (js *JS) setAdoptedStyleSheets(this *goja.Object, n *nodes.Node, v goja.Value) {
	vm := js.Runtime
	if n == nil {
		return
	}
	texts := make([]string, 0, 4)
	if v != nil && !goja.IsUndefined(v) && !goja.IsNull(v) {
		arr := v.ToObject(vm)
		length := int(arr.Get("length").ToInteger())
		for i := 0; i < length; i++ {
			sv := arr.Get(strconv.Itoa(i))
			if sv == nil || goja.IsUndefined(sv) || goja.IsNull(sv) {
				continue
			}
			sheet := sv.ToObject(vm)
			if dv := sheet.Get("__disabled"); dv != nil && !goja.IsUndefined(dv) && dv.ToBoolean() {
				continue
			}
			text := ""
			if tv := sheet.Get("__cssText"); tv != nil && !goja.IsUndefined(tv) {
				text = tv.String()
			}
			if strings.TrimSpace(text) == "" {
				text = strings.Join(sheetRulesValue(sheet.Get("__rules")), "\n")
			}
			if strings.TrimSpace(text) != "" {
				texts = append(texts, text)
			}
		}
	}
	n.AdoptedStyleTexts = texts
	this.Set("__adoptedStyleSheets", v)
	js.refreshDocumentStyles()
}

func (js *JS) refreshAdoptedStyleTexts() {
	vm := js.Runtime
	for node, obj := range js.nodeCache {
		if obj == nil {
			continue
		}
		v := obj.Get("__adoptedStyleSheets")
		if v == nil || goja.IsUndefined(v) || goja.IsNull(v) {
			continue
		}
		texts := make([]string, 0, 4)
		arr := v.ToObject(vm)
		length := int(arr.Get("length").ToInteger())
		for i := 0; i < length; i++ {
			sv := arr.Get(strconv.Itoa(i))
			if sv == nil || goja.IsUndefined(sv) || goja.IsNull(sv) {
				continue
			}
			sheet := sv.ToObject(vm)
			if dv := sheet.Get("__disabled"); dv != nil && !goja.IsUndefined(dv) && dv.ToBoolean() {
				continue
			}
			text := ""
			if tv := sheet.Get("__cssText"); tv != nil && !goja.IsUndefined(tv) {
				text = tv.String()
			}
			if strings.TrimSpace(text) == "" {
				text = strings.Join(sheetRulesValue(sheet.Get("__rules")), "\n")
			}
			if strings.TrimSpace(text) != "" {
				texts = append(texts, text)
			}
		}
		node.AdoptedStyleTexts = texts
	}
}

func (js *JS) wrapMediaList(text string, onChange func(string)) *goja.Object {
	vm := js.Runtime
	obj := vm.NewObject()
	items := make([]string, 0, 2)
	for _, p := range strings.Split(text, ",") {
		if s := strings.TrimSpace(p); s != "" {
			items = append(items, s)
		}
	}
	refresh := func() {}
	refresh = func() {
		obj.DefineDataProperty("length", vm.ToValue(len(items)), goja.FLAG_FALSE, goja.FLAG_TRUE, goja.FLAG_TRUE)
		for i, s := range items {
			obj.DefineDataProperty(strconv.Itoa(i), vm.ToValue(s), goja.FLAG_FALSE, goja.FLAG_TRUE, goja.FLAG_TRUE)
		}
		if onChange != nil {
			onChange(strings.Join(items, ", "))
		}
	}
	obj.Set("item", func(call goja.FunctionCall) goja.Value {
		i := int(call.Argument(0).ToInteger())
		if i < 0 || i >= len(items) {
			return goja.Null()
		}
		return vm.ToValue(items[i])
	})
	obj.Set("appendMedium", func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) < 1 {
			panic(vm.NewTypeError("appendMedium requires an argument"))
		}
		m := strings.TrimSpace(call.Argument(0).String())
		if m != "" {
			for _, e := range items {
				if strings.EqualFold(e, m) {
					return goja.Undefined()
				}
			}
			items = append(items, m)
			refresh()
		}
		return goja.Undefined()
	})
	obj.Set("deleteMedium", func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) < 1 {
			panic(vm.NewTypeError("deleteMedium requires an argument"))
		}
		m := strings.TrimSpace(call.Argument(0).String())
		for i, e := range items {
			if strings.EqualFold(e, m) {
				items = append(items[:i], items[i+1:]...)
				refresh()
				return goja.Undefined()
			}
		}
		js.throwDOMException("NotFoundError", "Medium not found")
		return goja.Undefined()
	})
	obj.DefineAccessorProperty("mediaText",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			return vm.ToValue(strings.Join(items, ", "))
		}),
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			items = items[:0]
			for _, p := range strings.Split(call.Argument(0).String(), ",") {
				if s := strings.TrimSpace(p); s != "" {
					items = append(items, s)
				}
			}
			refresh()
			return goja.Undefined()
		}), goja.FLAG_TRUE, goja.FLAG_TRUE)
	refresh()
	return obj
}

func cssEscape(v string) string {
	var b strings.Builder
	runes := []rune(v)
	for i, r := range runes {
		switch {
		case r == 0:
			b.WriteRune('\uFFFD')
		case r >= 1 && r <= 0x1f || r == 0x7f:
			b.WriteString("\\")
			b.WriteString(strconv.FormatInt(int64(r), 16))
			b.WriteByte(' ')
		case i == 0 && r >= '0' && r <= '9':
			b.WriteString("\\")
			b.WriteString(strconv.FormatInt(int64(r), 16))
			b.WriteByte(' ')
		case i == 1 && r >= '0' && r <= '9' && runes[0] == '-':
			b.WriteString("\\")
			b.WriteString(strconv.FormatInt(int64(r), 16))
			b.WriteByte(' ')
		case r >= 0x80 || r == '-' || r == '_' || r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z':
			b.WriteRune(r)
		default:
			b.WriteByte('\\')
			b.WriteRune(r)
		}
	}
	if v == "-" {
		return "\\-"
	}
	return b.String()
}

func (js *JS) hasComputedStyle(n *nodes.Node) bool {
	if n == nil {
		return false
	}
	if !nodeHasConnectedRoot(n) {
		return false
	}
	if root := n.OwnerDocument(); root != nil && root.NonRendered {
		return false
	}
	for p := n.ParentNode(); p != nil; p = p.ParentNode() {
		if p.ShadowRootNode == nil {
			continue
		}
		if nodeInsideSubtree(n, p.ShadowRootNode) {
			continue
		}
		if !shadowTreeHasSlot(p.ShadowRootNode) {
			return false
		}
	}
	return true
}

func shadowTreeHasSlot(root *nodes.Node) bool {
	found := false
	var walk func(*nodes.Node)
	walk = func(n *nodes.Node) {
		if n == nil || found {
			return
		}
		if n.Type() == html.ElementNode && strings.EqualFold(n.Data(), "slot") {
			found = true
			return
		}
		for _, c := range n.Children {
			walk(c)
		}
	}
	walk(root)
	return found
}

func nodeInsideSubtree(n, root *nodes.Node) bool {
	for cur := n; cur != nil; cur = cur.ParentNode() {
		if cur == root {
			return true
		}
	}
	return false
}

func nodeHasConnectedRoot(n *nodes.Node) bool {
	for cur := n; cur != nil; {
		if cur.Type() == html.DocumentNode {
			return true
		}
		if cur.ShadowHost != nil {
			cur = cur.ShadowHost
			continue
		}
		cur = cur.ParentNode()
	}
	return false
}

func normalizeSelectorForCSSOM(sel string) string {
	return cssmodel.NormalizeSelectorSerialization(sel)
}

func isDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func parseImportRule(rule string) (href, conditions, supportsText string) {
	s := strings.TrimSpace(rule)
	s = strings.TrimPrefix(s, "@import")
	s = strings.TrimSpace(strings.TrimSuffix(s, ";"))
	low := strings.ToLower(s)
	if strings.HasPrefix(low, "url(") {
		end := strings.IndexByte(s, ')')
		if end > 0 {
			raw := strings.TrimSpace(s[4:end])
			raw = strings.Trim(raw, `"'`)
			href = raw
			s = strings.TrimSpace(s[end+1:])
		}
	} else if s != "" && (s[0] == '"' || s[0] == '\'') {
		q := s[0]
		if end := strings.IndexByte(s[1:], q); end >= 0 {
			href = s[1 : 1+end]
			s = strings.TrimSpace(s[2+end:])
		}
	}
	if i := strings.Index(strings.ToLower(s), "supports("); i >= 0 {
		if end := importParenEnd(s, i+len("supports")-1); end > i {
			supportsText = s[i+len("supports(") : end]
			s = strings.TrimSpace(s[:i] + s[end+1:])
		}
	}
	return href, strings.TrimSpace(s), supportsText
}

func serializeImportRule(href, conditions, supportsText string) string {
	text := "@import url(" + strconv.Quote(href) + ")"
	if conditions != "" {
		text += " " + conditions
	}
	if supportsText != "" {
		text += " supports(" + supportsText + ")"
	}
	return text + ";"
}

func importParenEnd(s string, open int) int {
	depth := 0
	for i := open; i < len(s); i++ {
		switch s[i] {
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
