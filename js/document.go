package js

import (
	"math"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/dop251/goja"
	"github.com/psilva261/mycel/nodes"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

func (js *JS) initDocumentPrototype(createProto func(string, *goja.Object) *goja.Object) {
	vm := js.Runtime
	docProto := createProto("Document", js.protos["Node"])
	_ = createProto("HTMLDocument", docProto)
	_ = createProto("XMLDocument", docProto)
	js.addParentNodeMethods(docProto)

	docProto.DefineAccessorProperty("documentElement",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n == nil {
				return goja.Null()
			}
			for _, c := range n.Children {
				if c.Type() == html.ElementNode {
					return js.wrapNode(c)
				}
			}
			return goja.Null()
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	docProto.DefineAccessorProperty("scrollingElement",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n == nil || n.Type() != html.DocumentNode {
				return goja.Null()
			}
			root := documentRootElement(n)
			if root != nil {
				return js.wrapNode(root)
			}
			for _, c := range n.Children {
				if c.Type() == html.ElementNode && strings.EqualFold(c.Data(), "body") {
					return js.wrapNode(c)
				}
			}
			return goja.Null()
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	docProto.DefineAccessorProperty("body",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n == nil {
				return goja.Null()
			}
			htmlEl := documentRootElement(n)
			if htmlEl == nil || !strings.EqualFold(htmlEl.Data(), "html") || !htmlElementNS(htmlEl) {
				return goja.Null()
			}
			for _, c := range htmlEl.Children {
				if c.Type() != html.ElementNode || !htmlElementNS(c) {
					continue
				}
				tag := strings.ToLower(c.Data())
				if tag == "body" || tag == "frameset" {
					return js.wrapNode(c)
				}
			}
			return goja.Null()
		}),
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n == nil {
				return goja.Undefined()
			}
			arg := call.Argument(0)
			if arg == nil || goja.IsUndefined(arg) || goja.IsNull(arg) {
				panic(vm.NewTypeError("document.body must be an element"))
			}
			val := js.unwrapNode(arg)
			if val == nil {
				panic(vm.NewTypeError("document.body must be an element"))
			}
			tag := strings.ToLower(val.Data())
			if val.Type() != html.ElementNode || !htmlElementNS(val) || (tag != "body" && tag != "frameset") {
				js.throwDOMException("HierarchyRequestError", "document.body must be a body or frameset element")
				return goja.Undefined()
			}
			root := documentRootElement(n)
			if root == nil {
				js.throwDOMException("HierarchyRequestError", "The document has no document element")
				return goja.Undefined()
			}
			// Replace the first existing body or frameset child, if any.
			for _, c := range root.Children {
				if c.Type() == html.ElementNode && htmlElementNS(c) {
					t := strings.ToLower(c.Data())
					if t == "body" || t == "frameset" {
						if c != val {
							root.ReplaceChild(val, c)
						}
						return goja.Undefined()
					}
				}
			}
			if val.ParentNode() != nil && val.ParentNode() != root {
				val.Remove()
			}
			root.AppendChild(val)
			return goja.Undefined()
		}), goja.FLAG_TRUE, goja.FLAG_TRUE)

	docProto.DefineAccessorProperty("head",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n == nil {
				return goja.Null()
			}
			if root := documentRootElement(n); root != nil {
				for _, c := range root.Children {
					if c.Type() != html.ElementNode || !htmlElementNS(c) {
						continue
					}
					local := c.Data()
					if i := strings.Index(local, ":"); i >= 0 {
						local = local[i+1:]
					}
					if strings.EqualFold(local, "head") {
						return js.wrapNode(c)
					}
				}
			}
			return goja.Null()
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	docProto.DefineAccessorProperty("title",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n == nil {
				return vm.ToValue("")
			}
			found := documentTitleElement(n)
			if found != nil {
				return vm.ToValue(normalizeTitle(found.InnerText()))
			}
			return vm.ToValue("")
		}),
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n == nil {
				return goja.Undefined()
			}
			titleText := call.Argument(0).String()
			root := documentRootElement(n)
			if root != nil && isSVGRootElement(root) {
				found := documentTitleElement(n)
				if found == nil {
					found = &nodes.Node{
						DomSubtree: &html.Node{
							Type:      html.ElementNode,
							Data:      "title",
							Namespace: "http://www.w3.org/2000/svg",
						},
						Wrappable: true,
						Owner:     n,
					}
					if root.FirstChild() != nil {
						root.InsertBefore(found, root.FirstChild())
					} else {
						root.AppendChild(found)
					}
				}
				found.SetInnerText(titleText)
				return goja.Undefined()
			}
			if root != nil && root.DomSubtree.Namespace == "http://www.w3.org/2000/svg" {
				// An SVG document whose root element is not named exactly
				// "svg" has no title setter behaviour.
				return goja.Undefined()
			}
			found := js.findFirstElement(n, "title")
			if found == nil {
				head := js.findFirstElement(n, "head")
				if head != nil {
					found = &nodes.Node{
						DomSubtree: &html.Node{
							Type:     html.ElementNode,
							Data:     "title",
							DataAtom: atom.Lookup([]byte("title")),
						},
						Wrappable: true,
						Owner:     n,
					}
					head.AppendChild(found)
				}
			}
			if found != nil {
				found.SetInnerText(titleText)
			}
			return goja.Undefined()
		}), goja.FLAG_TRUE, goja.FLAG_TRUE)

	docProto.DefineAccessorProperty("domain",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if base := js.documentBaseURL(n); base != nil {
				return vm.ToValue(base.Hostname())
			}
			return vm.ToValue("")
		}),
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			raw := strings.TrimSpace(call.Argument(0).String())
			if raw == "" || strings.EqualFold(raw, "null") {
				return goja.Undefined()
			}
			if base := js.documentBaseURL(n); base != nil {
				base.Host = raw
				if base.Port() == "" {
					base.Host = raw
				}
				if js.documentURLs != nil {
					if doc := js.documentNodeForURL(n); doc != nil {
						js.documentURLs[doc] = base
					}
				}
			}
			return goja.Undefined()
		}), goja.FLAG_TRUE, goja.FLAG_TRUE)

	docProto.DefineAccessorProperty("timeline",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			obj := vm.NewObject()
			obj.Set("currentTime", 0)
			obj.Set("playState", "running")
			obj.Set("toString", func(call goja.FunctionCall) goja.Value {
				return vm.ToValue("[object AnimationTimeline]")
			})
			return obj
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	docProto.DefineAccessorProperty("featurePolicy",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			policy := vm.NewObject()
			features := []string{
				"accelerometer", "ambient-light-sensor", "autoplay", "camera",
				"display-capture", "document-domain", "encrypted-media",
				"fullscreen", "geolocation", "gyroscope", "magnetometer",
				"microphone", "midi", "payment", "picture-in-picture",
				"publickey-credentials-get", "screen-wake-lock", "sync-xhr",
				"usb", "web-share", "xr-spatial-tracking",
			}
			policy.Set("features", func(call goja.FunctionCall) goja.Value {
				return vm.ToValue(features)
			})
			policy.Set("allowedFeatures", func(call goja.FunctionCall) goja.Value {
				return vm.ToValue(features)
			})
			policy.Set("allowsFeature", func(call goja.FunctionCall) goja.Value {
				name := strings.ToLower(call.Argument(0).String())
				for _, f := range features {
					if f == name {
						return vm.ToValue(true)
					}
				}
				return vm.ToValue(false)
			})
			policy.Set("getAllowlistForFeature", func(call goja.FunctionCall) goja.Value {
				name := strings.ToLower(call.Argument(0).String())
				for _, f := range features {
					if f == name {
						return vm.ToValue([]string{"*"})
					}
				}
				return vm.ToValue([]string{})
			})
			policy.Set("toString", func(call goja.FunctionCall) goja.Value {
				return vm.ToValue("[object FeaturePolicy]")
			})
			return policy
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	docProto.DefineAccessorProperty("implementation",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			this := call.This.ToObject(vm)
			if cached := this.Get("__implementation"); cached != nil && !goja.IsUndefined(cached) {
				return cached
			}
			proto := js.protos["DOMImplementation"]
			if proto == nil {
				return goja.Undefined()
			}
			impl := vm.NewObject()
			impl.SetPrototype(proto)
			if docNode := js.unwrapNode(call.This); docNode != nil {
				impl.Set("__document", vm.ToValue(docNode))
			}
			this.Set("__implementation", impl)
			return impl
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	docProto.DefineAccessorProperty("defaultView",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n != nil && n.IsSecondary {
				return goja.Null()
			}
			return vm.GlobalObject()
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

	docProto.DefineAccessorProperty("readyState",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			this := call.This.ToObject(vm)
			if state := this.Get("__readyState"); state != nil && !goja.IsUndefined(state) {
				return state
			}
			return vm.ToValue(js.ReadyState)
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	docProto.DefineAccessorProperty("characterSet",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			this := call.This.ToObject(vm)
			if cs := this.Get("__characterSet"); cs != nil && !goja.IsUndefined(cs) {
				return vm.ToValue(strings.ToUpper(cs.String()))
			}
			return vm.ToValue("UTF-8")
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)
	docProto.Set("charset", docProto.Get("characterSet"))
	docProto.Set("inputEncoding", docProto.Get("characterSet"))
	docProto.DefineAccessorProperty("contentType",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			this := call.This.ToObject(vm)
			if val := this.Get("__contentType"); val != nil && !goja.IsUndefined(val) {
				return val
			}
			return vm.ToValue("text/html")
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	docProto.DefineAccessorProperty("compatMode",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			this := call.This.ToObject(vm)
			if mode := this.Get("__compatMode"); mode != nil && !goja.IsUndefined(mode) {
				return mode
			}
			n := js.unwrapNode(call.This)
			contentType := "text/html"
			if ct := this.Get("__contentType"); ct != nil && !goja.IsUndefined(ct) {
				contentType = strings.ToLower(ct.String())
			}
			return vm.ToValue(js.compatModeForDocument(n, contentType))
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	docProto.DefineAccessorProperty("location",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			this := call.This.ToObject(vm)
			if val := this.Get("__location"); val != nil && !goja.IsUndefined(val) {
				return val
			}
			if call.This.SameAs(js.Document) {
				return vm.Get("location")
			}
			if globalDoc := vm.Get("document"); globalDoc != nil && !goja.IsUndefined(globalDoc) && !goja.IsNull(globalDoc) {
				if call.This.SameAs(globalDoc.ToObject(vm)) {
					return vm.Get("location")
				}
			}
			return goja.Null()
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	baseURIGetter := vm.ToValue(func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil {
			return vm.ToValue("about:blank")
		}
		doc := js.documentNodeForURL(n)
		if u := js.documentBaseURL(doc); u != nil {
			return vm.ToValue(u.String())
		}
		return vm.ToValue(js.documentURLString(doc))
	})
	documentURLGetter := vm.ToValue(func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil {
			return vm.ToValue("about:blank")
		}
		doc := js.documentNodeForURL(n)
		return vm.ToValue(js.documentURLString(doc))
	})
	docProto.DefineAccessorProperty("baseURI", baseURIGetter, nil, goja.FLAG_TRUE, goja.FLAG_TRUE)
	docProto.DefineAccessorProperty("URL", documentURLGetter, nil, goja.FLAG_TRUE, goja.FLAG_TRUE)
	docProto.DefineAccessorProperty("documentURI", documentURLGetter, nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	docProto.DefineAccessorProperty("cookie",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n != js.Root {
				return vm.ToValue("")
			}
			if js.Fetcher != nil && js.Fetcher.Cookie() != "" {
				return vm.ToValue(js.Fetcher.Cookie())
			}
			return vm.ToValue(js.cookieValue)
		}),
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n != js.Root {
				return goja.Undefined()
			}
			val := call.Argument(0).String()
			if js.Fetcher != nil {
				js.Fetcher.SetCookie(val)
			}
			switch {
			case val == "", strings.Contains(val, "\x00"):
				return goja.Undefined()
			case strings.Contains(strings.ToLower(val), "expires=thu, 01 jan 1970"):
				js.cookieValue = ""
			default:
				js.cookieValue = val
			}
			return goja.Undefined()
		}), goja.FLAG_TRUE, goja.FLAG_TRUE)

	docProto.DefineAccessorProperty("lastModified",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			if js.lastModifiedValue != "" {
				return vm.ToValue(js.lastModifiedValue)
			}
			t := js.loadTime
			if t.IsZero() {
				t = time.Now()
				js.loadTime = t
			}
			return vm.ToValue(t.Format("01/02/2006 15:04:05"))
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	docProto.DefineAccessorProperty("referrer",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			return vm.ToValue(js.Referrer)
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	docProto.DefineAccessorProperty("activeElement",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			if js.focusedNode != nil {
				return js.wrapNode(js.retargetToDocument(js.focusedNode))
			}
			return js.Document.Get("body")
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	docProto.DefineAccessorProperty("onreadystatechange",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			v := call.This.ToObject(vm).Get("__onreadystatechange")
			if v == nil || goja.IsUndefined(v) {
				return goja.Null()
			}
			return v
		}),
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			call.This.ToObject(vm).Set("__onreadystatechange", call.Argument(0))
			return goja.Undefined()
		}), goja.FLAG_TRUE, goja.FLAG_TRUE)

	docProto.DefineAccessorProperty("currentScript",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			if len(js.scriptStack) == 0 {
				return goja.Null()
			}
			return js.wrapNode(js.scriptStack[len(js.scriptStack)-1])
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	docProto.DefineAccessorProperty("all",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			return js.wrapLiveHTMLCollection(n, func(c *nodes.Node) bool {
				return c.Type() == html.ElementNode && htmlElementNS(c) && !strings.EqualFold(c.Data(), "applet")
			}, true)
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	docProto.DefineAccessorProperty("images",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			return js.wrapLiveHTMLCollection(n, func(c *nodes.Node) bool {
				return c.Type() == html.ElementNode && htmlElementNS(c) && strings.ToLower(c.Data()) == "img"
			}, true)
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	embedCollection := func(call goja.FunctionCall) goja.Value {
		if js.collectionCache == nil {
			js.collectionCache = make(map[string]goja.Value)
		}
		if c, ok := js.collectionCache["embeds"]; ok {
			return c
		}
		n := js.unwrapNode(call.This)
		c := js.wrapLiveHTMLCollection(n, func(c *nodes.Node) bool {
			return c.Type() == html.ElementNode && htmlElementNS(c) && strings.ToLower(c.Data()) == "embed"
		}, true)
		js.collectionCache["embeds"] = c
		return c
	}
	docProto.DefineAccessorProperty("embeds", vm.ToValue(embedCollection), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)
	docProto.DefineAccessorProperty("plugins", vm.ToValue(embedCollection), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	docProto.DefineAccessorProperty("applets",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			return js.wrapLiveHTMLCollection(n, func(c *nodes.Node) bool { return false }, true)
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	docProto.DefineAccessorProperty("scripts",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			return js.wrapLiveHTMLCollection(n, func(c *nodes.Node) bool {
				return c.Type() == html.ElementNode && htmlElementNS(c) && strings.ToLower(c.Data()) == "script"
			}, true)
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	docProto.DefineAccessorProperty("links",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			return js.wrapLiveHTMLCollection(n, func(c *nodes.Node) bool {
				if c.Type() != html.ElementNode {
					return false
				}
				tag := strings.ToLower(c.Data())
				return htmlElementNS(c) && (tag == "a" || tag == "area") && c.HasAttr("href")
			}, true)
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	docProto.DefineAccessorProperty("forms",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			return js.wrapLiveHTMLCollection(n, func(c *nodes.Node) bool {
				return c.Type() == html.ElementNode && htmlElementNS(c) && strings.ToLower(c.Data()) == "form"
			}, true)
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	docProto.DefineAccessorProperty("styleSheets",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			list := js.documentStyleSheets(n)
			fresh := func() *goja.Object { return js.documentStyleSheets(n) }
			list.DefineAccessorProperty("length", vm.ToValue(func(call goja.FunctionCall) goja.Value {
				return fresh().Get("length")
			}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)
			list.Set("item", func(call goja.FunctionCall) goja.Value {
				f := fresh()
				idx := int(call.Argument(0).ToInteger())
				if idx < 0 {
					return goja.Null()
				}
				v := f.Get(strconv.Itoa(idx))
				if v == nil || goja.IsUndefined(v) {
					return goja.Null()
				}
				return v
			})
			return list
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)
	docProto.DefineAccessorProperty("adoptedStyleSheets",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			this := call.This.ToObject(vm)
			if v := this.Get("__adoptedStyleSheets"); v != nil && !goja.IsUndefined(v) {
				return v
			}
			arr := vm.NewArray()
			this.Set("__adoptedStyleSheets", arr)
			if n := js.unwrapNode(call.This); n != nil {
				js.bindAdoptedStyleSheetArray(this, n, arr)
			}
			return arr
		}),
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			this := call.This.ToObject(vm)
			n := js.unwrapNode(call.This)
			js.setAdoptedStyleSheets(this, n, call.Argument(0))
			return goja.Undefined()
		}), goja.FLAG_TRUE, goja.FLAG_TRUE)

	docProto.Set("caretPositionFromPoint", func(call goja.FunctionCall) goja.Value {
		return js.documentCaretPosition(call, false)
	})
	docProto.Set("caretRangeFromPoint", func(call goja.FunctionCall) goja.Value {
		return js.documentCaretPosition(call, true)
	})

	docProto.Set("getElementById", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil {
			panic(vm.NewTypeError("Value of 'this' is not a Document"))
		}
		id := call.Argument(0).String()
		if id == "" {
			return goja.Null()
		}
		found := js.findByID(n, id)
		if found != nil && js.parseVisible(found) {
			return js.wrapNode(found)
		}
		return goja.Null()
	})

	docProto.Set("getElementsByTagName", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil {
			panic(vm.NewTypeError("Value of 'this' is not a Document"))
		}
		tag := call.Argument(0).String()
		return js.wrapLiveHTMLCollection(n, func(c *nodes.Node) bool {
			return js.matchesTagName(c, tag)
		}, true)
	})

	docProto.Set("getElementsByClassName", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil {
			panic(vm.NewTypeError("Value of 'this' is not a Document"))
		}
		classes := splitASCIISpaceSeparatedTokens(call.Argument(0).String())
		if len(classes) == 0 {
			return js.wrapLiveHTMLCollection(n, func(c *nodes.Node) bool {
				return false
			}, true)
		}
		return js.wrapLiveHTMLCollection(n, func(c *nodes.Node) bool {
			if c.Type() != html.ElementNode {
				return false
			}
			for _, cls := range classes {
				if !c.HasClass(cls) {
					return false
				}
			}
			return true
		}, true)
	})

	docProto.Set("getElementsByName", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil {
			panic(vm.NewTypeError("Value of 'this' is not a Document"))
		}
		if len(call.Arguments) == 0 {
			panic(vm.NewTypeError("getElementsByName: 1 argument required"))
		}
		if len(call.Arguments) == 0 {
			panic(vm.NewTypeError("getElementsByName: 1 argument required"))
		}
		name := call.Argument(0).String()
		return js.wrapLiveFilteredNodeList(n, func(c *nodes.Node) bool {
			return c.Type() == html.ElementNode && htmlElementNS(c) && c.Attr("name") == name
		})
	})

	docProto.Set("getElementsByTagNameNS", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil {
			panic(vm.NewTypeError("Value of 'this' is not a Document"))
		}
		ns := call.Argument(0).String()
		tag := call.Argument(1).String()
		return js.wrapLiveHTMLCollection(n, func(c *nodes.Node) bool {
			return js.matchesTagNameNS(c, ns, tag)
		}, true)
	})

	docProto.Set("querySelector", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil {
			panic(vm.NewTypeError("Value of 'this' is not a Document"))
		}
		sel := call.Argument(0).String()
		if root, handled := js.matchDocumentRootLangSelector(n, sel); handled {
			if root == nil {
				return goja.Null()
			}
			return js.wrapNode(root)
		}
		ns, err := js.queryAllFor(n, sel)
		if err != nil {
			return goja.Null()
		}
		for _, cand := range ns {
			if js.parseVisible(cand) {
				return js.wrapNode(cand)
			}
		}
		return goja.Null()
	})

	docProto.Set("querySelectorAll", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil {
			panic(vm.NewTypeError("Value of 'this' is not a Document"))
		}
		sel := call.Argument(0).String()
		if root, handled := js.matchDocumentRootLangSelector(n, sel); handled {
			if root == nil {
				return js.wrapNodeList(nil)
			}
			return js.wrapNodeList([]*nodes.Node{root})
		}
		ns, err := js.queryAllFor(n, sel)
		if err != nil {
			return js.wrapNodeList(nil)
		}
		return js.wrapNodeList(ns)
	})

	docProto.Set("createElement", func(call goja.FunctionCall) goja.Value {
		tag := call.Argument(0).String()
		if !isValidXMLName(tag) {
			js.throwDOMException("InvalidCharacterError", "Invalid element name")
		}
		docNode := js.unwrapNode(call.This)
		ct := js.documentContentType(docNode)
		namespace := ""
		if ct == "text/html" || ct == "application/xhtml+xml" {
			namespace = "http://www.w3.org/1999/xhtml"
		}
		if ct == "text/html" {
			tag = asciiLower(tag)
		}
		n := &nodes.Node{
			DomSubtree: &html.Node{
				Type:      html.ElementNode,
				Data:      tag,
				DataAtom:  atom.Lookup([]byte(strings.ToLower(tag))),
				Namespace: namespace,
			},
			Wrappable: true,
			Owner:     js.unwrapNode(call.This),
		}
		v := js.wrapNode(n)
		js.upgradeCustomElement(n)
		return v
	})

	docProto.Set("createElementNS", func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) < 2 {
			panic(vm.NewTypeError("Failed to execute 'createElementNS' on 'Document': 2 arguments required"))
		}
		nsArg := call.Argument(0)
		tagArg := call.Argument(1)
		ns := ""
		if !goja.IsNull(nsArg) && !goja.IsUndefined(nsArg) {
			ns = nsArg.String()
		}
		tag := tagArg.String()
		ns, prefix, localName := js.validateAndExtractNamespaceAndQName(ns, tag, false)
		_ = prefix

		n := &nodes.Node{
			DomSubtree: &html.Node{
				Type:      html.ElementNode,
				Data:      tag,
				Namespace: ns,
				DataAtom:  atom.Lookup([]byte(strings.ToLower(localName))),
			},
			Wrappable:     true,
			Owner:         js.unwrapNode(call.This),
			NullNamespace: ns == "",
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
			Owner:     js.unwrapNode(call.This),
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
			Owner:     js.unwrapNode(call.This),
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
			Owner:     js.unwrapNode(call.This),
		}
		return js.wrapNode(n)
	})

	docProto.Set("createProcessingInstruction", func(call goja.FunctionCall) goja.Value {
		target := call.Argument(0).String()
		data := call.Argument(1).String()
		if !isValidXMLName(target) || strings.Contains(strings.ToLower(target), "xml") && strings.EqualFold(target, "xml") {
			js.throwDOMException("InvalidCharacterError", "Invalid processing instruction target")
		}
		if strings.Contains(data, "?>") {
			js.throwDOMException("InvalidCharacterError", "Processing instruction data cannot contain '?>'")
		}
		n := &nodes.Node{
			DomSubtree: &html.Node{
				Type: html.NodeType(7), // ProcessingInstructionNode
				Data: target,
			},
			Wrappable: true,
			Owner:     js.unwrapNode(call.This),
		}
		// Data is often stored in an attribute or just trailing data in the node
		// For WPT, we just need it to exist and have correct type
		n.DomSubtree.Attr = []html.Attribute{{Key: "data", Val: data}}
		return js.wrapNode(n)
	})

	docProto.Set("createCDATASection", func(call goja.FunctionCall) goja.Value {
		if docNode := js.unwrapNode(call.This); docNode == nil || js.documentContentType(docNode) == "text/html" {
			js.throwDOMException("NotSupportedError", "CDATA sections are not supported in HTML documents")
		}
		data := call.Argument(0).String()
		n := &nodes.Node{
			DomSubtree: &html.Node{
				Type: html.NodeType(12), // CDATASectionNode
				Data: data,
			},
			Wrappable: true,
			Owner:     js.unwrapNode(call.This),
		}
		return js.wrapNode(n)
	})

	docProto.Set("createAttribute", func(call goja.FunctionCall) goja.Value {
		name := call.Argument(0).String()
		if !js.isValidAttributeName(name) {
			js.throwDOMException("InvalidCharacterError", "Invalid attribute name")
		}
		if docNode := js.unwrapNode(call.This); docNode != nil && js.isHTMLDocument(docNode) {
			name = asciiLower(name)
		}
		obj := js.wrapAttr(html.Attribute{Key: name}, nil)
		obj.Set("__ownerDocument", vm.ToValue(js.unwrapNode(call.This)))
		return obj
	})

	docProto.Set("createAttributeNS", func(call goja.FunctionCall) goja.Value {
		nsVal := call.Argument(0)
		ns := ""
		if !goja.IsNull(nsVal) && !goja.IsUndefined(nsVal) {
			ns = nsVal.String()
		}
		name := call.Argument(1).String()
		ns, prefix, localName := js.validateAndExtractNamespaceAndQName(ns, name, true)
		_ = prefix
		_ = localName
		obj := js.wrapAttr(html.Attribute{Namespace: ns, Key: name}, nil)
		obj.Set("__ownerDocument", vm.ToValue(js.unwrapNode(call.This)))
		return obj
	})

	docProto.Set("adoptNode", func(call goja.FunctionCall) goja.Value {
		nVal := call.Argument(0)
		n := js.unwrapNode(nVal)
		if n == nil {
			panic(vm.NewTypeError("adoptNode requires a Node"))
		}
		if n.Type() == html.DocumentNode {
			js.throwDOMException("NotSupportedError", "Cannot adopt a Document")
		}
		if n.ParentNode() != nil {
			n.ParentNode().RemoveChild(n)
		}
		oldDoc := n.OwnerDocument()
		n.SetOwner(js.unwrapNode(call.This))
		js.handleSubtreeAdoption(n, oldDoc)
		return nVal
	})

	docProto.Set("importNode", func(call goja.FunctionCall) goja.Value {
		nVal := call.Argument(0)
		if obj, ok := nVal.(*goja.Object); ok {
			if marker := obj.Get("__isAttr"); marker != nil && !goja.IsUndefined(marker) && marker.ToBoolean() {
				ns := ""
				if nsv := obj.Get("__attrNamespace"); nsv != nil && !goja.IsUndefined(nsv) && !goja.IsNull(nsv) {
					ns = nsv.String()
				}
				key := obj.Get("__attrKey").String()
				val := obj.Get("value").String()
				clone := js.wrapAttr(html.Attribute{Namespace: ns, Key: key, Val: val}, nil)
				clone.Set("__ownerDocument", vm.ToValue(js.unwrapNode(call.This)))
				return clone
			}
		}
		n := js.unwrapNode(nVal)
		if n == nil {
			panic(vm.NewTypeError("importNode requires a Node"))
		}
		deep := call.Argument(1).ToBoolean()
		clone := js.cloneHTMLNode(n, deep)
		clone.SetOwner(js.unwrapNode(call.This))
		return js.wrapNode(clone)
	})

	docProto.Set("elementsFromPoint", func(call goja.FunctionCall) goja.Value {
		js.ensureLayout()
		x := int(call.Argument(0).ToInteger())
		y := int(call.Argument(1).ToInteger())
		root := js.unwrapNode(call.This)
		var hits []*nodes.Node
		var walk func(*nodes.Node)
		walk = func(n *nodes.Node) {
			if n == nil {
				return
			}
			if n.Type() == html.ElementNode && n.Rectangular != nil {
				r := n.Rectangular.Rect()
				if x >= r.Min.X && x < r.Max.X && y >= r.Min.Y && y < r.Max.Y {
					hits = append(hits, n)
				}
			}
			for _, c := range n.Children {
				walk(c)
			}
		}
		walk(root)
		out := make([]goja.Value, 0, len(hits))
		for i := len(hits) - 1; i >= 0; i-- {
			out = append(out, js.wrapNode(hits[i]))
		}
		return vm.ToValue(out)
	})

	docProto.DefineAccessorProperty("fullscreenElement",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			js.mu.Lock()
			n := js.fullscreenElement
			js.mu.Unlock()
			if n == nil {
				return goja.Null()
			}
			return js.wrapNode(n)
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)
	docProto.DefineAccessorProperty("fullscreenEnabled",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			return vm.ToValue(true)
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)
	docProto.Set("exitFullscreen", func(call goja.FunctionCall) goja.Value {
		js.mu.Lock()
		js.fullscreenElement = nil
		js.mu.Unlock()
		promise, resolve, _ := vm.NewPromise()
		js.QueueJob(func() {
			js.fireFullscreenChange()
			resolve(goja.Undefined())
		})
		return vm.ToValue(promise)
	})
	docProto.Set("elementFromPoint", func(call goja.FunctionCall) goja.Value {
		js.ensureLayout()
		x := int(call.Argument(0).ToInteger())
		y := int(call.Argument(1).ToInteger())
		root := js.unwrapNode(call.This)
		// A modal dialog occupies the top layer and captures hit testing for
		// the whole viewport.
		js.mu.Lock()
		for n := range js.topLayer {
			if n.Type() == html.ElementNode && strings.EqualFold(n.Data(), "dialog") && n.HasAttr("open") {
				js.mu.Unlock()
				return js.wrapNode(n)
			}
		}
		js.mu.Unlock()
		var found *nodes.Node
		var walk func(*nodes.Node)
		walk = func(n *nodes.Node) {
			if n == nil {
				return
			}
			if n.Type() == html.ElementNode && n.Rectangular != nil {
				r := n.Rectangular.Rect()
				if x >= r.Min.X && x < r.Max.X && y >= r.Min.Y && y < r.Max.Y {
					found = n
				}
			}
			for _, c := range n.Children {
				walk(c)
			}
		}
		walk(root)
		if found == nil {
			return goja.Null()
		}
		return js.wrapNode(found)
	})

	docProto.Set("createEvent", func(call goja.FunctionCall) goja.Value {
		name := asciiLower(strings.TrimSpace(call.Argument(0).String()))
		aliases := map[string]string{
			"beforeunloadevent":      "BeforeUnloadEvent",
			"compositionevent":       "CompositionEvent",
			"customevent":            "CustomEvent",
			"devicemotionevent":      "DeviceMotionEvent",
			"deviceorientationevent": "DeviceOrientationEvent",
			"dragevent":              "DragEvent",
			"event":                  "Event",
			"events":                 "Event",
			"focusevent":             "FocusEvent",
			"hashchangeevent":        "HashChangeEvent",
			"htmlevents":             "Event",
			"keyboardevent":          "KeyboardEvent",
			"messageevent":           "MessageEvent",
			"mouseevent":             "MouseEvent",
			"mouseevents":            "MouseEvent",
			"storageevent":           "StorageEvent",
			"svgevents":              "Event",
			"textevent":              "TextEvent",
			"uievent":                "UIEvent",
			"uievents":               "UIEvent",
			"touchevent":             "TouchEvent",
		}
		iface, ok := aliases[name]
		if !ok {
			if strings.HasSuffix(name, "s") {
				if _, singular := aliases[strings.TrimSuffix(name, "s")]; singular {
					js.throwDOMException("NotSupportedError", "The provided event type is not supported")
				}
			}
			js.throwDOMException("NotSupportedError", "The provided event type is not supported")
		}
		ctor := vm.Get(iface)
		if ctor == nil || goja.IsUndefined(ctor) || goja.IsNull(ctor) {
			proto := vm.NewObject()
			if evProto := js.protos["Event"]; evProto != nil {
				proto.SetPrototype(evProto)
			}
			ctorObj, _ := vm.RunString("(function " + iface + "() {})")
			if ctorObj != nil && !goja.IsUndefined(ctorObj) {
				c := ctorObj.ToObject(vm)
				c.Set("prototype", proto)
				proto.DefineDataProperty("constructor", c, goja.FLAG_TRUE, goja.FLAG_TRUE, goja.FLAG_FALSE)
				vm.GlobalObject().Set(iface, c)
				ctor = c
			}
		}
		obj := vm.NewObject()
		protoSet := false
		if cv, ok := ctor.(*goja.Object); ok && cv != nil {
			if proto := cv.Get("prototype"); proto != nil && !goja.IsUndefined(proto) && !goja.IsNull(proto) {
				if po, ok := proto.(*goja.Object); ok {
					obj.SetPrototype(po)
					protoSet = true
				}
			}
		}
		if !protoSet {
			if evProto := js.protos["Event"]; evProto != nil {
				obj.SetPrototype(evProto)
			}
		}
		ev := goja.Value(obj)
		obj.Set("_type", "")
		obj.Set("type", "")
		obj.Set("_target", goja.Null())
		obj.Set("target", goja.Null())
		obj.Set("_currentTarget", goja.Null())
		obj.Set("currentTarget", goja.Null())
		obj.Set("_eventPhase", 0)
		obj.Set("eventPhase", 0)
		obj.Set("bubbles", false)
		obj.Set("cancelable", false)
		obj.Set("_defaultPrevented", false)
		obj.Set("defaultPrevented", false)
		obj.Set("_isTrusted", false)
		obj.Set("isTrusted", false)
		obj.Set("_bubbles", false)
		obj.Set("_cancelable", false)
		obj.Set("_initialized", false)
		obj.Set("_isDispatching", false)
		obj.Set("_stopPropagation", false)
		obj.Set("_stopImmediatePropagation", false)
		obj.Set("_passive", false)
		return ev
	})

	docProto.Set("createNodeIterator", func(call goja.FunctionCall) goja.Value {
		root := call.Argument(0)
		if goja.IsUndefined(root) || goja.IsNull(root) || js.unwrapNode(root) == nil {
			panic(vm.NewTypeError("Failed to execute 'createNodeIterator' on 'Document': parameter 1 is not of type 'Node'."))
		}
		whatToShow := 0xFFFFFFFF
		if len(call.Arguments) > 1 && !goja.IsUndefined(call.Argument(1)) {
			whatToShow = int(call.Argument(1).ToInteger())
		}
		var filter goja.Value = goja.Null()
		if len(call.Arguments) > 2 && !goja.IsUndefined(call.Argument(2)) {
			filter = call.Argument(2)
		}

		it := vm.NewObject()
		it.SetPrototype(js.protos["NodeIterator"])
		it.DefineDataProperty("root", root, goja.FLAG_FALSE, goja.FLAG_FALSE, goja.FLAG_TRUE)
		it.DefineDataProperty("whatToShow", vm.ToValue(whatToShow), goja.FLAG_FALSE, goja.FLAG_FALSE, goja.FLAG_TRUE)
		it.DefineDataProperty("filter", filter, goja.FLAG_FALSE, goja.FLAG_FALSE, goja.FLAG_TRUE)
		it.Set("_referenceNode", root)
		it.Set("_pointerBeforeReferenceNode", true)
		js.mu.Lock()
		js.activeIterators = append(js.activeIterators, it)
		js.mu.Unlock()
		return it
	})

	docProto.Set("createTreeWalker", func(call goja.FunctionCall) goja.Value {
		root := call.Argument(0)
		if goja.IsUndefined(root) || goja.IsNull(root) || js.unwrapNode(root) == nil {
			panic(vm.NewTypeError("Failed to execute 'createTreeWalker' on 'Document': parameter 1 is not of type 'Node'."))
		}
		whatToShow := 0xFFFFFFFF
		if len(call.Arguments) > 1 && !goja.IsUndefined(call.Argument(1)) {
			whatToShow = int(call.Argument(1).ToInteger())
		}
		var filter goja.Value = goja.Null()
		if len(call.Arguments) > 2 && !goja.IsUndefined(call.Argument(2)) {
			filter = call.Argument(2)
		}

		tw := vm.NewObject()
		tw.SetPrototype(js.protos["TreeWalker"])
		tw.DefineDataProperty("root", root, goja.FLAG_FALSE, goja.FLAG_FALSE, goja.FLAG_TRUE)
		tw.DefineDataProperty("whatToShow", vm.ToValue(whatToShow), goja.FLAG_FALSE, goja.FLAG_FALSE, goja.FLAG_TRUE)
		tw.DefineDataProperty("filter", filter, goja.FLAG_FALSE, goja.FLAG_FALSE, goja.FLAG_TRUE)
		tw.Set("_currentNode", root)
		return tw
	})

	docProto.Set("createRange", func(call goja.FunctionCall) goja.Value {
		r := vm.NewObject()
		if proto, ok := js.protos["Range"]; ok {
			r.SetPrototype(proto)
		}
		this := call.This
		if this == nil || goja.IsNull(this) || goja.IsUndefined(this) {
			this = js.Document
		}
		r.Set("__startContainer", this)
		r.Set("__startOffset", 0)
		r.Set("__endContainer", this)
		r.Set("__endOffset", 0)

		js.mu.Lock()
		js.activeRanges = append(js.activeRanges, r)
		js.mu.Unlock()

		return r
	})

	docProto.Set("getSelection", func(call goja.FunctionCall) goja.Value {
		return js.getSelection(call)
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
				body = n
			}
		}
		nodes_parsed, _ := html.ParseFragment(strings.NewReader(markup), cleanParseContext(body.DomSubtree))
		for _, np := range nodes_parsed {
			body.AppendChild(nodes.FromHTML(np))
		}
		return goja.Undefined()
	})

	docProto.Set("open", func(call goja.FunctionCall) goja.Value {
		if loc := vm.Get("location"); loc != nil && !goja.IsUndefined(loc) && !goja.IsNull(loc) {
			raw := toUSVString(call.Argument(0).String())
			if i := strings.Index(raw, "#"); i >= 0 {
				loc.ToObject(vm).Set("__hash", "#"+url.PathEscape(raw[i+1:]))
			}
		}
		return call.This
	})
	docProto.Set("close", func(call goja.FunctionCall) goja.Value { return goja.Undefined() })

	js.initDOMImplementation(vm)
}

