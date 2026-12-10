package kitty

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"
)

// Layer draws Image from its minimum corner into Bounds, in frame-local
// pixels. Opacity multiplies its alpha, from 0 (hidden) to 255 (unchanged).
type Layer struct {
	Bounds  image.Rectangle
	Image   image.Image
	Opacity uint8
}

// Compose copies base and blends layers in order, from back to front. A nil
// base starts with transparent pixels. A supplied base must cover dst from its
// minimum corner. Source images may have nonzero origins and must not alias dst.
func Compose(dst draw.Image, base image.Image, layers ...Layer) {
	if base == nil {
		base = image.Transparent
	}
	draw.Draw(dst, dst.Bounds(), base, base.Bounds().Min, draw.Src)
	for _, layer := range layers {
		if layer.Image == nil || layer.Opacity == 0 {
			continue
		}
		var mask image.Image
		if layer.Opacity < 255 {
			mask = image.NewUniform(color.Alpha{A: layer.Opacity})
		}
		draw.DrawMask(dst, layer.Bounds, layer.Image, layer.Image.Bounds().Min, mask, image.Point{}, draw.Over)
	}
}

// LayerCapabilities describes verified terminal behavior. The direct Kitty
// graphics probe does not establish either capability.
type LayerCapabilities struct {
	StackedAlpha       bool // overlapping placements blend and reveal the base on deletion
	SynchronizedOutput bool // DEC private mode 2026
}

// PresentLayers temporarily covers an opaque base without laying it out again.
// Supply the same base with no layers to dismiss. On clients with verified
// stacking and 1:1 placement it uploads only a transparent overlay, then
// removes that placement on dismissal. The portable path composites a raster
// and presents it in the base's exact footprint.
func (f *Frame) PresentLayers(base *image.NRGBA, where FramePlacement, layers []Layer, caps LayerCapabilities, send func(string) error) error {
	if len(layers) == 0 || base == nil || base.Bounds().Empty() || base.Bounds().Min != (image.Point{}) {
		_, err := f.Present(base, where, nil, caps.writer(send))
		return err
	}
	write := caps.writer(send)
	if !caps.StackedAlpha || !where.MapsPixels(base.Bounds().Size()) || where.Z > math.MaxInt32-2 {
		composed := image.NewNRGBA(base.Bounds())
		Compose(composed, base, layers...)
		_, err := f.Present(composed, where, nil, write)
		return err
	}

	art := image.NewNRGBA(base.Bounds())
	Compose(art, nil, layers...)
	_, err := f.present(base, where, nil, art, 0, write)
	return err
}

func (caps LayerCapabilities) writer(send func(string) error) func(string) error {
	if !caps.SynchronizedOutput {
		return send
	}
	return func(output string) error {
		const end = "\x1b[?2026l"
		if err := send("\x1b[?2026h" + output + end); err != nil {
			// The failed write could have stopped inside a Kitty APC.
			return errors.Join(err, send("\x1b\\"+end))
		}
		return nil
	}
}

func encodeFramePNG(art image.Image) ([]byte, error) {
	var data bytes.Buffer
	err := (&png.Encoder{CompressionLevel: png.BestSpeed}).Encode(&data, art)
	return data.Bytes(), err
}
