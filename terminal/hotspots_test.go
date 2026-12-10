package terminal

import (
	"context"
	"errors"
	"strings"
	"testing"
)

const hotspotFixture = `{"version":1,"screen":{"columns":80,"rows":25},"hotspots":[
 {"id":"alpha","label":"Alpha","command":"A","bounds":{"column":4,"row":5,"width":12,"height":3},"highlight":{"foreground":"brightYellow","background":"blue"},"neighbors":{"right":"bravo","down":"charlie"}},
 {"id":"bravo","label":"Bravo","command":"B","bounds":{"column":40,"row":5,"width":12,"height":3},"highlight":{"foreground":"brightWhite","background":"red"},"neighbors":{"left":"alpha","down":"charlie"}},
 {"id":"charlie","label":"Charlie","command":"C","bounds":{"column":4,"row":12,"width":12,"height":3},"highlight":{"foreground":"black","background":"brightCyan"},"neighbors":{"up":"alpha","right":"bravo"}}
]}`

func hotspotOptions(t *testing.T) SelectionOptions {
	t.Helper()
	m, err := DecodeHotspotMap([]byte(hotspotFixture))
	if err != nil {
		t.Fatal(err)
	}
	return SelectionOptions{Title: "Hotspots", Choices: []Choice{{"A", "Alpha"}, {"B", "Bravo"}, {"C", "Charlie"}},
		Hotspots: m, Artwork: Clear + "\x1b[5;4H\x1b[31mALPHA ART\x1b[5;40H\x1b[32mBRAVO ART\x1b[12;4H\x1b[36mCHARLIE ART", Immediate: true}
}

func TestHotspotInputAndRememberedSelection(t *testing.T) {
	for _, tc := range []struct{ name, input, want string }{
		{"click", "\x1b[<0;41;6M", "B"},
		{"hover enter", "\x1b[<35;5;13M\r", "C"},
		{"hover outside retains focus", "\x1b[<35;41;6M\x1b[<35;70;20M\r", "B"},
		{"right", "\x1b[C\r", "B"},
		{"down", "\x1b[B\r", "C"},
		{"left", "\x1b[C\x1b[D\r", "A"},
		{"up", "\x1b[B\x1b[A\r", "A"},
		{"tab", "\t\r", "B"},
		{"shift tab wraps", "\x1b[Z\r", "C"},
		{"home", "\x1b[F\x1b[H\r", "A"},
		{"end", "\x1b[F\r", "C"},
		{"shortcut", "b", "B"},
		{"outside click", "\x1b[<0;70;20M\r", "A"},
		{"right button ignored", "\x1b[<2;41;6M\r", "A"},
		{"release ignored", "\x1b[<0;41;6m\r", "A"},
		{"modified press ignored", "\x1b[<4;41;6M\r", "A"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, out := selector(t, tc.input, 25)
			r, err := c.Select(context.Background(), hotspotOptions(t), nil)
			if err != nil || r.Key != tc.want || r.Selected != tc.want {
				t.Fatalf("%+v, %v; want %s", r, err, tc.want)
			}
			if !strings.Contains(out.String(), "ALPHA ART") || strings.Contains(out.String(), "> [A]") {
				t.Fatal("artwork was replaced by list labels")
			}
			if !strings.HasSuffix(out.String(), "\x1b[?1006l\x1b[?1003l"+Reset+"\x1b[?25h") {
				t.Fatal("mouse/cursor state not restored")
			}
		})
	}
	c, _ := selector(t, "\r", 43)
	o := hotspotOptions(t)
	o.Initial = "C"
	if r, err := c.Select(context.Background(), o, nil); err != nil || r.Key != "C" {
		t.Fatal(r, err)
	}
	c, _ = selector(t, "\x1b", 25)
	if r, err := c.Select(context.Background(), o, nil); !errors.Is(err, ErrCancelled) || r.Selected != "C" {
		t.Fatal(r, err)
	}
}

