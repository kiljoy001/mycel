package js

import (
	"net/url"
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
	if v := frame.Css("width"); v != "" {
		if f, _, err := style.ParseLength(&frame.Map, v); err == nil && f > 0 {
			winWidth = f
		}
	}
	if v := frame.Css("height"); v != "" {
		if f, _, err := style.ParseLength(&frame.Map, v); err == nil && f > 0 {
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
	prevWindow := global.Get("window")
	prevSelf := global.Get("self")
	prevDocument := global.Get("document")
	global.Set("window", win)
	global.Set("self", win)
	global.Set("document", doc)
	defer func() {
		global.Set("window", prevWindow)
		global.Set("self", prevSelf)
		global.Set("document", prevDocument)
	}()

	if _, err := vm.RunString(code); err != nil {
		log.Errorf("iframe script execution failed: %v", err)
	}
}
