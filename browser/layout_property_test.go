package browser

import (
	"fmt"
	"math/rand"
	"strings"
	"testing"
	"testing/quick"

	"github.com/kjk/flex"
	"github.com/psilva261/mycel/nodes"
	"github.com/psilva261/mycel/style"
	"golang.org/x/net/html"
)

// TestFlexLayoutProperties verifies basic constraints like non-negative dimensions
// on randomly generated simple flex containers.
func TestFlexLayoutProperties(t *testing.T) {
	cleanup := EnableHeadlessMode()
	defer cleanup()

	f := func(width int, height int, padding int, childrenCount uint8) bool {
		// Constrain inputs
		width = abs(width % 2000)
		height = abs(height % 2000)
		padding = abs(padding % 100)
		count := int(childrenCount % 10)

		root := createTestNode("div", width, height)
		setCss(root, "padding", padding)
		setCss(root, "display", "flex")

		for i := 0; i < count; i++ {
			child := createTestNode("div", width/2, height/2)
			setCss(child, "flex-grow", 1)
			root.Children = append(root.Children, child)
		}

		flexRoot := Flexify(root)

		if flexRoot.LayoutGetWidth() < 0 || flexRoot.LayoutGetHeight() < 0 {
			return false
		}

		for _, child := range flexRoot.Children {
			if child.LayoutGetWidth() < 0 || child.LayoutGetHeight() < 0 {
				return false
			}
		}
		return true
	}

	if err := quick.Check(f, &quick.Config{MaxCount: 1000}); err != nil {
		t.Error(err)
	}
}

// TestFlexLayoutIdempotency verifies that generating a flex tree and calculating layout
// is deterministic. For the same input node tree, it should produce the same output dimensions.
// This also implicitly tests stability (no crashes on random trees).
func TestFlexLayoutIdempotency(t *testing.T) {
	cleanup := EnableHeadlessMode()
	defer cleanup()

	f := func(seed int64) bool {
		rnd := rand.New(rand.NewSource(seed))
		root := generateRandomTree(rnd, 0)

		// Run 1
		fn1 := Flexify(root)
		// Flexify calls CalculateLayout internally now?
		// Yes, looking at flex.go: Flexify calls CalculateLayout.

		w1 := fn1.LayoutGetWidth()
		h1 := fn1.LayoutGetHeight()

		// Run 2 (Fresh flex tree from same DOM)
		fn2 := Flexify(root)
		w2 := fn2.LayoutGetWidth()
		h2 := fn2.LayoutGetHeight()

		if w1 != w2 || h1 != h2 {
			t.Logf("Mismatch: Run1(%v, %v) != Run2(%v, %v)", w1, h1, w2, h2)
			return false
		}

		// Run 3 (Re-calculate existing tree)
		// Note: We need to know what width/height Flexify used.
		// Flexify uses:
		// w := float32(root.Map.Width()) -> fallback 1280
		// h := float32(root.Map.Height()) -> fallback 1080
		// We use the same defaults.
		cw := float32(root.Map.Width())
		if cw == 0 {
			cw = 1280
		}
		ch := float32(root.Map.Height())
		if ch == 0 {
			ch = 1080
		}

		flex.CalculateLayout(fn1, cw, ch, flex.DirectionLTR)
		w3 := fn1.LayoutGetWidth()

		if w1 != w3 {
			t.Logf("Mismatch on recalculation: %v != %v", w1, w3)
			return false
		}

		return true
	}

	if err := quick.Check(f, &quick.Config{MaxCount: 100}); err != nil {
		t.Error(err)
	}
}

// TestFlexLayoutTextMonotonicity verifies that increasing the container width
// for a text node should never result in an increase in height (it should stay same or decrease).
func TestFlexLayoutTextMonotonicity(t *testing.T) {
	cleanup := EnableHeadlessMode()
	defer cleanup()

	f := func(textLen uint8, width uint16) bool {
		// Setup
		length := int(textLen) + 1 // Ensure at least 1 char
		w1 := int(width%1000) + 10 // Min width 10
		w2 := w1 + 100             // Wider container

		text := strings.Repeat("A word ", length)

		// Case 1: Narrower
		root1 := createTestNode("div", w1, 0) // Height 0 means auto/unconstrained usually, but Flexify falls back to 1080 if root.
		// We want the node to be constrained by width.
		// Flexify sets root width to w1.

		// We add a text child
		txtNode := createTestTextNode(text)
		root1.Children = append(root1.Children, txtNode)

		fn1 := Flexify(root1)
		// Find the text node in flex tree (it's the child)
		// fn1 is root. fn1.Children[0] is text.
		if len(fn1.Children) == 0 {
			return true
		} // Should not happen
		txtH1 := fn1.Children[0].LayoutGetHeight()

		// Case 2: Wider
		root2 := createTestNode("div", w2, 0)
		txtNode2 := createTestTextNode(text)
		root2.Children = append(root2.Children, txtNode2)

		fn2 := Flexify(root2)
		txtH2 := fn2.Children[0].LayoutGetHeight()

		if txtH2 > txtH1 {
			t.Logf("Monotonicity violation: Wider width %d produced height %v, but width %d produced height %v", w2, txtH2, w1, txtH1)
			return false
		}

		return true
	}

	if err := quick.Check(f, &quick.Config{MaxCount: 100}); err != nil {
		t.Error(err)
	}
}

// Generators and Helpers

func abs(x int) int {
	if x < 0 {
		return -x
	}
	return x
}

func generateRandomTree(rnd *rand.Rand, depth int) *nodes.Node {
	// Random dimensions
	w := rnd.Intn(1000)
	h := rnd.Intn(1000)

	tag := "div"
	n := createTestNode(tag, w, h)

	// Random Flex Props
	if rnd.Intn(2) == 0 {
		setCss(n, "display", "flex")
		if rnd.Intn(2) == 0 {
			setCss(n, "flex-direction", "row")
		} else {
			setCss(n, "flex-direction", "column")
		}

		aligns := []string{"flex-start", "center", "flex-end", "stretch"}
		setCss(n, "align-items", aligns[rnd.Intn(len(aligns))])
		setCss(n, "justify-content", aligns[rnd.Intn(len(aligns))])
	} else {
		setCss(n, "display", "block")
	}

	// Random Padding/Margin
	setCss(n, "padding", rnd.Intn(50))
	setCss(n, "margin", rnd.Intn(50))

	if depth > 3 {
		return n
	}

	childCount := rnd.Intn(4)
	for i := 0; i < childCount; i++ {
		// Mixed text and elements
		if rnd.Intn(5) == 0 {
			txt := createTestTextNode("Random Text Content")
			n.Children = append(n.Children, txt)
		} else {
			child := generateRandomTree(rnd, depth+1)
			setCss(child, "flex-grow", rnd.Intn(3))
			n.Children = append(n.Children, child)
		}
	}

	return n
}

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
		setCss(n, "width", w)
	}
	if h > 0 {
		setCss(n, "height", h)
	}
	return n
}

func createTestTextNode(text string) *nodes.Node {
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

func setCss(n *nodes.Node, key string, val interface{}) {
	vStr := fmt.Sprintf("%v", val)
	// Don't add px to unitless properties
	unitless := map[string]bool{
		"flex-grow": true, "flex-shrink": true, "order": true, "z-index": true, "opacity": true, "font-weight": true,
	}
	if _, ok := val.(int); ok && !unitless[key] {
		vStr += "px"
	}
	n.Map.Declarations[key] = style.Declaration{Prop: key, Val: vStr}
}
