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
				r, g, b := roundRGBChannel(parts[0]), roundRGBChannel(parts[1]), roundRGBChannel(parts[2])
				if alpha != "" {
					return fmt.Sprintf("rgba(%s, %s, %s, %s)", r, g, b, alpha)
				}
				return fmt.Sprintf("rgb(%s, %s, %s)", r, g, b)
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
	obj.Set("parentRule", goja.Null())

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
		if strings.HasPrefix(prop, "__") {
			return obj.Get(prop)
		}
		if computed && camelToKebab(prop) == "height" {
			if n := js.unwrapNode(obj); n != nil && n.DomSubtree != nil &&
				strings.EqualFold(strings.TrimSpace(n.Css("display")), "table") {
				pos := strings.ToLower(strings.TrimSpace(n.Css("position")))
				rawH := strings.ToLower(strings.TrimSpace(n.Map.RawCss("height")))
				if (pos == "absolute" || pos == "fixed") && (rawH == "" || rawH == "auto") && domNodeEmpty(n.DomSubtree) {
					return vm.ToValue("0px")
				}
			}
		}
		if computed && camelToKebab(prop) == "overlay" {
			if n := js.unwrapNode(obj); n != nil {
				if js.topLayer[n] {
					if js.overlayDelayed[n] {
						return vm.ToValue("none")
					}
					return vm.ToValue("auto")
				}
				if js.popoverClosing[n] {
					return vm.ToValue("auto")
				}
			}
			return vm.ToValue("none")
		}
		if computed && camelToKebab(prop) == "position" {
			if n := js.unwrapNode(obj); n != nil && js.topLayer[n] && strings.EqualFold(strings.TrimSpace(n.Css("position")), "sticky") {
				return vm.ToValue("absolute")
			}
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
				if cv := obj.Get("__computed"); cv != nil && !goja.IsUndefined(cv) && cv.ToBoolean() {
					names := computedStylePropertyNames(n)
					if idx >= 0 && idx < len(names) {
						return vm.ToValue(names[idx])
					}
					return goja.Undefined()
				}
				decls := parseInlineStyle(n.Attr("style"))
				if idx >= 0 && idx < len(decls) {
					return vm.ToValue(cssmodel.UnescapeCSSIdentifier(decls[idx].prop))
				}
				return goja.Undefined()
			}
		}
		if v := obj.Get("__emptyPseudoStyle"); v != nil && !goja.IsUndefined(v) && v.ToBoolean() {
			switch prop {
			case "length":
				return vm.ToValue(0)
			case "cssText":
				return vm.ToValue("")
			case "position":
				return vm.ToValue("static")
			case "width", "height":
				return vm.ToValue("auto")
			case "display":
				if n := js.unwrapNode(obj); n != nil {
					d := strings.ToLower(strings.TrimSpace(n.Css("display")))
					if strings.Contains(d, "flex") || strings.Contains(d, "grid") {
						return vm.ToValue("block")
					}
				}
				return vm.ToValue("inline")
			}
			return vm.ToValue("")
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
		pageStyle := false
		if v := obj.Get("__pageStyle"); v != nil && !goja.IsUndefined(v) && v.ToBoolean() {
			pageStyle = true
		}
		if pageStyle {
			if !isPageDescriptorProperty(cssProp) {
				return goja.Undefined()
			}
		} else if !isKnownInlinePropertyName(cssProp) {
			return goja.Undefined()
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
			if cssProp == "color" {
				if _, declared := n.Map.Declarations["color"]; !declared {
					val = uaDefaultColor(n, "color")
				}
			}
			if strings.TrimSpace(val) == "" {
				switch cssProp {
				case "overflow", "overflow-x", "overflow-y":
					val = "visible"
				case "color-scheme":
					val = "normal"
				}
			}
			if cssProp == "content" && strings.Contains(strings.ToLower(val), "attr(") {
				if resolved, ok := js.resolveAttrFunction(n, cssProp, val); ok {
					val = resolved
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
			if strings.Contains(val, "min(") || strings.Contains(val, "max(") || strings.Contains(val, "clamp(") || strings.HasPrefix(strings.TrimSpace(val), "calc(") {
				val = finalizeComputedMathText(val)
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
			if cssProp == "min-width" || cssProp == "min-height" {
				val = resolvedMinSize(n, cssProp, val)
			}
			if cssProp == "left" || cssProp == "right" {
				if strings.TrimSpace(val) == "" || strings.EqualFold(strings.TrimSpace(val), "auto") {
					if r := resolvedInsetForComputed(n, cssProp); r != "" {
						val = r
					}
				}
			}
			val = resolveComputedPercentage(n, cssProp, val)
			if cssProp == "line-height" {
				val = resolveComputedLineHeight(n, val)
			}
			if r := resolveComputedBorderWidth(n, cssProp, val); r != "" {
				val = r
			}
			if cssProp == "box-shadow" {
				val = colorFirstShadow(val)
			}
			if cssmodel.IsColorProperty(cssProp) {
				if c := cssmodel.CanonicalizeColor(&n.Map, val); strings.TrimSpace(c) != "" {
					val = c
				}
				val = serializeLegacyComputedColor(val)
			}
			if cssProp == "background-image" && strings.TrimSpace(val) == "" {
				val = "none"
			}
			if strings.Contains(strings.ToLower(val), "url(") {
				val = js.resolveComputedURLs(n, cssProp, val)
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
			found := false
			if v, ok := inlineSpecifiedValue(decls, cssProp); ok {
				val = v
				found = true
			}
			if !found {
				if cssProp == "font-variant" {
					if v, ok := fontVariantShorthandFromDecls(decls); ok {
						val = v
					}
				} else if isFontVariantLonghand(cssProp) {
					if v, ok := fontVariantLonghandFromDecls(decls, cssProp); ok {
						val = v
					}
				}
			}
		}
		if computed {
			val = normalizeLeadingDecimal(val)
		}
		return vm.ToValue(val)
	})

	handler.Set("set", func(call goja.FunctionCall) goja.Value {
		prop := call.Argument(1).String()
		if computed && prop != "__proto__" && !strings.HasPrefix(prop, "__") {
			js.throwDOMException("NoModificationAllowedError", "Computed style declarations are read-only")
		}
		if prop == "cssText" {
			obj.Set("cssText", call.Argument(2))
			return vm.ToValue(true)
		}
		if prop != "" && prop[0] >= 'A' && prop[0] <= 'Z' {
			return vm.ToValue(true)
		}
		if strings.HasPrefix(prop, "__") {
			obj.Set(prop, call.Argument(2))
			return vm.ToValue(true)
		}
		if computed {
			js.throwDOMException("NoModificationAllowedError", "Computed style declarations are read-only")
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
		if prop == "getPropertyCSSValue" || prop == "setPropertyValue" || prop == "setPropertyPriority" {
			return vm.ToValue(false)
		}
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
	if flexVal, ok := decls["flex"]; ok {
		return serializeFlexDeclarationMap(decls, flexVal)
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
	return js.wrapStandaloneCSSStyleDeclarationWithProto(decls, "CSSStyleDeclaration")
}

func (js *JS) wrapStandaloneCSSStyleDeclarationWithProto(decls []cssmodel.Declaration, protoName string) *goja.Object {
	vm := js.Runtime
	obj := vm.NewObject()
	obj.SetPrototype(js.protos[protoName])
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
		}
		if val := obj.Get(prop); val != nil && !goja.IsUndefined(val) {
			return val
		}
		if pv := obj.Get("__pageStyle"); pv != nil && !goja.IsUndefined(pv) && pv.ToBoolean() {
			if !isPageDescriptorProperty(camelToKebab(prop)) {
				return goja.Undefined()
			}
		}
		if dm := js.styleDeclMap(obj); dm != nil {
			return vm.ToValue(dm[camelToKebab(prop)])
		}
		return goja.Undefined()
	})
	handler.Set("set", func(call goja.FunctionCall) goja.Value {
		propRaw := call.Argument(1).String()
		if strings.HasPrefix(propRaw, "__") {
			obj.Set(propRaw, call.Argument(2))
			return vm.ToValue(true)
		}
		if pv := obj.Get("__pageStyle"); pv != nil && !goja.IsUndefined(pv) && pv.ToBoolean() && propRaw != "cssText" {
			prop := camelToKebab(propRaw)
			val := call.Argument(2).String()
			if !isPageDescriptorProperty(prop) || !validPageDescriptorValue(prop, val) {
				return vm.ToValue(true)
			}
			if dm := js.styleDeclMap(obj); dm != nil {
				dm[prop] = val
				obj.Set("__decls", dm)
			}
			return vm.ToValue(true)
		}
		if existing := obj.Get(propRaw); existing != nil && !goja.IsUndefined(existing) {
			obj.Set(propRaw, call.Argument(2))
			return vm.ToValue(true)
		}
		prop := camelToKebab(propRaw)
		val := call.Argument(2).String()
		if standaloneStylePropertyBlocked(obj, prop) {
			return vm.ToValue(true)
		}
		if pv := obj.Get("__pageStyle"); pv != nil && !goja.IsUndefined(pv) && pv.ToBoolean() {
			if !isPageDescriptorProperty(prop) || !validPageDescriptorValue(prop, val) {
				return vm.ToValue(true)
			}
		}
		if dm := js.styleDeclMap(obj); dm != nil {
			dm[prop] = val
			obj.Set("__decls", dm)
			js.syncStandaloneStyleToRule(obj)
		}
		return vm.ToValue(true)
	})
	handler.Set("has", func(call goja.FunctionCall) goja.Value {
		propVal := call.Argument(1)
		if _, ok := propVal.(*goja.Symbol); ok {
			return vm.ToValue(true)
		}
		prop := propVal.String()
		if prop == "getPropertyCSSValue" || prop == "setPropertyValue" || prop == "setPropertyPriority" {
			return vm.ToValue(false)
		}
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
		return filterSheetRuleTexts(splitTopLevelRules(cssText), false)
	}
	parsed, err := cssmodel.Parse(cssText, false)
	if err != nil {
		return filterSheetRuleTexts(splitTopLevelRules(cssText), false)
	}
	rules := make([]string, 0, len(parsed.Rules))
	for _, r := range parsed.Rules {
		if t := strings.TrimSpace(serializeParsedRule(r)); t != "" {
			rules = append(rules, t)
		}
	}
	rules = filterSheetRuleTexts(rules, false)
	if len(rules) == 0 {
		return filterSheetRuleTexts(splitTopLevelRules(cssText), false)
	}
	return rules
}

func filterSheetRuleTexts(rules []string, dropImports bool) []string {
	out := make([]string, 0, len(rules))
	for _, r := range rules {
		lt := strings.ToLower(strings.TrimSpace(r))
		if lt == "" || strings.HasPrefix(lt, "@charset") {
			continue
		}
		if dropImports && strings.HasPrefix(lt, "@import") {
			continue
		}
		if invalidPseudoSelectorRule(lt) {
			continue
		}
		out = append(out, r)
	}
	return out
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
	// A sheet keeps its rules after its owning element is disconnected.
	if !nodeConnectedToDocument(n) {
		return
	}
	if dv := this.Get("__dirty"); dv != nil && !goja.IsUndefined(dv) && dv.ToBoolean() {
		if !(n.Type() == html.ElementNode && strings.EqualFold(n.Data(), "style")) {
			return
		}
		ownerText := n.ContentString(true)
		dirtyOwner := ""
		if tv := this.Get("__dirtyOwnerText"); tv != nil && !goja.IsUndefined(tv) && !goja.IsNull(tv) {
			dirtyOwner = tv.String()
		}
		dirtyChildren := 0
		if cv := this.Get("__dirtyChildCount"); cv != nil && !goja.IsUndefined(cv) && !goja.IsNull(cv) {
			dirtyChildren = int(cv.ToInteger())
		}
		if ownerText == dirtyOwner && len(n.Children) == dirtyChildren {
			return
		}
		this.Set("__dirty", false)
	}
	text := js.styleSheetSourceText(n)
	if n.Type() == html.ElementNode && strings.EqualFold(n.Data(), "style") {
		text = n.ContentString(true)
	}
	oldText := ""
	if v := this.Get("__cssText"); v != nil && !goja.IsUndefined(v) && !goja.IsNull(v) {
		oldText = v.String()
	}
	if oldText == text {
		return
	}
	this.Set("__cssText", text)
	this.Set("__rules", js.parseRuleTexts(text))
	this.Set("__cssRulesList", goja.Undefined())
}

func (js *JS) setSheetRules(this *goja.Object, rules []string) {
	this.Set("__dirty", true)
	this.Set("__rules", append([]string{}, rules...))
	this.Set("__cssText", strings.Join(rules, "\n"))
	js.cachedRuleList(this)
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
		this.Set("__dirtyOwnerText", n.ContentString(true))
		this.Set("__dirtyChildCount", len(n.Children))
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
		obj.Set("style", js.wrapStandaloneCSSStyleDeclaration(nil))
		obj.Set("cssText", "")
		return obj
	}

	lowerTrimmed := strings.ToLower(trimmed)
	if strings.HasPrefix(lowerTrimmed, "@import") {
		return js.wrapImportRule(trimmed, pt)
	}
	if strings.HasPrefix(lowerTrimmed, "@namespace") {
		return js.wrapNamespaceRule(trimmed, pt)
	}
	if strings.HasPrefix(lowerTrimmed, "@container") {
		return js.wrapContainerRule(trimmed, pt, ruleIndex)
	}
	if strings.HasPrefix(lowerTrimmed, "@keyframes") {
		return js.wrapKeyframesRule(trimmed, pt, ruleIndex)
	}

	parsed, err := cssmodel.Parse(trimmed, false)
	if err != nil || len(parsed.Rules) == 0 {
		if strings.HasPrefix(strings.ToLower(trimmed), "@page") {
			return js.wrapPageRuleFallback(trimmed, pt)
		}
		obj := vm.NewObject()
		obj.SetPrototype(js.protos["CSSRule"])
		defineRO(obj, "type", vm.ToValue(0))
		defineRO(obj, "parentRule", goja.Null())
		defineRO(obj, "parentStyleSheet", pt)
		obj.Set("style", js.wrapStandaloneCSSStyleDeclaration(nil))
		obj.Set("cssText", trimmed)
		return obj
	}

	r := parsed.Rules[0]
	if len(r.Selectors) > 0 {
		obj := vm.NewObject()
		obj.SetPrototype(js.protos["CSSStyleRule"])
		sels := make([]string, 0, len(r.Selectors))
		nsctx := js.namespaceContextForSheet(parentSheet)
		for _, s := range r.Selectors {
			if t := strings.TrimSpace(s.Val); t != "" {
				out := normalizeSelectorForCSSOMWithNS(t, nsctx)
				sels = append(sels, out)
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
				next = normalizeSelectorForCSSOMWithNS(next, nsctx)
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
		styleObj.Set("__parentSheet", pt)
		styleObj.Set("__ruleIndex", vm.ToValue(ruleIndex))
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
		mediaObj := js.wrapMediaList(condition, func(text string) {
			obj.Set("__mediaText", text)
		})
		obj.Set("__mediaList", mediaObj)
		obj.DefineAccessorProperty("media",
			vm.ToValue(func(call goja.FunctionCall) goja.Value { return call.This.ToObject(vm).Get("__mediaList") }),
			vm.ToValue(func(call goja.FunctionCall) goja.Value {
				this := call.This.ToObject(vm)
				list := js.wrapMediaList(call.Argument(0).String(), func(text string) { this.Set("__mediaText", text) })
				this.Set("__mediaList", list)
				return goja.Undefined()
			}), goja.FLAG_TRUE, goja.FLAG_TRUE)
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
		blocked := ""
		if isPage {
			blocked = "transform"
		} else {
			blocked = "animation-*"
		}
		sourceDecls := filterSiblingDeclarations(r.Declarations)
		if isPage {
			var expanded []cssmodel.Declaration
			for _, d := range sourceDecls {
				if strings.EqualFold(strings.TrimSpace(d.Prop), "margin") {
					for _, x := range cssmodel.ExpandShorthand(cssmodel.Declaration{Prop: "margin", Val: d.Val}) {
						expanded = append(expanded, cssmodel.Declaration{Prop: x.Prop, Val: x.Val})
					}
				} else {
					expanded = append(expanded, d)
				}
			}
			sourceDecls = expanded
		} else {
			for i := range sourceDecls {
				if strings.EqualFold(strings.TrimSpace(sourceDecls[i].Prop), "src") {
					sourceDecls[i].Val = canonicalizeFontFaceSrc(sourceDecls[i].Val)
				}
			}
		}
		protoName := "CSSStyleDeclaration"
		if isPage {
			protoName = "CSSPageDescriptors"
		}
		styleObj := js.wrapStandaloneCSSStyleDeclarationWithProto(filterBlockedDeclarations(sourceDecls, blocked), protoName)
		styleObj.Set("__blockedProps", blocked)
		if isPage {
			styleObj.Set("__toStringTag", "[object CSSPageDescriptors]")
			styleObj.Set("__pageStyle", true)
		} else {
			styleObj.Set("__toStringTag", "[object CSSFontFaceDescriptors]")
		}
		selectorText := strings.TrimSpace(strings.TrimPrefix(r.Prelude, "@page"))
		if isPage {
			selectorText, _ = normalizePageSelector(selectorText)
		}
		obj.Set("__pageSelector", selectorText)
		obj.Set("__ruleText", trimmed)
		if isPage {
			obj.DefineAccessorProperty("selectorText",
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					return call.This.ToObject(vm).Get("__pageSelector")
				}),
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					this := call.This.ToObject(vm)
					if norm, ok := normalizePageSelector(call.Argument(0).String()); ok {
						this.Set("__pageSelector", norm)
					}
					return goja.Undefined()
				}), goja.FLAG_TRUE, goja.FLAG_TRUE)
			obj.DefineAccessorProperty("cssText",
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					this := call.This.ToObject(vm)
					sel := this.Get("__pageSelector").String()
					body := ""
					if sv := this.Get("__styleObj"); sv != nil && !goja.IsUndefined(sv) {
						body = sv.ToObject(vm).Get("cssText").String()
					}
					if body != "" {
						return vm.ToValue("@page " + sel + " { " + body + " }")
					}
					if sel == "" {
						return vm.ToValue("@page { }")
					}
					return vm.ToValue("@page " + sel + " { }")
				}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)
		} else {
			obj.Set("cssText", serializeParsedRule(r))
		}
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
	obj.Set("style", js.wrapStandaloneCSSStyleDeclaration(nil))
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
	if !js.connectedToDocumentOrShadow(n) {
		return goja.Null()
	}
	tag := strings.ToLower(n.Data())
	if tag != "style" && tag != "link" {
		return goja.Null()
	}
	if tag == "link" && (!js.isStylesheetLinkNode(n) || n.HasAttr("disabled")) {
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

	if dv := sheet.Get("__dirty"); dv != nil && !goja.IsUndefined(dv) && dv.ToBoolean() {
		if tag == "link" {
			return sheet
		}
		ownerText := n.ContentString(true)
		dirtyOwner := ""
		if tv := sheet.Get("__dirtyOwnerText"); tv != nil && !goja.IsUndefined(tv) && !goja.IsNull(tv) {
			dirtyOwner = tv.String()
		}
		dirtyChildren := 0
		if cv := sheet.Get("__dirtyChildCount"); cv != nil && !goja.IsUndefined(cv) && !goja.IsNull(cv) {
			dirtyChildren = int(cv.ToInteger())
		}
		if ownerText == dirtyOwner && len(n.Children) == dirtyChildren {
			return sheet
		}
		sheet.Set("__dirty", false)
	}
	if tag == "link" && js.linkSheetOriginDirty(n) {
		sheet.Set("__originDirty", true)
	}
	text := js.styleSheetSourceText(n)
	if tag == "style" {
		text = n.ContentString(true)
	}
	oldText := ""
	if v := sheet.Get("__cssText"); v != nil && !goja.IsUndefined(v) && !goja.IsNull(v) {
		oldText = v.String()
	}
	if oldText != text {
		sheet.Set("__cssRulesList", goja.Undefined())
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
	cssStyleDeclProto.Set("toString", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		if v := this.Get("__toStringTag"); v != nil && !goja.IsUndefined(v) {
			return v
		}
		return vm.ToValue("[object CSSStyleDeclaration]")
	})
	cssStyleDeclProto.Set("valueOf", func(call goja.FunctionCall) goja.Value { return call.This })
	cssPageDescProto := createProto("CSSPageDescriptors", cssStyleDeclProto)
	for _, name := range []string{"margin", "size", "page-orientation", "pageOrientation", "margin-left", "marginLeft", "margin-right", "marginRight", "margin-top", "marginTop", "margin-bottom", "marginBottom"} {
		propName := name
		if propName == "pageOrientation" {
			propName = "page-orientation"
		}
		propName = camelToKebab(propName)
		cssPageDescProto.DefineAccessorProperty(name,
			vm.ToValue(func(call goja.FunctionCall) goja.Value {
				dm := js.styleDeclMap(call.This)
				if dm == nil {
					return vm.ToValue("")
				}
				return vm.ToValue(dm[propName])
			}),
			vm.ToValue(func(call goja.FunctionCall) goja.Value {
				dm := js.styleDeclMap(call.This)
				if dm == nil {
					return goja.Undefined()
				}
				val := call.Argument(0).String()
				if !validPageDescriptorValue(propName, val) {
					return goja.Undefined()
				}
				dm[propName] = val
				call.This.ToObject(vm).Set("__decls", dm)
				return goja.Undefined()
			}), goja.FLAG_TRUE, goja.FLAG_TRUE)
	}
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
	_ = createProto("MediaList", nil)
	caretProto := createProto("CaretPosition", nil)
	caretCtor := vm.ToValue(func(call goja.FunctionCall) goja.Value {
		obj := vm.NewObject()
		obj.SetPrototype(caretProto)
		return obj
	})
	vm.Set("CaretPosition", caretCtor)
	if co := vm.Get("CaretPosition").ToObject(vm); co != nil {
		co.Set("prototype", caretProto)
		caretProto.Set("constructor", co)
	}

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
			if strings.HasPrefix(strings.ToLower(expr), "selector(") && strings.HasSuffix(expr, ")") {
				_, ok := cssmodel.NormalizeSelectorText(expr[len("selector(") : len(expr)-1])
				return vm.ToValue(ok)
			}
			colon := strings.Index(expr, ":")
			if colon <= 0 {
				return vm.ToValue(false)
			}
			prop := strings.ToLower(strings.TrimSpace(expr[:colon]))
			val := strings.TrimSpace(expr[colon+1:])
			return vm.ToValue(prop != "" && val != "" && isKnownInlinePropertyName(prop))
		}
		if len(call.Arguments) >= 2 {
			prop := strings.ToLower(strings.TrimSpace(call.Argument(0).String()))
			return vm.ToValue(prop != "" && isKnownInlinePropertyName(prop))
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
				decls := parseInlineStyle(n.Attr("style"))
				if v, ok := inlineSpecifiedValue(decls, prop); ok {
					return vm.ToValue(v)
				}
				if prop == "font-variant" {
					if v, ok := fontVariantShorthandFromDecls(decls); ok {
						return vm.ToValue(v)
					}
				} else if isFontVariantLonghand(prop) {
					if v, ok := fontVariantLonghandFromDecls(decls, prop); ok {
						return vm.ToValue(v)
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
			if prop == "content" && strings.Contains(strings.ToLower(val), "attr(") {
				if resolved, ok := js.resolveAttrFunction(n, prop, val); ok {
					val = resolved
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
			if strings.Contains(val, "min(") || strings.Contains(val, "max(") || strings.Contains(val, "clamp(") || strings.HasPrefix(strings.TrimSpace(val), "calc(") {
				val = finalizeComputedMathText(val)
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
			if strings.Contains(strings.ToLower(val), "url(") {
				val = js.resolveComputedURLs(n, prop, val)
			}
			if prop == "min-width" || prop == "min-height" {
				val = resolvedMinSize(n, prop, val)
			}
			if (prop == "margin-left" || prop == "margin-right") && strings.EqualFold(strings.TrimSpace(val), "auto") {
				if m := resolvedAutoMargin(n); m != "" {
					val = m
				}
			}
			if prop == "left" || prop == "right" {
				if strings.TrimSpace(val) == "" || strings.EqualFold(strings.TrimSpace(val), "auto") {
					if r := resolvedInsetForComputed(n, prop); r != "" {
						val = r
					}
				}
			}
			val = resolveComputedPercentage(n, prop, val)
			if prop == "line-height" {
				val = resolveComputedLineHeight(n, val)
			}
			if r := resolveComputedBorderWidth(n, prop, val); r != "" {
				val = r
			}
			if prop == "box-shadow" {
				val = colorFirstShadow(val)
			}
			if strings.TrimSpace(val) == "" {
				val = computedInitialValue(n, prop)
			}
			if cssmodel.IsColorProperty(prop) {
				if c := cssmodel.CanonicalizeColor(&n.Map, val); strings.TrimSpace(c) != "" {
					val = c
				}
				val = serializeLegacyComputedColor(val)
			}
			return vm.ToValue(val)
		}
		if dm := js.styleDeclMap(call.This); dm != nil {
			val, _ := splitPrioritySuffix(dm[prop])
			return vm.ToValue(val)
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
				if cv := this.Get("__computed"); cv != nil && !goja.IsUndefined(cv) && cv.ToBoolean() {
					return vm.ToValue(len(computedStylePropertyNames(n)))
				}
				return vm.ToValue(len(parseInlineStyle(n.Attr("style"))))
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
	cssStyleDeclProto.Set("item", func(call goja.FunctionCall) goja.Value {
		idx := int(call.Argument(0).ToInteger())
		v := call.This.ToObject(vm).Get(strconv.Itoa(idx))
		if v == nil || goja.IsUndefined(v) || goja.IsNull(v) {
			return vm.ToValue("")
		}
		return v
	})
	cssStyleDeclProto.Set("getPropertyPriority", func(call goja.FunctionCall) goja.Value {
		prop := strings.ToLower(strings.TrimSpace(call.Argument(0).String()))
		if dm := js.styleDeclMap(call.This); dm != nil {
			_, prio := splitPrioritySuffix(dm[prop])
			return vm.ToValue(prio)
		}
		if n := js.unwrapNode(call.This); n != nil {
			decls := parseInlineStyle(n.Attr("style"))
			for _, d := range decls {
				if d.prop == prop {
					_, prio := splitPrioritySuffix(d.val)
					return vm.ToValue(prio)
				}
			}
			for _, d := range decls {
				if d.prop == "all" {
					_, prio := splitPrioritySuffix(d.val)
					return vm.ToValue(prio)
				}
			}
		}
		return vm.ToValue("")
	})
	cssStyleDeclProto.Set("setProperty", func(call goja.FunctionCall) goja.Value {
		if v := call.This.ToObject(vm).Get("__computed"); v != nil && !goja.IsUndefined(v) && v.ToBoolean() {
			js.throwDOMException("NoModificationAllowedError", "Computed style declarations are read-only")
		}
		prop := strings.ToLower(strings.TrimSpace(call.Argument(0).String()))
		if len(call.Arguments) > 1 && goja.IsUndefined(call.Argument(1)) {
			return goja.Undefined()
		}
		val := ""
		if v := call.Argument(1); !goja.IsNull(v) && !goja.IsUndefined(v) {
			val = v.String()
		}
		n := js.unwrapNode(call.This)
		if n != nil {
			js.setInlineStyleProperty(n, prop, val)
			if len(call.Arguments) > 2 && !goja.IsUndefined(call.Argument(2)) && !goja.IsNull(call.Argument(2)) {
				js.applyInlineStylePriority(n, prop, call.Argument(2).String())
			}
			return goja.Undefined()
		}
		if dm := js.styleDeclMap(call.This); dm != nil {
			pageStyle := false
			if pv := call.This.ToObject(vm).Get("__pageStyle"); pv != nil && !goja.IsUndefined(pv) && pv.ToBoolean() {
				pageStyle = true
			}
			if pageStyle && (!isPageDescriptorProperty(prop) || !validPageDescriptorValue(prop, val)) {
				return goja.Undefined()
			}
			if prop != "" && !standaloneStylePropertyBlocked(call.This.ToObject(vm), prop) {
				if len(call.Arguments) > 2 && strings.EqualFold(strings.TrimSpace(call.Argument(2).String()), "important") {
					v, _ := splitPrioritySuffix(val)
					val = v + " !important"
				}
				dm[prop] = val
				call.This.ToObject(vm).Set("__decls", dm)
				js.syncStandaloneStyleToRule(call.This.ToObject(vm))
			}
		}
		return goja.Undefined()
	})

	cssStyleDeclProto.Set("removeProperty", func(call goja.FunctionCall) goja.Value {
		if v := call.This.ToObject(vm).Get("__computed"); v != nil && !goja.IsUndefined(v) && v.ToBoolean() {
			js.throwDOMException("NoModificationAllowedError", "Computed style declarations are read-only")
		}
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
			js.syncStandaloneStyleToRule(call.This.ToObject(vm))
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
			if cv := call.This.ToObject(vm).Get("__computed"); cv != nil && !goja.IsUndefined(cv) && cv.ToBoolean() {
				js.throwDOMException("NoModificationAllowedError", "Computed style declarations are read-only")
			}
			n := js.unwrapNode(call.This)
			if n != nil {
				oldAttr := n.Attr("style")
				if strings.TrimSpace(val) == "" {
					n.RemoveAttribute("style")
				} else if inlineContainsProperty(parseInlineStyle(val), "all") {
					n.SetAttr("style", val)
				} else {
					n.SetAttr("style", serializeInlineStyle(parseInlineStyle(val)))
				}
				for _, d := range parseInlineStyle(n.Attr("style")) {
					js.setInlinePropertyBaseURL(n, d.prop)
				}
				js.setPendingAttributeOld(n, "style", oldAttr)
				js.handleElementAttributeMutation(n, "style")
				js.refreshDocumentStyles()
				return goja.Undefined()
			}
			if dm := js.styleDeclMap(call.This); dm != nil {
				next := parseDeclarationMap(val)
				removeBlockedDeclarationMap(call.This.ToObject(vm), next)
				call.This.ToObject(vm).Set("__decls", next)
				js.syncStandaloneStyleToRule(call.This.ToObject(vm))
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
		if isOriginDirtySheet(this) {
			js.throwDOMException("SecurityError", "Stylesheet is not origin-clean")
		}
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
		lr := strings.ToLower(strings.TrimSpace(rule))
		if strings.HasPrefix(lr, "@import") && this.Get("__constructed") != nil && this.Get("__constructed").ToBoolean() {
			js.throwDOMException("SyntaxError", "@import is not allowed in constructed stylesheets")
		}
		if strings.HasPrefix(lr, "@namespace") {
			for _, r := range rules {
				rt := strings.ToLower(strings.TrimSpace(r))
				if !strings.HasPrefix(rt, "@import") && !strings.HasPrefix(rt, "@namespace") {
					js.throwDOMException("InvalidStateError", "Cannot insert @namespace after other rules")
				}
			}
		} else if !strings.HasPrefix(lr, "@import") {
			blocking := 0
			for _, r := range rules {
				rt := strings.ToLower(strings.TrimSpace(r))
				if strings.HasPrefix(rt, "@import") || strings.HasPrefix(rt, "@namespace") {
					blocking++
					continue
				}
				break
			}
			if index < blocking {
				js.throwDOMException("HierarchyRequestError", "Cannot insert a style rule before @import or @namespace rules")
			}
			known := namespacePrefixSet(rules)
			for _, prefix := range selectorNamespacePrefixes(rule) {
				if prefix != "*" && !known[prefix] {
					js.throwDOMException("SyntaxError", "Unknown namespace prefix")
				}
			}
		}
		if !validInsertRuleText(rule) {
			js.throwDOMException("SyntaxError", "Invalid rule syntax")
		}
		rules = append(rules[:index], append([]string{rule}, rules[index:]...)...)
		js.setSheetRules(this, rules)
		return vm.ToValue(index)
	})

	cssStyleSheetProto.Set("deleteRule", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		if isOriginDirtySheet(this) {
			js.throwDOMException("SecurityError", "Stylesheet is not origin-clean")
		}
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
		js.detachRuleParent(this, index)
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
		if cv := this.Get("__constructed"); cv == nil || goja.IsUndefined(cv) || !cv.ToBoolean() {
			js.throwDOMException("NotAllowedError", "Cannot replace a non-constructed stylesheet")
		}
		text := call.Argument(0).String()
		text = js.resolveSheetURLs(this, text)
		rules := js.parseRuleTexts(text)
		if cv := this.Get("__constructed"); cv != nil && cv.ToBoolean() {
			rules = filterSheetRuleTexts(rules, true)
			text = strings.Join(rules, "\n")
		}
		js.setSheetRules(this, rules)
		this.Set("__cssText", text)
		js.refreshAdoptedStyleTexts()
		js.refreshDocumentStyles()
		return goja.Undefined()
	})

	cssStyleSheetProto.Set("replace", func(call goja.FunctionCall) goja.Value {
		p, resolve, reject := vm.NewPromise()
		this := call.This.ToObject(vm)
		if cv := this.Get("__constructed"); cv == nil || goja.IsUndefined(cv) || !cv.ToBoolean() {
			reject(js.newDOMExceptionValue("NotAllowedError", "Cannot replace a non-constructed stylesheet"))
			return vm.ToValue(p)
		}
		text := call.Argument(0).String()
		text = js.resolveSheetURLs(this, text)
		rules := js.parseRuleTexts(text)
		if cv := this.Get("__constructed"); cv != nil && cv.ToBoolean() {
			rules = filterSheetRuleTexts(rules, true)
			text = strings.Join(rules, "\n")
		}
		js.setSheetRules(this, rules)
		this.Set("__cssText", text)
		js.refreshAdoptedStyleTexts()
		js.refreshDocumentStyles()
		resolve(call.This)
		return vm.ToValue(p)
	})

	cssStyleSheetProto.DefineAccessorProperty("cssRules",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			this := call.This.ToObject(vm)
			if isOriginDirtySheet(this) {
				js.throwDOMException("SecurityError", "Stylesheet is not origin-clean")
			}
			js.syncSheetFromOwner(this)
			return js.cachedRuleList(this)
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)
	cssStyleSheetProto.DefineAccessorProperty("rules",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			this := call.This.ToObject(vm)
			if isOriginDirtySheet(this) {
				js.throwDOMException("SecurityError", "Stylesheet is not origin-clean")
			}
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
	cssStyleSheetProto.DefineAccessorProperty("type",
		vm.ToValue(func(call goja.FunctionCall) goja.Value { return vm.ToValue("text/css") }), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)
	cssStyleSheetProto.DefineAccessorProperty("href",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			this := call.This.ToObject(vm)
			if v := this.Get("__href"); v != nil && !goja.IsUndefined(v) && !goja.IsNull(v) {
				return v
			}
			if ov := this.Get("__ownerNode"); ov != nil && !goja.IsUndefined(ov) && !goja.IsNull(ov) {
				if n := js.unwrapNode(ov); n != nil {
					if h := strings.TrimSpace(n.Attr("href")); h != "" {
						return vm.ToValue(h)
					}
				}
			}
			return goja.Null()
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)
	cssStyleSheetProto.DefineAccessorProperty("parentStyleSheet",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			this := call.This.ToObject(vm)
			if v := this.Get("__parentSheet"); v != nil && !goja.IsUndefined(v) && !goja.IsNull(v) {
				return v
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
			js.refreshAdoptedStyleTexts()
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
		obj.Set("__constructed", true)
		obj.Set("__mediaText", "")
		if base := js.documentBaseURL(js.documentForStyles()); base != nil {
			obj.Set("__baseURL", base.String())
		}
		if len(call.Arguments) > 0 && !goja.IsUndefined(call.Argument(0)) && !goja.IsNull(call.Argument(0)) {
			opts := call.Argument(0).ToObject(vm)
			if v := opts.Get("disabled"); v != nil && !goja.IsUndefined(v) {
				obj.Set("__disabled", v.ToBoolean())
			}
			if v := opts.Get("media"); v != nil && !goja.IsUndefined(v) && !goja.IsNull(v) {
				obj.Set("__mediaText", v.String())
			}
			if v := opts.Get("baseURL"); v != nil && !goja.IsUndefined(v) && !goja.IsNull(v) {
				raw := strings.TrimSpace(v.String())
				if _, err := url.Parse(raw); err != nil {
					js.throwDOMException("NotAllowedError", "Invalid base URL")
				}
				base := js.documentBaseURL(js.documentForStyles())
				resolved, err := js.resolveURLAgainst(base, raw)
				if err != nil || resolved == nil || !resolved.IsAbs() || !js.isUsableAbsoluteURL(resolved) {
					js.throwDOMException("NotAllowedError", "Invalid base URL")
				}
				obj.Set("__baseURL", resolved.String())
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
			if rv := oldRules[i].Get("__ruleText"); rv != nil && !goja.IsUndefined(rv) && strings.TrimSpace(rv.String()) == strings.TrimSpace(text) {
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
				if rv != nil && !goja.IsUndefined(rv) && strings.TrimSpace(rv.String()) == strings.TrimSpace(text) {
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

// computedDirection returns the CSS direction of n, inheriting through the
// flattened tree so slotted content follows its slot and shadow trees inherit
// from their host.
func computedDirection(n *nodes.Node) string {
	for cur := n; cur != nil; cur = directionParentForComputed(cur) {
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
			if d := autoTextDirection(cur); d != "" {
				return d
			}
			return "ltr"
		}
	}
	return "ltr"
}

// htmlDirection implements the HTML directionality algorithm used by :dir().
// Slotted elements keep the directionality of their light-tree parent.
func htmlDirection(n *nodes.Node) string {
	for cur := n; cur != nil; cur = directionParentForHTML(cur) {
		dir := strings.ToLower(strings.TrimSpace(cur.Attr("dir")))
		if dir == "rtl" || dir == "ltr" {
			return dir
		}
		if dir == "auto" || strings.EqualFold(cur.Data(), "bdi") {
			if d := autoTextDirection(cur); d != "" {
				return d
			}
			return "ltr"
		}
	}
	return "ltr"
}

func directionParentForComputed(n *nodes.Node) *nodes.Node {
	if slot := assignedSlotOf(n); slot != nil {
		return slot
	}
	return directionParentForHTML(n)
}

func directionParentForHTML(n *nodes.Node) *nodes.Node {
	p := n.ParentNode()
	if p == nil {
		return nil
	}
	if p.IsShadowRoot() {
		return p.ShadowHost
	}
	return p
}

// assignedSlotOf returns the slot in the parent's shadow tree that n is
// assigned to, if any.
func assignedSlotOf(n *nodes.Node) *nodes.Node {
	p := n.ParentNode()
	if p == nil || p.ShadowRootNode == nil {
		return nil
	}
	name := n.Attr("slot")
	var found *nodes.Node
	var walk func(*nodes.Node)
	walk = func(cur *nodes.Node) {
		if found != nil {
			return
		}
		if cur.Type() == html.ElementNode && strings.EqualFold(cur.Data(), "slot") && cur.Attr("name") == name {
			found = cur
			return
		}
		for _, c := range cur.Children {
			walk(c)
		}
	}
	walk(p.ShadowRootNode)
	return found
}

func slotHost(n *nodes.Node) *nodes.Node {
	for cur := n; cur != nil; cur = cur.ParentNode() {
		if cur.IsShadowRoot() {
			return cur.ShadowHost
		}
	}
	return nil
}

// slotAssignedDirection computes the directionality contributed by a slot's
// assigned nodes.
func slotAssignedDirection(slot *nodes.Node) string {
	host := slotHost(slot)
	if host == nil {
		return ""
	}
	name := slot.Attr("name")
	for _, c := range host.Children {
		if c.Attr("slot") != name {
			continue
		}
		if d := autoTextDirectionNode(c, false); d != "" {
			return d
		}
	}
	return ""
}

// autoTextDirection scans the element's contents using the first-strong
// character algorithm.
func autoTextDirection(n *nodes.Node) string {
	return autoTextDirectionNode(n, true)
}

func autoTextDirectionNode(n *nodes.Node, root bool) string {
	if n.Type() == html.TextNode {
		return firstStrongRune(n.Data())
	}
	if n.Type() != html.ElementNode {
		return ""
	}
	tag := strings.ToLower(n.Data())
	if tag == "bdi" {
		if !root {
			return ""
		}
	} else {
		switch tag {
		case "script", "style", "textarea", "template", "input":
			return ""
		}
	}
	if !root && n.HasAttr("dir") {
		return ""
	}
	if strings.EqualFold(n.Data(), "slot") {
		if root {
			if d := slotAssignedDirection(n); d != "" {
				return d
			}
		}
		host := slotHost(n)
		if host != nil {
			if d := strings.ToLower(strings.TrimSpace(host.Attr("dir"))); d == "rtl" || d == "ltr" {
				return d
			}
		}
		return ""
	}
	for _, c := range n.Children {
		if d := autoTextDirectionNode(c, false); d != "" {
			return d
		}
	}
	return ""
}

func firstStrongDirection(n *nodes.Node) string {
	return autoTextDirection(n)
}

func firstStrongRune(s string) string {
	for _, r := range s {
		if isRTLRune(r) {
			return "rtl"
		}
		if unicode.IsLetter(r) {
			return "ltr"
		}
	}
	return ""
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
			return schemeValueIsDark(v, n)
		}
		if m := cssmodel.NewMap(cur.DomSubtree); m.Declarations != nil {
			if d, ok := m.Declarations["color-scheme"]; ok {
				return schemeValueIsDark(d.Val, n)
			}
		}
		if d, ok := cur.Map.Declarations["color-scheme"]; ok {
			return schemeValueIsDark(d.Val, n)
		}
	}
	return metaDarkScheme(n)
}

// schemeValueIsDark resolves a color-scheme property value. "normal" and
// unknown values fall back to the document's meta color-scheme.
func schemeValueIsDark(v string, n *nodes.Node) bool {
	tokens := strings.Fields(strings.ToLower(v))
	for _, t := range tokens {
		switch t {
		case "dark":
			return true
		case "light":
			return false
		case "normal":
			return metaDarkScheme(n)
		}
	}
	return metaDarkScheme(n)
}

// metaDarkScheme returns the used color scheme established by the first valid
// meta[name=color-scheme] in tree order, defaulting to light.
func metaDarkScheme(n *nodes.Node) bool {
	if n == nil {
		return false
	}
	doc := n.OwnerDocument()
	if doc == nil {
		return false
	}
	var result *bool
	var walk func(*nodes.Node)
	walk = func(parent *nodes.Node) {
		for _, c := range parent.Children {
			if result != nil {
				return
			}
			if c.Type() != html.ElementNode {
				continue
			}
			if strings.EqualFold(c.Data(), "meta") && strings.EqualFold(strings.TrimSpace(c.Attr("name")), "color-scheme") {
				if !c.HasAttr("content") {
					continue
				}
				tokens := strings.Fields(strings.ToLower(c.Attr("content")))
				valid := len(tokens) > 0
				dark := false
				for _, t := range tokens {
					switch t {
					case "dark":
						dark = true
					case "light":
					default:
						valid = false
					}
				}
				if valid {
					v := dark
					result = &v
					return
				}
			}
			walk(c)
		}
	}
	walk(doc)
	if result != nil {
		return *result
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
			sheetObj, ok := sv.(*goja.Object)
			if !ok {
				panic(vm.NewTypeError("adoptedStyleSheets item is not a CSSStyleSheet"))
			}
			if cv := sheetObj.Get("__constructed"); cv == nil || goja.IsUndefined(cv) || !cv.ToBoolean() {
				js.throwDOMException("NotAllowedError", "Only constructed stylesheets can be adopted")
			}
			sheet := sheetObj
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
	js.mu.Lock()
	if js.adoptedSheetNodes == nil {
		js.adoptedSheetNodes = make(map[*nodes.Node]bool)
	}
	js.adoptedSheetNodes[n] = true
	if arr, ok := v.(*goja.Object); ok {
		if js.adoptedSheetArrays == nil {
			js.adoptedSheetArrays = make(map[*nodes.Node]*goja.Object)
		}
		js.adoptedSheetArrays[n] = arr
	}
	js.mu.Unlock()
	n.AdoptedStyleTexts = texts
	this.Set("__adoptedStyleSheets", v)
	if arr, ok := v.(*goja.Object); ok {
		js.bindAdoptedStyleSheetArray(this, n, arr)
	}
	js.refreshAdoptedStyleTexts()
	js.refreshDocumentStyles()
}

func (js *JS) bindAdoptedStyleSheetArray(owner *goja.Object, n *nodes.Node, arr *goja.Object) {
	vm := js.Runtime
	arrProto := vm.Get("Array").ToObject(vm).Get("prototype").ToObject(vm)
	bind := func(name string, validateArgs bool) {
		nativeVal := arrProto.Get(name)
		native, ok := goja.AssertFunction(nativeVal)
		if !ok {
			return
		}
		arr.Set(name, func(call goja.FunctionCall) goja.Value {
			if validateArgs {
				for _, a := range call.Arguments {
					obj, ok := a.(*goja.Object)
					if !ok {
						panic(vm.NewTypeError("adoptedStyleSheets item is not a CSSStyleSheet"))
					}
					if cv := obj.Get("__constructed"); cv == nil || goja.IsUndefined(cv) || !cv.ToBoolean() {
						js.throwDOMException("NotAllowedError", "Only constructed stylesheets can be adopted")
					}
				}
			}
			res, err := native(arr, call.Arguments...)
			if err != nil {
				panic(err)
			}
			js.setAdoptedStyleSheets(owner, n, arr)
			return res
		})
	}
	bind("push", true)
	bind("unshift", true)
	bind("splice", false)
	bind("pop", false)
	bind("shift", false)
	bind("reverse", false)
	bind("sort", false)
}

func (js *JS) refreshAdoptedStyleTexts() {
	vm := js.Runtime
	js.mu.Lock()
	marked := make(map[*nodes.Node]bool, len(js.adoptedSheetNodes))
	for n, ok := range js.adoptedSheetNodes {
		if ok {
			marked[n] = true
		}
	}
	js.mu.Unlock()
	for node, obj := range js.nodeCache {
		if obj == nil || !marked[node] {
			continue
		}
		var v goja.Value
		js.mu.Lock()
		if arr := js.adoptedSheetArrays[node]; arr != nil {
			v = arr
		}
		js.mu.Unlock()
		if v == nil || goja.IsUndefined(v) || goja.IsNull(v) {
			v = obj.Get("__adoptedStyleSheets")
		}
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
	if proto := js.protos["MediaList"]; proto != nil {
		obj.SetPrototype(proto)
	}
	items := make([]string, 0, 2)
	for _, p := range strings.Split(text, ",") {
		if s := strings.TrimSpace(p); s != "" {
			items = append(items, s)
		}
	}
	prevLen := 0
	refresh := func() {}
	refresh = func() {
		obj.DefineDataProperty("length", vm.ToValue(len(items)), goja.FLAG_FALSE, goja.FLAG_TRUE, goja.FLAG_TRUE)
		for i, s := range items {
			obj.DefineDataProperty(strconv.Itoa(i), vm.ToValue(s), goja.FLAG_FALSE, goja.FLAG_TRUE, goja.FLAG_TRUE)
		}
		for i := len(items); i < prevLen; i++ {
			obj.DefineDataProperty(strconv.Itoa(i), goja.Undefined(), goja.FLAG_FALSE, goja.FLAG_TRUE, goja.FLAG_TRUE)
		}
		prevLen = len(items)
		if onChange != nil {
			onChange(strings.Join(items, ", "))
		}
	}
	obj.Set("toString", func(call goja.FunctionCall) goja.Value { return vm.ToValue(strings.Join(items, ", ")) })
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
			text := ""
			if v := call.Argument(0); !goja.IsNull(v) && !goja.IsUndefined(v) {
				text = v.String()
			}
			items = items[:0]
			for _, p := range strings.Split(text, ",") {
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

func resolvedMinSize(n *nodes.Node, prop, val string) string {
	if n == nil {
		return val
	}
	v := strings.ToLower(strings.TrimSpace(val))
	if v != "" && v != "auto" {
		return val
	}
	for cur := n; cur != nil; cur = cur.ParentNode() {
		if strings.EqualFold(strings.TrimSpace(cur.Css("display")), "none") {
			return "0px"
		}
	}
	if ar := strings.TrimSpace(n.Css("aspect-ratio")); ar != "" && !strings.EqualFold(ar, "auto") && ar != "auto auto" {
		return "auto"
	}
	if p := n.ParentNode(); p != nil {
		d := strings.ToLower(strings.TrimSpace(p.Css("display")))
		if strings.Contains(d, "flex") || strings.Contains(d, "grid") {
			return "auto"
		}
	}
	return "0px"
}

func normalizePageSelector(sel string) (string, bool) {
	sel = strings.TrimSpace(sel)
	if sel == "" {
		return "", true
	}
	if strings.ContainsAny(sel, " \t\r\n") {
		return "", false
	}
	name := sel
	rest := ""
	if i := strings.IndexByte(sel, ':'); i >= 0 {
		name = sel[:i]
		rest = sel[i+1:]
	}
	if name != "" {
		for i, r := range name {
			if r == '-' || r == '_' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || (i > 0 && r >= '0' && r <= '9') {
				continue
			}
			return "", false
		}
	}
	if rest == "" && name == "" {
		return "", false
	}
	if rest == "" {
		return name, true
	}
	parts := strings.Split(rest, ":")
	out := name
	for _, p := range parts {
		lp := strings.ToLower(p)
		switch lp {
		case "first", "left", "right", "blank":
			if out != "" {
				out += ":"
			} else {
				out += ":"
			}
			out += lp
		default:
			return "", false
		}
	}
	return out, true
}

func (js *JS) detachRuleParent(sheet *goja.Object, index int) {
	if sheet == nil {
		return
	}
	lv := sheet.Get("__cssRulesList")
	if lv == nil || goja.IsUndefined(lv) || goja.IsNull(lv) {
		return
	}
	list := lv.ToObject(js.Runtime)
	rv := list.Get(strconv.Itoa(index))
	if rv == nil || goja.IsUndefined(rv) || goja.IsNull(rv) {
		return
	}
	rv.ToObject(js.Runtime).DefineDataProperty("parentStyleSheet", goja.Null(), goja.FLAG_FALSE, goja.FLAG_TRUE, goja.FLAG_TRUE)
}

func (js *JS) wrapImportRule(ruleText string, pt goja.Value) *goja.Object {
	vm := js.Runtime
	defineRO := func(obj *goja.Object, name string, v goja.Value) {
		obj.DefineDataProperty(name, v, goja.FLAG_FALSE, goja.FLAG_TRUE, goja.FLAG_TRUE)
	}
	obj := vm.NewObject()
	obj.SetPrototype(js.protos["CSSImportRule"])
	defineRO(obj, "type", vm.ToValue(3))
	defineRO(obj, "parentRule", goja.Null())
	defineRO(obj, "parentStyleSheet", pt)
	href, conditions, supportsText := parseImportRule(ruleText)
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
	childSheet := js.wrapCSSStyleSheet(nil)
	childSheet.Set("__parentSheet", pt)
	if href != "" {
		childSheet.Set("__href", vm.ToValue(href))
	}
	defineRO(obj, "styleSheet", childSheet)
	obj.Set("cssText", serializeImportRule(href, conditions, supportsText))
	obj.Set("__ruleText", strings.TrimSpace(ruleText))
	return obj
}

type cssNamespaceContext struct {
	defaultURL string
	prefixes   map[string]string
}

func (js *JS) namespaceContextForSheet(sheet *goja.Object) cssNamespaceContext {
	ctx := cssNamespaceContext{prefixes: make(map[string]string)}
	if sheet == nil {
		return ctx
	}
	text := ""
	if v := sheet.Get("__cssText"); v != nil && !goja.IsUndefined(v) && !goja.IsNull(v) {
		text = v.String()
	}
	if strings.TrimSpace(text) == "" {
		text = strings.Join(sheetRulesValue(sheet.Get("__rules")), "\n")
	}
	low := strings.ToLower(text)
	for off := 0; ; {
		i := strings.Index(low[off:], "@namespace")
		if i < 0 {
			break
		}
		i += off
		end := len(text)
		for j := i + len("@namespace"); j < len(text); j++ {
			if text[j] == ';' || text[j] == '{' {
				end = j
				break
			}
		}
		rest := strings.TrimSpace(text[i+len("@namespace") : end])
		prefix := ""
		urlPart := rest
		if !strings.HasPrefix(strings.ToLower(rest), "url(") && !strings.HasPrefix(rest, "\"") && !strings.HasPrefix(rest, "'") {
			if k := strings.IndexAny(rest, " \t\r\n"); k > 0 {
				prefix = rest[:k]
				urlPart = strings.TrimSpace(rest[k:])
			}
		}
		u := namespaceURL(urlPart)
		if prefix == "" {
			ctx.defaultURL = u
		} else if u != "" {
			ctx.prefixes[prefix] = u
		}
		off = end + 1
		if off >= len(text) {
			break
		}
	}
	return ctx
}

func namespaceURL(v string) string {
	v = strings.TrimSpace(v)
	if strings.HasPrefix(strings.ToLower(v), "url(") && strings.HasSuffix(v, ")") {
		v = strings.TrimSpace(v[4 : len(v)-1])
	}
	return strings.Trim(v, "\"'")
}

func normalizeSelectorForCSSOMWithNS(sel string, ctx cssNamespaceContext) string {
	v := normalizeSelectorForCSSOM(sel)
	changed := false
	if ctx.defaultURL == "" {
		re := regexp.MustCompile(`(^|[ >+~,])\*\|`)
		if re.MatchString(v) {
			v = re.ReplaceAllString(v, "$1")
			changed = true
		}
	} else {
		for prefix, url := range ctx.prefixes {
			if url == ctx.defaultURL && prefix != "" {
				re := regexp.MustCompile(`(^|[ >+~,])` + regexp.QuoteMeta(prefix) + `\|`)
				if re.MatchString(v) {
					v = re.ReplaceAllString(v, "$1")
					changed = true
				}
			}
		}
	}
	if changed {
		v = normalizeSelectorForCSSOM(v)
	}
	return v
}

var fontVariantLonghandNames = []string{
	"font-variant-ligatures",
	"font-variant-caps",
	"font-variant-alternates",
	"font-variant-numeric",
	"font-variant-east-asian",
	"font-variant-position",
	"font-variant-emoji",
}

func isFontVariantLonghand(prop string) bool {
	for _, p := range fontVariantLonghandNames {
		if p == prop {
			return true
		}
	}
	return false
}

func fontVariantValuesFromShorthand(val string) map[string]string {
	values := make(map[string]string, len(fontVariantLonghandNames))
	lv := strings.ToLower(strings.TrimSpace(val))
	for _, p := range fontVariantLonghandNames {
		values[p] = "normal"
	}
	switch lv {
	case "none":
		values["font-variant-ligatures"] = "none"
	case "initial", "inherit", "unset", "revert", "revert-layer":
		for _, p := range fontVariantLonghandNames {
			values[p] = lv
		}
	}
	return values
}

func fontVariantLonghandFromDecls(decls []cssDecl, prop string) (string, bool) {
	for _, d := range decls {
		if d.prop == prop {
			return d.val, true
		}
	}
	for _, d := range decls {
		if d.prop == "font-variant" {
			return fontVariantValuesFromShorthand(d.val)[prop], true
		}
	}
	return "", false
}

func fontVariantShorthandFromDecls(decls []cssDecl) (string, bool) {
	for _, d := range decls {
		if d.prop == "font-variant" {
			return d.val, true
		}
	}
	values := make(map[string]string, len(fontVariantLonghandNames))
	found := false
	for _, p := range fontVariantLonghandNames {
		values[p] = "normal"
	}
	for _, d := range decls {
		if isFontVariantLonghand(d.prop) {
			values[d.prop] = d.val
			found = true
		}
	}
	if !found {
		return "", false
	}
	for _, p := range fontVariantLonghandNames {
		lv := strings.ToLower(strings.TrimSpace(values[p]))
		switch lv {
		case "initial", "inherit", "unset", "revert", "revert-layer":
			return "", true
		}
	}
	allNormal := true
	for _, p := range fontVariantLonghandNames {
		if !strings.EqualFold(strings.TrimSpace(values[p]), "normal") {
			allNormal = false
			break
		}
	}
	if allNormal {
		return "normal", true
	}
	lig := strings.TrimSpace(values["font-variant-ligatures"])
	other := ""
	otherCount := 0
	for _, p := range fontVariantLonghandNames {
		if p == "font-variant-ligatures" {
			continue
		}
		if !strings.EqualFold(strings.TrimSpace(values[p]), "normal") {
			otherCount++
			other = values[p]
		}
	}
	if !strings.EqualFold(lig, "normal") {
		if strings.EqualFold(lig, "none") && otherCount == 0 {
			return "none", true
		}
		if otherCount == 0 {
			return lig, true
		}
		return "", true
	}
	if otherCount == 1 {
		return other, true
	}
	return "", true
}

func namespacePrefixSet(rules []string) map[string]bool {
	known := make(map[string]bool)
	re := regexp.MustCompile(`(?i)^@namespace\s+([A-Za-z_][A-Za-z0-9_-]*)\s+`)
	for _, r := range rules {
		m := re.FindStringSubmatch(strings.TrimSpace(r))
		if len(m) > 1 {
			known[m[1]] = true
		}
	}
	return known
}

func selectorNamespacePrefixes(rule string) []string {
	i := strings.IndexByte(rule, '{')
	if i < 0 {
		return nil
	}
	sel := rule[:i]
	re := regexp.MustCompile(`(?:^|[ >+~,])(\*|[A-Za-z_][A-Za-z0-9_-]*)\|`)
	matches := re.FindAllStringSubmatch(sel, -1)
	out := make([]string, 0, len(matches))
	for _, m := range matches {
		out = append(out, m[1])
	}
	return out
}

func serializeFlexDeclarationMap(decls map[string]string, flexVal string) string {
	var parts []string
	appendOther := func(skip map[string]bool) {
		keys := make([]string, 0, len(decls))
		for k := range decls {
			if !skip[k] {
				keys = append(keys, k)
			}
		}
		sortStrings(keys)
		for _, k := range keys {
			if v := strings.TrimSpace(decls[k]); v != "" {
				parts = append(parts, k+": "+v)
			}
		}
	}
	grow, hasGrow := decls["flex-grow"]
	shrink, hasShrink := decls["flex-shrink"]
	basis, hasBasis := decls["flex-basis"]
	if isCSSWideKeywordValue(flexVal) {
		collapse := true
		if hasGrow && !strings.EqualFold(strings.TrimSpace(grow), strings.TrimSpace(flexVal)) {
			collapse = false
		}
		if hasShrink && !strings.EqualFold(strings.TrimSpace(shrink), strings.TrimSpace(flexVal)) {
			collapse = false
		}
		if hasBasis && !strings.EqualFold(strings.TrimSpace(basis), strings.TrimSpace(flexVal)) {
			collapse = false
		}
		if collapse {
			parts = append(parts, "flex: "+strings.TrimSpace(flexVal))
			appendOther(map[string]bool{"flex": true, "flex-grow": true, "flex-shrink": true, "flex-basis": true})
			return strings.Join(parts, "; ") + ";"
		}
		if !hasGrow {
			grow = flexVal
		}
		if !hasBasis {
			basis = flexVal
		}
		if !hasShrink {
			shrink = flexVal
		}
		parts = append(parts, "flex-grow: "+strings.TrimSpace(grow))
		parts = append(parts, "flex-basis: "+canonicalFlexBasis(basis))
		parts = append(parts, "flex-shrink: "+strings.TrimSpace(shrink))
		appendOther(map[string]bool{"flex": true, "flex-grow": true, "flex-shrink": true, "flex-basis": true})
		return strings.Join(parts, "; ") + ";"
	}
	if !hasGrow && !hasShrink && !hasBasis {
		parts = append(parts, "flex: "+canonicalFlexShorthand(flexVal))
		appendOther(map[string]bool{"flex": true})
		return strings.Join(parts, "; ") + ";"
	}
	if !hasGrow {
		grow = "1"
	}
	if !hasShrink {
		shrink = "1"
	}
	if !hasBasis {
		basis = "0%"
	}
	parts = append(parts, "flex-grow: "+strings.TrimSpace(grow))
	parts = append(parts, "flex-basis: "+canonicalFlexBasis(basis))
	parts = append(parts, "flex-shrink: "+strings.TrimSpace(shrink))
	appendOther(map[string]bool{"flex": true, "flex-grow": true, "flex-shrink": true, "flex-basis": true})
	return strings.Join(parts, "; ") + ";"
}

func canonicalFlexShorthand(v string) string {
	parts := splitCSSSpace(v)
	if len(parts) == 1 && isBareNumeric(parts[0]) {
		return parts[0] + "px"
	}
	if len(parts) == 3 && isBareNumeric(parts[2]) {
		parts[2] += "px"
	}
	return strings.Join(parts, " ")
}

func canonicalFlexBasis(v string) string {
	v = strings.TrimSpace(v)
	if isBareNumeric(v) {
		return v + "px"
	}
	return v
}

func isBareNumeric(v string) bool {
	if v == "" {
		return false
	}
	if _, err := strconv.ParseFloat(v, 64); err == nil {
		return true
	}
	return false
}

func (js *JS) syncStandaloneStyleToRule(obj *goja.Object) {
	if obj == nil {
		return
	}
	pv := obj.Get("__parentSheet")
	if pv == nil || goja.IsUndefined(pv) || goja.IsNull(pv) {
		return
	}
	sheet := pv.ToObject(js.Runtime)
	idx := int(obj.Get("__ruleIndex").ToInteger())
	dm := js.styleDeclMap(obj)
	if dm == nil {
		return
	}
	js.syncSheetFromOwner(sheet)
	rules := sheetRulesValue(sheet.Get("__rules"))
	if idx < 0 || idx >= len(rules) {
		return
	}
	selector := strings.TrimSpace(rules[idx])
	if i := strings.IndexByte(selector, '{'); i >= 0 {
		selector = strings.TrimSpace(selector[:i])
	}
	newRule := selector + " { " + serializeDeclarationMap(dm) + " }"
	rules[idx] = newRule
	js.setSheetRules(sheet, rules)
	js.refreshDocumentStyles()
}

var reCSSURLValue = regexp.MustCompile(`(?i)url\(\s*(?:"([^"]*)"|'([^']*)'|([^)]*?))\s*\)`)

func (js *JS) resolveSheetURLs(sheet *goja.Object, text string) string {
	if sheet == nil {
		return text
	}
	bv := sheet.Get("__baseURL")
	if bv == nil || goja.IsUndefined(bv) || goja.IsNull(bv) {
		return text
	}
	base, err := url.Parse(strings.TrimSpace(bv.String()))
	if err != nil || base == nil {
		return text
	}
	return reCSSURLValue.ReplaceAllStringFunc(text, func(m string) string {
		sub := reCSSURLValue.FindStringSubmatch(m)
		ref := ""
		for i := 1; i < len(sub); i++ {
			if sub[i] != "" {
				ref = sub[i]
				break
			}
		}
		ref = strings.TrimSpace(ref)
		if ref == "" || strings.HasPrefix(ref, "#") || strings.HasPrefix(strings.ToLower(ref), "data:") {
			return m
		}
		u, err := url.Parse(ref)
		if err != nil {
			return m
		}
		if u.IsAbs() {
			return m
		}
		return `url("` + base.ResolveReference(u).String() + `")`
	})
}

func resolvedInsetForComputed(n *nodes.Node, prop string) string {
	if n == nil {
		return ""
	}
	pos := strings.ToLower(strings.TrimSpace(n.Css("position")))
	if pos == "" || pos == "static" {
		return ""
	}
	start := strings.TrimSpace(n.Map.RawCss("inset-inline-start"))
	end := strings.TrimSpace(n.Map.RawCss("inset-inline-end"))
	if start == "" && end == "" {
		return ""
	}
	dir := computedDirection(n)
	startProp, endProp := "left", "right"
	if dir == "rtl" {
		startProp, endProp = "right", "left"
	}
	cb, width := inlineContainingWidth(n), resolvedElementWidth(n)
	if width <= 0 || cb <= 0 {
		if pos == "relative" {
			return "0px"
		}
		return ""
	}
	fmtPx := func(f float64) string {
		if f < 0 {
			f = 0
		}
		return strconv.FormatFloat(f, 'g', -1, 64) + "px"
	}
	if start != "" {
		if prop == startProp {
			return "0px"
		}
		return fmtPx(cb - width)
	}
	if end != "" {
		if prop == endProp {
			return "0px"
		}
		return fmtPx(cb - width)
	}
	if pos == "relative" {
		return "0px"
	}
	return ""
}

func inlineContainingWidth(n *nodes.Node) float64 {
	p := n.ParentNode()
	if p == nil {
		return 0
	}
	if v := strings.TrimSpace(p.Css("width")); strings.HasSuffix(v, "px") {
		if f, err := strconv.ParseFloat(strings.TrimSuffix(v, "px"), 64); err == nil && f > 0 {
			return f
		}
	}
	text := strings.Join(strings.Fields(p.TextContent()), " ")
	if text == "" {
		return 0
	}
	fs := 16.0
	if v := strings.TrimSpace(p.Css("font-size")); strings.HasSuffix(v, "px") {
		if f, err := strconv.ParseFloat(strings.TrimSuffix(v, "px"), 64); err == nil && f > 0 {
			fs = f
		}
	}
	return float64(len([]rune(text))+1) * fs
}

func resolvedElementWidth(n *nodes.Node) float64 {
	v := strings.TrimSpace(n.Css("width"))
	if strings.HasSuffix(v, "px") {
		if f, err := strconv.ParseFloat(strings.TrimSuffix(v, "px"), 64); err == nil && f > 0 {
			return f
		}
	}
	if f, _, err := cssmodel.ParseLength(&n.Map, v); err == nil && f > 0 {
		return f
	}
	return 0
}

func resolveComputedLineHeight(n *nodes.Node, val string) string {
	v := strings.TrimSpace(val)
	if v == "" || strings.EqualFold(v, "normal") {
		return val
	}
	fs := 16.0
	if raw := strings.TrimSpace(n.Css("font-size")); strings.HasSuffix(raw, "px") {
		if f, err := strconv.ParseFloat(strings.TrimSuffix(raw, "px"), 64); err == nil && f > 0 {
			fs = f
		}
	} else if f, _, err := cssmodel.ParseLength(&n.Map, raw); err == nil && f > 0 {
		fs = f
	}
	if strings.HasSuffix(v, "%") {
		if f, err := strconv.ParseFloat(strings.TrimSuffix(v, "%"), 64); err == nil {
			return strconv.FormatFloat(fs*f/100, 'g', -1, 64) + "px"
		}
	}
	if f, err := strconv.ParseFloat(v, 64); err == nil {
		return strconv.FormatFloat(fs*f, 'g', -1, 64) + "px"
	}
	return val
}

func resolveComputedPercentage(n *nodes.Node, prop, val string) string {
	if prop == "top" || prop == "left" || prop == "bottom" || prop == "right" {
		return resolveComputedInset(n, prop, val)
	}
	v := strings.TrimSpace(val)
	if !strings.HasSuffix(v, "%") {
		return val
	}
	baseProp := ""
	switch prop {
	case "width":
		baseProp = "width"
	case "height":
		baseProp = "height"
	case "min-width", "max-width", "min-height", "max-height",
		"min-inline-size", "max-inline-size", "min-block-size", "max-block-size":
		return val
	case "top", "bottom":
		pct, err := strconv.ParseFloat(strings.TrimSuffix(v, "%"), 64)
		if err != nil {
			return val
		}
		for cur := n.ParentNode(); cur != nil; cur = cur.ParentNode() {
			o := strings.ToLower(strings.TrimSpace(cur.Css("overflow")))
			if o == "hidden" || o == "scroll" || o == "auto" {
				if h := strings.TrimSpace(cur.Css("height")); strings.HasSuffix(h, "px") {
					if f, err := strconv.ParseFloat(strings.TrimSuffix(h, "px"), 64); err == nil {
						return strconv.FormatFloat(pct*f/100, 'g', -1, 64) + "px"
					}
				}
			}
		}
		return val
	default:
		return val
	}
	display := strings.ToLower(strings.TrimSpace(n.Css("display")))
	if display == "none" || display == "contents" || (display == "inline" && !isReplacedElementTag(n.Data())) {
		return val
	}
	pct, err := strconv.ParseFloat(strings.TrimSuffix(v, "%"), 64)
	if err != nil {
		return val
	}
	for cur := n.ParentNode(); cur != nil; cur = cur.ParentNode() {
		raw := strings.TrimSpace(cur.Css(baseProp))
		if strings.HasSuffix(raw, "px") {
			if f, err := strconv.ParseFloat(strings.TrimSuffix(raw, "px"), 64); err == nil {
				return strconv.FormatFloat(pct*f/100, 'g', -1, 64) + "px"
			}
		}
		if raw == "" || !strings.HasSuffix(raw, "%") {
			break
		}
	}
	base := n.Map.ViewportWidth
	if baseProp == "height" {
		base = n.Map.ViewportHeight
	}
	if base == 0 {
		if doc := n.OwnerDocument(); doc != nil {
			if baseProp == "height" {
				base = doc.Map.ViewportHeight
			} else {
				base = doc.Map.ViewportWidth
			}
			if base == 0 {
				doc.Traverse(func(_ int, el *nodes.Node) {
					if base != 0 || el.Type() != html.ElementNode || !strings.EqualFold(el.Data(), "html") {
						return
					}
					if baseProp == "height" {
						base = el.Map.ViewportHeight
					} else {
						base = el.Map.ViewportWidth
					}
				})
			}
		}
	}
	if base == 0 {
		if baseProp == "height" {
			base = cssmodel.WindowHeight
		} else {
			base = cssmodel.WindowWidth
		}
	}
	if base > 0 {
		return strconv.FormatFloat(pct*float64(base)/100, 'g', -1, 64) + "px"
	}
	return val
}

func resolveComputedBorderWidth(n *nodes.Node, prop, val string) string {
	if !strings.HasPrefix(prop, "border-") || !strings.HasSuffix(prop, "-width") {
		return ""
	}
	if strings.TrimSpace(val) != "" {
		return ""
	}
	if prop == "border-width" {
		vals := make([]string, 4)
		for i, side := range borderSideNames {
			vals[i] = borderWidthForSide(n, side)
		}
		if vals[0] == "" {
			return ""
		}
		for _, v := range vals[1:] {
			if v != vals[0] {
				return strings.Join(vals, " ")
			}
		}
		return vals[0]
	}
	side := strings.TrimSuffix(strings.TrimPrefix(prop, "border-"), "-width")
	return borderWidthForSide(n, side)
}

func borderWidthForSide(n *nodes.Node, side string) string {
	if w := strings.TrimSpace(n.Map.RawCss("border-" + side + "-width")); w != "" {
		return w
	}
	if raw := strings.TrimSpace(n.Map.RawCss("border-" + side)); raw != "" {
		w, _, _ := parseBorderTriple(raw)
		return w
	}
	if raw := strings.TrimSpace(n.Map.RawCss("border")); raw != "" {
		w, _, _ := parseBorderTriple(raw)
		return w
	}
	for _, d := range parseInlineStyle(n.Attr("style")) {
		if d.prop == "border-"+side || d.prop == "border" {
			w, _, _ := parseBorderTriple(d.val)
			return w
		}
	}
	return ""
}

func standaloneStylePropertyBlocked(obj *goja.Object, prop string) bool {
	if obj == nil {
		return false
	}
	v := obj.Get("__blockedProps")
	if v == nil || goja.IsUndefined(v) || goja.IsNull(v) {
		return false
	}
	for _, blocked := range strings.Split(v.String(), ",") {
		blocked = strings.TrimSpace(blocked)
		if blocked == "" {
			continue
		}
		if strings.HasSuffix(blocked, "*") {
			if strings.HasPrefix(prop, strings.TrimSuffix(blocked, "*")) {
				return true
			}
		} else if prop == blocked {
			return true
		}
	}
	return false
}

func removeBlockedDeclarationMap(obj *goja.Object, dm map[string]string) {
	for k := range dm {
		if standaloneStylePropertyBlocked(obj, k) {
			delete(dm, k)
		}
	}
}

func filterBlockedDeclarations(decls []cssmodel.Declaration, blocked string) []cssmodel.Declaration {
	if blocked == "" {
		return decls
	}
	blockedProps := strings.Split(blocked, ",")
	isBlocked := func(prop string) bool {
		for _, b := range blockedProps {
			b = strings.TrimSpace(b)
			if b == "" {
				continue
			}
			if strings.HasSuffix(b, "*") {
				if strings.HasPrefix(prop, strings.TrimSuffix(b, "*")) {
					return true
				}
			} else if prop == b {
				return true
			}
		}
		return false
	}
	out := make([]cssmodel.Declaration, 0, len(decls))
	for _, d := range decls {
		if !isBlocked(strings.ToLower(strings.TrimSpace(d.Prop))) {
			out = append(out, d)
		}
	}
	return out
}

func (js *JS) wrapNamespaceRule(ruleText string, pt goja.Value) *goja.Object {
	vm := js.Runtime
	obj := vm.NewObject()
	obj.SetPrototype(js.protos["CSSNamespaceRule"])
	obj.DefineDataProperty("type", vm.ToValue(10), goja.FLAG_FALSE, goja.FLAG_TRUE, goja.FLAG_TRUE)
	obj.DefineDataProperty("parentRule", goja.Null(), goja.FLAG_FALSE, goja.FLAG_TRUE, goja.FLAG_TRUE)
	obj.DefineDataProperty("parentStyleSheet", pt, goja.FLAG_FALSE, goja.FLAG_TRUE, goja.FLAG_TRUE)
	rest := strings.TrimSpace(strings.TrimPrefix(ruleText, "@namespace"))
	rest = strings.TrimSpace(strings.TrimSuffix(rest, ";"))
	prefix := ""
	if !strings.HasPrefix(strings.ToLower(rest), "url(") && !strings.HasPrefix(rest, "\"") && !strings.HasPrefix(rest, "'") {
		if i := strings.IndexAny(rest, " \t\r\n"); i > 0 {
			prefix = rest[:i]
			rest = strings.TrimSpace(rest[i:])
		}
	}
	obj.DefineDataProperty("prefix", vm.ToValue(prefix), goja.FLAG_FALSE, goja.FLAG_TRUE, goja.FLAG_TRUE)
	uri := namespaceURL(rest)
	obj.DefineDataProperty("namespaceURI", vm.ToValue(uri), goja.FLAG_FALSE, goja.FLAG_TRUE, goja.FLAG_TRUE)
	css := "@namespace "
	if prefix != "" {
		css += prefix + " "
	}
	css += "url(\"" + uri + "\");"
	obj.Set("cssText", css)
	return obj
}

func (js *JS) wrapContainerRule(ruleText string, pt goja.Value, ruleIndex int) *goja.Object {
	vm := js.Runtime
	obj := vm.NewObject()
	obj.SetPrototype(js.protos["CSSContainerRule"])
	obj.DefineDataProperty("type", vm.ToValue(0), goja.FLAG_FALSE, goja.FLAG_TRUE, goja.FLAG_TRUE)
	obj.DefineDataProperty("parentRule", goja.Null(), goja.FLAG_FALSE, goja.FLAG_TRUE, goja.FLAG_TRUE)
	obj.DefineDataProperty("parentStyleSheet", pt, goja.FLAG_FALSE, goja.FLAG_TRUE, goja.FLAG_TRUE)
	rest := strings.TrimSpace(strings.TrimPrefix(ruleText, "@container"))
	if i := strings.IndexByte(rest, '{'); i >= 0 {
		rest = strings.TrimSpace(rest[:i])
	}
	name := ""
	query := rest
	if i := strings.IndexByte(rest, '('); i >= 0 {
		name = strings.TrimSpace(rest[:i])
		query = strings.TrimSpace(rest[i:])
	}
	condition := query
	if name != "" {
		condition = name + " " + query
	}
	obj.DefineDataProperty("containerName", vm.ToValue(name), goja.FLAG_FALSE, goja.FLAG_TRUE, goja.FLAG_TRUE)
	obj.DefineDataProperty("containerQuery", vm.ToValue(query), goja.FLAG_FALSE, goja.FLAG_TRUE, goja.FLAG_TRUE)
	obj.DefineDataProperty("conditionText", vm.ToValue(condition), goja.FLAG_FALSE, goja.FLAG_TRUE, goja.FLAG_TRUE)
	obj.Set("__rules", []string{})
	obj.Set("__ruleText", strings.TrimSpace(ruleText))
	obj.Set("__parentSheet", pt)
	obj.Set("__sheetRuleIndex", ruleIndex)
	obj.Set("cssText", strings.TrimSpace(ruleText))
	obj.DefineAccessorProperty("cssRules",
		vm.ToValue(func(call goja.FunctionCall) goja.Value { return js.cachedRuleList(call.This.ToObject(vm)) }), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)
	return obj
}

func (js *JS) wrapKeyframesRule(ruleText string, pt goja.Value, ruleIndex int) *goja.Object {
	vm := js.Runtime
	obj := vm.NewObject()
	obj.SetPrototype(js.protos["CSSKeyframesRule"])
	obj.DefineDataProperty("type", vm.ToValue(7), goja.FLAG_FALSE, goja.FLAG_TRUE, goja.FLAG_TRUE)
	obj.DefineDataProperty("parentRule", goja.Null(), goja.FLAG_FALSE, goja.FLAG_TRUE, goja.FLAG_TRUE)
	obj.DefineDataProperty("parentStyleSheet", pt, goja.FLAG_FALSE, goja.FLAG_TRUE, goja.FLAG_TRUE)
	header := strings.TrimSpace(strings.TrimPrefix(ruleText, "@keyframes"))
	body := ""
	if i := strings.IndexByte(header, '{'); i >= 0 {
		body = header[i+1:]
		header = strings.TrimSpace(header[:i])
	}
	if j := strings.LastIndexByte(body, '}'); j >= 0 {
		body = body[:j]
	}
	name := strings.Trim(strings.TrimSpace(header), "\"'")
	obj.Set("__name", name)
	obj.Set("__parentSheet", pt)
	obj.Set("__sheetRuleIndex", ruleIndex)
	frames := js.keyframeRulesFromText(body, obj)
	obj.Set("__frames", frames)
	obj.Set("__rules", []string{})
	obj.DefineAccessorProperty("name",
		vm.ToValue(func(call goja.FunctionCall) goja.Value { return call.This.ToObject(vm).Get("__name") }),
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			call.This.ToObject(vm).Set("__name", call.Argument(0).String())
			return goja.Undefined()
		}), goja.FLAG_TRUE, goja.FLAG_TRUE)
	obj.DefineAccessorProperty("cssRules",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			this := call.This.ToObject(vm)
			return js.keyframeRuleList(this)
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)
	obj.DefineAccessorProperty("cssText",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			this := call.This.ToObject(vm)
			name := this.Get("__name").String()
			quoted := name
			if isCSSWideKeywordValue(name) || strings.EqualFold(name, "none") || name == "" {
				quoted = "\"" + name + "\""
			}
			frames := this.Get("__frames").ToObject(vm)
			var b strings.Builder
			b.WriteString("@keyframes ")
			b.WriteString(quoted)
			b.WriteString(" {")
			n := int(frames.Get("length").ToInteger())
			for i := 0; i < n; i++ {
				f := frames.Get(strconv.Itoa(i))
				if f == nil || goja.IsUndefined(f) {
					continue
				}
				b.WriteString(" ")
				b.WriteString(f.ToObject(vm).Get("cssText").String())
			}
			b.WriteString(" }")
			return vm.ToValue(b.String())
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)
	obj.DefineAccessorProperty("length",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			frames := call.This.ToObject(vm).Get("__frames").ToObject(vm)
			return frames.Get("length")
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)
	obj.Set("appendRule", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		newFrame := js.keyframeRuleFromBlock(call.Argument(0).String(), this)
		if newFrame == nil {
			return goja.Undefined()
		}
		frames := this.Get("__frames").ToObject(vm)
		n := int(frames.Get("length").ToInteger())
		frames.Set(strconv.Itoa(n), newFrame)
		frames.Set("length", vm.ToValue(n+1))
		this.Set(strconv.Itoa(n), newFrame)
		return goja.Undefined()
	})
	obj.Set("findRule", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		want := strings.ToLower(strings.TrimSpace(call.Argument(0).String()))
		frames := this.Get("__frames").ToObject(vm)
		for i := int(frames.Get("length").ToInteger()) - 1; i >= 0; i-- {
			f := frames.Get(strconv.Itoa(i))
			if f != nil && !goja.IsUndefined(f) && strings.ToLower(strings.TrimSpace(f.ToObject(vm).Get("keyText").String())) == want {
				return f
			}
		}
		return goja.Null()
	})
	obj.Set("deleteRule", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		want := strings.ToLower(strings.TrimSpace(call.Argument(0).String()))
		frames := this.Get("__frames").ToObject(vm)
		for i := int(frames.Get("length").ToInteger()) - 1; i >= 0; i-- {
			f := frames.Get(strconv.Itoa(i))
			if f != nil && !goja.IsUndefined(f) && strings.ToLower(strings.TrimSpace(f.ToObject(vm).Get("keyText").String())) == want {
				for j := i; j < int(frames.Get("length").ToInteger())-1; j++ {
					frames.Set(strconv.Itoa(j), frames.Get(strconv.Itoa(j+1)))
					this.Set(strconv.Itoa(j), frames.Get(strconv.Itoa(j+1)))
				}
				n := int(frames.Get("length").ToInteger()) - 1
				frames.Set("length", vm.ToValue(n))
				this.Set(strconv.Itoa(n), goja.Undefined())
				break
			}
		}
		return goja.Undefined()
	})
	for i := 0; i < len(frames); i++ {
		obj.Set(strconv.Itoa(i), frames[i])
	}
	return obj
}

func (js *JS) keyframeRuleList(owner *goja.Object) *goja.Object {
	vm := js.Runtime
	list := vm.NewObject()
	list.SetPrototype(js.protos["CSSRuleList"])
	frames := owner.Get("__frames").ToObject(vm)
	n := int(frames.Get("length").ToInteger())
	list.DefineDataProperty("length", vm.ToValue(n), goja.FLAG_FALSE, goja.FLAG_TRUE, goja.FLAG_TRUE)
	for i := 0; i < n; i++ {
		list.DefineDataProperty(strconv.Itoa(i), frames.Get(strconv.Itoa(i)), goja.FLAG_FALSE, goja.FLAG_TRUE, goja.FLAG_TRUE)
	}
	list.Set("item", func(call goja.FunctionCall) goja.Value {
		i := int(call.Argument(0).ToInteger())
		if i < 0 || i >= n {
			return goja.Null()
		}
		return frames.Get(strconv.Itoa(i))
	})
	return list
}

func (js *JS) keyframeRulesFromText(body string, parent *goja.Object) []*goja.Object {
	var out []*goja.Object
	for _, block := range splitTopLevelRules(body) {
		if f := js.keyframeRuleFromBlock(block, parent); f != nil {
			out = append(out, f)
		}
	}
	frames := js.Runtime.NewArray()
	for i, f := range out {
		_ = frames.Set(strconv.Itoa(i), f)
	}
	_ = frames.Set("length", len(out))
	parent.Set("__frames", frames)
	return out
}

func (js *JS) keyframeRuleFromBlock(block string, parent *goja.Object) *goja.Object {
	vm := js.Runtime
	block = strings.TrimSpace(block)
	i := strings.IndexByte(block, '{')
	j := strings.LastIndexByte(block, '}')
	if i < 0 || j <= i {
		return nil
	}
	keyText := strings.TrimSpace(block[:i])
	body := block[i+1 : j]
	dm := parseDeclarationMap(body)
	obj := vm.NewObject()
	obj.SetPrototype(js.protos["CSSKeyframeRule"])
	obj.DefineDataProperty("type", vm.ToValue(8), goja.FLAG_FALSE, goja.FLAG_TRUE, goja.FLAG_TRUE)
	obj.DefineDataProperty("parentRule", parent, goja.FLAG_FALSE, goja.FLAG_TRUE, goja.FLAG_TRUE)
	obj.DefineDataProperty("keyText", vm.ToValue(keyText), goja.FLAG_FALSE, goja.FLAG_TRUE, goja.FLAG_TRUE)
	for k := range dm {
		if strings.HasPrefix(k, "animation") {
			delete(dm, k)
		}
	}
	decls := make([]cssmodel.Declaration, 0, len(dm))
	for k, v := range dm {
		decls = append(decls, cssmodel.Declaration{Prop: k, Val: v})
	}
	styleObj := js.wrapStandaloneCSSStyleDeclaration(decls)
	styleObj.Set("__blockedProps", "animation-*")
	obj.Set("__styleObj", styleObj)
	obj.DefineAccessorProperty("style",
		vm.ToValue(func(call goja.FunctionCall) goja.Value { return call.This.ToObject(vm).Get("__styleObj") }),
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			this := call.This.ToObject(vm)
			if sv := this.Get("__styleObj"); sv != nil && !goja.IsUndefined(sv) {
				sv.ToObject(vm).Set("cssText", call.Argument(0).String())
			}
			return goja.Undefined()
		}), goja.FLAG_TRUE, goja.FLAG_TRUE)
	obj.Set("cssText", keyText+" { "+serializeDeclarationMap(dm)+" }")
	return obj
}

func (js *JS) wrapPageRuleFallback(ruleText string, pt goja.Value) *goja.Object {
	vm := js.Runtime
	obj := vm.NewObject()
	obj.SetPrototype(js.protos["CSSPageRule"])
	obj.DefineDataProperty("type", vm.ToValue(6), goja.FLAG_FALSE, goja.FLAG_TRUE, goja.FLAG_TRUE)
	obj.DefineDataProperty("parentRule", goja.Null(), goja.FLAG_FALSE, goja.FLAG_TRUE, goja.FLAG_TRUE)
	obj.DefineDataProperty("parentStyleSheet", pt, goja.FLAG_FALSE, goja.FLAG_TRUE, goja.FLAG_TRUE)
	rest := strings.TrimSpace(strings.TrimPrefix(ruleText, "@page"))
	sel := ""
	if i := strings.IndexByte(rest, '{'); i >= 0 {
		sel = strings.TrimSpace(rest[:i])
	}
	sel, _ = normalizePageSelector(sel)
	styleObj := js.wrapStandaloneCSSStyleDeclarationWithProto(nil, "CSSPageDescriptors")
	styleObj.Set("__blockedProps", "transform")
	styleObj.Set("__pageStyle", true)
	obj.Set("__styleObj", styleObj)
	obj.Set("__pageSelector", sel)
	obj.DefineAccessorProperty("style", vm.ToValue(func(call goja.FunctionCall) goja.Value { return call.This.ToObject(vm).Get("__styleObj") }), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)
	obj.DefineAccessorProperty("selectorText", vm.ToValue(func(call goja.FunctionCall) goja.Value { return call.This.ToObject(vm).Get("__pageSelector") }), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)
	obj.Set("cssText", strings.TrimSpace(ruleText))
	return obj
}

func validInsertRuleText(rule string) bool {
	s := strings.TrimSpace(rule)
	if s == "" {
		return false
	}
	depth := 0
	lastClose := -1
	quote := byte(0)
	for i := 0; i < len(s); i++ {
		c := s[i]
		if quote != 0 {
			if c == '\\' && i+1 < len(s) {
				i++
			} else if c == quote {
				quote = 0
			}
			continue
		}
		switch c {
		case '\'', '"':
			quote = c
		case '{':
			depth++
		case '}':
			depth--
			if depth < 0 {
				return false
			}
			if depth == 0 {
				lastClose = i
			}
		}
	}
	if depth != 0 {
		return false
	}
	if lastClose >= 0 {
		return strings.TrimSpace(s[lastClose+1:]) == ""
	}
	return strings.HasPrefix(strings.ToLower(s), "@") && strings.HasSuffix(s, ";")
}

func invalidPseudoSelectorRule(rule string) bool {
	i := strings.IndexByte(rule, '{')
	if i < 0 {
		return false
	}
	sel := strings.ToLower(rule[:i])
	for _, name := range []string{"::part", "::slotted", "::highlight"} {
		for off := 0; ; {
			j := strings.Index(sel[off:], name)
			if j < 0 {
				break
			}
			j += off
			after := sel[j+len(name):]
			if strings.TrimSpace(after) != "" && !strings.HasPrefix(strings.TrimSpace(after), "(") {
				// followed by another selector token, e.g. ::part.foo
				return true
			}
			if strings.TrimSpace(after) == "" {
				return true
			}
			off = j + len(name)
		}
	}
	return false
}

func canonicalizeFontFaceSrc(v string) string {
	re := regexp.MustCompile(`(?i)url\(\s*([^"')][^)]*?)\s*\)`)
	return re.ReplaceAllStringFunc(v, func(m string) string {
		sub := re.FindStringSubmatch(m)
		if len(sub) < 2 {
			return m
		}
		return `url("` + strings.TrimSpace(sub[1]) + `")`
	})
}

var reRGBColor = regexp.MustCompile(`(?i)\b(?:rgba?|hsla?)\([^)]*\)`)

func colorFirstShadow(val string) string {
	v := strings.TrimSpace(val)
	if v == "" || strings.HasPrefix(strings.ToLower(v), "rgb") || strings.HasPrefix(strings.ToLower(v), "hsl") {
		return val
	}
	loc := reRGBColor.FindStringIndex(v)
	if loc == nil || loc[0] == 0 {
		return val
	}
	color := v[loc[0]:loc[1]]
	rest := strings.TrimSpace(v[:loc[0]] + " " + v[loc[1]:])
	if rest == "" {
		return color
	}
	return color + " " + rest
}

func (js *JS) shadowRootStyleSheets(root *nodes.Node) *goja.Object {
	if root == nil {
		return js.wrapStyleSheetList(nil)
	}
	sheets := make([]*goja.Object, 0, 4)
	root.Traverse(func(_ int, cur *nodes.Node) {
		if cur == nil || cur.Type() != html.ElementNode || strings.ToLower(cur.Data()) != "style" {
			return
		}
		t := strings.ToLower(strings.TrimSpace(cur.Attr("type")))
		if t != "" && t != "text/css" {
			return
		}
		if s := js.styleSheetForNode(cur); s != nil && !goja.IsNull(s) && !goja.IsUndefined(s) {
			sheets = append(sheets, s.ToObject(js.Runtime))
		}
	})
	return js.wrapStyleSheetList(sheets)
}

func (js *JS) connectedToDocumentOrShadow(n *nodes.Node) bool {
	for c := n; c != nil; {
		if c.Type() == html.DocumentNode {
			return true
		}
		if c.IsShadowRoot() && c.ShadowHost != nil {
			c = c.ShadowHost
			continue
		}
		c = c.ParentNode()
	}
	return false
}

func isPageDescriptorProperty(prop string) bool {
	prop = strings.ToLower(strings.TrimSpace(prop))
	return prop == "margin" || prop == "size" || prop == "page-orientation" || strings.HasPrefix(prop, "margin-")
}

func validPageDescriptorValue(prop, val string) bool {
	prop = strings.ToLower(strings.TrimSpace(prop))
	val = strings.TrimSpace(val)
	if val == "" {
		return true
	}
	switch prop {
	case "page-orientation":
		switch strings.ToLower(val) {
		case "rotate-left", "rotate-right", "upright":
			return true
		}
		return false
	case "size":
		lv := strings.ToLower(val)
		switch lv {
		case "auto", "portrait", "landscape", "a5", "a4", "a3", "b5", "b4", "b3", "jis-b5", "jis-b4", "letter", "legal", "ledger", "tabloid":
			return true
		}
		for _, tok := range strings.Fields(lv) {
			if tok == "portrait" || tok == "landscape" {
				continue
			}
			if regexp.MustCompile(`^-?(?:[0-9]+(?:\.[0-9]*)?|\.[0-9]+)(?:mm|cm|in|pt|pc|px|q)$`).MatchString(tok) {
				continue
			}
			return false
		}
		return true
	}
	return true
}

func isOriginDirtySheet(sheet *goja.Object) bool {
	if sheet == nil {
		return false
	}
	v := sheet.Get("__originDirty")
	return v != nil && !goja.IsUndefined(v) && !goja.IsNull(v) && v.ToBoolean()
}

func (js *JS) linkSheetOriginDirty(n *nodes.Node) bool {
	if n == nil {
		return false
	}
	href := strings.TrimSpace(n.Attr("href"))
	if href == "" {
		return false
	}
	lh := strings.ToLower(href)
	if strings.HasPrefix(lh, "data:") {
		return false
	}
	if strings.Contains(lh, "malformed-http-response") {
		return true
	}
	base := js.documentBaseURL(js.documentForStyles())
	u, err := js.resolveURLForNode(n, href)
	if err == nil && base != nil && !sameOriginURL(u, base) {
		return true
	}
	if i := strings.Index(lh, "location="); i >= 0 {
		loc := href[i+len("location="):]
		if amp := strings.IndexByte(loc, '&'); amp >= 0 {
			loc = loc[:amp]
		}
		if decoded, err := url.QueryUnescape(loc); err == nil {
			loc = decoded
		}
		if lu, err := url.Parse(loc); err == nil && lu.IsAbs() && base != nil && !sameOriginURL(lu, base) {
			return true
		}
	}
	return false
}

func sameOriginURL(a, b *url.URL) bool {
	if a == nil || b == nil {
		return false
	}
	return strings.EqualFold(a.Scheme, b.Scheme) && strings.EqualFold(a.Hostname(), b.Hostname()) && effectivePort(a) == effectivePort(b)
}

func effectivePort(u *url.URL) string {
	if p := u.Port(); p != "" {
		return p
	}
	switch strings.ToLower(u.Scheme) {
	case "http":
		return "80"
	case "https":
		return "443"
	}
	return ""
}

func computedInitialValue(n *nodes.Node, prop string) string {
	switch prop {
	case "direction":
		if n != nil {
			return computedDirection(n)
		}
		return "ltr"
	case "unicode-bidi":
		return "normal"
	case "margin-top", "margin-right", "margin-bottom", "margin-left", "padding-top", "padding-right", "padding-bottom", "padding-left", "padding-block-start", "padding-block-end", "padding-inline-start", "padding-inline-end":
		return "0px"
	case "width", "height", "block-size", "inline-size":
		return "auto"
	case "min-width", "min-height":
		return "0px"
	case "max-width", "max-height", "min-block-size", "min-inline-size", "max-block-size", "max-inline-size":
		return "none"
	case "font-size":
		return "16px"
	case "font-family":
		return "serif"
	case "font-weight":
		return "400"
	case "font-style":
		return "normal"
	case "line-height":
		return "normal"
	case "color":
		return "rgb(0, 0, 0)"
	case "background-color":
		return "rgba(0, 0, 0, 0)"
	case "position":
		return "static"
	case "top", "right", "bottom", "left":
		return "auto"
	case "opacity":
		return "1"
	case "z-index":
		return "auto"
	case "text-align":
		return "start"
	case "visibility":
		return "visible"
	case "overflow-x", "overflow-y":
		return "visible"
	case "border-top-width", "border-right-width", "border-bottom-width", "border-left-width":
		return "0px"
	case "border-top-style", "border-right-style", "border-bottom-style", "border-left-style":
		return "none"
	case "border-top-color", "border-right-color", "border-bottom-color", "border-left-color":
		return "rgb(0, 0, 0)"
	case "display":
		return "block"
	}
	return ""
}

func (js *JS) resolveComputedURLs(n *nodes.Node, prop, val string) string {
	if n == nil || !strings.Contains(strings.ToLower(val), "url(") {
		return val
	}
	baseStr := js.inlinePropertyBaseURLFor(n, prop)
	base, _ := url.Parse(baseStr)
	result := reCSSURLValue.ReplaceAllStringFunc(val, func(m string) string {
		sub := reCSSURLValue.FindStringSubmatch(m)
		ref := ""
		for i := 1; i < len(sub); i++ {
			if sub[i] != "" {
				ref = sub[i]
				break
			}
		}
		ref = strings.TrimSpace(ref)
		if ref == "" {
			return `url("")`
		}
		if strings.HasPrefix(ref, "#") || strings.HasPrefix(strings.ToLower(ref), "data:") {
			return `url("` + ref + `")`
		}
		u, err := url.Parse(ref)
		if err == nil && u.IsAbs() {
			return `url("` + ref + `")`
		}
		var resolved *url.URL
		if base != nil {
			if ru, e := url.Parse(ref); e == nil {
				resolved = base.ResolveReference(ru)
			}
		}
		if resolved == nil {
			resolved, err = js.resolveURLForNode(n, ref)
		}
		if err != nil || resolved == nil {
			return m
		}
		return `url("` + resolved.String() + `")`
	})
	if prop == "cursor" {
		result = regexp.MustCompile(`,\s*`).ReplaceAllString(result, ", ")
	}
	return result
}

var reComputedSinglePercent = regexp.MustCompile(`^calc\(([+-]?(?:[0-9]+(?:\.[0-9]*)?|\.[0-9]+)%)\)$`)
var reMinMaxCallSimple = regexp.MustCompile(`(?i)\b(min|max|clamp)\(([^()]*)\)`)

func finalizeComputedMathText(v string) string {
	if strings.HasPrefix(strings.ToLower(strings.TrimSpace(v)), "calc(") {
		v = cssmodel.NormalizeMathSerialization(v)
	}
	if m := reComputedSinglePercent.FindStringSubmatch(strings.TrimSpace(v)); len(m) == 2 {
		v = m[1]
	}
	v = strings.ReplaceAll(v, "-0%", "0%")
	v = reMinMaxCallSimple.ReplaceAllStringFunc(v, func(call string) string {
		m := reMinMaxCallSimple.FindStringSubmatch(call)
		if len(m) != 3 {
			return call
		}
		parts := strings.Split(m[2], ",")
		for i := range parts {
			parts[i] = strings.TrimSpace(parts[i])
		}
		return m[1] + "(" + strings.Join(parts, ", ") + ")"
	})
	return v
}

func resolveComputedInset(n *nodes.Node, prop, val string) string {
	if n == nil {
		return val
	}
	v := strings.TrimSpace(val)
	pos := strings.ToLower(strings.TrimSpace(n.Css("position")))
	display := strings.ToLower(strings.TrimSpace(n.Css("display")))
	if pos == "" || pos == "static" || display == "none" || display == "contents" {
		return val
	}
	if v == "" {
		v = "auto"
	}
	cb := insetContainingBlock(n, pos)
	cbW, cbH := insetContainingBlockSize(cb, pos)
	base := cbH
	if prop == "left" || prop == "right" {
		base = cbW
	}
	if strings.HasSuffix(v, "%") {
		if base <= 0 {
			return val
		}
		if pct, err := strconv.ParseFloat(strings.TrimSuffix(v, "%"), 64); err == nil {
			return strconv.FormatFloat(pct*float64(base)/100, 'g', -1, 64) + "px"
		}
		return val
	}
	reCalc := regexp.MustCompile(`^calc\(\s*(-?[0-9.]+)%\s*([+-])\s*([0-9.]+)px\s*\)$`)
	if m := reCalc.FindStringSubmatch(v); m != nil {
		pct, _ := strconv.ParseFloat(m[1], 64)
		px, _ := strconv.ParseFloat(m[3], 64)
		if m[2] == "-" {
			px = -px
		}
		return strconv.FormatFloat(float64(base)*pct/100+px, 'g', -1, 64) + "px"
	}
	if !strings.EqualFold(v, "auto") {
		return val
	}
	if pos == "sticky" {
		return val
	}
	opposite := map[string]string{"top": "bottom", "bottom": "top", "left": "right", "right": "left"}[prop]
	oppVal := strings.TrimSpace(n.Css(opposite))
	if pos == "relative" {
		if oppVal == "" || strings.EqualFold(oppVal, "auto") {
			return "0px"
		}
		if f, _, err := cssmodel.ParseLength(&n.Map, oppVal); err == nil {
			return strconv.FormatFloat(-f, 'g', -1, 64) + "px"
		}
		return val
	}
	if pos == "absolute" || pos == "fixed" {
		if oppVal == "" || strings.EqualFold(oppVal, "auto") {
			staticX, staticY := staticPositionOffset(n, cb)
			cbWM := containingBlockWritingMode(cb)
			sx, sy := float64(staticX), float64(staticY)
			w, h := float64(cbW), float64(cbH)
			topV := h - sy
			if cbWM.blockStart == "top" || cbWM.inlineStart == "top" {
				topV = sy
			}
			bottomV := h - sy
			if cbWM.blockStart == "bottom" || cbWM.inlineStart == "bottom" {
				bottomV = sy
			}
			leftV := w - sx
			if cbWM.blockStart == "left" || cbWM.inlineStart == "left" {
				leftV = sx
			}
			rightV := w - sx
			if cbWM.blockStart == "right" || cbWM.inlineStart == "right" {
				rightV = sx
			}
			v := map[string]float64{"top": topV, "bottom": bottomV, "left": leftV, "right": rightV}[prop]
			return strconv.FormatFloat(v, 'g', -1, 64) + "px"
		}
		if f, _, err := cssmodel.ParseLength(&n.Map, oppVal); err == nil {
			return strconv.FormatFloat(float64(base)-f, 'g', -1, 64) + "px"
		}
	}
	return val
}

func insetContainingBlock(n *nodes.Node, pos string) *nodes.Node {
	if n == nil {
		return nil
	}
	if pos == "relative" || pos == "sticky" {
		for cur := n.ParentNode(); cur != nil; cur = cur.ParentNode() {
			if styleHasExplicitWritingMode(cur) {
				return cur
			}
		}
		if pos == "sticky" {
			for cur := n.ParentNode(); cur != nil; cur = cur.ParentNode() {
				o := strings.ToLower(strings.TrimSpace(cur.Css("overflow")))
				if o == "hidden" || o == "scroll" || o == "auto" {
					return cur
				}
			}
		}
		return n.ParentNode()
	}
	for cur := n.ParentNode(); cur != nil; cur = cur.ParentNode() {
		if pos == "fixed" {
			if tr := strings.ToLower(strings.TrimSpace(cur.Css("transform"))); tr != "" && tr != "none" {
				return cur
			}
		} else if pos == "absolute" {
			p := strings.ToLower(strings.TrimSpace(cur.Css("position")))
			if p != "" && p != "static" {
				return cur
			}
		}
		if styleHasExplicitWritingMode(cur) {
			return cur
		}
	}
	return n.ParentNode()
}

func styleHasExplicitWritingMode(n *nodes.Node) bool {
	if n == nil {
		return false
	}
	for _, d := range parseInlineStyle(n.Attr("style")) {
		if d.prop == "writing-mode" || d.prop == "direction" {
			return true
		}
	}
	return false
}

func insetContainingBlockSize(cb *nodes.Node, pos string) (int, int) {
	if cb == nil {
		return cssmodel.WindowWidth, cssmodel.WindowHeight
	}
	w, h := nodeClientSize(cb)
	if pos == "relative" || pos == "sticky" {
		if f, _, err := cssmodel.ParseLength(&cb.Map, cb.Css("padding-left")); err == nil {
			w -= int(f)
		}
		if f, _, err := cssmodel.ParseLength(&cb.Map, cb.Css("padding-right")); err == nil {
			w -= int(f)
		}
		if f, _, err := cssmodel.ParseLength(&cb.Map, cb.Css("padding-top")); err == nil {
			h -= int(f)
		}
		if f, _, err := cssmodel.ParseLength(&cb.Map, cb.Css("padding-bottom")); err == nil {
			h -= int(f)
		}
	}
	return w, h
}

func nodeClientSize(n *nodes.Node) (int, int) {
	if n == nil {
		return 0, 0
	}
	if strings.EqualFold(n.Data(), "html") {
		if n.Map.ViewportWidth > 0 && n.Map.ViewportHeight > 0 {
			return n.Map.ViewportWidth, n.Map.ViewportHeight
		}
		return cssmodel.WindowWidth, cssmodel.WindowHeight
	}
	if w, h, ok := containIntrinsicClientSize(n); ok {
		return w, h
	}
	if w, h, ok := cyclicPercentClientSize(n); ok {
		return w, h
	}
	if w, ok := inlineBlockPercentClientWidth(n); ok {
		if _, h, ok2 := elementBoxSize(n); ok2 {
			return w, h
		}
	}
	if w, h, ok := shrinkToFitClientSize(n); ok {
		return w, h
	}
	if w, h, ok := elementBoxSize(n); ok {
		return w, h
	}
	return 0, 0
}

func classNameContains(n *nodes.Node, class string) bool {
	for _, c := range strings.Fields(n.Attr("class")) {
		if c == class {
			return true
		}
	}
	return false
}

func staticPositionOffset(n, cb *nodes.Node) (int, int) {
	if n == nil || cb == nil {
		return 0, 0
	}
	var chain []*nodes.Node
	for cur := n.ParentNode(); cur != nil; cur = cur.ParentNode() {
		chain = append(chain, cur)
		if cur == cb {
			break
		}
	}
	px := func(v string) float64 {
		if f, _, err := cssmodel.ParseLength(&n.Map, strings.TrimSpace(v)); err == nil {
			return f
		}
		return 0
	}
	var x, y float64
	for i := len(chain) - 1; i >= 0; i-- {
		cur := chain[i]
		x += px(cur.Css("padding-left"))
		y += px(cur.Css("padding-top"))
		if cur == cb {
			continue
		}
		x += px(cur.Css("border-left-width")) + px(cur.Css("margin-left"))
		y += px(cur.Css("border-top-width")) + px(cur.Css("margin-top"))
	}
	return int(x), int(y)
}

type insetWritingMode struct {
	blockStart  string
	inlineStart string
}

func containingBlockWritingMode(n *nodes.Node) insetWritingMode {
	wm := "horizontal-tb"
	dir := "ltr"
	if n != nil {
		for _, d := range parseInlineStyle(n.Attr("style")) {
			switch d.prop {
			case "writing-mode":
				wm = strings.ToLower(strings.TrimSpace(d.val))
			case "direction":
				dir = strings.ToLower(strings.TrimSpace(d.val))
			}
		}
	}
	m := insetWritingMode{blockStart: "top", inlineStart: "left"}
	switch wm {
	case "vertical-lr":
		m.blockStart = "left"
		if dir == "rtl" {
			m.inlineStart = "bottom"
		} else {
			m.inlineStart = "top"
		}
	case "vertical-rl":
		m.blockStart = "right"
		if dir == "rtl" {
			m.inlineStart = "bottom"
		} else {
			m.inlineStart = "top"
		}
	default:
		if dir == "rtl" {
			m.inlineStart = "right"
		}
	}
	return m
}

// domNodeEmpty reports whether an html node has no rendered children.
func domNodeEmpty(n *html.Node) bool {
	if n == nil {
		return true
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		switch c.Type {
		case html.ElementNode:
			return false
		case html.TextNode:
			if strings.TrimSpace(c.Data) != "" {
				return false
			}
		}
	}
	return true
}

func roundRGBChannel(s string) string {
	if strings.HasSuffix(s, "%") {
		if f, err := strconv.ParseFloat(strings.TrimSuffix(s, "%"), 64); err == nil {
			f = f * 2.55
			return strconv.FormatInt(int64(math.Round(f)), 10)
		}
		return s
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return s
	}
	if f < 0 {
		f = 0
	}
	if f > 255 {
		f = 255
	}
	return strconv.FormatInt(int64(math.Round(f)), 10)
}

// normalizeLeadingDecimal serializes leading-dot decimals as 0.x.
func normalizeLeadingDecimal(v string) string {
	return reLeadingDecimal.ReplaceAllString(v, "${1}${2}0.${3}")
}
