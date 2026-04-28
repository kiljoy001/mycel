package js

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	"github.com/dop251/goja"
	log "github.com/psilva261/mycel/logger"
)

func (js *JS) initStoragePrototype(createProto func(string, *goja.Object) *goja.Object) {
	vm := js.Runtime
	storageProto := createProto("Storage", nil)

	storageProto.Set("getItem", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		data, _ := this.Get("__data").Export().(map[string]string)
		key := call.Argument(0).String()
		if val, ok := data[key]; ok {
			return vm.ToValue(val)
		}
		return goja.Null()
	})

	storageProto.Set("setItem", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		data, ok := this.Get("__data").Export().(map[string]string)
		if !ok {
			return goja.Undefined()
		}
		key := call.Argument(0).String()
		val := call.Argument(1).String()
		data[key] = val
		if this == js.Runtime.GlobalObject().Get("localStorage").ToObject(js.Runtime) {
			js.saveLocalStorage()
		}
		return goja.Undefined()
	})

	storageProto.Set("removeItem", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		data, ok := this.Get("__data").Export().(map[string]string)
		if !ok {
			return goja.Undefined()
		}
		key := call.Argument(0).String()
		delete(data, key)
		if this == js.Runtime.GlobalObject().Get("localStorage").ToObject(js.Runtime) {
			js.saveLocalStorage()
		}
		return goja.Undefined()
	})

	storageProto.Set("clear", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		data, ok := this.Get("__data").Export().(map[string]string)
		if !ok {
			return goja.Undefined()
		}
		for k := range data {
			delete(data, k)
		}
		if this == js.Runtime.GlobalObject().Get("localStorage").ToObject(js.Runtime) {
			js.saveLocalStorage()
		}
		return goja.Undefined()
	})

	storageProto.Set("key", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		data, _ := this.Get("__data").Export().(map[string]string)
		index := int(call.Argument(0).ToInteger())
		i := 0
		for k := range data {
			if i == index {
				return vm.ToValue(k)
			}
			i++
		}
		return goja.Null()
	})

	storageProto.DefineAccessorProperty("length",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			this := call.This.ToObject(vm)
			data, _ := this.Get("__data").Export().(map[string]string)
			return vm.ToValue(len(data))
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)
}

func (js *JS) createStorage(vm *goja.Runtime, data map[string]string) *goja.Object {
	obj := vm.NewObject()
	obj.SetPrototype(js.protos["Storage"])
	obj.Set("__data", data)
	return obj
}

func (js *JS) storageDir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	dir := filepath.Join(home, ".mycel", "storage")
	_ = os.MkdirAll(dir, 0755)
	return dir
}

func (js *JS) storagePath() string {
	if js.Fetcher == nil {
		return ""
	}
	u := js.Fetcher.Origin()
	if u == nil {
		return ""
	}
	host := u.Host
	if host == "" {
		host = "local"
	}
	host = strings.ReplaceAll(host, ":", "_")
	return filepath.Join(js.storageDir(), host+".json")
}

func (js *JS) loadLocalStorage() {
	path := js.storagePath()
	if path == "" {
		return
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return
	}
	_ = json.Unmarshal(b, &js.localStorage)
}

func (js *JS) saveLocalStorage() {
	path := js.storagePath()
	if path == "" {
		return
	}
	b, err := json.MarshalIndent(js.localStorage, "", "  ")
	if err != nil {
		log.Errorf("saveLocalStorage: %v", err)
		return
	}
	_ = os.WriteFile(path, b, 0644)
}
