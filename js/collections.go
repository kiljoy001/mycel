package js

import (
	"strconv"
	"strings"

	"github.com/dop251/goja"
	log "github.com/psilva261/mycel/logger"
	"github.com/psilva261/mycel/nodes"
	"golang.org/x/net/html"
)

const htmlNamespace = "http://www.w3.org/1999/xhtml"

func (js *JS) wrapHTMLOptionsCollection(parent *nodes.Node) goja.Value {
	return js.wrapLiveHTMLCollection(parent, func(n *nodes.Node) bool {
		return n.Data() == "option"
	}, true)
}

func (js *JS) wrapHTMLCollection(ns []*nodes.Node) *goja.Object {
	vm := js.Runtime
	obj := vm.NewObject()
	obj.SetPrototype(js.protos["HTMLCollection"])

	// Store underlying list
	obj.Set("__collection", ns)
	// Mark as valid HTMLCollection for prototype chain check
	obj.Set("__isHTMLCollection", true)

	// Set indexed properties
	for i, n := range ns {
		obj.Set(strconv.Itoa(i), js.wrapNode(n))
	}

	return obj
}

func (js *JS) wrapLiveHTMLCollection(parent *nodes.Node, filter func(*nodes.Node) bool, recursive bool) goja.Value {
	vm := js.Runtime
	obj := vm.NewObject()
	obj.SetPrototype(js.protos["HTMLCollection"])
	obj.Set("__parent", js.wrapNode(parent))
	obj.Set("__filter", filter)
	obj.Set("__recursive", recursive)
	// Mark as valid HTMLCollection for prototype chain check
	obj.Set("__isHTMLCollection", true)

	return js.wrapCollectionWithProxy(obj)
}

func (js *JS) wrapLiveFilteredNodeList(parent *nodes.Node, filter func(*nodes.Node) bool) goja.Value {
	vm := js.Runtime
	obj := vm.NewObject()
	obj.SetPrototype(js.protos["NodeList"])
	obj.Set("__parent", js.wrapNode(parent))
	obj.Set("__filter", filter)
	obj.Set("__recursive", true)
	return js.wrapCollectionWithProxy(obj)
}