func TestHotspotOrderFilteredNeighborsAndSpatialFallback(t *testing.T) {
	o := hotspotOptions(t)
	// Tab follows the sidecar, independent of menu entry order.
	o.Choices = []Choice{{"C", "Charlie"}, {"B", "Bravo"}, {"A", "Alpha"}}
	c, _ := selector(t, "\t\r", 25)
	if r, err := c.Select(context.Background(), o, nil); err != nil || r.Key != "B" {
		t.Fatal(r, err)
	}
	// A's right neighbor is filtered out. Follow B's right link to C.
	o.Choices = []Choice{{"A", "Alpha"}, {"C", "Charlie"}}
	o.Hotspots.Hotspots[1].Neighbors.Right = "charlie"
	c, _ = selector(t, "\x1b[C\r", 25)
	if r, err := c.Select(context.Background(), o, nil); err != nil || r.Key != "C" {
		t.Fatal(r, err)
	}
	// An unavailable neighbor cycle terminates and uses spatial navigation.
	o.Hotspots.Hotspots[1].Neighbors.Right = "bravo"
	c, _ = selector(t, "\x1b[C\r", 25)
	if r, err := c.Select(context.Background(), o, nil); err != nil || r.Key != "A" {
		t.Fatal(r, err)
	}
	o = hotspotOptions(t)
	o.Hotspots.Hotspots[0].Neighbors.Right = ""
	c, _ = selector(t, "\x1b[C\r", 25)
	if r, err := c.Select(context.Background(), o, nil); err != nil || r.Key != "B" {
		t.Fatal(r, err)
	}
}

func TestHotspotFallbackNeverEmitsUnsupportedArtwork(t *testing.T) {
	for _, kind := range []string{"small screen", "unsupported control", "scrolling", "missing choice", "missing art"} {
		t.Run(kind, func(t *testing.T) {
			o := hotspotOptions(t)
			switch kind {
			case "small screen":
				o.Hotspots.Screen.Rows = 43
			case "unsupported control":
				o.Artwork += "\x1b]0;unsafe title\a"
			case "scrolling":
				o.Artwork += "\x1b[25;1H\n"
			case "missing choice":
				o.Choices = append(o.Choices, Choice{"D", "Delta"})
			case "missing art":
				o.Artwork = ""
			}
			c, out := selector(t, "\r", 25)
			if r, err := c.Select(context.Background(), o, nil); err != nil || r.Key != "A" {
				t.Fatal(r, err)
			}
			if !strings.Contains(out.String(), "Compact menu") || strings.Contains(out.String(), "ALPHA ART") || strings.Contains(out.String(), "unsafe title") {
				t.Fatal("fallback leaked artwork or lacks explanation")
			}
		})
	}
}

