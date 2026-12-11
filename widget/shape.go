package widget

import (
	"image"
	"image/draw"
	"math"

	"golang.org/x/image/vector"
)

// Shape is the area a widget answers for, in canvas pixels. Contains is
// pixel exact: a click in the transparent corner of a splotch misses it.
type Shape interface {
	// Bounds is the smallest rectangle holding every pixel of the shape.
	Bounds() image.Rectangle
	// Contains reports whether p hits the shape.
	Contains(p image.Point) bool
	// Mask is the shape's coverage over Bounds, for drawing and effects.
	// Callers must not modify it.
	Mask() *image.Alpha
}

type rectShape struct {
	r    image.Rectangle
	mask *image.Alpha
}

// Rect is a rectangular shape.
func Rect(r image.Rectangle) Shape { return &rectShape{r: r.Canon()} }

func (s *rectShape) Bounds() image.Rectangle     { return s.r }
func (s *rectShape) Contains(p image.Point) bool { return p.In(s.r) }
func (s *rectShape) Mask() *image.Alpha {
	if s.mask == nil {
		s.mask = image.NewAlpha(s.r)
		for i := range s.mask.Pix {
			s.mask.Pix[i] = 0xff
		}
	}
	return s.mask
}

type maskShape struct {
	mask      *image.Alpha
	threshold uint8
}

// AlphaShape uses a coverage mask, in canvas pixels, as a shape. A pixel
// hits when its coverage is at least threshold (zero means 128).
func AlphaShape(mask *image.Alpha, threshold uint8) Shape {
	if threshold == 0 {
		threshold = 128
	}
	return &maskShape{mask: trim(mask), threshold: threshold}
}

// MaskShape takes the alpha channel of art drawn with its top-left corner at
// origin, such as a splotch or an axe cut out of a transparent PNG.
func MaskShape(art image.Image, origin image.Point, threshold uint8) Shape {
	b := art.Bounds()
	mask := image.NewAlpha(b.Sub(b.Min).Add(origin))
	if src, ok := art.(*image.NRGBA); ok {
		for y := 0; y < b.Dy(); y++ {
			row := src.Pix[src.PixOffset(b.Min.X, b.Min.Y+y):]
			out := mask.Pix[y*mask.Stride:]
			for x := 0; x < b.Dx(); x++ {
				out[x] = row[4*x+3]
			}
		}
	} else {
		for y := 0; y < b.Dy(); y++ {
			for x := 0; x < b.Dx(); x++ {
				_, _, _, a := art.At(b.Min.X+x, b.Min.Y+y).RGBA()
				mask.Pix[y*mask.Stride+x] = uint8(a >> 8)
			}
		}
	}
	return AlphaShape(mask, threshold)
}

func (s *maskShape) Bounds() image.Rectangle { return s.mask.Rect }
func (s *maskShape) Mask() *image.Alpha      { return s.mask }
func (s *maskShape) Contains(p image.Point) bool {
	if !p.In(s.mask.Rect) {
		return false
	}
	return s.mask.Pix[s.mask.PixOffset(p.X, p.Y)] >= s.threshold
}

// Polygon is a filled outline through points, in canvas pixels. It is
// antialiased like any vector art and hit where it is at least half covered,
// which is what the eye sees as its edge.
func Polygon(points ...image.Point) Shape {
	path := make([]Vec, len(points))
	for i, p := range points {
		path[i] = Vec{float32(p.X), float32(p.Y)}
	}
	return AlphaShape(Fill(path), 128)
}

// Vec is a point with sub-pixel precision.
type Vec struct{ X, Y float32 }

