package js

import (
	"context"
	"fmt"
	"sync/atomic"

	"github.com/dop251/goja"
	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"
)

const wasmPageSize = 64 * 1024

var wasmInstanceSeq uint64

type browserWASMModule struct {
	runtime  wazero.Runtime
	compiled wazero.CompiledModule
	bytes    []byte
}

type browserWASMInstance struct {
	runtime wazero.Runtime
	module  api.Module
}

func (js *JS) setupWebAssembly() {
	vm := js.Runtime
	ctx := context.Background()
	modules := make(map[*goja.Object]*browserWASMModule)
	instances := make(map[*goja.Object]*browserWASMInstance)

	mustRun := func(src string) {
		if _, err := vm.RunString(src); err != nil {
			panic(err)
		}
	}

	mustRun(`
		function __MycelWASMError(name, message) {
			this.name = name;
			this.message = message === undefined ? "" : String(message);
		}
		__MycelWASMError.prototype = Object.create(Error.prototype);
		__MycelWASMError.prototype.constructor = __MycelWASMError;
	`)

	wasm := vm.NewObject()
	moduleProto := vm.NewObject()
	instanceProto := vm.NewObject()
	memoryProto := vm.NewObject()
	tableProto := vm.NewObject()
	globalProto := vm.NewObject()
	errorProtos := make(map[string]*goja.Object)

	newWASMError := func(name string, err error) *goja.Object {
		msg := ""
		if err != nil {
			msg = err.Error()
		}
		if ctor := wasm.Get(name); ctor != nil && !goja.IsUndefined(ctor) && !goja.IsNull(ctor) {
			if obj, newErr := vm.New(ctor, vm.ToValue(msg)); newErr == nil {
				return obj
			}
		}
		obj := vm.NewObject()
		obj.Set("name", name)
		obj.Set("message", msg)
		if proto := errorProtos[name]; proto != nil {
			obj.SetPrototype(proto)
		}
		return obj
	}

	moduleFromValue := func(v goja.Value) (*goja.Object, *browserWASMModule, bool) {
		if obj, ok := v.(*goja.Object); ok {
			m, ok := modules[obj]
			return obj, m, ok
		}
		return nil, nil, false
	}

	compileModule := func(v goja.Value) (*goja.Object, *browserWASMModule, error) {
		bytes, err := wasmBufferSourceBytes(vm, v)
		if err != nil {
			return nil, nil, err
		}

		runtime := wazero.NewRuntime(ctx)
		compiled, err := runtime.CompileModule(ctx, bytes)
		if err != nil {
			runtime.Close(ctx)
			return nil, nil, err
		}

		obj := vm.NewObject()
		obj.SetPrototype(moduleProto)
		m := &browserWASMModule{
			runtime:  runtime,
			compiled: compiled,
			bytes:    bytes,
		}
		obj.DefineDataProperty(mycelWASMModuleKey, vm.ToValue(m), goja.FLAG_FALSE, goja.FLAG_FALSE, goja.FLAG_FALSE)
		modules[obj] = m
		return obj, m, nil
	}

	wrapMemory := func(buf []byte) *goja.Object {
		obj := vm.NewObject()
		obj.SetPrototype(memoryProto)
		obj.Set("buffer", vm.NewArrayBuffer(buf))
		obj.Set("grow", func(call goja.FunctionCall) goja.Value {
			delta := int(call.Argument(0).ToInteger())
			if delta < 0 {
				panic(vm.NewTypeError("WebAssembly.Memory.grow delta must be non-negative"))
			}
			current := obj.Get("buffer").Export().(goja.ArrayBuffer).Bytes()
			oldPages := len(current) / wasmPageSize
			next := append([]byte(nil), current...)
			next = append(next, make([]byte, delta*wasmPageSize)...)
			obj.Set("buffer", vm.NewArrayBuffer(next))
			return vm.ToValue(oldPages)
		})
		return obj
	}

	wrapExportedMemory := func(memory api.Memory) *goja.Object {
		buf := []byte(nil)
		if memory != nil && memory.Size() > 0 {
			if raw, ok := memory.Read(0, memory.Size()); ok {
				buf = raw
			}
		}
		return wrapMemory(buf)
	}

	wrapExportedFunction := func(fn api.Function) func(goja.FunctionCall) goja.Value {
		def := fn.Definition()
		paramTypes := def.ParamTypes()
		resultTypes := def.ResultTypes()
		return func(call goja.FunctionCall) goja.Value {
			if len(call.Arguments) < len(paramTypes) {
				panic(vm.NewTypeError("WebAssembly function called with too few arguments"))
			}
			params := make([]uint64, len(paramTypes))
			for i, typ := range paramTypes {
				params[i] = wasmEncodeValue(vm, typ, call.Argument(i))
			}
			results, err := fn.Call(ctx, params...)
			if err != nil {
				panic(newWASMError("RuntimeError", err))
			}
			if len(results) == 0 {
				return goja.Undefined()
			}
			values := make([]goja.Value, len(results))
			for i, raw := range results {
				typ := api.ValueTypeI32
				if i < len(resultTypes) {
					typ = resultTypes[i]
				}
				values[i] = wasmDecodeValue(vm, typ, raw)
			}
			if len(values) == 1 {
				return values[0]
			}
			return vm.ToValue(values)
		}
	}

	instantiateFunctionImports := func(runtime wazero.Runtime, compiled wazero.CompiledModule, importObject goja.Value) error {
		imports := compiled.ImportedFunctions()
		if len(imports) == 0 {
			return nil
		}
		if importObject == nil || goja.IsUndefined(importObject) || goja.IsNull(importObject) {
			return fmt.Errorf("missing import object")
		}

		root := importObject.ToObject(vm)
		builders := make(map[string]wazero.HostModuleBuilder)
		for _, def := range imports {
			importModule, importName, _ := def.Import()
			moduleVal := root.Get(importModule)
			if moduleVal == nil || goja.IsUndefined(moduleVal) || goja.IsNull(moduleVal) {
				return fmt.Errorf("import object is missing module %q", importModule)
			}
			importVal := moduleVal.ToObject(vm).Get(importName)
			jsFunc, ok := goja.AssertFunction(importVal)
			if !ok {
				return fmt.Errorf("import %q.%q is not callable", importModule, importName)
			}

			params := append([]api.ValueType(nil), def.ParamTypes()...)
			results := append([]api.ValueType(nil), def.ResultTypes()...)
			builder := builders[importModule]
			if builder == nil {
				builder = runtime.NewHostModuleBuilder(importModule)
				builders[importModule] = builder
			}
			builder.NewFunctionBuilder().WithGoModuleFunction(api.GoModuleFunc(func(ctx context.Context, mod api.Module, stack []uint64) {
				args := make([]goja.Value, len(params))
				for i, typ := range params {
					args[i] = wasmDecodeValue(vm, typ, stack[i])
				}
				ret, err := jsFunc(goja.Undefined(), args...)
				if err != nil {
					panic(err)
				}
				if len(results) == 0 {
					return
				}
				if len(results) == 1 {
					stack[0] = wasmEncodeValue(vm, results[0], ret)
					return
				}
				retObj := ret.ToObject(vm)
				for i, typ := range results {
					stack[i] = wasmEncodeValue(vm, typ, retObj.Get(fmt.Sprintf("%d", i)))
				}
			}), params, results).Export(importName)
		}

		for _, builder := range builders {
			if _, err := builder.Instantiate(ctx); err != nil {
				return err
			}
		}
		return nil
	}

	instantiateModule := func(module *browserWASMModule, importObject goja.Value) (*goja.Object, *browserWASMInstance, error) {
		runtime := module.runtime
		compiled := module.compiled
		if len(module.compiled.ImportedFunctions()) > 0 {
			runtime = wazero.NewRuntime(ctx)
			var err error
			compiled, err = runtime.CompileModule(ctx, module.bytes)
			if err != nil {
				runtime.Close(ctx)
				return nil, nil, err
			}
		}
		if err := instantiateFunctionImports(runtime, compiled, importObject); err != nil {
			if runtime != module.runtime {
				runtime.Close(ctx)
			}
			return nil, nil, err
		}

		name := fmt.Sprintf("mycel-browser-wasm-%d", atomic.AddUint64(&wasmInstanceSeq, 1))
		inst, err := runtime.InstantiateModule(ctx, compiled, wazero.NewModuleConfig().WithName(name))
		if err != nil {
			if runtime != module.runtime {
				runtime.Close(ctx)
			}
			return nil, nil, err
		}

		obj := vm.NewObject()
		obj.SetPrototype(instanceProto)
		exports := vm.NewObject()
		for name, fn := range inst.ExportedFunctionDefinitions() {
			if exported := inst.ExportedFunction(name); exported != nil && fn != nil {
				exports.Set(name, wrapExportedFunction(exported))
			}
		}
		for name := range inst.ExportedMemoryDefinitions() {
			exports.Set(name, wrapExportedMemory(inst.ExportedMemory(name)))
		}
		obj.Set("exports", exports)
		instance := &browserWASMInstance{runtime: runtime, module: inst}
		instances[obj] = instance
		return obj, instance, nil
	}

	moduleCtor := func(call goja.ConstructorCall) *goja.Object {
		obj, _, err := compileModule(call.Argument(0))
		if err != nil {
			panic(newWASMError("CompileError", err))
		}
		return obj
	}
	instanceCtor := func(call goja.ConstructorCall) *goja.Object {
		_, module, ok := moduleFromValue(call.Argument(0))
		if !ok {
			panic(vm.NewTypeError("WebAssembly.Instance requires a WebAssembly.Module"))
		}
		obj, _, err := instantiateModule(module, call.Argument(1))
		if err != nil {
			panic(newWASMError("LinkError", err))
		}
		return obj
	}
	memoryCtor := func(call goja.ConstructorCall) *goja.Object {
		desc := call.Argument(0).ToObject(vm)
		initial := int(desc.Get("initial").ToInteger())
		if initial < 0 {
			panic(vm.NewTypeError("WebAssembly.Memory initial must be non-negative"))
		}
		return wrapMemory(make([]byte, initial*wasmPageSize))
	}
	tableCtor := func(call goja.ConstructorCall) *goja.Object {
		obj := vm.NewObject()
		obj.SetPrototype(tableProto)
		desc := call.Argument(0).ToObject(vm)
		initial := int(desc.Get("initial").ToInteger())
		if initial < 0 {
			initial = 0
		}
		obj.Set("length", initial)
		obj.Set("get", func(call goja.FunctionCall) goja.Value { return goja.Null() })
		obj.Set("set", func(call goja.FunctionCall) goja.Value { return goja.Undefined() })
		obj.Set("grow", func(call goja.FunctionCall) goja.Value {
			old := int(obj.Get("length").ToInteger())
			delta := int(call.Argument(0).ToInteger())
			if delta < 0 {
				panic(vm.NewTypeError("WebAssembly.Table.grow delta must be non-negative"))
			}
			obj.Set("length", old+delta)
			return vm.ToValue(old)
		})
		return obj
	}
	globalCtor := func(call goja.ConstructorCall) *goja.Object {
		obj := vm.NewObject()
		obj.SetPrototype(globalProto)
		value := call.Argument(1)
		obj.Set("value", value)
		obj.Set("valueOf", func(call goja.FunctionCall) goja.Value { return obj.Get("value") })
		return obj
	}

	moduleFn := vm.ToValue(moduleCtor).ToObject(vm)
	instanceFn := vm.ToValue(instanceCtor).ToObject(vm)
	memoryFn := vm.ToValue(memoryCtor).ToObject(vm)
	tableFn := vm.ToValue(tableCtor).ToObject(vm)
	globalFn := vm.ToValue(globalCtor).ToObject(vm)
	moduleFn.Set("prototype", moduleProto)
	instanceFn.Set("prototype", instanceProto)
	memoryFn.Set("prototype", memoryProto)
	tableFn.Set("prototype", tableProto)
	globalFn.Set("prototype", globalProto)

	moduleFn.Set("exports", func(call goja.FunctionCall) goja.Value {
		_, module, ok := moduleFromValue(call.Argument(0))
		if !ok {
			panic(vm.NewTypeError("WebAssembly.Module.exports requires a WebAssembly.Module"))
		}
		var descriptors []map[string]string
		for name := range module.compiled.ExportedFunctions() {
			descriptors = append(descriptors, map[string]string{"name": name, "kind": "function"})
		}
		for name := range module.compiled.ExportedMemories() {
			descriptors = append(descriptors, map[string]string{"name": name, "kind": "memory"})
		}
		return vm.ToValue(descriptors)
	})
	moduleFn.Set("imports", func(call goja.FunctionCall) goja.Value {
		_, module, ok := moduleFromValue(call.Argument(0))
		if !ok {
			panic(vm.NewTypeError("WebAssembly.Module.imports requires a WebAssembly.Module"))
		}
		var descriptors []map[string]string
		for _, fn := range module.compiled.ImportedFunctions() {
			mod, name, _ := fn.Import()
			descriptors = append(descriptors, map[string]string{"module": mod, "name": name, "kind": "function"})
		}
		for _, mem := range module.compiled.ImportedMemories() {
			mod, name, _ := mem.Import()
			descriptors = append(descriptors, map[string]string{"module": mod, "name": name, "kind": "memory"})
		}
		return vm.ToValue(descriptors)
	})
	moduleFn.Set("customSections", func(call goja.FunctionCall) goja.Value {
		_, module, ok := moduleFromValue(call.Argument(0))
		if !ok {
			panic(vm.NewTypeError("WebAssembly.Module.customSections requires a WebAssembly.Module"))
		}
		name := call.Argument(1).String()
		var sections []goja.Value
		for _, section := range module.compiled.CustomSections() {
			if section.Name() == name {
				sections = append(sections, vm.ToValue(vm.NewArrayBuffer(append([]byte(nil), section.Data()...))))
			}
		}
		return vm.ToValue(sections)
	})

	wasm.Set("Module", moduleFn)
	wasm.Set("Instance", instanceFn)
	wasm.Set("Memory", memoryFn)
	wasm.Set("Table", tableFn)
	wasm.Set("Global", globalFn)

	wasm.Set("validate", func(call goja.FunctionCall) goja.Value {
		runtime := wazero.NewRuntime(ctx)
		defer runtime.Close(ctx)
		bytes, err := wasmBufferSourceBytes(vm, call.Argument(0))
		if err != nil {
			return vm.ToValue(false)
		}
		compiled, err := runtime.CompileModule(ctx, bytes)
		if err != nil {
			return vm.ToValue(false)
		}
		compiled.Close(ctx)
		return vm.ToValue(true)
	})

	wasm.Set("compile", func(call goja.FunctionCall) goja.Value {
		promise, resolve, reject := vm.NewPromise()
		obj, _, err := compileModule(call.Argument(0))
		if err != nil {
			reject(newWASMError("CompileError", err))
		} else {
			resolve(obj)
		}
		return vm.ToValue(promise)
	})

	wasm.Set("instantiate", func(call goja.FunctionCall) goja.Value {
		promise, resolve, reject := vm.NewPromise()
		if _, module, ok := moduleFromValue(call.Argument(0)); ok {
			instance, _, err := instantiateModule(module, call.Argument(1))
			if err != nil {
				reject(newWASMError("LinkError", err))
			} else {
				resolve(instance)
			}
			return vm.ToValue(promise)
		}

		moduleObj, module, err := compileModule(call.Argument(0))
		if err != nil {
			reject(newWASMError("CompileError", err))
			return vm.ToValue(promise)
		}
		instanceObj, _, err := instantiateModule(module, call.Argument(1))
		if err != nil {
			reject(newWASMError("LinkError", err))
			return vm.ToValue(promise)
		}
		result := vm.NewObject()
		result.Set("module", moduleObj)
		result.Set("instance", instanceObj)
		resolve(result)
		return vm.ToValue(promise)
	})

	wasm.Set("compileStreaming", func(call goja.FunctionCall) goja.Value {
		return wasmStreaming(vm, call.Argument(0), wasm.Get("compile"))
	})
	wasm.Set("instantiateStreaming", func(call goja.FunctionCall) goja.Value {
		return wasmStreaming(vm, call.Argument(0), wasm.Get("instantiate"))
	})
	wasm.DefineDataProperty("__mycelCloneModule", vm.ToValue(func(call goja.FunctionCall) goja.Value {
		obj, _, err := compileModule(call.Argument(0))
		if err != nil {
			panic(newWASMError("CompileError", err))
		}
		return obj
	}), goja.FLAG_FALSE, goja.FLAG_FALSE, goja.FLAG_FALSE)

	for _, name := range []string{"CompileError", "LinkError", "RuntimeError"} {
		errName := name
		proto := vm.NewObject()
		proto.Set("name", errName)
		proto.SetPrototype(vm.Get("Error").ToObject(vm).Get("prototype").ToObject(vm))
		errorProtos[errName] = proto
		ctor := func(call goja.ConstructorCall) *goja.Object {
			obj := vm.NewObject()
			obj.SetPrototype(errorProtos[errName])
			obj.Set("name", errName)
			obj.Set("message", call.Argument(0).String())
			return obj
		}
		fn := vm.ToValue(ctor).ToObject(vm)
		fn.Set("prototype", proto)
		wasm.Set(name, fn)
	}

	vm.Set("WebAssembly", wasm)
	vm.GlobalObject().Set("WebAssembly", wasm)

	_ = instances
}

