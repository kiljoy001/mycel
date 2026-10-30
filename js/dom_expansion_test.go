package js

import (
	"image"
	"strings"
	"testing"
	"time"

	"github.com/psilva261/mycel/nodes"
	"github.com/psilva261/mycel/style"
	"golang.org/x/net/html"
)

type mockRect struct {
	r image.Rectangle
}

func (m mockRect) Rect() image.Rectangle {
	return m.r
}

func TestDOMExpansion(t *testing.T) {
	h := `<html><body><div id="box" style="width: 100px; height: 50px;"></div></body></html>`
	doc, _ := html.Parse(strings.NewReader(h))
	nt := nodes.NewNodeTree(doc, style.Map{}, make(map[*html.Node]style.Map), nil)

	// Inject mock rectangular info for the div
	var box *nodes.Node
	for _, c := range nt.Children { // Document -> html
		if c.Data() == "html" {
			for _, cc := range c.Children { // html -> head/body
				if cc.Data() == "body" {
					for _, ccc := range cc.Children { // body -> div
						if ccc.Data() == "div" {
							box = ccc
						}
					}
				}
			}
		}
	}
	if box == nil {
		t.Fatalf("could not find box div")
	}
	js, _, _, err := Start(nil, nt)
	if err != nil {
		t.Fatal(err)
	}
	js.Width = 1024
	js.Height = 768
	// Start (and the browser layout hook) computes real geometry for the
	// tree; install the deterministic mock afterwards for this API test.
	js.layoutDirty = false
	box.Rectangular = mockRect{r: image.Rect(10, 20, 110, 70)}

	scripts := []string{
		`
		if (window.innerWidth !== 1024) throw "innerWidth fail: " + window.innerWidth;
		if (window.innerHeight !== 768) throw "innerHeight fail: " + window.innerHeight;
		if (window.devicePixelRatio !== 1) throw "devicePixelRatio fail";
		if (screen.width !== 1024) throw "screen.width fail";

		const b = document.getElementById("box");
		const r = b.getBoundingClientRect();
		if (r.width !== 100) throw "rect width fail: " + r.width;
		if (r.height !== 50) throw "rect height fail: " + r.height;
		if (r.top !== 20) throw "rect top fail: " + r.top;
		if (r.left !== 10) throw "rect left fail: " + r.left;

		if (b.offsetWidth !== 100) throw "offsetWidth fail: " + b.offsetWidth;
		if (b.offsetHeight !== 50) throw "offsetHeight fail: " + b.offsetHeight;
		if (b.offsetTop !== 20) throw "offsetTop fail: " + b.offsetTop;
		`,
	}

	for _, s := range scripts {
		_, err := js.Runtime.RunString(s)
		if err != nil {
			t.Errorf("Script error: %v", err)
		}
	}
}

func TestReadyStateAndEvents(t *testing.T) {
	h := `<html><body></body></html>`
	doc, _ := html.Parse(strings.NewReader(h))
	nt := nodes.NewNodeTree(doc, style.Map{}, make(map[*html.Node]style.Map), nil)
	js, _, _, _ := Start(nil, nt)

	if js.ReadyState != "loading" {
		t.Errorf("expected loading, got %v", js.ReadyState)
	}

	domContentLoaded := false
	loaded := false

	js.Runtime.Set("onDOMContentLoaded", func() { domContentLoaded = true })
	js.Runtime.Set("onLoad", func() { loaded = true })

	js.Runtime.RunString(`
		document.addEventListener("DOMContentLoaded", onDOMContentLoaded);
		window.addEventListener("load", onLoad);
	`)

	js.CompleteLoading()

	// Run event loop for a bit
	timeout := time.After(500 * time.Millisecond)
loop:
	for {
		select {
		case job := <-js.jobQueue:
			job()
		case <-timeout:
			break loop
		default:
			if domContentLoaded && loaded && js.ReadyState == "complete" {
				break loop
			}
			time.Sleep(10 * time.Millisecond)
		}
	}

	if !domContentLoaded {
		t.Error("DOMContentLoaded not triggered")
	}
	if !loaded {
		t.Error("load not triggered")
	}
	if js.ReadyState != "complete" {
		t.Errorf("expected complete, got %v", js.ReadyState)
	}
}
