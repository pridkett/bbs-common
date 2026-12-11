package kitty

import (
	"bytes"
	"image/png"
	"maps"
	"slices"
	"strings"
)

// DefaultBankLimit is the decoded image memory a Bank keeps stored in the
// terminal when its Limit is zero.
const DefaultBankLimit = 64 << 20

// Bank keeps immutable image assets for one connection. It tracks each
// asset's upload apart from its visible placements, so an asset is uploaded
// once, placed, moved and removed any number of times, and freed only when
// the bank needs room or the caller releases it. A Bank is not safe for
// concurrent use; keep it with the connection's output.
//
// The terminal is assumed to keep what the bank sent. Tell the bank when it
// may not: Lost after output that drops every image (see DropWatch), Missing
// when one image is known to be gone. The next Ensure or Show uploads the
// asset again, and Restore resends every placement the bank still records.
type Bank struct {
	// Limit caps the decoded size, width × height × 4 bytes, of the images
	// the bank keeps stored in the terminal. Zero means DefaultBankLimit and
	// a negative Limit means no cap. Before an upload that would pass the
	// cap, the bank frees the least recently used assets that have no
	// placement. Placed assets are never freed for room, so a screen that
	// shows more than Limit at once still gets all of its images.
	Limit int

	assets map[uint32]*bankAsset
	stored int
	clock  uint64
}

type bankAsset struct {
	data       []byte
	cost       int
	uploaded   bool
	used       uint64
	placements map[uint32]Placement
}

// Ensure returns the upload for data under its content ID, or nothing if the
// terminal already holds it. The upload may start by freeing other assets
// to stay within Limit. The bank keeps data for Restore, so the caller must
// not modify it afterwards.
func (b *Bank) Ensure(data []byte) (id uint32, upload string) {
	id = ContentID(data)
	a := b.assets[id]
	if a == nil {
		if b.assets == nil {
			b.assets = make(map[uint32]*bankAsset)
		}
		a = &bankAsset{data: data, cost: decodedSize(data)}
		b.assets[id] = a
	}
	b.clock++
	a.used = b.clock
	if a.uploaded {
		return id, ""
	}
	var out strings.Builder
	b.upload(id, a, &out)
	return id, out.String()
}

func (b *Bank) upload(id uint32, a *bankAsset, out *strings.Builder) {
	b.makeRoom(a.cost, out)
	out.WriteString(Transmit(id, a.data))
	a.uploaded = true
	b.stored += a.cost
}

// makeRoom frees unplaced assets, least recently used first, until need more
// bytes fit within the limit or nothing else can go.
func (b *Bank) makeRoom(need int, out *strings.Builder) {
	limit := b.Limit
	if limit == 0 {
		limit = DefaultBankLimit
	}
	if limit < 0 {
		return
	}
	for b.stored+need > limit {
		var victim uint32
		var oldest *bankAsset
		for id, a := range b.assets {
			if a.uploaded && len(a.placements) == 0 && (oldest == nil || a.used < oldest.used) {
				victim, oldest = id, a
			}
		}
		if oldest == nil {
			return
		}
		out.WriteString(b.Release(victim))
	}
}

// Show uploads data if needed and places it at where, whose ImageID it
// replaces. Showing again with the same PlacementID moves the placement
// without uploading again.
func (b *Bank) Show(data []byte, where Placement) string {
	id, upload := b.Ensure(data)
	where.ImageID = id
	return upload + b.Place(where)
}

// Place displays an asset the bank holds and records the placement, so
// Remove, ClearPlacements and Restore know about it, and so the asset is not
// freed for room while it is on screen. A placement of an image the bank
// does not hold is returned but not recorded.
func (b *Bank) Place(where Placement) string {
	if a := b.assets[where.ImageID]; a != nil {
		if a.placements == nil {
			a.placements = make(map[uint32]Placement)
		}
		a.placements[where.PlacementID] = where
		b.clock++
		a.used = b.clock
	}
	return where.String()
}

// Remove deletes one placement and keeps the image data for reuse.
func (b *Bank) Remove(where Placement) string {
	if a := b.assets[where.ImageID]; a != nil {
		delete(a.placements, where.PlacementID)
		b.dropUnplaced()
	}
	return where.Remove()
}

// ClearPlacements removes every visible placement and keeps the image data,
// for leaving a full-screen view that may be entered again.
func (b *Bank) ClearPlacements() string {
	for _, a := range b.assets {
		a.placements = nil
	}
	b.dropUnplaced()
	return ClearPlacements()
}

// Release frees one asset's data and its placements in the terminal and
// forgets the asset.
func (b *Bank) Release(id uint32) string {
	a := b.assets[id]
	if a == nil {
		return ""
	}
	delete(b.assets, id)
	if !a.uploaded {
		return ""
	}
	b.stored -= a.cost
	return Delete(id, "I", 0)
}

// Reset frees every image the bank uploaded, for use when graphics are
// turned off during a call. It returns the sequences that free them.
func (b *Bank) Reset() string {
	var out strings.Builder
	for _, id := range b.ids() {
		out.WriteString(b.Release(id))
	}
	*b = Bank{Limit: b.Limit}
	return out.String()
}

// Lost records that the terminal may have dropped every image, for example
// after a clear or reset the bank did not write. Nothing is sent. Each asset
// is uploaded again when next ensured or restored.
func (b *Bank) Lost() {
	for _, a := range b.assets {
		a.uploaded = false
	}
	b.stored = 0
	b.dropUnplaced()
}

// Missing records that the terminal no longer holds image id, so the next
// Ensure, Show or Restore uploads it again.
func (b *Bank) Missing(id uint32) {
	if a := b.assets[id]; a != nil && a.uploaded {
		a.uploaded = false
		b.stored -= a.cost
		b.dropUnplaced()
	}
}

// dropUnplaced forgets assets that are neither stored nor on screen.
func (b *Bank) dropUnplaced() {
	for id, a := range b.assets {
		if !a.uploaded && len(a.placements) == 0 {
			delete(b.assets, id)
		}
	}
}

// Restore uploads every placed asset the terminal no longer holds and sends
// every recorded placement again. It is the full fallback after Lost or
// Missing: the placements return where they were, over whatever text the
// caller redraws.
func (b *Bank) Restore() string {
	var out strings.Builder
	for _, id := range b.ids() {
		a := b.assets[id]
		if len(a.placements) == 0 {
			continue
		}
		if !a.uploaded {
			b.upload(id, a, &out)
		}
		for _, pid := range slices.Sorted(maps.Keys(a.placements)) {
			out.WriteString(a.placements[pid].String())
		}
	}
	return out.String()
}

// Stored is the decoded size of the images the bank believes the terminal
// holds, in bytes.
func (b *Bank) Stored() int { return b.stored }

func (b *Bank) ids() []uint32 { return slices.Sorted(maps.Keys(b.assets)) }

// decodedSize is the RGBA memory a terminal needs for a PNG, or its encoded
// size if the header cannot be read.
func decodedSize(data []byte) int {
	cfg, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return len(data)
	}
	return cfg.Width * cfg.Height * 4
}
