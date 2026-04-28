package js

import (
	"strings"
	"testing"

	"github.com/psilva261/mycel/nodes"
	"github.com/psilva261/mycel/style"
	"golang.org/x/net/html"
)

func TestElementCompat(t *testing.T) {
	h := `<html><body><div id="p"><div id="c" class="x"></div></div></body></html>`
	doc, _ := html.Parse(strings.NewReader(h))
	root := nodes.NewNodeTree(doc, style.Map{}, make(map[*html.Node]style.Map), nil)
	js, _, _, _ := Start(&advancedDomFetcher{}, root)

	scripts := []string{
		`
		var p = document.getElementById("p");
		var c = document.getElementById("c");
		window.m1 = c.matches(".x");
		window.m2 = c.matches("#p div");
		window.closestP = (c.closest("#p") === p);
		window.isEqual = p.isEqualNode(document.getElementById("p"));
		
		c.attachShadow({mode: "open"});
		window.hasShadow = !!c.shadowRoot;
		`,
	}

	for _, s := range scripts {
		_, err := js.Runtime.RunString(s)
		if err != nil {
			t.Fatalf("Script error: %v", err)
		}
	}

	if !js.Runtime.Get("m1").ToBoolean() {
		t.Errorf("matches(.x) fail")
	}
	if !js.Runtime.Get("m2").ToBoolean() {
		t.Errorf("matches(#p div) fail")
	}
	if !js.Runtime.Get("closestP").ToBoolean() {
		t.Errorf("closest(#p) fail")
	}
	if !js.Runtime.Get("isEqual").ToBoolean() {
		t.Errorf("isEqualNode fail")
	}
	if !js.Runtime.Get("hasShadow").ToBoolean() {
		t.Errorf("attachShadow fail")
	}
}
