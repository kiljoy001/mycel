package js

import (
	"strings"
	"testing"

	"github.com/psilva261/mycel/nodes"
	"github.com/psilva261/mycel/style"
	"golang.org/x/net/html"
)

func TestExtendedDOM(t *testing.T) {
	h := `<html><body><div id="target">Middle</div></body></html>`
	doc, _ := html.Parse(strings.NewReader(h))
	root := nodes.NewNodeTree(doc, style.Map{}, make(map[*html.Node]style.Map), nil)
	js, _, _, _ := Start(&advancedDomFetcher{}, root)

	scripts := []string{
		`
		var target = document.getElementById("target");
		target.insertAdjacentHTML("beforebegin", "<p>Before</p>");
		target.insertAdjacentHTML("afterbegin", "<span>Start </span>");
		target.insertAdjacentHTML("beforeend", "<span> End</span>");
		target.insertAdjacentHTML("afterend", "<p>After</p>");
		`,
		`
		var target = document.getElementById("target");
		var el = document.createElement("b");
		el.textContent = "Bold";
		target.insertAdjacentElement("beforeend", el);
		`,
		`
		var target = document.getElementById("target");
		target.insertAdjacentText("afterbegin", "Text ");
		`,
	}

	for _, s := range scripts {
		_, err := js.Runtime.RunString(s)
		if err != nil {
			t.Fatalf("Script error: %v", err)
		}
	}

	serialized, _ := root.Serialized()
	expected := []string{
		"<p>Before</p>",
		"<div id=\"target\">Text <span>Start </span>Middle<span> End</span><b>Bold</b></div>",
		"<p>After</p>",
	}

	for _, exp := range expected {
		if !strings.Contains(serialized, exp) {
			t.Errorf("OuterHTML missing expected content: %s \nGot: %s", exp, serialized)
		}
	}
}
