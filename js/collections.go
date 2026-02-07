package js

import (
	"strconv"
	"strings"

	"github.com/dop251/goja"
	log "github.com/psilva261/mycel/logger"
	"github.com/psilva261/mycel/nodes"
)

func (js *JS) wrapHTMLCollection(ns []*nodes.Node) *goja.Object {
	vm := js.Runtime
	obj := vm.NewObject()
	obj.SetPrototype(js.protos["HTMLCollection"])

	// Store underlying list
	obj.Set("__collection", ns)

	// Set indexed properties
	for i, n := range ns {
		obj.Set(strconv.Itoa(i), js.wrapNode(n))
	}

	return obj
}

func (js *JS) wrapLiveHTMLCollection(parent *nodes.Node, filter func(*nodes.Node) bool, recursive bool) goja.Value {
	vm := js.Runtime
	obj := vm.NewObject()
	obj.SetPrototype(js.protos["HTMLCollection"])
	obj.Set("__parent", js.wrapNode(parent))
	obj.Set("__filter", filter)
	obj.Set("__recursive", recursive)

	return js.wrapCollectionWithProxy(obj)
}

func (js *JS) wrapCollectionWithProxy(obj *goja.Object) goja.Value {
	vm := js.Runtime
	proxyCtor, _ := goja.AssertConstructor(vm.Get("Proxy"))

	handler := vm.NewObject()
	handler.Set("get", func(call goja.FunctionCall) goja.Value {
		target := call.Argument(0).ToObject(vm)
		propVal := call.Argument(1)
		prop := propVal.String()

		// 1. Check for Symbol access
		if _, ok := propVal.(*goja.Symbol); ok {
			return target.GetSymbol(propVal.(*goja.Symbol))
		}

		// 2. Existing property on target (length, item, namedItem, __node, etc)
		if val := target.Get(prop); val != nil && !goja.IsUndefined(val) {
			return val
		}

		// 3. Numeric index
		if i, err := strconv.Atoi(prop); err == nil && i >= 0 {
			itemFn, ok := goja.AssertFunction(target.Get("item"))
			if ok {
				val, _ := itemFn(target, vm.ToValue(i))
				return val
			}
		}

		// 4. Named item
		if prop != "" {
			namedItemVal := target.Get("namedItem")
			if namedItemVal != nil && !goja.IsUndefined(namedItemVal) {
				namedItemFn, ok := goja.AssertFunction(namedItemVal)
				if ok {
					item, err := namedItemFn(target, vm.ToValue(prop))
					if err == nil && item != nil && !goja.IsNull(item) {
						return item
					}
				}
			}
		}

		return goja.Undefined()
	})

	handler.Set("ownKeys", func(call goja.FunctionCall) goja.Value {
		target := call.Argument(0).ToObject(vm)
		var keys []goja.Value

		// 1. Numeric indices
		lengthVal := target.Get("length")
		if lengthVal != nil {
			length := lengthVal.ToInteger()
			for i := int64(0); i < length; i++ {
				keys = append(keys, vm.ToValue(strconv.FormatInt(i, 10)))
			}
		}

		// 2. Target's own properties (length, item, etc)
		for _, k := range target.Keys() {
			keys = append(keys, vm.ToValue(k))
		}

		return vm.ToValue(keys)
	})

	handler.Set("getOwnPropertyDescriptor", func(call goja.FunctionCall) goja.Value {
		target := call.Argument(0).ToObject(vm)
		prop := call.Argument(1).String()

		// If it's a numeric index or named item, return a descriptor
		if i, err := strconv.Atoi(prop); err == nil && i >= 0 {
			itemFn, ok := goja.AssertFunction(target.Get("item"))
			if ok {
				val, _ := itemFn(target, vm.ToValue(i))
				if val != nil && !goja.IsNull(val) && !goja.IsUndefined(val) {
					desc := vm.NewObject()
					desc.Set("value", val)
					desc.Set("writable", false)
					desc.Set("enumerable", true)
					desc.Set("configurable", true)
					return desc
				}
			}
		}

		// Check named items
		if prop != "" {
			namedItemVal := target.Get("namedItem")
			if namedItemVal != nil && !goja.IsUndefined(namedItemVal) {
				namedItemFn, ok := goja.AssertFunction(namedItemVal)
				if ok {
					item, err := namedItemFn(target, vm.ToValue(prop))
					if err == nil && item != nil && !goja.IsNull(item) {
						desc := vm.NewObject()
						desc.Set("value", item)
						desc.Set("writable", false)
						desc.Set("enumerable", false)
						desc.Set("configurable", true)
						return desc
					}
				}
			}
		}

		// Fallback: use Object.getOwnPropertyDescriptor
		objCtor := vm.Get("Object").ToObject(vm)
		gopd, _ := goja.AssertFunction(objCtor.Get("getOwnPropertyDescriptor"))
		desc, _ := gopd(goja.Undefined(), target, vm.ToValue(prop))
		return desc
	})

	handler.Set("set", func(call goja.FunctionCall) goja.Value {
		// Numeric indices are read-only
		prop := call.Argument(1).String()
		if _, err := strconv.Atoi(prop); err == nil {
			return vm.ToValue(true)
		}
		return vm.ToValue(true)
	})

	p, err := proxyCtor(nil, obj, handler)
	if err != nil {
		log.Errorf("Failed to create Proxy: %v", err)
		return obj
	}
	return p
}

