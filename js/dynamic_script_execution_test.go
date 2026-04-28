package js

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"testing"

	"github.com/psilva261/mycel"
	"github.com/psilva261/mycel/nodes"
	"github.com/psilva261/mycel/style"
	"golang.org/x/net/html"
)

type dynamicScriptFetcher struct {
	base  *url.URL
	files map[string]string
}

func (f *dynamicScriptFetcher) Ctx() context.Context { return context.Background() }
func (f *dynamicScriptFetcher) Origin() *url.URL     { return f.base }
func (f *dynamicScriptFetcher) Cookie() string       { return "" }
func (f *dynamicScriptFetcher) SetCookie(string)     {}
func (f *dynamicScriptFetcher) Navigate(string)      {}
func (f *dynamicScriptFetcher) PostMessage(interface{}, string) {
}
func (f *dynamicScriptFetcher) SetOpener(mycel.Fetcher)  {}
func (f *dynamicScriptFetcher) GetOpener() mycel.Fetcher { return nil }
func (f *dynamicScriptFetcher) OpenWindow(string) (mycel.Fetcher, error) {
	return nil, nil
}
func (f *dynamicScriptFetcher) Close() error { return nil }
func (f *dynamicScriptFetcher) Fetch(method string, u *url.URL, body []byte, headers map[string]string) ([]byte, mycel.ContentType, int, string, error) {
	buf, ct, err := f.Get(u)
	if err != nil {
		return nil, mycel.ContentType{}, 404, "Not Found", err
	}
	return buf, ct, 200, "OK", nil
}
func (f *dynamicScriptFetcher) LinkedUrl(raw string) (*url.URL, error) {
	return f.base.Parse(raw)
}
func (f *dynamicScriptFetcher) Get(u *url.URL) ([]byte, mycel.ContentType, error) {
	code, ok := f.files[u.String()]
	if !ok {
		return nil, mycel.ContentType{}, fmt.Errorf("missing script url: %s", u)
	}
	return []byte(code), mycel.ContentType{MediaType: "application/javascript", Params: map[string]string{"charset": "utf-8"}}, nil
}

func newJSWithFetcher(t *testing.T, f mycel.Fetcher) *JS {
	t.Helper()
	doc, err := html.Parse(strings.NewReader("<html><body><div id='mount'></div></body></html>"))
	if err != nil {
		t.Fatalf("parse html: %v", err)
	}
	nt := nodes.NewNodeTree(doc, style.Map{}, nil, nil)
	js, _, _, err := Start(f, nt)
	if err != nil {
		t.Fatalf("Start error: %v", err)
	}
	return js
}

func TestDynamicExternalScriptExecutesOnAppendChild(t *testing.T) {
	base, _ := url.Parse("https://example.com/page")
	f := &dynamicScriptFetcher{
		base: base,
		files: map[string]string{
			"https://example.com/dyn.js": `window.__dynLoaded = "ok";`,
		},
	}
	js := newJSWithFetcher(t, f)
	defer js.Stop()

	v, err := js.Runtime.RunString(`(() => {
		const s = document.createElement("script");
		s.src = "/dyn.js";
		document.body.appendChild(s);
		return window.__dynLoaded || "";
	})()`)
	if err != nil {
		t.Fatalf("RunString failed: %v", err)
	}
	if got := v.String(); got != "ok" {
		t.Fatalf("external dynamic script not executed, got %q", got)
	}
}

func TestDynamicScriptFromDetachedSubtreeExecutesWhenConnectedOnce(t *testing.T) {
	base, _ := url.Parse("https://example.com/page")
	f := &dynamicScriptFetcher{
		base:  base,
		files: map[string]string{},
	}
	js := newJSWithFetcher(t, f)
	defer js.Stop()

	v, err := js.Runtime.RunString(`(() => {
		const holder = document.createElement("div");
		const s = document.createElement("script");
		s.textContent = 'window.__nestedRuns = (window.__nestedRuns || 0) + 1;';
		holder.appendChild(s); // detached: should not execute yet
		const before = window.__nestedRuns || 0;
		document.body.appendChild(holder); // now connected: execute once
		document.body.appendChild(holder); // move/reappend: should not execute again
		return [before, window.__nestedRuns || 0].join(",");
	})()`)
	if err != nil {
		t.Fatalf("RunString failed: %v", err)
	}
	if got := v.String(); got != "0,1" {
		t.Fatalf("detached/connected dynamic script execution mismatch: %q", got)
	}
}

