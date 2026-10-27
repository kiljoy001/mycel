package js

import (
	"github.com/dop251/goja"
	"github.com/psilva261/mycel/nodes"
)

func (js *JS) initTraversalPrototypes(createProto func(string, *goja.Object) *goja.Object) {
	vm := js.Runtime

	nf := vm.NewObject()
	nf.Set("FILTER_ACCEPT", 1)
	nf.Set("FILTER_REJECT", 2)
	nf.Set("FILTER_SKIP", 3)
	nf.Set("SHOW_ALL", 0xFFFFFFFF)
	nf.Set("SHOW_ELEMENT", 1)
	nf.Set("SHOW_ATTRIBUTE", 2)
	nf.Set("SHOW_TEXT", 4)
	nf.Set("SHOW_CDATA_SECTION", 8)
	nf.Set("SHOW_ENTITY_REFERENCE", 16)
	nf.Set("SHOW_ENTITY", 32)
	nf.Set("SHOW_PROCESSING_INSTRUCTION", 64)
	nf.Set("SHOW_COMMENT", 128)
	nf.Set("SHOW_DOCUMENT", 256)
	nf.Set("SHOW_DOCUMENT_TYPE", 512)
	nf.Set("SHOW_DOCUMENT_FRAGMENT", 1024)
	nf.Set("SHOW_NOTATION", 2048)
	vm.GlobalObject().Set("NodeFilter", nf)

	iteratorProto := createProto("NodeIterator", nil)
	iteratorProto.DefineAccessorProperty("referenceNode",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			return call.This.ToObject(vm).Get("_referenceNode")
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)
	iteratorProto.DefineAccessorProperty("pointerBeforeReferenceNode",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			return call.This.ToObject(vm).Get("_pointerBeforeReferenceNode")
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)
	iteratorProto.Set("detach", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		js.mu.Lock()
		defer js.mu.Unlock()
		for i, it := range js.activeIterators {
			if it == this {
				js.activeIterators = append(js.activeIterators[:i], js.activeIterators[i+1:]...)
				break
			}
		}
		return goja.Undefined()
	})
	iteratorProto.Set("nextNode", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		root := js.unwrapNode(this.Get("root"))
		if root == nil {
			return goja.Null()
		}

		node := js.unwrapNode(this.Get("_referenceNode"))
		beforeNode := this.Get("_pointerBeforeReferenceNode").ToBoolean()
		for {
			if !beforeNode {
				node = js.findNextNode(root, node)
				if node == nil {
					return goja.Null()
				}
			}
			beforeNode = false
			if js.traversalFilter(this, node) == filterAccept {
				this.Set("_referenceNode", js.wrapNode(node))
				this.Set("_pointerBeforeReferenceNode", false)
				return js.wrapNode(node)
			}
		}
	})

	iteratorProto.Set("previousNode", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		root := js.unwrapNode(this.Get("root"))
		if root == nil {
			return goja.Null()
		}

		node := js.unwrapNode(this.Get("_referenceNode"))
		beforeNode := this.Get("_pointerBeforeReferenceNode").ToBoolean()
		for {
			if beforeNode {
				node = js.findPreviousNode(root, node)
				if node == nil {
					return goja.Null()
				}
			}
			beforeNode = true
			if js.traversalFilter(this, node) == filterAccept {
				this.Set("_referenceNode", js.wrapNode(node))
				this.Set("_pointerBeforeReferenceNode", true)
				return js.wrapNode(node)
			}
		}
	})

	walkerProto := createProto("TreeWalker", nil)
	walkerProto.DefineAccessorProperty("currentNode",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			return call.This.ToObject(vm).Get("_currentNode")
		}),
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			call.This.ToObject(vm).Set("_currentNode", call.Argument(0))
			return goja.Undefined()
		}), goja.FLAG_TRUE, goja.FLAG_TRUE)

	walkerProto.Set("nextNode", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		root := js.unwrapNode(this.Get("root"))
		node := js.unwrapNode(this.Get("_currentNode"))
		if root == nil || node == nil {
			return goja.Null()
		}

		result := filterAccept
		for {
			// Descend while the previous result was not FILTER_REJECT.
			for result != filterReject && len(node.Children) > 0 {
				node = node.Children[0]
				result = js.traversalFilter(this, node)
				if result == filterAccept {
					this.Set("_currentNode", js.wrapNode(node))
					return js.wrapNode(node)
				}
			}

			// Find the next node in tree order, stopping at the root.
			var sibling *nodes.Node
			temporary := node
			for temporary != nil {
				if temporary == root {
					return goja.Null()
				}
				sibling = temporary.NextSibling()
				if sibling != nil {
					break
				}
				temporary = temporary.ParentNode()
			}
			if sibling == nil {
				return goja.Null()
			}
			node = sibling
			result = js.traversalFilter(this, node)
			if result == filterAccept {
				this.Set("_currentNode", js.wrapNode(node))
				return js.wrapNode(node)
			}
		}
	})

	walkerProto.Set("previousNode", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		root := js.unwrapNode(this.Get("root"))
		node := js.unwrapNode(this.Get("_currentNode"))
		if root == nil || node == nil {
			return goja.Null()
		}

		for node != root {
			sibling := node.PrevSibling()
			for sibling != nil {
				node = sibling
				result := js.traversalFilter(this, node)
				for result != filterReject && len(node.Children) > 0 {
					node = node.Children[len(node.Children)-1]
					result = js.traversalFilter(this, node)
				}
				if result == filterAccept {
					this.Set("_currentNode", js.wrapNode(node))
					return js.wrapNode(node)
				}
				sibling = node.PrevSibling()
			}
			if node == root || node.ParentNode() == nil {
				return goja.Null()
			}
			node = node.ParentNode()
			if js.traversalFilter(this, node) == filterAccept {
				this.Set("_currentNode", js.wrapNode(node))
				return js.wrapNode(node)
			}
		}
		return goja.Null()
	})

	walkerProto.Set("parentNode", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		root := js.unwrapNode(this.Get("root"))
		node := js.unwrapNode(this.Get("_currentNode"))
		if root == nil || node == nil {
			return goja.Null()
		}
		for node != nil && node != root {
			node = node.ParentNode()
			if node != nil && js.traversalFilter(this, node) == filterAccept {
				this.Set("_currentNode", js.wrapNode(node))
				return js.wrapNode(node)
			}
		}
		return goja.Null()
	})

	walkerProto.Set("firstChild", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		root := js.unwrapNode(this.Get("root"))
		current := js.unwrapNode(this.Get("_currentNode"))
		if current == nil || len(current.Children) == 0 {
			return goja.Null()
		}

		node := current.Children[0]
		for node != nil {
			result := js.traversalFilter(this, node)
			if result == filterAccept {
				this.Set("_currentNode", js.wrapNode(node))
				return js.wrapNode(node)
			}
			if result == filterSkip && len(node.Children) > 0 {
				node = node.Children[0]
				continue
			}
			for node != nil {
				if next := node.NextSibling(); next != nil {
					node = next
					break
				}
				parent := node.ParentNode()
				if parent == nil || parent == root || parent == current {
					return goja.Null()
				}
				node = parent
			}
		}
		return goja.Null()
	})

	walkerProto.Set("lastChild", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		root := js.unwrapNode(this.Get("root"))
		current := js.unwrapNode(this.Get("_currentNode"))
		if current == nil || len(current.Children) == 0 {
			return goja.Null()
		}

		node := current.Children[len(current.Children)-1]
		for node != nil {
			result := js.traversalFilter(this, node)
			if result == filterAccept {
				this.Set("_currentNode", js.wrapNode(node))
				return js.wrapNode(node)
			}
			if result == filterSkip && len(node.Children) > 0 {
				node = node.Children[len(node.Children)-1]
				continue
			}
			for node != nil {
				if prev := node.PrevSibling(); prev != nil {
					node = prev
					break
				}
				parent := node.ParentNode()
				if parent == nil || parent == root || parent == current {
					return goja.Null()
				}
				node = parent
			}
		}
		return goja.Null()
	})

	walkerProto.Set("previousSibling", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		root := js.unwrapNode(this.Get("root"))
		node := js.unwrapNode(this.Get("_currentNode"))
		if node == nil || node == root {
			return goja.Null()
		}

		for {
			sibling := node.PrevSibling()
			for sibling != nil {
				node = sibling
				result := js.traversalFilter(this, node)
				if result == filterAccept {
					this.Set("_currentNode", js.wrapNode(node))
					return js.wrapNode(node)
				}
				var child *nodes.Node
				if len(node.Children) > 0 {
					child = node.Children[len(node.Children)-1]
				}
				if result == filterReject || child == nil {
					sibling = node.PrevSibling()
				} else {
					sibling = child
				}
			}
			node = node.ParentNode()
			if node == nil || node == root {
				return goja.Null()
			}
			if js.traversalFilter(this, node) == filterAccept {
				return goja.Null()
			}
		}
	})

	walkerProto.Set("nextSibling", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		root := js.unwrapNode(this.Get("root"))
		node := js.unwrapNode(this.Get("_currentNode"))
		if node == nil || node == root {
			return goja.Null()
		}

		for {
			sibling := node.NextSibling()
			for sibling != nil {
				node = sibling
				result := js.traversalFilter(this, node)
				if result == filterAccept {
					this.Set("_currentNode", js.wrapNode(node))
					return js.wrapNode(node)
				}
				var child *nodes.Node
				if len(node.Children) > 0 {
					child = node.Children[0]
				}
				if result == filterReject || child == nil {
					sibling = node.NextSibling()
				} else {
					sibling = child
				}
			}
			node = node.ParentNode()
			if node == nil || node == root {
				return goja.Null()
			}
			if js.traversalFilter(this, node) == filterAccept {
				return goja.Null()
			}
		}
	})

	js.protos["NodeIterator"] = iteratorProto
	js.protos["TreeWalker"] = walkerProto
}

