package js

import (
	"strconv"
	"strings"
	"unicode/utf16"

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
	if doc == nil {
		for cur := n; cur != nil; cur = cur.ParentNode() {
			if cur.Type() == html.DocumentNode {
				doc = cur
				break
			}
		}
	}
	if doc != nil {
		if doc.IsXMLDocument {
			return false
		}
		if obj, ok := js.nodeCache[doc]; ok {
			if isXML := obj.Get("_isXMLDocument"); isXML != nil && isXML.ToBoolean() {
				return false
			}
			ct := obj.Get("__contentType")
			if ct != nil && !goja.IsUndefined(ct) && ct.String() != "text/html" {
				return false
			}
		}
	}
	return true
}

func (js *JS) isEqualNode(n, other *nodes.Node) bool {
	if n == other {
		return true
	}
	if n == nil || other == nil || n.Type() != other.Type() || n.Data() != other.Data() {
		return false
	}
	switch n.Type() {
	case html.ElementNode:
		if js.elementNamespace(n) != js.elementNamespace(other) {
			return false
		}
		if len(n.DomSubtree.Attr) != len(other.DomSubtree.Attr) {
			return false
		}
		for _, a := range n.DomSubtree.Attr {
			// Find corresponding attribute in other (prefix is not compared).
			match := false
			for _, oa := range other.DomSubtree.Attr {
				if oa.Namespace == a.Namespace && localNameForKey(oa.Key) == localNameForKey(a.Key) && oa.Val == a.Val {
					match = true
					break
				}
			}
			if !match {
				return false
			}
		}
	case html.DoctypeNode:
		if n.PublicID != other.PublicID || n.SystemID != other.SystemID {
			return false
		}
	case html.NodeType(7):
		if n.Attr("data") != other.Attr("data") {
			return false
		}
	}
	if len(n.Children) != len(other.Children) {
		return false
	}
	for i, c := range n.Children {
		if !js.isEqualNode(c, other.Children[i]) {
			return false
		}
	}
	return true
}

func (js *JS) normalize(n *nodes.Node) {
	for i := 0; i < len(n.Children); i++ {
		c := n.Children[i]
		if c.Type() == html.TextNode {
			if c.Data() == "" {
				n.RemoveChild(c)
				i--
				continue
			}
			if i+1 < len(n.Children) && n.Children[i+1].Type() == html.TextNode {
				c.SetData(c.Data() + n.Children[i+1].Data())
				n.RemoveChild(n.Children[i+1])
				i--
				continue
			}
		} else {
			js.normalize(c)
		}
	}
}

// htmlElementInterfaceForTag returns the IDL interface name for an HTML
// element, following the element interface table in the HTML standard.
// Unknown tags in the HTML namespace are HTMLUnknownElement; custom elements
// (tags containing a dash) are HTMLElement. Elements in foreign namespaces
// (SVG, MathML, ...) are left to the generic Element interface until those
// interfaces exist.
func htmlElementInterfaceForTag(tagName, namespace string) string {
	if namespace != "" && namespace != "http://www.w3.org/1999/xhtml" {
		return "Element"
	}
	if name, ok := htmlElementInterfaces[tagName]; ok {
		return name
	}
	if strings.Contains(tagName, "-") {
		return "HTMLElement"
	}
	return "HTMLUnknownElement"
}

var htmlElementInterfaces = map[string]string{
	"a":          "HTMLAnchorElement",
	"abbr":       "HTMLElement",
	"acronym":    "HTMLElement",
	"address":    "HTMLElement",
	"area":       "HTMLAreaElement",
	"article":    "HTMLElement",
	"aside":      "HTMLElement",
	"audio":      "HTMLAudioElement",
	"b":          "HTMLElement",
	"base":       "HTMLBaseElement",
	"basefont":   "HTMLBaseFontElement",
	"bdi":        "HTMLElement",
	"bdo":        "HTMLElement",
	"bgsound":    "HTMLElement",
	"big":        "HTMLElement",
	"blink":      "HTMLElement",
	"blockquote": "HTMLQuoteElement",
	"body":       "HTMLBodyElement",
	"br":         "HTMLBRElement",
	"button":     "HTMLButtonElement",
	"canvas":     "HTMLCanvasElement",
	"caption":    "HTMLTableCaptionElement",
	"center":     "HTMLElement",
	"cite":       "HTMLElement",
	"code":       "HTMLElement",
	"col":        "HTMLTableColElement",
	"colgroup":   "HTMLTableColElement",
	"data":       "HTMLDataElement",
	"datalist":   "HTMLDataListElement",
	"dd":         "HTMLElement",
	"del":        "HTMLModElement",
	"details":    "HTMLDetailsElement",
	"dfn":        "HTMLElement",
	"dialog":     "HTMLDialogElement",
	"dir":        "HTMLDirectoryElement",
	"div":        "HTMLDivElement",
	"dl":         "HTMLDListElement",
	"dt":         "HTMLElement",
	"em":         "HTMLElement",
	"embed":      "HTMLEmbedElement",
	"fieldset":   "HTMLFieldSetElement",
	"figcaption": "HTMLElement",
	"figure":     "HTMLElement",
	"font":       "HTMLFontElement",
	"footer":     "HTMLElement",
	"form":       "HTMLFormElement",
	"frame":      "HTMLFrameElement",
	"frameset":   "HTMLFrameSetElement",
	"h1":         "HTMLHeadingElement",
	"h2":         "HTMLHeadingElement",
	"h3":         "HTMLHeadingElement",
	"h4":         "HTMLHeadingElement",
	"h5":         "HTMLHeadingElement",
	"h6":         "HTMLHeadingElement",
	"head":       "HTMLHeadElement",
	"header":     "HTMLElement",
	"hgroup":     "HTMLElement",
	"hr":         "HTMLHRElement",
	"html":       "HTMLHtmlElement",
	"i":          "HTMLElement",
	"iframe":     "HTMLIFrameElement",
	"img":        "HTMLImageElement",
	"input":      "HTMLInputElement",
	"ins":        "HTMLModElement",
	"isindex":    "HTMLElement",
	"kbd":        "HTMLElement",
	"keygen":     "HTMLKeygenElement",
	"label":      "HTMLLabelElement",
	"legend":     "HTMLLegendElement",
	"li":         "HTMLLIElement",
	"link":       "HTMLLinkElement",
	"listing":    "HTMLPreElement",
	"main":       "HTMLElement",
	"map":        "HTMLMapElement",
	"mark":       "HTMLElement",
	"marquee":    "HTMLMarqueeElement",
	"menu":       "HTMLMenuElement",
	"menuitem":   "HTMLMenuItemElement",
	"meta":       "HTMLMetaElement",
	"meter":      "HTMLMeterElement",
	"nav":        "HTMLElement",
	"nobr":       "HTMLElement",
	"noembed":    "HTMLElement",
	"noframes":   "HTMLElement",
	"noscript":   "HTMLElement",
	"object":     "HTMLObjectElement",
	"ol":         "HTMLOListElement",
	"optgroup":   "HTMLOptGroupElement",
	"option":     "HTMLOptionElement",
	"output":     "HTMLOutputElement",
	"p":          "HTMLParagraphElement",
	"param":      "HTMLParamElement",
	"picture":    "HTMLPictureElement",
	"plaintext":  "HTMLPreElement",
	"pre":        "HTMLPreElement",
	"progress":   "HTMLProgressElement",
	"q":          "HTMLQuoteElement",
	"rb":         "HTMLElement",
	"rp":         "HTMLElement",
	"rt":         "HTMLElement",
	"rtc":        "HTMLElement",
	"ruby":       "HTMLElement",
	"s":          "HTMLElement",
	"samp":       "HTMLElement",
	"script":     "HTMLScriptElement",
	"search":     "HTMLElement",
	"section":    "HTMLElement",
	"select":     "HTMLSelectElement",
	"slot":       "HTMLSlotElement",
	"small":      "HTMLElement",
	"source":     "HTMLSourceElement",
	"spacer":     "HTMLElement",
	"span":       "HTMLSpanElement",
	"strike":     "HTMLElement",
	"strong":     "HTMLElement",
	"style":      "HTMLStyleElement",
	"sub":        "HTMLElement",
	"summary":    "HTMLElement",
	"sup":        "HTMLElement",
	"table":      "HTMLTableElement",
	"tbody":      "HTMLTableSectionElement",
	"td":         "HTMLTableCellElement",
	"template":   "HTMLTemplateElement",
	"textarea":   "HTMLTextAreaElement",
	"tfoot":      "HTMLTableSectionElement",
	"th":         "HTMLTableHeaderCellElement",
	"thead":      "HTMLTableSectionElement",
	"time":       "HTMLTimeElement",
	"title":      "HTMLTitleElement",
	"tr":         "HTMLTableRowElement",
	"track":      "HTMLTrackElement",
	"tt":         "HTMLElement",
	"u":          "HTMLElement",
	"ul":         "HTMLUListElement",
	"var":        "HTMLElement",
	"video":      "HTMLVideoElement",
	"wbr":        "HTMLElement",
	"xmp":        "HTMLPreElement",
}

func (js *JS) wrapNode(n *nodes.Node) goja.Value {
	if n == nil {
		return goja.Null()
	}
	if obj, ok := js.nodeCache[n]; ok {
		return obj
	}
	obj := js.Runtime.NewObject()
	js.nodeCache[n] = obj

	if id := n.Attr("id"); id != "" {
		if doc := n.OwnerDocument(); doc != nil && !doc.IsSecondary {
			global := js.Runtime.GlobalObject()
			if existing := global.Get(id); existing == nil || goja.IsUndefined(existing) {
				global.Set(id, obj)
			}
		}
	}

	isElementLike := n.Type() == html.ElementNode
	switch {
	case isElementLike:
		if n.Data() == "#document-fragment" {
			if n.IsShadowRoot() {
				if proto := js.protos["ShadowRoot"]; proto != nil {
					obj.SetPrototype(proto)
				} else {
					obj.SetPrototype(js.protos["DocumentFragment"])
				}
			} else {
				obj.SetPrototype(js.protos["DocumentFragment"])
			}
			obj.Set("__node", n)
			return obj
		}
		ns := js.elementNamespace(n)
		local := n.Data()
		if i := strings.LastIndex(local, ":"); i >= 0 {
			local = local[i+1:]
		}
		var pName string
		switch ns {
		case xhtmlNamespace:
			if asciiLower(local) != local {
				pName = "HTMLUnknownElement"
			} else {
				pName = htmlElementInterfaceForTag(local, xhtmlNamespace)
			}
		case svgNamespace:
			pName = "SVGElement"
		case mathmlNamespace:
			pName = "MathMLElement"
		case "":
			pName = "Element"
		default:
			pName = "Element"
		}
		proto, ok := js.protos[pName]
		if !ok {
			if pName != "Element" {
				pName = "HTMLElement"
			}
			proto = js.protos[pName]
		}
		if proto != nil {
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
				arg := call.Argument(0)
				var val string
				if goja.IsNull(arg) {
					val = ""
				} else if goja.IsUndefined(arg) {
					val = "undefined"
				} else {
					val = arg.ToString().String()
				}
				nodes_list, err := html.ParseFragment(strings.NewReader(val), cleanParseContext(parent.DomSubtree))
				if err != nil {
					return goja.Undefined()
				}
				prev := n.PrevSibling()
				next := n.NextSibling()
				var addedNodes []*nodes.Node
				js.suppressMutationObservers()
				js.withScriptExecutionSuppressed(func() {
					for _, h := range nodes_list {
						newNode := nodes.NewNodeTree(h, style.Map{}, make(map[*html.Node]style.Map), nil)
						js.disableScripts(newNode)
						parent.InsertBefore(newNode, n)
						addedNodes = append(addedNodes, newNode)
					}
					n.Remove()
				})
				js.unsuppressMutationObservers()
				js.queueChildListRecord(parent, addedNodes, []*nodes.Node{n}, prev, next)
				return goja.Undefined()
			}),
			goja.FLAG_TRUE, goja.FLAG_TRUE)
	case n.Type() == html.DocumentNode || n.Type() == html.NodeType(11):
		if n.Data() == "#document-fragment" || n.Type() == html.NodeType(11) {
			if n.IsShadowRoot() {
				obj.SetPrototype(js.protos["ShadowRoot"])
			} else {
				obj.SetPrototype(js.protos["DocumentFragment"])
			}
		} else {
			if n.IsXMLDocument {
				obj.SetPrototype(js.protos["XMLDocument"])
			} else {
				obj.SetPrototype(js.protos["Document"])
			}
			js.defineDocumentLocation(obj, n)
		}
	case n.Type() == html.NodeType(12):
		obj.SetPrototype(js.protos["CDATASection"])
	case n.Type() == html.TextNode:
		obj.SetPrototype(js.protos["Text"])
	case n.Type() == html.CommentNode:
		obj.SetPrototype(js.protos["Comment"])
	case n.Type() == html.DoctypeNode:
		obj.SetPrototype(js.protos["DocumentType"])
	case n.Type() == html.NodeType(7):
		obj.SetPrototype(js.protos["ProcessingInstruction"])
	default:
		obj.SetPrototype(js.protos["Node"])
	}

	obj.Set("__node", n)
	if strings.EqualFold(n.Data(), "form") && js.elementNamespace(n) == xhtmlNamespace {
		proxy := js.wrapFormNamedAccess(obj, n)
		if proxy != nil {
			js.nodeCache[n] = proxy
			return proxy
		}
	}
	return obj
}

