package nodes

// Rendered-text (innerText / outerText) support.
//
// This is a deliberately small implementation of the CSS-aware parts of the
// HTML standard's innerText algorithm: whitespace processing, block and line
// breaks, display:none, visibility and text-transform. It uses the computed
// style map when available and falls back to the element's inline style and
// the HTML user-agent defaults for detached or freshly-parsed nodes.

import (
	"strings"

	"github.com/psilva261/mycel/style"
	"golang.org/x/net/html"
)

const innerTextObjectMarker = "\x00"

type innerTextContext struct {
	whiteSpace string
	transform  string
	visibility string
	lang       string
	blockify   bool
}

func cssOrInline(n *Node, prop string) string {
	if n == nil || n.DomSubtree == nil {
		return ""
	}
	// Inline style declarations win over a possibly inherited computed value.
	if m := style.NewMap(n.DomSubtree); m.Declarations != nil {
		if d, ok := m.Declarations[prop]; ok {
			return strings.ToLower(strings.TrimSpace(d.Val))
		}
	}
	if d, ok := n.Map.Declarations[prop]; ok {
		return strings.ToLower(strings.TrimSpace(d.Val))
	}
	if v := strings.TrimSpace(n.Css(prop)); v != "" {
		return strings.ToLower(v)
	}
	return classCss(n, prop)
}

// classCss is a small fallback for freshly inserted nodes whose computed style
// map has not been refreshed yet. It resolves simple class rules from <style>
// elements in the same document.
func classCss(n *Node, prop string) string {
	var classes []string
	for _, c := range strings.Fields(n.Attr("class")) {
		if c != "" {
			classes = append(classes, c)
		}
	}
	if len(classes) == 0 {
		return ""
	}
	root := n
	for root.ParentNode() != nil {
		root = root.ParentNode()
	}
	var css string
	var walk func(*Node)
	walk = func(cur *Node) {
		if cur.Type() == html.ElementNode && strings.EqualFold(cur.Data(), "style") {
			css += "\n" + cur.ContentString(true)
		}
		for _, c := range cur.Children {
			walk(c)
		}
	}
	walk(root)
	if strings.TrimSpace(css) == "" {
		return ""
	}
	wantPseudo := ""
	if prop == "_first_line_transform" {
		wantPseudo = "::first-line"
	} else if prop == "_first_letter_transform" {
		wantPseudo = "::first-letter"
	}
	for _, rule := range strings.Split(css, "}") {
		i := strings.Index(rule, "{")
		if i < 0 {
			continue
		}
		prelude, body := rule[:i], rule[i+1:]
		matched := false
		for _, sel := range strings.Split(prelude, ",") {
			sel = strings.TrimSpace(sel)
			if wantPseudo != "" {
				if !strings.Contains(sel, wantPseudo) {
					continue
				}
			} else if strings.Contains(sel, "::") {
				continue
			}
			for _, cls := range classes {
				if strings.Contains(sel, "."+cls) {
					matched = true
					break
				}
			}
			if matched {
				break
			}
		}
		if !matched {
			continue
		}
		for _, decl := range strings.Split(body, ";") {
			j := strings.Index(decl, ":")
			if j < 0 {
				continue
			}
			name := strings.TrimSpace(decl[:j])
			val := strings.TrimSpace(decl[j+1:])
			if wantPseudo != "" {
				if name == "text-transform" {
					return strings.ToLower(val)
				}
			} else if name == prop {
				return strings.ToLower(val)
			}
		}
	}
	return ""
}

