package js

import (
	"runtime/debug"
	"strings"
	"time"

	"github.com/dop251/goja"
	log "github.com/psilva261/mycel/logger"
	"github.com/psilva261/mycel/nodes"
	"golang.org/x/net/html"
)

type EventListener struct {
	Callback goja.Value
	Capture  bool
	Once     bool
	Passive  bool
}

func (js *JS) parseEventListenerOptions(v goja.Value) (capture, once, passive, passiveSet bool) {
	if v == nil || goja.IsUndefined(v) || goja.IsNull(v) {
		return false, false, false, false
	}
	o, isObject := v.(*goja.Object)
	if !isObject {
		if b, ok := v.Export().(bool); ok {
			return b, false, false, false
		}
		// Non-object values are coerced to boolean for the capture flag.
		return v.ToBoolean(), false, false, false
	}
	if o == nil {
		return false, false, false, false
	}
	if cv := o.Get("capture"); cv != nil && !goja.IsUndefined(cv) && !goja.IsNull(cv) {
		capture = cv.ToBoolean()
	}
	if ov := o.Get("once"); ov != nil && !goja.IsUndefined(ov) && !goja.IsNull(ov) {
		once = ov.ToBoolean()
	}
	if pv := o.Get("passive"); pv != nil && !goja.IsUndefined(pv) && !goja.IsNull(pv) {
		passive = pv.ToBoolean()
		passiveSet = true
	}
	return capture, once, passive, passiveSet
}

// defaultPassiveFor reports whether an omitted passive option makes a listener
// passive. Touch and wheel listeners on window, document, the document element
// and body are passive by default.
func (js *JS) defaultPassiveFor(eventType string, this *goja.Object) bool {
	switch eventType {
	case "touchstart", "touchmove", "wheel", "mousewheel":
	default:
		return false
	}
	vm := js.Runtime
	if this.SameAs(vm.GlobalObject()) {
		return true
	}
	n := js.unwrapNode(this)
	if n == nil {
		return false
	}
	if n.Type() == html.DocumentNode {
		return !n.IsSecondary
	}
	if n.Type() == html.ElementNode {
		tag := strings.ToLower(n.Data())
		return tag == "html" || tag == "body"
	}
	return false
}

func (js *JS) ensureListeners(this *goja.Object) map[string][]EventListener {
	if js.listeners == nil {
		log.Errorf("ensureListeners: js.listeners is nil")
		return make(map[string][]EventListener)
	}
	l, ok := js.listeners[this]
	if !ok {
		l = make(map[string][]EventListener)
		js.listeners[this] = l
	}
	return l
}

func (js *JS) initEventTargetPrototype(createProto func(string, *goja.Object) *goja.Object) {
	vm := js.Runtime
	eventTargetProto := createProto("EventTarget", nil)

	eventTargetProto.Set("addEventListener", func(call goja.FunctionCall) goja.Value {
		var this *goja.Object
		if call.This == nil || goja.IsUndefined(call.This) || goja.IsNull(call.This) {
			this = vm.GlobalObject()
		} else {
			this = call.This.ToObject(vm)
		}

		typeArg := call.Argument(0).String()
		listener := call.Argument(1)
		options := call.Argument(2)

		// Options are flattened (and their getters invoked) before the
		// listener is validated, as required by WebIDL.
		capture, once, passive, passiveSet := js.parseEventListenerOptions(options)
		if !passiveSet {
			passive = js.defaultPassiveFor(typeArg, this)
		}

		if listener == nil || goja.IsUndefined(listener) || goja.IsNull(listener) {
			return goja.Undefined()
		}

		listeners := js.ensureListeners(this)
		list := listeners[typeArg]

		// Check duplicates
		for _, l := range list {
			if l.Callback.StrictEquals(listener) && l.Capture == capture {
				return goja.Undefined()
			}
		}

		listeners[typeArg] = append(list, EventListener{Callback: listener, Capture: capture, Once: once, Passive: passive})
		return goja.Undefined()
	})

	eventTargetProto.Set("removeEventListener", func(call goja.FunctionCall) goja.Value {
		var this *goja.Object
		if call.This == nil || goja.IsUndefined(call.This) || goja.IsNull(call.This) {
			this = vm.GlobalObject()
		} else {
			this = call.This.ToObject(vm)
		}

		typeArg := call.Argument(0).String()
		listener := call.Argument(1)
		capture, _, _, _ := js.parseEventListenerOptions(call.Argument(2))

		listeners := js.ensureListeners(this)
		list := listeners[typeArg]

		newList := make([]EventListener, 0, len(list))
		changed := false
		for _, l := range list {
			if !l.Callback.StrictEquals(listener) || l.Capture != capture {
				newList = append(newList, l)
			} else {
				changed = true
			}
		}

		if changed {
			listeners[typeArg] = newList
		}
		return goja.Undefined()
	})

	eventTargetProto.Set("dispatchEvent", js.dispatchEventJS)
}

func (js *JS) TriggerEvent(target *goja.Object, eventType string) {
	vm := js.Runtime
	ev := vm.NewObject()
	ev.SetPrototype(js.protos["Event"])
	ev.Set("_type", eventType)
	ev.Set("_target", target)
	ev.Set("_isTrusted", true)
	ev.Set("_bubbles", false)
	ev.Set("_cancelable", false)
	ev.Set("_defaultPrevented", false)
	ev.Set("_initialized", true)
	now := time.Now().UnixNano()
	ev.Set("_timeStamp", float64((now/5000)*5000)/1e6)

	js.dispatchEventJS(goja.FunctionCall{
		This:      target,
		Arguments: []goja.Value{ev},
	})
}

