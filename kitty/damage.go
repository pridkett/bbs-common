package kitty

import "image"

// Damage collects the regions a screen object changed since its last
// presentation, so Frame.Present can compare only those pixels instead of
// the whole raster. Mark rectangles as they are painted, pass Take to
// Present, and the list resets for the next frame. When a caller cannot
// tell what changed, MarkAll makes Take return nil, which asks Present to
// compare the whole raster. The zero value has nothing marked. A Damage is
// not safe for concurrent use.
type Damage struct {
	rects []image.Rectangle
	all   bool
}

// maxDamageRects bounds the list. Past it, rectangles merge into their
// bounding box, which only widens the comparison.
const maxDamageRects = 32

// Mark records changed regions. Empty rectangles are ignored, and a region
// inside one already marked adds nothing.
func (d *Damage) Mark(rects ...image.Rectangle) {
	if d.all {
		return
	}
next:
	for _, r := range rects {
		r = r.Canon()
		if r.Empty() {
			continue
		}
		for i, old := range d.rects {
			switch {
			case r.In(old):
				continue next
			case old.In(r):
				d.rects[i] = r
				continue next
			}
		}
		if len(d.rects) == maxDamageRects {
			bounds := r
			for _, old := range d.rects {
				bounds = bounds.Union(old)
			}
			d.rects = append(d.rects[:0], bounds)
			continue
		}
		d.rects = append(d.rects, r)
	}
}

// MarkAll records that anything may have changed.
func (d *Damage) MarkAll() { d.all, d.rects = true, d.rects[:0] }

// Empty reports whether nothing was marked.
func (d *Damage) Empty() bool { return !d.all && len(d.rects) == 0 }

// Take returns the marked regions for Present and resets the list: nil after
// MarkAll (compare everything) and an empty, non-nil slice when nothing was
// marked (send nothing).
func (d *Damage) Take() []image.Rectangle {
	if d.all {
		d.all = false
		return nil
	}
	out := append(make([]image.Rectangle, 0, len(d.rects)), d.rects...)
	d.rects = d.rects[:0]
	return out
}
