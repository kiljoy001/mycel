package layout

import (
	"image"
	"math"
	"strconv"
	"strings"

	"github.com/psilva261/mycel/nodes"
)

// mat4 is a row-vector 4x4 transform matrix. Points are transformed as
// [x y z 1] * M, then divided by w.
type mat4 [4][4]float64

func identity4() mat4 {
	return mat4{
		{1, 0, 0, 0},
		{0, 1, 0, 0},
		{0, 0, 1, 0},
		{0, 0, 0, 1},
	}
}

func (m mat4) mul(n mat4) mat4 {
	var r mat4
	for i := 0; i < 4; i++ {
		for j := 0; j < 4; j++ {
			sum := 0.0
			for k := 0; k < 4; k++ {
				sum += m[i][k] * n[k][j]
			}
			r[i][j] = sum
		}
	}
	return r
}

func (m mat4) point(x, y, z float64) (float64, float64) {
	tx := x*m[0][0] + y*m[1][0] + z*m[2][0] + m[3][0]
	ty := x*m[0][1] + y*m[1][1] + z*m[2][1] + m[3][1]
	tw := x*m[0][3] + y*m[1][3] + z*m[2][3] + m[3][3]
	if tw != 0 && tw != 1 {
		tx /= tw
		ty /= tw
	}
	return tx, ty
}

// parseTransformMatrix returns the local transform for n. Percentages in
// translations resolve against the border box size.
func parseTransformMatrix(n *nodes.Node, w, h float64) (mat4, bool) {
	if n == nil {
		return identity4(), false
	}
	raw := strings.TrimSpace(n.Css("transform"))
	if raw == "" || strings.EqualFold(raw, "none") {
		return identity4(), false
	}
	m := identity4()
	for _, fn := range parseFunctions(raw) {
		name := strings.ToLower(fn.name)
		args := fn.args
		num := func(i int, ref float64) float64 {
			if i >= len(args) {
				return 0
			}
			v := strings.TrimSpace(args[i])
			if strings.HasSuffix(v, "%") {
				if f, err := strconv.ParseFloat(strings.TrimSuffix(v, "%"), 64); err == nil {
					return f * ref / 100
				}
				return 0
			}
			if f, _, err := parseCSSLength(n, v); err == nil {
				return f
			}
			if f, err := strconv.ParseFloat(v, 64); err == nil {
				return f
			}
			return 0
		}
		unit := func(i int) float64 {
			if i >= len(args) {
				return 1
			}
			if f, err := strconv.ParseFloat(strings.TrimSpace(args[i]), 64); err == nil {
				return f
			}
			return 1
		}
		switch name {
		case "translate":
			m = translation(num(0, w), num(1, h), 0).mul(m)
		case "translatex":
			m = translation(num(0, w), 0, 0).mul(m)
		case "translatey":
			m = translation(0, num(0, h), 0).mul(m)
		case "translatez":
			m = translation(0, 0, num(0, 1)).mul(m)
		case "translate3d":
			m = translation(num(0, w), num(1, h), num(2, 1)).mul(m)
		case "scale":
			sx := unit(0)
			sy := sx
			if len(args) > 1 {
				sy = unit(1)
			}
			m = scaling(sx, sy, 1).mul(m)
		case "scalex":
			m = scaling(unit(0), 1, 1).mul(m)
		case "scaley":
			m = scaling(1, unit(0), 1).mul(m)
		case "scalez":
			m = scaling(1, 1, unit(0)).mul(m)
		case "scale3d":
			m = scaling(unit(0), unit(1), unit(2)).mul(m)
		case "rotate", "rotatez":
			m = rotationZ(parseAngle(args, 0)).mul(m)
		case "rotatex":
			m = rotationX(parseAngle(args, 0)).mul(m)
		case "rotatey":
			m = rotationY(parseAngle(args, 0)).mul(m)
		case "rotate3d":
			if len(args) >= 4 {
				ax, ay, az := unit(0), unit(1), unit(2)
				m = rotationAxis(ax, ay, az, parseAngle(args, 3)).mul(m)
			}
		case "skewx":
			m = skewX(parseAngle(args, 0)).mul(m)
		case "skewy":
			m = skewY(parseAngle(args, 0)).mul(m)
		case "skew":
			m = skewY(parseAngle(args, 1)).mul(skewX(parseAngle(args, 0))).mul(m)
		case "perspective":
			d := num(0, 1)
			if d > 0 {
				m = perspective(d).mul(m)
			}
		case "matrix":
			if len(args) >= 6 {
				var vals [6]float64
				for i := 0; i < 6; i++ {
					vals[i], _ = strconv.ParseFloat(strings.TrimSpace(args[i]), 64)
				}
				m = mat4{
					{vals[0], vals[1], 0, 0},
					{vals[2], vals[3], 0, 0},
					{0, 0, 1, 0},
					{vals[4], vals[5], 0, 1},
				}.mul(m)
			}
		case "matrix3d":
			if len(args) >= 16 {
				var v [16]float64
				for i := 0; i < 16; i++ {
					v[i], _ = strconv.ParseFloat(strings.TrimSpace(args[i]), 64)
				}
				// matrix3d is column-major; convert to our row-vector form.
				m = mat4{
					{v[0], v[1], v[2], v[3]},
					{v[4], v[5], v[6], v[7]},
					{v[8], v[9], v[10], v[11]},
					{v[12], v[13], v[14], v[15]},
				}.mul(m)
			}
		}
	}
	return m, true
}

