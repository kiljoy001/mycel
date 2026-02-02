package browser

import (
	"strings"
	"testing"
	"testing/quick"

	"github.com/kjk/flex"
)

// TestFlexCorrectness verifies specific behavioral contracts of the Flexbox engine.
// These tests go beyond checking for crashes or zero-sizing and verify that the layout
// behaves *logically* according to Flexbox rules.

func TestFlexCorrectness(t *testing.T) {
	cleanup := EnableHeadlessMode()
	defer cleanup()

	// 1. Flex-Grow Contract:
	// "In a single-line row, if item A has flex-grow 2 and item B has flex-grow 1,
	// A should receive twice as much *extra* space as B."
	t.Run("FlexGrowProportion", func(t *testing.T) {
		f := func(availableWidth uint16) bool {
			// Setup: Container W=1000, Child A (grow 2), Child B (grow 1)
			w := float32(1000)
			root := createTestNode("div", int(w), 100)
			setCss(root, "display", "flex")
			setCss(root, "flex-direction", "row") // Explicit row
			setCss(root, "width", int(w)) // Explicitly set width to override default fallback

			childA := createTestNode("div", 0, 50)
			setCss(childA, "width", 0) // Explicitly 0 to allow grow
			setCss(childA, "flex-grow", 2)
			
			childB := createTestNode("div", 0, 50)
			setCss(childB, "width", 0) // Explicitly 0
			setCss(childB, "flex-grow", 1)

			root.Children = append(root.Children, childA, childB)

			// Layout
			fn := Flexify(root)
			
			// We need to verify what the engine calculated
			// Note: Flexify runs CalculateLayout with default window size fallback.
			// We want to force our specific width constraint to test allocation.
			flex.CalculateLayout(fn, w, 100, flex.DirectionLTR)

			wa := fn.Children[0].LayoutGetWidth()
			wb := fn.Children[1].LayoutGetWidth()

			// Check Logic:
			// Total width is 1000. Start width 0. Extra space 1000.
			// A gets 2/3 of 1000 = 666.6
			// B gets 1/3 of 1000 = 333.3
			// We allow small float precision error margin.
			ratio := wa / wb
			if ratio < 1.9 || ratio > 2.1 {
				t.Logf("FlexGrowProportion failed: Width A: %v, Width B: %v, Ratio: %v (Expected ~2.0)", wa, wb, ratio)
				return false
			}
			return true
		}
		if err := quick.Check(f, &quick.Config{MaxCount: 100}); err != nil {
			t.Error(err)
		}
	})

	// 2. Wrap Contract:
	// "If items exceed the container width and flex-wrap is 'wrap', the layout height
	// must increase to accommodate the new line."
	t.Run("FlexWrapBehavior", func(t *testing.T) {
		f := func() bool {
			// Container Width 100.
			root := createTestNode("div", 100, 0) // H=0 auto
			setCss(root, "display", "flex")
			setCss(root, "flex-direction", "row")
			setCss(root, "flex-wrap", "wrap")

			// Add 3 children of width 40. Total 120 > 100.
			// Should wrap.
			for i := 0; i < 3; i++ {
				c := createTestNode("div", 40, 10)
				// Prevent shrinking so they force wrap
				setCss(c, "flex-shrink", 0) 
				root.Children = append(root.Children, c)
			}

			fn := Flexify(root)
			flex.CalculateLayout(fn, 100, flex.Undefined, flex.DirectionLTR)

			h := fn.LayoutGetHeight()
			
			// Logic:
			// Line 1: [40] [40] (80 width used)
			// Line 2: [40]
			// Total Height should be 10 (line 1) + 10 (line 2) = 20.
			// If it didn't wrap, it would be 10.
			
			if h < 19 { // Allow slight float diff
				t.Logf("FlexWrapBehavior failed: Height %v (Expected >= 20)", h)
				return false
			}
			return true
		}
		if err := quick.Check(f, &quick.Config{MaxCount: 1}); err != nil {
			t.Error(err)
		}
	})

	// 3. Alignment Contract:
	// "If align-items is 'center', children should be centered on the cross axis."
	t.Run("AlignItemsCenter", func(t *testing.T) {
		f := func() bool {
			// Container 100x100. Column direction. Cross axis = X.
			root := createTestNode("div", 100, 100)
			setCss(root, "display", "flex")
			setCss(root, "flex-direction", "column")
			setCss(root, "align-items", "center")

			// Child 50x50
			child := createTestNode("div", 50, 50)
			root.Children = append(root.Children, child)

			fn := Flexify(root)
			flex.CalculateLayout(fn, 100, 100, flex.DirectionLTR)

			// Logic:
			// Child width 50. Container 100.
			// Centered means Left = (100 - 50) / 2 = 25.
			left := fn.Children[0].LayoutGetLeft()
			
			if left != 25 {
				t.Logf("AlignItemsCenter failed: Left %v (Expected 25)", left)
				return false
			}
			return true
		}
		if err := quick.Check(f, &quick.Config{MaxCount: 1}); err != nil {
			t.Error(err)
		}
	})
	
	// 4. Content Sizing Contract (Monotonicity & Bounds):
	// "A text node's width must strictly increase as we add more text (assuming no wrap constraints),
	// and must be within reasonable bounds relative to char count."
	t.Run("TextSizeCorrectness", func(t *testing.T) {
		f := func(lenA uint8, lenB uint8) bool {
			// Ensure A < B
			if lenA >= lenB { lenA, lenB = lenB, lenA }
			if lenA == lenB { lenB++ }
			
			txtA := strings.Repeat("X", int(lenA)+1)
			txtB := strings.Repeat("X", int(lenB)+1)
			
			// Measure A
			nA := createTestTextNode(txtA)
			// Flexify creates a root wrapper if passed a node? No, createFlexNode returns 1 node.
			// BUT Flexify applies styles. A raw text node has no styles.
			// Text nodes are usually children.
			// Let's make a container to be safe.
			rootA := createTestNode("div", 0, 0)
			rootA.Children = append(rootA.Children, nA)
			flexA := Flexify(rootA)
			// Unconstrained width
			flex.CalculateLayout(flexA, flex.Undefined, flex.Undefined, flex.DirectionLTR)
			wA := flexA.Children[0].LayoutGetWidth()
			
			// Measure B
			nB := createTestTextNode(txtB)
			rootB := createTestNode("div", 0, 0)
			rootB.Children = append(rootB.Children, nB)
			flexB := Flexify(rootB)
			flex.CalculateLayout(flexB, flex.Undefined, flex.Undefined, flex.DirectionLTR)
			wB := flexB.Children[0].LayoutGetWidth()
			
			// 1. Monotonicity
			if wA >= wB {
				t.Logf("TextSize Monotonicity Failed: len(%d)=%v, len(%d)=%v", len(txtA), wA, len(txtB), wB)
				return false
			}
			
			// 2. Lower Bound (sanity check)
			// MockLabel uses 10px per char.
			// "X" * 2 = 20px.
			expectedA := float32(len(txtA) * 10)
			if wA < expectedA {
				t.Logf("TextSize LowerBound Failed: len(%d)=%v, expected %v", len(txtA), wA, expectedA)
				return false
			}
			
			return true
		}
		if err := quick.Check(f, &quick.Config{MaxCount: 50}); err != nil {
			t.Error(err)
		}
	})
	
	// 5. Margin/Padding Contract:
	// "Padding on container reduces space for children. Margin on child reduces its own usable space."
	t.Run("BoxModelSpacing", func(t *testing.T) {
		f := func() bool {
			// Container 100x100. Padding 10.
			root := createTestNode("div", 100, 100)
			setCss(root, "padding", 10)
			
			// Child 100% width/height (implied by stretch default in column)
			// But wait, explicit size overrides stretch?
			// Let's rely on default stretch behavior.
			child := createTestNode("div", 0, 0)
			setCss(child, "flex-grow", 1)
			root.Children = append(root.Children, child)
			
			fn := Flexify(root)
			flex.CalculateLayout(fn, 100, 100, flex.DirectionLTR)
			
			childW := fn.Children[0].LayoutGetWidth()
			childH := fn.Children[0].LayoutGetHeight()
			
			// 100 - 10(left) - 10(right) = 80
			if childW != 80 {
				t.Logf("Padding W Failed: %v (Expected 80)", childW)
				return false
			}
			if childH != 80 {
				t.Logf("Padding H Failed: %v (Expected 80)", childH)
				return false
			}
			
			// Verify positions offset by padding
			left := fn.Children[0].LayoutGetLeft()
			top := fn.Children[0].LayoutGetTop()
			
			if left != 10 || top != 10 {
				t.Logf("Padding Offset Failed: %v,%v (Expected 10,10)", left, top)
				return false
			}
			return true
		}
		if err := quick.Check(f, &quick.Config{MaxCount: 1}); err != nil {
			t.Error(err)
		}
	})
}
