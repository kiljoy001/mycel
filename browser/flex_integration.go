package browser

import (
	"image"
	"sort"

	"9fans.net/go/draw"
	"github.com/kjk/flex"
	"github.com/mjl-/duit"
	"github.com/psilva261/mycel/browser/duitx"
	log "github.com/psilva261/mycel/logger"
	"github.com/psilva261/mycel/nodes"
	"golang.org/x/net/html"
)

type FlexBox struct {
	Browser *Browser
	Root    *nodes.Node
	Flex    *flex.Node
	UI      duit.UI
}

var _ duit.UI = &FlexBox{}

func NewFlexBox(b *Browser, root *nodes.Node) *FlexBox {
	fb := &FlexBox{
		Browser: b,
		Root:    root,
	}
	// 1. Create Flex Tree
	fb.Flex = Flexify(root)

	// 2. Create Duit Tree (mapped to Flex Tree)
	fb.UI = fb.flexToUI(fb.Flex)

	return fb
}

func (fb *FlexBox) Layout(dui *duit.DUI, self *duit.Kid, sizeAvail image.Point, force bool) {
	// 1. Calculate Layout
	// Flexbox needs explicit width/height or it calculates based on children.
	// We pass the available size as constraints.
	w := float32(sizeAvail.X)
	h := float32(sizeAvail.Y)

	// If sizeAvail is infinite (e.g. inside a scroll with no limits), we might need logic.
	// But usually Scroll passes viewport size? No, Scroll passes infinite Y.
	// Flexbox needs a width at least.

	if w > 20000 {
		w = 1280
	} // Fallback
	// ALWAYS set height to Undefined to allow content to grow and trigger scrolling.
	// We want the natural height of the content, not constrained by the viewport.
	h = float32(flex.Undefined)

	flex.CalculateLayout(fb.Flex, w, h, flex.DirectionLTR)

	// 2. Propagate Layout to Children (via the Place)
	fb.UI.Layout(dui, self, sizeAvail, force)

	// 3. Set our own size based on flex root
	self.R = image.Rect(0, 0, int(fb.Flex.LayoutGetWidth()), int(fb.Flex.LayoutGetHeight()))
}

func (fb *FlexBox) Draw(dui *duit.DUI, self *duit.Kid, img *draw.Image, orig image.Point, m draw.Mouse, force bool) {
	fb.UI.Draw(dui, self, img, orig, m, force)
}

func (fb *FlexBox) Mouse(dui *duit.DUI, self *duit.Kid, m draw.Mouse, origM draw.Mouse, orig image.Point) (r duit.Result) {
	return fb.UI.Mouse(dui, self, m, origM, orig)
}

func (fb *FlexBox) Key(dui *duit.DUI, self *duit.Kid, k rune, m draw.Mouse, orig image.Point) (r duit.Result) {
	return fb.UI.Key(dui, self, k, m, orig)
}

func (fb *FlexBox) FirstFocus(dui *duit.DUI, self *duit.Kid) *image.Point {
	return fb.UI.FirstFocus(dui, self)
}

func (fb *FlexBox) Focus(dui *duit.DUI, self *duit.Kid, o duit.UI) *image.Point {
	return fb.UI.Focus(dui, self, o)
}

func (fb *FlexBox) Mark(self *duit.Kid, o duit.UI, forLayout bool) (marked bool) {
	return fb.UI.Mark(self, o, forLayout)
}

func (fb *FlexBox) Print(self *duit.Kid, indent int) {
	duit.PrintUI("FlexBox", self, indent)
	// fb.UI.Print(self, indent+1)
}

