package js

import (
	"testing"

	"github.com/psilva261/mycel/nodes"
	"github.com/psilva261/mycel/style"
	"golang.org/x/net/html"
)

func TestHTMLAnchorElementURL(t *testing.T) {
	// Create a dummy node tree with an anchor
	doc := &html.Node{Type: html.DocumentNode}
	a := &html.Node{
		Type: html.ElementNode,
		Data: "a",
		Attr: []html.Attribute{{Key: "href", Val: "https://user:pass@example.com/foo"}},
	}
	doc.AppendChild(a)
	nt := nodes.NewNodeTree(doc, style.Map{}, make(map[*html.Node]style.Map), nil)

	s, _, _, err := Start(nil, nt)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Stop()

	_, err = s.Runtime.RunString(`
		var a = document.getElementsByTagName("a")[0];
		if (a.href !== "https://user:pass@example.com/foo") throw new Error("href: " + a.href);
		if (a.username !== "user") throw new Error("username: " + a.username);
		if (a.password !== "pass") throw new Error("password: " + a.password);
		
		a.username = "newuser";
		if (a.href !== "https://newuser:pass@example.com/foo") throw new Error("updated href: " + a.href);
		if (a.getAttribute("href") !== "https://newuser:pass@example.com/foo") throw new Error("attribute href: " + a.getAttribute("href"));
	`)
	if err != nil {
		t.Error(err)
	}
}
