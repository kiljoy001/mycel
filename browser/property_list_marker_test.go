package browser

import (
	"strconv"
	"strings"
	"testing"
	"testing/quick"
	"unicode"
)

func parseRomanCanonical(s string) (int, bool) {
	if s == "" {
		return 0, false
	}
	s = strings.ToUpper(s)
	syms := []string{"CM", "CD", "XC", "XL", "IX", "IV", "M", "D", "C", "L", "X", "V", "I"}
	vals := []int{900, 400, 90, 40, 9, 4, 1000, 500, 100, 50, 10, 5, 1}

	i := 0
	sum := 0
	for i < len(s) {
		matched := false
		for k, sym := range syms {
			if strings.HasPrefix(s[i:], sym) {
				sum += vals[k]
				i += len(sym)
				matched = true
				break
			}
		}
		if !matched {
			return 0, false
		}
	}
	return sum, toRoman(sum, true) == s
}

func TestPropertyAlphaMarkerIsAlphabetic(t *testing.T) {
	cfg := &quick.Config{MaxCount: 200}
	prop := func(n uint16) bool {
		x := int(n%4096) + 1
		s := alphaMarker(x)
		if s == "" {
			return false
		}
		for _, r := range s {
			if !unicode.IsUpper(r) || r < 'A' || r > 'Z' {
				return false
			}
		}
		return true
	}
	if err := quick.Check(prop, cfg); err != nil {
		t.Fatalf("property check failed: %v", err)
	}
}

func TestPropertyFormatOrderedMarkerCase(t *testing.T) {
	cfg := &quick.Config{MaxCount: 200}
	prop := func(n uint16) bool {
		x := int(n%4096) + 1
		up := formatOrderedMarker(x, "upper-alpha")
		lo := formatOrderedMarker(x, "lower-alpha")
		if strings.ToLower(up) != lo {
			return false
		}
		for _, r := range up {
			if !unicode.IsUpper(r) {
				return false
			}
		}
		for _, r := range lo {
			if !unicode.IsLower(r) {
				return false
			}
		}
		return true
	}
	if err := quick.Check(prop, cfg); err != nil {
		t.Fatalf("property check failed: %v", err)
	}
}

func TestPropertyToRomanRoundTrip(t *testing.T) {
	cfg := &quick.Config{MaxCount: 200}
	prop := func(n uint16) bool {
		x := int(n%3999) + 1
		ru := toRoman(x, true)
		rl := toRoman(x, false)
		pu, ok := parseRomanCanonical(ru)
		if !ok || pu != x {
			return false
		}
		pl, ok := parseRomanCanonical(rl)
		return ok && pl == x
	}
	if err := quick.Check(prop, cfg); err != nil {
		t.Fatalf("property check failed: %v", err)
	}
}

func TestPropertyToRomanOutOfRangeFallsBackToDecimal(t *testing.T) {
	cfg := &quick.Config{MaxCount: 200}
	prop := func(n int16) bool {
		x := int(n)
		if x > 0 && x < 4000 {
			return true
		}
		return toRoman(x, true) == strconv.Itoa(x) && toRoman(x, false) == strconv.Itoa(x)
	}
	if err := quick.Check(prop, cfg); err != nil {
		t.Fatalf("property check failed: %v", err)
	}
}
