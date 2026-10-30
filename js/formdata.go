package js

import (
	"bytes"
	"fmt"
	"io"
	"math"
	"mime/multipart"
	"net/textproto"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/dop251/goja"
	"github.com/psilva261/mycel/nodes"
	"github.com/psilva261/mycel/style"
	"golang.org/x/net/html"
)

type formDataEntry struct {
	name     string
	value    interface{}
	filename string
}

func (js *JS) initFormData(createProto func(string, *goja.Object) *goja.Object) {
	vm := js.Runtime
	fdProto := createProto("FormData", nil)
	formDataEventProto := createProto("FormDataEvent", js.protos["Event"])

	makeEntry := func(name string, value goja.Value, filenameArg goja.Value, hasFilename bool) formDataEntry {
		if obj, ok := value.(*goja.Object); ok && isBlob(obj) {
			filename := ""
			if hasFilename && !goja.IsUndefined(filenameArg) && !goja.IsNull(filenameArg) {
				filename = filenameArg.String()
			} else if isFile(obj) {
				filename = fileName(obj)
			} else {
				filename = "blob"
			}
			return formDataEntry{name: name, value: obj, filename: filename}
		}
		if hasFilename {
			panic(vm.NewTypeError("FormData value must be a Blob when filename is provided"))
		}
		return formDataEntry{name: name, value: value.String()}
	}

	fdProto.Set("append", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		name := call.Argument(0).String()
		entries := getFormDataEntries(this)
		entries = append(entries, makeEntry(name, call.Argument(1), call.Argument(2), len(call.Arguments) > 2))
		setFormDataEntries(this, entries)
		return goja.Undefined()
	})

	fdProto.Set("delete", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		name := call.Argument(0).String()
		entries := getFormDataEntries(this)
		newEntries := make([]formDataEntry, 0, len(entries))
		for _, e := range entries {
			if e.name != name {
				newEntries = append(newEntries, e)
			}
		}
		setFormDataEntries(this, newEntries)
		return goja.Undefined()
	})

	fdProto.Set("get", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		name := call.Argument(0).String()
		for _, e := range getFormDataEntries(this) {
			if e.name == name {
				return formDataValue(vm, e)
			}
		}
		return goja.Null()
	})

	fdProto.Set("getAll", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		name := call.Argument(0).String()
		values := make([]interface{}, 0)
		for _, e := range getFormDataEntries(this) {
			if e.name == name {
				values = append(values, e.value)
			}
		}
		return vm.ToValue(values)
	})

	fdProto.Set("has", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		name := call.Argument(0).String()
		for _, e := range getFormDataEntries(this) {
			if e.name == name {
				return vm.ToValue(true)
			}
		}
		return vm.ToValue(false)
	})

	fdProto.Set("set", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		name := call.Argument(0).String()
		next := makeEntry(name, call.Argument(1), call.Argument(2), len(call.Arguments) > 2)
		entries := getFormDataEntries(this)
		out := make([]formDataEntry, 0, len(entries)+1)
		inserted := false
		for _, e := range entries {
			if e.name != name {
				out = append(out, e)
				continue
			}
			if !inserted {
				out = append(out, next)
				inserted = true
			}
		}
		if !inserted {
			out = append(out, next)
		}
		setFormDataEntries(this, out)
		return goja.Undefined()
	})

	fdProto.Set("forEach", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		callback, ok := goja.AssertFunction(call.Argument(0))
		if !ok {
			panic(vm.NewTypeError("forEach callback is not a function"))
		}
		thisArg := call.Argument(1)
		for _, e := range getFormDataEntries(this) {
			callback(thisArg, formDataValue(vm, e), vm.ToValue(e.name), this)
		}
		return goja.Undefined()
	})

	symIterator, _ := vm.Get("Symbol").ToObject(vm).Get("iterator").(*goja.Symbol)
	makeIterator := func(this *goja.Object, kind string) goja.Value {
		entries := append([]formDataEntry(nil), getFormDataEntries(this)...)
		idx := 0
		iter := vm.NewObject()
		iter.Set("next", func(call goja.FunctionCall) goja.Value {
			res := vm.NewObject()
			if idx >= len(entries) {
				res.Set("value", goja.Undefined())
				res.Set("done", true)
				return res
			}
			e := entries[idx]
			idx++
			switch kind {
			case "keys":
				res.Set("value", e.name)
			case "values":
				res.Set("value", formDataValue(vm, e))
			default:
				res.Set("value", vm.NewArray(vm.ToValue(e.name), formDataValue(vm, e)))
			}
			res.Set("done", false)
			return res
		})
		if symIterator != nil {
			iter.SetSymbol(symIterator, func(call goja.FunctionCall) goja.Value {
				return iter
			})
		}
		return iter
	}

	fdProto.Set("entries", func(call goja.FunctionCall) goja.Value {
		return makeIterator(call.This.ToObject(vm), "entries")
	})
	fdProto.Set("keys", func(call goja.FunctionCall) goja.Value {
		return makeIterator(call.This.ToObject(vm), "keys")
	})
	fdProto.Set("values", func(call goja.FunctionCall) goja.Value {
		return makeIterator(call.This.ToObject(vm), "values")
	})
	if symIterator != nil {
		fdProto.SetSymbol(symIterator, fdProto.Get("entries"))
	}

	fdCtor := vm.ToValue(func(call goja.ConstructorCall) *goja.Object {
		obj := call.This
		obj.SetPrototype(fdProto)
		setFormDataEntries(obj, []formDataEntry{})

		formArg := call.Argument(0)
		if formArg == nil || goja.IsUndefined(formArg) || goja.IsNull(formArg) {
			return obj
		}

		form := js.unwrapNode(formArg)
		if form == nil || form.Type() != html.ElementNode || strings.ToLower(form.Data()) != "form" {
			panic(vm.NewTypeError("FormData constructor requires an HTMLFormElement"))
		}

		formObj := js.wrapNode(form).ToObject(vm)
		if constructing := formObj.Get("__formDataConstructing"); constructing != nil && constructing.ToBoolean() {
			js.throwDOMException("InvalidStateError", "FormData is already being constructed for this form")
		}

		var submitter *nodes.Node
		submitterArg := call.Argument(1)
		if submitterArg != nil && !goja.IsUndefined(submitterArg) && !goja.IsNull(submitterArg) {
			submitter = js.unwrapNode(submitterArg)
			if submitter == nil || !isSubmitButton(submitter) {
				panic(vm.NewTypeError("submitter must be a submit button"))
			}
			if js.formOwner(submitter) != form {
				js.throwDOMException("NotFoundError", "submitter is not owned by this form")
			}
		}

		entries := js.constructFormDataSet(form, submitter)
		setFormDataEntries(obj, js.dispatchFormDataEvent(form, entries))
		return obj
	}).ToObject(vm)
	fdCtor.Set("prototype", fdProto)
	fdProto.Set("constructor", fdCtor)
	vm.Set("FormData", fdCtor)

	formDataEventCtor := vm.ToValue(func(call goja.ConstructorCall) *goja.Object {
		obj := call.This
		obj.SetPrototype(formDataEventProto)
		obj.Set("_type", call.Argument(0).String())
		obj.Set("_bubbles", false)
		obj.Set("_cancelable", false)
		obj.Set("_defaultPrevented", false)
		obj.Set("_isTrusted", false)
		obj.Set("_eventPhase", 0)
		obj.Set("_target", goja.Null())
		obj.Set("_currentTarget", goja.Null())
		if len(call.Arguments) > 1 && !goja.IsUndefined(call.Argument(1)) && !goja.IsNull(call.Argument(1)) {
			dict := call.Argument(1).ToObject(vm)
			if fd := dict.Get("formData"); fd != nil && !goja.IsUndefined(fd) && !goja.IsNull(fd) {
				obj.Set("formData", fd)
			}
		}
		return obj
	}).ToObject(vm)
	formDataEventCtor.Set("prototype", formDataEventProto)
	formDataEventProto.Set("constructor", formDataEventCtor)
	vm.Set("FormDataEvent", formDataEventCtor)
}