func translation(x, y, z float64) mat4 {
	m := identity4()
	m[3][0], m[3][1], m[3][2] = x, y, z
	return m
}

func scaling(x, y, z float64) mat4 {
	m := identity4()
	m[0][0], m[1][1], m[2][2] = x, y, z
	return m
}

func rotationZ(deg float64) mat4 {
	rad := deg * math.Pi / 180
	c, s := math.Cos(rad), math.Sin(rad)
	m := identity4()
	m[0][0], m[0][1] = c, s
	m[1][0], m[1][1] = -s, c
	return m
}

func rotationX(deg float64) mat4 {
	rad := deg * math.Pi / 180
	c, s := math.Cos(rad), math.Sin(rad)
	m := identity4()
	m[1][1], m[1][2] = c, s
	m[2][1], m[2][2] = -s, c
	return m
}

func rotationY(deg float64) mat4 {
	rad := deg * math.Pi / 180
	c, s := math.Cos(rad), math.Sin(rad)
	m := identity4()
	m[0][0], m[0][2] = c, -s
	m[2][0], m[2][2] = s, c
	return m
}

func rotationAxis(ax, ay, az, deg float64) mat4 {
	length := math.Sqrt(ax*ax + ay*ay + az*az)
	if length == 0 {
		return identity4()
	}
	ax, ay, az = ax/length, ay/length, az/length
	rad := deg * math.Pi / 180
	c, s := math.Cos(rad), math.Sin(rad)
	t := 1 - c
	m := identity4()
	m[0][0] = t*ax*ax + c
	m[0][1] = t*ax*ay + s*az
	m[0][2] = t*ax*az - s*ay
	m[1][0] = t*ax*ay - s*az
	m[1][1] = t*ay*ay + c
	m[1][2] = t*ay*az + s*ax
	m[2][0] = t*ax*az + s*ay
	m[2][1] = t*ay*az - s*ax
	m[2][2] = t*az*az + c
	return m
}

func skewX(deg float64) mat4 {
	m := identity4()
	m[1][0] = math.Tan(deg * math.Pi / 180)
	return m
}

func skewY(deg float64) mat4 {
	m := identity4()
	m[0][1] = math.Tan(deg * math.Pi / 180)
	return m
}

func perspective(d float64) mat4 {
	m := identity4()
	m[2][3] = -1 / d
	return m
}

type transformFunc struct {
	name string
	args []string
}

func parseFunctions(raw string) []transformFunc {
	var out []transformFunc
	for len(raw) > 0 {
		raw = strings.TrimSpace(raw)
		open := strings.Index(raw, "(")
		if open < 0 {
			break
		}
		name := strings.TrimSpace(raw[:open])
		close := strings.Index(raw[open:], ")")
		if close < 0 {
			break
		}
		argsRaw := raw[open+1 : open+close]
		var args []string
		for _, a := range strings.Split(argsRaw, ",") {
			args = append(args, strings.TrimSpace(a))
		}
		out = append(out, transformFunc{name: name, args: args})
		raw = raw[open+close+1:]
	}
	return out
}

