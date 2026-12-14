package kitty

import (
	"context"
	"errors"
	"image"
	"image/color"
	"image/draw"
	"io"
	"net"
	"strings"
	"testing"
	"time"
)

// kitty echoes the frame number in replies to frame and animation commands,
// and the browser addon rejects actions it lacks. Both must be read, and a
// reply about another image (ID 310) must stay keystrokes.
func TestDetectFramesReadsKittyAndBrowserReplies(t *testing.T) {
	for _, tt := range []struct {
		name          string
		edit, animate string // replies, empty for none
		want          FrameCapabilities
	}{
		{"kitty", kittyReply + ",r=1;OK\x1b\\", kittyReply + ",r=1;OK\x1b\\", FrameCapabilities{Edit: true, Animate: true}},
		{"edits only", kittyReply + ",r=1;OK\x1b\\", kittyReply + ";EINVAL:unsupported action\x1b\\", FrameCapabilities{Edit: true}},
		{"neither", kittyReply + ";EINVAL:unsupported action\x1b\\", "", FrameCapabilities{}},
		{"silent", "", "", FrameCapabilities{}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			server, client := net.Pipe()
			defer server.Close()
			defer client.Close()
			keys, probe := Input(ctx, pump(ctx, server))
			result := make(chan FrameCapabilities, 1)
			go func() {
				caps, err := probe.DetectFrames(ctx, server)
				if err != nil {
					t.Error(err)
				}
				result <- caps
			}()
			answer := func(want, reply string) {
				t.Helper()
				query := readQuery(t, client, "\x1b[c")
				if !strings.Contains(query, want) {
					t.Fatalf("query %q lacks %q", query, want)
				}
				if _, err := io.WriteString(client, "\x1b_Gi=310;OK\x1b\\"+reply+"\x1b[?62;22c"); err != nil {
					t.Fatal(err)
				}
			}
			answer("a=f,i=31,r=1,", tt.edit)
			if tt.want.Edit {
				answer("a=a,i=31,s=1", tt.animate)
			} else {
				readQuery(t, client, "q=2\x1b\\") // frees the probe image
			}
			if got := <-result; got != tt.want {
				t.Fatalf("capabilities = %+v, want %+v", got, tt.want)
			}
			want := "\x1b_Gi=310;OK\x1b\\"
			if tt.want.Edit {
				want += want
			}
			for i := range len(want) {
				select {
				case got := <-keys:
					if got != want[i] {
						t.Fatalf("key %d = %q, want %q", i, got, want[i])
					}
				case <-ctx.Done():
					t.Fatal("missing key")
				}
			}
		})
	}
}

// readQuery reads one probe write, up to and including end.
func readQuery(t *testing.T, client net.Conn, end string) string {
	t.Helper()
	var query []byte
	b := make([]byte, 1)
	for !strings.HasSuffix(string(query), end) {
		if _, err := client.Read(b); err != nil {
			t.Fatal(err)
		}
		query = append(query, b[0])
	}
	return string(query)
}

func TestFrameCommands(t *testing.T) {
	for _, tt := range []struct{ got, want string }{
		{CopyFrame(9, 2, 1, image.Rect(16, 0, 32, 16), image.Pt(40, 8), false),
			"\x1b_Ga=c,i=9,r=2,c=1,X=16,Y=0,w=16,h=16,x=40,y=8,C=1,q=2\x1b\\"},
		{CopyFrame(9, 2, 1, image.Rect(0, 0, 4, 4), image.Pt(0, 0), true),
			"\x1b_Ga=c,i=9,r=2,c=1,X=0,Y=0,w=4,h=4,x=0,y=0,q=2\x1b\\"},
		{Animate(9, AnimationLoop, 0), "\x1b_Ga=a,i=9,s=3,v=1,q=2\x1b\\"},
		{Animate(9, AnimationLoop, 2), "\x1b_Ga=a,i=9,s=3,v=3,q=2\x1b\\"},
		{ShowFrame(9, 4), "\x1b_Ga=a,i=9,c=4,q=2\x1b\\"},
		{SetFrameGap(9, 2, 120), "\x1b_Ga=a,i=9,r=2,z=120,q=2\x1b\\"},
		{AddFrame(9, -1, []byte{1}), "\x1b_Ga=f,f=100,i=9,q=2,z=-1,m=0;AQ==\x1b\\"},
		{EditFrame(9, 1, image.Pt(8, 16), image.Pt(4, 2), []byte{1}),
			"\x1b_Ga=f,f=100,i=9,r=1,x=8,y=16,s=4,v=2,X=1,q=2,m=0;AQ==\x1b\\"},
	} {
		if tt.got != tt.want {
			t.Errorf("got  %q\nwant %q", tt.got, tt.want)
		}
	}
}

