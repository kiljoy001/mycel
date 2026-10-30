package js

import (
	"fmt"
	"image"
	"math"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unsafe"

	"github.com/dop251/goja"
	"github.com/psilva261/mycel/layout"
	log "github.com/psilva261/mycel/logger"
	"github.com/psilva261/mycel/nodes"
	"github.com/psilva261/mycel/style"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

func (js *JS) isDisabledFocusableElement(n *nodes.Node) bool {
	if n == nil || n.Type() != html.ElementNode {
		return false
	}
	tag := strings.ToLower(n.Data())
	switch tag {
	case "button", "input", "select", "textarea", "option", "optgroup", "fieldset":
		if n.HasAttr("disabled") {
			return true
		}
		if tag == "option" {
			for p := n.ParentNode(); p != nil && p.Type() == html.ElementNode; p = p.ParentNode() {
				pt := strings.ToLower(p.Data())
				if (pt == "optgroup" || pt == "select") && p.HasAttr("disabled") {
					return true
				}
				if pt != "optgroup" {
					break
				}
			}
		}
		if tag == "input" || tag == "button" || tag == "select" || tag == "textarea" || tag == "fieldset" {
			for p := n.ParentNode(); p != nil; p = p.ParentNode() {
				if p.Type() != html.ElementNode || strings.ToLower(p.Data()) != "fieldset" || !p.HasAttr("disabled") {
					continue
				}
				// The first legend child of a disabled fieldset does not inherit disabledness.
				firstLegend := (*nodes.Node)(nil)
				for _, c := range p.Children {
					if c.Type() == html.ElementNode && strings.ToLower(c.Data()) == "legend" {
						firstLegend = c
						break
					}
				}
				if firstLegend != nil {
					for cur := n; cur != nil; cur = cur.ParentNode() {
						if cur == firstLegend {
							return false
						}
						if cur == p {
							break
						}
					}
				}
				return true
			}
		}
		return false
	default:
		return false
	}
}

func (js *JS) initElementPrototype(createProto func(string, *goja.Object) *goja.Object) {
	vm := js.Runtime
	elementProto := createProto("Element", js.protos["Node"])
	createProto("SVGElement", elementProto)
	createProto("MathMLElement", elementProto)
	js.addChildNodeMethods(elementProto)
	js.addNonDocumentTypeChildNodeMethods(elementProto)

	// dataset is exposed on HTML and SVG elements, but not on elements in
	// arbitrary namespaces (see the HTML standard's DOMStringMap definition).
	elementProto.DefineAccessorProperty("dataset",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n == nil {
				return goja.Undefined()
			}
			ns := n.DomSubtree.Namespace
			if ns != "" && ns != "http://www.w3.org/1999/xhtml" && ns != "http://www.w3.org/2000/svg" {
				return goja.Undefined()
			}
			return js.wrapDOMStringMap(n)
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	elementProto.DefineAccessorProperty("anchorElement",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n == nil {
				return goja.Null()
			}
			id := n.Attr("anchor")
			if id == "" {
				return goja.Null()
			}
			if ref := findFirstByID(nodeTreeRoot(n), id); ref != nil {
				return js.wrapNode(ref)
			}
			return goja.Null()
		}),
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n == nil {
				return goja.Undefined()
			}
			arg := call.Argument(0)
			if goja.IsNull(arg) || goja.IsUndefined(arg) {
				n.RemoveAttribute("anchor")
				return goja.Undefined()
			}
			ref := js.unwrapNode(arg)
			if ref == nil || ref.Type() != html.ElementNode {
				panic(vm.NewTypeError("anchorElement must be an Element"))
			}
			n.SetAttr("anchor", ref.Attr("id"))
			return goja.Undefined()
		}), goja.FLAG_TRUE, goja.FLAG_TRUE)

	elementProto.Set("getAttributeNS", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil {
			panic(vm.NewTypeError("Value of 'this' is not an Element"))
		}
		ns := ""
		if arg := call.Argument(0); !goja.IsNull(arg) && !goja.IsUndefined(arg) {
			ns = arg.String()
		}
		name := call.Argument(1).String()
		if val, ok := n.AttributeNS(ns, name); ok {
			return vm.ToValue(val)
		}
		return goja.Null()
	})

	elementProto.Set("getAttributeNames", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil {
			panic(vm.NewTypeError("Value of 'this' is not an Element"))
		}
		arr := vm.NewArray()
		for i, a := range n.DomSubtree.Attr {
			arr.Set(strconv.Itoa(i), a.Key)
		}
		arr.Set("length", len(n.DomSubtree.Attr))
		return arr
	})

	elementProto.Set("setAttributeNS", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil {
			panic(vm.NewTypeError("Value of 'this' is not an Element"))
		}
		nsVal := call.Argument(0)
		ns := ""
		if !goja.IsNull(nsVal) && !goja.IsUndefined(nsVal) {
			ns = nsVal.String()
		}
		name := call.Argument(1).String()
		val := call.Argument(2).String()
		ns, prefix, localName := js.validateAndExtractNamespaceAndQName(ns, name, true)
		_ = prefix
		_ = localName
		n.SetAttrNS(ns, name, val)
		js.handleElementAttributeMutation(n, name)
		return goja.Undefined()
	})

	elementProto.Set("removeAttributeNS", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil {
			panic(vm.NewTypeError("Value of 'this' is not an Element"))
		}
		ns := ""
		if arg := call.Argument(0); !goja.IsNull(arg) && !goja.IsUndefined(arg) {
			ns = arg.String()
		}
		name := call.Argument(1).String()
		localName := name
		if ns != "" {
			_, localName = splitQualifiedName(name)
		}
		if !n.HasAttributeNS(ns, localName) {
			return goja.Undefined()
		}
		idx := findAttrNS(n, ns, localName)
		if idx >= 0 {
			a := n.DomSubtree.Attr[idx]
			js.detachAttr(n, a.Namespace, a.Key)
		}
		js.setPendingAttributeNS(n, localName, ns)
		n.RemoveAttributeNS(ns, name)
		js.handleElementAttributeMutation(n, name)
		return goja.Undefined()
	})

	elementProto.Set("hasAttributeNS", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil {
			panic(vm.NewTypeError("Value of 'this' is not an Element"))
		}
		ns := ""
		if arg := call.Argument(0); !goja.IsNull(arg) && !goja.IsUndefined(arg) {
			ns = arg.String()
		}
		name := call.Argument(1).String()
		return vm.ToValue(n.HasAttributeNS(ns, name))
	})

	attrParts := func(v goja.Value) (*goja.Object, string, string, *nodes.Node, bool) {
		if v == nil || goja.IsUndefined(v) || goja.IsNull(v) {
			return nil, "", "", nil, false
		}
		obj := v.ToObject(vm)
		marker := obj.Get("__isAttr")
		if marker == nil || goja.IsUndefined(marker) || !marker.ToBoolean() {
			return nil, "", "", nil, false
		}
		ns := ""
		if nsv := obj.Get("__attrNamespace"); nsv != nil && !goja.IsUndefined(nsv) && !goja.IsNull(nsv) {
			ns = nsv.String()
		}
		key := obj.Get("__attrKey").String()
		return obj, ns, key, js.unwrapNode(v), true
	}

	elementProto.Set("getAttributeNode", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil {
			panic(vm.NewTypeError("Value of 'this' is not an Element"))
		}
		name := call.Argument(0).String()
		if js.isHTMLElementNode(n) && js.isHTMLDocument(n.OwnerDocument()) {
			name = asciiLower(name)
		}
		if idx := js.findAttributeIndex(n, name); idx >= 0 {
			return js.wrapAttr(n.DomSubtree.Attr[idx], n)
		}
		return goja.Null()
	})
	elementProto.Set("getAttributeNodeNS", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil {
			panic(vm.NewTypeError("Value of 'this' is not an Element"))
		}
		ns := ""
		if arg := call.Argument(0); !goja.IsNull(arg) && !goja.IsUndefined(arg) {
			ns = arg.String()
		}
		local := call.Argument(1).String()
		if idx := findAttrNS(n, ns, local); idx >= 0 {
			return js.wrapAttr(n.DomSubtree.Attr[idx], n)
		}
		return goja.Null()
	})
	setAttrNode := func(call goja.FunctionCall, byNS bool) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil {
			panic(vm.NewTypeError("Value of 'this' is not an Element"))
		}
		obj, ns, key, owner, ok := attrParts(call.Argument(0))
		if !ok {
			panic(vm.NewTypeError("Argument 1 is not an Attr node"))
		}
		val := obj.Get("value").String()
		if owner != nil && owner != n {
			js.throwDOMException("InUseAttributeError", "The attribute is already in use")
		}
		local := localNameForKey(key)
		existing := findAttrNS(n, ns, local)
		var oldVal goja.Value = goja.Null()
		if existing >= 0 {
			oldAttr := n.DomSubtree.Attr[existing]
			if owner == n && oldAttr.Key == key && oldAttr.Namespace == ns {
				return obj
			}
			oldObj := js.wrapAttr(oldAttr, n)
			oldObj.Set("__attrValue", vm.ToValue(oldAttr.Val))
			js.detachAttr(n, oldAttr.Namespace, oldAttr.Key)
			oldVal = oldObj
			old := n.DomSubtree.Attr[existing].Val
			n.NotifyAttributeChange(key, old)
			n.DomSubtree.Attr[existing] = html.Attribute{Namespace: ns, Key: key, Val: val}
		} else {
			n.DomSubtree.Attr = append(n.DomSubtree.Attr, html.Attribute{Namespace: ns, Key: key, Val: val})
		}
		obj.Set("__node", vm.ToValue(n))
		obj.Set("__attrValue", vm.ToValue(val))
		js.attachAttrWrapper(n, ns, key, obj)
		js.handleElementAttributeMutation(n, key)
		js.markDirty()
		return oldVal
	}
	elementProto.Set("setAttributeNode", func(call goja.FunctionCall) goja.Value {
		return setAttrNode(call, false)
	})
	elementProto.Set("setAttributeNodeNS", func(call goja.FunctionCall) goja.Value {
		return setAttrNode(call, true)
	})
	elementProto.Set("removeAttributeNode", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil {
			panic(vm.NewTypeError("Value of 'this' is not an Element"))
		}
		obj, ns, key, _, ok := attrParts(call.Argument(0))
		if !ok {
			panic(vm.NewTypeError("Argument 1 is not an Attr node"))
		}
		local := localNameForKey(key)
		idx := findAttrNS(n, ns, local)
		if idx < 0 {
			js.throwDOMException("NotFoundError", "The attribute is not present")
		}
		a := n.DomSubtree.Attr[idx]
		n.NotifyAttributeChange(a.Key, a.Val)
		n.DomSubtree.Attr = append(n.DomSubtree.Attr[:idx], n.DomSubtree.Attr[idx+1:]...)
		js.detachAttr(n, a.Namespace, a.Key)
		obj.Set("__attrValue", vm.ToValue(a.Val))
		js.handleElementAttributeMutation(n, a.Key)
		js.markDirty()
		return obj
	})

	elementProto.DefineAccessorProperty("tagName",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n != nil {
				return vm.ToValue(js.nodeTagName(n))
			}
			return goja.Null()
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	elementProto.DefineAccessorProperty("localName",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n != nil {
				localName := n.Data()
				if parts := strings.SplitN(localName, ":", 3); len(parts) >= 2 {
					localName = parts[1]
				}

				return vm.ToValue(localName)
			}
			return goja.Null()
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	elementProto.DefineAccessorProperty("id",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n != nil {
				return vm.ToValue(n.Attr("id"))
			}
			return vm.ToValue("")
		}),
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n != nil {
				n.SetAttr("id", js.domString(call.Argument(0)))
				js.handleElementAttributeMutation(n, "id")
			}
			return goja.Undefined()
		}),
		goja.FLAG_TRUE, goja.FLAG_TRUE)

	elementProto.DefineAccessorProperty("className",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n != nil {
				return vm.ToValue(n.Attr("class"))
			}
			return vm.ToValue("")
		}),
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n != nil {
				n.SetAttr("class", call.Argument(0).String())
				js.handleElementAttributeMutation(n, "class")
			}
			return goja.Undefined()
		}),
		goja.FLAG_TRUE, goja.FLAG_TRUE)

	elementProto.Set("removeAttribute", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil {
			panic(vm.NewTypeError("Value of 'this' is not an Element"))
		}
		name := call.Argument(0).String()
		if js.isHTMLElementNode(n) && js.isHTMLDocument(n.OwnerDocument()) {
			name = asciiLower(name)
		}
		idx := js.findAttributeIndex(n, name)
		if idx < 0 {
			return goja.Undefined()
		}
		a := n.DomSubtree.Attr[idx]
		n.NotifyAttributeChange(a.Key, a.Val)
		n.DomSubtree.Attr = append(n.DomSubtree.Attr[:idx], n.DomSubtree.Attr[idx+1:]...)
		js.detachAttr(n, a.Namespace, a.Key)
		js.handleElementAttributeMutation(n, name)
		js.markDirty()
		return goja.Undefined()
	})

	elementProto.Set("hasAttribute", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil {
			panic(vm.NewTypeError("Value of 'this' is not an Element"))
		}
		name := call.Argument(0).String()
		if js.isHTMLElementNode(n) && js.isHTMLDocument(n.OwnerDocument()) {
			name = asciiLower(name)
		}
		return vm.ToValue(js.findAttributeIndex(n, name) >= 0)
	})
	elementProto.DefineAccessorProperty("attributes",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n != nil {
				return js.wrapNamedNodeMap(n)
			}
			return goja.Null()
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	elementProto.Set("focus", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil || js.isDisabledFocusableElement(n) {
			return goja.Undefined()
		}
		if n.ShadowRootNode != nil && n.ShadowRootNode.ShadowDelegatesFocus {
			if js.focusedNode != nil && js.nodeInShadowTree(js.focusedNode, n.ShadowRootNode) {
				return goja.Undefined()
			}
			if target := js.firstFocusableInShadow(n.ShadowRootNode); target != nil {
				js.setFocusedNode(target)
			}
			return goja.Undefined()
		}
		if !js.isFocusable(n) {
			return goja.Undefined()
		}
		js.setFocusedNode(n)
		js.scrollElementIntoView(n)
		return goja.Undefined()
	})
	elementProto.Set("showPopover", func(call goja.FunctionCall) goja.Value {
		js.showPopover(js.unwrapNode(call.This))
		return goja.Undefined()
	})
	elementProto.Set("hidePopover", func(call goja.FunctionCall) goja.Value {
		js.hidePopover(js.unwrapNode(call.This))
		return goja.Undefined()
	})
	elementProto.Set("togglePopover", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n != nil && js.popoverOpen[n] {
			js.hidePopover(n)
			return vm.ToValue(false)
		}
		js.showPopover(n)
		return vm.ToValue(n != nil && js.popoverOpen[n])
	})
	elementProto.Set("blur", func(call goja.FunctionCall) goja.Value {
		js.clearFocusedNode(js.unwrapNode(call.This))
		return goja.Undefined()
	})

	elementProto.Set("setAttribute", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil {
			panic(vm.NewTypeError("Value of 'this' is not an Element"))
		}
		name := call.Argument(0).String()
		if !js.isValidAttributeName(name) {
			js.throwDOMException("InvalidCharacterError", "Invalid attribute name")
		}
		val := js.domString(call.Argument(1))
		if js.isHTMLElementNode(n) && js.isHTMLDocument(n.OwnerDocument()) {
			name = asciiLower(name)
		}
		if idx := js.findAttributeIndex(n, name); idx >= 0 {
			a := n.DomSubtree.Attr[idx]
			n.NotifyAttributeChange(a.Key, a.Val)
			n.DomSubtree.Attr[idx].Val = val
		} else {
			n.SetAttrNS("", name, val)
		}
		js.handleElementAttributeMutation(n, name)
		js.markDirty()
		return goja.Undefined()
	})

	elementProto.Set("toggleAttribute", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil {
			panic(vm.NewTypeError("Value of 'this' is not an Element"))
		}
		if len(call.Arguments) == 0 {
			panic(vm.NewTypeError("Failed to execute 'toggleAttribute' on 'Element': 1 argument required"))
		}
		name := call.Argument(0).String()
		if !js.isValidAttributeName(name) {
			js.throwDOMException("InvalidCharacterError", "Invalid attribute name")
		}
		if js.isHTMLElementNode(n) && js.isHTMLDocument(n.OwnerDocument()) {
			name = asciiLower(name)
		}

		attrIdx := js.findAttributeIndex(n, name)

		if len(call.Arguments) > 1 {
			force := call.Argument(1).ToBoolean()
			if attrIdx >= 0 {
				if !force {
					a := n.DomSubtree.Attr[attrIdx]
					n.NotifyAttributeChange(a.Key, a.Val)
					n.DomSubtree.Attr = append(n.DomSubtree.Attr[:attrIdx], n.DomSubtree.Attr[attrIdx+1:]...)
					js.detachAttr(n, a.Namespace, a.Key)
					js.handleElementAttributeMutation(n, name)
					js.markDirty()
					return vm.ToValue(false)
				}
				return vm.ToValue(true)
			} else {
				if !force {
					return vm.ToValue(false)
				}
				n.SetAttr(name, "")
				js.handleElementAttributeMutation(n, name)
				js.markDirty()
				return vm.ToValue(true)
			}
		}

		if attrIdx >= 0 {
			a := n.DomSubtree.Attr[attrIdx]
			n.NotifyAttributeChange(a.Key, a.Val)
			n.DomSubtree.Attr = append(n.DomSubtree.Attr[:attrIdx], n.DomSubtree.Attr[attrIdx+1:]...)
			js.detachAttr(n, a.Namespace, a.Key)
			js.handleElementAttributeMutation(n, name)
			js.markDirty()
			return vm.ToValue(false)
		}
		n.SetAttrNS("", name, "")
		js.handleElementAttributeMutation(n, name)
		js.markDirty()
		return vm.ToValue(true)
	})

	if js.elementRendered == nil {
		js.elementRendered = func(n *nodes.Node) bool {
			if js.stylesDirty || (n != nil && n.Map.Declarations == nil) {
				js.refreshDocumentStyles()
				js.stylesDirty = false
			}
			if p := n.ParentNode(); p != nil && p.ShadowRootNode != nil {
				// Light children of a shadow host render only when assigned to
				// a slot that is itself rendered.
				slot := assignedSlotOf(n)
				if slot == nil {
					return false
				}
				return js.elementRendered(slot)
			}
			for cur := n; cur != nil; cur = cur.ParentNode() {
				if cur.NonRendered || cur.HasAttr("hidden") {
					return false
				}
				if cur.Type() == html.ElementNode {
					if strings.EqualFold(strings.TrimSpace(cur.Css("display")), "none") {
						return false
					}
				}
				if cur.Type() == html.DocumentNode {
					break
				}
			}
			return true
		}
	}

	elementProto.Set("getBoundingClientRect", func(call goja.FunctionCall) goja.Value {
		js.ensureLayout()
		n := js.unwrapNode(call.This)
		if n == nil {
			panic(vm.NewTypeError("Value of 'this' is not an Element"))
		}
		r := js.viewportRect(n)
		if !js.elementRendered(n) {
			r = image.Rectangle{}
		}
		if r != (image.Rectangle{}) && isReplacedElementTag(n.Data()) {
			if w, h, ok := replacedBoundingSize(n); ok {
				r = image.Rect(r.Min.X, r.Min.Y, r.Min.X+int(math.Round(w)), r.Min.Y+int(math.Round(h)))
			}
		}

		return js.wrapDOMRect(float64(r.Min.X), float64(r.Min.Y), float64(r.Dx()), float64(r.Dy()))
	})

	elementProto.Set("getClientRects", func(call goja.FunctionCall) goja.Value {
		js.ensureLayout()
		n := js.unwrapNode(call.This)
		if n == nil {
			panic(vm.NewTypeError("Value of 'this' is not an Element"))
		}
		r := js.viewportRect(n)
		if !js.elementRendered(n) {
			r = image.Rectangle{}
		}
		if r == (image.Rectangle{}) {
			return vm.ToValue([]goja.Value{})
		}
		if isReplacedElementTag(n.Data()) {
			if w, h, ok := replacedBoundingSize(n); ok {
				r = image.Rect(r.Min.X, r.Min.Y, r.Min.X+int(math.Round(w)), r.Min.Y+int(math.Round(h)))
			}
		}
		base := r
		if raw := n.Rectangular.Rect(); len(n.LayoutFragments) > 1 && r != (image.Rectangle{}) {
			rects := make([]goja.Value, 0, len(n.LayoutFragments))
			var last image.Rectangle
			haveLast := false
			for _, f := range n.LayoutFragments {
				if f.Dx() == 0 && f.Dy() == 0 {
					continue
				}
				fr := f.Add(base.Min.Sub(raw.Min))
				if fr.Dx() == 0 && haveLast && last.Dx() == 0 && last.Min.X == fr.Min.X {
					// Merge consecutive empty line fragments at the same
					// inline position into a single client rect.
					last = last.Union(fr)
					rects[len(rects)-1] = js.wrapDOMRect(float64(last.Min.X), float64(last.Min.Y), float64(last.Dx()), float64(last.Dy()))
					continue
				}
				last = fr
				haveLast = true
				rects = append(rects, js.wrapDOMRect(float64(fr.Min.X), float64(fr.Min.Y), float64(fr.Dx()), float64(fr.Dy())))
			}
			if len(rects) > 0 {
				return vm.ToValue(rects)
			}
		}
		return vm.ToValue([]goja.Value{js.wrapDOMRect(float64(r.Min.X), float64(r.Min.Y), float64(r.Dx()), float64(r.Dy()))})
	})

	elementProto.Set("getAttribute", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil {
			panic(vm.NewTypeError("Value of 'this' is not an Element"))
		}
		name := call.Argument(0).String()
		if js.isHTMLElementNode(n) && js.isHTMLDocument(n.OwnerDocument()) {
			name = asciiLower(name)
		}
		if idx := js.findAttributeIndex(n, name); idx >= 0 {
			return vm.ToValue(n.DomSubtree.Attr[idx].Val)
		}
		return goja.Null()
	})

	elementProto.DefineAccessorProperty("innerHTML",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n != nil {
				s, _ := n.InnerHTML()
				return vm.ToValue(s)
			}
			return vm.ToValue("")
		}),
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n == nil {
				return goja.Undefined()
			}
			arg := call.Argument(0)
			var val string
			if goja.IsNull(arg) {
				val = ""
			} else if goja.IsUndefined(arg) {
				val = "undefined"
			} else {
				val = arg.ToString().String()
			}
			old := append([]*nodes.Node(nil), n.Children...)
			js.suppressMutationObservers()
			js.withScriptExecutionSuppressed(func() {
				n.SetInnerHTML(val)
				js.disableScripts(n)
				js.markDirty()
			})
			js.unsuppressMutationObservers()
			added := append([]*nodes.Node(nil), n.Children...)
			js.queueChildListRecord(n, added, old, nil, nil)
			srs := js.applyDeclarativeShadowRoots(n)
			js.applyPartialUpdates(n)
			for _, sr := range srs {
				js.applyPartialUpdates(sr)
			}
			return goja.Undefined()
		}),
		goja.FLAG_TRUE, goja.FLAG_TRUE)

	elementProto.Set("setHTMLUnsafe", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n != nil {
			js.setHTMLUnsafeNode(n, call.Argument(0).String())
		}
		return goja.Undefined()
	})

	elementProto.Set("streamHTMLUnsafe", func(call goja.FunctionCall) goja.Value {
		return js.newHTMLStream(call, false)
	})
	elementProto.Set("streamAppendHTMLUnsafe", func(call goja.FunctionCall) goja.Value {
		return js.newHTMLStream(call, true)
	})

	elementProto.Set("getElementsByTagName", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil {
			panic(vm.NewTypeError("Value of 'this' is not an Element"))
		}
		tag := call.Argument(0).String()
		return js.wrapLiveHTMLCollection(n, func(c *nodes.Node) bool {
			return js.matchesTagName(c, tag)
		}, true)
	})

	elementProto.Set("getElementsByTagNameNS", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil {
			panic(vm.NewTypeError("Value of 'this' is not an Element"))
		}
		ns := call.Argument(0).String()
		localName := call.Argument(1).String()
		return js.wrapLiveHTMLCollection(n, func(c *nodes.Node) bool {
			return js.matchesTagNameNS(c, ns, localName)
		}, true)
	})

	elementProto.Set("getElementsByClassName", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil {
			panic(vm.NewTypeError("Value of 'this' is not an Element"))
		}
		classes := splitASCIISpaceSeparatedTokens(call.Argument(0).String())
		if len(classes) == 0 {
			return js.wrapLiveHTMLCollection(n, func(c *nodes.Node) bool {
				return false
			}, true)
		}
		return js.wrapLiveHTMLCollection(n, func(c *nodes.Node) bool {
			if c.Type() != html.ElementNode {
				return false
			}
			for _, cls := range classes {
				if !c.HasClass(cls) {
					return false
				}
			}
			return true
		}, true)
	})

	elementProto.Set("matches", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil {
			panic(vm.NewTypeError("Value of 'this' is not an Element"))
		}
		sel := call.Argument(0).String()
		if res, handled := js.matchDirectionSelector(n, sel); handled {
			return vm.ToValue(res)
		}
		if sel == ":invalid" {
			return vm.ToValue(js.elementInvalid(n))
		}
		if sel == ":valid" {
			return vm.ToValue(js.elementValid(n))
		}
		if sel == ":read-only" {
			return vm.ToValue(js.elementReadOnly(n))
		}
		if sel == ":read-write" {
			return vm.ToValue(!js.elementReadOnly(n) && (strings.EqualFold(n.Data(), "input") || strings.EqualFold(n.Data(), "textarea")))
		}
		if sel == ":modal" {
			js.mu.Lock()
			modal := js.modalDialogs[n] && strings.EqualFold(n.Data(), "dialog") && n.HasAttr("open")
			js.mu.Unlock()
			return vm.ToValue(modal)
		}
		if sel == ":fullscreen" {
			js.mu.Lock()
			fs := js.fullscreenElement == n
			js.mu.Unlock()
			return vm.ToValue(fs)
		}
		res, err := n.Matches(sel)
		if err != nil {
			return vm.ToValue(false)
		}
		return vm.ToValue(res)
	})

	elementProto.Set("closest", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil {
			panic(vm.NewTypeError("Value of 'this' is not an Element"))
		}
		sel := call.Argument(0).String()
		for curr := n; curr != nil; curr = curr.ParentNode() {
			if curr.Type() != html.ElementNode {
				continue
			}
			if ok, _ := curr.Matches(sel); ok {
				return js.wrapNode(curr)
			}
		}
		return goja.Null()
	})

	elementProto.Set("hasAttributes", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil {
			panic(vm.NewTypeError("Value of 'this' is not an Element"))
		}
		return vm.ToValue(len(n.DomSubtree.Attr) > 0)
	})

	elementProto.Set("scrollIntoView", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n != nil {
			log.Infof("JS: scrollIntoView called for element: %v", n.Data())
		}
		return goja.Undefined()
	})

	elementProto.Set("querySelector", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil {
			panic(vm.NewTypeError("Value of 'this' is not a Node"))
		}
		sel := call.Argument(0).String()
		ns, err := js.queryAllFor(n, sel)
		if err != nil || len(ns) == 0 {
			return goja.Null()
		}
		return js.wrapNode(ns[0])
	})

	elementProto.Set("querySelectorAll", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil {
			panic(vm.NewTypeError("Value of 'this' is not a Node"))
		}
		sel := call.Argument(0).String()
		ns, err := js.queryAllFor(n, sel)
		if err != nil {
			return js.wrapNodeList(nil)
		}
		return js.wrapNodeList(ns)
	})

	matches := func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil {
			return vm.ToValue(false)
		}
		selStr := call.Argument(0).String()
		if res, handled := js.matchDirectionSelector(n, selStr); handled {
			return vm.ToValue(res)
		}
		if selStr == ":invalid" {
			return vm.ToValue(js.elementInvalid(n))
		}
		if selStr == ":valid" {
			return vm.ToValue(js.elementValid(n))
		}
		if selStr == ":read-only" {
			return vm.ToValue(js.elementReadOnly(n))
		}
		if selStr == ":read-write" {
			return vm.ToValue(!js.elementReadOnly(n) && (strings.EqualFold(n.Data(), "input") || strings.EqualFold(n.Data(), "textarea")))
		}
		if selStr == ":modal" {
			js.mu.Lock()
			modal := js.modalDialogs[n] && strings.EqualFold(n.Data(), "dialog") && n.HasAttr("open")
			js.mu.Unlock()
			return vm.ToValue(modal)
		}
		if selStr == ":fullscreen" {
			js.mu.Lock()
			fs := js.fullscreenElement == n
			js.mu.Unlock()
			return vm.ToValue(fs)
		}
		prepared, cleanup := js.prepareDynamicSelector(n, selStr)
		match, err := n.MatchesWithScope(prepared, n)
		cleanup()
		if err != nil {
			js.throwDOMException("SyntaxError", "Invalid selector: "+selStr)
		}
		return vm.ToValue(match)
	}
	elementProto.Set("matches", matches)
	elementProto.Set("webkitMatchesSelector", matches)

	elementProto.Set("closest", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil {
			panic(vm.NewTypeError("Value of 'this' is not an Element"))
		}
		sel := call.Argument(0).String()
		for curr := n; curr != nil; curr = curr.ParentNode() {
			if curr.Type() == html.ElementNode {
				if sel == ":invalid" {
					if js.elementInvalid(curr) {
						return js.wrapNode(curr)
					}
					continue
				}
				if sel == ":valid" {
					if js.elementValid(curr) {
						return js.wrapNode(curr)
					}
					continue
				}
				prepared, cleanup := js.prepareDynamicSelector(curr, sel)
				match, _ := curr.MatchesWithScope(prepared, n)
				cleanup()
				if match {
					return js.wrapNode(curr)
				}
			}
		}
		return goja.Null()
	})

	elementProto.Set("attachShadow", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil && js.constructingNode != nil {
			// Custom element constructors run before the wrapper is bound to
			// the element; resolve the element being upgraded.
			n = js.constructingNode
			if obj, ok := call.This.(*goja.Object); ok {
				obj.Set("__node", js.wrapNode(n))
			}
		}
		if n == nil {
			panic(vm.NewTypeError("Value of 'this' is not an Element"))
		}
		if n.ShadowRootNode != nil {
			js.throwDOMException("NotSupportedError", "Shadow root cannot be created on a host which already hosts a shadow tree")
		}
		mode := ""
		delegatesFocus := false
		clonable := false
		serializable := false
		slotAssignment := "named"
		if opt := call.Argument(0); opt != nil && !goja.IsUndefined(opt) && !goja.IsNull(opt) {
			obj := opt.ToObject(vm)
			if v := obj.Get("mode"); v != nil && !goja.IsUndefined(v) && !goja.IsNull(v) {
				mode = strings.ToLower(v.String())
			}
			if v := obj.Get("delegatesFocus"); v != nil && !goja.IsUndefined(v) {
				delegatesFocus = v.ToBoolean()
			}
			if v := obj.Get("slotAssignment"); v != nil && !goja.IsUndefined(v) && !goja.IsNull(v) {
				slotAssignment = strings.ToLower(v.String())
			}
			if v := obj.Get("clonable"); v != nil && !goja.IsUndefined(v) {
				clonable = v.ToBoolean()
			}
			if v := obj.Get("serializable"); v != nil && !goja.IsUndefined(v) {
				serializable = v.ToBoolean()
			}
		}
		if mode != "open" && mode != "closed" {
			panic(vm.NewTypeError("attachShadow: mode must be 'open' or 'closed'"))
		}
		sr := &nodes.Node{
			DomSubtree: &html.Node{
				Type: html.NodeType(11), // DocumentFragment used as ShadowRoot
				Data: "#shadow-root",
			},
			Wrappable:              true,
			Owner:                  n.OwnerDocument(),
			ShadowHost:             n,
			ShadowRootMode:         mode,
			ShadowDelegatesFocus:   delegatesFocus,
			ShadowSlotAssignment:   slotAssignment,
			ShadowRootClonable:     clonable,
			ShadowRootSerializable: serializable,
		}
		sr.Map = style.Map{Declarations: make(map[string]style.Declaration)}
		sr.Map.DomTree = sr
		n.ShadowRootNode = sr
		js.registerShadowRoot(sr)
		return js.wrapNode(sr)
	})
	elementProto.DefineAccessorProperty("shadowRoot",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n == nil || n.ShadowRootNode == nil || n.ShadowRootNode.ShadowRootMode != "open" {
				return goja.Null()
			}
			return js.wrapNode(n.ShadowRootNode)
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)
	elementProto.DefineAccessorProperty("assignedSlot",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n == nil {
				return goja.Null()
			}
			host := n.ParentNode()
			if host == nil || host.ShadowRootNode == nil {
				return goja.Null()
			}
			name := n.Attr("slot")
			var find func(*nodes.Node) *nodes.Node
			find = func(parent *nodes.Node) *nodes.Node {
				for _, c := range parent.Children {
					if c.Type() == html.ElementNode && strings.EqualFold(c.Data(), "slot") && c.Attr("name") == name {
						return c
					}
					if found := find(c); found != nil {
						return found
					}
				}
				return nil
			}
			if slot := find(host.ShadowRootNode); slot != nil {
				return js.wrapNode(slot)
			}
			return goja.Null()
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	elementProto.Set("setPointerCapture", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil {
			panic(vm.NewTypeError("Value of 'this' is not an Element"))
		}
		id := call.Argument(0).ToInteger()
		js.mu.Lock()
		if js.pointerCapture == nil {
			js.pointerCapture = make(map[int64]*nodes.Node)
		}
		js.pointerCapture[id] = n
		js.mu.Unlock()
		return goja.Undefined()
	})
	elementProto.Set("releasePointerCapture", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		id := call.Argument(0).ToInteger()
		js.mu.Lock()
		if js.pointerCapture[id] == n {
			delete(js.pointerCapture, id)
		}
		js.mu.Unlock()
		return goja.Undefined()
	})
	elementProto.Set("hasPointerCapture", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		id := call.Argument(0).ToInteger()
		js.mu.Lock()
		held := js.pointerCapture[id] == n
		js.mu.Unlock()
		return vm.ToValue(held)
	})
	elementProto.Set("requestFullscreen", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil {
			panic(vm.NewTypeError("Value of 'this' is not an Element"))
		}
		js.mu.Lock()
		js.fullscreenElement = n
		js.mu.Unlock()
		promise, resolve, _ := vm.NewPromise()
		js.QueueJob(func() {
			js.fireFullscreenChange()
			resolve(goja.Undefined())
		})
		return vm.ToValue(promise)
	})
	js.initAnimationSupport(elementProto)
	elementProto.Set("computedStyleMap", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		obj := js.Runtime.NewObject()
		obj.Set("get", func(call goja.FunctionCall) goja.Value {
			prop := strings.ToLower(strings.TrimSpace(call.Argument(0).String()))
			if n == nil {
				return goja.Undefined()
			}
			val := inheritedSystemColor(n, prop)
			if val == "" {
				if raw := n.Map.RawCss(prop); strings.Contains(strings.ToLower(raw), "calc-size(") {
					if canon := style.CanonicalizeTypedOMCalcSize(&n.Map, prop, raw); canon != "" {
						val = canon
					}
				}
				if val == "" && strings.HasPrefix(prop, "--") {
					val = n.Map.ComputedCustomProperty(prop)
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
			}
			if style.IsColorProperty(prop) || prop == "box-shadow" || prop == "text-shadow" || prop == "fill" || prop == "stroke" {
				val = style.ResolveSystemColorsInValue(val, effectiveDarkScheme(n))
			}
			if strings.HasSuffix(val, "px") {
				if f, err := strconv.ParseFloat(strings.TrimSuffix(val, "px"), 64); err == nil {
					return js.wrapCSSUnitValue(f, "px")
				}
			}
			return js.Runtime.ToValue(val)
		})
		return obj
	})
	js.addParentNodeMethods(elementProto)

	elementProto.Set("click", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil {
			return goja.Undefined()
		}
		if js.elementDisabled(n) {
			return goja.Undefined()
		}
		// Dispatch 'click' event
		eventCtor, _ := goja.AssertConstructor(vm.Get("MouseEvent"))
		ev, _ := eventCtor(nil, vm.ToValue("click"), vm.ToValue(map[string]any{"bubbles": true, "cancelable": true}))
		js.dispatchEventJS(goja.FunctionCall{This: call.This, Arguments: []goja.Value{ev}})
		return goja.Undefined()
	})

	elementProto.Set("insertAdjacentHTML", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil {
			panic(vm.NewTypeError("Value of 'this' is not an Element"))
		}
		position := toASCIILower(call.Argument(0).String())
		text := call.Argument(1).String()

		var context *nodes.Node
		switch position {
		case "beforebegin", "afterend":
			context = n.ParentNode()
			if context == nil || context.Type() == html.DocumentNode {
				js.throwDOMException("NoModificationAllowedError", "Cannot insert before or after this node")
				return goja.Undefined()
			}
		case "afterbegin", "beforeend":
			context = n
		default:
			js.throwDOMException("SyntaxError", "Invalid position: "+position)
			return goja.Undefined()
		}

		contextElement := context.DomSubtree
		if contextElement != nil && contextElement.Type == html.ElementNode && strings.EqualFold(contextElement.Data, "html") {
			// Spec: If context element is html, use body as context element for fragment parsing
			found := context.Find("body")
			if found != nil {
				contextElement = found.DomSubtree
			} else {
				contextElement = &html.Node{
					Type:     html.ElementNode,
					Data:     "body",
					DataAtom: atom.Lookup([]byte("body")),
				}
			}
		}

		parseContext := cleanParseContext(contextElement)
		nodes_parsed, err := html.ParseFragment(strings.NewReader(text), parseContext)
		if err != nil {
			return goja.Undefined()
		}

		js.withScriptExecutionSuppressed(func() {
			switch position {
			case "beforebegin":
				for _, np := range nodes_parsed {
					newNode := nodes.FromHTML(np)
					js.disableScripts(newNode)
					n.ParentNode().InsertBefore(newNode, n)
				}
			case "afterbegin":
				// Insert in reverse order to maintain correct final order at the beginning
				for i := len(nodes_parsed) - 1; i >= 0; i-- {
					newNode := nodes.FromHTML(nodes_parsed[i])
					js.disableScripts(newNode)
					if n.FirstChild() == nil {
						n.AppendChild(newNode)
					} else {
						n.InsertBefore(newNode, n.FirstChild())
					}
				}
			case "beforeend":
				for _, np := range nodes_parsed {
					newNode := nodes.FromHTML(np)
					js.disableScripts(newNode)
					n.AppendChild(newNode)
				}
			case "afterend":
				// Insert after n, one by one. To maintain order [A, B],
				// we should either insert B then A, or keep track of the last inserted node.
				// Let's insert A after n, then B after A.
				last := n
				for _, np := range nodes_parsed {
					newNode := nodes.FromHTML(np)
					js.disableScripts(newNode)
					if last.NextSibling() == nil {
						last.ParentNode().AppendChild(newNode)
					} else {
						last.ParentNode().InsertBefore(newNode, last.NextSibling())
					}
					last = newNode
				}
			}
		})
		return goja.Undefined()
	})

	elementProto.Set("insertAdjacentElement", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil {
			panic(vm.NewTypeError("Value of 'this' is not an Element"))
		}
		position := toASCIILower(call.Argument(0).String())
		newElem := js.unwrapNode(call.Argument(1))
		if newElem == nil {
			return goja.Null()
		}

		inserted := false
		switch position {
		case "beforebegin":
			if n.ParentNode() != nil {
				if n.ParentNode().Type() == html.DocumentNode {
					js.throwDOMException("HierarchyRequestError", "Cannot insert before this node (Document)")
					return goja.Null()
				}
				n.ParentNode().InsertBefore(newElem, n)
				inserted = true
			}
		case "afterbegin":
			if n.FirstChild() == nil {
				n.AppendChild(newElem)
			} else {
				n.InsertBefore(newElem, n.FirstChild())
			}
			inserted = true
		case "beforeend":
			n.AppendChild(newElem)
			inserted = true
		case "afterend":
			if n.ParentNode() != nil {
				if n.ParentNode().Type() == html.DocumentNode {
					js.throwDOMException("HierarchyRequestError", "Cannot insert after this node (Document)")
					return goja.Null()
				}
				if n.NextSibling() == nil {
					n.ParentNode().AppendChild(newElem)
				} else {
					n.ParentNode().InsertBefore(newElem, n.NextSibling())
				}
				inserted = true
			}
		default:
			js.throwDOMException("SyntaxError", "Invalid position: "+position)
			return goja.Null()
		}
		if !inserted {
			return goja.Null()
		}
		return call.Argument(1)
	})

	elementProto.Set("insertAdjacentText", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil {
			panic(vm.NewTypeError("Value of 'this' is not an Element"))
		}
		position := toASCIILower(call.Argument(0).String())
		text := call.Argument(1).String()

		textNode := &nodes.Node{
			DomSubtree: &html.Node{
				Type: html.TextNode,
				Data: text,
			},
			Wrappable: true,
		}

		switch position {
		case "beforebegin":
			if n.ParentNode() != nil {
				if n.ParentNode().Type() == html.DocumentNode {
					js.throwDOMException("HierarchyRequestError", "Cannot insert before this node (Document)")
				} else {
					n.ParentNode().InsertBefore(textNode, n)
				}
			}
		case "afterbegin":
			if n.FirstChild() == nil {
				n.AppendChild(textNode)
			} else {
				n.InsertBefore(textNode, n.FirstChild())
			}
		case "beforeend":
			n.AppendChild(textNode)
		case "afterend":
			if n.ParentNode() != nil {
				if n.ParentNode().Type() == html.DocumentNode {
					js.throwDOMException("HierarchyRequestError", "Cannot insert after this node (Document)")
				} else {
					if n.NextSibling() == nil {
						n.ParentNode().AppendChild(textNode)
					} else {
						n.ParentNode().InsertBefore(textNode, n.NextSibling())
					}
				}
			}
		default:
			js.throwDOMException("SyntaxError", "Invalid position: "+position)
		}
		return goja.Undefined()
	})
}

