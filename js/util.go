package js

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/dop251/goja"
	"github.com/evanw/esbuild/pkg/api"
	"github.com/psilva261/mycel/nodes"
	"github.com/psilva261/mycel/style"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

var unicodeEscapeRegex = regexp.MustCompile(`[\x5c]u\{([a-fA-F0-9]+)\}`)

func fixUnicodeEscapes(code string) string {
	return unicodeEscapeRegex.ReplaceAllStringFunc(code, func(match string) string {
		hex := match[3 : len(match)-1]
		val, err := strconv.ParseUint(hex, 16, 32)
		if err != nil {
			return match
		}
		if val <= 0xFFFF {
			return fmt.Sprintf("\\u%04x", val)
		}
		r1, r2 := utf16.EncodeRune(rune(val))
		return fmt.Sprintf("\\u%04x\\u%04x", r1, r2)
	})
}

var reTranspileArguments = regexp.MustCompile(`\barguments\b`)

func transpile(code string) (string, error) {
	code = fixUnicodeEscapes(code)
	opts := api.TransformOptions{
		Target: api.ES2015,
		Loader: api.LoaderJS,
	}
	if strings.Contains(code, "=>") && reTranspileArguments.MatchString(code) {
		// goja cannot currently resolve the enclosing function's `arguments`
		// from inside an arrow function. Disabling arrow lowering makes
		// esbuild capture the lexical binding in a local variable while
		// keeping other ES2015 syntax intact.
		opts.Supported = map[string]bool{"arrow": false}
	}
	res := api.Transform(code, opts)
	if len(res.Errors) > 0 {
		return "", fmt.Errorf("esbuild errors: %v", res.Errors)
	}
	out := string(res.Code)
	out = fixUnicodeEscapes(out)
	return out, nil
}

func camelToKebab(s string) string {
	var sb strings.Builder
	for i, r := range s {
		if i > 0 && r >= 'A' && r <= 'Z' {
			sb.WriteRune('-')
			sb.WriteRune(r + 32)
		} else {
			sb.WriteRune(r)
		}
	}
	return sb.String()
}

func kebabToCamel(s string) string {
	var sb strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '-' && i+1 < len(s) && s[i+1] >= 'a' && s[i+1] <= 'z' {
			sb.WriteByte(s[i+1] - ('a' - 'A'))
			i++
			continue
		}
		sb.WriteByte(s[i])
	}
	return sb.String()
}

func isASCIIWhitespace(c byte) bool {
	return c == '\t' || c == '\n' || c == '\f' || c == '\r' || c == ' '
}

func trimASCIIWhitespace(s string) string {
	start := 0
	for start < len(s) && isASCIIWhitespace(s[start]) {
		start++
	}
	end := len(s)
	for end > start && isASCIIWhitespace(s[end-1]) {
		end--
	}
	return s[start:end]
}

func splitASCIISpaceSeparatedTokens(s string) []string {
	tokens := make([]string, 0, 4)
	start := -1
	for i := 0; i < len(s); i++ {
		if isASCIIWhitespace(s[i]) {
			if start >= 0 {
				tokens = append(tokens, s[start:i])
				start = -1
			}
			continue
		}
		if start < 0 {
			start = i
		}
	}
	if start >= 0 {
		tokens = append(tokens, s[start:])
	}
	return tokens
}

// parseHTMLInteger parses a string as a signed integer per HTML spec rules.
// Returns the parsed integer and true if successful, or 0 and false if parsing fails.
// The HTML spec says:
// 1. Skip leading ASCII whitespace
// 2. Optionally parse a sign (+ or -)
// 3. Parse one or more ASCII digits
// 4. Stop at first non-digit
// Returns false if no digits found after optional sign.
func (js *JS) parseHTMLInteger(s string) (int, bool) {
	// Step 1: Skip leading ASCII whitespace
	// ASCII whitespace: tab, newline, form feed, carriage return, space
	i := 0
	for i < len(s) {
		c := s[i]
		if c == '\t' || c == '\n' || c == '\f' || c == '\r' || c == ' ' {
			i++
		} else {
			break
		}
	}
	if i >= len(s) {
		return 0, false
	}

	// Step 2: Optional sign
	sign := 1
	if s[i] == '-' {
		sign = -1
		i++
	} else if s[i] == '+' {
		i++
	}

	if i >= len(s) {
		return 0, false
	}

	// Step 3: Parse digits
	value := 0
	foundDigit := false
	for i < len(s) {
		c := s[i]
		if c >= '0' && c <= '9' {
			foundDigit = true
			value = value*10 + int(c-'0')
			i++
		} else {
			break
		}
	}

	if !foundDigit {
		return 0, false
	}

	return sign * value, true
}

func (js *JS) unwrapNode(v goja.Value) *nodes.Node {
	if v == nil || goja.IsNull(v) || goja.IsUndefined(v) {
		return nil
	}
	vm := js.Runtime
	obj := v.ToObject(vm)
	raw := obj.Get("__node")
	if raw == nil || goja.IsUndefined(raw) {
		return nil
	}
	if n, ok := raw.Export().(*nodes.Node); ok {
		return n
	}
	return nil
}

