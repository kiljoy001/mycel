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

func TestDOMParserXMLParserErrorContentTypePreservedForAllMimes(t *testing.T) {
	js := newExpandedTestJS(t)
	defer js.Stop()

	v, err := js.Runtime.RunString(`(() => {
		const mimes = ["text/xml", "application/xml", "application/xhtml+xml", "image/svg+xml"];
		return mimes.map((m) => {
			const doc = new DOMParser().parseFromString('<span x:test="testing">1</span>', m);
			const ok = doc.contentType === m && doc.documentElement && doc.documentElement.localName === "parsererror";
			return String(ok);
		}).join("|");
	})()`)
	if err != nil {
		t.Fatalf("RunString failed: %v", err)
	}
	if got := v.String(); got != "true|true|true|true" {
		t.Fatalf("unexpected parsererror/contentType behavior: %q", got)
	}
}

func TestDOMParserXMLDoctypePublicWithoutSystemIDReturnsParserError(t *testing.T) {
	js := newExpandedTestJS(t)
	defer js.Stop()

	v, err := js.Runtime.RunString(`(() => {
		const xml = '<!DOCTYPE html PUBLIC "-//W3C//DTD XHTML 1.0 Strict//EN"><html><body/></html>';
		const doc = new DOMParser().parseFromString(xml, "application/xhtml+xml");
		return [doc.contentType, doc.documentElement ? doc.documentElement.localName : ""].join("|");
	})()`)
	if err != nil {
		t.Fatalf("RunString failed: %v", err)
	}
	if got := v.String(); got != "application/xhtml+xml|parsererror" {
		t.Fatalf("expected parsererror for missing PUBLIC system id, got %q", got)
	}
}

func TestDOMParserXMLDoctypeWithSystemIDParsesSuccessfully(t *testing.T) {
	js := newExpandedTestJS(t)
	defer js.Stop()

	v, err := js.Runtime.RunString(`(() => {
		const xml = '<!DOCTYPE html PUBLIC "-//W3C//DTD XHTML 1.0 Strict//EN" "x"><html><body><p id="ok"/></body></html>';
		const doc = new DOMParser().parseFromString(xml, "application/xhtml+xml");
		return [
			String(doc.getElementById("ok") !== null),
			doc.documentElement ? doc.documentElement.localName : ""
		].join("|");
	})()`)
	if err != nil {
		t.Fatalf("RunString failed: %v", err)
	}
	if got := v.String(); got != "true|html" {
		t.Fatalf("unexpected doctype parsing result: %q", got)
	}
}

func TestDOMParserSecondaryDocumentsDoNotLeakGlobalIDs(t *testing.T) {
	js := newExpandedTestJS(t)
	defer js.Stop()

	v, err := js.Runtime.RunString(`(() => {
		delete globalThis.__domparser_leak_html;
		delete globalThis.__domparser_leak_xml;
		const hdoc = new DOMParser().parseFromString("<div id='__domparser_leak_html'></div>", "text/html");
		const xdoc = new DOMParser().parseFromString("<root id='__domparser_leak_xml'/>", "application/xml");
		return [
			typeof globalThis.__domparser_leak_html,
			typeof globalThis.__domparser_leak_xml,
			String(hdoc.getElementById("__domparser_leak_html") !== null),
			String(xdoc.documentElement && xdoc.documentElement.getAttribute("id") === "__domparser_leak_xml")
		].join("|");
	})()`)
	if err != nil {
		t.Fatalf("RunString failed: %v", err)
	}
	if got := v.String(); got != "undefined|undefined|true|true" {
		t.Fatalf("secondary doc leaked globals or missing ids: %q", got)
	}
}

func TestDOMParserXMLKeepsQualifiedNameAndNamespace(t *testing.T) {
	js := newExpandedTestJS(t)
	defer js.Stop()

	v, err := js.Runtime.RunString(`(() => {
		const doc = new DOMParser().parseFromString('<x:root xmlns:x="urn:test"><x:item/></x:root>', "application/xml");
		const root = doc.documentElement;
		const item = root ? root.firstElementChild : null;
		return [
			root ? root.nodeName : "",
			root ? root.localName : "",
			root ? root.prefix : "",
			root ? root.namespaceURI : "",
			item ? item.prefix : "",
			item ? item.namespaceURI : ""
		].join("|");
	})()`)
	if err != nil {
		t.Fatalf("RunString failed: %v", err)
	}
	if got := v.String(); got != "x:root|root|x|urn:test|x|urn:test" {
		t.Fatalf("unexpected namespace/prefix behavior: %q", got)
	}
}

func TestDOMParserSetsReadyStateAndNullLocationOnSecondaryDocs(t *testing.T) {
	js := newExpandedTestJS(t)
	defer js.Stop()

	v, err := js.Runtime.RunString(`(() => {
		const hdoc = new DOMParser().parseFromString("<p>h</p>", "text/html");
		const xdoc = new DOMParser().parseFromString("<root/>", "application/xml");
		return [
			hdoc.readyState,
			String(hdoc.location === null),
			xdoc.readyState,
			String(xdoc.location === null)
		].join("|");
	})()`)
	if err != nil {
		t.Fatalf("RunString failed: %v", err)
	}
	if got := v.String(); got != "complete|true|complete|true" {
		t.Fatalf("unexpected secondary doc metadata: %q", got)
	}
}

