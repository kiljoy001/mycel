package js

import (
	"testing"
)

func TestHTMLInputElementProperties(t *testing.T) {
	js := newExpandedTestJS(t)

	js.Runtime.RunString("let input = document.createElement('input');")

	// Test default value/type
	val, _ := js.Runtime.RunString("input.value")
	if val.String() != "" {
		t.Errorf("expected empty string, got %v", val.String())
	}
	val, _ = js.Runtime.RunString("input.type")
	if val.String() != "text" {
		t.Errorf("expected text, got %v", val.String())
	}

	// Test setting value/type
	js.Runtime.RunString("input.value = 'hello'; input.type = 'checkbox'; input.checked = true;")
	val, _ = js.Runtime.RunString("input.value")
	if val.String() != "hello" {
		t.Errorf("expected hello, got %v", val.String())
	}
	val, _ = js.Runtime.RunString("input.type")
	if val.String() != "checkbox" {
		t.Errorf("expected checkbox, got %v", val.String())
	}
	val, _ = js.Runtime.RunString("input.checked")
	if !val.ToBoolean() {
		t.Errorf("expected true, got %v", val.ToBoolean())
	}
}

func TestHTMLSelectElementProperties(t *testing.T) {
	js := newExpandedTestJS(t)

	js.Runtime.RunString(`
		let select = document.createElement('select');
		let opt1 = document.createElement('option');
		opt1.value = 'v1';
		opt1.text = 't1';
		let opt2 = document.createElement('option');
		opt2.value = 'v2';
		opt2.text = 't2';
		select.appendChild(opt1);
		select.appendChild(opt2);
	`)

	val, _ := js.Runtime.RunString("select.options.length")
	if val.ToInteger() != 2 {
		t.Errorf("expected length 2, got %v", val.ToInteger())
	}

	val, _ = js.Runtime.RunString("select.value")
	if val.String() != "v1" { // First option should be default
		t.Errorf("expected v1, got %v", val.String())
	}

	js.Runtime.RunString("select.value = 'v2';")
	val, _ = js.Runtime.RunString("opt2.selected")
	if !val.ToBoolean() {
		t.Errorf("expected opt2 selected")
	}
}

func TestHTMLTableElementProperties(t *testing.T) {
	js := newExpandedTestJS(t)

	if _, err := js.Runtime.RunString(`
		let table = document.createElement('table');
		let row1 = table.insertRow(0);
		let cell1 = row1.insertCell(0);
		cell1.innerText = 'c1';
		let cell2 = row1.insertCell(1);
		cell2.innerText = 'c2';
	`); err != nil {
		t.Fatalf("table setup failed: %v", err)
	}

	val, verr := js.Runtime.RunString("table.rows.length")
	if verr != nil {
		t.Fatalf("rows.length: %v", verr)
	}
	if val.ToInteger() != 1 {
		t.Errorf("expected 1 row, got %v", val.ToInteger())
	}

	val, verr = js.Runtime.RunString("row1.cells.length")
	if verr != nil {
		t.Fatalf("cells.length: %v", verr)
	}
	if val.ToInteger() != 2 {
		t.Errorf("expected 2 cells, got %v", val.ToInteger())
	}

	if _, err := js.Runtime.RunString("table.deleteRow(0);"); err != nil {
		t.Fatalf("deleteRow: %v", err)
	}
	val, verr = js.Runtime.RunString("table.rows.length")
	if verr != nil {
		t.Fatalf("rows.length after delete: %v", verr)
	}
	if val.ToInteger() != 0 {
		t.Errorf("expected 0 rows after delete")
	}
}

func TestHTMLTextAreaElementProperties(t *testing.T) {
	js := newExpandedTestJS(t)

	js.Runtime.RunString("let textarea = document.createElement('textarea');")

	val, _ := js.Runtime.RunString("textarea.value")
	if val.String() != "" {
		t.Errorf("expected empty string, got %v", val.String())
	}
	val, _ = js.Runtime.RunString("textarea.disabled")
	if val.ToBoolean() {
		t.Errorf("expected disabled=false, got true")
	}

	js.Runtime.RunString("textarea.name = 'bio'; textarea.value = 'hello'; textarea.disabled = true;")
	val, _ = js.Runtime.RunString("textarea.name")
	if val.String() != "bio" {
		t.Errorf("expected name=bio, got %v", val.String())
	}
	val, _ = js.Runtime.RunString("textarea.value")
	if val.String() != "hello" {
		t.Errorf("expected value=hello, got %v", val.String())
	}
	val, _ = js.Runtime.RunString("textarea.disabled")
	if !val.ToBoolean() {
		t.Errorf("expected disabled=true, got false")
	}
}

