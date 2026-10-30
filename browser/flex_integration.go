package browser

import (
	"image"
	"strings"

	"9fans.net/go/draw"
	"github.com/kjk/flex"
	"github.com/mjl-/duit"
	"github.com/psilva261/mycel/nodes"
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
		// Anonymous container (e.g. inline run wrapper from ctxMixed).
		// No DOM node — just lay out children inside a Place.
		if len(fn.Children) == 0 {
			return &duit.Label{}
		}
		pl := &duit.Place{Kids: duit.NewKids()}
		sortedFns := make([]*flex.Node, 0, len(fn.Children))
		for _, childFn := range fn.Children {
			ui := fb.flexToUI(childFn)
			pl.Kids = append(pl.Kids, &duit.Kid{UI: ui})
			sortedFns = append(sortedFns, childFn)
		}
		pl.Place = func(self *duit.Kid, sizeAvail image.Point) {
			for i, kid := range pl.Kids {
				if kid.UI == nil {
					continue
				}
				childFn := sortedFns[i]
				x := int(childFn.LayoutGetLeft())
				y := int(childFn.LayoutGetTop())
				w := int(childFn.LayoutGetWidth())
				h := int(childFn.LayoutGetHeight())
				kid.UI.Layout(dui, kid, image.Pt(w, h), true)
				kid.R = image.Rect(x, y, x+w, y+h)
			}
		}
		return pl
	}

	// Tables use the dedicated table/grid renderer rather than the flex
	// children path. This keeps table rows and columns intact.
	if strings.EqualFold(n.Data(), "table") {
		if ui := NodeToBox(0, fb.Browser, n); ui != nil {
			return ui
		}
	}

	// Leaf Nodes (Text, Image, Input...)
	// We use the existing logic (NodeToBox) but we need to ensure it doesn't recurse
	// if we want Flex to handle children.
	// However, NodeToBox DOES recurse.
	// For now, we manually handle containers.

	if len(fn.Children) > 0 {
		// It's a container. Use duit.Place.
		// Preserve original Yoga child order — do NOT sort by z-index here.
		// Yoga has already computed positions based on flex layout order.
		// Sorting afterwards scrambles which position goes with which element.
		// z-index affects paint order (handled by duit draw order), not layout position.
		kids := make([]duit.UI, len(fn.Children))
		sortedFns := make([]*flex.Node, len(fn.Children))
		for i, childFn := range fn.Children {
			kids[i] = fb.flexToUI(childFn)
			sortedFns[i] = childFn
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
		isRow := fn.Style.FlexDirection == flex.FlexDirectionRow ||
			fn.Style.FlexDirection == flex.FlexDirectionRowReverse
		pl.Place = func(self *duit.Kid, sizeAvail image.Point) {
			// For row containers: Yoga already applied justify-content (mapped from
			// text-align), so use Yoga's computed positions directly.
			// For column containers: apply manual text-align centering for block
			// children that have intrinsic width smaller than the container.
			align := n.Style().TextAlign()
			containerWidth := int(fn.LayoutGetWidth())

			for i, kid := range pl.Kids {
				if kid.UI == nil {
					continue
				}
				childFn := sortedFns[i]

				x := int(childFn.LayoutGetLeft())
				y := int(childFn.LayoutGetTop())
				w := int(childFn.LayoutGetWidth())
				h := int(childFn.LayoutGetHeight())

				// Layout the child with its flex-allocated size.
				kid.UI.Layout(dui, kid, image.Pt(w, h), true)

				// Manual centering only for column containers — row containers
				// use Yoga's justify-content for horizontal positioning.
				if !isRow && align != duit.HalignLeft {
					contentW := flexContentWidth(childFn)
					if contentW <= 0 || contentW >= containerWidth {
						contentW = w
					}

					if containerWidth > contentW {
						switch align {
						case duit.HalignMiddle:
							x = (containerWidth - contentW) / 2
						case duit.HalignRight:
							x = containerWidth - contentW
						}
						kid.R = image.Rect(x, y, x+contentW, y+h)
						continue
					}
				}

				// Position it using Yoga's computed coordinates.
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
		// Wire up link navigation for anchor elements.
		if n.Data() == "a" {
			el.makeLink(n.Attr("href"))
		}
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

	return ui
}

// flexContentWidth returns the actual used width of a flex node's content by
// walking to leaf nodes (nodes with measure functions = text/inputs) and
// finding the rightmost edge. This gives the true content width, ignoring
// stretch that expands containers to container width.
func flexContentWidth(fn *flex.Node) int {
	// Leaf with measure function: this is the intrinsic size
	if fn.Measure != nil {
		return int(fn.LayoutGetWidth())
	}
	if len(fn.Children) == 0 {
		return int(fn.LayoutGetWidth())
	}
	maxRight := 0
	for _, child := range fn.Children {
		right := int(child.LayoutGetLeft()) + flexContentWidth(child)
		if right > maxRight {
			maxRight = right
		}
	}
	return maxRight
}