var domErrCodes = map[string]int{
	"IndexSizeError":             1,
	"HierarchyRequestError":      3,
	"WrongDocumentError":         4,
	"InvalidCharacterError":      5,
	"NoModificationAllowedError": 7,
	"NotFoundError":              8,
	"NotSupportedError":          9,
	"InvalidStateError":          11,
	"SyntaxError":                12,
	"InvalidModificationError":   13,
	"NamespaceError":             14,
	"InvalidAccessError":         15,
	"TypeMismatchError":          17,
	"SecurityError":              18,
	"NetworkError":               19,
	"AbortError":                 20,
	"URLMismatchError":           21,
	"QuotaExceededError":         22,
	"TimeoutError":               23,
	"InvalidNodeTypeError":       24,
	"DataCloneError":             25,
}

func (js *JS) throwDOMException(name, msg string) {
	vm := js.Runtime
	ctor := vm.Get("DOMException")
	inst, err := vm.New(ctor, vm.ToValue(msg), vm.ToValue(name))
	if err != nil {
		panic(err)
	}
	if code, ok := domErrCodes[name]; ok {
		inst.Set("code", code)
	}
	panic(inst)
}

func (js *JS) domNodeType(n *nodes.Node) int {
	if n == nil {
		return 0
	}
	switch n.Type() {
	case html.ElementNode:
		return 1 // ELEMENT_NODE
	case html.NodeType(12):
		return 4 // CDATA_SECTION_NODE
	case html.TextNode:
		return 3 // TEXT_NODE
	case html.DocumentNode:
		return 9 // DOCUMENT_NODE
	case html.CommentNode:
		return 8 // COMMENT_NODE
	case html.DoctypeNode:
		return 10 // DOCUMENT_TYPE_NODE
	case html.NodeType(7):
		return 7 // PROCESSING_INSTRUCTION_NODE
	case html.NodeType(11):
		return 11 // DOCUMENT_FRAGMENT_NODE
	default:
		return 0
	}
}

const (
	xhtmlNamespace  = "http://www.w3.org/1999/xhtml"
	svgNamespace    = "http://www.w3.org/2000/svg"
	mathmlNamespace = "http://www.w3.org/1998/Math/MathML"
)

// documentContentType returns the document's MIME type.
func (js *JS) documentContentType(doc *nodes.Node) string {
	if doc == nil {
		return "text/html"
	}
	if obj, ok := js.nodeCache[doc]; ok && obj != nil {
		if ct := obj.Get("__contentType"); ct != nil && !goja.IsUndefined(ct) && !goja.IsNull(ct) {
			return ct.String()
		}
	}
	if doc.IsXMLDocument {
		return "application/xml"
	}
	return "text/html"
}

// elementNamespace returns the effective namespace URI of an element.
func (js *JS) elementNamespace(n *nodes.Node) string {
	if n == nil || n.DomSubtree == nil {
		return ""
	}
	if n.NullNamespace {
		return ""
	}
	switch n.DomSubtree.Namespace {
	case "svg":
		return svgNamespace
	case "math":
		return mathmlNamespace
	case "":
		if n.Type() == html.ElementNode {
			doc := n.OwnerDocument()
			if js.isHTMLDocument(doc) {
				return xhtmlNamespace
			}
			if doc != nil {
				for _, c := range doc.Children {
					if c.Type() == html.ElementNode && c != n {
						if js.elementNamespace(c) == xhtmlNamespace {
							return xhtmlNamespace
						}
						break
					}
				}
			}
		}
		return ""
	default:
		return n.DomSubtree.Namespace
	}
}

// isHTMLElementNode reports whether n is an element in the HTML namespace.
func (js *JS) isHTMLElementNode(n *nodes.Node) bool {
	return n != nil && n.Type() == html.ElementNode && js.elementNamespace(n) == xhtmlNamespace
}

// nodeTagName returns the qualified name serialization used by tagName and
// nodeName.
func (js *JS) nodeTagName(n *nodes.Node) string {
	if n == nil {
		return ""
	}
	name := n.Data()
	if js.isHTMLElementNode(n) && js.isHTMLDocument(n.OwnerDocument()) {
		return strings.ToUpper(name)
	}
	return name
}

// asciiLower lowercases ASCII uppercase letters only.
func asciiLower(s string) string {
	b := []byte(s)
	for i := 0; i < len(b); i++ {
		if b[i] >= 'A' && b[i] <= 'Z' {
			b[i] += 'a' - 'A'
		}
	}
	return string(b)
}

// domString converts a JS value to a DOMString, mapping unpaired surrogates to
// private-use sentinels so that they remain distinguishable from U+FFFD.
func (js *JS) domString(v goja.Value) string {
	u := js.valueToUtf16(v)
	runes := make([]rune, 0, len(u))
	for i := 0; i < len(u); i++ {
		c := u[i]
		if c >= 0xD800 && c <= 0xDBFF && i+1 < len(u) && u[i+1] >= 0xDC00 && u[i+1] <= 0xDFFF {
			runes = append(runes, rune(0x10000+int(c-0xD800)*0x400+int(u[i+1]-0xDC00)))
			i++
			continue
		}
		if c >= 0xD800 && c <= 0xDFFF {
			runes = append(runes, rune(0xE000+int(c-0xD800)))
			continue
		}
		runes = append(runes, rune(c))
	}
	return string(runes)
}

// queryAllForDocument runs a selector with the correct :scope root.
func (js *JS) queryAllFor(n *nodes.Node, sel string) ([]*nodes.Node, error) {
	if n == nil {
		return nil, nil
	}
	scope := n
	if n.Type() == html.DocumentNode {
		scope = nil
		for _, c := range n.Children {
			if c.Type() == html.ElementNode {
				scope = c
				break
			}
		}
	}
	prepared, cleanup := js.prepareDynamicSelector(n, sel)
	defer cleanup()
	return n.QueryWithScope(prepared, scope)
}