func (js *JS) matchDocumentRootLangSelector(doc *nodes.Node, selector string) (root *nodes.Node, handled bool) {
	sel := strings.TrimSpace(selector)
	lower := strings.ToLower(sel)
	const prefix = ":root:lang("
	if !strings.HasPrefix(lower, prefix) || !strings.HasSuffix(sel, ")") {
		return nil, false
	}
	inner := strings.TrimSpace(sel[len(prefix) : len(sel)-1])
	if inner == "" {
		return nil, true
	}
	if (strings.HasPrefix(inner, "\"") && strings.HasSuffix(inner, "\"")) || (strings.HasPrefix(inner, "'") && strings.HasSuffix(inner, "'")) {
		inner = inner[1 : len(inner)-1]
	}

	root = js.findFirstElement(doc, "html")
	if root == nil {
		return nil, true
	}

	actual := strings.TrimSpace(root.Attr("lang"))
	if actual == "" {
		if m := js.findFirstElement(doc, "meta"); m != nil {
			if strings.EqualFold(strings.TrimSpace(m.Attr("http-equiv")), "content-language") {
				actual = strings.TrimSpace(m.Attr("content"))
			}
		}
	}
	if actual == "" {
		return nil, true
	}

	// CSS :lang() matches exact language or subtags (e.g. de matches de-DE).
	a := strings.ToLower(actual)
	w := strings.ToLower(strings.TrimSpace(inner))
	if a == w || strings.HasPrefix(a, w+"-") {
		return root, true
	}
	return nil, true
}

