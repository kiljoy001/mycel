package style

import (
	"strings"
	"testing"

	"golang.org/x/net/html"
)

func findHTMLByID(n *html.Node, id string) *html.Node {
	if n == nil {
		return nil
	}
	for _, a := range n.Attr {
		if a.Key == "id" && a.Val == id {
			return n
		}
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if r := findHTMLByID(c, id); r != nil {
			return r
		}
	}
	return nil
}

func TestPreprocessStripsCharsetAndCollectsImports(t *testing.T) {
	src := `
@charset "UTF-8";
@import url("a.css") screen;
@import "b.css";
body { color: red; }
`
	bs, ct, imports, err := Preprocess(src)
	if err != nil {
		t.Fatalf("Preprocess failed: %v", err)
	}
	if ct.MediaType != "text/css" {
		t.Fatalf("unexpected media type: %q", ct.MediaType)
	}
	if got := ct.Params["charset"]; got != `"UTF-8"` {
		t.Fatalf("unexpected charset: %q", got)
	}
	if len(imports) != 2 || imports[0] != "a.css" || imports[1] != "b.css" {
		t.Fatalf("unexpected imports: %#v", imports)
	}
	cleaned := string(bs)
	if strings.Contains(cleaned, "@charset") || strings.Contains(cleaned, "@import") {
		t.Fatalf("preprocess should strip @charset/@import, got: %q", cleaned)
	}
	if !strings.Contains(cleaned, "body { color: red; }") {
		t.Fatalf("preprocess removed main rule unexpectedly: %q", cleaned)
	}
}

func TestParseComplexValuesAndCustomProperties(t *testing.T) {
	cssText := `
:root {
  --base: 10px;
  --ink: rgb(1, 2, 3);
}
#x {
  background: linear-gradient(45deg, rgba(0,0,0,.5), transparent), url("a,b.png");
  margin-left: calc(var(--base) * 2);
  color: var(--ink);
}`
	s, err := Parse(cssText, false)
	if err != nil {
		t.Fatalf("Parse failed: %v", err)
	}
	if len(s.Rules) != 2 {
		t.Fatalf("expected 2 rules, got %d", len(s.Rules))
	}
	if s.Rules[0].Selectors[0].Val != ":root" {
		t.Fatalf("first selector mismatch: %#v", s.Rules[0].Selectors)
	}
	if s.Rules[0].Declarations[0].Prop != "--base" {
		t.Fatalf("missing custom property in :root rule: %#v", s.Rules[0].Declarations)
	}
	if s.Rules[1].Selectors[0].Val != "#x" {
		t.Fatalf("second selector mismatch: %#v", s.Rules[1].Selectors)
	}
	gotBg := ""
	for _, d := range s.Rules[1].Declarations {
		if d.Prop == "background" {
			gotBg = d.Val
		}
	}
	if gotBg == "" {
		t.Fatalf("background declaration not parsed")
	}
	if !strings.Contains(gotBg, `linear-gradient(`) || !strings.Contains(gotBg, `url("a,b.png")`) {
		t.Fatalf("background value malformed: %q", gotBg)
	}
}

func TestFetchNodeMapSpecificityImportantAndSourceOrder(t *testing.T) {
	doc, err := html.Parse(strings.NewReader(`<html><body><div id="x" class="c"></div></body></html>`))
	if err != nil {
		t.Fatalf("parse html failed: %v", err)
	}
	cssText := `
div { color: green; }
.c { color: blue; }
#x { color: red; }
#x { color: orange; }
div { color: black !important; }
`
	nm, err := FetchNodeMap(doc, cssText)
	if err != nil {
		t.Fatalf("FetchNodeMap failed: %v", err)
	}
	n := findHTMLByID(doc, "x")
	if n == nil {
		t.Fatalf("target node missing")
	}
	m, ok := nm[n]
	if !ok {
		t.Fatalf("target style map missing")
	}
	d, ok := m.Declarations["color"]
	if !ok {
		t.Fatalf("color declaration missing")
	}
	if d.Val != "black" || !d.Important {
		t.Fatalf("unexpected winning color declaration: %+v", d)
	}
}

