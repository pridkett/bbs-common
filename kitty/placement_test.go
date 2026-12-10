package kitty

import (
	"image"
	"image/color"
	"strings"
	"testing"
)

func TestContentIDIsStableAndAvoidsReservedIDs(t *testing.T) {
	a, b := ContentID([]byte("main.png")), ContentID([]byte("main.png"))
	if a != b {
		t.Fatalf("ContentID changed: %d, %d", a, b)
	}
	if a < reservedIDs || ContentID(nil) < reservedIDs {
		t.Fatalf("ContentID returned a reserved ID: %d", a)
	}
	if ContentID([]byte("other.png")) == a {
		t.Fatal("different data share an ID")
	}
}

func TestPlacementString(t *testing.T) {
	p := Placement{ImageID: 70000, PlacementID: 3, Row: 2, Col: 5, Cols: 20, Rows: 6, Z: ZUnderText}
	want := "\x1b[2;5H\x1b_Ga=p,i=70000,p=3,c=20,r=6,z=-1,C=1,q=2\x1b\\"
	if got := p.String(); got != want {
		t.Fatalf("String = %q, want %q", got, want)
	}
	if got := (Placement{ImageID: 9, Row: 1, Col: 1}).String(); got != "\x1b[1;1H\x1b_Ga=p,i=9,C=1,q=2\x1b\\" {
		t.Fatalf("minimal String = %q", got)
	}
	if got := p.Remove(); got != "\x1b_Ga=d,d=i,i=70000,q=2,p=3\x1b\\" {
		t.Fatalf("Remove = %q", got)
	}
}

func TestBankUploadsOncePerConnection(t *testing.T) {
	var bank Bank
	data := []byte("\x89PNG fake")
	id, first := bank.Ensure(data)
	if !strings.HasPrefix(first, "\x1b_Ga=t,f=100,t=d,i=") || !strings.Contains(first, ",q=2,m=0;") {
		t.Fatalf("first upload = %.60q", first)
	}
	if again, second := bank.Ensure(data); again != id || second != "" {
		t.Fatalf("second Ensure = %d, %q", again, second)
	}
	if got := bank.Reset(); got != Delete(id, "I", 0) {
		t.Fatalf("Reset = %q", got)
	}
	if _, upload := bank.Ensure(data); upload == "" {
		t.Fatal("Reset did not forget the upload")
	}
}

func TestNineSliceKeepsCorners(t *testing.T) {
	src := image.NewNRGBA(image.Rect(0, 0, 6, 6))
	corner := color.NRGBA{255, 0, 0, 255}
	edge := color.NRGBA{0, 0, 255, 255}
	for y := range 6 {
		for x := range 6 {
			c := edge
			if (x < 2 || x > 3) && (y < 2 || y > 3) {
				c = corner
			}
			src.Set(x, y, c)
		}
	}
	dst := NineSlice(src, 2, 40, 20)
	if dst.Bounds().Dx() != 40 || dst.Bounds().Dy() != 20 {
		t.Fatalf("size = %v", dst.Bounds())
	}
	for _, p := range []image.Point{{0, 0}, {1, 1}, {39, 0}, {38, 19}, {0, 19}} {
		if got := dst.NRGBAAt(p.X, p.Y); got != corner {
			t.Errorf("corner pixel %v = %v", p, got)
		}
	}
	if got := dst.NRGBAAt(20, 0); got != edge {
		t.Errorf("stretched edge = %v", got)
	}
}
