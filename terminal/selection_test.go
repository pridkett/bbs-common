package terminal

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"strings"
	"testing"
	"time"
)

func selector(t *testing.T, input string, rows int) (*Console, *bytes.Buffer) {
	t.Helper()
	in := make(chan byte, len(input))
	for _, b := range []byte(input) {
		in <- b
	}
	close(in)
	out := &bytes.Buffer{}
	return &Console{In: in, Out: out, Profile: Profile{Cols: 80, Rows: rows}}, out
}
func selectOptions() SelectionOptions {
	return SelectionOptions{Title: "Test menu", Choices: []Choice{{Key: "A", Label: "Alpha"}, {Key: "B", Label: "Literal |12%UN"}, {Key: "C", Label: "Charlie"}}, Keys: "ABCG", Initial: "B", Immediate: true}
}

func TestLightbarNavigationAndRememberedSelection(t *testing.T) {
	for _, tc := range []struct{ input, want string }{{"\x1b[B\r", "C"}, {"\x1b[A\r", "A"}, {"\x1b[F\x1b[B\r", "A"}, {"\t\r", "C"}, {"\x1b[Z\r", "A"}, {"\x1bOH\r", "A"}, {"\x1bOF\r", "C"}} {
		c, out := selector(t, tc.input, 25)
		result, err := c.Select(context.Background(), selectOptions(), nil)
		if err != nil || result.Key != tc.want || result.Selected != tc.want {
			t.Fatalf("%q=%+v %v", tc.input, result, err)
		}
		if !strings.Contains(out.String(), "Literal |12%UN") || !strings.HasSuffix(out.String(), Reset+"\x1b[?25h") {
			t.Fatal("literal label/cursor restoration missing")
		}
	}
}

