package js

import (
	"fmt"
	"regexp"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"time"

	"unicode/utf16"

	"github.com/dop251/goja"
	"github.com/evanw/esbuild/pkg/api"
	"github.com/psilva261/mycel"
	log "github.com/psilva261/mycel/logger"
	"github.com/psilva261/mycel/nodes"
	"github.com/psilva261/mycel/style"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

var timeout = 60 * time.Second

var (
	instances sync.Map
)

type JS struct {
	Runtime   *goja.Runtime
	Root      *nodes.Node
	Document  *goja.Object
	nodeCache map[*nodes.Node]*goja.Object
	listeners map[*goja.Object]map[string][]goja.Value
	protos    map[string]*goja.Object
}

var unicodeEscapeRegex = regexp.MustCompile(`[\x5c]u\{([a-fA-F0-9]+)\}`)

func fixUnicodeEscapes(code string) string {
	return unicodeEscapeRegex.ReplaceAllStringFunc(code, func(match string) string {
		hex := match[3 : len(match)-1]
		val, err := strconv.ParseUint(hex, 16, 32)
		if err != nil {
			return match
		}
		if val <= 0xFFFF {
			return fmt.Sprintf("\\u%04x", val)
		}
		// Convert to surrogate pairs
		r1, r2 := utf16.EncodeRune(rune(val))
		return fmt.Sprintf("\\u%04x\\u%04x", r1, r2)
	})
}

func transpile(code string) (string, error) {
	code = fixUnicodeEscapes(code)
	res := api.Transform(code, api.TransformOptions{
		Target: api.ES2015,
		Loader: api.LoaderJS,
	})
	if len(res.Errors) > 0 {
		return "", fmt.Errorf("esbuild errors: %v", res.Errors)
	}
	out := string(res.Code)
	out = fixUnicodeEscapes(out)
	return out, nil
}

func (js *JS) call(fn, cmd string, args ...string) (resp string, err error) {
	// Legacy call method, formerly used for sparkle ctl.
	// We'll map 'click' to TriggerClick for compatibility if needed.
	if cmd == "click" && len(args) > 0 {
		resp, _, err = js.TriggerClick(args[0])
		return
	}
	return "", fmt.Errorf("command %s not implemented in goja mode", cmd)
}

// Start with pre-defined scripts
func Start(f mycel.Fetcher, nt *nodes.Node, scripts ...string) (js *JS, resHtm string, changed bool, err error) {
	js = &JS{
		Runtime:   goja.New(),
		Root:      nt,
		nodeCache: make(map[*nodes.Node]*goja.Object),
		listeners: make(map[*goja.Object]map[string][]goja.Value),
		protos:    make(map[string]*goja.Object),
	}

	js.initPrototypes()
	js.setupBridge()

	log.Infof("Start Goja JS Engine")
	instances.Store(js, true)

	for _, s := range scripts {
		es5, terr := transpile(s)
		if terr != nil {
			log.Errorf("transpile error: %v", terr)
			es5 = s // try fallback
		}
		_, err = js.Runtime.RunString(es5)
		if err != nil {
			log.Errorf("js execution error: %v", err)
			err = nil // Continue with next script
		} else {
			changed = true
		}
	}

	if nt != nil {
		resHtm, _ = nt.Serialized()
	}

	return
}

func (js *JS) setupBridge() {
	vm := js.Runtime

	// Minimal console
	console := vm.NewObject()
	console.Set("log", func(call goja.FunctionCall) goja.Value {
		args := make([]interface{}, len(call.Arguments))
		for i, arg := range call.Arguments {
			args[i] = arg.String()
		}
		log.Infof("JS console.log: %v", args...)
		return goja.Undefined()
	})
	vm.Set("console", console)

	// Minimal document
	if js.Root == nil {
		js.Root = &nodes.Node{DomSubtree: &html.Node{Type: html.DocumentNode}, Wrappable: true}
	}
	// Implementation is set up in initPrototypes

	doc := js.wrapNode(js.Root)
	vm.Set("document", doc)
	js.Document = doc

	window := vm.GlobalObject()
	window.Set("document", doc)
	window.Set("window", window)
	window.Set("self", window)
	window.Set("top", window)
	window.Set("parent", window)

	frames := vm.NewObject()
	frames.Set("0", window)
	frames.Set("length", 1)
	window.Set("frames", frames)

	// Global constructors are set up in initPrototypes
	for _, name := range []string{
		"Attr", "DocumentType", "EventTarget", "Node", "Element", "Document",
		"Text", "Comment", "CharacterData", "NodeList", "HTMLCollection",
		"XPathResult", "DOMParser", "XMLSerializer", "HTMLDocument", "XMLDocument",
		"DocumentFragment", "Range",
	} {
		window.Set(name, vm.Get(name))
	}

	window.Set("Event", vm.Get("Event"))
	window.Set("CustomEvent", vm.Get("CustomEvent"))
	window.Set("DOMException", vm.Get("DOMException"))

	// Image constructor backend
	window.Set("__ImageFactory", func(call goja.FunctionCall) goja.Value {
		width := call.Argument(0)
		height := call.Argument(1)

		n := &nodes.Node{
			DomSubtree: &html.Node{
				Type: html.ElementNode,
				Data: "img",
			},
			Wrappable: true,
			// Image images generally don't have children but are elements
		}

		img := js.wrapNode(n)

		if !goja.IsUndefined(width) {
			n.SetAttr("width", width.String())
		}
		if !goja.IsUndefined(height) {
			n.SetAttr("height", height.String())
		}

		return img
	})

	// EventTarget methods on window
	eventTargetProto := js.protos["EventTarget"]
	window.Set("addEventListener", eventTargetProto.Get("addEventListener"))
	window.Set("removeEventListener", eventTargetProto.Get("removeEventListener"))
	window.Set("dispatchEvent", eventTargetProto.Get("dispatchEvent"))

	window.Set("HTMLElement", vm.Get("HTMLElement"))
	for _, name := range []string{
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
	} {
		window.Set(name, vm.Get(name))
	}
	window.Set("MutationObserver", func(call goja.FunctionCall) goja.Value {
		obj := vm.NewObject()
		obj.Set("observe", func(call goja.FunctionCall) goja.Value { return goja.Undefined() })
		obj.Set("disconnect", func(call goja.FunctionCall) goja.Value { return goja.Undefined() })
		return obj
	})

	navigator := vm.NewObject()
	navigator.Set("userAgent", "Mycel/1.0")
	vm.Set("navigator", navigator)

	location := vm.NewObject()
	location.Set("href", "http://localhost/")
	vm.Set("location", location)
	history := vm.NewObject()
	history.Set("pushState", func(call goja.FunctionCall) goja.Value { return goja.Undefined() })
	history.Set("replaceState", func(call goja.FunctionCall) goja.Value { return goja.Undefined() })
	window.Set("history", history)

	vm.Set("setTimeout", func(call goja.FunctionCall) goja.Value {
		if cb, ok := goja.AssertFunction(call.Argument(0)); ok {
			// Immediate execution for now to avoid threading issues in tests
			cb(goja.Undefined())
		}
		return vm.ToValue(1)
	})
	vm.Set("clearTimeout", func(call goja.FunctionCall) goja.Value {
		return goja.Undefined()
	})
	window.Set("setTimeout", vm.Get("setTimeout"))
	window.Set("clearTimeout", vm.Get("clearTimeout"))

	// Minimal jQuery-like $
	vm.Set("$", func(call goja.FunctionCall) goja.Value {
		arg := call.Argument(0)
		if s, ok := arg.Export().(string); ok {
			// Selector
			if s == "document" {
				return doc
			}
			ns, _ := js.Root.Query(s)
			return js.wrapNodeList(ns)
		}
		// If it's a function, run it (like $(document).ready(fn))
		if cb, ok := goja.AssertFunction(arg); ok {
			cb(goja.Undefined())
		}
		return doc // Return doc so .ready() can be called if needed
	})

	// Wrap Image constructor to work with 'new'
	vm.RunString(`
		window.Image = function(w, h) { return __ImageFactory(w, h); };
	`)

	// Ensure $ matches jQuery's expectation for .ready()
	doc.Set("ready", func(call goja.FunctionCall) goja.Value {
		if cb, ok := goja.AssertFunction(call.Argument(0)); ok {
			cb(goja.Undefined())
		}
		return doc
	})
}

func (js *JS) unwrapNode(v goja.Value) *nodes.Node {
	if v == nil || goja.IsNull(v) || goja.IsUndefined(v) {
		return nil
	}
	vm := js.Runtime
	obj := v.ToObject(vm)
	raw := obj.Get("__node")
	if raw == nil || goja.IsUndefined(raw) {
		return nil
	}
	if n, ok := raw.Export().(*nodes.Node); ok {
		return n
	}
	return nil
}

func (js *JS) wrapHTMLCollection(ns []*nodes.Node) *goja.Object {
	vm := js.Runtime
	obj := vm.NewObject()
	obj.SetPrototype(js.protos["HTMLCollection"])

	// Store underlying list
	obj.Set("__collection", ns)

	// Store underlying list
	obj.Set("__collection", ns)

	// Set indexed properties
	for i, n := range ns {
		obj.Set(strconv.Itoa(i), js.wrapNode(n))
	}

	return obj
}

func (js *JS) initPrototypes() {
	vm := js.Runtime

	createProto := func(name string, parent *goja.Object) *goja.Object {
		proto := vm.NewObject()
		if parent != nil {
			proto.SetPrototype(parent)
		}
		js.protos[name] = proto

		helperName := "_create_" + name
		vm.Set(helperName, func(call goja.FunctionCall) goja.Value {
			instance := vm.NewObject()
			instance.SetPrototype(proto)
			return instance
		})

		vm.RunString(fmt.Sprintf("%s = function() { return %s(); };", name, helperName))
		ctor := vm.Get(name).ToObject(vm)
		ctor.Set("prototype", proto)
		proto.Set("constructor", ctor)

		return proto
	}

	eventTargetProto := createProto("EventTarget", nil)
	nodeProto := createProto("Node", eventTargetProto)
	nodeCtor := vm.Get("Node").ToObject(vm)
	nodeCtor.Set("ELEMENT_NODE", 1)
	nodeCtor.Set("ATTRIBUTE_NODE", 2)
	nodeCtor.Set("TEXT_NODE", 3)
	nodeCtor.Set("CDATA_SECTION_NODE", 4)
	nodeCtor.Set("ENTITY_REFERENCE_NODE", 5)
	nodeCtor.Set("ENTITY_NODE", 6)
	nodeCtor.Set("PROCESSING_INSTRUCTION_NODE", 7)
	nodeCtor.Set("COMMENT_NODE", 8)
	nodeCtor.Set("DOCUMENT_NODE", 9)
	nodeCtor.Set("DOCUMENT_TYPE_NODE", 10)
	nodeCtor.Set("DOCUMENT_FRAGMENT_NODE", 11)
	nodeCtor.Set("NOTATION_NODE", 12)
	elementProto := createProto("Element", nodeProto)
	docProto := createProto("Document", nodeProto)
	charDataProto := createProto("CharacterData", nodeProto)
	textProto := createProto("Text", charDataProto)
	commentProto := createProto("Comment", charDataProto)
	docFragProto := createProto("DocumentFragment", nodeProto)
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

	docFragProto.Set("getElementById", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil {
			panic(vm.NewTypeError("Value of 'this' is not a DocumentFragment"))
		}
		id := call.Argument(0).String()
		var found *nodes.Node
		var search func(*nodes.Node)
		search = func(curr *nodes.Node) {
			if found != nil {
				return
			}
			if curr.Type() == html.ElementNode && curr.Attr("id") == id {
				found = curr
				return
			}
			for _, child := range curr.Children {
				search(child)
			}
		}
		search(n)
		if found != nil {
			return js.wrapNode(found)
		}
		return goja.Null()
	})
	_ = createProto("Attr", nodeProto)
	_ = createProto("HTMLDocument", docProto)
	_ = createProto("XMLDocument", docProto)
	_ = createProto("DOMTokenList", nil)

	htmlElementProto := createProto("HTMLElement", elementProto)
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
		_ = createProto(e, htmlElementProto)
	}

	eventProto := createProto("Event", nil)
	_ = createProto("CustomEvent", eventProto)
	_ = createProto("CustomEvent", eventProto)

	errorProto := vm.Get("Error").ToObject(vm).Get("prototype").ToObject(vm)
	js.protos["Error"] = errorProto
	_ = createProto("DOMException", errorProto)

	domExceptionCtor := func(call goja.ConstructorCall) *goja.Object {
		msg := ""
		name := "Error"
		if len(call.Arguments) > 0 {
			msg = call.Argument(0).String()
		}
		if len(call.Arguments) > 1 {
			name = call.Argument(1).String()
		}
		obj := call.This
		obj.SetPrototype(js.protos["DOMException"])
		obj.Set("message", msg)
		obj.Set("name", name)

		// Set numeric code based on name
		codes := map[string]int{
			"IndexSizeError": 1, "INDEX_SIZE_ERR": 1,
			"DOMStringSizeError": 2, "DOMSTRING_SIZE_ERR": 2,
			"HierarchyRequestError": 3, "HIERARCHY_REQUEST_ERR": 3,
			"WrongDocumentError": 4, "WRONG_DOCUMENT_ERR": 4,
			"InvalidCharacterError": 5, "INVALID_CHARACTER_ERR": 5,
			"NoDataAllowedError": 6, "NO_DATA_ALLOWED_ERR": 6,
			"NoModificationAllowedError": 7, "NO_MODIFICATION_ALLOWED_ERR": 7,
			"NotFoundError": 8, "NOT_FOUND_ERR": 8,
			"NotSupportedError": 9, "NOT_SUPPORTED_ERR": 9,
			"InUseAttributeError": 10, "INUSE_ATTRIBUTE_ERR": 10,
			"InvalidStateError": 11, "INVALID_STATE_ERR": 11,
			"SyntaxError": 12, "SYNTAX_ERR": 12,
			"InvalidModificationError": 13, "INVALID_MODIFICATION_ERR": 13,
			"NamespaceError": 14, "NAMESPACE_ERR": 14,
			"InvalidAccessError": 15, "INVALID_ACCESS_ERR": 15,
			"ValidationError": 16, "VALIDATION_ERR": 16,
			"TypeMismatchError": 17, "TYPE_MISMATCH_ERR": 17,
			"SecurityError": 18, "SECURITY_ERR": 18,
			"NetworkError": 19, "NETWORK_ERR": 19,
			"AbortError": 20, "ABORT_ERR": 20,
			"URLMismatchError": 21, "URL_MISMATCH_ERR": 21,
			"QuotaExceededError": 22, "QUOTA_EXCEEDED_ERR": 22,
			"TimeoutError": 23, "TIMEOUT_ERR": 23,
			"InvalidNodeTypeError": 24, "INVALID_NODE_TYPE_ERR": 24,
			"DataCloneError": 25, "DATA_CLONE_ERR": 25,
		}

		canonicalNames := map[string]string{
			"INDEX_SIZE_ERR":              "IndexSizeError",
			"DOMSTRING_SIZE_ERR":          "DOMStringSizeError",
			"HIERARCHY_REQUEST_ERR":       "HierarchyRequestError",
			"WRONG_DOCUMENT_ERR":          "WrongDocumentError",
			"INVALID_CHARACTER_ERR":       "InvalidCharacterError",
			"NO_DATA_ALLOWED_ERR":         "NoDataAllowedError",
			"NO_MODIFICATION_ALLOWED_ERR": "NoModificationAllowedError",
			"NOT_FOUND_ERR":               "NotFoundError",
			"NOT_SUPPORTED_ERR":           "NotSupportedError",
			"INUSE_ATTRIBUTE_ERR":         "InUseAttributeError",
			"INVALID_STATE_ERR":           "InvalidStateError",
			"SYNTAX_ERR":                  "SyntaxError",
			"INVALID_MODIFICATION_ERR":    "InvalidModificationError",
			"NAMESPACE_ERR":               "NamespaceError",
			"INVALID_ACCESS_ERR":          "InvalidAccessError",
			"VALIDATION_ERR":              "ValidationError",
			"TYPE_MISMATCH_ERR":           "TypeMismatchError",
			"SECURITY_ERR":                "SecurityError",
			"NETWORK_ERR":                 "NetworkError",
			"ABORT_ERR":                   "AbortError",
			"URL_MISMATCH_ERR":            "URLMismatchError",
			"QUOTA_EXCEEDED_ERR":          "QuotaExceededError",
			"TIMEOUT_ERR":                 "TimeoutError",
			"INVALID_NODE_TYPE_ERR":       "InvalidNodeTypeError",
			"DATA_CLONE_ERR":              "DataCloneError",
		}
		if cn, ok := canonicalNames[name]; ok {
			obj.Set("name", cn)
			name = cn
		}

		if c, ok := codes[name]; ok {
			obj.Set("code", c)
		} else {
			obj.Set("code", 0)
		}
		log.Infof("DOMException created: name=%q code=%v msg=%q", name, obj.Get("code"), msg)
		return obj
	}
	vm.Set("DOMException", domExceptionCtor)
	domExceptionCtorObj := vm.Get("DOMException").ToObject(vm)
	domExceptionCtorObj.Set("name", "DOMException")
	domExceptionCtorObj.Set("prototype", js.protos["DOMException"])
	js.protos["DOMException"].Set("constructor", domExceptionCtorObj)

	// Standard DOMException constants
	errs := map[string]int{
		"INDEX_SIZE_ERR":              1,
		"DOMSTRING_SIZE_ERR":          2,
		"HIERARCHY_REQUEST_ERR":       3,
		"WRONG_DOCUMENT_ERR":          4,
		"INVALID_CHARACTER_ERR":       5,
		"NO_DATA_ALLOWED_ERR":         6,
		"NO_MODIFICATION_ALLOWED_ERR": 7,
		"NOT_FOUND_ERR":               8,
		"NOT_SUPPORTED_ERR":           9,
		"INUSE_ATTRIBUTE_ERR":         10,
		"INVALID_STATE_ERR":           11,
		"SYNTAX_ERR":                  12,
		"INVALID_MODIFICATION_ERR":    13,
		"NAMESPACE_ERR":               14,
		"INVALID_ACCESS_ERR":          15,
		"VALIDATION_ERR":              16,
		"TYPE_MISMATCH_ERR":           17,
		"SECURITY_ERR":                18,
		"NETWORK_ERR":                 19,
		"ABORT_ERR":                   20,
		"URL_MISMATCH_ERR":            21,
		"QUOTA_EXCEEDED_ERR":          22,
		"TIMEOUT_ERR":                 23,
		"INVALID_NODE_TYPE_ERR":       24,
		"DATA_CLONE_ERR":              25,
	}
	for name, val := range errs {
		domExceptionCtorObj.Set(name, val)
		js.protos["DOMException"].Set(name, val)
	}

	js.protos["DOMException"].Set("toString", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		name := this.Get("name").String()
		msg := this.Get("message").String()
		return vm.ToValue(name + ": " + msg)
	})

	_ = createProto("DOMStringMap", nil)
	_ = createProto("NamedNodeMap", nil)
	_ = createProto("Range", nil)

	// CSSStyleSheet constructor for instanceof checks
	cssStyleSheetCtor := func(call goja.ConstructorCall) *goja.Object {
		return call.This
	}
	vm.Set("CSSStyleSheet", cssStyleSheetCtor)
	cssStyleSheetCtorObj := vm.Get("CSSStyleSheet").ToObject(vm)
	cssStyleSheetProto := vm.NewObject()
	cssStyleSheetCtorObj.Set("prototype", cssStyleSheetProto)
	cssStyleSheetProto.Set("constructor", cssStyleSheetCtorObj)

	// Implementation
	domImplementation := vm.NewObject()

	domImplementation.Set("createDocument", func(call goja.FunctionCall) goja.Value {
		// namespace, qualifiedName, doctype
		// Minimal impl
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
		// Circular reference implementation property
		wrapped.Set("implementation", domImplementation)
		return wrapped
	})

	domImplementation.Set("createHTMLDocument", func(call goja.FunctionCall) goja.Value {
		title := call.Argument(0).String()
		doc := &nodes.Node{
			DomSubtree: &html.Node{Type: html.DocumentNode},
			Wrappable:  true,
		}

		// 1. Doctype
		dt := &nodes.Node{
			DomSubtree: &html.Node{Type: html.DoctypeNode, Data: "html"},
			Wrappable:  true,
		}
		doc.AppendChild(dt)

		// 2. html
		htmlEl := &nodes.Node{
			DomSubtree: &html.Node{Type: html.ElementNode, Data: "html"},
			Wrappable:  true,
		}
		doc.AppendChild(htmlEl)

		// 3. head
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

		// 4. body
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
		// publicId := call.Argument(1).String()
		// systemId := call.Argument(2).String()

		dt := &nodes.Node{
			DomSubtree: &html.Node{Type: html.DoctypeNode, Data: qname},
			Wrappable:  true,
		}
		return js.wrapNode(dt)
	})

	js.protos["DOMImplementation"] = domImplementation

	// Document methods
	// --- Prototype Methods (Consolidated) ---

	docTypeProto := createProto("DocumentType", nodeProto)
	docTypeProto.DefineAccessorProperty("name",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n != nil {
				return vm.ToValue(n.Data())
			}
			return goja.Null()
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)
	docTypeProto.DefineAccessorProperty("publicId",
		vm.ToValue(func(call goja.FunctionCall) goja.Value { return vm.ToValue("") }), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)
	docTypeProto.DefineAccessorProperty("systemId",
		vm.ToValue(func(call goja.FunctionCall) goja.Value { return vm.ToValue("") }), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	docProto.DefineAccessorProperty("implementation",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			if impl, ok := js.protos["DOMImplementation"]; ok && impl != nil {
				return impl
			}
			log.Errorf("DOMImplementation prototype missing!")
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
		var found *nodes.Node
		var search func(*nodes.Node)
		search = func(curr *nodes.Node) {
			if found != nil {
				return
			}
			if curr.Type() == html.ElementNode && curr.Attr("id") == id {
				found = curr
				return
			}
			for _, child := range curr.Children {
				search(child)
			}
		}
		search(n)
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

	// Document collections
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
			// 1. Find head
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
						// Concatenate text children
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
			n := js.unwrapNode(call.This)
			if n == nil || n.Type() != html.DocumentNode {
				return goja.Undefined()
			}
			_ = call.Argument(0).String()

			// Find or create title
			// var head *nodes.Node
			// ... simplified traversal ...
			// If missing, arguably should create. For now, simple update if exists.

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
			// Find style and link[rel=stylesheet]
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

			// Create StyleSheetList with wrapped CSSStyleSheet objects
			styleSheetList := vm.NewObject()
			styleSheetList.Set("length", len(sheets))
			for i, sheet := range sheets {
				styleSheetList.Set(strconv.Itoa(i), js.wrapCSSStyleSheet(sheet))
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
		// Check if this is an XML document (no default namespace)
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
		if name == "event" || name == "events" || name == "htmlevents" {
			ctor = vm.Get("Event")
		} else if name == "customevent" {
			ctor = vm.Get("CustomEvent")
		} else {
			ctor = vm.Get("Event")
		}
		c, ok := goja.AssertConstructor(ctor)
		if !ok {
			return goja.Null()
		}
		ev, _ := c(nil, vm.ToValue(""))
		return ev
	})

	docProto.DefineAccessorProperty("compatMode",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n == nil {
				return goja.Undefined()
			}
			// CSS1Compat if there is a doctype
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
			// Default for main document is window.location
			if call.This.SameAs(js.Document) {
				return vm.Get("location")
			}
			return goja.Null()
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	docProto.Set("createElementNS", func(call goja.FunctionCall) goja.Value {
		// ns := call.Argument(0).String()
		tagName := call.Argument(1).String()
		n := &nodes.Node{DomSubtree: &html.Node{Type: html.ElementNode, Data: tagName, Namespace: call.Argument(0).String()}, Wrappable: true}
		return js.wrapNode(n)
	})
	docProto.Set("createAttributeNS", func(call goja.FunctionCall) goja.Value {
		// Just a stub
		obj := vm.NewObject()
		obj.SetPrototype(js.protos["Attr"])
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
		// Range must be associated with a document.
		// For now we use the global document's body as the context node.
		docNode := js.unwrapNode(js.Document)
		var context *html.Node
		if docNode != nil {
			context = docNode.DomSubtree
			// Find body if possible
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
		// Always provide a valid body context for parsing
		if context == nil || context.Type != html.ElementNode {
			context = &html.Node{
				Type:     html.ElementNode,
				Data:     "body",
				DataAtom: atom.Body,
			}
		}

		nodes_list, err := html.ParseFragment(strings.NewReader(str), context)
		if err != nil {
			log.Infof("ParseFragment error for %q: %v", str, err)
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

	rangeProto.Set("selectNodeContents", func(call goja.FunctionCall) goja.Value {
		return goja.Undefined()
	})
	rangeProto.Set("selectNode", func(call goja.FunctionCall) goja.Value {
		return goja.Undefined()
	})
	rangeProto.Set("setStart", func(call goja.FunctionCall) goja.Value {
		return goja.Undefined()
	})
	rangeProto.Set("setEnd", func(call goja.FunctionCall) goja.Value {
		return goja.Undefined()
	})

	// Add Element getters for dataset and attributes
	elementProto.DefineAccessorProperty("dataset",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n == nil {
				return goja.Undefined()
			}
			return js.wrapDOMStringMap(n)
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	elementProto.DefineAccessorProperty("attributes",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n == nil {
				return goja.Undefined()
			}
			return js.wrapNamedNodeMap(n)
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	elementProto.DefineAccessorProperty("style",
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

	elementProto.DefineAccessorProperty("classList",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			this := call.This.ToObject(vm)
			if cached := this.Get("__classList"); cached != nil && !goja.IsUndefined(cached) {
				return cached
			}

			n := js.unwrapNode(call.This)
			if n == nil {
				return goja.Undefined()
			}

			// Create live DOMTokenList
			dtl := vm.NewObject()
			dtl.SetPrototype(js.protos["DOMTokenList"])

			dtl.DefineAccessorProperty("value",
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					return vm.ToValue(n.Attr("class"))
				}),
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					n.SetAttr("class", call.Argument(0).String())
					return goja.Undefined()
				}),
				goja.FLAG_TRUE, goja.FLAG_TRUE)

			this.Set("__classList", dtl)
			return dtl
		}),
		vm.ToValue(func(call goja.FunctionCall) goja.Value { return goja.Undefined() }),
		goja.FLAG_TRUE, goja.FLAG_TRUE)

	// HTMLCollection (already added)
	// HTMLCollection
	htmlCollectionProto := createProto("HTMLCollection", nil)
	vm.Set("HTMLCollection", func(call goja.FunctionCall) goja.Value { return goja.Undefined() })

	initCollection := func(proto *goja.Object, isNodeList bool) {
		proto.Set("item", func(call goja.FunctionCall) goja.Value {
			this := call.This.ToObject(vm)

			// Helper to check validity and get nodes
			getNodes := func() ([]*nodes.Node, bool) {
				if parentVal := this.Get("__parent"); parentVal != nil && !goja.IsUndefined(parentVal) {
					if parent := js.unwrapNode(parentVal); parent != nil {
						var filter func(*nodes.Node) bool
						if val := this.Get("__filter"); val != nil {
							filter, _ = val.Export().(func(*nodes.Node) bool)
						}
						var res []*nodes.Node
						isChildNodes := false
						if val := this.Get("__isChildNodes"); val != nil {
							if b, ok := val.Export().(bool); ok && b {
								isChildNodes = true
							}
						}

						if isChildNodes {
							return parent.Children, true
						}

						// Recursive or non-recursive filter
						recursive := false
						if val := this.Get("__recursive"); val != nil {
							if b, ok := val.Export().(bool); ok && b {
								recursive = true
							}
						}

						if recursive {
							// Implement recursive filtering (e.g. getElementsByTagName)
							var walk func(*nodes.Node)
							walk = func(n *nodes.Node) {
								for _, c := range n.Children {
									if filter == nil || filter(c) {
										res = append(res, c)
									}
									walk(c)
								}
							}
							walk(parent)
						} else {
							for _, c := range parent.Children {
								if filter == nil || filter(c) {
									res = append(res, c)
								}
							}
						}
						return res, true
					}
				}
				if raw := this.Get("__list"); raw != nil && !goja.IsUndefined(raw) {
					if nodesList, ok := raw.Export().([]*nodes.Node); ok {
						return nodesList, true
					}
				}
				if raw := this.Get("__collection"); raw != nil && !goja.IsUndefined(raw) {
					if nodesList, ok := raw.Export().([]*nodes.Node); ok {
						return nodesList, true
					}
				}
				return nil, false
			}

			nodesList, ok := getNodes()
			if !ok {
				panic(vm.NewTypeError("Method invoked on an object that is not a valid collection"))
			}

			idxVal := call.Argument(0).ToInteger()
			if idxVal < 0 {
				return goja.Null()
			}
			idx := int(idxVal)

			if idx >= 0 && idx < len(nodesList) {
				return js.wrapNode(nodesList[idx])
			}
			return goja.Null()
		})

		// Symbol.iterator
		symIterator := vm.Get("Symbol").ToObject(vm).Get("iterator")
		if sym, ok := symIterator.(*goja.Symbol); ok {
			proto.SetSymbol(sym, func(call goja.FunctionCall) goja.Value {
				this := call.This.ToObject(vm)
				idx := 0
				// Create a proper Iterator object
				iter := vm.NewObject()
				iter.Set("next", func(call goja.FunctionCall) goja.Value {
					lenVal := this.Get("length").ToInteger()
					if int64(idx) < lenVal {
						val := this.Get(strconv.Itoa(idx))
						if goja.IsUndefined(val) {
							itemFn, _ := goja.AssertFunction(this.Get("item"))
							val, _ = itemFn(this, vm.ToValue(idx))
						}
						idx++
						obj := vm.NewObject()
						obj.Set("value", val)
						obj.Set("done", false)
						return obj
					}
					obj := vm.NewObject()
					obj.Set("value", goja.Undefined())
					obj.Set("done", true)
					return obj
				})
				return iter
			})
		}

		// Define length accessor on prototype
		proto.DefineAccessorProperty("length", vm.ToValue(func(call goja.FunctionCall) goja.Value {
			this := call.This.ToObject(vm)
			if call.This == nil {
				log.Errorf("length: call.This is nil")
			} else if this == nil {
				log.Errorf("length: this (ToObject) is nil for %v (type %T)", call.This, call.This)
			}

			// Helper to get nodes (duplicated for now)
			getNodes := func() ([]*nodes.Node, bool) {
				if parentVal := this.Get("__parent"); parentVal != nil && !goja.IsUndefined(parentVal) {
					if parent := js.unwrapNode(parentVal); parent != nil {
						var filter func(*nodes.Node) bool
						if val := this.Get("__filter"); val != nil {
							filter, _ = val.Export().(func(*nodes.Node) bool)
						}
						var res []*nodes.Node
						isChildNodes := false
						if val := this.Get("__isChildNodes"); val != nil {
							if b, ok := val.Export().(bool); ok && b {
								isChildNodes = true
							}
						}
						if isChildNodes {
							return parent.Children, true
						}
						recursive := false
						if val := this.Get("__recursive"); val != nil {
							if b, ok := val.Export().(bool); ok && b {
								recursive = true
							}
						}
						if recursive {
							var walk func(*nodes.Node)
							walk = func(n *nodes.Node) {
								for _, c := range n.Children {
									if filter == nil || filter(c) {
										res = append(res, c)
									}
									walk(c)
								}
							}
							walk(parent)
						} else {
							for _, c := range parent.Children {
								if filter == nil || filter(c) {
									res = append(res, c)
								}
							}
						}
						return res, true
					}
				}
				if raw := this.Get("__list"); raw != nil && !goja.IsUndefined(raw) {
					if nodesList, ok := raw.Export().([]*nodes.Node); ok {
						return nodesList, true
					}
				}
				if raw := this.Get("__collection"); raw != nil && !goja.IsUndefined(raw) {
					if nodesList, ok := raw.Export().([]*nodes.Node); ok {
						return nodesList, true
					}
				}
				return nil, false
			}

			nodesList, ok := getNodes()
			if !ok {
				panic(vm.NewTypeError("Method invoked on an object that is not a valid collection"))
			}
			return vm.ToValue(len(nodesList))
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

		// Static vs Live collection setup
		if isNodeList {
			// NodeList specific setup
		} else {
			// HTMLCollection specific setup
		}
	}

	initCollection(htmlCollectionProto, false)
	htmlCollectionProto.Set("namedItem", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		name := call.Argument(0).String()
		if name == "" {
			return goja.Null()
		}

		getNodes := func() ([]*nodes.Node, bool) {
			if parentVal := this.Get("__parent"); parentVal != nil && !goja.IsUndefined(parentVal) {
				// Re-use logic from item() - we need a helper for this
				// For now, just implement it locally
				if parent := js.unwrapNode(parentVal); parent != nil {
					var filter func(*nodes.Node) bool
					if val := this.Get("__filter"); val != nil {
						filter, _ = val.Export().(func(*nodes.Node) bool)
					}
					recursive := false
					if val := this.Get("__recursive"); val != nil {
						if b, ok := val.Export().(bool); ok && b {
							recursive = true
						}
					}
					var res []*nodes.Node
					if recursive {
						var walk func(*nodes.Node)
						walk = func(n *nodes.Node) {
							for _, c := range n.Children {
								if filter == nil || filter(c) {
									res = append(res, c)
								}
								walk(c)
							}
						}
						walk(parent)
					} else {
						for _, c := range parent.Children {
							if filter == nil || filter(c) {
								res = append(res, c)
							}
						}
					}
					return res, true
				}
			}
			if raw := this.Get("__collection"); raw != nil && !goja.IsUndefined(raw) {
				if nodesList, ok := raw.Export().([]*nodes.Node); ok {
					return nodesList, true
				}
			}
			return nil, false
		}

		nodesList, ok := getNodes()
		if !ok {
			panic(vm.NewTypeError("Method invoked on an object that is not a valid HTMLCollection"))
		}
		for _, n := range nodesList {
			if n.Attr("id") == name {
				return js.wrapNode(n)
			}
		}
		for _, n := range nodesList {
			if n.Attr("name") == name {
				return js.wrapNode(n)
			}
		}
		return goja.Null()
	})

	// Event Constructors
	eventProto = js.protos["Event"]

	// Constants
	const (
		NONE            = 0
		CAPTURING_PHASE = 1
		AT_TARGET       = 2
		BUBBLING_PHASE  = 3
	)

	addConstants := func(obj *goja.Object) {
		obj.Set("NONE", NONE)
		obj.Set("CAPTURING_PHASE", CAPTURING_PHASE)
		obj.Set("AT_TARGET", AT_TARGET)
		obj.Set("BUBBLING_PHASE", BUBBLING_PHASE)
	}
	addConstants(eventProto)

	eventProto.Set("preventDefault", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		if this.Get("cancelable").ToBoolean() {
			this.Set("defaultPrevented", true)
		}
		return goja.Undefined()
	})
	eventProto.Set("stopPropagation", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		this.Set("__propagationStopped", true)
		return goja.Undefined()
	})
	eventProto.Set("stopImmediatePropagation", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		this.Set("__immediatePropagationStopped", true)
		this.Set("__propagationStopped", true)
		return goja.Undefined()
	})
	eventProto.Set("initEvent", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		this.Set("type", call.Argument(0))
		this.Set("bubbles", call.Argument(1))
		this.Set("cancelable", call.Argument(2))
		return goja.Undefined()
	})
	eventProto.Set("preventDefault", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		this.Set("defaultPrevented", true)
		return goja.Undefined()
	})
	eventProto.Set("stopPropagation", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		this.Set("__propagationStopped", true)
		return goja.Undefined()
	})
	eventProto.Set("stopImmediatePropagation", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		this.Set("__immediatePropagationStopped", true)
		this.Set("__propagationStopped", true)
		return goja.Undefined()
	})

	vm.Set("_Event_ctor", func(call goja.FunctionCall) goja.Value {
		t := call.Argument(0).String()
		opts := call.Argument(1)

		obj := vm.NewObject()
		obj.SetPrototype(eventProto)
		obj.Set("type", t)
		obj.Set("bubbles", false)
		obj.Set("cancelable", false)
		obj.Set("defaultPrevented", false)
		obj.Set("isTrusted", false)
		obj.Set("timeStamp", 0) // TODO: time
		obj.Set("eventPhase", NONE)

		if !goja.IsUndefined(opts) && !goja.IsNull(opts) {
			o := opts.ToObject(vm)
			if v := o.Get("bubbles"); !goja.IsUndefined(v) {
				obj.Set("bubbles", v.ToBoolean())
			}
			if v := o.Get("cancelable"); !goja.IsUndefined(v) {
				obj.Set("cancelable", v.ToBoolean())
			}
		}

		return obj
	})
	vm.RunString("Event = function(type, opts) { return _Event_ctor(type, opts); }")
	eventCtorObj := vm.Get("Event").ToObject(vm)
	eventCtorObj.Set("prototype", eventProto)
	eventProto.Set("constructor", eventCtorObj)
	addConstants(eventCtorObj)

	customEventProto := js.protos["CustomEvent"]
	vm.Set("_CustomEvent_ctor", func(call goja.FunctionCall) goja.Value {
		t := call.Argument(0).String()
		opts := call.Argument(1)

		obj := vm.NewObject()
		obj.SetPrototype(customEventProto)
		obj.Set("type", t)
		obj.Set("defaultPrevented", false)
		obj.Set("bubbles", false)
		obj.Set("cancelable", false)
		obj.Set("isTrusted", false)
		obj.Set("timeStamp", 0)
		obj.Set("eventPhase", 0)
		obj.Set("detail", goja.Null())

		if !goja.IsUndefined(opts) && !goja.IsNull(opts) {
			o := opts.ToObject(vm)
			if v := o.Get("bubbles"); !goja.IsUndefined(v) {
				obj.Set("bubbles", v.ToBoolean())
			}
			if v := o.Get("cancelable"); !goja.IsUndefined(v) {
				obj.Set("cancelable", v.ToBoolean())
			}
			if v := o.Get("detail"); !goja.IsUndefined(v) {
				obj.Set("detail", v)
			}
		}

		return obj
	})
	vm.RunString("CustomEvent = function(type, opts) { return _CustomEvent_ctor(type, opts); }")
	customEventCtorObj := vm.Get("CustomEvent").ToObject(vm)
	customEventCtorObj.Set("prototype", customEventProto)
	customEventProto.Set("constructor", customEventCtorObj)

	customEventProto.Set("initCustomEvent", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		if len(call.Arguments) < 1 {
			panic(vm.NewTypeError("First parameter to initCustomEvent should be mandatory"))
		}
		this.Set("type", call.Argument(0))
		this.Set("bubbles", call.Argument(1).ToBoolean())
		this.Set("cancelable", call.Argument(2).ToBoolean())

		detail := call.Argument(3)
		if goja.IsUndefined(detail) {
			detail = goja.Null()
		}
		this.Set("detail", detail)
		return goja.Undefined()
	})

	// EventTarget Implementation

	ensureListeners := func(this *goja.Object) map[string][]goja.Value {
		if js == nil {
			log.Errorf("ensureListeners: js is nil")
			return make(map[string][]goja.Value)
		}
		if js.listeners == nil {
			log.Errorf("ensureListeners: js.listeners is nil")
			return make(map[string][]goja.Value)
		}
		l, ok := js.listeners[this]
		if !ok {
			l = make(map[string][]goja.Value)
			js.listeners[this] = l
		}
		return l
	}

	eventTargetProto.Set("addEventListener", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		typeArg := call.Argument(0).String()
		listener := call.Argument(1)

		if listener == nil || goja.IsUndefined(listener) || goja.IsNull(listener) {
			return goja.Undefined()
		}

		listeners := ensureListeners(this)
		list := listeners[typeArg]

		// Check duplicates
		for _, l := range list {
			if l.StrictEquals(listener) {
				return goja.Undefined()
			}
		}

		listeners[typeArg] = append(list, listener)
		return goja.Undefined()
	})

	eventTargetProto.Set("removeEventListener", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		typeArg := call.Argument(0).String()
		listener := call.Argument(1)

		listeners := ensureListeners(this)
		list := listeners[typeArg]

		newList := make([]goja.Value, 0, len(list))
		changed := false
		for _, l := range list {
			if !l.StrictEquals(listener) {
				newList = append(newList, l)
			} else {
				changed = true
			}
		}

		if changed {
			listeners[typeArg] = newList
		}
		return goja.Undefined()
	})

	eventTargetProto.Set("dispatchEvent", func(call goja.FunctionCall) goja.Value {
		defer func() {
			if r := recover(); r != nil {
				log.Errorf("PANIC in dispatchEvent: %v\nStack: %s", r, debug.Stack())
			}
		}()
		this := call.This.ToObject(vm)
		arg := call.Argument(0)
		if goja.IsUndefined(arg) || goja.IsNull(arg) {
			return goja.Undefined()
		}
		event := arg.ToObject(vm)
		if event == nil {
			return goja.Undefined()
		}

		eventType := event.Get("type").String()
		bubbles := event.Get("bubbles").ToBoolean()

		event.Set("target", this)

		// 1. Build propagation path
		path := []*goja.Object{this}
		if bubbles {
			n := js.unwrapNode(call.This)
			if n != nil {
				for p := n.ParentNode(); p != nil; p = p.ParentNode() {
					path = append(path, js.wrapNode(p))
				}
			}
		}

		// 3. Target & Bubbling Phase
		invoke := func(target *goja.Object) {
			if target == nil || event == nil {
				return
			}

			// Defensive check for propagation stopped
			propStopped := event.Get("__propagationStopped")
			if propStopped != nil && !goja.IsUndefined(propStopped) && !goja.IsNull(propStopped) {
				if propStopped.ToBoolean() {
					return
				}
			}

			event.Set("currentTarget", target)
			listeners := ensureListeners(target)
			list := listeners[eventType]

			safeList := make([]goja.Value, len(list))
			copy(safeList, list)

			for _, l := range safeList {
				if l == nil || goja.IsUndefined(l) || goja.IsNull(l) {
					continue
				}

				immStopped := event.Get("__immediatePropagationStopped")
				if immStopped != nil && !goja.IsUndefined(immStopped) && !goja.IsNull(immStopped) {
					if immStopped.ToBoolean() {
						return
					}
				}

				if fn, ok := goja.AssertFunction(l); ok {
					fn(target, event)
				} else {
					obj := l.ToObject(vm)
					if handle := obj.Get("handleEvent"); handle != nil {
						if fn, ok := goja.AssertFunction(handle); ok {
							fn(obj, event)
						}
					}
				}
			}
		}

		for i, target := range path {
			if event == nil {
				return goja.Undefined()
			}
			if i == 0 {
				event.Set("eventPhase", 2) // AT_TARGET
			} else {
				event.Set("eventPhase", 3) // BUBBLING_PHASE
			}
			invoke(target)

			propStopped := event.Get("__propagationStopped")
			if propStopped != nil && !goja.IsUndefined(propStopped) && !goja.IsNull(propStopped) && propStopped.ToBoolean() {
				break
			}
		}

		dp := event.Get("defaultPrevented")
		if dp == nil || goja.IsUndefined(dp) || goja.IsNull(dp) {
			return vm.ToValue(true)
		}
		return vm.ToValue(!dp.ToBoolean())
	})

	// NodeList (existing)
	nodeListProto := createProto("NodeList", nil)
	initCollection(nodeListProto, true)
	nodeListProto.Set("forEach", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		cb, ok := goja.AssertFunction(call.Argument(0))
		if !ok {
			return goja.Undefined()
		}

		lenVal := int(this.Get("length").ToInteger())
		for i := 0; i < lenVal; i++ {
			val := this.Get(strconv.Itoa(i))
			cb(goja.Undefined(), val, vm.ToValue(i), this)
		}
		return goja.Undefined()
	})

	xpathResultProto := createProto("XPathResult", nil)
	xpathResultCtor := vm.Get("XPathResult").ToObject(vm)
	xpathConstants := map[string]int{
		"ANY_TYPE":                     0,
		"NUMBER_TYPE":                  1,
		"STRING_TYPE":                  2,
		"BOOLEAN_TYPE":                 3,
		"UNORDERED_NODE_ITERATOR_TYPE": 4,
		"ORDERED_NODE_ITERATOR_TYPE":   5,
		"UNORDERED_NODE_SNAPSHOT_TYPE": 6,
		"ORDERED_NODE_SNAPSHOT_TYPE":   7,
		"ANY_UNORDERED_NODE_TYPE":      8,
		"FIRST_ORDERED_NODE_TYPE":      9,
	}
	for k, v := range xpathConstants {
		xpathResultProto.Set(k, v)
		xpathResultCtor.Set(k, v)
	}

	parserProto := createProto("DOMParser", nil)
	parserProto.Set("parseFromString", func(call goja.FunctionCall) goja.Value {
		str := call.Argument(0).String()
		mimeType := call.Argument(1).String()

		validMime := false
		for _, m := range []string{"text/html", "text/xml", "application/xml", "application/xhtml+xml", "image/svg+xml"} {
			if mimeType == m {
				validMime = true
				break
			}
		}
		if !validMime {
			panic(vm.NewTypeError("Invalid MIME type"))
		}

		var n *nodes.Node
		var err error

		if mimeType == "text/html" {
			var h *html.Node
			h, err = html.ParseWithOptions(strings.NewReader(str), html.ParseOptionEnableScripting(false))
			if err == nil {
				n = nodes.NewNodeTree(h, style.Map{}, make(map[*html.Node]style.Map), nil)
			}
		} else {
			n, err = nodes.ParseXML(str)
		}

		if err != nil {
			log.Errorf("DOMParser parse error: %v", err)
			if mimeType != "text/html" {
				// Return parsererror document
				n = &nodes.Node{DomSubtree: &html.Node{Type: html.DocumentNode}, Wrappable: true}
				pe := &nodes.Node{DomSubtree: &html.Node{Type: html.ElementNode, Data: "parsererror", Namespace: "http://www.mozilla.org/newlayout/xml/parsererror.xml"}, Wrappable: true}
				pe.AppendChild(&nodes.Node{DomSubtree: &html.Node{Type: html.TextNode, Data: err.Error()}, Wrappable: true})
				n.AppendChild(pe)
			}
		}
		if n == nil {
			return goja.Null()
		}
		obj := js.wrapNode(n)
		obj.Set("__contentType", mimeType)
		if mimeType != "text/html" {
			obj.Set("__location", goja.Null())
		}
		// Note: We don't set XMLDocument prototype because per spec,
		// parseFromString returns a Document but not an instance of XMLDocument.
		// Only set HTMLDocument for text/html.
		if mimeType == "text/html" {
			obj.SetPrototype(js.protos["HTMLDocument"])
		} else {
			// For XML types, mark as XML document so createElement doesn't add XHTML namespace
			obj.Set("_isXMLDocument", true)
		}
		// For XML types, keep the base Document prototype (already set by wrapNode)
		return obj
	})

	serializerProto := createProto("XMLSerializer", nil)
	serializerProto.Set("serializeToString", func(call goja.FunctionCall) goja.Value {
		log.Infof("serializeToString called with %v", call.Argument(0))
		n := js.unwrapNode(call.Argument(0))
		if n == nil {
			return vm.ToValue("")
		}
		if n.Type() == html.NodeType(11) {
			res := ""
			for _, c := range n.Children {
				res += c.OutputXML()
			}
			return vm.ToValue(res)
		}
		s := n.OutputXML()
		return vm.ToValue(s)
	})

	// DOMImplementation is consolidated below

	// --- Node.prototype ---

	nodeProto.DefineAccessorProperty("parentNode",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n == nil {
				return goja.Undefined()
			}
			if p := n.ParentNode(); p != nil {
				return js.wrapNode(p)
			}
			return goja.Null()
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	nodeProto.DefineAccessorProperty("parentElement",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n == nil {
				return goja.Undefined()
			}
			if p := n.ParentNode(); p != nil && p.Type() == html.ElementNode {
				return js.wrapNode(p)
			}
			return goja.Null()
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	nodeProto.DefineAccessorProperty("childNodes",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n == nil {
				return js.wrapStaticNodeList(nil)
			}
			return js.wrapLiveNodeList(n)
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	nodeProto.DefineAccessorProperty("firstChild",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n == nil {
				return goja.Undefined()
			}
			if c := n.FirstChild(); c != nil {
				return js.wrapNode(c)
			}
			return goja.Null()
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	nodeProto.DefineAccessorProperty("lastChild",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n == nil {
				return goja.Undefined()
			}
			if c := n.LastChild(); c != nil {
				return js.wrapNode(c)
			}
			return goja.Null()
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	nodeProto.DefineAccessorProperty("nextSibling",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n == nil {
				return goja.Undefined()
			}
			if c := n.NextSibling(); c != nil {
				return js.wrapNode(c)
			}
			return goja.Null()
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	nodeProto.DefineAccessorProperty("previousSibling",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n == nil {
				return goja.Undefined()
			}
			if c := n.PrevSibling(); c != nil {
				return js.wrapNode(c)
			}
			return goja.Null()
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	nodeProto.Set("cloneNode", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil {
			panic(vm.NewTypeError("Value of 'this' is not a Node"))
		}
		deep := false
		if len(call.Arguments) > 0 {
			deep = call.Arguments[0].ToBoolean()
		}
		return js.wrapNode(n.Clone(deep))
	})

	nodeProto.Set("isSameNode", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil {
			panic(vm.NewTypeError("Value of 'this' is not a Node"))
		}
		other := js.unwrapNode(call.Argument(0))
		return vm.ToValue(n == other)
	})

	nodeProto.Set("isEqualNode", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil {
			panic(vm.NewTypeError("Value of 'this' is not a Node"))
		}
		other := js.unwrapNode(call.Argument(0))
		if n == other {
			return vm.ToValue(true)
		}
		if other == nil {
			return vm.ToValue(false)
		}
		if n.Type() != other.Type() || n.Data() != other.Data() {
			return vm.ToValue(false)
		}
		if len(n.DomSubtree.Attr) != len(other.DomSubtree.Attr) {
			return vm.ToValue(false)
		}
		// Compare attributes
		if n.Type() == html.ElementNode {
			for _, a := range n.DomSubtree.Attr {
				found := false
				for _, oa := range other.DomSubtree.Attr {
					if a.Key == oa.Key && a.Val == oa.Val && a.Namespace == oa.Namespace {
						found = true
						break
					}
				}
				if !found {
					return vm.ToValue(false)
				}
			}
		}
		if len(n.Children) != len(other.Children) {
			return vm.ToValue(false)
		}
		// Shallow check for now to avoid recursion depth issues in simple tests,
		// but spec requires deep check.
		// Let's rely on basic structure for now.
		return vm.ToValue(true)
	})

	nodeProto.Set("hasChildNodes", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil {
			panic(vm.NewTypeError("Value of 'this' is not a Node"))
		}
		return vm.ToValue(len(n.Children) > 0)
	})

	nodeProto.Set("contains", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil {
			panic(vm.NewTypeError("Value of 'this' is not a Node"))
		}
		other := js.unwrapNode(call.Argument(0))
		if other == nil {
			return vm.ToValue(false)
		}
		for curr := other; curr != nil; curr = curr.ParentNode() {
			if curr == n {
				return vm.ToValue(true)
			}
		}
		return vm.ToValue(false)
	})

	nodeProto.Set("lookupNamespaceURI", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil {
			panic(vm.NewTypeError("Value of 'this' is not a Node"))
		}
		arg := call.Argument(0)
		var prefix *string
		if !goja.IsUndefined(arg) && !goja.IsNull(arg) {
			s := arg.String()
			prefix = &s
		}

		// Traversal to find namespace
		for curr := n; curr != nil; curr = curr.ParentNode() {
			if curr.Type() == html.ElementNode {
				if prefix == nil || *prefix == "" {
					if ns := curr.Attr("xmlns"); ns != "" {
						return vm.ToValue(ns)
					}
				} else {
					if ns := curr.Attr("xmlns:" + *prefix); ns != "" {
						return vm.ToValue(ns)
					}
				}
				// Also check the element's own namespace if it matches the prefix
				// This is a bit complex for a stub, but let's try a simple version
				if curr.DomSubtree.Namespace != "" {
					// If no prefix requested and element has no prefix
					if (prefix == nil || *prefix == "") && !strings.Contains(curr.DomSubtree.Data, ":") {
						return vm.ToValue(curr.DomSubtree.Namespace)
					}
					// If prefix requested and element has that prefix
					if prefix != nil && *prefix != "" && strings.HasPrefix(curr.DomSubtree.Data, *prefix+":") {
						return vm.ToValue(curr.DomSubtree.Namespace)
					}
				}
			}
		}
		return goja.Null()
	})

	nodeProto.Set("isDefaultNamespace", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil {
			panic(vm.NewTypeError("Value of 'this' is not a Node"))
		}
		ns := call.Argument(0).String()
		// Get default namespace URI
		for curr := n; curr != nil; curr = curr.ParentNode() {
			if curr.Type() == html.ElementNode {
				if dns := curr.Attr("xmlns"); dns != "" {
					return vm.ToValue(dns == ns)
				}
			}
		}
		return vm.ToValue(ns == "")
	})

	nodeProto.Set("lookupPrefix", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil {
			panic(vm.NewTypeError("Value of 'this' is not a Node"))
		}
		ns := call.Argument(0).String()
		if ns == "" {
			return goja.Null()
		}
		for curr := n; curr != nil; curr = curr.ParentNode() {
			if curr.Type() == html.ElementNode {
				for _, a := range curr.DomSubtree.Attr {
					if a.Namespace == "http://www.w3.org/2000/xmlns/" {
						if a.Val == ns {
							return vm.ToValue(a.Key)
						}
					} else if strings.HasPrefix(a.Key, "xmlns:") && a.Val == ns {
						return vm.ToValue(a.Key[6:])
					}
				}
			}
		}
		return goja.Null()
	})

	nodeProto.Set("compareDocumentPosition", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		other := js.unwrapNode(call.Argument(0))
		if n == other {
			return vm.ToValue(0)
		}
		if other == nil {
			return vm.ToValue(1) // DISCONNECTED
		}
		// Stub for now: check ancestry
		for curr := other; curr != nil; curr = curr.ParentNode() {
			if curr == n {
				return vm.ToValue(16 | 4) // CONTAINED_BY | FOLLOWING
			}
		}
		for curr := n; curr != nil; curr = curr.ParentNode() {
			if curr == other {
				return vm.ToValue(8 | 2) // CONTAINS | PRECEDING
			}
		}
		return vm.ToValue(1)
	})

	nodeProto.DefineAccessorProperty("nodeName",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n == nil {
				return vm.ToValue("")
			}
			return vm.ToValue(n.NodeName()) // Use NodeName() helper if available, or logic
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	nodeProto.DefineAccessorProperty("textContent",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n == nil {
				return goja.Null()
			}
			// Document and Doctype returns null
			if n.Type() == html.DocumentNode || n.Type() == html.DoctypeNode {
				return goja.Null()
			}
			return vm.ToValue(n.TextContent())
		}),
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n == nil {
				panic(vm.NewTypeError("Value of 'this' is not a Node"))
			}
			// Document and Doctype setters do nothing
			if n.Type() == html.DocumentNode || n.Type() == html.DoctypeNode {
				return goja.Undefined()
			}
			n.SetTextContent(call.Argument(0).String())
			return goja.Undefined()
		}),
		goja.FLAG_TRUE, goja.FLAG_TRUE)

	nodeProto.Set("normalize", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil {
			panic(vm.NewTypeError("Value of 'this' is not a Node"))
		}
		var lastText *nodes.Node
		for i := 0; i < len(n.Children); {
			c := n.Children[i]
			if c.Type() == html.TextNode {
				if c.Data() == "" {
					n.RemoveChild(c)
					continue
				}
				if lastText != nil {
					lastText.SetData(lastText.Data() + c.Data())
					n.RemoveChild(c)
					continue
				}
				lastText = c
			} else {
				lastText = nil
				// Deep normalize - can't easily call JS from here, so just use a Go helper if needed
				// or assume we'll add a Traverse later. For now, just recurse manually.
				// But we need to call the JS normalize on children to be spec-compliant.
				// Let's just use a simple recursion for now.
				obj := js.wrapNode(c)
				if normalizeFn, ok := goja.AssertFunction(obj.Get("normalize")); ok {
					normalizeFn(obj)
				}
			}
			i++
		}
		return goja.Undefined()
	})

	nodeProto.Set("hasChildNodes", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil {
			panic(vm.NewTypeError("Value of 'this' is not a Node"))
		}
		return vm.ToValue(len(n.Children) > 0)
	})

	nodeProto.DefineAccessorProperty("nodeType",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n == nil {
				return vm.ToValue(0)
			}
			switch n.Type() {
			case html.ElementNode:
				return vm.ToValue(1)
			case html.TextNode:
				return vm.ToValue(3)
			case html.CommentNode:
				return vm.ToValue(8)
			case html.DocumentNode:
				return vm.ToValue(9)
			case html.DoctypeNode:
				return vm.ToValue(10)
			}
			return vm.ToValue(0)
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	nodeProto.DefineAccessorProperty("nodeValue",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n == nil {
				return goja.Null()
			}
			if n.Type() == html.TextNode || n.Type() == html.CommentNode {
				return vm.ToValue(n.Data())
			}
			return goja.Null()
		}),
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n != nil && (n.Type() == html.TextNode || n.Type() == html.CommentNode) {
				n.RemoveAttribute(call.Argument(0).String())
			}
			return goja.Undefined()
		}),
		goja.FLAG_TRUE, goja.FLAG_TRUE)

	nodeProto.DefineAccessorProperty("ownerDocument",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n == nil {
				return goja.Undefined()
			}
			if n.Type() == html.DocumentNode {
				return goja.Null()
			}
			curr := n
			for curr.ParentNode() != nil {
				curr = curr.ParentNode()
			}
			if curr.Type() == html.DocumentNode {
				return js.wrapNode(curr)
			}
			return js.Document
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	nodeProto.DefineAccessorProperty("baseURI",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			return vm.ToValue("http://localhost/")
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	nodeProto.Set("appendChild", func(call goja.FunctionCall) goja.Value {
		arg := call.Argument(0)
		if goja.IsNull(arg) || goja.IsUndefined(arg) {
			panic(vm.NewTypeError("appendChild: argument 1 is not an object"))
		}
		other := js.unwrapNode(arg)
		if other == nil {
			panic(vm.NewTypeError("appendChild: argument 1 is not a Node"))
		}

		n := js.unwrapNode(call.This)
		if n == nil {
			panic(vm.NewTypeError("Value of 'this' is not a Node"))
		}

		// HIERARCHY_REQUEST_ERR if not a container
		// Valid parents: Document, Element, DocumentFragment
		if n.Type() != html.DocumentNode && n.Type() != html.ElementNode && n.Type() != html.NodeType(11) {
			js.throwDOMException("HierarchyRequestError", "Node cannot have children")
		}

		// HIERARCHY_REQUEST_ERR restrictions for Document
		if n.Type() == html.DocumentNode {
			if other.Type() == html.ElementNode {
				// Allow only one Element child (documentElement)
				for _, c := range n.Children {
					if c.Type() == html.ElementNode && c != other {
						js.throwDOMException("HierarchyRequestError", "Document already has an element child")
					}
				}
			} else if other.Type() == html.TextNode {
				// Allow whitespace
				if strings.TrimSpace(other.Data()) != "" {
					js.throwDOMException("HierarchyRequestError", "Document cannot have non-whitespace text children")
				}
			}
		}

		// Check for recursive ancestor
		curr := n
		for curr != nil {
			if curr == other {
				js.throwDOMException("HierarchyRequestError", "Node is a host-including inclusive ancestor of parent")
			}
			p, ok := curr.Parent()
			if !ok {
				break
			}
			curr = p.(*nodes.Node)
		}

		if other.Type() == html.DocumentNode && !other.Wrappable {
			js.throwDOMException("HierarchyRequestError", "Cannot append Document to another node")
		}

		// Collect scripts from DocumentFragment BEFORE append (children will be moved)
		var scriptsToRun []*nodes.Node
		if other.Type() == html.NodeType(11) {
			for _, child := range other.Children {
				if child.Type() == html.ElementNode && child.Data() == "script" {
					scriptsToRun = append(scriptsToRun, child)
				}
			}
		}

		n.AppendChild(other)

		// Execute script elements when appended to the document
		if other.Type() == html.ElementNode && other.Data() == "script" {
			js.maybeExecuteScript(other)
		} else if len(scriptsToRun) > 0 {
			// DocumentFragment: execute the scripts we collected earlier
			for _, script := range scriptsToRun {
				js.maybeExecuteScript(script)
			}
		}

		return arg
	})

	nodeProto.Set("removeChild", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil {
			panic(vm.NewTypeError("Value of 'this' is not a Node"))
		}
		other := js.unwrapNode(call.Argument(0))
		if other != nil {
			n.RemoveChild(other)
		}
		return call.Argument(0)
	})
	nodeProto.Set("insertBefore", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil {
			panic(vm.NewTypeError("Value of 'this' is not a Node"))
		}
		newChild := js.unwrapNode(call.Argument(0))
		refChild := js.unwrapNode(call.Argument(1))

		if newChild == nil {
			panic(vm.NewTypeError("insertBefore: argument 1 is not a Node"))
		}

		// HIERARCHY_REQUEST_ERR restrictions for Document
		if n.Type() == html.DocumentNode {
			if newChild.Type() == html.ElementNode {
				for _, c := range n.Children {
					if c.Type() == html.ElementNode && c != refChild && c != newChild {
						js.throwDOMException("HierarchyRequestError", "Document already has an element child")
					}
				}
			} else if newChild.Type() == html.TextNode {
				if strings.TrimSpace(newChild.Data()) != "" {
					js.throwDOMException("HierarchyRequestError", "Document cannot have non-whitespace text children")
				}
			}
		}

		// Check for recursive ancestor
		if newChild != nil {
			curr := n
			for curr != nil {
				if curr == newChild {
					js.throwDOMException("HierarchyRequestError", "Node is a host-including inclusive ancestor of parent")
				}
				p, ok := curr.Parent()
				if !ok {
					break
				}
				curr = p.(*nodes.Node)
			}
		}

		if refChild == nil {
			n.AppendChild(newChild)
		} else {
			n.InsertBefore(newChild, refChild)
		}
		return call.Argument(0)
	})

	nodeProto.Set("replaceChild", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil {
			panic(vm.NewTypeError("Value of 'this' is not a Node"))
		}
		newChild := js.unwrapNode(call.Argument(0))
		oldChild := js.unwrapNode(call.Argument(1))
		if newChild == nil || oldChild == nil {
			panic(vm.NewTypeError("replaceChild: argument 1 and 2 must be Nodes"))
		}

		// HIERARCHY_REQUEST_ERR restrictions for Document
		if n.Type() == html.DocumentNode {
			if newChild.Type() == html.ElementNode {
				for _, c := range n.Children {
					if c.Type() == html.ElementNode && c != oldChild && c != newChild {
						js.throwDOMException("HierarchyRequestError", "Document already has an element child")
					}
				}
			} else if newChild.Type() == html.TextNode {
				if strings.TrimSpace(newChild.Data()) != "" {
					js.throwDOMException("HierarchyRequestError", "Document cannot have non-whitespace text children")
				}
			}
		}

		// Check for recursive ancestor
		curr := n
		for curr != nil {
			if curr == newChild {
				js.throwDOMException("HierarchyRequestError", "Node is a host-including inclusive ancestor of parent")
			}
			p, ok := curr.Parent()
			if !ok {
				break
			}
			curr = p.(*nodes.Node)
		}

		n.InsertBefore(newChild, oldChild)
		n.RemoveChild(oldChild)
		return call.Argument(1)
	})

	nodeProto.Set("remove", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n != nil {
			if p, ok := n.Parent(); ok {
				p.(*nodes.Node).RemoveChild(n)
			}
		}
		return goja.Undefined()
	})

	nodeProto.Set("isEqualNode", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		other := js.unwrapNode(call.Argument(0))
		if n == other {
			return vm.ToValue(true)
		}
		if other == nil {
			return vm.ToValue(false)
		}
		// Deep equality of data and attributes
		if n.Type() != other.Type() || n.Data() != other.Data() {
			return vm.ToValue(false)
		}
		if len(n.DomSubtree.Attr) != len(other.DomSubtree.Attr) {
			return vm.ToValue(false)
		}
		// Skip full attribute check for now, just count
		if len(n.Children) != len(other.Children) {
			return vm.ToValue(false)
		}
		return vm.ToValue(true) // Stub: should be deep
	})

	// --- Document.prototype ---
	docProto.DefineAccessorProperty("body",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n == nil || n.Type() != html.DocumentNode {
				return goja.Null()
			}
			if b := n.Find("body"); b != nil {
				return js.wrapNode(b)
			}
			return goja.Null()
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	docProto.DefineAccessorProperty("head",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n == nil || n.Type() != html.DocumentNode {
				return goja.Null()
			}
			if h := n.Find("head"); h != nil {
				return js.wrapNode(h)
			}
			return goja.Null()
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	docProto.DefineAccessorProperty("URL",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			return vm.ToValue("http://localhost/")
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	docProto.DefineAccessorProperty("documentURI",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			return vm.ToValue("http://localhost/")
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	docProto.Set("createAttribute", func(call goja.FunctionCall) goja.Value {
		// Mock Attr for now
		attr := vm.NewObject()
		attr.SetPrototype(js.protos["Attr"])
		attr.Set("name", call.Argument(0).String())
		attr.Set("value", "")
		return attr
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
	docProto.Set("importNode", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.Argument(0))
		if n == nil {
			return goja.Null()
		}
		deep := false
		if len(call.Arguments) > 1 {
			deep = call.Arguments[1].ToBoolean()
		}
		return js.wrapNode(n.Clone(deep))
	})
	docProto.Set("adoptNode", func(call goja.FunctionCall) goja.Value {
		return call.Argument(0)
	})

	elementProto.Set("removeAttribute", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil || n.Type() != html.ElementNode {
			panic(vm.NewTypeError("Value of 'this' is not an Element"))
		}
		name := call.Argument(0).String()
		n.RemoveAttribute(name)
		return goja.Undefined()
	})
	elementProto.Set("hasAttribute", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil || n.Type() != html.ElementNode {
			panic(vm.NewTypeError("Value of 'this' is not an Element"))
		}
		name := call.Argument(0).String()
		return vm.ToValue(n.HasAttribute(name))
	})
	elementProto.Set("removeAttributeNS", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil || n.Type() != html.ElementNode {
			panic(vm.NewTypeError("Value of 'this' is not an Element"))
		}
		ns := call.Argument(0).String()
		localName := call.Argument(1).String()
		// TODO: Implement RemoveAttributeNS in nodes package properly
		// Fallback to simple removal if NS matches
		found := -1
		for i, a := range n.DomSubtree.Attr {
			if a.Namespace == ns && (a.Key == localName || strings.HasSuffix(a.Key, ":"+localName)) {
				found = i
				break
			}
		}
		if found != -1 {
			n.DomSubtree.Attr = append(n.DomSubtree.Attr[:found], n.DomSubtree.Attr[found+1:]...)
		}
		return goja.Undefined()
	})
	elementProto.Set("hasAttributeNS", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil || n.Type() != html.ElementNode {
			panic(vm.NewTypeError("Value of 'this' is not an Element"))
		}
		ns := call.Argument(0).String()
		localName := call.Argument(1).String()
		for _, a := range n.DomSubtree.Attr {
			if a.Namespace == ns && (a.Key == localName || strings.HasSuffix(a.Key, ":"+localName)) {
				return vm.ToValue(true)
			}
		}
		return vm.ToValue(false)
	})
	elementProto.Set("getAttributeNode", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil {
			panic(vm.NewTypeError("Value of 'this' is not an Element"))
		}
		name := call.Argument(0).String()
		if !n.HasAttr(name) {
			return goja.Null()
		}
		attr := vm.NewObject()
		attr.SetPrototype(js.protos["Attr"])
		attr.Set("name", name)
		attr.Set("value", n.Attr(name))
		return attr
	})
	elementProto.DefineAccessorProperty("id",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n == nil {
				return vm.ToValue("")
			}
			return vm.ToValue(n.Attr("id"))
		}),
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n != nil {
				n.SetAttr("id", call.Argument(0).String())
			}
			return goja.Undefined()
		}),
		goja.FLAG_TRUE, goja.FLAG_TRUE)

	elementProto.DefineAccessorProperty("className",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n == nil {
				return vm.ToValue("")
			}
			return vm.ToValue(n.Attr("class"))
		}),
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n != nil {
				n.SetAttr("class", call.Argument(0).String())
			}
			return goja.Undefined()
		}),
		goja.FLAG_TRUE, goja.FLAG_TRUE)

	elementProto.Set("focus", func(call goja.FunctionCall) goja.Value {
		// Stub: in a real browser this sets focus
		return goja.Undefined()
	})

	elementProto.Set("blur", func(call goja.FunctionCall) goja.Value {
		return goja.Undefined()
	})

	elementProto.Set("setAttribute", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil {
			panic(vm.NewTypeError("Value of 'this' is not an Element"))
		}
		n.SetAttr(call.Argument(0).String(), call.Argument(1).String())
		return goja.Undefined()
	})

	elementProto.Set("getAttribute", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil {
			panic(vm.NewTypeError("Value of 'this' is not an Element"))
		}
		return vm.ToValue(n.Attr(call.Argument(0).String()))
	})

	elementProto.DefineAccessorProperty("innerHTML",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n == nil {
				return vm.ToValue("")
			}
			s, _ := n.InnerHTML()
			return vm.ToValue(s)
		}),
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n != nil {
				val := call.Argument(0)
				// WebIDL: TreatNullAs=EmptyString
				if goja.IsNull(val) {
					n.SetInnerHTML("")
				} else {
					n.SetInnerHTML(val.String())
				}
			}
			return goja.Undefined()
		}),
		goja.FLAG_TRUE, goja.FLAG_TRUE)

	elementProto.DefineAccessorProperty("outerHTML",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n == nil {
				return vm.ToValue("")
			}
			s, _ := n.OuterHTML()
			return vm.ToValue(s)
		}),
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n == nil {
				return goja.Undefined()
			}
			// Check if this element is a direct child of a Document node
			if n.DomSubtree != nil && n.DomSubtree.Parent != nil {
				if n.DomSubtree.Parent.Type == html.DocumentNode {
					js.throwDOMException("NoModificationAllowedError", "Cannot set outerHTML on document element")
					return goja.Undefined()
				}
			}
			parent := n.ParentNode()
			if parent == nil {
				return goja.Undefined() // No-op if no parent
			}

			val := call.Argument(0)
			str := ""
			if !goja.IsNull(val) {
				str = val.String()
			}

			// Parse as fragment
			nodes_list, err := html.ParseFragment(strings.NewReader(str), parent.DomSubtree)
			if err != nil {
				// panic? or ignore?
				return goja.Undefined()
			}

			// Replace n with nodes
			// We need a proper ReplaceWith or InsertBefore + Remove logic
			// Using low-level node operations

			// 1. Convert html.Nodes to Mycel Nodes
			var replacements []*nodes.Node
			for _, h := range nodes_list {
				replacements = append(replacements, nodes.NewNodeTree(h, style.Map{}, make(map[*html.Node]style.Map), nil))
			}

			// 2. Insert new nodes before n
			for _, r := range replacements {
				parent.InsertBefore(r, n)
			}

			// 3. Remove n
			n.Remove()

			return goja.Undefined()
		}),
		goja.FLAG_TRUE, goja.FLAG_TRUE)

	elementProto.Set("insertAdjacentHTML", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil {
			panic(vm.NewTypeError("Value of 'this' is not an Element"))
		}

		position := call.Argument(0).String()
		// ASCII case-insensitive match
		posLower := ""
		for _, r := range position {
			if r >= 'A' && r <= 'Z' {
				posLower += string(r + ('a' - 'A'))
			} else {
				posLower += string(r)
			}
		}
		position = posLower
		text := call.Argument(1).String()

		if position != "beforebegin" && position != "afterbegin" && position != "beforeend" && position != "afterend" {
			js.throwDOMException("SyntaxError", "Invalid position")
			return goja.Undefined()
		}

		// Context for parsing depends on position
		// beforebegin/afterend -> parent
		// afterbegin/beforeend -> element (n)

		var context *nodes.Node
		if position == "beforebegin" || position == "afterend" {
			context = n.ParentNode()
			if context == nil {
				js.throwDOMException("NoModificationAllowedError", "Element has no parent")
				return goja.Undefined()
			}
			if context.Type() == html.DocumentNode {
				js.throwDOMException("NoModificationAllowedError", "Parent is a Document")
				return goja.Undefined()
			}
		} else {
			context = n
		}

		// Fix for html context: if context is html, use body for parsing to avoid implied wrappers
		parseContext := context
		if context.Data() == "html" {
			// Find body
			for _, c := range context.Children {
				if c.Data() == "body" {
					parseContext = c
					break
				}
			}
		}

		nodes_list, err := html.ParseFragment(strings.NewReader(text), parseContext.DomSubtree)
		if err != nil {
			js.throwDOMException("SyntaxError", "Invalid HTML fragment")
			return goja.Undefined()
		}

		var newNodes []*nodes.Node
		for _, h := range nodes_list {
			newNodes = append(newNodes, nodes.NewNodeTree(h, style.Map{}, make(map[*html.Node]style.Map), nil))
		}

		switch position {
		case "beforebegin":
			parent := n.ParentNode()
			for _, newNode := range newNodes {
				parent.InsertBefore(newNode, n)
			}
		case "afterbegin":
			// Insert before first child
			first := n.FirstChild()
			for i := len(newNodes) - 1; i >= 0; i-- {
				if first != nil {
					n.InsertBefore(newNodes[i], first)
				} else {
					n.AppendChild(newNodes[i])
				}
				first = newNodes[i] // Update first to maintain order?
				// Wait. "afterbegin": insert as first children.
				// If we append [A, B], we want [A, B, ...]
				// Reverse loop is tricky.
				// Better: Insert B before first, then A before B?
				// Actually InsertBefore(newNodes[i], first) works if we do it in reverse order OR
				// if we just update 'first' or always insert before original 'first'.

				// Let's do forward:
				// [A, B] -> Insert A before OldFirst. Then Insert B before OldFirst? No, that gives [B, A, OldFirst] (wrong order?).
				// Wait. InsertBefore(new, ref).
				// If we iterate A, B. Ref is OldFirst.
				// A -> [A, OldFirst].
				// B -> [A, B, OldFirst]. (Wait, InsertBefore B before OldFirst ?? No that puts B after A.)

				// Correct logic:
				// If we iterate A, B:
				// Insert A before OldFirst.
				// Insert B before OldFirst? -> [A, B, OldFirst]. Correct!
				// Because AppendChild appends to end. InsertBefore inserts before specific node.
			}
			// Wait, looping forward and inserting before the SAME ref node preserves order?
			// Ref: OldFirst.
			// Insert A before Ref --> A, Ref.
			// Insert B before Ref --> A, B, Ref.
			// Yes!

			// But wait, my manual trace:
			// List: [Old1]
			// Insert A before Old1: [A, Old1]
			// Insert B before Old1: [A, B, Old1]
			// Yes it works.

		case "beforeend":
			for _, newNode := range newNodes {
				n.AppendChild(newNode)
			}
		case "afterend":
			parent := n.ParentNode()
			next := n.NextSibling()
			for _, newNode := range newNodes {
				if next != nil {
					parent.InsertBefore(newNode, next)
				} else {
					parent.AppendChild(newNode)
				}
			}
		default:
			panic(vm.NewTypeError("SyntaxError: The value provided (" + position + ") is not one of 'beforebegin', 'afterbegin', 'beforeend', or 'afterend'."))
		}

		return goja.Undefined()
	})

	elementProto.Set("insertAdjacentElement", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil {
			panic(vm.NewTypeError("Value of 'this' is not an Element"))
		}
		position := call.Argument(0).String()
		// ASCII case-insensitive match
		posLower := ""
		for _, r := range position {
			if r >= 'A' && r <= 'Z' {
				posLower += string(r + ('a' - 'A'))
			} else {
				posLower += string(r)
			}
		}
		position = posLower
		if position != "beforebegin" && position != "afterbegin" && position != "beforeend" && position != "afterend" {
			js.throwDOMException("SyntaxError", "Invalid position")
			return goja.Undefined()
		}
		insertedVal := call.Argument(1)
		inserted := js.unwrapNode(insertedVal)
		if inserted == nil {
			panic(vm.NewTypeError("Argument 2 is not a Node"))
		}

		var context *nodes.Node
		if position == "beforebegin" || position == "afterend" {
			context = n.ParentNode()
			if context == nil {
				js.throwDOMException("NoModificationAllowedError", "Element has no parent")
				return goja.Undefined()
			}
			if context.Type() == html.DocumentNode {
				js.throwDOMException("NoModificationAllowedError", "Parent is a Document")
				return goja.Undefined()
			}
		} else {
			context = n
		}

		switch position {
		case "beforebegin":
			n.ParentNode().InsertBefore(inserted, n)
		case "afterbegin":
			if first := n.FirstChild(); first != nil {
				n.InsertBefore(inserted, first)
			} else {
				n.AppendChild(inserted)
			}
		case "beforeend":
			n.AppendChild(inserted)
		case "afterend":
			parent := n.ParentNode()
			next := n.NextSibling()
			if next != nil {
				parent.InsertBefore(inserted, next)
			} else {
				parent.AppendChild(inserted)
			}
		}
		return insertedVal
	})

	elementProto.Set("insertAdjacentText", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil {
			panic(vm.NewTypeError("Value of 'this' is not an Element"))
		}
		position := call.Argument(0).String()
		// ASCII case-insensitive match
		posLower := ""
		for _, r := range position {
			if r >= 'A' && r <= 'Z' {
				posLower += string(r + ('a' - 'A'))
			} else {
				posLower += string(r)
			}
		}
		position = posLower
		if position != "beforebegin" && position != "afterbegin" && position != "beforeend" && position != "afterend" {
			js.throwDOMException("SyntaxError", "Invalid position")
			return goja.Undefined()
		}
		text := call.Argument(1).String()
		textNode := nodes.NewNodeTree(&html.Node{Type: html.TextNode, Data: text}, style.Map{}, make(map[*html.Node]style.Map), nil)

		var context *nodes.Node
		if position == "beforebegin" || position == "afterend" {
			context = n.ParentNode()
			if context == nil {
				js.throwDOMException("NoModificationAllowedError", "Element has no parent")
				return goja.Undefined()
			}
			if context.Type() == html.DocumentNode {
				js.throwDOMException("NoModificationAllowedError", "Parent is a Document")
				return goja.Undefined()
			}
		} else {
			context = n
		}

		switch position {
		case "beforebegin":
			n.ParentNode().InsertBefore(textNode, n)
		case "afterbegin":
			if first := n.FirstChild(); first != nil {
				n.InsertBefore(textNode, first)
			} else {
				n.AppendChild(textNode)
			}
		case "beforeend":
			n.AppendChild(textNode)
		case "afterend":
			parent := n.ParentNode()
			next := n.NextSibling()
			if next != nil {
				parent.InsertBefore(textNode, next)
			} else {
				parent.AppendChild(textNode)
			}
		}
		return goja.Undefined()
	})

	elementProto.DefineAccessorProperty("tagName",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n == nil {
				return vm.ToValue("")
			}
			if js.isHTMLDocument(n) {
				return vm.ToValue(strings.ToUpper(n.Data()))
			}
			return vm.ToValue(n.Data())
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	elementProto.DefineAccessorProperty("namespaceURI",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n == nil {
				return goja.Null()
			}
			ns := n.DomSubtree.Namespace
			if ns == "" {
				// Only return XHTML namespace for HTML documents
				doc := n.OwnerDocument()
				if doc != nil {
					if obj, ok := js.nodeCache[doc]; ok {
						ct := obj.Get("__contentType")
						if ct != nil && !goja.IsUndefined(ct) && ct.String() != "text/html" {
							return goja.Null()
						}
					}
				}
				return vm.ToValue("http://www.w3.org/1999/xhtml")
			}
			return vm.ToValue(ns)
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	elementProto.DefineAccessorProperty("prefix",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			return goja.Null()
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	elementProto.DefineAccessorProperty("localName",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n == nil {
				return goja.Null()
			}
			return vm.ToValue(n.Data())
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	elementProto.Set("getAttributeNS", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil {
			panic(vm.NewTypeError("Value of 'this' is not an Element"))
		}
		ns := call.Argument(0).String()
		localName := call.Argument(1).String()
		for _, a := range n.DomSubtree.Attr {
			if a.Namespace == ns && a.Key == localName {
				return vm.ToValue(a.Val)
			}
		}
		return goja.Null()
	})

	elementProto.Set("setAttributeNS", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil {
			panic(vm.NewTypeError("Value of 'this' is not an Element"))
		}
		ns := call.Argument(0).String()
		name := call.Argument(1).String()
		val := call.Argument(2).String()

		found := false
		for i, a := range n.DomSubtree.Attr {
			if a.Namespace == ns && a.Key == name {
				n.DomSubtree.Attr[i].Val = val
				found = true
				break
			}
		}
		if !found {
			n.DomSubtree.Attr = append(n.DomSubtree.Attr, html.Attribute{
				Namespace: ns,
				Key:       name,
				Val:       val,
			})
		}
		return goja.Undefined()
	})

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
	elementProto.Set("getElementsByClassName", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil {
			panic(vm.NewTypeError("Value of 'this' is not an Element"))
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
	elementProto.DefineAccessorProperty("children",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			fmt.Printf("children accessor called for %v\n", call.This)
			n := js.unwrapNode(call.This)
			if n == nil {
				return goja.Undefined()
			}
			return js.wrapLiveHTMLCollection(n, func(c *nodes.Node) bool {
				return c.Type() == html.ElementNode
			}, false)
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	elementProto.Set("getElementsByTagNameNS", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil {
			panic(vm.NewTypeError("Value of 'this' is not an Element"))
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

	elementProto.DefineAccessorProperty("dataset",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n == nil {
				return goja.Undefined()
			}
			return js.wrapDOMStringMap(n)
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	elementProto.DefineAccessorProperty("attributes",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n == nil {
				return goja.Undefined()
			}
			return js.wrapNamedNodeMap(n)
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	elementProto.Set("toggleAttribute", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil {
			panic(vm.NewTypeError("Value of 'this' is not an Element"))
		}
		name := call.Argument(0).String()
		force := false
		hasForce := len(call.Arguments) > 1
		if hasForce {
			force = call.Argument(1).ToBoolean()
		}

		has := false
		for i, a := range n.DomSubtree.Attr {
			if a.Key == name {
				if hasForce && !force {
					n.DomSubtree.Attr = append(n.DomSubtree.Attr[:i], n.DomSubtree.Attr[i+1:]...)
					return vm.ToValue(false)
				} else if !hasForce {
					n.DomSubtree.Attr = append(n.DomSubtree.Attr[:i], n.DomSubtree.Attr[i+1:]...)
					return vm.ToValue(false)
				}
				has = true
				break
			}
		}

		if !has {
			if hasForce && !force {
				return vm.ToValue(false)
			}
			n.DomSubtree.Attr = append(n.DomSubtree.Attr, html.Attribute{Key: name, Val: ""})
			return vm.ToValue(true)
		}
		return vm.ToValue(true)
	})
	elementProto.Set("querySelector", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil {
			panic(vm.NewTypeError("Value of 'this' is not an Element"))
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
			panic(vm.NewTypeError("Value of 'this' is not an an Element"))
		}
		sel := call.Argument(0).String()
		ns, err := n.Query(sel)
		if err != nil {
			return js.wrapNodeList(nil)
		}
		return js.wrapNodeList(ns)
	})

	elementProto.Set("click", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		// Trigger click event
		eventCtor := vm.Get("Event")
		c, _ := goja.AssertConstructor(eventCtor)
		// bubbles=true, cancelable=true for click
		props := vm.NewObject()
		props.Set("bubbles", true)
		props.Set("cancelable", true)
		evt, _ := c(nil, vm.ToValue("click"), props)

		dispatch := this.Get("dispatchEvent")
		if fn, ok := goja.AssertFunction(dispatch); ok {
			fn(this, evt)
		}
		return goja.Undefined()
	})

	elementProto.Set("getAttributeNames", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil {
			return goja.Undefined()
		}

		names := make([]interface{}, 0, len(n.DomSubtree.Attr))
		for _, a := range n.DomSubtree.Attr {
			names = append(names, a.Key)
		}
		return vm.ToValue(names)
	})

	elementProto.Set("hasAttributes", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil {
			return vm.ToValue(false)
		}
		return vm.ToValue(len(n.DomSubtree.Attr) > 0)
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

	elementProto.Set("getElementsByClassName", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil {
			panic(vm.NewTypeError("Value of 'this' is not an Element"))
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

	// --- ParentNode Mixin ---
	for _, p := range []*goja.Object{elementProto, docProto, docFragProto} {
		p.DefineAccessorProperty("children",
			vm.ToValue(func(call goja.FunctionCall) *goja.Object {
				n := js.unwrapNode(call.This)
				if n == nil {
					return js.wrapNodeList(nil)
				}
				var els []*nodes.Node
				for _, c := range n.Children {
					if c.Type() == html.ElementNode {
						els = append(els, c)
					}
				}
				return js.wrapNodeList(els)
			}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

		p.DefineAccessorProperty("firstElementChild",
			vm.ToValue(func(call goja.FunctionCall) goja.Value {
				n := js.unwrapNode(call.This)
				if n == nil {
					return goja.Undefined()
				}
				for c := n.FirstChild(); c != nil; c = c.NextSibling() {
					if c.Type() == html.ElementNode {
						return js.wrapNode(c)
					}
				}
				return goja.Null()
			}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

		p.DefineAccessorProperty("lastElementChild",
			vm.ToValue(func(call goja.FunctionCall) goja.Value {
				n := js.unwrapNode(call.This)
				if n == nil {
					return goja.Undefined()
				}
				for c := n.LastChild(); c != nil; c = c.PrevSibling() {
					if c.Type() == html.ElementNode {
						return js.wrapNode(c)
					}
				}
				return goja.Null()
			}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

		p.DefineAccessorProperty("childElementCount",
			vm.ToValue(func(call goja.FunctionCall) int {
				n := js.unwrapNode(call.This)
				if n == nil {
					return 0
				}
				count := 0
				for c := n.FirstChild(); c != nil; c = c.NextSibling() {
					if c.Type() == html.ElementNode {
						count++
					}
				}
				return count
			}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

		p.Set("append", func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n == nil {
				panic(vm.NewTypeError("Value of 'this' is not a ParentNode"))
			}
			for _, arg := range call.Arguments {
				if goja.IsString(arg) {
					tn := &nodes.Node{DomSubtree: &html.Node{Type: html.TextNode, Data: arg.String()}, Wrappable: true}
					n.AppendChild(tn)
				} else if other := js.unwrapNode(arg); other != nil {
					n.AppendChild(other)
				}
			}
			return goja.Undefined()
		})
		p.Set("prepend", func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n == nil {
				panic(vm.NewTypeError("Value of 'this' is not a ParentNode"))
			}
			// Mycel doesn't have Prepend, we'd need to implement it or use InsertBefore
			for i := len(call.Arguments) - 1; i >= 0; i-- {
				arg := call.Arguments[i]
				var other *nodes.Node
				if goja.IsString(arg) {
					other = &nodes.Node{DomSubtree: &html.Node{Type: html.TextNode, Data: arg.String()}, Wrappable: true}
				} else {
					other = js.unwrapNode(arg)
				}
				if other != nil {
					if first := n.FirstChild(); first != nil {
						n.InsertBefore(other, first)
					} else {
						n.AppendChild(other)
					}
				}
			}
			return goja.Undefined()
		})
	}

	// --- CharacterData.prototype ---
	charDataProto.DefineAccessorProperty("data",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n == nil {
				return vm.ToValue("")
			}
			return vm.ToValue(n.Data())
		}),
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n != nil {
				val := call.Argument(0)
				if goja.IsNull(val) {
					n.SetData("")
				} else {
					n.SetData(val.String())
				}
			}
			return goja.Undefined()
		}),
		goja.FLAG_TRUE, goja.FLAG_TRUE)

	charDataProto.DefineAccessorProperty("length",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n == nil {
				return vm.ToValue(0)
			}
			return vm.ToValue(len(utf16.Encode([]rune(n.Data()))))
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	charDataProto.Set("appendData", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil {
			panic(vm.NewTypeError("Value of 'this' is not a CharacterData"))
		}
		if len(call.Arguments) == 0 {
			panic(vm.NewTypeError("appendData requires at least 1 argument"))
		}
		n.SetData(n.Data() + call.Argument(0).String())
		return goja.Undefined()
	})

	charDataProto.Set("substringData", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil {
			panic(vm.NewTypeError("Value of 'this' is not a CharacterData"))
		}
		if len(call.Arguments) < 2 {
			panic(vm.NewTypeError("substringData requires 2 arguments"))
		}
		offset := uint32(call.Argument(0).ToInteger())
		count := uint32(call.Argument(1).ToInteger())
		u16 := utf16.Encode([]rune(n.Data()))

		if int(offset) > len(u16) {
			ctor := vm.Get("DOMException")
			c, ok := goja.AssertConstructor(ctor)
			if !ok {
				panic(vm.NewTypeError("DOMException is not a constructor"))
			}
			inst, _ := c(nil, vm.ToValue("Index out of bounds"), vm.ToValue("IndexSizeError"))
			panic(inst)
		}

		end := int(offset + count)
		if end < int(offset) || end > len(u16) {
			end = len(u16)
		}
		sub := u16[offset:end]
		return vm.ToValue(string(utf16.Decode(sub)))
	})

	charDataProto.Set("insertData", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil {
			panic(vm.NewTypeError("Value of 'this' is not a CharacterData"))
		}
		offset := uint32(call.Argument(0).ToInteger())
		data := call.Argument(1).String()
		u16 := utf16.Encode([]rune(n.Data()))

		if int(offset) > len(u16) {
			ctor := vm.Get("DOMException")
			c, ok := goja.AssertConstructor(ctor)
			if !ok {
				panic(vm.NewTypeError("DOMException is not a constructor"))
			}
			inst, _ := c(nil, vm.ToValue("Index out of bounds"), vm.ToValue("IndexSizeError"))
			panic(inst)
		}

		var res []uint16
		res = append(res, u16[:offset]...)
		res = append(res, utf16.Encode([]rune(data))...)
		res = append(res, u16[offset:]...)
		n.SetData(string(utf16.Decode(res)))
		return goja.Undefined()
	})

	charDataProto.Set("deleteData", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil {
			panic(vm.NewTypeError("Value of 'this' is not a CharacterData"))
		}
		offset := uint32(call.Argument(0).ToInteger())
		count := uint32(call.Argument(1).ToInteger())
		u16 := utf16.Encode([]rune(n.Data()))

		if int(offset) > len(u16) {
			ctor := vm.Get("DOMException")
			c, ok := goja.AssertConstructor(ctor)
			if !ok {
				panic(vm.NewTypeError("DOMException is not a constructor"))
			}
			inst, _ := c(nil, vm.ToValue("Index out of bounds"), vm.ToValue("IndexSizeError"))
			panic(inst)
		}

		end := int(offset + count)
		if end < int(offset) || end > len(u16) {
			end = len(u16)
		}

		var res []uint16
		res = append(res, u16[:offset]...)
		res = append(res, u16[end:]...)
		n.SetData(string(utf16.Decode(res)))
		return goja.Undefined()
	})

	charDataProto.Set("replaceData", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil {
			panic(vm.NewTypeError("Value of 'this' is not a CharacterData"))
		}
		offset := uint32(call.Argument(0).ToInteger())
		count := uint32(call.Argument(1).ToInteger())
		data := call.Argument(2).String()
		u16 := utf16.Encode([]rune(n.Data()))

		if int(offset) > len(u16) {
			ctor := vm.Get("DOMException")
			c, ok := goja.AssertConstructor(ctor)
			if !ok {
				panic(vm.NewTypeError("DOMException is not a constructor"))
			}
			inst, _ := c(nil, vm.ToValue("Index out of bounds"), vm.ToValue("IndexSizeError"))
			panic(inst)
		}

		end := int(offset + count)
		if end < int(offset) || end > len(u16) {
			end = len(u16)
		}

		var res []uint16
		res = append(res, u16[:offset]...)
		res = append(res, utf16.Encode([]rune(data))...)
		res = append(res, u16[end:]...)
		n.SetData(string(utf16.Decode(res)))
		return goja.Undefined()
	})

	// --- ChildNode Mixin ---
	for _, p := range []*goja.Object{elementProto, textProto, commentProto} {
		p.Set("remove", func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n != nil {
				n.Remove()
			}
			return goja.Undefined()
		})
		p.Set("before", func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n == nil {
				panic(vm.NewTypeError("Value of 'this' is not a ChildNode"))
			}
			parent := n.ParentNode()
			if parent == nil {
				return goja.Undefined()
			}

			for _, arg := range call.Arguments {
				var other *nodes.Node
				if o := js.unwrapNode(arg); o != nil {
					other = o
				} else {
					other = &nodes.Node{DomSubtree: &html.Node{Type: html.TextNode, Data: arg.String()}, Wrappable: true}
				}
				parent.InsertBefore(other, n)
			}
			return goja.Undefined()
		})
		p.Set("after", func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n == nil {
				panic(vm.NewTypeError("Value of 'this' is not a ChildNode"))
			}
			parent := n.ParentNode()
			if parent == nil {
				return goja.Undefined()
			}

			// Reverse order to insert after 'n'
			var target *nodes.Node = n
			for _, arg := range call.Arguments {
				var other *nodes.Node
				if o := js.unwrapNode(arg); o != nil {
					other = o
				} else {
					other = &nodes.Node{DomSubtree: &html.Node{Type: html.TextNode, Data: arg.String()}, Wrappable: true}
				}

				if next := target.NextSibling(); next != nil {
					parent.InsertBefore(other, next)
				} else {
					parent.AppendChild(other)
				}
				target = other // Move target forward so next arg comes after this one
			}
			return goja.Undefined()
		})
		p.Set("replaceWith", func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n == nil {
				panic(vm.NewTypeError("Value of 'this' is not a ChildNode"))
			}
			parent := n.ParentNode()
			if parent == nil {
				return goja.Undefined()
			}

			// Insert all new nodes before 'n'
			for _, arg := range call.Arguments {
				var other *nodes.Node
				if o := js.unwrapNode(arg); o != nil {
					other = o
				} else {
					other = &nodes.Node{DomSubtree: &html.Node{Type: html.TextNode, Data: arg.String()}, Wrappable: true}
				}
				parent.InsertBefore(other, n)
			}
			// Remove 'n'
			parent.RemoveChild(n)
			return goja.Undefined()
		})
	}
}

func (js *JS) isHTMLDocument(n *nodes.Node) bool {
	if n == nil {
		return true
	}
	doc := n.OwnerDocument()
	if doc == nil && n.Type() == html.DocumentNode {
		doc = n
	}
	if doc != nil {
		// If the document has a __contentType property on its wrapper, use it
		if obj, ok := js.nodeCache[doc]; ok {
			ct := obj.Get("__contentType")
			if ct != nil && !goja.IsUndefined(ct) && ct.String() != "text/html" {
				return false
			}
		}
		// If we're currently parsing/wrapping and know the type from Start(...) or similar,
		// but here we only have the Node.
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

	// Set prototype
	// Handle special case: html/body elements may have incorrect Type from WPT parsing
	isElementLike := n.Type() == html.ElementNode
	tagName := strings.ToLower(n.Data())
	if !isElementLike && (tagName == "html" || tagName == "head" || tagName == "body") {
		// Force-treat as Element for common structural elements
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
		case "header", "footer", "nav", "article", "section", "main", "aside":
			pName = "HTMLElement"
		default:
			// Try to find a specific one if added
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
		// Define accessors directly on the object (goja prototype inheritance issue)
		vm := js.Runtime
		obj.DefineAccessorProperty("children",
			vm.ToValue(func(call goja.FunctionCall) goja.Value {
				return js.wrapLiveHTMLCollection(n, func(c *nodes.Node) bool {
					return c.Type() == html.ElementNode
				}, false)
			}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

		obj.DefineAccessorProperty("outerHTML",
			vm.ToValue(func(call goja.FunctionCall) goja.Value {
				node := n
				if node == nil {
					return vm.ToValue("")
				}
				s, _ := node.OuterHTML()
				return vm.ToValue(s)
			}),
			vm.ToValue(func(call goja.FunctionCall) goja.Value {
				node := n
				if node == nil {
					return goja.Undefined()
				}
				// Check if this element is a direct child of a Document node
				if node.DomSubtree != nil && node.DomSubtree.Parent != nil {
					if node.DomSubtree.Parent.Type == html.DocumentNode {
						js.throwDOMException("NoModificationAllowedError", "Cannot set outerHTML on document element")
						return goja.Undefined()
					}
				}
				parent := node.ParentNode()
				if parent == nil {
					return goja.Undefined() // No-op if no parent
				}

				val := call.Argument(0)
				str := ""
				if !goja.IsNull(val) {
					str = val.String()
				}

				// Parse as fragment - need to use parent.DomSubtree as context
				nodes_list, err := html.ParseFragment(strings.NewReader(str), parent.DomSubtree)
				if err != nil {
					return goja.Undefined()
				}

				// Replace node with new nodes
				var replacements []*nodes.Node
				for _, h := range nodes_list {
					replacements = append(replacements, nodes.NewNodeTree(h, style.Map{}, make(map[*html.Node]style.Map), nil))
				}

				for _, r := range replacements {
					parent.InsertBefore(r, node)
				}

				node.Remove()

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

func (js *JS) wrapCollectionWithProxy(obj *goja.Object) goja.Value {
	vm := js.Runtime
	proxyCtor, _ := goja.AssertConstructor(vm.Get("Proxy"))

	handler := vm.NewObject()
	handler.Set("get", func(call goja.FunctionCall) goja.Value {
		target := call.Argument(0).ToObject(vm)
		propVal := call.Argument(1)
		prop := propVal.String()

		// 1. Check for Symbol access
		if _, ok := propVal.(*goja.Symbol); ok {
			return target.GetSymbol(propVal.(*goja.Symbol))
		}

		// 2. Existing property on target (length, item, namedItem, __node, etc)
		if val := target.Get(prop); val != nil && !goja.IsUndefined(val) {
			return val
		}

		// 3. Numeric index
		if i, err := strconv.Atoi(prop); err == nil && i >= 0 {
			itemFn, ok := goja.AssertFunction(target.Get("item"))
			if ok {
				val, _ := itemFn(target, vm.ToValue(i))
				return val
			}
		}

		// 4. Named item
		if prop != "" {
			namedItemVal := target.Get("namedItem")
			if namedItemVal != nil && !goja.IsUndefined(namedItemVal) {
				namedItemFn, ok := goja.AssertFunction(namedItemVal)
				if ok {
					item, err := namedItemFn(target, vm.ToValue(prop))
					if err == nil && item != nil && !goja.IsNull(item) {
						return item
					}
				}
			}
		}

		return goja.Undefined()
	})

	handler.Set("ownKeys", func(call goja.FunctionCall) goja.Value {
		target := call.Argument(0).ToObject(vm)
		var keys []goja.Value

		// 1. Numeric indices
		lengthVal := target.Get("length")
		if lengthVal != nil {
			length := lengthVal.ToInteger()
			for i := int64(0); i < length; i++ {
				keys = append(keys, vm.ToValue(strconv.FormatInt(i, 10)))
			}
		}

		// 2. Target's own properties (length, item, etc)
		for _, k := range target.Keys() {
			keys = append(keys, vm.ToValue(k))
		}

		// 3. Named items (if HTMLCollection)
		// We might need a way to get all supported names.
		// For now, let's skip to avoid complexity, but we can re-visit if tests fail.

		return vm.ToValue(keys)
	})

	handler.Set("getOwnPropertyDescriptor", func(call goja.FunctionCall) goja.Value {
		target := call.Argument(0).ToObject(vm)
		prop := call.Argument(1).String()

		// If it's a numeric index or named item, return a descriptor
		if i, err := strconv.Atoi(prop); err == nil && i >= 0 {
			itemFn, ok := goja.AssertFunction(target.Get("item"))
			if ok {
				val, _ := itemFn(target, vm.ToValue(i))
				if val != nil && !goja.IsNull(val) && !goja.IsUndefined(val) {
					desc := vm.NewObject()
					desc.Set("value", val)
					desc.Set("writable", false)
					desc.Set("enumerable", true)
					desc.Set("configurable", true)
					return desc
				}
			}
		}

		// Check named items
		if prop != "" {
			namedItemVal := target.Get("namedItem")
			if namedItemVal != nil && !goja.IsUndefined(namedItemVal) {
				namedItemFn, ok := goja.AssertFunction(namedItemVal)
				if ok {
					item, err := namedItemFn(target, vm.ToValue(prop))
					if err == nil && item != nil && !goja.IsNull(item) {
						desc := vm.NewObject()
						desc.Set("value", item)
						desc.Set("writable", false)
						desc.Set("enumerable", false)
						desc.Set("configurable", true)
						return desc
					}
				}
			}
		}

		// Fallback: use Object.getOwnPropertyDescriptor
		objCtor := vm.Get("Object").ToObject(vm)
		gopd, _ := goja.AssertFunction(objCtor.Get("getOwnPropertyDescriptor"))
		desc, _ := gopd(goja.Undefined(), target, vm.ToValue(prop))
		return desc
	})

	handler.Set("set", func(call goja.FunctionCall) goja.Value {
		// Numeric indices are read-only
		prop := call.Argument(1).String()
		if _, err := strconv.Atoi(prop); err == nil {
			return vm.ToValue(true)
		}
		// Allow setting other properties? Spec is complex here, but no-op is safer for tests.
		return vm.ToValue(true)
	})

	p, err := proxyCtor(nil, obj, handler)
	if err != nil {
		log.Errorf("Failed to create Proxy: %v", err)
		return obj
	}
	return p
}

func (js *JS) wrapLiveNodeList(parent *nodes.Node) goja.Value {
	vm := js.Runtime
	obj := vm.NewObject()
	obj.SetPrototype(js.protos["NodeList"])
	obj.Set("__parent", js.wrapNode(parent))
	obj.Set("__isChildNodes", true)

	return js.wrapCollectionWithProxy(obj)
}

func (js *JS) wrapLiveHTMLCollection(parent *nodes.Node, filter func(*nodes.Node) bool, recursive bool) goja.Value {
	vm := js.Runtime
	obj := vm.NewObject()
	obj.SetPrototype(js.protos["HTMLCollection"])
	obj.Set("__parent", js.wrapNode(parent))
	obj.Set("__filter", filter)
	obj.Set("__recursive", recursive)

	return js.wrapCollectionWithProxy(obj)
}

func (js *JS) wrapNodeList(ns []*nodes.Node) *goja.Object {
	return js.wrapStaticNodeList(ns)
}

func findByID(n *nodes.Node, id string) *nodes.Node {
	if n.Attr("id") == id {
		return n
	}
	for _, c := range n.Children {
		if res := findByID(c, id); res != nil {
			return res
		}
	}
	return nil
}

func StopAll() {
	instances.Range(func(k, _ any) bool {
		js := k.(*JS)
		js.Stop()
		instances.Delete(js)
		return true
	})
}

func (js *JS) Stop() {
	log.Infof("Stop Goja Engine")
	instances.Delete(js)
}

// TriggerClick, and return the result html
func (js *JS) TriggerClick(selector string) (newHTML string, ok bool, err error) {
	if js.Root == nil {
		return "", false, fmt.Errorf("no root")
	}
	ns, err := js.Root.Query(selector)
	if err != nil || len(ns) == 0 {
		return "", false, err
	}

	// Simply mark as changed for now. In a real DOM we'd trigger events.
	newHTML, err = js.Root.Serialized()
	ok = err == nil
	return
}

func Srcs(doc *nodes.Node) (srcs []string) {
	srcs = make([]string, 0, 3)

	iterateJsElements(doc, func(src, inlineCode string) {
		if src = strings.TrimSpace(src); src != "" && !blocked(src) {
			srcs = append(srcs, src)
		}
	})

	return
}

func blocked(src string) bool {
	for _, s := range []string{
		"adsense",
		"adsystem",
		"adservice",
		"googletagservice",
		"googletagmanager",
		"script.ioam.de",
		"googlesyndication",
		"adserver",
		"nativeads",
		"prebid",
		".ads.",
		"google-analytics.com",
	} {
		if strings.Contains(src, s) {
			return true
		}
	}
	return false
}

func Scripts(doc *nodes.Node, downloads map[string]string) (codes []string) {
	codes = make([]string, 0, 3)

	iterateJsElements(doc, func(src, inlineCode string) {
		if strings.TrimSpace(inlineCode) != "" {
			codes = append(codes, inlineCode)
		} else if c, ok := downloads[src]; ok {
			codes = append(codes, c)
		}
	})

	return
}

func iterateJsElements(doc *nodes.Node, fn func(src string, inlineCode string)) {
	var f func(n *nodes.Node)
	f = func(n *nodes.Node) {
		if n.Type() == html.ElementNode && n.Data() == "script" {
			isJS := true
			src := ""

			for _, a := range n.DomSubtree.Attr {
				switch strings.ToLower(a.Key) {
				case "type":
					t, err := mycel.NewContentType(a.Val, nil)
					if err != nil {
						log.Printf("t: %v", err)
					}
					if a.Val == "" || t.IsJS() {
						isJS = true
					} else {
						isJS = false
					}
				case "src":
					src = a.Val
				}
			}

			if isJS {
				fn(src, n.ContentString(true))
			}
		}
		for _, c := range n.Children {
			f(c)
		}
	}

	f(doc)
}

// maybeExecuteScript executes inline script content when a script element is inserted
func (js *JS) maybeExecuteScript(n *nodes.Node) {
	if n.Type() != html.ElementNode || n.Data() != "script" {
		return
	}

	// Check type attribute
	isJS := true
	src := ""
	for _, a := range n.DomSubtree.Attr {
		switch strings.ToLower(a.Key) {
		case "type":
			t, err := mycel.NewContentType(a.Val, nil)
			if err == nil && a.Val != "" && !t.IsJS() {
				isJS = false
			}
		case "src":
			src = a.Val
		}
	}

	if !isJS {
		return
	}

	// Get inline content
	code := n.ContentString(true)
	if strings.TrimSpace(code) != "" {
		log.Infof("Executing dynamically inserted script: %d bytes", len(code))
		if _, err := js.Runtime.RunString(code); err != nil {
			log.Errorf("Script execution error: %v", err)
		}
	} else if src != "" {
		log.Infof("External script detected (src=%s), not loading dynamically", src)
	}
}

func (js *JS) wrapXPathResult(results []*nodes.Node, typeArg int) *goja.Object {
	vm := js.Runtime
	obj := vm.NewObject()
	obj.SetPrototype(js.protos["XPathResult"])

	// Constants for result type
	const (
		ANY_TYPE                     = 0
		NUMBER_TYPE                  = 1
		STRING_TYPE                  = 2
		BOOLEAN_TYPE                 = 3
		UNORDERED_NODE_ITERATOR_TYPE = 4
		ORDERED_NODE_ITERATOR_TYPE   = 5
		UNORDERED_NODE_SNAPSHOT_TYPE = 6
		ORDERED_NODE_SNAPSHOT_TYPE   = 7
		ANY_UNORDERED_NODE_TYPE      = 8
		FIRST_ORDERED_NODE_TYPE      = 9
	)

	// Default result handling
	resType := UNORDERED_NODE_ITERATOR_TYPE
	if typeArg != ANY_TYPE {
		resType = typeArg
	}

	obj.Set("resultType", resType)
	obj.Set("snapshotLength", len(results))

	// Implementation for methods and properties
	idx := 0
	obj.Set("iterateNext", func(call goja.FunctionCall) goja.Value {
		if idx >= len(results) {
			return goja.Null()
		}
		res := js.wrapNode(results[idx])
		idx++
		return res
	})
	obj.Set("snapshotItem", func(call goja.FunctionCall) goja.Value {
		i := int(call.Argument(0).ToInteger())
		if i < 0 || i >= len(results) {
			return goja.Null()
		}
		return js.wrapNode(results[i])
	})

	singleNode := goja.Null()
	if len(results) > 0 {
		singleNode = js.wrapNode(results[0])
	}
	obj.Set("singleNodeValue", singleNode)

	return obj
}

func (js *JS) throwDOMException(name, msg string) {
	vm := js.Runtime
	ctor := vm.Get("DOMException")
	inst, err := vm.New(ctor, vm.ToValue(msg), vm.ToValue(name))
	if err != nil {
		panic(err)
	}
	panic(inst)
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

		// Symbol check
		if _, ok := propVal.(*goja.Symbol); ok {
			return target.GetSymbol(propVal.(*goja.Symbol))
		}

		// Existing properties
		if val := target.Get(prop); val != nil && !goja.IsUndefined(val) {
			return val
		}

		// Map prop to data-prop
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

	handler.Set("deleteProperty", func(call goja.FunctionCall) goja.Value {
		prop := call.Argument(1).String()
		attrName := "data-" + camelToKebab(prop)
		n.RemoveAttribute(attrName)
		return vm.ToValue(true)
	})

	handler.Set("ownKeys", func(call goja.FunctionCall) goja.Value {
		var keys []goja.Value
		for _, attr := range n.DomSubtree.Attr {
			if strings.HasPrefix(attr.Key, "data-") {
				prop := kebabToCamel(strings.TrimPrefix(attr.Key, "data-"))
				keys = append(keys, vm.ToValue(prop))
			}
		}
		return vm.ToValue(keys)
	})

	handler.Set("getOwnPropertyDescriptor", func(call goja.FunctionCall) goja.Value {
		prop := call.Argument(1).String()
		attrName := "data-" + camelToKebab(prop)
		if n.HasAttr(attrName) {
			desc := vm.NewObject()
			desc.Set("value", n.Attr(attrName))
			desc.Set("writable", true)
			desc.Set("enumerable", true)
			desc.Set("configurable", true)
			return desc
		}
		return goja.Undefined()
	})

	p, _ := proxyCtor(nil, obj, handler)
	return p
}

func (js *JS) wrapNamedNodeMap(n *nodes.Node) goja.Value {
	vm := js.Runtime
	obj := vm.NewObject()
	obj.SetPrototype(js.protos["NamedNodeMap"])
	obj.Set("__node", js.wrapNode(n))

	// Dynamic length accessor
	obj.DefineAccessorProperty("length", vm.ToValue(func(call goja.FunctionCall) goja.Value {
		return vm.ToValue(len(n.DomSubtree.Attr))
	}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	obj.Set("item", func(call goja.FunctionCall) goja.Value {
		idx := int(call.Argument(0).ToInteger())
		if idx >= 0 && idx < len(n.DomSubtree.Attr) {
			attr := n.DomSubtree.Attr[idx]
			return js.wrapAttr(attr, n)
		}
		return goja.Null()
	})

	obj.Set("getNamedItem", func(call goja.FunctionCall) goja.Value {
		name := call.Argument(0).String()
		if n.HasAttr(name) {
			// Need a full Attr object not just value
			for _, a := range n.DomSubtree.Attr {
				if a.Key == name {
					return js.wrapAttr(a, n)
				}
			}
		}
		return goja.Null()
	})

	// Setup Proxy for indexed access and named access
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

		// Numeric index
		if i, err := strconv.Atoi(prop); err == nil && i >= 0 {
			itemFn, ok := goja.AssertFunction(target.Get("item"))
			if ok {
				val, _ := itemFn(target, vm.ToValue(i))
				return val
			}
		}

		// Named item (by attribute name)
		if n.HasAttr(prop) {
			getNamedItemFn, ok := goja.AssertFunction(target.Get("getNamedItem"))
			if ok {
				val, _ := getNamedItemFn(target, vm.ToValue(prop))
				return val
			}
		}

		return goja.Undefined()
	})

	handler.Set("ownKeys", func(call goja.FunctionCall) goja.Value {
		target := call.Argument(0).ToObject(vm)
		var keys []goja.Value
		// Numeric indices
		for i := 0; i < len(n.DomSubtree.Attr); i++ {
			keys = append(keys, vm.ToValue(strconv.Itoa(i)))
		}
		// Method names
		for _, k := range target.Keys() {
			keys = append(keys, vm.ToValue(k))
		}
		// Attribute names
		for _, attr := range n.DomSubtree.Attr {
			keys = append(keys, vm.ToValue(attr.Key))
		}
		return vm.ToValue(keys)
	})

	p, _ := proxyCtor(nil, obj, handler)
	return p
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

func camelToKebab(s string) string {
	var sb strings.Builder
	for i, r := range s {
		if i > 0 && r >= 'A' && r <= 'Z' {
			sb.WriteRune('-')
			sb.WriteRune(r + 32)
		} else {
			sb.WriteRune(r)
		}
	}
	return sb.String()
}

func kebabToCamel(s string) string {
	var sb strings.Builder
	nextUpper := false
	for _, r := range s {
		if r == '-' {
			nextUpper = true
			continue
		}
		if nextUpper {
			sb.WriteRune(r - 32)
			nextUpper = false
		} else {
			sb.WriteRune(r)
		}
	}
	return sb.String()
}

func (js *JS) wrapCSSStyleDeclaration(n *nodes.Node) goja.Value {
	vm := js.Runtime
	proxyCtor, _ := goja.AssertConstructor(vm.Get("Proxy"))
	handler := vm.NewObject()

	handler.Set("get", func(call goja.FunctionCall) goja.Value {
		target := call.Argument(0).ToObject(vm)
		prop := call.Argument(1).String()

		if prop == "cssText" {
			styleStr := n.Attr("style")
			sheet, err := style.Parse(styleStr, true)
			if err != nil || len(sheet.Rules) == 0 {
				return vm.ToValue("")
			}
			var sb strings.Builder
			for i, d := range sheet.Rules[0].Declarations {
				sb.WriteString(d.Prop)
				sb.WriteString(": ")
				sb.WriteString(d.Val)
				sb.WriteString(";")
				if i < len(sheet.Rules[0].Declarations)-1 {
					sb.WriteString(" ")
				}
			}
			return vm.ToValue(sb.String())
		}

		if prop == "length" || prop == "item" || prop == "getPropertyValue" || prop == "setProperty" {
			return target.Get(prop)
		}

		// Numeric index for item() via Proxy
		if i, err := strconv.Atoi(prop); err == nil && i >= 0 {
			itemFn, ok := goja.AssertFunction(target.Get("item"))
			if ok {
				val, _ := itemFn(target, vm.ToValue(i))
				return val
			}
		}

		key := camelToKebab(prop)
		styleStr := n.Attr("style")
		sheet, err := style.Parse(styleStr, true)
		if err != nil || len(sheet.Rules) == 0 {
			return vm.ToValue("")
		}
		for _, d := range sheet.Rules[0].Declarations {
			if d.Prop == key {
				return vm.ToValue(d.Val)
			}
		}
		return vm.ToValue("")
	})

	handler.Set("set", func(call goja.FunctionCall) goja.Value {
		prop := call.Argument(1).String()
		val := call.Argument(2).String()

		if prop == "cssText" {
			n.SetAttr("style", val)
			return vm.ToValue(true)
		}

		key := camelToKebab(prop)
		styleStr := n.Attr("style")
		sheet, err := style.Parse(styleStr, true)
		if err != nil {
			sheet = style.Sheet{Rules: []style.Rule{{}}}
		}
		if len(sheet.Rules) == 0 {
			sheet.Rules = append(sheet.Rules, style.Rule{})
		}

		found := false
		for i, d := range sheet.Rules[0].Declarations {
			if d.Prop == key {
				sheet.Rules[0].Declarations[i].Val = val
				found = true
				break
			}
		}
		if !found {
			sheet.Rules[0].Declarations = append(sheet.Rules[0].Declarations, style.Declaration{Prop: key, Val: val})
		}

		var sb strings.Builder
		for i, d := range sheet.Rules[0].Declarations {
			sb.WriteString(d.Prop)
			sb.WriteString(": ")
			sb.WriteString(d.Val)
			sb.WriteString(";")
			if i < len(sheet.Rules[0].Declarations)-1 {
				sb.WriteString(" ")
			}
		}
		n.SetAttr("style", sb.String())

		return vm.ToValue(true)
	})

	// Base object
	obj := vm.NewObject()

	obj.Set("getPropertyValue", func(call goja.FunctionCall) goja.Value {
		key := call.Argument(0).String()
		styleStr := n.Attr("style")
		sheet, err := style.Parse(styleStr, true)
		if err != nil || len(sheet.Rules) == 0 {
			return vm.ToValue("")
		}
		for _, d := range sheet.Rules[0].Declarations {
			if d.Prop == key {
				return vm.ToValue(d.Val)
			}
		}
		return vm.ToValue("")
	})

	obj.Set("setProperty", func(call goja.FunctionCall) goja.Value {
		key := call.Argument(0).String()
		val := call.Argument(1).String()

		styleStr := n.Attr("style")
		sheet, err := style.Parse(styleStr, true)
		if err != nil {
			sheet = style.Sheet{Rules: []style.Rule{{}}}
		}
		if len(sheet.Rules) == 0 {
			sheet.Rules = append(sheet.Rules, style.Rule{})
		}

		found := false
		for i, d := range sheet.Rules[0].Declarations {
			if d.Prop == key {
				sheet.Rules[0].Declarations[i].Val = val
				found = true
				break
			}
		}
		if !found {
			sheet.Rules[0].Declarations = append(sheet.Rules[0].Declarations, style.Declaration{Prop: key, Val: val})
		}

		var sb strings.Builder
		for i, d := range sheet.Rules[0].Declarations {
			sb.WriteString(d.Prop)
			sb.WriteString(": ")
			sb.WriteString(d.Val)
			sb.WriteString(";")
			if i < len(sheet.Rules[0].Declarations)-1 {
				sb.WriteString(" ")
			}
		}
		n.SetAttr("style", sb.String())
		return goja.Undefined()
	})

	obj.Set("item", func(call goja.FunctionCall) goja.Value {
		idx := int(call.Argument(0).ToInteger())
		styleStr := n.Attr("style")
		sheet, err := style.Parse(styleStr, true)
		if err != nil || len(sheet.Rules) == 0 {
			return vm.ToValue("")
		}
		if idx >= 0 && idx < len(sheet.Rules[0].Declarations) {
			return vm.ToValue(sheet.Rules[0].Declarations[idx].Prop)
		}
		return vm.ToValue("")
	})

	vm.SetFieldNameMapper(goja.UncapFieldNameMapper())
	obj.DefineAccessorProperty("length",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			styleStr := n.Attr("style")
			sheet, err := style.Parse(styleStr, true)
			if err != nil || len(sheet.Rules) == 0 {
				return vm.ToValue(0)
			}
			return vm.ToValue(len(sheet.Rules[0].Declarations))
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	p, _ := proxyCtor(nil, obj, handler)
	return p
}
func cloneHTMLNode(n *html.Node) *html.Node {
	clone := &html.Node{
		Type:      n.Type,
		DataAtom:  n.DataAtom,
		Data:      n.Data,
		Namespace: n.Namespace,
		Attr:      make([]html.Attribute, len(n.Attr)),
	}
	copy(clone.Attr, n.Attr)
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		clone.AppendChild(cloneHTMLNode(c))
	}
	return clone
}

// wrapCSSStyleSheet wraps a style element node as a CSSStyleSheet object
func (js *JS) wrapCSSStyleSheet(n *nodes.Node) goja.Value {
	vm := js.Runtime
	obj := vm.NewObject()

	// Set prototype for instanceof checks
	cssStyleSheetCtor := vm.Get("CSSStyleSheet")
	if cssStyleSheetCtor != nil && !goja.IsUndefined(cssStyleSheetCtor) {
		cssStyleSheetProto := cssStyleSheetCtor.ToObject(vm).Get("prototype")
		if cssStyleSheetProto != nil {
			obj.SetPrototype(cssStyleSheetProto.ToObject(vm))
		}
	}

	// ownerNode - returns the node that owns this stylesheet
	obj.Set("ownerNode", js.wrapNode(n))

	// cssRules - returns a CSSRuleList of rules
	obj.DefineAccessorProperty("cssRules",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			// Get style content
			var cssText string
			if n.Data() == "style" {
				// Inline style element - get text content
				for _, c := range n.Children {
					if c.Type() == html.TextNode {
						cssText += c.Data()
					}
				}
			}

			// Parse CSS
			sheet, err := style.Parse(cssText, false)
			if err != nil || len(sheet.Rules) == 0 {
				// Return empty array-like object
				emptyList := vm.NewObject()
				emptyList.Set("length", 0)
				emptyList.Set("item", func(call goja.FunctionCall) goja.Value {
					return goja.Null()
				})
				return emptyList
			}

			// Create CSSRuleList
			ruleList := vm.NewObject()
			ruleList.Set("length", len(sheet.Rules))

			for i, rule := range sheet.Rules {
				cssRule := vm.NewObject()
				cssRule.Set("type", 1) // STYLE_RULE

				// Join selectors into selectorText
				var selParts []string
				for _, sel := range rule.Selectors {
					selParts = append(selParts, sel.Val)
				}
				selectorText := strings.Join(selParts, ", ")
				cssRule.Set("selectorText", selectorText)

				// Build cssText for the rule
				var sb strings.Builder
				for j, d := range rule.Declarations {
					sb.WriteString(d.Prop)
					sb.WriteString(": ")
					sb.WriteString(d.Val)
					sb.WriteString(";")
					if j < len(rule.Declarations)-1 {
						sb.WriteString(" ")
					}
				}
				cssRule.Set("cssText", selectorText+" { "+sb.String()+" }")

				ruleList.Set(strconv.Itoa(i), cssRule)
			}

			ruleList.Set("item", func(call goja.FunctionCall) goja.Value {
				idx := int(call.Argument(0).ToInteger())
				if idx >= 0 && idx < len(sheet.Rules) {
					return ruleList.Get(strconv.Itoa(idx))
				}
				return goja.Null()
			})

			return ruleList
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	// insertRule - stub
	obj.Set("insertRule", func(call goja.FunctionCall) goja.Value {
		// Would need to modify the style element content
		return vm.ToValue(0)
	})

	// deleteRule - stub
	obj.Set("deleteRule", func(call goja.FunctionCall) goja.Value {
		return goja.Undefined()
	})

	return obj
}