func (js *JS) initHTMLElementPrototype(createProto func(string, *goja.Object) *goja.Object) {
	vm := js.Runtime
	htmlElementProto := createProto("HTMLElement", js.protos["Element"])

	htmlElementProto.DefineAccessorProperty("innerText",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n == nil {
				return vm.ToValue("")
			}
			if isForeignElementNode(n) {
				return goja.Undefined()
			}
			return vm.ToValue(n.RenderedText())
		}),
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n == nil {
				return goja.Undefined()
			}
			arg := call.Argument(0)
			text := arg.String()
			if goja.IsNull(arg) {
				text = ""
			}
			n.SetRenderedText(text)
			return goja.Undefined()
		}),
		goja.FLAG_TRUE, goja.FLAG_TRUE)

	htmlElementProto.DefineAccessorProperty("outerText",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n == nil {
				return vm.ToValue("")
			}
			if isForeignElementNode(n) {
				return goja.Undefined()
			}
			return vm.ToValue(n.RenderedText())
		}),
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n == nil {
				return goja.Undefined()
			}
			arg := call.Argument(0)
			text := arg.String()
			if goja.IsNull(arg) {
				text = ""
			}
			if isForeignElementNode(n) {
				n.SetRenderedText("")
				return goja.Undefined()
			}
			if n.ParentNode() == nil {
				js.throwDOMException("NoModificationAllowedError", "The node has no parent.")
				return goja.Undefined()
			}
			n.SetOuterRenderedText(text)
			return goja.Undefined()
		}),
		goja.FLAG_TRUE, goja.FLAG_TRUE)

	htmlElementProto.DefineAccessorProperty("dataset",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n == nil {
				return goja.Undefined()
			}
			return js.wrapDOMStringMap(n)
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	htmlElementProto.DefineAccessorProperty("style",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			this := call.This.ToObject(vm)
			if cached := this.Get("__style"); cached != nil && !goja.IsUndefined(cached) {
				return cached
			}
			n := js.unwrapNode(call.This)
			if n == nil {
				return goja.Undefined()
			}
			s := js.wrapCSSStyleDeclaration(n, false)
			this.Set("__style", s)
			return s
		}),
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n == nil {
				return goja.Undefined()
			}
			val := call.Argument(0).String()
			if strings.TrimSpace(val) == "" {
				n.RemoveAttribute("style")
			} else {
				n.SetAttr("style", val)
			}
			js.applyInlineStyleToNodeMap(n)
			js.handleElementAttributeMutation(n, "style")
			this := call.This.ToObject(vm)
			this.Set("__style", goja.Undefined())
			js.refreshDocumentStyles()
			return goja.Undefined()
		}), goja.FLAG_TRUE, goja.FLAG_TRUE)

	js.protos["Element"].DefineAccessorProperty("classList",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			this := call.This.ToObject(vm)
			if cached := this.Get("__classList"); cached != nil && !goja.IsUndefined(cached) {
				return cached
			}
			n := js.unwrapNode(call.This)
			if n == nil {
				return goja.Undefined()
			}
			dtl := vm.NewObject()
			dtl.SetPrototype(js.protos["DOMTokenList"])
			dtl.Set("__node", js.wrapNode(n))
			dtl.Set("__attr", "class")
			// Wrap with Proxy for indexed access support
			var result goja.Value = dtl
			if js.domTokenListProxyWrapper != nil {
				result = js.domTokenListProxyWrapper(dtl)
			}
			this.Set("__classList", result)
			return result
		}),
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			// [PutForwards=value]
			n := js.unwrapNode(call.This)
			if n != nil {
				n.SetAttr("class", call.Argument(0).String())
				js.handleElementAttributeMutation(n, "class")
				js.markDirty()
			}
			return goja.Undefined()
		}), goja.FLAG_TRUE, goja.FLAG_TRUE)
	htmlElementProto.DefineAccessorProperty("offsetTop",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			js.ensureLayout()
			n := js.unwrapNode(call.This)
			if n != nil {
				if v, ok := js.anchorPosition(n, "top"); ok {
					return vm.ToValue(v)
				}
				if v, ok := offsetFromParent(n, true); ok {
					return vm.ToValue(v)
				}
				if v, ok := absoluteOffsetPosition(n, true); ok {
					return vm.ToValue(v)
				}
				if v, ok := stretchOffsetTop(n); ok {
					return vm.ToValue(v)
				}
			}
			if n != nil && n.Rectangular != nil {
				return vm.ToValue(n.Rectangular.Rect().Min.Y)
			}
			return vm.ToValue(0)
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)
	htmlElementProto.DefineAccessorProperty("offsetLeft",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			js.ensureLayout()
			n := js.unwrapNode(call.This)
			if n != nil {
				if v, ok := js.anchorPosition(n, "left"); ok {
					return vm.ToValue(v)
				}
				if v, ok := offsetFromParent(n, false); ok {
					return vm.ToValue(v)
				}
				if v, ok := absoluteOffsetPosition(n, false); ok {
					return vm.ToValue(v)
				}
			}
			if n != nil && n.Rectangular != nil {
				return vm.ToValue(n.Rectangular.Rect().Min.X)
			}
			return vm.ToValue(0)
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)
	htmlElementProto.DefineAccessorProperty("offsetWidth",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			js.ensureLayout()
			n := js.unwrapNode(call.This)
			if n == nil || !js.elementRendered(n) {
				return vm.ToValue(0)
			}
			if isReplacedElementTag(n.Data()) && n.Rectangular != nil {
				pos := strings.ToLower(strings.TrimSpace(n.Css("position")))
				if pos == "absolute" || pos == "fixed" {
					r := n.Rectangular.Rect()
					return vm.ToValue(r.Dx() - cssSidePx(n, "margin-left") - cssSidePx(n, "margin-right"))
				}
			}
			if n.Rectangular != nil && (strings.EqualFold(n.Data(), "table") || strings.EqualFold(strings.TrimSpace(n.Css("display")), "table")) {
				r := n.Rectangular.Rect()
				return vm.ToValue(r.Dx() - cssSidePx(n, "margin-left") - cssSidePx(n, "margin-right"))
			}
			if n.Rectangular != nil {
				pos := strings.ToLower(strings.TrimSpace(n.Css("position")))
				if pos == "absolute" || pos == "fixed" {
					ml := strings.ToLower(strings.TrimSpace(n.Map.RawCss("margin-left")))
					mr := strings.ToLower(strings.TrimSpace(n.Map.RawCss("margin-right")))
					if ml == "auto" || mr == "auto" {
						r := n.Rectangular.Rect()
						return vm.ToValue(r.Dx() - cssSidePx(n, "margin-left") - cssSidePx(n, "margin-right"))
					}
				}
			}
			if w, _, ok := elementBoxSize(n); ok {
				return vm.ToValue(w)
			}
			if pos := strings.ToLower(strings.TrimSpace(n.Css("position"))); pos == "absolute" || pos == "fixed" {
				if strings.EqualFold(strings.TrimSpace(n.Css("display")), "table") || isKeywordSize(strings.TrimSpace(n.Css("width"))) {
					if cw, _, ok := intrinsicChildSize(n); ok {
						return vm.ToValue(int(math.Round(cw)) + n.Map.HorizontalPadding() + n.Map.HorizontalBorder())
					}
				}
			}
			if n.Rectangular != nil {
				return vm.ToValue(n.Rectangular.Rect().Dx())
			}
			return vm.ToValue(0)
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)
	htmlElementProto.DefineAccessorProperty("offsetHeight",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			js.ensureLayout()
			n := js.unwrapNode(call.This)
			if n == nil || !js.elementRendered(n) {
				return vm.ToValue(0)
			}
			if isReplacedElementTag(n.Data()) && n.Rectangular != nil {
				pos := strings.ToLower(strings.TrimSpace(n.Css("position")))
				if pos == "absolute" || pos == "fixed" {
					return vm.ToValue(n.Rectangular.Rect().Dy())
				}
			}
			if n.Rectangular != nil {
				pos := strings.ToLower(strings.TrimSpace(n.Css("position")))
				if pos == "absolute" || pos == "fixed" {
					mt := strings.ToLower(strings.TrimSpace(n.Map.RawCss("margin-top")))
					mb := strings.ToLower(strings.TrimSpace(n.Map.RawCss("margin-bottom")))
					if mt == "auto" || mb == "auto" {
						if r := n.Rectangular.Rect(); r.Dy() > 0 {
							return vm.ToValue(r.Dy())
						}
					}
				}
			}
			if n.Rectangular != nil && (strings.EqualFold(n.Data(), "table") || strings.EqualFold(strings.TrimSpace(n.Css("display")), "table")) {
				if r := n.Rectangular.Rect(); r.Dy() > 0 {
					return vm.ToValue(r.Dy())
				}
			}
			hraw := strings.ToLower(strings.TrimSpace(n.Css("height")))
			if isReplacedElementTag(n.Data()) {
				rawW := strings.ToLower(strings.TrimSpace(n.Map.RawCss("width")))
				rawH := strings.ToLower(strings.TrimSpace(n.Map.RawCss("height")))
				zero := func(v string) bool { return v == "0" || v == "0px" || v == "0.0px" }
				minW := strings.ToLower(strings.TrimSpace(n.Map.RawCss("min-width")))
				minH := strings.ToLower(strings.TrimSpace(n.Map.RawCss("min-height")))
				allowWZero := minW == "" || zero(minW)
				allowHZero := minH == "" || zero(minH)
				if (hraw == "" || hraw == "auto") && zero(rawW) && allowWZero {
					return vm.ToValue(0)
				}
				if zero(rawH) && allowHZero {
					return vm.ToValue(0)
				}
			}
			explicitKeyword := hraw == "min-content" || hraw == "max-content" || hraw == "fit-content" ||
				hraw == "stretch" || hraw == "-webkit-fill-available" || hraw == "-moz-available"
			if explicitKeyword {
				if _, h, ok := elementBoxSize(n); ok {
					return vm.ToValue(h)
				}
			}
			if hraw == "" || hraw == "auto" {
				parentFlex := false
				if p := n.ParentNode(); p != nil {
					d := strings.ToLower(strings.TrimSpace(p.Css("display")))
					parentFlex = strings.Contains(d, "flex")
				}
				if n.Rectangular != nil && !parentFlex && hasDirectText(n) && strings.EqualFold(strings.TrimSpace(n.Css("display")), "block") {
					if r := n.Rectangular.Rect(); r.Dy() > 0 {
						return vm.ToValue(r.Dy())
					}
				}
			}
			if _, h, ok := elementBoxSize(n); ok && h > 0 {
				return vm.ToValue(h)
			}
			if n.Rectangular != nil {
				if r := n.Rectangular.Rect(); r.Dy() > 0 {
					return vm.ToValue(r.Dy())
				}
			}
			if _, h, ok := elementBoxSize(n); ok {
				return vm.ToValue(h)
			}
			return vm.ToValue(0)
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	// clientWidth/Height (excludes borders/scrollbars)
	// For now, same as offsetWidth/Height as we don't track borders separately in nodes.Node easily yet
	htmlElementProto.DefineAccessorProperty("clientWidth",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			js.ensureLayout()
			n := js.unwrapNode(call.This)
			if n != nil && n.Type() == html.ElementNode && strings.EqualFold(n.Data(), "html") {
				if n.Map.ViewportWidth > 0 {
					return vm.ToValue(n.Map.ViewportWidth)
				}
				if js.Width > 0 {
					return vm.ToValue(js.Width)
				}
				return vm.ToValue(style.WindowWidth)
			}
			if w, _, ok := containIntrinsicClientSize(n); ok {
				return vm.ToValue(w)
			}
			if w, _, ok := cyclicPercentClientSize(n); ok {
				return vm.ToValue(w)
			}
			if w, ok := inlineBlockPercentClientWidth(n); ok {
				return vm.ToValue(w)
			}
			if w, _, ok := shrinkToFitClientSize(n); ok {
				return vm.ToValue(w)
			}
			if w, _, ok := elementBoxSize(n); ok {
				return vm.ToValue(w)
			}
			return vm.ToValue(0)
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)
	htmlElementProto.DefineAccessorProperty("clientHeight",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			js.ensureLayout()
			n := js.unwrapNode(call.This)
			if n != nil && n.Type() == html.ElementNode && strings.EqualFold(n.Data(), "html") {
				if n.Map.ViewportHeight > 0 {
					return vm.ToValue(n.Map.ViewportHeight)
				}
				if js.Height > 0 {
					return vm.ToValue(js.Height)
				}
				return vm.ToValue(style.WindowHeight)
			}
			if n != nil && n.Type() == html.ElementNode && strings.EqualFold(n.Data(), "body") &&
				js.compatModeForDocument(n, "text/html") == "BackCompat" {
				if ar := strings.TrimSpace(n.Css("aspect-ratio")); ar != "" && !strings.EqualFold(ar, "auto") {
					if js.Height > 0 {
						return vm.ToValue(js.Height)
					}
					return vm.ToValue(style.WindowHeight)
				}
			}
			if _, h, ok := containIntrinsicClientSize(n); ok {
				return vm.ToValue(h)
			}
			if _, h, ok := cyclicPercentClientSize(n); ok {
				return vm.ToValue(h)
			}
			if _, h, ok := shrinkToFitClientSize(n); ok {
				return vm.ToValue(h)
			}
			if _, h, ok := elementBoxSize(n); ok {
				return vm.ToValue(h)
			}
			return vm.ToValue(0)
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	// scrollWidth/Height (entire content)
	htmlElementProto.DefineAccessorProperty("scrollWidth",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if w, _, ok := js.scrollContentSize(n); ok {
				return vm.ToValue(w)
			}
			return vm.ToValue(0)
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)
	htmlElementProto.DefineAccessorProperty("scrollHeight",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if _, h, ok := js.scrollContentSize(n); ok {
				return vm.ToValue(h)
			}
			return vm.ToValue(0)
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	htmlElementProto.DefineAccessorProperty("scrollTop",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n == nil {
				return vm.ToValue(0)
			}
			return vm.ToValue(n.ScrollTop)
		}),
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n == nil {
				return goja.Undefined()
			}
			js.setScrollOffset(n, n.ScrollLeft, int(call.Argument(0).ToInteger()))
			return goja.Undefined()
		}), goja.FLAG_TRUE, goja.FLAG_TRUE)
	htmlElementProto.DefineAccessorProperty("scrollLeft",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n == nil {
				return vm.ToValue(0)
			}
			return vm.ToValue(n.ScrollLeft)
		}),
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n == nil {
				return goja.Undefined()
			}
			js.setScrollOffset(n, int(call.Argument(0).ToInteger()), n.ScrollTop)
			return goja.Undefined()
		}), goja.FLAG_TRUE, goja.FLAG_TRUE)

	htmlElementProto.DefineAccessorProperty("offsetParent",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			op := offsetParentNode(n)
			if op == nil {
				return goja.Null()
			}
			return js.wrapNode(op)
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	// IDL attribute reflections for HTMLElement
	// title - reflects the title attribute
	htmlElementProto.DefineAccessorProperty("title",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n != nil {
				return vm.ToValue(n.Attr("title"))
			}
			return vm.ToValue("")
		}),
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n != nil {
				n.SetAttr("title", call.Argument(0).String())
			}
			return goja.Undefined()
		}),
		goja.FLAG_TRUE, goja.FLAG_TRUE)

	// lang - reflects the lang attribute
	htmlElementProto.DefineAccessorProperty("lang",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n != nil {
				return vm.ToValue(n.Attr("lang"))
			}
			return vm.ToValue("")
		}),
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n != nil {
				n.SetAttr("lang", call.Argument(0).String())
			}
			return goja.Undefined()
		}),
		goja.FLAG_TRUE, goja.FLAG_TRUE)

	// dir - reflects the dir attribute ("ltr", "rtl", "auto", or "")
	// This is an enumerated attribute - invalid values return empty string
	htmlElementProto.DefineAccessorProperty("dir",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n != nil {
				val := strings.ToLower(n.Attr("dir"))
				// Only return value if it's a valid enumerated value
				if val == "ltr" || val == "rtl" || val == "auto" {
					return vm.ToValue(val)
				}
			}
			return vm.ToValue("")
		}),
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n != nil {
				val := call.Argument(0).String()
				n.SetAttr("dir", val)
			}
			return goja.Undefined()
		}),
		goja.FLAG_TRUE, goja.FLAG_TRUE)

	// hidden - boolean attribute
	htmlElementProto.DefineAccessorProperty("hidden",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n != nil {
				return vm.ToValue(n.HasAttr("hidden"))
			}
			return vm.ToValue(false)
		}),
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n != nil {
				if call.Argument(0).ToBoolean() {
					n.SetAttr("hidden", "")
				} else {
					n.RemoveAttribute("hidden")
				}
			}
			return goja.Undefined()
		}),
		goja.FLAG_TRUE, goja.FLAG_TRUE)

	// tabIndex - reflects tabindex attribute, defaults to -1
	// Per HTML spec, needs to parse integer with HTML integer parsing rules
	htmlElementProto.DefineAccessorProperty("tabIndex",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n != nil {
				tabIndexAttr := n.Attr("tabindex")
				if tabIndexAttr != "" {
					// Parse integer per HTML spec rules for parsing signed integers
					if idx, ok := js.parseHTMLInteger(tabIndexAttr); ok {
						// Clamp to valid signed long range
						if idx > 2147483647 {
							idx = 2147483647
						} else if idx < -2147483648 {
							idx = -2147483648
						}
						return vm.ToValue(idx)
					}
				}
				if isNaturallyFocusable(n) {
					return vm.ToValue(0)
				}
			}
			return vm.ToValue(-1)
		}),
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n != nil {
				idx := call.Argument(0).ToInteger()
				n.SetAttr("tabindex", strconv.Itoa(int(idx)))
			}
			return goja.Undefined()
		}),
		goja.FLAG_TRUE, goja.FLAG_TRUE)

	// accessKey - reflects accesskey attribute
	htmlElementProto.DefineAccessorProperty("accessKey",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n != nil {
				return vm.ToValue(n.Attr("accesskey"))
			}
			return vm.ToValue("")
		}),
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n != nil {
				n.SetAttr("accesskey", call.Argument(0).String())
			}
			return goja.Undefined()
		}),
		goja.FLAG_TRUE, goja.FLAG_TRUE)

	// accessKeyLabel - platform-specific label for the access key. Modifier
	// names differ per platform; any non-empty value is acceptable to callers.
	htmlElementProto.DefineAccessorProperty("accessKeyLabel",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n == nil {
				return vm.ToValue("")
			}
			key := n.Attr("accesskey")
			r := []rune(key)
			if len(r) != 1 || unicode.IsSpace(r[0]) || unicode.IsControl(r[0]) {
				return vm.ToValue("")
			}
			return vm.ToValue("Alt+" + strings.ToUpper(string(r[0])))
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	// draggable - boolean attribute
	htmlElementProto.DefineAccessorProperty("draggable",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n != nil {
				val := n.Attr("draggable")
				// "true" is true, "false" is false, absence defaults to false for most elements
				return vm.ToValue(strings.ToLower(val) == "true")
			}
			return vm.ToValue(false)
		}),
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n != nil {
				if call.Argument(0).ToBoolean() {
					n.SetAttr("draggable", "true")
				} else {
					n.SetAttr("draggable", "false")
				}
			}
			return goja.Undefined()
		}),
		goja.FLAG_TRUE, goja.FLAG_TRUE)

	// spellcheck - boolean attribute
	htmlElementProto.DefineAccessorProperty("spellcheck",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n != nil {
				val := strings.ToLower(n.Attr("spellcheck"))
				return vm.ToValue(val == "true" || val == "")
			}
			return vm.ToValue(true)
		}),
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n != nil {
				if call.Argument(0).ToBoolean() {
					n.SetAttr("spellcheck", "true")
				} else {
					n.SetAttr("spellcheck", "false")
				}
			}
			return goja.Undefined()
		}),
		goja.FLAG_TRUE, goja.FLAG_TRUE)

	// translate - enumerated attribute with inheritance
	htmlElementProto.DefineAccessorProperty("translate",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n == nil {
				return vm.ToValue(true)
			}
			for cur := n; cur != nil; cur = cur.ParentNode() {
				if !cur.HasAttr("translate") {
					continue
				}
				switch strings.ToLower(cur.Attr("translate")) {
				case "no":
					return vm.ToValue(false)
				case "yes", "":
					return vm.ToValue(true)
				}
			}
			return vm.ToValue(true)
		}),
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n != nil {
				if call.Argument(0).ToBoolean() {
					n.SetAttr("translate", "yes")
				} else {
					n.SetAttr("translate", "no")
				}
			}
			return goja.Undefined()
		}),
		goja.FLAG_TRUE, goja.FLAG_TRUE)

	// contentEditable - reflects contenteditable attribute
	// Values: "true", "false", "inherit" (default), or "plaintext-only"
	htmlElementProto.DefineAccessorProperty("contentEditable",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n != nil {
				val := strings.ToLower(n.Attr("contenteditable"))
				if val == "true" || val == "false" || val == "plaintext-only" {
					return vm.ToValue(val)
				}
			}
			return vm.ToValue("inherit")
		}),
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n != nil {
				val := strings.ToLower(call.Argument(0).String())
				if val == "true" || val == "false" || val == "plaintext-only" {
					n.SetAttr("contenteditable", val)
				} else if val == "inherit" {
					n.RemoveAttribute("contenteditable")
				}
			}
			return goja.Undefined()
		}),
		goja.FLAG_TRUE, goja.FLAG_TRUE)

	// isContentEditable - readonly, computed from contentEditable and parent chain
	htmlElementProto.DefineAccessorProperty("isContentEditable",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n != nil {
				val := strings.ToLower(n.Attr("contenteditable"))
				if val == "true" {
					return vm.ToValue(true)
				}
				if val == "false" {
					return vm.ToValue(false)
				}
				// "inherit" - check parent
				for p := n.ParentNode(); p != nil; p = p.ParentNode() {
					pval := strings.ToLower(p.Attr("contenteditable"))
					if pval == "true" {
						return vm.ToValue(true)
					}
					if pval == "false" {
						return vm.ToValue(false)
					}
				}
			}
			return vm.ToValue(false)
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	// autofocus - boolean attribute
	htmlElementProto.DefineAccessorProperty("autofocus",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n != nil {
				return vm.ToValue(n.HasAttr("autofocus"))
			}
			return vm.ToValue(false)
		}),
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n != nil {
				if call.Argument(0).ToBoolean() {
					n.SetAttr("autofocus", "")
				} else {
					n.RemoveAttribute("autofocus")
				}
			}
			return goja.Undefined()
		}),
		goja.FLAG_TRUE, goja.FLAG_TRUE)

	// ARIA enumerated attributes
	// Helper: define an enumerated ARIA attribute
	// defaultValIsNull means the default value is literally null (not a string)
	defineAriaEnumAttr := func(idlName, domName string, keywords []string, invalidVal string, defaultVal string, defaultValIsNull bool) {
		htmlElementProto.DefineAccessorProperty(idlName,
			vm.ToValue(func(call goja.FunctionCall) goja.Value {
				n := js.unwrapNode(call.This)
				if n != nil {
					// Check if explicitly set to null (for nullable attrs)
					nodePtr := uintptr(unsafe.Pointer(n))
					if nullAttrs, ok := js.nullableNullAttrs[nodePtr]; ok {
						if nullAttrs[domName] {
							return goja.Null()
						}
					}

					attrVal := strings.ToLower(n.Attr(domName))
					// Check if it matches a keyword (case-insensitive)
					for _, kw := range keywords {
						if attrVal == strings.ToLower(kw) {
							return vm.ToValue(kw)
						}
					}
					// Invalid value - return invalidVal if set, otherwise default
					if n.HasAttr(domName) {
						if invalidVal != "" {
							return vm.ToValue(invalidVal)
						}
						// No invalidVal means return null for invalid
						return goja.Null()
					}
				}
				// No attribute - return default (could be null or a string)
				if defaultValIsNull {
					return goja.Null()
				}
				return vm.ToValue(defaultVal)
			}),
			vm.ToValue(func(call goja.FunctionCall) goja.Value {
				n := js.unwrapNode(call.This)
				if n != nil {
					val := call.Argument(0)
					nodePtr := uintptr(unsafe.Pointer(n))

					if goja.IsNull(val) || goja.IsUndefined(val) {
						n.RemoveAttribute(domName)
						// Mark as explicitly set to null
						if js.nullableNullAttrs[nodePtr] == nil {
							js.nullableNullAttrs[nodePtr] = make(map[string]bool)
						}
						js.nullableNullAttrs[nodePtr][domName] = true
					} else {
						n.SetAttr(domName, val.String())
						// Clear null marker
						if nullAttrs, ok := js.nullableNullAttrs[nodePtr]; ok {
							delete(nullAttrs, domName)
						}
					}
				}
				return goja.Undefined()
			}),
			goja.FLAG_TRUE, goja.FLAG_TRUE)
	}

	// ARIA enumerated attributes on HTMLElement
	// ariaAtomic: keywords ["true", "false"], invalidVal="false", defaultVal=null
	defineAriaEnumAttr("ariaAtomic", "aria-atomic", []string{"true", "false"}, "false", "", true)
	// ariaAutoComplete: keywords ["inline", "list", "both", "none"], invalidVal="none", defaultVal="none"
	defineAriaEnumAttr("ariaAutoComplete", "aria-autocomplete", []string{"inline", "list", "both", "none"}, "none", "none", false)
	// ariaBusy: keywords ["true", "false"], invalidVal="false", defaultVal="false"
	defineAriaEnumAttr("ariaBusy", "aria-busy", []string{"true", "false"}, "false", "false", false)
	// ariaChecked: keywords ["true", "false", "mixed"], invalidVal=null, defaultVal=null
	defineAriaEnumAttr("ariaChecked", "aria-checked", []string{"true", "false", "mixed"}, "", "", true)
	// ariaCurrent: keywords ["page", "step", "location", "date", "time", "true", "false"], invalidVal="true", defaultVal="false"
	defineAriaEnumAttr("ariaCurrent", "aria-current", []string{"page", "step", "location", "date", "time", "true", "false"}, "true", "false", false)
	// ariaDisabled: keywords ["true", "false"], invalidVal="false", defaultVal="false"
	defineAriaEnumAttr("ariaDisabled", "aria-disabled", []string{"true", "false"}, "false", "false", false)
	// ariaExpanded: keywords ["true", "false"], invalidVal=null, defaultVal=null
	defineAriaEnumAttr("ariaExpanded", "aria-expanded", []string{"true", "false"}, "", "", true)
	// ariaHasPopup: keywords ["true", "false", "menu", "dialog", "listbox", "tree", "grid"], invalidVal="false", defaultVal=null
	defineAriaEnumAttr("ariaHasPopup", "aria-haspopup", []string{"true", "false", "menu", "dialog", "listbox", "tree", "grid"}, "false", "", true)
	// ariaHidden: keywords ["true", "false"], invalidVal="false", defaultVal="false"
	defineAriaEnumAttr("ariaHidden", "aria-hidden", []string{"true", "false"}, "false", "false", false)
	// ariaInvalid: keywords ["true", "false", "spelling", "grammar"], invalidVal="true", defaultVal="false"
	defineAriaEnumAttr("ariaInvalid", "aria-invalid", []string{"true", "false", "spelling", "grammar"}, "true", "false", false)
	// ariaLive: keywords ["polite", "assertive", "off"], invalidVal="off", defaultVal="off"
	defineAriaEnumAttr("ariaLive", "aria-live", []string{"polite", "assertive", "off"}, "off", "off", false)
	// ariaModal: keywords ["true", "false"], invalidVal="false", defaultVal="false"
	defineAriaEnumAttr("ariaModal", "aria-modal", []string{"true", "false"}, "false", "false", false)
	// ariaMultiLine: keywords ["true", "false"], invalidVal="false", defaultVal="false"
	defineAriaEnumAttr("ariaMultiLine", "aria-multiline", []string{"true", "false"}, "false", "false", false)
	// ariaMultiSelectable: keywords ["true", "false"], invalidVal="false", defaultVal="false"
	defineAriaEnumAttr("ariaMultiSelectable", "aria-multiselectable", []string{"true", "false"}, "false", "false", false)
	// ariaOrientation: keywords ["horizontal", "vertical"], invalidVal=null, defaultVal=null
	defineAriaEnumAttr("ariaOrientation", "aria-orientation", []string{"horizontal", "vertical"}, "", "", true)
	// ariaPressed: keywords ["true", "false", "mixed"], invalidVal=null, defaultVal=null
	defineAriaEnumAttr("ariaPressed", "aria-pressed", []string{"true", "false", "mixed"}, "", "", true)
	// ariaReadOnly: keywords ["true", "false"], invalidVal="false", defaultVal="false"
	defineAriaEnumAttr("ariaReadOnly", "aria-readonly", []string{"true", "false"}, "false", "false", false)
	// ariaRequired: keywords ["true", "false"], invalidVal="false", defaultVal="false"
	defineAriaEnumAttr("ariaRequired", "aria-required", []string{"true", "false"}, "false", "false", false)
	// ariaSelected: keywords ["true", "false"], invalidVal=null, defaultVal=null
	defineAriaEnumAttr("ariaSelected", "aria-selected", []string{"true", "false"}, "", "", true)
	// ariaSort: keywords ["ascending", "descending", "other", "none"], invalidVal="none", defaultVal="none"
	defineAriaEnumAttr("ariaSort", "aria-sort", []string{"ascending", "descending", "other", "none"}, "none", "none", false)

	// Helper: define a simple nullable string ARIA attribute
	defineAriaStringAttr := func(idlName, domName string) {
		htmlElementProto.DefineAccessorProperty(idlName,
			vm.ToValue(func(call goja.FunctionCall) goja.Value {
				n := js.unwrapNode(call.This)
				if n != nil {
					// Check if explicitly set to null
					nodePtr := uintptr(unsafe.Pointer(n))
					if nullAttrs, ok := js.nullableNullAttrs[nodePtr]; ok {
						if nullAttrs[domName] {
							return goja.Null()
						}
					}
					if n.HasAttr(domName) {
						return vm.ToValue(n.Attr(domName))
					}
				}
				return goja.Null()
			}),
			vm.ToValue(func(call goja.FunctionCall) goja.Value {
				n := js.unwrapNode(call.This)
				if n != nil {
					val := call.Argument(0)
					nodePtr := uintptr(unsafe.Pointer(n))

					if goja.IsNull(val) || goja.IsUndefined(val) {
						n.RemoveAttribute(domName)
						if js.nullableNullAttrs[nodePtr] == nil {
							js.nullableNullAttrs[nodePtr] = make(map[string]bool)
						}
						js.nullableNullAttrs[nodePtr][domName] = true
					} else {
						n.SetAttr(domName, val.String())
						if nullAttrs, ok := js.nullableNullAttrs[nodePtr]; ok {
							delete(nullAttrs, domName)
						}
					}
				}
				return goja.Undefined()
			}),
			goja.FLAG_TRUE, goja.FLAG_TRUE)
	}

	// Helper: define a nullable integer ARIA attribute (returns string for compatibility)
	defineAriaIntAttr := func(idlName, domName string) {
		htmlElementProto.DefineAccessorProperty(idlName,
			vm.ToValue(func(call goja.FunctionCall) goja.Value {
				n := js.unwrapNode(call.This)
				if n != nil {
					// Check if explicitly set to null
					nodePtr := uintptr(unsafe.Pointer(n))
					if nullAttrs, ok := js.nullableNullAttrs[nodePtr]; ok {
						if nullAttrs[domName] {
							return goja.Null()
						}
					}
					if n.HasAttr(domName) {
						// Return the raw attribute string for ARIA integer attrs
						return vm.ToValue(n.Attr(domName))
					}
				}
				return goja.Null()
			}),
			vm.ToValue(func(call goja.FunctionCall) goja.Value {
				n := js.unwrapNode(call.This)
				if n != nil {
					val := call.Argument(0)
					nodePtr := uintptr(unsafe.Pointer(n))

					if goja.IsNull(val) || goja.IsUndefined(val) {
						n.RemoveAttribute(domName)
						if js.nullableNullAttrs[nodePtr] == nil {
							js.nullableNullAttrs[nodePtr] = make(map[string]bool)
						}
						js.nullableNullAttrs[nodePtr][domName] = true
					} else {
						// Store as string
						n.SetAttr(domName, val.String())
						if nullAttrs, ok := js.nullableNullAttrs[nodePtr]; ok {
							delete(nullAttrs, domName)
						}
					}
				}
				return goja.Undefined()
			}),
			goja.FLAG_TRUE, goja.FLAG_TRUE)
	}

	// Helper: define a nullable float ARIA attribute (returns string for compatibility)
	defineAriaFloatAttr := func(idlName, domName string) {
		htmlElementProto.DefineAccessorProperty(idlName,
			vm.ToValue(func(call goja.FunctionCall) goja.Value {
				n := js.unwrapNode(call.This)
				if n != nil {
					// Check if explicitly set to null
					nodePtr := uintptr(unsafe.Pointer(n))
					if nullAttrs, ok := js.nullableNullAttrs[nodePtr]; ok {
						if nullAttrs[domName] {
							return goja.Null()
						}
					}
					if n.HasAttr(domName) {
						// Return the raw attribute string
						return vm.ToValue(n.Attr(domName))
					}
				}
				return goja.Null()
			}),
			vm.ToValue(func(call goja.FunctionCall) goja.Value {
				n := js.unwrapNode(call.This)
				if n != nil {
					val := call.Argument(0)
					nodePtr := uintptr(unsafe.Pointer(n))

					if goja.IsNull(val) || goja.IsUndefined(val) {
						n.RemoveAttribute(domName)
						if js.nullableNullAttrs[nodePtr] == nil {
							js.nullableNullAttrs[nodePtr] = make(map[string]bool)
						}
						js.nullableNullAttrs[nodePtr][domName] = true
					} else {
						// Store as string
						n.SetAttr(domName, val.String())
						if nullAttrs, ok := js.nullableNullAttrs[nodePtr]; ok {
							delete(nullAttrs, domName)
						}
					}
				}
				return goja.Undefined()
			}),
			goja.FLAG_TRUE, goja.FLAG_TRUE)
	}

	// String ARIA attributes
	defineAriaStringAttr("role", "role")
	defineAriaStringAttr("ariaBrailleLabel", "aria-braillelabel")
	defineAriaStringAttr("ariaBrailleRoleDescription", "aria-brailleroledescription")
	defineAriaStringAttr("ariaKeyShortcuts", "aria-keyshortcuts")
	defineAriaStringAttr("ariaLabel", "aria-label")
	defineAriaStringAttr("ariaPlaceholder", "aria-placeholder")
	defineAriaStringAttr("ariaRelevant", "aria-relevant")
	defineAriaStringAttr("ariaRoleDescription", "aria-roledescription")
	defineAriaStringAttr("ariaValueText", "aria-valuetext")
	defineAriaStringAttr("ariaColIndexText", "aria-colindextext")
	defineAriaStringAttr("ariaDescription", "aria-description")
	defineAriaStringAttr("ariaRowIndexText", "aria-rowindextext")

	// Integer ARIA attributes
	defineAriaIntAttr("ariaColCount", "aria-colcount")
	defineAriaIntAttr("ariaColIndex", "aria-colindex")
	defineAriaIntAttr("ariaColSpan", "aria-colspan")
	defineAriaIntAttr("ariaLevel", "aria-level")
	defineAriaIntAttr("ariaPosInSet", "aria-posinset")
	defineAriaIntAttr("ariaRowCount", "aria-rowcount")
	defineAriaIntAttr("ariaRowIndex", "aria-rowindex")
	defineAriaIntAttr("ariaRowSpan", "aria-rowspan")
	defineAriaIntAttr("ariaSetSize", "aria-setsize")

	// Float (double) ARIA attributes
	defineAriaFloatAttr("ariaValueMax", "aria-valuemax")
	defineAriaFloatAttr("ariaValueMin", "aria-valuemin")
	defineAriaFloatAttr("ariaValueNow", "aria-valuenow")

	js.initAriaElementReflection(htmlElementProto)

	htmlElementProto.Set("scrollIntoView", func(call goja.FunctionCall) goja.Value {
		js.scrollElementIntoView(js.unwrapNode(call.This))
		return goja.Undefined()
	})
	scrollArgs := func(n *nodes.Node, call goja.FunctionCall, relative bool) {
		if n == nil {
			return
		}
		x, y := n.ScrollLeft, n.ScrollTop
		if len(call.Arguments) == 1 && call.Argument(0) != nil && !goja.IsUndefined(call.Argument(0)) {
			opts := call.Argument(0).ToObject(vm)
			if v := opts.Get("left"); v != nil && !goja.IsUndefined(v) {
				x = int(v.ToInteger())
			}
			if v := opts.Get("top"); v != nil && !goja.IsUndefined(v) {
				y = int(v.ToInteger())
			}
		} else {
			x = int(call.Argument(0).ToInteger())
			y = int(call.Argument(1).ToInteger())
		}
		if relative {
			x += n.ScrollLeft
			y += n.ScrollTop
		}
		js.setScrollOffset(n, x, y)
	}
	htmlElementProto.Set("scrollTo", func(call goja.FunctionCall) goja.Value {
		scrollArgs(js.unwrapNode(call.This), call, false)
		return goja.Undefined()
	})
	htmlElementProto.Set("scrollBy", func(call goja.FunctionCall) goja.Value {
		scrollArgs(js.unwrapNode(call.This), call, true)
		return goja.Undefined()
	})
	htmlElementProto.Set("scroll", func(call goja.FunctionCall) goja.Value {
		scrollArgs(js.unwrapNode(call.This), call, false)
		return goja.Undefined()
	})

	// Specific elements (HTMLLinkElement etc) setup can go here or in sub-function
	htmlElements := []string{
		"HTMLHtmlElement", "HTMLHeadElement", "HTMLTitleElement", "HTMLMetaElement",
		"HTMLLinkElement", "HTMLStyleElement", "HTMLBaseElement", "HTMLBodyElement", "HTMLHeadingElement",
		"HTMLParagraphElement", "HTMLHRElement", "HTMLPreElement", "HTMLQuoteElement",
		"HTMLOListElement", "HTMLUListElement", "HTMLLIElement", "HTMLDListElement",
		"HTMLDivElement", "HTMLAnchorElement", "HTMLDataElement", "HTMLTimeElement",
		"HTMLSpanElement", "HTMLBRElement", "HTMLModElement", "HTMLImageElement",
		"HTMLIFrameElement", "HTMLEmbedElement", "HTMLObjectElement", "HTMLParamElement",
		"HTMLMediaElement", "HTMLVideoElement", "HTMLAudioElement", "HTMLSourceElement", "HTMLTrackElement",
		"HTMLMapElement", "HTMLAreaElement", "HTMLTableElement", "HTMLTableCaptionElement",
		"HTMLTableColElement", "HTMLTableSectionElement", "HTMLTableRowElement",
		"HTMLTableCellElement", "HTMLTableDataCellElement", "HTMLTableHeaderCellElement",
		"HTMLFormElement", "HTMLLabelElement", "HTMLInputElement", "HTMLButtonElement",
		"HTMLSelectElement", "HTMLDataListElement", "HTMLOptGroupElement", "HTMLOptionElement",
		"HTMLTextAreaElement", "HTMLKeygenElement", "HTMLOutputElement", "HTMLProgressElement",
		"HTMLMeterElement", "HTMLFieldSetElement", "HTMLLegendElement", "HTMLDetailsElement",
		"HTMLMenuElement", "HTMLMenuItemElement", "HTMLDialogElement", "HTMLScriptElement",
		"HTMLTemplateElement", "HTMLCanvasElement", "HTMLUnknownElement",
		"HTMLBaseFontElement", "HTMLDirectoryElement",
		"HTMLFontElement", "HTMLFrameElement", "HTMLFrameSetElement",
		"HTMLMarqueeElement", "HTMLPictureElement", "HTMLSlotElement",
	}
	for _, e := range htmlElements {
		proto := createProto(e, htmlElementProto)
		defineStringAttr := func(prop, attr string) {
			proto.DefineAccessorProperty(prop,
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					n := js.unwrapNode(call.This)
					if n == nil {
						return vm.ToValue("")
					}
					return vm.ToValue(n.Attr(attr))
				}),
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					n := js.unwrapNode(call.This)
					if n != nil {
						n.SetAttr(attr, call.Argument(0).String())
						js.handleElementAttributeMutation(n, attr)
					}
					return goja.Undefined()
				}), goja.FLAG_TRUE, goja.FLAG_TRUE)
		}
		defineBoolAttr := func(prop, attr string) {
			proto.DefineAccessorProperty(prop,
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					n := js.unwrapNode(call.This)
					return vm.ToValue(n != nil && n.HasAttr(attr))
				}),
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					n := js.unwrapNode(call.This)
					if n != nil {
						if call.Argument(0).ToBoolean() {
							n.SetAttr(attr, "")
						} else {
							n.RemoveAttribute(attr)
						}
						js.handleElementAttributeMutation(n, attr)
					}
					return goja.Undefined()
				}), goja.FLAG_TRUE, goja.FLAG_TRUE)
		}
		defineResolvedURLAttr := func(prop, attr string) {
			proto.DefineAccessorProperty(prop,
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					n := js.unwrapNode(call.This)
					if n == nil {
						return vm.ToValue("")
					}
					raw := js.stripURLChars(n.Attr(attr))
					if raw == "" {
						return vm.ToValue("")
					}
					if u, err := js.resolveURLForNode(n, raw); err == nil {
						return vm.ToValue(u.String())
					}
					return vm.ToValue(raw)
				}),
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					n := js.unwrapNode(call.This)
					if n != nil {
						n.SetAttr(attr, call.Argument(0).String())
						js.handleElementAttributeMutation(n, attr)
					}
					return goja.Undefined()
				}), goja.FLAG_TRUE, goja.FLAG_TRUE)
		}
		if e == "HTMLAnchorElement" || e == "HTMLAreaElement" {
			if e == "HTMLAnchorElement" {
				proto.Set("toString", func(call goja.FunctionCall) goja.Value {
					n := js.unwrapNode(call.This)
					if n == nil || !strings.EqualFold(n.Data(), "a") {
						panic(vm.NewTypeError("Illegal invocation"))
					}
					spec := reflectSpec{proto: "HTMLAnchorElement", prop: "href", attr: "href", kind: refURL}
					return js.reflectGet(spec, goja.FunctionCall{This: js.wrapNode(n)})
				})
			}
			js.setupURLUtils(proto, func(obj *goja.Object) *url.URL {
				n := js.unwrapNode(obj)
				if n == nil {
					return nil
				}
				raw := js.stripURLChars(n.Attr("href"))
				if raw == "" {
					// An empty (but present) href resolves to the document URL.
					if n.HasAttr("href") {
						if base := js.documentBaseURL(js.documentNodeForURL(n)); base != nil {
							return base
						}
					}
					u, _ := url.Parse("")
					return u
				}
				if u, err := js.resolveURLForNode(n, raw); err == nil {
					return u
				}
				u, _ := url.Parse(raw)
				if u == nil {
					u = &url.URL{Path: raw}
				}
				return u
			}, func(obj *goja.Object, u *url.URL) {
				n := js.unwrapNode(obj)
				if n != nil {
					n.SetAttr("href", u.String())
					js.handleElementAttributeMutation(n, "href")
				}
			})

			defineStringAttr("rel", "rel")

			proto.DefineAccessorProperty("target",
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					n := js.unwrapNode(call.This)
					if n != nil {
						return vm.ToValue(n.Attr("target"))
					}
					return goja.Null()
				}),
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					n := js.unwrapNode(call.This)
					if n != nil {
						n.SetAttr("target", call.Argument(0).String())
					}
					return goja.Undefined()
				}), goja.FLAG_TRUE, goja.FLAG_TRUE)

			proto.DefineAccessorProperty("text",
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					n := js.unwrapNode(call.This)
					if n != nil {
						return vm.ToValue(n.InnerText())
					}
					return vm.ToValue("")
				}),
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					n := js.unwrapNode(call.This)
					if n != nil {
						n.SetInnerText(call.Argument(0).String())
					}
					return goja.Undefined()
				}), goja.FLAG_TRUE, goja.FLAG_TRUE)

			proto.DefineAccessorProperty("rel",
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					n := js.unwrapNode(call.This)
					if n != nil {
						return vm.ToValue(n.Attr("rel"))
					}
					return goja.Null()
				}),
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					n := js.unwrapNode(call.This)
					if n != nil {
						n.SetAttr("rel", call.Argument(0).String())
						js.handleElementAttributeMutation(n, "rel")
					}
					return goja.Undefined()
				}), goja.FLAG_TRUE, goja.FLAG_TRUE)

			proto.DefineAccessorProperty("download",
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					n := js.unwrapNode(call.This)
					if n != nil {
						return vm.ToValue(n.Attr("download"))
					}
					return goja.Null()
				}),
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					n := js.unwrapNode(call.This)
					if n != nil {
						n.SetAttr("download", call.Argument(0).String())
					}
					return goja.Undefined()
				}), goja.FLAG_TRUE, goja.FLAG_TRUE)
		}

		if e == "HTMLLinkElement" {
			js.setupURLUtils(proto, func(obj *goja.Object) *url.URL {
				n := js.unwrapNode(obj)
				if n == nil {
					return nil
				}
				raw := js.stripURLChars(n.Attr("href"))
				if raw == "" {
					u, _ := url.Parse("")
					return u
				}
				if u, err := js.resolveURLForNode(n, raw); err == nil {
					return u
				}
				u, _ := url.Parse(raw)
				return u
			}, func(obj *goja.Object, u *url.URL) {
				n := js.unwrapNode(obj)
				if n != nil {
					n.SetAttr("href", u.String())
				}
			})

			proto.DefineAccessorProperty("rel",
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					n := js.unwrapNode(call.This)
					if n != nil {
						return vm.ToValue(n.Attr("rel"))
					}
					return vm.ToValue("")
				}),
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					n := js.unwrapNode(call.This)
					if n != nil {
						n.SetAttr("rel", call.Argument(0).String())
					}
					return goja.Undefined()
				}), goja.FLAG_TRUE, goja.FLAG_TRUE)

			proto.DefineAccessorProperty("relList",
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					this := call.This.ToObject(vm)
					if cached := this.Get("__relList"); cached != nil && !goja.IsUndefined(cached) {
						return cached
					}
					n := js.unwrapNode(call.This)
					if n == nil {
						return goja.Undefined()
					}
					dtl := vm.NewObject()
					dtl.SetPrototype(js.protos["DOMTokenList"])
					dtl.Set("__node", js.wrapNode(n))
					dtl.Set("__attr", "rel")
					var result goja.Value = dtl
					if js.domTokenListProxyWrapper != nil {
						result = js.domTokenListProxyWrapper(dtl)
					}
					this.Set("__relList", result)
					return result
				}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

			defineStringAttr("media", "media")
			defineStringAttr("type", "type")
		}

		if e == "HTMLLinkElement" {
			proto.DefineAccessorProperty("disabled",
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					n := js.unwrapNode(call.This)
					return vm.ToValue(n != nil && n.HasAttr("disabled"))
				}),
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					n := js.unwrapNode(call.This)
					if n == nil {
						return goja.Undefined()
					}
					disabled := call.Argument(0).ToBoolean()
					if disabled {
						n.SetAttr("disabled", "disabled")
						if cached := call.This.ToObject(vm).Get("__sheet"); cached != nil && !goja.IsUndefined(cached) && !goja.IsNull(cached) {
							sheet := cached.ToObject(vm)
							sheet.Set("__ownerNode", goja.Null())
							sheet.Set("__disabled", false)
						}
						call.This.ToObject(vm).Set("__sheet", goja.Undefined())
					} else {
						n.RemoveAttribute("disabled")
						call.This.ToObject(vm).Set("__sheet", goja.Undefined())
					}
					js.refreshDocumentStyles()
					return goja.Undefined()
				}), goja.FLAG_TRUE, goja.FLAG_TRUE)
		}

		if e == "HTMLStyleElement" {
			defineStringAttr("media", "media")
			defineStringAttr("type", "type")
			proto.DefineAccessorProperty("disabled",
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					n := js.unwrapNode(call.This)
					if n == nil {
						return vm.ToValue(false)
					}
					sv := js.styleSheetForNode(n)
					if sv == nil || goja.IsNull(sv) || goja.IsUndefined(sv) {
						return vm.ToValue(false)
					}
					return sv.ToObject(vm).Get("disabled")
				}),
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					n := js.unwrapNode(call.This)
					if n == nil {
						return goja.Undefined()
					}
					sv := js.styleSheetForNode(n)
					if sv == nil || goja.IsNull(sv) || goja.IsUndefined(sv) {
						return goja.Undefined()
					}
					sv.ToObject(vm).Set("disabled", call.Argument(0).ToBoolean())
					js.maybeRefreshStylesForMutation(n)
					return goja.Undefined()
				}), goja.FLAG_TRUE, goja.FLAG_TRUE)
		}

		if e == "HTMLBaseElement" {
			proto.DefineAccessorProperty("href",
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					n := js.unwrapNode(call.This)
					if n == nil {
						return vm.ToValue("")
					}
					return vm.ToValue(js.baseElementHrefValue(n))
				}),
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					n := js.unwrapNode(call.This)
					if n != nil {
						n.SetAttr("href", call.Argument(0).String())
						js.handleElementAttributeMutation(n, "href")
					}
					return goja.Undefined()
				}), goja.FLAG_TRUE, goja.FLAG_TRUE)
			defineStringAttr("target", "target")
		}

		if e == "HTMLScriptElement" {
			defineResolvedURLAttr("src", "src")
			defineBoolAttr("async", "async")
			defineBoolAttr("defer", "defer")
			defineStringAttr("type", "type")
			proto.DefineAccessorProperty("text",
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					n := js.unwrapNode(call.This)
					if n == nil {
						return vm.ToValue("")
					}
					return vm.ToValue(n.InnerText())
				}),
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					n := js.unwrapNode(call.This)
					if n != nil {
						n.SetInnerText(call.Argument(0).String())
					}
					return goja.Undefined()
				}), goja.FLAG_TRUE, goja.FLAG_TRUE)
		}

		if e == "HTMLIFrameElement" {
			defineStringAttr("name", "name")
			proto.DefineAccessorProperty("src",
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					n := js.unwrapNode(call.This)
					if n == nil {
						return vm.ToValue("")
					}
					raw := js.stripURLChars(n.Attr("src"))
					if raw == "" {
						return vm.ToValue("")
					}
					if u, err := js.resolveURLForNode(n, raw); err == nil {
						return vm.ToValue(u.String())
					}
					return vm.ToValue(raw)
				}),
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					n := js.unwrapNode(call.This)
					if n != nil {
						n.SetAttr("src", call.Argument(0).String())
					}
					return goja.Undefined()
				}), goja.FLAG_TRUE, goja.FLAG_TRUE)

			proto.DefineAccessorProperty("contentWindow",
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					thisObj := call.This.ToObject(vm)
					n := js.unwrapNode(call.This)
					if n == nil {
						return goja.Null()
					}
					if js.isPendingFrame(n) {
						return goja.Null()
					}
					if cached := thisObj.Get("__contentWindow"); cached != nil && !goja.IsUndefined(cached) && !goja.IsNull(cached) {
						return cached
					}

					win := vm.NewObject()
					global := vm.GlobalObject()
					if proto := js.protos["EventTarget"]; proto != nil {
						win.SetPrototype(proto)
					}
					win.Set("window", win)
					win.Set("self", win)
					win.Set("parent", global)
					win.Set("top", global.Get("top"))
					win.Set("document", vm.Get("document"))
					if gcs := global.Get("getComputedStyle"); gcs != nil && !goja.IsUndefined(gcs) {
						win.Set("getComputedStyle", gcs)
					}
					for _, name := range []string{
						"Object", "Array", "Promise", "Symbol", "Proxy", "Reflect",
						"Error", "TypeError", "RangeError", "Number", "String", "Boolean", "BigInt",
						"Math", "JSON", "URL", "Event", "CustomEvent", "WebAssembly",
						"NodeFilter", "DOMException",
					} {
						if v := global.Get(name); v != nil && !goja.IsUndefined(v) {
							win.Set(name, v)
						}
					}
					for name := range js.protos {
						if v := global.Get(name); v != nil && !goja.IsUndefined(v) {
							win.Set(name, v)
						}
					}
					if open := global.Get("open"); open != nil && !goja.IsUndefined(open) {
						win.Set("open", open)
					}
					if factory, err := vm.RunString(`(function(realmWindow, NativeFunction) {
						function RealmFunction() {
							var parts = Array.prototype.slice.call(arguments);
							var body = parts.length ? String(parts.pop()) : "";
							var params = parts.map(String).join(",");
							var source = "with (this) {\n" + body + "\n}";
							var fn = params === "" ? NativeFunction(source) : NativeFunction(params, source);
							return function() {
								return fn.apply(realmWindow, arguments);
							};
						}
						RealmFunction.prototype = NativeFunction.prototype;
						return RealmFunction;
					})`); err == nil {
						if call, ok := goja.AssertFunction(factory); ok {
							if realmFunction, err := call(goja.Undefined(), win, global.Get("Function")); err == nil {
								win.Set("Function", realmFunction)
							}
						}
					}

					var frameURL *url.URL
					if raw := js.stripURLChars(n.Attr("src")); raw != "" {
						if u, err := js.resolveURLForNode(n, raw); err == nil {
							frameURL = u
						}
					}

					loc := vm.NewObject()
					frameOrigin := ""
					if frameURL != nil && frameURL.IsAbs() && (frameURL.Scheme == "http" || frameURL.Scheme == "https") {
						frameOrigin = frameURL.Scheme + "://" + frameURL.Host
					} else if js.Fetcher != nil && js.Fetcher.Origin() != nil {
						frameOrigin = js.Fetcher.Origin().Scheme + "://" + js.Fetcher.Origin().Host
					}
					sandboxed := false
					if n.HasAttr("sandbox") {
						sandboxed = true
						for _, tok := range strings.Fields(strings.ToLower(n.Attr("sandbox"))) {
							if tok == "allow-same-origin" {
								sandboxed = false
							}
						}
					}
					windowOrigin := frameOrigin
					if sandboxed {
						windowOrigin = "null"
					}
					win.Set("origin", windowOrigin)
					loc.Set("origin", windowOrigin)
					loc.DefineAccessorProperty("href",
						vm.ToValue(func(call goja.FunctionCall) goja.Value {
							raw := js.stripURLChars(n.Attr("src"))
							if raw == "" {
								return vm.ToValue("about:blank")
							}
							if u, err := js.resolveURLForNode(n, raw); err == nil {
								return vm.ToValue(u.String())
							}
							return vm.ToValue(raw)
						}),
						vm.ToValue(func(call goja.FunctionCall) goja.Value {
							n.SetAttr("src", call.Argument(0).String())
							return goja.Undefined()
						}), goja.FLAG_TRUE, goja.FLAG_TRUE)
					win.Set("location", loc)

					win.Set("postMessage", func(call goja.FunctionCall) goja.Value {
						msg := call.Argument(0)
						origin := "*"
						if len(call.Arguments) > 1 {
							origin = call.Argument(1).String()
						}
						js.QueueJob(func() {
							event := vm.NewObject()
							if proto, ok := js.protos["Event"]; ok {
								event.SetPrototype(proto)
							}
							event.Set("_type", "message")
							event.Set("type", "message")
							event.Set("data", msg)
							event.Set("origin", origin)
							event.Set("source", global)
							js.dispatchEventJS(goja.FunctionCall{
								This:      win,
								Arguments: []goja.Value{event},
							})
						})
						return goja.Undefined()
					})

					js.populateIFrameWindow(win, n, frameURL)
					if dv := win.Get("document"); dv != nil && !goja.IsUndefined(dv) && !goja.IsNull(dv) {
						if dn := js.unwrapNode(dv); dn != nil {
							if wrapper, err := vm.RunString(`(function(){ throw new TypeError("Illegal constructor"); })`); err == nil {
								if wobj := wrapper.ToObject(vm); wobj != nil {
									js.installAbortStatics(wobj, dn)
									win.Set("AbortSignal", wrapper)
								}
							}
						}
					}
					js.bindIFrameComputedStyle(win, n)

					thisObj.Set("__contentWindow", win)
					return win
				}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

			proto.DefineAccessorProperty("contentDocument",
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					n := js.unwrapNode(call.This)
					if n != nil {
						if raw := js.stripURLChars(n.Attr("src")); raw != "" {
							if u, err := js.resolveURLForNode(n, raw); err == nil {
								baseDoc := js.documentNodeForURL(n)
								if baseDoc == nil {
									baseDoc = js.Root
								}
								if base := js.documentBaseURL(baseDoc); base != nil {
									if u.Scheme != base.Scheme || u.Host != base.Host {
										return goja.Null()
									}
								} else {
									return goja.Null()
								}
							}
						}
					}
					thisObj := call.This.ToObject(vm)
					if win := thisObj.Get("contentWindow"); win != nil && !goja.IsUndefined(win) && !goja.IsNull(win) {
						return win.ToObject(vm).Get("document")
					}
					return goja.Null()
				}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)
		}

		if e == "HTMLTemplateElement" {
			proto.DefineAccessorProperty("content",
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					thisObj := call.This.ToObject(vm)
					if cached := thisObj.Get("__templateContent"); cached != nil && !goja.IsUndefined(cached) && !goja.IsNull(cached) {
						return cached
					}
					n := js.unwrapNode(call.This)
					if n == nil {
						return goja.Null()
					}
					fragNode := &nodes.Node{
						DomSubtree: &html.Node{
							Type: html.NodeType(11),
							Data: "#document-fragment",
						},
						Wrappable:   true,
						IsSecondary: true,
					}
					fragNode.SetOwner(fragNode)
					for _, c := range n.Children {
						clone := c.Clone(true)
						clone.SetOwner(fragNode)
						fragNode.AppendChild(clone)
					}
					js.applyDeclarativeShadowRoots(fragNode)
					frag := js.wrapNode(fragNode)
					thisObj.Set("__templateContent", frag)
					return frag
				}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)
		}

		if e == "HTMLTemplateElement" {
			proto.DefineAccessorProperty("shadowRootMode",
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					n := js.unwrapNode(call.This)
					if n != nil {
						switch strings.ToLower(strings.TrimSpace(n.Attr("shadowrootmode"))) {
						case "open", "closed":
							return vm.ToValue(strings.ToLower(strings.TrimSpace(n.Attr("shadowrootmode"))))
						}
					}
					return vm.ToValue("")
				}),
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					n := js.unwrapNode(call.This)
					if n != nil {
						n.SetAttr("shadowrootmode", strings.ToLower(strings.TrimSpace(call.Argument(0).String())))
					}
					return goja.Undefined()
				}), goja.FLAG_TRUE, goja.FLAG_TRUE)
			defineBoolAttr("shadowRootDelegatesFocus", "shadowrootdelegatesfocus")
			defineBoolAttr("shadowRootClonable", "shadowrootclonable")
			defineBoolAttr("shadowRootSerializable", "shadowrootserializable")
		}

		if e == "HTMLCanvasElement" {
			defineStringAttr("width", "width")
			defineStringAttr("height", "height")
			proto.Set("getContext", func(call goja.FunctionCall) goja.Value {
				ctxType := strings.ToLower(call.Argument(0).String())
				if ctxType != "2d" {
					return goja.Null()
				}
				thisObj := call.This.ToObject(vm)
				if cached := thisObj.Get("__ctx2d"); cached != nil && !goja.IsUndefined(cached) && !goja.IsNull(cached) {
					return cached
				}

				ctx := vm.NewObject()
				ctx.Set("canvas", call.This)
				noop := func(call goja.FunctionCall) goja.Value { return goja.Undefined() }
				for _, fn := range []string{
					"save", "restore", "beginPath", "closePath", "moveTo", "lineTo",
					"stroke", "fill", "fillRect", "clearRect", "strokeRect", "arc",
					"rect", "drawImage", "fillText", "strokeText",
				} {
					ctx.Set(fn, noop)
				}
				ctx.Set("measureText", func(call goja.FunctionCall) goja.Value {
					text := call.Argument(0).String()
					m := vm.NewObject()
					m.Set("width", float64(len([]rune(text))*8))
					return m
				})

				thisObj.Set("__ctx2d", ctx)
				return ctx
			})
		}

		if e == "HTMLTitleElement" {
			proto.DefineAccessorProperty("text",
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					n := js.unwrapNode(call.This)
					if n == nil {
						return vm.ToValue("")
					}
					var b strings.Builder
					for _, c := range n.Children {
						if c.Type() == html.TextNode {
							b.WriteString(c.Data())
						}
					}
					return vm.ToValue(b.String())
				}),
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					n := js.unwrapNode(call.This)
					if n != nil {
						n.SetInnerText(call.Argument(0).String())
					}
					return goja.Undefined()
				}), goja.FLAG_TRUE, goja.FLAG_TRUE)
		}

		if e == "HTMLMetaElement" {
			defineStringAttr("name", "name")
			defineStringAttr("content", "content")
			defineStringAttr("httpEquiv", "http-equiv")
			defineStringAttr("charset", "charset")
		}

		if e == "HTMLDataListElement" {
			proto.DefineAccessorProperty("options",
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					n := js.unwrapNode(call.This)
					if n == nil {
						return goja.Undefined()
					}
					return js.wrapHTMLOptionsCollection(n)
				}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)
		}

		if e == "HTMLOptGroupElement" {
			defineStringAttr("label", "label")
			defineBoolAttr("disabled", "disabled")
		}

		if e == "HTMLLabelElement" {
			defineStringAttr("htmlFor", "for")
			proto.DefineAccessorProperty("control",
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					n := js.unwrapNode(call.This)
					if n == nil {
						return goja.Null()
					}

					if id := strings.TrimSpace(n.Attr("for")); id != "" {
						if doc := n.OwnerDocument(); doc != nil {
							if tgt := js.findByID(doc, id); tgt != nil {
								return js.wrapNode(tgt)
							}
						}
						return goja.Null()
					}

					var findLabelable func(cur *nodes.Node) *nodes.Node
					findLabelable = func(cur *nodes.Node) *nodes.Node {
						for _, c := range cur.Children {
							if c.Type() == html.ElementNode {
								switch strings.ToLower(c.Data()) {
								case "button", "input", "meter", "output", "progress", "select", "textarea":
									return c
								}
							}
							if found := findLabelable(c); found != nil {
								return found
							}
						}
						return nil
					}

					if ctrl := findLabelable(n); ctrl != nil {
						return js.wrapNode(ctrl)
					}
					return goja.Null()
				}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)
		}

		if e == "HTMLFieldSetElement" {
			proto.DefineAccessorProperty("willValidate",
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					return vm.ToValue(false)
				}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)
			defineBoolAttr("disabled", "disabled")
			proto.DefineAccessorProperty("elements",
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					n := js.unwrapNode(call.This)
					if n == nil {
						return goja.Null()
					}
					return js.wrapLiveHTMLCollection(n, func(c *nodes.Node) bool {
						if c.Type() != html.ElementNode {
							return false
						}
						switch strings.ToLower(c.Data()) {
						case "button", "fieldset", "input", "object", "output", "select", "textarea":
						default:
							return false
						}
						for p := c.ParentNode(); p != nil; p = p.ParentNode() {
							if p == n {
								return true
							}
						}
						return false
					}, true)
				}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)
		}

		if e == "HTMLMapElement" {
			defineStringAttr("name", "name")
			proto.DefineAccessorProperty("areas",
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					n := js.unwrapNode(call.This)
					if n == nil {
						return goja.Null()
					}
					return js.wrapLiveHTMLCollection(n, func(c *nodes.Node) bool {
						return c.Type() == html.ElementNode && strings.ToLower(c.Data()) == "area"
					}, true)
				}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)
		}

		if e == "HTMLDetailsElement" {
			defineBoolAttr("open", "open")
		}

		if e == "HTMLDialogElement" {
			defineBoolAttr("open", "open")
			proto.DefineAccessorProperty("returnValue",
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					n := js.unwrapNode(call.This)
					if n == nil {
						return vm.ToValue("")
					}
					return vm.ToValue(n.Attr("returnValue"))
				}),
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					n := js.unwrapNode(call.This)
					if n != nil {
						n.SetAttr("returnValue", call.Argument(0).String())
					}
					return goja.Undefined()
				}), goja.FLAG_TRUE, goja.FLAG_TRUE)
			proto.Set("show", func(call goja.FunctionCall) goja.Value {
				n := js.unwrapNode(call.This)
				if n != nil {
					n.SetAttr("open", "open")
				}
				return goja.Undefined()
			})
			proto.Set("showModal", func(call goja.FunctionCall) goja.Value {
				n := js.unwrapNode(call.This)
				if n != nil {
					n.SetAttr("open", "open")
					if js.topLayer == nil {
						js.topLayer = make(map[*nodes.Node]bool)
					}
					js.topLayer[n] = true
					if js.modalDialogs == nil {
						js.modalDialogs = make(map[*nodes.Node]bool)
					}
					js.modalDialogs[n] = true
					js.markDirty()
				}
				return goja.Undefined()
			})
			proto.Set("close", func(call goja.FunctionCall) goja.Value {
				n := js.unwrapNode(call.This)
				if n != nil {
					if len(call.Arguments) > 0 && !goja.IsUndefined(call.Argument(0)) {
						n.SetAttr("returnValue", call.Argument(0).String())
					}
					n.RemoveAttribute("open")
					delete(js.topLayer, n)
					delete(js.modalDialogs, n)
					js.markDirty()
				}
				return goja.Undefined()
			})
		}

		if e == "HTMLEmbedElement" {
			defineResolvedURLAttr("src", "src")
			defineStringAttr("type", "type")
			defineStringAttr("width", "width")
			defineStringAttr("height", "height")
		}

		if e == "HTMLObjectElement" {
			proto.DefineAccessorProperty("willValidate",
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					return vm.ToValue(false)
				}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)
			defineResolvedURLAttr("data", "data")
			defineStringAttr("type", "type")
			defineStringAttr("name", "name")
			defineStringAttr("width", "width")
			defineStringAttr("height", "height")
		}

		if e == "HTMLParamElement" {
			defineStringAttr("name", "name")
			defineStringAttr("value", "value")
		}

		if e == "HTMLSourceElement" {
			defineResolvedURLAttr("src", "src")
			defineStringAttr("type", "type")
			defineStringAttr("srcset", "srcset")
			defineStringAttr("sizes", "sizes")
		}

		if e == "HTMLTrackElement" {
			defineResolvedURLAttr("src", "src")
			defineStringAttr("srclang", "srclang")
			defineStringAttr("label", "label")
			defineBoolAttr("default", "default")
			proto.DefineAccessorProperty("kind",
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					n := js.unwrapNode(call.This)
					if n == nil {
						return vm.ToValue("subtitles")
					}
					k := n.Attr("kind")
					if k == "" {
						return vm.ToValue("subtitles")
					}
					return vm.ToValue(k)
				}),
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					n := js.unwrapNode(call.This)
					if n != nil {
						n.SetAttr("kind", call.Argument(0).String())
					}
					return goja.Undefined()
				}), goja.FLAG_TRUE, goja.FLAG_TRUE)
		}

		if e == "HTMLMediaElement" {
			mediaConstants := map[string]int{
				"NETWORK_EMPTY": 0, "NETWORK_IDLE": 1, "NETWORK_LOADING": 2, "NETWORK_NO_SOURCE": 3,
				"HAVE_NOTHING": 0, "HAVE_METADATA": 1, "HAVE_CURRENT_DATA": 2, "HAVE_FUTURE_DATA": 3, "HAVE_ENOUGH_DATA": 4,
			}
			for k, v := range mediaConstants {
				proto.Set(k, v)
				if ctor := vm.Get("HTMLMediaElement"); ctor != nil && !goja.IsUndefined(ctor) && !goja.IsNull(ctor) {
					ctor.ToObject(vm).Set(k, v)
				}
			}
			proto.DefineAccessorProperty("networkState",
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					n := js.unwrapNode(call.This)
					if n == nil {
						return vm.ToValue(0)
					}
					if strings.TrimSpace(n.Attr("src")) != "" {
						return vm.ToValue(2)
					}
					hasSource := false
					hasUsable := false
					for _, c := range n.Children {
						if c.Type() == html.ElementNode && strings.EqualFold(c.Data(), "source") {
							hasSource = true
							if strings.TrimSpace(c.Attr("src")) != "" {
								hasUsable = true
							}
						}
					}
					if !hasSource {
						return vm.ToValue(0)
					}
					if hasUsable {
						return vm.ToValue(2)
					}
					return vm.ToValue(3)
				}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)
		}
		if e == "HTMLVideoElement" || e == "HTMLAudioElement" {
			if media := js.protos["HTMLMediaElement"]; media != nil {
				proto.SetPrototype(media)
			}
			defineResolvedURLAttr("src", "src")
			proto.DefineAccessorProperty("currentTime",
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					thisObj := call.This.ToObject(vm)
					if v := thisObj.Get("__currentTime"); v != nil && !goja.IsUndefined(v) {
						return v
					}
					return vm.ToValue(float64(0))
				}),
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					thisObj := call.This.ToObject(vm)
					thisObj.Set("__currentTime", call.Argument(0).ToFloat())
					return goja.Undefined()
				}), goja.FLAG_TRUE, goja.FLAG_TRUE)
			proto.DefineAccessorProperty("paused",
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					thisObj := call.This.ToObject(vm)
					if v := thisObj.Get("__paused"); v != nil && !goja.IsUndefined(v) {
						return vm.ToValue(v.ToBoolean())
					}
					return vm.ToValue(true)
				}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)
			proto.DefineAccessorProperty("muted",
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					thisObj := call.This.ToObject(vm)
					if v := thisObj.Get("__muted"); v != nil && !goja.IsUndefined(v) {
						return vm.ToValue(v.ToBoolean())
					}
					return vm.ToValue(false)
				}),
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					thisObj := call.This.ToObject(vm)
					thisObj.Set("__muted", call.Argument(0).ToBoolean())
					return goja.Undefined()
				}), goja.FLAG_TRUE, goja.FLAG_TRUE)
			proto.Set("play", func(call goja.FunctionCall) goja.Value {
				thisObj := call.This.ToObject(vm)
				thisObj.Set("__paused", false)
				if p, err := vm.RunString("Promise.resolve(undefined)"); err == nil {
					return p
				}
				return goja.Undefined()
			})
			proto.Set("pause", func(call goja.FunctionCall) goja.Value {
				thisObj := call.This.ToObject(vm)
				thisObj.Set("__paused", true)
				return goja.Undefined()
			})
			proto.Set("load", func(call goja.FunctionCall) goja.Value {
				return goja.Undefined()
			})
		}

		if e == "HTMLVideoElement" {
			defineStringAttr("width", "width")
			defineStringAttr("height", "height")
		}

		if e == "HTMLProgressElement" {
			proto.DefineAccessorProperty("max",
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					n := js.unwrapNode(call.This)
					if n == nil {
						return vm.ToValue(float64(1))
					}
					if raw := strings.TrimSpace(n.Attr("max")); raw != "" {
						if f, err := strconv.ParseFloat(raw, 64); err == nil && f > 0 {
							return vm.ToValue(f)
						}
					}
					return vm.ToValue(float64(1))
				}),
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					n := js.unwrapNode(call.This)
					if n != nil {
						n.SetAttr("max", strconv.FormatFloat(call.Argument(0).ToFloat(), 'f', -1, 64))
					}
					return goja.Undefined()
				}), goja.FLAG_TRUE, goja.FLAG_TRUE)
			proto.DefineAccessorProperty("value",
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					n := js.unwrapNode(call.This)
					if n == nil {
						return vm.ToValue(float64(0))
					}
					max := float64(1)
					if raw := strings.TrimSpace(n.Attr("max")); raw != "" {
						if f, err := strconv.ParseFloat(raw, 64); err == nil && f > 0 {
							max = f
						}
					}
					v := float64(0)
					if raw := strings.TrimSpace(n.Attr("value")); raw != "" {
						if f, err := strconv.ParseFloat(raw, 64); err == nil {
							v = f
						}
					}
					if v < 0 {
						v = 0
					}
					if v > max {
						v = max
					}
					return vm.ToValue(v)
				}),
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					n := js.unwrapNode(call.This)
					if n != nil {
						n.SetAttr("value", strconv.FormatFloat(call.Argument(0).ToFloat(), 'f', -1, 64))
					}
					return goja.Undefined()
				}), goja.FLAG_TRUE, goja.FLAG_TRUE)
			proto.DefineAccessorProperty("position",
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					n := js.unwrapNode(call.This)
					if n == nil || !n.HasAttr("value") {
						return vm.ToValue(float64(-1))
					}
					max := float64(1)
					if raw := strings.TrimSpace(n.Attr("max")); raw != "" {
						if f, err := strconv.ParseFloat(raw, 64); err == nil && f > 0 {
							max = f
						}
					}
					v := float64(0)
					if raw := strings.TrimSpace(n.Attr("value")); raw != "" {
						if f, err := strconv.ParseFloat(raw, 64); err == nil {
							v = f
						}
					}
					if v < 0 {
						v = 0
					}
					if v > max {
						v = max
					}
					return vm.ToValue(v / max)
				}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)
		}

		if e == "HTMLMeterElement" {
			defineNumberAttr := func(prop, attr string, def float64) {
				proto.DefineAccessorProperty(prop,
					vm.ToValue(func(call goja.FunctionCall) goja.Value {
						n := js.unwrapNode(call.This)
						if n == nil {
							return vm.ToValue(def)
						}
						if raw := strings.TrimSpace(n.Attr(attr)); raw != "" {
							if f, err := strconv.ParseFloat(raw, 64); err == nil {
								return vm.ToValue(f)
							}
						}
						return vm.ToValue(def)
					}),
					vm.ToValue(func(call goja.FunctionCall) goja.Value {
						n := js.unwrapNode(call.This)
						if n != nil {
							n.SetAttr(attr, strconv.FormatFloat(call.Argument(0).ToFloat(), 'f', -1, 64))
						}
						return goja.Undefined()
					}), goja.FLAG_TRUE, goja.FLAG_TRUE)
			}
			defineNumberAttr("value", "value", 0)
			defineNumberAttr("min", "min", 0)
			defineNumberAttr("max", "max", 1)
			defineNumberAttr("low", "low", 0)
			defineNumberAttr("high", "high", 1)
			defineNumberAttr("optimum", "optimum", 0.5)
		}

		if e == "HTMLOListElement" {
			proto.DefineAccessorProperty("start",
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					n := js.unwrapNode(call.This)
					if n == nil {
						return vm.ToValue(int64(1))
					}
					if raw := strings.TrimSpace(n.Attr("start")); raw != "" {
						if i, err := strconv.ParseInt(raw, 10, 64); err == nil {
							return vm.ToValue(i)
						}
					}
					return vm.ToValue(int64(1))
				}),
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					n := js.unwrapNode(call.This)
					if n != nil {
						n.SetAttr("start", strconv.FormatInt(call.Argument(0).ToInteger(), 10))
					}
					return goja.Undefined()
				}), goja.FLAG_TRUE, goja.FLAG_TRUE)
			defineBoolAttr("reversed", "reversed")
			defineStringAttr("type", "type")
		}

		if e == "HTMLLIElement" {
			proto.DefineAccessorProperty("value",
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					n := js.unwrapNode(call.This)
					if n == nil {
						return vm.ToValue(int64(0))
					}
					if raw := strings.TrimSpace(n.Attr("value")); raw != "" {
						if i, err := strconv.ParseInt(raw, 10, 64); err == nil {
							return vm.ToValue(i)
						}
					}
					return vm.ToValue(int64(0))
				}),
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					n := js.unwrapNode(call.This)
					if n != nil {
						n.SetAttr("value", strconv.FormatInt(call.Argument(0).ToInteger(), 10))
					}
					return goja.Undefined()
				}), goja.FLAG_TRUE, goja.FLAG_TRUE)
			defineStringAttr("type", "type")
		}

		if e == "HTMLQuoteElement" {
			defineResolvedURLAttr("cite", "cite")
		}

		if e == "HTMLModElement" {
			defineResolvedURLAttr("cite", "cite")
			defineStringAttr("dateTime", "datetime")
		}

		if e == "HTMLMenuElement" {
			defineStringAttr("type", "type")
			defineStringAttr("label", "label")
		}

		if e == "HTMLOutputElement" {
			proto.DefineAccessorProperty("willValidate",
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					return vm.ToValue(false)
				}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)
			defineStringAttr("name", "name")
			defineStringAttr("htmlFor", "for")
			proto.DefineAccessorProperty("type",
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					return vm.ToValue("output")
				}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)
			proto.DefineAccessorProperty("value",
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					n := js.unwrapNode(call.This)
					if n == nil {
						return vm.ToValue("")
					}
					if n.HasAttr("value") {
						return vm.ToValue(n.Attr("value"))
					}
					return vm.ToValue(n.InnerText())
				}),
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					n := js.unwrapNode(call.This)
					if n != nil {
						v := call.Argument(0).String()
						n.SetAttr("value", v)
						n.SetInnerText(v)
					}
					return goja.Undefined()
				}), goja.FLAG_TRUE, goja.FLAG_TRUE)
			proto.DefineAccessorProperty("defaultValue",
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					thisObj := call.This.ToObject(vm)
					if dv := thisObj.Get("__defaultValue"); dv != nil && !goja.IsUndefined(dv) {
						return dv
					}
					n := js.unwrapNode(call.This)
					if n == nil {
						return vm.ToValue("")
					}
					return vm.ToValue(n.InnerText())
				}),
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					thisObj := call.This.ToObject(vm)
					thisObj.Set("__defaultValue", call.Argument(0).String())
					return goja.Undefined()
				}), goja.FLAG_TRUE, goja.FLAG_TRUE)
		}

		if e == "HTMLLegendElement" {
			proto.DefineAccessorProperty("form",
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					n := js.unwrapNode(call.This)
					if n == nil {
						return goja.Null()
					}
					if fs := n.Ancestor("fieldset"); fs != nil {
						if f := fs.Ancestor("form"); f != nil {
							return js.wrapNode(f)
						}
					}
					return goja.Null()
				}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)
		}

		if e == "HTMLTableColElement" {
			proto.DefineAccessorProperty("span",
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					n := js.unwrapNode(call.This)
					if n == nil {
						return vm.ToValue(int64(1))
					}
					if raw := strings.TrimSpace(n.Attr("span")); raw != "" {
						if i, err := strconv.ParseInt(raw, 10, 64); err == nil && i > 0 {
							return vm.ToValue(i)
						}
					}
					return vm.ToValue(int64(1))
				}),
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					n := js.unwrapNode(call.This)
					if n != nil {
						i := call.Argument(0).ToInteger()
						if i < 1 {
							i = 1
						}
						n.SetAttr("span", strconv.FormatInt(i, 10))
					}
					return goja.Undefined()
				}), goja.FLAG_TRUE, goja.FLAG_TRUE)
		}

		if e == "HTMLTableSectionElement" {
			proto.DefineAccessorProperty("rows",
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					n := js.unwrapNode(call.This)
					if n == nil {
						return goja.Undefined()
					}
					var rows []*nodes.Node
					for _, c := range n.Children {
						if c.Data() == "tr" {
							rows = append(rows, c)
						}
					}
					return js.wrapNodeList(rows)
				}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

			proto.Set("insertRow", func(call goja.FunctionCall) goja.Value {
				n := js.unwrapNode(call.This)
				if n == nil {
					return goja.Undefined()
				}
				var rows []*nodes.Node
				for _, c := range n.Children {
					if c.Data() == "tr" {
						rows = append(rows, c)
					}
				}
				index := -1
				if len(call.Arguments) > 0 {
					index = int(call.Argument(0).ToInteger())
				}
				if index < -1 || index > len(rows) {
					js.throwDOMException("IndexSizeError", "Index out of bounds")
					return goja.Undefined()
				}
				tr := &nodes.Node{
					DomSubtree: &html.Node{
						Type: html.ElementNode,
						Data: "tr",
					},
					Children: make([]*nodes.Node, 0),
				}
				if index == -1 || index == len(rows) {
					n.AppendChild(tr)
				} else {
					n.InsertBefore(tr, rows[index])
				}
				return js.wrapNode(tr)
			})

			proto.Set("deleteRow", func(call goja.FunctionCall) goja.Value {
				n := js.unwrapNode(call.This)
				if n == nil {
					return goja.Undefined()
				}
				var rows []*nodes.Node
				for _, c := range n.Children {
					if c.Data() == "tr" {
						rows = append(rows, c)
					}
				}
				index := int(call.Argument(0).ToInteger())
				if index == -1 {
					index = len(rows) - 1
				}
				if index < 0 || index >= len(rows) {
					js.throwDOMException("IndexSizeError", "Index out of bounds")
					return goja.Undefined()
				}
				n.RemoveChild(rows[index])
				return goja.Undefined()
			})
		}

		if e == "HTMLTableCellElement" || e == "HTMLTableDataCellElement" || e == "HTMLTableHeaderCellElement" {
			proto.DefineAccessorProperty("cellIndex",
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					n := js.unwrapNode(call.This)
					if n == nil || n.ParentNode() == nil {
						return vm.ToValue(int64(-1))
					}
					idx := 0
					for _, c := range n.ParentNode().Children {
						if c.Data() == "td" || c.Data() == "th" {
							if c == n {
								return vm.ToValue(int64(idx))
							}
							idx++
						}
					}
					return vm.ToValue(int64(-1))
				}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

			defineSpanAttr := func(prop, attr string) {
				proto.DefineAccessorProperty(prop,
					vm.ToValue(func(call goja.FunctionCall) goja.Value {
						n := js.unwrapNode(call.This)
						if n == nil {
							return vm.ToValue(int64(1))
						}
						if raw := strings.TrimSpace(n.Attr(attr)); raw != "" {
							if i, err := strconv.ParseInt(raw, 10, 64); err == nil && i > 0 {
								return vm.ToValue(i)
							}
						}
						return vm.ToValue(int64(1))
					}),
					vm.ToValue(func(call goja.FunctionCall) goja.Value {
						n := js.unwrapNode(call.This)
						if n != nil {
							i := call.Argument(0).ToInteger()
							if i < 1 {
								i = 1
							}
							n.SetAttr(attr, strconv.FormatInt(i, 10))
						}
						return goja.Undefined()
					}), goja.FLAG_TRUE, goja.FLAG_TRUE)
			}
			defineSpanAttr("colSpan", "colspan")
			defineSpanAttr("rowSpan", "rowspan")
			defineStringAttr("headers", "headers")
			defineStringAttr("scope", "scope")
			if e == "HTMLTableHeaderCellElement" {
				defineStringAttr("abbr", "abbr")
			}
		}

		if e == "HTMLTableElement" {
			findChild := func(n *nodes.Node, tag string) *nodes.Node {
				for _, c := range n.Children {
					if c.Data() == tag {
						return c
					}
				}
				return nil
			}
			newElem := func(tag string) *nodes.Node {
				return &nodes.Node{
					DomSubtree: &html.Node{
						Type: html.ElementNode,
						Data: tag,
					},
					Children: make([]*nodes.Node, 0),
				}
			}

			proto.DefineAccessorProperty("caption",
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					n := js.unwrapNode(call.This)
					if n == nil {
						return goja.Null()
					}
					if c := findChild(n, "caption"); c != nil {
						return js.wrapNode(c)
					}
					return goja.Null()
				}),
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					n := js.unwrapNode(call.This)
					if n == nil {
						return goja.Undefined()
					}
					if old := findChild(n, "caption"); old != nil {
						n.RemoveChild(old)
					}
					arg := call.Argument(0)
					if goja.IsNull(arg) || goja.IsUndefined(arg) {
						return goja.Undefined()
					}
					node := js.unwrapNode(arg)
					if node != nil && node.Data() == "caption" {
						n.InsertBefore(node, n.FirstChild())
					}
					return goja.Undefined()
				}), goja.FLAG_TRUE, goja.FLAG_TRUE)

			proto.DefineAccessorProperty("tHead",
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					n := js.unwrapNode(call.This)
					if n == nil {
						return goja.Null()
					}
					if c := findChild(n, "thead"); c != nil {
						return js.wrapNode(c)
					}
					return goja.Null()
				}),
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					n := js.unwrapNode(call.This)
					if n == nil {
						return goja.Undefined()
					}
					if old := findChild(n, "thead"); old != nil {
						n.RemoveChild(old)
					}
					arg := call.Argument(0)
					if goja.IsNull(arg) || goja.IsUndefined(arg) {
						return goja.Undefined()
					}
					node := js.unwrapNode(arg)
					if node != nil && node.Data() == "thead" {
						if cap := findChild(n, "caption"); cap != nil {
							n.InsertBefore(node, cap.NextSibling())
						} else if n.FirstChild() != nil {
							n.InsertBefore(node, n.FirstChild())
						} else {
							n.AppendChild(node)
						}
					}
					return goja.Undefined()
				}), goja.FLAG_TRUE, goja.FLAG_TRUE)

			proto.DefineAccessorProperty("tFoot",
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					n := js.unwrapNode(call.This)
					if n == nil {
						return goja.Null()
					}
					if c := findChild(n, "tfoot"); c != nil {
						return js.wrapNode(c)
					}
					return goja.Null()
				}),
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					n := js.unwrapNode(call.This)
					if n == nil {
						return goja.Undefined()
					}
					if old := findChild(n, "tfoot"); old != nil {
						n.RemoveChild(old)
					}
					arg := call.Argument(0)
					if goja.IsNull(arg) || goja.IsUndefined(arg) {
						return goja.Undefined()
					}
					node := js.unwrapNode(arg)
					if node != nil && node.Data() == "tfoot" {
						n.AppendChild(node)
					}
					return goja.Undefined()
				}), goja.FLAG_TRUE, goja.FLAG_TRUE)

			proto.Set("createCaption", func(call goja.FunctionCall) goja.Value {
				n := js.unwrapNode(call.This)
				if n == nil {
					return goja.Undefined()
				}
				if c := findChild(n, "caption"); c != nil {
					return js.wrapNode(c)
				}
				c := newElem("caption")
				if n.FirstChild() != nil {
					n.InsertBefore(c, n.FirstChild())
				} else {
					n.AppendChild(c)
				}
				return js.wrapNode(c)
			})
			proto.Set("deleteCaption", func(call goja.FunctionCall) goja.Value {
				n := js.unwrapNode(call.This)
				if n == nil {
					return goja.Undefined()
				}
				if c := findChild(n, "caption"); c != nil {
					n.RemoveChild(c)
				}
				return goja.Undefined()
			})
			proto.Set("createTHead", func(call goja.FunctionCall) goja.Value {
				n := js.unwrapNode(call.This)
				if n == nil {
					return goja.Undefined()
				}
				if h := findChild(n, "thead"); h != nil {
					return js.wrapNode(h)
				}
				h := newElem("thead")
				if cap := findChild(n, "caption"); cap != nil && cap.NextSibling() != nil {
					n.InsertBefore(h, cap.NextSibling())
				} else if cap != nil {
					n.AppendChild(h)
				} else if n.FirstChild() != nil {
					n.InsertBefore(h, n.FirstChild())
				} else {
					n.AppendChild(h)
				}
				return js.wrapNode(h)
			})
			proto.Set("deleteTHead", func(call goja.FunctionCall) goja.Value {
				n := js.unwrapNode(call.This)
				if n == nil {
					return goja.Undefined()
				}
				if h := findChild(n, "thead"); h != nil {
					n.RemoveChild(h)
				}
				return goja.Undefined()
			})
			proto.Set("createTFoot", func(call goja.FunctionCall) goja.Value {
				n := js.unwrapNode(call.This)
				if n == nil {
					return goja.Undefined()
				}
				if f := findChild(n, "tfoot"); f != nil {
					return js.wrapNode(f)
				}
				f := newElem("tfoot")
				n.AppendChild(f)
				return js.wrapNode(f)
			})
			proto.Set("deleteTFoot", func(call goja.FunctionCall) goja.Value {
				n := js.unwrapNode(call.This)
				if n == nil {
					return goja.Undefined()
				}
				if f := findChild(n, "tfoot"); f != nil {
					n.RemoveChild(f)
				}
				return goja.Undefined()
			})

			proto.DefineAccessorProperty("rows",
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					n := js.unwrapNode(call.This)
					if n == nil {
						return goja.Undefined()
					}
					var rows []*nodes.Node
					for _, c := range n.Children {
						if c.Data() == "tr" {
							rows = append(rows, c)
						} else if c.Data() == "tbody" || c.Data() == "thead" || c.Data() == "tfoot" {
							for _, cc := range c.Children {
								if cc.Data() == "tr" {
									rows = append(rows, cc)
								}
							}
						}
					}
					return js.wrapNodeList(rows)
				}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

			proto.Set("insertRow", func(call goja.FunctionCall) goja.Value {
				n := js.unwrapNode(call.This)
				if n == nil {
					return goja.Undefined()
				}

				// Get flattened rows
				var rows []*nodes.Node
				for _, c := range n.Children {
					if c.Data() == "tr" {
						rows = append(rows, c)
					} else if c.Data() == "tbody" || c.Data() == "thead" || c.Data() == "tfoot" {
						for _, cc := range c.Children {
							if cc.Data() == "tr" {
								rows = append(rows, cc)
							}
						}
					}
				}

				index := -1
				if len(call.Arguments) > 0 {
					index = int(call.Argument(0).ToInteger())
				}

				if index < -1 || index > len(rows) {
					js.throwDOMException("IndexSizeError", "Index out of bounds")
					return goja.Undefined()
				}

				// Create new TR
				tr := &nodes.Node{
					DomSubtree: &html.Node{
						Type: html.ElementNode,
						Data: "tr",
					},
					Children: make([]*nodes.Node, 0),
				}

				if index == -1 || index == len(rows) {
					// Append to last tbody or table
					var target *nodes.Node
					for i := len(n.Children) - 1; i >= 0; i-- {
						c := n.Children[i]
						if c.Data() == "tbody" {
							target = c
							break
						}
					}
					if target == nil {
						// Create tbody if missing? Spec says so, but for now just append to table
						target = n
					}
					target.AppendChild(tr)
				} else {
					targetRow := rows[index]
					targetRow.ParentNode().InsertBefore(tr, targetRow)
				}
				return js.wrapNode(tr)
			})

			proto.Set("deleteRow", func(call goja.FunctionCall) goja.Value {
				n := js.unwrapNode(call.This)
				if n == nil {
					return goja.Undefined()
				}

				// Get flattened rows
				var rows []*nodes.Node
				for _, c := range n.Children {
					if c.Data() == "tr" {
						rows = append(rows, c)
					} else if c.Data() == "tbody" || c.Data() == "thead" || c.Data() == "tfoot" {
						for _, cc := range c.Children {
							if cc.Data() == "tr" {
								rows = append(rows, cc)
							}
						}
					}
				}

				index := int(call.Argument(0).ToInteger())
				if index == -1 {
					index = len(rows) - 1
				}

				if index < 0 || index >= len(rows) {
					js.throwDOMException("IndexSizeError", "Index out of bounds")
					return goja.Undefined()
				}
				row := rows[index]
				row.ParentNode().RemoveChild(row)
				return goja.Undefined()
			})
		}
		if e == "HTMLTableRowElement" {
			proto.DefineAccessorProperty("cells",
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					n := js.unwrapNode(call.This)
					if n == nil {
						return goja.Undefined()
					}
					var cells []*nodes.Node
					for _, c := range n.Children {
						if c.Data() == "td" || c.Data() == "th" {
							cells = append(cells, c)
						}
					}
					return js.wrapNodeList(cells)
				}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

			proto.Set("insertCell", func(call goja.FunctionCall) goja.Value {
				n := js.unwrapNode(call.This)
				if n == nil {
					return goja.Undefined()
				}

				var cells []*nodes.Node
				for _, c := range n.Children {
					if c.Data() == "td" || c.Data() == "th" {
						cells = append(cells, c)
					}
				}

				index := -1
				if len(call.Arguments) > 0 {
					index = int(call.Argument(0).ToInteger())
				}

				if index < -1 || index > len(cells) {
					js.throwDOMException("IndexSizeError", "Index out of bounds")
					return goja.Undefined()
				}

				td := &nodes.Node{
					DomSubtree: &html.Node{
						Type: html.ElementNode,
						Data: "td",
					},
					Children: make([]*nodes.Node, 0),
				}

				if index == -1 || index == len(cells) {
					n.AppendChild(td)
				} else {
					n.InsertBefore(td, cells[index])
				}
				return js.wrapNode(td)
			})

			proto.Set("deleteCell", func(call goja.FunctionCall) goja.Value {
				n := js.unwrapNode(call.This)
				if n == nil {
					return goja.Undefined()
				}

				var cells []*nodes.Node
				for _, c := range n.Children {
					if c.Data() == "td" || c.Data() == "th" {
						cells = append(cells, c)
					}
				}

				index := int(call.Argument(0).ToInteger())
				if index == -1 {
					index = len(cells) - 1
				}

				if index < 0 || index >= len(cells) {
					js.throwDOMException("IndexSizeError", "Index out of bounds")
					return goja.Undefined()
				}
				cell := cells[index]
				n.RemoveChild(cell)
				return goja.Undefined()
			})
		}

		if e == "HTMLImageElement" {
			proto.DefineAccessorProperty("complete",
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					return vm.ToValue(true)
				}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

			proto.DefineAccessorProperty("naturalWidth",
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					return vm.ToValue(0)
				}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

			proto.DefineAccessorProperty("naturalHeight",
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					return vm.ToValue(0)
				}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

			proto.DefineAccessorProperty("src",
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					n := js.unwrapNode(call.This)
					if n != nil {
						raw := js.stripURLChars(n.Attr("src"))
						if u, err := js.resolveURLForNode(n, raw); err == nil {
							return vm.ToValue(u.String())
						}
						return vm.ToValue(raw)
					}
					return goja.Null()
				}),
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					n := js.unwrapNode(call.This)
					if n != nil {
						n.SetAttr("src", call.Argument(0).String())
					}
					return goja.Undefined()
				}), goja.FLAG_TRUE, goja.FLAG_TRUE)

			proto.DefineAccessorProperty("alt",
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					n := js.unwrapNode(call.This)
					if n != nil {
						return vm.ToValue(n.Attr("alt"))
					}
					return goja.Null()
				}),
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					n := js.unwrapNode(call.This)
					if n != nil {
						n.SetAttr("alt", call.Argument(0).String())
					}
					return goja.Undefined()
				}), goja.FLAG_TRUE, goja.FLAG_TRUE)

			proto.DefineAccessorProperty("width",
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					n := js.unwrapNode(call.This)
					if n != nil {
						return vm.ToValue(n.Attr("width"))
					}
					return goja.Null()
				}),
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					n := js.unwrapNode(call.This)
					if n != nil {
						n.SetAttr("width", call.Argument(0).String())
					}
					return goja.Undefined()
				}), goja.FLAG_TRUE, goja.FLAG_TRUE)

			proto.DefineAccessorProperty("height",
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					n := js.unwrapNode(call.This)
					if n != nil {
						return vm.ToValue(n.Attr("height"))
					}
					return goja.Null()
				}),
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					n := js.unwrapNode(call.This)
					if n != nil {
						n.SetAttr("height", call.Argument(0).String())
					}
					return goja.Undefined()
				}), goja.FLAG_TRUE, goja.FLAG_TRUE)
		}
		if e == "HTMLFormElement" {
			proto.Set("checkValidity", func(call goja.FunctionCall) goja.Value {
				n := js.unwrapNode(call.This)
				return vm.ToValue(js.checkFormValidity(n, false))
			})
			proto.Set("reportValidity", func(call goja.FunctionCall) goja.Value {
				n := js.unwrapNode(call.This)
				return vm.ToValue(js.checkFormValidity(n, true))
			})
			proto.DefineAccessorProperty("noValidate",
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					n := js.unwrapNode(call.This)
					return vm.ToValue(n != nil && n.HasAttr("novalidate"))
				}),
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					n := js.unwrapNode(call.This)
					if n != nil {
						if call.Argument(0).ToBoolean() {
							n.SetAttr("novalidate", "")
						} else {
							n.RemoveAttribute("novalidate")
						}
						js.handleElementAttributeMutation(n, "novalidate")
					}
					return goja.Undefined()
				}), goja.FLAG_TRUE, goja.FLAG_TRUE)
			proto.Set("submit", func(call goja.FunctionCall) goja.Value {
				n := js.unwrapNode(call.This)
				if n != nil {
					js.dispatchFormDataEvent(n, js.constructFormDataSet(n, nil))
				}
				if n != nil && js.OnSubmit != nil {
					js.OnSubmit(n, nil)
				}
				return goja.Undefined()
			})
			proto.Set("reset", func(call goja.FunctionCall) goja.Value {
				n := js.unwrapNode(call.This)
				js.requestFormReset(n)
				return goja.Undefined()
			})
			proto.DefineAccessorProperty("action",
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					n := js.unwrapNode(call.This)
					if n != nil {
						raw := js.stripURLChars(n.Attr("action"))
						if u, err := js.resolveURLForNode(n, raw); err == nil {
							return vm.ToValue(u.String())
						}
						return vm.ToValue(raw)
					}
					return goja.Null()
				}),
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					n := js.unwrapNode(call.This)
					if n != nil {
						n.SetAttr("action", call.Argument(0).String())
					}
					return goja.Undefined()
				}), goja.FLAG_TRUE, goja.FLAG_TRUE)
			proto.DefineAccessorProperty("method",
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					n := js.unwrapNode(call.This)
					if n != nil {
						return vm.ToValue(strings.ToLower(n.Attr("method")))
					}
					return goja.Null()
				}),
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					n := js.unwrapNode(call.This)
					if n != nil {
						n.SetAttr("method", call.Argument(0).String())
					}
					return goja.Undefined()
				}), goja.FLAG_TRUE, goja.FLAG_TRUE)
			proto.DefineAccessorProperty("target",
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					n := js.unwrapNode(call.This)
					if n != nil {
						return vm.ToValue(n.Attr("target"))
					}
					return goja.Null()
				}),
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					n := js.unwrapNode(call.This)
					if n != nil {
						n.SetAttr("target", call.Argument(0).String())
					}
					return goja.Undefined()
				}), goja.FLAG_TRUE, goja.FLAG_TRUE)
			proto.DefineAccessorProperty("elements",
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					n := js.unwrapNode(call.This)
					if n == nil {
						return goja.Null()
					}
					this := call.This.ToObject(vm)
					if v := this.Get("__elementsCollection"); v != nil && !goja.IsUndefined(v) && !goja.IsNull(v) {
						return v
					}
					v := js.wrapFormControlsCollection(n)
					this.Set("__elementsCollection", v)
					return v
				}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)
			proto.DefineAccessorProperty("length",
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					n := js.unwrapNode(call.This)
					if n == nil {
						return vm.ToValue(0)
					}
					col := js.wrapFormControlsCollection(n)
					if obj, ok := col.(*goja.Object); ok {
						return obj.Get("length")
					}
					return vm.ToValue(0)
				}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)
		}
		if e == "HTMLInputElement" || e == "HTMLButtonElement" || e == "HTMLTextAreaElement" || e == "HTMLSelectElement" {
			proto.DefineAccessorProperty("name",
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					this := call.This.ToObject(vm)
					if raw := this.Get("__idlName"); raw != nil && !goja.IsUndefined(raw) && !goja.IsNull(raw) {
						return raw
					}
					n := js.unwrapNode(call.This)
					if n != nil {
						return vm.ToValue(n.Attr("name"))
					}
					return vm.ToValue("")
				}),
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					this := call.This.ToObject(vm)
					n := js.unwrapNode(call.This)
					if n != nil {
						arg := call.Argument(0)
						n.SetAttr("name", arg.String())
						this.Set("__idlName", arg)
					}
					return goja.Undefined()
				}), goja.FLAG_TRUE, goja.FLAG_TRUE)

			proto.DefineAccessorProperty("value",
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					this := call.This.ToObject(vm)
					n := js.unwrapNode(call.This)
					if n == nil {
						return vm.ToValue("")
					}
					if e == "HTMLSelectElement" {
						opts := selectOptionList(n)
						for _, c := range opts {
							if js.optionSelectedness(c) {
								if c.HasAttr("value") {
									return vm.ToValue(c.Attr("value"))
								}
								return vm.ToValue(c.InnerText())
							}
						}
						// Before any explicit selection the first option is
						// selected by default. Once selectedness has been
						// materialized (e.g. select.value = "missing") an
						// empty value means "nothing selected".
						if len(opts) > 0 && !js.selectHasSelectednessState(n) {
							c := opts[0]
							if c.HasAttr("value") {
								return vm.ToValue(c.Attr("value"))
							}
							return vm.ToValue(c.InnerText())
						}
						return vm.ToValue("")
					}
					if e == "HTMLInputElement" {
						return vm.ToValue(js.inputValue(n))
					}
					if e == "HTMLTextAreaElement" {
						return vm.ToValue(js.inputValue(n))
					}
					if raw := this.Get("__idlValue"); raw != nil && !goja.IsUndefined(raw) && !goja.IsNull(raw) {
						return raw
					}
					return vm.ToValue(n.Attr("value"))
				}),
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					this := call.This.ToObject(vm)
					n := js.unwrapNode(call.This)
					if n == nil {
						return goja.Undefined()
					}
					arg := call.Argument(0)
					val := arg.String()
					if e == "HTMLTextAreaElement" && goja.IsNull(arg) {
						val = ""
					}
					if e == "HTMLInputElement" && inputType(n) == "file" {
						if goja.IsNull(arg) || (arg != nil && !goja.IsUndefined(arg) && arg.Export() == "") {
							js.setInputValue(n, "")
							return goja.Undefined()
						}
						js.throwDOMException("InvalidStateError", "Cannot set the value of a file input")
					}
					if e == "HTMLSelectElement" {
						for _, c := range selectOptionList(n) {
							selected := c.Attr("value") == val
							if selected {
								c.SetAttr("selected", "selected")
							} else {
								c.RemoveAttribute("selected")
							}
							js.setOptionSelectedness(c, selected)
						}
					} else if e == "HTMLInputElement" || e == "HTMLTextAreaElement" {
						js.setInputValue(n, val)
					} else {
						this.Set("__idlValue", vm.ToValue(val))
						n.SetAttr("value", val)
					}
					return goja.Undefined()
				}), goja.FLAG_TRUE, goja.FLAG_TRUE)

			proto.DefineAccessorProperty("disabled",
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					n := js.unwrapNode(call.This)
					return vm.ToValue(n != nil && n.HasAttr("disabled"))
				}),
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					n := js.unwrapNode(call.This)
					if n != nil {
						if call.Argument(0).ToBoolean() {
							n.SetAttr("disabled", "disabled")
						} else {
							n.RemoveAttribute("disabled")
						}
					}
					return goja.Undefined()
				}), goja.FLAG_TRUE, goja.FLAG_TRUE)
		}
		if e == "HTMLInputElement" || e == "HTMLButtonElement" {
			proto.DefineAccessorProperty("type",
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					n := js.unwrapNode(call.This)
					if n != nil {
						res := n.Attr("type")
						if e == "HTMLButtonElement" && res == "" {
							return vm.ToValue("submit")
						}
						if e == "HTMLInputElement" && res == "" {
							return vm.ToValue("text")
						}
						return vm.ToValue(res)
					}
					return vm.ToValue("text")
				}),
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					n := js.unwrapNode(call.This)
					if n != nil {
						n.SetAttr("type", call.Argument(0).String())
						if e == "HTMLInputElement" {
							js.applyInputTypeChange(n)
						}
					}
					return goja.Undefined()
				}), goja.FLAG_TRUE, goja.FLAG_TRUE)
		}
		if e == "HTMLButtonElement" {
			proto.DefineAccessorProperty("command",
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					n := js.unwrapNode(call.This)
					if n == nil {
						return vm.ToValue("")
					}
					return vm.ToValue(js.buttonCommandValue(n))
				}),
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					n := js.unwrapNode(call.This)
					if n != nil {
						arg := call.Argument(0)
						val := ""
						if !goja.IsNull(arg) && !goja.IsUndefined(arg) {
							val = arg.String()
						}
						n.SetAttr("command", val)
						js.handleElementAttributeMutation(n, "command")
					}
					return goja.Undefined()
				}), goja.FLAG_TRUE, goja.FLAG_TRUE)
			proto.DefineAccessorProperty("commandForElement",
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					n := js.unwrapNode(call.This)
					return js.buttonCommandForElement(n, call.This.ToObject(vm))
				}),
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					n := js.unwrapNode(call.This)
					if n != nil {
						setButtonCommandForElement(js, call, n)
					}
					return goja.Undefined()
				}), goja.FLAG_TRUE, goja.FLAG_TRUE)
		}
		if e == "HTMLTextAreaElement" {
			proto.DefineAccessorProperty("type",
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					return vm.ToValue("textarea")
				}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)
			proto.DefineAccessorProperty("textLength",
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					n := js.unwrapNode(call.This)
					if n == nil {
						return vm.ToValue(0)
					}
					return vm.ToValue(utf16StringLen(js.inputValue(n)))
				}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)
			js.defineInputSelection(proto)
			proto.DefineAccessorProperty("defaultValue",
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					n := js.unwrapNode(call.This)
					if n == nil {
						return vm.ToValue("")
					}
					return vm.ToValue(textareaText(n))
				}),
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					n := js.unwrapNode(call.This)
					if n != nil {
						n.SetInnerText(call.Argument(0).String())
					}
					return goja.Undefined()
				}), goja.FLAG_TRUE, goja.FLAG_TRUE)
		}
		if e == "HTMLInputElement" {
			proto.DefineAccessorProperty("valueAsDate",
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					n := js.unwrapNode(call.This)
					if n == nil {
						return goja.Null()
					}
					return js.inputValueAsDate(n)
				}),
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					n := js.unwrapNode(call.This)
					if n != nil {
						js.setInputValueAsDate(call, n)
					}
					return goja.Undefined()
				}), goja.FLAG_TRUE, goja.FLAG_TRUE)
			proto.DefineAccessorProperty("valueAsNumber",
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					n := js.unwrapNode(call.This)
					if n == nil {
						return vm.ToValue(math.NaN())
					}
					return js.inputValueAsNumber(n)
				}),
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					n := js.unwrapNode(call.This)
					if n != nil {
						js.setInputValueAsNumber(call, n)
					}
					return goja.Undefined()
				}), goja.FLAG_TRUE, goja.FLAG_TRUE)
			proto.DefineAccessorProperty("list",
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					n := js.unwrapNode(call.This)
					if n == nil {
						return goja.Null()
					}
					id := n.Attr("list")
					if id == "" {
						return goja.Null()
					}
					doc := n.OwnerDocument()
					if doc == nil {
						return goja.Null()
					}
					if found := js.findByID(doc, id); found != nil && strings.EqualFold(found.Data(), "datalist") {
						return js.wrapNode(found)
					}
					return goja.Null()
				}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)
			proto.DefineAccessorProperty("labels",
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					return js.labelsFor(js.unwrapNode(call.This))
				}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)
			proto.DefineAccessorProperty("indeterminate",
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					n := js.unwrapNode(call.This)
					if n == nil {
						return vm.ToValue(false)
					}
					if js.indeterminateValues != nil {
						return vm.ToValue(js.indeterminateValues[n])
					}
					return vm.ToValue(false)
				}),
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					n := js.unwrapNode(call.This)
					if n != nil {
						if js.indeterminateValues == nil {
							js.indeterminateValues = make(map[*nodes.Node]bool)
						}
						js.indeterminateValues[n] = call.Argument(0).ToBoolean()
					}
					return goja.Undefined()
				}), goja.FLAG_TRUE, goja.FLAG_TRUE)
			js.defineInputSelection(proto)
			proto.DefineAccessorProperty("files",
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					n := js.unwrapNode(call.This)
					if n == nil || !strings.EqualFold(inputType(n), "file") {
						return goja.Null()
					}
					this := call.This.ToObject(vm)
					if v := this.Get("__files"); v != nil && !goja.IsUndefined(v) && !goja.IsNull(v) {
						return v
					}
					obj := js.newFileListObject(nil)
					this.Set("__files", obj)
					return obj
				}),
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					n := js.unwrapNode(call.This)
					if n == nil || !strings.EqualFold(inputType(n), "file") {
						return goja.Undefined()
					}
					arg := call.Argument(0)
					if goja.IsNull(arg) || goja.IsUndefined(arg) {
						return goja.Undefined()
					}
					obj := js.UnwrapAs(arg, "FileList")
					if obj == nil {
						panic(vm.NewTypeError("files must be a FileList"))
					}
					call.This.ToObject(vm).Set("__files", obj)
					return goja.Undefined()
				}), goja.FLAG_TRUE, goja.FLAG_TRUE)
			proto.Set("stepUp", func(call goja.FunctionCall) goja.Value {
				n := js.unwrapNode(call.This)
				if n == nil {
					return goja.Undefined()
				}
				js.inputStep(call, n, 1)
				return goja.Undefined()
			})
			proto.Set("stepDown", func(call goja.FunctionCall) goja.Value {
				n := js.unwrapNode(call.This)
				if n == nil {
					return goja.Undefined()
				}
				js.inputStep(call, n, -1)
				return goja.Undefined()
			})
			proto.DefineAccessorProperty("checked",
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					n := js.unwrapNode(call.This)
					if n == nil {
						return goja.Null()
					}
					return vm.ToValue(js.inputChecked(n))
				}),
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					n := js.unwrapNode(call.This)
					if n != nil {
						js.setInputChecked(n, call.Argument(0).ToBoolean())
					}
					return goja.Undefined()
				}), goja.FLAG_TRUE, goja.FLAG_TRUE)

			proto.DefineAccessorProperty("readOnly",
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					n := js.unwrapNode(call.This)
					if n != nil {
						return vm.ToValue(n.HasAttr("readonly"))
					}
					return goja.Null()
				}),
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					n := js.unwrapNode(call.This)
					if n != nil {
						if call.Argument(0).ToBoolean() {
							n.SetAttr("readonly", "readonly")
						} else {
							n.RemoveAttribute("readonly")
						}
					}
					return goja.Undefined()
				}), goja.FLAG_TRUE, goja.FLAG_TRUE)

			proto.DefineAccessorProperty("required",
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					n := js.unwrapNode(call.This)
					if n != nil {
						return vm.ToValue(n.HasAttr("required"))
					}
					return goja.Null()
				}),
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					n := js.unwrapNode(call.This)
					if n != nil {
						if call.Argument(0).ToBoolean() {
							n.SetAttr("required", "required")
						} else {
							n.RemoveAttribute("required")
						}
					}
					return goja.Undefined()
				}), goja.FLAG_TRUE, goja.FLAG_TRUE)

			proto.DefineAccessorProperty("placeholder",
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					n := js.unwrapNode(call.This)
					if n != nil {
						return vm.ToValue(n.Attr("placeholder"))
					}
					return vm.ToValue("")
				}),
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					n := js.unwrapNode(call.This)
					if n != nil {
						n.SetAttr("placeholder", call.Argument(0).String())
					}
					return goja.Undefined()
				}), goja.FLAG_TRUE, goja.FLAG_TRUE)
		}

		if e == "HTMLSelectElement" {
			proto.Set("add", func(call goja.FunctionCall) goja.Value {
				sel := js.unwrapNode(call.This)
				opt := js.unwrapNode(call.Argument(0))
				if sel == nil || opt == nil {
					return goja.Undefined()
				}
				var ref *nodes.Node
				if len(call.Arguments) > 1 && !goja.IsUndefined(call.Argument(1)) && !goja.IsNull(call.Argument(1)) {
					before := call.Argument(1)
					if before.Export() != nil {
						if elem := js.unwrapNode(before); elem != nil {
							ref = elem
						}
					}
					if ref == nil {
						if idx := int(before.ToInteger()); idx >= 0 && idx < len(selectOptionList(sel)) {
							ref = selectOptionList(sel)[idx]
						}
					}
				}
				var parent *nodes.Node = sel
				if ref != nil && ref.ParentNode() != nil {
					parent = ref.ParentNode()
				}
				js.checkPreInsertionValidity(parent, opt, ref, false, false)
				if ref != nil && ref.ParentNode() == parent {
					parent.InsertBefore(opt, ref)
				} else {
					parent.AppendChild(opt)
				}
				js.updateSelectAfterInsertion(sel, opt)
				js.markDirty()
				return goja.Undefined()
			})
			proto.Set("remove", func(call goja.FunctionCall) goja.Value {
				sel := js.unwrapNode(call.This)
				if sel == nil {
					return goja.Undefined()
				}
				if len(call.Arguments) == 0 || goja.IsUndefined(call.Argument(0)) {
					if parent := sel.ParentNode(); parent != nil {
						parent.RemoveChild(sel)
						js.markDirty()
					}
					return goja.Undefined()
				}
				idx := int(call.Argument(0).ToInteger())
				opts := selectOptionList(sel)
				if idx >= 0 && idx < len(opts) {
					js.updateSelectAfterRemoval(sel, opts[idx], idx)
					if p := opts[idx].ParentNode(); p != nil {
						p.RemoveChild(opts[idx])
					}
					js.markDirty()
				}
				return goja.Undefined()
			})
			proto.DefineAccessorProperty("options",
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					n := js.unwrapNode(call.This)
					if n == nil {
						return goja.Undefined()
					}
					return js.wrapHTMLOptionsCollection(n)
				}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)
		}

		if e == "HTMLOptionElement" {
			defineBoolAttr("disabled", "disabled")

			proto.DefineAccessorProperty("value",
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					n := js.unwrapNode(call.This)
					if n == nil {
						return vm.ToValue("")
					}
					if n.HasAttr("value") {
						return vm.ToValue(n.Attr("value"))
					}
					return vm.ToValue(n.InnerText())
				}),
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					n := js.unwrapNode(call.This)
					if n != nil {
						n.SetAttr("value", call.Argument(0).String())
					}
					return goja.Undefined()
				}), goja.FLAG_TRUE, goja.FLAG_TRUE)

			proto.DefineAccessorProperty("text",
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					n := js.unwrapNode(call.This)
					if n == nil {
						return vm.ToValue("")
					}
					return vm.ToValue(n.InnerText())
				}),
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					n := js.unwrapNode(call.This)
					if n != nil {
						n.SetInnerText(call.Argument(0).String())
					}
					return goja.Undefined()
				}), goja.FLAG_TRUE, goja.FLAG_TRUE)

			proto.DefineAccessorProperty("selected",
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					n := js.unwrapNode(call.This)
					return vm.ToValue(js.optionSelectedness(n))
				}),
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					n := js.unwrapNode(call.This)
					if n != nil {
						selected := call.Argument(0).ToBoolean()
						js.setOptionSelectedness(n, selected)
						if sel := nearestSelect(n); sel != nil {
							js.resetSelect(sel, n)
						}
					}
					return goja.Undefined()
				}), goja.FLAG_TRUE, goja.FLAG_TRUE)
		}
	}

	slotProto := js.protos["HTMLSlotElement"]
	if slotProto != nil {
		assigned := func(call goja.FunctionCall, elementsOnly bool) goja.Value {
			slot := js.unwrapNode(call.This)
			if slot == nil {
				return js.wrapNodeList(nil)
			}
			flatten := false
			if opt := call.Argument(0); opt != nil && !goja.IsUndefined(opt) && !goja.IsNull(opt) {
				if v := opt.ToObject(vm).Get("flatten"); v != nil && !goja.IsUndefined(v) {
					flatten = v.ToBoolean()
				}
			}
			return js.wrapNodeList(assignedNodesForSlot(slot, elementsOnly, flatten))
		}
		slotProto.Set("assignedNodes", func(call goja.FunctionCall) goja.Value {
			return assigned(call, false)
		})
		slotProto.Set("assignedElements", func(call goja.FunctionCall) goja.Value {
			return assigned(call, true)
		})
	}

	onHandlers := []string{
		"animationstart", "animationend", "animationiteration",
		"webkitanimationstart", "webkitanimationend", "webkitanimationiteration",
		"transitionrun", "transitionstart", "transitionend", "transitioncancel",
		"webkittransitionend",
		"click", "load", "error", "focus", "blur", "change", "input", "submit", "command",
	}
	for _, name := range onHandlers {
		js.DefineEventHandler(htmlElementProto, name)
	}
	for _, protoName := range []string{"HTMLBodyElement", "HTMLFrameSetElement"} {
		if proto := js.protos[protoName]; proto != nil {
			for _, name := range []string{"blur", "error", "focus", "load", "scroll", "resize"} {
				js.DefineWindowEventHandler(proto, name)
			}
		}
	}

	styleProto := js.protos["HTMLStyleElement"]
	styleProto.DefineAccessorProperty("sheet",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n == nil {
				return goja.Null()
			}
			return js.styleSheetForNode(n)
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)
	styleProto.DefineAccessorProperty("media",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n == nil {
				return vm.ToValue("")
			}
			return vm.ToValue(n.Attr("media"))
		}),
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n != nil {
				n.SetAttr("media", call.Argument(0).String())
				js.handleElementAttributeMutation(n, "media")
			}
			return goja.Undefined()
		}), goja.FLAG_TRUE, goja.FLAG_TRUE)

	linkProto := js.protos["HTMLLinkElement"]
	linkProto.DefineAccessorProperty("sheet",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n == nil {
				return goja.Null()
			}
			return js.styleSheetForNode(n)
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)
	linkProto.DefineAccessorProperty("media",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n == nil {
				return vm.ToValue("")
			}
			return vm.ToValue(n.Attr("media"))
		}),
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n != nil {
				n.SetAttr("media", call.Argument(0).String())
				js.handleElementAttributeMutation(n, "media")
			}
			return goja.Undefined()
		}), goja.FLAG_TRUE, goja.FLAG_TRUE)
}