func TestFetchNodeMapHoverDeclarationsAreSeparated(t *testing.T) {
	doc, err := html.Parse(strings.NewReader(`<html><body><div id="x"></div></body></html>`))
	if err != nil {
		t.Fatalf("parse html failed: %v", err)
	}
	cssText := `
#x { width: 100px; color: blue; }
#x:hover { width: 150px; color: red; }
`
	nm, err := FetchNodeMap(doc, cssText)
	if err != nil {
		t.Fatalf("FetchNodeMap failed: %v", err)
	}
	n := findHTMLByID(doc, "x")
	if n == nil {
		t.Fatalf("target node missing")
	}
	m := nm[n]

	if got := m.Declarations["width"].Val; got != "100px" {
		t.Fatalf("base width mismatch: %q", got)
	}
	if got := m.Declarations["color"].Val; got != "blue" {
		t.Fatalf("base color mismatch: %q", got)
	}
	if got := m.HoverDeclarations["width"].Val; got != "150px" {
		t.Fatalf("hover width mismatch: %q", got)
	}
	if got := m.HoverDeclarations["color"].Val; got != "red" {
		t.Fatalf("hover color mismatch: %q", got)
	}

	if m.Styled(false).Declarations["width"].Val != "100px" {
		t.Fatalf("Styled(false) width should stay base")
	}
	if m.Styled(true).Declarations["width"].Val != "150px" {
		t.Fatalf("Styled(true) width should apply hover")
	}
}

func TestNewMapInlineStyleExpandsAndResolvesCalcVar(t *testing.T) {
	h := &html.Node{
		Type: html.ElementNode,
		Data: "div",
		Attr: []html.Attribute{
			{Key: "style", Val: "--s: 12px; width: calc(var(--s) * 3); padding: 2px 4px;"},
		},
	}
	m := NewMap(h)
	if got := m.Css("width"); got != "36px" {
		t.Fatalf("computed width mismatch: got %q want %q", got, "36px")
	}
	if got := m.Declarations["padding-left"].Val; got != "4px" {
		t.Fatalf("padding shorthand expansion failed: %q", got)
	}
}

func TestFetchNodeRulesSpecificityTriples(t *testing.T) {
	doc, err := html.Parse(strings.NewReader(`<html><body><div id="x" class="c"></div></body></html>`))
	if err != nil {
		t.Fatalf("parse html failed: %v", err)
	}
	cssText := `
div { z-index: 1; }
.c { z-index: 2; }
#x { z-index: 3; }
`
	mr, _, err := FetchNodeRules(doc, cssText)
	if err != nil {
		t.Fatalf("FetchNodeRules failed: %v", err)
	}
	n := findHTMLByID(doc, "x")
	if n == nil {
		t.Fatalf("target node missing")
	}
	rs := mr[n]
	got := map[[3]int]bool{}
	for _, r := range rs {
		for _, d := range r.Declarations {
			if d.Prop == "z-index" {
				got[[3]int{d.Specificity[0], d.Specificity[1], d.Specificity[2]}] = true
			}
		}
	}
	for _, exp := range [][3]int{{0, 0, 1}, {0, 1, 0}, {1, 0, 0}} {
		if !got[exp] {
			t.Fatalf("expected specificity %v in matched declarations, got=%v", exp, got)
		}
	}
}

func TestResolveVarsFallbackAndCycleBehavior(t *testing.T) {
	mFallback := Map{
		Declarations: map[string]Declaration{
			"width": {Prop: "width", Val: "var(--missing, 11px)"},
		},
	}
	if got := mFallback.Css("width"); got != "11px" {
		t.Fatalf("var() fallback not applied: got %q want %q", got, "11px")
	}

	mCycle := Map{
		Declarations: map[string]Declaration{
			"--a":   {Prop: "--a", Val: "var(--b, 5px)"},
			"--b":   {Prop: "--b", Val: "var(--a, 7px)"},
			"width": {Prop: "width", Val: "var(--a, 9px)"},
		},
	}
	if got := mCycle.Css("width"); got != "" {
		t.Fatalf("circular var() should collapse to empty string in current engine, got %q", got)
	}
}

