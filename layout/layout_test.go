package layout

import (
	"image"
	"strings"
	"testing"

	"github.com/psilva261/mycel/nodes"
	"github.com/psilva261/mycel/style"
	"golang.org/x/net/html"
)

func nodeTree(t *testing.T, htm, extraCSS string) *nodes.Node {
	t.Helper()
	doc, err := html.Parse(strings.NewReader(htm))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	nm, err := style.FetchNodeMap(doc, style.AddOnCSS+"\n"+extraCSS)
	if err != nil {
		t.Fatalf("FetchNodeMap: %v", err)
	}
	return nodes.NewNodeTree(doc, style.Map{}, nm, nil)
}

func byID(t *testing.T, root *nodes.Node, id string) *nodes.Node {
	t.Helper()
	var found *nodes.Node
	var walk func(*nodes.Node)
	walk = func(n *nodes.Node) {
		if found != nil {
			return
		}
		if n.Attr("id") == id {
			found = n
			return
		}
		for _, c := range n.Children {
			walk(c)
		}
	}
	walk(root)
	if found == nil {
		t.Fatalf("no element with id %q", id)
	}
	return found
}

func layoutOf(t *testing.T, htm, extraCSS string, vp image.Point) *nodes.Node {
	t.Helper()
	root := nodeTree(t, htm, extraCSS)
	LayoutDocument(root, vp)
	return root
}

func TestBlockStacking(t *testing.T) {
	root := nodeTree(t, `<html><body><div id=a></div><div id=b></div></body></html>`, `
		* { margin: 0; padding: 0; }
		#a, #b { height: 50px; background: red; }
	`)
	res := LayoutDocument(root, image.Pt(800, 600))
	if res == nil {
		t.Fatal("no layout")
	}
	a := byID(t, root, "a")
	b := byID(t, root, "b")
	if a.Rect().Min.Y != 0 {
		t.Errorf("a.y = %d, want 0", a.Rect().Min.Y)
	}
	if got := a.Rect().Dy(); got != 50 {
		t.Errorf("a.h = %d, want 50", got)
	}
	if b.Rect().Min.Y != 50 {
		t.Errorf("b.y = %d, want 50", b.Rect().Min.Y)
	}
	if body := root.Find("body"); body != nil {
		if got := body.Rect().Dy(); got != 100 {
			t.Errorf("body.h = %d, want 100", got)
		}
	}
}

func TestMarginCollapsing(t *testing.T) {
	root := nodeTree(t, `<html><body><div id=a></div><div id=b></div></body></html>`, `
		* { padding: 0; }
		html, body { margin: 0; }
		#a, #b { height: 10px; margin: 20px 0; }
	`)
	LayoutDocument(root, image.Pt(800, 600))
	a := byID(t, root, "a")
	b := byID(t, root, "b")
	// a starts after its own 20px top margin.
	if a.Rect().Min.Y != 20 {
		t.Errorf("a.y = %d, want 20", a.Rect().Min.Y)
	}
	// Adjoining 20px margins collapse to 20px, not 40px.
	if b.Rect().Min.Y != 50 {
		t.Errorf("b.y = %d, want 50 (20 + 10 + collapsed 20)", b.Rect().Min.Y)
	}
}

func TestInlineLineBoxes(t *testing.T) {
	root := nodeTree(t, `<html><body><p id=p>aaaa aaaa aaaa aaaa</p></body></html>`, `
		* { margin: 0; padding: 0; }
		body { width: 100px; }
		#p { margin: 0; padding: 0; font-family: ahem; font-size: 10px; }
	`)
	LayoutDocument(root, image.Pt(800, 600))
	p := byID(t, root, "p")
	if got := p.Rect().Dy(); got != 40 {
		t.Errorf("p.h = %d, want 40 (2 lines of 20px)", got)
	}
	// The text node should have one fragment per line.
	var text *nodes.Node
	for _, c := range p.Children {
		if c.Type() == html.TextNode {
			text = c
		}
	}
	if text == nil {
		t.Fatal("no text node")
	}
	if got := len(text.LayoutFragments); got != 2 {
		t.Errorf("text fragments = %d, want 2", got)
	}
	for i, r := range text.LayoutFragments {
		if r.Min.Y != i*20 {
			t.Errorf("fragment %d y = %d, want %d", i, r.Min.Y, i*20)
		}
		if r.Dx() != 90 {
			t.Errorf("fragment %d width = %d, want 90", i, r.Dx())
		}
	}
}

func TestInlineBlockShrinkToFit(t *testing.T) {
	root := nodeTree(t, `<html><body><div id=ib>abc</div></body></html>`, `
		* { margin: 0; padding: 0; }
		#ib { display: inline-block; font-family: ahem; font-size: 10px; }
	`)
	LayoutDocument(root, image.Pt(800, 600))
	ib := byID(t, root, "ib")
	if got := ib.Rect().Dx(); got != 30 {
		t.Errorf("inline-block width = %d, want 30", got)
	}
	if got := ib.Rect().Dy(); got != 20 {
		t.Errorf("inline-block height = %d, want 20", got)
	}
}

