package nodes

import (
	"fmt"
	"testing"

	"golang.org/x/net/html"
)

func TestReproWPT(t *testing.T) {
	// Case 11: p:name on root with xmlns:xx="uri"
	// <r xmlns:xx="uri"></r>
	root := &Node{
		DomSubtree: &html.Node{
			Type:      html.ElementNode,
			Data:      "r",
			Namespace: "u1",
			Attr: []html.Attribute{
				{Key: "xmlns:xx", Val: "uri"},
			},
		},
	}
	root.DomSubtree.Attr = append(root.DomSubtree.Attr, html.Attribute{
		Key:       "p:name",
		Val:       "value",
		Namespace: "uri2",
	})

	fmt.Printf("Case 11 Actual: %s\n", root.OutputXML())

	// Case 23: xl:type on root
	root2 := &Node{
		DomSubtree: &html.Node{
			Type: html.ElementNode,
			Data: "root",
		},
	}
	root2.DomSubtree.Attr = append(root2.DomSubtree.Attr, html.Attribute{
		Key:       "xl:type",
		Val:       "v",
		Namespace: "http://www.w3.org/1999/xlink",
	})

	fmt.Printf("Case 23 Actual: %s\n", root2.OutputXML())
}