func (js *JS) wrapCollectionWithProxy(obj *goja.Object) goja.Value {
	vm := js.Runtime
	proxyCtor, _ := goja.AssertConstructor(vm.Get("Proxy"))

	// Helper to check if a property is an indexed property (0 to 2^32-2)
	// Per WebIDL spec, array index is in range [0, 2^32-2]
	isIndex := func(prop string) (int, bool) {
		if len(prop) == 0 {
			return 0, false
		}
		// Must be a non-negative integer <= 2^32 - 2
		i, err := strconv.ParseInt(prop, 10, 64)
		if err != nil {
			return 0, false
		}
		// Array indices are in range [0, 2^32-2]
		// 2^32-1 (4294967295) is NOT a valid index, it's a named property
		if i < 0 || i > 4294967294 { // 2^32 - 2
			return 0, false
		}
		// Must not have leading zeros (except "0" itself)
		if len(prop) > 1 && prop[0] == '0' {
			return 0, false
		}
		return int(i), true
	}

	namedMatches := func(n *nodes.Node, prop string) bool {
		if n == nil || prop == "" {
			return false
		}
		if n.Attr("id") == prop {
			return true
		}
		return n.Attr("name") == prop && js.elementNamespace(n) == htmlNamespace
	}

	// Helper to get collection items
	getCollectionItems := func(target *goja.Object) []*nodes.Node {
		// Check for live collection
		if parentVal := target.Get("__parent"); parentVal != nil && !goja.IsUndefined(parentVal) {
			parent := js.unwrapNode(parentVal)
			if parent != nil {
				var filter func(*nodes.Node) bool
				if val := target.Get("__filter"); val != nil {
					filter, _ = val.Export().(func(*nodes.Node) bool)
				}
				var res []*nodes.Node
				recursive := false
				if val := target.Get("__recursive"); val != nil {
					if b, ok := val.Export().(bool); ok && b {
						recursive = true
					}
				}
				if recursive {
					var walk func(*nodes.Node)
					walk = func(n *nodes.Node) {
						for _, c := range n.Children {
							if filter == nil || filter(c) {
								res = append(res, c)
							}
							walk(c)
						}
					}
					walk(parent)
				} else {
					for _, c := range parent.Children {
						if filter == nil || filter(c) {
							res = append(res, c)
						}
					}
				}
				return res
			}
		}
		// Static collection
		if raw := target.Get("__collection"); raw != nil && !goja.IsUndefined(raw) {
			if nodesList, ok := raw.Export().([]*nodes.Node); ok {
				return nodesList
			}
		}
		return nil
	}

	// Helper to get named items (id and name attributes)
	// Only HTML namespace elements contribute named properties
	getNamedItemKeys := func(target *goja.Object) []string {
		items := getCollectionItems(target)
		seen := make(map[string]bool)
		var names []string
		for _, n := range items {
			// Any element's id contributes a named property.
			if id := n.Attr("id"); id != "" && !seen[id] {
				seen[id] = true
				names = append(names, id)
			}
			// Only HTML-namespace elements contribute name attributes.
			if js.elementNamespace(n) != htmlNamespace {
				continue
			}
			if name := n.Attr("name"); name != "" && !seen[name] {
				seen[name] = true
				names = append(names, name)
			}
		}
		return names
	}

	handler := vm.NewObject()

	// Variable to store the proxy reference for validity checking
	var proxyRef goja.Value

	hasOwnProp := func(target *goja.Object, prop string) (goja.Value, bool) {
		if prop == "" || strings.HasPrefix(prop, "__") {
			return nil, false
		}
		objCtor := vm.Get("Object").ToObject(vm)
		hop, ok := goja.AssertFunction(objCtor.Get("hasOwnProperty"))
		if !ok {
			return nil, false
		}
		res, err := hop(target, vm.ToValue(prop))
		if err != nil || res == nil || !res.ToBoolean() {
			return nil, false
		}
		return target.Get(prop), true
	}

	ownDescriptor := func(target *goja.Object, prop string) goja.Value {
		if prop == "" || strings.HasPrefix(prop, "__") {
			return goja.Undefined()
		}
		objCtor := vm.Get("Object").ToObject(vm)
		gopd, ok := goja.AssertFunction(objCtor.Get("getOwnPropertyDescriptor"))
		if !ok {
			return goja.Undefined()
		}
		desc, _ := gopd(goja.Undefined(), target, vm.ToValue(prop))
		if desc == nil {
			return goja.Undefined()
		}
		return desc
	}

	descFlag := func(desc *goja.Object, name string) goja.Flag {
		v := desc.Get(name)
		if v != nil && !goja.IsUndefined(v) && v.ToBoolean() {
			return goja.FLAG_TRUE
		}
		return goja.FLAG_FALSE
	}

	handler.Set("get", func(call goja.FunctionCall) goja.Value {
		target := call.Argument(0).ToObject(vm)
		propVal := call.Argument(1)
		prop := propVal.String()
		receiver := call.Argument(2)

		// 1. Check for Symbol access
		if _, ok := propVal.(*goja.Symbol); ok {
			return target.GetSymbol(propVal.(*goja.Symbol))
		}

		// 2. For legacy platform object properties, check if receiver is the actual HTMLCollection
		// Per WebIDL spec, these methods require a valid this value
		if prop == "length" || prop == "item" || prop == "namedItem" {
			// The receiver must be either:
			// 1. The proxy itself (proxyRef)
			// 2. The target object (for direct access)
			// 3. An object that has __isHTMLCollection as its own property
			if receiver != nil && !goja.IsUndefined(receiver) && !goja.IsNull(receiver) {
				receiverObj := receiver.ToObject(vm)
				// Check if receiver is the proxy we created
				if proxyRef != nil && receiverObj.SameAs(proxyRef.ToObject(vm)) {
					// Receiver is the proxy - valid
				} else if receiverObj.SameAs(target) {
					// Receiver is the target - valid
				} else {
					// Check if receiver has __isHTMLCollection as an OWN property
					// This handles the case where __isHTMLCollection was explicitly set
					marker := receiverObj.Get("__isHTMLCollection")
					if marker == nil || goja.IsUndefined(marker) || !marker.ToBoolean() {
						// The receiver does not have __isHTMLCollection - not a valid HTMLCollection
						panic(vm.NewTypeError("Illegal invocation"))
					}
					// Check if it's an own property
					keys := receiverObj.Keys()
					hasOwnMarker := false
					for _, k := range keys {
						if k == "__isHTMLCollection" {
							hasOwnMarker = true
							break
						}
					}
					if !hasOwnMarker {
						// Marker is inherited from prototype - not a valid HTMLCollection
						panic(vm.NewTypeError("Illegal invocation"))
					}
				}
			}
		}

		// 3. Numeric index (only for indices <= 2^32-2) - CHECK BEFORE PROTOTYPE LOOKUP
		// This ensures indexed properties take precedence over prototype properties
		if idx, ok := isIndex(prop); ok {
			itemFn, ok := goja.AssertFunction(target.Get("item"))
			if ok {
				val, _ := itemFn(target, vm.ToValue(idx))
				// Per spec, indexed access returns undefined for out-of-bounds, not null
				if goja.IsNull(val) {
					return goja.Undefined()
				}
				if val != nil && !goja.IsUndefined(val) {
					return val
				}
			}
		}

		// 4. Check for expando properties (user-set properties) - BEFORE NAMED PROPERTIES
		// Expandos shadow named properties for property access
		expandoKey := "__expando_" + prop
		if expandoVal := target.Get(expandoKey); expandoVal != nil && !goja.IsUndefined(expandoVal) {
			return expandoVal
		}
		if val, own := hasOwnProp(target, prop); own {
			return val
		}

		// 5. Named item (for non-empty strings) - CHECK BEFORE PROTOTYPE LOOKUP
		// This ensures named properties take precedence over prototype properties
		if prop != "" {
			items := getCollectionItems(target)
			var matches []*nodes.Node
			for _, n := range items {
				if namedMatches(n, prop) {
					matches = append(matches, n)
				}
			}
			if len(matches) > 0 {
				marker := target.Get("__isFormControls")
				if len(matches) > 1 && marker != nil && !goja.IsUndefined(marker) && marker.ToBoolean() {
					return js.newRadioNodeList(matches)
				}
				return js.wrapNode(matches[0])
			}
		}

		// 6. Existing property on target (length, item, namedItem, etc)
		if val := target.Get(prop); val != nil && !goja.IsUndefined(val) {
			return val
		}

		return goja.Undefined()
	})

	handler.Set("has", func(call goja.FunctionCall) goja.Value {
		target := call.Argument(0).ToObject(vm)
		propVal := call.Argument(1)
		prop := propVal.String()

		// Check for Symbol
		if _, ok := propVal.(*goja.Symbol); ok {
			return vm.ToValue(target.GetSymbol(propVal.(*goja.Symbol)) != nil)
		}

		// Check expando FIRST - expandos shadow everything
		expandoKey := "__expando_" + prop
		if expandoVal := target.Get(expandoKey); expandoVal != nil && !goja.IsUndefined(expandoVal) {
			return vm.ToValue(true)
		}
		if _, own := hasOwnProp(target, prop); own {
			return vm.ToValue(true)
		}

		// Check index (only for indices <= 2^32-2)
		if idx, ok := isIndex(prop); ok {
			itemFn, ok := goja.AssertFunction(target.Get("item"))
			if ok {
				val, _ := itemFn(target, vm.ToValue(idx))
				if val != nil && !goja.IsNull(val) && !goja.IsUndefined(val) {
					return vm.ToValue(true)
				}
			}
			return vm.ToValue(false)
		}

		if prop != "" {
			items := getCollectionItems(target)
			for _, n := range items {
				if namedMatches(n, prop) {
					return vm.ToValue(true)
				}
			}
		}

		// Check target's own properties
		if val := target.Get(prop); val != nil && !goja.IsUndefined(val) {
			return vm.ToValue(true)
		}

		return vm.ToValue(false)
	})

	handler.Set("ownKeys", func(call goja.FunctionCall) goja.Value {
		target := call.Argument(0).ToObject(vm)
		seen := make(map[string]bool)
		var keys []goja.Value

		// 1. Numeric indices
		lengthVal := target.Get("length")
		if lengthVal != nil {
			length := lengthVal.ToInteger()
			for i := int64(0); i < length; i++ {
				key := strconv.FormatInt(i, 10)
				seen[key] = true
				keys = append(keys, vm.ToValue(key))
			}
		}

		// 2. Named properties (id/name attributes); HTMLCollection only.
		isHTMLCollection := false
		if v := target.Get("__isHTMLCollection"); v != nil && !goja.IsUndefined(v) && !goja.IsNull(v) {
			isHTMLCollection = v.ToBoolean()
		}
		if isHTMLCollection {
			names := getNamedItemKeys(target)
			for _, name := range names {
				if !seen[name] {
					seen[name] = true
					keys = append(keys, vm.ToValue(name))
				}
			}
		}

		// 3. Expando properties
		for _, k := range target.Keys() {
			if strings.HasPrefix(k, "__expando_") {
				name := strings.TrimPrefix(k, "__expando_")
				if !seen[name] {
					seen[name] = true
					keys = append(keys, vm.ToValue(name))
				}
			}
		}

		// 4. Target's own properties, filtering internals and WebIDL "length"
		for _, k := range target.Keys() {
			if k == "length" {
				continue
			}
			if !strings.HasPrefix(k, "__") && !seen[k] {
				keys = append(keys, vm.ToValue(k))
				seen[k] = true
			}
		}

		return vm.ToValue(keys)
	})

	handler.Set("getOwnPropertyDescriptor", func(call goja.FunctionCall) goja.Value {
		target := call.Argument(0).ToObject(vm)
		prop := call.Argument(1).String()

		if strings.HasPrefix(prop, "__") {
			return goja.Undefined()
		}

		// Check expando FIRST
		expandoKey := "__expando_" + prop
		if expandoVal := target.Get(expandoKey); expandoVal != nil && !goja.IsUndefined(expandoVal) {
			desc := vm.NewObject()
			desc.Set("value", expandoVal)
			desc.Set("writable", true)
			desc.Set("enumerable", true)
			desc.Set("configurable", true)
			return desc
		}

		// Check indexed property
		if idx, ok := isIndex(prop); ok {
			itemFn, ok := goja.AssertFunction(target.Get("item"))
			if ok {
				val, _ := itemFn(target, vm.ToValue(idx))
				if val != nil && !goja.IsNull(val) && !goja.IsUndefined(val) {
					desc := vm.NewObject()
					desc.Set("value", val)
					desc.Set("writable", false)
					desc.Set("enumerable", true)
					desc.Set("configurable", true)
					return desc
				}
			}
			return goja.Undefined()
		}

		if desc := ownDescriptor(target, prop); desc != nil && !goja.IsUndefined(desc) {
			return desc
		}

		if prop != "" {
			items := getCollectionItems(target)
			for _, n := range items {
				if namedMatches(n, prop) {
					desc := vm.NewObject()
					desc.Set("value", js.wrapNode(n))
					desc.Set("writable", false)
					desc.Set("enumerable", false)
					desc.Set("configurable", true)
					return desc
				}
			}
		}

		// Fallback: use Object.getOwnPropertyDescriptor
		objCtor := vm.Get("Object").ToObject(vm)
		gopd, _ := goja.AssertFunction(objCtor.Get("getOwnPropertyDescriptor"))
		desc, _ := gopd(goja.Undefined(), target, vm.ToValue(prop))
		return desc
	})

	// Helper to check if a named property exists (HTML namespace only)
	getNamedItem := func(target *goja.Object, name string) *nodes.Node {
		items := getCollectionItems(target)
		for _, n := range items {
			ns := n.DomSubtree.Namespace
			if ns != "" && ns != htmlNamespace {
				continue // Skip non-HTML namespace elements
			}
			if n.Attr("id") == name || n.Attr("name") == name {
				return n
			}
		}
		return nil
	}

	handler.Set("set", func(call goja.FunctionCall) goja.Value {
		target := call.Argument(0).ToObject(vm)
		propVal := call.Argument(1)
		prop := propVal.String()
		value := call.Argument(2)
		receiver := call.Argument(3)

		// Check whether the receiver is the collection proxy itself. Any other
		// receiver (for example Object.create(collection)) receives a plain own
		// property instead of a named/expando property on the collection.
		receiverIsProxy := true
		if receiver != nil && !goja.IsUndefined(receiver) && !goja.IsNull(receiver) {
			receiverObj := receiver.ToObject(vm)
			if proxyRef != nil {
				receiverIsProxy = receiverObj.SameAs(proxyRef.ToObject(vm))
			} else {
				receiverIsProxy = receiverObj.SameAs(target)
			}
		}

		// Check if it's an indexed property (always read-only for existing indices)
		if idx, ok := isIndex(prop); ok {
			// Check if this index exists or is at/after length
			lengthVal := target.Get("length")
			if lengthVal != nil {
				length := lengthVal.ToInteger()
				// For indices within length, setting is not allowed (read-only)
				// Return false to trigger TypeError in strict mode
				if int64(idx) < length {
					return vm.ToValue(false)
				}
			}
			// For indices past length, also not allowed per spec
			return vm.ToValue(false)
		}

		// Check if an expando already exists - expandos can always be updated
		expandoKey := "__expando_" + prop
		if expandoVal := target.Get(expandoKey); expandoVal != nil && !goja.IsUndefined(expandoVal) {
			// Update existing expando
			target.Set(expandoKey, value)
			return vm.ToValue(true)
		}

		// An own data property (created by Object.defineProperty) takes
		// priority and can be updated only while it is writable.
		if _, own := hasOwnProp(target, prop); own {
			if desc := ownDescriptor(target, prop); desc != nil && !goja.IsUndefined(desc) {
				if w := desc.ToObject(vm).Get("writable"); w != nil && !goja.IsUndefined(w) && !w.ToBoolean() {
					return vm.ToValue(false)
				}
			}
			target.Set(prop, value)
			return vm.ToValue(true)
		}

		// Check if it's a named property that exists (HTML namespace only)
		// Named properties are read-only - expandos cannot override them at the same name
		if receiverIsProxy && prop != "" && getNamedItem(target, prop) != nil {
			// Named property exists on the collection itself, can't overwrite
			// Return false to trigger TypeError in strict mode
			return vm.ToValue(false)
		}

		// If the receiver is a different object, define the property on it.
		if !receiverIsProxy {
			receiverObj := receiver.ToObject(vm)
			// Use DefineDataProperty to avoid triggering the proxy again
			receiverObj.DefineDataProperty(prop, value, goja.FLAG_TRUE, goja.FLAG_TRUE, goja.FLAG_TRUE)
			return vm.ToValue(true)
		}

		// Store as expando on target
		target.Set(expandoKey, value)
		return vm.ToValue(true)
	})

	handler.Set("deleteProperty", func(call goja.FunctionCall) goja.Value {
		target := call.Argument(0).ToObject(vm)
		propVal := call.Argument(1)
		prop := propVal.String()

		// Check expando first
		expandoKey := "__expando_" + prop
		if expandoVal := target.Get(expandoKey); expandoVal != nil && !goja.IsUndefined(expandoVal) {
			target.Delete(expandoKey)
			return vm.ToValue(true)
		}

		// An own data property can be deleted only while configurable.
		if _, own := hasOwnProp(target, prop); own {
			if desc := ownDescriptor(target, prop); desc != nil && !goja.IsUndefined(desc) {
				if c := desc.ToObject(vm).Get("configurable"); c != nil && !goja.IsUndefined(c) && !c.ToBoolean() {
					return vm.ToValue(false)
				}
			}
			target.Delete(prop)
			return vm.ToValue(true)
		}

		// Handle indexed properties (only for valid indices 0 to 2^32-2)
		if idx, ok := isIndex(prop); ok {
			// Check if the index is within range
			itemFn, ok := goja.AssertFunction(target.Get("item"))
			if ok {
				val, _ := itemFn(target, vm.ToValue(idx))
				if val != nil && !goja.IsNull(val) && !goja.IsUndefined(val) {
					// Index within range - can't delete indexed properties
					return vm.ToValue(false)
				}
			}
			// Index out of range - no indexed property, return true
			return vm.ToValue(true)
		}

		// Check if it's a named property that exists (HTML namespace only)
		if prop != "" && getNamedItem(target, prop) != nil {
			// Named property exists, can't delete
			return vm.ToValue(false)
		}

		// Property doesn't exist, return true
		return vm.ToValue(true)
	})

	handler.Set("defineProperty", func(call goja.FunctionCall) goja.Value {
		target := call.Argument(0).ToObject(vm)
		prop := call.Argument(1).String()
		desc := call.Argument(2).ToObject(vm)

		// Indexed and existing named properties cannot be redefined.
		if _, ok := isIndex(prop); ok {
			return vm.ToValue(false)
		}
		if prop != "" && getNamedItem(target, prop) != nil {
			return vm.ToValue(false)
		}

		val := desc.Get("value")
		if val == nil || goja.IsUndefined(val) {
			// Accessor descriptors are not supported by legacy platform objects.
			return vm.ToValue(false)
		}

		// A real own data property must back the trap result, otherwise the
		// proxy invariants reject a non-configurable definition.
		target.Delete("__expando_" + prop)
		target.DefineDataProperty(prop, val, descFlag(desc, "writable"), descFlag(desc, "enumerable"), descFlag(desc, "configurable"))
		return vm.ToValue(true)
	})

	p, err := proxyCtor(nil, obj, handler)
	if err != nil {
		log.Errorf("Failed to create Proxy: %v", err)
		return obj
	}
	// Store the proxy reference for validity checking in the get handler
	proxyRef = p
	return p
}

