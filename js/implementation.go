package js

import (
	"strings"

	"github.com/dop251/goja"
	"github.com/psilva261/mycel/nodes"
	"github.com/psilva261/mycel/style"
	"golang.org/x/net/html"
)

func (js *JS) initDOMImplementationPrototype(createProto func(string, *goja.Object) *goja.Object) {
	vm := js.Runtime
	proto := createProto("DOMImplementation", nil)
	js.protos["DOMImplementation"] = proto

	proto.Set("createDocument", func(call goja.FunctionCall) goja.Value {
		namespace := call.Argument(0).String()
		qualifiedName := call.Argument(1).String()
		// doctype := call.Argument(2) // TODO: support doctype insertion

		n := &nodes.Node{
			DomSubtree: &html.Node{
				Type: html.DocumentNode,
			},
			Wrappable: true,
		}
		if qualifiedName != "" && qualifiedName != "null" {
			el := &nodes.Node{
				DomSubtree: &html.Node{
					Type:      html.ElementNode,
					Data:      qualifiedName,
					Namespace: namespace,
				},
				Wrappable: true,
				Owner:     n,
			}
			n.AppendChild(el)
		}
		doc := js.wrapNode(n).ToObject(vm)
		doc.Set("__isSecondaryDocument", true)
		n.IsSecondary = true
		return doc
	})

	proto.Set("createHTMLDocument", func(call goja.FunctionCall) goja.Value {
		title := ""
		if !goja.IsUndefined(call.Argument(0)) {
			title = call.Argument(0).String()
		}

		h := `<!DOCTYPE html><html><head><title>` + title + `</title></head><body></body></html>`
		doc, _ := html.Parse(strings.NewReader(h))
		n := nodes.NewNodeTree(doc, style.Map{}, make(map[*html.Node]style.Map), nil)
		n.IsSecondary = true

		wrapped := js.wrapNode(n).ToObject(vm)
		wrapped.Set("__isSecondaryDocument", true)
		return wrapped
	})

	proto.Set("hasFeature", func(call goja.FunctionCall) goja.Value {
		return vm.ToValue(true)
	})

	proto.Set("createDocumentType", func(call goja.FunctionCall) goja.Value {
		qualifiedName := call.Argument(0).String()
		publicId := call.Argument(1).String()
		systemId := call.Argument(2).String()

		n := &nodes.Node{
			DomSubtree: &html.Node{
				Type: html.DoctypeNode,
				Data: qualifiedName,
			},
			Wrappable: true,
		}
		n.DomSubtree.Attr = []html.Attribute{
			{Key: "public", Val: publicId},
			{Key: "system", Val: systemId},
		}
		return js.wrapNode(n)
	})
}
