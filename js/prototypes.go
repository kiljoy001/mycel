package js

import (
	"fmt"

	"github.com/dop251/goja"
)

func (js *JS) initPrototypes() {
	vm := js.Runtime

	createProto := func(name string, parent *goja.Object) *goja.Object {
		proto := vm.NewObject()
		if parent != nil {
			proto.SetPrototype(parent)
		}
		js.protos[name] = proto

		helperName := "_create_" + name
		vm.Set(helperName, func(call goja.FunctionCall) goja.Value {
			instance := vm.NewObject()
			instance.SetPrototype(proto)
			return instance
		})

		vm.RunString(fmt.Sprintf("%s = function() { return %s(); };", name, helperName))
		ctor := vm.Get(name).ToObject(vm)
		ctor.Set("prototype", proto)
		proto.Set("constructor", ctor)

		return proto
	}

	js.initEventTargetPrototype(createProto)
	js.initNodePrototype(createProto)
	js.initElementPrototype(createProto)
	js.initHTMLElementPrototype(createProto)
	js.initDocumentPrototype(createProto)
	js.initCharacterDataPrototype(createProto)
	js.initCollectionsPrototypes(createProto)
	js.initEventPrototypes(createProto)
	js.initXPathResultPrototype(createProto)
	js.initStylePrototypes(createProto)
	js.initMiscPrototypes(createProto)
}