func (js *JS) wrapStaticNodeList(ns []*nodes.Node) *goja.Object {
	vm := js.Runtime
	if ns == nil {
		// Exporting a nil typed slice can lose its type in goja; the NodeList
		// length accessor relies on the concrete []*nodes.Node type.
		ns = []*nodes.Node{}
	}
	obj := vm.NewObject()
	obj.SetPrototype(js.protos["NodeList"])
	obj.DefineDataProperty("__list", vm.ToValue(ns), goja.FLAG_TRUE, goja.FLAG_TRUE, goja.FLAG_FALSE)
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

func (js *JS) isChildInViableNodes(c, node *nodes.Node) bool {
	if c == node {
		return true
	}
	if node.Type() == html.NodeType(11) { // DocumentFragment
		for _, child := range node.Children {
			if c == child {
				return true
			}
		}
	}
	return false
}

func (js *JS) checkPreInsertionValidity(parent, node, child *nodes.Node, isReplace bool, isReplaceAll bool) {
	if parent == nil || node == nil {
		return
	}

	// 1. If parent is not a Document, DocumentFragment, or Element node, throw a HierarchyRequestError.
	if parent.Type() != html.DocumentNode && parent.Type() != html.NodeType(11) && parent.Type() != html.ElementNode {
		js.throwDOMException("HierarchyRequestError", "Node cannot be inserted into this parent type")
	}

	// 2. If node is a host-inclusive ancestor of parent, throw a HierarchyRequestError.
	if node.Contains(parent) {
		js.throwDOMException("HierarchyRequestError", "The new child is an ancestor of the parent")
	}

	// 4. If node is not a DocumentFragment, DocumentType, Element, Text, Comment, PI, or CDATA node
	if node.Type() != html.NodeType(11) && node.Type() != html.DoctypeNode && node.Type() != html.ElementNode && node.Type() != html.TextNode && node.Type() != html.CommentNode && node.Type() != html.NodeType(7) && node.Type() != html.NodeType(12) {
		js.throwDOMException("HierarchyRequestError", "This node type cannot be inserted")
	}

	// 5. If node is a Text node and parent is a document
	if node.Type() == html.TextNode && parent.Type() == html.DocumentNode {
		js.throwDOMException("HierarchyRequestError", "Cannot insert Text node into Document")
	}

	// 6. If node is a doctype and parent is not a document
	if node.Type() == html.DoctypeNode && parent.Type() != html.DocumentNode {
		js.throwDOMException("HierarchyRequestError", "Cannot insert DocumentType node into non-Document")
	}

	// 7. If parent is a document
	if parent.Type() == html.DocumentNode {
		if node.Type() == html.NodeType(11) { // DocumentFragment
			elementCount := 0
			for _, c := range node.Children {
				if c.Type() == html.ElementNode {
					elementCount++
				} else if c.Type() == html.TextNode {
					js.throwDOMException("HierarchyRequestError", "DocumentFragment with Text child cannot be inserted into Document")
				}
			}
			if elementCount > 1 {
				js.throwDOMException("HierarchyRequestError", "DocumentFragment with multiple elements cannot be inserted into Document")
			}
			if elementCount == 1 {
				hasElement := false
				for _, c := range parent.Children {
					if c.Type() == html.ElementNode && (!isReplace || c != child) && !js.isChildInViableNodes(c, node) {
						hasElement = true
					}
				}
				if hasElement {
					js.throwDOMException("HierarchyRequestError", "Document already has an element")
				}
				// Also check if child is a doctype OR if there's a doctype after child
				if child != nil && child.Type() == html.DoctypeNode {
					js.throwDOMException("HierarchyRequestError", "Cannot insert element before doctype")
				}
				if child != nil {
					afterChild := false
					for _, c := range parent.Children {
						if afterChild && c.Type() == html.DoctypeNode {
							js.throwDOMException("HierarchyRequestError", "Cannot insert element before doctype")
						}
						if c == child {
							afterChild = true
						}
					}
				}
			}
		} else if node.Type() == html.ElementNode {
			hasElement := false
			for _, c := range parent.Children {
				if c.Type() == html.ElementNode && (!isReplace || c != child) && !js.isChildInViableNodes(c, node) {
					hasElement = true
				}
			}
			if hasElement {
				js.throwDOMException("HierarchyRequestError", "Document already has an element")
			}
			if child != nil && child.Type() == html.DoctypeNode {
				js.throwDOMException("HierarchyRequestError", "Cannot insert element before doctype")
			}
			if child != nil {
				afterChild := false
				for _, c := range parent.Children {
					if afterChild && c.Type() == html.DoctypeNode {
						js.throwDOMException("HierarchyRequestError", "Cannot insert element before doctype")
					}
					if c == child {
						afterChild = true
					}
				}
			}
		} else if node.Type() == html.DoctypeNode {
			for _, c := range parent.Children {
				if c.Type() == html.DoctypeNode && (!isReplace || c != child) && !js.isChildInViableNodes(c, node) {
					js.throwDOMException("HierarchyRequestError", "Document already has a doctype")
				}
			}
			if child != nil {
				// if parent has an element child that is before child
				elementBefore := false
				for _, c := range parent.Children {
					if c == child {
						break
					}
					if c.Type() == html.ElementNode && !js.isChildInViableNodes(c, node) {
						elementBefore = true
						break
					}
				}
				if elementBefore {
					js.throwDOMException("HierarchyRequestError", "Cannot insert doctype after element")
				}
			} else {
				// if parent has an element child
				for _, c := range parent.Children {
					if c.Type() == html.ElementNode && !js.isChildInViableNodes(c, node) {
						js.throwDOMException("HierarchyRequestError", "Cannot insert doctype after element")
					}
				}
			}
		}
	}
}

func (js *JS) isNode(v goja.Value) bool {
	if v == nil || goja.IsNull(v) || goja.IsUndefined(v) {
		return false
	}
	obj := v.ToObject(js.Runtime)
	proto := js.protos["Node"]
	curr := obj
	for curr != nil && !goja.IsNull(curr) {
		if curr.SameAs(proto) {
			return true
		}
		p := curr.Prototype()
		if p == nil || goja.IsNull(p) {
			break
		}
		curr = p.ToObject(js.Runtime)
	}
	return false
}

func (js *JS) convertNodesToNode(args []goja.Value, doc *nodes.Node) *nodes.Node {
	if len(args) == 0 {
		return nil
	}
	if len(args) == 1 {
		other := js.unwrapNode(args[0])
		if other == nil {
			if js.isNode(args[0]) {
				js.throwDOMException("HierarchyRequestError", "Cannot insert this node type")
			}
			return &nodes.Node{
				DomSubtree: &html.Node{
					Type: html.TextNode,
					Data: args[0].String(),
				},
				Text:      args[0].String(),
				Wrappable: true,
				Owner:     doc,
			}
		}
		return other
	}
	frag := &nodes.Node{
		DomSubtree: &html.Node{
			Type: html.NodeType(11), // DocumentFragment
		},
		Wrappable: true,
		Owner:     doc,
	}
	for _, arg := range args {
		other := js.unwrapNode(arg)
		if other == nil {
			if js.isNode(arg) {
				js.throwDOMException("HierarchyRequestError", "Cannot insert this node type")
			}
			other = &nodes.Node{
				DomSubtree: &html.Node{
					Type: html.TextNode,
					Data: arg.String(),
				},
				Text:      arg.String(),
				Wrappable: true,
				Owner:     doc,
			}
		}
		frag.AppendChild(other)
	}
	return frag
}

func (js *JS) addChildNodeMethods(proto *goja.Object) {
	// After, before, replaceWith, remove
	proto.Set("after", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil || n.ParentNode() == nil {
			return goja.Undefined()
		}
		parent := n.ParentNode()
		viableNextSibling := (*nodes.Node)(nil)
		argNodes := js.unwrapArgNodes(call.Arguments)

		for s := n.NextSibling(); s != nil; s = s.NextSibling() {
			if !argNodes[s] {
				viableNextSibling = s
				break
			}
		}
		node := js.convertNodesToNode(call.Arguments, n.OwnerDocument())
		if node != nil {
			js.checkPreInsertionValidity(parent, node, viableNextSibling, false, false)
			if viableNextSibling == nil {
				parent.AppendChild(node)
			} else {
				parent.InsertBefore(node, viableNextSibling)
			}
		}
		return goja.Undefined()
	})

	proto.Set("before", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil || n.ParentNode() == nil {
			return goja.Undefined()
		}
		parent := n.ParentNode()
		viablePreviousSibling := (*nodes.Node)(nil)
		argNodes := js.unwrapArgNodes(call.Arguments)

		for s := n.PrevSibling(); s != nil; s = s.PrevSibling() {
			if !argNodes[s] {
				viablePreviousSibling = s
				break
			}
		}
		node := js.convertNodesToNode(call.Arguments, n.OwnerDocument())
		if node != nil {
			var refNode *nodes.Node
			if viablePreviousSibling == nil {
				refNode = parent.FirstChild()
			} else {
				refNode = viablePreviousSibling.NextSibling()
			}
			js.checkPreInsertionValidity(parent, node, refNode, false, false)
			if refNode == nil {
				parent.AppendChild(node)
			} else {
				parent.InsertBefore(node, refNode)
			}
		}
		return goja.Undefined()
	})

	proto.Set("replaceWith", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil || n.ParentNode() == nil {
			return goja.Undefined()
		}
		parent := n.ParentNode()
		viableNextSibling := (*nodes.Node)(nil)
		argNodes := js.unwrapArgNodes(call.Arguments)

		for s := n.NextSibling(); s != nil; s = s.NextSibling() {
			if !argNodes[s] {
				viableNextSibling = s
				break
			}
		}
		node := js.convertNodesToNode(call.Arguments, n.OwnerDocument())
		if n.ParentNode() == parent {
			if node != nil {
				js.checkPreInsertionValidity(parent, node, viableNextSibling, true, false)
				parent.ReplaceChild(node, n)
			} else {
				parent.RemoveChild(n)
			}
		} else if node != nil {
			// `this` was one of the arguments; insert the converted nodes
			// before the viable next sibling instead.
			js.checkPreInsertionValidity(parent, node, viableNextSibling, false, false)
			parent.InsertBefore(node, viableNextSibling)
		}
		js.markDirty()
		return goja.Undefined()
	})

	proto.Set("remove", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n != nil && n.ParentNode() != nil {
			n.ParentNode().RemoveChild(n)
			js.markDirty()
		} else if n != nil {
			n.Remove()
			js.markDirty()
		}
		return goja.Undefined()
	})
}

