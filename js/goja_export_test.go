package js

import (
	"testing"

	"github.com/dop251/goja"
	"github.com/psilva261/mycel/nodes"
)

func TestGojaExport(t *testing.T) {
	vm := goja.New()
	n := &nodes.Node{Text: "test"}
	obj := vm.NewObject()
	obj.Set("__node", n)

	raw := obj.Get("__node")
	exported := raw.Export()

	if exported == nil {
		t.Fatal("exported is nil")
	}

	nodePtr, ok := exported.(*nodes.Node)
	if !ok {
		t.Fatalf("exported is not *nodes.Node, it is %T", exported)
	}

	if nodePtr != n {
		t.Fatal("exported pointer does not match original")
	}
}
