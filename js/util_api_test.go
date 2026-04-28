package js

import (
	"strings"
	"testing"

	"github.com/psilva261/mycel/nodes"
	"github.com/psilva261/mycel/style"
	"golang.org/x/net/html"
)

func TestUtilAPIs(t *testing.T) {
	h := `<html><body><div id="d"><span></span></div></body></html>`
	doc, _ := html.Parse(strings.NewReader(h))
	root := nodes.NewNodeTree(doc, style.Map{}, make(map[*html.Node]style.Map), nil)
	js, _, _, _ := Start(&advancedDomFetcher{}, root)

	scripts := []string{
		`
		window.encoded = btoa("hello world");
		window.decoded = atob(window.encoded);
		`,
		`
		var span = document.querySelector("span");
		window.root = span.getRootNode() === document;
		`,
		`
		var div = document.getElementById("d");
		div.scrollIntoView();
		window.scrollOk = true;
		`,
		`
		window.platform = navigator.platform;
		window.ua = navigator.userAgent;
		`,
	}

	for _, s := range scripts {
		_, err := js.Runtime.RunString(s)
		if err != nil {
			t.Fatalf("Script error: %v", err)
		}
	}

	if js.Runtime.Get("encoded").String() != "aGVsbG8gd29ybGQ=" {
		t.Errorf("btoa fail: %v", js.Runtime.Get("encoded"))
	}
	if js.Runtime.Get("decoded").String() != "hello world" {
		t.Errorf("atob fail: %v", js.Runtime.Get("decoded"))
	}
	if !js.Runtime.Get("root").ToBoolean() {
		t.Errorf("getRootNode fail")
	}
	if !js.Runtime.Get("scrollOk").ToBoolean() {
		t.Errorf("scrollIntoView fail")
	}
	if js.Runtime.Get("ua").String() == "" {
		t.Errorf("navigator.userAgent missing")
	}
}
