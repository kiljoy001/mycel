package nodes

import (
	"fmt"
	"strings"

	"github.com/andybalholm/cascadia"
	"github.com/psilva261/mycel"
	"golang.org/x/net/html"
)

// Path relative to body
func (n *Node) Path() (p string, ok bool) {
	p, ok = n.path()
	if ok {
		p = mycel.PathPrefix + p
	}
	return
}

func (n *Node) path() (p string, ok bool) {
	if n.DomSubtree == nil || n.Type() != html.ElementNode {
		return
	}
	if n.parent == nil {
		return "/", true
	}
	elementIdx := 0
	for _, c := range n.parent.Children {
		if c == n {
			break
		}
		if c.Type() == html.ElementNode {
			elementIdx++
		}
	}
	p += fmt.Sprintf("/%v", elementIdx)
	q, ok := n.parent.path()
	if ok {
		p = q + p
	}
	return p, true
}

func normalizeSelector(s string) string {
	// Namespace prefixes are matched as all-namespace type selectors.
	s = strings.ReplaceAll(s, "*|", "")
	s = strings.ReplaceAll(s, ":popover-open", "[data-popover-open]")
	s = strings.ReplaceAll(s, ":modal", "[data-modal]")
	s = strings.ReplaceAll(s, ":focus-within", "[data-mycel-focus-within]")
	s = strings.ReplaceAll(s, ":focus-visible", "[data-mycel-focus]")
	s = strings.ReplaceAll(s, ":focus", "[data-mycel-focus]")
	return s
}

func (n *Node) Query(s string) (ns []*Node, err error) {
	s = normalizeSelector(s)
	cs, err := cascadia.Compile(s)
	if err != nil {
		return nil, fmt.Errorf("cssSel compile %v: %w", s, err)
	}
	var m func(doc *html.Node, nn *Node) *Node
	m = func(doc *html.Node, nn *Node) *Node {
		if nn.DomSubtree == doc {
			return nn
		}
		for _, c := range nn.Children {
			if res := m(doc, c); res != nil {
				return res
			}
		}
		return nil
	}
	if n == nil {
		return nil, fmt.Errorf("nil node tree")
	}
	for _, el := range cascadia.QueryAll(n.DomSubtree, cs) {
		// Template contents are not part of the document tree for selector
		// matching; they are only reachable through template.content.
		insideTemplate := false
		for p := el.Parent; p != nil && p != n.DomSubtree; p = p.Parent {
			if p.Type == html.ElementNode && strings.EqualFold(p.Data, "template") {
				insideTemplate = true
				break
			}
		}
		if insideTemplate {
			continue
		}
		if res := m(el, n); res != nil {
			ns = append(ns, res)
		}
	}
	return
}

const scopeMarkerAttr = "data-mycel-scope"

// withScopeMarker temporarily marks scope so that ":scope" can be matched by
// the selector engine.
func withScopeMarker(scope *Node, fn func(string) (bool, error), s string) (bool, error) {
	if scope == nil || scope.DomSubtree == nil {
		return fn(s)
	}
	had := false
	old := ""
	for i, a := range scope.DomSubtree.Attr {
		if a.Key == scopeMarkerAttr && a.Namespace == "" {
			had = true
			old = a.Val
			scope.DomSubtree.Attr = append(scope.DomSubtree.Attr[:i], scope.DomSubtree.Attr[i+1:]...)
			break
		}
	}
	scope.DomSubtree.Attr = append(scope.DomSubtree.Attr, html.Attribute{Key: scopeMarkerAttr, Val: ""})
	defer func() {
		for i, a := range scope.DomSubtree.Attr {
			if a.Key == scopeMarkerAttr && a.Namespace == "" {
				scope.DomSubtree.Attr = append(scope.DomSubtree.Attr[:i], scope.DomSubtree.Attr[i+1:]...)
				break
			}
		}
		if had {
			scope.DomSubtree.Attr = append(scope.DomSubtree.Attr, html.Attribute{Key: scopeMarkerAttr, Val: old})
		}
	}()
	return fn(strings.ReplaceAll(s, ":scope", "["+scopeMarkerAttr+"]"))
}

// hasChildSelector recognises the ":has(> selector)" form.
func hasChildSelector(s string) (string, bool) {
	const prefix = ":has(> "
	if !strings.HasPrefix(s, prefix) || !strings.HasSuffix(s, ")") {
		return "", false
	}
	inner := s[len(prefix) : len(s)-1]
	if inner == "" {
		return "", false
	}
	return inner, true
}

// MatchesWithScope matches s treating scope as the :scope element.
func (n *Node) MatchesWithScope(s string, scope *Node) (bool, error) {
	if inner, ok := hasChildSelector(s); ok {
		for _, c := range n.Children {
			if c.Type() != html.ElementNode {
				continue
			}
			if m, err := c.MatchesWithScope(inner, scope); err == nil && m {
				return true, nil
			}
		}
		return false, nil
	}
	if !strings.Contains(s, ":scope") {
		return n.Matches(s)
	}
	return withScopeMarker(scope, func(sel string) (bool, error) {
		return n.Matches(sel)
	}, s)
}

func (n *Node) Matches(s string) (bool, error) {
	s = normalizeSelector(s)
	cs, err := cascadia.Compile(s)
	if err != nil {
		return false, fmt.Errorf("cssSel compile %v: %w", s, err)
	}
	return cs.Match(n.DomSubtree), nil
}

func (n *Node) NumVClusters() (m int) {
	if n.IsFlex() {
		if n.IsFlexDirectionRow() {
			return 1
		} else {
			return len(n.Children)
		}
	} else {
		for i, c := range n.Children {
			if i == 0 || !c.IsInline() {
				m++
			}
		}
	}
	return
}

func (n *Node) VSlice(i, j int) (s []*Node) {
	s = make([]*Node, 0, j-i)
	m := 0
	for l, c := range n.Children {
		if l == 0 || !c.IsInline() {
			m++
		}
		if i <= l && l <= j {
			s = append(s, c)
		}
	}
	return
}

type Fan struct {
	from []int
	to   []int
}

func (f Fan) Slice(root *Node) *Node {
	return nil
}

/*func FanSlice(root *Node, depth, k, i, j int) *Node {
	newRoot := *root
	if depth == 0 {

	} else {
		for i, c := range root.Children {
			newRoot.Children[i] =
		}
	}
}*/
