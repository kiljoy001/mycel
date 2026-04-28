package browser

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"testing"

	"github.com/psilva261/mycel"
	"golang.org/x/net/html"
)

type cssSrcsFetcher struct {
	base *url.URL
	data map[string]string
	cts  map[string]mycel.ContentType
}

func (f *cssSrcsFetcher) Ctx() context.Context { return context.Background() }
func (f *cssSrcsFetcher) Origin() *url.URL     { return f.base }
func (f *cssSrcsFetcher) Cookie() string       { return "" }
func (f *cssSrcsFetcher) SetCookie(string)     {}
func (f *cssSrcsFetcher) Navigate(string)      {}
func (f *cssSrcsFetcher) PostMessage(interface{}, string) {
}
func (f *cssSrcsFetcher) SetOpener(mycel.Fetcher)  {}
func (f *cssSrcsFetcher) GetOpener() mycel.Fetcher { return nil }
func (f *cssSrcsFetcher) OpenWindow(string) (mycel.Fetcher, error) {
	return nil, nil
}
func (f *cssSrcsFetcher) Close() error { return nil }
func (f *cssSrcsFetcher) Fetch(method string, u *url.URL, body []byte, headers map[string]string) ([]byte, mycel.ContentType, int, string, error) {
	buf, ct, err := f.Get(u)
	if err != nil {
		return nil, mycel.ContentType{}, 404, "Not Found", err
	}
	return buf, ct, 200, "OK", nil
}
func (f *cssSrcsFetcher) LinkedUrl(raw string) (*url.URL, error) {
	return f.base.Parse(raw)
}
func (f *cssSrcsFetcher) Get(u *url.URL) ([]byte, mycel.ContentType, error) {
	key := u.String()
	v, ok := f.data[key]
	if !ok {
		return nil, mycel.ContentType{}, fmt.Errorf("missing url: %s", key)
	}
	return []byte(v), f.cts[key], nil
}

func TestCssSrcsIncludesCaseInsensitiveStylesheetLinks(t *testing.T) {
	base, _ := url.Parse("https://example.com/page")
	f := &cssSrcsFetcher{
		base: base,
		data: map[string]string{
			"https://example.com/a.css": "a{color:red}",
			"https://example.com/b.css": "b{color:blue}",
		},
		cts: map[string]mycel.ContentType{
			"https://example.com/a.css": {MediaType: "text/css"},
			// Missing Content-Type should still be accepted for .css path.
			"https://example.com/b.css": {},
		},
	}

	doc, err := html.Parse(strings.NewReader(`
<html><head>
  <style>.inline{display:block}</style>
  <link rel="StyleSheet" href="/a.css">
  <link rel="preload stylesheet" href="/b.css">
</head><body></body></html>`))
	if err != nil {
		t.Fatalf("parse html: %v", err)
	}
	srcs := cssSrcs(f, doc)

	joined := strings.Join(srcs, "\n")
	if !strings.Contains(joined, ".inline{display:block}") {
		t.Fatalf("missing inline style block in css sources")
	}
	if !strings.Contains(joined, "a{color:red}") {
		t.Fatalf("missing downloaded /a.css in css sources")
	}
	if !strings.Contains(joined, "b{color:blue}") {
		t.Fatalf("missing downloaded /b.css (empty content-type fallback)")
	}
}

func TestCssSrcsSkipsAlternateOrNonCSSLinkTypes(t *testing.T) {
	base, _ := url.Parse("https://example.com/page")
	f := &cssSrcsFetcher{
		base: base,
		data: map[string]string{
			"https://example.com/alt.css": ".alt{color:red}",
			"https://example.com/notcss":  "body{background:black}",
		},
		cts: map[string]mycel.ContentType{
			"https://example.com/alt.css": {MediaType: "text/css"},
			"https://example.com/notcss":  {MediaType: "text/plain"},
		},
	}

	doc, err := html.Parse(strings.NewReader(`
<html><head>
  <link rel="alternate stylesheet" href="/alt.css">
  <link rel="stylesheet" type="text/plain" href="/notcss">
</head><body></body></html>`))
	if err != nil {
		t.Fatalf("parse html: %v", err)
	}
	srcs := cssSrcs(f, doc)
	joined := strings.Join(srcs, "\n")
	if strings.Contains(joined, ".alt{color:red}") {
		t.Fatalf("alternate stylesheet should not be loaded")
	}
	if strings.Contains(joined, "background:black") {
		t.Fatalf("non-css typed link should not be loaded")
	}
}
