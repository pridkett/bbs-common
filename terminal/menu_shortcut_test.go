package terminal

import (
	"bytes"
	"testing"
)

func TestMenuShortcutCanDismissHelpWithoutSubmittingPartialCommand(t *testing.T) {
	in := make(chan byte, 16)
	for _, b := range []byte("\rA\rB") {
		in <- b
	}
	var out bytes.Buffer
	c := Console{In: in, Out: &out, Profile: Profile{Cols: 80, Rows: 25}}
	key, e := c.ShortcutOrEnter(t.Context(), "Choice: ", []string{"AB", "G", "?"}, nil)
	if e != nil || key != "" {
		t.Fatal("empty help dismissal", key, e)
	}
	key, e = c.ShortcutOrEnter(t.Context(), "Choice: ", []string{"AB", "G", "?"}, nil)
	if e != nil || key != "AB" {
		t.Fatal("partial command submitted", key, e)
	}
}
