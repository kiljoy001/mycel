package js

import (
	"testing"
)

func TestDebugDOMParser(t *testing.T) {
	s, _, _, err := Start(nil, nil)
	if err != nil {
		t.Fatalf("Start error: %v", err)
	}

	val, err := s.Runtime.RunString("typeof DOMParser")
	t.Logf("typeof DOMParser: %v", val)

	val, err = s.Runtime.RunString("try { new DOMParser(); 'OK' } catch(e) { e.toString() }")
	t.Logf("new DOMParser result: %v", val)

	val, err = s.Runtime.RunString("(new DOMParser()) instanceof DOMParser")
	t.Logf("DOMParser instanceof DOMParser: %v", val)

	val, err = s.Runtime.RunString("var d = new DOMParser().parseFromString('<root/>'); d instanceof XMLDocument")
	t.Logf("d instanceof XMLDocument: %v", val)

	val, err = s.Runtime.RunString("d.constructor.name")
	t.Logf("d.constructor.name: %v", val)
}
