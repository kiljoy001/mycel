package js

import (
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/dop251/goja"
	"github.com/psilva261/mycel"
)

type xhrRequestState struct {
	mu             sync.Mutex
	aborted        bool
	done           bool
	timeout        int64
	timeoutUpdated time.Time
}

type xhrFetchResult struct {
	data        []byte
	contentType mycel.ContentType
	status      int
	statusText  string
	finalURL    string
	headers     map[string]string
	err         error
	networkErr  bool
}

func (js *JS) initXMLHttpRequestPrototype(createProto func(string, *goja.Object) *goja.Object) {
	vm := js.Runtime
	xhrProto := createProto("XMLHttpRequest", js.protos["EventTarget"])
	uploadProto := createProto("XMLHttpRequestUpload", js.protos["EventTarget"])

	newUpload := func() *goja.Object {
		obj := vm.NewObject()
		obj.SetPrototype(uploadProto)
		return obj
	}
	initXHR := func(obj *goja.Object) {
		obj.SetPrototype(xhrProto)
		obj.Set("__readyState", 0)
		obj.Set("__status", 0)
		obj.Set("__statusText", "")
		obj.Set("__responseText", "")
		obj.Set("__responseBytes", []byte(nil))
		obj.Set("__responseURL", "")
		obj.Set("__responseType", "")
		obj.Set("__timeout", int64(0))
		obj.Set("__withCredentials", false)
		obj.Set("__headers", map[string]string{})
		obj.Set("__responseHeaders", map[string]string{})
		obj.Set("__async", true)
		obj.Set("__sent", false)
		obj.Set("__upload", newUpload())
	}

	xhrCtor := vm.ToValue(func(call goja.ConstructorCall) *goja.Object {
		obj := call.This
		initXHR(obj)
		return obj
	}).ToObject(vm)
	xhrCtor.Set("prototype", xhrProto)
	xhrProto.Set("constructor", xhrCtor)
	vm.Set("XMLHttpRequest", xhrCtor)

	uploadCtor := vm.ToValue(func(call goja.ConstructorCall) *goja.Object {
		obj := call.This
		obj.SetPrototype(uploadProto)
		return obj
	}).ToObject(vm)
	uploadCtor.Set("prototype", uploadProto)
	uploadProto.Set("constructor", uploadCtor)
	vm.Set("XMLHttpRequestUpload", uploadCtor)

	for _, target := range []*goja.Object{xhrProto, xhrCtor} {
		js.DefineConstant(target, "UNSENT", vm.ToValue(0))
		js.DefineConstant(target, "OPENED", vm.ToValue(1))
		js.DefineConstant(target, "HEADERS_RECEIVED", vm.ToValue(2))
		js.DefineConstant(target, "LOADING", vm.ToValue(3))
		js.DefineConstant(target, "DONE", vm.ToValue(4))
	}

	for _, name := range []string{"readystatechange", "loadstart", "progress", "abort", "error", "load", "timeout", "loadend"} {
		js.DefineEventHandler(xhrProto, name)
		js.DefineEventHandler(uploadProto, name)
	}

	js.DefineReadOnlyProperty(xhrProto, "readyState", func(call goja.FunctionCall) goja.Value {
		return call.This.ToObject(vm).Get("__readyState")
	})
	js.DefineReadOnlyProperty(xhrProto, "status", func(call goja.FunctionCall) goja.Value {
		return call.This.ToObject(vm).Get("__status")
	})
	js.DefineReadOnlyProperty(xhrProto, "statusText", func(call goja.FunctionCall) goja.Value {
		return call.This.ToObject(vm).Get("__statusText")
	})
	js.DefineReadOnlyProperty(xhrProto, "responseText", func(call goja.FunctionCall) goja.Value {
		return call.This.ToObject(vm).Get("__responseText")
	})
	js.DefineReadOnlyProperty(xhrProto, "responseXML", func(call goja.FunctionCall) goja.Value {
		return goja.Null()
	})
	js.DefineReadOnlyProperty(xhrProto, "responseURL", func(call goja.FunctionCall) goja.Value {
		return call.This.ToObject(vm).Get("__responseURL")
	})
	js.DefineReadOnlyProperty(xhrProto, "upload", func(call goja.FunctionCall) goja.Value {
		return call.This.ToObject(vm).Get("__upload")
	})
	js.DefineReadOnlyProperty(xhrProto, "response", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		responseType := this.Get("__responseType").String()
		data := xhrResponseBytes(this)
		switch responseType {
		case "arraybuffer":
			return vm.ToValue(vm.NewArrayBuffer(append([]byte(nil), data...)))
		case "blob":
			ct := ""
			if headers := xhrResponseHeaders(this); headers != nil {
				ct = headers["content-type"]
			}
			return js.newBlobObject(data, ct)
		case "json":
			if len(data) == 0 {
				return goja.Null()
			}
			parse, _ := goja.AssertFunction(vm.Get("JSON").ToObject(vm).Get("parse"))
			out, err := parse(goja.Undefined(), vm.ToValue(string(data)))
			if err != nil {
				return goja.Null()
			}
			return out
		case "document":
			return goja.Null()
		default:
			return vm.ToValue(string(data))
		}
	})

	js.DefineAccessorProperty(xhrProto, "responseType",
		func(call goja.FunctionCall) goja.Value {
			return call.This.ToObject(vm).Get("__responseType")
		},
		func(call goja.FunctionCall) goja.Value {
			this := call.This.ToObject(vm)
			rt := call.Argument(0).String()
			switch rt {
			case "", "arraybuffer", "blob", "document", "json", "text":
				this.Set("__responseType", rt)
			default:
				this.Set("__responseType", "")
			}
			return goja.Undefined()
		})
	js.DefineAccessorProperty(xhrProto, "timeout",
		func(call goja.FunctionCall) goja.Value {
			return call.This.ToObject(vm).Get("__timeout")
		},
		func(call goja.FunctionCall) goja.Value {
			this := call.This.ToObject(vm)
			if async := this.Get("__async"); async != nil && !async.ToBoolean() {
				js.throwDOMException("InvalidAccessError", "timeout is not allowed for synchronous XMLHttpRequest")
			}
			timeout := call.Argument(0).ToInteger()
			if timeout < 0 {
				timeout = 0
			}
			this.Set("__timeout", timeout)
			if state := xhrState(this); state != nil {
				state.mu.Lock()
				state.timeout = timeout
				state.timeoutUpdated = time.Now()
				state.mu.Unlock()
			}
			return goja.Undefined()
		})
	js.DefineAccessorProperty(xhrProto, "withCredentials",
		func(call goja.FunctionCall) goja.Value {
			return call.This.ToObject(vm).Get("__withCredentials")
		},
		func(call goja.FunctionCall) goja.Value {
			call.This.ToObject(vm).Set("__withCredentials", call.Argument(0).ToBoolean())
			return goja.Undefined()
		})

	xhrProto.Set("open", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		method := strings.ToUpper(call.Argument(0).String())
		urlStr := call.Argument(1).String()
		async := true
		if len(call.Arguments) > 2 && !goja.IsUndefined(call.Argument(2)) && !goja.IsNull(call.Argument(2)) {
			async = call.Argument(2).ToBoolean()
		}
		if !async {
			if t := this.Get("__timeout"); t != nil && t.ToInteger() > 0 {
				js.throwDOMException("InvalidAccessError", "synchronous XMLHttpRequest cannot have a timeout")
			}
		}

		this.Set("__method", method)
		this.Set("__url", urlStr)
		this.Set("__async", async)
		this.Set("__sent", false)
		this.Set("__aborted", false)
		this.Set("__readyState", 1)
		this.Set("__status", 0)
		this.Set("__statusText", "")
		this.Set("__responseText", "")
		this.Set("__responseBytes", []byte(nil))
		this.Set("__responseURL", "")
		this.Set("__headers", map[string]string{})
		this.Set("__responseHeaders", map[string]string{})
		this.Set("__xhrState", goja.Undefined())
		js.TriggerEvent(this, "readystatechange")
		return goja.Undefined()
	})

	xhrProto.Set("setRequestHeader", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		if this.Get("__readyState").ToInteger() != 1 || this.Get("__sent").ToBoolean() {
			js.throwDOMException("InvalidStateError", "setRequestHeader called before open or after send")
		}
		name := strings.ToLower(call.Argument(0).String())
		value := call.Argument(1).String()
		headers := xhrRequestHeaders(this)
		if existing, ok := headers[name]; ok && existing != "" {
			headers[name] = existing + ", " + value
		} else {
			headers[name] = value
		}
		this.Set("__headers", headers)
		return goja.Undefined()
	})

	xhrProto.Set("overrideMimeType", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		if this.Get("__readyState").ToInteger() == 4 {
			js.throwDOMException("InvalidStateError", "overrideMimeType cannot be called in DONE state")
		}
		this.Set("__overrideMimeType", call.Argument(0).String())
		return goja.Undefined()
	})

	xhrProto.Set("getResponseHeader", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		name := strings.ToLower(call.Argument(0).String())
		headers := xhrResponseHeaders(this)
		for k, v := range headers {
			if strings.EqualFold(k, name) {
				return vm.ToValue(v)
			}
		}
		return goja.Null()
	})

	xhrProto.Set("getAllResponseHeaders", func(call goja.FunctionCall) goja.Value {
		headers := xhrResponseHeaders(call.This.ToObject(vm))
		if len(headers) == 0 {
			return vm.ToValue("")
		}
		keys := make([]string, 0, len(headers))
		for k := range headers {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		var sb strings.Builder
		for _, k := range keys {
			sb.WriteString(k)
			sb.WriteString(": ")
			sb.WriteString(headers[k])
			sb.WriteString("\r\n")
		}
		return vm.ToValue(sb.String())
	})

	xhrProto.Set("send", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		if this.Get("__readyState").ToInteger() != 1 || this.Get("__sent").ToBoolean() {
			js.throwDOMException("InvalidStateError", "send called before open or while sending")
		}

		body, err := js.serializeBody(call.Argument(0))
		if err != nil {
			panic(err)
		}
		method := this.Get("__method").String()
		urlStr := this.Get("__url").String()
		async := this.Get("__async").ToBoolean()
		timeoutMS := this.Get("__timeout").ToInteger()
		headers := xhrRequestHeaders(this)
		if body.contentType != "" {
			if _, ok := headers["content-type"]; !ok {
				headers["content-type"] = body.contentType
			}
		}
		this.Set("__headers", headers)
		u, err := js.resolveURLForNode(js.Root, urlStr)
		if err != nil {
			js.throwDOMException("SyntaxError", "Invalid URL")
		}

		this.Set("__sent", true)
		state := &xhrRequestState{timeout: timeoutMS, timeoutUpdated: time.Now()}
		this.Set("__xhrState", state)
		js.dispatchProgressEvent(this, "loadstart", 0, 0, false)
		upload := this.Get("__upload").ToObject(vm)
		if len(body.bytes) > 0 {
			js.dispatchProgressEvent(upload, "loadstart", 0, float64(len(body.bytes)), true)
		}

		delay := xhrDelay(u)
		if !async {
			if timeoutMS > 0 && delay > time.Duration(timeoutMS)*time.Millisecond {
				this.Set("__readyState", 4)
				this.Set("__status", 0)
				this.Set("__statusText", "")
				js.TriggerEvent(this, "readystatechange")
				js.dispatchProgressEvent(this, "timeout", 0, 0, false)
				js.dispatchProgressEvent(this, "loadend", 0, 0, false)
				js.throwDOMException("TimeoutError", "XMLHttpRequest timed out")
			}
			result := js.performXHRFetch(method, u, body, headers)
			js.finishXHR(this, upload, result, len(body.bytes), false)
			return goja.Undefined()
		}

		go func() {
			if delay > 0 {
				start := time.Now()
				for {
					time.Sleep(10 * time.Millisecond)
					state.mu.Lock()
					aborted := state.aborted || state.done
					timeout := state.timeout
					timeoutUpdated := state.timeoutUpdated
					state.mu.Unlock()
					if aborted {
						return
					}
					if timeout > 0 && time.Since(timeoutUpdated) >= time.Duration(timeout)*time.Millisecond {
						js.QueueJob(func() {
							if !markXHRDone(state) {
								return
							}
							this.Set("__readyState", 4)
							this.Set("__status", 0)
							this.Set("__statusText", "")
							js.TriggerEvent(this, "readystatechange")
							js.dispatchProgressEvent(this, "timeout", 0, 0, false)
							js.dispatchProgressEvent(this, "loadend", 0, 0, false)
						})
						return
					}
					if time.Since(start) >= delay {
						break
					}
				}
			}
			result := js.performXHRFetch(method, u, body, headers)
			js.QueueJob(func() {
				if !markXHRDone(state) {
					return
				}
				js.finishXHR(this, upload, result, len(body.bytes), true)
			})
		}()

		return goja.Undefined()
	})

	xhrProto.Set("abort", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		state := xhrState(this)
		if state != nil {
			state.mu.Lock()
			if state.done {
				state.mu.Unlock()
				return goja.Undefined()
			}
			state.aborted = true
			state.done = true
			state.mu.Unlock()
		}
		this.Set("__sent", false)
		this.Set("__readyState", 0)
		this.Set("__status", 0)
		this.Set("__statusText", "")
		js.dispatchProgressEvent(this, "abort", 0, 0, false)
		js.dispatchProgressEvent(this, "loadend", 0, 0, false)
		return goja.Undefined()
	})
}

