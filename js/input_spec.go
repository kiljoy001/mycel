package js

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/dop251/goja"
	"github.com/psilva261/mycel/nodes"
	"golang.org/x/net/html"
)

// inputSteppable reports whether an input type allows stepUp/stepDown and
// returns the default step size in type-specific units.
func inputSteppable(typ string) (float64, bool) {
	switch typ {
	case "date":
		return 1, true
	case "week":
		return 1, true
	case "month":
		return 1, true
	case "time":
		return 60, true
	case "datetime-local":
		return 60, true
	case "number", "range":
		return 1, true
	}
	return 0, false
}

// inputDefaultBase returns the step base for a type without a min attribute.
func inputDefaultBase(typ string) float64 {
	switch typ {
	case "range":
		return 0
	case "date", "week", "month", "time", "datetime-local", "number":
		return 0
	}
	return 0
}

func inputEpoch() time.Time {
	return time.Date(1970, 1, 1, 0, 0, 0, 0, time.UTC)
}

// inputWeekBase is the Monday of 1970-W01.
func inputWeekBase() time.Time {
	return time.Date(1969, 12, 29, 0, 0, 0, 0, time.UTC)
}

// inputUnits converts an input value string into type-specific units.
func inputUnits(typ, value string) (float64, bool) {
	v := strings.TrimSpace(value)
	switch typ {
	case "number":
		f, err := strconv.ParseFloat(v, 64)
		if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
			return 0, false
		}
		return f, true
	case "range":
		f, err := strconv.ParseFloat(v, 64)
		if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
			return 0, false
		}
		return f, true
	case "date":
		y, m, d, ok := parseDateParts(v)
		if !ok {
			return 0, false
		}
		return float64(time.Date(y, time.Month(m), d, 0, 0, 0, 0, time.UTC).Unix() / 86400), true
	case "week":
		m := reInputWeek.FindStringSubmatch(v)
		if m == nil {
			return 0, false
		}
		var year, week int
		fmt.Sscanf(m[1], "%d", &year)
		fmt.Sscanf(m[2], "%d", &week)
		if year < 1 || week < 1 || week > weeksInISOYear(year) {
			return 0, false
		}
		jan4 := time.Date(year, 1, 4, 0, 0, 0, 0, time.UTC)
		off := (int(jan4.Weekday()) + 6) % 7
		monday := jan4.AddDate(0, 0, -off+7*(week-1))
		days := int64(monday.Sub(inputWeekBase()).Hours() / 24)
		return float64(days) / 7, true
	case "month":
		m := reInputMonth.FindStringSubmatch(v)
		if m == nil {
			return 0, false
		}
		var year, month int
		fmt.Sscanf(m[1], "%d", &year)
		fmt.Sscanf(m[2], "%d", &month)
		if year < 1 || month < 1 || month > 12 {
			return 0, false
		}
		return float64((year-1970)*12 + month - 1), true
	case "time":
		return inputTimeSeconds(v)
	case "datetime-local":
		m := reInputDateTime.FindStringSubmatch(v)
		if m == nil {
			return 0, false
		}
		y, mo, d, ok := parseDateParts(m[1] + "-" + m[2] + "-" + m[3])
		if !ok {
			return 0, false
		}
		h, mi, sec, ms, ok := parseTimeParts(m[4], m[5], m[6], m[7])
		if !ok {
			return 0, false
		}
		t := time.Date(y, time.Month(mo), d, h, mi, sec, ms*int(time.Millisecond), time.UTC)
		return float64(t.Unix()) + float64(ms)/1000, true
	}
	return 0, false
}

func inputTimeSeconds(v string) (float64, bool) {
	m := reInputTime.FindStringSubmatch(v)
	if m == nil {
		return 0, false
	}
	h, mi, sec, ms, ok := parseTimeParts(m[1], m[2], m[3], m[4])
	if !ok {
		return 0, false
	}
	return float64(h*3600+mi*60+sec) + float64(ms)/1000, true
}

