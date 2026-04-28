package js

import (
	"testing"

	"github.com/psilva261/mycel/nodes"
	"github.com/psilva261/mycel/style"
	"golang.org/x/net/html"
)

func TestElementProperties(t *testing.T) {
	doc := &html.Node{Type: html.DocumentNode}
	htmlEl := &html.Node{Type: html.ElementNode, Data: "html"}
	body := &html.Node{Type: html.ElementNode, Data: "body"}

	input := &html.Node{Type: html.ElementNode, Data: "input", Attr: []html.Attribute{
		{Key: "type", Val: "text"},
		{Key: "value", Val: "initial"},
		{Key: "placeholder", Val: "hold it"},
	}}

	img := &html.Node{Type: html.ElementNode, Data: "img", Attr: []html.Attribute{
		{Key: "src", Val: "cat.png"},
		{Key: "alt", Val: "a cat"},
	}}

	a := &html.Node{Type: html.ElementNode, Data: "a", Attr: []html.Attribute{
		{Key: "href", Val: "/foo"},
		{Key: "target", Val: "_blank"},
	}}
	a.AppendChild(&html.Node{Type: html.TextNode, Data: "link text"})

	doc.AppendChild(htmlEl)
	htmlEl.AppendChild(body)
	body.AppendChild(input)
	body.AppendChild(img)
	body.AppendChild(a)

	nt := nodes.NewNodeTree(doc, style.Map{}, make(map[*html.Node]style.Map), nil)
	s, _, _, err := Start(nil, nt)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Stop()

	_, err = s.Runtime.RunString(`
		var input = document.getElementsByTagName("input")[0];
		if (input.value !== "initial") throw new Error("input.value: " + input.value);
		if (input.placeholder !== "hold it") throw new Error("input.placeholder: " + input.placeholder);
		if (input.disabled !== false) throw new Error("input.disabled: " + input.disabled);
		input.disabled = true;
		if (input.getAttribute("disabled") !== "disabled") throw new Error("input attr disabled: " + input.getAttribute("disabled"));
		
		var img = document.getElementsByTagName("img")[0];
		if (img.alt !== "a cat") throw new Error("img.alt: " + img.alt);
		img.width = "100";
		if (img.getAttribute("width") !== "100") throw new Error("img attr width: " + img.getAttribute("width"));
		
		var a = document.getElementsByTagName("a")[0];
		if (a.target !== "_blank") throw new Error("a.target: " + a.target);
		if (a.text !== "link text") throw new Error("a.text: " + a.text);
		a.text = "new text";
		if (a.innerText !== "new text") throw new Error("a.innerText: " + a.innerText);
	`)
	if err != nil {
		t.Error(err)
	}
}
