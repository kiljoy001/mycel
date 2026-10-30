package js

import (
	"strings"

	"github.com/psilva261/mycel/nodes"
	"golang.org/x/net/html"
)

func (js *JS) nodeShadowRoot(n *nodes.Node) *nodes.Node {
	if n == nil {
		return nil
	}
	if n.IsShadowRoot() {
		return n
	}
	for p := n.ParentNode(); p != nil; p = p.ParentNode() {
		if p.IsShadowRoot() {
			return p
		}
	}
	return nil
}

func (js *JS) nodeInShadowTree(n, root *nodes.Node) bool {
	for cur := n; cur != nil; cur = cur.ComposedParent() {
		if cur == root {
			return true
		}
	}
	return false
}

func (js *JS) retargetToDocument(n *nodes.Node) *nodes.Node {
	if n == nil {
		return nil
	}
	cur := n
	for {
		r := js.nodeShadowRoot(cur)
		if r == nil || r.ShadowHost == nil {
			return cur
		}
		cur = r.ShadowHost
	}
}

func (js *JS) retargetInsideRoot(n, root *nodes.Node) *nodes.Node {
	cur := n
	for cur != nil {
		r := js.nodeShadowRoot(cur)
		if r == root {
			return cur
		}
		if r == nil || r.ShadowHost == nil {
			return nil
		}
		cur = r.ShadowHost
	}
	return nil
}

func isNaturallyFocusable(n *nodes.Node) bool {
	if n == nil || n.Type() != html.ElementNode {
		return false
	}
	tag := strings.ToLower(n.Data())
	if tag == "a" || tag == "area" {
		return n.HasAttr("href")
	}
	switch tag {
	case "button", "input", "select", "textarea", "iframe", "summary":
		return !n.HasAttr("disabled")
	case "audio", "video":
		return n.HasAttr("controls")
	}
	if n.HasAttr("contenteditable") {
		ce := strings.ToLower(strings.TrimSpace(n.Attr("contenteditable")))
		return ce == "" || ce == "true" || ce == "plaintext-only"
	}
	return false
}

func (js *JS) isFocusable(n *nodes.Node) bool {
	if n == nil || n.Type() != html.ElementNode {
		return false
	}
	if n.HasAttr("inert") || js.isDisabledFocusableElement(n) {
		return false
	}
	if n.HasAttr("tabindex") {
		return true
	}
	return isNaturallyFocusable(n)
}

func (js *JS) firstFocusableInShadow(root *nodes.Node) *nodes.Node {
	if root == nil {
		return nil
	}
	var walk func(*nodes.Node) *nodes.Node
	walk = func(parent *nodes.Node) *nodes.Node {
		for _, c := range parent.Children {
			if c.Type() != html.ElementNode {
				continue
			}
			if strings.EqualFold(c.Data(), "slot") {
				// Delegated focus does not descend into slotted light DOM.
				if js.isFocusable(c) {
					return c
				}
				continue
			}
			if c.ShadowRootNode != nil {
				if c.ShadowRootNode.ShadowDelegatesFocus {
					if f := js.firstFocusableInShadow(c.ShadowRootNode); f != nil {
						return f
					}
				}
				if js.isFocusable(c) {
					return c
				}
				continue
			}
			if js.isFocusable(c) {
				return c
			}
			if found := walk(c); found != nil {
				return found
			}
		}
		return nil
	}
	return walk(root)
}

func (js *JS) setFocusedNode(n *nodes.Node) {
	if n == nil {
		return
	}
	old := js.focusedNode
	if old == n {
		return
	}
	js.clearFocusMarkers(old)
	js.focusedNode = n
	js.markFocusNode(n)
	js.activeElement = js.wrapNode(js.retargetToDocument(n)).ToObject(js.Runtime)
	if old != nil {
		js.TriggerEvent(js.wrapNode(old).ToObject(js.Runtime), "blur")
		js.fireBubblingEvent(old, "focusout")
	}
	js.TriggerEvent(js.wrapNode(n).ToObject(js.Runtime), "focus")
	js.fireBubblingEvent(n, "focusin")
}

func (js *JS) clearFocusedNode(n *nodes.Node) {
	if js.focusedNode == nil {
		return
	}
	if n != nil && js.focusedNode != n && !nodeContains(n, js.focusedNode) {
		return
	}
	old := js.focusedNode
	js.focusedNode = nil
	js.activeElement = nil
	js.refreshFocusMarkers()
	js.TriggerEvent(js.wrapNode(old).ToObject(js.Runtime), "blur")
	js.fireBubblingEvent(old, "focusout")
}

func nodeContains(parent, child *nodes.Node) bool {
	for cur := child; cur != nil; cur = cur.ParentNode() {
		if cur == parent {
			return true
		}
	}
	return false
}

// markFocusNode applies the selector state markers used to implement
// :focus and :focus-within.
func (js *JS) refreshFocusMarkers() {
	if js.Root == nil {
		return
	}
	var walk func(*nodes.Node)
	walk = func(n *nodes.Node) {
		if n == nil {
			return
		}
		if n.Type() == html.ElementNode {
			n.RemoveAttribute("data-mycel-focus-within")
			n.RemoveAttribute("data-mycel-focus")
		}
		for _, c := range n.Children {
			walk(c)
		}
		if n.ShadowRootNode != nil {
			walk(n.ShadowRootNode)
		}
	}
	walk(js.Root)
	if js.focusedNode != nil {
		js.markFocusNode(js.focusedNode)
	}
}

// focusElementRenderable reports whether a focused element is still in a
// rendered, non-inert subtree.
func (js *JS) focusElementRenderable(n *nodes.Node) bool {
	if n == nil {
		return false
	}
	for cur := n; cur != nil; cur = cur.ParentNode() {
		if cur.HasAttr("inert") {
			return false
		}
	}
	return js.elementRendered == nil || js.elementRendered(n)
}

func (js *JS) markFocusNode(n *nodes.Node) {
	for cur := n; cur != nil; cur = cur.ParentNode() {
		if cur.Type() == html.ElementNode {
			cur.SetAttr("data-mycel-focus-within", "")
		}
	}
	if n != nil && n.Type() == html.ElementNode {
		n.SetAttr("data-mycel-focus", "")
	}
}

// clearFocusMarkers removes the selector state markers added by markFocusNode.
func (js *JS) clearFocusMarkers(n *nodes.Node) {
	if n == nil {
		return
	}
	n.RemoveAttribute("data-mycel-focus")
	for cur := n; cur != nil; cur = cur.ParentNode() {
		if cur.Type() == html.ElementNode {
			cur.RemoveAttribute("data-mycel-focus-within")
		}
	}
}