func TestHTMLButtonElementProperties(t *testing.T) {
	js := newExpandedTestJS(t)

	js.Runtime.RunString("let button = document.createElement('button');")

	val, _ := js.Runtime.RunString("button.type")
	if val.String() != "submit" {
		t.Errorf("expected default type=submit, got %v", val.String())
	}
	val, _ = js.Runtime.RunString("button.value")
	if val.String() != "" {
		t.Errorf("expected empty value, got %v", val.String())
	}

	js.Runtime.RunString("button.type = 'button'; button.name = 'action'; button.value = 'go'; button.disabled = true;")
	val, _ = js.Runtime.RunString("button.type")
	if val.String() != "button" {
		t.Errorf("expected type=button, got %v", val.String())
	}
	val, _ = js.Runtime.RunString("button.name")
	if val.String() != "action" {
		t.Errorf("expected name=action, got %v", val.String())
	}
	val, _ = js.Runtime.RunString("button.value")
	if val.String() != "go" {
		t.Errorf("expected value=go, got %v", val.String())
	}
	val, _ = js.Runtime.RunString("button.disabled")
	if !val.ToBoolean() {
		t.Errorf("expected disabled=true, got false")
	}
}

func TestHTMLOptionElementProperties(t *testing.T) {
	js := newExpandedTestJS(t)

	js.Runtime.RunString("let option = document.createElement('option');")
	js.Runtime.RunString("option.text = 'Display'; option.value = 'v1'; option.selected = true;")

	val, _ := js.Runtime.RunString("option.text")
	if val.String() != "Display" {
		t.Errorf("expected text=Display, got %v", val.String())
	}
	val, _ = js.Runtime.RunString("option.value")
	if val.String() != "v1" {
		t.Errorf("expected value=v1, got %v", val.String())
	}
	val, _ = js.Runtime.RunString("option.selected")
	if !val.ToBoolean() {
		t.Errorf("expected selected=true, got false")
	}
}

func TestHTMLOptionElementValueFallsBackToText(t *testing.T) {
	js := newExpandedTestJS(t)

	js.Runtime.RunString("let option = document.createElement('option'); option.text = 'Display';")
	val, _ := js.Runtime.RunString("option.value")
	if val.String() != "Display" {
		t.Errorf("expected value fallback to text 'Display', got %v", val.String())
	}
}

func TestHTMLSelectValueFallsBackToOptionText(t *testing.T) {
	js := newExpandedTestJS(t)

	js.Runtime.RunString(`
		let select = document.createElement('select');
		let option = document.createElement('option');
		option.text = 'Display';
		select.appendChild(option);
	`)

	val, _ := js.Runtime.RunString("select.value")
	if val.String() != "Display" {
		t.Errorf("expected select.value fallback to option text 'Display', got %v", val.String())
	}
}

func TestHTMLTableDeleteRowMinusOneDeletesLast(t *testing.T) {
	js := newExpandedTestJS(t)

	val, _ := js.Runtime.RunString(`
		(function() {
			var table = document.createElement('table');
			var r0 = table.insertRow(-1);
			r0.id = 'r0';
			var r1 = table.insertRow(-1);
			r1.id = 'r1';
			try {
				table.deleteRow(-1);
			} catch (e) {
				return 'throw:' + e.name;
			}
			return String(table.rows.length) + ':' + table.rows[0].id;
		})()
	`)

	if val.String() != "1:r0" {
		t.Errorf("expected deleteRow(-1) to remove last row, got %v", val.String())
	}
}

func TestHTMLTableInsertRowOutOfRangeThrows(t *testing.T) {
	js := newExpandedTestJS(t)

	val, _ := js.Runtime.RunString(`
		(function() {
			var table = document.createElement('table');
			table.insertRow(-1);
			try {
				table.insertRow(2);
				return 'no-throw';
			} catch (e) {
				return e.name;
			}
		})()
	`)

	if val.String() != "IndexSizeError" {
		t.Errorf("expected IndexSizeError, got %v", val.String())
	}
}

func TestHTMLTableRowDeleteCellMinusOneDeletesLast(t *testing.T) {
	js := newExpandedTestJS(t)

	val, _ := js.Runtime.RunString(`
		(function() {
			var row = document.createElement('tr');
			var c0 = row.insertCell(-1);
			c0.id = 'c0';
			var c1 = row.insertCell(-1);
			c1.id = 'c1';
			try {
				row.deleteCell(-1);
			} catch (e) {
				return 'throw:' + e.name;
			}
			return String(row.cells.length) + ':' + row.cells[0].id;
		})()
	`)

	if val.String() != "1:c0" {
		t.Errorf("expected deleteCell(-1) to remove last cell, got %v", val.String())
	}
}

func TestHTMLTableRowInsertCellOutOfRangeThrows(t *testing.T) {
	js := newExpandedTestJS(t)

	val, _ := js.Runtime.RunString(`
		(function() {
			var row = document.createElement('tr');
			row.insertCell(-1);
			try {
				row.insertCell(2);
				return 'no-throw';
			} catch (e) {
				return e.name;
			}
		})()
	`)

	if val.String() != "IndexSizeError" {
		t.Errorf("expected IndexSizeError, got %v", val.String())
	}
}

