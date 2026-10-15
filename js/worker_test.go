package js

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/psilva261/mycel"
	"github.com/psilva261/mycel/nodes"
	"github.com/psilva261/mycel/style"
	"golang.org/x/net/html"
)

type mockWorker struct {
	id         int
	scriptPath string
	cb         func(interface{})
}

type mockWorkerFactory struct {
	nextID  int
	workers map[int]*mockWorker
}

func (m *mockWorkerFactory) Create(scriptPath string) int {
	id := m.nextID
	m.nextID++
	m.workers[id] = &mockWorker{
		id:         id,
		scriptPath: scriptPath,
	}
	return id
}

func (m *mockWorkerFactory) Destroy(id int) {
	delete(m.workers, id)
}

func (m *mockWorkerFactory) PostMessageToWorker(id int, data interface{}) error {
	w := m.workers[id]
	if w.cb != nil {
		w.cb("echo: " + data.(string))
	}
	return nil
}

func (m *mockWorkerFactory) WorkerPostMessage(fromID, toID int, data interface{}) error {
	return nil
}

func (m *mockWorkerFactory) SetMessageCallback(id int, cb func(interface{})) {
	if w, ok := m.workers[id]; ok {
		w.cb = cb
	}
}

func TestWebWorkerJS(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader("<html><body></body></html>"))
	nt := nodes.NewNodeTree(doc, style.Map{}, nil, nil)
	s, _, _, err := Start(nil, nt)
	if err != nil {
		t.Fatalf("Start error: %v", err)
	}
	defer s.Stop()

	factory := &mockWorkerFactory{
		workers: make(map[int]*mockWorker),
	}
	s.WorkerFactory = factory

	resultCh := make(chan string, 10)
	s.Runtime.Set("report", func(data string) {
		resultCh <- data
	})

	_, err = s.Runtime.RunString(`
		var worker = new Worker("worker_script.js");
		worker.onmessage = function(e) {
			report("onmessage:" + e.data);
		};
		worker.addEventListener("message", function(e) {
			report("eventlistener:" + e.data);
		});
		worker.postMessage("hello");
	`)
	if err != nil {
		t.Fatalf("JS Execution error: %v", err)
	}

	// Drain job queue in separate goroutine
	go func() {
		for job := range s.jobQueue {
			job()
		}
	}()

	// Wait for the responses from the mock worker
	timeout := time.After(2 * time.Second)
	var onmessageFired, listenerFired bool

	for i := 0; i < 2; i++ {
		select {
		case msg := <-resultCh:
			if msg == "onmessage:echo: hello" {
				onmessageFired = true
			} else if msg == "eventlistener:echo: hello" {
				listenerFired = true
			} else {
				t.Errorf("Unexpected message: %s", msg)
			}
		case <-timeout:
			t.Fatalf("Timeout waiting for message responses. onmessageFired=%v, listenerFired=%v", onmessageFired, listenerFired)
		}
	}

	if !onmessageFired {
		t.Errorf("onmessage callback did not fire")
	}
	if !listenerFired {
		t.Errorf("addEventListener('message') did not fire")
	}
}

func TestSharedWorkerJS(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader("<html><body></body></html>"))
	nt := nodes.NewNodeTree(doc, style.Map{}, nil, nil)
	s, _, _, err := Start(nil, nt)
	if err != nil {
		t.Fatalf("Start error: %v", err)
	}
	defer s.Stop()

	factory := &mockWorkerFactory{
		workers: make(map[int]*mockWorker),
	}
	s.WorkerFactory = factory

	resultCh := make(chan string, 10)
	s.Runtime.Set("report", func(data string) {
		resultCh <- data
	})

	_, err = s.Runtime.RunString(`
		var sw = new SharedWorker("shared_worker.js");
		sw.port.onmessage = function(e) {
			report("onmessage:" + e.data);
		};
		sw.port.addEventListener("message", function(e) {
			report("eventlistener:" + e.data);
		});
		sw.port.postMessage("ping");
	`)
	if err != nil {
		t.Fatalf("JS Execution error: %v", err)
	}

	go func() {
		for job := range s.jobQueue {
			job()
		}
	}()

	timeout := time.After(2 * time.Second)
	var onmessageFired, listenerFired bool

	for i := 0; i < 2; i++ {
		select {
		case msg := <-resultCh:
			if msg == "onmessage:echo: ping" {
				onmessageFired = true
			} else if msg == "eventlistener:echo: ping" {
				listenerFired = true
			} else {
				t.Errorf("Unexpected message: %s", msg)
			}
		case <-timeout:
			t.Fatalf("Timeout waiting for message responses. onmessageFired=%v, listenerFired=%v", onmessageFired, listenerFired)
		}
	}

	if !onmessageFired {
		t.Errorf("SharedWorker port.onmessage callback did not fire")
	}
	if !listenerFired {
		t.Errorf("SharedWorker port.addEventListener('message') did not fire")
	}
}

type testWorkerFetcher struct {
	scripts map[string]string
}

func (f *testWorkerFetcher) Ctx() context.Context { return context.Background() }

func (f *testWorkerFetcher) Origin() *url.URL {
	u, _ := url.Parse("https://example.test/page.html")
	return u
}

func (f *testWorkerFetcher) LinkedUrl(raw string) (*url.URL, error) {
	return f.Origin().Parse(raw)
}

func (f *testWorkerFetcher) Get(u *url.URL) ([]byte, mycel.ContentType, error) {
	if script, ok := f.scripts[strings.TrimPrefix(u.Path, "/")]; ok {
		ct, _ := mycel.NewContentType("text/javascript", u)
		return []byte(script), ct, nil
	}
	return nil, mycel.ContentType{}, fmt.Errorf("not found: %s", u.String())
}

