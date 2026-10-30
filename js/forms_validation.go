package js

import (
	"fmt"
	"math"
	"math/big"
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

func (js *JS) controlValue(n *nodes.Node) string {
	if n == nil {
		return ""
	}
	tag := strings.ToLower(n.Data())
	switch tag {
	case "textarea":
		return js.inputValue(n)
	case "select":
		if opts, err := n.Query("option"); err == nil {
			for _, o := range opts {
				if js.optionSelectedness(o) {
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
			if js.inputChecked(n) {
				return "on"
			}
			return ""
		}
		return js.inputValue(n)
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
	if tag == "fieldset" || tag == "output" || tag == "object" {
		return v
	}
	value := js.controlValue(n)
	if tag == "input" && (typ == "submit" || typ == "reset" || typ == "button" || typ == "hidden" || typ == "image") {
		return v
	}
	if tag == "input" && typ == "radio" {
		name := n.Attr("name")
		if name == "" {
			if n.HasAttr("required") {
				v.valueMissing = false
			}
		} else {
			groupChecked := false
			groupRequired := false
			root := n
			for root.ParentNode() != nil {
				root = root.ParentNode()
			}
			form := js.formOwner(n)
			root.Traverse(func(_ int, r *nodes.Node) {
				if r.Type() == html.ElementNode && strings.EqualFold(r.Data(), "input") &&
					strings.EqualFold(inputType(r), "radio") && r.Attr("name") == name &&
					js.formOwner(r) == form {
					if js.inputChecked(r) {
						groupChecked = true
					}
					if r.HasAttr("required") {
						groupRequired = true
					}
				}
			})
			if groupRequired {
				v.valueMissing = !groupChecked
			}
		}
	} else if n.HasAttr("required") {
		if tag == "input" && typ == "checkbox" {
			v.valueMissing = !js.inputChecked(n)
		} else if tag == "select" {
			var selected *nodes.Node
			for _, o := range selectOptionList(n) {
				if js.optionSelectedness(o) {
					selected = o
					break
				}
			}
			if selected == nil {
				v.valueMissing = true
			} else if js.selectPlaceholderOption(n) == selected {
				v.valueMissing = true
			} else {
				v.valueMissing = false
			}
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
			if ok, valid := js.patternMatches(pat, value); valid && !ok {
				v.patternMismatch = true
			}
		}
		// tooLong/tooShort only apply after interactive editing; tests use
		// scripted values which never set the dirty value flag.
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
				base := "0"
				if mn := strings.TrimSpace(n.Attr("min")); mn != "" {
					base = mn
				}
				step := "1"
				if st := strings.ToLower(strings.TrimSpace(n.Attr("step"))); st != "" && st != "any" {
					step = st
				}
				if stepMismatchRat(value, base, step) {
					v.stepMismatch = true
				}
			}
		}
		if u, ok := inputUnits(typ, value); ok {
			minU, maxU, hasMin, hasMax := inputValueBounds(n, typ)
			if hasMin && hasMax && minU > maxU {
				if u > maxU && u < minU {
					v.rangeUnderflow = true
					v.rangeOverflow = true
				}
			} else {
				if hasMin && u < minU {
					v.rangeUnderflow = true
				}
				if hasMax && u > maxU {
					v.rangeOverflow = true
				}
			}
			defaultStep, steppable := inputSteppable(typ)
			if steppable {
				step := defaultStep
				if st := strings.ToLower(strings.TrimSpace(n.Attr("step"))); st != "" && st != "any" {
					if f, err := strconv.ParseFloat(st, 64); err == nil && f > 0 {
						step = f
					}
				}
				base := inputDefaultBase(typ)
				if mn := n.Attr("min"); mn != "" {
					if mu, ok := inputUnits(typ, mn); ok {
						base = mu
					}
				}
				ratio := (u - base) / step
				if math.Abs(ratio-math.Round(ratio)) > 1e-6 {
					v.stepMismatch = true
				}
			}
		}
	}
	supportsReadonly := tag == "textarea"
	if tag == "input" {
		switch typ {
		case "text", "search", "url", "tel", "email", "password", "date", "month", "week", "time", "datetime-local", "number":
			supportsReadonly = true
		}
	}
	if supportsReadonly && (n.HasAttr("disabled") || n.HasAttr("readonly")) {
		v.valueMissing = false
	}
	if js.customValidity[n] != "" {
		v.customError = true
	}
	return v
}

func (js *JS) validityObject(n *nodes.Node) *goja.Object {
	v := js.validityFor(n)
	vm := js.Runtime
	proto := js.protos["ValidityState"]
	if proto == nil {
		proto = vm.NewObject()
		sym := vm.Get("Symbol").ToObject(vm).Get("toStringTag")
		if s, ok := sym.(*goja.Symbol); ok {
			proto.SetSymbol(s, vm.ToValue("ValidityState"))
		}
		ctorVal, _ := vm.RunString("(function ValidityState() { throw new TypeError('Illegal constructor'); })")
		if ctorVal != nil && !goja.IsUndefined(ctorVal) {
			c := ctorVal.ToObject(vm)
			c.Set("prototype", proto)
			proto.DefineDataProperty("constructor", c, goja.FLAG_TRUE, goja.FLAG_TRUE, goja.FLAG_FALSE)
			vm.GlobalObject().Set("ValidityState", c)
		}
		js.protos["ValidityState"] = proto
	}
	obj := vm.NewObject()
	obj.SetPrototype(proto)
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
	if !js.willValidate(n) {
		return ""
	}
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
		if !js.willValidate(c) {
			continue
		}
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
				return vm.ToValue(js.willValidate(n))
			}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)
		proto.Set("setCustomValidity", func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n != nil {
				if js.customValidity == nil {
					js.customValidity = make(map[*nodes.Node]string)
				}
				js.customValidity[n] = call.Argument(0).String()
				js.stylesDirty = true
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
			var submitter *nodes.Node
			if len(call.Arguments) > 0 && !goja.IsUndefined(call.Argument(0)) && !goja.IsNull(call.Argument(0)) {
				submitter = js.unwrapNode(call.Argument(0))
				if submitter == nil || !js.isSubmitButton(submitter) {
					panic(vm.NewTypeError("requestSubmit requires a submit button"))
				}
				if js.formOwner(submitter) != n {
					js.throwDOMException("NotFoundError", "The submit button is not owned by this form")
				}
			}
			if !n.HasAttr("novalidate") && !js.checkFormValidity(n, true) {
				return goja.Undefined()
			}
			ctor, _ := goja.AssertConstructor(vm.Get("Event"))
			ev, _ := ctor(nil, vm.ToValue("submit"), vm.ToValue(map[string]any{"bubbles": true, "cancelable": true}))
			if submitter != nil && ev != nil {
				ev.ToObject(vm).Set("submitter", js.wrapNode(submitter))
			}
			ok := js.dispatchEventJS(goja.FunctionCall{This: js.wrapNode(n), Arguments: []goja.Value{ev}})
			if ok.ToBoolean() && js.OnSubmit != nil {
				js.OnSubmit(n, submitter)
			}
			return goja.Undefined()
		})
	}
}