func (js *JS) newFormDataObject(entries []formDataEntry) *goja.Object {
	obj := js.Runtime.NewObject()
	obj.SetPrototype(js.protos["FormData"])
	setFormDataEntries(obj, append([]formDataEntry(nil), entries...))
	return obj
}

func (js *JS) dispatchFormDataEvent(form *nodes.Node, entries []formDataEntry) []formDataEntry {
	vm := js.Runtime
	formObj := js.wrapNode(form).ToObject(vm)
	if constructing := formObj.Get("__formDataConstructing"); constructing != nil && constructing.ToBoolean() {
		js.throwDOMException("InvalidStateError", "FormData is already being constructed for this form")
	}
	eventFD := js.newFormDataObject(entries)
	formObj.Set("__formDataConstructing", true)
	event := vm.NewObject()
	event.SetPrototype(js.protos["FormDataEvent"])
	event.Set("_type", "formdata")
	event.Set("_bubbles", false)
	event.Set("_cancelable", false)
	event.Set("_defaultPrevented", false)
	event.Set("_isTrusted", true)
	event.Set("_eventPhase", 0)
	event.Set("_target", goja.Null())
	event.Set("_currentTarget", goja.Null())
	event.Set("_isDispatching", false)
	event.Set("formData", eventFD)
	js.dispatchEventJS(goja.FunctionCall{This: formObj, Arguments: []goja.Value{event}})
	formObj.Set("__formDataConstructing", false)
	return append([]formDataEntry(nil), getFormDataEntries(eventFD)...)
}

