package js

import (
	"sort"
	"strings"

	"github.com/dop251/goja"
	log "github.com/psilva261/mycel/logger"
	"github.com/psilva261/mycel/nodes"
	"github.com/psilva261/mycel/style"
	"golang.org/x/net/html"
)

func (js *JS) documentForStyles() *nodes.Node {
	if js.Root == nil {
		return nil
	}
	if js.Root.Type() == html.DocumentNode {
		return js.Root
	}
	return js.Root.OwnerDocument()
}

func (js *JS) maybeRefreshStylesForMutation(n *nodes.Node) {
	if n == nil || !js.subtreeAffectsStyles(n) {
		return
	}
	js.refreshDocumentStyles()
}

func (js *JS) subtreeAffectsStyles(n *nodes.Node) bool {
	if n == nil {
		return false
	}
	if n.Type() == html.ElementNode {
		tag := strings.ToLower(n.Data())
		if tag == "style" {
			return true
		}
		if tag == "link" {
			// Any link mutation can flip stylesheet participation (e.g. rel changes).
			return true
		}
	}
	for _, c := range n.Children {
		if js.subtreeAffectsStyles(c) {
			return true
		}
	}
	return false
}

func (js *JS) isStylesheetLinkNode(n *nodes.Node) bool {
	relTokens := splitASCIISpaceSeparatedTokens(strings.ToLower(n.Attr("rel")))
	hasStylesheet := false
	hasAlternate := false
	for _, tok := range relTokens {
		switch tok {
		case "stylesheet":
			hasStylesheet = true
		case "alternate":
			hasAlternate = true
		}
	}
	if !hasStylesheet || hasAlternate {
		return false
	}
	t := strings.ToLower(strings.TrimSpace(n.Attr("type")))
	return t == "" || t == "text/css"
}

func (js *JS) isTemplateInertNode(n *nodes.Node) bool {
	for p := n; p != nil; p = p.ParentNode() {
		if p.Type() == html.ElementNode && strings.ToLower(p.Data()) == "template" {
			return true
		}
	}
	return false
}

func (js *JS) linkMediaMatches(n *nodes.Node) bool {
	if n == nil {
		return true
	}
	m := strings.TrimSpace(n.Attr("media"))
	if m == "" {
		return true
	}
	matches, err := style.MatchQuery(m, style.MediaValues)
	if err != nil {
		log.Errorf("style media match error (%s): %v", m, err)
		return false
	}
	return matches
}

func (js *JS) collectDocumentStyles(doc *nodes.Node) []string {
	csss := make([]string, 0, 8)
	csss = append(csss, style.AddOnCSS)

	doc.Traverse(func(_ int, n *nodes.Node) {
		if n.Type() != html.ElementNode {
			return
		}
		if js.isTemplateInertNode(n) {
			return
		}
		switch strings.ToLower(n.Data()) {
		case "style":
			t := strings.ToLower(strings.TrimSpace(n.Attr("type")))
			if (t == "" || t == "text/css") && js.linkMediaMatches(n) {
				cssText := js.expandStyleImports(n, n.ContentString(true), js.isInitialNode(n))
				if strings.TrimSpace(cssText) != "" {
					csss = append(csss, cssText)
				}
			}
		case "link":
			if !js.isStylesheetLinkNode(n) || !js.linkMediaMatches(n) {
				return
			}
			href := strings.TrimSpace(n.Attr("href"))
			if href == "" || js.Fetcher == nil {
				js.dispatchLinkEvent(n, "error")
				return
			}
			u, err := js.resolveURLForNode(n, href)
			if err != nil {
				log.Errorf("stylesheet linked url error (%s): %v", href, err)
				js.dispatchLinkEvent(n, "error")
				return
			}
			buf, ct, err := js.Fetcher.Get(u)
			if err != nil {
				log.Errorf("stylesheet fetch error (%s): %v", u, err)
				js.dispatchLinkEvent(n, "error")
				return
			}
			if ct.IsCSS() {
				csss = append(csss, string(buf))
				js.dispatchLinkEvent(n, "load")
				return
			}
			lp := strings.ToLower(u.Path)
			trimmed := strings.TrimSpace(string(buf))
			if ct.IsEmpty() && (strings.HasSuffix(lp, ".css") || strings.HasPrefix(trimmed, "/*")) {
				csss = append(csss, string(buf))
				js.dispatchLinkEvent(n, "load")
				return
			}
			js.dispatchLinkEvent(n, "error")
		}
	})

	return csss
}

