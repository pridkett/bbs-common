package theme

import (
	"bytes"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/pridkett/bbs-common/kitty"
	"github.com/pridkett/bbs-common/terminal"
)

// A short list in a large panel is narrowed to what its labels need and
// centered, and a long one keeps every column it needs.
func TestFitListCentersShortLists(t *testing.T) {
	region := Bounds{Column: 50, Row: 15, Width: 90, Height: 21}
	short := []terminal.Choice{{Key: "A", Label: "Area List"}, {Key: "/M", Label: "Message Base Editor"}}
	b, columns := fitList(region, 2, short)
	if columns != 1 || b.Width != 48 || b.Column != 50+(90-48)/2 || b.Row != 15 || b.Height != 21 {
		t.Fatalf("short list = %+v, %d columns", b, columns)
	}
	long := make([]terminal.Choice, 30)
	for i := range long {
		long[i] = terminal.Choice{Key: "A", Label: "A long command label here"}
	}
	if b, columns = fitList(region, 3, long); columns != 2 || b.Width != 2*32+2 || b.Column != 50+(90-66)/2 {
		t.Fatalf("long list = %+v, %d columns", b, columns)
	}
	tight := Bounds{Column: 27, Row: 8, Width: 49, Height: 11}
	if b, columns = fitList(tight, 2, long[:21]); columns != 2 || b != tight {
		t.Fatalf("a list using every column moved: %+v, %d columns", b, columns)
	}
}

func TestPageTextAndMenu(t *testing.T) {
	fsys := fstest.MapFS{
		"theme.json":       {Data: []byte(`{"version":1,"name":"Demo"}`)},
		"frame.kitty.json": {Data: []byte(strings.Replace(listSidecar, "%s", "frame.png", 1))},
		"frame.png":        {Data: pngBytes(t)},
		"pages/news.kitty.json": {Data: []byte(`{"version":1,"image":"@frame","grid":{"columns":80,"rows":25},"regions":[
            {"kind":"text","id":"title","literal":"News","align":"center","bounds":{"column":1,"row":1,"width":80,"height":1}},
            {"kind":"text","id":"story","source":"body","align":"right","bounds":{"column":3,"row":4,"width":8,"height":2}}]}`)},
	}
	pack, err := LoadFS(fsys, nil)
	if err != nil {
		t.Fatal(err)
	}
	page, ok := pack.Page("news")
	if !ok || !bytes.Equal(page.Image, pack.Frame.Image) {
		t.Fatal("missing shared backdrop")
	}
	place, _ := page.Sidecar.Place(80, 25)
	text := page.Sidecar.Render(place, Text{Body: "Hello 世界\x1b"})
	if !strings.Contains(text, "\x1b[1;39H") || !strings.Contains(text, "\x1b[5;7H") || !strings.Contains(text, "世界\x1b[0m") {
		t.Errorf("rendered %q", text)
	}
	var bank kitty.Bank
	for i := range 2 {
		o := terminal.SelectionOptions{Choices: []terminal.Choice{{Key: "A", Label: "Action"}}}
		if !pack.Frame.Apply(terminal.Profile{Cols: 64, Rows: 20}, &o, &bank) || o.Layout == nil || o.Layout.Validate() != nil || !strings.Contains(o.Underlay, "a=p,") || strings.Contains(o.Underlay, "a=t,") != (i == 0) {
			t.Fatal("bad placement or upload", i)
		}
	}
	for _, bad := range []string{`"align":"no"`, `"source":"title"`, `"command":"A"`} {
		old := fsys["pages/news.kitty.json"].Data
		fsys["pages/news.kitty.json"].Data = bytes.Replace(old, []byte(`"align":"center"`), []byte(bad), 1)
		if _, err := LoadFS(fsys, nil); err == nil {
			t.Error("accepted", bad)
		}
		fsys["pages/news.kitty.json"].Data = old
	}
}
