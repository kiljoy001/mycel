package nodes

import (
	"fmt"
	"testing"
	"testing/quick"
)

func sameShape(a, b *Node) bool {
	if a == nil || b == nil {
		return a == b
	}
	if a == b || a.DomSubtree == b.DomSubtree {
		return false
	}
	if a.Type() != b.Type() || a.Data() != b.Data() {
		return false
	}
	if len(a.DomSubtree.Attr) != len(b.DomSubtree.Attr) {
		return false
	}
	for i := range a.DomSubtree.Attr {
		if a.DomSubtree.Attr[i] != b.DomSubtree.Attr[i] {
			return false
		}
	}
	if len(a.Children) != len(b.Children) {
		return false
	}
	for i := range a.Children {
		if b.Children[i].ParentNode() != b {
			return false
		}
		if !sameShape(a.Children[i], b.Children[i]) {
			return false
		}
	}
	return true
}

func TestPropertyDeepCloneIsIndependent(t *testing.T) {
	cfg := &quick.Config{MaxCount: 180}
	prop := func(seed int64) bool {
		root, all := randomTree(seed)
		root.SetAttr("id", fmt.Sprintf("id-%d", seed))
		if len(all) > 1 {
			all[1].SetAttr("class", "x")
		}

		cl := root.Clone(true)
		if !sameShape(root, cl) {
			return false
		}

		cl.SetAttr("id", "changed")
		if root.Attr("id") == "changed" {
			return false
		}

		if len(root.Children) > 0 && len(cl.Children) > 0 && root.Children[0] == cl.Children[0] {
			return false
		}
		return true
	}

	if err := quick.Check(prop, cfg); err != nil {
		t.Fatalf("property check failed: %v", err)
	}
}
