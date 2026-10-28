package layout

import "golang.org/x/text/unicode/bidi"

// visualOrderRunes returns the runes of s in visual order for the given base
// direction, using the Unicode bidirectional algorithm.
func visualOrderRunes(runes []rune, base bidi.Direction) []rune {
	if len(runes) == 0 {
		return runes
	}
	var p bidi.Paragraph
	if _, err := p.SetString(string(runes), bidi.DefaultDirection(base)); err != nil {
		return runes
	}
	ord, err := p.Order()
	if err != nil {
		return runes
	}
	out := make([]rune, 0, len(runes))
	for i := 0; i < ord.NumRuns(); i++ {
		r := ord.Run(i)
		start, end := r.Pos()
		if start < 0 || end > len(runes) || start >= end {
			continue
		}
		seg := runes[start:end]
		if r.Direction() == bidi.RightToLeft {
			for j := len(seg) - 1; j >= 0; j-- {
				out = append(out, seg[j])
			}
		} else {
			out = append(out, seg...)
		}
	}
	if len(out) != len(runes) {
		return runes
	}
	return out
}