func (js *JS) dispatchEventJS(call goja.FunctionCall) goja.Value {
	vm := js.Runtime
	defer func() {
		if r := recover(); r != nil {
			// Re-throw JavaScript exceptions (for example InvalidStateError
			// from a nested dispatch); only unexpected Go panics are logged.
			if _, ok := r.(goja.Value); ok {
				panic(r)
			}
			log.Errorf("PANIC in dispatchEvent: %v\nStack: %s", r, debug.Stack())
		}
	}()
	var this *goja.Object
	if call.This == nil || goja.IsUndefined(call.This) || goja.IsNull(call.This) {
		this = vm.GlobalObject()
	} else {
		this = call.This.ToObject(vm)
	}

	arg := call.Argument(0)
	if goja.IsUndefined(arg) || goja.IsNull(arg) {
		panic(vm.NewTypeError("Failed to execute 'dispatchEvent': parameter 1 is not of type 'Event'"))
	}
	event := arg.ToObject(vm)
	if event == nil {
		return goja.Undefined()
	}
	if init := event.Get("_initialized"); init != nil && !goja.IsUndefined(init) && !goja.IsNull(init) && !init.ToBoolean() {
		js.throwDOMException("InvalidStateError", "The event has not been initialized")
	}
	if d := event.Get("_isDispatching"); d != nil && !goja.IsUndefined(d) && d.ToBoolean() {
		js.throwDOMException("InvalidStateError", "The event is already being dispatched")
	}
	if w := event.Get("_wasDispatched"); w != nil && !goja.IsUndefined(w) && w.ToBoolean() {
		event.Set("_isTrusted", false)
	}

	typeVal := event.Get("_type")
	if typeVal == nil || goja.IsUndefined(typeVal) || goja.IsNull(typeVal) {
		typeVal = event.Get("type")
	}
	eventType := ""
	if typeVal != nil {
		eventType = typeVal.String()
	}

	bubblesVal := event.Get("_bubbles")
	bubbles := false
	if bubblesVal != nil && !goja.IsUndefined(bubblesVal) && !goja.IsNull(bubblesVal) {
		bubbles = bubblesVal.ToBoolean()
	}

	event.Set("_target", this)

	// Build propagation path from target to root, crossing shadow boundaries
	// only for composed events.
	composed := false
	if v := event.Get("composed"); v != nil && !goja.IsUndefined(v) && !goja.IsNull(v) {
		composed = v.ToBoolean()
	}
	if v := event.Get("_composed"); v != nil && !goja.IsUndefined(v) && !goja.IsNull(v) {
		composed = composed || v.ToBoolean()
	}
	path := []*goja.Object{this}
	n := js.unwrapNode(call.This)
	pathNodes := []*nodes.Node{n}
	assignedSlotFor := func(host, child *nodes.Node) *nodes.Node {
		if host == nil || host.ShadowRootNode == nil {
			return nil
		}
		name := child.Attr("slot")
		var find func(*nodes.Node) *nodes.Node
		find = func(parent *nodes.Node) *nodes.Node {
			for _, c := range parent.Children {
				if c.Type() == html.ElementNode && strings.EqualFold(c.Data(), "slot") && c.Attr("name") == name {
					return c
				}
				if found := find(c); found != nil {
					return found
				}
			}
			return nil
		}
		return find(host.ShadowRootNode)
	}
	if n != nil {
		cur := n
		for {
			if cur.IsShadowRoot() {
				if !composed || cur.ShadowHost == nil {
					break
				}
				cur = cur.ShadowHost
				path = append(path, js.wrapNode(cur).ToObject(vm))
				pathNodes = append(pathNodes, cur)
				continue
			}
			parent := cur.ParentNode()
			if parent == nil {
				break
			}
			if parent.ShadowRootNode != nil {
				if slot := assignedSlotFor(parent, cur); slot != nil {
					path = append(path, js.wrapNode(slot).ToObject(vm))
					pathNodes = append(pathNodes, slot)
					cur = slot
					continue
				}
			}
			path = append(path, js.wrapNode(parent).ToObject(vm))
			pathNodes = append(pathNodes, parent)
			cur = parent
		}
		// Events targeting nodes in a document also pass through the Window.
		if cur != nil && cur.Type() == html.DocumentNode && !cur.IsSecondary {
			if win := vm.Get("window"); win != nil && !goja.IsUndefined(win) && !goja.IsNull(win) {
				path = append(path, win.ToObject(vm))
				pathNodes = append(pathNodes, nil)
			}
		}
	}
	event.Set("_path", vm.ToValue(path))

	inside := func(a, root *nodes.Node) bool {
		for p := a; p != nil; p = p.ComposedParent() {
			if p == root {
				return true
			}
		}
		return false
	}
	shadowAncestor := func(x *nodes.Node) *nodes.Node {
		if x == nil {
			return nil
		}
		for p := x.ParentNode(); p != nil; p = p.ParentNode() {
			if p.IsShadowRoot() {
				return p
			}
		}
		return nil
	}
	// Retarget the event target for a listener, walking out through each
	// enclosing shadow tree until the listener shares the same tree.
	retarget := func(target *goja.Object) {
		a := js.unwrapNode(target)
		if n == nil || a == nil {
			return
		}
		candidate := n
		for {
			root := shadowAncestor(candidate)
			if root == nil || root.ShadowHost == nil {
				break
			}
			if inside(a, root) {
				break
			}
			candidate = root.ShadowHost
		}
		if candidate != n {
			event.Set("_target", js.wrapNode(candidate))
		} else {
			event.Set("_target", this)
		}
	}
	// A composed path seen from outside a closed shadow tree starts at the
	// closed root's host.
	composedPathFor := func(target *goja.Object) goja.Value {
		a := js.unwrapNode(target)
		if a == nil {
			return vm.ToValue(path)
		}
		var hidden []*nodes.Node
		for _, pn := range pathNodes {
			if pn != nil && pn.IsShadowRoot() && pn.ShadowRootMode == "closed" && !inside(a, pn) {
				hidden = append(hidden, pn)
			}
		}
		if len(hidden) == 0 {
			return vm.ToValue(path)
		}
		keepOriginal := n != nil
		for _, root := range hidden {
			if inside(n, root) {
				keepOriginal = false
				break
			}
		}
		var out []goja.Value
		for i, pn := range pathNodes {
			drop := false
			for _, root := range hidden {
				if pn != nil && (pn == root || inside(pn, root)) {
					drop = true
					break
				}
			}
			if drop && !(pn == n && keepOriginal) {
				continue
			}
			out = append(out, path[i])
		}
		return vm.ToValue(out)
	}

	initialRoot := shadowAncestor(n)
	relVal := event.Get("relatedTarget")
	relNode := js.unwrapNode(relVal)
	relRoot := shadowAncestor(relNode)

	isPropagationStopped := func() bool {
		propStopped := event.Get("__propagationStopped")
		return propStopped != nil && !goja.IsUndefined(propStopped) && !goja.IsNull(propStopped) && propStopped.ToBoolean()
	}
	isImmediateStopped := func() bool {
		immStopped := event.Get("__immediatePropagationStopped")
		return immStopped != nil && !goja.IsUndefined(immStopped) && !goja.IsNull(immStopped) && immStopped.ToBoolean()
	}

	// invoke runs listeners for one target and one phase filter.
	invoke := func(target *goja.Object, capturePhase bool, includeOnHandler bool) {
		if target == nil || event == nil {
			return
		}

		retarget(target)
		oldPath := event.Get("_path")
		event.Set("_path", composedPathFor(target))
		defer event.Set("_path", oldPath)
		event.Set("_currentTarget", target)
		if n := js.unwrapNode(target); n != nil {
			inShadow := false
			for p := n.ParentNode(); p != nil; p = p.ParentNode() {
				if p.IsShadowRoot() {
					inShadow = true
					break
				}
			}
			if inShadow {
				vm.GlobalObject().Set("event", goja.Undefined())
			} else {
				vm.GlobalObject().Set("event", event)
			}
		} else {
			vm.GlobalObject().Set("event", event)
		}
		listeners := js.ensureListeners(target)
		list := listeners[eventType]
		safeList := make([]EventListener, len(list))
		copy(safeList, list)

		for _, l := range safeList {
			if l.Capture != capturePhase {
				continue
			}

			// Check if listener was removed during iteration
			stillPresent := false
			currentList := listeners[eventType]
			for _, cl := range currentList {
				if cl.Callback.StrictEquals(l.Callback) && cl.Capture == l.Capture {
					stillPresent = true
					break
				}
			}
			if !stillPresent {
				continue
			}

			if isImmediateStopped() {
				return
			}

			if l.Once {
				// Remove it from the live list
				liveList := listeners[eventType]
				var newList []EventListener
				for _, cl := range liveList {
					if !cl.Callback.StrictEquals(l.Callback) || cl.Capture != l.Capture {
						newList = append(newList, cl)
					}
				}
				listeners[eventType] = newList
			}

			oldPassive := event.Get("__passive")
			event.Set("__passive", l.Passive)
			if fn, ok := goja.AssertFunction(l.Callback); ok {
				if _, err := fn(target, event); err != nil {
					js.reportScriptError(err)
				}
			} else {
				obj := l.Callback.ToObject(vm)
				handle := obj.Get("handleEvent")
				if handle == nil || goja.IsUndefined(handle) || goja.IsNull(handle) {
					panic(vm.NewTypeError("handleEvent is not callable"))
				}
				fn, ok := goja.AssertFunction(handle)
				if !ok {
					panic(vm.NewTypeError("handleEvent is not callable"))
				}
				if _, err := fn(obj, event); err != nil {
					js.reportScriptError(err)
				}
			}
			event.Set("__passive", oldPassive)
		}

		skipOnHandler := false
		if v := event.Get("__skipOnHandler"); v != nil && !goja.IsUndefined(v) && v.ToBoolean() {
			skipOnHandler = true
		}
		if includeOnHandler && !skipOnHandler && !capturePhase && !isImmediateStopped() {
			onProp := "on" + eventType
			handler := target.Get(onProp)
			if handler == nil || goja.IsUndefined(handler) || goja.IsNull(handler) {
				// Event handler IDL attributes use ASCII-lowercase names; a
				// prefixed event such as webkitAnimationEnd maps to
				// onwebkitanimationend.
				if lower := strings.ToLower(onProp); lower != onProp {
					if lv := target.Get(lower); lv != nil && !goja.IsUndefined(lv) && !goja.IsNull(lv) {
						handler = lv
						onProp = lower
					}
				}
			}
			if (handler == nil || goja.IsUndefined(handler) || goja.IsNull(handler)) && target != nil {
				// Support inline event handler attributes like onclick="...".
				if n := js.unwrapNode(target); n != nil {
					if raw := strings.TrimSpace(n.Attr(onProp)); raw != "" {
						compiled, err := vm.RunString("(function(event){\n" + raw + "\n})")
						if err == nil {
							target.Set(onProp, compiled)
							handler = compiled
						} else {
							log.Errorf("compile inline handler %s failed: %v", onProp, err)
						}
					}
				}
			}
			if handler != nil && !goja.IsUndefined(handler) && !goja.IsNull(handler) {
				if fn, ok := goja.AssertFunction(handler); ok {
					if _, err := fn(target, event); err != nil {
						js.reportScriptError(err)
					}
				}
			}
		}
	}

	if eventType == "pointerdown" || eventType == "mousedown" {
		js.setActiveChain(n)
	} else if eventType == "pointerup" || eventType == "mouseup" || eventType == "pointercancel" {
		js.clearActiveChain()
	}

	// Legacy pre-click activation happens before dispatch.
	clickActivation := false
	activationNode := (*nodes.Node)(nil)
	if eventType == "click" && n != nil && n.Type() == html.ElementNode {
		activationNode = n
		canceled := event.Get("_defaultPrevented")
		if canceled == nil || goja.IsUndefined(canceled) || !canceled.ToBoolean() {
			clickActivation = js.preClickActivation(n, event)
		}
	}

	event.Set("_isDispatching", true)
	vm.GlobalObject().Set("event", event)

	// 1) Capturing phase: root -> parent of target.
	for i := len(path) - 1; i >= 1; i-- {
		if isPropagationStopped() {
			break
		}
		event.Set("_eventPhase", 1) // CAPTURING_PHASE
		invoke(path[i], true, false)
	}

	// 2) Target phase.
	if !isPropagationStopped() {
		event.Set("_eventPhase", 2)  // AT_TARGET
		invoke(path[0], true, false) // capture listeners at target
		if !isImmediateStopped() {
			invoke(path[0], false, true) // bubble listeners + on* at target
		}
	}

	// 3) Bubbling phase: parent -> root.
	if bubbles && !isPropagationStopped() {
		for i := 1; i < len(path); i++ {
			if isPropagationStopped() {
				break
			}
			event.Set("_eventPhase", 3) // BUBBLING_PHASE
			invoke(path[i], false, true)
		}
	}

	event.Set("_isDispatching", false)
	event.Set("_wasDispatched", true)
	event.Set("__propagationStopped", false)
	event.Set("__immediatePropagationStopped", false)
	if vm.Get("event") != nil {
		vm.GlobalObject().Set("event", goja.Undefined())
	}
	var finalTarget goja.Value = this
	if n != nil && initialRoot != nil {
		if composed {
			candidate := n
			for {
				r := shadowAncestor(candidate)
				if r == nil || r.ShadowHost == nil {
					break
				}
				candidate = r.ShadowHost
			}
			finalTarget = js.wrapNode(candidate)
		} else {
			finalTarget = goja.Null()
		}
	}
	if relNode != nil && initialRoot != nil && relRoot == initialRoot {
		finalTarget = goja.Null()
	}
	event.Set("_target", finalTarget)
	event.Set("_currentTarget", goja.Null())
	if relNode != nil {
		if initialRoot != nil {
			if !composed || relRoot == initialRoot {
				event.Set("relatedTarget", goja.Null())
			} else if relRoot != nil {
				candidate := relNode
				for {
					r := shadowAncestor(candidate)
					if r == nil || r.ShadowHost == nil {
						break
					}
					candidate = r.ShadowHost
				}
				event.Set("relatedTarget", js.wrapNode(candidate))
			}
		} else if relRoot != nil {
			candidate := relNode
			for {
				r := shadowAncestor(candidate)
				if r == nil || r.ShadowHost == nil {
					break
				}
				candidate = r.ShadowHost
			}
			event.Set("relatedTarget", js.wrapNode(candidate))
		}
	}
	event.Set("_path", vm.ToValue([]goja.Value{}))
	event.Set("_eventPhase", 0) // NONE

	if activationNode != nil {
		js.postClickActivation(activationNode, event, clickActivation)
	}

	defaultPrevented := event.Get("defaultPrevented")
	if defaultPrevented != nil && !goja.IsUndefined(defaultPrevented) && !goja.IsNull(defaultPrevented) {
		return vm.ToValue(!defaultPrevented.ToBoolean())
	}
	return vm.ToValue(true)
}

