package js

import (
	"image"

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
		if n.Type() == html.ElementNode && strings.EqualFold(n.Data(), "html") {
			w, h, ok = style.WindowWidth, style.WindowHeight, true
		} else {
			return 0, 0, false
		}
	}
	var originX, originY int
	if rectOf(n) != nil {
		r := *rectOf(n)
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
			if c.NonRendered || c.HasAttr("hidden") || strings.EqualFold(strings.TrimSpace(c.Css("display")), "none") {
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
				if r := rectOf(c); r != nil {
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
	// The scrollable area includes the scroller's own padding.
	w += n.Map.HorizontalPadding()
	h += n.Map.VerticalPadding()
	if cw, ch := js.scrollClientSize(n); cw > w {
		w = cw
	} else if ch > h {
		h = ch
	}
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
	if n.Type() == html.ElementNode && strings.EqualFold(n.Data(), "html") && n.ParentNode() != nil && n.ParentNode().Type() == html.DocumentNode {
		cw, ch = style.WindowWidth, style.WindowHeight
	}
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
	js.markLayoutDirty()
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
	nrPtr := rectOf(n)
	if nrPtr == nil {
		return
	}
	nr := *nrPtr
	for p := n.ParentNode(); p != nil; p = p.ParentNode() {
		if p.Type() != html.ElementNode {
			continue
		}
		overflow := p.Css("overflow") + p.Css("overflow-x") + p.Css("overflow-y")
		root := strings.EqualFold(p.Data(), "html")
		if overflow == "" && !root {
			continue
		}
		if p.HasAttr("hidden") {
			continue
		}
		if p.Rectangular == nil {
			continue
		}
		view := p.Rectangular.Rect()
		origin := view.Min
		if root {
			view = image.Rect(0, 0, style.WindowWidth, style.WindowHeight)
			origin = image.Pt(0, 0)
			for _, c := range p.Children {
				if c.Type() == html.ElementNode && strings.EqualFold(c.Data(), "body") && c.Rectangular != nil {
					origin = c.Rectangular.Rect().Min
					break
				}
			}
		}
		vis := view.Add(image.Pt(p.ScrollLeft, p.ScrollTop))
		left, top := p.ScrollLeft, p.ScrollTop
		if nr.Min.Y < vis.Min.Y {
			top = nr.Min.Y - origin.Y
		} else if nr.Max.Y > vis.Max.Y {
			top = nr.Min.Y - origin.Y
		}
		if nr.Min.X < vis.Min.X {
			left = nr.Min.X - origin.X
		} else if nr.Max.X > vis.Max.X {
			left = nr.Min.X - origin.X
		}
		if left != p.ScrollLeft || top != p.ScrollTop {
			js.setScrollOffset(p, left, top)
		}
	}
}

// rectOf returns the in-flow rectangle of n, falling back to its laid-out
// rectangle when no static rectangle is available.
func rectOf(n *nodes.Node) *image.Rectangle {
	if n == nil {
		return nil
	}
	if n.HasStaticRect {
		r := n.StaticRect
		return &r
	}
	if n.Rectangular != nil {
		r := n.Rectangular.Rect()
		return &r
	}
	return nil
}

// documentScroller returns the element that scrolls the document viewport.
func (js *JS) documentScroller() *nodes.Node {
	if js.Root == nil {
		return nil
	}
	if root := documentRootElement(js.Root); root != nil {
		return root
	}
	return js.Root
}

// scrollWindow scrolls the document viewport.
func (js *JS) scrollWindow(call goja.FunctionCall, relative bool) {
	n := js.documentScroller()
	if n == nil {
		return
	}
	x, y := n.ScrollLeft, n.ScrollTop
	if len(call.Arguments) == 1 && call.Argument(0) != nil && !goja.IsUndefined(call.Argument(0)) {
		opts := call.Argument(0).ToObject(js.Runtime)
		if v := opts.Get("left"); v != nil && !goja.IsUndefined(v) {
			x = int(v.ToInteger())
		}
		if v := opts.Get("top"); v != nil && !goja.IsUndefined(v) {
			y = int(v.ToInteger())
		}
	} else {
		x = int(call.Argument(0).ToInteger())
		y = int(call.Argument(1).ToInteger())
	}
	if relative {
		x += n.ScrollLeft
		y += n.ScrollTop
	}
	js.setScrollOffset(n, x, y)
}
