package js

import (
	"fmt"

	"github.com/dop251/goja"
	log "github.com/psilva261/mycel/logger"
)

// Worker represents a Web Worker with its own JS VM instance and message channel
type Worker struct {
	runtime  *goja.Runtime
	msgCh   chan interface{}
	eventCh chan interface{}
	closed  bool
}

func NewWorker(vm *goja.Runtime) *Worker {
	return &Worker{
		runtime: vm,
		msgCh:   make(chan interface{}, 100),
		eventCh: make(chan interface{}, 100),
	}
}

func (w *Worker) PostMessage(msg interface{}) {
	select {
	case w.msgCh <- msg:
	default:
	}
}

func (w *Worker) Close() {
	w.closed = true
	close(w.msgCh)
}

// initWorker sets up the Worker constructor and prototypes
func (js *JS) initWorker(createProto func(string, *goja.Object) *goja.Object) *goja.Object {
	vm := js.Runtime
	workerProto := createProto("Worker", js.protos["EventTarget"])

	workerProto.Set("postMessage", func(call goja.FunctionCall) goja.Value {
		thisObj := call.This.ToObject(vm)
		idVal := thisObj.Get("_id")
		if idVal == nil || goja.IsUndefined(idVal) || goja.IsNull(idVal) {
			return goja.Undefined()
		}
		id := int(idVal.ToInteger())

		var msg string
		if len(call.Arguments) > 0 {
			msg = call.Arguments[0].String()
		}

		if js.WorkerFactory != nil {
			js.WorkerFactory.PostMessageToWorker(id, msg)
		}
		return goja.Undefined()
	})

	workerProto.Set("terminate", func(call goja.FunctionCall) goja.Value {
		thisObj := call.This.ToObject(vm)
		idVal := thisObj.Get("_id")
		if idVal == nil || goja.IsUndefined(idVal) || goja.IsNull(idVal) {
			return goja.Undefined()
		}
		id := int(idVal.ToInteger())

		if js.WorkerFactory != nil {
			js.WorkerFactory.Destroy(id)
		}
		return goja.Undefined()
	})

	workerProto.Set("onmessage", goja.Null())

	vm.Set("Worker", func(call goja.ConstructorCall) *goja.Object {
		obj := call.This
		obj.SetPrototype(workerProto)

		var scriptPath string
		if len(call.Arguments) > 0 {
			scriptPath = call.Arguments[0].String()
		}

		if js.WorkerFactory != nil {
			id := js.WorkerFactory.Create(scriptPath)
			obj.Set("_id", id)

			js.WorkerFactory.SetMessageCallback(id, func(data string) {
				js.QueueJob(func() {
					// 1. Trigger the onmessage function property if defined
					onmessage := obj.Get("onmessage")
					if onmessage != nil && !goja.IsNull(onmessage) && !goja.IsUndefined(onmessage) {
						if fn, ok := goja.AssertFunction(onmessage); ok {
							eventObj := js.Runtime.NewObject()
							eventObj.Set("data", data)
							_, err := fn(obj, eventObj)
							if err != nil {
								log.Errorf("Worker onmessage callback error: %v", err)
							}
						}
					}

					// 2. Dispatch a MessageEvent using standard EventTarget mechanism
					eventObj := js.Runtime.NewObject()
					eventObj.Set("type", "message")
					eventObj.Set("data", data)
					js.dispatchEventJS(goja.FunctionCall{
						This:      obj,
						Arguments: []goja.Value{eventObj},
					})
				})
			})
		}
		return obj
	})

	vm.Set("SharedWorker", func(call goja.ConstructorCall) *goja.Object {
		obj := call.This
		obj.SetPrototype(workerProto)

		var scriptPath string
		if len(call.Arguments) > 0 {
			scriptPath = call.Arguments[0].String()
		}

		if js.WorkerFactory != nil {
			id := js.WorkerFactory.Create(scriptPath)
			obj.Set("_id", id)

			// SharedWorker has a 'port' property that communicates
			port := vm.NewObject()
			if js.protos["EventTarget"] != nil {
				port.SetPrototype(js.protos["EventTarget"])
			}
			port.Set("postMessage", func(call goja.FunctionCall) goja.Value {
				var msg string
				if len(call.Arguments) > 0 {
					msg = call.Arguments[0].String()
				}
				js.WorkerFactory.PostMessageToWorker(id, msg)
				return goja.Undefined()
			})
			port.Set("start", func(call goja.FunctionCall) goja.Value {
				return goja.Undefined()
			})
			port.Set("close", func(call goja.FunctionCall) goja.Value {
				js.WorkerFactory.Destroy(id)
				return goja.Undefined()
			})
			port.Set("onmessage", goja.Null())
			obj.Set("port", port)

			js.WorkerFactory.SetMessageCallback(id, func(data string) {
				js.QueueJob(func() {
					onmessage := port.Get("onmessage")
					if onmessage != nil && !goja.IsNull(onmessage) && !goja.IsUndefined(onmessage) {
						if fn, ok := goja.AssertFunction(onmessage); ok {
							eventObj := js.Runtime.NewObject()
							eventObj.Set("data", data)
							_, err := fn(port, eventObj)
							if err != nil {
								log.Errorf("SharedWorker port onmessage callback error: %v", err)
							}
						}
					}

					eventObj := js.Runtime.NewObject()
					eventObj.Set("type", "message")
					eventObj.Set("data", data)
					js.dispatchEventJS(goja.FunctionCall{
						This:      port,
						Arguments: []goja.Value{eventObj},
					})
				})
			})
		}
		return obj
	})

	vm.Set("ServiceWorker", func(call goja.ConstructorCall) *goja.Object {
		obj := call.This
		obj.SetPrototype(workerProto)
		return obj
	})

	return workerProto
}

// WorkerAPI provides worker functionality through 9p
type WorkerAPI struct {
	js *JS
}

func NewWorkerAPI(js *JS) *WorkerAPI {
	return &WorkerAPI{js: js}
}

func (api *WorkerAPI) CreateWorker(scriptPath string) (int, error) {
	if api.js.WorkerFactory == nil {
		return -1, fmt.Errorf("worker factory not available")
	}
	return api.js.WorkerFactory.Create(scriptPath), nil
}

func (api *WorkerAPI) PostMessage(workerID int, data string) error {
	if api.js.WorkerFactory == nil {
		return fmt.Errorf("worker factory not available")
	}
	return api.js.WorkerFactory.PostMessageToWorker(workerID, data)
}

func (api *WorkerAPI) TerminateWorker(workerID int) {
	if api.js.WorkerFactory == nil {
		return
	}
	api.js.WorkerFactory.Destroy(workerID)
}
