package js

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/Plan9-Archive/libauth"
	"github.com/dop251/goja"
	"github.com/psilva261/go-libtab"
	log "github.com/psilva261/mycel/logger"
	"golang.org/x/crypto/argon2"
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
	return filepath.Join(js.storageDir(), host+".tab")
}

func (js *JS) loadLocalStorage() {
	path := js.storagePath()
	if path == "" {
		return
	}

	// Check if old .json file exists for transition
	oldPath := strings.TrimSuffix(path, ".tab") + ".json"
	if _, err := os.Stat(oldPath); err == nil {
		b, err := os.ReadFile(oldPath)
		if err == nil {
			if err := json.Unmarshal(b, &js.localStorage); err == nil {
				// Save immediately to the new encrypted .tab format and remove old file
				js.saveLocalStorage()
				_ = os.Remove(oldPath)
				return
			}
		}
	}

	key, err := js.getOrCreateStorageKey()
	if err != nil {
		log.Errorf("loadLocalStorage: failed to get key: %v", err)
		return
	}

	table, err := libtab.Open(path)
	if err != nil {
		// If file doesn't exist or is empty, just return
		return
	}

	for _, r := range table.Rows {
		k := r.Values["key"]
		encVal := r.Values["value"]
		if k == "" || encVal == "" {
			continue
		}
		decrypted, err := libtab.DecryptBody(encVal, key)
		if err != nil {
			log.Errorf("loadLocalStorage: failed to decrypt value for key %q: %v", k, err)
			continue
		}
		js.localStorage[k] = string(decrypted)
	}
}

func (js *JS) saveLocalStorage() {
	path := js.storagePath()
	if path == "" {
		return
	}

	key, err := js.getOrCreateStorageKey()
	if err != nil {
		log.Errorf("saveLocalStorage: failed to get key: %v", err)
		return
	}

	// The C libtab rejects typed columns through AddRow; store the encrypted
	// payload (with its "encrypted:" prefix) in an untyped cell instead.
	cols := []libtab.Column{
		{Name: "key"},
		{Name: "value"},
	}
	table := libtab.Create(path, "localstorage", cols)

	for k, v := range js.localStorage {
		encVal, err := libtab.EncryptBody([]byte(v), key)
		if err != nil {
			log.Errorf("saveLocalStorage: failed to encrypt value for key %q: %v", k, err)
			continue
		}
		if _, err := table.AddRow(map[string]string{
			"key":   k,
			"value": encVal,
		}); err != nil {
			log.Errorf("saveLocalStorage: add row for %q: %v", k, err)
		}
	}

	if err := table.Commit(); err != nil {
		log.Errorf("saveLocalStorage: commit failed: %v", err)
	}
}

func (js *JS) getOrCreateStorageKey() ([]byte, error) {
	// 1. Try Factotum
	uk, err := libauth.Getuserpasswd("proto=pass service=mycel")
	if err == nil && uk.Password != "" {
		salt := []byte("mycel-factotum-salt-2026")
		// Derive 32-byte key from the secret using Argon2id
		derived := argon2.IDKey([]byte(uk.Password), salt, 3, 65536, 1, 32)
		return derived, nil
	}

	// 2. Fallback to local keyfile
	dir := js.storageDir()
	if dir == "" {
		return nil, fmt.Errorf("storage directory not available")
	}
	keyPath := filepath.Join(dir, "key.bin")
	if b, err := os.ReadFile(keyPath); err == nil {
		if len(b) == 32 {
			return b, nil
		}
	}

	// Generate a new 32-byte key
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return nil, err
	}

	if err := os.WriteFile(keyPath, key, 0600); err != nil {
		return nil, err
	}
	return key, nil
}