func (js *JS) eventConstructor(name string, proto *goja.Object) func(goja.ConstructorCall) *goja.Object {
	vm := js.Runtime
	return func(call goja.ConstructorCall) *goja.Object {
		eventType := ""
		if len(call.Arguments) > 0 {
			eventType = call.Arguments[0].String()
		}
		obj := call.This
		obj.Set("_type", eventType)
		obj.Set("_bubbles", false)
		obj.Set("_cancelable", false)
		obj.Set("_composed", false)
		obj.Set("_defaultPrevented", false)
		obj.Set("_isTrusted", false)
		obj.Set("_eventPhase", 0) // NONE
		obj.Set("_target", goja.Null())
		obj.Set("_currentTarget", goja.Null())
		obj.Set("relatedTarget", goja.Null())
		obj.Set("_isDispatching", false)
		obj.Set("_initialized", true)
		ns := time.Now().UnixNano()
		coarseNs := (ns / 5000) * 5000
		obj.Set("_timeStamp", float64(coarseNs)/1e6)
		if name == "InputEvent" {
			obj.Set("_data", goja.Null())
			obj.Set("_isComposing", false)
			obj.Set("_inputType", "")
		}
		if name == "CommandEvent" {
			obj.Set("_command", "")
			obj.Set("_source", goja.Null())
		}
		if name == "ProgressEvent" {
			obj.Set("_lengthComputable", false)
			obj.Set("_loaded", 0)
			obj.Set("_total", 0)
		}
		uiEvent := name == "UIEvent" || name == "FocusEvent" || name == "MouseEvent" ||
			name == "PointerEvent" || name == "TouchEvent" || name == "InputEvent" ||
			name == "KeyboardEvent" || name == "WheelEvent" || name == "CompositionEvent"
		if uiEvent {
			obj.Set("view", goja.Null())
			obj.Set("detail", 0)
		}
		if name == "FocusEvent" {
			obj.Set("relatedTarget", goja.Null())
		}
		if name == "MouseEvent" || name == "PointerEvent" || name == "WheelEvent" {
			obj.Set("ctrlKey", false)
			obj.Set("shiftKey", false)
			obj.Set("altKey", false)
			obj.Set("metaKey", false)
			obj.Set("screenX", 0)
			obj.Set("screenY", 0)
			obj.Set("clientX", 0)
			obj.Set("clientY", 0)
			obj.Set("button", 0)
			obj.Set("buttons", 0)
			obj.Set("relatedTarget", goja.Null())
		}
		if name == "WheelEvent" {
			obj.Set("deltaX", 0.0)
			obj.Set("deltaY", 0.0)
			obj.Set("deltaZ", 0.0)
			obj.Set("deltaMode", 0)
		}
		if name == "KeyboardEvent" {
			obj.Set("ctrlKey", false)
			obj.Set("shiftKey", false)
			obj.Set("altKey", false)
			obj.Set("metaKey", false)
			obj.Set("key", "")
			obj.Set("code", "")
			obj.Set("location", 0)
			obj.Set("repeat", false)
			obj.Set("isComposing", false)
			obj.Set("charCode", 0)
			obj.Set("keyCode", 0)
			obj.Set("which", 0)
		}
		if name == "CompositionEvent" {
			obj.Set("data", "")
		}
		if name == "AnimationEvent" {
			obj.Set("animationName", "")
			obj.Set("elapsedTime", 0.0)
			obj.Set("pseudoElement", "")
		}
		if name == "TransitionEvent" {
			obj.Set("propertyName", "")
			obj.Set("elapsedTime", 0.0)
			obj.Set("pseudoElement", "")
		}

		if len(call.Arguments) > 1 {
			dictVal := call.Arguments[1]
			if !goja.IsUndefined(dictVal) && !goja.IsNull(dictVal) {
				dict := dictVal.ToObject(vm)
				if dict != nil {
					for _, k := range dict.Keys() {
						v := dict.Get(k)
						if k == "view" && !goja.IsNull(v) && !goja.IsUndefined(v) {
							if _, ok := v.(*goja.Object); !ok {
								panic(vm.NewTypeError("view must be a Window or null"))
							}
						}
						if k == "bubbles" {
							obj.Set("_bubbles", v.ToBoolean())
						} else if k == "cancelable" {
							obj.Set("_cancelable", v.ToBoolean())
						} else if k == "composed" {
							obj.Set("_composed", v.ToBoolean())
						} else if name == "ProgressEvent" && k == "lengthComputable" {
							obj.Set("_lengthComputable", v.ToBoolean())
						} else if name == "ProgressEvent" && k == "loaded" {
							obj.Set("_loaded", v.ToNumber())
						} else if name == "InputEvent" && k == "data" {
							if goja.IsUndefined(v) {
								obj.Set("_data", goja.Null())
							} else {
								obj.Set("_data", v)
							}
						} else if name == "InputEvent" && k == "isComposing" {
							obj.Set("_isComposing", v.ToBoolean())
						} else if name == "InputEvent" && k == "inputType" {
							obj.Set("_inputType", v.String())
						} else if name == "CommandEvent" && k == "command" {
							if goja.IsUndefined(v) {
								obj.Set("_command", "")
							} else {
								obj.Set("_command", v.String())
							}
						} else if name == "CommandEvent" && k == "source" {
							if goja.IsNull(v) || goja.IsUndefined(v) {
								obj.Set("_source", goja.Null())
							} else if src := js.unwrapNode(v); src != nil {
								obj.Set("_source", js.wrapNode(src))
							} else {
								panic(vm.NewTypeError("source must be an Element"))
							}
						} else if name == "ProgressEvent" && k == "total" {
							obj.Set("_total", v.ToNumber())
						} else {
							obj.Set(k, v)
						}
					}
				}
			}
		}
		return obj
	}
}

