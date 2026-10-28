package js

import (
	"strings"

	"github.com/dop251/goja"
	"github.com/psilva261/mycel/nodes"
	"golang.org/x/net/html"
)

// sanitizerElementRule holds per-element attribute rules from a Sanitizer
// configuration.
type sanitizerElementRule struct {
	attributes       map[string]bool
	removeAttributes map[string]bool
}

// streamSanitizer is a snapshot of the Sanitizer used by one streaming parse.
type streamSanitizer struct {
	allowAll            bool
	removeElements      map[string]bool
	replaceWithChildren map[string]bool
	elements            map[string]*sanitizerElementRule
	hasElements         bool
	attributes          map[string]bool
	removeAttributes    map[string]bool
}

func sanitizerStringSet(obj *goja.Object, key string) (map[string]bool, bool) {
	if obj == nil {
		return nil, false
	}
	v := obj.Get(key)
	if v == nil || goja.IsUndefined(v) || goja.IsNull(v) {
		return nil, false
	}
	list, ok := v.Export().([]interface{})
	if !ok {
		return nil, true
	}
	set := make(map[string]bool, len(list))
	for _, item := range list {
		if s, ok := item.(string); ok {
			set[strings.ToLower(s)] = true
		}
	}
	return set, true
}

// sanitizerConfigFromValue normalizes a JS sanitizer (either a plain
// configuration object or a Sanitizer instance with __config).
func sanitizerConfigFromValue(vm *goja.Runtime, v goja.Value) *streamSanitizer {
	if v == nil || goja.IsUndefined(v) || goja.IsNull(v) {
		return nil
	}
	obj, ok := v.(*goja.Object)
	if !ok {
		return nil
	}
	if cfg := obj.Get("__config"); cfg != nil && !goja.IsUndefined(cfg) && !goja.IsNull(cfg) {
		if c, ok := cfg.(*goja.Object); ok {
			obj = c
		}
	}
	cfg := &streamSanitizer{}
	if v := obj.Get("allowAll"); v != nil && !goja.IsUndefined(v) && !goja.IsNull(v) && v.ToBoolean() {
		cfg.allowAll = true
	}
	cfg.removeElements, _ = sanitizerStringSet(obj, "removeElements")
	cfg.replaceWithChildren, _ = sanitizerStringSet(obj, "replaceWithChildrenElements")
	cfg.attributes, _ = sanitizerStringSet(obj, "attributes")
	cfg.removeAttributes, _ = sanitizerStringSet(obj, "removeAttributes")

	if ev := obj.Get("elements"); ev != nil && !goja.IsUndefined(ev) && !goja.IsNull(ev) {
		cfg.hasElements = true
		cfg.elements = make(map[string]*sanitizerElementRule)
		if arr, ok := ev.Export().([]interface{}); ok {
			for _, item := range arr {
				switch entry := item.(type) {
				case string:
					cfg.elements[strings.ToLower(entry)] = &sanitizerElementRule{}
				case map[string]interface{}:
					name, _ := entry["name"].(string)
					if name == "" {
						continue
					}
					rule := &sanitizerElementRule{}
					if list, ok := entry["attributes"].([]interface{}); ok {
						rule.attributes = make(map[string]bool)
						for _, a := range list {
							if s, ok := a.(string); ok {
								rule.attributes[strings.ToLower(s)] = true
							}
						}
					}
					if list, ok := entry["removeAttributes"].([]interface{}); ok {
						rule.removeAttributes = make(map[string]bool)
						for _, a := range list {
							if s, ok := a.(string); ok {
								rule.removeAttributes[strings.ToLower(s)] = true
							}
						}
					}
					cfg.elements[strings.ToLower(name)] = rule
				}
			}
		}
	}
	return cfg
}

func (cfg *streamSanitizer) elementAllowed(name string) bool {
	if cfg.allowAll || !cfg.hasElements {
		return true
	}
	_, ok := cfg.elements[name]
	return ok
}

func (cfg *streamSanitizer) attributeAllowed(element, attr string) bool {
	attr = strings.ToLower(attr)
	if cfg.removeAttributes[attr] {
		return false
	}
	if cfg.attributes != nil && !cfg.attributes[attr] {
		return false
	}
	if rule := cfg.elements[element]; rule != nil {
		if rule.removeAttributes[attr] {
			return false
		}
		if rule.attributes != nil && !rule.attributes[attr] {
			return false
		}
	}
	return true
}

// sanitizeNodes filters parsed stream content in place.
func (cfg *streamSanitizer) sanitize(parent *nodes.Node) {
	if parent == nil {
		return
	}
	for _, child := range append([]*nodes.Node(nil), parent.Children...) {
		if child.Type() == html.CommentNode {
			parent.RemoveChild(child)
			continue
		}
		if child.Type() != html.ElementNode {
			continue
		}
		name := strings.ToLower(child.Data())
		if cfg.removeElements[name] || !cfg.elementAllowed(name) {
			parent.RemoveChild(child)
			continue
		}
		idx := indexOfChild(parent, child)
		cfg.sanitizeAttributes(child)
		cfg.sanitize(child)
		if cfg.replaceWithChildren[name] {
			if name == "template" {
				// Replacing a template with its children must not move the
				// inert contents into the document.
				parent.RemoveChild(child)
				continue
			}
			children := append([]*nodes.Node(nil), child.Children...)
			for _, c := range children {
				child.RemoveChild(c)
			}
			parent.RemoveChild(child)
			if idx > len(parent.Children) {
				idx = len(parent.Children)
			}
			for i, c := range children {
				parent.InsertBefore(c, childAt(parent, idx+i))
			}
		}
	}
}

func indexOfChild(parent, child *nodes.Node) int {
	for i, c := range parent.Children {
		if c == child {
			return i
		}
	}
	return len(parent.Children)
}

func childAt(parent *nodes.Node, idx int) *nodes.Node {
	if idx < 0 || idx >= len(parent.Children) {
		return nil
	}
	return parent.Children[idx]
}

func (cfg *streamSanitizer) sanitizeAttributes(n *nodes.Node) {
	name := strings.ToLower(n.Data())
	for _, attr := range append([]html.Attribute(nil), n.DomSubtree.Attr...) {
		if attr.Namespace != "" {
			continue
		}
		if !cfg.attributeAllowed(name, attr.Key) {
			n.RemoveAttribute(attr.Key)
		}
	}
}
