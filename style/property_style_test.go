package style

import (
	"fmt"
	"strings"
	"testing"
	"testing/quick"

	"golang.org/x/net/html"
)

func boxLonghands(parts []string) (top, right, bottom, left string) {
	switch len(parts) {
	case 1:
		top, right, bottom, left = parts[0], parts[0], parts[0], parts[0]
	case 2:
		top, right, bottom, left = parts[0], parts[1], parts[0], parts[1]
	case 3:
		top, right, bottom, left = parts[0], parts[1], parts[2], parts[1]
	case 4:
		top, right, bottom, left = parts[0], parts[1], parts[2], parts[3]
	}
	return
}

func declsToMap(decls []Declaration) map[string]string {
	m := make(map[string]string, len(decls))
	for _, d := range decls {
		m[d.Prop] = d.Val
	}
	return m
}

func TestPropertyExpandMarginAndPaddingShorthand(t *testing.T) {
	cfg := &quick.Config{MaxCount: 200}
	prop := func(raw [4]uint16, n uint8) bool {
		l := int(n%4) + 1
		parts := make([]string, l)
		for i := 0; i < l; i++ {
			parts[i] = fmt.Sprintf("%dpx", int(raw[i]%400)+1)
		}
		val := strings.Join(parts, " ")
		top, right, bottom, left := boxLonghands(parts)

		margin := declsToMap(ExpandShorthand(Declaration{Prop: "margin", Val: val}))
		if margin["margin-top"] != top || margin["margin-right"] != right || margin["margin-bottom"] != bottom || margin["margin-left"] != left {
			return false
		}

		padding := declsToMap(ExpandShorthand(Declaration{Prop: "padding", Val: val}))
		if padding["padding-top"] != top || padding["padding-right"] != right || padding["padding-bottom"] != bottom || padding["padding-left"] != left {
			return false
		}
		return true
	}

	if err := quick.Check(prop, cfg); err != nil {
		t.Fatalf("property check failed: %v", err)
	}
}

func TestPropertyBorderBoxWidthHeightFormula(t *testing.T) {
	cfg := &quick.Config{MaxCount: 200}
	prop := func(w0, h0, p0, b0 uint16) bool {
		w := int(w0%1200) + 1
		h := int(h0%1200) + 1
		p := int(p0 % 200)
		b := int(b0 % 100)

		n := &html.Node{
			Type: html.ElementNode,
			Data: "div",
			Attr: []html.Attribute{
				{Key: "style", Val: fmt.Sprintf("width:%dpx;height:%dpx;padding:%dpx;border:%dpx solid black;box-sizing:border-box;", w, h, p, b)},
			},
		}
		cs := NewMap(n)
		expW := w - 2*p - 2*b
		if expW < 0 {
			expW = 0
		}
		expH := h - 2*p - 2*b
		if expH < 0 {
			expH = 0
		}
		if cs.Width() != expW || cs.Height() != expH {
			return false
		}

		n2 := &html.Node{
			Type: html.ElementNode,
			Data: "div",
			Attr: []html.Attribute{
				{Key: "style", Val: fmt.Sprintf("width:%dpx;height:%dpx;padding:%dpx;border:%dpx solid black;box-sizing:content-box;", w, h, p, b)},
			},
		}
		cs2 := NewMap(n2)
		return cs2.Width() == w && cs2.Height() == h
	}

	if err := quick.Check(prop, cfg); err != nil {
		t.Fatalf("property check failed: %v", err)
	}
}

func TestPropertyExpandBackgroundLayers(t *testing.T) {
	cfg := &quick.Config{MaxCount: 150}
	palette := []string{"red", "#00ff00", "rgb(1,2,3)", "hsl(120,50%,40%)"}

	prop := func(id [3]uint8, withColor bool) bool {
		layers := int(id[0]%3) + 1
		imgs := make([]string, 0, layers)
		layerVals := make([]string, 0, layers)
		for i := 0; i < layers; i++ {
			img := fmt.Sprintf(`url("img %d-%d.png")`, i, int(id[(i+1)%3]))
			imgs = append(imgs, img)
			layerVals = append(layerVals, img)
		}
		if withColor {
			color := palette[int(id[2])%len(palette)]
			layerVals[len(layerVals)-1] = layerVals[len(layerVals)-1] + " " + color
		}
		val := strings.Join(layerVals, ", ")
		got := declsToMap(ExpandShorthand(Declaration{Prop: "background", Val: val}))

		if got["background-image"] != strings.Join(imgs, ", ") {
			return false
		}
		if withColor {
			expColor := palette[int(id[2])%len(palette)]
			return got["background-color"] == expColor
		}
		_, hasColor := got["background-color"]
		return !hasColor
	}

	if err := quick.Check(prop, cfg); err != nil {
		t.Fatalf("property check failed: %v", err)
	}
}

