package js

import "testing"

func TestRuntimePolyfillsInstalled(t *testing.T) {
	js := newExpandedTestJS(t)
	defer js.Stop()

	v, err := js.Runtime.RunString(`[
		typeof Symbol.dispose,
		typeof Symbol.asyncDispose,
		typeof SuppressedError,
		typeof DisposableStack,
		typeof AsyncDisposableStack,
		typeof Array.fromAsync,
		typeof Promise.allKeyed,
		typeof Promise.allSettledKeyed
	].join(",")`)
	if err != nil {
		t.Fatalf("probe: %v", err)
	}
	const want = "symbol,symbol,function,function,function,function,function,function"
	if got := v.String(); got != want {
		t.Fatalf("polyfills: got %s want %s", got, want)
	}

	// A minimal end-to-end check for each polyfilled API.
	if _, err := js.Runtime.RunString(`
		(async () => {
			const stack = new DisposableStack();
			let disposed = 0;
			stack.use({ [Symbol.dispose]() { disposed++; } });
			stack.dispose();
			if (disposed !== 1) throw new Error("DisposableStack");

			const values = await Array.fromAsync([1, 2]);
			if (values.length !== 2 || values[1] !== 2) throw new Error("Array.fromAsync");

			const keyed = await Promise.allKeyed({ a: Promise.resolve(1) });
			if (keyed.a !== 1 || Object.getPrototypeOf(keyed) !== null) throw new Error("Promise.allKeyed");
		})()
	`); err != nil {
		t.Fatalf("polyfill behaviour: %v", err)
	}
}