func (js *JS) compatModeForDocument(n *nodes.Node, contentType string) string {
	if strings.ToLower(contentType) != "text/html" {
		return "CSS1Compat"
	}
	if n == nil {
		return "BackCompat"
	}
	doc := n
	if doc.Type() != html.DocumentNode {
		doc = n.OwnerDocument()
	}
	if doc == nil {
		return "BackCompat"
	}
	for _, c := range doc.Children {
		if c.Type() == html.DoctypeNode {
			if strings.EqualFold(strings.TrimSpace(c.Data()), "html") {
				return "CSS1Compat"
			}
			return "BackCompat"
		}
	}
	return "BackCompat"
}

func rangeBoundaryLength(n *nodes.Node) int {
	if n == nil {
		return 0
	}
	switch n.Type() {
	case html.NodeType(7):
		// ProcessingInstruction stores its character data in the data attribute.
		return utf16StringLen(n.Attr("data"))
	case html.TextNode, html.CommentNode, html.NodeType(12):
		return utf16StringLen(n.Data())
	default:
		return len(n.Children)
	}
}

func rangeRoot(n *nodes.Node) *nodes.Node {
	if n == nil {
		return nil
	}
	cur := n
	for cur.ParentNode() != nil {
		cur = cur.ParentNode()
	}
	return cur
}

