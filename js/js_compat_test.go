package js

import (
	"strings"
	"testing"

	"github.com/psilva261/mycel/nodes"
	"github.com/psilva261/mycel/style"
	"golang.org/x/net/html"
)

func runJsTest(t *testing.T, docHtm, script string) (string, error) {
	r := strings.NewReader(docHtm)
	doc, err := html.Parse(r)
	if err != nil {
		return "", err
	}
	nt := nodes.NewNodeTree(doc, style.Map{}, make(map[*html.Node]style.Map), nil)

	j, _, _, err := Start(nil, nt, script)
	if err != nil {
		return "", err
	}
	defer j.Stop()

	v, err := j.Runtime.RunString("result")
	if err != nil {
		return "", err
	}
	return v.String(), nil
}

func TestJSCompatibility(t *testing.T) {
	tests := []struct {
		name   string
		htm    string
		script string
		want   string
	}{
		{
			name: "getElementById",
			htm:  `<html><body><div id="test"></div></body></html>`,
			script: `
				var el = document.getElementById("test");
				var result = el ? "ok" : "fail";
			`,
			want: "ok",
		},
		{
			name: "querySelector",
			htm:  `<html><body><div class="test"></div></body></html>`,
			script: `
				var el = document.querySelector(".test");
				var result = el ? "ok" : "fail";
			`,
			want: "ok",
		},
		{
			name: "getElementsByTagName",
			htm:  `<html><body><span>1</span><span>2</span></body></html>`,
			script: `
				var els = document.getElementsByTagName("span");
				var result = els.length;
			`,
			want: "2",
		},
		{
			name: "innerHTML_get",
			htm:  `<html><body><div id="test">Hello</div></body></html>`,
			script: `
				var result = document.getElementById("test").innerHTML;
			`,
			// innerHTML serializes the children, not the element itself.
			want: "Hello",
		},
		{
			name: "style_display",
			htm:  `<html><body><div id="test" style="display: block"></div></body></html>`,
			script: `
				var el = document.getElementById("test");
				var old = el.style.display;
				el.style.display = "none";
				var result = old + "->" + el.style.display;
			`,
			want: "block->none",
		},
		{
			name: "setTimeout",
			htm:  `<html><body></body></html>`,
			script: `
				var x = 0;
				setTimeout(function() { x = 1; }, 0);
				var result = x;
			`,
			// Timers are asynchronous; the callback has not run yet.
			want: "0",
		},
		{
			name: "window_globals",
			htm:  `<html><body></body></html>`,
			script: `
				var result = (window === self && window === top) ? "ok" : "fail";
			`,
			want: "ok",
		},
		{
			name: "nodeList_foreach",
			htm:  `<html><body><span>1</span><span>2</span></body></html>`,
			script: `
				// HTMLCollection has no forEach; NodeList (querySelectorAll) does.
				var els = document.querySelectorAll("span");
				var count = 0;
				els.forEach(function(el) { count++; });
				var result = count;
			`,
			want: "2",
		},
		{
			name: "appendChild_real",
			htm:  `<html><body><div id="parent"></div></body></html>`,
			script: `
				var p = document.getElementById("parent");
				var c = document.createElement("span");
				c.id = "child";
				p.appendChild(c);
				var result = document.getElementById("child") ? "ok" : "fail";
			`,
			// This might fail if getElementById doesn't search new nodes or appendChild doesn't update tree
			want: "ok",
		},
		{
			name: "innerHTML_set",
			htm:  `<html><body><div id="test"></div></body></html>`,
			script: `
				var el = document.getElementById("test");
				el.innerHTML = "<b>Bold</b>";
				var result = document.getElementsByTagName("b").length;
			`,
			// This will fail if innerHTML just sets text
			want: "1",
		},
		{
			name: "feature_detection_checked",
			htm:  `<html><body></body></html>`,
			script: `
				var el = document.createElement("input");
				el.checked = true;
				var result = el.checked ? "ok" : "fail";
			`,
			want: "ok",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := runJsTest(t, tt.htm, tt.script)
			if err != nil {
				t.Fatalf("error: %v", err)
			}
			if got != tt.want {
				t.Errorf("got %v, want %v", got, tt.want)
			}
		})
	}
}
