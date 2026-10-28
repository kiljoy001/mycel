package js

import (
	"strings"

	"github.com/dop251/goja"
	"github.com/psilva261/mycel/nodes"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// elementStreamState is the accumulated HTML text and script bookkeeping for
// a single streamHTMLUnsafe()/streamAppendHTMLUnsafe() stream.
type elementStreamState struct {
	buffer     strings.Builder
	parsed     []*nodes.Node
	base       []*nodes.Node
	baseTail   *nodes.Node
	baseText   string
	appendMode bool
	runScripts bool
	executed   int
	sanitizer  *streamSanitizer
}

// streamRunScripts reports whether the options object passed to a stream
// method enables script execution.
func streamRunScripts(vm *goja.Runtime, options goja.Value) bool {
	if options == nil || goja.IsUndefined(options) || goja.IsNull(options) {
		return false
	}
	if _, ok := options.(*goja.Object); !ok {
		return false
	}
	v := options.ToObject(vm).Get("runScripts")
	return v != nil && !goja.IsUndefined(v) && !goja.IsNull(v) && v.ToBoolean()
}

// newHTMLStream implements streamHTMLUnsafe()/streamAppendHTMLUnsafe() on the
// supplied node. The returned value is a WritableStream whose writes are
// parsed as an HTML fragment and merged into the node incrementally.
func (js *JS) newHTMLStream(call goja.FunctionCall, appendMode bool) goja.Value {
	vm := js.Runtime
	n := js.unwrapNode(call.This)
	if n == nil {
		panic(vm.NewTypeError("Illegal invocation"))
	}
	if arg := call.Argument(0); (arg == nil || goja.IsUndefined(arg)) && js.trustedTypesRequired() {
		panic(vm.NewTypeError("This document requires 'TrustedHTML' assignment"))
	}
	opts := call.Argument(0)
	var sanitizerValue goja.Value
	if opts != nil && !goja.IsUndefined(opts) && !goja.IsNull(opts) {
		if o, ok := opts.(*goja.Object); ok {
			sanitizerValue = o.Get("sanitizer")
		}
	}
	st := &elementStreamState{
		runScripts: streamRunScripts(vm, opts),
		appendMode: appendMode,
		sanitizer:  sanitizerConfigFromValue(vm, sanitizerValue),
	}
	if appendMode {
		st.base = append([]*nodes.Node(nil), n.Children...)
		if len(st.base) > 0 {
			if last := st.base[len(st.base)-1]; last.Type() == html.TextNode {
				st.baseTail = last
				st.baseText = last.Data()
			}
		}
	}
	if !appendMode {
		// A new streamHTMLUnsafe() clears the node immediately.
		n.SetInnerHTML("")
		js.markDirty()
	}

	ctorValue := vm.Get("WritableStream")
	ctor, ok := goja.AssertConstructor(ctorValue)
	if !ok {
		panic(vm.NewTypeError("WritableStream is not available"))
	}
	sink := vm.NewObject()
	sink.Set("write", func(wcall goja.FunctionCall) goja.Value {
		js.streamWriteChunk(n, st, wcall.Argument(0))
		return goja.Undefined()
	})
	sink.Set("close", func(goja.FunctionCall) goja.Value { return goja.Undefined() })
	sink.Set("abort", func(goja.FunctionCall) goja.Value { return goja.Undefined() })
	stream, err := ctor(nil, sink)
	if err != nil {
		panic(err)
	}
	return stream
}

// streamWriteChunk appends chunk to the stream buffer, parses the accumulated
// HTML and merges the resulting nodes into the target node.
func (js *JS) streamWriteChunk(n *nodes.Node, st *elementStreamState, chunk goja.Value) {
	if chunk != nil {
		if _, isSymbol := chunk.(*goja.Symbol); isSymbol {
			panic(js.Runtime.NewTypeError("Cannot convert a Symbol value to a string"))
		}
	}
	text := "undefined"
	if chunk != nil && !goja.IsUndefined(chunk) {
		if goja.IsNull(chunk) {
			text = "null"
		} else {
			text = chunk.ToString().String()
		}
	}
	st.buffer.WriteString(text)
	js.applyStreamBuffer(n, st)
}

// applyStreamBuffer re-parses the stream's accumulated HTML and updates the
// target node. Only complete constructs are merged; a partially received tag
// stays buffered until the rest arrives.
func (js *JS) applyStreamBuffer(n *nodes.Node, st *elementStreamState) {
	buf := st.buffer.String()
	staging := &nodes.Node{
		DomSubtree: &html.Node{Type: html.ElementNode, Data: "div", DataAtom: atom.Div},
		Wrappable:  true,
	}
	staging.SetOwner(n.OwnerDocument())
	if err := staging.SetInnerHTML(buf); err != nil {
		return
	}
	if st.sanitizer != nil {
		st.sanitizer.sanitize(staging)
	}
	parsed := append([]*nodes.Node(nil), staging.Children...)
	parsed = trimIncompleteScripts(parsed, buf)

	if st.appendMode && len(st.base) > 0 {
		for _, old := range st.parsed {
			if old.ParentNode() == n {
				n.RemoveChild(old)
			}
		}
		if st.baseTail != nil && st.baseTail.ParentNode() == n {
			st.baseTail.SetData(st.baseText)
		}
		if len(parsed) > 0 && st.baseTail != nil && parsed[0].Type() == html.TextNode {
			st.baseTail.SetData(st.baseText + parsed[0].Data())
			parsed = parsed[1:]
		}
		for _, c := range parsed {
			detach(c)
			js.disableScripts(c)
			n.AppendChild(c)
		}
		st.parsed = parsed
	} else if streamParsedIsSuffix(n, st.parsed) {
		for _, old := range st.parsed {
			if old.ParentNode() == n {
				n.RemoveChild(old)
			}
		}
		for _, c := range parsed {
			detach(c)
			js.disableScripts(c)
			n.AppendChild(c)
		}
		st.parsed = parsed
	} else {
		// Another stream has since appended content. Add only the nodes this
		// stream has grown by, keeping global write order.
		if len(parsed) > len(st.parsed) {
			fresh := parsed[len(st.parsed):]
			for _, c := range fresh {
				detach(c)
				js.disableScripts(c)
				n.AppendChild(c)
			}
			st.parsed = parsed
		}
	}

	mergeTrailingTextNodes(n)
	js.applyPartialUpdates(n)
	js.markDirty()
	js.runStreamScripts(n, st, parsed)
}

// streamParsedIsSuffix reports whether the nodes this stream contributed are
// still a contiguous suffix of the target's children.
func streamParsedIsSuffix(n *nodes.Node, parsed []*nodes.Node) bool {
	if len(parsed) == 0 {
		return true
	}
	kids := n.Children
	if len(kids) < len(parsed) {
		return false
	}
	off := len(kids) - len(parsed)
	for i, c := range parsed {
		if kids[off+i] != c {
			return false
		}
	}
	return true
}

// mergeTrailingTextNodes coalesces adjacent text children, matching how a
// parser appends text to an existing text node.
func mergeTrailingTextNodes(n *nodes.Node) {
	for len(n.Children) >= 2 {
		last := n.Children[len(n.Children)-1]
		prev := n.Children[len(n.Children)-2]
		if last.Type() != html.TextNode || prev.Type() != html.TextNode {
			return
		}
		prev.SetData(prev.Data() + last.Data())
		n.RemoveChild(last)
	}
}

func detach(c *nodes.Node) {
	if p := c.ParentNode(); p != nil {
		p.RemoveChild(c)
	}
}

// trimIncompleteScripts drops any trailing content that belongs to a script
// whose closing tag has not arrived yet.
func trimIncompleteScripts(parsed []*nodes.Node, buf string) []*nodes.Node {
	complete := completeScriptCount(buf)
	seen := 0
	for i, c := range parsed {
		if isScriptNode(c) {
			seen++
			if seen > complete {
				return parsed[:i]
			}
		}
	}
	return parsed
}

func isScriptNode(n *nodes.Node) bool {
	return n.Type() == html.ElementNode && strings.EqualFold(n.Data(), "script")
}

// runStreamScripts executes scripts that have been fully received.
func (js *JS) runStreamScripts(n *nodes.Node, st *elementStreamState, parsed []*nodes.Node) {
	var scripts []*nodes.Node
	for _, c := range parsed {
		collectScripts(c, &scripts)
	}
	if !st.runScripts || !nodeConnectedToDocument(n) {
		return
	}
	for _, script := range scripts[st.executed:] {
		code := script.ContentString(true)
		st.executed++
		if strings.TrimSpace(code) == "" {
			continue
		}
		js.executeStreamScript(script, code)
	}
}

func collectScripts(n *nodes.Node, out *[]*nodes.Node) {
	if isScriptNode(n) {
		*out = append(*out, n)
	}
	for _, c := range n.Children {
		collectScripts(c, out)
	}
}

// completeScriptCount counts how many <script> elements in buf have received
// their closing tag.
func completeScriptCount(buf string) int {
	lower := strings.ToLower(buf)
	count := 0
	idx := 0
	for {
		i := strings.Index(lower[idx:], "<script")
		if i < 0 {
			break
		}
		i += idx
		end := strings.Index(lower[i:], "</script")
		if end < 0 {
			break
		}
		count++
		idx = i + end + len("</script")
	}
	return count
}

// executeStreamScript runs markup that arrived through a streamed fragment.
func (js *JS) executeStreamScript(script *nodes.Node, code string) {
	js.markScriptExecuted(script)
	js.scriptStack = append(js.scriptStack, script)
	defer func() { js.scriptStack = js.scriptStack[:len(js.scriptStack)-1] }()
	_, _ = js.Runtime.RunString(code)
}

// trustedTypesRequired reports whether the document's CSP requires Trusted
// Types for script injection sinks.
func (js *JS) trustedTypesRequired() bool {
	doc := js.Root
	if doc == nil {
		return false
	}
	var found bool
	var walk func(*nodes.Node)
	walk = func(n *nodes.Node) {
		if found {
			return
		}
		if n.Type() == html.ElementNode && strings.EqualFold(n.Data(), "meta") &&
			strings.EqualFold(n.Attr("http-equiv"), "Content-Security-Policy") &&
			strings.Contains(strings.ToLower(n.Attr("content")), "require-trusted-types-for") {
			found = true
			return
		}
		for _, c := range n.Children {
			walk(c)
		}
	}
	walk(doc)
	return found
}
