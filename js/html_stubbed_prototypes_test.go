package js

import "testing"

func TestHTMLMetadataElementProperties(t *testing.T) {
	js := newExpandedTestJS(t)

	val, err := js.Runtime.RunString(`
		(function() {
			let title = document.createElement('title');
			title.text = 'Hello';

			let meta = document.createElement('meta');
			meta.name = 'description';
			meta.content = 'desc';
			meta.httpEquiv = 'refresh';
			meta.charset = 'utf-8';

			return [
				title.text === 'Hello',
				meta.name === 'description',
				meta.content === 'desc',
				meta.httpEquiv === 'refresh',
				meta.charset === 'utf-8'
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

func TestHTMLDialogAndDetailsProperties(t *testing.T) {
	js := newExpandedTestJS(t)

	val, err := js.Runtime.RunString(`
		(function() {
			let dlg = document.createElement('dialog');
			let details = document.createElement('details');

			let d0 = dlg.open === false;
			dlg.showModal();
			let d1 = dlg.open === true;
			dlg.close('done');
			let d2 = dlg.open === false;
			let d3 = dlg.returnValue === 'done';

			let dt0 = details.open === false;
			details.open = true;
			let dt1 = details.open === true;

			return [d0, d1, d2, d3, dt0, dt1].join(',');
		})()
	`)
	if err != nil {
		t.Fatalf("RunString error: %v", err)
	}
	if val.String() != "true,true,true,true,true,true" {
		t.Fatalf("unexpected result: %v", val.String())
	}
}

func TestHTMLLabelFieldsetAndDatalistProperties(t *testing.T) {
	js := newExpandedTestJS(t)

	val, err := js.Runtime.RunString(`
		(function() {
			let input = document.createElement('input');
			input.id = 'x';
			document.body.appendChild(input);

			let label = document.createElement('label');
			label.htmlFor = 'x';
			let labelForOk = label.control === input;

			let wrapping = document.createElement('label');
			let wrappedInput = document.createElement('input');
			wrapping.appendChild(wrappedInput);
			let wrappedOk = wrapping.control === wrappedInput;

			let fs = document.createElement('fieldset');
			fs.disabled = true;
			let inner = document.createElement('div');
			let inp = document.createElement('input');
			let sel = document.createElement('select');
			inner.appendChild(inp);
			inner.appendChild(sel);
			fs.appendChild(inner);
			let fsLenOk = fs.elements.length === 2;
			let fsDisabledOk = fs.disabled === true;

			let dl = document.createElement('datalist');
			let group = document.createElement('optgroup');
			group.label = 'g';
			group.disabled = true;
			let opt = document.createElement('option');
			group.appendChild(opt);
			dl.appendChild(group);
			let dlOk = dl.options.length === 1;
			let grpOk = group.label === 'g' && group.disabled === true;

			return [labelForOk, wrappedOk, fsLenOk, fsDisabledOk, dlOk, grpOk].join(',');
		})()
	`)
	if err != nil {
		t.Fatalf("RunString error: %v", err)
	}
	if val.String() != "true,true,true,true,true,true" {
		t.Fatalf("unexpected result: %v", val.String())
	}
}

func TestHTMLMediaSourceTrackAndCanvasProperties(t *testing.T) {
	js := newExpandedTestJS(t)

	val, err := js.Runtime.RunString(`
		(function() {
			let video = document.createElement('video');
			video.src = 'https://example.com/v.mp4';
			video.width = '320';
			video.height = '240';
			video.currentTime = 12.5;
			let p = video.play();
			let playOk = video.paused === false && p && typeof p.then === 'function';
			video.pause();
			let pauseOk = video.paused === true;
			let videoOk = video.src === 'https://example.com/v.mp4' &&
				video.width === '320' && video.height === '240' &&
				video.currentTime === 12.5;

			let source = document.createElement('source');
			source.src = 'https://example.com/a.mp3';
			source.type = 'audio/mpeg';
			source.srcset = 'a-1x.jpg 1x, a-2x.jpg 2x';
			source.sizes = '100vw';
			let sourceOk = source.src === 'https://example.com/a.mp3' &&
				source.type === 'audio/mpeg' && source.srcset.indexOf('2x') !== -1 &&
				source.sizes === '100vw';

			let track = document.createElement('track');
			let trackDefaultOk = track.kind === 'subtitles';
			track.kind = 'captions';
			track.src = 'https://example.com/t.vtt';
			track.srclang = 'en';
			track.label = 'English';
			track.default = true;
			let trackOk = track.kind === 'captions' &&
				track.src === 'https://example.com/t.vtt' &&
				track.srclang === 'en' &&
				track.label === 'English' &&
				track.default === true;

			let canvas = document.createElement('canvas');
			canvas.width = '300';
			canvas.height = '150';
			let canvasOk = canvas.width === '300' && canvas.height === '150';

			return [videoOk, playOk, pauseOk, sourceOk, trackDefaultOk, trackOk, canvasOk].join(',');
		})()
	`)
	if err != nil {
		t.Fatalf("RunString error: %v", err)
	}
	if val.String() != "true,true,true,true,true,true,true" {
		t.Fatalf("unexpected result: %v", val.String())
	}
}

func TestHTMLMapAndEmbeddedElementProperties(t *testing.T) {
	js := newExpandedTestJS(t)

	val, err := js.Runtime.RunString(`
		(function() {
			let map = document.createElement('map');
			map.name = 'imgmap';
			let a1 = document.createElement('area');
			let wrap = document.createElement('div');
			let a2 = document.createElement('area');
			map.appendChild(a1);
			wrap.appendChild(a2);
			map.appendChild(wrap);
			let mapOk = map.name === 'imgmap' && map.areas.length === 2;

			let embed = document.createElement('embed');
			embed.src = 'https://example.com/e.bin';
			embed.type = 'application/octet-stream';
			embed.width = '100';
			embed.height = '50';
			let embedOk = embed.src === 'https://example.com/e.bin' &&
				embed.type === 'application/octet-stream' &&
				embed.width === '100' && embed.height === '50';

			let obj = document.createElement('object');
			obj.data = 'https://example.com/o.bin';
			obj.type = 'application/bin';
			obj.name = 'obj1';
			obj.width = '640';
			obj.height = '480';
			let objOk = obj.data === 'https://example.com/o.bin' &&
				obj.type === 'application/bin' &&
				obj.name === 'obj1' &&
				obj.width === '640' &&
				obj.height === '480';

			let param = document.createElement('param');
			param.name = 'autoplay';
			param.value = 'true';
			let paramOk = param.name === 'autoplay' && param.value === 'true';

			return [mapOk, embedOk, objOk, paramOk].join(',');
		})()
	`)
	if err != nil {
		t.Fatalf("RunString error: %v", err)
	}
	if val.String() != "true,true,true,true" {
		t.Fatalf("unexpected result: %v", val.String())
	}
}

func TestHTMLProgressAndMeterProperties(t *testing.T) {
	js := newExpandedTestJS(t)

	val, err := js.Runtime.RunString(`
		(function() {
			let p = document.createElement('progress');
			let p0 = p.max === 1 && p.value === 0 && p.position === -1;
			p.max = 10;
			p.value = 5;
			let p1 = p.max === 10 && p.value === 5 && p.position === 0.5;

			let m = document.createElement('meter');
			let m0 = m.value === 0 && m.min === 0 && m.max === 1;
			m.value = 0.7;
			m.min = 0.1;
			m.max = 0.9;
			m.low = 0.2;
			m.high = 0.8;
			m.optimum = 0.6;
			let m1 = m.value === 0.7 && m.min === 0.1 && m.max === 0.9 &&
				m.low === 0.2 && m.high === 0.8 && m.optimum === 0.6;

			return [p0, p1, m0, m1].join(',');
		})()
	`)
	if err != nil {
		t.Fatalf("RunString error: %v", err)
	}
	if val.String() != "true,true,true,true" {
		t.Fatalf("unexpected result: %v", val.String())
	}
}
