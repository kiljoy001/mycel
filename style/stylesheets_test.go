package style

import (
	"fmt"
	"image"
	"math"
	"strings"
	"testing"

	"github.com/mjl-/duit"
	log "github.com/psilva261/mycel/logger"
	"golang.org/x/net/html"
)

func init() {
	log.Debug = true
}

func TestColorHex(t *testing.T) {
	tri, ok := ColorHex(nil, "red")
	if !ok {
		t.Fail()
	}

	hri, ok := ColorHex(nil, "#ff0000")
	if !ok {
		t.Fail()
	}

	if tri != hri {
		t.Fatalf("tri=%x hri=%x", tri, hri)
	}

	if _, ok := ColorHex(nil, "rgb(1,2)"); ok {
		t.Errorf("rgb(1,2) should fail")
	}

	// New tests
	if c, ok := ColorHex(nil, "rgb(255 0 0)"); !ok || uint32(c) != 0xff0000ff {
		t.Errorf("rgb(255 0 0) failed: %x", c)
	}
	if c, ok := ColorHex(nil, "rgba(255 0 0 / 0.5)"); !ok || uint32(c) != 0xff00007f {
		t.Errorf("rgba(255 0 0 / 0.5) failed: %x", c)
	}
	if c, ok := ColorHex(nil, "hsl(0, 100%, 50%)"); !ok || uint32(c) != 0xff0000ff {
		t.Errorf("hsl(0, 100%%, 50%%) failed: %x", c)
	}
	if c, ok := ColorHex(nil, "hsla(120 100% 50% / 0.1)"); !ok || uint32(c) != 0x00ff0019 {
		t.Errorf("hsla(120 100%% 50%% / 0.1) failed: %x", c)
	}
}

func TestColorHex3(t *testing.T) {
	c, ok := ColorHex(nil, "#fff")
	if !ok {
		t.Fail()
	}

	if uint32(c) != 0xffffffff {
		t.Errorf("c=%x", c)
	}
}

func TestColorCurrentColorOnColorPropertyUsesInheritedInitial(t *testing.T) {
	cs := Map{
		Declarations: map[string]Declaration{
			"color": {Prop: "color", Val: "currentColor"},
		},
	}

	if got := uint32(cs.Color()); got != 0x000000ff {
		t.Fatalf("Color() = %#x, want black", got)
	}
	if got := CanonicalizeColor(&cs, "currentColor"); got != "rgb(0 0 0)" {
		t.Fatalf("CanonicalizeColor(currentColor) = %q, want rgb(0 0 0)", got)
	}
}

func TestFetchNodeRules(t *testing.T) {
	data := `<body>
      		<h2 id="foo">a header</h2>
     		<h2 id="bar">another header</h2>
   		<p>Some text <b>in bold</b></p>
    	</body>`
	doc, err := html.Parse(strings.NewReader(data))
	if err != nil {
		t.Fail()
	}
	css := AddOnCSS + `
b {
	width: 100px!important;
}

@media only screen and (max-width: 600px) {
  body {
    background-color: lightblue;
  }
}
	`
	for _, w := range []int{400, 800} {
		MediaValues["width"] = fmt.Sprintf("%vpx", w)
		t.Logf("w=%v", w)
		m, _, err := FetchNodeRules(doc, css)
		if err != nil {
			t.Fail()
		}
		t.Logf("m=%+v", m)

		var b *html.Node
		var body *html.Node

		var f func(n *html.Node)
		f = func(n *html.Node) {
			switch n.Data {
			case "b":
				b = n
			case "body":
				body = n
			}
			for c := n.FirstChild; c != nil; c = c.NextSibling {
				f(c)
			}
		}

		f(doc)

		importantFound := false
		for _, r := range m[b] {
			if r.Declarations[0].Important {
				importantFound = true
			}
			for _, d := range r.Declarations {
				if d.Specificity[0] != 0 || d.Specificity[1] != 0 || d.Specificity[2] != 1 {
					t.Fail()
				}
			}
		}
		if !importantFound {
			t.Fail()
		}

		if w == 400 {
			var found bool
			for _, r := range m[body] {
				for _, d := range r.Declarations {
					if d.Prop == "background-color" && d.Val == "lightblue" {
						found = true
						break
					}
				}
			}
			if !found {
				t.Fatalf("lightblue not found in %v", m[body])
			}
		} else {
			for _, r := range m[body] {
				for _, d := range r.Declarations {
					if d.Prop == "background-color" && d.Val == "lightblue" {
						t.Fatalf("lightblue found for w=%v", w)
					}
				}
			}
		}
	}
}

