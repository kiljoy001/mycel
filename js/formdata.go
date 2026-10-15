package js

import (
	"bytes"
	"io"
	"mime/multipart"
	"net/textproto"
	"sort"
	"strconv"
	"strings"

	"github.com/dop251/goja"
	"github.com/psilva261/mycel/nodes"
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
				entries = append(entries, formDataEntry{name: normalizeFormString(name), value: formControlValue(n)})
			}
		case "input":
			inputType := inputType(n)
			if isSubmitInputType(inputType) {
				if n != submitter {
					return
				}
				entries = append(entries, imageOrSubmitEntries(n, name)...)
				return
			}
			if name == "" {
				return
			}
			switch inputType {
			case "checkbox", "radio":
				if !n.HasAttr("checked") {
					return
				}
				value := formControlValue(n)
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
				entries = append(entries, formDataEntry{name: normalizeFormString(name), value: normalizeInputValue(formControlValue(n))})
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
	if id := n.Attr("form"); id != "" {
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
		t := strings.ToLower(strings.TrimSpace(n.Attr("type")))
		return t == "" || t == "submit"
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

func imageOrSubmitEntries(n *nodes.Node, name string) []formDataEntry {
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
	return []formDataEntry{{name: normalizeFormString(name), value: formControlValue(n)}}
}

func inputType(n *nodes.Node) string {
	t := strings.ToLower(strings.TrimSpace(n.Attr("type")))
	if t == "" {
		return "text"
	}
	return t
}

func formControlValue(n *nodes.Node) string {
	if n.HasAttr("value") {
		return n.Attr("value")
	}
	return ""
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
