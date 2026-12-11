package widget

import (
	"image"
	"image/color"
	"math"
)

// Procedural treatments turn one piece of idle art into focus, pressed and
// disabled looks, and into animation frames. They run when a skin is built,
// never per event.

// RimGlow lights the edge of a shape: a bright band inner pixels deep inside
// the edge, and a halo fading over outer pixels outside it. The result is
// transparent elsewhere and extends outer pixels beyond the mask; draw it
// over the art.
func RimGlow(mask *image.Alpha, c color.NRGBA, inner, outer int) *image.NRGBA {
	box := mask.Rect.Inset(-max(outer, 1)) // a margin, so the edge has outside to measure from
	w, h := box.Dx(), box.Dy()
	inside := make([]bool, w*h)
	for y := mask.Rect.Min.Y; y < mask.Rect.Max.Y; y++ {
		for x := mask.Rect.Min.X; x < mask.Rect.Max.X; x++ {
			if mask.Pix[mask.PixOffset(x, y)] >= 128 {
				inside[(y-box.Min.Y)*w+x-box.Min.X] = true
			}
		}
	}
	dIn := chamfer(w, h, func(i int) bool { return !inside[i] })
	dOut := chamfer(w, h, func(i int) bool { return inside[i] })
	out := image.NewNRGBA(box)
	for i := range inside {
		var t float64
		if inside[i] {
			if inner > 0 {
				t = max(0, 1-float64(dIn[i]-3)/float64(3*inner))
				t = math.Pow(t, 1.4)
			}
			// Antialiased edges keep their coverage.
			x, y := box.Min.X+i%w, box.Min.Y+i/w
			if p := image.Pt(x, y); p.In(mask.Rect) {
				t *= float64(mask.Pix[mask.PixOffset(x, y)]) / 255
			}
		} else if outer > 0 {
			t = max(0, 1-float64(dOut[i]-3)/float64(3*outer+3))
			t = t * t * 0.85
		}
		if t > 0 {
			o := out.Pix[4*i:]
			o[0], o[1], o[2], o[3] = c.R, c.G, c.B, uint8(t*float64(c.A))
		}
	}
	return out
}

// chamfer is a 3-4 chamfer distance transform: each cell's distance to the
// nearest seed, in thirds of a pixel. It is linear in the area.
func chamfer(w, h int, seed func(int) bool) []int32 {
	const far = math.MaxInt32 / 2
	d := make([]int32, w*h)
	for i := range d {
		if !seed(i) {
			d[i] = far
		}
	}
	at := func(x, y int) int32 {
		if x < 0 || y < 0 || x >= w || y >= h {
			return far
		}
		return d[y*w+x]
	}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			v := d[y*w+x]
			v = min(v, at(x-1, y)+3, at(x, y-1)+3, at(x-1, y-1)+4, at(x+1, y-1)+4)
			d[y*w+x] = v
		}
	}
	for y := h - 1; y >= 0; y-- {
		for x := w - 1; x >= 0; x-- {
			v := d[y*w+x]
			v = min(v, at(x+1, y)+3, at(x, y+1)+3, at(x+1, y+1)+4, at(x-1, y+1)+4)
			d[y*w+x] = v
		}
	}
	return d
}

// Tint shifts art in HSL: hue by degrees, saturation and lightness by
// factors. Alpha is kept, so the shape does not change. Tint(art, 0, 1, 1)
// is a copy.
func Tint(art image.Image, hue, saturation, lightness float64) *image.NRGBA {
	src := toNRGBA(art)
	out := image.NewNRGBA(src.Rect)
	for y := src.Rect.Min.Y; y < src.Rect.Max.Y; y++ {
		sp := src.Pix[src.PixOffset(src.Rect.Min.X, y):]
		op := out.Pix[out.PixOffset(src.Rect.Min.X, y):]
		for x := 0; x < src.Rect.Dx(); x++ {
			p := sp[4*x : 4*x+4]
			if p[3] == 0 {
				continue
			}
			h, s, l := toHSL(p[0], p[1], p[2])
			h = math.Mod(h+hue+360, 360)
			s = min(1, s*saturation)
			l = min(1, l*lightness)
			r, g, b := fromHSL(h, s, l)
			op[4*x], op[4*x+1], op[4*x+2], op[4*x+3] = r, g, b, p[3]
		}
	}
	return out
}

func toHSL(r8, g8, b8 uint8) (h, s, l float64) {
	r, g, b := float64(r8)/255, float64(g8)/255, float64(b8)/255
	hi, lo := max(r, g, b), min(r, g, b)
	l = (hi + lo) / 2
	if hi == lo {
		return 0, 0, l
	}
	d := hi - lo
	if l > 0.5 {
		s = d / (2 - hi - lo)
	} else {
		s = d / (hi + lo)
	}
	switch hi {
	case r:
		h = (g - b) / d
		if g < b {
			h += 6
		}
	case g:
		h = (b-r)/d + 2
	default:
		h = (r-g)/d + 4
	}
	return h * 60, s, l
}