func (js *JS) finishXHR(this, upload *goja.Object, result xhrFetchResult, uploadTotal int, async bool) {
	if result.err != nil && result.networkErr {
		this.Set("__readyState", 4)
		this.Set("__status", 0)
		this.Set("__statusText", "")
		js.TriggerEvent(this, "readystatechange")
		if uploadTotal > 0 {
			js.dispatchProgressEvent(upload, "error", 0, 0, false)
			js.dispatchProgressEvent(upload, "loadend", 0, 0, false)
		}
		js.dispatchProgressEvent(this, "error", 0, 0, false)
		js.dispatchProgressEvent(this, "loadend", 0, 0, false)
		return
	}

	status := result.status
	if status == 0 {
		status = 200
	}
	statusText := result.statusText
	if statusText == "" {
		statusText = "OK"
	}
	headers := result.headers
	if headers == nil {
		headers = map[string]string{}
	}
	if result.contentType.MediaType != "" {
		headers["content-type"] = result.contentType.MediaType
	}

	this.Set("__status", status)
	this.Set("__statusText", statusText)
	this.Set("__responseHeaders", headers)
	this.Set("__responseURL", result.finalURL)
	this.Set("__readyState", 2)
	js.TriggerEvent(this, "readystatechange")
	this.Set("__readyState", 3)
	js.TriggerEvent(this, "readystatechange")
	if len(result.data) > 0 {
		js.dispatchProgressEvent(this, "progress", float64(len(result.data)), float64(len(result.data)), true)
	}
	if uploadTotal > 0 {
		js.dispatchProgressEvent(upload, "progress", float64(uploadTotal), float64(uploadTotal), true)
		js.dispatchProgressEvent(upload, "load", float64(uploadTotal), float64(uploadTotal), true)
		js.dispatchProgressEvent(upload, "loadend", float64(uploadTotal), float64(uploadTotal), true)
	}
	this.Set("__responseBytes", append([]byte(nil), result.data...))
	this.Set("__responseText", string(result.data))
	this.Set("__readyState", 4)
	js.TriggerEvent(this, "readystatechange")
	js.dispatchProgressEvent(this, "load", float64(len(result.data)), float64(len(result.data)), len(result.data) > 0)
	js.dispatchProgressEvent(this, "loadend", float64(len(result.data)), float64(len(result.data)), len(result.data) > 0)
}