func (js *JS) initCollectionsPrototypes(createProto func(string, *goja.Object) *goja.Object) {
	vm := js.Runtime

	normalizeToken := func(attr, token string) string {
		token = trimASCIIWhitespace(token)
		if strings.EqualFold(attr, "rel") {
			token = strings.ToLower(token)
		}
		return token
	}

	// validateToken implements the DOMTokenList token validation steps.
	validateToken := func(attr, token string) string {
		if token == "" {
			js.throwDOMException("SyntaxError", "The token provided must not be empty.")
		}
		for _, r := range token {
			if r == ' ' || r == '\t' || r == '\n' || r == '\f' || r == '\r' {
				js.throwDOMException("InvalidCharacterError", "The token provided contains HTML space characters, which are not valid in tokens.")
			}
		}
		if strings.EqualFold(attr, "rel") {
			token = strings.ToLower(token)
		}
		return token
	}

	// validateReplaceToken implements the two-phase DOMTokenList.replace()
	// validation order.
	validateReplaceToken := func(attr, token, newToken string) (string, string) {
		if token == "" || newToken == "" {
			js.throwDOMException("SyntaxError", "The token provided must not be empty.")
		}
		for _, t := range []string{token, newToken} {
			for _, r := range t {
				if r == ' ' || r == '\t' || r == '\n' || r == '\f' || r == '\r' {
					js.throwDOMException("InvalidCharacterError", "The token provided contains HTML space characters, which are not valid in tokens.")
				}
			}
		}
		if strings.EqualFold(attr, "rel") {
			token = strings.ToLower(token)
			newToken = strings.ToLower(newToken)
		}
		return token, newToken
	}

	// Helper to get unique tokens from a token-list attribute (per spec)
	getUniqueTokens := func(attrName, attrVal string) []string {
		// Split by ASCII whitespace and deduplicate while preserving order
		seen := make(map[string]bool)
		var result []string
		for _, part := range splitASCIISpaceSeparatedTokens(attrVal) {
			part = normalizeToken(attrName, part)
			if part == "" {
				continue
			}
			if !seen[part] {
				seen[part] = true
				result = append(result, part)
			}
		}
		return result
	}

	tokenAttrName := func(this *goja.Object) string {
		if attr := this.Get("__attr"); attr != nil && !goja.IsUndefined(attr) && !goja.IsNull(attr) {
			s := strings.TrimSpace(attr.String())
			if s != "" {
				return s
			}
		}
		return "class"
	}

	getTokensFor := func(this *goja.Object, n *nodes.Node) []string {
		attrName := tokenAttrName(this)
		return getUniqueTokens(attrName, n.Attr(attrName))
	}

	// Helper to update token-list attribute with tokens
	setTokensFor := func(this *goja.Object, n *nodes.Node, tokens []string) {
		attrName := tokenAttrName(this)
		normalized := make([]string, 0, len(tokens))
		for _, tok := range tokens {
			tok = normalizeToken(attrName, tok)
			if tok != "" {
				normalized = append(normalized, tok)
			}
		}
		if len(normalized) == 0 && !n.HasAttr(attrName) {
			return
		}
		n.SetAttr(attrName, strings.Join(normalized, " "))
		js.handleElementAttributeMutation(n, attrName)
		js.markDirty() // Trigger layout update after classList change
	}

	domTokenListProto := createProto("DOMTokenList", nil)
	domTokenListProto.Set("add", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		n := js.unwrapNode(this.Get("__node"))
		if n == nil {
			return goja.Undefined()
		}
		attrName := tokenAttrName(this)
		tokens := getTokensFor(this, n)
		for _, arg := range call.Arguments {
			s := validateToken(attrName, arg.String())
			found := false
			for _, t := range tokens {
				if t == s {
					found = true
					break
				}
			}
			if !found {
				tokens = append(tokens, s)
			}
		}
		setTokensFor(this, n, tokens)
		return goja.Undefined()
	})

	domTokenListProto.Set("remove", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		n := js.unwrapNode(this.Get("__node"))
		if n == nil {
			return goja.Undefined()
		}
		attrName := tokenAttrName(this)
		tokens := getTokensFor(this, n)
		for _, arg := range call.Arguments {
			s := validateToken(attrName, arg.String())
			var next []string
			for _, t := range tokens {
				if t != s {
					next = append(next, t)
				}
			}
			tokens = next
		}
		setTokensFor(this, n, tokens)
		return goja.Undefined()
	})

	domTokenListProto.Set("contains", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		n := js.unwrapNode(this.Get("__node"))
		if n == nil {
			return vm.ToValue(false)
		}
		attrName := tokenAttrName(this)
		tokens := getTokensFor(this, n)
		s := call.Argument(0).String()
		if strings.EqualFold(attrName, "rel") {
			s = strings.ToLower(s)
		}
		for _, t := range tokens {
			if t == s {
				return vm.ToValue(true)
			}
		}
		return vm.ToValue(false)
	})

	domTokenListProto.Set("supports", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		attrName := tokenAttrName(this)
		token := strings.ToLower(trimASCIIWhitespace(call.Argument(0).String()))
		if strings.EqualFold(attrName, "blocking") {
			return vm.ToValue(token == "render")
		}
		if !strings.EqualFold(attrName, "rel") {
			panic(vm.NewTypeError("supports is only defined for relList"))
		}
		switch token {
		case "stylesheet", "alternate", "preload", "modulepreload", "icon", "author", "help", "license", "next", "prev", "dns-prefetch", "preconnect", "prefetch", "prerender":
			return vm.ToValue(true)
		default:
			return vm.ToValue(false)
		}
	})

	domTokenListProto.Set("toggle", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		n := js.unwrapNode(this.Get("__node"))
		if n == nil {
			return vm.ToValue(false)
		}
		attrName := tokenAttrName(this)
		tokens := getTokensFor(this, n)
		s := validateToken(attrName, call.Argument(0).String())
		foundIdx := -1
		for i, t := range tokens {
			if t == s {
				foundIdx = i
				break
			}
		}

		force := false
		hasForce := false
		if len(call.Arguments) > 1 {
			force = call.Argument(1).ToBoolean()
			hasForce = true
		}

		if foundIdx >= 0 {
			if hasForce && force {
				return vm.ToValue(true)
			}
			// Remove
			tokens = append(tokens[:foundIdx], tokens[foundIdx+1:]...)
			setTokensFor(this, n, tokens)
			return vm.ToValue(false)
		} else {
			if hasForce && !force {
				return vm.ToValue(false)
			}
			// Add
			tokens = append(tokens, s)
			setTokensFor(this, n, tokens)
			return vm.ToValue(true)
		}
	})

	domTokenListProto.Set("replace", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		n := js.unwrapNode(this.Get("__node"))
		if n == nil {
			return vm.ToValue(false)
		}
		attrName := tokenAttrName(this)
		oldToken, newToken := validateReplaceToken(attrName, call.Argument(0).String(), call.Argument(1).String())
		tokens := getTokensFor(this, n)
		found := -1
		exists := false
		for i, t := range tokens {
			if t == oldToken && found == -1 {
				found = i
			}
			if t == newToken {
				exists = true
			}
		}
		if found == -1 {
			return vm.ToValue(false)
		}
		_ = exists
		tokens[found] = newToken
		seen := make(map[string]bool, len(tokens))
		deduped := tokens[:0]
		for _, t := range tokens {
			if seen[t] {
				continue
			}
			seen[t] = true
			deduped = append(deduped, t)
		}
		setTokensFor(this, n, deduped)
		return vm.ToValue(true)
	})

	domTokenListProto.Set("item", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		n := js.unwrapNode(this.Get("__node"))
		if n == nil {
			return goja.Null()
		}
		idx := int(call.Argument(0).ToInteger())
		tokens := getTokensFor(this, n)
		if idx >= 0 && idx < len(tokens) {
			return vm.ToValue(tokens[idx])
		}
		return goja.Null() // spec says null for out-of-bounds
	})

	domTokenListProto.DefineAccessorProperty("length",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			this := call.This.ToObject(vm)
			n := js.unwrapNode(this.Get("__node"))
			if n == nil {
				return vm.ToValue(0)
			}
			return vm.ToValue(len(getTokensFor(this, n)))
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	domTokenListProto.DefineAccessorProperty("value",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			this := call.This.ToObject(vm)
			n := js.unwrapNode(this.Get("__node"))
			if n == nil {
				return vm.ToValue("")
			}
			return vm.ToValue(n.Attr(tokenAttrName(this)))
		}),
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			this := call.This.ToObject(vm)
			n := js.unwrapNode(this.Get("__node"))
			if n != nil {
				attrName := tokenAttrName(this)
				n.SetAttr(attrName, call.Argument(0).String())
				js.handleElementAttributeMutation(n, attrName)
			}
			return goja.Undefined()
		}), goja.FLAG_TRUE, goja.FLAG_TRUE)

	domTokenListProto.Set("toString", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		n := js.unwrapNode(this.Get("__node"))
		if n == nil {
			return vm.ToValue("")
		}
		return vm.ToValue(n.Attr(tokenAttrName(this)))
	})

	// Support for indexed access via Proxy
	domTokenListProto.Set("__getIndexedItem", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		n := js.unwrapNode(this.Get("__node"))
		if n == nil {
			return goja.Undefined()
		}
		idx := int(call.Argument(0).ToInteger())
		tokens := getTokensFor(this, n)
		if idx >= 0 && idx < len(tokens) {
			return vm.ToValue(tokens[idx])
		}
		return goja.Undefined() // undefined for indexed access out-of-bounds
	})

	// Create a Proxy wrapper for DOMTokenList to support indexed access
	wrapDOMTokenListWithProxy := func(dtl *goja.Object) goja.Value {
		proxyCtor, _ := goja.AssertConstructor(vm.Get("Proxy"))

		handler := vm.NewObject()
		handler.Set("get", func(call goja.FunctionCall) goja.Value {
			target := call.Argument(0).ToObject(vm)
			propVal := call.Argument(1)
			prop := propVal.String()

			// Check for Symbol access
			if _, ok := propVal.(*goja.Symbol); ok {
				return target.GetSymbol(propVal.(*goja.Symbol))
			}

			// Check for numeric index
			if i, err := strconv.Atoi(prop); err == nil && i >= 0 {
				itemFn, ok := goja.AssertFunction(target.Get("item"))
				if ok {
					val, _ := itemFn(target, vm.ToValue(i))
					// Convert null to undefined for indexed access per spec
					if goja.IsNull(val) {
						return goja.Undefined()
					}
					return val
				}
			}

			// Fall back to property on target
			if val := target.Get(prop); val != nil && !goja.IsUndefined(val) {
				return val
			}

			return goja.Undefined()
		})

		handler.Set("has", func(call goja.FunctionCall) goja.Value {
			target := call.Argument(0).ToObject(vm)
			prop := call.Argument(1).String()

			// Check for numeric index
			if i, err := strconv.Atoi(prop); err == nil && i >= 0 {
				itemFn, ok := goja.AssertFunction(target.Get("item"))
				if ok {
					val, _ := itemFn(target, vm.ToValue(i))
					if val != nil && !goja.IsNull(val) && !goja.IsUndefined(val) {
						return vm.ToValue(true)
					}
				}
			}

			// Check own properties
			if val := target.Get(prop); val != nil && !goja.IsUndefined(val) {
				return vm.ToValue(true)
			}

			return vm.ToValue(false)
		})

		p, err := proxyCtor(nil, dtl, handler)
		if err != nil {
			log.Errorf("Failed to create Proxy for DOMTokenList: %v", err)
			return dtl
		}
		return p
	}

	// Store the wrapper function for use in element.go
	js.domTokenListProxyWrapper = wrapDOMTokenListWithProxy

	namedNodeMapProto := createProto("NamedNodeMap", nil)
	namedNodeMapProto.Set("__node", goja.Null())
	namedNodeMapProto.DefineAccessorProperty("length", vm.ToValue(func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil {
			return vm.ToValue(0)
		}
		return vm.ToValue(len(n.DomSubtree.Attr))
	}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)
	namedNodeMapProto.Set("item", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil {
			return goja.Null()
		}
		idx := int(call.Argument(0).ToInteger())
		if idx >= 0 && idx < len(n.DomSubtree.Attr) {
			return js.wrapAttr(n.DomSubtree.Attr[idx], n)
		}
		return goja.Null()
	})
	namedNodeMapProto.Set("getNamedItem", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil {
			return goja.Null()
		}
		name := call.Argument(0).String()
		if idx := js.findAttributeIndex(n, name); idx >= 0 {
			return js.wrapAttr(n.DomSubtree.Attr[idx], n)
		}
		return goja.Null()
	})
	namedNodeMapProto.Set("getNamedItemNS", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil {
			return goja.Null()
		}
		ns := ""
		if arg := call.Argument(0); !goja.IsNull(arg) && !goja.IsUndefined(arg) {
			ns = arg.String()
		}
		if idx := findAttrNS(n, ns, call.Argument(1).String()); idx >= 0 {
			return js.wrapAttr(n.DomSubtree.Attr[idx], n)
		}
		return goja.Null()
	})
	namedNodeMapProto.Set("setNamedItem", func(call goja.FunctionCall) goja.Value {
		return js.namedNodeMapSet(call)
	})
	namedNodeMapProto.Set("setNamedItemNS", func(call goja.FunctionCall) goja.Value {
		return js.namedNodeMapSet(call)
	})
	namedNodeMapProto.Set("removeNamedItem", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil {
			return goja.Null()
		}
		idx := js.findAttributeIndex(n, call.Argument(0).String())
		if idx < 0 {
			js.throwDOMException("NotFoundError", "No such attribute")
		}
		return js.removeAttrAt(n, idx)
	})
	namedNodeMapProto.Set("removeNamedItemNS", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil {
			return goja.Null()
		}
		ns := ""
		if arg := call.Argument(0); !goja.IsNull(arg) && !goja.IsUndefined(arg) {
			ns = arg.String()
		}
		idx := findAttrNS(n, ns, call.Argument(1).String())
		if idx < 0 {
			js.throwDOMException("NotFoundError", "No such attribute")
		}
		return js.removeAttrAt(n, idx)
	})

	for _, name := range []string{"__node", "item", "getNamedItem", "getNamedItemNS", "setNamedItem", "setNamedItemNS", "removeNamedItem", "removeNamedItemNS"} {
		if v := namedNodeMapProto.Get(name); v != nil && !goja.IsUndefined(v) {
			namedNodeMapProto.DefineDataProperty(name, v, goja.FLAG_TRUE, goja.FLAG_TRUE, goja.FLAG_FALSE)
		}
	}

	nodeListProto := createProto("NodeList", nil)
	radioNodeListProto := createProto("RadioNodeList", nodeListProto)
	radioNodeListProto.DefineAccessorProperty("value",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			obj := call.This.ToObject(vm)
			items := func() []*nodes.Node {
				if raw := obj.Get("__collection"); raw != nil && !goja.IsUndefined(raw) {
					if ns, ok := raw.Export().([]*nodes.Node); ok {
						return ns
					}
				}
				return nil
			}()
			for _, n := range items {
				if strings.EqualFold(inputType(n), "radio") && js.inputChecked(n) {
					return vm.ToValue(n.Attr("value"))
				}
			}
			if len(items) > 0 {
				return vm.ToValue(items[0].Attr("value"))
			}
			return vm.ToValue("")
		}),
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			obj := call.This.ToObject(vm)
			val := call.Argument(0).String()
			if raw := obj.Get("__collection"); raw != nil && !goja.IsUndefined(raw) {
				if ns, ok := raw.Export().([]*nodes.Node); ok {
					for _, n := range ns {
						if n.Attr("value") == val {
							js.setInputChecked(n, true)
						}
					}
				}
			}
			return goja.Undefined()
		}), goja.FLAG_TRUE, goja.FLAG_TRUE)
	js.initCollection(nodeListProto, true)
	nodeListProto.Set("forEach", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		cb, ok := goja.AssertFunction(call.Argument(0))
		if !ok {
			return goja.Undefined()
		}

		lenVal := int(this.Get("length").ToInteger())
		for i := 0; i < lenVal; i++ {
			val := this.Get(strconv.Itoa(i))
			cb(goja.Undefined(), val, vm.ToValue(i), this)
		}
		return goja.Undefined()
	})

	makeIterator := func(this *goja.Object, kind string) goja.Value {
		idx := 0
		iter := vm.NewObject()
		iter.Set("next", func(call goja.FunctionCall) goja.Value {
			length := int(this.Get("length").ToInteger())
			res := vm.NewObject()
			if idx >= length {
				res.Set("done", true)
				res.Set("value", goja.Undefined())
				return res
			}
			val := this.Get(strconv.Itoa(idx))
			res.Set("done", false)
			switch kind {
			case "keys":
				res.Set("value", vm.ToValue(idx))
			case "entries":
				res.Set("value", vm.NewArray(vm.ToValue(idx), val))
			default:
				res.Set("value", val)
			}
			idx++
			return res
		})
		return iter
	}
	nodeListProto.Set("values", func(call goja.FunctionCall) goja.Value {
		return makeIterator(call.This.ToObject(vm), "values")
	})
	nodeListProto.Set("entries", func(call goja.FunctionCall) goja.Value {
		return makeIterator(call.This.ToObject(vm), "entries")
	})
	nodeListProto.Set("keys", func(call goja.FunctionCall) goja.Value {
		return makeIterator(call.This.ToObject(vm), "keys")
	})

	// WebIDL iterable<Node> declarations expose Array.prototype methods.
	if arrProtoVal := vm.Get("Array"); arrProtoVal != nil && !goja.IsUndefined(arrProtoVal) {
		if arrProto := arrProtoVal.ToObject(vm).Get("prototype"); arrProto != nil && !goja.IsUndefined(arrProto) {
			arrProtoObj := arrProto.ToObject(vm)
			for _, name := range []string{"forEach", "keys", "values", "entries"} {
				if m := arrProtoObj.Get(name); m != nil && !goja.IsUndefined(m) {
					nodeListProto.Set(name, m)
				}
			}
			if sym, ok := vm.Get("Symbol").ToObject(vm).Get("iterator").(*goja.Symbol); ok {
				if m := arrProtoObj.GetSymbol(sym); m != nil && !goja.IsUndefined(m) {
					nodeListProto.SetSymbol(sym, m)
				}
			}
		}
	}

	htmlCollectionProto := createProto("HTMLCollection", nil)
	createProto("HTMLFormControlsCollection", htmlCollectionProto)
	js.initCollection(htmlCollectionProto, false)
}

