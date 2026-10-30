package js

// Reflected HTML attributes (https://html.spec.whatwg.org/#reflecting-content-attributes-in-idl-attributes).
//
// The table below is derived from the Web Platform Tests reflection test data
// (html/dom/elements-*.js). Keeping the declaration data-driven makes it
// straightforward to add the remaining attributes without duplicating the
// getter/setter boilerplate for every element interface.

import (
	"math"
	"strconv"
	"strings"
	"unsafe"

	"github.com/dop251/goja"
	"github.com/psilva261/mycel/nodes"
	"golang.org/x/net/html"
)

type reflectKind int

const (
	refString reflectKind = iota
	refURL
	refBool
	refLong
	refLimitedLong
	refUnsigned
	refLimitedUnsigned
	refClampedUnsigned
	refDouble
	refEnum
	refTokenList
)

type reflectSpec struct {
	proto            string
	prop             string
	attr             string
	kind             reflectKind
	def              interface{}
	invalid          interface{}
	nullable         bool
	keywords         []string
	nonCanon         map[string]string
	min              int64
	max              int64
	treatNullAsEmpty bool
	fallback         bool
	limitedDouble    bool
}

// initReflectedAttributes installs the table above on the element prototypes.
// It runs after the hand-written element setup so it can fill gaps and
// normalise the most common reflection rules in one place.
func (js *JS) initReflectedAttributes() {
	vm := js.Runtime

	// The legacy cell interfaces are aliases of HTMLTableCellElement so that
	// their reflection behaviour is shared.
	if p := js.protos["HTMLTableHeaderCellElement"]; p != nil {
		if base := js.protos["HTMLTableCellElement"]; base != nil {
			p.SetPrototype(base)
		}
	}
	if p := js.protos["HTMLTableDataCellElement"]; p != nil {
		if base := js.protos["HTMLTableCellElement"]; base != nil {
			p.SetPrototype(base)
		}
	}

	skip := map[string]bool{
		// Legacy accessors with extra behaviour that the generic reflection
		// rules would lose.
		"HTMLOptionElement.value":   true,
		"HTMLOutputElement.htmlFor": true,
	}
	for _, spec := range reflectedAttributes {
		if skip[spec.proto+"."+spec.prop] {
			continue
		}
		proto, ok := js.protos[spec.proto]
		if !ok || proto == nil {
			continue
		}
		protos := []*goja.Object{proto}
		if spec.proto == "HTMLTableCellElement" {
			for _, alias := range []string{"HTMLTableHeaderCellElement", "HTMLTableDataCellElement"} {
				if p := js.protos[alias]; p != nil {
					protos = append(protos, p)
				}
			}
		}
		spec := spec
		// Attribute names are ASCII-lowercase in HTML documents.
		spec.attr = strings.ToLower(spec.attr)
		for _, proto := range protos {
			proto.DefineAccessorProperty(spec.prop,
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					return js.reflectGet(spec, call)
				}),
				vm.ToValue(func(call goja.FunctionCall) goja.Value {
					return js.reflectSet(spec, call)
				}),
				goja.FLAG_TRUE, goja.FLAG_TRUE)
		}
	}

	js.initReflectedDocumentAttributes()
}

func (js *JS) reflectGet(spec reflectSpec, call goja.FunctionCall) goja.Value {
	vm := js.Runtime
	n := js.unwrapNode(call.This)
	if n == nil {
		return goja.Undefined()
	}
	if spec.proto == "HTMLButtonElement" && spec.prop == "type" {
		return vm.ToValue(buttonEffectiveType(n))
	}
	raw := n.Attr(spec.attr)
	if spec.prop == "autocomplete" && (spec.proto == "HTMLInputElement" || spec.proto == "HTMLSelectElement" || spec.proto == "HTMLTextAreaElement") {
		return vm.ToValue(js.autocompleteValue(n, raw))
	}
	if spec.kind == refURL {
		raw = toUSVString(js.stripURLChars(raw))
	}

	switch spec.kind {
	case refBool:
		return vm.ToValue(n.HasAttr(spec.attr))
	case refString:
		if spec.prop == "nonce" {
			if v, ok := js.nonceValues[n]; ok {
				return vm.ToValue(v)
			}
		}
		return vm.ToValue(raw)
	case refURL:
		if spec.proto == "HTMLBaseElement" && spec.prop == "href" {
			if !n.HasAttr("href") {
				return vm.ToValue(js.documentURLString(js.documentNodeForURL(n)))
			}
			rawBase := js.stripURLChars(n.Attr("href"))
			if rawBase == "" {
				return vm.ToValue(js.documentURLString(js.documentNodeForURL(n)))
			}
			if baseHrefCanResolve(rawBase) {
				if u, err := js.resolveURLForNode(n, rawBase); err == nil && u != nil && u.Host != "" {
					return vm.ToValue(serializeURLWithSlash(u))
				}
			}
			return vm.ToValue(rawBase)
		}
		if !n.HasAttr(spec.attr) {
			if spec.prop == "action" || spec.prop == "formAction" {
				return vm.ToValue(js.documentURLString(js.documentNodeForURL(n)))
			}
			return vm.ToValue("")
		}
		if raw == "" {
			docURL := js.documentURLString(js.documentNodeForURL(n))
			if docURL == "" || docURL == "about:blank" {
				return vm.ToValue("")
			}
			return vm.ToValue(docURL)
		}
		if u, err := js.resolveURLForNode(n, raw); err == nil {
			s := serializeURLWithSlash(u)
			if spec.prop == "href" && (spec.proto == "HTMLAnchorElement" || spec.proto == "HTMLAreaElement") {
				// Match HTMLHyperlinkElementUtils' legacy serialization.
				s = strings.ReplaceAll(s, "%28", "(")
				s = strings.ReplaceAll(s, "%29", ")")
			}
			return vm.ToValue(s)
		}
		return vm.ToValue(raw)
	case refLong:
		if v, ok := parseHTMLInteger64(raw); ok && v >= math.MinInt32 && v <= math.MaxInt32 {
			return vm.ToValue(v)
		}
		return js.reflectDefault(spec)
	case refLimitedLong:
		if v, ok := parseHTMLNonNegativeInteger64(raw); ok && v <= math.MaxInt32 {
			return vm.ToValue(v)
		}
		return js.reflectDefault(spec)
	case refUnsigned:
		if legacyDimensionProperty(spec) && js.Fetcher == nil {
			return vm.ToValue(raw)
		}
		if v, ok := parseHTMLNonNegativeInteger64(raw); ok && v <= math.MaxInt32 {
			return vm.ToValue(v)
		}
		return js.reflectDefault(spec)
	case refLimitedUnsigned:
		if v, ok := parseHTMLNonNegativeInteger64(raw); ok && v >= 1 && v <= math.MaxInt32 {
			return vm.ToValue(v)
		}
		return js.reflectDefault(spec)
	case refClampedUnsigned:
		v, ok := parseHTMLNonNegativeInteger64(raw)
		if !ok {
			return js.reflectDefault(spec)
		}
		if v < spec.min {
			return vm.ToValue(spec.min)
		}
		if v > spec.max {
			return vm.ToValue(spec.max)
		}
		return vm.ToValue(v)
	case refDouble:
		if v, ok := parseHTMLFloat(raw); ok {
			if spec.limitedDouble && v <= 0 {
				return js.reflectDefault(spec)
			}
			return vm.ToValue(v)
		}
		return js.reflectDefault(spec)
	case refEnum:
		return js.reflectEnumGet(spec, n, raw)
	case refTokenList:
		return js.wrapReflectedTokenList(n, spec.attr)
	}
	return vm.ToValue(raw)
}

