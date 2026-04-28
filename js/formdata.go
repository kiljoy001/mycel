package js

import (
	"io"
	"mime/multipart"
	"strings"

	"github.com/dop251/goja"
)

type formDataEntry struct {
	name     string
	value    interface{}
	filename string
}

func (js *JS) initFormData(createProto func(string, *goja.Object) *goja.Object) {
	vm := js.Runtime
	fdProto := createProto("FormData", nil)

	fdProto.Set("append", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		name := call.Argument(0).String()
		value := call.Argument(1)
		filename := ""
		if len(call.Arguments) > 2 {
			if !goja.IsUndefined(call.Argument(2)) && !goja.IsNull(call.Argument(2)) {
				filename = call.Argument(2).String()
			}
		}
		entries := getFormDataEntries(this)
		if fd, ok := value.(*goja.Object); ok {
			if isBlob(fd) || isFile(fd) {
				entries = append(entries, formDataEntry{
					name:     name,
					value:    fd,
					filename: filename,
				})
			} else {
				entries = append(entries, formDataEntry{
					name:     name,
					value:    value.String(),
					filename: filename,
				})
			}
		} else {
			entries = append(entries, formDataEntry{
				name:     name,
				value:    value.String(),
				filename: filename,
			})
		}
		setFormDataEntries(this, entries)
		return goja.Undefined()
	})

	fdProto.Set("delete", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		name := call.Argument(0).String()
		entries := getFormDataEntries(this)
		newEntries := make([]formDataEntry, 0)
		for _, e := range entries {
			if e.name != name {
				newEntries = append(newEntries, e)
			}
		}
		setFormDataEntries(this, newEntries)
		return goja.Undefined()
	})

	fdProto.Set("get", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		name := call.Argument(0).String()
		entries := getFormDataEntries(this)
		for _, e := range entries {
			if e.name == name {
				return vm.ToValue(e.value)
			}
		}
		return goja.Null()
	})

	fdProto.Set("getAll", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		name := call.Argument(0).String()
		entries := getFormDataEntries(this)
		result := make([]interface{}, 0)
		for _, e := range entries {
			if e.name == name {
				result = append(result, e.value)
			}
		}
		return vm.ToValue(result)
	})

	fdProto.Set("has", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		name := call.Argument(0).String()
		entries := getFormDataEntries(this)
		for _, e := range entries {
			if e.name == name {
				return vm.ToValue(true)
			}
		}
		return vm.ToValue(false)
	})

	fdProto.Set("set", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		name := call.Argument(0).String()
		value := call.Argument(1)
		filename := ""
		if len(call.Arguments) > 2 {
			if !goja.IsUndefined(call.Argument(2)) && !goja.IsNull(call.Argument(2)) {
				filename = call.Argument(2).String()
			}
		}
		entries := getFormDataEntries(this)
		newEntries := make([]formDataEntry, 0)
		added := false
		for _, e := range entries {
			if e.name == name && !added {
				if fd, ok := value.(*goja.Object); ok && (isBlob(fd) || isFile(fd)) {
					newEntries = append(newEntries, formDataEntry{
						name:     name,
						value:    fd,
						filename: filename,
					})
				} else {
					newEntries = append(newEntries, formDataEntry{
						name:     name,
						value:    value.String(),
						filename: filename,
					})
				}
				added = true
			}
		}
		if !added {
			if fd, ok := value.(*goja.Object); ok && (isBlob(fd) || isFile(fd)) {
				newEntries = append(newEntries, formDataEntry{
					name:     name,
					value:    fd,
					filename: filename,
				})
			} else {
				newEntries = append(newEntries, formDataEntry{
					name:     name,
					value:    value.String(),
					filename: filename,
				})
			}
		}
		setFormDataEntries(this, newEntries)
		return goja.Undefined()
	})

	fdProto.Set("forEach", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		callback, ok := goja.AssertFunction(call.Argument(0))
		if !ok {
			panic(vm.NewTypeError("forEach callback is not a function"))
		}
		thisArg := call.Argument(1)
		entries := getFormDataEntries(this)
		for _, e := range entries {
			callback(thisArg, vm.ToValue(e.value), vm.ToValue(e.name), this)
		}
		return goja.Undefined()
	})

	symIterator := vm.Get("Symbol").ToObject(vm).Get("iterator")

	fdProto.Set("entries", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		entries := getFormDataEntries(this)
		idx := 0
		iter := vm.NewObject()
		iter.Set("next", func(call goja.FunctionCall) goja.Value {
			res := vm.NewObject()
			if idx < len(entries) {
				e := entries[idx]
				pair := vm.NewObject()
				pair.Set("0", vm.ToValue(e.name))
				pair.Set("1", vm.ToValue(e.value))
				res.Set("value", pair)
				res.Set("done", false)
				idx++
			} else {
				res.Set("value", goja.Undefined())
				res.Set("done", true)
			}
			return res
		})
		iter.Set(symIterator.String(), iter)
		return iter
	})

	fdProto.Set("keys", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		entries := getFormDataEntries(this)
		idx := 0
		iter := vm.NewObject()
		iter.Set("next", func(call goja.FunctionCall) goja.Value {
			res := vm.NewObject()
			if idx < len(entries) {
				res.Set("value", vm.ToValue(entries[idx].name))
				res.Set("done", false)
				idx++
			} else {
				res.Set("value", goja.Undefined())
				res.Set("done", true)
			}
			return res
		})
		iter.Set(symIterator.String(), iter)
		return iter
	})

	fdProto.Set("values", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		entries := getFormDataEntries(this)
		idx := 0
		iter := vm.NewObject()
		iter.Set("next", func(call goja.FunctionCall) goja.Value {
			res := vm.NewObject()
			if idx < len(entries) {
				res.Set("value", vm.ToValue(entries[idx].value))
				res.Set("done", false)
				idx++
			} else {
				res.Set("value", goja.Undefined())
				res.Set("done", true)
			}
			return res
		})
		iter.Set(symIterator.String(), iter)
		return iter
	})

	vm.Set("FormData", func(call goja.ConstructorCall) *goja.Object {
		obj := call.This
		obj.SetPrototype(fdProto)
		setFormDataEntries(obj, []formDataEntry{})
		return nil
	})
}

