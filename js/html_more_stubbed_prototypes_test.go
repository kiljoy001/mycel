package js

import "testing"

func TestHTMLOListAndLIProperties(t *testing.T) {
	js := newExpandedTestJS(t)

	val, err := js.Runtime.RunString(`
		(function() {
			let ol = document.createElement('ol');
			let defaultsOk = ol.start === 1 && ol.reversed === false;
			ol.start = 3;
			ol.reversed = true;
			ol.type = 'A';

			let li = document.createElement('li');
			li.value = 7;
			li.type = 'i';

			return [
				defaultsOk,
				ol.start === 3,
				ol.reversed === true,
				ol.type === 'A',
				li.value === 7,
				li.type === 'i'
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

func TestHTMLQuoteAndModProperties(t *testing.T) {
	js := newExpandedTestJS(t)

	val, err := js.Runtime.RunString(`
		(function() {
			let bq = document.createElement('blockquote');
			bq.cite = 'https://example.com/source';
			let q = document.createElement('q');
			q.cite = 'https://example.com/q';
			let del = document.createElement('del');
			del.cite = 'https://example.com/del';
			del.dateTime = '2026-02-17';
			let ins = document.createElement('ins');
			ins.dateTime = '2026-02-18';

			return [
				bq.cite === 'https://example.com/source',
				q.cite === 'https://example.com/q',
				del.cite === 'https://example.com/del',
				del.dateTime === '2026-02-17',
				ins.dateTime === '2026-02-18'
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

func TestHTMLMenuOutputAndLegendProperties(t *testing.T) {
	js := newExpandedTestJS(t)

	val, err := js.Runtime.RunString(`
		(function() {
			let menu = document.createElement('menu');
			menu.type = 'toolbar';
			menu.label = 'Main';

			let out = document.createElement('output');
			out.name = 'result';
			out.value = '42';
			out.defaultValue = '0';
			out.htmlFor = 'x y';

			let form = document.createElement('form');
			let fs = document.createElement('fieldset');
			let legend = document.createElement('legend');
			fs.appendChild(legend);
			form.appendChild(fs);
			document.body.appendChild(form);

			return [
				menu.type === 'toolbar',
				menu.label === 'Main',
				out.name === 'result',
				out.type === 'output',
				out.value === '42',
				out.defaultValue === '0',
				out.htmlFor === 'x y',
				legend.form === form
			].join(',');
		})()
	`)
	if err != nil {
		t.Fatalf("RunString error: %v", err)
	}
	if val.String() != "true,true,true,true,true,true,true,true" {
		t.Fatalf("unexpected result: %v", val.String())
	}
}

func TestHTMLTableSectionAndCellProperties(t *testing.T) {
	js := newExpandedTestJS(t)

	val, err := js.Runtime.RunString(`
		(function() {
			let tbody = document.createElement('tbody');
			let r0 = tbody.insertRow(-1);
			let r1 = tbody.insertRow(-1);
			r0.insertCell(-1);
			let c = r1.insertCell(-1);
			c.colSpan = 2;
			c.rowSpan = 3;
			c.headers = 'h1 h2';
			c.scope = 'row';
			let th = document.createElement('th');
			th.abbr = 'abbr';
			r1.appendChild(th);
			let idxOk = c.cellIndex === 0 && th.cellIndex === 1;
			tbody.deleteRow(-1);

			let colgroup = document.createElement('colgroup');
			let col = document.createElement('col');
			col.span = 4;
			colgroup.appendChild(col);

			return [
				tbody.rows.length === 1,
				idxOk,
				c.colSpan === 2,
				c.rowSpan === 3,
				c.headers === 'h1 h2',
				c.scope === 'row',
				th.abbr === 'abbr',
				col.span === 4
			].join(',');
		})()
	`)
	if err != nil {
		t.Fatalf("RunString error: %v", err)
	}
	if val.String() != "true,true,true,true,true,true,true,true" {
		t.Fatalf("unexpected result: %v", val.String())
	}
}

func TestHTMLTableCaptionHeadFootAPIs(t *testing.T) {
	js := newExpandedTestJS(t)

	val, err := js.Runtime.RunString(`
		(function() {
			let table = document.createElement('table');
			let cap = table.createCaption();
			cap.textContent = 'cap';
			let capOk = table.caption === cap;

			let head = table.createTHead();
			let foot = table.createTFoot();
			let hfOk = table.tHead === head && table.tFoot === foot;

			table.deleteTHead();
			table.deleteTFoot();
			table.deleteCaption();

			return [
				capOk,
				hfOk,
				table.tHead === null,
				table.tFoot === null,
				table.caption === null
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