// typedValueKey converts date/time-ish input values to a comparable integer.
func typedValueKey(typ, value string) (int64, bool) {
	v := strings.TrimSpace(value)
	switch typ {
	case "date":
		t, err := time.Parse("2006-01-02", v)
		if err != nil {
			return 0, false
		}
		return t.Unix() / 86400, true
	case "month":
		t, err := time.Parse("2006-01", v)
		if err != nil {
			return 0, false
		}
		return int64(t.Year())*12 + int64(t.Month()), true
	case "week":
		var year, week int
		if _, err := fmt.Sscanf(v, "%d-W%d", &year, &week); err != nil || week < 1 || week > 53 {
			return 0, false
		}
		return int64(year)*100 + int64(week), true
	case "time":
		t, err := time.Parse("15:04", v)
		if err != nil {
			t, err = time.Parse("15:04:05", v)
			if err != nil {
				return 0, false
			}
		}
		return int64(t.Hour())*3600 + int64(t.Minute())*60 + int64(t.Second()), true
	case "datetime-local":
		for _, layout := range []string{"2006-01-02T15:04", "2006-01-02T15:04:05", "2006-01-02 15:04"} {
			if t, err := time.Parse(layout, v); err == nil {
				return t.Unix(), true
			}
		}
		return 0, false
	}
	return 0, false
}

