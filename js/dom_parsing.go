package js

import (
	"strings"

	"github.com/dop251/goja"
	"github.com/psilva261/mycel/nodes"
	"github.com/psilva261/mycel/style"
	"golang.org/x/net/html"
)

func (js *JS) initDOMParsingPrototypes(createProto func(string, *goja.Object) *goja.Object) {
	js.initDOMParserPrototype(createProto)
	js.initXMLSerializerPrototype(createProto)
}

func (js *JS) initDOMParserPrototype(createProto func(string, *goja.Object) *goja.Object) {
	vm := js.Runtime
	proto := createProto("DOMParser", nil)

	proto.Set("parseFromString", func(call goja.FunctionCall) goja.Value {
		str := call.Argument(0).String()
		mimeType := strings.ToLower(call.Argument(1).String())

		var n *nodes.Node
		var err error

		switch mimeType {
		case "text/html":
			doc, _ := html.ParseWithOptions(
				strings.NewReader(str),
				html.ParseOptionEnableScripting(false),
			)
			n = nodes.NewNodeTree(doc, style.Map{}, make(map[*html.Node]style.Map), nil)
		case "text/xml", "application/xml", "application/xhtml+xml", "image/svg+xml":
			n, err = nodes.ParseXML(str)
			if err != nil {
				n = js.newParserErrorDocument(err.Error())
			}
		default:
			panic(vm.NewTypeError("DOMParser.parseFromString: invalid MIME type"))
		}

		if n == nil {
			return goja.Null()
		}

		n.IsSecondary = true
		wrapped := js.wrapNode(n).ToObject(vm)
		wrapped.Set("__contentType", mimeType)
		wrapped.Set("__characterSet", "UTF-8")
		wrapped.Set("__readyState", "complete")
		wrapped.Set("characterSet", "UTF-8")
		wrapped.Set("charset", "UTF-8")
		wrapped.Set("inputEncoding", "UTF-8")
		if mimeType == "text/html" {
			if proto := js.protos["HTMLDocument"]; proto != nil {
				wrapped.SetPrototype(proto)
			}
			wrapped.Set("__compatMode", js.compatModeForDocument(n, mimeType))
		}
		return wrapped
	})
}

func (js *JS) newParserErrorDocument(msg string) *nodes.Node {
	doc := &nodes.Node{
		DomSubtree:  &html.Node{Type: html.DocumentNode},
		Wrappable:   true,
		IsSecondary: true,
	}
	pe := &nodes.Node{
		DomSubtree: &html.Node{
			Type:      html.ElementNode,
			Data:      "parsererror",
			Namespace: "http://www.mozilla.org/newlayout/xml/parsererror.xml",
		},
		Wrappable: true,
		Owner:     doc,
	}
	pe.AppendChild(&nodes.Node{
		DomSubtree: &html.Node{Type: html.TextNode, Data: msg},
		Text:       msg,
		Wrappable:  true,
		Owner:      doc,
	})
	doc.AppendChild(pe)
	return doc
}

func (js *JS) initXMLSerializerPrototype(createProto func(string, *goja.Object) *goja.Object) {
	// vm := js.Runtime
	proto := createProto("XMLSerializer", nil)

	proto.Set("serializeToString", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.Argument(0))
		if n == nil {
			return js.Runtime.ToValue("")
		}
		return js.Runtime.ToValue(n.OutputXML())
	})
}
