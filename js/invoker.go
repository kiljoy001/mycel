package js

import (
	"strings"

	"github.com/dop251/goja"
	"github.com/psilva261/mycel/nodes"
	"golang.org/x/net/html"
)

// invokerBuiltinCommands are the built-in invoker command keywords.
var invokerBuiltinCommands = map[string]bool{
	"show-modal":         true,
	"request-close":      true,
	"show-popover":       true,
	"hide-popover":       true,
	"toggle-popover":     true,
	"open":               true,
	"close":              true,
	"toggle":             true,
	"play":               true,
	"pause":              true,
	"play-pause":         true,
	"mute":               true,
	"toggle-muted":       true,
	"toggle-fullscreen":  true,
	"request-fullscreen": true,
	"exit-fullscreen":    true,
	"step-up":            true,
	"step-down":          true,
	"show-picker":        true,
	"page-up":            true,
	"page-down":          true,
	"page-left":          true,
	"page-right":         true,
	"page-block-start":   true,
	"page-block-end":     true,
	"page-inline-start":  true,
	"page-inline-end":    true,
}

// canonicalInvokerCommand validates and canonicalizes a command value.
func canonicalInvokerCommand(raw string) string {
	if raw == "" {
		return ""
	}
	low := strings.ToLower(raw)
	if invokerBuiltinCommands[low] {
		return low
	}
	if strings.HasPrefix(raw, "--") {
		return raw
	}
	return ""
}

// buttonEffectiveType returns the IDL type of a button element.
func buttonEffectiveType(n *nodes.Node) string {
	raw := strings.ToLower(strings.TrimSpace(n.Attr("type")))
	switch raw {
	case "reset", "submit", "button":
		return raw
	}
	if n.HasAttr("commandfor") || n.HasAttr("command") {
		return "button"
	}
	return "submit"
}

// buttonCommandForElement resolves the commandForElement target.
func (js *JS) buttonCommandForElement(btn *nodes.Node, this *goja.Object) goja.Value {
	if btn == nil {
		return goja.Null()
	}
	if this != nil {
		explicit := this.Get("__commandForExplicit")
		if explicit != nil && !goja.IsUndefined(explicit) && explicit.ToBoolean() {
			v := this.Get("__commandFor")
			if v == nil || goja.IsUndefined(v) || goja.IsNull(v) {
				return goja.Null()
			}
			return v
		}
	}
	id := btn.Attr("commandfor")
	if id == "" {
		return goja.Null()
	}
	doc := btn.OwnerDocument()
	if doc == nil {
		return goja.Null()
	}
	if found := js.findByID(doc, id); found != nil {
		return js.wrapNode(found)
	}
	return goja.Null()
}

func shadowTreeRoot(n *nodes.Node) *nodes.Node {
	for cur := n; cur != nil; cur = cur.ParentNode() {
		if cur.IsShadowRoot() {
			return cur
		}
	}
	return nil
}

func setButtonCommandForElement(js *JS, call goja.FunctionCall, btn *nodes.Node) {
	vm := js.Runtime
	this := call.This.ToObject(vm)
	arg := call.Argument(0)
	this.Set("__commandForExplicit", true)
	if goja.IsNull(arg) || goja.IsUndefined(arg) {
		this.Set("__commandFor", goja.Null())
		btn.RemoveAttribute("commandfor")
		return
	}
	target := js.unwrapNode(arg)
	if target == nil {
		panic(vm.NewTypeError("commandForElement must be an Element"))
	}
	btnRoot := shadowTreeRoot(btn)
	btn.SetAttr("commandfor", target.Attr("id"))
	targetRoot := shadowTreeRoot(target)
	if targetRoot != nil && targetRoot != btnRoot {
		this.Set("__commandFor", goja.Null())
		return
	}
	this.Set("__commandFor", arg)
}

func (js *JS) buttonCommandValue(btn *nodes.Node) string {
	if btn == nil {
		return ""
	}
	return canonicalInvokerCommand(btn.Attr("command"))
}

