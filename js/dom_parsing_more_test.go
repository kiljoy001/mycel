package js

import "testing"

func TestDOMParserInvalidMIMEType(t *testing.T) {
	js := newExpandedTestJS(t)
	defer js.Stop()

	v, err := js.Runtime.RunString(`(() => {
		try {
			new DOMParser().parseFromString("<root/>", "application/not-real");
			return "no-error";
		} catch (e) {
			return e && e.name;
		}
	})()`)
	if err != nil {
		t.Fatalf("RunString failed: %v", err)
	}
	if got := v.String(); got != "TypeError" {
		t.Fatalf("expected TypeError for invalid mime, got %q", got)
	}
}

func TestDOMParserXMLMimeKeepsContentTypeAndAllowsQueries(t *testing.T) {
	js := newExpandedTestJS(t)
	defer js.Stop()

	v, err := js.Runtime.RunString(`(() => {
		const doc = new DOMParser().parseFromString("<root><item>A</item></root>", "text/xml");
		const item = doc.querySelector("item");
		return [doc.contentType, doc.characterSet, item ? item.textContent : ""].join("|");
	})()`)
	if err != nil {
		t.Fatalf("RunString failed: %v", err)
	}
	if got := v.String(); got != "text/xml|UTF-8|A" {
		t.Fatalf("unexpected xml parse behavior: %q", got)
	}
}

func TestDOMParserXMLDocumentElementIsXMLRoot(t *testing.T) {
	js := newExpandedTestJS(t)
	defer js.Stop()

	v, err := js.Runtime.RunString(`(() => {
		const doc = new DOMParser().parseFromString("<root><x/></root>", "application/xml");
		return doc.documentElement ? doc.documentElement.nodeName : "";
	})()`)
	if err != nil {
		t.Fatalf("RunString failed: %v", err)
	}
	if got := v.String(); got != "root" {
		t.Fatalf("expected XML root documentElement, got %q", got)
	}
}

func TestDOMParserXMLDocumentIsNotXMLDocumentInterface(t *testing.T) {
	js := newExpandedTestJS(t)
	defer js.Stop()

	v, err := js.Runtime.RunString(`(() => {
		const doc = new DOMParser().parseFromString("<root/>", "application/xml");
		return String(doc instanceof XMLDocument);
	})()`)
	if err != nil {
		t.Fatalf("RunString failed: %v", err)
	}
	if got := v.String(); got != "false" {
		t.Fatalf("expected XMLDocument interface check to be false, got %q", got)
	}
}

func TestDOMParserXMLSyntaxErrorReturnsParserErrorDoc(t *testing.T) {
	js := newExpandedTestJS(t)
	defer js.Stop()

	v, err := js.Runtime.RunString(`(() => {
		const doc = new DOMParser().parseFromString("<root><a></root>", "application/xml");
		return [
			doc.contentType,
			doc.documentElement ? doc.documentElement.nodeName : "",
			String(doc.getElementsByTagName("parsererror").length > 0)
		].join("|");
	})()`)
	if err != nil {
		t.Fatalf("RunString failed: %v", err)
	}
	if got := v.String(); got != "application/xml|parsererror|true" {
		t.Fatalf("unexpected parsererror shape: %q", got)
	}
}

func TestDOMParserXMLDoctypeInternalSubsetPreservesDocumentType(t *testing.T) {
	js := newExpandedTestJS(t)
	defer js.Stop()

	v, err := js.Runtime.RunString(`(() => {
		const xml = '<!DOCTYPE foo [ <!ENTITY x "y"> ]><foo>&x;</foo>';
		const doc = new DOMParser().parseFromString(xml, "text/xml");
		return [
			doc.doctype ? doc.doctype.name : "",
			doc.doctype ? doc.doctype.publicId : "",
			doc.doctype ? doc.doctype.systemId : "",
			new XMLSerializer().serializeToString(doc.documentElement),
			new XMLSerializer().serializeToString(doc.doctype)
		].join("|");
	})()`)
	if err != nil {
		t.Fatalf("RunString failed: %v", err)
	}
	if got := v.String(); got != "foo|||<foo>y</foo>|<!DOCTYPE foo>" {
		t.Fatalf("unexpected doctype/internal-subset behavior: %q", got)
	}
}

