package js

import (
	"fmt"
	"net/url"
	"reflect"
	"strings"

	"github.com/dop251/goja"
)

func (js *JS) initURLPrototypes(createProto func(string, *goja.Object) *goja.Object) {
	vm := js.Runtime

	// URLSearchParams Prototype
	uspProto := createProto("URLSearchParams", nil)

	uspProto.Set("append", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		name := call.Argument(0).String()
		value := call.Argument(1).String()
		u, _ := this.Get("__query").Export().([][2]string)
		u = append(u, [2]string{name, value})
		this.Set("__query", u)
		js.updateURLFromSearchParams(this)
		return goja.Undefined()
	})

	uspProto.Set("delete", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		name := call.Argument(0).String()
		u, _ := this.Get("__query").Export().([][2]string)
		newU := make([][2]string, 0)
		for _, pair := range u {
			if pair[0] != name {
				newU = append(newU, pair)
			}
		}
		this.Set("__query", newU)
		js.updateURLFromSearchParams(this)
		return goja.Undefined()
	})

	uspProto.Set("get", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		name := call.Argument(0).String()
		u, _ := this.Get("__query").Export().([][2]string)
		for _, pair := range u {
			if pair[0] == name {
				return vm.ToValue(pair[1])
			}
		}
		return goja.Null()
	})

	uspProto.Set("getAll", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		name := call.Argument(0).String()
		u, _ := this.Get("__query").Export().([][2]string)
		res := make([]string, 0)
		for _, pair := range u {
			if pair[0] == name {
				res = append(res, pair[1])
			}
		}
		return vm.ToValue(res)
	})

	uspProto.Set("has", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		name := call.Argument(0).String()
		u, _ := this.Get("__query").Export().([][2]string)
		for _, pair := range u {
			if pair[0] == name {
				return vm.ToValue(true)
			}
		}
		return vm.ToValue(false)
	})

	uspProto.Set("set", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		name := call.Argument(0).String()
		value := call.Argument(1).String()
		u, _ := this.Get("__query").Export().([][2]string)
		found := false
		newU := make([][2]string, 0)
		for _, pair := range u {
			if pair[0] == name {
				if !found {
					newU = append(newU, [2]string{name, value})
					found = true
				}
			} else {
				newU = append(newU, pair)
			}
		}
		if !found {
			newU = append(newU, [2]string{name, value})
		}
		this.Set("__query", newU)
		js.updateURLFromSearchParams(this)
		return goja.Undefined()
	})

	uspProto.Set("toString", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		u, _ := this.Get("__query").Export().([][2]string)
		// Standard USP.toString() DOES NOT necessarily sort (except sort() method is called).
		// We'll use manual build.
		var sb strings.Builder
		for i, pair := range u {
			if i > 0 {
				sb.WriteByte('&')
			}
			sb.WriteString(url.QueryEscape(pair[0]))
			sb.WriteByte('=')
			sb.WriteString(url.QueryEscape(pair[1]))
		}
		return vm.ToValue(sb.String())
	})

	uspProto.Set("toJSON", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		toString := uspProto.Get("toString")
		if callable, ok := goja.AssertFunction(toString); ok {
			val, _ := callable(this)
			return val
		}
		return vm.ToValue("")
	})

	uspProto.Set("entries", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		u, _ := this.Get("__query").Export().([][2]string)
		res := make([][]string, len(u))
		for i, pair := range u {
			res[i] = []string{pair[0], pair[1]}
		}
		return vm.ToValue(res)
	})

	uspProto.DefineAccessorProperty("size",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			this := call.This.ToObject(vm)
			u, _ := this.Get("__query").Export().([][2]string)
			return vm.ToValue(len(u))
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	createUSPIterator := func(this *goja.Object, kind string) goja.Value {
		u, _ := this.Get("__query").Export().([][2]string)
		idx := 0
		iter := vm.NewObject()
		iter.Set("next", func(call goja.FunctionCall) goja.Value {
			res := vm.NewObject()
			if idx < len(u) {
				var val goja.Value
				switch kind {
				case "keys":
					val = vm.ToValue(u[idx][0])
				case "values":
					val = vm.ToValue(u[idx][1])
				default: // entries
					val = vm.ToValue([]string{u[idx][0], u[idx][1]})
				}
				res.Set("value", val)
				res.Set("done", false)
				idx++
			} else {
				res.Set("value", goja.Undefined())
				res.Set("done", true)
			}
			return res
		})
		// Add Symbol.iterator to the iterator itself
		iter.Set(vm.Get("Symbol").ToObject(vm).Get("iterator").String(), func(call goja.FunctionCall) goja.Value {
			return iter
		})
		return iter
	}

	uspProto.Set("entries", func(call goja.FunctionCall) goja.Value {
		return createUSPIterator(call.This.ToObject(vm), "entries")
	})

	uspProto.Set("keys", func(call goja.FunctionCall) goja.Value {
		return createUSPIterator(call.This.ToObject(vm), "keys")
	})

	uspProto.Set("values", func(call goja.FunctionCall) goja.Value {
		return createUSPIterator(call.This.ToObject(vm), "values")
	})

	uspProto.Set("forEach", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		callback, ok := goja.AssertFunction(call.Argument(0))
		if !ok {
			panic(vm.NewTypeError("forEach: callback is not a function"))
		}
		thisArg := call.Argument(1)
		u, _ := this.Get("__query").Export().([][2]string)
		for _, pair := range u {
			callback(thisArg, vm.ToValue(pair[1]), vm.ToValue(pair[0]), this)
		}
		return goja.Undefined()
	})

	uspProto.Set("sort", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		u, _ := this.Get("__query").Export().([][2]string)
		// Sort by key
		for i := 0; i < len(u); i++ {
			for j := i + 1; j < len(u); j++ {
				if u[i][0] > u[j][0] {
					u[i], u[j] = u[j], u[i]
				}
			}
		}
		this.Set("__query", u)
		js.updateURLFromSearchParams(this)
		return goja.Undefined()
	})

	vm.Set("__uspProto", uspProto)
	vm.RunString(`
		__uspProto[Symbol.iterator] = __uspProto.entries;
		delete __uspProto;
	`)

	// URL Prototype
	urlProto := createProto("URL", nil)
	js.setupURLUtils(urlProto, func(obj *goja.Object) *url.URL {
		u, _ := obj.Get("__url").Export().(*url.URL)
		return u
	}, func(obj *goja.Object, u *url.URL) {
		obj.Set("__url", u)
		js.syncSearchParams(obj, u)
	})

	urlProto.DefineAccessorProperty("searchParams",
		vm.ToValue(func(call goja.FunctionCall) goja.Value {
			this := call.This.ToObject(vm)
			return this.Get("__searchParams")
		}), nil, goja.FLAG_TRUE, goja.FLAG_TRUE)

	urlProto.Set("toString", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		u, _ := this.Get("__url").Export().(*url.URL)
		if u == nil {
			return vm.ToValue("")
		}
		return vm.ToValue(u.String())
	})

	urlProto.Set("toJSON", func(call goja.FunctionCall) goja.Value {
		this := call.This.ToObject(vm)
		u, _ := this.Get("__url").Export().(*url.URL)
		if u == nil {
			return vm.ToValue("")
		}
		return vm.ToValue(u.String())
	})

	// Constructors
	vm.Set("URLSearchParams", func(call goja.ConstructorCall) *goja.Object {
		obj := call.This
		obj.SetPrototype(uspProto)
		var query [][2]string
		if len(call.Arguments) > 0 {
			arg := call.Arguments[0]
			if arg.ExportType().Kind() == reflect.String {
				s := arg.String()
				s = strings.TrimPrefix(s, "?")
				for _, part := range strings.Split(s, "&") {
					if part == "" {
						continue
					}
					idx := strings.Index(part, "=")
					if idx == -1 {
						k, _ := url.QueryUnescape(part)
						query = append(query, [2]string{k, ""})
					} else {
						k, _ := url.QueryUnescape(part[:idx])
						v, _ := url.QueryUnescape(part[idx+1:])
						query = append(query, [2]string{k, v})
					}
				}
			} else if arg.ExportType().Kind() == reflect.Slice {
				// sequence<sequence<USVString>>
				if slice, ok := arg.Export().([]interface{}); ok {
					for _, entry := range slice {
						if pair, ok := entry.([]interface{}); ok && len(pair) >= 2 {
							query = append(query, [2]string{fmt.Sprint(pair[0]), fmt.Sprint(pair[1])})
						} else if pair, ok := entry.([]string); ok && len(pair) >= 2 {
							query = append(query, [2]string{pair[0], pair[1]})
						}
					}
				}
			} else if arg.ExportType().Kind() == reflect.Map || arg.ExportType().Kind() == reflect.Ptr {
				// record<USVString, USVString> (or goja object)
				o := arg.ToObject(vm)
				for _, name := range o.Keys() {
					query = append(query, [2]string{name, o.Get(name).String()})
				}
			}
		}
		obj.Set("__query", query)
		return nil
	})

	vm.Set("URL", func(call goja.ConstructorCall) *goja.Object {
		if len(call.Arguments) == 0 {
			panic(vm.ToValue("TypeError: URL constructor: At least 1 argument required"))
		}
		uStr := call.Arguments[0].String()
		var base *url.URL
		if len(call.Arguments) > 1 {
			baseArg := call.Arguments[1]
			bStr := baseArg.String()
			if baseArg != nil && !goja.IsUndefined(baseArg) && !goja.IsNull(baseArg) {
				if obj := baseArg.ToObject(vm); obj != nil {
					if href := obj.Get("href"); href != nil && !goja.IsUndefined(href) && !goja.IsNull(href) {
						bStr = href.String()
					}
				}
			}
			var err error
			base, err = url.Parse(bStr)
			if err != nil {
				panic(vm.ToValue("TypeError: URL constructor: Invalid base URL"))
			}
		}

		u := parseURL(uStr, base)

		obj := call.This
		obj.SetPrototype(urlProto)
		obj.Set("__url", u)

		// Create SearchParams
		usp := vm.NewObject()
		usp.SetPrototype(uspProto)
		var query [][2]string
		// url.Values is sorted, but here we don't have the original order
		// since we parsed from a string?
		// Actually, we can get u.RawQuery and parse it manually.
		for _, part := range strings.Split(u.RawQuery, "&") {
			if part == "" {
				continue
			}
			idx := strings.Index(part, "=")
			if idx == -1 {
				k, _ := url.QueryUnescape(part)
				query = append(query, [2]string{k, ""})
			} else {
				k, _ := url.QueryUnescape(part[:idx])
				v, _ := url.QueryUnescape(part[idx+1:])
				query = append(query, [2]string{k, v})
			}
		}

		usp.Set("__query", query)
		usp.Set("__url_obj", obj) // Link back to update URL
		obj.Set("__searchParams", usp)

		return nil
	})

	urlCtor := vm.Get("URL").ToObject(vm)
	urlCtor.Set("canParse", func(call goja.FunctionCall) goja.Value {
		uStr := call.Argument(0).String()
		var base *url.URL
		if len(call.Arguments) > 1 {
			bStr := call.Arguments[1].String()
			var err error
			base, err = url.Parse(bStr)
			if err != nil {
				return vm.ToValue(false)
			}
		}
		u := parseURL(uStr, base)
		return vm.ToValue(u.Scheme != "")
	})

	urlCtor.Set("parse", func(call goja.FunctionCall) goja.Value {
		uStr := call.Argument(0).String()
		var base *url.URL
		if len(call.Arguments) > 1 {
			bStr := call.Arguments[1].String()
			var err error
			base, err = url.Parse(bStr)
			if err != nil {
				return goja.Null()
			}
		}
		u := parseURL(uStr, base)
		if u.Scheme == "" {
			return goja.Null()
		}

		obj := vm.NewObject()
		obj.SetPrototype(urlProto)
		obj.Set("__url", u)
		js.syncSearchParams(obj, u)
		return obj
	})
}

