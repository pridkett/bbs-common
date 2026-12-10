package kitty

import (
	"errors"
	"image"
	"image/color"
	"image/draw"
	"reflect"
	"strings"
	"testing"
)

func TestFrameChoosesDamageStrategyAndRestoresOldPatches(t *testing.T) {
	next := image.NewNRGBA(image.Rect(0, 0, 640, 384))
	draw.Draw(next, next.Bounds(), image.NewUniform(color.NRGBA{A: 255}), image.Point{}, draw.Src)
	paint := func(r image.Rectangle, shade uint8) {
		draw.Draw(next, r, image.NewUniform(color.NRGBA{R: shade, A: 255}), image.Point{}, draw.Src)
	}
	where := FramePlacement{Row: 1, Col: 1, Cols: 80, Rows: 24, CellPixels: image.Pt(8, 16), Z: 10}
	var frame Frame
	var output string
	send := func(text string) error { output += text; return nil }
	present := func(want UpdateKind, rects int, damage ...image.Rectangle) {
		t.Helper()
		output = ""
		got, err := frame.Present(next, where, damage, send)
		if err != nil || got.Kind != want || got.Bytes != len(output) || got.Rectangles != rects {
			t.Fatalf("present = %+v, %v, want %s with %d rectangles", got, err, want, rects)
		}
		if !reflect.DeepEqual(frame.previous.Pix, next.Pix) {
			t.Fatal("remembered frame differs from the input")
		}
		if strings.Count(output, "a=T,") != rects {
			t.Fatal("reported rectangles differ from Kitty upload commands")
		}
	}
	present(UpdateFull, 1)
	present(UpdateNone, 0)
	first, second := image.Rect(19, 19, 39, 24), image.Rect(550, 340, 586, 359)
	paint(first, 200)
	paint(second, 200)
	present(UpdateMultiple, 2, first, second)
	firstID, secondID := frame.patches[0].id, frame.patches[1].id

	// Erase a small part of the old first patch. The replacement must cover
	// its entire placement, while the unrelated lower patch stays on screen.
	erase := image.Rect(20, 20, 24, 24)
	paint(erase, 0)
	present(UpdateSingle, 1, erase)
	if frame.patches[0].bounds != image.Rect(16, 16, 40, 32) ||
		!strings.Contains(output, Delete(firstID, "I", 0)) ||
		strings.Contains(output, Delete(secondID, "I", 0)) {
		t.Fatal("the update did not replace exactly the affected patch")
	}
	paint(next.Bounds(), 160)
	present(UpdateFull, 1, next.Bounds())
	where.CellPixels = image.Pt(9, 17)
	present(UpdateFull, 1)
	paint(first, 32)
	present(UpdateFull, 1)
	present(UpdateNone, 0)
}

func TestFrameResynchronizesAfterWriteFailure(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 16, 16))
	where := FramePlacement{Row: 2, Col: 3, Cols: 2, Rows: 1, CellPixels: image.Pt(8, 16)}
	sink := func(string) error { return nil }
	var frame Frame
	if _, err := frame.Present(img, where, nil, sink); err != nil {
		t.Fatal(err)
	}
	img.SetNRGBA(0, 0, color.NRGBA{A: 255})
	interrupted := errors.New("interrupted write")
	if _, err := frame.Present(img, where, nil, func(string) error { return interrupted }); !errors.Is(err, interrupted) {
		t.Fatalf("got %v, want %v", err, interrupted)
	}
	if len(frame.uncertain) != 1 {
		t.Fatal("lost the ID of the interrupted upload")
	}
	failedID := frame.uncertain[0]
	var output string
	got, err := frame.Present(img, where, nil, func(text string) error { output = text; return nil })
	if err != nil || got.Kind != UpdateFull || !strings.HasPrefix(output, "\x1b\\"+Delete(failedID, "I", 0)) {
		t.Fatalf("retry did not restore a full frame and clean up the interrupted ID: %+v, %v", got, err)
	}
	if err := frame.Close(sink); err != nil || frame.previous != nil || frame.base != 0 {
		t.Fatalf("closing did not free frame state: %v", err)
	}
}

func TestFrameRefreshResendsDisturbedCells(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 640, 384))
	where := FramePlacement{Row: 1, Col: 1, Cols: 80, Rows: 24, CellPixels: image.Pt(8, 16), Z: 10}
	var frame Frame
	var output string
	send := func(text string) error { output += text; return nil }
	frame.Refresh(image.Rect(0, 0, 640, 16)) // Nothing presented yet.
	if got, err := frame.Present(img, where, nil, send); err != nil || got.Kind != UpdateFull {
		t.Fatalf("first present = %+v, %v", got, err)
	}

	// Text rewrote row 3. Unchanged pixels there must still be sent again.
	frame.Refresh(image.Rect(0, 32, 640, 48))
	output = ""
	got, err := frame.Present(img, where, nil, send)
	if err != nil || got.Kind != UpdateSingle || got.Rectangles != 1 || frame.patches[0].bounds != image.Rect(0, 32, 640, 48) {
		t.Fatalf("refresh present = %+v, %v, patches %+v", got, err, frame.patches)
	}
	if got, err := frame.Present(img, where, nil, send); err != nil || got.Kind != UpdateNone {
		t.Fatalf("refresh was not consumed: %+v, %v", got, err)
	}

	// Scaled placements cannot patch cells, so a refresh sends the whole image.
	scaled := where
	scaled.CellPixels = image.Point{}
	if _, err := frame.Present(img, scaled, nil, send); err != nil {
		t.Fatal(err)
	}
	frame.Refresh(image.Rect(0, 0, 8, 16))
	if got, err := frame.Present(img, scaled, nil, send); err != nil || got.Kind != UpdateFull {
		t.Fatalf("scaled refresh = %+v, %v", got, err)
	}
}
