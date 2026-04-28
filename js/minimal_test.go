package js

import (
	"fmt"
	"strings"
	"testing"

	"github.com/psilva261/mycel/nodes"
	"github.com/psilva261/mycel/style"
	"golang.org/x/net/html"
)

func TestMinimalTraversal(t *testing.T) {
	h := `<html><body><div id="p"><span></span></div></body></html>`
	doc, _ := html.Parse(strings.NewReader(h))
	root := nodes.NewNodeTree(doc, style.Map{}, make(map[*html.Node]style.Map), nil)
	js, _, _, _ := Start(&advancedDomFetcher{}, root)

	script := `
		var p = document.getElementById("p");
		var it = document.createNodeIterator(p, 1);
		var n1 = it.nextNode();
		var n2 = it.nextNode();
		n1 === p && n2 === p.firstChild;
	`
	fmt.Printf("Running TestMinimalTraversal script...\n")
	val, err := js.Runtime.RunString(script)
	fmt.Printf("Script execution done. err=%v\n", err)
	if err != nil {
		t.Fatalf("Script error: %v", err)
	}
	if !val.ToBoolean() {
		t.Errorf("got %v, want true", val)
	}
}
