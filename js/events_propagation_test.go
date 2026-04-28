package js

import "testing"

func TestEventCaptureAndBubbleOrder(t *testing.T) {
	js := newExpandedTestJS(t)
	defer js.Stop()

	v, err := js.Runtime.RunString(`(() => {
		const root = document.createElement("div");
		const child = document.createElement("button");
		root.appendChild(child);
		document.body.appendChild(root);

		const seen = [];
		root.addEventListener("x", (e) => seen.push("root-c:" + e.eventPhase), true);
		child.addEventListener("x", (e) => seen.push("child-c:" + e.eventPhase), true);
		child.addEventListener("x", (e) => seen.push("child-b:" + e.eventPhase));
		root.addEventListener("x", (e) => seen.push("root-b:" + e.eventPhase));

		child.dispatchEvent(new Event("x", { bubbles: true }));
		return seen.join("|");
	})()`)
	if err != nil {
		t.Fatalf("RunString failed: %v", err)
	}
	if got := v.String(); got != "root-c:1|child-c:2|child-b:2|root-b:3" {
		t.Fatalf("unexpected event order/phase: %q", got)
	}
}

func TestEventCaptureRunsForNonBubblingEvents(t *testing.T) {
	js := newExpandedTestJS(t)
	defer js.Stop()

	v, err := js.Runtime.RunString(`(() => {
		const root = document.createElement("div");
		const child = document.createElement("button");
		root.appendChild(child);
		document.body.appendChild(root);

		let count = 0;
		root.addEventListener("x", () => { count += 1; }, true);
		root.addEventListener("x", () => { count += 10; });

		child.dispatchEvent(new Event("x", { bubbles: false }));
		return String(count);
	})()`)
	if err != nil {
		t.Fatalf("RunString failed: %v", err)
	}
	if got := v.String(); got != "1" {
		t.Fatalf("non-bubbling event should run capture-only on ancestors, got %q", got)
	}
}

func TestEventListenerCaptureRegistrationAndRemoval(t *testing.T) {
	js := newExpandedTestJS(t)
	defer js.Stop()

	v, err := js.Runtime.RunString(`(() => {
		const el = document.createElement("div");
		document.body.appendChild(el);

		let count = 0;
		function h() { count += 1; }

		el.addEventListener("x", h, true);
		el.addEventListener("x", h, false);
		el.removeEventListener("x", h, true);

		el.dispatchEvent(new Event("x"));
		return String(count);
	})()`)
	if err != nil {
		t.Fatalf("RunString failed: %v", err)
	}
	if got := v.String(); got != "1" {
		t.Fatalf("capture removal should leave bubble listener intact, got %q", got)
	}
}

func TestEventStopImmediatePropagationSkipsLaterListenersOnSameTarget(t *testing.T) {
	js := newExpandedTestJS(t)
	defer js.Stop()

	v, err := js.Runtime.RunString(`(() => {
		const el = document.createElement("div");
		document.body.appendChild(el);
		let seen = 0;
		el.addEventListener("x", (e) => {
			seen += 1;
			e.stopImmediatePropagation();
		});
		el.addEventListener("x", () => { seen += 10; });
		el.dispatchEvent(new Event("x"));
		return String(seen);
	})()`)
	if err != nil {
		t.Fatalf("RunString failed: %v", err)
	}
	if got := v.String(); got != "1" {
		t.Fatalf("stopImmediatePropagation should block later target listeners, got %q", got)
	}
}

func TestEventStopPropagationInCapturePreventsTargetAndBubble(t *testing.T) {
	js := newExpandedTestJS(t)
	defer js.Stop()

	v, err := js.Runtime.RunString(`(() => {
		const root = document.createElement("div");
		const child = document.createElement("button");
		root.appendChild(child);
		document.body.appendChild(root);

		const seen = [];
		root.addEventListener("x", (e) => {
			seen.push("root-c");
			e.stopPropagation();
		}, true);
		child.addEventListener("x", () => seen.push("child"));
		root.addEventListener("x", () => seen.push("root-b"));

		child.dispatchEvent(new Event("x", { bubbles: true }));
		return seen.join("|");
	})()`)
	if err != nil {
		t.Fatalf("RunString failed: %v", err)
	}
	if got := v.String(); got != "root-c" {
		t.Fatalf("stopPropagation in capture should stop traversal after current listener, got %q", got)
	}
}

func TestEventStopPropagationAtTargetPreventsAncestorBubble(t *testing.T) {
	js := newExpandedTestJS(t)
	defer js.Stop()

	v, err := js.Runtime.RunString(`(() => {
		const root = document.createElement("div");
		const child = document.createElement("button");
		root.appendChild(child);
		document.body.appendChild(root);

		const seen = [];
		child.addEventListener("x", (e) => {
			seen.push("target");
			e.stopPropagation();
		});
		root.addEventListener("x", () => seen.push("root-b"));

		child.dispatchEvent(new Event("x", { bubbles: true }));
		return seen.join("|");
	})()`)
	if err != nil {
		t.Fatalf("RunString failed: %v", err)
	}
	if got := v.String(); got != "target" {
		t.Fatalf("stopPropagation at target should stop ancestor bubble, got %q", got)
	}
}

func TestEventComposedPathIncludesTargetAndAncestorsDuringDispatch(t *testing.T) {
	js := newExpandedTestJS(t)
	defer js.Stop()

	v, err := js.Runtime.RunString(`(() => {
		const root = document.createElement("div");
		const child = document.createElement("button");
		root.appendChild(child);
		document.body.appendChild(root);

		let shape = "";
		root.addEventListener("x", (e) => {
			const p = e.composedPath();
			shape = [
				String(p.length >= 2),
				String(p[0] === child),
				String(p[1] === root)
			].join("|");
		}, true);

		child.dispatchEvent(new Event("x", { bubbles: true }));
		return shape;
	})()`)
	if err != nil {
		t.Fatalf("RunString failed: %v", err)
	}
	if got := v.String(); got != "true|true|true" {
		t.Fatalf("unexpected composedPath shape: %q", got)
	}
}

func TestEventListenerDuplicateSuppressionByCaptureFlag(t *testing.T) {
	js := newExpandedTestJS(t)
	defer js.Stop()

	v, err := js.Runtime.RunString(`(() => {
		const el = document.createElement("div");
		document.body.appendChild(el);
		let seen = 0;
		function h() { seen += 1; }

		el.addEventListener("x", h, false);
		el.addEventListener("x", h, false); // duplicate: should be ignored
		el.dispatchEvent(new Event("x"));
		const first = seen;

		el.addEventListener("x", h, true); // different capture flag: distinct
		el.dispatchEvent(new Event("x"));
		const second = seen;

		return [first, second].join("|");
	})()`)
	if err != nil {
		t.Fatalf("RunString failed: %v", err)
	}
	if got := v.String(); got != "1|3" {
		t.Fatalf("unexpected duplicate/capture listener behavior: %q", got)
	}
}
