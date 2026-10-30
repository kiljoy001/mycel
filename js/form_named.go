package js

import (
	"strconv"
	"strings"

	"github.com/dop251/goja"
	"github.com/psilva261/mycel/nodes"
	"golang.org/x/net/html"
)

func formPropIndex(prop string) (int, bool) {
	if prop == "" {
		return 0, false
	}
	for _, r := range prop {
		if r < '0' || r > '9' {
			return 0, false
		}
	}
	n, err := strconv.Atoi(prop)
	if err != nil || n < 0 {
		return 0, false
	}
	return n, true
}

func (js *JS) formNamedControls(form *nodes.Node, name string) []*nodes.Node {
	if form == nil || name == "" {
		return nil
	}
	var out []*nodes.Node
	root := form
	if doc := form.OwnerDocument(); doc != nil {
		root = doc
	}
	var walk func(*nodes.Node)
	walk = func(parent *nodes.Node) {
		for _, c := range parent.Children {
			if c.Type() != html.ElementNode {
				continue
			}
			tag := strings.ToLower(c.Data())
			switch tag {
			case "button", "fieldset", "input", "object", "output", "select", "textarea":
				if tag == "input" && strings.EqualFold(inputType(c), "image") {
					break
				}
				if js.formOwner(c) == form && (c.Attr("name") == name || c.Attr("id") == name) {
					out = append(out, c)
				}
			}
			walk(c)
		}
	}
	walk(root)
	return out
}

func (js *JS) formNamedValue(form *nodes.Node, name string) goja.Value {
	matches := js.formNamedControls(form, name)
	if len(matches) == 0 {
		return nil
	}
	vm := js.Runtime
	if len(matches) == 1 {
		return js.wrapNode(matches[0])
	}
	obj := vm.NewObject()
	if p := js.protos["RadioNodeList"]; p != nil {
		obj.SetPrototype(p)
	}
	obj.Set("__collection", matches)
	for i, n := range matches {
		obj.Set(strconv.Itoa(i), js.wrapNode(n))
	}
	obj.Set("length", len(matches))
	return obj
}

// wrapFormNamedAccess adds the form's indexed and named getters.
func (js *JS) wrapFormNamedAccess(target *goja.Object, form *nodes.Node) *goja.Object {
	vm := js.Runtime
	proxyCtor, _ := goja.AssertConstructor(vm.Get("Proxy"))
	if proxyCtor == nil {
		return target
	}
	handler := vm.NewObject()

	indexedValue := func(i int) goja.Value {
		col := js.wrapFormControlsCollection(form)
		obj, ok := col.(*goja.Object)
		if !ok {
			return goja.Undefined()
		}
		v := obj.Get(strconv.Itoa(i))
		if v == nil {
			return goja.Undefined()
		}
		return v
	}

	handler.Set("get", func(call goja.FunctionCall) goja.Value {
		t := call.Argument(0).ToObject(vm)
		propVal := call.Argument(1)
		if sym, ok := propVal.(*goja.Symbol); ok {
			return t.GetSymbol(sym)
		}
		prop := propVal.String()
		if strings.HasPrefix(prop, "__") {
			return t.Get(prop)
		}
		if i, ok := formPropIndex(prop); ok {
			return indexedValue(i)
		}
		if v := js.formNamedValue(form, prop); v != nil {
			return v
		}
		if v := t.Get(prop); v != nil && !goja.IsUndefined(v) {
			return v
		}
		return goja.Undefined()
	})

	handler.Set("has", func(call goja.FunctionCall) goja.Value {
		t := call.Argument(0).ToObject(vm)
		prop := call.Argument(1).String()
		if i, ok := formPropIndex(prop); ok {
			return vm.ToValue(indexedValue(i) != nil && !goja.IsUndefined(indexedValue(i)))
		}
		if v := t.Get(prop); v != nil && !goja.IsUndefined(v) {
			return vm.ToValue(true)
		}
		return vm.ToValue(len(js.formNamedControls(form, prop)) > 0)
	})

	handler.Set("ownKeys", func(call goja.FunctionCall) goja.Value {
		t := call.Argument(0).ToObject(vm)
		seen := make(map[string]bool)
		var keys []goja.Value
		for _, k := range t.Keys() {
			seen[k] = true
			keys = append(keys, vm.ToValue(k))
		}
		col := js.wrapFormControlsCollection(form)
		if obj, ok := col.(*goja.Object); ok {
			if lv := obj.Get("length"); lv != nil && !goja.IsUndefined(lv) {
				for i := 0; i < int(lv.ToInteger()); i++ {
					k := strconv.Itoa(i)
					if !seen[k] {
						seen[k] = true
						keys = append(keys, vm.ToValue(k))
					}
				}
			}
		}
		for _, c := range js.formControls(form) {
			for _, name := range []string{c.Attr("id"), c.Attr("name")} {
				if name != "" && !seen[name] {
					seen[name] = true
					keys = append(keys, vm.ToValue(name))
				}
			}
		}
		return vm.ToValue(keys)
	})

	handler.Set("getOwnPropertyDescriptor", func(call goja.FunctionCall) goja.Value {
		t := call.Argument(0).ToObject(vm)
		prop := call.Argument(1).String()
		if i, ok := formPropIndex(prop); ok {
			v := indexedValue(i)
			if v == nil || goja.IsUndefined(v) {
				return goja.Undefined()
			}
			desc := vm.NewObject()
			desc.Set("value", v)
			desc.Set("writable", false)
			desc.Set("enumerable", true)
			desc.Set("configurable", true)
			return desc
		}
		if v := js.formNamedValue(form, prop); v != nil {
			desc := vm.NewObject()
			desc.Set("value", v)
			desc.Set("writable", false)
			desc.Set("enumerable", false)
			desc.Set("configurable", true)
			return desc
		}
		objCtor := vm.Get("Object").ToObject(vm)
		gopd, _ := goja.AssertFunction(objCtor.Get("getOwnPropertyDescriptor"))
		desc, _ := gopd(goja.Undefined(), t, vm.ToValue(prop))
		if desc == nil {
			return goja.Undefined()
		}
		return desc
	})

	handler.Set("deleteProperty", func(call goja.FunctionCall) goja.Value {
		prop := call.Argument(1).String()
		if _, ok := formPropIndex(prop); ok {
			return vm.ToValue(false)
		}
		if len(js.formNamedControls(form, prop)) > 0 {
			return vm.ToValue(false)
		}
		return vm.ToValue(true)
	})

	handler.Set("set", func(call goja.FunctionCall) goja.Value {
		t := call.Argument(0).ToObject(vm)
		prop := call.Argument(1).String()
		if _, ok := formPropIndex(prop); ok {
			return vm.ToValue(true)
		}
		if len(js.formNamedControls(form, prop)) > 0 {
			return vm.ToValue(true)
		}
		t.Set(prop, call.Argument(2))
		return vm.ToValue(true)
	})

	p, err := proxyCtor(nil, target, handler)
	if err != nil {
		return target
	}
	return p.ToObject(vm)
}

var _ = html.ElementNode