func (js *JS) initCollection(proto *goja.Object, isNodeList bool) {
	vm := js.Runtime

	proto.Set("item", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)

		// Helper to check validity and get nodes
		getNodes := func() ([]*nodes.Node, bool) {
			if parentVal := this.Get("__parent"); parentVal != nil && !goja.IsUndefined(parentVal) {
				if parent := js.unwrapNode(parentVal); parent != nil {
					var filter func(*nodes.Node) bool
					if val := this.Get("__filter"); val != nil {
						filter, _ = val.Export().(func(*nodes.Node) bool)
					}
					var res []*nodes.Node
					isChildNodes := false
					if val := this.Get("__isChildNodes"); val != nil {
						if b, ok := val.Export().(bool); ok && b {
							isChildNodes = true
						}
					}

					if isChildNodes {
						return parent.Children, true
					}

					// Recursive or non-recursive filter
					recursive := false
					if val := this.Get("__recursive"); val != nil {
						if b, ok := val.Export().(bool); ok && b {
							recursive = true
						}
					}

					if recursive {
						// Implement recursive filtering (e.g. getElementsByTagName)
						var walk func(*nodes.Node)
						walk = func(n *nodes.Node) {
							for _, c := range n.Children {
								if filter == nil || filter(c) {
									res = append(res, c)
								}
								walk(c)
							}
						}
						walk(parent)
					} else {
						for _, c := range parent.Children {
							if filter == nil || filter(c) {
								res = append(res, c)
							}
						}
					}
					return res, true
				}
			}
			if raw := this.Get("__list"); raw != nil && !goja.IsUndefined(raw) {
				if nodesList, ok := raw.Export().([]*nodes.Node); ok {
					return nodesList, true
				}
			}
			if raw := this.Get("__collection"); raw != nil && !goja.IsUndefined(raw) {
				if nodesList, ok := raw.Export().([]*nodes.Node); ok {
					return nodesList, true
				}
			}
			return nil, false
		}

		nodesList, ok := getNodes()
		if !ok {
			panic(vm.NewTypeError("Method invoked on an object that is not a valid collection"))
		}

		idx := int(uint32(call.Argument(0).ToInteger()))

		if idx >= 0 && idx < len(nodesList) {
			return js.wrapNode(nodesList[idx])
		}
		return goja.Null()
	})

	// Dynamic length accessor
	proto.DefineAccessorProperty("length", vm.ToValue(func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)

		// Helper to check validity and get nodes
		getNodes := func() ([]*nodes.Node, bool) {
			if parentVal := this.Get("__parent"); parentVal != nil && !goja.IsUndefined(parentVal) {
				if parent := js.unwrapNode(parentVal); parent != nil {
					var filter func(*nodes.Node) bool
					if val := this.Get("__filter"); val != nil {
						filter, _ = val.Export().(func(*nodes.Node) bool)
					}
					var res []*nodes.Node
					isChildNodes := false
					if val := this.Get("__isChildNodes"); val != nil {
						if b, ok := val.Export().(bool); ok && b {
							isChildNodes = true
						}
					}

					if isChildNodes {
						return parent.Children, true
					}

					// Recursive or non-recursive filter
					recursive := false
					if val := this.Get("__recursive"); val != nil {
						if b, ok := val.Export().(bool); ok && b {
							recursive = true
						}
					}

					if recursive {
						// Implement recursive filtering (e.g. getElementsByTagName)
						var walk func(*nodes.Node)
						walk = func(n *nodes.Node) {
							for _, c := range n.Children {
								if filter == nil || filter(c) {
									res = append(res, c)
								}
								walk(c)
							}
						}
						walk(parent)
					} else {
						for _, c := range parent.Children {
							if filter == nil || filter(c) {
								res = append(res, c)
							}
						}
					}
					return res, true
				}
			}
			if raw := this.Get("__list"); raw != nil && !goja.IsUndefined(raw) {
				if nodesList, ok := raw.Export().([]*nodes.Node); ok {
					return nodesList, true
				}
			}
			if raw := this.Get("__collection"); raw != nil && !goja.IsUndefined(raw) {
				if nodesList, ok := raw.Export().([]*nodes.Node); ok {
					return nodesList, true
				}
			}
			return nil, false
		}

		nodesList, ok := getNodes()
		if !ok {
			// Check if this has the __isHTMLCollection marker for validity
			// If not, it's an invalid object created via Object.create(prototype)
			marker := this.Get("__isHTMLCollection")
			if marker == nil || goja.IsUndefined(marker) || !marker.ToBoolean() {
				panic(vm.NewTypeError("Illegal invocation"))
			}
			// Valid collection but no data yet, return 0
			return vm.ToValue(0)
		}

		return vm.ToValue(len(nodesList))
	}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	if !isNodeList {
		proto.Set("namedItem", func(call goja.FunctionCall) goja.Value {
			this := call.This.ToObject(vm)
			name := call.Argument(0).String()
			// Per spec, empty string should return null
			if name == "" {
				return goja.Null()
			}
			itemFn, _ := goja.AssertFunction(this.Get("item"))

			var matches []*nodes.Node
			count := 0
			for {
				val, _ := itemFn(this, vm.ToValue(count))
				if val == nil || goja.IsNull(val) {
					break
				}
				nodeObj := val.ToObject(vm)
				if node := js.unwrapNode(nodeObj); node != nil {
					if node.Attr("id") == name {
						matches = append(matches, node)
					} else if node.Attr("name") == name && js.elementNamespace(node) == htmlNamespace {
						matches = append(matches, node)
					}
				}
				count++
			}
			if len(matches) > 1 {
				if marker := this.Get("__isFormControls"); marker != nil && !goja.IsUndefined(marker) && marker.ToBoolean() {
					return js.newRadioNodeList(matches)
				}
			}
			if len(matches) > 0 {
				return js.wrapNode(matches[0])
			}
			return goja.Null()
		})
	}

	// Symbol.iterator
	symIterator := vm.Get("Symbol").ToObject(vm).Get("iterator")
	if sym, ok := symIterator.(*goja.Symbol); ok {
		proto.SetSymbol(sym, func(call goja.FunctionCall) goja.Value {
			this := call.This.ToObject(vm)
			idx := 0
			// Create a proper Iterator object
			iter := vm.NewObject()
			iter.Set("next", func(call goja.FunctionCall) goja.Value {
				itemFn, _ := goja.AssertFunction(this.Get("item"))
				val, _ := itemFn(this, vm.ToValue(idx))

				result := vm.NewObject()
				if val == nil || goja.IsNull(val) {
					result.Set("done", true)
					result.Set("value", goja.Undefined())
				} else {
					result.Set("done", false)
					result.Set("value", val)
					idx++
				}
				return result
			})
			return iter
		})
	}
}

