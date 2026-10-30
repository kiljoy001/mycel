package js

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/dop251/goja"
	"github.com/psilva261/mycel"
	log "github.com/psilva261/mycel/logger"
	"github.com/psilva261/mycel/nodes"
	"golang.org/x/net/html"
)

type scriptDescriptor struct {
	src        string
	inlineCode string
	isAsync    bool
	isDefer    bool
	isJS       bool
}

func Srcs(doc *nodes.Node) (srcs []string) {
	srcs = make([]string, 0, 3)

	iterateJsElements(doc, func(sc scriptDescriptor) {
		if !sc.isJS {
			return
		}
		src := strings.TrimSpace(sc.src)
		if src != "" && !blocked(src) {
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
	codes = make([]string, 0, 6)
	syncCodes := make([]string, 0, 3)
	deferCodes := make([]string, 0, 2)
	asyncCodes := make([]string, 0, 1)

	iterateJsElements(doc, func(sc scriptDescriptor) {
		if !sc.isJS {
			return
		}
		var code string
		if strings.TrimSpace(sc.inlineCode) != "" {
			code = sc.inlineCode
		} else if c, ok := downloads[sc.src]; ok {
			code = c
		}
		if strings.TrimSpace(code) == "" {
			return
		}
		if sc.isAsync {
			asyncCodes = append(asyncCodes, code)
		} else if sc.isDefer {
			deferCodes = append(deferCodes, code)
		} else {
			syncCodes = append(syncCodes, code)
		}
	})

	// Approximate browser scheduling: parser-blocking scripts first, then defer.
	// Async execution order is network-dependent; keep deterministic ordering by
	// running them after blocking/defer scripts in this pipeline.
	codes = append(codes, syncCodes...)
	codes = append(codes, deferCodes...)
	codes = append(codes, asyncCodes...)
	return
}

// scriptTextContent returns a script's child text content, excluding nested
// script elements (whose text belongs to those scripts).
func scriptTextContent(n *nodes.Node) string {
	var b strings.Builder
	var walk func(*nodes.Node)
	walk = func(cur *nodes.Node) {
		for _, c := range cur.Children {
			switch {
			case c.Type() == html.TextNode || c.Type() == html.NodeType(12):
				b.WriteString(c.Data())
			case c.Type() == html.ElementNode && !strings.EqualFold(c.Data(), "script"):
				walk(c)
			}
		}
	}
	walk(n)
	return b.String()
}

func iterateJsElements(doc *nodes.Node, fn func(sc scriptDescriptor)) {
	var f func(n *nodes.Node)
	f = func(n *nodes.Node) {
		if n.Type() == html.ElementNode && n.Data() == "script" {
			sc := scriptDescriptor{isJS: true}

			for _, a := range n.DomSubtree.Attr {
				switch strings.ToLower(a.Key) {
				case "type":
					t, err := mycel.NewContentType(a.Val, nil)
					if err != nil {
						log.Printf("t: %v", err)
					}
					if a.Val == "" || t.IsJS() {
						sc.isJS = true
					} else {
						sc.isJS = false
					}
				case "src":
					sc.src = a.Val
				case "async":
					sc.isAsync = true
				case "defer":
					sc.isDefer = true
				}
			}

			if sc.isJS {
				sc.inlineCode = n.ContentString(true)
				fn(sc)
			}
		}
		for _, c := range n.Children {
			f(c)
		}
	}

	f(doc)
}

func (js *JS) maybeExecuteScript(n *nodes.Node) {
	if n.Type() != html.ElementNode || n.Data() != "script" {
		return
	}
	for p := n.ParentNode(); p != nil; p = p.ParentNode() {
		if p.Type() == html.ElementNode && strings.EqualFold(p.Data(), "template") {
			return // template contents are inert until instantiated
		}
	}
	if js.isScriptExecutionSuppressed() {
		return
	}
	if !js.isInMainDocument(n) {
		return
	}
	if js.scriptExecuted(n) {
		return
	}

	isJS := true
	src := ""
	asyncAttr := false
	deferAttr := false
	for _, a := range n.DomSubtree.Attr {
		switch strings.ToLower(a.Key) {
		case "type":
			if strings.EqualFold(strings.TrimSpace(a.Val), "module") {
				break
			}
			t, err := mycel.NewContentType(a.Val, nil)
			if err == nil && a.Val != "" && !t.IsJS() {
				isJS = false
			}
		case "src":
			src = a.Val
		case "async":
			asyncAttr = true
		case "defer":
			deferAttr = true
		}
	}

	if !isJS {
		return
	}

	code := scriptTextContent(n)
	runScript := func(code string) {
		var current *nodes.Node = n
		if src := n.Attr("src"); src != "" && js.Fetcher != nil && js.Fetcher.Origin() != nil {
			if u, err := js.resolveURLForNode(n, src); err == nil {
				if (u.Scheme == "http" || u.Scheme == "https") && u.Host != js.Fetcher.Origin().Host {
					current = nil
				}
			}
		}
		js.scriptStack = append(js.scriptStack, current)
		defer func() { js.scriptStack = js.scriptStack[:len(js.scriptStack)-1] }()
		es5, err := transpile(code)
		if err != nil {
			log.Errorf("transpile error: %v", err)
			es5 = code
		}
		if _, err := js.Runtime.RunString(es5); err != nil {
			log.Errorf("Script execution error: %v", err)
			js.reportScriptError(err)
		}
	}

	if strings.TrimSpace(code) != "" {
		if strings.EqualFold(strings.TrimSpace(n.Attr("type")), "module") && js.delayDynamicResources {
			if !js.markScriptExecuted(n) {
				return
			}
			if js.scheduleInlineModuleLoad(n, code, func(bundled string) {
				js.scriptStack = append(js.scriptStack, n)
				defer func() { js.scriptStack = js.scriptStack[:len(js.scriptStack)-1] }()
				es5, err := transpile(bundled)
				if err != nil {
					es5 = bundled
				}
				if _, err := js.Runtime.RunString(es5); err != nil {
					log.Errorf("Script execution error: %v", err)
					js.reportScriptError(err)
				}
			}) {
				return
			}
		}
		if !js.markScriptExecuted(n) {
			return
		}
		log.Infof("Executing dynamically inserted script: %d bytes", len(code))
		run := func() {
			runScript(code)
		}
		if deferAttr {
			js.mu.Lock()
			loading := js.ReadyState == "loading"
			if loading {
				js.deferredScripts = append(js.deferredScripts, run)
				js.mu.Unlock()
				return
			}
			js.mu.Unlock()
			js.enqueueOrRun(run, true)
			return
		}
		js.enqueueOrRun(run, asyncAttr)
	} else if src != "" {
		js.mu.Lock()
		executingScheduled := js.executingScheduledScripts[n]
		js.mu.Unlock()
		if executingScheduled {
			js.mu.Lock()
			delete(js.executingScheduledScripts, n)
			js.mu.Unlock()
		}
		if js.delayDynamicResources && !js.isInitialNode(n) && !executingScheduled {
			js.mu.Lock()
			if js.scheduledScriptLoads == nil {
				js.scheduledScriptLoads = make(map[*nodes.Node]bool)
			}
			already := js.scheduledScriptLoads[n]
			js.scheduledScriptLoads[n] = true
			js.mu.Unlock()
			if !already {
				delay := trickleDelayMillis(src)
				if delay == 0 {
					delay = 16
				}
				js.scheduleRenderBlockerRelease(n)
				if timerVal := js.Runtime.Get("setTimeout"); timerVal != nil && !goja.IsUndefined(timerVal) {
					if timer, ok := goja.AssertFunction(timerVal); ok {
						node := n
						if _, err := timer(goja.Undefined(), js.Runtime.ToValue(func() {
							defer js.clearRenderBlocker(node)
							if js.resourceLoadCancelled(node) || !js.isInMainDocument(node) {
								return
							}
							js.mu.Lock()
							if js.executingScheduledScripts == nil {
								js.executingScheduledScripts = make(map[*nodes.Node]bool)
							}
							js.executingScheduledScripts[node] = true
							js.mu.Unlock()
							js.maybeExecuteScript(node)
						}), js.Runtime.ToValue(delay)); err == nil {
							return
						}
					}
				}
				js.clearRenderBlocker(n)
			}
			return
		}
		src = strings.TrimSpace(src)
		if src == "" || blocked(src) || js.Fetcher == nil {
			return
		}
		u, err := js.resolveURLForNode(n, src)
		if err != nil {
			log.Errorf("Dynamic script URL parse failed (src=%s): %v", src, err)
			js.dispatchScriptEvent(n, "error")
			return
		}
		buf, ct, err := js.Fetcher.Get(u)
		if err != nil {
			log.Errorf("Dynamic script download failed (%s): %v", u, err)
			js.dispatchScriptEvent(n, "error")
			return
		}
		if !ct.IsEmpty() && !ct.IsJS() && !strings.HasSuffix(strings.ToLower(u.Path), ".js") && !strings.HasSuffix(strings.ToLower(u.Path), ".mjs") {
			log.Infof("Skipping dynamic script due to non-JS content type (%s): %s", ct.MediaType, u)
			js.dispatchScriptEvent(n, "error")
			return
		}
		code = ct.Utf8(buf)
		if !js.markScriptExecuted(n) {
			return
		}
		log.Infof("Executing dynamically inserted external script: %s (%d bytes)", u, len(code))
		run := func() {
			runScript(code)
			js.dispatchScriptEvent(n, "load")
		}
		if deferAttr {
			js.mu.Lock()
			loading := js.ReadyState == "loading"
			if loading {
				js.deferredScripts = append(js.deferredScripts, run)
				js.mu.Unlock()
				return
			}
			js.mu.Unlock()
			js.enqueueOrRun(run, true)
			return
		}
		// Dynamically inserted external scripts never execute synchronously,
		// even without the async attribute.
		_ = asyncAttr
		js.enqueueOrRun(run, true)
	}
}

func (js *JS) dispatchScriptEvent(n *nodes.Node, eventType string) {
	if n == nil {
		return
	}
	crossOrigin := false
	if src := n.Attr("src"); src != "" && js.Fetcher != nil && js.Fetcher.Origin() != nil {
		if u, err := js.resolveURLForNode(n, src); err == nil {
			if (u.Scheme == "http" || u.Scheme == "https") && u.Host != js.Fetcher.Origin().Host {
				crossOrigin = true
			}
		}
	}
	run := func() {
		if crossOrigin {
			js.scriptStack = append(js.scriptStack, nil)
			defer func() { js.scriptStack = js.scriptStack[:len(js.scriptStack)-1] }()
		}
		js.TriggerEvent(js.wrapNode(n).ToObject(js.Runtime), eventType)
	}
	js.enqueueOrRun(run, true)
}

func (js *JS) scriptExecuted(n *nodes.Node) bool {
	js.mu.Lock()
	defer js.mu.Unlock()
	return js.executedScripts[n]
}

func (js *JS) markScriptExecuted(n *nodes.Node) bool {
	js.mu.Lock()
	defer js.mu.Unlock()
	if js.executedScripts[n] {
		return false
	}
	js.executedScripts[n] = true
	return true
}

func (js *JS) maybeExecuteInsertedNode(n *nodes.Node) {
	if n == nil {
		return
	}
	var walk func(*nodes.Node)
	walk = func(cur *nodes.Node) {
		if cur == nil {
			return
		}
		js.maybeExecuteScript(cur)
		for _, c := range cur.Children {
			walk(c)
		}
	}
	walk(n)
}

// isInMainDocument reports whether n is part of the document being driven by
// this JS instance, as opposed to a detached document created through
// DOMImplementation.createHTMLDocument or similar.
func (js *JS) isInMainDocument(n *nodes.Node) bool {
	root := js.Root
	if root == nil || n == nil {
		return false
	}
	for c := n; c != nil; {
		if c == root {
			return true
		}
		if c.IsShadowRoot() && c.ShadowHost != nil {
			c = c.ShadowHost
			continue
		}
		c = c.ParentNode()
	}
	return false
}

func (js *JS) isConnectedToDocument(n *nodes.Node) bool {
	for c := n; c != nil; c = c.ParentNode() {
		if c.Type() == html.DocumentNode {
			return true
		}
	}
	return false
}

// markSubtreeScriptsExecuted marks cloned script elements as already started so
// appending a cloned tree does not re-run its scripts.
func (js *JS) markSubtreeScriptsExecuted(n *nodes.Node) {
	if n == nil {
		return
	}
	if n.Type() == html.ElementNode && strings.EqualFold(n.Data(), "script") {
		js.mu.Lock()
		js.executedScripts[n] = true
		js.mu.Unlock()
	}
	for _, c := range n.Children {
		js.markSubtreeScriptsExecuted(c)
	}
}

func (js *JS) disableScripts(n *nodes.Node) {
	if n == nil {
		return
	}
	var walk func(*nodes.Node)
	walk = func(cur *nodes.Node) {
		if cur == nil {
			return
		}
		if cur.Type() == html.ElementNode && cur.Data() == "script" {
			js.mu.Lock()
			js.executedScripts[cur] = true
			js.mu.Unlock()
		}
		for _, c := range cur.Children {
			walk(c)
		}
	}
	walk(n)
}

func (js *JS) reportScriptError(err error) {
	if err == nil {
		return
	}
	js.mu.Lock()
	if js.reportingError {
		js.mu.Unlock()
		log.Errorf("uncaught exception while reporting an exception: %v", err)
		return
	}
	js.reportingError = true
	js.mu.Unlock()
	defer func() {
		js.mu.Lock()
		js.reportingError = false
		js.mu.Unlock()
	}()
	vm := js.Runtime
	win := vm.GlobalObject()
	var errorVal goja.Value = vm.ToValue(err.Error())
	if ex, ok := err.(*goja.Exception); ok {
		errorVal = ex.Value()
	}
	// Deliver an ErrorEvent to listeners on window.
	ev := vm.NewObject()
	if proto := js.protos["ErrorEvent"]; proto != nil {
		ev.SetPrototype(proto)
	}
	ev.Set("_type", "error")
	ev.Set("message", err.Error())
	ev.Set("error", errorVal)
	ev.Set("_bubbles", false)
	ev.Set("_cancelable", true)
	ev.Set("_defaultPrevented", false)
	ev.Set("_isTrusted", false)
	ev.Set("_eventPhase", 0)
	ev.Set("_target", goja.Null())
	ev.Set("_currentTarget", goja.Null())
	ev.Set("__skipOnHandler", true)
	js.dispatchEventJS(goja.FunctionCall{This: win, Arguments: []goja.Value{ev}})

	fn, ok := goja.AssertFunction(win.Get("onerror"))
	if !ok {
		return
	}
	_, _ = fn(goja.Undefined(), vm.ToValue(err.Error()), vm.ToValue(""), vm.ToValue(0), vm.ToValue(0), errorVal)
}

// trickleDelayMillis extracts the delay from a WPT trickle pipe directive such
// as "?pipe=trickle(d1)".
func trickleDelayMillis(text string) int {
	m := reTrickleDelay.FindStringSubmatch(text)
	if len(m) != 2 {
		return 0
	}
	n, err := strconv.Atoi(m[1])
	if err != nil || n <= 0 {
		return 0
	}
	return n * 1000
}

var reTrickleDelay = regexp.MustCompile(`(?i)trickle\(d([0-9]+)\)`)
