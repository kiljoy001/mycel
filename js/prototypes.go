package js

import (
	"fmt"

	"github.com/dop251/goja"
	"github.com/psilva261/mycel/nodes"
	"golang.org/x/net/html"
)

func (js *JS) initPrototypes() {
	vm := js.Runtime

	createProto := func(name string, parent *goja.Object) *goja.Object {
		proto := vm.NewObject()
		if parent != nil {
			proto.SetPrototype(parent)
		}
		js.protos[name] = proto

		// Set Symbol.toStringTag so toString returns [object ClassName]
		symToStringTag := vm.Get("Symbol").ToObject(vm).Get("toStringTag")
		if sym, ok := symToStringTag.(*goja.Symbol); ok {
			proto.SetSymbol(sym, vm.ToValue(name))
		}

		helperName := "_create_" + name
		if existing := vm.Get(helperName); existing == nil || goja.IsUndefined(existing) {
			vm.Set(helperName, func(call goja.FunctionCall) goja.Value {
				instance := vm.NewObject()
				instance.SetPrototype(proto)
				if name == "Document" || name == "HTMLDocument" || name == "XMLDocument" {
					n := &nodes.Node{
						DomSubtree: &html.Node{
							Type: html.DocumentNode,
						},
						Wrappable: true,
					}
					instance.Set("__node", vm.ToValue(n))
					js.nodeCache[n] = instance
					js.defineDocumentLocation(instance, n)
					if name == "Document" || name == "XMLDocument" {
						instance.Set("_isXMLDocument", true)
						instance.Set("__contentType", "application/xml")
					}
				} else if name == "DocumentFragment" {
					n := &nodes.Node{
						DomSubtree: &html.Node{
							Type: html.NodeType(11),
						},
						Wrappable: true,
					}
					if name == "DocumentFragment" {
						if doc := js.Document; doc != nil {
							n.Owner = js.unwrapNode(doc)
						}
					}
					instance.Set("__node", vm.ToValue(n))
				} else if name == "Range" {
					instance.Set("__startContainer", js.Document)
					instance.Set("__startOffset", 0)
					instance.Set("__endContainer", js.Document)
					instance.Set("__endOffset", 0)
					js.mu.Lock()
					js.activeRanges = append(js.activeRanges, instance)
					js.mu.Unlock()
				}
				return instance
			})
		}

		vm.RunString(fmt.Sprintf("%s = function() { return %s(); };", name, helperName))
		ctor := vm.Get(name).ToObject(vm)
		ctor.Set("prototype", proto)
		proto.DefineDataProperty("constructor", ctor, goja.FLAG_TRUE, goja.FLAG_TRUE, goja.FLAG_FALSE)

		return proto
	}

	js.initEventTargetPrototype(createProto)
	js.initNodePrototype(createProto)
	for name, length := range map[string]int{"appendChild": 1, "insertBefore": 2, "replaceChild": 2, "removeChild": 1} {
		if fn := js.protos["Node"].Get(name); fn != nil && !goja.IsUndefined(fn) {
			fn.ToObject(vm).DefineDataProperty("length", vm.ToValue(length), goja.FLAG_TRUE, goja.FLAG_FALSE, goja.FLAG_TRUE)
		}
	}
	js.initAttrPrototype(createProto)
	js.initElementPrototype(createProto)
	js.initHTMLElementPrototype(createProto)
	js.initFormValidation()
	js.initBlockingAttributes()
	js.initDocumentPrototype(createProto)
	js.initDocumentExtras()
	js.initDocumentFragmentPrototype(createProto)
	js.initShadowRootPrototype(createProto)
	js.relocateMoveBefore()
	js.initCharacterDataPrototype(createProto)
	js.initDocumentTypePrototype(createProto)
	js.initProcessingInstructionPrototype(createProto)
	js.initCDATASectionPrototype(createProto)
	js.initCollectionsPrototypes(createProto)
	js.initEventPrototypes(createProto)
	js.initXPathResultPrototype(createProto)
	js.initStylePrototypes(createProto)
	js.initURLPrototypes(createProto)
	js.initMiscPrototypes(createProto)
	js.initXMLHttpRequestPrototype(createProto)
	js.initSelectionPrototype(createProto)
	js.initSelectionEditing()
	js.initEditingCommands()
	js.initRangePrototype(createProto)
	js.initStaticRangePrototype(createProto)
	js.initGeometryPrototypes(createProto)
	js.initTraversalPrototypes(createProto)
	js.initStoragePrototype(createProto)
	js.initAbortPrototype(createProto)
	js.initWebAnimationsPrototypes(createProto)
	js.initBlobPrototypes(createProto)
	js.initFetchPrototypes(createProto)
	js.initWorker(createProto)
	js.initFormData(createProto)
	js.initDOMParsingPrototypes(createProto)
	js.initReflectedAttributes()

	defineUnscopables := func(protoName string, names ...string) {
		proto := js.protos[protoName]
		if proto == nil {
			return
		}
		sym, ok := vm.Get("Symbol").ToObject(vm).Get("unscopables").(*goja.Symbol)
		if !ok {
			return
		}
		obj := vm.NewObject()
		for _, n := range names {
			obj.Set(n, true)
		}
		proto.SetSymbol(sym, obj)
	}
	childNodeUnscopables := []string{"before", "after", "replaceWith", "remove"}
	defineUnscopables("Element", append(append([]string{}, childNodeUnscopables...), "prepend", "append")...)
	defineUnscopables("CharacterData", childNodeUnscopables...)
	defineUnscopables("DocumentType", childNodeUnscopables...)
	defineUnscopables("Document", "prepend", "append", "replaceChildren")
	defineUnscopables("DocumentFragment", "prepend", "append", "replaceChildren")
	defineUnscopables("ShadowRoot", "prepend", "append", "replaceChildren")
}

func (js *JS) DefineReadOnlyProperty(obj *goja.Object, name string, getter func(goja.FunctionCall) goja.Value) {
	vm := js.Runtime
	obj.DefineAccessorProperty(name, vm.ToValue(getter), nil, goja.FLAG_TRUE, goja.FLAG_FALSE)
}

func (js *JS) DefineConstant(obj *goja.Object, name string, val goja.Value) {
	obj.DefineDataProperty(name, val, goja.FLAG_FALSE, goja.FLAG_FALSE, goja.FLAG_TRUE)
}

func (js *JS) DefineMethod(obj *goja.Object, name string, method func(goja.FunctionCall) goja.Value) {
	obj.Set(name, method)
}
