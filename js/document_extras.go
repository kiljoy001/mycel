package js

import (
	"github.com/dop251/goja"
	"github.com/psilva261/mycel/nodes"
	"strings"

	"golang.org/x/net/html"
)

// initDocumentExtras adds the Document interface members that are not part of
// the core parsing/accessor implementation.
func (js *JS) initDocumentExtras() {
	vm := js.Runtime
	proto := js.protos["Document"]
	if proto == nil {
		return
	}

	js.DefineEventHandler(proto, "visibilitychange")
	js.DefineEventHandler(proto, "readystatechange")

	proto.DefineAccessorProperty("designMode",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n == nil {
				return vm.ToValue("off")
			}
			js.mu.Lock()
			mode := js.designModes[n]
			js.mu.Unlock()
			if mode == "" {
				mode = "off"
			}
			return vm.ToValue(mode)
		}),
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n == nil {
				return goja.Undefined()
			}
			mode := "off"
			if v := call.Argument(0); v != nil && !goja.IsUndefined(v) && !goja.IsNull(v) {
				s := v.String()
				if s == "on" {
					mode = "on"
				}
			}
			js.mu.Lock()
			if js.designModes == nil {
				js.designModes = make(map[*nodes.Node]string)
			}
			js.designModes[n] = mode
			js.mu.Unlock()
			return goja.Undefined()
		}), goja.FLAG_TRUE, goja.FLAG_TRUE)

	proto.DefineAccessorProperty("hidden",
		vm.ToValue(func(call goja.FunctionCall) goja.Value { return vm.ToValue(false) }),
		nil, goja.FLAG_TRUE, goja.FLAG_TRUE)
	proto.DefineAccessorProperty("visibilityState",
		vm.ToValue(func(call goja.FunctionCall) goja.Value { return vm.ToValue("visible") }),
		nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	proto.Set("hasFocus", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil {
			panic(vm.NewTypeError("Value of 'this' is not a Document"))
		}
		return vm.ToValue(js.isInMainDocument(n))
	})

	proto.Set("writeln", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil {
			panic(vm.NewTypeError("Value of 'this' is not a Document"))
		}
		markup := ""
		for _, arg := range call.Arguments {
			markup += arg.String()
		}
		markup += "\n"
		body := n.Find("body")
		if body == nil {
			body = n.Find("html")
			if body == nil {
				body = n
			}
		}
		parsed, _ := html.ParseFragment(strings.NewReader(markup), cleanParseContext(body.DomSubtree))
		for _, np := range parsed {
			body.AppendChild(nodes.FromHTML(np))
		}
		return goja.Undefined()
	})

	proto.Set("queryCommandIndeterm", func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) == 0 {
			panic(vm.NewTypeError("queryCommandIndeterm: 1 argument required"))
		}
		return vm.ToValue(false)
	})

}