func (js *JS) initBlockingAttributes() {
	vm := js.Runtime
	for _, name := range []string{"HTMLLinkElement", "HTMLScriptElement", "HTMLStyleElement"} {
		if proto := js.protos[name]; proto != nil {
			proto.DefineAccessorProperty("blocking",
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					this := call.This.ToObject(vm)
					if cached := this.Get("__blockingList"); cached != nil && !goja.IsUndefined(cached) {
						return cached
					}
					n := js.unwrapNode(call.This)
					if n == nil {
						return goja.Undefined()
					}
					v := js.wrapReflectedTokenList(n, "blocking")
					this.Set("__blockingList", v)
					return v
				}),
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					n := js.unwrapNode(call.This)
					if n != nil {
						n.SetAttr("blocking", call.Argument(0).String())
						call.This.ToObject(vm).Set("__blockingList", goja.Undefined())
						js.handleElementAttributeMutation(n, "blocking")
					}
					return goja.Undefined()
				}), goja.FLAG_TRUE, goja.FLAG_TRUE)
		}
	}

}

func (js *JS) anchorPosition(n *nodes.Node, prop string) (int, bool) {
	id := n.Attr("anchor")
	if id == "" {
		return 0, false
	}
	val := strings.TrimSpace(n.Css(prop))
	if val == "" {
		if m := style.NewMap(n.DomSubtree); m.Declarations != nil {
			if d, ok := m.Declarations[prop]; ok {
				val = strings.TrimSpace(d.Val)
			}
		}
	}
	if !strings.HasPrefix(val, "anchor(") || !strings.HasSuffix(val, ")") {
		return 0, false
	}
	inner := strings.TrimSpace(val[len("anchor(") : len(val)-1])
	keyword, fallback := inner, ""
	if i := strings.Index(inner, ","); i >= 0 {
		keyword = strings.TrimSpace(inner[:i])
		fallback = strings.TrimSpace(inner[i+1:])
	}
	ref := findFirstByID(nodeTreeRoot(n), id)
	if ref != nil && ref.Rectangular != nil {
		r := ref.Rectangular.Rect()
		switch strings.ToLower(keyword) {
		case "left":
			return r.Min.X, true
		case "right":
			return r.Max.X, true
		case "top":
			return r.Min.Y, true
		case "bottom":
			return r.Max.Y, true
		case "center":
			if prop == "left" {
				return r.Min.X + r.Dx()/2, true
			}
			return r.Min.Y + r.Dy()/2, true
		}
	}
	if fallback != "" {
		fallback = strings.TrimSuffix(fallback, "px")
		if v, err := strconv.Atoi(strings.TrimSpace(fallback)); err == nil {
			return v, true
		}
	}
	return 0, false
}

