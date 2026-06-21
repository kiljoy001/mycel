package js

import (
	"strings"
	"testing"
	"time"

	"github.com/psilva261/mycel/nodes"
	"github.com/psilva261/mycel/style"
	"golang.org/x/net/html"
)

func TestPostMessage(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader("<html><body></body></html>"))
	nt := nodes.NewNodeTree(doc, style.Map{}, nil, nil)
	s, _, _, err := Start(nil, nt)
	if err != nil {
		t.Fatalf("Start error: %v", err)
	}
	defer s.Stop()

	resultCh := make(chan string, 1)
	s.Runtime.Set("report", func(data string) {
		resultCh <- data
	})

	_, err = s.Runtime.RunString(`
		window.addEventListener('message', function(e) {
			report(e.data);
		});
		window.postMessage('hello world', '*');
	`)
	if err != nil {
		t.Fatalf("JS error: %v", err)
	}

	// Wait for the job queue to process the asynchronous postMessage
	timeout := time.After(1 * time.Second)

	// We need to manually run the job queue for tests that don't use CompleteLoading or similar
	go func() {
		for job := range s.jobQueue {
			job()
		}
	}()

	select {
	case res := <-resultCh:
		if res != "hello world" {
			t.Errorf("Expected 'hello world', got %q", res)
		}
	case <-timeout:
		t.Errorf("Timed out waiting for message event")
	}
}
