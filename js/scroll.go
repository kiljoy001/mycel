package js

import (
	"github.com/dop251/goja"
	"github.com/psilva261/mycel/nodes"
	"github.com/psilva261/mycel/style"
	"golang.org/x/net/html"
	"strings"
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
			if c.Type() != html.ElementNode {
				// Only element boxes create scrollable overflow; text and
				// comments are contained by their block.
				continue
			}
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
	snapType := strings.ToLower(strings.TrimSpace(n.Css("scroll-snap-type")))
	if snapType != "" && snapType != "none" {
		if strings.Contains(snapType, "x") && left != n.ScrollLeft {
			left = js.snapScrollOffset(n, left, true)
		}
		if strings.Contains(snapType, "y") && top != n.ScrollTop {
			top = js.snapScrollOffset(n, top, false)
		}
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

// snapScrollOffset returns the nearest mandatory snap position for a potential
// scroll offset. The light runner models snap areas as descendant boxes.
func (js *JS) snapScrollOffset(n *nodes.Node, value int, horizontal bool) int {
	if n == nil || n.Rectangular == nil {
		return value
	}
	nr := n.Rectangular.Rect()
	client := nr.Dx()
	if !horizontal {
		client = nr.Dy()
	}
	best := value
	bestDist := -1
	var walk func(*nodes.Node)
	walk = func(cur *nodes.Node) {
		for _, c := range cur.Children {
			align := strings.ToLower(strings.TrimSpace(c.Css("scroll-snap-align")))
			if align != "" && align != "none" && c.Rectangular != nil {
				cr := c.Rectangular.Rect()
				offset := cr.Min.X - nr.Min.X
				size := cr.Dx()
				if !horizontal {
					offset = cr.Min.Y - nr.Min.Y
					size = cr.Dy()
				}
				if !horizontal {
					offset = cr.Min.Y - nr.Min.Y
					size = cr.Dy()
				}
				candidates := []int{offset}
				if strings.Contains(align, "end") {
					candidates = append(candidates, offset+size-client)
				}
				if strings.Contains(align, "center") {
					candidates = append(candidates, offset+size/2-client/2)
				}
				for _, cand := range candidates {
					d := cand - value
					if d < 0 {
						d = -d
					}
					if bestDist < 0 || d < bestDist {
						bestDist = d
						best = cand
					}
				}
			}
			walk(c)
		}
	}
	walk(n)
	return best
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
