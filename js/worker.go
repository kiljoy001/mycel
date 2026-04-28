package js

import (
	"fmt"

	"github.com/dop251/goja"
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
		return goja.Undefined()
	})

	workerProto.Set("terminate", func(call goja.FunctionCall) goja.Value {
		return goja.Undefined()
	})

	workerProto.Set("addEventListener", func(call goja.FunctionCall) goja.Value {
		return goja.Undefined()
	})

	workerProto.Set("removeEventListener", func(call goja.FunctionCall) goja.Value {
		return goja.Undefined()
	})

	workerProto.DefineAccessorProperty("onmessage",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			return goja.Undefined()
		}),
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			return goja.Undefined()
		}),
		goja.FLAG_TRUE, goja.FLAG_TRUE)

	vm.Set("Worker", func(call goja.ConstructorCall) *goja.Object {
		obj := call.This
		obj.SetPrototype(workerProto)
		return obj
	})

	vm.Set("SharedWorker", func(call goja.ConstructorCall) *goja.Object {
		obj := call.This
		obj.SetPrototype(workerProto)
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
