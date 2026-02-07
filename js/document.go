package js

import (
	"strconv"
	"strings"

	"github.com/dop251/goja"
	log "github.com/psilva261/mycel/logger"
	"github.com/psilva261/mycel/nodes"
	"github.com/psilva261/mycel/style"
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
				if c.Type() == html.ElementNode && strings.ToLower(c.Data()) == "html" {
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
			// Setter for title could be implemented if needed
			return goja.Undefined()
		}), goja.FLAG_TRUE, goja.FLAG_TRUE)

	// Document constructor - creates a plain XML document (not HTML)
	docCtor := vm.ToValue(func(call goja.ConstructorCall) *goja.Object {
		n := &nodes.Node{
			DomSubtree: &html.Node{
				Type: html.DocumentNode,
			},
			Wrappable: true,
		}
		obj := js.wrapNode(n)
		obj.SetPrototype(docProto)
		// Mark as non-HTML document (no XHTML namespace for createElement)
		obj.Set("_isXMLDocument", true)
		return obj
	}).ToObject(vm)
	docCtor.Set("prototype", docProto)
	docProto.Set("constructor", docCtor)
	vm.Set("Document", docCtor)

	docFragProto := createProto("DocumentFragment", js.protos["Node"])
	// Override the default constructor for DocumentFragment to create a real node
	vm.Set("DocumentFragment", func(call goja.ConstructorCall) *goja.Object {
		n := &nodes.Node{
			DomSubtree: &html.Node{
				Type: html.NodeType(11),
				Data: "#document-fragment",
			},
			Wrappable: true,
		}
		obj := js.wrapNode(n)
		obj.SetPrototype(docFragProto)
		return obj
	})
	docFragProto.Set("constructor", vm.Get("DocumentFragment"))

	// DocumentFragment methods
	docFragProto.Set("getElementById", func(call goja.FunctionCall) goja.Value {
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

	parentMethods := func(proto *goja.Object) {
		proto.Set("append", func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n == nil {
				panic(vm.NewTypeError("Value of 'this' is not a Node"))
			}
			for _, arg := range call.Arguments {
				if node := js.unwrapNode(arg); node != nil {
					n.AppendChild(node)
				} else {
					txt := &nodes.Node{DomSubtree: &html.Node{Type: html.TextNode, Data: arg.String()}, Text: arg.String(), Wrappable: true}
					n.AppendChild(txt)
				}
			}
			return goja.Undefined()
		})

		proto.Set("prepend", func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n == nil {
				panic(vm.NewTypeError("Value of 'this' is not a Node"))
			}
			first := n.FirstChild()
			for _, arg := range call.Arguments {
				var newNode *nodes.Node
				if node := js.unwrapNode(arg); node != nil {
					newNode = node
				} else {
					newNode = &nodes.Node{DomSubtree: &html.Node{Type: html.TextNode, Data: arg.String()}, Text: arg.String(), Wrappable: true}
				}
				if first == nil {
					n.AppendChild(newNode)
				} else {
					n.InsertBefore(newNode, first)
				}
			}
			return goja.Undefined()
		})
	}

	parentMethods(docProto)
	parentMethods(docFragProto)

	// Document methods
	docProto.DefineAccessorProperty("implementation",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			if impl, ok := js.protos["DOMImplementation"]; ok && impl != nil {
				return impl
			}
			return goja.Undefined()
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	docProto.DefineAccessorProperty("defaultView",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			return vm.GlobalObject()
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
				body = n // Fallback
			}
		}
		nodes_parsed, err := html.ParseFragment(strings.NewReader(markup), body.DomSubtree)
		if err != nil {
			log.Errorf("js document.write parse error: %v", err)
			return goja.Undefined()
		}
		for _, np := range nodes_parsed {
			child := nodes.FromHTML(np)
			body.AppendChild(child)
		}
		return goja.Undefined()
	})

	docProto.Set("open", func(call goja.FunctionCall) goja.Value { return call.This })
	docProto.Set("close", func(call goja.FunctionCall) goja.Value { return goja.Undefined() })

	docProto.DefineAccessorProperty("images",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n == nil {
				return goja.Undefined()
			}
			return js.wrapLiveHTMLCollection(n, func(c *nodes.Node) bool {
				return c.Type() == html.ElementNode && c.Data() == "img"
			}, true)
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	docProto.DefineAccessorProperty("forms",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n == nil {
				return goja.Undefined()
			}
			return js.wrapLiveHTMLCollection(n, func(c *nodes.Node) bool {
				return c.Type() == html.ElementNode && c.Data() == "form"
			}, true)
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	docProto.DefineAccessorProperty("readyState",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			return vm.ToValue("complete")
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

	docProto.DefineAccessorProperty("documentElement",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n == nil || n.Type() != html.DocumentNode {
				return goja.Null()
			}
			for _, c := range n.Children {
				if c.Type() == html.ElementNode {
					return js.wrapNode(c)
				}
			}
			return goja.Null()
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	docProto.DefineAccessorProperty("title",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n == nil || n.Type() != html.DocumentNode {
				return goja.Null()
			}

			// Quick find title element in head
			var head *nodes.Node
			for _, c := range n.Children {
				if c.Type() == html.ElementNode && c.Data() == "html" {
					for _, hc := range c.Children {
						if hc.Type() == html.ElementNode && hc.Data() == "head" {
							head = hc
							break
						}
					}
				}
			}
			if head != nil {
				for _, c := range head.Children {
					if c.Type() == html.ElementNode && c.Data() == "title" {
						var txt string
						for _, tc := range c.Children {
							if tc.Type() == html.TextNode {
								txt += tc.Data()
							}
						}
						return vm.ToValue(txt)
					}
				}
			}
			return vm.ToValue("")
		}),
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			return goja.Undefined()
		}),
		goja.FLAG_TRUE, goja.FLAG_TRUE)

	docProto.Set("querySelector", func(call goja.FunctionCall) goja.Value {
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

	docProto.Set("querySelectorAll", func(call goja.FunctionCall) goja.Value {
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

	docProto.Set("evaluate", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil {
			panic(vm.NewTypeError("Value of 'this' is not a Node"))
		}
		xpath := call.Argument(0).String()
		typeArg := 0
		if len(call.Arguments) > 3 {
			typeArg = int(call.Argument(3).ToInteger())
		}
		res, err := n.XPath(xpath)
		if err != nil {
			return js.wrapXPathResult(nil, typeArg)
		}
		return js.wrapXPathResult(res, typeArg)
	})

	docProto.DefineAccessorProperty("characterSet",
		vm.ToValue(func(call goja.FunctionCall) goja.Value { return vm.ToValue("UTF-8") }), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)
	docProto.DefineAccessorProperty("charset",
		vm.ToValue(func(call goja.FunctionCall) goja.Value { return vm.ToValue("UTF-8") }), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)
	docProto.DefineAccessorProperty("inputEncoding",
		vm.ToValue(func(call goja.FunctionCall) goja.Value { return vm.ToValue("UTF-8") }), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)
	docProto.DefineAccessorProperty("origin",
		vm.ToValue(func(call goja.FunctionCall) goja.Value { return vm.ToValue("null") }), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	docProto.DefineAccessorProperty("styleSheets",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n == nil {
				emptyList := vm.NewObject()
				emptyList.Set("length", 0)
				emptyList.Set("item", func(call goja.FunctionCall) goja.Value {
					return goja.Null()
				})
				return emptyList
			}
			var sheets []*nodes.Node
			var traverse func(*nodes.Node)
			traverse = func(curr *nodes.Node) {
				if curr.Type() == html.ElementNode {
					if curr.Data() == "style" {
						sheets = append(sheets, curr)
					} else if curr.Data() == "link" && curr.Attr("rel") == "stylesheet" {
						sheets = append(sheets, curr)
					}
				}
				for _, c := range curr.Children {
					traverse(c)
				}
			}
			traverse(n)

			styleSheetList := vm.NewObject()
			styleSheetList.Set("length", len(sheets))
			for i, sheet := range sheets {
				styleSheetList.Set(strconv.Itoa(i), js.wrapCSSStyleSheet(nil)) // FIXME: pass actual rules
				_ = sheet                                                      // avoid unused
			}
			styleSheetList.Set("item", func(call goja.FunctionCall) goja.Value {
				idx := int(call.Argument(0).ToInteger())
				if idx >= 0 && idx < len(sheets) {
					return styleSheetList.Get(strconv.Itoa(idx))
				}
				return goja.Null()
			})
			return styleSheetList
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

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

	docProto.Set("getElementsByClassName", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil {
			panic(vm.NewTypeError("Value of 'this' is not a Document"))
		}
		class := call.Argument(0).String()
		targetClasses := strings.Fields(class)
		return js.wrapLiveHTMLCollection(n, func(c *nodes.Node) bool {
			if c.Type() != html.ElementNode {
				return false
			}
			nodeClasses := strings.Fields(c.Attr("class"))
			for _, target := range targetClasses {
				found := false
				for _, cl := range nodeClasses {
					if cl == target {
						found = true
						break
					}
				}
				if !found {
					return false
				}
			}
			return true
		}, true)
	})

	docProto.Set("createElement", func(call goja.FunctionCall) goja.Value {
		tag := call.Argument(0).String()
		namespace := "http://www.w3.org/1999/xhtml"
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
		}
		return js.wrapNode(n)
	})

	docProto.Set("createDocumentType", func(call goja.FunctionCall) goja.Value {
		n := &nodes.Node{DomSubtree: &html.Node{Type: html.DoctypeNode, Data: call.Argument(0).String()}, Wrappable: true}
		return js.wrapNode(n)
	})

	docProto.Set("createCDATASection", func(call goja.FunctionCall) goja.Value {
		txt := call.Argument(0).String()
		n := &nodes.Node{
			DomSubtree: &html.Node{
				Type: html.TextNode,
				Data: txt,
			},
			Text:      txt,
			Wrappable: true,
		}
		return js.wrapNode(n)
	})

	docProto.Set("createProcessingInstruction", func(call goja.FunctionCall) goja.Value {
		target := call.Argument(0).String()
		data := call.Argument(1).String()
		n := &nodes.Node{
			DomSubtree: &html.Node{
				Type: html.CommentNode,
				Data: "PI:" + target + " " + data,
			},
			Wrappable: true,
		}
		return js.wrapNode(n)
	})

	docProto.Set("createEvent", func(call goja.FunctionCall) goja.Value {
		name := strings.ToLower(call.Argument(0).String())
		var ctor goja.Value
		switch name {
		case "event", "events", "htmlevents":
			ctor = vm.Get("Event")
		case "customevent":
			ctor = vm.Get("CustomEvent")
		case "uievents", "uievent":
			ctor = vm.Get("UIEvent")
		case "mouseevents", "mouseevent":
			ctor = vm.Get("MouseEvent")
		case "keyboardevents", "keyboardevent":
			ctor = vm.Get("KeyboardEvent")
		case "focusevents", "focusevent":
			ctor = vm.Get("FocusEvent")
		case "inputevents", "inputevent":
			ctor = vm.Get("InputEvent")
		case "touchevents", "touchevent":
			ctor = vm.Get("TouchEvent")
		case "pointerevents", "pointerevent":
			ctor = vm.Get("PointerEvent")
		case "wheelevents", "wheelevent":
			ctor = vm.Get("WheelEvent")
		default:
			ctor = vm.Get("Event")
		}
		c, ok := goja.AssertConstructor(ctor)
		if !ok {
			log.Errorf("createEvent: %s constructor is NOT a constructor", name)
			return goja.Null()
		}
		log.Infof("createEvent: calling constructor for %s", name)
		ev, err := c(nil, vm.ToValue(""))
		if err != nil {
			log.Errorf("createEvent: constructor error: %v", err)
		}
		return ev
	})

	docProto.DefineAccessorProperty("compatMode",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n == nil {
				return goja.Undefined()
			}
			if n.Type() == html.DocumentNode {
				for child := n.DomSubtree.FirstChild; child != nil; child = child.NextSibling {
					if child.Type == html.DoctypeNode {
						return vm.ToValue("CSS1Compat")
					}
				}
			}
			return vm.ToValue("BackCompat")
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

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

	docProto.Set("createAttributeNS", func(call goja.FunctionCall) goja.Value {
		ns := call.Argument(0).String()
		qname := call.Argument(1).String()

		// Spec validations
		if strings.Contains(qname, ":") {
			parts := strings.Split(qname, ":")
			if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
				js.throwDOMException("NamespaceError", "Invalid qualified name")
			}
			prefix := parts[0]
			if ns == "" {
				js.throwDOMException("NamespaceError", "Prefix requires a namespace")
			}
			if prefix == "xml" && ns != "http://www.w3.org/XML/1998/namespace" {
				js.throwDOMException("NamespaceError", "xml prefix reserved for XML namespace")
			}
			if (prefix == "xmlns" || qname == "xmlns") && ns != "http://www.w3.org/2000/xmlns/" {
				js.throwDOMException("NamespaceError", "xmlns prefix reserved for XMLNS namespace")
			}
		} else {
			if qname == "xmlns" && ns != "http://www.w3.org/2000/xmlns/" {
				js.throwDOMException("NamespaceError", "xmlns local name reserved for XMLNS namespace")
			}
		}
		if ns == "http://www.w3.org/2000/xmlns/" && !strings.HasPrefix(qname, "xmlns") {
			js.throwDOMException("NamespaceError", "XMLNS namespace requires xmlns prefix or name")
		}

		obj := vm.NewObject()
		obj.SetPrototype(js.protos["Attr"])
		obj.Set("namespaceURI", ns)
		obj.Set("name", qname)
		obj.Set("localName", qname)
		obj.Set("value", "")
		return obj
	})

	docProto.Set("createRange", func(call goja.FunctionCall) goja.Value {
		obj := vm.NewObject()
		obj.SetPrototype(js.protos["Range"])
		return obj
	})

	rangeProto := createProto("Range", nil)
	rangeProto.Set("detach", func(call goja.FunctionCall) goja.Value {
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

		nodes_list, err := html.ParseFragment(strings.NewReader(str), context)
		if err != nil {
			js.throwDOMException("SyntaxError", "Failed to parse fragment")
			return goja.Undefined()
		}

		frag := nodes.NewNodeTree(&html.Node{Type: html.NodeType(11), Data: "#document-fragment"}, style.Map{}, make(map[*html.Node]style.Map), nil)
		frag.Wrappable = true
		for _, n := range nodes_list {
			frag.AppendChild(nodes.NewNodeTree(n, style.Map{}, make(map[*html.Node]style.Map), nil))
		}
		return js.wrapNode(frag)
	})

	rangeProto.Set("selectNodeContents", func(call goja.FunctionCall) goja.Value { return goja.Undefined() })
	rangeProto.Set("selectNode", func(call goja.FunctionCall) goja.Value { return goja.Undefined() })
	rangeProto.Set("setStart", func(call goja.FunctionCall) goja.Value { return goja.Undefined() })
	rangeProto.Set("setEnd", func(call goja.FunctionCall) goja.Value { return goja.Undefined() })

	js.initDOMImplementation(vm)
}

func (js *JS) initDOMImplementation(vm *goja.Runtime) {
	domImplementation := vm.NewObject()

	domImplementation.Set("createDocument", func(call goja.FunctionCall) goja.Value {
		doc := &nodes.Node{
			DomSubtree: &html.Node{Type: html.DocumentNode},
			Wrappable:  true,
		}
		ns := call.Argument(0).String()
		qname := call.Argument(1).String()

		if qname != "" && qname != "null" {
			elem := &nodes.Node{
				DomSubtree: &html.Node{Type: html.ElementNode, Data: qname, Namespace: ns},
				Wrappable:  true,
			}
			doc.AppendChild(elem)
		}

		wrapped := js.wrapNode(doc)
		wrapped.Set("implementation", domImplementation)
		return wrapped
	})

	domImplementation.Set("createHTMLDocument", func(call goja.FunctionCall) goja.Value {
		title := call.Argument(0).String()
		doc := &nodes.Node{
			DomSubtree: &html.Node{Type: html.DocumentNode},
			Wrappable:  true,
		}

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

		head := &nodes.Node{
			DomSubtree: &html.Node{Type: html.ElementNode, Data: "head"},
			Wrappable:  true,
		}
		htmlEl.AppendChild(head)

		if title != "" && title != "undefined" {
			titleEl := &nodes.Node{
				DomSubtree: &html.Node{Type: html.ElementNode, Data: "title"},
				Wrappable:  true,
			}
			text := &nodes.Node{
				DomSubtree: &html.Node{Type: html.TextNode, Data: title},
				Wrappable:  true,
			}
			titleEl.AppendChild(text)
			head.AppendChild(titleEl)
		}

		body := &nodes.Node{
			DomSubtree: &html.Node{Type: html.ElementNode, Data: "body"},
			Wrappable:  true,
		}
		htmlEl.AppendChild(body)

		wrapped := js.wrapNode(doc)
		wrapped.Set("implementation", domImplementation)
		return wrapped
	})

	domImplementation.Set("createDocumentType", func(call goja.FunctionCall) goja.Value {
		qname := call.Argument(0).String()
		dt := &nodes.Node{
			DomSubtree: &html.Node{Type: html.DoctypeNode, Data: qname},
			Wrappable:  true,
		}
		return js.wrapNode(dt)
	})

	js.protos["DOMImplementation"] = domImplementation
}
