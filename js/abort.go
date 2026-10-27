package js

import (
	"strconv"
	"time"

	"github.com/dop251/goja"
	"github.com/psilva261/mycel/nodes"
	"golang.org/x/net/html"
)

func (js *JS) newDOMExceptionValue(name, msg string) goja.Value {
	vm := js.Runtime
	ctor := vm.Get("DOMException")
	inst, err := vm.New(ctor, vm.ToValue(msg), vm.ToValue(name))
	if err != nil {
		panic(err)
	}
	if code, ok := domErrCodes[name]; ok {
		inst.Set("code", code)
	}
	return inst
}

func (js *JS) newAbortSignal() *goja.Object {
	vm := js.Runtime
	signal := vm.NewObject()
	signal.SetPrototype(js.protos["AbortSignal"])
	signal.Set("__aborted", false)
	signal.Set("__reason", goja.Undefined())
	return signal
}

// abortSignal marks sig aborted and notifies dependents created through
// AbortSignal.any().
func (js *JS) abortSignal(sig *goja.Object, reason goja.Value) {
	vm := js.Runtime
	if sig == nil || sig.Get("__aborted").ToBoolean() {
		return
	}
	if reason == nil || goja.IsUndefined(reason) {
		reason = js.newDOMExceptionValue("AbortError", "signal is aborted without reason")
	}
	sig.Set("__aborted", true)
	sig.Set("__reason", reason)

	if depsVal := sig.Get("__dependents"); depsVal != nil && !goja.IsUndefined(depsVal) && !goja.IsNull(depsVal) {
		if deps, ok := depsVal.Export().([]*goja.Object); ok {
			for _, dep := range deps {
				js.abortSignal(dep, reason)
			}
		}
	}

	js.TriggerEvent(sig, "abort")
	if onabort := sig.Get("onabort"); onabort != nil && !goja.IsUndefined(onabort) && !goja.IsNull(onabort) {
		if f, ok := goja.AssertFunction(onabort); ok {
			ev := vm.NewObject()
			ev.Set("type", "abort")
			ev.Set("target", sig)
			_, _ = f(sig, ev)
		}
	}
}

func (js *JS) abortSignalAny(call goja.FunctionCall) *goja.Object {
	sig := js.newAbortSignal()
	args := call.Argument(0)
	if args == nil || goja.IsUndefined(args) || goja.IsNull(args) {
		return sig
	}
	items := args.ToObject(js.Runtime)
	length := int(items.Get("length").ToInteger())
	for i := 0; i < length; i++ {
		srcVal := items.Get(strconv.Itoa(i))
		if srcVal == nil || goja.IsUndefined(srcVal) || goja.IsNull(srcVal) {
			continue
		}
		src := srcVal.ToObject(js.Runtime)
		depsVal := src.Get("__dependents")
		var deps []*goja.Object
		if depsVal != nil && !goja.IsUndefined(depsVal) && !goja.IsNull(depsVal) {
			deps, _ = depsVal.Export().([]*goja.Object)
		}
		src.Set("__dependents", append(deps, sig))
		if src.Get("__aborted").ToBoolean() {
			js.abortSignal(sig, src.Get("__reason"))
			break
		}
	}
	return sig
}

func (js *JS) installAbortStatics(ctor *goja.Object, frameDoc *nodes.Node) {
	vm := js.Runtime
	ctor.Set("prototype", js.protos["AbortSignal"])
	ctor.Set("abort", func(call goja.FunctionCall) goja.Value {
		sig := js.newAbortSignal()
		reason := call.Argument(0)
		if len(call.Arguments) == 0 || goja.IsUndefined(reason) {
			reason = js.newDOMExceptionValue("AbortError", "signal is aborted without reason")
		}
		js.abortSignal(sig, reason)
		return sig
	})
	ctor.Set("any", func(call goja.FunctionCall) goja.Value {
		return js.abortSignalAny(call)
	})
	ctor.Set("timeout", func(call goja.FunctionCall) goja.Value {
		ms := call.Argument(0).ToInteger()
		if ms < 0 {
			panic(vm.NewTypeError("Timeout must be a non-negative number"))
		}
		sig := js.newAbortSignal()
		time.AfterFunc(time.Duration(ms)*time.Millisecond, func() {
			js.QueueJob(func() {
				if frameDoc != nil && !nodeIsConnected(frameDoc) {
					return
				}
				js.abortSignal(sig, js.newDOMExceptionValue("TimeoutError", "signal timed out"))
			})
		})
		return sig
	})
}

func nodeIsConnected(n *nodes.Node) bool {
	for cur := n; cur != nil; cur = cur.ParentNode() {
		if cur.Type() == html.DocumentNode {
			return true
		}
	}
	return false
}

func (js *JS) initAbortPrototype(createProto func(string, *goja.Object) *goja.Object) {
	vm := js.Runtime
	signalProto := createProto("AbortSignal", js.protos["EventTarget"])
	js.DefineReadOnlyProperty(signalProto, "aborted", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		return this.Get("__aborted")
	})
	js.DefineReadOnlyProperty(signalProto, "reason", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		return this.Get("__reason")
	})

	controllerProto := createProto("AbortController", nil)
	js.DefineReadOnlyProperty(controllerProto, "signal", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		if s := this.Get("__signal"); s != nil {
			return s
		}
		return goja.Undefined()
	})

	controllerProto.Set("abort", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		signalVal := this.Get("__signal")
		if signalVal == nil || goja.IsUndefined(signalVal) {
			return goja.Undefined()
		}
		reason := call.Argument(0)
		js.abortSignal(signalVal.ToObject(vm), reason)
		return goja.Undefined()
	})

	// Override AbortController constructor to initialize signal
	vm.Set("_create_AbortController", func(call goja.FunctionCall) goja.Value {
		obj := vm.NewObject()
		obj.SetPrototype(controllerProto)
		obj.Set("__signal", js.newAbortSignal())
		return obj
	})

	if ctor := vm.Get("AbortSignal"); ctor != nil && !goja.IsUndefined(ctor) {
		if obj := ctor.ToObject(vm); obj != nil {
			js.installAbortStatics(obj, nil)
		}
	}
}
