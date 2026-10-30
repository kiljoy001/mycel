package js

import (
	"math"
	"net/mail"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/dop251/goja"
	"github.com/psilva261/mycel/nodes"
	"golang.org/x/net/html"
)

type validityFlags struct {
	valueMissing    bool
	typeMismatch    bool
	patternMismatch bool
	tooLong         bool
	tooShort        bool
	rangeUnderflow  bool
	rangeOverflow   bool
	stepMismatch    bool
	badInput        bool
	customError     bool
}

func (v validityFlags) valid() bool {
	return !(v.valueMissing || v.typeMismatch || v.patternMismatch || v.tooLong || v.tooShort ||
		v.rangeUnderflow || v.rangeOverflow || v.stepMismatch || v.badInput || v.customError)
}

func controlValue(n *nodes.Node) string {
	if n == nil {
		return ""
	}
	tag := strings.ToLower(n.Data())
	switch tag {
	case "textarea":
		return n.InnerText()
	case "select":
		if opts, err := n.Query("option"); err == nil {
			for _, o := range opts {
				if o.HasAttr("selected") {
					if o.HasAttr("value") {
						return o.Attr("value")
					}
					return strings.TrimSpace(o.InnerText())
				}
			}
		}
		return ""
	case "input":
		if t := strings.ToLower(n.Attr("type")); t == "checkbox" || t == "radio" {
			if n.HasAttr("checked") {
				return "on"
			}
			return ""
		}
		if n.HasAttr("value") {
			return n.Attr("value")
		}
		return ""
	}
	return ""
}

func sanitizeControlValue(value, typ string) string {
	if value == "" {
		return value
	}
	switch typ {
	case "number", "range":
		if strings.TrimSpace(value) != value {
			return ""
		}
		f, err := strconv.ParseFloat(value, 64)
		if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
			return ""
		}
	case "date":
		if _, err := time.Parse("2006-01-02", value); err != nil {
			return ""
		}
	case "datetime-local":
		if matched, _ := regexp.MatchString(`^\d{4}-\d{2}-\d{2}[T ]\d{2}:\d{2}(:\d{2}(\.\d+)?)?$`, value); !matched {
			return ""
		}
	case "month":
		if _, err := time.Parse("2006-01", value); err != nil {
			return ""
		}
	case "week":
		if matched, _ := regexp.MatchString(`^\d{4}-W\d{2}$`, value); !matched {
			return ""
		}
	}
	return value
}

func (js *JS) validityFor(n *nodes.Node) validityFlags {
	var v validityFlags
	if n == nil {
		return v
	}
	tag := strings.ToLower(n.Data())
	typ := strings.ToLower(n.Attr("type"))
	if tag == "button" || tag == "fieldset" || n.HasAttr("readonly") {
		return v
	}
	if n.HasAttr("disabled") && !(tag == "input" && (typ == "checkbox" || typ == "radio")) {
		return v
	}
	value := controlValue(n)
	value = sanitizeControlValue(value, typ)
	if tag == "input" && (typ == "submit" || typ == "reset" || typ == "button" || typ == "hidden" || typ == "image") {
		return v
	}
	if n.HasAttr("required") {
		if tag == "input" && typ == "radio" {
			name := n.Attr("name")
			if name == "" {
				v.valueMissing = false
			} else {
				groupChecked := false
				root := n.OwnerDocument()
				if root != nil {
					if radios, err := root.Query("input[type=radio]"); err == nil {
						for _, r := range radios {
							if r.Attr("name") == name && r.Ancestor("form") == n.Ancestor("form") && r.HasAttr("checked") {
								groupChecked = true
								break
							}
						}
					}
				}
				v.valueMissing = !groupChecked
			}
		} else if tag == "input" && typ == "checkbox" {
			v.valueMissing = !n.HasAttr("checked")
		} else {
			v.valueMissing = strings.TrimSpace(value) == ""
		}
	}
	if value != "" {
		switch typ {
		case "email":
			if n.HasAttr("multiple") {
				for _, part := range strings.Split(value, ",") {
					if _, err := mail.ParseAddress(strings.TrimSpace(part)); err != nil {
						v.typeMismatch = true
					}
				}
			} else if _, err := mail.ParseAddress(strings.TrimSpace(value)); err != nil {
				v.typeMismatch = true
			}
		case "url":
			if u, err := url.Parse(strings.TrimSpace(value)); err != nil || u.Scheme == "" {
				v.typeMismatch = true
			}
		case "number", "range":
			if _, err := strconv.ParseFloat(strings.TrimSpace(value), 64); err != nil {
				v.badInput = true
			}
		}
		if pat := n.Attr("pattern"); pat != "" {
			re, err := regexp.Compile("^(?:" + pat + ")$")
			if err == nil && !re.MatchString(value) {
				v.patternMismatch = true
			}
		}
		if max := n.Attr("maxlength"); max != "" {
			if m, err := strconv.Atoi(max); err == nil && len([]rune(value)) > m {
				v.tooLong = true
			}
		}
		if min := n.Attr("minlength"); min != "" {
			if m, err := strconv.Atoi(min); err == nil && len([]rune(value)) < m {
				v.tooShort = true
			}
		}
		if typ == "number" || typ == "range" {
			if f, err := strconv.ParseFloat(strings.TrimSpace(value), 64); err == nil {
				if mn := n.Attr("min"); mn != "" {
					if m, err := strconv.ParseFloat(mn, 64); err == nil && f < m {
						v.rangeUnderflow = true
					}
				}
				if mx := n.Attr("max"); mx != "" {
					if m, err := strconv.ParseFloat(mx, 64); err == nil && f > m {
						v.rangeOverflow = true
					}
				}
			}
		}
	}
	if js.customValidity[n] != "" {
		v.customError = true
	}
	return v
}