func getFormDataEntries(obj *goja.Object) []formDataEntry {
	val := obj.Get("__formDataEntries")
	if val == nil || goja.IsUndefined(val) || goja.IsNull(val) {
		return nil
	}
	entries, ok := val.Export().([]formDataEntry)
	if !ok {
		return nil
	}
	return entries
}

func setFormDataEntries(obj *goja.Object, entries []formDataEntry) {
	obj.Set("__formDataEntries", entries)
}

func isBlob(obj *goja.Object) bool {
	if obj == nil {
		return false
	}
	className := obj.Get("constructor")
	if className == nil {
		return false
	}
	return strings.Contains(className.String(), "Blob")
}

func isFile(obj *goja.Object) bool {
	if obj == nil {
		return false
	}
	className := obj.Get("constructor")
	if className == nil {
		return false
	}
	return strings.Contains(className.String(), "File")
}

func multipartFormDataToReader(entries []formDataEntry) (io.Reader, string, error) {
	body := &strings.Builder{}
	writer := multipart.NewWriter(body)

	for _, entry := range entries {
		if entry.filename == "" {
			val, ok := entry.value.(string)
			if ok {
				writer.WriteField(entry.name, val)
			}
		} else {
			obj, ok := entry.value.(*goja.Object)
			if ok {
				blob := obj.Get("__blob")
				if blob != nil && !goja.IsUndefined(blob) {
					data := blob.Export()
					if data != nil {
						part, err := writer.CreateFormFile(entry.name, entry.filename)
						if err == nil {
							switch d := data.(type) {
							case []byte:
								part.Write(d)
							case string:
								part.Write([]byte(d))
							}
						}
					}
				}
			}
		}
	}

	writer.Close()
	return strings.NewReader(body.String()), writer.FormDataContentType(), nil
}
