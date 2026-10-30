package js

import (
	"strings"

	"github.com/dop251/goja"
	"github.com/psilva261/mycel/nodes"
	"golang.org/x/net/html"
)

// inAtomicMove reports whether an atomic moveBefore() is currently reordering
// nodes. Atomic moves do not run the normal remove/insert side effects such as
// cancelling resource loads or clearing nonce content attributes.
func (js *JS) inAtomicMove() bool {
	js.mu.Lock()
	defer js.mu.Unlock()
	return js.atomicMove > 0
}

func (js *JS) beginAtomicMove() {
	js.mu.Lock()
	js.atomicMove++
	js.mu.Unlock()
}

func (js *JS) endAtomicMove() {
	js.mu.Lock()
	if js.atomicMove > 0 {
		js.atomicMove--
	}
	js.mu.Unlock()
}

// clearNonceAttributes clears the nonce content attribute of every element in
// the subtree, matching the HTML nonce hiding insertion steps.
func clearNonceAttributes(n *nodes.Node) {
	if n == nil {
		return
	}
	if n.Type() == html.ElementNode && n.HasAttr("nonce") {
		n.SetAttr("nonce", "")
	}
	for _, c := range n.Children {
		clearNonceAttributes(c)
	}
}

// nearestSelect returns the closest <select> ancestor of n, if any.
func nearestSelect(n *nodes.Node) *nodes.Node {
	for cur := n; cur != nil; cur = cur.ParentNode() {
		if cur.Type() == html.ElementNode && strings.EqualFold(cur.Data(), "select") {
			return cur
		}
	}
	return nil
}

// selectOptionList returns the options belonging to sel in tree order.
func selectOptionList(sel *nodes.Node) []*nodes.Node {
	if sel == nil {
		return nil
	}
	var out []*nodes.Node
	var walk func(*nodes.Node)
	walk = func(n *nodes.Node) {
		for _, c := range n.Children {
			if c.Type() != html.ElementNode {
				continue
			}
			tag := strings.ToLower(c.Data())
			if tag == "select" {
				continue
			}
			if tag == "option" {
				out = append(out, c)
				continue
			}
			walk(c)
		}
	}
	walk(sel)
	return out
}

// optionSelectedness computes the selectedness of an option element.
func (js *JS) optionSelectedness(opt *nodes.Node) bool {
	if opt == nil {
		return false
	}
	js.mu.Lock()
	if v, ok := js.optionSelected[opt]; ok {
		js.mu.Unlock()
		return v
	}
	js.mu.Unlock()
	if opt.HasAttr("selected") {
		return true
	}
	if sel := nearestSelect(opt); sel != nil && !sel.HasAttr("multiple") && !selectHasDisplaySize(sel) {
		explicit := false
		for _, o := range selectOptionList(sel) {
			if o.HasAttr("selected") {
				explicit = true
				break
			}
			js.mu.Lock()
			_, ok := js.optionSelected[o]
			js.mu.Unlock()
			if ok {
				explicit = true
				break
			}
		}
		if !explicit {
			opts := selectOptionList(sel)
			return len(opts) > 0 && opts[0] == opt
		}
	}
	return false
}

// selectHasSelectednessState reports whether any option in sel has had its
// selectedness materialized (by user/script selection or structural changes).
func (js *JS) selectHasSelectednessState(sel *nodes.Node) bool {
	js.mu.Lock()
	defer js.mu.Unlock()
	for _, o := range selectOptionList(sel) {
		if _, ok := js.optionSelected[o]; ok {
			return true
		}
	}
	return false
}

func (js *JS) setOptionSelectedness(opt *nodes.Node, selected bool) {
	js.stylesDirty = true
	if opt == nil {
		return
	}
	js.mu.Lock()
	if js.optionSelected == nil {
		js.optionSelected = make(map[*nodes.Node]bool)
	}
	js.optionSelected[opt] = selected
	js.mu.Unlock()
}

// materializeSelect records the computed selectedness of every option in sel
// so that a subsequent structural change does not lose it.
func (js *JS) materializeSelect(sel *nodes.Node) {
	for _, opt := range selectOptionList(sel) {
		js.setOptionSelectedness(opt, js.optionSelectedness(opt))
	}
}

