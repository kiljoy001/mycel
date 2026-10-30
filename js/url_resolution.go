package js

import (
	"fmt"
	"net/url"
	"strings"

	"github.com/psilva261/mycel/nodes"
	"golang.org/x/net/html"
)

func cloneURL(u *url.URL) *url.URL {
	if u == nil {
		return nil
	}
	cp := *u
	return &cp
}

func (js *JS) documentNodeForURL(n *nodes.Node) *nodes.Node {
	if n == nil {
		return nil
	}
	if n.Type() == html.DocumentNode {
		return n
	}
	if doc := n.OwnerDocument(); doc != nil {
		return doc
	}
	for cur := n; cur != nil; cur = cur.ParentNode() {
		if cur.Type() == html.DocumentNode {
			return cur
		}
	}
	return nil
}

func (js *JS) fallbackDocumentURL(n *nodes.Node) *url.URL {
	doc := js.documentNodeForURL(n)
	if doc != nil && js.documentURLs != nil {
		if u := js.documentURLs[doc]; u != nil {
			return cloneURL(u)
		}
		if doc != js.Root {
			// Secondary documents (createDocument, createHTMLDocument, ...)
			// have no URL until one is explicitly assigned.
			return nil
		}
	}
	if js.Fetcher != nil && js.Fetcher.Origin() != nil {
		return cloneURL(js.Fetcher.Origin())
	}
	// Tests and embedded use may start without a fetcher; the document still
	// has an opaque default base. Browsers use about:blank, but mycel's
	// historical default (and what the DOM tests assert) is localhost.
	if doc == nil || doc == js.Root {
		if u, err := url.Parse("http://localhost/"); err == nil {
			return u
		}
	}
	return nil
}

func isBlockedBaseScheme(scheme string) bool {
	switch strings.ToLower(strings.TrimSpace(scheme)) {
	case "javascript", "data":
		return true
	default:
		return false
	}
}

func (js *JS) firstBaseHrefElement(doc *nodes.Node) *nodes.Node {
	if doc == nil {
		return nil
	}
	var base *nodes.Node
	doc.Traverse(func(_ int, cur *nodes.Node) {
		if base != nil || cur == nil || cur.Type() != html.ElementNode {
			return
		}
		if strings.ToLower(cur.Data()) != "base" {
			return
		}
		if cur.HasAttr("href") {
			base = cur
		}
	})
	return base
}

func (js *JS) resolveURLAgainst(base *url.URL, raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil {
		if base == nil {
			return nil, fmt.Errorf("relative URL without base")
		}
		u = &url.URL{Path: raw}
		return base.ResolveReference(u), nil
	}
	encode := func(u *url.URL) *url.URL {
		if u != nil && u.RawQuery != "" {
			u.RawQuery = encodeRawQuery(u.RawQuery)
		}
		return u
	}
	if u.IsAbs() {
		return encode(u), nil
	}
	if base == nil {
		if u.Host != "" {
			return encode(u), nil
		}
		return nil, fmt.Errorf("relative URL without base")
	}
	return encode(base.ResolveReference(u)), nil
}

func (js *JS) isUsableAbsoluteURL(u *url.URL) bool {
	if u == nil {
		return false
	}
	if !u.IsAbs() {
		return false
	}
	if _, err := url.ParseRequestURI(u.String()); err != nil {
		return false
	}
	return true
}

func (js *JS) documentBaseURL(doc *nodes.Node) *url.URL {
	fallback := js.fallbackDocumentURL(doc)
	baseEl := js.firstBaseHrefElement(doc)
	if baseEl == nil {
		return fallback
	}

	raw := js.stripURLChars(baseEl.Attr("href"))
	if raw == "" {
		return fallback
	}

	resolved, err := js.resolveURLAgainst(fallback, raw)
	if err != nil || resolved == nil {
		return fallback
	}
	if isBlockedBaseScheme(resolved.Scheme) {
		return fallback
	}
	if !resolved.IsAbs() || !js.isUsableAbsoluteURL(resolved) {
		return fallback
	}
	return resolved
}

func (js *JS) resolveURLForNode(n *nodes.Node, raw string) (*url.URL, error) {
	raw = js.stripURLChars(raw)
	if raw == "" {
		return nil, fmt.Errorf("empty URL")
	}

	doc := js.documentNodeForURL(n)
	base := js.documentBaseURL(doc)
	if resolved, err := js.resolveURLAgainst(base, raw); err == nil {
		if resolved.IsAbs() {
			return resolved, nil
		}
		if base == nil {
			return nil, fmt.Errorf("relative URL without base")
		}
		return resolved, nil
	}

	if js.Fetcher != nil {
		if u, err := js.Fetcher.LinkedUrl(raw); err == nil {
			return u, nil
		}
	}
	return nil, fmt.Errorf("could not resolve URL")
}

// encodeRawQuery percent-encodes characters that the URL serializer escapes
// in a query string while preserving query delimiters.
func encodeRawQuery(q string) string {
	const safe = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-._~!$&'()*+,;=:@/?"
	const hexd = "0123456789ABCDEF"
	var b strings.Builder
	for i := 0; i < len(q); i++ {
		c := q[i]
		if strings.IndexByte(safe, c) >= 0 || c == '%' {
			b.WriteByte(c)
			continue
		}
		b.WriteByte('%')
		b.WriteByte(hexd[c>>4])
		b.WriteByte(hexd[c&0x0f])
	}
	return b.String()
}

func (js *JS) documentURLString(doc *nodes.Node) string {
	if u := js.fallbackDocumentURL(doc); u != nil {
		return u.String()
	}
	return "about:blank"
}

func (js *JS) baseElementHrefValue(n *nodes.Node) string {
	if n == nil {
		return ""
	}
	raw := js.stripURLChars(n.Attr("href"))
	doc := js.documentNodeForURL(n)
	if raw == "" {
		return js.documentURLString(doc)
	}
	resolved, err := js.resolveURLAgainst(js.fallbackDocumentURL(doc), raw)
	if err != nil || resolved == nil {
		return raw
	}
	if !resolved.IsAbs() || !js.isUsableAbsoluteURL(resolved) {
		return raw
	}
	if resolved.Host != "" && resolved.Path == "" && resolved.RawQuery == "" && resolved.Fragment == "" {
		cp := *resolved
		cp.Path = "/"
		resolved = &cp
	}
	return resolved.String()
}

// serializeURLWithSlash serializes a URL, adding the root path for host-only
// URLs as the URL standard requires.
func serializeURLWithSlash(u *url.URL) string {
	if u == nil {
		return ""
	}
	if u.Host != "" && u.Path == "" {
		cp := *u
		cp.Path = "/"
		return cp.String()
	}
	return u.String()
}

// baseHrefCanResolve rejects protocol-relative URLs with invalid authorities.
func baseHrefCanResolve(raw string) bool {
	if !strings.HasPrefix(raw, "//") {
		return true
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return false
	}
	if i := strings.LastIndex(u.Host, ":"); i >= 0 && u.Port() == "" {
		return false
	}
	return true
}