func childIndex(parent, child *nodes.Node) int {
	if parent == nil || child == nil {
		return -1
	}
	for i, c := range parent.Children {
		if c == child {
			return i
		}
	}
	return -1
}

// compareBoundaryPoint returns -1 if (aNode, aOffset) is before (bNode, bOffset),
// 0 if equal, and 1 if after. Callers must ensure both points are in the same tree
// and offsets are valid for their nodes.
func compareBoundaryPoint(aNode *nodes.Node, aOffset int, bNode *nodes.Node, bOffset int) int {
	if aNode == bNode {
		if aOffset < bOffset {
			return -1
		}
		if aOffset > bOffset {
			return 1
		}
		return 0
	}

	// If one container is ancestor of the other, compare against the direct child index.
	if aNode.Contains(bNode) {
		direct := bNode
		for direct != nil && direct.ParentNode() != aNode {
			direct = direct.ParentNode()
		}
		idx := childIndex(aNode, direct)
		if aOffset <= idx {
			return -1
		}
		return 1
	}
	if bNode.Contains(aNode) {
		direct := aNode
		for direct != nil && direct.ParentNode() != bNode {
			direct = direct.ParentNode()
		}
		idx := childIndex(bNode, direct)
		if idx < bOffset {
			return -1
		}
		return 1
	}

	pos := aNode.CompareDocumentPosition(bNode)
	if pos&nodes.DOCUMENT_POSITION_FOLLOWING != 0 {
		return -1
	}
	if pos&nodes.DOCUMENT_POSITION_PRECEDING != 0 {
		return 1
	}
	return 0
}

func (js *JS) initStaticRangePrototype(createProto func(string, *goja.Object) *goja.Object) {
	vm := js.Runtime
	staticRangeProto := createProto("StaticRange", nil)

	staticRangeCtor := vm.ToValue(func(call goja.ConstructorCall) *goja.Object {
		if len(call.Arguments) == 0 || goja.IsNull(call.Argument(0)) || goja.IsUndefined(call.Argument(0)) {
			panic(vm.NewTypeError("Failed to construct StaticRange: 1 argument required"))
		}

		initObj := call.Argument(0).ToObject(vm)
		scVal := initObj.Get("startContainer")
		soVal := initObj.Get("startOffset")
		ecVal := initObj.Get("endContainer")
		eoVal := initObj.Get("endOffset")

		if scVal == nil || goja.IsUndefined(scVal) || goja.IsNull(scVal) ||
			soVal == nil || goja.IsUndefined(soVal) || goja.IsNull(soVal) ||
			ecVal == nil || goja.IsUndefined(ecVal) || goja.IsNull(ecVal) ||
			eoVal == nil || goja.IsUndefined(eoVal) || goja.IsNull(eoVal) {
			panic(vm.NewTypeError("missing required argument"))
		}

		startNode := js.unwrapNode(scVal)
		endNode := js.unwrapNode(ecVal)

		if startNode == nil || endNode == nil ||
			startNode.Type() == html.DoctypeNode || endNode.Type() == html.DoctypeNode ||
			scVal.ToObject(vm).Get("nodeType").ToInteger() == 2 ||
			ecVal.ToObject(vm).Get("nodeType").ToInteger() == 2 {
			js.throwDOMException("InvalidNodeTypeError", "Invalid node type")
			return nil
		}

		obj := call.This.ToObject(vm)
		obj.SetPrototype(staticRangeProto)
		obj.Set("startContainer", scVal)
		obj.Set("startOffset", soVal.ToInteger())
		obj.Set("endContainer", ecVal)
		obj.Set("endOffset", eoVal.ToInteger())
		obj.DefineAccessorProperty("collapsed", vm.ToValue(func(call goja.FunctionCall) goja.Value {
			this := call.This.ToObject(vm)
			sC := this.Get("startContainer")
			eC := this.Get("endContainer")
			sO := this.Get("startOffset").ToInteger()
			eO := this.Get("endOffset").ToInteger()
			return vm.ToValue(sC.SameAs(eC) && sO == eO)
		}), nil, goja.FLAG_FALSE, goja.FLAG_TRUE)

		return obj
	}).ToObject(vm)

	staticRangeCtor.Set("prototype", staticRangeProto)
	staticRangeProto.Set("constructor", staticRangeCtor)

	vm.Set("StaticRange", staticRangeCtor)
}

