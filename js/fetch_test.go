package js

import (
	"context"
	"net/url"
	"testing"
	"time"

	"github.com/dop251/goja"
	"github.com/psilva261/mycel"
	"github.com/psilva261/mycel/nodes"
	"github.com/psilva261/mycel/style"
	"golang.org/x/net/html"
)

type fetchMock struct{}

func (f *fetchMock) LinkedUrl(s string) (*url.URL, error) {
	return url.Parse(s)
}

func (f *fetchMock) Fetch(method string, u *url.URL, body []byte, headers map[string]string) ([]byte, mycel.ContentType, int, string, error) {
	if u.String() == "https://api.example.com/data.json" {
		return []byte(`{"hello": "world"}`), mycel.ContentType{MediaType: "application/json"}, 200, "OK", nil
	}
	return []byte("not found"), mycel.ContentType{MediaType: "text/plain"}, 404, "Not Found", nil
}

func (f *fetchMock) Get(u *url.URL) ([]byte, mycel.ContentType, error) {
	buf, ct, _, _, err := f.Fetch("GET", u, nil, nil)
	return buf, ct, err
}

func (f *fetchMock) Ctx() context.Context                       { return context.Background() }
func (f *fetchMock) Origin() *url.URL                           { u, _ := url.Parse("https://api.example.com"); return u }
func (f *fetchMock) Cookie() string                             { return "" }
func (f *fetchMock) SetCookie(string)                           {}
func (f *fetchMock) OpenWindow(u string) (mycel.Fetcher, error) { return f, nil }
func (f *fetchMock) Navigate(string)                            {}
func (f *fetchMock) PostMessage(interface{}, string)            {}
func (f *fetchMock) SetOpener(mycel.Fetcher)                    {}
func (f *fetchMock) GetOpener() mycel.Fetcher                   { return nil }
func (f *fetchMock) Close() error                               { return nil }

func TestFetchAPI(t *testing.T) {
	doc := &html.Node{Type: html.DocumentNode}
	nt := nodes.NewNodeTree(doc, style.Map{}, make(map[*html.Node]style.Map), nil)
	fetcher := &fetchMock{}
	s, _, _, err := Start(fetcher, nt)
	if err != nil {
		t.Fatal(err)
	}

	done := make(chan bool)
	s.Runtime.Set("testDone", func(call goja.FunctionCall) goja.Value {
		done <- true
		return goja.Undefined()
	})

	_, err = s.Runtime.RunString(`
		// Headers test
		var h = new Headers({"X-Test": "val"});
		if (h.get("x-test") !== "val") throw new Error("headers get: " + h.get("x-test"));
		h.append("X-Test", "val2");
		if (h.get("X-Test") !== "val, val2") throw new Error("headers append: " + h.get("X-Test"));
		
		// fetch test
		fetch("https://api.example.com/data.json")
			.then(res => {
				if (!res.ok) throw new Error("res not ok");
				if (res.status !== 200) throw new Error("res status: " + res.status);
				return res.json();
			})
			.then(data => {
				if (data.hello !== "world") throw new Error("json data: " + JSON.stringify(data));
				testDone();
			})
			.catch(err => {
				testDone();
				// Use a timeout to allow the catch to be reported by Go if it's an error
				setTimeout(() => { throw new Error("fetch error: " + err); }, 1);
			});
	`)
	if err != nil {
		t.Error(err)
	}

	go s.RunEventLoop()

	select {
	case <-done:
		// Success
	case <-time.After(5 * time.Second):
		t.Error("test timeout")
	}

	s.Stop()
}