func (js *JS) initEventPrototypes(createProto func(string, *goja.Object) *goja.Object) {
	vm := js.Runtime
	eventProto := createProto("Event", nil)
	_ = createProto("CustomEvent", eventProto)
	uiEventProto := createProto("UIEvent", eventProto)
	mouseEventProto := createProto("MouseEvent", uiEventProto)
	inputEventProto := createProto("InputEvent", uiEventProto)
	commandEventProto := createProto("CommandEvent", eventProto)
	_ = createProto("PointerEvent", mouseEventProto)
	_ = createProto("TouchEvent", uiEventProto)
	_ = createProto("FocusEvent", uiEventProto)
	inputEventProto = js.protos["InputEvent"]
	textEventProto := createProto("TextEvent", uiEventProto)
	textEventProto.DefineAccessorProperty("data",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			v := call.This.ToObject(vm).Get("_data")
			if v == nil || goja.IsUndefined(v) {
				return vm.ToValue("")
			}
			return v
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)
	textEventProto.Set("initTextEvent", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		if len(call.Arguments) == 0 {
			panic(vm.NewTypeError("initTextEvent requires a type"))
		}
		this.Set("_type", call.Argument(0).String())
		// The legacy init method takes (type, bubbles, cancelable, view, data).
		bubbles := false
		cancelable := false
		if len(call.Arguments) > 1 {
			bubbles = call.Argument(1).ToBoolean()
		}
		if len(call.Arguments) > 2 {
			cancelable = call.Argument(2).ToBoolean()
		}
		this.Set("_bubbles", bubbles)
		this.Set("_cancelable", cancelable)
		if len(call.Arguments) > 3 && !goja.IsUndefined(call.Argument(3)) && !goja.IsNull(call.Argument(3)) {
			this.Set("view", call.Argument(3))
		} else {
			this.Set("view", goja.Null())
		}
		if len(call.Arguments) > 4 {
			this.Set("_data", call.Argument(4).String())
		} else {
			this.Set("_data", "undefined")
		}
		this.Set("_initialized", true)
		return goja.Undefined()
	})
	_ = createProto("KeyboardEvent", uiEventProto)
	_ = createProto("WheelEvent", mouseEventProto)
	_ = createProto("CompositionEvent", uiEventProto)
	_ = createProto("ErrorEvent", eventProto)
	_ = createProto("GamepadEvent", eventProto)
	_ = createProto("AnimationEvent", eventProto)
	_ = createProto("TransitionEvent", eventProto)
	progressEventProto := createProto("ProgressEvent", eventProto)
	_ = createProto("HashChangeEvent", eventProto)

	eventProto.Set("preventDefault", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		if p := this.Get("__passive"); p != nil && !goja.IsUndefined(p) && p.ToBoolean() {
			return goja.Undefined()
		}
		if this.Get("_cancelable").ToBoolean() {
			this.Set("_defaultPrevented", true)
		}
		return goja.Undefined()
	})
	eventProto.Set("stopPropagation", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		this.Set("__propagationStopped", true)
		return goja.Undefined()
	})
	eventProto.Set("stopImmediatePropagation", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		this.Set("__propagationStopped", true)
		this.Set("__immediatePropagationStopped", true)
		return goja.Undefined()
	})

	eventProto.DefineAccessorProperty("isTrusted",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			this := call.This.ToObject(vm)
			val := this.Get("_isTrusted")
			if val == nil || goja.IsUndefined(val) {
				return vm.ToValue(false)
			}
			return val
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	eventProto.DefineAccessorProperty("bubbles",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			return call.This.ToObject(vm).Get("_bubbles")
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	eventProto.DefineAccessorProperty("composed",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			v := call.This.ToObject(vm).Get("_composed")
			if v == nil || goja.IsUndefined(v) {
				return vm.ToValue(false)
			}
			return v
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	eventProto.DefineAccessorProperty("cancelable",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			return call.This.ToObject(vm).Get("_cancelable")
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	eventProto.DefineAccessorProperty("eventPhase",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			return call.This.ToObject(vm).Get("_eventPhase")
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	eventProto.DefineAccessorProperty("type",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			return call.This.ToObject(vm).Get("_type")
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	eventProto.DefineAccessorProperty("defaultPrevented",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			obj := call.This.ToObject(vm)
			if obj == nil {
				return vm.ToValue(false)
			}
			val := obj.Get("_defaultPrevented")
			if val == nil || goja.IsUndefined(val) || goja.IsNull(val) {
				return vm.ToValue(false)
			}
			return vm.ToValue(val.ToBoolean())
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	eventProto.DefineAccessorProperty("timeStamp",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			this := call.This.ToObject(vm)
			ts := this.Get("_timeStamp")
			if ts == nil || goja.IsUndefined(ts) {
				return vm.ToValue(0)
			}
			return ts
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	eventProto.Set("composedPath", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		if d := this.Get("_isDispatching"); d == nil || goja.IsUndefined(d) || !d.ToBoolean() {
			return vm.ToValue([]goja.Value{})
		}
		path := this.Get("_path")
		if path == nil || goja.IsUndefined(path) {
			return vm.ToValue([]goja.Value{})
		}
		return path
	})

	// Event constants
	for name, val := range map[string]int{
		"NONE":            0,
		"CAPTURING_PHASE": 1,
		"AT_TARGET":       2,
		"BUBBLING_PHASE":  3,
	} {
		eventProto.Set(name, val)
	}

	eventProto.DefineAccessorProperty("target",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			return call.This.ToObject(vm).Get("_target")
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	eventProto.DefineAccessorProperty("currentTarget",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			return call.This.ToObject(vm).Get("_currentTarget")
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	eventProto.DefineAccessorProperty("srcElement",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			return call.This.ToObject(vm).Get("_target")
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	// Legacy properties
	eventProto.DefineAccessorProperty("cancelBubble",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			this := call.This.ToObject(vm)
			prop := this.Get("__propagationStopped")
			if prop != nil && prop.ToBoolean() {
				return vm.ToValue(true)
			}
			return vm.ToValue(false)
		}),
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			this := call.This.ToObject(vm)
			if call.Argument(0).ToBoolean() {
				this.Set("__propagationStopped", true)
			}
			return goja.Undefined()
		}), goja.FLAG_TRUE, goja.FLAG_TRUE)

	eventProto.DefineAccessorProperty("returnValue",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			this := call.This.ToObject(vm)
			dp := this.Get("_defaultPrevented")
			if dp != nil && dp.ToBoolean() {
				return vm.ToValue(false)
			}
			return vm.ToValue(true)
		}),
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			this := call.This.ToObject(vm)
			if p := this.Get("__passive"); p != nil && !goja.IsUndefined(p) && p.ToBoolean() {
				return goja.Undefined()
			}
			if !call.Argument(0).ToBoolean() {
				if this.Get("_cancelable").ToBoolean() {
					this.Set("_defaultPrevented", true)
				}
			}
			return goja.Undefined()
		}), goja.FLAG_TRUE, goja.FLAG_TRUE)

	eventProto.Set("initEvent", func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) < 1 {
			panic(vm.NewTypeError("Not enough arguments to initEvent"))
		}

		this := call.This.ToObject(vm)

		if this.Get("_isDispatching").ToBoolean() {
			return goja.Undefined()
		}

		this.Set("_type", call.Arguments[0].String())
		if len(call.Arguments) > 1 {
			this.Set("_bubbles", call.Arguments[1].ToBoolean())
		} else {
			this.Set("_bubbles", false)
		}
		if len(call.Arguments) > 2 {
			this.Set("_cancelable", call.Arguments[2].ToBoolean())
		} else {
			this.Set("_cancelable", false)
		}

		// Reset flags
		this.Set("__propagationStopped", false)
		this.Set("__immediatePropagationStopped", false)
		this.Set("_defaultPrevented", false)
		this.Set("_initialized", true)

		return goja.Undefined()
	})

	if errProto := js.protos["ErrorEvent"]; errProto != nil {
		for prop, def := range map[string]goja.Value{
			"message": vm.ToValue(""), "filename": vm.ToValue(""),
			"lineno": vm.ToValue(0), "colno": vm.ToValue(0), "error": goja.Null(),
		} {
			p := prop
			d := def
			errProto.DefineAccessorProperty(p, vm.ToValue(func(call goja.FunctionCall) goja.Value {
				this := call.This.ToObject(vm)
				if val := this.Get("_" + p); val != nil && !goja.IsUndefined(val) && !goja.IsNull(val) {
					return val
				}
				return d
			}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)
		}
	}

	js.protos["CustomEvent"].Set("initCustomEvent", func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) < 1 {
			panic(vm.NewTypeError("Not enough arguments to initCustomEvent"))
		}
		this := call.This.ToObject(vm)
		if this.Get("_isDispatching").ToBoolean() {
			return goja.Undefined()
		}
		if len(call.Arguments) > 0 {
			this.Set("_type", call.Arguments[0].String())
		}
		bubbles := false
		if len(call.Arguments) > 1 {
			bubbles = call.Arguments[1].ToBoolean()
		}
		cancelable := false
		if len(call.Arguments) > 2 {
			cancelable = call.Arguments[2].ToBoolean()
		}
		this.Set("_bubbles", bubbles)
		this.Set("_cancelable", cancelable)
		if len(call.Arguments) > 3 {
			this.Set("detail", call.Arguments[3])
		} else {
			this.Set("detail", goja.Null())
		}
		this.Set("_defaultPrevented", false)
		this.Set("__propagationStopped", false)
		this.Set("__immediatePropagationStopped", false)
		this.Set("_initialized", true)
		return goja.Undefined()
	})

	mouseEventProto.Set("initMouseEvent", func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) == 0 {
			panic(vm.NewTypeError("initMouseEvent requires a type"))
		}
		this := call.This.ToObject(vm)
		props := []string{"type", "bubbles", "cancelable", "view", "detail", "screenX", "screenY", "clientX", "clientY", "ctrlKey", "altKey", "shiftKey", "metaKey", "button", "relatedTarget"}
		for i, name := range props {
			if len(call.Arguments) > i {
				setLegacyEventProp(this, name, call.Arguments[i])
			}
		}
		this.Set("_initialized", true)
		return goja.Undefined()
	})

	mouseEventProto.DefineAccessorProperty("offsetX",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			this := call.This.ToObject(vm)
			if val := this.Get("clientX"); val != nil && !goja.IsUndefined(val) {
				return vm.ToValue(val.ToInteger() - 8)
			}
			return vm.ToValue(0)
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	mouseEventProto.DefineAccessorProperty("offsetY",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			this := call.This.ToObject(vm)
			if val := this.Get("clientY"); val != nil && !goja.IsUndefined(val) {
				return vm.ToValue(val.ToInteger() - 8)
			}
			return vm.ToValue(0)
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	uiEventProto.Set("initUIEvent", func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) == 0 {
			panic(vm.NewTypeError("initUIEvent requires a type"))
		}
		this := call.This.ToObject(vm)
		props := []string{"type", "bubbles", "cancelable", "view", "detail"}
		for i, name := range props {
			if len(call.Arguments) > i {
				setLegacyEventProp(this, name, call.Arguments[i])
			}
		}
		this.Set("_initialized", true)
		return goja.Undefined()
	})

	js.protos["KeyboardEvent"].Set("initKeyboardEvent", func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) == 0 {
			panic(vm.NewTypeError("initKeyboardEvent requires a type"))
		}
		this := call.This.ToObject(vm)
		props := []string{"type", "bubbles", "cancelable", "view", "key", "location", "modifiersList", "repeat", "locale"}
		for i, name := range props {
			if len(call.Arguments) > i {
				setLegacyEventProp(this, name, call.Arguments[i])
			}
		}
		this.Set("_initialized", true)
		return goja.Undefined()
	})

	progressGetter := func(prop string, fallback goja.Value) goja.Value {
		return vm.ToValue(func(call goja.FunctionCall) goja.Value {
			this := call.This.ToObject(vm)
			if this == progressEventProto {
				panic(vm.NewTypeError("Illegal invocation"))
			}
			val := this.Get(prop)
			if val == nil || goja.IsUndefined(val) || goja.IsNull(val) {
				return fallback
			}
			return val
		})
	}
	commandEventProto.DefineAccessorProperty("command",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			if v := call.This.ToObject(vm).Get("_command"); v != nil && !goja.IsUndefined(v) {
				return v
			}
			return vm.ToValue("")
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)
	commandEventProto.DefineAccessorProperty("source",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			if v := call.This.ToObject(vm).Get("_source"); v != nil && !goja.IsUndefined(v) {
				return v
			}
			return goja.Null()
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	progressEventProto.DefineAccessorProperty("lengthComputable",
		progressGetter("_lengthComputable", vm.ToValue(false)), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)
	progressEventProto.DefineAccessorProperty("loaded",
		progressGetter("_loaded", vm.ToValue(0)), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)
	progressEventProto.DefineAccessorProperty("total",
		progressGetter("_total", vm.ToValue(0)), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	inputEventProto.DefineAccessorProperty("data",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			v := call.This.ToObject(vm).Get("_data")
			if v == nil || goja.IsUndefined(v) {
				return goja.Null()
			}
			return v
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)
	inputEventProto.DefineAccessorProperty("isComposing",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			v := call.This.ToObject(vm).Get("_isComposing")
			if v == nil || goja.IsUndefined(v) {
				return vm.ToValue(false)
			}
			return v
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)
	inputEventProto.DefineAccessorProperty("inputType",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			v := call.This.ToObject(vm).Get("_inputType")
			if v == nil || goja.IsUndefined(v) {
				return vm.ToValue("")
			}
			return v
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)
	inputEventProto.DefineAccessorProperty("dataTransfer",
		vm.ToValue(func(call goja.FunctionCall) goja.Value { return goja.Null() }), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)
	setupCtor := func(name string, proto *goja.Object) {
		ctor := vm.ToValue(js.eventConstructor(name, proto)).ToObject(vm)
		// Function length is { writable: false, configurable: true, enumerable: false }.
		ctor.DefineDataProperty("length", vm.ToValue(1), goja.FLAG_FALSE, goja.FLAG_TRUE, goja.FLAG_FALSE)
		ctor.Set("prototype", proto)
		proto.Set("constructor", ctor)
		vm.Set(name, ctor)
		js.protos[name] = proto
	}

	setupCtor("Event", eventProto)
	setupCtor("CustomEvent", js.protos["CustomEvent"])
	setupCtor("UIEvent", uiEventProto)
	setupCtor("MouseEvent", mouseEventProto)
	setupCtor("PointerEvent", js.protos["PointerEvent"])
	setupCtor("TouchEvent", js.protos["TouchEvent"])
	setupCtor("FocusEvent", js.protos["FocusEvent"])
	setupCtor("InputEvent", js.protos["InputEvent"])
	setupCtor("KeyboardEvent", js.protos["KeyboardEvent"])
	setupCtor("WheelEvent", js.protos["WheelEvent"])
	setupCtor("CompositionEvent", js.protos["CompositionEvent"])
	setupCtor("ErrorEvent", js.protos["ErrorEvent"])
	setupCtor("GamepadEvent", js.protos["GamepadEvent"])
	setupCtor("AnimationEvent", js.protos["AnimationEvent"])
	setupCtor("TransitionEvent", js.protos["TransitionEvent"])
	setupCtor("ProgressEvent", progressEventProto)
	setupCtor("CommandEvent", commandEventProto)
	setupCtor("TextEvent", textEventProto)
	if _, err := vm.RunString(`(function(){
		var p = TextEvent.prototype;
		var f = function TextEvent() { throw new TypeError("Illegal constructor"); };
		f.prototype = p;
		p.constructor = f;
		globalThis.TextEvent = f;
	})();`); err != nil {
		log.Errorf("TextEvent constructor setup failed: %v", err)
	}

	// Add constants to constructors too
	for _, name := range []string{"Event", "CustomEvent", "UIEvent", "MouseEvent", "PointerEvent", "TouchEvent", "FocusEvent", "InputEvent", "KeyboardEvent", "WheelEvent", "CompositionEvent", "ErrorEvent", "ProgressEvent", "CommandEvent"} {
		ctor := vm.Get(name).ToObject(vm)
		ctor.Set("NONE", 0)
		ctor.Set("CAPTURING_PHASE", 1)
		ctor.Set("AT_TARGET", 2)
		ctor.Set("BUBBLING_PHASE", 3)
	}
	if _, err := vm.RunString(`
		Object.defineProperty(ProgressEvent, "length", { value: 1, writable: false, enumerable: false, configurable: true });
		Object.defineProperty(ProgressEvent, "prototype", { value: ProgressEvent.prototype, writable: false, enumerable: false, configurable: false });
		Object.defineProperty(this, "ProgressEvent", { value: ProgressEvent, writable: true, enumerable: false, configurable: true });
	`); err != nil {
		log.Errorf("ProgressEvent descriptor setup failed: %v", err)
	}

	errorProto := vm.Get("Error").ToObject(vm).Get("prototype").ToObject(vm)
	js.protos["Error"] = errorProto
	_ = createProto("DOMException", errorProto)

	vm.Set("DOMException", js.domExceptionConstructor())
	domExceptionCtorObj := vm.Get("DOMException").ToObject(vm)
	domExceptionCtorObj.Set("name", "DOMException")
	domExceptionCtorObj.Set("prototype", js.protos["DOMException"])
	js.protos["DOMException"].Set("constructor", domExceptionCtorObj)

	// Standard DOMException constants
	errs := map[string]int{
		"INDEX_SIZE_ERR":              1,
		"DOMSTRING_SIZE_ERR":          2,
		"HIERARCHY_REQUEST_ERR":       3,
		"WRONG_DOCUMENT_ERR":          4,
		"INVALID_CHARACTER_ERR":       5,
		"NO_DATA_ALLOWED_ERR":         6,
		"NO_MODIFICATION_ALLOWED_ERR": 7,
		"NOT_FOUND_ERR":               8,
		"NOT_SUPPORTED_ERR":           9,
		"INUSE_ATTRIBUTE_ERR":         10,
		"INVALID_STATE_ERR":           11,
		"SYNTAX_ERR":                  12,
		"INVALID_MODIFICATION_ERR":    13,
		"NAMESPACE_ERR":               14,
		"INVALID_ACCESS_ERR":          15,
		"VALIDATION_ERR":              16,
		"TYPE_MISMATCH_ERR":           17,
		"SECURITY_ERR":                18,
		"NETWORK_ERR":                 19,
		"ABORT_ERR":                   20,
		"URL_MISMATCH_ERR":            21,
		"QUOTA_EXCEEDED_ERR":          22,
		"TIMEOUT_ERR":                 23,
		"INVALID_NODE_TYPE_ERR":       24,
		"DATA_CLONE_ERR":              25,
	}
	for name, val := range errs {
		domExceptionCtorObj.Set(name, val)
		js.protos["DOMException"].Set(name, val)
	}

	js.protos["DOMException"].Set("toString", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		name := this.Get("name").String()
		msg := this.Get("message").String()
		return vm.ToValue(name + ": " + msg)
	})
}