func TestCssCalcClampAndColorCanonicalization(t *testing.T) {
	m := Map{
		Declarations: map[string]Declaration{
			"width":   {Prop: "width", Val: "calc(5px - 9px)"},
			"opacity": {Prop: "opacity", Val: "calc(250%)"},
			"--ink":   {Prop: "--ink", Val: "red"},
			"color":   {Prop: "color", Val: "var(--ink)"},
		},
	}

	if got := m.Css("width"); got != "0px" {
		t.Fatalf("width clamp failed: got %q want %q", got, "0px")
	}
	if got := m.Css("opacity"); got != "1" {
		t.Fatalf("opacity clamp failed: got %q want %q", got, "1")
	}
	if got := m.Css("color"); got != "rgb(255 0 0)" {
		t.Fatalf("color canonicalization failed: got %q want %q", got, "rgb(255 0 0)")
	}
}

func TestPreprocessImportURLVariants(t *testing.T) {
	src := `
@import url(base.css);
@import url("quoted.css");
@import url('single.css');
@import "string.css";
.x { color: red; }
`
	_, _, imports, err := Preprocess(src)
	if err != nil {
		t.Fatalf("Preprocess failed: %v", err)
	}
	want := []string{"base.css", "quoted.css", "single.css", "string.css"}
	if len(imports) != len(want) {
		t.Fatalf("unexpected imports length: got=%d want=%d imports=%v", len(imports), len(want), imports)
	}
	for i := range want {
		if imports[i] != want[i] {
			t.Fatalf("import[%d]: got %q want %q (all=%v)", i, imports[i], want[i], imports)
		}
	}
}

func TestNewMapLegacyAttrsWidthHeightAndBgColor(t *testing.T) {
	h := &html.Node{
		Type: html.ElementNode,
		Data: "table",
		Attr: []html.Attribute{
			{Key: "width", Val: "320"},
			{Key: "height", Val: "180"},
			{Key: "bgcolor", Val: "#abcdef"},
		},
	}
	m := NewMap(h)
	if got := m.Declarations["width"].Val; got != "320px" {
		t.Fatalf("legacy width attr parse failed: got %q want %q", got, "320px")
	}
	if got := m.Declarations["height"].Val; got != "180px" {
		t.Fatalf("legacy height attr parse failed: got %q want %q", got, "180px")
	}
	if got := m.Declarations["background-color"].Val; got != "#abcdef" {
		t.Fatalf("legacy bgcolor attr parse failed: got %q want %q", got, "#abcdef")
	}
}

func TestFetchNodeMapMediaQueriesRespectViewportWidth(t *testing.T) {
	doc, err := html.Parse(strings.NewReader(`<html><body><div id="x"></div></body></html>`))
	if err != nil {
		t.Fatalf("parse html failed: %v", err)
	}
	cssText := `
#x { color: blue; }
@media only screen and (max-width: 600px) { #x { color: red; } }
@media only screen and (min-width: 800px) { #x { width: 123px; } }
`
	oldWidth := MediaValues["width"]
	defer func() {
		MediaValues["width"] = oldWidth
	}()

	n := findHTMLByID(doc, "x")
	if n == nil {
		t.Fatalf("target node missing")
	}

	MediaValues["width"] = "500px"
	nmSmall, err := FetchNodeMap(doc, cssText)
	if err != nil {
		t.Fatalf("FetchNodeMap small failed: %v", err)
	}
	if got := nmSmall[n].Declarations["color"].Val; got != "red" {
		t.Fatalf("small viewport color mismatch: got %q want %q", got, "red")
	}
	if _, ok := nmSmall[n].Declarations["width"]; ok {
		t.Fatalf("small viewport should not apply min-width media rule")
	}

	MediaValues["width"] = "900px"
	nmLarge, err := FetchNodeMap(doc, cssText)
	if err != nil {
		t.Fatalf("FetchNodeMap large failed: %v", err)
	}
	if got := nmLarge[n].Declarations["color"].Val; got != "blue" {
		t.Fatalf("large viewport base color mismatch: got %q want %q", got, "blue")
	}
	if got := nmLarge[n].Declarations["width"].Val; got != "123px" {
		t.Fatalf("large viewport width mismatch: got %q want %q", got, "123px")
	}
}

