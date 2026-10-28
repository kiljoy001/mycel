package js

import (
	"regexp"
	"strings"

	"github.com/dop251/goja"
	"github.com/psilva261/mycel/nodes"
)

// addRenderBlocker marks a resource as holding back the first rendering
// opportunity.
func (js *JS) addRenderBlocker(n *nodes.Node) {
	if n == nil {
		return
	}
	js.mu.Lock()
	if js.renderBlockerNodes == nil {
		js.renderBlockerNodes = make(map[*nodes.Node]bool)
	}
	if !js.renderBlockerNodes[n] {
		js.renderBlockerNodes[n] = true
		js.pendingRenderBlockers++
	}
	js.mu.Unlock()
}

func (js *JS) clearRenderBlocker(n *nodes.Node) {
	if n == nil {
		return
	}
	js.mu.Lock()
	if js.renderBlockerNodes[n] {
		delete(js.renderBlockerNodes, n)
		if js.pendingRenderBlockers > 0 {
			js.pendingRenderBlockers--
		}
	}
	js.mu.Unlock()
}

func (js *JS) hasPendingRenderBlockers() bool {
	js.mu.Lock()
	defer js.mu.Unlock()
	return js.pendingRenderBlockers > 0
}

// cancelResourceLoads aborts pending loads below n (used when a render-blocking
// element is removed from the document).
func (js *JS) cancelResourceLoads(n *nodes.Node) {
	if n == nil {
		return
	}
	var walk func(*nodes.Node)
	walk = func(cur *nodes.Node) {
		js.mu.Lock()
		if js.cancelledResourceLoads == nil {
			js.cancelledResourceLoads = make(map[*nodes.Node]bool)
		}
		js.cancelledResourceLoads[cur] = true
		js.mu.Unlock()
		js.clearRenderBlocker(cur)
		for _, c := range cur.Children {
			walk(c)
		}
	}
	walk(n)
}

func (js *JS) resourceLoadCancelled(n *nodes.Node) bool {
	js.mu.Lock()
	defer js.mu.Unlock()
	return js.cancelledResourceLoads[n]
}

// nodeBlocksRendering reports whether the element's blocking attribute includes
// "render".
func nodeBlocksRendering(n *nodes.Node) bool {
	if n == nil {
		return false
	}
	for _, token := range strings.Fields(strings.ToLower(n.Attr("blocking"))) {
		if token == "render" {
			return true
		}
	}
	return false
}

// scheduleRenderBlockerLoad arranges for a delayed resource load to release its
// render blocker when it completes.
func (js *JS) scheduleRenderBlockerRelease(n *nodes.Node) {
	if n == nil || !nodeBlocksRendering(n) {
		return
	}
	js.addRenderBlocker(n)
}

var reInlineModuleImport = regexp.MustCompile(`(?m)^\s*import\s+["']([^"']+)["']\s*;?`)

// bundleInlineModule inlines static imports using the document's fetcher so
// inline module scripts can run in the goja runtime.
func (js *JS) bundleInlineModule(n *nodes.Node, code string) (string, int) {
	maxDelay := 0
	code = reInlineModuleImport.ReplaceAllStringFunc(code, func(m string) string {
		sub := reInlineModuleImport.FindStringSubmatch(m)
		if len(sub) < 2 {
			return ""
		}
		if d := trickleDelayMillis(sub[1]); d > maxDelay {
			maxDelay = d
		}
		u, err := js.resolveURLForNode(n, sub[1])
		if err != nil || js.Fetcher == nil {
			return ""
		}
		buf, ct, err := js.Fetcher.Get(u)
		if err != nil {
			return ""
		}
		return ct.Utf8(buf) + "\n"
	})
	code = regexp.MustCompile(`(?m)^\s*export\s+default\s+`).ReplaceAllString(code, "")
	code = regexp.MustCompile(`(?m)^\s*export\s+`).ReplaceAllString(code, "")
	return code, maxDelay
}

// scheduleInlineModuleLoad defers an inline module script until its static
// imports have loaded, holding back rendering when requested.
func (js *JS) scheduleInlineModuleLoad(n *nodes.Node, code string, run func(string)) bool {
	if !js.delayDynamicResources {
		return false
	}
	bundled, delay := js.bundleInlineModule(n, code)
	if nodeBlocksRendering(n) {
		js.addRenderBlocker(n)
	}
	if delay == 0 {
		delay = 16
	}
	timerVal := js.Runtime.Get("setTimeout")
	if timerVal == nil || goja.IsUndefined(timerVal) {
		if nodeBlocksRendering(n) {
			js.clearRenderBlocker(n)
		}
		return false
	}
	timer, ok := goja.AssertFunction(timerVal)
	if !ok {
		if nodeBlocksRendering(n) {
			js.clearRenderBlocker(n)
		}
		return false
	}
	node := n
	if _, err := timer(goja.Undefined(), js.Runtime.ToValue(func() {
		defer js.clearRenderBlocker(node)
		if js.resourceLoadCancelled(node) || !js.isInMainDocument(node) {
			return
		}
		run(bundled)
		js.dispatchScriptEvent(node, "load")
	}), js.Runtime.ToValue(delay)); err != nil {
		js.clearRenderBlocker(n)
		return false
	}
	return true
}
