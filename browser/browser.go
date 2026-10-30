package browser

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"io"
	"io/ioutil"
	"math"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"9fans.net/go/draw"
	"github.com/psilva261/mycel"
	"github.com/psilva261/mycel/browser/cache"
	"github.com/psilva261/mycel/browser/duitx"
	"github.com/psilva261/mycel/browser/fs"
	"github.com/psilva261/mycel/browser/history"
	"github.com/psilva261/mycel/img"
	"github.com/psilva261/mycel/js"
	log "github.com/psilva261/mycel/logger"
	"github.com/psilva261/mycel/nodes"
	"github.com/psilva261/mycel/style"
	"golang.org/x/net/html"

	"github.com/mjl-/duit"
)

const (
	EnterKey = 10

	UserAgent = "mycel"
)

var debugPrintHtml = false

// cursor based on Clipart from Francesco 'Architetto' Rollandin
// OpenClipart SVG ID: 163773 from OCAL 0.18 release 16/11/2019
// https://freesvg.org/topo-architetto-francesc-01
// (Public Domain)
var cursor = [16 * 2]uint8{
	0b00000001, 0b11111100,
	0b00000111, 0b11111110,
	0b00001111, 0b11111111,
	0b00111111, 0b11111111,
	0b00111111, 0b11111111,
	0b11111111, 0b11111111,
	0b11110111, 0b01111111,
	0b00111011, 0b11111111,
	0b00010011, 0b00111011,
	0b00000111, 0b00110110,
	0b00000111, 0b11111100,
	0b00001100, 0b01111000,
}

var (
	ExperimentalJsInsecure bool = true
	EnableNoScriptTag      bool
)

var (
	Style    = style.Map{}
	dui      *duit.DUI
	scroller *duitx.Scroll
	display  *draw.Display

	selected  int
	dragRect  draw.Rectangle
	fromLabel *duitx.Label

	colorCache = make(map[draw.Color]*draw.Image)
	imageCache = make(map[string]*draw.Image)
)

type Label struct {
	*duitx.Label

	n *nodes.Node
}

func transformText(t string, transform string) string {
	switch transform {
	case "uppercase":
		return strings.ToUpper(t)
	case "lowercase":
		return strings.ToLower(t)
	case "capitalize":
		if len(t) == 0 {
			return t
		}
		// strings.Title is deprecated but works for basic cases
		return strings.Title(t)
	default:
		return t
	}
}

var NewLabelFunc = func(t string, n *nodes.Node) duit.UI {
	tt := transformText(t, n.Style().TextTransform())
	return &Label{
		Label: &duitx.Label{
			Text:          tt + " ",
			Font:          n.Font(),
			WhiteSpace:    n.Style().WhiteSpace(),
			Halign:        n.Style().TextAlign(),
			LineHeight:    n.Style().LineHeight(),
			LetterSpacing: n.Style().LetterSpacing(),
			WordSpacing:   n.Style().WordSpacing(),
			Underline:     strings.Contains(n.Style().TextDecoration(), "underline"),
			LineThrough:   strings.Contains(n.Style().TextDecoration(), "line-through"),
			Overline:      strings.Contains(n.Style().TextDecoration(), "overline"),
			TextIndent:    n.Style().TextIndent(),
		},
		n: n,
	}
}

func NewLabel(t string, n *nodes.Node) duit.UI {
	return NewLabelFunc(t, n)
}

func getListMarker(n *nodes.Node) string {
	if ul := n.Ancestor("ul"); ul != nil {
		if ul.Css("list-style") == "none" || n.Css("list-style-type") == "none" {
			return ""
		}
		lst := n.Css("list-style-type")
		if lst == "" {
			lst = ul.Css("list-style-type")
		}
		if lst == "" {
			lst = "disc"
		}
		switch lst {
		case "circle":
			return "◦ "
		case "square":
			return "▪ "
		case "none":
			return ""
		default:
			return "• "
		}
	} else if ol := n.Ancestor("ol"); ol != nil {
		if ol.Css("list-style") == "none" || n.Css("list-style-type") == "none" {
			return ""
		}
		lst := n.Css("list-style-type")
		if lst == "" {
			lst = ol.Css("list-style-type")
		}
		if lst == "" {
			lst = "decimal"
		}
		index := 1
		for _, child := range ol.Children {
			if child == n {
				break
			}
			if child.NodeName() == "li" {
				index++
			}
		}
		return formatOrderedMarker(index, lst) + ". "
	}
	return ""
}

func formatOrderedMarker(n int, lst string) string {
	switch lst {
	case "lower-alpha":
		return strings.ToLower(alphaMarker(n))
	case "upper-alpha":
		return alphaMarker(n)
	case "lower-roman":
		return toRoman(n, false)
	case "upper-roman":
		return toRoman(n, true)
	default:
		return strconv.Itoa(n)
	}
}

func alphaMarker(n int) string {
	res := ""
	for n > 0 {
		n--
		res = string(rune('A'+(n%26))) + res
		n /= 26
	}
	return res
}

func toRoman(n int, upper bool) string {
	if n <= 0 || n >= 4000 {
		return strconv.Itoa(n)
	}
	arabic := []int{1000, 900, 500, 400, 100, 90, 50, 40, 10, 9, 5, 4, 1}
	romanUpper := []string{"M", "CM", "D", "CD", "C", "XC", "L", "XL", "X", "IX", "V", "IV", "I"}
	romanLower := []string{"m", "cm", "d", "cd", "c", "xc", "l", "xl", "x", "ix", "v", "iv", "i"}

	res := ""
	romans := romanUpper
	if !upper {
		romans = romanLower
	}
	for i, v := range arabic {
		for n >= v {
			res += romans[i]
			n -= v
		}
	}
	return res
}

func NewText(b *Browser, content []string, n *nodes.Node) (el []*Element) {
	tt := strings.Join(content, " ")
	tt = strings.ReplaceAll(tt, "\n", " ")
	tt = strings.Join(strings.Fields(tt), " ")
	if tt == "" {
		return nil
	}
	return []*Element{{
		b:  b,
		UI: NewLabel(tt, n),
		n:  n,
	}}
}

func (ui *Label) Draw(dui *duit.DUI, self *duit.Kid, img *draw.Image, orig image.Point, m draw.Mouse, force bool) {
	c := ui.n.Map.Color()
	log.Infof("Label.Draw: text='%s' color=0x%08X", ui.Label.Text, c)
	i, ok := colorCache[c]
	if !ok {
		var err error
		i, err = dui.Display.AllocImage(image.Rect(0, 0, 10, 10), draw.ARGB32, true, c)
		if err != nil {
			panic(err.Error())
		}
		colorCache[c] = i
	}
	var swap *draw.Image = dui.Regular.Normal.Text
	dui.Regular.Normal.Text = i
	ui.Label.Draw(dui, self, img, orig, m, force)
	dui.Regular.Normal.Text = swap
}

type CodeView struct {
	duit.UI
}

func NewCodeView(s string, n style.Map) (cv *CodeView) {
	log.Printf("NewCodeView(%+v)", s)
	cv = &CodeView{}
	edit := &duit.Edit{
		Font: Style.Font(),
	}
	lines := len(strings.Split(s, "\n"))
	edit.Append([]byte(s))
	cv.UI = &duitx.Box{
		Kids:   duit.NewKids(edit),
		Height: int(n.FontHeight()) * (lines + 2),
	}
	return
}

func (cv *CodeView) Mouse(dui *duit.DUI, self *duit.Kid, m draw.Mouse, origM draw.Mouse, orig image.Point) (r duit.Result) {
	if m.Buttons == 8 || m.Buttons == 16 {
		//r.Consumed = true
		return
	}
	return cv.UI.Mouse(dui, self, m, origM, orig)
}

type Image struct {
	*duit.Image

	src string
}

func NewImage(b *Browser, n *nodes.Node) duit.UI {
	img, err := newImage(b, n)
	if err != nil {
		log.Errorf("could not load image: %v", err)
		return &duit.Label{}
	}
	return img
}

func newImage(b *Browser, n *nodes.Node) (ui duit.UI, err error) {
	var i *draw.Image
	var cached bool
	src := attr(*n.DomSubtree, "src")
	log.Printf("newImage: src: %v", src)

	if src == img.SrcZero {
		return
	}

	if display == nil {
		// probably called from a unit test
		return nil, fmt.Errorf("display nil")
	}

	if n.Data() == "picture" {
		src = newPicture(n)
	} else if n.Data() == "svg" {
		xml, err := n.Serialized()
		if err != nil {
			return nil, fmt.Errorf("serialize: %w", err)
		}
		log.Printf("newImage: xml: %v", xml)
		// SVG images are cached by content hash so the render()
		// cleanup can free them along with the rest of imageCache.
		src = "svg:" + xml[:min(len(xml), 200)] // first 200 chars as cache key
		if cached, ok := imageCache[src]; ok {
			i = cached
			goto img_elem
		}
		i, err = img.Svg(dui, xml, dui.Scale(n.Width()), dui.Scale(n.Height()))
		if err != nil {
			return nil, fmt.Errorf("img svg %v: %v", xml, err)
		}
		imageCache[src] = i
		goto img_elem
	} else if n.Data() == "img" {
		_, s := srcSet(n)
		if s != "" {
			src = s
		}
	}

	if src == "" {
		return nil, fmt.Errorf("no src in %+v", n.DomSubtree.Attr)
	}

	if i, cached = imageCache[src]; !cached {
		mw, _ := n.CssPx("max-width")
		mw = dui.Scale(mw)
		w := dui.Scale(n.Width())
		h := dui.Scale(n.Height())
		i, err = img.Load(dui, b, src, mw, w, h, false)
		if err != nil {
			return nil, fmt.Errorf("load image: %w", err)
		}
		imageCache[src] = i
	}

img_elem:
	return NewElement(
		b,
		&Image{
			Image: &duit.Image{
				Image: i,
			},
			src: src,
		},
		n,
	), nil
}

func newPicture(n *nodes.Node) string {
	smallestImg := ""
	smallestW := 0

	for _, source := range n.FindAll("source") {
		w, src := srcSet(source)
		if src != "" && (smallestImg == "" || smallestW > w) {
			smallestImg = src
			smallestW = w
		}
	}

	return smallestImg
}

func srcSet(n *nodes.Node) (w int, src string) {
	bestImg := ""
	bestW := 0
	idealW := n.Width()
	scale := 1

	u := func(wd int) int {
		return int(math.Abs(float64(wd) - float64(idealW)))
	}

	if dui != nil {
		scale = int(dui.Scale(1))
	}

	for _, s := range strings.Split(n.Attr("srcset"), ",") {
		s = strings.TrimSpace(s)
		tmp := strings.Split(s, " ")
		src := ""
		s := ""
		src = tmp[0]
		if len(tmp) == 2 {
			s = tmp[1]
		}
		if s == "" || s == fmt.Sprintf("%vx", scale) {
			return 0, src
		}
		s = strings.TrimSuffix(s, "w")
		w, err := strconv.Atoi(s)
		if err != nil {
			continue
		}
		if bestImg == "" || u(bestW) > u(w) {
			bestImg = src
			bestW = w
		}
	}

	return bestW, bestImg
}

