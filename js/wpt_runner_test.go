package js

import (
	"io/ioutil"
	"path/filepath"
	"strings"
	"testing"

	"github.com/psilva261/mycel/nodes"
	"github.com/psilva261/mycel/style"
	"golang.org/x/net/html"
)

const wptRoot = "/home/scott/Repo/wpt"

func TestWPTNodeAppendChild(t *testing.T) {
	runWPT(t, "dom/nodes/Node-appendChild.html")
}

func TestWPTElementLastElementChild(t *testing.T) {
	runWPT(t, "dom/nodes/Element-lastElementChild.html")
}

func TestWPTNodeParentElement(t *testing.T) {
	runWPT(t, "dom/nodes/Node-parentElement.html")
}

func TestManualHarness(t *testing.T) {
	s, _, _, _ := Start(nil, nil)
	s.Runtime.Set("report_result", func(name string, status int) {
		t.Logf("Manual Test %s: %d", name, status)
	})
	s.Runtime.RunString(`
		var callbacks = [];
		function add_result_callback(cb) { callbacks.push(cb); }
		function test(fn, name) {
			var t = {name: name, status: 0};
			try { fn(); } catch(e) { t.status = 1; t.message = e.message; }
			callbacks.forEach(function(cb) { cb(t); });
		}
		add_result_callback(function(t) { report_result(t.name, t.status); });
		test(function() { if(1!==1) throw new Error(); }, "pass");
		test(function() { if(1!==2) throw new Error(); }, "fail");
	`)
}

func runWPT(t *testing.T, relPath string) {
	absPath := filepath.Join(wptRoot, relPath)
	data, err := ioutil.ReadFile(absPath)
	if err != nil {
		t.Skipf("WPT test not found: %v", absPath)
	}

	doc, err := html.Parse(strings.NewReader(string(data)))
	if err != nil {
		t.Fatalf("Parse error: %v", err)
	}

	nt := nodes.NewNodeTree(doc, style.Map{}, make(map[*html.Node]style.Map), nil)

	type script struct {
		name string
		code string
	}
	var scripts []script
	var f func(*html.Node)
	f = func(n *html.Node) {
		if n.Type == html.ElementNode && n.Data == "script" {
			src := ""
			for _, a := range n.Attr {
				if a.Key == "src" {
					src = a.Val
				}
			}
			if src == "" && n.FirstChild != nil {
				scripts = append(scripts, script{name: "inline", code: n.FirstChild.Data})
			} else if src != "" {
				if strings.HasPrefix(src, "/resources/") {
					absSrc := filepath.Join(wptRoot, src)
					s, err := ioutil.ReadFile(absSrc)
					if err == nil {
						scripts = append(scripts, script{name: src, code: string(s)})
					}
				}
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			f(c)
		}
	}
	f(doc)

	s, _, _, err := Start(nil, nt)
	if err != nil {
		t.Fatalf("Start error: %v", err)
	}
	testCount := 0
	s.Runtime.Set("report_result", func(name string, status int, message string) {
		testCount++
		if status == 0 {
			t.Logf("PASS: %s", name)
		} else {
			t.Errorf("FAIL: %s - %s", name, message)
		}
	})

	// Light Harness Implementation
	_, err = s.Runtime.RunString(`
		var tests = [];
		function test(fn, name) {
			try {
				fn();
				report_result(name || "test", 0, "");
			} catch (e) {
				report_result(name || "test", 1, e.message + "\nStack: " + e.stack);
			}
		}
		function assert_true(val, msg) {
			if (!val) throw new Error("Assertion failed: " + (msg || "expected true, got " + val));
		}
		function assert_equals(a, b, msg) {
			if (a !== b) throw new Error("Assertion failed: " + (msg || a + " !== " + b));
		}
		function assert_throws_js(errType, fn) {
			try { fn(); } catch (e) { 
				if (e instanceof errType) return;
				throw new Error("Expected " + errType.name + " but got " + e);
			}
			throw new Error("Expected " + errType.name + " but no error was thrown");
		}
		function assert_throws_dom(code, fn) {
			try { fn(); } catch (e) { return; } // TODO: check code
			throw new Error("Expected DOMException " + code + " but no error was thrown");
		}
	`)
	if err != nil {
		t.Fatalf("Harness setup failed: %v", err)
	}

	for i, sc := range scripts {
		if strings.Contains(sc.name, "testharness") {
			continue // Skip real harness
		}
		es5 := sc.code
		if !strings.HasPrefix(sc.name, "/resources/") {
			t5, err := transpile(sc.code)
			if err == nil {
				es5 = t5
			}
		}
		_, err = s.Runtime.RunString(es5)
		if err != nil {
			t.Errorf("Script %d (%s) CRASHED: %v", i, sc.name, err)
		}
	}
	t.Logf("Total tests reported: %d", testCount)
}
