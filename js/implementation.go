package js

import (
	"strings"

	"github.com/dop251/goja"
	"github.com/psilva261/mycel/nodes"
	"github.com/psilva261/mycel/style"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

func (js *JS) initDOMImplementationPrototype(createProto func(string, *goja.Object) *goja.Object) {
	vm := js.Runtime
	proto := createProto("DOMImplementation", nil)
	js.protos["DOMImplementation"] = proto

	proto.Set("createDocument", func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) < 2 {
			panic(vm.NewTypeError("Failed to execute 'createDocument' on 'DOMImplementation': 2 arguments required"))
		}
		nsVal := call.Argument(0)
		ns := ""
		if !goja.IsNull(nsVal) && !goja.IsUndefined(nsVal) {
			ns = nsVal.String()
		}

		qnameVal := call.Argument(1)
		qname := ""
		if !goja.IsNull(qnameVal) {
			qname = qnameVal.String()
		}

		doctypeVal := call.Argument(2)
		var doctypeNode *nodes.Node
		if len(call.Arguments) >= 3 && !goja.IsNull(doctypeVal) && !goja.IsUndefined(doctypeVal) {
			doctypeNode = js.unwrapNode(doctypeVal)
			if doctypeNode == nil || doctypeNode.Type() != html.DoctypeNode {
				panic(vm.NewTypeError("The doctype argument must be a DocumentType"))
			}
		}

		docNode := &nodes.Node{
			DomSubtree: &html.Node{
				Type: html.DocumentNode,
			},
			Wrappable:     true,
			IsXMLDocument: true,
		}
		docNode.Listener = js

		var el *nodes.Node
		if qname != "" {
			normalizedNs, prefix, localName := js.validateAndExtractNamespaceAndQName(ns, qname, false)
			_ = prefix
			el = &nodes.Node{
				DomSubtree: &html.Node{
					Type:      html.ElementNode,
					Data:      qname,
					Namespace: normalizedNs,
					DataAtom:  atom.Lookup([]byte(strings.ToLower(localName))),
				},
				Wrappable: true,
			}
		}

		if doctypeNode != nil {
			docNode.AppendChild(doctypeNode)
		}

		if el != nil {
			el.Owner = docNode
			docNode.AppendChild(el)
		}

		doc := js.wrapNode(docNode).ToObject(vm)
		doc.Set("__isSecondaryDocument", true)
		ct := "application/xml"
		switch ns {
		case "http://www.w3.org/1999/xhtml":
			ct = "application/xhtml+xml"
		case "http://www.w3.org/2000/svg":
			ct = "image/svg+xml"
		}
		doc.Set("__contentType", ct)
		docNode.IsSecondary = true
		return doc
	})

	proto.Set("createHTMLDocument", func(call goja.FunctionCall) goja.Value {
		h := `<!DOCTYPE html><html><head></head><body></body></html>`
		doc, _ := html.Parse(strings.NewReader(h))
		n := nodes.NewNodeTree(doc, style.Map{}, make(map[*html.Node]style.Map), nil)
		n.IsSecondary = true
		n.Listener = js
		n.SetOwner(n)

		if arg := call.Argument(0); !goja.IsUndefined(arg) {
			title := arg.String()
			var head *nodes.Node
			for _, c := range n.Children {
				if c.Type() == html.ElementNode && strings.EqualFold(c.Data(), "html") {
					for _, hc := range c.Children {
						if hc.Type() == html.ElementNode && strings.EqualFold(hc.Data(), "head") {
							head = hc
						}
					}
				}
			}
			if head != nil {
				titleEl := &nodes.Node{
					DomSubtree: &html.Node{Type: html.ElementNode, Data: "title", Namespace: "http://www.w3.org/1999/xhtml"},
					Wrappable:  true,
					Owner:      n,
				}
				textNode := &nodes.Node{
					DomSubtree: &html.Node{Type: html.TextNode, Data: title},
					Text:       title,
					Wrappable:  true,
					Owner:      n,
				}
				titleEl.AppendChild(textNode)
				head.AppendChild(titleEl)
			}
		}

		wrapped := js.wrapNode(n).ToObject(vm)
		wrapped.Set("__isSecondaryDocument", true)
		wrapped.Set("__contentType", "text/html")
		return wrapped
	})

	proto.Set("hasFeature", func(call goja.FunctionCall) goja.Value {
		return vm.ToValue(true)
	})

	proto.Set("createDocumentType", func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) < 3 {
			panic(vm.NewTypeError("Failed to execute 'createDocumentType' on 'DOMImplementation': 3 arguments required"))
		}
		qualifiedName := call.Argument(0).String()
		publicId := call.Argument(1).String()
		systemId := call.Argument(2).String()

		if !js.isValidDoctypeName(qualifiedName) {
			js.throwDOMException("InvalidCharacterError", "Invalid doctype name")
		}

		var ownerDoc *nodes.Node
		if thisObj, ok := call.This.(*goja.Object); ok {
			if v := thisObj.Get("__document"); v != nil && !goja.IsUndefined(v) && !goja.IsNull(v) {
				if dn, ok := v.Export().(*nodes.Node); ok {
					ownerDoc = dn
				}
			}
		}
		n := &nodes.Node{
			DomSubtree: &html.Node{
				Type: html.DoctypeNode,
				Data: qualifiedName,
			},
			PublicID:  publicId,
			SystemID:  systemId,
			Wrappable: true,
			Owner:     ownerDoc,
		}
		n.DomSubtree.Attr = []html.Attribute{
			{Key: "public", Val: publicId},
			{Key: "system", Val: systemId},
		}
		return js.wrapNode(n)
	})
}