func TestDOMParserAcceptsCaseInsensitiveMimeTypes(t *testing.T) {
	js := newExpandedTestJS(t)
	defer js.Stop()

	v, err := js.Runtime.RunString(`(() => {
		const h = new DOMParser().parseFromString("<div id='x'>ok</div>", "TEXT/HTML");
		const x = new DOMParser().parseFromString("<root/>", "APPLICATION/XML");
		return [
			h.contentType,
			h.getElementById("x") !== null,
			x.contentType,
			x.documentElement ? x.documentElement.nodeName : ""
		].join("|");
	})()`)
	if err != nil {
		t.Fatalf("RunString failed: %v", err)
	}
	if got := v.String(); got != "text/html|true|application/xml|root" {
		t.Fatalf("unexpected case-insensitive mime behavior: %q", got)
	}
}

func TestDOMParserHTMLCompatModeDependsOnDoctype(t *testing.T) {
	js := newExpandedTestJS(t)
	defer js.Stop()

	v, err := js.Runtime.RunString(`(() => {
		const quirks = new DOMParser().parseFromString("<p>x</p>", "text/html");
		const std = new DOMParser().parseFromString("<!DOCTYPE html><p>x</p>", "text/html");
		return [quirks.compatMode, std.compatMode].join("|");
	})()`)
	if err != nil {
		t.Fatalf("RunString failed: %v", err)
	}
	if got := v.String(); got != "BackCompat|CSS1Compat" {
		t.Fatalf("unexpected compatMode behavior: %q", got)
	}
}

func TestDOMParserHTMLDoesNotExecuteScripts(t *testing.T) {
	js := newExpandedTestJS(t)
	defer js.Stop()

	v, err := js.Runtime.RunString(`(() => {
		window.__domparser_script_ran = 0;
		const d = new DOMParser().parseFromString("<script>window.__domparser_script_ran = 1<\/script>", "text/html");
		return [
			window.__domparser_script_ran,
			String(d.querySelector("script") !== null)
		].join("|");
	})()`)
	if err != nil {
		t.Fatalf("RunString failed: %v", err)
	}
	if got := v.String(); got != "0|true" {
		t.Fatalf("DOMParser HTML should be inert for scripts, got %q", got)
	}
}

func TestDOMParserXMLUndeclaredPrefixReturnsParserError(t *testing.T) {
	js := newExpandedTestJS(t)
	defer js.Stop()

	v, err := js.Runtime.RunString(`(() => {
		const doc = new DOMParser().parseFromString('<root x:id="1"/>', "application/xml");
		return [
			doc.contentType,
			doc.documentElement ? doc.documentElement.localName : "",
			String(doc.documentElement && doc.documentElement.namespaceURI === "http://www.mozilla.org/newlayout/xml/parsererror.xml")
		].join("|");
	})()`)
	if err != nil {
		t.Fatalf("RunString failed: %v", err)
	}
	if got := v.String(); got != "application/xml|parsererror|true" {
		t.Fatalf("unexpected undeclared-prefix behavior: %q", got)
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

func TestRangeCreateContextualFragmentRequiresArgument(t *testing.T) {
	js := newExpandedTestJS(t)
	defer js.Stop()

	v, err := js.Runtime.RunString(`(() => {
		try {
			document.createRange().createContextualFragment();
			return "no-error";
		} catch (e) {
			return e && e.name;
		}
	})()`)
	if err != nil {
		t.Fatalf("RunString failed: %v", err)
	}
	if got := v.String(); got != "TypeError" {
		t.Fatalf("expected TypeError for missing argument, got %q", got)
	}
}

func TestRangeCreateContextualFragmentInvalidXMLThrowsSyntaxError(t *testing.T) {
	js := newExpandedTestJS(t)
	defer js.Stop()

	v, err := js.Runtime.RunString(`(() => {
		const doc = new DOMParser().parseFromString("<Root/>", "application/xml");
		const r = doc.createRange();
		r.setStart(doc.documentElement, 0);
		try {
			r.createContextualFragment("<A>");
			return "no-error";
		} catch (e) {
			return e && e.name;
		}
	})()`)
	if err != nil {
		t.Fatalf("RunString failed: %v", err)
	}
	if got := v.String(); got != "SyntaxError" {
		t.Fatalf("expected SyntaxError for malformed XML fragment, got %q", got)
	}
}

func TestRangeSelectNodeContentsTextUsesCharacterLength(t *testing.T) {
	js := newExpandedTestJS(t)
	defer js.Stop()

	v, err := js.Runtime.RunString(`(() => {
		const t = document.createTextNode("abcd");
		document.body.appendChild(t);
		const r = document.createRange();
		r.selectNodeContents(t);
		return [r.startOffset, r.endOffset].join("|");
	})()`)
	if err != nil {
		t.Fatalf("RunString failed: %v", err)
	}
	if got := v.String(); got != "0|4" {
		t.Fatalf("text selectNodeContents should use character length, got %q", got)
	}
}

func TestRangeSelectNodeContentsElementUsesChildCount(t *testing.T) {
	js := newExpandedTestJS(t)
	defer js.Stop()

	v, err := js.Runtime.RunString(`(() => {
		const d = document.createElement("div");
		d.appendChild(document.createElement("a"));
		d.appendChild(document.createElement("b"));
		document.body.appendChild(d);
		const r = document.createRange();
		r.selectNodeContents(d);
		return [r.startOffset, r.endOffset].join("|");
	})()`)
	if err != nil {
		t.Fatalf("RunString failed: %v", err)
	}
	if got := v.String(); got != "0|2" {
		t.Fatalf("element selectNodeContents should use child count, got %q", got)
	}
}