// formatInputUnits converts type-specific units back into an input value.
func formatInputUnits(typ string, units float64) string {
	switch typ {
	case "number":
		return strconv.FormatFloat(units, 'f', -1, 64)
	case "range":
		return strconv.FormatFloat(units, 'f', -1, 64)
	case "date":
		t := inputEpoch().AddDate(0, 0, int(math.Round(units)))
		return t.Format("2006-01-02")
	case "week":
		t := inputWeekBase().AddDate(0, 0, int(math.Round(units))*7)
		year, week := t.ISOWeek()
		return fmt.Sprintf("%04d-W%02d", year, week)
	case "month":
		idx := int(math.Round(units))
		year := 1970 + floorDiv(idx, 12)
		month := floorMod(idx, 12) + 1
		return fmt.Sprintf("%04d-%02d", year, month)
	case "time":
		return formatTimeUnits(units)
	case "datetime-local":
		secs := math.Floor(units)
		frac := units - secs
		ms := int(math.Round(frac * 1000))
		t := inputEpoch().Add(time.Duration(int64(secs)) * time.Second)
		return t.Format("2006-01-02T") + formatTimeParts(t.Hour(), t.Minute(), t.Second(), ms)
	}
	return ""
}

func floorDiv(a, b int) int {
	q := a / b
	if a%b != 0 && (a < 0) != (b < 0) {
		q--
	}
	return q
}

func floorMod(a, b int) int {
	return a - floorDiv(a, b)*b
}

// inputValueBounds returns the min/max in type-specific units.
func inputValueBounds(n *nodes.Node, typ string) (min, max float64, hasMin, hasMax bool) {
	if typ == "range" {
		min, max, hasMin, hasMax = 0, 100, true, true
	}
	if v := strings.TrimSpace(n.Attr("min")); v != "" {
		if u, ok := inputUnits(typ, v); ok {
			min, hasMin = u, true
		}
	}
	if v := strings.TrimSpace(n.Attr("max")); v != "" {
		if u, ok := inputUnits(typ, v); ok {
			max, hasMax = u, true
		}
	}
	return
}

// inputValueAsDate returns the valueAsDate getter result.
func (js *JS) inputValueAsDate(n *nodes.Node) goja.Value {
	typ := inputType(n)
	switch typ {
	case "date", "month", "week", "time":
	default:
		return goja.Null()
	}
	val := js.inputValue(n)
	if val == "" {
		return goja.Null()
	}
	var t time.Time
	switch typ {
	case "date":
		tt, err := time.Parse("2006-01-02", val)
		if err != nil || tt.Year() < 1 {
			return goja.Null()
		}
		t = tt
	case "month":
		tt, err := time.Parse("2006-01", val)
		if err != nil || tt.Year() < 1 {
			return goja.Null()
		}
		t = tt
	case "week":
		var year, week int
		if _, err := fmt.Sscanf(val, "%d-W%d", &year, &week); err != nil || year < 1 || week < 1 || week > 53 {
			return goja.Null()
		}
		jan4 := time.Date(year, 1, 4, 0, 0, 0, 0, time.UTC)
		off := (int(jan4.Weekday()) + 6) % 7
		t = jan4.AddDate(0, 0, -off+7*(week-1))
	case "time":
		secs, ok := inputTimeSeconds(val)
		if !ok {
			return goja.Null()
		}
		t = inputEpoch().Add(time.Duration(secs) * time.Second)
	}
	return js.newDateValue(float64(t.UnixMilli()))
}

func (js *JS) newDateValue(ms float64) goja.Value {
	vm := js.Runtime
	dateCtor, _ := goja.AssertConstructor(vm.Get("Date"))
	if dateCtor == nil {
		return goja.Null()
	}
	d, err := dateCtor(nil, vm.ToValue(ms))
	if err != nil || d == nil {
		return goja.Null()
	}
	return d
}

func (js *JS) setInputValueIDL(n *nodes.Node, this *goja.Object, val string) {
	js.setInputValue(n, val)
}

