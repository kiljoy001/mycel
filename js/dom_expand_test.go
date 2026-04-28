package js

import (
	"testing"

	"github.com/psilva261/mycel/nodes"
	"github.com/psilva261/mycel/style"
	"golang.org/x/net/html"
)

func TestExpandedDOMAPIs(t *testing.T) {
	docNode := &html.Node{Type: html.DocumentNode}
	htmlNode := &html.Node{Type: html.ElementNode, Data: "html"}
	bodyNode := &html.Node{Type: html.ElementNode, Data: "body"}
	divNode := &html.Node{Type: html.ElementNode, Data: "div", Attr: []html.Attribute{
		{Key: "id", Val: "test-div"},
		{Key: "class", Val: "box"},
	}}

	docNode.AppendChild(htmlNode)
	htmlNode.AppendChild(bodyNode)
	bodyNode.AppendChild(divNode)

	nt := nodes.NewNodeTree(docNode, style.Map{}, nil, nil)

	s, _, _, err := Start(nil, nt)
	if err != nil {
		t.Fatalf("Start error: %v", err)
	}

	tests := []struct {
		name string
		js   string
	}{
		{"Attr compareDocumentPosition (same element)", `
			var div = document.getElementById("test-div");
			var idAttr = div.attributes.getNamedItem("id");
			var classAttr = div.attributes.getNamedItem("class");
			idAttr.compareDocumentPosition(classAttr) & Node.DOCUMENT_POSITION_FOLLOWING || idAttr.compareDocumentPosition(classAttr) & Node.DOCUMENT_POSITION_PRECEDING
		`},
		{"Attr compareDocumentPosition (with owner)", `
			var div = document.getElementById("test-div");
			var idAttr = div.attributes.getNamedItem("id");
			(idAttr.compareDocumentPosition(div) & Node.DOCUMENT_POSITION_CONTAINS) !== 0
		`},
		{"Range creation", `typeof document.createRange() === "object"`},
		{"Range properties", `
			var r = document.createRange();
			r.startContainer === document && r.startOffset === 0 && r.collapsed === true
		`},
		{"Range selectNode", `
			var r = document.createRange();
			var div = document.getElementById("test-div");
			r.selectNode(div);
			r.startContainer === document.body && r.collapsed === false
		`},
		{"Selection existence", `typeof window.getSelection === "function" && typeof document.getSelection === "function"`},
		{"Selection basic management", `
			var sel = window.getSelection();
			sel.removeAllRanges();
			var r = document.createRange();
			sel.addRange(r);
			sel.rangeCount === 1 && sel.getRangeAt(0) === r
		`},
	}

	for _, tt := range tests {
		v, err := s.Runtime.RunString(tt.js)
		if err != nil {
			t.Errorf("%s: JS error: %v", tt.name, err)
			continue
		}
		if !v.ToBoolean() {
			t.Errorf("%s: failed, got %v", tt.name, v)
		} else {
			t.Logf("%s: passed", tt.name)
		}
	}
}
