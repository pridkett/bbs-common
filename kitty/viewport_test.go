package kitty

import (
	"fmt"
	"image"
	"testing"
)

func TestViewportMapsFractionalGridWithoutGaps(t *testing.T) {
	v := NewViewport(image.Pt(4, 3), image.Pt(42, 49))
	whole := image.Rect(1, 1, 5, 4)
	if box, ok := v.CellBox(whole); !ok || box != image.Rect(0, 0, 42, 49) {
		t.Fatalf("whole grid = %v, %v", box, ok)
	}
	a, aOK := v.CellBox(image.Rect(1, 1, 2, 2))
	b, bOK := v.CellBox(image.Rect(2, 1, 3, 2))
	if !aOK || !bOK || a.Max.X != b.Min.X || a.Dx() != 10 || b.Dx() != 11 {
		t.Fatalf("neighboring cell boxes = %v and %v", a, b)
	}
	if center, ok := v.CellCenter(4, 3); !ok || center != image.Pt(36, 40) {
		t.Fatalf("bottom-right cell center = %v, %v", center, ok)
	}
	if _, ok := v.CellCenter(5, 3); ok {
		t.Fatal("accepted a click outside the grid")
	}
	if placement, ok := v.FramePlacement(whole, ZOverText); !ok || placement.CellPixels != (image.Point{}) {
		t.Fatalf("fractional geometry enabled patches: %+v, %v", placement, ok)
	}
}

func TestViewportFitAndInverseMapping(t *testing.T) {
	source := image.Rect(10, 20, 210, 120)
	cells := image.Rect(3, 2, 23, 10)
	for _, tc := range []struct {
		name string
		size image.Point
		want image.Rectangle
		miss image.Point
	}{
		{"top margin", image.Pt(800, 400), image.Rect(20, 30, 220, 130), image.Pt(25, 24)},
		{"side margin", image.Pt(1600, 250), image.Rect(160, 10, 320, 90), image.Pt(150, 20)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			v := NewViewport(image.Pt(80, 25), tc.size)
			mapping, ok := v.Fit(source, cells)
			if !ok || mapping.Source != source || mapping.Destination != tc.want {
				t.Fatalf("fit = %+v, %v, want %v", mapping, ok, tc.want)
			}
			if p, ok := mapping.SourceAt(tc.miss); ok {
				t.Fatalf("margin mapped to %v", p)
			}
			if p, ok := mapping.SourceAt(tc.want.Max); ok {
				t.Fatalf("exclusive bottom-right edge mapped to %v", p)
			}
			if p, ok := mapping.SourceAt(tc.want.Min.Add(tc.want.Size().Div(2))); !ok || p != image.Pt(110, 70) {
				t.Fatalf("mapped center = %v, %v", p, ok)
			}
		})
	}
}

func TestViewportPlacementRequiresMeasuredCellsForPatches(t *testing.T) {
	grid := image.Pt(80, 25)
	cells := image.Rect(5, 3, 21, 8)
	measured := NewViewport(grid, image.Pt(800, 400))
	estimated := NewViewport(grid, image.Point{})
	for _, tc := range []struct {
		viewport Viewport
		pixels   image.Point
	}{
		{measured, image.Pt(10, 16)},
		{estimated, image.Point{}},
	} {
		p, ok := tc.viewport.FramePlacement(cells, ZOverText)
		want := FramePlacement{Col: 5, Row: 3, Cols: 16, Rows: 5, Z: ZOverText, CellPixels: tc.pixels}
		if !ok || p != want {
			t.Fatalf("placement = %+v, %v, want %+v", p, ok, want)
		}
	}
	if estimated.Measured || estimated.Pixels != image.Pt(640, 400) {
		t.Fatalf("unexpected logical viewport: %+v", estimated)
	}
	if _, ok := measured.FramePlacement(image.Rect(70, 5, 83, 12), 1); ok {
		t.Fatal("accepted a partially off-screen placement")
	}
	if _, ok := (Viewport{}).Fit(image.Rect(0, 0, 20, 20), cells); ok {
		t.Fatal("accepted a fit without a viewport")
	}
}

func ExampleViewport_Fit() {
	v := NewViewport(image.Pt(80, 25), image.Pt(800, 400))
	mapping, ok := v.Fit(image.Rect(0, 0, 640, 350), image.Rect(1, 1, 81, 26))
	if !ok {
		return
	}
	pixel, hit := v.CellCenter(40, 13)
	if hit {
		point, onImage := mapping.SourceAt(pixel)
		fmt.Println(mapping.Destination, point, onImage)
	}
	// Output:
	// (34,0)-(765,400) (316,175) true
}