func wasmBufferSourceBytes(vm *goja.Runtime, v goja.Value) ([]byte, error) {
	if v == nil || goja.IsUndefined(v) || goja.IsNull(v) {
		return nil, fmt.Errorf("expected BufferSource")
	}
	switch exported := v.Export().(type) {
	case []byte:
		return append([]byte(nil), exported...), nil
	case goja.ArrayBuffer:
		return append([]byte(nil), exported.Bytes()...), nil
	}

	obj := v.ToObject(vm)
	buffer := obj.Get("buffer")
	if buffer == nil || goja.IsUndefined(buffer) || goja.IsNull(buffer) {
		return nil, fmt.Errorf("expected BufferSource")
	}
	ab, ok := buffer.Export().(goja.ArrayBuffer)
	if !ok {
		return nil, fmt.Errorf("expected BufferSource")
	}
	raw := ab.Bytes()
	offset := int(obj.Get("byteOffset").ToInteger())
	length := int(obj.Get("byteLength").ToInteger())
	if length == 0 {
		length = len(raw) - offset
	}
	if offset < 0 || length < 0 || offset > len(raw) || offset+length > len(raw) {
		return nil, fmt.Errorf("BufferSource is out of range")
	}
	return append([]byte(nil), raw[offset:offset+length]...), nil
}

