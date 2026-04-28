package style

import (
	"testing"
)

func TestExpandFlexShorthand(t *testing.T) {
	tests := []struct {
		val      string
		expected map[string]string
	}{
		{
			"1 1 auto",
			map[string]string{
				"flex-grow":   "1",
				"flex-shrink": "1",
				"flex-basis":  "auto",
			},
		},
		{
			"2",
			map[string]string{
				"flex-grow":   "2",
				"flex-shrink": "1",
				"flex-basis":  "auto",
			},
		},
		{
			"0 0 100px",
			map[string]string{
				"flex-grow":   "0",
				"flex-shrink": "0",
				"flex-basis":  "100px",
			},
		},
	}

	for _, tc := range tests {
		d := Declaration{Prop: "flex", Val: tc.val}
		decls := expandFlexShorthand(d)
		got := make(map[string]string)
		for _, decl := range decls {
			got[decl.Prop] = decl.Val
		}

		if len(got) != 3 {
			t.Errorf("%v: expected 3 decls, got %d", tc.val, len(got))
		}
		for k, v := range tc.expected {
			if got[k] != v {
				t.Errorf("%v: expected %s=%s, got %s", tc.val, k, v, got[k])
			}
		}
	}
}

func TestExpandListStyleShorthand(t *testing.T) {
	tests := []struct {
		val      string
		expected map[string]string
	}{
		{
			"square inside",
			map[string]string{
				"list-style-type":     "square",
				"list-style-position": "inside",
				"list-style-image":    "none",
			},
		},
		{
			"circle",
			map[string]string{
				"list-style-type":     "circle",
				"list-style-position": "outside",
				"list-style-image":    "none",
			},
		},
		{
			"url('bullet.png') outside none",
			map[string]string{
				"list-style-type":     "none",
				"list-style-position": "outside",
				"list-style-image":    "url('bullet.png')",
			},
		},
	}

	for _, tc := range tests {
		d := Declaration{Prop: "list-style", Val: tc.val}
		decls := expandListStyleShorthand(d)
		got := make(map[string]string)
		for _, decl := range decls {
			got[decl.Prop] = decl.Val
		}

		if len(got) != 3 {
			t.Errorf("%v: expected 3 decls, got %d", tc.val, len(got))
		}
		for k, v := range tc.expected {
			if got[k] != v {
				t.Errorf("%v: expected %s=%s, got %s", tc.val, k, v, got[k])
			}
		}
	}
}

func TestExpandGapShorthand(t *testing.T) {
	tests := []struct {
		val      string
		expected map[string]string
	}{
		{
			"20px",
			map[string]string{
				"row-gap":    "20px",
				"column-gap": "20px",
			},
		},
		{
			"10px 50px",
			map[string]string{
				"row-gap":    "10px",
				"column-gap": "50px",
			},
		},
	}

	for _, tc := range tests {
		d := Declaration{Prop: "gap", Val: tc.val}
		decls := expandGapShorthand(d)
		got := make(map[string]string)
		for _, decl := range decls {
			got[decl.Prop] = decl.Val
		}

		if len(got) != 2 {
			t.Errorf("%v: expected 2 decls, got %d", tc.val, len(got))
		}
		for k, v := range tc.expected {
			if got[k] != v {
				t.Errorf("%v: expected %s=%s, got %s", tc.val, k, v, got[k])
			}
		}
	}
}

func TestIsFlex(t *testing.T) {
	m1 := Map{Declarations: map[string]Declaration{"display": {Val: "flex"}}}
	if !m1.IsFlex() {
		t.Errorf("flex should be flex")
	}

	m2 := Map{Declarations: map[string]Declaration{"display": {Val: "inline-flex"}}}
	if !m2.IsFlex() {
		t.Errorf("inline-flex should be flex")
	}

	m3 := Map{Declarations: map[string]Declaration{"display": {Val: "block"}}}
	if m3.IsFlex() {
		t.Errorf("block should not be flex")
	}
}
