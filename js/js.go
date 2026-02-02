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
	"golang.org/x/net/html"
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
	// Implementation
	implementation := vm.NewObject()
	implementation.Set("createHTMLDocument", func(call goja.FunctionCall) goja.Value {
		doc := &nodes.Node{DomSubtree: &html.Node{Type: html.DocumentNode}, Wrappable: true}
		htm := &nodes.Node{DomSubtree: &html.Node{Type: html.ElementNode, Data: "html"}, Wrappable: true}
		head := &nodes.Node{DomSubtree: &html.Node{Type: html.ElementNode, Data: "head"}, Wrappable: true}
		body := &nodes.Node{DomSubtree: &html.Node{Type: html.ElementNode, Data: "body"}, Wrappable: true}
		doc.AppendChild(htm)
		htm.AppendChild(head)
		htm.AppendChild(body)
		return js.wrapNode(doc)
	})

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
	window.Set("Attr", js.protos["Attr"])
	window.Set("DocumentType", js.protos["DocumentType"])
	window.Set("Event", vm.Get("Event"))
	window.Set("CustomEvent", vm.Get("CustomEvent"))
	window.Set("EventTarget", js.protos["EventTarget"])
	window.Set("DOMException", vm.Get("DOMException"))
	window.Set("Node", js.protos["Node"])
	window.Set("Element", js.protos["Element"])
	window.Set("Document", js.protos["Document"])
	window.Set("Text", js.protos["Text"])
	window.Set("Comment", js.protos["Comment"])
	window.Set("CharacterData", js.protos["CharacterData"])
	window.Set("NodeList", js.protos["NodeList"])
	window.Set("HTMLCollection", js.protos["HTMLCollection"])
	window.Set("XPathResult", js.protos["XPathResult"])

	// EventTarget methods on window
	eventTargetProto := js.protos["EventTarget"]
	window.Set("addEventListener", eventTargetProto.Get("addEventListener"))
	window.Set("removeEventListener", eventTargetProto.Get("removeEventListener"))
	window.Set("dispatchEvent", eventTargetProto.Get("dispatchEvent"))

	window.Set("HTMLElement", func(call goja.FunctionCall) goja.Value {
		panic(vm.NewTypeError("HTMLElement constructor not supported"))
	})
	// Add more HTMLElement stubs
	htmlElements := []string{"HTMLHeadingElement", "HTMLDivElement", "HTMLSpanElement", "HTMLAnchorElement", "HTMLImageElement", "HTMLBodyElement", "HTMLHtmlElement", "HTMLHeadElement"}
	for _, e := range htmlElements {
		window.Set(e, window.Get("HTMLElement"))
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

	// Set length
	obj.Set("length", len(ns))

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
	elementProto := createProto("Element", nodeProto)
	docProto := createProto("Document", nodeProto)
	charDataProto := createProto("CharacterData", nodeProto)
	textProto := createProto("Text", charDataProto)
	commentProto := createProto("Comment", charDataProto)
	docFragProto := createProto("DocumentFragment", nodeProto)
	_ = createProto("Attr", nodeProto)
	_ = createProto("XMLDocument", docProto)
	_ = createProto("DOMTokenList", nil)

	eventProto := createProto("Event", nil)
	_ = createProto("CustomEvent", eventProto)
	_ = createProto("DOMException", nil)

	// Event Constants
	eventProto.Set("NONE", 0)
	eventProto.Set("CAPTURING_PHASE", 1)
	eventProto.Set("AT_TARGET", 2)
	eventProto.Set("BUBBLING_PHASE", 3)

	// DOMTokenList implementation
	domTokenListProto := js.protos["DOMTokenList"]
	domTokenListProto.DefineAccessorProperty("length",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			this := call.This.ToObject(vm)
			val := this.Get("value").String()
			parts := strings.Fields(val)
			return vm.ToValue(len(parts))
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	domTokenListProto.Set("item", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		idx := int(call.Argument(0).ToInteger())
		parts := strings.Fields(this.Get("value").String())
		if idx >= 0 && idx < len(parts) {
			return vm.ToValue(parts[idx])
		}
		return goja.Null()
	})

	domTokenListProto.Set("contains", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		token := call.Argument(0).String()
		parts := strings.Fields(this.Get("value").String())
		for _, p := range parts {
			if p == token {
				return vm.ToValue(true)
			}
		}
		return vm.ToValue(false)
	})

	domTokenListProto.Set("add", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		parts := strings.Fields(this.Get("value").String())
		changed := false
		for _, arg := range call.Arguments {
			token := arg.String()
			exists := false
			for _, p := range parts {
				if p == token {
					exists = true
					break
				}
			}
			if !exists {
				parts = append(parts, token)
				changed = true
			}
		}
		if changed {
			this.Set("value", strings.Join(parts, " "))
		}
		return goja.Undefined()
	})

	domTokenListProto.Set("remove", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		parts := strings.Fields(this.Get("value").String())
		changed := false
		for _, arg := range call.Arguments {
			token := arg.String()
			// Remove all occurrences
			newParts := make([]string, 0, len(parts))
			for _, p := range parts {
				if p != token {
					newParts = append(newParts, p)
				} else {
					changed = true
				}
			}
			parts = newParts
		}
		if changed {
			this.Set("value", strings.Join(parts, " "))
		}
		return goja.Undefined()
	})

	domTokenListProto.Set("toggle", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		token := call.Argument(0).String()
		parts := strings.Fields(this.Get("value").String())
		exists := false
		for _, p := range parts {
			if p == token {
				exists = true
				break
			}
		}

		add := false
		if len(call.Arguments) > 1 {
			add = call.Argument(1).ToBoolean()
		} else {
			add = !exists
		}

		if add && !exists {
			parts = append(parts, token)
			this.Set("value", strings.Join(parts, " "))
			return vm.ToValue(true)
		} else if !add && exists {
			// Remove all occurrences
			newParts := make([]string, 0, len(parts))
			for _, p := range parts {
				if p != token {
					newParts = append(newParts, p)
				}
			}
			this.Set("value", strings.Join(newParts, " "))
			return vm.ToValue(false)
		}
		return vm.ToValue(exists)
	})

	domTokenListProto.Set("toString", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		return this.Get("value")
	})

	// Accessor prop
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
			dtl.SetPrototype(domTokenListProto)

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
		vm.ToValue(func(call goja.FunctionCall) goja.Value { return goja.Undefined() }), // No-op setter
		goja.FLAG_TRUE, goja.FLAG_TRUE)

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

	// HTMLCollection (already added)
	// HTMLCollection
	htmlCollectionProto := createProto("HTMLCollection", nil)
	vm.Set("HTMLCollection", func(call goja.FunctionCall) goja.Value { return goja.Undefined() })

	initCollection := func(proto *goja.Object, isNodeList bool) {
		proto.Set("item", func(call goja.FunctionCall) goja.Value {
			this := call.This.ToObject(vm)
			idxVal := call.Argument(0).ToInteger()
			if idxVal < 0 {
				return goja.Null()
			}
			idx := int(idxVal)

			// Live (NodeList or HTMLCollection)
			if parentVal := this.Get("__parent"); parentVal != nil && !goja.IsUndefined(parentVal) {
				if parent := js.unwrapNode(parentVal); parent != nil {
					// Filter for HTMLCollection (elements only) vs NodeList (all)
					// But wait, childNodes IS a NodeList. children IS an HTMLCollection.
					// We need to differentiate logic based on what created it?
					// For now, let's assume __parent implies "children" logic for HTMLCollection?
					// No, wrapLiveNodeList uses __parent. wrapLiveNodeList is used for childNodes (NodeList).
					// Element.children needs a live wrapper too but filtering Elements.

					// Re-impl:
					if idx >= 0 && idx < len(parent.Children) { // This is NodeList logic
						return js.wrapNode(parent.Children[idx])
					}
				}
				return goja.Null()
			}

			// Static (__list)
			if raw := this.Get("__list"); raw != nil && !goja.IsUndefined(raw) {
				if nodesList, ok := raw.Export().([]*nodes.Node); ok {
					if idx >= 0 && idx < len(nodesList) {
						return js.wrapNode(nodesList[idx])
					}
				}
			}
			// __collection (HTMLCollection static)
			if raw := this.Get("__collection"); raw != nil && !goja.IsUndefined(raw) {
				if nodesList, ok := raw.Export().([]*nodes.Node); ok {
					if idx >= 0 && idx < len(nodesList) {
						return js.wrapNode(nodesList[idx])
					}
				}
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
	}

	initCollection(htmlCollectionProto, false)
	htmlCollectionProto.Set("namedItem", func(call goja.FunctionCall) goja.Value {
		// ... existing implementation ...
		this := call.This.ToObject(vm)
		// Try __collection implementation
		raw := this.Get("__collection")
		if raw != nil && !goja.IsUndefined(raw) {
			name := call.Argument(0).String()
			if nodesList, ok := raw.Export().([]*nodes.Node); ok {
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

	domExceptionProto := js.protos["DOMException"]
	vm.Set("_DOMException_ctor", func(call goja.FunctionCall) goja.Value {
		msg := call.Argument(0).String()
		name := "Error"
		if len(call.Arguments) > 1 {
			name = call.Argument(1).String()
		}
		obj := vm.NewObject()
		obj.SetPrototype(domExceptionProto)
		obj.Set("message", msg)
		obj.Set("name", name)
		return obj
	})
	vm.RunString("DOMException = function(msg, name) { return _DOMException_ctor(msg, name); }")
	domExceptionCtorObj := vm.Get("DOMException").ToObject(vm)
	domExceptionCtorObj.Set("prototype", domExceptionProto)
	domExceptionProto.Set("constructor", domExceptionCtorObj)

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
	vm.Set("NodeList", func(call goja.FunctionCall) goja.Value { return goja.Undefined() })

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
		n, err := nodes.ParseXML(str)
		if err != nil {
			log.Errorf("DOMParser parse error: %v", err)
		}
		if n == nil {
			return goja.Null()
		}
		obj := js.wrapNode(n)
		obj.SetPrototype(js.protos["XMLDocument"])
		return obj
	})

	serializerProto := createProto("XMLSerializer", nil)
	serializerProto.Set("serializeToString", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.Argument(0))
		if n == nil {
			return vm.ToValue("")
		}
		s, _ := n.Serialized()
		return vm.ToValue(s)
	})

	// Implementation
	implementation := vm.NewObject()
	implementation.Set("createHTMLDocument", func(call goja.FunctionCall) goja.Value {
		doc := &nodes.Node{DomSubtree: &html.Node{Type: html.DocumentNode}, Wrappable: true}
		htm := &nodes.Node{DomSubtree: &html.Node{Type: html.ElementNode, Data: "html"}, Wrappable: true}
		head := &nodes.Node{DomSubtree: &html.Node{Type: html.ElementNode, Data: "head"}, Wrappable: true}
		body := &nodes.Node{DomSubtree: &html.Node{Type: html.ElementNode, Data: "body"}, Wrappable: true}
		doc.AppendChild(htm)
		htm.AppendChild(head)
		htm.AppendChild(body)
		return js.wrapNode(doc)
	})
	implementation.Set("createDocument", func(call goja.FunctionCall) goja.Value {
		doc := &nodes.Node{DomSubtree: &html.Node{Type: html.DocumentNode}, Wrappable: true}
		ns := call.Argument(0).String()
		qualifiedName := call.Argument(1).String()
		if ns != "" && qualifiedName != "" {
			el := &nodes.Node{DomSubtree: &html.Node{Type: html.ElementNode, Data: qualifiedName, Namespace: ns}, Wrappable: true}
			doc.AppendChild(el)
		}
		return js.wrapNode(doc)
	})
	implementation.Set("createDocumentType", func(call goja.FunctionCall) goja.Value {
		n := &nodes.Node{DomSubtree: &html.Node{Type: html.DoctypeNode, Data: call.Argument(0).String()}, Wrappable: true}
		return js.wrapNode(n)
	})
	js.protos["DOMImplementation"] = implementation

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
		vm.ToValue(func(call goja.FunctionCall) *goja.Object {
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
			return vm.ToValue(n.TextContent())
		}),
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n == nil {
				panic(vm.NewTypeError("Value of 'this' is not a Node"))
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
				n.SetData(call.Argument(0).String())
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
		if n.Type() != html.DocumentNode && n.Type() != html.ElementNode {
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
		n.AppendChild(other)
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
		// Use manual traversal or FindAll
		ns := n.FindAll(tag)
		return js.wrapHTMLCollection(ns)
	})

	docProto.Set("getElementsByClassName", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil {
			panic(vm.NewTypeError("Value of 'this' is not a Document"))
		}
		cls := call.Argument(0).String()
		var matches []*nodes.Node
		var traverse func(*nodes.Node)
		traverse = func(root *nodes.Node) {
			for _, c := range root.Children {
				if c.Type() == html.ElementNode {
					if c.HasAttr("class") {
						if strings.Contains(c.Attr("class"), cls) {
							matches = append(matches, c)
						}
					}
					traverse(c)
				}
			}
		}
		traverse(n)
		return js.wrapHTMLCollection(matches)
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
			if htm := n.Find("html"); htm != nil {
				return js.wrapNode(htm)
			}
			return call.This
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
	docProto.DefineAccessorProperty("implementation",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			return domImplementation
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	docProto.Set("adoptNode", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.Argument(0))
		if n == nil {
			return goja.Null()
		}
		if n.Type() == html.DocumentNode {
			panic(vm.ToValue("HierarchyRequestError")) // Cannot adopt document
		}
		// Simply remove from current parent. js.go doesn't track ownerDocument strictly yet.
		n.Remove()
		return js.wrapNode(n)
	})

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
		node := findByID(n, id)
		if node == nil {
			return goja.Null()
		}
		return js.wrapNode(node)
	})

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
		// contextNode := call.Argument(1) // Not used yet
		// resolver := call.Argument(2)    // Not used yet
		typeArg := 0
		if len(call.Arguments) > 3 {
			typeArg = int(call.Argument(3).ToInteger())
		}
		// result := call.Argument(4)      // Not used yet

		res, err := n.XPath(xpath)
		if err != nil {
			// Panic or return error? Spec says DOMException for syntax error
			// For now, log and return empty result or null
			// vm.ToValue("SyntaxError") // Stub logic
			return js.wrapXPathResult(nil, typeArg)
		}
		return js.wrapXPathResult(res, typeArg)
	})
	docProto.DefineAccessorProperty("characterSet",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			return vm.ToValue("UTF-8")
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)
	docProto.DefineAccessorProperty("charset",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			return vm.ToValue("UTF-8")
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)
	docProto.DefineAccessorProperty("origin",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			return vm.ToValue("null")
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)
	docProto.DefineAccessorProperty("styleSheets",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			obj := vm.NewObject()
			obj.Set("length", 0)
			return obj
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	docProto.DefineAccessorProperty("contentType",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			return vm.ToValue("text/html") // Stub
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	docProto.Set("getElementsByTagName", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil {
			panic(vm.NewTypeError("Value of 'this' is not a Document"))
		}
		tag := call.Argument(0).String()
		ns := n.FindAll(tag)
		return js.wrapNodeList(ns)
	})

	docProto.Set("getElementsByTagNameNS", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil {
			panic(vm.NewTypeError("Value of 'this' is not a Document"))
		}
		// Stub: just use TagName for now
		tag := call.Argument(1).String()
		ns := n.FindAll(tag)
		return js.wrapNodeList(ns)
	})

	docProto.Set("getElementsByClassName", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil {
			panic(vm.NewTypeError("Value of 'this' is not a Document"))
		}
		class := call.Argument(0).String()
		ns, _ := n.Query("." + class)
		return js.wrapNodeList(ns)
	})

	docProto.Set("createElement", func(call goja.FunctionCall) goja.Value {
		tag := call.Argument(0).String()
		n := &nodes.Node{
			DomSubtree: &html.Node{
				Type: html.ElementNode,
				Data: tag,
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
				Type: html.DocumentNode,
			},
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
				n.SetInnerHTML(call.Argument(0).String())
			}
			return goja.Undefined()
		}),
		goja.FLAG_TRUE, goja.FLAG_TRUE)

	elementProto.DefineAccessorProperty("tagName",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n == nil {
				return vm.ToValue("")
			}
			return vm.ToValue(strings.ToUpper(n.Data()))
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	elementProto.DefineAccessorProperty("namespaceURI",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n == nil {
				return goja.Null()
			}
			if n.DomSubtree.Namespace == "" {
				return goja.Null()
			}
			return vm.ToValue(n.DomSubtree.Namespace)
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	elementProto.DefineAccessorProperty("prefix",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			return goja.Null()
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	elementProto.DefineAccessorProperty("localName",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n != nil {
				return vm.ToValue(n.Data())
			}
			return goja.Null()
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
		ns := n.FindAll(tag)
		return js.wrapHTMLCollection(ns)
	})
	elementProto.Set("getElementsByClassName", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil {
			panic(vm.NewTypeError("Value of 'this' is not an Element"))
		}
		cls := call.Argument(0).String()
		var matches []*nodes.Node
		var traverse func(*nodes.Node)
		traverse = func(root *nodes.Node) {
			for _, c := range root.Children {
				if c.Type() == html.ElementNode {
					if c.HasAttr("class") {
						if strings.Contains(c.Attr("class"), cls) {
							matches = append(matches, c)
						}
					}
					traverse(c)
				}
			}
		}
		traverse(n)
		return js.wrapHTMLCollection(matches)
	})
	elementProto.DefineAccessorProperty("children",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n == nil {
				return goja.Undefined()
			}
			var els []*nodes.Node
			for _, c := range n.Children {
				if c.Type() == html.ElementNode {
					els = append(els, c)
				}
			}
			return js.wrapHTMLCollection(els)
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	elementProto.Set("getElementsByTagNameNS", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil {
			panic(vm.NewTypeError("Value of 'this' is not an Element"))
		}
		tag := call.Argument(1).String()
		ns := n.FindAll(tag)
		return js.wrapNodeList(ns)
	})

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
			panic(vm.NewTypeError("Value of 'this' is not an Element"))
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
		cls := call.Argument(0).String()
		var matches []*nodes.Node
		var f func(*nodes.Node)
		f = func(curr *nodes.Node) {
			if curr.HasAttr("class") {
				for _, c := range strings.Fields(curr.Attr("class")) {
					if c == cls {
						matches = append(matches, curr)
						break
					}
				}
			}
			for _, c := range curr.Children {
				f(c)
			}
		}
		for _, c := range n.Children {
			f(c)
		}
		return js.wrapNodeList(matches)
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
	switch n.Type() {
	case html.ElementNode:
		obj.SetPrototype(js.protos["Element"])
	case html.DocumentNode:
		obj.SetPrototype(js.protos["Document"])
	case html.TextNode:
		obj.SetPrototype(js.protos["Text"])
	case html.CommentNode:
		obj.SetPrototype(js.protos["Comment"])
	case html.DoctypeNode:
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

func (js *JS) wrapLiveNodeList(parent *nodes.Node) *goja.Object {
	vm := js.Runtime
	obj := vm.NewObject()
	obj.SetPrototype(js.protos["NodeList"])
	obj.Set("__parent", js.wrapNode(parent))

	// Dynamic length
	obj.DefineAccessorProperty("length", vm.ToValue(func(call goja.FunctionCall) goja.Value {
		return vm.ToValue(len(parent.Children))
	}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	return obj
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
	c, ok := goja.AssertConstructor(ctor)
	if !ok {
		panic(vm.NewTypeError("DOMException is not a constructor"))
	}
	inst, _ := c(nil, vm.ToValue(msg), vm.ToValue(name))
	panic(inst)
}
