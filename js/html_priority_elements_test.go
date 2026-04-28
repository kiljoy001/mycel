package js

import "testing"

func TestHTMLLinkElementHrefAndRelProperties(t *testing.T) {
	js := newExpandedTestJS(t)

	val, err := js.Runtime.RunString(`
		(function() {
			let link = document.createElement('link');
			link.href = 'https://example.com/assets/site.css';
			link.rel = 'stylesheet';
			return [
				link.href === 'https://example.com/assets/site.css',
				link.rel === 'stylesheet',
				link.getAttribute('rel') === 'stylesheet'
			].join(',');
		})()
	`)
	if err != nil {
		t.Fatalf("RunString error: %v", err)
	}
	if val.String() != "true,true,true" {
		t.Fatalf("unexpected result: %v", val.String())
	}
}

func TestHTMLScriptElementSrcAsyncDeferProperties(t *testing.T) {
	js := newExpandedTestJS(t)

	val, err := js.Runtime.RunString(`
		(function() {
			let s = document.createElement('script');
			let defaultsOk = (s.async === false) && (s.defer === false);
			s.src = 'https://cdn.example.com/app.js';
			s.async = true;
			s.defer = true;
			let setOk =
				s.src === 'https://cdn.example.com/app.js' &&
				s.async === true &&
				s.defer === true &&
				s.getAttribute('async') !== null &&
				s.getAttribute('defer') !== null;
			s.async = false;
			s.defer = false;
			let clearOk = s.getAttribute('async') === null && s.getAttribute('defer') === null;
			return [defaultsOk, setOk, clearOk].join(',');
		})()
	`)
	if err != nil {
		t.Fatalf("RunString error: %v", err)
	}
	if val.String() != "true,true,true" {
		t.Fatalf("unexpected result: %v", val.String())
	}
}

func TestHTMLCanvasElementGetContext(t *testing.T) {
	js := newExpandedTestJS(t)

	val, err := js.Runtime.RunString(`
		(function() {
			let canvas = document.createElement('canvas');
			let c1 = canvas.getContext('2d');
			let c2 = canvas.getContext('2d');
			let webgl = canvas.getContext('webgl');
			return [
				typeof canvas.getContext === 'function',
				c1 !== null,
				c1 === c2,
				c1.canvas === canvas,
				webgl === null
			].join(',');
		})()
	`)
	if err != nil {
		t.Fatalf("RunString error: %v", err)
	}
	if val.String() != "true,true,true,true,true" {
		t.Fatalf("unexpected result: %v", val.String())
	}
}

func TestHTMLIFrameElementContentWindow(t *testing.T) {
	js := newExpandedTestJS(t)

	val, err := js.Runtime.RunString(`
		(function() {
			let iframe = document.createElement('iframe');
			iframe.src = 'https://example.com/frame';
			let w1 = iframe.contentWindow;
			let w2 = iframe.contentWindow;
			let initialHref = w1.location.href;
			w1.location.href = 'https://example.org/next';
			return [
				w1 !== null,
				w1 === w2,
				w1.window === w1,
				w1.parent === window,
				initialHref === 'https://example.com/frame',
				iframe.getAttribute('src') === 'https://example.org/next',
				iframe.contentDocument === document
			].join(',');
		})()
	`)
	if err != nil {
		t.Fatalf("RunString error: %v", err)
	}
	if val.String() != "true,true,true,true,true,true,true" {
		t.Fatalf("unexpected result: %v", val.String())
	}
}

func TestHTMLTemplateElementContent(t *testing.T) {
	js := newExpandedTestJS(t)

	val, err := js.Runtime.RunString(`
		(function() {
			let tpl = document.createElement('template');
			tpl.innerHTML = '<span id="inside">ok</span>';
			let c1 = tpl.content;
			let c2 = tpl.content;
			return [
				c1 !== null,
				c1 === c2,
				c1.nodeType === 11,
				c1.firstChild !== null,
				c1.firstChild.tagName.toLowerCase() === 'span',
				c1.querySelector('#inside').textContent === 'ok'
			].join(',');
		})()
	`)
	if err != nil {
		t.Fatalf("RunString error: %v", err)
	}
	if val.String() != "true,true,true,true,true,true" {
		t.Fatalf("unexpected result: %v", val.String())
	}
}
