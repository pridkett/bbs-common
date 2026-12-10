package kitty

import "image"

// Viewport describes a terminal grid and its drawable pixels. Cells are
// addressed from (1, 1); pixel rectangles have an origin of (0, 0).
// Measured distinguishes reported dimensions from a logical fallback.
type Viewport struct {
	Cells    image.Point
	Pixels   image.Point
	Measured bool
}

// NewViewport takes the reported pixel size of the drawable grid. Pass a
// zero pixel size when it is unknown to use a logical 8×16 raster per cell.
func NewViewport(cells, pixels image.Point) Viewport {
	if cells.X <= 0 || cells.Y <= 0 {
		return Viewport{}
	}
	if pixels.X <= 0 || pixels.Y <= 0 {
		return Viewport{Cells: cells, Pixels: image.Pt(cells.X*8, cells.Y*16)}
	}
	return Viewport{Cells: cells, Pixels: pixels, Measured: true}
}

// CellBox maps a one-based, half-open rectangle of cells to a pixel box.
func (v Viewport) CellBox(cells image.Rectangle) (image.Rectangle, bool) {
	if v.Cells.X <= 0 || v.Cells.Y <= 0 || v.Pixels.X <= 0 || v.Pixels.Y <= 0 {
		return image.Rectangle{}, false
	}
	grid := image.Rect(1, 1, v.Cells.X+1, v.Cells.Y+1)
	if cells.Empty() || !cells.In(grid) {
		return image.Rectangle{}, false
	}
	minimum := cells.Min.Sub(image.Pt(1, 1))
	maximum := cells.Max.Sub(image.Pt(1, 1))
	box := image.Rect(
		scaleCoordinate(minimum.X, v.Pixels.X, v.Cells.X),
		scaleCoordinate(minimum.Y, v.Pixels.Y, v.Cells.Y),
		scaleCoordinate(maximum.X, v.Pixels.X, v.Cells.X),
		scaleCoordinate(maximum.Y, v.Pixels.Y, v.Cells.Y),
	)
	return box, !box.Empty()
}

// CellCenter gives the device-pixel center of a reported mouse cell.
func (v Viewport) CellCenter(col, row int) (image.Point, bool) {
	box, ok := v.CellBox(image.Rectangle{Min: image.Pt(col, row), Max: image.Pt(col+1, row+1)})
	if !ok {
		return image.Point{}, false
	}
	return box.Min.Add(box.Size().Div(2)), true
}

// Mapping relates source pixels to the fitted pixel rectangle on the terminal.
type Mapping struct {
	Source      image.Rectangle
	Destination image.Rectangle
}

// Fit centers an aspect-preserving raster within cells, rounded to pixel
// edges. Draw the raster using the returned Destination to share this
// geometry with hit testing.
func (v Viewport) Fit(source, cells image.Rectangle) (Mapping, bool) {
	box, ok := v.CellBox(cells)
	if !ok || source.Empty() {
		return Mapping{}, false
	}
	w, h := box.Dx(), box.Dy()
	if int64(w)*int64(source.Dy()) > int64(h)*int64(source.Dx()) {
		w = max(1, scaleCoordinate(h, source.Dx(), source.Dy()))
	} else {
		h = max(1, scaleCoordinate(w, source.Dy(), source.Dx()))
	}
	size := image.Pt(w, h)
	start := box.Min.Add(box.Size().Sub(size).Div(2))
	return Mapping{Source: source, Destination: image.Rectangle{Min: start, Max: start.Add(size)}}, true
}

// SourceAt maps a device pixel back to the source. Points in letterbox margins
// or beyond the viewport have no source coordinate.
func (m Mapping) SourceAt(pixel image.Point) (image.Point, bool) {
	if m.Source.Empty() || !pixel.In(m.Destination) {
		return image.Point{}, false
	}
	relative := pixel.Sub(m.Destination.Min)
	return m.Source.Min.Add(image.Pt(
		scaleCoordinate(relative.X, m.Source.Dx(), m.Destination.Dx()),
		scaleCoordinate(relative.Y, m.Source.Dy(), m.Destination.Dy()),
	)), true
}

// FramePlacement describes an opaque frame covering cells. It provides the
// exact cell dimensions for patching when the measured grid divides evenly.
func (v Viewport) FramePlacement(cells image.Rectangle, z int32) (FramePlacement, bool) {
	if _, ok := v.CellBox(cells); !ok {
		return FramePlacement{}, false
	}
	p := FramePlacement{Col: cells.Min.X, Row: cells.Min.Y, Cols: cells.Dx(), Rows: cells.Dy(), Z: z}
	if v.Measured && v.Pixels.X%v.Cells.X == 0 && v.Pixels.Y%v.Cells.Y == 0 {
		p.CellPixels = image.Pt(v.Pixels.X/v.Cells.X, v.Pixels.Y/v.Cells.Y)
	}
	return p, true
}

func scaleCoordinate(n, size, span int) int {
	return int(int64(n) * int64(size) / int64(span))
}
