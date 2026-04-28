package js

import (
	"strings"
	"testing"

	"github.com/psilva261/mycel/nodes"
	"github.com/psilva261/mycel/style"
	"golang.org/x/net/html"
)

func TestCharacterData(t *testing.T) {
	h := `<html><body><div id="t">Hello World</div></body></html>`
	doc, _ := html.Parse(strings.NewReader(h))
	root := nodes.NewNodeTree(doc, style.Map{}, make(map[*html.Node]style.Map), nil)
	js, _, _, _ := Start(&advancedDomFetcher{}, root)

	scripts := []string{
		`
		var text = document.getElementById("t").firstChild;
		window.sub = text.substringData(0, 5);
		text.appendData("!!!");
		window.val1 = text.data;
		text.insertData(5, " Beautiful");
		window.val2 = text.data;
		text.deleteData(5, 10);
		window.val3 = text.data;
		text.replaceData(5, 1, " there, ");
		window.val4 = text.data;
		`,
		`
		var text = document.getElementById("t").firstChild;
		var newNode = text.splitText(5);
		window.split1 = text.data;
		window.split2 = newNode.data;
		window.sibling = text.nextSibling === newNode;
		`,
	}

	for _, s := range scripts {
		_, err := js.Runtime.RunString(s)
		if err != nil {
			t.Fatalf("Script error: %v", err)
		}
	}

	if js.Runtime.Get("sub").String() != "Hello" {
		t.Errorf("substringData fail: %v", js.Runtime.Get("sub"))
	}
	if js.Runtime.Get("val1").String() != "Hello World!!!" {
		t.Errorf("appendData fail: %v", js.Runtime.Get("val1"))
	}
	// Initial: Hello World!!!
	// insertData(5, " Beautiful"): Hello Beautiful World!!!
	// deleteData(5, 10): Hello World!!!
	// replaceData(5, 1, " there, "): Hello there, World!!!

	// Wait, splitting happens after all these.
	// Last val4: Hello there, World!!!
	// splitText(5): "Hello" and " there, World!!!"

	if js.Runtime.Get("split1").String() != "Hello" {
		t.Errorf("splitText fail (1): %v", js.Runtime.Get("split1"))
	}
	if js.Runtime.Get("split2").String() != " there, World!!!" {
		t.Errorf("splitText fail (2): %v", js.Runtime.Get("split2"))
	}
	if !js.Runtime.Get("sibling").ToBoolean() {
		t.Errorf("splitText sibling fail")
	}
}