func (js *JS) addNonDocumentTypeChildNodeMethods(proto *goja.Object) {
	vm := js.Runtime
	proto.DefineAccessorProperty("nextElementSibling",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n == nil {
				return goja.Null()
			}
			for s := n.NextSibling(); s != nil; s = s.NextSibling() {
				if s.Type() == html.ElementNode {
					return js.wrapNode(s)
				}
			}
			return goja.Null()
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	proto.DefineAccessorProperty("previousElementSibling",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n == nil {
				return goja.Null()
			}
			for s := n.PrevSibling(); s != nil; s = s.PrevSibling() {
				if s.Type() == html.ElementNode {
					return js.wrapNode(s)
				}
			}
			return goja.Null()
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)
}

// addParentNodeMethods adds append() and prepend() to the given prototype
func (js *JS) addParentNodeMethods(proto *goja.Object) {
	vm := js.Runtime
	proto.Set("append", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil {
			return goja.Undefined()
		}
		node := js.convertNodesToNode(call.Arguments, n.OwnerDocument())
		if node != nil {
			js.checkPreInsertionValidity(n, node, nil, false, false)
			js.beginScriptBatch()
			defer js.endScriptBatch()
			n.AppendChild(node)
		}
		return goja.Undefined()
	})

	proto.Set("prepend", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil {
			return goja.Undefined()
		}
		first := n.FirstChild()
		node := js.convertNodesToNode(call.Arguments, n.OwnerDocument())
		if node != nil {
			js.checkPreInsertionValidity(n, node, first, false, false)
			js.beginScriptBatch()
			defer js.endScriptBatch()
			if first == nil {
				n.AppendChild(node)
			} else {
				n.InsertBefore(node, first)
			}
		}
		return goja.Undefined()
	})

	proto.Set("replaceChildren", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil {
			return goja.Undefined()
		}

		newNode := js.convertNodesToNode(call.Arguments, n.OwnerDocument())

		removedNodes := make([]*nodes.Node, len(n.Children))
		copy(removedNodes, n.Children)

		var addedNodes []*nodes.Node
		if newNode != nil {
			if newNode.Type() == html.NodeType(11) { // DocumentFragment
				addedNodes = make([]*nodes.Node, len(newNode.Children))
				copy(addedNodes, newNode.Children)
			} else {
				addedNodes = []*nodes.Node{newNode}
			}
		}

		if newNode != nil {
			js.checkPreInsertionValidity(n, newNode, nil, false, true)
		}
		js.beginScriptBatch()
		defer js.endScriptBatch()

		js.suppressMutationObservers()

		for len(n.Children) > 0 {
			n.RemoveChild(n.Children[0])
		}

		if newNode != nil {
			n.AppendChild(newNode)
		}

		js.unsuppressMutationObservers()

		js.queueReplacementMutation(n, addedNodes, removedNodes)

		return goja.Undefined()
	})

	proto.DefineAccessorProperty("children",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n == nil {
				return goja.Undefined()
			}
			return js.wrapLiveHTMLCollection(n, func(c *nodes.Node) bool {
				return c.Type() == html.ElementNode
			}, false)
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	proto.DefineAccessorProperty("firstElementChild",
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

	proto.DefineAccessorProperty("lastElementChild",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n == nil {
				return goja.Null()
			}
			for i := len(n.Children) - 1; i >= 0; i-- {
				c := n.Children[i]
				if c.Type() == html.ElementNode {
					return js.wrapNode(c)
				}
			}
			return goja.Null()
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	proto.DefineAccessorProperty("childElementCount",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n == nil {
				return vm.ToValue(0)
			}
			count := 0
			for _, c := range n.Children {
				if c.Type() == html.ElementNode {
					count++
				}
			}
			return vm.ToValue(count)
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)
}

func (js *JS) relocateMoveBefore() {
	node := js.protos["Node"]
	if node == nil {
		return
	}
	fn := node.Get("moveBefore")
	if fn == nil || goja.IsUndefined(fn) {
		return
	}
	_ = node.Delete("moveBefore")
	wrapVal, err := js.Runtime.RunString(`(function(f) { return function moveBefore(node, child) {
		if (arguments.length < 2) throw new TypeError("Node.moveBefore requires 2 arguments");
		return f.call(this, node, child);
	}; })`)
	if err != nil {
		return
	}
	wrapFn, ok := goja.AssertFunction(wrapVal)
	if !ok {
		return
	}
	wrapped, err := wrapFn(goja.Undefined(), fn)
	if err != nil {
		return
	}
	for _, name := range []string{"Element", "Document", "DocumentFragment"} {
		if p := js.protos[name]; p != nil {
			p.Set("moveBefore", wrapped)
		}
	}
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
		"DOCUMENT_POSITION_DISCONNECTED":            0x01,
		"DOCUMENT_POSITION_PRECEDING":               0x02,
		"DOCUMENT_POSITION_FOLLOWING":               0x04,
		"DOCUMENT_POSITION_CONTAINS":                0x08,
		"DOCUMENT_POSITION_CONTAINED_BY":            0x10,
		"DOCUMENT_POSITION_IMPLEMENTATION_SPECIFIC": 0x20,
	}
	for k, v := range consts {
		nodeCtor.Set(k, v)
		nodeProto.Set(k, v)
	}

	nodeProto.DefineAccessorProperty("isConnected",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			return vm.ToValue(n != nil && js.isConnectedNode(n))
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	nodeProto.DefineAccessorProperty("textContent",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n != nil {
				switch js.domNodeType(n) {
				case 9, 10: // Document, DocumentType
					return goja.Null()
				case 7: // ProcessingInstruction
					return vm.ToValue(n.Attr("data"))
				}
				return vm.ToValue(n.TextContent())
			}
			return goja.Null()
		}),
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n == nil {
				return goja.Undefined()
			}
			arg := call.Argument(0)
			var u16 []uint16
			if !goja.IsNull(arg) && !goja.IsUndefined(arg) {
				u16 = js.valueToUtf16(arg)
			}
			val := ""
			if u16 != nil {
				val = string(utf16.Decode(u16))
			}
			switch js.domNodeType(n) {
			case 9, 10: // Document, DocumentType: setter is a no-op
				return goja.Undefined()
			case 7:
				n.SetAttr("data", val)
			case 3, 8, 4: // CharacterData types (CDATA is node type 12 mapped to 4)
				js.replaceCharacterData(n, 0, len(js.goStrToUtf16(n.Data())), u16)
			default:
				old := append([]*nodes.Node(nil), n.Children...)
				n.SetTextContent(val)
				added := append([]*nodes.Node(nil), n.Children...)
				js.queueChildListRecord(n, added, old, nil, nil)
			}
			if n.Type() == html.ElementNode && strings.ToLower(n.Data()) == "style" {
				js.maybeRefreshStylesForMutation(n)
			} else if p := n.ParentNode(); p != nil && p.Type() == html.ElementNode && strings.ToLower(p.Data()) == "style" {
				js.maybeRefreshStylesForMutation(p)
			}
			js.markDirty()
			return goja.Undefined()
		}),
		goja.FLAG_TRUE, goja.FLAG_TRUE)

	nodeProto.DefineAccessorProperty("parentNode",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n == nil {
				return goja.Null()
			}
			return js.wrapNode(n.ParentNode())
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	nodeProto.DefineAccessorProperty("ownerDocument",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n == nil {
				return goja.Null()
			}
			if n.Type() == html.DocumentNode {
				return goja.Null()
			}
			doc := n.OwnerDocument()
			if doc == nil {
				return goja.Null()
			}
			return js.wrapNode(doc)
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
			if obj, ok := call.This.(*goja.Object); ok {
				if cached := obj.Get("__childNodes"); cached != nil && !goja.IsUndefined(cached) {
					return cached
				}
				list := js.wrapLiveNodeList(n)
				obj.Set("__childNodes", list)
				return list
			}
			return js.wrapLiveNodeList(n)
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	// insertNodeOrFragment inserts node (possibly a DocumentFragment) into
	// parent, coalescing the fragment's node list mutations into the records
	// required by the DOM insert algorithm.
	insertNodeOrFragment := func(parent, node, ref *nodes.Node) {
		if node != nil && node.Type() == html.NodeType(11) && len(node.Children) > 0 {
			added := append([]*nodes.Node(nil), node.Children...)
			var prev *nodes.Node
			if ref != nil {
				prev = ref.PrevSibling()
			} else if len(parent.Children) > 0 {
				prev = parent.Children[len(parent.Children)-1]
			}
			js.suppressMutationObservers()
			parent.InsertBefore(node, ref)
			js.unsuppressMutationObservers()
			js.queueChildListRecord(node, nil, added, nil, nil)
			js.queueChildListRecord(parent, added, nil, prev, ref)
			return
		}
		parent.InsertBefore(node, ref)
	}

	nodeProto.Set("appendChild", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil {
			panic(vm.NewTypeError("Value of 'this' is not a Node"))
		}
		arg := call.Argument(0)
		other := js.unwrapNode(arg)
		if other == nil {
			if js.isNode(arg) {
				js.throwDOMException("HierarchyRequestError", "Cannot append this node type")
			}
			panic(vm.NewTypeError("Argument 1 of Node.appendChild is not a Node"))
		}

		js.checkPreInsertionValidity(n, other, nil, false, false)

		js.beginScriptBatch()
		defer js.endScriptBatch()
		js.applyDeclarativeShadowRoots(other)
		js.noteStyleInsertionBeforeInsert(other)
		oldDoc := other.OwnerDocument()
		insertNodeOrFragment(n, other, nil)
		if other.Type() == html.ElementNode && strings.EqualFold(other.Data(), "link") {
			js.refreshDocumentStyles()
		}
		js.handleSubtreeAdoption(other, oldDoc)
		js.applyDeclarativeShadowRoots(other)
		if js.isConnectedNode(other) {
			js.notifyCustomLifecycle(other, true)
		}
		js.markDirty()
		return arg
	})

	nodeProto.Set("removeChild", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil {
			panic(vm.NewTypeError("Value of 'this' is not a Node"))
		}
		arg := call.Argument(0)
		other := js.unwrapNode(arg)
		if other == nil {
			panic(vm.NewTypeError("Argument 1 of Node.removeChild is not a Node"))
		}
		if other.ParentNode() != n {
			js.throwDOMException("NotFoundError", "Node not found in parent")
		}
		js.notifyCustomLifecycle(other, false)
		n.RemoveChild(other)
		js.markDirty()
		return arg
	})

	nodeProto.Set("moveBefore", func(call goja.FunctionCall) goja.Value {
		parent := js.unwrapNode(call.This)
		if parent == nil {
			panic(vm.NewTypeError("Value of 'this' is not a Node"))
		}
		if len(call.Arguments) < 2 {
			panic(vm.NewTypeError("Node.moveBefore requires 2 arguments"))
		}
		newArg := call.Argument(0)
		newNode := js.unwrapNode(newArg)
		if newNode == nil {
			panic(vm.NewTypeError("Argument 1 of Node.moveBefore is not a Node"))
		}
		refArg := call.Argument(1)
		var refNode *nodes.Node
		if !goja.IsNull(refArg) && !goja.IsUndefined(refArg) {
			refNode = js.unwrapNode(refArg)
			if refNode == nil {
				panic(vm.NewTypeError("Argument 2 of Node.moveBefore is not a Node"))
			}
		}
		// Pre-move validity.
		if parent.Type() != html.DocumentNode && parent.Type() != html.NodeType(11) && parent.Type() != html.ElementNode {
			js.throwDOMException("HierarchyRequestError", "Node cannot be moved into this parent type")
		}
		t := newNode.Type()
		if t != html.ElementNode && t != html.TextNode && t != html.CommentNode && t != html.NodeType(7) && t != html.NodeType(4) {
			js.throwDOMException("HierarchyRequestError", "Only Element and CharacterData nodes can be moved")
		}
		if newNode.Contains(parent) {
			js.throwDOMException("HierarchyRequestError", "The new child is an ancestor of the parent")
		}
		if shadowIncludingRoot(parent) != shadowIncludingRoot(newNode) {
			js.throwDOMException("HierarchyRequestError", "The nodes are in different trees")
		}
		if refNode != nil && refNode.ParentNode() != parent {
			js.throwDOMException("NotFoundError", "Reference node not found in parent")
		}
		if newNode == refNode {
			return goja.Undefined()
		}
		if newNode.ParentNode() == parent && newNode.NextSibling() == refNode {
			return goja.Undefined()
		}
		if parent.Type() == html.DocumentNode {
			js.checkPreInsertionValidity(parent, newNode, refNode, false, false)
		}
		oldParent := newNode.ParentNode()
		oldIndex := -1
		if oldParent != nil {
			for i, c := range oldParent.Children {
				if c == newNode {
					oldIndex = i
					break
				}
			}
		}
		wasConnected := js.isConnectedNode(newNode)
		oldDoc := newNode.OwnerDocument()
		js.applyDeclarativeShadowRoots(newNode)
		selReplacement, selFlags := js.captureMoveSelection(newNode, oldParent, oldIndex)
		js.beginAtomicMove()
		parent.InsertBefore(newNode, refNode)
		js.endAtomicMove()
		js.applyMoveSelection(selFlags, selReplacement, newNode)
		js.normalizeSelectionRanges()
		if js.focusedNode != nil && nodeContains(newNode, js.focusedNode) {
			js.refreshFocusMarkers()
			focused := js.focusedNode
			js.QueueJob(func() {
				if js.focusedNode == focused && !js.focusElementRenderable(focused) {
					js.clearFocusedNode(nil)
				}
			})
		}
		if wasConnected && js.isConnectedNode(parent) && oldDoc == parent.OwnerDocument() {
			js.notifyCustomMove(newNode)
		}
		if wasConnected && oldDoc == parent.OwnerDocument() {
			// Preserve render-blocking state: do not re-run insertion steps for
			// scripts/styles that were already connected.
			js.refreshDocumentStyles()
		} else {
			js.noteStyleInsertionBeforeInsert(newNode)
			js.maybeExecuteInsertedNode(newNode)
			js.applyDeclarativeShadowRoots(newNode)
		}
		js.markDirty()
		return goja.Undefined()
	})

	nodeProto.Set("insertBefore", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil {
			panic(vm.NewTypeError("Value of 'this' is not a Node"))
		}
		if len(call.Arguments) < 2 {
			panic(vm.NewTypeError("Node.insertBefore requires 2 arguments"))
		}
		newArg := call.Argument(0)
		newNode := js.unwrapNode(newArg)
		if newNode == nil {
			if js.isNode(newArg) {
				js.throwDOMException("HierarchyRequestError", "Cannot insert this node type")
			}
			panic(vm.NewTypeError("Argument 1 of Node.insertBefore is not a Node"))
		}
		refArg := call.Argument(1)
		refNode := js.unwrapNode(refArg)
		if !goja.IsNull(refArg) && !goja.IsUndefined(refArg) && refNode == nil {
			panic(vm.NewTypeError("Argument 2 of Node.insertBefore is not a Node"))
		}
		if refNode != nil && refNode == newNode {
			return newArg
		}
		// The DOM pre-insertion algorithm validates the parent and the new
		// node before checking the reference child.
		if n.Type() != html.DocumentNode && n.Type() != html.NodeType(11) && n.Type() != html.ElementNode {
			js.throwDOMException("HierarchyRequestError", "Node cannot be inserted into this parent type")
		}
		if newNode.Contains(n) {
			js.throwDOMException("HierarchyRequestError", "The new child is an ancestor of the parent")
		}
		if refNode != nil && refNode.ParentNode() != n {
			js.throwDOMException("NotFoundError", "Reference node not found in parent")
		}

		js.checkPreInsertionValidity(n, newNode, refNode, false, false)

		js.beginScriptBatch()
		defer js.endScriptBatch()
		js.applyDeclarativeShadowRoots(newNode)
		js.noteStyleInsertionBeforeInsert(newNode)
		oldDoc := newNode.OwnerDocument()
		insertNodeOrFragment(n, newNode, refNode)
		if newNode.Type() == html.ElementNode && strings.EqualFold(newNode.Data(), "link") {
			js.refreshDocumentStyles()
		}
		js.handleSubtreeAdoption(newNode, oldDoc)
		js.applyDeclarativeShadowRoots(newNode)
		if js.isConnectedNode(newNode) {
			js.notifyCustomLifecycle(newNode, true)
		}
		js.markDirty()
		return newArg
	})

	nodeProto.Set("replaceChild", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil {
			panic(vm.NewTypeError("Value of 'this' is not a Node"))
		}
		if len(call.Arguments) < 2 {
			panic(vm.NewTypeError("Node.replaceChild requires 2 arguments"))
		}
		newArg := call.Argument(0)
		newChild := js.unwrapNode(newArg)
		if newChild == nil {
			if js.isNode(newArg) {
				js.throwDOMException("HierarchyRequestError", "Cannot replace with this node type")
			}
			panic(vm.NewTypeError("Argument 1 of Node.replaceChild is not a Node"))
		}
		oldArg := call.Argument(1)
		oldChild := js.unwrapNode(oldArg)
		if oldChild == nil {
			panic(vm.NewTypeError("Argument 2 of Node.replaceChild is not a Node"))
		}
		if n.Type() != html.DocumentNode && n.Type() != html.NodeType(11) && n.Type() != html.ElementNode {
			js.throwDOMException("HierarchyRequestError", "Node cannot be replaced in this parent type")
		}
		if newChild.Contains(n) {
			js.throwDOMException("HierarchyRequestError", "The new child is an ancestor of the parent")
		}
		if oldChild.ParentNode() != n {
			js.throwDOMException("NotFoundError", "Old child not found in parent")
		}

		js.checkPreInsertionValidity(n, newChild, oldChild, true, false)

		js.beginScriptBatch()
		defer js.endScriptBatch()

		if newChild == oldChild {
			// Replacing a node with itself performs a removal followed by an
			// insertion, like the DOM replace algorithm.
			oldIndex := 0
			for i, c := range n.Children {
				if c == oldChild {
					oldIndex = i
					break
				}
			}
			n.RemoveChild(oldChild)
			if oldIndex > len(n.Children) {
				oldIndex = len(n.Children)
			}
			if oldIndex < len(n.Children) {
				n.InsertBefore(newChild, n.Children[oldIndex])
			} else {
				n.AppendChild(newChild)
			}
			js.markDirty()
			return oldArg
		}

		// The DOM replace algorithm removes the new node from its old parent
		// (recording that mutation), then suppresses records while swapping the
		// old child for the new node and queues a single merged record.
		if newChild.ParentNode() != nil {
			newChild.ParentNode().RemoveChild(newChild)
		}
		prev := oldChild.PrevSibling()
		next := oldChild.NextSibling()
		js.suppressMutationObservers()
		n.RemoveChild(oldChild)
		var added []*nodes.Node
		if newChild.Type() == html.NodeType(11) {
			added = append([]*nodes.Node(nil), newChild.Children...)
		} else {
			added = []*nodes.Node{newChild}
		}
		if next != nil && next.ParentNode() == n {
			n.InsertBefore(newChild, next)
		} else {
			n.AppendChild(newChild)
		}
		js.unsuppressMutationObservers()
		js.queueChildListRecord(n, added, []*nodes.Node{oldChild}, prev, next)
		js.markDirty()
		return oldArg
	})

	nodeProto.DefineAccessorProperty("nextSibling",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n == nil {
				return goja.Null()
			}
			return js.wrapNode(n.NextSibling())
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	nodeProto.DefineAccessorProperty("parentElement",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n != nil {
				p := n.ParentNode()
				if p != nil && p.Type() == html.ElementNode {
					return js.wrapNode(p)
				}
			}
			return goja.Null()
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	nodeProto.Set("isSameNode", func(call goja.FunctionCall) goja.Value {
		other := js.unwrapNode(call.Argument(0))
		n := js.unwrapNode(call.This)
		if n == nil || other == nil {
			// Attr (and other wrapper-only) nodes compare by object identity.
			thisObj, ok1 := call.This.(*goja.Object)
			otherObj, ok2 := call.Argument(0).(*goja.Object)
			if ok1 && ok2 {
				return vm.ToValue(thisObj.SameAs(otherObj))
			}
			return vm.ToValue(false)
		}
		return vm.ToValue(n == other)
	})

	nodeProto.DefineAccessorProperty("previousSibling",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n == nil {
				return goja.Null()
			}
			return js.wrapNode(n.PrevSibling())
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	nodeProto.DefineAccessorProperty("firstChild",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n == nil {
				return goja.Null()
			}
			return js.wrapNode(n.FirstChild())
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	nodeProto.DefineAccessorProperty("lastChild",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n == nil {
				return goja.Null()
			}
			return js.wrapNode(n.LastChild())
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	nodeProto.DefineAccessorProperty("nodeType",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n != nil {
				return vm.ToValue(js.domNodeType(n))
			}
			return goja.Null()
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	nodeProto.DefineAccessorProperty("baseURI",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n == nil {
				if obj, ok := call.This.(*goja.Object); ok {
					if docVal := obj.Get("__ownerDocument"); docVal != nil && !goja.IsUndefined(docVal) && !goja.IsNull(docVal) {
						if dn, ok := docVal.Export().(*nodes.Node); ok {
							n = dn
						} else {
							n = js.unwrapNode(docVal)
						}
					}
				}
			}
			if n == nil {
				return vm.ToValue("about:blank")
			}
			if u := js.documentBaseURL(js.documentNodeForURL(n)); u != nil {
				return vm.ToValue(u.String())
			}
			return vm.ToValue("about:blank")
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	nodeProto.DefineAccessorProperty("nodeName",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n != nil {
				return vm.ToValue(js.domNodeName(n))
			}
			return goja.Null()
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	nodeProto.DefineAccessorProperty("namespaceURI",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n == nil || n.DomSubtree == nil {
				return goja.Null()
			}
			if n.Type() == html.ElementNode {
				if ns := js.elementNamespace(n); ns != "" {
					return vm.ToValue(ns)
				}
				return goja.Null()
			}
			ns := strings.TrimSpace(n.DomSubtree.Namespace)
			if ns == "" {
				return goja.Null()
			}
			return vm.ToValue(ns)
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	nodeProto.DefineAccessorProperty("prefix",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n == nil || n.DomSubtree == nil {
				return goja.Null()
			}
			data := n.DomSubtree.Data
			if idx := strings.Index(data, ":"); idx > 0 {
				return vm.ToValue(data[:idx])
			}
			return goja.Null()
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	nodeProto.Set("hasChildNodes", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n != nil {
			return vm.ToValue(len(n.Children) > 0)
		}
		return vm.ToValue(false)
	})

	nodeProto.DefineAccessorProperty("nodeValue",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n == nil {
				return goja.Null()
			}
			nt := js.domNodeType(n)
			switch nt {
			case 7:
				return js.utf16ToValue(js.goStrToUtf16(n.Attr("data")))
			case 3, 4, 8: // Text, CDATA, Comment
				return js.utf16ToValue(js.goStrToUtf16(n.Data()))
			default:
				return goja.Null()
			}
		}),
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n == nil {
				return goja.Undefined()
			}
			nt := js.domNodeType(n)
			switch nt {
			case 7:
				arg := call.Argument(0)
				val := ""
				if !goja.IsNull(arg) {
					val = arg.String()
				}
				n.SetAttr("data", val)
			case 3, 4, 8:
				arg := call.Argument(0)
				var u16 []uint16
				if !goja.IsNull(arg) {
					u16 = js.valueToUtf16(arg)
				}
				js.replaceCharacterData(n, 0, len(js.goStrToUtf16(n.Data())), u16)
			}
			return goja.Undefined()
		}), goja.FLAG_TRUE, goja.FLAG_TRUE)

	nodeProto.Set("cloneNode", func(call goja.FunctionCall) goja.Value {
		deep := call.Argument(0).ToBoolean()
		if obj, ok := call.This.(*goja.Object); ok {
			if marker := obj.Get("__isAttr"); marker != nil && !goja.IsUndefined(marker) && marker.ToBoolean() {
				ns := ""
				if nsv := obj.Get("__attrNamespace"); nsv != nil && !goja.IsUndefined(nsv) && !goja.IsNull(nsv) {
					ns = nsv.String()
				}
				key := obj.Get("__attrKey").String()
				val := obj.Get("value").String()
				clone := js.wrapAttr(html.Attribute{Namespace: ns, Key: key, Val: val}, nil)
				if od := obj.Get("__ownerDocument"); od != nil && !goja.IsUndefined(od) && !goja.IsNull(od) {
					clone.Set("__ownerDocument", od)
				}
				return clone
			}
		}
		n := js.unwrapNode(call.This)
		if n == nil {
			return goja.Null()
		}
		clone := js.cloneHTMLNode(n, deep)
		js.copyCloneState(n, clone)
		if doc := n.OwnerDocument(); doc != nil {
			clone.SetOwner(doc)
		}
		clone.IsXMLDocument = n.IsXMLDocument
		clone.IsSecondary = n.IsSecondary
		copyDoctypeFields(n, clone)
		js.markSubtreeScriptsExecuted(clone)
		wrapped := js.wrapNode(clone)
		if n.Type() == html.DocumentNode {
			if src, ok := call.This.(*goja.Object); ok {
				for _, prop := range []string{"__contentType", "__characterSet", "__compatMode"} {
					if v := src.Get(prop); v != nil && !goja.IsUndefined(v) {
						wrapped.ToObject(vm).Set(prop, v)
					}
				}
			}
		}
		return wrapped
	})

	nodeProto.Set("contains", func(call goja.FunctionCall) goja.Value {
		thisObj := call.This.ToObject(vm)
		n := js.unwrapNode(call.This)
		isThisAttr := thisObj.Get("__isAttr") != nil && thisObj.Get("__isAttr").ToBoolean()
		if isThisAttr {
			ownerVal := thisObj.Get("ownerElement")
			n = js.unwrapNode(ownerVal)
		}
		if n == nil {
			panic(vm.NewTypeError("Failed to execute 'contains' on 'Node': Value of 'this' is not a Node"))
		}
		if len(call.Arguments) == 0 {
			panic(vm.NewTypeError("Failed to execute 'contains' on 'Node': 1 argument required"))
		}
		arg := call.Argument(0)
		if goja.IsNull(arg) || goja.IsUndefined(arg) {
			return vm.ToValue(false)
		}
		other := js.unwrapNode(arg)
		if other == nil {
			panic(vm.NewTypeError("Failed to execute 'contains' on 'Node': parameter 1 is not of type 'Node'"))
		}
		return vm.ToValue(n.Contains(other))
	})

	nodeProto.Set("getRootNode", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil {
			return goja.Null()
		}
		composed := false
		if opt := call.Argument(0); opt != nil && !goja.IsUndefined(opt) && !goja.IsNull(opt) {
			if v := opt.ToObject(vm).Get("composed"); v != nil && !goja.IsUndefined(v) {
				composed = v.ToBoolean()
			}
		}
		curr := n
		for curr.ParentNode() != nil {
			curr = curr.ParentNode()
		}
		if composed {
			for curr.IsShadowRoot() && curr.ShadowHost != nil {
				curr = curr.ShadowHost
				for curr.ParentNode() != nil {
					curr = curr.ParentNode()
				}
			}
		}
		return js.wrapNode(curr)
	})

	nodeProto.Set("compareDocumentPosition", func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) == 0 {
			panic(vm.NewTypeError("Failed to execute 'compareDocumentPosition' on 'Node': 1 argument required"))
		}
		thisObj := call.This.ToObject(vm)
		n := js.unwrapNode(call.This)
		otherVal := call.Argument(0)
		other := js.unwrapNode(otherVal)

		isThisAttr := thisObj.Get("__isAttr") != nil && thisObj.Get("__isAttr").ToBoolean()
		var otherObj *goja.Object
		if !goja.IsNull(otherVal) && !goja.IsUndefined(otherVal) {
			otherObj = otherVal.ToObject(vm)
		}
		isOtherAttr := otherObj != nil && otherObj.Get("__isAttr") != nil && otherObj.Get("__isAttr").ToBoolean()
		if goja.IsNull(otherVal) || goja.IsUndefined(otherVal) {
			panic(vm.NewTypeError("Failed to execute 'compareDocumentPosition' on 'Node': parameter 1 is not of type 'Node'"))
		}
		if other == nil && !isOtherAttr {
			panic(vm.NewTypeError("Failed to execute 'compareDocumentPosition' on 'Node': parameter 1 is not of type 'Node'"))
		}

		if isThisAttr {
			ownerVal := thisObj.Get("ownerElement")
			n = js.unwrapNode(ownerVal)
		}
		if n == nil {
			panic(vm.NewTypeError("Failed to execute 'compareDocumentPosition' on 'Node': Value of 'this' is not a Node"))
		}
		if isOtherAttr {
			ownerVal := otherObj.Get("ownerElement")
			other = js.unwrapNode(ownerVal)
		}

		if isThisAttr {
			thisKey := thisObj.Get("__attrKey").String()
			if isOtherAttr {
				otherKey := otherObj.Get("__attrKey").String()
				if n == other { // Same owner
					if thisKey == otherKey {
						return vm.ToValue(0)
					}
					// Implementation specific order for attributes on same element
					res := uint16(nodes.DOCUMENT_POSITION_IMPLEMENTATION_SPECIFIC)
					if thisKey < otherKey {
						res |= nodes.DOCUMENT_POSITION_FOLLOWING
					} else {
						res |= nodes.DOCUMENT_POSITION_PRECEDING
					}
					return vm.ToValue(res)
				}
				// Different owners
				return vm.ToValue(n.CompareDocumentPosition(other))
			}
			// This is attr, other is node
			if n == other { // other is owner
				return vm.ToValue(nodes.DOCUMENT_POSITION_CONTAINS | nodes.DOCUMENT_POSITION_PRECEDING)
			}
			return vm.ToValue(n.CompareDocumentPosition(other))
		}

		if isOtherAttr {
			// This is node, other is attr
			if n == other { // this is owner
				return vm.ToValue(nodes.DOCUMENT_POSITION_CONTAINED_BY | nodes.DOCUMENT_POSITION_FOLLOWING)
			}
			return vm.ToValue(n.CompareDocumentPosition(other))
		}

		return vm.ToValue(n.CompareDocumentPosition(other))
	})

	nodeProto.Set("isEqualNode", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		other := js.unwrapNode(call.Argument(0))
		return vm.ToValue(js.isEqualNode(n, other))
	})

	nodeProto.Set("normalize", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n != nil {
			js.normalize(n)
		}
		return goja.Undefined()
	})

	nodeProto.Set("lookupPrefix", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil {
			return goja.Null()
		}
		ns := call.Argument(0).String()
		if ns == "" {
			return goja.Null()
		}
		for curr := n; curr != nil; curr = curr.ParentNode() {
			for _, a := range curr.DomSubtree.Attr {
				if a.Namespace == "http://www.w3.org/2000/xmlns/" && a.Val == ns {
					if strings.HasPrefix(a.Key, "xmlns:") {
						return vm.ToValue(a.Key[6:])
					}
					if a.Key == "xmlns" {
						// Default namespace doesn't have a prefix
						continue
					}
					return vm.ToValue(a.Key)
				}
			}
		}
		return goja.Null()
	})

	elementPrefix := func(n *nodes.Node) string {
		if n == nil || n.Type() != html.ElementNode {
			return ""
		}
		data := n.Data()
		if i := strings.Index(data, ":"); i > 0 {
			return data[:i]
		}
		return ""
	}
	defaultXmlns := func(n *nodes.Node) (string, bool) {
		if n == nil || n.DomSubtree == nil {
			return "", false
		}
		for _, a := range n.DomSubtree.Attr {
			if a.Key == "xmlns" {
				return a.Val, true
			}
		}
		return "", false
	}
	nsForPrefix := func(n *nodes.Node, prefix string) (string, bool) {
		if n == nil || n.DomSubtree == nil {
			return "", false
		}
		for _, a := range n.DomSubtree.Attr {
			if fullNamespaceURI(a.Namespace) != "http://www.w3.org/2000/xmlns/" {
				continue
			}
			if localNameForKey(a.Key) == prefix {
				return a.Val, true
			}
		}
		return "", false
	}

	nodeProto.Set("lookupNamespaceURI", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil {
			return goja.Null()
		}
		arg := call.Argument(0)
		prefix := ""
		if !goja.IsNull(arg) && !goja.IsUndefined(arg) {
			prefix = arg.String()
		}
		start := n
		if n.Type() == html.DocumentNode {
			start = nil
			for _, c := range n.Children {
				if c.Type() == html.ElementNode {
					start = c
					break
				}
			}
			if start == nil {
				return goja.Null()
			}
		}
		for cur := start; cur != nil; cur = cur.ParentNode() {
			if cur.Type() != html.ElementNode {
				continue
			}
			switch prefix {
			case "xml":
				return vm.ToValue("http://www.w3.org/XML/1998/namespace")
			case "xmlns":
				return vm.ToValue("http://www.w3.org/2000/xmlns/")
			}
			if prefix == "" {
				// A default xmlns declaration wins over the element's own
				// namespace (Gecko/Blink behavior for HTML elements too).
				if v, ok := defaultXmlns(cur); ok {
					if v == "" {
						return goja.Null()
					}
					return vm.ToValue(v)
				}
				if ns := js.elementNamespace(cur); ns != "" && elementPrefix(cur) == "" {
					return vm.ToValue(ns)
				}
				continue
			}
			if elementPrefix(cur) == prefix {
				if ns := js.elementNamespace(cur); ns != "" {
					return vm.ToValue(ns)
				}
			}
			if v, ok := nsForPrefix(cur, prefix); ok {
				if v == "" {
					return goja.Null()
				}
				return vm.ToValue(v)
			}
		}
		return goja.Null()
	})

	nodeProto.Set("isDefaultNamespace", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil {
			return vm.ToValue(false)
		}
		arg := call.Argument(0)
		ns := ""
		if !goja.IsNull(arg) && !goja.IsUndefined(arg) {
			ns = arg.String()
		}
		start := n
		if n.Type() == html.DocumentNode {
			start = nil
			for _, c := range n.Children {
				if c.Type() == html.ElementNode {
					start = c
					break
				}
			}
			if start == nil {
				return vm.ToValue(ns == "")
			}
		}
		for cur := start; cur != nil; cur = cur.ParentNode() {
			if cur.Type() != html.ElementNode {
				continue
			}
			if v, ok := defaultXmlns(cur); ok {
				return vm.ToValue(v == ns)
			}
			if elementPrefix(cur) == "" {
				if elemNS := js.elementNamespace(cur); elemNS != "" {
					return vm.ToValue(elemNS == ns)
				}
			}
		}
		return vm.ToValue(ns == "")
	})
}