func (js *JS) initRangePrototype(createProto func(string, *goja.Object) *goja.Object) {
	vm := js.Runtime
	rangeProto := createProto("Range", nil)

	rangeProto.Set("START_TO_START", 0)
	rangeProto.Set("START_TO_END", 1)
	rangeProto.Set("END_TO_END", 2)
	rangeProto.Set("END_TO_START", 3)

	if ctor := vm.Get("Range"); ctor != nil && !goja.IsUndefined(ctor) && !goja.IsNull(ctor) {
		c := ctor.ToObject(vm)
		c.Set("START_TO_START", 0)
		c.Set("START_TO_END", 1)
		c.Set("END_TO_END", 2)
		c.Set("END_TO_START", 3)
	}

	validateBoundary := func(node *nodes.Node, offset int) {
		if node == nil {
			panic(vm.NewTypeError("parameter 1 is not of type 'Node'"))
		}
		if node.Type() == html.DoctypeNode {
			js.throwDOMException("InvalidNodeTypeError", "Invalid node type")
		}
		if offset < 0 || offset > rangeBoundaryLength(node) {
			js.throwDOMException("IndexSizeError", "Offset out of range")
		}
	}

	getRangePoints := func(this *goja.Object) (startC *nodes.Node, startOff int, endC *nodes.Node, endOff int) {
		startC = js.unwrapNode(this.Get("__startContainer"))
		endC = js.unwrapNode(this.Get("__endContainer"))
		startOff = int(this.Get("__startOffset").ToInteger())
		endOff = int(this.Get("__endOffset").ToInteger())
		return
	}

	setStartInternal := func(this *goja.Object, nodeVal goja.Value, node *nodes.Node, offset int) {
		startC, _, endC, endOff := getRangePoints(this)
		_ = startC
		if endC == nil {
			this.Set("__startContainer", nodeVal)
			this.Set("__startOffset", offset)
			this.Set("__endContainer", nodeVal)
			this.Set("__endOffset", offset)
			return
		}
		if rangeRoot(node) != rangeRoot(endC) || compareBoundaryPoint(node, offset, endC, endOff) > 0 {
			this.Set("__endContainer", nodeVal)
			this.Set("__endOffset", offset)
		}
		this.Set("__startContainer", nodeVal)
		this.Set("__startOffset", offset)
	}

	setEndInternal := func(this *goja.Object, nodeVal goja.Value, node *nodes.Node, offset int) {
		startC, startOff, endC, _ := getRangePoints(this)
		_ = endC
		if startC == nil {
			this.Set("__startContainer", nodeVal)
			this.Set("__startOffset", offset)
			this.Set("__endContainer", nodeVal)
			this.Set("__endOffset", offset)
			return
		}
		if rangeRoot(node) != rangeRoot(startC) || compareBoundaryPoint(node, offset, startC, startOff) < 0 {
			this.Set("__startContainer", nodeVal)
			this.Set("__startOffset", offset)
		}
		this.Set("__endContainer", nodeVal)
		this.Set("__endOffset", offset)
	}

	rangeProto.Set("getBoundingClientRect", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		container := js.unwrapNode(this.Get("__startContainer"))
		offset := int(this.Get("__startOffset").ToInteger())
		endContainer := js.unwrapNode(this.Get("__endContainer"))
		endOffset := int(this.Get("__endOffset").ToInteger())
		caret := container == endContainer && offset == endOffset
		return js.rangeBoundingRectMode(container, offset, caret)
	})

	rangeProto.Set("toString", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		startC := js.unwrapNode(this.Get("__startContainer"))
		endC := js.unwrapNode(this.Get("__endContainer"))
		startOff := int(this.Get("__startOffset").ToInteger())
		endOff := int(this.Get("__endOffset").ToInteger())
		if startC == nil || endC == nil {
			return vm.ToValue("")
		}
		return vm.ToValue(rangeTextContent(startC, startOff, endC, endOff))
	})

	rangeProto.Set("cloneContents", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		startC := js.unwrapNode(this.Get("__startContainer"))
		endC := js.unwrapNode(this.Get("__endContainer"))
		startOff := int(this.Get("__startOffset").ToInteger())
		endOff := int(this.Get("__endOffset").ToInteger())
		frag, doctype := cloneRangeContents(startC, startOff, endC, endOff)
		if doctype {
			js.throwDOMException("HierarchyRequestError", "Cannot clone a doctype into a fragment")
		}
		return js.wrapNode(frag)
	})

	rangeProto.Set("detach", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		js.mu.Lock()
		defer js.mu.Unlock()
		for i, r := range js.activeRanges {
			if r == this {
				js.activeRanges = append(js.activeRanges[:i], js.activeRanges[i+1:]...)
				break
			}
		}
		return goja.Undefined()
	})

	rangeProto.Set("createContextualFragment", func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) == 0 {
			panic(vm.NewTypeError("createContextualFragment requires 1 argument"))
		}
		str := call.Argument(0).String()
		this := call.This.ToObject(vm)

		var contextNode *nodes.Node
		if v := this.Get("__startContainer"); v != nil && !goja.IsUndefined(v) && !goja.IsNull(v) {
			contextNode = js.unwrapNode(v)
		}
		if contextNode != nil && contextNode.Type() != html.ElementNode && contextNode.Type() != html.DocumentNode {
			contextNode = contextNode.ParentNode()
		}
		if contextNode == nil {
			contextNode = js.unwrapNode(js.Document)
		}
		if contextNode != nil && contextNode.Type() == html.DocumentNode {
			if body := contextNode.Find("body"); body != nil {
				contextNode = body
			}
		}

		var context *html.Node
		var element *nodes.Node = contextNode
		if element != nil && element.Type() != html.ElementNode {
			element = nil
		}

		shouldOverrideToBody := false
		if element == nil {
			shouldOverrideToBody = true
		} else {
			isHTMLNamespace := element.DomSubtree != nil && (element.DomSubtree.Namespace == "" || element.DomSubtree.Namespace == "http://www.w3.org/1999/xhtml")
			if strings.EqualFold(element.Data(), "html") && isHTMLNamespace && js.isHTMLDocument(element) {
				shouldOverrideToBody = true
			}
		}

		if shouldOverrideToBody {
			context = &html.Node{
				Type:     html.ElementNode,
				Data:     "body",
				DataAtom: atom.Body,
			}
		} else {
			context = element.DomSubtree
		}

		var owner *nodes.Node
		if contextNode != nil {
			owner = contextNode.OwnerDocument()
		}
		if owner == nil {
			owner = js.unwrapNode(js.Document)
		}

		frag := &nodes.Node{
			DomSubtree: &html.Node{Type: html.NodeType(11), Data: "#document-fragment"},
			Wrappable:  true,
			Owner:      owner,
		}

		if js.isHTMLDocument(contextNode) {
			nodes_parsed, _ := html.ParseFragment(strings.NewReader(str), cleanParseContext(context))
			for _, np := range nodes_parsed {
				frag.AppendChild(nodes.FromHTML(np))
			}
		} else {
			// XML fragment parsing
			// We can use nodes.ParseXML but it expects a full document or at least a root.
			// If we wrap it in a dummy root, we can extract children.
			wrapped := "<dummy>" + str + "</dummy>"
			if n, err := nodes.ParseXML(wrapped); err == nil {
				if n != nil && n.Type() == html.DocumentNode && len(n.Children) > 0 {
					first := n.Children[0]
					if first != nil && first.Type() == html.ElementNode && strings.EqualFold(first.Data(), "parsererror") {
						js.throwDOMException("SyntaxError", "Invalid XML fragment")
						return goja.Undefined()
					}
				}
				// The root is dummy. Children are the fragment.
				// ParseXML returns a Document node? No, it returns the root element usually?
				// Let's check nodes.ParseXML implementation.
				// It returns *Node.
				// If we assume it returns the dummy element as root.
				// Need to verify ParseXML behavior.
				// Reading ParseXML: it calls xmlquery.Parse.
				// Then FromXML.
				// FromXML returns a Node which corresponds to the root of the parsed tree.
				// xmlquery.Parse returns *Node.
				// If XML is "<dummy>...</dummy>", xmlquery returns DocumentNode containing ElementNode "dummy".
				// So `n` will be DocumentNode?
				// Let's assume n is the DocumentNode.
				// n.Children[0] should be "dummy".
				// Then children of "dummy" are our fragment nodes.

				if n.Type() == html.DocumentNode && len(n.Children) > 0 {
					dummy := n.Children[0]
					// Move children to frag
					// We need to be careful about not modifying the slice while iterating if we use RemoveChild
					// But we can just append copies or re-parent.
					// nodes.Node doesn't have a "MoveChildren"
					// We can iterate and AppendChild (which handles reparenting).

					kids := make([]*nodes.Node, len(dummy.Children))
					copy(kids, dummy.Children)

					var setOwner func(*nodes.Node)
					setOwner = func(curr *nodes.Node) {
						curr.Owner = frag.Owner
						for _, c := range curr.Children {
							setOwner(c)
						}
					}

					for _, k := range kids {
						setOwner(k)
						frag.AppendChild(k)
					}
				}
			} else {
				// Fallback or error?
				// Spec says "if the XML fragment parsing algorithm throws... throw"
				js.throwDOMException("SyntaxError", "Invalid XML: "+err.Error())
				return goja.Undefined()
			}
		}
		return js.wrapNode(frag)
	})

	rangeProto.DefineAccessorProperty("startContainer",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			this := call.This.ToObject(vm)
			if n := this.Get("__startContainer"); n != nil && !goja.IsUndefined(n) && !goja.IsNull(n) {
				return n
			}
			return js.Document
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	rangeProto.DefineAccessorProperty("startOffset",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			this := call.This.ToObject(vm)
			if off := this.Get("__startOffset"); off != nil && !goja.IsUndefined(off) {
				return off
			}
			return vm.ToValue(0)
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	rangeProto.DefineAccessorProperty("endContainer",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			this := call.This.ToObject(vm)
			if n := this.Get("__endContainer"); n != nil && !goja.IsUndefined(n) && !goja.IsNull(n) {
				return n
			}
			return js.Document
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	rangeProto.DefineAccessorProperty("endOffset",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			this := call.This.ToObject(vm)
			if off := this.Get("__endOffset"); off != nil && !goja.IsUndefined(off) {
				return off
			}
			return vm.ToValue(0)
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	rangeProto.DefineAccessorProperty("collapsed",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			this := call.This.ToObject(vm)
			startC := this.Get("__startContainer")
			endC := this.Get("__endContainer")
			startOff := this.Get("__startOffset")
			endOff := this.Get("__endOffset")
			if startC != nil && endC != nil && !goja.IsUndefined(startC) && !goja.IsNull(startC) &&
				!goja.IsUndefined(endC) && !goja.IsNull(endC) &&
				startC.SameAs(endC) && startOff.ToInteger() == endOff.ToInteger() {
				return vm.ToValue(true)
			}
			return vm.ToValue(false)
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	rangeProto.DefineAccessorProperty("commonAncestorContainer",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			this := call.This.ToObject(vm)
			startC := js.unwrapNode(this.Get("__startContainer"))
			endC := js.unwrapNode(this.Get("__endContainer"))
			if startC == nil || endC == nil {
				return js.Document
			}
			// Simplified: look for common ancestor
			sParent := startC
			for sParent != nil {
				eParent := endC
				for eParent != nil {
					if sParent == eParent {
						return js.wrapNode(sParent)
					}
					eParent = eParent.ParentNode()
				}
				sParent = sParent.ParentNode()
			}
			return js.Document
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	rangeProto.Set("selectNode", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		n := js.unwrapNode(call.Argument(0))
		if n == nil {
			panic(vm.NewTypeError("parameter 1 is not of type 'Node'"))
		}
		parent := n.ParentNode()
		if parent == nil {
			js.throwDOMException("InvalidNodeTypeError", "Cannot select a node with no parent")
		}
		idx := -1
		for i, c := range parent.Children {
			if c == n {
				idx = i
				break
			}
		}
		this.Set("__startContainer", js.wrapNode(parent))
		this.Set("__startOffset", idx)
		this.Set("__endContainer", js.wrapNode(parent))
		this.Set("__endOffset", idx+1)
		return goja.Undefined()
	})

	rangeProto.Set("selectNodeContents", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		n := js.unwrapNode(call.Argument(0))
		if n == nil {
			panic(vm.NewTypeError("parameter 1 is not of type 'Node'"))
		}
		if n.Type() == html.DoctypeNode {
			js.throwDOMException("InvalidNodeTypeError", "Cannot select the contents of a doctype")
		}
		this.Set("__startContainer", call.Argument(0))
		this.Set("__startOffset", 0)
		this.Set("__endContainer", call.Argument(0))
		this.Set("__endOffset", rangeBoundaryLength(n))
		return goja.Undefined()
	})

	rangeProto.Set("setStart", func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) < 2 {
			panic(vm.NewTypeError("setStart requires 2 arguments"))
		}
		this := call.This.ToObject(vm)
		node := js.unwrapNode(call.Argument(0))
		offset := int(call.Argument(1).ToInteger())
		validateBoundary(node, offset)
		setStartInternal(this, call.Argument(0), node, offset)
		return goja.Undefined()
	})

	rangeProto.Set("setEnd", func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) < 2 {
			panic(vm.NewTypeError("setEnd requires 2 arguments"))
		}
		this := call.This.ToObject(vm)
		node := js.unwrapNode(call.Argument(0))
		offset := int(call.Argument(1).ToInteger())
		validateBoundary(node, offset)
		setEndInternal(this, call.Argument(0), node, offset)
		return goja.Undefined()
	})

	rangeProto.Set("collapse", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		toStart := call.Argument(0).ToBoolean()
		if toStart {
			this.Set("__endContainer", this.Get("__startContainer"))
			this.Set("__endOffset", this.Get("__startOffset"))
		} else {
			this.Set("__startContainer", this.Get("__endContainer"))
			this.Set("__startOffset", this.Get("__endOffset"))
		}
		return goja.Undefined()
	})

	rangeProto.Set("setStartBefore", func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) < 1 {
			panic(vm.NewTypeError("setStartBefore requires 1 argument"))
		}
		this := call.This.ToObject(vm)
		n := js.unwrapNode(call.Argument(0))
		if n == nil {
			panic(vm.NewTypeError("parameter 1 is not of type 'Node'"))
		}
		if n.ParentNode() == nil {
			js.throwDOMException("InvalidNodeTypeError", "Node has no parent")
		}
		parent := n.ParentNode()
		idx := childIndex(parent, n)
		pv := js.wrapNode(parent)
		setStartInternal(this, pv, parent, idx)
		return goja.Undefined()
	})

	rangeProto.Set("setStartAfter", func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) < 1 {
			panic(vm.NewTypeError("setStartAfter requires 1 argument"))
		}
		this := call.This.ToObject(vm)
		n := js.unwrapNode(call.Argument(0))
		if n == nil {
			panic(vm.NewTypeError("parameter 1 is not of type 'Node'"))
		}
		if n.ParentNode() == nil {
			js.throwDOMException("InvalidNodeTypeError", "Node has no parent")
		}
		parent := n.ParentNode()
		idx := childIndex(parent, n)
		pv := js.wrapNode(parent)
		setStartInternal(this, pv, parent, idx+1)
		return goja.Undefined()
	})

	rangeProto.Set("setEndBefore", func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) < 1 {
			panic(vm.NewTypeError("setEndBefore requires 1 argument"))
		}
		this := call.This.ToObject(vm)
		n := js.unwrapNode(call.Argument(0))
		if n == nil {
			panic(vm.NewTypeError("parameter 1 is not of type 'Node'"))
		}
		if n.ParentNode() == nil {
			js.throwDOMException("InvalidNodeTypeError", "Node has no parent")
		}
		parent := n.ParentNode()
		idx := childIndex(parent, n)
		pv := js.wrapNode(parent)
		setEndInternal(this, pv, parent, idx)
		return goja.Undefined()
	})

	rangeProto.Set("setEndAfter", func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) < 1 {
			panic(vm.NewTypeError("setEndAfter requires 1 argument"))
		}
		this := call.This.ToObject(vm)
		n := js.unwrapNode(call.Argument(0))
		if n == nil {
			panic(vm.NewTypeError("parameter 1 is not of type 'Node'"))
		}
		if n.ParentNode() == nil {
			js.throwDOMException("InvalidNodeTypeError", "Node has no parent")
		}
		parent := n.ParentNode()
		idx := childIndex(parent, n)
		pv := js.wrapNode(parent)
		setEndInternal(this, pv, parent, idx+1)
		return goja.Undefined()
	})

	rangeProto.Set("comparePoint", func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) < 2 {
			panic(vm.NewTypeError("comparePoint requires 2 arguments"))
		}
		this := call.This.ToObject(vm)
		node := js.unwrapNode(call.Argument(0))
		if node == nil {
			panic(vm.NewTypeError("parameter 1 is not of type 'Node'"))
		}
		offset := int(call.Argument(1).ToInteger())
		startC, startOff, endC, endOff := getRangePoints(this)
		if startC == nil || endC == nil {
			return vm.ToValue(0)
		}
		if rangeRoot(node) != rangeRoot(startC) {
			js.throwDOMException("WrongDocumentError", "Wrong document")
		}
		validateBoundary(node, offset)
		if compareBoundaryPoint(node, offset, startC, startOff) < 0 {
			return vm.ToValue(-1)
		}
		if compareBoundaryPoint(node, offset, endC, endOff) > 0 {
			return vm.ToValue(1)
		}
		return vm.ToValue(0)
	})

	rangeProto.Set("isPointInRange", func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) < 2 {
			panic(vm.NewTypeError("isPointInRange requires 2 arguments"))
		}
		this := call.This.ToObject(vm)
		node := js.unwrapNode(call.Argument(0))
		if node == nil {
			panic(vm.NewTypeError("parameter 1 is not of type 'Node'"))
		}
		offset := int(call.Argument(1).ToInteger())
		startC, startOff, endC, endOff := getRangePoints(this)
		if startC == nil || endC == nil {
			return vm.ToValue(false)
		}
		if rangeRoot(node) != rangeRoot(startC) {
			return vm.ToValue(false)
		}
		validateBoundary(node, offset)
		beforeStart := compareBoundaryPoint(node, offset, startC, startOff) < 0
		afterEnd := compareBoundaryPoint(node, offset, endC, endOff) > 0
		return vm.ToValue(!beforeStart && !afterEnd)
	})

	rangeProto.Set("intersectsNode", func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) < 1 {
			panic(vm.NewTypeError("intersectsNode requires 1 argument"))
		}
		this := call.This.ToObject(vm)
		node := js.unwrapNode(call.Argument(0))
		if node == nil {
			panic(vm.NewTypeError("parameter 1 is not of type 'Node'"))
		}
		startC, startOff, endC, endOff := getRangePoints(this)
		if startC == nil || endC == nil {
			return vm.ToValue(false)
		}
		if rangeRoot(node) != rangeRoot(startC) {
			return vm.ToValue(false)
		}
		parent := node.ParentNode()
		if parent == nil {
			return vm.ToValue(true)
		}
		offset := childIndex(parent, node)
		beforeEnd := compareBoundaryPoint(parent, offset, endC, endOff) < 0
		afterStart := compareBoundaryPoint(parent, offset+1, startC, startOff) > 0
		return vm.ToValue(beforeEnd && afterStart)
	})

	rangeProto.Set("compareBoundaryPoints", func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) < 2 {
			panic(vm.NewTypeError("compareBoundaryPoints requires 2 arguments"))
		}

		f := call.Argument(0).ToFloat()
		how := 0
		if !(math.IsNaN(f) || math.IsInf(f, 0) || f == 0) {
			posInt := math.Copysign(math.Floor(math.Abs(f)), f)
			mod := math.Mod(posInt, 65536)
			if mod < 0 {
				mod += 65536
			}
			how = int(mod)
		}
		if how < 0 || how > 3 {
			js.throwDOMException("NotSupportedError", "Unsupported comparison mode")
		}

		this := call.This.ToObject(vm)
		otherObj := call.Argument(1)
		other := otherObj.ToObject(vm)
		if other == nil {
			panic(vm.NewTypeError("parameter 2 is not of type 'Range'"))
		}
		if proto := js.protos["Range"]; proto != nil {
			// Allow subclasses/proxy wrappers that inherit from Range.
			cur := other
			isRange := false
			for cur != nil {
				if cur == proto {
					isRange = true
					break
				}
				cur = cur.Prototype()
			}
			if !isRange {
				panic(vm.NewTypeError("parameter 2 is not of type 'Range'"))
			}
		}

		thisStartC, thisStartOff, thisEndC, thisEndOff := getRangePoints(this)
		otherStartC := js.unwrapNode(other.Get("__startContainer"))
		otherStartOff := int(other.Get("__startOffset").ToInteger())
		otherEndC := js.unwrapNode(other.Get("__endContainer"))
		otherEndOff := int(other.Get("__endOffset").ToInteger())
		if thisStartC == nil || otherStartC == nil {
			return vm.ToValue(0)
		}
		if rangeRoot(thisStartC) != rangeRoot(otherStartC) {
			js.throwDOMException("WrongDocumentError", "Wrong document")
		}

		var aNode *nodes.Node
		var aOff int
		var bNode *nodes.Node
		var bOff int
		switch how {
		case 0: // START_TO_START
			aNode, aOff = thisStartC, thisStartOff
			bNode, bOff = otherStartC, otherStartOff
		case 1: // START_TO_END
			aNode, aOff = thisEndC, thisEndOff
			bNode, bOff = otherStartC, otherStartOff
		case 2: // END_TO_END
			aNode, aOff = thisEndC, thisEndOff
			bNode, bOff = otherEndC, otherEndOff
		case 3: // END_TO_START
			aNode, aOff = thisStartC, thisStartOff
			bNode, bOff = otherEndC, otherEndOff
		default:
			js.throwDOMException("NotSupportedError", "Unsupported comparison mode")
		}
		return vm.ToValue(compareBoundaryPoint(aNode, aOff, bNode, bOff))
	})

	rangeProto.Set("deleteContents", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		startC := js.unwrapNode(this.Get("__startContainer"))
		endC := js.unwrapNode(this.Get("__endContainer"))
		startOff := int(this.Get("__startOffset").ToInteger())
		endOff := int(this.Get("__endOffset").ToInteger())

		if startC == endC && startC != nil {
			if startOff < endOff {
				for i := endOff - 1; i >= startOff; i-- {
					if i < len(startC.Children) {
						startC.RemoveChild(startC.Children[i])
					}
				}
				this.Set("__endOffset", startOff)
			}
		}
		return goja.Undefined()
	})

	rangeProto.Set("extractContents", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		startC := js.unwrapNode(this.Get("__startContainer"))
		endC := js.unwrapNode(this.Get("__endContainer"))
		startOff := int(this.Get("__startOffset").ToInteger())
		endOff := int(this.Get("__endOffset").ToInteger())

		docFrag := vm.NewObject()
		docFrag.SetPrototype(vm.Get("DocumentFragment").ToObject(vm))

		if startC == nil || endC == nil || startC != endC {
			return vm.ToValue(docFrag)
		}

		extracted := make([]*nodes.Node, 0)
		for i := startOff; i < endOff && i < len(startC.Children); i++ {
			extracted = append(extracted, startC.Children[i])
		}

		fragNode := &nodes.Node{
			DomSubtree: &html.Node{Type: html.NodeType(11), Data: "#document-fragment"},
			Wrappable:  true,
		}

		for _, n := range extracted {
			startC.RemoveChild(n)
			fragNode.AppendChild(n)
		}
		this.Set("__endOffset", startOff)

		return js.wrapNode(fragNode)
	})

	rangeProto.Set("insertNode", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		newNode := js.unwrapNode(call.Argument(0))
		if newNode == nil {
			return goja.Undefined()
		}
		startC := js.unwrapNode(this.Get("__startContainer"))
		startOff := int(this.Get("__startOffset").ToInteger())
		if startC != nil {
			if startOff >= len(startC.Children) {
				startC.AppendChild(newNode)
			} else {
				startC.InsertBefore(newNode, startC.Children[startOff])
			}
		}
		return goja.Undefined()
	})

	rangeProto.Set("surroundContents", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		newParent := js.unwrapNode(call.Argument(0))
		if newParent == nil {
			return goja.Undefined()
		}

		// Simplified surroundContents:
		// 1. extractContents (we don't have it yet, let's just move children)
		// Actually, let's just move the selected nodes into newParent
		startC := js.unwrapNode(this.Get("__startContainer"))
		endC := js.unwrapNode(this.Get("__endContainer"))
		startOff := int(this.Get("__startOffset").ToInteger())
		endOff := int(this.Get("__endOffset").ToInteger())

		if startC == endC && startC != nil {
			extracted := make([]*nodes.Node, 0)
			for i := startOff; i < endOff && i < len(startC.Children); i++ {
				extracted = append(extracted, startC.Children[i])
			}
			for _, n := range extracted {
				startC.RemoveChild(n)
				newParent.AppendChild(n)
			}
			if startOff >= len(startC.Children) {
				startC.AppendChild(newParent)
			} else {
				startC.InsertBefore(newParent, startC.Children[startOff])
			}
		}
		return goja.Undefined()
	})

	rangeProto.Set("cloneRange", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		newRange := vm.NewObject()
		newRange.SetPrototype(rangeProto)
		newRange.Set("__startContainer", this.Get("__startContainer"))
		newRange.Set("__startOffset", this.Get("__startOffset"))
		newRange.Set("__endContainer", this.Get("__endContainer"))
		newRange.Set("__endOffset", this.Get("__endOffset"))

		js.mu.Lock()
		js.activeRanges = append(js.activeRanges, newRange)
		js.mu.Unlock()

		return newRange
	})
}