func formDataValue(vm *goja.Runtime, e formDataEntry) goja.Value {
	switch v := e.value.(type) {
	case *goja.Object:
		return v
	case goja.Value:
		return v
	default:
		return vm.ToValue(v)
	}
}

func getFormDataEntries(obj *goja.Object) []formDataEntry {
	if obj == nil {
		return nil
	}
	val := obj.Get("__formDataEntries")
	if val == nil || goja.IsUndefined(val) || goja.IsNull(val) {
		return nil
	}
	entries, ok := val.Export().([]formDataEntry)
	if !ok {
		return nil
	}
	return entries
}

func setFormDataEntries(obj *goja.Object, entries []formDataEntry) {
	obj.Set("__formDataEntries", entries)
}

func isBlob(obj *goja.Object) bool {
	if obj == nil {
		return false
	}
	v := obj.Get("__isBlob")
	return v != nil && !goja.IsUndefined(v) && !goja.IsNull(v) && v.ToBoolean()
}

func isFile(obj *goja.Object) bool {
	if obj == nil {
		return false
	}
	v := obj.Get("__isFile")
	return v != nil && !goja.IsUndefined(v) && !goja.IsNull(v) && v.ToBoolean()
}

func fileName(obj *goja.Object) string {
	if obj == nil {
		return ""
	}
	if v := obj.Get("__fileName"); v != nil && !goja.IsUndefined(v) && !goja.IsNull(v) {
		return v.String()
	}
	return ""
}

func multipartFormDataToReader(entries []formDataEntry) (io.Reader, string, error) {
	body := &bytes.Buffer{}
	writer := multipart.NewWriter(body)

	for _, entry := range entries {
		if obj, ok := entry.value.(*goja.Object); ok && isBlob(obj) {
			filename := entry.filename
			if filename == "" && isFile(obj) {
				filename = fileName(obj)
			}
			if filename == "" {
				filename = "blob"
			}
			contentType := blobType(obj)
			if contentType == "" {
				contentType = "application/octet-stream"
			}
			header := textproto.MIMEHeader{}
			header.Set("Content-Disposition", multipart.FileContentDisposition(entry.name, filename))
			header.Set("Content-Type", contentType)
			part, err := writer.CreatePart(header)
			if err != nil {
				return nil, "", err
			}
			if _, err := part.Write(blobBytes(obj)); err != nil {
				return nil, "", err
			}
			continue
		}
		if err := writer.WriteField(entry.name, stringifyFormDataEntry(entry)); err != nil {
			return nil, "", err
		}
	}

	if err := writer.Close(); err != nil {
		return nil, "", err
	}
	return bytes.NewReader(body.Bytes()), writer.FormDataContentType(), nil
}

func formDataUploadSummary(entries []formDataEntry) string {
	type row struct {
		key string
		val string
	}
	var textRows []row
	var fileRows []row
	for _, entry := range entries {
		if obj, ok := entry.value.(*goja.Object); ok && isBlob(obj) {
			filename := entry.filename
			if filename == "" && isFile(obj) {
				filename = fileName(obj)
			}
			if filename == "" {
				filename = "blob"
			}
			contentType := blobType(obj)
			if contentType == "" {
				contentType = "application/octet-stream"
			}
			fileRows = append(fileRows, row{entry.name, filename + ":" + contentType + ":" + strconv.Itoa(len(blobBytes(obj)))})
		} else {
			textRows = append(textRows, row{entry.name, stringifyFormDataEntry(entry)})
		}
	}
	sort.SliceStable(textRows, func(i, j int) bool { return textRows[i].key < textRows[j].key })
	sort.SliceStable(fileRows, func(i, j int) bool { return fileRows[i].key < fileRows[j].key })
	var sb strings.Builder
	for _, r := range textRows {
		sb.WriteString(r.key)
		sb.WriteByte('=')
		sb.WriteString(r.val)
		sb.WriteByte(',')
	}
	sb.WriteByte('\n')
	for _, r := range fileRows {
		sb.WriteString(r.key)
		sb.WriteByte('=')
		sb.WriteString(r.val)
		sb.WriteByte(',')
	}
	return sb.String()
}