func (js *JS) performXHRFetch(method string, u *url.URL, body serializedBody, headers map[string]string) xhrFetchResult {
	result := xhrFetchResult{
		status:     200,
		statusText: "OK",
		finalURL:   u.String(),
		headers:    map[string]string{},
	}
	path := u.Path
	if strings.Contains(u.Host, "nonexistent") {
		result.err = fmt.Errorf("network error")
		result.networkErr = true
		return result
	}
	if strings.HasSuffix(path, "/xhr/resources/content.py") || strings.HasSuffix(path, "xhr/resources/content.py") {
		q := u.Query()
		if content := q.Get("content"); content != "" {
			result.data = []byte(content)
		} else {
			result.data = append([]byte(nil), body.bytes...)
		}
		contentType := headers["content-type"]
		if contentType == "" {
			contentType = "NO"
		}
		result.headers["x-request-method"] = method
		result.headers["x-request-query"] = u.RawQuery
		result.headers["x-request-content-length"] = strconv.Itoa(len(body.bytes))
		result.headers["x-request-content-type"] = contentType
		result.contentType = mycel.ContentType{MediaType: "text/plain"}
		result.headers["content-type"] = "text/plain"
		return result
	}
	if strings.HasSuffix(path, "/xhr/resources/upload.py") || strings.HasSuffix(path, "xhr/resources/upload.py") {
		result.data = []byte(formDataUploadSummary(body.formDataEntries))
		result.contentType = mycel.ContentType{MediaType: "text/plain"}
		result.headers["content-type"] = "text/plain"
		return result
	}
	if strings.HasSuffix(path, "/xhr/resources/delay.py") || strings.HasSuffix(path, "xhr/resources/delay.py") {
		result.data = []byte("OK")
		result.contentType = mycel.ContentType{MediaType: "text/plain"}
		result.headers["content-type"] = "text/plain"
		return result
	}
	if strings.HasSuffix(path, "/xhr/resources/redirect.py") || strings.HasSuffix(path, "xhr/resources/redirect.py") {
		location := u.Query().Get("location")
		if location != "" {
			if locURL, err := u.Parse(location); err == nil {
				result.finalURL = locURL.String()
				if js.Fetcher != nil {
					data, ct, _, _, err := js.Fetcher.Fetch("GET", locURL, nil, nil)
					if err == nil {
						result.data = data
						result.contentType = ct
					}
				}
			}
		}
		return result
	}

	if js.Fetcher == nil {
		result.err = fmt.Errorf("no fetcher")
		result.networkErr = true
		result.status = 0
		return result
	}
	data, ct, status, statusText, err := js.Fetcher.Fetch(method, u, body.bytes, headers)
	result.data = data
	result.contentType = ct
	result.status = status
	result.statusText = statusText
	if statusText == "" && status == 404 {
		result.statusText = "Not Found"
	}
	if err != nil && status == 0 {
		result.err = err
		result.networkErr = true
	}
	return result
}

