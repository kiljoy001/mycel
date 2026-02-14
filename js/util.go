package js

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf16"

	"github.com/dop251/goja"
	"github.com/evanw/esbuild/pkg/api"
	"github.com/psilva261/mycel/nodes"
	"github.com/psilva261/mycel/style"
	"golang.org/x/net/html"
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

func transpile(code string) (string, error) {
	code = fixUnicodeEscapes(code)
	res := api.Transform(code, api.TransformOptions{
		Target: api.ES2015,
		Loader: api.LoaderJS,
	})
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
	nextUpper := false
	for _, r := range s {
		if r == '-' {
			nextUpper = true
			continue
		}
		if nextUpper {
			sb.WriteRune(r - 32)
			nextUpper = false
		} else {
			sb.WriteRune(r)
		}
	}
	return sb.String()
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

func (js *JS) domNodeName(n *nodes.Node) string {
	if n == nil {
		return ""
	}
	nt := js.domNodeType(n)
	switch nt {
	case 1: // ELEMENT_NODE
		name := n.Data()
		if js.isHTMLDocument(n) {
			return strings.ToUpper(name)
		}
		return name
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
