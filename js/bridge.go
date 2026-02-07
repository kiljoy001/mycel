package js

import (
	"strings"
	"time"

	"github.com/dop251/goja"
	log "github.com/psilva261/mycel/logger"
	"github.com/psilva261/mycel/nodes"
	"github.com/psilva261/mycel/style"
	"golang.org/x/net/html"
)

func (js *JS) setupBridge() {
	vm := js.Runtime

	// Console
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

	// Document
	if js.Root == nil {
		js.Root = &nodes.Node{DomSubtree: &html.Node{Type: html.DocumentNode}, Wrappable: true}
	}
	doc := js.wrapNode(js.Root)
	vm.Set("document", doc)
	js.Document = doc

	// Proactive ID registration
	var registerIDs func(*nodes.Node)
	registerIDs = func(n *nodes.Node) {
		if id := n.Attr("id"); id != "" {
			js.wrapNode(n)
		}
		for _, c := range n.Children {
			registerIDs(c)
		}
	}
	if js.Root != nil {
		registerIDs(js.Root)
	}

	// Window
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

	// Global constructors
	for _, name := range []string{
		"Attr", "DocumentType", "EventTarget", "Node", "Element", "Document",
		"Text", "Comment", "CharacterData", "NodeList", "HTMLCollection",
		"XPathResult", "DOMParser", "XMLSerializer", "HTMLDocument", "XMLDocument",
		"DocumentFragment", "Range", "Headers", "Request", "Response", "HTMLElement",
	} {
		window.Set(name, vm.Get(name))
	}

	window.Set("Event", vm.Get("Event"))
	window.Set("CustomEvent", vm.Get("CustomEvent"))
	window.Set("UIEvent", vm.Get("UIEvent"))
	window.Set("MouseEvent", vm.Get("MouseEvent"))
	window.Set("PointerEvent", vm.Get("PointerEvent"))
	window.Set("TouchEvent", vm.Get("TouchEvent"))
	window.Set("FocusEvent", vm.Get("FocusEvent"))
	window.Set("KeyboardEvent", vm.Get("KeyboardEvent"))
	window.Set("WheelEvent", vm.Get("WheelEvent"))
	window.Set("InputEvent", vm.Get("InputEvent"))
	window.Set("DOMException", vm.Get("DOMException"))

	// Image
	window.Set("__ImageFactory", func(call goja.FunctionCall) goja.Value {
		width := call.Argument(0)
		height := call.Argument(1)
		n := &nodes.Node{DomSubtree: &html.Node{Type: html.ElementNode, Data: "img"}, Wrappable: true}
		img := js.wrapNode(n)
		if !goja.IsUndefined(width) {
			n.SetAttr("width", width.String())
		}
		if !goja.IsUndefined(height) {
			n.SetAttr("height", height.String())
		}
		return img
	})
	vm.RunString(`window.Image = function(w, h) { return __ImageFactory(w, h); };`)

	// EventTarget methods on window
	eventTargetProto := js.protos["EventTarget"]
	window.Set("addEventListener", eventTargetProto.Get("addEventListener"))
	window.Set("removeEventListener", eventTargetProto.Get("removeEventListener"))
	window.Set("dispatchEvent", eventTargetProto.Get("dispatchEvent"))

	// HTML elements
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
	for _, name := range htmlElements {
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

	// Timers
	vm.Set("setTimeout", func(call goja.FunctionCall) goja.Value {
		if cb, ok := goja.AssertFunction(call.Argument(0)); ok {
			delay := 0
			if len(call.Arguments) > 1 {
				delay = int(call.Argument(1).ToInteger())
			}
			js.mu.Lock()
			js.timerID++
			id := js.timerID
			t := time.AfterFunc(time.Duration(delay)*time.Millisecond, func() {
				js.jobQueue <- func() {
					js.mu.Lock()
					delete(js.timers, id)
					js.mu.Unlock()
					cb(goja.Undefined())
				}
			})
			js.timers[id] = t
			js.mu.Unlock()
			return vm.ToValue(id)
		}
		return goja.Undefined()
	})
	vm.Set("clearTimeout", func(call goja.FunctionCall) goja.Value {
		id := int(call.Argument(0).ToInteger())
		js.mu.Lock()
		defer js.mu.Unlock()
		if t, ok := js.timers[id]; ok {
			t.Stop()
			delete(js.timers, id)
		}
		return goja.Undefined()
	})
	window.Set("setTimeout", vm.Get("setTimeout"))
	window.Set("clearTimeout", vm.Get("clearTimeout"))

	// jQuery-like $
	vm.Set("$", func(call goja.FunctionCall) goja.Value {
		arg := call.Argument(0)
		if s, ok := arg.Export().(string); ok {
			if s == "document" {
				return doc
			}
			ns, _ := js.Root.Query(s)
			return js.wrapNodeList(ns)
		}
		if cb, ok := goja.AssertFunction(arg); ok {
			cb(goja.Undefined())
		}
		return doc
	})
	doc.Set("ready", func(call goja.FunctionCall) goja.Value {
		if cb, ok := goja.AssertFunction(call.Argument(0)); ok {
			cb(goja.Undefined())
		}
		return doc
	})

	// Fetch
	responseProto := js.protos["Response"]
	vm.Set("fetch", func(call goja.FunctionCall) goja.Value {
		input := call.Argument(0).String()
		promise, resolve, reject := vm.NewPromise()
		go func() {
			if js.Fetcher == nil {
				js.jobQueue <- func() { reject(vm.ToValue("Fetcher not shared")) }
				return
			}
			u, err := js.Fetcher.LinkedUrl(input)
			if err != nil {
				js.jobQueue <- func() { reject(vm.ToValue(err.Error())) }
				return
			}
			data, _, err := js.Fetcher.Get(u)
			if err != nil {
				js.jobQueue <- func() { reject(vm.ToValue(err.Error())) }
				return
			}
			js.jobQueue <- func() {
				resp := vm.NewObject()
				resp.SetPrototype(responseProto)
				resp.Set("_body", string(data))
				resp.Set("text", func(call goja.FunctionCall) goja.Value {
					p, res, _ := vm.NewPromise()
					res(vm.ToValue(string(data)))
					return vm.ToValue(p)
				})
				resolve(resp)
			}
		}()
		return vm.ToValue(promise)
	})
	window.Set("fetch", vm.Get("fetch"))

	// getComputedStyle
	cssStyleDeclProto := js.protos["CSSStyleDeclaration"]
	vm.Set("getComputedStyle", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.Argument(0))
		if n == nil {
			return goja.Null()
		}
		decl := vm.NewObject()
		decl.SetPrototype(cssStyleDeclProto)
		decl.Set("__node", call.Argument(0))
		return decl
	})
	window.Set("getComputedStyle", vm.Get("getComputedStyle"))

	// Named access on window
	proxyCtor, _ := goja.AssertConstructor(vm.Get("Proxy"))
	handler := vm.NewObject()
	handler.Set("get", func(call goja.FunctionCall) goja.Value {
		target := call.Argument(0).ToObject(vm)
		propVal := call.Argument(1)
		prop := propVal.String()
		log.Infof("Window Proxy GET: %s", prop)

		if val := target.Get(prop); val != nil && !goja.IsUndefined(val) {
			log.Infof("  found in target: %s", prop)
			return val
		}

		// Look up by element ID in document
		if js.Root != nil {
			if found := js.findByID(js.Root, prop); found != nil {
				log.Infof("  found by ID: %s", prop)
				return js.wrapNode(found)
			}
		}

		log.Infof("  NOT FOUND: %s", prop)
		return goja.Undefined()
	})
	windowProxy, _ := proxyCtor(nil, window, handler)
	vm.Set("window", windowProxy)
	vm.Set("self", windowProxy)
}