// attributeNameEquals compares an existing attribute key with a requested
// attribute name, honouring HTML's ASCII case-insensitivity.
func (js *JS) attributeNameEquals(n *nodes.Node, key, name string) bool {
	return key == name
}

// findAttributeIndex returns the index of the first attribute whose name
// matches, irrespective of namespace.
func (js *JS) findAttributeIndex(n *nodes.Node, name string) int {
	if n == nil || n.DomSubtree == nil {
		return -1
	}
	for i, a := range n.DomSubtree.Attr {
		if js.attributeNameEquals(n, a.Key, name) {
			return i
		}
	}
	return -1
}

// matchesTagNameNS implements the getElementsByTagNameNS matching rules.
func (js *JS) matchesTagNameNS(c *nodes.Node, ns, localName string) bool {
	if c == nil || c.Type() != html.ElementNode {
		return false
	}
	if ns != "*" && js.elementNamespace(c) != ns {
		return false
	}
	if localName == "*" {
		return true
	}
	local := c.Data()
	if i := strings.Index(local, ":"); i >= 0 {
		local = local[i+1:]
	}
	return local == localName
}

// matchesTagName implements the getElementsByTagName matching rules.
func (js *JS) matchesTagName(c *nodes.Node, tag string) bool {
	if c == nil || c.Type() != html.ElementNode {
		return false
	}
	if tag == "*" {
		return true
	}
	name := c.Data()
	if js.isHTMLElementNode(c) && js.isHTMLDocument(c.OwnerDocument()) {
		if strings.Contains(tag, ":") {
			return asciiEqualFold(name, tag)
		}
		return name == asciiLower(tag)
	}
	return name == tag
}

func (js *JS) domNodeName(n *nodes.Node) string {
	if n == nil {
		return ""
	}
	nt := js.domNodeType(n)
	switch nt {
	case 1: // ELEMENT_NODE
		return js.nodeTagName(n)
	case 3: // TEXT_NODE
		return "#text"
	case 4: // CDATA_SECTION_NODE
		return "#cdata-section"
	case 7: // PROCESSING_INSTRUCTION_NODE
		return n.Data()
	case 8: // COMMENT_NODE
		return "#comment"
	case 9: // DOCUMENT_NODE
		return "#document"
	case 10: // DOCUMENT_TYPE_NODE
		return n.Data()
	case 11: // DOCUMENT_FRAGMENT_NODE
		return "#document-fragment"
	default:
		return n.Data()
	}
}

func (js *JS) cloneHTMLNode(n *nodes.Node, deep bool) *nodes.Node {
	h := n.DomSubtree
	clone := &html.Node{
		Type:      h.Type,
		DataAtom:  h.DataAtom,
		Data:      h.Data,
		Namespace: h.Namespace,
		Attr:      make([]html.Attribute, len(h.Attr)),
	}
	copy(clone.Attr, h.Attr)
	if deep {
		for c := h.FirstChild; c != nil; c = c.NextSibling {
			clone.AppendChild(js.cloneHTMLRaw(c))
		}
	}
	// Wrap in nodes.Node
	return nodes.NewNodeTree(clone, style.Map{}, make(map[*html.Node]style.Map), nil)
}

func (js *JS) cloneHTMLRaw(n *html.Node) *html.Node {
	clone := &html.Node{
		Type:      n.Type,
		DataAtom:  n.DataAtom,
		Data:      n.Data,
		Namespace: n.Namespace,
		Attr:      make([]html.Attribute, len(n.Attr)),
	}
	copy(clone.Attr, n.Attr)
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		clone.AppendChild(js.cloneHTMLRaw(c))
	}
	return clone
}

func (js *JS) findByID(n *nodes.Node, id string) *nodes.Node {
	if n.Attr("id") == id {
		return n
	}
	for _, c := range n.Children {
		if res := js.findByID(c, id); res != nil {
			return res
		}
	}
	return nil
}
func (js *JS) findFirstElement(n *nodes.Node, tagName string) *nodes.Node {
	if n.Type() == html.ElementNode && strings.ToLower(n.Data()) == tagName {
		return n
	}
	for _, c := range n.Children {
		if res := js.findFirstElement(c, tagName); res != nil {
			return res
		}
	}
	return nil
}

// WebIDL Type Conversions

func (js *JS) ToUSVString(v goja.Value) string {
	if v == nil || goja.IsUndefined(v) || goja.IsNull(v) {
		return ""
	}
	// Simplified USVString conversion: ensure valid UTF-8
	return v.String()
}

func (js *JS) ToByteString(v goja.Value) string {
	// ByteString is a sequence of bytes (0-255).
	// For now, we'll just use String() which is close enough for most XHR cases.
	return v.String()
}

func (js *JS) ToUint32(v goja.Value) uint32 {
	if v == nil || goja.IsUndefined(v) || goja.IsNull(v) {
		return 0
	}
	return uint32(v.ToInteger())
}

func (js *JS) goStrToUtf16(s string) []uint16 {
	res := make([]uint16, 0, len(s))
	b := []byte(s)
	for i := 0; i < len(b); {
		if i+2 < len(b) && b[i] == 0xED && b[i+1] >= 0xA0 && b[i+1] <= 0xBF {
			// CESU-8 surrogate
			u := uint16(b[i]&0x0f) << 12
			u |= uint16(b[i+1]&0x3f) << 6
			u |= uint16(b[i+2] & 0x3f)
			res = append(res, u)
			i += 3
			continue
		}
		r, size := utf8.DecodeRune(b[i:])
		if r > 0xFFFF {
			r1, r2 := utf16.EncodeRune(r)
			res = append(res, uint16(r1), uint16(r2))
		} else {
			res = append(res, uint16(r))
		}
		i += size
	}
	return res
}

