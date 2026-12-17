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
			{"x", "X"}, {"/g", ""}, {"/g\r", "/G"}, {"/go\r", "/GO"}, {"/gx\r", ""}, {"/gx\r\b\r", "/G"}, {"/go\x7f\r", "/G"}, {"/g\b\bx", "X"},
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