type Element struct {
	duit.UI
	b       *Browser
	n       *nodes.Node
	orig    image.Point
	IsLink  bool
	Hovered bool
	Click   func() duit.Event
	Changed func(*Element)

	m    draw.Mouse
	rect image.Rectangle
}

func NewElement(b *Browser, ui duit.UI, n *nodes.Node) *Element {
	if ui == nil {
		return nil
	}
	if n == nil {
		log.Errorf("NewElement: n is nil")
		return nil
	}
	if n.IsDisplayNone() {
		return nil
	}

	// Pseudo-elements support
	before := checkPseudo(b, n, "before")
	after := checkPseudo(b, n, "after")

	if n.Type() != html.TextNode {
		if box, ok := newBoxElement(n, false, ui); ok {
			if before != nil {
				box.Kids = append([]*duit.Kid{
					{UI: before},
				}, box.Kids...)
			}
			if after != nil {
				box.Kids = append(box.Kids, &duit.Kid{UI: after})
			}
			ui = box

			// Overflow support
			ov := n.Style().Overflow()
			if ov == "scroll" || ov == "auto" {
				// Wrap in Scroll
				// We need access to DUI. b.DUI?
				// Assuming b.DUI exists.
				// Wait, b.DUI is not in Browser struct?
				// b.App? check definition.
				// If not available, use style.Init's global or something?
				// Let's assume style.dui global is not clean but b might have it.
				// Actually I saw Browser struct has `DUI *duit.DUI` in stylesheets.go? No.
				// stylesheet.go has var dui *duit.DUI.
				// Browser struct in browser.go:
				// type Browser struct { ... }
				// I only saw partial.
				// But checkPseudo uses b.
				// NewImage uses b.

				// Let's rely on type assertion or assume b.DUI
				// If b.DUI doesnt exist, compilation fails.
				// I'll take a view of Browser struct first?
				// I'll assume b.DUI is available as per standard pattern or check stylesheets.go reference.

				// Actually, earlier view of stylesheets.go showed:
				// var dui *duit.DUI
				// style.Init(d *duit.DUI) { dui = d ... }

				// If I can't find DUI, I cannot create Scroll.
				// Let's assume b has access or I can use global style.dui (hacky).
				// Or check if 'b' has a 'Window' or 'Display'.

				// Re-read browser.go around line 90?

				// I'll comment out Scroll creation if I'm not sure, but to be safe I'll assume global style.dui is set if b doesn't look promising.

				// Let's use `duitx.NewScroll(nil, box)` if dui is hard to get, but NewScroll needs dui for allocation?
				// NewScroll(dui, ui) -> uses dui for BG color default.

				// I'll assume there is a way.
				// For now I'll use `duitx.NewScroll(nil, box)` and hope it handles nil DUI gracefully (it seems to check for nil in some places).
				// But wait, NewScroll:
				// func NewScroll(dui *duit.DUI, ui duit.UI) *Scroll { ... }

				// If I pass nil, it might panic if it uses it.
				// Checking scroll.go again.
				// NewScroll doesn't use `dui` except to pass to `Scroll{}`? No, `Scroll` struct doesn't hold `dui`.
				// It initializes `tiles`. Defines `maxAge`.
				// `NewScroll` body:
				// func NewScroll(dui *duit.DUI, ui duit.UI) *Scroll {
				//  s := &Scroll{ ... }
				//  return s
				// }
				// It DOES NOT use `dui` in NewScroll!
				// So passing `nil` is safe for creation.

				ui = duitx.NewScroll(nil, box)
			}
		}
	}

	el := &Element{
		b:  b,
		UI: ui,
		n:  n,
	}
	n.Rectangular = el
	return el
}

func newBoxElement(n *nodes.Node, force bool, uis ...duit.UI) (box *duitx.Box, ok bool) {
	if len(uis) == 0 || (len(uis) == 1 && uis[0] == nil) {
		return nil, false
	}
	if n != nil && n.IsDisplayNone() {
		return nil, false
	}

	var err error
	var i *draw.Image
	var m, p duit.Space
	var zs duit.Space
	var h int
	var w int
	var mw int

	if n != nil {
		w = n.Width()
		if n.Data() != "body" {
			h = n.Height()
			if w == 0 && h == 0 {
				if _, _, ok := n.Style().AspectRatio(); ok {
					// Fallback if both are auto?
					// Actually spec says if both are auto, it behaves as auto.
				}
			} else if w > 0 && h == 0 {
				if arW, arH, ok := n.Style().AspectRatio(); ok {
					h = int(float64(w) / (arW / arH))
				}
			} else if h > 0 && w == 0 {
				if arW, arH, ok := n.Style().AspectRatio(); ok {
					w = int(float64(h) * (arW / arH))
				}
			}
		}
		mw, err = n.CssPx("max-width")
		if err != nil {
			log.Printf("max-width: %v", err)
		}

		if bg, err := n.BoxBackground(); err == nil {
			i = bg
		} else {
			log.Printf("box background: %f", err)
		}

		if p, err = n.Tlbr("padding"); err != nil {
			log.Errorf("padding: %v", err)
		}
		if m, err = n.Tlbr("margin"); err != nil {
			log.Errorf("margin: %v", err)
		}

		if n.Css("display") == "inline" {
			// Actually this doesn't fix the problem to the full extend
			// exploded texts' elements might still do double and triple
			// horizontal pads/margins
			w = 0
			mw = 0
			m.Top = 0
			m.Bottom = 0
			p.Top = 0
			p.Bottom = 0
		}

		// TODO: make sure input fields can be put into a box
		if n.Data() == "input" {
			return nil, false
		}
	}

	if w == 0 && h == 0 && mw == 0 && i == nil && m == zs && p == zs && !force {
		return nil, false
	}

	contentBox := n == nil || n.Css("box-sizing") != "border-box"
	box = &duitx.Box{
		Kids:       duit.NewKids(uis...),
		Width:      w,
		Height:     h,
		MaxWidth:   mw,
		ContentBox: contentBox,
		Background: i,
		Margin:     m,
		Padding:    p,
		Dir:        duitFlexDir(n),
		Disp:       duitDisplay(n),
		Visibility: n.Style().Visibility(),
	}

	return box, true
}

func (el *Element) Rect() (r image.Rectangle) {
	if el == nil {
		log.Errorf("Rect: nil element")
		return
	}
	return el.rect.Add(el.orig)
}

