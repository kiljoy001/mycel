package js

import (
	"context"
	"net/url"
	"strings"
	"testing"

	"github.com/psilva261/mycel"
	"github.com/psilva261/mycel/nodes"
	"github.com/psilva261/mycel/style"
	"golang.org/x/net/html"
)

type domBasicsFetcher struct {
	cookie string
}

func (f *domBasicsFetcher) Get(u *url.URL) ([]byte, mycel.ContentType, error) {
	return nil, mycel.ContentType{}, nil
}
func (f *domBasicsFetcher) LinkedUrl(addr string) (*url.URL, error) {
	return url.Parse(addr)
}
func (f *domBasicsFetcher) Origin() *url.URL {
	u, _ := url.Parse("http://example.com/")
	return u
}
func (f *domBasicsFetcher) Ctx() context.Context {
	return context.Background()
}
func (f *domBasicsFetcher) Cookie() string {
	return f.cookie
}
func (f *domBasicsFetcher) SetCookie(s string) {
	f.cookie = s
}
func (f *domBasicsFetcher) Fetch(method string, u *url.URL, body []byte, headers map[string]string) (buf []byte, contentType mycel.ContentType, status int, statusText string, err error) {
	return nil, mycel.ContentType{}, 200, "OK", nil
}

func (f *domBasicsFetcher) OpenWindow(url string) (mycel.Fetcher, error) { return nil, nil }
func (f *domBasicsFetcher) Navigate(url string)                          {}
func (f *domBasicsFetcher) PostMessage(msg interface{}, origin string)   {}
func (f *domBasicsFetcher) SetOpener(f2 mycel.Fetcher)                   {}
func (f *domBasicsFetcher) GetOpener() mycel.Fetcher                     { return nil }
func (f *domBasicsFetcher) Close() error {
	return nil
}

func TestDomBasics(t *testing.T) {
	h := `
		<html>
		<head><title>Old Title</title></head>
		<body>
			<a href="/link1">Link 1</a>
			<a href="/link2">Link 2</a>
			<img src="/img1.png">
			<form id="f1"></form>
			<script>console.log("hi")</script>
			<div id="target">Target</div>
		</body>
		</html>
	`
	doc, _ := html.Parse(strings.NewReader(h))
	nt := nodes.NewNodeTree(doc, style.Map{}, make(map[*html.Node]style.Map), nil)
	fetcher := &domBasicsFetcher{cookie: "user=scott"}
	js, _, _, err := Start(fetcher, nt)
	if err != nil {
		t.Fatal(err)
	}
	js.Referrer = "http://google.com/"

	scripts := []string{
		`
		// Metadata
		if (document.cookie !== "user=scott") throw "cookie fail: " + document.cookie;
		document.cookie = "session=123";
		if (document.referrer !== "http://google.com/") throw "referrer fail: " + document.referrer;
		
		if (document.title !== "Old Title") throw "title get fail: " + document.title;
		document.title = "New Title";
		if (document.title !== "New Title") throw "title set fail: " + document.title;

		// Collections
		if (document.links.length !== 2) throw "links length fail: " + document.links.length;
		if (document.images.length !== 1) throw "images length fail: " + document.images.length;
		if (document.scripts.length !== 1) throw "scripts length fail: " + document.scripts.length;
		if (document.forms.length !== 1) throw "forms length fail: " + document.forms.length;

		// Active Element
		const target = document.getElementById("target");
		// A plain div is not focusable; only elements with tabindex (or
		// naturally focusable controls) can become the active element.
		target.focus();
		if (document.activeElement === target) throw "non-focusable div became active";
		target.setAttribute("tabindex", "0");
		target.focus();
		if (document.activeElement !== target) throw "activeElement focus fail";
		target.blur();
		if (document.activeElement === target) throw "activeElement blur fail";

		// MutationObserver
		var mutationCount = 0;
		const observer = new MutationObserver((mutations) => {
			mutationCount += mutations.length;
		});
		observer.observe(target, { childList: true });
		target.appendChild(document.createTextNode(" New Content"));
		
		// CSSStyleSheet
		const sheet = new CSSStyleSheet();
		sheet.insertRule("#target { color: red; }", 0);
		if (sheet.cssRules.length !== 1) throw "cssRules length fail";
		if (sheet.cssRules[0].cssText !== "#target { color: red; }") throw "cssRules content fail";
		`,
	}

	for _, s := range scripts {
		_, err := js.Runtime.RunString(s)
		if err != nil {
			t.Errorf("Script error: %v", err)
		}
	}

	// Process queued jobs (MutationObserver, focus events, etc.)
L:
	for {
		select {
		case job := <-js.jobQueue:
			job()
		default:
			break L
		}
	}

	// Verify MutationObserver count
	countVal := js.Runtime.Get("mutationCount")
	if countVal == nil || countVal.ToInteger() != 1 {
		t.Errorf("MutationObserver count fail: %v", countVal)
	}

	if fetcher.cookie != "session=123" {
		t.Errorf("cookie persist fail: %v", fetcher.cookie)
	}

	// Check title update in DOM
	title := nt.Find("title")
	if title == nil || title.InnerText() != "New Title" {
		t.Errorf("DOM title update fail")
	}
}
