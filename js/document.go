package js

import (
	"strings"

	"github.com/dop251/goja"
	"github.com/psilva261/mycel/nodes"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

func (js *JS) initDocumentPrototype(createProto func(string, *goja.Object) *goja.Object) {
	vm := js.Runtime
	docProto := createProto("Document", js.protos["Node"])
	_ = createProto("HTMLDocument", docProto)
	_ = createProto("XMLDocument", docProto)

	docProto.DefineAccessorProperty("documentElement",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n == nil {
				return goja.Null()
			}
			for _, c := range n.Children {
				if c.Type() == html.ElementNode {
					return js.wrapNode(c)
				}
			}
			return goja.Null()
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	docProto.DefineAccessorProperty("body",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n == nil {
				return goja.Null()
			}
			found := js.findFirstElement(n, "body")
			if found != nil {
				return js.wrapNode(found)
			}
			return goja.Null()
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	docProto.DefineAccessorProperty("head",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n == nil {
				return goja.Null()
			}
			found := js.findFirstElement(n, "head")
			if found != nil {
				return js.wrapNode(found)
			}
			return goja.Null()
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	docProto.DefineAccessorProperty("title",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n == nil {
				return vm.ToValue("")
			}
			found := js.findFirstElement(n, "title")
			if found != nil {
				return vm.ToValue(found.InnerText())
			}
			return vm.ToValue("")
		}),
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n == nil {
				return goja.Undefined()
			}
			titleText := call.Argument(0).String()
			found := js.findFirstElement(n, "title")
			if found == nil {
				head := js.findFirstElement(n, "head")
				if head != nil {
					found = &nodes.Node{
						DomSubtree: &html.Node{
							Type:     html.ElementNode,
							Data:     "title",
							DataAtom: atom.Lookup([]byte("title")),
						},
						Wrappable: true,
						Owner:     n,
					}
					head.AppendChild(found)
				}
			}
			if found != nil {
				found.SetInnerText(titleText)
			}
			return goja.Undefined()
		}), goja.FLAG_TRUE, goja.FLAG_TRUE)

	docProto.DefineAccessorProperty("implementation",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			if impl, ok := js.protos["DOMImplementation"]; ok && impl != nil {
				return impl
			}
			return goja.Undefined()
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	docProto.DefineAccessorProperty("defaultView",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n != nil && n.IsSecondary {
				return goja.Null()
			}
			return vm.GlobalObject()
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	docProto.DefineAccessorProperty("doctype",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n == nil || n.Type() != html.DocumentNode {
				return goja.Null()
			}
			for _, c := range n.Children {
				if c.Type() == html.DoctypeNode {
					return js.wrapNode(c)
				}
			}
			return goja.Null()
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	docProto.DefineAccessorProperty("readyState",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			return vm.ToValue(js.ReadyState)
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	docProto.DefineAccessorProperty("characterSet",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			this := call.This.ToObject(vm)
			if cs := this.Get("__characterSet"); cs != nil && !goja.IsUndefined(cs) {
				return cs
			}
			return vm.ToValue("UTF-8")
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)
	docProto.Set("charset", docProto.Get("characterSet"))
	docProto.Set("inputEncoding", docProto.Get("characterSet"))
	docProto.DefineAccessorProperty("contentType",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			this := call.This.ToObject(vm)
			if val := this.Get("__contentType"); val != nil && !goja.IsUndefined(val) {
				return val
			}
			return vm.ToValue("text/html")
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	docProto.DefineAccessorProperty("location",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			this := call.This.ToObject(vm)
			if val := this.Get("__location"); val != nil && !goja.IsUndefined(val) {
				return val
			}
			if call.This.SameAs(js.Document) {
				return vm.Get("location")
			}
			return goja.Null()
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	docProto.DefineAccessorProperty("cookie",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			if js.Fetcher != nil {
				return vm.ToValue(js.Fetcher.Cookie())
			}
			return vm.ToValue("")
		}),
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			if js.Fetcher != nil {
				js.Fetcher.SetCookie(call.Argument(0).String())
			}
			return goja.Undefined()
		}), goja.FLAG_TRUE, goja.FLAG_TRUE)

	docProto.DefineAccessorProperty("referrer",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			return vm.ToValue(js.Referrer)
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	docProto.DefineAccessorProperty("activeElement",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			if js.activeElement != nil {
				return js.activeElement
			}
			return js.Document.Get("body")
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	docProto.DefineAccessorProperty("images",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			return js.wrapLiveHTMLCollection(n, func(c *nodes.Node) bool {
				return c.Type() == html.ElementNode && strings.ToLower(c.Data()) == "img"
			}, true)
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	docProto.DefineAccessorProperty("scripts",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			return js.wrapLiveHTMLCollection(n, func(c *nodes.Node) bool {
				return c.Type() == html.ElementNode && strings.ToLower(c.Data()) == "script"
			}, true)
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	docProto.DefineAccessorProperty("links",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			return js.wrapLiveHTMLCollection(n, func(c *nodes.Node) bool {
				if c.Type() != html.ElementNode {
					return false
				}
				tag := strings.ToLower(c.Data())
				return (tag == "a" || tag == "area") && c.HasAttr("href")
			}, true)
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	docProto.DefineAccessorProperty("forms",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			return js.wrapLiveHTMLCollection(n, func(c *nodes.Node) bool {
				return c.Type() == html.ElementNode && strings.ToLower(c.Data()) == "form"
			}, true)
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	docProto.Set("getElementById", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil {
			panic(vm.NewTypeError("Value of 'this' is not a Document"))
		}
		id := call.Argument(0).String()
		found := js.findByID(n, id)
		if found != nil {
			return js.wrapNode(found)
		}
		return goja.Null()
	})

	docProto.Set("getElementsByTagName", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil {
			panic(vm.NewTypeError("Value of 'this' is not a Document"))
		}
		tag := call.Argument(0).String()
		return js.wrapLiveHTMLCollection(n, func(c *nodes.Node) bool {
			if tag == "*" {
				return c.Type() == html.ElementNode
			}
			return c.Type() == html.ElementNode && strings.EqualFold(c.DomSubtree.Data, tag)
		}, true)
	})

	docProto.Set("getElementsByClassName", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil {
			panic(vm.NewTypeError("Value of 'this' is not a Document"))
		}
		classes := strings.Fields(call.Argument(0).String())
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

	docProto.Set("getElementsByName", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil {
			panic(vm.NewTypeError("Value of 'this' is not a Document"))
		}
		name := call.Argument(0).String()
		return js.wrapLiveHTMLCollection(n, func(c *nodes.Node) bool {
			return c.Type() == html.ElementNode && c.Attr("name") == name
		}, true)
	})

	docProto.Set("getElementsByTagNameNS", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil {
			panic(vm.NewTypeError("Value of 'this' is not a Document"))
		}
		ns := call.Argument(0).String()
		tag := call.Argument(1).String()
		return js.wrapLiveHTMLCollection(n, func(c *nodes.Node) bool {
			if c.Type() != html.ElementNode {
				return false
			}
			data := c.DomSubtree
			if tag != "*" && !strings.EqualFold(data.Data, tag) {
				return false
			}
			if ns != "*" && data.Namespace != ns {
				return false
			}
			return true
		}, true)
	})

	docProto.Set("querySelector", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil {
			panic(vm.NewTypeError("Value of 'this' is not a Document"))
		}
		sel := call.Argument(0).String()
		ns, err := n.Query(sel)
		if err != nil || len(ns) == 0 {
			return goja.Null()
		}
		return js.wrapNode(ns[0])
	})

	docProto.Set("querySelectorAll", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil {
			panic(vm.NewTypeError("Value of 'this' is not a Document"))
		}
		sel := call.Argument(0).String()
		ns, err := n.Query(sel)
		if err != nil {
			return js.wrapNodeList(nil)
		}
		return js.wrapNodeList(ns)
	})

	docProto.Set("createElement", func(call goja.FunctionCall) goja.Value {
		tag := call.Argument(0).String()
		namespace := ""
		if isXML := call.This.ToObject(vm).Get("_isXMLDocument"); isXML != nil && isXML.ToBoolean() {
			namespace = ""
		}
		n := &nodes.Node{
			DomSubtree: &html.Node{
				Type:      html.ElementNode,
				Data:      tag,
				DataAtom:  atom.Lookup([]byte(strings.ToLower(tag))),
				Namespace: namespace,
			},
			Wrappable: true,
			Owner:     js.unwrapNode(call.This),
		}
		return js.wrapNode(n)
	})

	docProto.Set("createElementNS", func(call goja.FunctionCall) goja.Value {
		ns := call.Argument(0).String()
		tag := call.Argument(1).String()
		n := &nodes.Node{
			DomSubtree: &html.Node{
				Type:      html.ElementNode,
				Data:      tag,
				Namespace: ns,
				DataAtom:  atom.Lookup([]byte(strings.ToLower(tag))),
			},
			Wrappable: true,
			Owner:     js.unwrapNode(call.This),
		}
		return js.wrapNode(n)
	})

	docProto.Set("createTextNode", func(call goja.FunctionCall) goja.Value {
		txt := call.Argument(0).String()
		n := &nodes.Node{
			DomSubtree: &html.Node{
				Type: html.TextNode,
				Data: txt,
			},
			Text:      txt,
			Wrappable: true,
			Owner:     js.unwrapNode(call.This),
		}
		return js.wrapNode(n)
	})

	docProto.Set("createComment", func(call goja.FunctionCall) goja.Value {
		txt := call.Argument(0).String()
		n := &nodes.Node{
			DomSubtree: &html.Node{
				Type: html.CommentNode,
				Data: txt,
			},
			Wrappable: true,
			Owner:     js.unwrapNode(call.This),
		}
		return js.wrapNode(n)
	})

	docProto.Set("createDocumentFragment", func(call goja.FunctionCall) goja.Value {
		n := &nodes.Node{
			DomSubtree: &html.Node{
				Type: html.NodeType(11),
				Data: "#document-fragment",
			},
			Wrappable: true,
			Owner:     js.unwrapNode(call.This),
		}
		return js.wrapNode(n)
	})

	docProto.Set("createProcessingInstruction", func(call goja.FunctionCall) goja.Value {
		target := call.Argument(0).String()
		data := call.Argument(1).String()
		n := &nodes.Node{
			DomSubtree: &html.Node{
				Type: html.NodeType(7), // ProcessingInstructionNode
				Data: target,
			},
			Wrappable: true,
			Owner:     js.unwrapNode(call.This),
		}
		// Data is often stored in an attribute or just trailing data in the node
		// For WPT, we just need it to exist and have correct type
		n.DomSubtree.Attr = []html.Attribute{{Key: "data", Val: data}}
		return js.wrapNode(n)
	})

	docProto.Set("createCDATASection", func(call goja.FunctionCall) goja.Value {
		data := call.Argument(0).String()
		n := &nodes.Node{
			DomSubtree: &html.Node{
				Type: html.NodeType(12), // CDATASectionNode
				Data: data,
			},
			Wrappable: true,
			Owner:     js.unwrapNode(call.This),
		}
		return js.wrapNode(n)
	})

	docProto.Set("createAttribute", func(call goja.FunctionCall) goja.Value {
		name := call.Argument(0).String()
		return js.wrapAttr(html.Attribute{Key: name}, nil)
	})

	docProto.Set("createAttributeNS", func(call goja.FunctionCall) goja.Value {
		ns := call.Argument(0).String()
		name := call.Argument(1).String()
		return js.wrapAttr(html.Attribute{Namespace: ns, Key: name}, nil)
	})

	docProto.Set("adoptNode", func(call goja.FunctionCall) goja.Value {
		nVal := call.Argument(0)
		n := js.unwrapNode(nVal)
		if n == nil {
			panic(vm.NewTypeError("adoptNode requires a Node"))
		}
		if n.Type() == html.DocumentNode || n.Type() == html.DoctypeNode {
			js.throwDOMException("HierarchyRequestError", "Cannot adopt this node type")
		}
		if n.ParentNode() != nil {
			n.ParentNode().RemoveChild(n)
		}
		n.SetOwner(js.unwrapNode(call.This))
		return nVal
	})

	docProto.Set("importNode", func(call goja.FunctionCall) goja.Value {
		nVal := call.Argument(0)
		n := js.unwrapNode(nVal)
		if n == nil {
			panic(vm.NewTypeError("importNode requires a Node"))
		}
		deep := call.Argument(1).ToBoolean()
		clone := js.cloneHTMLNode(n, deep)
		clone.SetOwner(js.unwrapNode(call.This))
		return js.wrapNode(clone)
	})

	docProto.Set("createEvent", func(call goja.FunctionCall) goja.Value {
		name := strings.ToLower(call.Argument(0).String())
		var ctor goja.Value
		switch name {
		case "event", "events", "htmlevents":
			ctor = vm.Get("Event")
		case "customevent":
			ctor = vm.Get("CustomEvent")
		default:
			ctor = vm.Get("Event")
		}
		c, _ := goja.AssertConstructor(ctor)
		ev, _ := c(nil, vm.ToValue(""))
		return ev
	})

	docProto.Set("createNodeIterator", func(call goja.FunctionCall) goja.Value {
		root := call.Argument(0)
		if goja.IsUndefined(root) || goja.IsNull(root) || js.unwrapNode(root) == nil {
			panic(vm.NewTypeError("Failed to execute 'createNodeIterator' on 'Document': parameter 1 is not of type 'Node'."))
		}
		whatToShow := 0xFFFFFFFF
		if len(call.Arguments) > 1 && !goja.IsUndefined(call.Argument(1)) {
			whatToShow = int(call.Argument(1).ToInteger())
		}
		var filter goja.Value = goja.Null()
		if len(call.Arguments) > 2 && !goja.IsUndefined(call.Argument(2)) {
			filter = call.Argument(2)
		}

		it := vm.NewObject()
		it.SetPrototype(js.protos["NodeIterator"])
		it.DefineDataProperty("root", root, goja.FLAG_FALSE, goja.FLAG_FALSE, goja.FLAG_TRUE)
		it.DefineDataProperty("whatToShow", vm.ToValue(whatToShow), goja.FLAG_FALSE, goja.FLAG_FALSE, goja.FLAG_TRUE)
		it.DefineDataProperty("filter", filter, goja.FLAG_FALSE, goja.FLAG_FALSE, goja.FLAG_TRUE)
		it.Set("_referenceNode", root)
		it.Set("_pointerBeforeReferenceNode", true)
		return it
	})

	docProto.Set("createTreeWalker", func(call goja.FunctionCall) goja.Value {
		root := call.Argument(0)
		if goja.IsUndefined(root) || goja.IsNull(root) || js.unwrapNode(root) == nil {
			panic(vm.NewTypeError("Failed to execute 'createTreeWalker' on 'Document': parameter 1 is not of type 'Node'."))
		}
		whatToShow := 0xFFFFFFFF
		if len(call.Arguments) > 1 && !goja.IsUndefined(call.Argument(1)) {
			whatToShow = int(call.Argument(1).ToInteger())
		}
		var filter goja.Value = goja.Null()
		if len(call.Arguments) > 2 && !goja.IsUndefined(call.Argument(2)) {
			filter = call.Argument(2)
		}

		tw := vm.NewObject()
		tw.SetPrototype(js.protos["TreeWalker"])
		tw.DefineDataProperty("root", root, goja.FLAG_FALSE, goja.FLAG_FALSE, goja.FLAG_TRUE)
		tw.DefineDataProperty("whatToShow", vm.ToValue(whatToShow), goja.FLAG_FALSE, goja.FLAG_FALSE, goja.FLAG_TRUE)
		tw.DefineDataProperty("filter", filter, goja.FLAG_FALSE, goja.FLAG_FALSE, goja.FLAG_TRUE)
		tw.Set("_currentNode", root)
		return tw
	})

	docProto.Set("createRange", func(call goja.FunctionCall) goja.Value {
		r := vm.NewObject()
		if proto, ok := js.protos["Range"]; ok {
			r.SetPrototype(proto)
		}
		r.Set("__startContainer", js.Document)
		r.Set("__startOffset", 0)
		r.Set("__endContainer", js.Document)
		r.Set("__endOffset", 0)

		js.mu.Lock()
		js.activeRanges = append(js.activeRanges, r)
		js.mu.Unlock()

		return r
	})

	docProto.Set("getSelection", func(call goja.FunctionCall) goja.Value {
		return js.getSelection(call)
	})

	docProto.Set("write", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil {
			panic(vm.NewTypeError("Value of 'this' is not a Document"))
		}
		markup := ""
		for _, arg := range call.Arguments {
			markup += arg.String()
		}
		body := n.Find("body")
		if body == nil {
			body = n.Find("html")
			if body == nil {
				body = n
			}
		}
		nodes_parsed, _ := html.ParseFragment(strings.NewReader(markup), body.DomSubtree)
		for _, np := range nodes_parsed {
			body.AppendChild(nodes.FromHTML(np))
		}
		return goja.Undefined()
	})

	docProto.Set("open", func(call goja.FunctionCall) goja.Value { return call.This })
	docProto.Set("close", func(call goja.FunctionCall) goja.Value { return goja.Undefined() })

	js.initDOMImplementation(vm)
}

func (js *JS) initRangePrototype(createProto func(string, *goja.Object) *goja.Object) {
	vm := js.Runtime
	rangeProto := createProto("Range", nil)

	rangeProto.Set("detach", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		js.mu.Lock()
		defer js.mu.Unlock()
		for i, r := range js.activeRanges {
			if r == this {
				js.activeRanges = append(js.activeRanges[:i], js.activeRanges[i+1:]...)
				break
			}
		}
		return goja.Undefined()
	})

	rangeProto.Set("createContextualFragment", func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) == 0 {
			panic(vm.NewTypeError("createContextualFragment requires 1 argument"))
		}
		str := call.Argument(0).String()
		docNode := js.unwrapNode(js.Document)
		var context *html.Node
		if docNode != nil {
			context = docNode.DomSubtree
			var findBody func(*html.Node) *html.Node
			findBody = func(n *html.Node) *html.Node {
				if n.Type == html.ElementNode && n.Data == "body" {
					return n
				}
				for c := n.FirstChild; c != nil; c = c.NextSibling {
					if found := findBody(c); found != nil {
						return found
					}
				}
				return nil
			}
			if found := findBody(docNode.DomSubtree); found != nil {
				context = found
			}
		}
		if context == nil || context.Type != html.ElementNode {
			context = &html.Node{
				Type:     html.ElementNode,
				Data:     "body",
				DataAtom: atom.Body,
			}
		}
		nodes_parsed, _ := html.ParseFragment(strings.NewReader(str), context)
		frag := &nodes.Node{
			DomSubtree: &html.Node{Type: html.NodeType(11)},
			Wrappable:  true,
		}
		for _, np := range nodes_parsed {
			frag.AppendChild(nodes.FromHTML(np))
		}
		return js.wrapNode(frag)
	})

	rangeProto.DefineAccessorProperty("startContainer",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			this := call.This.ToObject(vm)
			if n := this.Get("__startContainer"); n != nil && !goja.IsUndefined(n) && !goja.IsNull(n) {
				return n
			}
			return js.Document
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	rangeProto.DefineAccessorProperty("startOffset",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			this := call.This.ToObject(vm)
			if off := this.Get("__startOffset"); off != nil && !goja.IsUndefined(off) {
				return off
			}
			return vm.ToValue(0)
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	rangeProto.DefineAccessorProperty("endContainer",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			this := call.This.ToObject(vm)
			if n := this.Get("__endContainer"); n != nil && !goja.IsUndefined(n) && !goja.IsNull(n) {
				return n
			}
			return js.Document
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	rangeProto.DefineAccessorProperty("endOffset",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			this := call.This.ToObject(vm)
			if off := this.Get("__endOffset"); off != nil && !goja.IsUndefined(off) {
				return off
			}
			return vm.ToValue(0)
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	rangeProto.DefineAccessorProperty("collapsed",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			this := call.This.ToObject(vm)
			startC := this.Get("__startContainer")
			endC := this.Get("__endContainer")
			startOff := this.Get("__startOffset")
			endOff := this.Get("__endOffset")
			if startC != nil && endC != nil && !goja.IsUndefined(startC) && !goja.IsNull(startC) &&
				!goja.IsUndefined(endC) && !goja.IsNull(endC) &&
				startC.SameAs(endC) && startOff.ToInteger() == endOff.ToInteger() {
				return vm.ToValue(true)
			}
			return vm.ToValue(false)
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	rangeProto.DefineAccessorProperty("commonAncestorContainer",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			this := call.This.ToObject(vm)
			startC := js.unwrapNode(this.Get("__startContainer"))
			endC := js.unwrapNode(this.Get("__endContainer"))
			if startC == nil || endC == nil {
				return js.Document
			}
			// Simplified: look for common ancestor
			sParent := startC
			for sParent != nil {
				eParent := endC
				for eParent != nil {
					if sParent == eParent {
						return js.wrapNode(sParent)
					}
					eParent = eParent.ParentNode()
				}
				sParent = sParent.ParentNode()
			}
			return js.Document
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	rangeProto.Set("selectNode", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		n := js.unwrapNode(call.Argument(0))
		if n == nil {
			return goja.Undefined()
		}
		parent := n.ParentNode()
		if parent == nil {
			return goja.Undefined()
		}
		idx := -1
		for i, c := range parent.Children {
			if c == n {
				idx = i
				break
			}
		}
		this.Set("__startContainer", js.wrapNode(parent))
		this.Set("__startOffset", idx)
		this.Set("__endContainer", js.wrapNode(parent))
		this.Set("__endOffset", idx+1)
		return goja.Undefined()
	})

	rangeProto.Set("selectNodeContents", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		n := js.unwrapNode(call.Argument(0))
		if n == nil {
			return goja.Undefined()
		}
		this.Set("__startContainer", call.Argument(0))
		this.Set("__startOffset", 0)
		this.Set("__endContainer", call.Argument(0))
		this.Set("__endOffset", len(n.Children))
		return goja.Undefined()
	})

	rangeProto.Set("setStart", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		this.Set("__startContainer", call.Argument(0))
		this.Set("__startOffset", call.Argument(1))
		return goja.Undefined()
	})

	rangeProto.Set("setEnd", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		this.Set("__endContainer", call.Argument(0))
		this.Set("__endOffset", call.Argument(1))
		return goja.Undefined()
	})

	rangeProto.Set("collapse", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		toStart := call.Argument(0).ToBoolean()
		if toStart {
			this.Set("__endContainer", this.Get("__startContainer"))
			this.Set("__endOffset", this.Get("__startOffset"))
		} else {
			this.Set("__startContainer", this.Get("__endContainer"))
			this.Set("__startOffset", this.Get("__endOffset"))
		}
		return goja.Undefined()
	})

	rangeProto.Set("setStartBefore", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		n := js.unwrapNode(call.Argument(0))
		if n == nil || n.ParentNode() == nil {
			return goja.Undefined()
		}
		parent := n.ParentNode()
		idx := -1
		for i, c := range parent.Children {
			if c == n {
				idx = i
				break
			}
		}
		this.Set("__startContainer", js.wrapNode(parent))
		this.Set("__startOffset", idx)
		return goja.Undefined()
	})

	rangeProto.Set("setStartAfter", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		n := js.unwrapNode(call.Argument(0))
		if n == nil || n.ParentNode() == nil {
			return goja.Undefined()
		}
		parent := n.ParentNode()
		idx := -1
		for i, c := range parent.Children {
			if c == n {
				idx = i
				break
			}
		}
		this.Set("__startContainer", js.wrapNode(parent))
		this.Set("__startOffset", idx+1)
		return goja.Undefined()
	})

	rangeProto.Set("setEndBefore", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		n := js.unwrapNode(call.Argument(0))
		if n == nil || n.ParentNode() == nil {
			return goja.Undefined()
		}
		parent := n.ParentNode()
		idx := -1
		for i, c := range parent.Children {
			if c == n {
				idx = i
				break
			}
		}
		this.Set("__endContainer", js.wrapNode(parent))
		this.Set("__endOffset", idx)
		return goja.Undefined()
	})

	rangeProto.Set("setEndAfter", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		n := js.unwrapNode(call.Argument(0))
		if n == nil || n.ParentNode() == nil {
			return goja.Undefined()
		}
		parent := n.ParentNode()
		idx := -1
		for i, c := range parent.Children {
			if c == n {
				idx = i
				break
			}
		}
		this.Set("__endContainer", js.wrapNode(parent))
		this.Set("__endOffset", idx+1)
		return goja.Undefined()
	})

	rangeProto.Set("deleteContents", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		startC := js.unwrapNode(this.Get("__startContainer"))
		endC := js.unwrapNode(this.Get("__endContainer"))
		startOff := int(this.Get("__startOffset").ToInteger())
		endOff := int(this.Get("__endOffset").ToInteger())

		if startC == endC && startC != nil {
			if startOff < endOff {
				for i := endOff - 1; i >= startOff; i-- {
					if i < len(startC.Children) {
						startC.RemoveChild(startC.Children[i])
					}
				}
				this.Set("__endOffset", startOff)
			}
		}
		return goja.Undefined()
	})

	rangeProto.Set("insertNode", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		newNode := js.unwrapNode(call.Argument(0))
		if newNode == nil {
			return goja.Undefined()
		}
		startC := js.unwrapNode(this.Get("__startContainer"))
		startOff := int(this.Get("__startOffset").ToInteger())
		if startC != nil {
			if startOff >= len(startC.Children) {
				startC.AppendChild(newNode)
			} else {
				startC.InsertBefore(newNode, startC.Children[startOff])
			}
		}
		return goja.Undefined()
	})

	rangeProto.Set("surroundContents", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		newParent := js.unwrapNode(call.Argument(0))
		if newParent == nil {
			return goja.Undefined()
		}

		// Simplified surroundContents:
		// 1. extractContents (we don't have it yet, let's just move children)
		// Actually, let's just move the selected nodes into newParent
		startC := js.unwrapNode(this.Get("__startContainer"))
		endC := js.unwrapNode(this.Get("__endContainer"))
		startOff := int(this.Get("__startOffset").ToInteger())
		endOff := int(this.Get("__endOffset").ToInteger())

		if startC == endC && startC != nil {
			extracted := make([]*nodes.Node, 0)
			for i := startOff; i < endOff && i < len(startC.Children); i++ {
				extracted = append(extracted, startC.Children[i])
			}
			for _, n := range extracted {
				startC.RemoveChild(n)
				newParent.AppendChild(n)
			}
			if startOff >= len(startC.Children) {
				startC.AppendChild(newParent)
			} else {
				startC.InsertBefore(newParent, startC.Children[startOff])
			}
		}
		return goja.Undefined()
	})

	rangeProto.Set("cloneRange", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		newRange := vm.NewObject()
		newRange.SetPrototype(rangeProto)
		newRange.Set("__startContainer", this.Get("__startContainer"))
		newRange.Set("__startOffset", this.Get("__startOffset"))
		newRange.Set("__endContainer", this.Get("__endContainer"))
		newRange.Set("__endOffset", this.Get("__endOffset"))

		js.mu.Lock()
		js.activeRanges = append(js.activeRanges, newRange)
		js.mu.Unlock()

		return newRange
	})
}