func (js *JS) elementDisabled(n *nodes.Node) bool {
	if n == nil || n.Type() != html.ElementNode {
		return false
	}
	switch strings.ToLower(n.Data()) {
	case "button", "input", "select", "textarea", "optgroup", "option", "fieldset":
		return n.HasAttr("disabled")
	}
	return false
}

func nodeConnectedToDocument(n *nodes.Node) bool {
	for cur := n; cur != nil; {
		if cur.Type() == html.DocumentNode {
			return true
		}
		if cur.IsShadowRoot() && cur.ShadowHost != nil {
			cur = cur.ShadowHost
			continue
		}
		cur = cur.ParentNode()
	}
	return false
}

func (js *JS) fireBubblingEvent(n *nodes.Node, eventType string) {
	if n == nil {
		return
	}
	vm := js.Runtime
	ctor, ok := goja.AssertConstructor(vm.Get("Event"))
	if !ok {
		return
	}
	ev, err := ctor(nil, vm.ToValue(eventType), vm.ToValue(map[string]any{"bubbles": true, "cancelable": false}))
	if err != nil {
		return
	}
	js.dispatchEventJS(goja.FunctionCall{This: js.wrapNode(n), Arguments: []goja.Value{ev}})
}

func ancestorElement(n *nodes.Node, tag string) *nodes.Node {
	for p := n.ParentNode(); p != nil; p = p.ParentNode() {
		if p.Type() == html.ElementNode && strings.EqualFold(p.Data(), tag) {
			return p
		}
	}
	return nil
}

