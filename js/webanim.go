package js

import (
	"strconv"
	"strings"

	"github.com/dop251/goja"
	"golang.org/x/net/html"
)

func kebabCase(s string) string {
	var b strings.Builder
	for i, r := range s {
		if r >= 'A' && r <= 'Z' {
			if i > 0 {
				b.WriteByte('-')
			}
			b.WriteRune(r + ('a' - 'A'))
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

func (js *JS) applyKeyframeStyles(target goja.Value, keyframes goja.Value, prev *goja.Value) {
	vm := js.Runtime
	if target == nil || goja.IsUndefined(target) || goja.IsNull(target) {
		return
	}
	n := js.unwrapNode(target)
	if n == nil {
		return
	}
	if prev != nil {
		if pv := n.Attr("style"); pv != "" {
			*prev = vm.ToValue(pv)
		}
	}
	if keyframes == nil || goja.IsUndefined(keyframes) || goja.IsNull(keyframes) {
		return
	}
	obj := keyframes.ToObject(vm)
	if obj == nil {
		return
	}
	length := int(obj.Get("length").ToInteger())
	if length == 0 {
		return
	}
	frame := obj.Get(strconv.Itoa(length - 1))
	if frame == nil || goja.IsUndefined(frame) || goja.IsNull(frame) {
		return
	}
	frameObj := frame.ToObject(vm)
	var decls []string
	for _, k := range frameObj.Keys() {
		if strings.HasPrefix(k, "__") || k == "offset" || k == "easing" || k == "composite" {
			continue
		}
		v := frameObj.Get(k)
		if v == nil || goja.IsUndefined(v) || goja.IsNull(v) {
			continue
		}
		decls = append(decls, kebabCase(k)+": "+v.String())
	}
	if len(decls) == 0 {
		return
	}
	n.SetAttr("style", strings.Join(decls, "; "))
	js.handleElementAttributeMutation(n, "style")
	js.markDirty()
}

func (js *JS) initWebAnimationsPrototypes(createProto func(string, *goja.Object) *goja.Object) {
	vm := js.Runtime
	keyframeProto := createProto("KeyframeEffect", nil)
	vm.Set("KeyframeEffect", func(call goja.ConstructorCall) *goja.Object {
		obj := call.This
		obj.SetPrototype(keyframeProto)
		if len(call.Arguments) > 0 {
			obj.Set("__target", call.Arguments[0])
		}
		if len(call.Arguments) > 1 {
			obj.Set("__keyframes", call.Arguments[1])
		} else {
			obj.Set("__keyframes", vm.NewArray())
		}
		if len(call.Arguments) > 2 {
			obj.Set("__duration", call.Arguments[2])
		}
		return obj
	})
	keyframeProto.Set("setKeyframes", func(call goja.FunctionCall) goja.Value {
		call.This.ToObject(vm).Set("__keyframes", call.Argument(0))
		return goja.Undefined()
	})
	keyframeProto.Set("getKeyframes", func(call goja.FunctionCall) goja.Value {
		if k := call.This.ToObject(vm).Get("__keyframes"); k != nil {
			return k
		}
		return vm.NewArray()
	})

	animationProto := createProto("Animation", nil)
	vm.Set("Animation", func(call goja.ConstructorCall) *goja.Object {
		obj := call.This
		obj.SetPrototype(animationProto)
		if len(call.Arguments) > 0 {
			obj.Set("__effect", call.Arguments[0])
		}
		if len(call.Arguments) > 1 {
			obj.Set("__timeline", call.Arguments[1])
		}
		obj.Set("playState", "idle")
		p, resolve, _ := vm.NewPromise()
		resolve(goja.Undefined())
		obj.Set("ready", p)
		p2, resolve2, _ := vm.NewPromise()
		resolve2(goja.Undefined())
		obj.Set("finished", p2)
		return obj
	})
	animationProto.Set("play", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		effect := this.Get("__effect")
		if effect != nil && !goja.IsUndefined(effect) && !goja.IsNull(effect) {
			eo := effect.ToObject(vm)
			var prev goja.Value
			js.applyKeyframeStyles(eo.Get("__target"), eo.Get("__keyframes"), &prev)
			if prev != nil {
				this.Set("__prevStyle", prev)
			}
		}
		this.Set("playState", "running")
		return goja.Undefined()
	})
	animationProto.Set("cancel", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		effect := this.Get("__effect")
		if effect != nil && !goja.IsUndefined(effect) && !goja.IsNull(effect) {
			eo := effect.ToObject(vm)
			if target := eo.Get("__target"); target != nil {
				if n := js.unwrapNode(target); n != nil {
					if prev := this.Get("__prevStyle"); prev != nil && !goja.IsUndefined(prev) && !goja.IsNull(prev) && prev.String() != "" {
						n.SetAttr("style", prev.String())
					} else {
						n.RemoveAttribute("style")
					}
					js.handleElementAttributeMutation(n, "style")
					js.markDirty()
				}
			}
		}
		this.Set("playState", "idle")
		return goja.Undefined()
	})
	animationProto.Set("pause", func(call goja.FunctionCall) goja.Value {
		call.This.ToObject(vm).Set("playState", "paused")
		return goja.Undefined()
	})
	animationProto.Set("finish", func(call goja.FunctionCall) goja.Value {
		call.This.ToObject(vm).Set("playState", "finished")
		return goja.Undefined()
	})
	_ = html.Node{}
}
