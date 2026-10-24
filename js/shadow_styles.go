package js

import (
	"strings"

	log "github.com/psilva261/mycel/logger"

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
	for _, cssText := range js.collectDocumentStyles(sr) {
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
				case strings.Contains(strings.ToLower(s), "::slotted("):
					inner := slottedSelector(s)
					for _, c := range host.Children {
						if c.Attr("id") == "target" {
							log.Printf("DBG target type=%v eq1=%v match=%v", c.Type(), c.Type() == html.ElementNode, simpleSelectorMatches(c, inner))
						}
						if c.Type() == html.ElementNode && simpleSelectorMatches(c, inner) {
							applyShadowDecls(c, r.Declarations, false)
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
				if strings.Contains(sel.Val, "::part") {
					log.Printf("DBG part sel=%q base=%q part=%q hostmatch=%v", sel.Val, base, part, simpleSelectorMatches(host, base))
				}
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