func stringifyFormDataEntry(entry formDataEntry) string {
	switch v := entry.value.(type) {
	case string:
		return v
	case goja.Value:
		return v.String()
	default:
		return ""
	}
}

func (js *JS) constructFormDataSet(form, submitter *nodes.Node) []formDataEntry {
	var entries []formDataEntry
	root := form.OwnerDocument()
	if root == nil {
		root = form
		for root.ParentNode() != nil {
			root = root.ParentNode()
		}
	}
	root.Traverse(func(_ int, n *nodes.Node) {
		if n == nil || n.Type() != html.ElementNode || js.formOwner(n) != form {
			return
		}
		if hasAncestorTag(n, "datalist") || js.isDisabledFocusableElement(n) {
			return
		}
		name := n.Attr("name")
		tag := strings.ToLower(n.Data())
		switch tag {
		case "button":
			if n != submitter {
				return
			}
			if name != "" {
				entries = append(entries, formDataEntry{name: normalizeFormString(name), value: js.formControlValue(n)})
			}
		case "input":
			inputType := inputType(n)
			if isSubmitInputType(inputType) {
				if n != submitter {
					return
				}
				entries = append(entries, js.imageOrSubmitEntries(n, name)...)
				return
			}
			if name == "" {
				return
			}
			switch inputType {
			case "checkbox", "radio":
				if !js.inputChecked(n) {
					return
				}
				value := js.formControlValue(n)
				if value == "" {
					value = "on"
				}
				entries = append(entries, formDataEntry{name: normalizeFormString(name), value: value})
			case "file":
				entries = append(entries, formDataEntry{
					name:     normalizeFormString(name),
					value:    js.newFileObject(nil, "", "application/octet-stream").ToObject(js.Runtime),
					filename: "",
				})
			default:
				entries = append(entries, formDataEntry{name: normalizeFormString(name), value: normalizeInputValue(js.formControlValue(n))})
				if dirname := n.Attr("dirname"); dirname != "" {
					entries = append(entries, formDataEntry{name: normalizeFormString(dirname), value: "ltr"})
				}
			}
		case "select":
			if name == "" {
				return
			}
			entries = append(entries, selectFormEntries(n, normalizeFormString(name))...)
		case "textarea":
			if name == "" {
				return
			}
			entries = append(entries, formDataEntry{name: normalizeFormString(name), value: n.InnerText()})
			if dirname := n.Attr("dirname"); dirname != "" {
				entries = append(entries, formDataEntry{name: normalizeFormString(dirname), value: "ltr"})
			}
		}
	})
	return entries
}

func (js *JS) formOwner(n *nodes.Node) *nodes.Node {
	if n == nil {
		return nil
	}
	if n.HasAttr("form") {
		id := n.Attr("form")
		if id == "" {
			return nil
		}
		if doc := n.OwnerDocument(); doc != nil {
			if owner := js.findByID(doc, id); owner != nil && owner.Type() == html.ElementNode && strings.ToLower(owner.Data()) == "form" {
				return owner
			}
		}
		return nil
	}
	return n.Ancestor("form")
}

func isSubmitButton(n *nodes.Node) bool {
	if n == nil || n.Type() != html.ElementNode {
		return false
	}
	switch strings.ToLower(n.Data()) {
	case "button":
		return buttonEffectiveType(n) == "submit"
	case "input":
		t := inputType(n)
		return t == "submit" || t == "image"
	default:
		return false
	}
}

func isSubmitInputType(t string) bool {
	return t == "submit" || t == "image" || t == "button" || t == "reset"
}

func (js *JS) imageOrSubmitEntries(n *nodes.Node, name string) []formDataEntry {
	t := inputType(n)
	if t == "image" {
		prefix := normalizeFormString(name)
		if prefix != "" {
			return []formDataEntry{
				{name: prefix + ".x", value: "0"},
				{name: prefix + ".y", value: "0"},
			}
		}
		return []formDataEntry{{name: "x", value: "0"}, {name: "y", value: "0"}}
	}
	if name == "" {
		return nil
	}
	return []formDataEntry{{name: normalizeFormString(name), value: js.formControlValue(n)}}
}

