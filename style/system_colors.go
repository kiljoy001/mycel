package style

import "strings"

var systemColorNames = map[string]bool{
	"canvas": true, "canvastext": true, "linktext": true, "visitedtext": true,
	"activetext": true, "buttonface": true, "buttontext": true, "buttonborder": true,
	"field": true, "fieldtext": true, "highlight": true, "highlighttext": true,
	"selecteditem": true, "selecteditemtext": true, "mark": true, "marktext": true,
	"graytext": true, "accentcolor": true, "accentcolortext": true,
	"appworkspace": true, "scrollbar": true, "window": true, "windowtext": true,
	"background": true, "captiontext": true, "inactiveborder": true,
	"inactivecaption": true, "inactivecaptiontext": true, "infobackground": true,
	"infotext": true, "menu": true, "menutext": true,
	"threeddarkshadow": true, "threedface": true, "threedhighlight": true,
	"threedlightshadow": true, "threedshadow": true,
}

func IsSystemColor(s string) bool {
	return systemColorNames[asciiLower(strings.TrimSpace(s))]
}

// SystemColorValue resolves a system color keyword for a light or dark scheme.
func SystemColorValue(keyword string, dark bool) string {
	kw := asciiLower(strings.TrimSpace(keyword))
	light := map[string][3]int{
		"canvas": {255, 255, 255}, "canvastext": {0, 0, 0},
		"linktext": {0, 0, 238}, "visitedtext": {85, 26, 139}, "activetext": {255, 0, 0},
		"buttonface": {240, 240, 240}, "buttontext": {0, 0, 0}, "buttonborder": {118, 118, 118},
		"field": {255, 255, 255}, "fieldtext": {0, 0, 0},
		"highlight": {0, 120, 215}, "highlighttext": {255, 255, 255},
		"selecteditem": {0, 120, 215}, "selecteditemtext": {255, 255, 255},
		"mark": {255, 255, 0}, "marktext": {0, 0, 0}, "graytext": {109, 109, 109},
		"accentcolor": {0, 120, 215}, "accentcolortext": {255, 255, 255},
		"appworkspace": {171, 171, 171}, "scrollbar": {241, 241, 241},
		"window": {255, 255, 255}, "windowtext": {0, 0, 0}, "menu": {240, 240, 240},
		"menutext": {0, 0, 0}, "background": {240, 240, 240},
		"captiontext": {0, 0, 0}, "inactiveborder": {244, 247, 252},
		"inactivecaption": {191, 205, 219}, "inactivecaptiontext": {109, 109, 109},
		"infobackground": {255, 255, 225}, "infotext": {0, 0, 0},
		"threedface": {240, 240, 240}, "threedshadow": {160, 160, 160},
		"threeddarkshadow": {105, 105, 105}, "threedhighlight": {255, 255, 255},
		"threedlightshadow": {227, 227, 227},
	}
	c, ok := light[kw]
	if !ok {
		c = [3]int{128, 128, 128}
	}
	if dark {
		c = [3]int{255 - c[0], 255 - c[1], 255 - c[2]}
	}
	if kw == "buttonborder" {
		return "rgb(0, 0, 0)"
	}
	if kw == "linktext" {
		if dark {
			return "rgb(255, 255, 17)"
		}
		return "rgb(0, 0, 238)"
	}
	return "rgb(" + itoa(c[0]) + ", " + itoa(c[1]) + ", " + itoa(c[2]) + ")"
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [4]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}

// ResolveSystemColorsInValue replaces system color keywords inside a value.
func ResolveSystemColorsInValue(value string, dark bool) string {
	fields := strings.Fields(value)
	for i, f := range fields {
		token := strings.Trim(f, ",()")
		if IsSystemColor(token) {
			fields[i] = strings.Replace(f, token, SystemColorValue(token, dark), 1)
		}
	}
	return strings.Join(fields, " ")
}