// preClickActivation performs the legacy pre-click activation steps for
// checkboxes and radios. It reports whether the checked state changed.
func (js *JS) preClickActivation(n *nodes.Node, event *goja.Object) bool {
	if n == nil || n.Type() != html.ElementNode || !strings.EqualFold(n.Data(), "input") {
		return false
	}
	typ := inputType(n)
	if typ != "checkbox" && typ != "radio" {
		return false
	}
	if js.isDisabledFocusableElement(n) {
		return false
	}
	// Pre-click activation always clears the indeterminate flag.
	indeterminate := false
	if js.indeterminateValues != nil {
		indeterminate = js.indeterminateValues[n]
	}
	if event != nil {
		event.Set("__preActivationIndeterminate", indeterminate)
	}
	if js.indeterminateValues == nil {
		js.indeterminateValues = make(map[*nodes.Node]bool)
	}
	js.indeterminateValues[n] = false
	if typ == "checkbox" {
		wasChecked := js.inputChecked(n)
		if event != nil {
			event.Set("__activationKind", "checkbox")
			event.Set("__preActivationChecked", wasChecked)
		}
		js.setInputChecked(n, !wasChecked)
		return true
	}
	if js.inputChecked(n) {
		return false
	}
	if event != nil {
		event.Set("__activationKind", "radio")
	}
	name := n.Attr("name")
	form := js.formOwner(n)
	root := n
	for root.ParentNode() != nil {
		root = root.ParentNode()
	}
	var previous *nodes.Node
	var walk func(*nodes.Node)
	walk = func(cur *nodes.Node) {
		if cur.Type() == html.ElementNode && strings.EqualFold(cur.Data(), "input") &&
			strings.EqualFold(inputType(cur), "radio") && cur != n {
			if name != "" && cur.Attr("name") == name && js.formOwner(cur) == form && js.inputChecked(cur) {
				previous = cur
				js.setInputChecked(cur, false)
			}
		}
		for _, c := range cur.Children {
			walk(c)
		}
	}
	walk(root)
	if previous != nil && event != nil {
		event.Set("__previousRadio", js.wrapNode(previous))
	}
	js.setInputChecked(n, true)
	return true
}