func (js *JS) domExceptionConstructor() func(goja.ConstructorCall) *goja.Object {
	return func(call goja.ConstructorCall) *goja.Object {
		msg := ""
		name := "Error"
		if len(call.Arguments) > 0 {
			msg = call.Argument(0).String()
		}
		if len(call.Arguments) > 1 {
			name = call.Argument(1).String()
		}
		obj := call.This
		obj.SetPrototype(js.protos["DOMException"])
		obj.Set("message", msg)
		obj.Set("name", name)

		codes := map[string]int{
			"IndexSizeError": 1, "INDEX_SIZE_ERR": 1,
			"DOMStringSizeError": 2, "DOMSTRING_SIZE_ERR": 2,
			"HierarchyRequestError": 3, "HIERARCHY_REQUEST_ERR": 3,
			"WrongDocumentError": 4, "WRONG_DOCUMENT_ERR": 4,
			"InvalidCharacterError": 5, "INVALID_CHARACTER_ERR": 5,
			"NoDataAllowedError": 6, "NO_DATA_ALLOWED_ERR": 6,
			"NoModificationAllowedError": 7, "NO_MODIFICATION_ALLOWED_ERR": 7,
			"NotFoundError": 8, "NOT_FOUND_ERR": 8,
			"NotSupportedError": 9, "NOT_SUPPORTED_ERR": 9,
			"InUseAttributeError": 10, "INUSE_ATTRIBUTE_ERR": 10,
			"InvalidStateError": 11, "INVALID_STATE_ERR": 11,
			"SyntaxError": 12, "SYNTAX_ERR": 12,
			"InvalidModificationError": 13, "INVALID_MODIFICATION_ERR": 13,
			"NamespaceError": 14, "NAMESPACE_ERR": 14,
			"InvalidAccessError": 15, "INVALID_ACCESS_ERR": 15,
			"ValidationError": 16, "VALIDATION_ERR": 16,
			"TypeMismatchError": 17, "TYPE_MISMATCH_ERR": 17,
			"SecurityError": 18, "SECURITY_ERR": 18,
			"NetworkError": 19, "NETWORK_ERR": 19,
			"AbortError": 20, "ABORT_ERR": 20,
			"URLMismatchError": 21, "URL_MISMATCH_ERR": 21,
			"QuotaExceededError": 22, "QUOTA_EXCEEDED_ERR": 22,
			"TimeoutError": 23, "TIMEOUT_ERR": 23,
			"InvalidNodeTypeError": 24, "INVALID_NODE_TYPE_ERR": 24,
			"DataCloneError": 25, "DATA_CLONE_ERR": 25,
		}

		canonicalNames := map[string]string{
			"INDEX_SIZE_ERR":              "IndexSizeError",
			"DOMSTRING_SIZE_ERR":          "DOMStringSizeError",
			"HIERARCHY_REQUEST_ERR":       "HierarchyRequestError",
			"WRONG_DOCUMENT_ERR":          "WrongDocumentError",
			"INVALID_CHARACTER_ERR":       "InvalidCharacterError",
			"NO_DATA_ALLOWED_ERR":         "NoDataAllowedError",
			"NO_MODIFICATION_ALLOWED_ERR": "NoModificationAllowedError",
			"NOT_FOUND_ERR":               "NotFoundError",
			"NOT_SUPPORTED_ERR":           "NotSupportedError",
			"INUSE_ATTRIBUTE_ERR":         "InUseAttributeError",
			"INVALID_STATE_ERR":           "InvalidStateError",
			"SYNTAX_ERR":                  "SyntaxError",
			"INVALID_MODIFICATION_ERR":    "InvalidModificationError",
			"NAMESPACE_ERR":               "NamespaceError",
			"INVALID_ACCESS_ERR":          "InvalidAccessError",
			"VALIDATION_ERR":              "ValidationError",
			"TYPE_MISMATCH_ERR":           "TypeMismatchError",
			"SECURITY_ERR":                "SecurityError",
			"NETWORK_ERR":                 "NetworkError",
			"ABORT_ERR":                   "AbortError",
			"URL_MISMATCH_ERR":            "URLMismatchError",
			"QUOTA_EXCEEDED_ERR":          "QuotaExceededError",
			"TIMEOUT_ERR":                 "TimeoutError",
			"INVALID_NODE_TYPE_ERR":       "InvalidNodeTypeError",
			"DATA_CLONE_ERR":              "DataCloneError",
		}
		if cn, ok := canonicalNames[name]; ok {
			obj.Set("name", cn)
			name = cn
		}

		if c, ok := codes[name]; ok {
			obj.Set("code", c)
		} else {
			obj.Set("code", 0)
		}
		log.Infof("DOMException created: name=%q code=%v msg=%q", name, obj.Get("code"), msg)
		return obj
	}
}

