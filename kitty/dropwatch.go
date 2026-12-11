package kitty

import (
	"bytes"
	"slices"
)

// imageDrops are sequences after which a terminal may have discarded stored
// images. Kitty and Ghostty delete images without a visible placement on a
// full clear (ED 2 or ED 3) and on a reset (RIS), and keep separate images
// for the alternate screen.
var imageDrops = [][]byte{
	[]byte("\x1b[2J"), []byte("\x1b[3J"), []byte("\x1bc"),
	[]byte("\x1b[?1049"), []byte("\x1b[?1047"), []byte("\x1b[?47h"), []byte("\x1b[?47l"),
}

// placementClear starts ClearPlacements. The specification keeps image data,
// but some clients, such as the xterm.js image addon, free it too.
var placementClear = []byte("\x1b_Ga=d,d=a")

// DropWatch notices output that can make a terminal discard stored images,
// including sequences split across writes. Pass every write of a
// connection's output to Scan, such as a door's relayed output, and call
// Bank.Lost and Frame.Invalidate when it reports a drop. It is not safe for
// concurrent use.
type DropWatch struct {
	// PlacementClearFreesData counts ClearPlacements as a drop, for clients
	// that free image data when every placement is deleted.
	PlacementClearFreesData bool

	tail []byte
}

// Scan reports whether p, joined to the end of the previous write, holds a
// sequence after which stored images may be gone.
func (w *DropWatch) Scan(p []byte) bool {
	found := false
	for _, seq := range imageDrops {
		found = found || w.contains(p, seq)
	}
	if w.PlacementClearFreesData {
		found = found || w.contains(p, placementClear)
	}
	const keep = 16 // at least the longest sequence less one byte
	w.tail = append(w.tail, p...)
	w.tail = append(w.tail[:0], w.tail[max(0, len(w.tail)-keep):]...)
	return found
}

// contains reports whether seq is in p or starts in the previous write and
// ends in p, so a sequence is reported once.
func (w *DropWatch) contains(p, seq []byte) bool {
	if bytes.Contains(p, seq) {
		return true
	}
	n := len(seq) - 1
	seam := append(slices.Clone(w.tail[max(0, len(w.tail)-n):]), p[:min(len(p), n)]...)
	return bytes.Contains(seam, seq)
}