// isInclusiveAncestor reports whether ancestor is root or an ancestor of node.
func isInclusiveAncestor(ancestor, node *nodes.Node) bool {
	for n := node; n != nil; n = n.ParentNode() {
		if n == ancestor {
			return true
		}
	}
	return false
}

// nodePrecedingChild returns the node immediately preceding parent.Children[offset]
// in tree order, or nil when there is none.
func nodePrecedingChild(parent *nodes.Node, offset int) *nodes.Node {
	if parent == nil || offset <= 0 {
		if parent == nil {
			return nil
		}
		return parent
	}
	if offset > len(parent.Children) {
		offset = len(parent.Children)
	}
	n := parent.Children[offset-1]
	for len(n.Children) > 0 {
		n = n.Children[len(n.Children)-1]
	}
	return n
}

// nodeFollowingRemoved returns the node immediately following the subtree of the
// child that was removed from parent at offset, or nil when there is none.
func nodeFollowingRemoved(parent *nodes.Node, offset int) *nodes.Node {
	if parent == nil {
		return nil
	}
	if offset >= 0 && offset < len(parent.Children) {
		return parent.Children[offset]
	}
	n := parent
	for n != nil {
		gp := n.ParentNode()
		if gp == nil {
			return nil
		}
		found := false
		for i, c := range gp.Children {
			if c == n {
				if i+1 < len(gp.Children) {
					return gp.Children[i+1]
				}
				found = true
				break
			}
		}
		if !found {
			return nil
		}
		n = gp
	}
	return nil
}

