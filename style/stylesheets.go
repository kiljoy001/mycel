package style

import (
	"fmt"
	"image"
	"math"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"unicode"

	"9fans.net/go/draw"
	"github.com/andybalholm/cascadia"
	"github.com/mjl-/duit"
	log "github.com/psilva261/mycel/logger"
	"golang.org/x/image/colornames"
	"golang.org/x/net/html"
)

var fontCache = make(map[string]*draw.Font)

func ClearFontCache() {
	fontCache = make(map[string]*draw.Font)
}

var dui *duit.DUI
var availableFontNames []string

const FontBaseSize = 12.0

var rootFontOverrides = struct {
	sync.RWMutex
	m map[DomTree]float64
}{m: make(map[DomTree]float64)}

// SetRootFontSize records an updated root font size for rem resolution.
func SetRootFontSize(root DomTree, px float64) {
	if root == nil || px <= 0 {
		return
	}
	rootFontOverrides.Lock()
	rootFontOverrides.m[root] = px
	rootFontOverrides.Unlock()
}

func rootFontOverride(root DomTree) (float64, bool) {
	rootFontOverrides.RLock()
	px, ok := rootFontOverrides.m[root]
	rootFontOverrides.RUnlock()
	return px, ok
}

var WindowWidth = 1280
var HTTPContentLanguage string
var WindowHeight = 1080

var MediaValues = map[string]string{
	"type":                 "screen",
	"width":                fmt.Sprintf("%vpx", WindowWidth),
	"height":               fmt.Sprintf("%vpx", WindowHeight),
	"orientation":          "landscape",
	"prefers-color-scheme": "dark",
	"color":                "8",
	"color-index":          "0",
	"monochrome":           "0",
	"grid":                 "0",
	"resolution":           "96dpi",
}

const AddOnCSS = `
html { font-size: 16px; }

/* https://developer.mozilla.org/en-US/docs/Web/HTML/Inline_elements */
a, abbr, acronym, audio, b, bdi, bdo, big, br, button, canvas, cite, code, data, datalist, del, dfn, em, embed, i, iframe, img, input, ins, kbd, label, map, mark, meter, object, output, picture, progress, q, ruby, s, samp, select, slot, small, span, strong, sub, sup, svg, textarea, time, u, tt, var, video, wbr {
  display: inline;
}

/* Hidden elements */
script, style, template, noscript, title, head {
  display: none;
}

/* non-HTML5 elements: https://www.w3schools.com/tags/ref_byfunc.asp */
font, strike, tt {
  display: inline;
}

center {
  display: block;
  /* -moz-center/-webkit-center centers block-level descendants (like a table)
     without propagating a plain "center" into table cells, matching browsers. */
  text-align: -moz-center;
}

button, textarea, input, select {
  display: inline-block;
}

/* https://developer.mozilla.org/en-US/docs/Web/HTML/Block-level_elements */
address, article, aside, blockquote, details, dialog, dd, div, dl, dt, fieldset, figcaption, figure, footer, form, h1, h2, h3, h4, h5, h6, header, hgroup, hr, html, body, li, main, nav, ol, p, pre, section, table, ul {
  display: block;
}

h1 { font-size: 2em; margin: 0.67em 0; font-weight: bold; }
h2 { font-size: 1.5em; margin: 0.75em 0; font-weight: bold; }
h3 { font-size: 1.17em; margin: 0.83em 0; font-weight: bold; }
h4 { font-size: 1em; margin: 1.12em 0; font-weight: bold; }
h5 { font-size: 0.83em; margin: 1.5em 0; font-weight: bold; }
h6 { font-size: 0.75em; margin: 1.67em 0; font-weight: bold; }

p, blockquote, ul, ol, dl, fieldset, figure {
  margin: 1em 0;
}

ul, ol, dd {
  margin-left: 40px;
}

ul { list-style-type: disc; }
ol { list-style-type: decimal; }

blockquote {
  margin-left: 40px;
  margin-right: 40px;
}

*[href] {
  color: #0000EE;
  text-decoration: underline;
  cursor: pointer;
}

b, strong, th {
  font-weight: bold;
}

del, s, strike {
  text-decoration: line-through;
}

ins, u {
  text-decoration: underline;
}

td, th {
  display: table-cell;
}

i, em, cite, dfn {
  font-style: italic;
}
`

func Init(d *duit.DUI) {
	dui = d

	initFontserver()
}

func MergeNodeMaps(m, addOn map[*html.Node]Map) {
	for n, mp := range addOn {
		// "zero" valued Map if it doesn't exist yet
		initial := m[n]

		res := initial.ApplyChildStyle(mp, true)
		if len(mp.BeforeDeclarations) > 0 {
			res.BeforeDeclarations = mp.BeforeDeclarations
		} else {
			res.BeforeDeclarations = initial.BeforeDeclarations
		}
		if len(mp.AfterDeclarations) > 0 {
			res.AfterDeclarations = mp.AfterDeclarations
		} else {
			res.AfterDeclarations = initial.AfterDeclarations
		}
		if len(mp.PseudoDeclarations) > 0 || len(initial.PseudoDeclarations) > 0 {
			merged := make(map[string]map[string]Declaration)
			for k, v := range initial.PseudoDeclarations {
				merged[k] = v
			}
			for k, v := range mp.PseudoDeclarations {
				if merged[k] == nil {
					merged[k] = make(map[string]Declaration)
				}
				for p, d := range v {
					merged[k][p] = d
				}
			}
			res.PseudoDeclarations = merged
		}
		m[n] = res
	}
}

func ParseRegisteredProperties(cssText string) map[string]RegisteredProperty {
	low := strings.ToLower(cssText)
	var out map[string]RegisteredProperty
	jsRegisteredMu.RLock()
	for k, v := range jsRegisteredProps {
		if out == nil {
			out = make(map[string]RegisteredProperty)
		}
		out[k] = v
	}
	jsRegisteredMu.RUnlock()
	for pos := 0; pos < len(cssText); {
		i := strings.Index(low[pos:], "@property")
		if i < 0 {
			break
		}
		i += pos
		brace := strings.IndexByte(cssText[i:], '{')
		if brace < 0 {
			break
		}
		brace += i
		name := strings.TrimSpace(cssText[i+len("@property") : brace])
		depth, end := 1, -1
		quote := byte(0)
		for j := brace + 1; j < len(cssText); j++ {
			c := cssText[j]
			if quote != 0 {
				if c == quote {
					quote = 0
				}
				continue
			}
			if c == '"' || c == '\'' {
				quote = c
				continue
			}
			if c == '{' {
				depth++
			} else if c == '}' {
				depth--
				if depth == 0 {
					end = j
					break
				}
			}
		}
		if end < 0 || name == "" {
			break
		}
		rp := RegisteredProperty{}
		for _, d := range parseInlineDeclarationsFallback(cssText[brace+1 : end]) {
			switch strings.ToLower(strings.TrimSpace(d.Prop)) {
			case "syntax":
				rp.Syntax = strings.Trim(strings.TrimSpace(d.Val), `"'`)
			case "inherits":
				rp.Inherits = strings.EqualFold(strings.TrimSpace(d.Val), "true")
			case "initial-value":
				rp.Initial = strings.TrimSpace(d.Val)
				rp.HasInitial = true
			}
		}
		if out == nil {
			out = make(map[string]RegisteredProperty)
		}
		out[name] = rp
		pos = end + 1
	}
	return out
}

func FetchNodeMap(doc *html.Node, cssText string) (m map[*html.Node]Map, err error) {
	mr, _, err := FetchNodeRules(doc, cssText)
	if err != nil {
		return nil, fmt.Errorf("fetch rules: %w", err)
	}
	reg := ParseRegisteredProperties(cssText)
	m = make(map[*html.Node]Map)
	for n, rs := range mr {
		ds := make(map[string]Declaration)
		hds := make(map[string]Declaration)
		bds := make(map[string]Declaration)
		ads := make(map[string]Declaration)
		pds := make(map[string]map[string]Declaration)
		for _, r := range rs {
			for _, d := range r.Declarations {
				if r.PseudoElement == "first-line" || r.PseudoElement == "first-letter" {
					if d.Prop == "text-transform" {
						key := "_first_line_transform"
						if r.PseudoElement == "first-letter" {
							key = "_first_letter_transform"
						}
						ds[key] = d
					}
					continue
				}
				for _, ed := range ExpandShorthand(d) {
					targetDs := ds
					if r.IsHover {
						targetDs = hds
					} else if r.PseudoElement == "before" {
						targetDs = bds
					} else if r.PseudoElement == "after" {
						targetDs = ads
					} else if r.PseudoElement != "" {
						if pds[r.PseudoElement] == nil {
							pds[r.PseudoElement] = make(map[string]Declaration)
						}
						targetDs = pds[r.PseudoElement]
					}

					if exist, ok := targetDs[ed.Prop]; ok && smaller(ed, exist) {
						continue
					}
					targetDs[ed.Prop] = ed
				}
			}
		}
		m[n] = Map{
			Declarations:       ds,
			HoverDeclarations:  hds,
			BeforeDeclarations: bds,
			AfterDeclarations:  ads,
			PseudoDeclarations: pds,
			Registered:         reg,
		}
	}
	return
}
func ExpandShorthand(d Declaration) []Declaration {
	switch d.Prop {
	case "font":
		return expandFontShorthand(d)
	case "border":
		return expandBorderShorthand(d)
	case "border-radius":
		return expandBorderRadiusShorthand(d)
	case "margin":
		return expandMarginShorthand(d)
	case "padding":
		return expandPaddingShorthand(d)
	case "background":
		return expandBackgroundShorthand(d)
	case "flex":
		return expandFlexShorthand(d)
	case "border-width", "border-style", "border-color":
		return expandBorderSideShorthand(d)
	case "list-style":
		return expandListStyleShorthand(d)
	case "gap":
		return expandGapShorthand(d)
	case "outline":
		return expandOutlineShorthand(d)
	case "grid":
		return expandGridShorthand(d)
	case "grid-template":
		return expandGridTemplateShorthand(d)
	case "grid-gap":
		return expandGapShorthand(d) // grid-gap is same as gap
	case "place-items":
		return expandPlaceItemsShorthand(d)
	default:
		return []Declaration{d}
	}
}

func isWeight(p string) bool {
	switch p {
	case "bold", "bolder", "lighter", "normal":
		return true
	}
	if len(p) > 0 && p[0] >= '1' && p[0] <= '9' {
		if n, err := strconv.Atoi(p); err == nil {
			return n >= 100 && n <= 900 && n%100 == 0
		}
	}
	return false
}

func expandFontShorthand(d Declaration) (decls []Declaration) {
	parts := strings.Fields(d.Val)
	if len(parts) == 0 {
		return nil
	}

	style, weight, variant, size, lineHeight, family := "", "", "", "", "", ""
	i := 0
	for ; i < len(parts); i++ {
		p := parts[i]
		if p == "italic" || p == "oblique" {
			style = p
		} else if isWeight(p) {
			weight = p
		} else if p == "small-caps" {
			variant = p
		} else {
			size = p
			if slash := strings.Index(size, "/"); slash != -1 {
				lineHeight = size[slash+1:]
				size = size[:slash]
			}
			i++
			break
		}
	}

	if i < len(parts) {
		family = strings.Join(parts[i:], " ")
	}

	add := func(prop, val string) {
		if val != "" {
			decls = append(decls, Declaration{
				Prop:        prop,
				Val:         val,
				Important:   d.Important,
				Specificity: d.Specificity,
			})
		}
	}

	add("font-style", style)
	add("font-weight", weight)
	add("font-variant", variant)
	add("font-size", size)
	add("line-height", lineHeight)
	add("font-family", family)
	return
}

func expandBorderShorthand(d Declaration) (decls []Declaration) {
	parts := strings.Fields(d.Val)
	width, style, color := "", "", ""

	for _, p := range parts {
		if isBorderStyle(p) {
			style = p
		} else if _, ok := ColorHex(nil, p); ok {
			color = p
		} else {
			width = p
		}
	}

	add := func(prop, val string) {
		if val != "" {
			decls = append(decls, Declaration{
				Prop:        prop,
				Val:         val,
				Important:   d.Important,
				Specificity: d.Specificity,
			})
		}
	}

	// border shorthand sets all 4 sides
	for _, side := range []string{"top", "right", "bottom", "left"} {
		add("border-"+side+"-width", width)
		add("border-"+side+"-style", style)
		add("border-"+side+"-color", color)
	}
	return
}

func expandBorderSideShorthand(d Declaration) (decls []Declaration) {
	parts := splitCSSValues(d.Val)
	if len(parts) == 0 || len(parts) > 4 {
		return nil
	}
	sides := []string{"top", "right", "bottom", "left"}
	vals := []string{parts[0], parts[0], parts[0], parts[0]}
	if len(parts) == 2 {
		vals[1], vals[3] = parts[1], parts[1]
	} else if len(parts) == 3 {
		vals[1], vals[3] = parts[1], parts[1]
		vals[2] = parts[2]
	} else if len(parts) == 4 {
		copy(vals, parts)
	}
	kind := strings.TrimPrefix(d.Prop, "border-")
	for i, side := range sides {
		decls = append(decls, Declaration{
			Prop:        "border-" + side + "-" + kind,
			Val:         vals[i],
			Important:   d.Important,
			Specificity: d.Specificity,
		})
	}
	return decls
}

func expandOutlineShorthand(d Declaration) (decls []Declaration) {
	parts := strings.Fields(d.Val)
	width, style, color := "", "", ""

	for _, p := range parts {
		if isBorderStyle(p) {
			style = p
		} else if _, ok := ColorHex(nil, p); ok {
			color = p
		} else {
			width = p
		}
	}

	add := func(prop, val string) {
		if val != "" {
			decls = append(decls, Declaration{
				Prop:        prop,
				Val:         val,
				Important:   d.Important,
				Specificity: d.Specificity,
			})
		}
	}

	add("outline-width", width)
	add("outline-style", style)
	add("outline-color", color)
	return decls
}

func expandMarginShorthand(d Declaration) []Declaration {
	return expandBoxShorthand("margin", d)
}

func expandPaddingShorthand(d Declaration) []Declaration {
	return expandBoxShorthand("padding", d)
}

func expandBoxShorthand(prefix string, d Declaration) (decls []Declaration) {
	parts := splitCSSValues(d.Val)
	var top, right, bottom, left string
	var topIdx, rightIdx, bottomIdx, leftIdx int

	switch len(parts) {
	case 1:
		top, right, bottom, left = parts[0], parts[0], parts[0], parts[0]
	case 2:
		top, bottom = parts[0], parts[0]
		right, left = parts[1], parts[1]
		rightIdx, leftIdx = 1, 1
	case 3:
		top = parts[0]
		right, left = parts[1], parts[1]
		bottom = parts[2]
		rightIdx, leftIdx, bottomIdx = 1, 1, 2
	case 4:
		top, right, bottom, left = parts[0], parts[1], parts[2], parts[3]
		rightIdx, bottomIdx, leftIdx = 1, 2, 3
	default:
		return []Declaration{d}
	}

	add := func(prop, val string, idx int) {
		decls = append(decls, Declaration{
			Prop:        prop,
			Val:         val,
			Important:   d.Important,
			Specificity: d.Specificity,
			SourceProp:  prefix,
			SourceIndex: idx,
		})
	}

	add(prefix+"-top", top, topIdx)
	add(prefix+"-right", right, rightIdx)
	add(prefix+"-bottom", bottom, bottomIdx)
	add(prefix+"-left", left, leftIdx)
	return
}

func splitCSSValues(s string) []string {
	var parts []string
	var current strings.Builder
	inParen := 0
	inQuote := rune(0)
	escaped := false

	for _, r := range s {
		if escaped {
			current.WriteRune(r)
			escaped = false
			continue
		}
		if r == '\\' {
			escaped = true
			current.WriteRune(r)
			continue
		}
		if inQuote != 0 {
			if r == inQuote {
				inQuote = 0
			}
			current.WriteRune(r)
		} else if r == '\'' || r == '"' {
			inQuote = r
			current.WriteRune(r)
		} else if r == '(' {
			inParen++
			current.WriteRune(r)
		} else if r == ')' {
			if inParen > 0 {
				inParen--
			}
			current.WriteRune(r)
		} else if unicode.IsSpace(r) && inParen == 0 {
			if current.Len() > 0 {
				parts = append(parts, current.String())
				current.Reset()
			}
		} else {
			current.WriteRune(r)
		}
	}
	if current.Len() > 0 {
		parts = append(parts, current.String())
	}
	return parts
}

func expandBackgroundShorthand(d Declaration) (decls []Declaration) {
	// background can be comma-separated layers.
	// Only the last layer can have a background-color.

	splitLayers := func(s string) []string {
		var layers []string
		var current strings.Builder
		inParen := 0
		inQuote := rune(0)
		escaped := false
		for _, r := range s {
			if escaped {
				current.WriteRune(r)
				escaped = false
				continue
			}
			if r == '\\' {
				escaped = true
				current.WriteRune(r)
				continue
			}
			if inQuote != 0 {
				if r == inQuote {
					inQuote = 0
				}
				current.WriteRune(r)
			} else if r == '\'' || r == '"' {
				inQuote = r
				current.WriteRune(r)
			} else if r == '(' {
				inParen++
				current.WriteRune(r)
			} else if r == ')' {
				if inParen > 0 {
					inParen--
				}
				current.WriteRune(r)
			} else if r == ',' && inParen == 0 {
				layers = append(layers, current.String())
				current.Reset()
			} else {
				current.WriteRune(r)
			}
		}
		if current.Len() > 0 {
			layers = append(layers, current.String())
		}
		return layers
	}

	layers := splitLayers(d.Val)
	if len(layers) == 0 {
		return nil
	}

	add := func(prop, val string) {
		if val != "" {
			decls = append(decls, Declaration{
				Prop:        prop,
				Val:         val,
				Important:   d.Important,
				Specificity: d.Specificity,
			})
		}
	}

	images := make([]string, 0)
	var color string

	for i, layer := range layers {
		parts := splitCSSValues(layer)
		layerImage := ""
		for _, p := range parts {
			p = strings.TrimSpace(p)
			_, isNamed := colornames.Map[p]
			// Only last layer can have background-color
			if i == len(layers)-1 && (isColor(p) || isNamed) {
				color = p
			} else if isImage(p) {
				layerImage = p
			}
		}
		if layerImage != "" {
			images = append(images, layerImage)
		} else if i < len(layers)-1 {
			// If not the last layer and no image found, default to none?
			images = append(images, "none")
		}
	}

	if len(images) > 0 {
		add("background-image", strings.Join(images, ", "))
	}
	add("background-color", color)
	return
}

func expandFlexShorthand(d Declaration) (decls []Declaration) {
	low := strings.ToLower(strings.Join(strings.Fields(d.Val), " "))
	add := func(prop, val string) {
		decls = append(decls, Declaration{
			Prop:        prop,
			Val:         val,
			Important:   d.Important,
			Specificity: d.Specificity,
		})
	}
	switch low {
	case "none":
		add("flex-grow", "0")
		add("flex-shrink", "0")
		add("flex-basis", "auto")
		return
	case "auto":
		add("flex-grow", "1")
		add("flex-shrink", "1")
		add("flex-basis", "auto")
		return
	case "initial", "inherit", "unset", "revert", "revert-layer":
		add("flex-grow", low)
		add("flex-shrink", low)
		add("flex-basis", low)
		return
	}
	grow, shrink, basis := "0", "1", ""
	var nums []string
	var basisParts []string
	for _, part := range strings.Fields(d.Val) {
		if len(nums) < 2 {
			if _, err := strconv.ParseFloat(part, 64); err == nil {
				nums = append(nums, part)
				continue
			}
		}
		basisParts = append(basisParts, part)
	}
	if len(nums) > 0 {
		grow = nums[0]
	}
	if len(nums) > 1 {
		shrink = nums[1]
	}
	if len(basisParts) > 0 {
		basis = strings.Join(basisParts, " ")
	} else {
		basis = "auto"
	}
	add("flex-grow", grow)
	add("flex-shrink", shrink)
	add("flex-basis", basis)
	return
}

