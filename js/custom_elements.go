package js

import (
	"strings"

	"github.com/dop251/goja"
	"github.com/psilva261/mycel/nodes"
	"golang.org/x/net/html"
)

func (js *JS) customElementConstructor(name string) goja.Value {
	js.mu.Lock()
	defer js.mu.Unlock()
	if js.customDefs == nil {
		return nil
	}
	return js.customDefs[strings.ToLower(name)]
}

func (js *JS) isConnectedNode(n *nodes.Node) bool {
	if n == nil {
		return false
	}
	if n.Type() == html.DocumentNode {
		return true
	}
	if js.Root == nil {
		return false
	}
	for cur := n; cur != nil; cur = cur.ParentNode() {
		if cur == js.Root {
			return true
		}
	}
	return false
}

func (js *JS) upgradeCustomElement(n *nodes.Node) {
	if n == nil || n.Type() != html.ElementNode {
		return
	}
	ctor := js.customElementConstructor(n.Data())
	if ctor == nil || goja.IsUndefined(ctor) || goja.IsNull(ctor) {
		return
	}
	vm := js.Runtime
	obj := js.wrapNode(n).ToObject(vm)
	if v := obj.Get("__customUpgraded"); v != nil && !goja.IsUndefined(v) && v.ToBoolean() {
		return
	}
	ctorObj := ctor.ToObject(vm)
	if proto := ctorObj.Get("prototype"); proto != nil && !goja.IsUndefined(proto) && !goja.IsNull(proto) {
		obj.SetPrototype(proto.ToObject(vm))
	}
	obj.Set("__customUpgraded", true)

	if construct, ok := goja.AssertConstructor(ctor); ok {
		func() {
			prevConstructing := js.constructingNode
			js.constructingNode = n
			defer func() {
				js.constructingNode = prevConstructing
				_ = recover()
			}()
			if inst, err := construct(nil); err == nil && inst != nil {
				for _, k := range inst.Keys() {
					if k == "__node" || k == "__customUpgraded" {
						continue
					}
					obj.Set(k, inst.Get(k))
				}
			}
		}()
	}
	if js.isConnectedNode(n) {
		cb := obj.Get("connectedCallback")
		if cb != nil && !goja.IsUndefined(cb) && !goja.IsNull(cb) {
			if fn, ok := goja.AssertFunction(cb); ok {
				_, _ = fn(obj)
			}
		}
	}
}

func (js *JS) upgradeCustomElements(root *nodes.Node) {
	if root == nil {
		return
	}
	var walk func(*nodes.Node)
	walk = func(n *nodes.Node) {
		js.upgradeCustomElement(n)
		for _, c := range n.Children {
			walk(c)
		}
		if n.ShadowRootNode != nil {
			walk(n.ShadowRootNode)
		}
	}
	walk(root)
}

func (js *JS) defineCustomElement(name string, ctor goja.Value) {
	name = strings.ToLower(strings.TrimSpace(name))
	js.mu.Lock()
	if js.customDefs == nil {
		js.customDefs = make(map[string]goja.Value)
	}
	js.customDefs[name] = ctor
	js.mu.Unlock()
	js.upgradeCustomElements(js.Root)
	for _, sr := range js.shadowRootsSnapshot() {
		js.upgradeCustomElements(sr)
	}
}

func (js *JS) notifyCustomLifecycle(root *nodes.Node, connected bool) {
	if root == nil {
		return
	}
	var walk func(*nodes.Node)
	walk = func(n *nodes.Node) {
		if n.Type() == html.ElementNode && js.customElementConstructor(n.Data()) != nil {
			obj := js.wrapNode(n).ToObject(js.Runtime)
			name := "disconnectedCallback"
			if connected {
				name = "connectedCallback"
			}
			if cb := obj.Get(name); cb != nil && !goja.IsUndefined(cb) && !goja.IsNull(cb) {
				if fn, ok := goja.AssertFunction(cb); ok {
					_, _ = fn(obj)
				}
			}
		}
		for _, c := range n.Children {
			walk(c)
		}
		if n.ShadowRootNode != nil {
			walk(n.ShadowRootNode)
		}
	}
	walk(root)
}

// shadowIncludingRoot returns the root of n's shadow-including tree.
func shadowIncludingRoot(n *nodes.Node) *nodes.Node {
	if n == nil {
		return nil
	}
	for n.ParentNode() != nil {
		n = n.ParentNode()
	}
	for n.IsShadowRoot() && n.ShadowHost != nil {
		n = shadowIncludingRoot(n.ShadowHost)
	}
	return n
}

// notifyCustomMove invokes connectedMoveCallback, or disconnectedCallback and
// connectedCallback when no move callback is defined.
func (js *JS) notifyCustomMove(root *nodes.Node) {
	if root == nil {
		return
	}
	var walk func(*nodes.Node)
	walk = func(n *nodes.Node) {
		if n.Type() == html.ElementNode && js.customElementConstructor(n.Data()) != nil {
			obj := js.wrapNode(n).ToObject(js.Runtime)
			invoke := func(name string) bool {
				cb := obj.Get(name)
				if cb == nil || goja.IsUndefined(cb) || goja.IsNull(cb) {
					return false
				}
				fn, ok := goja.AssertFunction(cb)
				if !ok {
					return false
				}
				_, _ = fn(obj)
				return true
			}
			if invoke("connectedMoveCallback") {
				// handled
			} else {
				invoke("disconnectedCallback")
				invoke("connectedCallback")
			}
		}
		for _, c := range n.Children {
			walk(c)
		}
		if n.ShadowRootNode != nil {
			walk(n.ShadowRootNode)
		}
	}
	walk(root)
}
