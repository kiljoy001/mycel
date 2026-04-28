package js

import (
	"strings"
	"testing"

	"github.com/psilva261/mycel/nodes"
	"github.com/psilva261/mycel/style"
	"golang.org/x/net/html"
)

func TestTokenList(t *testing.T) {
	h := `<html><body><div id="t" class="a b c"></div></body></html>`
	doc, _ := html.Parse(strings.NewReader(h))
	root := nodes.NewNodeTree(doc, style.Map{}, make(map[*html.Node]style.Map), nil)
	js, _, _, _ := Start(&advancedDomFetcher{}, root)

	scripts := []string{
		`
		var list = document.getElementById("t").classList;
		window.len1 = list.length;
		window.item1 = list.item(1);
		list.replace("b", "x");
		window.val1 = list.value;
		window.str1 = list.toString();
		list.toggle("d", true);
		window.val2 = list.value;
		list.toggle("a", false);
		window.val3 = list.value;
		`,
	}

	for _, s := range scripts {
		_, err := js.Runtime.RunString(s)
		if err != nil {
			t.Fatalf("Script error: %v", err)
		}
	}

	if js.Runtime.Get("len1").ToInteger() != 3 {
		t.Errorf("length fail: %v", js.Runtime.Get("len1"))
	}
	if js.Runtime.Get("item1").String() != "b" {
		t.Errorf("item fail: %v", js.Runtime.Get("item1"))
	}
	if js.Runtime.Get("val1").String() != "a x c" {
		t.Errorf("replace fail: %v", js.Runtime.Get("val1"))
	}
	if js.Runtime.Get("str1").String() != "a x c" {
		t.Errorf("toString fail: %v", js.Runtime.Get("str1"))
	}
	if js.Runtime.Get("val2").String() != "a x c d" {
		t.Errorf("toggle(true) fail: %v", js.Runtime.Get("val2"))
	}
	if js.Runtime.Get("val3").String() != "x c d" {
		t.Errorf("toggle(false) fail: %v", js.Runtime.Get("val3"))
	}
}

func TestRelListASCIITokenization(t *testing.T) {
	js := newExpandedTestJS(t)
	defer js.Stop()

	if _, err := js.Runtime.RunString(`
		const link = document.createElement("link");
		link.setAttribute("rel", "test\u000Bstylesheet");
		if (link.relList.contains("stylesheet")) {
			throw new Error("vertical tab must not split rel tokens");
		}
		link.setAttribute("rel", "test\u000Cstylesheet");
		if (!link.relList.contains("stylesheet")) {
			throw new Error("form feed must split rel tokens");
		}
	`); err != nil {
		t.Fatalf("script failed: %v", err)
	}
}
