package js

import (
	"fmt"
	"testing"
	"testing/quick"
)

func TestPropertyCreateElementToStringTagMapping(t *testing.T) {
	type tc struct {
		tag  string
		kind string
	}
	cases := []tc{
		{tag: "canvas", kind: "HTMLCanvasElement"},
		{tag: "iframe", kind: "HTMLIFrameElement"},
		{tag: "template", kind: "HTMLTemplateElement"},
		{tag: "dialog", kind: "HTMLDialogElement"},
		{tag: "details", kind: "HTMLDetailsElement"},
		{tag: "datalist", kind: "HTMLDataListElement"},
		{tag: "optgroup", kind: "HTMLOptGroupElement"},
		{tag: "blockquote", kind: "HTMLQuoteElement"},
		{tag: "del", kind: "HTMLModElement"},
		{tag: "ins", kind: "HTMLModElement"},
		{tag: "tbody", kind: "HTMLTableSectionElement"},
		{tag: "thead", kind: "HTMLTableSectionElement"},
		{tag: "tfoot", kind: "HTMLTableSectionElement"},
		{tag: "caption", kind: "HTMLTableCaptionElement"},
		{tag: "th", kind: "HTMLTableHeaderCellElement"},
		{tag: "ol", kind: "HTMLOListElement"},
		{tag: "ul", kind: "HTMLUListElement"},
		{tag: "li", kind: "HTMLLIElement"},
		{tag: "hr", kind: "HTMLHRElement"},
		{tag: "br", kind: "HTMLBRElement"},
	}

	cfg := &quick.Config{MaxCount: 120}
	prop := func(seed uint8) bool {
		c := cases[int(seed)%len(cases)]
		js := newExpandedTestJS(t)
		defer js.Stop()

		got, err := js.Runtime.RunString(fmt.Sprintf(`Object.prototype.toString.call(document.createElement(%q))`, c.tag))
		if err != nil {
			return false
		}
		return got.String() == "[object "+c.kind+"]"
	}

	if err := quick.Check(prop, cfg); err != nil {
		t.Fatalf("property check failed: %v", err)
	}
}
