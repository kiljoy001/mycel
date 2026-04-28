package browser

import (
	"strings"
	"testing"

	"github.com/kjk/flex"
	"github.com/psilva261/mycel/nodes"
	"github.com/psilva261/mycel/style"
	"golang.org/x/net/html"
)

func TestFlexGapSimulation(t *testing.T) {
	// 1. Create a flex container with gap
	// 2. Add two children
	// 3. Flexify and check positions

	htmlStr := `<div style="display: flex; flex-direction: row; gap: 20px; width: 500px;"><div id="c1" style="width: 100px; height: 100px;"></div><div id="c2" style="width: 100px; height: 100px;"></div></div>`
	doc, err := html.Parse(strings.NewReader(htmlStr))
	if err != nil {
		t.Fatalf("Parse error: %v", err)
	}

	nt := nodes.NewNodeTree(doc, style.Map{}, nil, nil)
	body := nt.Find("body")
	container := body.Find("div")

	fRoot := Flexify(container)
	if fRoot == nil {
		t.Fatalf("Flexify returned nil")
	}

	// Flexify(container) might include container itself as root?
	// No, container.Children are the flex items.

	items := make([]*flex.Node, 0)
	for _, child := range fRoot.Children {
		n := child.Context.(*nodes.Node)
		if n.Data() == "div" {
			items = append(items, child)
		}
	}

	if len(items) != 2 {
		t.Fatalf("Expected 2 div items, got %d", len(items))
	}

	c1 := items[0]
	c2 := items[1]

	// c1 should be at (0, 0)
	if c1.LayoutGetLeft() != 0 {
		t.Errorf("c1 left: got %v, want 0", c1.LayoutGetLeft())
	}

	// c2 should be at (100 + 20, 0) = (120, 0)
	gotLeft := c2.LayoutGetLeft()
	if gotLeft != 120 {
		t.Errorf("c2 left: got %v, want 120 (100px width + 20px gap)", gotLeft)
	}
}

func TestFlexGapSimulationColumn(t *testing.T) {
	htmlStr := `<div style="display: flex; flex-direction: column; gap: 20px; height: 500px;"><div id="c1" style="width: 100px; height: 100px;"></div><div id="c2" style="width: 100px; height: 100px;"></div></div>`
	doc, err := html.Parse(strings.NewReader(htmlStr))
	if err != nil {
		t.Fatalf("Parse error: %v", err)
	}

	nt := nodes.NewNodeTree(doc, style.Map{}, nil, nil)
	body := nt.Find("body")
	container := body.Find("div")

	fRoot := Flexify(container)

	items := make([]*flex.Node, 0)
	for _, child := range fRoot.Children {
		n := child.Context.(*nodes.Node)
		if n.Data() == "div" {
			items = append(items, child)
		}
	}

	if len(items) != 2 {
		t.Fatalf("Expected 2 div items, got %d", len(items))
	}

	c1 := items[0]
	c2 := items[1]

	// c1 should be at (0, 0)
	if c1.LayoutGetTop() != 0 {
		t.Errorf("c1 top: got %v, want 0", c1.LayoutGetTop())
	}

	// c2 should be at (100 + 20, 0) = (0, 120)
	gotTop := c2.LayoutGetTop()
	if gotTop != 120 {
		t.Errorf("c2 top: got %v, want 120 (100px height + 20px gap)", gotTop)
	}
}
