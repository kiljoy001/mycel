package fs

import (
	"fmt"
	"io/ioutil"
	"strings"
	"sync"
	"time"

	"github.com/dop251/goja"
	go9pfs "github.com/knusbaum/go9p/fs"
	"github.com/knusbaum/go9p/proto"
	"github.com/psilva261/mycel/nodes"
	log "github.com/psilva261/mycel/logger"
)

type DOMUpdate struct {
	Op     string
	NodeID string
	Args   []string
}

type WorkerFS struct {
	id       int
	fs       *FS
	ctl      chan string
	inbox    chan string
	postmsg  []string
	postmsgMu sync.Mutex
	onmsg    []string
	onmsgMu  sync.Mutex
	dom      []DOMUpdate
	domMu    sync.Mutex
	stdout   []byte
	stderr   []byte
	status   string
	url      string
	runtime  *goja.Runtime
	script   string
	scriptPath string
	started  bool
	startTime time.Time
	mu       sync.Mutex

	msgCallback   func(string)
	msgCallbackMu sync.RWMutex
}

func NewWorkerFS(id int, fs *FS) *WorkerFS {
	return &WorkerFS{
		id:      id,
		fs:      fs,
		ctl:     make(chan string, 10),
		inbox:   make(chan string, 1000),
		postmsg: make([]string, 0),
		onmsg:   make([]string, 0),
		dom:     make([]DOMUpdate, 0),
		status:  "created",
		runtime: goja.New(),
	}
}

func (w *WorkerFS) SetMessageCallback(cb func(string)) {
	w.msgCallbackMu.Lock()
	w.msgCallback = cb
	w.msgCallbackMu.Unlock()
}

func (w *WorkerFS) ID() int {
	return w.id
}

func (w *WorkerFS) HandleCtl(cmd string) {
	w.mu.Lock()
	defer w.mu.Unlock()

	cmd = trimNewline(cmd)

	if cmd == "terminate" {
		w.status = "terminated"
		return
	}

	if len(cmd) > 6 && cmd[:6] == "start/" {
		w.scriptPath = cmd[6:]
		w.url = w.scriptPath
		w.status = "running"
		w.started = true
		w.startTime = time.Now()
	}
}

func (w *WorkerFS) LoadScript() (string, error) {
	w.mu.Lock()
	scriptPath := w.scriptPath
	w.mu.Unlock()

	if scriptPath == "" {
		return "", fmt.Errorf("no script path set")
	}

	if w.fs != nil && w.fs.Fetcher != nil {
		u, err := w.fs.Fetcher.LinkedUrl(scriptPath)
		if err == nil {
			data, _, err := w.fs.Fetcher.Get(u)
			if err == nil {
				return string(data), nil
			}
		}
	}

	path := strings.TrimPrefix(scriptPath, "/mnt/mycel/")
	data, err := ioutil.ReadFile("/mnt/mycel/" + path)
	if err != nil {
		data, err = ioutil.ReadFile(scriptPath)
		if err != nil {
			return "", fmt.Errorf("failed to read script: %v", err)
		}
	}
	return string(data), nil
}

func (w *WorkerFS) SetupWorkerRuntime() error {
	w.mu.Lock()
	if !w.started {
		w.mu.Unlock()
		return fmt.Errorf("worker not started")
	}
	w.mu.Unlock()

	vm := w.runtime

	workerGlobal := vm.NewObject()

	workerSelf := vm.NewObject()
	workerSelf.Set("location", vm.NewObject())
	workerSelf.Get("location").ToObject(vm).Set("href", w.url)
	workerSelf.Get("location").ToObject(vm).Set("pathname", w.url)
	workerSelf.Set("self", workerSelf)
	workerSelf.Set("close", vm.ToValue(func(call goja.FunctionCall) goja.Value {
		w.WriteCtl("terminate")
		return goja.Undefined()
	}))

	onmessageFn := vm.NewObject()
	onmessageFn.Set("_handlers", []func(){})
	workerSelf.Set("onmessage", goja.Null())
	workerSelf.Set("addEventListener", vm.ToValue(func(call goja.FunctionCall) goja.Value {
		return goja.Undefined()
	}))
	workerSelf.Set("removeEventListener", vm.ToValue(func(call goja.FunctionCall) goja.Value {
		return goja.Undefined()
	}))

	workerSelf.Set("postMessage", vm.ToValue(func(call goja.FunctionCall) goja.Value {
		data := call.Argument(0).String()
		w.PostMessage(data)
		return goja.Undefined()
	}))

	vm.Set("self", workerSelf)
	vm.Set("window", workerSelf)
	vm.Set("globalThis", workerGlobal)

	console := vm.NewObject()
	console.Set("log", vm.ToValue(func(call goja.FunctionCall) goja.Value {
		args := make([]interface{}, len(call.Arguments))
		for i, a := range call.Arguments {
			args[i] = a.String()
		}
		w.stdout = append(w.stdout, []byte(fmt.Sprintf("%v\n", args...))...)
		return goja.Undefined()
	}))
	vm.Set("console", console)

	return nil
}

