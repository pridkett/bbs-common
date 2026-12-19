package terminal

import (
	"errors"
	"io"
	"strings"
	"testing"
)

func TestSubmittedPrefix(t *testing.T) {
	for _, bar := range []bool{false, true} {
		for _, tc := range []struct{ input, want string }{
			{"x", "X"}, {"/g", ""}, {"/g\r", "/G"}, {"/go\r", "/GO"}, {"/gx\r", ""}, {"/gx\r\nx", "X"}, {"/gx\r/\x1b[A\b\r", "/G"}, {"/go\x7f\r", "/G"}, {"/g\b\bx", "X"},
		} {
			in := make(chan byte, len(tc.input))
			for _, b := range []byte(tc.input) {
				in <- b
			}
			close(in)
			c := Console{SubmitPrefix: "/", Profile: Profile{Cols: 80, Rows: 25}, In: in, Out: io.Discard}
			var key string
			var err error
			if bar {
				v, e := c.Select(t.Context(), SelectionOptions{Immediate: true, Choices: []Choice{{Key: "X", Label: "Cancel"}, {Key: "/G", Label: "Exit"}, {Key: "/GO", Label: "Go"}}}, nil)
				key, err = v.Key, e
			} else {
				key, err = c.Shortcut(t.Context(), "", []string{"X", "/G", "/GO"}, nil)
			}
			if key != tc.want || tc.want == "" && !errors.Is(err, io.EOF) || tc.want != "" && err != nil {
				t.Errorf("bar=%v %q got %q, %v", bar, tc.input, key, err)
			}
		}
	}
}

func TestFormUnderlay(t *testing.T) {
	var out strings.Builder
	in := make(chan byte, 1)
	in <- 19
	c := Console{In: in, Out: &out, Profile: Profile{Cols: 80, Rows: 25}}
	_, err := c.Form(t.Context(), FormOptions{Title: "User", Fields: []FormField{{ID: "name", Label: "Alias"}}, Underlay: func(p Profile) string { return "BACKGROUND" }}, nil)
	if err != nil || !strings.HasPrefix(out.String(), "BACKGROUND") || strings.Count(out.String(), "BACKGROUND") != 1 {
		t.Fatal("expected one backdrop before form", err)
	}
}

func TestCommandHistory(t *testing.T) {
	const up, down = "\x1b[A", "\x1b[B"
	for _, bar := range []bool{false, true} {
		for _, tc := range []struct{ input, want string }{
			{"/" + up + "\r", "/GO"},
			{"/" + up + up + up + "\r", "/G"},
			{"/\x1bOA\x1bOA\x1bOB\r", "/GO"},
			{"/G" + up + down + down + "\r", "/G"},
			{"/" + up + "\b\r", "/G"},
			{"/" + up, ""},
			{"/Q\rx", "X"},
		} {
			c := Console{SubmitPrefix: "/", Profile: Profile{Cols: 80, Rows: 25}, In: Pump(t.Context(), strings.NewReader("/g\r/go\r"+tc.input)), Out: io.Discard}
			keys := []string{"X", "/G", "/GO"}
			for _, want := range keys[1:] {
				if got, err := c.Shortcut(t.Context(), "", keys, nil); err != nil || got != want {
					t.Fatalf("seed got %q, %v", got, err)
				}
			}
			var got string
			var err error
			if bar {
				result, e := c.Select(t.Context(), SelectionOptions{Immediate: true, Choices: []Choice{{Key: "X", Label: "Cancel"}}, Shortcuts: keys}, nil)
				got, err = result.Key, e
			} else {
				got, err = c.ShortcutOrEnter(t.Context(), "", keys, nil)
			}
			if got != tc.want || tc.want == "" && !errors.Is(err, io.EOF) || tc.want != "" && err != nil {
				t.Errorf("bar=%v %q got %q, %v, want %q", bar, tc.input, got, err, tc.want)
			}
		}
	}
}

func TestHistoryChecksCurrentShortcuts(t *testing.T) {
	c := Console{SubmitPrefix: "/", Profile: Profile{Cols: 80, Rows: 25}, Out: io.Discard,
		In: Pump(t.Context(), strings.NewReader("/g\r/secret\r/\x1b[A\rx"))}
	_, err := c.Select(t.Context(), SelectionOptions{Choices: []Choice{{Key: "/G", Label: "Go"}}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Line(t.Context(), "", 32, true, nil); err != nil {
		t.Fatal(err)
	}
	got, err := c.Shortcut(t.Context(), "", []string{"X"}, nil)
	if err != nil || got != "X" || len(c.history) != 1 || c.history[0] != "/G" {
		t.Fatalf("got %q, %v, history %q", got, err, c.history)
	}
}

func TestImmediatePrefixKeys(t *testing.T) {
	keys := []string{"X", "/R", "/G", "/GO"}
	for _, bar := range []bool{false, true} {
		for _, tc := range []struct{ input, want string }{
			{"/", ""}, {"/r", "/R"}, {"/g", ""}, {"/g\r", "/G"},
			{"/go", ""}, {"/go\r", "/GO"}, {"/gx\rx", "X"}, {"/g\br", "/R"},
		} {
			c := Console{SubmitPrefix: "/", ImmediatePrefixKeys: true, Profile: Profile{Cols: 80, Rows: 25},
				In: Pump(t.Context(), strings.NewReader(tc.input)), Out: io.Discard}
			var got string
			var err error
			if bar {
				result, e := c.Select(t.Context(), SelectionOptions{Immediate: true, Choices: []Choice{{Key: "X", Label: "Cancel"}}, Shortcuts: keys}, nil)
				got, err = result.Key, e
			} else {
				got, err = c.Shortcut(t.Context(), "", keys, nil)
			}
			if got != tc.want || tc.want == "" && !errors.Is(err, io.EOF) || tc.want != "" && err != nil {
				t.Errorf("bar=%v %q got %q, %v, want %q", bar, tc.input, got, err, tc.want)
			}
			if got == "/R" && (len(c.history) != 1 || c.history[0] != got) {
				t.Errorf("bar=%v %q history %q", bar, tc.input, c.history)
			}
		}
	}
}