func (js *JS) initCollectionsPrototypes(createProto func(string, *goja.Object) *goja.Object) {
	vm := js.Runtime

	domTokenListProto := createProto("DOMTokenList", nil)
	domTokenListProto.Set("add", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		n := js.unwrapNode(this.Get("__node"))
		if n == nil {
			return goja.Undefined()
		}
		curr := n.Attr("class")
		parts := strings.Fields(curr)
		for _, arg := range call.Arguments {
			found := false
			s := arg.String()
			for _, p := range parts {
				if p == s {
					found = true
					break
				}
			}
			if !found {
				parts = append(parts, s)
			}
		}
		n.SetAttr("class", strings.Join(parts, " "))
		return goja.Undefined()
	})

	domTokenListProto.Set("remove", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		n := js.unwrapNode(this.Get("__node"))
		if n == nil {
			return goja.Undefined()
		}
		curr := n.Attr("class")
		parts := strings.Fields(curr)
		for _, arg := range call.Arguments {
			s := arg.String()
			var next []string
			for _, p := range parts {
				if p != s {
					next = append(next, p)
				}
			}
			parts = next
		}
		n.SetAttr("class", strings.Join(parts, " "))
		return goja.Undefined()
	})

	domTokenListProto.Set("contains", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		n := js.unwrapNode(this.Get("__node"))
		if n == nil {
			return vm.ToValue(false)
		}
		curr := n.Attr("class")
		parts := strings.Fields(curr)
		s := call.Argument(0).String()
		for _, p := range parts {
			if p == s {
				return vm.ToValue(true)
			}
		}
		return vm.ToValue(false)
	})

	domTokenListProto.Set("toggle", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		n := js.unwrapNode(this.Get("__node"))
		if n == nil {
			return vm.ToValue(false)
		}
		curr := n.Attr("class")
		parts := strings.Fields(curr)
		s := call.Argument(0).String()
		foundIdx := -1
		for i, p := range parts {
			if p == s {
				foundIdx = i
				break
			}
		}

		force := false
		hasForce := false
		if len(call.Arguments) > 1 {
			force = call.Argument(1).ToBoolean()
			hasForce = true
		}

		if foundIdx >= 0 {
			if hasForce && force {
				return vm.ToValue(true)
			}
			// Remove
			parts = append(parts[:foundIdx], parts[foundIdx+1:]...)
			n.SetAttr("class", strings.Join(parts, " "))
			return vm.ToValue(false)
		} else {
			if hasForce && !force {
				return vm.ToValue(false)
			}
			// Add
			parts = append(parts, s)
			n.SetAttr("class", strings.Join(parts, " "))
			return vm.ToValue(true)
		}
	})

	nodeListProto := createProto("NodeList", nil)
	js.initCollection(nodeListProto, true)
	nodeListProto.Set("forEach", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		cb, ok := goja.AssertFunction(call.Argument(0))
		if !ok {
			return goja.Undefined()
		}

		lenVal := int(this.Get("length").ToInteger())
		for i := 0; i < lenVal; i++ {
			val := this.Get(strconv.Itoa(i))
			cb(goja.Undefined(), val, vm.ToValue(i), this)
		}
		return goja.Undefined()
	})

	htmlCollectionProto := createProto("HTMLCollection", nil)
	js.initCollection(htmlCollectionProto, false)
}