func (w *WorkerFS) RunScript(script string) error {
	_, err := w.runtime.RunString(script)
	if err != nil {
		w.stderr = append(w.stderr, []byte(fmt.Sprintf("Error: %v\n", err))...)
		return err
	}
	return nil
}

func trimNewline(s string) string {
	if len(s) > 0 && s[len(s)-1] == '\n' {
		return s[:len(s)-1]
	}
	if len(s) > 0 && s[len(s)-1] == '\r' {
		return s[:len(s)-1]
	}
	return s
}

func (w *WorkerFS) ReadUrl() []byte {
	w.mu.Lock()
	defer w.mu.Unlock()
	return []byte(w.url)
}

func (w *WorkerFS) ReadStatus() []byte {
	w.mu.Lock()
	defer w.mu.Unlock()
	return []byte(w.status)
}

func (w *WorkerFS) IsRunning() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.started && w.status == "running"
}

func (w *WorkerFS) Uptime() time.Duration {
	w.mu.Lock()
	defer w.mu.Unlock()
	if !w.started {
		return 0
	}
	return time.Since(w.startTime)
}

func (w *WorkerFS) WritePostMsg(data string) error {
	w.postmsgMu.Lock()
	w.postmsg = append(w.postmsg, data)
	w.postmsgMu.Unlock()

	select {
	case w.inbox <- data:
	default:
	}
	return nil
}

func (w *WorkerFS) WriteCtl(cmd string) error {
	w.ctl <- cmd
	return nil
}

func (w *WorkerFS) Start() {
	go w.runEventLoop()
}

func (w *WorkerFS) runEventLoop() {
	for {
		select {
		case cmd := <-w.ctl:
			w.HandleCtl(cmd)
			if w.status == "terminated" {
				return
			}
			if w.started && w.scriptPath != "" {
				w.runWorkerScript()
				for w.status == "running" {
					select {
					case cmd := <-w.ctl:
						w.HandleCtl(cmd)
						if w.status == "terminated" {
							return
						}
					case msg := <-w.inbox:
						w.handlePostMessage(msg)
					}
				}
			}
		}
	}
}

func (w *WorkerFS) CheckForMessages() {
	w.postmsgMu.Lock()
	messages := w.postmsg
	w.postmsg = make([]string, 0)
	w.postmsgMu.Unlock()

	for _, msg := range messages {
		w.handlePostMessage(msg)
	}
}

func (w *WorkerFS) runWorkerScript() {
	w.mu.Lock()
	if w.scriptPath == "" || w.status != "running" {
		w.mu.Unlock()
		return
	}
	w.mu.Unlock()

	if err := w.SetupWorkerRuntime(); err != nil {
		log.Errorf("worker runtime setup: %v", err)
		return
	}

	script, err := w.LoadScript()
	if err != nil {
		log.Errorf("load script: %v", err)
		return
	}

	if err := w.RunScript(script); err != nil {
		log.Errorf("run script: %v", err)
	}
}

func (w *WorkerFS) handlePostMessage(data string) {
	if !w.IsRunning() {
		return
	}
	data = trimNewline(data)

	vm := w.runtime
	self := vm.Get("self")
	if self == nil {
		return
	}
	onmessage := self.ToObject(vm).Get("onmessage")
	if onmessage == nil || goja.IsNull(onmessage) || goja.IsUndefined(onmessage) {
		return
	}

	fn, ok := goja.AssertFunction(onmessage)
	if !ok {
		return
	}

	event := vm.NewObject()
	event.Set("data", data)
	_, err := fn(goja.Undefined(), event)
	if err != nil {
		log.Errorf("onmessage handler error: %v", err)
	}
}