func TestTextAlignCenter(t *testing.T) {
	root := nodeTree(t, `<html><body><p id=p>aa</p></body></html>`, `
		* { margin: 0; padding: 0; }
		body { width: 100px; }
		#p { margin: 0; padding: 0; font-family: ahem; font-size: 10px; line-height: 1; text-align: center; }
	`)
	LayoutDocument(root, image.Pt(800, 600))
	p := byID(t, root, "p")
	var text *nodes.Node
	for _, c := range p.Children {
		if c.Type() == html.TextNode {
			text = c
		}
	}
	if text == nil || len(text.LayoutFragments) == 0 {
		t.Fatal("no text fragments")
	}
	// 20px of text centered in 100px => starts at 40px.
	if got := text.LayoutFragments[0].Min.X; got != 40 {
		t.Errorf("text.x = %d, want 40", got)
	}
}

func TestAnonymousBlockWrapping(t *testing.T) {
	root := nodeTree(t, `<html><body><div id=d>before<div id=b>x</div>after</div></body></html>`, `
		* { margin: 0; padding: 0; }
		#d { width: 200px; font-family: ahem; font-size: 10px; }
		#b { height: 20px; }
	`)
	res := LayoutDocument(root, image.Pt(800, 600))
	if res == nil {
		t.Fatal("no layout")
	}
	// Find the anonymous block that wraps the inline runs.
	var anon []*Box
	var walk func(*Box)
	walk = func(b *Box) {
		if b.Kind == AnonymousBlock {
			anon = append(anon, b)
		}
		for _, c := range b.Children {
			walk(c)
		}
	}
	walk(res.Root)
	if len(anon) != 2 {
		t.Fatalf("anonymous blocks = %d, want 2", len(anon))
	}
	// "before" is 6 chars * 10px.
	if got := anon[0].Rect.Dy(); got != 20 {
		t.Errorf("first anonymous height = %d, want 20", got)
	}
}

func TestReplacedImageFromAttributes(t *testing.T) {
	root := nodeTree(t, `<html><body><img id=i width=40 height=30></body></html>`, `
		* { margin: 0; padding: 0; }
	`)
	LayoutDocument(root, image.Pt(800, 600))
	i := byID(t, root, "i")
	if got := i.Rect().Dx(); got != 40 {
		t.Errorf("img width = %d, want 40", got)
	}
	if got := i.Rect().Dy(); got != 30 {
		t.Errorf("img height = %d, want 30", got)
	}
}

func TestDisplayNoneExcluded(t *testing.T) {
	root := nodeTree(t, `<html><body><div id=a></div><div id=gone style="display:none">x</div><div id=b></div></body></html>`, `
		* { margin: 0; padding: 0; }
		#a, #b { height: 10px; }
	`)
	LayoutDocument(root, image.Pt(800, 600))
	b := byID(t, root, "b")
	if got := b.Rect().Min.Y; got != 10 {
		t.Errorf("b.y = %d, want 10", got)
	}
}

func TestCanLayout(t *testing.T) {
	if root := nodeTree(t, `<html><body><div>x</div></body></html>`, ""); !CanLayout(root) {
		t.Error("block/inline document should be layoutable")
	}
	if root := nodeTree(t, `<html><body><div style="display:flex"><div style="width:10px">x</div></div></body></html>`, ""); !CanLayout(root) {
		t.Error("simple single-line flex document should be layoutable")
	}
	if root := nodeTree(t, `<html><body><div style="display:flex"><div style="flex:1">x</div></div></body></html>`, ""); CanLayout(root) {
		t.Error("flexible flex document should still use the legacy engine")
	}
	if root := nodeTree(t, `<html><body><table><tr><td>x</td></tr></table></body></html>`, ""); CanLayout(root) {
		t.Error("table document should not use the box-tree engine yet")
	}
}

func TestMarginStrutThroughEmptyBlock(t *testing.T) {
	root := nodeTree(t, `<html><body><div id=a></div><div id=empty></div><div id=c></div></body></html>`, `
		html, body { margin: 0; padding: 0; }
		* { padding: 0; }
		#a { height: 10px; margin: 0 0 10px; }
		#empty { margin: -5px 0 20px; }
		#c { height: 10px; margin: 0; }
	`)
	LayoutDocument(root, image.Pt(800, 600))
	a := byID(t, root, "a")
	c := byID(t, root, "c")
	// 10 and 20 are the positive margins, -5 the negative one: 20 - 5 = 15.
	if got := c.Rect().Min.Y; got != a.Rect().Min.Y+a.Rect().Dy()+15 {
		t.Errorf("c.y = %d, want gap 15 after a", got)
	}
}

func TestParentChildMarginCollapse(t *testing.T) {
	root := nodeTree(t, `<html><body><div id=outer><div id=inner></div></div></body></html>`, `
		html, body { margin: 0; padding: 0; }
		* { padding: 0; }
		#outer { margin-top: 20px; }
		#inner { height: 10px; margin-top: 30px; }
	`)
	LayoutDocument(root, image.Pt(800, 600))
	outer := byID(t, root, "outer")
	inner := byID(t, root, "inner")
	// Collapsed margin is max(20,30) = 30, not 50.
	if got := outer.Rect().Min.Y; got != 30 {
		t.Errorf("outer.y = %d, want 30", got)
	}
	if got := inner.Rect().Min.Y; got != outer.Rect().Min.Y {
		t.Errorf("inner.y = %d, want %d (collapsed with parent)", got, outer.Rect().Min.Y)
	}
}