// namedNodeMapSet implements NamedNodeMap.setNamedItem.
func (js *JS) namedNodeMapSet(call goja.FunctionCall) goja.Value {
	vm := js.Runtime
	n := js.unwrapNode(call.This)
	if n == nil {
		return goja.Null()
	}
	attrObj := call.Argument(0).ToObject(vm)
	ns := ""
	if nsv := attrObj.Get("__attrNamespace"); nsv != nil && !goja.IsUndefined(nsv) && !goja.IsNull(nsv) {
		ns = nsv.String()
	}
	key := attrObj.Get("__attrKey").String()
	val := attrObj.Get("value").String()
	owner := js.unwrapNode(call.Argument(0))
	if owner != nil && owner != n {
		js.throwDOMException("InUseAttributeError", "The attribute is already in use")
	}
	local := localNameForKey(key)
	idx := findAttrNS(n, ns, local)
	var old goja.Value = goja.Null()
	if idx >= 0 {
		oldAttr := n.DomSubtree.Attr[idx]
		oldObj := js.wrapAttr(oldAttr, n)
		oldObj.Set("__attrValue", vm.ToValue(oldAttr.Val))
		js.detachAttr(n, oldAttr.Namespace, oldAttr.Key)
		old = oldObj
		n.NotifyAttributeChange(key, oldAttr.Val)
		n.DomSubtree.Attr[idx] = html.Attribute{Namespace: ns, Key: key, Val: val}
	} else {
		n.DomSubtree.Attr = append(n.DomSubtree.Attr, html.Attribute{Namespace: ns, Key: key, Val: val})
	}
	attrObj.Set("__node", vm.ToValue(n))
	attrObj.Set("__attrValue", vm.ToValue(val))
	js.attachAttrWrapper(n, ns, key, attrObj)
	js.handleElementAttributeMutation(n, key)
	js.markDirty()
	return old
}