func TestHTMLAnchorElementProperties(t *testing.T) {
	js := newExpandedTestJS(t)
	js.Runtime.RunString("let a = document.createElement('a');")
	js.Runtime.RunString("a.href = 'http://example.com/path'; a.target = '_blank'; a.rel = 'noopener'; a.text = 'Click here';")

	val, _ := js.Runtime.RunString("a.href")
	if val.String() != "http://example.com/path" {
		t.Errorf("expected href http://example.com/path, got %v", val.String())
	}
	val, _ = js.Runtime.RunString("a.target")
	if val.String() != "_blank" {
		t.Errorf("expected target _blank, got %v", val.String())
	}
	val, _ = js.Runtime.RunString("a.rel")
	if val.String() != "noopener" {
		t.Errorf("expected rel noopener, got %v", val.String())
	}
	val, _ = js.Runtime.RunString("a.text")
	if val.String() != "Click here" {
		t.Errorf("expected text Click here, got %v", val.String())
	}
}

func TestHTMLLinkElementProperties(t *testing.T) {
	js := newExpandedTestJS(t)
	js.Runtime.RunString("let link = document.createElement('link');")
	js.Runtime.RunString("link.href = 'style.css'; link.rel = 'stylesheet'; link.media = 'all'; link.type = 'text/css';")

	val, _ := js.Runtime.RunString("link.href")
	if val.String() != "http://localhost/style.css" {
		t.Errorf("expected href http://localhost/style.css, got %v", val.String())
	}
	val, _ = js.Runtime.RunString("link.rel")
	if val.String() != "stylesheet" {
		t.Errorf("expected rel stylesheet, got %v", val.String())
	}
	val, _ = js.Runtime.RunString("link.media")
	if val.String() != "all" {
		t.Errorf("expected media all, got %v", val.String())
	}
	val, _ = js.Runtime.RunString("link.type")
	if val.String() != "text/css" {
		t.Errorf("expected type text/css, got %v", val.String())
	}
}

func TestHTMLStyleElementProperties(t *testing.T) {
	js := newExpandedTestJS(t)
	js.Runtime.RunString("let style = document.createElement('style');")
	js.Runtime.RunString("style.media = 'screen'; style.type = 'text/css';")

	val, _ := js.Runtime.RunString("style.media")
	if val.String() != "screen" {
		t.Errorf("expected media screen, got %v", val.String())
	}
	val, _ = js.Runtime.RunString("style.type")
	if val.String() != "text/css" {
		t.Errorf("expected type text/css, got %v", val.String())
	}
}

func TestHTMLScriptElementProperties(t *testing.T) {
	js := newExpandedTestJS(t)
	js.Runtime.RunString("let script = document.createElement('script');")
	js.Runtime.RunString("script.src = 'app.js'; script.type = 'module'; script.text = 'console.log(1);'; script.async = true; script.defer = true;")

	val, _ := js.Runtime.RunString("script.src")
	if val.String() != "http://localhost/app.js" {
		t.Errorf("expected src http://localhost/app.js, got %v", val.String())
	}
	val, _ = js.Runtime.RunString("script.type")
	if val.String() != "module" {
		t.Errorf("expected type module, got %v", val.String())
	}
	val, _ = js.Runtime.RunString("script.text")
	if val.String() != "console.log(1);" {
		t.Errorf("expected text console.log(1);, got %v", val.String())
	}
	val, _ = js.Runtime.RunString("script.async")
	if !val.ToBoolean() {
		t.Errorf("expected async true")
	}
	val, _ = js.Runtime.RunString("script.defer")
	if !val.ToBoolean() {
		t.Errorf("expected defer true")
	}
}

func TestHTMLIFrameElementProperties(t *testing.T) {
	js := newExpandedTestJS(t)
	js.Runtime.RunString("let iframe = document.createElement('iframe');")
	js.Runtime.RunString("iframe.src = 'about:blank'; iframe.name = 'myframe';")

	val, _ := js.Runtime.RunString("iframe.src")
	if val.String() != "about:blank" {
		t.Errorf("expected src about:blank, got %v", val.String())
	}
	val, _ = js.Runtime.RunString("iframe.name")
	if val.String() != "myframe" {
		t.Errorf("expected name myframe, got %v", val.String())
	}
}

func TestHTMLImageElementProperties(t *testing.T) {
	js := newExpandedTestJS(t)
	js.Runtime.RunString("let img = document.createElement('img');")
	js.Runtime.RunString("img.src = 'img.png'; img.alt = 'test image'; img.width = '100'; img.height = '200';")

	val, _ := js.Runtime.RunString("img.src")
	if val.String() != "http://localhost/img.png" {
		t.Errorf("expected src http://localhost/img.png, got %v", val.String())
	}
	val, _ = js.Runtime.RunString("img.alt")
	if val.String() != "test image" {
		t.Errorf("expected alt 'test image', got %v", val.String())
	}
	val, _ = js.Runtime.RunString("img.width")
	if val.String() != "100" {
		t.Errorf("expected width 100, got %v", val.String())
	}
	val, _ = js.Runtime.RunString("img.complete")
	if !val.ToBoolean() {
		t.Errorf("expected complete true")
	}
	val, _ = js.Runtime.RunString("img.naturalWidth")
	if val.ToInteger() != 0 {
		t.Errorf("expected naturalWidth 0, got %v", val.ToInteger())
	}
}
