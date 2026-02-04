package nodes

import (
	"encoding/xml"
	"fmt"
	"strings"

	"github.com/antchfx/xmlquery"
	log "github.com/psilva261/mycel/logger"
	"golang.org/x/net/html"
)

// FromXML converts an xmlquery.Node to a Mycel Node tree.
func FromXML(xml *xmlquery.Node) (*Node, error) {
	if xml == nil {
		return nil, nil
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
			// Validation based on xmlquery behavior findings
			if attr.Name.Local == "xmlns:" || strings.HasPrefix(attr.Name.Local, "xmlns:") {
				return nil, fmt.Errorf("XML syntax error: empty namespace local name")
			}
			if strings.HasPrefix(attr.Name.Local, ":") {
				return nil, fmt.Errorf("XML syntax error: invalid attribute name %s", attr.Name.Local)
			}

			key := attr.Name.Local
			if attr.Name.Space != "" {
				// Validation: xmlns:xmlns is reserved
				if attr.Name.Space == "xmlns" && attr.Name.Local == "xmlns" {
					return nil, fmt.Errorf("XML syntax error: xmlns:xmlns is reserved")
				}
				key = attr.Name.Space + ":" + attr.Name.Local
			}

			// Extra validation for undeclared prefixes if xmlquery missed it or handled it weirdly
			if attr.Name.Space != "" && attr.Name.Space != "xml" && attr.Name.Space != "xmlns" {
				if attr.NamespaceURI == "" || attr.NamespaceURI == attr.Name.Space {
					log.Infof("Rejecting undeclared prefix %s (NS: %s)", attr.Name.Space, attr.NamespaceURI)
					return nil, fmt.Errorf("XML syntax error: undeclared prefix %s", attr.Name.Space)
				}
			}

			n.DomSubtree.Attr = append(n.DomSubtree.Attr, html.Attribute{
				Namespace: attr.NamespaceURI,
				Key:       key,
				Val:       attr.Value,
			})
		}
	case xmlquery.TextNode, xmlquery.CharDataNode:
		n.DomSubtree.Type = html.TextNode
		n.Text = xml.Data
		if xml.Type == xmlquery.CharDataNode {
			n.IsCDATA = true
		}
	case xmlquery.CommentNode:
		n.DomSubtree.Type = html.CommentNode
	case xmlquery.DeclarationNode:
		// Map to something else or skip? For now skip or use comment
		return nil, nil
	case 7: // DirectiveNode (DOCTYPE)
		n.DomSubtree.Type = html.DoctypeNode
		n.DomSubtree.Data = strings.TrimSpace(strings.TrimPrefix(xml.Data, "DOCTYPE"))
	}

	// Recurse children
	for child := xml.FirstChild; child != nil; child = child.NextSibling {
		childNode, err := FromXML(child)
		if err != nil {
			return nil, err
		}
		if childNode != nil {
			n.AppendChild(childNode)
		}
	}

	return n, nil
}

type errorReader struct {
	msg string
}

func (e *errorReader) Error() string                    { return e.msg }
func (e *errorReader) Read(p []byte) (n int, err error) { return 0, e }

// ParseXML parses an XML string and returns a Mycel Node tree.
func ParseXML(s string) (*Node, error) {
	// Manual DOCTYPE validation because encoding/xml and xmlquery are too lenient.
	// WPT expects failure if PUBLIC is present but System ID is missing.
	d := xml.NewDecoder(strings.NewReader(s))
	for {
		t, err := d.Token()
		if err != nil {
			break
		}
		if t == nil {
			break
		}
		if dir, ok := t.(xml.Directive); ok {
			str := string(dir)
			if strings.HasPrefix(str, "DOCTYPE") {
				data := strings.TrimSpace(strings.TrimPrefix(str, "DOCTYPE"))
				if strings.Contains(data, "PUBLIC") {
					parts := strings.SplitN(data, "PUBLIC", 2)
					if len(parts) == 2 {
						afterPublic := strings.TrimSpace(parts[1])
						quotes := 0
						inQuote := false
						var quoteChar rune
						for _, r := range afterPublic {
							if r == '"' || r == '\'' {
								if !inQuote {
									inQuote = true
									quoteChar = r
								} else if r == quoteChar {
									inQuote = false
									quotes++
								}
							}
						}
						if quotes < 2 {
							return nil, fmt.Errorf("XML syntax error: DOCTYPE PUBLIC missing System ID")
						}
					}
				}
			}
		}
		if _, ok := t.(xml.StartElement); ok {
			// Stop at first element
			break
		}
	}

	doc, err := xmlquery.Parse(strings.NewReader(s))
	if err != nil {
		return nil, err
	}
	return FromXML(doc)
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
		match, err := FromXML(r)
		if err != nil {
			return nil, err
		}
		matches = append(matches, match)
	}
	return matches, nil
}

// OutputXML converts the Mycel Node tree to an XML string.
func (n *Node) OutputXML() string {
	var buf strings.Builder
	prefixCounter := 0
	n.serializeXMLWithCounter(&buf, make(map[string]string), &prefixCounter)
	return buf.String()
}

func (n *Node) serializeXML(sb *strings.Builder, nsMap map[string]string) {
	prefixCounter := 0
	n.serializeXMLWithCounter(sb, nsMap, &prefixCounter)
}