func TestPropertyExpandGapShorthand(t *testing.T) {
	cfg := &quick.Config{MaxCount: 200}
	prop := func(a, b uint16, two bool) bool {
		row := fmt.Sprintf("%dpx", int(a%400)+1)
		col := fmt.Sprintf("%dpx", int(b%400)+1)
		val := row
		expCol := row
		if two {
			val += " " + col
			expCol = col
		}
		got := declsToMap(expandGapShorthand(Declaration{Prop: "gap", Val: val}))
		return got["row-gap"] == row && got["column-gap"] == expCol
	}

	if err := quick.Check(prop, cfg); err != nil {
		t.Fatalf("property check failed: %v", err)
	}
}

func TestPropertyExpandBorderShorthandUniformAcrossSides(t *testing.T) {
	styles := []string{"solid", "dashed", "dotted", "double"}
	colors := []string{"red", "#00ff00", "rgb(1,2,3)", "hsl(120,50%,40%)"}

	cfg := &quick.Config{MaxCount: 220}
	prop := func(w uint16, styleSeed, colorSeed, order uint8) bool {
		width := fmt.Sprintf("%dpx", int(w%40)+1)
		st := styles[int(styleSeed)%len(styles)]
		col := colors[int(colorSeed)%len(colors)]
		parts := []string{width, st, col}

		if order&1 == 1 {
			parts[0], parts[1] = parts[1], parts[0]
		}
		if order&2 == 2 {
			parts[1], parts[2] = parts[2], parts[1]
		}

		got := declsToMap(expandBorderShorthand(Declaration{
			Prop: "border",
			Val:  strings.Join(parts, " "),
		}))
		for _, side := range []string{"top", "right", "bottom", "left"} {
			if got["border-"+side+"-width"] != width {
				return false
			}
			if got["border-"+side+"-style"] != st {
				return false
			}
			if got["border-"+side+"-color"] != col {
				return false
			}
		}
		return true
	}

	if err := quick.Check(prop, cfg); err != nil {
		t.Fatalf("property check failed: %v", err)
	}
}

func TestPropertyExpandOutlineShorthandTriplet(t *testing.T) {
	styles := []string{"solid", "dashed", "dotted"}
	colors := []string{"blue", "#112233", "rgb(7,8,9)"}

	cfg := &quick.Config{MaxCount: 220}
	prop := func(w uint16, styleSeed, colorSeed uint8) bool {
		width := fmt.Sprintf("%dpx", int(w%20)+1)
		st := styles[int(styleSeed)%len(styles)]
		col := colors[int(colorSeed)%len(colors)]
		got := declsToMap(expandOutlineShorthand(Declaration{
			Prop: "outline",
			Val:  width + " " + st + " " + col,
		}))
		return got["outline-width"] == width &&
			got["outline-style"] == st &&
			got["outline-color"] == col
	}

	if err := quick.Check(prop, cfg); err != nil {
		t.Fatalf("property check failed: %v", err)
	}
}

func TestPropertyCalcAddZeroIdentity(t *testing.T) {
	cfg := &quick.Config{MaxCount: 250}
	prop := func(x uint16) bool {
		want := float64(int(x % 2000))
		v, unit, err := ParseLength(nil, fmt.Sprintf("calc(%dpx + 0px)", int(want)))
		if err != nil {
			return false
		}
		return unit == "px" && v == want
	}

	if err := quick.Check(prop, cfg); err != nil {
		t.Fatalf("property check failed: %v", err)
	}
}