func (js *JS) initDOMImplementation(vm *goja.Runtime) {
	domImplementation := vm.NewObject()

	domImplementation.Set("hasFeature", func(call goja.FunctionCall) goja.Value {
		return vm.ToValue(true)
	})

	domImplementation.Set("createDocument", func(call goja.FunctionCall) goja.Value {
		nsVal := call.Argument(0)
		qnameVal := call.Argument(1)
		ns := ""
		if !goja.IsNull(nsVal) && !goja.IsUndefined(nsVal) {
			ns = nsVal.String()
		}
		qname := ""
		if !goja.IsNull(qnameVal) && !goja.IsUndefined(qnameVal) {
			qname = qnameVal.String()
		}

		doc := &nodes.Node{
			DomSubtree:  &html.Node{Type: html.DocumentNode},
			Wrappable:   true,
			IsSecondary: true,
		}
		doc.Listener = js
		if qname != "" && qname != "null" {
			el := &nodes.Node{
				DomSubtree: &html.Node{
					Type:      html.ElementNode,
					Data:      qname,
					Namespace: ns,
				},
				Wrappable: true,
			}
			doc.AppendChild(el)
		}
		wrapped := js.wrapNode(doc).ToObject(vm)
		wrapped.Set("implementation", domImplementation)
		wrapped.Set("_isSecondaryDocument", true)
		// Mark as XML document if it has a non-XHTML namespace or no namespace
		if ns != "http://www.w3.org/1999/xhtml" {
			wrapped.Set("_isXMLDocument", true)
		}
		return wrapped
	})

	domImplementation.Set("createHTMLDocument", func(call goja.FunctionCall) goja.Value {
		title := call.Argument(0).String()
		doc := &nodes.Node{
			DomSubtree:  &html.Node{Type: html.DocumentNode},
			Wrappable:   true,
			IsSecondary: true,
		}
		doc.Listener = js
		wrapped := js.wrapNode(doc).ToObject(vm)

		dt := &nodes.Node{
			DomSubtree: &html.Node{Type: html.DoctypeNode, Data: "html"},
			Wrappable:  true,
		}
		doc.AppendChild(dt)

		htmlEl := &nodes.Node{
			DomSubtree: &html.Node{Type: html.ElementNode, Data: "html"},
			Wrappable:  true,
		}
		doc.AppendChild(htmlEl)

		headEl := &nodes.Node{
			DomSubtree: &html.Node{Type: html.ElementNode, Data: "head"},
			Wrappable:  true,
		}
		htmlEl.AppendChild(headEl)

		titleEl := &nodes.Node{
			DomSubtree: &html.Node{Type: html.ElementNode, Data: "title"},
			Wrappable:  true,
		}
		headEl.AppendChild(titleEl)
		titleEl.SetInnerText(title)

		bodyEl := &nodes.Node{
			DomSubtree: &html.Node{Type: html.ElementNode, Data: "body"},
			Wrappable:  true,
		}
		htmlEl.AppendChild(bodyEl)

		wrapped.Set("implementation", domImplementation)
		wrapped.Set("_isSecondaryDocument", true)
		return wrapped
	})
}