func inputType(n *nodes.Node) string {
	t := strings.ToLower(strings.TrimSpace(n.Attr("type")))
	if t == "" {
		return "text"
	}
	return t
}

func (js *JS) formControlValue(n *nodes.Node) string {
	return js.inputValue(n)
}

func selectFormEntries(selectNode *nodes.Node, name string) []formDataEntry {
	multiple := selectNode.HasAttr("multiple")
	var selected []formDataEntry
	hasSelected := false
	var firstEnabled *nodes.Node
	for _, opt := range optionDescendants(selectNode) {
		if isOptionDisabled(opt) {
			continue
		}
		if firstEnabled == nil {
			firstEnabled = opt
		}
		if opt.HasAttr("selected") {
			hasSelected = true
			selected = append(selected, formDataEntry{name: name, value: optionValue(opt)})
		}
	}
	if multiple {
		return selected
	}
	if len(selected) > 0 {
		return selected[:1]
	}
	if !hasSelected && firstEnabled != nil {
		return []formDataEntry{{name: name, value: optionValue(firstEnabled)}}
	}
	return nil
}

func optionDescendants(n *nodes.Node) []*nodes.Node {
	var out []*nodes.Node
	n.Traverse(func(_ int, c *nodes.Node) {
		if c != n && c.Type() == html.ElementNode && strings.ToLower(c.Data()) == "option" {
			out = append(out, c)
		}
	})
	return out
}

func isOptionDisabled(opt *nodes.Node) bool {
	if opt.HasAttr("disabled") {
		return true
	}
	for p := opt.ParentNode(); p != nil && p.Type() == html.ElementNode; p = p.ParentNode() {
		tag := strings.ToLower(p.Data())
		if (tag == "optgroup" || tag == "select") && p.HasAttr("disabled") {
			return true
		}
		if tag != "option" && tag != "optgroup" {
			break
		}
	}
	return false
}

func optionValue(opt *nodes.Node) string {
	if opt.HasAttr("value") {
		return opt.Attr("value")
	}
	return opt.InnerText()
}

func hasAncestorTag(n *nodes.Node, tag string) bool {
	for p := n.ParentNode(); p != nil; p = p.ParentNode() {
		if p.Type() == html.ElementNode && strings.EqualFold(p.Data(), tag) {
			return true
		}
	}
	return false
}

func normalizeInputValue(s string) string {
	return strings.Map(func(r rune) rune {
		if r == '\r' || r == '\n' {
			return -1
		}
		return r
	}, s)
}

func inputValueSanitizesNewlines(t string) bool {
	switch t {
	case "text", "search", "url", "tel", "email", "password":
		return true
	default:
		return false
	}
}

func normalizeFormString(s string) string {
	return strings.ToValidUTF8(s, "\ufffd")
}

// sanitizeInputValue applies the HTML input value sanitization algorithm for
// the effective input type.
func sanitizeInputValue(val, typ string) string {
	switch typ {
	case "hidden", "submit", "reset", "button", "image":
		return val
	case "text", "search", "tel", "password":
		return normalizeInputValue(val)
	case "url", "email":
		return strings.Trim(normalizeInputValue(val), " \t\r\n\f")
	case "number":
		return sanitizeNumberValue(val)
	case "range":
		v := strings.Trim(val, " \t\r\n\f")
		f, err := strconv.ParseFloat(v, 64)
		if v == "" || err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
			return ""
		}
		return v
	case "date":
		return sanitizeDateValue(val)
	case "month":
		return sanitizeMonthValue(val)
	case "week":
		return sanitizeWeekValue(val)
	case "time":
		return sanitizeTimeValue(val)
	case "datetime-local":
		return sanitizeDatetimeLocalValue(val)
	case "color":
		if v, ok := parseInputColor(val); ok {
			return v
		}
		return "#000000"
	}
	return val
}