func (w *WorkerFS) PostMessage(data string) {
	w.onmsgMu.Lock()
	w.onmsg = append(w.onmsg, data)
	w.onmsgMu.Unlock()

	w.msgCallbackMu.RLock()
	cb := w.msgCallback
	w.msgCallbackMu.RUnlock()
	if cb != nil {
		cb(data)
	}
}

func (w *WorkerFS) ReadOnMessageAll() []byte {
	w.onmsgMu.Lock()
	defer w.onmsgMu.Unlock()

	var data string
	for _, msg := range w.onmsg {
		data += msg + "\n"
	}
	return []byte(data)
}

func (w *WorkerFS) AddDOMUpdate(op, nodeID string, args ...string) {
	w.domMu.Lock()
	defer w.domMu.Unlock()
	w.dom = append(w.dom, DOMUpdate{Op: op, NodeID: nodeID, Args: args})
}

func (w *WorkerFS) GetDOMUpdates() []DOMUpdate {
	w.domMu.Lock()
	defer w.domMu.Unlock()
	updates := w.dom
	w.dom = make([]DOMUpdate, 0)
	return updates
}

type workerNode struct {
	w  *WorkerFS
	un string
	gn string
	oFS *go9pfs.FS
}

func newWorkerNode(w *WorkerFS, fs *FS) *workerNode {
	return &workerNode{
		w:   w,
		un:  fs.un,
		gn:  fs.gn,
		oFS: fs.oFS,
	}
}

func (wn *workerNode) Stat() (s proto.Stat) {
	s = *wn.oFS.NewStat(fmt.Sprintf("worker.%d", wn.w.id), wn.un, wn.gn, 0700)
	s.Mode |= proto.DMDIR
	s.Qid.Qtype = uint8(s.Mode >> 24)
	return
}

func (wn *workerNode) WriteStat(s *proto.Stat) error {
	return nil
}

func (wn *workerNode) SetParent(p go9pfs.Dir) {}
func (wn *workerNode) Parent() go9pfs.Dir     { return nil }

func (wn *workerNode) Children() map[string]go9pfs.FSNode {
	cs := make(map[string]go9pfs.FSNode)

	wn.addCtl(cs)
	wn.addUrl(cs)
	wn.addStatus(cs)
	wn.addPostMsg(cs)
	wn.addOnMessage(cs)
	wn.addDom(cs)
	wn.addStdout(cs)
	wn.addStderr(cs)

	return cs
}

func (wn *workerNode) addCtl(cs map[string]go9pfs.FSNode) {
	cs["ctl"] = go9pfs.NewDynamicFile(
		wn.oFS.NewStat("ctl", wn.un, wn.gn, 0600),
		func() []byte { return []byte{} },
	)
}

func (wn *workerNode) addUrl(cs map[string]go9pfs.FSNode) {
	cs["url"] = go9pfs.NewDynamicFile(
		wn.oFS.NewStat("url", wn.un, wn.gn, 0400),
		wn.w.ReadUrl,
	)
}

func (wn *workerNode) addStatus(cs map[string]go9pfs.FSNode) {
	cs["status"] = go9pfs.NewDynamicFile(
		wn.oFS.NewStat("status", wn.un, wn.gn, 0400),
		wn.w.ReadStatus,
	)
}

func (wn *workerNode) addPostMsg(cs map[string]go9pfs.FSNode) {
	cs["postmsg"] = go9pfs.NewDynamicFile(
		wn.oFS.NewStat("postmsg", wn.un, wn.gn, 0600),
		func() []byte {
			wn.w.postmsgMu.Lock()
			defer wn.w.postmsgMu.Unlock()
			var data string
			for _, msg := range wn.w.postmsg {
				data += msg + "\n"
			}
			wn.w.postmsg = wn.w.postmsg[:0]
			return []byte(data)
		},
	)
}

func (wn *workerNode) addOnMessage(cs map[string]go9pfs.FSNode) {
	cs["onmessage"] = go9pfs.NewDynamicFile(
		wn.oFS.NewStat("onmessage", wn.un, wn.gn, 0400),
		wn.w.ReadOnMessageAll,
	)
}

