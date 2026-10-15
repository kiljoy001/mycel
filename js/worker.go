package js

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"sync"

	"github.com/dop251/goja"
	"github.com/psilva261/mycel"
	log "github.com/psilva261/mycel/logger"
)

// Worker represents a Web Worker with its own JS VM instance and message channel
type Worker struct {
	runtime *goja.Runtime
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

type inProcessWorkerFactory struct {
	parent  *JS
	mu      sync.Mutex
	nextID  int
	workers map[int]*inProcessWorker
}

type inProcessWorker struct {
	id             int
	scriptPath     string
	parent         *JS
	factory        *inProcessWorkerFactory
	js             *JS
	fetcher        mycel.Fetcher
	inbox          chan interface{}
	done           chan struct{}
	callbackMu     sync.Mutex
	parentCallback func(interface{})
	pendingParent  []interface{}
}

func NewInProcessWorkerFactory(parent *JS) *inProcessWorkerFactory {
	return &inProcessWorkerFactory{
		parent:  parent,
		workers: make(map[int]*inProcessWorker),
	}
}

func (f *inProcessWorkerFactory) Create(scriptPath string) int {
	f.mu.Lock()
	id := f.nextID
	f.nextID++
	worker := &inProcessWorker{
		id:         id,
		scriptPath: scriptPath,
		parent:     f.parent,
		factory:    f,
		inbox:      make(chan interface{}, 128),
		done:       make(chan struct{}),
	}
	f.workers[id] = worker
	f.mu.Unlock()

	go worker.run()
	return id
}

func (f *inProcessWorkerFactory) Destroy(id int) {
	f.mu.Lock()
	worker := f.workers[id]
	delete(f.workers, id)
	f.mu.Unlock()
	if worker != nil {
		worker.stop()
	}
}

func (f *inProcessWorkerFactory) PostMessageToWorker(id int, data interface{}) error {
	f.mu.Lock()
	worker := f.workers[id]
	f.mu.Unlock()
	if worker == nil {
		return fmt.Errorf("worker %d not found", id)
	}
	select {
	case <-worker.done:
		return fmt.Errorf("worker %d is closed", id)
	default:
	}
	select {
	case worker.inbox <- data:
		return nil
	case <-worker.done:
		return fmt.Errorf("worker %d is closed", id)
	default:
		return fmt.Errorf("worker %d inbox is full", id)
	}
}

func (f *inProcessWorkerFactory) WorkerPostMessage(fromID, toID int, data interface{}) error {
	if err := f.PostMessageToWorker(toID, data); err != nil {
		return err
	}
	_ = f.PostMessageToWorker(fromID, fmt.Sprintf("sent to %d", toID))
	return nil
}

func (f *inProcessWorkerFactory) SetMessageCallback(id int, cb func(interface{})) {
	f.mu.Lock()
	worker := f.workers[id]
	f.mu.Unlock()
	if worker != nil {
		worker.setParentCallback(cb)
	}
}

func (w *inProcessWorker) setParentCallback(cb func(interface{})) {
	w.callbackMu.Lock()
	w.parentCallback = cb
	pending := append([]interface{}(nil), w.pendingParent...)
	w.pendingParent = nil
	w.callbackMu.Unlock()

	if cb == nil {
		return
	}
	for _, msg := range pending {
		cb(msg)
	}
}

func (w *inProcessWorker) postToParent(data interface{}) {
	w.callbackMu.Lock()
	cb := w.parentCallback
	if cb == nil {
		w.pendingParent = append(w.pendingParent, data)
		w.callbackMu.Unlock()
		return
	}
	w.callbackMu.Unlock()
	cb(data)
}

func (w *inProcessWorker) stop() {
	select {
	case <-w.done:
		return
	default:
		close(w.done)
	}
	if w.js != nil {
		w.js.Stop()
	}
}

func (w *inProcessWorker) run() {
	script, fetcher, err := w.loadScript()
	if err != nil {
		log.Errorf("worker %d load %s: %v", w.id, w.scriptPath, err)
		script = ""
	}
	w.fetcher = fetcher

	workerJS, _, _, err := Start(fetcher, nil)
	if err != nil {
		log.Errorf("worker %d Start failed: %v", w.id, err)
		return
	}
	w.js = workerJS
	w.installWorkerGlobal()

	if script != "" {
		es5, terr := transpile(script)
		if terr != nil {
			log.Errorf("worker %d transpile %s: %v", w.id, w.scriptPath, terr)
			es5 = script
		}
		if _, err := workerJS.Runtime.RunString(es5); err != nil {
			log.Errorf("worker %d run %s: %v", w.id, w.scriptPath, err)
		}
		workerJS.flushMicrotasks()
	}

	workerJS.mu.Lock()
	workerJS.eventLoopActive = true
	workerJS.mu.Unlock()
	defer func() {
		workerJS.mu.Lock()
		workerJS.eventLoopActive = false
		workerJS.mu.Unlock()
	}()

	for {
		select {
		case <-w.done:
			return
		case msg := <-w.inbox:
			w.dispatchMessage(msg)
			workerJS.flushMicrotasks()
		case job, ok := <-workerJS.jobQueue:
			if !ok {
				return
			}
			job()
			workerJS.flushMicrotasks()
		}
	}
}

func (w *inProcessWorker) loadScript() (string, mycel.Fetcher, error) {
	if w.parent == nil || w.parent.Fetcher == nil {
		return "", nil, fmt.Errorf("worker script loading requires a fetcher")
	}
	u, err := w.parent.Fetcher.LinkedUrl(w.scriptPath)
	if err != nil {
		return "", nil, err
	}
	buf, _, err := w.parent.Fetcher.Get(u)
	if err != nil {
		return "", nil, err
	}
	return string(buf), &workerRealmFetcher{parent: w.parent.Fetcher, origin: u}, nil
}

func (w *inProcessWorker) installWorkerGlobal() {
	vm := w.js.Runtime
	global := vm.GlobalObject()
	global.Set("self", global)
	global.Set("window", global)
	global.Set("globalThis", global)
	global.Set("onmessage", goja.Null())
	global.Set("postMessage", func(call goja.FunctionCall) goja.Value {
		cloned, err := structuredCloneExport(vm, call.Argument(0), call.Argument(1))
		if err != nil {
			panic(vm.NewTypeError("postMessage: %s", err.Error()))
		}
		w.postToParent(cloned)
		return goja.Undefined()
	})
	global.Set("close", func(call goja.FunctionCall) goja.Value {
		w.factory.Destroy(w.id)
		return goja.Undefined()
	})
}

func (w *inProcessWorker) dispatchMessage(data interface{}) {
	vm := w.js.Runtime
	global := vm.GlobalObject()
	cloned, err := structuredCloneImport(vm, data)
	if err != nil {
		log.Errorf("worker %d structured clone import failed: %v", w.id, err)
		return
	}

	event := vm.NewObject()
	event.Set("type", "message")
	event.Set("_type", "message")
	event.Set("data", cloned)

	onmessage := global.Get("onmessage")
	if onmessage != nil && !goja.IsNull(onmessage) && !goja.IsUndefined(onmessage) {
		if fn, ok := goja.AssertFunction(onmessage); ok {
			if _, err := fn(global, event); err != nil {
				log.Errorf("worker %d onmessage callback error: %v", w.id, err)
			}
		}
	}
	w.js.dispatchEventJS(goja.FunctionCall{
		This:      global,
		Arguments: []goja.Value{event},
	})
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

		var msg interface{}
		if len(call.Arguments) > 0 {
			cloned, err := structuredCloneExport(vm, call.Argument(0), call.Argument(1))
			if err != nil {
				panic(vm.NewTypeError("postMessage: %s", err.Error()))
			}
			msg = cloned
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

			js.WorkerFactory.SetMessageCallback(id, func(data interface{}) {
				js.QueueJob(func() {
					cloned, err := structuredCloneImport(js.Runtime, data)
					if err != nil {
						log.Errorf("Worker message clone failed: %v", err)
						return
					}
					// 1. Trigger the onmessage function property if defined
					onmessage := obj.Get("onmessage")
					if onmessage != nil && !goja.IsNull(onmessage) && !goja.IsUndefined(onmessage) {
						if fn, ok := goja.AssertFunction(onmessage); ok {
							eventObj := js.Runtime.NewObject()
							eventObj.Set("data", cloned)
							_, err := fn(obj, eventObj)
							if err != nil {
								log.Errorf("Worker onmessage callback error: %v", err)
							}
						}
					}

					// 2. Dispatch a MessageEvent using standard EventTarget mechanism
					eventObj := js.Runtime.NewObject()
					eventObj.Set("type", "message")
					eventObj.Set("_type", "message")
					eventObj.Set("data", cloned)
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
				var msg interface{}
				if len(call.Arguments) > 0 {
					cloned, err := structuredCloneExport(vm, call.Argument(0), call.Argument(1))
					if err != nil {
						panic(vm.NewTypeError("postMessage: %s", err.Error()))
					}
					msg = cloned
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

			js.WorkerFactory.SetMessageCallback(id, func(data interface{}) {
				js.QueueJob(func() {
					cloned, err := structuredCloneImport(js.Runtime, data)
					if err != nil {
						log.Errorf("SharedWorker message clone failed: %v", err)
						return
					}
					onmessage := port.Get("onmessage")
					if onmessage != nil && !goja.IsNull(onmessage) && !goja.IsUndefined(onmessage) {
						if fn, ok := goja.AssertFunction(onmessage); ok {
							eventObj := js.Runtime.NewObject()
							eventObj.Set("data", cloned)
							_, err := fn(port, eventObj)
							if err != nil {
								log.Errorf("SharedWorker port onmessage callback error: %v", err)
							}
						}
					}

					eventObj := js.Runtime.NewObject()
					eventObj.Set("type", "message")
					eventObj.Set("_type", "message")
					eventObj.Set("data", cloned)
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

type workerRealmFetcher struct {
	parent mycel.Fetcher
	origin *url.URL
}

func (f *workerRealmFetcher) Ctx() context.Context {
	if f.parent != nil && f.parent.Ctx() != nil {
		return f.parent.Ctx()
	}
	return context.Background()
}

func (f *workerRealmFetcher) Origin() *url.URL {
	return f.origin
}

func (f *workerRealmFetcher) LinkedUrl(raw string) (*url.URL, error) {
	if strings.HasPrefix(raw, "http:") || strings.HasPrefix(raw, "https:") || strings.HasPrefix(raw, "data:") {
		return url.Parse(raw)
	}
	if f.origin != nil {
		return f.origin.Parse(raw)
	}
	if f.parent != nil {
		return f.parent.LinkedUrl(raw)
	}
	return url.Parse(raw)
}

func (f *workerRealmFetcher) Get(u *url.URL) ([]byte, mycel.ContentType, error) {
	return f.parent.Get(u)
}

func (f *workerRealmFetcher) Fetch(method string, u *url.URL, body []byte, headers map[string]string) ([]byte, mycel.ContentType, int, string, error) {
	return f.parent.Fetch(method, u, body, headers)
}

func (f *workerRealmFetcher) Cookie() string {
	return f.parent.Cookie()
}

func (f *workerRealmFetcher) SetCookie(cookie string) {
	f.parent.SetCookie(cookie)
}

func (f *workerRealmFetcher) OpenWindow(raw string) (mycel.Fetcher, error) {
	return f.parent.OpenWindow(raw)
}

func (f *workerRealmFetcher) Navigate(raw string) {}

func (f *workerRealmFetcher) PostMessage(msg interface{}, origin string) {
	if f.parent != nil {
		f.parent.PostMessage(msg, origin)
	}
}

func (f *workerRealmFetcher) SetOpener(opener mycel.Fetcher) {}

func (f *workerRealmFetcher) GetOpener() mycel.Fetcher {
	return nil
}

func (f *workerRealmFetcher) Close() error {
	return nil
}
