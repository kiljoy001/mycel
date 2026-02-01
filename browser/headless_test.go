package browser

import (
	"image"

	"9fans.net/go/draw"
	"github.com/mjl-/duit"
	"github.com/psilva261/mycel/nodes"
)

// EnableHeadlessMode swaps the Label factory with a mock implementation.
// It returns a cleanup function to restore the original factory.
func EnableHeadlessMode() func() {
	original := NewLabelFunc
	NewLabelFunc = func(t string, n *nodes.Node) duit.UI {
		return &MockLabel{Text: t}
	}
	return func() {
		NewLabelFunc = original
	}
}

// MockLabel is a text label that does NOT require a window system.
// It calculates size based on simple character count.
type MockLabel struct {
	Text string
}

func (m *MockLabel) Draw(dui *duit.DUI, self *duit.Kid, img *draw.Image, orig image.Point, mouse draw.Mouse, force bool) {
	// No-op in headless mode
}

func (m *MockLabel) Layout(dui *duit.DUI, self *duit.Kid, sizeAvail image.Point, force bool) {
	// Mock metric: 10px width per char, 20px height
	w := len(m.Text) * 10
	h := 20
	self.R = image.Rect(0, 0, w, h)
}

func (m *MockLabel) Mouse(dui *duit.DUI, self *duit.Kid, mouse draw.Mouse, origM draw.Mouse, orig image.Point) (r duit.Result) {
	return
}

func (m *MockLabel) Key(dui *duit.DUI, self *duit.Kid, k rune, mouse draw.Mouse, orig image.Point) (r duit.Result) {
	return
}

func (m *MockLabel) FirstFocus(dui *duit.DUI, self *duit.Kid) *image.Point {
	return nil
}

func (m *MockLabel) Focus(dui *duit.DUI, self *duit.Kid, o duit.UI) *image.Point {
	return nil
}

func (m *MockLabel) Mark(self *duit.Kid, o duit.UI, forLayout bool) (marked bool) {
	return false
}

func (m *MockLabel) Print(self *duit.Kid, indent int) {
	// No-op
}
