package style

import (
	"fmt"
	"image"
	"strings"

	"9fans.net/go/draw"
	"github.com/psilva261/mycel"
	"github.com/psilva261/mycel/img"
	log "github.com/psilva261/mycel/logger"
)

var colorCache = make(map[draw.Color]*draw.Image)
var backgroundImageCache = make(map[string]*draw.Image)
var fetcher mycel.Fetcher

func ClearColorCache() {
	for _, img := range colorCache {
		img.Free()
	}
	colorCache = make(map[draw.Color]*draw.Image)
	for _, img := range backgroundImageCache {
		img.Free()
	}
	backgroundImageCache = make(map[string]*draw.Image)
}

// colorImage returns a cached 1-color draw image. Reusing these avoids
// allocating (and leaking) an image on every layout/draw pass.
func colorImage(c draw.Color) *draw.Image {
	if i, ok := colorCache[c]; ok {
		return i
	}
	if dui == nil {
		return nil
	}
	i, err := dui.Display.AllocImage(image.Rect(0, 0, 10, 10), draw.ARGB32, true, c)
	if err != nil {
		log.Errorf("alloc img: %v", err)
		return nil
	}
	colorCache[c] = i
	return i
}

func SetFetcher(f mycel.Fetcher) {
	fetcher = f
}

var TextNode = Map{
	Declarations: map[string]Declaration{
		"display": Declaration{
			Prop: "display",
			Val:  "inline",
		},
	},
}

func (cs Map) BoxBackground() (i *draw.Image, err error) {
	if bgImg := cs.backgroundImage(); bgImg != nil {
		return bgImg, nil
	}

	if bgImg := cs.BackgroundGradient(); bgImg != nil {
		return bgImg, nil
	}

	bgColor, ok := cs.BackgroundColor()
	if !ok {
		return nil, nil
	}

	i, ok = colorCache[bgColor]
	if !ok {
		i = colorImage(bgColor)
		if i == nil {
			return nil, nil
		}
	}
	return i, nil
}

func (cs Map) BackgroundColor() (c draw.Color, ok bool) {
	d, ok := cs.Declarations["background-color"]
	if ok {
		c, ok = ColorHex(&cs, d.Val)
		if !ok {
			return
		}
		return c, true
	}
	d, ok = cs.Declarations["background"]
	if ok {
		for _, part := range strings.Split(d.Val, " ") {
			part = strings.TrimSpace(part)
			if part == "" {
				continue
			}
			c, ok = ColorHex(&cs, part)
			if ok {
				return c, true
			}
		}
	}
	return
}

// BackgroundGradient is a stub implemention right now (TODO: real gradient images)
func (cs Map) BackgroundGradient() *draw.Image {
	c, ok := cs.backgroundGradient()
	if !ok {
		return nil
	}
	// Small solid image for now representing the gradient
	return colorImage(c)
}

func (cs Map) backgroundGradient() (c draw.Color, ok bool) {
	d, ok := cs.Declarations["background"]
	if !ok {
		d, ok = cs.Declarations["background-image"]
	}
	if !ok {
		return
	}
	v := strings.TrimSpace(d.Val)
	v = cs.ResolveVars(v)

	if strings.Contains(v, "linear-gradient(") {
		from := strings.Index(v, "linear-gradient(")
		v = v[from+len("linear-gradient("):]
		// Find matching closing paren
		depth := 1
		end := -1
		for i := 0; i < len(v); i++ {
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
		if end == -1 {
			return c, false
		}
		v = v[:end]
	} else {
		return c, false
	}

	var args []string
	var start int
	depth := 0
	for i := 0; i < len(v); i++ {
		switch v[i] {
		case '(':
			depth++
		case ')':
			depth--
		case ',':
			if depth == 0 {
				args = append(args, v[start:i])
				start = i + 1
			}
		}
	}
	args = append(args, v[start:])

	colors := make([]draw.Color, 0)
	for _, arg := range args {
		arg = strings.TrimSpace(arg)
		if strings.HasPrefix(arg, "to ") || strings.Contains(arg, "deg") {
			continue
		}
		// Extract color from "color [stop]"
		parts := strings.Split(arg, " ")
		cStr := parts[0]
		if strings.HasPrefix(cStr, "rgb") || strings.HasPrefix(cStr, "hsl") {
			if end := strings.Index(arg, ")"); end >= 0 {
				cStr = arg[:end+1]
			}
		}

		if col, ok := ColorHex(&cs, cStr); ok {
			colors = append(colors, col)
		}
	}

	if len(colors) >= 2 {
		return linearGradient(colors[0], colors[1], 0.5, 0, 1), true
	} else if len(colors) == 1 {
		return colors[0], true
	}
	return
}

func linearGradient(from, to draw.Color, x, y, xmax float64) (c draw.Color) {
	fr, fg, fb, fa := from.RGBA()
	tr, tg, tb, ta := to.RGBA()
	d := x / xmax
	r := uint32(float64(fr) + d*float64(tr-fr))
	g := uint32(float64(fg) + d*float64(tg-fg))
	b := uint32(float64(fb) + d*float64(tb-fb))
	a := uint32(float64(fa) + d*float64(ta-fa))
	cc := (r / 256) << 24
	cc = cc | ((g / 256) << 16)
	cc = cc | ((b / 256) << 8)
	cc = cc | (a / 256)
	return draw.Color(cc)
}

func backgroundImageUrl(decl Declaration) (url string, ok bool) {
	if v := decl.Val; strings.Contains(v, "url(") && strings.Contains(v, ")") {
		v = strings.ReplaceAll(v, `"`, "")
		v = strings.ReplaceAll(v, `'`, "")
		from := strings.Index(v, "url(")
		if from < 0 {
			log.Printf("bg img: no url: %v", v)
			return
		}
		from += len("url(")
		imgUrl := v[from:]
		to := strings.Index(imgUrl, ")")
		if to < 0 {
			log.Printf("bg img: no ): %v", v)
			return
		}
		imgUrl = imgUrl[:to]
		return imgUrl, true
	} else {
		return
	}
}

func (cs Map) backgroundImage() (i *draw.Image) {
	decl, ok := cs.Declarations["background-image"]
	if !ok {
		decl, ok = cs.Declarations["background"]
	}

	if ok {
		imgUrl, ok := backgroundImageUrl(decl)
		if !ok {
			return
		}

		w := cs.Width()
		h := cs.Height()

		key := fmt.Sprintf("%s|%d|%d", imgUrl, w, h)
		if cached, ok := backgroundImageCache[key]; ok {
			return cached
		}

		var err error
		i, err = img.Load(dui, fetcher, imgUrl, 0, w, h, true)
		if err != nil {
			log.Errorf("bg img load %v: %v", imgUrl, err)
			return
		}
		if i != nil && dui != nil {
			backgroundImageCache[key] = i
		}
	}
	return
}