// willValidate reports whether a control participates in constraint validation.
func (js *JS) willValidate(n *nodes.Node) bool {
	if n == nil || n.Type() != html.ElementNode {
		return false
	}
	tag := strings.ToLower(n.Data())
	switch tag {
	case "fieldset", "output", "object":
		return false
	case "input":
		typ := strings.ToLower(n.Attr("type"))
		if typ == "hidden" || typ == "button" || typ == "reset" {
			return false
		}
	case "button":
		typ := strings.ToLower(n.Attr("type"))
		if typ == "button" || typ == "reset" {
			return false
		}
	case "select", "textarea":
	default:
		return false
	}
	if tag != "select" && n.HasAttr("readonly") {
		return false
	}
	for cur := n; cur != nil; cur = cur.ParentNode() {
		if cur.Type() == html.ElementNode && strings.EqualFold(cur.Data(), "datalist") {
			return false
		}
	}
	if js.isDisabledFocusableElement(n) {
		return false
	}
	return true
}

// parseDecimalRat parses a decimal string (with optional exponent) exactly.
func parseDecimalRat(s string) (*big.Rat, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil, false
	}
	neg := false
	if strings.HasPrefix(s, "+") {
		s = s[1:]
	} else if strings.HasPrefix(s, "-") {
		neg = true
		s = s[1:]
	}
	exp := 0
	if i := strings.IndexAny(s, "eE"); i >= 0 {
		e, err := strconv.Atoi(s[i+1:])
		if err != nil {
			return nil, false
		}
		exp = e
		s = s[:i]
	}
	frac := 0
	if i := strings.IndexByte(s, '.'); i >= 0 {
		frac = len(s) - i - 1
		s = s[:i] + s[i+1:]
	}
	if s == "" {
		return nil, false
	}
	num := new(big.Int)
	if _, ok := num.SetString(s, 10); !ok {
		return nil, false
	}
	scale := exp - frac
	r := new(big.Rat).SetInt(num)
	if scale > 0 {
		r.Mul(r, new(big.Rat).SetInt(new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(scale)), nil)))
	} else if scale < 0 {
		r.Quo(r, new(big.Rat).SetInt(new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(-scale)), nil)))
	}
	if neg {
		r.Neg(r)
	}
	return r, true
}

func stepMismatchRat(value, base, step string) bool {
	v, ok1 := parseDecimalRat(value)
	b, ok2 := parseDecimalRat(base)
	st, ok3 := parseDecimalRat(step)
	if !ok1 || !ok2 || !ok3 || st.Sign() <= 0 {
		return false
	}
	ratio := new(big.Rat).Quo(new(big.Rat).Sub(v, b), st)
	return !ratio.IsInt()
}

func mismatchRatInt(value, base int64, step string, scale int64) bool {
	st, ok := parseDecimalRat(step)
	if !ok || st.Sign() <= 0 {
		return false
	}
	st.Mul(st, new(big.Rat).SetInt64(scale))
	if st.Sign() <= 0 {
		return false
	}
	ratio := new(big.Rat).Quo(new(big.Rat).Sub(new(big.Rat).SetInt64(value), new(big.Rat).SetInt64(base)), st)
	return !ratio.IsInt()
}

func typedBaseKey(typ string) int64 {
	switch typ {
	case "month":
		return 1970*12 + 1
	case "week":
		return int64(1970)*100 + 1
	}
	return 0
}

// typedStepScale is the number of base units in one step unit.
func typedStepScale(typ string) int64 {
	switch typ {
	case "date":
		return 1
	case "time":
		return 1
	case "datetime-local":
		return 1
	case "month":
		return 1
	case "week":
		return 1
	}
	return 1
}

