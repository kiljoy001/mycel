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
		return goja.Undefined()
	})
	iteratorProto.Set("nextNode", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		root := js.unwrapNode(this.Get("root"))
		if root == nil {
			return goja.Null()
		}

		pointerBefore := this.Get("_pointerBeforeReferenceNode").ToBoolean()
		current := js.unwrapNode(this.Get("_referenceNode"))

		if pointerBefore {
			this.Set("_pointerBeforeReferenceNode", false)
			if js.traversalFilter(this, current) == 1 { // ACCEPT
				return js.wrapNode(current)
			}
		}

		next := js.findNextNode(root, current)
		for next != nil {
			if js.traversalFilter(this, next) == 1 { // ACCEPT
				this.Set("_referenceNode", js.wrapNode(next))
				return js.wrapNode(next)
			}
			next = js.findNextNode(root, next)
		}
		return goja.Null()
	})

	iteratorProto.Set("previousNode", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		root := js.unwrapNode(this.Get("root"))
		if root == nil {
			return goja.Null()
		}

		pointerBefore := this.Get("_pointerBeforeReferenceNode").ToBoolean()
		current := js.unwrapNode(this.Get("_referenceNode"))

		if !pointerBefore {
			this.Set("_pointerBeforeReferenceNode", true)
			if js.traversalFilter(this, current) == 1 { // ACCEPT
				return js.wrapNode(current)
			}
		}

		prev := js.findPreviousNode(root, current)
		for prev != nil {
			if js.traversalFilter(this, prev) == 1 { // ACCEPT
				this.Set("_referenceNode", js.wrapNode(prev))
				return js.wrapNode(prev)
			}
			prev = js.findPreviousNode(root, prev)
		}
		return goja.Null()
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

		result := 1 // FILTER_ACCEPT
		for limit := 0; limit < 10000; limit++ {
			// 3.1 While result is not FILTER_REJECT and node has a child:
			for result != 2 && len(node.Children) > 0 {
				node = node.Children[0]
				result = js.traversalFilter(this, node)
				if result == 1 {
					this.Set("_currentNode", js.wrapNode(node))
					return js.wrapNode(node)
				}
			}

			// 3.2 While true:
			for {
				sibling := node.NextSibling()
				for sibling != nil {
					node = sibling
					result = js.traversalFilter(this, node)
					if result == 1 {
						this.Set("_currentNode", js.wrapNode(node))
						return js.wrapNode(node)
					}
					if result == 2 {
						sibling = node.NextSibling()
					} else {
						// FILTER_SKIP: Try children of this node
						goto continue_outer
					}
				}

				parent := node.ParentNode()
				if parent == nil || parent == root {
					return goja.Null()
				}
				node = parent
			}
		continue_outer:
		}
		return goja.Null()
	})

	walkerProto.Set("previousNode", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		root := js.unwrapNode(this.Get("root"))
		node := js.unwrapNode(this.Get("_currentNode"))
		if root == nil || node == nil {
			return goja.Null()
		}

		for limit := 0; limit < 10000; limit++ {
			for node != root {
				sibling := node.PrevSibling()
				for sibling != nil {
					node = sibling
					result := js.traversalFilter(this, node)
					for result != 2 && len(node.Children) > 0 {
						node = node.Children[len(node.Children)-1]
						result = js.traversalFilter(this, node)
					}
					if result == 1 {
						this.Set("_currentNode", js.wrapNode(node))
						return js.wrapNode(node)
					}
					sibling = node.PrevSibling()
				}
				if node == root || node.ParentNode() == nil {
					return goja.Null()
				}
				node = node.ParentNode()
				if js.traversalFilter(this, node) == 1 {
					this.Set("_currentNode", js.wrapNode(node))
					return js.wrapNode(node)
				}
			}
			return goja.Null()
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
			if node != nil && js.traversalFilter(this, node) == 1 {
				this.Set("_currentNode", js.wrapNode(node))
				return js.wrapNode(node)
			}
		}
		return goja.Null()
	})

	walkerProto.Set("firstChild", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		root := js.unwrapNode(this.Get("root"))
		node := js.unwrapNode(this.Get("_currentNode"))
		if node == nil {
			return goja.Null()
		}

		if len(node.Children) == 0 {
			return goja.Null()
		}
		node = node.Children[0]
		for limit := 0; limit < 10000; limit++ {
			result := js.traversalFilter(this, node)
			if result == 1 {
				this.Set("_currentNode", js.wrapNode(node))
				return js.wrapNode(node)
			}
			if result == 3 { // FILTER_SKIP
				if len(node.Children) > 0 {
					node = node.Children[0]
					continue
				}
			}
			for node != nil {
				if next := node.NextSibling(); next != nil {
					node = next
					break
				}
				parent := node.ParentNode()
				if parent == nil || parent == root || parent == js.unwrapNode(this.Get("_currentNode")) {
					return goja.Null()
				}
				node = parent
			}
			if node == nil {
				return goja.Null()
			}
		}
		return goja.Null()
	})

	walkerProto.Set("lastChild", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		root := js.unwrapNode(this.Get("root"))
		node := js.unwrapNode(this.Get("_currentNode"))
		if node == nil {
			return goja.Null()
		}

		if len(node.Children) == 0 {
			return goja.Null()
		}
		node = node.Children[len(node.Children)-1]
		for limit := 0; limit < 10000; limit++ {
			result := js.traversalFilter(this, node)
			if result == 1 {
				this.Set("_currentNode", js.wrapNode(node))
				return js.wrapNode(node)
			}
			if result == 3 { // FILTER_SKIP
				if len(node.Children) > 0 {
					node = node.Children[len(node.Children)-1]
					continue
				}
			}
			for node != nil {
				if prev := node.PrevSibling(); prev != nil {
					node = prev
					break
				}
				parent := node.ParentNode()
				if parent == nil || parent == root || parent == js.unwrapNode(this.Get("_currentNode")) {
					return goja.Null()
				}
				node = parent
			}
			if node == nil {
				return goja.Null()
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

		for limit := 0; limit < 10000; limit++ {
			sibling := node.PrevSibling()
			for sibling != nil {
				node = sibling
				result := js.traversalFilter(this, node)
				if result == 1 {
					this.Set("_currentNode", js.wrapNode(node))
					return js.wrapNode(node)
				}
				if result == 3 { // FILTER_SKIP
					if len(node.Children) > 0 {
						node = node.Children[len(node.Children)-1]
						continue
					}
				}
				sibling = node.PrevSibling()
			}
			parent := node.ParentNode()
			if parent == nil || parent == root {
				return goja.Null()
			}
			node = parent
			if js.traversalFilter(this, node) == 1 {
				return goja.Null()
			}
		}
		return goja.Null()
	})

	walkerProto.Set("nextSibling", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		root := js.unwrapNode(this.Get("root"))
		node := js.unwrapNode(this.Get("_currentNode"))
		if node == nil || node == root {
			return goja.Null()
		}

		for limit := 0; limit < 10000; limit++ {
			sibling := node.NextSibling()
			for sibling != nil {
				node = sibling
				result := js.traversalFilter(this, node)
				if result == 1 {
					this.Set("_currentNode", js.wrapNode(node))
					return js.wrapNode(node)
				}
				if result == 3 { // FILTER_SKIP
					if len(node.Children) > 0 {
						node = node.Children[0]
						continue
					}
				}
				sibling = node.NextSibling()
			}
			parent := node.ParentNode()
			if parent == nil || parent == root {
				return goja.Null()
			}
			node = parent
			if js.traversalFilter(this, node) == 1 {
				return goja.Null()
			}
		}
		return goja.Null()
	})

	js.protos["NodeIterator"] = iteratorProto
	js.protos["TreeWalker"] = walkerProto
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
