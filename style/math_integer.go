package style

import (
	"regexp"
	"strings"
)

var reBareNumber = regexp.MustCompile(`[+-]?(?:\d+(?:\.\d*)?|\.\d+)(?:[eE][+-]?\d+)?`)

func HasNonIntegerBareNumber(v string) bool {
	// Ignore numbers inside calc(), which are explicitly allowed to round.
	s := v
	low := strings.ToLower(s)
	for {
		idx := strings.Index(low, "calc(")
		if idx < 0 {
			break
		}
		depth := 0
		end := -1
		for i := idx + len("calc(") - 1; i < len(s); i++ {
			if s[i] == '(' {
				depth++
			} else if s[i] == ')' {
				depth--
				if depth == 0 {
					end = i
					break
				}
			}
		}
		if end < 0 {
			break
		}
		s = s[:idx] + "__CALC__" + s[end+1:]
		low = strings.ToLower(s)
	}
	for _, m := range reBareNumber.FindAllString(s, -1) {
		if strings.ContainsAny(m, ".eE") {
			return true
		}
	}
	return false
}

func IsIntegerProperty(prop string) bool {
	switch prop {
	case "animation-timing-function", "transition-timing-function", "column-span",
		"counter-increment", "counter-reset", "counter-set", "font-feature-settings",
		"grid-row", "grid-column", "grid-template-rows", "grid-template-columns",
		"hyphenate-limit-chars", "hyphenate-limit-lines", "initial-letter", "max-lines",
		"order", "orphans", "text-combine-upright", "widows", "z-index",
		"line-clamp", "tab-size", "column-count":
		return true
	}
	return false
}