func TestHotspotValidation(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*HotspotMap)
	}{
		{"version", func(m *HotspotMap) { m.Version = 2 }},
		{"screen", func(m *HotspotMap) { m.Screen.Columns = 1000 }},
		{"empty", func(m *HotspotMap) { m.Hotspots = nil }},
		{"id", func(m *HotspotMap) { m.Hotspots[0].ID = "bad id" }},
		{"duplicate id", func(m *HotspotMap) { m.Hotspots[1].ID = "alpha" }},
		{"duplicate command", func(m *HotspotMap) { m.Hotspots[1].Command = "A" }},
		{"command macro", func(m *HotspotMap) { m.Hotspots[0].Command = "A\r" }},
		{"label", func(m *HotspotMap) { m.Hotspots[0].Label = "unsafe\x1b[31m" }},
		{"neighbor", func(m *HotspotMap) { m.Hotspots[0].Neighbors.Up = "missing" }},
		{"color", func(m *HotspotMap) { m.Hotspots[0].Highlight.Foreground = "unknown" }},
		{"empty highlight", func(m *HotspotMap) { m.Hotspots[0].Highlight.Foreground = ""; m.Hotspots[0].Highlight.Background = "" }},
		{"zero bounds", func(m *HotspotMap) { m.Hotspots[0].Bounds.Width = 0 }},
		{"negative", func(m *HotspotMap) { m.Hotspots[0].Bounds.Column = -1 }},
		{"overflow", func(m *HotspotMap) { m.Hotspots[0].Bounds.Width = int(^uint(0) >> 1) }},
		{"footer collision", func(m *HotspotMap) { m.Hotspots[0].Bounds.Row = 24 }},
		{"overlap", func(m *HotspotMap) { m.Hotspots[1].Bounds = m.Hotspots[0].Bounds }},
		{"highlight outside", func(m *HotspotMap) { m.Hotspots[0].Highlight.Bounds = &HotspotBounds{1, 1, 2, 2} }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := hotspotOptions(t).Hotspots
			tc.change(m)
			if err := m.Validate(); err == nil {
				t.Fatal("invalid map accepted")
			}
		})
	}
	for _, data := range []string{hotspotFixture + "{}", strings.Replace(hotspotFixture, `"version":1`, `"unknown":1,"version":1`, 1), strings.Repeat(" ", 256*1024+1)} {
		if _, err := DecodeHotspotMap([]byte(data)); err == nil {
			t.Fatal("invalid JSON accepted")
		}
	}
}

func TestHotspotMultiCharacterKeysAndHiddenShortcut(t *testing.T) {
	o := hotspotOptions(t)
	o.Choices[1].Key = "AB"
	o.Hotspots.Hotspots[1].Command = "AB"
	o.Shortcuts = []string{"A", "AB", "C", "G"}
	for _, tc := range []struct{ input, want, selected string }{{"a\r", "A", "A"}, {"ab", "AB", "AB"}, {"a\x7f\x1b[C\r", "AB", "AB"}, {"g", "G", "A"}} {
		c, _ := selector(t, tc.input, 25)
		if r, err := c.Select(context.Background(), o, nil); err != nil || r.Key != tc.want || r.Selected != tc.selected {
			t.Fatal(tc, r, err)
		}
	}
}

func TestInvalidShortcutDoesNotActivateRememberedCommand(t *testing.T) {
	for _, input := range []string{"z\rB\r", "z\r\x1b[B\r", "z\r\x1b[<35;4;7M\r"} {
		c, _ := selector(t, input, 25)
		o := SelectionOptions{Choices: []Choice{{"A", "Open editor"}, {"B", "Return"}}, Initial: "A"}
		if r, err := c.Select(context.Background(), o, nil); err != nil || r.Key != "B" {
			t.Fatal("invalid submitted input activated an unrelated command", r, err)
		}
	}
}

// An underlay, such as a Kitty backdrop, follows every clear and precedes the
// artwork, but never takes part in rasterizing hotspot artwork.
func TestSelectionUnderlayPrecedesHotspotArtwork(t *testing.T) {
	const underlay = "\x1b[1;1H\x1b_Ga=p,i=70000,p=1,c=80,r=25,C=1,q=2\x1b\\"
	c, out := selector(t, "\x0c\r", 25)
	o := hotspotOptions(t)
	o.Underlay = underlay
	if r, err := c.Select(context.Background(), o, nil); err != nil || r.Key != "A" {
		t.Fatal(r, err)
	}
	text := out.String()
	if strings.Count(text, underlay) != 2 {
		t.Fatalf("underlay written %d times, want once per full redraw", strings.Count(text, underlay))
	}
	if strings.Index(text, underlay) > strings.Index(text, "ALPHA ART") {
		t.Fatal("underlay was written after the artwork")
	}
	// Kitty and Ghostty delete unplaced images on ED 2, so an underlay
	// screen must clear with ED 0 instead.
	if strings.Contains(text, "\x1b[2J") || !strings.Contains(text, underlayClear+"\x1b[?1003h") {
		t.Fatalf("underlay screen cleared with ED 2: %q", text[:min(len(text), 120)])
	}
}