func (js *JS) reflectSet(spec reflectSpec, call goja.FunctionCall) goja.Value {
	vm := js.Runtime
	n := js.unwrapNode(call.This)
	if n == nil {
		return goja.Undefined()
	}
	arg := call.Argument(0)

	setAttr := func(s string) {
		resetChecked := spec.attr == "type" && strings.EqualFold(n.Data(), "input")
		oldType := ""
		if resetChecked {
			oldType = strings.ToLower(strings.TrimSpace(n.Attr("type")))
			if oldType == "" {
				oldType = "text"
			}
		}
		n.SetAttr(spec.attr, s)
		_ = oldType
		js.handleElementAttributeMutation(n, spec.attr)
	}

	switch spec.kind {
	case refBool:
		if arg.ToBoolean() {
			setAttr(spec.attr)
		} else {
			n.RemoveAttribute(spec.attr)
			js.handleElementAttributeMutation(n, spec.attr)
		}
	case refString:
		if spec.prop == "nonce" {
			// Setting the nonce IDL attribute deliberately does not reflect
			// into the content attribute (content-security-policy/nonce-hiding).
			if js.nonceValues == nil {
				js.nonceValues = make(map[*nodes.Node]string)
			}
			js.nonceValues[n] = arg.String()
			return goja.Undefined()
		}
		if spec.treatNullAsEmpty && goja.IsNull(arg) {
			setAttr("")
		} else {
			setAttr(toUSVString(arg.String()))
		}
	case refURL:
		setAttr(arg.String())
	case refLong:
		v := arg.ToInteger()
		if v < math.MinInt32 {
			v = math.MinInt32
		} else if v > math.MaxInt32 {
			v = math.MaxInt32
		}
		setAttr(strconv.FormatInt(v, 10))
	case refLimitedLong:
		v := arg.ToInteger()
		if v < 0 {
			js.throwDOMException("IndexSizeError", "The value provided is negative.")
			return goja.Undefined()
		}
		if v > math.MaxInt32 {
			v = math.MaxInt32
		}
		setAttr(strconv.FormatInt(v, 10))
	case refLimitedUnsigned:
		v := arg.ToInteger()
		if v < 1 {
			if spec.fallback {
				v = reflectIntDefault(spec)
			} else if v == 0 {
				js.throwDOMException("IndexSizeError", "The value provided is not positive.")
				return goja.Undefined()
			} else {
				v = 0
			}
		}
		if v > math.MaxInt32 {
			v = reflectIntDefault(spec)
		}
		setAttr(strconv.FormatInt(v, 10))
	case refUnsigned, refClampedUnsigned:
		v := arg.ToInteger()
		if v < 0 {
			v = 0
		}
		if v > math.MaxInt32 {
			setAttr(strconv.FormatInt(reflectUnsignedDefault(spec), 10))
			return goja.Undefined()
		}
		setAttr(strconv.FormatInt(v, 10))
	case refDouble:
		if spec.prop == "max" && spec.proto == "HTMLProgressElement" && arg.ToFloat() <= 0 {
			return goja.Undefined()
		}
		setAttr(jsNumberString(arg.ToFloat()))
	case refEnum:
		nodePtr := uintptr(unsafe.Pointer(n))
		if spec.nullable && (goja.IsNull(arg) || goja.IsUndefined(arg)) {
			n.RemoveAttribute(spec.attr)
			if js.nullableNullAttrs == nil {
				js.nullableNullAttrs = make(map[uintptr]map[string]bool)
			}
			if js.nullableNullAttrs[nodePtr] == nil {
				js.nullableNullAttrs[nodePtr] = make(map[string]bool)
			}
			js.nullableNullAttrs[nodePtr][spec.attr] = true
			js.handleElementAttributeMutation(n, spec.attr)
			return goja.Undefined()
		}
		if attrs, ok := js.nullableNullAttrs[nodePtr]; ok {
			delete(attrs, spec.attr)
		}
		value := arg.String()
		if value == "" {
			setAttr("")
			return goja.Undefined()
		}
		setAttr(value)
	case refTokenList:
		setAttr(arg.String())
	}
	vm.Set("__reflectionLast", goja.Undefined())
	return goja.Undefined()
}

func (js *JS) reflectDefault(spec reflectSpec) goja.Value {
	if spec.def == nil || spec.def == "" {
		if spec.def == nil && spec.nullable {
			return goja.Null()
		}
		switch spec.kind {
		case refLong, refUnsigned, refDouble:
			return js.Runtime.ToValue(int64(0))
		case refLimitedLong:
			return js.Runtime.ToValue(int64(-1))
		case refLimitedUnsigned:
			return js.Runtime.ToValue(int64(1))
		case refClampedUnsigned:
			return js.Runtime.ToValue(spec.min)
		}
		return js.Runtime.ToValue("")
	}
	return js.Runtime.ToValue(spec.def)
}

func (js *JS) reflectEnumGet(spec reflectSpec, n *nodes.Node, raw string) goja.Value {
	vm := js.Runtime
	if attrs, ok := js.nullableNullAttrs[uintptr(unsafe.Pointer(n))]; ok && attrs[spec.attr] {
		return goja.Null()
	}
	if !n.HasAttr(spec.attr) {
		return js.reflectDefault(spec)
	}
	// Follow the WPT enumExpected algorithm: resolve the keyword or invalid
	// value first, then apply the non-canonical mapping to that result.
	var ret interface{} = spec.invalid
	for _, kw := range spec.keywords {
		if asciiEqualFold(raw, kw) {
			ret = kw
			break
		}
	}
	if ret == nil {
		return goja.Null()
	}
	if canon, ok := spec.nonCanon[ret.(string)]; ok {
		return vm.ToValue(canon)
	}
	return vm.ToValue(ret)
}

func (js *JS) orDefault(spec reflectSpec, v goja.Value) goja.Value {
	if v == nil || goja.IsUndefined(v) || goja.IsNull(v) {
		return js.reflectDefault(spec)
	}
	return v
}

func (js *JS) wrapReflectedTokenList(n *nodes.Node, attr string) goja.Value {
	vm := js.Runtime
	dtl := vm.NewObject()
	dtl.SetPrototype(js.protos["DOMTokenList"])
	dtl.Set("__node", js.wrapNode(n))
	dtl.Set("__attr", attr)
	if js.domTokenListProxyWrapper != nil {
		return js.domTokenListProxyWrapper(dtl)
	}
	return dtl
}