func (js *JS) initCharacterDataPrototype(createProto func(string, *goja.Object) *goja.Object) {
	vm := js.Runtime
	charDataProto := createProto("CharacterData", js.protos["Node"])
	js.addChildNodeMethods(charDataProto)
	_ = createProto("Text", charDataProto)
	commentProto := createProto("Comment", charDataProto)

	vm.Set("_create_Comment", func(call goja.FunctionCall) goja.Value {
		n := &nodes.Node{
			DomSubtree: &html.Node{Type: html.CommentNode},
			Wrappable:  true,
			Owner:      js.Root,
		}
		res := js.wrapNode(n).ToObject(vm)
		res.SetPrototype(commentProto)
		return res
	})
	vm.Set("_create_Text", func(call goja.FunctionCall) goja.Value {
		n := &nodes.Node{
			DomSubtree: &html.Node{Type: html.TextNode},
			Wrappable:  true,
			Owner:      js.Root,
		}
		res := js.wrapNode(n).ToObject(vm)
		res.SetPrototype(js.protos["Text"])
		return res
	})
	vm.Set("_CommentPrototype", commentProto)
	vm.Set("_TextPrototype", js.protos["Text"])

	charDataProto.DefineAccessorProperty("data",
		js.Runtime.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n != nil {
				if n.Type() == html.NodeType(7) {
					return js.utf16ToValue(js.goStrToUtf16(n.Attr("data")))
				}
				return js.utf16ToValue(js.goStrToUtf16(n.Data()))
			}
			return goja.Null()
		}),
		js.Runtime.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n != nil {
				arg := call.Argument(0)
				if n.Type() == html.NodeType(7) {
					val := ""
					if !goja.IsNull(arg) {
						val = arg.String()
					}
					n.SetAttr("data", val)
					return goja.Undefined()
				}
				if goja.IsNull(arg) {
					js.replaceCharacterData(n, 0, len(js.goStrToUtf16(n.Data())), nil)
				} else {
					u16 := js.valueToUtf16(arg)
					js.replaceCharacterData(n, 0, len(js.goStrToUtf16(n.Data())), u16)
				}
			}
			return goja.Undefined()
		}),
		goja.FLAG_TRUE, goja.FLAG_TRUE)

	charDataProto.DefineAccessorProperty("length",
		js.Runtime.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n != nil {
				if n.Type() == html.NodeType(7) {
					return js.Runtime.ToValue(len(js.goStrToUtf16(n.Attr("data"))))
				}
				return js.Runtime.ToValue(len(js.goStrToUtf16(n.Data())))
			}
			return js.Runtime.ToValue(0)
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	charDataProto.Set("appendData", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil {
			return goja.Undefined()
		}
		if len(call.Arguments) < 1 {
			panic(vm.NewTypeError("appendData requires 1 argument"))
		}
		u16Data := js.valueToUtf16(call.Argument(0))
		js.replaceCharacterData(n, len(js.goStrToUtf16(n.Data())), 0, u16Data)
		return goja.Undefined()
	})

	charDataProto.Set("insertData", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil {
			return goja.Undefined()
		}
		if len(call.Arguments) < 2 {
			panic(vm.NewTypeError("insertData requires 2 arguments"))
		}
		offset := int(js.ToUint32(call.Argument(0)))
		u16 := js.goStrToUtf16(n.Data())
		if offset < 0 || offset > len(u16) {
			js.throwDOMException("IndexSizeError", "Index out of bounds")
		}
		u16Data := js.valueToUtf16(call.Argument(1))
		js.replaceCharacterData(n, offset, 0, u16Data)
		return goja.Undefined()
	})

	charDataProto.Set("deleteData", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil {
			return goja.Undefined()
		}
		if len(call.Arguments) < 2 {
			panic(vm.NewTypeError("deleteData requires 2 arguments"))
		}
		offset := int(js.ToUint32(call.Argument(0)))
		count := int(js.ToUint32(call.Argument(1)))
		u16 := js.goStrToUtf16(n.Data())
		if offset < 0 || offset > len(u16) {
			js.throwDOMException("IndexSizeError", "Index out of bounds")
		}
		end := offset + count
		if end > len(u16) {
			end = len(u16)
		}
		js.replaceCharacterData(n, offset, end-offset, nil)
		return goja.Undefined()
	})

	charDataProto.Set("replaceData", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil {
			return goja.Undefined()
		}
		if len(call.Arguments) < 3 {
			panic(vm.NewTypeError("replaceData requires 3 arguments"))
		}
		offset := int(js.ToUint32(call.Argument(0)))
		count := int(js.ToUint32(call.Argument(1)))
		u16 := js.goStrToUtf16(n.Data())
		if offset < 0 || offset > len(u16) {
			js.throwDOMException("IndexSizeError", "Index out of bounds")
		}
		end := offset + count
		if end > len(u16) {
			end = len(u16)
		}
		u16Data := js.valueToUtf16(call.Argument(2))
		js.replaceCharacterData(n, offset, end-offset, u16Data)
		return goja.Undefined()
	})

	charDataProto.Set("substringData", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil {
			return goja.Undefined()
		}
		if len(call.Arguments) < 2 {
			panic(vm.NewTypeError("substringData requires 2 arguments"))
		}
		offset := int(js.ToUint32(call.Argument(0)))
		count := int(js.ToUint32(call.Argument(1)))
		u16 := js.goStrToUtf16(n.Data())
		if offset < 0 || offset > len(u16) {
			js.throwDOMException("IndexSizeError", "Index out of bounds")
		}
		end := offset + count
		if end > len(u16) {
			end = len(u16)
		}
		return js.utf16ToValue(u16[offset:end])
	})

	textProto := js.protos["Text"]
	textProto.Set("splitText", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil || n.Type() != html.TextNode {
			panic(vm.NewTypeError("splitText called on non-Text node"))
		}
		offset := int(js.ToUint32(call.Argument(0)))
		u16 := js.goStrToUtf16(n.Data())
		if offset < 0 || offset > len(u16) {
			js.throwDOMException("IndexSizeError", "Index out of bounds")
		}
		originalLength := len(u16)
		newData := js.utf16ToGoStr(u16[offset:])
		n.SetData(js.utf16ToGoStr(u16[:offset]))

		newNode := &nodes.Node{
			DomSubtree: &html.Node{
				Type: html.TextNode,
				Data: newData,
			},
			Wrappable: true,
			Owner:     n.OwnerDocument(),
		}

		parent := n.ParentNode()
		insertionIndex := 0
		if parent != nil {
			for i, c := range parent.Children {
				if c == n {
					insertionIndex = i + 1
					break
				}
			}
			parent.InsertBefore(newNode, n.NextSibling())
		}
		js.adjustRangesForSplitText(n, newNode, parent, offset, originalLength, insertionIndex)

		return js.wrapNode(newNode)
	})

	textProto.DefineAccessorProperty("wholeText",
		js.Runtime.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n == nil || n.Type() != html.TextNode {
				panic(vm.NewTypeError("wholeText called on non-Text node"))
			}
			startNode := n
			for prev := startNode.PrevSibling(); prev != nil && prev.Type() == html.TextNode; prev = prev.PrevSibling() {
				startNode = prev
			}
			var sb strings.Builder
			for curr := startNode; curr != nil && curr.Type() == html.TextNode; curr = curr.NextSibling() {
				sb.WriteString(curr.Data())
			}
			return js.utf16ToValue(js.goStrToUtf16(sb.String()))
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	vm.RunString(`
		Comment = function(data) {
			const c = _create_Comment();
			c.data = (data === undefined) ? "" : String(data);
			return c;
		};
		Comment.prototype = _CommentPrototype;
		Text = function(data) {
			const t = _create_Text();
			t.data = (data === undefined) ? "" : String(data);
			return t;
		};
		Text.prototype = _TextPrototype;
	`)
}

