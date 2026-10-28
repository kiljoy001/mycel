package js

import (
	"net/url"
	"strconv"
	"strings"

	"github.com/dop251/goja"
	log "github.com/psilva261/mycel/logger"
	"github.com/psilva261/mycel/nodes"
	"github.com/psilva261/mycel/style"
	"golang.org/x/net/html"
)

func (js *JS) populateIFrameWindow(win *goja.Object, frame *nodes.Node, frameURL *url.URL) {
	if win == nil || frame == nil {
		return
	}
	vm := js.Runtime
	winWidth, winHeight := 300.0, 150.0
	vw := frame.Css("width")
	if vw == "" {
		vw = frameInlineSize(frame, "width")
	}
	if vw != "" {
		v := vw
		if strings.HasSuffix(strings.TrimSpace(v), "%") {
			if pct, err := strconv.ParseFloat(strings.TrimSuffix(strings.TrimSpace(v), "%"), 64); err == nil {
				if pw, _ := js.documentViewportSize(frame.OwnerDocument()); pw > 0 {
					winWidth = pct * pw / 100
				}
			}
		} else if f, _, err := style.ParseLength(&frame.Map, v); err == nil && f > 0 {
			winWidth = f
		}
	}
	if winWidth == 300 {
		if f, err := strconv.ParseFloat(strings.TrimSpace(strings.TrimSuffix(frame.Attr("width"), "px")), 64); err == nil && f > 0 {
			winWidth = f
		}
	}
	if v := frame.Css("height"); v != "" {
		if f, _, err := style.ParseLength(&frame.Map, v); err == nil && f > 0 {
			winHeight = f
		}
	}
	if winHeight == 150 {
		if f, err := strconv.ParseFloat(strings.TrimSpace(strings.TrimSuffix(frame.Attr("height"), "px")), 64); err == nil && f > 0 {
			winHeight = f
		}
	}
	win.Set("innerWidth", winWidth)
	win.Set("innerHeight", winHeight)
	win.Set("outerWidth", winWidth)
	win.Set("outerHeight", winHeight)

	var doc *html.Node
	var err error
	docURL := "about:blank"
	if srcdoc := frame.Attr("srcdoc"); srcdoc != "" {
		doc, err = html.Parse(strings.NewReader(srcdoc))
	} else if frameURL != nil && js.Fetcher != nil {
		var buf []byte
		buf, _, err = js.Fetcher.Get(frameURL)
		if err != nil {
			log.Errorf("iframe fetch %s failed: %v", frameURL.String(), err)
			return
		}
		doc, err = html.Parse(strings.NewReader(string(buf)))
		docURL = frameURL.String()
	} else {
		doc, err = html.Parse(strings.NewReader("<!doctype html><html><head></head><body></body></html>"))
	}
	if err != nil || doc == nil {
		return
	}

	nt := nodes.NewNodeTree(doc, style.Map{}, make(map[*html.Node]style.Map), nil)
	nt.Map.ViewportWidth = int(winWidth)
	nt.Map.ViewportHeight = int(winHeight)
	frameStyle := strings.ToLower(frame.Attr("style"))
	nt.NonRendered = frame.HasAttr("hidden") || strings.Contains(frameStyle, "display: none") || strings.Contains(frameStyle, "display:none")
	nt.SetOwner(nt)
	if js.documentURLs != nil {
		if frameURL != nil {
			js.documentURLs[nt] = cloneURL(frameURL)
		} else {
			u, _ := url.Parse(docURL)
			js.documentURLs[nt] = u
		}
	}

	docObj := js.wrapNode(nt).ToObject(vm)
	_ = docObj.Set("URL", docURL)
	_ = docObj.Set("documentURI", docURL)
	win.Set("document", docObj)
	win.Set("eval", func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) > 0 {
			js.runScriptInWindow(win, docObj, call.Argument(0).String())
		}
		return goja.Undefined()
	})
	for _, name := range []string{"CSSStyleSheet", "CSSStyleRule", "CSSRule", "CSSPageRule", "CSSImportRule", "CSSMediaRule", "CSSKeyframesRule", "CSSKeyframeRule", "CSSNamespaceRule", "CSSFontFaceRule", "CSSContainerRule"} {
		if v := vm.Get(name); v != nil && !goja.IsUndefined(v) {
			win.Set(name, v)
		}
	}

	for _, script := range collectIFrameScripts(nt) {
		code := script.ContentString(true)
		if src := script.Attr("src"); src != "" {
			u, err := frameURL.Parse(src)
			if err != nil {
				log.Errorf("iframe script resolve %s failed: %v", src, err)
				continue
			}
			buf, _, err := js.Fetcher.Get(u)
			if err != nil {
				log.Errorf("iframe script fetch %s failed: %v", u.String(), err)
				continue
			}
			code = string(buf)
		}
		if code == "" {
			continue
		}
		if es5, err := transpile(code); err == nil {
			code = es5
		}
		js.runScriptInWindow(win, docObj, code)
	}
}