func (js *JS) initReflectedDocumentAttributes() {
	vm := js.Runtime
	docProto := js.protos["Document"]
	if docProto == nil {
		return
	}

	bodyAttr := func(prop, attr string) {
		docProto.DefineAccessorProperty(prop,
			vm.ToValue(func(call goja.FunctionCall) goja.Value {
				n := js.unwrapNode(call.This)
				if n == nil {
					return vm.ToValue("")
				}
				body := documentBody(n)
				if body == nil {
					return vm.ToValue("")
				}
				return vm.ToValue(body.Attr(attr))
			}),
			vm.ToValue(func(call goja.FunctionCall) goja.Value {
				n := js.unwrapNode(call.This)
				if n == nil {
					return goja.Undefined()
				}
				body := documentBody(n)
				if body == nil {
					return goja.Undefined()
				}
				arg := call.Argument(0)
				val := arg.String()
				if goja.IsNull(arg) {
					val = ""
				}
				body.SetAttr(attr, val)
				return goja.Undefined()
			}), goja.FLAG_TRUE, goja.FLAG_TRUE)
	}
	bodyAttr("bgColor", "bgcolor")
	bodyAttr("fgColor", "text")
	bodyAttr("linkColor", "link")
	bodyAttr("vlinkColor", "vlink")
	bodyAttr("alinkColor", "alink")

	docProto.DefineAccessorProperty("dir",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n == nil {
				return vm.ToValue("")
			}
			html := documentElement(n)
			if html == nil {
				return vm.ToValue("")
			}
			switch strings.ToLower(html.Attr("dir")) {
			case "ltr", "rtl", "auto":
				return vm.ToValue(strings.ToLower(html.Attr("dir")))
			}
			return vm.ToValue("")
		}),
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			n := js.unwrapNode(call.This)
			if n == nil {
				return goja.Undefined()
			}
			if html := documentElement(n); html != nil {
				html.SetAttr("dir", call.Argument(0).String())
			}
			return goja.Undefined()
		}), goja.FLAG_TRUE, goja.FLAG_TRUE)
}

func documentBody(n *nodes.Node) *nodes.Node {
	return findDescendantElement(n, "body")
}

func findDescendantElement(n *nodes.Node, tag string) *nodes.Node {
	if n == nil {
		return nil
	}
	for _, c := range n.Children {
		if c.Type() == html.ElementNode && strings.EqualFold(c.Data(), tag) {
			return c
		}
		if found := findDescendantElement(c, tag); found != nil {
			return found
		}
	}
	return nil
}

func documentElement(n *nodes.Node) *nodes.Node {
	for cur := n; cur != nil; cur = cur.ParentNode() {
		for _, c := range cur.Children {
			if c.Type() == html.ElementNode && strings.EqualFold(c.Data(), "html") {
				return c
			}
		}
	}
	return nil
}

func legacyDimensionProperty(spec reflectSpec) bool {
	if spec.prop != "width" && spec.prop != "height" {
		return false
	}
	switch spec.proto {
	case "HTMLCanvasElement", "HTMLVideoElement", "HTMLAudioElement":
		return true
	}
	return false
}

func (js *JS) hasDocumentOrigin(n *nodes.Node) bool {
	u := js.documentURLString(js.documentNodeForURL(n))
	return u != "" && u != "about:blank"
}

func jsNumberString(f float64) string {
	if f == 0 {
		return "0"
	}
	a := math.Abs(f)
	if a >= 1e-6 && a < 1e21 {
		return strconv.FormatFloat(f, 'f', -1, 64)
	}
	return strconv.FormatFloat(f, 'e', -1, 64)
}

func reflectUnsignedDefault(spec reflectSpec) int64 {
	switch d := spec.def.(type) {
	case int:
		return int64(d)
	case int64:
		return d
	case float64:
		return int64(d)
	}
	if spec.kind == refClampedUnsigned && spec.min > 0 {
		return spec.min
	}
	return 0
}

func reflectIntDefault(spec reflectSpec) int64 {
	switch d := spec.def.(type) {
	case int:
		return int64(d)
	case int64:
		return d
	case float64:
		return int64(d)
	}
	return 1
}

func asciiEqualFold(a, b string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := 0; i < len(a); i++ {
		ca, cb := a[i], b[i]
		if ca >= 'A' && ca <= 'Z' {
			ca += 'a' - 'A'
		}
		if cb >= 'A' && cb <= 'Z' {
			cb += 'a' - 'A'
		}
		if ca != cb {
			return false
		}
	}
	return true
}

// parseHTMLInteger64 is the "rules for parsing signed integers" from the
// HTML standard, returning false on failure or overflow.
func parseHTMLInteger64(s string) (int64, bool) {
	i := 0
	for i < len(s) && isASCIIWhitespace(s[i]) {
		i++
	}
	if i >= len(s) {
		return 0, false
	}
	sign := int64(1)
	if s[i] == '-' {
		sign = -1
		i++
	} else if s[i] == '+' {
		i++
	}
	if i >= len(s) {
		return 0, false
	}
	var value int64
	found := false
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		found = true
		d := int64(s[i] - '0')
		if value > (math.MaxInt64-d)/10 {
			return 0, false
		}
		value = value*10 + d
		i++
	}
	if !found {
		return 0, false
	}
	return sign * value, true
}

func parseHTMLNonNegativeInteger64(s string) (int64, bool) {
	i := 0
	for i < len(s) && isASCIIWhitespace(s[i]) {
		i++
	}
	if i >= len(s) {
		return 0, false
	}
	negative := false
	if s[i] == '-' {
		negative = true
		i++
	} else if s[i] == '+' {
		i++
	}
	if i >= len(s) {
		return 0, false
	}
	var value int64
	found := false
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		found = true
		d := int64(s[i] - '0')
		if value > (math.MaxInt64-d)/10 {
			return 0, false
		}
		value = value*10 + d
		i++
	}
	if !found {
		return 0, false
	}
	if negative && value != 0 {
		return 0, false
	}
	return value, true
}

func parseHTMLFloat(s string) (float64, bool) {
	s = strings.TrimLeft(s, " \t\n\f\r")
	if s == "" {
		return 0, false
	}
	// HTML uses a slightly different grammar, but strconv covers the values
	// exercised by the reflection tests and rejects trailing garbage.
	var end int
	for end < len(s) {
		c := s[end]
		if (c >= '0' && c <= '9') || c == '.' || c == 'e' || c == 'E' || c == '+' || c == '-' {
			end++
			continue
		}
		break
	}
	if end == 0 {
		return 0, false
	}
	v, err := strconv.ParseFloat(s[:end], 64)
	if err != nil || math.IsInf(v, 0) || math.IsNaN(v) {
		return 0, false
	}
	return v, true
}