func defaultDisplay(tag string) string {
	switch tag {
	case "script", "style", "template", "noscript", "title", "head":
		return "none"
	case "button", "textarea", "input", "select":
		return "inline-block"
	case "td", "th":
		return "table-cell"
	case "tr":
		return "table-row"
	case "thead", "tbody", "tfoot":
		return "table-row-group"
	case "col", "colgroup":
		return "table-column"
	case "caption":
		return "table-caption"
	case "table":
		return "table"
	case "address", "article", "aside", "blockquote", "body", "center", "dd",
		"details", "dialog", "dir", "div", "dl", "dt", "fieldset", "figcaption",
		"figure", "footer", "form", "h1", "h2", "h3", "h4", "h5", "h6",
		"header", "hgroup", "hr", "html", "legend", "li", "listing", "main",
		"menu", "nav", "ol", "p", "plaintext", "pre", "section", "summary",
		"ul", "xmp", "frameset", "frame", "marquee":
		return "block"
	}
	return "inline"
}

func defaultWhiteSpace(tag string) string {
	switch tag {
	case "pre", "textarea", "listing", "xmp", "plaintext":
		return "pre"
	}
	return "normal"
}

func isPreWhiteSpace(v string) bool {
	switch v {
	case "pre", "pre-wrap", "break-spaces":
		return true
	}
	return false
}

func isBlockDisplay(v string) bool {
	switch v {
	case "block", "list-item", "table", "table-row", "table-cell",
		"table-row-group", "table-header-group", "table-footer-group",
		"table-caption", "table-column", "table-column-group",
		"flex", "grid", "flow-root":
		return true
	}
	return false
}

func isAtomicInlineDisplay(v string) bool {
	switch v {
	case "inline-block", "inline-flex", "inline-grid", "inline-table":
		return true
	}
	return false
}

func isReplacedTag(tag string) bool {
	switch tag {
	case "img", "input", "canvas", "video", "audio", "iframe", "embed",
		"object", "meter", "progress":
		return true
	}
	return false
}

type innerTextBuilder struct {
	sb strings.Builder
}

func (b *innerTextBuilder) last() byte {
	s := b.sb.String()
	if s == "" {
		return 0
	}
	return s[len(s)-1]
}

func (b *innerTextBuilder) trimTrailingSpaces() {
	s := b.sb.String()
	for len(s) > 0 && s[len(s)-1] == ' ' {
		s = s[:len(s)-1]
	}
	b.sb.Reset()
	b.sb.WriteString(s)
}

func (b *innerTextBuilder) appendText(s string, pre bool) {
	if s == "" {
		return
	}
	if !pre {
		// Leading spaces disappear at the start of the output and after a
		// hard/soft line break.
		if s[0] == ' ' && (b.sb.Len() == 0 || b.last() == '\n' || b.last() == 0x01) {
			s = s[1:]
		}
		if s == "" {
			return
		}
		if s[0] == ' ' && b.last() == ' ' {
			s = s[1:]
		}
	}
	b.sb.WriteString(s)
}

func (b *innerTextBuilder) softNewline() {
	b.trimTrailingSpaces()
	if b.sb.Len() == 0 || b.last() == '\n' || b.last() == 0x01 {
		return
	}
	b.sb.WriteByte('\n')
}

const innerTextHardBreak = "\x01"

func (b *innerTextBuilder) hardNewline() {
	b.trimTrailingSpaces()
	b.sb.WriteString(innerTextHardBreak)
}

func (b *innerTextBuilder) ensureBlankLine() {
	b.softNewline()
	if b.sb.Len() == 0 {
		return
	}
	s := b.sb.String()
	n := 0
	for i := len(s) - 1; i >= 0 && (s[i] == '\n' || s[i] == 0x01); i-- {
		n++
	}
	if n < 2 {
		b.sb.WriteByte('\n')
	}
}

func (b *innerTextBuilder) marker() {
	b.sb.WriteString(innerTextObjectMarker)
}