func (js *JS) hasQueryKey(q url.Values, key string) bool {
	if q == nil {
		return false
	}
	_, ok := q[key]
	return ok
}

func (js *JS) updateURLFromSearchParams(usp *goja.Object) {
	uObj := usp.Get("__url_obj")
	if uObj == nil || goja.IsUndefined(uObj) || goja.IsNull(uObj) {
		return
	}
	urlObj := uObj.ToObject(js.Runtime)
	u, ok := urlObj.Get("__url").Export().(*url.URL)
	if !ok || u == nil {
		return
	}
	q, _ := usp.Get("__query").Export().([][2]string)
	var sb strings.Builder
	for i, pair := range q {
		if i > 0 {
			sb.WriteByte('&')
		}
		sb.WriteString(url.QueryEscape(pair[0]))
		sb.WriteByte('=')
		sb.WriteString(url.QueryEscape(pair[1]))
	}
	u.RawQuery = sb.String()
}

func (js *JS) syncSearchParams(urlObj *goja.Object, u *url.URL) {
	uspVal := urlObj.Get("__searchParams")
	if uspVal == nil || goja.IsUndefined(uspVal) || goja.IsNull(uspVal) {
		return
	}
	usp := uspVal.ToObject(js.Runtime)
	var query [][2]string
	for _, part := range strings.Split(u.RawQuery, "&") {
		if part == "" {
			continue
		}
		idx := strings.Index(part, "=")
		if idx == -1 {
			k, _ := url.QueryUnescape(part)
			query = append(query, [2]string{k, ""})
		} else {
			k, _ := url.QueryUnescape(part[:idx])
			v, _ := url.QueryUnescape(part[idx+1:])
			query = append(query, [2]string{k, v})
		}
	}
	usp.Set("__query", query)
}