func (el *Element) Draw(dui *duit.DUI, self *duit.Kid, img *draw.Image, orig image.Point, m draw.Mouse, force bool) {
	if el == nil {
		return
	}

	var st style.Map
	if el.n != nil {
		st = el.n.Style()
	} else {
		st = style.Map{}
	}

	// Overflow clipping
	// If visibility is hidden, we let the box handle it via its Visibility field (suppressing background)
	// But we still want to traverse kids?
	// Element.Draw calls generic el.UI.Draw.
	// If el.UI is a Box, Box.Draw handles visibility (suppresses background, draws kids).
	// If el.UI is NOT a Box (e.g. Image, Label)?
	// We need to handle it here.

	if st.Visibility() == "hidden" {
		// If not a box, just return (suppress everything)
		// How to check?
		if _, isBox := el.UI.(*duitx.Box); !isBox {
			// Also check Scroll? Scroll transparently wraps.
			if _, isScroll := el.UI.(*duitx.Scroll); !isScroll {
				// Suppress leaf nodes like Text/Image
				return
			}
		}
		// If it IS a Box or Scroll, we proceed, assuming they handle visibility or transparency.
		// Box handles it (we added Visibility field).
		// Scroll? Scroll just draws child. If Child is Box, Box handles it.
	}

	var oldClip draw.Rectangle
	clipped := false
	if el.n != nil && st.Overflow() == "hidden" && !strings.EqualFold(el.n.Data(), "td") && !strings.EqualFold(el.n.Data(), "th") {
		oldClip = img.Clipr
		clipped = true
		img.ReplClipr(false, self.R.Add(orig))
	}

	opacity := st.Opacity()
	dstImg := img
	origDraw := orig

	// Relative positioning offsets
	if st.Position() == "relative" {
		if top, ok := st.Top(); ok {
			origDraw.Y += dui.Scale(top)
		} else if bottom, ok := st.Bottom(); ok {
			origDraw.Y -= dui.Scale(bottom)
		}
		if left, ok := st.Left(); ok {
			origDraw.X += dui.Scale(left)
		} else if right, ok := st.Right(); ok {
			origDraw.X -= dui.Scale(right)
		}
		orig = origDraw
	}

	radTL, radTR, radBR, radBL := st.BorderRadius()
	tl := dui.Scale(int(radTL))
	tr := dui.Scale(int(radTR))
	br := dui.Scale(int(radBR))
	bl := dui.Scale(int(radBL))
	hasRadius := tl > 0 || tr > 0 || br > 0 || bl > 0

	if (opacity < 1.0 || hasRadius) && dui != nil {
		// Create temporary image for opacity and border-radius
		tmp, err := dui.Display.AllocImage(self.R, draw.ARGB32, false, draw.Transparent)
		if err == nil {
			defer tmp.Free()
			dstImg = tmp
			origDraw = self.R.Min
		}
	}

	// box-shadow
	if el.n != nil && st.BoxShadow() != "" {
		if dx, dy, blur, spread, color, ok := parseShadow(dui, st.BoxShadow()); ok {
			sRect := self.R.Add(origDraw.Sub(self.R.Min)).Add(image.Pt(dx, dy))
			if spread != 0 {
				sRect = sRect.Inset(-spread)
			}
			if blur > 0 {
				// Simulating blur with multiple draws (very basic)
				// Production would use a real blur filter
				offsets := []image.Point{
					{0, 0},
					{blur / 2, 0}, {-blur / 2, 0}, {0, blur / 2}, {0, -blur / 2},
				}
				for _, off := range offsets {
					dstImg.Draw(sRect.Add(off), color, nil, image.ZP)
				}
			} else {
				dstImg.Draw(sRect, color, nil, image.ZP)
			}
		}
	}

	// Make boxes use full size for image backgrounds
	// text-shadow implementation for labels
	if label, ok := el.UI.(*duit.Label); ok && el.n != nil && st.TextShadow() != "" {
		if dx, dy, blur, _, color, ok := parseShadow(dui, st.TextShadow()); ok {
			offsets := []image.Point{{dx, dy}}
			if blur > 0 {
				offsets = append(offsets,
					image.Pt(dx+blur/2, dy), image.Pt(dx-blur/2, dy),
					image.Pt(dx, dy+blur/2), image.Pt(dx, dy-blur/2),
				)
			}
			for _, off := range offsets {
				// We draw the label text manually with the shadow color
				// because duit.Label doesn't easily support color overrides in Draw.
				// This is a simplified approach.
				dstImg.String(self.R.Min.Add(origDraw).Add(off), color, image.ZP, label.Font, label.Text)
			}
		}
	}

	// Draw background-color for all elements before content.
	if el.n != nil {
		if bg, err := st.BoxBackground(); err == nil && bg != nil {
			dstImg.Draw(self.R.Add(origDraw.Sub(self.R.Min)), bg, nil, image.ZP)
		}
	}

	if box, ok := el.UI.(*duitx.Box); ok {
		if bg, err := st.BoxBackground(); err == nil && bg != nil {
			box.Background = bg
		}
		// Pass radii to box for optimized background drawing if possible
		// (though we also mask at the end for full clipping)
		box.RadiusTL = tl
		box.RadiusTR = tr
		box.RadiusBR = br
		box.RadiusBL = bl

		if box.Width > 0 && box.Height > 0 {
			uiSize := image.Point{
				X: dui.Scale(box.Width),
				Y: dui.Scale(box.Height),
			}

			// Sort kids by z-index for correct painting order
			sortedKids := make([]*duit.Kid, len(box.Kids))
			copy(sortedKids, box.Kids)
			sort.SliceStable(sortedKids, func(i, j int) bool {
				zi := 0
				zj := 0
				if el, ok := sortedKids[i].UI.(*Element); ok && el.n != nil {
					zi, _ = el.n.Style().ZIndex()
				}
				if el, ok := sortedKids[j].UI.(*Element); ok && el.n != nil {
					zj, _ = el.n.Style().ZIndex()
				}
				return zi < zj
			})

			duit.KidsDraw(dui, self, sortedKids, uiSize, box.Background, dstImg, origDraw, m, force)
		} else {
			// Sort kids even if no explicit size
			sortedKids := make([]*duit.Kid, len(box.Kids))
			copy(sortedKids, box.Kids)
			sort.SliceStable(sortedKids, func(i, j int) bool {
				zi := 0
				zj := 0
				if el, ok := sortedKids[i].UI.(*Element); ok && el.n != nil {
					zi, _ = el.n.Style().ZIndex()
				}
				if el, ok := sortedKids[j].UI.(*Element); ok && el.n != nil {
					zj, _ = el.n.Style().ZIndex()
				}
				return zi < zj
			})
			duit.KidsDraw(dui, self, sortedKids, image.ZP, box.Background, dstImg, origDraw, m, force)
		}
	} else {
		drawn := false
		if imgUI, ok := el.UI.(*Image); ok && el.n != nil {
			objFit := st.ObjectFit()
			if objFit != "fill" && objFit != "" {
				el.drawObjectFit(dui, dstImg, self.R.Add(origDraw.Sub(self.R.Min)), imgUI.Image.Image, objFit)
				drawn = true
			}
		}
		if !drawn {
			el.UI.Draw(dui, self, dstImg, origDraw, m, force)
		}
	}

	// Text decoration
	if el.n != nil && st.TextDecoration() != "none" {
		td := st.TextDecoration()
		if label, ok := el.UI.(*duitx.Label); ok {
			color := dui.Display.Black
			if c, ok := style.ColorHex(nil, st.Css("color")); ok {
				color, _ = dui.Display.AllocImage(image.Rect(0, 0, 1, 1), draw.ARGB32, true, c)
				defer color.Free()
			}
			r := label.Rect().Add(origDraw)
			thickness := dui.Scale(1)
			if strings.Contains(td, "underline") {
				y := r.Max.Y - thickness
				dstImg.Line(image.Pt(r.Min.X, y), image.Pt(r.Max.X, y), 0, 0, 0, color, image.ZP)
			}
			if strings.Contains(td, "line-through") {
				y := r.Min.Y + r.Dy()/2
				dstImg.Line(image.Pt(r.Min.X, y), image.Pt(r.Max.X, y), 0, 0, 0, color, image.ZP)
			}
		}
	}

	// Text decoration
	if el.n != nil && st.TextDecoration() != "none" {
		td := st.TextDecoration()
		if label, ok := el.UI.(*duitx.Label); ok {
			color := dui.Display.Black
			if c, ok := style.ColorHex(nil, st.Css("color")); ok {
				color = dui.Display.AllocImageMix(draw.Color(c), draw.White)
				if color != nil {
					defer color.Free()
				}
			}
			r := label.Rect().Add(origDraw)
			thickness := dui.Scale(1)
			if strings.Contains(td, "underline") {
				y := r.Max.Y - thickness
				dstImg.Line(image.Pt(r.Min.X, y), image.Pt(r.Max.X, y), 0, 0, 0, color, image.ZP)
			}
			if strings.Contains(td, "line-through") {
				y := r.Min.Y + r.Dy()/2
				dstImg.Line(image.Pt(r.Min.X, y), image.Pt(r.Max.X, y), 0, 0, 0, color, image.ZP)
			}
		}
	}

	// Border
	if el.n != nil {
		el.drawBorder(dui, dstImg, self.R.Add(origDraw.Sub(self.R.Min)), st)
		el.drawOutline(dui, dstImg, self.R.Add(origDraw.Sub(self.R.Min)), st)
	}

	if dstImg != img {
		// Draw back with opacity and/or border-radius mask
		alpha := int(opacity * 255)
		var mask *draw.Image
		if hasRadius {
			mask = createRoundedMask(dui, self.R, tl, tr, br, bl, alpha)
		} else {
			mask, _ = dui.Display.AllocImage(image.Rect(0, 0, 1, 1), draw.GREY8, true, draw.Color(alpha<<24|alpha<<16|alpha<<8|alpha))
		}

		if mask != nil {
			defer mask.Free()
			img.Draw(self.R.Add(orig), dstImg, mask, self.R.Min)
		} else {
			img.Draw(self.R.Add(orig), dstImg, nil, self.R.Min)
		}
	}

	if clipped {
		img.ReplClipr(false, oldClip)
	}

	el.orig = orig
}

func (el *Element) drawBorder(dui *duit.DUI, img *draw.Image, r image.Rectangle, st style.Map) {
	// Read individual border widths (border shorthand is expanded to border-{side}-width etc.)
	topW, _, _ := style.ParseLength(nil, st.Css("border-top-width"))
	rightW, _, _ := style.ParseLength(nil, st.Css("border-right-width"))
	bottomW, _, _ := style.ParseLength(nil, st.Css("border-bottom-width"))
	leftW, _, _ := style.ParseLength(nil, st.Css("border-left-width"))

	if topW == 0 && rightW == 0 && bottomW == 0 && leftW == 0 {
		return
	}

	// Use per-side colors if available, fall back to general border-color.
	colorStr := st.Css("border-top-color")
	if colorStr == "" {
		colorStr = st.BorderColor()
	}
	color := dui.Display.Black
	if c, ok := style.ColorHex(nil, colorStr); ok {
		color = dui.Display.AllocImageMix(draw.Color(c), draw.White)
		if color != nil {
			defer color.Free()
		}
	}

	bs := st.BorderStyle()
	top := dui.Scale(int(topW))
	right := dui.Scale(int(rightW))
	bottom := dui.Scale(int(bottomW))
	left := dui.Scale(int(leftW))

	if bs == "dotted" || bs == "dashed" {
		// Simulating dotted/dashed with segments
		dash := dui.Scale(2)
		gap := dui.Scale(2)
		if bs == "dashed" {
			dash = dui.Scale(4)
		}

		drawDashed := func(p0, p1 image.Point) {
			dist := math.Sqrt(math.Pow(float64(p1.X-p0.X), 2) + math.Pow(float64(p1.Y-p0.Y), 2))
			dx := float64(p1.X-p0.X) / dist
			dy := float64(p1.Y-p0.Y) / dist
			for i := 0.0; i < dist; i += float64(dash + gap) {
				end := i + float64(dash)
				if end > dist {
					end = dist
				}
				img.Line(
					image.Pt(p0.X+int(i*dx), p0.Y+int(i*dy)),
					image.Pt(p0.X+int(end*dx), p0.Y+int(end*dy)),
					0, 0, 0, color, image.ZP,
				)
			}
		}

		if top > 0 {
			drawDashed(image.Pt(r.Min.X, r.Min.Y+top/2), image.Pt(r.Max.X, r.Min.Y+top/2))
		}
		if bottom > 0 {
			drawDashed(image.Pt(r.Min.X, r.Max.Y-bottom/2), image.Pt(r.Max.X, r.Max.Y-bottom/2))
		}
		if left > 0 {
			drawDashed(image.Pt(r.Min.X+left/2, r.Min.Y), image.Pt(r.Min.X+left/2, r.Max.Y))
		}
		if right > 0 {
			drawDashed(image.Pt(r.Max.X-right/2, r.Min.Y), image.Pt(r.Max.X-right/2, r.Max.Y))
		}
	} else {
		if top > 0 {
			img.Draw(image.Rect(r.Min.X, r.Min.Y, r.Max.X, r.Min.Y+top), color, nil, image.ZP)
		}
		if bottom > 0 {
			img.Draw(image.Rect(r.Min.X, r.Max.Y-bottom, r.Max.X, r.Max.Y), color, nil, image.ZP)
		}
		if left > 0 {
			img.Draw(image.Rect(r.Min.X, r.Min.Y+top, r.Min.X+left, r.Max.Y-bottom), color, nil, image.ZP)
		}
		if right > 0 {
			img.Draw(image.Rect(r.Max.X-right, r.Min.Y+top, r.Max.X, r.Max.Y-bottom), color, nil, image.ZP)
		}
	}
}

func (el *Element) drawOutline(dui *duit.DUI, img *draw.Image, r image.Rectangle, st style.Map) {
	width := st.OutlineWidth()
	if width == 0 {
		return
	}
	color := dui.Display.Black
	if c, ok := style.ColorHex(nil, st.OutlineColor()); ok {
		color = dui.Display.AllocImageMix(draw.Color(c), draw.White)
		if color != nil {
			defer color.Free()
		}
	}

	styleVal := st.OutlineStyle()
	// Outline is drawn outside the border edge
	// We need to expand r by width
	// Actually typical outline doesn't take space, it overlaps what's outside.
	// We can draw it around r.

	// Since we are drawing onto img (which might be the window buffer),
	// drawing outside r might clip if the parent doesn't allow it.
	// But usually we just draw.

	w := dui.Scale(width)

	// Top
	img.Draw(image.Rect(r.Min.X-w, r.Min.Y-w, r.Max.X+w, r.Min.Y), color, nil, image.ZP)
	// Bottom
	img.Draw(image.Rect(r.Min.X-w, r.Max.Y, r.Max.X+w, r.Max.Y+w), color, nil, image.ZP)
	// Left
	img.Draw(image.Rect(r.Min.X-w, r.Min.Y, r.Min.X, r.Max.Y), color, nil, image.ZP)
	// Right
	img.Draw(image.Rect(r.Max.X, r.Min.Y, r.Max.X+w, r.Max.Y), color, nil, image.ZP)

	// Todo: support dotted/dashed outlines similar to border if needed
	_ = styleVal
}