func (js *JS) initDocumentTypePrototype(createProto func(string, *goja.Object) *goja.Object) {
	vm := js.Runtime
	proto := createProto("DocumentType", js.protos["Node"])
	js.addChildNodeMethods(proto)
	js.DefineReadOnlyProperty(proto, "name", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n != nil {
			return vm.ToValue(n.Data())
		}
		return goja.Null()
	})
	js.DefineReadOnlyProperty(proto, "publicId", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n != nil {
			return vm.ToValue(n.PublicID)
		}
		return goja.Null()
	})
	js.DefineReadOnlyProperty(proto, "systemId", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n != nil {
			return vm.ToValue(n.SystemID)
		}
		return goja.Null()
	})
}

func (js *JS) initAttrPrototype(createProto func(string, *goja.Object) *goja.Object) {
	createProto("Attr", js.protos["Node"])
}

func (js *JS) wrapDOMStringMap(n *nodes.Node) goja.Value {
	vm := js.Runtime
	obj := vm.NewObject()
	obj.SetPrototype(js.protos["DOMStringMap"])
	obj.Set("__node", js.wrapNode(n))

	proxyCtor, _ := goja.AssertConstructor(vm.Get("Proxy"))
	handler := vm.NewObject()

	// dataAttr returns the value of the data-* attribute whose name maps to
	// the given property, if any.
	dataAttr := func(prop string) (string, bool) {
		for _, attr := range n.DomSubtree.Attr {
			if attr.Namespace != "" || !strings.HasPrefix(attr.Key, "data-") {
				continue
			}
			if kebabToCamel(attr.Key[5:]) == prop {
				return attr.Val, true
			}
		}
		return "", false
	}

	// propToAttr converts a DOMStringMap property name to an attribute name,
	// replacing each ASCII upper alpha with "-" followed by its lower-case
	// counterpart, per the HTML standard.
	propToAttr := func(prop string) string {
		var sb strings.Builder
		sb.WriteString("data-")
		for _, r := range prop {
			if r >= 'A' && r <= 'Z' {
				sb.WriteByte('-')
				sb.WriteRune(r + ('a' - 'A'))
			} else {
				sb.WriteRune(r)
			}
		}
		return sb.String()
	}

	validProp := func(prop string) bool {
		for i := 0; i+1 < len(prop); i++ {
			if prop[i] == '-' && prop[i+1] >= 'a' && prop[i+1] <= 'z' {
				return false
			}
		}
		return true
	}

	handler.Set("get", func(call goja.FunctionCall) goja.Value {
		target := call.Argument(0).ToObject(vm)
		propVal := call.Argument(1)
		if sym, ok := propVal.(*goja.Symbol); ok {
			return target.GetSymbol(sym)
		}
		prop := propVal.String()
		if v, ok := dataAttr(prop); ok {
			return vm.ToValue(v)
		}
		if val := target.Get(prop); val != nil && !goja.IsUndefined(val) {
			return val
		}
		return goja.Undefined()
	})

	handler.Set("set", func(call goja.FunctionCall) goja.Value {
		prop := call.Argument(1).String()
		val := call.Argument(2)
		if !validProp(prop) {
			js.throwDOMException("SyntaxError", "The property name contains a '-' followed by a lowercase letter")
		}
		attrName := propToAttr(prop)
		if !js.isValidAttributeName(attrName) {
			js.throwDOMException("InvalidCharacterError", "Invalid attribute name")
		}
		if goja.IsUndefined(val) || goja.IsNull(val) {
			n.RemoveAttribute(attrName)
		} else {
			n.SetAttr(attrName, val.String())
		}
		return vm.ToValue(true)
	})

	handler.Set("has", func(call goja.FunctionCall) goja.Value {
		target := call.Argument(0).ToObject(vm)
		propVal := call.Argument(1)
		if sym, ok := propVal.(*goja.Symbol); ok {
			return vm.ToValue(target.GetSymbol(sym) != nil)
		}
		prop := propVal.String()
		if _, ok := dataAttr(prop); ok {
			return vm.ToValue(true)
		}
		if val := target.Get(prop); val != nil && !goja.IsUndefined(val) {
			return vm.ToValue(true)
		}
		return vm.ToValue(false)
	})

	handler.Set("ownKeys", func(call goja.FunctionCall) goja.Value {
		var keys []goja.Value
		for _, attr := range n.DomSubtree.Attr {
			if attr.Namespace == "" && strings.HasPrefix(attr.Key, "data-") {
				keys = append(keys, vm.ToValue(kebabToCamel(attr.Key[5:])))
			}
		}
		return vm.ToValue(keys)
	})

	handler.Set("getOwnPropertyDescriptor", func(call goja.FunctionCall) goja.Value {
		prop := call.Argument(1).String()
		if v, ok := dataAttr(prop); ok {
			desc := vm.NewObject()
			desc.Set("value", vm.ToValue(v))
			desc.Set("writable", true)
			desc.Set("enumerable", true)
			desc.Set("configurable", true)
			return desc
		}
		return goja.Undefined()
	})

	handler.Set("deleteProperty", func(call goja.FunctionCall) goja.Value {
		prop := call.Argument(1).String()
		if !validProp(prop) {
			return vm.ToValue(false)
		}
		attrName := propToAttr(prop)
		if n.HasAttr(attrName) {
			n.RemoveAttribute(attrName)
			return vm.ToValue(true)
		}
		return vm.ToValue(false)
	})

	p, _ := proxyCtor(nil, obj, handler)
	return p
}