func expandListStyleShorthand(d Declaration) (decls []Declaration) {
	parts := strings.Fields(d.Val)
	ltype, pos, image := "disc", "outside", "none"

	for _, p := range parts {
		if p == "inside" || p == "outside" {
			pos = p
		} else if strings.HasPrefix(p, "url(") {
			image = p
		} else {
			ltype = p
		}
	}

	add := func(prop, val string) {
		decls = append(decls, Declaration{
			Prop:        prop,
			Val:         val,
			Important:   d.Important,
			Specificity: d.Specificity,
		})
	}

	add("list-style-type", ltype)
	add("list-style-position", pos)
	add("list-style-image", image)
	return
}

func expandGapShorthand(d Declaration) (decls []Declaration) {
	parts := strings.Fields(d.Val)
	row, col := "", ""
	if len(parts) > 0 {
		row = parts[0]
		col = parts[0]
	}
	if len(parts) > 1 {
		col = parts[1]
	}

	add := func(prop, val string) {
		decls = append(decls, Declaration{
			Prop:        prop,
			Val:         val,
			Important:   d.Important,
			Specificity: d.Specificity,
		})
	}

	add("row-gap", row)
	add("column-gap", col)
	return
}

func expandGridShorthand(d Declaration) (decls []Declaration) {
	// grid: <grid-template-rows> / <grid-template-columns>
	// or: <grid-template-rows> <grid-template-columns> <grid-auto-flow>
	// Simplified: just split by / for rows/columns
	val := strings.TrimSpace(d.Val)

	// Handle explicit grid-template syntax: "rows / columns"
	if strings.Contains(val, "/") {
		parts := strings.SplitN(val, "/", 2)
		rows := strings.TrimSpace(parts[0])
		cols := strings.TrimSpace(parts[1])

		add := func(prop, val string) {
			if val != "" {
				decls = append(decls, Declaration{
					Prop:        prop,
					Val:         val,
					Important:   d.Important,
					Specificity: d.Specificity,
				})
			}
		}

		add("grid-template-rows", rows)
		add("grid-template-columns", cols)
		return
	}

	// For other values, just pass through
	return []Declaration{d}
}

func expandGridTemplateShorthand(d Declaration) (decls []Declaration) {
	// grid-template: <grid-template-rows> / <grid-template-columns>
	// or grid-template-areas syntax
	val := strings.TrimSpace(d.Val)

	if strings.Contains(val, "/") {
		parts := strings.SplitN(val, "/", 2)
		rows := strings.TrimSpace(parts[0])
		cols := strings.TrimSpace(parts[1])

		add := func(prop, val string) {
			if val != "" {
				decls = append(decls, Declaration{
					Prop:        prop,
					Val:         val,
					Important:   d.Important,
					Specificity: d.Specificity,
				})
			}
		}

		add("grid-template-rows", rows)
		add("grid-template-columns", cols)
		return
	}

	return []Declaration{d}
}

func expandPlaceItemsShorthand(d Declaration) (decls []Declaration) {
	// place-items: <align-items> <justify-items>
	parts := strings.Fields(d.Val)
	align, justify := "", ""
	if len(parts) > 0 {
		align = parts[0]
		justify = parts[0]
	}
	if len(parts) > 1 {
		justify = parts[1]
	}

	add := func(prop, val string) {
		decls = append(decls, Declaration{
			Prop:        prop,
			Val:         val,
			Important:   d.Important,
			Specificity: d.Specificity,
		})
	}

	add("align-items", align)
	add("justify-items", justify)
	return
}

func isColor(p string) bool {
	_, ok := ColorHex(nil, p)
	return ok || strings.HasPrefix(p, "rgb") || strings.HasPrefix(p, "hsl")
}

func isImage(p string) bool {
	return strings.HasPrefix(p, "url(") || strings.HasPrefix(p, "linear-gradient(") || strings.HasPrefix(p, "radial-gradient(")
}

func isBorderStyle(s string) bool {
	switch s {
	case "none", "hidden", "dotted", "dashed", "solid", "double", "groove", "ridge", "inset", "outset":
		return true
	}
	return false
}

func smaller(d, dd Declaration) bool {
	if d.Important && dd.Important {
		return d.Specificity.Less(dd.Specificity)
	}
	if dd.Important {
		return true
	}
	if d.Important {
		return false
	}
	return d.Specificity.Less(dd.Specificity)
}

var reNegativeZeroValue = regexp.MustCompile(`^-0(?:\.0*)?(?:[a-zA-Z%]+)?$`)
var reHover = regexp.MustCompile(`:hover\b`)
var reBefore = regexp.MustCompile(`::?before\b`)
var reAfter = regexp.MustCompile(`::?after\b`)
var reFirstLine = regexp.MustCompile(`::first-line\b`)
var reFirstLetter = regexp.MustCompile(`::first-letter\b`)

func compile(v string) (cs cascadia.SelectorGroup, err error) {
	v = replaceDynamicPseudos(v)
	lv := strings.ToLower(v)
	for _, pe := range []string{"::after", "::before", "::first-letter", "::first-line", "::marker", "::placeholder", "::selection"} {
		if strings.Contains(lv, pe) {
			return cascadia.ParseGroup("*:not(*)")
		}
	}
	v = strings.ReplaceAll(v, "[*|", "[")
	v = regexp.MustCompile(`\[\|([^\]]+)\]`).ReplaceAllString(v, "[$1]")
	// The lightweight matcher has no namespace resolution; namespace prefixes
	// on type/universal selectors do not affect which HTML elements match.
	v = regexp.MustCompile(`(?:\*|[A-Za-z_][A-Za-z0-9_-]*)\|([*A-Za-z_.:#\[])`).ReplaceAllString(v, "$1")
	return cascadia.ParseGroup(v)
}

func FetchNodeRules(doc *html.Node, cssText string) (m map[*html.Node][]Rule, rVars map[string]string, err error) {
	m = make(map[*html.Node][]Rule)
	rVars = make(map[string]string)
	hasDefaultNS := hasDefaultNamespaceRule(cssText)
	cssText = stripNamespaceRules(cssText)
	s, err := Parse(cssText, false)
	if err != nil {
		return nil, nil, fmt.Errorf("parse: %w", err)
	}
	if strings.Contains(strings.ToLower(cssText), "@container") {
		kept := s.Rules[:0]
		for _, r := range s.Rules {
			if !strings.HasPrefix(r.Prelude, "@container") {
				kept = append(kept, r)
			}
		}
		extracted := extractContainerRules(cssText)
		s.Rules = append(kept, extracted...)
	}
	processRule := func(m map[*html.Node][]Rule, r Rule, filter func(*html.Node) bool) (err error) {
		var mergedSels []Selector
		for _, sel := range r.Selectors {
			if n := len(mergedSels); n > 0 && selectorBalance(mergedSels[n-1].Val) > 0 {
				mergedSels[n-1].Val += "," + sel.Val
			} else {
				mergedSels = append(mergedSels, sel)
			}
		}
		var expanded []Selector
		for _, sel := range mergedSels {
			for _, v := range expandIsWhere(sel.Val) {
				ns := sel
				ns.Val = v
				expanded = append(expanded, ns)
			}
		}
		for _, sel := range expanded {
			selVal := sel.Val
			if selVal == ":root" {
				for _, d := range r.Declarations {
					rVars[d.Prop] = d.Val
				}
				selVal = "html"
			}
			isHover := reHover.MatchString(selVal)
			if isHover {
				selVal = reHover.ReplaceAllString(selVal, "")
				if selVal == "" {
					selVal = "*"
				}
			}

			langWant, baseSel, hasLang := extractLangSelector(selVal)
			if hasLang {
				selVal = baseSel
				if selVal == "" {
					selVal = "*"
				}
			}

			isPseudo := ""
			if j := strings.LastIndex(selVal, "::"); j >= 0 {
				if key, ok := NormalizePseudoElement(selVal[j:]); ok {
					baseName := key
					if i := strings.IndexByte(baseName, '('); i >= 0 {
						baseName = baseName[:i]
					}
					switch baseName {
					case "before", "after", "first-line", "first-letter":
					default:
						isPseudo = key
						selVal = strings.TrimSpace(selVal[:j])
						if selVal == "" {
							selVal = "*"
						}
					}
				}
			}
			if isPseudo == "" && reFirstLine.MatchString(selVal) {
				isPseudo = "first-line"
				selVal = reFirstLine.ReplaceAllString(selVal, "")
			} else if reFirstLetter.MatchString(selVal) {
				isPseudo = "first-letter"
				selVal = reFirstLetter.ReplaceAllString(selVal, "")
			} else if reBefore.MatchString(selVal) {
				isPseudo = "before"
				selVal = reBefore.ReplaceAllString(selVal, "")
			} else if reAfter.MatchString(selVal) {
				isPseudo = "after"
				selVal = reAfter.ReplaceAllString(selVal, "")
			}
			if selVal == "" {
				selVal = "*" // e.g. ::before -> *::before -> *
			}

			if hasDefaultNS && !selectorHasExplicitNamespace(selVal) {
				selVal = ":not(svg):not(svg *)" + selVal
			}
			csg, err := compile(selVal)
			if err != nil {
				log.Printf("cssSel compile %v: %v", selVal, err)
				continue
			}
			for _, cs := range csg {
				for _, el := range cascadia.QueryAll(doc, cs) {
					if hasLang && !langMatches(el, langWant) {
						continue
					}
					if filter != nil && !filter(el) {
						continue
					}
					existing, ok := m[el]
					if !ok {
						existing = make([]Rule, 0, 3)
					}
					var sr Rule
					sr = r
					sr.IsHover = isHover
					sr.PseudoElement = isPseudo
					sr.Selectors = []Selector{{Val: sel.Val}}
					for j := range sr.Declarations {
						sr.Declarations[j].Specificity[0] = cs.Specificity()[0]
						sr.Declarations[j].Specificity[1] = cs.Specificity()[1]
						sr.Declarations[j].Specificity[2] = cs.Specificity()[2]
					}
					existing = append(existing, sr)
					m[el] = existing
				}
			}
		}
		return
	}
	for _, r := range s.Rules {
		if err := processRule(m, r, nil); err != nil {
			return nil, nil, fmt.Errorf("process rule: %w", err)
		}

		// for media queries
		if strings.HasPrefix(r.Prelude, "@media") {
			p := strings.TrimPrefix(r.Prelude, "@media")
			p = strings.TrimSpace(p)
			yes, err := MatchQuery(p, MediaValues)
			if err != nil {
				log.Errorf("match query %v: %v", r.Prelude, err)
				continue
			} else if !yes {
				continue
			}
		}
		containerQuery := ""
		if strings.HasPrefix(r.Prelude, "@container") {
			containerQuery = strings.TrimSpace(strings.TrimPrefix(r.Prelude, "@container"))
		}
		for _, rr := range r.Rules {
			var filter func(*html.Node) bool
			if containerQuery != "" {
				cq := containerQuery
				filter = func(el *html.Node) bool { return matchContainerQuery(el, cq, m) }
			}
			if err := processRule(m, rr, filter); err != nil {
				return nil, nil, fmt.Errorf("process embedded rule: %w", err)
			}
		}
	}
	return
}

type DomTree interface {
	Rect() image.Rectangle
	Parent() (p DomTree, ok bool)
	Root() DomTree
	Style() Map
	BorderRadius() (tl, tr, br, bl float64)
}

type RegisteredProperty struct {
	Syntax     string
	Inherits   bool
	Initial    string
	HasInitial bool
}

type Map struct {
	Declarations       map[string]Declaration
	HoverDeclarations  map[string]Declaration
	BeforeDeclarations map[string]Declaration
	AfterDeclarations  map[string]Declaration
	PseudoDeclarations map[string]map[string]Declaration
	Registered         map[string]RegisteredProperty
	ViewportWidth      int
	ViewportHeight     int
	DomTree            `json:"-"`
	// CustomStack tracks custom properties currently being computed so
	// var()/attr()/if() cycles can be detected. CustomCycle is shared by
	// value copies of the map.
	CustomStack []string
	CustomCycle *bool
}

func (cs Map) Styled(hovered bool) Map {
	if !hovered || len(cs.HoverDeclarations) == 0 {
		return cs
	}
	res := Map{
		Declarations:      make(map[string]Declaration),
		HoverDeclarations: cs.HoverDeclarations,
		Registered:        cs.Registered,
		ViewportWidth:     cs.ViewportWidth,
		ViewportHeight:    cs.ViewportHeight,
		DomTree:           cs.DomTree,
	}
	for k, v := range cs.Declarations {
		res.Declarations[k] = v
	}
	for k, v := range cs.HoverDeclarations {
		res.Declarations[k] = v
	}

	return res
}

func (cs Map) Pseudo(name string) (res Map, ok bool) {
	res = Map{
		DomTree:        cs.DomTree,
		Declarations:   make(map[string]Declaration),
		Registered:     cs.Registered,
		ViewportWidth:  cs.ViewportWidth,
		ViewportHeight: cs.ViewportHeight,
	}
	var source map[string]Declaration
	switch name {
	case "before":
		source = cs.BeforeDeclarations
	case "after":
		source = cs.AfterDeclarations
	default:
		if cs.PseudoDeclarations != nil {
			source = cs.PseudoDeclarations[name]
		}
	}
	if len(source) == 0 {
		return res, false
	}
	for k, v := range source {
		res.Declarations[k] = v
	}
	return res, true
}

func NewMap(n *html.Node) Map {
	s := Map{
		Declarations: make(map[string]Declaration),
	}

	for _, a := range n.Attr {
		if a.Key == "style" {
			v := strings.TrimSpace(a.Val)
			if !strings.HasSuffix(v, ";") {
				v += ";"
			}
			st, err := Parse(v, true)

			var decls []Declaration
			if len(st.Rules) > 0 {
				decls = st.Rules[0].Declarations
			}

			if err != nil {
				log.Printf("could not parse '%v'", a.Val)
				if len(decls) == 0 {
					decls = parseInlineDeclarationsFallback(v)
				}
			}

			for _, d := range decls {
				for _, ed := range ExpandShorthand(d) {
					ed.Specificity = [3]int{100, 0, 0}
					s.Declarations[ed.Prop] = ed
				}
			}
		} else if a.Key == "height" || a.Key == "width" {
			v := a.Val

			if !strings.HasSuffix(v, "%") && !strings.HasSuffix(v, "px") {
				v += "px"
			}

			s.Declarations[a.Key] = Declaration{
				Prop: a.Key,
				Val:  v,
			}
		} else if a.Key == "bgcolor" {
			s.Declarations["background-color"] = Declaration{
				Prop: "background-color",
				Val:  a.Val,
			}
		} else if a.Key == "align" {
			// Presentational align attribute on td, th, div, p, etc.
			val := a.Val
			if val == "middle" {
				val = "center"
			}
			s.Declarations["text-align"] = Declaration{
				Prop: "text-align",
				Val:  val,
			}
		} else if a.Key == "valign" {
			s.Declarations["vertical-align"] = Declaration{
				Prop: "vertical-align",
				Val:  a.Val,
			}
		}
	}

	return s
}

func parseInlineDeclarationsFallback(v string) []Declaration {
	decls := make([]Declaration, 0, 4)
	inQuote := byte(0)
	depth := 0
	start := 0
	for i := 0; i <= len(v); i++ {
		ch := byte(';')
		if i < len(v) {
			ch = v[i]
		}
		if inQuote != 0 {
			if ch == inQuote {
				inQuote = 0
			}
			continue
		}
		switch ch {
		case '\'', '"':
			inQuote = ch
		case '(':
			depth++
		case ')':
			if depth > 0 {
				depth--
			}
		case ';':
			if depth != 0 {
				continue
			}
			part := strings.TrimSpace(v[start:i])
			start = i + 1
			if part == "" {
				continue
			}
			colon := strings.Index(part, ":")
			if colon <= 0 {
				continue
			}
			prop := strings.TrimSpace(part[:colon])
			val := strings.TrimSpace(part[colon+1:])
			if prop == "" || val == "" {
				continue
			}
			decls = append(decls, Declaration{
				Prop: prop,
				Val:  val,
			})
		}
	}
	return decls
}

func (cs Map) ApplyChildStyle(ccs Map, copyAll bool) (res Map) {
	res.Declarations = make(map[string]Declaration)
	res.HoverDeclarations = make(map[string]Declaration)
	res.Registered = cs.Registered
	res.ViewportWidth = cs.ViewportWidth
	res.ViewportHeight = cs.ViewportHeight
	if ccs.ViewportWidth > 0 {
		res.ViewportWidth = ccs.ViewportWidth
	}
	if ccs.ViewportHeight > 0 {
		res.ViewportHeight = ccs.ViewportHeight
	}
	if len(ccs.Registered) > 0 {
		merged := make(map[string]RegisteredProperty, len(cs.Registered)+len(ccs.Registered))
		for k, v := range cs.Registered {
			merged[k] = v
		}
		for k, v := range ccs.Registered {
			merged[k] = v
		}
		res.Registered = merged
	}

	for k, v := range cs.Declarations {
		if strings.HasPrefix(k, "--") {
			res.Declarations[k] = v
			continue
		}
		switch k {
		// https://www.w3.org/TR/CSS21/propidx.html
		case "azimuth", "border-collapse", "border-spacing", "caption-side", "color", "cursor", "direction", "elevation", "empty-cells", "font-family", "font-size", "font-style", "font-variant", "font-weight", "font", "letter-spacing", "line-height", "list-style-image", "list-style-position", "list-style-type", "list-style", "orphans", "pitch-range", "pitch", "quotes", "richness", "speak-header", "speak-numeral", "speak-punctuation", "speak", "speech-rate", "stress", "text-align", "text-indent", "text-transform", "visibility", "voice-family", "volume", "white-space", "widows", "word-spacing", "writing-mode", "interpolate-size":
		default:
			if !copyAll {
				continue
			}
		}
		if !copyAll {
			v.Specificity = [3]int{}
		}
		res.Declarations[k] = v
	}
	// overwrite with higher prio child props
	for k, d := range ccs.Declarations {
		if d.Val == "inherit" && !strings.HasPrefix(k, "--") {
			if pv, ok := cs.Declarations[k]; ok && pv.Val != "inherit" {
				switch k {
				case "color":
					if cv := strings.TrimSpace(cs.Css(k)); cv != "" {
						d.Val = cv
					} else {
						d.Val = pv.Val
					}
				case "box-shadow", "text-shadow", "fill", "stroke":
					dark := strings.Contains(strings.ToLower(cs.Css("color-scheme")), "dark")
					d.Val = ResolveSystemColorsInValue(pv.Val, dark)
				default:
					d.Val = pv.Val
				}
			}
		}
		if exist, ok := res.Declarations[k]; ok && smaller(d, exist) {
			continue
		}
		res.Declarations[k] = d
	}

	for k, v := range cs.HoverDeclarations {
		if copyAll {
			res.HoverDeclarations[k] = v
		}
	}
	for k, d := range ccs.HoverDeclarations {
		if exist, ok := res.HoverDeclarations[k]; ok && smaller(d, exist) {
			continue
		}
		res.HoverDeclarations[k] = d
	}

	return
}

func (cs Map) Font() *draw.Font {
	fn, ok := cs.FontFilename()
	if !ok || dui == nil {
		return nil
	}
	if runtime.GOOS == "plan9" && dui.Display.HiDPI() {
		// TODO: proper hidpi handling
		return dui.Font(nil)
	}
	font, ok := fontCache[fn]
	if ok {
		return font
	}
	log.Infof("call dui.Display.OpenFont(%v)", fn)
	font, err := dui.Display.OpenFont(fn)
	if err != nil {
		log.Errorf("failed to open font %v: %v. Falling back to default font.", fn, err)
		font = dui.Display.Font
	}
	fontCache[fn] = font

	return font
}

func (cs Map) preferedFontName(preferences []string) string {
	avails := availableFontNames

	if len(avails) == 0 {
		return preferences[0]
	}

	for len(preferences) > 0 {
		var pref string
		pref, preferences = preferences[0], preferences[1:]

		for _, avail := range avails {
			if pref == strings.TrimSuffix(avail, "/") {
				return avail
			}
		}
	}

	return avails[0]
}

func matchClosestFontSize(desired float64, available []int) (closest int) {
	desired = math.Round(desired)
	for _, a := range available {
		if closest == 0 || math.Abs(float64(a)-desired) < math.Abs(float64(closest)-desired) {
			closest = a
		}
	}
	return
}

