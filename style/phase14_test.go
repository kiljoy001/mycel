package style

import (
	"strings"
	"testing"

	"golang.org/x/net/html"
)

func TestPhase14VisibilityOverflow(t *testing.T) {
	cssText := `
		.hidden { visibility: hidden; }
		.visible { visibility: visible; }
		.scroll { overflow: scroll; }
		.auto { overflow: auto; }
		.inherit-parent { visibility: hidden; }
		.inherit-child { }
		.override-child { visibility: visible; }
	`
	doc, _ := html.Parse(strings.NewReader(`
		<html><body>
			<div class="hidden"></div>
			<div class="visible"></div>
			<div class="scroll"></div>
			<div class="auto"></div>
			<div class="inherit-parent">
				<div class="inherit-child"></div>
				<div class="override-child"></div>
			</div>
		</body></html>
	`))

	_, _, err := FetchNodeRules(doc, cssText)
	if err != nil {
		t.Fatalf("FetchNodeRules failed: %v", err)
	}

	// We need FetchNodeMap to get the Map with computed/cascaded values?
	// FetchNodeRules returns []Rule. FetchNodeMap returns Map.
	// But FetchNodeMap doesn't seem to implement inheritance for visibility?
	// Let's check existing inheritance logic in stylesheets.go.
	// isInheritable function checks list.
	// I need to make sure "visibility" is in isInheritable list.

	// Let's check isInheritable in stylesheets.go first?
	// I saw it in previous view (line 2258 of stylesheets.go).
	// It listed "visibility".

	nm2, err := FetchNodeMap(doc, cssText)
	if err != nil {
		t.Fatalf("FetchNodeMap failed: %v", err)
	}

	find := func(cls string) *html.Node {
		var found *html.Node
		var f func(*html.Node)
		f = func(n *html.Node) {
			for _, a := range n.Attr {
				if a.Key == "class" && a.Val == cls {
					found = n
				}
			}
			for c := n.FirstChild; c != nil; c = c.NextSibling {
				f(c)
			}
		}
		f(doc)
		return found
	}

	check := func(cls, prop, expected string) {
		n := find(cls)
		if n == nil {
			t.Errorf("Node .%s not found", cls)
			return
		}
		m := nm2[n]
		var val string
		if prop == "visibility" {
			val = m.Visibility()
		} else if prop == "overflow" {
			val = m.Overflow()
		}
		if val != expected {
			t.Errorf(".%s %s: got %s, want %s", cls, prop, val, expected)
		}
	}

	check("hidden", "visibility", "hidden")
	check("visible", "visibility", "visible")
	check("scroll", "overflow", "scroll")
	check("auto", "overflow", "auto")

	// Inheritance testing requires ApplyChildStyle or similar?
	// FetchNodeMap usually handles cascade but inheritance is often done at tree traversal time or via ApplyChildStyle.
	// ApplyChildStyle is used during layout/style computation.
	// But FetchNodeMap returns "computed" styles for the node?
	// Actually FetchNodeMap iterates rules. It does NOT do inheritance from parent to child automatically.
	// Inheritance is handled when creating the style Map for the tree?
	// style.NewMap(n) ?
	// Actually `browser` uses `n.Style()`.
	// `n.Style()` comes from `Nodes` package.
	// We need to verify if `Visibility` is inherited.
	// `style.isInheritable` has it.
	// `ApplyChildStyle` uses `isInheritable`.
	// So inheritance works IF `ApplyChildStyle` is called.
	// This happens in `browser` usually?
	// Or `FetchNodeMap`?
	// `FetchNodeMap` parses CSS and assigns to nodes.
	// But inheritance is dynamic.

	// So unit testing inheritance in `style` package requires manually simulating parent-child style application.

	parent := find("inherit-parent")
	child := find("inherit-child")
	override := find("override-child")

	pm := nm2[parent]
	cm := nm2[child]
	om := nm2[override]

	// Simulate inheritance
	cmInherited := pm.ApplyChildStyle(cm, false)
	omInherited := pm.ApplyChildStyle(om, false)

	if val := cmInherited.Visibility(); val != "hidden" {
		t.Errorf("Inherited child visibility: got %s, want hidden", val)
	}

	if val := omInherited.Visibility(); val != "visible" {
		t.Errorf("Override child visibility: got %s, want visible", val)
	}
}
