package js

import (
	"context"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/psilva261/mycel"
	"github.com/psilva261/mycel/nodes"
	"github.com/psilva261/mycel/style"
	"golang.org/x/net/html"
)

type domGapFetcher struct {
	origin    *url.URL
	cookie    string
	responses map[string]string
}

func (f *domGapFetcher) Ctx() context.Context { return context.Background() }
func (f *domGapFetcher) Origin() *url.URL     { return f.origin }
func (f *domGapFetcher) LinkedUrl(addr string) (*url.URL, error) {
	return f.origin.Parse(addr)
}
func (f *domGapFetcher) Get(u *url.URL) ([]byte, mycel.ContentType, error) {
	if f.responses != nil {
		if body, ok := f.responses[u.Path]; ok {
			ct, _ := mycel.NewContentType("text/css", u)
			return []byte(body), ct, nil
		}
	}
	return nil, mycel.ContentType{}, nil
}
func (f *domGapFetcher) Fetch(method string, u *url.URL, body []byte, headers map[string]string) (buf []byte, contentType mycel.ContentType, status int, statusText string, err error) {
	return nil, mycel.ContentType{}, 200, "OK", nil
}
func (f *domGapFetcher) Cookie() string                               { return f.cookie }
func (f *domGapFetcher) SetCookie(s string)                           { f.cookie = s }
func (f *domGapFetcher) OpenWindow(url string) (mycel.Fetcher, error) { return nil, nil }
func (f *domGapFetcher) Navigate(url string)                          {}
func (f *domGapFetcher) PostMessage(msg interface{}, origin string)   {}
func (f *domGapFetcher) SetOpener(f2 mycel.Fetcher)                   {}
func (f *domGapFetcher) GetOpener() mycel.Fetcher                     { return nil }
func (f *domGapFetcher) Close() error                                 { return nil }

func newDomGapTestJS(t *testing.T, f mycel.Fetcher) *JS {
	t.Helper()
	doc, err := html.Parse(strings.NewReader("<html><head></head><body></body></html>"))
	if err != nil {
		t.Fatalf("parse html: %v", err)
	}
	nt := nodes.NewNodeTree(doc, style.Map{}, nil, nil)
	js, _, _, err := Start(f, nt)
	if err != nil {
		t.Fatalf("start js: %v", err)
	}
	return js
}

func TestDisabledElementsDoNotReceiveFocus(t *testing.T) {
	js := newExpandedTestJS(t)
	defer js.Stop()

	if _, err := js.Runtime.RunString(`
		const tags = ["button", "input", "select", "textarea", "optgroup", "option", "fieldset"];
		for (const tag of tags) {
			const el = document.createElement(tag);
			el.disabled = true;
			document.body.appendChild(el);
			el.focus();
			if (document.activeElement !== document.body) {
				throw new Error(tag + " should not receive focus while disabled");
			}
		}
		const ok = document.createElement("input");
		document.body.appendChild(ok);
		ok.focus();
		if (document.activeElement !== ok) {
			throw new Error("enabled control should receive focus");
		}
	`); err != nil {
		t.Fatalf("script failed: %v", err)
	}
}

func TestCustomElementsRegistryBasics(t *testing.T) {
	js := newExpandedTestJS(t)
	defer js.Stop()

	if _, err := js.Runtime.RunString(`
		if (typeof customElements !== "object") throw new Error("customElements missing");
		if (customElements.get("x-sample") !== undefined) throw new Error("unexpected registry hit");
		window.__defined = false;
		customElements.whenDefined("x-sample").then(() => { window.__defined = true; });
		class XSample extends HTMLElement {}
		customElements.define("x-sample", XSample);
		if (customElements.get("x-sample") !== XSample) throw new Error("registry get mismatch");
	`); err != nil {
		t.Fatalf("script failed: %v", err)
	}

	if _, err := js.Runtime.RunString(`Promise.resolve().then(() => {});`); err != nil {
		t.Fatalf("flush promise setup failed: %v", err)
	}

	if ok, err := js.Runtime.RunString(`window.__defined === true`); err != nil {
		t.Fatalf("read __defined failed: %v", err)
	} else if !ok.ToBoolean() {
		t.Fatalf("whenDefined promise did not resolve")
	}
}

func TestStyleSheetListIsIterableAndDetachedStyleSheetIsNull(t *testing.T) {
	js := newExpandedTestJS(t)
	defer js.Stop()

	if _, err := js.Runtime.RunString(`
		const detached = document.createElement("style");
		if (detached.sheet !== null) throw new Error("detached style.sheet should be null");
		if (detached.media !== "") throw new Error("default style.media should be empty string");
		detached.media = "screen";
		if (detached.media !== "screen") throw new Error("style.media reflection failed");

		const s1 = document.createElement("style");
		s1.textContent = "body { color: red; }";
		document.head.appendChild(s1);
		const s2 = document.createElement("style");
		s2.textContent = "p { color: blue; }";
		document.head.appendChild(s2);

		let count = 0;
		for (const sheet of document.styleSheets) {
			if (!sheet) throw new Error("iterated sheet should be truthy");
			count++;
		}
		if (count !== document.styleSheets.length) {
			throw new Error("iterator count mismatch");
		}
		if ([...document.styleSheets].length !== document.styleSheets.length) {
			throw new Error("spread should work on StyleSheetList");
		}
	`); err != nil {
		t.Fatalf("script failed: %v", err)
	}
}

