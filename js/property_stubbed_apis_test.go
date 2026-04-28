package js

import (
	"testing"
	"testing/quick"
)

func TestPropertyCanvasGetContextStability(t *testing.T) {
	invalidTypes := []string{"", "webgl", "bitmaprenderer", "2d ", " 2d", "abc"}

	cfg := &quick.Config{MaxCount: 100}
	prop := func(seed uint8) bool {
		js := newExpandedTestJS(t)
		defer js.Stop()

		if _, err := js.Runtime.RunString(`var c = document.createElement("canvas");`); err != nil {
			return false
		}
		typ := invalidTypes[int(seed)%len(invalidTypes)]
		js.Runtime.Set("__typ", typ)

		ok, err := js.Runtime.RunString(`(() => {
			var a = c.getContext("2d");
			var b = c.getContext("2d");
			var miss = c.getContext(__typ);
			return a !== null && a === b && a.canvas === c && miss === null;
		})()`)
		if err != nil {
			return false
		}
		return ok.ToBoolean()
	}

	if err := quick.Check(prop, cfg); err != nil {
		t.Fatalf("property check failed: %v", err)
	}
}

func TestPropertyIFrameContentWindowStable(t *testing.T) {
	cfg := &quick.Config{MaxCount: 100}
	prop := func(readDocFirst bool) bool {
		js := newExpandedTestJS(t)
		defer js.Stop()

		if _, err := js.Runtime.RunString(`var f = document.createElement("iframe");`); err != nil {
			return false
		}
		js.Runtime.Set("__readDocFirst", readDocFirst)

		ok, err := js.Runtime.RunString(`(() => {
			var d = null;
			if (__readDocFirst) {
				d = f.contentDocument;
			}
			var w1 = f.contentWindow;
			var w2 = f.contentWindow;
			if (d === null) {
				d = f.contentDocument;
			}
			return w1 !== null && w1 === w2 && d !== null && d === w1.document;
		})()`)
		if err != nil {
			return false
		}
		return ok.ToBoolean()
	}

	if err := quick.Check(prop, cfg); err != nil {
		t.Fatalf("property check failed: %v", err)
	}
}

func TestPropertyTemplateContentStableFragment(t *testing.T) {
	cfg := &quick.Config{MaxCount: 100}
	prop := func(count uint8) bool {
		js := newExpandedTestJS(t)
		defer js.Stop()

		js.Runtime.Set("__n", int(count%10))
		ok, err := js.Runtime.RunString(`(() => {
			var t = document.createElement("template");
			for (var i = 0; i < __n; i++) {
				t.appendChild(document.createElement("span"));
			}
			var c1 = t.content;
			var c2 = t.content;
			var sameFirst = true;
			if (__n > 0) {
				sameFirst = c1.firstChild !== t.firstChild;
			}
			return c1 === c2 &&
				Object.prototype.toString.call(c1) === "[object DocumentFragment]" &&
				c1.childNodes.length === __n &&
				sameFirst;
		})()`)
		if err != nil {
			return false
		}
		return ok.ToBoolean()
	}

	if err := quick.Check(prop, cfg); err != nil {
		t.Fatalf("property check failed: %v", err)
	}
}