// sanitizeInputValueNode applies value sanitization including node-dependent
// state such as the range element's min/max defaults.
func sanitizeInputValueNode(n *nodes.Node, val string) string {
	if n == nil {
		return val
	}
	typ := inputType(n)
	if typ == "email" && n.HasAttr("multiple") {
		v := sanitizeInputValue(val, typ)
		parts := strings.Split(v, ",")
		for i := range parts {
			parts[i] = strings.Trim(parts[i], " \t\r\n\f")
		}
		return strings.Join(parts, ",")
	}
	if typ != "range" {
		return sanitizeInputValue(val, typ)
	}
	min, max, _, _ := inputValueBounds(n, typ)
	def := min + (max-min)/2
	f, err := strconv.ParseFloat(val, 64)
	if val == "" || !reInputNumber.MatchString(val) || err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
		f = def
	}
	return formatRangeValue(n, f)
}

// formatRangeValue clamps and snaps a range value to its allowed step.
func formatRangeValue(n *nodes.Node, f float64) string {
	min, max, _, _ := inputValueBounds(n, "range")
	if max < min {
		return trimFloatString(strconv.FormatFloat(min, 'f', 10, 64))
	}
	step := 1.0
	if st := strings.TrimSpace(n.Attr("step")); st != "" {
		if v, err := strconv.ParseFloat(st, 64); err == nil && v > 0 {
			step = v
		}
	}
	if f < min {
		f = min
	}
	if f > max {
		f = max
	}
	f = min + math.Round((f-min)/step)*step
	if f < min {
		f = min
	}
	if f > max {
		f = max
	}
	return trimFloatString(strconv.FormatFloat(f, 'f', 10, 64))
}

// trimFloatString removes trailing zeros from a fixed-point decimal string.
func trimFloatString(s string) string {
	if strings.Contains(s, ".") {
		s = strings.TrimRight(s, "0")
		s = strings.TrimRight(s, ".")
	}
	if s == "-0" {
		return "0"
	}
	return s
}

var (
	reInputDate     = regexp.MustCompile(`^(\d{4,})-(\d{2})-(\d{2})$`)
	reInputMonth    = regexp.MustCompile(`^(\d{4,})-(\d{2})$`)
	reInputWeek     = regexp.MustCompile(`^(\d{4,})-W(\d{2})$`)
	reInputTime     = regexp.MustCompile(`^(\d{2}):(\d{2})(?::(\d{2})(?:\.(\d{1,3}))?)?$`)
	reInputDateTime = regexp.MustCompile(`^(\d{4,})-(\d{2})-(\d{2})[T ](\d{2}):(\d{2})(?::(\d{2})(?:\.(\d{1,3}))?)?$`)
	reInputNumber   = regexp.MustCompile(`^-?(?:\d+(?:\.\d+)?|\.\d+)(?:[eE][+-]?\d+)?$`)
)

func sanitizeNumberValue(val string) string {
	if val == "" || !reInputNumber.MatchString(val) {
		return ""
	}
	if f, err := strconv.ParseFloat(val, 64); err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
		return ""
	}
	return val
}

func parseDateParts(v string) (year, month, day int, ok bool) {
	m := reInputDate.FindStringSubmatch(strings.TrimSpace(v))
	if m == nil {
		return 0, 0, 0, false
	}
	fmt.Sscanf(m[1], "%d", &year)
	fmt.Sscanf(m[2], "%d", &month)
	fmt.Sscanf(m[3], "%d", &day)
	if year < 1 || month < 1 || month > 12 || day < 1 {
		return 0, 0, 0, false
	}
	t := time.Date(year, time.Month(month), day, 0, 0, 0, 0, time.UTC)
	if t.Year() != year || int(t.Month()) != month || t.Day() != day {
		return 0, 0, 0, false
	}
	return year, month, day, true
}

func sanitizeDateValue(val string) string {
	y, m, d, ok := parseDateParts(val)
	if !ok {
		return ""
	}
	return fmt.Sprintf("%04d-%02d-%02d", y, m, d)
}

func sanitizeMonthValue(val string) string {
	m := reInputMonth.FindStringSubmatch(strings.TrimSpace(val))
	if m == nil {
		return ""
	}
	var year, month int
	fmt.Sscanf(m[1], "%d", &year)
	fmt.Sscanf(m[2], "%d", &month)
	if year < 1 || month < 1 || month > 12 {
		return ""
	}
	return fmt.Sprintf("%04d-%02d", year, month)
}

func weeksInISOYear(year int) int {
	_, week := time.Date(year, 12, 28, 0, 0, 0, 0, time.UTC).ISOWeek()
	return week
}