func TestBaseElementAffectsURLResolution(t *testing.T) {
	origin, _ := url.Parse("https://site.test/app/index.html")
	js := newDomGapTestJS(t, &domGapFetcher{origin: origin})
	defer js.Stop()

	if _, err := js.Runtime.RunString(`
		const base = document.createElement("base");
		if (base.href !== "https://site.test/app/index.html") {
			throw new Error("empty base.href should fall back to document URL: " + base.href);
		}
		if (document.URL !== "https://site.test/app/index.html") {
			throw new Error("document.URL should expose the document address: " + document.URL);
		}
		if (document.documentURI !== document.URL) {
			throw new Error("documentURI should mirror document.URL");
		}
		base.href = "https://cdn.example/assets/";
		document.head.appendChild(base);
		if (document.baseURI !== "https://cdn.example/assets/") {
			throw new Error("baseURI should reflect first <base href>: " + document.baseURI);
		}
		if (document.URL !== "https://site.test/app/index.html") {
			throw new Error("document.URL should not change when <base href> changes: " + document.URL);
		}

		const img = document.createElement("img");
		img.src = "hero.png";
		document.body.appendChild(img);
		if (img.src !== "https://cdn.example/assets/hero.png") {
			throw new Error("base URL was not applied to img.src: " + img.src);
		}

		const script = document.createElement("script");
		script.src = "bundle.js";
		if (script.src !== "https://cdn.example/assets/bundle.js") {
			throw new Error("base URL was not applied to script.src: " + script.src);
		}

		base.setAttribute("href", "javascript:alert(1)");
		img.src = "fallback.png";
		if (img.src !== "https://site.test/app/fallback.png") {
			throw new Error("unsafe base href should fall back to document URL: " + img.src);
		}

		base.setAttribute("href", "//test:test");
		if (base.href !== "//test:test") {
			throw new Error("invalid base href should reflect raw value: " + base.href);
		}
	`); err != nil {
		t.Fatalf("script failed: %v", err)
	}
}

func TestComputedStyleColorUsesLegacySerialization(t *testing.T) {
	js := newExpandedTestJS(t)
	defer js.Stop()

	if _, err := js.Runtime.RunString(`
		const p = document.createElement("p");
		document.body.appendChild(p);
		if (getComputedStyle(p).color !== "rgb(0, 0, 0)") {
			throw new Error("default computed color should be rgb(0, 0, 0): " + getComputedStyle(p).color);
		}
		p.style.color = "purple";
		if (getComputedStyle(p).color !== "rgb(128, 0, 128)") {
			throw new Error("computed color should use legacy rgb() commas: " + getComputedStyle(p).color);
		}
	`); err != nil {
		t.Fatalf("script failed: %v", err)
	}
}

func TestInitialStyleImportAppliesBeforeScripts(t *testing.T) {
	origin, _ := url.Parse("https://site.test/page.html")
	f := &domGapFetcher{
		origin: origin,
		responses: map[string]string{
			"/import.css": "h1 { color: purple; }",
		},
	}

	doc, err := html.Parse(strings.NewReader(`
		<html>
			<head><style>@import url('/import.css');</style></head>
			<body><h1>Title</h1></body>
		</html>`))
	if err != nil {
		t.Fatalf("parse html: %v", err)
	}
	nt := nodes.NewNodeTree(doc, style.Map{}, nil, nil)
	js, _, _, err := Start(f, nt)
	if err != nil {
		t.Fatalf("start js: %v", err)
	}
	defer js.Stop()

	if _, err := js.Runtime.RunString(`
		const h1 = document.querySelector("h1");
		if (getComputedStyle(h1).color !== "rgb(128, 0, 128)") {
			throw new Error("expected imported color to be applied: " + getComputedStyle(h1).color);
		}
	`); err != nil {
		t.Fatalf("script failed: %v", err)
	}
}

func TestInlineLinkOnloadAttributeRuns(t *testing.T) {
	origin, _ := url.Parse("https://site.test/page.html")
	js := newDomGapTestJS(t, &domGapFetcher{
		origin: origin,
		responses: map[string]string{
			"/ok.css": "body { color: green; }",
		},
	})
	defer js.Stop()

	if _, err := js.Runtime.RunString(`
		window.__inlineLoadFired = false;
		const link = document.createElement("link");
		link.rel = "stylesheet";
		link.href = "/ok.css";
		link.setAttribute("onload", "window.__inlineLoadFired = true;");
		document.head.appendChild(link);
	`); err != nil {
		t.Fatalf("script failed: %v", err)
	}
	// Resource load events are asynchronous in browsers.
	runJobs(js, 500*time.Millisecond)
	if v := js.Runtime.Get("__inlineLoadFired"); v == nil || !v.ToBoolean() {
		t.Fatalf("inline onload attribute should fire for stylesheet link")
	}
}