func TestLightbarReplacesKittyArtOnResize(t *testing.T) {
	art, err := NewKittyImage(image.NewRGBA(image.Rect(0, 0, 1, 1)), 42, 18, 3)
	if err != nil {
		t.Fatal(err)
	}
	initial := Profile{Cols: 80, Rows: 25}
	larger := Profile{Cols: 100, Rows: 30}
	resize := NewResizeState(initial)
	in := make(chan byte, 1)
	var out bytes.Buffer
	first := art.At(2, initial.Cols-19)
	second := art.At(2, larger.Cols-19)
	c := Console{Profile: initial, Resize: resize.Source(), In: in}
	c.Out = selectionWriter(func(p []byte) (int, error) {
		switch string(p) {
		case first:
			resize.Update(larger)
		case second:
			in <- '\r'
		}
		return out.Write(p)
	})
	options := selectOptions()
	var draws int
	options.HeaderImage = func() (*KittyImage, error) {
		draws++
		return art, nil
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	result, err := c.Select(ctx, options, nil)
	if err != nil || result.Key != "B" || c.Profile != larger || draws != 2 {
		t.Fatalf("resize selection = %+v, profile = %+v, art draws = %d, error = %v", result, c.Profile, draws, err)
	}
	_, afterFirst, foundFirst := strings.Cut(out.String(), first)
	between, afterSecond, foundSecond := strings.Cut(afterFirst, second)
	if !foundFirst || !foundSecond || !strings.Contains(between, art.Delete()+Clear) || !strings.Contains(afterSecond, art.Delete()) {
		t.Fatal("resize or exit left the previous Kitty image in place")
	}
}

func TestLightbarArtworkImageReflowAndCleanup(t *testing.T) {
	art, err := NewKittyImage(image.NewRGBA(image.Rect(0, 0, 1, 1)), 43, 30, 3)
	if err != nil {
		t.Fatal(err)
	}
	initial := Profile{Cols: 80, Rows: 25}
	larger := Profile{Cols: 100, Rows: 30}
	resize := NewResizeState(initial)
	in := make(chan byte, 1)
	var out bytes.Buffer
	first, second := art.At(2, 5), art.At(3, 7)
	recalled := 0
	enabled := true
	c := Console{Profile: initial, Resize: resize.Source(), In: in}
	c.Out = selectionWriter(func(p []byte) (int, error) {
		switch {
		case string(p) == first:
			enabled = false
			in <- 0x0c // Ctrl-L rebuilds without the image.
		case recalled == 2 && strings.Contains(string(p), "Arrows Move"):
			enabled = true
			resize.Update(larger)
		case string(p) == second:
			in <- '\r'
		}
		return out.Write(p)
	})
	options := selectOptions()
	options.Reflow = func(p Profile, o *SelectionOptions) {
		o.Artwork = "ANSI chart"
		o.Layout = &SelectionLayout{Row: 8, Column: 3, Width: p.Cols - 4, Height: 2, ScreenCols: p.Cols, ScreenRows: p.Rows}
		o.ArtworkImage = func() (SelectionImage, error) {
			recalled++
			if !enabled {
				return SelectionImage{}, nil
			}
			if p == initial {
				return SelectionImage{Image: art, Row: 2, Column: 5}, nil
			}
			return SelectionImage{Image: art, Row: 3, Column: 7}, nil
		}
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	result, err := c.Select(ctx, options, nil)
	if err != nil || result.Key != "B" || c.Profile != larger || recalled != 3 {
		t.Fatalf("result=%+v, profile=%+v, callbacks=%d, error=%v", result, c.Profile, recalled, err)
	}
	_, afterFirst, foundFirst := strings.Cut(out.String(), first)
	between, afterSecond, foundSecond := strings.Cut(afterFirst, second)
	if !foundFirst || !foundSecond || !strings.Contains(between, art.Delete()+Clear) ||
		strings.Count(between, "ANSI chart") != 2 || !strings.Contains(afterSecond, art.Delete()) {
		t.Fatal("redraw failed to restore chart backing or clean up the previous image")
	}
}

func TestLightbarArtworkImageFitsTheScreen(t *testing.T) {
	art, err := NewKittyImage(image.NewRGBA(image.Rect(0, 0, 1, 1)), 43, 30, 3)
	if err != nil {
		t.Fatal(err)
	}
	c, out := selector(t, "\r", 25)
	options := selectOptions()
	options.Artwork = "ANSI chart"
	options.Layout = &SelectionLayout{Row: 8, Column: 3, Width: 76, Height: 2, ScreenCols: 80, ScreenRows: 25}
	options.ArtworkImage = func() (SelectionImage, error) {
		return SelectionImage{Image: art, Row: 24, Column: 5}, nil
	}
	if _, err := c.Select(t.Context(), options, nil); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "ANSI chart") || strings.Contains(out.String(), "\x1b_G") {
		t.Fatal("selector should keep authored ANSI art when the image would overflow")
	}
}

func TestLightbarMouseHoverAndClick(t *testing.T) {
	c, out := selector(t, "\x1b[<35;4;8M\x1b[<0;4;8M", 25)
	result, err := c.Select(context.Background(), selectOptions(), nil)
	if err != nil || result.Key != "C" || result.Selected != "C" {
		t.Fatalf("mouse selection = %+v, %v", result, err)
	}
	for _, sequence := range []string{"\x1b[?1003h", "\x1b[?1006h", "\x1b[?1006l", "\x1b[?1003l"} {
		if !strings.Contains(out.String(), sequence) {
			t.Errorf("mouse mode sequence %q missing", sequence)
		}
	}
}

func TestLightbarPagingShortcutsAndScreenSizes(t *testing.T) {
	for _, rows := range []int{20, 25, 43, 50} {
		c, _ := selector(t, "\x1b[F\r", rows)
		o := selectOptions()
		o.Choices = nil
		o.Keys = "ABCDEFGHIJKLMNOPQRSTUVWXYZ"
		for i := 0; i < 26; i++ {
			o.Choices = append(o.Choices, Choice{Key: string(rune('A' + i)), Label: fmt.Sprintf("Choice %d", i)})
		}
		r, e := c.Select(context.Background(), o, nil)
		if e != nil || r.Key != "Z" {
			t.Fatalf("rows %d: %+v %v", rows, r, e)
		}
	}
	c, _ := selector(t, "g", 25)
	r, e := c.Select(context.Background(), selectOptions(), nil)
	if e != nil || r.Key != "G" || r.Selected != "B" {
		t.Fatalf("hidden global shortcut: %+v %v", r, e)
	}
	c, _ = selector(t, "c\r", 25)
	o := selectOptions()
	o.Immediate = false
	r, e = c.Select(context.Background(), o, nil)
	if e != nil || r.Key != "C" {
		t.Fatal(r, e)
	}
}
func TestLightbarCancelCRLFAndNotificationRedraw(t *testing.T) {
	c, out := selector(t, "\x1b[A\x1by", 25)
	o := selectOptions()
	r, e := c.Select(context.Background(), o, nil)
	if !errors.Is(e, ErrCancelled) || r.Selected != "A" {
		t.Fatal(r, e)
	}
	if k, e := c.Hotkey(context.Background(), "Confirm: ", "Y", nil); e != nil || k != "Y" {
		t.Fatal("escape lost following key", k, e)
	}
	c, _ = selector(t, "\n\x1b[B\r", 25)
	c.skipLF = true
	r, e = c.Select(context.Background(), o, nil)
	if e != nil || r.Key != "C" {
		t.Fatal("CRLF selected early", r, e)
	}
	in := make(chan byte, 1)
	out = &bytes.Buffer{}
	alerts := make(chan Notification, 1)
	alerts <- TextNotification("Alice: literal |12%UN\x1b[2J")
	close(alerts)
	sent := false
	c = &Console{In: in, Out: selectionWriter(func(p []byte) (int, error) {
		n, err := out.Write(p)
		if !sent && strings.Contains(out.String(), "Alice: literal |12%UN") {
			sent = true
			in <- '\r' // The user selects only after the notification is drawn.
		}
		return n, err
	}), Profile: Profile{Cols: 80, Rows: 25}}
	r, e = c.Select(context.Background(), o, alerts)
	if e != nil || r.Key != "B" || !sent || strings.Count(out.String(), Clear) != 1 {
		t.Fatalf("notification did not redraw literally and preserve selection: %+v %v %q", r, e, out.String())
	}
}
func TestLightbarOverlayBoundsFallbackAndMalformedInput(t *testing.T) {
	c, out := selector(t, "\r", 20)
	o := selectOptions()
	o.Artwork = "UNSAFE-FOR-SMALL-SCREEN"
	o.Layout = &SelectionLayout{Row: 12, Column: 4, Width: 70, Height: 10, ScreenCols: 80, ScreenRows: 25}
	if _, err := c.Select(context.Background(), o, nil); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), o.Artwork) {
		t.Fatal("out-of-bounds artwork was rendered")
	}
	c, _ = selector(t, "\x1b["+strings.Repeat("1", 80)+"mD\r", 25)
	if _, err := c.Select(context.Background(), selectOptions(), nil); !errors.Is(err, ErrInputLimit) {
		t.Fatalf("overlong escape=%v", err)
	}
}