func collapseWhitespace(s string, preserveNewlines bool) string {
	var sb strings.Builder
	space := false
	for _, r := range s {
		switch r {
		case '\r':
			if preserveNewlines {
				if space {
					sb.WriteByte(' ')
					space = false
				}
				sb.WriteByte('\n')
			} else {
				space = true
			}
		case '\n':
			if preserveNewlines {
				if space {
					sb.WriteByte(' ')
					space = false
				}
				sb.WriteByte('\n')
			} else {
				space = true
			}
		case ' ', '\t', '\f':
			space = true
		default:
			if space {
				sb.WriteByte(' ')
				space = false
			}
			sb.WriteRune(r)
		}
	}
	if space {
		sb.WriteByte(' ')
	}
	return sb.String()
}

func applyTransform(s, transform, lang string) string {
	turkish := strings.HasPrefix(lang, "tr") || strings.HasPrefix(lang, "az")
	switch transform {
	case "uppercase":
		if turkish {
			s = strings.ReplaceAll(s, "i", "İ")
			s = strings.ReplaceAll(s, "ı", "I")
		}
		s = strings.ToUpper(s)
		s = strings.ReplaceAll(s, "ß", "SS")
		return s
	case "lowercase":
		s = strings.ToLower(s)
		if turkish {
			s = strings.ReplaceAll(s, "I", "ı")
			s = strings.ReplaceAll(s, "İ", "i")
		}
		return s
	case "capitalize":
		var sb strings.Builder
		newWord := true
		for _, r := range s {
			if r == ' ' || r == '\n' || r == '\t' {
				newWord = true
				sb.WriteRune(r)
				continue
			}
			if newWord {
				sb.WriteString(strings.ToUpper(string(r)))
				newWord = false
			} else {
				sb.WriteRune(r)
			}
		}
		return sb.String()
	}
	return s
}

