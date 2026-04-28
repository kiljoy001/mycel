package js

import (
	"fmt"
	"strings"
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
	type urlCase struct {
		tag  string
		prop string
	}
	cases := []urlCase{
		{tag: "script", prop: "src"},
		{tag: "iframe", prop: "src"},
		{tag: "embed", prop: "src"},
		{tag: "source", prop: "src"},
		{tag: "track", prop: "src"},
		{tag: "object", prop: "data"},
		{tag: "blockquote", prop: "cite"},
		{tag: "q", prop: "cite"},
		{tag: "del", prop: "cite"},
		{tag: "ins", prop: "cite"},
		{tag: "video", prop: "src"},
		{tag: "audio", prop: "src"},
	}

	strip := func(s string) string {
		s = strings.ReplaceAll(s, "\n", "")
		s = strings.ReplaceAll(s, "\r", "")
		s = strings.ReplaceAll(s, "\t", "")
		return s
	}

	cfg := &quick.Config{MaxCount: 100}
	prop := func(raw string, idx uint8) bool {
		c := cases[int(idx)%len(cases)]
		js := newExpandedTestJS(t)
		defer js.Stop()

		if _, err := js.Runtime.RunString(fmt.Sprintf(`var el = document.createElement(%q);`, c.tag)); err != nil {
			return false
		}
		js.Runtime.Set("__u", raw)
		if _, err := js.Runtime.RunString(fmt.Sprintf(`el.%s = __u;`, c.prop)); err != nil {
			return false
		}

		got, err := js.Runtime.RunString(fmt.Sprintf(`String(el.%s)`, c.prop))
		if err != nil {
			return false
		}

		return got.String() == strip(raw)
	}

	if err := quick.Check(prop, cfg); err != nil {
		t.Fatalf("property check failed: %v", err)
	}
}
