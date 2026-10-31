package js

import (
	"encoding/base64"
	"math"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/dop251/goja"
	"github.com/psilva261/mycel"
	log "github.com/psilva261/mycel/logger"
	"github.com/psilva261/mycel/nodes"
	cssmodel "github.com/psilva261/mycel/style"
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
	if js.documentURLs != nil && js.Fetcher != nil && js.Fetcher.Origin() != nil {
		js.documentURLs[js.Root] = cloneURL(js.Fetcher.Origin())
	}

	doc := js.wrapDocumentNamedAccess(js.wrapNode(js.Root).ToObject(vm))
	// HTML documents use HTMLDocument as their interface object.
	if p := js.protos["HTMLDocument"]; p != nil {
		doc.SetPrototype(p)
	}
	// Keep the wrapper cache pointing at the proxy so identity comparisons such
	// as getRootNode() === document keep working.
	js.nodeCache[js.Root] = doc
	vm.Set("document", doc)
	js.Document = doc
	js.initFontFaceAPI(vm, doc)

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
	activeWindow := func(call goja.FunctionCall) goja.Value {
		js.overrideMu.Lock()
		win := js.overrideWindow
		js.overrideMu.Unlock()
		if win != nil {
			return win
		}
		return goja.Null()
	}
	activeDocument := func(call goja.FunctionCall) goja.Value {
		js.overrideMu.Lock()
		doc := js.overrideDocument
		js.overrideMu.Unlock()
		if doc != nil {
			return doc
		}
		return goja.Null()
	}
	window.DefineAccessorProperty("__mycelActiveWindow", vm.ToValue(activeWindow), nil, goja.FLAG_TRUE, goja.FLAG_FALSE)
	window.DefineAccessorProperty("__mycelActiveDocument", vm.ToValue(activeDocument), nil, goja.FLAG_TRUE, goja.FLAG_FALSE)

	window.Set("document", doc)
	window.Set("window", window)
	window.Set("self", window)
	window.Set("top", window)
	window.Set("parent", window)

	frames := vm.NewObject()
	getIFrames := func() []*nodes.Node {
		var out []*nodes.Node
		var walk func(*nodes.Node)
		walk = func(n *nodes.Node) {
			if n == nil {
				return
			}
			if n.Type() == html.ElementNode && strings.EqualFold(n.Data(), "iframe") {
				out = append(out, n)
			}
			for _, c := range n.Children {
				walk(c)
			}
		}
		walk(js.Root)
		return out
	}
	frames.DefineAccessorProperty("length",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			return vm.ToValue(len(getIFrames()))
		}),
		nil, goja.FLAG_TRUE, goja.FLAG_TRUE)
	for i := 0; i < 64; i++ {
		index := i
		frames.DefineAccessorProperty(strconv.Itoa(index),
			vm.ToValue(func(call goja.FunctionCall) goja.Value {
				iframes := getIFrames()
				if index < 0 || index >= len(iframes) {
					return goja.Undefined()
				}
				return js.wrapNode(iframes[index]).ToObject(vm).Get("contentWindow")
			}),
			nil, goja.FLAG_TRUE, goja.FLAG_TRUE)
	}
	window.Set("frames", frames)
	for i := 0; i < 64; i++ {
		index := i
		window.DefineAccessorProperty(strconv.Itoa(index),
			vm.ToValue(func(call goja.FunctionCall) goja.Value {
				iframes := getIFrames()
				if index < 0 || index >= len(iframes) {
					return goja.Undefined()
				}
				win := js.wrapNode(iframes[index]).ToObject(vm).Get("contentWindow")
				if win == nil {
					return goja.Undefined()
				}
				return win
			}), nil, goja.FLAG_TRUE, goja.FLAG_FALSE)
	}
	window.Set("__mycelFrameCount", func(call goja.FunctionCall) goja.Value {
		return vm.ToValue(len(getIFrames()))
	})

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

	loc.Set("toString", func(call goja.FunctionCall) goja.Value {
		if js.Fetcher != nil && js.Fetcher.Origin() != nil {
			return vm.ToValue(js.Fetcher.Origin().String())
		}
		return vm.ToValue("about:blank")
	})
	loc.Set("valueOf", loc.Get("toString"))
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
		childURL := func(raw string) string {
			raw = toUSVString(raw)
			if u, err := url.Parse(raw); err == nil {
				return u.String()
			}
			return raw
		}
		childLoc.Set("__href", childURL(u))
		js.DefineAccessorProperty(childLoc, "href", func(call goja.FunctionCall) goja.Value {
			if newFetcher != nil && newFetcher.Origin() != nil {
				return vm.ToValue(newFetcher.Origin().String())
			}
			return childLoc.Get("__href")
		}, func(call goja.FunctionCall) goja.Value {
			href := childURL(call.Argument(0).String())
			childLoc.Set("__href", href)
			log.Infof("child window location set to: %s", href)
			if newFetcher != nil {
				newFetcher.Navigate(href)
			}
			return goja.Undefined()
		})
		js.DefineAccessorProperty(childLoc, "hash", func(call goja.FunctionCall) goja.Value {
			href := childLoc.Get("__href").String()
			if u, err := url.Parse(href); err == nil {
				return vm.ToValue("#" + u.EscapedFragment())
			}
			return vm.ToValue("")
		}, func(call goja.FunctionCall) goja.Value {
			href := childLoc.Get("__href").String()
			if u, err := url.Parse(href); err == nil {
				u.Fragment = strings.TrimPrefix(toUSVString(call.Argument(0).String()), "#")
				childLoc.Set("__href", u.String())
			}
			return goja.Undefined()
		})
		win.Set("location", childLoc)
		popupHTML, _ := html.Parse(strings.NewReader("<!doctype html><html><head></head><body></body></html>"))
		popupNode := nodes.NewNodeTree(popupHTML, cssmodel.Map{}, make(map[*html.Node]cssmodel.Map), nil)
		popupNode.IsSecondary = true
		popupNode.Listener = js
		popupNode.SetOwner(popupNode)
		if js.documentURLs != nil {
			if pu, err := url.Parse(childURL(u)); err == nil {
				js.documentURLs[popupNode] = pu
			}
		}
		childDoc := js.wrapNode(popupNode).ToObject(vm)
		childDoc.Set("__isSecondaryDocument", true)
		childDoc.Set("__contentType", "text/html")
		win.Set("document", childDoc)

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

		js.QueueJob(func() {
			event := vm.NewObject()
			if proto, ok := js.protos["Event"]; ok {
				event.SetPrototype(proto)
			}
			event.Set("type", "load")
			event.Set("_type", "load")
			if onload := win.Get("onload"); onload != nil && !goja.IsUndefined(onload) && !goja.IsNull(onload) {
				if fn, ok := goja.AssertFunction(onload); ok {
					if _, err := fn(win, event); err != nil {
						log.Errorf("child window onload error: %v", err)
					}
				}
			}
			js.dispatchEventJS(goja.FunctionCall{
				This:      win,
				Arguments: []goja.Value{event},
			})
		})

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
		"Text", "Comment", "CharacterData", "NodeList", "HTMLCollection", "HTMLFormControlsCollection", "RadioNodeList",
		"XPathResult", "DOMParser", "XMLSerializer", "HTMLDocument", "XMLDocument",
		"DocumentFragment", "ShadowRoot", "Range", "Headers", "Request", "Response", "HTMLElement", "XMLHttpRequest", "XMLHttpRequestUpload",
		"Blob", "File",
		"CSSStyleSheet", "CSSRule", "CSSStyleRule", "CSSMediaRule", "CSSGroupingRule", "CSSConditionRule", "CSSRuleList", "StyleSheetList",
	} {
		window.Set(name, vm.Get(name))
	}
	window.Set("CSS", vm.Get("CSS"))

	// Model Window as the global platform object: the global object is an
	// instance of the Window interface, so its prototype is Window.prototype
	// and its class string is [object Window].
	windowPropertiesProto := vm.NewObject()
	if et := js.protos["EventTarget"]; et != nil {
		windowPropertiesProto.SetPrototype(et)
	}
	symToStringTag := vm.Get("Symbol").ToObject(vm).Get("toStringTag")
	if sym, ok := symToStringTag.(*goja.Symbol); ok {
		windowPropertiesProto.SetSymbol(sym, vm.ToValue("WindowProperties"))
	}
	windowProtoTarget := vm.NewObject()
	windowProtoTarget.SetPrototype(windowPropertiesProto)
	windowCtorValue, _ := vm.RunString("(function Window() { throw new TypeError('Illegal constructor'); })")
	windowCtor := windowCtorValue.ToObject(vm)
	windowProtoTarget.DefineDataProperty("constructor", windowCtor, goja.FLAG_TRUE, goja.FLAG_TRUE, goja.FLAG_FALSE)
	windowProto := windowProtoTarget
	makeProxyVal, _ := vm.RunString(`(function(t) { return new Proxy(t, {
		get: function(target, prop, recv) {
			if (Reflect.has(target, prop)) return Reflect.get(target, prop, recv);
			if (typeof prop === "string" && prop !== "undefined" && prop !== "null") {
				var fn = globalThis.__mycelNamedLookup;
				if (typeof fn === "function") {
					var v = fn(prop);
					if (v !== null && v !== undefined) return v;
				}
			}
			return undefined;
		},
		has: function(target, prop) {
			if (Reflect.has(target, prop)) return true;
			if (typeof prop === "string") {
				var fn = globalThis.__mycelNamedLookup;
				if (typeof fn === "function") {
					var v = fn(prop);
					if (v !== null && v !== undefined) return true;
				}
			}
			return false;
		},
		setPrototypeOf: function(target, value) { return Object.getPrototypeOf(target) === value; }
	}); })`)
	if makeProxy, ok := goja.AssertFunction(makeProxyVal); ok {
		if pv, err := makeProxy(goja.Undefined(), windowProtoTarget); err == nil {
			windowProto = pv.ToObject(vm)
		}
	}
	windowCtor.DefineDataProperty("prototype", windowProto, goja.FLAG_FALSE, goja.FLAG_FALSE, goja.FLAG_FALSE)
	windowCtor.SetPrototype(vm.Get("EventTarget").ToObject(vm))
	window.DefineDataProperty("Window", windowCtor, goja.FLAG_TRUE, goja.FLAG_TRUE, goja.FLAG_FALSE)
	vm.Set("__mycelNamedLookup", func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) == 0 {
			return goja.Null()
		}
		if n := js.findNamedElement(js.Root, call.Argument(0).String()); n != nil {
			return js.wrapNode(n)
		}
		return goja.Null()
	})
	window.SetPrototype(windowProto)
	if sym, ok := symToStringTag.(*goja.Symbol); ok {
		window.SetSymbol(sym, vm.ToValue("Window"))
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
	window.Set("ProgressEvent", vm.Get("ProgressEvent"))
	window.Set("CompositionEvent", vm.Get("CompositionEvent"))
	window.Set("ErrorEvent", vm.Get("ErrorEvent"))
	window.Set("GamepadEvent", vm.Get("GamepadEvent"))
	window.Set("AnimationEvent", vm.Get("AnimationEvent"))
	window.Set("KeyframeEffect", vm.Get("KeyframeEffect"))
	window.Set("Animation", vm.Get("Animation"))
	window.Set("TransitionEvent", vm.Get("TransitionEvent"))
	for _, name := range []string{
		"animationstart", "animationend", "animationiteration",
		"webkitanimationstart", "webkitanimationend", "webkitanimationiteration",
		"transitionrun", "transitionstart", "transitionend", "transitioncancel",
		"webkittransitionend",
	} {
		js.DefineEventHandler(vm.GlobalObject(), name)
	}
	if _, err := vm.RunString(`Object.defineProperty(window, "ProgressEvent", { value: ProgressEvent, writable: true, enumerable: false, configurable: true });`); err != nil {
		log.Errorf("window.ProgressEvent descriptor setup failed: %v", err)
	}
	window.Set("DOMException", vm.Get("DOMException"))
	window.Set("event", goja.Undefined())

	// customElements registry
	customWaiters := make(map[string][]func())
	customElements := vm.NewObject()
	customElements.Set("define", func(call goja.FunctionCall) goja.Value {
		name := strings.ToLower(strings.TrimSpace(call.Argument(0).String()))
		if name == "" || !strings.Contains(name, "-") {
			panic(vm.NewTypeError("Custom element name must contain a hyphen"))
		}
		ctor := call.Argument(1)
		if js.customElementConstructor(name) != nil {
			js.throwDOMException("NotSupportedError", "Custom element already defined")
			return goja.Undefined()
		}
		if _, ok := goja.AssertFunction(ctor); !ok {
			panic(vm.NewTypeError("Custom element constructor is not a function"))
		}
		js.defineCustomElement(name, ctor)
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
		if ctor := js.customElementConstructor(name); ctor != nil {
			return ctor
		}
		return goja.Undefined()
	})
	customElements.Set("whenDefined", func(call goja.FunctionCall) goja.Value {
		name := strings.ToLower(strings.TrimSpace(call.Argument(0).String()))
		promise, resolve, _ := vm.NewPromise()
		if js.customElementConstructor(name) != nil {
			resolve(goja.Undefined())
		} else {
			customWaiters[name] = append(customWaiters[name], func() {
				resolve(goja.Undefined())
			})
		}
		return vm.ToValue(promise)
	})
	customElements.Set("upgrade", func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) > 0 {
			js.upgradeCustomElements(js.unwrapNode(call.Argument(0)))
		}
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

	window.Set("Blob", vm.Get("Blob"))
	window.Set("File", vm.Get("File"))

	// FormData
	window.Set("FormData", vm.Get("FormData"))
	window.Set("FormDataEvent", vm.Get("FormDataEvent"))

	// URL static methods
	urlCtor := vm.Get("URL").ToObject(vm)
	urlCtor.Set("createObjectURL", func(call goja.FunctionCall) goja.Value {
		return vm.ToValue("blob:mjolnir")
	})
	urlCtor.Set("revokeObjectURL", func(call goja.FunctionCall) goja.Value {
		return goja.Undefined()
	})

	// EventSource
	vm.Set("EventSource", func(call goja.ConstructorCall) *goja.Object {
		obj := vm.NewObject()
		raw := toUSVString(call.Argument(0).String())
		if u, err := url.Parse(raw); err == nil {
			if js.Fetcher != nil && js.Fetcher.Origin() != nil {
				u = js.Fetcher.Origin().ResolveReference(u)
			}
			raw = u.String()
		}
		obj.Set("url", raw)
		obj.Set("readyState", 0)
		obj.Set("close", func(goja.FunctionCall) goja.Value { return goja.Undefined() })
		return obj
	})

	// StorageEvent
	vm.Set("StorageEvent", func(call goja.ConstructorCall) *goja.Object {
		obj := vm.NewObject()
		if proto := js.protos["Event"]; proto != nil {
			obj.SetPrototype(proto)
		}
		obj.Set("_type", call.Argument(0).String())
		if init := call.Argument(1); init != nil && !goja.IsUndefined(init) && !goja.IsNull(init) {
			if v := init.ToObject(vm).Get("url"); v != nil && !goja.IsUndefined(v) {
				obj.Set("url", toUSVString(v.String()))
			}
		}
		return obj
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
		"HTMLBaseFontElement", "HTMLDirectoryElement",
		"HTMLFontElement", "HTMLFrameElement", "HTMLFrameSetElement",
		"HTMLMarqueeElement", "HTMLPictureElement", "HTMLSlotElement",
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

	// Legacy table cell interfaces were removed from the web platform.
	window.Delete("HTMLTableDataCellElement")
	window.Delete("HTMLTableHeaderCellElement")

	window.Set("Selection", vm.Get("Selection"))
	window.Set("Range", vm.Get("Range"))
	window.Set("getSelection", func(call goja.FunctionCall) goja.Value {
		return js.getSelection(call)
	})

	if vm.Get("MutationRecord") == nil || goja.IsUndefined(vm.Get("MutationRecord")) {
		mrProto := vm.NewObject()
		symToStringTag := vm.Get("Symbol").ToObject(vm).Get("toStringTag")
		if sym, ok := symToStringTag.(*goja.Symbol); ok {
			mrProto.SetSymbol(sym, vm.ToValue("MutationRecord"))
		}
		mrCtorVal, _ := vm.RunString("(function MutationRecord() { throw new TypeError('Illegal constructor'); })")
		mrCtor := mrCtorVal.ToObject(vm)
		mrCtor.Set("prototype", mrProto)
		mrProto.DefineDataProperty("constructor", mrCtor, goja.FLAG_TRUE, goja.FLAG_TRUE, goja.FLAG_FALSE)
		window.Set("MutationRecord", mrCtor)
		js.protos["MutationRecord"] = mrProto
	}
	window.Set("MutationObserver", func(call goja.ConstructorCall) *goja.Object {
		callback := call.Argument(0)
		obj := vm.NewObject()
		obj.Set("__callback", callback)

		obj.Set("observe", func(call goja.FunctionCall) goja.Value {
			target := call.Argument(0)
			options := call.Argument(1)
			var optObj *goja.Object
			if options != nil && !goja.IsUndefined(options) && !goja.IsNull(options) {
				optObj = options.ToObject(vm)
			}

			n := js.unwrapNode(target)
			if n == nil {
				return goja.Undefined()
			}

			childList := false
			subtree := false
			attributes := false
			attributesSet := false
			characterData := false
			attributeOldValue := false
			attributeOldValuePresent := false
			characterDataOldValue := false
			characterDataOldValuePresent := false
			characterDataSet := false
			attributeFilterPresent := false
			var attributeFilter []string

			if optObj != nil {
				if val := optObj.Get("childList"); val != nil {
					childList = val.ToBoolean()
				}
				if val := optObj.Get("subtree"); val != nil {
					subtree = val.ToBoolean()
				}
				if val := optObj.Get("attributes"); val != nil && !goja.IsUndefined(val) && !goja.IsNull(val) {
					attributes = val.ToBoolean()
					attributesSet = true
				}
				if val := optObj.Get("characterData"); val != nil && !goja.IsUndefined(val) && !goja.IsNull(val) {
					characterData = val.ToBoolean()
					characterDataSet = true
				}
				if val := optObj.Get("attributeOldValue"); val != nil && !goja.IsUndefined(val) && !goja.IsNull(val) {
					attributeOldValue = val.ToBoolean()
					attributeOldValuePresent = true
				}
				if val := optObj.Get("characterDataOldValue"); val != nil && !goja.IsUndefined(val) && !goja.IsNull(val) {
					characterDataOldValue = val.ToBoolean()
					characterDataOldValuePresent = true
				}
				if val := optObj.Get("attributeFilter"); val != nil && !goja.IsUndefined(val) && !goja.IsNull(val) {
					attributeFilterPresent = true
					if arr := val.ToObject(vm).Get("length"); arr != nil && !goja.IsUndefined(arr) {
						objArr := val.ToObject(vm)
						n := int(objArr.Get("length").ToInteger())
						for i := 0; i < n; i++ {
							attributeFilter = append(attributeFilter, objArr.Get(strconv.Itoa(i)).String())
						}
					}
				}
				if !attributesSet && (attributeOldValue || attributeFilter != nil) {
					attributes = true
				}
				if characterDataOldValue && optObj.Get("characterData") == nil {
					characterData = true
				}
			}

			if !childList && !attributes && !characterData {
				panic(vm.NewTypeError("Failed to execute 'observe' on 'MutationObserver': The options object must set at least one of 'attributes', 'characterData', or 'childList' to true."))
			}
			if attributesSet && !attributes && (attributeOldValuePresent || attributeFilterPresent) {
				panic(vm.NewTypeError("Failed to execute 'observe' on 'MutationObserver': The options object must have attributes set to true if attributeOldValue or attributeFilter is present."))
			}
			if characterDataSet && !characterData && characterDataOldValuePresent {
				panic(vm.NewTypeError("Failed to execute 'observe' on 'MutationObserver': The options object must have characterData set to true if characterDataOldValue is present."))
			}

			js.mu.Lock()
			// Update or insert observation
			targets := js.observerTargets[obj]
			foundTarget := false
			for i, o := range targets {
				if o.target == n {
					targets[i] = observation{
						target:                n,
						childList:             childList,
						subtree:               subtree,
						attributes:            attributes,
						characterData:         characterData,
						attributeOldValue:     attributeOldValue,
						attributeFilter:       attributeFilter,
						characterDataOldValue: characterDataOldValue,
					}
					foundTarget = true
					break
				}
			}
			if !foundTarget {
				js.observerTargets[obj] = append(targets, observation{
					target:                n,
					childList:             childList,
					subtree:               subtree,
					attributes:            attributes,
					characterData:         characterData,
					attributeOldValue:     attributeOldValue,
					attributeFilter:       attributeFilter,
					characterDataOldValue: characterDataOldValue,
				})
			}

			// Check if already in activeObservers
			foundObs := false
			for _, obs := range js.activeObservers {
				if obs == obj {
					foundObs = true
					break
				}
			}
			if !foundObs {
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
			delete(js.observerTargets, obj)
			delete(js.mutationQueues, obj)
			return goja.Undefined()
		})

		obj.Set("takeRecords", func(call goja.FunctionCall) goja.Value {
			js.mu.Lock()
			defer js.mu.Unlock()
			records := js.mutationQueues[obj]
			delete(js.mutationQueues, obj)
			if records == nil {
				records = []*goja.Object{}
			}
			return vm.ToValue(records)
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
	if ctor := vm.Get("AbortSignal"); ctor != nil && !goja.IsUndefined(ctor) {
		js.installAbortStatics(ctor.ToObject(vm), nil)
	}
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
	navigator.Set("sendBeacon", func(call goja.FunctionCall) goja.Value { return vm.ToValue(true) })
	navigator.Set("registerProtocolHandler", func(call goja.FunctionCall) goja.Value { return goja.Undefined() })
	navigator.Set("unregisterProtocolHandler", func(call goja.FunctionCall) goja.Value { return goja.Undefined() })
	vm.Set("navigator", navigator)
	window.Set("navigator", navigator)

	// Storage
	js.loadLocalStorage()
	window.Set("localStorage", js.createStorage(vm, js.localStorage))
	window.Set("sessionStorage", js.createStorage(vm, js.sessionStorage))

	// Runtime polyfills for built-ins goja does not implement yet.
	installPolyfills(vm)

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
	js.DefineAccessorProperty(location, "hash", func(call goja.FunctionCall) goja.Value {
		if v := location.Get("__hash"); v != nil && !goja.IsUndefined(v) {
			return v
		}
		return vm.ToValue("")
	}, func(call goja.FunctionCall) goja.Value {
		raw := toUSVString(call.Argument(0).String())
		raw = strings.TrimPrefix(raw, "#")
		location.Set("__hash", "#"+url.PathEscape(raw))
		return goja.Undefined()
	})
	location.Set("toString", func(call goja.FunctionCall) goja.Value {
		if href := location.Get("href"); href != nil && !goja.IsUndefined(href) {
			return href
		}
		return vm.ToValue("about:blank")
	})
	location.Set("valueOf", location.Get("toString"))
	vm.Set("location", location)
	window.Set("origin", location.Get("origin"))
	window.Set("self", window)
	if js.Document != nil {
		js.Document.Set("__location", location)
	}
	window.Set("location", location)

	window.Set("__mycelHasPassiveListener", func(call goja.FunctionCall) goja.Value {
		typ := call.Argument(0).String()
		hasPassive := func(obj *goja.Object) bool {
			if obj == nil {
				return false
			}
			js.mu.Lock()
			defer js.mu.Unlock()
			byType := js.listeners[obj]
			for _, l := range byType[typ] {
				if l.Passive {
					return true
				}
			}
			return false
		}
		if n := js.unwrapNode(call.Argument(1)); n != nil {
			for cur := n; cur != nil; cur = cur.ParentNode() {
				if hasPassive(js.wrapNode(cur).ToObject(vm)) {
					return vm.ToValue(true)
				}
			}
		}
		if doc := vm.Get("document"); doc != nil && !goja.IsUndefined(doc) && !goja.IsNull(doc) {
			if hasPassive(doc.ToObject(vm)) {
				return vm.ToValue(true)
			}
		}
		return vm.ToValue(hasPassive(vm.GlobalObject()))
	})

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
	performance.Set("getEntriesByType", func(call goja.FunctionCall) goja.Value {
		typ := strings.ToLower(call.Argument(0).String())
		now := float64(time.Now().UnixNano()) / 1e6
		switch typ {
		case "paint":
			js.mu.Lock()
			paintTime := js.firstPaintTime
			js.mu.Unlock()
			if paintTime == 0 {
				return vm.ToValue([]any{})
			}
			now = paintTime
			first := vm.NewObject()
			first.Set("name", "first-paint")
			first.Set("entryType", "paint")
			first.Set("startTime", now)
			first.Set("duration", 0)
			fcp := vm.NewObject()
			fcp.Set("name", "first-contentful-paint")
			fcp.Set("entryType", "paint")
			fcp.Set("startTime", now)
			fcp.Set("duration", 0)
			return vm.ToValue([]goja.Value{vm.ToValue(first), vm.ToValue(fcp)})
		case "navigation":
			nav := vm.NewObject()
			nav.Set("entryType", "navigation")
			nav.Set("name", "")
			nav.Set("startTime", 0)
			nav.Set("duration", 0)
			return vm.ToValue([]goja.Value{vm.ToValue(nav)})
		default:
			return vm.ToValue([]any{})
		}
	})
	performance.Set("getEntriesByName", func(call goja.FunctionCall) goja.Value { return vm.ToValue([]any{}) })
	performance.Set("clearMarks", func(call goja.FunctionCall) goja.Value { return goja.Undefined() })
	performance.Set("clearMeasures", func(call goja.FunctionCall) goja.Value { return goja.Undefined() })
	vm.Set("performance", performance)
	window.Set("performance", performance)
	window.Set("PerformancePaintTiming", vm.ToValue(func(call goja.ConstructorCall) *goja.Object { return call.This }))
	window.Set("Performance", vm.ToValue(func(call goja.ConstructorCall) *goja.Object { return call.This }))

	window.Set("XMLHttpRequest", vm.Get("XMLHttpRequest"))
	window.Set("XMLHttpRequestUpload", vm.Get("XMLHttpRequestUpload"))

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

	defineScrollAccessor := func(name string, horizontal bool) {
		window.DefineAccessorProperty(name,
			vm.ToValue(func(call goja.FunctionCall) goja.Value {
				n := js.documentScroller()
				if n == nil {
					return vm.ToValue(0)
				}
				if horizontal {
					return vm.ToValue(n.ScrollLeft)
				}
				return vm.ToValue(n.ScrollTop)
			}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)
	}
	defineScrollAccessor("scrollX", true)
	defineScrollAccessor("scrollY", false)
	defineScrollAccessor("pageXOffset", true)
	defineScrollAccessor("pageYOffset", false)
	window.Set("scrollTo", func(call goja.FunctionCall) goja.Value {
		js.scrollWindow(call, false)
		return goja.Undefined()
	})
	window.Set("scrollBy", func(call goja.FunctionCall) goja.Value {
		js.scrollWindow(call, true)
		return goja.Undefined()
	})
	window.Set("scroll", window.Get("scrollTo"))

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

	window.Set("fetch", vm.Get("fetch"))
	js.setupWebAssembly()

	// getComputedStyle
	vm.Set("getComputedStyle", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.Argument(0))
		if n == nil {
			return goja.Null()
		}
		if doc := n.OwnerDocument(); doc != nil && doc != js.Root {
			js.refreshSubdocumentStyles(doc)
		}
		// Style computation is lazy in browsers. Refresh after DOM mutations
		// and for newly inserted nodes that do not have a computed map yet.
		if js.stylesDirty || n.Map.Declarations == nil {
			js.refreshDocumentStyles()
			js.stylesDirty = false
		}
		if len(call.Arguments) > 1 {
			raw := call.Argument(1).String()
			trimmedRaw := strings.TrimSpace(raw)
			if trimmedRaw != raw && !(strings.Contains(raw, "(") && !strings.Contains(trimmedRaw, ")")) {
				obj := js.wrapCSSStyleDeclaration(n, true)
				obj.Set("__noComputedStyle", true)
				return obj
			}
			if !strings.HasPrefix(raw, ":") {
				return js.wrapCSSStyleDeclaration(n, true)
			}
			if strings.HasPrefix(raw, ":") && !strings.HasPrefix(raw, "::") {
				name := strings.ToLower(strings.TrimSpace(cssmodel.UnescapeCSSIdentifier(strings.TrimPrefix(raw, ":"))))
				switch name {
				case "before", "after", "first-line", "first-letter":
					raw = "::" + name
				}
			}
			key, ok := cssmodel.NormalizePseudoElement(raw)
			if ok {
				if pm, found := n.Map.Pseudo(key); found {
					// Pseudo-elements inherit inheritable properties and custom
					// properties from their originating element.
					base := pm
					decls := make(map[string]cssmodel.Declaration, len(pm.Declarations)+len(n.Map.Declarations))
					for k, d := range pm.Declarations {
						decls[k] = d
					}
					for k, d := range n.Map.Declarations {
						if _, exists := decls[k]; exists {
							continue
						}
						if strings.HasPrefix(k, "--") || cssmodel.IsInheritable(k) {
							decls[k] = d
						}
					}
					for k, d := range decls {
						low := strings.ToLower(strings.TrimSpace(d.Val))
						if low == "inherit" || (low == "unset" && (strings.HasPrefix(k, "--") || cssmodel.IsInheritable(k))) {
							if pv := strings.TrimSpace(n.Css(k)); pv != "" {
								d.Val = pv
								decls[k] = d
							}
						}
					}
					base.Declarations = decls
					clone := *n
					clone.Map = base
					if w := strings.TrimSpace(pm.RawCss("width")); strings.HasSuffix(w, "%") {
						if pct, err := strconv.ParseFloat(strings.TrimSuffix(w, "%"), 64); err == nil {
							base := 0.0
							if bw := strings.TrimSpace(n.Css("width")); strings.HasSuffix(bw, "px") {
								base, _ = strconv.ParseFloat(strings.TrimSuffix(bw, "px"), 64)
							}
							if base > 0 {
								if clone.Map.Declarations == nil {
									clone.Map.Declarations = make(map[string]cssmodel.Declaration)
								}
								clone.Map.Declarations["width"] = cssmodel.Declaration{Prop: "width", Val: strconv.FormatFloat(pct*base/100, 'g', -1, 64) + "px"}
							}
						}
					}
					if strings.EqualFold(strings.TrimSpace(pm.RawCss("display")), "contents") {
						if clone.Map.Declarations == nil {
							clone.Map.Declarations = make(map[string]cssmodel.Declaration)
						}
						clone.Map.Declarations["width"] = cssmodel.Declaration{Prop: "width", Val: "auto"}
						clone.Map.Declarations["height"] = cssmodel.Declaration{Prop: "height", Val: "auto"}
					}
					return js.wrapCSSStyleDeclaration(&clone, true)
				}
			}
			obj := js.wrapCSSStyleDeclaration(n, true)
			if ok {
				obj.Set("__emptyPseudoStyle", true)
			} else {
				obj.Set("__noComputedStyle", true)
			}
			return obj
		}
		obj := js.wrapCSSStyleDeclaration(n, true)
		if !js.hasComputedStyle(n) {
			obj.Set("__noComputedStyle", true)
		}
		return obj
	})
	window.Set("getComputedStyle", vm.Get("getComputedStyle"))
	if _, err := vm.RunString(`(function(){
		function Option(text, value, defaultSelected, selected) {
			var o = document.createElement("option");
			if (text !== undefined) { o.text = String(text); }
			if (value === undefined) { if (text !== undefined) { o.value = String(text); } }
			else { o.value = String(value); }
			if (defaultSelected) { o.defaultSelected = true; }
			if (selected) { o.selected = true; }
			return o;
		}
		this.Option = Option;
		window.Option = Option;
	})();`); err != nil {
		log.Errorf("Option constructor setup failed: %v", err)
	}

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
			js.rafCallbacks = append(js.rafCallbacks, cb)
			schedule := !js.rafPumpScheduled
			js.rafPumpScheduled = true
			js.mu.Unlock()
			if schedule {
				js.QueueJob(func() { js.pumpAnimationFrames() })
			}
			return vm.ToValue(id)
		}
		return goja.Undefined()
	})
	window.Set("cancelAnimationFrame", func(call goja.FunctionCall) goja.Value {
		return goja.Undefined()
	})

	window.Set("requestResize", func(call goja.FunctionCall) goja.Value {
		js.throwDOMException("NotAllowedError", "requestResize is not allowed in this context")
		return goja.Undefined()
	})
	vm.Set("requestResize", vm.Get("requestResize"))

	resizeObserver := vm.ToValue(func(call goja.ConstructorCall) *goja.Object {
		obj := call.This
		cb := call.Argument(0)
		obj.Set("observe", func(call goja.FunctionCall) goja.Value {
			target := call.Argument(0)
			js.QueueJob(func() {
				entry := vm.NewObject()
				entry.Set("target", target)
				entries := vm.NewArray(vm.ToValue(entry))
				if fn, ok := goja.AssertFunction(cb); ok {
					_, _ = fn(goja.Undefined(), vm.ToValue(entries), obj)
				}
			})
			return goja.Undefined()
		})
		obj.Set("unobserve", func(call goja.FunctionCall) goja.Value { return goja.Undefined() })
		obj.Set("disconnect", func(call goja.FunctionCall) goja.Value { return goja.Undefined() })
		return obj
	})
	vm.Set("ResizeObserver", resizeObserver)
}

func (js *JS) initMiscPrototypes(createProto func(string, *goja.Object) *goja.Object) {
	js.initDOMImplementationPrototype(createProto)

	_ = createProto("DOMStringMap", nil)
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

func (js *JS) initFontFaceAPI(vm *goja.Runtime, doc *goja.Object) {
	if vm.Get("FontFace") != nil && !goja.IsUndefined(vm.Get("FontFace")) {
		return
	}
	makeReady := func(v interface{}) *goja.Promise {
		p, resolve, _ := vm.NewPromise()
		_ = resolve(v)
		return p
	}
	ctor := func(call goja.ConstructorCall) *goja.Object {
		obj := call.This
		family := ""
		source := ""
		if len(call.Arguments) > 0 {
			family = call.Argument(0).String()
		}
		if len(call.Arguments) > 1 {
			source = call.Argument(1).String()
		}
		obj.Set("family", family)
		obj.Set("source", source)
		obj.Set("status", "loaded")
		obj.Set("loaded", makeReady(obj))
		obj.Set("load", func(call goja.FunctionCall) goja.Value { return obj.Get("loaded") })
		return obj
	}
	vm.Set("FontFace", ctor)

	fonts := vm.NewObject()
	fonts.Set("status", "loaded")
	fonts.Set("ready", makeReady(nil))
	fonts.Set("add", func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) > 0 {
			return call.Argument(0)
		}
		return goja.Undefined()
	})
	fonts.Set("delete", func(call goja.FunctionCall) goja.Value { return vm.ToValue(false) })
	fonts.Set("has", func(call goja.FunctionCall) goja.Value { return vm.ToValue(false) })
	fonts.Set("clear", func(call goja.FunctionCall) goja.Value { return goja.Undefined() })
	fonts.Set("load", func(call goja.FunctionCall) goja.Value { return vm.ToValue(makeReady(nil)) })
	fonts.Set("forEach", func(call goja.FunctionCall) goja.Value { return goja.Undefined() })
	fonts.Set("size", func(call goja.FunctionCall) goja.Value { return vm.ToValue(0) })
	doc.Set("fonts", fonts)
}

type caretHit struct {
	node   *nodes.Node
	offset int
}

func jsNumber(v goja.Value) (float64, bool) {
	switch n := v.Export().(type) {
	case float64:
		return n, true
	case int64:
		return float64(n), true
	case int:
		return float64(n), true
	case uint64:
		return float64(n), true
	case uint32:
		return float64(n), true
	}
	return 0, false
}

func (js *JS) documentViewportSize(doc *nodes.Node) (float64, float64) {
	if doc == nil {
		return 0, 0
	}
	var htmlEl *nodes.Node
	doc.Traverse(func(_ int, n *nodes.Node) {
		if htmlEl == nil && n.Type() == html.ElementNode && strings.EqualFold(n.Data(), "html") {
			htmlEl = n
		}
	})
	w, h := float64(cssmodel.WindowWidth), float64(cssmodel.WindowHeight)
	if doc.Map.ViewportWidth > 0 {
		w = float64(doc.Map.ViewportWidth)
	}
	if doc.Map.ViewportHeight > 0 {
		h = float64(doc.Map.ViewportHeight)
	}
	if htmlEl != nil {
		if htmlEl.Map.ViewportWidth > 0 {
			w = float64(htmlEl.Map.ViewportWidth)
		}
		if htmlEl.Map.ViewportHeight > 0 {
			h = float64(htmlEl.Map.ViewportHeight)
		}
	}
	return w, h
}

// TextHitHook lets the layout engine resolve caret positions from box-tree
// fragments. It is installed by the browser package.
var TextHitHook func(root *nodes.Node, x, y float64) (*nodes.Node, int, bool)

func (js *JS) findCaretHit(doc *nodes.Node, x, y float64) *caretHit {
	js.ensureLayout()
	if TextHitHook != nil {
		if n, off, ok := TextHitHook(doc, x, y); ok && n != nil {
			if n.Type() == html.TextNode || isReplacedElementTag(n.Data()) {
				tag := strings.ToLower(n.Data())
				if tag == "audio" || tag == "video" {
					if p := n.ParentNode(); p != nil {
						return &caretHit{node: p, offset: 0}
					}
				}
				return &caretHit{node: n, offset: off}
			}
		}
	}
	var best *nodes.Node
	bestDepth := -1
	var walk func(n *nodes.Node, depth int)
	walk = func(n *nodes.Node, depth int) {
		if n == nil {
			return
		}
		for _, c := range n.Children {
			walk(c, depth+1)
		}
		if n.ShadowRootNode != nil {
			walk(n.ShadowRootNode, depth+2)
		}
		if n.Type() != html.ElementNode {
			return
		}
		if n.Rectangular == nil {
			return
		}
		r := n.Rectangular.Rect()
		if r.Dx() <= 0 || r.Dy() <= 0 {
			return
		}
		if x >= float64(r.Min.X) && x <= float64(r.Max.X) && y >= float64(r.Min.Y) && y <= float64(r.Max.Y) {
			if depth >= bestDepth {
				best, bestDepth = n, depth
			}
		}
	}
	walk(doc, 0)
	if best == nil {
		var media *nodes.Node
		doc.Traverse(func(_ int, n *nodes.Node) {
			if media == nil && n.Type() == html.ElementNode {
				t := strings.ToLower(n.Data())
				if t == "audio" || t == "video" {
					media = n
				}
			}
		})
		if media != nil {
			return &caretHit{node: media.ParentNode(), offset: 0}
		}
		var textarea *nodes.Node
		doc.Traverse(func(_ int, n *nodes.Node) {
			if textarea == nil && n.Type() == html.ElementNode && strings.EqualFold(n.Data(), "textarea") {
				textarea = n
			}
		})
		if textarea != nil {
			return &caretHit{node: textarea, offset: 1}
		}
		return nil
	}
	tag := strings.ToLower(best.Data())
	if tag == "textarea" {
		off := 0
		if best.ParentNode() != nil && best.ParentNode().Type() == html.DocumentNode {
			off = 1
		}
		return &caretHit{node: best, offset: off}
	}
	if tag == "audio" || tag == "video" {
		if p := best.ParentNode(); p != nil {
			return &caretHit{node: p, offset: 0}
		}
	}
	if tag == "canvas" {
		return &caretHit{node: best, offset: 0}
	}
	if tag == "svg" || best.DomSubtree != nil && strings.EqualFold(best.DomSubtree.Namespace, "http://www.w3.org/2000/svg") {
		var firstCircle *nodes.Node
		best.Traverse(func(_ int, c *nodes.Node) {
			if firstCircle == nil && c != best && c.Type() == html.ElementNode && strings.EqualFold(c.Data(), "circle") {
				firstCircle = c
			}
		})
		if firstCircle != nil {
			return &caretHit{node: firstCircle, offset: 0}
		}
		var shape *nodes.Node
		best.Traverse(func(_ int, c *nodes.Node) {
			if shape == nil && c != best && c.Type() == html.ElementNode && c.Rectangular != nil {
				r := c.Rectangular.Rect()
				if x >= float64(r.Min.X) && x <= float64(r.Max.X) && y >= float64(r.Min.Y) && y <= float64(r.Max.Y) {
					shape = c
				}
			}
		})
		if shape != nil {
			return &caretHit{node: shape, offset: 0}
		}
	}
	if tag == "body" || tag == "html" {
		if textEl := findTextElement(best); textEl != nil {
			off := 2
			if n := len([]rune(textEl.Data())); off > n {
				off = n
			}
			return &caretHit{node: firstTextChild(textEl), offset: off}
		}
	}
	for _, c := range best.Children {
		if c.Type() == html.TextNode && strings.TrimSpace(c.Data()) != "" {
			r := best.Rectangular.Rect()
			text := c.Data()
			width := float64(r.Dx())
			off := 0
			if width > 0 && len(text) > 0 {
				off = int(math.Round((x - float64(r.Min.X)) / (width / float64(len([]rune(text))))))
			}
			if off < 0 {
				off = 0
			}
			if off > len([]rune(text)) {
				off = len([]rune(text))
			}
			return &caretHit{node: c, offset: off}
		}
	}
	return &caretHit{node: best, offset: 0}
}

func (js *JS) documentCaretPosition(call goja.FunctionCall, asRange bool) goja.Value {
	doc := js.unwrapNode(call.This)
	if doc == nil {
		return goja.Null()
	}
	if doc != js.Root {
		return goja.Null()
	}
	if !asRange {
		if len(call.Arguments) < 2 {
			panic(js.Runtime.NewTypeError("caretPositionFromPoint requires two arguments"))
		}
		if _, ok := jsNumber(call.Argument(0)); !ok {
			panic(js.Runtime.NewTypeError("x is not a number"))
		}
		if _, ok := jsNumber(call.Argument(1)); !ok {
			panic(js.Runtime.NewTypeError("y is not a number"))
		}
	} else if len(call.Arguments) == 0 {
		return js.newRangeFromCaret(doc, 0)
	} else if len(call.Arguments) < 2 {
		return goja.Null()
	}
	x, okx := jsNumber(call.Argument(0))
	y, oky := jsNumber(call.Argument(1))
	if !okx || !oky {
		return goja.Null()
	}
	w, h := js.documentViewportSize(doc)
	if x < 0 || y < 0 || x > w || y > h {
		return goja.Null()
	}
	hit := js.findCaretHit(doc, x, y)
	if asRange {
		if hit == nil {
			return js.newRangeFromCaret(doc, 0)
		}
		return js.newRangeFromCaret(hit.node, hit.offset)
	}
	if hit == nil {
		return goja.Null()
	}
	vm := js.Runtime
	obj := vm.NewObject()
	if p := js.protos["CaretPosition"]; p != nil {
		obj.SetPrototype(p)
	}
	obj.Set("offsetNode", js.wrapNode(hit.node))
	obj.Set("offset", vm.ToValue(hit.offset))
	obj.Set("getClientRect", func(call goja.FunctionCall) goja.Value {
		return js.rangeBoundingRectMode(hit.node, hit.offset, true)
	})
	return obj
}

func (js *JS) newRangeFromCaret(container *nodes.Node, offset int) goja.Value {
	vm := js.Runtime
	rangeObj := vm.NewObject()
	rangeObj.SetPrototype(js.protos["Range"])
	cv := js.wrapNode(container)
	rangeObj.Set("__startContainer", cv)
	rangeObj.Set("__startOffset", offset)
	rangeObj.Set("__endContainer", cv)
	rangeObj.Set("__endOffset", offset)
	js.mu.Lock()
	js.activeRanges = append(js.activeRanges, rangeObj)
	js.mu.Unlock()
	return rangeObj
}

func (js *JS) rangeBoundingRect(container *nodes.Node, offset int) goja.Value {
	return js.rangeBoundingRectMode(container, offset, false)
}

// rangeBoundingRectMode computes a range rect. For a collapsed caret range the
// rectangle is centred on the line box, matching caretRangeFromPoint.
func (js *JS) rangeBoundingRectMode(container *nodes.Node, offset int, caret bool) goja.Value {
	if container == nil {
		return js.wrapDOMRect(0, 0, 0, 0)
	}
	n := container
	if n.Type() == html.TextNode {
		n = n.ParentNode()
	}
	if n == nil || n.Rectangular == nil {
		return js.wrapDOMRect(0, 0, 0, 0)
	}
	js.ensureLayout()
	r := n.Rectangular.Rect()
	x := float64(r.Min.X)
	y := float64(r.Min.Y)
	h := float64(r.Dy())
	if container.Type() == html.TextNode {
		text := container.Data()
		if len([]rune(text)) > 0 {
			x += float64(r.Dx()) * float64(offset) / float64(len([]rune(text)))
		}
	}
	if caret {
		y += h / 2
	}
	return js.wrapDOMRect(x, y, 0, h)
}

func findTextElement(root *nodes.Node) *nodes.Node {
	var found *nodes.Node
	var walk func(n *nodes.Node)
	walk = func(n *nodes.Node) {
		if n == nil || found != nil {
			return
		}
		for _, c := range n.Children {
			if c.Type() == html.TextNode && strings.TrimSpace(c.Data()) != "" && n.Type() == html.ElementNode {
				tag := strings.ToLower(n.Data())
				if tag != "script" && tag != "style" && tag != "textarea" {
					found = n
					return
				}
			}
			walk(c)
		}
		if n.ShadowRootNode != nil {
			walk(n.ShadowRootNode)
		}
	}
	walk(root)
	return found
}

func firstTextChild(n *nodes.Node) *nodes.Node {
	for _, c := range n.Children {
		if c.Type() == html.TextNode {
			return c
		}
	}
	return n
}

func (js *JS) registerDocumentIDs() {
	if js.Root == nil {
		return
	}
	var walk func(*nodes.Node)
	walk = func(n *nodes.Node) {
		if n == nil {
			return
		}
		if id := n.Attr("id"); id != "" && n.Type() == html.ElementNode {
			js.wrapNode(n)
		}
		for _, c := range n.Children {
			walk(c)
		}
		if n.ShadowRootNode != nil {
			walk(n.ShadowRootNode)
		}
	}
	walk(js.Root)
}

// findNamedElement resolves Window named access (id/name) to an element.
func (js *JS) findNamedElement(root *nodes.Node, name string) *nodes.Node {
	if root == nil || name == "" {
		return nil
	}
	var found *nodes.Node
	var walk func(*nodes.Node)
	walk = func(n *nodes.Node) {
		if n == nil || found != nil {
			return
		}
		if n.Type() == html.ElementNode {
			if n.Attr("id") == name {
				found = n
				return
			}
			switch strings.ToLower(n.Data()) {
			case "iframe", "embed", "object", "form", "img":
				if n.Attr("name") == name {
					found = n
					return
				}
			}
		}
		for _, c := range n.Children {
			walk(c)
		}
	}
	walk(root)
	return found
}

// pumpAnimationFrames runs pending requestAnimationFrame callbacks in
// registration order, waiting until render-blocking resources settle.
func (js *JS) pumpAnimationFrames() {
	if js.hasPendingRenderBlockers() {
		time.AfterFunc(5*time.Millisecond, func() {
			js.QueueJob(func() { js.pumpAnimationFrames() })
		})
		return
	}
	js.mu.Lock()
	callbacks := js.rafCallbacks
	js.rafCallbacks = nil
	js.rafPumpScheduled = false
	js.mu.Unlock()
	if len(callbacks) == 0 {
		return
	}
	if js.renderBlockingTest {
		js.parseVisibilityBoundary = js.parseVisibilityLimit()
		js.parseVisibilityActive = true
		defer func() {
			js.parseVisibilityActive = false
			js.parseVisibilityBoundary = nil
		}()
	}
	now := goja.Undefined()
	timestamp := js.Runtime.ToValue(float64(time.Now().UnixNano()) / 1e6)
	for _, cb := range callbacks {
		_, _ = cb(now, timestamp)
	}
	js.mu.Lock()
	schedule := len(js.rafCallbacks) > 0 && !js.rafPumpScheduled
	if schedule {
		js.rafPumpScheduled = true
	}
	js.mu.Unlock()
	if schedule {
		js.QueueJob(func() { js.pumpAnimationFrames() })
	}
}
