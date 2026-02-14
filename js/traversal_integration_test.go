package js

import (
	"strings"
	"testing"

	"github.com/psilva261/mycel/nodes"
	"github.com/psilva261/mycel/style"
	"golang.org/x/net/html"
)

func TestTraversalIntegration(t *testing.T) {
	htmlContent := `
	<div id="root">
		<p>First paragraph</p>
		<!-- Comment -->
		<div>
			<span>Nested span</span>
		</div>
		<p>Second paragraph</p>
	</div>
	`
	r := strings.NewReader(htmlContent)
	doc, err := html.Parse(r)
	if err != nil {
		t.Fatalf("Failed to parse HTML: %v", err)
	}
	nt := nodes.NewNodeTree(doc, style.Map{}, make(map[*html.Node]style.Map), nil)

	f := &TestFetcher{}
	js, _, _, err := Start(f, nt)
	if err != nil {
		t.Fatalf("Failed to start JS engine: %v", err)
	}
	defer js.Stop()

	script := `
	var root = document.getElementById("root");
	var walker = document.createTreeWalker(root, NodeFilter.SHOW_ELEMENT | NodeFilter.SHOW_COMMENT);
	var results = [];
	
	var node = walker.currentNode;
	results.push(node.nodeName);
	
	var limit = 100;
	while (walker.nextNode() && --limit > 0) {
		results.push(walker.currentNode.nodeName);
	}
	
	results.join(",");
	`
	val, err := js.Runtime.RunString(script)
	if err != nil {
		t.Fatalf("JS execution failed: %v", err)
	}

	expected := "DIV,P,#comment,DIV,SPAN,P"
	actual := strings.ReplaceAll(val.String(), " ", "")

	if actual != expected {
		t.Errorf("Expected %q, got %q", expected, actual)
	}

	// Test NodeIterator
	niScript := `
	var root = document.getElementById("root");
	var it = document.createNodeIterator(root, NodeFilter.SHOW_ELEMENT);
	var names = [];
	var n;
	var limit = 100;
	while ((n = it.nextNode()) && --limit > 0) {
		names.push(n.nodeName);
	}
	names.join(",");
	`
	itVal, err := js.Runtime.RunString(niScript)
	if err != nil {
		t.Fatalf("NodeIterator script failed: %v", err)
	}

	expectedIt := "DIV,P,DIV,SPAN,P"
	actualIt := strings.ReplaceAll(itVal.String(), " ", "")
	if actualIt != expectedIt {
		t.Errorf("NodeIterator: expected %q, got %q", expectedIt, actualIt)
	}
}