func (n *Node) serializeXMLWithCounter(sb *strings.Builder, nsMap map[string]string, prefixCounter *int) {
	switch n.Type() {
	case html.DocumentNode:
		for _, c := range n.Children {
			c.serializeXMLWithCounter(sb, nsMap, prefixCounter)
		}
	case html.ElementNode:
		tagName := n.Data()
		ns := n.DomSubtree.Namespace

		// Clone nsMap for this element and its children
		newNsMap := make(map[string]string)
		for k, v := range nsMap {
			newNsMap[k] = v
		}

		// Determine prefix for tag
		prefix := ""
		if strings.Contains(tagName, ":") {
			parts := strings.SplitN(tagName, ":", 2)
			prefix = parts[0]
			tagName = parts[1]
		}

		// Collect LOCAL xmlns declarations from this element's attributes
		// These get priority when looking for prefixes (nearest declaration)
		localNsMap := make(map[string]string)
		for _, attr := range n.DomSubtree.Attr {
			if attr.Key == "xmlns" {
				localNsMap[""] = attr.Val
				newNsMap[""] = attr.Val
			} else if strings.HasPrefix(attr.Key, "xmlns:") {
				p := strings.TrimPrefix(attr.Key, "xmlns:")
				localNsMap[p] = attr.Val
				newNsMap[p] = attr.Val
			}
		}

		// Helper to ensure name is correctly prefixed and URI is declared
		// forcePrefix: if true, will not use default namespace (for attributes)
		ensureNamespace := func(p, u string, forcePrefix bool) string {
			if u == "" {
				return ""
			}
			if u == "http://www.w3.org/XML/1998/namespace" {
				return "xml"
			}
			if u == "http://www.w3.org/2000/xmlns/" {
				return "xmlns"
			}

			// First check LOCAL declarations (nearest/highest priority)
			for existingP, existingU := range localNsMap {
				if existingU == u {
					if forcePrefix && existingP == "" {
						continue // Skip default for attributes
					}
					return existingP
				}
			}

			// Then check inherited declarations
			for existingP, existingU := range nsMap {
				if existingU == u {
					if forcePrefix && existingP == "" {
						continue // Skip default for attributes
					}
					return existingP
				}
			}

			// Declare new prefix
			if !forcePrefix && p == "" && newNsMap[""] == "" {
				// Use as default namespace if possible (only for elements)
				newNsMap[""] = u
				return ""
			}

			if p == "" {
				// Generate a prefix
				*prefixCounter++
				p = fmt.Sprintf("ns%d", *prefixCounter)
			}
			newNsMap[p] = u
			return p
		}

		actualPrefix := ""
		if ns != "" {
			actualPrefix = ensureNamespace(prefix, ns, false) // forcePrefix=false for elements
		} else if nsMap[""] != "" {
			// Explicitly reset default namespace
			newNsMap[""] = ""
		}

		type attrInfo struct {
			key    string
			prefix string
			val    string
		}
		var processedAttrs []attrInfo
		for _, attr := range n.DomSubtree.Attr {
			if attr.Key == "xmlns" || strings.HasPrefix(attr.Key, "xmlns:") {
				continue
			}

			attrPrefix := ""
			attrKey := attr.Key
			if strings.Contains(attrKey, ":") {
				parts := strings.SplitN(attrKey, ":", 2)
				attrPrefix = parts[0]
				attrKey = parts[1]
			}

			actualAttrPrefix := ""
			if attr.Namespace != "" {
				actualAttrPrefix = ensureNamespace(attrPrefix, attr.Namespace, true) // forcePrefix=true for attributes
			}

			processedAttrs = append(processedAttrs, attrInfo{
				key:    attrKey,
				prefix: actualAttrPrefix,
				val:    attr.Val,
			})
		}

		sb.WriteString("<")
		if actualPrefix != "" {
			sb.WriteString(actualPrefix)
			sb.WriteString(":")
		}
		sb.WriteString(tagName)

		// Serialize newly declared namespaces (including those from attributes)
		for p, u := range newNsMap {
			if oldU, ok := nsMap[p]; !ok || oldU != u {
				sb.WriteString(" xmlns")
				if p != "" {
					sb.WriteString(":")
					sb.WriteString(p)
				}
				sb.WriteString("=\"")
				sb.WriteString(html.EscapeString(u))
				sb.WriteString("\"")
			}
		}

		// Serialize pre-processed attributes
		for _, attr := range processedAttrs {
			sb.WriteString(" ")
			if attr.prefix != "" {
				sb.WriteString(attr.prefix)
				sb.WriteString(":")
			}
			sb.WriteString(attr.key)
			sb.WriteString("=\"")
			sb.WriteString(html.EscapeString(attr.val))
			sb.WriteString("\"")
		}

		// Determine if we should use self-closing tag
		// Never use self-closing for XHTML elements that typically have content
		usesSelfClose := len(n.Children) == 0
		if ns == "http://www.w3.org/1999/xhtml" {
			// XHTML non-void elements should never self-close
			usesSelfClose = false
		}

		if usesSelfClose {
			sb.WriteString("/>")
		} else {
			sb.WriteString(">")
			for _, c := range n.Children {
				c.serializeXMLWithCounter(sb, newNsMap, prefixCounter)
			}
			sb.WriteString("</")
			if actualPrefix != "" {
				sb.WriteString(actualPrefix)
				sb.WriteString(":")
			}
			sb.WriteString(tagName)
			sb.WriteString(">")
		}
	case html.TextNode:
		if n.IsCDATA {
			sb.WriteString("<![CDATA[")
			sb.WriteString(n.Data())
			sb.WriteString("]]>")
		} else {
			sb.WriteString(html.EscapeString(n.Data()))
		}
	case html.CommentNode:
		sb.WriteString("<!--")
		sb.WriteString(n.Data())
		sb.WriteString("-->")
	case html.DoctypeNode:
		sb.WriteString("<!DOCTYPE ")
		sb.WriteString(n.Data())
		sb.WriteString(">")
	}
}