func (js *JS) validityObject(n *nodes.Node) *goja.Object {
	v := js.validityFor(n)
	obj := js.Runtime.NewObject()
	obj.Set("valueMissing", v.valueMissing)
	obj.Set("typeMismatch", v.typeMismatch)
	obj.Set("patternMismatch", v.patternMismatch)
	obj.Set("tooLong", v.tooLong)
	obj.Set("tooShort", v.tooShort)
	obj.Set("rangeUnderflow", v.rangeUnderflow)
	obj.Set("rangeOverflow", v.rangeOverflow)
	obj.Set("stepMismatch", v.stepMismatch)
	obj.Set("badInput", v.badInput)
	obj.Set("customError", v.customError)
	obj.Set("valid", v.valid())
	return obj
}

func (js *JS) validationMessageFor(n *nodes.Node) string {
	if msg := js.customValidity[n]; msg != "" {
		return msg
	}
	v := js.validityFor(n)
	switch {
	case v.valueMissing:
		return "Please fill out this field."
	case v.typeMismatch:
		return "Please enter a valid value."
	case v.patternMismatch:
		return "Please match the requested format."
	case v.tooLong:
		return "Please shorten this text."
	case v.tooShort:
		return "Please lengthen this text."
	case v.rangeUnderflow:
		return "Value is below the minimum."
	case v.rangeOverflow:
		return "Value is above the maximum."
	}
	return ""
}

func (js *JS) formControls(form *nodes.Node) []*nodes.Node {
	if form == nil {
		return nil
	}
	var out []*nodes.Node
	var walk func(*nodes.Node)
	walk = func(parent *nodes.Node) {
		for _, c := range parent.Children {
			if c.Type() == html.ElementNode {
				tag := strings.ToLower(c.Data())
				if (tag == "input" || tag == "select" || tag == "textarea" || tag == "button") && c.Ancestor("form") == form {
					out = append(out, c)
				}
			}
			walk(c)
		}
	}
	walk(form)
	return out
}

func (js *JS) checkFormValidity(form *nodes.Node, report bool) bool {
	valid := true
	for _, c := range js.formControls(form) {
		if !js.validityFor(c).valid() {
			valid = false
			js.dispatchInvalid(c)
			if report {
				if len(js.formControls(form)) > 0 {
					js.setFocusedNode(c)
				}
				break
			}
		}
	}
	return valid
}

