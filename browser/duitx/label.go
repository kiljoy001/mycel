package duitx

// Original code from github.com/mjl-/duit
//
// Copyright 2018 Mechiel Lukkien mechiel@ueber.net
//
// Permission is hereby granted, free of charge, to any person obtaining a copy of this
// software and associated documentation files (the "Software"), to deal in the Software
// without restriction, including without limitation the rights to use, copy, modify, merge,
// publish, distribute, sublicense, and/or sell copies of the Software, and to permit persons
// to whom the Software is furnished to do so, subject to the following conditions:
//
// The above copyright notice and this permission notice shall be included in all copies or
// substantial portions of the Software.
//
// THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR IMPLIED,
// INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY, FITNESS FOR A
// PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE AUTHORS OR COPYRIGHT
// HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER LIABILITY, WHETHER IN AN ACTION
// OF CONTRACT, TORT OR OTHERWISE, ARISING FROM, OUT OF OR IN CONNECTION WITH THE
// SOFTWARE OR THE USE OR OTHER DEALINGS IN THE SOFTWARE.

import (
	"fmt"
	"image"
	"math"
	"strings"

	"9fans.net/go/draw"
	"github.com/mjl-/duit"
	log "github.com/psilva261/mycel/logger"
)

var (
	selectedBg *draw.Image
)

// Label draws multiline text in a single font.:
//
// Keys:
//
//	cmd-c, copy text
//	\n, like button1 click, calls the Click function
type Label struct {
	Text       string                // Text to draw
	Font       *draw.Font            `json:"-"` // For drawing text.
	Click      func() (e duit.Event) `json:"-"` // Called on button1 click.
	Selected   bool
	WhiteSpace string // "normal", "pre", "nowrap"

	orig  image.Point
	size  image.Point
	m     draw.Mouse
	lines []string
}

var _ duit.UI = &Label{}

func (ui *Label) font(dui *duit.DUI) *draw.Font {
	return dui.Font(ui.Font)
}

func (ui *Label) Layout(dui *duit.DUI, self *duit.Kid, sizeAvail image.Point, force bool) {
	debugLayout(dui, self)
	if ui.Text == "" {
		ui.size = image.ZP
		return
	}

	font := ui.font(dui)

	// Reset lines
	ui.lines = nil

	width := sizeAvail.X
	if width <= 0 {
		width = 10000 // Unlimited if unknown
	}

	if ui.WhiteSpace == "pre" {
		ui.lines = strings.Split(ui.Text, "\n")
		log.Infof("Label.Layout.pre: lines=%d, txt='%s'", len(ui.lines), ui.Text)
	} else if ui.WhiteSpace == "nowrap" {
		ui.lines = []string{ui.Text}
	} else {
		// Simple word wrap
		words := strings.Fields(ui.Text)
		if len(words) == 0 {
			ui.lines = []string{ui.Text}
		} else {
			var currentLine string
			for _, w := range words {
				if currentLine == "" {
					currentLine = w
				} else {
					// Check if adding word exceeds width
					testLine := currentLine + " " + w
					if font.StringWidth(testLine) <= width {
						currentLine = testLine
					} else {
						ui.lines = append(ui.lines, currentLine)
						currentLine = w
					}
				}
			}
			if currentLine != "" {
				ui.lines = append(ui.lines, currentLine)
			}
		}
	}

	// If wrapping failed to produce lines (e.g. empty string handled above), ensure at least one
	if len(ui.lines) == 0 {
		ui.lines = []string{ui.Text}
	}

	// Calculate size
	lh := ui.lineHeight(font)
	w := 0
	for _, l := range ui.lines {
		sw := font.StringWidth(l)
		if sw > w {
			w = sw
		}
	}

	ui.size = image.Pt(w, len(ui.lines)*lh)

	if log.Debug {
		log.Printf("duitx.Label.Layout: text='%s...', width=%d, lines=%d, ui.size=%v",
			shorten(ui.Text), width, len(ui.lines), ui.size)
	}
	self.R = rect(ui.size)
}

func shorten(s string) string {
	if len(s) > 20 {
		return s[:20]
	}
	return s
}

func (ui *Label) lineHeight(font *draw.Font) int {
	return int(math.Ceil(float64(font.Height) * 1.2))
}

func (ui *Label) Draw(dui *duit.DUI, self *duit.Kid, img *draw.Image, orig image.Point, m draw.Mouse, force bool) {
	debugDraw(dui, self)

	if selectedBg == nil {
		var err error
		selectedBg, err = dui.Display.AllocImage(image.Rect(0, 0, 10, 10), draw.ARGB32, true, 0x9acd32ff)
		if err != nil {
			panic(fmt.Errorf("%v", err))
		}
	}

	font := ui.font(dui)
	lh := ui.lineHeight(font)

	// Ensure lines are populated if Layout wasn't called (shouldn't happen in proper flow but safe fallback)
	if len(ui.lines) == 0 && ui.Text != "" {
		ui.lines = []string{ui.Text}
	}

	for i, line := range ui.lines {
		pt := orig.Add(image.Pt(0, i*lh))

		if ui.Selected {
			// log.Printf("duitx.Label.Draw: line='%s', color=%v, background=%v", line, dui.Regular.Normal.Text, selectedBg)
			img.StringBg(pt, dui.Regular.Normal.Text, image.ZP, font, line, selectedBg, image.ZP)
		} else {
			// log.Printf("duitx.Label.Draw: line='%s', color=%v", line, dui.Regular.Normal.Text)
			img.String(pt, dui.Regular.Normal.Text, image.ZP, font, line)
		}
	}
	ui.orig = orig
}

func (ui *Label) Mouse(dui *duit.DUI, self *duit.Kid, m draw.Mouse, origM draw.Mouse, orig image.Point) (r duit.Result) {
	if m.In(rect(ui.size)) && ui.m.Buttons == 0 && m.Buttons == duit.Button1 && ui.Click != nil {
		e := ui.Click()
		propagateEvent(self, &r, e)
	}
	ui.m = m
	return
}

func (ui *Label) Key(dui *duit.DUI, self *duit.Kid, k rune, m draw.Mouse, orig image.Point) (r duit.Result) {
	switch k {
	case '\n':
		if ui.Click != nil {
			e := ui.Click()
			propagateEvent(self, &r, e)
		}
	case draw.KeyCmd + 'c':
		dui.WriteSnarf([]byte(ui.Text))
		r.Consumed = true
	}
	return
}

func (ui *Label) FirstFocus(dui *duit.DUI, self *duit.Kid) *image.Point {
	return nil
}

func (ui *Label) Focus(dui *duit.DUI, self *duit.Kid, o duit.UI) *image.Point {
	if ui != o {
		return nil
	}
	return &image.ZP
}

func (ui *Label) Mark(self *duit.Kid, o duit.UI, forLayout bool) (marked bool) {
	return self.Mark(o, forLayout)
}

func (ui *Label) Print(self *duit.Kid, indent int) {
	duit.PrintUI("Label", self, indent)
}

func propagateEvent(self *duit.Kid, r *duit.Result, e duit.Event) {
	if e.NeedLayout {
		self.Layout = duit.Dirty
	}
	if e.NeedDraw {
		self.Draw = duit.Dirty
	}
	r.Consumed = e.Consumed || r.Consumed
}

func (ui *Label) Rect() draw.Rectangle {
	if ui == nil {
		return draw.Rectangle{}
	}
	return draw.Rectangle{
		ui.orig,
		ui.orig.Add(ui.size),
	}
}
