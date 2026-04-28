package js

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/dop251/goja"
	"github.com/psilva261/mycel/nodes"
	"github.com/psilva261/mycel/style"
	"golang.org/x/net/html"
)

func runJobs(js *JS, timeout time.Duration) {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		select {
		case job := <-js.jobQueue:
			job()
		case <-time.After(10 * time.Millisecond):
			return
		}
	}
}

func TestTraversalAndGeometry(t *testing.T) {
	h := `<html><body><div id="p"><span></span></div></body></html>`
	doc, _ := html.Parse(strings.NewReader(h))
	root := nodes.NewNodeTree(doc, style.Map{}, make(map[*html.Node]style.Map), nil)
	js, _, _, _ := Start(&advancedDomFetcher{}, root)

	scripts := []string{
		`
		var p = document.getElementById("p");
		var it = document.createNodeIterator(p, 1); // SHOW_ELEMENT
		var n1 = it.nextNode();
		var n2 = it.nextNode();
		window.itOk = n1 === p && n2 === p.firstChild;
		`,
		`
		var p = document.getElementById("p");
		var tw = document.createTreeWalker(p, 1);
		var n1 = tw.nextNode();
		window.twOk = n1 === p.firstChild;
		`,
		`
		var rect = new DOMRect(10, 20, 100, 200);
		window.rectOk = rect.x === 10 && rect.y === 20 && rect.width === 100 && rect.height === 200;
		window.rectInstanceOk = rect instanceof DOMRect;
		`,
		`
		var p = document.getElementById("p");
		var range = document.createRange();
		range.selectNodeContents(p);
		var span = p.firstChild;
		var div = document.createElement("div");
		range.surroundContents(div);
		window.surroundOk = p.firstChild === div && div.firstChild === span;
		`,
	}

	for _, s := range scripts {
		_, err := js.Runtime.RunString(s)
		if err != nil {
			t.Fatalf("Script error: %v", err)
		}
		runJobs(js, 100*time.Millisecond)
	}

	checks := map[string]goja.Value{
		"itOk":           js.Runtime.Get("itOk"),
		"twOk":           js.Runtime.Get("twOk"),
		"rectOk":         js.Runtime.Get("rectOk"),
		"rectInstanceOk": js.Runtime.Get("rectInstanceOk"),
		"surroundOk":     js.Runtime.Get("surroundOk"),
	}

	for name, val := range checks {
		if val == nil || (val.Export() != nil && !val.ToBoolean()) {
			t.Errorf("%s fail: %v", name, val)
		}
	}

	fmt.Printf("Phase 13 Traversal & Geometry Verification Passed\n")
}