type selectionWriter func([]byte) (int, error)

func (w selectionWriter) Write(p []byte) (int, error) { return w(p) }

func TestLightbarMultiCharacterShortcutsAndPaging(t *testing.T) {
	for _, tc := range []struct {
		input, want string
		immediate   bool
	}{
		{"a\r", "A", true}, {"ab", "AB", true}, {"a\x7fb", "B", true},
		{"azb", "AB", true}, {"ab\r", "AB", false},
		{"c\r\x1b[B\r", "AB", true}, // Incomplete prefix cannot execute another command.
	} {
		c, _ := selector(t, tc.input, 25)
		o := SelectionOptions{Choices: []Choice{{"A", "Alpha"}, {"AB", "Alpha Beta"}, {"B", "Beta"}, {"CD", "Long code"}}, Immediate: tc.immediate}
		r, e := c.Select(context.Background(), o, nil)
		if e != nil || r.Key != tc.want {
			t.Fatalf("%q: %+v %v", tc.input, r, e)
		}
	}
	for _, tc := range []struct{ input, want string }{{"\x1b[6~\r", "K015"}, {"\x1b[6~\x1b[5~\r", "K000"}, {"\x1b[F\r", "K199"}, {"k199", "K199"}} {
		c, _ := selector(t, tc.input, 25)
		o := SelectionOptions{Immediate: true}
		for i := 0; i < 200; i++ {
			o.Choices = append(o.Choices, Choice{fmt.Sprintf("K%03d", i), fmt.Sprintf("Command %d", i)})
		}
		r, e := c.Select(context.Background(), o, nil)
		if e != nil || r.Key != tc.want {
			t.Fatalf("%q: %+v %v", tc.input, r, e)
		}
	}
	c, out := selector(t, "\r", 25)
	o := SelectionOptions{Choices: []Choice{{"ABCDEFGHIJKLMNOP", "Long code"}}, Artwork: "TOO-NARROW-ART", Layout: &SelectionLayout{Row: 6, Column: 3, Width: 12, Height: 10, ScreenCols: 80, ScreenRows: 25}}
	if _, e := c.Select(context.Background(), o, nil); e != nil {
		t.Fatal(e)
	}
	plainOutput := StripANSIColors(out.String())
	if strings.Contains(plainOutput, o.Artwork) || !strings.Contains(plainOutput, "[ABCDEFGHIJKLMNOP]") {
		t.Fatal("long code was clipped by an authored overlay")
	}
}
func TestPlainMultiCharacterShortcuts(t *testing.T) {
	for _, tc := range []struct{ input, want string }{{"a\r", "A"}, {"ab", "AB"}, {"a\x7fb", "B"}, {"azb", "AB"}, {"a\x1b[Db", "AB"}, {"\r\n?", "?"}} {
		c, _ := selector(t, tc.input, 25)
		key, e := c.Shortcut(context.Background(), "Command: ", []string{"A", "AB", "B", "?"}, nil)
		if e != nil || key != tc.want {
			t.Fatalf("%q: %s %v", tc.input, key, e)
		}
	}
}