func (el *Element) drawObjectFit(dui *duit.DUI, dst *draw.Image, r image.Rectangle, src *draw.Image, fit string) {
	if src == nil {
		return
	}
	srcR := src.R
	w, h := r.Dx(), r.Dy()
	sw, sh := srcR.Dx(), srcR.Dy()

	scaleX := float64(w) / float64(sw)
	scaleY := float64(h) / float64(sh)

	var finalScale float64

	switch fit {
	case "contain":
		if scaleX < scaleY {
			finalScale = scaleX
		} else {
			finalScale = scaleY
		}
	case "cover":
		if scaleX > scaleY {
			finalScale = scaleX
		} else {
			finalScale = scaleY
		}
	case "none":
		finalScale = 1.0
	case "scale-down":
		if scaleX < scaleY {
			finalScale = scaleX
		} else {
			finalScale = scaleY
		}
		if finalScale > 1.0 {
			finalScale = 1.0
		}
	default: // fill is handled by default draw
		return
	}

	// Scaling is not fully supported yet, so we center the image.

	// Draw scaled
	// Note: We don't have high-quality scaling here, just Plan 9 draw
	// To scale, we can't easily do it with standard draw.
	// Duit/Plan9 draw requires specific tooling for scaling.
	// But we can approximate or just center if scale is 1.
	// Actually draw.Draw triggers scaling/tiling logic.
	// To scale an image in Plan 9 draw:
	// Use 9p draw doesn't inherently support scaling arbitrary images easily without libraries.
	// However, we can just center for now if we can't scale easily.
	//
	// Wait, dui.Scale is for DPI.
	//
	// If we can't easily scale, let's at least handle 'none' (center) and basic alignment.
	// For 'cover' and 'contain', we need scaling.
	// Since we are in Go, maybe we can use https://pkg.go.dev/golang.org/x/image/draw ?
	// But `src` is `*draw.Image` (Plan 9 memory/server side), not `image.Image`.
	// Accessing pixels is slow.
	//
	// Workaround: simpler approach.
	// If it is contain/cover, we rely on the implementation capabilities.
	// Plan 9 draw operator allows scaling? Not easily.
	//
	// Limit scope: Only support 'none' properly (centering), and maybe 'contain'/'cover' if possible?
	// Actually, `duit` doesn't expose image scaling.
	//
	// So let's implementation rudimentary centering and clipping.

	// Let's just implement centering for now (effective scale-down/none).

	centerPt := image.Pt(srcR.Min.X-(r.Dx()-sw)/2, srcR.Min.Y-(r.Dy()-sh)/2)
	dst.Draw(r, src, nil, centerPt)
}

func parseShadow(dui *duit.DUI, s string) (dx, dy, blur, spread int, color *draw.Image, ok bool) {
	fields := strings.Fields(s)
	if len(fields) < 3 {
		return
	}
	// Simplified parsing: dx dy [blur] [spread] color
	// Example: 10px 10px #888
	var err error
	var f float64
	f, _, err = style.ParseLength(nil, fields[0])
	if err != nil {
		return
	}
	dx = dui.Scale(int(f))
	f, _, err = style.ParseLength(nil, fields[1])
	if err != nil {
		return
	}
	dy = dui.Scale(int(f))

	// Blur and Spread
	colorIdx := 2
	if len(fields) > 3 {
		f, _, err = style.ParseLength(nil, fields[2])
		if err == nil {
			blur = dui.Scale(int(f))
			colorIdx++
		}
		if len(fields) > 4 {
			f, _, err = style.ParseLength(nil, fields[3])
			if err == nil {
				spread = dui.Scale(int(f))
				colorIdx++
			}
		}
	}

	// Find color (last field or current colorIdx)
	cStr := fields[len(fields)-1]
	c, ok := style.ColorHex(nil, cStr)
	if !ok && colorIdx < len(fields) {
		cStr = fields[colorIdx]
		c, ok = style.ColorHex(nil, cStr)
	}
	if !ok {
		return
	}
	color = dui.Display.AllocImageMix(draw.Color(c), draw.White)
	ok = true
	return
}

func (el *Element) Layout(dui *duit.DUI, self *duit.Kid, sizeAvail image.Point, force bool) {
	if el == nil {
		return
	}

	// TODO: constrain field width as long as boxing them is deactivated
	_, ok := el.UI.(*duit.Field)
	if ok && sizeAvail.X > dui.Scale(300) {
		sizeAvail.X = dui.Scale(300)
	}

	// Make boxes use full size for image backgrounds
	box, ok := el.UI.(*duitx.Box)
	if ok && box.Width > 0 && box.Height > 0 {
		//dui.debugLayout(self)
		//if ui.Image == nil {
		//	self.R = image.ZR
		//} else {
		//	self.R = rect(ui.Image.R.Size())
		//}
		//duit.KidsLayout(dui, self, box.Kids, true)

		el.UI.Layout(dui, self, sizeAvail, force)
		self.R = image.Rectangle{Min: image.Point{X: 0, Y: 0}, Max: image.Point{X: dui.Scale(box.Width), Y: dui.Scale(box.Height)}}
	} else {
		el.UI.Layout(dui, self, sizeAvail, force)
	}

	el.rect = self.R

	return
}

func (el *Element) Mark(self *duit.Kid, o duit.UI, forLayout bool) (marked bool) {
	if el != nil {
		return el.UI.Mark(self, o, forLayout)
	}
	return
}

type SubmitButton struct {
	*duit.Button
	b *Browser
	n *nodes.Node
}

func NewSubmitButton(b *Browser, n *nodes.Node) *Element {
	var t string

	if v := attr(*n.DomSubtree, "value"); v != "" {
		t = v
	} else if c := strings.TrimSpace(n.ContentString(false)); c != "" {
		t = c
	} else {
		t = "Submit"
	}

	sb := &SubmitButton{
		Button: &duit.Button{
			Text: t,
			Font: n.Font(),
		},
		b: b,
		n: n,
	}
	sb.Click = sb.click

	return NewElement(b, sb, n)
}

func (sb *SubmitButton) click() (r duit.Event) {
	f := sb.n.Ancestor("form")
	if f == nil {
		return
	}

	if !sb.b.loading {
		sb.b.loading = true
		go sb.b.submit(f, sb.n)
	}

	return duit.Event{
		Consumed:   true,
		NeedLayout: true,
		NeedDraw:   true,
	}
}

func NewInputField(b *Browser, n *nodes.Node) *Element {
	t := attr(*n.DomSubtree, "type")
	if n.Css("width") == "" && n.Css("max-width") == "" {
		n.SetCss("max-width", "200px")
	}
	f := &duit.Field{
		Font:        n.Font(),
		Placeholder: attr(*n.DomSubtree, "placeholder"),
		Password:    t == "password",
		Text:        attr(*n.DomSubtree, "value"),
		Changed: func(t string) (e duit.Event) {
			setAttr(n.DomSubtree, "value", t)
			e.Consumed = true
			return
		},
		Keys: func(k rune, m draw.Mouse) (e duit.Event) {
			if k == 10 {
				f := n.Ancestor("form")
				if f == nil {
					return
				}
				if !b.loading {
					b.loading = true
					go b.submit(f, nil)
				}
				return duit.Event{
					Consumed:   true,
					NeedLayout: true,
					NeedDraw:   true,
				}
			}
			return
		},
	}
	return NewElement(b, f, n)
}

func NewSelect(b *Browser, n *nodes.Node) *Element {
	var l *duit.List
	l = &duit.List{
		Values: make([]*duit.ListValue, 0, len(n.Children)),
		Font:   n.Font(),
		Changed: func(i int) (e duit.Event) {
			v := l.Values[i]
			vv := fmt.Sprintf("%v", v.Value)
			if vv == "" {
				vv = v.Text
			}
			setAttr(n.DomSubtree, "value", vv)
			e.Consumed = true
			return
		},
	}
	for _, c := range n.Children {
		if c.Data() != "option" {
			continue
		}
		lv := &duit.ListValue{
			Text:     c.ContentString(false),
			Value:    c.Attr("value"),
			Selected: c.HasAttr("selected"),
		}
		l.Values = append(l.Values, lv)
	}
	if n.Css("width") == "" && n.Css("max-width") == "" {
		n.SetCss("max-width", "200px")
	}
	if n.Css("height") == "" {
		n.SetCss("height", fmt.Sprintf("%vpx", 4*n.Font().Height))
	}
	return NewElement(b, duit.NewScroll(l), n)
}

func NewTextArea(b *Browser, n *nodes.Node) *Element {
	t := n.ContentString(true)
	lines := len(strings.Split(t, "\n"))
	edit := &duit.Edit{
		Font: Style.Font(),
		Keys: func(k rune, m draw.Mouse) (e duit.Event) {
			// e.Consumed = true
			return
		},
	}
	edit.Append([]byte(t))

	if n.Css("height") == "" {
		n.SetCss("height", fmt.Sprintf("%vpx", (int(n.FontHeight())*(lines+2))))
	}

	el := NewElement(b, edit, n)
	el.Changed = func(e *Element) {
		ed := e.UI.(*duitx.Box).Kids[0].UI.(*duit.Edit)

		tt, err := ed.Text()
		if err != nil {
			log.Errorf("edit changed: %v", err)
			return
		}

		e.n.SetText(string(tt))
	}

	return el
}

func (el *Element) Display() duitx.Display {
	var n *nodes.Node
	if el != nil {
		n = el.n
	}
	return duitDisplay(n)
}

func (el *Element) FlexDir() duitx.Dir {
	var n *nodes.Node
	if el != nil {
		n = el.n
	}
	return duitFlexDir(n)
}

func (el *Element) Key(dui *duit.DUI, self *duit.Kid, k rune, m draw.Mouse, orig image.Point) (r duit.Result) {
	r = el.UI.Key(dui, self, k, m, orig)

	if el.Changed != nil {
		el.Changed(el)
	}

	return
}

