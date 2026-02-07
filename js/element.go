package js

import (
	"strings"

	"github.com/dop251/goja"
	"github.com/psilva261/mycel/nodes"
	"golang.org/x/net/html"
)

func (js *JS) initElementPrototype(createProto func(string, *goja.Object) *goja.Object) {
	vm := js.Runtime
	elementProto := createProto("Element", js.protos["Node"])

	elementProto.DefineAccessorProperty("tagName",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n != nil {
				return vm.ToValue(strings.ToUpper(n.Data()))
			}
			return goja.Null()
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	elementProto.DefineAccessorProperty("nodeName",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n != nil {
				return vm.ToValue(strings.ToUpper(n.Data()))
			}
			return goja.Null()
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	elementProto.Set("removeAttribute", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil {
			panic(vm.NewTypeError("Value of 'this' is not an Element"))
		}
		name := call.Argument(0).String()
		n.RemoveAttribute(name)
		return goja.Undefined()
	})

	elementProto.Set("hasAttribute", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil {
			panic(vm.NewTypeError("Value of 'this' is not an Element"))
		}
		name := call.Argument(0).String()
		return vm.ToValue(n.HasAttr(name))
	})

	elementProto.Set("focus", func(call goja.FunctionCall) goja.Value { return goja.Undefined() })
	elementProto.Set("blur", func(call goja.FunctionCall) goja.Value { return goja.Undefined() })

	elementProto.Set("setAttribute", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil {
			panic(vm.NewTypeError("Value of 'this' is not an Element"))
		}
		name := call.Argument(0).String()
		val := call.Argument(1).String()
		n.SetAttr(name, val)
		return goja.Undefined()
	})

	elementProto.Set("getAttribute", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil {
			panic(vm.NewTypeError("Value of 'this' is not an Element"))
		}
		name := call.Argument(0).String()
		if n.HasAttr(name) {
			return vm.ToValue(n.Attr(name))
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
			val := call.Argument(0).String()
			n.SetInnerHTML(val)
			return goja.Undefined()
		}),
		goja.FLAG_TRUE, goja.FLAG_TRUE)

	elementProto.Set("getElementsByTagName", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil {
			panic(vm.NewTypeError("Value of 'this' is not an Element"))
		}
		tag := call.Argument(0).String()
		return js.wrapLiveHTMLCollection(n, func(c *nodes.Node) bool {
			if tag == "*" {
				return c.Type() == html.ElementNode
			}
			return c.Type() == html.ElementNode && strings.EqualFold(c.DomSubtree.Data, tag)
		}, true)
	})

	elementProto.Set("querySelector", func(call goja.FunctionCall) goja.Value {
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

	elementProto.Set("querySelectorAll", func(call goja.FunctionCall) goja.Value {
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

	matches := func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil {
			return vm.ToValue(false)
		}
		selStr := call.Argument(0).String()
		match, err := n.Matches(selStr)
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
				if match, _ := curr.Matches(sel); match {
					return js.wrapNode(curr)
				}
			}
		}
		return goja.Null()
	})

	elementProto.Set("append", func(call goja.FunctionCall) goja.Value {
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

	elementProto.Set("prepend", func(call goja.FunctionCall) goja.Value {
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

	elementProto.Set("remove", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n != nil {
			n.Remove()
		}
		return goja.Undefined()
	})

	elementProto.Set("before", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil || n.ParentNode() == nil {
			return goja.Undefined()
		}
		parent := n.ParentNode()
		for _, arg := range call.Arguments {
			if node := js.unwrapNode(arg); node != nil {
				parent.InsertBefore(node, n)
			} else {
				txt := &nodes.Node{DomSubtree: &html.Node{Type: html.TextNode, Data: arg.String()}, Text: arg.String(), Wrappable: true}
				parent.InsertBefore(txt, n)
			}
		}
		return goja.Undefined()
	})

	elementProto.Set("after", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil || n.ParentNode() == nil {
			return goja.Undefined()
		}
		parent := n.ParentNode()
		next := n.NextSibling()
		for _, arg := range call.Arguments {
			var newNode *nodes.Node
			if node := js.unwrapNode(arg); node != nil {
				newNode = node
			} else {
				newNode = &nodes.Node{DomSubtree: &html.Node{Type: html.TextNode, Data: arg.String()}, Text: arg.String(), Wrappable: true}
			}
			if next == nil {
				parent.AppendChild(newNode)
			} else {
				parent.InsertBefore(newNode, next)
			}
		}
		return goja.Undefined()
	})

	elementProto.Set("replaceWith", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil || n.ParentNode() == nil {
			return goja.Undefined()
		}
		parent := n.ParentNode()
		for _, arg := range call.Arguments {
			if node := js.unwrapNode(arg); node != nil {
				parent.InsertBefore(node, n)
			} else {
				txt := &nodes.Node{DomSubtree: &html.Node{Type: html.TextNode, Data: arg.String()}, Text: arg.String(), Wrappable: true}
				parent.InsertBefore(txt, n)
			}
		}
		n.Remove()
		return goja.Undefined()
	})

	elementProto.Set("click", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil {
			return goja.Undefined()
		}
		// Dispatch 'click' event
		eventCtor, _ := goja.AssertConstructor(vm.Get("MouseEvent"))
		ev, _ := eventCtor(nil, vm.ToValue("click"), vm.ToValue(map[string]any{"bubbles": true, "cancelable": true}))
		js.dispatchEvent(goja.FunctionCall{This: call.This, Arguments: []goja.Value{ev}})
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
			return vm.ToValue(n.InnerText())
		}),
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n == nil {
				return goja.Undefined()
			}
			n.SetInnerText(call.Argument(0).String())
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
			s := js.wrapCSSStyleDeclaration(n)
			this.Set("__style", s)
			return s
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	htmlElementProto.DefineAccessorProperty("classList",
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
			this.Set("__classList", dtl)
			return dtl
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	// Specific elements (HTMLLinkElement etc) setup can go here or in sub-function
	htmlElements := []string{
		"HTMLHtmlElement", "HTMLHeadElement", "HTMLTitleElement", "HTMLMetaElement",
		"HTMLLinkElement", "HTMLStyleElement", "HTMLBodyElement", "HTMLHeadingElement",
		"HTMLParagraphElement", "HTMLHRElement", "HTMLPreElement", "HTMLQuoteElement",
		"HTMLOListElement", "HTMLUListElement", "HTMLLIElement", "HTMLDListElement",
		"HTMLDivElement", "HTMLAnchorElement", "HTMLDataElement", "HTMLTimeElement",
		"HTMLSpanElement", "HTMLBRElement", "HTMLModElement", "HTMLImageElement",
		"HTMLIFrameElement", "HTMLEmbedElement", "HTMLObjectElement", "HTMLParamElement",
		"HTMLVideoElement", "HTMLAudioElement", "HTMLSourceElement", "HTMLTrackElement",
		"HTMLMapElement", "HTMLAreaElement", "HTMLTableElement", "HTMLTableCaptionElement",
		"HTMLTableColElement", "HTMLTableSectionElement", "HTMLTableRowElement",
		"HTMLTableCellElement", "HTMLTableDataCellElement", "HTMLTableHeaderCellElement",
		"HTMLFormElement", "HTMLLabelElement", "HTMLInputElement", "HTMLButtonElement",
		"HTMLSelectElement", "HTMLDataListElement", "HTMLOptGroupElement", "HTMLOptionElement",
		"HTMLTextAreaElement", "HTMLKeygenElement", "HTMLOutputElement", "HTMLProgressElement",
		"HTMLMeterElement", "HTMLFieldSetElement", "HTMLLegendElement", "HTMLDetailsElement",
		"HTMLMenuElement", "HTMLMenuItemElement", "HTMLDialogElement", "HTMLScriptElement",
		"HTMLTemplateElement", "HTMLCanvasElement", "HTMLUnknownElement",
	}
	for _, e := range htmlElements {
		proto := createProto(e, htmlElementProto)
		_ = proto
	}

	onHandlers := []string{
		"animationstart", "animationend", "animationiteration",
		"webkitanimationstart", "webkitanimationend", "webkitanimationiteration",
		"transitionrun", "transitionstart", "transitionend", "transitioncancel",
		"webkittransitionend",
		"click", "load", "error", "focus", "blur", "change", "input", "submit",
	}
	for _, name := range onHandlers {
		js.DefineEventHandler(htmlElementProto, name)
	}

	styleProto := js.protos["HTMLStyleElement"]
	styleProto.DefineAccessorProperty("sheet",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			this := call.This.ToObject(vm)
			if cached := this.Get("__sheet"); cached != nil && !goja.IsUndefined(cached) {
				return cached
			}
			sheet := js.wrapCSSStyleSheet(nil)
			this.Set("__sheet", sheet)
			return sheet
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)
}
