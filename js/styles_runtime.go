package js

import (
	"net/url"
	"regexp"
	"strconv"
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

	preferredTitle := ""
	explicitPreferred := false
	js.mu.Lock()
	if js.preferredStyleTitle != nil {
		preferredTitle = js.preferredStyleTitle[doc]
		_, explicitPreferred = js.preferredStyleTitle[doc]
	}
	js.mu.Unlock()
	doc.Traverse(func(_ int, n *nodes.Node) {
		if preferredTitle != "" || n.Type() != html.ElementNode {
			return
		}
		switch strings.ToLower(n.Data()) {
		case "style":
			if t := strings.TrimSpace(n.Attr("title")); t != "" {
				preferredTitle = t
			}
		case "link":
			if js.isStylesheetLinkNode(n) {
				if t := strings.TrimSpace(n.Attr("title")); t != "" {
					preferredTitle = t
				}
			}
		}
	})
	doc.Traverse(func(_ int, n *nodes.Node) {
		if n.Type() != html.ElementNode {
			return
		}
		if js.isTemplateInertNode(n) {
			return
		}
		switch strings.ToLower(n.Data()) {
		case "style":
			if title := strings.TrimSpace(n.Attr("title")); title != "" && preferredTitle != "" && title != preferredTitle {
				return
			}
			if sv := js.styleSheetForNode(n); sv != nil && !goja.IsUndefined(sv) && !goja.IsNull(sv) {
				if dv := sv.ToObject(js.Runtime).Get("disabled"); dv != nil && !goja.IsUndefined(dv) && !goja.IsNull(dv) && dv.ToBoolean() {
					return
				}
			}
			t := strings.ToLower(n.Attr("type"))
			if (t == "" || t == "text/css") && js.linkMediaMatches(n) {
				rawCSS := n.ContentString(true)
				if js.delayDynamicResources && !js.isInitialNode(n) && strings.Contains(rawCSS, "@import") {
					js.dispatchLinkEvent(n, "load")
				}
				cssText := js.expandStyleImports(n, rawCSS, true)
				if sv := js.styleSheetForNode(n); sv != nil && !goja.IsUndefined(sv) && !goja.IsNull(sv) {
					so := sv.ToObject(js.Runtime)
					if dv := so.Get("__dirty"); dv != nil && !goja.IsUndefined(dv) && dv.ToBoolean() {
						cssText = strings.Join(sheetRulesValue(so.Get("__rules")), "\n")
					}
				}
				cssText = rewriteCSSURLsAgainst(js.documentBaseURL(doc), cssText)
				if strings.TrimSpace(cssText) != "" {
					csss = append(csss, cssText)
				}
			}
		case "link":
			if n.HasAttr("disabled") {
				return
			}
			linkTitle := strings.TrimSpace(n.Attr("title"))
			relAlt := false
			for _, tok := range splitASCIISpaceSeparatedTokens(strings.ToLower(n.Attr("rel"))) {
				if tok == "alternate" {
					relAlt = true
				}
			}
			if relAlt {
				// Alternate stylesheets are only enabled when a meta
				// default-style element selects their title.
				if !explicitPreferred || linkTitle == "" || linkTitle != preferredTitle {
					return
				}
			} else {
				if linkTitle != "" && preferredTitle != "" && linkTitle != preferredTitle {
					return
				}
				if !js.isStylesheetLinkNode(n) {
					return
				}
			}
			if !js.linkMediaMatches(n) {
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
				if js.isInitialNode(n) || js.loadedStyleLink(n) || !js.delayDynamicResources {
					csss = append(csss, rewriteCSSURLsAgainst(u, string(buf)))
				}
				js.dispatchLinkEvent(n, "load")
				return
			}
			lp := strings.ToLower(u.Path)
			trimmed := strings.TrimSpace(string(buf))
			if ct.IsEmpty() && (strings.HasSuffix(lp, ".css") || strings.HasPrefix(trimmed, "/*")) {
				if js.isInitialNode(n) || js.loadedStyleLink(n) || !js.delayDynamicResources {
					csss = append(csss, rewriteCSSURLsAgainst(u, string(buf)))
				}
				js.dispatchLinkEvent(n, "load")
				return
			}
			js.dispatchLinkEvent(n, "error")
		}
	})

	return csss
}

