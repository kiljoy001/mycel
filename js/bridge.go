package js

import (
	"encoding/base64"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/dop251/goja"
	"github.com/psilva261/mycel"
	log "github.com/psilva261/mycel/logger"
	"github.com/psilva261/mycel/nodes"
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
	doc := js.wrapNode(js.Root).ToObject(vm)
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

	opener := goja.Null()
	if js.Fetcher != nil && js.Fetcher.GetOpener() != nil {
		op := js.Fetcher.GetOpener()
		openerObj := vm.NewObject()
		openerObj.Set("postMessage", func(call goja.FunctionCall) goja.Value {
			msg := call.Argument(0)
			origin := call.Argument(1).String()
			// log.Infof("postMessage to opener: msg=%v origin=%s", msg, origin)
			op.PostMessage(msg.Export(), origin)
			return goja.Undefined()
		})
		// We might need to handle other properties of opener if necessary
		opener = openerObj
	}
	window.Set("opener", opener)

	// Location for main window
	loc := vm.NewObject()
	js.DefineAccessorProperty(loc, "href", func(call goja.FunctionCall) goja.Value {
		if js.Fetcher != nil && js.Fetcher.Origin() != nil {
			// If Origin() returns just origin (scheme+host), we might need full URL?
			// Fetcher.Origin() usually returns base.
			// But for WPT runner we need full URL including query.
			// If Fetcher tracks full URL, good. If not, we might need a way to get it.
			// For now, let's assume Fetcher.Origin returns what we need or we rely on what was loaded.
			return vm.ToValue(js.Fetcher.Origin().String())
		}
		return vm.ToValue("about:blank")
	}, nil)

	loc.Set("reload", func(call goja.FunctionCall) goja.Value {
		return goja.Undefined()
	})

	loc.Set("replace", func(call goja.FunctionCall) goja.Value {
		return goja.Undefined()
	})

	// Add search, pathname, etc based on Fetcher.Origin
	for _, prop := range []string{"search", "pathname", "hostname", "port", "protocol"} {
		p := prop
		js.DefineAccessorProperty(loc, p, func(call goja.FunctionCall) goja.Value {
			if js.Fetcher != nil && js.Fetcher.Origin() != nil {
				u := js.Fetcher.Origin()
				switch p {
				case "search":
					if u.RawQuery != "" {
						return vm.ToValue("?" + u.RawQuery)
					}
					return vm.ToValue("")
				case "pathname":
					return vm.ToValue(u.Path)
				case "hostname":
					return vm.ToValue(u.Hostname())
				case "port":
					return vm.ToValue(u.Port())
				case "protocol":
					return vm.ToValue(u.Scheme + ":")
				}
			}
			return vm.ToValue("")
		}, nil)
	}

	window.Set("location", loc)

	window.Set("open", func(call goja.FunctionCall) goja.Value {
		u := call.Argument(0).String()
		log.Infof("window.open called with url=%s", u)

		var newFetcher mycel.Fetcher
		if js.Fetcher != nil {
			var err error
			newFetcher, err = js.Fetcher.OpenWindow(u)
			if err != nil {
				log.Errorf("OpenWindow failed: %v", err)
			}
		}

		win := vm.NewObject()
		win.Set("window", win)
		win.Set("self", win)

		childLoc := vm.NewObject()
		childLoc.Set("__href", "")
		js.DefineAccessorProperty(childLoc, "href", func(call goja.FunctionCall) goja.Value {
			if newFetcher != nil && newFetcher.Origin() != nil {
				return vm.ToValue(newFetcher.Origin().String())
			}
			return childLoc.Get("__href")
		}, func(call goja.FunctionCall) goja.Value {
			href := call.Argument(0).String()
			childLoc.Set("__href", href)
			log.Infof("child window location set to: %s", href)
			if newFetcher != nil {
				newFetcher.Navigate(href)
			}
			return goja.Undefined()
		})
		win.Set("location", childLoc)

		win.Set("postMessage", func(call goja.FunctionCall) goja.Value {
			msg := call.Argument(0)
			origin := call.Argument(1).String()
			if newFetcher != nil {
				newFetcher.PostMessage(msg.Export(), origin)
			}
			return goja.Undefined()
		})

		win.Set("close", func(call goja.FunctionCall) goja.Value {
			log.Infof("window.close called on child window")
			if newFetcher != nil {
				if err := newFetcher.Close(); err != nil {
					log.Errorf("window.close failed: %v", err)
				}
			}
			return goja.Undefined()
		})
		win.Set("opener", window)

		js.mu.Lock()
		js.OpenedWindows = append(js.OpenedWindows, win)
		js.mu.Unlock()

		return win
	})

	window.Set("postMessage", func(call goja.FunctionCall) goja.Value {
		// Trigger 'message' event on window
		msg := call.Argument(0)
		origin := "*"
		if len(call.Arguments) > 1 {
			origin = call.Arguments[1].String()
		}
		js.QueueJob(func() {
			event := vm.NewObject()
			if proto, ok := js.protos["Event"]; ok {
				event.SetPrototype(proto)
			}
			event.Set("_type", "message")
			event.Set("data", msg)
			event.Set("origin", origin)
			event.Set("source", window)
			js.dispatchEventJS(goja.FunctionCall{
				This:      window,
				Arguments: []goja.Value{event},
			})
		})
		return goja.Undefined()
	})

	// Global constructors
	for _, name := range []string{
		"Attr", "DocumentType", "EventTarget", "Node", "Element", "Document",
		"Text", "Comment", "CharacterData", "NodeList", "HTMLCollection",
		"XPathResult", "DOMParser", "XMLSerializer", "HTMLDocument", "XMLDocument",
		"DocumentFragment", "Range", "Headers", "Request", "Response", "HTMLElement", "XMLHttpRequest",
		"CSSStyleSheet", "CSSRule", "CSSStyleRule", "CSSMediaRule", "CSSGroupingRule", "CSSRuleList", "StyleSheetList",
	} {
		window.Set(name, vm.Get(name))
	}
	window.Set("CSS", vm.Get("CSS"))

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
	window.Set("ProgressEvent", vm.Get("ProgressEvent"))
	window.Set("DOMException", vm.Get("DOMException"))

	// customElements (minimal registry for compatibility)
	customDefs := make(map[string]goja.Value)
	customWaiters := make(map[string][]func())
	customElements := vm.NewObject()
	customElements.Set("define", func(call goja.FunctionCall) goja.Value {
		name := strings.ToLower(strings.TrimSpace(call.Argument(0).String()))
		if name == "" || !strings.Contains(name, "-") {
			panic(vm.NewTypeError("Custom element name must contain a hyphen"))
		}
		ctor := call.Argument(1)
		if _, ok := customDefs[name]; ok {
			js.throwDOMException("NotSupportedError", "Custom element already defined")
			return goja.Undefined()
		}
		if _, ok := goja.AssertFunction(ctor); !ok {
			panic(vm.NewTypeError("Custom element constructor is not a function"))
		}
		customDefs[name] = ctor
		if waiters, ok := customWaiters[name]; ok {
			delete(customWaiters, name)
			for _, resolve := range waiters {
				resolve()
			}
		}
		return goja.Undefined()
	})
	customElements.Set("get", func(call goja.FunctionCall) goja.Value {
		name := strings.ToLower(strings.TrimSpace(call.Argument(0).String()))
		if ctor, ok := customDefs[name]; ok {
			return ctor
		}
		return goja.Undefined()
	})
	customElements.Set("whenDefined", func(call goja.FunctionCall) goja.Value {
		name := strings.ToLower(strings.TrimSpace(call.Argument(0).String()))
		promise, resolve, _ := vm.NewPromise()
		if _, ok := customDefs[name]; ok {
			resolve(goja.Undefined())
		} else {
			customWaiters[name] = append(customWaiters[name], func() {
				resolve(goja.Undefined())
			})
		}
		return vm.ToValue(promise)
	})
	customElements.Set("upgrade", func(call goja.FunctionCall) goja.Value {
		return goja.Undefined()
	})
	window.Set("customElements", customElements)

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
	window.Set("dispatchEvent", js.dispatchEventJS)

	// Blob
	window.Set("Blob", func(call goja.ConstructorCall) *goja.Object {
		blob := vm.NewObject()
		blob.Set("size", 0)
		blob.Set("type", "")
		return blob
	})

	// FormData
	window.Set("FormData", vm.Get("FormData"))

	// URL static methods
	urlCtor := vm.Get("URL").ToObject(vm)
	urlCtor.Set("createObjectURL", func(call goja.FunctionCall) goja.Value {
		return vm.ToValue("blob:mjolnir")
	})
	urlCtor.Set("revokeObjectURL", func(call goja.FunctionCall) goja.Value {
		return goja.Undefined()
	})

	// HTML elements
	htmlElements := []string{
		"HTMLHtmlElement", "HTMLHeadElement", "HTMLTitleElement", "HTMLMetaElement",
		"HTMLLinkElement", "HTMLStyleElement", "HTMLBaseElement", "HTMLBodyElement", "HTMLHeadingElement",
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

	// Table polyfill
	if proto, ok := js.protos["HTMLTableElement"]; ok {
		js.DefineAccessorProperty(proto, "tBodies", func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			ret := vm.NewObject()
			length := 0
			if n != nil {
				for _, c := range n.Children {
					if c.Type() == html.ElementNode && c.Data() == "tbody" {
						ret.Set(strconv.Itoa(length), js.wrapNode(c))
						length++
					}
				}
			}
			ret.Set("length", length)
			return ret
		}, nil)
	}

	window.Set("Selection", vm.Get("Selection"))
	window.Set("Range", vm.Get("Range"))
	window.Set("getSelection", func(call goja.FunctionCall) goja.Value {
		return js.getSelection(call)
	})

	window.Set("MutationObserver", func(call goja.ConstructorCall) *goja.Object {
		callback := call.Argument(0)
		obj := vm.NewObject()
		obj.Set("__callback", callback)

		obj.Set("observe", func(call goja.FunctionCall) goja.Value {
			target := call.Argument(0)
			_ = call.Argument(1).ToObject(vm) // options

			n := js.unwrapNode(target)
			if n == nil {
				return goja.Undefined()
			}

			js.mu.Lock()
			// Check if already observing
			found := false
			for _, obs := range js.activeObservers {
				if obs == obj {
					found = true
					break
				}
			}
			if !found {
				js.activeObservers = append(js.activeObservers, obj)
			}
			js.mu.Unlock()

			return goja.Undefined()
		})

		obj.Set("disconnect", func(call goja.FunctionCall) goja.Value {
			js.mu.Lock()
			defer js.mu.Unlock()
			for i, obs := range js.activeObservers {
				if obs == obj {
					js.activeObservers = append(js.activeObservers[:i], js.activeObservers[i+1:]...)
					break
				}
			}
			return goja.Undefined()
		})

		obj.Set("takeRecords", func(call goja.FunctionCall) goja.Value {
			return vm.ToValue([]interface{}{})
		})

		if proto, ok := js.protos["MutationObserver"]; ok {
			obj.SetPrototype(proto)
		}
		return obj
	})

	vm.RunString(`AbortController = function() { return _create_AbortController(); };`)
	window.Set("AbortController", vm.Get("AbortController"))
	vm.RunString(`AbortSignal = function() { throw new TypeError("Illegal constructor"); };`)
	window.Set("AbortSignal", vm.Get("AbortSignal"))
	window.Set("Worker", vm.Get("Worker"))
	window.Set("DOMParser", vm.Get("DOMParser"))
	window.Set("XMLSerializer", vm.Get("XMLSerializer"))

	// ES2020 collections - goja has these built-in, just need to expose them
	window.Set("BigInt", vm.Get("BigInt"))
	window.Set("Map", vm.Get("Map"))
	window.Set("Set", vm.Get("Set"))
	window.Set("WeakMap", vm.Get("WeakMap"))
	window.Set("WeakSet", vm.Get("WeakSet"))
	window.Set("Proxy", vm.Get("Proxy"))
	window.Set("Reflect", vm.Get("Reflect"))
	window.Set("Symbol", vm.Get("Symbol"))
	window.Set("BigInt64Array", vm.Get("BigInt64Array"))
	window.Set("BigUint64Array", vm.Get("BigUint64Array"))
	window.Set("SIMD", vm.Get("SIMD"))

	navigator := vm.NewObject()
	navigator.Set("userAgent", "Mycel/1.0 (Plan 9; 9front)")
	navigator.Set("language", "en-US")
	navigator.Set("onLine", true)
	navigator.Set("hardwareConcurrency", 4)
	vm.Set("navigator", navigator)
	window.Set("navigator", navigator)

	// Storage
	js.loadLocalStorage()
	window.Set("localStorage", js.createStorage(vm, js.localStorage))
	window.Set("sessionStorage", js.createStorage(vm, js.sessionStorage))

	// Base64
	window.Set("btoa", func(call goja.FunctionCall) goja.Value {
		s := call.Argument(0).String()
		return vm.ToValue(base64.StdEncoding.EncodeToString([]byte(s)))
	})
	window.Set("atob", func(call goja.FunctionCall) goja.Value {
		s := call.Argument(0).String()
		b, err := base64.StdEncoding.DecodeString(s)
		if err != nil {
			panic(vm.NewTypeError("atob: invalid base64"))
		}
		return vm.ToValue(string(b))
	})

	// Window properties
	window.DefineAccessorProperty("innerWidth",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			return vm.ToValue(js.Width)
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)
	window.DefineAccessorProperty("innerHeight",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			return vm.ToValue(js.Height)
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)
	window.Set("outerWidth", vm.ToValue(js.Width))
	window.Set("outerHeight", vm.ToValue(js.Height))
	window.Set("devicePixelRatio", 1.0)

	screen := vm.NewObject()
	screen.DefineAccessorProperty("width",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			return vm.ToValue(js.Width)
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)
	screen.DefineAccessorProperty("height",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			return vm.ToValue(js.Height)
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)
	screen.DefineAccessorProperty("availWidth",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			return vm.ToValue(js.Width)
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)
	screen.DefineAccessorProperty("availHeight",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			return vm.ToValue(js.Height)
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)
	screen.Set("colorDepth", 24)
	screen.Set("pixelDepth", 24)
	window.Set("screen", screen)

	location := vm.NewObject()
	if js.Fetcher != nil && js.Fetcher.Origin() != nil {
		orig := js.Fetcher.Origin()
		location.Set("href", orig.String())
		location.Set("protocol", orig.Scheme+":")
		location.Set("host", orig.Host)
		location.Set("hostname", orig.Hostname())
		location.Set("port", orig.Port())
		path := orig.Path
		if path == "" {
			path = "/"
		}
		location.Set("pathname", path)
		search := ""
		if orig.RawQuery != "" {
			search = "?" + orig.RawQuery
		}
		location.Set("search", search)
		hash := ""
		if orig.Fragment != "" {
			hash = "#" + orig.Fragment
		}
		location.Set("hash", hash)
		location.Set("origin", orig.Scheme+"://"+orig.Host)
	} else {
		location.Set("href", "http://localhost/")
		location.Set("protocol", "http:")
		location.Set("host", "localhost")
		location.Set("hostname", "localhost")
		location.Set("port", "")
		location.Set("pathname", "/")
		location.Set("search", "")
		location.Set("hash", "")
		location.Set("origin", "http://localhost")
	}
	vm.Set("location", location)
	doc.Set("location", location)
	window.Set("location", location)

	// performance
	performance := vm.NewObject()
	performance.Set("now", func(call goja.FunctionCall) goja.Value {
		ns := time.Now().UnixNano()
		coarseNs := (ns / 5000) * 5000
		return vm.ToValue(float64(coarseNs) / 1e6)
	})
	performance.Set("mark", func(call goja.FunctionCall) goja.Value { return goja.Undefined() })
	performance.Set("measure", func(call goja.FunctionCall) goja.Value { return goja.Undefined() })
	performance.Set("getEntries", func(call goja.FunctionCall) goja.Value { return vm.ToValue([]any{}) })
	vm.Set("performance", performance)
	window.Set("performance", performance)

	// XMLHttpRequest
	vm.RunString(`window.XMLHttpRequest = function() { return __XMLHttpRequestFactory(); };`)
	window.Set("XMLHttpRequest", vm.Get("XMLHttpRequest"))

	history := vm.NewObject()
	js.DefineAccessorProperty(history, "state", func(call goja.FunctionCall) goja.Value {
		js.mu.Lock()
		defer js.mu.Unlock()
		if js.historyIndex >= 0 && js.historyIndex < len(js.historyStack) {
			return js.historyStack[js.historyIndex].state
		}
		return goja.Null()
	}, nil)

	js.DefineAccessorProperty(history, "length", func(call goja.FunctionCall) goja.Value {
		js.mu.Lock()
		defer js.mu.Unlock()
		return vm.ToValue(len(js.historyStack))
	}, nil)

	history.Set("pushState", func(call goja.FunctionCall) goja.Value {
		state := call.Argument(0)
		title := ""
		if len(call.Arguments) > 1 {
			title = call.Argument(1).String()
		}
		urlStr := ""
		if len(call.Arguments) > 2 {
			urlStr = call.Argument(2).String()
		}

		js.mu.Lock()
		defer js.mu.Unlock()

		currentURL := js.historyStack[js.historyIndex].url
		var resolvedURL *url.URL
		if urlStr != "" {
			parsed, err := url.Parse(urlStr)
			if err != nil {
				js.throwDOMException("SyntaxError", "Invalid URL")
				return goja.Undefined()
			}
			resolvedURL = currentURL.ResolveReference(parsed)
		} else {
			resolvedURL = currentURL
		}

		if !sameOrigin(currentURL, resolvedURL) {
			js.throwDOMException("SecurityError", "Cannot navigate to a different origin using history API")
			return goja.Undefined()
		}

		js.historyStack = append(js.historyStack[:js.historyIndex+1], historyEntry{
			state: state,
			title: title,
			url:   resolvedURL,
		})
		js.historyIndex = len(js.historyStack) - 1

		js.updateLocation(resolvedURL)
		return goja.Undefined()
	})

	history.Set("replaceState", func(call goja.FunctionCall) goja.Value {
		state := call.Argument(0)
		title := ""
		if len(call.Arguments) > 1 {
			title = call.Argument(1).String()
		}
		urlStr := ""
		if len(call.Arguments) > 2 {
			urlStr = call.Argument(2).String()
		}

		js.mu.Lock()
		defer js.mu.Unlock()

		currentURL := js.historyStack[js.historyIndex].url
		var resolvedURL *url.URL
		if urlStr != "" {
			parsed, err := url.Parse(urlStr)
			if err != nil {
				js.throwDOMException("SyntaxError", "Invalid URL")
				return goja.Undefined()
			}
			resolvedURL = currentURL.ResolveReference(parsed)
		} else {
			resolvedURL = currentURL
		}

		if !sameOrigin(currentURL, resolvedURL) {
			js.throwDOMException("SecurityError", "Cannot navigate to a different origin using history API")
			return goja.Undefined()
		}

		js.historyStack[js.historyIndex] = historyEntry{
			state: state,
			title: title,
			url:   resolvedURL,
		}

		js.updateLocation(resolvedURL)
		return goja.Undefined()
	})

	history.Set("back", func(call goja.FunctionCall) goja.Value {
		js.navigateHistory(-1)
		return goja.Undefined()
	})

	history.Set("forward", func(call goja.FunctionCall) goja.Value {
		js.navigateHistory(1)
		return goja.Undefined()
	})

	history.Set("go", func(call goja.FunctionCall) goja.Value {
		delta := 0
		if len(call.Arguments) > 0 {
			delta = int(call.Argument(0).ToInteger())
		}
		js.navigateHistory(delta)
		return goja.Undefined()
	})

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
				js.QueueJob(func() {
					js.mu.Lock()
					delete(js.timers, id)
					js.mu.Unlock()
					cb(goja.Undefined())
				})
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
	vm.Set("setInterval", func(call goja.FunctionCall) goja.Value {
		if cb, ok := goja.AssertFunction(call.Argument(0)); ok {
			delay := time.Duration(call.Argument(1).ToInteger()) * time.Millisecond
			if delay < 4*time.Millisecond {
				delay = 4 * time.Millisecond
			}
			js.mu.Lock()
			js.timerID++
			id := js.timerID
			var f func()
			f = func() {
				js.QueueJob(func() {
					cb(goja.Undefined())
					js.mu.Lock()
					if _, ok := js.timers[id]; ok {
						js.timers[id] = time.AfterFunc(delay, f)
					}
					js.mu.Unlock()
				})
			}
			js.timers[id] = time.AfterFunc(delay, f)
			js.mu.Unlock()
			return vm.ToValue(id)
		}
		return goja.Undefined()
	})
	vm.Set("clearInterval", vm.Get("clearTimeout"))
	vm.Set("queueMicrotask", func(call goja.FunctionCall) goja.Value {
		if cb, ok := goja.AssertFunction(call.Argument(0)); ok {
			js.QueueMicrotask(func() {
				cb(goja.Undefined())
			})
		}
		return goja.Undefined()
	})

	window.Set("setTimeout", vm.Get("setTimeout"))
	window.Set("clearTimeout", vm.Get("clearTimeout"))
	window.Set("setInterval", vm.Get("setInterval"))
	window.Set("clearInterval", vm.Get("clearInterval"))
	window.Set("queueMicrotask", vm.Get("queueMicrotask"))

	window.Set("scrollTo", func(call goja.FunctionCall) goja.Value { return goja.Undefined() })
	window.Set("scrollBy", func(call goja.FunctionCall) goja.Value { return goja.Undefined() })
	window.Set("scroll", func(call goja.FunctionCall) goja.Value { return goja.Undefined() })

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
				js.QueueJob(func() { reject(vm.ToValue("Fetcher not shared")) })
				return
			}
			u, err := js.Fetcher.LinkedUrl(input)
			if err != nil {
				js.QueueJob(func() { reject(vm.ToValue(err.Error())) })
				return
			}
			data, _, err := js.Fetcher.Get(u)
			// For now, assume success if no error
			status := 200
			statusText := "OK"
			if err != nil {
				status = 500
				statusText = "Internal Server Error"
				// We don't reject on 500 in fetch API, we only reject on network failure
				// But our Fetcher.Get combines them. For now let's just treat err as failure.
				js.QueueJob(func() { reject(vm.ToValue(err.Error())) })
				return
			}
			js.QueueJob(func() {
				resp := vm.NewObject()
				resp.SetPrototype(responseProto)
				resp.Set("_body", string(data))
				resp.Set("status", status)
				resp.Set("ok", status >= 200 && status < 300)
				resp.Set("statusText", statusText)
				resp.Set("text", func(call goja.FunctionCall) goja.Value {
					p, res, _ := vm.NewPromise()
					res(vm.ToValue(string(data)))
					return vm.ToValue(p)
				})
				resolve(resp)
			})
		}()
		return vm.ToValue(promise)
	})
	window.Set("fetch", vm.Get("fetch"))

	// getComputedStyle
	vm.Set("getComputedStyle", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.Argument(0))
		if n == nil {
			return goja.Null()
		}
		return js.wrapCSSStyleDeclaration(n, true)
	})
	window.Set("getComputedStyle", vm.Get("getComputedStyle"))

	// matchMedia
	window.Set("matchMedia", func(call goja.FunctionCall) goja.Value {
		// Stub: always return a MediaQueryList that doesn't match for now
		mql := vm.NewObject()
		mql.Set("matches", false)
		mql.Set("media", call.Argument(0).String())
		mql.Set("onchange", goja.Null())
		mql.Set("addListener", func(call goja.FunctionCall) goja.Value { return goja.Undefined() })
		mql.Set("removeListener", func(call goja.FunctionCall) goja.Value { return goja.Undefined() })
		mql.Set("addEventListener", func(call goja.FunctionCall) goja.Value { return goja.Undefined() })
		mql.Set("removeEventListener", func(call goja.FunctionCall) goja.Value { return goja.Undefined() })
		return mql
	})

	// Animation frames
	window.Set("requestAnimationFrame", func(call goja.FunctionCall) goja.Value {
		if cb, ok := goja.AssertFunction(call.Argument(0)); ok {
			js.mu.Lock()
			js.timerID++
			id := js.timerID
			js.mu.Unlock()
			js.QueueJob(func() {
				cb(goja.Undefined(), vm.ToValue(float64(time.Now().UnixNano())/1e6))
			})
			return vm.ToValue(id)
		}
		return goja.Undefined()
	})
	window.Set("cancelAnimationFrame", func(call goja.FunctionCall) goja.Value {
		return goja.Undefined()
	})
}

func (js *JS) initMiscPrototypes(createProto func(string, *goja.Object) *goja.Object) {
	js.initDOMImplementationPrototype(createProto)

	_ = createProto("Range", nil)
	_ = createProto("Headers", nil)
	_ = createProto("Request", nil)
	_ = createProto("Response", nil)
}

func sameOrigin(u1, u2 *url.URL) bool {
	if u1 == nil || u2 == nil {
		return true
	}
	return u1.Scheme == u2.Scheme && u1.Host == u2.Host
}
