package js

// Document named property access (https://html.spec.whatwg.org/#dom-document-nameditem).

import (
	"strings"

	"github.com/dop251/goja"
	"github.com/psilva261/mycel/nodes"
	"golang.org/x/net/html"
)

var documentNamedTags = map[string]bool{
	"a": true, "area": true, "embed": true,
	"form": true, "frameset": true, "iframe": true, "img": true, "object": true,
}

func htmlElementNS(n *nodes.Node) bool {
	ns := n.DomSubtree.Namespace
	return ns == "" || ns == "http://www.w3.org/1999/xhtml"
}

// documentNamedNames returns the supported property names of the document in
// tree order.
func (js *JS) documentNamedNames() []string {
	var names []string
	seen := make(map[string]bool)
	add := func(s string) {
		if s == "" || seen[s] {
			return
		}
		seen[s] = true
		names = append(names, s)
	}
	var walk func(*nodes.Node, bool, bool)
	walk = func(n *nodes.Node, inObject bool, inTemplate bool) {
		for _, c := range n.Children {
			if c.Type() != html.ElementNode {
				continue
			}
			if !htmlElementNS(c) {
				continue
			}
			tag := strings.ToLower(c.Data())
			inside := inObject
			if tag == "template" {
				walk(c, false, true)
				continue
			}
			if inTemplate {
				continue
			}
			if (tag == "embed" || tag == "object") && inObject {
				// Nested embed/object elements are not exposed.
				walk(c, true, false)
				continue
			}
			if tag == "embed" || tag == "object" {
				inside = true
			}
			if documentNamedTags[tag] {
				name := c.Attr("name")
				if name != "" {
					add(name)
					if (tag == "img" || tag == "object") && c.Attr("id") != "" {
						add(c.Attr("id"))
					}
				}
				if tag == "object" && c.Attr("id") != "" {
					add(c.Attr("id"))
				}
			}
			walk(c, inside, false)
		}
	}
	if js.Root != nil {
		walk(js.Root, false, false)
	}
	return names
}

// documentNamedLookup resolves a document named property. It returns
// undefined when name is not a supported property name.
func (js *JS) documentNamedLookup(name string) goja.Value {
	if name == "" {
		return goja.Undefined()
	}
	var named, byID []*nodes.Node
	var walk func(*nodes.Node, bool, bool)
	walk = func(n *nodes.Node, inObject bool, inTemplate bool) {
		for _, c := range n.Children {
			if c.Type() != html.ElementNode || !htmlElementNS(c) {
				continue
			}
			tag := strings.ToLower(c.Data())
			if tag == "template" {
				walk(c, false, true)
				continue
			}
			if inTemplate {
				continue
			}
			if (tag == "embed" || tag == "object") && inObject {
				walk(c, true, false)
				continue
			}
			inside := inObject || tag == "embed" || tag == "object"
			if documentNamedTags[tag] && c.Attr("name") == name {
				named = append(named, c)
			}
			// Only object elements and images with a non-empty name have
			// their id exposed as a named property.
			if c.Attr("id") == name {
				if tag == "object" || (tag == "img" && c.Attr("name") != "") {
					byID = append(byID, c)
				}
			}
			walk(c, inside, false)
		}
	}
	if js.Root != nil {
		walk(js.Root, false, false)
	}

	choose := func(list []*nodes.Node) goja.Value {
		if len(list) == 0 {
			return goja.Undefined()
		}
		if len(list) == 1 {
			if strings.ToLower(list[0].Data()) == "iframe" {
				return js.iframeContentWindow(list[0])
			}
			return js.wrapNode(list[0])
		}
		set := make(map[*nodes.Node]bool, len(list))
		for _, n := range list {
			set[n] = true
		}
		return js.wrapLiveHTMLCollection(js.Root, func(c *nodes.Node) bool {
			return set[c]
		}, true)
	}

	candidates := named
	if len(byID) > 0 {
		seen := make(map[*nodes.Node]bool)
		candidates = make([]*nodes.Node, 0, len(named)+len(byID))
		for _, n := range named {
			if !seen[n] {
				seen[n] = true
				candidates = append(candidates, n)
			}
		}
		for _, n := range byID {
			if !seen[n] {
				seen[n] = true
				candidates = append(candidates, n)
			}
		}
	}
	return choose(candidates)
}

func (js *JS) iframeContentWindow(n *nodes.Node) goja.Value {
	obj := js.wrapNode(n).ToObject(js.Runtime)
	win := obj.Get("contentWindow")
	if win == nil {
		return goja.Null()
	}
	return win
}