func (wn *workerNode) addDom(cs map[string]go9pfs.FSNode) {
	cs["dom"] = go9pfs.NewDynamicFile(
		wn.oFS.NewStat("dom", wn.un, wn.gn, 0400),
		func() []byte { return []byte{} },
	)
}

func (wn *workerNode) addStdout(cs map[string]go9pfs.FSNode) {
	cs["stdout"] = go9pfs.NewDynamicFile(
		wn.oFS.NewStat("stdout", wn.un, wn.gn, 0400),
		func() []byte {
			wn.w.mu.Lock()
			defer wn.w.mu.Unlock()
			return wn.w.stdout
		},
	)
}

func (wn *workerNode) addStderr(cs map[string]go9pfs.FSNode) {
	cs["stderr"] = go9pfs.NewDynamicFile(
		wn.oFS.NewStat("stderr", wn.un, wn.gn, 0400),
		func() []byte {
			wn.w.mu.Lock()
			defer wn.w.mu.Unlock()
			return wn.w.stderr
		},
	)
}

func (wn *workerNode) AddChild(go9pfs.FSNode) error {
	return fmt.Errorf("workers cannot have children added")
}

func (wn *workerNode) DeleteChild(name string) error {
	return fmt.Errorf("workers cannot have children deleted")
}

func (fs *FS) AddWorker(w *WorkerFS) {
	fs.workersMu.Lock()
	defer fs.workersMu.Unlock()

	wn := newWorkerNode(w, fs)
	fs.workersDir.AddChild(wn)
	fs.workers[w.id] = w
}

func (fs *FS) RemoveWorker(id int) {
	fs.workersMu.Lock()
	defer fs.workersMu.Unlock()

	fs.workersDir.DeleteChild(fmt.Sprintf("worker.%d", id))
	delete(fs.workers, id)
}

func (fs *FS) watchWorkers() {
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()

	for range ticker.C {
		fs.workersMu.Lock()
		for _, w := range fs.workers {
			fs.ProcessDOMUpdates(w)
		}
		fs.workersMu.Unlock()
	}
}

func (fs *FS) ProcessDOMUpdates(w *WorkerFS) {
	updates := w.GetDOMUpdates()
	for _, u := range updates {
		fs.ApplyDOMUpdate(u)
	}
}

func (fs *FS) ApplyDOMUpdate(u DOMUpdate) {
	if fs.rt == nil || fs.rt.nt == nil {
		log.Errorf("DOM is nil, cannot apply update")
		return
	}

	var node *nodes.Node

	if strings.HasPrefix(u.NodeID, "#") {
		id := strings.TrimPrefix(u.NodeID, "#")
		result, err := fs.rt.nt.Query("#" + id)
		if err != nil || len(result) == 0 {
			log.Errorf("node not found by id: %s", id)
			return
		}
		node = result[0]
	} else if strings.HasPrefix(u.NodeID, ".") {
		class := strings.TrimPrefix(u.NodeID, ".")
		result, err := fs.rt.nt.Query("." + class)
		if err != nil || len(result) == 0 {
			log.Errorf("node not found by class: %s", class)
			return
		}
		node = result[0]
	} else {
		node = fs.findNodeByTreePosition(u.NodeID)
		if node == nil {
			log.Errorf("node not found by tree position: %s", u.NodeID)
			return
		}
	}

	switch u.Op {
	case "setinnerhtml", "innerhtml":
		if len(u.Args) > 0 {
			if err := node.SetInnerHTML(u.Args[0]); err != nil {
				log.Errorf("setinnerhtml error: %v", err)
			}
		}
	case "setattr":
		if len(u.Args) >= 2 {
			node.SetAttr(u.Args[0], u.Args[1])
		}
	case "remove":
		if node.ParentNode() != nil {
			node.ParentNode().RemoveChild(node)
		}
	default:
		log.Errorf("unknown DOM operation: %s", u.Op)
	}
}

func (fs *FS) findNodeByTreePosition(pos string) *nodes.Node {
	if pos == "0" || pos == "" {
		return fs.rt.nt
	}

	parts := strings.Split(pos, "/")
	current := fs.rt.nt

	for _, part := range parts {
		if part == "" || part == "0" {
			continue
		}
		idx := 0
		fmt.Sscanf(part, "%d", &idx)
		if idx >= 0 && idx < len(current.Children) {
			current = current.Children[idx]
		} else {
			return nil
		}
	}
	return current
}