func (js *JS) utf16ToGoStr(u16 []uint16) string {
	var sb strings.Builder
	for i := 0; i < len(u16); i++ {
		u := u16[i]
		if utf16.IsSurrogate(rune(u)) {
			// Encode as 3-byte sequence (CESU-8 style) to preserve it in Go string
			sb.WriteByte(0xe0 | byte(u>>12))
			sb.WriteByte(0x80 | byte((u>>6)&0x3f))
			sb.WriteByte(0x80 | byte(u&0x3f))
		} else {
			sb.WriteRune(rune(u))
		}
	}
	return sb.String()
}

func (js *JS) valueToUtf16(v goja.Value) []uint16 {
	if v == nil {
		return nil
	}
	if goja.IsUndefined(v) || goja.IsNull(v) {
		return js.goStrToUtf16(v.String())
	}
	vm := js.Runtime
	obj := v.ToObject(vm)
	lenVal := obj.Get("length")
	if lenVal == nil || goja.IsUndefined(lenVal) {
		return js.goStrToUtf16(v.String())
	}
	length := int(js.ToUint32(lenVal))
	u16 := make([]uint16, length)
	charCodeAt, ok := goja.AssertFunction(obj.Get("charCodeAt"))
	if !ok {
		return js.goStrToUtf16(v.String())
	}
	for i := 0; i < length; i++ {
		code, err := charCodeAt(obj, vm.ToValue(i))
		if err != nil {
			continue
		}
		u16[i] = uint16(code.ToInteger())
	}
	return u16
}

func (js *JS) isValidXMLName(name string) bool {
	if name == "" {
		return false
	}
	first := rune(name[0])
	if !((first >= 'a' && first <= 'z') || (first >= 'A' && first <= 'Z') || first == '_' || first == ':') {
		return false
	}
	for _, r := range name[1:] {
		if !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' || r == '.' || r == ':') {
			return false
		}
	}
	return true
}

// xmlNameStartChar reports whether r can start an XML Name.
func xmlNameStartChar(r rune) bool {
	switch {
	case r == ':' || r == '_' || (r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z'):
		return true
	case r >= 0xC0 && r <= 0xD6, r >= 0xD8 && r <= 0xF6, r >= 0xF8 && r <= 0x2FF:
		return true
	case r >= 0x370 && r <= 0x37D, r >= 0x37F && r <= 0x1FFF, r >= 0x200C && r <= 0x200D:
		return true
	case r >= 0x2070 && r <= 0x218F, r >= 0x2C00 && r <= 0x2FEF, r >= 0x3001 && r <= 0xD7FF:
		return true
	case r >= 0xF900 && r <= 0xFDCF, r >= 0xFDF0 && r <= 0xFFFD, r >= 0x10000 && r <= 0xEFFFF:
		return true
	}
	return false
}

// xmlNameChar reports whether r can continue an XML Name.
func xmlNameChar(r rune) bool {
	if xmlNameStartChar(r) {
		return true
	}
	switch {
	case r == '-' || r == '.' || (r >= '0' && r <= '9'), r == 0xB7:
		return true
	case r >= 0x300 && r <= 0x36F, r >= 0x203F && r <= 0x2040:
		return true
	}
	return false
}

// isValidXMLName validates the XML Name production.
func isValidXMLName(name string) bool {
	if name == "" {
		return false
	}
	for i, r := range name {
		if i == 0 {
			if !xmlNameStartChar(r) {
				return false
			}
			continue
		}
		if !xmlNameChar(r) {
			return false
		}
	}
	return true
}

// isValidNCName validates the XML NCName production (a Name without colons).
func isValidNCName(name string) bool {
	if name == "" || strings.Contains(name, ":") {
		return false
	}
	return isValidXMLName(name)
}

func (js *JS) isValidDOMName(name string) bool {
	return isValidElementName(name)
}

// isValidElementName implements the relaxed element-name validation used by
// createElementNS and createDocument (first character ASCII letter or "_", or
// any non-ASCII character; remaining characters exclude NULL, ASCII
// whitespace and ">").
func isValidElementName(name string) bool {
	if name == "" {
		return false
	}
	for i, r := range name {
		if r == 0 || r == '\t' || r == '\n' || r == '\f' || r == '\r' || r == ' ' || r == '>' {
			return false
		}
		if i == 0 {
			if r < 0x80 {
				if !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || r == '_') {
					return false
				}
			}
		}
	}
	return true
}

// isValidElementLocalName validates the local part of a prefixed element name.
func isValidElementLocalName(name string) bool {
	if name == "" || strings.HasPrefix(name, ":") {
		return false
	}
	for i, r := range name {
		if i == 0 {
			if r < 0x80 && !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || r == '_') {
				return false
			}
			continue
		}
		valid := (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '.' || r == ':' || r == '_' || r >= 0x80
		if !valid {
			return false
		}
	}
	return true
}

