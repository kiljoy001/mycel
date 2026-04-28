package js

import (
	"testing"

	"github.com/psilva261/mycel/nodes"
	"golang.org/x/net/html"
)

func TestReproCreateElement(t *testing.T) {
	nt := &nodes.Node{DomSubtree: &html.Node{Type: html.DocumentNode}, Wrappable: true}
	js, _, _, err := Start(nil, nt)
	if err != nil {
		t.Fatalf("Start error: %v", err)
	}

	scripts := []string{
		`if (typeof document.createElement !== "function") throw new Error("document.createElement is not a function");`,
		`const el = document.createElement("div");`,
		`if (!el) throw new Error("createElement returned null");`,
	}

	for _, s := range scripts {
		_, err := js.Runtime.RunString(s)
		if err != nil {
			t.Errorf("Script error: %v", err)
		}
	}
}
