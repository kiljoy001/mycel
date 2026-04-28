package style

import (
	"fmt"
	"strings"
	"testing"
	"testing/quick"
)

func TestPropertyExpandFlexShorthandDefaults(t *testing.T) {
	cfg := &quick.Config{MaxCount: 220}
	prop := func(raw [3]uint16, n uint8) bool {
		l := int(n%3) + 1
		parts := make([]string, 0, l)
		for i := 0; i < l; i++ {
			parts = append(parts, fmt.Sprintf("%d", int(raw[i]%10)+1))
		}
		val := strings.Join(parts, " ")
		got := declsToMap(expandFlexShorthand(Declaration{Prop: "flex", Val: val}))

		expGrow, expShrink, expBasis := "0", "1", "auto"
		if len(parts) > 0 {
			expGrow = parts[0]
		}
		if len(parts) > 1 {
			expShrink = parts[1]
		}
		if len(parts) > 2 {
			expBasis = parts[2]
		}

		return got["flex-grow"] == expGrow &&
			got["flex-shrink"] == expShrink &&
			got["flex-basis"] == expBasis
	}

	if err := quick.Check(prop, cfg); err != nil {
		t.Fatalf("property check failed: %v", err)
	}
}

func TestPropertyExpandListStyleShorthandOrderIndependent(t *testing.T) {
	types := []string{"disc", "decimal", "square", "lower-alpha"}
	positions := []string{"inside", "outside"}

	cfg := &quick.Config{MaxCount: 220}
	prop := func(seed uint32) bool {
		tokType := types[int(seed)%len(types)]
		tokPos := positions[int(seed>>3)%len(positions)]
		tokImg := fmt.Sprintf("url(icon%d.png)", int(seed>>6)%1000)

		parts := []string{tokType, tokPos, tokImg}
		a := int(seed % 3)
		b := int((seed >> 2) % 3)
		parts[a], parts[b] = parts[b], parts[a]
		if seed&1 == 1 {
			parts[1], parts[2] = parts[2], parts[1]
		}

		got := declsToMap(expandListStyleShorthand(Declaration{
			Prop: "list-style",
			Val:  strings.Join(parts, " "),
		}))

		return got["list-style-type"] == tokType &&
			got["list-style-position"] == tokPos &&
			got["list-style-image"] == tokImg
	}

	if err := quick.Check(prop, cfg); err != nil {
		t.Fatalf("property check failed: %v", err)
	}
}