func (js *JS) refreshDocumentStyles() {
	doc := js.documentForStyles()
	if doc == nil || doc.DomSubtree == nil {
		return
	}
	applyForRoot := func(root *nodes.Node) {
		if root == nil || root.DomSubtree == nil {
			return
		}
		csss := js.collectDocumentStyles(root)
		nodeMap := make(map[*html.Node]style.Map)
		for _, cssText := range csss {
			nm, err := style.FetchNodeMap(root.DomSubtree, cssText)
			if err != nil {
				log.Errorf("dynamic style parse error: %v", err)
				continue
			}
			style.MergeNodeMaps(nodeMap, nm)
		}
		js.applyComputedStyles(root, style.Map{}, nodeMap)
	}

	applyForRoot(doc)
	for _, sr := range js.shadowRootsSnapshot() {
		applyForRoot(sr)
	}
}

func (js *JS) applyComputedStyles(n *nodes.Node, parent style.Map, nodeMap map[*html.Node]style.Map) {
	if n == nil || n.DomSubtree == nil {
		return
	}

	cs := style.Map{
		Declarations: make(map[string]style.Declaration),
	}
	cs = parent.ApplyChildStyle(cs, false)
	if m, ok := nodeMap[n.DomSubtree]; ok {
		cs = cs.ApplyChildStyle(m, true)
	}
	styleAttr := style.NewMap(n.DomSubtree)
	cs = cs.ApplyChildStyle(styleAttr, true)
	if n.Type() == html.TextNode {
		cs.Declarations["display"] = style.Declaration{
			Prop: "display",
			Val:  "inline",
		}
	}
	cs.DomTree = n
	n.Map = cs
	for _, c := range n.Children {
		js.applyComputedStyles(c, cs, nodeMap)
	}
}

func (js *JS) handleElementAttributeMutation(n *nodes.Node, attr string) {
	if n == nil || n.Type() != html.ElementNode {
		return
	}
	tag := strings.ToLower(n.Data())
	attr = strings.ToLower(attr)

	switch attr {
	case "class", "id", "style":
		js.refreshDocumentStyles()
	}

	switch tag {
	case "script":
		switch attr {
		case "src", "type", "async", "defer":
			js.maybeExecuteScript(n)
		}
	case "style":
		switch attr {
		case "type", "media", "disabled":
			js.maybeRefreshStylesForMutation(n)
		}
	case "link":
		switch attr {
		case "href", "rel", "type", "media", "disabled":
			js.clearLinkEventState(n)
			js.maybeRefreshStylesForMutation(n)
		}
	}
}

func (js *JS) clearLinkEventState(n *nodes.Node) {
	if n == nil {
		return
	}
	js.mu.Lock()
	delete(js.linkEventState, n)
	js.mu.Unlock()
}

func (js *JS) dispatchLinkEvent(n *nodes.Node, eventType string) {
	if n == nil {
		return
	}
	// Avoid repeatedly firing identical load/error events for unchanged link state.
	sig := eventType + "|" + strings.TrimSpace(n.Attr("href")) + "|" + strings.TrimSpace(strings.ToLower(n.Attr("rel"))) + "|" + strings.TrimSpace(strings.ToLower(n.Attr("type"))) + "|" + strings.TrimSpace(strings.ToLower(n.Attr("media")))
	js.mu.Lock()
	if prev, ok := js.linkEventState[n]; ok && prev == sig {
		js.mu.Unlock()
		return
	}
	js.linkEventState[n] = sig
	js.mu.Unlock()

	target := js.wrapNode(n)
	if target == nil || goja.IsNull(target) || goja.IsUndefined(target) {
		return
	}
	js.TriggerEvent(target.ToObject(js.Runtime), eventType)
}

func serializeInlineStyleDeclarations(decls map[string]style.Declaration) string {
	if len(decls) == 0 {
		return ""
	}
	keys := make([]string, 0, len(decls))
	for k := range decls {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		v := strings.TrimSpace(decls[k].Val)
		if v == "" {
			continue
		}
		parts = append(parts, k+": "+v)
	}
	return strings.Join(parts, "; ")
}

func (js *JS) setInlineStyleProperty(n *nodes.Node, prop, val string) {
	if n == nil {
		return
	}
	m := style.NewMap(n.DomSubtree)
	m.SetCss(strings.ToLower(strings.TrimSpace(prop)), val)
	s := serializeInlineStyleDeclarations(m.Declarations)
	if s == "" {
		n.RemoveAttribute("style")
	} else {
		n.SetAttr("style", s)
	}
	js.refreshDocumentStyles()
}

func (js *JS) removeInlineStyleProperty(n *nodes.Node, prop string) string {
	if n == nil {
		return ""
	}
	prop = strings.ToLower(strings.TrimSpace(prop))
	m := style.NewMap(n.DomSubtree)
	old := m.Css(prop)
	delete(m.Declarations, prop)
	s := serializeInlineStyleDeclarations(m.Declarations)
	if s == "" {
		n.RemoveAttribute("style")
	} else {
		n.SetAttr("style", s)
	}
	js.refreshDocumentStyles()
	return old
}
