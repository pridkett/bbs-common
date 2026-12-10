package terminal

import (
	"image"

	"github.com/pridkett/bbs-common/kitty"
)

// KittyImage holds a directly transmitted image with a default cell footprint.
type KittyImage = kitty.Image

// NewKittyImage encodes img once for placement at a default size in cells.
func NewKittyImage(img image.Image, id, cols, rows int) (*KittyImage, error) {
	return kitty.NewImage(img, id, cols, rows)
}

func imageCols(i *KittyImage) int { cols, _ := i.Size(); return cols }
func imageRows(i *KittyImage) int { _, rows := i.Size(); return rows }
