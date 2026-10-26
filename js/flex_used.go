package js

import (
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/psilva261/mycel/nodes"
	"github.com/psilva261/mycel/style"
)

func splitFlexCalcSizeArgs(s string) []string {
	var out []string
	depth, start := 0, 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '(':
			depth++
		case ')':
			if depth > 0 {
				depth--
			}
		case ',':
			if depth == 0 {
				out = append(out, strings.TrimSpace(s[start:i]))
				start = i + 1
			}
		}
	}
	out = append(out, strings.TrimSpace(s[start:]))
	return out
}

func flexContainerWidth(n *nodes.Node) float64 {
	if p := n.ParentNode(); p != nil {
		if f, _, err := style.ParseLength(&p.Map, p.Css("width")); err == nil {
			return f
		}
	}
	return float64(style.WindowWidth)
}

func flexTextMetrics(n *nodes.Node) (minContent, maxContent float64) {
	text := strings.TrimSpace(n.TextContent())
	if text == "" {
		return 0, 0
	}
	ch := n.Map.FontSize()
	fam := strings.ToLower(n.Css("font-family"))
	if !strings.Contains(fam, "ahem") {
		ch *= 0.5
	}
	maxRunes := utf8.RuneCountInString(text)
	minRunes := 0
	for _, w := range strings.Fields(text) {
		if c := utf8.RuneCountInString(w); c > minRunes {
			minRunes = c
		}
	}
	return float64(minRunes) * ch, float64(maxRunes) * ch
}

func flexBasisKeyword(n *nodes.Node, kw string, container float64) (float64, bool) {
	minC, maxC := flexTextMetrics(n)
	switch strings.ToLower(strings.TrimSpace(kw)) {
	case "content", "max-content":
		return maxC, true
	case "min-content":
		return minC, true
	case "fit-content":
		if maxC > container {
			return container, true
		}
		return maxC, true
	case "stretch":
		return container, true
	}
	return 0, false
}

func resolveFlexCalcSize(n *nodes.Node, value string) (float64, bool) {
	return resolveFlexCalcSizeMode(n, value, false)
}

func resolveFlexCalcSizeMode(n *nodes.Node, value string, asWidth bool) (float64, bool) {
	low := strings.ToLower(strings.TrimSpace(value))
	if !strings.HasPrefix(low, "calc-size(") || !strings.HasSuffix(value, ")") {
		return 0, false
	}
	parts := splitFlexCalcSizeArgs(value[len("calc-size(") : len(value)-1])
	if len(parts) != 2 {
		return 0, false
	}
	basis := strings.TrimSpace(parts[0])
	expr := strings.TrimSpace(parts[1])
	container := flexContainerWidth(n)
	var base float64
	if strings.HasPrefix(strings.ToLower(basis), "calc-size(") {
		f, ok := resolveFlexCalcSizeMode(n, basis, asWidth)
		if !ok {
			return 0, false
		}
		base = f
	} else if f, ok := flexBasisKeyword(n, basis, container); ok {
		base = f
	} else if strings.EqualFold(basis, "auto") || strings.EqualFold(basis, "any") {
		if strings.EqualFold(basis, "any") {
			base = 0
		} else if asWidth {
			_, base = flexTextMetrics(n)
		} else {
			w := strings.TrimSpace(n.Css("width"))
			if w != "" && !strings.EqualFold(w, "auto") {
				if strings.Contains(strings.ToLower(w), "calc-size(") {
					base, _ = resolveFlexCalcSizeMode(n, w, true)
				} else if f, _, err := style.ParseLength(&n.Map, w); err == nil {
					base = f
				}
			} else {
				_, base = flexTextMetrics(n)
			}
		}
	} else if strings.HasSuffix(basis, "%") {
		if pct, err := strconv.ParseFloat(strings.TrimSuffix(basis, "%"), 64); err == nil {
			base = pct * container / 100
		}
	} else if f, _, err := style.ParseLength(&n.Map, basis); err == nil {
		base = f
	}
	if strings.EqualFold(expr, "size") {
		return base, true
	}
	sub := strings.ReplaceAll(expr, "size", fmt.Sprintf("(%gpx)", base))
	var sb strings.Builder
	for i := 0; i < len(sub); i++ {
		if sub[i] == '%' {
			j := i - 1
			for j >= 0 && (sub[j] == '.' || (sub[j] >= '0' && sub[j] <= '9') || sub[j] == '-') {
				j--
			}
			if pct, err := strconv.ParseFloat(sub[j+1:i], 64); err == nil {
				sub = sub[:j+1] + fmt.Sprintf("(%gpx)", pct*container/100) + sub[i+1:]
				i = j + 1
			}
		}
	}
	_ = sb
	if f, _, err := style.ParseLength(&n.Map, "calc("+sub+")"); err == nil {
		return f, true
	}
	return 0, false
}