// DefineWindowEventHandler defines an event handler IDL attribute that also
// reflects its content attribute and is forwarded to the Window object.
func (js *JS) DefineWindowEventHandler(proto *goja.Object, name string) {
	vm := js.Runtime
	prop := "on" + name
	compile := func(raw string) goja.Value {
		fn, err := vm.RunString("(function(event){\n" + raw + "\n})")
		if err != nil {
			return goja.Null()
		}
		return fn
	}
	forward := func(val goja.Value) {
		if win := vm.Get("window"); win != nil && !goja.IsUndefined(win) && !goja.IsNull(win) {
			win.ToObject(vm).Set(prop, val)
		}
	}
	proto.DefineAccessorProperty(prop,
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			this := call.This.ToObject(vm)
			if val := this.Get("__" + prop); val != nil && !goja.IsUndefined(val) && !goja.IsNull(val) {
				return val
			}
			n := js.unwrapNode(this)
			if n != nil {
				if raw := n.Attr(prop); raw != "" {
					fn := compile(raw)
					if fn != nil && !goja.IsNull(fn) {
						this.Set("__"+prop, fn)
						forward(fn)
						return fn
					}
				}
			}
			return goja.Null()
		}),
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			this := call.This.ToObject(vm)
			n := js.unwrapNode(this)
			val := call.Argument(0)
			if val == nil || goja.IsUndefined(val) || goja.IsNull(val) || val.String() == "" {
				this.Set("__"+prop, goja.Null())
				if n != nil {
					n.RemoveAttribute(prop)
				}
				forward(goja.Null())
				return goja.Undefined()
			}
			if _, ok := goja.AssertFunction(val); ok {
				this.Set("__"+prop, val)
				forward(val)
				return goja.Undefined()
			}
			if fn := compile(val.String()); fn != nil && !goja.IsNull(fn) {
				this.Set("__"+prop, fn)
				forward(fn)
			}
			return goja.Undefined()
		}), goja.FLAG_TRUE, goja.FLAG_TRUE)
}

