package browser

import (
	"image"
	"strings"

	"9fans.net/go/draw"
	"github.com/mjl-/duit"
	"github.com/psilva261/mycel/nodes"
)

// EnableHeadlessMode swaps the Label factory with a mock implementation.
// It returns a cleanup function to restore the original factory.
// headlessMode records whether geometry should use the harness text metrics.
var headlessMode bool

func EnableHeadlessMode() func() {
	headlessMode = true
	original := NewLabelFunc
	NewLabelFunc = func(t string, n *nodes.Node) duit.UI {
		return &MockLabel{
			Text:       t,
			WhiteSpace: n.Style().WhiteSpace(),
		}
	}
	return func() {
		NewLabelFunc = original
		headlessMode = false
	}
}

// MockLabel is a text label that does NOT require a window system.
// It calculates size based on simple character count.
type MockLabel struct {
	Text       string
	WhiteSpace string
}

func (m *MockLabel) Draw(dui *duit.DUI, self *duit.Kid, img *draw.Image, orig image.Point, mouse draw.Mouse, force bool) {
	// No-op in headless mode
}

func (m *MockLabel) Layout(dui *duit.DUI, self *duit.Kid, sizeAvail image.Point, force bool) {
	// Mock metric: 10px width per char, 20px height
	w := 0
	h := 0
	if m.WhiteSpace == "pre" {
		lines := strings.Split(m.Text, "\n")
		h = len(lines) * 20
		for _, l := range lines {
			lw := len(l) * 10
			if lw > w {
				w = lw
			}
		}
	} else if m.WhiteSpace == "nowrap" {
		w = len(m.Text) * 10
		h = 20
	} else {
		// Simple simulated wrap
		words := strings.Fields(m.Text)
		if len(words) == 0 {
			w = 0
			h = 20
		} else {
			limit := sizeAvail.X / 10
			if limit <= 0 {
				limit = 1
			}
			curLineW := 0
			lines := 1
			maxW := 0
			for _, word := range words {
				ww := len(word)
				if curLineW+ww+1 > limit && curLineW > 0 {
					lines++
					curLineW = ww
				} else {
					if curLineW > 0 {
						curLineW++
					}
					curLineW += ww
				}
				if curLineW*10 > maxW {
					maxW = curLineW * 10
				}
			}
			w = maxW
			h = lines * 20
		}
	}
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