// transformOrigin resolves the transform origin in border-box coordinates.
func transformOrigin(n *nodes.Node, rect image.Rectangle) (float64, float64) {
	x := float64(rect.Dx()) / 2
	y := float64(rect.Dy()) / 2
	if n == nil {
		return x, y
	}
	raw := strings.TrimSpace(n.Css("transform-origin"))
	if raw == "" {
		return x, y
	}
	parts := strings.Fields(raw)
	if len(parts) == 0 {
		return x, y
	}
	resolve := func(v string, ref float64) (float64, bool) {
		low := strings.ToLower(v)
		switch low {
		case "left", "top":
			return 0, true
		case "center":
			return ref / 2, true
		case "right", "bottom":
			return ref, true
		}
		if strings.HasSuffix(v, "%") {
			if f, err := strconv.ParseFloat(strings.TrimSuffix(v, "%"), 64); err == nil {
				return f * ref / 100, true
			}
		}
		if f, _, err := parseCSSLength(n, v); err == nil {
			return f, true
		}
		return 0, false
	}
	if v, ok := resolve(parts[0], float64(rect.Dx())); ok {
		x = v
	}
	if len(parts) > 1 {
		if v, ok := resolve(parts[1], float64(rect.Dy())); ok {
			y = v
		}
	}
	return x, y
}

func mapRect(m mat4, r image.Rectangle) image.Rectangle {
	corners := [][3]float64{
		{float64(r.Min.X), float64(r.Min.Y), 0},
		{float64(r.Max.X), float64(r.Min.Y), 0},
		{float64(r.Max.X), float64(r.Max.Y), 0},
		{float64(r.Min.X), float64(r.Max.Y), 0},
	}
	minX, minY := math.Inf(1), math.Inf(1)
	maxX, maxY := math.Inf(-1), math.Inf(-1)
	for _, c := range corners {
		x, y := m.point(c[0], c[1], c[2])
		minX = math.Min(minX, x)
		minY = math.Min(minY, y)
		maxX = math.Max(maxX, x)
		maxY = math.Max(maxY, y)
	}
	return image.Rect(
		int(math.Round(minX)), int(math.Round(minY)),
		int(math.Round(maxX)), int(math.Round(maxY)),
	)
}

// applyTransforms applies visual transforms bottom-up.
func applyTransforms(b *Box) {
	if b == nil {
		return
	}
	for _, c := range b.Children {
		applyTransforms(c)
	}
	m, ok := parseTransformMatrix(b.Node, float64(b.Rect.Dx()), float64(b.Rect.Dy()))
	if !ok {
		return
	}
	ox, oy := transformOrigin(b.Node, b.Rect)
	ox += float64(b.Rect.Min.X)
	oy += float64(b.Rect.Min.Y)
	full := translation(-ox, -oy, 0).mul(m).mul(translation(ox, oy, 0))
	var apply func(*Box)
	apply = func(cur *Box) {
		if cur == nil {
			return
		}
		cur.Rect = mapRect(full, cur.Rect)
		cur.Content = mapRect(full, cur.Content)
		for i := range cur.Fragments {
			cur.Fragments[i] = mapRect(full, cur.Fragments[i])
		}
		for _, c := range cur.Children {
			apply(c)
		}
	}
	apply(b)
}

// parseAngle parses a CSS angle in degrees.
func parseAngle(args []string, i int) float64 {
	if i >= len(args) {
		return 0
	}
	v := strings.ToLower(strings.TrimSpace(args[i]))
	f, err := strconv.ParseFloat(strings.TrimSuffix(strings.TrimSuffix(strings.TrimSuffix(strings.TrimSuffix(v, "deg"), "rad"), "turn"), "grad"), 64)
	if err != nil {
		return 0
	}
	switch {
	case strings.HasSuffix(v, "rad"):
		return f * 180 / math.Pi
	case strings.HasSuffix(v, "turn"):
		return f * 360
	case strings.HasSuffix(v, "grad"):
		return f * 0.9
	}
	return f
}
