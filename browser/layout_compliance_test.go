package browser

import (
	"encoding/json"
	"fmt"
	"io/ioutil"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kjk/flex"
	"github.com/psilva261/mycel/nodes"
	"github.com/psilva261/mycel/style"
	"golang.org/x/net/html"
)

type TestCase struct {
	Name     string                 `json:"name"`
	Html     string                 `json:"html"`
	Css      string                 `json:"css"`
	HoverId  string                 `json:"hoverId"`
	Expected map[string]ExpectedDim `json:"expected"`
}

type ExpectedDim struct {
	Width  int  `json:"width"`
	Height int  `json:"height"`
	X      *int `json:"x,omitempty"`
	Y      *int `json:"y,omitempty"`
}

func TestLayoutCompliance(t *testing.T) {
	files, err := filepath.Glob("testdata/layout/*.json")
	if err != nil {
		t.Fatal(err)
	}

	for _, file := range files {
		t.Run(filepath.Base(file), func(t *testing.T) {
			data, err := ioutil.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			var tests []TestCase
			if err := json.Unmarshal(data, &tests); err != nil {
				t.Fatal(err)
			}

			for _, tc := range tests {
				t.Run(tc.Name, func(t *testing.T) {
					runComplianceTest(t, tc)
				})
			}
		})
	}
}

func runComplianceTest(t *testing.T, tc TestCase) {
	cleanup := EnableHeadlessMode()
	defer cleanup()

	// Parse HTML to Node Tree
	nt, _, err := digestTestHtm(tc.Html, tc.Css)
	if err != nil {
		t.Fatalf("digestTestHtm: %v", err)
	}

	if tc.HoverId != "" {
		nt.Traverse(func(r int, n *nodes.Node) {
			if n.Attr("id") == tc.HoverId {
				n.Hovered = true
			}
		})
	}

	// Run Flex Layout
	flexRoot := Flexify(nt)

	// Check Dimensions
	for id, expected := range tc.Expected {
		fn := findFlexNodeById(flexRoot, id)
		if fn == nil {
			t.Errorf("Element #%s not found", id)
			continue
		}

		w := int(fn.LayoutGetWidth())
		h := int(fn.LayoutGetHeight())
		x := int(fn.LayoutGetLeft())
		y := int(fn.LayoutGetTop())

		if w != expected.Width {
			t.Errorf("#%s Width: got %d, want %d", id, w, expected.Width)
		}

		if expected.Height > 0 && h != expected.Height {
			t.Errorf("#%s Height: got %d, want %d", id, h, expected.Height)
		}

		if expected.X != nil && x != *expected.X {
			t.Errorf("#%s X: got %d, want %d", id, x, *expected.X)
		}

		if expected.Y != nil && y != *expected.Y {
			t.Errorf("#%s Y: got %d, want %d", id, y, *expected.Y)
		}
	}
}

func findFlexNodeById(fn *flex.Node, id string) *flex.Node {
	if n, ok := fn.Context.(*nodes.Node); ok {
		if n.Attr("id") == id {
			return fn
		}
	}
	for _, child := range fn.Children {
		if res := findFlexNodeById(child, id); res != nil {
			return res
		}
	}
	return nil
}

// digestTestHtm is a copy of digestHtm from browser_test.go, adapted for this test file
func digestTestHtm(htm string, extraCss string) (nt *nodes.Node, boxed *Element, err error) {
	doc, err := html.ParseWithOptions(
		strings.NewReader(string(htm)),
		html.ParseOptionEnableScripting(false),
	)
	if err != nil {
		return nil, nil, fmt.Errorf("parse html: %w", err)
	}
	body := grepTest(doc, "body")
	b := &Browser{}
	b.client = &http.Client{}
	u, err := url.Parse("https://example.com")
	if err != nil {
		return nil, nil, fmt.Errorf("parse url: %w", err)
	}
	b.History.Push(u, 0)
	nm, err := style.FetchNodeMap(doc, style.AddOnCSS+"\n"+extraCss)
	if err != nil {
		return nil, nil, fmt.Errorf("FetchNodeMap: %w", err)
	}

	nt = nodes.NewNodeTree(body, style.Map{}, nm, nil)
	boxed = NodeToBox(0, b, nt)

	return
}

func grepTest(n *html.Node, tag string) *html.Node {
	var t *html.Node
	if n.Type == html.ElementNode {
		if n.Data == tag {
			return n
		}
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		res := grepTest(c, tag)
		if res != nil {
			t = res
		}
	}
	return t
}

// layoutTestNodeTree parses HTML+CSS and returns the Flexify'd node tree,
// bypassing the broken old NodeToBox path that crashes with nil dui.
func layoutTestNodeTree(htm, extraCss string) (*nodes.Node, error) {
	doc, err := html.ParseWithOptions(
		strings.NewReader(string(htm)),
		html.ParseOptionEnableScripting(false),
	)
	if err != nil {
		return nil, fmt.Errorf("parse html: %w", err)
	}
	body := grepTest(doc, "body")
	nm, err := style.FetchNodeMap(doc, style.AddOnCSS+"\n"+extraCss)
	if err != nil {
		return nil, fmt.Errorf("FetchNodeMap: %w", err)
	}
	nt := nodes.NewNodeTree(body, style.Map{}, nm, nil)
	return nt, nil
}

