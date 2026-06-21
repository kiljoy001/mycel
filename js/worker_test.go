package js

import (
	"strings"
	"testing"
	"time"

	"github.com/psilva261/mycel/nodes"
	"github.com/psilva261/mycel/style"
	"golang.org/x/net/html"
)

type mockWorker struct {
	id         int
	scriptPath string
	cb         func(string)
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

func (m *mockWorkerFactory) PostMessageToWorker(id int, data string) error {
	w := m.workers[id]
	if w.cb != nil {
		w.cb("echo: " + data)
	}
	return nil
}

func (m *mockWorkerFactory) WorkerPostMessage(fromID, toID int, data string) error {
	return nil
}

func (m *mockWorkerFactory) SetMessageCallback(id int, cb func(string)) {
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