func (fb *FlexBox) flexToUI(fn *flex.Node) duit.UI {
	n, ok := fn.Context.(*nodes.Node)
	if !ok {
		// Should not happen if created via Flexify
		return &duit.Label{Text: "Error: No Context"}
	}

	// Leaf Nodes (Text, Image, Input...)
	// We use the existing logic (NodeToBox) but we need to ensure it doesn't recurse
	// if we want Flex to handle children.
	// However, NodeToBox DOES recurse.
	// For now, we manually handle containers.

	if len(fn.Children) > 0 {
		// It's a container. Use duit.Place.
		type kidWithFn struct {
			ui duit.UI
			fn *flex.Node
		}
		kidsWithFns := make([]kidWithFn, len(fn.Children))
		for i, childFn := range fn.Children {
			kidsWithFns[i] = kidWithFn{
				ui: fb.flexToUI(childFn),
				fn: childFn,
			}
		}

		// Sort by z-index
		sort.SliceStable(kidsWithFns, func(i, j int) bool {
			zi := 0
			zj := 0
			if ni, ok := kidsWithFns[i].fn.Context.(*nodes.Node); ok {
				zi, _ = ni.Style().ZIndex()
			}
			if nj, ok := kidsWithFns[j].fn.Context.(*nodes.Node); ok {
				zj, _ = nj.Style().ZIndex()
			}
			return zi < zj
		})

		kids := make([]duit.UI, len(kidsWithFns))
		sortedFns := make([]*flex.Node, len(kidsWithFns))
		for i, kwf := range kidsWithFns {
			kids[i] = kwf.ui
			sortedFns[i] = kwf.fn
		}

		pl := &duit.Place{
			Kids: duit.NewKids(kids...),
		}

		// Map background color if any
		if bg, err := n.BoxBackground(); err == nil && bg != nil {
			pl.Background = bg
		}

		// The Layout function for the Place.
		// It maps the flex calculated positions to the duit kids.
		pl.Place = func(self *duit.Kid, sizeAvail image.Point) {
			// Apply text-align to container's children
			align := n.Style().TextAlign()
			containerWidth := int(fn.LayoutGetWidth())

			for i, kid := range pl.Kids {
				childFn := sortedFns[i]

				x := int(childFn.LayoutGetLeft())
				y := int(childFn.LayoutGetTop())
				w := int(childFn.LayoutGetWidth())
				h := int(childFn.LayoutGetHeight())

				// Layout the child with its fixed size
				kid.UI.Layout(dui, kid, image.Pt(w, h), true)

				// Apply text-align offset if container has text-align set
				if align != duit.HalignLeft && containerWidth > w {
					switch align {
					case duit.HalignMiddle:
						x += (containerWidth - w) / 2
					case duit.HalignRight:
						x += containerWidth - w
					}
				}

				// Position it
				// Note: duit.Place coordinates are relative to the Place's origin.
				kid.R = image.Rect(x, y, x+w, y+h)
			}
		}

		// Wrap in Element manually to avoid double-boxing
		el := &Element{
			b:  fb.Browser,
			UI: pl,
			n:  n,
		}
		n.Rectangular = el
		return el
	}

	// It's a leaf (or empty container).
	// We delegate to a simplified NodeToBox logic.
	// If it's text, NewLabel.
	// If it's img, NewImage.

	// We can try calling NodeToBox. Since it has no children (len=0),
	// InnerNodesToBox (if called) will return nil or empty.
	// Warning: NodeToBox checks n.Children via CBItems.
	// flex.Node children match n.Children usually.

	ui := NodeToBox(0, fb.Browser, n)
	if ui == nil {
		// Empty div or invisible
		return &duit.Label{}
	}

	// Apply text-align wrapper if needed
	// Check if the parent node has text-align set
	if parentNode := n.ParentNode(); parentNode != nil {
		align := parentNode.Style().TextAlign()
		// Only wrap if alignment is not default (left) and this is inline/text content
		if align != duit.HalignLeft && (n.Type() == html.TextNode || n.Style().Display() == "inline") {
			log.Printf("TextAligner: wrapping node type=%v display=%v align=%v text=%q",
				n.Type(), n.Style().Display(), align, n.Data())
			return &duitx.TextAligner{
				Align: align,
				UI:    ui,
			}
		}
	}

	return ui
}
