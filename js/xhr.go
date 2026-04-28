package js

import (
	"fmt"
	"strings"

	"github.com/dop251/goja"
	log "github.com/psilva261/mycel/logger"
)

func (js *JS) initXMLHttpRequestPrototype(createProto func(string, *goja.Object) *goja.Object) {
	vm := js.Runtime
	xhrProto := createProto("XMLHttpRequest", js.protos["EventTarget"])

	ctor := vm.ToValue(func(call goja.ConstructorCall) *goja.Object {
		obj := call.This
		obj.SetPrototype(xhrProto)
		obj.Set("__readyState", 0) // UNSENT
		return obj
	}).ToObject(vm)
	ctor.Set("prototype", xhrProto)
	xhrProto.Set("constructor", ctor)
	vm.Set("XMLHttpRequest", ctor)

	// Constants
	js.DefineConstant(xhrProto, "UNSENT", vm.ToValue(0))
	js.DefineConstant(xhrProto, "OPENED", vm.ToValue(1))
	js.DefineConstant(xhrProto, "HEADERS_RECEIVED", vm.ToValue(2))
	js.DefineConstant(xhrProto, "LOADING", vm.ToValue(3))
	js.DefineConstant(xhrProto, "DONE", vm.ToValue(4))

	// Properties
	js.DefineReadOnlyProperty(xhrProto, "readyState", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		return this.Get("__readyState")
	})

	js.DefineReadOnlyProperty(xhrProto, "status", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		return this.Get("__status")
	})

	js.DefineReadOnlyProperty(xhrProto, "statusText", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		return this.Get("__statusText")
	})

	js.DefineReadOnlyProperty(xhrProto, "responseText", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		return this.Get("__responseText")
	})

	// Methods
	xhrProto.Set("open", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		method := call.Argument(0).String()
		url := call.Argument(1).String()
		log.Errorf("XHR.open: %s %s", method, url)

		this.Set("__method", method)
		this.Set("__url", url)
		this.Set("__readyState", 1) // OPENED
		this.Set("__headers", make(map[string]string))

		js.TriggerEvent(this, "readystatechange")
		return goja.Undefined()
	})

	xhrProto.Set("setRequestHeader", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		name := call.Argument(0).String()
		value := call.Argument(1).String()

		headers, _ := this.Get("__headers").Export().(map[string]string)
		if headers == nil {
			headers = make(map[string]string)
		}
		headers[name] = value
		this.Set("__headers", headers)
		return goja.Undefined()
	})

	xhrProto.Set("overrideMimeType", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		mime := call.Argument(0).String()
		this.Set("__overrideMimeType", mime)
		return goja.Undefined()
	})

	xhrProto.Set("getResponseHeader", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		name := call.Argument(0).String()
		headers, _ := this.Get("__headers").Export().(map[string]string)
		if headers == nil {
			return goja.Null()
		}
		for k, v := range headers {
			if strings.EqualFold(k, name) {
				return vm.ToValue(v)
			}
		}
		return goja.Null()
	})

	xhrProto.Set("getAllResponseHeaders", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		headers, _ := this.Get("__headers").Export().(map[string]string)
		if headers == nil {
			return vm.ToValue("")
		}
		var sb strings.Builder
		for k, v := range headers {
			sb.WriteString(k)
			sb.WriteString(": ")
			sb.WriteString(v)
			sb.WriteString("\r\n")
		}
		return vm.ToValue(sb.String())
	})

	xhrProto.Set("send", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		method := this.Get("__method").String()
		urlStr := this.Get("__url").String()
		bodyArg := call.Argument(0)
		var body []byte
		if !goja.IsUndefined(bodyArg) && !goja.IsNull(bodyArg) {
			// Basic support for string/blob body. For now just string.
			body = []byte(bodyArg.String())
		}
		log.Errorf("XHR.send: %s %s", method, urlStr)

		go func() {
			if js.Fetcher == nil {
				log.Errorf("XHR: Fetcher is nil")
				return
			}

			u, err := js.resolveURLForNode(js.Root, urlStr)
			if err != nil {
				log.Errorf("XHR: invalid URL %s: %v", urlStr, err)
				return
			}

			headers, _ := this.Get("__headers").Export().(map[string]string)
			data, _, status, statusText, err := js.Fetcher.Fetch(method, u, body, headers)
			log.Errorf("XHR fetch returned status=%d, len=%d, err=%v", status, len(data), err)
			fmt.Printf("XHR_FETCH: %s %s -> status=%d, len=%d\n", method, urlStr, status, len(data))

			js.QueueJob(func() {
				if err != nil {
					this.Set("__readyState", 4) // DONE
					this.Set("__status", 0)
					this.Set("__statusText", err.Error())
					js.TriggerEvent(this, "error")
					js.TriggerEvent(this, "readystatechange")
					return
				}

				this.Set("__status", status)
				this.Set("__statusText", statusText)
				this.Set("__readyState", 2) // HEADERS_RECEIVED
				js.TriggerEvent(this, "readystatechange")

				this.Set("__readyState", 3) // LOADING
				js.TriggerEvent(this, "readystatechange")

				this.Set("__responseText", string(data))
				this.Set("__readyState", 4) // DONE
				js.TriggerEvent(this, "load")
				js.TriggerEvent(this, "readystatechange")
			})
		}()

		return goja.Undefined()
	})

	// Override the constructor in setupBridge
	vm.Set("__XMLHttpRequestFactory", func(call goja.FunctionCall) goja.Value {
		obj := vm.NewObject()
		obj.SetPrototype(xhrProto)
		obj.Set("__readyState", 0) // UNSENT
		obj.Set("__status", 0)
		obj.Set("__responseText", "")
		return obj
	})
}