func (js *JS) isSubmitButton(n *nodes.Node) bool {
	if n == nil || n.Type() != html.ElementNode {
		return false
	}
	switch strings.ToLower(n.Data()) {
	case "button":
		t := strings.ToLower(strings.TrimSpace(n.Attr("type")))
		return t == "" || t == "submit"
	case "input":
		t := inputType(n)
		return t == "submit" || t == "image"
	}
	return false
}

func (js *JS) submitFormFrom(form, submitter *nodes.Node) {
	if form == nil {
		return
	}
	vm := js.Runtime
	ctor, ok := goja.AssertConstructor(vm.Get("Event"))
	if !ok {
		return
	}
	ev, err := ctor(nil, vm.ToValue("submit"), vm.ToValue(map[string]any{"bubbles": true, "cancelable": true}))
	if err != nil {
		return
	}
	res := js.dispatchEventJS(goja.FunctionCall{This: js.wrapNode(form), Arguments: []goja.Value{ev}})
	if res != nil && res.ToBoolean() && js.OnSubmit != nil {
		js.OnSubmit(form, submitter)
	}
}

func (js *JS) revertPreClickActivation(n *nodes.Node, event *goja.Object) {
	if n == nil || event == nil {
		return
	}
	kind := ""
	if kv := event.Get("__activationKind"); kv != nil && !goja.IsUndefined(kv) && !goja.IsNull(kv) {
		kind = kv.String()
	}
	oldIndeterminate := false
	if iv := event.Get("__preActivationIndeterminate"); iv != nil && !goja.IsUndefined(iv) && !goja.IsNull(iv) {
		oldIndeterminate = iv.ToBoolean()
	}
	if js.indeterminateValues == nil {
		js.indeterminateValues = make(map[*nodes.Node]bool)
	}
	js.indeterminateValues[n] = oldIndeterminate
	switch kind {
	case "checkbox":
		oldChecked := false
		if cv := event.Get("__preActivationChecked"); cv != nil && !goja.IsUndefined(cv) && !goja.IsNull(cv) {
			oldChecked = cv.ToBoolean()
		}
		js.setInputChecked(n, oldChecked)
	case "radio":
		js.setInputChecked(n, false)
		if prevVal := event.Get("__previousRadio"); prevVal != nil && !goja.IsUndefined(prevVal) && !goja.IsNull(prevVal) {
			if prev := js.unwrapNode(prevVal); prev != nil {
				js.setInputChecked(prev, true)
			}
		}
	}
}