func collectIFrameScripts(root *nodes.Node) []*nodes.Node {
	var scripts []*nodes.Node
	var walk func(*nodes.Node)
	walk = func(n *nodes.Node) {
		if n == nil {
			return
		}
		if n.Type() == html.ElementNode && strings.EqualFold(n.Data(), "script") {
			scripts = append(scripts, n)
		}
		for _, c := range n.Children {
			walk(c)
		}
	}
	walk(root)
	return scripts
}

func (js *JS) runScriptInWindow(win, doc *goja.Object, code string) {
	vm := js.Runtime
	global := vm.GlobalObject()
	global.Set("window", win)
	global.Set("self", win)
	global.Set("document", doc)
	js.overrideMu.Lock()
	prevWin, prevDoc := js.overrideWindow, js.overrideDocument
	js.overrideWindow, js.overrideDocument = win, doc
	js.overrideMu.Unlock()
	defer func() {
		js.overrideMu.Lock()
		js.overrideWindow, js.overrideDocument = prevWin, prevDoc
		js.overrideMu.Unlock()
	}()

	if _, err := vm.RunString(code); err != nil {
		log.Errorf("iframe script execution failed: %v", err)
	}
}

func (js *JS) iframeViewportSize(frame *nodes.Node) (int, int) {
	w, h := 300, 150
	if frame != nil {
		vw := frame.Css("width")
		if vw == "" {
			vw = frameInlineSize(frame, "width")
		}
		if vw != "" {
			v := vw
			if strings.HasSuffix(strings.TrimSpace(v), "%") {
				if pct, err := strconv.ParseFloat(strings.TrimSuffix(strings.TrimSpace(v), "%"), 64); err == nil {
					if pw, _ := js.documentViewportSize(frame.OwnerDocument()); pw > 0 {
						w = int(pct * pw / 100)
					}
				}
			} else if f, _, err := style.ParseLength(&frame.Map, v); err == nil && f > 0 {
				w = int(f)
			}
		}
		if w == 300 {
			if f, err := strconv.ParseFloat(strings.TrimSpace(strings.TrimSuffix(frame.Attr("width"), "px")), 64); err == nil && f > 0 {
				w = int(f)
			}
		}
		if v := frame.Css("height"); v != "" {
			if f, _, err := style.ParseLength(&frame.Map, v); err == nil && f > 0 {
				h = int(f)
			}
		}
		if h == 150 {
			if f, err := strconv.ParseFloat(strings.TrimSpace(strings.TrimSuffix(frame.Attr("height"), "px")), 64); err == nil && f > 0 {
				h = int(f)
			}
		}
	}
	return w, h
}