// resetSelect applies the single-selection invariant to sel: when nothing is
// selected the first option becomes selected, and when several options are
// selected only the preferred (or first) one stays selected.
func (js *JS) resetSelect(sel *nodes.Node, preferred *nodes.Node) {
	if sel == nil {
		return
	}
	opts := selectOptionList(sel)
	if len(opts) == 0 {
		return
	}
	var selected []*nodes.Node
	for _, opt := range opts {
		if js.optionSelectedness(opt) {
			selected = append(selected, opt)
		}
	}
	if len(selected) == 0 {
		if sel.HasAttr("multiple") || selectHasDisplaySize(sel) {
			return
		}
		for _, opt := range opts {
			if !opt.HasAttr("disabled") {
				js.setOptionSelectedness(opt, true)
				return
			}
		}
		return
	}
	if len(selected) > 1 {
		keep := selected[0]
		if preferred != nil {
			for _, o := range selected {
				if o == preferred || nodeContains(preferred, o) {
					keep = o
					break
				}
			}
		}
		for _, o := range selected {
			if o != keep {
				js.setOptionSelectedness(o, false)
			}
		}
	}
}

// descendantOptions returns the option elements contained in n.
func descendantOptions(n *nodes.Node) []*nodes.Node {
	if n == nil {
		return nil
	}
	if n.Type() == html.ElementNode && strings.EqualFold(n.Data(), "option") {
		return []*nodes.Node{n}
	}
	var out []*nodes.Node
	for _, c := range n.Children {
		out = append(out, descendantOptions(c)...)
	}
	return out
}

// subtreeHasOption reports whether n contains an option element.
func subtreeHasOption(n *nodes.Node) bool {
	return len(descendantOptions(n)) > 0
}

// updateSelectAfterRemoval maintains selectedness after a subtree that may
// contain options has been removed from parent at position idx.
func (js *JS) updateSelectAfterRemoval(parent, child *nodes.Node, idx int) {
	sel := nearestSelect(parent)
	if sel == nil {
		return
	}
	js.materializeSelect(sel)
	removed := descendantOptions(child)
	if len(removed) > 0 {
		firstWasRemoved := true
		for i := 0; i < idx && i < len(sel.Children); i++ {
			if subtreeHasOption(sel.Children[i]) {
				firstWasRemoved = false
				break
			}
		}
		for i, opt := range removed {
			js.mu.Lock()
			_, explicit := js.optionSelected[opt]
			js.mu.Unlock()
			if explicit {
				continue
			}
			switch {
			case opt.HasAttr("selected"):
				js.setOptionSelectedness(opt, true)
			case firstWasRemoved && i == 0:
				js.setOptionSelectedness(opt, true)
			default:
				js.setOptionSelectedness(opt, false)
			}
		}
		js.resetSelect(sel, nil)
	}
	js.resetSelect(sel, nil)
}

// updateSelectAfterInsertion maintains selectedness after child has been
// inserted into parent.
func (js *JS) updateSelectAfterInsertion(parent, child *nodes.Node) {
	sel := nearestSelect(parent)
	if sel == nil {
		return
	}
	js.materializeSelect(sel)
	js.resetSelect(sel, child)
}

// assignedNodesForSlot implements the slot assignment algorithm for slot.
func assignedNodesForSlot(slot *nodes.Node, elementsOnly, flatten bool) []*nodes.Node {
	if slot == nil {
		return nil
	}
	var root *nodes.Node
	for cur := slot.ParentNode(); cur != nil; cur = cur.ParentNode() {
		if cur.IsShadowRoot() {
			root = cur
			break
		}
	}
	var out []*nodes.Node
	if root != nil && root.ShadowHost != nil {
		name := slot.Attr("name")
		for _, c := range root.ShadowHost.Children {
			if c.Attr("slot") != name {
				continue
			}
			if c.Type() != html.ElementNode {
				if elementsOnly || strings.TrimSpace(c.Data()) == "" {
					continue
				}
				out = append(out, c)
				continue
			}
			out = append(out, c)
		}
	}
	if len(out) > 0 {
		if !flatten {
			return out
		}
		var flat []*nodes.Node
		for _, c := range out {
			if c.Type() == html.ElementNode && strings.EqualFold(c.Data(), "slot") {
				var r *nodes.Node
				for cur := c.ParentNode(); cur != nil; cur = cur.ParentNode() {
					if cur.IsShadowRoot() {
						r = cur
						break
					}
				}
				if r != nil {
					flat = append(flat, assignedNodesForSlot(c, elementsOnly, true)...)
					continue
				}
			}
			flat = append(flat, c)
		}
		return flat
	}
	if !flatten {
		return nil
	}
	if slot.ParentNode() == nil {
		return nil
	}
	var addFallback func(*nodes.Node)
	addFallback = func(parent *nodes.Node) {
		for _, c := range parent.Children {
			if c.Type() == html.ElementNode && strings.EqualFold(c.Data(), "slot") {
				out = append(out, assignedNodesForSlot(c, elementsOnly, true)...)
				continue
			}
			if c.Type() != html.ElementNode {
				if elementsOnly || strings.TrimSpace(c.Data()) == "" {
					continue
				}
			}
			out = append(out, c)
		}
	}
	addFallback(slot)
	return out
}

