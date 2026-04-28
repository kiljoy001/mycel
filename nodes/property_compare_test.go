package nodes

import (
	"math/rand"
	"testing"
	"testing/quick"
)

func randomTree(seed int64) (*Node, []*Node) {
	r := rand.New(rand.NewSource(seed))
	root := makeElem("root")
	all := []*Node{root}
	total := r.Intn(20) + 2
	for i := 1; i < total; i++ {
		n := makeElem("n")
		p := all[r.Intn(len(all))]
		p.AppendChild(n)
		all = append(all, n)
	}
	return root, all
}

func TestPropertyCompareDocumentPositionReciprocal(t *testing.T) {
	cfg := &quick.Config{MaxCount: 200}
	prop := func(seed int64, a, b uint8) bool {
		_, all := randomTree(seed)
		na := all[int(a)%len(all)]
		nb := all[int(b)%len(all)]

		ab := na.CompareDocumentPosition(nb)
		ba := nb.CompareDocumentPosition(na)

		if na == nb {
			return ab == 0 && ba == 0
		}

		if ab&DOCUMENT_POSITION_DISCONNECTED != 0 || ba&DOCUMENT_POSITION_DISCONNECTED != 0 {
			return false
		}

		abPre := ab&DOCUMENT_POSITION_PRECEDING != 0
		abFol := ab&DOCUMENT_POSITION_FOLLOWING != 0
		baPre := ba&DOCUMENT_POSITION_PRECEDING != 0
		baFol := ba&DOCUMENT_POSITION_FOLLOWING != 0
		if abPre == abFol || baPre == baFol {
			return false
		}
		if abPre != baFol || abFol != baPre {
			return false
		}

		abCon := ab&DOCUMENT_POSITION_CONTAINS != 0
		abBy := ab&DOCUMENT_POSITION_CONTAINED_BY != 0
		baCon := ba&DOCUMENT_POSITION_CONTAINS != 0
		baBy := ba&DOCUMENT_POSITION_CONTAINED_BY != 0
		if abCon && abBy {
			return false
		}
		if baCon && baBy {
			return false
		}
		if abCon != baBy || abBy != baCon {
			return false
		}

		if na.Contains(nb) && !abBy {
			return false
		}
		if nb.Contains(na) && !abCon {
			return false
		}

		return true
	}

	if err := quick.Check(prop, cfg); err != nil {
		t.Fatalf("property check failed: %v", err)
	}
}
