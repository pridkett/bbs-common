package terminal

import (
	"fmt"
	"image"
	"strings"

	"golang.org/x/image/draw"
)

// ANSIImageAt draws two image samples per cell using the 16 ANSI colors.
func ANSIImageAt(img image.Image, row, col, cols, rows int) string {
	sample := image.NewRGBA(image.Rect(0, 0, cols, rows*2))
	draw.ApproxBiLinear.Scale(sample, sample.Bounds(), img, img.Bounds(), draw.Src, nil)
	colorAt := func(x, y int) int {
		c := sample.RGBAAt(x, y)
		return nearestANSI16(RGB(c.R, c.G, c.B))
	}
	var out strings.Builder
	out.WriteString("\x1b[?7l")
	for y := 0; y < rows; y++ {
		fmt.Fprintf(&out, "\x1b[%d;%dH", row+y, col)
		lastTop, lastBottom := -1, -1
		for x := 0; x < cols; x++ {
			top, bottom := colorAt(x, y*2), colorAt(x, y*2+1)
			if top != lastTop || bottom != lastBottom {
				// ANSI bright colors start at 90 for foreground and 100 for background.
				fg := 30 + top + 52*(top/8)
				bg := 40 + bottom + 52*(bottom/8)
				fmt.Fprintf(&out, "\x1b[%d;%dm", fg, bg)
				lastTop, lastBottom = top, bottom
			}
			out.WriteRune('▀')
		}
	}
	out.WriteString(Reset + "\x1b[?7h")
	return out.String()
}
