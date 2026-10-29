package js

import (
	"strings"

	"github.com/psilva261/mycel/nodes"
	"github.com/psilva261/mycel/style"
	"golang.org/x/net/html"
)

// applyShadowTreeRules handles the small set of shadow-tree selectors that are
// not covered by normal document selector matching: :host, ::slotted(), and
// ::part() from the host tree.
func (js *JS) applyShadowTreeRules(doc, sr *nodes.Node) {
	if sr == nil || sr.ShadowHost == nil {
		return
	}
	host := sr.ShadowHost
	cssSources := append(js.collectDocumentStyles(sr), sr.AdoptedStyleTexts...)
	for _, cssText := range cssSources {
		parsed, err := style.Parse(cssText, false)
		if err != nil {
			continue
		}
		for _, r := range parsed.Rules {
			for _, sel := range r.Selectors {
				s := strings.TrimSpace(sel.Val)
				switch {
				case strings.EqualFold(s, ":host"):
					applyShadowDecls(host, r.Declarations, false)
				case strings.HasPrefix(strings.ToLower(s), ":host("):
					if hostPseudoArgMatches(host, s[len(":host("):len(s)-1]) {
						applyShadowDecls(host, r.Declarations, false)
					}
				case strings.Contains(strings.ToLower(s), "::slotted("):
					lowS := strings.ToLower(s)
					pseudo := ""
					if j := strings.LastIndex(lowS, "::"); j >= 0 {
						if key, ok := style.NormalizePseudoElement(s[j:]); ok {
							pseudo = key
						}
					}
					inner := slottedSelector(s)
					for _, c := range host.Children {
						if c.Type() == html.ElementNode && simpleSelectorMatches(c, inner) {
							if pseudo != "" {
								applyShadowPseudoDecls(c, pseudo, r.Declarations)
							} else {
								applyShadowDecls(c, r.Declarations, false)
							}
						}
					}
				}
			}
		}
	}
	for _, cssText := range js.collectDocumentStyles(doc) {
		parsed, err := style.Parse(cssText, false)
		if err != nil {
			continue
		}
		for _, r := range parsed.Rules {
			for _, sel := range r.Selectors {
				base, part, ok := partSelector(sel.Val)
				if !ok || !simpleSelectorMatches(host, base) {
					continue
				}
				applyShadowPartDecls(sr, part, r.Declarations)
			}
		}
	}
}

func applyShadowDecls(n *nodes.Node, decls []style.Declaration, zeroSibling bool) {
	if n == nil {
		return
	}
	if n.Map.Declarations == nil {
		n.Map.Declarations = make(map[string]style.Declaration)
	}
	for _, d := range decls {
		if zeroSibling {
			d.Val = strings.NewReplacer(
				"sibling-index()", "0",
				"sibling-count()", "0",
				"sibling-index( )", "0",
				"sibling-count( )", "0",
			).Replace(d.Val)
		}
		for _, ed := range style.ExpandShorthand(d) {
			n.Map.Declarations[ed.Prop] = ed
		}
	}
}

func applyShadowPartDecls(sr *nodes.Node, part string, decls []style.Declaration) {
	part = strings.TrimSpace(strings.Trim(part, `"'`))
	var walk func(*nodes.Node)
	walk = func(n *nodes.Node) {
		if n == nil {
			return
		}
		if n.Type() == html.ElementNode {
			for _, p := range strings.Fields(n.Attr("part")) {
				if p == part {
					applyShadowDecls(n, decls, true)
					break
				}
			}
		}
		for _, c := range n.Children {
			walk(c)
		}
	}
	walk(sr)
}

func slottedSelector(sel string) string {
	low := strings.ToLower(sel)
	i := strings.Index(low, "::slotted(")
	if i < 0 {
		return "*"
	}
	start := i + len("::slotted(")
	depth := 1
	for j := start; j < len(sel); j++ {
		if sel[j] == '(' {
			depth++
		} else if sel[j] == ')' {
			depth--
			if depth == 0 {
				return strings.TrimSpace(sel[start:j])
			}
		}
	}
	return "*"
}

