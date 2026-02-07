package js

import (
	"strconv"
	"strings"

	"github.com/dop251/goja"
	"github.com/psilva261/mycel/nodes"
	"github.com/psilva261/mycel/style"
	"golang.org/x/net/html"
)

func (js *JS) isHTMLDocument(n *nodes.Node) bool {
	if n == nil {
		return true
	}
	doc := n.OwnerDocument()
	if doc == nil && n.Type() == html.DocumentNode {
		doc = n
	}
	if doc != nil {
		if obj, ok := js.nodeCache[doc]; ok {
			ct := obj.Get("__contentType")
			if ct != nil && !goja.IsUndefined(ct) && ct.String() != "text/html" {
				return false
			}
		}
	}
	return true
}

func (js *JS) wrapNode(n *nodes.Node) *goja.Object {
	if n == nil {
		return nil
	}
	if obj, ok := js.nodeCache[n]; ok {
		return obj
	}
	obj := js.Runtime.NewObject()
	js.nodeCache[n] = obj

	if id := n.Attr("id"); id != "" {
		js.Runtime.GlobalObject().Set(id, obj)
	}

	isElementLike := n.Type() == html.ElementNode
	tagName := strings.ToLower(n.Data())
	if !isElementLike && (tagName == "html" || tagName == "head" || tagName == "body") {
		isElementLike = true
	}
	switch {
	case isElementLike:
		if n.Data() == "#document-fragment" {
			obj.SetPrototype(js.protos["DocumentFragment"])
			obj.Set("__node", n)
			return obj
		}
		pName := "Element"
		tagName := strings.ToLower(n.Data())
		switch tagName {
		case "html":
			pName = "HTMLHtmlElement"
		case "head":
			pName = "HTMLHeadElement"
		case "body":
			pName = "HTMLBodyElement"
		case "div":
			pName = "HTMLDivElement"
		case "span":
			pName = "HTMLSpanElement"
		case "p":
			pName = "HTMLParagraphElement"
		case "a":
			pName = "HTMLAnchorElement"
		case "img":
			pName = "HTMLImageElement"
		case "script":
			pName = "HTMLScriptElement"
		case "style":
			pName = "HTMLStyleElement"
		default:
			betterName := "HTML" + strings.ToUpper(tagName[:1]) + tagName[1:] + "Element"
			if _, ok := js.protos[betterName]; ok {
				pName = betterName
			}
		}

		if proto, ok := js.protos[pName]; ok {
			obj.SetPrototype(proto)
		} else {
			obj.SetPrototype(js.protos["Element"])
		}
		vm := js.Runtime
		obj.DefineAccessorProperty("children",
			vm.ToValue(func(call goja.FunctionCall) goja.Value {
				return js.wrapLiveHTMLCollection(n, func(c *nodes.Node) bool {
					return c.Type() == html.ElementNode
				}, false)
			}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

		obj.DefineAccessorProperty("outerHTML",
			vm.ToValue(func(call goja.FunctionCall) goja.Value {
				if n == nil {
					return vm.ToValue("")
				}
				s, _ := n.OuterHTML()
				return vm.ToValue(s)
			}),
			vm.ToValue(func(call goja.FunctionCall) goja.Value {
				if n == nil {
					return goja.Undefined()
				}
				if n.DomSubtree != nil && n.DomSubtree.Parent != nil {
					if n.DomSubtree.Parent.Type == html.DocumentNode {
						js.throwDOMException("NoModificationAllowedError", "Cannot set outerHTML on document element")
						return goja.Undefined()
					}
				}
				parent := n.ParentNode()
				if parent == nil {
					return goja.Undefined()
				}
				val := call.Argument(0).String()
				nodes_list, err := html.ParseFragment(strings.NewReader(val), parent.DomSubtree)
				if err != nil {
					return goja.Undefined()
				}
				for _, h := range nodes_list {
					parent.InsertBefore(nodes.NewNodeTree(h, style.Map{}, make(map[*html.Node]style.Map), nil), n)
				}
				n.Remove()
				return goja.Undefined()
			}),
			goja.FLAG_TRUE, goja.FLAG_TRUE)
	case n.Type() == html.DocumentNode || n.Type() == html.NodeType(11):
		if n.Data() == "#document-fragment" || n.Type() == html.NodeType(11) {
			obj.SetPrototype(js.protos["DocumentFragment"])
		} else {
			obj.SetPrototype(js.protos["Document"])
		}
	case n.Type() == html.TextNode:
		obj.SetPrototype(js.protos["Text"])
	case n.Type() == html.CommentNode:
		obj.SetPrototype(js.protos["Comment"])
	case n.Type() == html.DoctypeNode:
		obj.SetPrototype(js.protos["DocumentType"])
	default:
		obj.SetPrototype(js.protos["Node"])
	}

	obj.Set("__node", n)
	return obj
}

func (js *JS) wrapStaticNodeList(ns []*nodes.Node) *goja.Object {
	vm := js.Runtime
	obj := vm.NewObject()
	obj.SetPrototype(js.protos["NodeList"])
	obj.Set("__list", ns)
	obj.DefineDataProperty("length", vm.ToValue(len(ns)), goja.FLAG_FALSE, goja.FLAG_TRUE, goja.FLAG_TRUE)
	for i, n := range ns {
		obj.DefineDataProperty(strconv.Itoa(i), js.wrapNode(n), goja.FLAG_FALSE, goja.FLAG_TRUE, goja.FLAG_TRUE)
	}
	return obj
}

func (js *JS) wrapLiveNodeList(parent *nodes.Node) goja.Value {
	vm := js.Runtime
	obj := vm.NewObject()
	obj.SetPrototype(js.protos["NodeList"])
	obj.Set("__parent", js.wrapNode(parent))
	obj.Set("__isChildNodes", true)
	return js.wrapCollectionWithProxy(obj)
}

func (js *JS) wrapNodeList(ns []*nodes.Node) *goja.Object {
	return js.wrapStaticNodeList(ns)
}

func (js *JS) initNodePrototype(createProto func(string, *goja.Object) *goja.Object) {
	vm := js.Runtime
	nodeProto := createProto("Node", js.protos["EventTarget"])
	nodeCtor := vm.Get("Node").ToObject(vm)
	consts := map[string]int{
		"ELEMENT_NODE": 1, "ATTRIBUTE_NODE": 2, "TEXT_NODE": 3,
		"CDATA_SECTION_NODE": 4, "ENTITY_REFERENCE_NODE": 5, "ENTITY_NODE": 6,
		"PROCESSING_INSTRUCTION_NODE": 7, "COMMENT_NODE": 8, "DOCUMENT_NODE": 9,
		"DOCUMENT_TYPE_NODE": 10, "DOCUMENT_FRAGMENT_NODE": 11, "NOTATION_NODE": 12,
	}
	for k, v := range consts {
		nodeCtor.Set(k, v)
		nodeProto.Set(k, v)
	}

	nodeProto.DefineAccessorProperty("parentNode",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n == nil {
				return goja.Null()
			}
			return js.wrapNode(n.ParentNode())
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	nodeProto.DefineAccessorProperty("parentElement",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n == nil {
				return goja.Null()
			}
			p := n.ParentNode()
			if p != nil && p.Type() == html.ElementNode {
				return js.wrapNode(p)
			}
			return goja.Null()
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	nodeProto.DefineAccessorProperty("childNodes",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n == nil {
				return goja.Undefined()
			}
			return js.wrapLiveNodeList(n)
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	nodeProto.Set("appendChild", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		other := js.unwrapNode(call.Argument(0))
		if n == nil || other == nil {
			return goja.Null()
		}
		n.AppendChild(other)
		return call.Argument(0)
	})

	nodeProto.Set("removeChild", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		other := js.unwrapNode(call.Argument(0))
		if n == nil || other == nil {
			return goja.Null()
		}
		n.RemoveChild(other)
		return call.Argument(0)
	})

	nodeProto.Set("insertBefore", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		newNode := js.unwrapNode(call.Argument(0))
		refNode := js.unwrapNode(call.Argument(1))
		if n == nil || newNode == nil {
			return goja.Null()
		}
		n.InsertBefore(newNode, refNode)
		return call.Argument(0)
	})

	nodeProto.Set("replaceChild", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		newChild := js.unwrapNode(call.Argument(0))
		oldChild := js.unwrapNode(call.Argument(1))
		if n == nil || newChild == nil || oldChild == nil {
			return goja.Null()
		}
		n.ReplaceChild(newChild, oldChild)
		return call.Argument(1)
	})

	nodeProto.DefineAccessorProperty("nodeType",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n != nil {
				return vm.ToValue(int(n.Type()))
			}
			return goja.Null()
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	nodeProto.Set("cloneNode", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil {
			return goja.Null()
		}
		deep := call.Argument(0).ToBoolean()
		return js.wrapNode(js.cloneHTMLNode(n, deep))
	})
}

func (js *JS) initCharacterDataPrototype(createProto func(string, *goja.Object) *goja.Object) {
	charDataProto := createProto("CharacterData", js.protos["Node"])
	_ = createProto("Text", charDataProto)
	_ = createProto("Comment", charDataProto)

	charDataProto.DefineAccessorProperty("data",
		js.Runtime.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n != nil {
				return js.Runtime.ToValue(n.Data())
			}
			return goja.Null()
		}),
		js.Runtime.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n != nil {
				n.SetData(call.Argument(0).String())
			}
			return goja.Undefined()
		}),
		goja.FLAG_TRUE, goja.FLAG_TRUE)
}