func (js *JS) DefineEventHandler(proto *goja.Object, name string) {
	vm := js.Runtime
	prop := "on" + name
	proto.DefineAccessorProperty(prop,
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			this := call.This.ToObject(vm)
			val := this.Get("__" + prop)
			if val == nil || goja.IsUndefined(val) {
				if n := js.unwrapNode(this); n != nil {
					if raw := strings.TrimSpace(n.Attr(prop)); raw != "" {
						if compiled, err := vm.RunString("(function(event){\n" + raw + "\n})"); err == nil {
							this.Set("__"+prop, compiled)
							return compiled
						}
					}
				}
				return goja.Null()
			}
			return val
		}),
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			this := call.This.ToObject(vm)
			val := call.Argument(0)
			this.Set("__"+prop, val)
			return goja.Undefined()
		}), goja.FLAG_TRUE, goja.FLAG_TRUE)
}

// setLegacyEventProp stores legacy init*() arguments in the backing fields used
// by the event getters.
func setLegacyEventProp(obj *goja.Object, name string, v goja.Value) {
	switch name {
	case "type":
		obj.Set("_type", v.String())
	case "bubbles":
		obj.Set("_bubbles", v.ToBoolean())
	case "cancelable":
		obj.Set("_cancelable", v.ToBoolean())
	default:
		obj.Set(name, v)
	}
}
