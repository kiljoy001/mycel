package js

import (
	"strings"

	"github.com/dop251/goja"
)

func (js *JS) initFetchPrototypes(createProto func(string, *goja.Object) *goja.Object) {
	vm := js.Runtime
	headersProto := createProto("Headers", nil)

	headersProto.Set("append", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		name := strings.ToLower(call.Argument(0).String())
		value := call.Argument(1).String()

		headers := js.getHeadersMap(this)
		headers[name] = append(headers[name], value)
		return goja.Undefined()
	})

	headersProto.Set("delete", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		name := strings.ToLower(call.Argument(0).String())
		headers := js.getHeadersMap(this)
		delete(headers, name)
		return goja.Undefined()
	})

	headersProto.Set("get", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		name := strings.ToLower(call.Argument(0).String())
		headers := js.getHeadersMap(this)
		if values, ok := headers[name]; ok {
			return vm.ToValue(strings.Join(values, ", "))
		}
		return goja.Null()
	})

	headersProto.Set("has", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		name := strings.ToLower(call.Argument(0).String())
		headers := js.getHeadersMap(this)
		_, ok := headers[name]
		return vm.ToValue(ok)
	})

	headersProto.Set("set", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		name := strings.ToLower(call.Argument(0).String())
		value := call.Argument(1).String()
		headers := js.getHeadersMap(this)
		headers[name] = []string{value}
		return goja.Undefined()
	})

	headersProto.Set("forEach", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		callback, ok := goja.AssertFunction(call.Argument(0))
		if !ok {
			panic(vm.NewTypeError("forEach: callback is not a function"))
		}
		thisArg := call.Argument(1)
		headers := js.getHeadersMap(this)
		for name, values := range headers {
			callback(thisArg, vm.ToValue(strings.Join(values, ", ")), vm.ToValue(name), vm.ToValue(this))
		}
		return goja.Undefined()
	})

	vm.Set("Headers", func(call goja.ConstructorCall) *goja.Object {
		obj := call.This
		obj.SetPrototype(headersProto)
		headers := make(map[string][]string)
		obj.Set("__headers", headers)

		if len(call.Arguments) > 0 {
			arg := call.Arguments[0]
			if !goja.IsUndefined(arg) && !goja.IsNull(arg) {
				argObj := arg.ToObject(vm)
				if h := argObj.Get("__headers"); h != nil && !goja.IsUndefined(h) {
					// Initialize from another Headers
					otherHeaders := js.getHeadersMap(argObj)
					for k, v := range otherHeaders {
						headers[k] = append([]string{}, v...)
					}
				} else {
					// Initialize from object
					for _, k := range argObj.Keys() {
						v := argObj.Get(k).String()
						headers[strings.ToLower(k)] = []string{v}
					}
				}
			}
		}
		return obj
	})

	requestProto := createProto("Request", nil)
	vm.Set("Request", func(call goja.ConstructorCall) *goja.Object {
		obj := call.This
		obj.SetPrototype(requestProto)
		u := ""
		if len(call.Arguments) > 0 {
			u = call.Arguments[0].String()
		}
		obj.Set("url", u)
		obj.Set("method", "GET")

		headersObj := vm.Get("Headers").ToObject(vm)
		headersCtor, _ := goja.AssertConstructor(headersObj)
		h, _ := headersCtor(nil)
		obj.Set("headers", h)

		if len(call.Arguments) > 1 {
			options := call.Arguments[1].ToObject(vm)
			if m := options.Get("method"); m != nil && !goja.IsUndefined(m) {
				obj.Set("method", m.String())
			}
			if h := options.Get("headers"); h != nil && !goja.IsUndefined(h) {
				// Initialize headers from options
				nh, _ := headersCtor(nil, h)
				obj.Set("headers", nh)
			}
			if b := options.Get("body"); b != nil && !goja.IsUndefined(b) {
				obj.Set("_body", b)
			}
		}
		return obj
	})

	responseProto := createProto("Response", nil)
	responseBodyBytes := func(obj *goja.Object) []byte {
		if v := obj.Get("__bodyBytes"); v != nil && !goja.IsUndefined(v) && !goja.IsNull(v) {
			if b, ok := v.Export().([]byte); ok {
				return b
			}
		}
		if body := obj.Get("_body"); body != nil && !goja.IsUndefined(body) && !goja.IsNull(body) {
			return []byte(body.String())
		}
		return nil
	}
	responseProto.Set("json", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		body := string(responseBodyBytes(this))
		promise, resolve, reject := vm.NewPromise()
		if body == "" {
			resolve(goja.Null())
		} else {
			jsonObj := vm.Get("JSON").ToObject(vm)
			parse, _ := goja.AssertFunction(jsonObj.Get("parse"))
			res, err := parse(goja.Undefined(), vm.ToValue(body))
			if err != nil {
				reject(err.Error())
			} else {
				resolve(res)
			}
		}
		return vm.ToValue(promise)
	})
	responseProto.Set("text", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		promise, resolve, _ := vm.NewPromise()
		resolve(vm.ToValue(string(responseBodyBytes(this))))
		return vm.ToValue(promise)
	})
	responseProto.Set("arrayBuffer", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		promise, resolve, _ := vm.NewPromise()
		resolve(vm.ToValue(vm.NewArrayBuffer(append([]byte(nil), responseBodyBytes(this)...))))
		return vm.ToValue(promise)
	})
	responseProto.Set("blob", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		promise, resolve, _ := vm.NewPromise()
		typ := ""
		if headers := this.Get("headers"); headers != nil && !goja.IsUndefined(headers) && !goja.IsNull(headers) {
			if hObj := headers.ToObject(vm); hObj != nil {
				if get, ok := goja.AssertFunction(hObj.Get("get")); ok {
					if ct, err := get(hObj, vm.ToValue("content-type")); err == nil && !goja.IsNull(ct) && !goja.IsUndefined(ct) {
						typ = ct.String()
					}
				}
			}
		}
		resolve(js.newBlobObject(responseBodyBytes(this), typ))
		return vm.ToValue(promise)
	})

	vm.Set("Response", func(call goja.ConstructorCall) *goja.Object {
		obj := call.This
		obj.SetPrototype(responseProto)
		obj.Set("ok", true)
		obj.Set("status", 200)
		obj.Set("statusText", "OK")
		obj.Set("bodyUsed", false)
		headersObj := vm.Get("Headers").ToObject(vm)
		headersCtor, _ := goja.AssertConstructor(headersObj)
		h, _ := headersCtor(nil)
		obj.Set("headers", h)
		if len(call.Arguments) > 0 {
			obj.Set("_body", call.Arguments[0])
			body, err := js.serializeBody(call.Arguments[0])
			if err != nil {
				panic(err)
			}
			obj.Set("__bodyBytes", body.bytes)
			if body.contentType != "" {
				hMap := js.getHeadersMap(h)
				hMap["content-type"] = []string{body.contentType}
				h.Set("__headers", hMap)
			}
		}
		if len(call.Arguments) > 1 {
			options := call.Arguments[1].ToObject(vm)
			if s := options.Get("status"); s != nil && !goja.IsUndefined(s) {
				obj.Set("status", s)
				st := s.ToInteger()
				obj.Set("ok", st >= 200 && st < 300)
			}
			if st := options.Get("statusText"); st != nil && !goja.IsUndefined(st) {
				obj.Set("statusText", st)
			}
			if headers := options.Get("headers"); headers != nil && !goja.IsUndefined(headers) && !goja.IsNull(headers) {
				nh, _ := headersCtor(nil, headers)
				obj.Set("headers", nh)
			}
		}
		return obj
	})

	vm.Set("fetch", func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) == 0 {
			promise, _, reject := vm.NewPromise()
			reject("fetch: at least 1 argument required")
			return vm.ToValue(promise)
		}

		input := call.Arguments[0]
		var req *goja.Object

		requestCtorObj := vm.Get("Request").ToObject(vm)
		if input.ToObject(vm).Prototype() != nil && input.ToObject(vm).Prototype().SameAs(requestProto) {
			req = input.ToObject(vm)
		} else {
			ctor, _ := goja.AssertConstructor(requestCtorObj)
			req, _ = ctor(nil, call.Arguments...)
		}

		promise, resolve, reject := vm.NewPromise()

		if js.Fetcher == nil {
			reject("no fetcher")
			return vm.ToValue(promise)
		}

		rawUrl := req.Get("url").String()
		u, err := js.resolveURLForNode(js.Root, rawUrl)
		if err != nil {
			reject(err.Error())
			return vm.ToValue(promise)
		}

		method := req.Get("method").String()
		body, err := js.serializeBody(req.Get("_body"))
		if err != nil {
			reject(err.Error())
			return vm.ToValue(promise)
		}

		headersMap := make(map[string]string)
		hObj := req.Get("headers").ToObject(vm)
		hMap := js.getHeadersMap(hObj)
		for k, v := range hMap {
			headersMap[k] = strings.Join(v, ", ")
		}
		if body.contentType != "" {
			if _, ok := headersMap["content-type"]; !ok {
				headersMap["content-type"] = body.contentType
			}
		}
		if _, ok := headersMap["referer"]; !ok {
			js.mu.Lock()
			policy := js.referrerPolicy
			js.mu.Unlock()
			if policy != "no-referrer" {
				if ref := js.documentURLString(js.Root); ref != "" && ref != "about:blank" {
					headersMap["referer"] = ref
				}
			}
		}

		go func() {
			buf, contentType, status, statusText, err := js.Fetcher.Fetch(method, u, body.bytes, headersMap)
			js.QueueJob(func() {
				if err != nil {
					reject(err.Error())
					return
				}

				responseCtorObj := vm.Get("Response").ToObject(vm)
				ctor, _ := goja.AssertConstructor(responseCtorObj)

				options := vm.NewObject()
				options.Set("status", status)
				options.Set("statusText", statusText)
				if contentType.MediaType != "" {
					h := vm.NewObject()
					h.Set("content-type", contentType.MediaType)
					options.Set("headers", h)
				}

				res, _ := ctor(nil, vm.ToValue(vm.NewArrayBuffer(append([]byte(nil), buf...))), options)
				resolve(res)
			})
		}()
		return vm.ToValue(promise)
	})
}

func (js *JS) newPromise(executor func(resolve, reject func(interface{}))) goja.Value {
	vm := js.Runtime
	promise, resolve, reject := vm.NewPromise()
	executor(func(v interface{}) { resolve(v) }, func(v interface{}) { reject(v) })
	return vm.ToValue(promise)
}

func (js *JS) getHeadersMap(obj *goja.Object) map[string][]string {
	h := obj.Get("__headers")
	if h == nil || goja.IsUndefined(h) {
		return make(map[string][]string)
	}
	exported := h.Export()
	if m, ok := exported.(map[string][]string); ok {
		return m
	}
	return make(map[string][]string)
}