func (js *JS) isValidQName(name string) bool {
	if name == "" {
		return false
	}
	parts := strings.Split(name, ":")
	if len(parts) == 1 {
		return js.isValidDOMName(parts[0]) && !strings.Contains(parts[0], ":")
	}
	if len(parts) == 2 {
		prefix := parts[0]
		localPart := parts[1]
		if prefix == "" || localPart == "" {
			return false
		}
		return js.isValidDOMName(prefix) && !strings.Contains(prefix, ":") && js.isValidDOMName(localPart) && !strings.Contains(localPart, ":")
	}
	return false
}

func (js *JS) isValidAttributeName(name string) bool {
	if name == "" {
		return false
	}
	for _, r := range name {
		if r == 0 || r == '\t' || r == '\n' || r == '\f' || r == '\r' || r == ' ' || r == '/' || r == '>' || r == '=' {
			return false
		}
	}
	return true
}

func (js *JS) isValidDoctypeName(name string) bool {
	for _, r := range name {
		if r == 0 || r == '\t' || r == '\n' || r == '\f' || r == '\r' || r == ' ' || r == '>' {
			return false
		}
	}
	return true
}

func (js *JS) isValidPrefix(prefix string) bool {
	if prefix == "" {
		return false
	}
	for _, r := range prefix {
		if r == 0 || r == '\t' || r == '\n' || r == '\f' || r == '\r' || r == ' ' || r == '/' || r == '>' || r == ':' {
			return false
		}
	}
	return true
}

func (js *JS) validateAndExtractNamespaceAndQName(ns string, qname string, isAttr bool) (string, string, string) {
	if qname == "" {
		js.throwDOMException("InvalidCharacterError", "The qualified name cannot be empty")
	}
	idx := strings.Index(qname, ":")
	prefix := ""
	localName := qname
	if idx >= 0 {
		prefix = qname[:idx]
		localName = qname[idx+1:]
		if prefix == "" || localName == "" {
			js.throwDOMException("InvalidCharacterError", "The prefix or local name cannot be empty")
		}
		if !js.isValidPrefix(prefix) {
			js.throwDOMException("InvalidCharacterError", "Invalid prefix")
		}
		if isAttr {
			if !isValidElementLocalName(localName) {
				js.throwDOMException("InvalidCharacterError", "Invalid attribute local name")
			}
		} else if !isValidElementLocalName(localName) {
			js.throwDOMException("InvalidCharacterError", "Invalid element local name")
		}
	} else {
		if isAttr {
			if !js.isValidAttributeName(localName) {
				js.throwDOMException("InvalidCharacterError", "Invalid attribute local name")
			}
		} else if !js.isValidDOMName(localName) {
			js.throwDOMException("InvalidCharacterError", "Invalid element local name")
		}
	}

	if prefix != "" {
		if ns == "" {
			js.throwDOMException("NamespaceError", "Namespace is required when a prefix is specified")
		}
		if prefix == "xml" && ns != "http://www.w3.org/XML/1998/namespace" {
			js.throwDOMException("NamespaceError", "The xml prefix must be bound to the XML namespace")
		}
		if (prefix == "xmlns" || qname == "xmlns") && ns != "http://www.w3.org/2000/xmlns/" {
			js.throwDOMException("NamespaceError", "The xmlns prefix or name must be bound to the XMLNS namespace")
		}
		if ns == "http://www.w3.org/2000/xmlns/" && prefix != "xmlns" && qname != "xmlns" {
			js.throwDOMException("NamespaceError", "Only the xmlns prefix or name can be bound to the XMLNS namespace")
		}
	} else {
		if qname == "xmlns" && ns != "http://www.w3.org/2000/xmlns/" {
			js.throwDOMException("NamespaceError", "The xmlns name must be bound to the XMLNS namespace")
		}
		if ns == "http://www.w3.org/2000/xmlns/" && qname != "xmlns" {
			js.throwDOMException("NamespaceError", "Only the xmlns name can be bound to the XMLNS namespace")
		}
	}
	return ns, prefix, localName
}

func (js *JS) UnwrapAs(v goja.Value, protoName string) *goja.Object {
	if v == nil || goja.IsNull(v) || goja.IsUndefined(v) {
		return nil
	}
	obj := v.ToObject(js.Runtime)
	proto := js.protos[protoName]
	if proto == nil {
		return obj
	}

	// Basic prototype check
	curr := obj.Prototype()
	for curr != nil && !goja.IsNull(curr) {
		if curr.SameAs(proto) {
			return obj
		}
		curr = curr.ToObject(js.Runtime).Prototype()
	}
	return nil
}
func (js *JS) utf16ToValue(u16 []uint16) goja.Value {
	if len(u16) == 0 {
		return js.Runtime.ToValue("")
	}
	// Use String.fromCharCode to avoid UTF-8 mangling of unpaired surrogates
	v := js.Runtime.GlobalObject().Get("String")
	if v == nil || goja.IsUndefined(v) {
		return js.Runtime.ToValue(string(utf16.Decode(u16)))
	}
	sObj := v.ToObject(js.Runtime)
	fromCharCode, ok := goja.AssertFunction(sObj.Get("fromCharCode"))
	if !ok {
		return js.Runtime.ToValue(string(utf16.Decode(u16)))
	}

	// Chunk calls if u16 is very large to avoid stack limits
	const maxChunk = 10000
	if len(u16) <= maxChunk {
		args := make([]goja.Value, len(u16))
		for i, u := range u16 {
			args[i] = js.Runtime.ToValue(u)
		}
		res, _ := fromCharCode(goja.Undefined(), args...)
		return res
	}

	var resStr string
	for i := 0; i < len(u16); i += maxChunk {
		end := i + maxChunk
		if end > len(u16) {
			end = len(u16)
		}
		chunk := u16[i:end]
		args := make([]goja.Value, len(chunk))
		for j, u := range chunk {
			args[j] = js.Runtime.ToValue(u)
		}
		partial, _ := fromCharCode(goja.Undefined(), args...)
		resStr += partial.String()
	}
	return js.Runtime.ToValue(resStr)
}