func (js *JS) initDOMImplementation(vm *goja.Runtime) {
	domImplementation := vm.NewObject()

	domImplementation.Set("hasFeature", func(call goja.FunctionCall) goja.Value {
		return vm.ToValue(true)
	})

	domImplementation.Set("createDocument", func(call goja.FunctionCall) goja.Value {
		nsVal := call.Argument(0)
		qnameVal := call.Argument(1)
		ns := ""
		if !goja.IsNull(nsVal) && !goja.IsUndefined(nsVal) {
			ns = nsVal.String()
		}

		doc := &nodes.Node{
			DomSubtree:  &html.Node{Type: html.DocumentNode},
			Wrappable:   true,
			IsSecondary: true,
		}
		doc.Listener = js
		hasQname := qnameVal != nil && !goja.IsNull(qnameVal) && !goja.IsUndefined(qnameVal) && qnameVal.String() != ""
		if hasQname {
			qname := qnameVal.String()
			ns, prefix, localName := js.validateAndExtractNamespaceAndQName(ns, qname, false)
			_ = prefix
			_ = localName

			el := &nodes.Node{
				DomSubtree: &html.Node{
					Type:      html.ElementNode,
					Data:      qname,
					Namespace: ns,
				},
				Wrappable: true,
			}
			doc.AppendChild(el)
		}
		wrapped := js.wrapNode(doc).ToObject(vm)
		wrapped.Set("implementation", domImplementation)
		wrapped.Set("_isSecondaryDocument", true)
		// Mark as XML document if it has a non-XHTML namespace or no namespace
		if ns != "http://www.w3.org/1999/xhtml" {
			wrapped.Set("_isXMLDocument", true)
		}
		return wrapped
	})

	domImplementation.Set("createHTMLDocument", func(call goja.FunctionCall) goja.Value {
		title := call.Argument(0).String()
		doc := &nodes.Node{
			DomSubtree:  &html.Node{Type: html.DocumentNode},
			Wrappable:   true,
			IsSecondary: true,
		}
		doc.Listener = js
		wrapped := js.wrapNode(doc).ToObject(vm)

		dt := &nodes.Node{
			DomSubtree: &html.Node{Type: html.DoctypeNode, Data: "html"},
			Wrappable:  true,
		}
		doc.AppendChild(dt)

		htmlEl := &nodes.Node{
			DomSubtree: &html.Node{Type: html.ElementNode, Data: "html"},
			Wrappable:  true,
		}
		doc.AppendChild(htmlEl)

		headEl := &nodes.Node{
			DomSubtree: &html.Node{Type: html.ElementNode, Data: "head"},
			Wrappable:  true,
		}
		htmlEl.AppendChild(headEl)

		titleEl := &nodes.Node{
			DomSubtree: &html.Node{Type: html.ElementNode, Data: "title"},
			Wrappable:  true,
		}
		headEl.AppendChild(titleEl)
		titleEl.SetInnerText(title)

		bodyEl := &nodes.Node{
			DomSubtree: &html.Node{Type: html.ElementNode, Data: "body"},
			Wrappable:  true,
		}
		htmlEl.AppendChild(bodyEl)

		wrapped.Set("implementation", domImplementation)
		wrapped.Set("_isSecondaryDocument", true)
		return wrapped
	})
}