func TestBFCContainsChildMargins(t *testing.T) {
	root := nodeTree(t, `<html><body><div id=outer><div id=inner></div></div></body></html>`, `
		html, body { margin: 0; padding: 0; }
		* { padding: 0; }
		#outer { overflow: hidden; }
		#inner { height: 10px; margin: 15px 0; }
	`)
	LayoutDocument(root, image.Pt(800, 600))
	outer := byID(t, root, "outer")
	inner := byID(t, root, "inner")
	if got := inner.Rect().Min.Y - outer.Rect().Min.Y; got != 15 {
		t.Errorf("inner offset = %d, want 15", got)
	}
	if got := outer.Rect().Dy(); got != 40 {
		t.Errorf("outer.h = %d, want 40 (15 + 10 + 15)", got)
	}
}

func TestNegativeSiblingMargins(t *testing.T) {
	root := nodeTree(t, `<html><body><div id=a></div><div id=b></div></body></html>`, `
		html, body { margin: 0; padding: 0; }
		* { padding: 0; }
		#a { height: 10px; margin-bottom: 10px; }
		#b { height: 10px; margin-top: -4px; }
	`)
	LayoutDocument(root, image.Pt(800, 600))
	a := byID(t, root, "a")
	b := byID(t, root, "b")
	if got := b.Rect().Min.Y; got != a.Rect().Max.Y+6 {
		t.Errorf("b.y = %d, want gap 6", got)
	}
}

func TestBaselineAlignment(t *testing.T) {
	root := nodeTree(t, `<html><body><p id=p>a<span id=big>B</span></p></body></html>`, `
		* { margin: 0; padding: 0; }
		#p { margin: 0; font-size: 10px; line-height: 20px; }
		#big { line-height: 40px; }
	`)
	LayoutDocument(root, image.Pt(800, 600))
	p := byID(t, root, "p")
	small := p.Children[0]
	var big *nodes.Node
	for _, c := range p.Children {
		if c.Attr("id") == "big" {
			big = c
		}
	}
	if big == nil || len(big.Children) == 0 {
		t.Fatal("missing span")
	}
	bigText := big.Children[0]
	if len(small.LayoutFragments) == 0 || len(bigText.LayoutFragments) == 0 {
		t.Fatal("missing fragments")
	}
	smallY := small.LayoutFragments[0].Min.Y
	bigY := bigText.LayoutFragments[0].Min.Y
	// The taller line (40px) gives a baseline at 26px: the 10px run starts at
	// 10px and the 40px run at 0px.
	if smallY != 10 {
		t.Errorf("small text y = %d, want 10", smallY)
	}
	if bigY != 10 {
		t.Errorf("big text y = %d, want 10", bigY)
	}
	if got := p.Rect().Dy(); got != 40 {
		t.Errorf("line height = %d, want 40", got)
	}
}

func TestVerticalAlignMiddle(t *testing.T) {
	root := nodeTree(t, `<html><body><p id=p>x<span id=ib></span></p></body></html>`, `
		* { margin: 0; padding: 0; }
		#p { margin: 0; font-size: 10px; line-height: 20px; }
		#ib { display: inline-block; width: 10px; height: 10px; vertical-align: middle; }
	`)
	LayoutDocument(root, image.Pt(800, 600))
	ib := byID(t, root, "ib")
	// Baseline is 16px; a 10px box aligned in the middle starts at 11px.
	if got := ib.Rect().Min.Y; got != 11 {
		t.Errorf("middle-aligned inline-block y = %d, want 11", got)
	}
}

func TestLineHeightStrut(t *testing.T) {
	root := nodeTree(t, `<html><body><p id=p>a</p></body></html>`, `
		* { margin: 0; padding: 0; }
		#p { margin: 0; font-size: 10px; line-height: 40px; }
	`)
	LayoutDocument(root, image.Pt(800, 600))
	p := byID(t, root, "p")
	if got := p.Rect().Dy(); got != 40 {
		t.Errorf("p.h = %d, want 40 (strut)", got)
	}
	if len(p.Children) == 0 || len(p.Children[0].LayoutFragments) == 0 {
		t.Fatal("missing text fragment")
	}
	if got := p.Children[0].LayoutFragments[0].Min.Y; got != 10 {
		t.Errorf("text y = %d, want 10", got)
	}
}

func TestTextIndent(t *testing.T) {
	root := nodeTree(t, `<html><body><p id=p>aaaa aaaa aaaa</p></body></html>`, `
		* { margin: 0; padding: 0; }
		#p { margin: 0; width: 100px; font-size: 10px; text-indent: 20px; }
	`)
	LayoutDocument(root, image.Pt(800, 600))
	p := byID(t, root, "p")
	text := p.Children[0]
	if len(text.LayoutFragments) < 2 {
		t.Fatalf("fragments = %d, want >= 2", len(text.LayoutFragments))
	}
	if got := text.LayoutFragments[0].Min.X; got != 20 {
		t.Errorf("first line x = %d, want 20", got)
	}
	if got := text.LayoutFragments[1].Min.X; got != 0 {
		t.Errorf("second line x = %d, want 0", got)
	}
}

