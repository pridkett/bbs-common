package kitty

import (
	"image"
	"image/color"
	"image/draw"
	"testing"
)

func TestDamageMergesAndResets(t *testing.T) {
	var d Damage
	if !d.Empty() || d.Take() == nil {
		t.Fatal("an untouched Damage must mean nothing changed, not everything")
	}
	d.Mark(image.Rect(0, 0, 10, 10), image.Rect(2, 2, 4, 4), image.Rect(5, 5, 1, 1), image.Rectangle{})
	d.Mark(image.Rect(-5, -5, 20, 20))
	if got := d.Take(); len(got) != 1 || got[0] != image.Rect(-5, -5, 20, 20) {
		t.Fatalf("merged damage = %v", got)
	}
	if !d.Empty() {
		t.Fatal("Take did not reset")
	}
	d.Mark(image.Rect(0, 0, 1, 1))
	d.MarkAll()
	d.Mark(image.Rect(0, 0, 1, 1))
	if d.Empty() || d.Take() != nil || !d.Empty() {
		t.Fatal("MarkAll must yield nil once")
	}
	for i := range maxDamageRects + 1 {
		d.Mark(image.Rect(i*10, 0, i*10+1, 1))
	}
	if got := d.Take(); len(got) > maxDamageRects {
		t.Fatalf("%d rectangles kept", len(got))
	}
}

func TestDamageNarrowsAFramePresentation(t *testing.T) {
	next := image.NewNRGBA(image.Rect(0, 0, 640, 384))
	where := FramePlacement{Row: 1, Col: 1, Cols: 80, Rows: 24, CellPixels: image.Pt(8, 16)}
	var frame Frame
	var d Damage
	send := func(string) error { return nil }
	if _, err := frame.Present(next, where, d.Take(), send); err != nil {
		t.Fatal(err)
	}
	sprite := image.Rect(100, 100, 132, 132)
	draw.Draw(next, sprite, image.NewUniform(color.NRGBA{R: 255, A: 255}), image.Point{}, draw.Src)
	d.Mark(sprite)
	got, err := frame.Present(next, where, d.Take(), send)
	if err != nil || got.Kind != UpdateSingle {
		t.Fatalf("present = %+v, %v", got, err)
	}
	if got, _ := frame.Present(next, where, d.Take(), send); got.Kind != UpdateNone {
		t.Fatalf("an empty damage list sent %s", got.Kind)
	}
}