// commandTargetCompatible reports whether a built-in command applies to the
// given target element.
func commandTargetCompatible(command string, target *nodes.Node) bool {
	if strings.HasPrefix(command, "--") {
		return target != nil
	}
	if target == nil {
		return false
	}
	tag := strings.ToLower(target.Data())
	ns := ""
	if target.DomSubtree != nil {
		ns = target.DomSubtree.Namespace
	}
	isHTML := ns == "" || strings.EqualFold(ns, "http://www.w3.org/1999/xhtml")
	switch command {
	case "show-modal", "request-close":
		return isHTML && tag == "dialog"
	case "show-popover", "hide-popover", "toggle-popover":
		return isHTML
	case "open", "toggle":
		return isHTML && tag == "details"
	case "close":
		return isHTML && (tag == "dialog" || tag == "details")
	case "play", "pause", "play-pause", "mute", "toggle-muted":
		return isHTML && (tag == "audio" || tag == "video")
	case "toggle-fullscreen", "request-fullscreen", "exit-fullscreen":
		return true
	case "step-up", "step-down":
		return isHTML && tag == "input" && inputType(target) == "number"
	case "show-picker":
		return isHTML && tag == "input"
	case "page-up", "page-down", "page-left", "page-right",
		"page-block-start", "page-block-end", "page-inline-start", "page-inline-end":
		return isHTML
	}
	return false
}

// dispatchInvokerCommand runs the command associated with a button, returning
// true when a command was recognized (whether or not its event was canceled).
func (js *JS) dispatchInvokerCommand(btn *nodes.Node, trusted bool) bool {
	command := js.buttonCommandValue(btn)
	if command == "" {
		return false
	}
	targetVal := js.buttonCommandForElement(btn, js.nodeCache[btn])
	target := js.unwrapNode(targetVal)
	if target == nil || !commandTargetCompatible(command, target) {
		return false
	}
	vm := js.Runtime
	ctor, ok := goja.AssertConstructor(vm.Get("CommandEvent"))
	if !ok {
		return false
	}
	init := vm.NewObject()
	init.Set("cancelable", true)
	init.Set("command", command)
	init.Set("source", js.wrapNode(retargetInvokerNode(btn, target)))
	ev, err := ctor(nil, vm.ToValue("command"), init)
	if err != nil || ev == nil {
		return false
	}
	ev.ToObject(vm).Set("_isTrusted", true)
	res := js.dispatchEventJS(goja.FunctionCall{This: js.wrapNode(target), Arguments: []goja.Value{ev}})
	if res != nil && !goja.IsUndefined(res) && !res.ToBoolean() {
		return true
	}
	js.performInvokerCommand(command, target, btn, trusted)
	return true
}

func (js *JS) performInvokerCommand(command string, target *nodes.Node, btn *nodes.Node, trusted bool) {
	vm := js.Runtime
	if !nodeConnectedToDocument(target) {
		return
	}
	tag := strings.ToLower(target.Data())
	switch command {
	case "show-modal":
		if target.HasAttr("open") {
			return
		}
		target.SetAttr("open", "open")
		if js.topLayer == nil {
			js.topLayer = make(map[*nodes.Node]bool)
		}
		if js.modalDialogs == nil {
			js.modalDialogs = make(map[*nodes.Node]bool)
		}
		js.topLayer[target] = true
		js.modalDialogs[target] = true
		js.markDirty()
	case "request-close", "close":
		if tag == "details" {
			target.RemoveAttribute("open")
			js.markDirty()
			return
		}
		if btn != nil && btn.HasAttr("value") {
			target.SetAttr("returnValue", btn.Attr("value"))
		}
		target.RemoveAttribute("open")
		if js.topLayer != nil {
			delete(js.topLayer, target)
		}
		if js.modalDialogs != nil {
			delete(js.modalDialogs, target)
		}
		js.markDirty()
	case "show-popover":
		js.showPopover(target)
	case "hide-popover":
		js.hidePopover(target)
	case "toggle-popover":
		if js.popoverOpen[target] {
			js.hidePopover(target)
		} else {
			js.showPopover(target)
		}
	case "open":
		target.SetAttr("open", "open")
		js.markDirty()
	case "toggle":
		if target.HasAttr("open") {
			target.RemoveAttribute("open")
		} else {
			target.SetAttr("open", "open")
		}
		js.markDirty()
	case "play", "pause", "play-pause", "mute", "toggle-muted":
		wrapped := js.wrapNode(target)
		if wrapped == nil {
			return
		}
		obj := wrapped.ToObject(vm)
		paused := true
		if v := obj.Get("__paused"); v != nil && !goja.IsUndefined(v) {
			paused = v.ToBoolean()
		}
		switch command {
		case "play":
			obj.Set("__paused", false)
		case "pause":
			obj.Set("__paused", true)
		case "play-pause":
			obj.Set("__paused", !paused)
		case "mute":
			obj.Set("__muted", true)
		case "toggle-muted":
			muted := false
			if v := obj.Get("__muted"); v != nil && !goja.IsUndefined(v) {
				muted = v.ToBoolean()
			}
			obj.Set("__muted", !muted)
		}
	case "toggle-fullscreen":
		if !trusted {
			return
		}
		js.mu.Lock()
		if js.fullscreenElement == target {
			js.fullscreenElement = nil
		} else {
			js.fullscreenElement = target
		}
		js.mu.Unlock()
		js.fireFullscreenChange()
	case "request-fullscreen":
		if !trusted {
			return
		}
		js.mu.Lock()
		js.fullscreenElement = target
		js.mu.Unlock()
		js.fireFullscreenChange()
	case "exit-fullscreen":
		if !trusted {
			return
		}
		js.mu.Lock()
		js.fullscreenElement = nil
		js.mu.Unlock()
		js.fireFullscreenChange()
	case "step-up":
		js.inputStep(goja.FunctionCall{This: js.wrapNode(target)}, target, 1)
	case "step-down":
		js.inputStep(goja.FunctionCall{This: js.wrapNode(target)}, target, -1)
	case "show-picker":
		// No native picker in the harness.
	case "page-up", "page-down", "page-left", "page-right",
		"page-block-start", "page-block-end", "page-inline-start", "page-inline-end":
		js.scrollByPageCommand(command, target)
	}
}