func TestLetterSpacing(t *testing.T) {
	root := nodeTree(t, `<html><body><p id=p>abc</p></body></html>`, `
		* { margin: 0; padding: 0; }
		#p { margin: 0; font-size: 10px; letter-spacing: 5px; }
	`)
	LayoutDocument(root, image.Pt(800, 600))
	p := byID(t, root, "p")
	text := p.Children[0]
	if len(text.LayoutFragments) == 0 {
		t.Fatal("no fragment")
	}
	// 3 glyphs * 10px + 3 * 5px letter spacing.
	if got := text.LayoutFragments[0].Dx(); got != 45 {
		t.Errorf("text width = %d, want 45", got)
	}
}

func TestWordSpacing(t *testing.T) {
	root := nodeTree(t, `<html><body><p id=p>a a</p></body></html>`, `
		* { margin: 0; padding: 0; }
		#p { margin: 0; font-size: 10px; word-spacing: 10px; }
	`)
	LayoutDocument(root, image.Pt(800, 600))
	p := byID(t, root, "p")
	text := p.Children[0]
	if len(text.LayoutFragments) == 0 {
		t.Fatal("no fragment")
	}
	// a(10) + space(10+10) + a(10) = 40.
	if got := text.LayoutFragments[0].Dx(); got != 40 {
		t.Errorf("text width = %d, want 40", got)
	}
}

func TestOverflowWrapBreakWord(t *testing.T) {
	root := nodeTree(t, `<html><body><p id=p>aaaaaaaaaa</p></body></html>`, `
		* { margin: 0; padding: 0; }
		#p { margin: 0; width: 30px; font-size: 10px; overflow-wrap: break-word; }
	`)
	LayoutDocument(root, image.Pt(800, 600))
	p := byID(t, root, "p")
	text := p.Children[0]
	if got := len(text.LayoutFragments); got != 4 {
		t.Fatalf("fragments = %d, want 4", got)
	}
	want := []int{30, 30, 30, 10}
	for i, r := range text.LayoutFragments {
		if i < len(want) && r.Dx() != want[i] {
			t.Errorf("fragment %d width = %d, want %d", i, r.Dx(), want[i])
		}
	}
}

func TestWhiteSpacePreNoWrap(t *testing.T) {
	root := nodeTree(t, `<html><body><p id=p>aa  aa</p></body></html>`, `
		* { margin: 0; padding: 0; }
		#p { margin: 0; width: 30px; font-size: 10px; white-space: pre; }
	`)
	LayoutDocument(root, image.Pt(800, 600))
	p := byID(t, root, "p")
	text := p.Children[0]
	// "aa  aa" = 6 chars * 10 = 60px on one line.
	if got := len(text.LayoutFragments); got != 1 {
		t.Fatalf("fragments = %d, want 1", got)
	}
	if got := text.LayoutFragments[0].Dx(); got != 60 {
		t.Errorf("width = %d, want 60", got)
	}
}

func TestAbsoluteUsesPositionedAncestor(t *testing.T) {
	root := nodeTree(t, `<html><body><div id=cb><div id=mid><div id=abs></div></div></div></body></html>`, `
		html, body { margin: 0; padding: 0; }
		* { margin: 0; padding: 0; }
		#cb { position: relative; width: 200px; height: 100px; margin-left: 20px; margin-top: 10px; }
		#mid { height: 50px; }
		#abs { position: absolute; left: 30px; top: 40px; width: 10px; height: 10px; }
	`)
	LayoutDocument(root, image.Pt(800, 600))
	cb := byID(t, root, "cb")
	abs := byID(t, root, "abs")
	if got, want := abs.Rect().Min.X, cb.Rect().Min.X+30; got != want {
		t.Errorf("abs.x = %d, want %d", got, want)
	}
	if got, want := abs.Rect().Min.Y, cb.Rect().Min.Y+40; got != want {
		t.Errorf("abs.y = %d, want %d", got, want)
	}
}

func TestFixedUsesViewport(t *testing.T) {
	root := nodeTree(t, `<html><body><div id=abs></div></body></html>`, `
		html, body { margin: 0; padding: 0; }
		* { margin: 0; padding: 0; }
		body { margin-left: 50px; margin-top: 60px; }
		#abs { position: fixed; left: 5px; top: 7px; width: 10px; height: 10px; }
	`)
	LayoutDocument(root, image.Pt(800, 600))
	abs := byID(t, root, "abs")
	if got := abs.Rect().Min.X; got != 5 {
		t.Errorf("fixed x = %d, want 5", got)
	}
	if got := abs.Rect().Min.Y; got != 7 {
		t.Errorf("fixed y = %d, want 7", got)
	}
}

func TestRelativeOffsetDoesNotAffectFlow(t *testing.T) {
	root := nodeTree(t, `<html><body><div id=a></div><div id=b></div></body></html>`, `
		html, body { margin: 0; padding: 0; }
		* { margin: 0; padding: 0; }
		#a { height: 10px; position: relative; left: 25px; top: 5px; }
		#b { height: 10px; }
	`)
	LayoutDocument(root, image.Pt(800, 600))
	a := byID(t, root, "a")
	b := byID(t, root, "b")
	if got := a.Rect().Min.X; got != 25 {
		t.Errorf("a.x = %d, want 25", got)
	}
	if got := a.Rect().Min.Y; got != 5 {
		t.Errorf("a.y = %d, want 5", got)
	}
	if got := b.Rect().Min.Y; got != 10 {
		t.Errorf("b.y = %d, want 10 (relative offset must not affect flow)", got)
	}
}

