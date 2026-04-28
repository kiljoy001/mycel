package js

import (
	"strings"
	"testing"

	"github.com/psilva261/mycel/nodes"
	"github.com/psilva261/mycel/style"
	"golang.org/x/net/html"
)

func TestAbort(t *testing.T) {
	h := `<html><body></body></html>`
	doc, _ := html.Parse(strings.NewReader(h))
	root := nodes.NewNodeTree(doc, style.Map{}, make(map[*html.Node]style.Map), nil)
	js, _, _, _ := Start(&advancedDomFetcher{}, root)

	scripts := []string{
		`
		var ctrl = new AbortController();
		var signal = ctrl.signal;
		window.initialAborted = signal.aborted;
		
		var abortedEvent = false;
		signal.onabort = function() { abortedEvent = true; };
		
		ctrl.abort("timeout");
		window.finalAborted = signal.aborted;
		window.reason = signal.reason;
		window.eventFired = abortedEvent;
		`,
	}

	for _, s := range scripts {
		_, err := js.Runtime.RunString(s)
		if err != nil {
			t.Fatalf("Script error: %v", err)
		}
	}

	if js.Runtime.Get("initialAborted").ToBoolean() {
		t.Errorf("initialAborted should be false")
	}
	if !js.Runtime.Get("finalAborted").ToBoolean() {
		t.Errorf("finalAborted should be true")
	}
	if js.Runtime.Get("reason").String() != "timeout" {
		t.Errorf("reason fail: %v", js.Runtime.Get("reason"))
	}
}