func (js *JS) ensureLayout() {
	if LayoutHook == nil || js.Root == nil {
		return
	}
	js.layoutMu.Lock()
	dirty := js.layoutDirty
	js.layoutDirty = false
	js.layoutMu.Unlock()
	// Style mutations mark the document dirty; recompute computed styles
	// before laying out so geometry sees the new declarations.
	if js.stylesDirty {
		js.refreshDocumentStyles()
		js.stylesDirty = false
		dirty = true
	}
	if !dirty {
		return
	}
	LayoutHook(js.Root)
}

func cleanParseContext(context *html.Node) *html.Node {
	if context == nil {
		return nil
	}
	ns := context.Namespace
	tag := strings.ToLower(context.Data)

	isHTML := ns == "" || ns == "http://www.w3.org/1999/xhtml"
	isSVG := ns == "http://www.w3.org/2000/svg" || ns == "svg"
	isMath := ns == "http://www.w3.org/1998/Math/MathML" || ns == "math"

	var newNS string
	var newTag string
	var newAtom atom.Atom

	if isHTML {
		newNS = ""
		newTag = context.Data
		newAtom = context.DataAtom
	} else if isSVG && tag == "svg" {
		newNS = "svg"
		newTag = "svg"
		newAtom = atom.Svg
	} else if isMath && tag == "math" {
		newNS = "math"
		newTag = "math"
		newAtom = atom.Math
	} else {
		// Treat as a generic div in the HTML namespace
		newNS = ""
		newTag = "div"
		newAtom = atom.Div
	}

	if newNS == ns && newTag == context.Data && newAtom == context.DataAtom {
		return context
	}

	copyNode := *context
	copyNode.Namespace = newNS
	copyNode.Data = newTag
	copyNode.DataAtom = newAtom
	return &copyNode
}

// namespaceMatches compares DOM namespaces, treating the null namespace and
// the HTML namespace as equivalent for HTML documents.
func namespaceMatches(actual, want string) bool {
	if actual == want {
		return true
	}
	const htmlNS = "http://www.w3.org/1999/xhtml"
	return (actual == "" && want == htmlNS) || (actual == htmlNS && want == "")
}

func normalizeTitle(s string) string {
	var sb strings.Builder
	space := false
	started := false
	for i := 0; i < len(s); i++ {
		if isASCIIWhitespace(s[i]) {
			if started {
				space = true
			}
			continue
		}
		if space {
			sb.WriteByte(' ')
			space = false
		}
		sb.WriteByte(s[i])
		started = true
	}
	return sb.String()
}

func isForeignElementNode(n *nodes.Node) bool {
	if n == nil || n.DomSubtree == nil || n.Type() != html.ElementNode {
		return false
	}
	ns := n.DomSubtree.Namespace
	return ns != "" && ns != "http://www.w3.org/1999/xhtml"
}

func toUSVString(s string) string {
	return strings.ToValidUTF8(s, "\uFFFD")
}

func (js *JS) matchDirectionSelector(n *nodes.Node, sel string) (bool, bool) {
	idx := strings.LastIndex(sel, ":dir(")
	if idx < 0 || !strings.HasSuffix(sel, ")") {
		return false, false
	}
	want := strings.ToLower(strings.TrimSpace(sel[idx+5 : len(sel)-1]))
	base := strings.TrimSpace(sel[:idx])
	if base != "" {
		if ok, err := n.Matches(base); err != nil || !ok {
			return false, true
		}
	}
	return strings.ToLower(js.pseudoDirection(n)) == want, true
}

func viewportMathValue(v string) bool {
	low := strings.ToLower(v)
	if !strings.Contains(low, "calc(") {
		return false
	}
	for _, u := range []string{"vw", "vh", "vmin", "vmax", "vi", "vb"} {
		if strings.Contains(low, u) {
			return true
		}
	}
	return false
}

// utf16StringLen returns the length of s in UTF-16 code units.
func utf16StringLen(s string) int {
	n := 0
	for _, r := range s {
		if r > 0xFFFF {
			n += 2
		} else {
			n++
		}
	}
	return n
}

// utf16Substring returns the substring of s selected by UTF-16 code unit
// offsets, clamping the offsets to the string bounds.
func utf16Substring(s string, start, end int) string {
	u := utf16.Encode([]rune(s))
	if start < 0 {
		start = 0
	}
	if start > len(u) {
		start = len(u)
	}
	if end < start {
		end = start
	}
	if end > len(u) {
		end = len(u)
	}
	return string(utf16.Decode(u[start:end]))
}

var dynamicPseudoSelectors = []string{
	"checked", "disabled", "enabled", "required", "optional", "indeterminate",
	"placeholder-shown", "in-range", "out-of-range", "default", "any-link",
	"link", "read-write", "read-only", "valid", "invalid", "autofill",
}

