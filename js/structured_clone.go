package js

import (
	"fmt"
	"math/big"

	"github.com/dop251/goja"
)

const mycelWASMModuleKey = "__mycelWASMModule"

type clonedUndefined struct{}
type clonedNull struct{}

type clonedArrayBuffer struct {
	Bytes []byte
}

type clonedTypedArray struct {
	Constructor string
	Bytes       []byte
}

type clonedWASMModule struct {
	Bytes []byte
}

func structuredCloneExport(vm *goja.Runtime, value goja.Value, transfer goja.Value) (interface{}, error) {
	seen := make(map[*goja.Object]interface{})
	cloned, err := structuredCloneExportValue(vm, value, seen)
	if err != nil {
		return nil, err
	}
	if err := detachTransferables(vm, transfer); err != nil {
		return nil, err
	}
	return cloned, nil
}

func structuredCloneExportValue(vm *goja.Runtime, value goja.Value, seen map[*goja.Object]interface{}) (interface{}, error) {
	if value == nil || goja.IsUndefined(value) {
		return clonedUndefined{}, nil
	}
	if goja.IsNull(value) {
		return clonedNull{}, nil
	}

	switch exported := value.Export().(type) {
	case bool, string, int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64, float32, float64:
		return exported, nil
	case *big.Int:
		return new(big.Int).Set(exported), nil
	case goja.ArrayBuffer:
		return clonedArrayBuffer{Bytes: append([]byte(nil), exported.Bytes()...)}, nil
	case []byte:
		return clonedTypedArray{Constructor: "Uint8Array", Bytes: append([]byte(nil), exported...)}, nil
	}

	obj, ok := value.(*goja.Object)
	if !ok {
		return value.Export(), nil
	}
	if cached, ok := seen[obj]; ok {
		return cached, nil
	}

	if moduleVal := obj.Get(mycelWASMModuleKey); moduleVal != nil && !goja.IsUndefined(moduleVal) && !goja.IsNull(moduleVal) {
		if module, ok := moduleVal.Export().(*browserWASMModule); ok {
			return clonedWASMModule{Bytes: append([]byte(nil), module.bytes...)}, nil
		}
	}

	if arr, ok := value.Export().(goja.ArrayBuffer); ok {
		return clonedArrayBuffer{Bytes: append([]byte(nil), arr.Bytes()...)}, nil
	}
	if typed, ok := cloneTypedArrayView(vm, obj); ok {
		return typed, nil
	}

	if obj.ClassName() == "Array" {
		length := int(obj.Get("length").ToInteger())
		items := make([]interface{}, length)
		seen[obj] = items
		for i := 0; i < length; i++ {
			item, err := structuredCloneExportValue(vm, obj.Get(fmt.Sprintf("%d", i)), seen)
			if err != nil {
				return nil, err
			}
			items[i] = item
		}
		return items, nil
	}

	if _, ok := goja.AssertFunction(value); ok {
		return nil, fmt.Errorf("functions cannot be structured cloned")
	}

	out := make(map[string]interface{})
	seen[obj] = out
	for _, key := range obj.Keys() {
		item, err := structuredCloneExportValue(vm, obj.Get(key), seen)
		if err != nil {
			return nil, err
		}
		out[key] = item
	}
	return out, nil
}

func cloneTypedArrayView(vm *goja.Runtime, obj *goja.Object) (clonedTypedArray, bool) {
	buffer := obj.Get("buffer")
	if buffer == nil || goja.IsUndefined(buffer) || goja.IsNull(buffer) {
		return clonedTypedArray{}, false
	}
	ab, ok := buffer.Export().(goja.ArrayBuffer)
	if !ok {
		return clonedTypedArray{}, false
	}
	byteLength := obj.Get("byteLength")
	if byteLength == nil || goja.IsUndefined(byteLength) || goja.IsNull(byteLength) {
		return clonedTypedArray{}, false
	}
	byteOffset := obj.Get("byteOffset")
	offset := int(byteOffset.ToInteger())
	length := int(byteLength.ToInteger())
	raw := ab.Bytes()
	if offset < 0 || length < 0 || offset > len(raw) || offset+length > len(raw) {
		return clonedTypedArray{}, false
	}

	constructor := "Uint8Array"
	if ctor := obj.Get("constructor"); ctor != nil && !goja.IsUndefined(ctor) && !goja.IsNull(ctor) {
		if name := ctor.ToObject(vm).Get("name"); name != nil && !goja.IsUndefined(name) && !goja.IsNull(name) {
			constructor = name.String()
		}
	}
	if !isCloneableBufferView(constructor) {
		return clonedTypedArray{}, false
	}
	return clonedTypedArray{Constructor: constructor, Bytes: append([]byte(nil), raw[offset:offset+length]...)}, true
}

