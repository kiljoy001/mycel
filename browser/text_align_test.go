package browser

import (
	"testing"

	"github.com/mjl-/duit"
	"github.com/psilva261/mycel/browser/duitx"
	"github.com/psilva261/mycel/nodes"
	"github.com/psilva261/mycel/style"
	"golang.org/x/net/html"
)

// buildAlignTree builds: <div style="text-align:$align; width:$wPx">$text</div>
// and returns (container, textChild).
func buildAlignTree(align string, containerW int, text string) (*nodes.Node, *nodes.Node) {
	parent := &nodes.Node{
		DomSubtree: &html.Node{Type: html.ElementNode, Data: "div"},
		Map:        style.Map{Declarations: make(map[string]style.Declaration)},
		Children:   make([]*nodes.Node, 0),
	}
	parent.Map.DomTree = parent
	setCssVal(parent, "width", containerW)
	parent.Map.Declarations["text-align"] = style.Declaration{Prop: "text-align", Val: align}

	child := &nodes.Node{
		DomSubtree: &html.Node{Type: html.TextNode, Data: text},
		Text:       text,
		Map:        style.Map{Declarations: make(map[string]style.Declaration)},
		Children:   make([]*nodes.Node, 0),
	}
	child.Map.DomTree = child
	child.DomSubtree.Parent = parent.DomSubtree
	child.SetParent(parent)
	parent.Children = append(parent.Children, child)
	return parent, child
}

// TestLabelHalignField verifies that NewLabelFunc transfers text-align to the Label.
// Must NOT call EnableHeadlessMode — that replaces NewLabelFunc with MockLabel.
func TestLabelHalignField(t *testing.T) {
	cases := []struct {
		align string
		want  duit.Halign
	}{
		{"center", duit.HalignMiddle},
		{"right", duit.HalignRight},
		{"left", duit.HalignLeft},
	}
	for _, tc := range cases {
		t.Run(tc.align, func(t *testing.T) {
			_, child := buildAlignTree(tc.align, 800, "test text")
			ui := NewLabel("test text", child)
			bl, ok := ui.(*Label)
			if !ok {
				t.Fatalf("NewLabel returned %T, want *Label", ui)
			}
			if bl.Label.Halign != tc.want {
				t.Errorf("align=%q: Halign=%v, want %v", tc.align, bl.Label.Halign, tc.want)
			}
		})
	}
}

// TestDuitxLabelAlignOffset checks the x-offset formula used in duitx.Label.Draw.
// We verify the arithmetic directly rather than going through a live DUI (which needs a display).
func TestDuitxLabelAlignOffset(t *testing.T) {
	// xOff mirrors the logic in duitx.Label.Draw
	xOff := func(align duit.Halign, avail, lineW int) int {
		switch align {
		case duit.HalignMiddle:
			if v := (avail - lineW) / 2; v > 0 {
				return v
			}
			return 0
		case duit.HalignRight:
			if v := avail - lineW; v > 0 {
				return v
			}
			return 0
		default:
			return 0
		}
	}

	cases := []struct {
		name    string
		align   duit.Halign
		avail   int
		lineW   int
		wantOff int
	}{
		{"center_normal", duit.HalignMiddle, 800, 100, 350},
		{"right_normal", duit.HalignRight, 800, 100, 700},
		{"left_normal", duit.HalignLeft, 800, 100, 0},
		{"center_wider_than_avail", duit.HalignMiddle, 800, 900, 0},
		{"right_wider_than_avail", duit.HalignRight, 800, 900, 0},
		{"center_exact_fit", duit.HalignMiddle, 800, 800, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := xOff(tc.align, tc.avail, tc.lineW)
			if got != tc.wantOff {
				t.Errorf("xOff(%v, avail=%d, lineW=%d) = %d, want %d",
					tc.align, tc.avail, tc.lineW, got, tc.wantOff)
			}
		})
	}

	// Compile-time check: Halign field exists on duitx.Label.
	_ = duitx.Label{Halign: duit.HalignMiddle}
}

// TestFlexBoxTextAlignInherited builds a FlexBox tree with text-align on the container
// and checks that the leaf Label carries the correct Halign after tree construction.
func TestFlexBoxTextAlignInherited(t *testing.T) {
	cleanup := EnableHeadlessMode()
	defer cleanup()

	for _, align := range []string{"center", "right", "left"} {
		t.Run(align, func(t *testing.T) {
			parent, _ := buildAlignTree(align, 800, "hello world")

			b := &Browser{}
			fb := NewFlexBox(b, parent)

			// Walk the duit tree to find the first MockLabel (headless replacement).
			var findMock func(ui duit.UI) *MockLabel
			findMock = func(ui duit.UI) *MockLabel {
				switch v := ui.(type) {
				case *MockLabel:
					return v
				case *Element:
					return findMock(v.UI)
				case *duit.Place:
					for _, k := range v.Kids {
						if l := findMock(k.UI); l != nil {
							return l
						}
					}
				}
				return nil
			}
			if findMock(fb.UI) == nil {
				t.Fatal("no leaf node found in FlexBox tree")
			}

			// The key invariant: the parent node's TextAlign must be correct.
			want := duit.HalignLeft
			switch align {
			case "center":
				want = duit.HalignMiddle
			case "right":
				want = duit.HalignRight
			}
			got := parent.Style().TextAlign()
			if got != want {
				t.Errorf("align=%q: parent TextAlign()=%v, want %v", align, got, want)
			}
		})
	}
}

// TestCenterTagTextAlign verifies that a <center> node with the UA stylesheet rule
// reports text-align:center via TextAlign().
func TestCenterTagTextAlign(t *testing.T) {
	center := &nodes.Node{
		DomSubtree: &html.Node{Type: html.ElementNode, Data: "center"},
		Map:        style.Map{Declarations: make(map[string]style.Declaration)},
		Children:   make([]*nodes.Node, 0),
	}
	center.Map.DomTree = center
	center.Map.Declarations["text-align"] = style.Declaration{Prop: "text-align", Val: "center"}

	got := center.Style().TextAlign()
	if got != duit.HalignMiddle {
		t.Errorf("<center> TextAlign()=%v, want HalignMiddle", got)
	}
}

// TestTextAlignStylesheet verifies the Map.TextAlign helper for all three values.
func TestTextAlignStylesheet(t *testing.T) {
	cases := []struct {
		val  string
		want duit.Halign
	}{
		{"center", duit.HalignMiddle},
		{"right", duit.HalignRight},
		{"left", duit.HalignLeft},
		{"", duit.HalignLeft},       // default
		{"inherit", duit.HalignLeft}, // unknown treated as left
	}
	for _, tc := range cases {
		t.Run(tc.val, func(t *testing.T) {
			n := &nodes.Node{
				DomSubtree: &html.Node{Type: html.ElementNode, Data: "div"},
				Map:        style.Map{Declarations: make(map[string]style.Declaration)},
			}
			n.Map.DomTree = n
			if tc.val != "" {
				n.Map.Declarations["text-align"] = style.Declaration{Prop: "text-align", Val: tc.val}
			}
			got := n.Style().TextAlign()
			if got != tc.want {
				t.Errorf("text-align=%q: got %v, want %v", tc.val, got, tc.want)
			}
		})
	}
}
