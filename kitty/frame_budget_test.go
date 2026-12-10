package kitty

import (
	"image"
	"image/color"
	"testing"
)

func TestPresentPatchesSkipsWithoutChangingTheFrame(t *testing.T) {
	var frame Frame
	where := FramePlacement{Col: 1, Row: 1, Cols: 20, Rows: 12, CellPixels: image.Pt(8, 16)}
	base := image.NewNRGBA(image.Rect(0, 0, 160, 192))
	Compose(base, image.White)
	damage := []image.Rectangle{image.Rect(9, 9, 10, 10)}
	noSend := func(string) error { t.Fatal("skipped update wrote to the terminal"); return nil }
	if update, err := frame.PresentPatches(base, where, damage, 8192, noSend); err != nil || update.Kind != UpdateSkipped {
		t.Fatalf("first optional update = %+v, %v", update, err)
	}
	if _, err := frame.Present(base, where, nil, func(string) error { return nil }); err != nil {
		t.Fatal(err)
	}
	base.SetNRGBA(9, 9, color.NRGBA{A: 255})
	if update, err := frame.PresentPatches(base, where, damage, 8, noSend); err != nil || update.Kind != UpdateSkipped {
		t.Fatalf("oversize optional update = %+v, %v", update, err)
	}
	var sent int
	update, err := frame.PresentPatches(base, where, damage, 8192, func(output string) error { sent = len(output); return nil })
	if err != nil || update.Kind != UpdateSingle || sent == 0 || sent != update.Bytes || sent > 8192 {
		t.Fatalf("patch after skip = %+v, wrote %d, error %v", update, sent, err)
	}
}