func TestXMLSerializerRoundTripAfterDOMParserMutation(t *testing.T) {
	js := newExpandedTestJS(t)
	defer js.Stop()

	v, err := js.Runtime.RunString(`(() => {
		const doc = new DOMParser().parseFromString("<root><item>A</item></root>", "application/xml");
		const b = doc.createElement("item");
		b.textContent = "B";
		doc.querySelector("root").appendChild(b);
		return new XMLSerializer().serializeToString(doc.querySelector("root"));
	})()`)
	if err != nil {
		t.Fatalf("RunString failed: %v", err)
	}
	got := v.String()
	if got != "<root><item>A</item><item>B</item></root>" {
		t.Fatalf("unexpected xml output: %q", got)
	}
}

func TestDOMParserStyleSheetIntegration(t *testing.T) {
	js := newExpandedTestJS(t)
	defer js.Stop()

	v, err := js.Runtime.RunString(`(() => {
		const doc = new DOMParser().parseFromString(
			"<html><head><style></style></head><body><div id='x'></div></body></html>",
			"text/html"
		);
		const st = doc.querySelector("style");
		st.sheet.insertRule("#x { color: red; }", 0);
		return [
			st.sheet.cssRules.length,
			st.sheet.cssRules[0].cssText
		].join("|");
	})()`)
	if err != nil {
		t.Fatalf("RunString failed: %v", err)
	}
	if got := v.String(); got != "1|#x { color: red; }" {
		t.Fatalf("unexpected stylesheet integration output: %q", got)
	}
}

func TestDOMParserHTMLSetsDocumentMetadata(t *testing.T) {
	js := newExpandedTestJS(t)
	defer js.Stop()

	v, err := js.Runtime.RunString(`(() => {
		const doc = new DOMParser().parseFromString("<title>T</title><p>Hello</p>", "text/html");
		return [
			doc.contentType,
			doc.characterSet,
			doc.inputEncoding,
			doc.documentElement ? doc.documentElement.tagName.toLowerCase() : "",
			doc.body ? doc.body.textContent.trim() : ""
		].join("|");
	})()`)
	if err != nil {
		t.Fatalf("RunString failed: %v", err)
	}
	if got := v.String(); got != "text/html|UTF-8|UTF-8|html|Hello" {
		t.Fatalf("unexpected HTML DOMParser metadata: %q", got)
	}
}

func TestRangeCreateContextualFragmentUsesStartContainerContext(t *testing.T) {
	js := newExpandedTestJS(t)
	defer js.Stop()

	v, err := js.Runtime.RunString(`(() => {
		const table = document.createElement("table");
		document.body.appendChild(table);
		const r = document.createRange();
		r.selectNodeContents(table);
		const frag = r.createContextualFragment("<tr><td>x</td></tr>");
		const first = frag.firstChild ? frag.firstChild.nodeName.toLowerCase() : "";
		const nested = frag.firstChild && frag.firstChild.firstChild ? frag.firstChild.firstChild.nodeName.toLowerCase() : "";
		return [first, nested].join("|");
	})()`)
	if err != nil {
		t.Fatalf("RunString failed: %v", err)
	}
	if got := v.String(); got != "tbody|tr" {
		t.Fatalf("contextual fragment did not use table context: %q", got)
	}
}

func TestRangeCreateContextualFragmentXMLPreservesCase(t *testing.T) {
	js := newExpandedTestJS(t)
	defer js.Stop()

	v, err := js.Runtime.RunString(`(() => {
		const doc = new DOMParser().parseFromString("<Root></Root>", "application/xml");
		const r = doc.createRange();
		r.setStart(doc.documentElement, 0);
		const frag = r.createContextualFragment("<Item>A</Item>");
		return frag.firstChild ? frag.firstChild.nodeName : "null";
	})()`)
	if err != nil {
		t.Fatalf("RunString failed: %v", err)
	}
	if got := v.String(); got != "Item" {
		t.Fatalf("expected XML fragment to preserve case 'Item', got %q", got)
	}
}
