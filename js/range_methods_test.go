package js

import "testing"

func TestRangeSetStartEndValidationAndNormalization(t *testing.T) {
	js := newExpandedTestJS(t)
	defer js.Stop()

	v, err := js.Runtime.RunString(`(() => {
		const host = document.createElement("div");
		host.appendChild(document.createElement("a"));
		host.appendChild(document.createElement("b"));
		document.body.appendChild(host);

		const r = document.createRange();
		r.selectNodeContents(host); // [host,0]..[host,2]
		r.setStart(host, 2);        // start moves to end
		const a = [r.startOffset, r.endOffset].join(",");

		r.setEnd(host, 0);          // end before start => start collapses to end
		const b = [r.startOffset, r.endOffset].join(",");

		let c = "";
		try { r.setStart(host, 3); } catch (e) { c = e && e.name; }

		let d = "";
		try { r.setStart(document.doctype, 0); } catch (e) { d = e && e.name; }

		let e1 = "";
		try { r.setStartBefore(document.createElement("x")); } catch (e) { e1 = e && e.name; }

		return [a, b, c, d, e1].join("|");
	})()`)
	if err != nil {
		t.Fatalf("RunString failed: %v", err)
	}
	if got := v.String(); got != "2,2|0,0|IndexSizeError|TypeError|InvalidNodeTypeError" {
		t.Fatalf("unexpected range set*/validation behavior: %q", got)
	}
}

func TestRangeComparePointAndIsPointInRange(t *testing.T) {
	js := newExpandedTestJS(t)
	defer js.Stop()

	v, err := js.Runtime.RunString(`(() => {
		const host = document.createElement("div");
		host.appendChild(document.createElement("a"));
		host.appendChild(document.createElement("b"));
		document.body.appendChild(host);

		const r = document.createRange();
		r.setStart(host, 1);
		r.setEnd(host, 2);

		const cmpBefore = r.comparePoint(host, 0);
		const cmpInside = r.comparePoint(host, 1);
		const cmpAfter = r.comparePoint(host, 2);
		const in0 = r.isPointInRange(host, 0);
		const in1 = r.isPointInRange(host, 1);
		const in2 = r.isPointInRange(host, 2);

		const foreign = document.implementation.createHTMLDocument("x");
		let wrongDoc = "";
		try { r.comparePoint(foreign.documentElement, 0); } catch (e) { wrongDoc = e && e.name; }
		const foreignIn = r.isPointInRange(foreign.documentElement, 0);

		return [cmpBefore, cmpInside, cmpAfter, in0, in1, in2, wrongDoc, foreignIn].join("|");
	})()`)
	if err != nil {
		t.Fatalf("RunString failed: %v", err)
	}
	if got := v.String(); got != "-1|0|0|false|true|true|WrongDocumentError|false" {
		t.Fatalf("unexpected comparePoint/isPointInRange behavior: %q", got)
	}
}

func TestRangeIntersectsNodeAndCompareBoundaryPoints(t *testing.T) {
	js := newExpandedTestJS(t)
	defer js.Stop()

	v, err := js.Runtime.RunString(`(() => {
		const host = document.createElement("div");
		const a = document.createElement("a");
		const b = document.createElement("b");
		host.appendChild(a);
		host.appendChild(b);
		document.body.appendChild(host);

		const r1 = document.createRange();
		r1.setStart(host, 0);
		r1.setEnd(host, 1); // covers only first child slot

		const ia = r1.intersectsNode(a);
		const ib = r1.intersectsNode(b);

		const r2 = document.createRange();
		r2.setStart(host, 1);
		r2.setEnd(host, 2);

		const c0 = r1.compareBoundaryPoints(Range.START_TO_START, r2);
		const c1 = r1.compareBoundaryPoints(Range.START_TO_END, r2);
		const c2 = r1.compareBoundaryPoints(Range.END_TO_END, r2);
		const c3 = r1.compareBoundaryPoints(Range.END_TO_START, r2);

		let ns = "";
		try { r1.compareBoundaryPoints(9, r2); } catch (e) { ns = e && e.name; }

		return [ia, ib, c0, c1, c2, c3, ns].join("|");
	})()`)
	if err != nil {
		t.Fatalf("RunString failed: %v", err)
	}
	if got := v.String(); got != "true|false|-1|0|-1|-1|NotSupportedError" {
		t.Fatalf("unexpected intersectsNode/compareBoundaryPoints behavior: %q", got)
	}
}

func TestRangeComparePointCDataUsesCharacterLength(t *testing.T) {
	js := newExpandedTestJS(t)
	defer js.Stop()

	v, err := js.Runtime.RunString(`(() => {
		const doc = new DOMParser().parseFromString("<root><![CDATA[1234]]></root>", "application/xml");
		const cdata = doc.documentElement.firstChild;
		const r = doc.createRange();
		r.selectNodeContents(doc.documentElement);
		try {
			return String(r.comparePoint(cdata, 2));
		} catch (e) {
			return "ERR:" + (e && e.name);
		}
	})()`)
	if err != nil {
		t.Fatalf("RunString failed: %v", err)
	}
	if got := v.String(); got != "0" {
		t.Fatalf("comparePoint should accept valid CDATA offset, got %q", got)
	}
}
