package browser

import (
	"fmt"
	"testing"
	"testing/quick"

	"github.com/psilva261/mycel/nodes"
	"github.com/psilva261/mycel/style"
	"golang.org/x/net/html"
)

func TestFlexLayoutProperties(t *testing.T) {
	cleanup := EnableHeadlessMode()
	defer cleanup()

	f := func(width int, height int, padding int, childrenCount uint8) bool {
		// Constrain inputs to reasonable values to avoid huge allocations
		width = width % 2000
		if width < 0 { width = -width }
		height = height % 2000
		if height < 0 { height = -height }
		padding = padding % 100
		if padding < 0 { padding = -padding }
		count := int(childrenCount % 10)

		// Create a root node
		root := createTestNode("root", width, height)
		setCss(root, "padding", padding)
		setCss(root, "display", "flex")

		// Add children
		for i := 0; i < count; i++ {
			child := createTestNode("child", width/2, height/2)
			setCss(child, "flex-grow", 1)
			root.Children = append(root.Children, child)
		}

		// Run Flexify
		// We wrap in a generic function that catches panics? 
		// Go testing handles panics as fails.
		
		flexRoot := Flexify(root)
		
		// Invariants
		w := flexRoot.LayoutGetWidth()
		h := flexRoot.LayoutGetHeight()
		
		if w < 0 || h < 0 {
			t.Logf("Negative dimensions: %v x %v", w, h)
			return false
		}
		
		// Check children
		for i := 0; i < count; i++ {
		    // find child in flex tree? 
		    // createFlexNode appends children in order.
		    // But flexRoot.Children is a slice.
		    // Warning: flexRoot.Children might verify from root.Children if display:none logic was involved, 
		    // but here we control it.
		    
		    // Accessing private children? No, I exposed public iteration in previous steps.
		    // Wait, kjk/flex Children is public slice? Yes, I used it in layout_compliance_test.
		    
		    if i < len(flexRoot.Children) {
		        childFn := flexRoot.Children[i]
		        cw := childFn.LayoutGetWidth()
		        ch := childFn.LayoutGetHeight()
		        if cw < 0 || ch < 0 {
		             t.Logf("Child negative dimensions")
		             return false
		        }
		    }
		}

		return true
	}

	if err := quick.Check(f, &quick.Config{MaxCount: 1000}); err != nil {
		t.Error(err)
	}
}

// Helpers

func createTestNode(tag string, w, h int) *nodes.Node {
	n := &nodes.Node{
		DomSubtree: &html.Node{Type: html.ElementNode, Data: tag},
		Map: style.Map{
			Declarations: make(map[string]style.Declaration),
		},
		Children: make([]*nodes.Node, 0),
	}
	n.Map.DomTree = n
	if w > 0 {
		setCss(n, "width", fmt.Sprintf("%dpx", w))
	}
	if h > 0 {
		setCss(n, "height", fmt.Sprintf("%dpx", h))
	}
	return n
}

func setCss(n *nodes.Node, key string, val interface{}) {
	vStr := fmt.Sprintf("%v", val)
	if _, ok := val.(int); ok {
		vStr += "px"
	}
	n.Map.Declarations[key] = style.Declaration{Prop: key, Val: vStr}
}
