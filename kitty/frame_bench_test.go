package kitty

import (
	"image"
	"image/color"
	"image/draw"
	"testing"
)

// The comparison cost of a 1280 × 768 frame, a typical Kitty door canvas,
// for the three cases a screen sees: nothing changed, one sprite moved with
// the whole raster compared, and the same move described by Damage.
func benchmarkPlan(b *testing.B, move bool, damage func() []image.Rectangle) {
	prev := image.NewNRGBA(image.Rect(0, 0, 1280, 768))
	for i := range prev.Pix {
		prev.Pix[i] = byte(i * 7)
	}
	next := image.NewNRGBA(prev.Rect)
	copy(next.Pix, prev.Pix)
	sprite := image.Rect(600, 400, 664, 464)
	if move {
		draw.Draw(next, sprite, image.NewUniform(color.NRGBA{R: 255, A: 255}), image.Point{}, draw.Src)
	}
	where := FramePlacement{Row: 1, Col: 1, Cols: 160, Rows: 48, CellPixels: image.Pt(8, 16)}
	f := Frame{previous: prev, placement: where, base: 1}
	b.SetBytes(int64(len(next.Pix)))
	b.ResetTimer()
	for b.Loop() {
		f.plan(next, where, damage())
	}
}

func BenchmarkFrameDiffUnchanged(b *testing.B) {
	benchmarkPlan(b, false, func() []image.Rectangle { return nil })
}

func BenchmarkFrameDiffSpriteFullCompare(b *testing.B) {
	benchmarkPlan(b, true, func() []image.Rectangle { return nil })
}

func BenchmarkFrameDiffSpriteWithDamage(b *testing.B) {
	benchmarkPlan(b, true, func() []image.Rectangle { return []image.Rectangle{image.Rect(600, 400, 664, 464)} })
}
