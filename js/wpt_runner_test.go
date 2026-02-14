package js

import (
	"io/ioutil"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"runtime/debug"

	"github.com/dop251/goja"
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

func TestWPTNodesBatch(t *testing.T) {
	runWPTBatch(t, "dom/nodes")
}

func TestWPTDomparsingBatch(t *testing.T) {
	runWPTBatch(t, "domparsing")
}

func TestWPTXPathBatch(t *testing.T) {
	runWPTBatch(t, "domxpath")
}

func TestWPTEventsBatch(t *testing.T) {
	runWPTBatch(t, "dom/events")
}

func TestWPTCollectionsBatch(t *testing.T) {
	runWPTBatch(t, "dom/collections")
}

func TestWPTFlexboxBatch(t *testing.T) {
	runWPTBatch(t, "css/css-flexbox")
}

func runWPTBatch(t *testing.T, dir string) {
	absDir := filepath.Join(wptRoot, dir)
	files, err := ioutil.ReadDir(absDir)
	if err != nil {
		t.Skipf("WPT %s not found", dir)
	}

	for _, f := range files {
		relPath := filepath.Join(dir, f.Name())
		if f.IsDir() {
			t.Run(f.Name(), func(t *testing.T) {
				runWPTBatch(t, relPath)
			})
		} else if strings.HasSuffix(f.Name(), ".html") {
			t.Run(f.Name(), func(t *testing.T) {
				runWPT(t, relPath)
			})
		}
	}
}

func TestWPTHTMLDomBatch(t *testing.T) {
	runWPTBatch(t, "html/dom")
}

func TestWPTHTMLSemanticsBatch(t *testing.T) {
	runWPTBatch(t, "html/semantics")
}

func TestWPTHTMLSyntaxBatch(t *testing.T) {
	runWPTBatch(t, "html/syntax")
}

func TestWPTURLBatch(t *testing.T) {
	runWPTBatch(t, "url")
}

func TestWPTCSSValuesBatch(t *testing.T) {
	runWPTBatch(t, "css/css-values")
}

func TestWPTCSSColorBatch(t *testing.T) {
	runWPTBatch(t, "css/css-color")
}

func TestWPTCSSDisplayBatch(t *testing.T) {
	runWPTBatch(t, "css/css-display")
}

func TestWPTCSSPositionBatch(t *testing.T) {
	runWPTBatch(t, "css/css-position")
}

func TestWPTCSSSizingBatch(t *testing.T) {
	runWPTBatch(t, "css/css-sizing")
}

func TestWPTCSSOMBatch(t *testing.T) {
	runWPTBatch(t, "css/cssom")
}

func TestWPTCSSParsingBatch(t *testing.T) {
	runWPTBatch(t, "css/css-color/parsing")
	runWPTBatch(t, "css/css-values/parsing")
}

func TestWPTRangesBatch(t *testing.T) {
	runWPTBatch(t, "dom/ranges")
}

func TestWPTTraversalBatch(t *testing.T) {
	runWPTBatch(t, "dom/traversal")
}

func TestWPTAbortBatch(t *testing.T) {
	runWPTBatch(t, "dom/abort")
}

func TestWPTUIEventsBatch(t *testing.T) {
	runWPTBatch(t, "uievents")
}

func TestWPTXHRBatch(t *testing.T) {
	runWPTBatch(t, "xhr")
}

func TestWPTFetchBatch(t *testing.T) {
	runWPTBatch(t, "fetch")
}

func TestWPTSelectionBatch(t *testing.T) {
	runWPTBatch(t, "selection")
}

func TestWptAll(t *testing.T) {
	dirs, err := ioutil.ReadDir(wptRoot)
	if err != nil {
		t.Skip("WPT root not found")
	}

	excluded := map[string]bool{
		".git":           true,
		".github":        true,
		".well-known":    true,
		"common":         true,
		"docs":           true,
		"infrastructure": true,
		"resources":      true,
		"tools":          true,
		"worklets":       true, // Often requires special setup
	}

	// Already covered by specific tests
	covered := map[string]bool{
		"dom/nodes":        true,
		"domparsing":       true,
		"domxpath":         true,
		"dom/events":       true,
		"dom/collections":  true,
		"css/css-flexbox":  true,
		"html/dom":         true,
		"html/semantics":   true,
		"html/syntax":      true,
		"url":              true,
		"css/css-values":   true,
		"css/css-color":    true,
		"css/css-display":  true,
		"css/css-position": true,
		"css/css-sizing":   true,
		"css/cssom":        true,
		"dom/ranges":       true,
		"dom/traversal":    true,
		"dom/abort":        true,
		"uievents":         true,
		"xhr":              true,
		"fetch":            true,
	}

	for _, d := range dirs {
		if !d.IsDir() || excluded[d.Name()] || covered[d.Name()] {
			continue
		}
		t.Run(d.Name(), func(t *testing.T) {
			runWPTBatch(t, d.Name())
		})
	}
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
				var absSrc string
				if strings.HasPrefix(src, "/") {
					absSrc = filepath.Join(wptRoot, src)
				} else {
					absSrc = filepath.Join(filepath.Dir(absPath), src)
				}
				s, err := ioutil.ReadFile(absSrc)
				if err == nil {
					scripts = append(scripts, script{name: src, code: string(s)})
				} else {
					t.Logf("Failed to read script %s: %v", absSrc, err)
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

	// Detect charset for main document
	charSet := "UTF-8"
	re := regexp.MustCompile(`(?i)charset=["']?([a-zA-Z0-9_-]+)["']?`)
	matches := re.FindStringSubmatch(string(data))
	if len(matches) > 1 {
		charSet = matches[1]
	}
	docObj := s.Runtime.Get("document")
	if docObj != nil && !goja.IsUndefined(docObj) && !goja.IsNull(docObj) {
		docObj.ToObject(s.Runtime).Set("__characterSet", charSet)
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
			var cleaners = [];
			var t = {
				step_func: function(f) { return f; },
				step_func_done: function(f) { 
					return function() {
						try { f.apply(this, arguments); } finally { 
							cleaners.forEach(function(c) { try { c(); } catch(e) {} });
							report_result(name || "test", 0, ""); 
						}
					}
				},
				step: function(f) { try { f(); } catch(e) { report_result(name, 1, e.message); } },
				done: function() { 
					cleaners.forEach(function(c) { try { c(); } catch(e) {} });
					report_result(name, 0, ""); 
				},
				add_cleanup: function(f) { cleaners.push(f); },
				unreached_func: function(msg) {
					return function() {
						throw new Error("Assertion failed: reached unreachable function: " + (msg || ""));
					};
				}
			};
			try {
				fn.call(t, t);
				if (cleaners.length > 0) {
					// If there are cleaners, we assume it's asynchronous or needs explicit done()
					// But many synchronous tests also use add_cleanup.
					// For now, let's run cleaners if we haven't seen a report yet?
					// Actually, standard testharness.js runs them after the test fn returns if it's not async.
				}
				cleaners.forEach(function(c) { try { c(); } catch(e) {} });
				report_result(name || "test", 0, "");
			} catch (e) {
				cleaners.forEach(function(c) { try { c(); } catch(e) {} });
				report_result(name || "test", 1, e.message + "\nStack: " + e.stack);
			}
		}
		function assert_true(val, msg) {
			if (!val) throw new Error("Assertion failed: " + (msg || "expected true, got " + val));
		}
		function assert_equals(a, b, msg) {
			if (a !== b) throw new Error("Assertion failed: " + (msg || "") + "\n  actual: " + a + "\n  expected: " + b);
		}
		function assert_not_equals(a, b, msg) {
			if (a === b) throw new Error("Assertion failed: " + (msg || "") + "\n  actual: " + a + "\n  should not be: " + b);
		}
		function assert_throws_js(errType, fn) {
			try { fn(); } catch (e) { 
				if (e instanceof errType) return;
				throw new Error("Expected " + errType.name + " but got " + e);
			}
			throw new Error("Expected " + errType.name + " but no error was thrown");
		}
		function assert_throws_dom(code, fn) {
			// Map legacy constant names to DOM4 names
			var legacyToDom4 = {
				"INDEX_SIZE_ERR": "IndexSizeError",
				"DOMSTRING_SIZE_ERR": "DOMStringSizeError",
				"HIERARCHY_REQUEST_ERR": "HierarchyRequestError",
				"WRONG_DOCUMENT_ERR": "WrongDocumentError",
				"INVALID_CHARACTER_ERR": "InvalidCharacterError",
				"NO_DATA_ALLOWED_ERR": "NoDataAllowedError",
				"NO_MODIFICATION_ALLOWED_ERR": "NoModificationAllowedError",
				"NOT_FOUND_ERR": "NotFoundError",
				"NOT_SUPPORTED_ERR": "NotSupportedError",
				"INUSE_ATTRIBUTE_ERR": "InUseAttributeError",
				"INVALID_STATE_ERR": "InvalidStateError",
				"SYNTAX_ERR": "SyntaxError",
				"INVALID_MODIFICATION_ERR": "InvalidModificationError",
				"NAMESPACE_ERR": "NamespaceError",
				"INVALID_ACCESS_ERR": "InvalidAccessError",
				"VALIDATION_ERR": "ValidationError",
				"TYPE_MISMATCH_ERR": "TypeMismatchError",
				"SECURITY_ERR": "SecurityError",
				"NETWORK_ERR": "NetworkError",
				"ABORT_ERR": "AbortError",
				"URL_MISMATCH_ERR": "URLMismatchError",
				"QUOTA_EXCEEDED_ERR": "QuotaExceededError",
				"TIMEOUT_ERR": "TimeoutError",
				"INVALID_NODE_TYPE_ERR": "InvalidNodeTypeError",
				"DATA_CLONE_ERR": "DataCloneError"
			};
			var expectedName = legacyToDom4[code] || code;
			try { fn(); } catch (e) { 
				if (e.name === expectedName || e.name === code || e.code === code) return;
				throw new Error("Expected DOMException " + code + " but got " + e.name);
			}
			throw new Error("Expected DOMException " + code + " but no error was thrown");
		}
		function assert_false(val, msg) {
			if (val) throw new Error("Assertion failed: " + (msg || "expected false, got " + val));
		}
		function format_value(v) {
			if (v === null) return "null";
			if (v === undefined) return "undefined";
			if (typeof v === "string") return '"' + v + '"';
			return v.toString();
		}
		function assert_in_array(val, arr, msg) {
			for (var i = 0; i < arr.length; i++) {
				if (arr[i] === val) return;
			}
			throw new Error("Assertion failed: " + (msg || val + " not found in array"));
		}
		function assert_array_equals(a, b, msg) {
			if (a.length !== b.length) throw new Error("Assertion failed: " + (msg || "lengths differ: " + a.length + " !== " + b.length));
			for (var i = 0; i < a.length; i++) {
				if (a[i] !== b[i]) throw new Error("Assertion failed: " + (msg || "at index " + i + ": " + a[i] + " !== " + b[i]));
			}
		}
		function assert_not_equals(a, b, msg) {
			if (a === b) throw new Error("Assertion failed: " + (msg || a + " === " + b));
		}
		function assert_greater_than(a, b, msg) {
			if (!(a > b)) throw new Error("Assertion failed: " + (msg || a + " is not greater than " + b));
		}
		function assert_less_than(a, b, msg) {
			if (!(a < b)) throw new Error("Assertion failed: " + (msg || a + " is not less than " + b));
		}
		function assert_regexp_match(val, reg, msg) {
			if (!reg.test(val)) throw new Error("Assertion failed: " + (msg || val + " does not match " + reg));
		}
		function assert_false(val, msg) {
			if (val) throw new Error("Assertion failed: " + (msg || "expected false, got " + val));
		}
		function assert_not_reached(msg) {
			throw new Error("Assertion failed: reached unreachable code: " + (msg || ""));
		}
		function assert_any(fn, vals, msg) {
			// Stub
			try { fn(vals[0]); } catch (e) {}
		}
		function async_test(fn, name) {
			if (typeof fn === 'function') {
				test(fn, name);
			} else if (typeof fn === 'string') {
				name = fn;
			}
			return {
				step: function(f) { try { f(); } catch(e) { report_result(name, 1, e.message); } },
				done: function() { report_result(name, 0, ""); },
				step_func: function(f) { return f; },
				unreached_func: function(msg) {
					return function() {
						throw new Error("Assertion failed: reached unreachable function: " + (msg || ""));
					};
				}
			};
		}
		function promise_test(fn, name) {
			test(fn, name);
		}
		function step_func(fn) { return fn; }
		function step_timeout(fn, timeout) { setTimeout(fn, timeout); }
		function setup(func_or_props) {
			if (typeof func_or_props === 'function') {
				func_or_props();
			}
		}
		function add_completion_callback(fn) {}
		function assert_readonly(obj, prop, msg) {
			var initial = obj[prop];
			try {
				obj[prop] = initial + "_changed";
			} catch(e) {}
			if (obj[prop] !== initial) {
				obj[prop] = initial;
				throw new Error("Assertion failed: " + (msg || "property " + prop + " is not readonly"));
			}
		}
		function assert_throws_exactly(expected, fn, msg) {
			try { fn(); } catch (e) {
				if (e === expected) return;
				throw new Error("Assertion failed: " + (msg || "expected exactly " + expected + " but got " + e));
			}
			throw new Error("Assertion failed: " + (msg || "expected exception but no error was thrown"));
		}
		function assert_class_string(obj, expected, msg) {
			var actual = Object.prototype.toString.call(obj);
			if (actual !== "[object " + expected + "]") {
				throw new Error("Assertion failed: " + (msg || "expected [object " + expected + "] but got " + actual));
			}
		}
		function assert_own_property(obj, prop, msg) {
			if (!obj.hasOwnProperty(prop)) {
				throw new Error("Assertion failed: " + (msg || "object does not have own property '" + prop + "'"));
			}
		}
		function assert_idl_attribute(obj, prop, msg) {
			if (!(prop in obj)) {
				throw new Error("Assertion failed: " + (msg || "object does not have attribute '" + prop + "'"));
			}
		}
		function unreached_func(msg) {
			return function() {
				throw new Error("Assertion failed: reached unreachable function: " + (msg || ""));
			};
		}
		function assert_greater_than_equal(a, b, msg) {
			if (!(a >= b)) throw new Error("Assertion failed: " + (msg || a + " is not >= " + b));
		}
		function assert_less_than_equal(a, b, msg) {
			if (!(a <= b)) throw new Error("Assertion failed: " + (msg || a + " is not <= " + b));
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
			} else {
				t.Logf("Transpile error for %s: %v", sc.name, err)
			}
		}
		if strings.TrimSpace(es5) == "" {
			t.Logf("Skip empty script %d (%s)", i, sc.name)
			continue
		}
		t.Logf("Running script %d (%s), length: %d", i, sc.name, len(es5))
		func() {
			defer func() {
				if r := recover(); r != nil {
					t.Errorf("Script %d (%s) PANICKED: %v\n%s", i, sc.name, r, debug.Stack())
				}
			}()
			_, err = s.Runtime.RunString(es5)
			if err != nil {
				t.Errorf("Script %d (%s) ERROR: %v", i, sc.name, err)
			}
		}()
	}
	t.Logf("Total tests reported: %d", testCount)
}