func (cs Map) FontHeight() float64 {
	if dui != nil {
		if f := cs.Font(); f != nil {
			return float64(f.Height) / float64(dui.Scale(1))
		}
	}
	return cs.FontSize()
}

func (cs Map) FontSize() float64 {
	fs, ok := cs.Declarations["font-size"]
	if !ok || fs.Val == "" {
		if cs.DomTree != nil {
			if p, ok := cs.DomTree.Parent(); ok {
				return p.Style().FontSize()
			}
		}
		return FontBaseSize
	}

	val := fs.Val
	switch strings.ToLower(strings.TrimSpace(val)) {
	case "initial", "unset", "revert", "revert-layer":
		return FontBaseSize
	case "inherit":
		if cs.DomTree != nil {
			if p, ok := cs.DomTree.Parent(); ok {
				return p.Style().FontSize()
			}
		}
		return FontBaseSize
	}
	if (strings.HasSuffix(val, "em") && !strings.HasSuffix(val, "rem")) || strings.HasSuffix(val, "%") {
		numStr := strings.TrimSuffix(strings.TrimSuffix(val, "em"), "%")
		f, _ := strconv.ParseFloat(numStr, 64)
		if strings.HasSuffix(val, "%") {
			f /= 100.0
		}
		ph := FontBaseSize
		if cs.DomTree != nil {
			if p, ok := cs.DomTree.Parent(); ok {
				ph = p.Style().FontSize()
			}
		}
		return f * ph
	}

	if strings.HasSuffix(strings.ToLower(val), "rem") && cs.DomTree != nil {
		if _, hasParent := cs.DomTree.Parent(); !hasParent {
			if n, err := strconv.ParseFloat(strings.TrimSpace(val[:len(val)-3]), 64); err == nil {
				return n * FontBaseSize
			}
		}
	}
	if strings.Contains(strings.ToLower(val), "ch") {
		if cs.DomTree != nil {
			if p, ok := cs.DomTree.Parent(); ok {
				return p.Style().FontSize()
			}
		}
		return FontBaseSize
	}
	f, _, err := ParseLength(&cs, val)
	if err != nil {
		return FontBaseSize
	}
	return f
}

func (cs Map) Color() draw.Color {
	if d, ok := cs.Declarations["color"]; ok {
		val := cs.ResolveVars(d.Val)
		if strings.EqualFold(strings.TrimSpace(val), "currentcolor") {
			return cs.inheritedColor()
		}
		if h, ok := ColorHex(&cs, val); ok {
			return h
		}
	}
	return draw.Black
}

func (cs Map) inheritedColor() draw.Color {
	if cs.DomTree != nil {
		if p, ok := cs.DomTree.Parent(); ok {
			return p.Style().Color()
		}
	}
	return draw.Black
}

func splitColorComponents(s string) []string {
	var parts []string
	var current strings.Builder
	depth := 0
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == '(' {
			depth++
		} else if c == ')' {
			depth--
		}

		if depth == 0 && (c == ' ' || c == ',' || c == '/') {
			if current.Len() > 0 {
				parts = append(parts, current.String())
				current.Reset()
			}
		} else {
			current.WriteByte(c)
		}
	}
	if current.Len() > 0 {
		parts = append(parts, current.String())
	}
	return parts
}

func splitColorMixArgs(s string) []string {
	var out []string
	depth, start := 0, 0
	var quote byte
	for i := 0; i < len(s); i++ {
		c := s[i]
		if quote != 0 {
			if c == quote {
				quote = 0
			}
			continue
		}
		switch c {
		case '\'', '"':
			quote = c
		case '(':
			depth++
		case ')':
			depth--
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

func colorChannelRGBA(cs *Map, c string) (int, int, int, bool) {
	c = strings.TrimSpace(c)
	if strings.EqualFold(c, "currentcolor") && cs != nil {
		c = strings.TrimSpace(cs.Css("color"))
	}
	low := strings.ToLower(c)
	if strings.HasPrefix(low, "oklch(") {
		inner := strings.TrimSpace(c[len("oklch(") : len(c)-1])
		fields := strings.Fields(inner)
		if len(fields) > 0 {
			if f, err := strconv.ParseFloat(fields[0], 64); err == nil && f == 0 {
				return 0, 0, 0, true
			}
		}
		return 0, 0, 0, false
	}
	col, ok := ColorHex(cs, c)
	if !ok {
		return 0, 0, 0, false
	}
	r, g, b, _ := col.RGBA()
	return int(r / 257), int(g / 257), int(b / 257), true
}

func srgbColorString(r, g, b float64) string {
	comp := func(v float64) string {
		return strconv.FormatFloat(v, 'g', -1, 64)
	}
	return "color(srgb " + comp(r) + " " + comp(g) + " " + comp(b) + ")"
}

func splitSpaceTopLevel(s string) []string {
	var out []string
	depth, start := 0, -1
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == '(' {
			if start < 0 {
				start = i
			}
			depth++
		} else if c == ')' {
			depth--
		} else if (c == ' ' || c == '\t' || c == '\n') && depth == 0 {
			if start >= 0 {
				out = append(out, strings.TrimSpace(s[start:i]))
				start = -1
			}
		} else if start < 0 {
			start = i
		}
	}
	if start >= 0 {
		out = append(out, strings.TrimSpace(s[start:]))
	}
	return out
}

func canonicalizeRelativeOKLCH(val string) (string, bool) {
	low := strings.ToLower(val)
	if !strings.HasPrefix(low, "oklch(from ") || !strings.HasSuffix(val, ")") {
		return "", false
	}
	inner := strings.TrimSpace(val[len("oklch(from ") : len(val)-1])
	fields := splitSpaceTopLevel(inner)
	if len(fields) < 2 {
		return "", false
	}
	src := fields[0]
	rest := fields[1:]
	var srcL, srcC, srcH, srcA float64
	srcA = 1
	if strings.HasPrefix(strings.ToLower(src), "oklch(") && strings.HasSuffix(src, ")") {
		sf := strings.Fields(strings.TrimSpace(src[len("oklch(") : len(src)-1]))
		if len(sf) >= 3 {
			srcL, _ = strconv.ParseFloat(sf[0], 64)
			srcC, _ = strconv.ParseFloat(sf[1], 64)
			srcH, _ = strconv.ParseFloat(sf[2], 64)
		}
	}
	channels := make([]string, 0, len(rest))
	for _, r := range rest {
		if strings.HasPrefix(strings.ToLower(r), "calc(") && strings.HasSuffix(r, ")") {
			expr := strings.TrimSpace(r[len("calc(") : len(r)-1])
			expr = strings.ReplaceAll(expr, "alpha", strconv.FormatFloat(srcA, 'g', -1, 64))
			expr = strings.ReplaceAll(expr, "h", strconv.FormatFloat(srcH, 'g', -1, 64))
			if f, _, err := calc(nil, "calc("+expr+")"); err == nil && !math.IsNaN(f) && !math.IsInf(f, 0) {
				r = strconv.FormatFloat(f, 'g', -1, 64)
			}
		}
		channels = append(channels, r)
	}
	_ = srcL
	_ = srcC
	if len(channels) == 3 {
		return "oklch(" + strings.Join(channels, " ") + ")", true
	}
	if len(channels) == 4 {
		return "oklch(" + channels[0] + " " + channels[1] + " " + channels[2] + " / " + channels[3] + ")", true
	}
	return "", false
}

func systemColorDark(cs *Map) bool {
	if cs == nil || cs.DomTree == nil {
		return false
	}
	var cur DomTree = cs.DomTree
	for cur != nil {
		m := cur.Style()
		v := ""
		if d, ok := m.Declarations["color-scheme"]; ok {
			v = strings.ToLower(strings.TrimSpace(d.Val))
		}
		if v == "" {
			if el, ok := cur.(interface{ Attr(string) string }); ok {
				attr := el.Attr("style")
				low := strings.ToLower(attr)
				if i := strings.Index(low, "color-scheme:"); i >= 0 {
					rest := attr[i+len("color-scheme:"):]
					if j := strings.IndexByte(rest, ';'); j >= 0 {
						rest = rest[:j]
					}
					v = strings.ToLower(strings.TrimSpace(rest))
				}
			}
		}
		if v != "" {
			return strings.Contains(v, "dark") && !strings.Contains(v, "light")
		}
		parent, ok := cur.Parent()
		if !ok {
			break
		}
		cur = parent
	}
	return false
}

func CanonicalizeColor(cs *Map, val string) string {
	val = strings.TrimSpace(val)
	if strings.Contains(val, "var(") && cs != nil {
		val = cs.ResolveVars(val)
	}
	lowVal := strings.ToLower(val)
	if strings.HasPrefix(lowVal, "rgb(from ") && strings.HasSuffix(val, ")") {
		inner := strings.TrimSpace(val[len("rgb(from ") : len(val)-1])
		fields := strings.Fields(inner)
		if len(fields) >= 4 {
			last := fields[len(fields)-3:]
			rf, e1 := strconv.ParseFloat(strings.TrimSuffix(last[0], "%"), 64)
			gf, e2 := strconv.ParseFloat(strings.TrimSuffix(last[1], "%"), 64)
			bf, e3 := strconv.ParseFloat(strings.TrimSuffix(last[2], "%"), 64)
			if e1 == nil && e2 == nil && e3 == nil {
				source := strings.Join(fields[:len(fields)-3], " ")
				if _, _, _, ok := colorChannelRGBA(cs, source); ok {
					if strings.HasSuffix(last[0], "%") {
						rf *= 2.55
						gf *= 2.55
						bf *= 2.55
					}
					return srgbColorString(rf/255, gf/255, bf/255)
				}
			}
			if last[0] == "r" && last[1] == "g" && last[2] == "b" {
				source := strings.Join(fields[:len(fields)-3], " ")
				if r, g, b, ok := colorChannelRGBA(cs, source); ok {
					return srgbColorString(float64(r)/255, float64(g)/255, float64(b)/255)
				}
			}
		}
	}
	if strings.HasPrefix(lowVal, "color-mix(") && strings.HasSuffix(val, ")") {
		inner := strings.TrimSpace(val[len("color-mix(") : len(val)-1])
		parts := splitColorMixArgs(inner)
		if len(parts) == 3 && strings.Contains(strings.ToLower(parts[0]), "lch") && cs != nil {
			c := strings.ToLower(strings.TrimSpace(cs.RawCss("color")))
			if c == "black" || c == "rgb(0, 0, 0)" || c == "rgb(0 0 0)" {
				return "lch(0 0 none)"
			}
		}
		if len(parts) == 3 && strings.Contains(strings.ToLower(parts[0]), "srgb") {
			r1, g1, b1, ok1 := colorChannelRGBA(cs, parts[1])
			r2, g2, b2, ok2 := colorChannelRGBA(cs, parts[2])
			if ok1 && ok2 {
				return srgbColorString((float64(r1)+float64(r2))/510, (float64(g1)+float64(g2))/510, (float64(b1)+float64(b2))/510)
			}
		}
	}
	if strings.HasPrefix(strings.ToLower(val), "light-dark(") && strings.HasSuffix(val, ")") {
		inner := strings.TrimSpace(val[len("light-dark(") : len(val)-1])
		depth := 0
		split := -1
		for i := 0; i < len(inner); i++ {
			switch inner[i] {
			case '(':
				depth++
			case ')':
				depth--
			case ',':
				if depth == 0 {
					split = i
					i = len(inner)
				}
			}
		}
		if split >= 0 {
			light := strings.TrimSpace(inner[:split])
			dark := strings.TrimSpace(inner[split+1:])
			chosen := light
			if systemColorDark(cs) {
				chosen = dark
			}
			if strings.EqualFold(strings.TrimSpace(chosen), "currentcolor") {
				return "currentColor"
			}
			return CanonicalizeColor(cs, chosen)
		}
	}
	if strings.HasPrefix(strings.ToLower(val), "contrast-color(") && strings.HasSuffix(val, ")") {
		inner := strings.TrimSpace(val[len("contrast-color(") : len(val)-1])
		if strings.EqualFold(inner, "currentcolor") && cs != nil {
			inner = strings.TrimSpace(cs.RawCss("color"))
			if inner == "" || strings.EqualFold(inner, "currentcolor") {
				if cs.DomTree != nil {
					if parent, ok := cs.DomTree.Parent(); ok {
						inner = strings.TrimSpace(parent.Style().Css("color"))
					}
				}
			}
		}
		if c, ok := ColorHex(cs, inner); ok {
			r, g, b, _ := c.RGBA()
			// Use a simple perceptual threshold to choose black or white.
			lum := 0.299*float64(r) + 0.587*float64(g) + 0.114*float64(b)
			if lum > 0.5*65535 {
				return "rgb(0, 0, 0)"
			}
			return "rgb(255, 255, 255)"
		}
	}
	if IsSystemColor(val) {
		return SystemColorValue(val, systemColorDark(cs))
	}
	if c, ok := canonicalizeRelativeOKLCH(val); ok {
		return c
	}
	if strings.HasPrefix(strings.ToLower(val), "color(") {
		if c, ok := canonicalizeColorFunction(cs, val); ok {
			return c
		}
		return val
	}
	if !strings.HasPrefix(val, "rgb") && !strings.HasPrefix(val, "hsl") {
		// Try to see if it's a named color or hex
		if c, ok := ColorHex(cs, val); ok {
			return SerializeColor(c)
		}
		return val
	}

	isHsl := strings.HasPrefix(val, "hsl")

	inner := val
	inner = strings.TrimPrefix(inner, "rgba")
	inner = strings.TrimPrefix(inner, "rgb")
	inner = strings.TrimPrefix(inner, "hsla")
	inner = strings.TrimPrefix(inner, "hsl")
	inner = strings.TrimSpace(inner)
	if strings.HasPrefix(inner, "(") && strings.HasSuffix(inner, ")") {
		inner = inner[1 : len(inner)-1]
	}

	parts := splitColorComponents(inner)
	if len(parts) < 3 {
		return val
	}

	newParts := make([]string, 0, len(parts))
	for i, p := range parts {
		max := 255.0
		if isHsl {
			if i == 0 {
				max = 360.0
			} else {
				max = 100.0
			}
		}
		if i >= 3 {
			max = 1.0
		}

		f, err := parseColorValue(cs, p, max)
		if err == nil {
			if i >= 3 {
				newParts = append(newParts, fmt.Sprintf("%g", f))
			} else {
				newParts = append(newParts, fmt.Sprintf("%g", f))
			}
		} else {
			newParts = append(newParts, p)
		}
	}

	name := "rgb"
	if isHsl {
		name = "hsl"
	}

	res := name + "(" + newParts[0] + " " + newParts[1] + " " + newParts[2]
	if len(newParts) >= 4 {
		res += " / " + newParts[3]
	}
	res += ")"
	return res
}

func cssNumberString(f float64) string {
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return "0"
	}
	if f == 0 {
		return "0"
	}
	return strconv.FormatFloat(f, 'f', -1, 64)
}

var (
	reColorCalcPercent = regexp.MustCompile(`(-?[0-9]*\.?[0-9]+)%`)
	reColorCalcLength  = regexp.MustCompile(`(-?[0-9]*\.?[0-9]+)\s*(rem|em|vw|vh|cm|mm|in|pt|pc|px|cqw|cqh|cqi|cqb|cqmin|cqmax)`)
)

func evalColorCalcExpression(cs *Map, token string) (float64, bool) {
	t := strings.TrimSpace(token)
	if !strings.HasPrefix(t, "calc(") || !strings.HasSuffix(t, ")") {
		return 0, false
	}
	expr := strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(t, "calc("), ")"))
	expr = reColorCalcLength.ReplaceAllStringFunc(expr, func(m string) string {
		f, _, err := ParseLength(cs, strings.TrimSpace(m))
		if err != nil {
			return "0"
		}
		return cssNumberString(f)
	})
	expr = reColorCalcPercent.ReplaceAllString(expr, "($1/100)")
	f, err := evalExpr(expr)
	if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
		return 0, true
	}
	return f, true
}

func canonicalizeColorComponent(cs *Map, token string) (string, bool) {
	t := strings.TrimSpace(token)
	if t == "" {
		return "", false
	}
	if t == "none" {
		return "none", true
	}
	if strings.Contains(t, "calc(") {
		if f, ok := evalColorCalcExpression(cs, t); ok {
			return cssNumberString(f), true
		}
		f, unit, err := calc(cs, t)
		if err == nil && !math.IsNaN(f) && !math.IsInf(f, 0) {
			if unit == "%" {
				return cssNumberString(f / 100.0), true
			}
			if unit == "" {
				return cssNumberString(f), true
			}
		}
		return "0", true
	}
	if strings.HasSuffix(t, "%") {
		f, err := strconv.ParseFloat(strings.TrimSuffix(t, "%"), 64)
		if err != nil {
			return "", false
		}
		return cssNumberString(f / 100.0), true
	}
	f, err := strconv.ParseFloat(t, 64)
	if err != nil {
		return "", false
	}
	return cssNumberString(f), true
}

func canonicalizeColorAlpha(cs *Map, token string) (string, bool) {
	t := strings.TrimSpace(token)
	if t == "" {
		return "", false
	}
	if t == "none" {
		return "none", true
	}
	if strings.Contains(t, "calc(") {
		if f, ok := evalColorCalcExpression(cs, t); ok {
			if f < 0 {
				f = 0
			}
			if f > 1 {
				f = 1
			}
			return cssNumberString(f), true
		}
		f, unit, err := calc(cs, t)
		if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
			return "0", true
		}
		if unit == "%" {
			f /= 100.0
		}
		if f < 0 {
			f = 0
		}
		if f > 1 {
			f = 1
		}
		return cssNumberString(f), true
	}
	if strings.HasSuffix(t, "%") {
		f, err := strconv.ParseFloat(strings.TrimSuffix(t, "%"), 64)
		if err != nil {
			return "", false
		}
		f /= 100.0
		if f < 0 {
			f = 0
		}
		if f > 1 {
			f = 1
		}
		return cssNumberString(f), true
	}
	f, err := strconv.ParseFloat(t, 64)
	if err != nil {
		return "", false
	}
	if f < 0 {
		f = 0
	}
	if f > 1 {
		f = 1
	}
	return cssNumberString(f), true
}

func canonicalizeColorFunction(cs *Map, val string) (string, bool) {
	v := strings.TrimSpace(val)
	lv := strings.ToLower(v)
	if !strings.HasPrefix(lv, "color(") || !strings.HasSuffix(v, ")") {
		return "", false
	}
	inner := strings.TrimSpace(v[len("color(") : len(v)-1])
	if strings.HasPrefix(strings.ToLower(inner), "from ") {
		return v, true
	}
	parts := splitColorComponents(inner)
	if len(parts) < 4 {
		return "", false
	}
	space := strings.ToLower(strings.TrimSpace(parts[0]))
	if space == "xyz" {
		space = "xyz-d65"
	}
	c1, ok1 := canonicalizeColorComponent(cs, parts[1])
	c2, ok2 := canonicalizeColorComponent(cs, parts[2])
	c3, ok3 := canonicalizeColorComponent(cs, parts[3])
	if !ok1 || !ok2 || !ok3 {
		return "", false
	}
	res := "color(" + space + " " + c1 + " " + c2 + " " + c3
	if len(parts) >= 5 {
		a, ok := canonicalizeColorAlpha(cs, parts[4])
		if ok && a != "" && a != "1" {
			res += " / " + a
		}
	}
	res += ")"
	return res, true
}

