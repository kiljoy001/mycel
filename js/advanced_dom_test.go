package js

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/dop251/goja"
	"github.com/psilva261/mycel"
	"github.com/psilva261/mycel/nodes"
	"github.com/psilva261/mycel/style"
	"golang.org/x/net/html"
)

type advancedDomFetcher struct {
	responses map[string]string
}

func (f *advancedDomFetcher) Get(u *url.URL) ([]byte, mycel.ContentType, error) {
	if res, ok := f.responses[u.String()]; ok {
		return []byte(res), mycel.ContentType{}, nil
	}
	return nil, mycel.ContentType{}, fmt.Errorf("404")
}
func (f *advancedDomFetcher) Fetch(method string, u *url.URL, body []byte, headers map[string]string) (buf []byte, contentType mycel.ContentType, status int, statusText string, err error) {
	buf, contentType, err = f.Get(u)
	status = 200
	statusText = "OK"
	if err != nil {
		status = 404
		statusText = "Not Found"
	}
	return
}
func (f *advancedDomFetcher) LinkedUrl(addr string) (*url.URL, error) {
	return url.Parse("http://localhost/" + addr)
}
func (f *advancedDomFetcher) Origin() *url.URL {
	u, _ := url.Parse("http://localhost/")
	return u
}
func (f *advancedDomFetcher) Ctx() context.Context {
	return context.Background()
}
func (f *advancedDomFetcher) Cookie() string     { return "" }
func (f *advancedDomFetcher) SetCookie(s string) {}

func (f *advancedDomFetcher) OpenWindow(url string) (mycel.Fetcher, error) { return nil, nil }
func (f *advancedDomFetcher) Navigate(url string)                          {}
func (f *advancedDomFetcher) PostMessage(msg interface{}, origin string)   {}
func (f *advancedDomFetcher) SetOpener(f2 mycel.Fetcher)                   {}
func (f *advancedDomFetcher) GetOpener() mycel.Fetcher                     { return nil }
func (f *advancedDomFetcher) Close() error {
	return nil
}

func TestAdvancedDom(t *testing.T) {
	h := `<html><body><div id="p"><span id="c">Hello</span></div></body></html>`
	doc, _ := html.Parse(strings.NewReader(h))
	root := nodes.NewNodeTree(doc, style.Map{}, make(map[*html.Node]style.Map), nil)
	fetcher := &advancedDomFetcher{
		responses: map[string]string{
			"http://localhost/api": "ok",
		},
	}
	js, _, _, _ := Start(fetcher, root)
	js.Width = 1024
	js.Height = 768

	scripts := []string{
		`
		var p = document.getElementById("p");
		var c = document.getElementById("c");
		
		// Node traversal
		window.parentElemOk = c.parentElement === p;
		window.isSameOk = c.isSameNode(c) && !c.isSameNode(p);
		
		// Dimensions
		window.dimensionsOk = window.innerWidth === 1024 && window.innerHeight === 768;
		
		// Timers
		window.intervalCount = 0;
		var id = setInterval(function() {
			window.intervalCount++;
			if (window.intervalCount >= 2) {
				clearInterval(id);
			}
		}, 10);
		
		// Fetch
		window.fetchOk = false;
		fetch("api").then(function(r) {
			window.fetchOk = r.ok && r.status === 200;
		});
		
		// Events
		window.pathOk = false;
		window.pathLen = 0;
		p.addEventListener("test", function(e) {
			var path = e.composedPath();
			window.pathLen = path.length;
			// Chromium's path is [p, body, html, document, window].
			window.pathOk = path.length >= 3 && path[0] === p && path[path.length-1] === window;
		}, { bubbles: true });

		// Trigger event from JS
		var ev = new Event("test", { bubbles: true });
		p.dispatchEvent(ev);
		`,
	}

	for _, s := range scripts {
		_, err := js.Runtime.RunString(s)
		if err != nil {
			t.Fatalf("Script error: %v", err)
		}
	}

	// Wait for timers and promises
	timeout := time.After(2 * time.Second)
	for {
		select {
		case job := <-js.jobQueue:
			job()
		case <-time.After(50 * time.Millisecond):
			// Check if we are done
			count := js.Runtime.Get("intervalCount").ToInteger()
			fetchOk := js.Runtime.Get("fetchOk").ToBoolean()
			pathOk := js.Runtime.Get("pathOk").ToBoolean()
			if count >= 2 && fetchOk && pathOk {
				goto Done
			}
		case <-timeout:
			t.Errorf("Timeout waiting for async jobs (intervalCount=%v, fetchOk=%v, pathOk=%v, pathLen=%v)",
				js.Runtime.Get("intervalCount"), js.Runtime.Get("fetchOk"), js.Runtime.Get("pathOk"), js.Runtime.Get("pathLen"))
			goto Done
		}
	}

Done:
	checks := map[string]goja.Value{
		"parentElemOk": js.Runtime.Get("parentElemOk"),
		"isSameOk":     js.Runtime.Get("isSameOk"),
		"dimensionsOk": js.Runtime.Get("dimensionsOk"),
		"fetchOk":      js.Runtime.Get("fetchOk"),
		"pathOk":       js.Runtime.Get("pathOk"),
	}

	for name, val := range checks {
		if val == nil || !val.ToBoolean() {
			t.Errorf("%s fail: %v", name, val)
		}
	}

	fmt.Printf("Phase 12 Verification Passed\n")
}