func (js *JS) stripURLChars(s string) string {
	return stripURLChars(s)
}

func isSpecialScheme(scheme string) bool {
	switch scheme {
	case "http", "https", "ws", "wss", "ftp":
		return true
	}
	return false
}

func parseURL(input string, base *url.URL) *url.URL {
	// Strip newlines, tabs, and carriage returns per URL spec
	input = stripURLChars(input)

	var u *url.URL
	var parseErr error

	if base != nil {
		// Parse the input first
		u, parseErr = url.Parse(input)
		if parseErr != nil {
			return &url.URL{}
		}

		// Check if this is a scheme-only URL like "http:foo.com"
		// Go parses this as opaque, but URL spec says it should be a relative path
		// when the opaque part doesn't start with //
		if u.Opaque != "" && isSpecialScheme(u.Scheme) {
			colonIdx := strings.Index(input, ":")
			relPath := input[colonIdx+1:]
			if relPath == "" {
				u = base
			} else if strings.HasPrefix(relPath, "//") {
				// Authority pattern like "http://foo.com"
				u.Opaque = ""
				remaining := relPath[2:]
				if slashIdx := strings.Index(remaining, "/"); slashIdx != -1 {
					u.Host = remaining[:slashIdx]
					u.Path = remaining[slashIdx:]
				} else {
					u.Host = remaining
					u.Path = "/"
				}
			} else if strings.HasPrefix(relPath, "/") {
				// Path-only like "http:/foo" - keep as path
				u.Opaque = ""
				u.Path = relPath
			} else {
				// Opaque path like "http:foo.com" - treat as relative path
				// Go's ResolveReference doesn't handle this correctly,
				// so we need to do it manually
				u.Opaque = ""
				u.Scheme = ""
				u.Path = relPath
				resolved := base.ResolveReference(u)
				resolved.Scheme = base.Scheme
				u = resolved
			}
		} else {
			u = base.ResolveReference(u)
		}
	} else {
		u, parseErr = url.Parse(input)
		if parseErr != nil {
			return &url.URL{}
		}
	}

	// Handle special cases per URL spec

	// 1. If scheme is special and path is empty, set to "/"
	if u.Path == "" && isSpecialScheme(u.Scheme) {
		u.Path = "/"
	}

	// 2. Handle port normalization - strip leading zeros
	if port := u.Port(); port != "" {
		// Strip leading zeros
		port = strings.TrimLeft(port, "0")
		if port == "" {
			port = "0"
		}
		host := u.Hostname()
		u.Host = host + ":" + port
	}

	// 3. Handle IPv6 addresses in brackets
	// Go parses them correctly, but we need to ensure they're handled in origin

	return u
}

