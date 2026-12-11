package kitty

import (
	"bytes"
	"fmt"
	"image"
	"image/draw"
	"math/rand/v2"
	"strings"
	"time"
)

// FramePlacement positions an opaque raster in terminal cells. CellPixels is
// the physical size of a cell, when known. Patches require a 1:1 pixel mapping.
type FramePlacement struct {
	Col, Row, Cols, Rows int
	CellPixels           image.Point
	Z                    int32
}

// MapsPixels reports whether the raster has a one-to-one cell placement.
func (p FramePlacement) MapsPixels(size image.Point) bool {
	return p.CellPixels.X > 0 && p.CellPixels.Y > 0 &&
		size == image.Pt(p.Cols*p.CellPixels.X, p.Rows*p.CellPixels.Y)
}

type UpdateKind string

const (
	UpdateNone     UpdateKind = "none"
	UpdateSkipped  UpdateKind = "skipped"
	UpdateMultiple UpdateKind = "multiple"
	UpdateSingle   UpdateKind = "single"
	UpdateFull     UpdateKind = "full"
)

// FrameUpdate describes a successful presentation: send accepted the
// commands. That is a local write, not an acknowledgement that the terminal
// parsed or displayed them; Probe.Sync measures that separately.
type FrameUpdate struct {
	Kind UpdateKind
	// Bytes counts the escape sequences and image data written, before
	// transport compression.
	Bytes int
	// Rectangles counts the rasters encoded: patches, edits or one full image.
	Rectangles int
	// Encode is the time spent encoding PNG data, apart from the write.
	Encode time.Duration
}

type framePatch struct {
	bounds image.Rectangle
	id     uint32
}

// Frame owns a raster and its Kitty placements on one connection. It is not
// safe for concurrent use: call it on the connection's output goroutine, and
// let send write each update whole before other output, so no text lands
// inside an image command. Close it before leaving the screen.
//
// After a successful presentation the Frame knows the submitted raster, its
// placement, and the image IDs it holds in the terminal. It assumes they
// stay there until one of these invalidates the previous frame:
//
//   - a different placement or raster size, such as after a resize, which
//     Present detects itself and answers with a full image;
//   - a failed send, which may have stopped inside an upload, so the next
//     update aborts it, frees its IDs and sends a full image;
//   - output the Frame cannot see that clears or resets the terminal, such as
//     ED 2, RIS or an alternate-screen switch, after which the caller calls
//     Invalidate;
//   - text written over the frame's cells, which the caller reports with
//     Refresh.
type Frame struct {
	// EditInPlace rewrites changed rectangles inside the uploaded image
	// (EditFrame) instead of stacking patch images over it. Set it only
	// when Probe.DetectFrames reports Edit. Edits need no 1:1 pixel
	// mapping, so scaled frames get patches too. Close keeps the setting.
	EditInPlace bool

	placement FramePlacement
	previous  *image.NRGBA
	base      uint32
	overlay   uint32
	patches   []framePatch
	uncertain []uint32
	stale     []image.Rectangle
	// interrupted is set when a write of in-place edits failed, so the
	// image may hold part of an edit and the next update must be full.
	interrupted bool
}

// editCell is the diff granularity, in raster pixels, for in-place edits on
// a frame without a 1:1 cell mapping.
var editCell = image.Pt(16, 16)

// editing reports whether updates to where can be in-place edits.
func (f *Frame) editing(where FramePlacement) bool {
	return f.EditInPlace && len(f.patches) == 0 && f.base != 0 && where == f.placement
}

// Invalidate forces a full image on the next presentation, even if no pixel
// changed. Use it after a terminal reset or clear the Frame did not write, or
// whenever the caller cannot tell what the terminal still shows. Refresh is
// the cheaper choice when only some cells were disturbed.
func (f *Frame) Invalidate() { f.previous = nil; f.stale = nil }

// Refresh marks frame-local pixel regions whose terminal cells were disturbed,
// for example by text written under the frame on a client that keeps one
// image per cell. The next presentation resends those cells even if their
// pixels did not change. Without a 1:1 pixel mapping it sends a full image.
func (f *Frame) Refresh(regions ...image.Rectangle) {
	if f.previous == nil {
		return
	}
	for _, r := range regions {
		if r = r.Intersect(f.previous.Rect); !r.Empty() {
			f.stale = append(f.stale, r)
		}
	}
}

const (
	// A cap limits terminal image state and the number of encoders per update.
	maxFramePatches = 16
	// This estimates per-image costs in pixel units for the strategy decision.
	// The chosen rectangles are the only ones encoded.
	patchCost = 512
)