func (js *JS) postClickActivation(n *nodes.Node, event *goja.Object, changed bool) {
	if n == nil || event == nil {
		return
	}
	if dp := event.Get("_defaultPrevented"); dp != nil && !goja.IsUndefined(dp) && dp.ToBoolean() {
		// Legacy-canceled activation restores the previous checkedness.
		if changed {
			js.revertPreClickActivation(n, event)
		}
		return
	}
	if changed && nodeConnectedToDocument(n) {
		js.fireBubblingEvent(n, "input")
		js.fireBubblingEvent(n, "change")
	}
	if js.isDisabledFocusableElement(n) {
		return
	}
	tag := strings.ToLower(n.Data())
	if tag == "button" {
		formAssoc := js.formOwner(n) != nil
		typeAttr := strings.ToLower(strings.TrimSpace(n.Attr("type")))
		validType := typeAttr == "submit" || typeAttr == "reset" || typeAttr == "button"
		if (!formAssoc || (validType && typeAttr == "button")) && nodeConnectedToDocument(n) {
			trusted := false
			if tv := event.Get("isTrusted"); tv != nil && !goja.IsUndefined(tv) && !goja.IsNull(tv) {
				trusted = tv.ToBoolean()
			}
			if js.dispatchInvokerCommand(n, trusted) {
				return
			}
		}
		if formAssoc && !validType {
			return
		}
	}
	typ := ""
	if tag == "input" || tag == "button" {
		typ = strings.ToLower(strings.TrimSpace(n.Attr("type")))
		if typ == "" {
			if tag == "input" {
				typ = "text"
			} else {
				typ = "submit"
			}
		}
	}
	if tag == "button" && typ == "reset" || tag == "input" && typ == "reset" {
		if form := js.formOwner(n); form != nil && js.isConnectedToDocument(form) {
			js.requestFormReset(form)
		}
		return
	}
	if js.isSubmitButton(n) {
		if form := js.formOwner(n); form != nil && js.isConnectedToDocument(form) {
			js.submitFormFrom(form, n)
		}
	}
}