// removeAttrAt removes the attribute at idx and returns its wrapper.
func (js *JS) removeAttrAt(n *nodes.Node, idx int) goja.Value {
	a := n.DomSubtree.Attr[idx]
	w := js.wrapAttr(a, n)
	n.NotifyAttributeChange(a.Key, a.Val)
	n.DomSubtree.Attr = append(n.DomSubtree.Attr[:idx], n.DomSubtree.Attr[idx+1:]...)
	js.detachAttr(n, a.Namespace, a.Key)
	js.handleElementAttributeMutation(n, a.Key)
	js.markDirty()
	return w
}

// wrapFormControlsCollection returns a live HTMLFormControlsCollection for a form.
func (js *JS) wrapFormControlsCollection(form *nodes.Node) goja.Value {
	filter := func(c *nodes.Node) bool {
		if c.Type() != html.ElementNode {
			return false
		}
		tag := strings.ToLower(c.Data())
		switch tag {
		case "button", "fieldset", "input", "object", "output", "select", "textarea":
			if tag == "input" && strings.EqualFold(inputType(c), "image") {
				return false
			}
		default:
			if !strings.Contains(tag, "-") {
				return false
			}
		}
		return js.formOwner(c) == form
	}
	vm := js.Runtime
	obj := vm.NewObject()
	if p := js.protos["HTMLFormControlsCollection"]; p != nil {
		obj.SetPrototype(p)
	} else {
		obj.SetPrototype(js.protos["HTMLCollection"])
	}
	root := form
	if doc := form.OwnerDocument(); doc != nil {
		root = doc
	}
	obj.Set("__parent", js.wrapNode(root))
	obj.Set("__filter", filter)
	obj.Set("__recursive", true)
	obj.Set("__isHTMLCollection", true)
	obj.Set("__isFormControls", true)
	return js.wrapCollectionWithProxy(obj)
}

// newRadioNodeList builds a RadioNodeList from a set of elements.
func (js *JS) newRadioNodeList(ns []*nodes.Node) goja.Value {
	vm := js.Runtime
	obj := vm.NewObject()
	if p := js.protos["RadioNodeList"]; p != nil {
		obj.SetPrototype(p)
	}
	obj.Set("__collection", ns)
	for i, n := range ns {
		obj.Set(strconv.Itoa(i), js.wrapNode(n))
	}
	obj.Set("length", len(ns))
	return obj
}