func (js *JS) dispatchInvalid(n *nodes.Node) {
	ctor, ok := goja.AssertConstructor(js.Runtime.Get("Event"))
	if !ok {
		return
	}
	ev, err := ctor(nil, js.Runtime.ToValue("invalid"), js.Runtime.ToValue(map[string]any{"cancelable": true}))
	if err != nil || ev == nil {
		return
	}
	js.dispatchEventJS(goja.FunctionCall{This: js.wrapNode(n), Arguments: []goja.Value{ev}})
}

func (js *JS) initFormValidation() {
	vm := js.Runtime
	for _, name := range []string{"HTMLInputElement", "HTMLTextAreaElement", "HTMLSelectElement", "HTMLButtonElement"} {
		proto := js.protos[name]
		if proto == nil {
			continue
		}
		proto.DefineAccessorProperty("form",
			vm.ToValue(func(call goja.FunctionCall) goja.Value {
				n := js.unwrapNode(call.This)
				if n == nil {
					return goja.Null()
				}
				if owner := js.formOwner(n); owner != nil {
					return js.wrapNode(owner)
				}
				return goja.Null()
			}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)
		proto.DefineAccessorProperty("validity",
			vm.ToValue(func(call goja.FunctionCall) goja.Value {
				return js.validityObject(js.unwrapNode(call.This))
			}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)
		proto.DefineAccessorProperty("validationMessage",
			vm.ToValue(func(call goja.FunctionCall) goja.Value {
				return vm.ToValue(js.validationMessageFor(js.unwrapNode(call.This)))
			}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)
		proto.DefineAccessorProperty("willValidate",
			vm.ToValue(func(call goja.FunctionCall) goja.Value {
				n := js.unwrapNode(call.This)
				return vm.ToValue(n != nil && !n.HasAttr("disabled"))
			}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)
		proto.Set("setCustomValidity", func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n != nil {
				if js.customValidity == nil {
					js.customValidity = make(map[*nodes.Node]string)
				}
				js.customValidity[n] = call.Argument(0).String()
			}
			return goja.Undefined()
		})
		proto.Set("checkValidity", func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			ok := n == nil || js.validityFor(n).valid()
			if !ok {
				js.dispatchInvalid(n)
			}
			return vm.ToValue(ok)
		})
		proto.Set("reportValidity", func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			ok := n == nil || js.validityFor(n).valid()
			if !ok {
				js.dispatchInvalid(n)
				js.setFocusedNode(n)
			}
			return vm.ToValue(ok)
		})
	}
	if form := js.protos["HTMLFormElement"]; form != nil {
		form.DefineAccessorProperty("noValidate",
			vm.ToValue(func(call goja.FunctionCall) goja.Value {
				n := js.unwrapNode(call.This)
				return vm.ToValue(n != nil && n.HasAttr("novalidate"))
			}),
			vm.ToValue(func(call goja.FunctionCall) goja.Value {
				n := js.unwrapNode(call.This)
				if n != nil {
					if call.Argument(0).ToBoolean() {
						n.SetAttr("novalidate", "")
					} else {
						n.RemoveAttribute("novalidate")
					}
				}
				return goja.Undefined()
			}), goja.FLAG_TRUE, goja.FLAG_TRUE)
		form.Set("checkValidity", func(call goja.FunctionCall) goja.Value {
			return vm.ToValue(js.checkFormValidity(js.unwrapNode(call.This), false))
		})
		form.Set("reportValidity", func(call goja.FunctionCall) goja.Value {
			return vm.ToValue(js.checkFormValidity(js.unwrapNode(call.This), true))
		})
		form.Set("requestSubmit", func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n == nil {
				return goja.Undefined()
			}
			if !n.HasAttr("novalidate") && !js.checkFormValidity(n, true) {
				return goja.Undefined()
			}
			ctor, _ := goja.AssertConstructor(vm.Get("Event"))
			ev, _ := ctor(nil, vm.ToValue("submit"), vm.ToValue(map[string]any{"bubbles": true, "cancelable": true}))
			ok := js.dispatchEventJS(goja.FunctionCall{This: js.wrapNode(n), Arguments: []goja.Value{ev}})
			if ok.ToBoolean() && js.OnSubmit != nil {
				js.OnSubmit(n, nil)
			}
			return goja.Undefined()
		})
	}
}
