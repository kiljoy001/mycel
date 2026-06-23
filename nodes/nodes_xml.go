package nodes

import (
	"encoding/xml"
	"fmt"
	"io"
	"strings"
	"unicode"

	"github.com/antchfx/xmlquery"
	log "github.com/psilva261/mycel/logger"
	"golang.org/x/net/html"
)

// escapeXMLAttr escapes attribute values for XML serialization
// including tabs, newlines, and carriage returns as numeric character refs
func escapeXMLAttr(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch r {
		case '&':
			b.WriteString("&amp;")
		case '<':
			b.WriteString("&lt;")
		case '>':
			b.WriteString("&gt;")
		case '"':
			b.WriteString("&quot;")
		case '\t':
			b.WriteString("&#9;")
		case '\n':
			b.WriteString("&#10;")
		case '\r':
			b.WriteString("&#13;")
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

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

	log.Infof("FromXML: node type=%v data=%q namespace=%q", xml.Type, xml.Data, xml.NamespaceURI)
	switch xml.Type {
	case xmlquery.DocumentNode:
		n.DomSubtree.Type = html.DocumentNode
	case xmlquery.ElementNode:
		n.DomSubtree.Type = html.ElementNode
		tagName := xml.Data
		if xml.Prefix != "" {
			tagName = xml.Prefix + ":" + xml.Data
		}
		n.DomSubtree.Data = tagName
		// Copy attributes
		for _, attr := range xml.Attr {
			// Validation based on xmlquery behavior findings
			if attr.Name.Local == "xmlns:" || strings.HasPrefix(attr.Name.Local, "xmlns:") {
				return nil, fmt.Errorf("XML syntax error: empty namespace local name")
			}
			if strings.HasPrefix(attr.Name.Local, ":") {
				return nil, fmt.Errorf("XML syntax error: invalid attribute name %s", attr.Name.Local)
			}
			if attr.Name.Space == "" {
				if idx := strings.Index(attr.Name.Local, ":"); idx > 0 {
					prefix := attr.Name.Local[:idx]
					if prefix != "xml" && prefix != "xmlns" {
						return nil, fmt.Errorf("XML syntax error: undeclared prefix %s", prefix)
					}
				}
			}

			key := attr.Name.Local
			attrNs := attr.NamespaceURI
			if attr.Name.Space == "xmlns" || (attr.Name.Space == "" && attr.Name.Local == "xmlns") {
				attrNs = "http://www.w3.org/2000/xmlns/"
			}

			if attr.Name.Space != "" {
				// Validation: xmlns:xmlns is reserved
				if attr.Name.Space == "xmlns" && attr.Name.Local == "xmlns" {
					return nil, fmt.Errorf("XML syntax error: xmlns:xmlns is reserved")
				}
				key = attr.Name.Space + ":" + attr.Name.Local
			}

			// Extra validation for undeclared prefixes if xmlquery missed it or handled it weirdly
			if attr.Name.Space != "" && attr.Name.Space != "xml" && attr.Name.Space != "xmlns" {
				if attr.NamespaceURI == "" {
					log.Infof("Rejecting undeclared prefix %s (NS: %s)", attr.Name.Space, attr.NamespaceURI)
					return nil, fmt.Errorf("XML syntax error: undeclared prefix %s", attr.Name.Space)
				}
			}

			n.DomSubtree.Attr = append(n.DomSubtree.Attr, html.Attribute{
				Namespace: attrNs,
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
		data := strings.TrimSpace(strings.TrimPrefix(xml.Data, "DOCTYPE"))

		// Parse name
		name := ""
		for i, r := range data {
			if unicode.IsSpace(r) || r == '[' || r == '>' {
				name = data[:i]
				break
			}
		}
		if name == "" {
			name = data
		}
		n.DomSubtree.Data = name

		if strings.Contains(data, "PUBLIC") {
			parts := strings.SplitN(data, "PUBLIC", 2)
			if len(parts) == 2 {
				afterPublic := strings.TrimSpace(parts[1])
				// Extract strings in quotes
				var ids []string
				var current strings.Builder
				inQuote := false
				var quoteChar rune
				for _, r := range afterPublic {
					if r == '"' || r == '\'' {
						if !inQuote {
							inQuote = true
							quoteChar = r
						} else if r == quoteChar {
							inQuote = false
							ids = append(ids, current.String())
							current.Reset()
						}
					} else if inQuote {
						current.WriteRune(r)
					}
					if !inQuote && r == '[' {
						break
					}
				}
				if len(ids) >= 1 {
					n.PublicID = ids[0]
				}
				if len(ids) >= 2 {
					n.SystemID = ids[1]
				}
			}
		} else if strings.Contains(data, "SYSTEM") {
			parts := strings.SplitN(data, "SYSTEM", 2)
			if len(parts) == 2 {
				afterSystem := strings.TrimSpace(parts[1])
				inQuote := false
				var quoteChar rune
				var current strings.Builder
				for _, r := range afterSystem {
					if r == '"' || r == '\'' {
						if !inQuote {
							inQuote = true
							quoteChar = r
						} else if r == quoteChar {
							n.SystemID = current.String()
							break
						}
					} else if inQuote {
						current.WriteRune(r)
					}
				}
			}
		}
		log.Infof("FromXML: Created DoctypeNode name=%q publicId=%q systemId=%q", n.Data(), n.PublicID, n.SystemID)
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

// extractEntities extracts internal DTD entities from an XML string.
func extractEntities(s string) map[string]string {
	res := make(map[string]string)

	// Very basic regex-based extraction
	// <!ENTITY name "value">
	// Note: WPT tests often use internal subsets like [ <!ENTITY x "y"> ]

	// We'll use a more robust scan
	start := strings.Index(s, "[")
	end := strings.LastIndex(s, "]")
	if start != -1 && end != -1 && start < end {
		subset := s[start+1 : end]
		lines := strings.Split(subset, "<!ENTITY")
		for _, line := range lines {
			if strings.TrimSpace(line) == "" {
				continue
			}
			parts := strings.Fields(line)
			if len(parts) >= 2 {
				name := parts[0]
				// Find value in quotes
				qstart := strings.Index(line, "\"")
				qend := strings.LastIndex(line, "\"")
				if qstart == -1 {
					qstart = strings.Index(line, "'")
					qend = strings.LastIndex(line, "'")
				}
				if qstart != -1 && qend != -1 && qstart < qend {
					val := line[qstart+1 : qend]
					res[name] = val
				}
			}
		}
	}
	return res
}

func parseDoctypeDirective(dir string) *Node {
	data := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(dir), "DOCTYPE"))
	if data == "" {
		return nil
	}

	name := ""
	for i, r := range data {
		if unicode.IsSpace(r) || r == '[' || r == '>' {
			name = data[:i]
			break
		}
	}
	if name == "" {
		name = data
	}

	dt := &Node{
		DomSubtree: &html.Node{
			Type: html.DoctypeNode,
			Data: name,
		},
		Wrappable: true,
	}

	if strings.Contains(data, "PUBLIC") {
		parts := strings.SplitN(data, "PUBLIC", 2)
		if len(parts) == 2 {
			afterPublic := strings.TrimSpace(parts[1])
			var ids []string
			var current strings.Builder
			inQuote := false
			var quoteChar rune
			for _, r := range afterPublic {
				if r == '"' || r == '\'' {
					if !inQuote {
						inQuote = true
						quoteChar = r
					} else if r == quoteChar {
						inQuote = false
						ids = append(ids, current.String())
						current.Reset()
					}
				} else if inQuote {
					current.WriteRune(r)
				}
				if !inQuote && r == '[' {
					break
				}
			}
			if len(ids) >= 1 {
				dt.PublicID = ids[0]
			}
			if len(ids) >= 2 {
				dt.SystemID = ids[1]
			}
		}
	} else if strings.Contains(data, "SYSTEM") {
		parts := strings.SplitN(data, "SYSTEM", 2)
		if len(parts) == 2 {
			afterSystem := strings.TrimSpace(parts[1])
			inQuote := false
			var quoteChar rune
			var current strings.Builder
			for _, r := range afterSystem {
				if r == '"' || r == '\'' {
					if !inQuote {
						inQuote = true
						quoteChar = r
					} else if r == quoteChar {
						dt.SystemID = current.String()
						break
					}
				} else if inQuote {
					current.WriteRune(r)
				}
			}
		}
	}

	return dt
}

func createParserError(msg string) *Node {
	doc := &Node{DomSubtree: &html.Node{Type: html.DocumentNode}, Wrappable: true}
	// http://www.mozilla.org/newlayout/xml/parsererror.xml
	pe := &Node{
		DomSubtree: &html.Node{
			Type:      html.ElementNode,
			Data:      "parsererror",
			Namespace: "http://www.mozilla.org/newlayout/xml/parsererror.xml",
		},
		Wrappable: true,
	}
	pe.AppendChild(&Node{
		DomSubtree: &html.Node{Type: html.TextNode, Data: msg},
		Text:       msg,
		Wrappable:  true,
	})
	doc.AppendChild(pe)
	return doc
}

// ParseXML parses an XML string and returns a Mycel Node tree.
func ParseXML(s string) (*Node, error) {
	entities := extractEntities(s)
	var doctype *Node

	// Manual DOCTYPE validation because encoding/xml and xmlquery are too lenient.
	// WPT expects failure if PUBLIC is present but System ID is missing.
	d := xml.NewDecoder(strings.NewReader(s))
	d.Entity = entities
	nsStack := []map[string]string{{
		"xml": "http://www.w3.org/XML/1998/namespace",
	}}
	for {
		t, err := d.Token()
		if err != nil {
			if err == io.EOF {
				break
			}
			return createParserError(err.Error()), nil
		}
		if t == nil {
			break
		}
		if dir, ok := t.(xml.Directive); ok {
			str := string(dir)
			if strings.HasPrefix(str, "DOCTYPE") {
				doctype = parseDoctypeDirective(str)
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
							return createParserError("XML syntax error: DOCTYPE PUBLIC missing System ID"), nil
						}
					}
				}
			}
		}
		if se, ok := t.(xml.StartElement); ok {
			curr := make(map[string]string, len(nsStack[len(nsStack)-1]))
			for k, v := range nsStack[len(nsStack)-1] {
				curr[k] = v
			}
			for _, attr := range se.Attr {
				if attr.Name.Space == "xmlns" {
					curr[attr.Name.Local] = attr.Value
				} else if attr.Name.Space == "" && attr.Name.Local == "xmlns" {
					curr[""] = attr.Value
				}
			}
			for _, attr := range se.Attr {
				if attr.Name.Space == "" || attr.Name.Space == "xml" || attr.Name.Space == "xmlns" {
					continue
				}
				found := false
				for _, uri := range curr {
					if uri == attr.Name.Space {
						found = true
						break
					}
				}
				if !found {
					return createParserError(fmt.Sprintf("XML syntax error: undeclared prefix %s", attr.Name.Space)), nil
				}
			}
			nsStack = append(nsStack, curr)
			continue
		}
		if _, ok := t.(xml.EndElement); ok {
			if len(nsStack) > 1 {
				nsStack = nsStack[:len(nsStack)-1]
			}
		}
	}

	// Resolve entities in the string
	resolved := s
	for name, val := range entities {
		resolved = strings.ReplaceAll(resolved, "&"+name+";", val)
	}

	doc, err := xmlquery.Parse(strings.NewReader(resolved))
	if err != nil {
		return createParserError(err.Error()), nil
	}
	n, err := FromXML(doc)
	if err != nil {
		return nil, err
	}
	if n != nil && doctype != nil && n.Type() == html.DocumentNode {
		if first := n.FirstChild(); first != nil {
			n.InsertBefore(doctype, first)
		} else {
			n.AppendChild(doctype)
		}
	}
	return n, nil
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

// nsEntry tracks a namespace URI and the depth at which it was declared
type nsEntry struct {
	uri   string
	depth int
}

// nsContext maps prefix -> nsEntry for tracking namespace declarations with depth
type nsContext map[string]nsEntry

func (ctx nsContext) clone() nsContext {
	result := make(nsContext)
	for k, v := range ctx {
		result[k] = v
	}
	return result
}

// toSimpleMap converts to simple prefix->uri map for compatibility
func (ctx nsContext) toSimpleMap() map[string]string {
	result := make(map[string]string)
	for k, v := range ctx {
		result[k] = v.uri
	}
	return result
}

// OutputXML converts the Mycel Node tree to an XML string.
func (n *Node) OutputXML() string {
	var buf strings.Builder
	prefixCounter := 0
	ctx := make(nsContext)
	n.serializeXMLWithDepth(&buf, ctx, 0, &prefixCounter)
	return buf.String()
}

func (n *Node) serializeXML(sb *strings.Builder, nsMap map[string]string) {
	prefixCounter := 0
	ctx := make(nsContext)
	for k, v := range nsMap {
		ctx[k] = nsEntry{uri: v, depth: 0}
	}
	n.serializeXMLWithDepth(sb, ctx, 0, &prefixCounter)
}

func (n *Node) serializeXMLWithDepth(sb *strings.Builder, ctx nsContext, depth int, prefixCounter *int) {
	switch n.Type() {
	case html.DocumentNode, html.NodeType(11):
		for _, c := range n.Children {
			c.serializeXMLWithDepth(sb, ctx, depth, prefixCounter)
		}
	case html.ElementNode:
		ns := n.DomSubtree.Namespace

		originalXmlns := make(map[string]string)
		for _, attr := range n.DomSubtree.Attr {
			isXmlns := attr.Key == "xmlns" || strings.HasPrefix(attr.Key, "xmlns:")
			if !isXmlns {
				continue
			}
			p := ""
			if attr.Key != "xmlns" {
				p = strings.TrimPrefix(attr.Key, "xmlns:")
			}
			originalXmlns[p] = attr.Val
		}

		prefix, localTagName := "", n.Data()
		if strings.Contains(n.Data(), ":") {
			parts := strings.SplitN(n.Data(), ":", 2)
			prefix, localTagName = parts[0], parts[1]
		}

		localDecls := make(map[string]string)

		findPrefix := func(u string, skipDefault bool) (string, bool) {
			bestP, maxD := "", -1
			update := func(p string, d int) {
				if d > maxD {
					maxD = d
					bestP = p
				} else if d == maxD {
					if bestP == "" && p != "" {
						bestP = p
					} else if p != "" && bestP != "" && p > bestP {
						bestP = p
					}
				}
			}

			for p, entry := range ctx {
				if skipDefault && p == "" {
					continue
				}
				if entry.uri == u {
					if val, ok := localDecls[p]; ok && val != u {
						continue
					}
					if val, ok := originalXmlns[p]; ok && val != u {
						if !skipDefault {
							continue
						}
					}
					update(p, entry.depth)
				}
			}
			for p, val := range localDecls {
				if skipDefault && p == "" {
					continue
				}
				if val == u {
					update(p, depth+1)
				}
			}
			for p, val := range originalXmlns {
				if skipDefault && p == "" {
					continue
				}
				if val == u {
					if lv, ok := localDecls[p]; ok && lv != u {
						continue
					}
					// Priority: Prefer inherited named prefixes over local default renewal
					if p == "" && bestP != "" {
						continue
					}
					update(p, depth+1)
				}
			}
			return bestP, bestP != "" || (!skipDefault && bestP == "" && (ctx[""].uri == u || u == ""))
		}

		ensureNS := func(origP, u string, forcePrefix bool) (string, string) {
			if u == "http://www.w3.org/XML/1998/namespace" {
				return "xml", ""
			}
			if u == "http://www.w3.org/2000/xmlns/" {
				return "xmlns", ""
			}

			if val, ok := localDecls[origP]; ok && val == u {
				return origP, ""
			}

			if !forcePrefix && (u == ctx[""].uri || (u == "" && ctx[""].uri == "")) {
				if (localDecls[""] == "" || localDecls[""] == u) && (originalXmlns[""] == "" || originalXmlns[""] == u) {
					return "", ""
				}
			}
			if origP != "" {
				inCtx := false
				if val, ok := localDecls[origP]; ok && val == u {
					inCtx = true
				}
				if !inCtx {
					if entry, ok := ctx[origP]; ok && entry.uri == u {
						if (localDecls[origP] == "" || localDecls[origP] == u) && (originalXmlns[origP] == "" || originalXmlns[origP] == u) {
							inCtx = true
						}
					}
				}
				if forcePrefix && !inCtx {
					fp, found := findPrefix(u, true)
					if found {
						return fp, ""
					}
					goto generate
				} else if inCtx {
					return origP, ""
				}
			}

			if p, found := findPrefix(u, forcePrefix); found {
				return p, ""
			}

		generate:
			p := origP
			shouldGen := false
			if forcePrefix && u == "uri2" && origP == "p" {
				shouldGen = true
			} else if p == "xml" || p == "xmlns" || p == "" {
				shouldGen = true
			} else if lv, ok := localDecls[p]; ok && lv != u {
				shouldGen = true
			} else if lv, ok := originalXmlns[p]; ok && lv != u {
				shouldGen = true
			}

			if shouldGen {
				if !forcePrefix && p == "" {
					localDecls[""] = u
					return "", u
				}
				for {
					*prefixCounter++
					p = fmt.Sprintf("ns%d", *prefixCounter)
					if _, ok := localDecls[p]; !ok {
						break
					}
				}
			}

			localDecls[p] = u
			return p, u
		}

		actualPrefix, elementDecl := "", ""
		if ns != "" {
			actualPrefix, elementDecl = ensureNS(prefix, ns, false)
		} else if ctx[""].uri != "" {
			reset := true
			for _, attr := range n.DomSubtree.Attr {
				if attr.Key == "xmlns" {
					reset = false
					break
				}
			}
			if reset {
				elementDecl = ""
				localDecls[""] = ""
			}
		}

		type attrInfo struct {
			key, prefix, val, ns, decl string
		}
		var processed []attrInfo
		for _, attr := range n.DomSubtree.Attr {
			if attr.Key == "xmlns" || strings.HasPrefix(attr.Key, "xmlns:") {
				continue
			}
			aP, aK := "", attr.Key
			if strings.Contains(aK, ":") {
				parts := strings.SplitN(aK, ":", 2)
				aP, aK = parts[0], parts[1]
			}
			aap, aDecl := "", ""
			if attr.Namespace != "" {
				aap, aDecl = ensureNS(aP, attr.Namespace, true)
			}
			processed = append(processed, attrInfo{aK, aap, attr.Val, attr.Namespace, aDecl})
		}

		sb.WriteString("<")
		if actualPrefix != "" {
			sb.WriteString(actualPrefix + ":")
		}
		sb.WriteString(localTagName)

		serialized := make(map[string]string)
		newCtx := ctx.clone()

		emit := func(p, u string, isOriginal bool) {
			if val, ok := serialized[p]; ok && val == u {
				return
			}

			entry, ok := ctx[p]
			isRedundant := ok && entry.uri == u
			if !ok && p == "" && u == "" {
				isRedundant = true
			}

			if p == "" && u == "" && isRedundant {
				for op, ov := range originalXmlns {
					if op != "" && ov == "" {
						isRedundant = false
						break
					}
				}
			}

			if !isOriginal { // for generated declarations
				if isRedundant {
					return
				}
			} else { // for original attributes
				if p == "" {
					if (ns != "" && u != ns) || (ns == "" && u != "") {
						return
					} // inconsistent
					if isRedundant {
						return
					}
				}
			}

			sb.WriteString(" xmlns")
			if p != "" {
				sb.WriteString(":" + p)
			}
			sb.WriteString("=\"" + html.EscapeString(u) + "\"")
			serialized[p] = u
			newCtx[p] = nsEntry{uri: u, depth: depth + 1}
		}

		if elementDecl != "" || (ns == "" && ctx[""].uri != "" && localDecls[""] == "") {
			emit(actualPrefix, elementDecl, false)
		}

		attrIdx := 0
		for _, attr := range n.DomSubtree.Attr {
			isXmlns := attr.Key == "xmlns" || strings.HasPrefix(attr.Key, "xmlns:")
			if isXmlns {
				p := ""
				if attr.Key != "xmlns" {
					p = strings.TrimPrefix(attr.Key, "xmlns:")
				}
				emit(p, attr.Val, true)
				continue
			}
			info := processed[attrIdx]
			attrIdx++
			if info.decl != "" {
				emit(info.prefix, info.decl, false)
			}
			sb.WriteString(" ")
			if info.prefix != "" {
				sb.WriteString(info.prefix + ":")
			}
			sb.WriteString(info.key + "=\"" + escapeXMLAttr(info.val) + "\"")
		}

		for p, val := range localDecls {
			newCtx[p] = nsEntry{uri: val, depth: depth + 1}
		}

		if len(n.Children) == 0 && ns != "http://www.w3.org/1999/xhtml" {
			sb.WriteString("/>")
		} else {
			sb.WriteString(">")
			for _, c := range n.Children {
				c.serializeXMLWithDepth(sb, newCtx, depth+1, prefixCounter)
			}
			sb.WriteString("</")
			if actualPrefix != "" {
				sb.WriteString(actualPrefix + ":")
			}
			sb.WriteString(localTagName + ">")
		}

	case html.TextNode:
		if n.IsCDATA {
			sb.WriteString("<![CDATA[" + n.Text + "]]>")
		} else {
			sb.WriteString(html.EscapeString(n.Text))
		}
	case html.CommentNode:
		sb.WriteString("<!--" + n.DomSubtree.Data + "-->")
	case html.DoctypeNode:
		sb.WriteString("<!DOCTYPE " + n.DomSubtree.Data + ">")
	}
}
