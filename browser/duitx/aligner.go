package duitx

import (
	"image"

	"9fans.net/go/draw"
	"github.com/mjl-/duit"
)

// TextAligner wraps a UI element (typically text) and applies horizontal alignment
// within its container based on the text-align CSS property.
// This is needed for flexbox layouts where Facebook's Yoga library doesn't support text-align.
type TextAligner struct {
	Align duit.Halign     // Horizontal alignment: HalignLeft, HalignMiddle, HalignRight
	UI    duit.UI         // The wrapped UI element (typically a Label)
	width int             // Container width for alignment calculations
}

var _ duit.UI = &TextAligner{}

func (ta *TextAligner) Layout(dui *duit.DUI, self *duit.Kid, sizeAvail image.Point, force bool) {
	// Store the available width for alignment calculation
	ta.width = sizeAvail.X

	// Create a child kid for the wrapped UI
	kid := &duit.Kid{UI: ta.UI}

	// Let the child layout itself with the available size
	ta.UI.Layout(dui, kid, sizeAvail, force)

	// Calculate horizontal offset based on alignment
	childWidth := kid.R.Dx()
	xOffset := 0

	switch ta.Align {
	case duit.HalignLeft:
		xOffset = 0
	case duit.HalignMiddle:
		xOffset = (ta.width - childWidth) / 2
	case duit.HalignRight:
		xOffset = ta.width - childWidth
	}

	// Ensure xOffset is not negative
	if xOffset < 0 {
		xOffset = 0
	}

	// Set our size to match the container width but child's height
	// The child will be positioned with xOffset when drawing
	self.R = image.Rect(0, 0, ta.width, kid.R.Dy())

	// Store the child's positioned rectangle
	kid.R = image.Rect(xOffset, 0, xOffset+childWidth, kid.R.Dy())

	// Store the kid for drawing
	if self.Kids == nil {
		self.Kids = duit.NewKids(ta.UI)
	}
	if len(self.Kids) > 0 {
		self.Kids[0].R = kid.R
	}
}

func (ta *TextAligner) Draw(dui *duit.DUI, self *duit.Kid, img *draw.Image, orig image.Point, m draw.Mouse, force bool) {
	// Draw the child at its aligned position
	if len(self.Kids) > 0 {
		kid := self.Kids[0]
		kid.UI.Draw(dui, kid, img, orig.Add(kid.R.Min), m, force)
	}
}

func (ta *TextAligner) Mouse(dui *duit.DUI, self *duit.Kid, m draw.Mouse, origM draw.Mouse, orig image.Point) (r duit.Result) {
	if len(self.Kids) > 0 {
		kid := self.Kids[0]
		return kid.UI.Mouse(dui, kid, m, origM, orig.Add(kid.R.Min))
	}
	return duit.Result{}
}

func (ta *TextAligner) Key(dui *duit.DUI, self *duit.Kid, k rune, m draw.Mouse, orig image.Point) (r duit.Result) {
	if len(self.Kids) > 0 {
		kid := self.Kids[0]
		return kid.UI.Key(dui, kid, k, m, orig.Add(kid.R.Min))
	}
	return duit.Result{}
}

func (ta *TextAligner) FirstFocus(dui *duit.DUI, self *duit.Kid) *image.Point {
	if len(self.Kids) > 0 {
		return ta.UI.FirstFocus(dui, self.Kids[0])
	}
	return nil
}

func (ta *TextAligner) Focus(dui *duit.DUI, self *duit.Kid, o duit.UI) *image.Point {
	if len(self.Kids) > 0 {
		return ta.UI.Focus(dui, self.Kids[0], o)
	}
	return nil
}

func (ta *TextAligner) Mark(self *duit.Kid, o duit.UI, forLayout bool) (marked bool) {
	if len(self.Kids) > 0 {
		return ta.UI.Mark(self.Kids[0], o, forLayout)
	}
	return false
}

func (ta *TextAligner) Print(self *duit.Kid, indent int) {
	duit.PrintUI("TextAligner", self, indent)
	if len(self.Kids) > 0 {
		ta.UI.Print(self.Kids[0], indent+1)
	}
}
