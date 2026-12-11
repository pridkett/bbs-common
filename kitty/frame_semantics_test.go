package kitty

import (
	"context"
	"errors"
	"image"
	"image/color"
	"image/draw"
	"io"
	"math/rand/v2"
	"net"
	"strings"
	"testing"
	"time"
)

func semanticsFrame() (*image.NRGBA, FramePlacement) {
	img := image.NewNRGBA(image.Rect(0, 0, 320, 192))
	draw.Draw(img, img.Bounds(), image.NewUniform(color.NRGBA{B: 80, A: 255}), image.Point{}, draw.Src)
	return img, FramePlacement{Row: 1, Col: 1, Cols: 40, Rows: 12, CellPixels: image.Pt(8, 16)}
}

func TestFrameDamageMustCoverVacatedPixels(t *testing.T) {
	background := color.NRGBA{B: 80, A: 255}
	sprite := color.NRGBA{R: 255, G: 255, A: 255}
	from, to := image.Rect(16, 16, 32, 32), image.Rect(96, 64, 112, 80)
	for _, tt := range []struct {
		name   string
		damage []image.Rectangle
		clean  bool
	}{
		{"compared", nil, true},
		{"old and new rectangles", []image.Rectangle{from, to}, true},
		{"new rectangle only", []image.Rectangle{to}, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			img, where := semanticsFrame()
			draw.Draw(img, from, image.NewUniform(sprite), image.Point{}, draw.Src)
			var frame Frame
			sink := func(string) error { return nil }
			if _, err := frame.Present(img, where, nil, sink); err != nil {
				t.Fatal(err)
			}
			draw.Draw(img, from, image.NewUniform(background), image.Point{}, draw.Src)
			draw.Draw(img, to, image.NewUniform(sprite), image.Point{}, draw.Src)
			got, err := frame.Present(img, where, tt.damage, sink)
			if err != nil || got.Kind == UpdateNone || got.Kind == UpdateFull {
				t.Fatalf("move = %+v, %v", got, err)
			}
			// The presenter's record of the terminal shows what was sent.
			left := frame.previous.NRGBAAt(from.Min.X, from.Min.Y) == background
			if left != tt.clean {
				t.Fatalf("vacated pixels sent = %t, want %t", left, tt.clean)
			}
			if frame.previous.NRGBAAt(to.Min.X, to.Min.Y) != sprite {
				t.Fatal("the sprite's new position was not sent")
			}
		})
	}
}

func TestFrameKeepsPatchCountBounded(t *testing.T) {
	img, where := semanticsFrame()
	var frame Frame
	var output string
	send := func(text string) error { output += text; return nil }
	if _, err := frame.Present(img, where, nil, send); err != nil {
		t.Fatal(err)
	}
	rng := rand.New(rand.NewPCG(1, 2))
	for range 200 {
		for range 1 + rng.IntN(24) {
			x, y := rng.IntN(40)*8, rng.IntN(12)*16
			img.SetNRGBA(x+rng.IntN(8), y+rng.IntN(16), color.NRGBA{R: uint8(rng.Uint32()), A: 255})
		}
		output = ""
		got, err := frame.Present(img, where, nil, send)
		if err != nil {
			t.Fatal(err)
		}
		if len(frame.patches) > maxFramePatches || got.Rectangles > maxFramePatches {
			t.Fatalf("%d live patches after %+v, cap %d", len(frame.patches), got, maxFramePatches)
		}
		if got.Kind != UpdateNone && got.Encode <= 0 {
			t.Fatalf("encoding time not measured: %+v", got)
		}
		if got.Bytes != len(output) {
			t.Fatalf("Bytes = %d, wrote %d", got.Bytes, len(output))
		}
	}
	if string(frame.previous.Pix) != string(img.Pix) {
		t.Fatal("remembered frame drifted from the submitted raster")
	}
}

func TestFrameRepaintsAfterResizeAndReset(t *testing.T) {
	img, where := semanticsFrame()
	var frame Frame
	var output string
	send := func(text string) error { output = text; return nil }
	if _, err := frame.Present(img, where, nil, send); err != nil {
		t.Fatal(err)
	}
	base := frame.base

	// A resize moves the placement: the old image goes, a full one comes.
	where.Col, where.Row = 5, 3
	if got, err := frame.Present(img, where, nil, send); err != nil || got.Kind != UpdateFull ||
		!strings.Contains(output, Delete(base, "I", 0)) {
		t.Fatalf("resize = %+v, %v", got, err)
	}
	if got, _ := frame.Present(img, where, nil, send); got.Kind != UpdateNone {
		t.Fatalf("unchanged frame after resize = %+v", got)
	}

	// A reset the frame did not write drops its images. Unchanged pixels
	// must still be sent again once the caller invalidates the frame.
	frame.Invalidate()
	if got, err := frame.Present(img, where, []image.Rectangle{}, send); err != nil || got.Kind != UpdateFull {
		t.Fatalf("present after reset = %+v, %v", got, err)
	}
}

func TestProbeSyncWaitsForTheTerminal(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	server, client := net.Pipe()
	defer server.Close()
	defer client.Close()
	keys, probe := Input(ctx, pump(ctx, server))
	type result struct {
		rtt time.Duration
		err error
	}
	results := make(chan result, 1)
	go func() {
		rtt, err := probe.Sync(ctx, server)
		results <- result{rtt, err}
	}()
	request := make([]byte, 3)
	if _, err := io.ReadFull(client, request); err != nil || string(request) != "\x1b[c" {
		t.Fatalf("request = %q (%v)", request, err)
	}
	select {
	case r := <-results:
		t.Fatalf("Sync returned before the answer: %+v", r)
	case <-time.After(20 * time.Millisecond):
	}
	if _, err := io.WriteString(client, "k\x1b[?62;22c"); err != nil {
		t.Fatal(err)
	}
	if r := <-results; r.err != nil || r.rtt < 20*time.Millisecond {
		t.Fatalf("Sync = %+v", r)
	}
	if got := <-keys; got != 'k' {
		t.Fatalf("key = %q", got)
	}

	// Silence is reported, not mistaken for an answer.
	go func() { _, _ = io.ReadFull(client, request) }()
	if _, err := probe.Sync(ctx, server); !errors.Is(err, ErrNoAnswer) {
		t.Fatalf("unanswered Sync = %v", err)
	}
}
