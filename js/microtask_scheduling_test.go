package js

import (
	"testing"
	"time"
)

func waitForValue(t *testing.T, js *JS, expr, want string, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		v, err := js.Runtime.RunString(expr)
		if err == nil && v.String() == want {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	v, err := js.Runtime.RunString(expr)
	if err != nil {
		t.Fatalf("waitForValue final evaluation failed: %v", err)
	}
	t.Fatalf("timed out waiting for %q == %q (got %q)", expr, want, v.String())
}

func TestQueueMicrotaskRunsAtCheckpoint(t *testing.T) {
	js := newExpandedTestJS(t)
	defer js.Stop()

	_, err := js.Runtime.RunString(`
		window.__order = [];
		queueMicrotask(() => window.__order.push("micro"));
		window.__order.push("sync");
	`)
	if err != nil {
		t.Fatalf("RunString failed: %v", err)
	}

	v, err := js.Runtime.RunString(`window.__order.join(",")`)
	if err != nil {
		t.Fatalf("RunString failed: %v", err)
	}
	if got := v.String(); got != "sync" {
		t.Fatalf("unexpected order before checkpoint: %q", got)
	}

	js.flushMicrotasks()

	v, err = js.Runtime.RunString(`window.__order.join(",")`)
	if err != nil {
		t.Fatalf("RunString failed: %v", err)
	}
	if got := v.String(); got != "sync,micro" {
		t.Fatalf("microtask did not run at checkpoint: %q", got)
	}
}

func TestMicrotaskRunsBeforeTimeoutTask(t *testing.T) {
	js := newExpandedTestJS(t)
	defer js.Stop()
	go js.RunEventLoop()

	_, err := js.Runtime.RunString(`
		window.__order2 = [];
		setTimeout(() => window.__order2.push("timeout"), 0);
		queueMicrotask(() => window.__order2.push("micro"));
		window.__order2.push("sync");
	`)
	if err != nil {
		t.Fatalf("RunString failed: %v", err)
	}

	js.flushMicrotasks()
	waitForValue(t, js, `window.__order2.join(",")`, "sync,micro,timeout", 500*time.Millisecond)
}