func wasmEncodeValue(vm *goja.Runtime, typ api.ValueType, v goja.Value) uint64 {
	switch typ {
	case api.ValueTypeI32:
		return uint64(uint32(v.ToInteger()))
	case api.ValueTypeI64:
		return uint64(v.ToInteger())
	case api.ValueTypeF32:
		return api.EncodeF32(float32(v.ToFloat()))
	case api.ValueTypeF64:
		return api.EncodeF64(v.ToFloat())
	default:
		return uint64(uintptr(0))
	}
}

func wasmDecodeValue(vm *goja.Runtime, typ api.ValueType, v uint64) goja.Value {
	switch typ {
	case api.ValueTypeI32:
		return vm.ToValue(int32(v))
	case api.ValueTypeI64:
		if bi := vm.Get("BigInt"); bi != nil && !goja.IsUndefined(bi) && !goja.IsNull(bi) {
			if call, ok := goja.AssertFunction(bi); ok {
				if out, err := call(goja.Undefined(), vm.ToValue(fmt.Sprintf("%d", int64(v)))); err == nil {
					return out
				}
			}
		}
		return vm.ToValue(int64(v))
	case api.ValueTypeF32:
		return vm.ToValue(float64(api.DecodeF32(v)))
	case api.ValueTypeF64:
		return vm.ToValue(api.DecodeF64(v))
	default:
		return goja.Null()
	}
}

func wasmStreaming(vm *goja.Runtime, source goja.Value, method goja.Value) goja.Value {
	src := `
		(function(source, method) {
			return Promise.resolve(source).then(function(response) {
				if (!response || typeof response.arrayBuffer !== "function") {
					throw new TypeError("WebAssembly streaming source must provide arrayBuffer()");
				}
				return response.arrayBuffer();
			}).then(function(buffer) {
				return method(buffer);
			});
		})
	`
	fn, err := vm.RunString(src)
	if err != nil {
		promise, _, reject := vm.NewPromise()
		reject(vm.NewTypeError("%s", err.Error()))
		return vm.ToValue(promise)
	}
	call, ok := goja.AssertFunction(fn)
	if !ok {
		promise, _, reject := vm.NewPromise()
		reject(vm.NewTypeError("internal WebAssembly streaming setup failed"))
		return vm.ToValue(promise)
	}
	result, err := call(goja.Undefined(), source, method)
	if err != nil {
		promise, _, reject := vm.NewPromise()
		reject(err)
		return vm.ToValue(promise)
	}
	return result
}
