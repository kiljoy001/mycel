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

type stylesheetFetcher struct {
	base  *url.URL
	files map[string]string
}

func (f *stylesheetFetcher) Ctx() context.Context { return context.Background() }
func (f *stylesheetFetcher) Origin() *url.URL     { return f.base }
func (f *stylesheetFetcher) Cookie() string       { return "" }
func (f *stylesheetFetcher) SetCookie(string)     {}
func (f *stylesheetFetcher) Navigate(string)      {}
func (f *stylesheetFetcher) PostMessage(interface{}, string) {
}
func (f *stylesheetFetcher) SetOpener(mycel.Fetcher)  {}
func (f *stylesheetFetcher) GetOpener() mycel.Fetcher { return nil }
func (f *stylesheetFetcher) OpenWindow(string) (mycel.Fetcher, error) {
	return nil, nil
}
func (f *stylesheetFetcher) Close() error { return nil }
func (f *stylesheetFetcher) Fetch(method string, u *url.URL, body []byte, headers map[string]string) ([]byte, mycel.ContentType, int, string, error) {
	buf, ct, err := f.Get(u)
	if err != nil {
		return nil, mycel.ContentType{}, 404, "Not Found", err
	}
	return buf, ct, 200, "OK", nil
}
func (f *stylesheetFetcher) LinkedUrl(raw string) (*url.URL, error) {
	return f.base.Parse(raw)
}
func (f *stylesheetFetcher) Get(u *url.URL) ([]byte, mycel.ContentType, error) {
	css, ok := f.files[u.String()]
	if !ok {
		return nil, mycel.ContentType{}, fmt.Errorf("missing stylesheet url: %s", u)
	}
	return []byte(css), mycel.ContentType{MediaType: "text/css", Params: map[string]string{"charset": "utf-8"}}, nil
}

func newStyleTestJS(t *testing.T, f mycel.Fetcher) *JS {
	t.Helper()
	doc, err := html.Parse(strings.NewReader("<html><head></head><body><div id='x'>x</div></body></html>"))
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

func TestDynamicStyleElementTriggersStyleReflow(t *testing.T) {
	js := newStyleTestJS(t, nil)
	defer js.Stop()

	v, err := js.Runtime.RunString(`(() => {
		const x = document.getElementById("x");
		const before = getComputedStyle(x).getPropertyValue("color");
		const st = document.createElement("style");
		st.textContent = "#x { color: rgb(1 2 3); }";
		document.head.appendChild(st);
		const after = getComputedStyle(x).getPropertyValue("color");
		return [before !== after, after].join("|");
	})()`)
	if err != nil {
		t.Fatalf("RunString failed: %v", err)
	}
	if got := v.String(); got != "true|rgb(1, 2, 3)" {
		t.Fatalf("unexpected reflow result: %q", got)
	}
}

func TestDynamicLinkStylesheetTriggersStyleReflow(t *testing.T) {
	base, _ := url.Parse("https://example.com/index.html")
	f := &stylesheetFetcher{
		base: base,
		files: map[string]string{
			"https://example.com/theme.css": `#x { color: rgb(4 5 6); }`,
		},
	}
	js := newStyleTestJS(t, f)
	defer js.Stop()

	v, err := js.Runtime.RunString(`(() => {
		const x = document.getElementById("x");
		const l = document.createElement("link");
		l.rel = "stylesheet";
		l.href = "/theme.css";
		document.head.appendChild(l);
		return getComputedStyle(x).getPropertyValue("color");
	})()`)
	if err != nil {
		t.Fatalf("RunString failed: %v", err)
	}
	if got := v.String(); got != "rgb(4, 5, 6)" {
		t.Fatalf("link stylesheet reflow mismatch: %q", got)
	}
}

func TestStyleSheetInsertRuleUpdatesComputedStyle(t *testing.T) {
	js := newStyleTestJS(t, nil)
	defer js.Stop()

	v, err := js.Runtime.RunString(`(() => {
		const x = document.getElementById("x");
		const st = document.createElement("style");
		document.head.appendChild(st);
		st.sheet.insertRule("#x { color: rgb(7 8 9); }", 0);
		return getComputedStyle(x).getPropertyValue("color");
	})()`)
	if err != nil {
		t.Fatalf("RunString failed: %v", err)
	}
	if got := v.String(); got != "rgb(7, 8, 9)" {
		t.Fatalf("insertRule did not update computed style: %q", got)
	}
}

func TestClassMutationRecalculatesStyles(t *testing.T) {
	js := newStyleTestJS(t, nil)
	defer js.Stop()

	v, err := js.Runtime.RunString(`(() => {
		const x = document.getElementById("x");
		const st = document.createElement("style");
		st.textContent = ".hot { color: rgb(10 11 12); }";
		document.head.appendChild(st);
		x.className = "hot";
		return getComputedStyle(x).getPropertyValue("color");
	})()`)
	if err != nil {
		t.Fatalf("RunString failed: %v", err)
	}
	if got := v.String(); got != "rgb(10, 11, 12)" {
		t.Fatalf("class mutation did not trigger style recalc: %q", got)
	}
}

func TestIDMutationRecalculatesStyles(t *testing.T) {
	js := newStyleTestJS(t, nil)
	defer js.Stop()

	v, err := js.Runtime.RunString(`(() => {
		const x = document.getElementById("x");
		const st = document.createElement("style");
		st.textContent = "#y { color: rgb(20 21 22); }";
		document.head.appendChild(st);
		x.id = "y";
		return getComputedStyle(x).getPropertyValue("color");
	})()`)
	if err != nil {
		t.Fatalf("RunString failed: %v", err)
	}
	if got := v.String(); got != "rgb(20, 21, 22)" {
		t.Fatalf("id mutation did not trigger style recalc: %q", got)
	}
}

func TestInlineStyleAttributeMutationRecalculatesStyles(t *testing.T) {
	js := newStyleTestJS(t, nil)
	defer js.Stop()

	v, err := js.Runtime.RunString(`(() => {
		const x = document.getElementById("x");
		x.setAttribute("style", "color: rgb(13 14 15)");
		return getComputedStyle(x).getPropertyValue("color");
	})()`)
	if err != nil {
		t.Fatalf("RunString failed: %v", err)
	}
	if got := v.String(); got != "rgb(13, 14, 15)" {
		t.Fatalf("inline style attribute mutation did not recalc: %q", got)
	}
}

func TestStylePropertySetterKeepsStyleAttributeContent(t *testing.T) {
	js := newStyleTestJS(t, nil)
	defer js.Stop()

	v, err := js.Runtime.RunString(`(() => {
		const x = document.getElementById("x");
		x.setAttribute("style", "color: green;");
		x.style.backgroundColor = "blue";
		const styleAttr = x.getAttribute("style") || "";
		const hasColor = styleAttr.includes("color: green");
		const hasBg = styleAttr.includes("background-color: blue");
		return [hasColor, hasBg].join("|");
	})()`)
	if err != nil {
		t.Fatalf("RunString failed: %v", err)
	}
	if got := v.String(); got != "true|true" {
		t.Fatalf("style property setter did not preserve style attribute content: %q", got)
	}
}