func (el *Element) Mouse(dui *duit.DUI, self *duit.Kid, m draw.Mouse, origM draw.Mouse, orig image.Point) (r duit.Result) {
	if m.Buttons == 4 {
		if el == nil {
			log.Infof("inspect nil element")
		} else {
			p, _ := el.n.Path()
			log.Infof("%v", p)
		}
	}

	if el == nil {
		return
	}

	x := m.Point.X
	y := m.Point.Y
	maxX := self.R.Dx()
	maxY := self.R.Dy()
	border := 1 > x || x > (maxX-1) || 1 > y || y > (maxY-1)

	oldHovered := el.Hovered
	el.Hovered = !border
	if el.Hovered != oldHovered {
		if el.n != nil {
			el.n.Hovered = el.Hovered
		}
		self.Draw = duit.Dirty
	}

	if !border {
		c := el.n.Style().Cursor()
		if c == "pointer" || el.IsLink {
			dui.Display.SwitchCursor(&draw.Cursor{
				Black: cursor,
			})
		}
	}

	if l, ok := el.UI.(*Label); ok && l != nil {
		fromLabel = l.Label
	}
	if el.n.Data() == "body" {
		if el.mouseSelect(dui, self, m, origM, orig) {
			return duit.Result{
				Consumed: true,
			}
		}
	} else if el.m.Buttons&1 == 1 && m.Buttons&1 == 0 && el.click() {
		return duit.Result{
			Consumed: true,
		}
	}

	if border {
		el.m = draw.Mouse{}
	} else {
		el.m = m
	}
	return el.UI.Mouse(dui, self, m, origM, orig)
}

func (el *Element) mouseSelect(dui *duit.DUI, self *duit.Kid, m draw.Mouse, origM draw.Mouse, orig image.Point) (consumed bool) {
	mouseDrag := m != origM
	changed := false
	if mouseDrag {
		from := origM.Point.Add(orig)
		to := m.Point.Add(orig)
		r := draw.Rectangle{
			draw.Point{from.X, from.Y},
			draw.Point{to.X, to.Y},
		}
		// make sure the same coordinates are used
		// (TODO: should be consistent in the first place)
		if rc := r.Canon(); r == rc {
			r = r.Sub(r.Min.Sub(fromLabel.Rect().Min))
		} else {
			r = rc.Sub(rc.Max.Sub(fromLabel.Rect().Max))
		}
		if !rectsSimilar(dragRect, r) {
			TraverseTree(el, func(ui duit.UI) {
				l, ok := ui.(*duitx.Label)
				if !ok {
					return
				}
				sel := l.Rect().Overlaps(r)
				if sel == l.Selected {
					return
				}
				l.Selected = sel
				changed = true
				if sel {
					selected++
				} else {
					selected--
				}
			})
			dragRect = r
		}
		if m.Buttons&2 == 2 && el.m.Buttons&2 == 0 {
			var s string
			var last *duitx.Label
			TraverseTree(el, func(ui duit.UI) {
				l, ok := ui.(*duitx.Label)
				if ok && l.Selected {
					if last != nil && l.Rect().Min.Y > last.Rect().Min.Y {
						s += "\n"
					}
					s += l.Text
					last = l
					return
				}
			})
			s = strings.TrimSpace(s)
			s = strings.TrimFunc(s, func(r rune) bool {
				return !unicode.IsGraphic(r)
			})
			s = strings.Map(func(r rune) rune {
				if unicode.IsSpace(r) && r != '\n' {
					return ' '
				}
				return r
			}, s)
			dui.WriteSnarf([]byte(s))
		}
	} else if selected > 0 && m.Buttons == 1 {
		TraverseTree(el.b.Website.UI, func(ui duit.UI) {
			l, ok := ui.(*duitx.Label)
			if ok && l.Selected {
				selected--
				changed = true
				l.Selected = false
			}
		})
		selected = 0
	}
	return changed
}

func rectsSimilar(r, rr draw.Rectangle) bool {
	deltas := []float64{
		math.Abs(float64(r.Min.X - rr.Min.X)),
		math.Abs(float64(r.Min.Y - rr.Min.Y)),
		math.Abs(float64(r.Max.X - rr.Max.X)),
		math.Abs(float64(r.Max.Y - rr.Max.Y)),
	}
	for _, d := range deltas {
		if d > float64(dui.Scale(10)) {
			return false
		}
	}
	return true
}

func (el *Element) FirstFocus(dui *duit.DUI, self *duit.Kid) *image.Point {
	// Provide custom implementation with nil check because of nil Elements.
	// (TODO: remove)
	if el == nil {
		return &image.Point{}
	}
	return el.UI.FirstFocus(dui, self)
}

func (el *Element) click() (consumed bool) {
	if el.n == nil {
		if el.Click != nil {
			e := el.Click()
			return e.Consumed
		}
		return
	}
	if ExperimentalJsInsecure && el.b != nil && el.b.js != nil {
		q := el.n.QueryRef()
		var res string
		var err error
		res, consumed, err = el.b.js.TriggerClick(q)
		if err != nil {
			log.Errorf("trigger click %v: %v", q, err)
		} else if consumed {
			offset := scroller.Offset
			el.b.Website.layout(el.b, res, ClickRelayout)
			scroller.Offset = offset
			dui.MarkLayout(dui.Top.UI)
			dui.MarkDraw(dui.Top.UI)
			dui.Render()
		}
	}

	if el.Click != nil {
		e := el.Click()
		return e.Consumed
	}

	return
}

// makeLink of el and its children
func (el *Element) makeLink(href string) {
	if href == "" || strings.HasPrefix(href, "#") || strings.HasPrefix(href, "javascript:") {
		return
	}

	u, err := el.b.LinkedUrl(href)
	if err != nil {
		log.Errorf("makeLink from %v: %v", href, err)
		return
	}
	f := el.b.SetAndLoadUrl(u)
	TraverseTree(el, func(ui duit.UI) {
		el, ok := ui.(*Element)
		if ok && el != nil {
			el.IsLink = true
			el.Click = f
			return
		}
		l, ok := ui.(*duit.Label)
		if ok && l != nil {
			l.Click = f
			return
		}
	})
}

func attr(n html.Node, key string) (val string) {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val
		}
	}
	return
}

func hasAttr(n html.Node, key string) bool {
	for _, a := range n.Attr {
		if a.Key == key {
			return true
		}
	}
	return false
}

func setAttr(n *html.Node, key, val string) {
	newAttr := html.Attribute{
		Key: key,
		Val: val,
	}
	for i, a := range n.Attr {
		if a.Key == key {
			n.Attr[i] = newAttr
			return
		}
	}
	n.Attr = append(n.Attr, newAttr)
}

func placeFunc(name string, place *duit.Place) func(self *duit.Kid, sizeAvail image.Point) {
	return func(self *duit.Kid, sizeAvail image.Point) {
		for i, kid := range place.Kids {
			el := kid.UI.(*Element)
			if i == 0 {
				kid.UI.Layout(dui, self, sizeAvail, true)
				kid.R = self.R
			} else {
				kid.UI.Layout(dui, kid, sizeAvail, true)
				if t, err := el.n.CssPx("top"); err == nil && el.n.Css("top") != "auto" {
					t = dui.Scale(t)
					kid.R.Min.Y += t
					kid.R.Max.Y += t
				} else if b, err := el.n.CssPx("bottom"); err == nil && el.n.Css("bottom") != "auto" {
					b = dui.Scale(b)
					h := kid.R.Max.X
					kid.R.Min.Y = sizeAvail.Y - b
					kid.R.Max.Y = sizeAvail.Y - h
				}
				if l, err := el.n.CssPx("left"); err == nil && el.n.Css("left") != "auto" {
					l = dui.Scale(l)
					kid.R.Max.X += l
					kid.R.Min.X += l
				} else if r, err := el.n.CssPx("right"); err == nil && el.n.Css("right") != "auto" {
					r = dui.Scale(r)
					w := kid.R.Max.X
					kid.R.Max.X = sizeAvail.X - r
					kid.R.Min.X = sizeAvail.X - w
				}
			}
		}
	}
}

// arrangeAbsolute positioned elements, if any
func arrangeAbsolute(b *Browser, n *nodes.Node, elements ...*Element) (ael *Element, ok bool) {
	absolutes := make([]*Element, 0, 1)
	other := make([]*Element, 0, len(elements))

	for _, el := range elements {
		if el.n.Css("position") == "absolute" || el.n.Css("position") == "fixed" {
			// Treating fixed like absolute
			absolutes = append(absolutes, el)
		} else {
			other = append(other, el)
		}
	}

	if len(absolutes) == 0 {
		return nil, false
	}

	// Sort by z-index
	sort.SliceStable(absolutes, func(i, j int) bool {
		zi, _ := absolutes[i].n.Style().ZIndex()
		zj, _ := absolutes[j].n.Style().ZIndex()
		return zi < zj
	})

	bg, err := dui.Display.AllocImage(image.Rect(0, 0, 10, 10), draw.ARGB32, true, 0x00000000)
	if err != nil {
		log.Fatalf("%v", err)
	}
	uis := make([]duit.UI, 0, len(other)+1)
	na := Arrange(b, n, other...)
	if na != nil {
		uis = append(uis, na)
	}
	for _, a := range absolutes {
		uis = append(uis, a)
	}
	pl := &duit.Place{
		Kids:       duit.NewKids(uis...),
		Background: bg,
	}
	pl.Place = placeFunc(n.QueryRef(), pl)

	return NewElement(b, pl, n), true
}

func Arrange(b *Browser, n *nodes.Node, elements ...*Element) *Element {
	if ael, ok := arrangeAbsolute(b, n, elements...); ok {
		return ael
	}

	ui := horizontalSeq(b, n, true, elements)
	if ui == nil {
		return nil
	}
	el := &Element{
		b:  b,
		n:  n,
		UI: ui,
	}
	n.Rectangular = el
	return el
}

func horizontalSeq(b *Browser, parent *nodes.Node, wrap bool, es []*Element) duit.UI {
	if len(es) == 0 {
		return nil
	}

	finalUis := make([]duit.UI, 0, len(es))
	for _, el := range es {
		label, isLabel := el.UI.(*duit.Label)
		if isLabel {
			tts := strings.Split(label.Text, " ")
			for _, t := range tts {
				finalUis = append(finalUis, NewElement(b, &duit.Label{
					Text: t,
					Font: label.Font,
				}, el.n))
			}
		} else {
			if el != nil {
				finalUis = append(finalUis, el)
			}
		}
	}

	box, ok := newBoxElement(parent, true, finalUis...)
	if !ok {
		return nil
	}
	return box
}

func duitDisplay(n *nodes.Node) duitx.Display {
	if n == nil {
		return duitx.InlineBlock
	}
	if n.Css("float") == "left" {
		return duitx.InlineBlock
	} else if cl := n.Css("clear"); cl == "left" || cl == "both" {
		return duitx.Block
	}
	switch n.Css("display") {
	case "inline":
		return duitx.Inline
	case "block":
		return duitx.Block
	case "flex":
		return duitx.Flex
	case "grid", "inline-grid":
		return duitx.CSSGrid
	default:
		return duitx.InlineBlock
	}
}

