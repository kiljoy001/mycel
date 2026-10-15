package js

import (
	"io"

	"github.com/dop251/goja"
)

type serializedBody struct {
	bytes           []byte
	contentType     string
	formDataEntries []formDataEntry
}

func (js *JS) serializeBody(v goja.Value) (serializedBody, error) {
	if v == nil || goja.IsUndefined(v) || goja.IsNull(v) {
		return serializedBody{}, nil
	}

	vm := js.Runtime
	if s, ok := v.Export().(string); ok {
		return serializedBody{bytes: []byte(s), contentType: "text/plain;charset=UTF-8"}, nil
	}

	if ab, ok := v.Export().(goja.ArrayBuffer); ok {
		return serializedBody{bytes: append([]byte(nil), ab.Bytes()...)}, nil
	}

	obj := v.ToObject(vm)
	if bytes, ok := bytesFromBlobObject(obj); ok {
		return serializedBody{bytes: bytes, contentType: blobType(obj)}, nil
	}

	if entries := getFormDataEntries(obj); entries != nil {
		reader, contentType, err := multipartFormDataToReader(entries)
		if err != nil {
			return serializedBody{}, err
		}
		data, err := io.ReadAll(reader)
		if err != nil {
			return serializedBody{}, err
		}
		return serializedBody{
			bytes:           data,
			contentType:     contentType,
			formDataEntries: append([]formDataEntry(nil), entries...),
		}, nil
	}

	if q := obj.Get("__query"); q != nil && !goja.IsUndefined(q) && !goja.IsNull(q) {
		if fn, ok := goja.AssertFunction(obj.Get("toString")); ok {
			s, err := fn(obj)
			if err != nil {
				return serializedBody{}, err
			}
			return serializedBody{bytes: []byte(s.String()), contentType: "application/x-www-form-urlencoded;charset=UTF-8"}, nil
		}
	}

	if bytes, err := wasmBufferSourceBytes(vm, v); err == nil {
		return serializedBody{bytes: bytes}, nil
	}

	return serializedBody{bytes: []byte(v.String()), contentType: "text/plain;charset=UTF-8"}, nil
}
