package nodes

import (
	"fmt"
	"regexp"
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

var cssHexEscapeRe = regexp.MustCompile(`\\([0-9a-fA-F]{1,6})[ \t\r\n\f]?`)

// decodeCSSSpecialEscapes replaces CSS escapes for NULL, surrogates and
// out-of-range code points with U+FFFD, matching the CSS Syntax escape rules.
func decodeCSSSpecialEscapes(s string) string {
	out := cssHexEscapeRe.ReplaceAllStringFunc(s, func(m string) string {
		sub := cssHexEscapeRe.FindStringSubmatch(m)
		var v int64
		fmt.Sscanf(sub[1], "%x", &v)
		if v == 0 || (v >= 0xD800 && v <= 0xDFFF) || v > 0x10FFFF {
			return "\uFFFD"
		}
		return m
	})
	if strings.HasSuffix(out, "\\") {
		out = out[:len(out)-1] + "\uFFFD"
	}
	return out
}

func normalizeSelector(s string) string {
	s = strings.ReplaceAll(s, "\x00", "\uFFFD")
	s = decodeCSSSpecialEscapes(s)
	// Namespace prefixes are matched as all-namespace type selectors.
	s = strings.ReplaceAll(s, "*|", "")
	s = strings.ReplaceAll(s, ":popover-open", "[data-popover-open]")
	s = strings.ReplaceAll(s, ":modal", "[data-modal]")
	s = strings.ReplaceAll(s, ":focus-within", "[data-mycel-focus-within]")
	s = strings.ReplaceAll(s, ":focus-visible", "[data-mycel-focus]")
	s = strings.ReplaceAll(s, ":focus", "[data-mycel-focus]")
	s = strings.ReplaceAll(s, ":active", "[data-mycel-active]")
	s = strings.ReplaceAll(s, ":checked", "[data-mycel-pc-checked]")
	s = strings.ReplaceAll(s, ":disabled", "[data-mycel-pc-disabled]")
	s = strings.ReplaceAll(s, ":enabled", "[data-mycel-pc-enabled]")
	s = strings.ReplaceAll(s, ":required", "[data-mycel-pc-required]")
	s = strings.ReplaceAll(s, ":optional", "[data-mycel-pc-optional]")
	s = strings.ReplaceAll(s, ":indeterminate", "[data-mycel-pc-indeterminate]")
	s = strings.ReplaceAll(s, ":placeholder-shown", "[data-mycel-pc-placeholder-shown]")
	s = strings.ReplaceAll(s, ":in-range", "[data-mycel-pc-in-range]")
	s = strings.ReplaceAll(s, ":out-of-range", "[data-mycel-pc-out-of-range]")
	s = strings.ReplaceAll(s, ":default", "[data-mycel-pc-default]")
	s = strings.ReplaceAll(s, ":any-link", "[data-mycel-pc-link]")
	s = strings.ReplaceAll(s, ":link", "[data-mycel-pc-link]")
	s = strings.ReplaceAll(s, ":read-write", "[data-mycel-pc-read-write]")
	s = strings.ReplaceAll(s, ":read-only", "[data-mycel-pc-read-only]")
	s = strings.ReplaceAll(s, ":valid", "[data-mycel-pc-valid]")
	s = strings.ReplaceAll(s, ":invalid", "[data-mycel-pc-invalid]")
	s = strings.ReplaceAll(s, ":-webkit-autofill", "[data-mycel-pc-autofill]")
	s = strings.ReplaceAll(s, ":autofill", "[data-mycel-pc-autofill]")
	return s
}

var attrSelectorRe = regexp.MustCompile(`\[([A-Za-z_][-\w]*)([^\]]*)\]`)

type attrSelAlias struct {
	name  string
	lower string
	mode  byte // 0 = default, 'i' = insensitive, 's' = sensitive
}

// lowerAttrSelectorNames lowercases attribute selector names and returns the
// original spellings that need temporary aliases.
func lowerAttrSelectorNames(s string) (string, []attrSelAlias) {
	var aliases []attrSelAlias
	out := attrSelectorRe.ReplaceAllStringFunc(s, func(m string) string {
		sub := attrSelectorRe.FindStringSubmatch(m)
		name := sub[1]
		rest := sub[2]
		mode := byte(0)
		if regexp.MustCompile(`\s+i\s*$`).MatchString(rest) {
			mode = 'i'
			rest = regexp.MustCompile(`\s+i\s*$`).ReplaceAllString(rest, "")
			rest = strings.ToLower(rest)
		} else if regexp.MustCompile(`\s+s\s*$`).MatchString(rest) {
			mode = 's'
			rest = regexp.MustCompile(`\s+s\s*$`).ReplaceAllString(rest, "")
		}
		lower := strings.ToLower(name)
		if lower != name || mode != 0 {
			aliases = append(aliases, attrSelAlias{name: name, lower: lower, mode: mode})
		}
		return "[" + lower + rest + "]"
	})
	return out, aliases
}

// withAttrCaseAliases temporarily adds lowercase aliases so selectors can
// match exact-case attributes on non-HTML elements and case-insensitive value
// comparisons.
func withAttrCaseAliases(root *Node, aliases []attrSelAlias, fn func()) {
	if root == nil || len(aliases) == 0 {
		fn()
		return
	}
	type added struct {
		node *Node
		key  string
	}
	var pending []added
	var walk func(*Node)
	walk = func(cur *Node) {
		if cur == nil {
			return
		}
		if cur.Type() == html.ElementNode && cur.DomSubtree != nil {
			for _, spec := range aliases {
				for _, a := range cur.DomSubtree.Attr {
					if a.Namespace != "" {
						continue
					}
					matches := a.Key == spec.name
					if spec.mode == 'i' {
						matches = strings.EqualFold(a.Key, spec.name)
					}
					if !matches {
						continue
					}
					val := a.Val
					if spec.mode == 'i' {
						val = strings.ToLower(val)
					}
					if a.Key == spec.lower && a.Val == val {
						continue
					}
					cur.DomSubtree.Attr = append(cur.DomSubtree.Attr, html.Attribute{Key: spec.lower, Val: val})
					pending = append(pending, added{node: cur, key: spec.lower})
				}
			}
		}
		for _, c := range cur.Children {
			walk(c)
		}
	}
	walk(root)
	defer func() {
		for _, e := range pending {
			attrs := e.node.DomSubtree.Attr
			for i := len(attrs) - 1; i >= 0; i-- {
				if attrs[i].Key == e.key && attrs[i].Namespace == "" {
					e.node.DomSubtree.Attr = append(attrs[:i], attrs[i+1:]...)
					break
				}
			}
		}
	}()
	fn()
}

func (n *Node) Query(s string) (ns []*Node, err error) {
	s = normalizeSelector(s)
	s, aliasNames := lowerAttrSelectorNames(s)
	var result []*Node
	withAttrCaseAliases(n, aliasNames, func() {
		result, err = n.queryDirect(s)
	})
	return result, err
}

// QueryWithScope runs a selector with :scope bound to scope.
func (n *Node) QueryWithScope(s string, scope *Node) ([]*Node, error) {
	if scope == nil || !strings.Contains(s, ":scope") {
		return n.Query(s)
	}
	var res []*Node
	var err error
	_, _ = withScopeMarker(scope, func(sel string) (bool, error) {
		res, err = n.Query(sel)
		return true, nil
	}, s)
	return res, err
}

func (n *Node) queryDirect(s string) (ns []*Node, err error) {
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
	s, aliasNames := lowerAttrSelectorNames(s)
	var match bool
	var err error
	withAttrCaseAliases(n, aliasNames, func() {
		var cs cascadia.Selector
		cs, err = cascadia.Compile(s)
		if err != nil {
			return
		}
		match = cs.Match(n.DomSubtree)
	})
	if err != nil {
		return false, fmt.Errorf("cssSel compile %v: %w", s, err)
	}
	return match, nil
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