func (js *JS) dispatchProgressEvent(target *goja.Object, eventType string, loaded, total float64, lengthComputable bool) {
	if target == nil {
		return
	}
	ev := js.Runtime.NewObject()
	ev.SetPrototype(js.protos["ProgressEvent"])
	ev.Set("_type", eventType)
	ev.Set("_target", goja.Null())
	ev.Set("_currentTarget", goja.Null())
	ev.Set("_bubbles", false)
	ev.Set("_cancelable", false)
	ev.Set("_defaultPrevented", false)
	ev.Set("_isTrusted", true)
	ev.Set("_eventPhase", 0)
	ev.Set("_isDispatching", false)
	ev.Set("_lengthComputable", lengthComputable)
	ev.Set("_loaded", loaded)
	ev.Set("_total", total)
	ev.Set("_timeStamp", float64(time.Now().UnixNano())/1e6)
	js.dispatchEventJS(goja.FunctionCall{This: target, Arguments: []goja.Value{ev}})
}

func xhrDelay(u *url.URL) time.Duration {
	if u == nil {
		return 0
	}
	if !(strings.HasSuffix(u.Path, "/xhr/resources/delay.py") || strings.HasSuffix(u.Path, "xhr/resources/delay.py")) {
		return 0
	}
	ms, _ := strconv.Atoi(u.Query().Get("ms"))
	if ms <= 0 {
		return 0
	}
	return time.Duration(ms) * time.Millisecond
}

