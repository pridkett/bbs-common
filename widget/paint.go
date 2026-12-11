package widget

import (
	"image"
	"image/color"
	"image/draw"
)

// Place returns art as an NRGBA image whose top-left corner sits at origin
// in canvas pixels. NRGBA art is shared, not copied.
func Place(art image.Image, origin image.Point) *image.NRGBA {
	src := toNRGBA(art)
	moved := *src
	moved.Rect = src.Rect.Sub(src.Rect.Min).Add(origin)
	return &moved
}

func toNRGBA(art image.Image) *image.NRGBA {
	if n, ok := art.(*image.NRGBA); ok {
		return n
	}
	n := image.NewNRGBA(art.Bounds())
	draw.Draw(n, n.Rect, art, art.Bounds().Min, draw.Src)
	return n
}

// FillMask paints c through mask: solid art in the shape of the mask.
func FillMask(mask *image.Alpha, c color.Color) *image.NRGBA {
	out := image.NewNRGBA(mask.Rect)
	nc := color.NRGBAModel.Convert(c).(color.NRGBA)
	for y := mask.Rect.Min.Y; y < mask.Rect.Max.Y; y++ {
		m := mask.Pix[mask.PixOffset(mask.Rect.Min.X, y):]
		o := out.Pix[out.PixOffset(mask.Rect.Min.X, y):]
		for x := 0; x < mask.Rect.Dx(); x++ {
			if a := m[x]; a != 0 {
				o[4*x], o[4*x+1], o[4*x+2], o[4*x+3] = nc.R, nc.G, nc.B, uint8(uint32(a)*uint32(nc.A)/255)
			}
		}
	}
	return out
}

// Over composites src onto dst where both overlap. dst is the canvas
// raster or a clipped piece of it. NRGBA sources take a fast path.
func Over(dst *image.NRGBA, src image.Image) {
	r := dst.Rect.Intersect(src.Bounds())
	if r.Empty() {
		return
	}
	s, ok := src.(*image.NRGBA)
	if !ok {
		draw.Draw(dst, r, src, r.Min, draw.Over)
		return
	}
	for y := r.Min.Y; y < r.Max.Y; y++ {
		sp := s.Pix[s.PixOffset(r.Min.X, y):]
		dp := dst.Pix[dst.PixOffset(r.Min.X, y):]
		for x := 0; x < r.Dx(); x++ {
			blend(dp[4*x:4*x+4], sp[4*x], sp[4*x+1], sp[4*x+2], uint32(sp[4*x+3]))
		}
	}
}

// overMask paints c onto dst through a coverage mask.
func overMask(dst *image.NRGBA, mask *image.Alpha, c color.NRGBA) {
	r := dst.Rect.Intersect(mask.Rect)
	for y := r.Min.Y; y < r.Max.Y; y++ {
		mp := mask.Pix[mask.PixOffset(r.Min.X, y):]
		dp := dst.Pix[dst.PixOffset(r.Min.X, y):]
		for x := 0; x < r.Dx(); x++ {
			if mp[x] != 0 {
				blend(dp[4*x:4*x+4], c.R, c.G, c.B, uint32(mp[x])*uint32(c.A)/255)
			}
		}
	}
}

// fillRect paints c over r of dst.
func fillRect(dst *image.NRGBA, r image.Rectangle, c color.NRGBA) {
	r = r.Intersect(dst.Rect)
	for y := r.Min.Y; y < r.Max.Y; y++ {
		dp := dst.Pix[dst.PixOffset(r.Min.X, y):]
		for x := 0; x < r.Dx(); x++ {
			blend(dp[4*x:4*x+4], c.R, c.G, c.B, uint32(c.A))
		}
	}
}

// blend is non-premultiplied source-over for one pixel.
func blend(d []byte, r, g, b uint8, a uint32) {
	switch a {
	case 0:
		return
	case 255:
		d[0], d[1], d[2], d[3] = r, g, b, 255
		return
	}
	da := uint32(d[3])
	outA := a*255 + da*(255-a) // scaled by 255
	if outA == 0 {
		return
	}
	mix := func(s, t uint8) uint8 {
		return uint8((uint32(s)*a*255 + uint32(t)*da*(255-a)) / outA)
	}
	d[0], d[1], d[2] = mix(r, d[0]), mix(g, d[1]), mix(b, d[2])
	d[3] = uint8(outA / 255)
}
