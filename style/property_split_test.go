package style

import (
	"fmt"
	"strings"
	"testing"
	"testing/quick"
)

func splitTopLevelCommas(s string) []string {
	var out []string
	var b strings.Builder
	par := 0
	quote := rune(0)
	esc := false
	for _, r := range s {
		if esc {
			b.WriteRune(r)
			esc = false
			continue
		}
		if r == '\\' {
			esc = true
			b.WriteRune(r)
			continue
		}
		if quote != 0 {
			if r == quote {
				quote = 0
			}
			b.WriteRune(r)
			continue
		}
		if r == '\'' || r == '"' {
			quote = r
			b.WriteRune(r)
			continue
		}
		if r == '(' {
			par++
			b.WriteRune(r)
			continue
		}
		if r == ')' {
			if par > 0 {
				par--
			}
			b.WriteRune(r)
			continue
		}
		if r == ',' && par == 0 {
			out = append(out, strings.TrimSpace(b.String()))
			b.Reset()
			continue
		}
		b.WriteRune(r)
	}
	if b.Len() > 0 {
		out = append(out, strings.TrimSpace(b.String()))
	}
	return out
}

func TestPropertySplitCSSValuesSimpleRoundTrip(t *testing.T) {
	cfg := &quick.Config{MaxCount: 200}
	prop := func(raw [5]uint16, n uint8) bool {
		l := int(n%5) + 1
		parts := make([]string, 0, l)
		for i := 0; i < l; i++ {
			parts = append(parts, fmt.Sprintf("t%d", int(raw[i]%10000)))
		}
		in := strings.Join(parts, "   ")
		got := splitCSSValues(in)
		if len(got) != len(parts) {
			return false
		}
		for i := range parts {
			if got[i] != parts[i] {
				return false
			}
		}
		return true
	}
	if err := quick.Check(prop, cfg); err != nil {
		t.Fatalf("property check failed: %v", err)
	}
}

func TestPropertySplitCSSValuesKeepsQuotedURLToken(t *testing.T) {
	cfg := &quick.Config{MaxCount: 200}
	prop := func(a, b uint16) bool {
		urlTok := fmt.Sprintf(`url("img %d %d.png")`, a%1000, b%1000)
		in := urlTok + " no-repeat center"
		got := splitCSSValues(in)
		return len(got) == 3 && got[0] == urlTok && got[1] == "no-repeat" && got[2] == "center"
	}
	if err := quick.Check(prop, cfg); err != nil {
		t.Fatalf("property check failed: %v", err)
	}
}

func TestPropertyExpandBackgroundWithGradientLayers(t *testing.T) {
	cfg := &quick.Config{MaxCount: 120}
	colors := []string{"red", "#00ff00", "rgb(1,2,3)", "hsl(120,50%,40%)"}
	prop := func(seed [6]uint8, withColor bool) bool {
		img1 := fmt.Sprintf("linear-gradient(rgb(%d,%d,%d), rgb(%d,%d,%d))",
			seed[0], seed[1], seed[2], seed[3], seed[4], seed[5])
		img2 := fmt.Sprintf(`url("img %d.png")`, seed[0])
		layers := []string{img1, img2}
		if seed[1]%2 == 0 {
			layers = append(layers, fmt.Sprintf(`url("tail %d.png")`, seed[2]))
		}
		val := strings.Join(layers, ", ")
		expColor := ""
		if withColor {
			expColor = colors[int(seed[0])%len(colors)]
			val = val + ", " + expColor
		}

		got := declsToMap(expandBackgroundShorthand(Declaration{Prop: "background", Val: val}))
		imgs := splitTopLevelCommas(got["background-image"])

		if len(imgs) != len(layers) {
			return false
		}
		for i := range layers {
			if strings.TrimSpace(imgs[i]) != strings.TrimSpace(layers[i]) {
				return false
			}
		}
		if withColor {
			return got["background-color"] == expColor
		}
		_, has := got["background-color"]
		return !has
	}
	if err := quick.Check(prop, cfg); err != nil {
		t.Fatalf("property check failed: %v", err)
	}
}