func duitFlexDir(n *nodes.Node) duitx.Dir {
	if n == nil {
		return 0
	}
	switch n.Css("flex-direction") {
	case "row":
		return duitx.Row
	case "column":
		return duitx.Column
	default:
		return 0
	}
}

func verticalSeq(es []*Element) duit.UI {
	if len(es) == 0 {
		return nil
	} else if len(es) == 1 {
		return es[0]
	}

	uis := make([]duit.UI, 0, len(es))
	colSpans := make([]int, 0, len(es))
	rowSpans := make([]int, 0, len(es))

	for _, e := range es {
		uis = append(uis, e)
		colSpans = append(colSpans, 1)
		rowSpans = append(rowSpans, 1)
	}

	return &duitx.Grid{
		Columns: 1,
		Rows:    len(uis),
		ColSpan: colSpans,
		RowSpan: rowSpans,
		Padding: duit.NSpace(1, duit.SpaceXY(0, 3)),
		Halign:  []duit.Halign{duit.HalignLeft},
		Valign:  []duit.Valign{duit.ValignTop},
		Kids:    duit.NewKids(uis...),
	}
}

func grep(n *html.Node, tag string) *html.Node {
	var t *html.Node

	if n.Type == html.ElementNode {
		if n.Data == tag {
			return n
		}
	}

	for c := n.FirstChild; c != nil; c = c.NextSibling {
		res := grep(c, tag)
		if res != nil {
			t = res
		}
	}

	return t
}

func NodeToBox(r int, b *Browser, n *nodes.Node) (el *Element) {
	if n.Attr("aria-hidden") == "true" || n.Attr("hidden") != "" {
		return
	}

	if n.IsDisplayNone() {
		return
	}

	if n.Type() == html.ElementNode {
		switch n.Data() {
		case "style", "script", "template":
			return
		case "input":
			t := n.Attr("type")
			if t == "" || t == "text" || t == "email" || t == "search" || t == "password" {
				return NewInputField(b, n)
			} else if t == "submit" {
				return NewSubmitButton(b, n)
			}
		case "select":
			return NewSelect(b, n)
		case "textarea":
			return NewTextArea(b, n)
		case "button":
			if t := n.Attr("type"); t == "" || t == "submit" {
				return NewSubmitButton(b, n)
			}

			btn := &duit.Button{
				Text: n.ContentString(false),
				Font: n.Font(),
			}

			return NewElement(b, btn, n)
		case "table":
			return NewTable(n).Element(r+1, b, n)
		case "picture", "img", "svg":
			return NewElement(b, NewImage(b, n), n)
		case "pre":
			return NewElement(
				b,
				NewCodeView(n.ContentString(true), n.Map),
				n,
			)
		case "li":
			var innerContent duit.UI

			if nodes.IsPureTextContent(*n) {
				t := n.ContentString(false)
				marker := getListMarker(n)
				t = marker + t
				innerContent = NewLabel(t, n)
			} else {
				return InnerNodesToBox(r+1, b, n)
			}

			return NewElement(b, innerContent, n)
		case "a":
			var href = n.Attr("href")
			var innerContent duit.UI
			if nodes.IsPureTextContent(*n) {
				innerContent = NewLabel(
					n.ContentString(false),
					n,
				)
			} else {
				innerContent = InnerNodesToBox(r+1, b, n)
			}
			if innerContent == nil {
				return nil
			}
			el := NewElement(b, innerContent, n)
			el.makeLink(href)
			return el
		case "noscript":
			if ExperimentalJsInsecure || !EnableNoScriptTag {
				return
			}
			fallthrough
		default:
			return InnerNodesToBox(r+1, b, n)
		}
	} else if n.Type() == html.TextNode {
		// Skip text nodes that are children of script, style, or template tags
		if parent := n.ParentNode(); parent != nil {
			switch parent.Data() {
			case "script", "style", "template":
				// Don't render text inside script, style, or template tags
				return nil
			}
		}
		// Leaf text object

		if text := n.ContentString(false); text != "" {
			ui := NewLabel(text, n)

			return NewElement(b, ui, n)
		}
	}

	return
}

func isWrapped(n *nodes.Node) bool {
	isText := nodes.IsPureTextContent(*n)
	isCTag := false
	for _, t := range []string{"span", "i", "b", "tt"} {
		if n.Data() == t {
			isCTag = true
		}
	}
	return ((isCTag && n.IsInline()) || n.Type() == html.TextNode) && isText
}

func InnerNodesToBox(r int, b *Browser, n *nodes.Node) *Element {
	items := n.CBItemsWithWhitespace()
	els := make([]*Element, 0, len(items))

	inlineSibling := func(c *nodes.Node) bool {
		if c == nil || c.IsDisplayNone() {
			return false
		}
		if c.Type() == html.TextNode {
			return strings.TrimSpace(c.ContentString(false)) != ""
		}
		if c.Type() != html.ElementNode {
			return false
		}
		d := strings.TrimSpace(c.Css("display"))
		if d == "" {
			return c.IsInline()
		}
		return d == "inline" || d == "inline-block" || d == "inline-flex"
	}
	spaceElement := func(c *nodes.Node) *Element {
		return &Element{
			b: b,
			UI: &duitx.Label{
				Text:       " ",
				Font:       c.Font(),
				WhiteSpace: "pre",
			},
			n: c,
		}
	}
	hasPrevInline := func(idx int) bool {
		return idx > 0 && inlineSibling(items[idx-1])
	}
	hasNextInline := func(idx int) bool {
		return idx+1 < len(items) && inlineSibling(items[idx+1])
	}
	parentPrevInline := func() bool {
		p := n.ParentNode()
		if p == nil {
			return false
		}
		for s := n.PrevSibling(); s != nil; s = s.PrevSibling() {
			if s.Type() == html.CommentNode {
				continue
			}
			return inlineSibling(s)
		}
		return false
	}
	parentNextInline := func() bool {
		p := n.ParentNode()
		if p == nil {
			return false
		}
		for s := n.NextSibling(); s != nil; s = s.NextSibling() {
			if s.Type() == html.CommentNode {
				continue
			}
			return inlineSibling(s)
		}
		return false
	}

	for idx, c := range items {
		if c.IsDisplayNone() {
			continue
		}
		if c.Type() == html.TextNode {
			raw := c.Text
			prevOK := hasPrevInline(idx) || (idx == 0 && parentPrevInline())
			nextOK := hasNextInline(idx) || (idx+1 == len(items) && parentNextInline())
			if strings.TrimSpace(raw) == "" {
				if prevOK && nextOK {
					els = append(els, spaceElement(c))
				}
				continue
			}
			leading := len(raw) > 0 && unicode.IsSpace(rune(raw[0]))
			trailing := len(raw) > 0 && unicode.IsSpace(rune(raw[len(raw)-1]))
			if leading && prevOK {
				els = append(els, spaceElement(c))
			}
			ls := NewText(b, c.Content(false), c)
			els = append(els, ls...)
			if trailing && nextOK {
				els = append(els, spaceElement(c))
			}
			continue
		}
		if isWrapped(c) {
			ls := NewText(b, c.Content(false), c)
			if c.Type() == html.ElementNode && len(ls) > 0 {
				if el := NewElement(b, horizontalSeq(b, c, true, ls), c); el != nil {
					els = append(els, el)
					continue
				}
			}
			els = append(els, ls...)
		} else if nodes.IsPureTextContent(*n) && n.IsInline() {
			// Handle text wrapped in unwrappable tags like p, div, ...
			ls := NewText(b, c.Content(false), items[0])
			if len(ls) == 0 {
				continue
			}
			el := NewElement(b, horizontalSeq(b, c, true, ls), c)
			if el == nil {
				continue
			}
			els = append(els, el)
		} else if el := NodeToBox(r+1, b, c); el != nil {
			els = append(els, el)
		}
	}

	if len(els) == 0 {
		return nil
	}

	return Arrange(b, n, els...)
}

func TraverseTree(ui duit.UI, f func(ui duit.UI)) {
	traverseTree(0, ui, f)
}

func traverseTree(r int, ui duit.UI, f func(ui duit.UI)) {
	if ui == nil {
		panic("null")
	}
	f(ui)
	switch v := ui.(type) {
	case nil:
		panic("null")
	case *duitx.Scroll:
		traverseTree(r+1, v.Kid.UI, f)
	case *duitx.Box:
		for _, kid := range v.Kids {
			traverseTree(r+1, kid.UI, f)
		}
	case *Element:
		if v == nil {
			// TODO: repair?!
			//panic("null element")
			return
		}
		traverseTree(r+1, v.UI, f)
	case *duitx.Grid:
		for _, kid := range v.Kids {
			traverseTree(r+1, kid.UI, f)
		}
	case *duit.Image:
	case *duit.Label, *duitx.Label:
	case *Label:
		traverseTree(r+1, v.Label, f)
	case *Image:
		traverseTree(r+1, v.Image, f)
	case *duit.Field:
	case *duit.Edit:
	case *duit.Button:
	case *duit.List:
	case *duit.Place:
		for _, kid := range v.Kids {
			traverseTree(r+1, kid.UI, f)
		}
	case *duit.Box:
		for _, kid := range v.Kids {
			traverseTree(r+1, kid.UI, f)
		}
	case *duit.Scroll:
		if v.Kid.UI != nil {
			traverseTree(r+1, v.Kid.UI, f)
		}
	case *SubmitButton:
		traverseTree(r+1, v.Button, f)
	case *CodeView:
	case *FlexBox:
		traverseTree(r+1, v.UI, f)
	case *GridBox:
		traverseTree(r+1, v.UI, f)
	default:
		if v == nil {
			return
		}
		panic(fmt.Sprintf("unknown: %T %+v", v, v))
	}
}

func PrintTree(ui duit.UI) {
	if log.Debug && debugPrintHtml {
		printTree(0, ui)
	}
}

func printTree(r int, ui duit.UI) {
	for i := 0; i < r; i++ {
		fmt.Printf("  ")
	}
	if ui == nil {
		fmt.Printf("ui=nil\n")
		return
	}
	switch v := ui.(type) {
	case nil:
		fmt.Printf("v=nil\n")
		return
	case *duit.Scroll:
		fmt.Printf("duit.Scroll\n")
		printTree(r+1, v.Kid.UI)
	case *duitx.Box:
		fmt.Printf("Box\n")
		for _, kid := range v.Kids {
			printTree(r+1, kid.UI)
		}
	case *Element:
		if v == nil {
			fmt.Printf("v:*Element=nil\n")
			return
		}
		fmt.Printf("Element\n")
		printTree(r+1, v.UI)
	case *duitx.Grid:
		fmt.Printf("Grid %vx%v\n", len(v.Kids)/v.Columns, v.Columns)
		for _, kid := range v.Kids {
			printTree(r+1, kid.UI)
		}
	case *duit.Image:
		fmt.Printf("Image %v\n", v)
	case *duit.Label:
		t := v.Text
		if len(t) > 20 {
			t = t[:15] + "..."
		}
		fmt.Printf("Label %v\n", t)
	case *Label:
		t := v.Text
		if len(t) > 20 {
			t = t[:15] + "..."
		}
		fmt.Printf("Label %v\n", t)
	default:
		fmt.Printf("%+v\n", v)
	}
}