// setInputValueAsDate implements the valueAsDate setter.
func (js *JS) setInputValueAsDate(call goja.FunctionCall, n *nodes.Node) {
	vm := js.Runtime
	typ := inputType(n)
	switch typ {
	case "date", "month", "week", "time":
	default:
		js.throwDOMException("InvalidStateError", "valueAsDate is not applicable to this input type")
	}
	arg := call.Argument(0)
	if goja.IsNull(arg) || goja.IsUndefined(arg) {
		js.setInputValueIDL(n, call.This.ToObject(vm), "")
		return
	}
	exported := arg.Export()
	t, ok := exported.(time.Time)
	if !ok {
		panic(vm.NewTypeError("valueAsDate requires a Date"))
	}
	switch typ {
	case "date":
		js.setInputValueIDL(n, call.This.ToObject(vm), sanitizeInputValue(t.UTC().Format("2006-01-02"), typ))
	case "month":
		js.setInputValueIDL(n, call.This.ToObject(vm), sanitizeInputValue(t.UTC().Format("2006-01"), typ))
	case "week":
		year, week := t.UTC().ISOWeek()
		js.setInputValueIDL(n, call.This.ToObject(vm), fmt.Sprintf("%04d-W%02d", year, week))
	case "time":
		secs := t.UTC().Hour()*3600 + t.UTC().Minute()*60 + t.UTC().Second()
		js.setInputValueIDL(n, call.This.ToObject(vm), formatInputUnits("time", float64(secs)))
	}
}

// inputValueAsNumber returns the valueAsNumber getter result.
func (js *JS) inputValueAsNumber(n *nodes.Node) goja.Value {
	vm := js.Runtime
	typ := inputType(n)
	val := js.inputValue(n)
	if typ == "range" {
		u, ok := inputUnits(typ, val)
		if !ok {
			return vm.ToValue(math.NaN())
		}
		return vm.ToValue(u)
	}
	if typ == "number" {
		if val == "" {
			return vm.ToValue(math.NaN())
		}
		f, err := strconv.ParseFloat(strings.TrimSpace(val), 64)
		if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
			return vm.ToValue(math.NaN())
		}
		return vm.ToValue(f)
	}
	u, ok := inputUnits(typ, val)
	if !ok {
		return vm.ToValue(math.NaN())
	}
	switch typ {
	case "date":
		return vm.ToValue(u * 86400000)
	case "week":
		t := inputWeekBase().AddDate(0, 0, int(math.Round(u))*7)
		return vm.ToValue(float64(t.UnixMilli()))
	case "month":
		return vm.ToValue(u)
	case "time":
		return vm.ToValue(u * 1000)
	case "datetime-local":
		return vm.ToValue(u * 1000)
	}
	return vm.ToValue(math.NaN())
}

// setInputValueAsNumber implements the valueAsNumber setter.
func (js *JS) setInputValueAsNumber(call goja.FunctionCall, n *nodes.Node) {
	vm := js.Runtime
	typ := inputType(n)
	f := call.Argument(0).ToFloat()
	if math.IsNaN(f) || math.IsInf(f, 0) {
		panic(vm.NewTypeError("valueAsNumber must be a finite number"))
	}
	if _, ok := inputSteppable(typ); !ok {
		js.throwDOMException("InvalidStateError", "valueAsNumber is not applicable to this input type")
	}
	var units float64
	switch typ {
	case "number":
		units = f
	case "range":
		min, max, _, _ := inputValueBounds(n, typ)
		units = f
		if units < min {
			units = min
		}
		if units > max {
			units = max
		}
	case "date":
		units = math.Floor(f / 86400000)
	case "week":
		days := math.Floor(f / 86400000)
		units = math.Floor((days + 3) / 7)
	case "month":
		units = f
	case "time":
		units = f / 1000
	case "datetime-local":
		units = f / 1000
	}
	js.setInputValueIDL(n, call.This.ToObject(vm), formatInputUnits(typ, units))
}