// Present sends the cheapest estimated opaque update. With nil damage it
// finds changed cells by comparing next to the previous frame. Otherwise all
// changes must be inside damage: when an object moves, damage must cover
// both the pixels it left and the pixels it now covers, or the vacated ones
// keep their old picture. Damage only narrows the comparison, so a damaged
// rectangle whose pixels did not change sends nothing. The first frame and
// any new geometry use a full image. next may be reused by the caller after
// Present returns.
func (f *Frame) Present(next *image.NRGBA, where FramePlacement, damage []image.Rectangle, send func(string) error) (FrameUpdate, error) {
	return f.present(next, where, damage, nil, 0, send)
}

// PresentPatches submits an optional update within maxBytes of Kitty wire data.
// If a full frame is needed, a modal overlay is active, or the encoded patches
// exceed the budget, UpdateSkipped leaves both the frame and terminal untouched.
// The caller may then discard its tentative changes. Damage follows Present.
func (f *Frame) PresentPatches(next *image.NRGBA, where FramePlacement, damage []image.Rectangle, maxBytes int, send func(string) error) (FrameUpdate, error) {
	if maxBytes <= 0 {
		return FrameUpdate{}, fmt.Errorf("Kitty patch budget must be positive")
	}
	return f.present(next, where, damage, nil, maxBytes, send)
}

func (f *Frame) present(next *image.NRGBA, where FramePlacement, damage []image.Rectangle, overlay *image.NRGBA, maxPatchBytes int, send func(string) error) (FrameUpdate, error) {
	if next == nil || next.Rect.Empty() || next.Rect.Min != (image.Point{}) ||
		where.Col < 1 || where.Row < 1 || where.Cols < 1 || where.Rows < 1 {
		return FrameUpdate{}, fmt.Errorf("invalid Kitty frame or placement")
	}
	edits := f.editing(where)
	if maxPatchBytes > 0 && (f.overlay != 0 || !edits && !where.MapsPixels(next.Rect.Size())) {
		return FrameUpdate{Kind: UpdateSkipped}, nil
	}
	kind, boxes := f.plan(next, where, damage)
	if maxPatchBytes > 0 && kind == UpdateFull {
		return FrameUpdate{Kind: UpdateSkipped}, nil
	}
	if kind == UpdateNone && f.overlay == 0 && overlay == nil {
		return FrameUpdate{Kind: kind}, nil
	}
	var out strings.Builder
	f.abortPending(&out)
	var newIDs []uint32
	var replacement []framePatch
	var encoding time.Duration
	edits = edits && kind != UpdateFull
	for _, box := range boxes {
		start := time.Now()
		data, err := encodeFramePNG(next.SubImage(box))
		encoding += time.Since(start)
		if err != nil {
			return FrameUpdate{}, err
		}
		if edits {
			out.WriteString(EditFrame(f.base, 1, box.Min, box.Size(), data))
			if maxPatchBytes > 0 && out.Len() > maxPatchBytes {
				return FrameUpdate{Kind: UpdateSkipped}, nil
			}
			continue
		}
		// Use the same random image ID range as the door screen. IDs are
		// per raster update, including when boxes contain identical pixels.
		id := rand.Uint32()>>1 | 1<<30
		newIDs = append(newIDs, id)
		p := Placement{ImageID: id, PlacementID: 1, Col: where.Col, Row: where.Row, Cols: where.Cols, Rows: where.Rows, Z: where.Z}
		if kind != UpdateFull {
			cell := where.CellPixels
			p.Col += box.Min.X / cell.X
			p.Row += box.Min.Y / cell.Y
			p.Cols, p.Rows = box.Dx()/cell.X, box.Dy()/cell.Y
			p.Z++
			replacement = append(replacement, framePatch{bounds: box, id: id})
		}
		// A combined upload and placement works with clients that only
		// implement the baseline display command.
		out.WriteString(p.draw(data))
		if maxPatchBytes > 0 && out.Len() > maxPatchBytes {
			return FrameUpdate{Kind: UpdateSkipped}, nil
		}
	}
	var overlayID uint32
	if overlay != nil {
		start := time.Now()
		data, err := encodeFramePNG(overlay)
		encoding += time.Since(start)
		if err != nil {
			return FrameUpdate{}, err
		}
		overlayID = rand.Uint32()>>1 | 1<<30
		newIDs = append(newIDs, overlayID)
		p := Placement{ImageID: overlayID, PlacementID: 1, Col: where.Col, Row: where.Row, Cols: where.Cols, Rows: where.Rows, Z: where.Z + 2}
		out.WriteString(p.draw(data))
	}
	if kind == UpdateFull && f.base != 0 {
		out.WriteString(Delete(f.base, "I", 0))
	}
	for _, p := range f.patches {
		if kind == UpdateFull || intersects(p.bounds, boxes) {
			out.WriteString(Delete(p.id, "I", 0))
		} else {
			replacement = append(replacement, p)
		}
	}
	if f.overlay != 0 {
		out.WriteString(Delete(f.overlay, "I", 0))
	}
	if maxPatchBytes > 0 && out.Len() > maxPatchBytes {
		return FrameUpdate{Kind: UpdateSkipped}, nil
	}
	if err := send(out.String()); err != nil {
		// A write may have reached the terminal in part. Rebuild from a
		// full image on retry and retain the IDs for cleanup.
		f.interrupted = f.interrupted || edits
		f.uncertain = append(f.uncertain, newIDs...)
		if f.overlay != 0 {
			f.uncertain = append(f.uncertain, f.overlay)
		}
		return FrameUpdate{}, err
	}
	f.uncertain, f.stale, f.interrupted = nil, nil, false
	f.overlay = overlayID
	f.placement, f.patches = where, replacement
	if kind == UpdateFull {
		f.base = newIDs[0]
		if f.previous == nil || f.previous.Rect != next.Rect {
			f.previous = image.NewNRGBA(next.Rect)
		}
	}
	for _, box := range boxes {
		draw.Draw(f.previous, box, next, box.Min, draw.Src)
	}
	return FrameUpdate{Kind: kind, Bytes: out.Len(), Rectangles: len(boxes), Encode: encoding}, nil
}

