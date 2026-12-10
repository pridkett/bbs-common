package terminal

import "testing"

func TestProfileCellSize(t *testing.T) {
	if w, h := CellSize(80, 25, 800, 500); w != 10 || h != 20 {
		t.Fatalf("CellSize = %dx%d", w, h)
	}
	for _, c := range [][4]int{{80, 25, 0, 500}, {0, 25, 800, 500}, {80, 25, 80, 25}, {40, 20, 40000, 20000}} {
		if w, h := CellSize(c[0], c[1], c[2], c[3]); w != 0 || h != 0 {
			t.Errorf("CellSize%v = %dx%d, want unknown", c, w, h)
		}
	}
	p := Profile{Cols: 120, Rows: 40, CellWidth: 10, CellHeight: 20}
	if w, h := p.PixelSize(); w != 1200 || h != 800 {
		t.Fatalf("PixelSize = %dx%d", w, h)
	}
	if w, h := (Profile{Cols: 80, Rows: 25}).PixelSize(); w != 0 || h != 0 {
		t.Fatalf("unknown cell gave %dx%d", w, h)
	}
	if p, _ := NewProfile(80, 25); p != (Profile{Cols: 80, Rows: 25}) {
		t.Fatalf("NewProfile = %+v", p)
	}
}
