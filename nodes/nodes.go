package nodes

import (
	"bytes"
	"fmt"
	"image"
	"strings"
	"unicode/utf8"

	log "github.com/psilva261/mycel/logger"
	"github.com/psilva261/mycel/style"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

type MutationListener interface {
	OnMutation(parent, child *Node, offset int, removal bool)
	OnCharacterDataModified(node *Node, oldValue string)
	OnBeforeAttributeChange(node *Node, key, oldValue string)
}

func (n *Node) Style() style.Map {
	return n.Map.Styled(n.Hovered)
}

func (n *Node) Css(propName string) string {
	return n.Style().Css(propName)
}

func (n *Node) CssPx(propName string) (int, error) {
	s := n.Style()
	return (&s).CssPx(propName)
}

type Node struct {
	DomSubtree *html.Node `json:"-"`
	Text       string
	IsCDATA    bool
	Wrappable  bool
	style.Map
	Hovered bool
	Rectangular
	// StaticRect is the in-flow position of the element before sticky
	// positioning or transforms are applied. Scrollable overflow and
	// scrollIntoView use it.
	StaticRect    image.Rectangle
	HasStaticRect bool
	// LayoutFragments holds the per-line rectangles produced by the layout
	// engine. Inline containers have one fragment per line box; block boxes
	// have a single fragment equal to their border box.
	LayoutFragments []image.Rectangle
	PublicID        string
	SystemID        string
	Children        []*Node
	// NullNamespace marks elements created explicitly in the null namespace.
	NullNamespace bool
	parent        *Node            `json:"-"`
	Owner         *Node            `json:"-"`
	Listener      MutationListener `json:"-"`
	IsSecondary   bool
	IsXMLDocument bool

	// Shadow DOM links. ShadowHost is set on a shadow root and points at its
	// host element; ShadowRootNode is set on the host and points at the root.
	ShadowHost             *Node    `json:"-"`
	ShadowRootNode         *Node    `json:"-"`
	ShadowRootMode         string   `json:"-"`
	ShadowDelegatesFocus   bool     `json:"-"`
	ShadowSlotAssignment   string   `json:"-"`
	ShadowRootClonable     bool     `json:"-"`
	ShadowRootSerializable bool     `json:"-"`
	AdoptedStyleTexts      []string `json:"-"`
	NonRendered            bool     `json:"-"`
	ScrollTop              int      `json:"-"`
	ScrollLeft             int      `json:"-"`
}

func (n *Node) IsShadowRoot() bool {
	return n != nil && n.ShadowHost != nil
}

// ComposedParent returns the parent in the flattened tree. For a shadow root
// this is the host element; otherwise it is the ordinary parent.
func (n *Node) ComposedParent() *Node {
	if n == nil {
		return nil
	}
	if n.ShadowHost != nil {
		return n.ShadowHost
	}
	return n.parent
}

func (n *Node) SetParent(p *Node) {
	n.parent = p
}

type Rectangular interface {
	Rect() image.Rectangle
}

// NewNodeTree propagates the cascading styles to the leaves
//
// First applies the parent style and at the end the local style attribute's style is attached.
func NewNodeTree(doc *html.Node, ps style.Map, nodeMap map[*html.Node]style.Map, parent *Node) (n *Node) {
	ncs := style.Map{
		Declarations: make(map[string]style.Declaration),
	}
	ncs = ps.ApplyChildStyle(ncs, false)

	// add from matching selectors
	// (keep all properties from matching selectors)
	if m, ok := nodeMap[doc]; ok {
		ncs = ncs.ApplyChildStyle(m, true)
	}

	// add style attribute
	// (keep all properties that already match)
	styleAttr := style.NewMap(doc)
	ncs = ncs.ApplyChildStyle(styleAttr, true)

	data := doc.Data
	if doc.Type == html.ElementNode {
		data = strings.ToLower(data)
	}
	n = &Node{
		DomSubtree: doc,
		Map:        ncs,
		Children:   make([]*Node, 0, 2),
		parent:     parent,
	}
	n.Wrappable = doc.Type == html.TextNode || doc.Data == "span" // TODO: probably this list needs to be extended
	if doc.Type == html.DoctypeNode {
		for _, a := range doc.Attr {
			switch a.Key {
			case "public":
				n.PublicID = a.Val
			case "system":
				n.SystemID = a.Val
			}
		}
	}
	if doc.Type == html.TextNode {
		n.Text = filterText(doc.Data)
		n.Map.Declarations["display"] = style.Declaration{
			Prop: "display",
			Val:  "inline",
		}
	}
	i := 0
	for c := doc.FirstChild; c != nil; c = c.NextSibling {
		cnt := NewNodeTree(c, ncs, nodeMap, n)
		n.Children = append(n.Children, cnt)
		i++
	}
	n.Map.DomTree = n

	return
}

// filterText removes line break runes (TODO: add this later but handle properly)
func filterText(t string) string {
	t = strings.ReplaceAll(t, "­", "")
	t = strings.ReplaceAll(t, "\t", "    ")
	return t
}

func (n Node) Type() html.NodeType {
	return n.DomSubtree.Type
}

func (n Node) Data() string {
	if n.DomSubtree == nil {
		return ""
	}
	return n.DomSubtree.Data
}

func (n *Node) SetData(d string) {
	old := ""
	if n.DomSubtree != nil {
		old = n.DomSubtree.Data
		n.DomSubtree.Data = d
		if n.Type() == html.TextNode {
			n.Text = d
		}
	}
	if n.OwnerDocument() != nil && n.OwnerDocument().Listener != nil {
		n.OwnerDocument().Listener.OnCharacterDataModified(n, old)
	}
}

func (n *Node) Remove() {
	if n.parent != nil {
		n.parent.RemoveChild(n)
	}
}

func (n *Node) Parent() (p style.DomTree, ok bool) {
	ok = n.parent != nil && n.Data() != "html" && n.Data() != "body"
	if ok {
		p = n.parent
	}
	return
}

func (n *Node) Root() style.DomTree {
	curr := n
	for curr.parent != nil {
		curr = curr.parent
	}
	// The root usually is the #document node, but we want the <html> element for CSS.
	// NewNodeTree creates a tree where the root is the node passed to it.
	// If it's the whole document, the first child of the document is usually <html>.
	for _, child := range curr.Children {
		if child.Data() == "html" {
			return child
		}
	}
	return curr
}

func (n *Node) ParentNode() *Node {
	return n.parent
}

func (n *Node) SiblingIndex() int {
	if n == nil || n.parent == nil {
		return 0
	}
	idx := 0
	for _, c := range n.parent.Children {
		if c.Type() == html.ElementNode {
			idx++
		}
		if c == n {
			return idx
		}
	}
	return 0
}

func (n *Node) SiblingCount() int {
	if n == nil || n.parent == nil {
		return 0
	}
	count := 0
	for _, c := range n.parent.Children {
		if c.Type() == html.ElementNode {
			count++
		}
	}
	return count
}

func (n *Node) shadowRootOf() *Node {
	for p := n.ParentNode(); p != nil; p = p.ParentNode() {
		if p.IsShadowRoot() {
			return p
		}
	}
	return nil
}

// AssignedNodes returns the nodes assigned to a slot. It is used by the
// rendering tree; the JS-facing API adds option handling on top of this.
func (n *Node) AssignedNodes(flatten bool) []*Node {
	if n == nil || n.Type() != html.ElementNode || !strings.EqualFold(n.Data(), "slot") {
		return nil
	}
	return n.assignedNodesDepth(flatten, 0)
}

func (n *Node) assignedNodesDepth(flatten bool, depth int) []*Node {
	if depth > 64 {
		return nil
	}
	root := n.shadowRootOf()
	if root == nil || root.ShadowHost == nil {
		return nil
	}
	name := n.Attr("name")
	var out []*Node
	for _, c := range root.ShadowHost.Children {
		if c.Attr("slot") != name {
			continue
		}
		out = append(out, c)
	}
	if len(out) == 0 {
		if !flatten {
			return nil
		}
		var walk func(*Node)
		walk = func(parent *Node) {
			for _, c := range parent.Children {
				if c.Type() == html.ElementNode && strings.EqualFold(c.Data(), "slot") {
					sub := c.assignedNodesDepth(true, depth+1)
					if len(sub) > 0 {
						out = append(out, sub...)
					} else {
						walk(c)
					}
					continue
				}
				out = append(out, c)
			}
		}
		if n.ParentNode() != nil {
			walk(n)
		}
		return out
	}
	if !flatten {
		return out
	}
	var flat []*Node
	for _, c := range out {
		if c.Type() == html.ElementNode && strings.EqualFold(c.Data(), "slot") && c.shadowRootOf() != nil {
			flat = append(flat, c.assignedNodesDepth(true, depth+1)...)
		} else {
			flat = append(flat, c)
		}
	}
	return flat
}

// RenderedChildren returns the flattened tree children used for layout and
// painting. A host with a shadow root renders its shadow tree instead of its
// light children; slots are replaced by their assigned nodes or fallback.
func (n *Node) RenderedChildren() []*Node {
	if n == nil {
		return nil
	}
	if n.ShadowRootNode != nil {
		return renderedChildren(n.ShadowRootNode, 0)
	}
	return renderedChildren(n, 0)
}

func renderedChildren(parent *Node, depth int) []*Node {
	if parent == nil || depth > 64 {
		return nil
	}
	var out []*Node
	for _, c := range parent.Children {
		if c.Type() == html.ElementNode && strings.EqualFold(c.Data(), "slot") && c.shadowRootOf() != nil {
			assigned := c.assignedNodesDepth(true, depth+1)
			if len(assigned) > 0 {
				out = append(out, assigned...)
			} else {
				out = append(out, renderedChildren(c, depth+1)...)
			}
			continue
		}
		out = append(out, c)
	}
	return out
}

func (n *Node) Contains(other *Node) bool {
	if other == nil {
		return false
	}
	for curr := other; curr != nil; curr = curr.parent {
		if curr == n {
			return true
		}
	}
	return false
}

const (
	DOCUMENT_POSITION_DISCONNECTED            = 0x01
	DOCUMENT_POSITION_PRECEDING               = 0x02
	DOCUMENT_POSITION_FOLLOWING               = 0x04
	DOCUMENT_POSITION_CONTAINS                = 0x08
	DOCUMENT_POSITION_CONTAINED_BY            = 0x10
	DOCUMENT_POSITION_IMPLEMENTATION_SPECIFIC = 0x20
)

func (n *Node) CompareDocumentPosition(other *Node) uint16 {
	if n == other {
		return 0
	}
	if n == nil || other == nil {
		return DOCUMENT_POSITION_DISCONNECTED
	}

	nPath := n.nodePath()
	oPath := other.nodePath()

	if nPath[0] != oPath[0] {
		res := uint16(DOCUMENT_POSITION_DISCONNECTED | DOCUMENT_POSITION_IMPLEMENTATION_SPECIFIC)
		if nPath[0].DomSubtree == nil || oPath[0].DomSubtree == nil {
			res |= DOCUMENT_POSITION_FOLLOWING
		} else if fmt.Sprintf("%p", nPath[0]) < fmt.Sprintf("%p", oPath[0]) {
			res |= DOCUMENT_POSITION_FOLLOWING
		} else {
			res |= DOCUMENT_POSITION_PRECEDING
		}
		return res
	}

	// Find common ancestor
	minLen := len(nPath)
	if len(oPath) < minLen {
		minLen = len(oPath)
	}

	i := 0
	for ; i < minLen; i++ {
		if nPath[i] != oPath[i] {
			break
		}
	}

	if i == len(nPath) {
		return DOCUMENT_POSITION_CONTAINED_BY | DOCUMENT_POSITION_FOLLOWING
	}
	if i == len(oPath) {
		return DOCUMENT_POSITION_CONTAINS | DOCUMENT_POSITION_PRECEDING
	}

	// Both are descendants of common ancestor nPath[i-1]
	// Compare index in Children of common ancestor
	parent := nPath[i-1]
	nDesc := nPath[i]
	oDesc := oPath[i]

	for _, child := range parent.Children {
		if child == nDesc {
			return DOCUMENT_POSITION_FOLLOWING
		}
		if child == oDesc {
			return DOCUMENT_POSITION_PRECEDING
		}
	}

	return DOCUMENT_POSITION_DISCONNECTED
}

func (n *Node) nodePath() []*Node {
	var path []*Node
	for curr := n; curr != nil; curr = curr.parent {
		path = append([]*Node{curr}, path...)
	}
	return path
}

func (n *Node) OwnerDocument() *Node {
	if n.Owner != nil {
		return n.Owner
	}
	curr := n
	for curr.parent != nil {
		curr = curr.parent
	}
	if curr.Type() == html.DocumentNode {
		return curr
	}
	return nil
}

func (n *Node) SetOwner(doc *Node) {
	n.Owner = doc
	for _, c := range n.Children {
		c.SetOwner(doc)
	}
	if n.ShadowRootNode != nil {
		n.ShadowRootNode.SetOwner(doc)
	}
}

func (n *Node) Rect() image.Rectangle {
	if n.Rectangular == nil {
		log.Errorf("rectangular nil")
		return image.Rectangle{}
	}
	return n.Rectangular.Rect()
}

// Ancestor of tag
func (n *Node) Ancestor(tag string) *Node {
	if n.DomSubtree == nil {
		return nil
	}
	log.Printf("<%v>.ParentForm()", n.DomSubtree.Data)
	if n.DomSubtree.Data == tag {
		log.Printf("  I'm a %v :-)", tag)
		return n
	}
	if n.parent != nil {
		log.Printf("  go to my parent")
		return n.parent.Ancestor(tag)
	}
	return nil
}

func (n *Node) Find(tag string) (c *Node) {
	for _, cc := range n.Children {
		if cc.Data() == tag {
			return cc
		} else if f := cc.Find(tag); f != nil {
			return f
		}
	}

	return
}

func (n *Node) FindAll(tag string) (cs []*Node) {
	for _, cc := range n.Children {
		if cc.Data() == tag {
			cs = append(cs, cc)
		} else {
			cs = append(cs, cc.FindAll(tag)...)
		}
	}

	return
}

// IntrinsicSize reports the intrinsic size contribution for an intrinsic
// sizing keyword. It uses the element's text content and, for block children,
// their specified content size.
func (n *Node) IntrinsicSize(prop, keyword string) (float64, bool) {
	if n == nil {
		return 0, false
	}
	kw := strings.ToLower(strings.TrimSpace(keyword))
	if kw != "min-content" && kw != "max-content" && kw != "fit-content" {
		return 0, false
	}
	vertical := prop == "height" || prop == "min-height" || prop == "max-height" ||
		prop == "block-size" || prop == "min-block-size" || prop == "max-block-size"
	if prop == "flex-basis" {
		if p, ok := n.Parent(); ok {
			vertical = strings.Contains(strings.ToLower(p.Style().Css("flex-direction")), "column")
		}
	}
	base := 0.0
	pseudoProp := "width"
	if vertical {
		pseudoProp = "height"
	}
	for _, decls := range []map[string]style.Declaration{n.BeforeDeclarations, n.AfterDeclarations} {
		if d, ok := decls[pseudoProp]; ok {
			if f, _, err := style.ParseLength(&n.Map, d.Val); err == nil && f > 0 {
				return f, true
			}
		}
	}
	if vertical {
		if f, ok := n.ContentSize("height"); ok && f > 0 {
			base = f
		} else if strings.TrimSpace(n.TextContent()) != "" {
			base = n.Map.FontSize()
		}
	} else {
		text := strings.Join(strings.Fields(n.TextContent()), " ")
		if text != "" {
			ch := n.Map.FontSize()
			if ch <= 0 {
				ch = style.FontBaseSize
			}
			if !strings.Contains(strings.ToLower(n.Css("font-family")), "ahem") {
				ch *= 0.5
			}
			maxW := float64(utf8.RuneCountInString(text)) * ch
			minW := 0.0
			for _, word := range strings.Fields(text) {
				if w := float64(utf8.RuneCountInString(word)) * ch; w > minW {
					minW = w
				}
			}
			switch kw {
			case "min-content":
				base = minW
			case "max-content":
				base = maxW
			case "fit-content":
				avail := float64(style.WindowWidth)
				if p, ok := n.Parent(); ok {
					if w := p.Style().Width(); w > 0 {
						avail = float64(w)
					}
				}
				base = avail
				if base < minW {
					base = minW
				}
				if base > maxW {
					base = maxW
				}
			}
			return base, true
		}
		if f, ok := n.ContentSize("width"); ok {
			base = f
		}
	}
	if kw == "fit-content" && !vertical {
		avail := float64(style.WindowWidth)
		if p, ok := n.Parent(); ok {
			if w := p.Style().Width(); w > 0 {
				avail = float64(w)
			}
		}
		if base > avail {
			base = avail
		}
	}
	return base, true
}

// ContentSize reports the intrinsic content size of an element's children.
func (n *Node) ContentSize(prop string) (float64, bool) {
	if n == nil {
		return 0, false
	}
	vertical := prop == "height" || prop == "min-height" || prop == "max-height" ||
		prop == "block-size" || prop == "min-block-size" || prop == "max-block-size"
	found := false
	best := 0.0
	for _, c := range n.Children {
		if c == nil || c.Type() != html.ElementNode {
			continue
		}
		var v int
		if vertical {
			v = c.Map.Height()
		} else {
			v = c.Map.Width()
		}
		if !found || float64(v) > best {
			best = float64(v)
			found = true
		}
	}
	return best, found
}

func (n *Node) Attr(k string) string {
	if n == nil || n.DomSubtree == nil {
		return ""
	}
	for _, a := range n.DomSubtree.Attr {
		if a.Namespace == "" && a.Key == k {
			return a.Val
		}
	}
	return ""
}

func splitQName(qname string) (prefix, localName string) {
	if i := strings.Index(qname, ":"); i != -1 {
		return qname[:i], qname[i+1:]
	}
	return "", qname
}

func (n *Node) SetAttrNS(ns, k, v string) {
	ln := k
	if ns != "" {
		_, ln = splitQName(k)
	}
	for i, a := range n.DomSubtree.Attr {
		aln := a.Key
		if ns != "" {
			_, aln = splitQName(a.Key)
		}
		if a.Namespace == ns && aln == ln {
			n.notifyBeforeAttributeChange(a.Key, a.Val)
			n.DomSubtree.Attr[i].Val = v
			return
		}
	}
	n.DomSubtree.Attr = append(n.DomSubtree.Attr, html.Attribute{
		Namespace: ns,
		Key:       k,
		Val:       v,
	})
}

func (n *Node) AttributeNS(ns, localName string) (string, bool) {
	if n.DomSubtree == nil {
		return "", false
	}
	for _, a := range n.DomSubtree.Attr {
		aln := a.Key
		if ns != "" {
			_, aln = splitQName(a.Key)
		}
		if a.Namespace == ns && aln == localName {
			return a.Val, true
		}
	}
	return "", false
}

func (n *Node) RemoveAttributeNS(ns, localName string) {
	if n.DomSubtree == nil {
		return
	}
	for i, a := range n.DomSubtree.Attr {
		aln := a.Key
		if ns != "" {
			_, aln = splitQName(a.Key)
		}
		if a.Namespace == ns && aln == localName {
			n.notifyBeforeAttributeChange(a.Key, a.Val)
			n.DomSubtree.Attr = append(n.DomSubtree.Attr[:i], n.DomSubtree.Attr[i+1:]...)
			return
		}
	}
}

func (n *Node) HasAttributeNS(ns, k string) bool {
	_, ok := n.AttributeNS(ns, k)
	return ok
}

func (n *Node) SetAttr(k, v string) {
	n.SetAttrNS("", k, v)
}

func (n *Node) SetAttribute(k, v string) {
	n.SetAttr(k, v)
}

func (n *Node) RemoveAttribute(k string) {
	for i, a := range n.DomSubtree.Attr {
		if a.Namespace == "" && a.Key == k {
			n.notifyBeforeAttributeChange(a.Key, a.Val)
			n.DomSubtree.Attr = append(n.DomSubtree.Attr[:i], n.DomSubtree.Attr[i+1:]...)
			return
		}
	}
}

// NotifyAttributeChange reports an upcoming attribute change to the document
// listener so observers can record the old value.
func (n *Node) NotifyAttributeChange(key, oldValue string) {
	n.notifyBeforeAttributeChange(key, oldValue)
}

// notifyBeforeAttributeChange gives the document listener a chance to capture
// the previous attribute value before it is replaced or removed.
func (n *Node) notifyBeforeAttributeChange(key, oldValue string) {
	if n == nil {
		return
	}
	doc := n.OwnerDocument()
	if doc == nil || doc.Listener == nil {
		return
	}
	doc.Listener.OnBeforeAttributeChange(n, key, oldValue)
}

func (n *Node) HasAttr(k string) bool {
	for _, a := range n.DomSubtree.Attr {
		if a.Namespace == "" && a.Key == k {
			return true
		}
	}
	return false
}

func (n *Node) HasAttribute(k string) bool {
	return n.HasAttr(k)
}

func splitASCIIWhitespace(s string) []string {
	var tokens []string
	start := -1
	for i := 0; i < len(s); i++ {
		c := s[i]
		isSpace := c == '\t' || c == '\n' || c == '\f' || c == '\r' || c == ' '
		if isSpace {
			if start >= 0 {
				tokens = append(tokens, s[start:i])
				start = -1
			}
		} else {
			if start < 0 {
				start = i
			}
		}
	}
	if start >= 0 {
		tokens = append(tokens, s[start:])
	}
	return tokens
}

func (n *Node) HasClass(c string) bool {
	classes := splitASCIIWhitespace(n.Attr("class"))
	for _, cls := range classes {
		if cls == c {
			return true
		}
	}
	return false
}

// https://developer.mozilla.org/en-US/docs/Web/CSS/Containing_block#identifying_the_containing_block
func (n *Node) IsContainingBlock(position string) bool {
	if position == "absolute" {
		return n.Css("position") == "fixed" || n.Css("position") == "absolute" ||
			n.Css("position") == "relative" || n.Css("position") == "sticky" || n.Data() == "body"
	}
	return false
}

var ContainingPositions = map[string]string{
	"absolute": "relative",
}

func (n *Node) FindNextPositions(position string) (ps []*Node) {
	for _, c := range n.Children {
		if c.Css("position") == ContainingPositions[position] {
			continue
		}
		if c.Css("position") == position {
			ps = append(ps, c)
		} else {
			ps = append(ps, c.FindNextPositions(position)...)
		}
	}
	return
}

// CB returns the Containing Block.
func (n *Node) CB() (blk *Node) {
	if n.parent == nil || n.Data() == "body" {
		return n
	}
	if n.Css("position") == "absolute" {
		for p := n.parent; p != nil; p = p.parent {
			if p.IsContainingBlock("absolute") {
				return p
			}
		}
	} else {
		return n.parent
	}
	return nil
}

// CBItems returns items that are within this containing block
func (n *Node) CBItems() (cbis []*Node) {
	return n.cbItems(false)
}

// CBItemsWithWhitespace includes whitespace-only text nodes so the renderer can
// preserve inline word spacing while ignoring indentation-only nodes.
func (n *Node) CBItemsWithWhitespace() (cbis []*Node) {
	return n.cbItems(true)
}

func (n *Node) cbItems(includeWhitespace bool) (cbis []*Node) {
	cbis = make([]*Node, 0, len(n.Children))

	if n.IsContainingBlock("absolute") {
		ps := n.FindNextPositions("absolute")
		for _, p := range ps {
			cbis = append(cbis, p)
		}
	}
	for _, c := range n.Children {
		if c.Type() == html.CommentNode || (!includeWhitespace && c.Type() == html.TextNode && strings.TrimSpace(c.Data()) == "") {
			continue
		}
		if c.CB() == n && c.Css("position") != "absolute" {
			cbis = append(cbis, c)
		}
	}

	return
}

// QueryRef relative to html > body
func (n *Node) QueryRef() string {
	nRef, ok := n.queryRef()
	if ok && strings.Contains(nRef, "#") {
		return nRef
	}

	path := make([]string, 0, 5)
	if n.Type() != html.TextNode {
		if ok {
			path = append(path, nRef)
		}
	}
	for p := n.parent; p != nil; p = p.parent {
		if part := p.Data(); part != "html" && part != "body" {
			if pRef, ok := p.queryRef(); ok {
				path = append([]string{pRef}, path...)
				if strings.Contains(pRef, "#") {
					break
				}
			}
		}
	}
	return strings.TrimSpace(strings.Join(path, " > "))
}

func (n *Node) queryRef() (ref string, ok bool) {
	if n.DomSubtree == nil || n.Type() != html.ElementNode {
		return
	}

	if id := n.Attr("id"); id != "" {
		// https://stackoverflow.com/questions/605630/how-to-select-html-nodes-by-id-with-jquery-when-the-id-contains-a-dot
		id = strings.ReplaceAll(id, `.`, `\\.`)

		return "#" + id, true
	}

	ref = n.Data()

	if n.parent == nil {
		return ref, true
	}

	i := 1
	for _, c := range n.parent.Children {
		if c == n {
			break
		}
		if c.Type() == html.ElementNode {
			i++
		}
	}
	ref += fmt.Sprintf(":nth-child(%v)", i)

	return ref, true
}

func IsPureTextContent(n Node) bool {
	if n.Text != "" {
		return true
	}
	for _, c := range n.Children {
		if c.Text == "" {
			return false
		}
	}
	return true
}

func (n Node) Content(pre bool) []string {
	content := make([]string, 0, len(n.Children))

	if n.Text != "" && n.Type() == html.TextNode && !n.Map.IsDisplayNone() {
		t := n.Text
		if !pre {
			t = strings.TrimSpace(t)
		}
		if t != "" {
			content = append(content, t)
		}
	}

	for _, c := range n.Children {
		if !c.Map.IsDisplayNone() {
			content = append(content, c.Content(pre)...)
		}
	}

	return content
}

func (n Node) ContentString(pre bool) (t string) {
	ts := n.Content(pre)
	if pre {
		t = strings.Join(ts, "")
	} else {
		t = strings.Join(ts, " ")
		t = strings.TrimSpace(t)
	}

	return
}

func (n *Node) Serialized() (string, error) {
	var b bytes.Buffer

	err := html.Render(&b, n.DomSubtree)

	return b.String(), err
}

func (n *Node) InnerHTML() (string, error) {
	var b bytes.Buffer
	for c := n.DomSubtree.FirstChild; c != nil; c = c.NextSibling {
		if err := html.Render(&b, c); err != nil {
			return "", err
		}
	}
	return normalizeVoidElements(b.String()), nil
}

func (n *Node) SetText(t string) {
	d := n.DomSubtree

	if len(n.Children) != 1 || n.Type() != html.TextNode {
		for d.FirstChild != nil {
			d.RemoveChild(d.FirstChild)
		}

		c := &html.Node{
			Parent: d,
			Type:   html.TextNode,
		}
		d.FirstChild = c

		n.Children = []*Node{
			{
				DomSubtree: c,
				Wrappable:  true,
				parent:     n,
			},
		}
	}

	n.Children[0].DomSubtree.Data = t
	n.Children[0].Text = t
}

func (n *Node) AppendChild(c *Node) {
	if c.Type() == html.NodeType(11) { // DocumentFragment
		cs := make([]*Node, len(c.Children))
		copy(cs, c.Children)
		for _, child := range cs {
			n.AppendChild(child)
		}
		c.Children = nil
		c.DomSubtree.FirstChild = nil
		c.DomSubtree.LastChild = nil
		return
	}
	if c.parent != nil {
		c.parent.RemoveChild(c)
	} else if c.DomSubtree.Parent != nil {
		c.DomSubtree.Parent.RemoveChild(c.DomSubtree)
	}

	// Adoption
	doc := n.OwnerDocument()
	if c.OwnerDocument() != doc {
		c.SetOwner(doc)
	}

	n.Children = append(n.Children, c)
	n.DomSubtree.AppendChild(c.DomSubtree)
	c.parent = n
	if doc := n.OwnerDocument(); doc != nil && doc.Listener != nil {
		doc.Listener.OnMutation(n, c, len(n.Children)-1, false)
	}
}

func (n *Node) RemoveChild(c *Node) {
	if c.DomSubtree.Parent != n.DomSubtree {
		return
	}
	n.DomSubtree.RemoveChild(c.DomSubtree)
	idx := -1
	for i, cc := range n.Children {
		if cc == c {
			idx = i
			n.Children = append(n.Children[:i], n.Children[i+1:]...)
			break
		}
	}
	if idx != -1 {
		if doc := n.OwnerDocument(); doc != nil && doc.Listener != nil {
			doc.Listener.OnMutation(n, c, idx, true)
		}
	}
	c.parent = nil
}

func (n *Node) OuterHTML() (string, error) {
	if n.DomSubtree == nil {
		return "", nil
	}
	var buf bytes.Buffer
	if err := html.Render(&buf, n.DomSubtree); err != nil {
		return "", err
	}
	return normalizeVoidElements(buf.String()), nil
}

// normalizeVoidElements serializes HTML void elements without the XHTML-style
// trailing slash used by x/net/html, matching the HTML fragment serialization
// algorithm.
func normalizeVoidElements(s string) string {
	for _, tag := range []string{"area", "base", "br", "col", "embed", "hr", "img", "input", "link", "meta", "param", "source", "track", "wbr"} {
		s = strings.ReplaceAll(s, "<"+tag+"/>", "<"+tag+">")
	}
	return s
}

func (n *Node) SetInnerHTML(h string) error {
	nodes, err := html.ParseFragment(strings.NewReader(h), cleanParseContext(n.DomSubtree))

	if err != nil {
		return err
	}

	for _, cc := range n.Children {
		cc.parent = nil
	}
	for n.DomSubtree.FirstChild != nil {
		n.DomSubtree.RemoveChild(n.DomSubtree.FirstChild)
	}
	n.Children = make([]*Node, 0, len(nodes))

	for _, doc := range nodes {
		c := NewNodeTree(doc, style.Map{}, make(map[*html.Node]style.Map), n)
		n.AppendChild(c)
	}
	return nil
}

func (n *Node) Traverse(f func(r int, c *Node)) {
	n.traverse(0, f)
}

func (n *Node) traverse(rr int, f func(r int, c *Node)) {
	f(rr, n)
	for _, c := range n.Children {
		c.traverse(rr+1, f)
	}
}

func (n *Node) PrintTree() {
	n.Traverse(func(r int, n *Node) {
		for i := 0; i < r; i++ {
			fmt.Printf("  ")
		}
		if n.Type() == html.ElementNode {
			sty := ""
			if len(n.Map.Declarations) > 0 {
				l := make([]string, 0, 2)
				for k, d := range n.Map.Declarations {
					s := fmt.Sprintf("%v=%v", k, d.Val)
					if d.Important {
						s += "!"
					}
					l = append(l, s)
				}
				sty += ` style="` + strings.Join(l, " ") + `"`
			}
			fmt.Printf("<%v%v>\n", n.Data(), sty)
		} else if n.Type() == html.TextNode {
			fmt.Printf("\"%v\"\n", strings.TrimSpace(n.Data()))
		} else {
			fmt.Printf("<%p type=%v>\n", n, n.Type())
		}
	})
}

func (n *Node) InsertBefore(new, ref *Node) {
	if new.Type() == html.NodeType(11) { // DocumentFragment
		cs := make([]*Node, len(new.Children))
		copy(cs, new.Children)
		for _, child := range cs {
			n.InsertBefore(child, ref)
		}
		new.Children = nil
		new.DomSubtree.FirstChild = nil
		new.DomSubtree.LastChild = nil
		return
	}
	if new.parent != nil {
		new.parent.RemoveChild(new)
	}

	// Adoption
	doc := n.OwnerDocument()
	if new.OwnerDocument() != doc {
		new.SetOwner(doc)
	}

	idx := -1
	for i, c := range n.Children {
		if c == ref {
			idx = i
			break
		}
	}
	if idx == -1 {
		n.AppendChild(new)
		return
	}
	n.DomSubtree.InsertBefore(new.DomSubtree, ref.DomSubtree)
	n.Children = append(n.Children[:idx], append([]*Node{new}, n.Children[idx:]...)...)
	new.parent = n
	if doc := n.OwnerDocument(); doc != nil && doc.Listener != nil {
		doc.Listener.OnMutation(n, new, idx, false)
	}
}

func (n *Node) Clone(deep bool) *Node {
	d := n.DomSubtree
	cd := &html.Node{
		Type:      d.Type,
		DataAtom:  d.DataAtom,
		Data:      d.Data,
		Namespace: d.Namespace,
		Attr:      make([]html.Attribute, len(d.Attr)),
	}
	copy(cd.Attr, d.Attr)

	cn := &Node{
		DomSubtree:    cd,
		Text:          n.Text,
		Wrappable:     n.Wrappable,
		Map:           n.Map,
		NullNamespace: n.NullNamespace,
		IsCDATA:       n.IsCDATA,
		Owner:         n.Owner,
	}

	if deep {
		cn.Children = make([]*Node, 0, len(n.Children))
		for _, c := range n.Children {
			cc := c.Clone(true)
			cn.AppendChild(cc)
		}
	}
	if n.ShadowRootNode != nil && n.ShadowRootNode.ShadowRootClonable {
		sr := n.ShadowRootNode.Clone(true)
		sr.ShadowHost = cn
		sr.ShadowRootMode = n.ShadowRootNode.ShadowRootMode
		sr.ShadowRootClonable = true
		sr.ShadowRootSerializable = n.ShadowRootNode.ShadowRootSerializable
		sr.ShadowDelegatesFocus = n.ShadowRootNode.ShadowDelegatesFocus
		sr.ShadowSlotAssignment = n.ShadowRootNode.ShadowSlotAssignment
		cn.ShadowRootNode = sr
	}
	return cn
}

func (n *Node) FirstChild() *Node {
	if len(n.Children) > 0 {
		return n.Children[0]
	}
	return nil
}

func (n *Node) LastChild() *Node {
	if len(n.Children) > 0 {
		return n.Children[len(n.Children)-1]
	}
	return nil
}

func (n *Node) NextSibling() *Node {
	if n.parent == nil {
		return nil
	}
	for i, c := range n.parent.Children {
		if c == n && i+1 < len(n.parent.Children) {
			return n.parent.Children[i+1]
		}
	}
	return nil
}

func (n *Node) PrevSibling() *Node {
	if n.parent == nil {
		return nil
	}
	for i, c := range n.parent.Children {
		if c == n && i > 0 {
			return n.parent.Children[i-1]
		}
	}
	return nil
}

func (n *Node) NodeName() string {
	if n.DomSubtree == nil {
		return ""
	}
	switch n.Type() {
	case html.ElementNode:
		return n.Data()
	case html.TextNode:
		return "#text"
	case html.CommentNode:
		return "#comment"
	case html.DocumentNode:
		return "#document"
	}
	return n.Data()
}

func (n *Node) TextContent() string {
	if n.Type() == html.TextNode || n.Type() == html.CommentNode || n.Type() == html.NodeType(12) {
		return n.Data()
	}
	var sb strings.Builder
	n.collectText(&sb)
	return sb.String()
}

func (n *Node) collectText(sb *strings.Builder) {
	for _, c := range n.Children {
		if c.Type() == html.TextNode || c.Type() == html.NodeType(12) {
			sb.WriteString(c.Data())
		} else if c.Type() == html.ElementNode {
			c.collectText(sb)
		}
	}
}

func (n *Node) ClearChildren() {
	for _, c := range n.Children {
		c.parent = nil
	}
	n.Children = n.Children[:0]
	d := n.DomSubtree
	for d.FirstChild != nil {
		d.RemoveChild(d.FirstChild)
	}
}

func (n *Node) SetTextContent(t string) {
	if n.Type() == html.TextNode || n.Type() == html.CommentNode {
		n.SetData(t)
		return
	}
	// Spec: setting textContent replaces all children with a single text node
	// If new value is empty, it just removes all children.
	n.ClearChildren()
	if t != "" {
		n.SetText(t)
	}
}

func (n *Node) ReplaceChild(new, old *Node) {
	if n == nil || new == nil || old == nil {
		return
	}
	n.InsertBefore(new, old)
	old.Remove()
}

func (n *Node) InnerText() string {
	return n.TextContent()
}

func (n *Node) SetInnerText(t string) {
	n.SetTextContent(t)
}

// FromHTML wraps an existing *html.Node tree into a Mycel Node tree.
// It does NOT apply styles - those should be applied later if needed.
func FromHTML(h *html.Node) *Node {
	if h == nil {
		return nil
	}
	n := &Node{
		DomSubtree: h,
		Children:   make([]*Node, 0, 2),
	}
	if h.Type == html.TextNode {
		n.Text = h.Data
	}
	n.Wrappable = h.Type == html.TextNode || h.Data == "span"

	for c := h.FirstChild; c != nil; c = c.NextSibling {
		child := FromHTML(c)
		if child != nil {
			child.parent = n
			n.Children = append(n.Children, child)
		}
	}
	return n
}

func cleanParseContext(context *html.Node) *html.Node {
	if context == nil {
		return nil
	}
	if context.Type != html.ElementNode {
		return &html.Node{Type: html.ElementNode, Data: "div", DataAtom: atom.Div}
	}
	ns := context.Namespace
	tag := strings.ToLower(context.Data)

	isHTML := ns == "" || ns == "http://www.w3.org/1999/xhtml"
	isSVG := ns == "http://www.w3.org/2000/svg" || ns == "svg"
	isMath := ns == "http://www.w3.org/1998/Math/MathML" || ns == "math"

	var newNS string
	var newTag string
	var newAtom atom.Atom

	if isHTML {
		newNS = ""
		newTag = context.Data
		newAtom = context.DataAtom
	} else if isSVG && tag == "svg" {
		newNS = "svg"
		newTag = "svg"
		newAtom = atom.Svg
	} else if isMath && tag == "math" {
		newNS = "math"
		newTag = "math"
		newAtom = atom.Math
	} else {
		// Treat as a generic div in the HTML namespace
		newNS = ""
		newTag = "div"
		newAtom = atom.Div
	}

	if newNS == ns && newTag == context.Data && newAtom == context.DataAtom {
		return context
	}

	copyNode := *context
	copyNode.Namespace = newNS
	copyNode.Data = newTag
	copyNode.DataAtom = newAtom
	return &copyNode
}
