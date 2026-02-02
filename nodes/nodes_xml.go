package nodes

import (
	"encoding/xml"
	"strings"

	"github.com/antchfx/xmlquery"
	"golang.org/x/net/html"
)

// FromXML converts an xmlquery.Node to a Mycel Node tree.
func FromXML(xml *xmlquery.Node) *Node {
	if xml == nil {
		return nil
	}

	n := &Node{
		DomSubtree: &html.Node{
			Namespace: xml.NamespaceURI,
			Data:      xml.Data,
		},
		Wrappable: true,
	}

	switch xml.Type {
	case xmlquery.DocumentNode:
		n.DomSubtree.Type = html.DocumentNode
	case xmlquery.ElementNode:
		n.DomSubtree.Type = html.ElementNode
		// Copy attributes
		for _, attr := range xml.Attr {
			n.DomSubtree.Attr = append(n.DomSubtree.Attr, html.Attribute{
				Namespace: attr.NamespaceURI,
				Key:       attr.Name.Local,
				Val:       attr.Value,
			})
		}
	case xmlquery.TextNode:
		n.DomSubtree.Type = html.TextNode
		n.Text = xml.Data
	case xmlquery.CommentNode:
		n.DomSubtree.Type = html.CommentNode
	case xmlquery.DeclarationNode:
		// Map to something else or skip? For now skip or use comment
		return nil
	}

	// Recurse children
	for child := xml.FirstChild; child != nil; child = child.NextSibling {
		childNode := FromXML(child)
		if childNode != nil {
			n.AppendChild(childNode)
		}
	}

	return n
}

// ParseXML parses an XML string and returns a Mycel Node tree.
func ParseXML(s string) (*Node, error) {
	doc, err := xmlquery.Parse(strings.NewReader(s))
	if err != nil {
		return nil, err
	}
	return FromXML(doc), nil
}

// ToXML converts a Mycel Node tree back to an xmlquery.Node tree.
func (n *Node) ToXML() *xmlquery.Node {
	xn := &xmlquery.Node{
		NamespaceURI: n.DomSubtree.Namespace,
		Data:         n.Data(),
	}

	switch n.Type() {
	case html.DocumentNode:
		xn.Type = xmlquery.DocumentNode
	case html.ElementNode:
		xn.Type = xmlquery.ElementNode
		for _, attr := range n.DomSubtree.Attr {
			xn.Attr = append(xn.Attr, xmlquery.Attr{
				Name:         xml.Name{Local: attr.Key},
				Value:        attr.Val,
				NamespaceURI: attr.Namespace,
			})
		}
	case html.TextNode:
		xn.Type = xmlquery.TextNode
	case html.CommentNode:
		xn.Type = xmlquery.CommentNode
	}

	// Recurse children
	var lastChild *xmlquery.Node
	for _, child := range n.Children {
		cx := child.ToXML()
		if cx != nil {
			if xn.FirstChild == nil {
				xn.FirstChild = cx
			}
			if lastChild != nil {
				lastChild.NextSibling = cx
				cx.PrevSibling = lastChild
			}
			cx.Parent = xn
			lastChild = cx
		}
	}
	xn.LastChild = lastChild

	return xn
}

// XPath runs an XPath query on the Node tree and returns matching Nodes.
func (n *Node) XPath(query string) ([]*Node, error) {
	xn := n.ToXML()
	results, err := xmlquery.QueryAll(xn, query)
	if err != nil {
		return nil, err
	}

	// Map results back to Mycel nodes. This is inefficient as we rebuild.
	// A better way would be to keep back-references or search for the paths.
	// For now, let's just use FromXML for simplicity in stubs.
	matches := make([]*Node, 0, len(results))
	for _, r := range results {
		matches = append(matches, FromXML(r))
	}
	return matches, nil
}
