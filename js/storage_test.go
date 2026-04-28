package js

import (
	"fmt"
	"strings"
	"testing"

	"github.com/psilva261/mycel/nodes"
	"github.com/psilva261/mycel/style"
	"golang.org/x/net/html"
)

func TestWebStorage(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader("<html><body></body></html>"))
	root := nodes.NewNodeTree(doc, style.Map{}, make(map[*html.Node]style.Map), nil)
	js, _, _, _ := Start(&advancedDomFetcher{}, root)

	scripts := []string{
		`
		localStorage.setItem("a", "1");
		localStorage.setItem("b", "2");
		window.a = localStorage.getItem("a");
		window.len = localStorage.length;
		localStorage.removeItem("a");
		window.len2 = localStorage.length;
		localStorage.clear();
		window.len3 = localStorage.length;
		`,
		`
		sessionStorage.setItem("s", "val");
		window.s = sessionStorage.getItem("s");
		`,
	}

	for _, s := range scripts {
		_, err := js.Runtime.RunString(s)
		if err != nil {
			t.Fatalf("Script error: %v", err)
		}
	}

	checks := map[string]interface{}{
		"a":    "1",
		"len":  int64(2),
		"len2": int64(1),
		"len3": int64(0),
		"s":    "val",
	}

	for name, expected := range checks {
		val := js.Runtime.Get(name).Export()
		if fmt.Sprintf("%v", val) != fmt.Sprintf("%v", expected) {
			t.Errorf("%s fail: got %v, want %v", name, val, expected)
		}
	}
}
