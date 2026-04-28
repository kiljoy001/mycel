package js

import (
	"github.com/dop251/goja"
)

func (js *JS) initGeometryPrototypes(createProto func(string, *goja.Object) *goja.Object) {
	vm := js.Runtime

	rectProto := createProto("DOMRect", nil)
	rectProto.DefineAccessorProperty("x",
		vm.ToValue(func(call goja.FunctionCall) goja.Value { return call.This.ToObject(vm).Get("_x") }),
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			call.This.ToObject(vm).Set("_x", call.Argument(0))
			return goja.Undefined()
		}), goja.FLAG_TRUE, goja.FLAG_TRUE)
	rectProto.DefineAccessorProperty("y",
		vm.ToValue(func(call goja.FunctionCall) goja.Value { return call.This.ToObject(vm).Get("_y") }),
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			call.This.ToObject(vm).Set("_y", call.Argument(0))
			return goja.Undefined()
		}), goja.FLAG_TRUE, goja.FLAG_TRUE)
	rectProto.DefineAccessorProperty("width",
		vm.ToValue(func(call goja.FunctionCall) goja.Value { return call.This.ToObject(vm).Get("_width") }),
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			call.This.ToObject(vm).Set("_width", call.Argument(0))
			return goja.Undefined()
		}), goja.FLAG_TRUE, goja.FLAG_TRUE)
	rectProto.DefineAccessorProperty("height",
		vm.ToValue(func(call goja.FunctionCall) goja.Value { return call.This.ToObject(vm).Get("_height") }),
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			call.This.ToObject(vm).Set("_height", call.Argument(0))
			return goja.Undefined()
		}), goja.FLAG_TRUE, goja.FLAG_TRUE)

	rectProto.DefineAccessorProperty("top",
		vm.ToValue(func(call goja.FunctionCall) goja.Value { return call.This.ToObject(vm).Get("_y") }), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)
	rectProto.DefineAccessorProperty("left",
		vm.ToValue(func(call goja.FunctionCall) goja.Value { return call.This.ToObject(vm).Get("_x") }), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)
	rectProto.DefineAccessorProperty("right",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			this := call.This.ToObject(vm)
			return vm.ToValue(this.Get("_x").ToFloat() + this.Get("_width").ToFloat())
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)
	rectProto.DefineAccessorProperty("bottom",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			this := call.This.ToObject(vm)
			return vm.ToValue(this.Get("_y").ToFloat() + this.Get("_height").ToFloat())
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	vm.Set("DOMRect", func(call goja.ConstructorCall) *goja.Object {
		x := call.Argument(0)
		y := call.Argument(1)
		w := call.Argument(2)
		h := call.Argument(3)
		obj := call.This
		if obj == nil {
			obj = vm.NewObject()
		}
		obj.SetPrototype(rectProto)
		obj.Set("_x", x)
		obj.Set("_y", y)
		obj.Set("_width", w)
		obj.Set("_height", h)
		return obj
	})
	vm.Get("DOMRect").ToObject(vm).Set("prototype", rectProto)
	rectProto.Set("constructor", vm.Get("DOMRect"))

	pointProto := createProto("DOMPoint", nil)
	vm.Set("DOMPoint", func(call goja.ConstructorCall) *goja.Object {
		x := call.Argument(0)
		y := call.Argument(1)
		z := call.Argument(2)
		w := call.Argument(3)
		obj := call.This
		obj.SetPrototype(pointProto)
		obj.Set("x", x)
		obj.Set("y", y)
		obj.Set("z", z)
		obj.Set("w", w)
		return obj
	})
}

func (js *JS) wrapDOMRect(x, y, w, h float64) goja.Value {
	vm := js.Runtime
	ctor, _ := goja.AssertConstructor(vm.Get("DOMRect"))
	obj, _ := ctor(nil, vm.ToValue(x), vm.ToValue(y), vm.ToValue(w), vm.ToValue(h))
	return obj
}
