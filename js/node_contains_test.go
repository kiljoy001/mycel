package js

import "testing"

func TestNodeContainsArgumentValidation(t *testing.T) {
	js := newExpandedTestJS(t)
	defer js.Stop()

	v, err := js.Runtime.RunString(`(() => {
		const checks = [];
		try {
			document.contains();
			checks.push("no-arg:no-error");
		} catch (e) {
			checks.push("no-arg:" + (e && e.name));
		}
		try {
			document.contains(9);
			checks.push("number:no-error");
		} catch (e) {
			checks.push("number:" + (e && e.name));
		}
		checks.push("null:" + String(document.contains(null)));
		checks.push("self:" + String(document.contains(document)));
		return checks.join("|");
	})()`)
	if err != nil {
		t.Fatalf("RunString failed: %v", err)
	}
	if got := v.String(); got != "no-arg:TypeError|number:TypeError|null:false|self:true" {
		t.Fatalf("unexpected Node.contains validation behavior: %q", got)
	}
}

func TestNodeContainsInvalidThisThrowsTypeError(t *testing.T) {
	js := newExpandedTestJS(t)
	defer js.Stop()

	v, err := js.Runtime.RunString(`(() => {
		try {
			return String(Node.prototype.contains.call({}, document));
		} catch (e) {
			return e && e.name;
		}
	})()`)
	if err != nil {
		t.Fatalf("RunString failed: %v", err)
	}
	if got := v.String(); got != "TypeError" {
		t.Fatalf("expected TypeError for invalid this on contains, got %q", got)
	}
}
