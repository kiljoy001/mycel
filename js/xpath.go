package js

import (
	"fmt"

	"github.com/dop251/goja"
	"github.com/psilva261/mycel/nodes"
)

func (js *JS) wrapXPathResult(result interface{}, resultType int) goja.Value {
	vm := js.Runtime
	xpathResultProto := js.protos["XPathResult"]

	obj := vm.NewObject()
	obj.SetPrototype(xpathResultProto)

	// Set resultType property
	obj.Set("resultType", resultType)

	// Populate result based on type
	switch resultType {
	case 1: // NUMBER_TYPE
		if n, ok := result.(float64); ok {
			obj.Set("numberValue", n)
		}
	case 2: // STRING_TYPE
		obj.Set("stringValue", fmt.Sprintf("%v", result))
	case 3: // BOOLEAN_TYPE
		if b, ok := result.(bool); ok {
			obj.Set("booleanValue", b)
		}
	case 9: // FIRST_ORDERED_NODE_TYPE
		if n, ok := result.(*nodes.Node); ok {
			obj.Set("singleNodeValue", js.wrapNode(n))
		}
	default:
		// Other types would need specific handling
	}

	return obj
}

func (js *JS) initXPathResultPrototype(createProto func(string, *goja.Object) *goja.Object) {
	vm := js.Runtime
	xpathResultProto := createProto("XPathResult", nil)
	xpathResultCtor := vm.Get("XPathResult").ToObject(vm)
	xpathConstants := map[string]int{
		"ANY_TYPE":                     0,
		"NUMBER_TYPE":                  1,
		"STRING_TYPE":                  2,
		"BOOLEAN_TYPE":                 3,
		"UNORDERED_NODE_ITERATOR_TYPE": 4,
		"ORDERED_NODE_ITERATOR_TYPE":   5,
		"UNORDERED_NODE_SNAPSHOT_TYPE": 6,
		"ORDERED_NODE_SNAPSHOT_TYPE":   7,
		"ANY_UNORDERED_NODE_TYPE":      8,
		"FIRST_ORDERED_NODE_TYPE":      9,
	}
	for k, v := range xpathConstants {
		xpathResultProto.Set(k, v)
		xpathResultCtor.Set(k, v)
	}
}