func (f *testWorkerFetcher) Fetch(method string, u *url.URL, body []byte, headers map[string]string) ([]byte, mycel.ContentType, int, string, error) {
	buf, ct, err := f.Get(u)
	if err != nil {
		return nil, ct, 404, "Not Found", err
	}
	return buf, ct, 200, "OK", nil
}

func (f *testWorkerFetcher) Cookie() string                           { return "" }
func (f *testWorkerFetcher) SetCookie(string)                         {}
func (f *testWorkerFetcher) OpenWindow(string) (mycel.Fetcher, error) { return nil, nil }
func (f *testWorkerFetcher) Navigate(string)                          {}
func (f *testWorkerFetcher) PostMessage(interface{}, string)          {}
func (f *testWorkerFetcher) SetOpener(mycel.Fetcher)                  {}
func (f *testWorkerFetcher) GetOpener() mycel.Fetcher                 { return nil }
func (f *testWorkerFetcher) Close() error                             { return nil }

func TestInProcessWorkerLoadsScriptAndClonesTypedArray(t *testing.T) {
	fetcher := &testWorkerFetcher{scripts: map[string]string{
		"worker.js": `
			self.onmessage = function(e) {
				postMessage({
					sum: e.data.bytes[0] + e.data.bytes[1],
					length: e.data.buffer.byteLength,
					isTypedArray: e.data.bytes instanceof Uint8Array,
					isBuffer: e.data.buffer instanceof ArrayBuffer
				});
			};
		`,
	}}
	s, _, _, err := Start(fetcher, nil)
	if err != nil {
		t.Fatalf("Start error: %v", err)
	}
	defer s.Stop()

	resultCh := make(chan string, 4)
	if err := s.Runtime.Set("report", func(data string) {
		resultCh <- data
	}); err != nil {
		t.Fatalf("set report: %v", err)
	}

	_, err = s.Runtime.RunString(`
		var worker = new Worker("worker.js");
		worker.onmessage = function(e) {
			report(e.data.sum + "|" + e.data.length + "|" + e.data.isTypedArray + "|" + e.data.isBuffer);
		};
		var buffer = new ArrayBuffer(4);
		var bytes = new Uint8Array(buffer);
		bytes[0] = 9;
		bytes[1] = 3;
		worker.postMessage({ bytes: bytes, buffer: buffer }, [buffer]);
		report("detached:" + buffer.byteLength);
	`)
	if err != nil {
		t.Fatalf("RunString error: %v", err)
	}

	go drainJobs(s)

	assertMessages(t, resultCh, map[string]bool{
		"detached:0":     false,
		"12|4|true|true": false,
	}, 2)
}

func TestInProcessWorkerClonesWebAssemblyModule(t *testing.T) {
	fetcher := &testWorkerFetcher{scripts: map[string]string{
		"wasm-worker.js": `
			self.onmessage = function(e) {
				var instance = new WebAssembly.Instance(e.data.module);
				postMessage(instance.exports.add(5, 7));
			};
		`,
	}}
	s, _, _, err := Start(fetcher, nil)
	if err != nil {
		t.Fatalf("Start error: %v", err)
	}
	defer s.Stop()
	if err := s.Runtime.Set("__wasmBytes", wasmAddModuleBytes); err != nil {
		t.Fatalf("set wasm bytes: %v", err)
	}

	resultCh := make(chan string, 2)
	if err := s.Runtime.Set("report", func(data string) {
		resultCh <- data
	}); err != nil {
		t.Fatalf("set report: %v", err)
	}

	_, err = s.Runtime.RunString(`
		var worker = new Worker("wasm-worker.js");
		worker.onmessage = function(e) { report(String(e.data)); };
		var module = new WebAssembly.Module(new Uint8Array(__wasmBytes));
		worker.postMessage({ module: module });
	`)
	if err != nil {
		t.Fatalf("RunString error: %v", err)
	}

	go drainJobs(s)
	assertMessages(t, resultCh, map[string]bool{"12": false}, 1)
}

func TestInProcessWorkerQueuesStartupPostMessage(t *testing.T) {
	fetcher := &testWorkerFetcher{scripts: map[string]string{
		"ready-worker.js": `postMessage("ready");`,
	}}
	s, _, _, err := Start(fetcher, nil)
	if err != nil {
		t.Fatalf("Start error: %v", err)
	}
	defer s.Stop()

	resultCh := make(chan string, 1)
	if err := s.Runtime.Set("report", func(data string) {
		resultCh <- data
	}); err != nil {
		t.Fatalf("set report: %v", err)
	}

	_, err = s.Runtime.RunString(`
		var worker = new Worker("ready-worker.js");
		worker.onmessage = function(e) { report(e.data); };
	`)
	if err != nil {
		t.Fatalf("RunString error: %v", err)
	}

	go drainJobs(s)
	assertMessages(t, resultCh, map[string]bool{"ready": false}, 1)
}

func drainJobs(s *JS) {
	for job := range s.jobQueue {
		job()
		s.flushMicrotasks()
	}
}

func assertMessages(t *testing.T, ch <-chan string, want map[string]bool, count int) {
	t.Helper()
	timeout := time.After(3 * time.Second)
	for i := 0; i < count; i++ {
		select {
		case msg := <-ch:
			if _, ok := want[msg]; !ok {
				t.Fatalf("unexpected message %q; want one of %v", msg, want)
			}
			want[msg] = true
		case <-timeout:
			t.Fatalf("timeout waiting for messages; seen=%v", want)
		}
	}
	for msg, seen := range want {
		if !seen {
			t.Fatalf("missing message %q; seen=%v", msg, want)
		}
	}
}
