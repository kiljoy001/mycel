package style

import (
	"testing"

	"golang.org/x/net/html"
)

func TestShorthandExpansion(t *testing.T) {
	tests := []struct {
		name     string
		prop     string
		val      string
		expected map[string]string
	}{
		{
			"margin-1",
			"margin", "10px",
			map[string]string{
				"margin-top": "10px", "margin-right": "10px", "margin-bottom": "10px", "margin-left": "10px",
			},
		},
		{
			"margin-2",
			"margin", "10px 20px",
			map[string]string{
				"margin-top": "10px", "margin-right": "20px", "margin-bottom": "10px", "margin-left": "20px",
			},
		},
		{
			"padding-4",
			"padding", "1px 2px 3px 4px",
			map[string]string{
				"padding-top": "1px", "padding-right": "2px", "padding-bottom": "3px", "padding-left": "4px",
			},
		},
		{
			"background-color",
			"background", "red",
			map[string]string{
				"background-color": "red",
			},
		},
		{
			"background-image",
			"background", "url(bg.png)",
			map[string]string{
				"background-image": "url(bg.png)",
			},
		},
		{
			"background-both",
			"background", "blue url(bg.png)",
			map[string]string{
				"background-color": "blue",
				"background-image": "url(bg.png)",
			},
		},
		{
			"background-complex-url",
			"background", `url("bg with spaces.png") top left`,
			map[string]string{
				"background-image": `url("bg with spaces.png")`,
			},
		},
		{
			"background-layered",
			"background", "url(a.png), url(b.png) blue",
			map[string]string{
				"background-image": "url(a.png), url(b.png)",
				"background-color": "blue",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := Declaration{Prop: tt.prop, Val: tt.val}
			expanded := ExpandShorthand(d)
			got := make(map[string]string)
			for _, e := range expanded {
				got[e.Prop] = e.Val
			}
			for k, v := range tt.expected {
				if got[k] != v {
					t.Errorf("%s: %s expected %s, got %s", tt.name, k, v, got[k])
				}
			}
		})
	}
}

func TestBoxSizing(t *testing.T) {
	h := &html.Node{
		Type: html.ElementNode,
		Data: "div",
		Attr: []html.Attribute{
			{Key: "style", Val: "width: 100px; height: 100px; padding: 10px; border: 5px solid black; box-sizing: border-box;"},
		},
	}
	cs := NewMap(h)

	if cs.BoxSizing() != "border-box" {
		t.Errorf("expected border-box, got %v", cs.BoxSizing())
	}

	// 100 - (10*2) - (5*2) = 70
	if w := cs.Width(); w != 70 {
		t.Errorf("expected width 70, got %v", w)
	}
	if h := cs.Height(); h != 70 {
		t.Errorf("expected height 70, got %v", h)
	}

	h2 := &html.Node{
		Type: html.ElementNode,
		Data: "div",
		Attr: []html.Attribute{
			{Key: "style", Val: "width: 100px; height: 100px; padding: 10px; border: 5px solid black; box-sizing: content-box;"},
		},
	}
	cs2 := NewMap(h2)
	if w := cs2.Width(); w != 100 {
		t.Errorf("expected width 100, got %v", w)
	}
}