func isCloneableBufferView(constructor string) bool {
	switch constructor {
	case "DataView",
		"Int8Array", "Uint8Array", "Uint8ClampedArray",
		"Int16Array", "Uint16Array",
		"Int32Array", "Uint32Array",
		"Float32Array", "Float64Array",
		"BigInt64Array", "BigUint64Array":
		return true
	default:
		return false
	}
}

func structuredCloneImport(vm *goja.Runtime, value interface{}) (goja.Value, error) {
	switch v := value.(type) {
	case clonedUndefined:
		return goja.Undefined(), nil
	case clonedNull:
		return goja.Null(), nil
	case nil:
		return goja.Null(), nil
	case bool, string, int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64, float32, float64:
		return vm.ToValue(v), nil
	case *big.Int:
		if bi := vm.Get("BigInt"); bi != nil && !goja.IsUndefined(bi) && !goja.IsNull(bi) {
			if call, ok := goja.AssertFunction(bi); ok {
				if out, err := call(goja.Undefined(), vm.ToValue(v.String())); err == nil {
					return out, nil
				}
			}
		}
		return vm.ToValue(v.String()), nil
	case clonedArrayBuffer:
		return vm.ToValue(vm.NewArrayBuffer(append([]byte(nil), v.Bytes...))), nil
	case clonedTypedArray:
		return importTypedArray(vm, v)
	case clonedWASMModule:
		return importWASMModule(vm, v.Bytes)
	case []interface{}:
		items := make([]interface{}, len(v))
		for i, item := range v {
			cloned, err := structuredCloneImport(vm, item)
			if err != nil {
				return nil, err
			}
			items[i] = cloned
		}
		return vm.NewArray(items...), nil
	case map[string]interface{}:
		obj := vm.NewObject()
		for key, item := range v {
			cloned, err := structuredCloneImport(vm, item)
			if err != nil {
				return nil, err
			}
			obj.Set(key, cloned)
		}
		return obj, nil
	default:
		return vm.ToValue(v), nil
	}
}

func importTypedArray(vm *goja.Runtime, typed clonedTypedArray) (goja.Value, error) {
	buffer := vm.NewArrayBuffer(append([]byte(nil), typed.Bytes...))
	if typed.Constructor == "DataView" {
		ctor := vm.Get("DataView")
		if ctor == nil || goja.IsUndefined(ctor) || goja.IsNull(ctor) {
			return vm.ToValue(buffer), nil
		}
		return vm.New(ctor, vm.ToValue(buffer))
	}

	ctor := vm.Get(typed.Constructor)
	if ctor == nil || goja.IsUndefined(ctor) || goja.IsNull(ctor) {
		ctor = vm.Get("Uint8Array")
	}
	return vm.New(ctor, vm.ToValue(buffer))
}

func importWASMModule(vm *goja.Runtime, bytes []byte) (goja.Value, error) {
	wasm := vm.Get("WebAssembly")
	if wasm == nil || goja.IsUndefined(wasm) || goja.IsNull(wasm) {
		return nil, fmt.Errorf("WebAssembly is not available")
	}
	cloneFn := wasm.ToObject(vm).Get("__mycelCloneModule")
	call, ok := goja.AssertFunction(cloneFn)
	if !ok {
		return nil, fmt.Errorf("WebAssembly module clone hook is not available")
	}
	return call(wasm, vm.ToValue(vm.NewArrayBuffer(append([]byte(nil), bytes...))))
}

func detachTransferables(vm *goja.Runtime, transfer goja.Value) error {
	if transfer == nil || goja.IsUndefined(transfer) || goja.IsNull(transfer) {
		return nil
	}
	obj := transfer.ToObject(vm)
	length := int(obj.Get("length").ToInteger())
	for i := 0; i < length; i++ {
		item := obj.Get(fmt.Sprintf("%d", i))
		if item == nil || goja.IsUndefined(item) || goja.IsNull(item) {
			continue
		}
		if ab, ok := item.Export().(goja.ArrayBuffer); ok {
			ab.Detach()
			continue
		}
		buffer := item.ToObject(vm).Get("buffer")
		if buffer != nil && !goja.IsUndefined(buffer) && !goja.IsNull(buffer) {
			if ab, ok := buffer.Export().(goja.ArrayBuffer); ok {
				ab.Detach()
			}
		}
	}
	return nil
}
