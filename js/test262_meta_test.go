package js

import (
	"reflect"
	"testing"
)

func TestTest262MetaParsing(t *testing.T) {
	src := `// copyright
/*---
esid: sec-something
description: |
  A multi-line description with a colon: that must not be parsed as a key.
includes: [propertyHelper.js, compareArray.js]
flags: [onlyStrict, async]
features:
  - BigInt
  - Symbol
negative:
  phase: runtime
  type: TypeError
---*/
var x = 1;
`
	meta := parseTest262Meta(src)
	if !reflect.DeepEqual(meta.Includes, []string{"propertyHelper.js", "compareArray.js"}) {
		t.Fatalf("includes: %#v", meta.Includes)
	}
	if !reflect.DeepEqual(meta.Flags, []string{"onlyStrict", "async"}) {
		t.Fatalf("flags: %#v", meta.Flags)
	}
	if !reflect.DeepEqual(meta.Features, []string{"BigInt", "Symbol"}) {
		t.Fatalf("features: %#v", meta.Features)
	}
	if meta.NegativePhase != "runtime" || meta.NegativeType != "TypeError" {
		t.Fatalf("negative: %q %q", meta.NegativePhase, meta.NegativeType)
	}
}

func TestTest262MetaMultilineIncludes(t *testing.T) {
	src := `/*---
includes: [propertyHelper.js,
           verifyProperty.js]
flags: [noStrict]
---*/
`
	meta := parseTest262Meta(src)
	if !reflect.DeepEqual(meta.Includes, []string{"propertyHelper.js", "verifyProperty.js"}) {
		t.Fatalf("includes: %#v", meta.Includes)
	}
	if !meta.hasFlag("noStrict") {
		t.Fatalf("flags: %#v", meta.Flags)
	}
}

func TestTest262ErrName(t *testing.T) {
	if got := t262ErrName(nil); got != "" {
		t.Fatalf("nil: %q", got)
	}
	if got := t262ErrName(&testError{}); got != "" {
		t.Fatalf("plain: %q", got)
	}
}

type testError struct{}

func (*testError) Error() string { return "boom" }