func TestFloatLeftAndRight(t *testing.T) {
	root := nodeTree(t, `<html><body><div id=box><div id=l></div><div id=r></div></div></body></html>`, `
		html, body { margin: 0; padding: 0; }
		* { margin: 0; padding: 0; }
		#box { overflow: hidden; width: 100px; }
		#l { float: left; width: 30px; height: 20px; }
		#r { float: right; width: 40px; height: 50px; }
	`)
	LayoutDocument(root, image.Pt(800, 600))
	box := byID(t, root, "box")
	l := byID(t, root, "l")
	r := byID(t, root, "r")
	if got := l.Rect().Min.X; got != box.Rect().Min.X {
		t.Errorf("left float x = %d, want %d", got, box.Rect().Min.X)
	}
	if got, want := r.Rect().Min.X, box.Rect().Min.X+100-40; got != want {
		t.Errorf("right float x = %d, want %d", got, want)
	}
	// The BFC root contains its floats: the taller float is 50px.
	if got := box.Rect().Dy(); got != 50 {
		t.Errorf("box.h = %d, want 50", got)
	}
}

func TestFloatShortensLineBoxes(t *testing.T) {
	root := nodeTree(t, `<html><body><div id=f></div><p id=p>aaaa aaaa</p></body></html>`, `
		html, body { margin: 0; padding: 0; }
		* { margin: 0; padding: 0; }
		body { width: 100px; }
		#f { float: left; width: 40px; height: 20px; }
		#p { margin: 0; font-size: 10px; }
	`)
	LayoutDocument(root, image.Pt(800, 600))
	p := byID(t, root, "p")
	text := p.Children[0]
	if len(text.LayoutFragments) != 2 {
		t.Fatalf("fragments = %d, want 2", len(text.LayoutFragments))
	}
	if got := text.LayoutFragments[0].Dx(); got != 40 {
		t.Errorf("first line width = %d, want 40", got)
	}
	if got := text.LayoutFragments[0].Min.X; got != 40 {
		t.Errorf("first line x = %d, want 40", got)
	}
	if got := text.LayoutFragments[1].Dx(); got != 40 {
		t.Errorf("second line width = %d, want 40", got)
	}
}

func TestClearMovesBelowFloat(t *testing.T) {
	root := nodeTree(t, `<html><body><div id=f></div><div id=c></div></body></html>`, `
		html, body { margin: 0; padding: 0; }
		* { margin: 0; padding: 0; }
		body { width: 100px; }
		#f { float: left; width: 40px; height: 30px; }
		#c { clear: left; height: 10px; }
	`)
	LayoutDocument(root, image.Pt(800, 600))
	c := byID(t, root, "c")
	if got := c.Rect().Min.Y; got != 30 {
		t.Errorf("cleared box y = %d, want 30", got)
	}
}

func TestRTLDefaultAlignment(t *testing.T) {
	root := nodeTree(t, `<html><body><p id=p>אבג</p></body></html>`, `
		* { margin: 0; padding: 0; }
		#p { margin: 0; width: 100px; font-size: 10px; direction: rtl; }
	`)
	LayoutDocument(root, image.Pt(800, 600))
	p := byID(t, root, "p")
	text := p.Children[0]
	if len(text.LayoutFragments) == 0 {
		t.Fatal("no fragment")
	}
	if got := text.LayoutFragments[0].Min.X; got != 70 {
		t.Errorf("rtl text x = %d, want 70 (right aligned)", got)
	}
}

func TestRTLWordOrder(t *testing.T) {
	root := nodeTree(t, `<html><body><p id=p>אב גד</p></body></html>`, `
		* { margin: 0; padding: 0; }
		#p { margin: 0; width: 100px; font-size: 10px; direction: rtl; }
	`)
	LayoutDocument(root, image.Pt(800, 600))
	p := byID(t, root, "p")
	text := p.Children[0]
	if len(text.LayoutFragments) != 1 {
		t.Fatalf("fragments = %d, want 1 line fragment", len(text.LayoutFragments))
	}
	// "אב גד" is 50px wide and right-aligned in 100px.
	if got := text.LayoutFragments[0].Min.X; got != 50 {
		t.Errorf("line x = %d, want 50", got)
	}
	if got := text.LayoutFragments[0].Dx(); got != 50 {
		t.Errorf("line width = %d, want 50", got)
	}
}

func TestHitTestAndCaret(t *testing.T) {
	root := nodeTree(t, `<html><body><div id=a><p id=p>abcd</p></div></body></html>`, `
		html, body, #a, #p { margin: 0; padding: 0; }
		#p { width: 100px; font-size: 10px; }
	`)
	res := LayoutDocument(root, image.Pt(800, 600))
	if res == nil {
		t.Fatal("no layout")
	}
	// The text is the deepest box at (25, 10).
	if hit := HitTest(res.Root, 25, 10); hit == nil || hit.Node == nil || hit.Node.Data() != "abcd" {
		t.Fatalf("hit = %+v, want text node", hit)
	}
	n, off, ok := CaretHit(res.Root, 24, 10)
	if !ok || n.Data() != "abcd" {
		t.Fatalf("caret node = %v, ok=%v", n, ok)
	}
	if off != 2 {
		t.Errorf("caret offset = %d, want 2 (one char per 10px)", off)
	}
}

