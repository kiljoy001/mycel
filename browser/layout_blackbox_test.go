package browser

import (
	"testing"
	"testing/quick"

	"github.com/psilva261/mycel/nodes"
	"github.com/psilva261/mycel/style"
	"golang.org/x/net/html"
)

// TestBlackBoxIntrinsicSizing verifies that "leaf" or "replaced" elements
// (like inputs, buttons) report intrinsic dimensions to the layout engine
// even when no CSS width/height is specified.
func TestBlackBoxIntrinsicSizing(t *testing.T) {
	cleanup := EnableHeadlessMode()
	defer cleanup()

	// TODO: Add "img", "table" once we have headless support for them
	tags := []string{"input", "button"}

	f := func(tagIdx uint8, textLen uint8) bool {
		tag := tags[int(tagIdx)%len(tags)]
		node := createBlackBoxNode(tag)
		
		// Add some content/attributes to give it size
		if tag == "input" {
			setAttrVal(node, "value", "Input Text")
		} else if tag == "button" {
			txt := createTestTextNode("Click Me")
			node.Children = append(node.Children, txt)
		}

		// Flexify should measure these nodes
		fn := Flexify(node)
		
		w := fn.LayoutGetWidth()
		h := fn.LayoutGetHeight()

		if w <= 0 || h <= 0 {
			t.Logf("Tag <%v> has no intrinsic size: %v x %v", tag, w, h)
			return false
		}
		return true
	}

	if err := quick.Check(f, &quick.Config{MaxCount: 20}); err != nil {
		t.Error(err)
	}
}

// TestTableStructure verifies that Tables are treated as opaque blocks
// (or correctly handled containers) that report dimensions.
// Currently, if Flexify recurses, it might be 0 size if 'tr'/'td' don't layout well in flex.
func TestTableIntrinsicSizing(t *testing.T) {
	cleanup := EnableHeadlessMode()
	defer cleanup()
	
	// Construct: <table><tr><td>CellContent</td></tr></table>
	table := createBlackBoxNode("table")
	tbody := createBlackBoxNode("tbody")
	tr := createBlackBoxNode("tr")
	td := createBlackBoxNode("td")
	txt := createTestTextNode("CellContent")
	
	td.Children = append(td.Children, txt)
	tr.Children = append(tr.Children, td)
	tbody.Children = append(tbody.Children, tr)
	table.Children = append(table.Children, tbody)
	
	fn := Flexify(table)
	
	w := fn.LayoutGetWidth()
	h := fn.LayoutGetHeight()
	
	if w <= 0 || h <= 0 {
		t.Errorf("Table has no intrinsic size: %v x %v", w, h)
	}
}

// Helpers

func createBlackBoxNode(tag string) *nodes.Node {
	n := &nodes.Node{
		DomSubtree: &html.Node{
			Type: html.ElementNode, 
			Data: tag,
			Attr: []html.Attribute{},
		},
		Map: style.Map{
			Declarations: make(map[string]style.Declaration),
		},
		Children: make([]*nodes.Node, 0),
	}
	n.Map.DomTree = n
	return n
}

func setAttrVal(n *nodes.Node, key, val string) {
	n.DomSubtree.Attr = append(n.DomSubtree.Attr, html.Attribute{Key: key, Val: val})
}
