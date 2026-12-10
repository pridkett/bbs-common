package kitty

import (
	"image"
	"image/draw"

	xdraw "golang.org/x/image/draw"
)

// NineSlice stretches src to width × height pixels, keeping its corners at
// their original size and stretching only the edges and center. inset is
// the corner size in source pixels. It suits frames and focus reticles that
// must fit regions of any size.
func NineSlice(src image.Image, inset, width, height int) *image.NRGBA {
	dst := image.NewNRGBA(image.Rect(0, 0, width, height))
	b := src.Bounds()
	inset = min(inset, b.Dx()/2, b.Dy()/2, width/2, height/2)
	xs := [4]int{b.Min.X, b.Min.X + inset, b.Max.X - inset, b.Max.X}
	ys := [4]int{b.Min.Y, b.Min.Y + inset, b.Max.Y - inset, b.Max.Y}
	dx := [4]int{0, inset, width - inset, width}
	dy := [4]int{0, inset, height - inset, height}
	for row := range 3 {
		for col := range 3 {
			s := image.Rect(xs[col], ys[row], xs[col+1], ys[row+1])
			d := image.Rect(dx[col], dy[row], dx[col+1], dy[row+1])
			if s.Empty() || d.Empty() {
				continue
			}
			if s.Size() == d.Size() {
				draw.Draw(dst, d, src, s.Min, draw.Src)
				continue
			}
			xdraw.ApproxBiLinear.Scale(dst, d, src, s, draw.Src, nil)
		}
	}
	return dst
}