func partSelector(sel string) (base, part string, ok bool) {
	low := strings.ToLower(sel)
	i := strings.Index(low, "::part(")
	if i < 0 {
		return "", "", false
	}
	start := i + len("::part(")
	end := strings.Index(sel[start:], ")")
	if end < 0 {
		return "", "", false
	}
	base = strings.TrimSpace(sel[:i])
	if base == "" {
		base = "*"
	}
	return base, strings.TrimSpace(sel[start : start+end]), true
}

func simpleSelectorMatches(n *nodes.Node, sel string) bool {
	sel = strings.TrimSpace(sel)
	if sel == "" || sel == "*" {
		return true
	}
	if strings.HasPrefix(sel, "#") {
		return n.Attr("id") == sel[1:]
	}
	if strings.HasPrefix(sel, ".") {
		for _, c := range strings.Fields(n.Attr("class")) {
			if c == sel[1:] {
				return true
			}
		}
		return false
	}
	return strings.EqualFold(n.Data(), sel)
}

func hostPseudoArgMatches(host *nodes.Node, arg string) bool {
	arg = strings.TrimSpace(arg)
	if arg == "" || arg == "*" {
		return true
	}
	for i := 0; i < len(arg); {
		switch arg[i] {
		case '.':
			j := i + 1
			for j < len(arg) && (arg[j] == '-' || arg[j] == '_' || arg[j] >= 'a' && arg[j] <= 'z' || arg[j] >= 'A' && arg[j] <= 'Z' || arg[j] >= '0' && arg[j] <= '9') {
				j++
			}
			cls := arg[i+1 : j]
			found := false
			for _, c := range strings.Fields(host.Attr("class")) {
				if c == cls {
					found = true
					break
				}
			}
			if !found {
				return false
			}
			i = j
		case '#':
			j := i + 1
			for j < len(arg) && (arg[j] == '-' || arg[j] == '_' || arg[j] >= 'a' && arg[j] <= 'z' || arg[j] >= 'A' && arg[j] <= 'Z' || arg[j] >= '0' && arg[j] <= '9') {
				j++
			}
			if host.Attr("id") != arg[i+1:j] {
				return false
			}
			i = j
		case '[':
			j := strings.IndexByte(arg[i:], ']')
			if j < 0 {
				return false
			}
			j += i
			expr := strings.TrimSpace(arg[i+1 : j])
			name := expr
			want := ""
			hasValue := false
			if k := strings.IndexByte(expr, '='); k >= 0 {
				name = strings.TrimSpace(expr[:k])
				want = strings.Trim(strings.TrimSpace(expr[k+1:]), `"'`)
				hasValue = true
			}
			if !host.HasAttr(name) {
				return false
			}
			if hasValue && host.Attr(name) != want {
				return false
			}
			i = j + 1
		default:
			j := i
			for j < len(arg) && (arg[j] == '-' || arg[j] == '_' || arg[j] >= 'a' && arg[j] <= 'z' || arg[j] >= 'A' && arg[j] <= 'Z' || arg[j] >= '0' && arg[j] <= '9') {
				j++
			}
			if j == i || !strings.EqualFold(host.Data(), arg[i:j]) {
				return false
			}
			i = j
		}
	}
	return true
}

// applyShadowPseudoDecls merges declarations into the pseudo-element style of
// n, e.g. ::backdrop for a slotted element.
func applyShadowPseudoDecls(n *nodes.Node, key string, decls []style.Declaration) {
	if n == nil || key == "" {
		return
	}
	if n.Map.PseudoDeclarations == nil {
		n.Map.PseudoDeclarations = make(map[string]map[string]style.Declaration)
	}
	m := n.Map.PseudoDeclarations[key]
	if m == nil {
		m = make(map[string]style.Declaration)
	}
	for _, d := range decls {
		for _, ed := range style.ExpandShorthand(d) {
			m[ed.Prop] = ed
		}
	}
	n.Map.PseudoDeclarations[key] = m
}
