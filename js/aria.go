package js

// ARIA element reflection (Element / FrozenArray<Element> IDL attributes).

import (
	"strconv"
	"strings"

	"github.com/dop251/goja"
	"github.com/psilva261/mycel/nodes"
	"golang.org/x/net/html"
)

var ariaSingleReflections = []struct{ prop, attr string }{
	{"ariaActiveDescendantElement", "aria-activedescendant"},
}

var ariaListReflections = []struct{ prop, attr string }{
	{"ariaControlsElements", "aria-controls"},
	{"ariaDescribedByElements", "aria-describedby"},
	{"ariaDetailsElements", "aria-details"},
	{"ariaErrorMessageElements", "aria-errormessage"},
	{"ariaFlowToElements", "aria-flowto"},
	{"ariaLabelledByElements", "aria-labelledby"},
	{"ariaOwnsElements", "aria-owns"},
}

func (js *JS) initAriaElementReflection(proto *goja.Object) {
	vm := js.Runtime
	for _, r := range ariaSingleReflections {
		r := r
		proto.DefineAccessorProperty(r.prop,
			vm.ToValue(func(call goja.FunctionCall) goja.Value {
				n := js.unwrapNode(call.This)
				if n == nil {
					return goja.Null()
				}
				return js.ariaSingleGet(n, r.attr)
			}),
			vm.ToValue(func(call goja.FunctionCall) goja.Value {
				n := js.unwrapNode(call.This)
				if n == nil {
					return goja.Undefined()
				}
				js.ariaSingleSet(n, r.attr, call.Argument(0))
				return goja.Undefined()
			}), goja.FLAG_TRUE, goja.FLAG_TRUE)
	}
	for _, r := range ariaListReflections {
		r := r
		proto.DefineAccessorProperty(r.prop,
			vm.ToValue(func(call goja.FunctionCall) goja.Value {
				n := js.unwrapNode(call.This)
				if n == nil {
					return vm.ToValue([]goja.Value{})
				}
				return js.ariaListGet(n, r.attr)
			}),
			vm.ToValue(func(call goja.FunctionCall) goja.Value {
				n := js.unwrapNode(call.This)
				if n == nil {
					return goja.Undefined()
				}
				js.ariaListSet(n, r.attr, call.Argument(0))
				return goja.Undefined()
			}), goja.FLAG_TRUE, goja.FLAG_TRUE)
	}
}

// shadowIncludingParent returns the parent in the flattened tree, crossing
// from a shadow root to its host.
func shadowIncludingParent(n *nodes.Node) *nodes.Node {
	if n == nil {
		return nil
	}
	if n.IsShadowRoot() {
		return n.ShadowHost
	}
	return n.ParentNode()
}

// ariaRefInScope reports whether ref may be observed through an element
// reference held by target: either both are in the same tree, or ref is a
// shadow-including ancestor of target.
func ariaRefInScope(target, ref *nodes.Node) bool {
	if target == nil || ref == nil {
		return false
	}
	refRoot := nodeTreeRoot(ref)
	cur := target
	for cur != nil {
		root := nodeTreeRoot(cur)
		if root == refRoot {
			return true
		}
		if !root.IsShadowRoot() {
			return false
		}
		cur = root.ShadowHost
	}
	return false
}

func nodeTreeRoot(n *nodes.Node) *nodes.Node {
	for n != nil && n.ParentNode() != nil {
		n = n.ParentNode()
	}
	return n
}

func findFirstByID(root *nodes.Node, id string) *nodes.Node {
	if root == nil || id == "" {
		return nil
	}
	var found *nodes.Node
	var walk func(*nodes.Node) bool
	walk = func(n *nodes.Node) bool {
		for _, c := range n.Children {
			if c.Type() == html.ElementNode && c.Attr("id") == id {
				found = c
				return true
			}
			if walk(c) {
				return true
			}
		}
		return false
	}
	if root.Type() == html.ElementNode && root.Attr("id") == id {
		return root
	}
	walk(root)
	return found
}

func (js *JS) ariaSingleGet(n *nodes.Node, attr string) goja.Value {
	if m, ok := js.ariaSingle[n]; ok {
		if ref := m[attr]; ref != nil {
			if ariaRefInScope(n, ref) {
				return js.wrapNode(ref)
			}
			return goja.Null()
		}
	}
	id := n.Attr(attr)
	if id == "" {
		return goja.Null()
	}
	if ref := findFirstByID(nodeTreeRoot(n), id); ref != nil {
		return js.wrapNode(ref)
	}
	return goja.Null()
}