func computeOrigin(u *url.URL) string {
	if u.Opaque != "" {
		return "null"
	}
	if u.Scheme == "file" {
		return "null"
	}
	if u.Scheme == "http" || u.Scheme == "https" || u.Scheme == "ws" || u.Scheme == "wss" || u.Scheme == "ftp" {
		host := u.Hostname()
		port := u.Port()
		if port != "" {
			defaultPort := ""
			switch u.Scheme {
			case "http", "ws":
				defaultPort = "80"
			case "https", "wss":
				defaultPort = "443"
			case "ftp":
				defaultPort = "21"
			}
			if port != defaultPort {
				return u.Scheme + "://" + host + ":" + port
			}
		}
		return u.Scheme + "://" + host
	}
	return "null"
}

func (js *JS) setupURLUtils(proto *goja.Object, getter func(*goja.Object) *url.URL, changer func(*goja.Object, *url.URL)) {
	vm := js.Runtime

	defineProperty := func(name string, fieldGetter func(*url.URL) string, fieldSetter func(*url.URL, string)) {
		proto.DefineAccessorProperty(name,
			vm.ToValue(func(call goja.FunctionCall) goja.Value {
				this := call.This.ToObject(vm)
				u := getter(this)
				if u == nil {
					return goja.Undefined()
				}
				return vm.ToValue(fieldGetter(u))
			}),
			vm.ToValue(func(call goja.FunctionCall) goja.Value {
				this := call.This.ToObject(vm)
				u := getter(this)
				if u != nil {
					fieldSetter(u, call.Argument(0).String())
					changer(this, u)
				}
				return goja.Undefined()
			}), goja.FLAG_TRUE, goja.FLAG_TRUE)
	}

	defineProperty("href", func(u *url.URL) string {
		s := u.String()
		s = strings.ReplaceAll(s, "%28", "(")
		s = strings.ReplaceAll(s, "%29", ")")
		return s
	}, func(u *url.URL, v string) {
		if next, err := url.Parse(stripURLChars(v)); err == nil {
			*u = *next
			if u.Path == "" && (u.Scheme == "http" || u.Scheme == "https" || u.Scheme == "ws" || u.Scheme == "wss" || u.Scheme == "ftp") {
				u.Path = "/"
			}
		}
	})

	defineProperty("protocol", func(u *url.URL) string { return u.Scheme + ":" }, func(u *url.URL, v string) {
		u.Scheme = strings.TrimSuffix(v, ":")
	})

	defineProperty("username", func(u *url.URL) string {
		if u.User != nil {
			return u.User.Username()
		}
		return ""
	}, func(u *url.URL, v string) {
		if u.User != nil {
			p, ok := u.User.Password()
			if ok {
				u.User = url.UserPassword(v, p)
			} else {
				u.User = url.User(v)
			}
		} else {
			u.User = url.User(v)
		}
	})

	defineProperty("password", func(u *url.URL) string {
		if u.User != nil {
			p, _ := u.User.Password()
			return p
		}
		return ""
	}, func(u *url.URL, v string) {
		if u.User != nil {
			u.User = url.UserPassword(u.User.Username(), v)
		} else {
			u.User = url.UserPassword("", v)
		}
	})

	defineProperty("host", func(u *url.URL) string { return u.Host }, func(u *url.URL, v string) {
		u.Host = v
	})

	defineProperty("hostname", func(u *url.URL) string {
		host := u.Host
		if i := strings.Index(host, ":"); i != -1 {
			return host[:i]
		}
		return host
	}, func(u *url.URL, v string) {
		if i := strings.Index(u.Host, ":"); i != -1 {
			u.Host = v + u.Host[i:]
		} else {
			u.Host = v
		}
	})

	defineProperty("port", func(u *url.URL) string {
		host := u.Host
		if i := strings.Index(host, ":"); i != -1 {
			return host[i+1:]
		}
		return ""
	}, func(u *url.URL, v string) {
		hostname := u.Host
		if i := strings.Index(hostname, ":"); i != -1 {
			hostname = hostname[:i]
		}
		if v == "" {
			u.Host = hostname
		} else {
			u.Host = hostname + ":" + v
		}
	})

	defineProperty("pathname", func(u *url.URL) string {
		p := u.EscapedPath()
		if p == "" {
			return "/"
		}
		if !strings.HasPrefix(p, "/") {
			return "/" + p
		}
		return p
	}, func(u *url.URL, v string) {
		if !strings.HasPrefix(v, "/") {
			v = "/" + v
		}
		u.Path = v
	})

	defineProperty("search", func(u *url.URL) string {
		if u.RawQuery == "" {
			return ""
		}
		return "?" + u.RawQuery
	}, func(u *url.URL, v string) {
		u.RawQuery = strings.TrimPrefix(v, "?")
	})

	defineProperty("hash", func(u *url.URL) string {
		if u.Fragment == "" {
			return ""
		}
		return "#" + u.Fragment
	}, func(u *url.URL, v string) {
		u.Fragment = strings.TrimPrefix(v, "#")
	})

	defineProperty("origin", func(u *url.URL) string {
		return computeOrigin(u)
	}, func(u *url.URL, v string) {}) // Read-only
}

// stripURLChars removes ASCII tab/LF/CR anywhere in the input and trims
// leading/trailing C0 controls and spaces, as the URL parser does.
func stripURLChars(s string) string {
	var sb strings.Builder
	for _, r := range s {
		if r == '\n' || r == '\r' || r == '\t' {
			continue
		}
		sb.WriteRune(r)
	}
	out := sb.String()
	start := 0
	for start < len(out) && out[start] <= 0x20 {
		start++
	}
	end := len(out)
	for end > start && out[end-1] <= 0x20 {
		end--
	}
	return out[start:end]
}
