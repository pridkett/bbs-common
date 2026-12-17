package theme

import (
	"bytes"
	"image"
	"image/png"
	"strings"
	"testing"
	"testing/fstest"
)

func pngBytes(t *testing.T) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewNRGBA(image.Rect(0, 0, 160, 100))); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

const listSidecar = `{"version":1,"image":"%s","grid":{"columns":80,"rows":25},"regions":[
 {"kind":"list","id":"choices","source":"unclaimed","bounds":{"column":2,"row":2,"width":40,"height":10}}]}`

func TestSidecarValidation(t *testing.T) {
	for name, sidecar := range map[string]string{
		"unknown field":   `{"version":1,"image":"f.png","grid":{"columns":80,"rows":25},"bogus":1,"regions":[]}`,
		"no list":         `{"version":1,"image":"f.png","grid":{"columns":80,"rows":25},"regions":[]}`,
		"outside grid":    `{"version":1,"image":"f.png","grid":{"columns":80,"rows":25},"regions":[{"kind":"list","id":"l","source":"unclaimed","bounds":{"column":70,"row":2,"width":20,"height":5}}]}`,
		"no footer room":  `{"version":1,"image":"f.png","grid":{"columns":80,"rows":25},"regions":[{"kind":"list","id":"l","source":"unclaimed","bounds":{"column":2,"row":15,"width":20,"height":10}}]}`,
		"bad text source": `{"version":1,"image":"f.png","grid":{"columns":80,"rows":25},"regions":[{"kind":"text","id":"t","source":"%UN","bounds":{"column":2,"row":2,"width":20,"height":1}},{"kind":"list","id":"l","source":"unclaimed","bounds":{"column":2,"row":4,"width":20,"height":5}}]}`,
		"hotspot overlap": `{"version":1,"image":"f.png","grid":{"columns":80,"rows":25},"regions":[{"kind":"hotspot","id":"a","command":"A","bounds":{"column":2,"row":2,"width":10,"height":3},"label":{"column":2,"row":4,"width":10,"height":1}},{"kind":"hotspot","id":"b","command":"B","bounds":{"column":5,"row":3,"width":10,"height":3},"label":{"column":5,"row":5,"width":10,"height":1}},{"kind":"list","id":"l","source":"unclaimed","bounds":{"column":2,"row":10,"width":20,"height":5}}]}`,
		"label outside":   `{"version":1,"image":"f.png","grid":{"columns":80,"rows":25},"regions":[{"kind":"hotspot","id":"a","command":"A","bounds":{"column":2,"row":2,"width":10,"height":3},"label":{"column":2,"row":6,"width":10,"height":1}},{"kind":"list","id":"l","source":"unclaimed","bounds":{"column":2,"row":10,"width":20,"height":5}}]}`,
		"lowercase cmd":   `{"version":1,"image":"f.png","grid":{"columns":80,"rows":25},"regions":[{"kind":"hotspot","id":"a","command":"a","bounds":{"column":2,"row":2,"width":10,"height":3},"label":{"column":2,"row":4,"width":10,"height":1}},{"kind":"list","id":"l","source":"unclaimed","bounds":{"column":2,"row":10,"width":20,"height":5}}]}`,
		"path escape":     `{"version":1,"image":"../f.png","grid":{"columns":80,"rows":25},"regions":[]}`,
	} {
		fsys := fstest.MapFS{
			"theme.json":       {Data: []byte(`{"version":1,"name":"Bad"}`)},
			"frame.kitty.json": {Data: []byte(sidecar)},
			"f.png":            {Data: pngBytes(t)},
		}
		if _, err := LoadFS(fsys, nil); err == nil {
			t.Errorf("%s: loaded without error", name)
		}
	}
}

func TestPlacementMapsGridToTerminal(t *testing.T) {
	s := Sidecar{Grid: Grid{Columns: 80, Rows: 25}}
	p, ok := s.Place(160, 50)
	if !ok {
		t.Fatal("160×50 did not fit")
	}
	if got := p.Map(Bounds{Column: 6, Row: 6, Width: 70, Height: 13}); got != (Bounds{Column: 11, Row: 11, Width: 140, Height: 26}) {
		t.Fatalf("Map = %+v", got)
	}
	if _, ok := s.Place(60, 25); ok {
		t.Fatal("a 60-column terminal should not fit")
	}
	s.Fit = "center"
	p, ok = s.Place(100, 30)
	if !ok || p.Row != 3 || p.Column != 11 || p.Cols != 80 {
		t.Fatalf("centered = %+v, %v", p, ok)
	}
	if got := p.Map(Bounds{Column: 1, Row: 1, Width: 5, Height: 1}); got != (Bounds{Column: 11, Row: 3, Width: 5, Height: 1}) {
		t.Fatalf("centered Map = %+v", got)
	}
}

// A hotspot's focus art loads beside the backdrop and must match its size,
// so both scale onto the same cells.
func TestHotspotFocusArt(t *testing.T) {
	const sidecar = `{"version":1,"image":"main.png","grid":{"columns":80,"rows":25},"regions":[
 {"kind":"hotspot","id":"go","command":"G","focus":"go.png","bounds":{"column":2,"row":2,"width":10,"height":3},"label":{"column":3,"row":3,"width":8,"height":1}},
 {"kind":"list","id":"choices","source":"unclaimed","bounds":{"column":2,"row":8,"width":40,"height":10}}]}`
	small := func() []byte {
		var b bytes.Buffer
		if err := png.Encode(&b, image.NewNRGBA(image.Rect(0, 0, 80, 50))); err != nil {
			t.Fatal(err)
		}
		return b.Bytes()
	}()
	for _, tc := range []struct {
		name  string
		focus []byte
		ok    bool
	}{{"same size", pngBytes(t), true}, {"other size", small, false}, {"missing", nil, false}} {
		fsys := fstest.MapFS{
			"theme.json":              {Data: []byte(`{"version":1,"name":"Mine"}`)},
			"frame.kitty.json":        {Data: []byte(strings.Replace(listSidecar, "%s", "frame.png", 1))},
			"frame.png":               {Data: pngBytes(t)},
			"screens/main.kitty.json": {Data: []byte(sidecar)},
			"screens/main.png":        {Data: pngBytes(t)},
		}
		if tc.focus != nil {
			fsys["screens/go.png"] = &fstest.MapFile{Data: tc.focus}
		}
		th, err := LoadFS(fsys, nil)
		if (err == nil) != tc.ok {
			t.Fatalf("%s: err = %v", tc.name, err)
		}
		if tc.ok {
			if s, _ := th.Screen("main"); !bytes.Equal(s.Focus["go"], tc.focus) {
				t.Fatalf("%s: focus art not loaded", tc.name)
			}
		}
	}
	if (Sidecar{Version: 1, Image: "a.png", Grid: Grid{80, 25}, Regions: []Region{
		{Kind: "text", ID: "title", Source: "title", Focus: "x.png", Bounds: Bounds{1, 1, 10, 1}},
		{Kind: "list", ID: "choices", Source: "unclaimed", Bounds: Bounds{1, 3, 40, 10}},
	}}).validateFor(false) == nil {
		t.Fatal("focus art accepted on a text region")
	}
}