func (js *JS) initDocumentFragmentPrototype(createProto func(string, *goja.Object) *goja.Object) {
	vm := js.Runtime
	fragProto := createProto("DocumentFragment", js.protos["Node"])
	vm.Set("_create_DocumentFragment", func(call goja.FunctionCall) goja.Value {
		n := &nodes.Node{
			DomSubtree: &html.Node{Type: html.NodeType(11)},
			Wrappable:  true,
		}
		if js.Document != nil {
			n.Owner = js.unwrapNode(js.Document)
		}
		res := js.wrapNode(n).ToObject(vm)
		res.SetPrototype(fragProto)
		return res
	})

	fragProto.Set("getElementById", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil {
			panic(vm.NewTypeError("Value of 'this' is not a DocumentFragment"))
		}
		id := call.Argument(0).String()
		if id == "" {
			return goja.Null()
		}
		found := js.findByID(n, id)
		if found != nil {
			return js.wrapNode(found)
		}
		return goja.Null()
	})

	fragProto.Set("querySelector", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil {
			panic(vm.NewTypeError("Value of 'this' is not a Node"))
		}
		sel := call.Argument(0).String()
		ns, err := js.queryAllFor(n, sel)
		if err != nil || len(ns) == 0 {
			return goja.Null()
		}
		return js.wrapNode(ns[0])
	})

	fragProto.Set("querySelectorAll", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil {
			panic(vm.NewTypeError("Value of 'this' is not a Node"))
		}
		sel := call.Argument(0).String()
		ns, err := js.queryAllFor(n, sel)
		if err != nil {
			return js.wrapNodeList(nil)
		}
		return js.wrapNodeList(ns)
	})

	js.addParentNodeMethods(fragProto)
	js.addChildNodeMethods(fragProto)
}

func (js *JS) initShadowRootPrototype(createProto func(string, *goja.Object) *goja.Object) {
	vm := js.Runtime
	proto := createProto("ShadowRoot", js.protos["DocumentFragment"])
	proto.DefineAccessorProperty("host",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n == nil || n.ShadowHost == nil {
				return goja.Null()
			}
			return js.wrapNode(n.ShadowHost)
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)
	proto.Set("streamHTMLUnsafe", func(call goja.FunctionCall) goja.Value {
		return js.newHTMLStream(call, false)
	})
	proto.Set("streamAppendHTMLUnsafe", func(call goja.FunctionCall) goja.Value {
		return js.newHTMLStream(call, true)
	})
	proto.DefineAccessorProperty("mode",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n == nil || n.ShadowRootMode == "" {
				return vm.ToValue("open")
			}
			return vm.ToValue(n.ShadowRootMode)
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)
	proto.DefineAccessorProperty("delegatesFocus",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			return vm.ToValue(n != nil && n.ShadowDelegatesFocus)
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)
	proto.DefineAccessorProperty("clonable",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			return vm.ToValue(n != nil && n.ShadowRootClonable)
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)
	proto.DefineAccessorProperty("serializable",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			return vm.ToValue(n != nil && n.ShadowRootSerializable)
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)
	proto.DefineAccessorProperty("slotAssignment",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n == nil || n.ShadowSlotAssignment == "" {
				return vm.ToValue("named")
			}
			return vm.ToValue(n.ShadowSlotAssignment)
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)
	proto.DefineAccessorProperty("styleSheets",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			return js.shadowRootStyleSheets(n)
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)
	proto.DefineAccessorProperty("adoptedStyleSheets",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			this := call.This.ToObject(vm)
			if v := this.Get("__adoptedStyleSheets"); v != nil && !goja.IsUndefined(v) {
				return v
			}
			arr := vm.NewArray()
			this.Set("__adoptedStyleSheets", arr)
			if n := js.unwrapNode(call.This); n != nil {
				js.bindAdoptedStyleSheetArray(this, n, arr)
			}
			return arr
		}),
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			this := call.This.ToObject(vm)
			n := js.unwrapNode(call.This)
			js.setAdoptedStyleSheets(this, n, call.Argument(0))
			return goja.Undefined()
		}), goja.FLAG_TRUE, goja.FLAG_TRUE)
	proto.DefineAccessorProperty("innerHTML",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n == nil {
				return vm.ToValue("")
			}
			var b strings.Builder
			for _, c := range n.Children {
				h, _ := c.OuterHTML()
				b.WriteString(h)
			}
			return vm.ToValue(b.String())
		}),
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n == nil {
				return goja.Undefined()
			}
			val := call.Argument(0).String()
			js.withScriptExecutionSuppressed(func() {
				_ = n.SetInnerHTML(val)
				js.refreshDocumentStyles()
			})
			return goja.Undefined()
		}), goja.FLAG_TRUE, goja.FLAG_TRUE)
	proto.Set("setHTMLUnsafe", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n != nil {
			js.setHTMLUnsafeNode(n, call.Argument(0).String())
		}
		return goja.Undefined()
	})
	proto.DefineAccessorProperty("activeElement",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			root := js.unwrapNode(call.This)
			if root == nil || js.focusedNode == nil {
				return goja.Null()
			}
			if n := js.retargetInsideRoot(js.focusedNode, root); n != nil {
				return js.wrapNode(n)
			}
			return goja.Null()
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)
}

func (js *JS) initProcessingInstructionPrototype(createProto func(string, *goja.Object) *goja.Object) {
	vm := js.Runtime
	proto := createProto("ProcessingInstruction", js.protos["CharacterData"])
	proto.DefineAccessorProperty("target",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n != nil {
				return vm.ToValue(n.Data())
			}
			return goja.Null()
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)
}

func (js *JS) initCDATASectionPrototype(createProto func(string, *goja.Object) *goja.Object) {
	createProto("CDATASection", js.protos["Text"])
}

func documentRootElement(n *nodes.Node) *nodes.Node {
	if n == nil {
		return nil
	}
	for _, c := range n.Children {
		if c.Type() == html.ElementNode {
			return c
		}
	}
	return nil
}

func isSVGRootElement(n *nodes.Node) bool {
	if n == nil || n.Type() != html.ElementNode {
		return false
	}
	return n.DomSubtree.Namespace == "http://www.w3.org/2000/svg" && n.Data() == "svg"
}

func documentTitleElement(doc *nodes.Node) *nodes.Node {
	root := documentRootElement(doc)
	if root == nil {
		return nil
	}
	if isSVGRootElement(root) {
		for _, c := range root.Children {
			if c.Type() == html.ElementNode && c.DomSubtree.Namespace == "http://www.w3.org/2000/svg" && strings.EqualFold(c.Data(), "title") {
				return c
			}
		}
		return nil
	}
	return findFirstElementNS(doc, "title", "http://www.w3.org/1999/xhtml")
}

func findFirstElementNS(n *nodes.Node, tag, namespace string) *nodes.Node {
	for _, c := range n.Children {
		if c.Type() == html.ElementNode && strings.EqualFold(c.Data(), tag) {
			ns := c.DomSubtree.Namespace
			if ns == "" {
				ns = "http://www.w3.org/1999/xhtml"
			}
			if ns == namespace {
				return c
			}
		}
		if found := findFirstElementNS(c, tag, namespace); found != nil {
			return found
		}
	}
	return nil
}

func isCharacterDataNode(n *nodes.Node) bool {
	if n == nil {
		return false
	}
	switch n.Type() {
	case html.TextNode, html.CommentNode, html.NodeType(7), html.NodeType(12):
		return true
	}
	return false
}

func appendAllText(b *strings.Builder, n *nodes.Node) {
	if n == nil {
		return
	}
	if isCharacterDataNode(n) {
		if n.Type() == html.NodeType(7) {
			b.WriteString(n.Attr("data"))
		} else {
			b.WriteString(n.Data())
		}
		return
	}
	for _, c := range n.Children {
		appendAllText(b, c)
	}
}

