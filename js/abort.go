package js

import (
	"github.com/dop251/goja"
)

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
		// Fallback/lazy init if needed, but normally handled in factory
		return goja.Undefined()
	})

	controllerProto.Set("abort", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		signalVal := this.Get("__signal")
		if signalVal == nil || goja.IsUndefined(signalVal) {
			return goja.Undefined()
		}
		signal := signalVal.ToObject(vm)
		if signal.Get("__aborted").ToBoolean() {
			return goja.Undefined()
		}
		reason := call.Argument(0)
		if goja.IsUndefined(reason) {
			// In modern browsers, this defaults to a DOMException "AbortError"
			reason = vm.ToValue("AbortError")
		}
		signal.Set("__aborted", true)
		signal.Set("__reason", reason)
		js.TriggerEvent(signal, "abort")

		onabort := signal.Get("onabort")
		if onabort != nil && !goja.IsUndefined(onabort) {
			if f, ok := goja.AssertFunction(onabort); ok {
				f(signal, vm.NewObject()) // Simplified event object
			}
		}

		return goja.Undefined()
	})

	// Override AbortController constructor to initialize signal
	vm.Set("_create_AbortController", func(call goja.FunctionCall) goja.Value {
		obj := vm.NewObject()
		obj.SetPrototype(controllerProto)

		signal := vm.NewObject()
		signal.SetPrototype(signalProto)
		signal.Set("__aborted", false)
		signal.Set("__reason", goja.Undefined())

		obj.Set("__signal", signal)
		return obj
	})
}