// slotAssignmentSignature captures the current assignment of a slot so that
// slotchange events can be fired only when the assignment actually changes.
func slotAssignmentSignature(slot *nodes.Node) string {
	var b strings.Builder
	for _, n := range assignedNodesForSlot(slot, false, false) {
		b.WriteString("a")
		b.WriteString(n.Data())
		b.WriteByte(':')
		b.WriteString(n.InnerText())
		b.WriteByte('|')
	}
	for _, c := range slot.Children {
		b.WriteString("c")
		b.WriteString(c.Data())
		b.WriteByte(':')
		b.WriteString(c.InnerText())
		b.WriteByte('|')
	}
	return b.String()
}

// refreshSlotSignatures fires slotchange for every slot whose assigned nodes
// changed since the last observation.
func (js *JS) refreshSlotSignatures(extra *nodes.Node) {
	roots := js.shadowRootsSnapshot()
	js.mu.Lock()
	if js.slotSignatures == nil {
		js.slotSignatures = make(map[*nodes.Node]string)
	}
	js.mu.Unlock()
	var changed []*nodes.Node
	seen := make(map[*nodes.Node]bool)
	var walk func(*nodes.Node)
	walk = func(n *nodes.Node) {
		if n == nil {
			return
		}
		if n.Type() == html.ElementNode && strings.EqualFold(n.Data(), "slot") {
			if seen[n] {
				return
			}
			seen[n] = true
			sig := slotAssignmentSignature(n)
			js.mu.Lock()
			prev, seen := js.slotSignatures[n]
			js.slotSignatures[n] = sig
			js.mu.Unlock()
			if seen && prev != sig {
				changed = append(changed, n)
			}
		}
		for _, c := range n.Children {
			walk(c)
		}
	}
	for _, sr := range roots {
		walk(sr)
	}
	if extra != nil {
		walk(extra)
	}
	for _, slot := range changed {
		slot := slot
		js.QueueMicrotask(func() {
			js.dispatchSlotChange(slot)
		})
	}
}

func (js *JS) dispatchSlotChange(slot *nodes.Node) {
	if slot == nil {
		return
	}
	vm := js.Runtime
	ev := vm.NewObject()
	ev.SetPrototype(js.protos["Event"])
	ev.Set("_type", "slotchange")
	ev.Set("_target", js.wrapNode(slot))
	ev.Set("_isTrusted", true)
	ev.Set("_bubbles", true)
	ev.Set("_cancelable", false)
	ev.Set("_defaultPrevented", false)
	ev.Set("_initialized", true)
	js.dispatchEventJS(goja.FunctionCall{This: js.wrapNode(slot), Arguments: []goja.Value{ev}})
}

// releasePointerCaptureIn releases pointer captures held by nodes in the
// subtree, as required when a captured element is disconnected.
func (js *JS) releasePointerCaptureIn(n *nodes.Node) {
	if n == nil {
		return
	}
	js.mu.Lock()
	if len(js.pointerCapture) == 0 {
		js.mu.Unlock()
		return
	}
	for id, node := range js.pointerCapture {
		if node == n || nodeContains(n, node) {
			delete(js.pointerCapture, id)
		}
	}
	js.mu.Unlock()
	for _, c := range n.Children {
		js.releasePointerCaptureIn(c)
	}
}

// fireFullscreenChange dispatches a fullscreenchange event on the document.
func (js *JS) fireFullscreenChange() {
	if js.Document == nil {
		return
	}
	js.TriggerEvent(js.Document, "fullscreenchange")
}

func selectHasDisplaySize(sel *nodes.Node) bool {
	if sel == nil {
		return false
	}
	raw := strings.TrimSpace(sel.Attr("size"))
	if raw == "" {
		return false
	}
	n := 0
	for _, r := range raw {
		if r < '0' || r > '9' {
			return false
		}
		n = n*10 + int(r-'0')
	}
	return n > 1
}