func (js *JS) ariaSingleSet(n *nodes.Node, attr string, arg goja.Value) {
	vm := js.Runtime
	if arg == nil || goja.IsNull(arg) || goja.IsUndefined(arg) {
		if m, ok := js.ariaSingle[n]; ok {
			delete(m, attr)
		}
		n.RemoveAttribute(attr)
		js.handleElementAttributeMutation(n, attr)
		return
	}
	ref := js.unwrapNode(arg)
	if ref == nil || ref.Type() != html.ElementNode {
		panic(vm.NewTypeError("Value is not an Element"))
	}
	n.SetAttr(attr, "")
	js.handleElementAttributeMutation(n, attr)
	if js.ariaSingle == nil {
		js.ariaSingle = make(map[*nodes.Node]map[string]*nodes.Node)
	}
	if js.ariaSingle[n] == nil {
		js.ariaSingle[n] = make(map[string]*nodes.Node)
	}
	js.ariaSingle[n][attr] = ref
}

func (js *JS) ariaListGet(n *nodes.Node, attr string) goja.Value {
	var els []*nodes.Node
	if m, ok := js.ariaLists[n]; ok {
		if refs, ok := m[attr]; ok {
			for _, ref := range refs {
				if ariaRefInScope(n, ref) {
					els = append(els, ref)
				}
			}
			return js.arrayOfNodes(n, attr, els)
		}
	}
	if !n.HasAttr(attr) {
		return goja.Null()
	}
	root := nodeTreeRoot(n)
	seen := make(map[string]bool)
	for _, id := range strings.Fields(n.Attr(attr)) {
		if seen[id] {
			continue
		}
		seen[id] = true
		if ref := findFirstByID(root, id); ref != nil {
			els = append(els, ref)
		}
	}
	return js.arrayOfNodes(n, attr, els)
}

func (js *JS) ariaListSet(n *nodes.Node, attr string, arg goja.Value) {
	vm := js.Runtime
	if arg == nil || goja.IsNull(arg) || goja.IsUndefined(arg) {
		if m, ok := js.ariaLists[n]; ok {
			delete(m, attr)
		}
		n.RemoveAttribute(attr)
		js.handleElementAttributeMutation(n, attr)
		return
	}
	if _, ok := arg.(*goja.Object); !ok {
		panic(vm.NewTypeError("Value is not iterable"))
	}
	obj := arg.ToObject(vm)
	lengthVal := obj.Get("length")
	if lengthVal == nil || goja.IsUndefined(lengthVal) || goja.IsNull(lengthVal) {
		panic(vm.NewTypeError("Value is not iterable"))
	}
	length := int(lengthVal.ToInteger())
	refs := make([]*nodes.Node, 0, length)
	for i := 0; i < length; i++ {
		item := obj.Get(strconv.Itoa(i))
		ref := js.unwrapNode(item)
		if ref == nil || ref.Type() != html.ElementNode {
			panic(vm.NewTypeError("Value is not an Element"))
		}
		refs = append(refs, ref)
	}
	n.SetAttr(attr, "")
	js.handleElementAttributeMutation(n, attr)
	if js.ariaLists == nil {
		js.ariaLists = make(map[*nodes.Node]map[string][]*nodes.Node)
	}
	if js.ariaLists[n] == nil {
		js.ariaLists[n] = make(map[string][]*nodes.Node)
	}
	js.ariaLists[n][attr] = refs
}

func (js *JS) arrayOfNodes(owner *nodes.Node, attr string, ns []*nodes.Node) goja.Value {
	if js.ariaListCache == nil {
		js.ariaListCache = make(map[*nodes.Node]map[string]goja.Value)
	}
	if m := js.ariaListCache[owner]; m != nil {
		if v, ok := m[attr]; ok {
			return v
		}
	}
	vm := js.Runtime
	arr := vm.NewArray()
	for i, n := range ns {
		arr.Set(strconv.Itoa(i), js.wrapNode(n))
	}
	if js.ariaListCache[owner] == nil {
		js.ariaListCache[owner] = make(map[string]goja.Value)
	}
	js.ariaListCache[owner][attr] = arr
	return arr
}
