package js

import (
	"github.com/dop251/goja"
	"github.com/psilva261/mycel/nodes"
)

func (js *JS) wrapCSSStyleDeclaration(n *nodes.Node) *goja.Object {
	vm := js.Runtime
	obj := vm.NewObject()
	obj.SetPrototype(js.protos["CSSStyleDeclaration"])

	obj.Set("__node", js.wrapNode(n))

	// Proxy to handle dynamic property access (e.g. style.color)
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

		n := js.unwrapNode(obj)
		if n == nil {
			return goja.Undefined()
		}

		// Map camelCase to kebab-case for CSS properties
		cssProp := camelToKebab(prop)
		return vm.ToValue(n.Css(cssProp))
	})

	handler.Set("set", func(call goja.FunctionCall) goja.Value {
		prop := call.Argument(1).String()
		val := call.Argument(2).String()

		n := js.unwrapNode(obj)
		if n == nil {
			return vm.ToValue(false)
		}

		cssProp := camelToKebab(prop)
		n.SetCss(cssProp, val)
		return vm.ToValue(true)
	})

	p, _ := proxyCtor(nil, obj, handler)
	return p.ToObject(vm)
}

func (js *JS) wrapCSSStyleSheet(rules []string) *goja.Object {
	vm := js.Runtime
	obj := vm.NewObject()
	obj.SetPrototype(js.protos["CSSStyleSheet"])
	obj.Set("__rules", rules)
	return obj
}

func (js *JS) initStylePrototypes(createProto func(string, *goja.Object) *goja.Object) {
	vm := js.Runtime
	cssStyleDeclProto := createProto("CSSStyleDeclaration", nil)

	cssStyleDeclProto.Set("getPropertyValue", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This.ToObject(vm).Get("__node"))
		if n == nil {
			return vm.ToValue("")
		}
		prop := call.Argument(0).String()
		return vm.ToValue(n.Css(prop))
	})

	cssStyleDeclProto.Set("setProperty", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This.ToObject(vm).Get("__node"))
		if n == nil {
			return goja.Undefined()
		}
		prop := call.Argument(0).String()
		val := call.Argument(1).String()
		n.SetCss(prop, val)
		return goja.Undefined()
	})

	cssStyleDeclProto.Set("removeProperty", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This.ToObject(vm).Get("__node"))
		if n == nil {
			return vm.ToValue("")
		}
		prop := call.Argument(0).String()
		old := n.Css(prop)
		delete(n.Declarations, prop)
		return vm.ToValue(old)
	})

	// CSSStyleSheet
	cssStyleSheetCtor := func(call goja.ConstructorCall) *goja.Object {
		return call.This
	}
	vm.Set("CSSStyleSheet", cssStyleSheetCtor)
	cssStyleSheetCtorObj := vm.Get("CSSStyleSheet").ToObject(vm)
	cssStyleSheetProto := vm.NewObject()
	js.protos["CSSStyleSheet"] = cssStyleSheetProto
	cssStyleSheetCtorObj.Set("prototype", cssStyleSheetProto)
	cssStyleSheetProto.Set("constructor", cssStyleSheetCtorObj)

	cssStyleSheetProto.Set("insertRule", func(call goja.FunctionCall) goja.Value {
		// Minimal impl
		return vm.ToValue(0)
	})
}