func fromHSL(h, s, l float64) (uint8, uint8, uint8) {
	if s == 0 {
		v := uint8(math.Round(l * 255))
		return v, v, v
	}
	var q float64
	if l < 0.5 {
		q = l * (1 + s)
	} else {
		q = l + s - l*s
	}
	p := 2*l - q
	channel := func(t float64) uint8 {
		t = math.Mod(t+1, 1)
		var v float64
		switch {
		case t < 1.0/6:
			v = p + (q-p)*6*t
		case t < 0.5:
			v = q
		case t < 2.0/3:
			v = p + (q-p)*(2.0/3-t)*6
		default:
			v = p
		}
		return uint8(math.Round(min(1, max(0, v)) * 255))
	}
	hh := h / 360
	return channel(hh + 1.0/3), channel(hh), channel(hh - 1.0/3)
}

// Sweep is a band of light crossing the shape diagonally, one frame per
// step. Each frame covers the mask's bounds and is transparent outside the
// band, so a terminal can loop it over the drawn widget.
func Sweep(mask *image.Alpha, c color.NRGBA, frames, band int) []image.Image {
	frames = max(2, frames)
	band = max(1, band)
	b := mask.Rect
	span := float64(b.Dx()+b.Dy()/2) + 2*float64(band)
	out := make([]image.Image, frames)
	for f := range out {
		img := image.NewNRGBA(b)
		centre := float64(b.Min.X) - float64(band) + span*float64(f)/float64(frames-1)
		for y := b.Min.Y; y < b.Max.Y; y++ {
			for x := b.Min.X; x < b.Max.X; x++ {
				m := mask.Pix[mask.PixOffset(x, y)]
				if m == 0 {
					continue
				}
				// The band leans: lower rows see it later.
				d := math.Abs(float64(x)+float64(y-b.Min.Y)/2-centre) / float64(band)
				if d >= 1 {
					continue
				}
				t := (1 - d) * (1 - d) * float64(m) / 255
				i := img.PixOffset(x, y)
				img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = c.R, c.G, c.B, uint8(t*float64(c.A))
			}
		}
		out[f] = img
	}
	return out
}

// Drip runs drops off the bottom edge of the shape: each swells, stretches,
// lets go and falls. The frames extend below the mask by a third of its
// height and are transparent outside the drops.
func Drip(mask *image.Alpha, c color.NRGBA, frames, drops int) []image.Image {
	frames, drops = max(2, frames), max(1, drops)
	b := mask.Rect
	fall := max(6, b.Dy()/3)
	box := image.Rect(b.Min.X, b.Min.Y, b.Max.X, b.Max.Y+fall)
	// The lowest covered pixel of each column is where a drop can hang.
	bottom := make([]int, b.Dx())
	for x := range bottom {
		bottom[x] = -1
		for y := b.Max.Y - 1; y >= b.Min.Y; y-- {
			if mask.Pix[mask.PixOffset(b.Min.X+x, y)] >= 128 {
				bottom[x] = y
				break
			}
		}
	}
	type drop struct {
		x, y  int
		phase float64
	}
	var hang []drop
	radius := max(3, b.Dx()/28)
	for i := range drops {
		// Spread the drops and nudge each to the lowest point nearby, where
		// liquid would gather.
		x := (2*i + 1) * len(bottom) / (2 * drops)
		best := x
		for dx := -len(bottom) / (3 * drops); dx <= len(bottom)/(3*drops); dx++ {
			if j := x + dx; j >= 0 && j < len(bottom) && bottom[j] > bottom[best] {
				best = j
			}
		}
		if bottom[best] >= 0 {
			hang = append(hang, drop{b.Min.X + best, bottom[best], float64(i) * 0.37})
		}
	}
	out := make([]image.Image, frames)
	for f := range out {
		img := image.NewNRGBA(box)
		for _, d := range hang {
			t := math.Mod(float64(f)/float64(frames)+d.phase, 1)
			if t < 0.6 { // swelling and stretching
				grow := t / 0.6
				length := int(grow * float64(fall) / 3)
				r := float64(radius) * (0.5 + grow/2)
				disc(img, d.x, d.y+length, r, c)
				for y := d.y; y < d.y+length; y++ {
					disc(img, d.x, y, r*0.55, c)
				}
			} else { // falling
				fallT := (t - 0.6) / 0.4
				y := d.y + fall/3 + int(fallT*fallT*float64(fall)*2/3)
				disc(img, d.x, y, float64(radius)*0.9, color.NRGBA{c.R, c.G, c.B, uint8(float64(c.A) * (1 - fallT*0.6))})
			}
		}
		out[f] = img
	}
	return out
}

// disc paints a soft-edged circle.
func disc(img *image.NRGBA, cx, cy int, r float64, c color.NRGBA) {
	ir := int(math.Ceil(r)) + 1
	for y := cy - ir; y <= cy+ir; y++ {
		for x := cx - ir; x <= cx+ir; x++ {
			if !image.Pt(x, y).In(img.Rect) {
				continue
			}
			d := math.Hypot(float64(x-cx), float64(y-cy))
			cov := min(1, max(0, r-d+0.5))
			if cov <= 0 {
				continue
			}
			i := img.PixOffset(x, y)
			blend(img.Pix[i:i+4], c.R, c.G, c.B, uint32(cov*float64(c.A)))
		}
	}
}
