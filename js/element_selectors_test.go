package js

import (
	"testing"

	"github.com/psilva261/mycel/nodes"
	"github.com/psilva261/mycel/style"
	"golang.org/x/net/html"
)

func TestElementSelectors(t *testing.T) {
	doc := &html.Node{Type: html.DocumentNode}
	htmlEl := &html.Node{Type: html.ElementNode, Data: "html"}
	body := &html.Node{Type: html.ElementNode, Data: "body"}
	div := &html.Node{Type: html.ElementNode, Data: "div", Attr: []html.Attribute{{Key: "class", Val: "container"}}}
	p := &html.Node{Type: html.ElementNode, Data: "p", Attr: []html.Attribute{{Key: "id", Val: "text"}}}

	doc.AppendChild(htmlEl)
	htmlEl.AppendChild(body)
	body.AppendChild(div)
	div.AppendChild(p)

	nt := nodes.NewNodeTree(doc, style.Map{}, make(map[*html.Node]style.Map), nil)
	s, _, _, err := Start(nil, nt)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Stop()

	_, err = s.Runtime.RunString(`
		var p = document.getElementById("text");
		var div = document.getElementsByClassName("container")[0];
		
		// matches
		if (!p.matches("#text")) throw new Error("p matches id");
		if (!p.matches("p")) throw new Error("p matches tag");
		if (!div.matches(".container")) throw new Error("div matches class");
		if (p.matches(".container")) throw new Error("p should not match class container");
		
		// closest
		if (p.closest("#text") !== p) throw new Error("p closest self");
		if (p.closest(".container") !== div) throw new Error("p closest container");
		if (p.closest("body") !== document.body) throw new Error("p closest body");
		if (p.closest("section") !== null) throw new Error("p closest non-existent");
	`)
	if err != nil {
		t.Error(err)
	}
}
