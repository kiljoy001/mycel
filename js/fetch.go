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
	responseProto.Set("json", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		body := this.Get("_body")
		promise, resolve, reject := vm.NewPromise()
		if body == nil || goja.IsUndefined(body) {
			resolve(goja.Null())
		} else {
			jsonObj := vm.Get("JSON").ToObject(vm)
			parse, _ := goja.AssertFunction(jsonObj.Get("parse"))
			res, err := parse(goja.Undefined(), body)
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
		body := this.Get("_body")
		promise, resolve, _ := vm.NewPromise()
		if body == nil || goja.IsUndefined(body) {
			resolve("")
		} else {
			resolve(body.String())
		}
		return vm.ToValue(promise)
	})

	vm.Set("Response", func(call goja.ConstructorCall) *goja.Object {
		obj := call.This
		obj.SetPrototype(responseProto)
		obj.Set("ok", true)
		obj.Set("status", 200)
		obj.Set("statusText", "OK")
		if len(call.Arguments) > 0 {
			obj.Set("_body", call.Arguments[0])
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

		go func() {
			method := req.Get("method").String()
			bodyVal := req.Get("_body")
			var body []byte
			if bodyVal != nil && !goja.IsUndefined(bodyVal) {
				body = []byte(bodyVal.String())
			}

			headersMap := make(map[string]string)
			hObj := req.Get("headers").ToObject(vm)
			hMap := js.getHeadersMap(hObj)
			for k, v := range hMap {
				headersMap[k] = strings.Join(v, ", ")
			}

			buf, _, status, statusText, err := js.Fetcher.Fetch(method, u, body, headersMap)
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

				res, _ := ctor(nil, vm.ToValue(string(buf)), options)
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
