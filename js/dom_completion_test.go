package js

import (
	"strings"
	"testing"

	"github.com/psilva261/mycel/nodes"
	"github.com/psilva261/mycel/style"
	"golang.org/x/net/html"
)

func TestDocumentFragmentAPIs(t *testing.T) {
	h := `<html><body></body></html>`
	doc, _ := html.Parse(strings.NewReader(h))
	root := nodes.NewNodeTree(doc, style.Map{}, make(map[*html.Node]style.Map), nil)
	js, _, _, _ := Start(&advancedDomFetcher{}, root)

	// Test getElementById on DocumentFragment
	script := `
		const frag = document.createDocumentFragment();
		const div = document.createElement('div');
		div.id = 'test-id';
		frag.appendChild(div);
		const found = frag.getElementById('test-id');
		if (found !== div) {
			throw new Error('getElementById failed: expected ' + div + ', got ' + found);
		}
		
		const span = document.createElement('span');
		span.id = 'inner';
		div.appendChild(span);
		const foundInner = frag.getElementById('inner');
		if (foundInner !== span) {
			throw new Error('getElementById failed for nested node');
		}

		// Test querySelector/querySelectorAll
		const sel = frag.querySelector('#test-id');
		if (sel !== div) throw new Error('querySelector failed');
		
		const all = frag.querySelectorAll('div');
		if (all.length !== 1 || all[0] !== div) throw new Error('querySelectorAll failed');
		
		// Test ParentNode methods
		frag.append(document.createElement('p'));
		if (frag.children.length !== 2) throw new Error('append failed');
		if (frag.childElementCount !== 2) throw new Error('childElementCount failed');
	`
	_, err := js.Runtime.RunString(script)
	if err != nil {
		t.Fatalf("Script error: %v", err)
	}
}

func TestDocumentCreateMethods(t *testing.T) {
	h := `<!DOCTYPE html><html><body></body></html>`
	doc, _ := html.Parse(strings.NewReader(h))
	root := nodes.NewNodeTree(doc, style.Map{}, make(map[*html.Node]style.Map), nil)
	js, _, _, _ := Start(&advancedDomFetcher{}, root)

	script := `
		const pi = document.createProcessingInstruction('xml-stylesheet', 'href="mystyle.css"');
		if (pi.nodeType !== 7) throw new Error('createProcessingInstruction nodeType failed: ' + pi.nodeType);
		if (pi.target !== 'xml-stylesheet') throw new Error('target failed: ' + pi.target);
		
		const cdataOK = (() => {
			try {
				document.createCDATASection('some data');
				return false;
			} catch (e) {
				return e.name === 'NotSupportedError';
			}
		})();
		if (!cdataOK) throw new Error('createCDATASection should throw NotSupportedError for HTML documents');
		
		const walker = document.createTreeWalker(document, 0xFFFFFFFF);
		if (!walker || walker.root !== document) throw new Error('createTreeWalker failed');
		
		const iter = document.createNodeIterator(document, 0xFFFFFFFF);
		if (!iter || iter.root !== document) throw new Error('createNodeIterator failed');

		if (document.doctype === null) throw new Error('doctype failed');
	`
	_, err := js.Runtime.RunString(script)
	if err != nil {
		t.Fatalf("Script error: %v", err)
	}
}

func TestNodeNamespaceMethods(t *testing.T) {
	h := `<html><body></body></html>`
	doc, _ := html.Parse(strings.NewReader(h))
	root := nodes.NewNodeTree(doc, style.Map{}, make(map[*html.Node]style.Map), nil)
	js, _, _, _ := Start(&advancedDomFetcher{}, root)

	script := `
		const xmlns_ns = "http://www.w3.org/2000/xmlns/";
		const el = document.createElement('div');
		el.setAttributeNS(xmlns_ns, 'xmlns:p', 'http://example.com/ns');
		el.setAttributeNS(xmlns_ns, 'xmlns', 'http://example.com/default');
		
		if (el.lookupPrefix('http://example.com/ns') !== 'p') throw new Error('lookupPrefix failed: got ' + el.lookupPrefix('http://example.com/ns'));
		if (el.lookupNamespaceURI('p') !== 'http://example.com/ns') throw new Error('lookupNamespaceURI failed');
		if (el.isDefaultNamespace('http://example.com/default') !== true) throw new Error('isDefaultNamespace failed');
	`
	_, err := js.Runtime.RunString(script)
	if err != nil {
		t.Fatalf("Script error: %v", err)
	}
}

func TestTreeWalkerNextNode(t *testing.T) {
	h := `<html><body></body></html>`
	doc, _ := html.Parse(strings.NewReader(h))
	root := nodes.NewNodeTree(doc, style.Map{}, make(map[*html.Node]style.Map), nil)
	js, _, _, _ := Start(&advancedDomFetcher{}, root)

	script := `
		var div = document.createElement('div');
		div.id = 'a';
		div.appendChild(document.createTextNode("b"));

		var walker = document.createTreeWalker(div, 0xFFFFFFFF, null);
		var first = walker.nextNode();
		if (first === null) throw new Error('nextNode returned null');
		if (first === undefined) throw new Error('nextNode returned undefined');
		if (first.nodeValue !== 'b') throw new Error('nextNode returned wrong node: nodeValue=' + first.nodeValue + ' nodeType=' + first.nodeType);
		var second = walker.nextNode();
		if (second !== null) throw new Error('expected null after last node, got: ' + second);
	`
	_, err := js.Runtime.RunString(script)
	if err != nil {
		t.Fatalf("Script error: %v", err)
	}
}
func TestCharacterDataSurrogates(t *testing.T) {
	h := `<html><body></body></html>`
	doc, _ := html.Parse(strings.NewReader(h))
	root := nodes.NewNodeTree(doc, style.Map{}, make(map[*html.Node]style.Map), nil)
	js, _, _, _ := Start(&advancedDomFetcher{}, root)

	script := `
		const text = document.createTextNode("test");
		text.data = "🌠 test"; 
		if (text.length !== 7) throw new Error('length failed: ' + text.length);
		
		if (text.data !== "🌠 test") throw new Error('data failed: ' + text.data);
		if (text.data.charCodeAt(0) !== 0xD83C) throw new Error('data charCodeAt(0) failed');

		// Unpaired surrogate
		text.data = "\uD83C--";
		if (text.length !== 3) throw new Error('unpaired length failed: ' + text.length);
		if (text.data !== "\uD83C--") throw new Error('unpaired data failed: ' + text.data);
		if (text.data.charCodeAt(0) !== 0xD83C) throw new Error('unpaired charCodeAt(0) failed');
		
		const sub = text.substringData(0, 1);
		if (sub.length !== 1) throw new Error('substring length failed: ' + sub.length);
		if (sub.charCodeAt(0) !== 0xD83C) throw new Error('substring charCodeAt(0) failed: 0x' + sub.charCodeAt(0).toString(16));
	`
	_, err := js.Runtime.RunString(script)
	if err != nil {
		t.Fatalf("Script error: %v", err)
	}
}
