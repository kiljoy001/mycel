package js

import (
	"github.com/dop251/goja"
	"github.com/psilva261/mycel/nodes"
	"github.com/psilva261/mycel/style"
	"golang.org/x/net/html"
)

func (js *JS) scrollContentSize(n *nodes.Node) (int, int, bool) {
	if n == nil || n.Type() != html.ElementNode {
		return 0, 0, false
	}
	js.ensureLayout()
	w, h, ok := elementBoxSize(n)
	if !ok {
		return 0, 0, false
	}
	var originX, originY int
	if n.Rectangular != nil {
		r := n.Rectangular.Rect()
		originX, originY = r.Min.X, r.Min.Y
	}
	var walk func(*nodes.Node)
	walk = func(cur *nodes.Node) {
		for _, c := range cur.Children {
			if cw, ch, ok := elementBoxSize(c); ok {
				for _, d := range parseInlineStyle(c.Attr("style")) {
					switch d.prop {
					case "width":
						if f, _, err := style.ParseLength(&c.Map, d.val); err == nil && int(f) > cw {
							cw = int(f)
						}
					case "height":
						if f, _, err := style.ParseLength(&c.Map, d.val); err == nil && int(f) > ch {
							ch = int(f)
						}
					}
				}
				offX, offY := 0, 0
				if c.Rectangular != nil {
					r := c.Rectangular.Rect()
					offX = r.Min.X - originX
					offY = r.Min.Y - originY
				}
				if cw+offX > w {
					w = cw + offX
				}
				if ch+offY > h {
					h = ch + offY
				}
			}
			walk(c)
		}
	}
	walk(n)
	return w, h, true
}

func (js *JS) scrollClientSize(n *nodes.Node) (int, int) {
	if w, h, ok := elementBoxSize(n); ok {
		return w, h
	}
	return 0, 0
}

func (js *JS) setScrollOffset(n *nodes.Node, left, top int) {
	if n == nil {
		return
	}
	sw, sh, ok := js.scrollContentSize(n)
	if !ok {
		return
	}
	cw, ch := js.scrollClientSize(n)
	maxX, maxY := sw-cw, sh-ch
	if maxX < 0 {
		maxX = 0
	}
	if maxY < 0 {
		maxY = 0
	}
	if left < 0 {
		left = 0
	}
	if top < 0 {
		top = 0
	}
	if left > maxX {
		left = maxX
	}
	if top > maxY {
		top = maxY
	}
	if left == n.ScrollLeft && top == n.ScrollTop {
		return
	}
	n.ScrollLeft = left
	n.ScrollTop = top
	js.fireScrollEvent(n, "scroll", false)
	js.QueueJob(func() { js.fireScrollEvent(n, "scrollend", false) })
}

func (js *JS) fireScrollEvent(n *nodes.Node, eventType string, bubbles bool) {
	if n == nil {
		return
	}
	vm := js.Runtime
	ctor, ok := goja.AssertConstructor(vm.Get("Event"))
	if !ok {
		return
	}
	ev, err := ctor(nil, vm.ToValue(eventType), vm.ToValue(map[string]any{"bubbles": bubbles, "cancelable": false}))
	if err != nil {
		return
	}
	target := js.wrapNode(n)
	js.dispatchEventJS(goja.FunctionCall{This: target, Arguments: []goja.Value{ev}})
	if n.Type() == html.ElementNode {
		tag := n.Data()
		if tag == "html" || tag == "body" {
			if doc := vm.Get("document"); doc != nil && !goja.IsUndefined(doc) && !goja.IsNull(doc) {
				ev2, _ := ctor(nil, vm.ToValue(eventType), vm.ToValue(map[string]any{"bubbles": true, "cancelable": false}))
				js.dispatchEventJS(goja.FunctionCall{This: doc, Arguments: []goja.Value{ev2}})
			}
		}
	}
}

func (js *JS) scrollElementIntoView(n *nodes.Node) {
	if n == nil {
		return
	}
	js.ensureLayout()
	for p := n.ParentNode(); p != nil; p = p.ParentNode() {
		if p.Type() != html.ElementNode {
			continue
		}
		overflow := p.Css("overflow") + p.Css("overflow-y")
		if overflow == "" {
			continue
		}
		if n.Rectangular == nil || p.Rectangular == nil {
			continue
		}
		nr := n.Rectangular.Rect()
		pr := p.Rectangular.Rect()
		if nr.Min.Y < pr.Min.Y {
			js.setScrollOffset(p, p.ScrollLeft, p.ScrollTop+(nr.Min.Y-pr.Min.Y))
		} else if nr.Max.Y > pr.Max.Y {
			js.setScrollOffset(p, p.ScrollLeft, p.ScrollTop+(nr.Max.Y-pr.Max.Y))
		}
	}
}