// patternMatches compiles an HTML pattern with JavaScript regexp semantics,
// returning whether the value matches and whether the pattern is valid.
func (js *JS) patternMatches(pattern, value string) (bool, bool) {
	if translated, ok := translateVPattern(pattern); ok {
		pattern = translated
	} else {
		// Goja does not implement these binary Unicode properties; map them to
		// equivalent expressions so pattern validation still has HTML semantics.
		pattern = strings.ReplaceAll(pattern, `\p{ASCII_Hex_Digit}`, `[0-9A-Fa-f]`)
		pattern = strings.ReplaceAll(pattern, `\p{RGI_Emoji}`, `[\u{1F000}-\u{1FAFF}\u{2600}-\u{27BF}]`)
	}
	if !validVClassSyntax(pattern) {
		return false, false
	}
	vm := js.Runtime
	ctorObj, ok := goja.AssertConstructor(vm.Get("RegExp"))
	if !ok {
		return false, false
	}
	if _, err := ctorObj(nil, vm.ToValue(pattern), vm.ToValue("u")); err != nil {
		return false, false
	}
	reVal, err := ctorObj(nil, vm.ToValue("^(?:"+pattern+")$"), vm.ToValue("u"))
	if err != nil {
		return false, false
	}
	testFn, ok := goja.AssertFunction(reVal.ToObject(vm).Get("test"))
	if !ok {
		return false, false
	}
	res, err := testFn(reVal, vm.ToValue(value))
	if err != nil {
		return false, false
	}
	return res.ToBoolean(), true
}

// validVClassSyntax rejects the v-mode-only syntax errors that are valid in
// Unicode regexps, such as unescaped parentheses inside character classes.
func validVClassSyntax(pattern string) bool {
	runes := []rune(pattern)
	inClass := false
	classStart := -1
	escaped := false
	for i, r := range runes {
		if escaped {
			escaped = false
			continue
		}
		if r == '\\' {
			escaped = true
			continue
		}
		if inClass {
			if r == ']' {
				inClass = false
				continue
			}
			if r == '^' && i == classStart+1 {
				continue
			}
			if r == '-' {
				if i == classStart+1 || i+1 >= len(runes) {
					return false
				}
				prev, next := runes[i-1], runes[i+1]
				if prev == '-' || next == '-' || next == ']' || prev == '[' {
					return false
				}
				continue
			}
			switch r {
			case '(', ')', '[', '{', '}', '/', '|', '&', '!', '#', '$', '%', '*', '+', ',', '.', ':', ';', '<', '=', '>', '?', '@', '`', '~', '^':
				return false
			}
			continue
		}
		if r == '[' {
			inClass = true
			classStart = i
		}
	}
	return true
}

// translateVPattern rewrites the v-flag-only constructs used by the HTML
// pattern attribute into equivalent u-flag regular expressions.
func translateVPattern(pattern string) (string, bool) {
	changed := false
	pattern = strings.ReplaceAll(pattern, `\p{ASCII_Hex_Digit}`, `0-9A-Fa-f`)
	if strings.Contains(pattern, `--[`) {
		pattern = reVSetDifference.ReplaceAllString(pattern, `(?:(?![$2])[$1])`)
		changed = true
	}
	if strings.Contains(pattern, `\q{`) {
		if m := reVStringLiteral.FindStringSubmatch(pattern); m != nil {
			var alts []string
			for _, r := range m[1] {
				alts = append(alts, regexp.QuoteMeta(string(r)))
			}
			alts = append(alts, strings.Split(m[2], "|")...)
			for _, r := range m[3] {
				alts = append(alts, regexp.QuoteMeta(string(r)))
			}
			pattern = strings.Replace(pattern, m[0], "(?:"+strings.Join(alts, "|")+")", 1)
			changed = true
		}
	}
	return pattern, changed
}

var (
	reVSetDifference = regexp.MustCompile(`\[([^\[\]]*)--\[([^\[\]]*)\]\]`)
	reVStringLiteral = regexp.MustCompile(`\[([^\[\]]*)\\q\{([^}]*)\}([^\[\]]*)\]`)
)

// selectPlaceholderOption returns the select's placeholder option, if any.
func (js *JS) selectPlaceholderOption(sel *nodes.Node) *nodes.Node {
	if sel == nil || sel.HasAttr("multiple") || selectHasDisplaySize(sel) {
		return nil
	}
	for _, c := range sel.Children {
		if c.Type() != html.ElementNode {
			continue
		}
		if strings.EqualFold(c.Data(), "option") {
			val := strings.TrimSpace(c.InnerText())
			if c.HasAttr("value") {
				val = c.Attr("value")
			}
			if val == "" {
				return c
			}
			return nil
		}
		return nil
	}
	return nil
}