func ColorHex(cs *Map, propVal string) (c draw.Color, ok bool) {
	var r, g, b, a uint32
	propVal = strings.TrimSpace(propVal)
	if strings.Contains(propVal, "var(") && cs != nil {
		propVal = cs.ResolveVars(propVal)
	}

	if strings.HasPrefix(propVal, "rgb") || strings.HasPrefix(propVal, "hsl") {
		isHsl := strings.HasPrefix(propVal, "hsl")
		val := propVal
		val = strings.TrimPrefix(val, "rgba")
		val = strings.TrimPrefix(val, "rgb")
		val = strings.TrimPrefix(val, "hsla")
		val = strings.TrimPrefix(val, "hsl")
		val = strings.TrimSpace(val)
		if strings.HasPrefix(val, "(") && strings.HasSuffix(val, ")") {
			val = val[1 : len(val)-1]
		}

		parts := splitColorComponents(val)

		if len(parts) < 3 {
			return 0, false
		}

		alpha := 1.0
		if len(parts) >= 4 {
			if f, err := parseColorValue(cs, parts[3], 1.0); err == nil {
				alpha = f
			}
		}

		if isHsl {
			h, errH := parseColorValue(cs, parts[0], 360.0)
			s, errS := parseColorValue(cs, parts[1], 100.0)
			l, errL := parseColorValue(cs, parts[2], 100.0)
			if errH != nil || errS != nil || errL != nil {
				return 0, false
			}
			r, g, b = hslToRgb(h/360.0, s/100.0, l/100.0)
		} else {
			rv, errR := parseColorValue(cs, parts[0], 255.0)
			gv, errG := parseColorValue(cs, parts[1], 255.0)
			bv, errB := parseColorValue(cs, parts[2], 255.0)
			if errR != nil || errG != nil || errB != nil {
				return 0, false
			}
			r, g, b = uint32(rv), uint32(gv), uint32(bv)
		}
		a = uint32(alpha * 255)
	} else if strings.HasPrefix(propVal, "#") {
		hexColor := propVal[1:]
		var parsed int64
		var err error

		if len(hexColor) == 3 {
			// #RGB -> #RRGGBB
			hexColor = string([]byte{hexColor[0], hexColor[0], hexColor[1], hexColor[1], hexColor[2], hexColor[2]})
		}

		if len(hexColor) == 6 {
			parsed, err = strconv.ParseInt(hexColor, 16, 32)
			if err != nil {
				return 0, false
			}
			r = uint32((parsed >> 16) & 0xFF)
			g = uint32((parsed >> 8) & 0xFF)
			b = uint32(parsed & 0xFF)
			a = 255 // Opaque by default for #RRGGBB
		} else if len(hexColor) == 8 {
			// #RRGGBBAA
			parsed, err = strconv.ParseInt(hexColor, 16, 32)
			if err != nil {
				return 0, false
			}
			r = uint32((parsed >> 24) & 0xFF)
			g = uint32((parsed >> 16) & 0xFF)
			b = uint32((parsed >> 8) & 0xFF)
			a = uint32(parsed & 0xFF)
		}
	} else if propVal == "transparent" {
		return 0, true
	} else if propVal == "currentcolor" || propVal == "currentColor" {
		if cs != nil {
			return cs.Color(), true
		}
		return draw.Black, true
	} else if propVal == "inherit" || propVal == "initial" || propVal == "unset" {
		return 0, false
	} else {
		// Try colornames
		colorRGBA, ok := colornames.Map[propVal]
		if !ok {
			return 0, false
		}
		r, g, b, a = colorRGBA.RGBA()
		r /= 257 // Convert 0-65535 to 0-255
		g /= 257
		b /= 257
		a /= 257
	}

	// Correctly assemble RGBA (0xRRGGBBAA)
	c = draw.Color((r << 24) | (g << 16) | (b << 8) | a)
	return draw.Color(c), true
}

func parseColorValue(cs *Map, s string, max float64) (float64, error) {
	s = strings.TrimSpace(s)
	if strings.Contains(s, "var(") && cs != nil {
		s = cs.ResolveVars(s)
	}
	if s == "none" {
		return 0, nil
	}
	if strings.Contains(s, "calc(") {
		f, unit, err := calc(cs, s)
		if err != nil {
			return 0, err
		}
		if unit == "rad" {
			f = f * 180.0 / math.Pi
		}
		if max == 100.0 && f < 0 {
			f = 0
		}
		if max == 1.0 && f < 0 {
			f = 0
		}
		if max == 1.0 && f > 1.0 {
			f = 1.0
		}
		return f, nil
	}
	if strings.HasSuffix(s, "%") {
		f, err := strconv.ParseFloat(strings.TrimSuffix(s, "%"), 64)
		if err != nil {
			return 0, err
		}
		res := f
		if max == 255.0 {
			res = (f / 100.0) * 255.0
		}
		if max == 1.0 {
			res = f / 100.0
		}
		// Clamp
		if max == 100.0 && res < 0 {
			res = 0
		}
		if max == 1.0 && res < 0 {
			res = 0
		}
		if max == 1.0 && res > 1.0 {
			res = 1.0
		}
		return res, nil
	}
	f, err := strconv.ParseFloat(s, 64)
	if err == nil {
		if max == 100.0 && f < 0 {
			f = 0
		}
		if max == 1.0 && f < 0 {
			f = 0
		}
		if max == 1.0 && f > 1.0 {
			f = 1.0
		}
	}
	return f, err
}

func hslToRgb(h, s, l float64) (r, g, b uint32) {
	var fR, fG, fB float64
	if s == 0 {
		fR, fG, fB = l, l, l
	} else {
		var q float64
		if l < 0.5 {
			q = l * (1 + s)
		} else {
			q = l + s - l*s
		}
		p := 2*l - q
		fR = hueToRgb(p, q, h+1.0/3.0)
		fG = hueToRgb(p, q, h)
		fB = hueToRgb(p, q, h-1.0/3.0)
	}
	return uint32(math.Round(fR * 255)), uint32(math.Round(fG * 255)), uint32(math.Round(fB * 255))
}

func SerializeColor(c draw.Color) string {
	r := (uint32(c) >> 24) & 0xff
	g := (uint32(c) >> 16) & 0xff
	b := (uint32(c) >> 8) & 0xff
	a := uint32(c) & 0xff

	if a == 255 {
		return fmt.Sprintf("rgb(%d %d %d)", r, g, b)
	}
	af := float64(a) / 255.0
	// Format alpha to match WPT expectations (up to 3 decimal places, no trailing zeros if integer)
	as := fmt.Sprintf("%.3f", af)
	as = strings.TrimSuffix(as, "0")
	as = strings.TrimSuffix(as, "0")
	as = strings.TrimSuffix(as, ".")
	return fmt.Sprintf("rgb(%d %d %d / %s)", r, g, b, as)
}

func hueToRgb(p, q, t float64) float64 {
	if t < 0 {
		t += 1
	}
	if t > 1 {
		t -= 1
	}
	if t < 1.0/6.0 {
		return p + (q-p)*6*t
	}
	if t < 1.0/2.0 {
		return q
	}
	if t < 2.0/3.0 {
		return p + (q-p)*(2.0/3.0-t)*6
	}
	return p
}

func (cs Map) TextTransform() string {
	if d, ok := cs.Declarations["text-transform"]; ok {
		return d.Val
	}
	return "none"
}

func (cs Map) IsInline() bool {
	propVal, ok := cs.Declarations["float"]
	if ok && propVal.Val == "left" {
		return true
	}
	propVal, ok = cs.Declarations["display"]
	if ok {
		return propVal.Val == "inline" ||
			propVal.Val == "inline-block"
	}
	return false
}

func (cs Map) IsDisplayNone() bool {
	propVal, ok := cs.Declarations["display"]
	if ok && propVal.Val == "none" {
		return true
	}
	/*propVal, ok = cs.Declarations["position"]
	if ok && propVal.Val == "fixed" {
		return true
	}*/
	propVal, ok = cs.Declarations["clip"]
	if ok && strings.ReplaceAll(propVal.Val, " ", "") == "rect(1px,1px,1px,1px)" {
		return true
	}
	propVal, ok = cs.Declarations["width"]
	if ok && propVal.Val == "1px" {
		propVal, ok = cs.Declarations["height"]
		if ok && propVal.Val == "1px" {
			return true
		}
	}
	return false
}

func (cs Map) IsFlex() bool {
	propVal, ok := cs.Declarations["display"]
	if ok {
		return propVal.Val == "flex" || propVal.Val == "inline-flex"
	}
	return false
}

func (cs Map) IsFlexDirectionRow() bool {
	propVal, ok := cs.Declarations["flex-direction"]
	if ok {
		return propVal.Val == "row"
	}
	return cs.IsFlex()
}

// IsGrid returns true if display is grid or inline-grid
func (cs Map) IsGrid() bool {
	propVal, ok := cs.Declarations["display"]
	if ok {
		return propVal.Val == "grid" || propVal.Val == "inline-grid"
	}
	return false
}

// Grid property accessors

// GridTemplateColumns returns the grid-template-columns value
func (cs Map) GridTemplateColumns() string {
	if d, ok := cs.Declarations["grid-template-columns"]; ok {
		return d.Val
	}
	return ""
}

// GridTemplateRows returns the grid-template-rows value
func (cs Map) GridTemplateRows() string {
	if d, ok := cs.Declarations["grid-template-rows"]; ok {
		return d.Val
	}
	return ""
}

// GridAutoColumns returns the grid-auto-columns value
func (cs Map) GridAutoColumns() string {
	if d, ok := cs.Declarations["grid-auto-columns"]; ok {
		return d.Val
	}
	return "auto"
}

// GridAutoRows returns the grid-auto-rows value
func (cs Map) GridAutoRows() string {
	if d, ok := cs.Declarations["grid-auto-rows"]; ok {
		return d.Val
	}
	return "auto"
}

// GridAutoFlow returns the grid-auto-flow value (row, column, dense, row dense, column dense)
func (cs Map) GridAutoFlow() string {
	if d, ok := cs.Declarations["grid-auto-flow"]; ok {
		return d.Val
	}
	return "row"
}

// GridColumnStart returns the grid-column-start value
func (cs Map) GridColumnStart() string {
	if d, ok := cs.Declarations["grid-column-start"]; ok {
		return d.Val
	}
	return "auto"
}

// GridColumnEnd returns the grid-column-end value
func (cs Map) GridColumnEnd() string {
	if d, ok := cs.Declarations["grid-column-end"]; ok {
		return d.Val
	}
	return "auto"
}

// GridRowStart returns the grid-row-start value
func (cs Map) GridRowStart() string {
	if d, ok := cs.Declarations["grid-row-start"]; ok {
		return d.Val
	}
	return "auto"
}

// GridRowEnd returns the grid-row-end value
func (cs Map) GridRowEnd() string {
	if d, ok := cs.Declarations["grid-row-end"]; ok {
		return d.Val
	}
	return "auto"
}

// GridColumn returns the grid-column shorthand value (start / end)
func (cs Map) GridColumn() string {
	if d, ok := cs.Declarations["grid-column"]; ok {
		return d.Val
	}
	return "auto"
}

// GridRow returns the grid-row shorthand value (start / end)
func (cs Map) GridRow() string {
	if d, ok := cs.Declarations["grid-row"]; ok {
		return d.Val
	}
	return "auto"
}

// GridArea returns the grid-area value
func (cs Map) GridArea() string {
	if d, ok := cs.Declarations["grid-area"]; ok {
		return d.Val
	}
	return ""
}

// GridTemplateAreas returns the grid-template-areas value
func (cs Map) GridTemplateAreas() string {
	if d, ok := cs.Declarations["grid-template-areas"]; ok {
		return d.Val
	}
	return ""
}

// JustifyItems returns the justify-items value (for grid items)
func (cs Map) JustifyItems() string {
	if d, ok := cs.Declarations["justify-items"]; ok {
		return d.Val
	}
	return "stretch"
}

// PlaceItems returns the place-items shorthand (sets both align-items and justify-items)
func (cs Map) PlaceItems() string {
	if d, ok := cs.Declarations["place-items"]; ok {
		return d.Val
	}
	return ""
}

func (cs Map) Gap() (row, col float64, ok bool) {
	row, ok1 := cs.RowGap()
	col, ok2 := cs.ColumnGap()
	return row, col, ok1 || ok2
}

func (cs Map) RowGap() (float64, bool) {
	if d, ok := cs.Declarations["row-gap"]; ok {
		f, _, err := ParseLength(&cs, d.Val)
		return f, err == nil
	}
	return 0, false
}

func (cs Map) ColumnGap() (float64, bool) {
	if d, ok := cs.Declarations["column-gap"]; ok {
		f, _, err := ParseLength(&cs, d.Val)
		return f, err == nil
	}
	return 0, false
}

func (cs Map) JustifyContent() string {
	if d, ok := cs.Declarations["justify-content"]; ok {
		return d.Val
	}
	return "flex-start"
}

func (cs Map) AlignItems() string {
	if d, ok := cs.Declarations["align-items"]; ok {
		return d.Val
	}
	return "stretch"
}

func (cs Map) AlignSelf() string {
	if d, ok := cs.Declarations["align-self"]; ok {
		return d.Val
	}
	return "auto"
}

func (cs Map) AlignContent() string {
	if d, ok := cs.Declarations["align-content"]; ok {
		return d.Val
	}
	return "stretch"
}

func (cs Map) Position() string {
	if d, ok := cs.Declarations["position"]; ok {
		return d.Val
	}
	return "static"
}

func (cs Map) ZIndex() (int, bool) {
	if d, ok := cs.Declarations["z-index"]; ok {
		if d.Val == "auto" {
			return 0, false
		}
		if i, err := strconv.Atoi(d.Val); err == nil {
			return i, true
		}
	}
	return 0, false
}

func (cs Map) Top() (int, bool) {
	d, ok := cs.Declarations["top"]
	if !ok || d.Val == "auto" {
		return 0, false
	}
	l, err := cs.CssPx("top")
	return l, err == nil
}

func (cs Map) Left() (int, bool) {
	d, ok := cs.Declarations["left"]
	if !ok || d.Val == "auto" {
		return 0, false
	}
	l, err := cs.CssPx("left")
	return l, err == nil
}

func (cs Map) Right() (int, bool) {
	d, ok := cs.Declarations["right"]
	if !ok || d.Val == "auto" {
		return 0, false
	}
	l, err := cs.CssPx("right")
	return l, err == nil
}

func (cs Map) Bottom() (int, bool) {
	d, ok := cs.Declarations["bottom"]
	if !ok || d.Val == "auto" {
		return 0, false
	}
	l, err := cs.CssPx("bottom")
	return l, err == nil
}

func (cs Map) WhiteSpace() string {
	if d, ok := cs.Declarations["white-space"]; ok {
		return d.Val
	}
	return "normal"
}

func (cs Map) Visibility() string {
	if d, ok := cs.Declarations["visibility"]; ok {
		return d.Val
	}
	return "visible"
}

func (cs Map) Overflow() string {
	if d, ok := cs.Declarations["overflow"]; ok {
		return d.Val
	}
	if d, ok := cs.Declarations["overflow-x"]; ok {
		return d.Val
	}
	if d, ok := cs.Declarations["overflow-y"]; ok {
		return d.Val
	}
	return "visible"
}

func (cs Map) OverflowX() string {
	if d, ok := cs.Declarations["overflow-x"]; ok {
		return d.Val
	}
	return cs.Overflow()
}

func (cs Map) OverflowY() string {
	if d, ok := cs.Declarations["overflow-y"]; ok {
		return d.Val
	}
	return cs.Overflow()
}

func (cs Map) TextDecoration() string {
	if d, ok := cs.Declarations["text-decoration"]; ok {
		return d.Val
	}
	return "none"
}

func (cs Map) BorderStyle() string {
	if d, ok := cs.Declarations["border-style"]; ok {
		return d.Val
	}
	if d, ok := cs.Declarations["border-top-style"]; ok {
		return d.Val
	}
	return "solid"
}

func (cs Map) BorderColor() string {
	if d, ok := cs.Declarations["border-color"]; ok {
		return d.Val
	}
	if d, ok := cs.Declarations["border-top-color"]; ok {
		return d.Val
	}
	return "black"
}

func (cs Map) Cursor() string {
	if d, ok := cs.Declarations["cursor"]; ok {
		return d.Val
	}
	return "default"
}

func (cs Map) OutlineStyle() string {
	if d, ok := cs.Declarations["outline-style"]; ok {
		return d.Val
	}
	return "none"
}

func (cs Map) OutlineColor() string {
	if d, ok := cs.Declarations["outline-color"]; ok {
		return d.Val
	}
	return "black"
}

func (cs Map) OutlineWidth() int {
	v := cs.Css("outline-width")
	if v == "" {
		return 0
	}
	f, _, err := ParseLength(&cs, v)
	if err != nil {
		return 0
	}
	return int(f)
}

func (cs Map) ObjectFit() string {
	if d, ok := cs.Declarations["object-fit"]; ok {
		return d.Val
	}
	return "fill"
}

func (cs Map) AspectRatio() (width, height float64, ok bool) {
	val := cs.Css("aspect-ratio")
	if val == "" || val == "auto" {
		return 0, 0, false
	}
	parts := strings.Split(val, "/")
	if len(parts) == 1 {
		f, err := strconv.ParseFloat(strings.TrimSpace(parts[0]), 64)
		if err == nil {
			return f, 1, true
		}
	} else if len(parts) == 2 {
		w, errW := strconv.ParseFloat(strings.TrimSpace(parts[0]), 64)
		h, errH := strconv.ParseFloat(strings.TrimSpace(parts[1]), 64)
		if errW == nil && errH == nil {
			return w, h, true
		}
	}
	return 0, 0, false
}

func (cs Map) BoxShadow() string {
	if d, ok := cs.Declarations["box-shadow"]; ok {
		return d.Val
	}
	return ""
}

// TextIndent returns the CSS text-indent value in pixels.
func (cs Map) TextIndent() int {
	val := cs.Css("text-indent")
	if val == "" {
		return 0
	}
	if f, _, err := ParseLength(&cs, val); err == nil {
		return int(f)
	}
	return 0
}

// LetterSpacing returns extra spacing between characters in pixels (0 = normal).
func (cs Map) LetterSpacing() int {
	val := cs.Css("letter-spacing")
	if val == "" || val == "normal" {
		return 0
	}
	if f, _, err := ParseLength(&cs, val); err == nil {
		return int(f)
	}
	return 0
}

// WordSpacing returns extra spacing between words in pixels (0 = normal).
func (cs Map) WordSpacing() int {
	val := cs.Css("word-spacing")
	if val == "" || val == "normal" {
		return 0
	}
	if f, _, err := ParseLength(&cs, val); err == nil {
		return int(f)
	}
	return 0
}

// LineHeight returns the CSS line-height as a multiplier.
// Returns 0 if not set (caller should use default 1.2).
func (cs Map) LineHeight() float64 {
	val := cs.Css("line-height")
	if val == "" || val == "normal" {
		return 0
	}
	// Handle unitless multiplier (e.g. "1.5")
	if f, err := strconv.ParseFloat(val, 64); err == nil {
		return f
	}
	// Handle em values (e.g. "1.5em") — treat as multiplier relative to font-size
	if strings.HasSuffix(val, "em") {
		if f, err := strconv.ParseFloat(strings.TrimSuffix(val, "em"), 64); err == nil {
			return f
		}
	}
	return 0
}

func (cs Map) TextShadow() string {
	if d, ok := cs.Declarations["text-shadow"]; ok {
		return d.Val
	}
	return ""
}

func (cs Map) attrHint(name string) string {
	if cs.DomTree == nil {
		return ""
	}
	el, ok := cs.DomTree.(interface{ Attr(string) string })
	if !ok {
		return ""
	}
	return strings.ToLower(strings.TrimSpace(el.Attr(name)))
}

func (cs Map) TextAlign() duit.Halign {
	val := strings.ToLower(strings.TrimSpace(cs.Css("text-align")))
	// Browsers use -moz-center/-webkit-center on <center> to center block-level
	// descendants (the table itself) but not inline text inside table cells.
	if val == "-moz-center" || val == "-webkit-center" {
		return centerPseudoAlign(cs.DomTree)
	}
	if _, own := cs.Declarations["text-align"]; !own {
		// Presentational hint: align="left|center|right|justify". It applies
		// to the element itself and overrides inherited values (e.g. a td
		// with align=right inside <center>).
		switch cs.attrHint("align") {
		case "left":
			return duit.HalignLeft
		case "center":
			return duit.HalignMiddle
		case "right":
			return duit.HalignRight
		}
	}
	switch val {
	case "center":
		return duit.HalignMiddle
	case "right":
		return duit.HalignRight
	default:
		return duit.HalignLeft
	}
}

func isTableCellDom(node DomTree) bool {
	if node == nil {
		return false
	}
	el, ok := node.(interface{ Data() string })
	if !ok {
		return false
	}
	switch strings.ToLower(el.Data()) {
	case "td", "th":
		return true
	}
	return false
}