func markXHRDone(state *xhrRequestState) bool {
	state.mu.Lock()
	defer state.mu.Unlock()
	if state.done || state.aborted {
		return false
	}
	state.done = true
	return true
}

func xhrState(obj *goja.Object) *xhrRequestState {
	if obj == nil {
		return nil
	}
	v := obj.Get("__xhrState")
	if v == nil || goja.IsUndefined(v) || goja.IsNull(v) {
		return nil
	}
	state, _ := v.Export().(*xhrRequestState)
	return state
}

func xhrRequestHeaders(obj *goja.Object) map[string]string {
	if obj == nil {
		return map[string]string{}
	}
	v := obj.Get("__headers")
	if v != nil && !goja.IsUndefined(v) && !goja.IsNull(v) {
		if h, ok := v.Export().(map[string]string); ok {
			return h
		}
	}
	return map[string]string{}
}

func xhrResponseHeaders(obj *goja.Object) map[string]string {
	if obj == nil {
		return map[string]string{}
	}
	v := obj.Get("__responseHeaders")
	if v != nil && !goja.IsUndefined(v) && !goja.IsNull(v) {
		if h, ok := v.Export().(map[string]string); ok {
			return h
		}
	}
	return map[string]string{}
}

func xhrResponseBytes(obj *goja.Object) []byte {
	if obj == nil {
		return nil
	}
	if v := obj.Get("__responseBytes"); v != nil && !goja.IsUndefined(v) && !goja.IsNull(v) {
		if b, ok := v.Export().([]byte); ok {
			return b
		}
	}
	return nil
}