// Fill rasterizes closed paths into a coverage mask sized to fit them.
// Several paths in one call make one shape, so a blade and a haft can be
// separate outlines of one axe.
func Fill(paths ...[]Vec) *image.Alpha {
	var box image.Rectangle
	first := true
	for _, path := range paths {
		for _, p := range path {
			pt := image.Rect(int(math.Floor(float64(p.X))), int(math.Floor(float64(p.Y))),
				int(math.Ceil(float64(p.X)))+1, int(math.Ceil(float64(p.Y)))+1)
			if first {
				box, first = pt, false
			} else {
				box = box.Union(pt)
			}
		}
	}
	if box.Empty() {
		return image.NewAlpha(image.Rectangle{})
	}
	var z vector.Rasterizer
	z.Reset(box.Dx(), box.Dy())
	ox, oy := float32(box.Min.X), float32(box.Min.Y)
	for _, path := range paths {
		if len(path) < 3 {
			continue
		}
		z.MoveTo(path[0].X-ox, path[0].Y-oy)
		for _, p := range path[1:] {
			z.LineTo(p.X-ox, p.Y-oy)
		}
		z.ClosePath()
	}
	mask := image.NewAlpha(image.Rectangle{Max: box.Size()})
	z.Draw(mask, mask.Bounds(), image.Opaque, image.Point{})
	mask.Rect = mask.Rect.Add(box.Min)
	return trim(mask)
}

// RoundRect is the coverage of a rectangle with rounded corners.
func RoundRect(r image.Rectangle, radius int) *image.Alpha {
	radius = max(0, min(radius, r.Dx()/2, r.Dy()/2))
	if radius == 0 {
		return Rect(r).Mask()
	}
	var path []Vec
	corner := func(cx, cy float64, from float64) {
		for i := 0; i <= 8; i++ {
			a := from + float64(i)*math.Pi/16
			path = append(path, Vec{float32(cx + float64(radius)*math.Cos(a)), float32(cy + float64(radius)*math.Sin(a))})
		}
	}
	rr := float64(radius)
	x0, y0, x1, y1 := float64(r.Min.X), float64(r.Min.Y), float64(r.Max.X), float64(r.Max.Y)
	corner(x1-rr, y0+rr, -math.Pi/2)
	corner(x1-rr, y1-rr, 0)
	corner(x0+rr, y1-rr, math.Pi/2)
	corner(x0+rr, y0+rr, math.Pi)
	return Fill(path)
}

// Ellipse is the coverage of the ellipse inscribed in r.
func Ellipse(r image.Rectangle) *image.Alpha {
	cx, cy := float64(r.Min.X+r.Max.X)/2, float64(r.Min.Y+r.Max.Y)/2
	rx, ry := float64(r.Dx())/2, float64(r.Dy())/2
	path := make([]Vec, 48)
	for i := range path {
		a := float64(i) * 2 * math.Pi / float64(len(path))
		path[i] = Vec{float32(cx + rx*math.Cos(a)), float32(cy + ry*math.Sin(a))}
	}
	return Fill(path)
}

// Union merges masks into one covering all of them.
func Union(masks ...*image.Alpha) *image.Alpha {
	var box image.Rectangle
	for _, m := range masks {
		box = box.Union(m.Rect)
	}
	out := image.NewAlpha(box)
	for _, m := range masks {
		draw.Draw(out, m.Rect, m, m.Rect.Min, draw.Over)
	}
	return out
}

// trim shrinks a mask to the pixels it covers.
func trim(m *image.Alpha) *image.Alpha {
	r := m.Rect
	minX, minY, maxX, maxY := r.Max.X, r.Max.Y, r.Min.X, r.Min.Y
	for y := r.Min.Y; y < r.Max.Y; y++ {
		row := m.Pix[(y-r.Min.Y)*m.Stride:]
		for x := 0; x < r.Dx(); x++ {
			if row[x] != 0 {
				minX, maxX = min(minX, r.Min.X+x), max(maxX, r.Min.X+x+1)
				minY, maxY = min(minY, y), max(maxY, y+1)
			}
		}
	}
	tight := image.Rect(minX, minY, maxX, maxY)
	if tight.Empty() {
		return image.NewAlpha(image.Rectangle{})
	}
	if tight == r {
		return m
	}
	// Copy rather than share, so the mask's stride matches its width.
	out := image.NewAlpha(tight)
	for y := tight.Min.Y; y < tight.Max.Y; y++ {
		copy(out.Pix[out.PixOffset(tight.Min.X, y):out.PixOffset(tight.Max.X, y)], m.Pix[m.PixOffset(tight.Min.X, y):])
	}
	return out
}
