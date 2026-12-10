package kitty

import (
	"image"
	"strings"
	"testing"
)

func TestQueryAndParseReply(t *testing.T) {
	if got := Query(31) + "\x1b[c"; got != kittyQuery {
		t.Fatalf("Query = %q", got)
	}
	for _, tc := range []struct {
		payload   string
		id        uint32
		ok, valid bool
	}{
		{"i=31;OK", 31, true, true},
		{"i=12,r=1;OK", 12, true, true},
		{"i=7;EINVAL:bad format", 7, false, true},
		{"i=x;OK", 0, false, false},
		{"OK", 0, false, false},
	} {
		id, ok, valid := ParseReply(tc.payload)
		if id != tc.id || ok != tc.ok || valid != tc.valid {
			t.Errorf("ParseReply(%q) = %d, %v, %v", tc.payload, id, ok, valid)
		}
	}
}

func TestUploadPNGChunksAndDelete(t *testing.T) {
	out := UploadPNG(make([]byte, 5000), "a=T", "f=100", "i=9", "q=2")
	if !strings.HasPrefix(out, "\x1b_Ga=T,f=100,i=9,q=2,m=1;") || !strings.Contains(out, "\x1b_Gm=0;") {
		t.Fatalf("unexpected chunking: %.80q", out)
	}
	if got := Delete(9, "i", 4); got != "\x1b_Ga=d,d=i,i=9,q=2,p=4\x1b\\" {
		t.Fatalf("Delete = %q", got)
	}
}

func TestImagePlacement(t *testing.T) {
	img, err := NewImage(image.NewRGBA(image.Rect(0, 0, 2, 2)), 12, 4, 2)
	if err != nil {
		t.Fatal(err)
	}
	if got := img.At(3, 5); !strings.HasPrefix(got, "\x1b[3;5H\x1b_Gc=4,r=2,") || !strings.Contains(got, "i=12") {
		t.Fatalf("At = %.60q", got)
	}
	if cols, rows := img.Size(); cols != 4 || rows != 2 {
		t.Fatalf("Size = %d, %d", cols, rows)
	}
	if img.Delete() != Delete(12, "I", 0) {
		t.Fatal("Delete does not free the image")
	}
}