type Browser struct {
	ctx    context.Context
	cancel context.CancelFunc

	history.History
	dui      *duit.DUI
	js       *js.JS
	fs       *fs.FS
	Website  *Website
	loading  bool
	client   *http.Client
	Download func(res chan *string)
	LocCh    chan string
	StatusCh chan string
	DrawCh   chan struct{}
	opener   mycel.Fetcher
}

var Headless = false

func NewBrowser(_dui *duit.DUI, initUrl string) (b *Browser) {
	home, err := os.UserHomeDir()
	if err != nil {
		log.Fatalf("failed to get home directory: %v", err)
	}
	cookiePath := filepath.Join(home, ".mycel", "storage", "cookies.tab")
	key, err := getOrCreateCookieKey()
	if err != nil {
		log.Fatalf("failed to get storage key: %v", err)
	}

	jar, err := NewLibtabCookieJar(cookiePath, key)
	if err != nil {
		log.Fatalf("%v", err)
	}
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.MaxIdleConns = 10
	tr.MaxConnsPerHost = 6
	tr.MaxIdleConnsPerHost = 6
	b = &Browser{
		client: &http.Client{
			Jar:       jar,
			Transport: tr,
		},
		dui:      _dui,
		fs:       fs.New(),
		LocCh:    make(chan string, 10),
		StatusCh: make(chan string, 10),
		DrawCh:   make(chan struct{}, 10),
	}
	b.Website = &Website{b: b}
	u, err := url.Parse(initUrl)
	if err != nil {
		log.Fatalf("parse: %v", err)
	}
	b.History.Push(u, 0)
	b.Website.UI = &duit.Label{}
	style.SetFetcher(b)

	if _dui != nil {
		dui = _dui
		dui.Background, err = dui.Display.AllocImage(image.Rect(0, 0, 10, 10), draw.ARGB32, true, 0x00000000)
		if err != nil {
			log.Fatalf("%v", err)
		}
		display = dui.Display
	}
	b.LoadUrl(u, true)

	if ExperimentalJsInsecure {
		b.fs.Client = &http.Client{}
		b.fs.Fetcher = b
	}
	go b.fs.Srv9p()

	return
}

func (b *Browser) LinkedUrl(addr string) (a *url.URL, err error) {
	log.Printf("LinkedUrl: addr=%v, b.URL=%v", addr, b.URL())
	if strings.HasPrefix(addr, "//") {
		addr = b.URL().Scheme + ":" + addr
	} else if strings.HasPrefix(addr, "/") {
		addr = b.URL().Scheme + "://" + b.URL().Host + addr
	} else if !strings.HasPrefix(addr, "http") {
		if strings.HasSuffix(b.URL().Path, "/") {
			addr = "/" + b.URL().Path + addr
		} else {
			m := strings.LastIndex(b.URL().Path, "/")
			if m > 0 {
				folder := b.URL().Path[0:m]
				addr = "/" + folder + "/" + addr
			} else {
				addr = "/" + addr
			}
		}
		addr = strings.ReplaceAll(addr, "//", "/")
		addr = b.URL().Scheme + "://" + b.URL().Host + addr
	}
	return url.Parse(addr)
}

func (b *Browser) Origin() *url.URL {
	return b.History.URL()
}

func (b *Browser) Cookie() string {
	if b.client.Jar == nil {
		return ""
	}
	u := b.URL()
	if u == nil {
		return ""
	}
	cookies := b.client.Jar.Cookies(u)
	var s []string
	for _, c := range cookies {
		s = append(s, c.Name+"="+c.Value)
	}
	return strings.Join(s, "; ")
}

func (b *Browser) SetCookie(s string) {
	if b.client.Jar == nil {
		return
	}
	u := b.URL()
	if u == nil {
		return
	}
	header := http.Header{"Set-Cookie": {s}}
	resp := &http.Response{Header: header}
	cookies := resp.Cookies()
	b.client.Jar.SetCookies(u, cookies)
}

func (b *Browser) Back() (e duit.Event) {
	if !b.loading {
		b.History.Back()
		u := b.History.URL()
		b.LocCh <- u.String()
		b.LoadUrl(u, false)
	}
	e.Consumed = true
	return
}

func (b *Browser) Forward() (e duit.Event) {
	if !b.loading {
		b.History.Forward()
		u := b.History.URL()
		b.LocCh <- u.String()
		b.LoadUrl(u, false)
	}
	e.Consumed = true
	return
}

func (b *Browser) SetAndLoadUrl(u *url.URL) func() duit.Event {
	return func() duit.Event {
		// Stop updating existing widgets
		if scroller != nil {
			scroller.Free()
			scroller = nil
		}
		b.showBodyMessage("")

		if !b.loading {
			b.LocCh <- u.String()
			b.LoadUrl(u, true)
		}

		return duit.Event{
			Consumed: true,
		}
	}
}

func (b *Browser) Ctx() context.Context {
	return b.ctx
}

func (b *Browser) Cancel() {
	b.cancel()
}

func (b *Browser) Loading() bool {
	return b.loading
}

func (b *Browser) showBodyMessage(msg string) {
	b.Website.UI = &duit.Label{
		Text: msg,
		Font: style.Map{}.Font(),
	}
	dui.MarkLayout(dui.Top.UI)
	dui.MarkDraw(dui.Top.UI)
	dui.Render()
}

// LoadUrl after from location field,
func (b *Browser) LoadUrl(url *url.URL, pushHistory bool) (e duit.Event) {
	if b.cancel != nil {
		b.cancel()
	}
	b.ctx, b.cancel = context.WithCancel(context.Background())
	b.loading = true
	go b.loadUrl(url, pushHistory)
	e.Consumed = true

	return
}

func (b *Browser) loadUrl(url *url.URL, pushHistory bool) {
	b.StatusCh <- fmt.Sprintf("Load %v...", url)
	buf, contentType, err := b.get(url, pushHistory)
	if err != nil {
		log.Errorf("error loading %v: %v", url, err)
		if er := errors.Unwrap(err); er != nil {
			err = er
		}
		b.showBodyMessage(err.Error())
		b.loading = false
		return
	}
	if contentType.IsHTML() || contentType.IsPlain() || contentType.IsEmpty() {
		b.render(contentType, buf)
	} else {
		res := make(chan *string, 1)
		b.Download(res)

		log.Infof("Download unhandled content type: %v", contentType)

		fn := <-res

		if fn != nil && *fn != "" {
			log.Infof("Download to %v", *fn)
			f, _ := os.Create(*fn)
			f.Write(buf)
			f.Close()
		}
		if dui != nil {
			dui.Call <- func() {
				b.loading = false
			}
		} else {
			b.loading = false
		}
	}
}

func (b *Browser) render(ct mycel.ContentType, buf []byte) {
	log.Printf("Empty some cache...")
	cache.Tidy()

	// Free all old image cache entries before replacing
	for src, img := range imageCache {
		img.Free()
		delete(imageCache, src)
	}
	imageCache = make(map[string]*draw.Image)

	// Free all old color cache entries before replacing
	for c, img := range colorCache {
		img.Free()
		delete(colorCache, c)
	}
	colorCache = make(map[draw.Color]*draw.Image)

	// Also clear the style package's color cache
	style.ClearColorCache()

	// Clear font cache too (fonts are opened per-page, stale refs accumulate)
	style.ClearFontCache()

	b.Website.ContentType = ct
	htm := ct.Utf8(buf)
	b.Website.layout(b, htm, InitialLayout)

	if dui != nil {
		log.Printf("Render...")
		dui.Call <- func() {
			TraverseTree(b.Website.UI, func(ui duit.UI) {
				// just checking for nil elements. That would be a bug anyway and it's better
				// to notice it before it gets rendered

				if ui == nil {
					panic("nil")
				}
			})
			PrintTree(b.Website.UI)
			if scroller != nil {
				scroller.Offset = b.History.Scroll()
			}
			dui.MarkLayout(dui.Top.UI)
			dui.MarkDraw(dui.Top.UI)
			dui.Render()
			b.loading = false
		}
		log.Printf("Rendering done")
	} else {
		log.Printf("Headless render done")
		b.loading = false
	}
}

func (b *Browser) Get(uri *url.URL) (buf []byte, contentType mycel.ContentType, err error) {
	c, ok := cache.Get(uri.String())
	if ok {
		log.Printf("use %v from cache", uri)
	} else {
		c.Addr = uri.String()
		c.Buf, c.ContentType, err = b.get(uri, false)
		if err == nil {
			cache.Set(c)
		}
	}

	return c.Buf, c.ContentType, err
}

func (b *Browser) get(uri *url.URL, pushHistory bool) (buf []byte, contentType mycel.ContentType, err error) {
	log.Infof("Get %v", uri.String())

	// Handle file:// protocol
	if uri.Scheme == "file" {
		buf, err = ioutil.ReadFile(uri.Path)
		if err != nil {
			return nil, mycel.ContentType{}, fmt.Errorf("error reading file %v: %w", uri.Path, err)
		}

		// Detect content type from file extension
		mimeType := "text/html"
		if strings.HasSuffix(strings.ToLower(uri.Path), ".css") {
			mimeType = "text/css"
		} else if strings.HasSuffix(strings.ToLower(uri.Path), ".js") {
			mimeType = "application/javascript"
		} else if strings.HasSuffix(strings.ToLower(uri.Path), ".json") {
			mimeType = "application/json"
		} else if strings.HasSuffix(strings.ToLower(uri.Path), ".png") {
			mimeType = "image/png"
		} else if strings.HasSuffix(strings.ToLower(uri.Path), ".jpg") || strings.HasSuffix(strings.ToLower(uri.Path), ".jpeg") {
			mimeType = "image/jpeg"
		} else if strings.HasSuffix(strings.ToLower(uri.Path), ".gif") {
			mimeType = "image/gif"
		}

		contentType, err = mycel.NewContentType(mimeType, uri)
		if err == nil {
			contentType.DetectEncoding(buf)
		}
		log.Infof("Loaded file %v (%d bytes, %v)", uri.Path, len(buf), mimeType)
		return buf, contentType, nil
	}

	// HTTP/HTTPS handling
	req, err := http.NewRequestWithContext(b.ctx, "GET", uri.String(), nil)
	if err != nil {
		return
	}
	req.Header.Add("User-Agent", UserAgent)
	resp, err := b.client.Do(req)
	if err != nil {
		return nil, mycel.ContentType{}, fmt.Errorf("error loading %v: %w", uri, err)
	}
	defer resp.Body.Close()
	buf, err = ioutil.ReadAll(resp.Body)
	if err != nil {
		return nil, mycel.ContentType{}, fmt.Errorf("error reading")
	}
	contentType, err = mycel.NewContentType(resp.Header.Get("Content-Type"), resp.Request.URL)
	contentType.DetectEncoding(buf)
	if pushHistory {
		of := 0
		if scroller != nil {
			of = scroller.Offset
		}
		b.History.Push(resp.Request.URL, of)
		log.Printf("b.History is now %s", b.History.String())
		b.LocCh <- b.URL().String()
	}
	return
}