func (n *Node) innerTextWalk(b *innerTextBuilder, ctx innerTextContext, root bool) {
	if n == nil {
		return
	}
	switch n.Type() {
	case html.TextNode:
		if ctx.visibility == "hidden" || ctx.visibility == "collapse" {
			return
		}
		s := n.Data()
		pre := isPreWhiteSpace(ctx.whiteSpace)
		if !pre {
			s = collapseWhitespace(s, ctx.whiteSpace == "pre-line")
		} else {
			s = strings.ReplaceAll(s, "\r\n", "\n")
			s = strings.ReplaceAll(s, "\r", "\n")
		}
		s = applyTransform(s, ctx.transform, ctx.lang)
		b.appendText(s, pre)
		return
	case html.ElementNode:
	default:
		return
	}

	tag := strings.ToLower(n.Data())
	namespace := n.DomSubtree.Namespace
	if namespace != "" && namespace != "http://www.w3.org/1999/xhtml" {
		// Foreign content: rendered SVG text is included, but non-rendered
		// containers (defs, stop, script, style, title) are not.
		if !root && cssOrInline(n, "display") == "none" {
			return
		}
		switch tag {
		case "defs", "stop", "script", "style", "title", "desc", "metadata":
			return
		}
		for _, c := range n.Children {
			c.innerTextWalk(b, ctx, false)
		}
		return
	}

	display := cssOrInline(n, "display")
	if display == "" {
		display = defaultDisplay(tag)
	}
	if !root && display == "none" {
		return
	}
	if ctx.blockify {
		switch display {
		case "inline", "inline-block", "inline-flex", "inline-grid", "inline-table":
			display = "block"
			if tag == "table" {
				display = "table"
			}
		}
	}

	childCtx := ctx
	if v := cssOrInline(n, "white-space"); v != "" {
		childCtx.whiteSpace = v
	} else if root {
		childCtx.whiteSpace = defaultWhiteSpace(tag)
	}
	if v := cssOrInline(n, "text-transform"); v != "" {
		childCtx.transform = v
	}
	if v := cssOrInline(n, "visibility"); v != "" {
		childCtx.visibility = v
	}
	if v := strings.ToLower(n.Attr("lang")); v != "" {
		childCtx.lang = v
	}
	if display == "flex" || display == "grid" {
		childCtx.blockify = true
	} else {
		childCtx.blockify = false
	}

	if tag == "br" {
		if root {
			return
		}
		if childCtx.visibility != "hidden" && childCtx.visibility != "collapse" {
			b.hardNewline()
		}
		return
	}
	if tag == "template" || tag == "noscript" {
		return
	}
	if tag == "textarea" {
		b.marker()
		return
	}
	if tag == "rp" {
		if display != "block" {
			return
		}
	}
	if tag == "details" && !n.HasAttr("open") {
		// Closed details shows only its summary.
		for _, c := range n.Children {
			if c.Type() == html.ElementNode && strings.EqualFold(c.Data(), "summary") {
				c.innerTextWalk(b, childCtx, false)
			}
		}
		return
	}
	fl := cssOrInline(n, "float")
	if pos := cssOrInline(n, "position"); pos == "absolute" || pos == "fixed" || fl == "left" || fl == "right" {
		blockBoundary := !root
		if blockBoundary {
			b.softNewline()
		}
		for _, c := range n.Children {
			c.innerTextWalk(b, childCtx, false)
		}
		if blockBoundary {
			b.softNewline()
		}
		return
	}
	if tag == "select" || tag == "optgroup" {
		// Direct text children of select/optgroup are ignored; options are
		// rendered one per line.
		if tag == "optgroup" && !root {
			b.softNewline()
		}
		n.selectInnerTextWalk(b, childCtx)
		if tag == "optgroup" && !root {
			b.softNewline()
		}
		return
	}

	if tag == "p" {
		var sub innerTextBuilder
		for _, c := range n.Children {
			c.innerTextWalk(&sub, childCtx, false)
		}
		content := strings.Trim(sub.sb.String(), " \n")
		if content != "" {
			visible := childCtx.visibility != "hidden" && childCtx.visibility != "collapse"
			if !root && visible {
				b.ensureBlankLine()
			}
			b.sb.WriteString(content)
			if !root && visible {
				b.ensureBlankLine()
			}
		}
		return
	}
	if display == "table" || display == "inline-table" || tag == "table" {
		content := n.tableInnerText(childCtx)
		if display == "inline-table" {
			b.marker()
			b.sb.WriteString(content)
			b.marker()
		} else {
			if !root {
				b.softNewline()
			}
			b.sb.WriteString(content)
			if !root {
				b.softNewline()
			}
		}
		return
	}
	if display == "table-row" || tag == "tr" {
		b.sb.WriteString(n.rowInnerText(childCtx))
		return
	}
	if display == "table-cell" || tag == "td" || tag == "th" {
		var sub innerTextBuilder
		for _, c := range n.Children {
			c.innerTextWalk(&sub, childCtx, false)
		}
		b.sb.WriteString(strings.Trim(sub.sb.String(), " \n"))
		return
	}
	if display == "table-caption" || tag == "caption" {
		var sub innerTextBuilder
		for _, c := range n.Children {
			c.innerTextWalk(&sub, childCtx, false)
		}
		b.sb.WriteString(strings.Trim(sub.sb.String(), " \n"))
		return
	}

	block := isBlockDisplay(display) && !root
	if tag == "option" {
		block = true
	}
	if block {
		b.softNewline()
	}

	if isReplacedTag(tag) {
		if !block && childCtx.visibility != "hidden" && childCtx.visibility != "collapse" {
			b.marker()
		}
		if block {
			b.softNewline()
		}
		return
	}

	atomic := isAtomicInlineDisplay(display)
	if atomic {
		var sub innerTextBuilder
		for _, c := range n.Children {
			c.innerTextWalk(&sub, childCtx, false)
		}
		content := strings.Trim(sub.sb.String(), " ")
		b.marker()
		b.sb.WriteString(content)
		b.marker()
	} else {
		for _, c := range n.Children {
			c.innerTextWalk(b, childCtx, false)
		}
	}
	if block {
		b.softNewline()
	}
}