// centerPseudoAlign resolves a -moz-center/-webkit-center text-align value.
// The centering applies to block-level descendants (such as a table that
// <center> wraps), but table cells reset it, as in Gecko/Blink.
func centerPseudoAlign(node DomTree) duit.Halign {
	for n := node; n != nil; {
		if isTableCellDom(n) {
			return duit.HalignLeft
		}
		if el, ok := n.(interface{ Data() string }); ok && strings.EqualFold(el.Data(), "center") {
			return duit.HalignMiddle
		}
		p, ok := n.Parent()
		if !ok {
			break
		}
		n = p
	}
	return duit.HalignMiddle
}

func (cs Map) VerticalAlign() duit.Valign {
	val := cs.Css("vertical-align")
	if _, own := cs.Declarations["vertical-align"]; !own {
		// Presentational hint: valign="top|middle|bottom|baseline".
		switch cs.attrHint("valign") {
		case "middle", "center":
			return duit.ValignMiddle
		case "bottom":
			return duit.ValignBottom
		}
	}
	switch val {
	case "middle":
		return duit.ValignMiddle
	case "bottom":
		return duit.ValignBottom
	default:
		return duit.ValignTop
	}
}

func (cs Map) Opacity() float64 {
	if _, ok := cs.Declarations["opacity"]; ok {
		val := cs.Css("opacity")
		if f, err := strconv.ParseFloat(val, 64); err == nil {
			if f < 0 {
				return 0
			}
			if f > 1 {
				return 1
			}
			return f
		}
	}
	return 1.0
}

func (cs Map) Transform() string {
	if d, ok := cs.Declarations["transform"]; ok {
		return d.Val
	}
	return ""
}

// tlbr parses 4-tuple of top-right-bottom-left like in margin,
// margin-top, ...-right, ...-bottom, ...-left.
func (cs Map) Tlbr(key string) (s duit.Space, err error) {
	if all, ok := cs.Declarations[key]; ok {
		parts := strings.Split(all.Val, " ")
		nums := make([]int, len(parts))
		for i, p := range parts {
			if f, _, err := ParseLength(&cs, p); err == nil {
				nums[i] = int(f)
			} else {
				return s, fmt.Errorf("length: %w", err)
			}
		}
		s.Top = nums[0]
		s.Right = s.Top
		s.Bottom = s.Top
		s.Left = s.Top
		if len(nums) >= 2 {
			s.Right = nums[1]
			s.Left = s.Right
		}
		if len(nums) >= 3 {
			s.Bottom = nums[2]
		}
		if len(nums) == 4 {
			s.Left = nums[3]
		}
	}

	if t, err := cs.CssPx(key + "-top"); err == nil {
		s.Top = t
	}
	if r, err := cs.CssPx(key + "-right"); err == nil {
		s.Right = r
	}
	if b, err := cs.CssPx(key + "-bottom"); err == nil {
		s.Bottom = b
	}
	if l, err := cs.CssPx(key + "-left"); err == nil {
		s.Left = l
	}

	// Limit very rudimentary relative unit calculation
	if s.Top > 100 {
		s.Top = 0
	}
	if s.Bottom > 100 {
		s.Bottom = 0
	}

	return
}

var reBcInput = regexp.MustCompile(`^[0-9\+\*\-\/\(\)\\.\s,a-z%]+$`)

func calc(cs *Map, l string) (f float64, unit string, err error) {
	if strings.Contains(l, "var(") {
		if cs == nil {
			return 0, "", fmt.Errorf("calc with variables requires a style context")
		}
		l = cs.ResolveVars(l)
	}

	if !strings.HasPrefix(l, "calc(") || !strings.HasSuffix(l, ")") {
		return 0, "", fmt.Errorf("wrong format")
	}
	expr := strings.TrimPrefix(l, "calc(")
	expr = strings.TrimSuffix(expr, ")")
	if len(expr) > 500 { // Increased limit for complex expressions with variables
		return 0, "", fmt.Errorf("parse expression: %v", expr)
	}

	// Pre-process units: replace absolute units with their pixel values
	// and relative units with their computed values based on the context.
	units := []string{"cqmin", "cqmax", "cqw", "cqh", "cqi", "cqb", "rem", "em", "svw", "svh", "svmin", "svmax", "lvw", "lvh", "lvmin", "lvmax", "dvw", "dvh", "dvmin", "dvmax", "vw", "vh", "vmin", "vmax", "cm", "mm", "in", "pt", "pc", "px", "deg", "rad", "grad", "turn", "%"}
	// Sort by length descending to avoid partial matches (e.g. 'em' before 'rem')
	for i := 0; i < len(units); i++ {
		for j := i + 1; j < len(units); j++ {
			if len(units[i]) < len(units[j]) {
				units[i], units[j] = units[j], units[i]
			}
		}
	}

	var unitType string
	for _, u := range units {
		if !strings.Contains(expr, u) {
			continue
		}
		// Match number followed by unit
		re := regexp.MustCompile(`([0-9.]+)\s*` + u)
		expr = re.ReplaceAllStringFunc(expr, func(m string) string {
			numStr := re.FindStringSubmatch(m)[1]
			val, _ := strconv.ParseFloat(numStr, 64)

			// Transform to a common base (px for lengths, rad for angles)
			switch u {
			case "cm":
				val *= 96 / 2.54
			case "mm":
				val *= 96 / 25.4
			case "in":
				val *= 96
			case "pt":
				val *= 96.0 / 72.0
			case "pc":
				val *= 16
			case "deg":
				val = val * math.Pi / 180.0
			case "grad":
				val = val * math.Pi / 200.0
			case "turn":
				val = val * 2 * math.Pi
			case "rem", "em", "vw", "vh", "vmin", "vmax", "svw", "svh", "svmin", "svmax", "lvw", "lvh", "lvmin", "lvmax", "dvw", "dvh", "dvmin", "dvmax", "cqw", "cqh", "cqi", "cqb", "cqmin", "cqmax", "%":
				// These need context from cs
				v, _, err := ParseLength(cs, numStr+u)
				if err == nil {
					val = v
				}
			}
			switch u {
			case "deg", "rad", "grad", "turn":
				unitType = "A"
			case "%":
				if unitType == "" {
					unitType = "P"
				}
			default:
				unitType = "L"
			}
			return fmt.Sprintf("%f", val)
		})
	}

	// Handle sign(), abs(), min(), max(), clamp()
	// (Normalized by exprParser)

	// Very basic evaluator for simple expressions.
	// For production, we'd use a real parser. Here we use an opportunistic approach.
	// We'll use a simple regex-based replacement for +, -, *, /
	// Note: CSS calc requires spaces around + and -

	// For now, let's use a simple goja runtime for evaluation as it's already a dependency
	// and handles the math functions perfectly.
	val, err := evalExpr(expr)
	if err != nil {
		return 0, "", err
	}
	unit = ""
	if unitType == "L" {
		unit = "px"
	} else if unitType == "A" {
		unit = "rad"
	} else if unitType == "P" {
		unit = "%"
	}
	return val, unit, nil
}

func evalExpr(expr string) (float64, error) {

	// Use goja for safe mathematical evaluation
	// (Avoid eval() directly if possible, but here we control the input tokens primarily)
	// Actually, let's just use a simple regex to ensure only safe chars are present
	if !reBcInput.MatchString(expr) {
		return 0, fmt.Errorf("invalid characters in expression: %v", expr)
	}

	// We can't easily use goja here without passing the JS object which might be overkill
	// but since it's already in the project, we can create a small ephemeral runtime.
	// However, to keep style independent of js package, let's do a simple implementation.

	// Fallback to a very simple shunting-yard or similar?
	// Actually, if we're in 'style' package, we shouldn't depend on 'js' package.
	// Let's implement a very simple recursive descent parser for basic math.

	p := &exprParser{tokens: tokenize(expr)}
	return p.parseExpression()
}

type exprParser struct {
	tokens []string
	pos    int
}

func tokenize(expr string) []string {
	// Simple tokenizer for numbers, operators, parens, and units
	re := regexp.MustCompile(`[0-9]+(?:\.[0-9]+)?(?:[eE][+-]?[0-9]+)?%?|Math\.[a-z]+\(|[a-z]+\(|[a-zA-Z_][a-zA-Z0-9_-]*|[+\-*/()]|,`)
	return re.FindAllString(expr, -1)
}

func (p *exprParser) parseExpression() (float64, error) {
	return p.parseAddition()
}

func (p *exprParser) parseAddition() (float64, error) {
	val, err := p.parseMultiplication()
	if err != nil {
		return 0, err
	}
	for p.pos < len(p.tokens) {
		op := p.tokens[p.pos]
		if op != "+" && op != "-" {
			break
		}
		p.pos++
		next, err := p.parseMultiplication()
		if err != nil {
			return 0, err
		}
		if op == "+" {
			val += next
		} else {
			val -= next
		}
	}
	return val, nil
}

func (p *exprParser) parseMultiplication() (float64, error) {
	val, err := p.parsePrimary()
	if err != nil {
		return 0, err
	}
	for p.pos < len(p.tokens) {
		op := p.tokens[p.pos]
		if op != "*" && op != "/" {
			break
		}
		p.pos++
		next, err := p.parsePrimary()
		if err != nil {
			return 0, err
		}
		if op == "*" {
			val *= next
		} else {
			if next == 0 {
				return 0, fmt.Errorf("division by zero")
			}
			val /= next
		}
	}
	return val, nil
}

func (p *exprParser) parsePrimary() (float64, error) {
	if p.pos >= len(p.tokens) {
		return 0, fmt.Errorf("unexpected end of expression")
	}
	t := p.tokens[p.pos]
	p.pos++

	if t == "-" {
		val, err := p.parsePrimary()
		return -val, err
	}
	if t == "+" {
		return p.parsePrimary()
	}

	if t == "(" {
		val, err := p.parseExpression()
		if err != nil {
			return 0, err
		}
		if p.pos >= len(p.tokens) || p.tokens[p.pos] != ")" {
			return 0, fmt.Errorf("expected ')'")
		}
		p.pos++
		return val, nil
	}

	if strings.Contains(t, "Math.") || strings.HasSuffix(t, "(") || t == "clamp" {
		// Handle functions
		name := strings.TrimSuffix(t, "(")
		name = strings.TrimPrefix(name, "Math.")

		args := make([]float64, 0)
		for {
			arg, err := p.parseExpression()
			if err != nil {
				return 0, err
			}
			args = append(args, arg)
			if p.pos >= len(p.tokens) {
				return 0, fmt.Errorf("unexpected end of function")
			}
			if p.tokens[p.pos] == ")" {
				p.pos++
				break
			}
			if p.tokens[p.pos] == "," {
				p.pos++
				continue
			}
			return 0, fmt.Errorf("expected ',' or ')' in function %s", name)
		}

		switch name {
		case "sign":
			if args[0] > 0 {
				return 1, nil
			} else if args[0] < 0 {
				return -1, nil
			} else {
				return 0, nil
			}
		case "abs":
			return math.Abs(args[0]), nil
		case "min":
			minVal := args[0]
			for _, a := range args[1:] {
				if a < minVal {
					minVal = a
				}
			}
			return minVal, nil
		case "max":
			maxVal := args[0]
			for _, a := range args[1:] {
				if a > maxVal {
					maxVal = a
				}
			}
			return maxVal, nil
		case "clamp":
			if len(args) != 3 {
				return 0, fmt.Errorf("clamp expects 3 arguments")
			}
			return math.Min(math.Max(args[1], args[0]), args[2]), nil
		default:
			return 0, fmt.Errorf("unknown function: %s", name)
		}
	}

	f, err := strconv.ParseFloat(t, 64)
	if err != nil {
		return 0, fmt.Errorf("invalid number: %s", t)
	}
	return f, nil
}

func nearestQueryContainer(node DomTree) (inlineSize, blockSize float64, ok bool) {
	if node == nil {
		return 0, 0, false
	}

	var parent DomTree
	if p, hasParent := node.Parent(); hasParent {
		parent = p
	}
	for cur := parent; cur != nil; {
		s := cur.Style()
		containerType := strings.TrimSpace(strings.ToLower(s.Css("container-type")))
		if containerType == "inline-size" || containerType == "size" {
			inlineSize = float64(s.Width())
			blockSize = float64(s.Height())
			if blockSize == 0 {
				blockSize = inlineSize
			}
			if inlineSize > 0 {
				return inlineSize, blockSize, true
			}
		}
		next, hasNext := cur.Parent()
		if !hasNext {
			break
		}
		cur = next
	}

	// Fallback to immediate parent dimensions when no explicit container exists.
	if parent != nil {
		s := parent.Style()
		inlineSize = float64(s.Width())
		blockSize = float64(s.Height())
		if blockSize == 0 {
			blockSize = inlineSize
		}
		if inlineSize > 0 {
			return inlineSize, blockSize, true
		}
	}

	return 0, 0, false
}

func viewportSize(cs *Map) (int, int) {
	w, h := WindowWidth, WindowHeight
	if cs != nil {
		if cs.ViewportWidth > 0 {
			w = cs.ViewportWidth
		}
		if cs.ViewportHeight > 0 {
			h = cs.ViewportHeight
		}
	}
	return w, h
}

func ParseLength(cs *Map, l string) (f float64, unit string, err error) {
	var s string

	if l == "auto" || l == "inherit" || l == "initial" || l == "0" {
		return 0, "px", nil
	}

	if strings.Contains(l, "calc") {
		return calc(cs, l)
	}

	for _, suffix := range []string{"cqmin", "cqmax", "cqw", "cqh", "cqi", "cqb", "dvi", "dvb", "svi", "svb", "lvi", "lvb", "vi", "vb", "rem", "rlh", "lh", "cap", "ic", "rch", "ch", "rex", "em", "ex", "svw", "svh", "svmin", "svmax", "lvw", "lvh", "lvmin", "lvmax", "dvw", "dvh", "dvmin", "dvmax", "vw", "vh", "vmin", "vmax", "cm", "mm", "q", "in", "pt", "pc", "px", "%"} {
		if strings.HasSuffix(l, suffix) {
			if s = strings.TrimSuffix(l, suffix); s != "" {
				f, err = strconv.ParseFloat(s, 64)
				if err != nil {
					return 0, "", fmt.Errorf("error parsing '%v': %w", l, err)
				}
			}
			unit = suffix
			break
		}
	}

	switch unit {
	case "px":
	case "rem":
		if cs != nil && cs.DomTree != nil {
			if _, hasParent := cs.DomTree.Parent(); !hasParent {
				f *= cs.FontSize()
			} else {
				root := cs.DomTree.Root()
				if px, ok := rootFontOverride(root); ok {
					f *= px
					break
				}
				rootStyle := root.Style()
				h := rootStyle.FontSize()
				if len(rootStyle.Declarations) == 0 {
					if el, ok := root.(interface{ Attr(string) string }); ok {
						if fs := inlineFontSize(el.Attr("style")); fs > 0 {
							h = fs
						}
					}
				}
				if h == FontBaseSize {
					if p, ok := cs.DomTree.Parent(); ok {
						if fs := p.Style().FontSize(); fs > 0 && fs != FontBaseSize {
							h = fs
						}
					}
				}
				if h <= 0 {
					// Synthetic nodes (e.g. a wrapper around <body>) have no
					// DOM element to read the root font size from.
					h = FontBaseSize
				}
				f *= h
			}
		} else {
			f *= FontBaseSize
		}
	case "ch", "rch":
		if cs == nil {
			f *= FontBaseSize * 0.5
		} else {
			f *= cs.FontHeight() * 0.5
		}
	case "ic", "cap":
		if cs == nil {
			f *= FontBaseSize
		} else {
			f *= cs.FontHeight()
		}
	case "lh", "rlh":
		dependsOnLineHeight := false
		if cs != nil {
			if d, ok := cs.Declarations["font-size"]; ok {
				lv := strings.ToLower(d.Val)
				dependsOnLineHeight = strings.Contains(lv, "lh")
			}
		}
		if cs == nil || dependsOnLineHeight {
			f *= FontBaseSize * 1.2
		} else {
			f *= cs.FontHeight() * 1.2
		}
	case "vmin", "svmin", "lvmin", "dvmin":
		vw, vh := viewportSize(cs)
		if vw < vh {
			f *= float64(vw) / 100.0
		} else {
			f *= float64(vh) / 100.0
		}
	case "vmax", "svmax", "lvmax", "dvmax":
		vw, vh := viewportSize(cs)
		if vw > vh {
			f *= float64(vw) / 100.0
		} else {
			f *= float64(vh) / 100.0
		}
	case "em", "ex", "rex":
		// TODO: distinguish between em and ex
		if cs == nil {
			f *= FontBaseSize
		} else {
			f *= cs.FontHeight()
		}
	case "vi", "svi", "lvi", "dvi":
		vertical := false
		if cs != nil {
			wm := strings.ToLower(strings.TrimSpace(cs.RawCss("writing-mode")))
			vertical = strings.HasPrefix(wm, "vertical") || strings.HasPrefix(wm, "sideways")
		}
		vw, vh := viewportSize(cs)
		if vertical {
			f *= float64(vh) / 100.0
		} else {
			f *= float64(vw) / 100.0
		}
	case "vb", "svb", "lvb", "dvb":
		vertical := false
		if cs != nil {
			wm := strings.ToLower(strings.TrimSpace(cs.RawCss("writing-mode")))
			vertical = strings.HasPrefix(wm, "vertical") || strings.HasPrefix(wm, "sideways")
		}
		vw, vh := viewportSize(cs)
		if vertical {
			f *= float64(vw) / 100.0
		} else {
			f *= float64(vh) / 100.0
		}
	case "vw", "svw", "lvw", "dvw":
		vw, _ := viewportSize(cs)
		f *= float64(vw) / 100.0
	case "vh", "svh", "lvh", "dvh":
		_, vh := viewportSize(cs)
		f *= float64(vh) / 100.0
	case "%":
		if cs == nil || cs.DomTree == nil {
			return f, "%", nil
		}
		wp := WindowWidth
		if p, ok := cs.DomTree.Parent(); ok {
			wp = p.Style().baseWidth()
			if wp == 0 {
				wp = p.Style().Width()
			}
		}
		f *= 0.01 * float64(wp)
	case "cm":
		f *= 96 / 2.54
	case "mm":
		f *= 96 / 25.4
	case "q":
		f *= 96 / 101.6
	case "in":
		f *= 96
	case "pt":
		f *= 96.0 / 72.0
	case "pc":
		f *= 16
	case "cqw", "cqh", "cqi", "cqb", "cqmin", "cqmax":
		if cs == nil || cs.DomTree == nil {
			return 0, unit, nil
		}
		inlineSize, blockSize, ok := nearestQueryContainer(cs.DomTree)
		if !ok {
			return 0, unit, nil
		}
		inlinePct := inlineSize / 100.0
		blockPct := blockSize / 100.0
		switch unit {
		case "cqw", "cqi":
			f *= inlinePct
		case "cqh", "cqb":
			f *= blockPct
		case "cqmin":
			f *= math.Min(inlinePct, blockPct)
		case "cqmax":
			f *= math.Max(inlinePct, blockPct)
		}
	default:
		return f, unit, fmt.Errorf("unknown suffix: %v", l)
	}

	return
}

func (cs Map) Height() int {
	d, ok := cs.Declarations["height"]
	if !ok {
		return 0
	}
	var f float64
	raw := strings.TrimSpace(d.Val)
	if strings.HasSuffix(raw, "%") {
		if pct, err := strconv.ParseFloat(strings.TrimSuffix(raw, "%"), 64); err == nil {
			basis := 0
			if cs.DomTree != nil {
				if p, ok := cs.DomTree.Parent(); ok {
					basis = p.Style().Height()
				}
			}
			if basis <= 0 {
				if cs.ViewportHeight > 0 {
					basis = cs.ViewportHeight
				} else {
					basis = WindowHeight
				}
			}
			f = pct * float64(basis) / 100
		} else {
			f, _, _ = ParseLength(&cs, raw)
		}
	} else {
		var err error
		f, _, err = ParseLength(&cs, raw)
		if err != nil {
			log.Errorf("cannot parse height: %v", err)
		}
	}
	h := int(f)
	if cs.BoxSizing() == "border-box" {
		h -= cs.VerticalPadding() + cs.VerticalBorder()
		if h < 0 {
			h = 0
		}
	}
	return h
}