func TestShortcutMapsAllowedArrowSequences(t *testing.T) {
	for _, tc := range []struct{ input, want string }{{"\x1b[D", "LEFT_ARROW"}, {"\x1b[C", "RIGHT_ARROW"}} {
		c, _ := selector(t, tc.input, 25)
		key, err := c.Shortcut(context.Background(), "Command: ", []string{"LEFT_ARROW", "RIGHT_ARROW"}, nil)
		if err != nil || key != tc.want {
			t.Fatalf("%q: %q %v", tc.input, key, err)
		}
	}
}

func TestLightbarArtworkCanvasAndOutputFailure(t *testing.T) {
	for _, profile := range []Profile{{Cols: 80, Rows: 20}, {Cols: 40, Rows: 25}} {
		c, out := selector(t, "\r", profile.Rows)
		c.Profile = profile
		o := selectOptions()
		o.Artwork = "DECLARED-80-BY-25-ART"
		o.Layout = &SelectionLayout{Row: 6, Column: 3, Width: 30, Height: 5, ScreenCols: 80, ScreenRows: 25}
		if _, err := c.Select(context.Background(), o, nil); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(out.String(), o.Artwork) || !strings.Contains(out.String(), "Compact menu:") {
			t.Fatal("canvas overflow despite fitting overlay", profile)
		}
	}
	c, _ := selector(t, "\r", 25)
	o := selectOptions()
	o.Artwork = "ART"
	o.Layout = &SelectionLayout{Row: 6, Column: 3, Width: 30, Height: 5}
	if _, err := c.Select(context.Background(), o, nil); err == nil {
		t.Fatal("artwork accepted without a canvas declaration")
	}
	for _, l := range []SelectionLayout{{Row: int(^uint(0) >> 1), Column: 1, Width: 30, Height: 10}, {Row: 1, Column: 1, Width: int(^uint(0) >> 1), Height: 10}, {Row: 1, Column: 1, Width: 30, Height: int(^uint(0) >> 1)}} {
		if err := l.Validate(); err == nil {
			t.Fatal("accepted overflowed dimensions", l)
		}
	}
	sentinel := errors.New("failed connection")
	writes := 0
	c.Out = selectionWriter(func([]byte) (int, error) { writes++; return 0, sentinel })
	_, err := c.Select(context.Background(), selectOptions(), nil)
	if !errors.Is(err, ErrOutput) || !errors.Is(err, sentinel) || writes != 1 {
		t.Fatal("failed output retried cursor restoration", err, writes)
	}
}

