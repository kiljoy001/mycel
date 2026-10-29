package layout

import (
	"math"
	"sort"
	"strconv"
	"strings"

	"github.com/psilva261/mycel/nodes"
)

// HitTest returns the deepest box containing the point, honouring document
// order (later siblings paint on top).
func HitTest(b *Box, x, y float64) *Box {
	if b == nil {
		return nil
	}
	kids := paintOrder(b.Children)
	for i := len(kids) - 1; i >= 0; i-- {
		if hit := HitTest(kids[i], x, y); hit != nil {
			return hit
		}
	}
	if boxContains(b, x, y) {
		return b
	}
	return nil
}

func boxContains(b *Box, x, y float64) bool {
	if b == nil {
		return false
	}
	if len(b.Fragments) > 0 {
		for _, r := range b.Fragments {
			if x >= float64(r.Min.X) && x <= float64(r.Max.X) && y >= float64(r.Min.Y) && y <= float64(r.Max.Y) {
				return true
			}
		}
		return false
	}
	r := b.Rect
	return x >= float64(r.Min.X) && x <= float64(r.Max.X) && y >= float64(r.Min.Y) && y <= float64(r.Max.Y)
}

// CaretHit resolves a point to a text node and character offset.
func CaretHit(b *Box, x, y float64) (*nodes.Node, int, bool) {
	hit := HitTest(b, x, y)
	for hit != nil {
		if hit.Kind == Text && hit.Node != nil && len(hit.Fragments) > 0 {
			for _, r := range hit.Fragments {
				if y < float64(r.Min.Y) || y > float64(r.Max.Y) {
					continue
				}
				text := []rune(hit.Node.Data())
				if len(text) == 0 || r.Dx() <= 0 {
					return hit.Node, 0, true
				}
				off := int(math.Round((x - float64(r.Min.X)) / (float64(r.Dx()) / float64(len(text)))))
				if off < 0 {
					off = 0
				}
				if off > len(text) {
					off = len(text)
				}
				return hit.Node, off, true
			}
			return hit.Node, 0, true
		}
		if hit.Node == nil {
			return nil, 0, false
		}
		return hit.Node, 0, true
	}
	return nil, 0, false
}

// paintOrder returns children sorted back-to-front: negative z-index first,
// then in-flow content, then positioned z-index 0/auto, then positive z-index.
func paintOrder(children []*Box) []*Box {
	out := append([]*Box(nil), children...)
	key := func(b *Box) (int, int) {
		if b.Style.Position == "static" {
			return 1, 0
		}
		z := 0
		if b.Node != nil {
			raw := strings.TrimSpace(b.Node.Css("z-index"))
			if raw != "" && raw != "auto" {
				if v, err := strconv.Atoi(raw); err == nil {
					z = v
				}
			}
		}
		switch {
		case z < 0:
			return 0, z
		case z == 0:
			return 2, 0
		default:
			return 3, z
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		bi, zi := key(out[i])
		bj, zj := key(out[j])
		if bi != bj {
			return bi < bj
		}
		return zi < zj
	})
	return out
}
