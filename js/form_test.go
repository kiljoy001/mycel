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

type formMockFetcher struct {
	origin string
}

func (f *formMockFetcher) Get(u *url.URL) ([]byte, mycel.ContentType, error) {
	return nil, mycel.ContentType{}, nil
}
func (f *formMockFetcher) LinkedUrl(addr string) (*url.URL, error) {
	if strings.HasPrefix(addr, "http") {
		return url.Parse(addr)
	}
	u, err := url.Parse(f.origin)
	if err != nil {
		return nil, err
	}
	return u.Parse(addr)
}
func (f *formMockFetcher) Origin() *url.URL {
	u, _ := url.Parse(f.origin)
	return u
}
func (f *formMockFetcher) Ctx() context.Context {
	return context.Background()
}

func (f *formMockFetcher) Cookie() string   { return "" }
func (f *formMockFetcher) SetCookie(string) {}
func (f *formMockFetcher) Fetch(method string, u *url.URL, body []byte, headers map[string]string) (buf []byte, contentType mycel.ContentType, status int, statusText string, err error) {
	return nil, mycel.ContentType{}, 200, "OK", nil
}

func (f *formMockFetcher) OpenWindow(url string) (mycel.Fetcher, error) { return nil, nil }
func (f *formMockFetcher) Navigate(url string)                          {}
func (f *formMockFetcher) PostMessage(msg interface{}, origin string)   {}
func (f *formMockFetcher) SetOpener(f2 mycel.Fetcher)                   {}
func (f *formMockFetcher) GetOpener() mycel.Fetcher                     { return nil }
func (f *formMockFetcher) Close() error {
	return nil
}

func TestFormProperties(t *testing.T) {
	h := `
		<form id="myform" action="/submit" method="POST" target="_blank">
			<input type="text" name="user" value="scott">
			<input type="checkbox" name="agree" checked>
			<button type="submit" name="btn" value="go">Click</button>
		</form>
	`
	doc, err := html.Parse(strings.NewReader(h))
	if err != nil {
		t.Fatal(err)
	}

	nt := nodes.NewNodeTree(doc, style.Map{}, make(map[*html.Node]style.Map), nil)
	js, _, _, err := Start(nil, nt)
	if err != nil {
		t.Fatal(err)
	}

	scripts := []string{
		`
		const form = document.getElementById("myform");
		if (form.action !== "http://example.com/submit") throw "action fail: " + form.action;
		if (form.method !== "post") throw "method fail: " + form.method;
		if (form.target !== "_blank") throw "target fail: " + form.target;
		if (form.elements.length !== 3) throw "elements length fail: " + form.elements.length;

		const user = form.elements[0];
		if (user.name !== "user") throw "input name fail";
		if (user.value !== "scott") throw "input value fail";
		if (user.type !== "text") throw "input type fail";

		const agree = form.elements[1];
		if (agree.checked !== true) throw "checked fail";
		agree.checked = false;
		if (agree.checked !== false) throw "checked set fail";

		const button = form.elements[2];
		if (button.type !== "submit") throw "button type fail";
		if (button.value !== "go") throw "button value fail";
		`,
	}

	// Mock Fetcher to provide base URL for action property
	js.Fetcher = &formMockFetcher{origin: "http://example.com/"}

	for _, s := range scripts {
		_, err := js.Runtime.RunString(s)
		if err != nil {
			t.Errorf("Script error: %v", err)
		}
	}
}

func TestFormSubmit(t *testing.T) {
	h := `<form id="f"></form>`
	doc, _ := html.Parse(strings.NewReader(h))
	nt := nodes.NewNodeTree(doc, style.Map{}, make(map[*html.Node]style.Map), nil)
	js, _, _, _ := Start(nil, nt)

	submitted := false
	js.OnSubmit = func(form, submitter *nodes.Node) {
		if form.Attr("id") == "f" {
			submitted = true
		}
	}

	_, err := js.Runtime.RunString(`document.getElementById("f").submit()`)
	if err != nil {
		t.Fatal(err)
	}

	if !submitted {
		t.Error("Form should have been submitted")
	}
}