// inputStep implements stepUp (sign=1) and stepDown (sign=-1).
func (js *JS) inputStep(call goja.FunctionCall, n *nodes.Node, sign float64) {
	vm := js.Runtime
	typ := inputType(n)
	defaultStep, ok := inputSteppable(typ)
	if !ok {
		js.throwDOMException("InvalidStateError", "This input type does not support stepping")
	}
	stepAttr := strings.TrimSpace(n.Attr("step"))
	if strings.EqualFold(stepAttr, "any") {
		js.throwDOMException("InvalidStateError", "The step attribute is 'any'")
	}
	step := defaultStep
	if stepAttr != "" {
		if v, err := strconv.ParseFloat(stepAttr, 64); err == nil && v > 0 {
			step = v
		}
	}
	count := 1.0
	if len(call.Arguments) > 0 && !goja.IsUndefined(call.Argument(0)) {
		count = call.Argument(0).ToFloat()
	}
	if math.IsNaN(count) || math.IsInf(count, 0) {
		panic(vm.NewTypeError("step count must be a finite number"))
	}
	if count == 0 {
		return
	}
	minU, maxU, hasMin, hasMax := inputValueBounds(n, typ)
	if hasMin && hasMax && minU > maxU {
		return
	}
	base := inputDefaultBase(typ)
	if hasMin {
		base = minU
	}
	cur, hasCur := inputUnits(typ, js.inputValue(n))
	hadValue := hasCur
	if !hasCur {
		if typ == "range" {
			cur = base
		} else {
			cur = 0
		}
	}
	if hadValue && hasMin && cur < minU {
		return
	}
	if hadValue && hasMax && cur > maxU {
		return
	}
	target := cur + sign*count*step
	if hasMax && target > maxU {
		target = alignDown(maxU, base, step)
		if hadValue && target < cur {
			return
		}
	}
	if hasMin && target < minU {
		target = alignUp(minU, base, step)
		if hadValue && target > cur {
			return
		}
	}
	if typ == "date" || typ == "week" || typ == "month" {
		target = math.Round(target)
	}
	js.setInputValueIDL(n, call.This.ToObject(vm), formatInputUnits(typ, target))
}

func alignDown(max, base, step float64) float64 {
	if step <= 0 {
		return max
	}
	rem := math.Mod(max-base, step)
	if rem < 0 {
		rem += step
	}
	return max - rem
}

func alignUp(min, base, step float64) float64 {
	if step <= 0 {
		return min
	}
	rem := math.Mod(min-base, step)
	if rem < 0 {
		rem += step
	}
	if rem == 0 {
		return min
	}
	return min + (step - rem)
}

// inputTextSelectionApplicable reports whether selection APIs apply.
func inputTextSelectionApplicable(typ string) bool {
	switch typ {
	case "text", "search", "url", "tel", "password":
		return true
	}
	return false
}