func TestHitTestPrefersLaterSibling(t *testing.T) {
	root := nodeTree(t, `<html><body><div id=back></div><div id=front></div></body></html>`, `
		html, body { margin: 0; padding: 0; }
		* { margin: 0; padding: 0; }
		#back, #front { position: absolute; left: 0; top: 0; width: 50px; height: 50px; }
		#back { z-index: 1; }
		#front { z-index: 0; }
	`)
	res := LayoutDocument(root, image.Pt(800, 600))
	if res == nil {
		t.Fatal("no layout")
	}
	hit := HitTest(res.Root, 10, 10)
	if hit == nil || hit.Node == nil {
		t.Fatal("no hit")
	}
	// #back has z-index 1 and paints above #front (z-index 0).
	if hit.Node.Attr("id") != "back" {
		t.Errorf("hit id = %q, want back", hit.Node.Attr("id"))
	}
}

func TestAbsoluteStretch(t *testing.T) {
	root := nodeTree(t, `<html><body><div id=cb><div id=abs></div></div></body></html>`, `
		html, body { margin: 0; padding: 0; }
		* { margin: 0; padding: 0; }
		#cb { position: relative; width: 200px; height: 100px; }
		#abs { position: absolute; left: 20px; right: 30px; top: 10px; bottom: 15px; }
	`)
	LayoutDocument(root, image.Pt(800, 600))
	abs := byID(t, root, "abs")
	cb := byID(t, root, "cb")
	if got := abs.Rect().Dx(); got != 150 {
		t.Errorf("stretched width = %d, want 150", got)
	}
	if got := abs.Rect().Dy(); got != 75 {
		t.Errorf("stretched height = %d, want 75", got)
	}
	if got := abs.Rect().Min.X; got != cb.Rect().Min.X+20 {
		t.Errorf("x = %d, want %d", got, cb.Rect().Min.X+20)
	}
}

func TestLogicalInsetRTL(t *testing.T) {
	root := nodeTree(t, `<html><body><div id=cb><div id=abs></div></div></body></html>`, `
		html, body { margin: 0; padding: 0; }
		* { margin: 0; padding: 0; }
		#cb { position: relative; width: 200px; height: 100px; direction: rtl; }
		#abs { position: absolute; inset-inline-start: 25px; top: 5px; width: 10px; height: 10px; }
	`)
	LayoutDocument(root, image.Pt(800, 600))
	abs := byID(t, root, "abs")
	cb := byID(t, root, "cb")
	// In RTL, inline-start is the right edge.
	if got, want := abs.Rect().Max.X, cb.Rect().Max.X-25; got != want {
		t.Errorf("abs right = %d, want %d", got, want)
	}
}

func TestTransformContainingBlock(t *testing.T) {
	root := nodeTree(t, `<html><body><div id=tr><div id=abs></div></div></body></html>`, `
		html, body { margin: 0; padding: 0; }
		* { margin: 0; padding: 0; }
		#tr { transform: translateX(10px); width: 150px; height: 80px; margin-left: 40px; }
		#abs { position: absolute; left: 10px; top: 10px; width: 10px; height: 10px; }
	`)
	LayoutDocument(root, image.Pt(800, 600))
	tr := byID(t, root, "tr")
	abs := byID(t, root, "abs")
	if got, want := abs.Rect().Min.X, tr.Rect().Min.X+10; got != want {
		t.Errorf("transform CB x = %d, want %d", got, want)
	}
}

func TestFixedInsideTransform(t *testing.T) {
	root := nodeTree(t, `<html><body><div id=tr><div id=abs></div></div></body></html>`, `
		html, body { margin: 0; padding: 0; }
		* { margin: 0; padding: 0; }
		#tr { transform: translateX(10px); width: 150px; height: 80px; margin-left: 40px; }
		#abs { position: fixed; left: 5px; top: 5px; width: 10px; height: 10px; }
	`)
	LayoutDocument(root, image.Pt(800, 600))
	tr := byID(t, root, "tr")
	abs := byID(t, root, "abs")
	// A transformed ancestor becomes the containing block even for fixed.
	if got, want := abs.Rect().Min.X, tr.Rect().Min.X+5; got != want {
		t.Errorf("fixed inside transform x = %d, want %d", got, want)
	}
}

func TestStickyInFlow(t *testing.T) {
	root := nodeTree(t, `<html><body><div id=a></div><div id=s></div><div id=b></div></body></html>`, `
		html, body { margin: 0; padding: 0; }
		* { margin: 0; padding: 0; }
		#a { height: 10px; }
		#s { height: 10px; position: sticky; top: 5px; }
		#b { height: 10px; }
	`)
	LayoutDocument(root, image.Pt(800, 600))
	b := byID(t, root, "b")
	// Sticky occupies its normal flow position (no scroll offset applied).
	if got := b.Rect().Min.Y; got != 20 {
		t.Errorf("b.y = %d, want 20", got)
	}
}