func flexItemUsedWidth(n *nodes.Node) (string, bool) {
	if n == nil {
		return "", false
	}
	p := n.ParentNode()
	if p == nil || !strings.Contains(strings.ToLower(p.Css("display")), "flex") {
		return "", false
	}
	basis := strings.TrimSpace(n.Css("flex-basis"))
	width := strings.TrimSpace(n.Css("width"))
	container := flexContainerWidth(n)
	if basis == "" || strings.EqualFold(basis, "auto") {
		if width != "" && !strings.EqualFold(width, "auto") {
			if strings.Contains(strings.ToLower(width), "calc-size(") {
				if f, ok := resolveFlexCalcSizeMode(n, width, true); ok {
					return style.FormatCalcSizePx(f), true
				}
				return "", false
			}
			if f, _, err := style.ParseLength(&n.Map, width); err == nil {
				return style.FormatCalcSizePx(f), true
			}
		}
		if _, maxC := flexTextMetrics(n); maxC > 0 {
			return style.FormatCalcSizePx(maxC), true
		}
		return "", false
	}
	if strings.Contains(strings.ToLower(basis), "calc-size(") {
		if f, ok := resolveFlexCalcSize(n, basis); ok {
			return style.FormatCalcSizePx(f), true
		}
		return "", false
	}
	if f, ok := flexBasisKeyword(n, basis, container); ok {
		return style.FormatCalcSizePx(f), true
	}
	if f, _, err := style.ParseLength(&n.Map, basis); err == nil {
		return style.FormatCalcSizePx(f), true
	}
	return "", false
}

func flexContainerHeight(n *nodes.Node) float64 {
	if p := n.ParentNode(); p != nil {
		if f, _, err := style.ParseLength(&p.Map, p.Css("height")); err == nil {
			return f
		}
	}
	return float64(style.WindowHeight)
}

func flexTextHeight(n *nodes.Node) float64 {
	if strings.TrimSpace(n.TextContent()) == "" {
		return 0
	}
	return n.Map.FontSize()
}

func flexBasisKeywordHeight(n *nodes.Node, kw string, container float64) (float64, bool) {
	h := flexTextHeight(n)
	switch strings.ToLower(strings.TrimSpace(kw)) {
	case "content", "max-content", "min-content":
		return h, true
	case "fit-content":
		if h > container {
			return container, true
		}
		return h, true
	case "stretch":
		return container, true
	}
	return 0, false
}

func resolveFlexCalcSizeHeight(n *nodes.Node, value string) (float64, bool) {
	return resolveFlexCalcSizeHeightMode(n, value, false)
}