// adjustNodeIterator applies the pre-removing steps for a NodeIterator.
func (js *JS) adjustNodeIterator(it *goja.Object, parent, child *nodes.Node, offset int) {
	root := js.unwrapNode(it.Get("root"))
	ref := js.unwrapNode(it.Get("_referenceNode"))
	if root == nil || ref == nil || child == nil {
		return
	}
	if child == root || parent == nil || !isInclusiveAncestor(root, parent) {
		println("DBG adj skip child", child.Data(), "root", root.Data(), "parent", func() string {
			if parent == nil {
				return "nil"
			}
			return parent.Data()
		}())
		return
	}
	if !isInclusiveAncestor(child, ref) {
		return
	}
	pointerBefore := it.Get("_pointerBeforeReferenceNode").ToBoolean()
	prev := nodePrecedingChild(parent, offset)
	if !pointerBefore {
		it.Set("_referenceNode", js.wrapNode(prev))
		return
	}
	next := nodeFollowingRemoved(parent, offset)
	if next != nil && isInclusiveAncestor(root, next) {
		it.Set("_referenceNode", js.wrapNode(next))
		return
	}
	it.Set("_referenceNode", js.wrapNode(prev))
	it.Set("_pointerBeforeReferenceNode", false)
}

// findPreviousNode finds the previous node in tree order within root
func (js *JS) findPreviousNode(root, current *nodes.Node) *nodes.Node {
	if current == root || current == nil {
		return nil
	}
	prev := current.PrevSibling()
	if prev != nil {
		for len(prev.Children) > 0 {
			prev = prev.Children[len(prev.Children)-1]
		}
		return prev
	}
	return current.ParentNode()
}

