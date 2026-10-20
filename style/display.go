package style

import "strings"

// CanonicalDisplay validates and canonicalizes a CSS display value.
func CanonicalDisplay(value string) (string, bool) {
	tokens := splitSpace(strings.ToLower(strings.TrimSpace(value)))
	if len(tokens) == 0 {
		return "", false
	}
	switch tokens[0] {
	case "none", "contents", "table-row-group", "table-header-group", "table-footer-group",
		"table-row", "table-column-group", "table-column", "table-cell", "table-caption",
		"ruby-base", "ruby-text", "ruby-base-container", "ruby-text-container", "math":
		if len(tokens) == 1 {
			return tokens[0], true
		}
	}
	outside, inside, listItem := "", "", false
	seen := make(map[string]bool)
	setOutside := func(v string) bool {
		if outside != "" && outside != v {
			return false
		}
		outside = v
		return true
	}
	setInside := func(v string) bool {
		if inside != "" && inside != v {
			return false
		}
		inside = v
		return true
	}
	for _, t := range tokens {
		if seen[t] {
			return "", false
		}
		seen[t] = true
		switch t {
		case "block", "inline", "run-in":
			if !setOutside(t) {
				return "", false
			}
		case "flow", "flow-root", "table", "flex", "grid", "ruby", "math":
			if !setInside(t) {
				return "", false
			}
		case "list-item":
			if listItem {
				return "", false
			}
			listItem = true
		case "inline-block":
			if !setOutside("inline") || !setInside("flow-root") {
				return "", false
			}
		case "inline-table":
			if !setOutside("inline") || !setInside("table") {
				return "", false
			}
		case "inline-flex":
			if !setOutside("inline") || !setInside("flex") {
				return "", false
			}
		case "inline-grid":
			if !setOutside("inline") || !setInside("grid") {
				return "", false
			}
		default:
			return "", false
		}
	}
	if outside == "" {
		outside = "block"
	}
	if inside == "" {
		inside = "flow"
	}
	if listItem {
		switch {
		case outside == "inline" && inside == "flow":
			return "inline list-item", true
		case outside == "inline" && inside == "flow-root":
			return "inline flow-root list-item", true
		case outside == "run-in" && inside == "flow":
			return "run-in list-item", true
		case outside == "run-in" && inside == "flow-root":
			return "run-in flow-root list-item", true
		case outside == "block" && inside == "flow":
			return "list-item", true
		case outside == "block" && inside == "flow-root":
			return "flow-root list-item", true
		}
		return "", false
	}
	switch inside {
	case "flow":
		return outside, true
	case "flow-root":
		if outside == "block" {
			return "flow-root", true
		}
		if outside == "inline" {
			return "inline-block", true
		}
		return "run-in flow-root", true
	case "table":
		if outside == "block" {
			return "table", true
		}
		if outside == "inline" {
			return "inline-table", true
		}
		return "run-in table", true
	case "flex":
		if outside == "block" {
			return "flex", true
		}
		if outside == "inline" {
			return "inline-flex", true
		}
		return "run-in flex", true
	case "grid":
		if outside == "block" {
			return "grid", true
		}
		if outside == "inline" {
			return "inline-grid", true
		}
		return "run-in grid", true
	case "math":
		if outside == "block" {
			return "block math", true
		}
		if outside == "run-in" {
			return "run-in math", true
		}
		return "inline math", true
	case "ruby":
		if outside == "block" {
			return "block ruby", true
		}
		if outside == "run-in" {
			return "run-in ruby", true
		}
		return "ruby", true
	}
	return "", false
}

func splitSpace(s string) []string {
	var out []string
	for _, f := range strings.Fields(s) {
		out = append(out, f)
	}
	return out
}