func (js *JS) initDocumentFragmentPrototype(createProto func(string, *goja.Object) *goja.Object) {
	vm := js.Runtime
	fragProto := createProto("DocumentFragment", js.protos["Node"])

	fragProto.Set("getElementById", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil {
			panic(vm.NewTypeError("Value of 'this' is not a DocumentFragment"))
		}
		id := call.Argument(0).String()
		found := js.findByID(n, id)
		if found != nil {
			return js.wrapNode(found)
		}
		return goja.Null()
	})

	fragProto.Set("querySelector", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil {
			panic(vm.NewTypeError("Value of 'this' is not a Node"))
		}
		sel := call.Argument(0).String()
		ns, err := n.Query(sel)
		if err != nil || len(ns) == 0 {
			return goja.Null()
		}
		return js.wrapNode(ns[0])
	})

	fragProto.Set("querySelectorAll", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil {
			panic(vm.NewTypeError("Value of 'this' is not a Node"))
		}
		sel := call.Argument(0).String()
		ns, err := n.Query(sel)
		if err != nil {
			return js.wrapNodeList(nil)
		}
		return js.wrapNodeList(ns)
	})

	js.addParentNodeMethods(fragProto)
}

func (js *JS) initProcessingInstructionPrototype(createProto func(string, *goja.Object) *goja.Object) {
	vm := js.Runtime
	proto := createProto("ProcessingInstruction", js.protos["CharacterData"])
	proto.DefineAccessorProperty("target",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n != nil {
				return vm.ToValue(n.Data())
			}
			return goja.Null()
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)
}

func (js *JS) initCDATASectionPrototype(createProto func(string, *goja.Object) *goja.Object) {
	createProto("CDATASection", js.protos["Text"])
}
