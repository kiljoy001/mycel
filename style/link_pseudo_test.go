package style

import (
	"strings"
	"testing"

	"golang.org/x/net/html"
)

func findAnchor(doc *html.Node) *html.Node {
	var found *html.Node
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if found != nil {
			return
		}
		if n.Type == html.ElementNode && n.Data == "a" {
			found = n
			return
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(doc)
	return found
}

func TestLinkPseudoClassMatchesAuthorStyle(t *testing.T) {
	doc, err := html.Parse(strings.NewReader(`<html><body><a href="/x">link</a></body></html>`))
	if err != nil {
		t.Fatalf("parse html: %v", err)
	}
	nm, err := FetchNodeMap(doc, `a:link { color: #123456; text-decoration: none; }`)
	if err != nil {
		t.Fatalf("FetchNodeMap: %v", err)
	}
	a := findAnchor(doc)
	m, ok := nm[a]
	if !ok {
		t.Fatal("no style map for anchor")
	}
	if got := m.Declarations["color"].Val; got != "#123456" {
		t.Fatalf("color: got %q want #123456", got)
	}
	if got := m.Declarations["text-decoration"].Val; got != "none" {
		t.Fatalf("text-decoration: got %q want none", got)
	}
}

func TestAnyLinkPseudoClassMatchesAuthorStyle(t *testing.T) {
	doc, err := html.Parse(strings.NewReader(`<html><body><a href="/x">link</a><area href="/y"></body></html>`))
	if err != nil {
		t.Fatalf("parse html: %v", err)
	}
	nm, err := FetchNodeMap(doc, `:any-link { color: #123456; }`)
	if err != nil {
		t.Fatalf("FetchNodeMap: %v", err)
	}
	a := findAnchor(doc)
	m, ok := nm[a]
	if !ok {
		t.Fatal("no style map for anchor")
	}
	if got := m.Declarations["color"].Val; got != "#123456" {
		t.Fatalf("color: got %q want #123456", got)
	}
}