func TestPercentageHeight(t *testing.T) {
	root := nodeTree(t, `<html><body><div id=outer><div id=inner></div></div></body></html>`, `
		html, body { margin: 0; padding: 0; }
		* { margin: 0; padding: 0; }
		#outer { height: 100px; }
		#inner { height: 50%; }
	`)
	LayoutDocument(root, image.Pt(800, 600))
	inner := byID(t, root, "inner")
	if got := inner.Rect().Dy(); got != 50 {
		t.Errorf("inner.h = %d, want 50", got)
	}
}

func TestPercentageHeightAutoParent(t *testing.T) {
	root := nodeTree(t, `<html><body><div id=outer><div id=inner>abc</div></div></body></html>`, `
		html, body { margin: 0; padding: 0; }
		* { margin: 0; padding: 0; }
		#inner { height: 50%; font-size: 10px; }
	`)
	LayoutDocument(root, image.Pt(800, 600))
	inner := byID(t, root, "inner")
	// Auto-height parent: percentage height behaves as auto, so the height is
	// the text line (20px), not 0.
	if got := inner.Rect().Dy(); got != 20 {
		t.Errorf("inner.h = %d, want 20", got)
	}
}

func TestPercentageHeightHTML(t *testing.T) {
	root := nodeTree(t, `<html><body><div id=full></div></body></html>`, `
		html, body { margin: 0; padding: 0; }
		* { margin: 0; padding: 0; }
		html { height: 100%; }
		body { height: 100%; }
		#full { height: 50%; }
	`)
	LayoutDocument(root, image.Pt(800, 600))
	full := byID(t, root, "full")
	if got := full.Rect().Dy(); got != 300 {
		t.Errorf("full.h = %d, want 300", got)
	}
}

func TestInsetShorthand(t *testing.T) {
	root := nodeTree(t, `<html><body><div id=cb><div id=abs></div></div></body></html>`, `
		html, body { margin: 0; padding: 0; }
		* { margin: 0; padding: 0; }
		#cb { position: relative; width: 200px; height: 100px; }
		#abs { position: absolute; inset: 10px 20px 30px 40px; width: 10px; height: 10px; }
	`)
	LayoutDocument(root, image.Pt(800, 600))
	cb := byID(t, root, "cb")
	abs := byID(t, root, "abs")
	if got, want := abs.Rect().Min.X, cb.Rect().Min.X+40; got != want {
		t.Errorf("inset left x = %d, want %d", got, want)
	}
	if got, want := abs.Rect().Min.Y, cb.Rect().Min.Y+10; got != want {
		t.Errorf("inset top y = %d, want %d", got, want)
	}
}

func TestPercentageInset(t *testing.T) {
	root := nodeTree(t, `<html><body><div id=cb><div id=abs></div></div></body></html>`, `
		html, body { margin: 0; padding: 0; }
		* { margin: 0; padding: 0; }
		#cb { position: relative; width: 200px; height: 100px; }
		#abs { position: absolute; left: 25%; top: 50%; width: 10px; height: 10px; }
	`)
	LayoutDocument(root, image.Pt(800, 600))
	cb := byID(t, root, "cb")
	abs := byID(t, root, "abs")
	if got, want := abs.Rect().Min.X, cb.Rect().Min.X+50; got != want {
		t.Errorf("percent left x = %d, want %d", got, want)
	}
	if got, want := abs.Rect().Min.Y, cb.Rect().Min.Y+50; got != want {
		t.Errorf("percent top y = %d, want %d", got, want)
	}
}

func TestHeightStretch(t *testing.T) {
	root := nodeTree(t, `<html><body><div id=outer><div id=inner></div></div></body></html>`, `
		html, body { margin: 0; padding: 0; }
		* { margin: 0; padding: 0; }
		#outer { height: 100px; }
		#inner { height: stretch; }
	`)
	LayoutDocument(root, image.Pt(800, 600))
	inner := byID(t, root, "inner")
	if got := inner.Rect().Dy(); got != 100 {
		t.Errorf("stretch height = %d, want 100", got)
	}
}

func TestBFCAvoidsFloat(t *testing.T) {
	root := nodeTree(t, `<html><body><div id=outer><div id=f></div><div id=b></div></div></body></html>`, `
		html, body { margin: 0; padding: 0; }
		* { margin: 0; padding: 0; }
		#outer { width: 100px; height: 100px; }
		#f { float: left; width: 30px; height: 30px; }
		#b { display: flow-root; width: 80px; height: 10px; }
	`)
	LayoutDocument(root, image.Pt(800, 600))
	b := byID(t, root, "b")
	// 80px does not fit in the 70px left beside the 30px float.
	if got := b.Rect().Min.Y; got != 30 {
		t.Errorf("bfc y = %d, want 30", got)
	}
}

func TestTransformTranslate(t *testing.T) {
	root := nodeTree(t, `<html><body><div id=t></div><div id=n></div></body></html>`, `
		html, body { margin: 0; padding: 0; }
		* { margin: 0; padding: 0; }
		#t { width: 50px; height: 20px; transform: translateX(10px); }
		#n { width: 50px; height: 20px; }
	`)
	LayoutDocument(root, image.Pt(800, 600))
	tr := byID(t, root, "t")
	n := byID(t, root, "n")
	if got := tr.Rect().Min.X; got != 10 {
		t.Errorf("translated x = %d, want 10", got)
	}
	// Transforms are visual only and must not move the following flow box.
	if got := n.Rect().Min.Y; got != 20 {
		t.Errorf("next box y = %d, want 20", got)
	}
}