func (js *JS) initMiscPrototypes(createProto func(string, *goja.Object) *goja.Object) {
	vm := js.Runtime

	parserProto := createProto("DOMParser", nil)
	parserProto.Set("parseFromString", func(call goja.FunctionCall) goja.Value {
		str := call.Argument(0).String()
		mimeType := call.Argument(1).String()
		n := &nodes.Node{DomSubtree: &html.Node{Type: html.DocumentNode}, Wrappable: true}
		if mimeType == "text/html" {
			doc, _ := html.Parse(strings.NewReader(str))
			n = nodes.NewNodeTree(doc, style.Map{}, make(map[*html.Node]style.Map), nil)
		} else {
			// XML parsing shim
			doc, _ := html.Parse(strings.NewReader(str))
			n = nodes.NewNodeTree(doc, style.Map{}, make(map[*html.Node]style.Map), nil)
		}
		wrapped := js.wrapNode(n)
		wrapped.Set("__contentType", mimeType)
		return wrapped
	})

	serializerProto := createProto("XMLSerializer", nil)
	serializerProto.Set("serializeToString", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.Argument(0))
		if n == nil {
			return vm.ToValue("")
		}
		s, _ := n.OuterHTML()
		return vm.ToValue(s)
	})

	_ = createProto("Range", nil)
	_ = createProto("Headers", nil)
	_ = createProto("Request", nil)
	_ = createProto("Response", nil)
}