func (js *JS) wrapNamedNodeMap(n *nodes.Node) goja.Value {
	vm := js.Runtime
	obj := vm.NewObject()
	obj.SetPrototype(js.protos["NamedNodeMap"])
	obj.Set("__node", vm.ToValue(n))

	proxyCtor, _ := goja.AssertConstructor(vm.Get("Proxy"))
	handler := vm.NewObject()
	handler.Set("getPrototypeOf", func(call goja.FunctionCall) goja.Value {
		return call.Argument(0).ToObject(vm).Prototype()
	})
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

		if i, err := strconv.Atoi(prop); err == nil && i >= 0 {
			if i < len(n.DomSubtree.Attr) {
				return js.wrapAttr(n.DomSubtree.Attr[i], n)
			}
		}

		// Named access
		if prop != "" {
			for _, a := range n.DomSubtree.Attr {
				if a.Key == prop {
					return js.wrapAttr(a, n)
				}
			}
		}

		return goja.Undefined()
	})

	handler.Set("ownKeys", func(call goja.FunctionCall) goja.Value {
		seen := make(map[string]bool)
		var keys []goja.Value

		// Add indexed properties
		for i := 0; i < len(n.DomSubtree.Attr); i++ {
			key := strconv.Itoa(i)
			seen[key] = true
			keys = append(keys, vm.ToValue(key))
		}

		// Add named properties (attribute names). For HTML elements in HTML
		// documents only all-lowercase qualified names are exposed.
		htmlNames := js.isHTMLElementNode(n) && js.isHTMLDocument(n.OwnerDocument())
		for _, a := range n.DomSubtree.Attr {
			if htmlNames && asciiLower(a.Key) != a.Key {
				continue
			}
			if !seen[a.Key] {
				seen[a.Key] = true
				keys = append(keys, vm.ToValue(a.Key))
			}
		}

		// Note: Do NOT include methods like length, item, getNamedItem, etc.
		// Only indexed and named properties per WebIDL spec

		return vm.ToValue(keys)
	})

	handler.Set("getOwnPropertyDescriptor", func(call goja.FunctionCall) goja.Value {
		target := call.Argument(0).ToObject(vm)
		prop := call.Argument(1).String()

		if i, err := strconv.Atoi(prop); err == nil && i >= 0 {
			if i < len(n.DomSubtree.Attr) {
				desc := vm.NewObject()
				desc.Set("value", js.wrapAttr(n.DomSubtree.Attr[i], n))
				desc.Set("writable", false)
				desc.Set("enumerable", true)
				desc.Set("configurable", true)
				return desc
			}
		}

		for _, a := range n.DomSubtree.Attr {
			if a.Key == prop {
				desc := vm.NewObject()
				desc.Set("value", js.wrapAttr(a, n))
				desc.Set("writable", false)
				desc.Set("enumerable", false)
				desc.Set("configurable", true)
				return desc
			}
		}

		objCtor := vm.Get("Object").ToObject(vm)
		gopd, _ := goja.AssertFunction(objCtor.Get("getOwnPropertyDescriptor"))
		desc, _ := gopd(goja.Undefined(), target, vm.ToValue(prop))
		return desc
	})

	p, _ := proxyCtor(nil, obj, handler)
	return p
}

