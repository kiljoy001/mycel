package js

// Declarative partial updates: <template contentmethod=...> patching.
//
// This implements the core declarative patch behaviour used by the WPT
// html/dom/partial-updates tests: a template patches elements that carry a
// matching contentname attribute and precede the template in the same tree.

import (
	"strings"

	"github.com/psilva261/mycel/nodes"
	"github.com/psilva261/mycel/style"
	"golang.org/x/net/html"
)

func (js *JS) applyPartialUpdates(root *nodes.Node) {
	if root == nil {
		return
	}
	var templates []*nodes.Node
	var walk func(*nodes.Node)
	walk = func(n *nodes.Node) {
		for _, c := range n.Children {
			if c.Type() == html.ElementNode && strings.EqualFold(c.Data(), "template") && c.HasAttr("contentmethod") {
				templates = append(templates, c)
			}
			if c.Type() == html.ElementNode && strings.EqualFold(c.Data(), "template") {
				// Ordinary template contents are inert.
				continue
			}
			walk(c)
		}
	}
	walk(root)

	for _, tpl := range templates {
		if tpl.ParentNode() == nil {
			continue
		}
		method := strings.ToLower(strings.TrimSpace(tpl.Attr("contentmethod")))
		switch method {
		case "append", "prepend", "replace", "replace-children":
		default:
			continue // invalid methods leave the template in place
		}
		// Only elements preceding the template in tree order are valid patch
		// targets. The search scope is the tree the patch was applied to: the
		// whole document for parsed markup, or the innerHTML container.
		targets := make(map[string]*nodes.Node)
		stop := false
		var collect func(*nodes.Node)
		collect = func(n *nodes.Node) {
			if stop || n == nil {
				return
			}
			for _, c := range n.Children {
				if c == tpl {
					stop = true
					return
				}
				if c.Type() == html.ElementNode {
					if name := c.Attr("contentname"); name != "" {
						if _, ok := targets[name]; !ok {
							targets[name] = c
						}
					}
					collect(c)
				}
			}
		}
		collect(root)

		children := append([]*nodes.Node(nil), tpl.Children...)
		for _, wrapper := range children {
			if wrapper.Type() != html.ElementNode {
				continue
			}
			name := wrapper.Attr("contentname")
			if name == "" {
				continue
			}
			target := targets[name]
			if target == nil || target.ParentNode() == nil {
				continue
			}
			switch method {
			case "append":
				moveChildren(wrapper, target, false)
			case "prepend":
				moveChildren(wrapper, target, true)
			case "replace-children":
				// Patching the text of an already-executed script must not
				// execute it again.
				if strings.EqualFold(target.Data(), "script") {
					js.withScriptExecutionSuppressed(func() {
						target.ClearChildren()
						moveChildren(wrapper, target, false)
					})
				} else {
					target.ClearChildren()
					moveChildren(wrapper, target, false)
				}
			case "replace":
				target.ParentNode().ReplaceChild(wrapper, target)
			}
		}
		if tpl.ParentNode() != nil {
			tpl.Remove()
		}
	}
}

func moveChildren(from, to *nodes.Node, prepend bool) {
	children := append([]*nodes.Node(nil), from.Children...)
	if prepend {
		ref := to.FirstChild()
		for _, c := range children {
			if ref != nil && ref.ParentNode() != to {
				// A script moved earlier in this prepend removed the reference
				// node; abort the remaining insertions.
				break
			}
			if ref != nil {
				to.InsertBefore(c, ref)
			} else {
				to.AppendChild(c)
			}
		}
		to.NormalizeTextNodes()
		return
	}
	for _, c := range children {
		to.AppendChild(c)
	}
	to.NormalizeTextNodes()
}

// applyDeclarativeShadowRoots instantiates <template shadowrootmode> elements.
func (js *JS) applyDeclarativeShadowRoots(root *nodes.Node) []*nodes.Node {
	if root == nil {
		return nil
	}
	var roots []*nodes.Node
	var walk func(*nodes.Node)
	walk = func(n *nodes.Node) {
		children := append([]*nodes.Node(nil), n.Children...)
		for _, c := range children {
			if c.Type() == html.ElementNode && strings.EqualFold(c.Data(), "template") && c.HasAttr("shadowrootmode") {
				mode := strings.ToLower(strings.TrimSpace(c.Attr("shadowrootmode")))
				if mode == "open" || mode == "closed" {
					parent := c.ParentNode()
					if parent != nil && parent.ShadowRootNode == nil {
						sr := &nodes.Node{
							DomSubtree:             &html.Node{Type: html.NodeType(11), Data: "#shadow-root"},
							Wrappable:              true,
							Owner:                  parent.OwnerDocument(),
							Map:                    style.Map{Declarations: make(map[string]style.Declaration)},
							ShadowHost:             parent,
							ShadowRootMode:         mode,
							ShadowDelegatesFocus:   c.HasAttr("shadowrootdelegatesfocus"),
							ShadowRootClonable:     c.HasAttr("shadowrootclonable"),
							ShadowRootSerializable: c.HasAttr("shadowrootserializable"),
						}
						sr.Map.DomTree = sr
						if parent.ShadowRootNode == nil {
							parent.ShadowRootNode = sr
						}
						for _, tc := range append([]*nodes.Node(nil), c.Children...) {
							sr.AppendChild(tc)
						}
						c.RemoveAttribute("contentmethod")
						parent.RemoveChild(c)
						js.registerShadowRoot(sr)
						roots = append(roots, sr)
						walk(sr)
						continue
					}
				}
			}
			if c.Type() == html.ElementNode && strings.EqualFold(c.Data(), "template") {
				// Ordinary template contents are inert.
				continue
			}
			walk(c)
		}
	}
	walk(root)
	return roots
}
