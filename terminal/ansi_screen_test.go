package terminal

import (
	"encoding/json"
	"os"
	"os/exec"
	"strings"
	"testing"
)

func TestANSIScreenDrawingAndAttributes(t *testing.T) {
	art := Clear + "\x1b[1;31;44mABC\x1b[2D!\x1b[s\x1b[3;4H界e\u0301\x1b[u?\x1b[0m" +
		"\x1b[4;1H\x1b[38;2;12;34;56;48;5;123mRGB\x1b[39;49mD"
	s, err := rasterizeANSI(art, 80, 25)
	if err != nil {
		t.Fatal(err)
	}
	if s.cells[0].text != "A" || s.cells[1].text != "!" || s.cells[2].text != "?" {
		t.Fatal(s.cells[:4])
	}
	if s.cells[163].text != "界" || !s.cells[164].continuation || s.cells[165].text != "e\u0301" {
		t.Fatal(s.cells[163:166])
	}
	if s.cells[0].sgr != "\x1b[0;1;31;44m" || s.cells[240].sgr != "\x1b[0;38;2;12;34;56;48;5;123m" || s.cells[243].sgr != Reset {
		t.Fatal("attributes not retained")
	}
	// Repainting must not modify the base cell data.
	h := hotspotOptions(t).Hotspots.Hotspots[0]
	before := append([]ansiCell(nil), s.cells...)
	_ = s.render(h)
	for i, c := range before {
		if c != s.cells[i] {
			t.Fatalf("base cell %d mutated", i)
		}
	}
}

func TestANSIScreenWideOverwriteEraseAndWrap(t *testing.T) {
	for _, tc := range []struct {
		art  string
		cell int
		want string
	}{
		{"界\x1b[1;2HX", 0, " "},
		{"界\x1b[1;1HX", 1, " "},
		{"界\x1b[1;2H\x1b[K", 0, " "},
		{"界\x1b[1;1H\x1b[1K", 1, " "},
		{strings.Repeat("X", 80) + "\x1b[31mY", 80, "Y"},
		{strings.Repeat("X", 80) + "\nY", 159, "Y"},
		{strings.Repeat("X", 80) + "\bY", 78, "Y"},
		{"X\x1b[2J", 0, " "},
		{"ABC\rZ", 0, "Z"},
		{"A\tZ", 8, "Z"},
	} {
		s, err := rasterizeANSI(tc.art, 80, 25)
		if err != nil {
			t.Fatalf("%q: %v", tc.art, err)
		}
		if c := s.cells[tc.cell]; c.text != tc.want || c.continuation {
			t.Fatalf("%q cell %d = %+v", tc.art, tc.cell, c)
		}
	}
	for _, art := range []string{"\x1b]0;title\a", "\x1bPcontrol\x1b\\", "\x1b[?1003h", "\x1b[26;1Hx", "\x1b[1;81Hx", "\x1b[38;2;999;0;0mX", "\x1b[38;5mX", "\x1b[25;1HX\n", "\x1b[20mX", "\x1b[", "\x1b[1;80H界", "\x1b[3J", "\xff"} {
		if _, err := rasterizeANSI(art, 80, 25); err == nil {
			t.Fatalf("unsupported artwork accepted: %q", art)
		}
	}
}

func TestHotspotPaintingWithBundledXterm(t *testing.T) {
	// The check runs the repaint through xterm.js. Point XTERM_HOTSPOT_SCRIPT
	// at a script that reads the frames as JSON on stdin, such as Renegade's
	// internal/transport/testdata/browser_hotspots.cjs.
	script := os.Getenv("XTERM_HOTSPOT_SCRIPT")
	node, err := exec.LookPath("node")
	if err != nil || script == "" {
		t.Skip("set XTERM_HOTSPOT_SCRIPT and install Node.js for the xterm parser check")
	}
	o := hotspotOptions(t)
	o.Hotspots.Hotspots[0].Highlight.Bounds = &HotspotBounds{4, 5, 9, 1}
	s, err := rasterizeANSI(o.Artwork+"\x1b[20;79H界", 80, 25)
	if err != nil {
		t.Fatal(err)
	}
	frames := []string{s.render(o.Hotspots.Hotspots[0]), s.render(o.Hotspots.Hotspots[1]), s.render(Hotspot{})}
	data, _ := json.Marshal(frames)
	cmd := exec.Command(node, script)
	cmd.Stdin = strings.NewReader(string(data))
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("xterm hotspot repaint: %v\n%s", err, output)
	}
}

func TestArtworkRenderChangesOnlyRepaintsMovedHighlight(t *testing.T) {
	art := "\x1b[1;1H\x1b[0;37mA) Alpha\x1b[2;1HB) Bravo\x1b[3;1HC) Charlie"
	s, err := rasterizeANSI(art, 80, 25)
	if err != nil {
		t.Fatal(err)
	}
	spot := func(row int) Hotspot {
		h := Hotspot{Bounds: HotspotBounds{Column: 1, Row: row, Width: 10, Height: 1}}
		h.Highlight.Background = "cyan"
		return h
	}
	first := s.frame(spot(1))
	full := s.renderChanges(nil, first)
	if !strings.Contains(full, "Alpha") || !strings.Contains(full, "Charlie") {
		t.Fatalf("first frame is not a full render: %q", full)
	}
	if again := s.renderChanges(first, s.frame(spot(1))); again != "" {
		t.Fatalf("an unchanged frame sent %q", again)
	}
	moved := s.renderChanges(first, s.frame(spot(2)))
	if strings.Contains(moved, "Charlie") || !strings.Contains(moved, "\x1b[1;1H") || !strings.Contains(moved, "\x1b[2;1H") {
		t.Fatalf("moving the highlight sent %q", moved)
	}
	if len(moved) > len(full)/10 {
		t.Fatalf("highlight move sent %d of %d bytes", len(moved), len(full))
	}
}
