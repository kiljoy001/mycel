package js

import "testing"

func TestNodeCompareDocumentPositionArgumentValidation(t *testing.T) {
	js := newExpandedTestJS(t)
	defer js.Stop()

	v, err := js.Runtime.RunString(`(() => {
		const d = document.createElement("div");
		const out = [];
		try {
			d.compareDocumentPosition();
			out.push("no-arg:no-error");
		} catch (e) {
			out.push("no-arg:" + (e && e.name));
		}
		try {
			d.compareDocumentPosition(null);
			out.push("null:no-error");
		} catch (e) {
			out.push("null:" + (e && e.name));
		}
		try {
			d.compareDocumentPosition(9);
			out.push("number:no-error");
		} catch (e) {
			out.push("number:" + (e && e.name));
		}
		return out.join("|");
	})()`)
	if err != nil {
		t.Fatalf("RunString failed: %v", err)
	}
	if got := v.String(); got != "no-arg:TypeError|null:TypeError|number:TypeError" {
		t.Fatalf("unexpected compareDocumentPosition validation behavior: %q", got)
	}
}

func TestNodeCompareDocumentPositionInvalidThisThrowsTypeError(t *testing.T) {
	js := newExpandedTestJS(t)
	defer js.Stop()

	v, err := js.Runtime.RunString(`(() => {
		try {
			return String(Node.prototype.compareDocumentPosition.call({}, document));
		} catch (e) {
			return e && e.name;
		}
	})()`)
	if err != nil {
		t.Fatalf("RunString failed: %v", err)
	}
	if got := v.String(); got != "TypeError" {
		t.Fatalf("expected TypeError for invalid this on compareDocumentPosition, got %q", got)
	}
}

func TestNodeCompareDocumentPositionTreeRelations(t *testing.T) {
	js := newExpandedTestJS(t)
	defer js.Stop()

	v, err := js.Runtime.RunString(`(() => {
		const parent = document.createElement("div");
		const a = document.createElement("span");
		const b = document.createElement("span");
		parent.appendChild(a);
		parent.appendChild(b);
		document.body.appendChild(parent);

		const ab = a.compareDocumentPosition(b);
		const ba = b.compareDocumentPosition(a);
		const pa = parent.compareDocumentPosition(a);
		const ap = a.compareDocumentPosition(parent);

		const ok = (
			(ab & Node.DOCUMENT_POSITION_FOLLOWING) !== 0 &&
			(ba & Node.DOCUMENT_POSITION_PRECEDING) !== 0 &&
			(pa & Node.DOCUMENT_POSITION_CONTAINED_BY) !== 0 &&
			(pa & Node.DOCUMENT_POSITION_FOLLOWING) !== 0 &&
			(ap & Node.DOCUMENT_POSITION_CONTAINS) !== 0 &&
			(ap & Node.DOCUMENT_POSITION_PRECEDING) !== 0
		);
		return String(ok);
	})()`)
	if err != nil {
		t.Fatalf("RunString failed: %v", err)
	}
	if got := v.String(); got != "true" {
		t.Fatalf("unexpected tree relation compareDocumentPosition result: %q", got)
	}
}

func TestNodeCompareDocumentPositionDisconnectedDocuments(t *testing.T) {
	js := newExpandedTestJS(t)
	defer js.Stop()

	v, err := js.Runtime.RunString(`(() => {
		const d1 = document.implementation.createHTMLDocument("a");
		const d2 = document.implementation.createHTMLDocument("b");
		const n1 = d1.documentElement;
		const n2 = d2.documentElement;

		const p12 = n1.compareDocumentPosition(n2);
		const p21 = n2.compareDocumentPosition(n1);

		const flagsNeeded = Node.DOCUMENT_POSITION_DISCONNECTED | Node.DOCUMENT_POSITION_IMPLEMENTATION_SPECIFIC;
		const haveBase = (p12 & flagsNeeded) === flagsNeeded && (p21 & flagsNeeded) === flagsNeeded;

		const p12Dir = (p12 & Node.DOCUMENT_POSITION_PRECEDING) !== 0 || (p12 & Node.DOCUMENT_POSITION_FOLLOWING) !== 0;
		const p21Dir = (p21 & Node.DOCUMENT_POSITION_PRECEDING) !== 0 || (p21 & Node.DOCUMENT_POSITION_FOLLOWING) !== 0;

		return String(haveBase && p12Dir && p21Dir);
	})()`)
	if err != nil {
		t.Fatalf("RunString failed: %v", err)
	}
	if got := v.String(); got != "true" {
		t.Fatalf("unexpected disconnected compareDocumentPosition result: %q", got)
	}
}
