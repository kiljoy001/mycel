package mycel

import (
	"net/url"
	"testing"
)

func TestNewContentTypeExtensionFallback(t *testing.T) {
	tests := []struct {
		rawURL string
		want   string
	}{
		{rawURL: "https://example.com/site.css", want: "text/css"},
		{rawURL: "https://example.com/app.js", want: "application/javascript"},
		{rawURL: "https://example.com/app.mjs", want: "application/javascript"},
		{rawURL: "https://example.com/page.html", want: "text/html"},
		{rawURL: "https://example.com/icon.svg", want: "image/svg+xml"},
	}
	for _, tt := range tests {
		u, err := url.Parse(tt.rawURL)
		if err != nil {
			t.Fatalf("url.Parse(%q): %v", tt.rawURL, err)
		}
		ct, err := NewContentType("", u)
		if err != nil {
			t.Fatalf("NewContentType(%q): %v", tt.rawURL, err)
		}
		if ct.MediaType != tt.want {
			t.Fatalf("NewContentType(%q) media type: got %q want %q", tt.rawURL, ct.MediaType, tt.want)
		}
	}
}

func TestContentTypeIsCSS(t *testing.T) {
	if !(ContentType{MediaType: "text/css"}).IsCSS() {
		t.Fatalf("text/css should be CSS")
	}
	if (ContentType{MediaType: "text/html"}).IsCSS() {
		t.Fatalf("text/html must not be CSS")
	}
	if (ContentType{MediaType: "application/javascript"}).IsCSS() {
		t.Fatalf("application/javascript must not be CSS")
	}
}

func TestContentTypeIsJSExtendedMimes(t *testing.T) {
	jsMimes := []string{
		"application/javascript",
		"text/javascript",
		"application/x-javascript",
		"text/x-javascript",
	}
	for _, mt := range jsMimes {
		if !(ContentType{MediaType: mt}).IsJS() {
			t.Fatalf("expected %q to be treated as JS", mt)
		}
	}
}