func TestDynamicDeferredScriptRunsOnCompleteLoading(t *testing.T) {
	base, _ := url.Parse("https://example.com/page")
	f := &dynamicScriptFetcher{
		base:  base,
		files: map[string]string{},
	}
	js := newJSWithFetcher(t, f)
	defer js.Stop()

	v, err := js.Runtime.RunString(`(() => {
		const s = document.createElement("script");
		s.defer = true;
		s.textContent = "window.__deferRuns = (window.__deferRuns || 0) + 1;";
		document.body.appendChild(s);
		return window.__deferRuns || 0;
	})()`)
	if err != nil {
		t.Fatalf("RunString failed: %v", err)
	}
	if got := v.String(); got != "0" {
		t.Fatalf("deferred script should not run during loading, got %q", got)
	}

	js.CompleteLoading()

	v, err = js.Runtime.RunString(`String(window.__deferRuns || 0)`)
	if err != nil {
		t.Fatalf("RunString failed after CompleteLoading: %v", err)
	}
	if got := v.String(); got != "1" {
		t.Fatalf("deferred script did not run on CompleteLoading, got %q", got)
	}
}

func TestDynamicScriptExecutesAfterSrcSetPostInsertion(t *testing.T) {
	base, _ := url.Parse("https://example.com/page")
	f := &dynamicScriptFetcher{
		base: base,
		files: map[string]string{
			"https://example.com/later.js": `window.__laterLoaded = "ok";`,
		},
	}
	js := newJSWithFetcher(t, f)
	defer js.Stop()

	v, err := js.Runtime.RunString(`(() => {
		const s = document.createElement("script");
		document.body.appendChild(s); // inserted without source
		const before = window.__laterLoaded || "";
		s.src = "/later.js"; // should still execute
		return [before, window.__laterLoaded || ""].join(",");
	})()`)
	if err != nil {
		t.Fatalf("RunString failed: %v", err)
	}
	if got := v.String(); got != ",ok" {
		t.Fatalf("script src set after insertion was not executed: %q", got)
	}
}

func TestDynamicExternalScriptDispatchesLoadEvent(t *testing.T) {
	base, _ := url.Parse("https://example.com/page")
	f := &dynamicScriptFetcher{
		base: base,
		files: map[string]string{
			"https://example.com/good.js": `window.__loadEventValue = "ran";`,
		},
	}
	js := newJSWithFetcher(t, f)
	defer js.Stop()

	v, err := js.Runtime.RunString(`(() => {
		const s = document.createElement("script");
		let seen = 0;
		s.addEventListener("load", () => { seen = 1; });
		s.src = "/good.js";
		document.body.appendChild(s);
		return [seen, window.__loadEventValue || ""].join(",");
	})()`)
	if err != nil {
		t.Fatalf("RunString failed: %v", err)
	}
	if got := v.String(); got != "1,ran" {
		t.Fatalf("load event not dispatched as expected: %q", got)
	}
}

func TestDynamicExternalScriptDispatchesErrorEventOnFetchFailure(t *testing.T) {
	base, _ := url.Parse("https://example.com/page")
	f := &dynamicScriptFetcher{
		base:  base,
		files: map[string]string{},
	}
	js := newJSWithFetcher(t, f)
	defer js.Stop()

	v, err := js.Runtime.RunString(`(() => {
		const s = document.createElement("script");
		let seen = 0;
		s.addEventListener("error", () => { seen = 1; });
		s.src = "/missing.js";
		document.body.appendChild(s);
		return String(seen);
	})()`)
	if err != nil {
		t.Fatalf("RunString failed: %v", err)
	}
	if got := v.String(); got != "1" {
		t.Fatalf("error event not dispatched for failed script fetch: %q", got)
	}
}

func TestInsertAdjacentHTMLDoesNotExecuteInlineScripts(t *testing.T) {
	js := newExpandedTestJS(t)
	defer js.Stop()

	v, err := js.Runtime.RunString(`(() => {
		window.__insertHTMLScript = 0;
		const d = document.createElement("div");
		document.body.appendChild(d);
		d.insertAdjacentHTML("beforeend", "<script>window.__insertHTMLScript = 1<\/script>");
		return String(window.__insertHTMLScript);
	})()`)
	if err != nil {
		t.Fatalf("RunString failed: %v", err)
	}
	if got := v.String(); got != "0" {
		t.Fatalf("insertAdjacentHTML executed inline script unexpectedly: %q", got)
	}
}

func TestInnerHTMLDoesNotExecuteInlineScripts(t *testing.T) {
	js := newExpandedTestJS(t)
	defer js.Stop()

	v, err := js.Runtime.RunString(`(() => {
		window.__innerHTMLScript = 0;
		const d = document.createElement("div");
		document.body.appendChild(d);
		d.innerHTML = "<script>window.__innerHTMLScript = 1<\/script>";
		return String(window.__innerHTMLScript);
	})()`)
	if err != nil {
		t.Fatalf("RunString failed: %v", err)
	}
	if got := v.String(); got != "0" {
		t.Fatalf("innerHTML executed inline script unexpectedly: %q", got)
	}
}
