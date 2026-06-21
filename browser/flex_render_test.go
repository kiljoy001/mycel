package browser

import (
	"fmt"
	"image"
	"testing"

	"github.com/mjl-/duit"
	"github.com/psilva261/mycel/nodes"
	"github.com/psilva261/mycel/style"
	"golang.org/x/net/html"
)

func TestFlexRenderIntegration(t *testing.T) {
	cleanup := EnableHeadlessMode()
	defer cleanup()

	// 1. Create a simple tree: Div -> [Text]
	root := createRenderTestNode("div", 100, 100)
	txt := createRenderTestTextNode("Hello World")
	root.Children = append(root.Children, txt)

	// 2. Create FlexBox
	b := &Browser{}
	fb := NewFlexBox(b, root)

	// 3. Trigger Layout
	// We need a dummy kid to hold the result
	kid := &duit.Kid{UI: fb}
	avail := image.Pt(800, 600)
	
	// Ensure we don't panic — set the global dui so Place closures don't get nil.
	dummyDui := &duit.DUI{}
	dui = dummyDui
	fb.Layout(dummyDui, kid, avail, true)

	// 4. Verify Dimensions
	// Root should be 100x100
	if kid.R.Dx() != 100 || kid.R.Dy() != 100 {
		t.Errorf("FlexBox root dim mismatch: got %v, want 100x100", kid.R.Size())
	}

	// 5. Verify Internal Duit Structure
	// fb.UI should be an Element wrapping a Place
	el, ok := fb.UI.(*Element)
	if !ok {
		t.Fatalf("Root UI is not *Element, got %T", fb.UI)
	}
	
	place, ok := el.UI.(*duit.Place)
	if !ok {
		t.Fatalf("Root Element UI is not *duit.Place, got %T", el.UI)
	}
	
	// With the webrender-style IFC, the text node is wrapped in a line box
	// (anonymous Place). The Place should have at least 1 kid.
	if len(place.Kids) == 0 {
		t.Fatalf("Expected at least 1 kid in place, got 0")
	}
}

// Helpers specific to this test file to avoid import cycles or sharing issues
func createRenderTestNode(tag string, w, h int) *nodes.Node {
	n := &nodes.Node{
		DomSubtree: &html.Node{Type: html.ElementNode, Data: tag},
		Map: style.Map{
			Declarations: make(map[string]style.Declaration),
		},
		Children: make([]*nodes.Node, 0),
	}
	n.Map.DomTree = n
	if w > 0 {
		setCssVal(n, "width", w)
	}
	if h > 0 {
		setCssVal(n, "height", h)
	}
	return n
}

func createRenderTestTextNode(text string) *nodes.Node {
	n := &nodes.Node{
		DomSubtree: &html.Node{Type: html.TextNode, Data: text},
		Text:       text,
		Map: style.Map{
			Declarations: make(map[string]style.Declaration),
		},
		Children: make([]*nodes.Node, 0),
	}
	n.Map.DomTree = n
	return n
}

func setCssVal(n *nodes.Node, key string, val interface{}) {
	vStr := fmt.Sprintf("%v", val)
	if _, ok := val.(int); ok {
		vStr += "px"
	}
	n.Map.Declarations[key] = style.Declaration{Prop: key, Val: vStr}
}