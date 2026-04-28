package style

import (
	"strings"
)

func (cs Map) BorderRadius() (tl, tr, br, bl float64) {
	tl, _, _ = ParseLength(&cs, cs.Css("border-top-left-radius"))
	tr, _, _ = ParseLength(&cs, cs.Css("border-top-right-radius"))
	br, _, _ = ParseLength(&cs, cs.Css("border-bottom-right-radius"))
	bl, _, _ = ParseLength(&cs, cs.Css("border-bottom-left-radius"))
	return
}

func expandBorderRadiusShorthand(d Declaration) []Declaration {
	parts := strings.Fields(d.Val)
	if len(parts) == 0 {
		return nil
	}
	// For now, only support the first set of radii (circular)
	// and ignore the slash for elliptical radii.
	cleanParts := make([]string, 0)
	for _, p := range parts {
		if p == "/" {
			break
		}
		cleanParts = append(cleanParts, p)
	}

	var tl, tr, br, bl string
	switch len(cleanParts) {
	case 1:
		tl, tr, br, bl = cleanParts[0], cleanParts[0], cleanParts[0], cleanParts[0]
	case 2:
		tl, br = cleanParts[0], cleanParts[0]
		tr, bl = cleanParts[1], cleanParts[1]
	case 3:
		tl = cleanParts[0]
		tr, bl = cleanParts[1], cleanParts[1]
		br = cleanParts[2]
	case 4:
		tl = cleanParts[0]
		tr = cleanParts[1]
		br = cleanParts[2]
		bl = cleanParts[3]
	default:
		// Fallback for more than 4 values (spec allows it but we simplify)
		tl, tr, br, bl = cleanParts[0], cleanParts[1], cleanParts[2], cleanParts[3]
	}

	return []Declaration{
		{Prop: "border-top-left-radius", Val: tl, Important: d.Important},
		{Prop: "border-top-right-radius", Val: tr, Important: d.Important},
		{Prop: "border-bottom-right-radius", Val: br, Important: d.Important},
		{Prop: "border-bottom-left-radius", Val: bl, Important: d.Important},
	}
}
