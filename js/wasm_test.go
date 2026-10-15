package js

import "testing"

var wasmAddModuleBytes = []byte{
	0x00, 0x61, 0x73, 0x6d, 0x01, 0x00, 0x00, 0x00,
	0x01, 0x07, 0x01, 0x60, 0x02, 0x7f, 0x7f, 0x01, 0x7f,
	0x03, 0x02, 0x01, 0x00,
	0x07, 0x07, 0x01, 0x03, 0x61, 0x64, 0x64, 0x00, 0x00,
	0x0a, 0x09, 0x01, 0x07, 0x00, 0x20, 0x00, 0x20, 0x01, 0x6a, 0x0b,
}

var wasmImportStartModuleBytes = []byte{
	0x00, 0x61, 0x73, 0x6d, 0x01, 0x00, 0x00, 0x00,
	0x01, 0x04, 0x01, 0x60, 0x00, 0x00,
	0x02, 0x13, 0x01, 0x06, 0x6d, 0x6f, 0x64, 0x75, 0x6c, 0x65, 0x08, 0x69, 0x6d, 0x70, 0x6f, 0x72, 0x74, 0x65, 0x64, 0x00, 0x00,
	0x08, 0x01, 0x00,
}

func TestBrowserWebAssemblyInstantiatesAndCallsExport(t *testing.T) {
	js, _, _, err := Start(nil, nil)
	if err != nil {
		t.Fatalf("Start failed: %v", err)
	}
	if err := js.Runtime.Set("__wasmBytes", wasmAddModuleBytes); err != nil {
		t.Fatalf("set wasm bytes: %v", err)
	}

	v, err := js.Runtime.RunString(`
		var module = new WebAssembly.Module(new Uint8Array(__wasmBytes));
		var instance = new WebAssembly.Instance(module);
		[
			module instanceof WebAssembly.Module,
			instance instanceof WebAssembly.Instance,
			WebAssembly.Module.exports(module)[0].name,
			WebAssembly.Module.exports(module)[0].kind,
			instance.exports.add(20, 22)
		].join("|");
	`)
	if err != nil {
		t.Fatalf("RunString failed: %v", err)
	}
	if got, want := v.String(), "true|true|add|function|42"; got != want {
		t.Fatalf("unexpected WebAssembly result: got %q want %q", got, want)
	}
}

func TestBrowserWebAssemblyValidateAndMemory(t *testing.T) {
	js, _, _, err := Start(nil, nil)
	if err != nil {
		t.Fatalf("Start failed: %v", err)
	}
	if err := js.Runtime.Set("__wasmBytes", wasmAddModuleBytes); err != nil {
		t.Fatalf("set wasm bytes: %v", err)
	}

	v, err := js.Runtime.RunString(`
		var memory = new WebAssembly.Memory({ initial: 2 });
		[
			WebAssembly.validate(new Uint8Array(__wasmBytes)),
			WebAssembly.validate(new Uint8Array([1, 2, 3])),
			memory instanceof WebAssembly.Memory,
			memory.buffer instanceof ArrayBuffer,
			memory.buffer.byteLength,
			memory.grow(1),
			memory.buffer.byteLength
		].join("|");
	`)
	if err != nil {
		t.Fatalf("RunString failed: %v", err)
	}
	if got, want := v.String(), "true|false|true|true|131072|2|196608"; got != want {
		t.Fatalf("unexpected WebAssembly memory result: got %q want %q", got, want)
	}
}

func TestBrowserWebAssemblyImportedStartFunction(t *testing.T) {
	js, _, _, err := Start(nil, nil)
	if err != nil {
		t.Fatalf("Start failed: %v", err)
	}
	if err := js.Runtime.Set("__wasmBytes", wasmImportStartModuleBytes); err != nil {
		t.Fatalf("set wasm bytes: %v", err)
	}

	v, err := js.Runtime.RunString(`
		var called = 0;
		var module = new WebAssembly.Module(new Uint8Array(__wasmBytes));
		new WebAssembly.Instance(module, {
			module: {
				imported: function() { called += 1; }
			}
		});
		String(called);
	`)
	if err != nil {
		t.Fatalf("RunString failed: %v", err)
	}
	if got, want := v.String(), "1"; got != want {
		t.Fatalf("unexpected imported start result: got %q want %q", got, want)
	}
}
