package style

import (
	"strings"
	"testing"

	"golang.org/x/net/html"
)

func TestPhase11RemEm(t *testing.T) {
	// In a real scenario, NewNodeTree would be used, but we can't easily use nodes package here due to circular dependency.
	// We'll mock the structure.

	rootStyle := Map{
		Declarations: map[string]Declaration{
			"font-size": {Prop: "font-size", Val: "20px"},
		},
	}
	parentStyle := Map{
		Declarations: map[string]Declaration{
			"font-size": {Prop: "font-size", Val: "2em"},
		},
	}
	childStyle := Map{
		Declarations: map[string]Declaration{
			"font-size": {Prop: "font-size", Val: "0.5rem"},
		},
	}

	root := &mockDom{style: rootStyle}
	parent := &mockDom{parent: root, style: parentStyle}
	child := &mockDom{parent: parent, style: childStyle}

	root.style.DomTree = root
	parent.style.DomTree = parent
	child.style.DomTree = child

	// Correctly resolve parent font-size (2em of root 20px = 40px)
	if pfh := parent.style.FontHeight(); pfh != 40 {
		t.Errorf("expected parent font-height 40, got %v", pfh)
	}

	// Correctly resolve child font-size (0.5rem of root 20px = 10px)
	if cfh := child.style.FontHeight(); cfh != 10 {
		t.Errorf("expected child font-height 10, got %v", cfh)
	}
}

func TestPhase11RootVars(t *testing.T) {
	cssText := `
	:root {
		--bg-color: blue;
	}
	body {
		background-color: var(--bg-color);
	}
	`
	doc, _ := html.Parse(strings.NewReader("<html><body></body></html>"))
	mr, _, err := FetchNodeRules(doc, cssText)
	if err != nil {
		t.Fatalf("FetchNodeRules failed: %v", err)
	}

	// Find html and body nodes
	var htmlNode, bodyNode *html.Node
	var f func(*html.Node)
	f = func(n *html.Node) {
		if n.Type == html.ElementNode {
			if n.Data == "html" {
				htmlNode = n
			} else if n.Data == "body" {
				bodyNode = n
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			f(c)
		}
	}
	f(doc)

	if htmlNode == nil || bodyNode == nil {
		t.Fatal("nodes not found")
	}

	// Verify :root was applied to htmlNode
	htmlRules := mr[htmlNode]
	foundVar := false
	for _, r := range htmlRules {
		for _, d := range r.Declarations {
			if d.Prop == "--bg-color" && d.Val == "blue" {
				foundVar = true
				break
			}
		}
	}
	if !foundVar {
		t.Errorf("expected --bg-color on html node")
	}

	// Verify body inherits and resolves
	bodyRules := mr[bodyNode]
	foundBg := false
	for _, r := range bodyRules {
		for _, d := range r.Declarations {
			if d.Prop == "background-color" && d.Val == "var(--bg-color)" {
				foundBg = true
				break
			}
		}
	}
	if !foundBg {
		t.Errorf("expected background-color on body node")
	}
}