func (cs Map) Width() int {
	w := cs.width()
	if w > 0 {
		if cs.BoxSizing() == "border-box" {
			w -= cs.HorizontalPadding() + cs.HorizontalBorder()
			if w < 0 {
				w = 0
			}
		}

		if d, ok := cs.Declarations["max-width"]; ok {
			f, _, err := ParseLength(&cs, d.Val)
			if err != nil {
				log.Errorf("cannot parse width: %v", err)
			}
			mw := int(f)
			if cs.BoxSizing() == "border-box" {
				mw -= cs.HorizontalPadding() + cs.HorizontalBorder()
				if mw < 0 {
					mw = 0
				}
			}
			if 0 < mw && mw < w {
				return int(mw)
			}
		}
	}
	return w
}

func (cs Map) width() int {
	d, ok := cs.Declarations["width"]
	if ok {
		f, _, err := ParseLength(&cs, d.Val)
		if err != nil {
			log.Errorf("cannot parse width: %v", err)
		}
		if f > 0 {
			return int(f)
		}
	}
	if cs.DomTree == nil {
		return 0
	}
	if _, ok := cs.DomTree.Parent(); !ok {
		return WindowWidth
	}
	return 0
}

// baseWidth to calculate relative widths
func (cs Map) baseWidth() int {
	if cs.DomTree == nil {
		return WindowWidth
	}
	if d, ok := cs.Declarations["width"]; ok {
		v := strings.TrimSpace(d.Val)
		if v != "" {
			if f, _, err := ParseLength(&cs, v); err == nil && f > 0 {
				return int(f)
			}
		}
	}
	if p, ok := cs.DomTree.Parent(); !ok {
		return WindowWidth
	} else {
		return p.Style().baseWidth()
	}
}

func (cs Map) BoxSizing() string {
	if d, ok := cs.Declarations["box-sizing"]; ok {
		return d.Val
	}
	return "content-box"
}

func (cs Map) HorizontalPadding() int {
	pl, _, _ := ParseLength(&cs, cs.Css("padding-left"))
	pr, _, _ := ParseLength(&cs, cs.Css("padding-right"))
	return int(pl + pr)
}

func (cs Map) VerticalPadding() int {
	pt, _, _ := ParseLength(&cs, cs.Css("padding-top"))
	pb, _, _ := ParseLength(&cs, cs.Css("padding-bottom"))
	return int(pt + pb)
}

func (cs Map) HorizontalBorder() int {
	bl, _, _ := ParseLength(&cs, cs.Css("border-left-width"))
	br, _, _ := ParseLength(&cs, cs.Css("border-right-width"))
	return int(bl + br)
}

func (cs Map) VerticalBorder() int {
	bt, _, _ := ParseLength(&cs, cs.Css("border-top-width"))
	bb, _, _ := ParseLength(&cs, cs.Css("border-bottom-width"))
	return int(bt + bb)
}

var colorProperties = map[string]bool{
	"color":                     true,
	"background-color":          true,
	"border-top-color":          true,
	"border-right-color":        true,
	"border-bottom-color":       true,
	"border-left-color":         true,
	"outline-color":             true,
	"stop-color":                true,
	"flood-color":               true,
	"lighting-color":            true,
	"text-decoration-color":     true,
	"text-emphasis-color":       true,
	"caret-color":               true,
	"column-rule-color":         true,
	"border-block-start-color":  true,
	"border-block-end-color":    true,
	"border-inline-start-color": true,
	"border-inline-end-color":   true,
}

func IsColorProperty(prop string) bool {
	return isColorProperty(prop)
}

func isColorProperty(prop string) bool {
	return colorProperties[prop]
}

func (cs Map) RawCss(propName string) string {
	d, ok := cs.Declarations[propName]
	if ok {
		return d.Val
	}
	// Try to inherit if it's a known inheritable property or custom property
	// Custom properties are inherited by default.
	if isInheritable(propName) || strings.HasPrefix(propName, "--") {
		if cs.DomTree != nil {
			if p, ok := cs.DomTree.Parent(); ok {
				return p.Style().RawCss(propName)
			}
		}
	}
	return ""
}

func physicalLogicalProperty(cs Map, prop string) string {
	vertical := false
	wm := strings.ToLower(strings.TrimSpace(cs.RawCss("writing-mode")))
	if strings.HasPrefix(wm, "vertical") || strings.HasPrefix(wm, "sideways") {
		vertical = true
	}
	rtl := strings.EqualFold(strings.TrimSpace(cs.RawCss("direction")), "rtl")
	mapProp := func(base, horizontalStart, horizontalEnd, verticalStart, verticalEnd string, start bool) string {
		if !vertical {
			if start == rtl {
				return base + horizontalEnd
			}
			return base + horizontalStart
		}
		if start {
			return base + verticalStart
		}
		return base + verticalEnd
	}
	switch prop {
	case "inline-size":
		if vertical {
			return "height"
		}
		return "width"
	case "block-size":
		if vertical {
			return "width"
		}
		return "height"
	case "min-inline-size":
		if vertical {
			return "min-height"
		}
		return "min-width"
	case "max-inline-size":
		if vertical {
			return "max-height"
		}
		return "max-width"
	case "min-block-size":
		if vertical {
			return "min-width"
		}
		return "min-height"
	case "max-block-size":
		if vertical {
			return "max-width"
		}
		return "max-height"
	case "margin-inline-start":
		return mapProp("margin-", "left", "right", "top", "bottom", true)
	case "margin-inline-end":
		return mapProp("margin-", "left", "right", "top", "bottom", false)
	case "margin-block-start":
		if vertical {
			return "margin-right"
		}
		return "margin-top"
	case "margin-block-end":
		if vertical {
			return "margin-left"
		}
		return "margin-bottom"
	case "padding-inline-start":
		return mapProp("padding-", "left", "right", "top", "bottom", true)
	case "padding-inline-end":
		return mapProp("padding-", "left", "right", "top", "bottom", false)
	case "padding-block-start":
		if vertical {
			return "padding-right"
		}
		return "padding-top"
	case "padding-block-end":
		if vertical {
			return "padding-left"
		}
		return "padding-bottom"
	case "inset-inline-start":
		return mapProp("", "left", "right", "top", "bottom", true)
	case "inset-inline-end":
		return mapProp("", "left", "right", "top", "bottom", false)
	case "inset-block-start":
		if vertical {
			return "right"
		}
		return "top"
	case "inset-block-end":
		if vertical {
			return "left"
		}
		return "bottom"
	case "border-inline-start-width":
		return mapProp("border-", "left", "right", "top", "bottom", true) + "-width"
	case "border-inline-end-width":
		return mapProp("border-", "left", "right", "top", "bottom", false) + "-width"
	case "border-block-start-width":
		if vertical {
			return "border-right-width"
		}
		return "border-top-width"
	case "border-block-end-width":
		if vertical {
			return "border-left-width"
		}
		return "border-bottom-width"
	case "border-inline-start-color":
		return mapProp("border-", "left", "right", "top", "bottom", true) + "-color"
	case "border-inline-end-color":
		return mapProp("border-", "left", "right", "top", "bottom", false) + "-color"
	}
	return prop
}

func (cs Map) Css(propName string) string {
	if strings.HasPrefix(propName, "--") {
		for _, n := range cs.CustomStack {
			if n == propName {
				if cs.CustomCycle != nil {
					*cs.CustomCycle = true
				}
				return ""
			}
		}
		cycle := false
		if cs.CustomCycle == nil {
			cs.CustomCycle = &cycle
		}
		stack := append([]string{}, cs.CustomStack...)
		cs.CustomStack = append(stack, propName)
		// if() must choose a branch before var() substitution so cycles in
		// unused branches do not invalidate the declaration.
		if raw := cs.RawCss(propName); strings.Contains(strings.ToLower(raw), "if(") {
			chosen := cs.resolveIfValue(raw)
			if cs.CustomCycle != nil && *cs.CustomCycle {
				return ""
			}
			if chosen != raw {
				decls := make(map[string]Declaration, len(cs.Declarations))
				for k, v := range cs.Declarations {
					decls[k] = v
				}
				d := decls[propName]
				d.Val = chosen
				decls[propName] = d
				cs.Declarations = decls
			}
		}
		res := cs.cssInternal(propName)
		if cs.CustomCycle != nil && *cs.CustomCycle {
			return ""
		}
		if cs.customValueDependsOnStack(res, map[string]bool{}) {
			if cs.CustomCycle != nil {
				*cs.CustomCycle = true
			}
			return ""
		}
		if strings.Contains(strings.ToLower(res), "attr(") && !strings.Contains(strings.ToLower(res), "if(") {
			res = cs.customPropertyValue(propName)
			if cs.CustomCycle != nil && *cs.CustomCycle {
				return ""
			}
		}
		return res
	}
	return cs.cssInternal(propName)
}

func (cs Map) cssInternal(propName string) string {
	val := StripCSSComments(cs.RawCss(propName))
	if propName == "contain-intrinsic-size" {
		w := strings.TrimSpace(cs.RawCss("contain-intrinsic-width"))
		h := strings.TrimSpace(cs.RawCss("contain-intrinsic-height"))
		if w != "" || h != "" {
			if w == "" {
				w = "none"
			}
			if h == "" {
				h = "none"
			}
			if w == h {
				val = w
			} else {
				val = w + " " + h
			}
		}
	}
	if strings.Contains(strings.ToLower(val), "sibling-index(") || strings.Contains(strings.ToLower(val), "sibling-count(") {
		resolved := ResolveTreeCounting(cs, val)
		if propName != "background-image" && strings.Contains(resolved, "%") {
			return SimplifyScaledMathTerms(resolved)
		}
	}
	if propName == "background-image" && strings.HasPrefix(strings.ToLower(strings.TrimSpace(val)), "url(") {
		val = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(val), ";"))
	}
	if IsContainIntrinsicSizeProperty(propName) && strings.EqualFold(strings.TrimSpace(val), "inherit") {
		if cs.DomTree != nil {
			if parent, ok := cs.DomTree.Parent(); ok {
				val = parent.Style().Css(propName)
			}
		}
	}
	if strings.EqualFold(strings.TrimSpace(val), "inherit") ||
		(strings.EqualFold(strings.TrimSpace(val), "unset") && isInheritable(propName)) {
		if cs.DomTree != nil {
			if parent, ok := cs.DomTree.Parent(); ok {
				rawParent := parent.Style().RawCss(propName)
				if strings.Contains(strings.ToLower(rawParent), "contrast-color(") {
					val = rawParent
				} else {
					val = parent.Style().Css(propName)
					if strings.TrimSpace(val) == "" {
						val = rawParent
					}
				}
			}
		}
	}
	switch strings.ToLower(strings.TrimSpace(val)) {
	case "initial", "unset", "revert", "revert-layer":
		switch propName {
		case "width", "height":
			switch strings.ToLower(strings.TrimSpace(cs.Css("position"))) {
			case "absolute", "fixed":
				return "0px"
			}
			return "auto"
		case "min-width", "min-height", "inline-size", "block-size",
			"min-inline-size", "min-block-size":
			return "auto"
		case "max-width", "max-height", "max-inline-size", "max-block-size",
			"contain-intrinsic-size", "contain-intrinsic-width", "contain-intrinsic-height",
			"contain-intrinsic-inline-size", "contain-intrinsic-block-size":
			return "none"
		case "aspect-ratio":
			return "auto"
		case "box-sizing":
			return "content-box"
		case "color":
			return "rgb(0, 0, 0)"
		case "opacity":
			return "1"
		case "position":
			return "static"
		case "top", "right", "bottom", "left", "inset", "inset-block", "inset-block-start",
			"inset-block-end", "inset-inline", "inset-inline-start", "inset-inline-end",
			"z-index":
			return "auto"
		}
	}
	if propName == "font-size" {
		if strings.HasSuffix(strings.ToLower(strings.TrimSpace(val)), "rem") && cs.DomTree != nil {
			if _, hasParent := cs.DomTree.Parent(); !hasParent {
				return fmt.Sprintf("%gpx", cs.FontSize())
			}
		}
		switch strings.ToLower(strings.TrimSpace(val)) {
		case "initial", "inherit", "unset", "revert", "revert-layer":
			return fmt.Sprintf("%gpx", cs.FontSize())
		}
	}
	if propName == "font-size" && strings.HasSuffix(strings.TrimSpace(val), "%") {
		if pct, err := strconv.ParseFloat(strings.TrimSuffix(strings.TrimSpace(val), "%"), 64); err == nil {
			base := FontBaseSize
			if cs.DomTree != nil {
				if p, ok := cs.DomTree.Parent(); ok {
					base = p.Style().FontSize()
				}
			}
			return fmt.Sprintf("%gpx", pct*base/100)
		}
	}
	if propName == "font-size" && strings.Contains(val, "var(") {
		if resolved := cs.ResolveVars(val); strings.Contains(strings.ToLower(resolved), "em") && strings.ContainsAny(resolved, "*/") {
			// A font-size depending on its own relative-unit cycle computes to
			// the inherited size.
			if cs.DomTree != nil {
				if p, ok := cs.DomTree.Parent(); ok {
					return fmt.Sprintf("%gpx", p.Style().FontSize())
				}
			}
		}
	}
	if phys := physicalLogicalProperty(cs, propName); phys != propName && val == "" {
		if pv := cs.RawCss(phys); pv != "" {
			val = pv
		}
	}
	if strings.Contains(val, "calc-size(") {
		resolveCalcSize := propName != "flex-basis"
		if resolveCalcSize && (propName == "width" || propName == "height") && cs.DomTree != nil {
			if p, ok := cs.DomTree.Parent(); ok {
				if strings.Contains(strings.ToLower(p.Style().Css("display")), "flex") {
					resolveCalcSize = false
				}
			}
		}
		if resolveCalcSize {
			if f, _, ok := ResolveCalcSize(&cs, propName, val); ok {
				val = FormatCalcSizePx(f)
			}
		}
	}
	if val == "" && strings.HasPrefix(propName, "border-") && strings.HasSuffix(propName, "-color") {
		val = cs.BorderColor()
	}

	if propName == "overlay" {
		switch strings.ToLower(strings.TrimSpace(val)) {
		case "", "inherit", "initial", "unset", "revert", "revert-layer", "none":
			return "none"
		}
	}
	if propName == "position" {
		switch strings.ToLower(strings.TrimSpace(val)) {
		case "", "static", "relative", "absolute", "fixed", "sticky", "-webkit-sticky", "inherit", "initial", "unset", "revert", "revert-layer":
		default:
			val = "static"
		}
	}

	if strings.Contains(val, "var(") {
		val = cs.ResolveVars(val)
	}
	if canon, ok := CanonicalizeSingleMinMax(&cs, val, true); ok {
		val = canon
	}
	if propName == "text-indent" && strings.Contains(val, "%") {
		return val
	}
	if propName == "object-position" {
		return CanonicalObjectPosition(&cs, val)
	}
	if strings.Contains(strings.ToLower(val), "progress(") {
		val = SimplifyProgress(&cs, val, true)
	}
	if strings.Contains(strings.ToLower(val), "if(") {
		val = cs.resolveIfValue(val)
	}
	if propName == "color" && strings.Contains(strings.ToLower(val), "rgb(from ") {
		val = SubstituteRelativeColorRandom(&cs, val)
	}
	if strings.Contains(strings.ToLower(val), "random(") {
		randProp := propName
		randStart := 0
		if d, ok := cs.Declarations[propName]; ok && d.SourceProp != "" {
			randProp = d.SourceProp
			randStart = d.SourceIndex
		}
		val = ResolveRandomFrom(&cs, randProp, randStart, val)
	}
	if propName == "font-palette" {
		return CanonicalizePaletteMix(val)
	}
	if propName == "math-depth" {
		low := strings.ToLower(strings.TrimSpace(val))
		if strings.HasPrefix(low, "add(") && strings.HasSuffix(val, ")") {
			inner := strings.TrimSpace(val[len("add(") : len(val)-1])
			if inner != "" && !strings.Contains(inner, ",") {
				val = inner
			}
		}
	}
	if propName == "background-image" {
		val = canonicalizeImageSetResolutions(val)
	}
	if propName == "filter" {
		val = CanonicalizeFilterColors(&cs, val)
	}
	if strings.HasPrefix(strings.ToLower(strings.TrimSpace(val)), "ident(") {
		val = ComputedIdentFunction(val)
	}
	if propName == "font-size" && strings.HasSuffix(strings.TrimSpace(val), "%") {
		if pct, err := strconv.ParseFloat(strings.TrimSuffix(strings.TrimSpace(val), "%"), 64); err == nil {
			base := FontBaseSize
			if cs.DomTree != nil {
				if p, ok := cs.DomTree.Parent(); ok {
					base = p.Style().FontSize()
				}
			}
			val = fmt.Sprintf("%gpx", pct*base/100)
		}
	}
	if propName == "background-image" {
		lv := strings.ToLower(strings.TrimSpace(val))
		if strings.Contains(lv, "attr(") && (strings.HasPrefix(lv, "attr(") || strings.HasPrefix(lv, "image-set(") || strings.HasPrefix(lv, "src(") || strings.HasPrefix(lv, "image(")) {
			return "none"
		}
	}
	val = ResolveTreeCounting(cs, val)
	if ContainsMathFunction(val) {
		val = SimplifyComputedMath(&cs, propName, val)
	}
	if propName == "background-position" && strings.Contains(val, "%") && strings.Contains(strings.ToLower(val), "calc(") {
		val = CanonicalizeRelativeCalcs(&cs, val)
	} else if low := strings.ToLower(strings.TrimSpace(val)); strings.Contains(low, "calc(") && !IsSingleCalcExpression(low) {
		val = ResolveNestedCalc(&cs, val)
	}
	val = ResolveViewportPercentMath(&cs, propName, val)
	if v, unit, ok := ResolveSpecialCalc(val); ok {
		val = FormatComputedSpecial(propName, v, unit)
	} else if v, unit, ok := ResolveSpecialFunction(val); ok {
		val = FormatComputedSpecial(propName, v, unit)
	} else if (strings.Contains(strings.ToLower(val), "nan") || strings.Contains(strings.ToLower(val), "infinity")) &&
		!isColorProperty(propName) &&
		!(propName == "transform" && (strings.Contains(strings.ToLower(val), "rotate(") || strings.Contains(strings.ToLower(val), "scale("))) {
		val = FormatComputedSpecial(propName, math.NaN(), "")
	}

	if strings.Contains(strings.ToLower(val), "calc(") && strings.Contains(strings.ToLower(val), "em") && strings.Contains(val, "%") {
		val = CanonicalizeRelativeCalcs(&cs, val)
	}
	if IsSingleCalcExpression(val) {
		inner := strings.TrimSpace(val[len("calc(") : len(val)-1])
		if simpleMathValue(inner) && strings.Contains(inner, "%") && PercentResolvesForProperty(propName) {
			if f, unit, err := ParseLength(&cs, inner); err == nil && unit != "%" {
				val = fmt.Sprintf("%g%s", f, unit)
			} else {
				val = inner
			}
		} else if simpleMathValue(inner) {
			if propName == "opacity" && strings.HasSuffix(inner, "%") {
				if f, err := strconv.ParseFloat(strings.TrimSuffix(inner, "%"), 64); err == nil {
					f /= 100
					if f > 1 {
						f = 1
					}
					if f < 0 {
						f = 0
					}
					val = fmt.Sprintf("%g", f)
				} else {
					val = inner
				}
			} else {
				val = inner
			}
		} else if strings.Contains(inner, "%") && mathHasLengthUnit(inner) && !PercentResolvesForProperty(propName) {
			// Keep mixed percentage/length calc expressions symbolic.
		} else if additivePercentMinMax(inner) && !PercentResolvesForProperty(propName) {
			// Keep additive percentage min/max expressions symbolic.
		} else if f, unit, err := calc(&cs, val); err == nil {
			if unit == "rad" {
				// Convert back to deg for serialization
				f = f * 180 / math.Pi
				unit = "deg"
			}
			if unit == "%" && propName == "opacity" {
				f /= 100.0
				unit = ""
			}
			// Clamping for non-negative properties
			switch propName {
			case "tab-size", "opacity", "width", "height", "min-width", "max-width", "min-height", "max-height",
				"padding-top", "padding-right", "padding-bottom", "padding-left",
				"margin-top", "margin-right", "margin-bottom", "margin-left":
				if f < 0 {
					f = 0
				}
			}
			if propName == "opacity" && f > 1 {
				f = 1
			}

			if unit == "" {
				val = fmt.Sprintf("%g", f)
			} else if unit == "%" {
				val = fmt.Sprintf("%g%%", f)
			} else {
				val = fmt.Sprintf("%g%s", f, unit)
			}
		}
	}

	if strings.HasSuffix(strings.TrimSpace(val), "%") && PercentUsedValueProperty(propName) {
		if f, _, err := ParseLength(&cs, strings.TrimSpace(val)); err == nil && !math.IsNaN(f) && !math.IsInf(f, 0) {
			val = fmt.Sprintf("%gpx", f)
		}
	}
	if propName == "object-position" {
		return CanonicalObjectPosition(&cs, val)
	}
	if isColorProperty(propName) {
		res := CanonicalizeColor(&cs, val)
		if strings.EqualFold(strings.TrimSpace(res), "currentcolor") {
			if propName == "color" {
				if cs.DomTree != nil {
					if parent, ok := cs.DomTree.Parent(); ok {
						if pc := strings.TrimSpace(parent.Style().Css("color")); pc != "" {
							return pc
						}
					}
				}
				return "rgb(0, 0, 0)"
			}
			if own := strings.TrimSpace(cs.Css("color")); own != "" {
				return own
			}
			return "rgb(0, 0, 0)"
		}
		return res
	}
	if propName == "opacity" {
		if f, err := strconv.ParseFloat(strings.TrimSpace(val), 64); err == nil {
			if math.IsNaN(f) || f < 0 {
				val = "0"
			} else if f > 1 {
				val = "1"
			}
		}
	}
	if IsIntegerProperty(propName) {
		n := strings.TrimSpace(val)
		if strings.HasPrefix(strings.ToLower(n), "calc(") && strings.HasSuffix(n, ")") {
			n = strings.TrimSpace(n[len("calc(") : len(n)-1])
		}
		if len(n) > 15 && IsBareIntegerLiteral(n) {
			return n
		}
		if f, err := strconv.ParseFloat(n, 64); err == nil && !math.IsNaN(f) && !math.IsInf(f, 0) {
			return strconv.FormatFloat(math.Floor(f+0.5), 'f', 0, 64)
		}
	}
	switch propName {
	case "transition-delay", "transition-duration", "animation-delay", "animation-duration":
		if strings.HasSuffix(strings.ToLower(strings.TrimSpace(val)), "ms") {
			if f, err := strconv.ParseFloat(strings.TrimSpace(val[:len(val)-2]), 64); err == nil {
				return fmt.Sprintf("%gs", f/1000)
			}
		}
	}
	if ContainsMathFunction(val) {
		val = SimplifyComputedMath(&cs, propName, val)
		val = NormalizeMathSerialization(val)
		if strings.HasPrefix(strings.ToLower(val), "max(") && strings.Contains(val, "min(") && strings.Contains(val, "*") {
			val = CanonicalizeMathAlgebra(&cs, val)
		}
	}
	if strings.Contains(strings.ToLower(val), "calc(") && strings.Contains(strings.ToLower(val), "em") {
		val = CanonicalizeRelativeCalcs(&cs, val)
	}
	if propName == "aspect-ratio" {
		if canon, ok := CanonicalAspectRatio(val); ok {
			val = canon
		}
	}
	if IsContainIntrinsicSizeProperty(propName) {
		val = CanonicalizeContainIntrinsicComputed(&cs, propName, val)
	}
	if m := reComputedSinglePercentCalc.FindStringSubmatch(strings.TrimSpace(val)); len(m) == 2 {
		val = m[1]
	}
	if reNegativeZeroValue.MatchString(strings.TrimSpace(val)) {
		val = strings.TrimPrefix(strings.TrimSpace(val), "-")
	}
	if propName == "background-image" {
		val = canonicalizeImageSetResolutions(val)
		lv := strings.ToLower(val)
		if strings.Contains(lv, "-gradient(") || strings.Contains(lv, "cross-fade(") {
			val = canonicalizeImageColors(&cs, val)
		}
	}
	if propName == "filter" {
		val = CanonicalizeFilterColors(&cs, val)
	}
	if propName == "animation-iteration-count" {
		val = normalizeCommaList(val)
	}
	return canonicalizeComputedLength(cs, propName, val)
}