func TestFetchNodeMapPseudoElementDeclarationsAreIsolated(t *testing.T) {
	doc, err := html.Parse(strings.NewReader(`<html><body><div id="x"></div></body></html>`))
	if err != nil {
		t.Fatalf("parse html failed: %v", err)
	}
	cssText := `
#x { color: green; }
#x::before { color: red; content: "B"; }
#x::after { color: blue; content: "A"; }
`
	nm, err := FetchNodeMap(doc, cssText)
	if err != nil {
		t.Fatalf("FetchNodeMap failed: %v", err)
	}
	n := findHTMLByID(doc, "x")
	if n == nil {
		t.Fatalf("target node missing")
	}
	m := nm[n]
	if got := m.Declarations["color"].Val; got != "green" {
		t.Fatalf("base color mismatch: got %q want %q", got, "green")
	}
	if got := m.BeforeDeclarations["color"].Val; got != "red" {
		t.Fatalf("before color mismatch: got %q want %q", got, "red")
	}
	if got := m.BeforeDeclarations["content"].Val; got != `"B"` {
		t.Fatalf("before content mismatch: got %q want %q", got, `"B"`)
	}
	if got := m.AfterDeclarations["color"].Val; got != "blue" {
		t.Fatalf("after color mismatch: got %q want %q", got, "blue")
	}
	if got := m.AfterDeclarations["content"].Val; got != `"A"` {
		t.Fatalf("after content mismatch: got %q want %q", got, `"A"`)
	}
}

func TestFetchNodeMapCompoundMediaQueryRequiresAllClauses(t *testing.T) {
	doc, err := html.Parse(strings.NewReader(`<html><body><div id="x"></div></body></html>`))
	if err != nil {
		t.Fatalf("parse html failed: %v", err)
	}
	n := findHTMLByID(doc, "x")
	if n == nil {
		t.Fatalf("target node missing")
	}

	cssText := `
#x { color: blue; }
@media screen and (max-width: 600px) and (orientation: portrait) {
	#x { color: red; }
}
`
	oldWidth := MediaValues["width"]
	oldOrientation := MediaValues["orientation"]
	defer func() {
		MediaValues["width"] = oldWidth
		MediaValues["orientation"] = oldOrientation
	}()

	MediaValues["width"] = "500px"
	MediaValues["orientation"] = "portrait"
	nmPortrait, err := FetchNodeMap(doc, cssText)
	if err != nil {
		t.Fatalf("FetchNodeMap portrait failed: %v", err)
	}
	if got := nmPortrait[n].Declarations["color"].Val; got != "red" {
		t.Fatalf("portrait media should match: got %q want %q", got, "red")
	}

	MediaValues["width"] = "500px"
	MediaValues["orientation"] = "landscape"
	nmLandscape, err := FetchNodeMap(doc, cssText)
	if err != nil {
		t.Fatalf("FetchNodeMap landscape failed: %v", err)
	}
	if got := nmLandscape[n].Declarations["color"].Val; got != "blue" {
		t.Fatalf("landscape should not match compound query: got %q want %q", got, "blue")
	}
}

func TestExpandBackgroundTreatsNonLastColorAsNonImageLayer(t *testing.T) {
	got := declsToMap(ExpandShorthand(Declaration{Prop: "background", Val: "red, url(a.png)"}))
	if got["background-image"] != "none, url(a.png)" {
		t.Fatalf("background-image mismatch: got %q want %q", got["background-image"], "none, url(a.png)")
	}
	if _, ok := got["background-color"]; ok {
		t.Fatalf("non-last color should not become background-color, got %q", got["background-color"])
	}
}

func TestFetchNodeMapExpandsGridGapAlias(t *testing.T) {
	doc, err := html.Parse(strings.NewReader(`<html><body><div id="x"></div></body></html>`))
	if err != nil {
		t.Fatalf("parse html failed: %v", err)
	}
	nm, err := FetchNodeMap(doc, `#x { grid-gap: 11px 13px; }`)
	if err != nil {
		t.Fatalf("FetchNodeMap failed: %v", err)
	}
	n := findHTMLByID(doc, "x")
	if n == nil {
		t.Fatalf("target node missing")
	}
	m := nm[n]
	if got := m.Declarations["row-gap"].Val; got != "11px" {
		t.Fatalf("row-gap mismatch: got %q want %q", got, "11px")
	}
	if got := m.Declarations["column-gap"].Val; got != "13px" {
		t.Fatalf("column-gap mismatch: got %q want %q", got, "13px")
	}
}
