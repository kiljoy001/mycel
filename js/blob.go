package js

import (
	"strconv"
	"strings"
	"time"

	"github.com/dop251/goja"
)

func (js *JS) initBlobPrototypes(createProto func(string, *goja.Object) *goja.Object) {
	vm := js.Runtime
	blobProto := createProto("Blob", nil)
	fileProto := createProto("File", blobProto)

	blobProto.DefineAccessorProperty("size",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			return vm.ToValue(len(blobBytes(call.This.ToObject(vm))))
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)
	blobProto.DefineAccessorProperty("type",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			return vm.ToValue(blobType(call.This.ToObject(vm)))
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)
	blobProto.Set("text", func(call goja.FunctionCall) goja.Value {
		promise, resolve, _ := vm.NewPromise()
		resolve(vm.ToValue(string(blobBytes(call.This.ToObject(vm)))))
		return vm.ToValue(promise)
	})
	blobProto.Set("arrayBuffer", func(call goja.FunctionCall) goja.Value {
		promise, resolve, _ := vm.NewPromise()
		resolve(vm.ToValue(vm.NewArrayBuffer(append([]byte(nil), blobBytes(call.This.ToObject(vm))...))))
		return vm.ToValue(promise)
	})
	blobProto.Set("slice", func(call goja.FunctionCall) goja.Value {
		data := blobBytes(call.This.ToObject(vm))
		size := int64(len(data))
		start := normalizeSliceIndex(call.Argument(0), size, 0)
		end := normalizeSliceIndex(call.Argument(1), size, size)
		if end < start {
			end = start
		}
		typ := ""
		if len(call.Arguments) > 2 && !goja.IsUndefined(call.Argument(2)) {
			typ = normalizeBlobType(call.Argument(2).String())
		}
		return js.newBlobObject(append([]byte(nil), data[start:end]...), typ)
	})

	fileProto.DefineAccessorProperty("name",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			this := call.This.ToObject(vm)
			if v := this.Get("__fileName"); v != nil && !goja.IsUndefined(v) {
				return v
			}
			return vm.ToValue("")
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)
	fileProto.DefineAccessorProperty("lastModified",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			this := call.This.ToObject(vm)
			if v := this.Get("__fileLastModified"); v != nil && !goja.IsUndefined(v) {
				return v
			}
			return vm.ToValue(0)
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	blobCtor := vm.ToValue(func(call goja.ConstructorCall) *goja.Object {
		obj := call.This
		obj.SetPrototype(blobProto)
		data := js.blobPartsBytes(call.Argument(0))
		typ := ""
		if len(call.Arguments) > 1 && !goja.IsUndefined(call.Argument(1)) && !goja.IsNull(call.Argument(1)) {
			options := call.Argument(1).ToObject(vm)
			if t := options.Get("type"); t != nil && !goja.IsUndefined(t) && !goja.IsNull(t) {
				typ = normalizeBlobType(t.String())
			}
		}
		setBlobData(obj, data, typ)
		return obj
	}).ToObject(vm)
	blobCtor.Set("prototype", blobProto)
	blobProto.Set("constructor", blobCtor)
	vm.Set("Blob", blobCtor)

	fileCtor := vm.ToValue(func(call goja.ConstructorCall) *goja.Object {
		obj := call.This
		obj.SetPrototype(fileProto)
		data := js.blobPartsBytes(call.Argument(0))
		name := ""
		if len(call.Arguments) > 1 && !goja.IsUndefined(call.Argument(1)) && !goja.IsNull(call.Argument(1)) {
			name = strings.ReplaceAll(call.Argument(1).String(), "/", ":")
		}
		typ := ""
		lastModified := time.Now().UnixMilli()
		if len(call.Arguments) > 2 && !goja.IsUndefined(call.Argument(2)) && !goja.IsNull(call.Argument(2)) {
			options := call.Argument(2).ToObject(vm)
			if t := options.Get("type"); t != nil && !goja.IsUndefined(t) && !goja.IsNull(t) {
				typ = normalizeBlobType(t.String())
			}
			if lm := options.Get("lastModified"); lm != nil && !goja.IsUndefined(lm) && !goja.IsNull(lm) {
				lastModified = lm.ToInteger()
			}
		}
		setBlobData(obj, data, typ)
		obj.Set("__isFile", true)
		obj.Set("__fileName", name)
		obj.Set("__fileLastModified", lastModified)
		return obj
	}).ToObject(vm)
	fileCtor.Set("prototype", fileProto)
	fileProto.Set("constructor", fileCtor)
	vm.Set("File", fileCtor)

	fileListProto := createProto("FileList", nil)
	fileListProto.DefineAccessorProperty("length",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			return vm.ToValue(fileListLength(vm, call.This.ToObject(vm)))
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)
	fileListProto.Set("item", func(call goja.FunctionCall) goja.Value {
		files := fileListValues(vm, call.This.ToObject(vm))
		i := int(call.Argument(0).ToInteger())
		if i < 0 || i >= len(files) {
			return goja.Null()
		}
		return files[i]
	})
	fileListCtor := vm.ToValue(func(call goja.ConstructorCall) *goja.Object {
		panic(vm.NewTypeError("Illegal constructor"))
	}).ToObject(vm)
	fileListCtor.Set("prototype", fileListProto)
	fileListProto.Set("constructor", fileListCtor)
	vm.Set("FileList", fileListCtor)

	dtProto := createProto("DataTransfer", nil)
	dtProto.DefineAccessorProperty("files",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			return js.dataTransferFiles(call.This.ToObject(vm))
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)
	dtProto.DefineAccessorProperty("items",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			return vm.NewArray()
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)
	dtProto.Set("setData", func(call goja.FunctionCall) goja.Value { return goja.Undefined() })
	dtProto.Set("getData", func(call goja.FunctionCall) goja.Value { return vm.ToValue("") })
	dtProto.Set("clearData", func(call goja.FunctionCall) goja.Value { return goja.Undefined() })
	dtCtor := vm.ToValue(func(call goja.ConstructorCall) *goja.Object {
		obj := call.This
		obj.SetPrototype(dtProto)
		if obj.Get("__files") == nil || goja.IsUndefined(obj.Get("__files")) {
			obj.Set("__files", js.newFileListObject(nil))
		}
		return obj
	}).ToObject(vm)
	dtCtor.Set("prototype", dtProto)
	dtProto.Set("constructor", dtCtor)
	vm.Set("DataTransfer", dtCtor)
}

func (js *JS) newFileListObject(files []goja.Value) *goja.Object {
	vm := js.Runtime
	obj := vm.NewObject()
	if p := js.protos["FileList"]; p != nil {
		obj.SetPrototype(p)
	}
	arr := vm.NewArray(valuesToInterfaces(files)...)
	obj.Set("__files", arr)
	for i, f := range files {
		obj.Set(strconv.Itoa(i), f)
	}
	return obj
}

func fileListValues(vm *goja.Runtime, obj *goja.Object) []goja.Value {
	arr := obj.Get("__files")
	if arr == nil || goja.IsUndefined(arr) || goja.IsNull(arr) {
		return nil
	}
	ao := arr.ToObject(vm)
	lv := ao.Get("length")
	if lv == nil || goja.IsUndefined(lv) {
		return nil
	}
	n := int(lv.ToInteger())
	out := make([]goja.Value, 0, n)
	for i := 0; i < n; i++ {
		v := ao.Get(strconv.Itoa(i))
		if v == nil {
			v = goja.Undefined()
		}
		out = append(out, v)
	}
	return out
}

func valuesToInterfaces(vals []goja.Value) []interface{} {
	out := make([]interface{}, len(vals))
	for i, v := range vals {
		out[i] = v
	}
	return out
}

func fileListLength(vm *goja.Runtime, obj *goja.Object) int {
	arr := obj.Get("__files")
	if arr == nil || goja.IsUndefined(arr) || goja.IsNull(arr) {
		return 0
	}
	lv := arr.ToObject(vm).Get("length")
	if lv == nil || goja.IsUndefined(lv) {
		return 0
	}
	return int(lv.ToInteger())
}

func (js *JS) dataTransferFiles(obj *goja.Object) goja.Value {
	if v := obj.Get("__files"); v != nil && !goja.IsUndefined(v) && !goja.IsNull(v) {
		return v
	}
	v := js.newFileListObject(nil)
	obj.Set("__files", v)
	return v
}

func (js *JS) newBlobObject(data []byte, typ string) goja.Value {
	obj := js.Runtime.NewObject()
	obj.SetPrototype(js.protos["Blob"])
	setBlobData(obj, append([]byte(nil), data...), normalizeBlobType(typ))
	return obj
}

func (js *JS) newFileObject(data []byte, name, typ string) goja.Value {
	obj := js.Runtime.NewObject()
	obj.SetPrototype(js.protos["File"])
	setBlobData(obj, append([]byte(nil), data...), normalizeBlobType(typ))
	obj.Set("__isFile", true)
	obj.Set("__fileName", name)
	obj.Set("__fileLastModified", time.Now().UnixMilli())
	return obj
}

func (js *JS) blobPartsBytes(parts goja.Value) []byte {
	vm := js.Runtime
	if parts == nil || goja.IsUndefined(parts) || goja.IsNull(parts) {
		return nil
	}
	obj := parts.ToObject(vm)
	length := int(obj.Get("length").ToInteger())
	var out []byte
	for i := 0; i < length; i++ {
		item := obj.Get(stringIndex(i))
		if item == nil || goja.IsUndefined(item) || goja.IsNull(item) {
			continue
		}
		if bytes, ok := bytesFromBlobObject(item.ToObject(vm)); ok {
			out = append(out, bytes...)
			continue
		}
		if bytes, err := wasmBufferSourceBytes(vm, item); err == nil {
			out = append(out, bytes...)
			continue
		}
		out = append(out, []byte(item.String())...)
	}
	return out
}

func setBlobData(obj *goja.Object, data []byte, typ string) {
	obj.Set("__isBlob", true)
	obj.Set("__blobBytes", data)
	obj.Set("__blobType", normalizeBlobType(typ))
}

func bytesFromBlobObject(obj *goja.Object) ([]byte, bool) {
	if obj == nil {
		return nil, false
	}
	if v := obj.Get("__isBlob"); v == nil || !v.ToBoolean() {
		return nil, false
	}
	return append([]byte(nil), blobBytes(obj)...), true
}

func blobBytes(obj *goja.Object) []byte {
	if obj == nil {
		return nil
	}
	if v := obj.Get("__blobBytes"); v != nil && !goja.IsUndefined(v) && !goja.IsNull(v) {
		if b, ok := v.Export().([]byte); ok {
			return b
		}
	}
	return nil
}

func blobType(obj *goja.Object) string {
	if obj == nil {
		return ""
	}
	if v := obj.Get("__blobType"); v != nil && !goja.IsUndefined(v) && !goja.IsNull(v) {
		return v.String()
	}
	return ""
}

func normalizeBlobType(s string) string {
	for _, r := range s {
		if r < 0x20 || r > 0x7e {
			return ""
		}
	}
	return strings.ToLower(s)
}

func normalizeSliceIndex(v goja.Value, size, fallback int64) int64 {
	if v == nil || goja.IsUndefined(v) {
		return fallback
	}
	n := v.ToInteger()
	if n < 0 {
		n = size + n
		if n < 0 {
			return 0
		}
		return n
	}
	if n > size {
		return size
	}
	return n
}

func stringIndex(i int) string {
	return strconv.Itoa(i)
}