func (js *JS) scrollByPageCommand(command string, target *nodes.Node) {
	vm := js.Runtime
	wrapped := js.wrapNode(target)
	if wrapped == nil {
		return
	}
	obj := wrapped.ToObject(vm)
	height := int64(0)
	width := int64(0)
	if v := obj.Get("clientHeight"); v != nil && !goja.IsUndefined(v) {
		height = v.ToInteger()
	}
	if v := obj.Get("clientWidth"); v != nil && !goja.IsUndefined(v) {
		width = v.ToInteger()
	}
	disp := strings.ToLower(strings.TrimSpace(target.Css("display")))
	if disp == "none" {
		return
	}
	overflow := strings.ToLower(strings.TrimSpace(target.Css("overflow") + target.Css("overflow-x") + target.Css("overflow-y")))
	if overflow == "" || overflow == "visiblevisiblevisible" || overflow == "visible" || overflow == "clip" {
		return
	}
	if height <= 0 {
		height = 20
	}
	if width <= 0 {
		width = 20
	}
	st := int64(0)
	sl := int64(0)
	if v := obj.Get("scrollTop"); v != nil && !goja.IsUndefined(v) {
		st = v.ToInteger()
	}
	if v := obj.Get("scrollLeft"); v != nil && !goja.IsUndefined(v) {
		sl = v.ToInteger()
	}
	vertical := strings.HasPrefix(strings.ToLower(strings.TrimSpace(target.Css("writing-mode"))), "vertical")
	rtl := strings.EqualFold(strings.TrimSpace(target.Css("direction")), "rtl")
	switch command {
	case "page-up":
		st -= height
	case "page-down":
		st += height
	case "page-left":
		sl -= width
	case "page-right":
		sl += width
	case "page-block-start":
		if vertical {
			sl -= width
		} else {
			st -= height
		}
	case "page-block-end":
		if vertical {
			sl += width
		} else {
			st += height
		}
	case "page-inline-start":
		if vertical {
			st -= height
		} else if rtl {
			sl += width
		} else {
			sl -= width
		}
	case "page-inline-end":
		if vertical {
			st += height
		} else {
			sl += width
		}
	}
	obj.Set("scrollTop", st)
	obj.Set("scrollLeft", sl)
	js.markDirty()
}

func isHTMLElementNode(n *nodes.Node) bool {
	return n != nil && n.Type() == html.ElementNode
}

// retargetInvokerNode applies shadow retargeting to the event source.
func retargetInvokerNode(source, target *nodes.Node) *nodes.Node {
	s := source
	for s != nil {
		sr := shadowTreeRoot(s)
		tr := shadowTreeRoot(target)
		if sr == tr {
			return s
		}
		if sr != nil && sr.ShadowHost != nil {
			s = sr.ShadowHost
			continue
		}
		return source
	}
	return source
}