func (n *Node) rowInnerText(ctx innerTextContext) string {
	var cells []string
	for _, c := range n.Children {
		if c == nil || c.Type() != html.ElementNode {
			continue
		}
		d := cssOrInline(c, "display")
		if d == "" {
			d = defaultDisplay(strings.ToLower(c.Data()))
		}
		tag := strings.ToLower(c.Data())
		if d == "table-cell" || tag == "td" || tag == "th" {
			cellCtx := ctx
			if v := cssOrInline(c, "visibility"); v != "" {
				cellCtx.visibility = v
			}
			var sub innerTextBuilder
			for _, gc := range c.Children {
				gc.innerTextWalk(&sub, cellCtx, false)
			}
			cells = append(cells, strings.Trim(sub.sb.String(), " \n"))
		} else if d == "table-caption" || tag == "caption" {
			var sub innerTextBuilder
			for _, gc := range c.Children {
				gc.innerTextWalk(&sub, ctx, false)
			}
			cells = append(cells, strings.Trim(sub.sb.String(), " \n"))
		}
	}
	return strings.Join(cells, "\t")
}

func (n *Node) tableInnerText(ctx innerTextContext) string {
	var rows []string
	var directCells []string
	var groups []string
	var captions []string
	for _, c := range n.Children {
		if c == nil || c.Type() != html.ElementNode {
			continue
		}
		tag := strings.ToLower(c.Data())
		d := cssOrInline(c, "display")
		if d == "" {
			d = defaultDisplay(tag)
		}
		if d == "table-row" || tag == "tr" {
			rowCtx := ctx
			if v := cssOrInline(c, "visibility"); v != "" {
				rowCtx.visibility = v
			}
			rows = append(rows, c.rowInnerText(rowCtx))
			continue
		}
		if d == "table-row-group" || d == "table-header-group" || d == "table-footer-group" ||
			tag == "tbody" || tag == "thead" || tag == "tfoot" {
			groupCtx := ctx
			if v := cssOrInline(c, "visibility"); v != "" {
				groupCtx.visibility = v
			}
			var sub []string
			var other innerTextBuilder
			for _, gc := range c.Children {
				gd := ""
				gt := ""
				if gc.Type() == html.ElementNode {
					gt = strings.ToLower(gc.Data())
					gd = cssOrInline(gc, "display")
					if gd == "" {
						gd = defaultDisplay(gt)
					}
				}
				if gd == "table-row" || gt == "tr" {
					rowCtx := groupCtx
					if v := cssOrInline(gc, "visibility"); v != "" {
						rowCtx.visibility = v
					}
					sub = append(sub, gc.rowInnerText(rowCtx))
				} else {
					gc.innerTextWalk(&other, groupCtx, false)
				}
			}
			group := strings.Join(sub, "\n")
			if group == "" {
				group = strings.Trim(other.sb.String(), " \n")
			}
			if group != "" {
				groups = append(groups, group)
			}
			continue
		}
		if d == "table-cell" || tag == "td" || tag == "th" {
			cellCtx := ctx
			if v := cssOrInline(c, "visibility"); v != "" {
				cellCtx.visibility = v
			}
			var sub innerTextBuilder
			for _, gc := range c.Children {
				gc.innerTextWalk(&sub, cellCtx, false)
			}
			directCells = append(directCells, strings.Trim(sub.sb.String(), " \n"))
			continue
		}
		if d == "table-caption" || tag == "caption" {
			var sub innerTextBuilder
			for _, gc := range c.Children {
				gc.innerTextWalk(&sub, ctx, false)
			}
			captions = append(captions, strings.Trim(sub.sb.String(), " \n"))
		}
	}
	var out []string
	if len(directCells) > 0 {
		out = append(out, strings.Join(directCells, "\t"))
	}
	if len(rows) > 0 {
		out = append(out, strings.Join(rows, "\n"))
	}
	if len(groups) > 0 {
		out = append(out, strings.Join(groups, "\n\n"))
	}
	out = append(out, captions...)
	return strings.Join(out, "\n")
}

