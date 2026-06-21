package js

import (
	"strings"
	"testing"
	"time"

	"github.com/psilva261/mycel/nodes"
	"github.com/psilva261/mycel/style"
	"golang.org/x/net/html"
)

func TestHistoryAPI(t *testing.T) {
	f := &TestFetcher{}
	r := strings.NewReader(simpleHTML)
	doc, err := html.Parse(r)
	if err != nil {
		t.Fatalf("%v", err)
	}
	nt := nodes.NewNodeTree(doc, style.Map{}, make(map[*html.Node]style.Map), nil)

	script := `
		// Check initial state
		if (history.length !== 1) throw new Error("Expected initial history.length to be 1, got " + history.length);
		if (history.state !== null) throw new Error("Expected initial history.state to be null");
		if (location.pathname !== "/") throw new Error("Expected pathname to be /, got " + location.pathname);

		// Test pushState
		history.pushState({foo: "bar"}, "title1", "/page1");
		if (history.length !== 2) throw new Error("Expected length 2");
		if (history.state.foo !== "bar") throw new Error("Expected state.foo to be bar");
		if (location.pathname !== "/page1") throw new Error("Expected pathname /page1");

		// Test replaceState
		history.replaceState({foo: "baz"}, "title2", "/page2");
		if (history.length !== 2) throw new Error("Expected length 2 after replaceState");
		if (history.state.foo !== "baz") throw new Error("Expected state.foo to be baz after replaceState");
		if (location.pathname !== "/page2") throw new Error("Expected pathname /page2 after replaceState");

		// Test pushState with relative path
		history.pushState({foo: "qux"}, "title3", "page3?query=1#hash1");
		if (history.length !== 3) throw new Error("Expected length 3");
		if (location.pathname !== "/page3") throw new Error("Expected pathname /page3, got " + location.pathname);
		if (location.search !== "?query=1") throw new Error("Expected search ?query=1, got " + location.search);
		if (location.hash !== "#hash1") throw new Error("Expected hash #hash1, got " + location.hash);

		// Test cross-origin security check
		let caught = false;
		try {
			history.pushState(null, "", "https://other-domain.com/path");
		} catch (e) {
			if (e.name === "SecurityError") {
				caught = true;
			} else {
				throw new Error("Expected SecurityError, got " + e.name);
			}
		}
		if (!caught) throw new Error("Expected cross-origin pushState to throw SecurityError");

		// Test popstate event listeners
		var popCount = 0;
		var lastState = null;
		window.addEventListener("popstate", function(e) {
			popCount++;
			lastState = e.state;
		});

		// Go back
		history.back();
	`

	svc, _, _, err := Start(f, nt, script)
	if err != nil {
		t.Fatalf("Start error: %v", err)
	}
	defer svc.Stop()

	go svc.RunEventLoop()

	// Give the popstate event some time to trigger in the event loop
	time.Sleep(100 * time.Millisecond)

	res, err := svc.Runtime.RunString("popCount")
	if err != nil {
		t.Fatalf("run string popCount error: %v", err)
	}
	if v := res.Export().(int64); v != 1 {
		t.Errorf("expected popCount = 1, got %v", v)
	}

	res, err = svc.Runtime.RunString("lastState.foo")
	if err != nil {
		t.Fatalf("run string lastState.foo error: %v", err)
	}
	if v := res.Export().(string); v != "baz" {
		t.Errorf("expected lastState.foo = baz, got %v", v)
	}

	res, err = svc.Runtime.RunString("location.pathname")
	if err != nil {
		t.Fatalf("run string location.pathname error: %v", err)
	}
	if v := res.Export().(string); v != "/page2" {
		t.Errorf("expected location.pathname = /page2, got %v", v)
	}
}