func (js *JS) wrapDOMStringMap(n *nodes.Node) goja.Value {
	vm := js.Runtime
	obj := vm.NewObject()
	obj.SetPrototype(js.protos["DOMStringMap"])
	obj.Set("__node", js.wrapNode(n))

	proxyCtor, _ := goja.AssertConstructor(vm.Get("Proxy"))
	handler := vm.NewObject()

	handler.Set("get", func(call goja.FunctionCall) goja.Value {
		target := call.Argument(0).ToObject(vm)
		propVal := call.Argument(1)
		prop := propVal.String()

		if _, ok := propVal.(*goja.Symbol); ok {
			return target.GetSymbol(propVal.(*goja.Symbol))
		}

		if val := target.Get(prop); val != nil && !goja.IsUndefined(val) {
			return val
		}

		attrName := "data-" + camelToKebab(prop)
		if n.HasAttr(attrName) {
			return vm.ToValue(n.Attr(attrName))
		}

		return goja.Undefined()
	})

	handler.Set("set", func(call goja.FunctionCall) goja.Value {
		prop := call.Argument(1).String()
		val := call.Argument(2).String()
		attrName := "data-" + camelToKebab(prop)
		n.SetAttr(attrName, val)
		return vm.ToValue(true)
	})

	p, _ := proxyCtor(nil, obj, handler)
	return p
}

func (js *JS) wrapNamedNodeMap(n *nodes.Node) goja.Value {
	vm := js.Runtime
	obj := vm.NewObject()
	obj.SetPrototype(js.protos["NamedNodeMap"])
	obj.Set("__node", js.wrapNode(n))

	obj.DefineAccessorProperty("length", vm.ToValue(func(call goja.FunctionCall) goja.Value {
		return vm.ToValue(len(n.DomSubtree.Attr))
	}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	obj.Set("getNamedItem", func(call goja.FunctionCall) goja.Value {
		name := call.Argument(0).String()
		if n.HasAttr(name) {
			for _, a := range n.DomSubtree.Attr {
				if a.Key == name {
					return js.wrapAttr(a, n)
				}
			}
		}
		return goja.Null()
	})

	return obj // Proxy wrapping removed for brevity, can be restored if needed
}

func (js *JS) wrapAttr(attr html.Attribute, owner *nodes.Node) *goja.Object {
	vm := js.Runtime
	obj := vm.NewObject()
	obj.SetPrototype(js.protos["Attr"])
	obj.Set("name", attr.Key)
	obj.Set("value", attr.Val)
	obj.Set("ownerElement", js.wrapNode(owner))
	return obj
}