// prepareDynamicSelector marks elements matching dynamic pseudo-classes with
// temporary attributes so the generic selector engine can match them.
func (js *JS) prepareDynamicSelector(n *nodes.Node, sel string) (string, func()) {
	root := n
	for root != nil && root.ParentNode() != nil {
		root = root.ParentNode()
	}
	if root == nil {
		return sel, func() {}
	}
	hasDir := strings.Contains(sel, ":dir(")
	if hasDir {
		re := regexp.MustCompile(`(?i):dir\(\s*(ltr|rtl)\s*\)`)
		sel = re.ReplaceAllStringFunc(sel, func(m string) string {
			v := strings.ToLower(strings.TrimSpace(m[5 : len(m)-1]))
			return "[data-mycel-dir-" + v + "]"
		})
	}
	var needed []string
	for _, name := range dynamicPseudoSelectors {
		if strings.Contains(sel, ":"+name) {
			needed = append(needed, name)
		}
	}
	if strings.Contains(sel, ":-webkit-autofill") && !containsString(needed, "autofill") {
		needed = append(needed, "autofill")
	}
	if len(needed) == 0 && !hasDir {
		return sel, func() {}
	}
	type added struct {
		node *nodes.Node
		key  string
	}
	var pending []added
	root.Traverse(func(_ int, c *nodes.Node) {
		if c.Type() != html.ElementNode {
			return
		}
		if hasDir {
			dir := js.pseudoDirection(c)
			if dir == "ltr" || dir == "rtl" {
				key := "data-mycel-dir-" + dir
				c.SetAttr(key, "")
				pending = append(pending, added{c, key})
			}
		}
		for _, name := range needed {
			if js.matchesDynamicPseudo(c, name) {
				key := "data-mycel-pc-" + name
				c.SetAttr(key, "")
				pending = append(pending, added{c, key})
			}
		}
	})
	return sel, func() {
		for _, e := range pending {
			e.node.RemoveAttribute(e.key)
		}
	}
}

// matchesDynamicPseudo evaluates a dynamic pseudo-class for an element.
func (js *JS) matchesDynamicPseudo(n *nodes.Node, name string) bool {
	if n == nil || n.Type() != html.ElementNode {
		return false
	}
	tag := strings.ToLower(n.Data())
	switch name {
	case "checked":
		if tag == "input" {
			t := inputType(n)
			return (t == "checkbox" || t == "radio") && js.inputChecked(n)
		}
		if tag == "option" {
			return js.optionSelectedness(n)
		}
		return false
	case "disabled":
		return js.isDisabledFocusableElement(n)
	case "enabled":
		switch tag {
		case "button", "input", "select", "textarea", "option", "optgroup", "fieldset":
			return !js.isDisabledFocusableElement(n)
		}
		return false
	case "required":
		return (tag == "input" || tag == "select" || tag == "textarea") && n.HasAttr("required") && !(tag == "input" && inputType(n) == "hidden")
	case "optional":
		return (tag == "input" || tag == "select" || tag == "textarea") && !(n.HasAttr("required") && !(tag == "input" && inputType(n) == "hidden"))
	case "indeterminate":
		if tag == "progress" {
			return !n.HasAttr("value")
		}
		if tag == "input" {
			t := inputType(n)
			if t == "checkbox" {
				return js.indeterminateValues != nil && js.indeterminateValues[n]
			}
			if t == "radio" {
				// A radio group with no checked member is indeterminate.
				if js.inputChecked(n) {
					return false
				}
				name := n.Attr("name")
				if name == "" {
					return true
				}
				root := n
				for root.ParentNode() != nil {
					root = root.ParentNode()
				}
				form := js.formOwner(n)
				checked := false
				root.Traverse(func(_ int, r *nodes.Node) {
					if r.Type() == html.ElementNode && strings.EqualFold(r.Data(), "input") &&
						strings.EqualFold(inputType(r), "radio") && r.Attr("name") == name &&
						js.formOwner(r) == form && js.inputChecked(r) {
						checked = true
					}
				})
				return !checked
			}
		}
		return false
	case "placeholder-shown":
		if tag != "input" && tag != "textarea" {
			return false
		}
		if !n.HasAttr("placeholder") || js.inputValue(n) != "" {
			return false
		}
		if tag == "input" {
			switch inputType(n) {
			case "hidden", "date", "time", "datetime-local", "month", "week", "number", "range", "color", "checkbox", "radio", "file", "submit", "image", "reset", "button":
				return false
			}
		}
		return true
	case "in-range", "out-of-range":
		switch tag {
		case "input":
			switch inputType(n) {
			case "number", "range", "date", "time", "datetime-local", "month", "week":
			default:
				return false
			}
		default:
			return false
		}
		if !js.willValidate(n) {
			return false
		}
		_, _, hasMin, hasMax := inputValueBounds(n, inputType(n))
		if !hasMin && !hasMax && inputType(n) != "range" {
			return false
		}
		v := js.validityFor(n)
		if name == "in-range" {
			return !v.rangeUnderflow && !v.rangeOverflow
		}
		return v.rangeUnderflow || v.rangeOverflow
	case "default":
		if tag == "option" {
			return n.HasAttr("selected")
		}
		if tag == "input" {
			t := inputType(n)
			if t == "checkbox" || t == "radio" {
				return n.HasAttr("checked")
			}
		}
		return js.isFormDefaultButton(n)
	case "link", "any-link":
		return (tag == "a" || tag == "area") && n.HasAttr("href")
	case "read-only":
		if js.designModeOn(n) {
			return false
		}
		if js.nodeContentEditable(n) {
			return false
		}
		if tag == "input" || tag == "textarea" || tag == "select" {
			return js.elementReadOnly(n)
		}
		return true
	case "read-write":
		if tag == "input" || tag == "textarea" {
			return !js.elementReadOnly(n)
		}
		return js.designModeOn(n) || js.nodeContentEditable(n)
	case "valid":
		return js.elementValid(n)
	case "invalid":
		return js.elementInvalid(n)
	case "autofill":
		return false
	}
	return false
}