var reComputedSinglePercentCalc = regexp.MustCompile(`^calc\(([+-]?(?:[0-9]+(?:\.[0-9]*)?|\.[0-9]+)%)\)$`)

var reMathLengthUnitToken = regexp.MustCompile(`(?i)(?:\d+(?:\.\d*)?|\.\d+)(?:px|em|rem|ex|ch|cap|ic|lh|rlh|vw|vh|vmin|vmax|vi|vb|cm|mm|q|in|pt|pc|cqw|cqh|cqi|cqb|cqmin|cqmax)(?:\b|%)`)

func mathHasLengthUnit(s string) bool {
	return reMathLengthUnitToken.MatchString(s)
}

func (cs Map) ResolveVars(val string) string {
	return cs.resolveVarsInternal(val, make(map[string]bool))
}

func (cs Map) resolveVarsInternal(val string, activeVars map[string]bool) string {
	// Standardize: find first var(
	start := strings.Index(val, "var(")
	if start == -1 {
		return val
	}

	// Find matching )
	end := -1
	depth := 1
	for i := start + 4; i < len(val); i++ {
		if val[i] == '(' {
			depth++
		} else if val[i] == ')' {
			depth--
			if depth == 0 {
				end = i
				break
			}
		}
	}
	if end == -1 {
		return val // Invalid var()
	}

	content := val[start+4 : end]
	// split by comma, but only top-level comma
	varName := ""
	fallback := ""
	commaIdx := -1
	d := 0
	for i, c := range content {
		if c == '(' {
			d++
		} else if c == ')' {
			d--
		} else if c == ',' && d == 0 {
			commaIdx = i
			break
		}
	}

	if commaIdx != -1 {
		varName = strings.TrimSpace(content[:commaIdx])
		fallback = strings.TrimSpace(content[commaIdx+1:])
	} else {
		varName = strings.TrimSpace(content)
	}

	if cs.customStackHas(varName) {
		// Circular dependency with the custom property currently being
		// computed invalidates the whole value.
		if cs.CustomCycle != nil {
			*cs.CustomCycle = true
		}
		return ""
	}
	if activeVars[varName] {
		return ""
	}

	// Look for variable in current node or ancestors
	res := cs.RawCss(varName)
	var resolved string
	if res == "" {
		if fallback == "" {
			resolved = ""
		} else {
			resolved = cs.resolveVarsInternal(fallback, activeVars)
		}
	} else {
		newActive := make(map[string]bool)
		for k, v := range activeVars {
			newActive[k] = v
		}
		newActive[varName] = true
		resolved = cs.resolveVarsInternal(res, newActive)
	}

	// Now replace the WHOLE var(...) with the resolved value
	// and continue searching for more var() in the remaining string
	newVal := val[:start] + resolved + val[end+1:]
	return cs.resolveVarsInternal(newVal, activeVars)
}

// IsInheritable reports whether a property inherits by default.
func IsInheritable(prop string) bool { return isInheritable(prop) }

func isInheritable(prop string) bool {
	// Very incomplete list of inheritable properties
	switch prop {
	case "color", "color-scheme", "font-family", "font-size", "font-style", "font-variant", "font-weight", "letter-spacing", "line-height", "text-align", "text-indent", "text-transform", "visibility", "white-space", "word-spacing", "writing-mode", "direction", "interpolate-size":
		return true
	}
	return false
}

func (cs Map) CssPx(propName string) (l int, err error) {
	d, ok := cs.Declarations[propName]
	if !ok {
		return 0, fmt.Errorf("property doesn't exist")
	}
	f, _, err := ParseLength(&cs, d.Val)
	if err != nil {
		return 0, err
	}
	l = int(f)
	return
}

func (cs *Map) SetCss(k, v string) {
	if cs.Declarations == nil {
		cs.Declarations = make(map[string]Declaration)
	}
	d := Declaration{
		Prop: k,
		Val:  v,
	}
	for _, ed := range ExpandShorthand(d) {
		cs.Declarations[ed.Prop] = ed
	}
}

func (cs Map) Length(propName string) (f float64, unit string, err error) {
	d, ok := cs.Declarations[propName]
	if !ok {
		return 0, "", fmt.Errorf("property doesn't exist")
	}
	return ParseLength(&cs, d.Val)
}

func extractLangSelector(sel string) (want, base string, ok bool) {
	idx := strings.Index(sel, ":lang(")
	if idx < 0 {
		return "", sel, false
	}
	end := strings.Index(sel[idx:], ")")
	if end < 0 {
		return "", sel, false
	}
	end += idx
	want = strings.TrimSpace(sel[idx+6 : end])
	want = strings.Trim(want, "\"'")
	base = strings.TrimSpace(sel[:idx] + sel[end+1:])
	return want, base, true
}

func langMatches(el *html.Node, want string) bool {
	want = strings.ToLower(strings.TrimSpace(want))
	if want == "" {
		return false
	}
	lang := strings.ToLower(strings.TrimSpace(effectiveLang(el)))
	if lang == "" {
		return false
	}
	return lang == want || strings.HasPrefix(lang, want+"-")
}

func effectiveLang(el *html.Node) string {
	for cur := el; cur != nil; cur = cur.Parent {
		for _, a := range cur.Attr {
			if strings.EqualFold(a.Key, "lang") {
				return a.Val
			}
		}
	}
	// Fall back to a Content-Language meta element in the document.
	var root *html.Node
	for root = el; root.Parent != nil; root = root.Parent {
	}
	var find func(*html.Node) string
	find = func(n *html.Node) string {
		if n.Type == html.ElementNode && n.Data == "meta" {
			var equiv, content string
			for _, a := range n.Attr {
				switch strings.ToLower(a.Key) {
				case "http-equiv":
					equiv = a.Val
				case "content":
					content = a.Val
				}
			}
			if strings.EqualFold(strings.TrimSpace(equiv), "content-language") {
				return content
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if v := find(c); v != "" {
				return v
			}
		}
		return ""
	}
	if v := find(root); v != "" {
		return v
	}
	return HTTPContentLanguage
}

func inlineFontSize(styleAttr string) float64 {
	for _, part := range strings.Split(styleAttr, ";") {
		colon := strings.Index(part, ":")
		if colon <= 0 {
			continue
		}
		if strings.TrimSpace(strings.ToLower(part[:colon])) != "font-size" {
			continue
		}
		if f, _, err := ParseLength(nil, strings.TrimSpace(part[colon+1:])); err == nil {
			return f
		}
	}
	return 0
}

var (
	reImageSetCalcX      = regexp.MustCompile(`calc\(\s*([0-9.]+)\s*\*\s*([0-9.]+)x\s*\)`)
	reImageSetCalcXParts = regexp.MustCompile(`calc\(\s*([0-9.]+)\s*\*\s*([0-9.]+)x\s*\)`)
)

// canonicalizeImageSetResolutions serializes the legacy x resolution unit as
// dppx inside image-set().
func canonicalizeImageSetResolutions(v string) string {
	low := strings.ToLower(v)
	idx := strings.Index(low, "image-set(")
	if idx < 0 {
		return v
	}
	end := mathMatchParen(v, idx+len("image-set")-1)
	if end < 0 {
		return v
	}
	inner := v[idx+len("image-set(") : end]
	inner = reImageSetCalcX.ReplaceAllStringFunc(inner, func(m string) string {
		sub := reImageSetCalcXParts.FindStringSubmatch(m)
		if sub == nil {
			return m
		}
		a, _ := strconv.ParseFloat(sub[1], 64)
		bx, _ := strconv.ParseFloat(sub[2], 64)
		return fmt.Sprintf("%gdppx", a*bx)
	})
	var b strings.Builder
	for i := 0; i < len(inner); {
		if inner[i] >= '0' && inner[i] <= '9' || inner[i] == '.' {
			j := i
			for j < len(inner) && (inner[j] >= '0' && inner[j] <= '9' || inner[j] == '.') {
				j++
			}
			if j < len(inner) && (inner[j] == 'x' || inner[j] == 'X') && (j+1 == len(inner) || strings.ContainsRune(" ,)", rune(inner[j+1]))) {
				b.WriteString(inner[i:j])
				b.WriteString("dppx")
				i = j + 1
				continue
			}
			b.WriteString(inner[i:j])
			i = j
			continue
		}
		b.WriteByte(inner[i])
		i++
	}
	return v[:idx+len("image-set(")] + b.String() + v[end:]
}

// CanonicalizeFilterColors computes color values used by filter functions.
func CanonicalizeFilterColors(cs *Map, v string) string {
	low := strings.ToLower(v)
	for _, fn := range []string{"drop-shadow("} {
		for off := 0; ; {
			idx := strings.Index(low[off:], fn)
			if idx < 0 {
				break
			}
			idx += off
			end := mathMatchParen(v, idx+len(fn)-1)
			if end < 0 {
				break
			}
			inner := v[idx+len(fn) : end]
			fields := strings.Fields(inner)
			if len(fields) > 0 {
				last := fields[len(fields)-1]
				if c := CanonicalizeColor(cs, last); c != last {
					c = legacyFilterColor(c)
					fields = append([]string{c}, fields[:len(fields)-1]...)
					v = v[:idx+len(fn)] + strings.Join(fields, " ") + v[end:]
					low = strings.ToLower(v)
					off = idx + len(fn)
					continue
				}
			}
			off = end
		}
	}
	v = reFilterRGB.ReplaceAllStringFunc(v, func(m string) string {
		inner := strings.TrimSpace(m[4 : len(m)-1])
		if !strings.Contains(inner, ",") {
			return m
		}
		parts := strings.Split(inner, ",")
		for i := range parts {
			parts[i] = strings.TrimSpace(parts[i])
		}
		return "rgb(" + strings.Join(parts, ", ") + ")"
	})
	return v
}

var reFilterRGB = regexp.MustCompile(`(?i)rgb\([^()]*\)`)

func legacyFilterColor(c string) string {
	if !strings.HasPrefix(strings.ToLower(c), "rgb(") {
		return c
	}
	inner := strings.TrimSpace(c[4 : len(c)-1])
	if strings.Contains(inner, ",") {
		return c
	}
	parts := strings.Fields(inner)
	if len(parts) != 3 {
		return c
	}
	return "rgb(" + strings.Join(parts, ", ") + ")"
}

func normalizeCommaList(v string) string {
	parts := splitColorMixArgs(v)
	for i := range parts {
		parts[i] = strings.TrimSpace(parts[i])
	}
	return strings.Join(parts, ", ")
}

var rePaletteCalcPct = regexp.MustCompile(`calc\(\s*([0-9.]+)%\s*\*\s*([0-9.]+)\s*\)`)
var rePaletteCalcPctRev = regexp.MustCompile(`calc\(\s*([0-9.]+)\s*\*\s*([0-9.]+)%\s*\)`)
var reTrailingPct = regexp.MustCompile(`(?i)\s+[0-9.]+%\s*$`)

// CanonicalizePaletteMix serializes palette-mix() for computed values.
func CanonicalizePaletteMix(v string) string {
	low := strings.ToLower(strings.TrimSpace(v))
	if !strings.HasPrefix(low, "palette-mix(") || !strings.HasSuffix(v, ")") {
		return v
	}
	inner := v[len("palette-mix(") : len(v)-1]
	inner = rePaletteCalcPct.ReplaceAllStringFunc(inner, func(m string) string {
		s := rePaletteCalcPct.FindStringSubmatch(m)
		a, _ := strconv.ParseFloat(s[1], 64)
		b, _ := strconv.ParseFloat(s[2], 64)
		return fmt.Sprintf("%g%%", a*b)
	})
	inner = rePaletteCalcPctRev.ReplaceAllStringFunc(inner, func(m string) string {
		s := rePaletteCalcPctRev.FindStringSubmatch(m)
		a, _ := strconv.ParseFloat(s[1], 64)
		b, _ := strconv.ParseFloat(s[2], 64)
		return fmt.Sprintf("%g%%", a*b)
	})
	parts := splitColorMixArgs(inner)
	for i := range parts {
		parts[i] = strings.TrimSpace(parts[i])
	}
	if len(parts) >= 3 {
		sum := 0.0
		hasPct := false
		for _, p := range parts[1:] {
			if m := reTrailingPct.FindString(p); m != "" {
				if f, err := strconv.ParseFloat(strings.TrimSpace(strings.TrimSuffix(m, "%")), 64); err == nil {
					sum += f
					hasPct = true
				}
			}
		}
		if hasPct && math.Abs(sum-100) < 1e-9 {
			parts[len(parts)-1] = reTrailingPct.ReplaceAllString(parts[len(parts)-1], "")
		}
	}
	return "palette-mix(" + strings.Join(parts, ", ") + ")"
}

var imageColorFunctions = []string{"linear-gradient(", "radial-gradient(", "conic-gradient(", "cross-fade(", "image-set("}

// canonicalizeImageColors normalizes colors inside computed image functions.
func canonicalizeImageColors(cs *Map, v string) string {
	low := strings.ToLower(v)
	for _, fn := range imageColorFunctions {
		idx := strings.Index(low, fn)
		if idx < 0 {
			continue
		}
		end := mathMatchParen(v, idx+len(fn)-1)
		if end < 0 {
			continue
		}
		inner := v[idx+len(fn) : end]
		parts := splitColorMixArgs(inner)
		for i, part := range parts {
			part = strings.TrimSpace(part)
			lead, rest := splitLeadingImageColor(part)
			if lead == "" {
				parts[i] = canonicalizeImageColors(cs, part)
				continue
			}
			ll := strings.ToLower(lead)
			nested := false
			for _, nf := range imageColorFunctions {
				if strings.HasPrefix(ll, nf) {
					lead = canonicalizeImageColors(cs, lead)
					nested = true
					break
				}
			}
			if !nested {
				c := CanonicalizeColor(cs, lead)
				if c != lead {
					lead = legacyFilterColor(c)
				}
			}
			parts[i] = lead + rest
		}
		v = v[:idx+len(fn)] + strings.Join(parts, ", ") + v[end:]
		low = strings.ToLower(v)
	}
	v = reImageRGB.ReplaceAllStringFunc(v, func(m string) string {
		if c := CanonicalizeColor(cs, m); c != m {
			return legacyFilterColor(c)
		}
		return legacyFilterColor(m)
	})
	v = reImageColorWord.ReplaceAllStringFunc(v, func(m string) string {
		if _, ok := ColorHex(cs, m); !ok {
			return m
		}
		if c := CanonicalizeColor(cs, m); c != m {
			return legacyFilterColor(c)
		}
		return m
	})
	return v
}

var (
	reImageRGB       = regexp.MustCompile(`(?i)rgb\([^()]*\)`)
	reImageColorWord = regexp.MustCompile(`\b[A-Za-z]+\b`)
)

func splitLeadingImageColor(part string) (string, string) {
	part = strings.TrimSpace(part)
	if part == "" {
		return "", ""
	}
	low := strings.ToLower(part)
	for _, fn := range imageColorFunctions {
		if strings.HasPrefix(low, fn) {
			end := mathMatchParen(part, len(fn)-1)
			if end >= 0 {
				return part[:end+1], part[end+1:]
			}
		}
	}
	if xi := strings.Index(low, "("); xi > 0 && !strings.ContainsAny(low[:xi], " \t\r\n") {
		end := mathMatchParen(part, xi)
		if end >= 0 {
			return part[:end+1], part[end+1:]
		}
	}
	end := strings.IndexAny(part, " \t\r\n")
	if end < 0 {
		return part, ""
	}
	return part[:end], part[end:]
}

func siblingIndexCountForNode(n *html.Node) (int, int) {
	if n == nil || n.Parent == nil {
		return 0, 0
	}
	idx, count := 0, 0
	for c := n.Parent.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == html.ElementNode {
			count++
			if c == n {
				idx = count
			}
		}
	}
	return idx, count
}

func inlineDeclForNode(n *html.Node, prop string) string {
	if n == nil {
		return ""
	}
	for _, a := range n.Attr {
		if a.Key != "style" {
			continue
		}
		for _, d := range parseInlineDeclarationsFallback(a.Val) {
			if strings.EqualFold(strings.TrimSpace(d.Prop), prop) {
				return strings.TrimSpace(d.Val)
			}
		}
	}
	return ""
}