func resolveFlexCalcSizeHeightMode(n *nodes.Node, value string, asHeight bool) (float64, bool) {
	low := strings.ToLower(strings.TrimSpace(value))
	if !strings.HasPrefix(low, "calc-size(") || !strings.HasSuffix(value, ")") {
		return 0, false
	}
	parts := splitFlexCalcSizeArgs(value[len("calc-size(") : len(value)-1])
	if len(parts) != 2 {
		return 0, false
	}
	basis, expr := strings.TrimSpace(parts[0]), strings.TrimSpace(parts[1])
	container := flexContainerHeight(n)
	var base float64
	if strings.HasPrefix(strings.ToLower(basis), "calc-size(") {
		f, ok := resolveFlexCalcSizeHeightMode(n, basis, asHeight)
		if !ok {
			return 0, false
		}
		base = f
	} else if f, ok := flexBasisKeywordHeight(n, basis, container); ok {
		base = f
	} else if strings.EqualFold(basis, "any") {
		base = 0
	} else if strings.EqualFold(basis, "auto") {
		if asHeight {
			base = flexTextHeight(n)
		} else {
			h := strings.TrimSpace(n.Css("height"))
			if h != "" && !strings.EqualFold(h, "auto") {
				if strings.Contains(strings.ToLower(h), "calc-size(") {
					base, _ = resolveFlexCalcSizeHeightMode(n, h, true)
				} else if f, _, err := style.ParseLength(&n.Map, h); err == nil {
					base = f
				}
			} else {
				base = flexTextHeight(n)
			}
		}
	} else if strings.HasSuffix(basis, "%") {
		if pct, err := strconv.ParseFloat(strings.TrimSuffix(basis, "%"), 64); err == nil {
			base = pct * container / 100
		}
	} else if f, _, err := style.ParseLength(&n.Map, basis); err == nil {
		base = f
	}
	if strings.EqualFold(expr, "size") {
		return base, true
	}
	sub := strings.ReplaceAll(expr, "size", fmt.Sprintf("(%gpx)", base))
	for i := 0; i < len(sub); i++ {
		if sub[i] == '%' {
			j := i - 1
			for j >= 0 && (sub[j] == '.' || (sub[j] >= '0' && sub[j] <= '9') || sub[j] == '-') {
				j--
			}
			if pct, err := strconv.ParseFloat(sub[j+1:i], 64); err == nil {
				sub = sub[:j+1] + fmt.Sprintf("(%gpx)", pct*container/100) + sub[i+1:]
				i = j + 1
			}
		}
	}
	if f, _, err := style.ParseLength(&n.Map, "calc("+sub+")"); err == nil {
		return f, true
	}
	return 0, false
}

func flexItemUsedHeight(n *nodes.Node) (string, bool) {
	if n == nil {
		return "", false
	}
	p := n.ParentNode()
	if p == nil || !strings.Contains(strings.ToLower(p.Css("display")), "flex") {
		return "", false
	}
	if !strings.Contains(strings.ToLower(p.Css("flex-direction")), "column") {
		return "", false
	}
	basis := strings.TrimSpace(n.Css("flex-basis"))
	height := strings.TrimSpace(n.Css("height"))
	container := flexContainerHeight(n)
	if basis == "" || strings.EqualFold(basis, "auto") {
		if height != "" && !strings.EqualFold(height, "auto") {
			if strings.Contains(strings.ToLower(height), "calc-size(") {
				if f, ok := resolveFlexCalcSizeHeightMode(n, height, true); ok {
					return style.FormatCalcSizePx(f), true
				}
				return "", false
			}
			if f, _, err := style.ParseLength(&n.Map, height); err == nil {
				return style.FormatCalcSizePx(f), true
			}
		}
		if h := flexTextHeight(n); h > 0 {
			return style.FormatCalcSizePx(h), true
		}
		return "", false
	}
	if strings.Contains(strings.ToLower(basis), "calc-size(") {
		if f, ok := resolveFlexCalcSizeHeight(n, basis); ok {
			return style.FormatCalcSizePx(f), true
		}
		return "", false
	}
	if f, ok := flexBasisKeywordHeight(n, basis, container); ok {
		return style.FormatCalcSizePx(f), true
	}
	if f, _, err := style.ParseLength(&n.Map, basis); err == nil {
		return style.FormatCalcSizePx(f), true
	}
	return "", false
}