func TestFetchNodeRules2(t *testing.T) {
	data := `<h2 id="outer">
				<h2 id="sp1">[</h2>
				<h2 id="sp2">]</h2>
			</h2>`
	doc, err := html.Parse(strings.NewReader(data))
	if err != nil {
		t.Fail()
	}
	m, _, err := FetchNodeRules(doc, AddOnCSS)
	if err != nil {
		t.Fail()
	}
	t.Logf("m=%+v", m)

	var outer *html.Node
	var sp1 *html.Node
	var sp2 *html.Node

	var f func(n *html.Node)
	f = func(n *html.Node) {
		if len(n.Attr) == 1 {
			switch n.Attr[0].Val {
			case "outer":
				outer = n
			case "sp1":
				sp1 = n
			case "sp2":
				sp2 = n
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			f(c)
		}
	}
	f(doc)

	/*t.Logf("outer=%+v", outer)
	t.Logf("sp1=%+v", sp1)
	t.Logf("sp2=%+v", sp2)*/

	for _, n := range []*html.Node{outer, sp1, sp2} {
		_, ok := m[n]
		if !ok {
			t.Errorf("not found: %+v", n)
		} else {
			t.Logf("success: %+v", n)
		}
	}
}

func TestFetchNodeMap(t *testing.T) {
	data := `<p>
      		<h2 id="foo">a header</h2>
     		<h2 id="bar">another header</h2>
   		<p>Some text <b>in bold</b></p>
    	</p>`
	doc, err := html.Parse(strings.NewReader(data))
	if err != nil {
		t.Fail()
	}
	m, err := FetchNodeMap(doc, AddOnCSS)
	if err != nil {
		t.Fail()
	}
	t.Logf("m=%+v", m)
}

func TestMergeNodeMaps(t *testing.T) {
	nodeMap := make(map[*html.Node]Map)
	data := `<p>
      		<a class="link" href="http://example.com">Test</a>
    	</p>`
	doc, err := html.Parse(strings.NewReader(data))
	if err != nil {
		t.Fail()
	}
	a := grep(doc, "a")
	m, err := FetchNodeMap(doc, AddOnCSS)
	if err != nil {
		t.Fail()
	}
	MergeNodeMaps(nodeMap, m)
	if nodeMap[a].Css("color") != "rgb(0 0 238)" {
		t.Fatalf("%v", nodeMap[a])
	}
	m2, err := FetchNodeMap(doc, `.link { color: red; }`)
	if err != nil {
		t.Fail()
	}
	MergeNodeMaps(nodeMap, m2)
	if nodeMap[a].Css("color") != "rgb(255 0 0)" {
		t.Fatalf("%v", nodeMap[a])
	}
}

func TestNewMapStyle(t *testing.T) {
	htms := []string{
		`<h2 style="color: green;">a header</h2>`,
		`<h2 style="color: green">a header</h2>`,
	}
	for _, htm := range htms {
		doc, err := html.Parse(strings.NewReader(htm))
		if err != nil {
			t.Fail()
		}

		h2 := grep(doc, "h2")
		m := NewMap(h2)

		if m.Declarations["color"].Val != "green" {
			t.Errorf("%+v", m)
		}
	}
}

func grep(nn *html.Node, tag string) *html.Node {
	var f func(n *html.Node) *html.Node
	f = func(n *html.Node) *html.Node {
		if n.Data == tag {
			return n
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if m := f(c); m != nil {
				return m
			}
		}
		return nil
	}
	return f(nn)
}

func TestSmaller(t *testing.T) {
	d := Declaration{
		Important: false,
	}
	dd := Declaration{
		Important: true,
	}
	if !smaller(d, dd) {
		t.Fail()
	}
}

func TestApplyChildStyleInherit(t *testing.T) {
	parent := Map{
		Declarations: make(map[string]Declaration),
	}
	parent.Declarations["height"] = Declaration{
		Prop: "height",
		Val:  "80px",
	}
	child := Map{
		Declarations: make(map[string]Declaration),
	}

	res := parent.ApplyChildStyle(child, true)
	if v := res.Declarations["height"].Val; v != "80px" {
		t.Fatalf("%s", v)
	}
}

func TestApplyChildStyleInherit2(t *testing.T) {
	parent := Map{
		Declarations: make(map[string]Declaration),
	}
	child := Map{
		Declarations: make(map[string]Declaration),
	}
	parent.Declarations["font-size"] = Declaration{
		Prop: "font-size",
		Val:  "12pt",
	}
	child.Declarations["font-size"] = Declaration{
		Prop: "font-size",
		Val:  "inherit",
	}

	res := parent.ApplyChildStyle(child, true)
	if v := res.Declarations["font-size"].Val; v != "12pt" {
		t.Fatalf("%s", v)
	}
}

func TestApplyChildStyleInherit3(t *testing.T) {
	parent := Map{
		Declarations: make(map[string]Declaration),
	}
	child := Map{
		Declarations: make(map[string]Declaration),
	}
	parent.Declarations["font-size"] = Declaration{
		Prop: "font-size",
		Val:  "12pt",
	}
	child.Declarations["font-size"] = Declaration{
		Prop: "font-size",
		Val:  "13pt",
	}

	res := parent.ApplyChildStyle(child, true)
	if v := res.Declarations["font-size"].Val; v != "13pt" {
		t.Fatalf("%s", v)
	}
}

func TestApplyChildStyleInherit4(t *testing.T) {
	parent := Map{
		Declarations: make(map[string]Declaration),
	}
	child := Map{
		Declarations: make(map[string]Declaration),
	}
	parent.Declarations["font-size"] = Declaration{
		Prop:        "font-size",
		Val:         "12pt",
		Specificity: [3]int{0, 2, 0},
	}
	child.Declarations["font-size"] = Declaration{
		Prop:        "font-size",
		Val:         "13pt",
		Specificity: [3]int{0, 1, 0},
	}

	res := parent.ApplyChildStyle(child, true)
	if v := res.Declarations["font-size"].Val; v != "12pt" {
		t.Fatalf("%s", v)
	}
}

func TestCalcLegacy(t *testing.T) {
	tests := map[string]float64{
		"calc(1px+2px)":         3.0,
		"calc(1px + 2px)":       3.0,
		"calc(1em+2px)":         14.0,
		"calc(1em+(2px-1px))":   13.0,
		"calc(1em+(2px-1.5px))": 12.5,
	}
	for x, px := range tests {
		f, _, err := ParseLength(nil, x)
		if err != nil {
			t.Fatalf("%v: %v", x, err)
		}
		if f != px {
			t.Fatalf("expected %v but got %v", px, f)
		}
	}
}

func TestCalc2(t *testing.T) {
	fails := []string{
		"calc(a+2px)",
		"calc(if(1)2)",
		"calc(quit)",
		"calc(1;)",
		"calc()",
		"calc(" + strings.Repeat("1", 501) + ")",
	}
	for _, x := range fails {
		_, _, err := ParseLength(nil, x)
		if err == nil {
			t.Fatalf("%v: %v", x, err)
		}
	}
}

func TestLength(t *testing.T) {
	lpx := map[string]float64{
		"auto":    0.0,
		"inherit": 0.0,
		"17px":    17.0,
		"10em":    120.0,
		"10ex":    120.0,
		"10vw":    128.0,
		"10vh":    108.0,
		"10%":     10.0,
		"101.6mm": 384,
	}
	for l, px := range lpx {
		f, _, err := ParseLength(nil, l)
		if err != nil {
			t.Fatalf("%v: %v", l, err)
		}
		if f != px {
			t.Fatalf("expected %v but got %v", px, f)
		}
	}
}

func TestTlbr(tt *testing.T) {
	cases := map[string]duit.Space{
		"1px 2px 3px 4px": duit.Space{Top: 1, Right: 2, Bottom: 3, Left: 4},
		"1px 2px 3px":     duit.Space{Top: 1, Right: 2, Bottom: 3, Left: 2},
		"1px 2px":         duit.Space{Top: 1, Right: 2, Bottom: 1, Left: 2},
		"1px":             duit.Space{Top: 1, Right: 1, Bottom: 1, Left: 1},
	}
	for v, exp := range cases {
		m := Map{
			Declarations: make(map[string]Declaration),
		}
		m.Declarations["margin"] = Declaration{
			Prop: "margin",
			Val:  v,
		}
		s, err := m.Tlbr("margin")
		if err != nil {
			tt.Errorf("%v", s)
		}
		if s != exp {
			tt.Errorf("%v: %v", s, exp)
		}
	}
}

func TestCssVars(t *testing.T) {
	data := `<body>
      		<h2 id="foo">a header</h2>
     		<h2 id="bar">another header</h2>
   		<p>Some text <b>in bold</b></p>
    	</body>`
	doc, err := html.Parse(strings.NewReader(data))
	if err != nil {
		t.Fail()
	}
	css := AddOnCSS + `
:root {
	--emph: red;
	--h: 10px;
}

b {
	color: var(--emph);
}
	`

	_, rv, err := FetchNodeRules(doc, css)
	if err != nil {
		t.Fail()
	}

	if len(rv) != 2 || rv["--emph"] != "red" || rv["--h"] != "10px" {
		t.Fail()
	}

	var b *html.Node
	var f func(n *html.Node)
	f = func(n *html.Node) {
		if n.Data == "b" {
			b = n
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			f(c)
		}
	}
	f(doc)

	nm, err := FetchNodeMap(doc, css)
	if err != nil {
		t.Fail()
	}
	d := nm[b]
	t.Logf("d=%+v", d)

	var rootTree *mockDom
	htmlNode := doc.FirstChild
	if htmlNode != nil {
		rootTree = &mockDom{style: nm[htmlNode]}
		rootTree.style.DomTree = rootTree
	}
	bTree := &mockDom{parent: rootTree, style: d}
	bTree.style.DomTree = bTree

	if got := bTree.style.Css("color"); got != "rgb(255 0 0)" {
		t.Fatalf("expected rgb(255 0 0), got %q", got)
	}
}
func TestExpandFontShorthand(t *testing.T) {
	tests := []struct {
		val      string
		expected map[string]string
	}{
		{
			"12px sans-serif",
			map[string]string{
				"font-size":   "12px",
				"font-family": "sans-serif",
			},
		},
		{
			"italic bold 14px/1.5 Arial, sans-serif",
			map[string]string{
				"font-style":  "italic",
				"font-weight": "bold",
				"font-size":   "14px",
				"line-height": "1.5",
				"font-family": "Arial, sans-serif",
			},
		},
		{
			"small-caps 500 1rem serif",
			map[string]string{
				"font-variant": "small-caps",
				"font-weight":  "500",
				"font-size":    "1rem",
				"font-family":  "serif",
			},
		},
	}

	for _, tc := range tests {
		d := Declaration{Prop: "font", Val: tc.val}
		decls := expandFontShorthand(d)
		got := make(map[string]string)
		for _, decl := range decls {
			got[decl.Prop] = decl.Val
		}

		if len(got) != len(tc.expected) {
			t.Errorf("%v: expected %d decls, got %d", tc.val, len(tc.expected), len(got))
		}
		for k, v := range tc.expected {
			if got[k] != v {
				t.Errorf("%v: expected %s=%s, got %s", tc.val, k, v, got[k])
			}
		}
	}
}

func TestExpandBorderShorthand(t *testing.T) {
	tests := []struct {
		val      string
		expected map[string]string
	}{
		{
			"1px solid red",
			map[string]string{
				"border-top-width":    "1px",
				"border-top-style":    "solid",
				"border-top-color":    "red",
				"border-right-width":  "1px",
				"border-right-style":  "solid",
				"border-right-color":  "red",
				"border-bottom-width": "1px",
				"border-bottom-style": "solid",
				"border-bottom-color": "red",
				"border-left-width":   "1px",
				"border-left-style":   "solid",
				"border-left-color":   "red",
			},
		},
		{
			"solid",
			map[string]string{
				"border-top-style":    "solid",
				"border-right-style":  "solid",
				"border-bottom-style": "solid",
				"border-left-style":   "solid",
			},
		},
	}

	for _, tc := range tests {
		d := Declaration{Prop: "border", Val: tc.val}
		decls := expandBorderShorthand(d)
		got := make(map[string]string)
		for _, decl := range decls {
			got[decl.Prop] = decl.Val
		}

		if len(got) != len(tc.expected) {
			t.Errorf("%v: expected %d decls, got %d", tc.val, len(tc.expected), len(got))
		}
		for k, v := range tc.expected {
			if got[k] != v {
				t.Errorf("%v: expected %s=%s, got %s", tc.val, k, v, got[k])
			}
		}
	}
}

func TestPhase3Properties(t *testing.T) {
	cs := Map{}
	cs.SetCss("z-index", "10")
	cs.SetCss("white-space", "nowrap")
	cs.SetCss("visibility", "hidden")
	cs.SetCss("overflow", "scroll")
	cs.SetCss("box-shadow", "10px 10px 5px grey")
	cs.SetCss("border-radius", "5px")

	if got, _ := cs.ZIndex(); got != 10 {
		t.Errorf("ZIndex: got %v, want 10", got)
	}
	if got := cs.WhiteSpace(); got != "nowrap" {
		t.Errorf("WhiteSpace: got %v, want nowrap", got)
	}
	if got := cs.Visibility(); got != "hidden" {
		t.Errorf("Visibility: got %v, want hidden", got)
	}
	if got := cs.Overflow(); got != "scroll" {
		t.Errorf("Overflow: got %v, want scroll", got)
	}
	if got := cs.BoxShadow(); got != "10px 10px 5px grey" {
		t.Errorf("BoxShadow: got %v, want '10px 10px 5px grey'", got)
	}
	if tl, tr, br, bl := cs.BorderRadius(); tl != 5 || tr != 5 || br != 5 || bl != 5 {
		t.Errorf("BorderRadius: got %v %v %v %v, want 5 5 5 5", tl, tr, br, bl)
	}

	// Test defaults
	cs2 := Map{Declarations: make(map[string]Declaration)}
	if got, _ := cs2.ZIndex(); got != 0 {
		t.Errorf("ZIndex default: got %v, want 0", got)
	}
	if got := cs2.WhiteSpace(); got != "normal" {
		t.Errorf("WhiteSpace default: got %v, want normal", got)
	}
	if got := cs2.Visibility(); got != "visible" {
		t.Errorf("Visibility default: got %v, want visible", got)
	}
	if got := cs2.Overflow(); got != "visible" {
		t.Errorf("Overflow default: got %v, want visible", got)
	}
}

func TestCalc(t *testing.T) {
	cs := &Map{}
	tests := []struct {
		input    string
		expected float64
	}{
		{"calc(10px + 20px)", 30},
		{"calc(100px - 50px)", 50},
		{"calc(10px * 2)", 20},
		{"calc(100px / 4)", 25},
		{"calc(10px + 2 * 5px)", 20},
		{"calc((10px + 2px) * 5)", 60},
		{"calc(1in)", 96},
		{"calc(1cm)", 96 / 2.54},
		{"calc(min(10px, 20px))", 10},
		{"calc(max(10px, 20px))", 20},
		{"calc(clamp(10px, 5px, 20px))", 10},
		{"calc(clamp(10px, 15px, 20px))", 15},
		{"calc(clamp(10px, 25px, 20px))", 20},
		{"calc(sign(10px) * 5px)", 5},
		{"calc(abs(-10px))", 10},
	}

	for _, tc := range tests {
		f, _, err := calc(cs, tc.input)
		if err != nil {
			t.Errorf("%s: %v", tc.input, err)
			continue
		}
		if math.Abs(f-tc.expected) > 0.001 {
			t.Errorf("%s: expected %v, got %v", tc.input, tc.expected, f)
		}
	}
}

type mockDom struct {
	parent *mockDom
	style  Map
}

func (m *mockDom) Rect() image.Rectangle { return image.ZR }
func (m *mockDom) Parent() (DomTree, bool) {
	if m.parent == nil {
		return nil, false
	}
	return m.parent, true
}
func (m *mockDom) Root() DomTree {
	curr := m
	for curr.parent != nil {
		curr = curr.parent
	}
	return curr
}
func (m *mockDom) Style() Map                             { return m.style }
func (m *mockDom) BorderRadius() (tl, tr, br, bl float64) { return 0, 0, 0, 0 }

func TestVar(t *testing.T) {
	rootDom := &mockDom{
		style: Map{
			Declarations: map[string]Declaration{
				"--main-bg": {Prop: "--main-bg", Val: "red"},
				"--padding": {Prop: "--padding", Val: "10px"},
			},
		},
	}
	rootDom.style.DomTree = rootDom

	childDom := &mockDom{
		parent: rootDom,
		style: Map{
			Declarations: map[string]Declaration{
				"--local": {Prop: "--local", Val: "blue"},
				"color":   {Prop: "color", Val: "var(--main-bg)"},
				"padding": {Prop: "padding", Val: "var(--padding, 5px)"},
			},
		},
	}
	childDom.style.DomTree = childDom

	if got := childDom.style.Css("color"); got != "rgb(255 0 0)" {
		t.Errorf("color: got %v, want rgb(255 0 0)", got)
	}
	if got := childDom.style.Css("padding"); got != "10px" {
		t.Errorf("padding: got %v, want 10px", got)
	}
	if got := childDom.style.Css("--main-bg"); got != "red" {
		t.Errorf("--main-bg: got %v, want red", got)
	}
}

func TestMapLengthCalcVar(t *testing.T) {
	m := Map{Declarations: map[string]Declaration{
		"--gap":      {Prop: "--gap", Val: "10px"},
		"margin-top": {Prop: "margin-top", Val: "calc(var(--gap) + 2px)"},
	}}
	f, unit, err := m.Length("margin-top")
	if err != nil {
		t.Fatalf("Length: %v", err)
	}
	if f != 12 || unit != "px" {
		t.Fatalf("Length: got %v%s, want 12px", f, unit)
	}
}