func (js *JS) documentHasNamedProperty(name string) bool {
	for _, n := range js.documentNamedNames() {
		if n == name {
			return true
		}
	}
	return false
}

// wrapDocumentNamedAccess returns a Proxy that adds the document's named
// properties and enumerated supported names without shadowing its real
// properties or prototype members.
func (js *JS) wrapDocumentNamedAccess(target *goja.Object) *goja.Object {
	vm := js.Runtime
	proxyCtor, _ := goja.AssertConstructor(vm.Get("Proxy"))
	handler := vm.NewObject()

	locationValue := func() goja.Value {
		if loc := vm.Get("location"); loc != nil && !goja.IsUndefined(loc) && !goja.IsNull(loc) {
			return loc
		}
		return goja.Null()
	}

	handler.Set("get", func(call goja.FunctionCall) goja.Value {
		t := call.Argument(0).ToObject(vm)
		propVal := call.Argument(1)
		if sym, ok := propVal.(*goja.Symbol); ok {
			return t.GetSymbol(sym)
		}
		prop := propVal.String()
		if prop == "location" {
			return locationValue()
		}
		if val := t.Get(prop); val != nil && !goja.IsUndefined(val) {
			return val
		}
		return js.documentNamedLookup(prop)
	})

	handler.Set("has", func(call goja.FunctionCall) goja.Value {
		t := call.Argument(0).ToObject(vm)
		propVal := call.Argument(1)
		if sym, ok := propVal.(*goja.Symbol); ok {
			return vm.ToValue(t.GetSymbol(sym) != nil)
		}
		prop := propVal.String()
		if prop == "location" {
			return vm.ToValue(true)
		}
		if val := t.Get(prop); val != nil && !goja.IsUndefined(val) {
			return vm.ToValue(true)
		}
		return vm.ToValue(js.documentHasNamedProperty(prop))
	})

	handler.Set("ownKeys", func(call goja.FunctionCall) goja.Value {
		t := call.Argument(0).ToObject(vm)
		seen := make(map[string]bool)
		var keys []goja.Value
		for _, k := range t.Keys() {
			seen[k] = true
			keys = append(keys, vm.ToValue(k))
		}
		if !seen["location"] {
			seen["location"] = true
			keys = append(keys, vm.ToValue("location"))
		}
		for _, k := range js.documentNamedNames() {
			if !seen[k] {
				seen[k] = true
				keys = append(keys, vm.ToValue(k))
			}
		}
		return vm.ToValue(keys)
	})

	handler.Set("getOwnPropertyDescriptor", func(call goja.FunctionCall) goja.Value {
		t := call.Argument(0).ToObject(vm)
		prop := call.Argument(1).String()
		if prop == "location" {
			desc := vm.NewObject()
			getter := vm.ToValue(func(goja.FunctionCall) goja.Value { return locationValue() })
			desc.Set("get", getter)
			desc.Set("enumerable", true)
			desc.Set("configurable", false)
			return desc
		}
		if v := js.documentNamedLookup(prop); v != nil && !goja.IsUndefined(v) {
			desc := vm.NewObject()
			desc.Set("value", v)
			desc.Set("writable", true)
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
		if prop == "location" {
			// The [LegacyUnforgeable] location attribute must appear
			// non-configurable. goja cannot report a non-configurable accessor
			// through a proxy trap, so the target keeps it configurable and the
			// trap reports it as unforgeable.
			d := desc.ToObject(vm)
			mirrored := vm.NewObject()
			mirrored.Set("get", d.Get("get"))
			if set := d.Get("set"); set != nil && !goja.IsUndefined(set) {
				mirrored.Set("set", set)
			}
			mirrored.Set("enumerable", true)
			mirrored.Set("configurable", false)
			return mirrored
		}
		return desc
	})

	// The proxy reports the unforgeable location attribute itself; goja cannot
	// mirror a non-configurable accessor from the target.
	if gopd, ok := goja.AssertFunction(vm.Get("Object").ToObject(vm).Get("getOwnPropertyDescriptor")); ok {
		if d, err := gopd(goja.Undefined(), target, vm.ToValue("location")); err == nil && d != nil && !goja.IsUndefined(d) && !goja.IsNull(d) {
			target.Delete("location")
		}
	}
	p, err := proxyCtor(nil, target, handler)
	if err != nil {
		return target
	}
	return p.ToObject(vm)
}