func (js *JS) refreshDocumentStyles() {
	cleanupPseudo := js.markAllDynamicPseudoAttributes()
	defer cleanupPseudo()
	js.keyframesCache = nil
	doc := js.documentForStyles()
	if doc == nil || doc.DomSubtree == nil {
		return
	}
	applyForRoot := func(root *nodes.Node, inherited style.Map) {
		if root == nil || root.DomSubtree == nil {
			return
		}
		csss := js.collectDocumentStyles(root)
		csss = append(csss, root.AdoptedStyleTexts...)
		nodeMap := make(map[*html.Node]style.Map)
		for _, cssText := range csss {
			nm, err := style.FetchNodeMap(root.DomSubtree, cssText)
			if err != nil {
				log.Errorf("dynamic style parse error: %v", err)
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
		inherited.Registered = registry
		js.applyComputedStyles(root, inherited, nodeMap)
	}

	applyForRoot(doc, style.Map{})
	for _, sr := range js.shadowRootsSnapshot() {
		parent := style.Map{}
		if sr.ShadowHost != nil {
			parent = sr.ShadowHost.Map
		}
		applyForRoot(sr, parent)
		js.applyShadowTreeRules(doc, sr)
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
	var nodeStyle style.Map
	if m, ok := nodeMap[n.DomSubtree]; ok {
		nodeStyle = m
		cs = cs.ApplyChildStyle(m, true)
	}
	styleAttr := style.NewMap(n.DomSubtree)
	// Resolve explicit 'inherit' against the parent's computed style; the
	// element's own stylesheet declarations must not shadow inheritance.
	for k, d := range styleAttr.Declarations {
		low := strings.ToLower(strings.TrimSpace(d.Val))
		if low == "inherit" || (low == "unset" && style.IsInheritable(k)) {
			if pv := strings.TrimSpace(parent.Css(k)); pv != "" {
				d.Val = pv
				styleAttr.Declarations[k] = d
			}
		}
	}
	cs = cs.ApplyChildStyle(styleAttr, true)
	if len(nodeStyle.BeforeDeclarations) > 0 {
		cs.BeforeDeclarations = nodeStyle.BeforeDeclarations
	}
	if len(nodeStyle.AfterDeclarations) > 0 {
		cs.AfterDeclarations = nodeStyle.AfterDeclarations
	}
	if len(nodeStyle.PseudoDeclarations) > 0 {
		cs.PseudoDeclarations = nodeStyle.PseudoDeclarations
	}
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

// applyInlineStyleToNodeMap propagates inline styles to the node's style map
// even while the node is disconnected, so later layout sees them.
func (js *JS) applyInlineStyleToNodeMap(n *nodes.Node) {
	if n == nil || n.DomSubtree == nil {
		return
	}
	inline := style.NewMap(n.DomSubtree)
	if n.Map.Declarations == nil {
		n.Map.Declarations = make(map[string]style.Declaration)
	}
	for k, v := range inline.Declarations {
		n.Map.Declarations[k] = v
	}
}

func (js *JS) handleElementAttributeMutation(n *nodes.Node, attr string) {
	if n == nil || n.Type() != html.ElementNode {
		return
	}
	tag := strings.ToLower(n.Data())
	attr = strings.ToLower(attr)
	js.markLayoutDirty()
	js.stylesDirty = true

	if tag == "input" {
		switch attr {
		case "type":
			js.applyInputTypeChange(n)
		case "multiple", "min", "max", "step":
			if js.inputValues != nil {
				if cur, ok := js.inputValues[n]; ok {
					js.setInputValue(n, cur)
				}
			}
		}
	}

	if strings.HasPrefix(attr, "aria-") {
		if m, ok := js.ariaSingle[n]; ok {
			delete(m, attr)
		}
		if m, ok := js.ariaLists[n]; ok {
			delete(m, attr)
		}
		if m, ok := js.ariaListCache[n]; ok {
			delete(m, attr)
		}
	}

	if (tag == "body" || tag == "frameset") && strings.HasPrefix(attr, "on") {
		switch strings.TrimPrefix(attr, "on") {
		case "blur", "error", "focus", "load", "scroll", "resize":
			if wrapper := js.nodeCache[n]; wrapper != nil {
				raw := n.Attr(attr)
				wrapper.Set("__"+attr, goja.Null())
				var handler goja.Value = goja.Null()
				if raw != "" {
					if fn, err := js.Runtime.RunString("(function(event){\n" + raw + "\n})"); err == nil {
						handler = fn
						wrapper.Set("__"+attr, fn)
					}
				}
				if win := js.Runtime.Get("window"); win != nil && !goja.IsUndefined(win) && !goja.IsNull(win) {
					win.ToObject(js.Runtime).Set(attr, handler)
				}
			}
		}
	}

	switch attr {
	case "class", "id", "style":
		js.refreshDocumentStyles()
	}

	if tag == "iframe" && (attr == "width" || attr == "height" || attr == "style") {
		if ow := js.nodeCache[n]; ow != nil {
			if cv := ow.Get("__contentWindow"); cv != nil && !goja.IsUndefined(cv) && !goja.IsNull(cv) {
				if dv := cv.ToObject(js.Runtime).Get("document"); dv != nil && !goja.IsUndefined(dv) {
					if doc := js.unwrapNode(dv); doc != nil {
						if attr == "width" {
							if f, err := strconv.Atoi(strings.TrimSpace(n.Attr("width"))); err == nil && f > 0 {
								doc.Map.ViewportWidth = f
							}
						} else if attr == "style" {
							if v := frameInlineSize(n, "width"); v != "" {
								if f, _, err := style.ParseLength(&n.Map, v); err == nil && f > 0 {
									doc.Map.ViewportWidth = int(f)
								}
							}
						} else if f, err := strconv.Atoi(strings.TrimSpace(n.Attr("height"))); err == nil && f > 0 {
							doc.Map.ViewportHeight = f
						}
					}
				}
			}
		}
	}

	switch tag {
	case "script":
		switch attr {
		case "blocking":
			js.clearRenderBlocker(n)
		case "src", "type", "async", "defer":
			js.maybeExecuteScript(n)
		}
	case "style":
		switch attr {
		case "blocking":
			js.clearRenderBlocker(n)
		case "type", "media", "disabled":
			js.maybeRefreshStylesForMutation(n)
		}
	case "link":
		switch attr {
		case "blocking":
			js.clearRenderBlocker(n)
		case "href", "rel", "type", "media", "disabled":
			js.clearLinkEventState(n)
			js.maybeRefreshStylesForMutation(n)
		}
	}

	js.mu.Lock()
	observers := make([]*goja.Object, len(js.activeObservers))
	copy(observers, js.activeObservers)
	js.mu.Unlock()

	if !js.isMutationObserversSuppressed() {
		for _, obs := range observers {
			if js.isObserving(obs, n, "attributes") && js.observesAttribute(obs, attr) {
				js.queueAttributeMutation(obs, n, attr)
			}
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
	fire := func() {
		if js.resourceLoadCancelled(n) {
			return
		}
		if eventType == "load" {
			js.mu.Lock()
			if js.loadedStyleLinks == nil {
				js.loadedStyleLinks = make(map[*nodes.Node]bool)
			}
			js.loadedStyleLinks[n] = true
			js.mu.Unlock()
			js.markDirty()
		}
		js.TriggerEvent(target.ToObject(js.Runtime), eventType)
		js.clearRenderBlocker(n)
	}
	delay := int64(0)
	if js.delayDynamicResources && !js.isInitialNode(n) {
		delay = int64(trickleDelayMillis(n.Attr("href")))
		if delay == 0 {
			delay = 16
		}
		js.scheduleRenderBlockerRelease(n)
	}
	if timerVal := js.Runtime.Get("setTimeout"); timerVal != nil && !goja.IsUndefined(timerVal) {
		if timer, ok := goja.AssertFunction(timerVal); ok {
			if _, err := timer(goja.Undefined(), js.Runtime.ToValue(fire), js.Runtime.ToValue(delay)); err == nil {
				return
			}
		}
	}
	fire()
}

func toASCIILower(s string) string {
	var sb strings.Builder
	sb.Grow(len(s))
	for i := 0; i < len(s); i++ {
		c := s[i]
		if 'A' <= c && c <= 'Z' {
			c += 'a' - 'A'
		}
		sb.WriteByte(c)
	}
	return sb.String()
}

type cssDecl struct {
	prop string
	val  string
}

func parseInlineStyle(s string) []cssDecl {
	var res []cssDecl
	v := strings.TrimSpace(s)
	if v == "" {
		return res
	}
	depth := 0
	inQuote := byte(0)
	start := 0
	for i := 0; i <= len(v); i++ {
		ch := byte(';')
		if i < len(v) {
			ch = v[i]
		}
		if inQuote != 0 {
			if ch == inQuote {
				inQuote = 0
			}
			continue
		}
		if ch == '\\' && i+1 < len(v) {
			i++
			continue
		}
		switch ch {
		case '\'', '"':
			inQuote = ch
		case '(':
			depth++
		case ')':
			if depth > 0 {
				depth--
			}
		case ';':
			if depth != 0 {
				continue
			}
			part := strings.TrimSpace(v[start:i])
			start = i + 1
			if part == "" {
				continue
			}
			colon := strings.Index(part, ":")
			if colon <= 0 {
				continue
			}
			k := strings.ToLower(strings.TrimSpace(part[:colon]))
			val := normalizeImportantWhitespace(strings.TrimSpace(part[colon+1:]))
			if k != "" {
				found := false
				for idx, d := range res {
					if d.prop == k {
						res[idx].val = val
						found = true
						break
					}
				}
				if !found {
					res = append(res, cssDecl{prop: k, val: val})
				}
			}
		}
	}
	for i, d := range res {
		if d.prop == "font" {
			res[i].val = normalizeFontValue(d.val)
		}
	}
	return res
}

func normalizeFontValue(val string) string {
	val = strings.TrimSpace(val)
	if val == "" {
		return val
	}
	depth := 0
	inQuote := byte(0)
	var sb strings.Builder
	for i := 0; i < len(val); i++ {
		ch := val[i]
		if inQuote != 0 {
			sb.WriteByte(ch)
			if ch == inQuote {
				inQuote = 0
			}
			continue
		}
		switch ch {
		case '\'', '"':
			sb.WriteByte(ch)
			inQuote = ch
		case '(':
			sb.WriteByte(ch)
			depth++
		case ')':
			sb.WriteByte(ch)
			if depth > 0 {
				depth--
			}
		case '/':
			if depth == 0 {
				sb.WriteString(" / ")
			} else {
				sb.WriteByte(ch)
			}
		default:
			sb.WriteByte(ch)
		}
	}
	return strings.TrimSpace(sb.String())
}

func serializeInlineStyle(decls []cssDecl) string {
	if len(decls) == 0 {
		return ""
	}
	decls = canonicalizeInlineDecls(decls)
	decls = combineOverflowDecls(decls)
	var sb strings.Builder
	for _, d := range decls {
		v := strings.TrimSpace(d.val)
		if v == "" {
			continue
		}
		sb.WriteString(d.prop)
		sb.WriteString(": ")
		sb.WriteString(v)
		sb.WriteString("; ")
	}
	res := sb.String()
	if len(res) > 1 {
		res = res[:len(res)-1]
	}
	return res
}

func serializeInlineStyleRaw(decls []cssDecl) string {
	var sb strings.Builder
	for _, d := range decls {
		v := strings.TrimSpace(d.val)
		if v == "" {
			continue
		}
		sb.WriteString(d.prop)
		sb.WriteString(": ")
		sb.WriteString(v)
		sb.WriteString("; ")
	}
	res := sb.String()
	if len(res) > 1 {
		res = res[:len(res)-1]
	}
	return res
}

func serializeInlineStyleDeclarations(decls map[string]style.Declaration) string {
	if len(decls) == 0 {
		return ""
	}
	var keys []string
	for k := range decls {
		keys = append(keys, k)
	}
	for i := 0; i < len(keys); i++ {
		for j := i + 1; j < len(keys); j++ {
			if keys[j] < keys[i] {
				keys[i], keys[j] = keys[j], keys[i]
			}
		}
	}

	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		v := strings.TrimSpace(decls[k].Val)
		if v == "" {
			continue
		}
		parts = append(parts, k+": "+v)
	}
	if len(parts) == 0 {
		return ""
	}
	return strings.Join(parts, "; ") + ";"
}

func maskWPTPlaceholders(v string) (string, bool) {
	if !strings.Contains(v, "{{") {
		return v, false
	}
	var sb strings.Builder
	changed := false
	for {
		i := strings.Index(v, "{{")
		if i < 0 {
			sb.WriteString(v)
			break
		}
		j := strings.Index(v[i+2:], "}}")
		if j < 0 {
			sb.WriteString(v)
			break
		}
		sb.WriteString(v[:i])
		sb.WriteString("placeholder")
		v = v[i+2+j+2:]
		changed = true
	}
	return sb.String(), changed
}

var reStepsFunction = regexp.MustCompile(`(?i)\bsteps\(\s*([^,()\s]+)`)

func splitCalcTopLevel(expr string) (byte, []string) {
	depth := 0
	for i := 0; i < len(expr); i++ {
		switch expr[i] {
		case '(':
			depth++
		case ')':
			if depth > 0 {
				depth--
			}
		case '+', '-', '*', '/':
			if depth == 0 {
				op := expr[i]
				parts := []string{}
				start := 0
				for j := i; j < len(expr); j++ {
					if expr[j] == op {
						parts = append(parts, strings.TrimSpace(expr[start:j]))
						start = j + 1
					}
				}
				parts = append(parts, strings.TrimSpace(expr[start:]))
				return op, parts
			}
		}
	}
	return 0, nil
}

func mathTypeLengthLike(t string) bool {
	return t == "length" || t == "percentage" || t == "length-percentage"
}

func calcExpressionTypeValid(value string) bool {
	v := strings.TrimSpace(value)
	low := strings.ToLower(v)
	if !strings.HasPrefix(low, "calc(") || !strings.HasSuffix(v, ")") {
		return true
	}
	expr := strings.TrimSpace(v[len("calc(") : len(v)-1])
	for {
		if strings.HasPrefix(expr, "(") && strings.HasSuffix(expr, ")") {
			expr = strings.TrimSpace(expr[1 : len(expr)-1])
			continue
		}
		break
	}
	if op, parts := splitCalcTopLevel(expr); op != 0 {
		switch op {
		case '+', '-':
			hasLen, hasNum := false, false
			for _, part := range parts {
				t := style.MathValueTypeForArg(part)
				if mathTypeLengthLike(t) {
					hasLen = true
				} else if t == "number" {
					hasNum = true
				}
			}
			return !(hasLen && hasNum)
		case '*', '/':
			types := make([]string, 0, len(parts))
			for _, part := range parts {
				types = append(types, style.MathValueTypeForArg(part))
			}
			if op == '/' {
				for _, t := range types[1:] {
					if t != "number" && t != "" {
						return false
					}
				}
				return true
			}
			countLength := 0
			for _, t := range types {
				if mathTypeLengthLike(t) {
					countLength++
				}
			}
			return countLength <= 1
		}
	}
	return true
}

func calcRequiresKnownType(prop string) bool {
	switch prop {
	case "font-size", "width", "height", "min-width", "min-height", "max-width", "max-height",
		"margin-top", "margin-right", "margin-bottom", "margin-left",
		"padding-top", "padding-right", "padding-bottom", "padding-left",
		"top", "right", "bottom", "left", "text-indent", "letter-spacing", "word-spacing",
		"gap", "row-gap", "column-gap", "outline-offset", "border-top-width",
		"border-right-width", "border-bottom-width", "border-left-width", "outline-width":
		return true
	}
	return false
}

func invalidStepsTiming(value string) bool {
	for _, m := range reStepsFunction.FindAllStringSubmatch(value, -1) {
		if len(m) < 2 {
			continue
		}
		tok := strings.TrimSpace(m[1])
		switch strings.ToLower(tok) {
		case "calc", "var", "min", "max", "clamp":
			continue
		}
		if strings.ContainsAny(tok, ".eE") {
			return true
		}
		n, err := strconv.Atoi(tok)
		if err != nil || n <= 0 {
			return true
		}
	}
	return false
}

func (js *JS) setInlineStyleProperty(n *nodes.Node, prop, val string) {
	if (prop == "animation-timing-function" || prop == "transition-timing-function") && invalidStepsTiming(val) {
		return
	}
	if n == nil {
		return
	}
	prop = strings.ToLower(strings.TrimSpace(prop))
	val = strings.TrimSpace(val)
	val = style.StripCSSComments(val)
	if !strings.HasPrefix(prop, "--") && !isKnownInlinePropertyName(prop) {
		return
	}
	if prop == "all" {
		decls := parseInlineStyle(n.Attr("style"))
		next := make([]cssDecl, 0, len(decls)+1)
		for _, d := range decls {
			if d.prop == "all" || !isAllAffectedProperty(d.prop) {
				next = append(next, d)
			}
		}
		if val != "" {
			next = append(next, cssDecl{prop: "all", val: val})
		}
		if str := serializeInlineStyle(next); str == "" {
			n.RemoveAttribute("style")
		} else {
			n.SetAttr("style", str)
		}
		js.refreshDocumentStyles()
		return
	}
	if val == "" {
		if !inlineHasDeclaration(parseInlineStyle(n.Attr("style")), prop) {
			return
		}
		hadStyleAttr := n.HasAttr("style")
		oldVal := animationStyleValue(n, prop)
		if oldVal == "" {
			oldVal = n.Css(prop)
		}
		decls := parseInlineStyle(n.Attr("style"))
		next := decls[:0]
		for _, d := range decls {
			if d.prop != prop {
				next = append(next, d)
			}
		}
		if s := serializeInlineStyle(next); s == "" {
			if hadStyleAttr {
				n.SetAttr("style", "")
			} else {
				n.RemoveAttribute("style")
			}
		} else {
			n.SetAttr("style", s)
		}
		js.refreshDocumentStyles()
		js.recordTransition(n, prop, oldVal, n.Css(prop))
		return
	}
	lowPct := strings.ToLower(val)
	if (strings.Contains(lowPct, "sign(") || strings.Contains(lowPct, "abs(")) && strings.Contains(lowPct, "%") && !strings.Contains(lowPct, "progress(") {
		allowed := style.PercentResolvesForProperty(prop) || prop == "font-size" || prop == "line-height"
		if !allowed {
			return
		}
	}
	lvMinMax := strings.ToLower(strings.TrimSpace(val))
	if (strings.HasPrefix(lvMinMax, "min(") || strings.HasPrefix(lvMinMax, "max(")) &&
		(strings.Contains(lvMinMax, "hz") || strings.Contains(lvMinMax, "dpi") || strings.Contains(lvMinMax, "dpcm") || strings.Contains(lvMinMax, "dppx") || strings.Contains(lvMinMax, "fr")) {
		return
	}
	requestedVal := val
	if prop == "background-image" {
		lv := strings.ToLower(strings.TrimSpace(val))
		if strings.Contains(lv, "attr(") && (strings.HasPrefix(lv, "attr(") || strings.HasPrefix(lv, "image-set(") || strings.HasPrefix(lv, "src(") || strings.HasPrefix(lv, "image(")) {
			return
		}
	}
	if prop == "background-image" && !strings.Contains(strings.ToLower(val), "attr(") && (strings.HasPrefix(strings.ToLower(val), "url(") || style.ContainsURLRequestModifier(val)) {
		canon, ok := style.CanonicalURLRequestModifiers(val)
		if !ok {
			return
		}
		decls := parseInlineStyle(n.Attr("style"))
		found := false
		for i := range decls {
			if decls[i].prop == prop {
				decls[i].val = canon
				found = true
				break
			}
		}
		if !found {
			decls = append(decls, cssDecl{prop: prop, val: canon})
		}
		if s := serializeInlineStyle(decls); s == "" {
			n.RemoveAttribute("style")
		} else {
			n.SetAttr("style", s)
		}
		js.setInlinePropertyBaseURL(n, prop)
		js.refreshDocumentStyles()
		return
	}
	originalVal := val
	maskedPlaceholders := false
	if masked, changed := maskWPTPlaceholders(val); changed {
		val = masked
		maskedPlaceholders = true
	}
	if canon, ok := style.CanonicalizeSingleMinMax(&n.Map, val, false); ok {
		val = canon
	}
	randomValue := strings.Contains(strings.ToLower(val), "random(")
	if !strings.HasPrefix(prop, "--") && randomValue {
		if !style.ValidRandomPropertyValue(prop, val) {
			return
		}
		val = style.CanonicalizeRandomValue(val)
		decls := parseInlineStyle(n.Attr("style"))
		found := false
		for i := range decls {
			if decls[i].prop == prop {
				decls[i].val = val
				found = true
				break
			}
		}
		if !found {
			decls = append(decls, cssDecl{prop: prop, val: val})
		}
		if s := serializeInlineStyle(decls); s == "" {
			n.RemoveAttribute("style")
		} else {
			n.SetAttr("style", s)
		}
		js.refreshDocumentStyles()
		return
	}
	if strings.HasPrefix(prop, "--") {
		if strings.Contains(strings.ToLower(val), "attr(") && !strings.Contains(strings.ToLower(val), "if(") {
			resolved, ok := js.resolveAttrFunction(n, prop, val)
			if attrValueReferencesProperty(n, val, prop, map[string]bool{}) {
				// Keep attr() that depends on this same custom property so the
				// cycle is detected during computed-value resolution.
			} else if !ok {
				if !attrValueReferencesCustomProperty(n, val, map[string]bool{}) {
					return
				}
			} else if resolved == "" && attrValueReferencesCustomProperty(n, val, map[string]bool{}) {
				// Preserve the original attr() when it resolves through a
				// custom-property cycle to an empty value.
			} else if strings.Contains(strings.ToLower(resolved), "attr(") ||
				(strings.Contains(strings.ToLower(resolved), "var(") && strings.Contains(strings.ToLower(resolved), strings.ToLower(prop))) {
				// An unresolved self-referential substitution is a cycle;
				// setting the property has no effect.
				val = ""
			} else {
				val = resolved
			}
		}
		decls := parseInlineStyle(n.Attr("style"))
		if val == "" {
			next := decls[:0]
			for _, d := range decls {
				if d.prop != prop {
					next = append(next, d)
				}
			}
			decls = next
		} else {
			found := false
			for i := range decls {
				if decls[i].prop == prop {
					decls[i].val = val
					found = true
					break
				}
			}
			if !found {
				decls = append(decls, cssDecl{prop: prop, val: val})
			}
		}
		if s := serializeInlineStyle(decls); s == "" {
			n.RemoveAttribute("style")
		} else {
			n.SetAttr("style", s)
		}
		js.refreshDocumentStyles()
		return
	}
	if strings.Contains(strings.ToLower(val), "var(") {
		decls := parseInlineStyle(n.Attr("style"))
		found := false
		for i := range decls {
			if decls[i].prop == prop {
				decls[i].val = val
				found = true
				break
			}
		}
		if !found {
			decls = append(decls, cssDecl{prop: prop, val: val})
		}
		if s := serializeInlineStyle(decls); s == "" {
			n.RemoveAttribute("style")
		} else {
			n.SetAttr("style", s)
		}
		js.refreshDocumentStyles()
		return
	}
	if canon, ok := style.CanonicalIdentFunction(val); !ok {
		return
	} else {
		val = canon
	}
	if prop == "content" && strings.Contains(strings.ToLower(val), "attr(") {
		// Keep attr() in specified content; computed style resolves it.
	} else if resolved, ok := js.resolveAttrFunction(n, prop, val); ok {
		val = resolved
	} else {
		return
	}
	if prop == "background-image" {
		val = canonicalizeImageFunction(val)
	}
	if val != "" {
		val = style.BalanceMathParens(val)
	}
	if val != "" && strings.Contains(strings.ToLower(val), "progress(") && !style.ValidProgress(prop, val) {
		return
	}
	if val != "" {
		val = style.SimplifyProgress(nil, val, false)
	}
	relativeColor := val != "" && style.IsColorProperty(prop) && style.SupportedRelativeColor(val)
	calcSizeValue := strings.HasPrefix(strings.ToLower(strings.TrimSpace(val)), "calc-size(")
	progressValue := strings.Contains(strings.ToLower(val), "progress(")
	textIndentPercent := prop == "text-indent" && strings.Contains(val, "%")
	skipMath := relativeColor || calcSizeValue || progressValue || textIndentPercent || randomValue
	if val != "" && !skipMath && !style.ValidMathSyntax(val) && prop != "background-image" {
		return
	}
	if val != "" && !skipMath && style.TypedArithmeticDimensionInvalid(&n.Map, prop, val) {
		return
	}
	if val != "" && !skipMath {
		if typ := style.MathValueType(val); typ != "" && !style.MathTypeAllowedForProperty(prop, val, typ) {
			return
		} else if typ == "" && strings.Contains(strings.ToLower(val), "calc(") && calcRequiresKnownType(prop) && !calcExpressionTypeValid(val) {
			return
		}
		origCalc := strings.HasPrefix(strings.ToLower(strings.TrimSpace(val)), "calc(")
		val = style.SimplifyTypedArithmetic(&n.Map, prop, val)
		val = style.SimplifyPercentMath(&n.Map, prop, val)
		if typ := style.MathValueType(val); typ != "" && !style.MathTypeAllowedForProperty(prop, val, typ) {
			return
		}
		val = style.NormalizeMathSerialization(val)
		if typ := style.MathValueType(val); typ != "" && !style.MathTypeAllowedForProperty(prop, val, typ) {
			return
		}
		lowVal := strings.ToLower(strings.TrimSpace(val))
		if origCalc && !strings.HasPrefix(lowVal, "calc(") &&
			!strings.HasPrefix(lowVal, "min(") && !strings.HasPrefix(lowVal, "max(") && !strings.HasPrefix(lowVal, "clamp(") &&
			style.ContainsMathFunction(val) {
			val = "calc(" + val + ")"
		}
	}
	if val != "" {
		val = style.CanonicalTreeCounting(val)
		if !style.ValidTreeCounting(val) {
			return
		}
	}
	if val != "" && style.IsIntegerProperty(prop) && style.HasNonIntegerBareNumber(val) {
		return
	}
	if prop == "display" && val != "" && !isCSSWideKeywordValue(val) {
		canon, ok := style.CanonicalDisplay(val)
		if !ok {
			return
		}
		val = canon
	}
	if val != "" && style.IsColorProperty(prop) && !style.ValidColor(val) && !relativeColor && !randomValue {
		if !(prop == "outline-color" && strings.EqualFold(val, "invert")) {
			return
		}
	}
	if val != "" && prop == "opacity" && !style.ValidOpacity(val) {
		return
	}
	if val != "" && style.IsInsetProperty(prop) {
		canon, ok := style.CanonicalInset(val, style.IsInsetShorthand(prop))
		if !ok {
			return
		}
		val = canon
	}
	if val != "" && prop == "object-position" {
		if !style.ValidObjectPosition(val) {
			return
		}
		val = style.SerializeObjectPosition(&n.Map, val)
	}
	if val != "" && prop == "overlay" {
		switch strings.ToLower(val) {
		case "auto", "none", "inherit", "initial", "unset", "revert", "revert-layer":
		default:
			return
		}
	}
	if val != "" && prop == "box-sizing" {
		switch strings.ToLower(val) {
		case "content-box", "border-box", "inherit", "initial", "unset", "revert":
		default:
			return
		}
	}
	if val != "" && style.IsSizingProperty(prop) {
		canon, ok := style.CanonicalSizing(prop, val)
		if !ok {
			return
		}
		val = canon
	}
	if val != "" && style.IsAspectRatioProperty(prop) {
		canon, ok := style.CanonicalAspectRatio(val)
		if !ok {
			return
		}
		val = canon
	}
	if val != "" && style.IsContainIntrinsicSizeProperty(prop) {
		canon, ok := style.CanonicalContainIntrinsicSize(prop, val)
		if !ok {
			return
		}
		val = canon
	}
	if val != "" && prop == "position" {
		switch strings.ToLower(val) {
		case "static", "relative", "absolute", "fixed", "sticky", "-webkit-sticky",
			"inherit", "initial", "unset", "revert", "revert-layer":
		default:
			return
		}
	}
	if val != "" && prop == "z-index" {
		lv := strings.ToLower(val)
		ok := lv == "auto" || lv == "inherit" || lv == "initial" || lv == "unset" || lv == "revert"
		if !ok {
			if i, err := strconv.Atoi(lv); err == nil {
				_ = i
				ok = true
			} else if style.IsBareIntegerLiteral(lv) {
				ok = true
			} else if strings.Contains(lv, "sibling-index(") || strings.Contains(lv, "sibling-count(") ||
				strings.Contains(lv, "calc(") || strings.Contains(lv, "abs(") || strings.Contains(lv, "sign(") ||
				strings.Contains(lv, "min(") || strings.Contains(lv, "max(") || strings.Contains(lv, "clamp(") ||
				strings.Contains(lv, "round(") {
				ok = true
			}
		}
		if !ok {
			return
		}
	}
	if val != "" && prop == "reading-flow" {
		switch strings.ToLower(val) {
		case "normal", "flex-visual", "flex-flow", "grid-rows", "grid-columns", "grid-order", "source-order":
		default:
			return
		}
	}
	if val != "" && prop == "reading-order" {
		ok := false
		if strings.HasPrefix(strings.ToLower(val), "calc(") && strings.HasSuffix(val, ")") {
			ok = true
		} else if _, err := strconv.Atoi(val); err == nil {
			ok = true
		}
		if !ok {
			return
		}
	}

	if prop == "font-size" && strings.EqualFold(n.Data(), "html") {
		fs := strings.TrimSpace(val)
		if strings.HasSuffix(strings.ToLower(fs), "px") {
			if f, err := strconv.ParseFloat(strings.TrimSpace(fs[:len(fs)-2]), 64); err == nil {
				style.SetRootFontSize(n.Root(), f)
			}
		}
	}
	if maskedPlaceholders {
		val = originalVal
	}
	oldVal := animationStyleValue(n, prop)
	if oldVal == "" && val != "" {
		oldVal = n.Css(prop)
	}
	styleAttr := n.Attr("style")
	decls := parseInlineStyle(styleAttr)
	oldRawVal := ""
	for _, d := range decls {
		if d.prop == prop {
			oldRawVal = d.val
			break
		}
	}

	setDecl := func(p, v string) {
		for i := range decls {
			if decls[i].prop == p {
				decls = append(decls[:i], decls[i+1:]...)
				break
			}
		}
		decls = append(decls, cssDecl{prop: p, val: v})
	}
	removeDecl := func(p string) {
		var next []cssDecl
		for _, d := range decls {
			if d.prop != p {
				next = append(next, d)
			}
		}
		decls = next
	}
	if val == "" {
		var nextDecls []cssDecl
		for _, d := range decls {
			if d.prop != prop {
				nextDecls = append(nextDecls, d)
			}
		}
		decls = nextDecls
	} else {
		for i, d := range decls {
			if d.prop == prop {
				decls = append(decls[:i], decls[i+1:]...)
				break
			}
		}
		decls = append(decls, cssDecl{prop: prop, val: val})
	}
	if prop == "contain-intrinsic-size" {
		if val == "" {
			removeDecl("contain-intrinsic-width")
			removeDecl("contain-intrinsic-height")
		} else if w, h, ok := style.ExpandContainIntrinsicSize(val); ok {
			setDecl("contain-intrinsic-width", w)
			setDecl("contain-intrinsic-height", h)
			removeDecl(prop)
		}
	}
	if prop == "flex" && val != "" {
		expanded := style.ExpandShorthand(style.Declaration{Prop: "flex", Val: val})
		if len(expanded) > 0 {
			for _, d := range expanded {
				setDecl(d.Prop, d.Val)
			}
			removeDecl(prop)
		}
	}
	expandedBox := strings.HasPrefix(prop, "margin-") || strings.HasPrefix(prop, "padding-")
	if prop == "margin" || prop == "padding" {
		expandedBox = true
		removeDecl(prop)
		if val == "" {
			for _, side := range []string{"top", "right", "bottom", "left"} {
				removeDecl(prop + "-" + side)
			}
		} else if isCSSWideKeywordValue(val) {
			for _, side := range []string{"top", "right", "bottom", "left"} {
				removeDecl(prop + "-" + side)
			}
			setDecl(prop, val)
		} else {
			for _, d := range style.ExpandShorthand(style.Declaration{Prop: prop, Val: val}) {
				setDecl(d.Prop, d.Val)
			}
		}
	}
	if prop == "font-variant" && val != "" {
		for _, lh := range fontVariantLonghandNames {
			removeDecl(lh)
		}
	}
	if isFontVariantLonghand(prop) && val != "" {
		values := make(map[string]string, len(fontVariantLonghandNames))
		for _, lh := range fontVariantLonghandNames {
			values[lh] = "normal"
		}
		for _, d := range decls {
			if d.prop == "font-variant" {
				for k, v := range fontVariantValuesFromShorthand(d.val) {
					values[k] = v
				}
			}
		}
		for _, d := range decls {
			if isFontVariantLonghand(d.prop) {
				values[d.prop] = d.val
			}
		}
		values[prop] = val
		removeDecl("font-variant")
		for _, lh := range fontVariantLonghandNames {
			setDecl(lh, values[lh])
		}
	}
	if prop == "font" && val != "" {
		removeDecl("font-variant")
		for _, lh := range fontVariantLonghandNames {
			removeDecl(lh)
		}
	}

	var s string
	if expandedBox {
		s = serializeInlineStyleRaw(decls)
	} else {
		s = serializeInlineStyle(decls)
	}
	oldAttr := n.Attr("style")
	if oldAttr != "" {
		oldAttr = serializeInlineStyle(parseInlineStyle(oldAttr))
	}
	js.setInlinePropertyBaseURL(n, prop)
	if s == "" {
		if n.Attr("style") == "" {
			n.RemoveAttribute("style")
		}
	} else {
		n.SetAttr("style", s)
	}
	js.setPendingAttributeOld(n, "style", oldAttr)
	js.handleElementAttributeMutation(n, "style")
	if val != "" {
		trFrom, trTo := oldVal, val
		if prop == "text-indent" {
			if oldRawVal != "" {
				trFrom = oldRawVal
			}
			trTo = requestedVal
		}
		js.recordTransition(n, prop, trFrom, trTo)
	} else {
		js.refreshDocumentStyles()
		js.recordTransition(n, prop, oldVal, n.Css(prop))
		return
	}
	js.refreshDocumentStyles()
}

func (js *JS) removeInlineStyleProperty(n *nodes.Node, prop string) string {
	if n == nil {
		return ""
	}
	prop = strings.ToLower(strings.TrimSpace(prop))
	styleAttr := n.Attr("style")
	decls := parseInlineStyle(styleAttr)
	var nextDecls []cssDecl
	old := ""
	found := false
	removeShorthandSide := func(p string) bool {
		if prop != "margin" && prop != "padding" {
			return false
		}
		return strings.HasPrefix(p, prop+"-")
	}
	for _, d := range decls {
		if d.prop == prop {
			old = d.val
			found = true
		}
		if prop == "all" {
			if d.prop != "all" && !isAllAffectedProperty(d.prop) {
				nextDecls = append(nextDecls, d)
			}
			continue
		}
		if d.prop != prop && !removeShorthandSide(d.prop) {
			nextDecls = append(nextDecls, d)
		} else if d.prop != "all" {
			if removeShorthandSide(d.prop) {
				found = true
			}
		}
	}
	if !found && prop != "all" {
		return ""
	}
	s := serializeInlineStyle(nextDecls)
	oldAttr := n.Attr("style")
	if oldAttr != "" {
		oldAttr = serializeInlineStyle(parseInlineStyle(oldAttr))
	}
	n.SetAttr("style", s)
	js.setPendingAttributeOld(n, "style", oldAttr)
	js.handleElementAttributeMutation(n, "style")
	js.refreshDocumentStyles()
	return old
}

func combineOverflowDecls(decls []cssDecl) []cssDecl {
	xi, yi := -1, -1
	for i, d := range decls {
		switch d.prop {
		case "overflow-x":
			xi = i
		case "overflow-y":
			yi = i
		}
	}
	if xi < 0 || yi < 0 {
		return decls
	}
	x := strings.TrimSpace(decls[xi].val)
	y := strings.TrimSpace(decls[yi].val)
	val := x
	if x != y {
		val = x + " " + y
	}
	out := make([]cssDecl, 0, len(decls)-1)
	for i, d := range decls {
		if i == yi {
			continue
		}
		if i == xi {
			out = append(out, cssDecl{prop: "overflow", val: val})
			continue
		}
		out = append(out, d)
	}
	return out
}

type canonDecl struct {
	prop  string
	val   string
	prio  int
	order int
}

func splitDeclPriority(v string) (string, int) {
	v = strings.TrimSpace(v)
	low := strings.ToLower(v)
	if strings.HasSuffix(low, "!important") {
		return strings.TrimSpace(v[:len(v)-len("!important")]), 1
	}
	return v, 0
}

func withPriority(v string, prio int) string {
	if prio != 0 {
		return v + " !important"
	}
	return v
}

func splitCSSSpace(v string) []string {
	var out []string
	var b strings.Builder
	depth := 0
	quote := byte(0)
	for i := 0; i < len(v); i++ {
		c := v[i]
		if quote != 0 {
			b.WriteByte(c)
			if c == '\\' && i+1 < len(v) {
				i++
				b.WriteByte(v[i])
			} else if c == quote {
				quote = 0
			}
			continue
		}
		switch c {
		case '\'', '"':
			quote = c
			b.WriteByte(c)
		case '(':
			depth++
			b.WriteByte(c)
		case ')':
			if depth > 0 {
				depth--
			}
			b.WriteByte(c)
		case ' ', '\t', '\r', '\n', '\f':
			if depth == 0 {
				if b.Len() > 0 {
					out = append(out, b.String())
					b.Reset()
				}
			} else {
				b.WriteByte(c)
			}
		default:
			b.WriteByte(c)
		}
	}
	if b.Len() > 0 {
		out = append(out, b.String())
	}
	return out
}

func expandFourValues(v string) []string {
	p := splitCSSSpace(v)
	switch len(p) {
	case 1:
		return []string{p[0], p[0], p[0], p[0]}
	case 2:
		return []string{p[0], p[1], p[0], p[1]}
	case 3:
		return []string{p[0], p[1], p[2], p[1]}
	case 4:
		return []string{p[0], p[1], p[2], p[3]}
	}
	return nil
}

func compressFourValues(v [4]string) string {
	if v[1] == v[3] {
		if v[0] == v[2] {
			if v[0] == v[1] {
				return v[0]
			}
			return v[0] + " " + v[1]
		}
		return v[0] + " " + v[1] + " " + v[2]
	}
	return v[0] + " " + v[1] + " " + v[2] + " " + v[3]
}

func isBorderStyleToken(t string) bool {
	switch strings.ToLower(t) {
	case "none", "hidden", "dotted", "dashed", "solid", "double", "groove", "ridge", "inset", "outset":
		return true
	}
	return false
}

func isBorderWidthToken(t string) bool {
	lt := strings.ToLower(t)
	switch lt {
	case "thin", "medium", "thick":
		return true
	}
	if strings.HasPrefix(lt, "calc(") || strings.HasPrefix(lt, "min(") || strings.HasPrefix(lt, "max(") || strings.HasPrefix(lt, "clamp(") || strings.HasPrefix(lt, "var(") {
		return true
	}
	for i := 0; i < len(t); i++ {
		if t[i] >= '0' && t[i] <= '9' || t[i] == '.' || t[i] == '-' || t[i] == '+' {
			return true
		}
	}
	return false
}

func parseBorderTriple(v string) (string, string, string) {
	width, style, color := "medium", "none", "currentcolor"
	var colorParts []string
	for _, tok := range splitCSSSpace(v) {
		switch {
		case isBorderStyleToken(tok):
			style = strings.ToLower(tok)
		case color == "currentcolor" && isBorderWidthToken(tok):
			width = tok
		default:
			colorParts = append(colorParts, tok)
		}
	}
	if len(colorParts) > 0 {
		color = strings.Join(colorParts, " ")
	}
	return width, style, color
}

func borderShorthandValue(width, style, color string) string {
	var parts []string
	if width != "medium" {
		parts = append(parts, width)
	}
	if style != "none" {
		parts = append(parts, style)
	}
	if color != "currentcolor" {
		parts = append(parts, color)
	}
	if len(parts) == 0 {
		return "medium"
	}
	return strings.Join(parts, " ")
}

var borderSideNames = []string{"top", "right", "bottom", "left"}

func canonicalizeInlineDecls(decls []cssDecl) []cssDecl {
	if len(decls) == 0 {
		return decls
	}
	hasAll := false
	for _, d := range decls {
		if d.prop == "all" {
			hasAll = true
			break
		}
	}
	if hasAll {
		kept := make([]cssDecl, 0, len(decls))
		for _, d := range decls {
			if d.prop == "all" || !isAllAffectedProperty(d.prop) {
				kept = append(kept, d)
			}
		}
		decls = kept
	}
	recs := make(map[string]canonDecl)
	var recOrder []string
	add := func(prop, val string, prio, order int) {
		prop = strings.ToLower(strings.TrimSpace(prop))
		val = strings.TrimSpace(val)
		if prop == "" || val == "" {
			return
		}
		if old, ok := recs[prop]; ok {
			if prio < old.prio || (prio == old.prio && order < old.order) {
				return
			}
		} else {
			recOrder = append(recOrder, prop)
		}
		recs[prop] = canonDecl{prop: prop, val: val, prio: prio, order: order}
	}

	for i, d := range decls {
		prop := strings.ToLower(strings.TrimSpace(d.prop))
		val, prio := splitDeclPriority(d.val)
		if prop == "-webkit-line-clamp" {
			prop = "line-clamp"
		}
		if isCSSWideKeywordValue(val) {
			add(prop, val, prio, i)
			continue
		}
		switch prop {
		case "border":
			w, st, c := parseBorderTriple(val)
			for _, side := range borderSideNames {
				add("border-"+side+"-width", w, prio, i)
				add("border-"+side+"-style", st, prio, i)
				add("border-"+side+"-color", c, prio, i)
			}
			add("border-image", "none", prio, i)
		case "border-top", "border-right", "border-bottom", "border-left":
			side := strings.TrimPrefix(prop, "border-")
			w, st, c := parseBorderTriple(val)
			add("border-"+side+"-width", w, prio, i)
			add("border-"+side+"-style", st, prio, i)
			add("border-"+side+"-color", c, prio, i)
		case "border-width", "border-style", "border-color":
			comp := strings.TrimPrefix(prop, "border-")
			vals := expandFourValues(val)
			if vals == nil {
				add(prop, val, prio, i)
				continue
			}
			for j, side := range borderSideNames {
				add("border-"+side+"-"+comp, vals[j], prio, i)
			}
		case "margin", "padding":
			vals := expandFourValues(val)
			if vals == nil {
				add(prop, val, prio, i)
				continue
			}
			for j, side := range borderSideNames {
				add(prop+"-"+side, vals[j], prio, i)
			}
		case "margin-inline", "margin-block", "padding-inline", "padding-block":
			parts := splitCSSSpace(val)
			if len(parts) == 0 || len(parts) > 2 {
				add(prop, val, prio, i)
				continue
			}
			axis := "inline"
			if strings.HasSuffix(prop, "block") {
				axis = "block"
			}
			base := strings.TrimSuffix(strings.TrimSuffix(prop, "-"+axis), "")
			start, end := parts[0], parts[0]
			if len(parts) == 2 {
				start, end = parts[0], parts[1]
			}
			add(base+"-"+axis+"-start", start, prio, i)
			add(base+"-"+axis+"-end", end, prio, i)
		case "outline":
			w, st, c := parseBorderTriple(val)
			add("outline-width", w, prio, i)
			add("outline-style", st, prio, i)
			add("outline-color", c, prio, i)
		default:
			add(prop, val, prio, i)
		}
	}

	type outItem struct {
		order int
		decls []cssDecl
	}
	var items []outItem
	consumed := make(map[string]bool)
	addItem := func(order int, ds []cssDecl) {
		if len(ds) > 0 {
			items = append(items, outItem{order: order, decls: ds})
		}
	}
	minOrder := func(props ...string) int {
		m := -1
		for _, p := range props {
			if r, ok := recs[p]; ok && (m < 0 || r.order < m) {
				m = r.order
			}
		}
		return m
	}

	// margin/padding, including logical axis groups
	for _, box := range []string{"margin", "padding"} {
		groups := []struct {
			name  string
			props []string
		}{
			{box, []string{box + "-top", box + "-right", box + "-bottom", box + "-left"}},
			{box + "-inline", []string{box + "-inline-start", box + "-inline-end"}},
			{box + "-block", []string{box + "-block-start", box + "-block-end"}},
		}
		hasAny := false
		for _, g := range groups {
			for _, p := range g.props {
				if _, ok := recs[p]; ok {
					hasAny = true
				}
			}
		}
		if !hasAny {
			continue
		}
		member := make(map[string]bool)
		for _, g := range groups {
			for _, p := range g.props {
				member[p] = true
			}
		}
		collapsed := make(map[string]bool)
		collapsedVal := make(map[string]string)
		collapsedPrio := make(map[string]int)
		collapsedOrder := make(map[string]int)
		for _, g := range groups {
			all, samePrio := true, true
			minOrder, maxOrder := -1, -1
			prio := -1
			vals := make([]string, 0, len(g.props))
			for _, p := range g.props {
				r, ok := recs[p]
				if !ok {
					all = false
					break
				}
				if prio < 0 {
					prio = r.prio
				} else if r.prio != prio {
					samePrio = false
				}
				if minOrder < 0 || r.order < minOrder {
					minOrder = r.order
				}
				if r.order > maxOrder {
					maxOrder = r.order
				}
				vals = append(vals, r.val)
			}
			if !all || !samePrio {
				continue
			}
			sameGroup := make(map[string]bool, len(g.props))
			for _, p := range g.props {
				sameGroup[p] = true
			}
			contiguous := true
			for p, r := range recs {
				if !sameGroup[p] && r.order > minOrder && r.order < maxOrder {
					contiguous = false
					break
				}
			}
			if !contiguous {
				continue
			}
			val := vals[0]
			if len(vals) == 4 {
				val = compressFourValues([4]string{vals[0], vals[1], vals[2], vals[3]})
			} else if len(vals) == 2 && vals[0] != vals[1] {
				val = vals[0] + " " + vals[1]
			}
			collapsed[g.name] = true
			collapsedVal[g.name] = val
			collapsedPrio[g.name] = prio
			collapsedOrder[g.name] = minOrder
			for _, p := range g.props {
				consumed[p] = true
			}
		}
		byOrder := make(map[int][]cssDecl)
		for _, g := range groups {
			if collapsed[g.name] {
				byOrder[collapsedOrder[g.name]] = append(byOrder[collapsedOrder[g.name]], cssDecl{prop: g.name, val: withPriority(collapsedVal[g.name], collapsedPrio[g.name])})
				continue
			}
			for _, p := range g.props {
				if r, ok := recs[p]; ok {
					byOrder[r.order] = append(byOrder[r.order], cssDecl{prop: p, val: withPriority(r.val, r.prio)})
				}
			}
		}
		var orders []int
		for o := range byOrder {
			orders = append(orders, o)
		}
		for i := 0; i < len(orders); i++ {
			for j := i + 1; j < len(orders); j++ {
				if orders[j] < orders[i] {
					orders[i], orders[j] = orders[j], orders[i]
				}
			}
		}
		for _, o := range orders {
			addItem(o, byOrder[o])
		}
		for _, g := range groups {
			for _, p := range g.props {
				if _, ok := recs[p]; ok {
					consumed[p] = true
				}
			}
		}
	}

	// border family
	borderProps := []string{}
	for _, side := range borderSideNames {
		for _, comp := range []string{"width", "style", "color"} {
			borderProps = append(borderProps, "border-"+side+"-"+comp)
		}
	}
	borderProps = append(borderProps, "border-image")
	if first := minOrder(borderProps...); first >= 0 {
		out, used := canonicalBorderShorthand(recs)
		addItem(first, out)
		for p := range used {
			consumed[p] = true
		}
	}

	// outline
	oprops := []string{"outline-width", "outline-style", "outline-color"}
	if first := minOrder(oprops...); first >= 0 {
		if rw, okw := recs["outline-width"]; okw {
			if rs, oks := recs["outline-style"]; oks {
				if rc, okc := recs["outline-color"]; okc && rw.prio == rs.prio && rw.prio == rc.prio {
					addItem(first, []cssDecl{{prop: "outline", val: withPriority(rc.val+" "+rs.val+" "+rw.val, rw.prio)}})
					for _, p := range oprops {
						consumed[p] = true
					}
				}
			}
		}
	}

	// list-style
	lprops := []string{"list-style-type", "list-style-position", "list-style-image"}
	if first := minOrder(lprops...); first >= 0 {
		rt, okt := recs["list-style-type"]
		rp, okp := recs["list-style-position"]
		ri, oki := recs["list-style-image"]
		if okt && okp && oki && rt.prio == rp.prio && rt.prio == ri.prio {
			var parts []string
			if rp.val != "outside" {
				parts = append(parts, rp.val)
			}
			if ri.val != "none" {
				parts = append(parts, ri.val)
			}
			parts = append(parts, rt.val)
			addItem(first, []cssDecl{{prop: "list-style", val: withPriority(strings.Join(parts, " "), rt.prio)}})
			for _, p := range lprops {
				consumed[p] = true
			}
		}
	}

	for _, prop := range recOrder {
		if consumed[prop] {
			continue
		}
		r := recs[prop]
		addItem(r.order, []cssDecl{{prop: prop, val: withPriority(r.val, r.prio)}})
	}

	// Sort by first occurrence. Insertion sort keeps equal orders stable.
	for i := 1; i < len(items); i++ {
		for j := i; j > 0 && items[j].order < items[j-1].order; j-- {
			items[j], items[j-1] = items[j-1], items[j]
		}
	}
	var out []cssDecl
	for _, it := range items {
		out = append(out, it.decls...)
	}
	return out
}

func canonicalBorderShorthand(recs map[string]canonDecl) ([]cssDecl, map[string]bool) {
	used := make(map[string]bool)
	var out []cssDecl
	marker, hasMarker := recs["border-image"]
	var w, st, c [4]string
	tripleComplete := true
	allPrioSame := true
	prio := -1
	for i, side := range borderSideNames {
		rw, okw := recs["border-"+side+"-width"]
		rs, oks := recs["border-"+side+"-style"]
		rc, okc := recs["border-"+side+"-color"]
		if !okw || !oks || !okc {
			tripleComplete = false
			continue
		}
		w[i], st[i], c[i] = rw.val, rs.val, rc.val
		if prio < 0 {
			prio = rw.prio
		}
		if rw.prio != prio || rs.prio != prio || rc.prio != prio {
			allPrioSame = false
		}
	}
	if tripleComplete && allPrioSame {
		equal := true
		for i := 1; i < 4; i++ {
			if w[i] != w[0] || st[i] != st[0] || c[i] != c[0] {
				equal = false
				break
			}
		}
		if equal && hasMarker {
			out = append(out, cssDecl{prop: "border", val: withPriority(borderShorthandValue(w[0], st[0], c[0]), prio)})
			for _, side := range borderSideNames {
				used["border-"+side+"-width"] = true
				used["border-"+side+"-style"] = true
				used["border-"+side+"-color"] = true
			}
			used["border-image"] = true
			return out, used
		}
		for _, comp := range []struct {
			name string
			vals [4]string
		}{
			{"width", w}, {"style", st}, {"color", c},
		} {
			out = append(out, cssDecl{prop: "border-" + comp.name, val: withPriority(compressFourValues(comp.vals), prio)})
			for _, side := range borderSideNames {
				used["border-"+side+"-"+comp.name] = true
			}
		}
		if hasMarker {
			out = append(out, cssDecl{prop: "border-image", val: withPriority(marker.val, marker.prio)})
			used["border-image"] = true
		}
		return out, used
	}

	// If side priorities differ, prefer individual side shorthands.
	if tripleComplete && !allPrioSame {
		sidePrio := func(side string) int {
			return recs["border-"+side+"-width"].prio
		}
		outlier := ""
		counts := make(map[int]int)
		for _, side := range borderSideNames {
			counts[sidePrio(side)]++
		}
		modePrio, modeCount := 0, -1
		for p, n := range counts {
			if n > modeCount {
				modePrio, modeCount = p, n
			}
		}
		for _, side := range borderSideNames {
			if sidePrio(side) != modePrio {
				outlier = side
				break
			}
		}
		if outlier != "" {
			otherPrio := -1
			othersEqual := true
			var ow, os, oc string
			for _, side := range borderSideNames {
				if side == outlier {
					continue
				}
				p := sidePrio(side)
				if otherPrio < 0 {
					otherPrio = p
					ow = recs["border-"+side+"-width"].val
					os = recs["border-"+side+"-style"].val
					oc = recs["border-"+side+"-color"].val
				} else if p != otherPrio || recs["border-"+side+"-width"].val != ow || recs["border-"+side+"-style"].val != os || recs["border-"+side+"-color"].val != oc {
					othersEqual = false
					break
				}
			}
			start := 0
			for i, side := range borderSideNames {
				if side == outlier {
					start = i
					break
				}
			}
			if othersEqual {
				for k := 1; k < 4; k++ {
					side := borderSideNames[(start+k)%4]
					if side == outlier {
						continue
					}
					rw := recs["border-"+side+"-width"]
					rs := recs["border-"+side+"-style"]
					rc := recs["border-"+side+"-color"]
					out = append(out, cssDecl{prop: "border-" + side, val: withPriority(borderShorthandValue(rw.val, rs.val, rc.val), rw.prio)})
					used["border-"+side+"-width"] = true
					used["border-"+side+"-style"] = true
					used["border-"+side+"-color"] = true
				}
				if hasMarker {
					out = append(out, cssDecl{prop: "border-image", val: withPriority(marker.val, marker.prio)})
					used["border-image"] = true
				}
				rw := recs["border-"+outlier+"-width"]
				rs := recs["border-"+outlier+"-style"]
				rc := recs["border-"+outlier+"-color"]
				out = append(out, cssDecl{prop: "border-" + outlier, val: withPriority(borderShorthandValue(rw.val, rs.val, rc.val), rw.prio)})
				used["border-"+outlier+"-width"] = true
				used["border-"+outlier+"-style"] = true
				used["border-"+outlier+"-color"] = true
				return out, used
			}
		}
	}

	// Component-level grouping when all four sides of a component exist.
	for _, comp := range []string{"width", "style", "color"} {
		var vals [4]string
		ok := true
		p := -1
		for i, side := range borderSideNames {
			r, found := recs["border-"+side+"-"+comp]
			if !found || (p >= 0 && r.prio != p) {
				ok = false
				break
			}
			p = r.prio
			vals[i] = r.val
		}
		if ok {
			out = append(out, cssDecl{prop: "border-" + comp, val: withPriority(compressFourValues(vals), p)})
			for _, side := range borderSideNames {
				used["border-"+side+"-"+comp] = true
			}
		}
	}

	// Side shorthands for complete triples.
	for _, side := range borderSideNames {
		rw, okw := recs["border-"+side+"-width"]
		rs, oks := recs["border-"+side+"-style"]
		rc, okc := recs["border-"+side+"-color"]
		if okw && oks && okc && rw.prio == rs.prio && rw.prio == rc.prio {
			out = append(out, cssDecl{prop: "border-" + side, val: withPriority(borderShorthandValue(rw.val, rs.val, rc.val), rw.prio)})
			used["border-"+side+"-width"] = true
			used["border-"+side+"-style"] = true
			used["border-"+side+"-color"] = true
		}
	}

	// Remaining individual border longhands.
	for _, side := range borderSideNames {
		for _, comp := range []string{"width", "style", "color"} {
			prop := "border-" + side + "-" + comp
			if r, ok := recs[prop]; ok && !used[prop] {
				out = append(out, cssDecl{prop: prop, val: withPriority(r.val, r.prio)})
				used[prop] = true
			}
		}
	}
	if hasMarker {
		out = append(out, cssDecl{prop: "border-image", val: withPriority(marker.val, marker.prio)})
		used["border-image"] = true
	}
	return out, used
}

func isCSSWideKeywordValue(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "initial", "inherit", "unset", "revert", "revert-layer":
		return true
	}
	return false
}

func isAllAffectedProperty(prop string) bool {
	prop = strings.ToLower(strings.TrimSpace(prop))
	if strings.HasPrefix(prop, "--") {
		return false
	}
	return prop != "direction" && prop != "unicode-bidi" && prop != "all"
}

func inlineSpecifiedValue(decls []cssDecl, prop string) (string, bool) {
	v, ok := inlineSpecifiedValueRaw(decls, prop)
	if !ok {
		return v, ok
	}
	return canonicalizeInlineSerializedValue(prop, v), true
}

func inlineSpecifiedValueRaw(decls []cssDecl, prop string) (string, bool) {
	prop = strings.ToLower(strings.TrimSpace(prop))
	if strings.HasPrefix(prop, "margin") || strings.HasPrefix(prop, "padding") {
		hasShorthand := false
		for _, d := range decls {
			if d.prop == "margin" || d.prop == "padding" {
				hasShorthand = true
				break
			}
		}
		if hasShorthand {
			expanded := expandBoxShorthandDecls(decls)
			if len(expanded) != len(decls) {
				return inlineSpecifiedValue(expanded, prop)
			}
		}
	}
	allIdx, allVal := -1, ""
	explicitIdx, explicitVal := -1, ""
	explicitPrio := ""
	for i, d := range decls {
		if d.prop == "all" {
			allIdx, allVal = i, d.val
		}
		if d.prop == prop || style.UnescapeCSSIdentifier(d.prop) == prop {
			_, prio := splitPrioritySuffix(d.val)
			if explicitIdx < 0 || priorityRank(prio) >= priorityRank(explicitPrio) {
				explicitIdx, explicitVal, explicitPrio = i, d.val, prio
			}
		}
	}
	if prop == "all" {
		if allIdx < 0 {
			return "", false
		}
		for i := allIdx + 1; i < len(decls); i++ {
			if isAllAffectedProperty(decls[i].prop) && decls[i].prop != "all" {
				return "", true
			}
		}
		val, _ := splitPrioritySuffix(allVal)
		return val, true
	}
	if allIdx >= 0 && isAllAffectedProperty(prop) {
		if explicitIdx > allIdx {
			val, _ := splitPrioritySuffix(explicitVal)
			return val, true
		}
		val, _ := splitPrioritySuffix(allVal)
		return val, true
	}
	if explicitIdx >= 0 {
		val, _ := splitPrioritySuffix(explicitVal)
		return val, true
	}
	if allIdx < 0 && prop == "contain-intrinsic-size" {
		w, _, okW := cascadedDeclValue(decls, "contain-intrinsic-width")
		h, _, okH := cascadedDeclValue(decls, "contain-intrinsic-height")
		if okW || okH {
			if !okW {
				w = "none"
			}
			if !okH {
				h = "none"
			}
			if w == h {
				return w, true
			}
			return w + " " + h, true
		}
	}
	if allIdx < 0 && (prop == "margin" || prop == "padding") {
		var vals [4]string
		prio := ""
		havePrio := false
		all, samePrio := true, true
		for i, side := range []string{"top", "right", "bottom", "left"} {
			v, p, ok := cascadedDeclValue(decls, prop+"-"+side)
			if !ok {
				all = false
				break
			}
			if !havePrio {
				prio, havePrio = p, true
			} else if p != prio {
				samePrio = false
			}
			vals[i] = v
		}
		if all {
			if samePrio {
				return compressFourValues(vals), true
			}
			return "", true
		}
	}
	return "", false
}

func cascadedDeclValue(decls []cssDecl, prop string) (string, string, bool) {
	prop = strings.ToLower(strings.TrimSpace(prop))
	val := ""
	prio := ""
	found := false
	for _, d := range decls {
		if d.prop != prop && style.UnescapeCSSIdentifier(d.prop) != prop {
			continue
		}
		v, p := splitPrioritySuffix(d.val)
		if !found || priorityRank(p) >= priorityRank(prio) {
			val, prio, found = v, p, true
		}
	}
	return val, prio, found
}

func computedStylePropertyNames(n *nodes.Node) []string {
	if n == nil {
		return nil
	}
	seen := make(map[string]bool)
	noncustom := make([]string, 0, len(n.Map.Declarations)+2)
	custom := make([]string, 0, 8)
	add := func(k string) {
		if k == "" || seen[k] {
			return
		}
		seen[k] = true
		if strings.HasPrefix(k, "--") {
			custom = append(custom, k)
		} else {
			noncustom = append(noncustom, k)
		}
	}
	for k := range n.Map.Declarations {
		add(k)
	}
	for _, k := range computedStyleLonghandNames {
		add(k)
	}
	// Custom properties inherit by default; include ancestors' declarations.
	for cur := n; cur != nil; cur = cur.ParentNode() {
		for k := range cur.Map.Declarations {
			if strings.HasPrefix(k, "--") {
				add(k)
			}
		}
		for name, reg := range cur.Map.Registered {
			if strings.TrimSpace(reg.Initial) != "" {
				add(name)
			}
		}
	}
	for i := 0; i < len(noncustom); i++ {
		for j := i + 1; j < len(noncustom); j++ {
			if noncustom[j] < noncustom[i] {
				noncustom[i], noncustom[j] = noncustom[j], noncustom[i]
			}
		}
	}
	for i := 0; i < len(custom); i++ {
		for j := i + 1; j < len(custom); j++ {
			if custom[j] < custom[i] {
				custom[i], custom[j] = custom[j], custom[i]
			}
		}
	}
	return append(noncustom, custom...)
}

func isKnownInlinePropertyName(prop string) bool {
	if strings.HasPrefix(prop, "--") {
		return true
	}
	if strings.Contains(prop, "-") {
		return true
	}
	switch prop {
	case "all", "color", "width", "height", "position", "top", "right", "bottom", "left",
		"opacity", "display", "float", "clear", "content", "visibility", "overflow",
		"transform", "transition", "animation", "background", "border", "margin", "padding",
		"font", "direction", "order", "gap", "inset", "flex", "grid", "resize", "cursor",
		"filter", "clip", "mask", "isolation", "zoom", "appearance", "outline", "quotes",
		"offset", "perspective", "rotate", "scale", "translate", "writing-mode",
		"widows", "orphans", "contain", "content-visibility", "overlay":
		return true
	}
	return false
}

func splitPrioritySuffix(v string) (string, string) {
	v = strings.TrimSpace(v)
	low := strings.ToLower(v)
	if strings.HasSuffix(low, "!important") {
		return strings.TrimSpace(v[:len(v)-len("!important")]), "important"
	}
	return v, ""
}

func (js *JS) applyInlineStylePriority(n *nodes.Node, prop, priority string) {
	if n == nil || !strings.EqualFold(strings.TrimSpace(priority), "important") {
		return
	}
	props := map[string]bool{prop: true}
	switch prop {
	case "margin", "padding":
		for _, side := range []string{"top", "right", "bottom", "left"} {
			props[prop+"-"+side] = true
		}
		delete(props, prop)
	}
	decls := parseInlineStyle(n.Attr("style"))
	changed := false
	for i := range decls {
		if props[decls[i].prop] {
			v, _ := splitPrioritySuffix(decls[i].val)
			decls[i].val = v + " !important"
			changed = true
		}
	}
	if changed {
		n.SetAttr("style", serializeInlineStyleRaw(decls))
		js.refreshDocumentStyles()
	}
}

var computedStyleLonghandNames = []string{
	"direction", "unicode-bidi", "margin-top", "margin-right", "margin-bottom", "margin-left",
	"padding-top", "padding-right", "padding-bottom", "padding-left", "width", "height",
	"min-width", "min-height", "max-width", "max-height", "font-size", "font-family",
	"font-weight", "font-style", "line-height", "color", "background-color", "display",
	"position", "top", "right", "bottom", "left", "opacity", "z-index", "text-align",
	"visibility", "overflow-x", "overflow-y", "border-top-width", "border-right-width",
	"border-bottom-width", "border-left-width", "border-top-style", "border-right-style",
	"border-bottom-style", "border-left-style", "border-top-color", "border-right-color",
	"border-bottom-color", "border-left-color", "block-size", "inline-size",
	"min-block-size", "min-inline-size", "max-block-size", "max-inline-size",
	"padding-block-start", "padding-block-end", "padding-inline-start", "padding-inline-end",
}

func resolvedAutoMargin(n *nodes.Node) string {
	if n == nil {
		return ""
	}
	parsePx := func(v string) (float64, bool) {
		v = strings.TrimSpace(strings.ToLower(v))
		if !strings.HasSuffix(v, "px") {
			return 0, false
		}
		f, err := strconv.ParseFloat(strings.TrimSpace(v[:len(v)-2]), 64)
		return f, err == nil
	}
	own, ok := parsePx(n.Css("width"))
	if !ok {
		return ""
	}
	p := n.ParentNode()
	if p == nil {
		return ""
	}
	parent, ok := parsePx(p.Css("width"))
	if !ok || parent < own {
		return ""
	}
	return strconv.FormatFloat((parent-own)/2, 'g', -1, 64) + "px"
}

func expandBoxShorthandDecls(decls []cssDecl) []cssDecl {
	out := make([]cssDecl, 0, len(decls))
	for _, d := range decls {
		if d.prop == "margin" || d.prop == "padding" {
			base, prio := splitPrioritySuffix(d.val)
			expanded := style.ExpandShorthand(style.Declaration{Prop: d.prop, Val: base})
			if len(expanded) > 1 {
				for _, x := range expanded {
					out = append(out, cssDecl{prop: x.Prop, val: withPriority(x.Val, priorityRank(prio))})
				}
				continue
			}
		}
		out = append(out, d)
	}
	return out
}

var reImportantWhitespace = regexp.MustCompile(`(?i)!\s*important`)

func normalizeImportantWhitespace(v string) string {
	return reImportantWhitespace.ReplaceAllString(v, "!important")
}

func priorityRank(p string) int {
	if strings.EqualFold(strings.TrimSpace(p), "important") {
		return 1
	}
	return 0
}

func inlineHasDeclaration(decls []cssDecl, prop string) bool {
	prop = strings.ToLower(strings.TrimSpace(prop))
	for _, d := range decls {
		if d.prop == prop {
			return true
		}
	}
	if prop == "margin" || prop == "padding" {
		for _, side := range []string{"top", "right", "bottom", "left"} {
			for _, d := range decls {
				if d.prop == prop+"-"+side {
					return true
				}
			}
		}
	}
	return false
}

func inlineContainsProperty(decls []cssDecl, prop string) bool {
	for _, d := range decls {
		if d.prop == prop {
			return true
		}
	}
	return false
}

var (
	reLeadingDecimal = regexp.MustCompile(`(^|[^\w.])(-?)\.(\d+)`)
	reNegZeroUnit    = regexp.MustCompile(`(^|[^\w.])-0(px|em|rem|ex|ch|vw|vh|vmin|vmax|cm|mm|in|pt|pc|q|%)(\b|$)`)
	reUnquotedURL    = regexp.MustCompile(`(?i)url\(\s*([^"')][^)]*?)\s*\)`)
	reSingleQuoted   = regexp.MustCompile(`'([^']*)'`)
	reCounterDecimal = regexp.MustCompile(`(?i)(counter\([^,]+),\s*decimal\s*\)`)
	reAttrFunction   = regexp.MustCompile(`(?i)attr\(([^)]*)\)`)
)

func canonicalizeInlineSerializedValue(prop, val string) string {
	v := strings.TrimSpace(val)
	if v == "" {
		return v
	}
	v = reLeadingDecimal.ReplaceAllString(v, "${1}${2}0.${3}")
	v = reNegZeroUnit.ReplaceAllString(v, "$1 0$2$3")
	v = strings.TrimSpace(strings.ReplaceAll(v, "  ", " "))
	if v == "-0" {
		v = "0"
	}
	v = reUnquotedURL.ReplaceAllString(v, `url("$1")`)
	if strings.HasPrefix(v, "'") && strings.HasSuffix(v, "'") && len(v) >= 2 {
		v = `"` + v[1:len(v)-1] + `"`
	} else {
		v = reSingleQuoted.ReplaceAllString(v, `"$1"`)
	}
	v = reCounterDecimal.ReplaceAllString(v, "$1)")
	if style.ContainsMathFunction(v) {
		origCalc := strings.HasPrefix(strings.ToLower(strings.TrimSpace(v)), "calc(")
		v = style.NormalizeMathSerialization(v)
		if origCalc && !strings.HasPrefix(strings.ToLower(strings.TrimSpace(v)), "calc(") && style.ContainsMathFunction(v) {
			v = "calc(" + v + ")"
		}
	}
	v = reAttrFunction.ReplaceAllStringFunc(v, func(m string) string {
		sub := reAttrFunction.FindStringSubmatch(m)
		if len(sub) < 2 {
			return m
		}
		inner := strings.TrimSpace(sub[1])
		hadBar := strings.HasPrefix(inner, "|")
		if hadBar {
			inner = strings.TrimSpace(strings.TrimPrefix(inner, "|"))
		}
		inner = strings.Join(strings.Fields(inner), " ")
		inner = strings.ReplaceAll(inner, " ,", ",")
		inner = strings.ReplaceAll(inner, ",", ", ")
		inner = strings.Join(strings.Fields(inner), " ")
		if hadBar && strings.HasSuffix(inner, `, ""`) {
			inner = strings.TrimSuffix(inner, `, ""`)
		}
		return "attr(" + inner + ")"
	})
	return v
}

func (js *JS) loadedStyleLink(n *nodes.Node) bool {
	js.mu.Lock()
	defer js.mu.Unlock()
	return js.loadedStyleLinks[n]
}

// rewriteCSSURLsAgainst resolves relative url() references against base.
func rewriteCSSURLsAgainst(base *url.URL, cssText string) string {
	if base == nil || !strings.Contains(strings.ToLower(cssText), "url(") {
		return cssText
	}
	return reCSSURLValue.ReplaceAllStringFunc(cssText, func(m string) string {
		sub := reCSSURLValue.FindStringSubmatch(m)
		ref := ""
		for i := 1; i < len(sub); i++ {
			if sub[i] != "" {
				ref = sub[i]
				break
			}
		}
		ref = strings.TrimSpace(ref)
		if ref == "" || strings.HasPrefix(ref, "#") || strings.HasPrefix(strings.ToLower(ref), "data:") {
			return m
		}
		u, err := url.Parse(ref)
		if err != nil || u.IsAbs() {
			return m
		}
		return `url("` + base.ResolveReference(u).String() + `")`
	})
}