func TestShortcutRejectsOverlongEscapeBeforeDispatch(t *testing.T) {
	c, _ := selector(t, "\x1b["+strings.Repeat("1", 80)+"mG", 25)
	if key, err := c.Shortcut(context.Background(), "Command: ", []string{"1", "G"}, nil); !errors.Is(err, ErrInputLimit) || key != "" {
		t.Fatalf("escape tail became a command: key=%q error=%v", key, err)
	}
}

func TestLightbarPrefixRecoveryClearsStaleStatus(t *testing.T) {
	c, out := selector(t, "ca\x7fa\r", 25)
	o := SelectionOptions{Prompt: "Ready to choose", Choices: []Choice{{"CD", "Long command"}, {"A", "Another"}}, Immediate: false}
	r, err := c.Select(context.Background(), o, nil)
	if err != nil || r.Key != "A" {
		t.Fatal(r, err)
	}
	if strings.LastIndex(out.String(), "Ready to choose") < strings.LastIndex(out.String(), "Unknown shortcut: CA") {
		t.Fatal("error status survived corrected input")
	}
	if !strings.Contains(out.String(), "Backspace Edit") {
		t.Fatal("pending prefix lacks correction guidance")
	}
	o.Layout = &SelectionLayout{Row: 6, Column: 3, Width: 200, Height: 8}
	c, out = selector(t, "\r", 25)
	if _, err = c.Select(context.Background(), o, nil); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), "artwork") {
		t.Fatal("layout-only fallback claimed nonexistent artwork")
	}
}
func TestLightbarLateWriteFailureIsRestoredByClient(t *testing.T) {
	c, out := selector(t, "\r", 25)
	sentinel := errors.New("connection lost after cursor hide")
	writes := 0
	c.Out = selectionWriter(func(p []byte) (int, error) {
		writes++
		if writes > 1 {
			return 0, sentinel
		}
		return out.Write(p)
	})
	_, err := c.Select(context.Background(), selectOptions(), nil)
	if writes != 2 || !errors.Is(err, ErrOutput) || !errors.Is(err, sentinel) {
		t.Fatal("server retried broken output", writes, err)
	}
	var display bytes.Buffer
	if err = CopyOutput(&display, bytes.NewReader(out.Bytes())); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(display.String(), "\x1b[?25l") || !strings.HasSuffix(display.String(), Reset+"\x1b[?25h") {
		t.Fatal("client failed to restore partially delivered lightbar")
	}
}

func TestShortcutIncompleteSubmissionExplainsCorrection(t *testing.T) {
	c, out := selector(t, "c\rd", 25)
	key, err := c.Shortcut(context.Background(), "Command: ", []string{"CD", "A"}, nil)
	if err != nil || key != "CD" || !strings.Contains(out.String(), "Complete the command, or use Backspace to edit.") {
		t.Fatal(key, err, out.String())
	}
}