func (js *JS) wrapAttr(attr html.Attribute, owner *nodes.Node) *goja.Object {
	vm := js.Runtime
	if owner != nil {
		id := attrIdentity{node: owner, ns: attr.Namespace, key: attr.Key}
		js.mu.Lock()
		if cached := js.attrWrappers[id]; cached != nil {
			js.mu.Unlock()
			return cached
		}
		js.mu.Unlock()
	}
	obj := vm.NewObject()
	obj.SetPrototype(js.protos["Attr"])

	effNS := attr.Namespace
	if effNS == "" {
		if idx := strings.Index(attr.Key, ":"); idx != -1 {
			switch strings.ToLower(attr.Key[:idx]) {
			case "xmlns":
				effNS = "xmlns"
			case "xlink":
				effNS = "xlink"
			case "xml":
				effNS = "xml"
			}
		}
	}
	localName := attr.Key
	prefix := ""
	if effNS != "" {
		if idx := strings.Index(attr.Key, ":"); idx != -1 {
			prefix = attr.Key[:idx]
			localName = attr.Key[idx+1:]
		} else {
			switch effNS {
			case "xmlns":
				prefix = "xmlns"
			case "xlink":
				prefix = "xlink"
			case "xml":
				prefix = "xml"
			}
		}
	}
	displayName := attr.Key
	if prefix != "" && !strings.Contains(attr.Key, ":") {
		displayName = prefix + ":" + attr.Key
	}

	def := func(name string, v goja.Value) {
		obj.DefineDataProperty(name, v, goja.FLAG_TRUE, goja.FLAG_TRUE, goja.FLAG_TRUE)
	}
	def("name", vm.ToValue(displayName))
	def("nodeName", vm.ToValue(displayName))
	def("nodeType", vm.ToValue(2))
	def("localName", vm.ToValue(localName))
	if prefix == "" {
		def("prefix", goja.Null())
	} else {
		def("prefix", vm.ToValue(prefix))
	}
	if effNS != "" {
		def("namespaceURI", vm.ToValue(fullNamespaceURI(effNS)))
	} else {
		def("namespaceURI", goja.Null())
	}
	def("specified", vm.ToValue(true))
	obj.Set("__node", vm.ToValue(owner))
	obj.Set("__isAttr", true)
	obj.Set("__attrKey", attr.Key)
	obj.Set("__attrNamespace", attr.Namespace)
	obj.Set("__attrValue", attr.Val)

	valueGetter := func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		if o := js.unwrapNode(call.This); o != nil {
			if idx := findAttrExact(o, attr.Namespace, attr.Key); idx >= 0 {
				return vm.ToValue(o.DomSubtree.Attr[idx].Val)
			}
		}
		return this.Get("__attrValue")
	}
	valueSetter := func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		val := call.Argument(0).String()
		if o := js.unwrapNode(call.This); o != nil {
			if idx := findAttrExact(o, attr.Namespace, attr.Key); idx >= 0 {
				old := o.DomSubtree.Attr[idx].Val
				o.NotifyAttributeChange(attr.Key, old)
				o.DomSubtree.Attr[idx].Val = val
				js.handleElementAttributeMutation(o, attr.Key)
				js.markDirty()
			}
		}
		this.Set("__attrValue", vm.ToValue(val))
		return goja.Undefined()
	}
	obj.DefineAccessorProperty("value", vm.ToValue(valueGetter), vm.ToValue(valueSetter), goja.FLAG_TRUE, goja.FLAG_TRUE)
	obj.DefineAccessorProperty("nodeValue", vm.ToValue(valueGetter), vm.ToValue(valueSetter), goja.FLAG_TRUE, goja.FLAG_TRUE)
	obj.DefineAccessorProperty("textContent", vm.ToValue(valueGetter), vm.ToValue(valueSetter), goja.FLAG_TRUE, goja.FLAG_TRUE)
	obj.DefineAccessorProperty("ownerElement",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			o := js.unwrapNode(call.This)
			if o == nil {
				return goja.Null()
			}
			return js.wrapNode(o)
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)
	if owner != nil {
		id := attrIdentity{node: owner, ns: attr.Namespace, key: attr.Key}
		js.mu.Lock()
		if js.attrWrappers == nil {
			js.attrWrappers = make(map[attrIdentity]*goja.Object)
		}
		js.attrWrappers[id] = obj
		js.mu.Unlock()
	}
	return obj
}

// detachAttr marks a cached Attr wrapper as detached from its element.
func (js *JS) detachAttr(owner *nodes.Node, ns, key string) {
	if owner == nil {
		return
	}
	id := attrIdentity{node: owner, ns: ns, key: key}
	js.mu.Lock()
	if w := js.attrWrappers[id]; w != nil {
		w.Set("__node", goja.Null())
		delete(js.attrWrappers, id)
	}
	js.mu.Unlock()
}

// attachAttrWrapper caches w as the wrapper for an attribute on owner.
func (js *JS) attachAttrWrapper(owner *nodes.Node, ns, key string, w *goja.Object) {
	if owner == nil || w == nil {
		return
	}
	js.mu.Lock()
	if js.attrWrappers == nil {
		js.attrWrappers = make(map[attrIdentity]*goja.Object)
	}
	js.attrWrappers[attrIdentity{node: owner, ns: ns, key: key}] = w
	js.mu.Unlock()
}

// fullNamespaceURI expands shorthand namespace prefixes used by the HTML
// parser into full namespace URIs.
func fullNamespaceURI(ns string) string {
	switch ns {
	case "xmlns":
		return "http://www.w3.org/2000/xmlns/"
	case "xlink":
		return "http://www.w3.org/1999/xlink"
	case "xml":
		return "http://www.w3.org/XML/1998/namespace"
	case "svg":
		return "http://www.w3.org/2000/svg"
	case "math":
		return "http://www.w3.org/1998/Math/MathML"
	}
	return ns
}

// copyDoctypeFields copies DocumentType metadata that is not part of the
// underlying html.Node representation.
func copyDoctypeFields(src, dst *nodes.Node) {
	if src == nil || dst == nil {
		return
	}
	if src.Type() == html.DoctypeNode && dst.Type() == html.DoctypeNode {
		dst.PublicID = src.PublicID
		dst.SystemID = src.SystemID
	}
	for i := 0; i < len(src.Children) && i < len(dst.Children); i++ {
		copyDoctypeFields(src.Children[i], dst.Children[i])
	}
}

// findAttrExact locates an attribute by namespace and qualified key.
func findAttrExact(n *nodes.Node, ns, key string) int {
	if n == nil || n.DomSubtree == nil {
		return -1
	}
	for i, a := range n.DomSubtree.Attr {
		if a.Namespace == ns && a.Key == key {
			return i
		}
	}
	return -1
}

// findAttrNS locates an attribute by namespace and local name.
func findAttrNS(n *nodes.Node, ns, localName string) int {
	if n == nil || n.DomSubtree == nil {
		return -1
	}
	for i, a := range n.DomSubtree.Attr {
		keyLocal := a.Key
		if ns != "" {
			if j := strings.LastIndex(keyLocal, ":"); j >= 0 {
				keyLocal = keyLocal[j+1:]
			}
		}
		if a.Namespace == ns && keyLocal == localName {
			return i
		}
	}
	return -1
}

func (js *JS) unwrapArgNodes(args []goja.Value) map[*nodes.Node]bool {
	argNodes := make(map[*nodes.Node]bool)
	for _, arg := range args {
		if node := js.unwrapNode(arg); node != nil {
			argNodes[node] = true
			if node.Type() == html.NodeType(11) { // DocumentFragment
				for _, c := range node.Children {
					argNodes[c] = true
				}
			}
		}
	}
	return argNodes
}