const (
	filterAccept = 1
	filterReject = 2
	filterSkip   = 3
)

func (js *JS) traversalFilter(this *goja.Object, n *nodes.Node) int {
	// Recursive filter guard per spec §7.3.1
	filterActive := this.Get("__filterActive")
	if filterActive != nil && filterActive.ToBoolean() {
		js.throwDOMException("InvalidStateError", "NodeIterator/TreeWalker filter is already active")
	}

	whatToShow := uint32(this.Get("whatToShow").ToInteger())

	nodeType := js.domNodeType(n)
	match := false
	if whatToShow == 0xFFFFFFFF {
		match = true
	} else if nodeType > 0 {
		match = (whatToShow & (1 << (uint32(nodeType) - 1))) != 0
	}

	if !match {
		return 3 // FILTER_SKIP
	}

	filter := this.Get("filter")
	if filter != nil && !goja.IsUndefined(filter) && !goja.IsNull(filter) {
		vm := js.Runtime
		wrappedNode := js.wrapNode(n)

		// Set filter active guard
		this.Set("__filterActive", true)
		defer this.Set("__filterActive", false)

		// Case 1: filter is a callable function
		if fn, ok := goja.AssertFunction(filter); ok {
			res, err := fn(goja.Undefined(), wrappedNode)
			if err != nil {
				// Re-throw the exception preserving the original value identity
				panic(err)
			}
			result := int(res.ToInteger())
			return result
		}

		// Case 2: filter is an object — look up acceptNode via [[Get]]
		filterObj := filter.ToObject(vm)
		if filterObj != nil {
			acceptNode := filterObj.Get("acceptNode")
			if acceptNode != nil && !goja.IsUndefined(acceptNode) {
				if fn, ok := goja.AssertFunction(acceptNode); ok {
					res, err := fn(filter, wrappedNode)
					if err != nil {
						panic(err)
					}
					result := int(res.ToInteger())
					return result
				}
				// acceptNode exists but is not callable — TypeError
				panic(vm.NewTypeError("NodeFilter.acceptNode is not a function"))
			}
			// acceptNode is undefined — object has no acceptNode method — TypeError
			panic(vm.NewTypeError("NodeFilter.acceptNode is not a function"))
		}
	}
	return 1 // FILTER_ACCEPT
}

func (js *JS) findNextNode(root, current *nodes.Node) *nodes.Node {
	if len(current.Children) > 0 {
		return current.Children[0]
	}
	for current != nil && current != root {
		if next := current.NextSibling(); next != nil {
			return next
		}
		current = current.ParentNode()
	}
	return nil
}