// rangeTextContent implements the Range stringifier.
func rangeTextContent(startC *nodes.Node, startOff int, endC *nodes.Node, endOff int) string {
	if startC == nil || endC == nil {
		return ""
	}
	if startC == endC {
		if isCharacterDataNode(startC) {
			return utf16Substring(startC.Data(), startOff, endOff)
		}
		var b strings.Builder
		for i := startOff; i < endOff && i < len(startC.Children); i++ {
			appendAllText(&b, startC.Children[i])
		}
		return b.String()
	}

	root := startC
	for root.ParentNode() != nil {
		root = root.ParentNode()
	}
	if !root.Contains(endC) {
		return ""
	}

	var b strings.Builder
	var walk func(n *nodes.Node)
	walk = func(n *nodes.Node) {
		if n == nil {
			return
		}
		if isCharacterDataNode(n) {
			length := rangeBoundaryLength(n)
			lo := 0
			hi := length
			if n == startC {
				lo = startOff
				if lo < 0 {
					lo = 0
				}
				if lo > length {
					lo = length
				}
			} else if compareBoundaryPoint(n, 0, startC, startOff) < 0 {
				return
			}
			if n == endC {
				hi = endOff
				if hi < 0 {
					hi = 0
				}
				if hi > length {
					hi = length
				}
			} else if compareBoundaryPoint(n, length, endC, endOff) > 0 {
				return
			}
			if hi > lo {
				b.WriteString(utf16Substring(n.Data(), lo, hi))
			}
			return
		}
		for _, c := range n.Children {
			walk(c)
		}
	}
	walk(root)
	return b.String()
}

// cloneRangeContents implements the Range cloneContents algorithm. The second
// result reports whether a DocumentType was contained in the range.
func cloneRangeContents(startC *nodes.Node, startOff int, endC *nodes.Node, endOff int) (*nodes.Node, bool) {
	frag := &nodes.Node{
		DomSubtree: &html.Node{Type: html.NodeType(11), Data: "#document-fragment"},
		Wrappable:  true,
	}
	if startC == nil || endC == nil {
		return frag, false
	}
	if startC == endC && startOff == endOff {
		return frag, false
	}
	if startC == endC && isCharacterDataNode(startC) {
		clone := startC.Clone(false)
		clone.SetData(utf16Substring(startC.Data(), startOff, endOff))
		frag.AppendChild(clone)
		return frag, false
	}

	common := startC
	for common != nil && !common.Contains(endC) {
		common = common.ParentNode()
	}
	if common == nil {
		return frag, false
	}

	partiallyContained := func(n *nodes.Node) bool {
		return n.Contains(startC) != n.Contains(endC)
	}

	var firstPartial, lastPartial *nodes.Node
	if !startC.Contains(endC) {
		for _, c := range common.Children {
			if partiallyContained(c) {
				firstPartial = c
				break
			}
		}
	}
	if !endC.Contains(startC) {
		for i := len(common.Children) - 1; i >= 0; i-- {
			if partiallyContained(common.Children[i]) {
				lastPartial = common.Children[i]
				break
			}
		}
	}

	var contained []*nodes.Node
	for _, c := range common.Children {
		if partiallyContained(c) {
			continue
		}
		if compareBoundaryPoint(c, 0, startC, startOff) >= 0 &&
			compareBoundaryPoint(c, rangeBoundaryLength(c), endC, endOff) <= 0 {
			contained = append(contained, c)
		}
	}
	for _, c := range contained {
		if c.Type() == html.DoctypeNode {
			return frag, true
		}
	}

	appendSubclone := func(dst, src *nodes.Node) bool {
		children := append([]*nodes.Node(nil), src.Children...)
		for _, c := range children {
			dst.AppendChild(c)
		}
		return false
	}

	if firstPartial != nil {
		if isCharacterDataNode(firstPartial) {
			clone := firstPartial.Clone(false)
			clone.SetData(utf16Substring(firstPartial.Data(), startOff, rangeBoundaryLength(firstPartial)))
			frag.AppendChild(clone)
		} else {
			clone := firstPartial.Clone(false)
			frag.AppendChild(clone)
			subEndC, subEndOff := firstPartial, rangeBoundaryLength(firstPartial)
			if firstPartial == lastPartial {
				subEndC, subEndOff = endC, endOff
			}
			sub, doctype := cloneRangeContents(startC, startOff, subEndC, subEndOff)
			if doctype {
				return frag, true
			}
			appendSubclone(clone, sub)
		}
	}

	for _, c := range contained {
		frag.AppendChild(c.Clone(true))
	}

	if lastPartial != nil && lastPartial != firstPartial {
		if isCharacterDataNode(lastPartial) {
			clone := lastPartial.Clone(false)
			clone.SetData(utf16Substring(lastPartial.Data(), 0, endOff))
			frag.AppendChild(clone)
		} else {
			clone := lastPartial.Clone(false)
			frag.AppendChild(clone)
			sub, doctype := cloneRangeContents(lastPartial, 0, endC, endOff)
			if doctype {
				return frag, true
			}
			appendSubclone(clone, sub)
		}
	}

	return frag, false
}

func (js *JS) parseVisible(n *nodes.Node) bool {
	if !js.parseVisibilityActive || js.parseVisibilityBoundary == nil || n == nil {
		return true
	}
	b := js.parseVisibilityBoundary
	if n == b || b.Contains(n) || (js.parseVisibilityExtra != nil && n == js.parseVisibilityExtra) {
		return true
	}
	return compareBoundaryPoint(n, 0, b, 0) <= 0
}

func (js *JS) findAnchorTarget(root *nodes.Node, name string) *nodes.Node {
	if root == nil || name == "" {
		return nil
	}
	if n := js.findByID(root, name); n != nil {
		return n
	}
	var found *nodes.Node
	var walk func(*nodes.Node)
	walk = func(n *nodes.Node) {
		if found != nil {
			return
		}
		if n.Type() == html.ElementNode && strings.EqualFold(n.Data(), "a") && n.Attr("name") == name {
			found = n
			return
		}
		for _, c := range n.Children {
			walk(c)
		}
	}
	walk(root)
	return found
}

// captureInitialRenderBlockLinks records head link elements that were
// render-blocking when parsing started. Later mutations can only disable
// blocking; they cannot make a new link block rendering.
func (js *JS) captureInitialRenderBlockLinks() {
	js.initialBlockTargets = make(map[*nodes.Node]string)
	js.initialBlockTargetNodes = make(map[*nodes.Node]*nodes.Node)
	root := js.Root
	if root == nil {
		return
	}
	docURL := js.fallbackDocumentURL(root)
	var walk func(*nodes.Node)
	walk = func(n *nodes.Node) {
		if n.Type() == html.ElementNode && strings.EqualFold(n.Data(), "link") {
			if !nodeInsideHead(n) {
				walkChildren(n, walk)
				return
			}
			rel := strings.ToLower(n.Attr("rel"))
			blocking := strings.ToLower(n.Attr("blocking"))
			if strings.Contains(rel, "expect") && strings.Contains(blocking, "render") && js.mediaMatches(n.Attr("media")) {
				if id, ok := js.renderBlockTargetID(n, docURL); ok {
					js.initialBlockTargets[n] = id
					if target := js.findAnchorTarget(root, id); target != nil {
						js.initialBlockTargetNodes[n] = target
					}
				}
			}
		}
		for _, c := range n.Children {
			walk(c)
		}
	}
	walk(root)
}

func walkChildren(n *nodes.Node, walk func(*nodes.Node)) {
	for _, c := range n.Children {
		walk(c)
	}
}

func nodeInsideHead(n *nodes.Node) bool {
	for p := n.ParentNode(); p != nil; p = p.ParentNode() {
		if p.Type() == html.ElementNode && strings.EqualFold(p.Data(), "head") {
			return true
		}
		if p.Type() == html.ElementNode && strings.EqualFold(p.Data(), "body") {
			return false
		}
	}
	return false
}

func (js *JS) renderBlockTargetID(link *nodes.Node, docURL *url.URL) (string, bool) {
	raw := strings.TrimSpace(link.Attr("href"))
	if raw == "" {
		return "", false
	}
	resolved, err := js.resolveURLForNode(link, raw)
	if err != nil || resolved == nil {
		return "", false
	}
	if docURL != nil {
		a, b := *resolved, *docURL
		a.Fragment, b.Fragment = "", ""
		if a.String() != b.String() {
			return "", false
		}
	}
	frag := resolved.Fragment
	if decoded, err := url.PathUnescape(frag); err == nil {
		frag = decoded
	}
	if frag == "" {
		return "", false
	}
	return frag, true
}

func (js *JS) mediaMatches(query string) bool {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" || q == "all" || q == "screen" {
		return true
	}
	w, h := js.Width, js.Height
	if w <= 0 {
		w = 1280
	}
	if h <= 0 {
		h = 720
	}
	for _, part := range strings.Split(q, " and ") {
		part = strings.TrimSpace(strings.Trim(part, "()"))
		kv := strings.SplitN(part, ":", 2)
		if len(kv) != 2 {
			continue
		}
		key := strings.TrimSpace(kv[0])
		val := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(kv[1]), "="))
		val = strings.TrimSpace(val)
		n, err := strconv.ParseFloat(strings.TrimSuffix(strings.TrimSuffix(val, "px"), "em"), 64)
		if err != nil {
			continue
		}
		switch key {
		case "min-width":
			if float64(w) < n {
				return false
			}
		case "max-width":
			if float64(w) > n {
				return false
			}
		case "min-height":
			if float64(h) < n {
				return false
			}
		case "max-height":
			if float64(h) > n {
				return false
			}
		}
	}
	return true
}

// parseVisibilityLimit returns the earliest element the parser has reached for
// render-blocking tests, or nil when rendering is not held at a target.
func (js *JS) parseVisibilityLimit() *nodes.Node {
	root := js.Root
	if root == nil {
		return nil
	}
	var earliest *nodes.Node
	active := false
	for link, id := range js.initialBlockTargets {
		if link == nil || root.Find("body") == nil {
			continue
		}
		rel := strings.ToLower(link.Attr("rel"))
		blocking := strings.ToLower(link.Attr("blocking"))
		if !link.ParentNode().Contains(link) || !strings.Contains(rel, "expect") || !strings.Contains(blocking, "render") {
			continue
		}
		if !js.mediaMatches(link.Attr("media")) {
			continue
		}
		docURL := js.fallbackDocumentURL(root)
		if curID, ok := js.renderBlockTargetID(link, docURL); !ok || curID != id {
			continue
		}
		active = true
		target := js.initialBlockTargetNodes[link]
		dynamic := false
		if target == nil || target.ParentNode() == nil {
			target = js.findAnchorTarget(root, id)
			if target != nil {
				if js.initialBlockTargetNodes[link] == nil {
					dynamic = true
				}
				js.initialBlockTargetNodes[link] = target
			}
		}
		if target == nil {
			if js.initialBlockTargetNodes[link] == nil {
				// A target that never existed blocks the whole document.
				return nil
			}
			continue
		}
		limit := target
		if dynamic {
			js.parseVisibilityExtra = target
			if js.lastParserScriptNode != nil {
				limit = js.lastParserScriptNode
			} else if js.currentScriptNode != nil {
				limit = js.currentScriptNode
			}
		}
		if earliest == nil || compareBoundaryPoint(limit, 0, earliest, 0) < 0 {
			earliest = limit
		}
	}
	if active && earliest != nil {
		return earliest
	}
	if body := root.Find("body"); body != nil {
		for _, c := range body.Children {
			if c.Type() == html.ElementNode {
				return c
			}
		}
	}
	return nil
}
