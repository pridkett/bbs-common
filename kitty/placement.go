package kitty

import (
	"fmt"
	"hash/fnv"
	"strconv"
	"strings"
)

// Stacking orders for placements relative to terminal text. Kitty draws
// negative z-indices under text; below ZUnderBackgrounds an image also sits
// under cells that have a non-default background color.
const (
	ZUnderText        int32 = -1
	ZUnderBackgrounds int32 = -1_073_741_825
	ZOverText         int32 = 1
)

// reservedIDs are image IDs this module already uses for probing.
const reservedIDs = 1 << 16

// ContentID derives a stable, nonzero image ID from encoded image data, so
// the same asset keeps one ID across screens and calls. IDs below 65536 are
// left for callers' fixed IDs and the capability probe.
func ContentID(data []byte) uint32 {
	h := fnv.New32a()
	h.Write(data)
	id := h.Sum32()
	if id < reservedIDs {
		id += reservedIDs
	}
	return id
}

// Transmit returns the sequences that upload PNG data under id without
// displaying it. Place it afterwards with a Placement.
func Transmit(id uint32, png []byte) string {
	return UploadPNG(png, "a=t", "f=100", "t=d", "i="+strconv.FormatUint(uint64(id), 10), "q=2")
}

// Placement displays an uploaded image in a one-based cell rectangle. A
// nonzero PlacementID lets the same image appear several times and lets a
// later placement with that ID move it without uploading again.
type Placement struct {
	ImageID     uint32
	PlacementID uint32
	Row, Col    int
	Cols, Rows  int
	Z           int32
}

// String moves the cursor to the placement's cell and displays the image
// there without moving the cursor afterwards.
func (p Placement) String() string {
	return p.cursor() + "\x1b_G" + strings.Join(append(p.options("a=p"), "C=1", "q=2"), ",") + "\x1b\\"
}

func (p Placement) draw(data []byte) string {
	return p.cursor() + UploadPNG(data, append(p.options("a=T"), "f=100", "C=1", "q=2")...)
}

func (p Placement) cursor() string { return fmt.Sprintf("\x1b[%d;%dH", p.Row, p.Col) }

func (p Placement) options(fields ...string) []string {
	fields = append(fields, "i="+strconv.FormatUint(uint64(p.ImageID), 10))
	if p.PlacementID != 0 {
		fields = append(fields, "p="+strconv.FormatUint(uint64(p.PlacementID), 10))
	}
	if p.Cols > 0 {
		fields = append(fields, "c="+strconv.Itoa(p.Cols))
	}
	if p.Rows > 0 {
		fields = append(fields, "r="+strconv.Itoa(p.Rows))
	}
	if p.Z != 0 {
		fields = append(fields, "z="+strconv.FormatInt(int64(p.Z), 10))
	}
	return fields
}

// Remove deletes only this placement, keeping the image data for reuse.
func (p Placement) Remove() string { return Delete(p.ImageID, "i", p.PlacementID) }

// ClearPlacements removes every visible placement while keeping uploaded
// image data, so screens can be redrawn without uploading again.
func ClearPlacements() string { return "\x1b_Ga=d,d=a,q=2\x1b\\" }

// Bank remembers which images one connection has already received, so each
// asset is uploaded once per connection. A Bank is not safe for concurrent
// use; keep it with the connection's output.
type Bank struct {
	sent map[uint32]bool
}

// Ensure returns the upload for data under its content ID the first time
// that ID is requested, and nothing afterwards.
func (b *Bank) Ensure(data []byte) (id uint32, upload string) {
	id = ContentID(data)
	if b.sent[id] {
		return id, ""
	}
	if b.sent == nil {
		b.sent = make(map[uint32]bool)
	}
	b.sent[id] = true
	return id, Transmit(id, data)
}

// Reset frees every image the bank uploaded, for use when graphics are
// turned off during a call. It returns the sequences that free them.
func (b *Bank) Reset() string {
	var out strings.Builder
	for id := range b.sent {
		out.WriteString(Delete(id, "I", 0))
	}
	b.sent = nil
	return out.String()
}