func TestSheetPlacesTilesBySourceRectangle(t *testing.T) {
	sheet := Sheet{ImageID: 77, Tile: image.Pt(16, 32), Columns: 4}
	if got := sheet.TileBounds(5); got != image.Rect(16, 32, 32, 64) {
		t.Fatalf("tile 5 = %v", got)
	}
	p := sheet.Place(5, Placement{PlacementID: 3, Row: 2, Col: 4, Cols: 2, Rows: 2, Offset: image.Pt(3, 0)})
	want := "\x1b[2;4H\x1b_Ga=p,i=77,p=3,c=2,r=2,x=16,y=32,w=16,h=32,X=3,C=1,q=2\x1b\\"
	if p.String() != want {
		t.Fatalf("placement = %q", p.String())
	}
}

// With in-place edits a patch rewrites the uploaded image instead of adding
// an image, and it works on a scaled frame that has no 1:1 cell mapping.
func TestFrameEditsInPlace(t *testing.T) {
	next := image.NewNRGBA(image.Rect(0, 0, 600, 360)) // scaled: cells are 8×16 on screen
	draw.Draw(next, next.Bounds(), image.NewUniform(color.NRGBA{A: 255}), image.Point{}, draw.Src)
	where := FramePlacement{Row: 1, Col: 1, Cols: 80, Rows: 24, CellPixels: image.Pt(8, 16), Z: 10}
	frame := Frame{EditInPlace: true}
	var output string
	fail := false
	send := func(text string) error {
		if fail {
			return errors.New("connection lost")
		}
		output += text
		return nil
	}
	present := func(want UpdateKind) {
		t.Helper()
		output = ""
		got, err := frame.Present(next, where, nil, send)
		if err != nil || got.Kind != want {
			t.Fatalf("present = %+v, %v, want %s", got, err, want)
		}
	}
	present(UpdateFull)
	base := frame.base
	draw.Draw(next, image.Rect(590, 350, 600, 360), image.NewUniform(color.NRGBA{G: 200, A: 255}), image.Point{}, draw.Src)
	present(UpdateSingle)
	edit := "a=f,f=100,i=" + u32(base) + ",r=1,x=576,y=336,s=24,v=24,X=1"
	if !strings.Contains(output, edit) || strings.Contains(output, "a=T") || strings.Contains(output, "a=d") || len(frame.patches) != 0 {
		t.Fatalf("expected one clipped in-place edit, got %q", output)
	}
	// A partial edit leaves the image unknown, so the next update is full.
	draw.Draw(next, image.Rect(0, 0, 4, 4), image.NewUniform(color.NRGBA{B: 200, A: 255}), image.Point{}, draw.Src)
	fail = true
	if _, err := frame.Present(next, where, nil, send); err == nil {
		t.Fatal("write error was lost")
	}
	fail = false
	present(UpdateFull)
	if !strings.HasPrefix(output, "\x1b\\") || !strings.Contains(output, Delete(base, "I", 0)) {
		t.Fatalf("recovery did not end the interrupted edit and replace the image: %q", output[:min(len(output), 80)])
	}
	if err := frame.Close(send); err != nil || !frame.EditInPlace {
		t.Fatal("Close dropped the edit setting", err)
	}
}

// The protocol wants a=f on every chunk of frame data, and only m on the
// later chunks of an ordinary upload.
func TestChunkedFrameDataRepeatsItsAction(t *testing.T) {
	png := make([]byte, 8000)
	for name, tt := range map[string]struct{ out, later string }{
		"edit":   {EditFrame(9, 1, image.Pt(0, 0), image.Pt(4, 2), png), "\x1b_Ga=f,m="},
		"upload": {UploadPNG(png, "a=T", "f=100", "i=9"), "\x1b_Gm="},
	} {
		chunks := strings.SplitAfter(tt.out, "\x1b\\")
		if len(chunks) != 4 {
			t.Fatalf("%s: %d chunks", name, len(chunks)-1)
		}
		for _, chunk := range chunks[1:3] {
			if !strings.HasPrefix(chunk, tt.later) {
				t.Errorf("%s: later chunk starts %q, want %q", name, chunk[:20], tt.later)
			}
		}
	}
}
