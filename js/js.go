package js

import (
	"fmt"
	"regexp"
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
	// Event system
	events := make(map[string][]goja.Callable)
	addEventListener := func(call goja.FunctionCall) goja.Value {
		name := call.Argument(0).String()
		cb, ok := goja.AssertFunction(call.Argument(1))
		if ok {
			events[name] = append(events[name], cb)
		}
		return goja.Undefined()
	}
	dispatchEvent := func(name string) {
		for _, cb := range events[name] {
			cb(goja.Undefined())
		}
	}
	vm.Set("dispatchEventManual", dispatchEvent)

	window.Set("addEventListener", addEventListener)

	navigator := vm.NewObject()
	navigator.Set("userAgent", "Mycel/1.0")
	vm.Set("navigator", navigator)

	location := vm.NewObject()
	location.Set("href", "http://localhost/")
	vm.Set("location", location)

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

func (js *JS) initPrototypes() {
	vm := js.Runtime

	createProto := func(name string, parent *goja.Object) *goja.Object {
		proto := vm.NewObject()
		if parent != nil {
			proto.SetPrototype(parent)
		}
		js.protos[name] = proto

		ctor := vm.NewObject()
		ctor.Set("prototype", proto)
		vm.Set(name, ctor)
		return proto
	}

	nodeProto := createProto("Node", nil)
	elementProto := createProto("Element", nodeProto)
	docProto := createProto("Document", nodeProto)
	charDataProto := createProto("CharacterData", nodeProto)
	textProto := createProto("Text", charDataProto)
	commentProto := createProto("Comment", charDataProto)
	docFragProto := createProto("DocumentFragment", nodeProto)
	_ = createProto("Attr", nodeProto)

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
	js.protos["DOMImplementation"] = implementation

	// --- Node.prototype ---
	nodeProto.Set("addEventListener", func(call goja.FunctionCall) goja.Value { return goja.Undefined() })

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
				return js.wrapNodeList(nil)
			}
			return js.wrapNodeList(n.Children)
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
	nodeProto.Set("isEqualNode", nodeProto.Get("isSameNode"))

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

	nodeProto.Set("hasChildNodes", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil {
			panic(vm.NewTypeError("Value of 'this' is not a Node"))
		}
		return vm.ToValue(len(n.Children) > 0)
	})

	nodeProto.DefineAccessorProperty("nodeType",
		vm.ToValue(func(call goja.FunctionCall) int {
			n := js.unwrapNode(call.This)
			if n == nil {
				return 0
			}
			switch n.Type() {
			case html.ElementNode:
				return 1
			case html.TextNode:
				return 3
			case html.CommentNode:
				return 8
			case html.DocumentNode:
				return 9
			case html.DoctypeNode:
				return 10
			}
			return 0
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	nodeProto.DefineAccessorProperty("nodeName",
		vm.ToValue(func(call goja.FunctionCall) string {
			n := js.unwrapNode(call.This)
			if n == nil {
				return ""
			}
			nodeName := strings.ToUpper(n.Data())
			switch n.Type() {
			case html.DocumentNode:
				nodeName = "#document"
			case html.TextNode:
				nodeName = "#text"
			case html.CommentNode:
				nodeName = "#comment"
			}
			return nodeName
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
		isContainer := n.Type() == html.DocumentNode || n.Type() == html.ElementNode || n.Type() == html.DocumentNode
		if !isContainer {
			panic(vm.ToValue("HierarchyRequestError"))
		}

		if other.Type() == html.DocumentNode && !other.Wrappable {
			panic(vm.ToValue("HierarchyRequestError"))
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
	nodeProto.Set("replaceChild", nodeProto.Get("appendChild"))
	nodeProto.Set("insertBefore", nodeProto.Get("appendChild"))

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

	docProto.DefineAccessorProperty("implementation",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			return js.protos["DOMImplementation"]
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

	docProto.Set("getElementsByTagName", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil {
			panic(vm.NewTypeError("Value of 'this' is not a Document"))
		}
		tag := call.Argument(0).String()
		ns := n.FindAll(tag)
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
		create := docProto.Get("createElement")
		if fn, ok := goja.AssertFunction(create); ok {
			res, _ := fn(call.This, call.Argument(1))
			return res
		}
		return goja.Undefined()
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

	docProto.Set("createProcessingInstruction", func(call goja.FunctionCall) goja.Value {
		n := &nodes.Node{DomSubtree: &html.Node{Type: html.CommentNode, Data: "PI:" + call.Argument(0).String()}, Wrappable: true}
		return js.wrapNode(n)
	})

	docProto.Set("createEvent", func(call goja.FunctionCall) goja.Value {
		ev := vm.NewObject()
		ev.Set("initEvent", func(call goja.FunctionCall) goja.Value { return goja.Undefined() })
		return ev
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

	nodeProto.DefineAccessorProperty("nodeName",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n == nil {
				return vm.ToValue("")
			}
			nodeName := strings.ToUpper(n.Data())
			switch n.Type() {
			case html.DocumentNode:
				nodeName = "#document"
			case html.TextNode:
				nodeName = "#text"
			case html.CommentNode:
				nodeName = "#comment"
			}
			return vm.ToValue(nodeName)
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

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
		offset := int(call.Argument(0).ToInteger())
		count := int(call.Argument(1).ToInteger())
		u16 := utf16.Encode([]rune(n.Data()))
		if offset < 0 {
			offset = 0
		}
		if offset > len(u16) {
			panic(vm.ToValue("IndexSizeError"))
		}
		if count < 0 {
			count = 0
		}
		end := offset + count
		if end < offset || end > len(u16) {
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
		offset := int(call.Argument(0).ToInteger())
		data := call.Argument(1).String()
		u16 := utf16.Encode([]rune(n.Data()))
		if offset < 0 {
			offset = 0
		}
		if offset > len(u16) {
			panic(vm.ToValue("IndexSizeError"))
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
		offset := int(call.Argument(0).ToInteger())
		count := int(call.Argument(1).ToInteger())
		u16 := utf16.Encode([]rune(n.Data()))
		if offset < 0 {
			offset = 0
		}
		if offset > len(u16) {
			panic(vm.ToValue("IndexSizeError"))
		}
		if count < 0 {
			count = 0
		}
		end := offset + count
		if end < offset || end > len(u16) {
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
		offset := int(call.Argument(0).ToInteger())
		count := int(call.Argument(1).ToInteger())
		data := call.Argument(2).String()
		u16 := utf16.Encode([]rune(n.Data()))
		if offset < 0 {
			offset = 0
		}
		if offset > len(u16) {
			panic(vm.ToValue("IndexSizeError"))
		}
		if count < 0 {
			count = 0
		}
		end := offset + count
		if end < offset || end > len(u16) {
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
				if goja.IsString(arg) {
					other = &nodes.Node{DomSubtree: &html.Node{Type: html.TextNode, Data: arg.String()}, Wrappable: true}
				} else {
					other = js.unwrapNode(arg)
				}
				if other != nil {
					parent.InsertBefore(other, n)
				}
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
			for i := len(call.Arguments) - 1; i >= 0; i-- {
				arg := call.Arguments[i]
				var other *nodes.Node
				if goja.IsString(arg) {
					other = &nodes.Node{DomSubtree: &html.Node{Type: html.TextNode, Data: arg.String()}, Wrappable: true}
				} else {
					other = js.unwrapNode(arg)
				}
				if other != nil {
					if next := n.NextSibling(); next != nil {
						parent.InsertBefore(other, next)
					} else {
						parent.AppendChild(other)
					}
				}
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
			// Use 'before' logic then remove
			beforeFn := p.Get("before")
			if fn, ok := goja.AssertFunction(beforeFn); ok {
				fn(call.This, call.Arguments...)
			}
			n.Remove()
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
		obj.SetPrototype(js.protos["Node"])
	default:
		obj.SetPrototype(js.protos["Node"])
	}

	obj.Set("__node", n)

	return obj
}

func (js *JS) wrapNodeList(ns []*nodes.Node) *goja.Object {
	obj := js.Runtime.NewObject()
	obj.Set("length", len(ns))
	for i, n := range ns {
		obj.Set(fmt.Sprintf("%d", i), js.wrapNode(n))
	}
	obj.Set("item", func(call goja.FunctionCall) goja.Value {
		idx := int(call.Argument(0).ToInteger())
		if idx < 0 || idx >= len(ns) {
			return goja.Null()
		}
		return js.wrapNode(ns[idx])
	})
	obj.Set("forEach", func(call goja.FunctionCall) goja.Value {
		cb, ok := goja.AssertFunction(call.Argument(0))
		if !ok {
			return goja.Undefined()
		}
		for i, n := range ns {
			cb(goja.Undefined(), js.wrapNode(n), js.Runtime.ToValue(i), obj)
		}
		return goja.Undefined()
	})
	// jQuery-style methods on the whole list
	obj.Set("hide", func(call goja.FunctionCall) goja.Value {
		for _, n := range ns {
			n.SetCss("display", "none")
		}
		return obj
	})
	return obj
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

	return
}
