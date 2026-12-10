package kitty

import (
	"errors"
	"image"
	"image/color"
	"strings"
	"testing"
)

func TestComposeClipsAndBlendsLayers(t *testing.T) {
	dst := image.NewNRGBA(image.Rect(0, 0, 4, 2))
	panel := image.NewNRGBA(image.Rect(10, 20, 12, 21))
	panel.SetNRGBA(10, 20, color.NRGBA{R: 255, A: 255})
	panel.SetNRGBA(11, 20, color.NRGBA{G: 255, A: 255})
	Compose(dst, image.NewUniform(color.White),
		Layer{Bounds: dst.Bounds(), Image: image.NewUniform(color.Black), Opacity: 128},
		Layer{Bounds: image.Rect(-1, 0, 1, 1), Image: panel, Opacity: 255},
	)
	if got := dst.NRGBAAt(0, 0); got != (color.NRGBA{G: 255, A: 255}) {
		t.Fatalf("clipped panel pixel = %v", got)
	}
	if got := dst.NRGBAAt(1, 0); got != (color.NRGBA{R: 127, G: 127, B: 127, A: 255}) {
		t.Fatalf("dimmed backdrop pixel = %v", got)
	}
}

func TestFrameRecoversFromInterruptedLayerUpload(t *testing.T) {
	var f Frame
	base := image.NewNRGBA(image.Rect(0, 0, 8, 16))
	Compose(base, image.NewUniform(color.White))
	where := FramePlacement{Col: 1, Row: 1, Cols: 1, Rows: 1, CellPixels: base.Bounds().Size(), Z: 10}
	var output string
	send := func(s string) error { output += s; return nil }
	if _, err := f.Present(base, where, nil, send); err != nil {
		t.Fatal(err)
	}
	caps := LayerCapabilities{StackedAlpha: true, SynchronizedOutput: true}
	layers := []Layer{{Bounds: base.Bounds(), Image: image.NewUniform(color.Black), Opacity: 128}}
	writeErr := errors.New("interrupted")
	output = ""
	if err := f.PresentLayers(base, where, layers, caps, func(s string) error {
		output += s
		if strings.HasPrefix(s, "\x1b[?2026h") {
			return writeErr
		}
		return nil
	}); !errors.Is(err, writeErr) {
		t.Fatalf("presentation error = %v", err)
	}
	if !strings.HasSuffix(output, "\x1b\\\x1b[?2026l") {
		t.Fatal("interrupted write did not end synchronized output")
	}
	output = ""
	if err := f.PresentLayers(base, where, nil, caps, send); err != nil {
		t.Fatal(err)
	}
	if strings.Count(output, "a=T") != 1 || !strings.Contains(output, "a=d,d=I") {
		t.Fatal("recovery did not replace the base and release the interrupted upload")
	}
}