func (b *Browser) PostForm(uri *url.URL, data url.Values) (buf []byte, contentType mycel.ContentType, err error) {
	b.StatusCh <- "Posting..."
	fb := strings.NewReader(escapeValues(b.Website.ContentType, data).Encode())
	req, err := http.NewRequestWithContext(b.ctx, "POST", uri.String(), fb)
	if err != nil {
		return
	}
	req.Header.Add("User-Agent", UserAgent)
	req.Header.Set("Content-Type", fmt.Sprintf("application/x-www-form-urlencoded; charset=%v", b.Website.Charset()))
	resp, err := b.client.Do(req)
	if err != nil {
		return nil, mycel.ContentType{}, fmt.Errorf("error loading %v: %w", uri, err)
	}
	defer resp.Body.Close()
	b.History.Push(resp.Request.URL, scroller.Offset)
	buf, err = ioutil.ReadAll(resp.Body)
	if err != nil {
		return nil, mycel.ContentType{}, fmt.Errorf("error reading")
	}
	contentType, err = mycel.NewContentType(resp.Header.Get("Content-Type"), resp.Request.URL)
	contentType.DetectEncoding(buf)
	return
}

func (b *Browser) Fetch(method string, u *url.URL, body []byte, headers map[string]string) (buf []byte, contentType mycel.ContentType, status int, statusText string, err error) {
	log.Infof("Fetch %v %v", method, u.String())

	// Handle file:// protocol
	if u.Scheme == "file" {
		if method != "GET" && method != "" {
			err = fmt.Errorf("file:// protocol only supports GET method")
			status = 405
			statusText = "Method Not Allowed"
			return
		}

		filePath := u.Path
		buf, err = ioutil.ReadFile(filePath)
		if err != nil {
			status = 404
			statusText = "Not Found"
			err = fmt.Errorf("error reading file %v: %w", filePath, err)
			return
		}

		// Detect content type from file extension
		mimeType := "text/html"
		if strings.HasSuffix(strings.ToLower(filePath), ".css") {
			mimeType = "text/css"
		} else if strings.HasSuffix(strings.ToLower(filePath), ".js") {
			mimeType = "application/javascript"
		} else if strings.HasSuffix(strings.ToLower(filePath), ".json") {
			mimeType = "application/json"
		} else if strings.HasSuffix(strings.ToLower(filePath), ".xml") {
			mimeType = "application/xml"
		} else if strings.HasSuffix(strings.ToLower(filePath), ".png") {
			mimeType = "image/png"
		} else if strings.HasSuffix(strings.ToLower(filePath), ".jpg") || strings.HasSuffix(strings.ToLower(filePath), ".jpeg") {
			mimeType = "image/jpeg"
		} else if strings.HasSuffix(strings.ToLower(filePath), ".gif") {
			mimeType = "image/gif"
		} else if strings.HasSuffix(strings.ToLower(filePath), ".svg") {
			mimeType = "image/svg+xml"
		}

		contentType, err = mycel.NewContentType(mimeType, u)
		if err == nil {
			contentType.DetectEncoding(buf)
		}
		status = 200
		statusText = "OK"
		log.Infof("Loaded file %v (%d bytes, %v)", filePath, len(buf), mimeType)
		return
	}

	// HTTP/HTTPS handling
	var bodyReader io.Reader
	if body != nil {
		bodyReader = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(b.ctx, method, u.String(), bodyReader)
	if err != nil {
		return
	}
	req.Header.Add("User-Agent", UserAgent)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := b.client.Do(req)
	if err != nil {
		err = fmt.Errorf("error loading %v: %w", u, err)
		return
	}
	defer resp.Body.Close()
	buf, err = ioutil.ReadAll(resp.Body)
	if err != nil {
		err = fmt.Errorf("error reading")
		return
	}
	contentType, err = mycel.NewContentType(resp.Header.Get("Content-Type"), resp.Request.URL)
	contentType.DetectEncoding(buf)
	status = resp.StatusCode
	statusText = strings.TrimPrefix(resp.Status, strconv.Itoa(resp.StatusCode)+" ")
	// resp.Status usually includes the code, e.g. "200 OK". We want just "OK" if possible,
	// but XHR statusText is just the status line without the code.
	// Actually, http.Response.Status is "200 OK".
	if parts := strings.SplitN(resp.Status, " ", 2); len(parts) > 1 {
		statusText = parts[1]
	}

	return
}
func createRoundedMask(dui *duit.DUI, r image.Rectangle, tl, tr, br, bl int, alpha int) *draw.Image {
	mask, err := dui.Display.AllocImage(r, draw.GREY8, true, draw.Transparent)
	if err != nil {
		return nil
	}

	color := draw.Color(alpha<<24 | alpha<<16 | alpha<<8 | alpha)
	white, _ := dui.Display.AllocImage(image.Rect(0, 0, 1, 1), draw.GREY8, true, color)
	if white == nil {
		mask.Free()
		return nil
	}
	defer white.Free()

	// scaling of radii is also handled in box.go, but we do it here for the mask too
	scaleRadii(r.Dx(), r.Dy(), &tl, &tr, &br, &bl)

	// Central horizontal strip
	h := r.Min.Y + maximum(tl, tr)
	h2 := r.Max.Y - maximum(bl, br)
	if h < h2 {
		mask.Draw(image.Rect(r.Min.X, h, r.Max.X, h2), white, nil, image.ZP)
	}

	// Top middle strip
	if r.Min.X+tl < r.Max.X-tr {
		mask.Draw(image.Rect(r.Min.X+tl, r.Min.Y, r.Max.X-tr, h), white, nil, image.ZP)
	}

	// Bottom middle strip
	if r.Min.X+bl < r.Max.X-br {
		mask.Draw(image.Rect(r.Min.X+bl, h2, r.Max.X-br, r.Max.Y), white, nil, image.ZP)
	}

	// Vertical side strips
	if tl > 0 || bl > 0 {
		leftWidth := maximum(tl, bl)
		mask.Draw(image.Rect(r.Min.X, r.Min.Y+tl, r.Min.X+leftWidth, r.Max.Y-bl), white, nil, image.ZP)
	}
	if tr > 0 || br > 0 {
		rightWidth := maximum(tr, br)
		mask.Draw(image.Rect(r.Max.X-rightWidth, r.Min.Y+tr, r.Max.X, r.Max.Y-br), white, nil, image.ZP)
	}

	// Corners
	if tl > 0 {
		mask.FillArc(r.Min.Add(image.Pt(tl, tl)), tl, tl, white, image.ZP, 180, 90)
	}
	if tr > 0 {
		mask.FillArc(image.Pt(r.Max.X-tr, r.Min.Y+tr), tr, tr, white, image.ZP, 270, 90)
	}
	if br > 0 {
		mask.FillArc(r.Max.Sub(image.Pt(br, br)), br, br, white, image.ZP, 0, 90)
	}
	if bl > 0 {
		mask.FillArc(image.Pt(r.Min.X+bl, r.Max.Y-bl), bl, bl, white, image.ZP, 90, 90)
	}

	return mask
}

func scaleRadii(w, h int, tl, tr, br, bl *int) {
	f := 1.0
	if *tl+*tr > w {
		f = math.Min(f, float64(w)/float64(*tl+*tr))
	}
	if *bl+*br > w {
		f = math.Min(f, float64(w)/float64(*bl+*br))
	}
	if *tl+*bl > h {
		f = math.Min(f, float64(h)/float64(*tl+*bl))
	}
	if *tr+*br > h {
		f = math.Min(f, float64(h)/float64(*tr+*br))
	}
	if f < 1.0 {
		*tl = int(float64(*tl) * f)
		*tr = int(float64(*tr) * f)
		*br = int(float64(*br) * f)
		*bl = int(float64(*bl) * f)
	}
}

func maximum(a, b int) int {
	if a > b {
		return a
	}
	return b
}

// OpenWindow supports window.open for WPT tests.
func (b *Browser) OpenWindow(u string) (mycel.Fetcher, error) {
	// When headless, ui is nil. NewBrowser handles it.
	newB := NewBrowser(nil, u)
	newB.SetOpener(b)
	// Start a goroutine to drain the new browser's channels as there is no UI loop
	go func() {
		for {
			select {
			case <-newB.LocCh:
			case <-newB.StatusCh:
			}
		}
	}()
	return newB, nil
}

func (b *Browser) Navigate(u string) {
	p, err := url.Parse(u)
	if err != nil {
		log.Errorf("Navigate: %v", err)
		return
	}
	b.LoadUrl(p, true)
}

func (b *Browser) PostMessage(msg interface{}, origin string) {
	if b.js != nil {
		log.Infof("PostMessage: %v from %v", msg, origin)
		b.js.DispatchMessage(msg, origin, nil)
	}
}

func (b *Browser) SetOpener(f mycel.Fetcher) {
	b.opener = f
}

func (b *Browser) GetOpener() mycel.Fetcher {
	return b.opener
}
func (b *Browser) Close() error {
	return nil
}

func checkPseudo(b *Browser, n *nodes.Node, name string) duit.UI {
	if pseudo, ok := n.Style().Pseudo(name); ok {
		content := pseudo.RawCss("content")
		if content == "" || content == "none" {
			return nil
		}

		// Remove quotes
		if len(content) >= 2 && (content[0] == '"' || content[0] == '\'') {
			content = content[1 : len(content)-1]
		}

		// Create synthetic node
		// We need a proper way to create a node that isn't in the global tree
		// but has styles.
		// Since nodes.Node relies on global map for styles if using FetchNodeMap,
		// but here we have the map.
		// We need to inject this map into the node.
		// However, styling lookups in nodes.Node mostly use n.Style().
		// We can create a node and set its style manually/override it?
		// nodes.Node struct doesn't have SetStyle.
		// But newBoxElement uses n.Style().

		// Workaround: We can't easily create a full Node with attached styles without
		// significant changes to Nodes package or creating a "VirtualNode".
		// But, we can create a Text node if content is text.
		// For now, let's support text content via a simple label.

		return NewLabel(content, n)
	}
	return nil
}