func TestLightbarColumnsNavigationPagingAndMouse(t *testing.T) {
	for _, tc := range []struct{ input, initial, want string }{
		{"\x1b[C\r", "", "4"}, {"\x1b[C\x1b[B\r", "", "5"},
		{"\x1b[C\x1b[D\r", "", "1"}, {"\x1b[B\x1b[D\r", "", "2"}, {"\x1b[C\r", "6", "6"}, {"\x1b[6~\r", "", "7"},
		{"\x1b[6~\x1b[5~\r", "", "1"}, {"\x1b[<0;45;7M", "", "5"},
		{"\x1b[<35;45;8M\r", "", "6"}, {"\x1b[<0;5;7M", "10", "8"},
		{"10\r", "", "10"}, {"\x1b[<0;39;7M\r", "", "1"}, // Column gap is inert.
	} {
		c, out := selector(t, tc.input, 25)
		o := SelectionOptions{Initial: tc.initial, Layout: &SelectionLayout{Row: 6, Column: 3, Width: 74, Height: 3, Columns: 2}}
		for i := 1; i <= 10; i++ {
			o.Choices = append(o.Choices, Choice{Key: fmt.Sprint(i), Label: fmt.Sprintf("Area %d", i)})
		}
		result, err := c.Select(t.Context(), o, nil)
		if err != nil || result.Key != tc.want {
			t.Fatalf("%q initial %s: %+v %v", tc.input, tc.initial, result, err)
		}
		if !strings.Contains(out.String(), "\x1b[6;41H") || !strings.Contains(out.String(), "1/2") && tc.initial == "" {
			t.Fatal("second column or page count absent")
		}
	}
}

func TestLightbarColumnLayoutValidation(t *testing.T) {
	for _, layout := range []SelectionLayout{
		{Row: 6, Column: 3, Width: 74, Height: 3, Columns: 5},
		{Row: 6, Column: 3, Width: 24, Height: 3, Columns: 2},
		{Row: 6, Column: 3, Width: 74, Height: 3, Columns: -1},
	} {
		if err := layout.Validate(); err == nil {
			t.Fatalf("accepted invalid columns: %+v", layout)
		}
	}
}

func TestCommandReadersAcceptFullCatalogIDsButKeepTextCodeLimit(t *testing.T) {
	const id = "9223372036854775807"
	for _, lightbar := range []bool{false, true} {
		c, _ := selector(t, id, 25)
		var got string
		var err error
		if lightbar {
			var result SelectionResult
			result, err = c.Select(context.Background(), SelectionOptions{Title: "Catalog", Immediate: true, Choices: []Choice{{Key: id, Label: "Catalog item"}, {Key: "Q", Label: "Back"}}}, nil)
			got = result.Key
		} else {
			got, err = c.ShortcutOrEnter(context.Background(), "Item / Q back: ", []string{id, "Q"}, nil)
		}
		if err != nil || got != id {
			t.Fatal(lightbar, got, err)
		}
	}
	for _, invalid := range []string{strings.Repeat("A", 17), strings.Repeat("1", 20), "1234567890123456X"} {
		c, _ := selector(t, "", 25)
		if _, err := c.ShortcutOrEnter(context.Background(), "Command: ", []string{invalid}, nil); err == nil {
			t.Fatal("accepted invalid command", invalid)
		}
	}
}

func TestSelectionFocusHook(t *testing.T) {
	c, out := selector(t, "\x1b[B\x0c\r", 25)
	o := selectOptions()
	var keys []string
	o.Focus = func(key string) string {
		keys = append(keys, key)
		return "<focus " + key + ">"
	}
	r, err := c.Select(context.Background(), o, nil)
	if err != nil {
		t.Fatal(err)
	}
	// Each move focuses the new choice; the Ctrl-L redraw focuses it again.
	want := []string{"B", "C", "C"}
	if strings.Join(keys, ",") != strings.Join(want, ",") || r.Key != "C" {
		t.Fatalf("focus = %v, selected %q; want %v", keys, r.Key, want)
	}
	if !strings.Contains(out.String(), "<focus C>") {
		t.Fatal("focus sequences were not written")
	}
}

func TestSelectionSoundCues(t *testing.T) {
	c, out := selector(t, "\x1b[BZ\x7f\r", 25)
	o := selectOptions()
	var events []string
	o.Sound = func(event string) string {
		events = append(events, event)
		return "<" + event + ">"
	}
	if r, err := c.Select(context.Background(), o, nil); err != nil || r.Key != "C" {
		t.Fatal(r, err)
	}
	if strings.Join(events, ",") != "open,move,error" {
		t.Fatalf("events = %v, want open after the first draw, then move and error", events)
	}
	if !strings.Contains(out.String(), "<move>") || !strings.Contains(out.String(), "<error>") {
		t.Fatal("cue sequences were not written")
	}
}
