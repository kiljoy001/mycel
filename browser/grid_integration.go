package browser

import (
	"image"
	"sort"

	"9fans.net/go/draw"
	"github.com/kjk/flex"
	"github.com/mjl-/duit"
	"github.com/psilva261/mycel/nodes"
)

// GridBox implements duit.UI for CSS Grid layout
type GridBox struct {
	Browser *Browser
	Root    *nodes.Node
	Grid    *GridLayout
	UI      duit.UI
}

var _ duit.UI = &GridBox{}

// NewGridBox creates a new GridBox from a nodes.Node tree
func NewGridBox(b *Browser, root *nodes.Node) *GridBox {
	gb := &GridBox{
		Browser: b,
		Root:    root,
	}

	// Get container size from style or use default
	w := float64(root.Style().Width())
	if w == 0 {
		w = 1280 // Default width
	}
	h := float64(root.Style().Height())
	if h == 0 {
		h = 1080 // Default height
	}

	// Create grid layout
	gb.Grid = CalculateGridLayout(Gridify(root), w, h)

	// Create duit tree
	gb.UI = gb.gridToUI()

	return gb
}

func (gb *GridBox) Layout(dui *duit.DUI, self *duit.Kid, sizeAvail image.Point, force bool) {
	if gb.Grid == nil {
		return
	}

	// Recalculate grid layout with new size
	w := float64(sizeAvail.X)
	h := float64(sizeAvail.Y)

	if w > 20000 {
		w = 1280
	}
	if h > 20000 || h <= 0 {
		h = float64(flex.Undefined)
	}

	gb.Grid = CalculateGridLayout(Gridify(gb.Root), w, h)

	// Layout children
	gb.UI.Layout(dui, self, sizeAvail, force)

	// Set our own size
	if gb.Grid != nil && len(gb.Grid.ColSizes) > 0 && len(gb.Grid.RowSizes) > 0 {
		totalW := 0.0
		for _, cw := range gb.Grid.ColSizes {
			totalW += cw
		}
		totalH := 0.0
		for _, rh := range gb.Grid.RowSizes {
			totalH += rh
		}
		// Add gaps
		if len(gb.Grid.ColSizes) > 1 {
			totalW += gb.Grid.Container.GapCol * float64(len(gb.Grid.ColSizes)-1)
		}
		if len(gb.Grid.RowSizes) > 1 {
			totalH += gb.Grid.Container.GapRow * float64(len(gb.Grid.RowSizes)-1)
		}
		self.R = image.Rect(0, 0, int(totalW), int(totalH))
	}
}

func (gb *GridBox) Draw(dui *duit.DUI, self *duit.Kid, img *draw.Image, orig image.Point, m draw.Mouse, force bool) {
	gb.UI.Draw(dui, self, img, orig, m, force)
}

func (gb *GridBox) Mouse(dui *duit.DUI, self *duit.Kid, m draw.Mouse, origM draw.Mouse, orig image.Point) (r duit.Result) {
	return gb.UI.Mouse(dui, self, m, origM, orig)
}

func (gb *GridBox) Key(dui *duit.DUI, self *duit.Kid, k rune, m draw.Mouse, orig image.Point) (r duit.Result) {
	return gb.UI.Key(dui, self, k, m, orig)
}

func (gb *GridBox) FirstFocus(dui *duit.DUI, self *duit.Kid) *image.Point {
	return gb.UI.FirstFocus(dui, self)
}

func (gb *GridBox) Focus(dui *duit.DUI, self *duit.Kid, o duit.UI) *image.Point {
	return gb.UI.Focus(dui, self, o)
}

func (gb *GridBox) Mark(self *duit.Kid, o duit.UI, forLayout bool) (marked bool) {
	return gb.UI.Mark(self, o, forLayout)
}

func (gb *GridBox) Print(self *duit.Kid, indent int) {
	duit.PrintUI("GridBox", self, indent)
}

func (gb *GridBox) gridToUI() duit.UI {
	if gb.Grid == nil || gb.Grid.Container == nil {
		return &duit.Label{}
	}

	// Create kids for each grid item
	type kidWithLayout struct {
		ui    duit.UI
		x, y  int
		w, h  int
		zIdx  int
		node  *nodes.Node
	}

	kidsWithLayout := make([]kidWithLayout, 0, len(gb.Grid.Items))

	for _, itemLayout := range gb.Grid.Items {
		if itemLayout == nil || itemLayout.Item == nil || itemLayout.Item.Node == nil {
			continue
		}

		n := itemLayout.Item.Node

		// Convert grid item to UI
		ui := NodeToBox(0, gb.Browser, n)
		if ui == nil {
			continue
		}

		// Get z-index
		zIdx, _ := n.Style().ZIndex()

		kidsWithLayout = append(kidsWithLayout, kidWithLayout{
			ui:   ui,
			x:    int(itemLayout.X),
			y:    int(itemLayout.Y),
			w:    int(itemLayout.Width),
			h:    int(itemLayout.Height),
			zIdx: zIdx,
			node: n,
		})
	}

	// Sort by z-index
	sort.SliceStable(kidsWithLayout, func(i, j int) bool {
		return kidsWithLayout[i].zIdx < kidsWithLayout[j].zIdx
	})

	kids := make([]duit.UI, len(kidsWithLayout))
	for i, kwl := range kidsWithLayout {
		kids[i] = kwl.ui
	}

	pl := &duit.Place{
		Kids: duit.NewKids(kids...),
	}

	// Map background color if any
	if bg, err := gb.Root.BoxBackground(); err == nil && bg != nil {
		pl.Background = bg
	}

	// Store layouts for Place function
	layouts := kidsWithLayout

	pl.Place = func(self *duit.Kid, sizeAvail image.Point) {
		for i, kid := range pl.Kids {
			if i >= len(layouts) {
				continue
			}
			layout := layouts[i]

			x := layout.x
			y := layout.y
			w := layout.w
			h := layout.h

			// Ensure minimum size
			if w < 1 {
				w = 1
			}
			if h < 1 {
				h = 1
			}

			// Layout the child with its calculated size
			kid.UI.Layout(nil, kid, image.Pt(w, h), true)

			// Position it
			kid.R = image.Rect(x, y, x+w, y+h)
		}
	}

	// Wrap in Element
	el := &Element{
		b:  gb.Browser,
		UI: pl,
		n:  gb.Root,
	}
	gb.Root.Rectangular = el

	return el
}