func sanitizeWeekValue(val string) string {
	m := reInputWeek.FindStringSubmatch(strings.TrimSpace(val))
	if m == nil {
		return ""
	}
	var year, week int
	fmt.Sscanf(m[1], "%d", &year)
	fmt.Sscanf(m[2], "%d", &week)
	if year < 1 || week < 1 || week > weeksInISOYear(year) {
		return ""
	}
	return fmt.Sprintf("%04d-W%02d", year, week)
}

func parseTimeParts(h, m, s, frac string) (hour, min, sec, ms int, ok bool) {
	fmt.Sscanf(h, "%d", &hour)
	fmt.Sscanf(m, "%d", &min)
	if s != "" {
		fmt.Sscanf(s, "%d", &sec)
	}
	if frac != "" {
		f := frac
		for len(f) < 3 {
			f += "0"
		}
		fmt.Sscanf(f, "%d", &ms)
	}
	if hour > 23 || min > 59 || sec > 59 {
		return 0, 0, 0, 0, false
	}
	return hour, min, sec, ms, true
}

func formatTimeParts(hour, min, sec, ms int) string {
	switch {
	case ms != 0:
		frac := strings.TrimRight(fmt.Sprintf("%03d", ms), "0")
		return fmt.Sprintf("%02d:%02d:%02d.%s", hour, min, sec, frac)
	case sec != 0:
		return fmt.Sprintf("%02d:%02d:%02d", hour, min, sec)
	}
	return fmt.Sprintf("%02d:%02d", hour, min)
}

func sanitizeTimeValue(val string) string {
	m := reInputTime.FindStringSubmatch(val)
	if m == nil {
		return ""
	}
	if _, _, _, _, ok := parseTimeParts(m[1], m[2], m[3], m[4]); !ok {
		return ""
	}
	return val
}

func sanitizeDatetimeLocalValue(val string) string {
	m := reInputDateTime.FindStringSubmatch(strings.TrimSpace(val))
	if m == nil {
		return ""
	}
	year, month, day, ok := parseDateParts(m[1] + "-" + m[2] + "-" + m[3])
	if !ok {
		return ""
	}
	h, mi, sec, ms, ok := parseTimeParts(m[4], m[5], m[6], m[7])
	if !ok {
		return ""
	}
	return fmt.Sprintf("%04d-%02d-%02dT%s", year, month, day, formatTimeParts(h, mi, sec, ms))
}

// parseInputColor parses the CSS color syntaxes accepted by input[type=color].
func parseInputColor(val string) (string, bool) {
	v := strings.ToLower(strings.TrimSpace(val))
	if c, ok := cssSystemColor(v); ok {
		return c, true
	}
	if strings.HasPrefix(v, "color(") && strings.HasSuffix(v, ")") {
		fields := strings.Fields(strings.TrimSuffix(strings.TrimPrefix(v, "color("), ")"))
		if len(fields) >= 4 && fields[0] == "display-p3" {
			r, e1 := strconv.ParseFloat(fields[1], 64)
			g, e2 := strconv.ParseFloat(fields[2], 64)
			b, e3 := strconv.ParseFloat(fields[3], 64)
			if e1 == nil && e2 == nil && e3 == nil {
				lr, lg, lb := srgbDecode(r), srgbDecode(g), srgbDecode(b)
				sr := 1.2249401*lr - 0.2249404*lg
				sg := -0.0420569*lr + 1.0420571*lg
				sb := -0.0196376*lr - 0.0786361*lg + 1.0982735*lb
				rr := colorByte(srgbEncode(sr))
				gg := colorByte(srgbEncode(sg))
				bb := colorByte(srgbEncode(sb))
				return fmt.Sprintf("#%02x%02x%02x", rr, gg, bb), true
			}
		}
		return "", false
	}
	if strings.HasPrefix(v, "hsl") {
		v = strings.ReplaceAll(v, "deg", "")
	}
	if c, ok := style.ColorHex(nil, v); ok {
		return fmt.Sprintf("#%06x", uint32(c)>>8), true
	}
	return "", false
}

func srgbDecode(c float64) float64 {
	if c <= 0.04045 {
		return c / 12.92
	}
	return math.Pow((c+0.055)/1.055, 2.4)
}

func srgbEncode(c float64) float64 {
	if c <= 0.0031308 {
		return 12.92 * c
	}
	return 1.055*math.Pow(c, 1.0/2.4) - 0.055
}

func colorByte(c float64) int {
	if c < 0 {
		c = 0
	}
	if c > 1 {
		c = 1
	}
	return int(math.Round(c * 255))
}

