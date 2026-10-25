package js

import (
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

func (js *JS) handleElementAttributeMutation(n *nodes.Node, attr string) {
	if n == nil || n.Type() != html.ElementNode {
		return
	}
	tag := strings.ToLower(n.Data())
	attr = strings.ToLower(attr)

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

	js.mu.Lock()
	observers := make([]*goja.Object, len(js.activeObservers))
	copy(observers, js.activeObservers)
	js.mu.Unlock()

	if !js.isMutationObserversSuppressed() {
		for _, obs := range observers {
			if js.isObserving(obs, n, "attributes") {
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
	js.TriggerEvent(target.ToObject(js.Runtime), eventType)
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
			val := strings.TrimSpace(part[colon+1:])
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

func (js *JS) setInlineStyleProperty(n *nodes.Node, prop, val string) {
	if n == nil {
		return
	}
	prop = strings.ToLower(strings.TrimSpace(prop))
	val = strings.TrimSpace(val)
	val = style.StripCSSComments(val)
	if val == "" {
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
	if prop == "background-image" && (strings.HasPrefix(strings.ToLower(val), "url(") || style.ContainsURLRequestModifier(val)) {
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
			} else if strings.Contains(strings.ToLower(resolved), "attr(") || strings.Contains(strings.ToLower(resolved), "var(") {
				// An unresolved substitution is a cycle; setting the property
				// has no effect.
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
	if resolved, ok := js.resolveAttrFunction(n, prop, val); ok {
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
	if val != "" && !skipMath && !style.ValidMathSyntax(val) {
		return
	}
	if val != "" && !skipMath && style.TypedArithmeticDimensionInvalid(&n.Map, prop, val) {
		return
	}
	if val != "" && !skipMath {
		if typ := style.MathValueType(val); typ != "" && !style.MathTypeAllowedForProperty(prop, val, typ) {
			return
		}
		val = style.SimplifyTypedArithmetic(&n.Map, prop, val)
		val = style.SimplifyPercentMath(&n.Map, prop, val)
		if typ := style.MathValueType(val); typ != "" && !style.MathTypeAllowedForProperty(prop, val, typ) {
			return
		}
		val = style.NormalizeMathSerialization(val)
		if typ := style.MathValueType(val); typ != "" && !style.MathTypeAllowedForProperty(prop, val, typ) {
			return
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
	if prop == "display" && val != "" {
		canon, ok := style.CanonicalDisplay(val)
		if !ok {
			return
		}
		val = canon
	}
	if val != "" && style.IsColorProperty(prop) && !style.ValidColor(val) && !relativeColor && !randomValue {
		return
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
				decls[i].val = v
				return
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
		found := false
		for i, d := range decls {
			if d.prop == prop {
				decls[i].val = val
				found = true
				break
			}
		}
		if !found {
			decls = append(decls, cssDecl{prop: prop, val: val})
		}
	}
	if prop == "contain-intrinsic-size" {
		if val == "" {
			removeDecl("contain-intrinsic-width")
			removeDecl("contain-intrinsic-height")
		} else if w, h, ok := style.ExpandContainIntrinsicSize(val); ok {
			setDecl("contain-intrinsic-width", w)
			setDecl("contain-intrinsic-height", h)
		}
	}
	if prop == "flex" && val != "" {
		for _, d := range style.ExpandShorthand(style.Declaration{Prop: "flex", Val: val}) {
			setDecl(d.Prop, d.Val)
		}
	}

	s := serializeInlineStyle(decls)
	if s == "" {
		if n.Attr("style") == "" {
			n.RemoveAttribute("style")
		}
	} else {
		n.SetAttr("style", s)
	}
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
	for _, d := range decls {
		if d.prop == prop {
			old = d.val
		} else {
			nextDecls = append(nextDecls, d)
		}
	}
	s := serializeInlineStyle(nextDecls)
	if s == "" {
		if n.Attr("style") == "" {
			n.RemoveAttribute("style")
		}
	} else {
		n.SetAttr("style", s)
	}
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