func (n *Node) selectInnerTextWalk(b *innerTextBuilder, ctx innerTextContext) {
	if n == nil {
		return
	}
	for _, c := range n.Children {
		if c == nil {
			continue
		}
		if c.Type() == html.TextNode {
			continue
		}
		if c.Type() != html.ElementNode {
			continue
		}
		tag := strings.ToLower(c.Data())
		switch tag {
		case "option":
			b.softNewline()
			for _, gc := range c.Children {
				gc.innerTextWalk(b, ctx, false)
			}
			b.softNewline()
		case "optgroup":
			b.softNewline()
			c.selectInnerTextWalk(b, ctx)
			b.softNewline()
		case "select":
			c.selectInnerTextWalk(b, ctx)
		default:
			c.selectInnerTextWalk(b, ctx)
		}
	}
}

// RenderedText implements the getter side of innerText/outerText.
func (n *Node) RenderedText() string {
	if n == nil {
		return ""
	}
	ctx := innerTextContext{whiteSpace: "normal", transform: "none", visibility: "visible"}
	if n.Type() == html.ElementNode {
		tag := strings.ToLower(n.Data())
		if v := cssOrInline(n, "white-space"); v != "" {
			ctx.whiteSpace = v
		} else {
			ctx.whiteSpace = defaultWhiteSpace(tag)
		}
		if v := cssOrInline(n, "text-transform"); v != "" {
			ctx.transform = v
		}
		if v := cssOrInline(n, "visibility"); v != "" {
			ctx.visibility = v
		}
		// A display:none container that is itself the subject of innerText is
		// still serialized as its text content, without whitespace processing.
		if d := cssOrInline(n, "display"); d == "none" {
			return n.TextContent()
		}
	} else if n.Type() == html.TextNode {
		return n.Data()
	}

	var b innerTextBuilder
	n.innerTextWalk(&b, ctx, true)
	raw := b.sb.String()
	pre := isPreWhiteSpace(ctx.whiteSpace)
	preLine := ctx.whiteSpace == "pre-line"
	// Trim the assembled string, but preserve whitespace adjacent to an
	// object replacement (replaced elements) at either end.
	start := 0
	end := len(raw)
	if !pre && !strings.HasPrefix(raw, innerTextObjectMarker) {
		for start < end && (raw[start] == ' ' || (raw[start] == '\n' && !preLine)) {
			start++
		}
	}
	if !pre && !strings.HasSuffix(raw, innerTextObjectMarker) {
		for end > start && (raw[end-1] == ' ' || (raw[end-1] == '\n' && !preLine)) {
			end--
		}
	}
	s := raw[start:end]
	s = strings.ReplaceAll(s, innerTextObjectMarker, "")
	if !pre && !preLine {
		s = strings.TrimLeft(s, "\n")
		s = strings.TrimRight(s, "\n")
	}
	s = strings.ReplaceAll(s, innerTextHardBreak, "\n")
	if ctx.whiteSpace == "pre-line" {
		lines := strings.Split(s, "\n")
		for i := range lines {
			lines[i] = strings.Trim(lines[i], " ")
		}
		s = strings.Join(lines, "\n")
	}
	classAttr := n.Attr("class")
	firstLetter := strings.Contains(classAttr, "first-letter")
	if !firstLetter {
		if d, ok := n.Map.Declarations["_first_line_transform"]; ok {
			s = transformFirstWord(s, d.Val)
		} else if v := classCss(n, "_first_line_transform"); v != "" {
			s = transformFirstWord(s, v)
		}
	}
	if d, ok := n.Map.Declarations["_first_letter_transform"]; ok {
		s = transformFirstRune(s, d.Val)
	} else if v := classCss(n, "_first_letter_transform"); v != "" {
		s = transformFirstRune(s, v)
	}
	return s
}