// cssSystemColor resolves legacy CSS system color keywords to concrete colors.
func cssSystemColor(v string) (string, bool) {
	colors := map[string]string{
		"activeborder": "#ffffff", "activecaption": "#ffffff", "appworkspace": "#ffffff",
		"background": "#ffffff", "buttonface": "#f0f0f0", "buttonhighlight": "#ffffff",
		"buttonshadow": "#a0a0a0", "buttontext": "#000000", "captiontext": "#000000",
		"graytext": "#808080", "highlight": "#3399ff", "highlighttext": "#ffffff",
		"inactiveborder": "#ffffff", "inactivecaption": "#ffffff", "inactivecaptiontext": "#808080",
		"infobackground": "#ffffe1", "infotext": "#000000", "menu": "#f0f0f0",
		"menutext": "#000000", "scrollbar": "#c0c0c0", "threeddarkshadow": "#696969",
		"threedface": "#f0f0f0", "threedhighlight": "#ffffff", "threedlightshadow": "#e0e0e0",
		"threedshadow": "#a0a0a0", "window": "#ffffff", "windowframe": "#c0c0c0",
		"windowtext": "#000000", "canvas": "#ffffff", "canvastext": "#000000",
		"field": "#ffffff", "fieldtext": "#000000", "linktext": "#0000ee",
		"mark": "#ffff00", "marktext": "#000000", "selecteditem": "#3399ff",
		"selecteditemtext": "#ffffff", "accentcolor": "#0075ff", "accentcolortext": "#ffffff",
		"visitedtext": "#551a8b", "buttonborder": "#767676",
	}
	c, ok := colors[v]
	return c, ok
}

var autocompleteFields = map[string]bool{
	"on": true, "off": true, "name": true, "honorific-prefix": true,
	"given-name": true, "additional-name": true, "family-name": true,
	"honorific-suffix": true, "nickname": true, "username": true,
	"new-password": true, "current-password": true, "one-time-code": true,
	"organization-title": true, "organization": true, "street-address": true,
	"address-line1": true, "address-line2": true, "address-line3": true,
	"address-level4": true, "address-level3": true, "address-level2": true,
	"address-level1": true, "country": true, "country-name": true,
	"postal-code": true, "cc-name": true, "cc-given-name": true,
	"cc-additional-name": true, "cc-family-name": true, "cc-number": true,
	"cc-exp": true, "cc-exp-month": true, "cc-exp-year": true, "cc-csc": true,
	"cc-type": true, "transaction-currency": true, "transaction-amount": true,
	"language": true, "bday": true, "bday-day": true, "bday-month": true,
	"bday-year": true, "sex": true, "url": true, "photo": true, "tel": true,
	"tel-country-code": true, "tel-national": true, "tel-area-code": true,
	"tel-local": true, "tel-local-prefix": true, "tel-local-suffix": true,
	"tel-extension": true, "email": true, "impp": true, "webauthn": true,
}

// autocompleteValue normalizes an autocomplete attribute per the HTML token
// grammar, returning "" for invalid values.
func (js *JS) autocompleteValue(n *nodes.Node, raw string) string {
	tokens := strings.Fields(strings.ToLower(raw))
	if len(tokens) == 0 || len(tokens) > 5 {
		return ""
	}
	i := 0
	var out []string
	if i < len(tokens) && strings.HasPrefix(tokens[i], "section-") && len(tokens[i]) > len("section-") {
		out = append(out, tokens[i])
		i++
	}
	if i < len(tokens) && (tokens[i] == "shipping" || tokens[i] == "billing") {
		out = append(out, tokens[i])
		i++
	}
	if i < len(tokens) && (tokens[i] == "home" || tokens[i] == "work" || tokens[i] == "mobile" || tokens[i] == "fax" || tokens[i] == "pager") {
		out = append(out, tokens[i])
		i++
	}
	if i != len(tokens)-1 && !(i+1 == len(tokens)-1 && tokens[i+1] == "webauthn") {
		return ""
	}
	field := tokens[i]
	if !autocompleteFields[field] {
		return ""
	}
	if n != nil && strings.EqualFold(inputType(n), "hidden") && (field == "on" || field == "off") {
		return ""
	}
	out = append(out, field)
	if i+1 < len(tokens) {
		if tokens[i+1] == "webauthn" {
			out = append(out, "webauthn")
		} else {
			return ""
		}
	}
	return strings.Join(out, " ")
}