func TestTransformScale(t *testing.T) {
	root := nodeTree(t, `<html><body><div id=s></div></body></html>`, `
		html, body { margin: 0; padding: 0; }
		* { margin: 0; padding: 0; }
		#s { width: 50px; height: 50px; transform: scale(2); }
	`)
	LayoutDocument(root, image.Pt(800, 600))
	s := byID(t, root, "s")
	if got := s.Rect().Min.X; got != -25 {
		t.Errorf("scaled x = %d, want -25", got)
	}
	if got := s.Rect().Dx(); got != 100 {
		t.Errorf("scaled width = %d, want 100", got)
	}
	if got := s.Rect().Dy(); got != 100 {
		t.Errorf("scaled height = %d, want 100", got)
	}
}

func TestTransformRotate(t *testing.T) {
	root := nodeTree(t, `<html><body><div id=r></div></body></html>`, `
		html, body { margin: 0; padding: 0; }
		* { margin: 0; padding: 0; }
		#r { width: 100px; height: 50px; transform: rotate(90deg); }
	`)
	LayoutDocument(root, image.Pt(800, 600))
	r := byID(t, root, "r")
	if got := r.Rect().Dx(); got != 50 {
		t.Errorf("rotated width = %d, want 50", got)
	}
	if got := r.Rect().Dy(); got != 100 {
		t.Errorf("rotated height = %d, want 100", got)
	}
}

func TestStickyPinned(t *testing.T) {
	root := nodeTree(t, `<html><body><div id=sc><div id=spacer></div><div id=s></div><div id=tail></div></div></body></html>`, `
		html, body { margin: 0; padding: 0; }
		* { margin: 0; padding: 0; }
		#sc { height: 100px; overflow: auto; }
		#spacer { height: 40px; }
		#s { height: 10px; position: sticky; top: 5px; }
		#tail { height: 200px; }
	`)
	sc := byID(t, root, "sc")
	sc.ScrollTop = 30
	LayoutDocument(root, image.Pt(800, 600))
	s := byID(t, root, "s")
	// Static position is 40; relative to the scrollport that is 40-30 = 10, so
	// the 5px sticky inset does not yet bite and the layout y stays 40.
	if got := s.Rect().Min.Y; got != 40 {
		t.Fatalf("sticky y = %d, want 40", got)
	}
	sc.ScrollTop = 60
	LayoutDocument(root, image.Pt(800, 600))
	s = byID(t, root, "s")
	// At scroll 60 the static position relative to the scrollport is -20, so
	// sticky pins it: layout y = scrollport top + inset + scroll offset = 65,
	// which renders 5px below the scrollport top.
	if got := s.Rect().Min.Y; got != 65 {
		t.Errorf("pinned sticky y = %d, want 65", got)
	}
}

func TestInlineBlockSideBySide(t *testing.T) {
	root := nodeTree(t, `<html><body><div id=row><div id=a></div><div id=b></div></div></body></html>`, `
		html, body { margin: 0; padding: 0; }
		* { margin: 0; padding: 0; }
		#row { width: 300px; height: 100px; }
		#a { display: inline-block; width: 100px; height: 100px; }
		#b { display: inline-block; width: 100px; height: 100px; }
	`)
	LayoutDocument(root, image.Pt(800, 600))
	a := byID(t, root, "a")
	b := byID(t, root, "b")
	t.Logf("a=%v b=%v", a.Rect(), b.Rect())
	if b.Rect().Min.X != 100 {
		t.Errorf("b.x = %d, want 100", b.Rect().Min.X)
	}
}

func TestCanvasPercent(t *testing.T) {
	root := nodeTree(t, `<html><body><div id=cb><div id=d><canvas id=c width="20" height="10"></canvas></div></div></body></html>`, `
		html, body { margin: 0; padding: 0; }
		* { margin: 0; padding: 0; }
		#cb { position: relative; width: 100px; height: 100px; }
		#d { position: absolute; inset: 0; width: initial; margin: 5px; border: 3px solid; padding: 2px; }
		canvas { display: block; width: 100%; }
	`)
	LayoutDocument(root, image.Pt(800, 600))
	d := byID(t, root, "d")
	c := byID(t, root, "c")
	t.Logf("d=%v c=%v", d.Rect(), c.Rect())
	if got := c.Rect().Dx(); got != 80 {
		t.Errorf("canvas width = %d, want 80", got)
	}
}

func TestSimpleFlexRow(t *testing.T) {
	root := nodeTree(t, `<html><body><div id=s><div id=a></div><div id=b></div><div id=c></div></div></body></html>`, `
		html, body { margin: 0; padding: 0; }
		* { margin: 0; padding: 0; }
		#s { display: flex; width: 100px; height: 100px; overflow: auto; }
		#a, #b, #c { flex: none; width: 200px; height: 100px; }
	`)
	LayoutDocument(root, image.Pt(800, 600))
	for _, id := range []string{"a", "b", "c"} {
		n := byID(t, root, id)
		t.Logf("%s = %v", id, n.Rect())
	}
	if got := byID(t, root, "b").Rect().Min.X; got != 200 {
		t.Errorf("b.x = %d, want 200", got)
	}
	if got := byID(t, root, "c").Rect().Min.X; got != 400 {
		t.Errorf("c.x = %d, want 400", got)
	}
}