// bindIFrameComputedStyle applies the iframe document's styles with the
// iframe viewport active before delegating to the normal getComputedStyle.
func (js *JS) bindIFrameComputedStyle(win *goja.Object, frame *nodes.Node) {
	vm := js.Runtime
	gcs := vm.GlobalObject().Get("getComputedStyle")
	fn, ok := goja.AssertFunction(gcs)
	if !ok {
		return
	}
	win.Set("getComputedStyle", func(call goja.FunctionCall) goja.Value {
		docVal := win.Get("document")
		doc := js.unwrapNode(docVal)
		if doc != nil {
			if frame != nil {
				fs := strings.ToLower(frame.Attr("style"))
				doc.NonRendered = frame.HasAttr("hidden") || strings.Contains(fs, "display: none") || strings.Contains(fs, "display:none")
			}
			js.refreshDocumentStyles()
			w, h := js.iframeViewportSize(frame)
			oldW, oldH := style.WindowWidth, style.WindowHeight
			oldMW, oldMH := style.MediaValues["width"], style.MediaValues["height"]
			style.WindowWidth, style.WindowHeight = w, h
			style.MediaValues["width"] = strconv.Itoa(w) + "px"
			style.MediaValues["height"] = strconv.Itoa(h) + "px"
			defer func() {
				style.WindowWidth, style.WindowHeight = oldW, oldH
				style.MediaValues["width"], style.MediaValues["height"] = oldMW, oldMH
			}()
			csss := js.collectDocumentStyles(doc)
			nodeMap := make(map[*html.Node]style.Map)
			for _, cssText := range csss {
				nm, err := style.FetchNodeMap(doc.DomSubtree, cssText)
				if err != nil {
					continue
				}
				style.MergeNodeMaps(nodeMap, nm)
			}
			registry := map[string]style.RegisteredProperty(nil)
			for _, mp := range nodeMap {
				if len(mp.Registered) > 0 {
					registry = mp.Registered
					break
				}
			}
			inherited := style.Map{Registered: registry, ViewportWidth: w, ViewportHeight: h}
			js.applyComputedStyles(doc, inherited, nodeMap)
			if html := findIframeHTMLNode(doc); html != nil {
				ov := strings.ToLower(html.Map.RawCss("overflow"))
				if strings.Contains(ov, "scroll") {
					w -= 15
					h -= 15
					if w < 0 {
						w = 0
					}
					if h < 0 {
						h = 0
					}
					style.MediaValues["width"] = strconv.Itoa(w) + "px"
					style.MediaValues["height"] = strconv.Itoa(h) + "px"
					inherited.ViewportWidth, inherited.ViewportHeight = w, h
					js.applyComputedStyles(doc, inherited, nodeMap)
				}
			}
		}
		v, err := fn(goja.Undefined(), call.Arguments...)
		if err != nil {
			return goja.Undefined()
		}
		return v
	})
}

func findIframeHTMLNode(doc *nodes.Node) *nodes.Node {
	if doc == nil {
		return nil
	}
	for _, c := range doc.Children {
		if c != nil && c.Type() == html.ElementNode && strings.EqualFold(c.Data(), "html") {
			return c
		}
	}
	return nil
}

func frameInlineSize(frame *nodes.Node, prop string) string {
	if frame == nil {
		return ""
	}
	for _, d := range parseInlineStyle(frame.Attr("style")) {
		if d.prop == prop {
			return strings.TrimSpace(d.val)
		}
	}
	return ""
}

func (js *JS) refreshSubdocumentStyles(doc *nodes.Node) {
	if doc == nil {
		return
	}
	w, h := doc.Map.ViewportWidth, doc.Map.ViewportHeight
	if w <= 0 {
		w = style.WindowWidth
	}
	if h <= 0 {
		h = style.WindowHeight
	}
	oldW, oldH := style.WindowWidth, style.WindowHeight
	oldMW, oldMH := style.MediaValues["width"], style.MediaValues["height"]
	style.WindowWidth, style.WindowHeight = w, h
	style.MediaValues["width"] = strconv.Itoa(w) + "px"
	style.MediaValues["height"] = strconv.Itoa(h) + "px"
	defer func() {
		style.WindowWidth, style.WindowHeight = oldW, oldH
		style.MediaValues["width"], style.MediaValues["height"] = oldMW, oldMH
	}()
	csss := js.collectDocumentStyles(doc)
	nodeMap := make(map[*html.Node]style.Map)
	for _, cssText := range csss {
		nm, err := style.FetchNodeMap(doc.DomSubtree, cssText)
		if err != nil {
			continue
		}
		style.MergeNodeMaps(nodeMap, nm)
	}
	registry := map[string]style.RegisteredProperty(nil)
	for _, mp := range nodeMap {
		if len(mp.Registered) > 0 {
			registry = mp.Registered
			break
		}
	}
	inherited := style.Map{Registered: registry, ViewportWidth: w, ViewportHeight: h}
	js.applyComputedStyles(doc, inherited, nodeMap)
}
