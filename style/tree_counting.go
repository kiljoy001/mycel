package style

import (
	"regexp"
	"strconv"
	"strings"
)

type siblingCounter interface {
	SiblingIndex() int
	SiblingCount() int
}

func (cs Map) treeSiblingIndex() (int, int, bool) {
	if cs.DomTree == nil {
		return 0, 0, false
	}
	sc, ok := cs.DomTree.(siblingCounter)
	if !ok {
		return 0, 0, false
	}
	return sc.SiblingIndex(), sc.SiblingCount(), true
}

func ResolveTreeCounting(cs Map, value string) string {
	low := strings.ToLower(value)
	if !strings.Contains(low, "sibling-index(") && !strings.Contains(low, "sibling-count(") {
		return value
	}
	idx, count, ok := cs.treeSiblingIndex()
	if !ok {
		idx, count = 0, 0
	}
	v := value
	for {
		low = strings.ToLower(v)
		i1 := strings.Index(low, "sibling-index(")
		i2 := strings.Index(low, "sibling-count(")
		idxPos, n := i1, 0
		if i2 >= 0 && (i1 < 0 || i2 < i1) {
			idxPos, n = i2, 1
		}
		if idxPos < 0 {
			break
		}
		name := "sibling-index("
		if n == 1 {
			name = "sibling-count("
		}
		depth := 0
		end := -1
		for i := idxPos + len(name) - 1; i < len(v); i++ {
			if v[i] == '(' {
				depth++
			} else if v[i] == ')' {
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
		repl := strconv.Itoa(idx)
		if n == 1 {
			repl = strconv.Itoa(count)
		}
		v = v[:idxPos] + repl + v[end+1:]
	}
	return v
}

func CanonicalTreeCounting(value string) string {
	re := regexp.MustCompile(`(?i)(sibling-index|sibling-count)\(\s*\)`)
	return re.ReplaceAllStringFunc(value, func(m string) string {
		low := strings.ToLower(m)
		if strings.HasPrefix(low, "sibling-index") {
			return "sibling-index()"
		}
		return "sibling-count()"
	})
}

func ValidTreeCounting(value string) bool {
	low := strings.ToLower(value)
	for _, name := range []string{"sibling-index", "sibling-count"} {
		idx := 0
		for {
			i := strings.Index(low[idx:], name+"(")
			if i < 0 {
				break
			}
			i += idx
			start := i + len(name) + 1
			depth := 1
			end := -1
			for j := start; j < len(low); j++ {
				if low[j] == '(' {
					depth++
				} else if low[j] == ')' {
					depth--
					if depth == 0 {
						end = j
						break
					}
				}
			}
			if end < 0 {
				return false
			}
			if strings.TrimSpace(low[start:end]) != "" {
				return false
			}
			idx = end + 1
		}
	}
	return true
}