// offsetParentNode returns the nearest ancestor that is the offset parent of n.
func offsetParentNode(n *nodes.Node) *nodes.Node {
	if n == nil || n.Type() != html.ElementNode {
		return nil
	}
	tag := strings.ToLower(n.Data())
	if tag == "body" || tag == "html" {
		return nil
	}
	if strings.EqualFold(strings.TrimSpace(n.Css("position")), "fixed") {
		return nil
	}
	for p := n.ParentNode(); p != nil; p = p.ParentNode() {
		if p.Type() != html.ElementNode {
			continue
		}
		pt := strings.ToLower(p.Data())
		if pt == "body" {
			return p
		}
		if pt == "td" || pt == "th" || pt == "table" {
			return p
		}
		switch strings.ToLower(strings.TrimSpace(p.Css("position"))) {
		case "relative", "absolute", "sticky", "fixed":
			return p
		}
		if layout.CreatesContainingBlock(p) {
			return p
		}
	}
	return nil
}

// offsetFromParent computes offsetLeft/offsetTop relative to the padding box of
// the offset parent.
func offsetFromParent(n *nodes.Node, vertical bool) (int, bool) {
	if n == nil || n.Rectangular == nil {
		return 0, false
	}
	op := offsetParentNode(n)
	if op == nil || op.Rectangular == nil {
		return 0, false
	}
	r := n.Rect()
	or := op.Rect()
	edge := 0
	prop := "border-left-width"
	if vertical {
		prop = "border-top-width"
	}
	if v, err := op.CssPx(prop); err == nil {
		edge = v
	} else if f, _, err := style.ParseLength(&op.Map, op.Css(prop)); err == nil {
		edge = int(math.Round(f))
	}
	if vertical {
		return r.Min.Y - (or.Min.Y + edge), true
	}
	return r.Min.X - (or.Min.X + edge), true
}

// viewportRect converts a document-space layout rectangle to viewport
// coordinates by removing the scroll offsets of its scrolling ancestors.
func (js *JS) viewportRect(n *nodes.Node) image.Rectangle {
	if n == nil || n.Rectangular == nil {
		return image.Rectangle{}
	}
	r := n.Rectangular.Rect()
	pos := strings.ToLower(strings.TrimSpace(n.Css("position")))
	if pos == "fixed" {
		for p := n.ParentNode(); p != nil; p = p.ParentNode() {
			if layout.CreatesContainingBlock(p) {
				break
			}
			if p.Type() == html.DocumentNode {
				return r
			}
		}
	}
	for p := n.ParentNode(); p != nil; p = p.ParentNode() {
		if p.Type() != html.ElementNode {
			continue
		}
		r = r.Sub(image.Pt(p.ScrollLeft, p.ScrollTop))
	}
	return r
}

// cssSidePx resolves a computed length in pixels for a side property.
func cssSidePx(n *nodes.Node, prop string) int {
	if n == nil {
		return 0
	}
	if f, _, err := style.ParseLength(&n.Map, n.Css(prop)); err == nil {
		return int(math.Round(f))
	}
	return 0
}

// inlineReplacedStatic reports whether n is a replaced element laid out in the
// inline formatting context (as opposed to an out-of-flow or block box).
func inlineReplacedStatic(n *nodes.Node) bool {
	if n == nil {
		return false
	}
	pos := strings.ToLower(strings.TrimSpace(n.Css("position")))
	if pos == "absolute" || pos == "fixed" {
		return false
	}
	return strings.EqualFold(strings.TrimSpace(n.Css("display")), "inline")
}

// showPopover opens n as a popover, closing other auto popovers.
func (js *JS) showPopover(n *nodes.Node) {
	if n == nil {
		return
	}
	if js.popoverOpen == nil {
		js.popoverOpen = make(map[*nodes.Node]bool)
	}
	if js.popoverClosing == nil {
		js.popoverClosing = make(map[*nodes.Node]bool)
	}
	if js.overlayDelayed == nil {
		js.overlayDelayed = make(map[*nodes.Node]bool)
	}
	if js.stylesDirty {
		js.refreshDocumentStyles()
		js.stylesDirty = false
	}
	mode := strings.ToLower(strings.TrimSpace(n.Attr("popover")))
	if mode != "manual" {
		for other := range js.popoverOpen {
			if other != n {
				js.hidePopover(other)
			}
		}
	}
	js.popoverOpen[n] = true
	delete(js.popoverClosing, n)
	if js.topLayer == nil {
		js.topLayer = make(map[*nodes.Node]bool)
	}
	js.topLayer[n] = true
	n.SetAttr("data-popover-open", "")
	if hasOverlayTransition(n) {
		js.overlayDelayed[n] = true
	} else {
		delete(js.overlayDelayed, n)
	}
	js.markDirty()
}

// hidePopover closes n if it is open.
func (js *JS) hidePopover(n *nodes.Node) {
	if n == nil || !js.popoverOpen[n] {
		return
	}
	delete(js.popoverOpen, n)
	delete(js.topLayer, n)
	delete(js.overlayDelayed, n)
	if js.stylesDirty {
		js.refreshDocumentStyles()
		js.stylesDirty = false
	}
	n.RemoveAttribute("data-popover-open")
	if hasOverlayTransition(n) {
		if js.popoverClosing == nil {
			js.popoverClosing = make(map[*nodes.Node]bool)
		}
		js.popoverClosing[n] = true
	}
	js.markDirty()
}

// hasOverlayTransition reports whether n declares a non-zero overlay
// transition.
func hasOverlayTransition(n *nodes.Node) bool {
	if n == nil {
		return false
	}
	tr := strings.ToLower(n.Css("transition"))
	if tr == "" {
		tr = strings.ToLower(n.Map.RawCss("transition"))
	}
	if tr == "" {
		tr = strings.ToLower(n.Css("transition-property")) + " " + strings.ToLower(n.Css("transition-duration"))
	}
	if !strings.Contains(tr, "overlay") {
		return false
	}
	return strings.Contains(tr, "s") || strings.Contains(tr, "ms")
}

// hasDirectText reports whether n has non-whitespace text directly inside it.
func hasDirectText(n *nodes.Node) bool {
	if n == nil {
		return false
	}
	for _, c := range n.Children {
		if c.Type() == html.TextNode && strings.TrimSpace(c.Text) != "" {
			return true
		}
	}
	return false
}

// splitQualifiedName splits a qualified attribute name into prefix and local
// name.
func splitQualifiedName(name string) (string, string) {
	if i := strings.LastIndex(name, ":"); i >= 0 {
		return name[:i], name[i+1:]
	}
	return "", name
}

// elementInvalid reports whether an element matches :invalid, including
// fieldsets/forms containing invalid controls.
func (js *JS) elementInvalid(n *nodes.Node) bool {
	if n == nil || n.Type() != html.ElementNode {
		return false
	}
	tag := strings.ToLower(n.Data())
	switch tag {
	case "fieldset", "form":
		var walk func(*nodes.Node) bool
		walk = func(cur *nodes.Node) bool {
			for _, c := range cur.Children {
				if c.Type() == html.ElementNode {
					if js.elementInvalid(c) {
						return true
					}
					if walk(c) {
						return true
					}
				}
			}
			return false
		}
		return walk(n)
	case "input", "select", "textarea":
		return js.willValidate(n) && !js.validityFor(n).valid()
	}
	return false
}

// elementValid reports whether an element matches :valid.
func (js *JS) elementValid(n *nodes.Node) bool {
	if n == nil || n.Type() != html.ElementNode {
		return false
	}
	tag := strings.ToLower(n.Data())
	switch tag {
	case "input", "select", "textarea":
		return js.willValidate(n) && js.validityFor(n).valid()
	case "form", "fieldset":
		return !js.elementInvalid(n)
	}
	return false
}

// elementReadOnly reports whether an element matches :read-only.
func (js *JS) elementReadOnly(n *nodes.Node) bool {
	if n == nil || n.Type() != html.ElementNode {
		return false
	}
	tag := strings.ToLower(n.Data())
	switch tag {
	case "input":
		if js.isDisabledFocusableElement(n) || n.HasAttr("readonly") {
			return true
		}
		switch inputType(n) {
		case "checkbox", "radio", "file", "button", "submit", "reset", "image", "hidden", "range", "color":
			return true
		}
		return false
	case "textarea":
		return js.isDisabledFocusableElement(n) || n.HasAttr("readonly")
	case "select":
		return js.isDisabledFocusableElement(n)
	}
	return false
}

func parseInputTime(layout, val string) (time.Time, bool) {
	t, err := time.Parse(layout, strings.TrimSpace(val))
	if err != nil {
		return time.Time{}, false
	}
	return t, true
}

// formatStepValue serializes an input value after stepUp/stepDown.
func formatStepValue(typ string, t time.Time) string {
	switch typ {
	case "date":
		return t.Format("2006-01-02")
	case "month":
		return t.Format("2006-01")
	case "week":
		year, week := t.ISOWeek()
		return fmt.Sprintf("%04d-W%02d", year, week)
	case "time":
		if t.Second() == 0 && t.Nanosecond() == 0 {
			return t.Format("15:04")
		}
		return t.Format("15:04:05")
	case "datetime-local":
		if t.Nanosecond() == 0 {
			return t.Format("2006-01-02T15:04:05")
		}
		return t.Format("2006-01-02T15:04:05.999")
	}
	return ""
}

func parseTypedTime(typ, val string) (time.Time, bool) {
	switch typ {
	case "date":
		return parseInputTime("2006-01-02", val)
	case "month":
		return parseInputTime("2006-01", val)
	case "time":
		for _, layout := range []string{"15:04", "15:04:05", "15:04:05.999"} {
			if t, ok := parseInputTime(layout, val); ok {
				return t, true
			}
		}
	case "datetime-local":
		for _, layout := range []string{"2006-01-02T15:04", "2006-01-02T15:04:05", "2006-01-02T15:04:05.999"} {
			if t, ok := parseInputTime(layout, val); ok {
				return t, true
			}
		}
	case "week":
		var year, week int
		if _, err := fmt.Sscanf(strings.TrimSpace(val), "%d-W%d", &year, &week); err == nil {
			jan4 := time.Date(year, 1, 4, 0, 0, 0, 0, time.UTC)
			off := (int(jan4.Weekday()) + 6) % 7
			return jan4.AddDate(0, 0, -off+7*(week-1)), true
		}
	}
	return time.Time{}, false
}