// defineInputSelection installs the selection APIs on HTMLInputElement.
func (js *JS) defineInputSelection(proto *goja.Object) {
	vm := js.Runtime
	typeOk := func(n *nodes.Node) bool {
		return n != nil && inputTextSelectionApplicable(inputType(n))
	}
	getSel := func(call goja.FunctionCall, key string) (int, bool) {
		this := call.This.ToObject(vm)
		v := this.Get(key)
		if v == nil || goja.IsUndefined(v) || goja.IsNull(v) {
			return 0, false
		}
		return int(v.ToInteger()), true
	}
	proto.DefineAccessorProperty("selectionStart",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if !typeOk(n) {
				return goja.Null()
			}
			v, _ := getSel(call, "__selStart")
			if l := len([]rune(js.inputValue(n))); v > l {
				v = l
			}
			return vm.ToValue(v)
		}),
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if !typeOk(n) {
				js.throwDOMException("InvalidStateError", "selectionStart is not applicable")
			}
			start := int(call.Argument(0).ToInteger())
			if start < 0 {
				start = 0
			}
			if l := len([]rune(js.inputValue(n))); start > l {
				start = l
			}
			end, _ := getSel(call, "__selEnd")
			if end < start {
				end = start
			}
			call.This.ToObject(vm).Set("__selStart", vm.ToValue(start))
			call.This.ToObject(vm).Set("__selEnd", vm.ToValue(end))
			return goja.Undefined()
		}), goja.FLAG_TRUE, goja.FLAG_TRUE)
	proto.DefineAccessorProperty("selectionEnd",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if !typeOk(n) {
				return goja.Null()
			}
			v, _ := getSel(call, "__selEnd")
			if l := len([]rune(js.inputValue(n))); v > l {
				v = l
			}
			return vm.ToValue(v)
		}),
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if !typeOk(n) {
				js.throwDOMException("InvalidStateError", "selectionEnd is not applicable")
			}
			end := int(call.Argument(0).ToInteger())
			if end < 0 {
				end = 0
			}
			if l := len([]rune(js.inputValue(n))); end > l {
				end = l
			}
			start, _ := getSel(call, "__selStart")
			if start > end {
				start = end
			}
			call.This.ToObject(vm).Set("__selStart", vm.ToValue(start))
			call.This.ToObject(vm).Set("__selEnd", vm.ToValue(end))
			return goja.Undefined()
		}), goja.FLAG_TRUE, goja.FLAG_TRUE)
	proto.DefineAccessorProperty("selectionDirection",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if !typeOk(n) {
				return goja.Null()
			}
			v := call.This.ToObject(vm).Get("__selDir")
			if v == nil || goja.IsUndefined(v) {
				return vm.ToValue("none")
			}
			return v
		}),
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if !typeOk(n) {
				js.throwDOMException("InvalidStateError", "selectionDirection is not applicable")
			}
			dir := call.Argument(0).String()
			switch dir {
			case "forward", "backward", "none":
			default:
				dir = "none"
			}
			call.This.ToObject(vm).Set("__selDir", vm.ToValue(dir))
			return goja.Undefined()
		}), goja.FLAG_TRUE, goja.FLAG_TRUE)
	setSelRange := func(call goja.FunctionCall, start, end int, dir string) {
		n := js.unwrapNode(call.This)
		l := len([]rune(js.inputValue(n)))
		if start < 0 {
			start = 0
		}
		if end < 0 {
			end = 0
		}
		if start > l {
			start = l
		}
		if end > l {
			end = l
		}
		if start > end {
			start, end = end, start
		}
		this := call.This.ToObject(vm)
		this.Set("__selStart", vm.ToValue(start))
		this.Set("__selEnd", vm.ToValue(end))
		if dir != "" {
			this.Set("__selDir", vm.ToValue(dir))
		}
	}
	proto.Set("setSelectionRange", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if !typeOk(n) {
			js.throwDOMException("InvalidStateError", "setSelectionRange is not applicable")
		}
		start := int(call.Argument(0).ToInteger())
		end := int(call.Argument(1).ToInteger())
		dir := "none"
		if len(call.Arguments) > 2 && !goja.IsUndefined(call.Argument(2)) {
			dir = call.Argument(2).String()
			switch dir {
			case "forward", "backward":
			default:
				dir = "none"
			}
		}
		setSelRange(call, start, end, dir)
		return goja.Undefined()
	})
	proto.Set("select", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if n == nil {
			return goja.Undefined()
		}
		typ := inputType(n)
		selectable := inputTextSelectionApplicable(typ)
		if !selectable {
			switch typ {
			case "date", "time", "datetime-local", "number", "color", "file", "email":
				selectable = true
			}
		}
		if selectable {
			l := len([]rune(js.inputValue(n)))
			setSelRange(call, 0, l, "")
		}
		return goja.Undefined()
	})
	proto.Set("setRangeText", func(call goja.FunctionCall) goja.Value {
		n := js.unwrapNode(call.This)
		if !typeOk(n) {
			js.throwDOMException("InvalidStateError", "setRangeText is not applicable")
		}
		replacement := call.Argument(0).String()
		runes := []rune(js.inputValue(n))
		start, _ := getSel(call, "__selStart")
		end, _ := getSel(call, "__selEnd")
		if len(call.Arguments) > 1 && !goja.IsUndefined(call.Argument(1)) {
			start = int(call.Argument(1).ToInteger())
		}
		if len(call.Arguments) > 2 && !goja.IsUndefined(call.Argument(2)) {
			end = int(call.Argument(2).ToInteger())
		}
		if start < 0 {
			start = 0
		}
		if end < start {
			end = start
		}
		if start > len(runes) {
			start = len(runes)
		}
		if end > len(runes) {
			end = len(runes)
		}
		next := string(runes[:start]) + replacement + string(runes[end:])
		js.setInputValueIDL(n, call.This.ToObject(vm), sanitizeInputValueNode(n, next))
		insertedEnd := start + len([]rune(replacement))
		mode := "preserve"
		if len(call.Arguments) > 3 && !goja.IsUndefined(call.Argument(3)) {
			mode = call.Argument(3).String()
		}
		switch mode {
		case "select":
			setSelRange(call, start, insertedEnd, "none")
		case "start":
			setSelRange(call, start, start, "none")
		case "end":
			setSelRange(call, insertedEnd, insertedEnd, "none")
		}
		return goja.Undefined()
	})
}