var reflectedAttributes = []reflectSpec{
	{proto: "HTMLDivElement", prop: "ariaAtomic", attr: "aria-atomic", kind: refEnum, def: nil, invalid: "false", nullable: true, keywords: []string{"true", "false"}, nonCanon: map[string]string{"": "false"}, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLDivElement", prop: "ariaAutoComplete", attr: "aria-autocomplete", kind: refEnum, def: "none", invalid: "none", nullable: true, keywords: []string{"inline", "list", "both", "none"}, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLDivElement", prop: "ariaBusy", attr: "aria-busy", kind: refEnum, def: "false", invalid: "false", nullable: true, keywords: []string{"true", "false"}, nonCanon: map[string]string{"": "false"}, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLDivElement", prop: "ariaChecked", attr: "aria-checked", kind: refEnum, def: nil, invalid: nil, nullable: true, keywords: []string{"true", "false", "mixed"}, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLDivElement", prop: "ariaCurrent", attr: "aria-current", kind: refEnum, def: "false", invalid: "true", nullable: true, keywords: []string{"page", "step", "location", "date", "time", "true", "false"}, nonCanon: map[string]string{"": "false"}, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLDivElement", prop: "ariaDisabled", attr: "aria-disabled", kind: refEnum, def: "false", invalid: "false", nullable: true, keywords: []string{"true", "false"}, nonCanon: map[string]string{"": "false"}, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLDivElement", prop: "ariaExpanded", attr: "aria-expanded", kind: refEnum, def: nil, invalid: nil, nullable: true, keywords: []string{"true", "false"}, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLDivElement", prop: "ariaHasPopup", attr: "aria-haspopup", kind: refEnum, def: nil, invalid: "false", nullable: true, keywords: []string{"true", "false", "menu", "dialog", "listbox", "tree", "grid"}, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLDivElement", prop: "ariaHidden", attr: "aria-hidden", kind: refEnum, def: "false", invalid: "false", nullable: true, keywords: []string{"true", "false"}, nonCanon: map[string]string{"": "false"}, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLDivElement", prop: "ariaInvalid", attr: "aria-invalid", kind: refEnum, def: "false", invalid: "true", nullable: true, keywords: []string{"true", "false", "spelling", "grammar"}, nonCanon: map[string]string{"": "false"}, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLDivElement", prop: "ariaLive", attr: "aria-live", kind: refEnum, def: "off", invalid: "off", nullable: true, keywords: []string{"polite", "assertive", "off"}, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLDivElement", prop: "ariaModal", attr: "aria-modal", kind: refEnum, def: "false", invalid: "false", nullable: true, keywords: []string{"true", "false"}, nonCanon: map[string]string{"": "false"}, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLDivElement", prop: "ariaMultiLine", attr: "aria-multiline", kind: refEnum, def: "false", invalid: "false", nullable: true, keywords: []string{"true", "false"}, nonCanon: map[string]string{"": "false"}, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLDivElement", prop: "ariaMultiSelectable", attr: "aria-multiselectable", kind: refEnum, def: "false", invalid: "false", nullable: true, keywords: []string{"true", "false"}, nonCanon: map[string]string{"": "false"}, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLDivElement", prop: "ariaOrientation", attr: "aria-orientation", kind: refEnum, def: nil, invalid: nil, nullable: true, keywords: []string{"horizontal", "vertical"}, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLDivElement", prop: "ariaPressed", attr: "aria-pressed", kind: refEnum, def: nil, invalid: nil, nullable: true, keywords: []string{"true", "false", "mixed"}, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLDivElement", prop: "ariaReadOnly", attr: "aria-readonly", kind: refEnum, def: "false", invalid: "false", nullable: true, keywords: []string{"true", "false"}, nonCanon: map[string]string{"": "false"}, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLDivElement", prop: "ariaRequired", attr: "aria-required", kind: refEnum, def: "false", invalid: "false", nullable: true, keywords: []string{"true", "false"}, nonCanon: map[string]string{"": "false"}, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLDivElement", prop: "ariaSelected", attr: "aria-selected", kind: refEnum, def: nil, invalid: nil, nullable: true, keywords: []string{"true", "false"}, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLDivElement", prop: "ariaSort", attr: "aria-sort", kind: refEnum, def: "none", invalid: "none", nullable: true, keywords: []string{"ascending", "descending", "other", "none"}, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLDivElement", prop: "align", attr: "align", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLImageElement", prop: "alt", attr: "alt", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLImageElement", prop: "src", attr: "src", kind: refURL, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLImageElement", prop: "srcset", attr: "srcset", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLImageElement", prop: "crossOrigin", attr: "crossOrigin", kind: refEnum, def: nil, invalid: "anonymous", nullable: true, keywords: []string{"anonymous", "use-credentials"}, nonCanon: map[string]string{"": "anonymous"}, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLImageElement", prop: "useMap", attr: "useMap", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLImageElement", prop: "isMap", attr: "isMap", kind: refBool, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLImageElement", prop: "width", attr: "width", kind: refUnsigned, def: "", invalid: "", nullable: false, keywords: []string{}, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLImageElement", prop: "height", attr: "height", kind: refUnsigned, def: "", invalid: "", nullable: false, keywords: []string{}, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLImageElement", prop: "referrerPolicy", attr: "referrerPolicy", kind: refEnum, def: "", invalid: "", nullable: false, keywords: []string{"", "no-referrer", "no-referrer-when-downgrade", "same-origin", "origin", "strict-origin", "origin-when-cross-origin", "strict-origin-when-cross-origin", "unsafe-url"}, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLImageElement", prop: "decoding", attr: "decoding", kind: refEnum, def: "auto", invalid: "auto", nullable: false, keywords: []string{"async", "sync", "auto"}, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLImageElement", prop: "name", attr: "name", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLImageElement", prop: "lowsrc", attr: "lowsrc", kind: refURL, def: "", invalid: "", nullable: false, keywords: []string{}, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLImageElement", prop: "align", attr: "align", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLImageElement", prop: "hspace", attr: "hspace", kind: refUnsigned, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLImageElement", prop: "vspace", attr: "vspace", kind: refUnsigned, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLImageElement", prop: "longDesc", attr: "longDesc", kind: refURL, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLImageElement", prop: "border", attr: "border", kind: refString, def: "", invalid: "", nullable: false, keywords: []string{}, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: true, fallback: false, limitedDouble: false},
	{proto: "HTMLIFrameElement", prop: "src", attr: "src", kind: refURL, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLIFrameElement", prop: "allow", attr: "allow", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLIFrameElement", prop: "srcdoc", attr: "srcdoc", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLIFrameElement", prop: "name", attr: "name", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLIFrameElement", prop: "sandbox", attr: "sandbox", kind: refTokenList, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLIFrameElement", prop: "allowFullscreen", attr: "allowFullscreen", kind: refBool, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLIFrameElement", prop: "allowUserMedia", attr: "allowUserMedia", kind: refBool, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLIFrameElement", prop: "width", attr: "width", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLIFrameElement", prop: "height", attr: "height", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLIFrameElement", prop: "referrerPolicy", attr: "referrerPolicy", kind: refEnum, def: "", invalid: "", nullable: false, keywords: []string{"", "no-referrer", "no-referrer-when-downgrade", "same-origin", "origin", "strict-origin", "origin-when-cross-origin", "strict-origin-when-cross-origin", "unsafe-url"}, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLIFrameElement", prop: "delegateStickyUserActivation", attr: "delegateStickyUserActivation", kind: refEnum, def: nil, invalid: nil, nullable: false, keywords: []string{"vibration", "media"}, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLIFrameElement", prop: "align", attr: "align", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLIFrameElement", prop: "scrolling", attr: "scrolling", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLIFrameElement", prop: "frameBorder", attr: "frameBorder", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLIFrameElement", prop: "longDesc", attr: "longDesc", kind: refURL, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLIFrameElement", prop: "marginHeight", attr: "marginHeight", kind: refString, def: "", invalid: "", nullable: false, keywords: []string{}, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: true, fallback: false, limitedDouble: false},
	{proto: "HTMLIFrameElement", prop: "marginWidth", attr: "marginWidth", kind: refString, def: "", invalid: "", nullable: false, keywords: []string{}, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: true, fallback: false, limitedDouble: false},
	{proto: "HTMLEmbedElement", prop: "src", attr: "src", kind: refURL, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLEmbedElement", prop: "type", attr: "type", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLEmbedElement", prop: "width", attr: "width", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLEmbedElement", prop: "height", attr: "height", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLEmbedElement", prop: "align", attr: "align", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLEmbedElement", prop: "name", attr: "name", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLObjectElement", prop: "data", attr: "data", kind: refURL, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLObjectElement", prop: "type", attr: "type", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLObjectElement", prop: "name", attr: "name", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLObjectElement", prop: "useMap", attr: "useMap", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLObjectElement", prop: "width", attr: "width", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLObjectElement", prop: "height", attr: "height", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLObjectElement", prop: "align", attr: "align", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLObjectElement", prop: "archive", attr: "archive", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLObjectElement", prop: "code", attr: "code", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLObjectElement", prop: "declare", attr: "declare", kind: refBool, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLObjectElement", prop: "hspace", attr: "hspace", kind: refUnsigned, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLObjectElement", prop: "standby", attr: "standby", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLObjectElement", prop: "vspace", attr: "vspace", kind: refUnsigned, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLObjectElement", prop: "codeBase", attr: "codeBase", kind: refURL, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLObjectElement", prop: "codeType", attr: "codeType", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLObjectElement", prop: "border", attr: "border", kind: refString, def: "", invalid: "", nullable: false, keywords: []string{}, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: true, fallback: false, limitedDouble: false},
	{proto: "HTMLParamElement", prop: "name", attr: "name", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLParamElement", prop: "value", attr: "value", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLParamElement", prop: "type", attr: "type", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLParamElement", prop: "valueType", attr: "valueType", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLVideoElement", prop: "src", attr: "src", kind: refURL, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLVideoElement", prop: "crossOrigin", attr: "crossOrigin", kind: refEnum, def: nil, invalid: "anonymous", nullable: true, keywords: []string{"anonymous", "use-credentials"}, nonCanon: map[string]string{"": "anonymous"}, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLVideoElement", prop: "preload", attr: "preload", kind: refEnum, def: "auto", invalid: "auto", nullable: false, keywords: []string{"none", "metadata", "auto"}, nonCanon: map[string]string{"": "auto"}, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLVideoElement", prop: "autoplay", attr: "autoplay", kind: refBool, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLVideoElement", prop: "loop", attr: "loop", kind: refBool, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLVideoElement", prop: "controls", attr: "controls", kind: refBool, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLVideoElement", prop: "controlsList", attr: "controlsList", kind: refTokenList, def: "", invalid: "", nullable: false, keywords: []string{}, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLVideoElement", prop: "defaultMuted", attr: "muted", kind: refBool, def: "", invalid: "", nullable: false, keywords: []string{}, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLVideoElement", prop: "width", attr: "width", kind: refUnsigned, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLVideoElement", prop: "height", attr: "height", kind: refUnsigned, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLVideoElement", prop: "poster", attr: "poster", kind: refURL, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLVideoElement", prop: "playsInline", attr: "playsInline", kind: refBool, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLAudioElement", prop: "src", attr: "src", kind: refURL, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLAudioElement", prop: "crossOrigin", attr: "crossOrigin", kind: refEnum, def: nil, invalid: "anonymous", nullable: true, keywords: []string{"anonymous", "use-credentials"}, nonCanon: map[string]string{"": "anonymous"}, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLAudioElement", prop: "preload", attr: "preload", kind: refEnum, def: "auto", invalid: "auto", nullable: false, keywords: []string{"none", "metadata", "auto"}, nonCanon: map[string]string{"": "auto"}, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLAudioElement", prop: "autoplay", attr: "autoplay", kind: refBool, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLAudioElement", prop: "loop", attr: "loop", kind: refBool, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLAudioElement", prop: "controls", attr: "controls", kind: refBool, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLAudioElement", prop: "defaultMuted", attr: "muted", kind: refBool, def: "", invalid: "", nullable: false, keywords: []string{}, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLSourceElement", prop: "src", attr: "src", kind: refURL, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLSourceElement", prop: "type", attr: "type", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLSourceElement", prop: "srcset", attr: "srcset", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLSourceElement", prop: "sizes", attr: "sizes", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLSourceElement", prop: "media", attr: "media", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLTrackElement", prop: "kind", attr: "kind", kind: refEnum, def: "subtitles", invalid: "metadata", nullable: false, keywords: []string{"subtitles", "captions", "descriptions", "chapters", "metadata"}, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLTrackElement", prop: "src", attr: "src", kind: refURL, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLTrackElement", prop: "srclang", attr: "srclang", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLTrackElement", prop: "label", attr: "label", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLTrackElement", prop: "default", attr: "default", kind: refBool, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLCanvasElement", prop: "width", attr: "width", kind: refUnsigned, def: 300, invalid: 300, nullable: false, keywords: []string{}, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLCanvasElement", prop: "height", attr: "height", kind: refUnsigned, def: 150, invalid: 150, nullable: false, keywords: []string{}, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLMapElement", prop: "name", attr: "name", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLAreaElement", prop: "alt", attr: "alt", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLAreaElement", prop: "coords", attr: "coords", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLAreaElement", prop: "shape", attr: "shape", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLAreaElement", prop: "target", attr: "target", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLAreaElement", prop: "download", attr: "download", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLAreaElement", prop: "ping", attr: "ping", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLAreaElement", prop: "rel", attr: "rel", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLAreaElement", prop: "relList", attr: "rel", kind: refTokenList, def: "", invalid: "", nullable: false, keywords: []string{}, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLAreaElement", prop: "referrerPolicy", attr: "referrerPolicy", kind: refEnum, def: "", invalid: "", nullable: false, keywords: []string{"", "no-referrer", "no-referrer-when-downgrade", "same-origin", "origin", "strict-origin", "origin-when-cross-origin", "strict-origin-when-cross-origin", "unsafe-url"}, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLAreaElement", prop: "href", attr: "href", kind: refURL, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLAreaElement", prop: "noHref", attr: "noHref", kind: refBool, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLInputElement", prop: "accept", attr: "accept", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLInputElement", prop: "alt", attr: "alt", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLInputElement", prop: "autocomplete", attr: "autocomplete", kind: refString, def: "", invalid: "", nullable: false, keywords: []string{}, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLInputElement", prop: "defaultChecked", attr: "checked", kind: refBool, def: "", invalid: "", nullable: false, keywords: []string{}, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLInputElement", prop: "dirName", attr: "dirName", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLInputElement", prop: "disabled", attr: "disabled", kind: refBool, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLInputElement", prop: "formAction", attr: "formAction", kind: refURL, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLInputElement", prop: "formEnctype", attr: "formEnctype", kind: refEnum, def: "", invalid: "application/x-www-form-urlencoded", nullable: false, keywords: []string{"application/x-www-form-urlencoded", "multipart/form-data", "text/plain"}, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLInputElement", prop: "formMethod", attr: "formMethod", kind: refEnum, def: "", invalid: "get", nullable: false, keywords: []string{"get", "post"}, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLInputElement", prop: "formNoValidate", attr: "formNoValidate", kind: refBool, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLInputElement", prop: "formTarget", attr: "formTarget", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLInputElement", prop: "height", attr: "height", kind: refUnsigned, def: "", invalid: "", nullable: false, keywords: []string{}, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLInputElement", prop: "max", attr: "max", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLInputElement", prop: "maxLength", attr: "maxLength", kind: refLimitedLong, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLInputElement", prop: "min", attr: "min", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLInputElement", prop: "minLength", attr: "minLength", kind: refLimitedLong, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLInputElement", prop: "multiple", attr: "multiple", kind: refBool, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLInputElement", prop: "name", attr: "name", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLInputElement", prop: "pattern", attr: "pattern", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLInputElement", prop: "placeholder", attr: "placeholder", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLInputElement", prop: "readOnly", attr: "readOnly", kind: refBool, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLInputElement", prop: "required", attr: "required", kind: refBool, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLInputElement", prop: "size", attr: "size", kind: refLimitedUnsigned, def: 20, invalid: 20, nullable: false, keywords: []string{}, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLInputElement", prop: "src", attr: "src", kind: refURL, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLInputElement", prop: "step", attr: "step", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLInputElement", prop: "type", attr: "type", kind: refEnum, def: "text", invalid: "text", nullable: false, keywords: []string{"hidden", "text", "search", "tel", "url", "email", "password", "date", "time", "datetime-local", "month", "week", "number", "range", "color", "checkbox", "radio", "file", "submit", "image", "reset", "button"}, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLInputElement", prop: "width", attr: "width", kind: refUnsigned, def: "", invalid: "", nullable: false, keywords: []string{}, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLInputElement", prop: "defaultValue", attr: "value", kind: refString, def: "", invalid: "", nullable: false, keywords: []string{}, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLInputElement", prop: "align", attr: "align", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLInputElement", prop: "useMap", attr: "useMap", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLLinkElement", prop: "fetchPriority", attr: "fetchpriority", kind: refEnum, def: "auto", invalid: "auto", keywords: []string{"high", "low", "auto"}, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLScriptElement", prop: "fetchPriority", attr: "fetchpriority", kind: refEnum, def: "auto", invalid: "auto", keywords: []string{"high", "low", "auto"}, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLImageElement", prop: "fetchPriority", attr: "fetchpriority", kind: refEnum, def: "auto", invalid: "auto", keywords: []string{"high", "low", "auto"}, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLFormElement", prop: "acceptCharset", attr: "accept-charset", kind: refString, def: "", invalid: "", nullable: false, keywords: []string{}, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLFormElement", prop: "action", attr: "action", kind: refURL, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLFormElement", prop: "autocomplete", attr: "autocomplete", kind: refEnum, def: "on", invalid: "on", nullable: false, keywords: []string{"on", "off"}, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLFormElement", prop: "enctype", attr: "enctype", kind: refEnum, def: "application/x-www-form-urlencoded", invalid: "application/x-www-form-urlencoded", nullable: false, keywords: []string{"application/x-www-form-urlencoded", "multipart/form-data", "text/plain"}, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLFormElement", prop: "encoding", attr: "enctype", kind: refEnum, def: "application/x-www-form-urlencoded", invalid: "application/x-www-form-urlencoded", nullable: false, keywords: []string{"application/x-www-form-urlencoded", "multipart/form-data", "text/plain"}, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLFormElement", prop: "method", attr: "method", kind: refEnum, def: "get", invalid: "get", nullable: false, keywords: []string{"get", "post", "dialog"}, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLFormElement", prop: "name", attr: "name", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLFormElement", prop: "noValidate", attr: "noValidate", kind: refBool, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLFormElement", prop: "target", attr: "target", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLFieldSetElement", prop: "disabled", attr: "disabled", kind: refBool, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLFieldSetElement", prop: "name", attr: "name", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLLegendElement", prop: "align", attr: "align", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLLabelElement", prop: "htmlFor", attr: "for", kind: refString, def: "", invalid: "", nullable: false, keywords: []string{}, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLButtonElement", prop: "disabled", attr: "disabled", kind: refBool, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLButtonElement", prop: "formAction", attr: "formAction", kind: refURL, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLButtonElement", prop: "formEnctype", attr: "formEnctype", kind: refEnum, def: "", invalid: "application/x-www-form-urlencoded", nullable: false, keywords: []string{"application/x-www-form-urlencoded", "multipart/form-data", "text/plain"}, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLButtonElement", prop: "formMethod", attr: "formMethod", kind: refEnum, def: "", invalid: "get", nullable: false, keywords: []string{"get", "post", "dialog"}, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLButtonElement", prop: "formNoValidate", attr: "formNoValidate", kind: refBool, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLButtonElement", prop: "formTarget", attr: "formTarget", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLButtonElement", prop: "name", attr: "name", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLButtonElement", prop: "type", attr: "type", kind: refEnum, def: "submit", invalid: "submit", nullable: false, keywords: []string{"submit", "reset", "button"}, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLButtonElement", prop: "value", attr: "value", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLSelectElement", prop: "autocomplete", attr: "autocomplete", kind: refString, def: "", invalid: "", nullable: false, keywords: []string{}, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLSelectElement", prop: "disabled", attr: "disabled", kind: refBool, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLSelectElement", prop: "multiple", attr: "multiple", kind: refBool, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLSelectElement", prop: "name", attr: "name", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLSelectElement", prop: "required", attr: "required", kind: refBool, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLSelectElement", prop: "size", attr: "size", kind: refUnsigned, def: 0, invalid: 0, nullable: false, keywords: []string{}, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLOptGroupElement", prop: "disabled", attr: "disabled", kind: refBool, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLOptGroupElement", prop: "label", attr: "label", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLOptionElement", prop: "disabled", attr: "disabled", kind: refBool, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLOptionElement", prop: "label", attr: "label", kind: refString, def: "", invalid: "", nullable: false, keywords: []string{}, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLOptionElement", prop: "defaultSelected", attr: "selected", kind: refBool, def: "", invalid: "", nullable: false, keywords: []string{}, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLOptionElement", prop: "value", attr: "value", kind: refString, def: "", invalid: "", nullable: false, keywords: []string{}, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLTextAreaElement", prop: "autocomplete", attr: "autocomplete", kind: refString, def: "", invalid: "", nullable: false, keywords: []string{}, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLTextAreaElement", prop: "cols", attr: "cols", kind: refLimitedUnsigned, def: 20, invalid: 20, nullable: false, keywords: []string{}, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: true, limitedDouble: false},
	{proto: "HTMLTextAreaElement", prop: "dirName", attr: "dirName", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLTextAreaElement", prop: "disabled", attr: "disabled", kind: refBool, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLTextAreaElement", prop: "maxLength", attr: "maxLength", kind: refLimitedLong, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLTextAreaElement", prop: "minLength", attr: "minLength", kind: refLimitedLong, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLTextAreaElement", prop: "name", attr: "name", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLTextAreaElement", prop: "placeholder", attr: "placeholder", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLTextAreaElement", prop: "readOnly", attr: "readOnly", kind: refBool, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLTextAreaElement", prop: "required", attr: "required", kind: refBool, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLTextAreaElement", prop: "rows", attr: "rows", kind: refLimitedUnsigned, def: 2, invalid: 2, nullable: false, keywords: []string{}, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: true, limitedDouble: false},
	{proto: "HTMLTextAreaElement", prop: "wrap", attr: "wrap", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLOutputElement", prop: "htmlFor", attr: "for", kind: refTokenList, def: "", invalid: "", nullable: false, keywords: []string{}, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLOutputElement", prop: "name", attr: "name", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLProgressElement", prop: "max", attr: "max", kind: refDouble, def: 1, invalid: 1, nullable: false, keywords: []string{}, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: true},
	{proto: "HTMLMeterElement", prop: "value", attr: "value", kind: refDouble, def: "", invalid: "", nullable: false, keywords: []string{}, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLMeterElement", prop: "min", attr: "min", kind: refDouble, def: "", invalid: "", nullable: false, keywords: []string{}, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLMeterElement", prop: "max", attr: "max", kind: refDouble, def: 1, invalid: "", nullable: false, keywords: []string{}, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLMeterElement", prop: "low", attr: "low", kind: refDouble, def: "", invalid: "", nullable: false, keywords: []string{}, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLMeterElement", prop: "high", attr: "high", kind: refDouble, def: "", invalid: "", nullable: false, keywords: []string{}, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLMeterElement", prop: "optimum", attr: "optimum", kind: refDouble, def: "", invalid: "", nullable: false, keywords: []string{}, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLParagraphElement", prop: "align", attr: "align", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLHRElement", prop: "align", attr: "align", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLHRElement", prop: "color", attr: "color", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLHRElement", prop: "noShade", attr: "noShade", kind: refBool, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLHRElement", prop: "size", attr: "size", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLHRElement", prop: "width", attr: "width", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLPreElement", prop: "width", attr: "width", kind: refLong, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLQuoteElement", prop: "cite", attr: "cite", kind: refURL, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLOListElement", prop: "reversed", attr: "reversed", kind: refBool, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLOListElement", prop: "start", attr: "start", kind: refLong, def: 1, invalid: 1, nullable: false, keywords: []string{}, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLOListElement", prop: "type", attr: "type", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLOListElement", prop: "compact", attr: "compact", kind: refBool, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLUListElement", prop: "compact", attr: "compact", kind: refBool, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLUListElement", prop: "type", attr: "type", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLLIElement", prop: "value", attr: "value", kind: refLong, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLLIElement", prop: "type", attr: "type", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLDListElement", prop: "compact", attr: "compact", kind: refBool, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLBaseElement", prop: "href", attr: "href", kind: refURL, def: "", invalid: "", nullable: false, keywords: []string{}, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLBaseElement", prop: "target", attr: "target", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLLinkElement", prop: "href", attr: "href", kind: refURL, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLLinkElement", prop: "crossOrigin", attr: "crossOrigin", kind: refEnum, def: nil, invalid: "anonymous", nullable: true, keywords: []string{"anonymous", "use-credentials"}, nonCanon: map[string]string{"": "anonymous"}, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLLinkElement", prop: "rel", attr: "rel", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLLinkElement", prop: "as", attr: "as", kind: refEnum, def: "", invalid: "", nullable: false, keywords: []string{"fetch", "audio", "document", "embed", "font", "image", "manifest", "object", "report", "script", "sharedworker", "style", "track", "video", "worker", "xslt"}, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLLinkElement", prop: "relList", attr: "rel", kind: refTokenList, def: "", invalid: "", nullable: false, keywords: []string{}, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLLinkElement", prop: "media", attr: "media", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLLinkElement", prop: "nonce", attr: "nonce", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLLinkElement", prop: "integrity", attr: "integrity", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLLinkElement", prop: "hreflang", attr: "hreflang", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLLinkElement", prop: "type", attr: "type", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLLinkElement", prop: "sizes", attr: "sizes", kind: refTokenList, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLLinkElement", prop: "referrerPolicy", attr: "referrerPolicy", kind: refEnum, def: "", invalid: "", nullable: false, keywords: []string{"", "no-referrer", "no-referrer-when-downgrade", "same-origin", "origin", "strict-origin", "origin-when-cross-origin", "strict-origin-when-cross-origin", "unsafe-url"}, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLLinkElement", prop: "charset", attr: "charset", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLLinkElement", prop: "rev", attr: "rev", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLLinkElement", prop: "target", attr: "target", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLMetaElement", prop: "name", attr: "name", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLMetaElement", prop: "httpEquiv", attr: "http-equiv", kind: refString, def: "", invalid: "", nullable: false, keywords: []string{}, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLMetaElement", prop: "content", attr: "content", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLMetaElement", prop: "media", attr: "media", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLMetaElement", prop: "scheme", attr: "scheme", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLStyleElement", prop: "media", attr: "media", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLStyleElement", prop: "nonce", attr: "nonce", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLStyleElement", prop: "type", attr: "type", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLHtmlElement", prop: "version", attr: "version", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLScriptElement", prop: "src", attr: "src", kind: refURL, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLScriptElement", prop: "type", attr: "type", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLScriptElement", prop: "noModule", attr: "noModule", kind: refBool, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLScriptElement", prop: "charset", attr: "charset", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLScriptElement", prop: "defer", attr: "defer", kind: refBool, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLScriptElement", prop: "crossOrigin", attr: "crossOrigin", kind: refEnum, def: nil, invalid: "anonymous", nullable: true, keywords: []string{"anonymous", "use-credentials"}, nonCanon: map[string]string{"": "anonymous"}, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLScriptElement", prop: "integrity", attr: "integrity", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLScriptElement", prop: "event", attr: "event", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLScriptElement", prop: "htmlFor", attr: "for", kind: refString, def: "", invalid: "", nullable: false, keywords: []string{}, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLSlotElement", prop: "name", attr: "name", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLModElement", prop: "cite", attr: "cite", kind: refURL, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLModElement", prop: "dateTime", attr: "dateTime", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLDetailsElement", prop: "open", attr: "open", kind: refBool, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLMenuElement", prop: "compact", attr: "compact", kind: refBool, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLDialogElement", prop: "open", attr: "open", kind: refBool, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLElement", prop: "enterKeyHint", attr: "enterKeyHint", kind: refEnum, def: "", invalid: "", nullable: false, keywords: []string{"enter", "done", "go", "next", "previous", "search", "send"}, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLElement", prop: "inputMode", attr: "inputMode", kind: refEnum, def: "", invalid: "", nullable: false, keywords: []string{"none", "text", "tel", "url", "email", "numeric", "decimal", "search"}, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLMarqueeElement", prop: "behavior", attr: "behavior", kind: refEnum, def: "scroll", invalid: "scroll", nullable: false, keywords: []string{"scroll", "slide", "alternate"}, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLMarqueeElement", prop: "bgColor", attr: "bgColor", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLMarqueeElement", prop: "direction", attr: "direction", kind: refEnum, def: "left", invalid: "left", nullable: false, keywords: []string{"up", "right", "down", "left"}, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLMarqueeElement", prop: "height", attr: "height", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLMarqueeElement", prop: "hspace", attr: "hspace", kind: refUnsigned, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLMarqueeElement", prop: "scrollAmount", attr: "scrollAmount", kind: refUnsigned, def: 6, invalid: 6, nullable: false, keywords: []string{}, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLMarqueeElement", prop: "scrollDelay", attr: "scrollDelay", kind: refUnsigned, def: 85, invalid: 85, nullable: false, keywords: []string{}, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLMarqueeElement", prop: "trueSpeed", attr: "trueSpeed", kind: refBool, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLMarqueeElement", prop: "vspace", attr: "vspace", kind: refUnsigned, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLMarqueeElement", prop: "width", attr: "width", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLFrameSetElement", prop: "cols", attr: "cols", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLFrameSetElement", prop: "rows", attr: "rows", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLFrameElement", prop: "name", attr: "name", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLFrameElement", prop: "scrolling", attr: "scrolling", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLFrameElement", prop: "src", attr: "src", kind: refURL, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLFrameElement", prop: "frameBorder", attr: "frameBorder", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLFrameElement", prop: "longDesc", attr: "longDesc", kind: refURL, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLFrameElement", prop: "noResize", attr: "noResize", kind: refBool, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLFrameElement", prop: "marginHeight", attr: "marginHeight", kind: refString, def: "", invalid: "", nullable: false, keywords: []string{}, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: true, fallback: false, limitedDouble: false},
	{proto: "HTMLFrameElement", prop: "marginWidth", attr: "marginWidth", kind: refString, def: "", invalid: "", nullable: false, keywords: []string{}, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: true, fallback: false, limitedDouble: false},
	{proto: "HTMLDirectoryElement", prop: "compact", attr: "compact", kind: refBool, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLFontElement", prop: "color", attr: "color", kind: refString, def: "", invalid: "", nullable: false, keywords: []string{}, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: true, fallback: false, limitedDouble: false},
	{proto: "HTMLFontElement", prop: "face", attr: "face", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLFontElement", prop: "size", attr: "size", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLBodyElement", prop: "text", attr: "text", kind: refString, def: "", invalid: "", nullable: false, keywords: []string{}, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: true, fallback: false, limitedDouble: false},
	{proto: "HTMLBodyElement", prop: "link", attr: "link", kind: refString, def: "", invalid: "", nullable: false, keywords: []string{}, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: true, fallback: false, limitedDouble: false},
	{proto: "HTMLBodyElement", prop: "vLink", attr: "vLink", kind: refString, def: "", invalid: "", nullable: false, keywords: []string{}, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: true, fallback: false, limitedDouble: false},
	{proto: "HTMLBodyElement", prop: "aLink", attr: "aLink", kind: refString, def: "", invalid: "", nullable: false, keywords: []string{}, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: true, fallback: false, limitedDouble: false},
	{proto: "HTMLBodyElement", prop: "bgColor", attr: "bgColor", kind: refString, def: "", invalid: "", nullable: false, keywords: []string{}, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: true, fallback: false, limitedDouble: false},
	{proto: "HTMLBodyElement", prop: "background", attr: "background", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLHeadingElement", prop: "align", attr: "align", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLTableElement", prop: "align", attr: "align", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLTableElement", prop: "border", attr: "border", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLTableElement", prop: "frame", attr: "frame", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLTableElement", prop: "rules", attr: "rules", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLTableElement", prop: "summary", attr: "summary", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLTableElement", prop: "width", attr: "width", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLTableElement", prop: "bgColor", attr: "bgColor", kind: refString, def: "", invalid: "", nullable: false, keywords: []string{}, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: true, fallback: false, limitedDouble: false},
	{proto: "HTMLTableElement", prop: "cellPadding", attr: "cellPadding", kind: refString, def: "", invalid: "", nullable: false, keywords: []string{}, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: true, fallback: false, limitedDouble: false},
	{proto: "HTMLTableElement", prop: "cellSpacing", attr: "cellSpacing", kind: refString, def: "", invalid: "", nullable: false, keywords: []string{}, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: true, fallback: false, limitedDouble: false},
	{proto: "HTMLTableCaptionElement", prop: "align", attr: "align", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLTableColElement", prop: "span", attr: "span", kind: refClampedUnsigned, def: 1, invalid: 1, nullable: false, keywords: []string{}, nonCanon: nil, min: 1, max: 1000, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLTableColElement", prop: "align", attr: "align", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLTableColElement", prop: "ch", attr: "char", kind: refString, def: "", invalid: "", nullable: false, keywords: []string{}, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLTableColElement", prop: "chOff", attr: "charoff", kind: refString, def: "", invalid: "", nullable: false, keywords: []string{}, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLTableColElement", prop: "vAlign", attr: "vAlign", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLTableColElement", prop: "width", attr: "width", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLTableSectionElement", prop: "align", attr: "align", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLTableSectionElement", prop: "ch", attr: "char", kind: refString, def: "", invalid: "", nullable: false, keywords: []string{}, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLTableSectionElement", prop: "chOff", attr: "charoff", kind: refString, def: "", invalid: "", nullable: false, keywords: []string{}, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLTableSectionElement", prop: "vAlign", attr: "vAlign", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLTableRowElement", prop: "align", attr: "align", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLTableRowElement", prop: "ch", attr: "char", kind: refString, def: "", invalid: "", nullable: false, keywords: []string{}, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLTableRowElement", prop: "chOff", attr: "charoff", kind: refString, def: "", invalid: "", nullable: false, keywords: []string{}, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLTableRowElement", prop: "vAlign", attr: "vAlign", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLTableRowElement", prop: "bgColor", attr: "bgColor", kind: refString, def: "", invalid: "", nullable: false, keywords: []string{}, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: true, fallback: false, limitedDouble: false},
	{proto: "HTMLTableCellElement", prop: "colSpan", attr: "colSpan", kind: refClampedUnsigned, def: 1, invalid: 1, nullable: false, keywords: []string{}, nonCanon: nil, min: 1, max: 1000, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLTableCellElement", prop: "rowSpan", attr: "rowSpan", kind: refClampedUnsigned, def: 1, invalid: 1, nullable: false, keywords: []string{}, nonCanon: nil, min: 0, max: 65534, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLTableCellElement", prop: "headers", attr: "headers", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLTableCellElement", prop: "scope", attr: "scope", kind: refEnum, def: "", invalid: "", nullable: false, keywords: []string{"row", "col", "rowgroup", "colgroup"}, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLTableCellElement", prop: "abbr", attr: "abbr", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLTableCellElement", prop: "align", attr: "align", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLTableCellElement", prop: "axis", attr: "axis", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLTableCellElement", prop: "height", attr: "height", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLTableCellElement", prop: "width", attr: "width", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLTableCellElement", prop: "ch", attr: "char", kind: refString, def: "", invalid: "", nullable: false, keywords: []string{}, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLTableCellElement", prop: "chOff", attr: "charoff", kind: refString, def: "", invalid: "", nullable: false, keywords: []string{}, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLTableCellElement", prop: "noWrap", attr: "noWrap", kind: refBool, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLTableCellElement", prop: "vAlign", attr: "vAlign", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLTableCellElement", prop: "bgColor", attr: "bgColor", kind: refString, def: "", invalid: "", nullable: false, keywords: []string{}, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: true, fallback: false, limitedDouble: false},
	{proto: "HTMLAnchorElement", prop: "target", attr: "target", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLAnchorElement", prop: "download", attr: "download", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLAnchorElement", prop: "ping", attr: "ping", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLAnchorElement", prop: "rel", attr: "rel", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLAnchorElement", prop: "relList", attr: "rel", kind: refTokenList, def: "", invalid: "", nullable: false, keywords: []string{}, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLAnchorElement", prop: "hreflang", attr: "hreflang", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLAnchorElement", prop: "type", attr: "type", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLAnchorElement", prop: "referrerPolicy", attr: "referrerPolicy", kind: refEnum, def: "", invalid: "", nullable: false, keywords: []string{"", "no-referrer", "no-referrer-when-downgrade", "same-origin", "origin", "strict-origin", "origin-when-cross-origin", "strict-origin-when-cross-origin", "unsafe-url"}, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLAnchorElement", prop: "href", attr: "href", kind: refURL, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLAnchorElement", prop: "coords", attr: "coords", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLAnchorElement", prop: "charset", attr: "charset", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLAnchorElement", prop: "name", attr: "name", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLAnchorElement", prop: "rev", attr: "rev", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLAnchorElement", prop: "shape", attr: "shape", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLDataElement", prop: "value", attr: "value", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLTimeElement", prop: "dateTime", attr: "dateTime", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
	{proto: "HTMLBRElement", prop: "clear", attr: "clear", kind: refString, def: "", invalid: "", nullable: false, keywords: nil, nonCanon: nil, min: 0, max: 0, treatNullAsEmpty: false, fallback: false, limitedDouble: false},
}