// Close removes this frame's images, including any interrupted uploads.
func (f *Frame) Close(send func(string) error) error {
	var out strings.Builder
	f.abortPending(&out)
	if f.overlay != 0 {
		out.WriteString(Delete(f.overlay, "I", 0))
	}
	for _, p := range f.patches {
		out.WriteString(Delete(p.id, "I", 0))
	}
	if f.base != 0 {
		out.WriteString(Delete(f.base, "I", 0))
	}
	if out.Len() > 0 {
		if err := send(out.String()); err != nil {
			return err
		}
	}
	*f = Frame{EditInPlace: f.EditInPlace}
	return nil
}

func (f *Frame) abortPending(out *strings.Builder) {
	if len(f.uncertain) == 0 && !f.interrupted {
		return
	}
	// The prior write may have stopped inside an APC or a chunked upload.
	out.WriteString("\x1b\\")
	for _, id := range f.uncertain {
		out.WriteString(Delete(id, "I", 0))
	}
}

func (f *Frame) plan(next *image.NRGBA, where FramePlacement, damage []image.Rectangle) (UpdateKind, []image.Rectangle) {
	full := []image.Rectangle{next.Rect}
	if f.previous == nil || next.Rect != f.previous.Rect || where != f.placement || len(f.uncertain) != 0 || f.interrupted {
		return UpdateFull, full
	}
	cell := where.CellPixels
	if !where.MapsPixels(next.Rect.Size()) {
		// Edits change image data, not the cells text displaced, so a
		// refresh needs the whole placement again.
		if !f.editing(where) || len(f.stale) != 0 {
			if len(f.stale) == 0 && !pixelsChanged(f.previous, next, next.Rect) {
				return UpdateNone, nil
			}
			return UpdateFull, full
		}
		// Edits address raster pixels, so any grid works.
		cell = editCell
	}
	size := next.Rect.Size()
	grid := image.NewAlpha(image.Rect(0, 0, (size.X+cell.X-1)/cell.X, (size.Y+cell.Y-1)/cell.Y))
	cellBounds := func(r image.Rectangle) image.Rectangle {
		return image.Rect(r.Min.X/cell.X, r.Min.Y/cell.Y, (r.Max.X+cell.X-1)/cell.X, (r.Max.Y+cell.Y-1)/cell.Y)
	}
	mark := func(r image.Rectangle) {
		draw.Draw(grid, cellBounds(r), image.Opaque, image.Point{}, draw.Src)
	}
	if damage == nil {
		for y := 0; y < next.Rect.Max.Y; y += cell.Y {
			strip := image.Rect(0, y, next.Rect.Max.X, y+cell.Y).Intersect(next.Rect)
			if !pixelsChanged(f.previous, next, strip) {
				continue
			}
			for x := 0; x < next.Rect.Max.X; x += cell.X {
				r := image.Rect(x, y, x+cell.X, y+cell.Y).Intersect(next.Rect)
				if pixelsChanged(f.previous, next, r) {
					grid.Pix[grid.PixOffset(x/cell.X, y/cell.Y)] = 255
				}
			}
		}
	} else {
		for _, r := range damage {
			r = r.Intersect(next.Rect)
			if !r.Empty() && pixelsChanged(f.previous, next, r) {
				mark(r)
			}
		}
	}
	for _, r := range f.stale {
		mark(r)
	}

	// Some clients store only one image per cell. A prior patch must be
	// fully covered by its replacements before its ID can be released.
	for _, p := range f.patches {
		if anyMarked(grid, cellBounds(p.bounds)) {
			mark(p.bounds)
		}
	}
	single, multiple := patchRectangles(grid, cell)
	if single.Empty() {
		return UpdateNone, nil
	}
	// The last row and column of a coarse edit grid can overhang the raster.
	single = single.Intersect(next.Rect)
	for i := range multiple {
		multiple[i] = multiple[i].Intersect(next.Rect)
	}
	// A bounding box can extend into old patches that the cell mask missed.
	for {
		before := single
		for _, p := range f.patches {
			if single.Overlaps(p.bounds) {
				single = single.Union(p.bounds)
			}
		}
		if single == before {
			break
		}
	}
	fullCost := next.Rect.Dx()*next.Rect.Dy() + patchCost
	singleBox := []image.Rectangle{single}
	kind, boxes, cost := UpdateFull, full, fullCost
	if f.fitsPatchBudget(singleBox) && areaCost(singleBox) < cost {
		kind, boxes, cost = UpdateSingle, singleBox, areaCost(singleBox)
	}
	if len(multiple) > 1 && f.fitsPatchBudget(multiple) && areaCost(multiple) < cost {
		kind, boxes = UpdateMultiple, multiple
	}
	return kind, boxes
}