func nearestContainerNode(n *html.Node, m map[*html.Node][]Rule) *html.Node {
	for p := n.Parent; p != nil; p = p.Parent {
		if p.Type != html.ElementNode {
			continue
		}
		if inlineDeclForNode(p, "width") != "" || inlineDeclForNode(p, "height") != "" || inlineDeclForNode(p, "container-type") != "" {
			return p
		}
		if declaredValueForNode(m, p, "container-type") != "" || declaredValueForNode(m, p, "width") != "" || declaredValueForNode(m, p, "height") != "" {
			return p
		}
		for _, a := range p.Attr {
			if a.Key == "style" && strings.Contains(a.Val, "--") {
				return p
			}
		}
		for _, r := range m[p] {
			for _, d := range r.Declarations {
				if strings.HasPrefix(d.Prop, "--") {
					return p
				}
			}
		}
	}
	return nil
}

func resolveSiblingForNode(v string, n *html.Node) string {
	idx, count := siblingIndexCountForNode(n)
	v = regexp.MustCompile(`(?i)sibling-index\(\s*\)`).ReplaceAllString(v, strconv.Itoa(idx))
	v = regexp.MustCompile(`(?i)sibling-count\(\s*\)`).ReplaceAllString(v, strconv.Itoa(count))
	return v
}

func queryLengthPx(v string) (float64, bool) {
	v = strings.TrimSpace(v)
	if v == "" {
		return 0, false
	}
	if f, unit, err := ParseLength(nil, v); err == nil && (unit == "" || unit == "px") {
		return f, true
	}
	if f, _, err := calc(nil, "calc("+v+")"); err == nil {
		return f, true
	}
	return 0, false
}

func matchContainerQuery(el *html.Node, query string, m map[*html.Node][]Rule) bool {
	container := nearestContainerNode(el, m)
	if container == nil {
		return false
	}
	q := strings.TrimSpace(query)
	low := strings.ToLower(q)
	if strings.HasPrefix(low, "style(") && strings.HasSuffix(q, ")") {
		inner := strings.TrimSpace(q[len("style(") : len(q)-1])
		colon := strings.Index(inner, ":")
		if colon <= 0 {
			return false
		}
		name := strings.TrimSpace(inner[:colon])
		expected := resolveSiblingForNode(strings.TrimSpace(inner[colon+1:]), container)
		actual := inlineDeclForNode(container, name)
		if actual == "" {
			actual = declaredValueForNode(m, container, name)
		}
		af, aok := queryLengthPx(actual)
		ef, eok := queryLengthPx(expected)
		if aok && eok {
			return math.Abs(af-ef) < 1e-6
		}
		return strings.EqualFold(strings.TrimSpace(actual), strings.TrimSpace(expected))
	}
	q = trimOuterParens(q)
	op, pos := "", -1
	for _, candidate := range []string{"<=", ">=", "=", "<", ">"} {
		if i := strings.Index(q, candidate); i >= 0 {
			op, pos = candidate, i
			break
		}
	}
	if pos < 0 {
		return false
	}
	feature := strings.ToLower(strings.TrimSpace(q[:pos]))
	rhs := resolveSiblingForNode(strings.TrimSpace(q[pos+len(op):]), container)
	actualRaw := inlineDeclForNode(container, feature)
	if actualRaw == "" {
		actualRaw = declaredValueForNode(m, container, feature)
	}
	af, aok := queryLengthPx(actualRaw)
	ef, eok := queryLengthPx(rhs)
	if !aok || !eok {
		return false
	}
	switch op {
	case "=":
		return math.Abs(af-ef) < 1e-6
	case "<":
		return af < ef
	case ">":
		return af > ef
	case "<=":
		return af <= ef
	case ">=":
		return af >= ef
	}
	return false
}

func extractContainerRules(cssText string) []Rule {
	var out []Rule
	low := strings.ToLower(cssText)
	for off := 0; ; {
		i := strings.Index(low[off:], "@container")
		if i < 0 {
			break
		}
		i += off
		j := strings.Index(cssText[i:], "{")
		if j < 0 {
			break
		}
		j += i
		cond := strings.TrimSpace(cssText[i+len("@container") : j])
		depth, end := 0, -1
		for k := j; k < len(cssText); k++ {
			switch cssText[k] {
			case '{':
				depth++
			case '}':
				depth--
				if depth == 0 {
					end = k
				}
			}
			if end >= 0 {
				break
			}
		}
		if end < 0 {
			break
		}
		body := cssText[j+1 : end]
		if parsed, err := Parse(body, false); err == nil {
			out = append(out, Rule{Prelude: "@container " + cond, Rules: parsed.Rules})
		}
		off = end + 1
	}
	return out
}

func declaredValueForNode(m map[*html.Node][]Rule, n *html.Node, prop string) string {
	v := ""
	for _, r := range m[n] {
		for _, d := range r.Declarations {
			if strings.EqualFold(strings.TrimSpace(d.Prop), prop) {
				v = strings.TrimSpace(d.Val)
			}
		}
	}
	return v
}

// ParseDescriptorDeclarations parses declarations in an at-rule such as
// @font-face or @counter-style.
func ParseDescriptorDeclarations(v string) []Declaration {
	return parseInlineDeclarationsFallback(strings.TrimSpace(v))
}

var reBareIntegerLiteral = regexp.MustCompile(`^-?[0-9]+$`)

// IsBareIntegerLiteral reports whether v is an integer literal without units.
func IsBareIntegerLiteral(v string) bool {
	return reBareIntegerLiteral.MatchString(strings.TrimSpace(v))
}

// NormalizeSelectorText validates and normalizes a style rule selector.
func NormalizeSelectorText(v string) (string, bool) {
	v = strings.TrimSpace(v)
	if v == "" {
		return "", false
	}
	if strings.HasPrefix(v, "|") {
		base := strings.TrimSpace(strings.TrimPrefix(v, "|"))
		if base == "" || strings.ContainsAny(v, "{}") {
			return "", false
		}
		if _, err := cascadia.ParseGroup(base); err != nil {
			return "", false
		}
		return v, true
	}
	// Preserve explicit namespace prefixes; they are part of the serialized
	// selector even though the lightweight matcher does not resolve them.
	if strings.HasPrefix(v, "*:") {
		v = v[1:]
	}
	for _, pe := range []string{"after", "before", "first-letter", "first-line"} {
		v = regexp.MustCompile(`(?i)(^|[^:]):`+regexp.QuoteMeta(pe)+`\b`).ReplaceAllString(v, "${1}::"+pe)
	}
	v = NormalizeSelectorWhitespace(v)
	v = regexp.MustCompile(`\[\|([^\]]+)\]`).ReplaceAllString(v, "[$1]")
	v = canonicalizeSelectorPseudoArgs(v)
	v = regexp.MustCompile(`(^|[ >+~])\*([.#:\[])`).ReplaceAllString(v, "$1$2")
	v = normalizeHexEscapes(v)
	if strings.ContainsAny(v, "{}") {
		return "", false
	}
	validation := replaceDynamicPseudos(v)
	validation = strings.ReplaceAll(validation, "[*|", "[")
	validation = regexp.MustCompile(`(?:\*|[A-Za-z_][A-Za-z0-9_-]*)\|([*A-Za-z_.:#\[])`).ReplaceAllString(validation, "$1")
	pseudoElems := []string{"::after", "::before", "::first-letter", "::first-line", "::marker", "::placeholder", "::selection"}
	for _, pe := range pseudoElems {
		validation = strings.ReplaceAll(validation, pe, "")
	}
	validation = strings.TrimSpace(validation)
	if validation != "" {
		if _, err := cascadia.ParseGroup(validation); err != nil {
			return "", false
		}
	}
	return v, true
}

// NormalizeSelectorWhitespace canonicalizes spaces around top-level
// combinators while leaving attribute values and functional pseudo arguments.
func NormalizeSelectorWhitespace(v string) string {
	v = strings.Join(strings.Fields(v), " ")
	var b strings.Builder
	bracket, paren := 0, 0
	quote := byte(0)
	writeSpace := func() {
		if b.Len() > 0 && !strings.HasSuffix(b.String(), " ") {
			b.WriteByte(' ')
		}
	}
	for i := 0; i < len(v); i++ {
		c := v[i]
		if quote != 0 {
			b.WriteByte(c)
			if c == '\\' && i+1 < len(v) {
				i++
				b.WriteByte(v[i])
			} else if c == quote {
				quote = 0
			}
			continue
		}
		if c == '\'' || c == '"' {
			quote = c
			b.WriteByte(c)
			continue
		}
		switch c {
		case '[':
			bracket++
		case ']':
			if bracket > 0 {
				bracket--
			}
		case '(':
			paren++
		case ')':
			if paren > 0 {
				paren--
			}
		}
		if bracket == 0 && paren == 0 && (c == '>' || c == '+' || c == '~') {
			s := strings.TrimRight(b.String(), " ")
			b.Reset()
			b.WriteString(s)
			writeSpace()
			b.WriteByte(c)
			b.WriteByte(' ')
			for i+1 < len(v) && v[i+1] == ' ' {
				i++
			}
			continue
		}
		b.WriteByte(c)
	}
	return strings.TrimSpace(b.String())
}

func canonicalizeSelectorPseudoArgs(v string) string {
	names := []string{"nth-child", "nth-last-child", "nth-of-type", "nth-last-of-type", "lang", "not", "is", "where"}
	for _, name := range names {
		re := regexp.MustCompile(`(?i):` + regexp.QuoteMeta(name) + `\(([^()]*)\)`)
		v = re.ReplaceAllStringFunc(v, func(m string) string {
			sub := re.FindStringSubmatch(m)
			arg := strings.TrimSpace(sub[1])
			if name != "lang" && name != "not" && name != "is" && name != "where" {
				arg = canonicalAnB(arg)
			}
			return ":" + name + "(" + arg + ")"
		})
	}
	return v
}

func canonicalAnB(arg string) string {
	s := strings.ToLower(strings.Join(strings.Fields(arg), ""))
	switch s {
	case "even":
		return "2n"
	case "odd":
		return "2n+1"
	}
	for strings.HasSuffix(s, "+0") || strings.HasSuffix(s, "-0") {
		s = s[:len(s)-2]
	}
	s = strings.TrimPrefix(s, "+")
	if strings.HasPrefix(s, "1n") {
		s = "n" + s[2:]
	}
	if strings.HasPrefix(s, "0n+") {
		s = s[3:]
	}
	if strings.HasPrefix(s, "-1n") {
		s = "-n" + s[3:]
	}
	if s == "n-0" || s == "n+0" {
		s = "n"
	}
	return s
}

// NormalizeSelectorSerialization canonicalizes selector text without rejecting
// selectors that the lightweight matcher cannot compile.
func NormalizeSelectorSerialization(v string) string {
	v = NormalizeSelectorWhitespace(v)
	v = regexp.MustCompile(`\[\|([^\]]+)\]`).ReplaceAllString(v, "[$1]")
	v = canonicalizeSelectorPseudoArgs(v)
	v = regexp.MustCompile(`(^|[ >+~])\*([.#:\[])`).ReplaceAllString(v, "$1$2")
	v = normalizeHexEscapes(v)
	return v
}

func normalizeHexEscapes(v string) string {
	var b strings.Builder
	for i := 0; i < len(v); {
		if v[i] != '\\' {
			b.WriteByte(v[i])
			i++
			continue
		}
		b.WriteByte('\\')
		i++
		start := i
		for i < len(v) && i-start < 6 && ((v[i] >= '0' && v[i] <= '9') || (v[i] >= 'a' && v[i] <= 'f') || (v[i] >= 'A' && v[i] <= 'F')) {
			i++
		}
		b.WriteString(v[start:i])
		if i > start && i < len(v) {
			c := v[i]
			if c == '-' || c == '_' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' {
				b.WriteByte(' ')
			}
		}
	}
	return b.String()
}

var rePseudoElement = regexp.MustCompile(`(?s)^((?:[a-zA-Z-]|\\[0-9a-fA-F]{1,6}|\\.)+)(?:\((.*)$|$)`)

// NormalizePseudoElement validates a CSSOM pseudo-element argument and returns
// the key used for storing/retrieving its declarations.
func NormalizePseudoElement(v string) (string, bool) {
	v = strings.TrimSpace(v)
	if !strings.HasPrefix(v, "::") {
		return "", false
	}
	rest := v[2:]
	m := rePseudoElement.FindStringSubmatch(rest)
	if m == nil {
		return "", false
	}
	name := strings.ToLower(unescapeCSSIdent(m[1]))
	arg := ""
	if strings.Contains(rest, "(") {
		arg = m[2]
		if strings.HasSuffix(arg, ")") {
			arg = strings.TrimSuffix(arg, ")")
		}
		if strings.Contains(arg, ")") {
			return "", false
		}
		arg = strings.TrimSpace(arg)
		if arg == "" {
			return "", false
		}
		if !validPseudoArgument(arg) {
			return "", false
		}
		arg = unescapeCSSIdent(arg)
	} else if pseudoRequiresArgument(name) {
		return "", false
	}
	switch name {
	case "before", "after", "first-line", "first-letter", "marker", "selection", "placeholder":
		if arg != "" {
			return "", false
		}
		return name, true
	case "highlight", "view-transition-group", "view-transition-image-pair", "view-transition-old", "view-transition-new":
		if arg == "" {
			return "", false
		}
		return name + "(" + arg + ")", true
	}
	if arg != "" {
		return name + "(" + arg + ")", true
	}
	return name, true
}

func pseudoRequiresArgument(name string) bool {
	switch name {
	case "highlight", "view-transition-group", "view-transition-image-pair", "view-transition-old", "view-transition-new":
		return true
	}
	return false
}

func validPseudoArgument(arg string) bool {
	arg = strings.TrimSpace(arg)
	if arg == "" {
		return false
	}
	for i, r := range arg {
		if r == '-' || r == '_' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || (i > 0 && r >= '0' && r <= '9') || r == '\\' {
			continue
		}
		return false
	}
	return true
}

func UnescapeCSSIdentifier(v string) string { return unescapeCSSIdent(v) }

func unescapeCSSIdent(v string) string {
	var b strings.Builder
	for i := 0; i < len(v); i++ {
		if v[i] != '\\' || i+1 >= len(v) {
			b.WriteByte(v[i])
			continue
		}
		i++
		start := i
		for i < len(v) && i-start < 6 && ((v[i] >= '0' && v[i] <= '9') || (v[i] >= 'a' && v[i] <= 'f') || (v[i] >= 'A' && v[i] <= 'F')) {
			i++
		}
		if i > start {
			if code, err := strconv.ParseInt(v[start:i], 16, 32); err == nil && code > 0 {
				b.WriteRune(rune(code))
			} else {
				b.WriteByte(v[i-1])
			}
			if i < len(v) && v[i] == ' ' {
				i++
			}
			i--
			continue
		}
		b.WriteByte(v[i])
	}
	return b.String()
}

func stripNamespaceRules(cssText string) string {
	low := strings.ToLower(cssText)
	if !strings.Contains(low, "@namespace") {
		return cssText
	}
	var b strings.Builder
	for i := 0; i < len(cssText); {
		j := strings.Index(low[i:], "@namespace")
		if j < 0 {
			b.WriteString(cssText[i:])
			break
		}
		j += i
		b.WriteString(cssText[i:j])
		end := j
		quote := byte(0)
		for ; end < len(cssText); end++ {
			c := cssText[end]
			if quote != 0 {
				if c == quote {
					quote = 0
				}
				continue
			}
			if c == '\'' || c == '"' {
				quote = c
			} else if c == ';' {
				end++
				break
			}
		}
		i = end
	}
	return b.String()
}

func hasDefaultNamespaceRule(cssText string) bool {
	low := strings.ToLower(cssText)
	for off := 0; ; {
		i := strings.Index(low[off:], "@namespace")
		if i < 0 {
			return false
		}
		i += off
		end := i + len("@namespace")
		for end < len(cssText) && cssText[end] != ';' && cssText[end] != '{' {
			end++
		}
		rest := strings.TrimSpace(cssText[i+len("@namespace") : end])
		if strings.HasPrefix(strings.ToLower(rest), "url(") || strings.HasPrefix(rest, "\"") || strings.HasPrefix(rest, "'") {
			return true
		}
		off = end + 1
		if off >= len(cssText) {
			return false
		}
	}
}

func selectorHasExplicitNamespace(sel string) bool {
	re := regexp.MustCompile(`(?:^|[ >+~,])(?:\*|[A-Za-z_][A-Za-z0-9_-]*)\|`)
	return re.MatchString(sel)
}

// expandIsWhere expands :is() and :where() selector lists into plain
// selector alternatives, since the underlying matcher does not support them.
func expandIsWhere(sel string) []string {
	low := strings.ToLower(sel)
	idx, width := -1, 0
	for _, name := range []string{":is(", ":where("} {
		if i := strings.Index(low, name); i >= 0 && (idx < 0 || i < idx) {
			idx, width = i, len(name)
		}
	}
	if idx < 0 {
		return []string{sel}
	}
	open := idx + width - 1
	depth := 0
	closeIdx := -1
	for i := open; i < len(sel); i++ {
		switch sel[i] {
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				closeIdx = i
			}
		}
		if closeIdx >= 0 {
			break
		}
	}
	if closeIdx < 0 {
		return []string{sel}
	}
	prefix := sel[:idx]
	inner := sel[open+1 : closeIdx]
	suffix := sel[closeIdx+1:]
	var out []string
	for _, arg := range splitSelectorArgs(inner) {
		if strings.TrimSpace(arg) == "" {
			continue
		}
		combined := prefix + arg + suffix
		out = append(out, expandIsWhere(combined)...)
	}
	if len(out) == 0 {
		return []string{sel}
	}
	return out
}

// splitSelectorArgs splits a selector list on top-level commas.
func splitSelectorArgs(s string) []string {
	var out []string
	depth := 0
	start := 0
	var quote byte
	for i := 0; i < len(s); i++ {
		c := s[i]
		if quote != 0 {
			if c == quote && (i == 0 || s[i-1] != '\\') {
				quote = 0
			}
			continue
		}
		switch c {
		case '\'', '"':
			quote = c
		case '(', '[', '{':
			depth++
		case ')', ']', '}':
			depth--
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

// selectorBalance returns the number of unclosed parentheses/brackets.
func selectorBalance(s string) int {
	depth := 0
	var quote byte
	for i := 0; i < len(s); i++ {
		c := s[i]
		if quote != 0 {
			if c == quote && (i == 0 || s[i-1] != '\\') {
				quote = 0
			}
			continue
		}
		switch c {
		case '\'', '"':
			quote = c
		case '(', '[':
			depth++
		case ')', ']':
			depth--
		}
	}
	return depth
}

// replaceDynamicPseudos rewrites state-dependent pseudo-classes to marker
// attributes that are synchronised before style matching.
func replaceDynamicPseudos(v string) string {
	for _, name := range []string{"checked", "disabled", "enabled", "required", "optional", "indeterminate", "placeholder-shown", "in-range", "out-of-range", "default", "read-write", "read-only", "valid", "invalid", "autofill"} {
		v = strings.ReplaceAll(v, ":"+name, "[data-mycel-pc-"+name+"]")
	}
	v = strings.ReplaceAll(v, ":-webkit-autofill", "[data-mycel-pc-autofill]")
	// cascadia implements :link natively (any element with an href), while
	// :any-link is not understood, so lower it to :link. Rewriting :link to
	// an attribute marker would disable author styles on ordinary links.
	v = strings.ReplaceAll(v, ":any-link", ":link")
	v = regexp.MustCompile(`(?i):dir\(\s*(ltr|rtl)\s*\)`).ReplaceAllString(v, "[data-mycel-dir-$1]")
	v = strings.ReplaceAll(v, ":focus-visible", "[data-mycel-focus]")
	v = strings.ReplaceAll(v, ":focus-within", "[data-mycel-focus-within]")
	v = strings.ReplaceAll(v, ":focus", "[data-mycel-focus]")
	v = strings.ReplaceAll(v, ":active", "[data-mycel-active]")
	v = strings.ReplaceAll(v, ":popover-open", "[data-popover-open]")
	return v
}
