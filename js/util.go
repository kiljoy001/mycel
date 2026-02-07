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

func (js *JS) throwDOMException(name, msg string) {
	vm := js.Runtime
	ctor := vm.Get("DOMException")
	inst, err := vm.New(ctor, vm.ToValue(msg), vm.ToValue(name))
	if err != nil {
		panic(err)
	}
	panic(inst)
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