func (f *Frame) fitsPatchBudget(boxes []image.Rectangle) bool {
	count := len(boxes)
	for _, p := range f.patches {
		if !intersects(p.bounds, boxes) {
			count++
		}
	}
	return count <= maxFramePatches
}

func intersects(r image.Rectangle, boxes []image.Rectangle) bool {
	for _, box := range boxes {
		if r.Overlaps(box) {
			return true
		}
	}
	return false
}

func areaCost(boxes []image.Rectangle) int {
	cost := 0
	for _, box := range boxes {
		cost += box.Dx()*box.Dy() + patchCost
	}
	return cost
}

func pixelsChanged(a, b *image.NRGBA, rect image.Rectangle) bool {
	for y := rect.Min.Y; y < rect.Max.Y; y++ {
		i, j, n := a.PixOffset(rect.Min.X, y), b.PixOffset(rect.Min.X, y), rect.Dx()*4
		if !bytes.Equal(a.Pix[i:i+n], b.Pix[j:j+n]) {
			return true
		}
	}
	return false
}

func anyMarked(grid *image.Alpha, r image.Rectangle) bool {
	for y := r.Min.Y; y < r.Max.Y; y++ {
		start := grid.PixOffset(r.Min.X, y)
		if bytes.IndexByte(grid.Pix[start:start+r.Dx()], 255) >= 0 {
			return true
		}
	}
	return false
}

func patchRectangles(grid *image.Alpha, cell image.Point) (image.Rectangle, []image.Rectangle) {
	var union image.Rectangle
	var boxes []image.Rectangle
	for y := 0; y < grid.Rect.Max.Y; y++ {
		row := grid.Pix[grid.PixOffset(0, y):][:grid.Rect.Max.X]
		for start := 0; start < len(row); {
			offset := bytes.IndexByte(row[start:], 255)
			if offset < 0 {
				break
			}
			start += offset
			end := bytes.IndexByte(row[start:], 0)
			if end < 0 {
				end = len(row) - start
			}
			end += start
			r := image.Rect(start*cell.X, y*cell.Y, end*cell.X, (y+1)*cell.Y)
			union = union.Union(r)
			// Keep counting the bounding box after the patch budget is lost.
			if len(boxes) <= maxFramePatches {
				match := -1
				for i, box := range boxes {
					if box.Max.Y == r.Min.Y && box.Min.X == r.Min.X && box.Max.X == r.Max.X {
						match = i
						break
					}
				}
				if match >= 0 {
					boxes[match].Max.Y = r.Max.Y
				} else {
					boxes = append(boxes, r)
				}
			}
			start = end
		}
	}
	return union, boxes
}
