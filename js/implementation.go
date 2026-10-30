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
		doc.Set("__contentType", "application/xml")
		docNode.IsSecondary = true
		return doc
	})

	proto.Set("createHTMLDocument", func(call goja.FunctionCall) goja.Value {
		h := `<!DOCTYPE html><html><head></head><body></body></html>`
		if arg := call.Argument(0); !goja.IsUndefined(arg) {
			h = `<!DOCTYPE html><html><head><title>` + arg.String() + `</title></head><body></body></html>`
		}
		doc, _ := html.Parse(strings.NewReader(h))
		n := nodes.NewNodeTree(doc, style.Map{}, make(map[*html.Node]style.Map), nil)
		n.IsSecondary = true
		n.Listener = js

		wrapped := js.wrapNode(n).ToObject(vm)
		wrapped.Set("__isSecondaryDocument", true)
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

		n := &nodes.Node{
			DomSubtree: &html.Node{
				Type: html.DoctypeNode,
				Data: qualifiedName,
			},
			PublicID:  publicId,
			SystemID:  systemId,
			Wrappable: true,
		}
		n.DomSubtree.Attr = []html.Attribute{
			{Key: "public", Val: publicId},
			{Key: "system", Val: systemId},
		}
		return js.wrapNode(n)
	})
}