func (js *JS) initSelectionPrototype(createProto func(string, *goja.Object) *goja.Object) {
	vm := js.Runtime
	selectionProto := createProto("Selection", nil)

	selectionProto.DefineAccessorProperty("rangeCount",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			this := call.This.ToObject(vm)
			ranges := this.Get("__ranges")
			if ranges == nil || goja.IsUndefined(ranges) {
				return vm.ToValue(0)
			}
			return vm.ToValue(len(ranges.Export().([]goja.Value)))
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	selectionProto.Set("getRangeAt", func(call goja.FunctionCall) goja.Value {
		idx := int(call.Argument(0).ToInteger())
		this := call.This.ToObject(vm)
		rangesVal := this.Get("__ranges")
		if rangesVal == nil || goja.IsUndefined(rangesVal) {
			js.throwDOMException("IndexSizeError", "No ranges in selection")
			return goja.Undefined()
		}
		rList := rangesVal.Export().([]goja.Value)
		if idx < 0 || idx >= len(rList) {
			js.throwDOMException("IndexSizeError", "Index out of bounds")
			return goja.Undefined()
		}
		return rList[idx]
	})

	selectionProto.Set("addRange", func(call goja.FunctionCall) goja.Value {
		newRange := call.Argument(0)
		this := call.This.ToObject(vm)
		rangesVal := this.Get("__ranges")
		var rList []goja.Value
		if rangesVal != nil && !goja.IsUndefined(rangesVal) {
			rList = rangesVal.Export().([]goja.Value)
		}
		rObj := newRange.ToObject(vm)
		startC := js.unwrapNode(rObj.Get("__startContainer"))
		endC := js.unwrapNode(rObj.Get("__endContainer"))
		if startC == nil || endC == nil || !nodeConnectedToDocument(startC) || !nodeConnectedToDocument(endC) {
			return goja.Undefined()
		}
		if !js.nodeInSelectionDocument(startC) || !js.nodeInSelectionDocument(endC) {
			return goja.Undefined()
		}
		if len(rList) > 0 {
			return goja.Undefined()
		}
		this.Set("__ranges", vm.ToValue([]goja.Value{newRange}))
		return goja.Undefined()
	})

	selectionProto.Set("removeAllRanges", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		this.Set("__ranges", vm.ToValue([]goja.Value{}))
		return goja.Undefined()
	})

	selectionProto.Set("containsNode", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.Argument(0))
		if n == nil {
			return vm.ToValue(false)
		}
		this := call.This.ToObject(vm)
		rangesVal := this.Get("__ranges")
		if rangesVal == nil || goja.IsUndefined(rangesVal) {
			return vm.ToValue(false)
		}
		rList := rangesVal.Export().([]goja.Value)
		for _, r := range rList {
			rObj := r.ToObject(vm)
			startC := js.unwrapNode(rObj.Get("__startContainer"))
			endC := js.unwrapNode(rObj.Get("__endContainer"))
			if (startC != nil && startC.Contains(n)) || (endC != nil && endC.Contains(n)) {
				return vm.ToValue(true)
			}
		}
		return vm.ToValue(false)
	})

	selectionProto.Set("extend", func(call goja.FunctionCall) goja.Value {
		node := call.Argument(0)
		offset := call.Argument(1)
		this := call.This.ToObject(vm)
		rangesVal := this.Get("__ranges")
		var rList []goja.Value
		if rangesVal != nil && !goja.IsUndefined(rangesVal) {
			rList = rangesVal.Export().([]goja.Value)
		}
		var rObj *goja.Object
		if len(rList) > 0 {
			rObj = rList[len(rList)-1].ToObject(vm)
		} else {
			rObj = vm.NewObject()
			if proto, ok := js.protos["Range"]; ok {
				rObj.SetPrototype(proto)
			}
			js.registerActiveRange(rObj, true)
			rList = append(rList, rObj)
		}
		rObj.Set("__endContainer", node)
		rObj.Set("__endOffset", offset)
		this.Set("__ranges", vm.ToValue(rList))
		return goja.Undefined()
	})

	selectionProto.Set("collapse", func(call goja.FunctionCall) goja.Value {
		node := call.Argument(0)
		offset := call.Argument(1)
		this := call.This.ToObject(vm)
		rObj := vm.NewObject()
		if proto, ok := js.protos["Range"]; ok {
			rObj.SetPrototype(proto)
		}
		rObj.Set("__startContainer", node)
		rObj.Set("__startOffset", offset)
		rObj.Set("__endContainer", node)
		rObj.Set("__endOffset", offset)
		js.registerActiveRange(rObj, true)
		this.Set("__ranges", vm.ToValue([]goja.Value{rObj}))
		return goja.Undefined()
	})

	selectionProto.Set("selectAllChildren", func(call goja.FunctionCall) goja.Value {
		nVal := call.Argument(0)
		n := js.unwrapNode(nVal)
		if n == nil {
			return goja.Undefined()
		}
		this := call.This.ToObject(vm)
		rObj := vm.NewObject()
		if proto, ok := js.protos["Range"]; ok {
			rObj.SetPrototype(proto)
		}
		rObj.Set("__startContainer", nVal)
		rObj.Set("__startOffset", 0)
		rObj.Set("__endContainer", nVal)
		rObj.Set("__endOffset", len(n.Children))
		js.registerActiveRange(rObj, true)
		this.Set("__ranges", vm.ToValue([]goja.Value{rObj}))
		return goja.Undefined()
	})
}

func (js *JS) getSelection(call goja.FunctionCall) goja.Value {
	vm := js.Runtime
	n := js.unwrapNode(call.This)
	if n != nil && n.IsSecondary {
		return goja.Null()
	}

	if js.selection != nil {
		return js.selection
	}
	obj := vm.NewObject()
	if proto, ok := js.protos["Selection"]; ok {
		obj.SetPrototype(proto)
	}
	obj.Set("__ranges", vm.ToValue([]goja.Value{}))
	js.selection = obj
	return obj
}

func (js *JS) handleSubtreeAdoption(root *nodes.Node, oldDoc *nodes.Node) {
	if root == nil || root.Type() == html.DocumentNode {
		return
	}
	newDoc := root.OwnerDocument()
	if oldDoc == nil || newDoc == nil || oldDoc == newDoc || newDoc.IsSecondary {
		return
	}
	if newDoc == js.Root && oldDoc.IsSecondary {
		return
	}
	var walk func(n *nodes.Node)
	walk = func(n *nodes.Node) {
		if n == nil {
			return
		}
		if n.IsShadowRoot() {
			n.AdoptedStyleTexts = nil
			empty := js.Runtime.NewArray()
			if obj := js.nodeCache[n]; obj != nil {
				obj.Set("__adoptedStyleSheets", empty)
			}
			js.mu.Lock()
			if js.adoptedSheetArrays == nil {
				js.adoptedSheetArrays = make(map[*nodes.Node]*goja.Object)
			}
			js.adoptedSheetArrays[n] = empty
			js.mu.Unlock()
			var clear func(*nodes.Node)
			clear = func(c *nodes.Node) {
				if c == nil {
					return
				}
				c.Map = style.Map{}
				for _, cc := range c.Children {
					clear(cc)
				}
			}
			clear(n)
		}
		for _, c := range n.Children {
			walk(c)
		}
		if n.ShadowRootNode != nil {
			walk(n.ShadowRootNode)
		}
	}
	walk(root)
	js.refreshDocumentStyles()
}

// defineDocumentLocation installs the [LegacyUnforgeable] location attribute as
// an own accessor on a Document instance.
func (js *JS) defineDocumentLocation(obj *goja.Object, n *nodes.Node) {
	vm := js.Runtime
	getter := func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil || n.Type() != html.DocumentNode {
			panic(vm.NewTypeError("Illegal invocation"))
		}
		js.mu.Lock()
		_, hasURL := js.documentURLs[n]
		js.mu.Unlock()
		if n != js.Root && !hasURL {
			return goja.Null()
		}
		if loc := vm.Get("location"); loc != nil && !goja.IsUndefined(loc) && !goja.IsNull(loc) {
			return loc
		}
		return goja.Null()
	}
	setter := func(call goja.FunctionCall) goja.Value {
		d := js.unwrapNode(call.This)
		if d == nil || d.Type() != html.DocumentNode {
			panic(vm.NewTypeError("Illegal invocation"))
		}
		loc := vm.Get("location")
		if loc == nil || goja.IsUndefined(loc) || goja.IsNull(loc) {
			return goja.Undefined()
		}
		loc.ToObject(vm).Set("href", toUSVString(call.Argument(0).String()))
		return goja.Undefined()
	}
	getterVal := vm.ToValue(getter)
	getterObj := getterVal.ToObject(vm)
	getterObj.DefineDataProperty("name", vm.ToValue("get location"), goja.FLAG_FALSE, goja.FLAG_TRUE, goja.FLAG_FALSE)
	getterObj.DefineDataProperty("length", vm.ToValue(0), goja.FLAG_FALSE, goja.FLAG_TRUE, goja.FLAG_FALSE)
	setterVal := vm.ToValue(setter)
	setterObj := setterVal.ToObject(vm)
	setterObj.DefineDataProperty("name", vm.ToValue("set location"), goja.FLAG_FALSE, goja.FLAG_TRUE, goja.FLAG_FALSE)
	setterObj.DefineDataProperty("length", vm.ToValue(1), goja.FLAG_FALSE, goja.FLAG_TRUE, goja.FLAG_FALSE)
	if err := obj.DefineAccessorProperty("location", getterVal, setterVal, goja.FLAG_FALSE, goja.FLAG_TRUE); err != nil {
		return
	}
}

// firstTextDescendant returns the first meaningful text node inside n.
func firstTextDescendant(n *nodes.Node) *nodes.Node {
	if n == nil {
		return nil
	}
	if n.Type() == html.TextNode || n.Type() == html.NodeType(12) {
		if strings.TrimSpace(n.Data()) == "" {
			return nil
		}
		return n
	}
	for _, c := range n.Children {
		if t := firstTextDescendant(c); t != nil {
			return t
		}
	}
	return nil
}

type moveSelectionFlag struct {
	r          *goja.Object
	start, end bool
}

// captureMoveSelection records selection/range boundaries that lie inside the
// node being moved, and the position they should snap to.
func (js *JS) captureMoveSelection(moved, oldParent *nodes.Node, oldIndex int) (*nodes.Node, []moveSelectionFlag) {
	if moved == nil || oldParent == nil {
		return nil, nil
	}
	var replacement *nodes.Node
	for prev := moved.PrevSibling(); prev != nil; prev = prev.PrevSibling() {
		if t := firstTextDescendant(prev); t != nil {
			replacement = t
			break
		}
	}
	if replacement == nil {
		for next := moved.NextSibling(); next != nil; next = next.NextSibling() {
			if t := firstTextDescendant(next); t != nil {
				replacement = t
				break
			}
		}
	}
	if replacement == nil {
		replacement = firstTextDescendant(oldParent)
	}
	if replacement == nil {
		return nil, nil
	}
	js.mu.Lock()
	ranges := make([]*goja.Object, len(js.activeRanges))
	copy(ranges, js.activeRanges)
	js.mu.Unlock()
	var flags []moveSelectionFlag
	for _, r := range ranges {
		if m := r.Get("__isSelectionRange"); m == nil || goja.IsUndefined(m) || !m.ToBoolean() {
			continue
		}
		startC := js.unwrapNode(r.Get("__startContainer"))
		endC := js.unwrapNode(r.Get("__endContainer"))
		startOff := int(r.Get("__startOffset").ToInteger())
		endOff := int(r.Get("__endOffset").ToInteger())
		startIn := (startC != nil && js.isDescendantOrSelf(startC, moved)) || (startC == oldParent && oldIndex >= 0 && startOff == oldIndex)
		endIn := (endC != nil && js.isDescendantOrSelf(endC, moved)) || (endC == oldParent && oldIndex >= 0 && endOff == oldIndex)
		if startIn || endIn {
			flags = append(flags, moveSelectionFlag{r: r, start: startIn, end: endIn})
		}
	}
	return replacement, flags
}

func (js *JS) applyMoveSelection(flags []moveSelectionFlag, replacement, moved *nodes.Node) {
	if replacement == nil {
		return
	}
	nodeVal := js.wrapNode(replacement)
	for _, f := range flags {
		if f.start {
			f.r.Set("__startContainer", nodeVal)
			f.r.Set("__startOffset", 0)
		}
		if f.end {
			f.r.Set("__endContainer", nodeVal)
			f.r.Set("__endOffset", 0)
		}
		startC := js.unwrapNode(f.r.Get("__startContainer"))
		endC := js.unwrapNode(f.r.Get("__endContainer"))
		startOff := int(f.r.Get("__startOffset").ToInteger())
		endOff := int(f.r.Get("__endOffset").ToInteger())
		collapse := startC != nil && endC != nil && compareBoundaryPoint(startC, startOff, endC, endOff) > 0
		if !collapse && f.end && !f.start && moved != nil && startC != nil {
			if moved.ParentNode() == startC || compareBoundaryPoint(moved, 0, startC, startOff) < 0 {
				collapse = true
			}
		}
		if collapse {
			f.r.Set("__startContainer", f.r.Get("__endContainer"))
			f.r.Set("__startOffset", endOff)
		}
	}
}

// normalizeSelectionRanges collapses inverted selection ranges onto their
// later boundary, matching the selection range normalisation step.
func (js *JS) normalizeSelectionRanges() {
	js.mu.Lock()
	ranges := make([]*goja.Object, len(js.activeRanges))
	copy(ranges, js.activeRanges)
	js.mu.Unlock()
	for _, r := range ranges {
		if m := r.Get("__isSelectionRange"); m == nil || goja.IsUndefined(m) || !m.ToBoolean() {
			continue
		}
		startC := js.unwrapNode(r.Get("__startContainer"))
		endC := js.unwrapNode(r.Get("__endContainer"))
		if startC == nil || endC == nil {
			continue
		}
		startOff := int(r.Get("__startOffset").ToInteger())
		endOff := int(r.Get("__endOffset").ToInteger())
		if compareBoundaryPoint(startC, startOff, endC, endOff) > 0 {
			r.Set("__endContainer", r.Get("__startContainer"))
			r.Set("__endOffset", startOff)
		}
	}
}

// nodeInSelectionDocument reports whether x belongs to the document that owns
// the selection (shadow trees included, other documents excluded).
func (js *JS) nodeInSelectionDocument(x *nodes.Node) bool {
	rootOf := func(v *nodes.Node) *nodes.Node {
		for v.ParentNode() != nil {
			v = v.ParentNode()
		}
		return v
	}
	r := rootOf(x)
	for r != nil {
		if r == js.Root {
			return true
		}
		if r.IsShadowRoot() && r.ShadowHost != nil {
			r = rootOf(r.ShadowHost)
			continue
		}
		return false
	}
	return false
}
