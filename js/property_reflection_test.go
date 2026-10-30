package js

import (
	"fmt"
	"testing"
	"testing/quick"
)

func TestPropertyBooleanAttributeReflection(t *testing.T) {
	type reflectCase struct {
		tag  string
		prop string
		attr string
	}
	cases := []reflectCase{
		{tag: "script", prop: "async", attr: "async"},
		{tag: "script", prop: "defer", attr: "defer"},
		{tag: "details", prop: "open", attr: "open"},
		{tag: "dialog", prop: "open", attr: "open"},
		{tag: "optgroup", prop: "disabled", attr: "disabled"},
		{tag: "track", prop: "default", attr: "default"},
	}

	cfg := &quick.Config{MaxCount: 80}
	prop := func(seed uint64) bool {
		c := cases[int(seed%uint64(len(cases)))]
		js := newExpandedTestJS(t)
		defer js.Stop()

		if _, err := js.Runtime.RunString(fmt.Sprintf(`var el = document.createElement(%q);`, c.tag)); err != nil {
			return false
		}

		for i := 0; i < 20; i++ {
			b := ((seed >> i) & 1) == 1
			js.Runtime.Set("__b", b)
			if _, err := js.Runtime.RunString(fmt.Sprintf(`el.%s = __b;`, c.prop)); err != nil {
				return false
			}
			vProp, err := js.Runtime.RunString(fmt.Sprintf(`Boolean(el.%s)`, c.prop))
			if err != nil {
				return false
			}
			vAttr, err := js.Runtime.RunString(fmt.Sprintf(`el.hasAttribute(%q)`, c.attr))
			if err != nil {
				return false
			}
			if vProp.ToBoolean() != b || vAttr.ToBoolean() != b {
				return false
			}
		}
		return true
	}

	if err := quick.Check(prop, cfg); err != nil {
		t.Fatalf("property check failed: %v", err)
	}
}

func TestPropertyResolvedURLAttributesStripControlChars(t *testing.T) {
	cases := []struct {
		tag  string
		prop string
		raw  string
		want string
	}{
		{"script", "src", "\nhttp://example.com/a\tb\rc\nd", "http://example.com/abcd"},
		{"iframe", "src", "\t\nhttp://example.com/x\r", "http://example.com/x"},
		{"source", "src", "/a\nb", "http://localhost/ab"},
		{"object", "data", "  /path  ", "http://localhost/path"},
		{"q", "cite", "http://example.com/c?x=1\n", "http://example.com/c?x=1"},
	}
	for i, c := range cases {
		js := newExpandedTestJS(t)
		if _, err := js.Runtime.RunString(fmt.Sprintf(`var el = document.createElement(%q);`, c.tag)); err != nil {
			js.Stop()
			t.Fatalf("case %d: create: %v", i, err)
		}
		js.Runtime.Set("__u", c.raw)
		if _, err := js.Runtime.RunString(fmt.Sprintf(`el.%s = __u;`, c.prop)); err != nil {
			js.Stop()
			t.Fatalf("case %d: set: %v", i, err)
		}
		got, err := js.Runtime.RunString(fmt.Sprintf(`String(el.%s)`, c.prop))
		js.Stop()
		if err != nil {
			t.Fatalf("case %d: get: %v", i, err)
		}
		if got.String() != c.want {
			t.Errorf("case %d (%s.%s): got %q want %q", i, c.tag, c.prop, got.String(), c.want)
		}
	}
}