func (js *JS) initCollection(proto *goja.Object, isNodeList bool) {
	vm := js.Runtime

	proto.Set("item", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)

		// Helper to check validity and get nodes
		getNodes := func() ([]*nodes.Node, bool) {
			if parentVal := this.Get("__parent"); parentVal != nil && !goja.IsUndefined(parentVal) {
				if parent := js.unwrapNode(parentVal); parent != nil {
					var filter func(*nodes.Node) bool
					if val := this.Get("__filter"); val != nil {
						filter, _ = val.Export().(func(*nodes.Node) bool)
					}
					var res []*nodes.Node
					isChildNodes := false
					if val := this.Get("__isChildNodes"); val != nil {
						if b, ok := val.Export().(bool); ok && b {
							isChildNodes = true
						}
					}

					if isChildNodes {
						return parent.Children, true
					}

					// Recursive or non-recursive filter
					recursive := false
					if val := this.Get("__recursive"); val != nil {
						if b, ok := val.Export().(bool); ok && b {
							recursive = true
						}
					}

					if recursive {
						// Implement recursive filtering (e.g. getElementsByTagName)
						var walk func(*nodes.Node)
						walk = func(n *nodes.Node) {
							for _, c := range n.Children {
								if filter == nil || filter(c) {
									res = append(res, c)
								}
								walk(c)
							}
						}
						walk(parent)
					} else {
						for _, c := range parent.Children {
							if filter == nil || filter(c) {
								res = append(res, c)
							}
						}
					}
					return res, true
				}
			}
			if raw := this.Get("__list"); raw != nil && !goja.IsUndefined(raw) {
				if nodesList, ok := raw.Export().([]*nodes.Node); ok {
					return nodesList, true
				}
			}
			if raw := this.Get("__collection"); raw != nil && !goja.IsUndefined(raw) {
				if nodesList, ok := raw.Export().([]*nodes.Node); ok {
					return nodesList, true
				}
			}
			return nil, false
		}

		nodesList, ok := getNodes()
		if !ok {
			panic(vm.NewTypeError("Method invoked on an object that is not a valid collection"))
		}

		idxVal := call.Argument(0).ToInteger()
		if idxVal < 0 {
			return goja.Null()
		}
		idx := int(idxVal)

		if idx >= 0 && idx < len(nodesList) {
			return js.wrapNode(nodesList[idx])
		}
		return goja.Null()
	})

	// Dynamic length accessor
	proto.DefineAccessorProperty("length", vm.ToValue(func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		itemFn, ok := goja.AssertFunction(this.Get("item"))
		if !ok {
			return vm.ToValue(0)
		}
		// If it's a fixed list, use it
		if raw := this.Get("__list"); raw != nil && !goja.IsUndefined(raw) {
			if nodesList, ok := raw.Export().([]*nodes.Node); ok {
				return vm.ToValue(len(nodesList))
			}
		}
		if raw := this.Get("__collection"); raw != nil && !goja.IsUndefined(raw) {
			if nodesList, ok := raw.Export().([]*nodes.Node); ok {
				return vm.ToValue(len(nodesList))
			}
		}

		// For live collections, we might need a more efficient way than counting one by one.
		// For now, let's just count.
		count := 0
		for {
			val, _ := itemFn(this, vm.ToValue(count))
			if val == nil || goja.IsNull(val) {
				break
			}
			count++
		}
		return vm.ToValue(count)
	}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	if !isNodeList {
		proto.Set("namedItem", func(call goja.FunctionCall) goja.Value {
			this := call.This.ToObject(vm)
			name := call.Argument(0).String()
			itemFn, _ := goja.AssertFunction(this.Get("item"))

			count := 0
			for {
				val, _ := itemFn(this, vm.ToValue(count))
				if val == nil || goja.IsNull(val) {
					break
				}
				nodeObj := val.ToObject(vm)
				if node := js.unwrapNode(nodeObj); node != nil {
					if id := node.Attr("id"); id == name {
						return val
					}
					if nameAttr := node.Attr("name"); nameAttr == name {
						return val
					}
				}
				count++
			}
			return goja.Null()
		})
	}

	// Symbol.iterator
	symIterator := vm.Get("Symbol").ToObject(vm).Get("iterator")
	if sym, ok := symIterator.(*goja.Symbol); ok {
		proto.SetSymbol(sym, func(call goja.FunctionCall) goja.Value {
			this := call.This.ToObject(vm)
			idx := 0
			// Create a proper Iterator object
			iter := vm.NewObject()
			iter.Set("next", func(call goja.FunctionCall) goja.Value {
				itemFn, _ := goja.AssertFunction(this.Get("item"))
				val, _ := itemFn(this, vm.ToValue(idx))

				result := vm.NewObject()
				if val == nil || goja.IsNull(val) {
					result.Set("done", true)
					result.Set("value", goja.Undefined())
				} else {
					result.Set("done", false)
					result.Set("value", val)
					idx++
				}
				return result
			})
			return iter
		})
	}
}