// isFormDefaultButton reports whether n is its form's default button.
func (js *JS) isFormDefaultButton(n *nodes.Node) bool {
	if n == nil || n.Type() != html.ElementNode {
		return false
	}
	tag := strings.ToLower(n.Data())
	typ := ""
	switch tag {
	case "button":
		typ = buttonEffectiveType(n)
	case "input":
		typ = inputType(n)
		if typ != "submit" && typ != "image" {
			return false
		}
	default:
		return false
	}
	if tag == "button" {
		if typ == "reset" || typ == "button" {
			return false
		}
	}
	form := js.formOwner(n)
	if form == nil {
		return false
	}
	found := (*nodes.Node)(nil)
	root := form
	for root.ParentNode() != nil {
		root = root.ParentNode()
	}
	root.Traverse(func(_ int, c *nodes.Node) {
		if found != nil || c.Type() != html.ElementNode {
			return
		}
		if js.formOwner(c) != form {
			return
		}
		ct := strings.ToLower(c.Data())
		if ct == "button" {
			t := buttonEffectiveType(c)
			if t == "submit" {
				found = c
			}
		} else if ct == "input" {
			t := inputType(c)
			if t == "submit" || t == "image" {
				found = c
			}
		}
	})
	return found == n
}

func containsString(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

// pseudoDirection computes element directionality for the :dir() selector.
func (js *JS) pseudoDirection(n *nodes.Node) string {
	if n == nil || n.Type() != html.ElementNode {
		return "ltr"
	}
	tag := strings.ToLower(n.Data())
	dir := strings.ToLower(strings.TrimSpace(n.Attr("dir")))
	if tag == "input" {
		switch dir {
		case "rtl":
			return "rtl"
		case "auto":
			if d := firstStrongRune(js.inputValue(n)); d != "" {
				return d
			}
		}
		return "ltr"
	}
	if tag == "textarea" {
		switch dir {
		case "rtl":
			return "rtl"
		case "ltr":
			return "ltr"
		case "auto":
			if d := firstStrongRune(js.inputValue(n)); d != "" {
				return d
			}
			return "ltr"
		}
	}
	return htmlDirection(n)
}

// nodeContentEditable reports whether an element is editable via contenteditable.
func (js *JS) nodeContentEditable(n *nodes.Node) bool {
	for cur := n; cur != nil; cur = cur.ParentNode() {
		if cur.Type() != html.ElementNode {
			continue
		}
		val := strings.ToLower(strings.TrimSpace(cur.Attr("contenteditable")))
		switch val {
		case "true", "", "plaintext-only":
			if cur.HasAttr("contenteditable") {
				return true
			}
		case "false":
			return false
		}
	}
	return false
}

// markAllDynamicPseudoAttributes temporarily marks every element with the
// dynamic pseudo-class markers used by the style matcher.
func (js *JS) markAllDynamicPseudoAttributes() func() {
	root := js.Root
	if root == nil {
		return func() {}
	}
	type added struct {
		node *nodes.Node
		key  string
	}
	var pending []added
	root.Traverse(func(_ int, c *nodes.Node) {
		if c.Type() != html.ElementNode {
			return
		}
		dir := js.pseudoDirection(c)
		if dir == "ltr" || dir == "rtl" {
			key := "data-mycel-dir-" + dir
			c.SetAttr(key, "")
			pending = append(pending, added{c, key})
		}
		for _, name := range dynamicPseudoSelectors {
			if js.matchesDynamicPseudo(c, name) {
				key := "data-mycel-pc-" + name
				c.SetAttr(key, "")
				pending = append(pending, added{c, key})
			}
		}
	})
	return func() {
		for _, e := range pending {
			e.node.RemoveAttribute(e.key)
		}
	}
}

// designModeOn reports whether the owning document has designMode enabled.
func (js *JS) designModeOn(n *nodes.Node) bool {
	if n == nil {
		return false
	}
	doc := n.OwnerDocument()
	if doc == nil {
		return false
	}
	js.mu.Lock()
	on := js.designModes[doc] == "on"
	js.mu.Unlock()
	return on
}

// setActiveChain marks the :active chain for a pointer press.
func (js *JS) setActiveChain(n *nodes.Node) {
	js.clearActiveChain()
	if n == nil {
		return
	}
	if js.activeElements == nil {
		js.activeElements = make(map[*nodes.Node]bool)
	}
	add := func(x *nodes.Node) {
		if x == nil || x.Type() != html.ElementNode {
			return
		}
		if !js.activeElements[x] {
			js.activeElements[x] = true
			x.SetAttr("data-mycel-active", "")
			js.markDirty()
		}
	}
	// A label activates its associated control as well.
	if strings.EqualFold(n.Data(), "label") {
		if id := n.Attr("for"); id != "" {
			if doc := n.OwnerDocument(); doc != nil {
				add(js.findByID(doc, id))
			}
		}
	}
	for cur := n; cur != nil; cur = cur.ParentNode() {
		add(cur)
	}
}

func (js *JS) clearActiveChain() {
	for n := range js.activeElements {
		n.RemoveAttribute("data-mycel-active")
	}
	if js.activeElements != nil {
		js.activeElements = make(map[*nodes.Node]bool)
	}
}