// inputValue returns the current (dirty) value of an input element.
func (js *JS) inputValue(n *nodes.Node) string {
	if n == nil {
		return ""
	}
	if js.inputValues != nil {
		if v, ok := js.inputValues[n]; ok {
			return v
		}
	}
	tag := strings.ToLower(n.Data())
	if tag == "textarea" {
		return normalizeTextareaValue(textareaText(n))
	}
	typ := inputType(n)
	if typ == "file" {
		return ""
	}
	if n.HasAttr("value") {
		return sanitizeInputValueNode(n, n.Attr("value"))
	}
	switch typ {
	case "checkbox", "radio":
		return "on"
	case "range":
		min, max, _, _ := inputValueBounds(n, typ)
		return formatRangeValue(n, min+(max-min)/2)
	case "color":
		return "#000000"
	}
	return ""
}

// setInputValue sets the current value without touching the content attribute.
func (js *JS) setInputValue(n *nodes.Node, val string) {
	if n == nil {
		return
	}
	if js.inputValues == nil {
		js.inputValues = make(map[*nodes.Node]string)
	}
	if strings.EqualFold(n.Data(), "textarea") {
		js.inputValues[n] = normalizeTextareaValue(val)
	} else {
		js.inputValues[n] = sanitizeInputValueNode(n, val)
	}
	js.stylesDirty = true
}

// resetInputValue restores the default value from the content attribute.
func (js *JS) resetInputValue(n *nodes.Node) {
	if js.inputValues != nil {
		delete(js.inputValues, n)
	}
}

// formatTimeUnits renders seconds-since-midnight as a time input value.
func formatTimeUnits(units float64) string {
	units = math.Mod(units, 86400)
	if units < 0 {
		units += 86400
	}
	secs := math.Floor(units)
	ms := int(math.Round((units - secs) * 1000))
	if ms == 1000 {
		secs++
		ms = 0
	}
	h := int(secs) / 3600
	m := (int(secs) % 3600) / 60
	s := int(secs) % 60
	return formatTimeParts(h, m, s, ms)
}

// applyInputTypeChange runs the value reset/sanitization steps when an input's
// type changes.
func (js *JS) applyInputTypeChange(n *nodes.Node) {
	if n == nil {
		return
	}
	typ := inputType(n)
	switch typ {
	case "file":
		delete(js.inputValues, n)
	case "checkbox", "radio":
		if cur, ok := js.inputValues[n]; ok && cur == "" {
			delete(js.inputValues, n)
		}
		if typ == "radio" && js.inputChecked(n) {
			js.setInputChecked(n, true)
		}
	default:
		if cur, ok := js.inputValues[n]; ok {
			js.setInputValue(n, cur)
		}
	}
}

// resetForm restores form controls to their default values and checkedness.
func (js *JS) resetForm(form *nodes.Node) {
	if form == nil {
		return
	}
	root := form
	for root.ParentNode() != nil {
		root = root.ParentNode()
	}
	root.Traverse(func(_ int, c *nodes.Node) {
		if c == form || c.Type() != html.ElementNode {
			return
		}
		if js.formOwner(c) != form {
			return
		}
		switch strings.ToLower(c.Data()) {
		case "input":
			js.resetInputValue(c)
			typ := inputType(c)
			if typ == "checkbox" || typ == "radio" {
				if js.checkedValues != nil {
					delete(js.checkedValues, c)
				}
			}
		case "textarea":
			js.resetInputValue(c)
		}
	})
}

// labelsFor returns the labels associated with a labelable element.
func (js *JS) labelsFor(n *nodes.Node) goja.Value {
	var labels []*nodes.Node
	if n == nil {
		return js.wrapNodeList(nil)
	}
	if id := n.Attr("id"); id != "" {
		if doc := n.OwnerDocument(); doc != nil {
			doc.Traverse(func(_ int, c *nodes.Node) {
				if c.Type() == html.ElementNode && strings.EqualFold(c.Data(), "label") && c.Attr("for") == id {
					labels = append(labels, c)
				}
			})
		}
	}
	for p := n.ParentNode(); p != nil; p = p.ParentNode() {
		if p.Type() == html.ElementNode && strings.EqualFold(p.Data(), "label") {
			labels = append(labels, p)
		}
	}
	return js.wrapNodeList(labels)
}

