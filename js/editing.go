package js

import (
	"strings"

	"github.com/dop251/goja"
	"github.com/psilva261/mycel/nodes"
	"golang.org/x/net/html"
)

func (js *JS) selectionRanges(this *goja.Object) []goja.Value {
	v := this.Get("__ranges")
	if v == nil || goja.IsUndefined(v) || goja.IsNull(v) {
		return nil
	}
	r, _ := v.Export().([]goja.Value)
	return r
}

func (js *JS) selectionRange(this *goja.Object) *goja.Object {
	rs := js.selectionRanges(this)
	if len(rs) == 0 {
		return nil
	}
	return rs[len(rs)-1].ToObject(js.Runtime)
}

func (js *JS) selectionText(this *goja.Object) string {
	var b strings.Builder
	for _, rv := range js.selectionRanges(this) {
		r := rv.ToObject(js.Runtime)
		c := js.unwrapNode(r.Get("__startContainer"))
		if c == nil {
			continue
		}
		b.WriteString(c.InnerText())
	}
	return b.String()
}

func (js *JS) initSelectionEditing() {
	vm := js.Runtime
	proto := js.protos["Selection"]
	if proto != nil {
		proto.Set("toString", func(call goja.FunctionCall) goja.Value {
			return vm.ToValue(js.selectionText(call.This.ToObject(vm)))
		})
		proto.DefineAccessorProperty("isCollapsed",
			vm.ToValue(func(call goja.FunctionCall) goja.Value {
				r := js.selectionRange(call.This.ToObject(vm))
				if r == nil {
					return vm.ToValue(true)
				}
				return vm.ToValue(r.Get("__startContainer") == r.Get("__endContainer") && r.Get("__startOffset").ToInteger() == r.Get("__endOffset").ToInteger())
			}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)
		proto.DefineAccessorProperty("type",
			vm.ToValue(func(call goja.FunctionCall) goja.Value {
				if len(js.selectionRanges(call.This.ToObject(vm))) == 0 {
					return vm.ToValue("None")
				}
				r := js.selectionRange(call.This.ToObject(vm))
				if r != nil && r.Get("__startContainer") == r.Get("__endContainer") && r.Get("__startOffset").ToInteger() == r.Get("__endOffset").ToInteger() {
					return vm.ToValue("Caret")
				}
				return vm.ToValue("Range")
			}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)
		for _, pair := range [][2]string{{"anchorNode", "__startContainer"}, {"anchorOffset", "__startOffset"}, {"focusNode", "__endContainer"}, {"focusOffset", "__endOffset"}} {
			key := pair[1]
			prop := pair[0]
			proto.DefineAccessorProperty(prop,
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					r := js.selectionRange(call.This.ToObject(vm))
					if r == nil {
						return goja.Null()
					}
					return r.Get(key)
				}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)
		}
		proto.Set("collapseToStart", func(call goja.FunctionCall) goja.Value {
			this := call.This.ToObject(vm)
			if r := js.selectionRange(this); r != nil {
				r.Set("__endContainer", r.Get("__startContainer"))
				r.Set("__endOffset", r.Get("__startOffset"))
			}
			return goja.Undefined()
		})
		proto.Set("collapseToEnd", func(call goja.FunctionCall) goja.Value {
			this := call.This.ToObject(vm)
			if r := js.selectionRange(this); r != nil {
				r.Set("__startContainer", r.Get("__endContainer"))
				r.Set("__startOffset", r.Get("__endOffset"))
			}
			return goja.Undefined()
		})
		proto.Set("removeRange", func(call goja.FunctionCall) goja.Value {
			this := call.This.ToObject(vm)
			target := call.Argument(0)
			var keep []goja.Value
			for _, rv := range js.selectionRanges(this) {
				if !rv.StrictEquals(target) {
					keep = append(keep, rv)
				}
			}
			this.Set("__ranges", vm.ToValue(keep))
			return goja.Undefined()
		})
		proto.Set("setBaseAndExtent", func(call goja.FunctionCall) goja.Value {
			if len(call.Arguments) < 4 {
				panic(vm.NewTypeError("setBaseAndExtent requires four arguments"))
			}
			anchor := call.Argument(0)
			anchorOffset := call.Argument(1)
			focus := call.Argument(2)
			focusOffset := call.Argument(3)
			this := call.This.ToObject(vm)
			anchorNode := js.unwrapNode(anchor)
			focusNode := js.unwrapNode(focus)
			if anchorNode == nil || focusNode == nil {
				panic(vm.NewTypeError("setBaseAndExtent requires nodes"))
			}
			checkOffset := func(n *nodes.Node, off goja.Value) {
				i := int(off.ToInteger())
				limit := len(n.Children)
				if n.Type() == html.TextNode || n.Type() == html.NodeType(12) || n.Type() == html.CommentNode {
					limit = len([]rune(n.Data()))
				}
				if i < 0 || i > limit {
					js.throwDOMException("IndexSizeError", "offset is outside the node")
				}
			}
			checkOffset(anchorNode, anchorOffset)
			checkOffset(focusNode, focusOffset)
			if !js.nodeInSelectionDocument(anchorNode) || !js.nodeInSelectionDocument(focusNode) {
				this.Set("__ranges", vm.ToValue([]goja.Value{}))
				return goja.Undefined()
			}
			rObj := vm.NewObject()
			if p, ok := js.protos["Range"]; ok {
				rObj.SetPrototype(p)
			}
			rObj.Set("__startContainer", anchor)
			rObj.Set("__startOffset", anchorOffset)
			rObj.Set("__endContainer", focus)
			rObj.Set("__endOffset", focusOffset)
			js.registerActiveRange(rObj, true)
			this.Set("__ranges", vm.ToValue([]goja.Value{rObj}))
			return goja.Undefined()
		})
		proto.Set("deleteFromDocument", func(call goja.FunctionCall) goja.Value {
			js.deleteSelection(call.This.ToObject(vm))
			return goja.Undefined()
		})
	}
}

func (js *JS) deleteSelection(sel *goja.Object) bool {
	r := js.selectionRange(sel)
	if r == nil {
		return false
	}
	start := js.unwrapNode(r.Get("__startContainer"))
	end := js.unwrapNode(r.Get("__endContainer"))
	so := int(r.Get("__startOffset").ToInteger())
	eo := int(r.Get("__endOffset").ToInteger())
	if start == nil || end == nil || start != end {
		return false
	}
	if start.Type() == html.TextNode {
		t := []rune(start.Text)
		if so < 0 {
			so = 0
		}
		if eo > len(t) {
			eo = len(t)
		}
		if so <= eo && eo <= len(t) {
			start.Text = string(append(t[:so], t[eo:]...))
			if start.DomSubtree != nil {
				start.DomSubtree.Data = start.Text
			}
			return true
		}
	}
	return false
}

func (js *JS) insertTextAtSelection(text string) bool {
	vm := js.Runtime
	sel := js.getSelection(goja.FunctionCall{This: vm.GlobalObject()}).ToObject(vm)
	r := js.selectionRange(sel)
	if r == nil {
		return false
	}
	container := js.unwrapNode(r.Get("__startContainer"))
	if container == nil {
		return false
	}
	offset := int(r.Get("__startOffset").ToInteger())
	node := &nodes.Node{
		DomSubtree: &html.Node{Type: html.TextNode, Data: text},
		Text:       text,
		Wrappable:  true,
	}
	if container.Type() == html.TextNode {
		parent := container.ParentNode()
		if parent == nil {
			return false
		}
		idx := 0
		for i, c := range parent.Children {
			if c == container {
				idx = i
				break
			}
		}
		parent.InsertBefore(node, parent.Children[minInt(idx+1, len(parent.Children))])
		return true
	}
	if offset < 0 {
		offset = 0
	}
	if offset > len(container.Children) {
		offset = len(container.Children)
	}
	container.InsertBefore(node, container.Children[minInt(offset, len(container.Children))])
	return true
}

func (js *JS) initEditingCommands() {
	vm := js.Runtime
	doc := js.protos["Document"]
	if doc == nil {
		return
	}
	doc.Set("execCommand", func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) == 0 {
			panic(vm.NewTypeError("execCommand: 1 argument required"))
		}
		cmd := strings.ToLower(call.Argument(0).String())
		value := ""
		if len(call.Arguments) > 2 {
			value = call.Argument(2).String()
		}
		selVal := js.getSelection(goja.FunctionCall{This: vm.GlobalObject()})
		sel := selVal.ToObject(vm)
		switch cmd {
		case "inserttext":
			return vm.ToValue(js.insertTextAtSelection(value))
		case "delete", "forwarddelete":
			return vm.ToValue(js.deleteSelection(sel))
		case "selectall":
			body := js.Document.Get("body")
			if body != nil {
				sel.Set("__ranges", vm.ToValue([]goja.Value{}))
				proto := js.protos["Selection"]
				if proto != nil {
					if fn, ok := goja.AssertFunction(proto.Get("selectAllChildren")); ok {
						_, _ = fn(sel, body)
					}
				}
			}
			return vm.ToValue(true)
		}
		return vm.ToValue(false)
	})
	doc.Set("queryCommandSupported", func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) == 0 {
			panic(vm.NewTypeError("queryCommandSupported: 1 argument required"))
		}
		switch strings.ToLower(call.Argument(0).String()) {
		case "inserttext", "delete", "forwarddelete", "selectall":
			return vm.ToValue(true)
		}
		return vm.ToValue(false)
	})
	doc.Set("queryCommandEnabled", func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) == 0 {
			panic(vm.NewTypeError("queryCommandEnabled: 1 argument required"))
		}
		return vm.ToValue(true)
	})
	doc.Set("queryCommandState", func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) == 0 {
			panic(vm.NewTypeError("queryCommandState: 1 argument required"))
		}
		return vm.ToValue(false)
	})
	doc.Set("queryCommandValue", func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) == 0 {
			panic(vm.NewTypeError("queryCommandValue: 1 argument required"))
		}
		return vm.ToValue("")
	})
}
