package js

import (
	"fmt"
	"strings"
	"sync"
	"time"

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
}

func transpile(code string) (string, error) {
	res := api.Transform(code, api.TransformOptions{
		Target: api.ES2015,
		Loader: api.LoaderJS,
	})
	if len(res.Errors) > 0 {
		return "", fmt.Errorf("esbuild errors: %v", res.Errors)
	}
	return string(res.Code), nil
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
	}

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
	doc := js.wrapNode(js.Root)
	doc.Set("getElementById", func(call goja.FunctionCall) goja.Value {
		id := call.Argument(0).String()
		if js.Root == nil {
			return goja.Null()
		}
		node := findByID(js.Root, id)
		if node == nil {
			return goja.Null()
		}
		return js.wrapNode(node)
	})
	doc.Set("querySelector", func(call goja.FunctionCall) goja.Value {
		sel := call.Argument(0).String()
		if js.Root == nil {
			return goja.Null()
		}
		ns, err := js.Root.Query(sel)
		if err != nil || len(ns) == 0 {
			return goja.Null()
		}
		return js.wrapNode(ns[0])
	})
	doc.Set("createElement", func(call goja.FunctionCall) goja.Value {
		tag := call.Argument(0).String()
		// Return a mock element for compatibility, though it won't be in the tree yet
		n := &nodes.Node{
			DomSubtree: &html.Node{
				Type: html.ElementNode,
				Data: tag,
			},
			Wrappable: true,
		}
		return js.wrapNode(n)
	})
	doc.Set("createTextNode", func(call goja.FunctionCall) goja.Value {
		txt := call.Argument(0).String()
		n := &nodes.Node{
			DomSubtree: &html.Node{
				Type: html.TextNode,
				Data: txt,
			},
			Wrappable: true,
		}
		return js.wrapNode(n)
	})
	doc.Set("createDocumentFragment", func(call goja.FunctionCall) goja.Value {
		n := &nodes.Node{
			DomSubtree: &html.Node{
				Type: html.DocumentNode,
			},
		}
		return js.wrapNode(n)
	})
	doc.Set("createComment", func(call goja.FunctionCall) goja.Value {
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
	doc.Set("defaultView", vm.GlobalObject())
	doc.Set("createEvent", func(call goja.FunctionCall) goja.Value {
		ev := vm.NewObject()
		ev.Set("initEvent", func(call goja.FunctionCall) goja.Value { return goja.Undefined() })
		return ev
	})

	implementation := vm.NewObject()
	implementation.Set("createHTMLDocument", func(call goja.FunctionCall) goja.Value {
		doc := &nodes.Node{DomSubtree: &html.Node{Type: html.DocumentNode}, Wrappable: true}
		htm := &nodes.Node{DomSubtree: &html.Node{Type: html.ElementNode, Data: "html"}, Wrappable: true}
		head := &nodes.Node{DomSubtree: &html.Node{Type: html.ElementNode, Data: "head"}, Wrappable: true}
		body := &nodes.Node{DomSubtree: &html.Node{Type: html.ElementNode, Data: "body"}, Wrappable: true}
		doc.AppendChild(htm)
		htm.AppendChild(head)
		htm.AppendChild(body)

		wdoc := js.wrapNode(doc)
		wdoc.Set("body", js.wrapNode(body))
		wdoc.Set("head", js.wrapNode(head))
		return wdoc
	})
	doc.Set("implementation", implementation)

	doc.Set("nodeType", 9)
	doc.Set("doctype", goja.Null())

	// Try to find real doctype
	if js.Root != nil {
		for _, c := range js.Root.Children {
			if c.Type() == html.DoctypeNode {
				doc.Set("doctype", js.wrapNode(c))
				break
			}
		}
	}
	doc.Set("documentElement", doc) // fallback
	if js.Root != nil {
		if htm := js.Root.Find("html"); htm != nil {
			doc.Set("documentElement", js.wrapNode(htm))
		}
	}

	doc.Set("getElementsByTagName", func(call goja.FunctionCall) goja.Value {
		tag := call.Argument(0).String()
		if js.Root == nil {
			return js.wrapNodeList(nil)
		}
		ns := js.Root.FindAll(tag)
		return js.wrapNodeList(ns)
	})

	if js.Root != nil {
		if b := js.Root.Find("body"); b != nil {
			doc.Set("body", js.wrapNode(b))
		}
		if h := js.Root.Find("head"); h != nil {
			doc.Set("head", js.wrapNode(h))
		}
	}

	doc.Set("ready", func(call goja.FunctionCall) goja.Value {
		if cb, ok := goja.AssertFunction(call.Argument(0)); ok {
			cb(goja.Undefined())
		}
		return doc
	})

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
	doc.Set("addEventListener", addEventListener)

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

	doc.Set("querySelectorAll", func(call goja.FunctionCall) goja.Value {
		sel := call.Argument(0).String()
		if js.Root == nil {
			return js.wrapNodeList(nil)
		}
		ns, err := js.Root.Query(sel)
		if err != nil {
			return js.wrapNodeList(nil)
		}
		return js.wrapNodeList(ns)
	})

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

func (js *JS) wrapNode(n *nodes.Node) *goja.Object {
	if n == nil {
		return nil
	}
	if obj, ok := js.nodeCache[n]; ok {
		return obj
	}
	obj := js.Runtime.NewObject()
	js.nodeCache[n] = obj

	obj.Set("id", n.Attr("id"))
	obj.Set("className", n.Attr("class"))

	nodeName := strings.ToUpper(n.Data())
	switch n.Type() {
	case html.DocumentNode:
		nodeName = "#document"
	case html.TextNode:
		nodeName = "#text"
	case html.CommentNode:
		nodeName = "#comment"
	}
	obj.Set("nodeName", nodeName)

	if n.Type() == html.ElementNode {
		obj.Set("tagName", strings.ToUpper(n.Data()))
		obj.Set("nodeType", 1)
	} else if n.Type() == html.TextNode {
		obj.Set("nodeType", 3)
	} else if n.Type() == html.DocumentNode {
		obj.Set("nodeType", 9)
	} else if n.Type() == html.CommentNode {
		obj.Set("nodeType", 8)
	} else if n.Type() == html.DoctypeNode {
		obj.Set("nodeType", 10)
	}

	obj.Set("ownerDocument", js.Document)

	obj.Set("hide", func(call goja.FunctionCall) goja.Value {
		n.SetCss("display", "none")
		return obj
	})

	obj.Set("show", func(call goja.FunctionCall) goja.Value {
		n.SetCss("display", "block") // simplified
		return obj
	})

	obj.Set("click", func(call goja.FunctionCall) goja.Value {
		// Mock click for now, real click needs to trigger events
		return goja.Undefined()
	})

	obj.Set("appendChild", func(call goja.FunctionCall) goja.Value {
		arg := call.Argument(0)
		if goja.IsNull(arg) || goja.IsUndefined(arg) {
			panic(js.Runtime.NewTypeError("appendChild: argument 1 is not an object"))
		}

		if n.Type() == html.TextNode || n.Type() == html.CommentNode || n.Type() == html.DoctypeNode {
			panic(js.Runtime.ToValue("HierarchyRequestError"))
		}

		otherObj := arg.ToObject(js.Runtime)
		if otherObj == nil {
			panic(js.Runtime.NewTypeError("appendChild: argument 1 is not an object"))
		}

		rawNode := otherObj.Get("__node")
		if rawNode == nil || goja.IsUndefined(rawNode) {
			panic(js.Runtime.NewTypeError("appendChild: argument 1 is not a Node"))
		}

		if otherNode, ok := rawNode.Export().(*nodes.Node); ok {
			if otherNode.Type() == html.DocumentNode {
				panic(js.Runtime.ToValue("HierarchyRequestError"))
			}
			log.Infof("appendChild: got node via __node")
			n.AppendChild(otherNode)
		} else {
			panic(js.Runtime.NewTypeError("appendChild: argument 1 is not a Node"))
		}
		return arg
	})

	obj.Set("setAttribute", func(call goja.FunctionCall) goja.Value {
		n.SetAttr(call.Argument(0).String(), call.Argument(1).String())
		return goja.Undefined()
	})

	obj.Set("getAttribute", func(call goja.FunctionCall) goja.Value {
		return js.Runtime.ToValue(n.Attr(call.Argument(0).String()))
	})

	obj.DefineAccessorProperty("id",
		js.Runtime.ToValue(func() string { return n.Attr("id") }),
		js.Runtime.ToValue(func(v string) { n.SetAttr("id", v) }),
		goja.FLAG_TRUE, goja.FLAG_TRUE)

	obj.DefineAccessorProperty("className",
		js.Runtime.ToValue(func() string { return n.Attr("class") }),
		js.Runtime.ToValue(func(v string) { n.SetAttr("class", v) }),
		goja.FLAG_TRUE, goja.FLAG_TRUE)

	obj.Set("cloneNode", func(call goja.FunctionCall) goja.Value {
		deep := false
		if len(call.Arguments) > 0 {
			deep = call.Arguments[0].ToBoolean()
		}
		return js.wrapNode(n.Clone(deep))
	})

	obj.DefineAccessorProperty("firstChild",
		js.Runtime.ToValue(func() goja.Value {
			if c := n.FirstChild(); c != nil {
				return js.wrapNode(c)
			}
			return goja.Null()
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	obj.DefineAccessorProperty("lastChild",
		js.Runtime.ToValue(func() goja.Value {
			if c := n.LastChild(); c != nil {
				return js.wrapNode(c)
			}
			return goja.Null()
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	obj.DefineAccessorProperty("nextSibling",
		js.Runtime.ToValue(func() goja.Value {
			if c := n.NextSibling(); c != nil {
				return js.wrapNode(c)
			}
			return goja.Null()
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	obj.DefineAccessorProperty("previousSibling",
		js.Runtime.ToValue(func() goja.Value {
			if c := n.PrevSibling(); c != nil {
				return js.wrapNode(c)
			}
			return goja.Null()
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	obj.DefineAccessorProperty("firstElementChild",
		js.Runtime.ToValue(func() goja.Value {
			for c := n.FirstChild(); c != nil; c = c.NextSibling() {
				if c.Type() == html.ElementNode {
					return js.wrapNode(c)
				}
			}
			return goja.Null()
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	obj.DefineAccessorProperty("lastElementChild",
		js.Runtime.ToValue(func() goja.Value {
			for c := n.LastChild(); c != nil; c = c.PrevSibling() {
				if c.Type() == html.ElementNode {
					return js.wrapNode(c)
				}
			}
			return goja.Null()
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	obj.DefineAccessorProperty("nextElementSibling",
		js.Runtime.ToValue(func() goja.Value {
			for c := n.NextSibling(); c != nil; c = c.NextSibling() {
				if c.Type() == html.ElementNode {
					return js.wrapNode(c)
				}
			}
			return goja.Null()
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	obj.DefineAccessorProperty("previousElementSibling",
		js.Runtime.ToValue(func() goja.Value {
			for c := n.PrevSibling(); c != nil; c = c.PrevSibling() {
				if c.Type() == html.ElementNode {
					return js.wrapNode(c)
				}
			}
			return goja.Null()
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	obj.DefineAccessorProperty("childElementCount",
		js.Runtime.ToValue(func() int {
			count := 0
			for c := n.FirstChild(); c != nil; c = c.NextSibling() {
				if c.Type() == html.ElementNode {
					count++
				}
			}
			return count
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	obj.Set("removeChild", func(call goja.FunctionCall) goja.Value {
		// Simple stub for now, doesn't actually update the tree
		// but allows jQuery to think it worked.
		if arg := call.Argument(0).Export(); arg != nil {
			if otherObj, ok := arg.(*goja.Object); ok {
				if rawNode := otherObj.Get("__node"); rawNode != nil {
					if otherNode, ok := rawNode.Export().(*nodes.Node); ok {
						n.RemoveChild(otherNode)
					}
				}
			}
		}
		return call.Argument(0)
	})

	obj.DefineAccessorProperty("childNodes",
		js.Runtime.ToValue(func() *goja.Object {
			return js.wrapNodeList(n.Children)
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	obj.DefineAccessorProperty("children",
		js.Runtime.ToValue(func() *goja.Object {
			var els []*nodes.Node
			for _, c := range n.Children {
				if c.Type() == html.ElementNode {
					els = append(els, c)
				}
			}
			return js.wrapNodeList(els)
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	obj.DefineAccessorProperty("parentNode",
		js.Runtime.ToValue(func() goja.Value {
			if p := n.ParentNode(); p != nil {
				return js.wrapNode(p)
			}
			return goja.Null()
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	obj.DefineAccessorProperty("parentElement",
		js.Runtime.ToValue(func() goja.Value {
			if p := n.ParentNode(); p != nil && p.Type() == html.ElementNode {
				return js.wrapNode(p)
			}
			return goja.Null()
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	obj.Set("addEventListener", func(call goja.FunctionCall) goja.Value { return goja.Undefined() })

	obj.Set("checked", false)
	obj.Set("disabled", false)
	obj.Set("selected", false)
	obj.Set("value", "")

	obj.DefineAccessorProperty("innerHTML",
		js.Runtime.ToValue(func() string {
			s, _ := n.Serialized()
			return s
		}),
		js.Runtime.ToValue(func(v string) {
			n.SetInnerHTML(v)
		}),
		goja.FLAG_TRUE, goja.FLAG_TRUE)

	styleObj := js.Runtime.NewObject()
	styleObj.DefineAccessorProperty("display",
		js.Runtime.ToValue(func() string { return n.Css("display") }),
		js.Runtime.ToValue(func(v string) { n.SetCss("display", v) }),
		goja.FLAG_TRUE, goja.FLAG_TRUE)

	obj.Set("style", styleObj)

	// Store raw node for unwrapping
	obj.Set("__node", n)

	return obj
}

func (js *JS) wrapNodeList(ns []*nodes.Node) *goja.Object {
	obj := js.Runtime.NewObject()
	obj.Set("length", len(ns))
	for i, n := range ns {
		obj.Set(fmt.Sprintf("%d", i), js.wrapNode(n))
	}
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