// copyCloneState copies per-element dirty state into a clone.
func (js *JS) copyCloneState(old, clone *nodes.Node) {
	if old == nil || clone == nil {
		return
	}
	copyInputState := func(o, c *nodes.Node) {
		if js.inputValues != nil {
			if v, ok := js.inputValues[o]; ok {
				if js.inputValues == nil {
					js.inputValues = make(map[*nodes.Node]string)
				}
				js.inputValues[c] = v
			}
		}
		if js.checkedValues != nil {
			if v, ok := js.checkedValues[o]; ok {
				if js.checkedValues == nil {
					js.checkedValues = make(map[*nodes.Node]bool)
				}
				js.checkedValues[c] = v
			}
		}
		if js.indeterminateValues != nil {
			if v, ok := js.indeterminateValues[o]; ok {
				if js.indeterminateValues == nil {
					js.indeterminateValues = make(map[*nodes.Node]bool)
				}
				js.indeterminateValues[c] = v
			}
		}
	}
	copyInputState(old, clone)
	for i := 0; i < len(old.Children) && i < len(clone.Children); i++ {
		js.copyCloneState(old.Children[i], clone.Children[i])
	}
}

// inputChecked returns the current checkedness of a checkbox or radio.
func (js *JS) inputChecked(n *nodes.Node) bool {
	if n == nil {
		return false
	}
	if js.checkedValues != nil {
		if v, ok := js.checkedValues[n]; ok {
			return v
		}
	}
	return n.HasAttr("checked")
}

// setInputChecked sets the current checkedness without touching the content
// attribute (which remains the default checkedness).
func (js *JS) setInputChecked(n *nodes.Node, checked bool) {
	if n == nil {
		return
	}
	if js.checkedValues == nil {
		js.checkedValues = make(map[*nodes.Node]bool)
	}
	js.checkedValues[n] = checked
	js.stylesDirty = true
	if !checked || !strings.EqualFold(inputType(n), "radio") {
		return
	}
	name := n.Attr("name")
	if name == "" {
		return
	}
	form := js.formOwner(n)
	root := n
	for root.ParentNode() != nil {
		root = root.ParentNode()
	}
	var uncheck func(*nodes.Node)
	uncheck = func(cur *nodes.Node) {
		if cur.Type() == html.ElementNode && strings.EqualFold(cur.Data(), "input") && cur != n &&
			strings.EqualFold(inputType(cur), "radio") && cur.Attr("name") == name && js.formOwner(cur) == form {
			if js.inputChecked(cur) {
				js.checkedValues[cur] = false
			}
		}
		for _, c := range cur.Children {
			uncheck(c)
		}
	}
	uncheck(root)
}

// fixRadioGroups enforces radio-group exclusivity for checked radios in a
// newly inserted subtree. Disconnected trees without a form owner keep the
// checkedness of all their radios.
func (js *JS) fixRadioGroups(root *nodes.Node) {
	if root == nil {
		return
	}
	var walk func(*nodes.Node)
	walk = func(n *nodes.Node) {
		if n == nil {
			return
		}
		if n.Type() == html.ElementNode && strings.EqualFold(n.Data(), "input") &&
			strings.EqualFold(inputType(n), "radio") && js.inputChecked(n) && js.formOwner(n) != nil {
			js.setInputChecked(n, true)
		}
		for _, c := range n.Children {
			walk(c)
		}
	}
	walk(root)
}

// requestFormReset fires a cancelable reset event and resets the form when it
// is not canceled.
func (js *JS) requestFormReset(form *nodes.Node) {
	if form == nil {
		return
	}
	vm := js.Runtime
	ctor, ok := goja.AssertConstructor(vm.Get("Event"))
	if !ok {
		js.resetForm(form)
		return
	}
	ev, err := ctor(nil, vm.ToValue("reset"), vm.ToValue(map[string]any{"bubbles": true, "cancelable": true}))
	if err != nil || ev == nil {
		js.resetForm(form)
		return
	}
	res := js.dispatchEventJS(goja.FunctionCall{This: js.wrapNode(form), Arguments: []goja.Value{ev}})
	if res != nil && !goja.IsUndefined(res) && !res.ToBoolean() {
		return
	}
	js.resetForm(form)
}

// textareaText returns the text content of child text nodes, excluding
// comments and element markup, as used by textarea defaultValue/value.
func textareaText(n *nodes.Node) string {
	if n == nil {
		return ""
	}
	var b strings.Builder
	for _, c := range n.Children {
		switch c.Type() {
		case html.TextNode, html.NodeType(12):
			b.WriteString(c.Data())
		}
	}
	return b.String()
}

func normalizeTextareaValue(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	return strings.ReplaceAll(s, "\r", "\n")
}
