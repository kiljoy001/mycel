package nodes

import (
	"testing"
	"testing/quick"

	"golang.org/x/net/html"
)

func makeElem(tag string) *Node {
	return &Node{
		DomSubtree: &html.Node{
			Type: html.ElementNode,
			Data: tag,
		},
		Children: make([]*Node, 0),
	}
}

func moveBeforeModel(xs []*Node, srcIdx, dstIdx int) []*Node {
	if srcIdx == dstIdx || srcIdx < 0 || srcIdx >= len(xs) || dstIdx < 0 || dstIdx >= len(xs) {
		return xs
	}
	src := xs[srcIdx]
	xs = append(xs[:srcIdx], xs[srcIdx+1:]...)
	if srcIdx < dstIdx {
		dstIdx--
	}
	prefix := append([]*Node{}, xs[:dstIdx]...)
	prefix = append(prefix, src)
	return append(prefix, xs[dstIdx:]...)
}

func assertTreeInvariant(parent *Node, model []*Node) bool {
	if len(parent.Children) != len(model) {
		return false
	}
	seen := make(map[*Node]bool, len(model))
	for i := range model {
		if parent.Children[i] != model[i] {
			return false
		}
		if parent.Children[i].ParentNode() != parent {
			return false
		}
		if seen[parent.Children[i]] {
			return false
		}
		seen[parent.Children[i]] = true
	}

	i := 0
	for c := parent.DomSubtree.FirstChild; c != nil; c = c.NextSibling {
		if i >= len(model) || c != model[i].DomSubtree {
			return false
		}
		i++
	}
	if i != len(model) {
		return false
	}

	if len(model) == 0 {
		return parent.DomSubtree.LastChild == nil
	}
	return parent.DomSubtree.LastChild == model[len(model)-1].DomSubtree
}

func TestPropertyTreeMutationsKeepConsistency(t *testing.T) {
	cfg := &quick.Config{MaxCount: 200}
	prop := func(seed uint8, ops []uint8) bool {
		count := int(seed%8) + 1
		parent := makeElem("div")

		model := make([]*Node, 0, count)
		for i := 0; i < count; i++ {
			child := makeElem("span")
			parent.AppendChild(child)
			model = append(model, child)
		}
		if !assertTreeInvariant(parent, model) {
			return false
		}

		for step, op := range ops {
			if step > 80 {
				break
			}
			if len(model) == 0 {
				return false
			}
			switch op % 3 {
			case 0:
				if len(model) < 2 {
					continue
				}
				srcIdx := int((op >> 2) % uint8(len(model)))
				dstIdx := int((op >> 5) % uint8(len(model)))
				if srcIdx == dstIdx {
					continue
				}
				parent.InsertBefore(model[srcIdx], model[dstIdx])
				model = moveBeforeModel(model, srcIdx, dstIdx)
			case 1:
				idx := int((op >> 1) % uint8(len(model)))
				n := model[idx]
				parent.RemoveChild(n)
				model = append(model[:idx], model[idx+1:]...)
				parent.AppendChild(n)
				model = append(model, n)
			case 2:
				idx := int((op >> 3) % uint8(len(model)))
				n := model[idx]
				parent.AppendChild(n)
				model = append(model[:idx], model[idx+1:]...)
				model = append(model, n)
			}
			if !assertTreeInvariant(parent, model) {
				return false
			}
		}
		return true
	}

	if err := quick.Check(prop, cfg); err != nil {
		t.Fatalf("property check failed: %v", err)
	}
}