// innerTextChildren builds the child nodes produced by the innerText setter.
func (n *Node) innerTextChildren(text string) []*Node {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	parts := strings.Split(text, "\n")
	out := make([]*Node, 0, len(parts)*2)
	owner := n.OwnerDocument()
	for i, part := range parts {
		if i > 0 {
			out = append(out, newInnerTextNode(html.ElementNode, "br", owner))
		}
		if part != "" {
			out = append(out, newInnerTextNode(html.TextNode, part, owner))
		}
	}
	return out
}

// SetRenderedText implements the innerText setter.
func (n *Node) SetRenderedText(text string) {
	if n == nil {
		return
	}
	if n.Type() == html.TextNode || n.Type() == html.CommentNode {
		n.SetData(text)
		return
	}
	if n.Type() != html.ElementNode {
		return
	}
	ns := n.DomSubtree.Namespace
	if ns != "" && ns != "http://www.w3.org/1999/xhtml" {
		// innerText is not supported on foreign elements.
		n.ClearChildren()
		return
	}
	children := n.innerTextChildren(text)
	n.ClearChildren()
	for _, c := range children {
		n.AppendChild(c)
	}
}

func (n *Node) outerTextChildren(text string) []*Node {
	children := n.innerTextChildren(text)
	if len(children) == 0 {
		owner := n.OwnerDocument()
		children = append(children, newInnerTextNode(html.TextNode, "", owner))
	}
	return children
}

// SetOuterRenderedText implements the outerText setter.
func (n *Node) SetOuterRenderedText(text string) {
	if n == nil {
		return
	}
	if n.Type() == html.TextNode {
		n.SetData(text)
		return
	}
	parent := n.ParentNode()
	if parent == nil {
		n.SetRenderedText(text)
		return
	}
	children := n.outerTextChildren(text)
	// Insert the replacement nodes before n, then remove n.
	for _, c := range children {
		parent.InsertBefore(c, n)
	}
	parent.RemoveChild(n)
	// Merge adjacent text nodes created by the replacement.
	for _, c := range children {
		c.mergeAdjacentText()
	}
}

func (n *Node) NormalizeTextNodes() {
	for _, c := range append([]*Node(nil), n.Children...) {
		if c.Type() == html.TextNode {
			c.mergeAdjacentText()
		}
	}
}

func newInnerTextNode(typ html.NodeType, data string, owner *Node) *Node {
	c := &Node{
		DomSubtree: &html.Node{Type: typ, Data: data},
		Wrappable:  true,
		Owner:      owner,
		Map:        style.Map{Declarations: make(map[string]style.Declaration)},
	}
	if typ == html.TextNode {
		c.Text = data
	}
	c.Map.DomTree = c
	return c
}

func (n *Node) mergeAdjacentText() {
	if n.Type() != html.TextNode {
		return
	}
	prev := n.PrevSibling()
	if prev != nil && prev.Type() == html.TextNode {
		prev.SetData(prev.Data() + n.Data())
		n.Remove()
		n = prev
	}
	next := n.NextSibling()
	if next != nil && next.Type() == html.TextNode {
		n.SetData(n.Data() + next.Data())
		next.Remove()
	}
}

func transformFirstWord(s, transform string) string {
	i := strings.IndexAny(s, " \n")
	if i < 0 {
		return applyTransform(s, transform, "")
	}
	return applyTransform(s[:i], transform, "") + s[i:]
}

func transformFirstLine(s, transform string) string {
	i := strings.IndexByte(s, '\n')
	if i < 0 {
		return applyTransform(s, transform, "")
	}
	return applyTransform(s[:i], transform, "") + s[i:]
}

func transformFirstRune(s, transform string) string {
	if s == "" {
		return s
	}
	rs := []rune(s)
	rs[0] = []rune(applyTransform(string(rs[0]), transform, ""))[0]
	return string(rs)
}