// TestRegressionPositionAbsolute tests that position:absolute removes
// elements from flow and doesn't affect parent sizing.
func TestRegressionPositionAbsolute(t *testing.T) {
	cleanup := EnableHeadlessMode()
	defer cleanup()

	nt, err := layoutTestNodeTree(
		`<html><body><div id='container' style='width:200px;'><div id='abs' style='position:absolute; width:400px; height:300px;'>abs</div><div id='flow' style='width:100px; height:50px;'>flow</div></div></body></html>`,
		"* { margin: 0; padding: 0; }",
	)
	if err != nil {
		t.Fatal(err)
	}

	flexRoot := Flexify(nt)

	tests := []struct {
		id       string
		wantW    int
		wantH    int
		wantX    int
		wantY    int
	}{
		// Container should NOT expand to contain the 400px absolute child.
		// It gets width from its explicit style, height from flow content.
		{id: "container", wantW: 200, wantH: 50},
		// Absolute child should get its full 400x300
		{id: "abs", wantW: 400, wantH: 300},
		// Flow element stays 100x50, unaffected by the absolute sibling
		{id: "flow", wantW: 100, wantH: 50},
	}

	for _, tc := range tests {
		fn := findFlexNodeById(flexRoot, tc.id)
		if fn == nil {
			t.Errorf("Element #%s not found", tc.id)
			continue
		}
		w := int(fn.LayoutGetWidth())
		h := int(fn.LayoutGetHeight())
		x := int(fn.LayoutGetLeft())
		y := int(fn.LayoutGetTop())
		if w != tc.wantW {
			t.Errorf("#%s Width: got %d, want %d", tc.id, w, tc.wantW)
		}
		if h != tc.wantH {
			t.Errorf("#%s Height: got %d, want %d", tc.id, h, tc.wantH)
		}
		if x != tc.wantX {
			t.Errorf("#%s X: got %d, want %d", tc.id, x, tc.wantX)
		}
		if y != tc.wantY {
			t.Errorf("#%s Y: got %d, want %d", tc.id, y, tc.wantY)
		}
	}
}

// TestRegressionMinWidthZero tests that min-width:0 allows flex items
// to shrink below their content size. Without this, flex items default
// to min-width:auto which prevents shrinking.
func TestRegressionMinWidthZero(t *testing.T) {
	cleanup := EnableHeadlessMode()
	defer cleanup()

	nt, err := layoutTestNodeTree(
		`<html><body><div id='flex' style='display:flex; width:100px;'><div id='item' style='min-width:0; width:50px;'>some long text</div></div></body></html>`,
		"* { margin: 0; padding: 0; }",
	)
	if err != nil {
		t.Fatal(err)
	}

	flexRoot := Flexify(nt)

	item := findFlexNodeById(flexRoot, "item")
	if item == nil {
		t.Fatal("Element #item not found")
	}
	w := int(item.LayoutGetWidth())
	if w != 50 {
		t.Errorf("min-width:0 item Width: got %d, want 50 (should shrink to explicit width)", w)
	}
}

// TestRegressionBlockLayout tests that non-flex block containers
// with block-level children (divs) stack vertically, while
// inline-level children (spans, text) flow horizontally.
func TestRegressionBlockLayout(t *testing.T) {
	cleanup := EnableHeadlessMode()
	defer cleanup()

	// Block children inside a block container -> column layout (vertical stack)
	nt, err := layoutTestNodeTree(
		`<html><body><div id='parent' style='width:300px;'><div id='a' style='width:100px;'>A</div><div id='b' style='width:100px;'>B</div></div></body></html>`,
		"* { margin: 0; padding: 0; }",
	)
	if err != nil {
		t.Fatal(err)
	}

	flexRoot := Flexify(nt)

	// In a block container with block children, children stack vertically.
	// A and B should have the same x (column layout), B below A.
	a := findFlexNodeById(flexRoot, "a")
	b := findFlexNodeById(flexRoot, "b")
	if a == nil || b == nil {
		t.Fatal("Elements not found")
	}

	ax := int(a.LayoutGetLeft())
	bx := int(b.LayoutGetLeft())
	ay := int(a.LayoutGetTop())
	by := int(b.LayoutGetTop())
	if ax != bx {
		t.Errorf("Block children should have same x. A x=%d, B x=%d", ax, bx)
	}
	if by <= ay {
		t.Errorf("Element B (y=%d) should be below A (y=%d) in block layout", by, ay)
	}
	t.Logf("Block layout: A at (%d,%d), B at (%d,%d)", ax, ay, bx, by)

	// Inline children inside a block container -> row layout (side by side)
	nt2, err := layoutTestNodeTree(
		`<html><body><div id='parent2' style='width:300px;'><span id='c' style='width:100px;'>C</span><span id='d' style='width:100px;'>D</span></div></body></html>`,
		"* { margin: 0; padding: 0; } span { display: inline-block; }",
	)
	if err != nil {
		t.Fatal(err)
	}

	flexRoot2 := Flexify(nt2)
	c := findFlexNodeById(flexRoot2, "c")
	d := findFlexNodeById(flexRoot2, "d")
	if c == nil || d == nil {
		t.Fatal("Inline elements not found")
	}

	cx := int(c.LayoutGetLeft())
	dx := int(d.LayoutGetLeft())
	cy := int(c.LayoutGetTop())

	// Inline children should be side-by-side (row layout), C before D at same y
	if dx <= cx {
		t.Errorf("Inline child D (x=%d) should be to the right of C (x=%d) in row layout", dx, cx)
	}
	if int(d.LayoutGetTop()) != cy {
		t.Errorf("Inline children should have same y. C y=%d, D y=%d", cy, int(d.LayoutGetTop()))
	}
	t.Logf("Inline layout: C at (%d,%d), D at (%d,%d)", cx, cy, dx, int(d.LayoutGetTop()))
}
